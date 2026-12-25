package web

import (
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/posta"
	"gocop/internal/service"
)

// Proslijeđena slika iz teksta i privitak bez imena moraju imati gumb za
// uklanjanje kao privitak s imenom, i u obrascu prosljeđivanja i kad se
// neposlano pismo vrati na obrazac. Ako dijela nema ime, natpis kaže što je.
func TestProslijedjeniPrivitciImajuUklanjanjeINatpis(t *testing.T) {
	osnovno := SanducicData{
		Nacin:       "proslijedi",
		CurrentUser: &models.User{FullName: "Provjera", Email: "provjera@primjer.hr"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
	}
	objavljeno := osnovno
	objavljeno.Izvorno = &posta.Pismo{Privitci: []posta.PrivitakPisma{
		{ID: "priv1", Ime: "obavijest.pdf", Vrsta: "application/pdf", Velicina: 1024},
		{ID: "slika1", Ime: "logo.png", Vrsta: "image/png", Velicina: 512, Ugradjen: true},
		{ID: "bezim1", Ime: "", Vrsta: "application/octet-stream", Velicina: 3},
	}}
	html := iscrtaj(t, "posta_novo.html", objavljeno)
	for _, ht := range []string{
		`<span class="posta-privitak-cip"><input type="hidden" name="proslijedi" value="priv1">obavijest.pdf · 1 kB<input type="hidden" name="proslijedi_ime" value="obavijest.pdf"><button type="button" class="posta-makni" aria-label="Makni privitak obavijest.pdf">`,
		`<span class="posta-privitak-cip"><input type="hidden" name="proslijedi" value="slika1"><input type="hidden" name="proslijedi_ime" value="">slika iz teksta · 512 B<button type="button" class="posta-makni" aria-label="Makni privitak slika iz teksta">`,
		`<span class="posta-privitak-cip"><input type="hidden" name="proslijedi" value="bezim1">privitak bez imena · 3 B<input type="hidden" name="proslijedi_ime" value="privitak bez imena"><button type="button" class="posta-makni" aria-label="Makni privitak privitak bez imena">`,
	} {
		if !strings.Contains(html, ht) {
			t.Errorf("obrazac prosljeđivanja nema čip s uklanjanjem:\n%s", ht)
		}
	}

	vraceno := osnovno
	vraceno.Novo = service.NovoPismo{
		Proslijedi:    []string{"slika1", "bezim1"},
		ProslijediIme: []string{"", "privitak bez imena"},
	}
	html = iscrtaj(t, "posta_novo.html", vraceno)
	for _, ht := range []string{
		`<span class="posta-privitak-cip"><input type="hidden" name="proslijedi" value="slika1"><input type="hidden" name="proslijedi_ime" value="">slika iz teksta<button type="button" class="posta-makni" aria-label="Makni privitak slika iz teksta">`,
		`<span class="posta-privitak-cip"><input type="hidden" name="proslijedi" value="bezim1">privitak bez imena<input type="hidden" name="proslijedi_ime" value="privitak bez imena"><button type="button" class="posta-makni" aria-label="Makni privitak privitak bez imena">`,
	} {
		if !strings.Contains(html, ht) {
			t.Errorf("vraćeni obrazac nema čip s uklanjanjem:\n%s", ht)
		}
	}
}
