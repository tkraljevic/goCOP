package web

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
)

// oznaciKvarSrednje stavlja ručnu oznaku kvara na Srednju od trenutka od,
// bez kraja.
func (r *rijekaSKvarom) oznaciKvarSrednje(od time.Time) {
	r.t.Helper()
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', 'srednja', ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, od.UTC(), od.UTC(), od.UTC()); err != nil {
		r.t.Fatal(err)
	}
}

// Mjerni uređaj pod oznakom kvara i ručno očitanje javljaju isti puni sat.
// U izdanja.csv kao izmjereno stoji ručno, kojim god redom su upisani: sito
// i izmjereno po satu gledaju ih istim redom. Brojevi su izmišljeni.
func TestIzdanjaRucnoIUredjajUIstomTrenutku(t *testing.T) {
	for _, rucnoPrvo := range []bool{true, false} {
		r := novaRijekaSKvarom(t)
		izdano := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
		sat := func(h int) time.Time { return izdano.Add(time.Duration(h) * time.Hour) }
		r.oznaciKvarSrednje(sat(3).Add(-30 * time.Minute))
		r.satno("gornja", sat(-24), sat(10), mirno(60))
		r.satno("srednja", sat(-24), sat(2), mirno(120))
		if rucnoPrvo {
			r.rucnoNaSrednju(sat(4), 125)
			time.Sleep(2 * time.Millisecond) // uređaj upisan poslije
		}
		r.satno("srednja", sat(3), sat(10), mirno(900))
		if !rucnoPrvo {
			time.Sleep(2 * time.Millisecond)
			r.rucnoNaSrednju(sat(4), 125)
		}
		if iz := izvozSrednje(t, r, izdano); iz["vodostaj"]["4"] != "125" || iz["vodostaj"]["5"] != "" {
			t.Errorf("ručno prvo %v: izmjereno %v, želim 125 u 4. satu i ništa poslije", rucnoPrvo, iz["vodostaj"])
		}
	}
}

