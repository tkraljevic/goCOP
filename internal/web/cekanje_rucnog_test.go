package web

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// Brojevi u ovim provjerama su izmišljeni.

// Sati koji čekaju ručno očitanje dobiju u natpisu razlog po stanju čekanja;
// ostali retci popisa nisu razlog čekanja. Kad letva više ne čeka, ručno je
// stiglo i sati se iduće noći vraćaju u arhivu, pa ih natpis preskače.
func TestRazloziCekanjaUNatpisu(t *testing.T) {
	sat := func(h int) time.Time { return time.Date(2026, 12, 15, h, 0, 0, 0, time.UTC) }
	popis := []arhiva.KvarPrograma{
		{Letva: "jezero", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(14), Razlog: string(models.CekaNakonIspada)},
		{Letva: "jezero", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: sat(2), Razlog: arhiva.RazlogOznaka},
	}
	ceka := models.CekanjeRucnog{Od: sat(14), Stanje: models.CekaNakonIspada}
	razlozi, vracaju := razloziCekanja(popis, ceka, sat(20))
	if len(razlozi) != 1 || len(vracaju) != 0 || !razlozi[0].od.Equal(sat(14)) || !razlozi[0].do.Equal(sat(20)) ||
		razlozi[0].tekst != "mjerni uređaj poslije ispada čeka ručno očitanje" {
		t.Fatalf("razlozi čekanja %+v, vraćaju %+v", razlozi, vracaju)
	}
	want := []string{"Iz arhive su izdvojena 3 sata, od 15. 12. u 15 h do 15. 12. u 17 h: " +
		"mjerni uređaj poslije ispada čeka ručno očitanje." + nisuObrisani}
	if g := natpisiIzdvojenih(razdoblja([]time.Time{sat(14), sat(15), sat(16)}, razlozi, vracaju)); !slices.Equal(g, want) {
		t.Errorf("natpis %q", g)
	}
	for _, s := range []models.StanjeCekanja{models.CekaDrugoRucno, models.CekaRazlikaVecaOd150} {
		popis[0].Razlog = string(s)
		if r, _ := razloziCekanja(popis, ceka, sat(20)); len(r) != 1 || r[0].tekst != s.Napomena() {
			t.Errorf("%s: %+v", s, r)
		}
	}

	razlozi, vracaju = razloziCekanja(popis, models.CekanjeRucnog{}, sat(20))
	if len(razlozi) != 0 || len(vracaju) != 1 {
		t.Fatalf("letva više ne čeka: razlozi %+v, vraćaju %+v", razlozi, vracaju)
	}
	if g := natpisiIzdvojenih(razdoblja([]time.Time{sat(14), sat(15), sat(16)}, razlozi, vracaju)); len(g) != 0 {
		t.Errorf("natpis sati koji se vraćaju %q", g)
	}
}

// Letva čije vrijednosti čekaju drugo ručno očitanje ima u popisu Očitanja
// znak čekanja, a na stranici okvir kaže da ih prognoza ne uzima. Letva
// koja ne čeka nema znaka.
func TestZnakCekanjaUPopisu(t *testing.T) {
	mux, donji, _, repo := stranicaKvara(t, kvaroviZadani{})
	ctx := context.Background()
	rucno, uredjaj := 432, 412
	kad := time.Now().Add(-30 * time.Minute).Truncate(time.Minute)
	if err := repo.Create(ctx, &models.Reading{StationID: donji.ID.String(), MeasuredAt: kad, LevelCm: &rucno,
		Source: models.ReadingSourceManual}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ImportBatch(ctx, []models.Reading{{ID: uuid.New(), StationID: donji.ID.String(), MeasuredAt: kad.Add(20 * time.Minute),
		LevelCm: &uredjaj, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}}); err != nil {
		t.Fatal(err)
	}
	popis := zoviKao(t, mux, "/readings")
	if n := strings.Count(popis, "data-znak-cekanja"); n != 1 {
		t.Errorf("znakova čekanja u popisu: %d, želim 1", n)
	}
	if !strings.Contains(popis, "Mjerni uređaj čeka ručno očitanje.") ||
		!strings.Contains(popis, "a ona čeka potvrdu drugim ručnim očitanjem. Dok ne stigne ručno očitanje, prognoza ne uzima vrijednosti uređaja.") {
		t.Error("znak čekanja ne kaže zašto")
	}
	if html := zoviKao(t, mux, "/readings/station/"+donji.ID.String()); !strings.Contains(html, "Do tada prognoza ne uzima vrijednosti uređaja.") {
		t.Error("okvir na stranici letve ne kaže da prognoza ne uzima vrijednosti uređaja")
	}
}
