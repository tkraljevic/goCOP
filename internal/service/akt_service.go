package service

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"log"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gocop/internal/razmjena"

	"gocop/internal/models"
	"gocop/internal/pdfw"
	"gocop/internal/posta"
	"gocop/internal/repository"
	"gocop/internal/slike"
)

// AktService sastavlja, čuva i ovjerava akte o stupnju obrane. Akt se
// proglašava po vodomjeru i branjenom području, a dionice slijede iz toga:
// one za koje je vodomjer mjerodavan. Primatelji dolaze iz registra
// primatelja, iz ugroženih područja dionica (županije i općine, od
// izvanrednog stanja) i iz zaduženja na dionicama (rukovoditelji).
type AktService struct {
	repo        *repository.AktiRepository
	stations    *repository.StationRepository
	sections    *repository.SectionRepository
	territories *repository.TerritoryRepository
	readings    *repository.ReadingRepository
	users       *UserService
	episodes    *EpisodeService
	cvor        string
	kljuc       ed25519.PrivateKey // ključ čvora kojim se ovjera potpisuje
	// vode su registar voda: iz njega akt piše vodu letve (vodaAkta); nil je
	// voda kako je upisana uz letvu
	vode  *repository.WatercourseRepository
	posta posta.Postavke // poslužitelj e-pošte za slanje akata
	// kvar je provjera kvara mjernog uređaja (ProvjeraKvara): očitanja pod
	// ručnom oznakom kvara akt ne nudi, a nepotvrđeno ne uzima sam; nil je
	// kao prije
	kvar *ProvjeraKvara
	// aktivna vraća otvoren dnevnik COP-a sektora: bez njega (nil, nil) je
	// obrana preventivna i akti se ne sastavljaju ni ne ovjeravaju; greška
	// znači da se dnevnici nisu dali pročitati, pa se ne traži otvaranje
	// novog dnevnika. objavi upisuje ovjeren akt u dnevnike. Bez oboje (u
	// testu) pravilo ne vrijedi.
	aktivna func(ctx context.Context, sektor string) (*models.Journal, error)
	objavi  func(ctx context.Context, u *models.User, a *models.Akt, j *models.Journal) []string
	// pocetak vraća najranije otvoren dnevnik COP-a sektora, čije je
	// otvaranje donja granica „Vrijedi od”; bez njega granica je otvaranje
	// dnevnika koji vraća aktivna
	pocetak func(ctx context.Context, sektor string) (*models.Journal, error)
	// povijest drži po jednu bravu po sektoru (sektor → *sync.Mutex):
	// izvođenje povijesti obrane, od čitanja akata do upisa epizoda, jedan
	// je kritični odsječak, pa se ovjera, storno i krug čvora ne preklapaju
	povijest sync.Map
	// slanjeUTijeku su akti koji se s ovog računala upravo šalju e-poštom
	// (id akta → true): drugo slanje istog akta čeka da prvo završi
	slanjeUTijeku sync.Map
	// nedovrseno: koraci nakon upisa akta koji nisu uspjeli, po ID-u akta
	nedovrseno   map[string][]string
	nedovrsenoMu sync.Mutex
}

// bravaPovijesti je brava izvođenja povijesti obrane sektora
func (s *AktService) bravaPovijesti(sektor string) *sync.Mutex {
	b, _ := s.povijest.LoadOrStore(sektor, &sync.Mutex{})
	return b.(*sync.Mutex)
}

// SetObrana daje servisu pravilo aktivne obrane i objavu akata u dnevnike
func (s *AktService) SetObrana(aktivna func(ctx context.Context, sektor string) (*models.Journal, error), objavi func(ctx context.Context, u *models.User, a *models.Akt, j *models.Journal) []string) {
	s.aktivna, s.objavi = aktivna, objavi
}

// SetPocetakObrane daje servisu najranije otvoren dnevnik COP-a sektora:
// „Vrijedi od” ne smije biti prije otvaranja aktivne obrane, ni kad je u
// sektoru otvoren i noviji dnevnik (Odluke (8. 10. 2026.), pitanje 17)
func (s *AktService) SetPocetakObrane(pocetak func(ctx context.Context, sektor string) (*models.Journal, error)) {
	s.pocetak = pocetak
}

// AktivnaObrana vraća otvoren dnevnik COP-a sektora, (nil, nil) kad je obrana
// preventivna, ili grešku kad se dnevnici nisu dali pročitati; bez pravila
// (nil) vraća (nil, nil), a ErrPreventivna se ne diže
func (s *AktService) AktivnaObrana(ctx context.Context, sektor string) (*models.Journal, error) {
	if s == nil || s.aktivna == nil {
		return nil, nil
	}
	return s.aktivna(ctx, sektor)
}

// UPreventivnoj javlja je li sektor u preventivnoj obrani: nema otvorenog
// dnevnika COP-a, pa se akt ne sastavlja, nego se prvo otvara dnevnik (Odluke
// (6. 11. 2026.)). Bez pravila aktivne obrane i kad se dnevnici ne daju
// pročitati nije, kao u trebaAktivnu.
func (s *AktService) UPreventivnoj(ctx context.Context, sektor string) bool {
	if s == nil || s.aktivna == nil || sektor == "" {
		return false
	}
	return nemaOtvorenogDnevnika(s.aktivna(ctx, sektor))
}

// nemaOtvorenogDnevnika javlja da su dnevnici uredno pročitani i otvorenog nema
func nemaOtvorenogDnevnika(j *models.Journal, err error) bool { return err == nil && j == nil }

// trebaAktivnu provjerava da je obrana u sektoru akta aktivna; kad se
// dnevnici ne daju pročitati, ne brani ovjeru ni ne traži novi dnevnik
func (s *AktService) trebaAktivnu(ctx context.Context, a *models.Akt) (*models.Journal, error) {
	if s.aktivna == nil {
		return nil, nil
	}
	j, err := s.aktivna(ctx, a.Sektor)
	if nemaOtvorenogDnevnika(j, err) {
		return nil, ErrPreventivnaObrana{Sektor: a.Sektor}
	}
	return j, nil
}

// SetKljuc daje servisu ključ čvora; bez njega se ovjera ne potpisuje
func (s *AktService) SetKljuc(k ed25519.PrivateKey) { s.kljuc = k }

// SetVode daje servisu registar voda, iz kojeg akt piše vodu letve
func (s *AktService) SetVode(v *repository.WatercourseRepository) { s.vode = v }

// SetProvjeraKvara daje aktu i epizodama obrane provjeru kvara mjernog
// uređaja.
func (s *AktService) SetProvjeraKvara(p *ProvjeraKvara) {
	s.kvar = p
	if s.episodes != nil {
		s.episodes.kvar = p
	}
}

// Stanja elektroničkog potpisa akta
const (
	PotpisVrijedi   = "VRIJEDI"
	PotpisNeVrijedi = "NE_VRIJEDI"
	PotpisNema      = "NEMA"
)

// ProvjeriPotpis provjerava potpis akta javnim ključem čvora koji ga je
// ovjerio: vrijedi ako sadržaj od ovjere nije mijenjan
func ProvjeriPotpis(a *models.Akt) string {
	if a == nil || a.Potpis == "" || a.KljucCvora == "" {
		return PotpisNema
	}
	pub, err := razmjena.ParsePublicKey(a.KljucCvora)
	if err != nil {
		return PotpisNeVrijedi
	}
	sig, err := base64.StdEncoding.DecodeString(a.Potpis)
	if err != nil {
		return PotpisNeVrijedi
	}
	if ed25519.Verify(pub, a.PorukaPotpisa(), sig) {
		return PotpisVrijedi
	}
	return PotpisNeVrijedi
}

func NewAktService(repo *repository.AktiRepository, stations *repository.StationRepository, sections *repository.SectionRepository,
	territories *repository.TerritoryRepository, readings *repository.ReadingRepository, users *UserService, episodes *EpisodeService, cvor string) *AktService {
	return &AktService{repo: repo, stations: stations, sections: sections, territories: territories, readings: readings, users: users, episodes: episodes, cvor: cvor}
}

// ZahtjevAkta je što čovjek zada; ostalo se izvede
type ZahtjevAkta struct {
	StationID string
	Radnja    string
	Stupanj   models.DefensePhase
	Vrijedi   time.Time
	Prognoza  string // prazno = po izmjerenom vodostaju
	Napomena  string
	Dionice   []string // prazno = sve za koje je vodomjer mjerodavan u području
	// Dijelovi su označeni dijelovi po dionici (brojevi dijelova). nil znači
	// da obrazac dijelove nije nudio, pa se uzimaju zadani (DijeloviDionice);
	// inače dionica s više dijelova bez ijednog označenog je greška unosa.
	Dijelovi map[string][]int
	// Podrucje je branjeno područje akta; 0 = jedino područje dionica.
	// Akt se nikad ne izdaje za više područja (Odluke (9. 11. 2026.)).
	Podrucje int
	// OcitanjeID je očitanje na koje se akt poziva; prazno = zadnje, osim
	// kad zadnje nije potvrđeno (mjerni uređaj u kvaru): tada je bez
	// očitanja. Tendencija prazno = izračunata prema očitanju prije
	// odabranoga.
	OcitanjeID string
	Tendencija string
	// BezOcitanja: uz prazan OcitanjeID akt se ne poziva ni na jedno
	// očitanje, i kad je zadnje u međuvremenu postalo potvrđeno (obrazac je
	// otvoren dok je uređaj bio u kvaru)
	BezOcitanja bool
	// RucniCm i RucnoKad su vodostaj i vrijeme upisani rukom, kad automatika
	// u to vrijeme ne pokazuje dobro; imaju prednost pred OcitanjeID
	RucniCm  *int
	RucnoKad time.Time
	// RucnaJedinica i RucnaKota su jedinica u kojoj je RucniCm upisan i upisana
	// kota (models.Reading.Jedinica i KotaCm), na letvi koja smije primiti kotu
	RucnaJedinica string
	RucnaKota     *int
	// PrekidaAktID je akt o uspostavi koji prekid stavlja izvan snage;
	// prazno = akti istog stupnja, po bilo kojem vodomjeru, koji na
	// dionicama prekida još traju
	PrekidaAktID string
	// PotvrdaVrijedi: osoba je izričito potvrdila „Vrijedi od” više od 24
	// sata unatrag ili više od 3 dana unaprijed (Odluke (8. 10. 2026.),
	// pitanje 17); potvrda se bilježi uz akt
	PotvrdaVrijedi bool
	// Led: obrana od leda (pripremno stanje, redovna i izvanredna obrana).
	// Akt o prekidu ne gleda ovo polje kad ima akt koji prekida, nego
	// nasljeđuje njegov razlog.
	Led bool
}

// Pripremi sastavlja nacrt akta iz vodomjera: dionice, zadnji vodostaj s
// tendencijom, potpisnik po stupnju i primatelji. Ništa ne sprema.
func (s *AktService) Pripremi(ctx context.Context, perms *models.UserPermissions, u *models.User, z ZahtjevAkta) (*models.Akt, error) {
	if perms == nil || u == nil {
		return nil, ErrUnauthorized
	}
	if z.Radnja != models.AktUspostava && z.Radnja != models.AktPrekid {
		return nil, fmt.Errorf("odaberi uspostavu ili prekid")
	}
	if !z.Stupanj.InForce() {
		return nil, fmt.Errorf("odaberi stadij obrane")
	}
	id, err := uuid.Parse(z.StationID)
	if err != nil {
		return nil, fmt.Errorf("neispravan vodomjer")
	}
	st, err := s.stations.GetStationByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, fmt.Errorf("vodomjer ne postoji")
	}
	a := &models.Akt{
		Radnja: z.Radnja, Stupanj: z.Stupanj, StationID: st.ID.String(), StationName: st.Name,
		Watercourse: s.vodaAkta(ctx, st), Prognoza: strings.TrimSpace(z.Prognoza), Napomena: strings.TrimSpace(z.Napomena),
		Vrijedi: z.Vrijedi, Status: models.AktNacrt, Led: z.Led,
		IzradioID: u.ID.String(), Izradio: u.FullName, IzradenoAt: time.Now(),
	}
	if a.Vrijedi.IsZero() {
		a.Vrijedi = time.Now().Truncate(time.Minute)
	}

	if err := s.dosegAkta(ctx, a, st, z); err != nil {
		return nil, err
	}
	if !s.smijeSastaviti(perms, a) {
		return nil, fmt.Errorf("%w: %s", ErrUnauthorized, tkoSastavlja(a.Sektor))
	}

	// odabrano ili rukom upisano očitanje i tendencija prema očitanju prije njega
	if a.Prognoza == "" {
		if err := s.vodostajAkta(ctx, a, st, z); err != nil {
			return nil, err
		}
	}
	if z.Tendencija != "" && models.TendencijaNaziv(z.Tendencija) != "" {
		a.Tendencija = z.Tendencija
	}
	if a.Radnja == models.AktPrekid {
		if err := s.veziPrekid(ctx, a, z.PrekidaAktID); err != nil {
			return nil, err
		}
	}
	if a.Led && !models.LedDopusten(a.Stupanj) {
		return nil, fmt.Errorf("izvanredno stanje se ne proglašava zbog leda; makni kvačicu „Obrana od leda” ili odaberi pripremno stanje, redovnu ili izvanrednu obranu")
	}
	a.Potpisnik = s.potpisnik(a)
	a.Potvrde = potvrdeVrijedi(a, u, z.PotvrdaVrijedi, time.Now())
	a.Primatelji, a.UpozorenjaPrimatelja = s.sloziPrimatelje(ctx, a)
	return s.upisiTekstIzSprance(ctx, a)
}

// upisiTekstIzSprance čita tekst akata sektora i upisuje ga u nacrt; kad se
// spremljeni tekst sektora ne da pročitati, nacrt se ne slaže.
func (s *AktService) upisiTekstIzSprance(ctx context.Context, a *models.Akt) (*models.Akt, error) {
	sp, err := s.repo.GetSpranca(ctx, a.Sektor)
	if err != nil {
		log.Printf("akt, špranča sektora %s: %v", a.Sektor, err)
		return nil, fmt.Errorf("tekst akata sektora %s trenutačno se ne da pročitati; pokušaj ponovno malo kasnije", a.Sektor)
	}
	a.Uvod, a.Zavrsno, a.Poveznice = sp.Uvod(*a), sp.ZavrsnoZa(*a), strings.TrimSpace(sp.Poveznice)
	return a, nil
}

