package razmjenarijecima

import (
	"bytes"
	"errors"
	"log"
	"maps"
	"os"
	"testing"

	"gocop/internal/peers"
)

// Ishod razmjene rečenicom je isti kao prije, kad ga je slagala razmjena
// (syncPeers, SyncAll i SyncDue)
func TestRecenicaIshodaRazmjene(t *testing.T) {
	greska := errors.New("veza odbijena")
	ishodi := map[string]peers.IshodRazmjene{
		"ured-vukovar":   {Primljeno: 3, Poslano: 0, Krugova: 1},
		"laptop-baranja": {Primljeno: 0, Poslano: 5000, Krugova: 2},
		"laptop-ilok":    {Primljeno: 1, Poslano: 2, Krugova: 5},
		"los-kljuc":      {Greska: greska},
		peers.KljucSvih:  {Greska: errors.New("no such table: peers")},
	}
	want := map[string]string{
		"ured-vukovar":   "primljeno 3, poslano 0",
		"laptop-baranja": "primljeno 0, poslano 5000 u 2 razgovora",
		"laptop-ilok":    "primljeno 1, poslano 2 u 5 razgovora",
		"los-kljuc":      "greška: veza odbijena",
		peers.KljucSvih:  "no such table: peers",
	}
	if got := IshodiRazmjene(ishodi); !maps.Equal(got, want) {
		t.Errorf("ishodi:\n%q\nočekivano\n%q", got, want)
	}

	var buf bytes.Buffer
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(os.Stderr); log.SetFlags(log.LstdFlags) })
	ZapisiIshod(peers.PovodKrug, "ured-vukovar", ishodi["ured-vukovar"])
	ZapisiIshod(peers.PovodUparivanje, "los-kljuc", ishodi["los-kljuc"])
	ZapisiIshod(peers.PovodPriprema, "laptop-ilok", ishodi["laptop-ilok"])
	if got := buf.String(); got != "sinkronizacija s ured-vukovar: primljeno 3, poslano 0\n"+
		"sinkronizacija s los-kljuc nakon uparivanja: greška: veza odbijena\n"+
		"sinkronizacija s laptop-ilok: primljeno 1, poslano 2 u 5 razgovora\n" {
		t.Errorf("dnevnik:\n%s", got)
	}
}
