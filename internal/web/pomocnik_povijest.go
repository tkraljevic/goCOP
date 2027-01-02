package web

// Povijest letve i uzdužni profil za alate pomoćnika (plan „Pomoćnik i
// MCP”, PR 6): isti put kojim ih pokazuju kartica i historijat letve
// (krajnostiLetve, visiVrhIzSazetka, valovi obrane) i stranica Prognoze
// (profiliIzdanja). Novo je samo „kad je zadnji put bilo ovoliko”: zadnji
// dan najboljeg spojenog niza (kao valovi) na razini.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// PovijestPomocnika je izvor alata get_history (pomocnik.Povijest) nad
// stranicama letve ovog poslužitelja. Arhivu čita u trenutku poziva, pa se
// smije dati pomoćniku prije nego što je čvor otvori.
type PovijestPomocnika struct{ s *Server }

// PovijestPomocnika je izvor povijesti letve ovog poslužitelja
func (s *Server) PovijestPomocnika() PovijestPomocnika { return PovijestPomocnika{s: s} }

// errBezStranicaLetve: poslužitelj još nema ruta stranica letve
var errBezStranicaLetve = errors.New("stranice letve na ovom računalu nisu pokrenute")

// Povijest je povijest letve kako je pokazuju kartica i historijat letve
func (p PovijestPomocnika) Povijest(ctx context.Context, st models.Station, u pomocnik.UpitPovijesti) (pomocnik.PovijestLetve, error) {
	h := p.s.stationsH
	if h == nil {
		return pomocnik.PovijestLetve{}, errBezStranicaLetve
	}
	a := h.arh()
	var sazetak []models.SazetakVelicine
	if a != nil && st.Code != "" {
		sazetak, _ = a.SazetakZapamcen(ctx, st.Code) // bez arhive povijest je samo iz registra i očitanja, kao na kartici
	}
	krajnosti, napomena := h.krajnostiLetve(ctx, st, sazetak)
	sada, neprocitano := sadaPovijesti(ctx, h, a, st)
	out := pomocnik.PovijestLetve{Krajnosti: krajnosti, KrajnostiNapomena: napomena, VisiVrh: visiVrhIzSazetka(sazetak),
		Sada: sada, SadaNapomena: neprocitano}
	out.ImaArhive, out.Niz = nizIzSazetka(sazetak)
	out.Razina = u.Razina
	if out.Razina == nil && out.Sada != nil {
		out.Razina = &out.Sada.Cm
	}
	if !out.ImaArhive {
		return out, nil
	}
	return out, h.dopuniIzArhive(ctx, a, st, u, &out)
}

// nizIzSazetka je opis niza vodostaja iz sažetka arhive; false kad ga nema
func nizIzSazetka(sazetak []models.SazetakVelicine) (bool, *pomocnik.NizArhive) {
	for _, s := range sazetak {
		if s.Velicina == "vodostaj" {
			return true, &pomocnik.NizArhive{Od: s.Od, Do: s.Do, Zapisa: s.Zapisa, Srednjak: s.Srednjak}
		}
	}
	return false, nil
}

// dopuniIzArhive dodaje „zadnji put” i valove obrane iz niza arhive
func (h *StationsHandler) dopuniIzArhive(ctx context.Context, a *repository.ArhivaRepository, st models.Station,
	u pomocnik.UpitPovijesti, out *pomocnik.PovijestLetve) error {
	if out.Razina != nil {
		tocke, err := a.SpojNajbolji(ctx, st.Code, "vodostaj")
		if err != nil {
			return fmt.Errorf("niz letve %s u arhivi: %w", st.Name, err)
		}
		out.ZadnjiPut = zadnjiPutovi(daniNiza(tocke, u.Do), *out.Razina, u.Smjer)
	}
	if pragovi := st.PragoviObrane(); len(pragovi) > 0 {
		out.Valovi, out.NizValova = h.valovi.Valovi(ctx, a, st.Code, pragovi)
		out.ZbrojValova = models.ZbrojValova(out.Valovi, pragovi)
	}
	return nil
}

