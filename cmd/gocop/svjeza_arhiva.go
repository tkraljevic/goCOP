package main

// Svježa arhiva: računalo koje preuzima izvore jednom dnevno, u prvom krugu
// nakon ponoći, uloži završene dane u arhivsko stablo — vodostaje letvi
// čvor koji preuzima vodostaje, a Open-Meteo oborinskih točaka čvor koji
// izdaje prognozu. Letve odmah izgradi u svoju arhivu, a točke tek kad im
// je paket na redu; paket ostalima izda samo kad je na redu (svjeza.NaRedu:
// najviše jednom tjedno, odmah kad je promjena velika). Ostali čvorovi
// svježu arhivu dobiju paketima.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/config"
	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/potrosnja"
	"gocop/internal/prognoza"
	"gocop/internal/svjeza"
	"gocop/internal/ulogecvora"
	"gocop/internal/web"
)

// svjezaArhiva drži ono o čemu ovisi dnevno ulaganje svježih podataka.
type svjezaArhiva struct {
	ulagac      *svjeza.Ulagac
	uloge       func() ulogecvora.Uloge
	arh         arhivaKisomjera // gradnja i izdavanje; nil bez poslužitelja
	razmjenaArh *razmjenaArhive // nil bez arhive

	radi sync.Mutex // jedno ulaganje u isto vrijeme
	mu   sync.Mutex
	dan  string // dan zadnjeg ulaganja
	// pamti je dan kad je sve uloženo, izgrađeno i izdano; u bazi, pa ga
	// ponovno pokretanje ne zaboravi
	pamti  *pamcenjeDana
	ostalo bool // neka letva na redu nije izgrađena ili izdana
	// izgradjene su letve izgrađene danas nakon ulaganja; pri izdavanju
	// paketa ne grade se opet
	izgradjene map[string]bool
	// zaGradnju su uložene letve koje nisu izgrađene jer je arhiva bila
	// zauzeta (npr. ugradnja paketa); grade se idući krug, isti dan
	zaGradnju map[string]bool
	// neprolazne su letve kojima gradnja ili izdavanje ne uspije zbog
	// datoteke u stablu (arhiva.GreskaStabla) ili starijih lokalnih datoteka
	// od primljenog paketa (arhiva.GreskaGubitka); do idućeg ulaganja ne
	// pokušavaju se ponovno i ne drže dan otvorenim
	neprolazne map[string]bool
	// cekajuDopunu su letve čija je gradnja stala na arhiva.GreskaGubitka
	// dok se lokalne datoteke ne dopune (samo u memoriji, pod s.mu)
	cekajuDopunu map[string]bool
	javljeno     sync.Once // „nema stabla” ide u dnevnik jednom
}

// novaSvjezaArhiva slaže dnevno ulaganje čvora; oborine su nil bez baze
// oborina, a arh (gradnja i izdavanje, na čvoru poslužitelj) nil bez njih.
func novaSvjezaArhiva(baza, oborineDB *sql.DB, podaci string, uloge func() ulogecvora.Uloge, arh arhivaKisomjera, ra *razmjenaArhive) *svjezaArhiva {
	u := &svjeza.Ulagac{Baza: baza, Oborine: oborineDB, Koren: podaci}
	if ra != nil {
		u.UMrezi = ra.uMrezi // nova mapa ne smije potisnuti paket koji je u mreži, a ovdje nije ugrađen
	}
	return &svjezaArhiva{ulagac: u, uloge: uloge, arh: arh, razmjenaArh: ra, pamti: novoPamcenjeDana(baza, posaoSvjezaArhiva)}
}

