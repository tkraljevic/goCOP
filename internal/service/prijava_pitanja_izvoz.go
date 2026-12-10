package service

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"gocop/internal/models"
)

// RedakPitanjaZaUcenje je jedan redak izvoza, u obliku popisa pitanja za učenje
// pomoćnika. U njemu nema imena, korisničkog imena, osobe ni uloge pitača;
// skup i klasu poslije dodijeli voditelj.
type RedakPitanjaZaUcenje struct {
	ID             string `json:"id"`
	Tema           string `json:"tema"`
	Skup           string `json:"skup"`
	Klasa          string `json:"klasa"`
	Pitanje        string `json:"pitanje"`
	AutorPitanja   string `json:"autor_pitanja"`
	Datum          string `json:"datum"`
	OdgovorCovjeka string `json:"odgovor_covjeka"`
	Stranica       string `json:"stranica"`
	Brojke         bool   `json:"brojke"`
	Napomena       string `json:"napomena"`
}

// brojSJedinicom je broj uz cm, mm, m ili m³/s: odgovor s njim vjerojatno nosi
// stvarni vodostaj ili protok
var brojSJedinicom = regexp.MustCompile(`\d(?:[.,]\d+)?\s*(?:cm|mm|m³/s|m3/s|m)\b`)

// imaBrojke javlja ima li odgovor broj s jedinicom
func imaBrojke(s string) bool { return brojSJedinicom.MatchString(s) }

// redakZaUcenje slaže redak izvoza iz uvrštenog pitanja
func redakZaUcenje(p *models.PrijavaGreske) RedakPitanjaZaUcenje {
	id := p.ID
	if len(id) > 8 {
		id = id[:8]
	}
	stranica, _, _ := strings.Cut(p.Stranica, "?")
	stranica, _, _ = strings.Cut(stranica, "#")
	return RedakPitanjaZaUcenje{
		ID:             "korisnik-" + id,
		Tema:           p.TemaObjave,
		Pitanje:        p.PitanjeZaObjavu,
		AutorPitanja:   "korisnik",
		Datum:          p.CreatedAt.In(models.Zagreb).Format("2006-01-02"),
		OdgovorCovjeka: p.OdgovorZaObjavu,
		Stranica:       stranica,
		Brojke:         imaBrojke(p.OdgovorZaObjavu),
	}
}

// IzvozPitanja daje sva uvrštena pitanja, jedno po retku, i ime datoteke
// mjeseca izvoza; nova datoteka istog mjeseca zamjenjuje staru
func (s *PrijavaGreskeService) IzvozPitanja(ctx context.Context) (string, []byte, error) {
	pitanja, err := s.repo.UvrstenaPitanja(ctx)
	if err != nil {
		return "", nil, err
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	for i := range pitanja {
		if err := enc.Encode(redakZaUcenje(&pitanja[i])); err != nil {
			return "", nil, err
		}
	}
	return "pitanja-korisnika-" + s.sat().In(models.Zagreb).Format("2006-01") + ".jsonl", b.Bytes(), nil
}
