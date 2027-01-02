package arhiva

import (
	"bytes"
	"database/sql"
	"io"
	"path/filepath"
	"testing"
)

// Izvoz s letvine stranice dosad je broj izdanja uzimao iz URL-a, pa je čovjek
// mogao izdati vukovar_v1.cop s današnjim sadržajem iako drugi čvorovi pod tim
// imenom već drže nešto drugo. Broj sad odlučuje otisak.
func TestSljedeceIzdanjeCekaDaSeSadrzajPromijeni(t *testing.T) {
	mapa := t.TempDir()
	put := filepath.Join(t.TempDir(), "arhiva.db")
	db := napraviArhivu(t, put)
	defer db.Close()
	res, err := db.Exec(`INSERT INTO nizovi (sliv, letva, izvor, velicina, vrsta, zapisa)
		VALUES ('dunav','batina','his2000','vodostaj','satni',1)`)
	if err != nil {
		t.Fatal(err)
	}
	nizID, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (?,1000,100)`, nizID); err != nil {
		t.Fatal(err)
	}

	// Prazna mapa: letva nikad nije izdana, pa je na redu prvo izdanje.
	var prvi bytes.Buffer
	m1, err := SljedeceIzdanje(db, mapa, "batina", "cvor", &prvi)
	if err != nil {
		t.Fatal(err)
	}
	if m1.Izdanje != 1 {
		t.Errorf("neizdana letva dobila izdanje %d", m1.Izdanje)
	}
	if prvi.Len() == 0 {
		t.Error("paket je prazan")
	}

	// Izdajemo ga stvarno, pa katalog zna za v1.
	if _, err := Izdaj(db, mapa, "cvor", "batina", false, nil, io.Discard); err != nil {
		t.Fatal(err)
	}

	// Ništa se nije promijenilo — broj ostaje.
	m2, err := SljedeceIzdanje(db, mapa, "batina", "cvor", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if m2.Izdanje != 1 {
		t.Errorf("nepromijenjena letva skočila na izdanje %d", m2.Izdanje)
	}
	if m2.Otisak != m1.Otisak {
		t.Errorf("otisak se promijenio bez promjene sadržaja: %s → %s", m1.Otisak, m2.Otisak)
	}

	// Jedna nova vrijednost — i broj mora skočiti.
	if _, err := db.Exec(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (?,2000,105)`, nizID); err != nil {
		t.Fatal(err)
	}
	m3, err := SljedeceIzdanje(db, mapa, "batina", "cvor", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if m3.Izdanje != 2 {
		t.Errorf("promijenjena letva ostala na izdanju %d", m3.Izdanje)
	}
	if m3.Otisak == m1.Otisak {
		t.Error("otisak se nije promijenio iako je vrijednost dodana")
	}
}