// jednomDnevno uloži svježe podatke ako danas još nisu uloženi i odmah
// izgradi uložene letve u arhivu ovog čvora (njegov spoj i dnevni modeli
// tako sutra ujutro vide nove dane), a paket ostalima izda samo letvama i
// točkama kojima je na redu (svjeza.NaRedu); točku tada i izgradi. Letve
// koje nisu izgrađene jer je arhiva bila zauzeta, i letve kojima izdavanje
// paketa nije uspjelo, pokušaju se idući krug. Letva koja ne prolazi zbog
// datoteke u stablu (arhiva.GreskaStabla) ili starijih lokalnih datoteka od
// primljenog paketa (arhiva.GreskaGubitka) čeka iduće ulaganje, sutra, i ne
// drži dan otvorenim. Letva ili točka koja se zbog
// greške ne da uložiti preskoči se, a dan se ipak zapamti: uloži se sutra. Drugo ulaganje koje upravo
// traje se preskače. Zove se iz satnog kruga, u
// pozadini, jer gradnja i izdavanje traju.
func (s *svjezaArhiva) jednomDnevno(sada time.Time) {
	if s == nil || s.ulagac == nil {
		return
	}
	dan := sada.In(models.Zagreb).Format("2006-01-02")
	s.mu.Lock()
	if s.dan == "" {
		s.dan = s.pamti.procitaj(context.Background())
	}
	ulozeno, ostalo := s.dan == dan, s.ostalo
	s.mu.Unlock()
	if (ulozeno && !ostalo) || !s.radi.TryLock() {
		return
	}
	defer s.radi.Unlock()
	// Pokreće se iz satnog kruga, pa bi bez svoje oznake u snimci potrošnje
	// izgledala kao satni krug.
	potrosnja.Radi(context.Background(), potrosnja.SvjezaArhiva, func(context.Context) { s.uloziIIzdaj(sada, dan, ulozeno) })
}

// uloziIIzdaj je posao svježe arhive kad je na redu; zove se pod s.radi
func (s *svjezaArhiva) uloziIIzdaj(sada time.Time, dan string, ulozeno bool) {
	if !ulozeno {
		ulaze, gotovo, ulozene := s.ulozi(sada)
		if !gotovo {
			return
		}
		s.mu.Lock()
		s.dan = dan
		s.mu.Unlock()
		if !ulaze {
			s.mu.Lock()
			s.cekajuDopunu = nil
			s.mu.Unlock()
			s.pamti.zapisi(context.Background(), dan)
			return
		}
		s.naGradnju(ulozene)
	}
	s.izgradi()
	sve := s.izdajNaRedu(sada)
	s.mu.Lock()
	s.ostalo = !sve || len(s.zaGradnju) > 0
	gotovo := !s.ostalo
	s.mu.Unlock()
	if gotovo {
		s.pamti.zapisi(context.Background(), dan)
	}
}

// naGradnju stavi danas uložene letve na gradnju, uz one koje od prije
// čekaju jer je arhiva bila zauzeta i one koje čekaju dopunu datoteka. Letve
// koje jučer nisu prošle zbog datoteke u stablu nakon ulaganja se opet pokušaju.
func (s *svjezaArhiva) naGradnju(ulozene []string) {
	s.izgradjene = map[string]bool{}
	s.neprolazne = map[string]bool{}
	if s.zaGradnju == nil {
		s.zaGradnju = map[string]bool{}
	}
	for _, l := range ulozene {
		s.zaGradnju[l] = true
	}
	for _, l := range s.cekajuDopunuPopis() {
		s.zaGradnju[l] = true
	}
}

// ulozi je ulaganje završenih dana. ulaze javlja ulaže li ovaj čvor uopće
// (uloga, stablo i poslužitelj), gotovo da je za danas gotovo, a ulozene su
// letve u koje je nešto uloženo. Točke se ne vraćaju: s poviješću ERA5 od
// 1940. gradnja svih traje dvadesetak minuta, pa se grade tek kad im je
// paket na redu.
func (s *svjezaArhiva) ulozi(sada time.Time) (ulaze, gotovo bool, ulozene []string) {
	u := s.uloge()
	letve, tocke := u.Preuzima, u.Izdaje && s.ulagac.Oborine != nil
	if (!letve && !tocke) || s.ulagac.Koren == "" || s.arh == nil {
		return false, true, nil
	}
	if !imaStablo(s.ulagac.Koren) {
		s.javljeno.Do(func() {
			log.Printf("svježa arhiva: na ovom čvoru nema stabla izvornih datoteka (%s), pa se ne ulaže u arhivu; svježa arhiva stiže paketima",
				config.PunaPutanja(s.ulagac.Koren))
		})
		return false, true, nil
	}
	iz, err := s.ulagac.Ulozi(sada, letve, tocke)
	javiGresku("svježa arhiva, ulaganje", err)
	javiUlaganje(iz)
	return true, true, append(iz.Letve, iz.Kvarovi...)
}

