package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/models"
)

// uKatalogu šalje obrazac vrste kako ga šalje stranica Katalog vrsta i vraća
// poruku o grešci, praznu kad je vrsta upisana
func (o *okolinaSredstava) uKatalogu(t *testing.T, vrstaID string, podjela bool) string {
	t.Helper()
	v, err := o.svc.Vrsta(context.Background(), vrstaID)
	if err != nil || v == nil {
		t.Fatalf("vrsta %s: %v", vrstaID, err)
	}
	obrazac := url.Values{"naziv": {v.Naziv}, "grupa": {v.Grupa}, "jedinica": {v.Jedinica}, "aktivna": {"1"}}
	if podjela {
		obrazac.Set("oblici", "vrece")
	}
	_, greska := preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/katalog/"+vrstaID, obrazac), "error")
	return greska
}

// zaliha je stanje vrste u skladištu po oblicima
func (o *okolinaSredstava) zaliha(t *testing.T, vrstaID string) map[string]float64 {
	t.Helper()
	stanje, err := o.svc.StanjeSkladista(context.Background(), o.sk.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, sv := range stanje {
		if sv.Vrsta.ID == vrstaID {
			return sv.PoOblicima
		}
	}
	return nil
}

// Obrazac inventure zna stajati otvoren dok se broji. Ako se u međuvremenu u
// katalogu uključi podjela na prazno i napunjeno, prebrojano se ne gubi i
// roba se ne knjiži još jednom.
func TestInventuraOtvorenaPrijeUkljucivanjaPodjele(t *testing.T) {
	o := novaOkolinaSredstava(t)
	if g := o.uKatalogu(t, "lopata", true); g != "" {
		t.Fatal(g)
	}
	_, greska := preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/popisi", url.Values{
		"skladiste": {o.sk.ID}, "dan": {"2025-12-31"}, "zakljuci": {"1"}, "u:lopata:": {"11"}, "k:lopata:": {"12"},
		"u:vrece-50x80:PRAZNO": {"100"}, "u:vrece-50x80:PUNJENO": {""}}), "error")
	if greska != "" {
		t.Fatal(greska)
	}
	if z := o.zaliha(t, "lopata"); len(z) != 2 || z[models.OblikPrazno] != 11 || z[models.OblikPunjeno] != 0 {
		t.Errorf("lopate poslije inventure: %v, očekivano 11 praznih", z)
	}
	if z := o.zaliha(t, "vrece-50x80"); z[models.OblikPrazno] != 100 {
		t.Errorf("vreće poslije inventure: %v, očekivano 100 praznih", z)
	}
}

// Uprava u katalogu ne može isključiti podjelu dok robe ima, a poruka je na
// stranici kataloga
func TestKatalogNeIskljucujePodjeluDokRobeIma(t *testing.T) {
	o := novaOkolinaSredstava(t)
	if g := o.uKatalogu(t, "vrece-50x80", false); !strings.Contains(g, "prazno u skladištu „Skladište Bilje” 100 ") {
		t.Errorf("poruka: %q", g)
	}
	if v, err := o.svc.Vrsta(context.Background(), "vrece-50x80"); err != nil || !v.ImaOblike() {
		t.Errorf("podjela je ipak isključena: %+v, %v", v, err)
	}
	if g := o.uKatalogu(t, "jumbo-vrece", false); g != "" {
		t.Errorf("vrsta bez robe: %q", g)
	}
}
