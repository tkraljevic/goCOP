package service

import (
	"context"
	"log"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// Stanje kvara mjernog uređaja za dokumente koji odlaze van programa: akt,
// izvješće u 07:00 i list dnevnika COP-a (Odluke (23. 12. 2026.), „Stadij
// obrane kad je mjerni uređaj u kvaru”). Slučaj se gleda po očitanju:
// vrijednost uređaja pod ručnom oznakom kvara je A, vrijednost uređaja u
// kvaru koji je prepoznao program ili koja čeka ručno očitanje je B, a kad
// se kvar ne da provjeriti, C. Ručno očitanje operatera je bez kvara, i
// usred kvara, osim kad ga je sam označio kao nepouzdano.

// SlucajKvara je slučaj očitanja prema kvaru mjernog uređaja.
type SlucajKvara int

const (
	// BezKvara: uređaj radi ili je očitanje ručno (slučaj 0)
	BezKvara SlucajKvara = iota
	// KvarOznacen: vrijednost uređaja pod ručnom oznakom kvara (slučaj A)
	KvarOznacen
	// KvarNepotvrden: vrijednost uređaja u kvaru koji je prepoznao program,
	// ili koja čeka ručno očitanje (slučaj B)
	KvarNepotvrden
	// KvarNeprovjeren: kvar se trenutno ne da provjeriti (slučaj C)
	KvarNeprovjeren
)

// Razlozi uz slučaj; iste riječi kao na popisu letvi i u alatima, malim slovom.
const (
	RazlogKvaraOperatera   = "mjerni uređaj je u kvaru"
	RazlogVjerojatnogKvara = "mjerni uređaj je vjerojatno u kvaru"
	RazlogVodeIspodDosega  = "voda je vjerojatno ispod dosega mjernog uređaja"
	RazlogCekanjaRucnog    = "mjerni uređaj čeka ručno očitanje"
	RazlogProvjeraNeRadi   = "provjera kvara trenutno ne radi"
)

// StanjeOcitanja je slučaj jednog očitanja i kratki razlog.
type StanjeOcitanja struct {
	Slucaj SlucajKvara
	Razlog string
}

// Dodatak je kratki dodatak iza vrijednosti: „nije potvrđeno” (B) ili „nije
// provjereno” (C); prazno inače.
func (s StanjeOcitanja) Dodatak() string {
	switch s.Slucaj {
	case KvarNepotvrden:
		return "nije potvrđeno"
	case KvarNeprovjeren:
		return "nije provjereno"
	}
	return ""
}

// Napomena je napomena uz vodostaj u dokumentu: u A razlog, u B i C dodatak
// i razlog („nije potvrđeno: mjerni uređaj je vjerojatno u kvaru”); prazno
// bez kvara.
func (s StanjeOcitanja) Napomena() string {
	switch s.Slucaj {
	case KvarOznacen:
		return s.Razlog
	case KvarNepotvrden, KvarNeprovjeren:
		return s.Dodatak() + ": " + s.Razlog
	}
	return ""
}

// NapomenaKvara javlja je li n napomena koju dokument piše uz kvar mjernog
// uređaja (Napomena), a ne tekst koji je netko sam upisao.
func NapomenaKvara(n string) bool {
	return n == RazlogKvaraOperatera || strings.HasPrefix(n, StanjeOcitanja{Slucaj: KvarNepotvrden}.Dodatak()+": ") ||
		strings.HasPrefix(n, StanjeOcitanja{Slucaj: KvarNeprovjeren}.Dodatak()+": ")
}

// KvarLetve je stanje kvara jedne letve u razdoblju dokumenta, pročitano
// jednom za cijeli dokument; Za iz njega daje slučaj svakog očitanja, a
// UTrenutku slučaj trenutka dokumenta. Nula vrijednost je bez provjere: sva
// očitanja su bez kvara, kao prije.
type KvarLetve struct {
	provjereno bool
	oznake     []models.KvarUredjaja
	kvarovi    []prepoznatKvar // kvarovi koje je prepoznao program u razdoblju dokumenta, i oni koji su prestali
	cekaOd     time.Time       // od kada vrijednosti uređaja čekaju ručno očitanje; nula kad ne čekaju
	greska     bool
}

// prepoznatKvar su puni sati od od do do u kojima je program prepoznao kvar.
type prepoznatKvar struct {
	od, do time.Time
	razlog string
}

// satOcitanja je puni sat kojem očitanje pripada, kao u prognozi i na
// popisu krajnosti (podOznakom): najbliži, a na pola sata kasniji. Ručne
// oznake i prepoznati kvarovi vode se po punim satima.
func satOcitanja(t time.Time) time.Time { return t.Add(30 * time.Minute).Truncate(time.Hour) }

// podOznakom javlja je li puni sat sat pod ručnom oznakom kvara, od njezina
// početka do kraja, uključivo.
func (k KvarLetve) podOznakom(sat time.Time) bool {
	for _, z := range k.oznake {
		if !sat.Before(z.Od) && (z.Do == nil || !sat.After(*z.Do)) {
			return true
		}
	}
	return false
}

// uredjajU je stanje mjernog uređaja u trenutku t: ručna oznaka (A) i kvar
// koji je prepoznao program (B) po punom satu, čekanje ručnog očitanja (B)
// po točnom vremenu.
func (k KvarLetve) uredjajU(t time.Time) StanjeOcitanja {
	sat := satOcitanja(t)
	if k.podOznakom(sat) {
		return StanjeOcitanja{Slucaj: KvarOznacen, Razlog: RazlogKvaraOperatera}
	}
	for _, kv := range k.kvarovi {
		if !sat.Before(kv.od) && !sat.After(kv.do) {
			return StanjeOcitanja{Slucaj: KvarNepotvrden, Razlog: kv.razlog}
		}
	}
	if !k.cekaOd.IsZero() && !t.Before(k.cekaOd) {
		return StanjeOcitanja{Slucaj: KvarNepotvrden, Razlog: RazlogCekanjaRucnog}
	}
	return StanjeOcitanja{}
}

// Za je slučaj očitanja o. Kvar koji je provjera našla ima prednost pred
// greškom druge provjere. Ručno očitanje je bez kvara, osim kad ga je
// operater označio kao nepouzdano (ne prolazi VodostajZaStadij), a uređaj je
// tada u kvaru: takvo dokument ne uzima sam (Odluke (23. 12. 2026.)). Stari
// zapis uz prevelik ispravak je slučaj B, kao na stranici letve.
func (k KvarLetve) Za(o models.Reading) StanjeOcitanja {
	if !k.provjereno {
		return StanjeOcitanja{}
	}
	s := k.uredjajU(o.MeasuredAt)
	if o.Source == models.ReadingSourceManual {
		if o.VodostajZaStadij() || s.Slucaj == BezKvara {
			return StanjeOcitanja{}
		}
		return s
	}
	switch {
	case s.Slucaj != BezKvara:
		return s
	case prevelikIspravak(o):
		return StanjeOcitanja{Slucaj: KvarNepotvrden, Razlog: RazlogVjerojatnogKvara}
	case k.greska:
		return StanjeOcitanja{Slucaj: KvarNeprovjeren, Razlog: RazlogProvjeraNeRadi}
	}
	return StanjeOcitanja{}
}

// UTrenutku je slučaj trenutka dokumenta t (07:00 izvješća, kraj dana
// lista), i kad očitanja nema: A kad ručna oznaka pokriva njegov puni sat,
// B kad vrijednosti uređaja tada čekaju ručno očitanje; inače bez kvara.
func (k KvarLetve) UTrenutku(t time.Time) StanjeOcitanja {
	switch {
	case !k.provjereno:
	case k.podOznakom(satOcitanja(t)):
		return StanjeOcitanja{Slucaj: KvarOznacen, Razlog: RazlogKvaraOperatera}
	case !k.cekaOd.IsZero() && !t.Before(k.cekaOd):
		return StanjeOcitanja{Slucaj: KvarNepotvrden, Razlog: RazlogCekanjaRucnog}
	}
	return StanjeOcitanja{}
}

// vodostajUzKvar bira očitanje za izvješće ili list (Odluke
// (23. 12. 2026.)). Najprije se gleda očitanje koje bi dokument uzeo i bez
// provjere kvara: prvo po bolje. Kad ni ono ni trenutak dokumenta nisu u
// kvaru, ono je izbor, kao prije. Inače prednost ima ručno očitanje iz
// razdoblja dokumenta (uRazdoblju), opet prvo po bolje. Bez njega u C
// ostaje isto očitanje uz „nije provjereno”, u B vodostaja nema, a u A se
// uzme dobro očitanje uređaja iz razdoblja, ako ga ima. uz je slučaj koji
// dokument navodi uz broj, ili kao razlog kad broja nema; bez kvara je
// prazan, i kad je očitanja uopće nema.
func vodostajUzKvar(rds []models.Reading, k KvarLetve, trenutak StanjeOcitanja,
	bolje func(a, b *models.Reading) bool, uRazdoblju func(*models.Reading) bool) (izbor *models.Reading, uz StanjeOcitanja) {
	kandidat, s := prvoOcitanje(rds, k, bolje, func(*models.Reading, StanjeOcitanja) bool { return true })
	kvar := kvarIzbora(kandidat, s, trenutak)
	if kvar.Slucaj == BezKvara {
		return kandidat, StanjeOcitanja{}
	}
	rucno, _ := prvoOcitanje(rds, k, bolje, func(r *models.Reading, s StanjeOcitanja) bool {
		return r.Source == models.ReadingSourceManual && s.Slucaj == BezKvara && uRazdoblju(r)
	})
	switch {
	case rucno != nil:
		return rucno, StanjeOcitanja{}
	case kvar.Slucaj == KvarNeprovjeren:
		return kandidat, kvar
	case kvar.Slucaj == KvarNepotvrden:
		return nil, kvar
	}
	// dobro očitanje uređaja prije ili poslije ručne oznake kvara
	dobro, _ := prvoOcitanje(rds, k, bolje, func(r *models.Reading, s StanjeOcitanja) bool { return !s.preskace() && uRazdoblju(r) })
	return dobro, kvar
}

// kvarIzbora je kvar po kojem dokument bira vodostaj: kvar očitanja
// kandidat, a kad kandidata nema ili je dobar, kvar trenutka dokumenta.
func kvarIzbora(kandidat *models.Reading, s, trenutak StanjeOcitanja) StanjeOcitanja {
	if kandidat == nil || (!s.preskace() && trenutak.preskace()) {
		return trenutak
	}
	return s
}

// prvoOcitanje je prvo očitanje po bolje među onima s vodostajem koja uzmi
// prima, i njegovo stanje kvara; nil kad takvog nema.
func prvoOcitanje(rds []models.Reading, k KvarLetve, bolje func(a, b *models.Reading) bool,
	uzmi func(*models.Reading, StanjeOcitanja) bool) (prvo *models.Reading, stanje StanjeOcitanja) {
	for i := range rds {
		r := &rds[i]
		if r.LevelCm == nil {
			continue
		}
		if s := k.Za(*r); uzmi(r, s) && (prvo == nil || bolje(r, prvo)) {
			prvo, stanje = r, s
		}
	}
	return prvo, stanje
}

// preskace javlja da dokument broj ne uzima sam: A ili B.
func (s StanjeOcitanja) preskace() bool { return s.Slucaj == KvarOznacen || s.Slucaj == KvarNepotvrden }

// prevelikIspravak javlja je li automatsko očitanje upisano uz ispravak
// veći od models.NajveciIspravak (models.StanjeIspravka.PrevelikIspravak):
// takav se više ne upisuje, ali stari zapisi ostaju.
func prevelikIspravak(o models.Reading) bool {
	if o.LevelCm == nil || o.SirovoCm == nil {
		return false
	}
	d := *o.LevelCm - *o.SirovoCm
	return d > models.NajveciIspravak || -d > models.NajveciIspravak
}

// MjerilaKvara daje kvarove mjernog uređaja koje je prepoznao program
// (plato.Procjenitelj).
type MjerilaKvara interface {
	KvaroviRazdoblja(ctx context.Context, sifra string, od, do time.Time) ([]plato.Kvar, error)
	Izuzeta(ctx context.Context, sifra string) bool
}

// CekanjaRucnog kaže čekaju li vrijednosti uređaja letve ručno očitanje
// (repository.ReadingRepository).
type CekanjaRucnog interface {
	CekanjeRucnog(ctx context.Context, sifra string, sada time.Time) (models.CekanjeRucnog, error)
}

// ProvjeraKvara čita stanje kvara letve za dokumente. Bez nje (nil)
// dokumenti ostaju kakvi su bili. Izuzeta letva (elektrana, ustava, crpna
// stanica) nema kvarova koje prepoznaje program, ali ima ručne oznake i
// čekanje ručnog očitanja.
type ProvjeraKvara struct {
	mjerila MjerilaKvara
	oznake  OznakeKvara
	cekanja CekanjaRucnog
	sada    func() time.Time
}

// NovaProvjeraKvara slaže provjeru; svaki dio smije biti nil. Oznake su
// ručne oznake kvara (repository.KvarUredjajaRepository.ZaLetvu).
func NovaProvjeraKvara(mjerila MjerilaKvara, oznake OznakeKvara, cekanja CekanjaRucnog) *ProvjeraKvara {
	return &ProvjeraKvara{mjerila: mjerila, oznake: oznake, cekanja: cekanja, sada: time.Now}
}

// Sada je trenutak provjere: vrijeme na satu, ili ono koje je zadao test.
func (p *ProvjeraKvara) Sada() time.Time {
	if p == nil {
		return time.Now()
	}
	return p.sada()
}

// Letve je stanje kvara letve st za dokument koji gleda očitanja od od do
// do. Prepoznati kvarovi traže se u cijelom razdoblju i u očitanjima
// poslije njega (krajCitanja), jer se kvar često vidi tek kasnije (list se
// osvježi i sutra); početak kvara traži se i prije od. Greška čitanja ne
// zaustavlja dokument: zapiše se u dnevnik programa, a očitanja uređaja
// koja nisu u kvaru dobiju slučaj C. Letva čija svojstva nisu naučena i
// arhiva koja se ne da čitati daju slučaj C.
func (p *ProvjeraKvara) Letve(ctx context.Context, st *models.Station, od, do time.Time) KvarLetve {
	if p == nil || st == nil || st.Code == "" {
		return KvarLetve{}
	}
	oznake, bezOznaka := p.oznakeLetve(ctx, st.Code)
	cekaOd, bezCekanja := p.cekanjeOd(ctx, st.Code)
	kvarovi, bezKvarova := p.prepoznatiKvarovi(ctx, st.Code, od, krajCitanja(do, p.sada()))
	return KvarLetve{provjereno: true, oznake: oznake, kvarovi: kvarovi, cekaOd: cekaOd, greska: bezOznaka || bezCekanja || bezKvarova}
}

// oznakeLetve su ručne oznake kvara letve i je li ih se dalo pročitati.
func (p *ProvjeraKvara) oznakeLetve(ctx context.Context, sifra string) ([]models.KvarUredjaja, bool) {
	if p.oznake == nil {
		return nil, false
	}
	oz, err := p.oznake(ctx, sifra)
	if err != nil {
		log.Printf("oznake kvara letve %s se ne daju pročitati: %v", sifra, err)
		return nil, true
	}
	return oz, false
}

// cekanjeOd je od kada vrijednosti uređaja letve čekaju ručno očitanje; nula
// kad ne čekaju. greska javlja da se čekanje nije dalo pročitati.
func (p *ProvjeraKvara) cekanjeOd(ctx context.Context, sifra string) (od time.Time, greska bool) {
	if p.cekanja == nil {
		return time.Time{}, false
	}
	c, err := p.cekanja.CekanjeRucnog(ctx, sifra, p.sada())
	if err != nil {
		log.Printf("čekanje ručnog očitanja letve %s se ne da pročitati: %v", sifra, err)
		return time.Time{}, true
	}
	if !c.Ceka() {
		return time.Time{}, false
	}
	return c.Od, false
}

// prepoznatiKvarovi su kvarovi letve koje je prepoznao program u očitanjima
// od od do do, bez ručnih oznaka; greska javlja da se kvar nije dao
// provjeriti.
func (p *ProvjeraKvara) prepoznatiKvarovi(ctx context.Context, sifra string, od, do time.Time) (out []prepoznatKvar, greska bool) {
	if p.mjerila == nil || p.mjerila.Izuzeta(ctx, sifra) {
		return nil, false
	}
	kv, err := p.mjerila.KvaroviRazdoblja(ctx, sifra, od, do)
	if err != nil {
		log.Printf("kvar mjernog uređaja letve %s se ne da provjeriti: %v", sifra, err)
	}
	for _, x := range kv {
		if x.Oznaka == nil {
			out = append(out, prepoznatKvar{od: x.Od, do: x.Do, razlog: razlogPrepoznatog(x)})
		}
	}
	return out, err != nil
}

// krajCitanja je do kada se čitaju očitanja za kvar dokumenta koji
// završava u do. Kvar se često prepozna tek iz kasnijih očitanja (uređaj
// stoji satima), pa se čita do sada, ali najviše ProzorStanja iza do, da
// starom dokumentu granica čitanja unatrag ne odreže njegov dan.
func krajCitanja(do, sada time.Time) time.Time {
	kraj := do.Add(plato.ProzorStanja)
	if sada.Before(kraj) {
		kraj = sada
	}
	if kraj.Before(do) {
		return do
	}
	return kraj
}

// razlogPrepoznatog je razlog uz kvar koji je prepoznao program.
func razlogPrepoznatog(k plato.Kvar) string {
	switch {
	case k.CekaRucno != "":
		return RazlogCekanjaRucnog
	case k.NaDnu:
		return RazlogVodeIspodDosega
	}
	return RazlogVjerojatnogKvara
}
