package main

// Obnova prognoze na čvoru koji je izdaje: satni krug uz javne vodostaje,
// oborine i kišomjeri, kiša po slivovima, pričuvni Excel i priprema modela iz
// aplikacije.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gocop/internal/db"
	"gocop/internal/hidroview"
	"gocop/internal/javnivodostaji"
	"gocop/internal/kisomjeri"
	"gocop/internal/led"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/novilanac"
	"gocop/internal/oborine"
	"gocop/internal/peers"
	"gocop/internal/plato"
	"gocop/internal/poslovi"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/skok"
	"gocop/internal/snijeg"
	"gocop/internal/svjeza"
	"gocop/internal/ulogecvora"
	"gocop/internal/web"
)

// ovisnostiPrognoze je ono što obnova prognoze treba od ostatka čvora
type ovisnostiPrognoze struct {
	baza        *sql.DB
	knjiga      *ledger.Recorder
	mreza       *peers.Service
	cvor        *peers.Node
	posluzitelj *web.Server
	uvoznik     *javnivodostaji.Uvoznik
	razmjenaArh *razmjenaArhive
	ctx         context.Context             // razmjena; gasi prorjeđivanje izdanja
	pragovi     *skok.Pragovi               // pragovi lažnog skoka, isti kao pri preuzimanju
	kvarovi     prognoza.PrepoznavacKvarova // kvar mjerila, isti kao na stranici letve; nil bez provjere
	// granica je gornja granica letve za automatske izvore, ista kao pri preuzimanju; nil bez granice
	granica func(ctx context.Context, sifra string) (models.GranicaLetve, bool)
	// strogo je isto prepoznavanje i ista mjera skoka, ali uz grešku kad se
	// arhiva ili registar ne daju pročitati, za svježu arhivu; nil bez provjere
	strogo strogoPrepoznavanje

	dbPath, prognozePut, arhivaPut string
	podaci, nazivCvora             string

	ulogePostavljene bool
	ulogeErr         error

	// obrana javlja traje li obrana od poplava i po kojim aktima; tjedna
	// priprema lanca tada se preskače
	obrana func(context.Context) (string, bool)
	// cekanje kaže koje letve čekaju ručno očitanje (stanje ispravka po
	// ručnom očitanju); nil kad se ne gleda
	cekanje cekanjeRucnog
}

// strogoPrepoznavanje kaže kad je uređaj letve bio u kvaru i po čemu se vidi
// skok, a kad to ne može pročitati, vraća grešku (plato.Strogo).
type strogoPrepoznavanje interface {
	prognoza.PrepoznavacKvarova
	MjereSkoka(ctx context.Context, sifra string) (plato.MjereSkoka, error)
}

// pragoviSkoka su pragovi lažnog skoka iz arhive, kroz vlastitu vezu samo
// za čitanje. Veza ne otvara datoteku dok je ne zatreba: arhiva koje još
// nema daje zadani prag, a kad stigne paketom, pragovi se računaju iz nje.
func pragoviSkoka(arhivaPut string) *skok.Pragovi {
	arhiva, _ := sql.Open("sqlite", db.SamoZaCitanje(arhivaPut)) // upravljač postoji, pa ne pada; bez veze (nil) vrijedi zadani prag
	return skok.NoviPragovi(arhiva)
}

// krivuljeLetvi daje uvozu očitanja naše krivulje protoka iz arhive: kad
// izvor da vodostaj bez protoka, protok se izračuna njima. Kao pragoviSkoka:
// veza ne otvara datoteku dok je ne zatreba.
func krivuljeLetvi(arhivaPut string) javnivodostaji.KrivuljeLetve {
	arhiva, _ := sql.Open("sqlite", db.SamoZaCitanje(arhivaPut)+"&_pragma=busy_timeout(5000)") // upravljač postoji, pa ne pada
	return func(ctx context.Context, sifra string) ([]models.HQKrivulja, error) {
		return prognoza.KrivuljeIzArhive(ctx, arhiva, sifra)
	}
}

// ocitanjaZaStranice je veza samo za čitanje baze čvora za provjeru kvara na
// stranicama. Popis letava čita osam letava odjednom, a sql bez ove postavke
// čuva samo dvije veze: ostale bi za svaki upit otvarao iznova i svaka bi
// ponovno čitala shemu i iste stranice baze s diska. Veza koju nitko ne
// treba pet minuta zatvara se.
func ocitanjaZaStranice(dbPath string) *sql.DB {
	ocitanja, _ := sql.Open("sqlite", db.SamoZaCitanje(dbPath)) // upravljač postoji, pa ne pada
	ocitanja.SetMaxIdleConns(8)
	ocitanja.SetConnMaxIdleTime(5 * time.Minute)
	return ocitanja
}

// kvaroviMjerila prepoznaju kvar mjerila iz očitanja čvora i arhive, kroz
// vlastite veze samo za čitanje. Kao pragoviSkoka: veza ne otvara datoteku
// dok je ne zatreba, a bez arhive vrijede zadane vrijednosti.
func kvaroviMjerila(dbPath, arhivaPut string, pragovi *skok.Pragovi) *plato.Procjenitelj {
	arhiva, _ := sql.Open("sqlite", db.SamoZaCitanje(arhivaPut)) // upravljač postoji, pa ne pada; bez arhive zadane vrijednosti
	p := plato.Novi(ocitanjaZaStranice(dbPath), arhiva, pragovi, prognoza.SusjediKvara())
	p.PostaviArhivu(imaDatotekuArhive(arhivaPut))
	return p
}

// imaDatotekuArhive javlja postoji li datoteka arhive vodostaja na disku.
func imaDatotekuArhive(arhivaPut string) func() bool {
	return func() bool {
		_, err := os.Stat(arhivaPut)
		return !errors.Is(err, fs.ErrNotExist)
	}
}

