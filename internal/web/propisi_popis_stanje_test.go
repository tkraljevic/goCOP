package web

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
)

// Popis propisa pokazuje isto stanje kao stranica propisa (P2, Odluke
// (4. 12. 2026.)): izvorni tekst dok izmjena čeka potvrdu, pa pročišćeni
// tekst kad su potvrđeni svi članci. Propis koji se ne da pročitati ostaje
// na popisu bez oznake stanja, a greška ide u dnevnik.
func TestPopisPokazujeStanjeKaoStranica(t *testing.T) {
	o := novaOkolinaPropisa(t)
	defer o.zatvori()
	o.napuni()
	ctx := context.Background()
	const zakon = "/propisi/zakon-o-cuvanju-nasipa"

	if r := redakPopisaPropisa(t, o, zakon); !strings.Contains(r, "izvorni tekst · 1 izmjena · učitano") || strings.Contains(r, "pročišćeni") {
		t.Fatalf("prije potvrde: %s", r)
	}
	if w := o.get(zakon, o.vodocuvar); !strings.Contains(w.Body.String(), "· izvorni tekst ·") {
		t.Fatalf("stranica prije potvrde: %d", w.Code)
	}

	sl, err := o.svc.Slaganje(ctx, "zakon-o-cuvanju-nasipa", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range sl.Clanci {
		w := o.posalji(zakon+"/slaganje/"+nnIzmjeneRute.ID()+"/potvrdi", o.admin, url.Values{"clanak": {c.Oznaka},
			"otisak_izmjene": {c.OtisakIzmjene}, "otisak_prije": {c.OtisakPrije}})
		if w.Code != http.StatusSeeOther || strings.Contains(w.Header().Get("Location"), "error=") {
			t.Fatalf("potvrda %s: %d %s", c.Oznaka, w.Code, w.Header().Get("Location"))
		}
	}
	const natpis = "pročišćeni tekst · NN 12/26, 47/26"
	if r := redakPopisaPropisa(t, o, zakon); !strings.Contains(r, natpis+" · 1 izmjena · učitano") || strings.Contains(r, "izvorni tekst") {
		t.Fatalf("nakon potvrde: %s", r)
	}
	if w := o.get(zakon, o.vodocuvar); !strings.Contains(w.Body.String(), natpis) {
		t.Fatalf("stranica nakon potvrde: %d", w.Code)
	}

	// izmjena se više ne da pročitati: popis se ne ruši, redak je bez oznake
	var dnevnik bytes.Buffer
	log.SetOutput(&dnevnik)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	if _, err := o.prijava.baza.Exec(`UPDATE propisi_izmjene SET sadrzaj = '[1]'`); err != nil {
		t.Fatal(err)
	}
	r := redakPopisaPropisa(t, o, zakon)
	if strings.Contains(r, "izvorni tekst") || strings.Contains(r, "pročišćeni") || !strings.Contains(r, "1 izmjena · učitano") {
		t.Errorf("nečitljiv propis: %s", r)
	}
	if !strings.Contains(dnevnik.String(), "stanje propisa zakon-o-cuvanju-nasipa za popis nije pročitano") {
		t.Errorf("greška nije u dnevniku: %q", dnevnik.String())
	}
}

// redakPopisaPropisa je redak propisa s adresom put na popisu propisa
func redakPopisaPropisa(t *testing.T, o *okolinaPropisa, put string) string {
	t.Helper()
	w := o.get("/propisi", o.vodocuvar)
	tijelo := w.Body.String()
	i := strings.Index(tijelo, `href="`+put+`"`)
	if w.Code != http.StatusOK || i < 0 {
		t.Fatalf("popis propisa: %d\n%s", w.Code, tijelo)
	}
	kraj := strings.Index(tijelo[i:], "</li>")
	if kraj < 0 {
		t.Fatalf("redak bez kraja: %s", tijelo[i:])
	}
	return tijelo[i : i+kraj]
}
