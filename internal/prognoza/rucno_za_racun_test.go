package prognoza

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"gocop/internal/models"
)

// redakOcitanja je jedno očitanje probne letve za račun. Brojevi su
// izmišljeni.
type redakOcitanja struct {
	sat, minuta             int
	cm, q                   any
	izvor, kvaliteta, vrsta string
	metoda, biljeskaProtoka string
}

// letvaSRucnim upiše letvu „proba” s očitanjima po satima od pocetak i
// vrati osvježivač nad njom.
func letvaSRucnim(t *testing.T, pocetak time.Time, redci ...redakOcitanja) (*Osvjezivac, func(int) int64) {
	t.Helper()
	db := praznaOcitanjaRacuna(t)
	if _, err := db.Exec(`INSERT INTO stations VALUES ('p', 'proba')`); err != nil {
		t.Fatal(err)
	}
	kad := func(h int) time.Time { return pocetak.Add(time.Duration(h) * time.Hour) }
	for _, r := range redci {
		if _, err := db.Exec(`INSERT INTO readings (station_id, measured_at, level_cm, flow_m3s, source,
			quality, vrsta_biljeske, flow_method, flow_note) VALUES ('p', ?, ?, ?, ?, ?, ?, ?, ?)`,
			kad(r.sat).Add(time.Duration(r.minuta)*time.Minute), r.cm, r.q, r.izvor, r.kvaliteta, r.vrsta, r.metoda, r.biljeskaProtoka); err != nil {
			t.Fatal(err)
		}
	}
	return &Osvjezivac{Ocitanja: db}, func(h int) int64 { return kad(h).Unix() / 3600 }
}

// Pokus iz revizije oznaka (19. 12. 2026.): ručna procjena od 400 cm bila je
// razina od koje se mjere skokovi, pa je iduće ispravno očitanje uređaja
// čekalo potvrdu i ispalo iz računa. Vodostaj uz procjenu ne smije u račun
// (models.RucnoZaRacun), pa uređaj ostaje.
func TestNepouzdanoRucnoNeIzbacujeAutomatsko(t *testing.T) {
	pocetak := time.Now().UTC().Truncate(time.Hour).Add(-11 * time.Hour)
	var redci []redakOcitanja
	for h := 0; h <= 9; h++ {
		redci = append(redci, redakOcitanja{sat: h, cm: 120, izvor: models.ReadingSourceAutomatic})
	}
	redci = append(redci,
		redakOcitanja{sat: 10, cm: 400, izvor: models.ReadingSourceManual, vrsta: models.BiljeskaProcjena},
		redakOcitanja{sat: 11, cm: 121, izvor: models.ReadingSourceAutomatic})
	o, sat := letvaSRucnim(t, pocetak, redci...)
	ctx := sBiljeznikomSkokova(context.Background())
	sirovo, err := o.ucitajSirovo(ctx, "proba", pocetak)
	if err != nil {
		t.Fatal(err)
	}
	if s, ima := sirovo[sat(10)]; ima {
		t.Errorf("procjena je u računu: %+v", s)
	}
	if s, ima := sirovo[sat(11)]; !ima || s.cm.Int64 != 121 {
		t.Errorf("očitanje uređaja iza procjene: %+v, %v; želim 121", s, ima)
	}
	if s := skokoviIzdanja(ctx); len(s) != 0 {
		t.Errorf("izbačeno %+v", s)
	}
}

