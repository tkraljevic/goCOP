package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Obrazac koji se šalje s terena stigne i dvaput: osoba drugi put pritisne gumb
// jer odgovora nema, ili ga ponovno pošalje kad joj se vrati signal. Zato
// obrazac nosi jednokratnu oznaku, a zapis iz nje dobije svoju
// (models.ZapisIzObrasca). Isto poslano ponovno vodi na ono što je upisano.
// Kad je u ponovljenom slanju nešto drugo, ne upisuje se ništa, nego osoba bira:
// ispravlja li upisano ili upisuje novo.

// ErrObrazacVecUpisan: iz ovog obrasca već je upisano nešto drugo. Poruku
// slaže svaka vrsta zapisa (porukaError).
var ErrObrazacVecUpisan = errors.New("ovaj obrazac je već upisan")

// ProvediJednom provodi zahvat iz obrasca s oznakom z.Oznaka. Kad je isti
// zahvat iz tog obrasca već upisan, vraća njegove retke i vec, a ne upisuje
// ništa.
func (s *MtsService) ProvediJednom(ctx context.Context, u *models.User, perms *models.UserPermissions, z Zahvat) (redci []models.Promet, vec bool, err error) {
	if u == nil || z.Oznaka == "" {
		redci, err = s.Provedi(ctx, u, perms, z)
		return redci, false, err
	}
	// oznaka prvog retka nastaje iz svega upisanog, pa se zna je li ponovno poslano isto
	prviRedak := models.ZapisIzObrasca("zahvat-sadrzaj", u.ID.String(), fmt.Sprintf("%#v", z)).String()
	z.veza, z.prviRedak = models.ZapisIzObrasca("zahvat", u.ID.String(), z.Oznaka).String(), prviRedak
	if redci, err = s.vecProvedeno(ctx, z); err != nil || redci != nil {
		return redci, redci != nil, err
	}
	redci, greska := s.Provedi(ctx, u, perms, z)
	if greska == nil {
		return redci, false, nil
	}
	// isto slanje moglo je stići u isti čas: tada je zaliha već skinuta ili je
	// potez upisan između provjere i upisa
	if redci, err = s.vecProvedeno(ctx, z); err != nil || redci != nil {
		return redci, redci != nil, err
	}
	return nil, false, greska
}

// vecProvedeno vraća retke zahvata koji je iz istog obrasca već upisan, a
// prazno kad ga nema
func (s *MtsService) vecProvedeno(ctx context.Context, z Zahvat) ([]models.Promet, error) {
	redci, err := s.repo.ListPromet(ctx, repository.FiltarPrometa{VezaID: z.veza})
	if err != nil || len(redci) == 0 {
		return nil, err
	}
	if slices.ContainsFunc(redci, func(p models.Promet) bool { return p.ID == z.prviRedak }) {
		return redci, nil
	}
	kolicina := 0.0
	for _, p := range redci {
		kolicina = math.Max(kolicina, math.Abs(p.Kolicina))
	}
	return nil, porukaError{fmt.Sprintf("Ovaj obrazac je već upisan: %s, %s %s. Sad je u njemu nešto drugo, pa to nije upisano. Ako je to novi zahvat, provjeri podatke i ponovno pritisni „Upiši”.",
		models.PrometNaziv(redci[0].Vrsta), kolicinaTekst(kolicina), redci[0].Jedinica), ErrObrazacVecUpisan}
}

// spremiZahvat upisuje retke zahvata; zahvat iz obrasca s oznakom samo jednom.
// Svaki redak tada ima stalnu oznaku: isti obrazac upisan na dva računala
// poslije razmjene mora biti jedan zahvat.
func (s *MtsService) spremiZahvat(ctx context.Context, z Zahvat, redci []models.Promet) error {
	if z.prviRedak == "" {
		return s.repo.SavePromet(ctx, redci)
	}
	redci[0].ID = z.prviRedak
	for i := 1; i < len(redci); i++ {
		redci[i].ID = models.ZapisIzObrasca("zahvat-redak", z.prviRedak, strconv.Itoa(i)).String()
	}
	return s.repo.SavePrometJednom(ctx, z.veza, redci)
}

