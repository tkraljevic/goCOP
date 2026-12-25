package repository

import (
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
)

// Kad bilo koji dio upisa ne uspije, nacrt ostaje kakav je bio, a ponovljen
// upis uspije. Vodočuvar Marko Markić je izmišljen.
func TestPrijavaKojaSeNeUpise(t *testing.T) {
	baza, repo := bazaPrenesenih(t)
	ctx := t.Context()
	p := &models.PrijavaSTerena{UserID: "g-1", Ime: "Marko Markić", Sektor: "B", AreaID: 16, Vrsta: models.PrijavaPrijava, Naslov: "Procjeđivanje",
		Opis: "Zatečeno pri obilasku.", Datum: time.Now(), Status: models.PrijavaNacrt}
	nuzno(t, repo.Save(ctx, p))
	objavljena := func() *models.PrijavaSTerena {
		o, sad := *p, time.Now()
		o.Broj, o.Godina, o.Status, o.ObjavljenoAt = 1, sad.Year(), models.PrijavaObjavljena, &sad
		return &o
	}
	pdf := []byte("%PDF-1.4\n%%EOF\n")
	for _, okidac := range []string{
		`BEFORE UPDATE ON prijave`,
		`BEFORE INSERT ON record_versions WHEN NEW.entity = 'prijave'`,
		`BEFORE INSERT ON prijave_izvornici`,
		`BEFORE INSERT ON record_versions WHEN NEW.entity = 'prijave_izvornici'`,
	} {
		_, err := baza.Exec(`CREATE TRIGGER kvar ` + okidac + ` BEGIN SELECT RAISE(ABORT, 'kvar'); END`)
		nuzno(t, err)
		o := objavljena()
		if err := repo.Objavi(ctx, o, pdf, "sazetak"); err == nil || errors.Is(err, ErrPrijavaIzmijenjena) || !o.UpdatedAt.Equal(p.UpdatedAt) {
			t.Errorf("%s: objava %v, vrijeme %v", okidac, err, o.UpdatedAt)
		}
		if n := *p; okidac == `BEFORE UPDATE ON prijave` || okidac == `BEFORE INSERT ON record_versions WHEN NEW.entity = 'prijave'` {
			if err := repo.Save(ctx, &n); err == nil || !n.UpdatedAt.Equal(p.UpdatedAt) {
				t.Errorf("%s: spremanje %v, vrijeme %v", okidac, err, n.UpdatedAt)
			}
		}
		_, err = baza.Exec(`DROP TRIGGER kvar`)
		nuzno(t, err)
		if b, err := repo.Get(ctx, p.ID); err != nil || b.Objavljena() || !b.UpdatedAt.Equal(p.UpdatedAt) {
			t.Errorf("%s: u bazi %+v %v", okidac, b, err)
		}
	}
	if err := repo.Objavi(ctx, objavljena(), []byte("nije pdf"), "sazetak"); err == nil {
		t.Error("objavljeno bez PDF-a")
	}
	stari := *p
	nuzno(t, repo.Save(ctx, p))
	if err := repo.Save(ctx, &stari); !errors.Is(err, ErrPrijavaIzmijenjena) {
		t.Errorf("stara kopija nacrta: %v", err)
	}
	nuzno(t, repo.Objavi(ctx, objavljena(), pdf, "sazetak"))
	if err := repo.Save(ctx, p); !errors.Is(err, ErrPrijavaObjavljena) {
		t.Errorf("nacrt preko objavljene: %v", err)
	}
	nuzno(t, repo.Delete(ctx, p.ID))
	if err := repo.Save(ctx, p); !errors.Is(err, ErrPrijavaIzmijenjena) {
		t.Errorf("nacrt preko obrisane: %v", err)
	}
	baza.Close()
	if err := repo.Save(ctx, p); err == nil {
		t.Error("spremljeno u zatvorenu bazu")
	}
}