// sadaPovijesti je sadašnji vodostaj za povijest letve (zadnjeLetve) i
// napomena kad se očitanja ne daju pročitati ili nema ispravnog vodostaja;
// tekst greške ide samo u dnevnik programa.
func sadaPovijesti(ctx context.Context, h *StationsHandler, a *repository.ArhivaRepository, st models.Station) (*pomocnik.VrijednostLetve, string) {
	sada, napomena, err := zadnjeLetve(ctx, h, a, st)
	if err != nil {
		log.Printf("povijest letve %s: očitanja se ne daju pročitati: %v", st.Code, err)
		return sada, napomenaNeprocitanihOcitanja
	}
	return sada, napomena
}

// napomenaNeprocitanihOcitanja je unread_note get_history kad se očitanja
// letve ne daju pročitati: tada se ne zna ima li vodostaja novijeg od
// arhive, pa to ne smije izgledati kao da ga nema.
const napomenaNeprocitanihOcitanja = "Očitanja letve sad se ne daju pročitati, pa se sadašnji vodostaj ne zna; " +
	"now, kad stoji, zadnja je vrijednost iz arhive."

// napomenaKvaraZadnjeg je unread_note get_history kad letva ima očitanja ili
// arhivske vrijednosti, ali su sve u kvaru mjernog uređaja pa nema ispravnog
// zadnjeg vodostaja.
const napomenaKvaraZadnjeg = "Ispravnog zadnjeg vodostaja nema jer su dostupna očitanja u kvaru mjernog uređaja."

// napomenaNeprovjerenogKvara je unread_note get_history kad se kvar uređaja
// sad ne da provjeriti, a zamjenskog ispravnog vodostaja nema.
const napomenaNeprovjerenogKvara = "Kvar mjernog uređaja sad se ne da provjeriti, pa zadnji vodostaj nije uzet."

// zadnjeLetve je zadnji ispravni vodostaj letve: zadnje očitanje ili zadnja
// vrijednost arhive bez kvara, što je novije. Greška čitanja očitanja vraća
// se uz vrijednost arhive; kad ispravne vrijednosti nema jer su dostupne u
// kvaru ili neprovjerene, vraća napomenu.
func zadnjeLetve(ctx context.Context, h *StationsHandler, a *repository.ArhivaRepository, st models.Station) (*pomocnik.VrijednostLetve, string, error) {
	out, arhUKvaru := zadnjeIzArhive(ctx, h, a, st)
	rd, napomena, err := zadnjeOcitanje(ctx, h, st)
	if rd != nil && (out == nil || rd.Kad.After(out.Kad)) {
		return rd, "", nil
	}
	if out != nil {
		return out, "", err
	}
	if napomena == "" && arhUKvaru {
		napomena = napomenaKvaraZadnjeg
	}
	return nil, napomena, err
}

// stranicaArhiveZadnjeg i najviseStranicaArhive omeđuju čitanje spojenog niza
// unatrag kad je najnovija vrijednost u kvaru.
const (
	stranicaArhiveZadnjeg = 400
	najviseStranicaArhive = 10
)

// zadnjeIzArhive je zadnja satna, inače dnevna vrijednost spojenog niza bez
// kvara mjernog uređaja; uKvaru je točno kad niz postoji, ali nijedna
// pregledana vrijednost nije izvan kvara.
func zadnjeIzArhive(ctx context.Context, h *StationsHandler, a *repository.ArhivaRepository, st models.Station) (*pomocnik.VrijednostLetve, bool) {
	if a == nil || st.Code == "" {
		return nil, false
	}
	uKvaru := false
	for _, korak := range []string{"satni", "dnevni"} {
		v, kvar := zadnjeKorakaArhive(ctx, h, a, st, korak)
		if v != nil {
			return v, false
		}
		uKvaru = uKvaru || kvar
	}
	return nil, uKvaru
}

