package plato

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"
)

// oznaci upisuje ručnu oznaku kvara letve u bazu čvora; do nula je otvorena.
func oznaci(t *testing.T, baza *sql.DB, id, sifra string, od, do time.Time) {
	t.Helper()
	var kraj any
	if !do.IsZero() {
		kraj = do.UTC()
	}
	if _, err := baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, 'izmišljen razlog', 'Ana Anić', 'aanic', '', '', ?, ?)`, id, sifra, od.UTC(), kraj, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
}

// Otvorena oznaka pokrije sve do zadnje točke, s vrijednošću prije oznake;
// automatski kvar pod njom otpada, a onaj koji je počeo prije nje ostaje.
// Zatvorena izvan prozora ne ulazi, a ona u prozoru ulazi i ne traje.
func TestSOznakama(t *testing.T) {
	tocke := niz(0, spoji([]float64{100, 101}, isto(150, 10))...)
	auto := []Kvar{{Vrsta: Zaglavljen, Od: sat(4), Do: sat(8)}, {Vrsta: Zaglavljen, Od: sat(0), Do: sat(3)}}
	if k := sOznakama(auto, nil, tocke, sat(20)); len(k) != 2 {
		t.Fatalf("bez oznaka %+v", k)
	}
	oznake := []Oznaka{
		{ID: "a", Od: sat(-30), Do: sat(-20)},
		{ID: "b", Od: sat(1), Do: sat(2)},
		{ID: "c", Od: sat(2)},
		{ID: "d", Od: sat(40), Do: sat(41)},
	}
	k := sOznakama(auto, oznake, tocke, sat(20))
	if len(k) != 3 || k[0].Oznaka != nil || k[1].Oznaka == nil || k[1].Oznaka.ID != "b" || k[2].Oznaka == nil {
		t.Fatalf("s oznakama %+v", k)
	}
	if k[1].Traje || !k[1].Do.Equal(sat(2)) {
		t.Errorf("zatvorena %+v", k[1])
	}
	o := k[2]
	if !o.Traje || !o.Od.Equal(sat(2)) || !o.Do.Equal(sat(11)) || !o.ImaPrije || o.Prije != 101 || !o.BezPrognoze() || o.Oznaka.Mijenja {
		t.Errorf("otvorena %+v", o)
	}
	if kvarKojiTraje(k) != &k[2] {
		t.Error("kvar koji traje")
	}
	// otvorena oznaka poslije zadnjeg očitanja: uređaj ništa ne javlja
	k = sOznakama(nil, []Oznaka{{Od: sat(30)}}, tocke, sat(40))
	if len(k) != 1 || !k[0].Od.Equal(sat(30)) || !k[0].Do.Equal(sat(30)) || !k[0].Traje || !k[0].ImaPrije || k[0].Prije != 150 {
		t.Errorf("bez očitanja pod oznakom %+v", k)
	}
	// bez točaka oznaka traje do kraj
	k = sOznakama(nil, []Oznaka{{Od: sat(3)}, {Od: sat(1), Do: sat(2)}}, nil, sat(9))
	if len(k) != 1 || !k[0].Do.Equal(sat(9)) || k[0].ImaPrije {
		t.Errorf("bez točaka %+v", k)
	}
}

// Uređaj pod oznakom se opet mijenja kad zadnja očitanja imaju barem tri
// različite vrijednosti; ±1 cm šuma i promjene prije oznake se ne broje.
func TestOpetSeMijenja(t *testing.T) {
	for _, s := range []struct {
		ime  string
		cm   []float64
		od   int
		mijn bool
	}{
		{"stoji", isto(150, 12), 2, false},
		{"šum", spoji(isto(150, 8), []float64{151, 150, 151, 150}), 0, false},
		{"opet radi", spoji(isto(150, 8), []float64{152, 155, 158}), 2, true},
		{"mijenjao se prije", spoji([]float64{100, 120, 140}, isto(150, 9)), 3, false},
		{"dugo stoji pa krene", spoji(isto(150, 20), []float64{160, 170}), 0, true},
	} {
		if got := opetSeMijenja(niz(0, s.cm...), sat(s.od)); got != s.mijn {
			t.Errorf("%s: %v", s.ime, got)
		}
	}
}

// Napomena i okvir za oznaku: od kada (i do kada), uz „označio operater”.
func TestOpisOznake(t *testing.T) {
	ime := func(s string) string { return s }
	otvorena := kvarIzOznake(Oznaka{Od: sat(15)}, nil, sat(18))
	if got := Recenica(otvorena, ime); got != "Mjerni uređaj je u kvaru od 20. 10. u 15 h (označio operater)." {
		t.Errorf("otvorena %q", got)
	}
	zatvorena := kvarIzOznake(Oznaka{Od: sat(15), Do: sat(20)}, nil, sat(30))
	if got := Opis(zatvorena, ime); got != "mjerni uređaj je bio u kvaru od 20. 10. u 15 h do 20. 10. u 20 h (označio operater)" {
		t.Errorf("zatvorena %q", got)
	}
}

// Procjenitelj: oznaka se vidi u Kvarovima, u Stanju i prije nego što su
// svojstva naučena (Stanje i BezCekanja), na izuzetoj letvi, i odmah nakon
// Zaboravi; tuđa letva je ne vidi.
func TestProcjeniteljSOznakom(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	upisi(t, baza, "d", "IMPORT", 0, isto(150, 10)...)
	upisi(t, baza, "u", "IMPORT", 0, isto(50, 10)...)
	oznaci(t, baza, "o1", "donji-brod", sat(4), time.Time{})
	oznaci(t, baza, "o2", "ustava-brod", sat(5), time.Time{})
	p := Novi(baza, nil, nil, nil)
	p.sada = func() time.Time { return sat(9).Add(10 * time.Minute) }
	if k, err := p.Stanje(ctx, "gornji-brod"); err != nil || k != nil {
		t.Fatalf("bez oznake %+v %v", k, err)
	}
	k, err := p.Stanje(ctx, "donji-brod")
	if err != nil || k == nil || k.Oznaka == nil || k.Oznaka.ID != "o1" || !k.Do.Equal(sat(9)) {
		t.Fatalf("prije učenja %+v %v", k, err)
	}
	tocke, err := p.Ocitanja(ctx, "donji-brod", sat(0), sat(20))
	if err != nil {
		t.Fatal(err)
	}
	if k, err := (BezCekanja{P: p}).Kvarovi(ctx, "donji-brod", tocke); err != nil || len(k) != 1 || k[0].Oznaka == nil {
		t.Errorf("bez čekanja %+v %v", k, err)
	}
	if k, err := p.Kvarovi(ctx, "ustava-brod", nil); err != nil || len(k) != 1 || k[0].Oznaka.ID != "o2" {
		t.Errorf("izuzeta letva %+v %v", k, err)
	}
	if k, err := p.Kvarovi(ctx, "gornji-brod", nil); err != nil || k != nil {
		t.Errorf("tuđa letva %+v %v", k, err)
	}
	// učenje u pozadini čita bazu, pa se čeka da završi prije upisa
	for _, sifra := range []string{"gornji-brod", "donji-brod"} {
		for rok := time.Now().Add(5 * time.Second); ; {
			if _, ima := p.zapamcena(p.svojstva, sifra); ima || time.Now().After(rok) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	// zapamćeno stanje briše Zaboravi
	p.mu.Lock()
	p.stanja["donji-brod"] = zapamceno{kad: p.sada()}
	p.mu.Unlock()
	if _, err := baza.Exec(`UPDATE kvarovi_uredjaja SET do_ = ? WHERE id = 'o1'`, sat(8).UTC()); err != nil {
		t.Fatal(err)
	}
	p.Zaboravi("donji-brod")
	p.mu.Lock()
	_, ima := p.stanja["donji-brod"]
	p.mu.Unlock()
	if ima {
		t.Error("stanje nije zaboravljeno")
	}
	if k, err := p.oznakaKojaTraje(ctx, "donji-brod"); err != nil || k != nil {
		t.Errorf("zatvorena oznaka traje %+v %v", k, err)
	}
}

// Oznake koje se ne daju pročitati: greška, ne prazno stanje. Isto i
// očitanja letve s otvorenom oznakom.
func TestOznakeBezTablice(t *testing.T) {
	ctx := context.Background()
	kriva := probnaBaza(t)
	oznaci(t, kriva, "o1", "donji-brod", sat(4), time.Time{})
	if _, err := kriva.Exec(`DROP TABLE readings`); err != nil {
		t.Fatal(err)
	}
	if _, err := Novi(kriva, nil, nil, nil).oznakaKojaTraje(ctx, "donji-brod"); err == nil {
		t.Error("oznaka bez očitanja")
	}
	if _, err := kriva.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id, created_at, updated_at)
		VALUES ('kriv', 'gornji-brod', 'nije vrijeme', '', '', '', '', '', 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	if _, err := Novi(kriva, nil, nil, nil).oznake(ctx, "gornji-brod"); err == nil {
		t.Error("nečitljiva oznaka")
	}
	baza := probnaBaza(t)
	if _, err := baza.Exec(`DROP TABLE kvarovi_uredjaja`); err != nil {
		t.Fatal(err)
	}
	p := Novi(baza, nil, nil, nil)
	if _, err := p.Kvarovi(ctx, "donji-brod", nil); err == nil || !strings.Contains(err.Error(), "oznake kvara") {
		t.Errorf("kvarovi %v", err)
	}
	if _, err := p.Stanje(ctx, "donji-brod"); err == nil {
		t.Error("stanje bez greške")
	}
	if _, err := (BezCekanja{P: p}).Kvarovi(ctx, "donji-brod", nil); err == nil {
		t.Error("bez čekanja bez greške")
	}
}
