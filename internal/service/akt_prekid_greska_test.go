package service

import (
	"context"
	"path/filepath"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Akt koji se prekida ne bira se kad se akti ne daju pročitati: greška se
// vraća, a ne prekid bez akta izvan snage
func TestAktKojiSePrekidaGreskaCitanja(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "prekid.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`ALTER TABLE akti RENAME TO nema_akata`); err != nil {
		t.Fatal(err)
	}
	s := &AktService{repo: repository.NewAktiRepository(baza, ledger.New(baza, "test"))}
	ctx := context.Background()
	a := &models.Akt{Radnja: models.AktPrekid, Stupanj: models.PhasePrep, StationID: "primjerovo"}
	if err := s.veziPrekid(ctx, a, ""); err == nil {
		t.Error("bez zadanog akta: greška čitanja nije vraćena")
	}
	if err := s.veziPrekid(ctx, a, "u1"); err == nil {
		t.Error("sa zadanim aktom: greška čitanja nije vraćena")
	}
	// ni pri ovjeri prekid se ne pušta kad se akti ne daju pročitati
	a.PrekidaAktID = "u1"
	if err := s.uspostavaJosZaPrekid(ctx, a); err == nil {
		t.Error("ovjera prekida: greška čitanja nije vraćena")
	}
	// obrazac i popis tada ne nude ništa
	if akti, err := s.AktiZaPrekid(ctx, "primjerovo", ""); err == nil || len(akti) != 0 {
		t.Errorf("akti za prekid: %v (%v)", akti, err)
	}
	if dionice, err := s.DioniceZaPrekid(ctx, "u1"); err == nil || len(dionice) != 0 {
		t.Errorf("dionice za prekid: %v (%v)", dionice, err)
	}
	if p := s.Prekidljivi(ctx, nil, []models.Akt{{ID: "u1"}}); len(p) != 0 {
		t.Errorf("„Prekini” bez pročitanih akata: %v", p)
	}
}
