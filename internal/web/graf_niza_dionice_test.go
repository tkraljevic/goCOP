package web

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// satnaOcitanja su očitanja svaki sat do kraj, najnovije prvo kao iz baze, bez
// sati za koje preskoci (koliko sati prije kraja) vraća true.
func satnaOcitanja(kraj time.Time, broj int, preskoci func(prije int) bool) []models.Reading {
	var out []models.Reading
	for i := 0; i < broj; i++ {
		if preskoci != nil && preskoci(i) {
			continue
		}
		cm := 200 + i%30
		out = append(out, models.Reading{MeasuredAt: kraj.Add(-time.Duration(i) * time.Hour), LevelCm: &cm})
	}
	return out
}

// Rupa od šest sati vidi se na oba oblika i u svakom razdoblju: crta staje na
// zadnjem očitanju prije rupe i nastavlja na prvom poslije nje, a natpis broji
// jednako prekida koliko ih se vidi.
func TestRupaSeVidiIPoslijeProrjedivanja(t *testing.T) {
	kraj := time.Date(2026, 12, 25, 15, 0, 0, 0, time.UTC)
	h := &ReadingsHandler{prikazPrognoze: func(context.Context, string, string) *PrognozaNiza { return nizPrognoze(kraj, 144) }}
	st := &models.Station{Name: "Primjerovo", Code: "primjerovo"}
	for _, dana := range []int{7, 30, 90, 365} {
		for _, prije := range []int{12, 77, 150} {
			ocitanja := satnaOcitanja(kraj, dana*24, func(i int) bool { return i >= prije && i < prije+5 })
			siroki, uski := h.grafoviVodostaja(context.Background(), ocitanja, st, st, false)
			for oblik, c := range map[string]*Chart{"široki": siroki, "uski": uski} {
				ime := fmt.Sprintf("%s, %d dana, rupa prije %d h", oblik, dana, prije)
				if c.Praznina != 1 || strings.Count(c.Path, "M") != 2 || strings.Count(c.Area, "Z") != 2 {
					t.Errorf("%s: prekida %d, dionica crte %d, plohe %d", ime, c.Praznina, strings.Count(c.Path, "M"), strings.Count(c.Area, "Z"))
				}
				rubovi := map[time.Time]bool{}
				for _, p := range c.Points {
					rubovi[p.At] = true
				}
				if !rubovi[kraj.Add(-time.Duration(prije-1)*time.Hour)] || !rubovi[kraj.Add(-time.Duration(prije+5)*time.Hour)] {
					t.Errorf("%s: na crti nema očitanja uz rub rupe", ime)
				}
			}
		}
	}
}

// Niz bez rupe ostaje jedna crta i kad je prorijeđen.
func TestNizBezRupeOstajeJednaCrta(t *testing.T) {
	kraj := time.Date(2026, 12, 25, 15, 0, 0, 0, time.UTC)
	h := &ReadingsHandler{}
	st := &models.Station{Name: "Primjerovo", Code: "primjerovo"}
	for _, broj := range []int{2, 168, 720, 8760} {
		siroki, uski := h.grafoviVodostaja(context.Background(), satnaOcitanja(kraj, broj, nil), st, st, false)
		for oblik, c := range map[string]*Chart{"široki": siroki, "uski": uski} {
			if c.Praznina != 0 || strings.Count(c.Path, "M") != 1 || len(c.Osamljene) != 0 {
				t.Errorf("%s, %d očitanja: prekida %d, dionica %d, osamljenih %d", oblik, broj, c.Praznina, strings.Count(c.Path, "M"), len(c.Osamljene))
			}
			if najvise := map[string]int{"široki": 900, "uski": 330}[oblik]; len(c.Points) > najvise {
				t.Errorf("%s, %d očitanja: na crti %d točaka", oblik, broj, len(c.Points))
			}
		}
	}
}

// Očitanje samo između dvije rupe nema crtu, pa se pokaže točkom.
func TestOsamljenoOcitanjeJeTocka(t *testing.T) {
	kraj := time.Date(2026, 12, 25, 15, 0, 0, 0, time.UTC)
	ocitanja := satnaOcitanja(kraj, 72, func(i int) bool { return i > 20 && i < 50 && i != 35 })
	st := &models.Station{Name: "Primjerovo", Code: "primjerovo"}
	siroki, uski := (&ReadingsHandler{}).grafoviVodostaja(context.Background(), ocitanja, st, st, false)
	if len(siroki.Osamljene) != 1 || !siroki.Osamljene[0].At.Equal(kraj.Add(-35*time.Hour)) || siroki.Praznina != 2 {
		t.Fatalf("osamljene %+v, prekida %d", siroki.Osamljene, siroki.Praznina)
	}
	html := iscrtaj(t, "reading_history.html", ReadingHistoryData{CurrentUser: &models.User{FullName: "Ana Anić"},
		Station: st, GaugeName: st.Name, LetvaStranica: "ocitanja", Chart: siroki, ChartUzak: uski})
	if n := strings.Count(html, `<circle class="osamljena"`); n != 2 {
		t.Errorf("točaka na dva grafa %d, treba po jedna na svakom", n)
	}
}
