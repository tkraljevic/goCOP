package service

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Oznaka visinskog sustava ispisuje se uz kotu vode. Nova letva prima samo
// oznake s kojima program računa, a letva koja već ima drugu oznaku zadržava
// je i dalje se može spremiti. Poznata oznaka sprema se velikim slovima.
func TestOznakaVisinskogSustava(t *testing.T) {
	const trst, hvrs = models.ZeroDatumSystemOld, models.ZeroDatumSystemNew
	stranaOznaka := `<img src=x onerror="window.__xss=1">`
	for _, slucaj := range []struct {
		opis                        string
		zatecenaStara, zatecenaNova string
		stara, nova                 string
		zeliStaru, zeliNovu         string
		odbijeno                    bool
	}{
		{opis: "nova letva, zadani sustavi"},
		{opis: "nova letva, oba poznata", stara: trst, nova: hvrs, zeliStaru: trst, zeliNovu: hvrs},
		{opis: "nova letva, zamijenjeni", stara: hvrs, nova: trst, zeliStaru: hvrs, zeliNovu: trst},
		{opis: "nova letva, mala slova", stara: " Trst ", nova: "hvrs71", zeliStaru: trst, zeliNovu: hvrs},
		{opis: "nova letva, nepoznat stari", stara: "Jadran", odbijeno: true},
		{opis: "nova letva, nepoznat novi", nova: "Jadran", odbijeno: true},
		{opis: "nova letva, oznaka HTML-a u starom", stara: stranaOznaka, nova: hvrs, odbijeno: true},
		{opis: "nova letva, oznaka HTML-a u novom", stara: trst, nova: stranaOznaka, odbijeno: true},

		{opis: "zatečena druga oznaka ostaje", zatecenaStara: "Jadran", zatecenaNova: "EVRF", stara: "Jadran", nova: "EVRF", zeliStaru: "Jadran", zeliNovu: "EVRF"},
		{opis: "zatečena s razmakom ostaje", zatecenaStara: "Jadran ", zatecenaNova: hvrs, stara: "Jadran", nova: hvrs, zeliStaru: "Jadran ", zeliNovu: hvrs},
		{opis: "prazna ne briše zatečenu", zatecenaStara: "Jadran", zatecenaNova: hvrs, zeliStaru: "Jadran", zeliNovu: hvrs},
		{opis: "zatečena se ispravlja u poznatu", zatecenaStara: "Jadran", zatecenaNova: hvrs, stara: "trst", nova: hvrs, zeliStaru: trst, zeliNovu: hvrs},
		{opis: "zatečena mala slova", zatecenaStara: "Trst", zatecenaNova: hvrs, stara: "Trst", nova: hvrs, zeliStaru: trst, zeliNovu: hvrs},
		{opis: "zatečena se mijenja u drugu nepoznatu", zatecenaStara: "Jadran", zatecenaNova: hvrs, stara: "Baltik", nova: hvrs, odbijeno: true},
		{opis: "zatečena se ne seli u drugo polje", zatecenaStara: "Jadran", zatecenaNova: hvrs, stara: trst, nova: "Jadran", odbijeno: true},
	} {
		st := &models.Station{ZeroDatumSystem: slucaj.stara, ZeroDatumNewSystem: slucaj.nova, ZeroDatumBalticSystem: "Balti"}
		err := urediSustave(st, &models.Station{ZeroDatumSystem: slucaj.zatecenaStara, ZeroDatumNewSystem: slucaj.zatecenaNova})
		if slucaj.odbijeno {
			if err == nil || !strings.Contains(err.Error(), "visinski sustav") {
				t.Errorf("%s: prošlo ili kriva poruka: %v", slucaj.opis, err)
			}
			continue
		}
		if err != nil || st.ZeroDatumSystem != slucaj.zeliStaru || st.ZeroDatumNewSystem != slucaj.zeliNovu {
			t.Errorf("%s: %q i %q, %v", slucaj.opis, st.ZeroDatumSystem, st.ZeroDatumNewSystem, err)
		}
		// baltička kota ima vlastitu oznaku, koju ova provjera ne gleda
		if st.ZeroDatumBalticSystem != "Balti" {
			t.Errorf("%s: promijenjena baltička oznaka %q", slucaj.opis, st.ZeroDatumBalticSystem)
		}
	}
}