// vodostajAkta upisuje u akt vodostaj na koji se poziva: rukom upisan
// (rucniVodostaj) ili odabrano očitanje. Bez izbora uzima zadano
// (IzborAkta.Zadano). Tendencija je prema očitanju letve prije njega. Rukom
// upisan broj ne treba popis očitanja: kad se popis ne da pročitati, akt
// nastaje bez tendencije.
func (s *AktService) vodostajAkta(ctx context.Context, a *models.Akt, st *models.Station, z ZahtjevAkta) error {
	izbor, err := s.IzborOcitanja(ctx, st, 0)
	if z.RucniCm != nil {
		if err != nil {
			log.Printf("akt: očitanja letve %s se ne daju pročitati, tendencija se ne računa: %v", st.Name, err)
		}
		return rucniVodostaj(a, st, *z.RucniCm, z.RucnoKad, samaOcitanja(izbor.Ocitanja), time.Now())
	}
	if err != nil {
		return err
	}
	i, err := izbor.odabrano(z, st.Name)
	if err != nil || i < 0 {
		return err
	}
	o := izbor.Ocitanja[i]
	v := *o.LevelCm
	a.VodostajCm, a.VodostajKad = &v, o.MeasuredAt
	a.Tendencija = tendencijaPrema(v, samaOcitanja(izbor.Ocitanja[i+1:]))
	a.VodostajNapomena = napomenaVodostajaAkta(o.Stanje)
	return nil
}

// OcitanjeZaAkt je očitanje za izbor u obrascu akta, sa stanjem kvara
// mjernog uređaja.
type OcitanjeZaAkt struct {
	models.Reading
	Stanje StanjeOcitanja
}

// IzborAkta su očitanja letve za izbor u obrascu akta i ono koje akt uzima
// bez izbora.
type IzborAkta struct {
	// Ocitanja su očitanja za izbor, od najnovijeg (OcitanjaZaAkt), bez
	// vrijednosti uređaja pod ručnom oznakom kvara, svako sa stanjem kvara.
	Ocitanja []OcitanjeZaAkt
	// Zadano je redni broj očitanja koje akt uzima bez izbora; -1 kad ga
	// nema.
	Zadano int
	// BezZadanog je kvar mjernog uređaja zbog kojeg zadanog nema: obrazac
	// tada nudi prazan izbor i kaže zašto. Bez kvara je prazan.
	BezZadanog StanjeOcitanja
	// podOznakom su ID-ovi očitanja izostavljenih jer su pod ručnom
	// oznakom kvara.
	podOznakom map[string]bool
	// zadnjePodOznakom javlja da je pod oznakom i najnovije očitanje letve.
	zadnjePodOznakom bool
}

// odabrano je redni broj očitanja koje akt uzima prema zahtjevu z: ono koje
// je korisnik odabrao, a bez izbora zadano; -1 kad akt ide bez očitanja.
// Letva je ime letve, za poruku kad odabranog više nema na popisu.
func (izbor *IzborAkta) odabrano(z ZahtjevAkta, letva string) (int, error) {
	if z.OcitanjeID == "" {
		if z.BezOcitanja {
			return -1, nil
		}
		return izbor.Zadano, nil
	}
	i := slices.IndexFunc(izbor.Ocitanja, func(o OcitanjeZaAkt) bool { return o.ID.String() == z.OcitanjeID })
	switch {
	case i >= 0:
		return i, nil
	case izbor.podOznakom[z.OcitanjeID]:
		return -1, fmt.Errorf("odabrano očitanje letve %s više se ne nudi: mjerni uređaj je u međuvremenu označen kao pokvaren. Odaberi drugo očitanje ili upiši vodostaj", letva)
	}
	return -1, fmt.Errorf("odabrano očitanje nije među očitanjima vodomjera %s", letva)
}

// dodaj stavlja u izbor očitanja sva, od najnovijeg, sa stanjem kvara k,
// najviše do limit; ona pod ručnom oznakom kvara izostavi i zapamti.
func (izbor *IzborAkta) dodaj(sva []models.Reading, k KvarLetve, limit int) {
	for _, o := range sva {
		stanje := k.Za(o)
		switch {
		case stanje.Slucaj == KvarOznacen:
			izbor.podOznakom[o.ID.String()] = true
			izbor.zadnjePodOznakom = izbor.zadnjePodOznakom || len(izbor.Ocitanja) == 0
		case len(izbor.Ocitanja) < limit:
			izbor.Ocitanja = append(izbor.Ocitanja, OcitanjeZaAkt{Reading: o, Stanje: stanje})
		}
	}
}

// IzborOcitanja su očitanja letve za izbor u obrascu akta (IzborAkta);
// limit 0 znači zadanih 200. Očitanja pod ručnom oznakom kvara izostave se
// prije granice, pa ih na popisu ima do limit i kad je oznaka duga.
func (s *AktService) IzborOcitanja(ctx context.Context, st *models.Station, limit int) (IzborAkta, error) {
	if limit <= 0 {
		limit = 200
	}
	izbor := IzborAkta{Zadano: -1, podOznakom: map[string]bool{}}
	sva, err := s.OcitanjaZaAkt(ctx, st.ID.String(), limit)
	if err != nil {
		return izbor, err
	}
	sada := s.kvar.Sada()
	od := sada
	if len(sva) > 0 {
		od = sva[len(sva)-1].MeasuredAt
	}
	k := s.kvar.Letve(ctx, st, od, sada)
	izbor.dodaj(sva, k, limit)
	if err := s.dopuniIzbor(ctx, st, &izbor, sva, k, limit); err != nil {
		return izbor, err
	}
	izbor.Zadano, izbor.BezZadanog = zadanoOcitanje(izbor.Ocitanja, izbor.zadnjePodOznakom, k.UTrenutku(sada), sada)
	return izbor, nil
}

// najviseStranicaIzbora: iza duge oznake kvara izbor traži dobra očitanja
// najviše toliko puta po limit očitanja unatrag.
const najviseStranicaIzbora = 10

// dopuniIzbor dodaje u izbor očitanja starija od sva dok ih nije limit, kad
// su neka izostavljena jer su pod ručnom oznakom kvara; k je stanje kvara u
// razdoblju očitanja sva.
func (s *AktService) dopuniIzbor(ctx context.Context, st *models.Station, izbor *IzborAkta, sva []models.Reading, k KvarLetve, limit int) error {
	for stranica := 0; stranica < najviseStranicaIzbora && len(izbor.podOznakom) > 0 && len(izbor.Ocitanja) < limit && len(sva) > 0; stranica++ {
		var err error
		if sva, err = s.ocitanjaPrije(ctx, st.ID.String(), sva[len(sva)-1].MeasuredAt, limit); err != nil {
			return err
		}
		izbor.dodaj(sva, s.kvarStarijih(ctx, st, sva, k), limit)
	}
	return nil
}

// kvarStarijih je stanje kvara letve za starija očitanja sva, od najnovijeg.
// Stanje k pročitano je za novija i ne zna kvarove koje je program prepoznao
// prije njih, pa se čita ponovno. Ne čita se dok su sva pod ručnom oznakom
// kvara: nju k zna u cijelosti.
func (s *AktService) kvarStarijih(ctx context.Context, st *models.Station, sva []models.Reading, k KvarLetve) KvarLetve {
	if !slices.ContainsFunc(sva, func(o models.Reading) bool { return !k.PodOznakom(o) }) {
		return k
	}
	return s.kvar.Letve(ctx, st, sva[len(sva)-1].MeasuredAt, sva[0].MeasuredAt)
}

// zaustavljaIzborOcitanja: kad starija očitanja drži zatvorena arhiva, nude se
// ona iz baze; izbor staje tek kad u bazi nema nijednog.
func zaustavljaIzborOcitanja(sva []models.Reading, err error) bool {
	return err != nil && (!errors.Is(err, repository.ErrArhivaZaboravljenih) || len(sva) == 0)
}

// ocitanjaPrije su očitanja letve za akt (kao OcitanjaZaAkt) starija od
// prije, najviše limit.
func (s *AktService) ocitanjaPrije(ctx context.Context, stationID string, prije time.Time, limit int) ([]models.Reading, error) {
	sva, err := s.readings.List(ctx, repository.ReadingFilter{StationID: stationID, To: prije.Add(-time.Nanosecond), Limit: limit})
	if zaustavljaIzborOcitanja(sva, err) {
		return nil, err
	}
	return slices.DeleteFunc(sva, func(o models.Reading) bool { return !o.VodostajZaStadij() }), nil
}

// zadanoOcitanje je redni broj očitanja koje akt uzima bez izbora: zadnje,
// osim kad nije potvrđeno ili kad vrijednosti uređaja sad čekaju ručno
// očitanje (B), a zadnje nije ručno: ručni upis operatera uvijek vrijedi.
// Kad je uređaj pod ručnom oznakom kvara (A), zadnje dobro očitanje zadano
// je samo ako je od dana akta (Odluke (23. 12. 2026.)).
// Bez zadanog vraća -1 i kvar zbog kojeg ga nema; letva bez očitanja i bez
// kvara daje -1 i prazan slučaj.
func zadanoOcitanje(izbor []OcitanjeZaAkt, ispodOznake bool, trenutak StanjeOcitanja, sada time.Time) (int, StanjeOcitanja) {
	kvar := kvarZadanog(izbor, ispodOznake || trenutak.Slucaj == KvarOznacen, trenutak, sada)
	if len(izbor) == 0 || kvar.Slucaj != BezKvara {
		return -1, kvar
	}
	return 0, StanjeOcitanja{}
}

// kvarZadanog je kvar zbog kojeg akt zadnje očitanje izbora ne uzima sam
// (zadanoOcitanje); prazan kad ga smije uzeti ili kad očitanja uopće nema.
func kvarZadanog(izbor []OcitanjeZaAkt, ispodOznake bool, trenutak StanjeOcitanja, sada time.Time) StanjeOcitanja {
	switch {
	case len(izbor) > 0 && izbor[0].Stanje.Slucaj == KvarNepotvrden:
		return izbor[0].Stanje
	case trenutak.Slucaj == KvarNepotvrden && !zadnjeRucno(izbor):
		return trenutak
	case ispodOznake && !zadnjeDanas(izbor, sada):
		return StanjeOcitanja{Slucaj: KvarOznacen, Razlog: RazlogKvaraOperatera}
	}
	return StanjeOcitanja{}
}

// zadnjeDanas kaže je li zadnje očitanje izbora od istog dana kao sada.
func zadnjeDanas(izbor []OcitanjeZaAkt, sada time.Time) bool {
	return len(izbor) > 0 && istiDan(izbor[0].MeasuredAt, sada)
}

// zadnjeRucno kaže je li zadnje očitanje izbora ručni upis operatera.
func zadnjeRucno(izbor []OcitanjeZaAkt) bool {
	return len(izbor) > 0 && izbor[0].Source == models.ReadingSourceManual
}

// samaOcitanja su očitanja izbora bez stanja, za tendenciju: bez
// vrijednosti uređaja u kvaru koji nije potvrđen (B), pa broj iz kvara ne
// određuje tendenciju.
func samaOcitanja(izbor []OcitanjeZaAkt) []models.Reading {
	out := make([]models.Reading, 0, len(izbor))
	for _, o := range izbor {
		if o.Stanje.Slucaj != KvarNepotvrden {
			out = append(out, o.Reading)
		}
	}
	return out
}

// napomenaVodostajaAkta je napomena nacrta uz vodostaj iz očitanja: u B da
// vodostaj nije potvrđen, u C da kvar nije provjeren; prazno inače.
func napomenaVodostajaAkta(s StanjeOcitanja) string {
	switch s.Slucaj {
	case KvarNepotvrden:
		return "Vodostaj u aktu nije potvrđen: " + s.Razlog + "."
	case KvarNeprovjeren:
		return "Kvar mjernog uređaja nije provjeren."
	}
	return ""
}

// rucniVodostaj upisuje u akt vodostaj i vrijeme upisane rukom (Odluke
// (24. 11. 2026.)): dojavljen vodostaj, uvijek, i kad mjerni uređaj u to
// vrijeme ne pokazuje dobro. Vrijeme je obavezno i ne smije biti u
// budućnosti; tendencija je prema zadnjem očitanju letve prije tog vremena.
func rucniVodostaj(a *models.Akt, st *models.Station, cm int, kad time.Time, izbor []models.Reading, sad time.Time) error {
	switch {
	case kad.IsZero():
		return fmt.Errorf("uz rukom upisan vodostaj upiši i vrijeme očitanja")
	case kad.After(sad.Add(5 * time.Minute)):
		return fmt.Errorf("vrijeme rukom upisanog očitanja je u budućnosti; upiši kad je vodostaj izmjeren")
	case st.UpisujeKotu() && models.JeKota(cm): // kota vode
	case cm < -1000 || cm > 3000:
		return fmt.Errorf("vodostaj %d cm nije moguć; upiši ga u centimetrima", cm)
	}
	a.VodostajCm, a.VodostajKad = &cm, kad
	prije := slices.DeleteFunc(slices.Clone(izbor), func(o models.Reading) bool { return !o.MeasuredAt.Before(kad) })
	a.Tendencija = tendencijaPrema(cm, prije)
	return nil
}

// tendencijaPrema je porast, opadanje ili stagnacija prema prvom (najnovijem)
// očitanju iz prije, a kota se uspoređuje samo s kotom; bez njega prazno, pa tendenciju bira onaj tko piše akt
// (stagnacija se ne upisuje sama samo zato što podataka nema)
func tendencijaPrema(cm int, prije []models.Reading) string {
	i := slices.IndexFunc(prije, func(o models.Reading) bool { return models.JeKota(*o.LevelCm) == models.JeKota(cm) })
	if i < 0 {
		return ""
	}
	switch d := cm - *prije[i].LevelCm; {
	case d > 0:
		return models.TendencijaPorast
	case d < 0:
		return models.TendencijaOpadanje
	}
	return models.TendencijaStagnacija
}

// dosegAkta upisuje u akt njegove dionice (dioniceAkta) s opisom po
// označenim dijelovima (opisDionice), sektor i područje.
// Sve dionice akta su iz jednog branjenog područja (jednoPodrucje).
func (s *AktService) dosegAkta(ctx context.Context, a *models.Akt, st *models.Station, z ZahtjevAkta) error {
	dionice, err := s.dioniceAkta(ctx, st, z.Dionice)
	if err != nil {
		return err
	}
	if dionice, err = jednoPodrucje(dionice, z.Podrucje, len(z.Dionice) > 0, st.Name); err != nil {
		return err
	}
	for _, sec := range dionice {
		opis, err := s.opisDionice(ctx, st, sec, z.Dijelovi[sec.Code], z.Dijelovi != nil)
		if err != nil {
			return err
		}
		a.Dionice = append(a.Dionice, models.AktDionica{Code: sec.Code, Opis: opis})
	}
	a.Sektor, a.AreaID = dionice[0].SectorID, dionice[0].AreaID
	return nil
}

// jednoPodrucje drži akt u jednom branjenom području: ni obavijest ni
// rješenje nikad se ne izdaju za dionice različitih područja (Odluke
// (9. 11. 2026.)). Bez zadanih dionica uzimaju se dionice letve u izabranom
// području; zadane moraju sve biti u njemu. Kad područje nije izabrano, a
// dionice su iz više područja, akt se ne sastavlja dok se ono ne izabere.
func jednoPodrucje(dionice []models.Section, podrucje int, zadane bool, letva string) ([]models.Section, error) {
	if podrucje > 0 {
		return dioniceUPodrucju(dionice, podrucje, zadane, letva)
	}
	if p := podrucjaDionica(dionice); len(p) > 1 {
		return nil, fmt.Errorf("letva %s mjerodavna je za dionice u %s; akt se izdaje za jedno branjeno područje, pa ga odaberi",
			letva, strings.Join(p, " i "))
	}
	return dionice, nil
}

