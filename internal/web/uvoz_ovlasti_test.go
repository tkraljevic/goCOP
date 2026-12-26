package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Uvoz u arhivu je pravo nad letvom, ne nad programom: administrator svog
// područja uvozi svoje, a tuđe ne dira. Arhiva se sinkronizira na sve čvorove,
// pa bi uvoz tuđe letve bio tuđi podatak prepisan tuđom rukom.
func TestUvozTraziPravoNaTuLetvu(t *testing.T) {
	h := &UvozHandler{}
	h.SetOvlastiLetve(func(p *models.UserPermissions, letva string) (bool, error) {
		return p != nil && p.AllowedSections["bp16-baranja"] && letva == "batina", nil
	})

	globalni := &models.UserPermissions{IsGlobalAdmin: true}
	podrucje := &models.UserPermissions{AllowedSections: map[string]bool{"bp16-baranja": true}}
	nitko := &models.UserPermissions{AllowedSections: map[string]bool{}}

	for _, p := range []struct {
		opis   string
		perms  *models.UserPermissions
		letva  string
		ocekuj bool
	}{
		{"globalni administrator smije svaku letvu", globalni, "botovo", true},
		{"administrator područja smije svoju", podrucje, "batina", true},
		{"administrator područja ne smije tuđu", podrucje, "botovo", false},
		{"bez ijedne dionice ne smije ništa", nitko, "batina", false},
		{"neprijavljen ne smije ništa", nil, "batina", false},
		{"prazna letva nije nečija, pa je ne smije ni onaj s dionicom", podrucje, "", false},
	} {
		if got, err := h.smijeZa(p.perms, p.letva); err != nil || got != p.ocekuj {
			t.Errorf("%s: dobiveno (%v, %v), očekivano (%v, nil)", p.opis, got, err, p.ocekuj)
		}
	}
}

// Čvor koji provjeru prava nije predao ne otvara ništa nenamjerno: bez nje
// vrijedi staro pravilo, samo globalni administrator.
func TestBezPredaneProvjereUvoziSamoGlobalniAdministrator(t *testing.T) {
	h := &UvozHandler{}
	podrucje := &models.UserPermissions{AllowedSections: map[string]bool{"bp16-baranja": true}}
	if got, err := h.smijeZa(podrucje, "batina"); err != nil || got {
		t.Error("bez predane provjere administrator područja ne smije uvoziti")
	}
	if got, err := h.smijeZa(&models.UserPermissions{IsGlobalAdmin: true}, "batina"); err != nil || !got {
		t.Error("globalni administrator smije i bez predane provjere")
	}
}

// Stranicu uvoza otvara i onaj tko nije globalni administrator, ali samo ako
// mu je barem jedna letva dostupna — inače nema što ondje raditi.
func TestStranicuUvozaOtvaraOnajTkoImaBaremJednuLetvu(t *testing.T) {
	h := &UvozHandler{}
	if h.smije(UvozPageData{Permissions: &models.UserPermissions{}, Letve: nil}) {
		t.Error("bez ijedne dostupne letve stranica se ne otvara")
	}
	if !h.smije(UvozPageData{Permissions: &models.UserPermissions{}, Letve: []string{"batina"}}) {
		t.Error("s dostupnom letvom stranica se otvara")
	}
	if !h.smije(UvozPageData{Permissions: &models.UserPermissions{IsGlobalAdmin: true}}) {
		t.Error("globalni administrator otvara stranicu i kad je stablo prazno")
	}
	if h.smije(UvozPageData{}) {
		t.Error("bez prijave se ne otvara ništa")
	}
}

// Zahvati nad cijelom arhivom ostaju globalnom administratoru: izdavanje
// paketa i ulaganje očitanja nisu vezani uz jednu letvu, pa ih doseg po
// dionici ne može ograničiti.
func TestZahvatiNadCijelomArhivomOstajuGlobalnom(t *testing.T) {
	h := &UvozHandler{}
	if h.samoGlobalni(UvozPageData{Permissions: &models.UserPermissions{}, Letve: []string{"batina"}}) {
		t.Error("administrator područja ne izdaje arhivu")
	}
	if !h.samoGlobalni(UvozPageData{Permissions: &models.UserPermissions{IsGlobalAdmin: true}}) {
		t.Error("globalni administrator izdaje arhivu")
	}
}

