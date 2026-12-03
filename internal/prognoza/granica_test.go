package prognoza

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/skok"
)

// sirovoSGranicom upisuje očitanja izmišljene letve (izvor UVOZ, sat rucni
// ručno) i čita ih kao prognoza uz gornju granicu letve od 800 cm (najviši
// zabilježeni 700 cm); vraća pročitane sate i ono što je izbačeno.
func sirovoSGranicom(t *testing.T, cm map[time.Time]int, rucni time.Time) (map[int64]sirovoOcitanje, []IzbaceniSkok) {
	t.Helper()
	return sirovoUzGranicu(t, cm, rucni, models.GranicaLetve{Cm: 700 + models.IznadNajvisegCm})
}

// sirovoUzGranicu je sirovoSGranicom uz zadanu granicu letve.
func sirovoUzGranicu(t *testing.T, cm map[time.Time]int, rucni time.Time, granica models.GranicaLetve) (map[int64]sirovoOcitanje, []IzbaceniSkok) {
	t.Helper()
	db := praznaOcitanjaRacuna(t)
	if _, err := db.Exec(`INSERT INTO stations VALUES ('l', 'letva')`); err != nil {
		t.Fatal(err)
	}
	od := time.Now()
	for kad, v := range cm {
		izvor := models.ReadingSourceImport
		if kad.Equal(rucni) {
			izvor = models.ReadingSourceManual
		}
		if _, err := db.Exec(`INSERT INTO readings (station_id, measured_at, level_cm, source) VALUES ('l', ?, ?, ?)`, kad, v, izvor); err != nil {
			t.Fatal(err)
		}
		if kad.Before(od) {
			od = kad
		}
	}
	o := &Osvjezivac{Ocitanja: db, Granica: func(_ context.Context, letva string) (models.GranicaLetve, bool) {
		return granica, letva == "letva"
	}}
	ctx := sBiljeznikomSkokova(context.Background())
	sirovo, err := o.ucitajSirovo(ctx, "letva", od)
	if err != nil {
		t.Fatal(err)
	}
	return sirovo, skokoviIzdanja(ctx)
}

// Očitanja uređaja u kvaru upisana prije granice letve ne ulaze u prognozu:
// ni ona iznad granice ni stepenice kojima je uređaj do njih došao. Ručno
// upisano očitanje ostaje, i kad je iznad granice. Napomena izdanja kaže
// zašto. Vrijednosti su izmišljene.
func TestKvarIznadGraniceLetveNeUlaziUPrognozu(t *testing.T) {
	zg := func(h int) time.Time { return time.Date(2026, 11, 3, h, 0, 0, 0, models.Zagreb) }
	sat := func(h int) int64 { return zg(h).Unix() / 3600 }
	sirovo, izbaceno := sirovoSGranicom(t, map[time.Time]int{zg(4): 60, zg(5): 62, zg(6): 190, zg(7): 520,
		zg(9): 1210, zg(10): 1340, zg(11): 1338, zg(12): 64, zg(13): 65}, time.Time{})
	if len(sirovo) != 4 || sirovo[sat(5)].cm.Int64 != 62 || sirovo[sat(12)].cm.Int64 != 64 {
		t.Errorf("sati %v", sirovo)
	}
	want := []IzbaceniSkok{
		{Letva: "letva", Sat: sat(6), Cm: 190, Prije: 62, Poslije: 520, UKvar: true},
		{Letva: "letva", Sat: sat(7), Cm: 520, Prije: 62, Poslije: 1210, UKvar: true},
		{Letva: "letva", Sat: sat(9), Cm: 1210, IznadNajviseg: true, Najvisi: 700},
		{Letva: "letva", Sat: sat(10), Cm: 1340, IznadNajviseg: true, Najvisi: 700},
		{Letva: "letva", Sat: sat(11), Cm: 1338, IznadNajviseg: true, Najvisi: 700},
	}
	if len(izbaceno) != len(want) {
		t.Fatalf("izbačeno %+v", izbaceno)
	}
	for i, w := range want {
		if g := izbaceno[i]; g.Sat != w.Sat || g.Cm != w.Cm || g.UKvar != w.UKvar || g.IznadNajviseg != w.IznadNajviseg || g.Najvisi != w.Najvisi || (w.UKvar && g.Prije != w.Prije) {
			t.Errorf("%d: %+v, želim %+v", i, g, w)
		}
	}
	opis := "prognoza ne uzima 190 cm iz 3. 11. u 06 h: odskočilo je od 62 cm, a iduća očitanja su iznad najvišeg zabilježenog vodostaja letve; " +
		"520 cm iz 3. 11. u 07 h: odskočilo je od 62 cm, a iduća očitanja su iznad najvišeg zabilježenog vodostaja letve; " +
		"3 očitanja od 3. 11. u 09 h do 3. 11. u 11 h: viša su od najvišeg zabilježenog vodostaja letve (700 cm) za više od 100 cm"
	if got := opisSkokova(izbaceno); got != opis {
		t.Errorf("napomena %q", got)
	}
	if got := opisSkokova(izbaceno[4:]); got != "prognoza ne uzima 1338 cm iz 3. 11. u 11 h: više je od najvišeg zabilježenog vodostaja letve (700 cm) za više od 100 cm" {
		t.Errorf("jedno: %q", got)
	}
	if got := opisSkoka(IzbaceniSkok{Sat: sat(6), Cm: 500, NakonRupe: true, UKvar: true}); got != "500 cm iz 3. 11. u 06 h: stiglo je nakon rupe u očitanjima, a iduća očitanja su iznad najvišeg zabilježenog vodostaja letve" {
		t.Errorf("nakon rupe: %q", got)
	}

	// ručno upisano iznad granice ostaje; uređaj iznad granice uz njega ne
	sirovo, izbaceno = sirovoSGranicom(t, map[time.Time]int{zg(4): 700, zg(5): 760, zg(6): 830, zg(7): 1340, zg(8): 790}, zg(6))
	if len(sirovo) != 4 || sirovo[sat(6)].cm.Int64 != 830 || len(izbaceno) != 1 || izbaceno[0].Sat != sat(7) || !izbaceno[0].IznadNajviseg {
		t.Errorf("uz ručno: sati %v, izbačeno %+v", sirovo, izbaceno)
	}
}

