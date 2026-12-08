package web

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Izvoz pitanja za učenje skida samo globalni administrator; gumb stoji uz
// izbor Pitanja
func TestIzvozPitanjaKrozRutu(t *testing.T) {
	o := novaOkolinaPrijaveGreske(t)
	ctx := context.Background()
	p := novaZaRutu(o.maraID)
	p.Vrsta, p.Opis, p.Stranica = models.VrstaPrijavePitanje, "Što znači ljubičasta crta?", "/profil?letva=1"
	p.UPomoci, p.PitanjeZaObjavu, p.OdgovorZaObjavu, p.TemaObjave = true, "Što znači ljubičasta crta?", "Vodostaj u 7 sati.", "prognoza"
	if err := o.repo.Save(ctx, p); err != nil {
		t.Fatal(err)
	}

	if w := o.zahtjev(http.MethodGet, putIzvozaPitanja, o.mara, nil, nil); w.Code != http.StatusForbidden {
		t.Errorf("obična osoba: %d", w.Code)
	}
	w := o.zahtjev(http.MethodGet, putIzvozaPitanja, o.ivo, nil, nil)
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Disposition"), `attachment; filename="pitanja-korisnika-`) {
		t.Fatalf("izvoz: %d %q", w.Code, w.Header().Get("Content-Disposition"))
	}
	if tijelo := w.Body.String(); !strings.Contains(tijelo, `"odgovor_covjeka":"Vodostaj u 7 sati."`) || !strings.Contains(tijelo, `"stranica":"/profil"`) ||
		strings.Contains(tijelo, p.Ime) {
		t.Errorf("izvoz:\n%s", tijelo)
	}

	gumb := "Izvezi pitanja za učenje"
	if html := o.zahtjev(http.MethodGet, adresaPrijava("", models.VrstaPrijavePitanje), o.ivo, nil, nil).Body.String(); !strings.Contains(html, gumb) {
		t.Error("uz izbor Pitanja nema gumba izvoza")
	}
	if html := o.zahtjev(http.MethodGet, putPopisaPrijava, o.ivo, nil, nil).Body.String(); strings.Contains(html, gumb) {
		t.Error("gumb izvoza stoji i bez izbora Pitanja")
	}
}

// Kad se pitanja ne daju pročitati, administrator dobije poruku, a ne pola datoteke
func TestIzvozPitanjaKvarBaze(t *testing.T) {
	o := novaOkolinaPrijaveGreske(t)
	if _, err := o.baza.Exec(`DROP TABLE prijave_gresaka`); err != nil {
		t.Fatal(err)
	}
	w := o.zahtjev(http.MethodGet, putIzvozaPitanja, o.ivo, nil, nil)
	if w.Code != http.StatusInternalServerError || w.Header().Get("Content-Disposition") != "" || !strings.Contains(w.Body.String(), "ne mogu izvesti") {
		t.Errorf("kvar baze: %d %q %q", w.Code, w.Header().Get("Content-Disposition"), w.Body.String())
	}
	o.server.SetPrijaveGresaka(nil)
	if w := o.zahtjev(http.MethodGet, putIzvozaPitanja, o.ivo, nil, nil); w.Code != http.StatusNotFound {
		t.Errorf("bez prijava: %d", w.Code)
	}
}