// dioniceUPodrucju su dionice izabranog područja; zadana dionica drugog
// područja je greška unosa
func dioniceUPodrucju(dionice []models.Section, podrucje int, zadane bool, letva string) ([]models.Section, error) {
	bp := models.Terms().Get("bp")
	var u []models.Section
	for _, sec := range dionice {
		switch {
		case sec.AreaID == podrucje:
			u = append(u, sec)
		case zadane:
			return nil, fmt.Errorf("dionica %s nije u %s %d; akt se izdaje za jedno branjeno područje", sec.Code, bp, podrucje)
		}
	}
	if len(u) == 0 {
		return nil, fmt.Errorf("letva %s nije mjerodavna ni za jednu dionicu u %s %d", letva, bp, podrucje)
	}
	return u, nil
}

// podrucjaDionica su područja dionica, svako jednom, redom kojim dolaze,
// kao „BP 16”
func podrucjaDionica(dionice []models.Section) []string {
	var out []string
	for _, sec := range dionice {
		if p := fmt.Sprintf("%s %d", models.Terms().Get("bp"), sec.AreaID); !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// smijeSastaviti javlja smije li osoba sastaviti nacrt akta (SmijeSastaviti)
func (s *AktService) smijeSastaviti(perms *models.UserPermissions, a *models.Akt) bool {
	return SmijeSastaviti(perms, a)
}

// SmijeSastaviti javlja smije li osoba sastaviti nacrt akta o stadiju
// obrane. Nacrt svakog akta sektora sastavljaju voditelj Centra obrane od
// poplava, njegov zamjenik i dežurni operater u COP-u tog sektora (Odluke
// (8. 10. 2026.), pitanje 18). Akt branjenog područja, svakog stadija,
// sastavljaju i rukovoditelj tog područja i njegov zamjenik (Odluke
// (11. 12. 2026.) s dopunom 2). Izvanrednu obranu i dalje ovjerava i
// potpisuje rukovoditelj sektora (SmijeOvjeriti, potpisnik), pa
// rukovoditelj područja njezin nacrt sastavi, ali ne ovjeri. Svi s
// valjanom dužnošću. Nitko
// drugi: ni vodočuvar, rukovoditelj dionice ili sektora, ni uprava
// organizacije ili globalni administrator bez takve dužnosti.
func SmijeSastaviti(perms *models.UserPermissions, a *models.Akt) bool {
	if perms == nil || a == nil {
		return false
	}
	return sektoriCOPa(perms)[a.Sektor] || SastavljaZaPodrucje(perms, a.AreaID)
}

// SastavljaZaPodrucje javlja sastavlja li osoba kao rukovoditelj ili
// zamjenik rukovoditelja branjenog područja akt tog područja
// (SmijeSastaviti), bilo kojeg stadija
func SastavljaZaPodrucje(perms *models.UserPermissions, podrucje int) bool {
	if perms == nil || podrucje <= 0 {
		return false
	}
	return podrucjaSastavljanja(perms)[podrucje]
}

// SastavljaNacrte javlja smije li osoba sastavljati ijedan nacrt akta
// (SmijeSastaviti): u Centru obrane od poplava nekog sektora ili kao
// rukovoditelj ili zamjenik branjenog područja. Samo njoj se nudi „Novi akt”.
func SastavljaNacrte(perms *models.UserPermissions) bool {
	return len(sektoriCOPa(perms)) > 0 || len(podrucjaSastavljanja(perms)) > 0
}

// sektoriCOPa su sektori u čijem Centru obrane od poplava osoba ima valjanu
// (aktivnu, neisteklu) dužnost
func sektoriCOPa(perms *models.UserPermissions) map[string]bool {
	out := map[string]bool{}
	if perms == nil {
		return out
	}
	for _, d := range aktivnaZaduzenja(perms) {
		if ulogaCOPa(d.Role) && d.SectorID != nil && *d.SectorID != "" {
			out[*d.SectorID] = true
		}
	}
	return out
}

// podrucjaSastavljanja su branjena područja u kojima je osoba s valjanom
// dužnošću rukovoditelj ili zamjenik rukovoditelja (uloge kao u
// razinaPodrucja)
func podrucjaSastavljanja(perms *models.UserPermissions) map[int]bool {
	out := map[int]bool{}
	if perms == nil {
		return out
	}
	for _, d := range aktivnaZaduzenja(perms) {
		if (d.Role == models.RoleAreaLeader || d.Role == models.RoleAreaDeputy) && d.AreaID != nil && *d.AreaID > 0 {
			out[*d.AreaID] = true
		}
	}
	return out
}

// ulogaCOPa javlja je li uloga u Centru obrane od poplava: voditelj centra,
// njegov zamjenik (i uloga „Voditelj / Zamjenik COP-a” iz ranijih izdanja) i
// Dežurni operater u COP-u
func ulogaCOPa(r models.Role) bool {
	switch r {
	case models.RoleCopLeader, models.RoleCopDeputy, models.RoleAreaAdmin, models.RoleOperator:
		return true
	}
	return false
}

// tkoSastavlja je poruka osobi koja nacrt akta ne smije sastaviti
func tkoSastavlja(sektor string) string {
	return "nacrt akta o stadiju obrane sastavlja Centar obrane od poplava sektora " + sektor +
		" (voditelj centra, njegov zamjenik ili dežurni operater), a akt branjenog područja i rukovoditelj tog područja ili njegov zamjenik"
}

// SmijeUreditiNacrt javlja smije li osoba mijenjati postojeći nacrt (tekst,
// popis primatelja): samo onaj tko ga je sastavio, i to dok smije
// sastavljati nacrte u sektoru akta. Inače se nacrt samo ovjerava (Odluke
// (8. 10. 2026.), pitanje 18): i nacrt koji je sastavio netko izvan centra
// prije nadogradnje ne ispravlja nitko, nego se ovjerava ili briše. Pravilo
// provjerava čvor na kojemu se nacrt mijenja; izmjena s čvora 0.0.34 stiže
// razmjenom kao i dosad.
func SmijeUreditiNacrt(perms *models.UserPermissions, u *models.User, a *models.Akt) bool {
	return u != nil && a != nil && a.IzradioID == u.ID.String() && SmijeSastaviti(perms, a)
}

// SmijeAktZaLetvu javlja bi li Pripremi osobi prihvatio akt stupnja po
// letvi (bez užeg izbora dionica): dionice letve su u registru, a osoba
// smije sastaviti nacrt akta za bar jedno njezino branjeno područje.
// Obrazac akta nudi samo takve letve, a stranica očitanja letve samo
// takvima gumb „Proglasi / prekini”. Letva mjerodavna za više branjenih
// područja nudi se, a područje se bira u obrascu (jednoPodrucje).
func (s *AktService) SmijeAktZaLetvu(ctx context.Context, perms *models.UserPermissions, st *models.Station, stupanj models.DefensePhase) bool {
	if perms == nil || st == nil {
		return false
	}
	dionice, err := s.dioniceAkta(ctx, st, nil)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(dionice, func(sec models.Section) bool {
		return s.smijeSastaviti(perms, &models.Akt{Stupanj: stupanj, Sektor: sec.SectorID, AreaID: sec.AreaID})
	})
}

// dioniceAkta su dionice akta iz registra, po šifri: one za koje je
// vodomjer mjerodavan, ili zadani uži izbor među njima. Zadana dionica koja
// nije dionica letve ili je nema u registru greška je unosa; dionica letve
// koje nema u registru, a nije zadana, izostaje. Akt bez ijedne dionice iz
// registra ne priprema se.
func (s *AktService) dioniceAkta(ctx context.Context, st *models.Station, zadane []string) ([]models.Section, error) {
	sifre := st.SectionCodes
	if len(sifre) == 0 {
		sifre, _ = s.stations.GetSectionCodesForStation(ctx, st.ID)
	}
	if len(sifre) == 0 {
		return nil, fmt.Errorf("vodomjer %s nije mjerodavan ni za jednu dionicu; poveži ga s dionicama u registru", st.Name)
	}
	izbor, err := uziIzborDionica(sifre, zadane, st.Name)
	if err != nil {
		return nil, err
	}
	out, err := s.dioniceIzRegistra(izbor, len(zadane) > 0)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("nijedne dionice vodomjera %s nema u registru dionica; akt bez dionica se ne priprema", st.Name)
	}
	return out, nil
}

// uziIzborDionica su zadane dionice kad su sve među dionicama letve, a bez
// zadanih sve dionice letve
func uziIzborDionica(sifre, zadane []string, letva string) ([]string, error) {
	if len(zadane) == 0 {
		return sifre, nil
	}
	for _, c := range zadane {
		if !sadrzi(sifre, c) {
			return nil, fmt.Errorf("dionica %s nije među dionicama za koje je vodomjer %s mjerodavan", c, letva)
		}
	}
	return zadane, nil
}

// dioniceIzRegistra čita dionice iz registra, poredane po šifri. Dionica
// koje nema u registru izostaje, a kad je zadana, greška je unosa.
func (s *AktService) dioniceIzRegistra(sifre []string, zadane bool) ([]models.Section, error) {
	sifre = append([]string(nil), sifre...)
	sort.Strings(sifre)
	var out []models.Section
	for _, c := range sifre {
		sec, err := s.sections.GetSectionByCode(c)
		switch {
		case err != nil:
			return nil, err
		case sec != nil:
			out = append(out, *sec)
		case zadane:
			return nil, fmt.Errorf("dionice %s nema u registru dionica", c)
		}
	}
	return out, nil
}

// Spranca vraća šprancu sektora
func (s *AktService) Spranca(ctx context.Context, sektor string) (models.Spranca, error) {
	return s.repo.GetSpranca(ctx, sektor)
}

// SpremiSprancu upisuje šprancu; smije uprava sektora. Vrijedi za nove
// nacrte; već sastavljeni i ovjereni akti zadržavaju svoj tekst.
func (s *AktService) SpremiSprancu(ctx context.Context, perms *models.UserPermissions, u *models.User, sp *models.Spranca) error {
	if perms == nil || !perms.CanAdminister(sp.Sektor, 0) {
		return fmt.Errorf("%w: šprancu uređuje uprava sektora", ErrUnauthorized)
	}
	sp.Osnova = strings.TrimSpace(sp.Osnova)
	sp.Zavrsno = strings.TrimSpace(sp.Zavrsno)
	sp.ZavrsnoLed = strings.TrimSpace(sp.ZavrsnoLed)
	if sp.Osnova == "" || sp.Zavrsno == "" {
		return fmt.Errorf("pravna osnova i završna rečenica ne smiju biti prazne")
	}
	if u != nil {
		sp.Uredio = u.FullName
	}
	return s.repo.SaveSpranca(ctx, sp)
}

// UrediTekst mijenja tekst nacrta: uvod, završnu rečenicu i napomenu. Smije
// samo tko je nacrt sastavio, dok smije sastavljati nacrte
// (SmijeUreditiNacrt); ovjeren akt se ne mijenja.
func (s *AktService) UrediTekst(ctx context.Context, perms *models.UserPermissions, u *models.User, id, uvod, izvanSnage, zavrsno, napomena string) (*models.Akt, error) {
	a, err := s.repo.GetAkt(ctx, id)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, fmt.Errorf("akt ne postoji")
	}
	if a.Ovjeren() {
		return nil, fmt.Errorf("akt %s je ovjeren i ne mijenja se; ispravak je novi akt", a.Oznaka())
	}
	if !SmijeUreditiNacrt(perms, u, a) {
		return nil, ErrUnauthorized
	}
	uvod, zavrsno = strings.TrimSpace(uvod), strings.TrimSpace(zavrsno)
	if uvod == "" || zavrsno == "" {
		return nil, fmt.Errorf("uvod i završna rečenica ne smiju biti prazni")
	}
	a.Uvod, a.Zavrsno, a.Napomena = uvod, zavrsno, strings.TrimSpace(napomena)
	// tekst se promijenio: PDF-ovi preuzeti za potpis više ne vrijede
	if a.Radnja == models.AktPrekid {
		a.IzvanSnage = strings.TrimSpace(izvanSnage)
	}
	// nacrt ovjeren u međuvremenu ostaje ovjeren (Odluke (8. 10. 2026.), pitanje 4)
	if err := s.repo.SaveNacrt(ctx, a); err != nil {
		return nil, err
	}
	return a, nil
}

// vodaAkta je voda letve kako stoji u rečenici akta: iz registra voda kad
// je letva vezana na vodu („p. Karašica”), inače kako je upisana uz letvu
func (s *AktService) vodaAkta(ctx context.Context, st *models.Station) string {
	if s.vode != nil && st.WatercourseCode != "" {
		if w, err := s.vode.GetWatercourse(ctx, st.WatercourseCode); err == nil && w != nil {
			if n := w.KratkiNaziv(); n != "" {
				return n
			}
		}
	}
	return nazivVode(st.Watercourse)
}

// nazivVode je voda upisana uz letvu kako stoji u rečenici akta: "r. Dunav"
func nazivVode(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	l := strings.ToLower(v)
	if strings.HasPrefix(l, "r. ") || strings.HasPrefix(l, "p. ") || strings.HasPrefix(l, "k. ") || strings.HasPrefix(l, "rijeka ") || strings.HasPrefix(l, "potok ") || strings.HasPrefix(l, "kanal ") {
		return v
	}
	return "r. " + v
}

// potpisnik je funkcija koja akt donosi: pripremno i redovnu rukovoditelj
// branjenog područja, izvanrednu i izvanredno stanje rukovoditelj sektora
func (s *AktService) potpisnik(a *models.Akt) string {
	if a.Stupanj == models.PhaseEmergency || a.Stupanj == models.PhaseState {
		return "Rukovoditelj obrane od poplava Sektora " + a.Sektor
	}
	return models.PotpisnikPodrucja(a.AreaID)
}

// TkoOvjerava je rečenica za obrazac novog akta: tko ovjerava akt zadanog
// stupnja u sektoru. Pravilo je ono iz SmijeOvjeriti i potpisnik. Broja
// branjenog područja nema, jer se područje akta zna tek u Pripremi.
func TkoOvjerava(stupanj models.DefensePhase, sektor string) string {
	sektora := "sektora"
	if sektor != "" {
		sektora = "Sektora " + sektor
	}
	switch stupanj {
	case models.PhaseEmergency:
		return "Rukovoditelj obrane od poplava " + sektora + " ili viši. Rukovoditelj branjenog područja izvanrednu obranu ne ovjerava."
	case models.PhaseState:
		return "Rukovoditelj obrane od poplava " + sektora + " ili viši. U hitnom slučaju i rukovoditelj obrane od poplava za branjeno područje akta."
	}
	return "Rukovoditelj obrane od poplava za branjeno područje akta ili viši."
}

