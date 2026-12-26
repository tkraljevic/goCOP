package bp16

import (
	"context"
	"testing"
)

// Serija koja padne poništena je cijela, pa izvješće uvoza ne smije njezina
// očitanja brojati kao upisana; broji se tek nakon uspjelog upisa.
func TestPalaSerijaSeNeBrojiKaoUpisana(t *testing.T) {
	p := novaPrimjerica(t)
	database, deps, dir := p.database, p.deps, p.dir
	writeJSON(t, dir, "vodostaji_na_crpnim_stanicama", []map[string]any{
		{"id": 10, "crpna_stanica": 1, "datum": "2026-09-04", "vrijeme": "07:00:00", "vodostaj": 120, "napomena": "Očitao Pero Perić."},
		{"id": 11, "crpna_stanica": 1, "datum": "2026-09-05", "vrijeme": "07:00:00", "vodostaj": 125, "napomena": "Očitao Pero Perić."},
	})

	// baza odbija drugo očitanje, pa serija pada kad je prvo već obrađeno
	if _, err := database.Exec(`CREATE TRIGGER odbij_ocitanja BEFORE INSERT ON readings WHEN NEW.level_cm = 125
		BEGIN SELECT RAISE(ABORT, 'upis odbijen'); END`); err != nil {
		t.Fatal(err)
	}
	rep, err := Run(context.Background(), DirSource{Dir: dir}, deps)
	if err == nil {
		t.Fatal("pala serija mora vratiti grešku")
	}
	if rep.Fetched != 2 || rep.Inserted != 0 {
		t.Fatalf("očekivano 2 dohvaćena i 0 upisanih, dobiveno %+v", rep)
	}

	// probni prolaz samo broji, baza se ne dira
	probni := deps
	probni.DryRun = true
	if rep, err := Run(context.Background(), DirSource{Dir: dir}, probni); err != nil || rep.Inserted != 2 {
		t.Fatalf("probni prolaz: %+v, %v", rep, err)
	}
	// kad baza primi, upisano je oboje, a ponovni uvoz nema što upisati
	if _, err := database.Exec(`DROP TRIGGER odbij_ocitanja`); err != nil {
		t.Fatal(err)
	}
	if rep, err := Run(context.Background(), DirSource{Dir: dir}, deps); err != nil || rep.Inserted != 2 {
		t.Fatalf("uvoz: %+v, %v", rep, err)
	}
	if rep, err := Run(context.Background(), DirSource{Dir: dir}, deps); err != nil || rep.Inserted != 0 || rep.Skipped != 2 {
		t.Fatalf("ponovni uvoz: %+v, %v", rep, err)
	}
}
