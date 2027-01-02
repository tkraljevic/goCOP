package propisi

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

func dioSTekstom(retci ...string) []models.DioPropisa {
	d := models.DioPropisa{Oznaka: "clanak-9", Vrsta: models.DioClanak}
	for _, r := range retci {
		d.Stavci = append(d.Stavci, models.StavakPropisa{Tekst: r, Navod: strings.HasPrefix(r, "»")})
	}
	return []models.DioPropisa{{Oznaka: "uvod", Vrsta: models.DioUvod}, d}
}

// Odluke (25. 11. 2026.): NN ne navode dan stupanja na snagu, pa se računa
// iz odredbe akta i datuma objave: „prvoga” i „osmoga dana od dana objave”,
// „danom objave” i stalni datum. Odredba u bloku izmjene ne vrijedi za samu
// izmjenu.
func TestStupanjeNaSnagu(t *testing.T) {
	objava := time.Date(2023, 5, 3, 0, 0, 0, 0, time.UTC)
	for _, s := range []struct {
		tekst, dan, izraz string
	}{
		{"Ovaj Zakon stupa na snagu prvoga dana od dana objave u »Narodnim novinama«.", "2023-05-04", "prvoga dana od dana objave"},
		{"Ovaj Zakon stupa na snagu prvog dana od dana objave u »Narodnim novinama«.", "2023-05-04", "prvog dana od dana objave"},
		{"Ovaj Zakon stupa na snagu osmoga dana od dana objave u »Narodnim novinama«.", "2023-05-11", "osmoga dana od dana objave"},
		{"Ovaj Zakon stupa na snagu osmog dana od dana objave u »Narodnim novinama«.", "2023-05-11", "osmog dana od dana objave"},
		{"Ovaj Pravilnik stupa na snagu petnaestoga dana od dana objave.", "2023-05-18", "petnaestoga dana od dana objave"},
		{"Ovaj Pravilnik stupa na snagu petnaestog dana od dana objave.", "2023-05-18", "petnaestog dana od dana objave"},
		{"Ovaj Pravilnik stupa na snagu tridesetoga dana od dana objave.", "2023-06-02", "tridesetoga dana od dana objave"},
		{"Ovaj Pravilnik stupa na snagu tridesetog dana od dana objave.", "2023-06-02", "tridesetog dana od dana objave"},
		{"Ovaj Plan stupa na snagu danom objave u »Narodnim novinama«.", "2023-05-03", "danom objave"},
		{"Ovaj Zakon objavit će se u »Narodnim novinama«, a stupa na snagu 1. kolovoza 2021.", "2021-08-01", "1. kolovoza 2021."},
		{"Ovaj Pravilnik stupa na snagu 15. studenog 2024.", "2024-11-15", "15. studenog 2024."},
	} {
		dan, izraz, ok := StupaNaSnagu(dioSTekstom("Druga odredba.", s.tekst), objava)
		if !ok || dan.Format("2006-01-02") != s.dan || izraz != s.izraz {
			t.Errorf("%q: %v %q %v, želi %s %q", s.tekst, dan.Format("2006-01-02"), izraz, ok, s.dan, s.izraz)
		}
	}
	if _, _, ok := StupaNaSnagu(dioSTekstom("Bez odredbe.", "»Ovaj Zakon stupa na snagu danom objave.«"), objava); ok {
		t.Error("odredba bez izraza ili u bloku je prepoznata")
	}
	dan, izraz, ok := StupaNaSnagu(dioSTekstom("Ovaj Zakon stupa na snagu osmoga dana od dana objave."), time.Time{})
	if ok || !dan.IsZero() || izraz != "osmoga dana od dana objave" {
		t.Errorf("bez datuma objave: %v %q %v", dan, izraz, ok)
	}
	u := PrepoznajUpute(dioSTekstom("Ovaj Pravilnik stupa na snagu osmog dana od dana objave u »Narodnim novinama«."))
	if len(u) != 1 || u[0].Vrsta != models.UputaStupanje {
		t.Errorf("uputa za kraći oblik stupanja: %+v", u)
	}
}

// Stupanje na snagu iz teksta u navodnicima nije stupanje same izmjene, a
// prijelazna odredba ispred završne ne vrijedi za cijeli akt. Prije se uzimala
// prva rečenica sa „stupa na snagu”.
func TestStupanjeIzZavrsneOdredbe(t *testing.T) {
	objava := time.Date(2023, 5, 3, 0, 0, 0, 0, time.UTC)
	for _, retci := range [][]string{
		{"U članku 250. riječi: »stupa na snagu 1. siječnja 2024.« zamjenjuju se riječima: »stupa na snagu 1. siječnja 2026.«.",
			"Ovaj Zakon stupa na snagu osmoga dana od dana objave u »Narodnim novinama«."},
		{"Članak 12. stupa na snagu 1. siječnja 2024.",
			"Ovaj Zakon stupa na snagu osmoga dana od dana objave u »Narodnim novinama«.",
			"Članak 14. stupa na snagu 1. siječnja 2025."},
	} {
		dan, izraz, ok := StupaNaSnagu(dioSTekstom(retci...), objava)
		if !ok || dan.Format("2006-01-02") != "2023-05-11" || izraz != "osmoga dana od dana objave" {
			t.Errorf("%q: %v %q %v", retci[0], dan.Format("2006-01-02"), izraz, ok)
		}
	}
	// Bez završne odredbe vrijedi zadnja rečenica sa „stupa na snagu”.
	dan, _, ok := StupaNaSnagu(dioSTekstom("Članak 12. stupa na snagu 1. siječnja 2024.", "Članak 14. stupa na snagu 1. siječnja 2025."), objava)
	if !ok || dan.Format("2006-01-02") != "2025-01-01" {
		t.Errorf("bez završne: %v %v", dan, ok)
	}
}
