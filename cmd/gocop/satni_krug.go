package main

// Satni krug čvora koji izdaje prognozu: ide nakon svakog preuzimanja
// vodostaja s izvora. Strane prognoze (mađarska, austrijska, srpska),
// oborine, stvarni kišomjeri (i jednom dnevno njihovo ulaganje u arhivu),
// izračun i izdavanje prognoze. Čvor koji prognozu ne izdaje ništa od toga
// ne radi: izdanje mu stiže razmjenom.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/config"
	"gocop/internal/javnivodostaji"
	"gocop/internal/kisomjeri"
	"gocop/internal/led"
	"gocop/internal/models"
	"gocop/internal/oborine"
	"gocop/internal/peers"
	"gocop/internal/potrosnja"
	"gocop/internal/prognoza"
	"gocop/internal/ulogecvora"
)

// Dohvati stranih prognoza; testovi ih zamjenjuju, jer pravi idu na internet
var (
	dohvatiMadjarsku  = prognoza.Dohvati
	dohvatiAustrijsku = prognoza.DohvatiNOEL
	dohvatiSrpsku     = prognoza.DohvatiHidmet
)

// stranaPrognoza je tuđa služba čija se prognoza čita svaki krug
type stranaPrognoza struct {
	korak      string // faza kruga na ekranu
	postotak   int
	podrijetlo string
	dohvati    func(context.Context, *http.Client) ([]prognoza.Letva, error)
	sifra      func(string) string
}

// stranePrognoze redom kojim se čitaju:
//   - mađarska izlazi jednom dnevno, ali ne uvijek u isti sat; stoji uz našu
//     radi usporedbe i puni pričuvni izračun u Excelu, a u lanac ne ulazi;
//   - austrijska (Donja Austrija) za Wildungsmauer 48 sati unaprijed, više
//     puta dnevno; stoji samo radi usporedbe, u lanac ne ulazi;
//   - srpska izlazi u 12 h; uz naše letve stoji drugom bojom.
func stranePrognoze() []stranaPrognoza {
	return []stranaPrognoza{
		{"mađarska prognoza (hydroinfo.hu)", 91, prognoza.Podrijetlo, dohvatiMadjarsku, prognoza.Sifra},
		{"austrijska prognoza (noel.gv.at)", 92, prognoza.PodrijetloNOEL, dohvatiAustrijsku, prognoza.SifraNOEL},
		{"srpska prognoza (hidmet.gov.rs)", 94, prognoza.PodrijetloHidmet, dohvatiSrpsku, prognoza.SifraSrpske},
	}
}

// preuzmiStranuPrognozu dohvati jednu tuđu prognozu i zapiše što je novo.
// Tablica s neurednim datumima zapiše se do prvog neurednog, a baza
// prognoza to pamti za upozorenje izdanja dok tablica ne bude ispravljena.
// Kad se ne da pročitati samo jedna od tablica izvora, zapiše se druga.
func preuzmiStranuPrognozu(ctx context.Context, uvoznik *javnivodostaji.Uvoznik, pb *sql.DB, iz stranaPrognoza) {
	letve, err := iz.dohvati(ctx, nil)
	if !javiGreskuCitanja(uvoznik, iz.podrijetlo, err, len(letve)) {
		return
	}
	n, greska := prognoza.SpremiTude(pb, iz.podrijetlo, letve, iz.sifra)
	if greska != nil {
		log.Printf("%s: zapis: %v", iz.podrijetlo, greska)
		uvoznik.Redak("%s: zapis: %v", iz.podrijetlo, greska)
		if !errors.As(greska, new(*prognoza.PreskocenePostaje)) {
			return // ništa nije zapisano
		}
	}
	if greska := prognoza.ZapamtiNeuredne(pb, iz.podrijetlo, err); greska != nil {
		log.Printf("%s: zapis neurednih datuma: %v", iz.podrijetlo, greska)
	}
	if n > 0 {
		log.Printf("%s: zapisano %d novih vrijednosti", iz.podrijetlo, n)
	}
	uvoznik.Redak("%s: %s", iz.podrijetlo, opisStranePrognoze(len(letve), n))
}

