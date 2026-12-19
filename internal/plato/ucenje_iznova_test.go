package plato

import (
	"context"
	"database/sql"
	"testing"
	"time"
)

// Svi brojevi u ovoj provjeri su izmišljeni.

// godinaSKvarom je godina letve oko 100 cm u kojoj je uređaj od sata od
// stajao sto sati na 1400 cm.
func godinaSKvarom(od int) []Tocka {
	t := godisnji(2020, 100, 30, 0)
	for i := od; i < od+100; i++ {
		t[i].Cm = 1400
	}
	return t
}

// satGodine je sat h od početka 2020. po UTC-u.
func satGodine(h int) time.Time { return time.Date(2020, 1, 1, h, 0, 0, 0, time.UTC) }

// izmijeni mijenja arhivu kao gradnja: izvodi upit i sažme datoteku.
func izmijeni(t *testing.T, arhiva *sql.DB, upit string) {
	t.Helper()
	for _, u := range []string{upit, `VACUUM`} {
		if _, err := arhiva.Exec(u); err != nil {
			t.Fatal(err)
		}
	}
}

// cekajUcenjeIznova čeka da se svojstva nauče iznova u pozadini.
func cekajUcenjeIznova(t *testing.T, p *Procjenitelj) {
	t.Helper()
	for rok := time.Now().Add(5 * time.Second); time.Now().Before(rok); time.Sleep(10 * time.Millisecond) {
		p.mu.Lock()
		gotovo := !p.iznova
		p.mu.Unlock()
		if gotovo {
			return
		}
	}
	t.Fatal("svojstva se nisu naučila iznova")
}

// Odluke (19. 12. 2026.): sati pod ručnom oznakom kvara ne uče što je za
// letvu normalno, ni na samoj letvi ni na susjedu. Donji Brod je sto sati
// stajao na 1400 cm pod zatvorenom oznakom, a Gornji Brod stoji od kraja
// godine pod otvorenom. Bez oznaka kvar digne gornju granicu raspona.
func TestUcenjeBezSatiPodOznakom(t *testing.T) {
	ctx := context.Background()
	arhiva := probnaArhiva(t, map[string][]Tocka{
		"donji-brod":  godinaSKvarom(1000),
		"gornji-brod": godinaSKvarom(8660),
	})
	if r := Novi(probnaBaza(t), arhiva, nil, nil).Vlastita(ctx, "donji-brod").Raspon; r == nil || r.Do < 1400 {
		t.Fatalf("bez oznake raspon %+v, želim da ga kvar digne", r)
	}
	baza := probnaBaza(t)
	oznaci(t, baza, "o1", "donji-brod", satGodine(1000), satGodine(1099))
	oznaci(t, baza, "o2", "gornji-brod", satGodine(8660), time.Time{})
	p := Novi(baza, arhiva, nil, nil)
	s, err := p.Svojstva(ctx, "donji-brod")
	if err != nil || s.Raspon == nil || s.Raspon.Do != 230 || s.Raspon.Najniza != 70 {
		t.Errorf("svojstva uz oznaku %+v %v", s.Raspon, err)
	}
	if v, ima := p.zapamcena(p.vlastita, "gornji-brod"); !ima || v.Raspon == nil || v.Raspon.Do != 230 {
		t.Errorf("susjed uz otvorenu oznaku %+v", v.Raspon)
	}
	if v := p.Vlastita(ctx, "donji-brod"); v.Raspon == nil || v.Raspon.Do != 230 {
		t.Errorf("vlastita uz oznaku %+v", v.Raspon)
	}

	// oznake se ne daju pročitati: učeno se ne pamti, pa se pokuša opet
	bezTablice := probnaBaza(t)
	if _, err := bezTablice.Exec(`DROP TABLE kvarovi_uredjaja`); err != nil {
		t.Fatal(err)
	}
	p = Novi(bezTablice, arhiva, nil, nil)
	if v := p.Vlastita(ctx, "donji-brod"); v.Raspon != nil {
		t.Errorf("bez oznaka raspon %+v", v.Raspon)
	}
	if _, ima := p.zapamcena(p.vlastita, "donji-brod"); ima {
		t.Error("zapamćeno bez oznaka")
	}
}

