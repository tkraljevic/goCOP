package service

import (
	"context"
	"log"
	"slices"
	"time"

	"gocop/internal/models"
)

// rokNakonUpisa je rok koraka koji slijede upis ovjere ili poništenja akta
// (povijest obrane, dnevnici, PDF izvornika)
var rokNakonUpisa = 2 * time.Minute

// NakonUpisa je kontekst koraka koji slijede upis akta u bazu. Ne prekida se
// kad preglednik odustane, pukne veza ili prođe rok čitanja rute, nego tek
// nakon vlastitog roka: akt je tada već ovjeren ili poništen, pa dnevnici,
// povijest obrane i izvornik moraju nastati i bez osobe koja čeka odgovor.
func NakonUpisa(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), rokNakonUpisa)
}

// ZapamtiNedovrseno bilježi korake nakon upisa akta koji nisu uspjeli:
// svaki ide u dnevnik programa, a stranica akta ih pokazuje dok program
// radi, i onome tko akt otvori kasnije. Radnja je „ovjere” ili „poništenja”.
func (s *AktService) ZapamtiNedovrseno(id, radnja string, koraci ...string) {
	if len(koraci) == 0 {
		return
	}
	kad := time.Now().In(models.Zagreb).Format("2. 1. 2006. u 15:04")
	novi := make([]string, 0, len(koraci))
	for _, k := range koraci {
		log.Printf("akt %s: nakon %s nije dovršeno: %s", id, radnja, k)
		novi = append(novi, "nakon "+radnja+" "+kad+": "+k)
	}
	s.nedovrsenoMu.Lock()
	defer s.nedovrsenoMu.Unlock()
	if s.nedovrseno == nil {
		s.nedovrseno = map[string][]string{}
	}
	s.nedovrseno[id] = append(s.nedovrseno[id], novi...)
}

// Nedovrseno su koraci nakon upisa akta koji nisu uspjeli (ZapamtiNedovrseno)
func (s *AktService) Nedovrseno(id string) []string {
	s.nedovrsenoMu.Lock()
	defer s.nedovrsenoMu.Unlock()
	return slices.Clone(s.nedovrseno[id])
}
