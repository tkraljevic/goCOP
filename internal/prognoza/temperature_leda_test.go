package prognoza

import "testing"

// Sezona temperatura leda nosi samo izmjerene sate točaka leda starije od
// 48 sati; primatelj s retkom samo od ključa ne mijenja ništa, a bez retka
// ga dodaje.
func TestTemperatureLeda(t *testing.T) {
	const sada = int64(497600)
	ob := bazaOborina(t, "a.db")
	if _, err := ob.Exec(`INSERT INTO satne VALUES ('led-batina', ?, NULL, NULL, -5, 0, 1), ('led-batina', ?, NULL, NULL, -5, 0, 1),
		('led-batina', ?, NULL, NULL, -6, 1, 1), ('k-a-1', ?, 1, 0, 3, 0, 1)`, sada-100, sada-10, sada-90, sada-100); err != nil {
		t.Fatal(err)
	}
	tab, err := SastaviTemperatureLeda(ob, "led-", sada-200, sada)
	if err != nil || len(tab.Redci) != 1 {
		t.Fatalf("poslano %d sati (%v), želim 1", len(tab.Redci), err)
	}
	samoKljuc := Tablica{Stupci: []string{"kisomjer", "sat"}, Redci: [][]any{{"led-batina", sada - 100}, {"led-batina", sada - 300}}}
	if err := PrimiOborine(ob, map[string]Tablica{TablicaTemperatureLeda: samoKljuc}); err == nil {
		t.Error("redak bez preuzeto ne smije proći NOT NULL")
	}
	samoKljuc = Tablica{Stupci: []string{"kisomjer", "sat", "preuzeto"}, Redci: [][]any{{"led-batina", sada - 100, 2}}}
	if err := PrimiOborine(ob, map[string]Tablica{TablicaTemperatureLeda: samoKljuc}); err != nil {
		t.Fatal(err)
	}
	var preuzeto int64
	if err := ob.QueryRow(`SELECT preuzeto FROM satne WHERE kisomjer = 'led-batina' AND sat = ?`, sada-100).Scan(&preuzeto); err != nil || preuzeto != 1 {
		t.Errorf("izmjereni sat promijenjen: %d %v", preuzeto, err)
	}
	// stara baza bez ključa (kisomjer, sat) ne može dopunjavati: greška, ne tiho preskakanje
	bezKljuca := bazaOborina(t, "b.db")
	if _, err := bezKljuca.Exec(`DROP TABLE satne; CREATE TABLE satne (kisomjer TEXT, sat INTEGER, temperatura REAL, prognoza INTEGER, preuzeto INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if err := PrimiOborine(bezKljuca, map[string]Tablica{TablicaTemperatureLeda: tab}); err == nil {
		t.Error("tablica bez ključa")
	}
	ob.Close()
	if _, err := SastaviTemperatureLeda(ob, "led-", 0, sada); err == nil {
		t.Error("zatvorena baza")
	}
}
