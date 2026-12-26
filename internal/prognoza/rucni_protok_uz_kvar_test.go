package prognoza

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// Ručno izmjeren protok bez vodostaja u satu iz kojega je izbačen mjerni
// uređaj. Letve i brojevi su izmišljeni.

// kvarSProtokom je letva „donja” kojoj je uređaj 30 h pod ručnom oznakom
// kvara, a u desetom satu kvara, 20 minuta poslije punog sata, upisano je
// zadano ručno očitanje. Uzvodna „susjedna” raste 2 cm na sat, a „donja” do
// kvara jednako, od 100 cm.
type kvarSProtokom struct {
	o          *Osvjezivac
	pocetak    time.Time // prvi sat niza; kvar počinje 40 h poslije
	kvar, kraj int64     // prvi sat kvara i zadnji sat uređaja
}

func noviKvarSProtokom(t *testing.T, cm, q any, vrsta string) kvarSProtokom {
	t.Helper()
	postavi(t, &Rekonstrukcije, map[string][]Susjed{"donja": {{Letva: "susjedna", Zastoj: 0, Prosla: 3, Traje: 5}}})
	pocetak := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	kad := func(h int) time.Time { return pocetak.Add(time.Duration(h) * time.Hour) }
	db := praznaOcitanjaRacuna(t)
	dodajSatnaOcitanja(t, db, "susjedna", pocetak, kad(70), func(h int) int { return 300 + 2*h })
	dodajSatnaOcitanja(t, db, "donja", pocetak, kad(70), func(h int) int {
		if h >= 40 {
			return 20 // uređaj u kvaru
		}
		return 100 + 2*h
	})
	if _, err := db.Exec(`UPDATE readings SET source = ?`, models.ReadingSourceImport); err != nil {
		t.Fatal(err)
	}
	if cm != nil || q != nil {
		if _, err := db.Exec(`INSERT INTO readings (station_id, measured_at, level_cm, flow_m3s, source, vrsta_biljeske, flow_method)
			VALUES ('donja', ?, ?, ?, ?, ?, ?)`, kad(50).Add(20*time.Minute), cm, q, models.ReadingSourceManual, vrsta, models.FlowMethodADCP); err != nil {
			t.Fatal(err)
		}
	}
	arhiva := arhivaKrivulja(t)
	dodajPravcuKrivulju(t, arhiva, 1, "donja", "2000-01-01", "")
	kvarovi := kvaroviPoLetvi{"donja": {{Od: kad(40), Do: kad(70), Traje: true, ImaPrije: true, Prije: 178, Oznaka: &plato.Oznaka{Od: kad(40)}}}}
	return kvarSProtokom{&Osvjezivac{Ocitanja: db, Arhiva: arhiva, Kvarovi: kvarovi}, pocetak, kad(40).Unix() / 3600, kad(70).Unix() / 3600}
}

// Izmjereni protok u kvaru ne gasi izračun vodostaja iz susjeda: vodostaj se
// računa isto kao bez njega, i u satu protoka, a protok u tom satu ostaje.
func TestRucniProtokNeGasiPopunuIzSusjeda(t *testing.T) {
	for ime, x := range map[string]struct {
		cm, q any
		vrsta string
	}{
		"bez ručnog":         {},
		"samo protok":        {q: 610.0},
		"procjena uz protok": {cm: 500, q: 610.0, vrsta: models.BiljeskaProcjena},
	} {
		k := noviKvarSProtokom(t, x.cm, x.q, x.vrsta)
		vodostaj, err := k.o.ucitajNiz(context.Background(), Izvor{Letva: "donja", Velicina: "vodostaj"}, k.pocetak)
		if err != nil {
			t.Fatal(err)
		}
		for h := int64(0); h < RekonstrukcijaTraje; h++ {
			if v, ima := vodostaj.U(k.kvar + h); !ima || v != float64(180+2*h) {
				t.Errorf("%s: %d. sat kvara: %v, %v; želim %d", ime, h, v, ima, 180+2*h)
			}
		}
		if z, _ := vodostaj.Zadnji(); z != k.kvar+RekonstrukcijaTraje-1 {
			t.Errorf("%s: popunjeno do %d. sata kvara", ime, z-k.kvar)
		}
		protok, err := k.o.ucitajNiz(context.Background(), Izvor{Letva: "donja", Velicina: "protok"}, k.pocetak)
		if err != nil {
			t.Fatal(err)
		}
		zelim := 250.0 // krivuljom iz izračunatih 200 cm
		if x.q != nil {
			zelim = 610
		}
		if v, _ := protok.U(k.kvar + 10); v != zelim {
			t.Errorf("%s: protok u satu mjerenja %v, želim %v", ime, v, zelim)
		}
	}
}

