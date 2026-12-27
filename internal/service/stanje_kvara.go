package service

import (
	"context"
	"log"
	"slices"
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
	// KvarNeprovjeren: kvar nije provjeren, jer provjera ne radi ili nije
	// stigla u roku (slučaj C)
	KvarNeprovjeren
)

// Razlozi uz slučaj; iste riječi kao na popisu letvi i u alatima, malim slovom.
const (
	RazlogKvaraOperatera   = "mjerni uređaj je u kvaru"
	RazlogVjerojatnogKvara = "mjerni uređaj je vjerojatno u kvaru"
	RazlogVodeIspodDosega  = "voda je vjerojatno ispod dosega mjernog uređaja"
	RazlogCekanjaRucnog    = "mjerni uređaj čeka ručno očitanje"
	RazlogNaglogPada       = "mjerni uređaj javlja nagli pad vodostaja"
	RazlogProvjeraNeRadi   = "kvar mjernog uređaja nije provjeren"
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

// uzBroj je napomena uz broj na listu dnevnika: kao Napomena, a kad provjera
// kvara samo ne radi (C), kratko „nije provjereno”.
func (s StanjeOcitanja) uzBroj() string {
	if s.Razlog == RazlogProvjeraNeRadi {
		return s.Dodatak()
	}
	return s.Napomena()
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
	// prijeNepoznato: vidi UredjajLetve
	prijeNepoznato bool
	umjerenje      models.Umjerenje // umjerenje uređaja letve (UzUmjerenje)
}

// prepoznatKvar su puni sati od od do do u kojima je program prepoznao
// kvar; do je nula kad kvar traje (stanje uređaja za popise letava).
type prepoznatKvar struct {
	od, do time.Time
	razlog string
}

// pokriva javlja je li puni sat sat u kvaru.
func (kv prepoznatKvar) pokriva(sat time.Time) bool {
	return !sat.Before(kv.od) && (kv.do.IsZero() || !sat.After(kv.do))
}

// UredjajLetve je ono što provjera kvara zna o letvi osim ručnih oznaka:
// kvarovi koje je prepoznao program, čekanje ručnog očitanja i greška
// čitanja. Popisi letava čitaju ga za više letava odjednom (Uredjaji).
type UredjajLetve struct {
	kvarovi []prepoznatKvar
	cekaOd  time.Time
	greska  bool
	// nepotpuno: vrijedi ono što se dotad znalo, a ostatak nije stigao u
	// roku ili se nije dao pročitati (uredjajPopisa)
	nepotpuno bool
	// prijeNepoznato: ne zna se ni je li letva u ProzorDobrog bila iznad
	// praga (letveZaUredjaj)
	prijeNepoznato bool
}

// nestiglo je stanje uređaja koje nije stiglo u roku: slučaj C.
var nestiglo = UredjajLetve{greska: true}

// Neprovjereno javlja da se stanje uređaja nije dalo do kraja provjeriti
// (nije stiglo u roku, letva još nije naučena ili se nije dalo pročitati),
// pa idući put može biti drukčije i ne smije se dugo pamtiti.
func (u UredjajLetve) Neprovjereno() bool { return u.greska || u.nepotpuno || u.prijeNepoznato }

// nepotvrden javlja da uređaj ima kvar koji je prepoznao program ili čeka
// ručno očitanje (slučaj B).
func (u UredjajLetve) nepotvrden() bool { return len(u.kvarovi) > 0 || !u.cekaOd.IsZero() }

// KvarIz slaže stanje kvara letve iz ručnih oznaka i stanja uređaja;
// greskaOznaka javlja da se ručne oznake nisu dale pročitati.
func KvarIz(oznake []models.KvarUredjaja, greskaOznaka bool, u UredjajLetve) KvarLetve {
	return KvarLetve{provjereno: true, oznake: oznake, kvarovi: u.kvarovi, cekaOd: u.cekaOd, greska: greskaOznaka || u.greska, prijeNepoznato: u.prijeNepoznato}
}

// UzUmjerenje je stanje kvara letve čiji uređaj ima umjerenje u: bez njega
// bi se preračunavanje s uređaja na letvu vidjelo kao ispravak po ručnom, a
// svako očitanje uz razliku veću od models.NajveciIspravak kao kvar.
func (k KvarLetve) UzUmjerenje(u models.Umjerenje) KvarLetve {
	k.umjerenje = u
	return k
}

// Neprovjeren javlja da se kvar letve ne da provjeriti (oznake ili stanje
// uređaja se nisu dali pročitati): vrijednosti uređaja izvan poznatog
// kvara su tada slučaj C.
func (k KvarLetve) Neprovjeren() bool { return k.greska }

// PodOznakom javlja je li očitanje o vrijednost uređaja pod ručnom oznakom
// kvara (slučaj A), kao Za.
func (k KvarLetve) PodOznakom(o models.Reading) bool {
	return o.Source != models.ReadingSourceManual && k.podOznakom(o.MeasuredAt)
}

// satOcitanja je puni sat kojem očitanje pripada, kao u prognozi: najbliži,
// a na pola sata kasniji. Prepoznati kvarovi vode se po punim satima.
func satOcitanja(t time.Time) time.Time { return t.Add(30 * time.Minute).Truncate(time.Hour) }

// podOznakom javlja je li trenutak t pod ručnom oznakom kvara, istim
// pravilom kao u prognozi (models.RazdobljeKvara.PokrivaOcitanje).
func (k KvarLetve) podOznakom(t time.Time) bool {
	_, ima := k.oznacenOd(t)
	return ima
}

// oznacenOd je početak ručne oznake kvara koja pokriva trenutak t,
// najraniji kad ih je više; ima je netočno kad ga ne pokriva nijedna.
func (k KvarLetve) oznacenOd(t time.Time) (od time.Time, ima bool) {
	for _, z := range k.oznake {
		if z.PokrivaOcitanje(t) && (!ima || z.Od.Before(od)) {
			od, ima = z.Od, true
		}
	}
	return od, ima
}

// uredjajU je stanje mjernog uređaja u trenutku t: ručna oznaka (A) do
// minute u kojoj je zatvorena, kvar koji je prepoznao program (B) po punom
// satu, čekanje ručnog očitanja (B) po točnom vremenu.
func (k KvarLetve) uredjajU(t time.Time) StanjeOcitanja {
	if k.podOznakom(t) {
		return StanjeOcitanja{Slucaj: KvarOznacen, Razlog: RazlogKvaraOperatera}
	}
	sat := satOcitanja(t)
	for _, kv := range k.kvarovi {
		if kv.pokriva(sat) {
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
	case k.prevelikIspravak(o):
		return StanjeOcitanja{Slucaj: KvarNepotvrden, Razlog: RazlogVjerojatnogKvara}
	case k.greska:
		return StanjeOcitanja{Slucaj: KvarNeprovjeren, Razlog: RazlogProvjeraNeRadi}
	}
	return StanjeOcitanja{}
}

// UTrenutku je slučaj trenutka dokumenta t (07:00 izvješća, kraj dana
// lista), i kad očitanja nema: A kad ga pokriva ručna oznaka, B kad
// vrijednosti uređaja tada čekaju ručno očitanje; inače bez kvara.
func (k KvarLetve) UTrenutku(t time.Time) StanjeOcitanja {
	switch {
	case !k.provjereno:
	case k.podOznakom(t):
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
// uzme dobro očitanje uređaja iz razdoblja, ako ga ima; kad se za njega kvar
// ne da provjeriti, slučaj je C, a razlog ostaje oznaka. uz je slučaj koji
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
	return dobroUzOznaku(rds, k, kvar, bolje, uRazdoblju)
}

// dobroUzOznaku je izbor vodostajUzKvar u slučaju A bez ručnog očitanja:
// dobro očitanje uređaja prije ili poslije ručne oznake kvara, uz razlog
// oznaku. Kad se ne zna je li uređaj i tada bio u kvaru, slučaj je C, pa
// dokument uz razlog piše „nije provjereno”.
func dobroUzOznaku(rds []models.Reading, k KvarLetve, oznaka StanjeOcitanja,
	bolje func(a, b *models.Reading) bool, uRazdoblju func(*models.Reading) bool) (*models.Reading, StanjeOcitanja) {
	dobro, stanje := prvoOcitanje(rds, k, bolje, func(r *models.Reading, s StanjeOcitanja) bool { return !s.preskace() && uRazdoblju(r) })
	if stanje.Slucaj == KvarNeprovjeren {
		oznaka.Slucaj = KvarNeprovjeren
	}
	return dobro, oznaka
}

// kvarIzbora je kvar po kojem dokument bira vodostaj: kvar očitanja
// kandidat, a kad kandidata nema ili je dobar, kvar trenutka dokumenta.
func kvarIzbora(kandidat *models.Reading, s, trenutak StanjeOcitanja) StanjeOcitanja {
	if kandidat == nil || (!s.preskace() && trenutak.preskace()) {
		return trenutak
	}
	return s
}

// novije je izbor za list dnevnika: kasnije očitanje, a od dva iz istog
// trenutka ono koje je rucnoIspred.
func novije(a, b *models.Reading) bool {
	return a.MeasuredAt.After(b.MeasuredAt) || a.MeasuredAt.Equal(b.MeasuredAt) && rucnoIspred(a, b)
}

// blizeTrenutku je izbor za izvješće: očitanje bliže trenutku t, a od dva
// jednako blizu ono koje je rucnoIspred.
func blizeTrenutku(t time.Time) func(a, b *models.Reading) bool {
	return func(a, b *models.Reading) bool {
		ra, rb := razmak(a.MeasuredAt, t), razmak(b.MeasuredAt, t)
		return ra < rb || ra == rb && rucnoIspred(a, b)
	}
}

// rucnoIspred javlja da od dva inače jednako dobra očitanja dokument uzima
// a: ručno ide ispred vrijednosti uređaja, a iza nje je ono koje je operater
// označio kao nepouzdano. Baza očitanja iz istog trenutka vraća bez reda, pa
// bi inače odlučilo koje je prvo upisano.
func rucnoIspred(a, b *models.Reading) bool { return redIzbora(a) < redIzbora(b) }

// redIzbora je mjesto očitanja među istodobnima, od nule.
func redIzbora(r *models.Reading) int {
	switch {
	case !r.VodostajZaStadij():
		return 2
	case r.Source == models.ReadingSourceManual:
		return 0
	}
	return 1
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

// Dobro javlja je li očitanje o dobro za stadij letve čiji je uređaj u
// kvaru: samo nije ni A ni B, isto pravilo kao kad dokument bira broj
// (vodostajUzKvar).
func (k KvarLetve) Dobro(o models.Reading) bool { return !k.Za(o).preskace() }

// UredjajOznacen javlja je li uređaj letve pod ručnom oznakom kvara, gledano
// iz zadnjeg očitanja zadnje: ono je pod oznakom (A), ili oznaka pokriva
// sada, a zadnje je prije nje, pa uređaj od oznake šuti. Ručno očitanje
// poslije početka te oznake vrijedi kao i dosad; oznaka koja je već
// zatvorena o sadašnjem kvaru ne govori ništa.
func (k KvarLetve) UredjajOznacen(zadnje models.Reading, sada time.Time) bool {
	if k.Za(zadnje).Slucaj == KvarOznacen {
		return true
	}
	od, traje := k.oznacenOd(sada)
	return traje && satOcitanja(zadnje.MeasuredAt).Before(od)
}

// preskace javlja da dokument broj ne uzima sam: A ili B.
func (s StanjeOcitanja) preskace() bool { return s.Slucaj == KvarOznacen || s.Slucaj == KvarNepotvrden }

// prevelikIspravak javlja je li automatsko očitanje upisano uz ispravak
// veći od models.NajveciIspravak (models.StanjeIspravka.PrevelikIspravak):
// takav se više ne upisuje, ali stari zapisi ostaju. Preračunavanje po
// umjerenju letve nije ispravak.
func (k KvarLetve) prevelikIspravak(o models.Reading) bool {
	return models.StanjeIspravka{PomakCm: o.IspravakPoRucnom(k.umjerenje)}.PrevelikIspravak()
}

// MjerilaKvara daje kvarove mjernog uređaja koje je prepoznao program
// (plato.Procjenitelj): kvar koji traje za popise letava i sve kvarove
// razdoblja za dokumente.
type MjerilaKvara interface {
	Stanje(ctx context.Context, sifra string) (*plato.Kvar, error)
	KvaroviRazdoblja(ctx context.Context, sifra string, od, do time.Time) ([]plato.Kvar, error)
	Izuzeta(ctx context.Context, sifra string) bool
}

// CekanjaRucnog kaže čekaju li vrijednosti uređaja letve ručno očitanje
// (repository.ReadingRepository).
type CekanjaRucnog interface {
	CekanjeRucnog(ctx context.Context, sifra string, sada time.Time) (models.CekanjeRucnog, error)
}

// ProvjeraKvara čita stanje kvara letve za dokumente i popise letava. Bez
// nje (nil) dokumenti i popisi ostaju kakvi su bili. Izuzeta letva
// (elektrana, ustava, crpna stanica) nema kvarova koje prepoznaje program,
// ali ima ručne oznake i čekanje ručnog očitanja.
type ProvjeraKvara struct {
	mjerila   MjerilaKvara
	oznake    OznakeKvara
	cekanja   CekanjaRucnog
	sveOznake SveOznakeKvara
	dobra     DobraOcitanja
	sada      func() time.Time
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
	oz, greska := p.oznakeLetve(ctx, st.Code)
	return KvarIz(oz, greska, p.uredjajRazdoblja(ctx, st.Code, od, krajCitanja(do, p.sada()))).UzUmjerenje(st.Umjerenje())
}

// samoOznake je stanje kvara letve samo po ručnim oznakama operatera, bez
// onoga što prepoznaje program; Neprovjeren kaže da se oznake ne daju
// pročitati.
func (p *ProvjeraKvara) samoOznake(ctx context.Context, sifra string) KvarLetve {
	oz, greska := p.oznakeLetve(ctx, sifra)
	return KvarIz(oz, greska, UredjajLetve{})
}

// uredjajRazdoblja je stanje uređaja letve bez ručnih oznaka u očitanjima
// od od do do: čekanje ručnog očitanja i svi kvarovi koje je prepoznao
// program, i oni koji su prestali. Nenaučenu letvu uči (najviše
// plato.UcenjeZaDokument), pa ga popisi čitaju samo unutar roka.
func (p *ProvjeraKvara) uredjajRazdoblja(ctx context.Context, sifra string, od, do time.Time) UredjajLetve {
	return p.uzKvaroveRazdoblja(ctx, sifra, od, do, p.cekanje(ctx, sifra))
}

// uzKvaroveRazdoblja je stanje u s dodanim kvarovima koje je program
// prepoznao u očitanjima letve od od do do.
func (p *ProvjeraKvara) uzKvaroveRazdoblja(ctx context.Context, sifra string, od, do time.Time, u UredjajLetve) UredjajLetve {
	if !p.provjerava(ctx, sifra) {
		return u
	}
	kv, err := p.mjerila.KvaroviRazdoblja(ctx, sifra, od, do)
	if err != nil {
		log.Printf("kvar mjernog uređaja letve %s se ne da provjeriti: %v", sifra, err)
		u.greska = true
	}
	for _, x := range kv {
		if x.Oznaka == nil {
			u.kvarovi = append(u.kvarovi, prepoznatKvar{od: x.Od, do: x.Do, razlog: razlogPrepoznatog(x)})
		}
	}
	return p.uzPadove(ctx, sifra, od, do, u)
}

// padoviMjerila je prepoznavanje koje zna i nagle padove kroz prag obrane
// koje ništa ne potvrđuje (plato.Procjenitelj.PadoviStadija).
type padoviMjerila interface {
	PadoviStadija(ctx context.Context, sifra string, od, do time.Time) ([]plato.Pad, error)
}

// uzPadove je stanje u s dodanim naglim padovima letve u očitanjima od od do
// do. Pad je slučaj B kao i prepoznat kvar: stadij ostaje iz zadnjeg dobrog
// očitanja, uz „nije potvrđeno”, dok ga operater ne potvrdi ručnim
// očitanjem ili uređaj ne označi u kvaru. Na prognozu i arhivu ne utječe.
func (p *ProvjeraKvara) uzPadove(ctx context.Context, sifra string, od, do time.Time, u UredjajLetve) UredjajLetve {
	m, ok := p.mjerila.(padoviMjerila)
	if !ok || u.greska {
		return u
	}
	padovi, err := m.PadoviStadija(ctx, sifra, od, do)
	if err != nil {
		log.Printf("nagli pad vodostaja letve %s se ne da provjeriti: %v", sifra, err)
		u.greska = true
	}
	for _, x := range padovi {
		k := prepoznatKvar{od: x.Od, do: x.Do, razlog: RazlogNaglogPada}
		if x.Traje {
			k.do = time.Time{}
		}
		u.kvarovi = append(u.kvarovi, k)
	}
	return u
}

// Trenutno je stanje kvara letve st sada, za stranicu letve i izvješće
// letve, s kvarovima koje je program prepoznao u očitanjima od od, i onima
// koji su prestali: lažni sati iz kvara ostaju nepotvrđeni i kad uređaj
// opet radi. Stranica ne čeka učenje: letva koja još nije naučena je
// slučaj C.
func (p *ProvjeraKvara) Trenutno(ctx context.Context, st *models.Station, od time.Time) KvarLetve {
	if p == nil || st == nil || st.Code == "" {
		return KvarLetve{}
	}
	oz, greska := p.oznakeLetve(ctx, st.Code)
	u := p.cekanje(ctx, st.Code)
	switch p.naucenost(ctx, st.Code) {
	case plato.Naucena:
		u = p.uzKvaroveRazdoblja(ctx, st.Code, od, p.sada(), u)
	case plato.Nenaucena:
		u.greska = true
	}
	return KvarIz(oz, greska, u).UzUmjerenje(st.Umjerenje())
}

// naucenostKvara je prepoznavanje koje zna je li letva naučena
// (plato.Procjenitelj.Naucenost). Prepoznavanje bez toga vrijedi kao
// naučeno.
type naucenostKvara interface {
	Naucenost(ctx context.Context, sifra string) plato.Naucenost
}

// naucenost je koliko prepoznavanje zna o letvi; izuzeta letva i računalo
// bez prepoznavanja kvar ne provjeravaju, pa vrijede kao bez arhive.
func (p *ProvjeraKvara) naucenost(ctx context.Context, sifra string) plato.Naucenost {
	if !p.provjerava(ctx, sifra) {
		return plato.BezArhive
	}
	if n, ok := p.mjerila.(naucenostKvara); ok {
		return n.Naucenost(ctx, sifra)
	}
	return plato.Naucena
}

// BezKvara su očitanja letve sifra bez vrijednosti mjernog uređaja u kvaru
// (ručna oznaka, prepoznati kvar, nagli pad, čekanje ručnog očitanja ili
// prevelik ispravak). ok je netočno kad se za neko očitanje uređaja kvar ne
// da provjeriti: tada se ne zna koja su očitanja dobra.
func (p *ProvjeraKvara) BezKvara(ctx context.Context, sifra string, umjerenje models.Umjerenje, sva []models.Reading) (dobra []models.Reading, ok bool) {
	odUredjaja := func(o models.Reading) bool { return o.Source != models.ReadingSourceManual }
	if p == nil || sifra == "" || !slices.ContainsFunc(sva, odUredjaja) {
		return sva, true
	}
	k := p.Trenutno(ctx, &models.Station{Code: sifra}, najranijeVrijeme(sva)).UzUmjerenje(umjerenje)
	return filtrirajBezKvara(sva, k)
}

// najranijeVrijeme je najstariji trenutak mjerenja u nepraznom popisu očitanja.
func najranijeVrijeme(sva []models.Reading) time.Time {
	od := sva[0].MeasuredAt
	for _, o := range sva[1:] {
		if o.MeasuredAt.Before(od) {
			od = o.MeasuredAt
		}
	}
	return od
}

// filtrirajBezKvara izbacuje vrijednosti mjernog uređaja u kvaru (A ili B);
// ručna očitanja ostaju, a neprovjereno očitanje uređaja (C) vraća false.
func filtrirajBezKvara(sva []models.Reading, k KvarLetve) ([]models.Reading, bool) {
	out := make([]models.Reading, 0, len(sva))
	for _, o := range sva {
		if o.Source == models.ReadingSourceManual {
			out = append(out, o)
			continue
		}
		switch k.Za(o).Slucaj {
		case KvarNeprovjeren:
			return nil, false
		case BezKvara:
			out = append(out, o)
		}
	}
	return out, true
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

// provjerava javlja prepoznaje li program kvar uređaja letve: ne na
// računalu bez prepoznavanja ni na izuzetoj letvi.
func (p *ProvjeraKvara) provjerava(ctx context.Context, sifra string) bool {
	return p.mjerila != nil && !p.mjerila.Izuzeta(ctx, sifra)
}

// cekanje je stanje uređaja letve samo s čekanjem ručnog očitanja; ono
// vrijedi i za izuzetu letvu.
func (p *ProvjeraKvara) cekanje(ctx context.Context, sifra string) UredjajLetve {
	var u UredjajLetve
	if p.cekanja == nil {
		return u
	}
	c, err := p.cekanja.CekanjeRucnog(ctx, sifra, p.sada())
	if err != nil {
		log.Printf("čekanje ručnog očitanja letve %s se ne da pročitati: %v", sifra, err)
		u.greska = true
	} else if c.Ceka() {
		u.cekaOd = c.Od
	}
	return u
}

// uzKvarKojiTraje je stanje u s dodanim kvarom koji je prepoznao program i
// koji traje, i naglim padovima (uzPadove). Letva koja još nije naučena je slučaj C; računalo bez arhive
// kvar ne prepoznaje (BezProvjere).
func (p *ProvjeraKvara) uzKvarKojiTraje(ctx context.Context, sifra string, u UredjajLetve) UredjajLetve {
	switch p.naucenost(ctx, sifra) {
	case plato.BezArhive:
		return u
	case plato.Nenaucena:
		u.greska = true
		return u
	}
	kv, err := p.mjerila.Stanje(ctx, sifra)
	if err != nil {
		log.Printf("kvar mjernog uređaja letve %s se ne da provjeriti: %v", sifra, err)
		u.greska = true
	} else if kv != nil && kv.Oznaka == nil {
		u.kvarovi = []prepoznatKvar{{od: kv.Pocetak(), razlog: razlogPrepoznatog(*kv)}}
	}
	sada := p.sada()
	return p.uzPadove(ctx, sifra, sada.Add(-ProzorDobrog), sada, u)
}

// uredjajPopisa je stanje uređaja letve bez ručnih oznaka za popise letava:
// čekanje ručnog očitanja, kvar koji traje, a letvi u B i svi kvarovi koje
// je program prepoznao u ProzorDobrog. Iz njih se traži zadnje dobro
// očitanje, pa popis i stranica letve (Trenutno) nađu isto. Što se već zna
// javlja se odmah: najprije da letva čeka ručno očitanje, pa kvar koji
// traje. Ako ostatak ne stigne u roku, vrijedi to. Letva koja čeka ručno
// očitanje tako ne ostane bez stadija zadnjeg dobrog očitanja ni kad
// provjera kvara kasni.
func (p *ProvjeraKvara) uredjajPopisa(ctx context.Context, sifra string, javi func(UredjajLetve)) UredjajLetve {
	u := p.uredjajSada(ctx, sifra, javi)
	if !u.nepotvrden() {
		return u
	}
	return p.uzRanijeKvarove(ctx, sifra, u, javi)
}

// uredjajZida je uredjajPopisa koji ranije kvarove čita svakoj letvi, i
// onoj čiji uređaj sada radi: svako očitanje na zidu ima svoj slučaj.
func (p *ProvjeraKvara) uredjajZida(ctx context.Context, sifra string, javi func(UredjajLetve)) UredjajLetve {
	return p.uzRanijeKvarove(ctx, sifra, p.uredjajSada(ctx, sifra, javi), javi)
}

// uredjajSada je stanje uređaja letve bez ručnih oznaka i bez kvarova koji
// su prestali: čekanje ručnog očitanja, koje javi odmah, i kvar koji traje.
func (p *ProvjeraKvara) uredjajSada(ctx context.Context, sifra string, javi func(UredjajLetve)) UredjajLetve {
	u := p.cekanje(ctx, sifra)
	p.javiCekanje(u, javi)
	return p.uzKvarKojiTraje(ctx, sifra, u)
}

// uzRanijeKvarove je stanje u s dodanim svim kvarovima koje je program
// prepoznao u ProzorDobrog. Dok ih čita, i kad se ne daju pročitati,
// vrijedi u, označeno kao nepotpuno.
func (p *ProvjeraKvara) uzRanijeKvarove(ctx context.Context, sifra string, u UredjajLetve, javi func(UredjajLetve)) UredjajLetve {
	if u.greska || p.naucenost(ctx, sifra) != plato.Naucena {
		return u
	}
	u.nepotpuno = true
	javi(u)
	sada := p.sada()
	r := p.uzKvaroveRazdoblja(ctx, sifra, sada.Add(-ProzorDobrog), sada, UredjajLetve{})
	if r.greska {
		return u
	}
	u.kvarovi, u.nepotpuno = slices.Concat(u.kvarovi, r.kvarovi), false
	return u
}

// javiCekanje javlja da letva čeka ručno očitanje prije nego što se zna
// ima li uređaj i kvar; dotad su ostale njegove vrijednosti slučaj C.
func (p *ProvjeraKvara) javiCekanje(u UredjajLetve, javi func(UredjajLetve)) {
	if !u.cekaOd.IsZero() {
		u.greska, u.nepotpuno = true, true
		javi(u)
	}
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