// javiGreskuCitanja javi grešku čitanja tuđe prognoze u dnevnik i u redak
// kruga i kaže smije li se pročitano ipak zapisati: smije uz neuredne datume i
// kad se od više tablica izvora nije dala pročitati samo jedna.
func javiGreskuCitanja(uvoznik *javnivodostaji.Uvoznik, podrijetlo string, err error, letava int) bool {
	if err == nil {
		return true
	}
	var greske []error
	for _, n := range prognoza.NeprocitaneIz(err) {
		greske = append(greske, n)
	}
	neuredne := prognoza.NeuredneIz(err)
	for _, nd := range neuredne {
		greske = append(greske, nd)
	}
	if len(greske) == 0 {
		greske = []error{err}
		letava = 0
	}
	for _, g := range greske {
		log.Printf("%s: %v", podrijetlo, g)
		uvoznik.Redak("%s: %v", podrijetlo, g)
	}
	return len(neuredne) > 0 || letava > 0
}

// uloziKisomjere uloži mjerenja kišomjera u arhivsko stablo; testovi ga
// zamjenjuju
var uloziKisomjere = kisomjeri.Ulozi

// arhivaKisomjera gradi letve kišomjera u arhivi i izdaje njihove pakete; na
// čvoru je to poslužitelj, a u testovima zamjena
type arhivaKisomjera interface {
	IzgradiLetvu(letva string, zapisi io.Writer) (arhiva.Izvjestaj, error)
	IzdajArhivu(letva string, probno bool, zapisi io.Writer) (arhiva.IzvjestajIzdanja, error)
}

// probaLanca u pozadini računa novi lanac za zadani sat i krug ne čeka
type probaLanca interface {
	Pokreni(ctx context.Context, sat int64, oborine *prognoza.OborinskiIzvor)
}

// satniKrug drži ono o čemu krug ovisi i dan zadnjeg ulaganja kišomjera
type satniKrug struct {
	uvoznik     *javnivodostaji.Uvoznik
	mreza       *peers.Service
	baza        *sql.DB // glavna baza (registar oborinskih točaka)
	prognoze    *sql.DB
	osvjezivac  *prognoza.Osvjezivac
	oborine     *oborine.Uvoznik   // nil kad oborine nisu uključene
	kisomjeri   *kisomjeri.Uvoznik // nil kad stvarni kišomjeri nisu uključeni
	led         *oborine.Uvoznik   // temperature postaja za led; nil bez baze oborina
	posluzitelj arhivaKisomjera
	razmjenaArh *razmjenaArhive // nil bez arhive
	podaci      string          // stablo izvornih datoteka arhive; prazno bez njega
	objavi      func(context.Context, *prognoza.Ishod) error
	svjeza      *svjezaArhiva // dnevno ulaganje svježih podataka; nil bez njega
	rokStrane   time.Duration // rok jedne strane prognoze; prazno znači podjelu minute na sve izvore
	proba       probaLanca    // novi lanac na probi; nil kad se ne računa

	kisUlozeno  string          // dan zadnjeg ulaganja mjerenja u arhivu
	kisCekaju   []string        // letve tog dana koje još nisu izgrađene i izdane
	kisJavljeno map[string]bool // greške gradnje i izdavanja već javljene tog dana
}

// biljegPreuzimanja je datoteka uz bazu s vremenom zadnjeg preuzimanja
// letvi, da ponovno pokretanje zna je li krug ovog sata već prošao
const biljegPreuzimanja = "zadnje-preuzimanje.txt"

// minutaPreuzimanja je minuta svakog sata u kojoj počinje krug, iz
// gocop.toml; neispravna se javi u dnevnik i vrijedi zadana
func minutaPreuzimanja(cfg config.Config, javi func(string, ...any)) int {
	minuta, poruka := cfg.MinutaPreuzimanja()
	if poruka != "" {
		javi("gocop.toml [vodostaji] minuta_preuzimanja = %d ne vrijedi (%s); krug ide u :%02d",
			cfg.Readings.MinutaPreuzimanja, poruka, minuta)
	}
	return minuta
}