// Isto vrijedi za sate s druge obale. Sat u kojem uređaj samo šuti, a ima
// ručni protok, ostaje kakav je i bio: bez vodostaja.
func TestRucniProtokNeGasiPopunuSDrugeObale(t *testing.T) {
	protok := sql.NullFloat64{Float64: 610, Valid: true}
	letva, druga := map[int64]sirovoOcitanje{}, map[int64]sirovoOcitanje{}
	for h := int64(0); h < 60; h++ {
		letva[h], druga[h] = cmU(100), cmU(90)
	}
	for h := int64(40); h < 60; h++ { // kvar
		s := letva[h]
		if h == 50 {
			s.istisnuto = istisnutoRucno{q: protok}
		}
		letva[h] = s
		izbaciUredjaj(letva, h)
	}
	letva[30] = sirovoOcitanje{q: protok, rucno: true} // uređaj šuti
	if n, _ := PopuniSirovo(letva, druga); n != 20 {
		t.Errorf("popunjeno %d sati, želim svih 20 iz kvara", n)
	}
	if s := letva[50]; s.cm.Int64 != 100 || s.q != protok {
		t.Errorf("sat ručnog protoka u kvaru: %+v; želim 100 cm uz izmjereni protok", s)
	}
	if s := letva[30]; s.cm.Valid || s.q != protok {
		t.Errorf("sat u kojem uređaj šuti: %+v; želim samo protok", s)
	}
}

// Kad je u istom satu ručno izmjeren protok u :10 i ručno očitan vodostaj u
// :22, iza izbačenog uređaja ostaje vodostaj, premda je protok bliže punom
// satu.
func TestRucniProtokNeIstiskujeRucniVodostaj(t *testing.T) {
	pocetak := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	o, sat := letvaSRucnim(t, pocetak, append(uredjajIRucno(nil),
		redakOcitanja{sat: 7, minuta: 10, q: 610.0, izvor: models.ReadingSourceManual, metoda: models.FlowMethodADCP})...)
	o.CekanjeRucnog = cekaOd(pocetak.Add(7*time.Hour), models.CekaDrugoRucno, nil)
	sati, err := o.ucitajSirovo(context.Background(), "proba", pocetak)
	if err != nil {
		t.Fatal(err)
	}
	if s := sati[sat(7)]; s.cm.Int64 != 180 || !s.rucno {
		t.Errorf("7 h: %+v; želim ručni vodostaj 180 cm", s)
	}
}

// Vrh lanca iza popunjenih sati drži vrijednost prije kvara, a ne vodostaj
// koji je susjed dao satu ručnog protoka: nitko ga nije očitao. U protoku
// drži izmjereno.
func TestVrhNeDrziPopunjenoKaoRucno(t *testing.T) {
	for _, x := range []struct {
		velicina string
		zeli     float64
		rucno    bool
	}{{"vodostaj", 178, false}, {"protok", 610, true}} {
		k := noviKvarSProtokom(t, nil, 610.0, "")
		ctx := sBiljeznikomKvarova(context.Background())
		iz := Izvor{Letva: "donja", Velicina: x.velicina}
		n, err := k.o.ucitajNiz(ctx, iz, k.pocetak)
		if err != nil {
			t.Fatal(err)
		}
		nizovi := map[Izvor]Niz{iz: n}
		k.o.drziVrhoveUKvaru(ctx, nizovi, map[Izvor]bool{iz: true})
		if v, _ := nizovi[iz].U(k.kraj); v != x.zeli {
			t.Errorf("%s: vrh drži %v, želim %v", x.velicina, v, x.zeli)
		}
		if kv := kvaroviIzdanja(ctx); len(kv) != 1 || !kv[0].Drzi || kv[0].DrziRucno != x.rucno {
			t.Errorf("%s: kvarovi %+v", x.velicina, kv)
		}
	}
}

// Ručna očitanja u kvaru su samo ona iz njegovih sati, redom, odvojeno ona s
// vodostajem i ona samo s protokom. Sat uređaja, i samo s protokom, nije među
// njima.
func TestRucniUKvaru(t *testing.T) {
	sat := func(h int64) time.Time { return time.Unix(h*3600, 0).UTC() }
	protok := sql.NullFloat64{Float64: 90, Valid: true}
	sati := map[int64]sirovoOcitanje{
		495: {cm: cmU(200).cm, rucno: true}, // prije kvara
		503: {q: protok},                    // uređaj, samo protok
		505: {q: protok, rucno: true},
		509: {q: protok, rucno: true},
		530: {cm: cmU(230).cm, rucno: true}, // poslije kvara
	}
	zelim := []int64{500, 501, 504, 507, 510, 513, 516, 520}
	for _, h := range zelim {
		sati[h] = sirovoOcitanje{cm: cmU(210).cm, rucno: true}
	}
	k := KvarMjerila{Kvar: plato.Kvar{Od: sat(500), Do: sat(520), Traje: true}}
	k.Rucni, k.RucniProtok = rucniUKvaru(sati, k.Kvar)
	if !slices.Equal(k.Rucni, zelim) || !slices.Equal(k.RucniProtok, []int64{505, 509}) {
		t.Errorf("ručni u kvaru %v, samo protok %v; želim %v i 505, 509", k.Rucni, k.RucniProtok, zelim)
	}
	if got := k.rucniZa("protok"); !slices.Equal(got, []int64{500, 501, 504, 505, 507, 509, 510, 513, 516, 520}) {
		t.Errorf("ručni za protok %v, želim sve redom", got)
	}
}
