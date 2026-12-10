package repository

import (
	"context"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// Satni zapis u arhivi je pravi trenutak, pa njegov dan i sat pišemo u našem
// vremenu. Vrh u ponoć 4. lipnja po našem je u UTC-u još 3. lipnja u 22 h:
// u UTC-u bi kartica letve i pomoćnik javili pogrešan dan i sat dva sata
// ranije. Letva i vrijednosti su izmišljene.

// TestVrhOkoPonociUNasemVremenu: izmjereni vrh i viši vrh izvora nose dan i
// sat po našem vremenu, i kad je u UTC-u još prethodni dan.
func TestVrhOkoPonociUNasemVremenu(t *testing.T) {
	sat := func(d, h int) int64 { return satArhive(2020, time.June, d, h) }
	ocitanje := func(kad int64, v float64) string {
		return "INSERT INTO ocitanja VALUES (2," + itoa64(kad) + "," + ftoa(v) + ")"
	}
	spoj := func(korak string, kad int64, v float64, izvor string) string {
		return "INSERT INTO spoj VALUES ('izmisljena','vodostaj','" + korak + "'," + itoa64(kad) + "," +
			ftoa(v) + ",'" + izvor + "','srednjak',1)"
	}
	r := slozArhivu(t, arhiva.PripremiPraznu,
		`INSERT INTO nizovi (id, sliv, letva, izvor, velicina, vrsta, po_danu, od, do_, zapisa, otisak, napomena) VALUES
			(1, 'dunav', 'izmisljena', 'his2000', 'vodostaj', 'dnevni', 1, '2020-06-02', '2020-06-04', 3, 'n1', ''),
			(2, 'dunav', 'izmisljena', 'letva-hv', 'vodostaj', 'satni', 0, '2020-06-03', '2020-06-04', 3, 'n2', '')`,
		spoj("dnevni", sat(2, 0), 350, "his2000"),
		spoj("dnevni", sat(3, 0), 400, "his2000"),
		spoj("dnevni", sat(4, 0), 380, "his2000"),
		// 22 h UTC 3. lipnja je ponoć 4. lipnja po našem (ljetno vrijeme)
		spoj("satni", sat(3, 22), 420, "letva-hv"),
		spoj("satni", sat(3, 23), 418, "letva-hv"),
		spoj("satni", sat(4, 0), 419, "letva-hv"),
		ocitanje(sat(3, 22), 425), ocitanje(sat(3, 23), 424), ocitanje(sat(4, 0), 423),
		`DELETE FROM izvori`,
		`INSERT INTO izvori (naziv, red) VALUES ('his2000', 10), ('letva-hv', 300)`,
	)
	sazetak, err := r.Sazetak(context.Background(), "izmisljena")
	nuzno(t, err)
	if len(sazetak) != 1 {
		t.Fatalf("sažetak: %+v", sazetak)
	}
	v := sazetak[0]
	if v.MaxMjeren != 420 || v.MaxMjerenNa != "2020-06-04" {
		t.Errorf("izmjereni vrh %v na %q, očekivano 420 na 2020-06-04", v.MaxMjeren, v.MaxMjerenNa)
	}
	want := models.VisiVrh{Vrijednost: 425, Kad: "2020-06-04 00:00", Izvor: "letva-hv", Sati: 3}
	if v.Visi == nil || *v.Visi != want {
		t.Errorf("viši vrh %+v, očekivano %+v", v.Visi, want)
	}

	// satni spojeni niz počinje i završava 4. lipnja po našem vremenu
	dosezi, err := r.SpojDosezi(context.Background(), "izmisljena")
	nuzno(t, err)
	for _, d := range dosezi {
		if d.Korak != "satni" {
			continue
		}
		if d.Od != "2020-06-04" || d.Do != "2020-06-04" || len(d.Dijelovi) != 1 ||
			d.Dijelovi[0].Od != "2020-06-04" || d.Dijelovi[0].Do != "2020-06-04" {
			t.Errorf("satni spojeni niz %+v, očekivano od 4. do 4. lipnja", d)
		}
	}
	if len(dosezi) != 2 {
		t.Errorf("spojeni nizovi %+v, očekivana dva", dosezi)
	}
}

// TestPregledSatnogNizaDanUNasemVremenu: dan najviše i najniže vrijednosti
// satnog niza i godina u koju ulazi su po našem vremenu.
func TestPregledSatnogNizaDanUNasemVremenu(t *testing.T) {
	r := arhivaZaPregled(t, nizPregleda{id: 1, velicina: "vodostaj", vrsta: "satni", od: "2020-06-30",
		do: "2021-01-01", otisak: "n1", ocitanja: []ocitanjePregleda{
			{satPregleda(2020, 6, 30, 10), vrPregleda(150)},
			// 23 h UTC 30. lipnja je 1 h 1. srpnja po našem
			{satPregleda(2020, 6, 30, 23), vrPregleda(190)},
			{satPregleda(2020, 7, 1, 10), vrPregleda(120)},
			// 23 h UTC na Staru godinu je ponoć Nove godine po našem
			{satPregleda(2020, 12, 31, 23), vrPregleda(210)},
		}})
	p, err := r.Pregled(context.Background(), 1)
	nuzno(t, err)
	if p.MaxNa != "2021-01-01" || p.MinNa != "2020-07-01" {
		t.Errorf("dani krajnosti niza %q i %q, očekivano 2021-01-01 i 2020-07-01", p.MaxNa, p.MinNa)
	}
	if len(p.Godine) != 2 {
		t.Fatalf("godine %+v, očekivane 2020. i 2021.", p.Godine)
	}
	g20, g21 := p.Godine[0], p.Godine[1]
	if g20.Godina != 2020 || g20.Zapisa != 3 || g20.MaxNa != "2020-07-01" || g20.MinNa != "2020-07-01" {
		t.Errorf("2020.: %+v", g20)
	}
	if g21.Godina != 2021 || g21.Zapisa != 1 || g21.Max != 210 || g21.MaxNa != "2021-01-01" {
		t.Errorf("2021.: %+v", g21)
	}
}
