package web

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Brojevi i letve u ovim provjerama su izmišljeni.

// Zapamćen odgovor sita prestaje vrijediti čim se ručne oznake kvara letve
// promijene: oznaka stavljena ovdje, oznaka koja je stigla razmjenom s
// drugog računala, zatvorena i obrisana. Bez toga bi stranica do pet minuta
// pokazivala kvar kao mjerenje.
func TestSitoNeVrijediNakonPromjeneOznake(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(11 * time.Hour)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", dan.Add(-70*time.Hour), izdano, mirno(120))
	r.satno("gornja", dan.Add(-70*time.Hour), izdano, mirno(60))
	b := &brojiloSita{SitoOcitanja: r.sito}
	r.h.SetSito(func() SitoOcitanja { return b })
	rec := ledger.New(r.baza, "ovdje")
	oznake := repository.NewKvarUredjajaRepository(r.baza, rec)
	r.h.SetStanjeSita(stanjeOznaka(func() *repository.KvarUredjajaRepository { return oznake }, r.h.readings.CekanjeRucnog))
	ctx := context.Background()
	pitaj := func(korak string, zelim int) []models.Reading {
		t.Helper()
		rs, err := r.h.mjerenja(ctx, r.postaje["srednja"], dan.Add(9*time.Hour), izdano)
		if err != nil {
			t.Fatalf("%s: %v", korak, err)
		}
		if b.pitano != zelim {
			t.Errorf("%s: sito pitano %d puta, želim %d", korak, b.pitano, zelim)
		}
		return rs
	}
	if rs := pitaj("prvo otvaranje", 1); len(rs) != 3 {
		t.Fatalf("mjerenja bez oznake %d, želim tri", len(rs))
	}
	pitaj("drugo otvaranje", 1)

	k := &models.KvarUredjaja{Letva: "srednja", Od: dan.Add(9 * time.Hour), Oznacio: "Ivo Proba"}
	if err := oznake.Oznaci(ctx, k, izdano); err != nil {
		t.Fatal(err)
	}
	if rs := pitaj("nova oznaka", 2); len(rs) != 0 {
		t.Errorf("pod oznakom je prošlo %d mjerenja", len(rs))
	}
	pitaj("oznaka bez promjene", 2)
	if _, err := oznake.Zatvori(ctx, k.ID, "Ivo Proba", "", dan.Add(10*time.Hour)); err != nil {
		t.Fatal(err)
	}
	pitaj("zatvorena oznaka", 3)
	if _, err := oznake.Obrisi(ctx, k.ID); err != nil {
		t.Fatal(err)
	}
	if rs := pitaj("obrisana oznaka", 4); len(rs) != 3 {
		t.Errorf("mjerenja nakon brisanja oznake %d, želim tri", len(rs))
	}

	// oznaka s drugog računala stiže razmjenom, mimo repozitorija ovdje
	tudja := models.KvarUredjaja{ID: uuid.NewString(), Letva: "srednja", Od: dan.Add(9 * time.Hour),
		Oznacio: "Ana Anić", CreatedAt: izdano, UpdatedAt: izdano}
	sadrzaj, err := json.Marshal(tudja)
	if err != nil {
		t.Fatal(err)
	}
	vid, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	v := ledger.Version{VersionID: vid.String(), Entity: repository.EntityKvaroviUredjaja, EntityID: tudja.ID,
		NodeID: "drugo", Payload: sadrzaj, CreatedAt: izdano, SchemaVersion: 1}
	if _, err := rec.Apply(ctx, []ledger.Version{v}); err != nil {
		t.Fatal(err)
	}
	if err := repository.ApplyVersions(ctx, r.baza, rec, []ledger.Version{v}); err != nil {
		t.Fatal(err)
	}
	if rs := pitaj("oznaka stigla razmjenom", 5); len(rs) != 0 {
		t.Errorf("pod oznakom s drugog računala prošlo je %d mjerenja", len(rs))
	}
}

