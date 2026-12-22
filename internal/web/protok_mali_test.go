package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Mali protok (0,35 i 4,3 m³/s) piše se s decimalama na svakom mjestu gdje
// stoji protok, a ne kao 0 ili 4. Brojevi su izmišljeni.

// krivuljaStalnogProtoka je krivulja koja za svaki vodostaj od -200 do
// 800 cm daje protok q
func krivuljaStalnogProtoka(q float64) []models.HQKrivulja {
	return []models.HQKrivulja{{VrijediOd: "2000-01-01", Odsjecci: []models.HQOdsjecak{
		{OdCm: -200, DoCm: 800, Oblik: models.OblikPolinom, P3: q},
	}}}
}

func TestMaliProtokIzKrivulje(t *testing.T) {
	kad := time.Date(2026, 3, 1, 6, 0, 0, 0, models.Zagreb)
	cm := 200
	for q, zelim := range map[float64]string{0.35: "0,35", 4.3: "4,3"} {
		if dobiveno, _ := protokIzKrivulje(krivuljaStalnogProtoka(q), kad, &cm); dobiveno != zelim {
			t.Errorf("krivulja %g: %q, želim %q", q, dobiveno, zelim)
		}
	}
}

func TestMaliProtokNaPopisuLetviIUzPresjek(t *testing.T) {
	o := novaOkolinaPrava(t)
	ctx := context.Background()
	q := 0.35
	zadnje := &models.Reading{MeasuredAt: time.Now(), LevelCm: cmPtr(120), FlowM3s: &q}
	if p := o.h.protokLetve(ctx, models.GaugeSummary{StationID: o.st.ID.String(), Latest: zadnje}); p != (ProtokLetve{Q: "0,35", Izmjeren: true}) {
		t.Errorf("popis letvi: %+v", p)
	}
	arh := arhivaPrimjerova(t)
	o.h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	var d ReadingHistoryData
	d.Station = o.st
	o.h.koritoUzGraf(ctx, &d, o.st, []models.Reading{*zadnje})
	if d.Korito == nil || d.Korito.ProtokNatpis != "Q 0,35 m³/s izmjereno" {
		t.Errorf("presjek: %+v", d.Korito)
	}
}

func TestMaliProtokUIzvjescu(t *testing.T) {
	iz := probnoIzvjesce(t)
	q := []float64{0.35, 4.3}
	for i := range iz.PragoviKote[:2] {
		iz.PragoviKote[i].Q = &q[i]
	}
	for ime, tekst := range map[string]string{"Word": dokumentXML(t, iz), "Excel": tekstKnjigeLetve(t, iz)} {
		for _, zelim := range []string{"0,35 m³/s", "4,3 m³/s"} {
			if !strings.Contains(tekst, zelim) {
				t.Errorf("%s: pragovi nemaju %q", ime, zelim)
			}
		}
	}
	iz.Dio = izvjesceOcitanja
	iz.Ocitanja = probnaOcitanja(time.Date(2026, 9, 8, 7, 0, 0, 0, models.Zagreb))
	iz.Krivulje = krivuljaStalnogProtoka(0.35)
	if html := dokumentXML(t, iz); !strings.Contains(html, "0,35 m³/s") {
		t.Error("očitanja nemaju protok iz krivulje 0,35 m³/s")
	}
}

func TestMaliProtokNaKarticiLetve(t *testing.T) {
	cm := func(v int) *int { return &v }
	nula := 100.0
	st := models.Station{ID: uuid.New(), Name: "X-letva", Code: "x-letva", ZeroDatum: &nula, ZeroDatumSystem: "HVRS71"}
	st.Prep = models.Threshold{Cm: cm(310)}
	st.Regular = models.Threshold{Cm: cm(520)}
	q := []PragProtok{{Naziv: "Pripremno stanje", Cm: 310, Q: 0.35}, {Naziv: "Redovna obrana", Cm: 520, Q: 4.3}}
	kote := sProtokom(pragoviUKotama(st), q)
	html := iscrtaj(t, "station_detail.html", StationPageData{
		CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Station: st, PragoviKote: kote, PragoviQ: q, ImaProtok: imaProtok(kote),
	})
	for _, zelim := range []string{`<span class="threshold-pill prep protok">0,35 m³/s</span>`, `<span class="threshold-pill regular protok">4,3 m³/s</span>`} {
		if !strings.Contains(html, zelim) {
			t.Errorf("pragovi na kartici nemaju %q", zelim)
		}
	}

	kad := time.Date(2026, 7, 31, 6, 0, 0, 0, time.UTC)
	povijest := iscrtaj(t, "station_history.html", StationPageData{
		CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Station: models.Station{ID: uuid.New(), Name: "Primjer", Code: "primjer"},
		Zadnji:  &models.HidroTocka{Kad: kad, Vrijednost: 300}, ZadnjiProtok: 0.35,
		Sada: &models.SpojenaVrijednost{Kad: kad, Vrijednost: 300, Izvor: "his2000", Vrsta: "srednjak"},
		Spojevi: []models.SpojDoseg{{Letva: "primjer", Velicina: "vodostaj", Korak: "satni",
			Od: "2001-03-09", Do: "2026-07-31", Zapisa: 100}},
	})
	for _, zelim := range []string{`data-protok="0,35"`, "protok <strong>0,35 m³/s</strong>"} {
		if !strings.Contains(povijest, zelim) {
			t.Errorf("kartica stanja nema %q", zelim)
		}
	}
}

func TestMaliProtokUPovijestiOcitanja(t *testing.T) {
	st := &models.Station{ID: uuid.New(), Name: "Letva probna", Code: "letva-probna"}
	vodostaj, q := 123, 0.35
	zadnje := &models.Reading{StationID: st.ID.String(), MeasuredAt: time.Now(), LevelCm: &vodostaj, FlowM3s: &q}
	zaLetvu := iscrtaj(t, "reading_history.html", ReadingHistoryData{
		CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{},
		Station: st, GaugeName: st.Name, Latest: zadnje, Readings: []models.Reading{*zadnje}})
	if !strings.Contains(zaLetvu, " · 0,35 m³/s izmjereno") {
		t.Error("redak povijesti nema 0,35 m³/s")
	}
	bezLetve := iscrtaj(t, "reading_history.html", ReadingHistoryData{
		CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{},
		GaugeName: st.Name, Latest: zadnje})
	if !strings.Contains(bezLetve, "protok <strong>0,35 m³/s</strong>") {
		t.Error("zadnje očitanje bez letve nema 0,35 m³/s")
	}
}
