package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Stranica i alati prognoze „sada” slažu kroz sadaIzdanja, s trenutkom kad
// je izdanje nastalo. Srednja je bila u kvaru do prije četiri sata, a zatim
// je javljala dobra očitanja. Kad su ta stigla prije nastanka izdanja,
// broj lanca je izračunat od njih. Kad su stigla poslije, lanac je krenuo
// od kvara. Bez poziva stranica u „sada” pokaže broj lanca, a alat nema
// izračunatog broja. Uz poziv bez trenutka nastanka obje strane vide i
// očitanja koja lanac nije vidio. Brojevi su izmišljeni.
func TestStranicaIAlatiSlazuSadaIzdanja(t *testing.T) {
	izdano := time.Now().UTC().Truncate(time.Hour)
	if time.Since(izdano) < 31*time.Minute {
		izdano = izdano.Add(-time.Hour)
	}
	for _, s := range []struct {
		ime     string
		poslije bool
		polazi  string
	}{
		{"stiglo na vrijeme", false, ""},
		{"stiglo poslije nastanka", true, "mjerni uređaj je u kvaru"},
	} {
		r := novaRijekaSKvarom(t)
		r.satno("srednja", izdano.Add(-20*24*time.Hour), izdano.Add(-time.Hour), func(kad time.Time) int {
			if h := kad.Sub(izdano) / time.Hour; h >= -6 && h <= -4 {
				return 250
			}
			return 120
		})
		r.satno("gornja", izdano.Add(-20*24*time.Hour), izdano, mirno(60))
		r.satno("donja", izdano.Add(-20*24*time.Hour), izdano, mirno(80))
		if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
			VALUES ('o1', 'srednja', ?, ?, 'plovak zapeo', 'Ana Anić', ?, ?)`,
			izdano.Add(-6*time.Hour), izdano.Add(-4*time.Hour), izdano, izdano); err != nil {
			t.Fatal(err)
		}
		nastalo := time.Now().Add(time.Minute)
		if s.poslije {
			kasnije := nastalo.Add(time.Minute).UTC()
			if _, err := r.baza.Exec(`UPDATE readings SET created_at = ?, updated_at = ? WHERE measured_at >= ? AND station_id = ?`,
				kasnije, kasnije, izdano.Add(-3*time.Hour), r.postaje["srednja"].ID.String()); err != nil {
				t.Fatal(err)
			}
		}
		c := izdanjeLancaOd(t, izdano, nastalo, 250)
		r.h.citac = func() *CitacPrognoza { return c }
		r.h.stations = service.NewStationService(repository.NewStationRepository(r.baza, nil), nil, nil)

		var nadjena bool
		for _, l := range r.h.podaci(httptest.NewRequest(http.MethodGet, "/prognoze", nil), "").Letve {
			if l.Kod != "srednja" {
				continue
			}
			nadjena = true
			if l.SadaCm != "120" || l.SadaPolaziOdKvara != s.polazi || (l.SadaIzracunato == "") {
				t.Errorf("%s, stranica: sada %q, izračunato %q, polazi od kvara %q", s.ime, l.SadaCm, l.SadaIzracunato, l.SadaPolaziOdKvara)
			}
		}
		if !nadjena {
			t.Fatalf("%s: na stranici nema letve srednja", s.ime)
		}

		srv := &Server{prognoze: c, prognozeH: r.h}
		iz, err := srv.PrognozePomocnika().Izdanje(context.Background(), "srednja", time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if iz.SadaCm == nil || *iz.SadaCm != 120 || iz.SadaRacun == nil || *iz.SadaRacun != 250 || iz.RacunIzKvara != s.polazi {
			t.Errorf("%s, alat: sada %s, izračunato %s, polazi od kvara %q", s.ime, brojIliCrtica(iz.SadaCm), brojIliCrtica(iz.SadaRacun), iz.RacunIzKvara)
		}
	}
}

// izdanjeLancaOd je izdanje izdano u bazi prognoza s lancem gornja →
// srednja → donja, koje je nastalo u trenutku nastalo. Srednja u svim
// satima ima vrijednost srednja, a ostale stoje mirno.
func izdanjeLancaOd(t *testing.T, izdano, nastalo time.Time, srednja float64) *CitacPrognoza {
	t.Helper()
	put := filepath.Join(t.TempDir(), "prognoze.db")
	b, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	karika := func(letva, ulaz string) prognoza.Pojas {
		return prognoza.Pojas{Letva: letva, Velicina: "vodostaj", Od: -1000, Do: 3000, Rasap: 3,
			Ulazi: []prognoza.Ulaz{{Letva: ulaz, Velicina: "vodostaj", PomakH: 3, Sirina: 1, Nagib: 1}}}
	}
	if err := prognoza.Spremi(b, []prognoza.Pojas{karika("donja", "srednja"), karika("srednja", "gornja")}, "proba"); err != nil {
		t.Fatal(err)
	}
	h := izdano.Unix() / 3600
	var iz []prognoza.Izdana
	for letva, v := range map[string]float64{"gornja": 60, "srednja": srednja, "donja": 80} {
		for s := int64(0); s <= 144; s++ {
			iz = append(iz, prognoza.Izdana{Letva: letva, Velicina: "vodostaj", Izdano: h, Ciljni: h + s, Vrijednost: v,
				Dolje: v, Gore: v, Model: prognoza.ModelLanac})
		}
	}
	if err := prognoza.SpremiIzdane(b, iz); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Exec(`INSERT INTO izdanja (izdano, verzija, nastalo) VALUES (?, 1, ?)`, h, nastalo.Unix()); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// brojIliCrtica je vrijednost za poruku testa, crtica kad je nema
func brojIliCrtica(p *float64) string {
	if p == nil {
		return "—"
	}
	return fmt.Sprint(*p)
}
