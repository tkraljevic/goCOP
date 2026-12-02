package prognoza

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
)

func bazaDogadaja(t *testing.T) *sql.DB {
	t.Helper()
	db, err := Otvori(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// aktObrane je ovjeren akt za dionicu P.1.1 u zadani sat (studeni 2026.)
func aktObrane(id, radnja string, stupanj models.DefensePhase, dan, sat int) models.Akt {
	return models.Akt{ID: id, Radnja: radnja, Stupanj: stupanj, Status: models.AktOvjeren,
		Vrijedi: time.Date(2026, 11, dan, sat, 0, 0, 0, models.Zagreb), Dionice: []models.AktDionica{{Code: "P.1.1"}}}
}

// zapisaniDani su dani događaja iz baze, po danu, vrsti i izvoru
func zapisaniDani(t *testing.T, db *sql.DB) []DanDogadaja {
	t.Helper()
	rows, err := db.Query(`SELECT dan, vrsta, izvor FROM dani_dogadaja ORDER BY dan, vrsta, izvor`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []DanDogadaja
	for rows.Next() {
		var d DanDogadaja
		if err := rows.Scan(&d.Dan, &d.Vrsta, &d.Izvor); err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

func daniVrste(dani []DanDogadaja, vrsta string) []string {
	var out []string
	for _, d := range dani {
		if d.Vrsta == vrsta {
			out = append(out, d.Dan)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Obrana od uspostave do prekida daje sve dane između, i dan uspostave i
// dan prekida; razdoblje koje još traje ide do danas
func TestDaniObrane(t *testing.T) {
	akti := []models.Akt{
		aktObrane("u1", models.AktUspostava, models.PhasePrep, 3, 22),
		aktObrane("p1", models.AktPrekid, models.PhasePrep, 5, 1),
		aktObrane("u2", models.AktUspostava, models.PhaseRegular, 20, 8),
	}
	sad := time.Date(2026, 11, 21, 12, 0, 0, 0, models.Zagreb)
	got := daniVrste(DaniObrane(akti, sad), DogadajObrana)
	want := []string{"2026-11-03", "2026-11-04", "2026-11-05", "2026-11-20", "2026-11-21"}
	if !slices.Equal(got, want) {
		t.Errorf("dani obrane %v, treba %v", got, want)
	}
	if len(DaniObrane(nil, sad)) != 0 {
		t.Error("bez akata nema obrane")
	}
}

// Dan akta je dan kad vrijedi, po našem vremenu (ponoć UTC je već idući dan
// kod nas); akt koji nije ovjeren ne čuva ništa
func TestDaniAkata(t *testing.T) {
	a := aktObrane("a1", models.AktUspostava, models.PhasePrep, 3, 0)
	a.Vrijedi = time.Date(2026, 11, 2, 23, 30, 0, 0, time.UTC)
	nacrt := aktObrane("a2", models.AktUspostava, models.PhasePrep, 9, 8)
	nacrt.Status = "nacrt"
	got := DaniAkata([]models.Akt{a, nacrt, {Status: models.AktOvjeren}})
	if len(got) != 1 || got[0] != (DanDogadaja{Dan: "2026-11-03", Vrsta: DogadajAkt, Izvor: "a1"}) {
		t.Errorf("dani akata %+v", got)
	}
}

// Voda na pragu ili iznad daje dan, jednom po danu; prije od se ne gleda
func TestDaniPraga(t *testing.T) {
	sat := func(dan, h int, cm float64) models.HidroTocka {
		return models.HidroTocka{Kad: time.Date(2026, 11, dan, h, 0, 0, 0, models.Zagreb), Vrijednost: cm}
	}
	niz := []models.HidroTocka{sat(1, 6, 500), sat(4, 6, 299), sat(4, 7, 300), sat(4, 8, 320), sat(5, 6, 250), sat(6, 1, 301)}
	got := DaniPraga("batina", niz, 300, time.Date(2026, 11, 2, 0, 0, 0, 0, models.Zagreb))
	if d := daniVrste(got, DogadajPrag); !slices.Equal(d, []string{"2026-11-04", "2026-11-06"}) || len(got) != 2 || got[0].Izvor != "batina" {
		t.Errorf("dani praga %+v", got)
	}
}

func upisiIzdanje(t *testing.T, db *sql.DB, letva string, izdano int64, vrijednosti ...float64) {
	t.Helper()
	var iz []Izdana
	for i, v := range vrijednosti {
		iz = append(iz, Izdana{Letva: letva, Velicina: "vodostaj", Izdano: izdano, Ciljni: izdano + int64(i) + 1, Vrijednost: v, Dolje: v, Gore: v, Model: "test"})
	}
	if err := SpremiIzdane(db, iz); err != nil {
		t.Fatal(err)
	}
}

// Izdanje koje je prognoziralo vodu na pragu čuva svoj dan; drugi pregled
// čita samo nova izdanja i zadnja dva dana, a letva bez praga se ne gleda
func TestDaniPrognozePraga(t *testing.T) {
	db := bazaDogadaja(t)
	sat := time.Date(2026, 11, 3, 23, 0, 0, 0, time.UTC).Unix() / 3600 // 4. 11. kod nas
	upisiIzdanje(t, db, "batina", sat, 280, 310, 290)
	upisiIzdanje(t, db, "batina", sat-100, 200, 210)
	upisiIzdanje(t, db, "apatin", sat, 900)
	pragovi := map[string]float64{"batina": 300}

	dani, dokle, err := DaniPrognozePraga(db, pragovi)
	if err != nil {
		t.Fatal(err)
	}
	if len(dani) != 1 || dani[0] != (DanDogadaja{Dan: "2026-11-04", Vrsta: DogadajPrognozaPraga, Izvor: "batina"}) || dokle != sat {
		t.Fatalf("prvi pregled %+v, dokle %d", dani, dokle)
	}
	if _, err := ZapisiDaneDogadaja(db, dani, dokle); err != nil {
		t.Fatal(err)
	}
	// novo izdanje 3 dana poslije: zadnja dva dana prije granice čitaju se
	// opet (isti sat zna se izdati ponovno), starije više ne
	upisiIzdanje(t, db, "batina", sat+72, 350)
	upisiIzdanje(t, db, "batina", sat-49, 999)
	dani, dokle, err = DaniPrognozePraga(db, pragovi)
	if err != nil {
		t.Fatal(err)
	}
	if d := daniVrste(dani, DogadajPrognozaPraga); !slices.Equal(d, []string{"2026-11-04", "2026-11-07"}) || dokle != sat+72 {
		t.Errorf("drugi pregled %v, dokle %d", d, dokle)
	}
}

// Isti dan se zapisuje jednom; čuvaju se dani u pojasu oko događaja, tjedan
// oko obrane i tri dana oko ostalog
func TestZapisiICuvaniDani(t *testing.T) {
	db := bazaDogadaja(t)
	dani := []DanDogadaja{
		{Dan: "2026-11-10", Vrsta: DogadajObrana, Izvor: "P.1.1"},
		{Dan: "2026-12-01", Vrsta: DogadajPrag, Izvor: "batina"},
		{Dan: "2026-12-01", Vrsta: DogadajPrag, Izvor: "batina"},
	}
	n, err := ZapisiDaneDogadaja(db, dani, 0)
	if err != nil || n != 2 {
		t.Fatalf("novih %d, %v; treba 2", n, err)
	}
	if n, err := ZapisiDaneDogadaja(db, dani, 0); err != nil || n != 0 {
		t.Errorf("ponovni upis: novih %d, %v", n, err)
	}
	cuva, err := CuvaniDani(db)
	if err != nil {
		t.Fatal(err)
	}
	for dan, treba := range map[string]bool{
		"2026-11-02": false, "2026-11-03": true, "2026-11-17": true, "2026-11-18": false,
		"2026-11-27": false, "2026-11-28": true, "2026-12-04": true, "2026-12-05": false,
	} {
		if cuva[dan] != treba {
			t.Errorf("%s: čuva %v, treba %v", dan, cuva[dan], treba)
		}
	}
	if popis := zapisaniDani(t, db); len(popis) != 2 || popis[0].Vrsta != DogadajObrana {
		t.Errorf("zapisano %+v", popis)
	}
	if _, err := db.Exec(`INSERT INTO dani_dogadaja VALUES ('nije datum', 'prag', '')`); err != nil {
		t.Fatal(err)
	}
	if _, err := CuvaniDani(db); err != nil {
		t.Errorf("dan koji nije datum ruši čitanje: %v", err)
	}
}

// Prekinut pregled (greška pri zapisu) ne pomiče granicu, pa se ponovi
func TestDokleSeNePomičeBezZapisa(t *testing.T) {
	db := bazaDogadaja(t)
	sat := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC).Unix() / 3600
	upisiIzdanje(t, db, "batina", sat, 400)
	if _, _, err := DaniPrognozePraga(db, map[string]float64{"batina": 300}); err != nil {
		t.Fatal(err)
	}
	dani, _, err := DaniPrognozePraga(db, map[string]float64{"batina": 300})
	if err != nil || len(dani) != 1 {
		t.Errorf("bez zapisa pregled mora opet vidjeti isto izdanje: %+v, %v", dani, err)
	}
}

// Zatvorena baza javlja grešku na svakom koraku
func TestDaniDogadajaGreske(t *testing.T) {
	db := bazaDogadaja(t)
	_ = db.Close()
	if _, _, err := DaniPrognozePraga(db, nil); err == nil {
		t.Error("pregled izdanja na zatvorenoj bazi")
	}
	if _, err := ZapisiDaneDogadaja(db, nil, 1); err == nil {
		t.Error("zapis na zatvorenoj bazi")
	}
	if _, err := CuvaniDani(db); err == nil {
		t.Error("čitanje na zatvorenoj bazi")
	}
}

// Tablica koja nije kakva treba (stariji ili tuđi zapis) javlja grešku, ne
// tihi krivi broj
func TestDaniDogadajaKriveTablice(t *testing.T) {
	db := bazaDogadaja(t)
	for _, q := range []string{`DROP TABLE dani_dogadaja`, `CREATE TABLE dani_dogadaja (dan, vrsta, izvor)`,
		`INSERT INTO dani_dogadaja VALUES (NULL, 'prag', '')`, `DROP TABLE izdane`,
		`CREATE TABLE izdane (letva, velicina, izdano, vrijednost)`, `INSERT INTO izdane VALUES (NULL, 'vodostaj', 5, 1)`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := CuvaniDani(db); err == nil {
		t.Error("dan NULL prošao bez greške")
	}
	if _, _, err := DaniPrognozePraga(db, nil); err == nil {
		t.Error("letva NULL prošla bez greške")
	}
	if _, err := db.Exec(`DROP TABLE izdane`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := DaniPrognozePraga(db, nil); err == nil {
		t.Error("pregled bez tablice izdane")
	}

	db = bazaDogadaja(t)
	if _, err := db.Exec(`DROP TABLE dani_dogadaja_do`); err != nil {
		t.Fatal(err)
	}
	if _, err := ZapisiDaneDogadaja(db, nil, 5); err == nil {
		t.Error("granica bez tablice prošla")
	}
	if _, err := db.Exec(`DROP TABLE dani_dogadaja`); err != nil {
		t.Fatal(err)
	}
	if _, err := ZapisiDaneDogadaja(db, []DanDogadaja{{Dan: "2026-11-01", Vrsta: DogadajPrag}}, 0); err == nil {
		t.Error("zapis bez tablice prošao")
	}
}
