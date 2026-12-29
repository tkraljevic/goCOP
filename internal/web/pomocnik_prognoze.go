package web

// Prognoza, kiša i snijeg za alate pomoćnika (plan „Pomoćnik i MCP”, PR 4):
// isti put kojim ih pokazuju stranica Prognoze, kartica Jače oborine i
// kartica Snijeg u Alpama. Ovdje se ništa ne računa iznova: niz na zaslonu
// je niz tablice i grafa (nizoviIzdanja), napomene pišu se kao na stranici
// (pisacUpozorenja), a kiša i snijeg su podaci kartica.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gocop/internal/led"
	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/prognoza"
	"gocop/internal/snijeg"
)

// PrognozePomocnika je izvor alata prognoze (pomocnik.Prognoze) nad ovim
// poslužiteljem. Bazu prognoza, kišu i snijeg čita u trenutku poziva, pa
// se smije dati pomoćniku prije nego što ih čvor otvori.
type PrognozePomocnika struct{ s *Server }

// PrognozePomocnika je izvor alata prognoze ovog poslužitelja
func (s *Server) PrognozePomocnika() PrognozePomocnika { return PrognozePomocnika{s: s} }

// errBezBazePrognoza: čvor nema bazu prognoza
var errBezBazePrognoza = errors.New("baza prognoza na ovom računalu nije otvorena")

// citac je čitač prikovan na izdanje sata (nula: zadnje), kao ranije
// izdanje na stranici: tuđe prognoze su one koje je izdavač tada imao
func (p PrognozePomocnika) citac(sat time.Time) (*CitacPrognoza, time.Time, error) {
	c := p.s.Prognoze()
	if c == nil || p.s.prognozeH == nil {
		return nil, time.Time{}, errBezBazePrognoza
	}
	izdano, err := satIzdanjaPomocnika(c, sat)
	if err != nil {
		return nil, time.Time{}, err
	}
	return c.Na(izdano.Unix() / 3600), izdano, nil
}

// satIzdanjaPomocnika pronalazi sat izdanja za alate pomoćnika (zadnje ili do
// traženog sata) i razlikuje praznu bazu od greške čitanja.
func satIzdanjaPomocnika(c *CitacPrognoza, sat time.Time) (time.Time, error) {
	citaj, nema := c.ZadnjeIzdano, pomocnik.ErrNemaIzdanja
	if !sat.IsZero() {
		citaj, nema = func() (time.Time, bool, error) { return c.IzdanjeDo(sat) }, pomocnik.ErrBezIzdanja
	}
	izdano, ok, err := citaj()
	if err != nil {
		return time.Time{}, err
	}
	if !ok {
		return time.Time{}, nema
	}
	return izdano, nil
}

// Izdanje je letva u izdanju kakvu pokazuje stranica Prognoze
func (p PrognozePomocnika) Izdanje(ctx context.Context, letva string, sat time.Time) (pomocnik.IzdanjeLetve, error) {
	o, err := p.osnovaIzdanja(ctx, sat)
	if err != nil {
		return pomocnik.IzdanjeLetve{}, err
	}
	i := slices.IndexFunc(o.letve, func(l PregledLetve) bool { return l.Letva == letva })
	if i < 0 {
		// letva koje u izdanju nema: napomena izdanja kaže zašto
		out := o.zajednicko
		out.Napomene, out.Upitno = napomeneLetve(o.pis, o.u, letva)
		return out, nil
	}
	return o.letva(p, o.letve[i]), nil
}

// IzdanjeSvih su sve letve izdanja, redom kao na stranici; izdanje se
// računa jednom
func (p PrognozePomocnika) IzdanjeSvih(ctx context.Context, sat time.Time) ([]pomocnik.LetvaUIzdanju, error) {
	o, err := p.osnovaIzdanja(ctx, sat)
	if err != nil {
		return nil, err
	}
	out := make([]pomocnik.LetvaUIzdanju, 0, len(o.letve))
	for _, l := range o.letve {
		out = append(out, pomocnik.LetvaUIzdanju{Letva: l.Letva, Izdanje: o.letva(p, l)})
	}
	return out, nil
}

