package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestGasenjePostavomZaustavljaPozadinskePoslove provjerava da gašenje preko
// zatvaranja ulaza (Postava), bez otkazivanja vanjskog konteksta, zaustavlja
// pozadinske poslove pokrenute u run().
func TestGasenjePostavomZaustavljaPozadinskePoslove(t *testing.T) {
	if testing.Short() {
		t.Skip("podiže cijeli čvor")
	}
	dir := t.TempDir()
	adresa := fmt.Sprintf("127.0.0.1:%d", slobodanPort(t))
	ulazR, ulazW := io.Pipe()
	defer ulazW.Close()

	// Kontekst koji se nikad ne otkazuje za vrijeme testa (kao u main kad
	// gašenje dolazi od Postave zatvaranjem ulaza, a ne od SIGINT/SIGTERM).
	ctx, otkazi := context.WithCancel(context.Background())
	t.Cleanup(otkazi)

	args := []string{
		"-upravitelj",
		"-db", filepath.Join(dir, "gocop.db"),
		"-node", "probni-postava",
		"-addr", adresa,
		"-sync-port", "0",
		"-discovery-port", "0",
		"-pair-port", fmt.Sprint(slobodanPort(t)),
		"-auto-sync", "0",
		"-pakete", "",
		"-podaci", "",
	}
	gotovo := make(chan int, 1)
	go func() { gotovo <- run(ctx, args, ulazR) }()

	klijent := &http.Client{Timeout: 5 * time.Second}
	rok := time.Now().Add(20 * time.Second)
	for {
		odg, err := klijent.Get("http://" + adresa + "/zdravlje")
		if err == nil {
			odg.Body.Close()
			if odg.StatusCode == http.StatusOK {
				break
			}
		}
		select {
		case kod := <-gotovo:
			t.Fatalf("čvor je završio prije nego što je proradio (kod %d)", kod)
		default:
		}
		if time.Now().After(rok) {
			t.Fatalf("čvor nije proradio: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Gašenje zatvaranjem ulaza (Postava), bez otkazivanja ctx.
	if err := ulazW.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case kod := <-gotovo:
		if kod != 0 {
			t.Fatalf("gašenje s kodom %d, očekivano 0", kod)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("čvor se nije ugasio nakon zatvaranja ulaza")
	}

	poslovi := []string{
		"cistiSesije",
		"pratiPrivremeneDuznosti",
		"pratiAkteNaSnazi",
		"brisiStareFotografije",
		"javiNeispravneUKnjizi",
	}
	buf := make([]byte, 1<<20)
	n := runtime.Stack(buf, true)
	stog := string(buf[:n])
	for _, ime := range poslovi {
		if strings.Contains(stog, ime) {
			t.Errorf("posao %s je ostao raditi nakon gašenja preko Postave", ime)
		}
	}
}
