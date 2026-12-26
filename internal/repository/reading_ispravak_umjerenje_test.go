package repository

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Letva s umjerenjem mjernog uređaja (Station.Umjeri): vrijednost uređaja se
// prije usporedbe s upisanim i s ručnim vodostajem preračuna na letvu, isto
// kao pri preuzimanju. Letve i brojke su izmišljene.

// umjeri upisuje letvi umjerenje: uređaj = odsjecak + nagib · letva.
func (o *okolinaCekanja) umjeri(st *models.Station, odsjecak, nagib float64) {
	o.t.Helper()
	st.UmjerenjeOdsjecak, st.UmjerenjeNagib = &odsjecak, &nagib
	if err := NewStationRepository(o.readings.db, o.readings.rec).UpdateStation(o.ctx, st); err != nil {
		o.t.Fatal(err)
	}
}

// umjereno upisuje preuzeto očitanje kako ga upiše preuzimanje: vodostaj je
// vrijednost uređaja preračunata na letvu i ispravljena za ispravak, a uz
// njega stoji broj koji je uređaj poslao.
func (o *okolinaCekanja) umjereno(st *models.Station, kad time.Time, uredjaj, ispravak int) {
	o.t.Helper()
	cm := st.Umjeri(uredjaj) + ispravak
	if _, err := o.sp.Upisi(o.ctx, []models.Reading{{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: kad, LevelCm: &cm,
		SirovoCm: &uredjaj, Source: models.ReadingSourceImport, Origin: "vodostaji.voda.hr"}}); err != nil {
		o.t.Fatal(err)
	}
}

func TestStanjeIspravkaUzUmjerenje(t *testing.T) {
	sada := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	prije := func(h int) time.Time { return sada.Add(-time.Duration(h) * time.Hour) }
	for _, s := range []struct {
		ime             string
		odsjecak, nagib float64
		uredjaj         [2]int // što uređaj pošalje uz ručno i sat poslije
		ispravak        int    // ispravak po ručnom koji već vrijedi
		rucno           int    // odstupanje ručnog od vrijednosti uređaja na letvi
		ceka            models.StanjeCekanja
	}{
		{"uređaj za centimetar pokaže pola", 0, 0.5, [2]int{100, 120}, 0, 0, ""},
		{"uređaj pokazuje 220 cm više", 220, 1, [2]int{520, 540}, 0, 2, ""},
		{"uređaj pokazuje 220 cm manje", -220, 1, [2]int{180, 200}, 0, -3, ""},
		{"odsječak i nagib", 310, 0.8, [2]int{710, 726}, 0, 0, ""},
		{"ispravak koji ručno potvrđuje", 220, 1, [2]int{520, 540}, 20, 22, ""},
		{"ispravak uz nagib", 0, 0.5, [2]int{100, 160}, -18, -20, ""},
		{"nova razlika čeka drugo ručno", 220, 1, [2]int{520, 540}, 0, 40, models.CekaDrugoRucno},
		{"prevelika razlika je kvar", 220, 1, [2]int{520, 540}, 0, -220, models.RazlikaVecaOd150},
	} {
		t.Run(s.ime, func(t *testing.T) {
			o, zatvori := novaOkolinaCekanja(t)
			defer zatvori()
			o.umjeri(o.jezero, s.odsjecak, s.nagib)
			o.umjereno(o.jezero, prije(3), s.uredjaj[0], s.ispravak)
			o.umjereno(o.jezero, prije(2), s.uredjaj[1], s.ispravak)
			naLetvi := o.jezero.Umjeri(s.uredjaj[0])
			o.rucno(o.jezero, prije(3), naLetvi+s.rucno)

			got, err := o.readings.StanjeIspravka(o.ctx, o.jezero.ID.String(), sada)
			if err != nil || got.PomakCm != s.ispravak || !got.ImaRucno || got.SirovoCm != naLetvi {
				t.Errorf("stanje %+v (%v), želim ispravak %d i uređaj na letvi %d", got, err, s.ispravak, naLetvi)
			}
			if c := got.Cekanje(); c.Stanje != s.ceka {
				t.Errorf("čekanje %+v, želim %q", c, s.ceka)
			}
			ispravci, err := o.readings.IspravciTelemetrije(o.ctx)
			if err != nil || ispravci[o.jezero.ID.String()] != s.ispravak || len(ispravci) > 1 {
				t.Errorf("ispravci %v (%v), želim %d", ispravci, err, s.ispravak)
			}
		})
	}
}

