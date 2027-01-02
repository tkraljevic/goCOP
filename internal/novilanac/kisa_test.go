package novilanac

import (
	"context"
	"errors"
	"testing"

	"gocop/internal/prognoza"
)

func TestKisaPoDanima(t *testing.T) {
	r := Novi(mapaParametara(t), mirnaRijeka(), probnaArhiva(t))
	iz, _ := izracunaj(t, r, satProbe+13) // usred dana; dan izdanja je i dalje cijeli dan UTC
	danas := int64(satProbe / 24)
	po := map[int64]KisaDana{}
	for _, k := range iz.Kisa {
		po[k.Dan] = k
	}
	// Do četiri dana prije izdanja kiša je iz arhive (2 mm), a poslije iz satne.
	for dan, treba := range map[int64]float64{danas - 5: 2, danas - 3: 30, danas: 30, danas + 1: 30} {
		if k := po[dan]; k.Sliv != "X" || k.Ulaz != treba || k.Ukupno != treba {
			t.Errorf("dan %+d: %+v, a treba %g", dan-danas, k, treba)
		}
	}
	if _, ima := po[danas+2]; ima || len(iz.Kisa) != 7+2 {
		t.Errorf("dana je %d", len(iz.Kisa))
	}
}

func TestNizKisePoSatima(t *testing.T) {
	p, err := (&Datoteke{Mapa: mapaParametara(t)}).Ucitaj()
	if err != nil {
		t.Fatal(err)
	}
	a := arhiva{db: probnaArhiva(t)}
	a.provjeri(satProbe - 2400)
	k, err := a.kisa(probnaKisa(), p, satProbe-2*24+5)
	if err != nil {
		t.Fatal(err)
	}
	niz := k.nizovi["kisa_X"]
	for sati, treba := range map[int]float64{1: 30, 6: 30, 7: 2, 8: 2} { // zadnji sat drži jučerašnji zbroj
		if v := niz[len(niz)-sati]; v != treba {
			t.Errorf("%d. sat od kraja je %g mm, a treba %g", sati, v, treba)
		}
	}
}

func TestRupaUArhiviKise(t *testing.T) {
	p, err := (&Datoteke{Mapa: mapaParametara(t)}).Ucitaj()
	if err != nil {
		t.Fatal(err)
	}
	a := arhiva{db: probnaArhiva(t)}
	izvrsi(t, a.db, `DELETE FROM spoj WHERE letva = 'tocka-1' AND vrijeme IN (?, ?)`, (satProbe-6*24)*3600, (satProbe-60*24)*3600)
	a.provjeri(satProbe - 2400)
	izvor, citano := probnaKisa(), 0
	satne := izvor.Satne
	izvor.Satne = func(od, do int64) (map[string]map[int64]float64, error) { citano++; return satne(od, do) }
	for range 2 {
		k, err := a.kisa(izvor, p, satProbe)
		if err != nil {
			t.Fatal(err)
		}
		// Prije 6 i prije 60 dana prva točka nema dan u arhivi, pa se uzima njezinih 24 mm iz satne kiše.
		for dan, treba := range map[int64]float64{-61: 2, -60: 0.75*24 + 0.25*2, -59: 2, -7: 2, -6: 0.75*24 + 0.25*2, -5: 2} {
			blizu(t, "kiša", k.nizovi["kisa_X"][2400+24*(dan+1)], treba, 1e-9)
		}
	}
	// Dva puta za svježe dane, a samo jednom za staru rupu.
	if citano != 3 {
		t.Errorf("satna kiša čitana je %d puta", citano)
	}
}

func TestKisaKojeNema(t *testing.T) {
	d := &Datoteke{Mapa: mapaParametara(t)}
	p, err := d.Ucitaj()
	if err != nil {
		t.Fatal(err)
	}
	greska := errors.New("nedostupno")
	for ime, kvari := range map[string]func(iz *prognoza.OborinskiIzvor){
		"nema satne kiše": func(iz *prognoza.OborinskiIzvor) { iz.Satne = nil },
		"nema točaka":     func(iz *prognoza.OborinskiIzvor) { iz.Tocke = iz.Tocke[2:] },
		"greška kiše": func(iz *prognoza.OborinskiIzvor) {
			iz.Satne = func(int64, int64) (map[string]map[int64]float64, error) { return nil, greska }
		},
		"greška snijega": func(iz *prognoza.OborinskiIzvor) {
			iz.Snijeg = func(int64, int64) (map[string]map[int64]float64, map[string]map[int64]float64, error) {
				return nil, nil, greska
			}
		},
	} {
		a := arhiva{db: probnaArhiva(t)}
		a.provjeri(satProbe - 2400)
		iz := probnaKisa()
		kvari(iz)
		if _, err := a.kisa(iz, p, satProbe); err == nil {
			t.Errorf("%s: greške nema", ime)
		}
	}
	a := arhiva{db: probnaArhiva(t)}
	a.provjeri(satProbe - 2400)
	izvrsi(t, a.db, `DROP TABLE spoj`)
	if _, err := a.kisa(probnaKisa(), p, satProbe); err == nil {
		t.Error("greška arhive je prešućena")
	}
	if _, err := a.letva(context.Background(), "gornja", false); !errors.Is(err, prognoza.ErrArhiva) {
		t.Errorf("greška arhive: %v", err)
	}
}
