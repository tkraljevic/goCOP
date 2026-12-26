package arhiva

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// Letva i svi brojevi u ovim provjerama su izmišljeni.

// satniSpojen je satni spoj letve kao „sat:minuta=vrijednost izvor”.
func satniSpojen(t *testing.T, db *sql.DB, letva, velicina string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT strftime('%H:%M', vrijeme, 'unixepoch'), vrijednost, izvor, tocnost FROM spoj
		WHERE letva = ? AND velicina = ? AND korak = 'satni' ORDER BY vrijeme`, letva, velicina)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var kad, izvor string
		var v, tocnost float64
		if err := rows.Scan(&kad, &v, &izvor, &tocnost); err != nil {
			t.Fatal(err)
		}
		if JeIspravljeno(izvor) && tocnost != 5 {
			t.Errorf("%s: točnost ispravljenog %v, želim onu izvornog niza", kad, tocnost)
		}
		out = append(out, fmt.Sprintf("%s=%v %s", kad, v, izvor))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Ispravljeni vodostaj u spoju stoji umjesto vrijednosti uređaja, a iza
// ovjerenog niza i ručnog očitanja. Zamjenjuje i drugu dojavu istog sata.
// Ne ulazi bez vrijednosti uređaja u istom satu (kvar ili čekanje ručnog),
// ni kad je razlika veća od granice ispravka. Protok koji je izvor dao uz
// neispravljeni vodostaj izlazi, a ovjereni i službeni ostaju.
func TestIspravljeniVodostajUSpoju(t *testing.T) {
	db := praznaArhiva(t)
	dan := time.Date(2024, 9, 14, 0, 0, 0, 0, time.UTC)
	sat := func(h int) time.Time { return dan.Add(time.Duration(h) * time.Hour) }
	upisiSatniNiz(t, db, "vodograd", "hv-uzivo", "vodostaj", dan, ponovi(100, 7)...)
	upisiSatniNiz(t, db, "vodograd", Ispravljeni("hv-uzivo"), "vodostaj", sat(1), 90, 90, 90, 90, -80, 90, 90)
	upisiSatniNiz(t, db, "vodograd", "his2000", "vodostaj", sat(2), 95)
	upisiSatniNiz(t, db, "vodograd", izvorRucnog, "vodostaj", sat(3), 91)
	upisiSatniNiz(t, db, "vodograd", "letva-hv", "vodostaj", sat(4), 101)
	upisiSatniNiz(t, db, "vodograd", "geolux", "vodostaj", sat(0).Add(10*time.Minute), 102, 103)
	upisiSatniNiz(t, db, "vodograd", "hv-uzivo", "protok", dan, ponovi(7, 3)...)
	upisiSatniNiz(t, db, "vodograd", "his2000", "protok", sat(2), 8)
	upisiSatniNiz(t, db, "vodograd", "letva-hv", "protok", sat(4), 6)
	upisiSatniNiz(t, db, "vodograd", "danubehis", "protok", sat(6), 9)
	upisiSatniNiz(t, db, "vodograd", "hv-uzivo", "temperatura", dan, ponovi(12, 2)...)
	spoji := func() {
		t.Helper()
		if _, err := Spoji(db, "vodograd"); err != nil {
			t.Fatal(err)
		}
	}
	provjeri := func(velicina string, zelim ...string) {
		t.Helper()
		if v := satniSpojen(t, db, "vodograd", velicina); !slices.Equal(v, zelim) {
			t.Errorf("%s: %v\nželim %v", velicina, v, zelim)
		}
	}
	spoji()
	provjeri("vodostaj", "00:00=100 hv-uzivo", "00:10=102 geolux", "01:00=90 hv-uzivo-ispravljeno", "02:00=95 his2000",
		"03:00=91 cop-rucno", "04:00=90 hv-uzivo-ispravljeno", "05:00=100 hv-uzivo", "06:00=90 hv-uzivo-ispravljeno")
	provjeri("protok", "00:00=7 hv-uzivo", "02:00=8 his2000", "06:00=9 danubehis")
	provjeri("temperatura", "00:00=12 hv-uzivo", "01:00=12 hv-uzivo")

	// isključen izvor ne ulazi ni ispravljen
	if _, err := db.Exec(`UPDATE izvori SET ukljucen = 0 WHERE naziv = 'hv-uzivo'`); err != nil {
		t.Fatal(err)
	}
	spoji()
	provjeri("vodostaj", "00:10=102 geolux", "01:10=103 geolux", "02:00=95 his2000", "03:00=91 cop-rucno", "04:00=101 letva-hv")
}

// Kad su u istom satu ispravljena dva izvora, vrijedi onaj koji je prvi u
// redu spajanja, kao i za nizove uređaja.
func TestIspravljeniDvaIzvora(t *testing.T) {
	db := praznaArhiva(t)
	dan := time.Date(2024, 9, 14, 0, 0, 0, 0, time.UTC)
	for izvor, v := range map[string]float64{"hv-uzivo": 100, "geolux-uzivo": 110} {
		upisiSatniNiz(t, db, "vodograd", izvor, "vodostaj", dan, v)
		upisiSatniNiz(t, db, "vodograd", Ispravljeni(izvor), "vodostaj", dan, v-10)
	}
	if _, err := Spoji(db, "vodograd"); err != nil {
		t.Fatal(err)
	}
	if v := satniSpojen(t, db, "vodograd", "vodostaj"); !slices.Equal(v, []string{"00:00=100 geolux-uzivo-ispravljeno"}) {
		t.Errorf("dva ispravljena izvora: %v", v)
	}
}

// Ispravljeni niz koji se ne da pročitati zaustavi spajanje: letva ostaje
// sa starim spojem, a ne sa spojem iz neispravljenih vrijednosti.
func TestIspravljeniNecitljivZaustaviSpoj(t *testing.T) {
	db := praznaArhiva(t)
	dan := time.Date(2024, 9, 14, 0, 0, 0, 0, time.UTC)
	upisiSatniNiz(t, db, "vodograd", "hv-uzivo", "vodostaj", dan, 100)
	upisiSatniNiz(t, db, "vodograd", Ispravljeni("hv-uzivo"), "vodostaj", dan, 90)
	tocnost := func(string) float64 { return 5 }
	satni := map[int64]spojena{}
	if err := ispraviSatne(db, "vodograd", "vodostaj", []string{"hv-uzivo"}, satni, tocnost); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA ignore_check_constraints = 1; UPDATE ocitanja SET vrijednost = 'x'`); err != nil {
		t.Fatal(err)
	}
	if _, err := Spoji(db, "vodograd"); err == nil {
		t.Error("spoj iz vrijednosti koja nije broj prošao je bez greške")
	}
	greska := func(sto, upit string) {
		t.Helper()
		if _, err := db.Exec(upit); err != nil {
			t.Fatal(err)
		}
		if err := ispraviSatne(db, "vodograd", "vodostaj", []string{"hv-uzivo"}, satni, tocnost); err == nil {
			t.Errorf("%s: prošlo je bez greške", sto)
		}
	}
	greska("vrijednost nije broj", `SELECT 1`)
	greska("bez tablice očitanja", `ALTER TABLE ocitanja RENAME TO drugdje`)
}