// osnovaIzdanja je ono što je u izdanju zajedničko svim letvama
type osnovaIzdanja struct {
	letve      []PregledLetve
	n          nizoviIzdanja
	postaje    map[string]models.Station
	u          []prognoza.Upozorenje
	pis        pisacUpozorenja
	izbor      map[string]prognoza.Izbor
	zapisi     map[string]prognoza.ZapisLetve
	zajednicko pomocnik.IzdanjeLetve
}

// izborZaPomocnik čita izbor rezervi i kiše za alat pomoćnika; grešku
// čitanja zapisuje u dnevnik programa i javlja, da alat ne kaže da ih nema.
func izborZaPomocnik(c *CitacPrognoza, izdano time.Time, kontekst string) (map[string]prognoza.Izbor, bool) {
	izbor, err := c.Izbor(izdano)
	if err != nil {
		log.Printf("pomoćnik, %s: izbor izdanja se ne da pročitati: %v", kontekst, err)
	}
	return izbor, err != nil
}

// osnovaIzdanja čita izdanje sata (nula: zadnje) i računa nizove svih letava
func (p PrognozePomocnika) osnovaIzdanja(ctx context.Context, sat time.Time) (osnovaIzdanja, error) {
	c, _, err := p.citac(sat)
	if err != nil {
		return osnovaIzdanja{}, err
	}
	izdano, letve, err := c.Pregled()
	if err != nil || len(letve) == 0 {
		return osnovaIzdanja{}, cmpGreska(err, pomocnik.ErrBezIzdanja)
	}
	h := p.s.prognozeH
	izbor, bezIzbora := izborZaPomocnik(c, izdano, "prognoza")
	o := osnovaIzdanja{letve: letve, postaje: h.postaje(ctx), izbor: izbor, zapisi: h.zapisiModela()}
	h.sadaIzdanja(ctx, o.postaje, letve, c, izdano)
	o.n = h.nizoviIzdanja(ctx, c, izdano, letve, o.postaje)
	o.u, _, err = c.Upozorenja(izdano)
	if err != nil {
		log.Printf("pomoćnik, prognoza: upozorenja se ne daju pročitati: %v", err)
	}
	o.pis = pisacUpozorenja{postaje: o.postaje, dani: o.n.naslovi}
	o.zajednicko = pomocnik.IzdanjeLetve{Izdanje: p.opisIzdanja(ctx, c, izdano, sat), Dani: stupciDana(o.n),
		BezPrognoze: bezPrognoze(o.pis, o.u, letve, o.postaje)}
	o.zajednicko.DnevneNeprocitane, o.zajednicko.UpozorenjaNeprocitana = o.n.bezDnevnih, err != nil
	o.zajednicko.IzborNeprocitan = bezIzbora
	return o, nil
}

// letva je jedna letva izdanja uz zajedničko
func (o osnovaIzdanja) letva(p PrognozePomocnika, l PregledLetve) pomocnik.IzdanjeLetve {
	out := o.zajednicko
	p.letvaIzdanja(&out, l, o.n, o.postaje)
	out.BezRacuna = bezRacuna(l, o.izbor, o.postaje, dnevniOpis(l.Letva, o.postaje, o.zapisi))
	out.Napomene, out.Upitno = napomeneLetve(o.pis, o.u, l.Letva)
	p.izborLetve(&out, o.izbor, l.Letva, o.postaje)
	return out
}

// bezRacuna je, za letvu koju satni lanac ne računa, razlog s kartice
// stranice Prognoze: iste oznake (oznakeKartice, oznaciIzborom), pa redak
// koji kartica piše (bezRacunaKartice)
func bezRacuna(l PregledLetve, izbor map[string]prognoza.Izbor, postaje map[string]models.Station, dnevni string) string {
	k := oznakeKartice(l, dnevni)
	oznaciIzborom(&k, izbor, postaje)
	return bezRacunaKartice(k)
}

