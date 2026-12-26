package prognoza

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gocopdb "gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/plato"
)

// Zaključava da dnevne vrijednosti iz operativnih očitanja (prenesene
// prognoze i pričuvni izračun) idu kroz isto sito kao satni lanac: sati
// kvara mjernog uređaja i lažni skok ne ulaze u srednjak dana, a ono što je
// sito izbacilo ne ide u napomene izdanja.
func TestDnevneIzEvidencijeKrozSito(t *testing.T) {
	sada := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	dan := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	db := praznaOcitanjaRacuna(t)
	upisi := func(kad time.Time, cm int) {
		t.Helper()
		if _, err := db.Exec(`INSERT OR IGNORE INTO stations VALUES ('v', 'vodograd')`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO readings (station_id, measured_at, level_cm, source) VALUES ('v', ?, ?, ?)`,
			kad, cm, models.ReadingSourceImport); err != nil {
			t.Fatal(err)
		}
	}
	for h := range 24 {
		cm := 100
		if h >= 10 && h <= 13 {
			cm = 103 // uređaj u kvaru
		}
		upisi(dan.Add(time.Duration(h)*time.Hour), cm)
		skok := 100
		if h == 5 {
			skok = 600 // lažni skok
		}
		upisi(dan.AddDate(0, 0, 1).Add(time.Duration(h)*time.Hour), skok)
	}
	upisi(dan.AddDate(0, 0, 2).Add(3*time.Hour), 100) // jedan sat ne daje srednjak
	kvar := plato.Kvar{Od: dan.Add(10 * time.Hour), Do: dan.Add(13 * time.Hour), Susjed: &plato.Pomak{}}
	o := &Osvjezivac{Ocitanja: db, Arhiva: arhivaDnevnihOdDana(t, dan, nil), Kvarovi: &kvaroviZadani{kvarovi: []plato.Kvar{kvar}}}
	ctx := sBiljeznikomSkokova(sBiljeznikomKvarova(context.Background()))

	got := o.dnevneIzEvidencije(ctx, "vodograd", sada)
	if v, ima := got["2026-12-10"]; !ima || v != 100 {
		t.Errorf("dan s kvarom: %v (ima %v), očekivano 100 bez sati kvara", v, ima)
	}
	if v, ima := got["2026-12-11"]; !ima || v != 100 {
		t.Errorf("dan sa skokom: %v (ima %v), očekivano 100 bez skoka", v, ima)
	}
	if v, ima := got["2026-12-12"]; ima {
		t.Errorf("dan s jednim satom dobio je srednjak %v", v)
	}
	if k := kvaroviIzdanja(ctx); len(k) != 0 {
		t.Errorf("kvarovi iz dnevnih vrijednosti ušli su u napomene izdanja: %+v", k)
	}
	if s := skokoviIzdanja(ctx); len(s) != 0 {
		t.Errorf("skokovi iz dnevnih vrijednosti ušli su u napomene izdanja: %+v", s)
	}
	if v, _ := (bezBiljezenja{context.WithValue(ctx, kljucIznova{}, true)}).Value(kljucIznova{}).(bool); !v {
		t.Error("kontekst bez bilježenja izgubio je ostale vrijednosti")
	}
	if got := (&Osvjezivac{}).dnevneIzEvidencije(ctx, "vodograd", sada); got != nil {
		t.Errorf("bez evidencije: %v", got)
	}
	// Bez arhive nema ni sati kvara u njoj, pa dani iz evidencije ulaze, i
	// kad je arhive nema u postavkama i kad njezine datoteke nema (otvara se
	// samo za čitanje; nalaz ponovnog pregleda #1117).
	put := filepath.Join(t.TempDir(), "nema.db")
	nema := arhivaSamoZaCitanje(t, put)
	for ime, arhiva := range map[string]*sql.DB{"bez arhive": nil, "datoteke arhive nema": nema} {
		o := &Osvjezivac{Ocitanja: db, Arhiva: arhiva, ArhivaPut: put, Kvarovi: &kvaroviZadani{kvarovi: []plato.Kvar{kvar}}}
		got := o.dnevneIzEvidencije(ctx, "vodograd", sada)
		if v, ima := got["2026-12-10"]; !ima || v != 100 {
			t.Errorf("%s: dan s kvarom %v (ima %v), očekivano 100", ime, v, ima)
		}
	}
	// Bez staze se ne zna da arhive nema, pa ni dana nema.
	o = &Osvjezivac{Ocitanja: db, Arhiva: nema, Kvarovi: &kvaroviZadani{kvarovi: []plato.Kvar{kvar}}}
	if got := o.dnevneIzEvidencije(ctx, "vodograd", sada); got != nil {
		t.Errorf("arhiva bez staze koja se ne da otvoriti: %v", got)
	}
}

// Nalaz pregleda #1117: datoteka arhive koja postoji, a ne da se otvoriti
// (prava, zaključan disk, krivi vlasnik), nije „arhive nema”. Kvarovi se
// tada ne znaju, pa evidencija ne dopunjuje ništa, a to se javi jednom.
func TestDnevneIzEvidencijeArhivaBezPravaCitanja(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root čita i datoteku bez prava čitanja")
	}
	sada := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	ocitanja := praznaOcitanjaRacuna(t)
	for h := range 24 {
		dodajOcitanje(t, ocitanja, "vodograd", time.Date(2026, 12, 10, h, 0, 0, 0, time.UTC), 100, nil)
	}
	put := filepath.Join(t.TempDir(), "arhiva.db")
	if err := os.WriteFile(put, nil, 0o000); err != nil {
		t.Fatal(err)
	}
	o := &Osvjezivac{Ocitanja: ocitanja, Arhiva: arhivaSamoZaCitanje(t, put), ArhivaPut: put}
	var zapis bytes.Buffer
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	for range 2 {
		if got := o.dnevneIzEvidencije(context.Background(), "vodograd", sada); got != nil {
			t.Errorf("arhiva bez prava čitanja: %v", got)
		}
	}
	if n := strings.Count(zapis.String(), "sati kvara nisu pročitani"); n != 1 {
		t.Errorf("poruka %d puta, želim jednom: %q", n, zapis.String())
	}
	o.javiArhivu(nil) // arhiva se opet pročitala
	o.javiArhivu(errors.New("opet ne"))
	if n := strings.Count(zapis.String(), "sati kvara nisu pročitani"); n != 2 {
		t.Errorf("nakon čitanja poruka mora doći opet: %q", zapis.String())
	}
}

// arhivaSamoZaCitanje otvara arhivu na stazi put samo za čitanje, kao
// program; datoteka se ne stvara.
func arhivaSamoZaCitanje(t *testing.T, put string) *sql.DB {
	t.Helper()
	arhiva, err := sql.Open("sqlite", gocopdb.SamoZaCitanje(put))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = arhiva.Close() }) // samo za čitanje, ništa se ne gubi
	return arhiva
}

// Nalaz pregleda #1117: sat koji arhiva drži u nizu kvarova ne ulazi u
// srednjak dana iz evidencije, ni kad arhiva taj dan nema. Prošli dan treba
// barem SatiProslogDana sati, a današnji dva. Kad se sati kvara ne daju
// pročitati, evidencija ne dopunjuje ništa. Brojevi su izmišljeni.
func TestDnevneIzEvidencijeBezSatiKvaraArhive(t *testing.T) {
	sada := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	dan := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, time.UTC) }
	ocitanja := praznaOcitanjaRacuna(t)
	for h := range 24 {
		cm := 100
		if h == 5 || h == 7 || h == 8 {
			cm = 500 // arhiva ih drži kao kvar
		}
		dodajOcitanje(t, ocitanja, "vodograd", dan(10, h), cm, nil)
	}
	for h := range SatiProslogDana - 1 {
		dodajOcitanje(t, ocitanja, "vodograd", dan(11, h), 100, nil)
	}
	dodajOcitanje(t, ocitanja, "vodograd", dan(19, 1), 120, nil)
	dodajOcitanje(t, ocitanja, "vodograd", dan(19, 3), 120, nil)
	if _, err := ocitanja.Exec(`UPDATE readings SET source = ?`, models.ReadingSourceImport); err != nil {
		t.Fatal(err)
	}
	arhiva := arhivaDnevnihOdDana(t, dan(1, 0), map[string]map[int]float64{"vodograd": {0: 90}})
	for _, q := range []string{
		`INSERT INTO nizovi VALUES (1, 'vodograd', 'hv-uzivo-kvar', 'vodostaj', 'satni'), (2, 'vodograd', 'hv-uzivo', 'vodostaj', 'satni')`,
		fmt.Sprintf(`INSERT INTO ocitanja VALUES (1, %d, 500), (1, %d, 500), (2, %d, 100)`,
			dan(10, 5).Unix(), dan(10, 7).Add(30*time.Minute).Unix(), dan(10, 6).Unix()),
	} {
		if _, err := arhiva.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	o := &Osvjezivac{Ocitanja: ocitanja, Arhiva: arhiva}
	got := o.dnevneVrijednosti(context.Background(), "vodograd", sada)
	if v, ima := got["2026-12-10"]; !ima || v != 100 {
		t.Errorf("dan sa satima kvara iz arhive: %v (ima %v), očekivano 100", v, ima)
	}
	if v, ima := got["2026-12-11"]; ima {
		t.Errorf("prošli dan s premalo sati dobio je srednjak %v", v)
	}
	if v, ima := got["2026-12-19"]; !ima || v != 120 {
		t.Errorf("današnji dan s dva sata: %v (ima %v)", v, ima)
	}
	if v := got["2026-12-01"]; v != 90 {
		t.Errorf("dan iz arhive: %v", v)
	}
	if _, err := arhiva.Exec(`INSERT INTO ocitanja VALUES (1, 'nije broj', 500)`); err != nil {
		t.Fatal(err)
	}
	if got := o.dnevneIzEvidencije(context.Background(), "vodograd", sada); got != nil {
		t.Errorf("uz nečitljivo vrijeme kvara: %v", got)
	}
	if _, err := arhiva.Exec(`DROP TABLE nizovi`); err != nil {
		t.Fatal(err)
	}
	if got := o.dnevneIzEvidencije(context.Background(), "vodograd", sada); got != nil {
		t.Errorf("bez sati kvara iz arhive: %v", got)
	}
}

// U arhivi je izdvojen uređaj u 5 h i ručno očitanje u 8 h. Ručno upisano u
// 5 h ulazi u srednjak dana, a ono u 8 h ne ulazi. Dojava uređaja u 6 h
// ulazi iako je u tom satu izdvojeno ručno. Brojevi su izmišljeni.
func TestDnevneIzEvidencijeRucnoUzKvarUredjaja(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2026, 12, 10, h, 0, 0, 0, time.UTC) }
	ocitanja := praznaOcitanjaRacuna(t)
	for h := range 24 {
		cm := map[int]int{5: 148, 8: 900}[h]
		if cm == 0 {
			cm = 100
		}
		dodajOcitanje(t, ocitanja, "vodograd", sat(h), cm, nil)
	}
	if _, err := ocitanja.Exec(`UPDATE readings SET source = ? WHERE level_cm = 100`, models.ReadingSourceImport); err != nil {
		t.Fatal(err)
	}
	arhiva := arhivaDnevnihOdDana(t, sat(0), nil)
	for _, q := range []string{
		`INSERT INTO nizovi VALUES (1, 'vodograd', 'hv-uzivo-kvar', 'vodostaj', 'satni'), (2, 'vodograd', 'cop-rucno-kvar', 'vodostaj', 'satni')`,
		fmt.Sprintf(`INSERT INTO ocitanja VALUES (1, %d, 500), (2, %d, 900), (2, %d, 900)`, sat(5).Unix(), sat(6).Unix(), sat(8).Unix()),
	} {
		if _, err := arhiva.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	o := &Osvjezivac{Ocitanja: ocitanja, Arhiva: arhiva}
	got := o.dnevneIzEvidencije(context.Background(), "vodograd", sat(0).AddDate(0, 0, 9))
	if v, zelim := got["2026-12-10"], (22*100+148)/23.0; math.Abs(v-zelim) > 1e-9 {
		t.Errorf("srednjak dana %v, želim %v", v, zelim)
	}
}
