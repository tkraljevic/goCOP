package web

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Duga napomena uz vodostaj u Excelu izvješća dobije redak dovoljno visok za
// cijeli tekst, a kratka ostaje u jednom retku. Letve su izmišljene.
func TestNapomenaVodostajaUExceluNijeOdrezana(t *testing.T) {
	duga := strings.Repeat("uređaj stoji, operater je javio ", 6)
	iz := &models.DnevnoIzvjesce{SectionCode: "P.1.1", Dan: time.Date(2026, 12, 23, 0, 0, 0, 0, models.Zagreb)}
	iz.Sadrzaj.Vodostaji = []models.VodostajUIzvjescu{
		{Postaja: "Ravna – Primjerovo", Sat: "07:00", Vrijednost: "+412", Jedinica: "cm", Napomena: duga},
		{Postaja: "Ravna – Drugo", Sat: "07:00", Vrijednost: "+300", Jedinica: "cm", Napomena: "kratko"},
	}
	xml := xmlListaPricuvno(t, KnjigaIzvjesca(iz, &models.Section{Code: "P.1.1"}, ZaglavljeIzvoza{}), "xl/worksheets/sheet1.xml")
	visina := func(tekst string) float64 {
		t.Helper()
		i := strings.Index(xml, tekst)
		if i < 0 {
			t.Fatalf("nema retka %q", tekst)
		}
		redak := xml[strings.LastIndex(xml[:i], "<row "):i]
		m := regexp.MustCompile(`ht="([0-9.]+)"`).FindStringSubmatch(redak)
		if m == nil {
			t.Fatalf("redak %q nema visinu", tekst)
		}
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			t.Fatalf("redak %q: visina %q", tekst, m[1])
		}
		return v
	}
	if v := visina("napomena: kratko"); v > 19 {
		t.Errorf("kratka napomena: visina %v", v)
	}
	if v := visina("napomena: " + duga); v < 30 {
		t.Errorf("duga napomena: visina %v, tekst ne stane", v)
	}
}
