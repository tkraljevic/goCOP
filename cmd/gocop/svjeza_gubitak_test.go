package main

import (
	"bytes"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/ulogecvora"
)

// U noćnom ulaganju (svježa arhiva) letva sa starijim lokalnim datotekama od
// primljenog paketa dobije GreskaGubitka u dnevniku programa i njezina arhiva
// ostaje netaknuta, dok se ostale letve te noći i sljedećih noći uredno ulažu
// i grade.
func TestSvjezaArhivaGreskaGubitkaNeZaustavljaOstaleLetve(t *testing.T) {
	baza, _, _ := cvorZaTest(t, "kucni-server")
	for _, l := range []string{"alfa", "beta"} {
		if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
			VALUES (?, ?, ?, datetime('now'), datetime('now'))`, "st-"+l, l, "Letva "+l); err != nil {
			t.Fatal(err)
		}
	}

	// Izdavač slaže paket za alfu s 20 sati od 23. 11.
	dirIzd := t.TempDir()
	korenIzd := filepath.Join(dirIzd, "stablo")
	arhIzd := filepath.Join(dirIzd, "izd.db")
	dan1 := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
	var puni []arhiva.Redak
	for i := range 20 {
		puni = append(puni, arhiva.Redak{Vrijeme: dan1.Add(time.Duration(i) * time.Hour), Vrijednost: float64(150 + i)})
	}
	if _, err := arhiva.Upisi(korenIzd, "dunav", "alfa", "hv-uzivo", "vodostaj", "satni", puni); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Izgradi(korenIzd, arhIzd, "alfa", nil); err != nil {
		t.Fatal(err)
	}
	dbIzd := bazaZaTest(t, arhIzd)
	var buf bytes.Buffer
	if _, err := arhiva.Izvezi(dbIzd, "alfa", 1, "izdavac", &buf); err != nil {
		t.Fatal(err)
	}
	paket, err := arhiva.Procitaj(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	paket.Manifest.Nastalo = paket.Manifest.Nastalo.Add(-time.Minute)

	// Primatelj ima ugrađen paket za alfu, a u lokalnom stablu samo starih 5 sati
	// za alfu te urednu mapu za betu.
	dirPrim := t.TempDir()
	podaci := filepath.Join(dirPrim, "stablo")
	arhPut := filepath.Join(dirPrim, "vodostaji.db")
	paketi := filepath.Join(dirPrim, "paketi")
	dbArh := bazaZaTest(t, arhiva.AdresaZaPisanje(arhPut))
	if err := arhiva.PripremiPraznu(dbArh); err != nil {
		t.Fatal(err)
	}
	if err := arhiva.Ugradi(dbArh, arhPut, paket); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Upisi(podaci, "dunav", "alfa", "hv-uzivo", "vodostaj", "satni", puni[:5]); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Upisi(podaci, "dunav", "beta", "hv-uzivo", "vodostaj", "satni", puni[:5]); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Izgradi(podaci, arhPut, "beta", nil); err != nil {
		t.Fatal(err)
	}

	upisiSat := func(letva string, kad time.Time, cm int) {
		t.Helper()
		if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, origin, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, datetime('now'), datetime('now'))`,
			"r-"+letva+"-"+kad.Format(time.RFC3339), "st-"+letva, kad.UTC(), cm, models.ReadingSourceImport, javnivodostaji.Podrijetlo); err != nil {
			t.Fatal(err)
		}
	}
	// Novi sati za obje letve 24. 11.
	for _, l := range []string{"alfa", "beta"} {
		upisiSat(l, time.Date(2026, 11, 24, 10, 0, 0, 0, models.Zagreb), 210)
		upisiSat(l, time.Date(2026, 11, 24, 11, 0, 0, 0, models.Zagreb), 212)
	}

	dnevnik := zapisDnevnika(t)
	s := novaSvjezaArhiva(baza, nil, podaci,
		func() ulogecvora.Uloge { return ulogecvora.Uloge{Preuzima: true} },
		arhivaIzStabla{podaci: podaci, put: arhPut, paketi: paketi, cvor: "kucni-server"}, nil)

	s.jednomDnevno(time.Date(2026, 11, 25, 0, 45, 0, 0, models.Zagreb))

	brojOcitanja := func(letva string) int {
		t.Helper()
		var n int
		if err := dbArh.QueryRow(`SELECT count(*) FROM ocitanja o JOIN nizovi n ON n.id = o.niz WHERE n.letva = ? AND n.izvor = 'hv-uzivo'`, letva).Scan(&n); err != nil && err != sql.ErrNoRows {
			t.Fatal(err)
		}
		return n
	}
	if n := brojOcitanja("beta"); n != 7 {
		t.Errorf("beta nakon prve noći ima %d očitanja u arhivi, očekivano 7 (5 starih + 2 nova)", n)
	}
	if n := brojOcitanja("alfa"); n != 20 {
		t.Errorf("alfa nakon odbijene gradnje ima %d očitanja u arhivi, očekivano netaknutih 20 iz paketa", n)
	}
	logTekst := dnevnik.String()
	if !strings.Contains(logTekst, "svježa arhiva, gradnja alfa:") || !strings.Contains(logTekst, "primljenog paketa") {
		t.Errorf("dnevnik programa nema grešku gradnje alfe:\n%s", logTekst)
	}

	// Sljedeća noć: beta dobiva nove sate, a alfa i dalje stoji na 20 sati iz
	// paketa jer joj u lokalnom stablu i dalje nedostaje 15 sati.
	for _, l := range []string{"alfa", "beta"} {
		upisiSat(l, time.Date(2026, 11, 25, 10, 0, 0, 0, models.Zagreb), 220)
	}
	s.jednomDnevno(time.Date(2026, 11, 26, 0, 45, 0, 0, models.Zagreb))
	if n := brojOcitanja("beta"); n != 8 {
		t.Errorf("beta nakon druge noći ima %d očitanja u arhivi, očekivano 8", n)
	}
	if n := brojOcitanja("alfa"); n != 20 {
		t.Errorf("alfa nakon druge noći ima %d očitanja u arhivi, očekivano 20", n)
	}
}