// zadnjeKorakaArhive vraća najnoviju vrijednost spojenog niza koraka korak
// koja nije iz niza kvara ni pod poznatim kvarom uređaja; počinje brzim
// čitanjem zadnje vrijednosti, a tek kad je ona u kvaru lista niz unatrag.
func zadnjeKorakaArhive(ctx context.Context, h *StationsHandler, a *repository.ArhivaRepository, st models.Station, korak string) (*pomocnik.VrijednostLetve, bool) {
	v, err := a.SpojZadnje(ctx, st.Code, "vodostaj", korak)
	if err != nil || v == nil {
		return nil, false
	}
	p := h.provjeraKvara()
	if !arhiva.JeKvar(v.Izvor) && arhivskaVrijednostDobra(kvarZaTrenutak(ctx, p, st, v.Kad), v.Kad, korak) {
		return vrijednostIzArhive(*v), false
	}
	return traziDobroUArhivi(ctx, p, a, st, korak, v.Kad), true
}

// traziDobroUArhivi prolazi spojeni niz unatrag od trenutka do i vraća prvu
// vrijednost koja nije iz kvara; nil kad nijedna nije ispravna.
func traziDobroUArhivi(ctx context.Context, p *service.ProvjeraKvara, a *repository.ArhivaRepository,
	st models.Station, korak string, do time.Time) *pomocnik.VrijednostLetve {
	for stranica := range najviseStranicaArhive {
		redci, err := a.SpojRaspon(ctx, st.Code, "vodostaj", korak, time.Time{}, do,
			stranicaArhiveZadnjeg, stranica*stranicaArhiveZadnjeg, repository.PoVremenu)
		if err != nil || len(redci) == 0 {
			return nil
		}
		if v := prvaDobraArhive(redci, kvarZaTrenutak(ctx, p, st, redci[len(redci)-1].Kad), korak); v != nil {
			return v
		}
		if len(redci) < stranicaArhiveZadnjeg {
			return nil
		}
	}
	return nil
}

// prvaDobraArhive vraća prvu vrijednost iz redaka (novije prvo) koja nije u
// nizu kvara ni pod poznatim kvarom uređaja.
func prvaDobraArhive(redci []models.SpojenaVrijednost, k service.KvarLetve, korak string) *pomocnik.VrijednostLetve {
	for _, x := range redci {
		if !arhiva.JeKvar(x.Izvor) && arhivskaVrijednostDobra(k, x.Kad, korak) {
			return vrijednostIzArhive(x)
		}
	}
	return nil
}

// arhivskaVrijednostDobra javlja je li arhivska vrijednost u trenutku kad
// izvan poznatog kvara mjernog uređaja. Za dnevnu vrijednost provjeravaju se
// početak, sredina i kraj dana jer se dnevni zapis vodi u ponoć UTC-a.
func arhivskaVrijednostDobra(k service.KvarLetve, kad time.Time, korak string) bool {
	dobarSat := func(t time.Time) bool {
		return k.Dobro(models.Reading{MeasuredAt: t, Source: models.ReadingSourceImport})
	}
	if korak != "dnevni" {
		return dobarSat(kad)
	}
	return dobarSat(kad) && dobarSat(kad.Add(12*time.Hour)) && dobarSat(kad.Add(23*time.Hour))
}

// kvarZaTrenutak čita poznate kvarove letve od trenutka od do sada; bez
// provjere vraća prazno stanje bez kvara.
func kvarZaTrenutak(ctx context.Context, p *service.ProvjeraKvara, st models.Station, od time.Time) service.KvarLetve {
	if p == nil {
		return service.KvarLetve{}
	}
	return p.Trenutno(ctx, &st, od)
}

// vrijednostIzArhive pretvara spojenu vrijednost arhive u vrijednost za alat.
func vrijednostIzArhive(v models.SpojenaVrijednost) *pomocnik.VrijednostLetve {
	return &pomocnik.VrijednostLetve{Cm: v.Vrijednost, Kad: v.Kad, Izvor: "arhiva (" + v.Izvor + ")"}
}