// sitoPrognoze daje stranici Prognoze ista pravila kojima lanac izbacuje
// očitanja, kroz vlastitu vezu samo za čitanje. Stranica ne čeka učenje iz
// arhive (plato.BezCekanja): dok svojstva letve nisu naučena, izbacuje samo
// lažne skokove.
func sitoPrognoze(dbPath string, pragovi *skok.Pragovi, kvarovi *plato.Procjenitelj, cekanje cekanjeRucnog) *prognoza.Sito {
	return prognoza.NovoSito(ocitanjaZaStranice(dbPath), pragovi, plato.BezCekanja{P: kvarovi}).SGranicom(kvarovi.GornjaGranica).
		SCekanjemRucnog(cekanjeLetve(cekanje))
}

// cekanjeRucnog kaže koje letve čekaju ručno očitanje
// (repository.ReadingRepository, models.CekanjeRucnog).
type cekanjeRucnog interface {
	CekanjeRucnog(ctx context.Context, sifra string, sada time.Time) (models.CekanjeRucnog, error)
	CekanjeRucnogZaPrognozu(ctx context.Context, sifra string, sada time.Time) (models.CekanjeRucnog, error)
	CekanjaRucnog(ctx context.Context, sada time.Time) (map[string]models.CekanjeRucnog, error)
}

// cekanjeLanca daje lancu čekanje ručnog očitanja letve sada, s početkom
// niza ručnih koja se s uređajem ne slažu; nil bez stanja.
func cekanjeLanca(p cekanjeRucnog) func(context.Context, string) (models.CekanjeRucnog, error) {
	if p == nil {
		return nil
	}
	return func(ctx context.Context, letva string) (models.CekanjeRucnog, error) {
		return p.CekanjeRucnogZaPrognozu(ctx, letva, time.Now())
	}
}

// cekanjeLetve daje stranici Prognoze i izvozu čekanje ručnog očitanja
// letve sada; nil bez stanja.
func cekanjeLetve(p cekanjeRucnog) func(context.Context, string) (models.CekanjeRucnog, error) {
	if p == nil {
		return nil
	}
	return func(ctx context.Context, letva string) (models.CekanjeRucnog, error) {
		return p.CekanjeRucnog(ctx, letva, time.Now())
	}
}

// cekanjaLetvi daje svježoj arhivi sve letve koje čekaju ručno očitanje;
// nil bez stanja.
func cekanjaLetvi(p cekanjeRucnog) func(time.Time) (map[string]models.CekanjeRucnog, error) {
	if p == nil {
		return nil
	}
	return func(sada time.Time) (map[string]models.CekanjeRucnog, error) {
		return p.CekanjaRucnog(context.Background(), sada)
	}
}

// uzCekanje daje lancu i svježoj arhivi čekanje ručnog očitanja: lanac ne
// uzima vrijednosti uređaja koje čekaju, a svježa arhiva ih izdvaja.
func uzCekanje(osvjezivac *prognoza.Osvjezivac, ulagac *svjeza.Ulagac, p cekanjeRucnog) {
	osvjezivac.CekanjeRucnog = cekanjeLanca(p)
	ulagac.CekanjaRucnog = cekanjaLetvi(p)
}

// sitoIzvoza je sito po kojem izvoz izdanja ostavlja prazno izmjereno u
// satima kvara i u satima koji čekaju ručno očitanje: ista pravila kao sito
// stranice, ali čeka da se svojstva letve nauče. Bez čekanja bi do tada
// vidio samo ručne oznake, pa bi automatski prepoznat kvar ušao u mjere
// točnosti.
func sitoIzvoza(dbPath string, pragovi *skok.Pragovi, kvarovi *plato.Procjenitelj, cekanje cekanjeRucnog) *prognoza.Sito {
	ocitanja, _ := sql.Open("sqlite", db.SamoZaCitanje(dbPath)) // upravljač postoji, pa ne pada
	return prognoza.NovoSito(ocitanja, pragovi, kvarovi).SGranicom(kvarovi.GornjaGranica).
		SCekanjemRucnog(cekanjeLetve(cekanje))
}

// sitoIspravka je sito po kojem ispravak po ručnom očitanju i čekanje
// ručnog znaju kad je uređaj bio u kvaru: kao sito izvoza, ali vraća grešku
// kad se arhiva ne da pročitati (plato.Strogo). Ispravak tada taj krug ne
// računa, umjesto da kvar previdi i prepiše već upisane sate.
func sitoIspravka(dbPath string, pragovi *skok.Pragovi, kvarovi *plato.Procjenitelj) *prognoza.Sito {
	ocitanja, _ := sql.Open("sqlite", db.SamoZaCitanje(dbPath)) // upravljač postoji, pa ne pada
	return prognoza.NovoSito(ocitanja, pragovi, plato.Strogo{P: kvarovi}).SGranicom(kvarovi.GornjaGranica)
}

// sitaPosluzitelja su sita koja poslužitelj predaje stranici i izvozu.
type sitaPosluzitelja interface {
	SetSitoPrognoze(web.SitoOcitanja)
	SetSitoIzvoza(web.SitoIzvoza)
}

// spojiSita daje stranici Prognoze i izvozu izdanja njihova sita, oba s
// čekanjem ručnog očitanja iz očitanja čvora. Uz to prepoznavač kvarova
// susjede, kao i samu letvu, za sate koje baza čvora više nema čita iz
// arhive: bez toga izvoz izdanja starijeg od roka brisanja ne bi vidio kvar
// koji potvrđuje samo susjed.
//
// I samo čekanje zna za prepoznate kvarove (Odluke (23. 12. 2026.)): ručno
// iz kvara ga ne završava. Stranice pritom ne čekaju učenje svojstava letve,
// a izvoz, lanac i svježa arhiva čekaju; njihovo čekanje spojiSita vraća.
func spojiSita(s sitaPosluzitelja, ocitanja *repository.ReadingRepository, dbPath string, pragovi *skok.Pragovi, kvarovi *plato.Procjenitelj) cekanjeRucnog {
	kvarovi.PostaviStaraOcitanja(ocitanja.JavnaIzArhive)
	ocitanja.PostaviPrepoznateKvarove(kvaroviZaIspravak(sitoPrognoze(dbPath, pragovi, kvarovi, nil)))
	strpljivo := ocitanja.SPrepoznatimKvarovima(kvaroviZaIspravak(sitoIspravka(dbPath, pragovi, kvarovi)))
	s.SetSitoPrognoze(sitoPrognoze(dbPath, pragovi, kvarovi, ocitanja))
	s.SetSitoIzvoza(sitoIzvoza(dbPath, pragovi, kvarovi, strpljivo))
	return strpljivo
}

