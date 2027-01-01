package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/weather"
)

// Vodočuvarski dnevnik: dnevni list po vodočuvaru, kao papirna knjiga.
// Vodočuvar ga piše i potpisuje (preda), rukovoditelj branjenog područja
// ili nadređeni na sektoru ga ovjerava, a parafirati ga mogu ovlaštenici i
// uprava, te rukovoditelj dionice kad se list tiče njegove dionice
// (knjiga_ovlasti.go).

type VodocuvarService struct {
	repo    *repository.VodocuvarRepository
	users   *UserService
	org     *repository.OrgRepository
	weather *weather.Client
	cvor    string
	// radnoVrijeme daje redovno radno vrijeme organizacije (postavka
	// obračuna, zadano 07:30–15:30) za novi list
	radnoVrijeme func(ctx context.Context) (od, do string)
	// prijeUpisaPredaje se, kad je zadan, poziva između čitanja evidencije
	// zadataka i upisa predaje; testovi njime predaju drugi list u
	// međuvremenu, kao druga kartica
	prijeUpisaPredaje func(ctx context.Context)
	// prijeSpremanja se, kad je zadan, poziva između čitanja lista i upisa
	// koji nije predaja (nacrt, upis rukovoditelja); testovi njime predaju
	// list u međuvremenu, kao druga kartica
	prijeSpremanja func(ctx context.Context)
	// prijeBrisanja se, kad je zadan, poziva između čitanja lista i
	// brisanja; testovi njime predaju ili brišu list u međuvremenu, kao
	// druga kartica
	prijeBrisanja func(ctx context.Context)
	// stanjaObrane su stanja obrane dionica sektora iz ovjerenih akata
	// (AktService.StanjaSektora): rukovoditelj dionice zadaje zadatke samo
	// dok na njegovoj dionici traje obrana. Bez njega (nil) obrana se ne
	// pretpostavlja.
	stanjaObrane func(ctx context.Context, sektor string, t time.Time) (map[string]models.StanjeObrane, error)
	// sakrivenDnevnik javlja je li administrator osobi sakrio dnevnik
	// (SetSakrivenDnevnik); nil kad se to ne provjerava
	sakrivenDnevnik func(ctx context.Context, userID string) bool
	// dionice je registar dionica: rukovoditelj dionice bez upisanih
	// dionica vodi sve dionice područja (knjiga_ovlasti.go). Bez njega
	// (nil) takvom rukovoditelju obrana se ne gleda ni na jednoj.
	dionice *repository.SectionRepository
	// objekti je registar objekata: prijava pokazuje na dionice objekta koji
	// navodi (knjiga_ovlasti.go). Bez njega (nil) objekt prijave ne pokazuje
	// ni na jednu dionicu.
	objekti *repository.StructureRepository
	// sad je sat po kojem se zna je li dan lista počeo; nil je time.Now
	sad func() time.Time
}

// SetRadnoVrijeme daje servisu izvor redovnog radnog vremena
func (s *VodocuvarService) SetRadnoVrijeme(f func(ctx context.Context) (od, do string)) {
	s.radnoVrijeme = f
}

func NewVodocuvarService(repo *repository.VodocuvarRepository, users *UserService, cvor string) *VodocuvarService {
	return &VodocuvarService{repo: repo, users: users, weather: &weather.Client{}, cvor: cvor}
}

// SetWeather daje servisu klijent za vremenske prilike (za testove drugi)
func (s *VodocuvarService) SetWeather(c *weather.Client) { s.weather = c }

// ErrNijeVodocuvar: osoba nema zaduženje vodočuvara pa nema ni dnevnik
var ErrNijeVodocuvar = errors.New("vodočuvarski dnevnik vodi tko ima zaduženje vodočuvara; strojari i rukovatelji imaju svoje dnevnike")

// terenskaDuznost je zaduženje vodočuvara po kojem osoba vodi dnevnik:
// sektor i područje. Strojari i rukovatelji imaju svoje dnevnike.
func terenskaDuznost(u *models.User) *models.Duty {
	var prva *models.Duty
	for i := range u.Duties {
		d := &u.Duties[i]
		if !d.IsActive || d.Role != models.RoleWaterGuard {
			continue
		}
		if d.IsPrimary {
			return d
		}
		if prva == nil {
			prva = d
		}
	}
	return prva
}

// VodiDnevnik javlja vodi li osoba vodočuvarski dnevnik
func VodiDnevnik(u *models.User) bool { return u != nil && terenskaDuznost(u) != nil }

// SmijeOvjeriti javlja smije li osoba ovjeriti list (Odluke (30. 10.
// 2026.), 8): rukovoditelj branjenog područja ili zamjenik; rukovoditelj
// sektora i zamjenici te glavni rukovoditelj i zamjenici, umjesto
// rukovoditelja područja (OvjeravaUmjesto); tko je vodočuvaru zadao
// zadatak koji stoji na listu; i globalni administrator, zasad kao rezerva.
// Uprava COP-a i centra po dužnosti ne ovjerava. Nitko ne ovjerava svoj
// list, ni globalni administrator ni onaj tko uz dužnost vodočuvara ima i
// dužnost koja ovjerava.
func (s *VodocuvarService) SmijeOvjeriti(perms *models.UserPermissions, l *models.VodocuvarskiList) bool {
	if perms == nil || l == nil || perms.User.ID.String() == l.UserID {
		return false
	}
	return globalniAdministrator(perms) || najvisaOvjera(perms, l) != neOvjerava || s.zadaoZadatak(context.Background(), perms, l)
}

// globalniAdministrator: račun je globalni administrator ili ima valjanu
// dužnost globalnog administratora. Uprava organizacije i centra ima ista
// prava upravljanja, ali po dužnosti ne ovjerava list.
func globalniAdministrator(perms *models.UserPermissions) bool {
	if perms.User.IsGlobalAdmin {
		return true
	}
	for _, d := range models.VazecaZaduzenja(perms.User.Duties, time.Now()) {
		if d.Role == models.RoleGlobalAdmin {
			return true
		}
	}
	return false
}

// OvjeravaUmjesto javlja ovjerava li osoba list umjesto rukovoditelja
// branjenog područja: smije ga ovjeriti, ali nije rukovoditelj ni zamjenik
// tog područja niti je zadala zadatak na listu, a na području ima važećeg
// rukovoditelja ili zamjenika. Program je tada prije ovjere pita potvrdu.
func (s *VodocuvarService) OvjeravaUmjesto(ctx context.Context, perms *models.UserPermissions, l *models.VodocuvarskiList) bool {
	if !s.SmijeOvjeriti(perms, l) || najvisaOvjera(perms, l) == ovjeravaPodrucje || s.zadaoZadatak(ctx, perms, l) {
		return false
	}
	return s.imaRukovoditeljaPodrucja(l)
}

// ErrOvjeraUmjesto: ovjera umjesto rukovoditelja branjenog područja nije
// potvrđena
var ErrOvjeraUmjesto = errors.New("list nije ovjeren: to branjeno područje ima rukovoditelja ili zamjenika. Ako list ovjeravaš umjesto njih, označi to uz gumb Ovjeri list i pokušaj ponovno")

// provjeriOvjeritelja: osoba smije ovjeriti list, a kad ovjerava umjesto
// rukovoditelja branjenog područja, to je i potvrdila
func (s *VodocuvarService) provjeriOvjeritelja(ctx context.Context, perms *models.UserPermissions, l *models.VodocuvarskiList, umjesto bool) error {
	if !s.SmijeOvjeriti(perms, l) {
		return ErrUnauthorized
	}
	if !umjesto && s.OvjeravaUmjesto(ctx, perms, l) {
		return ErrOvjeraUmjesto
	}
	return nil
}

// Razine ovjere po dužnosti
const (
	neOvjerava       = iota
	ovjeravaUmjesto  // uprava sektora i glavni rukovoditelj: umjesto rukovoditelja područja
	ovjeravaPodrucje // rukovoditelj branjenog područja i zamjenik
)