// bezRacunaKartice je razlog iz oznaka kartice, istim redom kojim redak
// opisa kartice bira predložak prognoze.html
func bezRacunaKartice(k LetvaPrognoze) string {
	switch {
	case k.Racuna != "":
		return ""
	case k.TudiVrh:
		// stara vrsta vrha: u tom izdanju išao je po tuđoj prognozi, ne po modelu
		return pomocnik.BezRacunaTudiVrh
	case k.NasVrh || k.OperaterVrh:
		return pomocnik.BezRacunaVrhModela
	case k.DnevniOpis != "":
		return pomocnik.BezRacunaDnevni
	case k.Ulaz:
		return pomocnik.BezRacunaUlaz
	case k.Preneseno != "":
		return ""
	case k.Pregledna:
		return pomocnik.BezRacunaPregledna
	}
	return pomocnik.BezRacunaVrh
}

// cmpGreska je greška kad je ima, inače zadana
func cmpGreska(err, zadana error) error {
	if err != nil {
		return err
	}
	return zadana
}

// opisIzdanja: tko je izdao i kad, model, način prikaza; zastarjelost samo
// uz zadnje izdanje, jer ranije izdanje nije zastarjelo (sadZahtjeva)
func (p PrognozePomocnika) opisIzdanja(ctx context.Context, c *CitacPrognoza, izdano, sat time.Time) pomocnik.Izdanje {
	o, _ := c.OpisIzdanja(izdano)
	out := pomocnik.Izdanje{Izdano: izdano, Nastalo: o.Nastalo, Izdavac: o.Cvor, Primljeno: o.Primljeno, Verzija: o.Verzija,
		Model: o.Model, Nacin: models.NatpisNacinaPrognoze(p.s.prognozeH.nacini(ctx).PrognozaPrikaz)}
	if sat.IsZero() {
		out.Zastarjelo = zastarjeloPomocniku(izdano, time.Now())
	}
	return out
}

// zastarjeloPomocniku je napomena o starom izdanju za pomoćnika (get_forecast,
// compare_forecasts). „Naša”: uz tuđe prognoze model ju je pripisao tuđoj
// prognozi. „Izdana je … prije … h” i zadnja rečenica: na ispitu 5. 12.
// 2026. pročitana je kao rok valjanosti. Stranica zadržava svoj tekst
// (zastarjelo).
func zastarjeloPomocniku(izdano, sad time.Time) string {
	if zastarjelo(izdano, sad) == "" {
		return ""
	}
	return fmt.Sprintf("Naša zadnja prognoza izdana je %s, prije %d h. Novija nije stigla ni izračunata, "+
		"pa su sve vrijednosti upitne. To je starost izdanja, ne rok valjanosti.",
		satUpozorenja(izdano), int(sad.Sub(izdano).Hours()))
}

// stupciDana su stupci dana stranice: naslov i sat
func stupciDana(n nizoviIzdanja) []pomocnik.StupacDana {
	out := make([]pomocnik.StupacDana, 0, len(n.ciljevi))
	for k, c := range n.ciljevi {
		out = append(out, pomocnik.StupacDana{Naslov: n.naslovi[k], Kad: satOdEpohe(c)})
	}
	return out
}

// letvaIzdanja upisuje letvu: sada, niz na zaslonu, satni lanac i dnevni
// model
func (p PrognozePomocnika) letvaIzdanja(out *pomocnik.IzdanjeLetve, l PregledLetve, n nizoviIzdanja,
	postaje map[string]models.Station) {
	out.UIzdanju, out.Racuna = true, l.Racuna
	if l.Nepovezana {
		out.Nepovezana = porukaNepovezane(l, postaje)
	}
	out.SadaCm, out.SadaQ = vrijednostSada(l.Sada, "vodostaj"), vrijednostSada(l.Sada, "protok")
	if l.BezMjerenja != "" {
		// u Sada je broj prognoze, ne mjerenje
		out.SadaRacun, out.SadaCm, out.SadaQ, out.BezMjerenja = out.SadaCm, nil, nil, l.BezMjerenja
	}
	if v, ima := l.Izracunato["vodostaj"]; ima || izmjerenoKad(l, out.Izdano) != "" {
		kad := l.SadaKad
		out.SadaKad = &kad
		out.SadaRacun = ptr(v, ima)
		out.RacunIzKvara = l.PolaziOdKvara
	}
	out.UredjajNeSlaze, out.StanjeUredjaja, out.SadaRucno = l.UredjajNeSlaze, l.StanjeUredjaja, l.SadaRucno
	niz := n.nizovi[l.Letva]
	out.Zaslon, out.ZaslonQ = satiZaslona(niz.Cm), satiZaslona(niz.Q)
	out.Satni = satiLanca(l.Satno, out.Izdano)
	out.Dnevni = daniDnevnog(n.dnevne[l.Letva])
}

