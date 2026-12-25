package repository

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Izvorni naziv upisan u obrascu mora se i spremiti: služi za prepoznavanje
// pri uvozu iz starijih evidencija, a izmjena postaje ga je preskakala.
func TestIzmjenaPostajeCuvaIzvorniNaziv(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	repo := NewStationRepository(baza, ledger.New(baza, "cvor"))
	ctx := context.Background()
	st := &models.Station{Code: "proba", Name: "Proba", Watercourse: "Dunav"}
	if err := repo.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	st.SourceName = "Proba, rkm 1.400,00 (80,000)"
	st.Notes = "bilješka"
	if err := repo.UpdateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	natrag, err := repo.GetStationByCode(ctx, "proba")
	if err != nil || natrag == nil {
		t.Fatal(err)
	}
	if natrag.SourceName != st.SourceName {
		t.Errorf("izvorni naziv: %q, očekivano %q", natrag.SourceName, st.SourceName)
	}

	// šifra vodotoka: upisana se poštuje, a mijenjanje vodotoka bez nove
	// šifre briše vezu, jer se više ne zna na što je pokazivala
	st.WatercourseCode = "rijeka-dunav"
	if err := repo.UpdateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	if natrag, _ := repo.GetStationByCode(ctx, "proba"); natrag == nil || natrag.WatercourseCode != "rijeka-dunav" {
		t.Errorf("šifra vodotoka nije spremljena: %+v", natrag)
	}
	st.Watercourse, st.WatercourseCode = "Drava", ""
	if err := repo.UpdateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	if natrag, _ := repo.GetStationByCode(ctx, "proba"); natrag == nil || natrag.WatercourseCode != "" {
		t.Errorf("stara veza na vodotok je ostala: %+v", natrag)
	}
}

// Povijest postaje, opis vodokaza i dan kad je počela raditi stoje uz letvu
// jer se iz niza ne vide: zamjena limnigrafa ili premještanje letve ostave
// trag u podacima, a razlog ostane izvan njih. Mora preživjeti i upis i
// čitanje, inače se gubi tiho — brojke ostaju, objašnjenje nestane.
func TestPostajaCuvaPovijestIOpisVodokaza(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	repo := NewStationRepository(baza, ledger.New(baza, "cvor"))
	ctx := context.Background()
	st := &models.Station{Code: "proba", Name: "Proba", Watercourse: "Drava"}
	if err := repo.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	st.DatumOsnivanja = "1977-12-28"
	st.OpisVodokaza = "vertikalan četverodijelni, −70 do 300 cm, desna obala"
	st.Povijest = "Osnovana na zahtjev Elektroprivrede Zagreb.\n" +
		"11.04.2004. tlačni limnigraf OTT-Orphimedes.\n" +
		"Reper RMCCCLXIX, kota 137,453 m n/m."
	if err := repo.UpdateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	natrag, err := repo.GetStationByCode(ctx, "proba")
	if err != nil || natrag == nil {
		t.Fatal(err)
	}
	for _, p := range []struct{ opis, dobiveno, ocekivano string }{
		{"datum osnivanja", natrag.DatumOsnivanja, st.DatumOsnivanja},
		{"opis vodokaza", natrag.OpisVodokaza, st.OpisVodokaza},
		{"povijest", natrag.Povijest, st.Povijest},
	} {
		if p.dobiveno != p.ocekivano {
			t.Errorf("%s: %q, očekivano %q", p.opis, p.dobiveno, p.ocekivano)
		}
	}
	// Povijest ide u više redaka i to se mora zadržati: popis uređaja kroz
	// vrijeme u jednom retku više nije popis.
	if !strings.Contains(natrag.Povijest, "\n") {
		t.Error("povijest je izgubila prijelome redaka")
	}
}

// Izmjena letve kad je baza zatvorena: greška se vraća i kad se zatečeni zapis
// ne da pročitati i kad upis ne može početi
func TestIzmjenaLetveUzZatvorenuBazu(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	repo := NewStationRepository(baza, ledger.New(baza, "cvor"))
	ctx := context.Background()
	st := &models.Station{Code: "proba", Name: "Proba", Watercourse: "Izmišljenica"}
	if err := repo.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	baza.Close()
	if err := repo.UpdateStation(ctx, st); err == nil || !strings.Contains(err.Error(), "čitanje letve prije upisa") {
		t.Errorf("izmjena: %v", err)
	}
	if err := repo.izmijeniLetvu(ctx, st); err == nil {
		t.Error("upis u zatvorenu bazu prošao je")
	}
}

// Pri prvom upisu nove letve bez upisanog visinskog sustava u knjigu verzija
// mora otići ono što je baza stvarno spremila (uključivo zadane sustave TRST i
// HVRS71), a obično otvaranje letve ne smije stvoriti novu verziju.
func TestPrviUpisLetveUPovijestiImaVisinskiSustav(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "cvor")
	repo := NewStationRepository(baza, rec)
	ctx := context.Background()

	st := &models.Station{Code: "nova-proba", Name: "Nova Proba", Watercourse: "Izmišljenica"}
	if err := repo.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	v, err := rec.Latest(ctx, EntityStations, st.ID.String())
	if err != nil {
		t.Fatalf("čitanje prve verzije: %v", err)
	}
	var uPovijesti models.Station
	if err := json.Unmarshal(v.Payload, &uPovijesti); err != nil {
		t.Fatalf("dekodiranje verzije: %v", err)
	}
	if uPovijesti.ZeroDatumSystem != models.ZeroDatumSystemOld || uPovijesti.ZeroDatumNewSystem != models.ZeroDatumSystemNew {
		t.Errorf("prva verzija u povijesti nema zadane visinske sustave: stari=%q novi=%q",
			uPovijesti.ZeroDatumSystem, uPovijesti.ZeroDatumNewSystem)
	}
	// Obično čitanje letve ne smije stvoriti novu verziju
	if _, err := repo.GetStationByID(ctx, st.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetStationByCode(ctx, st.Code); err != nil {
		t.Fatal(err)
	}
	povijest, err := rec.History(ctx, EntityStations, st.ID.String())
	if err != nil || len(povijest) != 1 {
		t.Errorf("očekivana 1 verzija nakon unosa i čitanja, dobiveno %d (%v)", len(povijest), err)
	}

	// Greška čitanja letve u transakciji zaustavlja upis verzije
	tx, err := baza.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := repo.zabiljeziLetvuTx(ctx, tx, "nepostojeca-letva", true, false); err == nil {
		t.Error("zabiljeziLetvuTx za nepostojeću letvu morao je vratiti grešku")
	}
}
