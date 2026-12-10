package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/javnivodostaji"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Letva i protoci su izmišljeni; pravi popis i datoteke DanubeHIS-a su izvan
// repozitorija.

// Naredba zamjenjuje krivi protok protokom s DanubeHIS-a za isti sat, briše
// ga kad sata nema, a sat u kojem DanubeHIS kaže manje od 1.000 m³/s ne dira.
// Bez -upisi ispisuje samo broj sati.
func TestIspraviProtokeNaredba(t *testing.T) {
	dir := t.TempDir()
	baza, err := db.BazaIzPredloska(filepath.Join(dir, "protoci.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "cop-proba")
	ctx := context.Background()
	st := &models.Station{ID: uuid.New(), Code: "letva-probna", Name: "Letva Probna"}
	if err := repository.NewStationRepository(baza, rec).CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewReadingRepository(baza, rec)
	sat := func(h int) time.Time { return time.Date(2026, 10, 1, h, 0, 0, 0, time.UTC) }
	ocitanje := func(h int, q float64) uuid.UUID {
		v := 150
		rd := models.Reading{StationID: st.ID.String(), MeasuredAt: sat(h), LevelCm: &v, FlowM3s: &q,
			FlowMethod: models.FlowMethodKrivulja, Source: models.ReadingSourceImport, Origin: javnivodostaji.PodrijetloVizugy}
		if err := repo.Create(ctx, &rd); err != nil {
			t.Fatal(err)
		}
		return rd.ID
	}
	procitaj := func(id uuid.UUID) *models.Reading {
		t.Helper()
		rd, err := repo.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return rd
	}
	zamjena, brisanje, ostaje, pravi := ocitanje(6, 1), ocitanje(7, 2), ocitanje(8, 3), ocitanje(9, 777.7)
	datoteka := func(ime, sadrzaj string) string {
		p := filepath.Join(dir, ime)
		if err := os.WriteFile(p, []byte(sadrzaj), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	datoteka("Results.csv", "\"Station code\",\"Time (UTC)\",Q\n"+
		"HU000000_HYDRO,\"2026-10-01 06:00\",1234.5\n"+
		"HU000000_HYDRO,\"2026-10-01 08:00\",987.6\n"+
		"HU000000_HYDRO,\"2026-10-01 09:00\",\n")
	zaglavlje := "letva;od;do;danubehis\n"
	popis := datoteka("popis.csv", zaglavlje+"letva-probna;2026-09-28;2026-10-02;Results.csv\n")
	sada := time.Date(2026, 12, 10, 12, 0, 0, 0, models.Zagreb)

	for ime, p := range map[string]string{
		"nema datoteke":         filepath.Join(dir, "nema.csv"),
		"krivo zaglavlje":       datoteka("krivo.csv", "letva;od;do\n"),
		"prazan popis":          datoteka("prazan.csv", zaglavlje),
		"nepoznata letva":       datoteka("nepoznata.csv", zaglavlje+"nepoznata-probna;2026-09-28;2026-10-02;\n"),
		"razdoblje u budućem":   datoteka("buduce.csv", zaglavlje+"letva-probna;2026-09-28;2026-12-31;\n"),
		"obrnuto razdoblje":     datoteka("obrnuto.csv", zaglavlje+"letva-probna;2026-10-02;2026-09-28;\n"),
		"krivi DanubeHIS":       datoteka("krivi-dhis.csv", zaglavlje+"letva-probna;2026-09-28;2026-10-02;nema.csv\n"),
		"DanubeHIS bez Q":       datoteka("bez-q.csv", zaglavlje+"letva-probna;2026-09-28;2026-10-02;"+datoteka("H.csv", "\"Station code\",\"Time (UTC)\",H\n")+"\n"),
		"bez šifre letve":       datoteka("bez-sifre.csv", zaglavlje+";;;\n;2026-09-28;2026-10-02;\n"),
		"krivi od":              datoteka("krivi-od.csv", zaglavlje+"letva-probna;28. 9.;2026-10-02;\n"),
		"krivi do":              datoteka("krivi-do.csv", zaglavlje+"letva-probna;2026-09-28\n"),
		"nečitljiv popis":       datoteka("navodnik.csv", zaglavlje+"letva-probna;\"2026-09-28;2026-10-02;\n"),
		"nečitljiv DanubeHIS":   datoteka("dhis-navodnik.csv", zaglavlje+"letva-probna;2026-09-28;2026-10-02;"+datoteka("N.csv", "\"Station code\",\"Time (UTC)\",Q\nHU0,\"2026-10-01 06:00\n")+"\n"),
		"krivi redak DanubeHIS": datoteka("dhis-redak.csv", zaglavlje+"letva-probna;2026-09-28;2026-10-02;"+datoteka("R.csv", "\"Station code\",\"Time (UTC)\",Q\nHU0,1. 10. 2026.,1234\n")+"\n"),
	} {
		if err := ispraviProtoke(ctx, repo, p, false, &bytes.Buffer{}, sada); err == nil {
			t.Errorf("%s: nema greške", ime)
		}
	}

	var w bytes.Buffer
	if err := ispraviProtoke(ctx, repo, popis, false, &w, sada); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.String(), "letva-probna") ||
		!strings.Contains(w.String(), "Ispravilo bi se 2 sata (zamjena 1, brisanje 1, ne dira se 1 (DanubeHIS ispod 1.000 m³/s)). Ništa nije promijenjeno") {
		t.Errorf("ispis:\n%s", w.String())
	}
	if rd := procitaj(zamjena); rd == nil || rd.FlowM3s == nil || *rd.FlowM3s != 1 {
		t.Fatalf("ispis bez upisa promijenio je protok: %+v", rd)
	}

	w.Reset()
	if err := ispraviProtoke(ctx, repo, popis, true, &w, sada); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.String(), "Ispravljeno je 2 sata") {
		t.Errorf("ispis:\n%s", w.String())
	}
	if rd := procitaj(zamjena); rd == nil || rd.FlowM3s == nil || *rd.FlowM3s != 1234.5 || !strings.Contains(rd.FlowNote, "danubehis.org") {
		t.Errorf("zamjena: %+v", rd)
	}
	if rd := procitaj(brisanje); rd == nil || rd.FlowM3s != nil || rd.LevelCm == nil {
		t.Errorf("brisanje: %+v", rd)
	}
	for id, q := range map[uuid.UUID]float64{ostaje: 3, pravi: 777.7} {
		if rd := procitaj(id); rd == nil || rd.FlowM3s == nil || *rd.FlowM3s != q {
			t.Errorf("protok %v ne smije se mijenjati: %+v", q, rd)
		}
	}
}

// Jednokratni ispravci dijele provjeru da program ne radi; zastavica bira koji.
func TestIspravakOcitanja(t *testing.T) {
	for _, s := range []struct {
		z     zastavice
		naziv string
	}{
		{zastavice{ispraviProtoke: "p.csv"}, "Ispravak protoka"},
		{zastavice{ukloniKvarove: "k.csv"}, "Uklanjanje kvarova"},
		{zastavice{}, ""},
	} {
		naziv, datoteka, ispravak := ispravakOcitanja(s.z)
		if naziv != s.naziv || (ispravak == nil) != (s.naziv == "") || datoteka != s.z.ispraviProtoke+s.z.ukloniKvarove {
			t.Errorf("%+v: %q %q", s.z, naziv, datoteka)
		}
	}
}
