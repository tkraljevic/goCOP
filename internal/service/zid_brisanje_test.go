package service

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// S oglasne ploče briše se samo verzija zapisa koji ploča prikazuje. Starija
// verzija računa (o njoj ovisi povijest zaduženja) ostaje u knjizi, a zapis s
// ploče i dalje se briše.
func TestZidBriseSamoZapiseSPloce(t *testing.T) {
	z := noviZidPrijava(t)
	ana := &models.UserPermissions{IsGlobalAdmin: true, User: models.User{ID: uuid.New(), FullName: "Ana Anić", IsGlobalAdmin: true}}
	var racun []string
	for _, ime := range []string{"Ivo Ivić", "Ivo Ivić Horvat"} {
		id, err := z.rec.Record(z.ctx, z.baza, repository.EntityUsers, "korisnik-1", map[string]string{"full_name": ime})
		if err != nil {
			t.Fatal(err)
		}
		racun = append(racun, id)
	}
	if err := z.zid.ObrisiDogadjaj(z.ctx, ana, racun[0]); !errors.Is(err, ErrNijeSPloce) {
		t.Errorf("brisanje starije verzije računa: %v", err)
	}
	if v, err := z.rec.Verzije(z.ctx, racun[:1]); err != nil || len(v) != 1 {
		t.Errorf("starija verzija računa je obrisana: %v %v", v, err)
	}
	if err := z.zid.ObrisiDogadjaj(z.ctx, &models.UserPermissions{}, racun[0]); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("brisanje bez prava: %v", err)
	}

	pr := z.nova(t, models.PrijavaPrijava, "Procjeđivanje na nasipu", 42)
	z.spremi(t, pr)
	prva, err := z.rec.History(z.ctx, repository.EntityPrijave, pr.ID)
	if err != nil || len(prva) < 2 {
		t.Fatalf("povijest prijave: %v %v", prva, err)
	}
	stara := prva[len(prva)-1].VersionID
	if err := z.zid.ObrisiDogadjaj(z.ctx, ana, stara); err != nil {
		t.Errorf("brisanje zapisa s ploče: %v", err)
	}
	if v, err := z.rec.Verzije(z.ctx, []string{stara}); err != nil || len(v) != 0 {
		t.Errorf("zapis s ploče nije obrisan: %v %v", v, err)
	}
	if err := z.zid.ObrisiDogadjaj(z.ctx, ana, "nema-takve"); err == nil {
		t.Error("brisanje verzije koje nema prošlo je")
	}
}

// Zadnja verzija prijave koju program pokazuje ne briše se s ploče ni kad je
// iza nje u knjizi verzija s nemogućim vremenom, koju ne pokazuje; ista je
// poruka kao za svaku zadnju verziju. Starija se i dalje briše.
func TestZidNeBriseZadnjuPrikazanuVerziju(t *testing.T) {
	z := noviZidPrijava(t)
	ana := &models.UserPermissions{IsGlobalAdmin: true, User: models.User{ID: uuid.New(), FullName: "Ana Anić", IsGlobalAdmin: true}}
	for _, obrisana := range []bool{false, true} {
		pr := z.nova(t, models.PrijavaPrijava, "Procjeđivanje na nasipu", 42)
		if obrisana {
			if _, err := z.rec.Archive(z.ctx, z.baza, repository.EntityPrijave, pr.ID, pr); err != nil {
				t.Fatal(err)
			}
		}
		prije, err := z.rec.History(z.ctx, repository.EntityPrijave, pr.ID)
		if err != nil {
			t.Fatal(err)
		}
		kriva := *pr
		kriva.Naslov = "s nemogućim vremenom"
		sadrzaj, err := json.Marshal(kriva)
		if err != nil {
			t.Fatal(err)
		}
		var polja map[string]any
		if err := json.Unmarshal(sadrzaj, &polja); err != nil {
			t.Fatal(err)
		}
		polja["datum"] = "9999-12-31T23:30:00-05:00"
		if sadrzaj, err = json.Marshal(polja); err != nil {
			t.Fatal(err)
		}
		v := prije[0]
		v.VersionID, v.NodeID, v.Supersedes, v.Archived, v.Payload, v.CreatedAt = uuid.Must(uuid.NewV7()).String(), "drugo", "", false, sadrzaj, time.Now()
		if n, err := z.rec.Apply(z.ctx, []ledger.Version{v}); err != nil || n != 1 {
			t.Fatalf("upis u knjigu: %d (%v)", n, err)
		}
		zelim := ledger.ErrVazecaVerzija
		if obrisana {
			zelim = ledger.ErrZapisOBrisanju
		}
		if err := z.zid.ObrisiDogadjaj(z.ctx, ana, prije[0].VersionID); !errors.Is(err, zelim) {
			t.Errorf("obrisana %v: brisanje zadnje prikazane verzije: %v", obrisana, err)
		}
		if err := z.zid.ObrisiDogadjaj(z.ctx, ana, prije[len(prije)-1].VersionID); err != nil {
			t.Errorf("obrisana %v: brisanje starije verzije: %v", obrisana, err)
		}
	}
}