// CreateJednom upisuje novo očitanje iz obrasca s tom oznakom. Kad je isto
// očitanje iz tog obrasca već upisano, vraća vec, a ne upisuje ništa.
func (s *ReadingService) CreateJednom(ctx context.Context, perms *models.UserPermissions, rd *models.Reading, oznaka string) (vec bool, err error) {
	if perms == nil || oznaka == "" {
		return false, s.Create(ctx, perms, rd)
	}
	if err := s.pripremiNovo(ctx, perms, rd); err != nil {
		return false, err
	}
	rd.ID = models.ZapisIzObrasca("ocitanje", perms.User.ID.String(), oznaka)
	if err := s.repo.CreateJednom(ctx, rd); !errors.Is(err, repository.ErrObrazacUpisan) {
		return false, err
	}
	upisano, err := s.repo.Get(ctx, rd.ID)
	if err != nil {
		return false, err
	}
	if upisano == nil || !istoOcitanje(*upisano, *rd) {
		return false, porukaError{"Ovaj obrazac je već upisan" + opisOcitanja(upisano) + ". Sad je u njemu nešto drugo, pa to nije upisano. " +
			"Ako je to novo očitanje, ponovno pritisni „Spremi očitanje”. Ako ispravljaš upisano, otvori ga na stranici letve.", ErrObrazacVecUpisan}
	}
	return true, nil
}

// istoOcitanje uspoređuje ono što osoba upisuje; ostalo postavlja program
func istoOcitanje(a, b models.Reading) bool {
	return reflect.DeepEqual(upisanoOcitanje(a), upisanoOcitanje(b))
}

func upisanoOcitanje(rd models.Reading) models.Reading {
	return models.Reading{StationID: rd.StationID, StructureID: rd.StructureID, MeasuredAt: rd.MeasuredAt.UTC().Truncate(time.Second), Source: rd.Source,
		LevelCm: rd.LevelCm, Level2Cm: rd.Level2Cm, TempC: rd.TempC, FlowM3s: rd.FlowM3s, RainMm: rd.RainMm, Led: rd.Led, LedPosto: rd.LedPosto,
		TempNote: rd.TempNote, FlowMethod: rd.FlowMethod, FlowNote: rd.FlowNote, StructureState: rd.StructureState, Gate: rd.Gate, GatePct: rd.GatePct,
		AgHours1: rd.AgHours1, AgHours2: rd.AgHours2, AgHours3: rd.AgHours3, AgHoursDalje: rd.AgHoursDalje, Observer: rd.Observer, Note: rd.Note, VrstaBiljeske: rd.VrstaBiljeske}
}

// opisOcitanja je nastavak poruke koji kaže što je upisano
func opisOcitanja(rd *models.Reading) string {
	if rd == nil {
		return ""
	}
	opis := ": "
	if rd.LevelCm != nil {
		opis += fmt.Sprintf("%d cm, ", *rd.LevelCm)
	}
	return opis + rd.LocalTime().Format("2. 1. 2006. u 15:04")
}

// SpremiIzObrasca sprema nacrt kao Spremi, a novu prijavu iz obrasca s tom
// oznakom samo jednom. Kad je isto već spremljeno, vraća taj nacrt i vec. Novim
// fotografijama ga dopuni, a one koje već ima ne dodaje ponovno.
func (s *PrijavaService) SpremiIzObrasca(ctx context.Context, u *models.User, id, oznaka string, unos UnosPrijave, nove ...NovaFotografija) (p *models.PrijavaSTerena, vec bool, err error) {
	if u == nil || id == "" && oznaka == "" {
		p, err = s.Spremi(ctx, u, id, unos, nove...)
		return p, false, err
	}
	spremi := s.dopuniNacrt
	if id == "" {
		id, spremi = models.ZapisIzObrasca("prijava", u.ID.String(), oznaka).String(), s.novaIzObrasca
	}
	p, vec, err = spremi(ctx, u, id, unos, nove)
	if errors.Is(err, repository.ErrPrijavaIzmijenjena) || errors.Is(err, repository.ErrPrijavaObjavljena) {
		// isto slanje moglo je stići u isti čas i biti spremljeno prije ovoga; drukčije se i sad odbije
		p, vec, err = spremi(ctx, u, id, unos, nove)
	}
	return p, vec, err
}

// novaIzObrasca sprema novu prijavu pod oznakom iz obrasca, ili vraća onu koja
// je pod njom već spremljena
func (s *PrijavaService) novaIzObrasca(ctx context.Context, u *models.User, id string, unos UnosPrijave, nove []NovaFotografija) (*models.PrijavaSTerena, bool, error) {
	id, err := s.repo.OznakaIzObrasca(ctx, id)
	if err != nil {
		return nil, false, err
	}
	p, vec, err := s.vecSpremljena(ctx, id, unos, nove)
	if err != nil || p != nil {
		return p, vec, err
	}
	p, err = s.spremiNovu(ctx, u, id, unos, nove)
	return p, false, err
}