// najvisaOvjera je najviša razina ovjere koju osobi daje ijedna valjana
// dužnost za taj list
func najvisaOvjera(perms *models.UserPermissions, l *models.VodocuvarskiList) int {
	najvisa, sad := neOvjerava, time.Now()
	for _, d := range perms.User.Duties {
		if r := ovjeraDuznosti(d, l); d.CitaVodocuvarskiDnevnik(sad) && r > najvisa {
			najvisa = r
		}
	}
	return najvisa
}

// ovjeraDuznosti: rukovoditelj branjenog područja i zamjenik ovjeravaju
// listove svog područja; rukovoditelj sektora i svi njegovi zamjenici
// listove svog sektora, a glavni rukovoditelj i zamjenik svaki, oboje
// umjesto rukovoditelja područja. Svi zamjenici imaju ista prava kao
// rukovoditelj kojeg zamjenjuju.
func ovjeraDuznosti(d models.Duty, l *models.VodocuvarskiList) int {
	switch d.Role {
	case models.RoleAreaLeader, models.RoleAreaDeputy:
		if duznostNaPodrucju(d, l) {
			return ovjeravaPodrucje
		}
	case models.RoleSectorLeader, models.RoleSectorDeputy, models.RoleSectorMainDeputy, models.RoleSectorAreaDeputy:
		if duznostUSektoruLista(d, l) || duznostNaPodrucju(d, l) {
			return ovjeravaUmjesto
		}
	case models.RoleNationalLeader, models.RoleNationalDeputy:
		return ovjeravaUmjesto
	}
	return neOvjerava
}

func duznostNaPodrucju(d models.Duty, l *models.VodocuvarskiList) bool {
	return d.AreaID != nil && *d.AreaID == l.AreaID
}

func duznostUSektoruLista(d models.Duty, l *models.VodocuvarskiList) bool {
	return d.SectorID != nil && *d.SectorID == l.Sektor
}

// zadaoZadatak javlja je li osoba, s valjanom dužnošću koja čita dnevnik,
// vodočuvaru zadala zadatak koji stoji na listu
func (s *VodocuvarService) zadaoZadatak(ctx context.Context, perms *models.UserPermissions, l *models.VodocuvarskiList) bool {
	if len(l.Zadaci) == 0 || !imaDuznostKnjige(perms) {
		return false
	}
	id := perms.User.ID.String()
	for _, zl := range l.Zadaci {
		if z, err := s.repo.GetZadatak(ctx, zl.ID); err == nil && z != nil && z.ZadaoID == id {
			return true
		}
	}
	return false
}

// imaDuznostKnjige: osoba sada ima valjanu dužnost koja čita dnevnik
func imaDuznostKnjige(perms *models.UserPermissions) bool {
	sad := time.Now()
	for _, d := range perms.User.Duties {
		if d.CitaVodocuvarskiDnevnik(sad) {
			return true
		}
	}
	return false
}

// imaRukovoditeljaPodrucja javlja ima li branjeno područje lista važećeg
// rukovoditelja ili zamjenika, osim vodočuvara tog lista. Kad se to ne da
// pročitati, gleda se da ima, pa program pita potvrdu.
func (s *VodocuvarService) imaRukovoditeljaPodrucja(l *models.VodocuvarskiList) bool {
	if s.users == nil {
		return false
	}
	for _, uloga := range []models.Role{models.RoleAreaLeader, models.RoleAreaDeputy} {
		osobe, err := s.users.ListUsers("", l.AreaID, string(uloga), "", "")
		if err != nil {
			return true
		}
		if imaVazecuUlogu(osobe, uloga, l) {
			return true
		}
	}
	return false
}

// imaVazecuUlogu: netko od osoba, a nije vodočuvar lista, ima aktivan račun
// i valjanu dužnost uloge na području lista
func imaVazecuUlogu(osobe []models.User, uloga models.Role, l *models.VodocuvarskiList) bool {
	sad := time.Now()
	for _, u := range osobe {
		if !u.IsActive || u.ID.String() == l.UserID {
			continue
		}
		for _, d := range u.Duties {
			if d.Role == uloga && duznostNaPodrucju(d, l) && d.CitaVodocuvarskiDnevnik(sad) {
				return true
			}
		}
	}
	return false
}

// upravaKnjige javlja vodi li osoba tuđi list kao uprava: čita ga,
// parafira, upisuje bilješke i rješava prijave s terena. To je globalni
// administrator i dužnost koja upravlja knjigom (upravljaKnjigom); vlastiti
// list nitko ne vodi kao uprava. Ovjera je zasebno pravilo (SmijeOvjeriti).
func upravaKnjige(perms *models.UserPermissions, l *models.VodocuvarskiList) bool {
	if perms == nil || l == nil || perms.User.ID.String() == l.UserID {
		return false
	}
	if perms.IsGlobalAdmin {
		return true
	}
	sad := time.Now()
	for _, d := range perms.User.Duties {
		if d.CitaVodocuvarskiDnevnik(sad) && upravljaKnjigom(d, l) {
			return true
		}
	}
	return false
}

// upravljaKnjigom javlja upravlja li dužnost knjigom vodočuvara: uprava
// organizacije i centra svakom, uprava sektora i COP-a knjigama svog
// sektora, rukovoditelj područja i zamjenici knjigama svog područja
func upravljaKnjigom(d models.Duty, l *models.VodocuvarskiList) bool {
	switch d.Role {
	case models.RoleNationalLeader, models.RoleNationalDeputy, models.RoleMainCenterLeader, models.RoleMainCenterDeputy:
		return true
	case models.RoleSectorLeader, models.RoleSectorDeputy, models.RoleSectorMainDeputy, models.RoleCopLeader, models.RoleCopDeputy:
		return d.SectorID != nil && *d.SectorID == l.Sektor
	case models.RoleSectorAreaDeputy, models.RoleAreaLeader, models.RoleAreaDeputy:
		return d.AreaID != nil && *d.AreaID == l.AreaID
	}
	return false
}

// SmijeParafirati javlja smije li osoba parafirati predani list: tko ga
// ovjerava, uprava i ovlaštenici u dosegu, a rukovoditelj dionice samo list
// vezan uz njegovu dionicu; dežurni operater ne parafira (knjiga_ovlasti.go).
// Tko ne smije čitati dnevnik (gost, preglednik, istekla dužnost), ne
// parafira, ne upisuje i ne zadaje zadatke. Pravo se gleda po dužnosti:
// valjana dužnost na drugom području ne otvara list područja na kojem je
// osoba gost ili joj je dužnost istekla.
func (s *VodocuvarService) SmijeParafirati(perms *models.UserPermissions, l *models.VodocuvarskiList) bool {
	return s.smijeRadnju(context.Background(), perms, l, nil, radnjaParafa)
}

// SmijeUpisati javlja smije li osoba upisati bilješku na list vodočuvara
// (knjiga_ovlasti.go)
func (s *VodocuvarService) SmijeUpisati(perms *models.UserPermissions, l *models.VodocuvarskiList) bool {
	return s.smijeRadnju(context.Background(), perms, l, nil, radnjaBiljeska)
}

// SmijeVidjeti javlja smije li osoba čitati list.
//
// Dnevnik je vodočuvarev: čita ga on, oni koji ga ovjeravaju i parafiraju,
// rukovoditelji dionica i dežurni operater u dosegu, i administracija. Pravo
// pisanja na području NE otvara tuđi dnevnik — inače bi svaki vodočuvar
// vidio dnevnike kolega s istog područja, a za to nema potrebe ni osnove.
func (s *VodocuvarService) SmijeVidjeti(perms *models.UserPermissions, l *models.VodocuvarskiList) bool {
	return s.cita(context.Background(), perms, l, nil, nil)
}

// Pripremi vraća list vodočuvara za dan: postojeći, ili novi popunjen onim
// što program zna (radno vrijeme, vremenske prilike, očitanja, zadaci).
// List za dan dalje od 30 dana unaprijed ne otvara se, a ni nov list za dan
// koji je prošao (ErrProsliDan). Kome je zaduženje vodočuvara prestalo, otvara
// samo stare nepredane listove (ErrSamoStariListovi).
func (s *VodocuvarService) Pripremi(ctx context.Context, u *models.User, dan time.Time) (*models.VodocuvarskiList, error) {
	if err := provjeriDanLista(dan, s.sada()); err != nil {
		return nil, err
	}
	if err := s.provjeriStari(ctx, u, dan); err != nil {
		return nil, err
	}
	return s.pripremiZa(ctx, u, dan)
}

