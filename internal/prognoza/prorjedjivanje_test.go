package prognoza

import (
	"database/sql"
	"fmt"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
)

// satiNasegDana su sati (UTC) svih 24 sata našeg dana
func satiNasegDana(dan string) []int64 {
	d, _ := time.ParseInLocation(time.DateOnly, dan, models.Zagreb) // dani u testu su pisani rukom
	var out []int64
	for h := 0; h < 24; h++ {
		out = append(out, d.Add(time.Duration(h)*time.Hour).Unix()/3600)
	}
	return out
}

// izdanjeSvuda upisuje izdanje sata u sve tablice izdanja, i stariju verziju
func izdanjeSvuda(t *testing.T, db *sql.DB, h int64) {
	t.Helper()
	upisiIzdanje(t, db, "batina", h, 300, 301)
	for _, q := range []string{
		`INSERT INTO izdanja (izdano, verzija, nastalo) VALUES (?1, 1, 0)`,
		`INSERT INTO izbor (izdano, letva, inacica) VALUES (?1, 'batina', 1)`,
		`INSERT INTO kisa_izdanja (izdano, verzija, sliv, dan, mm) VALUES (?1, 1, 'drava', 0, 2)`,
		`INSERT INTO dnevne (letva, izdano, dan, ciljni, vrijednost, dolje, gore, model) VALUES ('batina', ?1, 0, ?1, 300, 300, 300, 'test')`,
		`INSERT INTO izdane_ranije (letva, velicina, izdano, verzija, ciljni, vrijednost, dolje, gore, model) VALUES ('batina', 'vodostaj', ?1, 1, ?1, 1, 1, 1, 'test')`,
		`INSERT INTO dnevne_ranije (letva, izdano, verzija, dan, ciljni, vrijednost, dolje, gore, model) VALUES ('batina', ?1, 1, 0, ?1, 1, 1, 1, 'test')`,
	} {
		if _, err := db.Exec(q, h); err != nil {
			t.Fatal(err)
		}
	}
}

// satiUTablici su sati izdanja koji su ostali u tablici, za zadani dan
func satiUTablici(t *testing.T, db *sql.DB, tablica, dan string) []int64 {
	t.Helper()
	sati := satiNasegDana(dan)
	rows, err := db.Query(`SELECT DISTINCT izdano FROM `+tablica+` WHERE izdano >= ? AND izdano <= ? ORDER BY izdano`, sati[0], sati[23])
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var h int64
		if err := rows.Scan(&h); err != nil {
			t.Fatal(err)
		}
		out = append(out, h)
	}
	return out
}

// lokalniSati su naši sati zadanih izdanja
func lokalniSati(sati []int64) []int {
	var out []int
	for _, h := range sati {
		out = append(out, satUTC(h).In(models.Zagreb).Hour())
	}
	return out
}

// bezJutarnjeg su zadržani sati bez jutarnjeg
func bezJutarnjeg(sati []int) []int {
	return slices.DeleteFunc(slices.Clone(sati), func(h int) bool { return h == JutarnjiSat })
}

// Sat koji ostaje pomiče se svaki dan; uz nisku vodu ostaje svaki šesti
func TestZadrzaniSati(t *testing.T) {
	a, b := bezJutarnjeg(zadrzaniSati("2026-11-12", false)), bezJutarnjeg(zadrzaniSati("2026-11-13", false))
	if len(a) != 1 || b[0] != (a[0]+1)%24 {
		t.Errorf("mirni dani %v, %v", a, b)
	}
	n := bezJutarnjeg(zadrzaniSati("2026-11-12", true))
	if len(n) != 4 || n[1]-n[0] != 6 || n[3] > 23 {
		t.Errorf("niska voda %v", n)
	}
}

// Jutarnje izdanje ostaje svaki dan u godini, uz mirnu i uz nisku vodu, a
// sat koji šeta prođe sve sate dana.
func TestJutarnjeIzdanjeOstajeSvakiDan(t *testing.T) {
	setali := map[int]bool{}
	for d := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC); d.Year() == 2026; d = d.AddDate(0, 0, 1) {
		dan := d.Format(time.DateOnly)
		for _, niska := range []bool{false, true} {
			sati := zadrzaniSati(dan, niska)
			if !slices.Contains(sati, JutarnjiSat) || !slices.IsSorted(sati) || len(sati) > 5 {
				t.Fatalf("%s, niska %v: sati %v", dan, niska, sati)
			}
		}
		for _, h := range zadrzaniSati(dan, false) {
			setali[h] = true
		}
	}
	if len(setali) != 24 {
		t.Errorf("sat koji šeta prošao je %d sati, treba 24", len(setali))
	}
}

// Kad u traženi sat nema izdanja, ostaje najbliže
func TestZadrzanaIzdanja(t *testing.T) {
	sati := satiNasegDana("2026-11-10")
	nekoliko := []int64{sati[2], sati[9], sati[20]}
	got := zadrzanaIzdanja(nekoliko, []int{0, 8, 23})
	if len(got) != 3 || !got[sati[2]] || !got[sati[9]] || !got[sati[20]] {
		t.Errorf("zadržana %v", got)
	}
}