// SmijeOvjeriti javlja smije li osoba ovjeriti akt. Ovjeravaju samo
// rukovoditelji obrane i njihovi zamjenici, po Državnom planu:
//   - pripremno stanje i redovitu obranu rukovoditelj branjenog područja
//     (XXII, XXIII), ili razina sektora;
//   - izvanrednu obranu rukovoditelj sektora (XXIV);
//   - izvanredno stanje rukovoditelj sektora, a u hitnim slučajevima i
//     rukovoditelj branjenog područja (XXV).
//
// Uprava organizacije (glavni rukovoditelj, Glavni centar) smije uvijek.
// Upravljanje područjem samo po sebi ne daje ovjeru: voditelj usluga
// izvođača upravlja svojim područjem, a nije rukovoditelj obrane.
func (s *AktService) SmijeOvjeriti(perms *models.UserPermissions, a *models.Akt) bool {
	if perms == nil || a == nil {
		return false
	}
	if perms.IsGlobalAdmin {
		return true
	}
	if razinaSektora(perms, a) {
		return true
	}
	if a.Stupanj == models.PhaseEmergency {
		return false
	}
	return razinaPodrucja(perms, a)
}

// aktivnaZaduzenja su zaduženja osobe koja vrijede sada
func aktivnaZaduzenja(perms *models.UserPermissions) []models.Duty {
	var out []models.Duty
	for _, d := range perms.User.Duties {
		if d.IsActive && (d.ExpiresAt == nil || d.ExpiresAt.After(time.Now())) {
			out = append(out, d)
		}
	}
	return out
}

// razinaSektora javlja je li osoba rukovoditelj obrane sektora akta ili
// njegov zamjenik; zamjenik rukovoditelja sektora za branjeno područje to
// je samo za svoje područje
func razinaSektora(perms *models.UserPermissions, a *models.Akt) bool {
	for _, d := range aktivnaZaduzenja(perms) {
		sektor := d.SectorID != nil && *d.SectorID == a.Sektor
		switch d.Role {
		case models.RoleSectorLeader, models.RoleSectorDeputy, models.RoleSectorMainDeputy:
			if sektor {
				return true
			}
		case models.RoleSectorAreaDeputy:
			if d.AreaID != nil && *d.AreaID == a.AreaID {
				return true
			}
		}
	}
	return false
}

// razinaPodrucja javlja je li osoba rukovoditelj obrane branjenog područja
// akta ili njegov zamjenik
func razinaPodrucja(perms *models.UserPermissions, a *models.Akt) bool {
	for _, d := range aktivnaZaduzenja(perms) {
		if (d.Role == models.RoleAreaLeader || d.Role == models.RoleAreaDeputy) && d.AreaID != nil && *d.AreaID == a.AreaID {
			return true
		}
	}
	return false
}

// Ovjeritelj je osoba koja smije ovjeriti akte sektora, po istim
// pravilima kao SmijeOvjeriti (kartica u Administraciji › Potpisi)
type Ovjeritelj struct {
	Ime, Uloga string
	UserID     string
	AreaID     int  // 0: cijeli sektor
	SveFaze    bool // i izvanrednu obranu; rukovoditelj područja nju ne ovjerava
}

// OvjeriteljiSektora su aktivni računi s aktivnom dužnošću koja daje ovjeru
// akata sektora: razina sektora za cijeli sektor, zamjenik za područje i
// rukovoditelji područja za svoje područje. Globalni administrator smije
// uvijek, pa se ovdje ne nabraja. Redom: cijeli sektor, pa po području i
// imenu.
func OvjeriteljiSektora(users []models.User, sektor string, podrucja map[int]bool) []Ovjeritelj {
	var out []Ovjeritelj
	for _, u := range users {
		if !u.IsActive {
			continue
		}
		for _, d := range aktivnaZaduzenja(&models.UserPermissions{User: u}) {
			podrucje, sveFaze, ovjerava := dosegOvjere(d, sektor, podrucja)
			if !ovjerava {
				continue
			}
			uloga := d.Title
			if uloga == "" {
				uloga = d.Role.Label()
			}
			out = append(out, Ovjeritelj{Ime: u.FullName, Uloga: uloga, UserID: u.ID.String(), AreaID: podrucje, SveFaze: sveFaze})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return manjiOvjeritelj(out[i], out[j]) })
	return out
}

// Razine ovjere po ulozi, kao razinaSektora i razinaPodrucja: razina
// sektora za cijeli sektor, zamjenik za područje sve za svoje područje,
// rukovoditelj područja bez izvanredne obrane
const (
	ovjeraSektor = iota + 1
	ovjeraZamjenikPodrucja
	ovjeraPodrucje
)

var razinaOvjere = map[models.Role]int{
	models.RoleSectorLeader: ovjeraSektor, models.RoleSectorDeputy: ovjeraSektor, models.RoleSectorMainDeputy: ovjeraSektor,
	models.RoleSectorAreaDeputy: ovjeraZamjenikPodrucja,
	models.RoleAreaLeader:       ovjeraPodrucje, models.RoleAreaDeputy: ovjeraPodrucje,
}

// dosegOvjere kaže daje li dužnost ovjeru akata sektora, za koje područje
// (0: cijeli sektor) i uz izvanrednu obranu
func dosegOvjere(d models.Duty, sektor string, podrucja map[int]bool) (podrucje int, sveFaze, ovjerava bool) {
	switch razinaOvjere[d.Role] {
	case 0:
		return 0, false, false
	case ovjeraSektor:
		return 0, true, d.SectorID != nil && *d.SectorID == sektor
	}
	if d.AreaID == nil || !podrucja[*d.AreaID] {
		return 0, false, false
	}
	return *d.AreaID, razinaOvjere[d.Role] == ovjeraZamjenikPodrucja, true
}

// manjiOvjeritelj: cijeli sektor prvi, pa po području i imenu
func manjiOvjeritelj(a, b Ovjeritelj) bool {
	if a.AreaID != b.AreaID {
		return a.AreaID < b.AreaID
	}
	return a.Ime < b.Ime
}

// osnovaEpizode je po čemu je obrana proglašena, za epizodu na dionici:
// ledene pojave kad je akt o obrani od leda, inače prognoza ili prag
func osnovaEpizode(a *models.Akt) string {
	if a.Led {
		return models.BasisIce
	}
	if a.Prognoza != "" {
		return models.BasisForecast
	}
	return models.BasisThreshold
}