// sitoArhive je sito po kojem svježa arhiva izdvaja sate kvara iz arhive:
// ista pravila i isti prepoznavač kvara kao lanac. Ulaganje ide noću, pa
// smije pričekati da se svojstva letve nauče. Iz arhive uzme zadnju dobru
// razinu letve kad je u bazi više nema. Kad se arhiva ili registar ne daju
// pročitati, vraća grešku, pa u popisu kvarova ostaju stari retci letve. nil
// bez prepoznavača kvara.
func sitoArhive(ocitanja, arhiva *sql.DB, o ovisnostiPrognoze) *prognoza.Sito {
	if o.strogo == nil {
		return nil
	}
	return prognoza.NovoSito(ocitanja, o.pragovi, o.strogo).SaStrogimMjerama(o.strogo.MjereSkoka).SArhivom(arhiva, o.arhivaPut)
}

// kvaroviZaIspravak daje preuzimanju vodostaja kvarove mjernog uređaja koje
// je potvrdila susjedna letva, istim pravilima kojima ih lanac ne uzima: iz
// tih se sati ne izvodi ispravak po ručnom očitanju. Čeka da se svojstva
// letve nauče, da ispravak nakon pokretanja programa ne bude drukčiji nego
// prije. Kvar ide po punim satima, pa obuhvaća i očitanja pola sata oko
// njih; onaj koji još traje nema kraja, jer nova očitanja s izvora još nisu
// upisana.
func kvaroviZaIspravak(sito *prognoza.Sito) func(context.Context, string, time.Time, time.Time) (models.RazdobljaKvara, error) {
	return func(ctx context.Context, letva string, od, do time.Time) (models.RazdobljaKvara, error) {
		potvrdjeni, err := sito.PotvrdjeniKvarovi(ctx, letva, od, do)
		var out models.RazdobljaKvara
		for _, k := range potvrdjeni {
			r := models.RazdobljeKvara{Od: k.Od.Add(-30 * time.Minute), Do: k.Do.Add(30 * time.Minute)}
			if k.Traje {
				r.Do = time.Time{}
			}
			out = append(out, r)
		}
		return out, err
	}
}

// pripremiKvarove uči svojstva letvi za kvar mjerila unaprijed, u
// pozadini; greška se samo zabilježi (stranica i prognoza ih tada uče kad
// zatrebaju).
func pripremiKvarove(ctx context.Context, p *plato.Procjenitelj) {
	if err := p.Pripremi(ctx); err != nil {
		log.Printf("Kvar mjerila: svojstva letvi nisu naučena unaprijed: %v", err)
	}
}

// prebrojiOcitanja jednom prebroji očitanja po letvi, u pozadini, odmah po
// pokretanju. Naslovna i popis letava ih broje pri svakom čitanju, a prvi put
// računalo mora cijelo kazalo pročitati s diska: korisnik bi to čekao i po
// sekundu. Sam broj ovdje nikome ne treba; greška se samo zabilježi.
func prebrojiOcitanja(ctx context.Context, ocitanja *repository.ReadingRepository) {
	if _, err := ocitanja.CountPerGauge(ctx); err != nil {
		log.Printf("Očitanja nisu prebrojena unaprijed: %v", err)
	}
}

// postaviCitacPrognoza daje poslužitelju bazu prognoza za čitanje. Veza je
// samo za čitanje, pa baze koje nema ne otvori: zove se tek nakon
// pokreniPrognozu, koja bazu napravi.
func postaviCitacPrognoza(server *web.Server, put string) {
	c, err := web.OtvoriPrognoze(put)
	if err != nil {
		log.Printf("Baza prognoza nije pronađena (%s) — grafovi rade bez prognoze", put)
		return
	}
	server.SetPrognoze(c)
	log.Printf("Baza prognoza: %s", put)
}

