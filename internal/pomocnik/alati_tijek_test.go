package pomocnik

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// zadnjeTijeka je vrijeme zadnjeg očitanja u testovima tijeka (izmišljeno)
var zadnjeTijeka = time.Date(2026, 3, 10, 7, 0, 0, 0, models.Zagreb)

// ocitanjaUnatrag su izmišljena preuzeta očitanja, najnovije prvo: par je
// sati prije zadnjeg i vodostaj
func ocitanjaUnatrag(parovi ...[2]int) []models.Reading {
	out := make([]models.Reading, 0, len(parovi))
	for _, p := range parovi {
		out = append(out, models.Reading{ID: uuid.New(), MeasuredAt: zadnjeTijeka.Add(-time.Duration(p[0]) * time.Hour),
			LevelCm: new(p[1]), Source: models.ReadingSourceImport, Origin: "primjer.test"})
	}
	return out
}

// rucnaUnatrag su ista takva ručna očitanja
func rucnaUnatrag(parovi ...[2]int) []models.Reading {
	out := ocitanjaUnatrag(parovi...)
	for i := range out {
		out[i].Source, out[i].Origin = models.ReadingSourceManual, ""
	}
	return out
}

// najnovijePrvo slaže očitanja redom kao List (najnovije prvo)
func najnovijePrvo(nizovi ...[]models.Reading) []models.Reading {
	out := slices.Concat(nizovi...)
	slices.SortStableFunc(out, func(a, b models.Reading) int { return b.MeasuredAt.Compare(a.MeasuredAt) })
	return out
}

// satno su preuzeta očitanja svaki sat od od do do sati prije zadnjeg,
// vodostaj po satu
func satno(od, do int, cm func(h int) int) []models.Reading {
	var parovi [][2]int
	for h := od; h <= do; h++ {
		parovi = append(parovi, [2]int{h, cm(h)})
	}
	return ocitanjaUnatrag(parovi...)
}

