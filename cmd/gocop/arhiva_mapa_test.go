package main

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/sadrzaj"
)

// paketUMjesecu je put paketa s otiskom o u paketi-arhive/<mjesec>, za
// mjesec prije upisa ili sada, ovisno gdje paket jest: upis koji padne na
// prijelaz mjeseca u UTC-u ide u novi mjesec
func paketUMjesecu(mapaSadrzaja, o string, prije time.Time) string {
	put := filepath.Join(mapaSadrzaja, "paketi-arhive", prije.UTC().Format("2006-01"), o+".cop")
	if _, err := os.Stat(put); err != nil {
		sad := filepath.Join(mapaSadrzaja, "paketi-arhive", time.Now().UTC().Format("2006-01"), o+".cop")
		if _, err := os.Stat(sad); err == nil {
			return sad
		}
	}
	return put
}

// Spremište kakvo program otvori sprema pakete arhive u
// paketi-arhive/GGGG-MM/<otisak>.cop, i one upisane ovdje i one s drugog
// računala. To mjesto piše u popisu sadržaja na svakom računalu, pa se ne
// smije promijeniti.
func TestSpremisteProgramaSpremaPaketUMapuArhive(t *testing.T) {
	put := filepath.Join(t.TempDir(), "sadrzaj.db")
	sp, err := otvoriSadrzaj(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sp.Zatvori() }) //nolint:errcheck // proba, zatvaranje nije predmet
	ctx := context.Background()
	prije := time.Now()

	paket := []byte("izmišljeni paket letve Primjerovo")
	otisak, err := sp.Upisi(ctx, VrstaPaketa, paket, "ovdje")
	if err != nil {
		t.Fatal(err)
	}
	tudji := []byte("izmišljeni paket letve Drugovo, s drugog računala")
	tudjiOtisak := sadrzaj.Otisak(tudji)
	if err := sp.UpisiProvjereno(ctx, tudjiOtisak, VrstaPaketa, tudji, "cvor:drugo"); err != nil {
		t.Fatal(err)
	}
	for o, b := range map[string][]byte{otisak: paket, tudjiOtisak: tudji} {
		na := paketUMjesecu(sadrzaj.MapaUz(put), o, prije)
		if procitano, err := os.ReadFile(na); err != nil || !bytes.Equal(procitano, b) {
			t.Errorf("paket %s nije na %s: %v", o[:8], na, err)
		}
	}
	if _, err := os.Stat(filepath.Join(sadrzaj.MapaUz(put), "ostalo")); !os.IsNotExist(err) {
		t.Errorf("paket je završio i u mapi ostalo: %v", err)
	}

	// kad prijava mape ne uspije, program ne dobije spremište
	if sp, err := otvoriSadrzajSMapomPaketa(filepath.Join(t.TempDir(), "sadrzaj.db"), "Paketi/Arhive", ".cop"); err == nil || sp != nil {
		t.Errorf("spremište s neispravnom mapom paketa: %v, %v", sp, err)
	}
}

// Spremište koje vrati otvaranje baze pri pokretanju sprema nove pakete
// arhive u paketi-arhive/GGGG-MM/<otisak>.cop, a seljenje iz vremena kad su
// bajtovi bili u bazi paket stavlja u mapu arhive za mjesec primitka.
func TestOtvorenaBazaSpremaPaketUMapuArhive(t *testing.T) {
	dnevnikTesta(t)
	dir := t.TempDir()
	ctx := context.Background()

	// stara baza sadržaja s paketom u stupcu podaci
	stari := []byte("izmišljeni paket letve Starovo, iz baze")
	stariOtisak := sadrzaj.Otisak(stari)
	staraBaza, err := sql.Open("sqlite", filepath.Join(dir, "sadrzaj.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE sadrzaj (otisak TEXT PRIMARY KEY, vrsta TEXT NOT NULL, bajtova INTEGER NOT NULL,
			podaci BLOB NOT NULL, primljeno DATETIME NOT NULL, izvor TEXT NOT NULL DEFAULT 'ovdje', kanal TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE sadrzaj_zeljen (otisak TEXT PRIMARY KEY, vrsta TEXT NOT NULL, bajtova INTEGER NOT NULL,
			trazeno DATETIME, razlog TEXT NOT NULL, kanal TEXT NOT NULL DEFAULT '')`,
	} {
		if _, err := staraBaza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := staraBaza.Exec(`INSERT INTO sadrzaj (otisak, vrsta, bajtova, podaci, primljeno) VALUES (?, ?, ?, ?, ?)`,
		stariOtisak, VrstaPaketa, len(stari), stari, time.Date(2026, 5, 14, 9, 30, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if err := staraBaza.Close(); err != nil {
		t.Fatal(err)
	}

	baza, sp, _, err := otvoriBazu(filepath.Join(dir, "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	defer zatvoriSpremiste(t, sp)
	mapa := sadrzaj.MapaUz(sp.Put())

	prije := time.Now()
	paket := []byte("izmišljeni paket letve Primjerovo, nakon pokretanja")
	otisak, err := sp.Upisi(ctx, VrstaPaketa, paket, "ovdje")
	if err != nil {
		t.Fatal(err)
	}
	na := paketUMjesecu(mapa, otisak, prije)
	if b, err := os.ReadFile(na); err != nil || !bytes.Equal(b, paket) {
		t.Errorf("novi paket nije na %s: %v", na, err)
	}

	if _, err := sp.PreseliIzBaze(ctx); err != nil {
		t.Fatal(err)
	}
	na = filepath.Join(mapa, "paketi-arhive", "2026-05", stariOtisak+".cop")
	if b, err := os.ReadFile(na); err != nil || !bytes.Equal(b, stari) {
		t.Errorf("preseljeni paket nije na %s: %v", na, err)
	}
	if _, err := os.Stat(filepath.Join(mapa, "ostalo")); !os.IsNotExist(err) {
		t.Errorf("paket je završio i u mapi ostalo: %v", err)
	}
}
