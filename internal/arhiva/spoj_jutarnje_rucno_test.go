package arhiva

import (
	"os"
	"testing"
	"time"
)

// Zaključava da jutarnje ručno očitanje ne pregazi srednjak dana, ni
// ovjereni ni izveden iz satnog, iako ima najbolju točnost. Za dan bez
// srednjaka ulazi kao i dosad, a izjednačenje s drugim jutarnjim nizom
// dobiva onaj koji je u redu spajanja prije. Jutarnje ručno koje se ne da
// pročitati prekida spajanje greškom.
func TestJutarnjeRucnoSamoZaDanBezSrednjaka(t *testing.T) {
	db := praznaArhiva(t)
	dan := time.Date(2024, 9, 14, 0, 0, 0, 0, time.UTC)
	danN := func(n int) int64 { return dan.AddDate(0, 0, n).Unix() }
	jutro := func(n int) int64 { return danN(n) + 7*3600 }
	// prvi dan 24 sata (srednjak), drugi samo četiri (bez srednjaka)
	upisiSatniNiz(t, db, "vodograd", "cop", "vodostaj", dan, ponovi(200, 28)...)
	upisiNiz(t, db, "vodograd", "his2000", "vodostaj", "srednjak", zapis{t: danN(4), v: 500})
	upisiNiz(t, db, "vodograd", "rhmz", "vodostaj", "jutarnji", zapis{t: jutro(2), v: 300})
	upisiNiz(t, db, "vodograd", "letva-dhmz", "vodostaj", "jutarnji", zapis{t: jutro(3), v: 400})
	upisiNiz(t, db, "vodograd", izvorRucnog, "vodostaj", "jutarnji",
		zapis{t: jutro(0), v: 250}, zapis{t: jutro(1), v: 260}, zapis{t: jutro(2), v: 310},
		zapis{t: jutro(3), v: 410}, zapis{t: jutro(4), v: 510}, zapis{t: jutro(5), v: 610})
	uhvatiIspis(t, &os.Stdout, func() {
		if _, err := Spoji(db, "vodograd"); err != nil {
			t.Fatal(err)
		}
	})
	for _, c := range []struct {
		ime  string
		dan  int
		want spojeniRedak
	}{
		{"srednjak iz satnog", 0, spojeniRedak{200, "cop", "srednjak", 3}},
		{"dan bez srednjaka", 1, spojeniRedak{260, izvorRucnog, "jutarnji", 1}},
		{"izjednačenje s nizom prije u redu", 2, spojeniRedak{300, "rhmz", "jutarnji", 1}},
		{"izjednačenje s nizom poslije u redu", 3, spojeniRedak{410, izvorRucnog, "jutarnji", 1}},
		{"ovjereni srednjak", 4, spojeniRedak{500, "his2000", "srednjak", 0}},
		{"samo ručno", 5, spojeniRedak{610, izvorRucnog, "jutarnji", 1}},
	} {
		if r, ok := spojeno(t, db, "vodograd", "dnevni", danN(c.dan)); !ok || r != c.want {
			t.Errorf("%s: %+v (ima %v), očekivano %+v", c.ime, r, ok, c.want)
		}
	}
	if _, err := db.Exec(`UPDATE ocitanja SET vrijednost = 'x' WHERE niz IN (SELECT id FROM nizovi WHERE izvor = ?)`, izvorRucnog); err != nil {
		t.Fatal(err)
	}
	uhvatiIspis(t, &os.Stdout, func() {
		if _, err := Spoji(db, "vodograd"); err == nil {
			t.Error("jutarnje ručno koje se ne da pročitati spojeno je bez greške")
		}
	})
}

// Spoj letve kojoj se nizovi ne daju pročitati javlja grešku, a ne prazan
// spoj.
func TestSpojiJedanBezTabliceNizova(t *testing.T) {
	db := praznaArhiva(t)
	if _, err := db.Exec(`DROP TABLE nizovi`); err != nil {
		t.Fatal(err)
	}
	if n, err := spojiJedan(db, "vodograd", "vodostaj", nil, nil); err == nil {
		t.Errorf("spoj bez tablice nizova prošao je bez greške (%d vrijednosti)", n)
	}
}