// vrijednostSada je vrijednost u satu izdanja; nil kad je nema
func vrijednostSada(sada map[string]float64, velicina string) *float64 {
	v, ima := sada[velicina]
	return ptr(v, ima)
}

// satiZaslona je niz zaslona po satu od izdanja, s oznakom modela kao na
// stranici
func satiZaslona(niz []tockaPrikaza) []pomocnik.SatNiza {
	out := make([]pomocnik.SatNiza, len(niz))
	for h, t := range niz {
		if t.Ima {
			out[h] = pomocnik.SatNiza{Ima: true, Vrijednost: t.Vrijednost, Dolje: t.Dolje, Gore: t.Gore,
				Model: oznakaTocke(t).Naslov}
		}
	}
	return out
}

// satiLanca je satni lanac (vodostaj) po satu od izdanja
func satiLanca(satno map[int64]PregledVrijednost, izdano time.Time) []pomocnik.SatNiza {
	izdanoH := izdano.Unix() / 3600
	out := []pomocnik.SatNiza{}
	for t, v := range satno {
		h := int(t - izdanoH)
		for len(out) <= h {
			out = append(out, pomocnik.SatNiza{})
		}
		out[h] = pomocnik.SatNiza{Ima: true, Vrijednost: v.Vrijednost, Dolje: v.Dolje, Gore: v.Gore,
			Model: oznakaSatnog.Naslov}
	}
	return out
}

// daniDnevnog su dani dnevnog modela letve
func daniDnevnog(dnevne []prognoza.DnevnaIzdana) []pomocnik.DanModela {
	out := make([]pomocnik.DanModela, 0, len(dnevne))
	for _, d := range dnevne {
		out = append(out, pomocnik.DanModela{Dan: d.Dan, Kraj: satOdEpohe(d.Ciljni), Vrijednost: d.Vrijednost,
			Dolje: d.Dolje, Gore: d.Gore, Q: ptr(d.Q, d.ImaQ)})
	}
	return out
}

// bezPrognoze su letve izdanja bez prognoze: napomena „nema prognoze”,
// letve koje nisu spojene sa živom vodom i letve odvojenog računa koje u
// izdanju nemaju ništa. Borovik i Bračevci 5. 12. 2026.: dnevni model nije
// imao pune dane, pa letava nije bilo u izdanju, a pomoćnik nije znao zašto.
func bezPrognoze(pis pisacUpozorenja, u []prognoza.Upozorenje, letve []PregledLetve,
	postaje map[string]models.Station) []pomocnik.LetvaBezPrognoze {
	out := []pomocnik.LetvaBezPrognoze{}
	gdje := map[string]int{} // letva → mjesto u out: više razloga ide u jednu stavku
	for _, x := range u {
		if x.Vrsta != prognoza.VrstaBezPrognoze && !odvojenaBezIzdanja(x, letve) {
			continue
		}
		zasto := pis.sto(x)
		if i, ima := gdje[x.Letva]; ima {
			out[i].Zasto += " " + bezImena(zasto, out[i].Ime)
			continue
		}
		gdje[x.Letva] = len(out)
		out = append(out, pomocnik.LetvaBezPrognoze{Letva: x.Letva, Ime: pis.ime(x.Letva), Zasto: zasto})
	}
	for _, l := range letve {
		if l.Nepovezana {
			out = append(out, pomocnik.LetvaBezPrognoze{Letva: l.Letva, Ime: pis.ime(l.Letva), Zasto: porukaNepovezane(l, postaje)})
		}
	}
	return out
}