// Stara izdanja: dan događaja i pojas ostaju sva, dan niske vode četiri,
// mirni dan jedno; mlađa od 90 dana sva. Iz svih tablica izdanja brišu se
// ista; starije verzije starije od granice sve. Drugi prolaz nema što brisati.
func TestProrijediIzdanja(t *testing.T) {
	db := bazaDogadaja(t)
	dani := []string{"2026-11-10", "2026-11-11", "2026-11-22", "2026-12-05"}
	for _, d := range dani {
		for _, h := range satiNasegDana(d) {
			izdanjeSvuda(t, db, h)
		}
	}
	if _, err := ZapisiDaneDogadaja(db, []DanDogadaja{
		{Dan: "2026-11-11", Vrsta: DogadajNiskaVoda, Izvor: "batina"},
		{Dan: "2026-11-20", Vrsta: DogadajPrag, Izvor: "batina"},
	}, 0); err != nil {
		t.Fatal(err)
	}
	tudja := `INSERT INTO tude (izvor, letva, izdano, ciljni, vrijednost) VALUES ('hydroinfo.hu', 'mohacs', ?, ?, 100)`
	for _, h := range satiNasegDana("2026-11-10") {
		if _, err := db.Exec(tudja, h, h+24); err != nil {
			t.Fatal(err)
		}
	}
	sad := time.Date(2027, 3, 1, 12, 0, 0, 0, models.Zagreb) // granica 1. 12.
	mirni, niska := len(zadrzaniSati("2026-11-10", false)), len(zadrzaniSati("2026-11-11", true))
	n, err := ProrijediIzdanja(db, sad)
	if err != nil || n != 24-mirni+24-niska {
		t.Fatalf("obrisano %d, %v; treba %d", n, err, 24-mirni+24-niska)
	}
	var tudjih int
	if err := db.QueryRow(`SELECT count(*) FROM tude`).Scan(&tudjih); err != nil || tudjih != 24 {
		t.Errorf("tuđe prognoze nakon prorjeđivanja: %d, %v; treba sve 24", tudjih, err)
	}
	ostaje := map[string]int{"2026-11-10": mirni, "2026-11-11": niska, "2026-11-22": 24, "2026-12-05": 24}
	for _, tablica := range []string{"izdane", "izdanja", "izbor", "kisa_izdanja", "dnevne"} {
		for d, treba := range ostaje {
			if got := satiUTablici(t, db, tablica, d); len(got) != treba {
				t.Errorf("%s %s: ostalo %d izdanja, treba %d", tablica, d, len(got), treba)
			}
		}
	}
	if got := lokalniSati(satiUTablici(t, db, "izdane", "2026-11-10")); !slices.Equal(got, zadrzaniSati("2026-11-10", false)) {
		t.Errorf("mirni dan: ostao sat %v", got)
	}
	if got := lokalniSati(satiUTablici(t, db, "izdane", "2026-11-11")); !slices.Equal(got, zadrzaniSati("2026-11-11", true)) {
		t.Errorf("niska voda: ostali sati %v", got)
	}
	for _, tablica := range []string{"izdane_ranije", "dnevne_ranije"} {
		if len(satiUTablici(t, db, tablica, "2026-11-22")) != 0 || len(satiUTablici(t, db, tablica, "2026-12-05")) != 24 {
			t.Errorf("%s: starije verzije nisu obrisane do granice", tablica)
		}
	}
	if n, err := ProrijediIzdanja(db, sad); n != 0 || err != nil {
		t.Errorf("drugi prolaz: %d, %v", n, err)
	}
}

// Obrana traje kad je danas zapisan dan obrane
func TestTrajeObrana(t *testing.T) {
	db := bazaDogadaja(t)
	sad := time.Date(2026, 11, 23, 9, 0, 0, 0, models.Zagreb)
	if traje, err := TrajeObrana(db, sad); traje || err != nil {
		t.Errorf("bez obrane: %v, %v", traje, err)
	}
	if _, err := ZapisiDaneDogadaja(db, []DanDogadaja{{Dan: "2026-11-23", Vrsta: DogadajObrana, Izvor: "P.1.1"}}, 0); err != nil {
		t.Fatal(err)
	}
	if traje, err := TrajeObrana(db, sad); !traje || err != nil {
		t.Errorf("obrana: %v, %v", traje, err)
	}
	if traje, err := TrajeObrana(db, sad.AddDate(0, 0, 1)); traje || err != nil {
		t.Errorf("dan poslije obrane: %v, %v", traje, err)
	}
	_ = db.Close()
	if _, err := TrajeObrana(db, sad); err == nil {
		t.Error("zatvorena baza")
	}
}