func (s *VodocuvarService) pripremiZa(ctx context.Context, u *models.User, dan time.Time) (*models.VodocuvarskiList, error) {
	if u == nil {
		return nil, ErrUnauthorized
	}
	d := terenskaDuznost(u)
	if d == nil {
		return s.nacrtIzVremenaDuznosti(ctx, u, dan)
	}
	// list za dan koji je prošao više se ne otvara (Odluke (8. 10. 2026.), pitanje 6)
	if l, err := s.postojeciZaDan(ctx, u.ID.String(), dan); err != nil || l != nil {
		if l != nil {
			s.osvjeziOcitanja(ctx, l)
		}
		return l, err
	}
	return s.noviList(ctx, u, d, dan)
}

// nacrtIzVremenaDuznosti je nepredan list osobe bez zaduženja vodočuvara
// (isteklo je, opozvano, ili je osoba otišla iz službe) za dan kad joj je
// zaduženje vrijedilo: takav list ona i dalje dopunjuje i predaje, da ne
// ostane nepredan. Nov list bez zaduženja se ne otvara, a ni list za dan
// nakon prestanka zaduženja ili predan list: tada ErrNijeVodocuvar.
func (s *VodocuvarService) nacrtIzVremenaDuznosti(ctx context.Context, u *models.User, dan time.Time) (*models.VodocuvarskiList, error) {
	l, err := s.repo.ZaDan(ctx, u.ID.String(), dan)
	if err != nil {
		return nil, err
	}
	if l == nil || l.Zakljucen() || !s.bioVodocuvarNaDan(u, l.Datum) {
		return nil, ErrNijeVodocuvar
	}
	s.osvjeziOcitanja(ctx, l)
	return l, nil
}

// bioVodocuvarNaDan javlja je li osoba imala zaduženje vodočuvara koje je
// vrijedilo na dan, po povijesti zaduženja (models.ZaduzenjaUDanu); bez
// izvora povijesti ili uz grešku čitanja nije
func (s *VodocuvarService) bioVodocuvarNaDan(u *models.User, dan time.Time) bool {
	if s.users == nil {
		return false
	}
	povijest, err := s.users.PovijestZaduzenja(u.ID)
	return err == nil && vodocuvarNaDan(povijest, dan)
}

// vodocuvarNaDan javlja je li po povijesti zaduženja osoba na dan bila vodočuvar
func vodocuvarNaDan(povijest []models.VerzijaZaduzenja, dan time.Time) bool {
	for _, d := range models.ZaduzenjaUDanu(povijest, dan) {
		if d.Role == models.RoleWaterGuard {
			return true
		}
	}
	return false
}

// osvjeziOcitanja upisuje na nacrt vodostaje koje je vodočuvar očitao od
// otvaranja lista, pa ih vidi prije predaje. Predan i prenesen list ostaju
// kakvi jesu, a kad se očitanja ne mogu pročitati, ostaje zatečeni popis.
func (s *VodocuvarService) osvjeziOcitanja(ctx context.Context, l *models.VodocuvarskiList) {
	if l.Predan() || l.Rekonstrukcija {
		return
	}
	s.upisiOcitanja(ctx, l, l.Datum)
}

// upisiOcitanja upisuje na list vodostaje koje je vodočuvar očitao tog
// dana. Kad se očitanja ne mogu pročitati, na listu ostaje zatečeni popis.
func (s *VodocuvarService) upisiOcitanja(ctx context.Context, l *models.VodocuvarskiList, dan time.Time) {
	if o, err := s.ocitanjaDana(ctx, l.UserID, dan); err == nil {
		l.Ocitanja = o
	}
}

// noviList slaže nov list vodočuvara u za dan, iz njegove terenske dužnosti
// d: radno vrijeme, prilike, očitanja i otvoreni zadaci
func (s *VodocuvarService) noviList(ctx context.Context, u *models.User, d *models.Duty, dan time.Time) (*models.VodocuvarskiList, error) {
	l, err := s.noviListBezPrilika(ctx, u, d, dan)
	if err != nil {
		return nil, err
	}
	l.Prilike = s.prilike(ctx, l)
	return l, nil
}

// noviListBezPrilika je noviList bez vremenskih prilika, koje se dohvaćaju s
// interneta
func (s *VodocuvarService) noviListBezPrilika(ctx context.Context, u *models.User, d *models.Duty, dan time.Time) (*models.VodocuvarskiList, error) {
	l := &models.VodocuvarskiList{UserID: u.ID.String(), Ime: u.FullName, Datum: dan, Od: "07:30", Do: "15:30", Cvor: s.cvor}
	if s.radnoVrijeme != nil {
		if od, do := s.radnoVrijeme(ctx); od != "" && do != "" {
			l.Od, l.Do = od, do
		}
	}
	if d.SectorID != nil {
		l.Sektor = *d.SectorID
	}
	if d.AreaID != nil {
		l.AreaID = *d.AreaID
	}
	l.Ocitanja = s.ocitanja(ctx, u.ID.String(), dan)
	zadaci, err := s.zadaciNaListu(ctx, u.ID.String(), dan, nil)
	if err != nil {
		return nil, err
	}
	l.Zadaci = zadaci
	return l, nil
}

// zadaciNaListu slaže otvorene zadatke do tog dana kako stoje na listu,
// zadržavajući stanje koje je vodočuvar već označio na tom listu. Kad se
// otvoreni zadaci ne mogu pročitati, vraća grešku: list samo s ranije
// upisanim zadacima izostavio bi nove bez traga.
func (s *VodocuvarService) zadaciNaListu(ctx context.Context, userID string, dan time.Time, postojeci []models.ZadatakNaListu) ([]models.ZadatakNaListu, error) {
	otvoreni, err := s.repo.OtvoreniZadaci(ctx, userID, dan)
	if err != nil {
		return nil, fmt.Errorf("otvoreni zadaci: %w", err)
	}
	stanje := map[string]models.ZadatakNaListu{}
	for _, z := range postojeci {
		stanje[z.ID] = z
	}
	var out []models.ZadatakNaListu
	vidjen := map[string]bool{}
	for _, z := range otvoreni {
		vidjen[z.ID] = true
		if st, ok := stanje[z.ID]; ok {
			out = append(out, st)
			continue
		}
		out = append(out, models.ZadatakNaListu{ID: z.ID, Tekst: z.Tekst, Zadao: z.Zadao, ZadanoAt: z.ZadanoAt, Status: models.ZadatakOtvoren})
	}
	// zadaci zaključeni na ovom listu ostaju na njemu iako više nisu otvoreni
	for _, z := range postojeci {
		if z.Status != models.ZadatakOtvoren && !vidjen[z.ID] {
			out = append(out, z)
		}
	}
	return out, nil
}

// prilike dohvaća vremenske prilike za područje s Open-Meteo; bez interneta
// ili koordinata ostaje prazno
func (s *VodocuvarService) prilike(ctx context.Context, l *models.VodocuvarskiList) string {
	if s.weather == nil || s.org == nil || l.AreaID == 0 {
		return ""
	}
	area, err := s.org.GetArea(ctx, l.AreaID)
	if err != nil || area == nil || !area.ImaKoordinate() {
		return ""
	}
	wctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	d, err := s.weather.Fetch(wctx, area.Latitude, area.Longitude, l.Datum, 12)
	if err != nil || d == nil {
		return ""
	}
	return tekstPrilika(d)
}

// tekstPrilika je redak prilika na dnevnom listu. Temperatura stoji i kad je
// nula, a oborina ispod milimetra ima decimalu, da ne piše „0 mm”.
func tekstPrilika(d *weather.Day) string {
	t := fmt.Sprintf("%s, %d °C", d.Description, int(math.Round(d.Temperature)))
	switch {
	case d.Precipitation >= 1:
		t += fmt.Sprintf(", oborina %.0f mm", d.Precipitation)
	case d.Precipitation > 0:
		t += ", oborina " + strings.Replace(fmt.Sprintf("%.1f mm", d.Precipitation), ".", ",", 1)
	}
	return strings.TrimPrefix(t, ", ")
}