// Mjerni uređaj cijeli dan javlja svakih deset minuta pod oznakom kvara, a
// ručno u 7:00 upisano je prije dojave uređaja iz 7:00. Vrijednost dana za
// nulu uzdužnog profila je ručno očitanje: uređaj iz sata koji sito vodi kao
// ručni ne ulazi. Brojevi su izmišljeni.
func TestNulaProfilaBezUredjajaIzRucnogSata(t *testing.T) {
	r := novaRijekaSKvarom(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	jucer := dan.AddDate(0, 0, -1)
	r.oznaciKvarSrednje(jucer.Add(-time.Hour))
	r.satno("gornja", dan.Add(-90*time.Hour), dan, mirno(60))
	r.satno("srednja", dan.Add(-90*time.Hour), jucer.Add(-2*time.Hour), mirno(120))
	r.rucnoNaSrednju(jucer.Add(7*time.Hour), 125)
	for kad := jucer; kad.Before(dan); kad = kad.Add(10 * time.Minute) {
		r.upisi("srednja", kad, 900, models.ReadingSourceImport)
	}
	niz, err := r.h.satniNizLetve(context.Background(), r.postaje, "srednja", dan)
	if err != nil {
		t.Fatal(err)
	}
	var dana []float64
	for s, v := range niz {
		if s*3600 >= jucer.Unix() {
			dana = append(dana, v)
		}
	}
	if len(dana) != 1 || dana[0] != 125 {
		t.Errorf("sati dana za nulu profila %v, želim samo ručno 125", dana)
	}
}

// Mjerni uređaj i ručno očitanje javljaju isti trenutak. Uređaj pod oznakom
// kvara nije najviši vodostaj, kojim god redom su upisani. Kad je ručno
// upisano prvo, sito sat vodi kao ručni i o uređaju ne sudi: uređaj tada ne
// ulazi, ali se ne broji ni kao kvar, pa se ni zdrav ne broji. Brojevi su
// izmišljeni.
func TestKrajnostiBezUredjajaIzRucnogSata(t *testing.T) {
	for _, s := range []struct {
		kvar      bool
		rucnoPrvo bool
		najvisi   int
		kvarova   int
	}{
		{true, true, 125, 0},
		{true, false, 125, 1},
		{false, true, 125, 0}, // zdrav uređaj iz ručnog sata ne ulazi i ne broji se
		{false, false, 126, 0},
	} {
		r := novaRijekaSKvarom(t)
		kraj := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
		uredjaj := 126
		if s.kvar {
			r.oznaciKvarSrednje(kraj.Add(-30 * time.Minute))
			uredjaj = 900
		}
		r.satno("gornja", kraj.Add(-47*time.Hour), kraj, mirno(60))
		r.satno("srednja", kraj.Add(-47*time.Hour), kraj.Add(-time.Hour), mirno(120))
		if s.rucnoPrvo {
			r.rucnoNaSrednju(kraj, 125)
		}
		r.upisi("srednja", kraj, uredjaj, models.ReadingSourceImport)
		if !s.rucnoPrvo {
			r.rucnoNaSrednju(kraj, 125)
		}
		rs := r.h.readings
		rs.SetSitoKrajnosti(sitoKrajnosti(func() SitoOcitanja { return r.sito }))
		k, n, _, _, err := rs.KrajnostiBezKvara(context.Background(), r.postaje["srednja"].ID.String())
		if err != nil || len(k) == 0 || k[0].LevelCm != s.najvisi || n != s.kvarova {
			t.Errorf("kvar %v, ručno prvo %v: najviši %+v, izostavljeno %d, %v; želim %d i %d", s.kvar, s.rucnoPrvo, k, n, err, s.najvisi, s.kvarova)
		}
	}
}

// Ručno očitanje upisano je na drugom računalu prije dojave uređaja iz
// istog punog sata, a ovdje je stiglo razmjenom poslije nje. „Sada” i graf
// pokazuju isto, jer i sito stranice čita očitanja redom upisa. Brojevi su
// izmišljeni.
func TestSadaIGrafKadRucnoStigneRazmjenom(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	jedanaest := dan.Add(11 * time.Hour)
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	r.satno("gornja", dan.Add(-70*time.Hour), jedanaest, mirno(60))
	r.satno("srednja", dan.Add(-70*time.Hour), jedanaest, mirno(120))
	r.rucnoNaSrednju(jedanaest, 131)
	if _, err := r.baza.Exec(`UPDATE readings SET created_at = ? WHERE level_cm = 131`, dan.UTC()); err != nil {
		t.Fatal(err)
	}
	letve := []PregledLetve{{Letva: "srednja", Sada: map[string]float64{"vodostaj": 999}}}
	r.h.sadaMjerenjem(ctx, r.postaje, letve, jedanaest, time.Time{})
	m, _, _, err := r.h.mjerenoSatno(ctx, r.postaje["srednja"], jedanaest, 3)
	if err != nil {
		t.Fatal(err)
	}
	if letve[0].Sada["vodostaj"] != 131 || m[0] != 131 {
		t.Errorf("sada %v, graf %v, želim ručno 131", letve[0].Sada["vodostaj"], m[0])
	}
}

// Oznaku točke dobije samo vrijednost bez susjeda s obje strane: vrijednost
// koja ima susjeda lijevo ili desno ima crtu.
func TestOznakaTockeSamoBezSusjeda(t *testing.T) {
	n := math.NaN()
	for _, s := range []struct {
		v     []float64
		zelim []int
	}{
		{[]float64{n, 125, n}, []int{1}},
		{[]float64{n, 125, 126, n}, nil}, // obje imaju susjeda
		{[]float64{125, 126, n, 127}, []int{3}},
		{[]float64{125, n, 126}, []int{0, 2}},
		{[]float64{n, n}, nil},
	} {
		if got := usamljene(s.v); !slices.Equal(got, s.zelim) {
			t.Errorf("%v: oznake %v, želim %v", s.v, got, s.zelim)
		}
	}
}
