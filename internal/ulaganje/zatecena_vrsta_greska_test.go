package ulaganje

import (
	"bytes"
	"context"
	"database/sql"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Kad se arhiva ne da otvoriti ili pročitati (npr. oštećena datoteka, mapa na
// mjestu datoteke ili nedostaje tablica nizova), Pripremi mora stati s kratkom
// porukom za osobu umjesto da pogađa vrstu niza i otvori drugi niz istog izvora.
// Kad je arhiva čitljiva, postojeća letva zadrži svoju vrstu, a nova letva bez
// niza i dalje pogađa vrstu kao prije.
func TestPripremiStajeKadArhivaNijeCitljiva(t *testing.T) {
	ctx := context.Background()
	baza := operativa(t)
	upisiOcitanja(t, baza, idBatine, probno{id: "o1", sat: 7, cm: cm(140)})
	koren := stablo(t)

	pokvarena := filepath.Join(t.TempDir(), "pokvarena.db")
	if err := os.WriteFile(pokvarena, []byte("nije sqlite baza"), 0o644); err != nil {
		t.Fatal(err)
	}
	bezTablice := filepath.Join(t.TempDir(), "bez-tablice.db")
	dbBez, err := sql.Open("sqlite", bezTablice)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbBez.Exec(`CREATE TABLE prazno (x INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if err := dbBez.Close(); err != nil {
		t.Fatal(err)
	}

	var zapisnik bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapisnik)
	t.Cleanup(func() { log.SetOutput(stari) })

	for ime, put := range map[string]string{
		"pokvarena datoteka": pokvarena,
		"baza bez tablice":   bezTablice,
		"mapa na mjestu":     t.TempDir(),
	} {
		t.Run(ime, func(t *testing.T) {
			p, err := Pripremi(ctx, Zahtjev{
				Baza: baza, Koren: koren, ArhivaPut: put,
				Letva: "batina", Od: pocetak, Do: pocetak.Add(24 * time.Hour),
			})
			if err == nil {
				t.Fatalf("očekivana greška, a dobiven pregled s vrstom %q", p.Vrsta)
			}
			if !strings.Contains(err.Error(), "arhiva se trenutačno ne da pročitati") {
				t.Errorf("neočekivana poruka greške: %v", err)
			}
		})
	}
	if !strings.Contains(zapisnik.String(), "ulaganje: čitanje vrste niza") {
		t.Errorf("tehnička greška nije zapisana u dnevnik programa: %q", zapisnik.String())
	}

	// Za čitljivu arhivu bez te letve i za letvu s postojećim satnim nizom ishod
	// ostaje jednak kao prije.
	arhPrazna := arhivaSNizom(t, "druga", IzvorDojave, "satni", nil, nil)
	pNova, err := Pripremi(ctx, Zahtjev{
		Baza: baza, Koren: koren, ArhivaPut: arhPrazna,
		Letva: "batina", Od: pocetak, Do: pocetak.Add(24 * time.Hour),
	})
	if err != nil || pNova.Vrsta != "jutarnji" {
		t.Errorf("nova letva bez niza u čitljivoj arhivi: p=%+v err=%v", pNova, err)
	}
	arhSatna := arhivaSNizom(t, "batina", IzvorDojave, "satni", nil, nil)
	pPostojeca, err := Pripremi(ctx, Zahtjev{
		Baza: baza, Koren: koren, ArhivaPut: arhSatna,
		Letva: "batina", Od: pocetak, Do: pocetak.Add(24 * time.Hour),
	})
	if err != nil || pPostojeca.Vrsta != "satni" {
		t.Errorf("postojeća letva u čitljivoj arhivi: p=%+v err=%v", pPostojeca, err)
	}
}

// Kad je arhiva nečitljiva pri pospremanju, Zaboravi vraća grešku čitanja
// arhive umjesto da lažno javi kako očitanja nisu u arhivi.
func TestZaboraviStajeKadArhivaNijeCitljiva(t *testing.T) {
	ctx := context.Background()
	baza := operativa(t)
	upisiOcitanja(t, baza, idBatine, probno{id: "o1", sat: 7, cm: cm(140), izdanje: "2025-01"})
	pokvarena := filepath.Join(t.TempDir(), "pokvarena.db")
	if err := os.WriteFile(pokvarena, []byte("nije sqlite"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Zaboravi(ctx, baza, pokvarena, idBatine, nil)
	if err == nil || !strings.Contains(err.Error(), "arhiva se trenutačno ne da pročitati") {
		t.Fatalf("očekivana poruka o nečitljivoj arhivi, dobiveno: %v", err)
	}

	// Greška čitanja očitanja iz operativne baze zaustavlja Pripremi.
	bazaBezOcitanja := operativa(t)
	if _, err := bazaBezOcitanja.Exec(`DROP TABLE readings`); err != nil {
		t.Fatal(err)
	}
	if _, err := Pripremi(ctx, Zahtjev{
		Baza: bazaBezOcitanja, Koren: stablo(t), ArhivaPut: "",
		Letva: "batina", Od: pocetak, Do: pocetak.Add(24 * time.Hour),
	}); err == nil {
		t.Error("Pripremi bez tablice readings mora vratiti grešku")
	}

	// Greška pri brisanju iz operativne baze i nečitljiv redak zaustavljaju Zaboravi.
	bazaLosRed := operativa(t)
	upisiOcitanja(t, bazaLosRed, idBatine, probno{id: "o2", sat: 7, cm: cm(140), izdanje: "2025-01"})
	if _, err := bazaLosRed.Exec(`UPDATE readings SET level_cm = 'nije-broj'`); err != nil {
		t.Fatal(err)
	}
	if _, err := Zaboravi(ctx, bazaLosRed, pokvarena, idBatine, nil); err == nil {
		t.Error("Zaboravi nad nečitljivim retkom mora vratiti grešku")
	}
}