// bezIzdanja javlja da na čvoru koji izdaje prognozu za zadani sat još nema
// izdanja; tada krug pri pokretanju ide odmah. Čvor koji ne izdaje izdanje
// prima razmjenom, pa za njega krug ne žuri.
func (k *satniKrug) bezIzdanja(sat time.Time) bool {
	if !ulogecvora.Izdaje(k.mreza) {
		return false
	}
	zadnje, ima, err := prognoza.ZadnjeIzdanje(k.prognoze)
	if err != nil {
		log.Printf("prognoza: zadnje izdanje: %v", err)
		return true
	}
	return !ima || zadnje < sat.Unix()/3600
}

// rokStranihPrognoza je najveće ukupno vrijeme za sve strane prognoze u jednom krugu
const rokStranihPrognoza = time.Minute

// vrti je jedan krug. Tijelo je premješteno iz main bez izmjena, pa
// ovisnosti nose ista imena kao ondje.
func (k *satniKrug) vrti(ctx context.Context) {
	javniUvoznik, peersService := k.uvoznik, k.mreza
	oborineUvoznik, kisUvoznik := k.oborine, k.kisomjeri
	if k.svjeza != nil {
		// Svježa arhiva ide u pozadini: gradnja i izdavanje letvi traju, a
		// krug mora izdati prognozu za ovaj sat. U snimci potrošnje ima
		// svoju oznaku (jednomDnevno), a ne oznaku satnog kruga.
		go k.svjeza.jednomDnevno(time.Now())
	}
	if !ulogecvora.Izdaje(peersService) {
		// Tuđe prognoze, kišu i izračun radi čvor koji izdaje
		// prognozu; njegovo izdanje stiže razmjenom.
		javniUvoznik.Redak("prognozu izdaje drugo računalo; izdanje stiže razmjenom")
		return
	}
	// Tuđe prognoze: svaka se čita svaki krug s vlastitim rokom, a zapisuje
	// samo novo; spor ili pokvaren izvor ne zaustavlja ostale
	potrosnja.Korak(ctx, potrosnja.KorakTudePrognoze, k.preuzmiStranePrognoze)
	if oborineUvoznik != nil {
		potrosnja.Korak(ctx, potrosnja.KorakOborine, k.preuzmiOborine)
	}
	potrosnja.Korak(ctx, potrosnja.KorakLed, func(ctx context.Context) { k.preuzmiLed(ctx, time.Now()) })
	if kisUvoznik != nil {
		potrosnja.Korak(ctx, potrosnja.KorakKisomjeri, k.preuzmiKisomjere)
	}
	potrosnja.Korak(ctx, potrosnja.KorakIzracun, k.izracunajIIzdaj)
}

// preuzmiStranePrognoze čita svaku tuđu prognozu s vlastitim rokom i zatvara
// ga odmah poslije izvora, tako da spor izvor ne potroši vrijeme ostalima.
func (k *satniKrug) preuzmiStranePrognoze(ctx context.Context) {
	izvori := stranePrognoze()
	rok := k.rokStrane
	if rok <= 0 {
		rok = rokStranihPrognoza / time.Duration(len(izvori))
	}
	for _, iz := range izvori {
		k.uvoznik.Korak(iz.korak, iz.postotak)
		c, otkazi := context.WithTimeout(ctx, rok)
		preuzmiStranuPrognozu(c, k.uvoznik, k.prognoze, iz)
		otkazi()
	}
}

// preuzmiOborine preuzme satne oborine za kišomjere (Open-Meteo)
func (k *satniKrug) preuzmiOborine(ctx context.Context) {
	javniUvoznik, database, osvjezivac, oborineUvoznik := k.uvoznik, k.baza, k.osvjezivac, k.oborine
	javniUvoznik.Korak("oborine (Open-Meteo)", 95)
	ob, otkazi := context.WithTimeout(ctx, 2*time.Minute)
	if n, err := oborineUvoznik.Preuzmi(ob); err != nil {
		log.Printf("oborine: %v", err)
		javniUvoznik.Redak("oborine: %v", err)
	} else {
		javniUvoznik.Redak("%s", opisOborina(n))
	}
	otkazi()
	// registar se mogao promijeniti (nova ili premještena točka)
	if iz, err := izvorOborina(database, osvjezivac.Arhiva, oborineUvoznik); err == nil && iz != nil {
		osvjezivac.Oborine = iz
	}
}

