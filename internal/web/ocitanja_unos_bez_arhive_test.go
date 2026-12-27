package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// letvaBezArhive je okolina u kojoj starija javna očitanja letve (kolovoz 2026.)
// drži arhiva, a arhiva nije otvorena.
func letvaBezArhive(t *testing.T) *okolinaPrava {
	t.Helper()
	ctx := context.Background()
	o := novaOkolinaPrava(t)
	o.ocitanja.PostaviJavnaIzArhive(func() *repository.ArhivaRepository { return nil }, map[string]string{"hv-javno": "hv-uzivo"})
	t.Cleanup(func() {
		if _, err := o.baza.Exec(`DELETE FROM zaboravljena_javna`); err != nil {
			t.Error(err)
		}
		if err := repository.UcitajZaboravljeno(ctx, o.baza); err != nil {
			t.Error(err)
		}
	})
	if err := o.ocitanja.ZapamtiZaboravljeno(ctx, repository.ZaboravljenoRazdoblje{
		StationID: o.st.ID.String(), Origin: "hv-javno", Od: zagreb(2026, 8, 1, 0).UTC(), Do: zagreb(2026, 8, 31, 0).UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	return o
}

// Skupni unos novijih dana radi i kad arhiva nije otvorena. Za dane koje drži
// arhiva program ne zna što je već upisano, pa to kaže i ne prikazuje pregled.
func TestSkupniUnosUzZatvorenuArhivu(t *testing.T) {
	o := letvaBezArhive(t)
	id := o.st.ID.String()
	pregled := func(tekst string) *httpOdgovor {
		return naLetvi(o.h.HandleZalijepiPregled, obicniObrazac("/readings/station/"+id+"/zalijepi", url.Values{"tekst": {tekst}}.Encode()), id, o.pero, o.peroOvl)
	}
	if odg := pregled(ispisLetve); odg.status != http.StatusOK || !strings.Contains(odg.html, "<strong>3</strong>") {
		t.Errorf("pregled novijih dana: %d %s", odg.status, odg.location)
	}
	if _, p := pregled(strings.ReplaceAll(ispisLetve, "07.09.2026.", "07.08.2026.")).poruka(t, "error"); p != porukaUnosBezArhive {
		t.Errorf("poruka za dane iz arhive = %q", p)
	}
	// samo neispravan redak: nema se što usporediti, pa zatvorena arhiva ne smeta
	odg := pregled("07.08.2026. 03 h    x119\n")
	if odg.status != http.StatusOK || !strings.Contains(odg.html, "<strong>1</strong><span>ne upisuje se</span>") {
		t.Errorf("pregled samo s neispravnim retkom: %d %s", odg.status, odg.location)
	}
}

// Vraćena datoteka s ispravcima i dalje mijenja očitanja iz baze. Za očitanje
// koje baza nema program ne tvrdi da je s druge letve, nego da ga drži arhiva.
func TestIspravciUzZatvorenuArhivu(t *testing.T) {
	o := letvaBezArhive(t)
	id, nepoznato := o.st.ID.String(), uuid.NewString()
	csv := "id;vrijeme;vodostaj_cm\n" +
		o.perino.ID.String() + ";" + o.perino.MeasuredAt.In(models.Zagreb).Format("2006-01-02 15:04") + ";155\n" +
		nepoznato + ";2026-08-05 07:00;150\n"
	odg := naLetvi(o.h.HandleOcitanjaUvoz, viseDijelni(t, "/readings/station/"+id+"/ocitanja/uvoz", nil, datotekaObrasca{"datoteka", "ispravci.csv", csv}), id, o.pero, o.peroOvl)
	if odg.status != http.StatusOK {
		t.Fatalf("pregled ispravaka: %d %s", odg.status, odg.location)
	}
	if !strings.Contains(odg.html, greskaOcitanjaIzArhive) || strings.Contains(odg.html, greskaNepoznatogOcitanja) {
		t.Error("nepoznato očitanje nije objašnjeno zatvorenom arhivom")
	}
	if !strings.Contains(odg.html, "155") {
		t.Error("pregled nema ispravak očitanja iz baze")
	}
	odg = naLetvi(o.h.HandleOcitanjaPotvrda, obicniObrazac("/readings/station/"+id+"/ocitanja/potvrdi", url.Values{"id": {nepoznato}}.Encode()), id, o.pero, o.peroOvl)
	if p, err := url.QueryUnescape(odg.location); err != nil || !strings.Contains(p, "arhiva vodostaja sad nije otvorena") {
		t.Errorf("potvrda za očitanje iz arhive: %d %q %v", odg.status, p, err)
	}
	if porukaNestalog(false) != "očitanje više ne postoji" {
		t.Errorf("uz otvorenu arhivu: %q", porukaNestalog(false))
	}
}