// bezImena je drugi razlog za istu letvu bez ponovljenog „Ime: ”, velikim
// početnim slovom, da se nastavi na prvi kao nova rečenica.
func bezImena(zasto, ime string) string {
	s := strings.TrimPrefix(zasto, ime+": ")
	if s == zasto || s == "" {
		return zasto
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

// odvojenaBezIzdanja javlja je li upozorenje razlog zašto letve odvojenog
// računa nema u izdanju: napomena „nema prognoze” ili „nema dnevne
// prognoze”, a letva nema nijednu vrijednost u izdanju. Letva koja u
// izdanju jest (npr. satni lanac bez dnevnog) ima prognozu.
func odvojenaBezIzdanja(u prognoza.Upozorenje, letve []PregledLetve) bool {
	if !prognoza.OdvojenaBezPrognoze(u) {
		return false
	}
	return !slices.ContainsFunc(letve, func(l PregledLetve) bool { return l.Letva == u.Letva })
}

// napomeneLetve su upozorenja izdanja koja imenuju letvu, kako ih piše
// popis na stranici, i redci kartice letve
func napomeneLetve(pis pisacUpozorenja, u []prognoza.Upozorenje, letva string) ([]pomocnik.Napomena, []string) {
	var napomene []pomocnik.Napomena
	var upitno []string
	for _, x := range u {
		if !slices.Contains(letveUpozorenja(x), letva) {
			continue
		}
		napomene = append(napomene, pomocnik.Napomena{Sto: pis.sto(x), Upitno: pis.upitno(x),
			Upozorenje: x.Tezina >= prognoza.TezinaUpozorenje})
		if q, ima := upitnaLetva(x, letva); ima {
			upitno = append(upitno, pis.naKartici(x, q))
		}
	}
	return napomene, upitno
}

// kljuceviIzbora su izbori uz letvu: glavni račun, rezerve, prenesena, vrh i unatrag
var kljuceviIzbora = append(append([]string{""}, prefiksiRezerve...), "preneseno:", "vrh:", prognoza.KljucUnatrag)

// izborLetve: rezerva i prenesena prognoza kao na kartici, izbori po
// ključu i kiša dnevnog modela
func (p PrognozePomocnika) izborLetve(out *pomocnik.IzdanjeLetve, izbor map[string]prognoza.Izbor, letva string,
	postaje map[string]models.Station) {
	out.Rezerva = opisIzbora(izbor, letva, postaje)
	if iz, ima := izbor["preneseno:"+letva]; ima {
		out.Preneseno = opisPrenesenog(iz.Opis, postaje)
	}
	if u := opisUnatrag(izbor, letva, postaje); u != "" {
		out.Preneseno = u
	}
	for _, k := range kljuceviIzbora {
		if iz, ima := izbor[k+letva]; ima {
			out.Inacice = append(out.Inacice, pomocnik.Inacica{Kljuc: k + letva, Inacica: iz.Inacica})
		}
	}
	out.KisaModela = izbor["oborina"].Opis
}

// Tude su tuđe prognoze letve uz izdanje: izdanje koje je izdavač imao u
// rukama (izdanja.tude) i novije, stiglo poslije; kao na stranici, tuđe
// izdanje starije od dva dana od našega ne uzima se
func (p PrognozePomocnika) Tude(_ context.Context, letva string, izdano time.Time) ([]pomocnik.TudaPrognoza, error) {
	c := p.s.Prognoze()
	if c == nil {
		return nil, errBezBazePrognoza
	}
	sat := izdano.Unix() / 3600
	pin := c.Na(sat)
	out := []pomocnik.TudaPrognoza{}
	for _, t := range tudiIzvori {
		do := pin.doTudih(t.izvor)
		x := pomocnik.TudaPrognoza{Izvor: t.izvor, Oznaka: t.oznaka, Naslov: t.naslov}
		var errU, errP error
		x.UIzdanju, errU = tudeIzdanje(c.TudaLetve(t.izvor, letva, sat-48, do))
		x.Poslije, errP = tudeIzdanje(c.TudaLetve(t.izvor, letva, do+1, math.MaxInt64))
		if err := cmp.Or(errU, errP); err != nil {
			return nil, fmt.Errorf("tuđe prognoze (%s): %w", t.oznaka, err)
		}
		if x.UIzdanju != nil || x.Poslije != nil {
			out = append(out, x)
		}
	}
	return out, nil
}

// tudeIzdanje je izdanje tuđe prognoze s točkama redom; nil kad ga nema
func tudeIzdanje(izdano int64, tocke map[int64]TudaVrijednost, err error) (*pomocnik.TudeIzdanje, error) {
	if err != nil || len(tocke) == 0 {
		return nil, err
	}
	out := &pomocnik.TudeIzdanje{Izdano: satOdEpohe(izdano)}
	for _, t := range slices.Sorted(maps.Keys(tocke)) {
		out.Tocke = append(out.Tocke, pomocnik.TudaTocka{Kad: satOdEpohe(t), Cm: tocke[t].Cm, PlusMin: tocke[t].PlusMin})
	}
	return out, nil
}

// Kisa je kiša s kojom je računalo izdanje i kartica Jače oborine sada.
// Bez izdanja ostaje samo kartica; traženo izdanje kojeg nema je greška.
func (p PrognozePomocnika) Kisa(ctx context.Context, sat time.Time) (pomocnik.KisaSlivova, error) {
	out := pomocnik.KisaSlivova{}
	nazivi := p.s.naziviSlivova(ctx)
	c, izdano, err := p.citac(sat)
	switch {
	case err == nil:
		kisa, bezKise := kisaZaPomocnik(c, izdano)
		izbor, bezIzbora := izborZaPomocnik(c, izdano, "kiša")
		out.Izdano, out.Izdanja, out.IzdanjeNeprocitano = izdano, slivoviIzdanja(kisa, nazivi), bezKise || bezIzbora
		if iz, ima := izbor["oborina"]; ima {
			out.Racun, out.BezKise = iz.Opis, iz.Inacica == 2
		}
	case !sat.IsZero():
		return out, err
	}
	k := p.s.podaciKiseSlivova(ctx)
	out.Greska, out.PorastIzdano = k.Greska, k.Izdano
	for _, s := range k.Slivovi {
		out.Kartica = append(out.Kartica, slivKartice(s))
	}
	return out, nil
}

// kisaZaPomocnik čita kišu s kojom je računalo izdanje; grešku čitanja
// zapisuje i javlja. Izdanje bez zapisane kiše nema međuslivova i nije greška.
func kisaZaPomocnik(c *CitacPrognoza, izdano time.Time) (map[string]prognoza.DnevniNiz, bool) {
	kisa, err := c.KisaIzdanja(izdano)
	if err != nil {
		log.Printf("pomoćnik, kiša: kiša izdanja se ne da pročitati: %v", err)
	}
	return kisa, err != nil
}

// slivoviIzdanja su međuslivovi kiše izdanja, redom oznaka. Kišomjeri koje
// dnevni model čita pojedinačno (ključ s „kisomjer:”) nisu međuslivovi i ne
// nabrajaju se.
func slivoviIzdanja(kisa map[string]prognoza.DnevniNiz, nazivi map[string]string) []pomocnik.KisaIzdanjaSliva {
	out := []pomocnik.KisaIzdanjaSliva{}
	for _, k := range slices.Sorted(maps.Keys(kisa)) {
		sliv := strings.TrimPrefix(k, prognoza.OborinaKljuc(""))
		if strings.Contains(sliv, ":") {
			continue
		}
		x := pomocnik.KisaIzdanjaSliva{Sliv: sliv, Naziv: nazivi[sliv], Dani: map[int]float64{}}
		for d, mm := range kisa[k] {
			x.Dani[int(d)] = mm
		}
		out = append(out, x)
	}
	return out
}

// slivKartice je međusliv kartice Jače oborine
func slivKartice(s SlivUKisi) pomocnik.KisaKartice {
	out := pomocnik.KisaKartice{Sliv: s.Sliv, Naziv: s.Naziv, Ima: s.Ima,
		ImaPalo72: s.ImaPalo72, ImaDolazi48: s.ImaDolazi48, Nepotpuna: s.NepotpunaOcjena(),
		Palo24: s.Palo24, Palo72: s.Palo72, Dolazi48: s.Dolazi48, Poslije48: ptr(s.Poslije48, s.ImaPoslije48),
		Razina: s.Razina, Oznaka: s.Oznaka, Zasto: s.Zasto, Ucestalost: s.Ucestalost,
		Prag24: s.Pragovi.Dan1, Prag72: s.Pragovi.Dan3, Godina: s.Pragovi.Godina}
	for _, l := range s.Letve {
		out.Porast = append(out.Porast, pomocnik.PorastSliva{Letva: l.Letva, Naziv: l.Naziv, Ima: l.Ima, Cm: l.Cm,
			Dan: l.Dan, Kad: l.Kad})
	}
	return out
}

// Snijeg je snijeg u Alpama kao kartica Snijeg u Alpama: stanje slivova i
// tekst uzbune iz same kartice
func (p PrognozePomocnika) Snijeg(context.Context) (pomocnik.SnijegAlpa, error) {
	if p.s.snijeg == nil {
		return pomocnik.SnijegAlpa{}, pomocnik.NemaPodataka("Snijeg na tlu se na ovom računalu ne prati.")
	}
	slivovi, err := p.s.snijegSlivova()
	if err != nil {
		return pomocnik.SnijegAlpa{}, fmt.Errorf("snijeg na tlu: %w", err)
	}
	return snijegAlpa(slivovi, time.Now()), nil
}

// snijegAlpa slaže snijeg za pomoćnika iz kartice (karticaSnijega): stoji
// li na Naslovnoj, kasne li podaci, uzbuna na vrhu i redak uzbune rijeke
func snijegAlpa(slivovi []snijeg.StanjeSliva, sad time.Time) pomocnik.SnijegAlpa {
	k := karticaSnijega(slivovi, sad, "").Podaci.(SnijegNaslovne)
	out := pomocnik.SnijegAlpa{Slivovi: slivovi, NaNaslovnoj: snijegUkljucen(slivovi), Kasni: k.Kasni,
		UzbunaRijeke: map[string]string{}}
	if k.Alarm != nil {
		out.Uzbuna = &pomocnik.UzbunaSnijega{Naslov: k.Alarm.Naslov, Tekst: k.Alarm.Tekst, Savjet: k.Alarm.Savjet}
	}
	for _, sk := range k.Skupine {
		if sk.Alarm != "" {
			out.UzbunaRijeke[sk.Rijeka] = sk.Alarm
		}
	}
	return out
}

// Led je procjena leda kao stranica Prognoze › Led: isti izvor, ista poruka
// kad procjene nema i isto zadnje opažanje leda uz očitanje letve
func (p PrognozePomocnika) Led(ctx context.Context) (pomocnik.StanjeLeda, error) {
	// ZadnjiLed bez servisa očitanja ne nalazi ništa
	h := &LedPrognozaHandler{izvor: func() *led.Izvor { return p.s.led }, opazanja: p.s.readingService.ZadnjiLed}
	out := pomocnik.StanjeLeda{Postavke: led.PostavkeURadu(), Opazanja: map[string]string{}}
	if p.s.led != nil {
		out.Postavke = p.s.led.Postavke()
	}
	out.Stanja, out.Poruka = h.stanja()
	for _, s := range out.Stanja {
		if o := h.opazanjeLeda(ctx, s); o != "" {
			out.Opazanja[s.Postaja.Kod] = o
		}
	}
	return out, nil
}
