package prognoza

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"gocop/internal/models"
)

func TestIzmjerenoDajeVodostajIProtok(t *testing.T) {
	zadnji := time.Now().UTC().Truncate(time.Hour)
	db := probneOcitanja(t, 30, zadnji) // gornja je sat po sat unatrag 100, 101, 102 …
	sat := zadnji.Unix() / 3600
	izvrsi(t, db, `UPDATE readings SET flow_m3s = 55 WHERE station_id = '1' AND level_cm = 101`,
		`UPDATE readings SET flow_m3s = 0 WHERE station_id = '1' AND level_cm = 102`)
	krivulje := []models.HQKrivulja{{VrijediOd: "2001-01-01", Odsjecci: []models.HQOdsjecak{{OdCm: 0, DoCm: 500, Oblik: models.OblikPolinom, P2: 100}}}}
	naseVrijeme := zadnji.Add(-10 * time.Hour).In(models.Zagreb) // zona ne smije pomaknuti granicu
	v, q, err := (&Osvjezivac{Ocitanja: db}).Izmjereno(context.Background(), "gornja", naseVrijeme, krivulje)
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 11 || v[sat] != 100 || v[sat-10] != 110 {
		t.Errorf("vodostaji: %v", v)
	}
	// izmjereni protok ima prednost, a nula izvora i sat bez protoka idu iz krivulje
	if len(q) != 11 || math.Abs(q[sat]-100) > 1e-9 || q[sat-1] != 55 || math.Abs(q[sat-2]-102) > 1e-9 {
		t.Errorf("protoci: %v", q)
	}
	db.Close()
	if _, _, err := (&Osvjezivac{Ocitanja: db}).Izmjereno(context.Background(), "gornja", naseVrijeme, nil); err == nil {
		t.Error("greška čitanja je prešućena")
	}
}

func TestProtokSata(t *testing.T) {
	k := &models.HQKrivulja{Odsjecci: []models.HQOdsjecak{{OdCm: 0, DoCm: 500, Oblik: models.OblikPolinom, P2: 100}}}
	nema := math.NaN()
	for i, x := range []struct {
		vodostaj, protok float64
		krivulja         *models.HQKrivulja
		treba            float64
	}{{200, 70, k, 70}, {200, nema, k, 200}, {200, 0, k, 200}, {nema, 70, nil, 70}, {200, nema, nil, nema}, {nema, nema, k, nema}} {
		if q := ProtokSata(x.vodostaj, x.protok, x.krivulja); math.Abs(q-x.treba) > 1e-9 || math.IsNaN(q) != math.IsNaN(x.treba) {
			t.Errorf("%d. slučaj: %g, a treba %g", i+1, q, x.treba)
		}
	}
}

func TestSatniIzArhive(t *testing.T) {
	db, _ := arhivaUDatoteci(t)
	izvrsi(t, db, `INSERT INTO spoj VALUES ('gornja', 'vodostaj', 'satni', 99*3600 + 1200, 1), ('gornja', 'vodostaj', 'satni', 100*3600 - 600, 2),
		('gornja', 'vodostaj', 'satni', 101*3600 + 60, 3), ('gornja', 'vodostaj', 'satni', 101*3600 + 1500, 4), ('gornja', 'vodostaj', 'dnevni', 103*3600, 5)`)
	sati, err := SatniIzArhive(context.Background(), db, "gornja", "vodostaj", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(sati) != 2 || sati[100] != 2 || sati[101] != 3 {
		t.Errorf("sati: %v", sati)
	}
	izvrsi(t, db, `INSERT INTO spoj VALUES ('gornja', 'protok', 'satni', 100*3600, 'nije broj')`)
	if _, err := SatniIzArhive(context.Background(), db, "gornja", "protok", 100); !errors.Is(err, ErrArhiva) {
		t.Errorf("vrijednost koja nije broj: %v", err)
	}
	db.Close()
	if _, err := SatniIzArhive(context.Background(), db, "gornja", "vodostaj", 100); !errors.Is(err, ErrArhiva) {
		t.Errorf("greška: %v", err)
	}
}

func TestDaniTockeISlivovi(t *testing.T) {
	db, _ := arhivaUDatoteci(t)
	upisiDnevne(t, db, "tocka", "oborina", 3, func(d int64) float64 { return float64(d) })
	dani, err := DaniTockeIzArhive(db, "tocka", 1, 9)
	if err != nil || len(dani) != 2 || dani[2].Oborina != 2 {
		t.Fatalf("dani: %v, greška %v", dani, err)
	}
	s := SrednjakSlivova([]OborinskaTocka{{Sliv: "X", Tezina: 1}, {Sliv: "X", Tezina: 3}}, []map[int64]float64{{1: 8, 2: 8}, {1: 4}})
	if n := s[OborinaKljuc("X")]; len(n) != 1 || n[1] != 5 {
		t.Errorf("sliv: %v", s)
	}
}

func TestOtisakArhiveKaoTekst(t *testing.T) {
	db, _ := arhivaUDatoteci(t)
	prije := OtisakArhive(db)
	izvrsi(t, db, `CREATE TABLE druga (x TEXT)`, `INSERT INTO druga SELECT hex(zeroblob(100000))`)
	if poslije := OtisakArhive(db); prije == "" || poslije == prije {
		t.Errorf("otisak prije %q, poslije %q", prije, poslije)
	}
	db.Close()
	if z := OtisakArhive(db); z != "" {
		t.Errorf("otisak zatvorene arhive je %q", z)
	}
}