// Bilješka uz vodostaj vrijedi samo za vodostaj: izmjereni protok uz
// nepouzdan vodostaj ulazi, ali samo u sat bez drugog očitanja. Protok
// izračunat iz takvog vodostaja ne ulazi, a od sumnjivog ručnog ne ulazi
// ništa. Ručno bez vodostaja ulazi kakvo jest. Preračunat vodostaj ručnog
// očitanja ne ulazi, a uvezena rekonstrukcija ulazi kao i dosad.
func TestRucnoBezPouzdanogVodostajaUSatima(t *testing.T) {
	krivulja := redakOcitanja{izvor: models.ReadingSourceManual, vrsta: models.BiljeskaNepouzdano,
		metoda: models.FlowMethodKrivulja, biljeskaProtoka: models.BiljeskaNaseKrivulje}
	o, sat := letvaSRucnim(t, time.Date(2026, 10, 24, 0, 0, 0, 0, models.Zagreb),
		redakOcitanja{sat: 1, cm: 300, q: 410.0, izvor: models.ReadingSourceManual, vrsta: models.BiljeskaIznad, metoda: models.FlowMethodADCP},
		redakOcitanja{sat: 2, cm: 120, izvor: models.ReadingSourceAutomatic},
		redakOcitanja{sat: 2, cm: 300, q: 410.0, izvor: models.ReadingSourceManual, vrsta: models.BiljeskaIznad, metoda: models.FlowMethodADCP},
		redakOcitanja{sat: 3, cm: 300, q: 400.0, izvor: krivulja.izvor, vrsta: krivulja.vrsta, metoda: krivulja.metoda, biljeskaProtoka: krivulja.biljeskaProtoka},
		redakOcitanja{sat: 4, cm: 130, q: 50.0, izvor: models.ReadingSourceManual, kvaliteta: models.QualityUncertain},
		redakOcitanja{sat: 5, q: 60.0, izvor: models.ReadingSourceManual, kvaliteta: models.QualityUncertain},
		redakOcitanja{sat: 6, q: 70.0, izvor: models.ReadingSourceManual},
		redakOcitanja{sat: 7, cm: 2500, izvor: models.ReadingSourceManual},
		redakOcitanja{sat: 8, cm: 125, izvor: models.ReadingSourceManual, kvaliteta: models.QualityReconstructed},
		redakOcitanja{sat: 9, cm: 126, izvor: models.ReadingSourceImport, kvaliteta: models.QualityReconstructed},
	)
	sati, err := o.citajSate(context.Background(), "proba", time.Date(2026, 10, 24, 0, 0, 0, 0, models.Zagreb), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	zelim := map[int]sirovoOcitanje{
		1: {q: sql.NullFloat64{Float64: 410, Valid: true}, rucno: true},
		2: {cm: sql.NullInt64{Int64: 120, Valid: true}, istisnuto: istisnutoRucno{q: sql.NullFloat64{Float64: 410, Valid: true}}},
		6: {q: sql.NullFloat64{Float64: 70, Valid: true}, rucno: true},
		9: {cm: sql.NullInt64{Int64: 126, Valid: true}},
	}
	if len(sati) != len(zelim) {
		t.Errorf("sati %+v; želim %+v", sati, zelim)
	}
	for h, z := range zelim {
		g, ima := sati[sat(h)]
		if g.kad = 0; !ima || g != z { // kad je izmjereno, ovdje nije važno
			t.Errorf("sat %d h: %+v, %v; želim %+v", h, g, ima, z)
		}
	}
}

// Nalaz pregleda #1120: kvaliteta ručnog vrijedi za cijelo očitanje.
// Preračunato ručno s izmjerenim protokom i ručno s kvalitetom iz novijeg
// programa ne ulaze ni bez vodostaja, pa ne istisnu uređaj. Izmjereni
// protok uz nepouzdan vodostaj ne istisne uređaj ni kad je bliži punom
// satu. Brojevi su izmišljeni.
func TestRucnoNepouzdaneKvaliteteNeUlazi(t *testing.T) {
	pocetak := time.Date(2026, 10, 24, 0, 0, 0, 0, models.Zagreb)
	o, sat := letvaSRucnim(t, pocetak,
		redakOcitanja{sat: 1, cm: 300, q: 410.0, izvor: models.ReadingSourceManual, kvaliteta: models.QualityReconstructed, metoda: models.FlowMethodADCP},
		redakOcitanja{sat: 2, q: 70.0, izvor: models.ReadingSourceManual, kvaliteta: "NOVA_KVALITETA"},
		redakOcitanja{sat: 3, q: 400.0, izvor: models.ReadingSourceManual, kvaliteta: models.QualityReconstructed, metoda: models.FlowMethodADCP},
		redakOcitanja{sat: 4, minuta: 20, cm: 120, izvor: models.ReadingSourceAutomatic},
		redakOcitanja{sat: 4, q: 60.0, izvor: models.ReadingSourceManual, kvaliteta: "NOVA_KVALITETA"},
		redakOcitanja{sat: 5, minuta: 20, cm: 121, izvor: models.ReadingSourceAutomatic},
		redakOcitanja{sat: 5, cm: 300, q: 410.0, izvor: models.ReadingSourceManual, vrsta: models.BiljeskaIznad, metoda: models.FlowMethodADCP},
	)
	sati, err := o.citajSate(context.Background(), "proba", pocetak, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	zelim := map[int]sirovoOcitanje{
		4: {cm: sql.NullInt64{Int64: 120, Valid: true}},
		5: {cm: sql.NullInt64{Int64: 121, Valid: true}, istisnuto: istisnutoRucno{q: sql.NullFloat64{Float64: 410, Valid: true}}},
	}
	if len(sati) != len(zelim) {
		t.Errorf("sati %+v; želim %+v", sati, zelim)
	}
	for h, z := range zelim {
		g, ima := sati[sat(h)]
		if g.kad = 0; !ima || g != z { // kad je izmjereno, ovdje nije važno
			t.Errorf("sat %d h: %+v, %v; želim %+v", h, g, ima, z)
		}
	}
}