// pokreniPrognozu: prognoza se obnavlja čim stignu novi vodostaji, a ne po
// vlastitom satu — inače bi pola vremena stajala na starim brojkama a
// izgledala kao da je današnja. Kad baze prognoza nema ili je prazna,
// poslužitelj radi kao i dosad, samo bez prognoze, i vraća se nil; inače
// baza prognoza.
func pokreniPrognozu(o ovisnostiPrognoze) *sql.DB {
	database, recorder, peersService, node, server := o.baza, o.knjiga, o.mreza, o.cvor, o.posluzitelj
	javniUvoznik, razmjenaArh, syncCtx := o.uvoznik, o.razmjenaArh, o.ctx
	dbPath, nazivCvora, ulogePostavljene, ulogeErr := o.dbPath, o.nazivCvora, o.ulogePostavljene, o.ulogeErr
	pb, err := prognoza.Otvori(o.prognozePut)
	if err != nil {
		log.Printf("Prognoza se neće obnavljati: %v", err)
		return nil
	}
	prognoza.OsvjeziDnevnuPostavu(pb)
	ocitanjaRO, err := sql.Open("sqlite", db.SamoZaCitanje(dbPath))
	if err != nil {
		log.Printf("Prognoza se neće obnavljati: očitanja: %v", err)
		return nil
	}
	// Dok netko piše u arhivu, čitanje pričeka bravu umjesto da odmah javi
	// „database is locked” — namještanju bi tada ispala veza.
	arhivaRO, err := sql.Open("sqlite", db.SamoZaCitanje(o.arhivaPut)+"&_pragma=busy_timeout(5000)")
	if err != nil {
		log.Printf("Prognoza se neće obnavljati: arhiva: %v", err)
		return nil
	}
	osvjezivac := &prognoza.Osvjezivac{Baza: pb, Ocitanja: ocitanjaRO,
		Arhiva: arhivaRO, ArhivaPut: o.arhivaPut, Najdalje: 96, Model: prognoza.ModelLanac, Cvor: nazivCvora, Pragovi: o.pragovi, Kvarovi: o.kvarovi, Granica: o.granica}
	if !ulogePostavljene && ulogeErr == nil {
		zadrziUlogeOdPrije(pb, peersService)
	}
	primateljPrognoze.postavi(pb, recorder, func() bool { return ulogecvora.Izdaje(peersService) })
	ulogecvora.NaPromjenu(peersService, func(u ulogecvora.Uloge) {
		if !u.Izdaje {
			primateljPrognoze.nadoknadi()
		}
	})
	go prorjedjujIzdanja(syncCtx, recorder)
	go pokreniPrepoznavanjeDogadaja(syncCtx, novoPrepoznavanjeDogadaja(pb, database, o.arhivaPut))
	go pokreniNocnoSazimanje(syncCtx, novoNocnoSazimanje(database, dbPath, pb, o.prognozePut, javniUvoznik.Minuta))
	// Pričuvni Excel: veze naših letvi s mađarskim i srpskim iz arhive, uz
	// predupis zadnjih tuđih prognoza — za dan kad naša prognoza ne radi.
	server.SetPricuvno(func(ctx context.Context) prognoza.PricuvniPodaci {
		return osvjezivac.PricuvniIzracun(ctx, pb, time.Now(), models.Zagreb)
	})
	server.SetKisaSlivova(kisaSlivova(osvjezivac, arhivaRO, pb, peersService))
	oborineUvoznik, kisUvoznik, oborineDB := pripremiOborine(database, dbPath, node, server, osvjezivac)
	// Izdanje putuje razmjenom: ostali čvorovi ga upišu u svoju bazu
	// prognoza, a namješteni model i kiša idu uz njega.
	objaviIzdanje := objavljivacIzdanja(database, recorder, pb, oborineDB, nazivCvora)
	ledUvoznik := pripremiLed(database, arhivaRO, oborineUvoznik, server)
	// Svježa arhiva, ulaganje kišomjera i snijeg na tlu grade i izdaju jedan
	// za drugim, a ne da jedan drugome odgodi gradnju za sat (redArhive).
	redArh := &sync.Mutex{}
	arhivaURedu := uRedArhive(server, redArh)
	if oborineUvoznik != nil {
		pokreniSnijegNaTlu(syncCtx, snijegCvora{registar: database, arhiva: arhivaRO, oborine: oborineUvoznik,
			posluzitelj: server, red: redArh, izdaje: func() bool { return ulogecvora.Izdaje(peersService) },
			podaci: o.podaci, razmjenaArh: razmjenaArh})
	}
	uloge := func() ulogecvora.Uloge { return ulogecvora.Trenutne(peersService) }
	svjezaArh := novaSvjezaArhiva(database, oborineDB, o.podaci, uloge, arhivaURedu, razmjenaArh)
	svjezaArh.ulagac.Arhiva = arhivaRO // sliv nove mape i zaštita nizova koje arhiva već drži
	// sati kvara koje je potvrdila susjedna letva i sati koje lanac ne uzima
	// zbog skoka ne ulaze u arhivu (Odluke (19. 12. 2026.))
	sitoArh := sitoArhive(ocitanjaRO, arhivaRO, o)
	svjezaArh.ulagac.Kvarovi, svjezaArh.ulagac.Skokovi = kvaroviZaArhivu(sitoArh), skokoviZaArhivu(sitoArh)
	// ni sati koji čekaju ručno očitanje
	uzCekanje(osvjezivac, svjezaArh.ulagac, o.cekanje)
	krug := &satniKrug{
		uvoznik: javniUvoznik, mreza: peersService, baza: database, prognoze: pb,
		osvjezivac: osvjezivac, oborine: oborineUvoznik, kisomjeri: kisUvoznik, led: ledUvoznik,
		posluzitelj: arhivaURedu, razmjenaArh: razmjenaArh, podaci: o.podaci, objavi: objaviIzdanje,
		svjeza: svjezaArh, proba: probaNovogLanca(syncCtx, osvjezivac, arhivaRO, pb, o.prognozePut),
	}
	server.SetSvjezaArhiva(stanjeSvjezeZa(database, o.arhivaPut, o.podaci, uloge, svjezaArh))
	javniUvoznik.NakonPreuzimanja = krug.vrti
	javniUvoznik.Nedovrseno = krug.bezIzdanja
	tjednaCvora(syncCtx, server, uloge, pb, arhivaRO, database, o.obrana, javniUvoznik.UTijeku, osvjezivac, objaviIzdanje)
	ukljuciModel(server, pripremaModela(peersService, arhivaRO, pb, javniUvoznik, osvjezivac, objaviIzdanje),
		&urednikModela{pb: pb, arhiva: arhivaRO, ocitanja: ocitanjaRO, mreza: peersService, krug: javniUvoznik,
			izdaj: izdajPrimijenjenim(osvjezivac, objaviIzdanje)})
	return pb
}

