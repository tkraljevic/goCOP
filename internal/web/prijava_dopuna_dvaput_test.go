package web

import (
	"image/color"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// Nacrt dopunjen fotografijom, a odgovor nije stigao. Isti obrazac poslan
// ponovno ne dodaje istu fotografiju i ne tvrdi da je nacrt promijenio netko
// drugi. Nova fotografija uz isti tekst se doda, a drugi tekst i dalje ne prođe.
func TestDopunaNacrtaIstomFotografijomSamoJednom(t *testing.T) {
	k := noveKarticePrijave(t)
	id := k.noviNacrt()
	uredi := "/prijave/" + id + "/uredi"
	crvena, plava := probnaSlika(40, 30, color.RGBA{200, 0, 0, 255}), probnaSlika(40, 30, color.RGBA{0, 0, 200, 255})
	_, v := k.otvori(uredi, "/prijave")
	v.Set("opis", "odrezana brava i savijen stup")
	kaze := func(sto string, slika []byte, zeli string, zeliSlika int) {
		t.Helper()
		_, q := k.spremi(v, slika)
		if s := q.Get("success"); !strings.HasPrefix(s, zeli) {
			t.Errorf("%s: %v, želim %q", sto, q, zeli)
		}
		if p := k.nacrt(id); len(p.Slike) != zeliSlika || p.Opis != "odrezana brava i savijen stup" {
			t.Errorf("%s: %d fotografija, opis %q", sto, len(p.Slike), p.Opis)
		}
	}
	kaze("prvo slanje", crvena, "Nacrt je spremljen s 1 fotografijom", 1)
	kaze("isto ponovno", crvena, "Prijava je već spremljena.", 1)
	kaze("druga fotografija iz istog obrasca", plava, "Nacrt je spremljen s 1 fotografijom", 2)
	v.Set("naslov", "Rampa bez brave")
	if _, q := k.spremi(v, crvena); !q.Has("izmijenjen") || k.nacrt(id).Naslov != "Oštećena rampa" {
		t.Errorf("drugi tekst iz starog obrasca: %v", q)
	}
}

// Isto slanje koje stigne više puta u isti čas doda fotografiju jednom
func TestDopunaNacrtaIstodobno(t *testing.T) {
	k := noveKarticePrijave(t)
	id := k.noviNacrt()
	_, v := k.otvori("/prijave/"+id+"/uredi", "/prijave")
	zelena := probnaSlika(40, 30, color.RGBA{0, 160, 0, 255})
	odgovori := make(chan url.Values, 8)
	istodobno(func() *httptest.ResponseRecorder {
		_, q := k.spremi(v, zelena)
		odgovori <- q
		return nil
	})
	close(odgovori)
	for q := range odgovori {
		if !q.Has("success") {
			t.Errorf("odgovor: %v", q)
		}
	}
	if n := len(k.nacrt(id).Slike); n != 1 {
		t.Errorf("fotografija: %d", n)
	}
}
