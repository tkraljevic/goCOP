package main

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Letve i vrijednosti su izmišljene; pravi popis je izvan repozitorija.

func TestCitajPravilaKvara(t *testing.T) {
	ulaz := "\ufeffletva;od;do;najmanje;najvise;napomena\n" +
		"letva-probna;2026-03-01;2026-03-04;;;šum uređaja\n" +
		"\n" +
		"druga-probna;2026-03-05 15:00;2026-03-05 17:00;60;;kratki skok\n" +
		"treca-probna;2026-03-01;2026-03-20;;30;dno uređaja\n"
	p, err := citajPravilaKvara(strings.NewReader(ulaz))
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 3 {
		t.Fatalf("pravila: %+v", p)
	}
	if !p[0].Od.Equal(time.Date(2026, 3, 1, 0, 0, 0, 0, models.Zagreb)) || !p[0].Do.Equal(time.Date(2026, 3, 4, 23, 59, 59, 0, models.Zagreb)) {
		t.Errorf("do bez sata uključuje cijeli dan: %v – %v", p[0].Od, p[0].Do)
	}
	if p[0].Najmanje != nil || p[0].Najvise != nil || p[0].Napomena != "šum uređaja" {
		t.Errorf("prvo pravilo: %+v", p[0])
	}
	if !p[1].Do.Equal(time.Date(2026, 3, 5, 17, 0, 0, 0, models.Zagreb)) || p[1].Najmanje == nil || *p[1].Najmanje != 60 {
		t.Errorf("drugo pravilo: %+v", p[1])
	}
	if p[2].Najvise == nil || *p[2].Najvise != 30 {
		t.Errorf("treće pravilo: %+v", p[2])
	}
}

func TestCitajPravilaKvaraOdbijaPraznoKaoSve(t *testing.T) {
	glava := "letva;od;do;najmanje;najvise;napomena\n"
	for ime, ulaz := range map[string]string{
		"prazna datoteka": "",
		"bez zaglavlja":   "letva-probna;2026-03-01;2026-03-04;;;\n",
		"bez letve":       glava + ";2026-03-01;2026-03-04;;;\n",
		"bez početka":     glava + "letva-probna;;2026-03-04;;;\n",
		"bez kraja":       glava + "letva-probna;2026-03-01;;;;\n",
		"kriv datum":      glava + "letva-probna;1.3.2026.;2026-03-04;;;\n",
		"kriva granica":   glava + "letva-probna;2026-03-01;2026-03-04;puno;;\n",
	} {
		if p, err := citajPravilaKvara(strings.NewReader(ulaz)); err == nil {
			t.Errorf("%s: prihvaćeno %+v", ime, p)
		}
	}
}

func TestIspisKvarova(t *testing.T) {
	najmanje := 200
	pravilo := repository.PraviloKvara{Letva: "letva-probna", Od: time.Date(2026, 3, 3, 0, 0, 0, 0, models.Zagreb),
		Do: time.Date(2026, 3, 4, 23, 59, 59, 0, models.Zagreb), Najmanje: &najmanje}
	skupine := []repository.SkupinaKvara{
		{Letva: "letva-probna", Broj: 2, Od: time.Date(2026, 3, 2, 10, 0, 0, 0, models.Zagreb), Do: time.Date(2026, 3, 3, 13, 0, 0, 0, models.Zagreb),
			Najmanji: -1200, Najveci: -1102, Tragova: 2, Ispraznjeno: 1},
		{Letva: "letva-probna", Pravilo: &pravilo, Broj: 1, Od: time.Date(2026, 3, 3, 10, 0, 0, 0, models.Zagreb),
			Do: time.Date(2026, 3, 3, 10, 0, 0, 0, models.Zagreb), Najmanji: 250, Najveci: 250, Tragova: 1},
		{Letva: "druga-probna", Pravilo: &pravilo},
	}
	var b bytes.Buffer
	ispisiKvarove(&b, skupine, false)
	for _, want := range []string{
		"izvan općeg raspona", "2 očitanja (obrisano 1, ispražnjen vodostaj 1), 2. 3. 2026. 10:00 – 3. 3. 2026. 13:00, od -1200 do -1102 cm",
		"3. 3. 2026. 00:00 – 4. 3. 2026. 23:59, od 200 cm", "1 očitanje (obrisano 1, ispražnjen vodostaj 0), 3. 3. 2026. 10:00 – 3. 3. 2026. 10:00, od 250 do 250 cm",
		"nijedno očitanje", "Uklonilo bi se 3 očitanja (obrisano 2, ispražnjen vodostaj 1). Ništa nije promijenjeno",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("ispis bez upisa nema %q:\n%s", want, b.String())
		}
	}
	b.Reset()
	ispisiKvarove(&b, skupine, true)
	if !strings.Contains(b.String(), "Uklonjeno je 3 očitanja (obrisano 2, ispražnjen vodostaj 1), upisano 3 traga u odbačena očitanja.") {
		t.Errorf("ispis s upisom:\n%s", b.String())
	}
}

