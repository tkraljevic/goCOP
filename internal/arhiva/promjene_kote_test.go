package arhiva

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func datumiPromjena(t *testing.T, db *sql.DB, letva string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT datum FROM promjene_kote WHERE letva=? ORDER BY datum`, letva)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

// Ispravljeno ili obrisano premještanje nule u promjene-kote.csv mora nestati
// iz arhive pri sljedećem čitanju, dok nepromijenjena letva ostaje ista, a
// premještanja letve primljene paketom ostaju netaknuta.
func TestPromjeneKoteBriseObrisanoIIspravljeno(t *testing.T) {
	db := praznaArhiva(t)
	if _, err := db.Exec(`INSERT INTO primljena_izdanja (letva, izdanje, otisak, izdao, primljeno)
		VALUES ('primljena', 3, 'otisak-x', 'drugi-cvor', '2025-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO promjene_kote (letva, datum, pomak_cm, izvor, napomena)
		VALUES ('primljena', '1945-01-01', 30, 'paket', 'iz paketa')`); err != nil {
		t.Fatal(err)
	}

	koren := t.TempDir()
	put := filepath.Join(koren, "promjene-kote.csv")
	prviCSV := "letva;datum;pomak_cm;izvor;napomena\n" +
		"primjer;1950-01-01;20;elaborat;stari datum\n" +
		"primjer;1970-01-01;10;elaborat;za brisanje\n" +
		"druga;1960-01-01;15;elaborat;stalna\n"
	if err := os.WriteFile(put, []byte(prviCSV), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := promjeneKote(db, koren, nil, io.Discard); err != nil {
		t.Fatal(err)
	}

	// Ispravi datum prvog retka, obriši drugi redak; letva druga ostaje ista.
	drugiCSV := "letva;datum;pomak_cm;izvor;napomena\n" +
		"primjer;1952-01-01;20;elaborat;novi datum\n" +
		"druga;1960-01-01;15;elaborat;stalna\n"
	if err := os.WriteFile(put, []byte(drugiCSV), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := promjeneKote(db, koren, nil, io.Discard); err != nil {
		t.Fatal(err)
	}

	if got := datumiPromjena(t, db, "primjer"); !slices.Equal(got, []string{"1952-01-01"}) {
		t.Errorf("primjer ima datume %v, očekivano samo [1952-01-01]", got)
	}
	if got := datumiPromjena(t, db, "druga"); !slices.Equal(got, []string{"1960-01-01"}) {
		t.Errorf("druga (nepromijenjena) ima datume %v, očekivano [1960-01-01]", got)
	}
	if got := datumiPromjena(t, db, "primljena"); !slices.Equal(got, []string{"1945-01-01"}) {
		t.Errorf("primljena paketom ima datume %v, očekivano [1945-01-01]", got)
	}

	// Kad datoteka ostane samo sa zaglavljem, lokalne promjene nestaju, a
	// letva primljena paketom i dalje čuva svoje premještanje.
	if err := os.WriteFile(put, []byte("letva;datum;pomak_cm;izvor;napomena\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := promjeneKote(db, koren, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got := datumiPromjena(t, db, "primjer"); len(got) != 0 {
		t.Errorf("primjer nakon brisanja svih redaka ima %v", got)
	}
	if got := datumiPromjena(t, db, "primljena"); !slices.Equal(got, []string{"1945-01-01"}) {
		t.Errorf("primljena paketom nakon prazne datoteke ima %v", got)
	}

	// Kvar pri brisanju starih redaka mora vratiti grešku.
	kvar(t, db, "DELETE", "promjene_kote", "")
	if err := os.WriteFile(put, []byte(drugiCSV), 0o644); err != nil {
		t.Fatal(err)
	}
	// Vrati jedan lokalni redak da okidač DELETE ima što zaustaviti.
	if _, err := db.Exec(`INSERT INTO promjene_kote (letva, datum, pomak_cm, izvor, napomena)
		VALUES ('primjer', '1950-01-01', 20, 'elaborat', '')`); err != nil {
		t.Fatal(err)
	}
	if _, err := promjeneKote(db, koren, nil, io.Discard); err == nil {
		t.Error("očekivana greška kad brisanje starih promjena kote zakaže")
	}
}