// Čekanje ručnog očitanja koje počne ili završi (ručno očitanje stiglo)
// traži novi odgovor sita. Kad se oznake i čekanje ne daju pročitati, sito
// se pita svaki put, a taj odgovor se ne pamti: ne prepisuje zapamćeni, pa
// kad je stanje opet čitljivo i isto, vrijedi zapamćeni.
func TestSitoNeVrijediNakonPromjeneCekanja(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(11 * time.Hour)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", dan.Add(-70*time.Hour), izdano, mirno(120))
	b := &brojiloSita{SitoOcitanja: r.sito}
	r.h.SetSito(func() SitoOcitanja { return b })
	var cekanje models.CekanjeRucnog
	var greska error
	r.h.SetStanjeSita(stanjeOznaka(func() *repository.KvarUredjajaRepository { return nil },
		func(context.Context, string, time.Time) (models.CekanjeRucnog, error) { return cekanje, greska }))
	ctx := context.Background()
	pitaj := func(korak string, zelim int) {
		t.Helper()
		if _, err := r.h.mjerenja(ctx, r.postaje["srednja"], dan.Add(9*time.Hour), izdano); err != nil {
			t.Fatalf("%s: %v", korak, err)
		}
		if b.pitano != zelim {
			t.Errorf("%s: sito pitano %d puta, želim %d", korak, b.pitano, zelim)
		}
	}
	pitaj("bez čekanja", 1)
	pitaj("bez čekanja opet", 1)
	cekanje = models.CekanjeRucnog{Od: dan.Add(8 * time.Hour), Stanje: models.NakonIspada}
	pitaj("čekanje počelo", 2)
	pitaj("čekanje traje", 2)
	cekanje = models.CekanjeRucnog{}
	pitaj("ručno očitanje stiglo", 3)

	greska = errors.New("baza zauzeta")
	pitaj("stanje se ne da pročitati", 4)
	pitaj("stanje se opet ne da pročitati", 5)
	greska = nil
	pitaj("stanje opet čitljivo i isto", 5)
	cekanje = models.CekanjeRucnog{Od: dan.Add(10 * time.Hour), Stanje: models.NakonIspada}
	pitaj("novo čekanje", 6)
	pitaj("novo čekanje zapamćeno", 6)
}

// pokvarenoSito ne zna prosijati.
type pokvarenoSito struct{}

func (pokvarenoSito) Prosij(context.Context, string, time.Time, time.Time) (prognoza.Prosijano, error) {
	return prognoza.Prosijano{}, errors.New("sito se ne da pročitati")
}

// Graf u Excelu i „Zadnje mjerenje” odvojene letve gledaju mjerenja kao
// stranica: sat koji sito izbaci (skok od 1400 cm) nije mjerenje, a kad se
// sito ne da pročitati, vrijednosti nema.
func TestIzvozBezIzbacenogSata(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(12 * time.Hour)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", dan.Add(-70*time.Hour), dan.Add(11*time.Hour), mirno(120))
	r.satno("gornja", dan.Add(-70*time.Hour), dan.Add(13*time.Hour), mirno(60))
	r.upisi("srednja", izdano, 1400, models.ReadingSourceImport)
	ctx := context.Background()
	st := r.postaje["srednja"]
	m := r.h.mjerenoSatno(ctx, st, izdano, 3)
	if _, ima := m[0]; ima || m[-1] != 120 || m[-3] != 120 {
		t.Errorf("graf: %v, želim 120 cm do 11 h i bez sata izdanja", m)
	}
	if z := r.h.zadnjeMjerenje(ctx, st, izdano); !strings.HasPrefix(z, "Zadnje mjerenje: 120 cm") {
		t.Errorf("zadnje mjerenje: %q", z)
	}

	r.h.SetSito(func() SitoOcitanja { return pokvarenoSito{} })
	if m := r.h.mjerenoSatno(ctx, st, izdano, 3); len(m) != 0 {
		t.Errorf("graf uz pokvareno sito: %v", m)
	}
	if z := r.h.zadnjeMjerenje(ctx, st, izdano); z != "" {
		t.Errorf("zadnje mjerenje uz pokvareno sito: %q", z)
	}
}

// Poslužitelj stranici daje opis oznaka i čekanja, pa zapamćeni odgovor
// sita na pravoj stranici prestaje vrijediti s promjenom oznake.
func TestPosluziteljDajeStanjeSita(t *testing.T) {
	p, baza := cvorIBazaZaWeb(t, "ured-test")
	rec := ledger.New(baza, "ured-test")
	korisnici := repository.NewUserRepository(baza, rec)
	auth := service.NewAuthService(korisnici, repository.NewSessionRepository(baza))
	moduli := service.NewModuleService(repository.NewModuleRepository(baza, rec))
	s, err := NewServer("", auth, service.NewUserService(korisnici, auth, service.NewSSEBroker()), nil, nil, nil, nil, nil, nil, nil,
		moduli, nil, nil, nil, SupportContact{}, nil, nil, p, rec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.prognozeH == nil || s.prognozeH.stanjeSita == nil {
		t.Fatal("stranica Prognoze nema opis oznaka i čekanja")
	}
	if _, err := s.prognozeH.stanjeSita(context.Background(), "x-letva"); err != nil {
		t.Errorf("opis oznaka i čekanja: %v", err)
	}
}