// javiUlaganje zapisuje u dnevnik što je ulaganje napravilo.
func javiUlaganje(iz svjeza.Ishod) {
	for _, p := range []struct {
		koliko int
		poruka func() string
	}{
		{len(iz.NoveMape), iz.NoveMapeUkratko},
		{len(iz.BezMape), iz.BezMapeUkratko},
		{len(iz.Zateceni), iz.ZateceniUkratko},
		{len(iz.Neprovjereni), iz.NeprovjereniUkratko},
		{len(iz.RucneBezMape), iz.RucneBezMapeUkratko},
	} {
		if p.koliko > 0 {
			log.Printf("svježa arhiva: %s", p.poruka())
		}
	}
	if len(iz.Preskocene) > 0 {
		log.Printf("svježa arhiva: %d letvi i točaka nije uloženo zbog greške, pokušat će se sutra: %s", len(iz.Preskocene), iz.PreskoceneUkratko())
	}
	if len(iz.Kvarovi) > 0 {
		log.Printf("svježa arhiva: promijenjen popis kvarova programa za %d letvi: %s", len(iz.Kvarovi), strings.Join(iz.Kvarovi, ", "))
	}
	log.Printf("svježa arhiva: uloženo %d letvi i %d točaka, velika promjena na %d", len(iz.Letve), len(iz.Tocke), len(iz.Velike))
}

// izgradi izgradi uložene letve u arhivu ovog čvora, bez paketa. Kad je
// arhiva zauzeta, staje: ta i preostale letve grade se idući krug. Letva
// kojoj gradnja ne uspije zbog datoteke u stablu čeka iduće ulaganje, a
// letva kojoj ne uspije iz drugog razloga izgradi se pri izdavanju paketa
// ili sutra, kad se opet uloži.
func (s *svjezaArhiva) izgradi() {
	if len(s.zaGradnju) == 0 {
		return
	}
	letve := make([]string, 0, len(s.zaGradnju))
	for l := range s.zaGradnju {
		letve = append(letve, l)
	}
	sort.Strings(letve)
	pocetak, izgradjeno := time.Now(), 0
	for _, l := range letve {
		izvj, err := s.arh.IzgradiLetvu(l, nil)
		var zauzeto *arhiva.Zauzeto
		if errors.As(err, &zauzeto) {
			log.Printf("svježa arhiva: gradnja odgođena za idući krug, %d letvi čeka: %v", len(s.zaGradnju), err)
			break
		}
		delete(s.zaGradnju, l)
		javiCijeleUKvaru("svježa arhiva", izvj)
		if s.neprolazna(l, err) {
			continue
		}
		if err != nil {
			log.Printf("svježa arhiva, gradnja %s: %v", l, err)
			continue
		}
		s.postaviCekaDopunu(l, false)
		s.izgradjene[l] = true
		izgradjeno++
	}
	log.Printf("svježa arhiva: u arhivu ovog računala izgrađeno %d od %d letvi (%s)",
		izgradjeno, len(letve), time.Since(pocetak).Round(time.Second))
}

// izdajNaRedu izgradi i izda letve i točke kojima je paket na redu i
// javlja jesu li sve prošle. Letva koja čeka ispravak ili dopunu datoteka u
// stablu broji se kao da je prošla: idući krug istog dana ne bi je izgradio.
func (s *svjezaArhiva) izdajNaRedu(sada time.Time) bool {
	naRedu, err := svjeza.NaRedu(s.ulagac.Baza, sada)
	if err != nil {
		log.Printf("svježa arhiva, letve za paket: %v", err)
		return false
	}
	if len(naRedu) == 0 {
		return true
	}
	izdane, bezPaketa, paketa := s.izdaj(naRedu)
	javiGresku("svježa arhiva, zapis izdavanja", svjeza.Izdano(s.ulagac.Baza, izdane, paketa, sada))
	s.bezPaketa(bezPaketa)
	if paketa > 0 && s.razmjenaArh != nil {
		s.razmjenaArh.potakniKrug() // kazalo novih paketa ide u razmjenu odmah
	}
	cekaju := 0
	for _, l := range naRedu {
		if s.neprolazne[l] {
			cekaju++
		}
	}
	ispravak := ""
	if cekaju > 0 {
		ispravak = fmt.Sprintf(", a %d čeka ispravak ili dopunu datoteka u stablu", cekaju)
	}
	log.Printf("svježa arhiva: izgrađeno %d od %d letvi i točaka na redu, novih paketa %d%s", len(izdane), len(naRedu), paketa, ispravak)
	return len(izdane)+len(bezPaketa)+cekaju == len(naRedu)
}