// Kad je granica letve odmjerena od najvišeg praga obrane, napomena izdanja
// kaže prag, a ne najviši zabilježeni vodostaj. Vrijednosti su izmišljene.
func TestGranicaOdPragaUNapomeniPrognoze(t *testing.T) {
	zg := func(h int) time.Time { return time.Date(2026, 11, 3, h, 0, 0, 0, models.Zagreb) }
	sirovo, izbaceno := sirovoUzGranicu(t, map[time.Time]int{zg(4): 60, zg(5): 62, zg(6): 190, zg(7): 1340, zg(8): 1338}, time.Time{},
		models.GranicaLetve{Cm: 700 + models.IznadNajvisegCm, OdPraga: true})
	if len(sirovo) != 2 || len(izbaceno) != 3 || !izbaceno[0].UKvar || !izbaceno[0].OdPraga || !izbaceno[1].IznadNajviseg || !izbaceno[1].OdPraga || izbaceno[1].Najvisi != 700 {
		t.Fatalf("sati %v, izbačeno %+v", sirovo, izbaceno)
	}
	opis := "prognoza ne uzima 190 cm iz 3. 11. u 06 h: odskočilo je od 62 cm, a iduća očitanja su iznad najvišeg praga obrane letve; " +
		"2 očitanja od 3. 11. u 07 h do 3. 11. u 08 h: viša su od najvišeg praga obrane letve (700 cm) za više od 100 cm"
	if got := opisSkokova(izbaceno); got != opis {
		t.Errorf("napomena %q", got)
	}
}

// Letva bez granice čita se kao i dosad: isti niz stane na novoj razini i
// ulazi u prognozu.
func TestBezGraniceLetvePrognozaCitaSve(t *testing.T) {
	zg := func(h int) time.Time { return time.Date(2026, 11, 3, h, 0, 0, 0, models.Zagreb) }
	sirovo, izbaceno := sirovoLetve(t, map[time.Time]int{zg(4): 60, zg(5): 62, zg(6): 190, zg(7): 520, zg(8): 1210, zg(9): 1340, zg(10): 1338, zg(11): 1339})
	if len(sirovo) != 8 || len(izbaceno) != 0 {
		t.Errorf("sati %d, izbačeno %+v", len(sirovo), izbaceno)
	}
	// točka je odbačena kao dio kvara samo kad su iduća očitanja prije prvog
	// prihvaćenog otišla iznad granice
	for _, x := range []struct {
		iza  []skok.Odluka
		want bool
	}{
		{[]skok.Odluka{skok.Odbaceno, skok.IznadGranice}, true},
		{[]skok.Odluka{skok.Prihvaceno, skok.IznadGranice}, false},
		{[]skok.Odluka{skok.Ceka}, false},
		{nil, false},
	} {
		if got := vodiIznadGranice(x.iza); got != x.want {
			t.Errorf("%v: %v", x.iza, got)
		}
	}
	o := &Osvjezivac{Granica: func(context.Context, string) (models.GranicaLetve, bool) { return models.GranicaLetve{}, false }}
	if g := o.granicaZa(context.Background(), "letva"); g != nil || g.Najvise() < 1e300 {
		t.Errorf("letva bez granice: %v", g)
	}
}
