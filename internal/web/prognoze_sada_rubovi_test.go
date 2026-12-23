package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Očitanje uređaja koje je sito izbacilo, a ne vidi u kvaru (ovdje iznad
// gornje granice letve), nema prednost pred ručnim iz istog sata ni kad je bliže punom satu
// i od ručnog se razlikuje manje od 150 cm. Brojevi su izmišljeni.
func TestPrednostUSatuBezIzbacenog(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	r.sito.SGranicom(func(context.Context, string) (models.GranicaLetve, bool) {
		return models.GranicaLetve{Cm: 400}, true
	})
	sat := time.Date(2026, 3, 10, 11, 0, 0, 0, time.UTC)
	r.satno("srednja", sat.Add(-10*time.Hour), sat.Add(2*time.Hour), func(kad time.Time) int {
		if kad.Equal(sat) {
			return 480
		}
		return 390
	})
	rucno := 420
	if err := r.ocitanja.Create(ctx, &models.Reading{StationID: r.postaje["srednja"].ID.String(), MeasuredAt: sat.Add(20 * time.Minute),
		LevelCm: &rucno, Source: models.ReadingSourceManual, Quality: models.PouzdaneKvalitete[0],
		VrstaBiljeske: models.PouzdaneVrsteRucnog[0]}); err != nil {
		t.Fatal(err)
	}
	sva, p, err := r.h.ocitanjaISito(ctx, r.postaje["srednja"], sat.Add(-SadaUnatrag), sat.Add(3*time.Hour))
	if err != nil || p == nil || !p.Izbaceno(sat) || p.UKvaru(sat) || p.Rucni(sat) {
		t.Fatalf("proba: sito %v; iznad granice izbačeno %v, u kvaru %v, ručni sat %v", err, p != nil && p.Izbaceno(sat), p != nil && p.UKvaru(sat), p != nil && p.Rucni(sat))
	}
	for _, rd := range prednostUSatuSRucnim(sva, p) {
		if satOcitanjaWeb(rd.MeasuredAt) == satOcitanjaWeb(sat) && rd.Source != models.ReadingSourceManual {
			t.Errorf("u satu ručnog ostaje uređaj %+v", rd)
		}
	}
}

// Uređaj gubi prednost tek kad se od ručnog razlikuje više od 150 cm.
func TestPredalekoOdRucnog(t *testing.T) {
	for cm, zelim := range map[int]bool{250: false, 251: true, -50: false, -51: true} {
		rd := models.Reading{LevelCm: &cm, Source: models.ReadingSourceImport}
		if g := predalekoOdRucnog(rd, []int{100}); g != zelim {
			t.Errorf("uređaj %d, ručno 100: predaleko %v", cm, g)
		}
	}
	cm := 900
	if predalekoOdRucnog(models.Reading{LevelCm: &cm, Source: models.ReadingSourceManual}, []int{100}) {
		t.Error("ručno nikad nije predaleko od ručnog")
	}
}

// Oblačić uz broj od kojeg prognoza polazi kaže da broj dolazi od očitanja
// uređaja, a ne da jest to očitanje: lanac ga je mogao i pomaknuti.
func TestOblacicPolaskaOdUredjaja(t *testing.T) {
	g := izracunatoOblacic(PregledLetve{PolaziOdKvara: BezMjerenjaKvar})
	if !strings.Contains(g, "dolazi od očitanja mjernog uređaja, a ono nije mjerenje vode") || strings.Contains(g, "to je očitanje") {
		t.Errorf("oblačić %q", g)
	}
}

// Polazak od kvara vidi se i kad uređaj kasni više od 12 sati: lanac letvu
// u sredini ispravlja i po starijem očitanju, pa se gleda sve što se za
// „sada” čita.
func TestLanacIzKvaraKadUredjajDugoKasni(t *testing.T) {
	red := redTablice{uredjaj: "kvar izbačen poslije izdanja"}
	for _, kasni := range []time.Duration{13 * time.Hour, 20 * time.Hour} {
		t.Run(kasni.String(), func(t *testing.T) {
			s := sloziTablicu(t, red, kasni, true)
			provjeriRedTablice(t, s, "zdravo", "kvar")
		})
	}
}

// Broj lanca jednako daleko od očitanja iz kvara i od mjerenja ne znači da
// lanac polazi od kvara.
func TestLanacIzKvaraJednakoDaleko(t *testing.T) {
	s := sloziTablicu(t, redTablice{uredjaj: "kvar izbačen poslije izdanja"}, 0, false)
	sva, p, err := s.r.h.ocitanjaISito(context.Background(), s.r.postaje["srednja"], s.izdano.Add(-SadaUnatrag), s.izdano.Add(30*time.Minute))
	if err != nil || p == nil {
		t.Fatalf("sito: %v", err)
	}
	if x := lanacIzKvara(sva, *p, 760, 120); x != nil {
		t.Errorf("lanac 760 cm, jednako daleko od 1400 i 120, polazi od %+v", x)
	}
	if x := lanacIzKvara(sva, *p, 761, 120); x == nil {
		t.Error("lanac 761 cm, bliže 1400 nego 120, ne polazi od kvara")
	}
}

// Uređaj koji čeka drugo ručno očitanje ima i u satu ručnog razlog „čeka
// ručno očitanje”, a ne „u kvaru”, i kad je očitan prije ručnog: sito
// čekanje računa od punog sata.
func TestRazlogCekanjaUSatuRucnog(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	sat := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	r.satno("srednja", sat.Add(-10*time.Hour), sat.Add(time.Hour), mirno(140))
	rucno := 100
	if err := r.ocitanja.Create(ctx, &models.Reading{StationID: r.postaje["srednja"].ID.String(), MeasuredAt: sat.Add(5 * time.Minute),
		LevelCm: &rucno, Source: models.ReadingSourceManual, Quality: models.PouzdaneKvalitete[0],
		VrstaBiljeske: models.PouzdaneVrsteRucnog[0]}); err != nil {
		t.Fatal(err)
	}
	do := sat.Add(time.Hour + 30*time.Minute)
	c := r.h.readings.StanjeIspravka(ctx, r.postaje["srednja"].ID.String(), do).Cekanje()
	if !c.Ceka() || c.Stanje != models.CekaDrugoRucno {
		t.Fatalf("proba: čekanje %+v", c)
	}
	cm := 140
	x := models.Reading{MeasuredAt: sat, LevelCm: &cm, Source: models.ReadingSourceImport}
	if g := r.h.razlogBezMjerenja(ctx, r.postaje["srednja"], []models.Reading{x}, do); g != BezMjerenjaCekaRucno {
		t.Errorf("razlog %q, želim %q (čekanje od %s)", g, BezMjerenjaCekaRucno, c.Od)
	}
}