// SetOrg daje servisu registar organizacije, za koordinate područja
func (s *VodocuvarService) SetOrg(o *repository.OrgRepository) { s.org = o }

// ocitanja slaže tekst vodostaja koje je vodočuvar očitao tog dana
func (s *VodocuvarService) ocitanja(ctx context.Context, userID string, dan time.Time) string {
	if t, err := s.ocitanjaDana(ctx, userID, dan); err == nil {
		return t
	}
	return ""
}

// ocitanjaDana je ocitanja koji javlja i grešku čitanja
func (s *VodocuvarService) ocitanjaDana(ctx context.Context, userID string, dan time.Time) (string, error) {
	o, err := s.repo.OcitanjaDana(ctx, userID, dan)
	if err != nil || len(o) == 0 {
		return "", err
	}
	var b strings.Builder
	for _, x := range o {
		if x.Vodostaj == nil {
			continue
		}
		fmt.Fprintf(&b, "%s: %s (%s)\n", x.Postaja, vodostajiObjekta(x), x.Kad.In(models.Zagreb).Format("15:04"))
	}
	return strings.TrimSpace(b.String()), nil
}

// vodostajiObjekta: letva ima jedan vodostaj, ustava uzvodni i nizvodni, a
// crpna stanica kanal i vanjsku stranu
func vodostajiObjekta(x repository.OcitanjeDana) string {
	if x.Vodostaj2 == nil {
		return models.VodostajSPredznakom(*x.Vodostaj, x.Kota)
	}
	prvi, drugi := "uzvodno", "nizvodno"
	if x.Vrsta == models.StructureKindPumpingStation {
		prvi, drugi = "kanal", "vanjska strana"
	}
	return prvi + " " + models.VodostajSPredznakom(*x.Vodostaj, x.Kota) + ", " + drugi + " " + models.VodostajSPredznakom(*x.Vodostaj2, x.Kota2)
}

// UnosLista je ono što vodočuvar upiše
type UnosLista struct {
	Od, Do, Prilike, Naredbe, Opis, Zapazanja string
	Zadaci                                    map[string]UnosZadatka // po ID-u zadatka
	// Otvoreno je kad je vodočuvar otvorio obrazac lista, kako ga je web
	// potvrdio potpisom; nula kad ga nema. Obrazac otvoren prije ponoći
	// sprema se na svoj dan i poslije nje (PripremiOtvoren).
	Otvoreno time.Time
	// Zatekao je models.VodocuvarskiList.ZatekaoNapisano; nil kad se ne zna
	Zatekao *time.Time
}

// UnosZadatka je kako je vodočuvar označio zadatak na listu
type UnosZadatka struct {
	Status    string // OTVOREN (prenosi se), OBAVLJEN, ODBACEN
	Obavljeno string
}

// oznaciZadatke prenosi na zadatke lista stanje s obrasca. Obrazac nudi
// samo otvoren, obavljen i odbačen; drugo stanje je greška unosa, a ne
// otvoren zadatak.
func oznaciZadatke(zadaci []models.ZadatakNaListu, unos map[string]UnosZadatka) error {
	for i := range zadaci {
		z := &zadaci[i]
		un, ok := unos[z.ID]
		if !ok {
			continue
		}
		obavljeno := strings.TrimSpace(un.Obavljeno)
		switch un.Status {
		case models.ZadatakObavljen, models.ZadatakOdbacen:
			if obavljeno == "" {
				return fmt.Errorf("uz zadatak „%s” upiši što je napravljeno ili zašto nije", z.Tekst)
			}
		case models.ZadatakOtvoren:
		default:
			return fmt.Errorf("nepoznato stanje zadatka „%s”: označi je li obavljen, prenosi li se ili ne", z.Tekst)
		}
		z.Status, z.Obavljeno = un.Status, obavljeno
	}
	return nil
}

// Spremi upisuje list vodočuvara; predan list više se ne mijenja
// provjeriPredaju: list se predaje tek kad mu je dan počeo, predaja traži
// opis rada, a neobavljeni zadatak ostaje upisan na listu s obrazloženjem
func provjeriPredaju(l *models.VodocuvarskiList, sad time.Time) error {
	if err := provjeriPocetakDana(l.Datum, sad); err != nil {
		return err
	}
	if l.Opis == "" {
		return fmt.Errorf("prije predaje upiši opis radnih aktivnosti")
	}
	for _, z := range l.Zadaci {
		if z.Status == models.ZadatakOtvoren && strings.TrimSpace(z.Obavljeno) == "" {
			return fmt.Errorf("zadatak „%s” nije obavljen: prije predaje obrazloži zašto (prenosi se na sljedeći list)", z.Tekst)
		}
	}
	return nil
}

func (s *VodocuvarService) Spremi(ctx context.Context, u *models.User, dan time.Time, unos UnosLista, predaj bool) (*models.VodocuvarskiList, error) {
	l, _, err := s.SpremiSPorukom(ctx, u, dan, unos, predaj)
	return l, err
}

// SpremiSPorukom je Spremi koji uz list vraća i napomenu za poruku
// vodočuvaru: pri predaji javlja zadatke koje je u evidenciji već zaključio
// drugi list
func (s *VodocuvarService) SpremiSPorukom(ctx context.Context, u *models.User, dan time.Time, unos UnosLista, predaj bool) (*models.VodocuvarskiList, string, error) {
	l, err := s.PripremiOtvoren(ctx, u, dan, unos.Otvoreno)
	if err != nil {
		return nil, "", err
	}
	if l.Rekonstrukcija {
		return nil, "", fmt.Errorf("list za %s prenesen je iz starog programa, pa se ovdje ne mijenja. Ako taj dan trebaš voditi u goCOP-u, javi se rukovoditelju ili administratoru", l.Datum.In(models.Zagreb).Format("02.01.2006."))
	}
	if l.Predan() {
		return nil, "", vecPredan(l, unos, predaj)
	}
	if err := s.provjeriKnjigu(dan, "list nije spremljen"); err != nil {
		return nil, "", err
	}
	if l.Od, l.Do, err = radnoVrijeme(unos); err != nil {
		return nil, "", err
	}
	l.Prilike, l.Naredbe, l.Opis, l.Zapazanja = strings.TrimSpace(unos.Prilike), strings.TrimSpace(unos.Naredbe), strings.TrimSpace(unos.Opis), strings.TrimSpace(unos.Zapazanja)
	// zadaci: stanje s obrasca
	if l.Zadaci, err = s.zadaciNaListu(ctx, u.ID.String(), dan, l.Zadaci); err != nil {
		return nil, "", err
	}
	if err := oznaciZadatke(l.Zadaci, unos.Zadaci); err != nil {
		return nil, "", err
	}
	// vodočuvarov upis: nacrt s drugog čvora bez njega ne prepisuje ovaj tekst
	l.NapisanoAt, l.ZatekaoNapisano = vrijemeUpisa(l.NapisanoAt, time.Now(), ledger.Sada()), unos.Zatekao
	// svaki list nosi redni broj od prvog spremanja, kao stranica u knjizi;
	// nacrt za budući dan broj dobiva tek kad njegov dan počne
	if err := s.dodijeliBroj(ctx, l); err != nil {
		return nil, "", err
	}
	if predaj {
		return s.predaj(ctx, l, dan)
	}
	if err := s.spremi(ctx, l); err != nil {
		return nil, "", err
	}
	return l, "", nil
}

// vrijemeUpisa je vrijeme vodočuvarova upisa: sada, a kad je prethodni upis
// istog nacrta spremljen dok je sat bio naprijed, milisekundu iza njega.
// Inače bi pri slaganju lista vrijedio stariji tekst. Upis više od dana
// (ledger.NajviseIzaPrethodne) ispred vremena knjige ne vuče novi za sobom:
// takav je ispravak na popisu ispravaka koji se ne vide. Računa se od vremena
// knjige (ledger.Sada), a ne od sata: dok se program nakon ispravka sata
// ponovno ne pokrene, knjiga i ispravku daje oznaku iza prethodnog upisa, pa
// ga na tom popisu nema.
func vrijemeUpisa(prethodni *time.Time, sada, knjiga time.Time) *time.Time {
	if prethodni != nil && !prethodni.Before(sada) && !prethodni.After(knjiga.Add(ledger.NajviseIzaPrethodne)) {
		sada = prethodni.Add(time.Millisecond)
	}
	return &sada
}

