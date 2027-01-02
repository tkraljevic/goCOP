package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Zid događanja čita knjigu verzija i svaku promjenu koja nekome nešto
// znači opisuje u jedan redak: tko je što upisao, kad i gdje. Knjiga je
// jedini izvor, pa zid ne može promašiti ništa — ni ono što je stiglo
// sinkronizacijom s drugog čvora. Šum se reže po vrsti: očitanja samo iznad
// praga, promet sredstava po zahvatu a ne po retku para.

// Moduli zida, redom kojim se nude kao filtar
const (
	ModulDnevnik    = "dnevnik"
	ModulDezurstva  = "dezurstva"
	ModulIzvjesca   = "izvjesca"
	ModulObrana     = "obrana"
	ModulSredstva   = "sredstva"
	ModulOcitanja   = "ocitanja"
	ModulRegistar   = "registar"
	ModulPrijave    = "prijave"
	ModulDjelatnici = "djelatnici"
)

// ModuliZida su moduli s nazivom i ikonom
var ModuliZida = []struct{ ID, Naziv, Ikona string }{
	{ModulObrana, "Obrana", "shield"},
	{ModulDnevnik, "Dnevnik COP-a", "notebook"},
	{ModulDezurstva, "Dežurstva", "clock"},
	{ModulIzvjesca, "Izvješća", "file-text"},
	{ModulPrijave, "Prijave s terena", "map-pin"},
	{ModulSredstva, "Sredstva", "package"},
	{ModulOcitanja, "Očitanja", "activity"},
	{ModulRegistar, "Registri", "book-open"},
	{ModulDjelatnici, "Djelatnici", "users"},
}

// ModulNaziv je naziv modula zida
func ModulNaziv(id string) string {
	for _, m := range ModuliZida {
		if m.ID == id {
			return m.Naziv
		}
	}
	return id
}

// ModulIkona je ikona modula zida
func ModulIkona(id string) string {
	for _, m := range ModuliZida {
		if m.ID == id {
			return m.Ikona
		}
	}
	return "circle"
}

// Dogadjaj je jedan redak zida
type Dogadjaj struct {
	VersionID string
	Modul     string
	Naslov    string // kratko: „Izdano na teren“
	Tekst     string // što: „4 000 kom vreća 50x80 (napunjeno) → BP 34 · B.34.1“
	Tko       string
	Kad       time.Time
	Sektor    string
	AreaID    int
	Link      string
	Cvor      string
	Vazno     bool // istaknuto: proglašena obrana, izvanredno stanje
	// Letva je letva očitanja iznad praga; prazno za ostale događaje.
	// Naslovna po njoj skriva redak letve koja je već u kartici Vodostaji.
	Letva string

	// prijava s terena kojoj redak pripada: njezin redak vidi samo tko
	// smije čitati tu prijavu (vidiRedak)
	prijava *models.PrijavaSTerena
	// josSektora su sektori kojima redak pripada uz Sektor, odvojeni
	// zarezom: očitanje letve bez dionica koju prati više sektora
	// (sektorLetve). Tekst, a ne popis, da se događaji i dalje daju
	// uspoređivati.
	josSektora string

	// Ponisteno: zapis iz kojeg je redak nastao poslije je obrisan. Redak
	// ne nestaje nego ostaje precrtan, a uz njega piše kad je obrisan i tko
	// ga je obrisao (Odluke (14. 10. 2026.)). Nil dok zapis vrijedi.
	Ponisteno *Ponistenje
}

// Ponistenje je brisanje zapisa iz kojeg je nastao redak zida: što se
// dogodilo („Očitanje obrisano”), kad i tko; Tko je prazan kad se ne zna
type Ponistenje struct {
	Sto string
	Kad time.Time
	Tko string
}

// Redak je redak ispod precrtanog: „Očitanje obrisano 2. 12. u 18:05 ·
// Ana Anić”
func (p Ponistenje) Redak() string {
	kad := p.Kad.In(models.Zagreb)
	return dodajTko(p.Sto+" "+kad.Format("2. 1.")+" u "+kad.Format("15:04"), p.Tko)
}

// Izvoz je stupac „Obrisano” u Excelu: „02.12.2026. 18:05 · Ana Anić”
func (p Ponistenje) Izvoz() string {
	return dodajTko(p.Kad.In(models.Zagreb).Format("02.01.2006. 15:04"), p.Tko)
}

func dodajTko(tekst, tko string) string {
	if tko == "" {
		return tekst
	}
	return tekst + " · " + tko
}

// ostaliSektori su sektori kojima redak pripada uz Sektor
func (d Dogadjaj) ostaliSektori() []string {
	if d.josSektora == "" {
		return nil
	}
	return strings.Split(d.josSektora, ",")
}

// ModulNaziv i ModulIkona za predloške
func (d Dogadjaj) ModulNaziv() string { return ModulNaziv(d.Modul) }
func (d Dogadjaj) ModulIkona() string { return ModulIkona(d.Modul) }

// Dan je dan događaja, za grupiranje na zidu
func (d Dogadjaj) Dan() string { return d.Kad.In(models.Zagreb).Format("2006-01-02") }

// FiltarZida sužava zid
type FiltarZida struct {
	Modul  string
	Sektor string
	AreaID int
	Osoba  string // dio imena
	Od, Do time.Time
	Prije  string // listanje unatrag: verzije starije od ove
	Limit  int
	// Skriveni su moduli zida koje račun ne vidi (SkriveniModuliZida); nil
	// ne skriva ništa
	Skriveni []string
}

// ZidService čita knjigu i opisuje promjene
type ZidService struct {
	rec      *ledger.Recorder
	journals *repository.JournalRepository
	sections *repository.SectionRepository
	mts      *repository.MtsRepository
	users    *repository.UserRepository
	stations *repository.StationRepository
	episodes *repository.EpisodeRepository
	// stanjaSektora su stanja obrane dionica sektora iz ovjerenih akata; nil
	// dok se ne postavi (tada vrijede epizode)
	stanjaSektora func(ctx context.Context, sektor string, t time.Time) (map[string]models.StanjeObrane, error)
	// vidiPrijavu je pravilo čitanja prijava s terena (PrijavaService); nil
	// dok se ne postavi (tada prijave na zidu ne vidi nitko)
	vidiPrijavu func(perms *models.UserPermissions, p *models.PrijavaSTerena) bool
	// izvodjac javlja gleda li se osoba u dnevniku COP-a kao izvođač
	// (JournalService.IzvodjacZaCOP); nil dok se ne postavi
	izvodjac func(u *models.User) bool
	// provjeraKvara daje stadij očitanja uz kvar mjernog uređaja; nil bez
	// provjere (tada je zid kao i prije)
	provjeraKvara *ProvjeraKvara
}

// SetProvjeraKvara postavlja provjeru kvara mjernog uređaja: vrijednost
// uređaja pod ručnom oznakom kvara ne diže događaj, a u B i C iza stadija
// stoji „nije potvrđeno” ili „nije provjereno” (Odluke (23. 12. 2026.)).
func (s *ZidService) SetProvjeraKvara(p *ProvjeraKvara) { s.provjeraKvara = p }

// SetStanjaSektora postavlja stanja obrane iz ovjerenih akata (AktService)
func (s *ZidService) SetStanjaSektora(f func(ctx context.Context, sektor string, t time.Time) (map[string]models.StanjeObrane, error)) {
	s.stanjaSektora = f
}

// SetVidiPrijavu postavlja pravilo čitanja prijava s terena, isto kao u
// Dokumentaciji → Prijave s terena (PrijavaService.SmijeVidjeti)
func (s *ZidService) SetVidiPrijavu(f func(perms *models.UserPermissions, p *models.PrijavaSTerena) bool) {
	s.vidiPrijavu = f
}

// SetIzvodjac postavlja pravilo po kojem je osoba izvođač: izvođač na zidu
// ne vidi dnevnik COP-a ni dežurstva (Odluke (30. 10. 2026.), 2)
func (s *ZidService) SetIzvodjac(f func(u *models.User) bool) {
	s.izvodjac = f
}

// skriveniIzvodjacu dodaje skrivenim modulima dnevnik COP-a i dežurstva kad
// je osoba izvođač; globalni administrator nije izvođač
func (s *ZidService) skriveniIzvodjacu(perms *models.UserPermissions, skriveni []string) []string {
	if s.izvodjac == nil || perms == nil || perms.IsGlobalAdmin || !s.izvodjac(&perms.User) {
		return skriveni
	}
	return append(slices.Clone(skriveni), ModulDnevnik, ModulDezurstva)
}

func NewZidService(rec *ledger.Recorder, journals *repository.JournalRepository, sections *repository.SectionRepository,
	mts *repository.MtsRepository, users *repository.UserRepository, stations *repository.StationRepository, episodes *repository.EpisodeRepository) *ZidService {
	return &ZidService{rec: rec, journals: journals, sections: sections, mts: mts, users: users, stations: stations, episodes: episodes}
}

// entitetiModula su entiteti knjige koji ulaze u zid, po modulu
var entitetiModula = map[string][]string{
	ModulDnevnik:    {repository.EntityJournalEntries, repository.EntityJournals},
	ModulDezurstva:  {repository.EntityDezurstva},
	ModulIzvjesca:   {repository.EntityDnevnaIzvjesca, repository.EntitySektorskaIzvjesca},
	ModulPrijave:    {repository.EntityPrijave},
	ModulObrana:     {repository.EntityEpisodes},
	ModulSredstva:   {repository.EntityMtsPromet, repository.EntityMtsPopisi, repository.EntityMtsPotrebe},
	ModulOcitanja:   {repository.EntityReadings},
	ModulRegistar:   {repository.EntitySections, repository.EntityMtsSkladista, repository.EntityStations, repository.EntityStructures},
	ModulDjelatnici: {repository.EntityUsers, repository.EntityDuties},
}

// modulPrograma je modul programa koji nosi modul zida; obrana nije ni u
// jednom, pa je vide svi
var modulPrograma = map[string]string{
	ModulDnevnik: models.ModuleJournals, ModulDezurstva: models.ModuleJournals, ModulIzvjesca: models.ModuleJournals,
	ModulSredstva: models.ModuleRegisters, ModulRegistar: models.ModuleRegisters,
	ModulOcitanja: models.ModuleReadings, ModulPrijave: models.ModuleField,
	ModulDjelatnici: models.ModuleUsers,
}

// SkriveniModuliZida su moduli zida čiji modul programa račun ne vidi:
// događaj sa sredstvima tako ne vidi tko ne vidi ni stranicu sredstava
func SkriveniModuliZida(vidi func(modul string) bool) []string {
	var out []string
	for _, m := range ModuliZida {
		if mp, ok := modulPrograma[m.ID]; ok && !vidi(mp) {
			out = append(out, m.ID)
		}
	}
	return out
}