// neprolazna javlja je li greška letve greška stabla (arhiva.GreskaStabla)
// ili zastarjele lokalne datoteke (arhiva.GreskaGubitka). Takvu letvu
// zapamti do idućeg ulaganja, makni je s gradnje i javi je u dnevnik jednom,
// jer bi gradnja svaki sat stala na istom mjestu dok netko ne ispravi ili
// dopuni datoteke (Dunaföldvár, prosinac 2026.).
func (s *svjezaArhiva) neprolazna(l string, err error) bool {
	var gs *arhiva.GreskaStabla
	var gg arhiva.GreskaGubitka
	gubitak := errors.As(err, &gg)
	if !gubitak && !errors.As(err, &gs) {
		return false
	}
	if s.neprolazne == nil {
		s.neprolazne = map[string]bool{}
	}
	s.neprolazne[l] = true
	delete(s.zaGradnju, l)
	if gubitak {
		s.postaviCekaDopunu(l, true)
		log.Printf("svježa arhiva: %s čeka dopunu datoteka u stablu, pokušat će se opet nakon idućeg ulaganja: %v", l, err)
		return true
	}
	s.postaviCekaDopunu(l, false)
	log.Printf("svježa arhiva: %s se ne da izgraditi dok se ne ispravi datoteka u stablu, pokušat će se opet nakon idućeg ulaganja: %v", l, err)
	return true
}

// postaviCekaDopunu bilježi čeka li letva dopunu starijih datoteka u stablu.
func (s *svjezaArhiva) postaviCekaDopunu(letva string, ceka bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !ceka {
		delete(s.cekajuDopunu, letva)
		return
	}
	if s.cekajuDopunu == nil {
		s.cekajuDopunu = map[string]bool{}
	}
	s.cekajuDopunu[letva] = true
}

// cekajuDopunuPopis vraća poredane šifre letvi koje čekaju dopunu datoteka u
// stablu.
func (s *svjezaArhiva) cekajuDopunuPopis() []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cekajuDopunu) == 0 {
		return nil
	}
	out := make([]string, 0, len(s.cekajuDopunu))
	for l := range s.cekajuDopunu {
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}

// javiCijeleUKvaru zapiše u dnevnik nizove koje je gradnja cijele
// premjestila u kvarove. Gradnja ih javlja samo kad ih je doista maknula iz
// arhive, pa je svaki u dnevniku jednom, a ne svaki krug. Zove se i kad
// gradnja vrati grešku: niz je možda maknut prije nego što je pao kasniji
// korak, a iduća gradnja ga više ne bi javila.
func javiCijeleUKvaru(opis string, iz arhiva.Izvjestaj) {
	if s := web.CijeliUKvarRijecima(iz.CijeliUKvar); s != "" {
		log.Printf("%s:%s", opis, s)
	}
}

// javiGresku zapiše grešku u dnevnik programa, kad je ima.
func javiGresku(opis string, err error) {
	if err != nil {
		log.Printf("%s: %v", opis, err)
	}
}

// bezPaketa zapamti letve koje u arhivi nemaju ništa za paket i javi ih u
// dnevnik jednim retkom.
func (s *svjezaArhiva) bezPaketa(letve []string) {
	if len(letve) == 0 {
		return
	}
	javiGresku("svježa arhiva, zapis letava bez paketa", svjeza.BezPaketa(s.ulagac.Baza, letve))
	log.Printf("svježa arhiva: u arhivi nema ništa za paket letava %s; paket ide čim im se uloži novo očitanje", strings.Join(letve, ", "))
}

// izdaj izgradi i izda letve; vraća izdane, one koje u arhivi nemaju
// ništa za paket (npr. imale su samo ručno očitanje, pa je maknuto) i broj
// novih paketa. Letva koja se ne da izgraditi ni izdati nije ni u jednom
// popisu, pa ostaje na redu.
func (s *svjezaArhiva) izdaj(letve []string) (izdane, bezPaketa []string, paketa int) {
	for _, l := range letve {
		if !s.izgradjenaZaPaket(l) {
			continue
		}
		// izdavanje čita samo arhivu, ne stablo, pa greške stabla ovdje nema
		iz, err := s.arh.IzdajArhivu(l, false, nil)
		switch {
		case errors.Is(err, arhiva.ErrNemaLetve):
			bezPaketa = append(bezPaketa, l)
		case err != nil:
			log.Printf("svježa arhiva, izdavanje %s: %v", l, err)
		default:
			izdane = append(izdane, l)
			paketa += iz.Promijenjenih
		}
	}
	return izdane, bezPaketa, paketa
}

