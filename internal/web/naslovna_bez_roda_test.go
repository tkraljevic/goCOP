package web

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Retci Naslovne o jednoj osobi ne pretpostavljaju rod: „zadnja prijava:”
// (vrijeme je zadnja prijava, jer se upisuje pri svakoj) i „zadatak od:”.
func TestNaslovnaBezRoda(t *testing.T) {
	sad := time.Date(2026, 11, 4, 12, 0, 0, 0, models.Zagreb)
	for _, s := range []struct {
		prijava time.Time
		zeli    string
	}{
		{sad.AddDate(0, 0, -1), "Iva Proba, zadnja prijava: jučer"},
		{sad.Add(-time.Hour), "Iva Proba, zadnja prijava: danas"},
		{sad.AddDate(0, 0, -5), "Iva Proba, zadnja prijava: 30. 10."},
	} {
		r, ima := redakBezUloge([]models.User{{ID: uuid.New(), FullName: "Iva Proba", LastLoginAt: &s.prijava}}, sad)
		if !ima || r.Sporedno != s.zeli || r.Glavno != "Novi djelatnik čeka ulogu" {
			t.Errorf("bez uloge, prijava %s: %q / %q", s.prijava, r.Glavno, r.Sporedno)
		}
	}
	z := models.Zadatak{Tekst: "Obiđi nasip Proba", ZadanoAt: sad.Add(-2 * time.Hour), Zadao: "Ana Proba", ZadaoID: "ana"}
	if r := redakOtvorenogZadatka(z, "Iva Proba", "iva", sad); r.Sporedno != "Iva Proba · zadan danas 10:00 · zadatak od: Ana Proba" {
		t.Errorf("zadatak koji je zadala druga osoba: %q", r.Sporedno)
	}
	if r := redakOtvorenogZadatka(z, "Iva Proba", "ana", sad); strings.Contains(r.Sporedno, "Ana Proba") {
		t.Errorf("vlastiti zadatak navodi tko ga je zadao: %q", r.Sporedno)
	}
}
