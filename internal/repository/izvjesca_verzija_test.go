package repository

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// IzvjescaRepository.Save i SektorskaIzvjescaRepository.Save u istoj
// transakciji provjeravaju ZatekaoVerziju i ne dopuštaju prepisivanje.
func TestSaveIzvjescaProvjeravaVerzijuUTransakciji(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "izv-ver.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "test-cvor")
	dRepo := NewIzvjescaRepository(baza, rec)
	sRepo := NewSektorskaIzvjescaRepository(baza, rec)
	dan := time.Date(2026, 4, 10, 0, 0, 0, 0, models.Zagreb)

	// Dnevno: novo, sukob praznog dana, sukob stare verzije
	nula := time.Time{}
	d1 := &models.DnevnoIzvjesce{
		SectionCode: "P.1.1", Dan: dan, Stadij: models.PhaseNormal,
		Sadrzaj: models.IzvjesceSadrzaj{Pregled: "Prvi"}, Izradio: "Ana Anić",
		ZatekaoVerziju: &nula,
	}
	if err := dRepo.Save(ctx, d1); err != nil {
		t.Fatal(err)
	}
	staraD := *d1.ZatekaoVerziju
	if !staraD.Equal(d1.UpdatedAt) {
		t.Fatalf("ZatekaoVerziju nije osvježen: %v vs %v", staraD, d1.UpdatedAt)
	}

	var sukob *ErrIzvjescePromijenjeno
	nula2 := time.Time{}
	dDupli := &models.DnevnoIzvjesce{SectionCode: "P.1.1", Dan: dan, ZatekaoVerziju: &nula2}
	if err := dRepo.Save(ctx, dDupli); !errors.As(err, &sukob) || sukob.ID != d1.ID || !strings.Contains(err.Error(), "Ana Anić") {
		t.Fatalf("očekivan sukob za isti dan: %v", err)
	}

	d1.Sadrzaj.Pregled = "Drugi"
	if err := dRepo.Save(ctx, d1); err != nil {
		t.Fatal(err)
	}
	dStari := &models.DnevnoIzvjesce{ID: d1.ID, SectionCode: "P.1.1", Dan: dan, ZatekaoVerziju: &staraD}
	if err := dRepo.Save(ctx, dStari); !errors.As(err, &sukob) || !strings.Contains(err.Error(), "u međuvremenu promijenjeno") {
		t.Fatalf("očekivan sukob stare verzije dnevnog: %v", err)
	}

	// Sektorsko: novo, sukob praznog dana, sukob stare verzije
	nulaS := time.Time{}
	s1 := &models.SektorskoIzvjesce{
		Sektor: "P", Dan: dan,
		Sadrzaj: models.SektorskiSadrzaj{Napomena: "Prva"}, ZatekaoVerziju: &nulaS,
	}
	if err := sRepo.Save(ctx, s1); err != nil {
		t.Fatal(err)
	}
	staraS := *s1.ZatekaoVerziju

	nulaS2 := time.Time{}
	sDupli := &models.SektorskoIzvjesce{Sektor: "P", Dan: dan, ZatekaoVerziju: &nulaS2}
	if err := sRepo.Save(ctx, sDupli); !errors.As(err, &sukob) || sukob.ID != s1.ID || !strings.Contains(err.Error(), "već postoji (zadnji upis: ") {
		t.Fatalf("očekivan sukob bez imena autora za sektorsko: %v", err)
	}

	s1.Sadrzaj.Napomena = "Druga"
	if err := sRepo.Save(ctx, s1); err != nil {
		t.Fatal(err)
	}
	sStari := &models.SektorskoIzvjesce{ID: s1.ID, Sektor: "P", Dan: dan, ZatekaoVerziju: &staraS}
	if err := sRepo.Save(ctx, sStari); !errors.As(err, &sukob) {
		t.Fatalf("očekivan sukob stare verzije sektorskog: %v", err)
	}

	// Eksplicitni ID koji još ne postoji prolazi kroz granu sql.ErrNoRows
	nulaD3 := time.Time{}
	dNovID := &models.DnevnoIzvjesce{ID: "d-nov-id", SectionCode: "P.1.2", Dan: dan, ZatekaoVerziju: &nulaD3}
	if err := dRepo.Save(ctx, dNovID); err != nil {
		t.Fatalf("novi ID dnevnog: %v", err)
	}
	nulaS3 := time.Time{}
	sNovID := &models.SektorskoIzvjesce{ID: "s-nov-id", Sektor: "Q", Dan: dan, ZatekaoVerziju: &nulaS3}
	if err := sRepo.Save(ctx, sNovID); err != nil {
		t.Fatalf("novi ID sektorskog: %v", err)
	}

	// Otkazani kontekst u provjeri verzije vraća grešku
	tx, err := baza.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	otkazan, cancel := context.WithCancel(ctx)
	cancel()
	if err := provjeriVerzijuDnevnogTx(otkazan, tx, d1, true); err == nil {
		t.Error("očekivana greška dnevnog (novo)")
	}
	if err := provjeriVerzijuDnevnogTx(otkazan, tx, d1, false); err == nil {
		t.Error("očekivana greška dnevnog (postojeće)")
	}
	if err := provjeriVerzijuSektorskogTx(otkazan, tx, s1, true); err == nil {
		t.Error("očekivana greška sektorskog (novo)")
	}
	if err := provjeriVerzijuSektorskogTx(otkazan, tx, s1, false); err == nil {
		t.Error("očekivana greška sektorskog (postojeće)")
	}
	if err := upisiIzvjesceTx(otkazan, tx, rec, izvjesceUpsert, "upis", "", EntityDnevnaIzvjesca, d1.ID, d1, nil); err == nil {
		t.Error("očekivana greška upisa izvješća uz otkazan kontekst")
	}
	_ = tx.Rollback()

	// Save s otkazanim kontekstom i Save s JournalID (kanal dnevnika)
	if err := dRepo.Save(otkazan, d1); err == nil {
		t.Error("očekivana greška Save dnevnog uz otkazan kontekst")
	}
	if err := sRepo.Save(otkazan, s1); err == nil {
		t.Error("očekivana greška Save sektorskog uz otkazan kontekst")
	}
	dKanal := &models.DnevnoIzvjesce{JournalID: "j-test", SectionCode: "P.1.3", Dan: dan}
	if err := dRepo.Save(ctx, dKanal); err != nil {
		t.Fatalf("dnevno s JournalID: %v", err)
	}
	// Dupli (section_code, dan) bez ZatekaoVerziju pada na upisu u bazu
	if err := dRepo.Save(ctx, &models.DnevnoIzvjesce{SectionCode: "P.1.3", Dan: dan}); err == nil {
		t.Error("očekivana greška upisa za isti (section_code, dan)")
	}
	sKanal := &models.SektorskoIzvjesce{JournalID: "j-test", Sektor: "R", Dan: dan}
	if err := sRepo.Save(ctx, sKanal); err != nil {
		t.Fatalf("sektorsko s JournalID: %v", err)
	}
	if err := sRepo.Save(ctx, &models.SektorskoIzvjesce{Sektor: "R", Dan: dan}); err == nil {
		t.Error("očekivana greška upisa za isti (sektor, dan)")
	}
}
