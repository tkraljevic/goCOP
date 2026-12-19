package plato

import (
	"context"
	"database/sql"
	"slices"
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

// Prvi i zadnji sat pod oznakom ne uče; sat prije i sat poslije uče.
// Oznaka koja ne počne ni završi na puni sat pokrije samo sate u svojim
// granicama.
func TestBezOznakaGranice(t *testing.T) {
	tocke := niz(0, 1, 2, 3, 4, 5, 6, 7, 8)
	sati := func(tt []Tocka) []int {
		var out []int
		for _, x := range tt {
			out = append(out, x.Kad.Hour())
		}
		return out
	}
	for ime, slucaj := range map[string]struct {
		oznake []Oznaka
		ostaje []int
	}{
		"puni sati":    {[]Oznaka{{Od: sat(2), Do: sat(5)}}, []int{0, 1, 6, 7}},
		"usred sata":   {[]Oznaka{{Od: sat(2).Add(20 * time.Minute), Do: sat(5).Add(50 * time.Minute)}}, []int{0, 1, 2, 6, 7}},
		"otvorena":     {[]Oznaka{{Od: sat(6)}}, []int{0, 1, 2, 3, 4, 5}},
		"dvije oznake": {[]Oznaka{{Od: sat(0), Do: sat(0)}, {Od: sat(7), Do: sat(9)}}, []int{1, 2, 3, 4, 5, 6}},
		"bez oznaka":   {nil, []int{0, 1, 2, 3, 4, 5, 6, 7}},
	} {
		if got := sati(bezOznaka(tocke, slucaj.oznake)); !slices.Equal(got, slucaj.ostaje) {
			t.Errorf("%s: ostaju sati %v, želim %v", ime, got, slucaj.ostaje)
		}
	}
	if len(tocke) != 8 || tocke[2].Kad.Hour() != 2 {
		t.Error("bezOznaka je promijenila ulazni niz")
	}
}

// Otisak oznaka mijenja se s novom, zatvorenom, obrisanom i razmjenom
// stiglom oznakom, i onom sa starijim vremenom izmjene; bez tablice je
// prazan.
func TestOtisakOznaka(t *testing.T) {
	baza := probnaBaza(t)
	vidjeno := map[string]string{}
	pogledaj := func(korak string) {
		t.Helper()
		o := otisakOznaka(baza)
		if o == "" {
			t.Fatalf("%s: prazan otisak", korak)
		}
		for k, v := range vidjeno {
			if v == o {
				t.Errorf("%s: otisak isti kao nakon „%s”", korak, k)
			}
		}
		vidjeno[korak] = o
	}
	pogledaj("bez oznaka")
	oznaci(t, baza, "o1", "donji-brod", satGodine(1000), time.Time{})
	pogledaj("nova")
	if _, err := baza.Exec(`UPDATE kvarovi_uredjaja SET do_ = ? WHERE id = 'o1'`, satGodine(1099)); err != nil {
		t.Fatal(err)
	}
	pogledaj("zatvorena")
	oznaci(t, baza, "o2", "gornji-brod", satGodine(10), satGodine(20))
	pogledaj("druga")
	if _, err := baza.Exec(`UPDATE kvarovi_uredjaja SET od = ?, updated_at = ? WHERE id = 'o2'`, satGodine(11), time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	pogledaj("starija izmjena")
	if _, err := baza.Exec(`DELETE FROM kvarovi_uredjaja WHERE id = 'o1'`); err != nil {
		t.Fatal(err)
	}
	pogledaj("obrisana")
	if o := otisakOznaka(baza); o != vidjeno["obrisana"] {
		t.Error("otisak se mijenja bez promjene")
	}
	if _, err := baza.Exec(`DROP TABLE kvarovi_uredjaja`); err != nil {
		t.Fatal(err)
	}
	if o := otisakOznaka(baza); o != "" {
		t.Errorf("otisak bez tablice %q", o)
	}
	p := Novi(baza, probnaArhiva(t, nil), nil, nil)
	if o := p.otisakUcenja(); o != "" {
		t.Errorf("otisak učenja bez oznaka %q", o)
	}
}

// Nova ručna oznaka pokrene učenje iznova i kad se arhiva nije
// promijenila: sati pod njom više ne uče ni svojstva ni vlastita svojstva.
// Vlastita svojstva dotad vrijede stara, pa ih stranica ne čeka.
func TestUcenjeIznovaNakonOznake(t *testing.T) {
	ctx := context.Background()
	arhiva := probnaArhiva(t, map[string][]Tocka{
		"donji-brod":  godinaSKvarom(1000),
		"gornji-brod": godisnji(2020, 60, 1, 0),
		"ustava-brod": godinaSKvarom(2000),
	})
	baza := probnaBaza(t)
	p := Novi(baza, arhiva, nil, nil)
	sada := sat(10)
	p.sada = func() time.Time { return sada }
	if s, err := p.Svojstva(ctx, "donji-brod"); err != nil || s.Raspon == nil || s.Raspon.Do < 1400 {
		t.Fatalf("prije oznake %+v %v", s.Raspon, err)
	}
	if v := p.Vlastita(ctx, "ustava-brod"); v.Raspon == nil || v.Raspon.Do < 1400 {
		t.Fatalf("vlastita prije oznake %+v", v.Raspon)
	}
	oznaci(t, baza, "o1", "donji-brod", satGodine(1000), satGodine(1099))
	oznaci(t, baza, "o2", "ustava-brod", satGodine(2000), satGodine(2099))
	sada = sada.Add(time.Hour)
	p.provjeriArhivu()
	if _, ima := p.zapamcena(p.vlastita, "ustava-brod"); !ima {
		t.Error("vlastita svojstva zaboravljena dok se uči iznova")
	}
	cekajUcenjeIznova(t, p)
	if s, _ := p.zapamcena(p.svojstva, "donji-brod"); s.Raspon == nil || s.Raspon.Do != 230 {
		t.Errorf("svojstva nakon oznake %+v", s.Raspon)
	}
	if v, _ := p.zapamcena(p.vlastita, "donji-brod"); v.Raspon == nil || v.Raspon.Do != 230 {
		t.Errorf("vlastita letve nakon oznake %+v", v.Raspon)
	}
	if v, _ := p.zapamcena(p.vlastita, "ustava-brod"); v.Raspon == nil || v.Raspon.Do != 230 {
		t.Errorf("vlastita druge letve nakon oznake %+v", v.Raspon)
	}
}

// Kad učenje iznova ne uspije (registar se ne da pročitati), ostaju stara
// svojstva, a letva se uči opet idući sat, i uz isti otisak.
func TestNeuspjeloUcenjeIznovaPonavljaSe(t *testing.T) {
	ctx := context.Background()
	arhiva := probnaArhiva(t, map[string][]Tocka{"donji-brod": godinaSKvarom(1000)})
	baza := probnaBaza(t)
	p := Novi(baza, arhiva, nil, nil)
	sada := sat(10)
	p.sada = func() time.Time { return sada }
	if _, err := p.Svojstva(ctx, "donji-brod"); err != nil {
		t.Fatal(err)
	}
	stari := p.otisak
	if _, err := baza.Exec(`ALTER TABLE structures RENAME TO structures_stara`); err != nil {
		t.Fatal(err)
	}
	oznaci(t, baza, "o1", "donji-brod", satGodine(1000), satGodine(1099))
	sada = sada.Add(time.Hour)
	p.provjeriArhivu()
	cekajUcenjeIznova(t, p)
	novi := p.otisak
	if s, _ := p.zapamcena(p.svojstva, "donji-brod"); novi == stari || s.Raspon == nil || s.Raspon.Do < 1400 ||
		!slices.Equal(p.ponovi.svojstva, []string{"donji-brod"}) {
		t.Errorf("neuspjelo učenje: otisak promijenjen %v, raspon %+v, za ponoviti %+v", novi != stari, s.Raspon, p.ponovi)
	}
	if _, err := baza.Exec(`ALTER TABLE structures_stara RENAME TO structures`); err != nil {
		t.Fatal(err)
	}
	sada = sada.Add(time.Hour)
	p.provjeriArhivu()
	cekajUcenjeIznova(t, p)
	if s, _ := p.zapamcena(p.svojstva, "donji-brod"); p.otisak != novi || s.Raspon == nil || s.Raspon.Do != 230 || !p.ponovi.prazno() {
		t.Errorf("iduće učenje: otisak isti %v, raspon %+v, za ponoviti %+v", p.otisak == novi, s.Raspon, p.ponovi)
	}
}

// Letve kojima učenje iznova uspije zadrže nova svojstva i novi otisak.
// Idući sat uči se opet samo letva kojoj nije uspjelo, a dotad vrijede
// njezina stara svojstva. Radar Brod ima oznaku koja se ne da pročitati,
// pa mu se ne daju naučiti ni svojstva ni vlastita svojstva. Nalaz pregleda
// #1117.
func TestUcenjeIznovaPonavljaSamoNeuspjele(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	p := Novi(baza, probnaArhiva(t, map[string][]Tocka{"donji-brod": godinaSKvarom(1000), "radar-brod": godinaSKvarom(2000)}), nil, nil)
	sada := sat(10)
	p.sada = func() time.Time { return sada }
	for _, l := range []string{"donji-brod", "radar-brod"} {
		if _, err := p.Svojstva(ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	stari := p.otisak
	oznaci(t, baza, "o1", "donji-brod", satGodine(1000), satGodine(1099))
	if _, err := baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id, created_at, updated_at)
		VALUES ('o2', 'radar-brod', 'nije vrijeme', 'izmišljen razlog', 'Ana Anić', 'aanic', '', '', ?, ?)`, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	sada = sada.Add(time.Hour)
	p.provjeriArhivu()
	cekajUcenjeIznova(t, p)
	if s, _ := p.zapamcena(p.svojstva, "donji-brod"); p.otisak == stari || s.Raspon == nil || s.Raspon.Do != 230 {
		t.Errorf("letva koja je uspjela: otisak promijenjen %v, raspon %+v", p.otisak != stari, s.Raspon)
	}
	if r, _ := p.zapamcena(p.svojstva, "radar-brod"); r.Raspon == nil || r.Raspon.Do < 1400 {
		t.Errorf("letva koja nije uspjela izgubila je stara svojstva: %+v", r.Raspon)
	}
	samoRadar := zaPonoviti{svojstva: []string{"radar-brod"}, vlastita: []string{"radar-brod"}}
	if !slices.Equal(p.ponovi.svojstva, samoRadar.svojstva) || !slices.Equal(p.ponovi.vlastita, samoRadar.vlastita) {
		t.Errorf("za ponoviti %+v, želim samo Radar Brod", p.ponovi)
	}

	// idući sat, uz isti otisak, uči se samo Radar Brod
	p.zapamti(p.svojstva, "donji-brod", Svojstva{Prag: -7})
	sada = sada.Add(time.Hour)
	p.provjeriArhivu()
	cekajUcenjeIznova(t, p)
	if s, _ := p.zapamcena(p.svojstva, "donji-brod"); s.Prag != -7 {
		t.Errorf("Donji Brod je učen iznova uz isti otisak: %+v", s)
	}
	if !slices.Equal(p.ponovi.svojstva, samoRadar.svojstva) || !slices.Equal(p.ponovi.vlastita, samoRadar.vlastita) {
		t.Errorf("za ponoviti nakon drugog pokušaja %+v", p.ponovi)
	}

	// kad se oznaka obriše, otisak se promijeni i sve se uči iznova
	if _, err := baza.Exec(`DELETE FROM kvarovi_uredjaja WHERE id = 'o2'`); err != nil {
		t.Fatal(err)
	}
	sada = sada.Add(time.Hour)
	p.provjeriArhivu()
	cekajUcenjeIznova(t, p)
	if s, _ := p.zapamcena(p.svojstva, "donji-brod"); s.Prag == -7 || !p.ponovi.prazno() {
		t.Errorf("nakon popravka: Donji Brod %+v, za ponoviti %+v", s, p.ponovi)
	}
}

// Kad se otisak promijeni dok se uči iznova, uči se još jednom, za novi
// otisak, i tek se on zapamti.
func TestUcenjeIznovaZaNoviOtisak(t *testing.T) {
	arhiva := probnaArhiva(t, map[string][]Tocka{"donji-brod": godinaSKvarom(1000)})
	p := Novi(probnaBaza(t), arhiva, nil, nil)
	p.svojstva["donji-brod"] = Svojstva{}
	promijenjen := false
	sada := sat(10)
	// registar zove sat pod p.mu, usred učenja: tada stigne novi otisak
	p.sada = func() time.Time {
		if p.iznova && !promijenjen {
			promijenjen = true
			p.novi = "drugi"
		}
		return sada
	}
	p.novi, p.iznova = "prvi", true
	p.uciIznova()
	if !promijenjen || p.otisak != "drugi" || p.iznova {
		t.Errorf("otisak %q, uči se %v, promijenjen usred učenja %v", p.otisak, p.iznova, promijenjen)
	}
}

// Otisak se gleda jednom na sat: dvije promjene oznaka u istom satu
// pokrenu jedno učenje, a promjena u idućem satu drugo.
func TestOtisakJednomNaSat(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	p := Novi(baza, probnaArhiva(t, map[string][]Tocka{"donji-brod": godinaSKvarom(1000)}), nil, nil)
	sada := sat(10)
	p.sada = func() time.Time { return sada }
	if _, err := p.Svojstva(ctx, "donji-brod"); err != nil {
		t.Fatal(err)
	}
	prvi := p.otisak
	oznaci(t, baza, "o1", "donji-brod", satGodine(1000), satGodine(1049))
	sada = sada.Add(30 * time.Minute)
	p.provjeriArhivu()
	if p.otisak != prvi || p.iznova {
		t.Error("otisak pogledan dvaput u istom satu")
	}
	sada = sada.Add(30 * time.Minute)
	p.provjeriArhivu()
	cekajUcenjeIznova(t, p)
	drugi := p.otisak
	oznaci(t, baza, "o2", "donji-brod", satGodine(1050), satGodine(1099))
	p.provjeriArhivu()
	if p.otisak != drugi || drugi == prvi {
		t.Error("u istom satu otisak je pogledan opet")
	}
	sada = sada.Add(time.Hour)
	p.provjeriArhivu()
	cekajUcenjeIznova(t, p)
	if p.otisak == drugi {
		t.Error("u idućem satu otisak nije pogledan")
	}
}

// Kad se vlastita svojstva ne daju naučiti iznova (oznake se ne daju
// pročitati), ostaju stara, a letva se uči opet.
func TestVlastitaIznovaBezOznaka(t *testing.T) {
	baza := probnaBaza(t)
	if _, err := baza.Exec(`DROP TABLE kvarovi_uredjaja`); err != nil {
		t.Fatal(err)
	}
	p := Novi(baza, probnaArhiva(t, map[string][]Tocka{"donji-brod": godinaSKvarom(1000)}), nil, nil)
	p.vlastita["donji-brod"] = Svojstva{Prag: -1}
	if n := p.nauciIznova(zaPonoviti{vlastita: []string{"donji-brod"}}); !slices.Equal(n.vlastita, []string{"donji-brod"}) || len(n.svojstva) != 0 {
		t.Errorf("učenje iznova bez oznaka: za ponoviti %+v", n)
	}
	if v, _ := p.zapamcena(p.vlastita, "donji-brod"); v.Prag != -1 {
		t.Errorf("stara vlastita svojstva nisu ostala: %+v", v)
	}
}

// Kad se oznake susjeda ne daju pročitati, svojstva se ne pamte, susjedi su
// zadani, a greška ide u učenje, ne u registar: stranica i prognoza dobiju
// zadana svojstva bez greške. Nalaz pregleda #1117.
func TestSvojstvaKadSeSusjedNeDaProcitati(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	if _, err := baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id, created_at, updated_at)
		VALUES ('o1', 'gornji-brod', 'nije vrijeme', 'izmišljen razlog', 'Ana Anić', 'aanic', '', '', ?, ?)`, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	p := Novi(baza, probnaArhiva(t, map[string][]Tocka{"donji-brod": godinaSKvarom(1000), "gornji-brod": godinaSKvarom(2000)}), nil, nil)
	s, ucenje, err := p.uciSvojstva(ctx, "donji-brod")
	if err != nil || ucenje == nil {
		t.Fatalf("greška registra %v, greška učenja %v", err, ucenje)
	}
	if len(s.Susjedi) != 1 || s.Susjedi[0].Letva != "gornji-brod" || s.Susjedi[0].Prag != BezPraga {
		t.Errorf("susjedi %+v, želim zadanog Gornjeg Broda", s.Susjedi)
	}
	if _, ima := p.zapamcena(p.svojstva, "donji-brod"); ima {
		t.Error("svojstva su zapamćena iako se susjed nije dao pročitati")
	}
	if _, err := p.Svojstva(ctx, "donji-brod"); err != nil {
		t.Errorf("stranica dobije grešku umjesto zadanih svojstava: %v", err)
	}
}
