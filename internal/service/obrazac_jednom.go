package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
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
		return redci, true, err
	}
	redci, greska := s.Provedi(ctx, u, perms, z)
	if greska == nil {
		return redci, false, nil
	}
	// isto slanje moglo je stići u isti čas: tada je zaliha već skinuta ili je
	// potez upisan između provjere i upisa
	if redci, err = s.vecProvedeno(ctx, z); err != nil || redci != nil {
		return redci, true, err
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

// spremiZahvat upisuje retke zahvata; zahvat iz obrasca s oznakom samo jednom
func (s *MtsService) spremiZahvat(ctx context.Context, z Zahvat, redci []models.Promet) error {
	if z.prviRedak == "" {
		return s.repo.SavePromet(ctx, redci)
	}
	redci[0].ID = z.prviRedak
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
	return models.Reading{StationID: rd.StationID, StructureID: rd.StructureID, MeasuredAt: rd.MeasuredAt.UTC().Truncate(time.Second),
		LevelCm: rd.LevelCm, Level2Cm: rd.Level2Cm, TempC: rd.TempC, FlowM3s: rd.FlowM3s, RainMm: rd.RainMm, Led: rd.Led, LedPosto: rd.LedPosto,
		TempNote: rd.TempNote, FlowMethod: rd.FlowMethod, FlowNote: rd.FlowNote, StructureState: rd.StructureState, Gate: rd.Gate, GatePct: rd.GatePct,
		AgHours1: rd.AgHours1, AgHours2: rd.AgHours2, AgHours3: rd.AgHours3, Observer: rd.Observer, Note: rd.Note, VrstaBiljeske: rd.VrstaBiljeske}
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
// oznakom samo jednom. Kad je već spremljena, vraća taj nacrt i vec. Novim
// fotografijama ga dopuni, a one koje već ima ne dodaje ponovno.
func (s *PrijavaService) SpremiIzObrasca(ctx context.Context, u *models.User, id, oznaka string, unos UnosPrijave, nove ...NovaFotografija) (p *models.PrijavaSTerena, vec bool, err error) {
	if id != "" || u == nil || oznaka == "" {
		p, err = s.Spremi(ctx, u, id, unos, nove...)
		return p, false, err
	}
	id = models.ZapisIzObrasca("prijava", u.ID.String(), oznaka).String()
	if p, vec, err = s.vecSpremljena(ctx, id, unos, nove); err != nil || p != nil {
		return p, vec, err
	}
	p, greska := s.spremiNovu(ctx, u, id, unos, nove)
	if !errors.Is(greska, repository.ErrPrijavaIzmijenjena) && !errors.Is(greska, repository.ErrPrijavaObjavljena) {
		return p, false, greska
	}
	// isto slanje stiglo je u isti čas i spremljeno je prije ovoga
	if p, vec, err = s.vecSpremljena(ctx, id, unos, nove); err == nil && p == nil {
		err = greska
	}
	return p, vec, err
}

// spremiNovu sprema novu prijavu pod oznakom iz obrasca. Obrisan nacrt se ne
// oživljava: ponovno poslan dobije novu oznaku.
func (s *PrijavaService) spremiNovu(ctx context.Context, u *models.User, id string, unos UnosPrijave, nove []NovaFotografija) (*models.PrijavaSTerena, error) {
	p, err := s.Nova(ctx, u)
	if err != nil {
		return nil, err
	}
	if err := upisiUnos(p, unos); err != nil {
		return nil, err
	}
	obrisana, err := s.repo.Obrisana(ctx, id)
	if err != nil {
		return nil, err
	}
	if !obrisana {
		p.ID = id
	}
	return p, s.spremiSFotografijama(ctx, p, nove)
}

// vecSpremljena vraća prijavu koja je iz istog obrasca već spremljena,
// dopunjenu novim fotografijama; prazno kad je nema
func (s *PrijavaService) vecSpremljena(ctx context.Context, id string, unos UnosPrijave, nove []NovaFotografija) (*models.PrijavaSTerena, bool, error) {
	p, err := s.repo.Get(ctx, id)
	if err != nil || p == nil {
		return nil, false, err
	}
	sad := *p
	if err := upisiUnos(&sad, unos); err != nil {
		return nil, false, err
	}
	if unos.Latitude == nil && len(p.Slike) > 0 { // mjesto je prijava uzela s fotografije
		sad.Latitude, sad.Longitude = p.Latitude, p.Longitude
	}
	nove = slices.DeleteFunc(slices.Clone(nove), func(f NovaFotografija) bool {
		return slices.ContainsFunc(p.Slike, func(sl models.SlikaPrijave) bool { return sl.Otisak == f.opis.Otisak })
	})
	if tekstPrijave(&sad) != tekstPrijave(p) || len(nove) > 0 && p.Status != models.PrijavaNacrt {
		return nil, false, porukaError{"Nacrt nije spremljen jer je iz ovog obrasca već spremljena prijava „" + p.Naslov + "”, a sad je u njemu nešto drugo. " +
			"Ako pišeš drugu prijavu, ponovno pritisni „Spremi nacrt”. Ako dopunjuješ prvu, otvori je među svojim prijavama.", ErrObrazacVecUpisan}
	}
	if len(nove) == 0 {
		return p, true, nil
	}
	return p, false, s.spremiSFotografijama(ctx, p, nove)
}