// probaNovogLanca računa novi lanac uz svako naše izdanje i sprema ga u zasebnu
// bazu. Datoteke parametara traži u mapi uz bazu prognoza; dok ih nema, ne radi
// ništa. Ni stranice ni razmjena tu bazu ne čitaju.
func probaNovogLanca(program context.Context, osvjezivac *prognoza.Osvjezivac, arhivaRO, prognoze *sql.DB, prognozePut string) *novilanac.Proba {
	mapa := filepath.Dir(prognozePut)
	return novilanac.NovaProba(program, novilanac.Novi(filepath.Join(mapa, novilanac.ImeMape), osvjezivac, arhivaRO), filepath.Join(mapa, novilanac.ImeBaze), prognoze)
}

// objavljivacIzdanja vraća funkciju koja izdanje prognoze upisuje u knjigu za
// razmjenu, a grešku upisa bilježi u dnevnik programa i vraća pozivatelju.
func objavljivacIzdanja(baza *sql.DB, rec *ledger.Recorder, pb, oborine *sql.DB, cvor string) func(context.Context, *prognoza.Ishod) error {
	return func(ctx context.Context, ishod *prognoza.Ishod) error {
		if err := objaviPrognozu(ctx, baza, rec, pb, oborine, ishod, cvor); err != nil {
			log.Printf("prognoza: slanje razmjenom: %v", err)
			return err
		}
		return nil
	}
}

// zadrziUlogeOdPrije: čvor od prije uloga zadrži što je radio — ako je
// zadnjih tjedan dana izdavao prognozu, i dalje preuzima i izdaje. Novi čvor
// ne radi ni jedno dok mu se uloga ne uključi u Postavkama.
func zadrziUlogeOdPrije(pb *sql.DB, peersService *peers.Service) {
	var zadnje sql.NullInt64
	_ = pb.QueryRow(`SELECT max(nastalo) FROM izdanja WHERE knjiga = ''`).Scan(&zadnje)
	radio := zadnje.Valid && time.Since(time.Unix(zadnje.Int64, 0)) < 7*24*time.Hour
	if err := ulogecvora.Postavi(context.Background(), peersService, ulogecvora.Uloge{Preuzima: radio, Izdaje: radio}); err != nil {
		log.Printf("Uloge čvora nisu zapisane: %v", err)
	}
}

// kisaSlivova je kiša po slivovima na naslovnoj: palo i očekivano prema
// uobičajenom za međusliv (ERA5), s letvama na kojima će porasti voda.
func kisaSlivova(osvjezivac *prognoza.Osvjezivac, arhivaRO, pb *sql.DB, peersService *peers.Service) func(ctx context.Context) ([]prognoza.StanjeSliva, map[string][]prognoza.DnevnaIzdana, error) {
	return func(ctx context.Context) ([]prognoza.StanjeSliva, map[string][]prognoza.DnevnaIzdana, error) {
		ob := osvjezivac.Oborine
		if ob == nil {
			return nil, nil, fmt.Errorf("oborina po međuslivovima se na ovom računalu ne preuzima")
		}
		pragovi, err := prognoza.PragoviSlivova(arhivaRO, ob.Tocke)
		if err != nil {
			return nil, nil, err
		}
		oborine, izdano, err := kisaZaStanje(ctx, pb, zivaKisa(ob), ulogecvora.Izdaje(peersService))
		if err != nil {
			return nil, nil, err
		}
		// Dnevna istog izdanja kao satna; izdanje bez dnevne nema je.
		dnevne, _ := prognoza.DnevneIzdanja(pb, izdano)
		return prognoza.StanjeSlivovaSZadrzavanjem(pb, izdano, oborine, pragovi), dnevne, nil
	}
}

// zivaKisa je kiša po međuslivovima sada, kakvu izdavač pokazuje u kiši po
// slivovima. Kartica gleda što je palo, pa ide oborina bez modela snijega:
// tri dana unatrag za palo u 72 sata, a unaprijed onoliko dana koliko ih
// model zbraja, kao u kiši uz izdanje. S manje dana izdavač nije imao
// očekivano za 6 dana, a čvorovi koji kišu čitaju iz izdanja jesu.
func zivaKisa(ob *prognoza.OborinskiIzvor) func() (map[string]prognoza.DnevniNiz, error) {
	return func() (map[string]prognoza.DnevniNiz, error) {
		return prognoza.OborineOkoSada(ob.BezSnijega(), time.Now().Unix()/3600, 3, prognoza.DaniKiseUnaprijed)
	}
}

// kisaZaStanje vraća kišu po međuslivovima i sat izdanja čija dnevna
// prognoza ide uz nju. Izvoz ranijeg izdanja uzima kišu kakvu je to izdanje
// imalo; inače čvor koji izdaje prognozu uzima živu kišu, a ostali onu iz
// zadnjeg izdanja, jer kišu preuzima izdavač i ona stiže s izdanjem.
func kisaZaStanje(ctx context.Context, pb *sql.DB, ziva func() (map[string]prognoza.DnevniNiz, error),
	izdaje bool) (map[string]prognoza.DnevniNiz, int64, error) {
	if sat, ranije := web.IzdanjeZahtjeva(ctx); ranije {
		kisa, err := prognoza.KisaIzdanja(pb, sat)
		if err == nil && len(kisa) == 0 {
			err = fmt.Errorf("uz izdanje kiša po međuslivovima nije zapisana")
		}
		return kisa, sat, err
	}
	izdano, _, _ := prognoza.ZadnjeIzdanje(pb)
	if izdaje {
		kisa, err := ziva()
		return kisa, izdano, err
	}
	kisa, _, err := prognoza.ZadnjaKisa(pb)
	return kisa, izdano, err
}