// entitetiZida su entiteti knjige koje zid čita uz filtar, bez skrivenih
// modula
func entitetiZida(f FiltarZida) []string {
	if f.Modul != "" {
		if slices.Contains(f.Skriveni, f.Modul) {
			return nil
		}
		return entitetiModula[f.Modul]
	}
	var out []string
	for _, m := range ModuliZida {
		if !slices.Contains(f.Skriveni, m.ID) {
			out = append(out, entitetiModula[m.ID]...)
		}
	}
	return out
}

func modulEntiteta(entity string) string {
	for m, es := range entitetiModula {
		for _, e := range es {
			if e == entity {
				return m
			}
		}
	}
	return ""
}

// StranicaZida je jedna stranica zida: događaji, oznaka za nastavak unatrag i
// vrijeme zadnje pregledane verzije kad pregled nije stigao do kraja razdoblja.
type StranicaZida struct {
	Dogadjaji    []Dogadjaj
	Dalje        string
	PregledanoDo time.Time
}

// Granice izvoza kronologije u Excel: najviše redaka i najdulje čitanje.
const (
	velicinaKomada      = 200
	NajviseRedakaIzvoza = 5000
	NajduljeIzvoz       = 15 * time.Second
)

// GraniceIzvoza ograničava izvoz kronologije po broju redaka i trajanju.
// Nula znači zadanu granicu (NajviseRedakaIzvoza, NajduljeIzvoz).
type GraniceIzvoza struct {
	NajviseRedaka int
	Rok           time.Duration
}

// IshodIzvoza je sažetak izvoza kronologije: broj izvezenih redaka, je li
// kronologija skraćena na granici i od kojeg datuma ima podatke.
type IshodIzvoza struct {
	Redaka   int
	Skraceno bool
	OdDatuma time.Time
}

// Zadnji vraća događaje koje osoba smije vidjeti, najnoviji prvi, i oznaku
// za listanje unatrag (prazna kad više nema)
func (s *ZidService) Zadnji(ctx context.Context, perms *models.UserPermissions, f FiltarZida) ([]Dogadjaj, string, error) {
	st, err := s.Stranica(ctx, perms, f)
	return st.Dogadjaji, st.Dalje, err
}

// Stranica vraća stranicu događaja, oznaku za listanje unatrag i vrijeme do
// kojeg je knjiga pregledana kad nije došla do kraja razdoblja.
func (s *ZidService) Stranica(ctx context.Context, perms *models.UserPermissions, f FiltarZida) (StranicaZida, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	return s.skupi(ctx, perms, f, krugovaStranice)
}

// Koliko komada knjige (po 200 verzija) čita stranica zida, a koliko
// brojanje, i najviše događaja koje brojanje broji
const (
	krugovaStranice = 20
	krugovaBrojanja = 100
	najviseBrojanja = 10000
)

// Prebroji kaže koliko događaja prolazi filtar u cijelom razdoblju, bez
// obzira na stranicu (Limit i Prije se ne gledaju). Potpuno je false kad je
// brojanje stalo na granici, pa je broj najmanje toliki.
func (s *ZidService) Prebroji(ctx context.Context, perms *models.UserPermissions, f FiltarZida) (int, bool, error) {
	f.Prije, f.Limit = "", najviseBrojanja
	st, err := s.skupi(ctx, perms, f, krugovaBrojanja)
	return len(st.Dogadjaji), st.Dalje == "", err
}

// noviSkupljac priprema skupljač zida i popis entiteta za filtar.
func (s *ZidService) noviSkupljac(ctx context.Context, perms *models.UserPermissions, f FiltarZida) (*skupljacZida, []string) {
	f.Skriveni = s.skriveniIzvodjacu(perms, f.Skriveni)
	entiteti := entitetiZida(f)
	podrucja := s.podrucjaPoSektoru()
	c := &opisivac{s: s, ctx: ctx, journali: map[string]*models.Journal{}, dionice: map[string]*models.Section{},
		vrste: map[string]*models.VrstaSredstva{}, skladista: map[string]*models.Skladiste{}, imena: map[string]string{}, postaje: map[string]*models.Station{},
		podrucja: podrucja}
	return &skupljacZida{s: s, perms: perms, f: f, c: c, podrucja: podrucja, prije: f.Prije, videneVeze: map[string]bool{}}, entiteti
}

// skupi čita knjigu u komadima, najviše krugova puta, dok ne skupi f.Limit
// vidljivih događaja; vraća i oznaku za listanje unatrag te vrijeme zadnje
// pregledane verzije kad pregled nije stigao do kraja.
func (s *ZidService) skupi(ctx context.Context, perms *models.UserPermissions, f FiltarZida, krugova int) (StranicaZida, error) {
	sk, entiteti := s.noviSkupljac(ctx, perms, f)
	// knjiga se čita u komadima dok se ne skupi dovoljno vidljivih događaja
	for krug := 0; krug < krugova && len(sk.out) < f.Limit; krug++ {
		if err := ctx.Err(); err != nil {
			return StranicaZida{}, err
		}
		verzije, err := s.rec.Recent(ctx, entiteti, sk.prije, f.Od, f.Do, velicinaKomada)
		if err != nil {
			return StranicaZida{}, err
		}
		if len(verzije) == 0 {
			sk.prije, sk.zadnjiDatum = "", time.Time{}
			break
		}
		sk.komad(verzije)
		if len(verzije) < velicinaKomada {
			if len(sk.out) < f.Limit {
				sk.prije, sk.zadnjiDatum = "", time.Time{}
			}
			break
		}
	}
	PoVremenu(sk.out)
	return StranicaZida{Dogadjaji: sk.out, Dalje: sk.prije, PregledanoDo: sk.zadnjiDatum}, nil
}

// Izvezi čita knjigu u komadima do kraja izabranog razdoblja i svaki vidljivi
// događaj predaje funkciji obradi bez držanja svih verzija u memoriji. Staje
// kad dosegne granicu redaka ili vremena (IshodIzvoza.Skraceno = true) ili kad
// se zahtjev prekine (ctx). Događaje predaje redom knjige; po vremenu ih slaže
// onaj tko ih prima (PoVremenu).
func (s *ZidService) Izvezi(ctx context.Context, perms *models.UserPermissions, f FiltarZida, g GraniceIzvoza, obradi func(Dogadjaj) error) (IshodIzvoza, error) {
	g = normirajGraniceIzvoza(g)
	f.Prije = ""
	sk, entiteti := s.noviSkupljac(ctx, perms, f)
	pocetak := time.Now()
	var ishod IshodIzvoza
	var zadnjiIzvezeni time.Time
	for {
		if err := ctx.Err(); err != nil {
			return ishod, err
		}
		if time.Since(pocetak) >= g.Rok {
			ishod.Skraceno, ishod.OdDatuma = true, sk.zadnjiDatum
			return ishod, nil
		}
		verzije, err := s.rec.Recent(ctx, entiteti, sk.prije, f.Od, f.Do, velicinaKomada)
		if err != nil {
			return ishod, err
		}
		if len(verzije) == 0 {
			return ishod, nil
		}
		stani, err := sk.komadIzvoza(ctx, verzije, g.NajviseRedaka, &ishod, &zadnjiIzvezeni, obradi)
		if err != nil || stani || len(verzije) < velicinaKomada {
			return ishod, err
		}
	}
}

func normirajGraniceIzvoza(g GraniceIzvoza) GraniceIzvoza {
	if g.NajviseRedaka <= 0 {
		g.NajviseRedaka = NajviseRedakaIzvoza
	}
	if g.Rok <= 0 {
		g.Rok = NajduljeIzvoz
	}
	return g
}

// PoVremenu slaže događaje po vremenu koje piše uz redak, najnoviji prvi.
// Knjiga ih daje redom oznaka, a verzija koja stoji iza druge kojoj je sat
// bio naprijed ima oznaku ispred svog vremena.
func PoVremenu(d []Dogadjaj) {
	slices.SortStableFunc(d, func(a, b Dogadjaj) int { return b.Kad.Compare(a.Kad) })
}

// skupljacZida skuplja vidljive događaje kroz komade knjige
type skupljacZida struct {
	s           *ZidService
	perms       *models.UserPermissions
	f           FiltarZida
	c           *opisivac
	podrucja    map[int]string
	prije       string
	zadnjiDatum time.Time
	videneVeze  map[string]bool
	out         []Dogadjaj
}

// komad opisuje jedan komad knjige i uzima događaje koji prolaze filtar;
// staje kad ih je f.Limit
func (k *skupljacZida) komad(verzije []ledger.Version) {
	k.c.brisanjaOcitanja = map[string]*Ponistenje{}
	k.c.ucitajBrisanjaOcitanja(verzije)
	k.c.ucitajKvarove(verzije)
	for i, v := range verzije {
		k.prije, k.zadnjiDatum = v.VersionID, v.CreatedAt
		d, ok := k.c.opisiPromjenu(v)
		if !ok || k.vidjenPotez(v) || !k.prolazi(d) {
			continue
		}
		k.out = append(k.out, d)
		if len(k.out) >= k.f.Limit {
			k.prije = krajPoteza(verzije[i+1:], k.videneVeze, k.prije)
			return
		}
	}
}

// komadIzvoza opisuje jedan komad knjige i predaje vidljive događaje izvozu;
// javlja stani=true kad dosegne najviseRedaka uz još jedan pogodak.
func (k *skupljacZida) komadIzvoza(ctx context.Context, verzije []ledger.Version, najvise int, ishod *IshodIzvoza, zadnji *time.Time, obradi func(Dogadjaj) error) (bool, error) {
	k.c.brisanjaOcitanja = map[string]*Ponistenje{}
	k.c.ucitajBrisanjaOcitanja(verzije)
	// Izvoz traje dulje od stranice, pa svaki komad ima svoj rok za stanje
	// uređaja: inače bi uz letve iz starijih komada uvijek pisalo „nije
	// provjereno”.
	k.c.rokKvara = time.Time{}
	k.c.ucitajKvarove(verzije)
	for _, v := range verzije {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		k.prije, k.zadnjiDatum = v.VersionID, v.CreatedAt
		d, ok := k.c.opisiPromjenu(v)
		if !ok || k.vidjenPotez(v) || !k.prolazi(d) {
			continue
		}
		if ishod.Redaka >= najvise {
			ishod.Skraceno, ishod.OdDatuma = true, *zadnji
			return true, nil
		}
		if err := obradi(d); err != nil {
			return false, err
		}
		ishod.Redaka++
		*zadnji = d.Kad
	}
	return false, nil
}

// vidjenPotez: redak poteza čiji je par već uzet (kljucPoteza); prvi redak
// poteza se zapamti
func (k *skupljacZida) vidjenPotez(v ledger.Version) bool {
	kljuc := kljucPoteza(v)
	if kljuc == "" {
		return false
	}
	if k.videneVeze[kljuc] {
		return true
	}
	k.videneVeze[kljuc] = true
	return false
}

// prolazi: osoba smije vidjeti redak, a redak je u sektoru, području i od
// osobe iz filtra
func (k *skupljacZida) prolazi(d Dogadjaj) bool {
	f := k.f
	return k.s.vidiRedak(k.perms, d, k.podrucja) && d.pripadaSektoru(f.Sektor) &&
		(f.AreaID <= 0 || d.AreaID == f.AreaID) &&
		(f.Osoba == "" || strings.Contains(strings.ToLower(d.Tko), strings.ToLower(f.Osoba)))
}

