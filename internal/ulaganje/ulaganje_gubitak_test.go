package ulaganje

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// Ručno ulaganje letve čija je arhiva stigla paketom, a lokalne datoteke u
// stablu su starije, mora stati na GreskaGubitka: arhiva ostaje netaknuta,
// a očitanja u operativnoj bazi ne dobivaju oznaku izdanja.
func TestUlaganjeStitiPrimljenuLetvuOdStarihDatoteka(t *testing.T) {
	baza := bazaZaIspravak(t, nil, nil)
	// Izdavač slaže paket s 20 satnih očitanja za vodograd.
	dirIzd := t.TempDir()
	korenIzd := filepath.Join(dirIzd, "stablo")
	arhIzd := filepath.Join(dirIzd, "izd.db")
	danPaketa := pocetak.AddDate(0, 0, -5)
	var puni []arhiva.Redak
	for i := range 20 {
		puni = append(puni, arhiva.Redak{Vrijeme: danPaketa.Add(time.Duration(i) * time.Hour), Vrijednost: float64(120 + i)})
	}
	if _, err := arhiva.Upisi(korenIzd, "rijeka", "vodograd", "cop", "vodostaj", "satni", puni); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Izgradi(korenIzd, arhIzd, "vodograd", nil); err != nil {
		t.Fatal(err)
	}
	dbIzd, err := sql.Open("sqlite", arhIzd)
	if err != nil {
		t.Fatal(err)
	}
	defer dbIzd.Close()
	var buf bytes.Buffer
	if _, err := arhiva.Izvezi(dbIzd, "vodograd", 1, "izdavac", &buf); err != nil {
		t.Fatal(err)
	}
	paket, err := arhiva.Procitaj(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	paket.Manifest.Nastalo = paket.Manifest.Nastalo.Add(-time.Minute)

	// Primatelj ugradi paket, a u lokalnom stablu ima stariju datoteku sa samo 5 sati.
	dirPrim := t.TempDir()
	koren := filepath.Join(dirPrim, "stablo")
	arhPut := filepath.Join(dirPrim, "arhiva.db")
	dbPrim, err := sql.Open("sqlite", arhiva.AdresaZaPisanje(arhPut))
	if err != nil {
		t.Fatal(err)
	}
	defer dbPrim.Close()
	if err := arhiva.PripremiPraznu(dbPrim); err != nil {
		t.Fatal(err)
	}
	if err := arhiva.Ugradi(dbPrim, arhPut, paket); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Upisi(koren, "rijeka", "vodograd", "cop", "vodostaj", "satni", puni[:5]); err != nil {
		t.Fatal(err)
	}

	// Operativna baza ima nova očitanja za ulaganje.
	upisiOcitanja(t, baza, idVodograda,
		probno{id: "nov-1", sat: 1, cm: cm(210), izvor: models.ReadingSourceImport},
		probno{id: "nov-2", sat: 2, cm: cm(215), izvor: models.ReadingSourceImport},
	)
	z := Zahtjev{
		Baza: baza, ArhivaPut: arhPut, Koren: koren, Letva: "vodograd",
		Od: pocetak, Do: pocetak.Add(24 * time.Hour),
	}
	p, err := Pripremi(context.Background(), z)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Ulozi(context.Background(), z, &bytes.Buffer{})
	var gg arhiva.GreskaGubitka
	if !errors.As(err, &gg) || gg.Gubitak.Ocitanja != 15 {
		t.Fatalf("očekivana GreskaGubitka za 15 očitanja, dobiveno: %v", err)
	}
	if !strings.Contains(err.Error(), "primljenog paketa") {
		t.Errorf("poruka greške nema objašnjenje paketa: %q", err.Error())
	}
	// Arhiva je ostala netaknuta sa svih 20 primljenih sati.
	if v := vrijednostiIzArhive(t, arhPut, "vodograd", "cop", "vodostaj"); len(v) != 20 {
		t.Errorf("arhiva nakon odbijenog ulaganja ima %d očitanja, očekivano 20", len(v))
	}
	// Operativna očitanja nisu označena kao uložena.
	for _, id := range []string{"nov-1", "nov-2"} {
		if izd := izdanjeOcitanja(t, baza, id); izd != "" {
			t.Errorf("očitanje %s dobilo je oznaku izdanja %q iako gradnja nije prošla", id, izd)
		}
	}
}