// preuzmiLed preuzme temperature postaja za procjenu leda (Open-Meteo) u
// sezoni leda. Ide uz izdanje kao i kiša (zadnjih 48 sati, a jednom na dan
// cijela sezona, vidi sezonaLedaUzIzdanje), pa je dobiju i čvorovi koji
// prognozu ne izdaju. Bez baze oborina ili izvan sezone ne radi ništa.
func (k *satniKrug) preuzmiLed(ctx context.Context, sada time.Time) {
	if k.led == nil || !led.PostavkeURadu().Preuzima(sada.In(models.Zagreb)) {
		return
	}
	k.uvoznik.Korak("temperature za led (Open-Meteo)", 96)
	k.led.DanaUnatrag = ledDanaUnatragZa(k.led.DB, sada)
	c, otkazi := context.WithTimeout(ctx, 2*time.Minute)
	defer otkazi()
	if n, err := k.led.Preuzmi(c); err != nil {
		log.Printf("led: %v", err)
		k.uvoznik.Redak("temperature za led: %v", err)
	} else {
		k.uvoznik.Redak("temperature za led: %d %s", n, models.UzBrojHR(n, "sat", "sata", "sati"))
	}
}

// ledDanaUnatragZa: 92 dana (koliko Open-Meteo daje) kad baza nema prošlih
// sati za led ili je zadnji stariji od šest dana (prvo pokretanje usred
// zime, dulji prekid), a inače sedam dana kao kiša. Tako se cijela sezona
// ne preuzima svaki sat.
func ledDanaUnatragZa(ob *sql.DB, sada time.Time) int {
	var zadnji sql.NullInt64
	err := ob.QueryRow(`SELECT max(sat) FROM satne WHERE kisomjer LIKE ? AND prognoza = 0`, led.PrefiksTocke+"%").Scan(&zadnji)
	if err != nil || !zadnji.Valid || zadnji.Int64 < sada.Unix()/3600-6*24 {
		return ledDanaUnatrag
	}
	return oborine.Unatrag
}

// preuzmiKisomjere preuzme mjerenja stvarnih kišomjera i jednom dnevno
// završene dane uloži u arhivu i izda pakete
func (k *satniKrug) preuzmiKisomjere(ctx context.Context) {
	javniUvoznik, kisUvoznik := k.uvoznik, k.kisomjeri
	javniUvoznik.Korak("stvarni kišomjeri", 95)
	kc, otkazi := context.WithTimeout(ctx, 2*time.Minute)
	n, err := kisUvoznik.Preuzmi(kc)
	otkazi()
	if err != nil {
		log.Printf("stvarni kišomjeri: %v", err)
		javniUvoznik.Redak("stvarni kišomjeri: %v", err)
	}
	javniUvoznik.Redak("%s", opisMjerenjaKisomjera(n))
	k.ulaziKisomjereJednomDnevno(ctx, time.Now())
}

// ulaziKisomjereJednomDnevno: jednom dnevno, nakon ponoći, završeni dani
// idu u arhivu. Ako neka letva nije složena ni izdana (npr. arhiva je bila
// zauzeta), preostale letve pokušaju se opet idući krug istog dana, bez
// ponovnog ulaganja i slaganja već završenih. Čvor bez stabla izvornih
// datoteka ih ne ulaže: gradnja letvu slaže iz stabla, pa bi čvoru koji je
// arhivu dobio paketima povijest kišomjera svela na zadnje dane.
func (k *satniKrug) ulaziKisomjereJednomDnevno(ctx context.Context, sada time.Time) {
	dan := sada.In(kisomjeri.Zagreb).Format("2006-01-02")
	if (dan == k.kisUlozeno && len(k.kisCekaju) == 0) || k.podaci == "" {
		return
	}
	if !imaStablo(k.podaci) {
		k.uvoznik.Redak("stvarni kišomjeri: na ovom računalu nema stabla izvornih datoteka (%s), pa se ne ulažu u arhivu",
			config.PunaPutanja(k.podaci))
		k.kisUlozeno = dan
		k.kisCekaju = nil
		return
	}
	potrosnja.Radi(ctx, potrosnja.UlaganjeKisomjera, func(context.Context) {
		k.ulaziKisomjere(sada, dan)
	})
}

