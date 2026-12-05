package pomocnik

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	webassets "gocop/web"
)

// Provjera prvog pogotka (plan „Kraći rezultati alata”, odluka 1, 3. 12.
// 2026.): search_knowledge daje cijeli samo prvi pogodak, pa krivi prvi
// pogodak vodi mali model na krivi odgovor. Pitanja su upiti iz ocijenjenih
// razgovora za učenje Letvice, a očekivano sidro je odlomak Pomoći na koji
// se oslanja dobar odgovor. Pitanja su izvedena iz razgovora za učenje, pa
// nisu u ovom repozitoriju: datoteku (JSONL, redak {poglavlje, upit,
// sidro}) zadaje varijabla okoline, a bez nje se provjera preskače.
// Pokreće se uz svaku izmjenu teksta Pomoći i prije ponovnog postavljanja
// pitanja za učenje:
//
//	GOCOP_PRVI_POGODAK=…/provjera-prvog-pogotka.jsonl go test ./internal/pomocnik -run TestPrviPogodak -v

// pitanjePrvogPogotka je jedan redak datoteke pitanja
type pitanjePrvogPogotka struct {
	Poglavlje string `json:"poglavlje"`
	Upit      string `json:"upit"`
	Sidro     string `json:"sidro"`
}

// pitanjaPrvogPogotka čita pitanja provjere iz datoteke put
func pitanjaPrvogPogotka(t *testing.T, put string) []pitanjePrvogPogotka {
	t.Helper()
	f, err := os.Open(put)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = f.Close() // datoteka je otvorena samo za čitanje
	}()
	var out []pitanjePrvogPogotka
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		var p pitanjePrvogPogotka
		if err := json.Unmarshal(sc.Bytes(), &p); err != nil {
			t.Fatalf("redak %q: %v", sc.Text(), err)
		}
		out = append(out, p)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// prviPogodakJePravi: prvi pogodak je očekivani odlomak ili dio njega.
// Dobar odgovor ponekad navodi poglavlje ili podnaslov h3, a pretraga
// vrati njegov h4 (h3 se uz svoj h4 ne ponavlja).
func prviPogodakJePravi(p Pogodak, sidro string) bool {
	return p.Poveznica == "/pomoc#"+sidro || (!p.Uputa() && (p.podnaslov == sidro || p.poglavlje == sidro))
}

// Za svako pitanje prvi pogodak pretrage na Pomoći i uputama iz programa
// mora biti očekivani podnaslov Pomoći.
func TestPrviPogodak(t *testing.T) {
	put := os.Getenv("GOCOP_PRVI_POGODAK")
	if put == "" {
		t.Skip("GOCOP_PRVI_POGODAK nije zadan: pitanja provjere nisu u repozitoriju")
	}
	pitanja := pitanjaPrvogPogotka(t, put)
	b, err := webassets.Files.ReadFile("templates/pomoc.html")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	z, err := PripremiZnanje(ctx, filepath.Join(t.TempDir(), "sjemenke.db"), string(b), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer z.Zatvori() //nolint:errcheck // zatvaranje probne baze na kraju testa
	sidra := map[string]bool{}
	for _, o := range OdlomciPomoci(string(b)) {
		sidra[o.Sidro] = true
	}
	poPoglavlju := map[string][2]int{}
	for _, q := range pitanja {
		if !sidra[q.Sidro] {
			t.Errorf("%s: u Pomoći nema sidra %s (upit %q)", q.Poglavlje, q.Sidro, q.Upit)
			continue
		}
		p, err := z.Trazi(ctx, q.Upit, zadanoPogodaka)
		if err != nil {
			t.Fatal(err)
		}
		s := poPoglavlju[q.Poglavlje]
		s[1]++
		if len(p) > 0 && prviPogodakJePravi(p[0], q.Sidro) {
			s[0]++
		} else {
			prvi := "ništa"
			if len(p) > 0 {
				prvi = p[0].Poveznica
			}
			t.Errorf("%s: upit %q, prvi pogodak %s, želim /pomoc#%s", q.Poglavlje, q.Upit, prvi, q.Sidro)
		}
		poPoglavlju[q.Poglavlje] = s
	}
	var poglavlja []string
	for k := range poPoglavlju {
		poglavlja = append(poglavlja, k)
	}
	sort.Strings(poglavlja)
	for _, k := range poglavlja {
		t.Logf("%-12s %d/%d", k, poPoglavlju[k][0], poPoglavlju[k][1])
	}
}