// PripremiOtvoren je Pripremi za obrazac otvoren u trenutku otvoreno, pri
// spremanju i kad se obrazac ponovno otvori. List za dan koji je
// prošao, a nema ga, otvara se samo kad je obrazac otvoren na taj dan: tko
// ga je otvorio prije ponoći, a spremio poslije nje, list jest otvorio na
// njegov dan, pa se upisano ne gubi (Odluke (11. 10. 2026.)). Broj dobiva
// kao svaki list kojemu je dan počeo. Isto vrijedi i na Staru godinu: list je
// otvoren u staroj godini, pa se sprema u njezinu knjigu dok ona nije
// zaključena (Odluke (23. 12. 2026.)); poslije roka ga odbija provjeriKnjigu.
func (s *VodocuvarService) PripremiOtvoren(ctx context.Context, u *models.User, dan, otvoreno time.Time) (*models.VodocuvarskiList, error) {
	l, err := s.Pripremi(ctx, u, dan)
	if !errors.Is(err, ErrProsliDan) || otvoreno.IsZero() || !istiDan(otvoreno, dan) {
		return l, err
	}
	return s.noviList(ctx, u, terenskaDuznost(u), dan)
}

// spremi upisuje list bez predaje (nacrt, upis rukovoditelja). Nepredan
// list repozitorij ne upisuje preko lista koji je u međuvremenu predan
// (druga kartica), nego javlja ErrListPredanUMedjuvremenu.
func (s *VodocuvarService) spremi(ctx context.Context, l *models.VodocuvarskiList) error {
	if s.prijeSpremanja != nil {
		s.prijeSpremanja(ctx)
	}
	return s.repo.Save(ctx, l)
}

// predaj potpisuje (predaje) list. Zadaci zaključeni na listu zaključuju se
// i u evidenciji zadataka, tek pri predaji i u istoj transakciji s listom:
// ako zaključivanje ne uspije, ni list nije predan. Otvoreni ostaju otvoreni
// i sami se prenose na sljedeći list. Napomena javlja zadatke koje je već
// zaključio drugi list.
func (s *VodocuvarService) predaj(ctx context.Context, l *models.VodocuvarskiList, dan time.Time) (*models.VodocuvarskiList, string, error) {
	if err := provjeriPredaju(l, s.sada()); err != nil {
		// predaja ne prolazi, ali upisano se ne gubi: ostaje kao nacrt
		if serr := s.spremi(ctx, l); serr != nil {
			return nil, "", serr
		}
		return nil, "", fmt.Errorf("%w; %w", err, ErrOstaoNacrt)
	}
	s.upisiOcitanja(ctx, l, dan)
	kad := time.Now()
	l.PredanoAt = &kad
	// Zadatak koji drugi list zaključi između čitanja evidencije i upisa
	// (istodobna predaja) repozitorij ne zaključuje ponovno nego odbija
	// predaju; evidencija se tada čita ponovno i zadatak se na ovaj list
	// upisuje kao već zaključen. Svako ponavljanje je jedan zadatak manje.
	for pokusaj := 0; ; pokusaj++ {
		zadaci, napomene, err := s.zadaciZaZakljuciti(ctx, l)
		if err != nil {
			return nil, "", err
		}
		if s.prijeUpisaPredaje != nil {
			s.prijeUpisaPredaje(ctx)
		}
		err = s.repo.Predaj(ctx, l, zadaci)
		if errors.Is(err, repository.ErrZadatakZakljucen) && pokusaj < len(l.Zadaci) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		return l, strings.Join(napomene, " "), nil
	}
}

// zadaciZaZakljuciti vraća zadatke iz evidencije koje predaja lista
// zaključuje, sa stanjem s lista. Zadatak koji je u evidenciji već zaključio
// drugi list ne zaključuje se ponovno: na ovaj list upisuje se stanje iz
// evidencije s napomenom gdje je zaključen, da list i evidencija ne kažu
// različito, a napomena ide u poruku.
func (s *VodocuvarService) zadaciZaZakljuciti(ctx context.Context, l *models.VodocuvarskiList) ([]*models.Zadatak, []string, error) {
	var out []*models.Zadatak
	var napomene []string
	for i := range l.Zadaci {
		z := &l.Zadaci[i]
		if z.Status == models.ZadatakOtvoren {
			continue
		}
		zad, err := s.repo.GetZadatak(ctx, z.ID)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case zad == nil:
		case !zad.Otvoren():
			gdje := s.gdjeJeZakljucen(ctx, zad)
			z.Status, z.Obavljeno = zad.Status, strings.TrimSpace(zad.Obavljeno+" (zaključeno "+gdje+")")
			napomene = append(napomene, fmt.Sprintf("Zadatak „%s” već je zaključen %s; na ovaj list upisano je stanje iz evidencije.", z.Tekst, gdje))
		default:
			kad := time.Now()
			zad.Status, zad.Obavljeno, zad.ObavljenoAt = z.Status, z.Obavljeno, &kad
			out = append(out, zad)
		}
	}
	return out, napomene, nil
}

// gdjeJeZakljucen opisuje list kojim je zadatak zaključen u evidenciji; od
// lista predanog na dva čvora onaj koji ga je zaključio (listVeze)
func (s *VodocuvarService) gdjeJeZakljucen(ctx context.Context, zad *models.Zadatak) string {
	if zad.ListID != "" {
		if dl := s.listVeze(ctx, zad.ListID, func(l *models.VodocuvarskiList) bool { return zakljucioZadatak(l, zad.ID) }); dl != nil {
			return fmt.Sprintf("listom br. %d od %s", dl.Broj, dl.Datum.In(models.Zagreb).Format("02.01.2006."))
		}
	}
	return "u evidenciji zadataka"
}

// zaZadatke je zaVodocuvara za popis kome se zadaju zadaci: isključen račun
// (administrator mu je isključio prijavu) zadatke ne prima
func zaZadatke(v *models.User) *models.VodocuvarskiList {
	if !v.IsActive {
		return nil
	}
	return zaVodocuvara(v)
}

// primateljZadatka je zaZadatke za zadavanje zadatka: ista provjera kao
// popis kome se zadaju zadaci, pa ni zahtjev sastavljen mimo popisa ne zadaje
// zadatak isključenom računu; greška kaže zašto osoba zadatak ne prima
func primateljZadatka(v *models.User) (*models.VodocuvarskiList, error) {
	if probni := zaZadatke(v); probni != nil {
		return probni, nil
	}
	if !v.IsActive {
		return nil, fmt.Errorf("%s ima isključen račun pa ne prima zadatke", v.FullName)
	}
	return nil, fmt.Errorf("%s nema terensko zaduženje pa nema ni dnevnik", v.FullName)
}

// zaVodocuvara slaže probni list po terenskom zaduženju osobe, za provjeru prava
func zaVodocuvara(v *models.User) *models.VodocuvarskiList {
	d := terenskaDuznost(v)
	if d == nil {
		return nil
	}
	l := &models.VodocuvarskiList{UserID: v.ID.String()}
	if d.SectorID != nil {
		l.Sektor = *d.SectorID
	}
	if d.AreaID != nil {
		l.AreaID = *d.AreaID
	}
	return l
}

// danZadatka provjerava i svodi planirani dan zadatka na ponoć u hrvatskom
// vremenu; nula ostaje nula (zadatak vrijedi od dana zadavanja).
func danZadatka(za time.Time) (time.Time, error) {
	if za.IsZero() {
		return time.Time{}, nil
	}
	n := time.Now().In(models.Zagreb)
	danas := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, models.Zagreb)
	za = time.Date(za.Year(), za.Month(), za.Day(), 0, 0, 0, 0, models.Zagreb)
	if za.Before(danas) {
		return time.Time{}, fmt.Errorf("zadatak se ne zadaje za prošli dan")
	}
	if za.After(danas.AddDate(0, 0, models.NajdaljePlaniranje)) {
		return time.Time{}, fmt.Errorf("zadaci se planiraju najviše %d dana unaprijed", models.NajdaljePlaniranje)
	}
	return za, nil
}