// ulaziKisomjere uloži u arhivu zadnja četiri dana mjerenja, da krug koji
// je ispao ne ostavi rupu, i izda pakete promijenjenih letvi. Istog dana
// ponavlja samo letve koje još nisu složene i izdane.
func (k *satniKrug) ulaziKisomjere(sada time.Time, dan string) {
	noviDan := dan != k.kisUlozeno
	ulozene := 0
	if noviDan {
		letve, ok := k.uloziUStablo(sada)
		if !ok {
			return
		}
		ulozene = len(letve)
		k.kisUlozeno = dan
		k.kisJavljeno = map[string]bool{}
		k.kisCekaju = spojiLetve(k.kisCekaju, letve)
	}
	prije := len(k.kisCekaju)
	izdano, ostale := izgradiIIzdajLetve(k.posluzitelj, k.kisCekaju, "stvarni kišomjeri", k.kisJavljeno)
	k.kisCekaju = ostale
	if izdano > 0 && k.razmjenaArh != nil {
		k.razmjenaArh.potakniKrug() // kazalo novih paketa ide u razmjenu odmah
	}
	if noviDan {
		k.uvoznik.Redak("%s", opisUlaganjaKisomjera(ulozene, izdano))
	} else if izdano > 0 {
		k.uvoznik.Redak("%s", opisUlaganjaKisomjera(prije-len(ostale), izdano))
	}
}

// uloziUStablo uloži zadnja četiri dana mjerenja kišomjera u stablo. Bez
// popisa postaja ne uloži ništa i vrati netočno, pa ulaganje pokuša idući krug.
func (k *satniKrug) uloziUStablo(sada time.Time) ([]string, bool) {
	postaje, err := k.kisomjeri.Postaje()
	if err != nil {
		return nil, false
	}
	letve, err := uloziKisomjere(k.podaci, k.kisomjeri.Spremiste, postaje, sada.Add(-96*time.Hour), sada)
	if err != nil {
		log.Printf("stvarni kišomjeri, ulaganje: %v", err)
	}
	return letve, true
}

// spojiLetve spaja zaostale i nove letve bez ponavljanja, čuvajući redoslijed.
func spojiLetve(stare, nove []string) []string {
	vidjeno := make(map[string]bool, len(stare)+len(nove))
	out := make([]string, 0, len(stare)+len(nove))
	for _, skup := range [][]string{stare, nove} {
		for _, l := range skup {
			if !vidjeno[l] {
				vidjeno[l] = true
				out = append(out, l)
			}
		}
	}
	return out
}

// izgradiIIzdaj izgradi svaku promijenjenu letvu kišomjera (ili točku sa
// snijegom na tlu) iz stabla i odmah izda njen paket, pa arhiva raste i na
// ostalim čvorovima bez ručnog izdavanja; opis ide u dnevnik uz grešku.
// Vraća koliko je paketa izdano.
func izgradiIIzdaj(arh arhivaKisomjera, letve []string, opis string) int {
	izdano, _ := izgradiIIzdajLetve(arh, letve, opis, nil)
	return izdano
}

// izgradiIIzdajLetve gradi i izdaje zadane letve i vraća broj izdanih paketa
// te letve koje nisu prošle. Kad je javljeno zadano, svaka greška ide u
// dnevnik najviše jednom u danu, a zauzeta arhiva prekida krug i ostavlja
// preostale letve za idući.
func izgradiIIzdajLetve(arh arhivaKisomjera, letve []string, opis string, javljeno map[string]bool) (int, []string) {
	izdano := 0
	var ostale []string
	for i, l := range letve {
		n, zauzeta, ok := izgradiJednu(arh, l, opis, javljeno)
		if ok {
			izdano += n
			continue
		}
		if javljeno != nil && zauzeta {
			ostale = append(ostale, letve[i:]...)
			break
		}
		ostale = append(ostale, l)
	}
	return izdano, ostale
}