func TestPodrijetlaPreuzetihNemajuRucna(t *testing.T) {
	p := podrijetlaPreuzetih()
	if len(p) == 0 {
		t.Fatal("nema podrijetla")
	}
	for _, x := range p {
		if x == "" {
			t.Error("prazno podrijetlo bi uzelo i ručna očitanja")
		}
	}
}

// Naredba čita datoteku, pita bazu i ispisuje zbroj; nepostojeća datoteka,
// krivo zaglavlje i letva koje nema u registru su greške, a ispis bez
// upisa ništa ne mijenja.
func TestUkloniKvaroveNaredba(t *testing.T) {
	dir := t.TempDir()
	baza, err := db.BazaIzPredloska(filepath.Join(dir, "kvarovi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "cop-proba")
	ctx := context.Background()
	if err := repository.NewStationRepository(baza, rec).CreateStation(ctx, &models.Station{ID: uuid.New(), Code: "letva-probna", Name: "Letva Probna"}); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewReadingRepository(baza, rec)
	sada := time.Date(2026, 12, 5, 12, 0, 0, 0, models.Zagreb)
	datoteka := func(ime, sadrzaj string) string {
		p := filepath.Join(dir, ime)
		if err := os.WriteFile(p, []byte(sadrzaj), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	zaglavlje := "letva;od;do;najmanje;najvise;napomena\n"
	for ime, p := range map[string]string{
		"nema datoteke":   filepath.Join(dir, "nema.csv"),
		"krivo zaglavlje": datoteka("krivo.csv", "letva;od\n"),
		"nepoznata letva": datoteka("nepoznata.csv", zaglavlje+"nepoznata-probna;2026-03-01;2026-03-04;;;\n"),
	} {
		if err := ukloniKvarove(ctx, repo, p, false, &bytes.Buffer{}, sada); err == nil {
			t.Errorf("%s: nema greške", ime)
		}
	}
	var w bytes.Buffer
	if err := ukloniKvarove(ctx, repo, datoteka("dobra.csv", zaglavlje+"letva-probna;2026-03-01;2026-03-04;;;šum\n"), false, &w, sada); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.String(), "letva-probna") || !strings.Contains(w.String(), "nijedno očitanje") ||
		!strings.Contains(w.String(), "Uklonilo bi se 0 očitanja (obrisano 0, ispražnjen vodostaj 0).") {
		t.Errorf("ispis:\n%s", w.String())
	}
}

// Naredba ne radi uz program: port na kojem nešto sluša znači da program
// radi; uz port 80 gleda se i 8080.
func TestProgramRadi(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String()) // adresa je upravo dobivena od slušatelja
	if !programRadi(":"+port, 0) {
		t.Error("program sluša, a naredba to ne vidi")
	}
	_ = l.Close() // port se oslobađa za provjeru da ga nitko ne sluša
	if programRadi(":"+port, 0) {
		t.Error("nitko ne sluša, a naredba misli da program radi")
	}
	razmjena, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer razmjena.Close() //nolint:errcheck // slušatelj služi samo testu
	if !programRadi("bez-porta", razmjena.Addr().(*net.TCPAddr).Port) {
		t.Error("program sluša na portu razmjene, a naredba to ne vidi")
	}
	type slucaj struct {
		addr     string
		razmjena int
	}
	for s, hoce := range map[slucaj][]string{{":80", 0}: {"80", "8080"}, {":1160", 0}: {"1160"}, {"bez-porta", 0}: nil,
		{"host:", 0}: nil, {":80", 4710}: {"4710", "80", "8080"}, {"bez-porta", 4710}: {"4710"}} {
		if p := portoviPrograma(s.addr, s.razmjena); !reflect.DeepEqual(p, hoce) {
			t.Errorf("portovi %q uz razmjenu %d: %v, hoće %v", s.addr, s.razmjena, p, hoce)
		}
	}
}