// spremiNovu sprema novu prijavu pod oznakom iz obrasca
func (s *PrijavaService) spremiNovu(ctx context.Context, u *models.User, id string, unos UnosPrijave, nove []NovaFotografija) (*models.PrijavaSTerena, error) {
	p, err := s.Nova(ctx, u)
	if err != nil {
		return nil, err
	}
	if err := upisiUnos(p, unos); err != nil {
		return nil, err
	}
	p.ID = id
	return p, s.spremiSFotografijama(ctx, p, nove)
}

// vecSpremljena vraća prijavu koja je iz istog obrasca već spremljena,
// dopunjenu novim fotografijama; prazno kad je nema
func (s *PrijavaService) vecSpremljena(ctx context.Context, id string, unos UnosPrijave, nove []NovaFotografija) (*models.PrijavaSTerena, bool, error) {
	p, err := s.repo.Get(ctx, id)
	if err != nil || p == nil {
		return nil, false, err
	}
	isto, err := istiTekst(*p, unos)
	if err != nil {
		return nil, false, err
	}
	nove = kojihNema(p.Slike, nove)
	if !isto || len(nove) > 0 && p.Status != models.PrijavaNacrt {
		return nil, false, porukaError{"Nacrt nije spremljen jer je iz ovog obrasca već spremljena prijava „" + p.Naslov + "”, a sad je u njemu nešto drugo. " +
			"Ako pišeš drugu prijavu, ponovno pritisni „Spremi nacrt”. Ako dopunjuješ prvu, otvori je među svojim prijavama.", ErrObrazacVecUpisan}
	}
	if len(nove) == 0 {
		return p, true, nil
	}
	return p, false, s.spremiSFotografijama(ctx, p, nove)
}

// istiTekst javlja piše li u obrascu isto što i na prijavi koja je iz njega
// spremljena. Mjesto kojeg u obrascu nema prijava je uzela s fotografije.
func istiTekst(p models.PrijavaSTerena, unos UnosPrijave) (bool, error) {
	sad := p
	if err := upisiUnos(&sad, unos); err != nil {
		return false, err
	}
	if unos.Latitude == nil && len(p.Slike) > 0 {
		sad.Latitude, sad.Longitude = p.Latitude, p.Longitude
	}
	return tekstPrijave(&sad) == tekstPrijave(&p), nil
}

// dopuniNacrt sprema postojeći nacrt iz obrasca. Kad su i tekst i poslane
// fotografije već na njemu, vraća vec, a ne sprema ništa.
func (s *PrijavaService) dopuniNacrt(ctx context.Context, u *models.User, id string, unos UnosPrijave, poslane []NovaFotografija) (*models.PrijavaSTerena, bool, error) {
	p, err := s.nacrtVlasnika(ctx, u, id)
	if err != nil {
		return nil, false, err
	}
	if unos.Latitude == nil && mjestoDodaloSlanje(p, unos.Zatekao) {
		unos.Latitude, unos.Longitude = p.Latitude, p.Longitude
	}
	spremljeno, nove := tekstPrijave(p), kojihNema(p.Slike, poslane)
	if err := upisiNaZatecen(p, unos); err != nil {
		return nil, false, err
	}
	if len(poslane) > 0 && len(nove) == 0 && tekstPrijave(p) == spremljeno {
		return p, true, nil
	}
	return p, false, s.spremiSFotografijama(ctx, p, nove)
}

// kojihNema su poslane fotografije kojih na prijavi još nema, svaka jednom
func kojihNema(slike []models.SlikaPrijave, poslane []NovaFotografija) []NovaFotografija {
	ima := map[string]bool{}
	for _, sl := range slike {
		ima[sl.Otisak] = true
	}
	var nove []NovaFotografija
	for _, f := range poslane {
		if !ima[f.opis.Otisak] {
			nove = append(nove, f)
		}
		ima[f.opis.Otisak] = true
	}
	return nove
}

// mjestoDodaloSlanje javlja da je nacrt mjesto uzeo s fotografije poslije nego
// što je obrazac otvoren. Obrazac ga tada nema, a osoba ga nije uklonila.
func mjestoDodaloSlanje(p *models.PrijavaSTerena, zatekao *time.Time) bool {
	return zatekao != nil && !zatekao.Equal(p.UpdatedAt) && p.ImaKoordinate() && slices.ContainsFunc(p.Slike, func(sl models.SlikaPrijave) bool {
		return sl.ImaPolozaj() && sl.Lat == *p.Latitude && sl.Lon == *p.Longitude
	})
}