// kljucPoteza: redci jednog upisa poteza sredstava (prijenos, punjenje,
// izdavanje) su jedan događaj. Ulaz se upisuje iza izlaza, pa je događaj
// ulaz; kod prijenosa u skladište drugog sektora to je obavijest ciljnom
// sektoru (Odluke (8. 10. 2026.), pitanje 11). Par se spaja prije provjere
// tko smije vidjeti i filtra sektora, pa sektor koji šalje taj prijenos na
// zidu ne vidi, kao ni prije odluke. Roba na putu (Odluke 16. 11. 2026.)
// upisuje slanje, svako zaprimanje i otpis manjka zasebno, pa su to zasebni
// događaji: ključ je potez i vrijeme upisa. Prazno za sve što nije promet.
func kljucPoteza(v ledger.Version) string {
	if v.Entity != repository.EntityMtsPromet {
		return ""
	}
	var p models.Promet
	_ = json.Unmarshal(v.Payload, &p) // nečitljiv sadržaj nema potez, pa nije par
	if p.VezaID == "" {
		return ""
	}
	return p.VezaID + "|" + p.CreatedAt.UTC().Format(time.RFC3339Nano)
}

// krajPoteza: kad se stranica zida napuni na retku poteza, oznaka za
// listanje unatrag preskače retke istog poteza koji odmah slijede (izlaz se
// upisuje prije ulaza), da sljedeća stranica ne pokaže izlaz kao zaseban
// događaj; staje na prvom retku koji nije dio već viđenog poteza
func krajPoteza(sljedece []ledger.Version, videne map[string]bool, prije string) string {
	for _, v := range sljedece {
		if k := kljucPoteza(v); k == "" || !videne[k] {
			break
		}
		prije = v.VersionID
	}
	return prije
}

// vidiRedak: redak prijave s terena vidi samo tko smije čitati tu prijavu,
// po pravilu Dokumentacije → Prijave s terena, a ne po pravilu zida (koje
// otvara sve retke sektora); bez tog pravila prijave ne vidi nitko
// (Odluke (8. 10. 2026.), pitanje 20). Ostali redci idu po pravilu zida.
func (s *ZidService) vidiRedak(perms *models.UserPermissions, d Dogadjaj, podrucja map[int]string) bool {
	if d.prijava == nil {
		return s.vidiIjedanSektor(perms, d, podrucja)
	}
	return s.vidiPrijavu != nil && s.vidiPrijavu(perms, d.prijava)
}

// vidiIjedanSektor: redak koji pripada i drugim sektorima (josSektora) vidi
// tko vidi ijedan od njih, po pravilu zida
func (s *ZidService) vidiIjedanSektor(perms *models.UserPermissions, d Dogadjaj, podrucja map[int]string) bool {
	if imaUloguPregleda(perms, models.RoleViewer) {
		return true
	}
	for _, sektor := range d.ostaliSektori() {
		if s.vidi(perms, Dogadjaj{Sektor: sektor}, podrucja) {
			return true
		}
	}
	return s.vidi(perms, d, podrucja)
}

// pripadaSektoru: filtar zida po sektoru propušta događaj bez sektora,
// događaj tog sektora i događaj koji tom sektoru pripada uz drugi
func (d Dogadjaj) pripadaSektoru(sektor string) bool {
	if sektor == "" || d.Sektor == "" || d.Sektor == sektor {
		return true
	}
	return slices.Contains(d.ostaliSektori(), sektor)
}

// imaUloguPregleda javlja ima li osoba važeću dužnost koja samo gleda, a
// vrijedi za sve sektore. Takva dužnost ne daje rad ni u jednom sektoru, pa
// je pravilo zida (vidi) samo po sebi ne propušta.
func imaUloguPregleda(perms *models.UserPermissions, uloge ...models.Role) bool {
	return perms != nil && slices.ContainsFunc(models.VazecaZaduzenja(perms.User.Duties, time.Now()),
		func(d models.Duty) bool { return slices.Contains(uloge, d.Role) })
}

// vidiStanje: stanje obrane sektora vide i preglednik, gost i analitičar;
// zapise zida gost i analitičar time ne dobivaju
func (s *ZidService) vidiStanje(perms *models.UserPermissions, sektor string, podrucja map[int]string) bool {
	return imaUloguPregleda(perms, models.RoleViewer, models.RoleGuest, models.RoleAnalyst) ||
		s.vidi(perms, Dogadjaj{Sektor: sektor}, podrucja)
}

// vidi: administrator sve; ostali svoj sektor i područje; događaj bez
// sektora (registar) vide svi
func (s *ZidService) vidi(perms *models.UserPermissions, d Dogadjaj, podrucja map[int]string) bool {
	if perms == nil {
		return false
	}
	if perms.IsGlobalAdmin || d.Sektor == "" {
		return true
	}
	if perms.RadiUSektoru(d.Sektor) || perms.AdminSectors[d.Sektor] {
		return true
	}
	for a := range perms.AllowedAreas {
		if podrucja[a] == d.Sektor {
			return true
		}
	}
	for a := range perms.PodrucjaDuznosti {
		if podrucja[a] == d.Sektor {
			return true
		}
	}
	for a := range perms.AdminAreas {
		if podrucja[a] == d.Sektor {
			return true
		}
	}
	for code := range perms.AllowedSections {
		if strings.HasPrefix(code, d.Sektor+".") {
			return true
		}
	}
	return false
}

func (s *ZidService) podrucjaPoSektoru() map[int]string {
	out := map[int]string{}
	if s.users == nil {
		return out
	}
	if areas, err := s.users.ListAreas(""); err == nil {
		for _, a := range areas {
			out[a.ID] = a.SectorID
		}
	}
	return out
}

// opisivac pretvara verziju u događaj, s malim predmemorijama za imena
type opisivac struct {
	s         *ZidService
	ctx       context.Context
	journali  map[string]*models.Journal
	dionice   map[string]*models.Section
	vrste     map[string]*models.VrstaSredstva
	skladista map[string]*models.Skladiste
	imena     map[string]string
	postaje   map[string]*models.Station
	podrucja  map[int]string
	// prijave: po prijavi verzija objave i verzija rješenja
	prijave map[string][2]string
	// brisanjaOcitanja: po očitanju (identifikator zapisa u knjizi) njegovo
	// brisanje, nil dok očitanje vrijedi (ucitajBrisanjaOcitanja)
	brisanjaOcitanja map[string]*Ponistenje
	// kvarovi: stanje kvara mjernog uređaja po šifri letve, sa svim
	// kvarovima u ProzorDobrog, čita se jednom po iscrtavanju zida
	// (ucitajKvarove); nil dok nijedno nije pročitano
	kvarovi      map[string]KvarLetve
	oznake       map[string][]models.KvarUredjaja
	greskaOznaka bool
	// rokKvara je zajednički rok za stanje uređaja svih letava jednog
	// iscrtavanja zida, a u izvozu jednog komada knjige: RokUredjaja od
	// prvog čitanja; prazan dok se ne čita
	rokKvara time.Time
}

// ucitajKvarove čita stanje kvara mjernih uređaja svih letava čije novo
// očitanje iznad praga stoji u komadu knjige, sve odjednom: spora letva
// tako ne potroši rok ostalima.
func (c *opisivac) ucitajKvarove(verzije []ledger.Version) {
	if c.s.provjeraKvara == nil {
		return
	}
	var sifre []string
	for _, v := range verzije {
		if v.Entity != repository.EntityReadings {
			continue
		}
		if r, ok := c.novoOcitanje(v, v.Supersedes == ""); ok {
			if st, _ := c.letvaUObrani(r); st != nil && st.Code != "" {
				sifre = append(sifre, st.Code)
			}
		}
	}
	c.procitajKvarove(sifre)
}

// procitajKvarove čita stanje kvara letava sifre koje zid još nije
// pročitao. Ručne oznake svih letava čitaju se jednim upitom, a stanje
// uređaja u zajedničkom roku RokUredjaja; što ne stigne, slučaj je C.
func (c *opisivac) procitajKvarove(sifre []string) {
	p := c.s.provjeraKvara
	slices.Sort(sifre)
	nove := slices.DeleteFunc(slices.Compact(sifre), func(s string) bool { _, ima := c.kvarovi[s]; return ima })
	if len(nove) == 0 {
		return
	}
	if c.kvarovi == nil {
		c.kvarovi = map[string]KvarLetve{}
		c.oznake, c.greskaOznaka = p.Oznake(c.ctx)
	}
	if c.rokKvara.IsZero() {
		c.rokKvara = time.Now().Add(RokUredjaja)
	}
	ctx, odustani := context.WithDeadline(c.ctx, c.rokKvara)
	defer odustani()
	for s, u := range p.UredjajiRazdoblja(ctx, nove) {
		c.kvarovi[s] = KvarIz(c.oznake[s], c.greskaOznaka, u)
	}
}

// kvarOcitanja je slučaj očitanja r letve st na zidu; bez provjere kvara
// bez kvara.
func (c *opisivac) kvarOcitanja(st *models.Station, r models.Reading) StanjeOcitanja {
	if c.s.provjeraKvara == nil || st.Code == "" {
		return StanjeOcitanja{}
	}
	c.procitajKvarove([]string{st.Code})
	return c.kvarovi[st.Code].UzUmjerenje(st.Umjerenje()).Za(r)
}

func (c *opisivac) journal(id string) *models.Journal {
	if j, ok := c.journali[id]; ok {
		return j
	}
	var j *models.Journal
	if c.s.journals != nil && id != "" {
		j, _ = c.s.journals.GetJournal(c.ctx, id)
	}
	c.journali[id] = j
	return j
}

func (c *opisivac) dionica(code string) *models.Section {
	if d, ok := c.dionice[code]; ok {
		return d
	}
	var d *models.Section
	if c.s.sections != nil && code != "" {
		d, _ = c.s.sections.GetSectionByCode(code)
	}
	c.dionice[code] = d
	return d
}

func (c *opisivac) vrsta(id string) string {
	if v, ok := c.vrste[id]; ok && v != nil {
		return v.Naziv
	}
	var v *models.VrstaSredstva
	if c.s.mts != nil {
		v, _ = c.s.mts.GetVrsta(c.ctx, id)
	}
	c.vrste[id] = v
	if v != nil {
		return v.Naziv
	}
	return id
}

func (c *opisivac) jedinica(id string) string {
	c.vrsta(id)
	if v := c.vrste[id]; v != nil {
		return v.Jedinica
	}
	return ""
}

func (c *opisivac) skladiste(id string) *models.Skladiste {
	if sk, ok := c.skladista[id]; ok {
		return sk
	}
	var sk *models.Skladiste
	if c.s.mts != nil && id != "" {
		sk, _ = c.s.mts.GetSkladiste(c.ctx, id)
	}
	c.skladista[id] = sk
	return sk
}