// Kad čitanje prava letve padne, uvoz ne smije tvrditi da osoba nema pravo:
// stranica javlja 500 ili kratku poruku bez teksta greške baze.
func TestUvozGreskaCitanjaLetveNijeZabranaPrava(t *testing.T) {
	h := &UvozHandler{}
	kvar := errors.New("sql: tablica section_stations ne postoji")
	h.SetOvlastiLetve(func(_ *models.UserPermissions, letva string) (bool, error) {
		if letva == "primjerovo" {
			return true, nil
		}
		return false, kvar
	})
	podrucje := &models.UserPermissions{AllowedSections: map[string]bool{"P.1.1": true}}

	// Sve letve pale -> dopustenPristup javlja 500, ne 403
	d := UvozPageData{Permissions: podrucje}
	h.popuniLetve(&d, map[string]string{"krivaja": "primjerica"})
	if d.greskaPrava == nil || len(d.Letve) != 0 {
		t.Fatalf("očekivana greskaPrava bez letava, dobiveno %+v", d)
	}
	w := httptest.NewRecorder()
	if h.dopustenPristup(w, d, "Podatke u arhivu unosi administrator") {
		t.Fatal("ne smije dopustiti pristup kad se nijedna letva ne da pročitati")
	}
	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, očekivano 500", w.Code)
	}
	if strings.Contains(w.Body.String(), "administrator") || strings.Contains(w.Body.String(), "sql:") {
		t.Errorf("kriva poruka: %q", w.Body.String())
	}

	// Dio letava prošao, dio pao -> stranica se otvara uz poruku
	d2 := UvozPageData{Permissions: podrucje}
	h.popuniLetve(&d2, map[string]string{"primjerovo": "primjerica", "krivaja": "primjerica"})
	if len(d2.Letve) != 1 || d2.Letve[0] != "primjerovo" || d2.ErrorMessage == "" {
		t.Errorf("djelomično čitanje: Letve=%v ErrorMessage=%q", d2.Letve, d2.ErrorMessage)
	}
	w2 := httptest.NewRecorder()
	if !h.dopustenPristup(w2, d2, "zabrana") {
		t.Error("djelomično čitanje treba dopustiti pristup")
	}

	// Bez greške i bez letava -> 403
	w3 := httptest.NewRecorder()
	if h.dopustenPristup(w3, UvozPageData{Permissions: podrucje}, "zabrana") || w3.Code != http.StatusForbidden {
		t.Errorf("stvarna zabrana: status=%d", w3.Code)
	}

	// provjeriPravoLetve: greška čitanja, zabrana, dopušteno
	if err := h.provjeriPravoLetve(podrucje, "krivaja", "nemaš pravo"); err == nil || strings.Contains(err.Error(), "nemaš pravo") || strings.Contains(err.Error(), "sql:") {
		t.Errorf("provjeriPravoLetve na kvar: %v", err)
	}
	if err := h.provjeriPravoLetve(podrucje, "primjerovo", "nemaš pravo"); err != nil {
		t.Errorf("provjeriPravoLetve za dopuštenu letvu: %v", err)
	}
	h.SetOvlastiLetve(func(_ *models.UserPermissions, _ string) (bool, error) { return false, nil })
	if err := h.provjeriPravoLetve(podrucje, "krivaja", "nemaš pravo"); err == nil || err.Error() != "nemaš pravo" {
		t.Errorf("provjeriPravoLetve za zabranu: %v", err)
	}

	// koteZaLetvu: bez callbacka, s greškom, uspješno
	if _, _, err := h.koteZaLetvu("primjerovo"); err != nil {
		t.Errorf("koteZaLetvu bez callbacka: %v", err)
	}
	h.SetKoteLetve(func(string) (float64, float64, bool, error) { return 0, 0, false, kvar })
	if _, _, err := h.koteZaLetvu("primjerovo"); err == nil || strings.Contains(err.Error(), "sql:") {
		t.Errorf("koteZaLetvu na kvar: %v", err)
	}
	h.SetKoteLetve(func(string) (float64, float64, bool, error) { return 100.5, 100.2, true, nil })
	if s, n, err := h.koteZaLetvu("primjerovo"); err != nil || s != 100.5 || n != 100.2 {
		t.Errorf("koteZaLetvu ok: %v %v %v", s, n, err)
	}
}