// pripremiOborine otvori bazu oborina uz bazu prognoza: kišomjeri iz
// registra slivova, živi sati s Open-Meteo i mjerenja stvarnih kišomjera.
// Bez nje dnevni model radi kao i prije, bez oborine, a vraća se nil.
func pripremiOborine(database *sql.DB, dbPath string, node *peers.Node, server *web.Server, osvjezivac *prognoza.Osvjezivac) (oborineUvoznik *oborine.Uvoznik, kisUvoznik *kisomjeri.Uvoznik, oborineDB *sql.DB) {
	if ob, err := oborine.Otvori(filepath.Join(filepath.Dir(dbPath), "oborine.db")); err != nil {
		log.Printf("Oborine se neće preuzimati: %v", err)
	} else {
		oborineUvoznik = &oborine.Uvoznik{DB: ob, Tocke: oborine.TockeIzRegistra(database)}
		oborineDB = ob
		primateljPrognoze.postaviOborine(ob)
		// Stvarni kišomjeri: mjerenja se skupljaju u istu radnu bazu, a
		// jednom dnevno ulažu u arhivsko stablo. pljusak.com je javan;
		// DHMZ se čita s letva.voda.hr, koja traži prijavu računom domene
		// Hrvatskih voda — istim računom čvora kao mletva.voda.hr
		// (ime kao za e-poštu, bez "@voda.hr"), zaključanim ključem čvora.
		kisSpremiste := &kisomjeri.Spremiste{DB: ob}
		letvaRacun := racunSustava(repository.NewRacuniSustavaRepository(database),
			hidroview.Kljuc(node.PrivateKey().Seed()), "letva.voda.hr")
		if err := kisSpremiste.Pripremi(); err != nil {
			log.Printf("Stvarni kišomjeri se neće skupljati: %v", err)
		} else {
			kisUvoznik = &kisomjeri.Uvoznik{Spremiste: kisSpremiste, Postaje: kisomjeri.PostajeIzRegistra(database), Registar: database,
				Citaci: map[string]kisomjeri.Citac{"pljusak": &kisomjeri.Pljusak{}, "dhmz": &kisomjeri.Letva{Racun: letvaRacun}}}
			server.SetKisomjeriMjerenja(kisSpremiste)
		}
		if iz, err := izvorOborina(database, osvjezivac.Arhiva, oborineUvoznik); err != nil {
			log.Printf("Oborine: registar: %v", err)
		} else if iz != nil {
			osvjezivac.Oborine = iz
		}
	}
	return oborineUvoznik, kisUvoznik, oborineDB
}

// pripremiLed daje poslužitelju procjenu leda iz temperatura u bazi oborina
// i vraća uvoznik temperatura postaja leda; nil bez baze oborina. Točke su
// postaje iz registra letvi, a temperature traže cijelu sezonu unatrag.
// Temperatura vode dolazi iz očitanja u registru i iz arhive vodostaja.
func pripremiLed(registar, arhiva *sql.DB, ob *oborine.Uvoznik, server postaviLed) *oborine.Uvoznik {
	if ob == nil {
		return nil
	}
	server.SetLed(&led.Izvor{Postavke: led.PostavkeURadu, Lokacija: models.Zagreb,
		Temperature: func(od, do int64) (map[string]map[int64]float64, error) {
			_, temp, err := ob.SnijegITemperatura(od, do)
			return temp, err
		},
		TemperatureVode: vodaZaLed(registar, arhiva)})
	return &oborine.Uvoznik{DB: ob.DB, Tocke: tockeLeda(registar)}
}

// postaviLed je poslužitelj koji prima izvor procjene leda.
type postaviLed interface{ SetLed(*led.Izvor) }

// ledDanaUnatrag je najviše dana prošlosti koje Open-Meteo daje: dovoljno
// da zbroj hladnih dana na prvom pokretanju usred zime bude potpun
// (ledDanaUnatragZa).
const ledDanaUnatrag = 92

// tockeLeda su postaje leda iz registra kao točke za preuzimanje.
func tockeLeda(registar *sql.DB) func() ([]oborine.Tocka, error) {
	tocke := led.TockeIzRegistra(registar, led.PostavkeURadu)
	return func() ([]oborine.Tocka, error) {
		t, err := tocke()
		if err != nil {
			return nil, err
		}
		out := make([]oborine.Tocka, len(t))
		for i, x := range t {
			out[i] = oborine.Tocka{Code: x.Code, Lat: x.Lat, Lon: x.Lon}
		}
		return out, nil
	}
}

// izvorOborina slaže odakle prognoza uzima kišu: izvedene točke i stvarne
// kišomjere iz registra, satnu kišu, snijeg i temperaturu točaka i mjerenja
// kišomjera iz baze oborina, a zalihu snijega na tlu iz arhive i baze
// oborina. nil kad registar nema nijedne izvedene točke.
func izvorOborina(registar, arhiva *sql.DB, u *oborine.Uvoznik) (*prognoza.OborinskiIzvor, error) {
	tocke, err := prognoza.OborinskeTocke(registar)
	if err != nil || len(tocke) == 0 {
		return nil, err
	}
	stvarni, err := prognoza.KisomjeriKise(registar)
	if err != nil {
		return nil, err
	}
	zaliha := zalihaSnijegaZa(arhiva, u)
	zaliha.PostaviTocke(tocke)
	return &prognoza.OborinskiIzvor{Tocke: tocke, Satne: u.Satne, Kisomjeri: stvarni,
		Izmjerene: (&kisomjeri.Spremiste{DB: u.DB}).PoSatima,
		Snijeg:    u.SnijegITemperatura, ZalihaSnijega: zaliha.NaPocetku, SnijegNaTlu: zaliha.SnijegNaTlu}, nil
}

// snijegCvora je ono o čemu ovisi snijeg na tlu na čvoru.
type snijegCvora struct {
	registar, arhiva *sql.DB // registar slivova (gocop.db) i arhiva samo za čitanje
	oborine          *oborine.Uvoznik
	posluzitelj      *web.Server
	red              *sync.Mutex     // red poslova arhive ovog programa (redArhive); nil bez reda
	izdaje           func() bool     // čvor izdaje prognozu, pa jedini čita SNOWGRID
	podaci           string          // stablo izvornih datoteka arhive; prazno bez njega
	razmjenaArh      *razmjenaArhive // nil bez arhive
}