func (c *opisivac) ime(userID string) string {
	if n, ok := c.imena[userID]; ok {
		return n
	}
	n := ""
	if c.s.users != nil {
		if id, err := uuid.Parse(userID); err == nil {
			if u, err := c.s.users.GetUserByID(id); err == nil && u != nil {
				n = u.FullName
			}
		}
	}
	c.imena[userID] = n
	return n
}

func (c *opisivac) postaja(id string) *models.Station {
	if st, ok := c.postaje[id]; ok {
		return st
	}
	var st *models.Station
	if c.s.stations != nil {
		if uid, err := uuid.Parse(id); err == nil {
			st, _ = c.s.stations.GetStationByID(c.ctx, uid)
		}
	}
	c.postaje[id] = st
	return st
}

// sektorLetve upisuje očitanju letve sektor i područje preko dionica na
// kojima je letva mjerodavna. Letva bez dionica dobiva sektore koji je
// prate, iz upisanog praćenja (Odluke (8. 10. 2026.), pitanje 8); prije su
// njezina očitanja iznad praga bila bez sektora, pa ih je vidio svatko.
// Letva bez dionica i bez praćenja ostaje bez sektora.
func (c *opisivac) sektorLetve(d *Dogadjaj, st *models.Station) {
	if sec := c.dionicaLetve(st.ID.String()); sec != nil {
		d.Sektor, d.AreaID = sec.SectorID, sec.AreaID
		return
	}
	if sektori := st.SektoriPracenja(c.podrucja); len(sektori) > 0 {
		d.Sektor, d.josSektora = sektori[0], strings.Join(sektori[1:], ",")
	}
}

// dionicaLetve je prva dionica na kojoj je letva mjerodavna; nil kad je
// nema ili se dionice ne mogu pročitati
func (c *opisivac) dionicaLetve(stationID string) *models.Section {
	if c.s.sections == nil {
		return nil
	}
	sve, _ := c.s.sections.ListSections("", 0, "")
	for i := range sve {
		if slices.Contains(sve[i].AllStationIDs(), stationID) {
			return &sve[i]
		}
	}
	return nil
}

// dnevnoIzvjesce opisuje inačicu izvješća dionice: početak i predaju.
// Predaja nakon izmjene je ponovna predaja, pod imenom onoga tko je predao.
func (c *opisivac) dnevnoIzvjesce(d *Dogadjaj, v ledger.Version, nova bool) bool {
	var iz models.DnevnoIzvjesce
	if json.Unmarshal(v.Payload, &iz) != nil || v.Archived {
		return false
	}
	if sec := c.dionica(iz.SectionCode); sec != nil {
		d.Sektor, d.AreaID = sec.SectorID, sec.AreaID
	}
	d.Tko, d.Link = iz.Izradio, "/izvjesca/"+iz.ID
	switch {
	case iz.PonovnoPredano():
		d.Naslov, d.Tko = "Ponovno predano dnevno izvješće dionice", iz.TkoJePredao()
	case iz.Predano():
		d.Naslov, d.Tko = "Predano dnevno izvješće dionice", iz.TkoJePredao()
	case nova:
		d.Naslov = "Započeto dnevno izvješće dionice"
	default:
		return false
	}
	d.Tekst = iz.SectionCode + " · " + iz.Dan.Format("2.1.2006.") + " · stadij " + models.StadijKratica(iz.Stadij)
	if iz.Sadrzaj.Vodotok != "" {
		d.Tekst += " · " + iz.Sadrzaj.Vodotok
	}
	return true
}

// sektorskoIzvjesce opisuje inačicu izvješća sektora: sastavljanje i
// predaju Glavnom centru. Predaja nakon izmjene je „ponovno predano
// GCOP-u”, pod imenom onoga tko je predao.
func (c *opisivac) sektorskoIzvjesce(d *Dogadjaj, v ledger.Version, nova bool) bool {
	var iz models.SektorskoIzvjesce
	if json.Unmarshal(v.Payload, &iz) != nil || v.Archived {
		return false
	}
	d.Sektor, d.Tko, d.Link = iz.Sektor, iz.Izradio, "/sektorsko-izvjesce/"+iz.ID
	switch {
	case iz.PonovnoPredano():
		d.Naslov, d.Vazno, d.Tko = "Izvješće sektora ponovno predano GCOP-u", true, iz.TkoJePredao()
	case iz.Predano():
		d.Naslov, d.Vazno, d.Tko = "Izvješće sektora predano GCOP-u", true, iz.TkoJePredao()
	case nova:
		d.Naslov = "Sastavljeno izvješće sektora"
	default:
		return false
	}
	d.Tekst = fmt.Sprintf("%s · %s · %d %s", iz.Dan.Format("2.1.2006."), models.StadijKratica(iz.NajvisiStadij()), iz.Sadrzaj.Pregled.Izvjesca,
		models.UzBrojHR(iz.Sadrzaj.Pregled.Izvjesca, "izvješće dionice", "izvješća dionica", "izvješća dionica"))
	return true
}

// inventura opisuje inventuru: zaključenje, i vraćanje zaključene u nacrt
// (otključavanje, Odluke (13. 10. 2026.)). Spremanje nacrta na zid ne ide.
// Tko je otključao piše u napomeni inventure, a ne u verziji, pa redak
// otključavanja nema osobu.
func (c *opisivac) inventura(d *Dogadjaj, v ledger.Version, _ bool) bool {
	var p models.Popis
	if json.Unmarshal(v.Payload, &p) != nil || v.Archived {
		return false
	}
	d.Sektor, d.Link = p.Sektor, "/sredstva/popisi/"+p.ID
	gdje := c.skladisteInventure(d, p)
	switch {
	case p.Zakljucen():
		d.Naslov, d.Tko = "Zaključena inventura", p.Izradio
		d.Tekst = gdje + fmt.Sprintf(" · %d %s s razlikom", p.Razlika(), models.UzBrojHR(p.Razlika(), "redak", "retka", "redaka"))
	case c.bilaZakljucena(v.Supersedes):
		d.Naslov, d.Tekst = "Inventura vraćena u nacrt", gdje
	default:
		return false
	}
	return true
}

// skladisteInventure je „skladište · na dan …” za redak inventure; redak
// dobiva područje skladišta
func (c *opisivac) skladisteInventure(d *Dogadjaj, p models.Popis) string {
	naziv := p.SkladisteID
	if sk := c.skladiste(p.SkladisteID); sk != nil {
		naziv, d.AreaID = sk.Naziv, sk.AreaID
	}
	return naziv + " · na dan " + p.Dan.Format("2.1.2006.")
}

// bilaZakljucena javlja je li verzija popisa koju je ova zamijenila bila
// zaključena. Verzija koje u knjizi nema (sažimanje) ili se ne da
// pročitati ne zna se, pa nije.
func (c *opisivac) bilaZakljucena(versionID string) bool {
	prethodne, err := c.s.rec.Verzije(c.ctx, []string{versionID})
	if err != nil || len(prethodne) == 0 {
		return false
	}
	var p models.Popis
	return json.Unmarshal(prethodne[0].Payload, &p) == nil && p.Zakljucen()
}

// opisiPromjenu opisuje verziju koja je promijenila podatke. Verzija kojoj
// oznaka zapisa ne odgovara sadržaju ostaje samo u knjizi i ništa ne
// mijenja (repository.IstaOznaka), pa na zid ne ide.
func (c *opisivac) opisiPromjenu(v ledger.Version) (Dogadjaj, bool) {
	if !repository.IstaOznaka(v) {
		return Dogadjaj{}, false
	}
	return c.opisi(v)
}

// opisi pretvara verziju u događaj; false kad verzija na zid ne ide
func (c *opisivac) opisi(v ledger.Version) (Dogadjaj, bool) {
	d := Dogadjaj{VersionID: v.VersionID, Modul: modulEntiteta(v.Entity), Kad: v.CreatedAt, Cvor: v.NodeID}
	opis, ok := opisiPoEntitetu[v.Entity]
	if !ok {
		return d, false
	}
	ok = opis(c, &d, v, v.Supersedes == "")
	return d, ok
}

// opisiPoEntitetu: po entitetu knjige opis njegove verzije u redak zida;
// nova je verzija koja ništa ne zamjenjuje. Opis upisuje u redak i kad
// javi false. Entitet kojeg ovdje nema na zid ne ide.
var opisiPoEntitetu = map[string]func(c *opisivac, d *Dogadjaj, v ledger.Version, nova bool) bool{
	repository.EntityJournalEntries:    (*opisivac).zapisDnevnika,
	repository.EntityPrijave:           (*opisivac).opisiPrijavu,
	repository.EntityJournals:          (*opisivac).dnevnikCOPa,
	repository.EntityDezurstva:         (*opisivac).dezurstvo,
	repository.EntityDnevnaIzvjesca:    (*opisivac).dnevnoIzvjesce,
	repository.EntitySektorskaIzvjesca: (*opisivac).sektorskoIzvjesce,
	repository.EntityEpisodes:          (*opisivac).obrana,
	repository.EntityMtsPromet:         (*opisivac).prometSredstava,
	repository.EntityMtsPopisi:         (*opisivac).inventura,
	repository.EntityMtsPotrebe:        (*opisivac).potrebaNabave,
	repository.EntityReadings:          (*opisivac).ocitanjeIznadPraga,
	repository.EntitySections:          (*opisivac).novaDionica,
	repository.EntityMtsSkladista:      (*opisivac).novoSkladiste,
	repository.EntityStations:          (*opisivac).novaPostaja,
	repository.EntityStructures:        (*opisivac).noviObjekt,
	repository.EntityUsers:             (*opisivac).racun,
	repository.EntityDuties:            (*opisivac).zaduzenje,
}

// zapisDnevnika: zapis u dnevnik COP-a na zidu je kad je upisan i kad je
// storniran; ostale izmjene nisu redak. Zapis dežurstva ide u modul
// dežurstava.
func (c *opisivac) zapisDnevnika(d *Dogadjaj, v ledger.Version, nova bool) bool {
	var e models.JournalEntry
	if json.Unmarshal(v.Payload, &e) != nil || v.Archived {
		return false
	}
	j := c.dnevnikZaZapise(e.JournalID)
	if j == nil {
		return false
	}
	d.Sektor, d.Tko, d.Link = j.CentarSektor, e.UserName, "/dnevnici/"+e.JournalID
	if e.Podrucje != nil {
		d.AreaID = *e.Podrucje
	}
	if e.Kind == models.EntryKindDuty {
		d.Modul = ModulDezurstva
	}
	if e.Voided {
		d.Naslov, d.Tekst = "Poništen zapis", e.Text
	} else if !nova {
		return false
	} else {
		d.Naslov = e.KindLabel()
		d.Tekst = e.Text
		if e.ReportedBy != "" {
			d.Tekst = e.ReportedBy + ": " + d.Tekst
		}
	}
	d.Tekst = skratiZaZid(d.Tekst)
	return d.Naslov != ""
}

