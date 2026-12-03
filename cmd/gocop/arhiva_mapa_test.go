package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/sadrzaj"
)

// Spremište kakvo program otvori paket arhive sprema točno u
// paketi-arhive/GGGG-MM/<otisak>.cop, kao i prije nego što je spremište
// prestalo samo znati tu vrstu. To mjesto piše i u popisu sadržaja na
// svakom računalu, pa se ne smije promijeniti.
func TestSpremisteProgramaSpremaPaketUMapuArhive(t *testing.T) {
	put := filepath.Join(t.TempDir(), "sadrzaj.db")
	sp, err := otvoriSadrzaj(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sp.Zatvori() }) //nolint:errcheck // proba, zatvaranje nije predmet
	ctx := context.Background()
	mjesec := time.Now().UTC().Format("2006-01")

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
		na := filepath.Join(sadrzaj.MapaUz(put), "paketi-arhive", mjesec, o+".cop")
		if procitano, err := os.ReadFile(na); err != nil || !bytes.Equal(procitano, b) {
			t.Errorf("paket %s nije na %s: %v", o[:8], na, err)
		}
	}
	if _, err := os.Stat(filepath.Join(sadrzaj.MapaUz(put), "ostalo")); !os.IsNotExist(err) {
		t.Errorf("paket je završio i u mapi ostalo: %v", err)
	}
}