// izgradiJednu gradi i izdaje jednu letvu; vraća broj izdanih paketa, je li
// arhiva bila zauzeta i je li letva završena.
func izgradiJednu(arh arhivaKisomjera, letva, opis string, javljeno map[string]bool) (int, bool, bool) {
	izvj, err := arh.IzgradiLetvu(letva, nil)
	javiCijeleUKvaru(opis, izvj)
	if err != nil {
		javiGreskuIzgradnje(javljeno, "gradnja", letva, opis, err)
		return 0, arhiva.JeZauzeta(err), false
	}
	iz, err := arh.IzdajArhivu(letva, false, nil)
	if err != nil {
		javiGreskuIzgradnje(javljeno, "izdavanje", letva, opis, err)
		return 0, arhiva.JeZauzeta(err), false
	}
	return iz.Promijenjenih, false, true
}

// javiGreskuIzgradnje upisuje grešku gradnje ili izdavanja u dnevnik, najviše
// jednom u danu kad je javljeno zadano.
func javiGreskuIzgradnje(javljeno map[string]bool, korak, letva, opis string, err error) {
	if javljeno != nil {
		kljuc := korak + ":" + letva
		if arhiva.JeZauzeta(err) {
			kljuc = korak + ":zauzeto"
		}
		if javljeno[kljuc] {
			return
		}
		javljeno[kljuc] = true
	}
	log.Printf("%s, %s %s: %v", opis, korak, letva, err)
}

// izracunajIIzdaj izračuna prognozu za ovaj sat (ili iznova, kad je
// tražena rukom), zapiše je i objavi; kad vrh lanca kasni, to javi. Tek poslije
// uspjele objave kreće proba novog lanca za isti sat.
func (k *satniKrug) izracunajIIzdaj(ctx context.Context) {
	javniUvoznik, osvjezivac, objaviIzdanje := k.uvoznik, k.osvjezivac, k.objavi
	javniUvoznik.Korak("izračun prognoze", 96)
	racun := osvjezivac
	if prognoza.TraziIznova(ctx) {
		// Generiraj rukom: novi račun i za već izdani sat.
		iznova := *osvjezivac
		iznova.Iznova = true
		racun = &iznova
	}
	ishod, err := racun.Osvjezi(ctx)
	if err != nil {
		log.Printf("prognoza: %v", err)
		javniUvoznik.Redak("prognoza: %v", err)
		return
	}
	if ishod.Preskoceno {
		javiPreskoceno(javniUvoznik, ishod)
		return
	}
	javniUvoznik.Korak("zapis prognoze", 98)
	// Zapisuje isti račun kojim je izračunato: „Generiraj” tako gazi staro
	// izdanje istog sata cijelo, kao i na čvorovima koji ga primaju razmjenom.
	if err := racun.Zapisi(ishod); err != nil {
		log.Printf("prognoza: zapis: %v", err)
		javniUvoznik.Redak("prognoza: zapis: %v", err)
		return
	}
	err = objaviIzdanje(ctx, ishod)
	javiIzdanje(javniUvoznik, ishod, err)
	if err == nil && k.proba != nil {
		k.proba.Pokreni(ctx, ishod.Sada, osvjezivac.Oborine)
	}
}

// javiPreskoceno kaže zašto krug nije izdao novu prognozu. Kad stoji jer
// vrh lanca kasni, to se mora vidjeti, a ne izgledati kao da je sve u redu.
// I bez toga u dnevnik programa ide za koji je sat zadnje izdanje, jer se
// sat preskoči i kad privremena očitanja za idući sat u :45 još nisu stigla.
func javiPreskoceno(uvoznik *javnivodostaji.Uvoznik, ishod *prognoza.Ishod) {
	ceka := ishod.KoCeka()
	if ceka == "" {
		log.Printf("prognoza: zadnja je izdana za %s, a za sljedeći sat još nema novih očitanja",
			time.Unix(ishod.ZadnjeIzdano*3600, 0).In(models.Zagreb).Format("2.1. u 15:04"))
		uvoznik.Redak("prognoza: za ovaj sat već je izdana, ništa novo")
		return
	}
	poruka := fmt.Sprintf("prognoza stoji na %s jer kasni vrh lanca: %s",
		time.Unix(ishod.Sada*3600, 0).In(models.Zagreb).Format("2.1. u 15:04"), ceka)
	log.Printf("prognoza: %s", poruka)
	uvoznik.Redak("%s", poruka)
}