// dnevnikZaZapise je dnevnik COP-a čiji zapisi stoje na zidu, nil za drugi
// dnevnik. Zapisi prijepisa iz uveza nisu događanja: za uvoz stoji jedan
// redak uz dnevnik (dnevnikCOPa).
func (c *opisivac) dnevnikZaZapise(id string) *models.Journal {
	j := c.journal(id)
	if j == nil || j.Kind != models.JournalKindDefense || j.Reconstruction {
		return nil
	}
	return j
}

// skratiZaZid: redak zida nosi najviše 220 znakova teksta zapisa
func skratiZaZid(tekst string) string {
	if len([]rune(tekst)) > 220 {
		return string([]rune(tekst)[:220]) + "…"
	}
	return tekst
}

// dnevnikCOPa: dnevnik COP-a na zidu je kad je otvoren, zaključen i
// ovjeren. Zaključenje (upis kraja) i ovjera su dva upisa, a zaključen
// dnevnik se zna i ponovno spremiti, pa se gleda što je verzija promijenila
// prema onoj koju je zamijenila.
func (c *opisivac) dnevnikCOPa(d *Dogadjaj, v ledger.Version, nova bool) bool {
	var j models.Journal
	if json.Unmarshal(v.Payload, &j) != nil || j.Kind != models.JournalKindDefense || v.Archived {
		return false
	}
	d.Sektor, d.Link = j.CentarSektor, "/dnevnici/"+j.ID
	if j.Reconstruction {
		return c.uvozPrijepisa(d, j, nova)
	}
	if nova {
		d.Naslov, d.Tekst, d.Vazno = "Otvoren dnevnik COP-a", j.DisplayTitle(), true
		return true
	}
	return promjenaDnevnika(d, j, c.prethodniDnevnik(v.Supersedes))
}

// promjenaDnevnika: izmjena dnevnika COP-a na zidu je samo ovjera i
// zaključenje, prema dnevniku iz verzije koju je zamijenila. Zapis spajanja
// nosi isto vrijeme izmjene kao prethodna verzija i nije novi događaj.
func promjenaDnevnika(d *Dogadjaj, j, prije models.Journal) bool {
	if !j.UpdatedAt.IsZero() && j.UpdatedAt.Equal(prije.UpdatedAt) {
		return false
	}
	switch {
	case j.Ovjeren() && !prije.Ovjeren():
		d.Naslov, d.Tekst, d.Tko = "Ovjeren dnevnik COP-a", j.DisplayTitle(), j.Zakljucio
	case j.EndedAt != nil && prije.EndedAt == nil:
		d.Naslov, d.Tekst = "Zaključen dnevnik COP-a", j.DisplayTitle()
	default:
		return false
	}
	return true
}

// uvozPrijepisa: prijepis starog dnevnika iz uveza na zidu je samo uvoz,
// jednim retkom, a ne svaki prepisani zapis pod danom uvoza. Redak kaže
// koliko je u dnevniku zapisa, jer se zapisi u Događanjima ne prikazuju.
func (c *opisivac) uvozPrijepisa(d *Dogadjaj, j models.Journal, nova bool) bool {
	if !nova {
		return false
	}
	naslov := strings.TrimSuffix(j.DisplayTitle(), ".") + "."
	d.Naslov, d.Tekst = "Uvezen prijepis starog dnevnika", naslov+" Zapisi se čitaju u dnevniku, ne u Događanjima."
	if c.s.journals == nil {
		return true
	}
	// bez broja zapisa redak samo ne kaže koliko ih je
	if zapisi, err := c.s.journals.EntriesForJournal(c.ctx, j.ID); err == nil {
		n := 0
		for _, e := range zapisi {
			if !e.Voided {
				n++
			}
		}
		d.Tekst = fmt.Sprintf("%s Zapisa iz uveza: %d. Čitaju se u dnevniku, ne u Događanjima.", naslov, n)
	}
	return true
}

// prethodniDnevnik je dnevnik iz verzije koju je ova zamijenila. Verzija
// koje u knjizi nema (sažimanje) ili se ne da pročitati ne zna se, pa je
// prazan dnevnik: tada se zaključenje i ovjera javljaju kao prije.
func (c *opisivac) prethodniDnevnik(versionID string) models.Journal {
	var j models.Journal
	prethodne, err := c.s.rec.Verzije(c.ctx, []string{versionID})
	if err != nil || len(prethodne) == 0 || json.Unmarshal(prethodne[0].Payload, &j) != nil {
		return models.Journal{}
	}
	return j
}

// dezurstvo: dežurstvo na zidu je kad je upisano, maknuto i potvrđeno. Plan
// dežurstava vidi samo sektor centra (Odluke (30. 10. 2026.), dopuna 7), pa
// dežurstvo čiji se dnevnik COP-a ne zna (obrisan, ili još nije stigao
// razmjenom) na zidu ne stoji, kao ni zapis takvog dnevnika.
func (c *opisivac) dezurstvo(d *Dogadjaj, v ledger.Version, nova bool) bool {
	var z models.Dezurstvo
	if json.Unmarshal(v.Payload, &z) != nil {
		return false
	}
	j := c.journal(z.JournalID)
	if j == nil || j.CentarSektor == "" {
		return false
	}
	d.Sektor = j.CentarSektor
	d.Tko, d.Link = z.UserName, "/dnevnici/"+z.JournalID+"/dezurstva"
	if z.Podrucje != nil {
		d.AreaID = *z.Podrucje
	}
	kad := z.Od.In(models.Zagreb).Format("2.1. 15:04") + " – " + z.Do.In(models.Zagreb).Format("2.1. 15:04")
	switch {
	case v.Archived:
		d.Naslov, d.Tekst = "Maknuto dežurstvo", kad
	case nova:
		d.Naslov, d.Tekst = "Upisano dežurstvo", kad+" · "+z.MjestoTekst()
	case z.Potvrdio != "":
		d.Naslov, d.Tekst = "Potvrđeno dežurstvo", kad
	default:
		return false
	}
	return true
}

// obrana: proglašenje, promjena stadija i prekid obrane na dionici, svaki
// istaknut, pod imenom onoga tko je proglasio odnosno prekinuo
func (c *opisivac) obrana(d *Dogadjaj, v ledger.Version, nova bool) bool {
	var e models.DefenseEpisode
	if json.Unmarshal(v.Payload, &e) != nil || v.Archived {
		return false
	}
	if sec := c.dionica(e.SectionCode); sec != nil {
		d.Sektor, d.AreaID = sec.SectorID, sec.AreaID
	}
	d.Link, d.Vazno = "/sections/"+e.SectionCode, true
	if e.DeclaredBy != "" {
		d.Tko = c.ime(e.DeclaredBy)
	}
	switch {
	case e.EndedAt != nil:
		d.Naslov, d.Tekst = "Prekinuta obrana", e.SectionCode+" · "+e.Phase.Label()
		if e.EndedBy != "" {
			d.Tko = c.ime(e.EndedBy)
		}
	case nova:
		d.Naslov, d.Tekst = "Proglašena obrana", e.SectionCode+" · "+e.Phase.Label()
	default:
		d.Naslov, d.Tekst = "Promijenjen stadij obrane", e.SectionCode+" · "+e.Phase.Label()
	}
	return true
}

// prometSredstava: novi redak knjige prometa, osim usklađenja po inventuri
// (ono je redak inventure), sa skladištem ili mjestom na terenu
func (c *opisivac) prometSredstava(d *Dogadjaj, v ledger.Version, nova bool) bool {
	var p models.Promet
	if json.Unmarshal(v.Payload, &p) != nil || v.Archived || !nova {
		return false
	}
	if p.Vrsta == models.PrometPopis {
		return false
	}
	d.Sektor, d.Tko, d.Naslov = p.Sektor, p.UserName, models.PrometNaziv(p.Vrsta)
	if p.AreaID > 0 {
		d.AreaID = p.AreaID
	}
	kol := c.kolicinaPrometa(p)
	gdje := c.mjestoPrometa(p, d)
	d.Tekst = kol + " · " + gdje
	if p.IdeNaPut() {
		d.Naslov, d.Tekst = "Poslano na put", kol+" · iz "+gdje+" · u "+c.odrediste(p)
	}
	if p.Preuzeo != "" {
		d.Tekst += " · " + strings.ToLower(models.StranaOznaka(p.Vrsta)) + " " + p.Preuzeo
	}
	if p.VezaID != "" {
		d.Link = "/sredstva/promet/" + p.VezaID + "/potvrda.pdf"
	}
	*d = c.dolazakPoteza(p, *d)
	return d.Naslov != ""
}

// mjestoPrometa je ime skladišta ili mjesta na terenu retka; događaju daje
// poveznicu na to mjesto i, kad ga nema, područje skladišta
func (c *opisivac) mjestoPrometa(p models.Promet, d *Dogadjaj) string {
	sk := c.skladiste(p.SkladisteID)
	if sk == nil {
		d.Link = "/sredstva/na-terenu?sektor=" + p.Sektor
		return p.MjestoNaziv()
	}
	d.Link = "/sredstva/skladista/" + sk.ID
	if d.AreaID == 0 {
		d.AreaID = sk.AreaID
	}
	return sk.Naziv
}

// odrediste je ime skladišta ili mjesta na terenu kamo slanje ide
func (c *opisivac) odrediste(p models.Promet) string {
	if sk := c.skladiste(p.PremaSkladisteID); sk != nil {
		return sk.Naziv
	}
	m := p.PremaTerenu()
	return models.Promet{AreaID: m.AreaID, SectionCode: m.SectionCode, Mjesto: m.Mjesto}.MjestoNaziv()
}

// kolicinaPrometa je „4000 kom Vreće 50x80 cm (napunjeno)”: koliko, bez
// predznaka, i čega
func (c *opisivac) kolicinaPrometa(p models.Promet) string {
	kol := kolicinaTekst(absF(p.Kolicina)) + " " + c.jedinica(p.VrstaID) + " " + c.vrsta(p.VrstaID)
	oblik := p.Oblik
	if v := c.vrste[p.VrstaID]; v != nil {
		oblik = v.OblikZapisa(oblik) // kao u knjizi prometa
	}
	if oblik != "" {
		kol += " (" + models.OblikNaziv(oblik) + ")"
	}
	return kol
}

// potrebaNabave: upisana (i izmijenjena) potreba za nabavom; nula nije redak
func (c *opisivac) potrebaNabave(d *Dogadjaj, v ledger.Version, _ bool) bool {
	var p models.Potreba
	if json.Unmarshal(v.Payload, &p) != nil || v.Archived || p.Kolicina == 0 {
		return false
	}
	sk := c.skladiste(p.SkladisteID)
	naziv := p.SkladisteID
	if sk != nil {
		naziv, d.Sektor, d.AreaID = sk.Naziv, sk.Sektor, sk.AreaID
	}
	d.Tko, d.Link = p.UserName, "/sredstva/skladista/"+p.SkladisteID+"/potrebe?godina="+fmt.Sprint(p.Godina)
	d.Naslov, d.Tekst = "Upisana potreba za nabavom", fmt.Sprintf("%s %s %s · %s · za %d.", kolicinaTekst(p.Kolicina), c.jedinica(p.VrstaID), c.vrsta(p.VrstaID), naziv, p.Godina)
	return true
}