// pokreniSnijegNaTlu daje poslužitelju snijeg na tlu (SNOWGRID) izvedenih
// točaka alpskih slivova za karticu Snijeg u Alpama, stranicu kišomjera i
// Slivove. Kao vodostaje, izvor čita samo čvor koji izdaje prognozu: on
// preuzeto ulaže u arhivu i izdaje pakete točaka, a tekuću sezonu šalje uz
// izdanje. Ostali čvorovi povijest dobiju paketima, a sezonu s izdanjem.
func pokreniSnijegNaTlu(ctx context.Context, s snijegCvora) {
	naTlu := &oborine.SnijegNaTlu{DB: s.oborine.DB, Arhiva: s.arhiva, Smije: s.izdaje,
		Tocke: oborine.TockeAlpskihSlivova(s.registar, snijeg.Oznake()), Javi: log.Printf}
	izvor := izvorSnijega(s.registar, s.arhiva, s.oborine, naTlu)
	u := &snijegUArhivu{naTlu: naTlu, podaci: s.podaci, razmjenaArh: s.razmjenaArh}
	if s.posluzitelj != nil {
		u.arh = uRedArhive(s.posluzitelj, s.red)
	}
	naTlu.NakonUpisa = func() {
		u.ulozi()
		izvor.Zaboravi()
	}
	primateljPrognoze.naSnijeg(izvor.Zaboravi)
	if s.razmjenaArh != nil {
		s.razmjenaArh.naUgradnju(izvor.Zaboravi)
	}
	s.posluzitelj.SetSnijegNaTlu(izvor)
	vrtiSnijegNaTlu(ctx, naTlu)
}

// izvorSnijega slaže snijeg na tlu za prikaz: točke iz registra, SNOWGRID
// iz arhive i baze oborina (naTlu.Nizovi), satni nizovi iz baze oborina, a
// za točku bez SNOWGRID-a model snijega prognoze. Upozorenje o kiši i topljenju računa svaki čvor sam: satnu
// kišu s prognozom, snijegom i temperaturom čvor koji ne izdaje prognozu
// dobije uz izdanje (tablica satne), a razine vode iz svoje arhive.
func izvorSnijega(registar, arhiva *sql.DB, u *oborine.Uvoznik, naTlu *oborine.SnijegNaTlu) *snijeg.Izvor {
	return &snijeg.Izvor{
		Tocke:  func() ([]prognoza.OborinskaTocka, error) { return prognoza.OborinskeTocke(registar) },
		NaTlu:  naTlu.Nizovi,
		Satne:  u.Satne,
		Snijeg: u.SnijegITemperatura,
		Model:  zalihaSnijegaZa(arhiva, u).Sezona,
		Voda: func(sada int64) (voda, kisa map[string]prognoza.DnevniNiz, err error) {
			iz, err := izvorOborina(registar, arhiva, u)
			if err != nil {
				return nil, nil, err
			}
			return snijeg.VodaIzOborina(iz, sada)
		},
		PovijestVode: func() (map[string]prognoza.DnevniNiz, error) {
			tocke, err := prognoza.OborinskeTocke(registar)
			if err != nil {
				return nil, err
			}
			return prognoza.DnevneOborine(arhiva, alpskeTocke(tocke))
		},
	}
}

// alpskeTocke su točke alpskih međuslivova.
func alpskeTocke(tocke []prognoza.OborinskaTocka) []prognoza.OborinskaTocka {
	var out []prognoza.OborinskaTocka
	for _, t := range tocke {
		if _, alpski := snijeg.AlpskiSliv(t.Sliv); alpski {
			out = append(out, t)
		}
	}
	return out
}

// vrtiSnijegNaTlu pokrene preuzimanje snijega na tlu u pozadini; testovi ga
// zamjenjuju, jer pravo ide na internet
var vrtiSnijegNaTlu = func(ctx context.Context, s *oborine.SnijegNaTlu) { go s.Vrti(ctx) }

// zalihaSnijega pamti zalihu snijega na tlu kroz satne krugove, jer se izvor
// oborina slaže iznova svaki krug, a zaliha se računa jednom na dan.
var zalihaSnijega struct {
	sync.Mutex
	arhiva, oborine *sql.DB
	z               *prognoza.ZalihaSnijega
}

// zalihaSnijegaZa vraća zalihu snijega za arhivu i bazu oborina, istu dok se
// one ne promijene.
func zalihaSnijegaZa(arhiva *sql.DB, u *oborine.Uvoznik) *prognoza.ZalihaSnijega {
	zalihaSnijega.Lock()
	defer zalihaSnijega.Unlock()
	if zalihaSnijega.z == nil || zalihaSnijega.arhiva != arhiva || zalihaSnijega.oborine != u.DB {
		zalihaSnijega.arhiva, zalihaSnijega.oborine = arhiva, u.DB
		zalihaSnijega.z = &prognoza.ZalihaSnijega{Arhiva: arhiva, Satne: u.Satne, Snijeg: u.SnijegITemperatura,
			NaTlu: snijegNaTluZaZalihu(&oborine.SnijegNaTlu{DB: u.DB, Arhiva: arhiva})}
	}
	return zalihaSnijega.z
}

// snijegNaTluZaZalihu daje zalihi snijega SNOWGRID točke iz arhive i baze
// oborina (SnijegNaTlu.Nizovi), za dane od–do bez dana do. Kad se ne da
// pročitati, zaliha ide bez poravnanja, a greška u dnevnik; prognoza zbog
// toga ne smije ostati bez snijega.
func snijegNaTluZaZalihu(naTlu *oborine.SnijegNaTlu) func(tocka string, od, do int64) (map[int64]float64, error) {
	return func(tocka string, od, do int64) (map[int64]float64, error) {
		n, err := naTlu.Nizovi([]string{tocka}, od, do-1)
		if err != nil {
			log.Printf("prognoza: snijeg na tlu za %s se ne da pročitati, zaliha ide bez poravnanja: %v", tocka, err)
			return map[int64]float64{}, nil
		}
		return n[tocka], nil
	}
}

