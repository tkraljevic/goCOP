package service

import (
	"context"
	"sort"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"

	"github.com/google/uuid"
)

// EpisodeService vodi epizode obrane od poplava. Epizode nastaju i mijenjaju
// se samo iz ovjerenih akata o obrani (UskladiIzAkata); ručnog proglašenja,
// podizanja i prekida mimo akta nema, ni u hitnom slučaju (Odluke
// (8. 10. 2026.), pitanje 14).
type EpisodeService struct {
	repo     *repository.EpisodeRepository
	readings *repository.ReadingRepository
	stations *repository.StationRepository
	kvar     *ProvjeraKvara
}

func NewEpisodeService(repo *repository.EpisodeRepository, readings *repository.ReadingRepository,
	stations *repository.StationRepository) *EpisodeService {
	return &EpisodeService{repo: repo, readings: readings, stations: stations}
}

func (s *EpisodeService) List(ctx context.Context, sectionCode string) ([]models.DefenseEpisode, error) {
	return s.repo.ListEpisodes(ctx, sectionCode)
}

// ByStation vraća epizode svih dionica koje se vode po jednoj letvi.
func (s *EpisodeService) ByStation(ctx context.Context, stationID string, limit int) ([]models.DefenseEpisode, error) {
	return s.repo.EpisodesByStation(ctx, stationID, limit)
}

// Open vraća epizodu koja na dionici traje, ako je ima.
func (s *EpisodeService) Open(ctx context.Context, sectionCode string) (*models.DefenseEpisode, error) {
	return s.repo.OpenEpisode(ctx, sectionCode)
}

// UskladiIzAkata zapisuje povijest obrane dionice izvedenu iz ovjerenih
// akata: razdoblja dolaze sa stalnim identitetom (models.IDEpizodeIzAkta),
// pa se zatečeno ažurira, a vrhovi i prag iz očitanja ostaju. Izvedena
// epizoda kojoj razdoblja više nema (npr. akt je poništen) briše se; moguci
// su identiteti svih epizoda koje su akti dionice ikad mogli otvoriti, pa
// ručno upisane i računate epizode iz ranijih izdanja ostaju netaknute. Epizoda koja je već
// onakva kakvu akti daju ne upisuje se ponovo, pa izvođenje koje se ponavlja
// (krug čvora, drugi čvor s istim aktima) ne dodaje verzije u knjigu.
func (s *EpisodeService) UskladiIzAkata(ctx context.Context, dionica string, zeljene []models.DefenseEpisode, moguci []uuid.UUID) error {
	zatecene, err := s.repo.ListEpisodes(ctx, dionica)
	if err != nil {
		return err
	}
	poID := map[uuid.UUID]models.DefenseEpisode{}
	for _, e := range zatecene {
		poID[e.ID] = e
	}
	ostaje := map[uuid.UUID]bool{}
	for i := range zeljene {
		ostaje[zeljene[i].ID] = true
		if err := s.upisiIzvedenu(ctx, zeljene[i], poID); err != nil {
			return err
		}
	}
	for _, id := range moguci {
		if z, ima := poID[id]; ima && !ostaje[id] {
			if err := s.repo.DeleteEpisode(ctx, &z); err != nil {
				return err
			}
		}
	}
	return nil
}

// upisiIzvedenu upisuje epizodu izvedenu iz akata: zatečenoj ostaju vrhovi i
// prag iz očitanja, a nova dobiva prag s letve. Zatečenoj koja je dosad
// trajala bez zabilježenog prijelaza prag se traži iznova, jer ga voda zna
// prijeći tek nakon proglašenja. Nepromijenjena se ne upisuje.
func (s *EpisodeService) upisiIzvedenu(ctx context.Context, e models.DefenseEpisode, poID map[uuid.UUID]models.DefenseEpisode) error {
	z, ima := poID[e.ID]
	if !ima {
		s.dopuniPragLetve(ctx, &e)
		return s.repo.SaveEpisode(ctx, &e)
	}
	e.ThresholdAt, e.PeakCm, e.PeakAt, e.CreatedAt = z.ThresholdAt, z.PeakCm, z.PeakAt, z.CreatedAt
	if !s.presaoPrag(ctx, z, &e) && istaIzvedena(z, e) {
		return nil
	}
	return s.repo.SaveEpisode(ctx, &e)
}

