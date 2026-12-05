package web

import (
	"strings"
	"testing"

	gocopweb "gocop/web"
)

// Okno razgovora kaže da je Letvica pokus i da se na odgovore ne oslanja,
// Profil kaže je li Letvica prikazana ili sakrivena, a tekstovi Letvice
// obraćaju se s „ti”.
func TestTekstoviLetvice(t *testing.T) {
	procitaj := func(ime string) string {
		b, err := gocopweb.Files.ReadFile(ime)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	base, profil, skripta := procitaj("templates/base.html"), procitaj("templates/profile.html"), procitaj("static/js/letvica.js")
	// tekst napomene dao je voditelj (5. 12. 2026.)
	if !strings.Contains(base, `<p class="letvica-napomena">Letvica je pokus i još se uči pravilno izražavati. Odgovori su vjerojatno krivi, pa se na njih ne oslanjaj: podatke svakako provjeri u programu. Pitaj što god te zanima, tvoja pitanja pomažu Letvici u učenju.</p>`) {
		t.Error("okno razgovora nema napomenu da je Letvica pokus")
	}
	if !strings.Contains(profil, `stanje.textContent = k.checked ? 'prikazana na stranicama' : 'sakrivena'`) ||
		strings.Count(profil, "oznaci()") != 3 {
		t.Error("Profil ne kaže kad je Letvica sakrivena")
	}
	// značka ne prekriva gumb Upiši u Dnevniku COP ni izbornik uz dno na mobitelu
	// (izmjereno u pregledniku na 375, 768 i 1280 px)
	css := procitaj("static/css/letvica.css")
	for _, pravilo := range []string{
		"body:has(.letvica-znacka:not([hidden])) .ocitanja-izbornik { bottom: calc(var(--donja-visina, 0px) + 78px); }",
		"body:has(.letvica-znacka:not([hidden])) .unos-zapisa { padding-right: 88px; }",
	} {
		if !strings.Contains(css, pravilo) {
			t.Errorf("letvica.css nema %q", pravilo)
		}
	}
	for _, tekst := range []string{base[strings.Index(base, `{{define "letvicaOkno"}}`):], profil, skripta,
		porukaLetvicaZauzeta + porukaLetvicaPrevise + porukaLetvicaPrazno + porukaLetvicaRok + porukaLetvicaModel +
			porukaLetvicaBezOdgovora + porukaLetvicaGreska + naziviAlataLetvice["whoami"]} {
		for _, vi := range []string{"provjerite", "Pokušajte", "Pričekajte", "Pitajte", "Upišite", "vašim", "vaše"} {
			if strings.Contains(tekst, vi) {
				t.Errorf("tekst Letvice još piše %q", vi)
			}
		}
	}
}