// letvaUObrani je letva očitanja r i njezin stadij po njemu; nil kad letve
// nema ili nije ni u jednom stadiju obrane.
func (c *opisivac) letvaUObrani(r models.Reading) (*models.Station, models.DefensePhase) {
	st := c.postaja(r.StationID)
	if st == nil {
		return nil, models.PhaseUnknown
	}
	faza := st.CalculateDefensePhase(*r.LevelCm)
	if !faza.InForce() {
		return nil, faza
	}
	return st, faza
}

// stadijNaZidu je naziv stadija s onim što uz njega piše zbog kvara mjernog
// uređaja: u B i razlog, a u C samo da nije provjereno.
func stadijNaZidu(faza models.DefensePhase, s StanjeOcitanja) string {
	switch s.Slucaj {
	case KvarNepotvrden:
		return faza.Label() + " · " + s.Napomena()
	case KvarNeprovjeren:
		return faza.Label() + " · " + s.Dodatak()
	}
	return faza.Label()
}

// ocitanjeIznadPraga: novo očitanje vodostaja na zidu je samo kad je letva
// u nekom stadiju obrane; izvanredna obrana i stanje su istaknuti. Očitanje
// čiji vodostaj ne ide u račun (procjena, nepouzdano) ne diže događaj, kao
// ni vrijednost uređaja pod ručnom oznakom kvara.
func (c *opisivac) ocitanjeIznadPraga(d *Dogadjaj, v ledger.Version, nova bool) bool {
	r, ok := c.novoOcitanje(v, nova)
	if !ok {
		return false
	}
	st, faza := c.letvaUObrani(r)
	if st == nil {
		return false
	}
	kvar := c.kvarOcitanja(st, r)
	if kvar.Slucaj == KvarOznacen {
		return false
	}
	d.Naslov, d.Vazno = "Očitanje iznad praga", faza.Severity() >= models.PhaseEmergency.Severity()
	d.Tekst = fmt.Sprintf("%s: %s · %s · %s", st.Name, vodostajDogadaja(r), stadijNaZidu(faza, kvar), r.MeasuredAt.In(models.Zagreb).Format("2.1. 15:04"))
	d.Link, d.Letva = "/stations/"+r.StationID, r.StationID
	d.Tko = c.ime(r.UserID)
	c.sektorLetve(d, st)
	if p := c.brisanjeOcitanja(v.EntityID); p != nil {
		// obrisano očitanje ostaje na zidu precrtano, ali više nije važno
		d.Ponisteno, d.Vazno = p, false
	}
	return true
}

// ucitajBrisanjaOcitanja čita važeću verziju svih novih očitanja iznad praga
// u komadu knjige koji zid opisuje (po istom pravilu kao površina, pa i kad
// iznad brisanja stoji automatski ispravak programa). Očitanje čija je važeća
// verzija spomenik je obrisano; obrisano pa vraćeno od osobe nije. Kad se
// knjiga ne da pročitati, očitanja vrijede kao i prije.
func (c *opisivac) ucitajBrisanjaOcitanja(verzije []ledger.Version) {
	if c.brisanjaOcitanja == nil {
		c.brisanjaOcitanja = map[string]*Ponistenje{}
	}
	ids := c.novaOcitanjaBezBrisanja(verzije)
	if len(ids) == 0 {
		return
	}
	var vazece map[string]ledger.Version
	if c.s.rec != nil {
		vazece, _ = repository.VazeceVerzijeOcitanja(c.ctx, c.s.rec, ids) // bez knjige očitanja vrijede
	}
	for _, id := range ids {
		c.brisanjaOcitanja[id] = nil
		if v, ok := vazece[id]; ok && v.Archived {
			c.brisanjaOcitanja[id] = c.ponistenjeOcitanja(v)
		}
	}
}

// novaOcitanjaBezBrisanja su zapisi novih očitanja iznad praga u komadu knjige
// čije brisanje zid još nije pročitao, svaki jednom
func (c *opisivac) novaOcitanjaBezBrisanja(verzije []ledger.Version) []string {
	var ids []string
	for _, v := range verzije {
		if v.Entity != repository.EntityReadings || v.Archived || v.Supersedes != "" {
			continue
		}
		if len(v.Payload) > 0 && !c.ocitanjeIznadPragaBrzo(v) {
			continue
		}
		if _, ima := c.brisanjaOcitanja[v.EntityID]; !ima && !slices.Contains(ids, v.EntityID) {
			ids = append(ids, v.EntityID)
		}
	}
	return ids
}

// ocitanjeIznadPragaBrzo provjerava prelazi li novo očitanje prag obrane bez
// čitanja brisanja, da tisuće očitanja ispod praga ne pokreću upite u knjigu.
func (c *opisivac) ocitanjeIznadPragaBrzo(v ledger.Version) bool {
	r, ok := c.novoOcitanje(v, true)
	if !ok {
		return false
	}
	st := c.postaja(r.StationID)
	if st == nil {
		return false
	}
	faza := st.CalculateDefensePhase(*r.LevelCm)
	return faza != models.PhaseNormal && faza != models.PhaseUnknown
}

// brisanjeOcitanja je brisanje očitanja, nil dok vrijedi; redak opisan
// mimo Zadnji (bez ucitajBrisanjaOcitanja) čita knjigu za to očitanje
func (c *opisivac) brisanjeOcitanja(id string) *Ponistenje {
	if p, ima := c.brisanjaOcitanja[id]; ima {
		return p
	}
	c.ucitajBrisanjaOcitanja([]ledger.Version{{Entity: repository.EntityReadings, EntityID: id}})
	return c.brisanjaOcitanja[id]
}

// ponistenjeOcitanja opisuje spomenik očitanja: kad je nastao i tko je
// očitanje obrisao, kad to spomenik nosi
func (c *opisivac) ponistenjeOcitanja(spomenik ledger.Version) *Ponistenje {
	p := &Ponistenje{Sto: "Očitanje obrisano", Kad: spomenik.CreatedAt}
	var r models.Reading
	if json.Unmarshal(spomenik.Payload, &r) == nil && r.ObrisaoID != "" {
		p.Tko = c.ime(r.ObrisaoID)
	}
	return p
}

// vodostajDogadaja je vodostaj u događaju iznad praga. Uz vodu preko letve
// ide i naziv vrste, da dežurni zna da je voda najmanje toliko visoka.
func vodostajDogadaja(r models.Reading) string {
	if vrsta := r.VrstaIzvanRacuna(); vrsta != "" {
		return models.VodostajSPredznakom(*r.LevelCm, r.JeKota()) + ", " + vrsta
	}
	return models.VodostajSPredznakom(*r.LevelCm, r.JeKota())
}

// novoOcitanje je novo, živo očitanje letve s vodostajem koji diže stadij
// (models.Reading.VodostajZaStadij). U knjizi stoji broj kakav je upisan, pa
// se kota prvo preračuna za letvu.
func (c *opisivac) novoOcitanje(v ledger.Version, nova bool) (models.Reading, bool) {
	var r models.Reading
	if json.Unmarshal(v.Payload, &r) != nil || v.Archived || !nova || r.StationID == "" {
		return r, false
	}
	if r.Jedinica == models.JedinicaM {
		if st := c.postaja(r.StationID); st != nil {
			r.NaPovrsinu(*st)
		}
	}
	return r, r.VodostajZaStadij()
}

// novaDionica: u registru je na zidu samo novi zapis; izmjena i brisanje
// nisu redak
func (c *opisivac) novaDionica(d *Dogadjaj, v ledger.Version, nova bool) bool {
	if !nova || v.Archived {
		return false
	}
	var sec models.Section
	if json.Unmarshal(v.Payload, &sec) != nil {
		return false
	}
	d.Sektor, d.AreaID, d.Naslov, d.Tekst, d.Link = sec.SectorID, sec.AreaID, "Nova dionica u registru", sec.Code+" · "+sec.EffectiveDescription(), "/sections/"+sec.Code
	return true
}

// novoSkladiste: kao kod dionice, samo novo skladište
func (c *opisivac) novoSkladiste(d *Dogadjaj, v ledger.Version, nova bool) bool {
	if !nova || v.Archived {
		return false
	}
	var sk models.Skladiste
	if json.Unmarshal(v.Payload, &sk) != nil {
		return false
	}
	d.Sektor, d.AreaID, d.Naslov, d.Tekst, d.Link = sk.Sektor, sk.AreaID, "Novo skladište", sk.Naziv, "/sredstva/skladista/"+sk.ID
	return true
}

// novaPostaja: samo nova postaja; postaja nema sektor ni područje
func (c *opisivac) novaPostaja(d *Dogadjaj, v ledger.Version, nova bool) bool {
	if !nova || v.Archived {
		return false
	}
	var st models.Station
	if json.Unmarshal(v.Payload, &st) != nil {
		return false
	}
	d.Naslov, d.Tekst, d.Link = "Nova letva", st.Name, "/stations/"+st.ID.String()
	return true
}

// noviObjekt: samo novi objekt u registru
func (c *opisivac) noviObjekt(d *Dogadjaj, v ledger.Version, nova bool) bool {
	if !nova || v.Archived {
		return false
	}
	var st models.Structure
	if json.Unmarshal(v.Payload, &st) != nil {
		return false
	}
	d.Sektor, d.AreaID, d.Naslov, d.Tekst, d.Link = st.SectorID, st.AreaID, "Novi objekt u registru", st.Name, "/structures/"+st.ID.String()
	return true
}

// opisiPrijavu: prijava s terena na zidu je njezina objava i njezino
// rješenje (zatvaranje predmeta), svaki jednom; urudžba i druge kasnije
// verzije nisu novi redak. Sve četiri vrste, a vrsta „Prijava” je
// istaknuta. Nacrt i prijava prenesena iz ranije evidencije (BP16) ne idu
// na zid. Redak nosi prijavu jer ga vidi samo tko smije čitati tu prijavu
// (Odluke (8. 10. 2026.), pitanje 20). Kad je sažimanje knjige obrisalo
// verziju objave, redak objave (i isticanje vrste „Prijava”) se gubi
// (objavaU); redak rješenja tada nosi verzija koja je ostala, s njezinim
// vremenom.
func (c *opisivac) opisiPrijavu(d *Dogadjaj, v ledger.Version, _ bool) bool {
	var p models.PrijavaSTerena
	if json.Unmarshal(v.Payload, &p) != nil || v.Archived || !p.Objavljena() || p.Rekonstrukcija {
		return false
	}
	d.Sektor, d.AreaID, d.Tko, d.Link, d.prijava = p.Sektor, p.AreaID, p.Ime, "/prijave/"+p.ID, &p
	objava, rjesenje := c.verzijePrijave(v.EntityID)
	switch v.VersionID {
	case rjesenje:
		d.Naslov, d.Tekst = naslovRjesenja(p.Vrsta), p.Oznaka()+": "+p.Naslov
		if p.Rijesio != "" {
			d.Tko = p.Rijesio
		}
	case objava:
		d.Naslov, d.Tekst, d.Vazno = p.VrstaLabel()+" s terena "+p.Oznaka(), p.Naslov, p.Vrsta == models.PrijavaPrijava
		if m := p.Mjesto(); m != "" {
			d.Tekst += " · " + m
		}
	default:
		return false
	}
	return true
}

