package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// dozvolePodrucjaP su prava osobe na branjenom području u sektoru P, s
// pravima koja daje PermissionsFor (RadiUPodrucju)
func dozvolePodrucjaP(area int, uloge ...models.Role) *models.UserPermissions {
	p := dozvoleNaslovne(false, uloge...)
	p.AllowedAreas = map[int]bool{area: true}
	p.PodrucjaDuznosti = map[int]bool{area: true}
	for i := range p.User.Duties {
		p.User.Duties[i].SectorID = nizNaslovne("P")
		p.User.Duties[i].AreaID = brojNaslovne(area)
	}
	return p
}

// Nacrti akata koje rukovoditelj branjenog područja ili njegov zamjenik smije
// ovjeriti (pripremno stanje i redovna obrana njegovog područja) vide se na
// vrhu kartice „Čeka tebe”, istim retkom, poretkom i poveznicom kao na
// Naslovnoj sektora. Izvanredna obrana i drugo područje se ne vide. Osoba s
// dužnosti i u području i u sektoru isti nacrt vidi jednom. Kvar čitanja
// javlja se kroz neprocitanoNaslovne umjesto „Ništa te ne čeka.”.
// Podaci su izmišljeni.
func TestNaslovnaPodrucjeAkti(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "akti.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })

	ctx := context.Background()
	repo := repository.NewAktiRepository(baza, ledger.New(baza, "test"))
	akti := service.NewAktService(repo, nil, nil, nil, nil, nil, nil, "test")

	sad := time.Date(2026, 11, 2, 10, 0, 0, 0, models.Zagreb)
	spremiNacrt := func(id string, area int, stupanj models.DefensePhase, izradio string, vrijedi time.Time) {
		t.Helper()
		a := &models.Akt{
			ID:      id,
			Sektor:  "P",
			AreaID:  area,
			Radnja:  models.AktUspostava,
			Stupanj: stupanj,
			Status:  models.AktNacrt,
			Izradio: izradio,
			Vrijedi: vrijedi,
		}
		if err := repo.SaveAkt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	// Stariji pa noviji nacrt za BP 1 (redoslijed NaPotpis: najnoviji prvi)
	spremiNacrt("akt-prep-1", 1, models.PhasePrep, "Ana Proba", sad.Add(-2*time.Hour))
	spremiNacrt("akt-red-1", 1, models.PhaseRegular, "Ivo Proba", sad.Add(-time.Hour))
	// Izvanredna obrana BP 1 (ovjerava samo razina sektora)
	spremiNacrt("akt-izv-1", 1, models.PhaseEmergency, "Mara Proba", sad.Add(-30*time.Minute))
	// Pripremno stanje drugog područja u istom sektoru (BP 2)
	spremiNacrt("akt-prep-2", 2, models.PhasePrep, "Pero Proba", sad.Add(-15*time.Minute))

	h := &DashboardHandler{izvori: IzvoriNaslovne{
		AktiNaPotpis: akti.NaPotpis,
		Listovi: func(context.Context, *models.UserPermissions, repository.FiltarListova) ([]models.VodocuvarskiList, error) {
			return []models.VodocuvarskiList{{Ime: "Luka Proba", Datum: sad.AddDate(0, 0, -1)}}, nil
		},
	}}

	// Rukovoditelj i zamjenik branjenog područja BP 1 vide iste nacrte: redovna
	// pa pripremno (najnoviji prvi), ispred dnevnih listova; izvanrednu obranu
	// i BP 2 ne vide.
	for _, uloga := range []models.Role{models.RoleAreaLeader, models.RoleAreaDeputy} {
		perms := dozvolePodrucjaP(1, uloga)
		k := h.zaRijesitiPodrucja(ctx, perms, perms.User.Duties[0], sad)
		if len(k.Redovi) != 3 {
			t.Fatalf("%s: očekivano 3 retka (2 akta + 1 list), dobiveno %d: %+v", uloga, len(k.Redovi), k.Redovi)
		}
		r0 := redakAkta(models.Akt{ID: "akt-red-1", Radnja: models.AktUspostava, Stupanj: models.PhaseRegular, AreaID: 1, Izradio: "Ivo Proba"})
		r1 := redakAkta(models.Akt{ID: "akt-prep-1", Radnja: models.AktUspostava, Stupanj: models.PhasePrep, AreaID: 1, Izradio: "Ana Proba"})
		if k.Redovi[0] != r0 {
			t.Errorf("%s redak 0: %+v, želi %+v", uloga, k.Redovi[0], r0)
		}
		if k.Redovi[1] != r1 {
			t.Errorf("%s redak 1: %+v, želi %+v", uloga, k.Redovi[1], r1)
		}
		if !strings.Contains(k.Redovi[2].Glavno, "dnevni list čeka ovjeru") {
			t.Errorf("%s redak 2 nije dnevni list: %+v", uloga, k.Redovi[2])
		}
		for _, r := range k.Redovi {
			if r.URL == "/akti/akt-izv-1" || r.URL == "/akti/akt-prep-2" {
				t.Errorf("%s vidi tuđi ili viši nacrt: %+v", uloga, r)
			}
		}
	}

	// Osoba s dužnosti i u sektoru P i u području BP 1: isti nacrt vidi jednom
	dvije := dozvoleNaslovne(false, models.RoleSectorLeader, models.RoleAreaLeader)
	dvije.AllowedSectors = map[string]bool{"P": true}
	dvije.SektoriDuznosti = map[string]bool{"P": true}
	dvije.AllowedAreas = map[int]bool{1: true}
	dvije.PodrucjaDuznosti = map[int]bool{1: true}
	dvije.User.Duties[0].SectorID = nizNaslovne("P")
	dvije.User.Duties[1].SectorID, dvije.User.Duties[1].AreaID = nizNaslovne("P"), brojNaslovne(1)

	req := httptest.NewRequest(http.MethodGet, "/naslovna/kartica/za-rijesiti", nil)
	spoj := h.zaRijesiti(req, dvije, sad)
	broji := map[string]int{}
	for _, r := range spoj.Redovi {
		if strings.HasPrefix(r.URL, "/akti/") {
			broji[r.URL]++
		}
	}
	for _, id := range []string{"akt-prep-1", "akt-red-1", "akt-izv-1", "akt-prep-2"} {
		if n := broji["/akti/"+id]; n != 1 {
			t.Errorf("dvije dužnosti: /akti/%s viđen %d puta (želi 1), redovi=%+v", id, n, spoj.Redovi)
		}
	}

	// Kad se nacrti ne daju pročitati: bez drugih stavki -> PraznoNedostupno
	// (bez „Ništa te ne čeka.”), s drugim stavkama -> Napomena
	kvar := errors.New("baza zaključana")
	ruk := dozvolePodrucjaP(1, models.RoleAreaLeader)
	hKvar := &DashboardHandler{izvori: IzvoriNaslovne{
		AktiNaPotpis: func(context.Context, *models.UserPermissions, string) ([]models.Akt, error) {
			return nil, kvar
		},
	}}
	kPrazno := hKvar.zaRijesitiPodrucja(ctx, ruk, ruk.User.Duties[0], sad)
	if kPrazno.Prazno == nil || kPrazno.Prazno.Vrsta != PraznoNedostupno ||
		!strings.Contains(kPrazno.Prazno.Tekst, "akti na potpis") ||
		strings.Contains(kPrazno.Prazno.Tekst, "Ništa te ne čeka.") {
		t.Errorf("kvar bez drugih stavki: %+v", kPrazno.Prazno)
	}

	hDjelomicno := &DashboardHandler{izvori: IzvoriNaslovne{
		AktiNaPotpis: func(context.Context, *models.UserPermissions, string) ([]models.Akt, error) {
			return nil, kvar
		},
		Listovi: h.izvori.Listovi,
	}}
	kDjel := hDjelomicno.zaRijesitiPodrucja(ctx, ruk, ruk.User.Duties[0], sad)
	if kDjel.Broj != 1 || kDjel.Prazno != nil || !strings.Contains(kDjel.Napomena, "akti na potpis") {
		t.Errorf("kvar uz dnevne listove: broj=%d prazno=%+v napomena=%q", kDjel.Broj, kDjel.Prazno, kDjel.Napomena)
	}
}

// Pomoć više ne smije tvrditi da program rukovoditelju područja ne javlja za
// nacrt akta koji čeka ovjeru.
func TestPomocAktCekaOvjeruPodrucja(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "web", "templates", "pomoc.html"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, "Program mu ne javlja") {
		t.Error("pomoc.html još uvijek tvrdi da program rukovoditelju područja ne javlja da nacrt čeka")
	}
}