// Kvar tablice zaustavi prorjeđivanje s greškom; dan koji nije prorijeđen
// ne pomiče granicu, pa se ponovi
func TestProrijediIzdanjaGreske(t *testing.T) {
	sad := time.Date(2027, 3, 1, 12, 0, 0, 0, models.Zagreb)
	kvar := func(upiti ...string) *sql.DB {
		db := bazaDogadaja(t)
		for _, h := range satiNasegDana("2026-11-10")[:3] {
			izdanjeSvuda(t, db, h)
		}
		for _, q := range upiti {
			if _, err := db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		return db
	}
	pola := fmt.Sprintf("%d.5", satiNasegDana("2026-11-10")[0])
	for ime, upiti := range map[string][]string{
		"izdane":              {`DROP TABLE izdane`},
		"dnevne":              {`DROP TABLE dnevne`},
		"izdanja":             {`DROP TABLE izdanja`},
		"granica":             {`DROP TABLE dani_dogadaja_do`},
		"dani događaja":       {`DROP TABLE dani_dogadaja`},
		"niska voda":          {`DROP TABLE dani_dogadaja`, `CREATE TABLE dani_dogadaja (dan, vrsta, izvor)`, `INSERT INTO dani_dogadaja VALUES (NULL, 'niska-voda', '')`},
		"starije verzije":     {`DROP TABLE izdane_ranije`},
		"starije dnevne":      {`DROP TABLE dnevne_ranije`},
		"sat koji nije broj":  {`DROP TABLE izbor`, `CREATE TABLE izbor (izdano, letva, inacica)`, `INSERT INTO izbor VALUES (` + pola + `, 'batina', 1)`},
		"izdane bez veličine": {`DROP TABLE izdane`, `CREATE TABLE izdane (letva, izdano)`, `INSERT INTO izdane VALUES ('batina', 5)`},
		"starije zaključane":  {`CREATE TRIGGER ne BEFORE DELETE ON izdane_ranije BEGIN SELECT RAISE(ABORT, 'ne'); END`},
		"brisanje zaključano": {`CREATE TRIGGER ne BEFORE DELETE ON kisa_izdanja BEGIN SELECT RAISE(ABORT, 'ne'); END`},
		"granica zaključana":  {`CREATE TRIGGER ne BEFORE INSERT ON dani_dogadaja_do BEGIN SELECT RAISE(ABORT, 'ne'); END`},
	} {
		if _, err := ProrijediIzdanja(kvar(upiti...), sad); err == nil {
			t.Errorf("%s: kvar nije javljen", ime)
		}
	}
	db := kvar()
	_ = db.Close()
	if _, err := ProrijediIzdanja(db, sad); err == nil {
		t.Error("zatvorena baza")
	}
	if err := prorijediDan(db, nil, danIzdanja{}); err == nil {
		t.Error("dan na zatvorenoj bazi")
	}
	if _, err := skupDana(db, DogadajNiskaVoda); err == nil {
		t.Error("dani na zatvorenoj bazi")
	}
}

// Dan označen rukom ostaje sa svim izdanjima, bez pojasa oko sebe; oznaka
// maknuta prije prorjeđivanja više ga ne čuva
func TestRucniDanOstajeCijeli(t *testing.T) {
	db := bazaDogadaja(t)
	for _, d := range []string{"2026-11-09", "2026-11-10", "2026-11-11", "2026-11-12"} {
		for _, h := range satiNasegDana(d) {
			izdanjeSvuda(t, db, h)
		}
	}
	if err := PostaviRucneDane(db, []string{"2026-11-10", "2026-11-12"}); err != nil {
		t.Fatal(err)
	}
	if err := PostaviRucneDane(db, []string{"2026-11-10", "2026-11-10"}); err != nil { // 12. 11. maknut
		t.Fatal(err)
	}
	if _, err := ProrijediIzdanja(db, time.Date(2027, 3, 1, 12, 0, 0, 0, models.Zagreb)); err != nil {
		t.Fatal(err)
	}
	mirni := func(d string) int { return len(zadrzaniSati(d, false)) }
	for d, treba := range map[string]int{"2026-11-09": mirni("2026-11-09"), "2026-11-10": 24, "2026-11-11": mirni("2026-11-11"), "2026-11-12": mirni("2026-11-12")} {
		if got := satiUTablici(t, db, "izdane", d); len(got) != treba {
			t.Errorf("%s: ostalo %d izdanja, treba %d", d, len(got), treba)
		}
	}
	if PojasDogadaja(DogadajRucno) != 0 {
		t.Error("dan označen rukom ne smije čuvati susjedne dane")
	}

	if _, err := db.Exec(`CREATE TRIGGER ne BEFORE INSERT ON dani_dogadaja BEGIN SELECT RAISE(ABORT, 'ne'); END`); err != nil {
		t.Fatal(err)
	}
	if err := PostaviRucneDane(db, []string{"2026-11-10"}); err == nil {
		t.Error("upis zaključan, a greška nije javljena")
	}
	if _, err := db.Exec(`DROP TABLE dani_dogadaja`); err != nil {
		t.Fatal(err)
	}
	if err := PostaviRucneDane(db, nil); err == nil {
		t.Error("bez tablice, a greška nije javljena")
	}
	_ = db.Close() // zatvorena baza
	if err := PostaviRucneDane(db, nil); err == nil {
		t.Error("zatvorena baza")
	}
}