func TestTijekVodostaja(t *testing.T) {
	for _, s := range []struct {
		ime       string
		ocitanja  []models.Reading
		promjena  *int
		odSati    int
		trend     string
		osnova    string
		nepoznato string
	}{
		{ime: "satna telemetrija", ocitanja: satno(0, 30, func(h int) int { return 500 - 2*h }), promjena: new(48), odSati: 24,
			trend: trendRaste, osnova: "+12 cm u 6 h (od 10. 3. u 01:00, preuzeta očitanja); za 24 h +48 cm"},
		{ime: "jednom na dan: trend iz 24 h", ocitanja: ocitanjaUnatrag([2]int{0, 280}, [2]int{24, 300}, [2]int{48, 310}),
			promjena: new(-20), odSati: 24, trend: trendPada, osnova: "-20 cm u 24 h (od 9. 3. u 07:00, preuzeta očitanja)"},
		{ime: "jutro i večer: 24 h u granici od 4 h", ocitanja: ocitanjaUnatrag([2]int{0, 301}, [2]int{12, 300}, [2]int{27, 300}),
			promjena: new(1), odSati: 27, trend: trendMiruje,
			osnova: "+1 cm u 12 h (od 9. 3. u 19:00, preuzeta očitanja); za 24 h +1 cm"},
		{ime: "spora voda: malo u 6 h, puno u 24 h", ocitanja: ocitanjaUnatrag([2]int{0, 308}, [2]int{6, 306}, [2]int{24, 300}),
			promjena: new(8), odSati: 24, trend: trendPolakoRaste,
			osnova: "+8 cm u 24 h (od 9. 3. u 07:00, preuzeta očitanja); u zadnjih 6 h +2 cm"},
		{ime: "spora voda samo iz 24 h: 6 cm polako raste, kao uz 6 h", ocitanja: ocitanjaUnatrag([2]int{0, 306}, [2]int{24, 300}),
			promjena: new(6), odSati: 24, trend: trendPolakoRaste, osnova: "+6 cm u 24 h (od 9. 3. u 07:00, preuzeta očitanja)"},
		{ime: "spora voda samo iz 24 h: -7 cm polako pada", ocitanja: ocitanjaUnatrag([2]int{0, 293}, [2]int{24, 300}),
			promjena: new(-7), odSati: 24, trend: trendPolakoPada, osnova: "-7 cm u 24 h (od 9. 3. u 07:00, preuzeta očitanja)"},
		{ime: "spora voda samo iz 24 h: 4 cm miruje", ocitanja: ocitanjaUnatrag([2]int{0, 304}, [2]int{24, 300}),
			promjena: new(4), odSati: 24, trend: trendMiruje, osnova: "+4 cm u 24 h (od 9. 3. u 07:00, preuzeta očitanja)"},
		{ime: "vrh je prošao", ocitanja: ocitanjaUnatrag([2]int{0, 480}, [2]int{6, 490}, [2]int{24, 450}),
			promjena: new(30), odSati: 24, trend: trendPadaNakon,
			osnova: "-10 cm u 6 h (od 10. 3. u 01:00, preuzeta očitanja); za 24 h +30 cm"},
		// uređaj stalno pokazuje 20 cm manje od letve: zadnje ručno nema
		// ručnog para, pa se tijek čita iz preuzetih, bez lažnog skoka
		{ime: "zadnje ručno, uređaj odstupa", ocitanja: najnovijePrvo(rucnaUnatrag([2]int{0, 420}),
			satno(1, 30, func(int) int { return 400 })), promjena: new(0), odSati: 25, trend: trendMiruje,
			osnova: "bez promjene u 6 h (od 10. 3. u 00:00, preuzeta očitanja); za 24 h bez promjene"},
		{ime: "zadnje ručno s ručnim parom", ocitanja: najnovijePrvo(rucnaUnatrag([2]int{0, 420}, [2]int{24, 410}),
			satno(1, 30, func(int) int { return 400 })), promjena: new(10), odSati: 24, trend: trendRaste,
			osnova: "+10 cm u 24 h (od 9. 3. u 07:00, ručna očitanja)"},
		{ime: "preuzeta prestala prije 20 h", ocitanja: najnovijePrvo(rucnaUnatrag([2]int{0, 420}),
			satno(20, 50, func(int) int { return 400 })), trend: trendNepoznat, osnova: nemaTrendaOcitan, nepoznato: nemaDanPrije},
		{ime: "samo sat prije: ni promjene ni trenda", ocitanja: ocitanjaUnatrag([2]int{0, 300}, [2]int{1, 290}),
			trend: trendNepoznat, osnova: nemaTrendaOcitan, nepoznato: nemaDanPrije},
		{ime: "jedno očitanje", ocitanja: ocitanjaUnatrag([2]int{0, 300}),
			trend: trendNepoznat, osnova: nemaPrethodnog, nepoznato: nemaPrethodnog},
	} {
		t.Run(s.ime, func(t *testing.T) {
			got := tijekVodostaja(s.ocitanja)
			if got.Trend != s.trend || got.TrendBasis != s.osnova || got.Change24hUnknown != s.nepoznato {
				t.Errorf("trend %q %q, nepoznato %q", got.Trend, got.TrendBasis, got.Change24hUnknown)
			}
			switch {
			case s.promjena == nil && (got.Change24hCm != nil || got.Change24hFromAt != nil || got.Change24hBasis != ""):
				t.Errorf("promjena bez očitanja od prije 24 h: %+v", got)
			case s.promjena != nil && (got.Change24hCm == nil || *got.Change24hCm != *s.promjena || got.Change24hBasis == "" ||
				!got.Change24hFromAt.Equal(zadnjeTijeka.Add(-time.Duration(s.odSati)*time.Hour))):
				t.Errorf("promjena %+v", got)
			}
		})
	}
	// osnova promjene kaže od kada do kada i iz kojeg izvora
	got := tijekVodostaja(najnovijePrvo(rucnaUnatrag([2]int{0, 420}), satno(1, 30, func(int) int { return 400 })))
	if got.Change24hBasis != "bez promjene od 9. 3. u 06:00 do 10. 3. u 06:00, preuzeta očitanja" {
		t.Errorf("osnova promjene %q", got.Change24hBasis)
	}
}