// Izdavanje jedne letve ne smije izbaciti ostale iz kataloga: čvor koji čita
// katalog inače misli da ih više nema.
func TestIzdavanjeJedneLetveCuvaOstale(t *testing.T) {
	mapa := t.TempDir()
	db := napraviArhivu(t, filepath.Join(t.TempDir(), "arhiva.db"))
	defer db.Close()
	for _, letva := range []string{"batina", "vukovar"} {
		dodajNiz(t, db, letva)
	}
	if _, err := Izdaj(db, mapa, "cvor", "", false, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := Izdaj(db, mapa, "cvor", "vukovar", false, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	k, err := UcitajKatalog(mapa)
	if err != nil {
		t.Fatal(err)
	}
	if len(k.Paketi) != 2 {
		t.Fatalf("nakon izdavanja jedne letve katalog ima %d paketa", len(k.Paketi))
	}
	if k.IzdanjeZa("batina") != 1 {
		t.Errorf("batina je ispala iz kataloga (izdanje %d)", k.IzdanjeZa("batina"))
	}
}

// Probno izdavanje ne smije ništa zapisati.
func TestProbnoIzdavanjeNistaNePise(t *testing.T) {
	mapa := t.TempDir()
	db := napraviArhivu(t, filepath.Join(t.TempDir(), "arhiva.db"))
	defer db.Close()
	dodajNiz(t, db, "batina")

	iz, err := Izdaj(db, mapa, "cvor", "", true, nil, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if iz.Promijenjenih != 1 {
		t.Errorf("proba javila %d promjena", iz.Promijenjenih)
	}
	k, err := UcitajKatalog(mapa)
	if err != nil {
		t.Fatal(err)
	}
	if len(k.Paketi) != 0 {
		t.Errorf("proba je zapisala katalog s %d paketa", len(k.Paketi))
	}
}

func dodajNiz(t *testing.T, db *sql.DB, letva string) {
	t.Helper()
	res, err := db.Exec(`INSERT INTO nizovi (sliv, letva, izvor, velicina, vrsta, zapisa)
		VALUES ('dunav',?,'his2000','vodostaj','satni',1)`, letva)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	if _, err := db.Exec(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (?,1000,100)`, id); err != nil {
		t.Fatal(err)
	}
}

// Letva koju izvoz ne uzme ne smije ispasti iz kataloga: sljedeće izdavanje bi
// je vidjelo kao novu i vratilo na v1, a pod tim imenom drugdje već stoji
// nešto drugo.
func TestNeuspjelaLetvaOstajeUKatalogu(t *testing.T) {
	mapa := t.TempDir()
	put := filepath.Join(t.TempDir(), "arhiva.db")
	db := napraviArhivu(t, put)
	dodajNiz(t, db, "batina")
	dodajNiz(t, db, "vukovar")
	if _, err := Izdaj(db, mapa, "cvor", "", false, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	// Batini nestanu sva očitanja — paket se više ne da sastaviti.
	if _, err := db.Exec(`DELETE FROM ocitanja WHERE niz IN (SELECT id FROM nizovi WHERE letva='batina')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM nizovi WHERE letva='batina'`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	db2, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	if _, err := Izdaj(db2, mapa, "cvor", "", false, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	k, err := UcitajKatalog(mapa)
	if err != nil {
		t.Fatal(err)
	}
	if k.IzdanjeZa("batina") != 1 {
		t.Errorf("batina je ispala iz kataloga (izdanje %d)", k.IzdanjeZa("batina"))
	}
}

// Čvor koji je letvu primio paketom i preuzme izdavanje nastavlja niz
// izdanja: isti sadržaj zadrži primljeni broj, novi dobije sljedeći. Bez toga
// bi krenuo od v1, a drugi čvorovi bi ga odbili kao starije izdanje.
func TestIzdavanjeNastavljaPrimljeniNiz(t *testing.T) {
	put := filepath.Join(t.TempDir(), "arhiva.db")
	db := napraviArhivu(t, put)
	defer db.Close()
	res, err := db.Exec(`INSERT INTO nizovi (sliv, letva, izvor, velicina, vrsta, zapisa)
		VALUES ('drava','pljusak-x','pljusak','oborina','satni',1)`)
	if err != nil {
		t.Fatal(err)
	}
	niz, _ := res.LastInsertId()
	if _, err := db.Exec(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (?,1000,1.5)`, niz); err != nil {
		t.Fatal(err)
	}
	// otisak sadašnjeg sadržaja, kao da je stigao paketom v3
	probno, err := Izdaj(db, t.TempDir(), "laptop", "pljusak-x", true, nil, io.Discard)
	if err != nil || len(probno.Redci) != 1 {
		t.Fatalf("probno: %+v %v", probno, err)
	}
	if err := zapisiPrimljeno(db, Manifest{Letva: "pljusak-x", Izdanje: 3, Otisak: probno.Redci[0].Otisak, Izdao: "laptop"}, true, ""); err != nil {
		t.Fatal(err)
	}
	mapa := t.TempDir()
	iz, err := Izdaj(db, mapa, "server", "pljusak-x", false, nil, io.Discard)
	if err != nil || iz.Redci[0].Izdanje != 3 {
		t.Fatalf("isti sadržaj: izdanje %+v (%v), očekivano 3", iz.Redci, err)
	}
	// novi dan kiše: sadržaj se promijenio, a katalog ovog čvora još ne zna
	// za letvu — ide v4
	if _, err := db.Exec(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (?,1001,0.4)`, niz); err != nil {
		t.Fatal(err)
	}
	iz, err = Izdaj(db, t.TempDir(), "server", "pljusak-x", false, nil, io.Discard)
	if err != nil || iz.Redci[0].Izdanje != 4 {
		t.Fatalf("novi sadržaj: izdanje %+v (%v), očekivano 4", iz.Redci, err)
	}
}

// Paket izvezen gumbom (SljedeceIzdanje) mora uvažiti primljeno izdanje iz
// baze: na čvoru koji prima arhivu od drugih isti sadržaj čuva primljeni broj,
// a promijenjeni dobiva sljedeći, i bez mape kataloga i uz zastarjeli katalog.
// Letva bez primljenog paketa i dalje kreće od prvog izdanja.
func TestSljedeceIzdanjeNastavljaPrimljeniNiz(t *testing.T) {
	db := napraviArhivu(t, filepath.Join(t.TempDir(), "arhiva.db"))
	defer db.Close()
	res, err := db.Exec(`INSERT INTO nizovi (sliv, letva, izvor, velicina, vrsta, zapisa)
		VALUES ('dunav','primjer','his2000','vodostaj','satni',1)`)
	if err != nil {
		t.Fatal(err)
	}
	nizID, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (?,1000,100)`, nizID); err != nil {
		t.Fatal(err)
	}
	dodajNiz(t, db, "lokalna")

	mOtisak, err := Izvezi(db, "primjer", 5, "izvor-cvor", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := zapisiPrimljeno(db, Manifest{Letva: "primjer", Izdanje: 5, Otisak: mOtisak.Otisak, Izdao: "izvor-cvor"}, true, ""); err != nil {
		t.Fatal(err)
	}

	// Bez mape paketa i s praznom mapom: isti sadržaj ostaje na v5.
	for _, mapa := range []string{"", t.TempDir()} {
		m, err := SljedeceIzdanje(db, mapa, "primjer", "primatelj", io.Discard)
		if err != nil {
			t.Fatalf("mapa %q: %v", mapa, err)
		}
		if m.Izdanje != 5 {
			t.Errorf("mapa %q, isti sadržaj: dobiveno izdanje %d, očekivano 5", mapa, m.Izdanje)
		}
	}

	// Zastarjeli katalog (v2) uz primljeno v5 također daje v5.
	stariKatalog := t.TempDir()
	if err := zapisiKatalog(stariKatalog, Katalog{Inacica: PaketInacica, Paketi: []UPaketu{
		{Letva: "primjer", Izdanje: 2, Otisak: "stari-otisak", Datoteka: "primjer_v2.cop"},
	}}); err != nil {
		t.Fatal(err)
	}
	if m, err := SljedeceIzdanje(db, stariKatalog, "primjer", "primatelj", io.Discard); err != nil || m.Izdanje != 5 {
		t.Errorf("zastarjeli katalog, isti sadržaj: izdanje %d (%v), očekivano 5", m.Izdanje, err)
	}

	// Lokalna letva bez primljenog paketa i dalje dobiva v1.
	if m, err := SljedeceIzdanje(db, "", "lokalna", "primatelj", io.Discard); err != nil || m.Izdanje != 1 {
		t.Errorf("lokalna letva: izdanje %d (%v), očekivano 1", m.Izdanje, err)
	}

	// Nakon izmjene sadržaja broj mora skočiti na v6.
	if _, err := db.Exec(`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES (?,2000,105)`, nizID); err != nil {
		t.Fatal(err)
	}
	for _, mapa := range []string{"", t.TempDir(), stariKatalog} {
		m, err := SljedeceIzdanje(db, mapa, "primjer", "primatelj", io.Discard)
		if err != nil {
			t.Fatalf("mapa %q nakon izmjene: %v", mapa, err)
		}
		if m.Izdanje != 6 {
			t.Errorf("mapa %q, novi sadržaj: dobiveno izdanje %d, očekivano 6", mapa, m.Izdanje)
		}
	}
}