// vodocuvarPoID nalazi korisnika po identifikatoru iz obrasca
func (s *VodocuvarService) vodocuvarPoID(vodocuvarID string) (*models.User, error) {
	vid, err := uuid.Parse(vodocuvarID)
	if err != nil {
		return nil, fmt.Errorf("nepoznat vodočuvar")
	}
	v, err := s.users.GetUserByID(vid)
	if err != nil || v == nil {
		return nil, fmt.Errorf("nepoznat vodočuvar")
	}
	return v, nil
}

// pripremiZadatak provjerava tekst, dan, primatelja i pravo pa slaže zadatak
// spreman za upis
func (s *VodocuvarService) pripremiZadatak(ctx context.Context, perms *models.UserPermissions, u *models.User, vodocuvarID, tekst string, za time.Time) (*models.Zadatak, error) {
	tekst = strings.TrimSpace(tekst)
	if tekst == "" {
		return nil, fmt.Errorf("upiši zadatak")
	}
	za, err := danZadatka(za)
	if err != nil {
		return nil, err
	}
	v, err := s.vodocuvarPoID(vodocuvarID)
	if err != nil {
		return nil, err
	}
	probni, err := primateljZadatka(v)
	if err != nil {
		return nil, err
	}
	ctx = sPamcenjem(ctx)
	if !s.smijeRadnju(ctx, perms, probni, v, radnjaZadatak) {
		return nil, odbijZadatak(ctx)
	}
	return &models.Zadatak{UserID: v.ID.String(), Sektor: probni.Sektor, AreaID: probni.AreaID, Tekst: tekst, ZadaoID: u.ID.String(), Zadao: u.FullName, ZadanoAt: time.Now(), Za: za, Status: models.ZadatakOtvoren, Cvor: s.cvor}, nil
}

func odbijZadatak(ctx context.Context) error {
	if err := greskaZadatkaIz(ctx); err != nil {
		return fmt.Errorf("zadatak nije zadan: %w. Pokušaj ponovno", ErrStanjeObraneNeprocitano)
	}
	return ErrUnauthorized
}

// ZadajZadatak zadaje zadatak vodočuvaru; smije tko ovjerava njegov list,
// uprava i ovlaštenici u dosegu, a rukovoditelj dionice samo vodočuvaru
// svoje dionice dok na njoj traje obrana (knjiga_ovlasti.go)
// za je dan za koji se zadatak planira: danas ili do 30 dana unaprijed; nula = od danas
func (s *VodocuvarService) ZadajZadatak(ctx context.Context, perms *models.UserPermissions, u *models.User, vodocuvarID, tekst string, za time.Time) (*models.Zadatak, error) {
	z, err := s.pripremiZadatak(ctx, perms, u, vodocuvarID, tekst, za)
	if err != nil {
		return nil, err
	}
	return z, s.repo.SaveZadatak(ctx, z)
}

// Zadaci vraća zadatke vodočuvara, najnoviji prvo: sve otvorene i najviše
// 100 zaključenih
func (s *VodocuvarService) Zadaci(ctx context.Context, vodocuvarID string) ([]models.Zadatak, error) {
	return s.repo.ZadaciVodocuvara(ctx, vodocuvarID, 100)
}

// CekajuParafu su od listova po filtru oni predani, a neovjereni koje osoba
// smije parafirati i još ih nije parafirala, najnoviji prvi
func (s *VodocuvarService) CekajuParafu(ctx context.Context, perms *models.UserPermissions, f repository.FiltarListova) ([]models.VodocuvarskiList, error) {
	f.CekaPotvrdu = true
	svi, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, err
	}
	out := svi[:0]
	for i := range svi {
		l := &svi[i]
		if !l.Parafirao(perms.User.ID.String()) && s.SmijeParafirati(perms, l) {
			out = append(out, *l)
		}
	}
	return out, nil
}

// ZadaciPodrucja su zadaci vodočuvara područja kojima osoba smije zadavati
// zadatke: otvoreni i oni zaključeni od trenutka od, najstariji prvo, uz
// imena vodočuvara po oznaci
func (s *VodocuvarService) ZadaciPodrucja(ctx context.Context, perms *models.UserPermissions, area int, od time.Time) ([]models.Zadatak, map[string]string, error) {
	vodocuvari, err := s.Vodocuvari(ctx, perms)
	if err != nil {
		return nil, nil, err
	}
	imena := map[string]string{}
	for _, v := range vodocuvari {
		imena[v.ID.String()] = v.FullName
	}
	svi, err := s.repo.ZadaciPodrucja(ctx, area, od)
	if err != nil {
		return nil, nil, err
	}
	out := svi[:0]
	for _, z := range svi {
		if _, smije := imena[z.UserID]; smije {
			out = append(out, z)
		}
	}
	return out, imena, nil
}

// Vodocuvari vraća osobe s terenskim zaduženjem kojima osoba smije zadavati
// zadatke. Isključeni računi ne ulaze; vodočuvar koji se još nije prijavio
// ulazi, zadatak ga čeka.
func (s *VodocuvarService) Vodocuvari(ctx context.Context, perms *models.UserPermissions) ([]models.User, error) {
	return s.vodocuvariZa(ctx, perms, radnjaZadatak)
}

// VodocuvariZaBiljesku su vodočuvari u čije knjige osoba danas smije
// upisati bilješku, kao Vodocuvari; njihova knjiga postoji i kad je još
// prazna. Pravo se gleda za današnji dan, kao kod upisa (Upisi) za danas.
func (s *VodocuvarService) VodocuvariZaBiljesku(ctx context.Context, perms *models.UserPermissions) ([]models.User, error) {
	return s.vodocuvariZa(ctx, perms, radnjaBiljeska)
}

// vodocuvariZa su vodočuvari s aktivnim računom za koje osoba smije radnju
// danas: probni list nosi današnji dan, koji zadatak ne gleda
func (s *VodocuvarService) vodocuvariZa(ctx context.Context, perms *models.UserPermissions, r radnjaUKnjizi) ([]models.User, error) {
	svi, err := s.users.ListUsers("", 0, "", "", "")
	if err != nil {
		return nil, err
	}
	// akti sektora i registar dionica čitaju se jednom za cijeli popis
	ctx = sPamcenjem(ctx)
	danas := time.Now()
	var out []models.User
	var neprovjereno error
	for i := range svi {
		probni := zaZadatke(&svi[i])
		if probni == nil {
			continue
		}
		probni.Datum = danas
		if s.smijeRadnju(ctx, perms, probni, &svi[i], r) {
			out = append(out, svi[i])
		} else if neprovjereno == nil {
			neprovjereno = neprovjerenoZaRadnju(ctx, r)
		}
	}
	return out, omotajNeprovjereno(neprovjereno)
}

func neprovjerenoZaRadnju(ctx context.Context, r radnjaUKnjizi) error {
	if r != radnjaZadatak {
		return nil
	}
	return greskaZadatkaIz(ctx)
}

func omotajNeprovjereno(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrStanjeObraneNeprocitano, err)
}

// ErrIzvornikNijeOvdje: izvornik predaje postoji, a njegov PDF nije na ovom
// računalu (models.IzvornikLista.NijeOvdje), pa se ovjera ovdje ne upisuje
var ErrIzvornikNijeOvdje = errors.New("ovjera nije upisana: na ovom računalu nema izvornika lista, PDF-a kakav je predan, a ovjera se upisuje u njega. " +
	"Ovjeri list na računalu na kojem je predan ili koje prati PDF-ove vodočuvarskog dnevnika")

// ErrListVecOvjeren: list je već ovjeren, pa se ovjera ne upisuje ponovno ni
// u list ni u izvornik. Ovjeri ga vraća omotanog s imenom i vremenom ovjere.
var ErrListVecOvjeren = errors.New("list je već ovjeren")

// listVecOvjeren kaže tko je i kad ovjerio list i da se ništa nije promijenilo
func listVecOvjeren(l *models.VodocuvarskiList) error {
	return fmt.Errorf("%w (%s, %s). Ništa nije promijenjeno i ne trebaš ga ovjeravati ponovno",
		ErrListVecOvjeren, l.Potvrdio, l.PotvrdenoAt.In(models.Zagreb).Format("2. 1. 2006. u 15:04"))
}

