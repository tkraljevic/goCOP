package main

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"path/filepath"
	"slices"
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

	prvi := time.Date(2026, 11, 25, 0, 45, 0, 0, models.Zagreb)
	for h := range 3 {
		s.jednomDnevno(prvi.Add(time.Duration(h) * time.Hour))
	}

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
	if s.ostalo {
		t.Error("alfa s GreskaGubitka ne smije držati dan otvorenim")
	}
	if d := s.pamti.procitaj(context.Background()); d != "2026-11-25" {
		t.Errorf("dan nije zapamćen nakon GreskaGubitka: %q", d)
	}
	logTekst := dnevnik.String()
	if n := strings.Count(logTekst, "primljenog paketa"); n != 1 {
		t.Errorf("dnevnik programa mora javiti GreskaGubitka za alfu točno jednom u danu, dobiveno %d puta:\n%s", n, logTekst)
	}
	if !strings.Contains(logTekst, "alfa čeka dopunu datoteka u stablu") {
		t.Errorf("dnevnik nema poruku o čekanju dopune:\n%s", logTekst)
	}
	stanje := stanjeSvjezeZa(baza, arhPut, podaci, s.uloge, s)
	if got := stanje().CekajuDopunu; !slices.Equal(got, []string{"alfa"}) {
		t.Errorf("stanje nakon prve noći ima CekajuDopunu=%v, očekivano [alfa]", got)
	}

	// Sljedeća noć: beta dobiva nove sate, a alfa se pokuša još jednom i
	// opet stane bez držanja dana otvorenim.
	for _, l := range []string{"alfa", "beta"} {
		upisiSat(l, time.Date(2026, 11, 25, 10, 0, 0, 0, models.Zagreb), 220)
	}
	drugi := prvi.Add(24 * time.Hour)
	s.jednomDnevno(drugi)
	s.jednomDnevno(drugi.Add(time.Hour))
	if n := brojOcitanja("beta"); n != 8 {
		t.Errorf("beta nakon druge noći ima %d očitanja u arhivi, očekivano 8", n)
	}
	if n := brojOcitanja("alfa"); n != 20 {
		t.Errorf("alfa nakon druge noći ima %d očitanja u arhivi, očekivano 20", n)
	}
	if s.ostalo {
		t.Error("drugi dan ne smije ostati otvoren zbog alfe")
	}
	if n := strings.Count(dnevnik.String(), "primljenog paketa"); n != 2 {
		t.Errorf("nakon druge noći greška alfe mora biti u dnevniku točno 2 puta, dobiveno %d:\n%s", n, dnevnik.String())
	}
	if got := stanje().CekajuDopunu; !slices.Equal(got, []string{"alfa"}) {
		t.Errorf("stanje nakon druge noći ima CekajuDopunu=%v, očekivano [alfa]", got)
	}

	// Treća noć: datoteka alfe u stablu je dopunjena satima iz paketa; bez
	// novih očitanja na alfi noćni posao je opet pokuša, izgradi i makne s
	// popisa letvi koje čekaju dopunu.
	if _, err := arhiva.Dopuni(podaci, "dunav", "alfa", "hv-uzivo", "vodostaj", "satni", puni); err != nil {
		t.Fatal(err)
	}
	treci := drugi.Add(24 * time.Hour)
	s.jednomDnevno(treci)
	if n := brojOcitanja("alfa"); n != 23 {
		t.Errorf("alfa nakon dopune i treće noći ima %d očitanja u arhivi, očekivano 23 (20 + 2 + 1)", n)
	}
	if got := stanje().CekajuDopunu; len(got) != 0 {
		t.Errorf("nakon uspješne gradnje alfa ne smije ostati u CekajuDopunu: %v", got)
	}
	if s.ostalo {
		t.Error("treći dan ne smije ostati otvoren")
	}
}

// gubitakArhiva u prvom pozivu javlja zauzeće, a zatim GreskaGubitka za zadanu
// letvu, da se provjeri put kroz izgradjenaZaPaket te čišćenje popisa kad čvor
// prestane ulagati.
type gubitakArhiva struct {
	zauzetoPuta int
	gubitakZa   string
	pokusane    []string
}

func (g *gubitakArhiva) IzgradiLetvu(letva string, _ io.Writer) (arhiva.Izvjestaj, error) {
	if g.zauzetoPuta > 0 {
		g.zauzetoPuta--
		return arhiva.Izvjestaj{}, &arhiva.Zauzeto{Sto: "drugi posao"}
	}
	g.pokusane = append(g.pokusane, letva)
	if letva == g.gubitakZa {
		return arhiva.Izvjestaj{}, arhiva.GreskaGubitka{Poruka: "letva " + letva + " čeka dopunu datoteka"}
	}
	return arhiva.Izvjestaj{}, nil
}

func (g *gubitakArhiva) IzdajArhivu(string, bool, io.Writer) (arhiva.IzvjestajIzdanja, error) {
	return arhiva.IzvjestajIzdanja{Promijenjenih: 1}, nil
}

// Kad je arhiva zauzeta pri gradnji pa GreskaGubitka stigne tek u
// izgradjenaZaPaket, letva svejedno izlazi iz današnjeg kruga, ulazi na popis
// čekanja dopune, a gubitkom uloge ulaganja popis se čisti.
func TestSvjezaArhivaGreskaGubitkaNakonZauzecaIGubitkaUloge(t *testing.T) {
	if got := (*svjezaArhiva)(nil).cekajuDopunuPopis(); len(got) != 0 {
		t.Fatalf("nil svjezaArhiva ima popis %v", got)
	}
	baza, _, _ := cvorZaTest(t, "kucni-server")
	upisiLetvuIOcitanja(t, baza)
	podaci := upisiDruguLetvu(t, baza)
	dnevnik := zapisDnevnika(t)
	ulaze := true
	ga := &gubitakArhiva{zauzetoPuta: 1, gubitakZa: "proba"}
	s := novaSvjezaArhiva(baza, nil, podaci,
		func() ulogecvora.Uloge { return ulogecvora.Uloge{Preuzima: ulaze} }, ga, nil)

	prvi := time.Date(2026, 11, 25, 0, 45, 0, 0, models.Zagreb)
	for h := range 3 {
		s.jednomDnevno(prvi.Add(time.Duration(h) * time.Hour))
	}
	pokusaja := 0
	for _, l := range ga.pokusane {
		if l == "proba" {
			pokusaja++
		}
	}
	if pokusaja != 1 || s.ostalo || strings.Count(dnevnik.String(), "proba čeka dopunu datoteka u stablu") != 1 {
		t.Fatalf("pokušaja %d, ostalo %v, dnevnik:\n%s", pokusaja, s.ostalo, dnevnik.String())
	}
	if got := s.cekajuDopunuPopis(); !slices.Equal(got, []string{"proba"}) {
		t.Errorf("CekajuDopunu=%v, očekivano [proba]", got)
	}

	// Čvor prestane ulagati: idući dan popis u memoriji se čisti.
	ulaze = false
	s.jednomDnevno(prvi.Add(24 * time.Hour))
	if got := s.cekajuDopunuPopis(); len(got) != 0 {
		t.Errorf("nakon prestanka ulaganja CekajuDopunu=%v, očekivano prazno", got)
	}
}