// naslovRjesenja: redak rješenja nosi vrstu prijave, u njezinu rodu, jer je
// „Prijava” zasebna vrsta i riješeni zahtjev nije riješena prijava
func naslovRjesenja(vrsta string) string {
	switch vrsta {
	case models.PrijavaObavijest:
		return "Riješena obavijest s terena"
	case models.PrijavaIzvjesce:
		return "Riješeno izvješće s terena"
	case models.PrijavaZahtjev:
		return "Riješen zahtjev s terena"
	}
	return "Riješena prijava s terena"
}

// verzijePrijave čita povijest prijave jednom po zidu i vraća verziju
// objave i verziju rješenja; prazno kad ih nema ili se povijest ne može
// pročitati
func (c *opisivac) verzijePrijave(id string) (objava, rjesenje string) {
	if c.prijave == nil {
		c.prijave = map[string][2]string{}
	}
	if v, ok := c.prijave[id]; ok {
		return v[0], v[1]
	}
	povijest, _ := c.s.rec.History(c.ctx, repository.EntityPrijave, id)
	objava, rjesenje = dogadjajiPrijave(povijest)
	c.prijave[id] = [2]string{objava, rjesenje}
	return objava, rjesenje
}

// dogadjajiPrijave nalazi u povijesti prijave (najnovija verzija prva)
// verziju objave i verziju rješenja: verziju u kojoj je prijava postala
// objavljena, odnosno riješena, prema verziji prije nje (prethodnicaPrijave)
func dogadjajiPrijave(povijest []ledger.Version) (objava, rjesenje string) {
	povijest = bezNezavrijedjelih(povijest)
	verzije := make(map[string]*models.PrijavaSTerena, len(povijest))
	for _, v := range povijest {
		var p models.PrijavaSTerena
		if json.Unmarshal(v.Payload, &p) == nil {
			verzije[v.VersionID] = &p
		} else {
			verzije[v.VersionID] = nil
		}
	}
	sazeta := prazninaSazimanja(povijest)
	for i, v := range povijest {
		p := verzije[v.VersionID]
		if v.Archived || p == nil {
			continue
		}
		prije, ok := prethodnicaPrijave(povijest, i, verzije, sazeta)
		if !ok {
			continue
		}
		if objavaU(v, p, prije, verzije) {
			objava = v.VersionID
		}
		if prijelazPrijave(p, prije, models.PrijavaSTerena.Rijesena) {
			rjesenje = v.VersionID
		}
	}
	return objava, rjesenje
}

// bezNezavrijedjelih je povijest bez ispravaka koji nikad nisu vrijedili:
// verzija je u poretku ispred one koju zamjenjuje, jer je onoj sat bio
// naprijed, pa ne nosi događaj i ne govori ništa o sažimanju. Najnovija
// verzija vrijedi, i ona na koju se nastavlja druga: tada zamijenjene ovdje
// nema.
func bezNezavrijedjelih(povijest []ledger.Version) []ledger.Version {
	zamijenjena := map[string]bool{}
	for _, v := range povijest {
		zamijenjena[v.Supersedes] = true
	}
	var out []ledger.Version
	for i, v := range povijest {
		if i == 0 || zamijenjena[v.VersionID] || v.Supersedes <= v.VersionID {
			out = append(out, v)
		}
	}
	return out
}

// prethodnicaPrijave je verzija prema kojoj se gleda prijelaz u verziji i:
// verzija koju je zamijenila. Kad nje nema, a mogla je nestati sažimanjem
// knjige (prazninaSazimanja), to je prva starija verzija koja je ostala, a
// kad ni nje nema, prijelaz nosi i (povijest sažeta od početka). Inače je
// nedostajuća verzija obrisana s oglasne ploče na ovom čvoru, a s njom i
// događaj, pa ga i ne smije ponoviti s kasnijim vremenom (ok=false).
// Prethodnica iz budućnosti nije obrisana: računala je nisu primila. Nil
// znači da prethodnice nema ili se ne može pročitati.
func prethodnicaPrijave(povijest []ledger.Version, i int, verzije map[string]*models.PrijavaSTerena, sazeta map[string]bool) (*models.PrijavaSTerena, bool) {
	v := povijest[i]
	if v.Supersedes == "" {
		return nil, true
	}
	if p, ima := verzije[v.Supersedes]; ima {
		return p, true
	}
	if !sazeta[v.VersionID] && v.Supersedes < v.VersionID {
		return nil, false
	}
	if i+1 < len(povijest) {
		return verzije[povijest[i+1].VersionID], true
	}
	return nil, true
}

// prazninaSazimanja javlja za svaku verziju je li njezina prethodnica, kad
// je nema, mogla nestati sažimanjem knjige. Sažimanje (ledger.Compact) od
// starijih verzija čuva samo zadnju verziju svakog čvora u kanalu, pa uz
// sažetu prethodnicu ne ostaje starija verzija čvora i kanala verzije koja
// ju je zamijenila; brisanje s oglasne ploče briše jednu verziju, a starije
// verzije istog čvora ostavlja. Tako prijava objavljena na jednom čvoru, a
// riješena na drugom, i nakon sažimanja ostaje na zidu kao riješena.
func prazninaSazimanja(povijest []ledger.Version) map[string]bool {
	out := make(map[string]bool, len(povijest))
	vidjeno := map[string]bool{}
	for i := len(povijest) - 1; i >= 0; i-- {
		k := ledger.FrontierKey(povijest[i].NodeID, povijest[i].Channel)
		out[povijest[i].VersionID] = !vidjeno[k]
		vidjeno[k] = true
	}
	return out
}

// objavaU javlja je li prijava objavljena u verziji v (sadržaja p) prema
// prethodnici prije. Kad verzije koju je v zamijenila u knjizi nema
// (sažeta, ili obrisana s ploče na drugom čvoru), objava je mogla biti u
// verziji koja je nestala. Tada v nosi objavu samo ako nije urudžbirana ni
// riješena: urudžba i rješenje upisuju se tek na objavljenu prijavu, pa
// takva verzija nije objava. Redak objave tada nestaje sa svojom verzijom,
// kao i drugi redci zida, a ne vraća se na vrh zida s vremenom kasnije
// verzije (Odluke (8. 10. 2026.), pitanje 20).
func objavaU(v ledger.Version, p, prije *models.PrijavaSTerena, verzije map[string]*models.PrijavaSTerena) bool {
	if _, ima := verzije[v.Supersedes]; v.Supersedes != "" && !ima && (p.Urudzbirana() || p.Rijesena()) {
		return false
	}
	return prijelazPrijave(p, prije, models.PrijavaSTerena.Objavljena)
}

// prijelazPrijave javlja je li stanje prijave nastupilo u verziji p: u p
// vrijedi, a u prethodnici nije (ili prethodnice nema)
func prijelazPrijave(p, prije *models.PrijavaSTerena, stanje func(models.PrijavaSTerena) bool) bool {
	return stanje(*p) && (prije == nil || !stanje(*prije))
}

// dolazakPoteza opisuje ulaz poteza koji ima izlaz. Zaprimljena roba na
// putu je „Zaprimljeno”, s mjestom odakle je poslana. Ulaz prijenosa iz
// skladišta drugog sektora upisan odjednom, prije robe na putu, na zidu
// ciljnog sektora je istaknuta obavijest „Prijenos iz Sektora X”, s
// izvornim skladištem: ciljni sektor tako sazna za upis koji nije tražio
// (Odluke (8. 10. 2026.), pitanje 11).
func (c *opisivac) dolazakPoteza(p models.Promet, d Dogadjaj) Dogadjaj {
	if p.Kolicina <= 0 || p.VezaID == "" || (p.Vrsta != models.PrometPrijenos && p.Vrsta != models.PrometPovrat && p.Vrsta != models.PrometIzdano) {
		return d
	}
	sektor, skladiste, naPut := c.izlazPrijenosa(p.VezaID)
	switch {
	case naPut:
		d.Naslov, d.Tekst = "Zaprimljeno", d.Tekst+c.odakle(skladiste)
	case p.Vrsta == models.PrometPrijenos && sektor != "" && sektor != p.Sektor:
		d.Naslov, d.Vazno, d.Tekst = "Prijenos iz Sektora "+sektor, true, d.Tekst+c.odakle(skladiste)
	}
	return d
}

// odakle je „ · iz skladišta” izlaza poteza ili „ · s terena”; skladište
// koje ovaj čvor ne zna ostaje bez imena
func (c *opisivac) odakle(skladisteID string) string {
	if skladisteID == "" {
		return " · s terena"
	}
	if sk := c.skladiste(skladisteID); sk != nil {
		return " · iz " + sk.Naziv
	}
	return ""
}

// izlazPrijenosa: sektor i skladište izlaza istog poteza, iz kojeg se šalje;
// prazno kad ga ovaj čvor nema. Traži se po indeksu veze, jer se zove za
// svaki ulaz prijenosa koji zid pročita.
func (c *opisivac) izlazPrijenosa(veza string) (sektor, skladisteID string, naPut bool) {
	if c.s.mts == nil {
		return "", "", false
	}
	sektor, skladisteID, naPut, err := c.s.mts.IzvorPoteza(c.ctx, veza)
	if err != nil {
		return "", "", false
	}
	return sektor, skladisteID, naPut
}

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// obranaSektora: koliko je dionica sektora sada u obrani i najviši stadij
// koji vrijedi — iz ovjerenih akata, a za dionice bez akata iz zatečenih
// epizoda. Izvori koji se ne daju pročitati vraćaju se imenom, da traka ne
// pokaže preventivnu obranu kad se zapravo ne zna.
func (s *ZidService) obranaSektora(ctx context.Context, sektor string) (int, models.DefensePhase, []string) {
	stanja, okAkti := s.procitajStanjaAkata(ctx, sektor)
	okEpizode := s.dodajEpizodeSektora(ctx, sektor, stanja)
	var nedostaje []string
	if !okAkti {
		nedostaje = append(nedostaje, "akti obrane")
	}
	if !okEpizode {
		nedostaje = append(nedostaje, "ranija proglašenja")
	}
	broj, stadij := zbrojiObranuSektora(stanja)
	return broj, stadij, nedostaje
}

