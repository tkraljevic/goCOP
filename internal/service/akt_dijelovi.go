package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"gocop/internal/models"
)

// DioAkta je dio dionice kako ga nudi obrazac akta: broj dijela, redak kako
// će stajati na aktu i je li označen unaprijed
type DioAkta struct {
	Seq   int
	Redak string
	Zadan bool
}

// DijeloviDionice su dijelovi dionice iz registra s retkom za akt. Unaprijed
// su označeni dijelovi kojima je letva mjerodavna, a kad je letva nije ni u
// jednom, svi.
func (s *AktService) DijeloviDionice(ctx context.Context, st *models.Station, sec models.Section) []DioAkta {
	zadani := zadaniDijelovi(st, sec)
	out := make([]DioAkta, 0, len(sec.Parts))
	for _, p := range sec.Parts {
		out = append(out, DioAkta{Seq: p.Seq, Redak: s.redakDijela(ctx, p), Zadan: slices.Contains(zadani, p.Seq)})
	}
	return out
}

// zadaniDijelovi su brojevi dijelova kojima je letva mjerodavna; kad je nema
// ni u jednom dijelu, svi dijelovi
func zadaniDijelovi(st *models.Station, sec models.Section) []int {
	var sve, letve []int
	for _, p := range sec.Parts {
		sve = append(sve, p.Seq)
		if st != nil && slices.Contains(p.StationIDs, st.ID.String()) {
			letve = append(letve, p.Seq)
		}
	}
	if len(letve) == 0 {
		return sve
	}
	return letve
}

// opisDionice je opis dionice u aktu. Dionica bez dijelova u registru piše
// se opisom iz registra. Inače se piše redak za svaki odabrani dio; kad
// dionica u registru ima više dijelova, svaki redak počinje crticom, i kad
// je odabran samo jedan. Bez izbora (nil) uzimaju se zadani dijelovi.
func (s *AktService) opisDionice(ctx context.Context, st *models.Station, sec models.Section, izbor []int, izabrano bool) (string, error) {
	if len(sec.Parts) == 0 {
		return strings.TrimSpace(sec.Description), nil
	}
	izbor, err := izborDijelova(st, sec, izbor, izabrano)
	if err != nil {
		return "", err
	}
	if retci := s.retciDijelova(ctx, sec, izbor); len(retci) > 0 {
		return strings.Join(retci, "\n"), nil
	}
	return strings.TrimSpace(sec.Description), nil
}

// izborDijelova su dijelovi koje akt nabraja: označeni, a bez izbora ili kad
// dionica ima samo jedan dio, zadani. Dionica bez označenog dijela i broj
// koji nije dio dionice greške su unosa.
func izborDijelova(st *models.Station, sec models.Section, izbor []int, izabrano bool) ([]int, error) {
	if !izabrano || len(sec.Parts) == 1 {
		return zadaniDijelovi(st, sec), nil
	}
	if len(izbor) == 0 {
		return nil, fmt.Errorf("za dionicu %s označi barem jedan dio", sec.Code)
	}
	for _, n := range izbor {
		if !slices.ContainsFunc(sec.Parts, func(p models.SectionPart) bool { return p.Seq == n }) {
			return nil, fmt.Errorf("dionica %s nema dio %d; otvori obrazac ponovno i označi dijelove", sec.Code, n)
		}
	}
	return izbor, nil
}

// DijeloviAkta su brojevi dijelova dionice koje nabraja njezin opis u već
// sastavljenom aktu. isti je false kad opis nije složen od dijelova kakvi su
// sada u registru; tada se ne zna koje je dijelove akt obuhvaćao.
func (s *AktService) DijeloviAkta(ctx context.Context, sec models.Section, opis string) (izbor []int, isti bool) {
	uOpisu := strings.Split(opis, "\n")
	for _, p := range sec.Parts {
		if r := s.retciDijelova(ctx, sec, []int{p.Seq}); len(r) == 1 && slices.Contains(uOpisu, r[0]) {
			izbor = append(izbor, p.Seq)
		}
	}
	return izbor, len(izbor) > 0 && strings.Join(s.retciDijelova(ctx, sec, izbor), "\n") == opis
}

// retciDijelova su retci odabranih dijelova redom dijelova u dionici, s
// crticom kad dionica ima više dijelova; dio bez retka piše izvorni opis
func (s *AktService) retciDijelova(ctx context.Context, sec models.Section, izbor []int) []string {
	var retci []string
	for _, p := range sec.Parts {
		if !slices.Contains(izbor, p.Seq) {
			continue
		}
		r := s.redakDijela(ctx, p)
		if r == "" {
			r = strings.TrimSpace(p.Description)
		}
		if r == "" {
			continue
		}
		if len(sec.Parts) > 1 {
			r = models.CrticaDijela + r
		}
		retci = append(retci, r)
	}
	return retci
}

// redakDijela je dio dionice kako ga akt piše: obala samo uz jednu obalu,
// voda kraticom iz registra voda, raspon u km (rkm za rijeke) i opseg iz
// registra u zagradi, npr. „d.o. r. Dunav, rkm 1+000 – 2+500, (ušće – most)”.
// Ukupne duljine i izvornog opisa iz Privitka nema (Odluke (14. 12. 2026.)).
func (s *AktService) redakDijela(ctx context.Context, p models.SectionPart) string {
	var dijelovi []string
	glava := s.vodaDijela(ctx, p)
	if p.Bank == "L" || p.Bank == "D" {
		glava = strings.TrimSpace(models.BankShort(p.Bank) + " " + glava)
	}
	if glava != "" {
		dijelovi = append(dijelovi, glava)
	}
	if p.KmFrom != nil && p.KmTo != nil {
		km := "km"
		if p.StationingKind == "rkm" {
			km = "rkm"
		}
		dijelovi = append(dijelovi, km+" "+models.FormatStationing(*p.KmFrom)+" – "+models.FormatStationing(*p.KmTo))
	}
	if o := opsegDijela(p.Extent); o != "" {
		dijelovi = append(dijelovi, "("+o+")")
	}
	return strings.Join(dijelovi, ", ")
}

// vodaDijela je voda dijela iz registra voda („k. Travnik”); bez registra
// ili zapisa u njemu, službeni naziv bez dodatka u zagradi
func (s *AktService) vodaDijela(ctx context.Context, p models.SectionPart) string {
	if s.vode != nil && p.WatercourseCode != "" {
		if w, err := s.vode.GetWatercourse(ctx, p.WatercourseCode); err == nil && w != nil {
			if n := w.KratkiNaziv(); n != "" {
				return n
			}
		}
	}
	return models.Watercourse{OfficialName: p.WatercourseName}.KratkiNaziv()
}

// opsegDijela je opseg iz registra kako stoji u zagradi akta: s malim
// početnim slovom i crticom „ – ”. Kratica na početku („VS Popovac”) ostaje
// velikim slovima.
func opsegDijela(opseg string) string {
	o := strings.TrimSpace(opseg)
	if strings.HasPrefix(o, "(") && strings.HasSuffix(o, ")") {
		o = strings.TrimSpace(o[1 : len(o)-1])
	}
	o = strings.ReplaceAll(o, " - ", " – ")
	prvo, n := utf8.DecodeRuneInString(o)
	if n == 0 {
		return ""
	}
	if drugo, _ := utf8.DecodeRuneInString(o[n:]); unicode.IsUpper(drugo) {
		return o
	}
	return string(unicode.ToLower(prvo)) + o[n:]
}
