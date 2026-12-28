package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// kotaVode je očitanje upisano kao kota na letvi bez kote nule
func kotaVode(cm int, prije time.Duration) models.Reading {
	rd := models.Reading{LevelCm: &cm, Jedinica: models.JedinicaM, Source: models.ReadingSourceManual, MeasuredAt: time.Now().Add(-prije).UTC()}
	rd.NaPovrsinu(models.Station{AkumulacijaRetencija: true})
	return rd
}

// Letva bez kote nule na svojoj stranici pokazuje kotu u metrima, na grafu i u
// popisu. Kad se nula upiše, ista očitanja pokazuju se u cm na letvi.
func TestStranicaLetveSKotom(t *testing.T) {
	o := novaOkolinaPrava(t)
	st := letvaJezerce(t, o, 0)
	jutro := time.Now().In(models.Zagreb).Add(-48 * time.Hour)
	for i, m := range []string{"216,38", "216,45"} {
		kad := jutro.AddDate(0, 0, i).Format("2006-01-02T15:04")
		if adresa, q := o.upisiObrascem(t, ocitanjeJezerca(st, kad, m, "m")); q.Get("error") != "" {
			t.Fatal(adresa)
		}
	}
	stranica := func() string {
		r := httptest.NewRequest(http.MethodGet, "/readings/station/"+st.ID.String(), nil)
		r.SetPathValue("id", st.ID.String())
		w := httptest.NewRecorder()
		o.h.ShowHistory(w, zahtjevSKorisnikom(r, o.pero, o.peroOvl))
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	s := stranica()
	for _, treba := range []string{"216,45 m n. J. m.", "216,38 m n. J. m.", "Graf: Kota vode"} {
		if !strings.Contains(s, treba) {
			t.Errorf("stranica nema %q", treba)
		}
	}
	for _, neSmije := range []string{"21645 cm", "21.645", "21638 cm", "216,38 m n. m."} {
		if strings.Contains(s, neSmije) {
			t.Errorf("stranica ima %q", neSmije)
		}
	}

	nula := 210.0
	st.ZeroDatum = &nula
	if err := o.stanice.UpdateStation(t.Context(), st); err != nil {
		t.Fatal(err)
	}
	if s := stranica(); !strings.Contains(s, "645 cm") || !strings.Contains(s, "638 cm") || !strings.Contains(s, "Graf: Vodostaj") || strings.Contains(s, "216,45 m n. J. m.") {
		t.Error("poslije upisa nule očitanja moraju biti u cm na letvi")
	}
}

// Popis očitanja, obilazak, naslovna, karta i izvješće pišu kotu u metrima.
func TestKotaNaPopisima(t *testing.T) {
	const kota = "216,45 m n. J. m."
	sad := time.Now()
	nova, stara := kotaVode(21645, time.Hour), kotaVode(21638, 25*time.Hour)
	g := models.GaugeSummary{Name: "Jezerce", StationID: "x", Latest: &nova, Previous: &stara}
	r := redakOcitanja(g, ProtokLetve{}, ZnakLetve{}, sad)
	if r.Vrijed != kota || r.Trend != "gore" {
		t.Errorf("popis: %q, trend %q", r.Vrijed, r.Trend)
	}
	uCm := 640
	g.Previous = &models.Reading{LevelCm: &uCm}
	if r := redakOcitanja(g, ProtokLetve{}, ZnakLetve{}, sad); r.Trend != "" {
		t.Errorf("kota i cm se ne uspoređuju: trend %q", r.Trend)
	}
	if s := vrijednostDanas(&nova); s != kota {
		t.Errorf("obilazak: %q", s)
	}
	prije := func(cm int) func(models.GaugeSummary) *int { return func(models.GaugeSummary) *int { return &cm } }
	if r := redakLetve(g, prije(21638), sad); r.Vrijednost != kota || !strings.Contains(r.Sporedno, "+7 cm u 24 h") {
		t.Errorf("naslovna: %+v", r)
	}
	if r := redakLetve(g, prije(640), sad); strings.Contains(r.Sporedno, "u 24 h") {
		t.Errorf("naslovna, prije u cm: %+v", r)
	}
	var karta StationMapItem
	(&StationsHandler{}).dodajOcitanjeNaKartu(t.Context(), models.Station{}, nova, &karta)
	if karta.LatestLevel != kota {
		t.Errorf("karta: %q", karta.LatestLevel)
	}

	prag := models.Threshold{Cm: cm(21700)}
	st := models.Station{Name: "Jezerce", Code: "jezerce", AkumulacijaRetencija: true, Prep: prag}
	if s := pragoviPopisa(st); s != "217,00 · — · — · — m n. J. m." {
		t.Errorf("pragovi popisa: %q", s)
	}
	iz := IzvjesceLetve{Station: st, Sastavio: "P", Kad: sad, PragoviKote: pragoviUKotama(st), Ocitanja: []models.Reading{nova}}
	if doc := dokumentXML(t, iz); !strings.Contains(doc, "217,00 m n. J. m.") || strings.Contains(doc, "21.700") {
		t.Error("izvješće kartice mora imati prag u metrima")
	}
	iz.Dio = izvjesceOcitanja
	if doc := dokumentXML(t, iz); !strings.Contains(doc, kota) || strings.Contains(doc, "21.645") {
		t.Error("izvješće o očitanjima mora imati kotu u metrima")
	}
	// u Excelu kota ne smije stajati u stupcu s centimetrima
	if s := tekstKnjigeLetve(t, iz); !strings.Contains(s, "Kota vode") || !strings.Contains(s, "216,450 m") || strings.Contains(s, "21645") {
		t.Errorf("Excel s očitanjima: %s", s)
	}
}

// U jutarnjoj tablici kota ostaje u cm, a ispod piše da je to kota vode.
func TestKotaUJutarnjojTablici(t *testing.T) {
	st := models.Station{Name: "Jezerce", AkumulacijaRetencija: true}
	if out := ocitanjaJutra(st, []models.Reading{kotaVode(21645, time.Hour)}); len(out) != 1 {
		t.Errorf("kota mora ući u tablicu: %+v", out)
	}
	n := napomeneNule([]stupacJutra{{letvaJutra: letvaJutra{Letva: st}}})
	if len(n) != 1 || !strings.HasPrefix(n[0], "Letva nema kotu nule, pa je vodostaj kota vode u cm: ") {
		t.Errorf("napomena %q", n)
	}
}