// prvaStranicaZadnjeg, stranicaZadnjeg i najviseStranicaZadnjeg omeđuju
// listanje očitanja unatrag kad je mjerni uređaj u kvaru dulje od 20 očitanja.
const (
	prvaStranicaZadnjeg    = 20
	stranicaZadnjeg        = 200
	najviseStranicaZadnjeg = 20
)

// zadnjeOcitanje je najnovije očitanje letve s vodostajem koji ide u račun
// (procjena, nepouzdano i vrijednost mjernog uređaja u kvaru se preskaču).
// Traži se istim čitanjem kao u alatu za letvu (ZadnjeZaStadij), pa ga ne
// skriju novija očitanja bez vodostaja; kad su novija očitanja u kvaru,
// lista unatrag u stranicama dok ne nađe ispravno. Kad se kvar uređaja ne da
// provjeriti, neprovjerena vrijednost uređaja se ne uzima, dok ručno očitanje
// prolazi uvijek. Kad ispravnog nema zbog kvara ili neprovjerenosti, vraća
// napomenu; greška čitanja vraća se, da ne izgleda kao da vodostaja nema.
func zadnjeOcitanje(ctx context.Context, h *StationsHandler, st models.Station) (*pomocnik.VrijednostLetve, string, error) {
	if h.readingService == nil {
		return nil, "", nil
	}
	zadnje, err := h.readingService.ZadnjeZaStadij(ctx, models.Reading{StationID: st.ID.String()})
	if err != nil || zadnje == nil {
		return nil, "", err
	}
	return traziDobroOcitanje(ctx, h, st, zadnje.MeasuredAt)
}

// traziDobroOcitanje lista očitanja letve od trenutka do unatrag i vraća prvo
// ispravno očitanje bez kvara; kad su sva pregledana u kvaru ili neprovjerena,
// vraća odgovarajuću napomenu.
func traziDobroOcitanje(ctx context.Context, h *StationsHandler, st models.Station, do time.Time) (*pomocnik.VrijednostLetve, string, error) {
	p := h.provjeraKvara()
	limit := prvaStranicaZadnjeg
	for range najviseStranicaZadnjeg {
		ocitanja, err := h.readingService.List(ctx, repository.ReadingFilter{StationID: st.ID.String(), To: do, Limit: limit})
		if err != nil {
			return nil, "", err
		}
		if len(ocitanja) == 0 {
			return nil, napomenaKvaraZadnjeg, nil
		}
		if v, napomena, gotovo := prvoDobroUStranici(ctx, p, st, ocitanja); gotovo {
			return v, napomena, nil
		}
		if len(ocitanja) < limit {
			return nil, napomenaKvaraZadnjeg, nil
		}
		do, limit = ocitanja[len(ocitanja)-1].MeasuredAt.Add(-time.Nanosecond), stranicaZadnjeg
	}
	return nil, napomenaKvaraZadnjeg, nil
}

// prvoDobroUStranici provjerava jednu stranicu očitanja (novije prvo) do prvog
// ručnog uključivo; gotovo je točno kad je nađeno dobro očitanje ili kad se
// kvar uređaja ne da provjeriti.
func prvoDobroUStranici(ctx context.Context, p *service.ProvjeraKvara, st models.Station,
	ocitanja []models.Reading) (*pomocnik.VrijednostLetve, string, bool) {
	kandidati := doPrvogRucnogZaStadij(ocitanja)
	if len(kandidati) == 0 {
		return nil, "", false
	}
	dobra, ok := p.BezKvara(ctx, st.Code, st.Umjerenje(), kandidati)
	if !ok {
		return nil, napomenaNeprovjerenogKvara, true
	}
	if len(dobra) == 0 {
		return nil, "", false
	}
	rd := dobra[0]
	return &pomocnik.VrijednostLetve{Cm: float64(*rd.LevelCm), Kad: rd.MeasuredAt, Izvor: "očitanja"}, "", true
}

// doPrvogRucnogZaStadij izdvaja očitanja koja prolaze VodostajZaStadij do
// prvog ručnog uključivo, pa najnovije ručno očitanje ne traži provjeru
// kvara ranijih očitanja uređaja.
func doPrvogRucnogZaStadij(ocitanja []models.Reading) []models.Reading {
	var out []models.Reading
	for _, rd := range ocitanja {
		if !rd.VodostajZaStadij() {
			continue
		}
		out = append(out, rd)
		if rd.Source == models.ReadingSourceManual {
			break
		}
	}
	return out
}