func sadrzi(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func redSkupine(s string) int {
	for i, x := range models.SkupinePrimatelja {
		if x == s {
			return i
		}
	}
	return len(models.SkupinePrimatelja)
}

// Spremi sprema nacrt; ovjeren akt se ne mijenja. Novi nacrt sprema tko ga
// smije sastaviti, a postojeći samo njegov autor dok smije sastavljati
// (smijeSpremiti).
func (s *AktService) Spremi(ctx context.Context, perms *models.UserPermissions, a *models.Akt) error {
	if perms == nil {
		return ErrUnauthorized
	}
	var postojeci *models.Akt
	if a.ID != "" {
		var err error
		if postojeci, err = s.repo.GetAkt(ctx, a.ID); err != nil {
			return err
		}
		if postojeci != nil && postojeci.Ovjeren() {
			return fmt.Errorf("akt %s je ovjeren i ne mijenja se; ispravak je novi akt", postojeci.Oznaka())
		}
	}
	if !smijeSpremiti(perms, a, postojeci) {
		return ErrUnauthorized
	}
	if a.ID == "" {
		// novi nacrt nastaje samo u aktivnoj obrani i s „Vrijedi od” u
		// granicama (Odluke (8. 10. 2026.), pitanje 17); postojeći se smije
		// doraditi, a njegov „Vrijedi od” se ne mijenja
		if err := s.provjeriNoviNacrt(ctx, a, time.Now()); err != nil {
			return err
		}
	}
	if len(a.Dionice) == 0 {
		return fmt.Errorf("akt bez dionica")
	}
	if a.Vrijedi.IsZero() {
		return fmt.Errorf("upiši dan i sat od kojeg vrijedi")
	}
	a.Status = models.AktNacrt
	a.Godina = a.Vrijedi.In(models.Zagreb).Year()
	// nacrt ovjeren u međuvremenu ostaje ovjeren (Odluke (8. 10. 2026.), pitanje 4)
	return s.repo.SaveNacrt(ctx, a)
}

// smijeSpremiti javlja smije li osoba spremiti nacrt a: smije ga sastaviti u
// njegovu sektoru, a postojeći nacrt (postojeci, nil za novi) i mijenjati
// (SmijeUreditiNacrt; Odluke (8. 10. 2026.), pitanje 18)
func smijeSpremiti(perms *models.UserPermissions, a, postojeci *models.Akt) bool {
	return SmijeSastaviti(perms, a) && (postojeci == nil || SmijeUreditiNacrt(perms, &perms.User, postojeci))
}

// Ovjeri ovjerava nacrt: dodijeli broj, upiše tko i kad, izračuna kod i
// proglasi ili prekine obranu na dionicama. Vraća upozorenja s dionica na
// kojima se stanje obrane nije dalo uskladiti; akt je svejedno ovjeren, jer
// je odluka donesena, a stanje se može ispraviti na dionici. Popis
// primatelja slaže se pri ovjeri ponovno; dok stoji upozorenje o popisu,
// ovjera traži potvrdu (Odluke (8. 10. 2026.), pitanje 19), kao i „Vrijedi
// od” izvan uobičajenog raspona koji nacrt nije potvrdio (pitanje 17) i
// vodostaj uređaja koji je označen kao pokvaren (PitanjeKvaraZaOvjeru).
// Tuđim očima se akt ne ovjerava (ErrTudjimOcima): izvornik bi nosio pravi
// sken potpisa osobe koja ga nije ovjerila.
func (s *AktService) Ovjeri(ctx context.Context, perms *models.UserPermissions, u *models.User, id string, p PotvrdaOvjere) (*models.Akt, []string, error) {
	if err := ovjeraSvojimOcima(ctx, perms, u); err != nil {
		return nil, nil, err
	}
	a, err := s.repo.GetAkt(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if a == nil {
		return nil, nil, fmt.Errorf("akt ne postoji")
	}
	if a.Ovjeren() {
		return a, nil, fmt.Errorf("akt %s je već ovjeren", a.Oznaka())
	}
	if !s.SmijeOvjeriti(perms, a) {
		return nil, nil, fmt.Errorf("%w: %s ovjerava %s", ErrUnauthorized, a.Naslov(), a.PotpisnikURecenici())
	}
	if err := s.provjeriPrijeOvjere(ctx, a); err != nil {
		return nil, nil, err
	}
	if err := potvrdeOvjere(u, a, p, s.PitanjeKvaraZaOvjeru(ctx, a), s.PregledPrimatelja(ctx, a), time.Now()); err != nil {
		return nil, nil, err
	}
	return s.dovrsiOvjeru(ctx, perms, u, a, p)
}

// dovrsiOvjeru provjerava da se žig sektora i sken potpisa ovjeritelja
// daju pročitati prije upisa ovjere, da izvornik ne ostane bez otisaka
func (s *AktService) dovrsiOvjeru(ctx context.Context, perms *models.UserPermissions, u *models.User, a *models.Akt, p PotvrdaOvjere) (*models.Akt, []string, error) {
	if _, err := s.Zig(ctx, a.Sektor); err != nil {
		return nil, nil, err
	}
	if _, err := s.PotpisSlika(ctx, u.ID.String()); err != nil {
		return nil, nil, err
	}
	return s.zakljuciOvjeruSaSkenom(ctx, perms, u, a, time.Now(), nil, ocekivaniOtisakNacrta(a, p))
}

// ocekivaniOtisakNacrta je otisak koji nacrt mora imati u trenutku upisa
// ovjere: onaj sa stranice, a bez njega onaj koji je ovjera upravo pročitala.
func ocekivaniOtisakNacrta(a *models.Akt, p PotvrdaOvjere) string {
	if p.OtisakNacrta != "" {
		return p.OtisakNacrta
	}
	return a.OtisakNacrta()
}

// ovjeraSvojimOcima: akt ovjerava prijavljena osoba svojim očima
func ovjeraSvojimOcima(ctx context.Context, perms *models.UserPermissions, u *models.User) error {
	if perms == nil || u == nil {
		return ErrUnauthorized
	}
	if gledaTudjimOcima(ctx) {
		return ErrTudjimOcima
	}
	return nil
}

// letvaAkta vraća letvu akta iz registra. Akt bez letve, ili s letvom
// koja nije UUID (npr. pristigao razmjenom), dobiva letvu samo s nazivom iz
// akta: ovjera ne smije pasti, jer je akt već spremljen kao ovjeren.
func (s *AktService) letvaAkta(ctx context.Context, a *models.Akt) *models.Station {
	if id, err := uuid.Parse(a.StationID); err == nil && s.stations != nil {
		if st, _ := s.stations.GetStationByID(ctx, id); st != nil {
			return st
		}
	}
	return &models.Station{Name: a.StationName}
}

// StanjeObrane je stanje obrane dionice u trenutku t iz ovjerenih akata
// sektora (docs/stadiji-obrane.md) i ovjereni akti dionice koji tada još
// nisu stupili na snagu
func (s *AktService) StanjeObrane(ctx context.Context, sektor, dionica string, t time.Time) (models.StanjeObrane, []models.Akt, error) {
	akti, err := s.repo.ListAkti(ctx, repository.FiltarAkata{Sektor: sektor, Status: models.AktOvjeren})
	if err != nil {
		return models.StanjeObrane{}, nil, err
	}
	stanje, greske := models.StanjeDionice(akti, dionica, t)
	stanje.Neuzeti = models.NeuzetiAkti(akti, greske)
	return stanje, models.NajavljeniAkti(akti, dionica, t), nil
}

// ZastoNijeUzet su razlozi, po dionici, zbog kojih ovjeren akt nije uzet u
// obzir u stanju obrane (npr. niži stadij ovjeren dok je viši već trajao,
// stigao razmjenom); prazno za nacrt, poništen akt i akt koji je uzet
func (s *AktService) ZastoNijeUzet(ctx context.Context, a *models.Akt) ([]models.GreskaSlijeda, error) {
	if a == nil || !a.Ovjeren() || a.Storniran() {
		return nil, nil
	}
	akti, err := s.repo.ListAkti(ctx, repository.FiltarAkata{Sektor: a.Sektor, Status: models.AktOvjeren})
	if err != nil {
		return nil, err
	}
	return models.ZastoNijeUzet(akti, *a), nil
}

// StanjaSektora su stanja obrane u trenutku t svih dionica sektora koje
// imaju ovjerenih akata
func (s *AktService) StanjaSektora(ctx context.Context, sektor string, t time.Time) (map[string]models.StanjeObrane, error) {
	akti, err := s.repo.ListAkti(ctx, repository.FiltarAkata{Sektor: sektor, Status: models.AktOvjeren})
	if err != nil {
		return nil, err
	}
	return models.StanjaDionica(akti, t), nil
}

// provjeriPrijeOvjere: isti preduvjeti na oba puta ovjere (izravno i skenom
// potpisanog akta): aktivna obrana u sektoru, „Vrijedi od” u tvrdim
// granicama (Odluke (8. 10. 2026.), pitanje 17), prekid koji navodi iste akte
// koje bi naveo sada i slijed stadija na dionicama akta uz već
// ovjerene (docs/stadiji-obrane.md)
func (s *AktService) provjeriPrijeOvjere(ctx context.Context, a *models.Akt) error {
	dnevnik, err := s.trebaAktivnu(ctx, a)
	if err != nil {
		return err
	}
	if err := vrijediZaOvjeru(a, s.dnevnikGranice(ctx, a, dnevnik), time.Now()); err != nil {
		return err
	}
	if err := s.prekidaIsteAkte(ctx, a); err != nil {
		return err
	}
	ovjereni, err := s.repo.ListAkti(ctx, repository.FiltarAkata{Sektor: a.Sektor, Status: models.AktOvjeren})
	if err != nil {
		return err
	}
	if err := models.ProvjeriSlijed(ovjereni, *a); err != nil {
		return fmt.Errorf("akt se ne može ovjeriti — %w", err)
	}
	return nil
}

// spremanZaOvjeruSkenom: akt još nije ovjeren i prolazi iste preduvjete kao
// izravna ovjera; provjerava se prije nego što se sken spremi
func (s *AktService) spremanZaOvjeruSkenom(ctx context.Context, a *models.Akt) error {
	if a.Ovjeren() {
		return fmt.Errorf("akt %s je već ovjeren", a.Oznaka())
	}
	return s.provjeriPrijeOvjere(ctx, a)
}

// uskladiEpizode izvodi povijest obrane (epizode) dionica akta iz ovjerenih,
// neponištenih akata sektora: razdoblje po razdoblje, sa stalnim
// identitetom, pa svaki čvor iz istih akata dobije iste zapise, a poništen
// akt nestane i iz povijesti. Akt koji stupa na snagu kasnije ulazi u
// povijest kad stupi na snagu (UskladiStupileNaSnagu, u krugu čvora); stanje
// ga pokazuje u svoje vrijeme i bez toga. Uz povijest se preračunava i istek
// privremenih imenovanja. Sektor je za to vrijeme zaključan
// (bravaPovijesti): krug ne smije upisati epizode iz popisa akata
// pročitanog prije storna koji je u međuvremenu povijest već uskladio.
func (s *AktService) uskladiEpizode(ctx context.Context, a *models.Akt) []string {
	if s.episodes == nil {
		return nil
	}
	// kraj obrane mijenja i istek privremenih imenovanja
	return append(s.uskladiPovijest(ctx, a), s.uskladiPrivremene()...)
}

// uskladiPovijest je povijest obrane dionica akta (uskladiEpizode) bez
// privremenih imenovanja: upozorenja su samo ona vezana uz akt
func (s *AktService) uskladiPovijest(ctx context.Context, a *models.Akt) []string {
	b := s.bravaPovijesti(a.Sektor)
	b.Lock()
	defer b.Unlock()
	ovjereni, err := s.repo.ListAkti(ctx, repository.FiltarAkata{Sektor: a.Sektor, Status: models.AktOvjeren})
	if err != nil {
		return []string{"povijest obrane nije usklađena: " + err.Error()}
	}
	var upozorenja []string
	for _, d := range a.Dionice {
		if err := s.episodes.UskladiIzAkata(ctx, d.Code, epizodeIzAkata(ovjereni, d.Code, time.Now()), moguceEpizode(ovjereni, d.Code)); err != nil {
			upozorenja = append(upozorenja, d.Code+": "+err.Error())
		}
	}
	return upozorenja
}

// epizodeIzAkata su razdoblja obrane dionice do trenutka t kao epizode: tko
// je proglasio i prekinuo, po čemu, i akti razdoblja u bilješci
func epizodeIzAkata(akti []models.Akt, dionica string, t time.Time) []models.DefenseEpisode {
	var out []models.DefenseEpisode
	for _, r := range models.RazdobljaObrane(akti, dionica, t) {
		prvi := r.Akti[0]
		e := models.DefenseEpisode{ID: models.IDEpizodeIzAkta(dionica, prvi.ID), SectionCode: dionica, StationID: prvi.StationID,
			StartedAt: r.Od, EndedAt: r.Do, Phase: r.Najvisi, DeclaredBy: prvi.OvjerioID, Basis: osnovaEpizode(&prvi), Origin: models.EpisodeFromOperator}
		var biljeske []string
		for _, x := range r.Akti {
			biljeske = append(biljeske, x.Naslov()+" "+x.Oznaka())
		}
		e.Note = strings.Join(biljeske, "\n")
		if r.Do != nil {
			e.EndedBy = r.Akti[len(r.Akti)-1].OvjerioID
		}
		out = append(out, e)
	}
	return out
}

// moguceEpizode su identiteti epizoda koje su akti dionice mogli otvoriti:
// svaka ovjerena uspostava, i poništena
func moguceEpizode(akti []models.Akt, dionica string) []uuid.UUID {
	var out []uuid.UUID
	for _, a := range akti {
		if a.Radnja != models.AktUspostava {
			continue
		}
		for _, d := range a.Dionice {
			if d.Code == dionica {
				out = append(out, models.IDEpizodeIzAkta(dionica, a.ID))
			}
		}
	}
	return out
}

// SmijePonistiti: ovjeren, neponišten akt poništava onaj tko ga je pripremio
// (bez obzira na potpisnika) i svatko tko ga smije ovjeriti
func (s *AktService) SmijePonistiti(perms *models.UserPermissions, u *models.User, a *models.Akt) bool {
	if a == nil || u == nil || !a.Ovjeren() || a.Storniran() {
		return false
	}
	return a.IzradioID == u.ID.String() || s.SmijeOvjeriti(perms, a)
}

// Storniraj poništava ovjeren akt kad je pogreška to što je uopće izdan
// (ispravak ide novim aktom). Akt ostaje u popisu, označen; ne ulazi u stanje
// obrane, a povijest obrane se iznova izvodi. Poništava se najkasniji akt
// dionice; poništenje se potpisuje ključem čvora i razmjenjuje s aktom.
func (s *AktService) Storniraj(ctx context.Context, perms *models.UserPermissions, u *models.User, id, razlog string) (*models.Akt, []string, error) {
	a, err := s.repo.GetAkt(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if err := s.provjeriStorno(ctx, perms, u, a, razlog); err != nil {
		return nil, nil, err
	}
	procitano := a.UpdatedAt
	a.Storno = &models.StornoAkta{PonistioID: u.ID.String(), Ponistio: u.FullName, PonistenoAt: time.Now().UTC().Truncate(time.Second),
		Razlog: strings.TrimSpace(razlog), Cvor: s.cvor}
	if len(s.kljuc) == ed25519.PrivateKeySize {
		a.Storno.KljucCvora = razmjena.PublicKeyString(s.kljuc.Public().(ed25519.PublicKey))
		a.Storno.Potpis = base64.StdEncoding.EncodeToString(ed25519.Sign(s.kljuc, a.PorukaStorna()))
	}
	// drugo poništenje ili zamjena skena upisani u međuvremenu se ne gaze
	if err := s.repo.SaveAktIstuVerziju(ctx, a, procitano); err != nil {
		return nil, nil, err
	}
	// akt je poništen: povijest obrane i dnevnici usklađuju se i kad veza
	// pukne; dnevnici inače i dalje pišu da je stupanj proglašen
	ctx, gotovo := NakonUpisa(ctx)
	defer gotovo()
	upozorenja := append(s.uskladiEpizode(ctx, a), s.objaviUDnevnike(ctx, u, a)...)
	s.ZapamtiNedovrseno(a.ID, "poništenja", upozorenja...)
	return a, upozorenja, nil
}

// provjeriStorno: akt postoji, ovjeren je i nije poništen, smije ga
// poništiti, razlog je upisan i nijedan kasniji akt na njegovim dionicama ne
// stoji na njemu
func (s *AktService) provjeriStorno(ctx context.Context, perms *models.UserPermissions, u *models.User, a *models.Akt, razlog string) error {
	if err := s.smijeStornirati(ctx, perms, u, a); err != nil {
		return err
	}
	if strings.TrimSpace(razlog) == "" {
		return fmt.Errorf("upiši zašto se akt poništava")
	}
	ovjereni, err := s.repo.ListAkti(ctx, repository.FiltarAkata{Sektor: a.Sektor, Status: models.AktOvjeren})
	if err != nil {
		return err
	}
	if k, d, ima := models.KasnijiAkt(ovjereni, *a); ima {
		return &KasnijiAktError{Kasniji: k, Dionica: d}
	}
	return nil
}

// KasnijiAktError: akt se ne poništava jer na njegovoj dionici poslije njega
// vrijedi kasniji akt; najprije se poništava taj (crtež 4h)
type KasnijiAktError struct {
	Kasniji models.Akt
	Dionica string
}

func (e *KasnijiAktError) Error() string {
	return fmt.Sprintf("na dionici %s poslije njega vrijedi %s %s. Najprije poništi kasniji akt.", e.Dionica, strings.ToLower(e.Kasniji.Naslov()), e.Kasniji.Oznaka())
}

// smijeStornirati provjerava akt i osobu za poništenje: akt je ovjeren i
// još nije poništen, a osoba ga smije poništiti (SmijePonistiti). Tuđim
// očima se akt ne poništava (ErrTudjimOcima): poništenje se potpisuje na ime
// osobe, kao i ovjera.
func (s *AktService) smijeStornirati(ctx context.Context, perms *models.UserPermissions, u *models.User, a *models.Akt) error {
	switch {
	case a == nil:
		return fmt.Errorf("akt ne postoji")
	case !a.Ovjeren():
		return fmt.Errorf("poništava se samo ovjeren akt; nacrt se briše")
	case a.Storniran():
		return fmt.Errorf("akt %s je već poništen", a.Oznaka())
	case gledaTudjimOcima(ctx):
		return ErrTudjimOcima
	case !s.SmijePonistiti(perms, u, a):
		return fmt.Errorf("%w: akt poništava onaj tko ga je pripremio ili tko ga smije ovjeriti", ErrUnauthorized)
	}
	return nil
}

// zakljuciOvjeru dovršava ovjeru: broj, tko i kad, kod, potpis ključem
// čvora, spremanje i usklađivanje obrane na dionicama. potpisnikPerms su
// ovlasti onoga tko akt ovjerava (za "u.z." i potpisnika). Stanje obrane na
// dionicama mijenja se ovlašću samog akta, ne ovlastima onoga tko radnju
// izvodi u programu.
func (s *AktService) zakljuciOvjeru(ctx context.Context, potpisnikPerms *models.UserPermissions, u *models.User, a *models.Akt, sad time.Time) (*models.Akt, []string, error) {
	return s.zakljuciOvjeruSaSkenom(ctx, potpisnikPerms, u, a, sad, nil, "")
}

// zakljuciOvjeruSaSkenom dovršava ovjeru kao zakljuciOvjeru; sken je sken
// potpisanog akta kad se akt ovjerava skenom: postaje izvornik u istom
// upisu, pa ostaje samo uz ovjeren akt.
func (s *AktService) zakljuciOvjeruSaSkenom(ctx context.Context, potpisnikPerms *models.UserPermissions, u *models.User, a *models.Akt, sad time.Time, sken *repository.Izvornik, otisakNacrta string) (*models.Akt, []string, error) {
	a.Godina = a.Vrijedi.In(models.Zagreb).Year()
	a.Status = models.AktOvjeren
	a.OvjerioID, a.Ovjerio, a.OvjerenoAt, a.Cvor = u.ID.String(), u.FullName, &sad, s.cvor
	odrediPotpisnika(potpisnikPerms, u, a)
	a.OvjeraKod = a.KodOvjere(a.OvjerioID, sad)
	// Broj se dodjeljuje u istom koraku u kojem se akt upisuje, pa ga ovaj
	// čvor ne može dati dvaput (Odluke (8. 10. 2026.), pitanje 4); potpis
	// ključem čvora pokriva i oznaku, pa nastaje tek kad je broj poznat.
	if err := s.repo.OvjeriAktSaSkenom(ctx, a, s.potpisiKljucemCvora, sken, otisakNacrta); err != nil {
		return nil, nil, err
	}
	// akt je ovjeren: ostali koraci ne ovise o vezi s preglednikom
	ctx, gotovo := NakonUpisa(ctx)
	defer gotovo()
	upozorenja := append(s.uskladiEpizode(ctx, a), s.objaviUDnevnike(ctx, u, a)...)
	s.ZapamtiNedovrseno(a.ID, "ovjere", upozorenja...)
	return a, upozorenja, nil
}

// objaviUDnevnike upisuje ovjeren ili poništen akt u dnevnike: COP-a,
// vodočuvara i održavanja; što ne uspije vraća kao upozorenja
func (s *AktService) objaviUDnevnike(ctx context.Context, u *models.User, a *models.Akt) []string {
	j, err := s.AktivnaObrana(ctx, a.Sektor)
	var upozorenja []string
	if err != nil {
		upozorenja = append(upozorenja, upozorenjeDnevnikaCOPa(err))
	}
	if s.objavi == nil {
		return upozorenja
	}
	return dodajUpozorenjaObjave(upozorenja, s.objavi(ctx, u, a, j), err != nil)
}

// upozorenjeDnevnikaCOPa kaže da akt nije upisan u dnevnik COP-a i da
// prije otvaranja novog treba provjeriti postoji li već jedan
func upozorenjeDnevnikaCOPa(err error) string {
	return "dnevnik COP-a: akt u njega nije upisan, jer se dnevnici nisu dali pročitati (" + err.Error() + "); upiši ga rukom, a prije otvaranja novog dnevnika provjeri postoji li već jedan"
}

// dodajUpozorenjaObjave dodaje upozorenja objave uz već složena; kad se
// dnevnici COP-a nisu dali pročitati, preskače poruku da otvorenog dnevnika nema
func dodajUpozorenjaObjave(out, nova []string, greskaCOP bool) []string {
	for _, u := range nova {
		if greskaCOP && strings.HasPrefix(u, "dnevnik COP-a: ") {
			continue
		}
		out = append(out, u)
	}
	return out
}

// odrediPotpisnika upisuje potpisnika i "u.z.": izvanredno stanje u hitnom
// slučaju proglašava rukovoditelj branjenog područja, pa je tada potpisnik
// on, a ne sektor
func odrediPotpisnika(potpisnikPerms *models.UserPermissions, u *models.User, a *models.Akt) {
	if a.Stupanj == models.PhaseState && !potpisnikPerms.IsGlobalAdmin && !razinaSektora(potpisnikPerms, a) {
		a.Potpisnik = models.PotpisnikPodrucja(a.AreaID)
		a.UZamjeni = !models.Akt{Stupanj: models.PhaseRegular, AreaID: a.AreaID, Sektor: a.Sektor}.NositeljFunkcije(u.Duties)
		return
	}
	a.UZamjeni = !a.NositeljFunkcije(u.Duties)
}

// potpisiKljucemCvora potpisuje ovjeren akt ključem čvora; bez ključa akt
// ostaje bez elektroničkog potpisa
func (s *AktService) potpisiKljucemCvora(a *models.Akt) {
	if len(s.kljuc) != ed25519.PrivateKeySize {
		return
	}
	a.KljucCvora = razmjena.PublicKeyString(s.kljuc.Public().(ed25519.PublicKey))
	a.Potpis = base64.StdEncoding.EncodeToString(ed25519.Sign(s.kljuc, a.PorukaPotpisa()))
}

// smijePripremiti javlja smije li osoba ispisati nacrt za vlastoručni
// potpis: tko ga je sastavio, tko piše na tom području ili sektoru, ili tko
// ga smije ovjeriti. Sken ovjere učitava i ovjereni akt šalje samo onaj tko
// akt smije ovjeriti, a šalje i dežurni operater u COP-u (SmijeSlati;
// Odluke (11. 10. 2026.)). Nacrt mijenja samo njegov autor dok smije
// sastavljati (SmijeUreditiNacrt; Odluke (8. 10. 2026.), pitanje 18).
func (s *AktService) smijePripremiti(perms *models.UserPermissions, u *models.User, a *models.Akt) bool {
	if perms == nil || u == nil {
		return false
	}
	return a.IzradioID == u.ID.String() || s.pisePoAktu(perms, a) || s.SmijeOvjeriti(perms, a)
}

// SmijePripremiti javlja smije li osoba raditi s nacrtom akta (smijePripremiti)
func (s *AktService) SmijePripremiti(perms *models.UserPermissions, u *models.User, a *models.Akt) bool {
	return s.smijePripremiti(perms, u, a)
}

// pisePoAktu javlja piše li osoba po dosegu akta: u njegovu sektoru (dužnost
// sektora), području (dužnost područja) ili na bar jednoj njegovoj dionici,
// po dionici, njezinu području ili sektoru. Akt sastavljen prije Odluka
// (9. 11. 2026.) mogao je obuhvatiti i dionice drugog područja (Vukovar:
// B.15.x i B.34.5) uz područje s najviše dionica; uprava manjeg područja
// piše ga kao i njezin rukovoditelj dionice. Sektor upisan uz dužnost područja ili dionice ne daje akte
// cijelog sektora.
func (s *AktService) pisePoAktu(perms *models.UserPermissions, a *models.Akt) bool {
	if perms == nil || a == nil {
		return false
	}
	if perms.HasWriteAccess(a.Sektor, a.AreaID, "") {
		return true
	}
	for _, d := range a.Dionice {
		if perms.AllowedSections[d.Code] {
			return true
		}
		if s.sections == nil {
			continue
		}
		if sec, err := s.sections.GetSectionByCode(d.Code); err == nil && sec != nil && perms.HasWriteAccess(sec.SectorID, sec.AreaID, "") {
			return true
		}
	}
	return false
}

// MoguPotpisati su korisnici koji po zaduženjima smiju ovjeriti akt, za
// izbor potpisnika kad se učitava sken ručno potpisanog akta
func (s *AktService) MoguPotpisati(a *models.Akt) []models.User {
	svi, err := s.users.ListUsers(a.Sektor, 0, "", "", "")
	if err != nil {
		return nil
	}
	var out []models.User
	for _, x := range svi {
		p := models.NewUserPermissions(x)
		if p.IsGlobalAdmin {
			continue // uprava organizacije smije sve, ali akt područja ne potpisuje
		}
		if s.SmijeOvjeriti(p, a) {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FullName < out[j].FullName })
	return out
}

// UcitajSkenirani prima sken ispisa potpisanog vlastoručno i ovjerenog
// žigom (PDF, JPEG ili PNG) i njime ovjerava akt. Sken se ne može
// provjeriti strojno, pa onaj tko ga učitava navodi tko je potpisao; to
// mora biti osoba koja akt smije ovjeriti. Sken učitava samo onaj tko akt i
// sam smije ovjeriti (Odluke (11. 10. 2026.)). Sken postaje izvornik. Sken nosi
// popis primatelja s ispisa nacrta; dok stoji upozorenje o tom popisu ili
// bi popis složen sada bio drukčiji, ovjera traži potvrdu (Odluke
// (8. 10. 2026.), pitanje 19), kao i vodostaj uređaja koji je označen kao
// pokvaren. Tuđim očima se sken ne učitava.
func (s *AktService) UcitajSkenirani(ctx context.Context, perms *models.UserPermissions, u *models.User, id string, datoteka []byte, potpisnikID string, p PotvrdaOvjere) (*models.Akt, []string, error) {
	a, err := s.repo.GetAkt(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if a == nil {
		return nil, nil, fmt.Errorf("akt ne postoji")
	}
	if err := s.spremanZaOvjeruSkenom(ctx, a); err != nil {
		return nil, nil, err
	}
	if err := s.smijeUcitatiSken(ctx, perms, u, a); err != nil {
		return nil, nil, err
	}
	pdf, err := pdfSkena(datoteka, a.Naslov())
	if err != nil {
		return nil, nil, err
	}
	pid, err := uuid.Parse(potpisnikID)
	if err != nil {
		return nil, nil, fmt.Errorf("odaberi tko je akt potpisao")
	}
	potpisnik, err := s.users.GetUserByID(pid)
	if err != nil || potpisnik == nil {
		return nil, nil, fmt.Errorf("potpisnik ne postoji")
	}
	potpisnikPerms := models.NewUserPermissions(*potpisnik)
	if !s.SmijeOvjeriti(potpisnikPerms, a) {
		return nil, nil, fmt.Errorf("%s po zaduženjima ne smije ovjeriti %s", potpisnik.FullName, strings.ToLower(a.Naslov()))
	}
	if err := potvrdeSkena(u, a, p, s.PitanjeKvaraZaOvjeru(ctx, a), s.PregledPrimatelja(ctx, a), time.Now()); err != nil {
		return nil, nil, err
	}
	h := sha256.Sum256(pdf)
	a.Rucno = &models.RucniPotpis{PotpisnikID: potpisnik.ID.String(), Potpisnik: potpisnik.FullName, Sazetak: hex.EncodeToString(h[:]), Ucitao: u.FullName, UcitanoAt: time.Now()}
	return s.zakljuciOvjeruSaSkenom(ctx, potpisnikPerms, potpisnik, a, time.Now(), &repository.Izvornik{AktID: a.ID, PDF: pdf, Sazetak: a.Rucno.Sazetak}, ocekivaniOtisakNacrta(a, p))
}

// smijeUcitatiSken: sken ovjere učitava osoba koja akt smije ovjeriti,
// svojim očima (Odluke (11. 10. 2026.))
func (s *AktService) smijeUcitatiSken(ctx context.Context, perms *models.UserPermissions, u *models.User, a *models.Akt) error {
	if gledaTudjimOcima(ctx) {
		return ErrTudjimOcima
	}
	if u == nil || !s.SmijeOvjeriti(perms, a) {
		return fmt.Errorf("%w: sken ovjere učitava onaj tko akt smije ovjeriti (%s)", ErrUnauthorized, a.PotpisnikURecenici())
	}
	return nil
}

// pdfSkena je sken kao PDF: PDF kakav jest, a slika (fotografija s
// mobitela) pretvorena u PDF
func pdfSkena(datoteka []byte, naslov string) ([]byte, error) {
	if len(datoteka) == 0 {
		return nil, fmt.Errorf("odaberi sken potpisanog akta")
	}
	if bytes.HasPrefix(datoteka, []byte("%PDF")) {
		return datoteka, nil
	}
	pdf, err := pdfw.PDFIzSlike(datoteka, naslov)
	if errors.Is(err, slike.ErrPrevelikaSlika) {
		return nil, fmt.Errorf("sken je prevelik (previše točaka); skeniraj ga s 300 dpi ili ga spremi kao PDF ili JPEG")
	}
	if err != nil {
		return nil, fmt.Errorf("sken mora biti PDF")
	}
	return pdf, nil
}

// kljucImena svodi ime na usporedivi oblik: mala slova, bez dijakritike,
// dijelovi imena poredani ("PREZIME IME" i "Ime Prezime" su isto)
func kljucImena(s string) string {
	s = strings.ToLower(strings.NewReplacer("č", "c", "ć", "c", "đ", "d", "š", "s", "ž", "z", "Č", "c", "Ć", "c", "Đ", "d", "Š", "s", "Ž", "z").Replace(s))
	dijelovi := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' || r == '-' || r == '.' })
	sort.Strings(dijelovi)
	return strings.Join(dijelovi, " ")
}

// ErrIzvornikAktaNijeOvdje: izvornik ovjerenog akta postoji, a njegov PDF
// još nije stigao na ovo računalo (repository.Izvornik.NijeOvdje)
var ErrIzvornikAktaNijeOvdje = errors.New("izvornik akta, PDF kakav je ovjeren, još nije stigao na ovo računalo")

// Izvornik vraća PDF izvornika akta: PDF spremljen pri ovjeri ili sken s
// potpisom i žigom. nil bez greške kad akt izvornika nema, pa se crta
// iznova; ErrIzvornikAktaNijeOvdje kad izvornik postoji, a PDF nije na ovom
// računalu, jer crtež tada ne smije zamijeniti izvornik.
func (s *AktService) Izvornik(ctx context.Context, id string) ([]byte, error) {
	iz, err := s.repo.GetIzvornik(ctx, id)
	if err != nil || iz == nil {
		return nil, err
	}
	if iz.NijeOvdje() {
		return nil, ErrIzvornikAktaNijeOvdje
	}
	return iz.PDF, nil
}

// OcitanjaZaAkt su očitanja letve čiji vodostaj smije dići stadij,
// najnovije prvo, za izbor u obrascu akta; limit 0 znači zadanih 200
func (s *AktService) OcitanjaZaAkt(ctx context.Context, stationID string, limit int) ([]models.Reading, error) {
	if limit <= 0 {
		limit = 200
	}
	sva, err := s.readings.List(ctx, repository.ReadingFilter{StationID: stationID, Limit: limit})
	if zaustavljaIzborOcitanja(sva, err) {
		return nil, err
	}
	out := sva[:0]
	for _, o := range sva {
		if o.VodostajZaStadij() { // procjena ni nepouzdano ne ulaze u akt ni u tendenciju
			out = append(out, o)
		}
	}
	return out, nil
}

// neponistenaUspostava javlja je li akt neponišten akt o uspostavi stupnja
// (prazno = bilo kojeg)
func neponistenaUspostava(u models.Akt, stupanj models.DefensePhase) bool {
	return u.Radnja == models.AktUspostava && !u.Storniran() && (stupanj == "" || u.Stupanj == stupanj)
}

// ZadnjeOcitanje je zadnje očitanje letve, za obrazac akta
func (s *AktService) ZadnjeOcitanje(ctx context.Context, stationID string) (*models.Reading, error) {
	zadnja, err := s.readings.List(ctx, repository.ReadingFilter{StationID: stationID, Limit: 1})
	if err != nil || len(zadnja) == 0 {
		return nil, err
	}
	return &zadnja[0], nil
}

// DioniceLetve su dionice za koje je vodomjer mjerodavan, s opisom
func (s *AktService) DioniceLetve(ctx context.Context, st *models.Station) []models.Section {
	sifre := st.SectionCodes
	if len(sifre) == 0 {
		sifre, _ = s.stations.GetSectionCodesForStation(ctx, st.ID)
	}
	var out []models.Section
	for _, c := range sifre {
		if sec, err := s.sections.GetSectionByCode(c); err == nil && sec != nil {
			out = append(out, *sec)
		}
	}
	return out
}

// Get čita akt
func (s *AktService) Get(ctx context.Context, id string) (*models.Akt, error) {
	return s.repo.GetAkt(ctx, id)
}

// List vraća akte po filtru, samo iz sektora koje osoba vidi
func (s *AktService) List(ctx context.Context, perms *models.UserPermissions, f repository.FiltarAkata) ([]models.Akt, error) {
	akti, err := s.repo.ListAkti(ctx, f)
	if err != nil || perms == nil || perms.IsGlobalAdmin {
		return akti, err
	}
	var out []models.Akt
	for _, a := range akti {
		if radiPoAktu(perms, a) {
			out = append(out, a)
		}
	}
	return out, nil
}

// NaPotpis su nacrti akata sektora koje osoba smije ovjeriti, najnoviji
// prvi
func (s *AktService) NaPotpis(ctx context.Context, perms *models.UserPermissions, sektor string) ([]models.Akt, error) {
	nacrti, err := s.List(ctx, perms, repository.FiltarAkata{Sektor: sektor, Status: models.AktNacrt, Limit: 100})
	if err != nil {
		return nil, err
	}
	var out []models.Akt
	for i := range nacrti {
		if s.SmijeOvjeriti(perms, &nacrti[i]) {
			out = append(out, nacrti[i])
		}
	}
	return out, nil
}

// radiPoAktu javlja radi li osoba u sektoru, području ili na dionici akta
// (isti uvjet kao popis akata)
func radiPoAktu(perms *models.UserPermissions, a models.Akt) bool {
	return perms.RadiUSektoru(a.Sektor) || perms.RadiUPodrucju(a.AreaID) || perms.AdminSectors[a.Sektor] || perms.AdminAreas[a.AreaID] || vidiDionicu(perms, a)
}

// VidiAkt javlja smije li osoba otvoriti akt po adresi: ovjeren akt vidi
// cijela organizacija, a nacrt samo tko radi u sektoru, području ili na
// dionici akta, kao na popisu (Odluke (30. 10. 2026.), 12)
func VidiAkt(perms *models.UserPermissions, a *models.Akt) bool {
	switch {
	case a == nil || perms == nil:
		return false
	case a.Ovjeren() || perms.IsGlobalAdmin:
		return true
	}
	return radiPoAktu(perms, *a)
}

func vidiDionicu(perms *models.UserPermissions, a models.Akt) bool {
	for _, d := range a.Dionice {
		if perms.AllowedSections[d.Code] {
			return true
		}
	}
	return false
}

// Obrisi briše nacrt; smije tko ga je sastavio ili tko bi ga smio ovjeriti
func (s *AktService) Obrisi(ctx context.Context, perms *models.UserPermissions, u *models.User, id string) error {
	a, err := s.repo.GetAkt(ctx, id)
	if err != nil || a == nil {
		return err
	}
	if a.Ovjeren() {
		return fmt.Errorf("ovjeren akt se ne briše")
	}
	if u == nil || (a.IzradioID != u.ID.String() && !s.SmijeOvjeriti(perms, a)) {
		return ErrUnauthorized
	}
	return s.repo.DeleteAkt(ctx, id)
}

// ---- registar primatelja ----

// Primatelji vraća registar primatelja sektora
func (s *AktService) Primatelji(ctx context.Context, sektor string) ([]models.Primatelj, error) {
	return s.repo.ListPrimatelji(ctx, sektor)
}

// SpremiPrimatelja upisuje primatelja; smije uprava sektora, a uprava
// branjenog područja za svoje područje (smijeUpisatiPrimatelja)
func (s *AktService) SpremiPrimatelja(ctx context.Context, perms *models.UserPermissions, p *models.Primatelj) error {
	if err := s.smijeUpisatiPrimatelja(ctx, perms, p); err != nil {
		return err
	}
	p.Naziv = strings.TrimSpace(p.Naziv)
	if p.Naziv == "" {
		return fmt.Errorf("upiši naziv primatelja")
	}
	if p.Skupina == "" {
		p.Skupina = models.SkupinaSluzbe
	}
	return s.repo.SavePrimatelj(ctx, p)
}

// smijeUpisatiPrimatelja: osoba upravlja sektorom ili područjem u koje se
// primatelj upisuje, područje je u tom sektoru, a postojeći primatelj
// (po id-u) je i prije bio u njezinoj upravi, kao kod brisanja
func (s *AktService) smijeUpisatiPrimatelja(ctx context.Context, perms *models.UserPermissions, p *models.Primatelj) error {
	if perms == nil || !perms.CanAdminister(p.Sektor, p.AreaID) {
		return ErrUnauthorized
	}
	if p.AreaID > 0 && !s.podrucjeUSektoru(p.Sektor, p.AreaID) {
		return fmt.Errorf("branjeno područje %d nije u sektoru %s", p.AreaID, p.Sektor)
	}
	if p.ID == "" {
		return nil
	}
	return s.smijePrepisatiPrimatelja(ctx, perms, p.ID)
}

// smijePrepisatiPrimatelja: primatelj s tim id-om postoji i osoba upravlja
// njegovim sektorom ili područjem
func (s *AktService) smijePrepisatiPrimatelja(ctx context.Context, perms *models.UserPermissions, id string) error {
	postojeci, err := s.repo.GetPrimatelj(ctx, id)
	switch {
	case err != nil:
		return err
	case postojeci == nil:
		return fmt.Errorf("primatelj ne postoji; novi se upisuje bez oznake")
	case !perms.CanAdminister(postojeci.Sektor, postojeci.AreaID):
		return ErrUnauthorized
	}
	return nil
}

// podrucjeUSektoru javlja je li branjeno područje u sektoru; područja koja
// se ne daju pročitati nisu u sektoru
func (s *AktService) podrucjeUSektoru(sektor string, podrucje int) bool {
	var podrucja []models.Area
	if s.users != nil {
		podrucja, _ = s.users.ListAreas(sektor) // greška: popis je prazan, pa područje nije u sektoru
	}
	for _, a := range podrucja {
		if a.ID == podrucje {
			return true
		}
	}
	return false
}

// ObrisiPrimatelja briše primatelja iz registra
func (s *AktService) ObrisiPrimatelja(ctx context.Context, perms *models.UserPermissions, id string) error {
	p, err := s.repo.GetPrimatelj(ctx, id)
	if err != nil || p == nil {
		return err
	}
	if perms == nil || !perms.CanAdminister(p.Sektor, p.AreaID) {
		return ErrUnauthorized
	}
	return s.repo.DeletePrimatelj(ctx, id)
}

// ---- žig centra ----

// ErrZigNeprocitan javlja da se žig sektora nije dao pročitati iz baze
var ErrZigNeprocitan = errors.New("žig sektora nije se dao pročitati iz baze; pokušaj ponovno, a ako se ponavlja, provjeri žig na stranici sektora")

// ErrPotpisNeprocitan javlja da se sken potpisa nije dao pročitati iz baze
var ErrPotpisNeprocitan = errors.New("sken potpisa nije se dao pročitati iz baze; pokušaj ponovno ili ga provjeri u profilu")

// ErrPotpisNeotkljucan javlja da se sken potpisa ne da otključati ključem ovog računala
var ErrPotpisNeotkljucan = errors.New("sken potpisa ne da se otključati na ovom računalu; učitaj ga ponovno u profilu ili ga ondje ukloni")

// Zig vraća skenirani žig sektora; nil bez greške kad nije spremljen, a
// ErrZigNeprocitan kad se ne da pročitati iz baze
func (s *AktService) Zig(ctx context.Context, sektor string) (*models.Zig, error) {
	z, err := s.repo.GetZig(ctx, sektor)
	if err != nil {
		log.Printf("žig sektora %s nije se dao pročitati: %v", sektor, err)
		return nil, ErrZigNeprocitan
	}
	return z, nil
}

// SpremiZig sprema sken žiga sektora: PNG ili JPEG do 2 MB; smije uprava sektora
func (s *AktService) SpremiZig(ctx context.Context, perms *models.UserPermissions, u *models.User, sektor string, slika []byte) error {
	if perms == nil || !perms.CanAdminister(sektor, 0) {
		return ErrUnauthorized
	}
	if len(slika) == 0 {
		return fmt.Errorf("odaberi sliku žiga")
	}
	if len(slika) > models.ZigMaxBytes {
		return fmt.Errorf("slika žiga je prevelika (najviše 2 MB); smanji razlučivost skena")
	}
	cfg, format, err := mjereSkena(slika, "žig", "žiga")
	if err != nil {
		return err
	}
	if cfg.Width < 100 || cfg.Height < 100 {
		return fmt.Errorf("slika žiga je premala (%d×%d); skeniraj s najmanje 300 dpi", cfg.Width, cfg.Height)
	}
	uredio := ""
	if u != nil {
		uredio = u.FullName
	}
	return s.repo.SaveZig(ctx, &models.Zig{Sektor: sektor, Mime: "image/" + format, Slika: slika, Uredio: uredio})
}

// najviseTocakaOtiska je najveći PNG žiga ili potpisa, u točkama. PNG se
// pri svakom PDF-u s otiskom raspakira cijeli, a žig ili potpis skeniran
// s 600 dpi ima oko milijun točaka. JPEG se u PDF stavlja kakav jest.
const najviseTocakaOtiska = 4_000_000

// mjereSkena čita mjere i vrstu skena žiga ili potpisa iz zaglavlja slike i
// odbija sliku s previše točaka prije nego što se spremi
func mjereSkena(slika []byte, sto, cega string) (image.Config, string, error) {
	cfg, format, err := slike.Velicina(slika)
	if errors.Is(err, slike.ErrPrevelikaSlika) || (err == nil && prevelikOtisak(cfg, format)) {
		return cfg, format, fmt.Errorf("slika %s ima previše točaka (%d×%d, najviše 4 milijuna); izreži je na sam %s ili je skeniraj s 300 dpi", cega, cfg.Width, cfg.Height, sto)
	}
	if err != nil || (format != "png" && format != "jpeg") {
		return cfg, format, fmt.Errorf("%s mora biti slika PNG ili JPEG", sto)
	}
	return cfg, format, nil
}

// prevelikOtisak kaže je li PNG žiga ili potpisa veći od najviseTocakaOtiska
func prevelikOtisak(cfg image.Config, format string) bool {
	return format == "png" && int64(cfg.Width)*int64(cfg.Height) > najviseTocakaOtiska
}

// ObrisiZig briše žig sektora; smije uprava sektora
func (s *AktService) ObrisiZig(ctx context.Context, perms *models.UserPermissions, sektor string) error {
	if perms == nil || !perms.CanAdminister(sektor, 0) {
		return ErrUnauthorized
	}
	return s.repo.DeleteZig(ctx, sektor)
}

// ---- sken vlastoručnog potpisa ----

// kljucSlika je ključ kojim se sken potpisa šifrira na ovom čvoru
func (s *AktService) kljucSlika() []byte {
	if len(s.kljuc) == 0 {
		return nil
	}
	return posta.Kljuc(append([]byte("sken potpisa\x00"), s.kljuc.Seed()...))
}

// PotpisSlika vraća sken potpisa korisnika, otključan; nil bez greške kad
// ga na ovom čvoru nema, a ErrPotpisNeprocitan ili ErrPotpisNeotkljucan kad
// se ne da pročitati ili otključati
func (s *AktService) PotpisSlika(ctx context.Context, userID string) (*models.PotpisSlika, error) {
	z, err := s.repo.GetPotpisSlika(ctx, userID)
	if err != nil {
		log.Printf("sken potpisa korisnika %s nije se dao pročitati: %v", userID, err)
		return nil, ErrPotpisNeprocitan
	}
	if z == nil {
		return nil, nil
	}
	slika, err := posta.Otkljucaj(s.kljucSlika(), z.Slika)
	if err != nil {
		log.Printf("sken potpisa korisnika %s nije se dao otključati: %v", userID, err)
		return nil, ErrPotpisNeotkljucan
	}
	z.Slika = []byte(slika)
	return z, nil
}

// OtisciIspisa su slike za PDF akta koji se crta iznova (akt bez
// izvornika, npr. iz ranije evidencije ili s drugog čvora): samo žig
// sektora. Sken potpisa ovjeritelja ide samo u izvornik, u trenutku ovjere.
func (s *AktService) OtisciIspisa(ctx context.Context, a *models.Akt) (models.OtisciAkta, error) {
	zig, err := s.Zig(ctx, a.Sektor)
	if err != nil {
		return models.OtisciAkta{}, err
	}
	return models.OtisciAkta{Zig: zig}, nil
}

// OtisciAkta skuplja slike za izvornik akta pri ovjeri: žig sektora i
// potpis ovjeritelja; grešku čitanja ili otključavanja vraća umjesto da
// akt ostane bez otiska
func (s *AktService) OtisciAkta(ctx context.Context, a *models.Akt) (models.OtisciAkta, error) {
	zig, err := s.Zig(ctx, a.Sektor)
	if err != nil {
		return models.OtisciAkta{}, err
	}
	o := models.OtisciAkta{Zig: zig}
	if a.Ovjeren() && a.OvjerioID != "" {
		o.Potpis, err = s.PotpisSlika(ctx, a.OvjerioID)
		if err != nil {
			return models.OtisciAkta{}, err
		}
	}
	return o, nil
}

// SpremiPotpisSliku sprema sken vlastitog potpisa: PNG ili JPEG do 1 MB.
// Tuđim očima se sken ne sprema (ErrTudjimOcima): potpis je osobe same.
func (s *AktService) SpremiPotpisSliku(ctx context.Context, u *models.User, slika []byte) error {
	if err := vlastitiSkenPotpisa(ctx, u); err != nil {
		return err
	}
	if len(slika) == 0 {
		return fmt.Errorf("odaberi sliku potpisa")
	}
	if len(slika) > 1<<20 {
		return fmt.Errorf("slika potpisa je prevelika (najviše 1 MB); izreži je na sam potpis")
	}
	cfg, format, err := mjereSkena(slika, "potpis", "potpisa")
	if err != nil {
		return err
	}
	if cfg.Width < 120 || cfg.Height < 40 {
		return fmt.Errorf("slika potpisa je premala (%d×%d); skeniraj s najmanje 300 dpi", cfg.Width, cfg.Height)
	}
	k := s.kljucSlika()
	if k == nil {
		return fmt.Errorf("ključ čvora nije učitan; sken se ne može sigurno spremiti")
	}
	sifrirano, err := posta.Zakljucaj(k, string(slika))
	if err != nil {
		return err
	}
	return s.repo.SavePotpisSlika(ctx, &models.PotpisSlika{UserID: u.ID.String(), Mime: "image/" + format, Slika: sifrirano})
}

// SpremiIzvornikPDF sprema PDF ovjerenog akta, s otiskom žiga i potpisa,
// kao izvornik koji se dijeli među čvorovima; kad izvornik već postoji
// (sken), ne dira ga
func (s *AktService) SpremiIzvornikPDF(ctx context.Context, a *models.Akt, pdf []byte) error {
	if !a.Ovjeren() || len(pdf) == 0 {
		return nil
	}
	if iz, err := s.repo.ZapisIzvornika(ctx, a.ID); err != nil || iz != nil {
		return err
	}
	h := sha256.Sum256(pdf)
	return s.repo.SaveIzvornik(ctx, &repository.Izvornik{AktID: a.ID, PDF: pdf, Sazetak: hex.EncodeToString(h[:])})
}

// ObrisiPotpisSliku briše sken vlastitog potpisa; tuđim očima ne
func (s *AktService) ObrisiPotpisSliku(ctx context.Context, u *models.User) error {
	if err := vlastitiSkenPotpisa(ctx, u); err != nil {
		return err
	}
	return s.repo.DeletePotpisSlika(ctx, u.ID.String())
}

// vlastitiSkenPotpisa: sken potpisa sprema i uklanja samo prijavljena
// osoba, svojim očima
func vlastitiSkenPotpisa(ctx context.Context, u *models.User) error {
	if u == nil {
		return ErrUnauthorized
	}
	if gledaTudjimOcima(ctx) {
		return ErrTudjimOcima
	}
	return nil
}

// ---- opće opcije ----

// Opcije vraća opće prekidače programa; one koje se ne daju pročitati su
// isključene, odnosno zadane. Stranica koja opcije nudi na uređivanje čita ih
// s ProcitajOpcije, da se zadano ne spremi preko spremljenog.
func (s *AktService) Opcije(ctx context.Context) models.Opcije {
	o, _ := s.ProcitajOpcije(ctx) // nepročitano je isključeno: takva opcija ništa ne briše i ne dopušta
	return o
}

// ErrOpcijeOstecene javlja da je spremljeni zapis općih opcija u bazi oštećen
// i ne može se pročitati kao ispravan JSON
var ErrOpcijeOstecene = errors.New("zapis općih opcija je oštećen")

// ErrOpcijeNisuOstecene javlja da zamjena oštećenog zapisa nije dopuštena jer
// je zapis opcija čitljiv ili se baza trenutačno ne da pročitati
var ErrOpcijeNisuOstecene = errors.New("zapis općih opcija nije oštećen")

// ProcitajOpcije je Opcije koje javljaju i grešku čitanja. Treba ih svatko tko
// po opciji nešto briše: zadani rok umjesto nepročitanog obrisao bi prerano.
// Opcije koje još nitko nije spremio nisu greška, i tada vrijedi zadano.
func (s *AktService) ProcitajOpcije(ctx context.Context) (models.Opcije, error) {
	var o models.Opcije
	v, err := s.repo.GetPostavka(ctx, repository.PostavkaOpcije)
	if err == nil && v != "" {
		if uerr := json.Unmarshal([]byte(v), &o); uerr != nil {
			return o, fmt.Errorf("%w: %w", ErrOpcijeOstecene, uerr)
		}
	}
	return o, err
}

// SpremiOpcije sprema prekidače; smije samo uprava organizacije
func (s *AktService) SpremiOpcije(ctx context.Context, perms *models.UserPermissions, o models.Opcije) error {
	if perms == nil || !perms.IsGlobalAdmin {
		return ErrUnauthorized
	}
	b, err := json.Marshal(o)
	if err != nil {
		return err
	}
	return s.repo.SavePostavka(ctx, repository.PostavkaOpcije, string(b))
}

// ZamijeniOsteceneOpcije zamjenjuje oštećeni zapis općih opcija novim, samo
// za globalnog administratora i samo kad je spremljeni zapis doista oštećen;
// prethodni zapis ostaje u povijesti izmjena
func (s *AktService) ZamijeniOsteceneOpcije(ctx context.Context, perms *models.UserPermissions, o models.Opcije) error {
	if perms == nil || !perms.IsGlobalAdmin {
		return ErrUnauthorized
	}
	if _, err := s.ProcitajOpcije(ctx); !errors.Is(err, ErrOpcijeOstecene) {
		return ErrOpcijeNisuOstecene
	}
	return s.SpremiOpcije(ctx, perms, o)
}

// ErrOpcijeNeprocitane javlja se kad se zapis općih postavki u bazi ne da
// pročitati, pa izmjena ne smije pregaziti ostala polja zadanima.
var ErrOpcijeNeprocitane = errors.New("opće postavke se ne daju pročitati")

// IzmijeniOpcije mijenja samo ona polja koja izmjena dira, a ostala ostavlja
// kakva su spremljena. Opcije su jedan zapis, a uređuju ih tri stranice
// (Administracija › Opcije, Održavanje baze › Pohrana i Postavke prognoze),
// pa svaka mijenja samo svoje. Kad se zapis ne da pročitati (ni zbog baze
// ni zbog oštećenog JSON-a), ništa se ne sprema, da se tuđa polja ne vrate
// na zadano.
func (s *AktService) IzmijeniOpcije(ctx context.Context, perms *models.UserPermissions, izmjena func(*models.Opcije)) error {
	if perms == nil || !perms.IsGlobalAdmin {
		return ErrUnauthorized
	}
	o, err := s.ProcitajOpcije(ctx)
	if err != nil {
		log.Printf("opće postavke se ne daju pročitati pri izmjeni: %v", err)
		return ErrOpcijeNeprocitane
	}
	izmjena(&o)
	return s.SpremiOpcije(ctx, perms, o)
}

// Tema vraća boje programa iz Administracije › Tema; pri grešci čitanja
// vrijede zadane boje da stranice i dalje rade.
func (s *AktService) Tema(ctx context.Context) models.Tema {
	t, err := s.ProcitajTemu(ctx)
	if err != nil {
		return models.Tema{}
	}
	return t
}

// ProcitajTemu je Tema koja javlja i grešku čitanja. Kad tema još nikad
// nije spremljena, greške nema i vrijede zadane boje.
func (s *AktService) ProcitajTemu(ctx context.Context) (models.Tema, error) {
	v, err := s.procitajJSONPostavku(ctx, repository.PostavkaTema)
	if err != nil {
		return models.Tema{}, err
	}
	return models.CitajTemu(v), nil
}

// SpremiTemu sprema boje programa; smije samo uprava organizacije. Boja s
// premalim kontrastom se ne sprema, jer se tekst tada ne bi dao pročitati.
// Tema odmah vrijedi na ovom čvoru, a razmjenom stiže i na ostale.
func (s *AktService) SpremiTemu(ctx context.Context, perms *models.UserPermissions, t models.Tema) error {
	if perms == nil || !perms.IsGlobalAdmin {
		return ErrUnauthorized
	}
	for _, p := range t.Provjere() {
		if p.Omjer < models.NajmanjiDopusteniKontrast {
			zarez := func(x float64) string { return strings.Replace(fmt.Sprintf("%.1f", x), ".", ",", 1) }
			return fmt.Errorf("%s tema: %s ima kontrast %s:1, a treba barem %s:1. Tema nije spremljena.",
				strings.ToUpper(p.Tema[:1])+p.Tema[1:], p.Opis, zarez(p.Omjer), zarez(models.NajmanjiDopusteniKontrast))
		}
	}
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	if err := s.repo.SavePostavka(ctx, repository.PostavkaTema, string(b)); err != nil {
		return err
	}
	models.SetTema(t)
	return nil
}

// PostavkeKarte vraća izgled objekata i podloge iz Administracije › Karte;
// pri grešci čitanja vrijede zadane postavke da karta i dalje radi.
func (s *AktService) PostavkeKarte(ctx context.Context) models.PostavkeKarte {
	p, err := s.ProcitajPostavkeKarte(ctx)
	if err != nil {
		return models.ZadanePostavkeKarte()
	}
	return p
}

// ProcitajPostavkeKarte je PostavkeKarte koja javlja i grešku čitanja. Kad
// postavke još nikad nisu spremljene, greške nema i vrijede zadane.
func (s *AktService) ProcitajPostavkeKarte(ctx context.Context) (models.PostavkeKarte, error) {
	v, err := s.procitajJSONPostavku(ctx, repository.PostavkaKarta)
	if err != nil {
		return models.ZadanePostavkeKarte(), err
	}
	return models.CitajPostavkeKarte(v), nil
}

func (s *AktService) procitajJSONPostavku(ctx context.Context, kljuc string) (string, error) {
	v, err := s.repo.GetPostavka(ctx, kljuc)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(v) != "" && !json.Valid([]byte(v)) {
		return "", errors.New("zapis postavke nije čitljiv")
	}
	return v, nil
}

// SpremiPostavkeKarte sprema izgled objekata i podloge; smije samo uprava
// organizacije. Nil znači zadane postavke. Vrijede odmah na ovom čvoru, a
// razmjenom stižu i na ostale.
func (s *AktService) SpremiPostavkeKarte(ctx context.Context, perms *models.UserPermissions, p *models.PostavkeKarte) error {
	if perms == nil || !perms.IsGlobalAdmin {
		return ErrUnauthorized
	}
	zapis, ok := "", models.ZadanePostavkeKarte()
	if p != nil {
		var err error
		if ok, err = p.Provjeri(); err != nil {
			return fmt.Errorf("Postavke karata nisu spremljene. %s.", err.Error())
		}
		b, _ := json.Marshal(ok) // samo tekst i brojevi, ne može pasti
		zapis = string(b)
	}
	if err := s.repo.SavePostavka(ctx, repository.PostavkaKarta, zapis); err != nil {
		return err
	}
	models.SetPostavkeKarte(ok)
	return nil
}

// KartaBezInterneta vraća opis zadane karte bez interneta, nil kad je nema,
// ili grešku kad se postavka ne da pročitati iz baze.
func (s *AktService) KartaBezInterneta(ctx context.Context) (*models.VektorskaKarta, error) {
	v, err := s.repo.GetPostavka(ctx, repository.PostavkaKartaBezInterneta)
	if err != nil {
		return nil, err
	}
	return models.CitajVektorskuKartu(v), nil
}

// SpremiKartuBezInterneta sprema opis zadane karte bez interneta; smije samo
// uprava organizacije. Nil znači da karte više nema (zapis ostaje, prazan).
// Vrijedi odmah na ovom čvoru, a razmjenom stiže i na ostale. Opis koji je
// već zapisan (npr. paket karte učitan na drugom računalu nakon što je opis
// stigao razmjenom) ne piše novu verziju: ona bi nosila današnje vrijeme i
// pregazila noviju odluku drugog čvora koja još nije stigla.
func (s *AktService) SpremiKartuBezInterneta(ctx context.Context, perms *models.UserPermissions, k *models.VektorskaKarta) error {
	if perms == nil || !perms.IsGlobalAdmin {
		return ErrUnauthorized
	}
	zapis := ""
	if k != nil {
		ok, err := k.Provjereno()
		if err != nil {
			return err
		}
		zapis, k = zapisKarte(ok), &ok
	}
	if !s.zapisanaKarta(ctx, zapis) {
		if err := s.repo.SavePostavka(ctx, repository.PostavkaKartaBezInterneta, zapis); err != nil {
			return err
		}
	}
	models.SetVektorskaKarta(k)
	return nil
}

// zapisKarte je zapis opisa karte u postavci (kad karte nema, zapis je prazan)
func zapisKarte(k models.VektorskaKarta) string {
	b, _ := json.Marshal(k) // samo tekst i brojevi, ne može pasti
	return string(b)
}

// zapisanaKarta javlja je li u postavci već upravo taj opis karte; kad se
// postavka ne da pročitati, nije
func (s *AktService) zapisanaKarta(ctx context.Context, zapis string) bool {
	v, err := s.repo.GetPostavka(ctx, repository.PostavkaKartaBezInterneta)
	if err != nil {
		return false
	}
	if k := models.CitajVektorskuKartu(v); k != nil {
		v = zapisKarte(*k)
	}
	return v == zapis
}

// SmijeObrisatiTrajno javlja smije li korisnik trajno obrisati ovjeren akt:
// samo kad je prekidač uključen, i samo uprava organizacije ili sektora
func (s *AktService) SmijeObrisatiTrajno(ctx context.Context, perms *models.UserPermissions, a *models.Akt) bool {
	if perms == nil || a == nil || !a.Ovjeren() {
		return false
	}
	if !s.Opcije(ctx).BrisanjeOvjerenihAkata {
		return false
	}
	return perms.IsGlobalAdmin || perms.CanAdminister(a.Sektor, 0)
}

// ObrisiAktTrajno briše ovjeren akt s izvornikom i dnevnikom slanja. Ako je
// baš taj akt otvorio razdoblje obrane koje nijedan drugi valjan akt nije
// nastavio ni prekinuo, briše i to razdoblje te ponovno usklađuje povijest
// dionice i privremena imenovanja.
func (s *AktService) ObrisiAktTrajno(ctx context.Context, perms *models.UserPermissions, id string) ([]string, error) {
	a, err := s.repo.GetAkt(ctx, id)
	if err != nil || a == nil {
		return nil, err
	}
	if err := s.provjeriTrajnoBrisanje(ctx, perms, a); err != nil {
		return nil, err
	}
	upozorenja, uskladjeno, err := s.obrisiTrajnoSUskladom(ctx, a)
	if err != nil || !uskladjeno {
		return upozorenja, err
	}
	return append(upozorenja, s.uskladiPrivremene()...), nil
}

// provjeriTrajnoBrisanje provjerava je li opcija uključena i ima li korisnik
// ovlast za trajno brisanje ovjerenog akta.
func (s *AktService) provjeriTrajnoBrisanje(ctx context.Context, perms *models.UserPermissions, a *models.Akt) error {
	if s.SmijeObrisatiTrajno(ctx, perms, a) {
		return nil
	}
	if !s.Opcije(ctx).BrisanjeOvjerenihAkata {
		return fmt.Errorf("ovjeren akt se ne briše; brisanje ovjerenih akata uključuje uprava u Administraciji › Opcije")
	}
	return ErrUnauthorized
}

// obrisiTrajnoSUskladom pod bravom povijesti sektora utvrđuje dionice na
// kojima je akt jedini otvorio razdoblje obrane, briše akt i usklađuje te
// dionice.
func (s *AktService) obrisiTrajnoSUskladom(ctx context.Context, a *models.Akt) (upozorenja []string, uskladjeno bool, err error) {
	b := s.bravaPovijesti(a.Sektor)
	b.Lock()
	defer b.Unlock()
	ovjereni, dionice, err := s.dioniceZaUskladuBrisanja(ctx, a)
	if err != nil {
		return nil, false, err
	}
	if err := s.repo.DeleteAktTrajno(ctx, a.ID); err != nil {
		return nil, false, err
	}
	if len(dionice) == 0 {
		return nil, false, nil
	}
	ctx, gotovo := NakonUpisa(ctx)
	defer gotovo()
	return s.uskladiDioniceNakonBrisanja(ctx, a.ID, ovjereni, dionice), true, nil
}

// dioniceZaUskladuBrisanja čita ovjerene akte sektora i izdvaja dionice na
// kojima je baš akt a jedini akt razdoblja koje je otvorio.
func (s *AktService) dioniceZaUskladuBrisanja(ctx context.Context, a *models.Akt) ([]models.Akt, []string, error) {
	if s.episodes == nil || a.Radnja != models.AktUspostava || a.Storniran() {
		return nil, nil, nil
	}
	ovjereni, err := s.repo.ListAkti(ctx, repository.FiltarAkata{Sektor: a.Sektor, Status: models.AktOvjeren})
	if err != nil {
		return nil, nil, fmt.Errorf("povijest obrane nije se dala provjeriti: %w", err)
	}
	return ovjereni, dioniceSamoOvogAkta(ovjereni, a, time.Now()), nil
}

// uskladiDioniceNakonBrisanja briše razdoblja koja je otvorio obrisani akt i
// ponovno izvodi povijest zadanih dionica iz preostalih ovjerenih akata.
func (s *AktService) uskladiDioniceNakonBrisanja(ctx context.Context, obrisaniID string, ovjereni []models.Akt, dionice []string) []string {
	preostali := bezAkta(ovjereni, obrisaniID)
	sada := time.Now()
	var upozorenja []string
	for _, d := range dionice {
		moguci := append(moguceEpizode(preostali, d), models.IDEpizodeIzAkta(d, obrisaniID))
		if err := s.episodes.UskladiIzAkata(ctx, d, epizodeIzAkata(preostali, d, sada), moguci); err != nil {
			log.Printf("trajno brisanje akta %s: povijest dionice %s: %v", obrisaniID, d, err)
			upozorenja = append(upozorenja, d+": "+err.Error())
		}
	}
	return upozorenja
}

// bezAkta vraća presliku popisa akata bez akta zadane oznake.
func bezAkta(akti []models.Akt, id string) []models.Akt {
	return slices.DeleteFunc(slices.Clone(akti), func(a models.Akt) bool { return a.ID == id })
}

// dioniceSamoOvogAkta vraća šifre dionica na kojima je baš akt a otvorio
// razdoblje obrane i nijedan drugi valjan akt ga poslije nije nastavio ni
// prekinuo (uključujući već ovjerene akte koji tek stupaju na snagu).
func dioniceSamoOvogAkta(ovjereni []models.Akt, a *models.Akt, sada time.Time) []string {
	kraj := krajRazdobljaAkata(ovjereni, sada)
	var out []string
	for _, d := range a.Dionice {
		if razdobljeSamoAkta(models.RazdobljaObrane(ovjereni, d.Code, kraj), a.ID) {
			out = append(out, d.Code)
		}
	}
	return out
}

// krajRazdobljaAkata je kasniji od sada i najkasnijeg vremena stupanja na
// snagu među ovjerenim aktima.
func krajRazdobljaAkata(ovjereni []models.Akt, sada time.Time) time.Time {
	kraj := sada
	for _, x := range ovjereni {
		if x.Vrijedi.After(kraj) {
			kraj = x.Vrijedi
		}
	}
	return kraj
}

// razdobljeSamoAkta javlja je li akt id jedini akt razdoblja koje je otvorio.
func razdobljeSamoAkta(razdoblja []models.RazdobljeObrane, id string) bool {
	for _, r := range razdoblja {
		if r.Akti[0].ID == id {
			return len(r.Akti) == 1
		}
	}
	return false
}
