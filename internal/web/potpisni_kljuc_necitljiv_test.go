package web

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// kljucSeNeCita čini tablicu ključeva nedostupnom; vraćena funkcija je vraća
func kljucSeNeCita(t *testing.T, o *okolinaDnevnika) (vrati func()) {
	t.Helper()
	preimenuj := func(iz, u string) {
		t.Helper()
		if _, err := o.baza.Exec(`ALTER TABLE ` + iz + ` RENAME TO ` + u); err != nil {
			t.Fatal(err)
		}
	}
	preimenuj("potpisni_kljucevi", "potpisni_kljucevi_kvar")
	return func() { preimenuj("potpisni_kljucevi_kvar", "potpisni_kljucevi") }
}

// potpisiOkoline spaja servis potpisa i daje ključ navedenim osobama
func potpisiOkoline(t *testing.T, o *okolinaDnevnika, osobe ...*models.User) *service.PotpisService {
	t.Helper()
	_, kljucCvora, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	potpisi := service.NewPotpisService(repository.NewPotpisRepository(o.baza, o.rec), o.users, "cop-primjer", kljucCvora, nil)
	if err := potpisi.Pokreni(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, u := range osobe {
		if _, err := potpisi.Novi(t.Context(), u, "probnalozinka"); err != nil {
			t.Fatal(err)
		}
	}
	o.vodH.SetPotpis(func() *service.PotpisService { return potpisi })
	ponovnaLozinka = newLoginLimiter()
	t.Cleanup(func() { ponovnaLozinka = newLoginLimiter() })
	return potpisi
}

// Kad se potpisni ključ ne da pročitati, list se ne predaje ni ovjerava bez
// potpisa: predaja vrati upisano, ovjera stane, a čim se ključ pročita oboje
// prođe s potpisom.
func TestListSeNePredajeNiOvjeravaKadSeKljucNeCita(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	o.mux.HandleFunc("POST /vodocuvar/{id}/radnja", o.vodH.HandleRadnja)
	dan := time.Date(2025, 6, 11, 0, 0, 0, 0, models.Zagreb)
	o.vod.SetSat(func() time.Time { return dan.Add(16 * time.Hour) })
	potpisi := potpisiOkoline(t, o, o.vodocuvar, o.rukovodi)
	forma := upisanList(dan, o.zadatakPeri(t, dan))
	forma.Set("radnja", "predaj")
	forma.Set("lozinka", "probnalozinka")

	vrati := kljucSeNeCita(t, o)
	w := o.zovi(t, o.vodocuvar, http.MethodPost, "/vodocuvar/spremi", forma)
	ocekuj(t, "obrazac bez pročitanog ključa", w.Body.String(), []string{`id="lozinka" name="lozinka"`}, nil)
	if d := NewPotpisHandler(func() *service.PotpisService { return potpisi }, o.users, nil).Podaci(t.Context(), o.vodocuvar.ID.String()); !d.Necitljiv || d.Ima {
		t.Errorf("profil bez pročitanog ključa: %+v", d)
	}
	provjeriVraceno(t, w, forma, "List nije spremljen: potpisni ključ nije se dao pročitati. Pokušaj ponovno; ako se ponovi, javi administratoru. Upisano je ostalo na stranici.")
	if l, err := o.repo.ZaDan(t.Context(), o.vodocuvar.ID.String(), dan); err != nil || l != nil {
		t.Fatalf("list je upisan iako se ključ nije pročitao: %+v %v", l, err)
	}
	vrati()
	if s := ishodSpremanja(o.zovi(t, o.vodocuvar, http.MethodPost, "/vodocuvar/spremi", forma)); !strings.Contains(s, "elektronički potpisan tvojim ključem i predan") {
		t.Fatalf("predaja s čitljivim ključem: %s", s)
	}
	l, err := o.repo.ZaDan(t.Context(), o.vodocuvar.ID.String(), dan)
	if err != nil || l == nil {
		t.Fatal(err)
	}

	ovjeri := func() string {
		return ishodSpremanja(o.zovi(t, o.rukovodi, http.MethodPost, "/vodocuvar/"+l.ID+"/radnja", url.Values{"radnja": {"ovjeri"}, "lozinka": {"probnalozinka"}}))
	}
	vrati = kljucSeNeCita(t, o)
	if s := ovjeri(); !strings.Contains(s, "?error=List nije ovjeren: potpisni ključ nije se dao pročitati") {
		t.Errorf("ovjera bez čitljivog ključa: %s", s)
	}
	if l, err = o.repo.Get(t.Context(), l.ID); err != nil || l == nil || l.Potvrden() {
		t.Fatal("list je ovjeren iako se ključ nije pročitao")
	}
	vrati()
	if s := ovjeri(); !strings.Contains(s, "?success=List je ovjeren i elektronički potpisan tvojim ključem.") {
		t.Errorf("ovjera s čitljivim ključem: %s", s)
	}
	iz, err := o.repo.GetIzvornik(t.Context(), l.ID)
	if err != nil || iz == nil || len(potpisi.Provjeri(t.Context(), iz.PDF)) != 2 {
		t.Errorf("izvornik nema oba potpisa: %v", err)
	}
}

// Dnevnik centra i bez čitljivog ključa staje, a poruka ne šalje osobu da
// radi novi ključ
func TestOvjeraDnevnikaCentraKadSeKljucNeCita(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	potpisi := potpisiOkoline(t, o, o.rukovodi)
	h := &JournalsHandler{potpis: func() *service.PotpisService { return potpisi }}
	r := httptest.NewRequest(http.MethodPost, "/dnevnici/x/ovjera", strings.NewReader("lozinka=probnalozinka"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r = r.WithContext(context.WithValue(r.Context(), contextKeyUser, o.rukovodi))
	kljucSeNeCita(t, o)
	if p, err := h.potpisnikCOP(r, o.rukovodi); p != nil || err == nil || !strings.Contains(err.Error(), "nije se dao pročitati") {
		t.Errorf("potpisnik %v, greška %v", p, err)
	}
}
