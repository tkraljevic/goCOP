package main

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/ulogecvora"
)

// Niz koji je gradnja cijeli premjestila u kvarove ide u dnevnik jednom, i
// iz svježe arhive i iz satnog kruga kišomjera. Brojevi su izmišljeni.
func TestCijeliUKvarUDnevniku(t *testing.T) {
	baza, _, _ := cvorZaTest(t, "kucni-server")
	upisiLetvuIOcitanja(t, baza)
	podaci := upisiDruguLetvu(t, baza)
	dnevnik := zapisDnevnika(t)
	niz := arhiva.NizUKvaru{Letva: "druga", Izvor: "hv-uzivo", Velicina: "vodostaj", Vrsta: "satni", Zapisa: 12}
	la := &laznaArhiva{uKvaru: map[string][]arhiva.NizUKvaru{"druga": {niz}}}
	s := novaSvjezaArhiva(baza, nil, podaci, nil, nil, nil)
	s.uloge = func() ulogecvora.Uloge { return ulogecvora.Uloge{Preuzima: true} }
	s.arh = la

	prvi := time.Date(2026, 11, 25, 0, 45, 0, 0, models.Zagreb)
	for h := range 3 {
		s.jednomDnevno(prvi.Add(time.Duration(h) * time.Hour))
	}
	recenica := "svježa arhiva: Na letvi druga popis kvarova odvaja sve retke niza hv-uzivo · vodostaj · satni, pa je cijeli niz (12 zapisa) premješten među kvarove."
	if c := strings.Count(dnevnik.String(), recenica); c != 1 {
		t.Errorf("rečenica u dnevniku %d puta, želim jednom:\n%s", c, dnevnik)
	}

	la.uKvaru = map[string][]arhiva.NizUKvaru{"kisomjer-proba": {{Letva: "kisomjer-proba", Izvor: "hv", Velicina: "oborina", Vrsta: "satni", Zapisa: 1}}}
	izgradiIIzdaj(la, []string{"kisomjer-proba"}, "stvarni kišomjeri")
	izgradiIIzdaj(la, []string{"kisomjer-proba"}, "stvarni kišomjeri")
	kisa := "stvarni kišomjeri: Na letvi kisomjer-proba popis kvarova odvaja sve retke niza hv · oborina · satni, pa je cijeli niz (1 zapis) premješten među kvarove."
	if c := strings.Count(dnevnik.String(), kisa); c != 1 {
		t.Errorf("rečenica kišomjera u dnevniku %d puta, želim jednom:\n%s", c, dnevnik)
	}
}

// Gradnja koja niz makne, a padne na kasnijem koraku, niz i dalje javi:
// iduća gradnja ga više ne bi javila, jer ga u arhivi nema. Brojevi su
// izmišljeni.
func TestCijeliUKvarIKadGradnjaPadne(t *testing.T) {
	baza, _, _ := cvorZaTest(t, "kucni-server")
	upisiLetvuIOcitanja(t, baza)
	podaci := upisiDruguLetvu(t, baza)
	dnevnik := zapisDnevnika(t)
	niz := arhiva.NizUKvaru{Letva: "druga", Izvor: "hv-uzivo", Velicina: "vodostaj", Vrsta: "satni", Zapisa: 7}
	la := &laznaArhiva{neGradi: "druga", uKvaru: map[string][]arhiva.NizUKvaru{"druga": {niz}}}
	s := novaSvjezaArhiva(baza, nil, podaci, nil, nil, nil)
	s.uloge = func() ulogecvora.Uloge { return ulogecvora.Uloge{Preuzima: true} }
	s.arh = la

	prvi := time.Date(2026, 11, 25, 0, 45, 0, 0, models.Zagreb)
	for h := range 3 {
		s.jednomDnevno(prvi.Add(time.Duration(h) * time.Hour))
	}
	recenica := "svježa arhiva: Na letvi druga popis kvarova odvaja sve retke niza hv-uzivo · vodostaj · satni, pa je cijeli niz (7 zapisa) premješten među kvarove."
	if c := strings.Count(dnevnik.String(), recenica); c != 1 || !strings.Contains(dnevnik.String(), "gradnja druga: u stablu nema datoteka") {
		t.Errorf("rečenica u dnevniku %d puta, želim jednom, uz grešku gradnje:\n%s", c, dnevnik)
	}

	la.neGradi = "kisomjer-proba"
	la.uKvaru = map[string][]arhiva.NizUKvaru{"kisomjer-proba": {{Letva: "kisomjer-proba", Izvor: "hv", Velicina: "oborina", Vrsta: "satni", Zapisa: 2}}}
	if n := izgradiIIzdaj(la, []string{"kisomjer-proba"}, "stvarni kišomjeri"); n != 0 {
		t.Errorf("izdano %d paketa letve koja se nije izgradila", n)
	}
	kisa := "stvarni kišomjeri: Na letvi kisomjer-proba popis kvarova odvaja sve retke niza hv · oborina · satni, pa je cijeli niz (2 zapisa) premješten među kvarove."
	if c := strings.Count(dnevnik.String(), kisa); c != 1 {
		t.Errorf("rečenica kišomjera u dnevniku %d puta, želim jednom:\n%s", c, dnevnik)
	}
}