// presaoPrag traži prijelaz praga epizodi koja je dosad trajala bez njega
// ili ga ponovno računa kad zapamćeni trenutak pada u kvar uređaja; novu
// vrijednost upisuje u e i javlja da se promijenila.
func (s *EpisodeService) presaoPrag(ctx context.Context, z models.DefenseEpisode, e *models.DefenseEpisode) bool {
	if z.ThresholdAt != nil {
		return s.osvjeziPragIzKvara(ctx, z, e)
	}
	if !z.IsOpen() {
		return false
	}
	s.dopuniPragLetve(ctx, e)
	return e.ThresholdAt != nil
}

// osvjeziPragIzKvara ponovno računa prijelaz praga epizode z kad zapamćeni
// trenutak pada u označeni ili prepoznati kvar uređaja, pa zastarjeli
// prijelaz nestane ili se pomakne na prvo dobro očitanje.
func (s *EpisodeService) osvjeziPragIzKvara(ctx context.Context, z models.DefenseEpisode, e *models.DefenseEpisode) bool {
	st := s.letvaZaProvjeruPraga(ctx, z)
	if st == nil {
		return false
	}
	od, do := prozorPraga(&z)
	k := s.kvar.Letve(ctx, st, od, do)
	if !k.uredjajU(*z.ThresholdAt).preskace() {
		return false
	}
	if !s.dopuniPragUzKvar(ctx, e, *st, k) {
		return false
	}
	return !istiTrenutak(z.ThresholdAt, e.ThresholdAt)
}

// letvaZaProvjeruPraga vraća letvu epizode z kad treba provjeriti je li
// zapamćeni prijelaz praga u kvaru; za završene epizode gleda samo ako
// ručna oznaka kvara pokriva taj trenutak.
func (s *EpisodeService) letvaZaProvjeruPraga(ctx context.Context, z models.DefenseEpisode) *models.Station {
	if s.kvar == nil {
		return nil
	}
	st := s.letvaEpizode(ctx, z.StationID)
	if st == nil || !st.Prep.IsUsable() {
		return nil
	}
	if !z.IsOpen() && !s.kvar.samoOznake(ctx, st.Code).podOznakom(*z.ThresholdAt) {
		return nil
	}
	return st
}