// danNiza je najviši i najniži vodostaj jednog našeg dana
type danNiza struct {
	dan      time.Time // ponoć u našem vremenu
	min, max float64
}

// daniNiza sažima niz (uzlazno po vremenu) po danima našeg vremena, do
// kraja dana do (nula: cijeli niz)
func daniNiza(tocke []models.HidroTocka, do time.Time) []danNiza {
	var out []danNiza
	for _, t := range tocke {
		if !do.IsZero() && t.Kad.After(do) {
			break
		}
		l := t.Kad.In(models.Zagreb)
		dan := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, models.Zagreb)
		if n := len(out); n > 0 && out[n-1].dan.Equal(dan) {
			out[n-1].min, out[n-1].max = math.Min(out[n-1].min, t.Vrijednost), math.Max(out[n-1].max, t.Vrijednost)
			continue
		}
		out = append(out, danNiza{dan: dan, min: t.Vrijednost, max: t.Vrijednost})
	}
	return out
}

// zadnjiPutovi su zadnji put na razini u traženom smjeru, ili u oba
func zadnjiPutovi(dani []danNiza, razina float64, smjer string) []pomocnik.ZadnjiPut {
	var out []pomocnik.ZadnjiPut
	if smjer != pomocnik.SmjerIspod {
		out = append(out, zadnjiPut(dani, razina, false))
	}
	if smjer != pomocnik.SmjerIznad {
		out = append(out, zadnjiPut(dani, razina, true))
	}
	return out
}

// zadnjiPut: kad je zadnji dan niza na razini (iznad ili ispod nje), od
// kada neprekidno i koji je dan na razini bio prije toga; inače zadnji dan
// na razini. Dan bez podataka prekida niz dana.
func zadnjiPut(dani []danNiza, razina float64, ispod bool) pomocnik.ZadnjiPut {
	na := func(d danNiza) bool { return d.max >= razina }
	vrijednost := func(d danNiza) float64 { return d.max }
	if ispod {
		na = func(d danNiza) bool { return d.min <= razina }
		vrijednost = func(d danNiza) float64 { return d.min }
	}
	z := pomocnik.ZadnjiPut{Ispod: ispod}
	if len(dani) == 0 {
		return z
	}
	i := len(dani) - 1
	z.DoDana = dani[i].dan
	if na(dani[i]) {
		for i > 0 && na(dani[i-1]) && dani[i-1].dan.AddDate(0, 0, 1).Equal(dani[i].dan) {
			i--
		}
		z.SadaJest, z.Od = true, dani[i].dan
		i--
	}
	for ; i >= 0; i-- {
		if na(dani[i]) {
			z.Ima, z.Kad, z.Cm = true, dani[i].dan, vrijednost(dani[i])
			break
		}
	}
	return z
}

// errBezProfila: izdanje ne crta nijedan uzdužni profil
var errBezProfila = pomocnik.NemaPodataka("Uzdužnog profila sad nema: treba barem dvije letve na vodi sa " +
	"stacionažom, kotom nule, jutarnjim očitanjem i nizom u arhivi. Vodostaje letava daje get_latest_readings.")