// ZadajZadatakJednom zadaje zadatak iz obrasca s tom oznakom. Kad je isti
// zadatak iz tog obrasca već upisan, vraća njega i vec, a ne upisuje ništa.
func (s *VodocuvarService) ZadajZadatakJednom(ctx context.Context, perms *models.UserPermissions, u *models.User, vodocuvarID, tekst string, za time.Time, oznaka string) (*models.Zadatak, bool, error) {
	if u == nil || oznaka == "" {
		z, err := s.ZadajZadatak(ctx, perms, u, vodocuvarID, tekst, za)
		return z, false, err
	}
	z, err := s.pripremiZadatak(ctx, perms, u, vodocuvarID, tekst, za)
	if err != nil {
		return nil, false, err
	}
	z.ID = models.ZapisIzObrasca("zadatak", u.ID.String(), oznaka).String()
	if err := s.repo.SaveZadatakJednom(ctx, z); !errors.Is(err, repository.ErrObrazacUpisan) {
		return z, false, err
	}
	return s.vecZadanZadatak(ctx, z)
}

func (s *VodocuvarService) vecZadanZadatak(ctx context.Context, z *models.Zadatak) (*models.Zadatak, bool, error) {
	upisan, err := s.repo.GetZadatak(ctx, z.ID)
	if err != nil {
		return nil, false, err
	}
	if upisan == nil || !istiZadatak(*upisan, *z) {
		return nil, false, porukaError{"Ovaj obrazac je već upisan" + opisZadatka(upisan) + ". Sad je u njemu nešto drugo, pa to nije upisano. " +
			"Ako zadaješ novi zadatak, ponovno pritisni „Zadaj”.", ErrObrazacVecUpisan}
	}
	return upisan, true, nil
}

// istiZadatak uspoređuje ono što osoba upisuje u obrazac zadatka
func istiZadatak(a, b models.Zadatak) bool {
	return a.UserID == b.UserID && a.Tekst == b.Tekst && istiDanZadatka(a.Za, b.Za)
}

func istiDanZadatka(a, b time.Time) bool {
	if a.IsZero() || b.IsZero() {
		return a.IsZero() && b.IsZero()
	}
	return istiDan(a, b)
}

func opisZadatka(z *models.Zadatak) string {
	if z == nil {
		return ""
	}
	return ": „" + z.Tekst + "”"
}

// UpisiNaListJednom upisuje bilješku rukovoditelja iz obrasca s tom oznakom.
// Kad je ista bilješka iz tog obrasca već upisana na list, vraća list i vec,
// a ne upisuje ništa.
func (s *VodocuvarService) UpisiNaListJednom(ctx context.Context, perms *models.UserPermissions, u *models.User, vodocuvarID string, dan time.Time, listID, tekst, oznaka string) (*models.VodocuvarskiList, bool, error) {
	if u == nil || oznaka == "" {
		l, err := s.UpisiNaList(ctx, perms, u, vodocuvarID, dan, listID, tekst)
		return l, false, err
	}
	l, upis, err := s.pripremiUpis(ctx, perms, u, vodocuvarID, dan, listID, tekst)
	if err != nil {
		return nil, false, err
	}
	upis.Oznaka = models.ZapisIzObrasca("upis", u.ID.String(), oznaka).String()
	if err := s.repo.SaveUpisJednom(ctx, l, upis); !errors.Is(err, repository.ErrObrazacUpisan) {
		return l, false, err
	}
	return s.vecUpisanaBiljeska(ctx, l.ID, upis)
}

func (s *VodocuvarService) vecUpisanaBiljeska(ctx context.Context, listID string, upis models.UpisRukovoditelja) (*models.VodocuvarskiList, bool, error) {
	l, err := s.repo.Get(ctx, listID)
	if err != nil {
		return nil, false, err
	}
	postojeci := nadjiUpis(l, upis.Oznaka)
	if postojeci == nil || postojeci.Tekst != upis.Tekst {
		return nil, false, porukaError{"Ovaj obrazac je već upisan" + opisUpisa(postojeci) + ". Sad je u njemu nešto drugo, pa to nije upisano. " +
			"Ako upisuješ novu bilješku, ponovno pritisni „Upiši”.", ErrObrazacVecUpisan}
	}
	return l, true, nil
}

func nadjiUpis(l *models.VodocuvarskiList, oznaka string) *models.UpisRukovoditelja {
	if l == nil {
		return nil
	}
	for i := range l.Upisi {
		if l.Upisi[i].Oznaka == oznaka {
			return &l.Upisi[i]
		}
	}
	return nil
}

func opisUpisa(u *models.UpisRukovoditelja) string {
	if u == nil {
		return ""
	}
	return ": „" + u.Tekst + "”"
}