// zaboraviDnevneModele baca naučene dnevne modele, pa ih idući krug uči
// iznova; testovi ga zamjenjuju brojačem.
var zaboraviDnevneModele = prognoza.ZaboraviDnevneModele

// Namještanje lanca i provjera unatrag; testovi ih zamjenjuju, jer pravi
// traže punu arhivu
var (
	namjestiLanac   = prognoza.NamjestiLanac
	provjeriUnatrag = prognoza.ProvjeriUnatrag
)

// pripremaModela je priprema modela iz aplikacije (Prognoze → Pripremi
// model): namjesti lanac iz arhive, provjerom unatrag zapiše promašaje i odmah
// izda prognozu novim modelom. Dnevni modeli uče se iznova već idući krug, a
// ne tek iza zagrebačke ponoći.
func pripremaModela(peersService *peers.Service, arhivaRO, pb *sql.DB, javniUvoznik *javnivodostaji.Uvoznik, osvjezivac *prognoza.Osvjezivac, objaviIzdanje func(context.Context, *prognoza.Ishod) error) func(ctx context.Context, p *poslovi.Posao) error {
	return func(ctx context.Context, p *poslovi.Posao) error {
		if !ulogecvora.Izdaje(peersService) {
			return fmt.Errorf("model nije pripremljen: ovo računalo ne izdaje prognozu, pa model prima razmjenom. Model se priprema na računalu kojemu je uključeno „Izdaje prognozu” (Administracija → Ovo računalo i mreža → Uloge ovog računala)")
		}
		zaboraviDnevneModele()
		n, m, err := namjestiIProvjeri(arhivaRO, pb, p)
		if err != nil {
			return err
		}
		izdano, err := izdajNovimModelom(ctx, p, javniUvoznik.UTijeku(), osvjezivac, objaviIzdanje)
		if err != nil {
			return err
		}
		p.Zavrsi(opisPripremeModela(n, m, izdano), nil)
		return nil
	}
}

// namjestiIProvjeri namjesti lanac iz arhive i provjerom unatrag izmjeri
// promašaje; vraća koliko je pojasa spremljeno i koliko promašaja zapisano.
// Novi model slaže se u privremenoj bazi, s retcima letvi iz sadašnjeg modela,
// i tek gotov zamijeni stari, odjednom. Kad ijedan korak ne uspije, model
// ostaje kakav je bio.
func namjestiIProvjeri(arhivaRO, pb *sql.DB, p *poslovi.Posao) (pojasa, promasaja int, err error) {
	radna, pocisti, err := privremenaBazaPrognoza()
	if err != nil {
		return 0, 0, err
	}
	defer pocisti()
	if pojasa, promasaja, err = namjestiUBazu(arhivaRO, pb, radna, p); err != nil {
		return 0, 0, err
	}
	return pojasa, promasaja, prepisiModel(radna, pb)
}

// namjestiUBazu slaže novi model u bazu radna: s retcima letvi iz sadašnjeg
// modela u pb namjesti lanac iz arhive i provjerom unatrag zapiše promašaje.
// Model u pb se ne dira.
func namjestiUBazu(arhivaRO, pb, radna *sql.DB, p *poslovi.Posao) (pojasa, promasaja int, err error) {
	if err := prepisiModel(pb, radna); err != nil {
		return 0, 0, err
	}
	pojasa, err = namjestiLanac(arhivaRO, radna, prognoza.OpcijeNamjestanja{Dnevnik: p, Korak: p.Korak})
	if err != nil {
		return 0, 0, err
	}
	p.Korak("provjera unatrag i zapis promašaja", 0, 0)
	o := prognoza.ZadaneOpcijeProvjere()
	o.Zapisi, o.Dnevnik = true, p
	promasaja, err = provjeriUnatrag(arhivaRO, radna, o)
	return pojasa, promasaja, err
}

// prepisiModel zamjenjuje model u jednoj bazi prognoza modelom iz druge.
func prepisiModel(iz, u *sql.DB) error {
	paket, _, err := prognoza.SastaviModel(iz)
	if err != nil {
		return err
	}
	return prognoza.PrimiModel(u, paket)
}

// izdajNovimModelom izda prognozu novim modelom i vrati rečenicu o tome za
// završnu poruku pripreme. Ako satni krug upravo traje, novo izdanje
// pričeka idući sat: dva izdavanja istog sata ne idu jedno preko drugog.
func izdajNovimModelom(ctx context.Context, p *poslovi.Posao, krugTraje bool, osvjezivac *prognoza.Osvjezivac,
	objaviIzdanje func(context.Context, *prognoza.Ishod) error) (string, error) {
	if krugTraje {
		return "novi model vrijedi od idućeg satnog kruga, jer krug upravo traje", nil
	}
	p.Korak("ponovno izdavanje prognoze", 0, 0)
	iznova := *osvjezivac
	iznova.Iznova = true
	ishod, err := iznova.Osvjezi(ctx)
	if err != nil {
		return "", fmt.Errorf("model je spremljen, ali izdavanje nije uspjelo: %w", err)
	}
	if err := iznova.Zapisi(ishod); err != nil {
		return "", fmt.Errorf("model je spremljen, ali zapis prognoze nije uspio: %w", err)
	}
	sat := time.Unix(ishod.Sada*3600, 0).In(models.Zagreb).Format("2.1. u 15:04")
	if err := objaviIzdanje(ctx, ishod); err != nil {
		return "prognoza je izračunata novim modelom za " + sat +
			", ali nije zapisana za razmjenu; ostala je na ovom računalu", nil
	}
	return "prognoza je izdana novim modelom za " + sat, nil
}