// vecOvjeren je odgovor na ovjeru već ovjerenog lista: tko list ne smije
// ovjeriti dobiva ErrUnauthorized, a ostali tko je i kad list ovjerio
func (s *VodocuvarService) vecOvjeren(perms *models.UserPermissions, l *models.VodocuvarskiList) error {
	if !s.SmijeOvjeriti(perms, l) {
		return ErrUnauthorized
	}
	return listVecOvjeren(l)
}

// Ovjeri potvrđuje list (SmijeOvjeriti). umjesto je potvrda da osoba list
// ovjerava umjesto rukovoditelja branjenog područja (OvjeravaUmjesto).
func (s *VodocuvarService) Ovjeri(ctx context.Context, perms *models.UserPermissions, u *models.User, id string, umjesto bool) (*models.VodocuvarskiList, error) {
	l, err := s.repo.Get(ctx, id)
	if err != nil || l == nil {
		return nil, fmt.Errorf("list ne postoji")
	}
	if l.Rekonstrukcija {
		return nil, fmt.Errorf("list je prenesen iz ranije evidencije: zaključen je prijenosom i ne ovjerava se")
	}
	if !l.Predan() {
		return nil, fmt.Errorf("vodočuvar list još nije predao")
	}
	if l.Potvrden() {
		// ovjera se ne upisuje ponovno, ni u izvornik: ni dvostrukim klikom
		// ni od druge osobe
		return nil, s.vecOvjeren(perms, l)
	}
	if err := s.provjeriOvjeritelja(ctx, perms, l, umjesto); err != nil {
		return nil, err
	}
	if err := provjeriDanOvjere(l.Datum, s.sada()); err != nil {
		return nil, err
	}
	// ovjera se dopisuje na bajtove izvornika predaje: bez njih ovdje list bi
	// ostao ovjeren bez ovjere u izvorniku, ili bi novi crtež zamijenio
	// potpisani izvornik na svim računalima
	iz, err := s.repo.GetIzvornik(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("ovjera nije upisana: izvornik lista nije se dao pročitati (%w)", err)
	}
	if iz.NijeOvdje() {
		return nil, ErrIzvornikNijeOvdje
	}
	kad := time.Now()
	l.PotvrdioID, l.Potvrdio, l.PotvrdenoAt = u.ID.String(), u.FullName, &kad
	return l, s.repo.Save(ctx, l)
}

// Parafiraj dodaje parafu rukovoditelja vezanog uz područje
func (s *VodocuvarService) Parafiraj(ctx context.Context, perms *models.UserPermissions, u *models.User, id string) (*models.VodocuvarskiList, error) {
	l, err := s.repo.Get(ctx, id)
	if err != nil || l == nil {
		return nil, fmt.Errorf("list ne postoji")
	}
	if l.Rekonstrukcija {
		return nil, fmt.Errorf("list je prenesen iz ranije evidencije: ne parafira se")
	}
	if !l.Predan() {
		return nil, fmt.Errorf("vodočuvar list još nije predao")
	}
	if !s.SmijeParafirati(perms, l) {
		return nil, ErrUnauthorized
	}
	if l.Parafirao(u.ID.String()) {
		return l, nil
	}
	funkcija := ""
	if d := najvisaDuznost(u); d != nil {
		funkcija = d.Title
	}
	l.Parafe = append(l.Parafe, models.Parafa{UserID: u.ID.String(), Ime: u.FullName, Funkcija: funkcija, Kad: time.Now()})
	return l, s.repo.Save(ctx, l)
}

// Obrisi briše nepredan list vodočuvara. Nacrt koji je druga kartica
// predala nakon što je ovdje pročitan ne briše se: repozitorij javlja
// ErrListPredanNijeObrisan.
func (s *VodocuvarService) Obrisi(ctx context.Context, u *models.User, id string) error {
	l, err := s.repo.Get(ctx, id)
	if err != nil || l == nil {
		return err
	}
	if l.UserID != u.ID.String() || l.Zakljucen() || samoStari(u) {
		return ErrUnauthorized
	}
	if s.prijeBrisanja != nil {
		s.prijeBrisanja(ctx)
	}
	return s.repo.Delete(ctx, id)
}

// Get čita list uz provjeru prava
func (s *VodocuvarService) Get(ctx context.Context, perms *models.UserPermissions, id string) (*models.VodocuvarskiList, error) {
	l, err := s.repo.Get(ctx, id)
	if err != nil || l == nil {
		return nil, err
	}
	if !s.SmijeVidjeti(perms, l) && (perms == nil || !s.SmijeStari(ctx, &perms.User, l.ID)) {
		return nil, ErrUnauthorized
	}
	return l, nil
}

// NajstarijaGodina je godina najstarijeg lista na čvoru; 0 kad listova nema.
// Popis godina se po njoj ravna, da prenesene starije knjige budu dohvatljive.
func (s *VodocuvarService) NajstarijaGodina(ctx context.Context) int {
	return s.repo.NajstarijaGodina(ctx)
}

// Moji vraća listove osobe u godini
func (s *VodocuvarService) Moji(ctx context.Context, u *models.User, godina int) ([]models.VodocuvarskiList, error) {
	return s.repo.List(ctx, repository.FiltarListova{UserID: u.ID.String(), Godina: godina})
}

// Tudji vraća listove vodočuvara koje osoba smije vidjeti, po filtru
func (s *VodocuvarService) Tudji(ctx context.Context, perms *models.UserPermissions, f repository.FiltarListova) ([]models.VodocuvarskiList, error) {
	svi, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, err
	}
	return s.citljivi(ctx, perms, svi, false), nil
}

// citljivi ostavlja listove koje osoba smije čitati, bez njezinih kad
// svoje nije tražila. Popis jednom čita svakog vodočuvara i ono što je
// isto za sve (knjiga_ovlasti.go).
func (s *VodocuvarService) citljivi(ctx context.Context, perms *models.UserPermissions, listovi []models.VodocuvarskiList, svoje bool) []models.VodocuvarskiList {
	ctx = sPamcenjem(ctx)
	poznati := map[string]*cuvar{}
	out := listovi[:0]
	for _, l := range listovi {
		if (svoje || l.UserID != perms.User.ID.String()) && s.cita(ctx, perms, &l, nil, poznati) {
			out = append(out, l)
		}
	}
	return out
}

// Knjiga vraća listove jednog vodočuvara u godini koje osoba smije vidjeti:
// svaki list po sebi, jer doseg ovisi o mjestu i danu lista (npr. samo
// listovi iz vremena ispomoći na području osobe). Knjiga s listovima od
// kojih osoba ne smije čitati nijedan je zabranjena.
func (s *VodocuvarService) Knjiga(ctx context.Context, perms *models.UserPermissions, vodocuvarID string, godina int) ([]models.VodocuvarskiList, error) {
	listovi, err := s.repo.List(ctx, repository.FiltarListova{UserID: vodocuvarID, Godina: godina})
	if err != nil {
		return nil, err
	}
	if len(listovi) == 0 {
		return listovi, nil
	}
	if listovi = s.citljivi(ctx, perms, listovi, true); len(listovi) == 0 {
		return nil, ErrUnauthorized
	}
	return listovi, nil
}

// Kalendar vraća zadatke vodočuvara po danima u mjesecu, za kalendarski pregled
func (s *VodocuvarService) Kalendar(ctx context.Context, perms *models.UserPermissions, vodocuvarID string, mjesec time.Time) (map[string][]models.Zadatak, error) {
	vid, err := uuid.Parse(vodocuvarID)
	if err != nil {
		return nil, fmt.Errorf("nepoznat vodočuvar")
	}
	v, err := s.users.GetUserByID(vid)
	if err != nil || v == nil {
		return nil, fmt.Errorf("nepoznat vodočuvar")
	}
	if perms.User.ID != v.ID {
		probni := zaVodocuvara(v)
		if probni == nil || !s.SmijeVidjeti(perms, probni) {
			return nil, ErrUnauthorized
		}
	}
	od := time.Date(mjesec.Year(), mjesec.Month(), 1, 0, 0, 0, 0, models.Zagreb)
	do := od.AddDate(0, 1, 0)
	zadaci, err := s.repo.ZadaciURazdoblju(ctx, vodocuvarID, od, do)
	if err != nil {
		return nil, err
	}
	out := map[string][]models.Zadatak{}
	for _, z := range zadaci {
		k := z.Dan().Format("2006-01-02")
		out[k] = append(out[k], z)
	}
	return out, nil
}