// javiIzdanje upisuje u dnevnik kruga za koji je sat prognoza izdana (ili da
// je izračunata ali nije zapisana za razmjenu), s koliko letvi i vrijednosti,
// letve bez prognoze i upozorenja izdanja
func javiIzdanje(uvoznik *javnivodostaji.Uvoznik, ishod *prognoza.Ishod, objaviErr error) {
	koliko := letveIVrijednosti(ishod.Letvi(), len(ishod.Izdane))
	satUTC := time.Unix(ishod.Sada*3600, 0).UTC().Format("2006-01-02 15:04")
	satHR := time.Unix(ishod.Sada*3600, 0).In(models.Zagreb).Format("2.1. u 15:04")
	if objaviErr != nil {
		log.Printf("prognoza: izračunata za %s UTC (%.0f h unatrag), %s, ali nije zapisana za razmjenu",
			satUTC, ishod.Zaostatak(time.Now()).Hours(), koliko)
		uvoznik.Redak("prognoza je izračunata za %s (%s), ali nije zapisana za razmjenu; ostala je na ovom računalu", satHR, koliko)
	} else {
		log.Printf("prognoza: izdana za %s UTC (%.0f h unatrag), %s",
			satUTC, ishod.Zaostatak(time.Now()).Hours(), koliko)
		uvoznik.Redak("prognoza izdana za %s, %s", satHR, koliko)
	}
	for letva, zasto := range ishod.BezPrognoze {
		uvoznik.Redak("bez prognoze %s: %v", letva, zasto)
	}
	javiUpozorenja(uvoznik, ishod)
}

// javiUpozorenja upisuje u dnevnik kruga dnevne ciljeve koji u izdanju
// nemaju dnevnu prognozu, s razlogom, i otvorena upozorenja izdanja (vidi
// vrstaRetka). Cilj kojem je glavni model pao, a rezerva računala, ovdje se
// ne javlja: dnevnu ima.
func javiUpozorenja(uvoznik *javnivodostaji.Uvoznik, ishod *prognoza.Ishod) {
	ima := map[string]bool{}
	for _, d := range ishod.Dnevne {
		ima[d.Letva] = true
	}
	var bez []string
	for letva := range ishod.BezDnevne {
		if !ima[letva] {
			bez = append(bez, letva)
		}
	}
	sort.Strings(bez)
	for _, letva := range bez {
		zasto := strings.TrimPrefix(ishod.BezDnevne[letva].Error(), letva+": ")
		log.Printf("prognoza: bez dnevne prognoze %s: %s", letva, zasto)
		uvoznik.Redak("bez dnevne prognoze %s: %s", letva, zasto)
	}
	for _, u := range ishod.Upozorenja {
		vrsta := vrstaRetka(u)
		if vrsta == "" {
			continue
		}
		log.Printf("prognoza: %s: %s", vrsta, u)
		uvoznik.Redak("%s: %s", vrsta, u)
	}
}

// vrstaRetka kaže kako upozorenje izdanja ide u dnevnik kruga: otvoreno kao
// upozorenje, a od napomena samo one uzvodnog ispravka, da se i iz dnevnika
// vidi kad je dnevna prognoza Dunava računata bez uzvodne letve ili ju je
// ispravak digao, i napomene o lažnom skoku koji nije ušao u prognozu;
// prazno za ostale napomene.
func vrstaRetka(u prognoza.Upozorenje) string {
	switch {
	case u.Tezina >= prognoza.TezinaUpozorenje:
		return "upozorenje"
	case u.Vrsta == prognoza.VrstaUzvodno, u.Vrsta == prognoza.VrstaSkok:
		return "napomena"
	}
	return ""
}
