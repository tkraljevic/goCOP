package arhiva

import (
	"database/sql"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPocetakDana(t *testing.T) {
	for t0, zeli := range map[int64]int64{0: 0, 86399: 0, 86400: 86400, -1: -86400, -86400: -86400, -86401: -172800} {
		if got := PocetakDana(t0); got != zeli {
			t.Errorf("PocetakDana(%d) = %d, želim %d", t0, got, zeli)
		}
	}
}

// satiOko1970 je satni niz od 31. 12. 1969. u 0 h do 1. 1. 1970. u 23 h po
// UTC-u, u našem satu, kako ga daje izvor: 200 cm, a 1970. 100 cm, osim
// sata 1969-12-31 19:00 UTC sa 320 cm. Brojke su izmišljene.
func satiOko1970() string {
	var b strings.Builder
	b.WriteString("vrijeme_utc;vodostaj_cm\n")
	for u := int64(-86400); u < 86400; u += 3600 {
		v := 200
		switch {
		case u == -18000:
			v = 320
		case u >= 0:
			v = 100
		}
		fmt.Fprintf(&b, "%s;%d\n", time.Unix(u, 0).In(Zagreb).Format(time.DateTime), v)
	}
	return b.String()
}

// Dan prije 1970. ostaje svoj: jutarnje očitanje sa satom ne seli se u
// idući dan, a srednjak dana skuplja sate svog dana, ne prvog dana 1970.
func TestGradnjaDanPrije1970(t *testing.T) {
	koren := t.TempDir()
	baza := filepath.Join(t.TempDir(), "arhiva.db")
	alfa := filepath.Join(koren, "drava", "alfa")
	zapisiDatoteku(t, filepath.Join(alfa, "alfa_letva-hv_vodostaj_satni_1969.csv"), satiOko1970())
	zapisiDatoteku(t, filepath.Join(alfa, "alfa_cop_vodostaj_jutarnji_1960.csv"),
		"vrijeme_utc;vodostaj_cm\n1960-05-02 07:00:00;150\n")
	var gradnjaErr error
	uhvatiIspis(t, &os.Stdout, func() { _, gradnjaErr = Izgradi(koren, baza, "", nil) })
	if gradnjaErr != nil {
		t.Fatal(gradnjaErr)
	}
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r, err := db.Query(`SELECT vrijeme, vrijednost FROM spoj WHERE letva = 'alfa' AND korak = 'dnevni'`)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	dani := map[string]float64{}
	for r.Next() {
		var kad int64
		var v float64
		if err := r.Scan(&kad, &v); err != nil {
			t.Fatal(err)
		}
		dani[time.Unix(kad, 0).UTC().Format(time.DateOnly)] = v
	}
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	zeli := map[string]float64{"1960-05-02": 150, "1969-12-31": 205, "1970-01-01": 100}
	if !maps.Equal(dani, zeli) {
		t.Errorf("dnevni spoj %v, želim %v", dani, zeli)
	}
}

// Dnevna vrijednost uvezena s lokalnom ponoći 00:00 (zimi 23:00 UTC, ljeti
// 22:00 UTC prethodnog dana) u dnevnom spoju mora pripasti svom danu, a ne
// prethodnom. Nizovi samo s datumom, s jutarnjim satom i UTC izvori ostaju
// na istim danima kao prije.
func TestGradnjaDnevniSPonociOstajeUSvomDanu(t *testing.T) {
	koren := t.TempDir()
	baza := filepath.Join(t.TempDir(), "arhiva.db")
	vodograd := filepath.Join(koren, "drava", "vodograd")
	zapisiDatoteku(t, filepath.Join(vodograd, "vodograd_letva-hv_vodostaj_srednjak_2025.csv"),
		"vrijeme_utc;vodostaj_cm\n2025-01-01 00:00:00;150\n2025-07-01 00:00:00;180\n")
	zapisiDatoteku(t, filepath.Join(vodograd, "vodograd_cop_vodostaj_dnevni_2025.csv"),
		"vrijeme_utc;vodostaj_cm\n2025-02-10 00:00:00;160\n")

	// Letva bez ponoći u našoj zoni: samo datum, jutarnji sat i UTC izvor.
	mirnovod := filepath.Join(koren, "drava", "mirnovod")
	zapisiDatoteku(t, filepath.Join(mirnovod, "mirnovod_his2000_vodostaj_srednjak_2025.csv"),
		"datum;vodostaj_cm\n2025-01-01;200\n2025-07-01;210\n")
	zapisiDatoteku(t, filepath.Join(mirnovod, "mirnovod_cop_vodostaj_jutarnji_2025.csv"),
		"vrijeme_utc;vodostaj_cm\n2025-03-05 07:00:00;220\n")
	zapisiDatoteku(t, filepath.Join(mirnovod, "mirnovod_vituki_vodostaj_dnevni_2025.csv"),
		"vrijeme_utc;vodostaj_cm\n2025-04-01 00:00:00;230\n")

	var gradnjaErr error
	uhvatiIspis(t, &os.Stdout, func() { _, gradnjaErr = Izgradi(koren, baza, "", nil) })
	if gradnjaErr != nil {
		t.Fatal(gradnjaErr)
	}
	db, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	citajDane := func(letva string) map[string]float64 {
		t.Helper()
		r, err := db.Query(`SELECT vrijeme, vrijednost FROM spoj WHERE letva = ? AND korak = 'dnevni'`, letva)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		out := map[string]float64{}
		for r.Next() {
			var kad int64
			var v float64
			if err := r.Scan(&kad, &v); err != nil {
				t.Fatal(err)
			}
			out[time.Unix(kad, 0).UTC().Format(time.DateOnly)] = v
		}
		if err := r.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}

	gotV := citajDane("vodograd")
	zeliV := map[string]float64{"2025-01-01": 150, "2025-02-10": 160, "2025-07-01": 180}
	if !maps.Equal(gotV, zeliV) {
		t.Errorf("vodograd dnevni spoj = %v, želim %v", gotV, zeliV)
	}
	gotM := citajDane("mirnovod")
	zeliM := map[string]float64{"2025-01-01": 200, "2025-03-05": 220, "2025-04-01": 230, "2025-07-01": 210}
	if !maps.Equal(gotM, zeliM) {
		t.Errorf("mirnovod dnevni spoj = %v, želim %v", gotM, zeliM)
	}
}
