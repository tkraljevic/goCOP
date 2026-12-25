package web

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Očitanja uređaja u kvaru nisu na grafu letve, bio kvar označen ručno ili
// prepoznat u programu. Inače uređaj piše „sada 690” usred mirne vode i razvuče
// os, a prognoza ispod njega govori o drugoj vodi. Skok koji još čeka potvrdu i
// prva očitanja poslije ispada ostaju na grafu, iako ih prognoza ne uzima: to
// može biti i prava voda.

// SetSitoGrafa daje grafu letve sito prognoze (SitoOcitanja); bez njega graf
// crta sva očitanja, kao čvor bez provjere kvara.
func (h *ReadingsHandler) SetSitoGrafa(f func() SitoOcitanja) { h.sitoGrafa = f }

// kvarIzvanGrafa je redak ispod grafa o n očitanja iz kvara; prazan kad ih nema.
func kvarIzvanGrafa(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%s %s mjernog uređaja u kvaru %s na grafu.", brojHR(n),
		models.UzBrojHR(n, "očitanje", "očitanja", "očitanja"), models.UzBrojHR(n, "nije", "nisu", "nije"))
}

// postaviGraf puni oba oblika grafa letve iz očitanja razdoblja (shown) i
// napomenu ispod njega. U sva su i očitanja oko razdoblja, da sito vidi i kvar
// koji je počeo prije njega.
func (h *ReadingsHandler) postaviGraf(ctx context.Context, data *ReadingHistoryData, sva, shown []models.Reading,
	station, thresholdStation *models.Station, priblizi bool) {
	naGrafu, uKvaru, err := h.ocitanjaZaGraf(ctx, station, sva, shown)
	if err != nil {
		data.GrafPoruka = "Graf se sada ne može prikazati: ne zna se je li mjerni uređaj u kvaru. Pokušaj ponovno."
		return
	}
	data.GrafNapomena = kvarIzvanGrafa(uKvaru)
	data.Chart, data.ChartUzak = h.grafoviVodostaja(ctx, naGrafu, station, thresholdStation, priblizi)
	if data.Chart == nil && data.GrafNapomena != "" {
		data.GrafPoruka = "U ovom razdoblju nema ispravnih očitanja."
	}
}

// sitoZaGraf je sito za letvu st; nema ga čvor bez provjere kvara ni objekt.
func (h *ReadingsHandler) sitoZaGraf(st *models.Station) (SitoIzvoza, bool) {
	if h.sitoGrafa == nil || st == nil || st.Code == "" {
		return nil, false
	}
	s, ok := h.sitoGrafa().(SitoIzvoza)
	return s, ok
}

// izbacenoZbogKvara javlja da prognoza očitanje iz trenutka t ne uzima zato što
// je mjerni uređaj u kvaru.
func izbacenoZbogKvara(p prognoza.Prosijano, t time.Time) bool { return p.Izbaceno(t) && p.UKvaru(t) }

// ocitanjaZaGraf su očitanja shown bez onih iz kvara i koliko ih je iz kvara.
// Miču se istim pravilom kao na stranici Prognoze (prosijano): automatska iz sati
// koje je sito izbacilo, a ručna ostaju. Kad se sito ne da pročitati, vraća
// grešku: bolje bez grafa nego kvar prikazan kao voda.
func (h *ReadingsHandler) ocitanjaZaGraf(ctx context.Context, st *models.Station, sva, shown []models.Reading) ([]models.Reading, int, error) {
	sito, ima := h.sitoZaGraf(st)
	if !ima || len(shown) == 0 {
		return shown, 0, nil
	}
	p, err := sito.ProsijOcitanja(ctx, st.Code, okoRazdoblja(sva, shown))
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			log.Printf("graf letve %s: sito se ne da pročitati: %v", st.Code, err)
		}
		return nil, 0, err
	}
	uKvaru := 0
	for _, rd := range shown {
		if rd.Source != models.ReadingSourceManual && rd.LevelCm != nil && izbacenoZbogKvara(p, rd.MeasuredAt) {
			uKvaru++
		}
	}
	return prosijano(slices.Clone(shown), &p, izbacenoZbogKvara), uKvaru, nil
}

// okoRazdoblja su očitanja iz sva koja padaju u razdoblje od shown i OkoSita
// prije i poslije njega.
func okoRazdoblja(sva, shown []models.Reading) []models.Reading {
	poVremenu := func(a, b models.Reading) int { return a.MeasuredAt.Compare(b.MeasuredAt) }
	od := slices.MinFunc(shown, poVremenu).MeasuredAt.Add(-OkoSita)
	do := slices.MaxFunc(shown, poVremenu).MeasuredAt.Add(OkoSita)
	var out []models.Reading
	for _, rd := range sva {
		if unutar(rd.MeasuredAt, od, do) {
			out = append(out, rd)
		}
	}
	return out
}

func unutar(t, od, do time.Time) bool { return !t.Before(od) && !t.After(do) }