// istiTrenutak javlja pokazuju li dva neobavezna vremena isti trenutak.
func istiTrenutak(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// dioniceSPromijenjenimPragomLetve vraća šifre dionica čije epizode na
// zadanoj letvi sad imaju drukčiji prijelaz praga.
func (s *EpisodeService) dioniceSPromijenjenimPragomLetve(ctx context.Context, stationID string) ([]string, error) {
	if s.letvaEpizode(ctx, stationID) == nil {
		return nil, nil
	}
	epizode, err := s.repo.EpisodesByStation(ctx, stationID, 0)
	if err != nil {
		return nil, err
	}
	vidjeno := map[string]bool{}
	var out []string
	for _, z := range epizode {
		if vidjeno[z.SectionCode] {
			continue
		}
		if e := z; s.presaoPrag(ctx, z, &e) {
			vidjeno[z.SectionCode] = true
			out = append(out, z.SectionCode)
		}
	}
	return out, nil
}

// dioniceSNovimPragom su dionice sektora na kojima obrana traje, prijelaz
// praga još nije zabilježen, a očitanja ga sad pokazuju. Njima povijest treba
// izvesti iznova (upisiIzvedenu tada upiše prijelaz); gleda ih krug čvora,
// jer nakon proglašenja unaprijed nikakav akt povijest ne pokreće.
func (s *EpisodeService) dioniceSNovimPragom(ctx context.Context, sektor string) ([]models.AktDionica, error) {
	if s.readings == nil || s.stations == nil {
		return nil, nil
	}
	otvorene, err := s.repo.OpenEpisodesInSector(ctx, sektor)
	if err != nil {
		return nil, err
	}
	var out []models.AktDionica
	for _, z := range otvorene {
		if e := z; s.presaoPrag(ctx, z, &e) {
			out = append(out, models.AktDionica{Code: z.SectionCode})
		}
	}
	return out, nil
}

// istaIzvedena javlja je li zatečena epizoda jednaka izvedenoj iz akata u
// svemu što izvođenje određuje (vrhovi i prag iz očitanja se ne gledaju)
func istaIzvedena(z, e models.DefenseEpisode) bool {
	return sazetakIzvedene(z) == sazetakIzvedene(e)
}

// izvedenaEpizoda su polja epizode koja određuju akti; vremena kao trenuci,
// da zona iz baze ne čini razliku
type izvedenaEpizoda struct {
	dionica, letva, stupanj, proglasio, prekinuo, osnova, izvor, biljeska string
	od, do                                                                int64
	traje                                                                 bool
}

func sazetakIzvedene(e models.DefenseEpisode) izvedenaEpizoda {
	s := izvedenaEpizoda{dionica: e.SectionCode, letva: e.StationID, stupanj: string(e.Phase), proglasio: e.DeclaredBy,
		prekinuo: e.EndedBy, osnova: e.Basis, izvor: e.Origin, biljeska: e.Note, od: e.StartedAt.UnixNano(), traje: e.EndedAt == nil}
	if e.EndedAt != nil {
		s.do = e.EndedAt.UnixNano()
	}
	return s
}

// letvaEpizode čita letvu epizode po njezinoj oznaci; nil kad je nema ili
// se ne da pročitati.
func (s *EpisodeService) letvaEpizode(ctx context.Context, stationID string) *models.Station {
	id, err := uuid.Parse(stationID)
	if err != nil || s.stations == nil || s.readings == nil {
		return nil
	}
	st, err := s.stations.GetStationByID(ctx, id)
	if err != nil {
		return nil
	}
	return st
}

// dopuniPragLetve upisuje kad je vodostaj na letvi epizode prešao prag, kad
// je letva poznata
func (s *EpisodeService) dopuniPragLetve(ctx context.Context, e *models.DefenseEpisode) {
	if st := s.letvaEpizode(ctx, e.StationID); st != nil {
		s.dopuniPrag(ctx, e, *st)
	}
}

// dopuniPrag upisuje na epizodu trenutak u kojem je vodostaj prešao prag
// pripremnog stanja, ako ga je već prešao. Otud se poslije vidi je li obrana
// proglašena unaprijed ili tek kad je voda već bila gore.
func (s *EpisodeService) dopuniPrag(ctx context.Context, e *models.DefenseEpisode, st models.Station) {
	if !st.Prep.IsUsable() {
		return
	}
	od, do := prozorPraga(e)
	s.dopuniPragUzKvar(ctx, e, st, s.kvar.Letve(ctx, &st, od, do))
}

// dopuniPragUzKvar računa trenutak prelaska praga uz već pročitano stanje
// kvara letve k i javlja jesu li se očitanja dala pročitati.
func (s *EpisodeService) dopuniPragUzKvar(ctx context.Context, e *models.DefenseEpisode, st models.Station, k KvarLetve) bool {
	od, do := prozorPraga(e)
	sve, err := s.readings.ListForGauges(ctx, []string{st.ID.String()}, nil, od, do)
	if err != nil {
		return false
	}
	e.ThresholdAt = prijelazPraga(ocitanjaZaPrag(sve, k), st, e.StartedAt)
	return true
}

// ocitanjaZaPrag izdvaja i po vremenu slaže očitanja koja smiju odrediti
// prijelaz praga: bez procjene, nepouzdanih i vrijednosti uređaja u kvaru.
func ocitanjaZaPrag(sve []models.Reading, k KvarLetve) []ocitanje {
	var niz []ocitanje
	for _, r := range sve {
		if r.VodostajZaStadij() && k.Dobro(r) {
			niz = append(niz, ocitanje{r.MeasuredAt, *r.LevelCm})
		}
	}
	sort.Slice(niz, func(i, j int) bool { return niz[i].at.Before(niz[j].at) })
	return niz
}

// najkraciPrekidVala je najkraći pad ispod praga nakon kojeg novi prijelaz
// počinje novi val. Voda oko praga titra za centimetar-dva, a dnevni rad
// elektrana na Dravi zna je na nekoliko sati spustiti ispod njega: to je i
// dalje isti val, a dva vala dijele dani.
const najkraciPrekidVala = 24 * time.Hour

// prijelazPraga nalazi trenutak u kojem je vodostaj prešao prag za ovu obranu:
// početak zadnjeg razdoblja iznad praga koje traje do proglašenja, a ako je
// voda pri proglašenju bila ispod praga — prvi prijelaz nakon njega. Pad kraći
// od najkraciPrekidVala razdoblje ne prekida, ni kad je proglašenje usred njega.
// Niz mora biti poredan po vremenu.
func prijelazPraga(niz []ocitanje, st models.Station, proglaseno time.Time) *time.Time {
	poslije := sort.Search(len(niz), func(i int) bool { return niz[i].at.After(proglaseno) })
	if pocetak := pocetakIznadPraga(niz[:poslije], st, proglaseno); pocetak != nil {
		return pocetak
	}
	for _, o := range niz[poslije:] {
		if presaoPrag(st, o.cm) {
			at := o.at
			return &at
		}
	}
	return nil
}

// pocetakIznadPraga vraća prvo očitanje razdoblja iznad praga koje traje do
// zadanog trenutka, ili nil kad je voda tada već dovoljno dugo ispod praga
func pocetakIznadPraga(niz []ocitanje, st models.Station, do time.Time) *time.Time {
	var pocetak, pad *time.Time // pad je prvo očitanje ispod praga nakon zadnjeg iznad
	for _, o := range niz {
		at := o.at
		if !presaoPrag(st, o.cm) {
			if pad == nil {
				pad = &at
			}
			continue
		}
		if pocetak == nil || prekidaVal(pad, at) {
			pocetak = &at
		}
		pad = nil
	}
	if prekidaVal(pad, do) {
		return nil
	}
	return pocetak
}

// prekidaVal javlja je li pad ispod praga do zadanog trenutka trajao dovoljno
// dugo da prekine val; bez pada (nil) nema ni prekida
func prekidaVal(pad *time.Time, do time.Time) bool {
	return pad != nil && do.Sub(*pad) >= najkraciPrekidVala
}

// presaoPrag javlja je li vodostaj na letvi u nekom stupnju obrane
func presaoPrag(st models.Station, cm int) bool {
	f := st.CalculateDefensePhase(cm)
	return f != models.PhaseNormal && f != models.PhaseUnknown
}

// prozorPraga je razdoblje u kojem se traži prijelaz praga: od 14 dana prije
// početka epizode do sada, a završenoj epizodi do njezina kraja
func prozorPraga(e *models.DefenseEpisode) (od, do time.Time) {
	od, do = e.StartedAt.Add(-14*24*time.Hour), time.Now()
	if e.EndedAt != nil {
		do = *e.EndedAt
	}
	return od, do
}

// Očitanje jedne letve svedeno na ono što epizoda treba
type ocitanje struct {
	at time.Time
	cm int
}