// Kad se arhiva promijeni (gradnja je izdvojila sate kvara), svojstva se
// uče iznova u pozadini, a dotad vrijede stara. Arhiva se gleda jednom na
// sat; promjena dok se uči ne pokreće drugo učenje, a kad se ne da naučiti,
// ostaju stara.
func TestUcenjeIznovaNakonPromjeneArhive(t *testing.T) {
	ctx := context.Background()
	arhiva := probnaArhiva(t, map[string][]Tocka{
		"donji-brod":  godinaSKvarom(1000),
		"gornji-brod": godisnji(2020, 60, 1, 0),
	})
	baza := probnaBaza(t)
	p := Novi(baza, arhiva, nil, nil)
	sada := sat(10)
	p.sada = func() time.Time { return sada }
	if s, err := p.Svojstva(ctx, "donji-brod"); err != nil || s.Raspon == nil || s.Raspon.Do < 1400 {
		t.Fatalf("prije promjene %+v %v", s.Raspon, err)
	}
	izmijeni(t, arhiva, `DELETE FROM spoj WHERE vrijednost = 1400`)
	if s, err := p.Svojstva(ctx, "donji-brod"); err != nil || s.Raspon.Do < 1400 {
		t.Errorf("arhiva pogledana dvaput u istom satu: %v", err)
	}
	sada = sada.Add(time.Hour)
	if s, err := p.Svojstva(ctx, "donji-brod"); err != nil || s.Raspon.Do < 1400 {
		t.Errorf("dok se uči iznova, stara svojstva ne vrijede: %v", err)
	}
	cekajUcenjeIznova(t, p)
	if s, _ := p.zapamcena(p.svojstva, "donji-brod"); s.Raspon == nil || s.Raspon.Do != 230 {
		t.Errorf("naučeno iznova %+v", s.Raspon)
	}
	if _, ima := p.zapamcena(p.vlastita, "gornji-brod"); !ima {
		t.Error("susjed nije naučen iznova")
	}

	p.zapamti(p.vlastita, "radar-brod", Svojstva{})
	p.mu.Lock()
	p.iznova = true
	p.mu.Unlock()
	izmijeni(t, arhiva, `DELETE FROM spoj WHERE letva = 'gornji-brod'`)
	sada = sada.Add(time.Hour)
	p.provjeriArhivu()
	if _, ima := p.zapamcena(p.vlastita, "radar-brod"); !ima {
		t.Error("promjena dok se uči pokrenula je drugo učenje")
	}
	p.mu.Lock()
	p.iznova = false
	p.mu.Unlock()

	if _, err := baza.Exec(`DROP TABLE structures`); err != nil {
		t.Fatal(err)
	}
	izmijeni(t, arhiva, `DELETE FROM spoj WHERE letva = 'donji-brod' AND vrijeme < 1580515200`)
	sada = sada.Add(time.Hour)
	p.provjeriArhivu()
	cekajUcenjeIznova(t, p)
	if s, _ := p.zapamcena(p.svojstva, "donji-brod"); s.Raspon == nil || s.Raspon.Do != 230 {
		t.Errorf("bez registra stara svojstva nisu ostala: %+v", s.Raspon)
	}
}

// Otisak se ne zna za arhivu u memoriji ni za zatvorenu, pa se ni promjena
// ne vidi.
func TestOtisakArhive(t *testing.T) {
	mem, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if o := otisakArhive(mem); o != "" {
		t.Errorf("otisak arhive u memoriji %q", o)
	}
	p := Novi(probnaBaza(t), mem, nil, nil)
	p.provjeriArhivu()
	if p.otisak != "" {
		t.Errorf("zapamćen otisak %q", p.otisak)
	}
	mem.Close()
	if o := otisakArhive(mem); o != "" {
		t.Errorf("otisak zatvorene arhive %q", o)
	}
}