// Povijest kote nule prima samo poznate oznake visinskog sustava (ili prazno),
// a zatečena druga oznaka ostaje dok se ne promijeni.
func TestOznakaSustavaPovijestiKote(t *testing.T) {
	const trst, hvrs = models.ZeroDatumSystemOld, models.ZeroDatumSystemNew
	kota := 80.5
	red := func(s string) models.ZeroDatumChange {
		return models.ZeroDatumChange{ValidFrom: "2001-01-01", Datum: &kota, System: s}
	}
	for _, slucaj := range []struct {
		opis     string
		stari    []models.ZeroDatumChange
		novi     []models.ZeroDatumChange
		zeli     []string
		odbijeno bool
	}{
		{opis: "poznate i prazno", novi: []models.ZeroDatumChange{red(" Trst "), red("hvrs71"), red("")}, zeli: []string{trst, hvrs, ""}},
		{opis: "nova nepoznata", novi: []models.ZeroDatumChange{red("Jadran")}, odbijeno: true},
		{opis: "oznaka HTML-a", novi: []models.ZeroDatumChange{red(`<img src=x>`)}, odbijeno: true},
		{opis: "zatečena ostaje uz novi poznati redak", stari: []models.ZeroDatumChange{red("Jadran")},
			novi: []models.ZeroDatumChange{red("Jadran"), red("hvrs71")}, zeli: []string{"Jadran", hvrs}},
		{opis: "zatečena se ispravlja u poznatu", stari: []models.ZeroDatumChange{red("Jadran")},
			novi: []models.ZeroDatumChange{red("trst")}, zeli: []string{trst}},
		{opis: "zatečena se ne umnožava", stari: []models.ZeroDatumChange{red("Jadran")},
			novi: []models.ZeroDatumChange{red("Jadran"), red("Jadran")}, odbijeno: true},
		{opis: "zatečena se ne mijenja u drugu nepoznatu", stari: []models.ZeroDatumChange{red("Jadran")},
			novi: []models.ZeroDatumChange{red("Baltik")}, odbijeno: true},
	} {
		st := &models.Station{ZeroDatumHistory: slucaj.novi}
		err := urediSustave(st, &models.Station{ZeroDatumSystem: "Jadran", ZeroDatumHistory: slucaj.stari})
		if slucaj.odbijeno {
			if err == nil || !strings.Contains(err.Error(), "visinski sustav") {
				t.Errorf("%s: prošlo ili kriva poruka: %v", slucaj.opis, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: neočekivana greška: %v", slucaj.opis, err)
		}
		for i, want := range slucaj.zeli {
			if st.ZeroDatumHistory[i].System != want {
				t.Errorf("%s[%d]: %q, želim %q", slucaj.opis, i, st.ZeroDatumHistory[i].System, want)
			}
		}
	}
}

// Kad drugi upis iste letve istog časa prođe provjeru i udari u jedinstvenu
// šifru u bazi, upisiNovuLetvu vraća GreskaPostajaPostoji na hrvatskom.
func TestUpisiNovuLetvuSudar(t *testing.T) {
	database, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "sudar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	rec := ledger.New(database, "test-node")
	repo := repository.NewStationRepository(database, rec)
	svc := NewStationService(repo, NewSectionService(repository.NewSectionRepository(database, rec), nil), nil)
	ctx := context.Background()

	prva := &models.Station{Code: "vrba-gornja", Name: "Vrba Gornja"}
	if err := svc.upisiNovuLetvu(ctx, prva, ""); err != nil {
		t.Fatalf("prvi upis: %v", err)
	}
	err = svc.upisiNovuLetvu(ctx, &models.Station{Code: "vrba-gornja", Name: "Vrba Gornja"}, "")
	var postoji *GreskaPostajaPostoji
	if !errors.Is(err, ErrPostajaVecPostoji) || !errors.As(err, &postoji) || postoji.Postaja == nil || postoji.Postaja.ID != prva.ID {
		t.Fatalf("sudar u bazi: %T %v", err, err)
	}

	// Kad se postojeća letva ne da pročitati iz baze (neispravan UUID u retku),
	// ProvjeriNovuSifru vraća grešku čitanja, a upisiNovuLetvu ipak vraća
	// GreskaPostajaPostoji sa šifrom bez pokazivača na postaju.
	if _, err := database.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES ('neispravan-uuid', 'vrba-ostecena', 'Vrba Oštećena', '2026-01-01', '2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	if err := svc.ProvjeriNovuSifru(ctx, &models.Station{Code: "vrba-ostecena", Name: "Vrba Oštećena"}); err == nil || errors.Is(err, ErrPostajaVecPostoji) {
		t.Errorf("ProvjeriNovuSifru uz nečitljiv redak: %v", err)
	}
	err = svc.upisiNovuLetvu(ctx, &models.Station{Code: "vrba-ostecena", Name: "Vrba Oštećena"}, "")
	var postojiBez *GreskaPostajaPostoji
	if !errors.Is(err, ErrPostajaVecPostoji) || !errors.As(err, &postojiBez) || postojiBez.Postaja != nil || postojiBez.Sifra != "vrba-ostecena" {
		t.Errorf("upisiNovuLetvu kad GetStationByCode padne: %T %v", err, err)
	}
}