func (s *ZidService) procitajStanjaAkata(ctx context.Context, sektor string) (map[string]models.StanjeObrane, bool) {
	if s.stanjaSektora == nil {
		return map[string]models.StanjeObrane{}, true
	}
	st, err := s.stanjaSektora(ctx, sektor, time.Now())
	if err != nil {
		log.Printf("zid: stanje obrane sektora %s iz akata: %v", sektor, err)
		return map[string]models.StanjeObrane{}, false
	}
	if st == nil {
		return map[string]models.StanjeObrane{}, true
	}
	return st, true
}

func (s *ZidService) dodajEpizodeSektora(ctx context.Context, sektor string, stanja map[string]models.StanjeObrane) bool {
	if s.episodes == nil {
		return true
	}
	ep, err := s.episodes.OpenEpisodesInSector(ctx, sektor)
	if err != nil {
		log.Printf("zid: otvorene epizode obrane sektora %s: %v", sektor, err)
		return false
	}
	for _, e := range ep {
		if _, izAkata := stanja[e.SectionCode]; !izAkata {
			stanja[e.SectionCode] = models.StanjeObrane{Aktivni: []models.AktivniStadij{{Stupanj: e.Phase}}}
		}
	}
	return true
}

func zbrojiObranuSektora(stanja map[string]models.StanjeObrane) (int, models.DefensePhase) {
	broj, stadij := 0, models.PhaseNormal
	for _, st := range stanja {
		if !st.Traje() {
			continue
		}
		broj++
		if st.Najvisi().Severity() > stadij.Severity() {
			stadij = st.Najvisi()
		}
	}
	return broj, stadij
}

// ObranaTraje javlja je li na ovom računalu igdje proglašen stadij obrane:
// na barem jednoj dionici traje stadij iz ovjerenih akata, ili, na dionici
// bez akata, zatečena epizoda (isto pravilo kao obranaSektora, za sve
// sektore). Kad se stanje ne da pročitati, odgovor je da obrana traje, jer
// onda prijenos karte preko interneta samo pričeka.
func (s *ZidService) ObranaTraje(ctx context.Context) bool {
	stanja := map[string]models.StanjeObrane{}
	if s.stanjaSektora != nil {
		st, err := s.stanjaSektora(ctx, "", time.Now())
		if err != nil {
			return true
		}
		stanja = st
	}
	for _, st := range stanja {
		if st.Traje() {
			return true
		}
	}
	if s.episodes == nil {
		return false
	}
	otvorene, err := s.episodes.OtvoreneDionice(ctx)
	if err != nil {
		return true
	}
	for _, d := range otvorene {
		if _, izAkata := stanja[d]; !izAkata {
			return true
		}
	}
	return false
}

// StanjeObrane je traka stanja na naslovnoj: po sektoru koji osoba vidi
type StanjeObrane struct {
	Sektor               string
	Centar               string
	Dnevnik              *models.Journal // otvoren dnevnik COP-a
	Stadij               models.DefensePhase
	DionicaUObr          int
	Dezurni              string
	DanasIzvjesca        int
	Sektorsko            bool
	NaTerenu             []string // „4 000 kom vreća 50x80 (napunjeno)“
	ObranaNeprocitana    bool     // akti ili epizode obrane nisu se dali pročitati
	ObranaNedostaje      []string // koji izvor obrane nije pročitan
	DnevnikNeprocitan    bool     // dnevnik COP-a nije se dao pročitati
	SektorskoNeprocitano bool     // sektorska izvješća nisu se dala pročitati
}

// Stanje slaže traku za sektore koje osoba vidi
func (s *ZidService) Stanje(ctx context.Context, perms *models.UserPermissions, sektori []models.Sector, izvjesca *IzvjescaService, mts *MtsService) []StanjeObrane {
	if perms == nil {
		return nil
	}
	podrucja := s.podrucjaPoSektoru()
	var out []StanjeObrane
	danas := pocetakDana(time.Now().In(models.Zagreb))
	for _, sk := range sektori {
		if sk.ID == "DIREKCIJA" || !s.vidiStanje(perms, sk.ID, podrucja) {
			continue
		}
		st := StanjeObrane{Sektor: sk.ID, Centar: sk.CenterCop, Stadij: models.PhaseNormal}
		st.Dnevnik, st.Dezurni, st.DnevnikNeprocitan = s.dnevnikSektora(ctx, sk.ID)
		st.DionicaUObr, st.Stadij, st.ObranaNedostaje = s.obranaSektora(ctx, sk.ID)
		st.ObranaNeprocitana = len(st.ObranaNedostaje) > 0
		s.izvjescaSektora(ctx, izvjesca, sk.ID, danas, &st)
		st.NaTerenu = s.sredstvaNaTerenuSektora(ctx, mts, sk.ID)
		out = append(out, st)
	}
	return out
}

func (s *ZidService) dnevnikSektora(ctx context.Context, sektor string) (*models.Journal, string, bool) {
	if s.journals == nil {
		return nil, "", false
	}
	dnevnici, err := s.journals.ListCOPJournals(ctx, sektor)
	if err != nil {
		log.Printf("zid: dnevnik COP-a sektora %s: %v", sektor, err)
		return nil, "", true
	}
	if j := izaberiOtvoreniDnevnikCOP(dnevnici); j != nil {
		return j, j.DezurniIme, false
	}
	return nil, "", false
}

// izaberiOtvoreniDnevnikCOP bira otvoreni dnevnik COP-a sektora (popis ide
// od novijeg): prednost ima dnevnik u kojem netko dežura, a ako dežura u
// više njih ili ni u jednom, noviji.
func izaberiOtvoreniDnevnikCOP(dnevnici []models.Journal) *models.Journal {
	var prvi *models.Journal
	for i := range dnevnici {
		j := &dnevnici[i]
		if j.EndedAt != nil || j.Reconstruction {
			continue
		}
		if j.DezurniIme != "" {
			return j
		}
		if prvi == nil {
			prvi = j
		}
	}
	return prvi
}

func (s *ZidService) izvjescaSektora(ctx context.Context, izvjesca *IzvjescaService, sektor string, danas time.Time, st *StanjeObrane) {
	if izvjesca == nil {
		return
	}
	st.DanasIzvjesca = brojPredanihIzvjescaDana(ctx, izvjesca, sektor, danas)
	st.Sektorsko, st.SektorskoNeprocitano = imaSektorskoDana(ctx, izvjesca, sektor, danas)
}

func brojPredanihIzvjescaDana(ctx context.Context, izvjesca *IzvjescaService, sektor string, danas time.Time) int {
	sve, err := izvjesca.IzvjescaDana(ctx, sektor, danas)
	if err != nil {
		log.Printf("zid: dnevna izvješća sektora %s: %v", sektor, err)
		return 0
	}
	n := 0
	for _, iz := range sve {
		if iz.Predano() {
			n++
		}
	}
	return n
}

func imaSektorskoDana(ctx context.Context, izvjesca *IzvjescaService, sektor string, danas time.Time) (ima, neprocitano bool) {
	sekt, err := izvjesca.ListSektorska(ctx, sektor)
	if err != nil {
		log.Printf("zid: sektorska izvješća sektora %s: %v", sektor, err)
		return false, true
	}
	for _, x := range sekt {
		if x.Dan.Equal(danas) {
			return true, false
		}
	}
	return false, false
}

func (s *ZidService) sredstvaNaTerenuSektora(ctx context.Context, mts *MtsService, sektor string) []string {
	if mts == nil {
		return nil
	}
	teren, err := mts.NaTerenu(ctx, "", sektor)
	if err != nil {
		log.Printf("zid: sredstva na terenu sektora %s: %v", sektor, err)
		return nil
	}
	zbroj, red := zbrojiSredstvaTerena(teren)
	c := &opisivac{s: s, ctx: ctx, vrste: map[string]*models.VrstaSredstva{}}
	var out []string
	for _, k := range red {
		if zbroj[k] == 0 {
			continue
		}
		vrsta, oblik, _ := strings.Cut(k, "|")
		t := kolicinaTekst(zbroj[k]) + " " + c.jedinica(vrsta) + " " + c.vrsta(vrsta)
		if oblik != "" {
			t += " (" + models.OblikNaziv(oblik) + ")"
		}
		out = append(out, t)
	}
	return out
}

func zbrojiSredstvaTerena(teren []models.Stanje) (map[string]float64, []string) {
	zbroj := map[string]float64{}
	var red []string
	for _, t := range teren {
		k := t.VrstaID + "|" + t.Oblik
		if _, ok := zbroj[k]; !ok {
			red = append(red, k)
		}
		zbroj[k] += t.Kolicina
	}
	sort.Strings(red)
	return zbroj, red
}

// Mirno javlja da je stanje pročitano i u sektoru nema obrane, otvorenog dnevnika ni sredstava
func (s StanjeObrane) Mirno() bool {
	return !s.ObranaNeprocitana && !s.DnevnikNeprocitan && s.Dnevnik == nil && s.DionicaUObr == 0 && len(s.NaTerenu) == 0
}

// ErrNijeSPloce: verzija ne pripada nijednom zapisu koji oglasna ploča
// prikazuje, pa se s nje ni ne briše
var ErrNijeSPloce = errors.New("iz Događanja se brišu samo retci koji se u njima prikazuju, i to ne promjene računa i zaduženja")

// ObrisiDogadjaj briše zapis s oglasne ploče, tj. tu verziju iz knjige;
// smije uprava organizacije, i samo kad je prekidač uključen (provjerava
// rukovatelj). Briše se samo verzija zapisa koji ploča prikazuje, a ne bilo
// koja verzija iz knjige. Verzije računa i zaduženja (modul Djelatnici) se
// ne brišu: iz njih se slaže povijest zaduženja i tko je kada imao koju
// ulogu.
func (s *ZidService) ObrisiDogadjaj(ctx context.Context, perms *models.UserPermissions, versionID string) error {
	if perms == nil || !perms.IsGlobalAdmin {
		return ErrUnauthorized
	}
	v, err := s.rec.Verzije(ctx, []string{versionID})
	if err != nil {
		return err
	}
	if len(v) > 0 && (modulEntiteta(v[0].Entity) == "" || modulEntiteta(v[0].Entity) == ModulDjelatnici) {
		return ErrNijeSPloce
	}
	if len(v) > 0 {
		if err := s.zadnjaSeNeBrise(ctx, v[0]); err != nil {
			return err
		}
	}
	return s.rec.DeleteVersionUz(ctx, versionID, func(tx *sql.Tx, ver ledger.Version) error {
		return repository.ProvjeriBrisanjeVerzije(ctx, tx, ver)
	})
}

// zadnjaSeNeBrise odbija brisanje zadnje verzije zapisa koju program
// pokazuje, i kad je u knjizi iza nje verzija koju ne pokazuje. Razlozi su
// isti kao u ledger.Recorder.DeleteVersion.
func (s *ZidService) zadnjaSeNeBrise(ctx context.Context, v ledger.Version) error {
	zadnja, err := repository.ZadnjaZaPovrsinu(ctx, s.rec, v)
	switch {
	case err != nil || !zadnja:
		return err
	case v.Archived:
		return ledger.ErrZapisOBrisanju
	}
	return ledger.ErrVazecaVerzija
}