// Upisi upisuje bilješku rukovoditelja ili ovlaštenika u dnevnik vodočuvara
// za zadani dan, neovisno o zadacima; list za taj dan nastaje ako ga nema,
// osim za dan koji je prošao. Upis nosi ime, funkciju i vrijeme, i ne
// mijenja se. Upis onoga tko list ne smije parafirati ni ovjeriti (dežurni
// operater, koji ni zadatke ne zadaje) nije naredba rukovoditelja nego
// bilješka (models.UpisRukovoditelja.Biljeska).
func (s *VodocuvarService) Upisi(ctx context.Context, perms *models.UserPermissions, u *models.User, vodocuvarID string, dan time.Time, tekst string) (*models.VodocuvarskiList, error) {
	return s.UpisiNaList(ctx, perms, u, vodocuvarID, dan, "", tekst)
}

// pripremiUpis provjerava bilješku, primatelja, pravo i list te slaže
// upis rukovoditelja spreman za dodavanje na list
func (s *VodocuvarService) pripremiUpis(ctx context.Context, perms *models.UserPermissions, u *models.User, vodocuvarID string, dan time.Time, listID, tekst string) (*models.VodocuvarskiList, models.UpisRukovoditelja, error) {
	tekst = strings.TrimSpace(tekst)
	if tekst == "" {
		return nil, models.UpisRukovoditelja{}, fmt.Errorf("upiši bilješku")
	}
	v, err := s.vodocuvarPoID(vodocuvarID)
	if err != nil {
		return nil, models.UpisRukovoditelja{}, err
	}
	l, naredba, err := s.listZaBiljesku(ctx, perms, v, dan, listID)
	if err != nil {
		return nil, models.UpisRukovoditelja{}, err
	}
	if err := s.dodijeliBroj(ctx, l); err != nil {
		return nil, models.UpisRukovoditelja{}, err
	}
	funkcija := ""
	if d := najvisaDuznost(u); d != nil {
		funkcija = d.Title
	}
	upis := models.UpisRukovoditelja{UserID: u.ID.String(), Ime: u.FullName, Funkcija: funkcija, Kad: time.Now(), Tekst: tekst, Biljeska: !naredba}
	return l, upis, nil
}

// UpisiNaList je Upisi sa stranice lista: bilješka ide na otvoreni list
// kad je to predan list vodočuvara za taj dan (listZaUpis)
func (s *VodocuvarService) UpisiNaList(ctx context.Context, perms *models.UserPermissions, u *models.User, vodocuvarID string, dan time.Time, listID, tekst string) (*models.VodocuvarskiList, error) {
	l, upis, err := s.pripremiUpis(ctx, perms, u, vodocuvarID, dan, listID, tekst)
	if err != nil {
		return nil, err
	}
	l.Upisi = append(l.Upisi, upis)
	if err := s.spremi(ctx, l); err != nil {
		return nil, err
	}
	return l, nil
}

// listZaBiljesku je list vodočuvara v za dan u koji osoba upisuje
// bilješku; naredba javlja stoji li upis pod naredbama (osoba smije list
// parafirati). Pravo se gleda na listu tog dana kad postoji
// (listZaPravoBiljeske), a upis slijedi pravila lista: najviše 30 dana
// unaprijed, a za dan koji je prošao list se više ne otvara, ni upisom
// (Odluke (8. 10. 2026.), pitanja 1, 5 i 6).
func (s *VodocuvarService) listZaBiljesku(ctx context.Context, perms *models.UserPermissions, v *models.User, dan time.Time, listID string) (*models.VodocuvarskiList, bool, error) {
	probni, err := s.listZaPravoBiljeske(ctx, v, dan, listID)
	if err != nil {
		return nil, false, err
	}
	if !s.smijeRadnju(ctx, perms, probni, v, radnjaBiljeska) {
		return nil, false, ErrUnauthorized
	}
	if err := s.provjeriKnjigu(dan, "bilješka nije upisana"); err != nil {
		return nil, false, err
	}
	if err := provjeriDanLista(dan, s.sada()); err != nil {
		return nil, false, err
	}
	naredba := s.smijeRadnju(ctx, perms, probni, v, radnjaParafa)
	l, err := s.listZaUpis(ctx, v, dan, listID)
	if err != nil {
		return nil, false, bezListaZaUpis(v, dan, err)
	}
	return l, naredba, nil
}

// listZaPravoBiljeske je list po kojem se gleda pravo na bilješku: list tog
// dana kad postoji, jer nosi branjeno područje na kojem je napisan i kad je
// vodočuvar poslije premješten (predan list na čijoj je stranici upis, ili
// list dana); bez lista sadašnje zaduženje vodočuvara s vezom s dionicom
// za dan bilješke.
func (s *VodocuvarService) listZaPravoBiljeske(ctx context.Context, v *models.User, dan time.Time, listID string) (*models.VodocuvarskiList, error) {
	probni := zaVodocuvara(v)
	if probni == nil {
		return nil, fmt.Errorf("%s nema zaduženje vodočuvara pa nema ni dnevnik", v.FullName)
	}
	probni.Datum = dan
	if listID != "" {
		if l, err := s.repo.Get(ctx, listID); err == nil && predanListDana(l, v.ID.String(), dan) {
			return l, nil
		}
	}
	l, err := s.repo.ZaDan(ctx, v.ID.String(), dan)
	if err != nil || l != nil {
		return l, err
	}
	return probni, nil
}

// ZadaciLista vraća zadatke zaključene na listu, s obuhvatom obilaska. Od
// dva lista predana na dva čvora, koji dijele oznaku u evidenciji zadataka,
// svaki dobiva one koje je sam zaključio (oznakaZadataka).
func (s *VodocuvarService) ZadaciLista(ctx context.Context, listID string) []models.Zadatak {
	oznaka, dijeli := s.oznakaZadataka(ctx, listID)
	z, err := s.repo.ZadaciZaList(ctx, oznaka)
	if err != nil {
		return nil
	}
	if dijeli == nil {
		return z
	}
	return zakljuceniNa(dijeli, z)
}

// Prilozi vraća bajtove priloga lista po oznaci priloga; što ovaj čvor nema,
// izostaje. Bajtovi žive u spremištu sadržaja, list nosi samo opis.
func (s *VodocuvarService) Prilozi(ctx context.Context, l *models.VodocuvarskiList) map[string][]byte {
	out := map[string][]byte{}
	if l == nil {
		return out
	}
	for _, p := range l.Prilozi {
		if b, err := s.repo.Prilog(ctx, p.ID); err == nil && len(b) > 0 {
			out[p.ID] = b
		}
	}
	return out
}

// Prilog vraća bajtove jednog priloga lista koji osoba smije vidjeti
func (s *VodocuvarService) Prilog(ctx context.Context, perms *models.UserPermissions, listID, prilogID string) ([]byte, string, error) {
	l, err := s.Get(ctx, perms, listID)
	if err != nil || l == nil {
		return nil, "", err
	}
	for _, p := range l.Prilozi {
		if p.ID == prilogID {
			b, err := s.repo.Prilog(ctx, prilogID)
			return b, p.Vrsta, err
		}
	}
	return nil, "", nil
}

// Izvornik vraća potpisani PDF lista, ako ga osoba smije vidjeti
func (s *VodocuvarService) Izvornik(ctx context.Context, perms *models.UserPermissions, id string) (*models.IzvornikLista, error) {
	l, err := s.Get(ctx, perms, id)
	if err != nil || l == nil {
		return nil, err
	}
	return s.repo.GetIzvornik(ctx, id)
}

// SpremiIzvornik sprema PDF lista kako je potpisan
func (s *VodocuvarService) SpremiIzvornik(ctx context.Context, listID string, pdf []byte) error {
	if len(pdf) == 0 {
		return nil
	}
	h := sha256.Sum256(pdf)
	return s.repo.SaveIzvornik(ctx, &models.IzvornikLista{ListID: listID, PDF: pdf, Sazetak: hex.EncodeToString(h[:])})
}