// Profil je uzdužni profil vodotoka u izdanju kako ga crta stranica Prognoze
func (p PrognozePomocnika) Profil(ctx context.Context, voda string, sat time.Time) (pomocnik.UzduzniProfil, error) {
	c, _, err := p.citac(sat)
	if err != nil {
		return pomocnik.UzduzniProfil{}, err
	}
	izdano, letve, err := c.Pregled()
	if err != nil || len(letve) == 0 {
		return pomocnik.UzduzniProfil{}, cmpGreska(err, pomocnik.ErrBezIzdanja)
	}
	h := p.s.prognozeH
	postaje := h.postaje(ctx)
	h.sadaIzdanja(ctx, postaje, letve, c, izdano)
	n := h.nizoviIzdanja(ctx, c, izdano, letve, postaje)
	sada := time.Now()
	if !sat.IsZero() {
		sada = izdano // kao ranije izdanje na stranici (sadZahtjeva)
	}
	pr, err := profilVodotoka(h.profiliIzdanja(ctx, postaje, letve, n.nizovi, izdano, sada, nil), voda)
	if err != nil {
		return pomocnik.UzduzniProfil{}, err
	}
	out := pomocnik.UzduzniProfil{Voda: pr.Ime, Izdanje: p.opisIzdanja(ctx, c, izdano, sat), Jutro: pr.JutroOpis,
		Nula: pr.NulaKratko, Pad: pr.Pad, Izostavljeno: pr.Izostavljeno}
	out.Izdanje.DnevneNeprocitane = n.bezDnevnih
	for _, t := range terminiProfila(n.naslovi, n.ciljevi, izdano.Unix()/3600) {
		out.Termini = append(out.Termini, pomocnik.TerminProfila{Oznaka: t.Oznaka, Naslov: t.Naslov, Opis: t.Opis,
			Doseg: t.Doseg, Kad: izdano.Add(time.Duration(t.Doseg) * time.Hour)})
	}
	for _, l := range pr.Letve {
		if !l.Usce {
			out.Letve = append(out.Letve, letvaUzduznog(l))
		}
	}
	return out, nil
}

// profilVodotoka je profil vodotoka po imenu, bez obzira na velika slova i
// kvačice; kad ga nema, greška kaže za koje vodotoke profil ima
func profilVodotoka(profili []*UzduzniProfil, voda string) (*UzduzniProfil, error) {
	if len(profili) == 0 {
		return nil, errBezProfila
	}
	var imena []string
	for _, p := range profili {
		if p.Oznaka == oznakaImena(strings.TrimSpace(voda)) {
			return p, nil
		}
		imena = append(imena, p.Ime)
	}
	return nil, fmt.Errorf("%w „%s”. Profil ima za: %s. Za drugu vodu uzmi get_latest_readings.", pomocnik.ErrNemaProfila,
		voda, strings.Join(imena, ", "))
}

// letvaUzduznog je letva profila: jutro, nula, uobičajena voda i vrijednost
// u svakom terminu (0 je zadnje mjerenje)
func letvaUzduznog(l LetvaProfila) pomocnik.LetvaUzduznog {
	out := pomocnik.LetvaUzduznog{Sifra: l.Letva, Ime: l.Naziv, Rkm: l.Rkm, Akumulacija: l.Akumulacija, JutroCm: l.JutroCm,
		NulaCm: l.UobicajenoCm, DugiMedijanCm: l.DugiMedijanCm, SrednjakCm: l.SrednjakCm, Razina: l.Razina,
		Termini: map[int]pomocnik.VrijednostTermina{}, SadaRacunCm: l.sadaRacun, RacunIzKvara: l.sadaIzKvara, BezMjerenja: l.SadaBezMjerenja}
	if !l.sadaKad.IsZero() {
		kad := l.sadaKad
		out.SadaKad = &kad
	}
	for d, v := range l.Cm {
		g, ima := l.Granice[d]
		if !ima {
			g = [2]float64{v, v}
		}
		out.Termini[d] = pomocnik.VrijednostTermina{Cm: v, Dolje: g[0], Gore: g[1]}
	}
	dodajPolazisteBezMjerenja(&out, l)
	return out
}

// dodajPolazisteBezMjerenja prenosi alatu polazni broj u terminu 0 kad letva
// nema dobro mjerenje, pa ga alat i dalje ispisuje kao computed_cm.
func dodajPolazisteBezMjerenja(out *pomocnik.LetvaUzduznog, l LetvaProfila) {
	if l.ImaSada && l.SadaBezMjerenja != "" {
		out.Termini[0] = pomocnik.VrijednostTermina{Cm: l.SadaCm, Dolje: l.SadaCm, Gore: l.SadaCm}
	}
}
