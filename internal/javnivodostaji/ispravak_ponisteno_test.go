package javnivodostaji

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Letve i vodostaji u ovim testovima su izmišljeni.

// rucnoU je upisano ručno očitanje letve u satu h.
func (p *preuzimanjeUBazu) rucnoU(t *testing.T, h int) *models.Reading {
	t.Helper()
	var id string
	if err := p.baza.QueryRow(`SELECT id FROM readings WHERE station_id = ? AND source = ? AND measured_at = ?`,
		p.st.ID.String(), models.ReadingSourceManual, uSat(0, h)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	rd, err := p.ocitanja.Get(context.Background(), uuid.MustParse(id))
	if err != nil || rd == nil {
		t.Fatalf("ručno u satu %d: %v", h, err)
	}
	return rd
}

// ispravciPo su ispravci upisanih očitanja uređaja od sata od do sata do
// (bez njega), svaki jednom, redom kojim se pojavljuju.
func (p *preuzimanjeUBazu) ispravciPo(t *testing.T, od, do int) []int {
	t.Helper()
	return p.ispravciOsim(t, od, do, od-1)
}

// ispravciOsim su ispravciPo bez očitanja iz sata osim.
func (p *preuzimanjeUBazu) ispravciOsim(t *testing.T, od, do, osim int) []int {
	t.Helper()
	rows, err := p.baza.Query(`SELECT level_cm - COALESCE(sirovo_cm, level_cm) FROM readings
		WHERE station_id = ? AND source = ? AND measured_at >= ? AND measured_at < ? AND measured_at <> ? ORDER BY measured_at`,
		p.st.ID.String(), models.ReadingSourceImport, uSat(0, od), uSat(0, do), uSat(0, osim))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var pomak int
		if err := rows.Scan(&pomak); err != nil {
			t.Fatal(err)
		}
		out = append(out, pomak)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return slices.Compact(out)
}

// Uređaj stalno pokazuje 355. Kad ručno očitanje koje je potvrdilo ispravak
// više ne vrijedi, ispravak se skida i s već upisanih očitanja i s novih, i
// kad u rasponu nema nijednog drugog. Isto kad je pogrešno očitanje
// ispravak ukinulo: poslije njega se vraća. Drugi put se ne mijenja ništa.
func TestPonistenoRucnoSkidaIspravak(t *testing.T) {
	const krug = 60
	ctx := context.Background()
	obrisi := func(h ...int) func(*testing.T, *preuzimanjeUBazu) {
		return func(t *testing.T, p *preuzimanjeUBazu) {
			for _, h := range h {
				if err := p.ocitanja.Delete(ctx, p.rucnoU(t, h).ID); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	promijeni := func(h int, sto func(*models.Reading)) func(*testing.T, *preuzimanjeUBazu) {
		return func(t *testing.T, p *preuzimanjeUBazu) {
			rd := p.rucnoU(t, h)
			sto(rd)
			if err := p.ocitanja.Update(ctx, rd); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, s := range []struct {
		ime     string
		rucna   map[int]int
		pocni   int // ispravak s kojim su očitanja upisana prije ručnih
		prije   []int
		sto     func(*testing.T, *preuzimanjeUBazu)
		poslije int
	}{
		{"obrisano drugo", map[int]int{12: 312, 36: 313}, 0, []int{0, -42}, obrisi(36), 0},
		{"obrisana oba", map[int]int{12: 312, 36: 313}, 0, []int{0, -42}, obrisi(12, 36), 0},
		{"drugo ispravljeno na točno", map[int]int{12: 312, 36: 313}, 0, []int{0, -42},
			promijeni(36, func(r *models.Reading) { r.LevelCm = intPtr(354) }), 0},
		{"drugo je samo procjena", map[int]int{12: 312, 36: 313}, 0, []int{0, -42},
			promijeni(36, func(r *models.Reading) { r.VrstaBiljeske = models.BiljeskaProcjena }), 0},
		{"jedino ostalo bez vodostaja", map[int]int{36: 354}, -42, []int{-42, 0},
			promijeni(36, func(r *models.Reading) { r.LevelCm, r.TempC = nil, floatPtr(4) }), -42},
		{"obrisano ono koje je ispravak ukinulo", map[int]int{36: 354}, -42, []int{-42, 0}, obrisi(36), -42},
		{"obrisana tipkarska greška", map[int]int{36: 200}, -42, []int{-42}, obrisi(36), -42},
	} {
		t.Run(s.ime, func(t *testing.T) {
			p := novoPreuzimanjeUBazu(t)
			p.upisiUredjaj(t, 0, krug, stalno(355), stalno(s.pocni))
			for h, cm := range s.rucna {
				p.upisiRucno(t, h, cm)
			}
			if got := p.ispravakNovih(t, krug, 355); got != s.prije[len(s.prije)-1] {
				t.Fatalf("prije: ispravak %d, želim %d", got, s.prije[len(s.prije)-1])
			}
			if got := p.ispravciPo(t, 0, krug); !slices.Equal(got, s.prije) {
				t.Fatalf("prije: upisani ispravci %v, želim %v", got, s.prije)
			}
			s.sto(t, p)
			for range 2 {
				if got := p.ispravakNovih(t, krug, 355); got != s.poslije {
					t.Errorf("poslije: ispravak %d, želim %d", got, s.poslije)
				}
				if got := p.ispravciPo(t, 0, krug); !slices.Equal(got, []int{s.poslije}) {
					t.Errorf("poslije: upisani ispravci %v, želim samo %d", got, s.poslije)
				}
				if _, err := p.baza.Exec(`CREATE TRIGGER IF NOT EXISTS nista BEFORE UPDATE ON readings BEGIN SELECT RAISE(ABORT, 'drugi put'); END`); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// Uređaj je u kvaru od 24. do 48. sata, a dva ručna iz tog vremena dala su
// ispravak −100 prije nego što se za kvar znalo. Kad kvar označi operater,
// ispravak se skida s očitanja poslije kvara, a ona iz kvara ostaju kakva
// jesu. Kvar koji je prepoznao samo program drugo računalo možda ne vidi,
// pa se tada već upisano ne dira, da ga računala ne vraćaju jedno drugome.
func TestIspravakIzKvaraSkidaSeOznakom(t *testing.T) {
	const krug = 72
	novo := func(t *testing.T) *preuzimanjeUBazu {
		p := novoPreuzimanjeUBazu(t)
		p.upisiUredjaj(t, 0, krug, stalno(355), func(h int) int {
			if h > 40 {
				return -100
			}
			return 0
		})
		p.upisiRucno(t, 30, 255)
		p.upisiRucno(t, 40, 255)
		return p
	}
	p := novo(t)
	do := uSat(0, 48)
	oznaka := &models.KvarUredjaja{Letva: p.st.Code, Od: uSat(0, 24), Do: &do, Oznacio: "Probni Dežurni"}
	if err := repository.NewKvarUredjajaRepository(p.baza, ledger.New(p.baza, "cvor-p")).Oznaci(context.Background(), oznaka, uSat(0, krug)); err != nil {
		t.Fatal(err)
	}
	if got := p.ispravakNovih(t, krug, 355); got != 0 {
		t.Errorf("uz oznaku: ispravak %d, želim 0", got)
	}
	if u, poslije := p.ispravciPo(t, 0, 48), p.ispravciPo(t, 50, krug); !slices.Equal(u, []int{0, -100}) || !slices.Equal(poslije, []int{0}) {
		t.Errorf("uz oznaku: do kraja kvara %v, poslije %v", u, poslije)
	}

	p = novo(t)
	p.u.Kvarovi = func(context.Context, string, time.Time, time.Time) (models.RazdobljaKvara, error) {
		return kvarOd(24, 48), nil
	}
	if got := p.ispravakNovih(t, krug, 355); got != 0 {
		t.Errorf("prepoznat kvar: ispravak %d, želim 0", got)
	}
	if poslije := p.ispravciPo(t, 50, krug); !slices.Equal(poslije, []int{-100}) {
		t.Errorf("prepoznat kvar: poslije %v, želim netaknuto", poslije)
	}
}

// Vodostaj koji je čovjek upisao umjesto krivog s izvora ostaje kakav jest i
// kad se očitanja oko njega usklađuju s ispravkom.
func TestUskladjivanjeNeDiraIspravljenoRukom(t *testing.T) {
	const krug = 60
	ctx := context.Background()
	p := novoPreuzimanjeUBazu(t)
	p.upisiUredjaj(t, 0, krug, stalno(355), stalno(0))
	var id string
	if err := p.baza.QueryRow(`SELECT id FROM readings WHERE station_id = ? AND measured_at = ?`, p.st.ID.String(), uSat(0, 50)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	nova := 314.0
	if err := p.ocitanja.IspraviPreuzeta(ctx, repository.IspravakOcitanja{Radnja: repository.RadnjaZamijeni},
		[]repository.StavkaIspravka{{ID: id, Letva: p.st.Code, Kad: uSat(0, 50), Stara: 355, Nova: &nova}}, "proba", uSat(0, krug)); err != nil {
		t.Fatal(err)
	}
	p.upisiRucno(t, 12, 312)
	p.upisiRucno(t, 36, 313)
	if got := p.ispravakNovih(t, krug, 355); got != -42 {
		t.Fatalf("ispravak %d, želim -42", got)
	}
	if n := p.broj(t, `SELECT level_cm FROM readings WHERE id = ?`, id); n != 314 {
		t.Errorf("rukom ispravljen vodostaj je %d, želim 314", n)
	}
	if got := p.ispravciPo(t, 51, krug); !slices.Equal(got, []int{-42}) {
		t.Errorf("ostala očitanja: %v", got)
	}
}

// Umjerenje upisano poslije očitanja ne mijenja ona koja su upisana bez
// vrijednosti uređaja, dok im ručno očitanje ne da ispravak.
func TestUskladjenoBezVrijednostiUredjaja(t *testing.T) {
	umjeri := func(cm int) int { return cm - 100 }
	if i, ima := uskladjeno(preuzeto(0, 1, 600, 600), 0, umjeri); ima {
		t.Errorf("bez ispravka: %+v", i)
	}
	if i, ima := uskladjeno(preuzeto(0, 1, 600, 600), -20, umjeri); !ima || i.LevelCm != 480 || i.SirovoCm == nil || *i.SirovoCm != 600 {
		t.Errorf("s ispravkom: %+v %v", i, ima)
	}
}

// Usklađuje se od prvog ručnog iza zadnjeg ručnog prije raspona, i kad ono
// više ne vrijedi: što je bilo prije njega, plan ne zna.
func TestPrvoRucno(t *testing.T) {
	ponisteno := func(dan int) models.UpisanoOcitanje {
		return models.UpisanoOcitanje{Kad: uSat(dan, 0), Rucno: true, Ponisteno: true}
	}
	ranije, uRasponu := rucno(2, 312), rucno(5, 313)
	upisana := []models.UpisanoOcitanje{ponisteno(1), ranije, preuzeto(3, 0, 355, 355), uRasponu, ponisteno(4)}
	if od := prvoRucno(upisana, []models.UpisanoOcitanje{ranije}); !od.Equal(uSat(4, 0)) {
		t.Errorf("uz ranije ručno: %v", od)
	}
	if od := prvoRucno(upisana, nil); !od.Equal(uSat(1, 0)) {
		t.Errorf("bez ranijeg: %v", od)
	}
	if od := prvoRucno(upisana[2:3], nil); !od.IsZero() {
		t.Errorf("bez ručnih: %v", od)
	}
}