// izgradjenaZaPaket izgradi letvu ako dosad nije izgrađena i javlja smije
// li se izdati. Letva koja čeka ispravak ili dopunu datoteka u stablu ne smije.
func (s *svjezaArhiva) izgradjenaZaPaket(l string) bool {
	if s.neprolazne[l] {
		return false
	}
	if s.izgradjene[l] {
		return true
	}
	izvj, err := s.arh.IzgradiLetvu(l, nil)
	javiCijeleUKvaru("svježa arhiva", izvj)
	if err != nil {
		if !s.neprolazna(l, err) {
			log.Printf("svježa arhiva, gradnja %s: %v", l, err)
		}
		return false
	}
	s.postaviCekaDopunu(l, false)
	s.izgradjene[l] = true
	delete(s.zaGradnju, l)
	return true
}

// stanjeSvjezeZa daje stranici Izvori arhive stanje svježe arhive čvora.
func stanjeSvjezeZa(baza *sql.DB, arhivaPut, podaci string, uloge func() ulogecvora.Uloge, svj *svjezaArhiva) func() web.SvjezaArhiva {
	return func() web.SvjezaArhiva { return stanjeSvjezeArhive(baza, arhivaPut, podaci, uloge, svj) }
}

// stanjeSvjezeArhive je sažetak za karticu Svježa arhiva u Izvorima arhive:
// na čvoru koji ulaže zadnje ulaganje, izdavanje i letve koje čekaju dopunu
// datoteka, a na ostalima zadnji primljeni paket arhive.
func stanjeSvjezeArhive(baza *sql.DB, arhivaPut, podaci string, uloge func() ulogecvora.Uloge, svj *svjezaArhiva) web.SvjezaArhiva {
	u := uloge()
	out := web.SvjezaArhiva{Ulaze: (u.Preuzima || u.Izdaje) && podaci != "" && imaStablo(podaci)}
	if out.Ulaze {
		s, err := svjeza.ProcitajStanje(baza)
		if err != nil {
			log.Printf("svježa arhiva, stanje: %v", err)
		}
		out.Ulozeno, out.Letvi, out.Tocaka, out.Izdano, out.Paketa = s.Ulozeno, s.Letvi, s.Tocaka, s.Izdano, s.Paketa
		out.CekajuDopunu = svj.cekajuDopunuPopis()
		return out
	}
	out.Primljeno, out.PrimljenoLetvi = zadnjiPrimljeniPaket(arhivaPut)
	return out
}

// zadnjiPrimljeniPaket je dan zadnjeg ugrađenog paketa arhive i koliko je
// letvi toga dana stiglo; nula kad paketa nije bilo.
func zadnjiPrimljeniPaket(arhivaPut string) (time.Time, int) {
	if arhivaPut == "" {
		return time.Time{}, 0
	}
	if _, err := os.Stat(arhivaPut); err != nil {
		return time.Time{}, 0
	}
	ro, err := sql.Open("sqlite", db.SamoZaCitanje(arhivaPut))
	if err != nil {
		return time.Time{}, 0
	}
	defer ro.Close() //nolint:errcheck // veza samo za čitanje; zatvaranje ne mijenja pročitano
	return arhiva.ZadnjePrimljeno(ro, models.Zagreb)
}

// kvaroviZaArhivu daje svježoj arhivi kvarove mjernog uređaja koje je
// potvrdila susjedna letva, istim pravilima kojima ih lanac prognoze ne
// uzima; nil bez prepoznavanja kvara.
func kvaroviZaArhivu(sito *prognoza.Sito) func(letva string, od, do time.Time) ([]svjeza.KvarLetve, error) {
	if sito == nil {
		return nil
	}
	return func(letva string, od, do time.Time) ([]svjeza.KvarLetve, error) {
		kvarovi, err := sito.PotvrdjeniKvarovi(context.Background(), letva, od, do)
		out := make([]svjeza.KvarLetve, 0, len(kvarovi))
		for _, k := range kvarovi {
			out = append(out, svjeza.KvarLetve{Od: k.Od, Do: k.Do, Susjed: k.Susjed.Letva})
		}
		return out, err
	}
}

// skokoviZaArhivu daje svježoj arhivi sud o vodostajima koje lanac prognoze
// ne uzima zbog pravila skoka; nil bez sita.
func skokoviZaArhivu(sito *prognoza.Sito) func(letva string, od, do time.Time) (svjeza.SudSkoka, error) {
	if sito == nil {
		return nil
	}
	return func(letva string, od, do time.Time) (svjeza.SudSkoka, error) {
		return sito.Skokovi(context.Background(), letva, od, do)
	}
}