func TestKrajnostiRazdoblja(t *testing.T) {
	vrh, dno := krajnostiRazdoblja(ocitanjaUnatrag([2]int{0, 300}, [2]int{5, 340}, [2]int{9, 340}, [2]int{20, 260}))
	if vrh == nil || vrh.LevelCm != 340 || !vrh.At.Equal(zadnjeTijeka.Add(-5*time.Hour)) || dno.LevelCm != 260 {
		t.Errorf("najviši %+v najniži %+v: kod jednakih vrijedi novije", vrh, dno)
	}
	if vrh, dno := krajnostiRazdoblja(nil); vrh != nil || dno != nil {
		t.Errorf("bez očitanja %+v %+v", vrh, dno)
	}
}

func TestPragoviSada(t *testing.T) {
	letva := models.Station{Prep: models.Threshold{Cm: new(300)}, Regular: models.Threshold{Cm: new(400)},
		Emergency: models.Threshold{Cm: new(500)}, State: models.Threshold{Raw: "po odluci"}}
	for _, s := range []struct {
		ime      string
		st       models.Station
		razina   *int
		dosegnut string
		iznad    *int
		sljedeci string
		do       *int
		napomena string
	}{
		{ime: "ispod prvog", st: letva, razina: new(250), dosegnut: ispodPragova, sljedeci: pragStadija(models.PhasePrep), do: new(50)},
		{ime: "na pragu je dosegnut", st: letva, razina: new(400), dosegnut: pragStadija(models.PhaseRegular), iznad: new(0),
			sljedeci: pragStadija(models.PhaseEmergency), do: new(100)},
		{ime: "iznad zadnjeg broja, stanje samo tekstom", st: letva, razina: new(520), dosegnut: pragStadija(models.PhaseEmergency),
			iznad: new(20), napomena: iznadSvihPragova},
		{ime: "pragovi izvan reda", st: models.Station{Prep: models.Threshold{Cm: new(300)}, Regular: models.Threshold{Cm: new(250)},
			Emergency: models.Threshold{Cm: new(450)}}, razina: new(280), dosegnut: pragStadija(models.PhaseRegular), iznad: new(30),
			sljedeci: pragStadija(models.PhaseEmergency), do: new(170)},
		{ime: "bez broja", st: models.Station{Prep: models.Threshold{Raw: "po dokumentaciji"}}, razina: new(250), napomena: pragoviBezBroja},
		{ime: "akumulacija", st: models.Station{KotaNM: true, Prep: models.Threshold{Cm: new(300)}}, razina: new(9000), napomena: pragoviKota},
		{ime: "bez očitanja", st: letva, napomena: pragoviBezOcitanj},
	} {
		t.Run(s.ime, func(t *testing.T) {
			got := pragoviSada(s.st, s.razina)
			if got.Reached != s.dosegnut || got.Next != s.sljedeci || got.Note != s.napomena ||
				!isti(got.AboveReachedCm, s.iznad) || !isti(got.ToNextCm, s.do) {
				t.Errorf("%+v", got)
			}
		})
	}
	// uz sljedeći prag i svaki prag letve upisan brojem, s razlikom iz alata
	var fali []int
	for _, p := range pragoviSada(letva, new(250)).Thresholds {
		fali = append(fali, *p.MissingCm)
	}
	if !slices.Equal(fali, []int{50, 150, 250}) {
		t.Errorf("svi pragovi: %v", fali)
	}
}

// isti: oba prazna ili isti broj
func isti(a, b *int) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// Po danima: dani i očitanja u danu najnovije prvo, granica dana u našem
// vremenu (izmišljena očitanja)
func TestPoDanima(t *testing.T) {
	got := poDanima(ocitanjaUnatrag([2]int{0, 300}, [2]int{3, 290}, [2]int{8, 280}, [2]int{20, 310}, [2]int{30, 270}))
	want := []DanOcitanjaJa{{Date: "2026-03-10", FirstCm: 290, LastCm: 300, LowestCm: 290, HighestCm: 300},
		{Date: "2026-03-09", FirstCm: 270, LastCm: 280, LowestCm: 270, HighestCm: 310}}
	if !slices.Equal(got, want) {
		t.Errorf("po danima %+v", got)
	}
	if got := poDanima(nil); got == nil || len(got) != 0 {
		t.Errorf("bez očitanja %+v", got)
	}
}