// Očitanje preuzeto prije nego što je umjerenje upisano nema vrijednosti
// uređaja, a vodostaj mu je broj koji je uređaj poslao: preračuna se i on.
func TestStanjeIspravkaPrijeUmjerenja(t *testing.T) {
	o, zatvori := novaOkolinaCekanja(t)
	defer zatvori()
	sada := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	o.preuzeto(o.jezero, 0, sada.Add(-3*time.Hour), sada.Add(-2*time.Hour)) // 270 cm, bez vrijednosti uređaja
	o.umjeri(o.jezero, 200, 0.5)                                            // 270 cm uređaja je 140 cm na letvi
	o.rucno(o.jezero, sada.Add(-3*time.Hour), 141)
	got, err := o.readings.StanjeIspravka(o.ctx, o.jezero.ID.String(), sada)
	if err != nil || got.PomakCm != 0 || got.SirovoCm != 140 || got.Cekanje().Ceka() {
		t.Errorf("stanje %+v (%v)", got, err)
	}
}

// Prognoza ne uzima uređaj ni prije ručnog koje se s njim ne slaže. Ranije
// ručno koje se s umjerenim uređajem slaže prekida taj niz.
func TestRucnaZaredomUzUmjerenje(t *testing.T) {
	o, zatvori := novaOkolinaCekanja(t)
	defer zatvori()
	sada := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	prije := func(h int) time.Time { return sada.Add(-time.Duration(h) * time.Hour) }
	o.umjeri(o.jezero, 0, 0.5)
	for h := 60; h > 0; h-- {
		o.umjereno(o.jezero, prije(h), 100+h%7, 0)
	}
	naLetvi := func(h int) int { return o.jezero.Umjeri(100 + h%7) }
	o.rucno(o.jezero, prije(50), naLetvi(50)+1)
	o.rucno(o.jezero, prije(40), naLetvi(40)-2)
	o.rucno(o.jezero, prije(30), naLetvi(30)+60)
	o.rucno(o.jezero, prije(20), naLetvi(20)+30)
	c, err := o.readings.CekanjeRucnogZaPrognozu(o.ctx, o.jezero.Code, sada)
	if err != nil || !c.Od.Equal(prije(20)) || !c.NeSlazuSeOd.Equal(prije(30)) {
		t.Errorf("čekanje %+v (%v), želim od %v, a ne slažu se od %v", c, err, prije(20), prije(30))
	}
}

// Umjerenje koje se ne da pročitati je greška, a ne letva bez umjerenja.
func TestStanjeIspravkaUmjerenjeSeNeDaProcitati(t *testing.T) {
	o, zatvori := novaOkolinaCekanja(t)
	defer zatvori()
	sada := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	o.umjereno(o.jezero, sada.Add(-2*time.Hour), 100, 0)
	if u, err := o.readings.umjerenjeLetve(o.ctx, uuid.NewString()); err != nil || u.Ima() {
		t.Errorf("letva koje nema: %+v, %v", u, err)
	}
	if _, err := o.readings.db.Exec(`UPDATE stations SET umjerenje_odsjecak = 'nije broj' WHERE id = ?`, o.jezero.ID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := o.readings.StanjeIspravka(o.ctx, o.jezero.ID.String(), sada); err == nil {
		t.Error("stanje ispravka: bez greške")
	}
	if _, err := o.readings.neSlazuSeOd(o.ctx, o.jezero.ID.String(), sada); err == nil {
		t.Error("ranija ručna: bez greške")
	}
	if _, err := o.readings.IspravciTelemetrije(o.ctx); err == nil {
		t.Error("ispravci svih letava: bez greške")
	}
}

// Vrijednost uređaja uz ranije ručno koja se ne da pročitati je greška.
func TestRanijeRucnoUredjajSeNeDaProcitati(t *testing.T) {
	o, zatvori := novaOkolinaCekanja(t)
	defer zatvori()
	sada := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	o.umjereno(o.jezero, sada.Add(-5*time.Hour), 100, 0)
	o.umjereno(o.jezero, sada.Add(-3*time.Hour), 100, 0)
	o.rucno(o.jezero, sada.Add(-4*time.Hour), 130)
	if kad, err := o.readings.neSlazuSeOd(o.ctx, o.jezero.ID.String(), sada); err != nil || !kad.Equal(sada.Add(-4*time.Hour)) {
		t.Fatalf("ručna koja se ne slažu od %v, %v", kad, err)
	}
	if _, err := o.readings.db.Exec(`UPDATE readings SET sirovo_cm = 100.5 WHERE measured_at = ?`, sada.Add(-5*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := o.readings.neSlazuSeOd(o.ctx, o.jezero.ID.String(), sada); err == nil {
		t.Error("bez greške")
	}
}
