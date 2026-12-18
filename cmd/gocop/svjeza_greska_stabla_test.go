package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/ulogecvora"
)

// Letva kojoj gradnja stane zbog datoteke u stablu (greška stabla) ne
// pokušava se svaki sat: čeka iduće ulaganje, ne drži dan otvorenim i u
// dnevniku je jednom na dan. Sutra se nakon ulaganja pokuša opet, i kad
// nije uložena, nego joj je samo paket na redu. Obične greške i zauzeta
// arhiva ponavljaju se idući krug kao i prije (TestSvjezaArhivaPonavljaNeuspjelo,
// TestSvjezaArhivaGradiNakonZauzeca). Brojevi su izmišljeni.
func TestSvjezaArhivaGreskaStablaJednomNaDan(t *testing.T) {
	baza, _, _ := cvorZaTest(t, "kucni-server")
	upisiLetvuIOcitanja(t, baza)
	podaci := upisiDruguLetvu(t, baza)
	dnevnik := zapisDnevnika(t)
	la := &laznaArhiva{trajno: "proba"}
	s := novaSvjezaArhiva(baza, nil, podaci, nil, nil, nil)
	s.uloge = func() ulogecvora.Uloge { return ulogecvora.Uloge{Preuzima: true} }
	s.arh = la
	pokusajaProbe := func() int {
		n := 0
		for _, l := range la.pokusane {
			if l == "proba" {
				n++
			}
		}
		return n
	}
	javljeno := func() int { return strings.Count(dnevnik.String(), "proba se ne da izgraditi") }
	ocitanje := func(stanica string, kad time.Time, cm int) {
		t.Helper()
		if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, origin, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, datetime('now'), datetime('now'))`,
			"r-"+stanica+"-"+kad.Format(time.RFC3339), stanica, kad.UTC(), cm, models.ReadingSourceImport, javnivodostaji.Podrijetlo); err != nil {
			t.Fatal(err)
		}
	}

	prvi := time.Date(2026, 11, 25, 0, 45, 0, 0, models.Zagreb)
	for h := range 3 {
		s.jednomDnevno(prvi.Add(time.Duration(h) * time.Hour))
	}
	if pokusajaProbe() != 1 || javljeno() != 1 || s.ostalo || !slices.Equal(la.izdane, []string{"druga"}) {
		t.Fatalf("prvi dan: pokušaja gradnje %d, javljeno %d, ostalo %v, izdane %v; želim 1, 1, false, [druga]",
			pokusajaProbe(), javljeno(), s.ostalo, la.izdane)
	}
	if d := s.pamti.procitaj(context.Background()); d != "2026-11-25" {
		t.Errorf("dan nije zapamćen: %q", d)
	}

	// sutra je nešto novo samo na drugoj letvi; proba je i dalje na redu za paket
	ocitanje("st-druga", prvi.Add(12*time.Hour), 91)
	drugi := prvi.Add(24 * time.Hour)
	s.jednomDnevno(drugi)
	s.jednomDnevno(drugi.Add(time.Hour))
	if pokusajaProbe() != 2 || javljeno() != 2 || s.ostalo {
		t.Fatalf("drugi dan: pokušaja gradnje %d, javljeno %d, ostalo %v; želim 2, 2, false", pokusajaProbe(), javljeno(), s.ostalo)
	}

	// datoteka je ispravljena: nakon idućeg ulaganja proba prolazi
	la.trajno = ""
	ocitanje("st-proba", drugi.Add(12*time.Hour), 172)
	s.jednomDnevno(drugi.Add(24 * time.Hour))
	if pokusajaProbe() != 3 || !slices.Contains(la.izdane, "proba") || s.ostalo {
		t.Errorf("treći dan: pokušaja gradnje %d, izdane %v, ostalo %v", pokusajaProbe(), la.izdane, s.ostalo)
	}
}

// Arhiva je zauzeta pri prvoj gradnji dana, pa letve grade tek pri izdavanju
// paketa. Letva s greškom stabla tada izlazi i s popisa za gradnju: idući
// krug istog dana ne pokušava je ni ne javlja ponovno.
func TestSvjezaArhivaGreskaStablaNakonZauzeca(t *testing.T) {
	baza, _, _ := cvorZaTest(t, "kucni-server")
	upisiLetvuIOcitanja(t, baza)
	podaci := upisiDruguLetvu(t, baza)
	dnevnik := zapisDnevnika(t)
	la := &laznaArhiva{trajno: "proba", zauzetoPuta: 1}
	s := novaSvjezaArhiva(baza, nil, podaci, nil, nil, nil)
	s.uloge = func() ulogecvora.Uloge { return ulogecvora.Uloge{Preuzima: true} }
	s.arh = la

	prvi := time.Date(2026, 11, 25, 0, 45, 0, 0, models.Zagreb)
	for h := range 3 {
		s.jednomDnevno(prvi.Add(time.Duration(h) * time.Hour))
	}
	pokusaja := 0
	for _, l := range la.pokusane {
		if l == "proba" {
			pokusaja++
		}
	}
	javljeno := strings.Count(dnevnik.String(), "proba se ne da izgraditi")
	if pokusaja != 1 || javljeno != 1 || s.ostalo || !slices.Equal(la.izdane, []string{"druga"}) {
		t.Errorf("pokušaja gradnje probe %d, javljeno %d, ostalo %v, izdane %v; želim 1, 1, false, [druga]",
			pokusaja, javljeno, s.ostalo, la.izdane)
	}
}