// Kad se samo ispravljeni vodostaj ne da pročitati, a izvorni niz da, letva
// ostaje sa starim spojem: novi bi uzeo vrijednost uređaja kao da ispravka
// nema.
func TestNecitljivIspravakOstavljaStariSpoj(t *testing.T) {
	db := praznaArhiva(t)
	dan := time.Date(2024, 9, 14, 0, 0, 0, 0, time.UTC)
	upisiSatniNiz(t, db, "vodograd", "hv-uzivo", "vodostaj", dan, 100)
	upisiSatniNiz(t, db, "vodograd", Ispravljeni("hv-uzivo"), "vodostaj", dan, 90)
	if _, err := Spoji(db, "vodograd"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE ocitanja SET vrijednost = 'x' WHERE niz IN (SELECT id FROM nizovi WHERE izvor = ?)`, Ispravljeni("hv-uzivo")); err != nil {
		t.Fatal(err)
	}
	if _, err := Spoji(db, "vodograd"); err == nil {
		t.Error("spoj uz nečitljiv ispravak prošao je bez greške")
	}
	if v := satniSpojen(t, db, "vodograd", "vodostaj"); !slices.Equal(v, []string{"00:00=90 hv-uzivo-ispravljeno"}) {
		t.Errorf("poslije greške u spoju je %v", v)
	}
}

// Ukinuti ispravak odlazi iz arhive zajedno s ponovnim spajanjem letve: kad
// spajanje ne uspije, niz ostaje, pa ga idući put opet ima što maknuti.
func TestMakniIspravljeniSpajaIliOstaje(t *testing.T) {
	db := praznaArhiva(t)
	dan := time.Date(2024, 9, 14, 0, 0, 0, 0, time.UTC)
	izvor := Ispravljeni("hv-uzivo")
	upisiSatniNiz(t, db, "vodograd", "hv-uzivo", "vodostaj", dan, 100)
	upisiSatniNiz(t, db, "vodograd", izvor, "vodostaj", dan, 90)
	if _, err := db.Exec(`CREATE TRIGGER zabrana BEFORE INSERT ON spoj BEGIN SELECT RAISE(ABORT, 'nema mjesta'); END`); err != nil {
		t.Fatal(err)
	}
	niz := Sirotan{Letva: "vodograd", Izvor: izvor, Velicina: "vodostaj", Vrsta: "satni"}
	if err := makniIspravljeni(db, niz); err == nil || !strings.Contains(err.Error(), "nema mjesta") {
		t.Errorf("spajanje koje ne uspije: %v", err)
	}
	if n := broj(t, db, `SELECT count(*) FROM nizovi WHERE izvor = ?`, izvor); n != 1 {
		t.Error("ispravljeni niz je maknut, a letva nije spojena")
	}
	if _, err := db.Exec(`DROP TRIGGER zabrana`); err != nil {
		t.Fatal(err)
	}
	if err := makniIspravljeni(db, niz); err != nil {
		t.Fatal(err)
	}
	if v := satniSpojen(t, db, "vodograd", "vodostaj"); !slices.Equal(v, []string{"00:00=100 hv-uzivo"}) {
		t.Errorf("spoj bez ukinutog ispravka: %v", v)
	}
}

// Redak popisa kvarova pogađa ispravljeni vodostaj kad pogađa njegov
// izvorni niz, bez obzira na raspon vrijednosti uređaja; redak bez početka
// ispravljeni ne dira.
func TestPogadaSpojIspravljeni(t *testing.T) {
	od := time.Date(2024, 9, 14, 6, 0, 0, 0, time.UTC)
	do, najmanje := od.Add(2*time.Hour), 95.0
	k := KvarPrograma{Izvor: "hv-uzivo", Od: od, Do: &do, Najmanje: &najmanje}
	bezPocetka := KvarPrograma{Izvor: "hv-uzivo", Najmanje: &najmanje}
	for _, p := range []struct {
		k     KvarPrograma
		izvor string
		kad   time.Time
		v     float64
		zelim bool
	}{
		{k, "hv-uzivo", od, 100, true},
		{k, "hv-uzivo", od, 90, false},
		{k, "hv-uzivo-ispravljeno", od, 90, true},
		{k, "hv-uzivo-ispravljeno", do.Add(time.Hour), 90, false},
		{k, "geolux-uzivo-ispravljeno", od, 90, false},
		{bezPocetka, "hv-uzivo", od, 100, true},
		{bezPocetka, "hv-uzivo-ispravljeno", od, 100, false},
	} {
		if ima := p.k.PogadaSpoj(p.izvor, p.kad, p.v); ima != p.zelim {
			t.Errorf("%s u %s, %v: %v, želim %v", p.izvor, p.kad.Format("15:04"), p.v, ima, p.zelim)
		}
	}
}

// Arhiva koja uz ispravljeni izvor ima staru napomenu da ne ulazi u spoj
// dobije novu; napomena koju je upisao čovjek ostaje.
func TestNapomenaIspravljenogIzvora(t *testing.T) {
	db := praznaArhiva(t)
	if _, err := db.Exec(`INSERT INTO izvori (naziv, napomena) VALUES ('hv-uzivo-ispravljeno', ?), ('geolux-uzivo-ispravljeno', 'moja napomena')`,
		napomenaPrijeSpoja); err != nil {
		t.Fatal(err)
	}
	if err := upisiZadaneIzvore(db); err != nil {
		t.Fatal(err)
	}
	var napomene string
	if err := db.QueryRow(`SELECT group_concat(napomena, '|') FROM (SELECT napomena FROM izvori WHERE naziv LIKE '%-ispravljeno' ORDER BY naziv)`).Scan(&napomene); err != nil {
		t.Fatal(err)
	}
	if napomene != "moja napomena|"+napomenaIspravljeno || strings.Contains(napomene, "ne ulazi") {
		t.Errorf("napomene ispravljenih izvora: %q", napomene)
	}
	if _, err := db.Exec(`UPDATE izvori SET napomena = ? WHERE naziv = 'hv-uzivo-ispravljeno';
		CREATE TRIGGER zabrana BEFORE UPDATE ON izvori BEGIN SELECT RAISE(ABORT, 'samo čitanje'); END`, napomenaPrijeSpoja); err != nil {
		t.Fatal(err)
	}
	if err := upisiZadaneIzvore(db); err == nil {
		t.Error("napomena koja se ne da upisati prošla je bez greške")
	}
}
