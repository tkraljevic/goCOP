package web

import (
	"context"
	stdhtml "html"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Letva koja u satu izdanja još nije javila mjerenje: u „sada” ide zadnje
// mjerenje s vremenom, a izračunati broj ostaje samo uz oznaku. Izmjereno u
// satu izdanja, isto kao izračunato, staro ili nepostojeće mjerenje ne
// mijenjaju ništa osim vremena. Izmjereno u satu izdanja koje se od broja
// lanca razlikuje ide u „sada”, a broj lanca uz oznaku. Bez mjerenja u
// zadnja 24 h u „sada” ostaje broj lanca, a natpis kaže da je izračunat.
func TestSadaMjerenjem(t *testing.T) {
	izdano := time.Date(2026, 9, 23, 5, 0, 0, 0, time.UTC) // 7:00 po našem
	slucaji := []struct {
		opis                string
		mjereno             []int // vodostaj, sat prije izdanja
		prije               []time.Duration
		sada                float64
		izracunato          bool
		protok              bool
		izmjereno, natpisRc string
		bez                 string
	}{
		{"kasni sat", []int{58}, []time.Duration{time.Hour}, 58, true, false, "izmjereno u 06:00", "izračunato za 07:00: 94 cm", ""},
		{"izmjereno u satu izdanja", []int{58, 94}, []time.Duration{time.Hour, 10 * time.Minute}, 94, false, true, "", "", ""},
		{"u satu izdanja, a lanac drugo", []int{94, 58}, []time.Duration{time.Hour, 10 * time.Minute}, 58, true, false, "", "izračunato za 07:00: 94 cm", ""},
		{"u satu izdanja, dva centimetra niže", []int{94, 92}, []time.Duration{time.Hour, 10 * time.Minute}, 92, true, false, "", "izračunato za 07:00: 94 cm", ""},
		{"vrh drži zadnje mjerenje", []int{94}, []time.Duration{2 * time.Hour}, 94, false, true, "izmjereno u 05:00", "", ""},
		{"jučer navečer", []int{60}, []time.Duration{10 * time.Hour}, 60, true, false, "izmjereno 22. 9. u 21:00", "izračunato za 07:00: 94 cm", ""},
		{"starije od dana", []int{60}, []time.Duration{25 * time.Hour}, 94, false, true, "", "", BezMjerenja24h},
		{"bez očitanja", nil, nil, 94, false, true, "", "", BezMjerenja24h},
	}
	for _, s := range slucaji {
		h, upisi := rukovateljPotoka(t, bazaPrognoza(t, izdano.Unix()/3600), izdano)
		for i, cm := range s.mjereno {
			upisi(cm, izdano.Add(-s.prije[i]))
		}
		letve := []PregledLetve{{Letva: "potok-dole", Sada: map[string]float64{"vodostaj": 94, "protok": 12}}}
		h.sadaMjerenjem(context.Background(), h.postaje(context.Background()), letve, izdano)
		l := letve[0]
		_, imaQ := l.Sada["protok"]
		if l.Sada["vodostaj"] != s.sada || (l.Izracunato != nil) != s.izracunato || imaQ != s.protok {
			t.Errorf("%s: sada %v, izračunato %v", s.opis, l.Sada, l.Izracunato)
		}
		if g := izmjerenoKad(l, izdano); g != s.izmjereno {
			t.Errorf("%s: %q, želim %q", s.opis, g, s.izmjereno)
		}
		if g := izracunatoZa(l, izdano); g != s.natpisRc {
			t.Errorf("%s: %q, želim %q", s.opis, g, s.natpisRc)
		}
		if g, zelim := bezMjerenjaNatpis(l), map[bool]string{true: "izračunato, " + s.bez}[s.bez != ""]; l.BezMjerenja != s.bez || g != zelim {
			t.Errorf("%s: bez mjerenja %q, natpis %q", s.opis, l.BezMjerenja, g)
		}
		if s.izracunato && l.Izracunato["protok"] != 12 {
			t.Errorf("%s: izračunati protok %v", s.opis, l.Izracunato)
		}
	}
}

// Izvoz u retku „Sada” kaže kojim letvama je ondje zadnje mjerenje.
func TestNapomenaSada(t *testing.T) {
	if s := napomenaSada([]LetvaPrognoze{{Naziv: "Donji Potok"}}); s != "" {
		t.Errorf("sve izmjereno: %q", s)
	}
	s := napomenaSada([]LetvaPrognoze{{Naziv: "Donji Potok", SadaIzmjereno: "izmjereno u 06:00", SadaIzracunato: "izračunato za 07:00: 94 cm"},
		{Naziv: "Gornji Potok", SadaIzmjereno: "izmjereno u 05:00"}})
	want := "\nU satu izdanja nisu izmjerene sve letve, pa je u retku „Sada” zadnje mjerenje. " +
		"Donji Potok: izmjereno u 06:00 (izračunato za 07:00: 94 cm); Gornji Potok: izmjereno u 05:00."
	if s != want {
		t.Errorf("%q", s)
	}
}

// Kartica letve bez mjerenja ispod broja kaže da je izračunat i zašto;
// izmjerena letva taj natpis nema.
func TestKarticaSadaBezMjerenja(t *testing.T) {
	izdano := time.Date(2026, 9, 23, 5, 0, 0, 0, time.UTC)
	opisane := []LetvaPrognoze{{Naziv: "Izmišljena Greda", SadaCm: "215"}, {Naziv: "Izmjerena", SadaCm: "94"}}
	opisiSada(opisane, []PregledLetve{{BezMjerenja: BezMjerenjaKvar}, {}}, izdano)
	if opisane[0].SadaBezMjerenja != "izračunato, mjerni uređaj je u kvaru" || opisane[1].SadaBezMjerenja != "" {
		t.Fatalf("natpisi %q, %q", opisane[0].SadaBezMjerenja, opisane[1].SadaBezMjerenja)
	}
	html := stdhtml.UnescapeString(iscrtaj(t, "prognoze.html", PrognozePageData{
		CurrentUser: &models.User{FullName: "P"}, ActiveNav: "prognoze", Izdano: "23.9.2026. u 07:00",
		Tablice: []TablicaPrognoza{{Naslov: "Potok", Letve: opisane}}}))
	if strings.Count(html, "izračunato, mjerni uređaj je u kvaru") != 1 {
		t.Error("kartica ne kaže da je broj izračunat")
	}
}
