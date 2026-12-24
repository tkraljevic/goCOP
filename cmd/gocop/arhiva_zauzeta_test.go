package main

import (
	"context"
	"strings"
	"testing"

	"gocop/internal/arhiva"
)

// Paket koji stigne dok drugi posao drži arhivu, bravom ili dugim upisom u
// bazu, nije odbijen: čeka i ugradi se u idućem krugu, bez ponovnog
// pokretanja programa. Paket koji još nije stigao i tada se traži.
func TestPaketCekaZauzetuArhivu(t *testing.T) {
	for ime, zauzmi := range map[string]func(t *testing.T, c *cvorArhive) (pusti func()){
		"gradnja drži bravu": func(t *testing.T, c *cvorArhive) func() {
			b, err := arhiva.Uzmi(c.put, "gradnja letve tvrdja", "")
			if err != nil {
				t.Fatal(err)
			}
			return b.Pusti
		},
		"upis u bazu traje": func(t *testing.T, c *cvorArhive) func() {
			tx, err := c.arh.Begin()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(`DELETE FROM nizovi WHERE letva = 'tvrdja'`); err != nil {
				t.Fatal(err)
			}
			return func() { _ = tx.Rollback() }
		},
	} {
		t.Run(ime, func(t *testing.T) {
			ctx := context.Background()
			dnevnik := zapisDnevnika(t)
			ured, laptop := noviCvorArhive(t, "ured"), noviCvorArhive(t, "laptop")
			ured.gradi("vodograd", sati(9))
			ured.gradi("zidine", sati(4))
			ured.izdajIObjavi()
			ured.prenesi(laptop, true)
			ured.gradi("brana", sati(2))
			ured.izdajIObjavi()
			ured.prenesi(laptop, false)
			pokusaja, ugradi := 0, laptop.r.ugradi
			laptop.r.ugradi = func(s *arhiva.Sadrzaj) error { pokusaja++; return ugradi(s) }

			pusti := zauzmi(t, laptop)
			for range 2 {
				laptop.r.primi(ctx)
			}
			if st := laptop.r.stanje(ctx); st.Odbijeno != 0 || st.Ceka != 3 || st.Stiglo != 2 || st.CekaBajtova == 0 || st.Ugradjeno != 0 {
				t.Errorf("dok je arhiva zauzeta: %+v", st)
			}
			if pokusaja != 2 {
				t.Errorf("ugradnja je u dva kruga pokušana %d puta, želim jednom po krugu", pokusaja)
			}
			if d := dnevnik.String(); strings.Count(d, "čeka idući krug, jer arhivu sad drži drugi posao") != 1 || strings.Contains(d, "nije ugrađen") {
				t.Errorf("dnevnik: %s", d)
			}
			if z, err := laptop.sp.Zeljeni(ctx, 10); err != nil || len(z) != 1 {
				t.Errorf("traženi paketi: %+v %v, želim jedan", z, err)
			}

			pusti()
			laptop.r.primi(ctx)
			if v, z := laptop.ocitanja("vodograd"), laptop.ocitanja("zidine"); v != 10 || z != 5 {
				t.Errorf("poslije: %d i %d očitanja, želim 10 i 5", v, z)
			}
			if st := laptop.r.stanje(ctx); st.Odbijeno != 0 || st.Ceka != 1 || st.Stiglo != 0 || st.Ugradjeno != 2 {
				t.Errorf("poslije: %+v", st)
			}
		})
	}
}
