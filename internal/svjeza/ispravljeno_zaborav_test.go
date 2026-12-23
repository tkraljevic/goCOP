package svjeza

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
)

// Svi brojevi u ovim provjerama su izmišljeni.

// ispravljeniSati su sati ispravljenog niza letve „proba” u stablu, kao
// „dan. mjesec. sat=cm”.
func ispravljeniSati(t *testing.T, koren string) []string {
	t.Helper()
	var out []string
	for _, r := range redci(t, koren, "dunav", "proba", arhiva.Ispravljeni("hv-uzivo"), "vodostaj") {
		out = append(out, fmt.Sprintf("%s=%.0f", r.Vrijeme.In(models.Zagreb).Format("2.1. 15"), r.Vrijednost))
	}
	return out
}

// sIspravcima: letva „proba” s ispravljenim vodostajem 1. 8. u 10, 11 i 12 h
// i 24. 11. u 10 i 11 h, uložena 25. 11. Uređaj je svaki put javio 10 cm
// manje.
func sIspravcima(t *testing.T) (*Ulagac, string) {
	t.Helper()
	u, koren := cvor(t)
	for i, kad := range []time.Time{zg(2026, 8, 1, 10), zg(2026, 8, 1, 11), zg(2026, 8, 1, 12), zg(2026, 11, 24, 10), zg(2026, 11, 24, 11)} {
		uredjaj := 200 + i
		upisi(t, u, "proba", javnivodostaji.Podrijetlo, kad, uredjaj+10, &uredjaj, nil, "")
	}
	izmijeni(t, u, `UPDATE readings SET updated_at = measured_at`)
	ulozi(t, u, 25)
	want := []string{"1.8. 10=210", "1.8. 11=211", "1.8. 12=212", "24.11. 10=213", "24.11. 11=214"}
	if v := ispravljeniSati(t, koren); !slices.Equal(v, want) {
		t.Fatalf("prvo ulaganje: %v", v)
	}
	return u, koren
}

// Baza zaboravi stara očitanja koja arhiva drži. Kad se poslije promijeni
// jedno od njih koje je ostalo, ulaganje kreće od njega, ali ispravljeni
// vodostaj sati kojih u bazi više nema ostaje u stablu. Sat kojem je ispravak
// ukinut izađe, a u zadnjim danima izađe i sat kojeg u bazi više nema.
func TestIspravljenoOstajeKadBazaZaboravi(t *testing.T) {
	u, koren := sIspravcima(t)
	izmijeni(t, u, `DELETE FROM readings WHERE measured_at IN (?, ?)`, zg(2026, 8, 1, 11).UTC(), zg(2026, 11, 24, 11).UTC())
	izmijeni(t, u, `UPDATE readings SET level_cm = sirovo_cm, updated_at = ? WHERE measured_at = ?`,
		zg(2026, 11, 25, 9).UTC(), zg(2026, 8, 1, 10).UTC())
	ulozi(t, u, 26)
	if v, want := ispravljeniSati(t, koren), []string{"1.8. 11=211", "1.8. 12=212", "24.11. 10=213"}; !slices.Equal(v, want) {
		t.Errorf("poslije zaborava i izmjene: %v\nželim %v", v, want)
	}
}

// Dok računalo nekoliko mjeseci ne puni arhivu, baza zaboravi i zadnje
// uložene dane. Kad arhivu opet počne puniti, ulaganje kreće dva dana prije
// zadnjeg uloženog, a ispravljeni vodostaj tih dana ostaje.
func TestIspravljenoOstajePoslijeStanke(t *testing.T) {
	u, koren := sIspravcima(t)
	izmijeni(t, u, `DELETE FROM readings`)
	uredjaj := 300
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2027, 3, 9, 10), 305, &uredjaj, nil, "")
	if iz, err := u.Ulozi(zg(2027, 3, 10, 1), true, false); err != nil || len(iz.Preskocene) > 0 {
		t.Fatalf("ulaganje poslije stanke: %v %v", err, iz.Preskocene)
	}
	want := []string{"1.8. 10=210", "1.8. 11=211", "1.8. 12=212", "24.11. 10=213", "24.11. 11=214", "9.3. 10=305"}
	if v := ispravljeniSati(t, koren); !slices.Equal(v, want) {
		t.Errorf("poslije stanke: %v\nželim %v", v, want)
	}
}
