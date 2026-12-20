package svjeza

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/ulaganje"
)

// Svi brojevi u ovim provjerama su izmišljeni.

// rucno upiše ručno očitanje letve „proba” s kvalitetom i oznakom izdanja.
func rucno(t *testing.T, u *Ulagac, id string, kad time.Time, cm int, kvaliteta, izdanje string) {
	t.Helper()
	if _, err := u.Baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, quality, izdanje,
		source, origin, created_at, updated_at) VALUES (?, 'st-proba', ?, ?, ?, ?, ?, '', datetime('now'), datetime('now'))`,
		id, kad.UTC(), cm, kvaliteta, izdanje, models.ReadingSourceManual); err != nil {
		t.Fatal(err)
	}
}

// vrijednosti su vrijeme i vrijednost redaka niza, redom.
func vrijednosti(r []arhiva.Redak) map[time.Time]float64 {
	out := map[time.Time]float64{}
	for _, x := range r {
		out[x.Vrijeme.UTC()] = x.Vrijednost
	}
	return out
}

// Odluke (19. 12. 2026.): ručna očitanja letve idu u arhivu pod cop-rucno,
// onakva kakva su očitana. Prvo ulaganje uzme sva, i već uložena, a poslije
// svaku noć novo i ispravljeno, bez obzira na starost. Brisanje stigne u
// arhivu za zadnjih dvanaest dana. Sumnjivo, preračunato i današnje ne ide.
func TestRucnaUArhivi(t *testing.T) {
	if IzvorRucnog != ulaganje.IzvorRucnog {
		t.Fatalf("svježa ulaže pod %q, a pospremanje pod %q", IzvorRucnog, ulaganje.IzvorRucnog)
	}
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	rucno(t, u, "staro", zg(2025, 3, 1, 7), 150, "", "2025-03-02")
	rucno(t, u, "mjereno", zg(2026, 11, 20, 7), 205, models.QualityMeasured, "")
	rucno(t, u, "brise-se", zg(2026, 11, 21, 7), 206, "", "")
	rucno(t, u, "sumnjivo", zg(2026, 11, 22, 7), 999, models.QualityUncertain, "")
	rucno(t, u, "preracunato", zg(2026, 11, 23, 7), 998, models.QualityReconstructed, "")
	rucno(t, u, "danas", zg(2026, 11, 25, 7), 211, "", "")

	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
		t.Fatal(err)
	}
	prva := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"))
	if len(prva) != 3 || prva[zg(2025, 3, 1, 7).UTC()] != 150 || prva[zg(2026, 11, 20, 7).UTC()] != 205 ||
		prva[zg(2026, 11, 21, 7).UTC()] != 206 {
		t.Fatalf("prvo ulaganje: %v", prva)
	}

	// Operater ispravi jedno ručno i obriše drugo; ručno upisano sa
	// zakašnjenjem, starije od dvanaest dana, i ispravak staroga isto stignu.
	for _, upit := range []string{`UPDATE readings SET level_cm = 204 WHERE id = 'mjereno'`,
		`UPDATE readings SET level_cm = 151 WHERE id = 'staro'`, `DELETE FROM readings WHERE id = 'brise-se'`} {
		if _, err := u.Baza.Exec(upit); err != nil {
			t.Fatal(err)
		}
	}
	rucno(t, u, "zakasnilo", zg(2026, 11, 1, 7), 190, "", "")
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 25, 10), 212, nil, nil, "")
	if _, err := u.Ulozi(zg(2026, 11, 26, 1), true, false); err != nil {
		t.Fatal(err)
	}
	druga := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"))
	if len(druga) != 4 || druga[zg(2026, 11, 20, 7).UTC()] != 204 || druga[zg(2026, 11, 25, 7).UTC()] != 211 ||
		druga[zg(2025, 3, 1, 7).UTC()] != 151 || druga[zg(2026, 11, 1, 7).UTC()] != 190 {
		t.Errorf("druga noć: %v", druga)
	}
}

// Odluke (19. 12. 2026.), nalaz 1 pregleda: iz stabla svježa miče samo
// ručna koja je sama upisala, a u bazi ih više nema. Staro pospremanje i uvoz
// niza iz zadnjih dvanaest dana ostaju, i kad u bazi nema nijednog ručnog;
// redak iz pospremanja koji je svježa poslije i sama upisala nestaje kad ga
// operater obriše u programu.
func TestRucnaMiceSamoSvoje(t *testing.T) {
	u, koren := cvor(t)
	if _, err := arhiva.Dopuni(koren, "dunav", "proba", IzvorRucnog, "vodostaj", "satni", []arhiva.Redak{
		{Vrijeme: zg(2026, 11, 18, 7).UTC(), Vrijednost: 201}, // pospremljeno, u bazi ga više nema
		{Vrijeme: zg(2026, 11, 19, 7).UTC(), Vrijednost: 202}, // uvoz niza
		{Vrijeme: zg(2026, 11, 20, 7).UTC(), Vrijednost: 203}, // pospremljeno, a još je u bazi
	}); err != nil {
		t.Fatal(err)
	}
	rucno(t, u, "jos-u-bazi", zg(2026, 11, 20, 7), 203, "", "2026-11-21")
	rucno(t, u, "novo", zg(2026, 11, 22, 7), 207, "", "")
	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
		t.Fatal(err)
	}
	if prva := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj")); len(prva) != 4 ||
		prva[zg(2026, 11, 18, 7).UTC()] != 201 || prva[zg(2026, 11, 22, 7).UTC()] != 207 {
		t.Fatalf("prva noć: %v", prva)
	}
	if _, err := u.Baza.Exec(`DELETE FROM readings WHERE source = ?`, models.ReadingSourceManual); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Ulozi(zg(2026, 11, 26, 1), true, false); err != nil {
		t.Fatal(err)
	}
	druga := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"))
	if len(druga) != 2 || druga[zg(2026, 11, 18, 7).UTC()] != 201 || druga[zg(2026, 11, 19, 7).UTC()] != 202 {
		t.Errorf("druga noć: %v, želim samo pospremljeno i uvezeno", druga)
	}
	if n := upisanih(t, u, "proba"); n != 0 {
		t.Errorf("popis upisanih drži još %d ručnih", n)
	}
}

// Ručno koje je svježa upisala, a koje je starije od dvanaest dana, ostaje
// u stablu i kad ga u bazi više nema (pospremanje ga je obrisalo). Ostaje i
// u popisu upisanih, da ga bilješka arhive ni isključeno očitanje iz istog
// trenutka ne izdvoje (drugi pregled #1123).
func TestRucnaStaroObrisanoOstaje(t *testing.T) {
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 4, 10), 210, nil, nil, "")
	rucno(t, u, "staro", zg(2026, 11, 1, 7), 190, "", "")
	if _, err := u.Ulozi(zg(2026, 11, 5, 1), true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Baza.Exec(`DELETE FROM readings WHERE id = 'staro'`); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
		t.Fatal(err)
	}
	if r := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj")); r[zg(2026, 11, 1, 7).UTC()] != 190 {
		t.Errorf("staro ručno nestalo je iz stabla: %v", r)
	}
	if n := upisanih(t, u, "proba"); n != 1 {
		t.Errorf("popis upisanih drži %d ručnih", n)
	}
}

// Prepis svježe mora biti kraći od zadržavanja ručnih u bazi: inače bi
// svježa iz stabla maknula ručno koje je pospremanje upravo obrisalo.
func TestPrepisKraciOdZadrzavanja(t *testing.T) {
	if prepisRucnih >= ulaganje.NeZaboravljajRucnoDana {
		t.Errorf("svježa miče ručna %d dana unatrag, a pospremanje ih drži %d", prepisRucnih, ulaganje.NeZaboravljajRucnoDana)
	}
}

// Kao pospremanje, svježa piše u zatečenu vrstu ručnog niza, pa i u
// jutarnji, da ne nastanu dva niza; i iz njega miče obrisano.
func TestRucnaZatecenaVrsta(t *testing.T) {
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	if _, err := arhiva.Dopuni(koren, "dunav", "proba", IzvorRucnog, "vodostaj", "jutarnji",
		[]arhiva.Redak{{Vrijeme: zg(2025, 3, 1, 7).UTC(), Vrijednost: 150}}); err != nil {
		t.Fatal(err)
	}
	rucno(t, u, "r1", zg(2026, 11, 24, 7), 205, "", "")
	jutarnji := func() map[time.Time]float64 {
		r, err := arhiva.PostojeciRedci(koren, "dunav", "proba", IzvorRucnog, "vodostaj", "jutarnji")
		if err != nil {
			t.Fatal(err)
		}
		return vrijednosti(r)
	}
	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
		t.Fatal(err)
	}
	if j := jutarnji(); len(j) != 2 || j[zg(2026, 11, 24, 7).UTC()] != 205 {
		t.Fatalf("jutarnji niz: %v", j)
	}
	if r := redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"); len(r) != 0 {
		t.Fatalf("nastao je i satni ručni niz: %v", r)
	}
	if _, err := u.Baza.Exec(`DELETE FROM readings WHERE id = 'r1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Ulozi(zg(2026, 11, 26, 1), true, false); err != nil {
		t.Fatal(err)
	}
	if j := jutarnji(); len(j) != 1 || j[zg(2025, 3, 1, 7).UTC()] != 150 {
		t.Errorf("jutarnji niz nakon brisanja: %v", j)
	}
	if v := prvaVrsta([]string{"jutarnji", "satni"}); v != "satni" {
		t.Errorf("uz satni i jutarnji vrijedi %q", v)
	}
}

// Dva ručna u istom trenutku: vrijedi zadnje upisano. Ručno bez vodostaja
// (na primjer samo temperatura) ne ulazi i ne briše vodostaj u istom
// trenutku.
func TestRucnaIstiTrenutak(t *testing.T) {
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	for _, r := range []struct {
		id      string
		kad     time.Time
		cm      any
		upisano string
	}{
		{"prvo", zg(2026, 11, 24, 7), 205, "2026-11-24 08:00:00"},
		{"drugo", zg(2026, 11, 24, 7), 206, "2026-11-24 09:00:00"},
		{"bez-vodostaja", zg(2026, 11, 24, 7), nil, "2026-11-24 10:00:00"},
		{"samo-temperatura", zg(2026, 11, 23, 7), nil, "2026-11-23 08:00:00"},
	} {
		if _, err := u.Baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, temp_c, source, origin, created_at, updated_at)
			VALUES (?, 'st-proba', ?, ?, 4.5, ?, '', ?, ?)`, r.id, r.kad.UTC(), r.cm, models.ReadingSourceManual, r.upisano, r.upisano); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
		t.Fatal(err)
	}
	if r := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj")); len(r) != 1 || r[zg(2026, 11, 24, 7).UTC()] != 206 {
		t.Fatalf("prva noć: %v, želim zadnje upisano", r)
	}
	if _, err := u.Baza.Exec(`UPDATE readings SET updated_at = '2026-11-25 08:00:00' WHERE id = 'prvo'`); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Ulozi(zg(2026, 11, 26, 1), true, false); err != nil {
		t.Fatal(err)
	}
	if r := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj")); len(r) != 1 || r[zg(2026, 11, 24, 7).UTC()] != 205 {
		t.Errorf("druga noć: %v, želim ponovno upisano", r)
	}
}

// Odluke (19. 12. 2026.), nalaz 4 pregleda: svježa svake noći obilazi i
// letve koje imaju samo ručna očitanja, ako već imaju mapu u stablu. Letvi
// bez mape mapu ne pravi, nego je broji. Letva ulazi u gradnju i paket samo
// kad se ručni niz promijenio.
func TestSamoRucneLetve(t *testing.T) {
	u, koren := cvor(t)
	rucno(t, u, "r1", zg(2026, 11, 24, 7), 205, "", "")
	if _, err := u.Baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, origin, created_at, updated_at)
		VALUES ('bm', 'st-bez-mape', ?, 205, ?, '', datetime('now'), datetime('now'))`, zg(2026, 11, 24, 7).UTC(), models.ReadingSourceManual); err != nil {
		t.Fatal(err)
	}
	prva, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
	if err != nil || !slices.Equal(prva.Letve, []string{"proba"}) || !slices.Equal(prva.RucneBezMape, []string{"bez-mape"}) {
		t.Fatalf("prva noć: %+v (%v)", prva, err)
	}
	if r := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj")); r[zg(2026, 11, 24, 7).UTC()] != 205 {
		t.Fatalf("ručno nije uloženo: %v", r)
	}
	if puts, err := filepath.Glob(filepath.Join(koren, "*", "bez-mape")); err != nil || len(puts) != 0 {
		t.Errorf("letvi bez mape napravljena je mapa: %v %v", puts, err)
	}
	druga, err := u.Ulozi(zg(2026, 11, 26, 1), true, false)
	if err != nil || len(druga.Letve) != 0 || len(druga.Preskocene) != 0 {
		t.Errorf("druga noć bez promjene: %+v (%v)", druga, err)
	}
	if s := druga.RucneBezMapeUkratko(); s != "1 letvi ima samo ručna očitanja, a mapu u stablu nemaju, pa im se ručna ne ulažu: bez-mape" {
		t.Errorf("redak dnevnika: %q", s)
	}
	if err := os.WriteFile(filepath.Join(koren, "dunav", "proba", "proba_cop-rucno_vodostaj_satni_2026.csv"),
		[]byte("vrijeme_utc;vodostaj_cm\nnije-datum;1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rucno(t, u, "r2", zg(2026, 11, 26, 7), 204, "", "")
	if treca, err := u.Ulozi(zg(2026, 11, 27, 1), true, false); err != nil || !preskocenaSamo(treca, "proba") {
		t.Errorf("pokvaren ručni niz letve bez živog izvora: %+v (%v)", treca, err)
	}
}

// upisanih je koliko ručnih letve drži popis onoga što je svježa upisala.
func upisanih(t *testing.T, u *Ulagac, letva string) int {
	t.Helper()
	p, err := citajPopisRucnih(u.Koren)
	if err != nil {
		t.Fatal(err)
	}
	return len(p[letva])
}

// Ručni niz koji arhiva drži, a u stablu nema datoteku, ne dira se, kao ni
// drugi zatečeni nizovi.
func TestRucnaZatecenaUArhivi(t *testing.T) {
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	rucno(t, u, "r1", zg(2026, 11, 24, 7), 205, "", "")
	u.Arhiva = primljenaArhiva(t, map[string]string{
		"dunav/proba/proba_cop-rucno_vodostaj_satni_2025.csv": dvaSata,
	}, "proba")
	iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(iz.Zateceni, "proba cop-rucno/vodostaj") {
		t.Errorf("zatečeni: %v", iz.Zateceni)
	}
	if r := redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"); len(r) != 0 {
		t.Errorf("zatečeni ručni niz dobio je datoteku: %+v", r)
	}
}

// Ručno očitanje iz baze ide u stablo kako je očitano na letvi, a na
// današnju kotu nule svodi ga gradnja arhive, jednom: baza ručna očitanja
// pri promjeni kote ne preračunava (promjena kote letve u registru ne dira
// očitanja). Očitanje od dana promjene ostaje kakvo je.
func TestRucnoNaKotuJednom(t *testing.T) {
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	rucno(t, u, "prije", zg(2026, 11, 2, 7), 150, "", "")
	rucno(t, u, "poslije", zg(2026, 11, 4, 7), 140, "", "")
	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
		t.Fatal(err)
	}
	stablo := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"))
	if stablo[zg(2026, 11, 2, 7).UTC()] != 150 || stablo[zg(2026, 11, 4, 7).UTC()] != 140 {
		t.Fatalf("u stablu: %v", stablo)
	}
	if err := os.WriteFile(filepath.Join(koren, "promjene-kote.csv"),
		[]byte("letva;datum;pomak_cm\nproba;2026-11-03;12\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	baza := filepath.Join(t.TempDir(), "vodostaji.db")
	nula, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = nula // gradnja piše napredak na izlaz
	_, err = arhiva.Izgradi(koren, baza, "proba", io.Discard)
	os.Stdout = stdout
	_ = nula.Close() // prazan izlaz, ništa se ne gubi
	if err != nil {
		t.Fatal(err)
	}
	a, err := sql.Open("sqlite", baza)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() }) // arhiva samo za čitanje u testu
	for kad, ocekivano := range map[time.Time]float64{zg(2026, 11, 2, 7): 162, zg(2026, 11, 4, 7): 140} {
		var v float64
		if err := a.QueryRow(`SELECT o.vrijednost FROM ocitanja o JOIN nizovi n ON n.id = o.niz
			WHERE n.letva = 'proba' AND n.izvor = ? AND o.vrijeme = ?`, IzvorRucnog, kad.Unix()).Scan(&v); err != nil {
			t.Fatalf("%v: %v", kad, err)
		}
		if v != ocekivano {
			t.Errorf("%v: u arhivi %v, želim %v", kad, v, ocekivano)
		}
	}
}

// Ručni niz u stablu koji se ne da pročitati ne pušta upis: letva se
// preskoči s razlogom i uloži se idući put, a ni starija ručna nisu
// zabilježena kao uložena.
func TestRucnaPokvarenNizUStablu(t *testing.T) {
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	for _, s := range []struct {
		ime string
		kad time.Time
	}{{"starije", zg(2026, 10, 1, 7)}, {"zadnje", zg(2026, 11, 24, 7)}} {
		t.Run(s.ime, func(t *testing.T) {
			rucno(t, u, s.ime, s.kad, 205, "", "")
			pokvaren := filepath.Join(koren, "dunav", "proba", "proba_cop-rucno_vodostaj_satni_2026.csv")
			if err := os.WriteFile(pokvaren, []byte("vrijeme_utc;vodostaj_cm\nnije-datum;1\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
			if err != nil || !preskocenaSamo(iz, "proba") {
				t.Fatalf("pokvaren ručni niz: %+v (%v)", iz, err)
			}
			if n := upisanih(t, u, "proba"); n != 0 {
				t.Errorf("ručna zabilježena kao upisana: %d", n)
			}
			if _, err := u.Baza.Exec(`DELETE FROM readings WHERE id = ?`, s.ime); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Kvar baze pri čitanju ručnih očitanja ili pri bilježenju uloženog ne
// prolazi tiho: letva ide među preskočene.
func TestRucnaKvarBaze(t *testing.T) {
	for ime, kvar := range map[string]string{
		"ručno koje nije broj": `INSERT INTO readings (id, station_id, measured_at, level_cm, source, origin, created_at, updated_at)
			VALUES ('kvar', 'st-proba', '2026-11-20 06:00:00', 'nije-broj', 'RUČNO', '', datetime('now'), datetime('now'))`,
	} {
		t.Run(ime, func(t *testing.T) {
			u, _ := cvor(t)
			upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
			if _, err := u.Baza.Exec(kvar); err != nil {
				t.Fatal(err)
			}
			iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
			if err != nil || !preskocenaSamo(iz, "proba") {
				t.Errorf("%s: %+v (%v)", ime, iz, err)
			}
		})
	}
}

// Pokvaren ispravljeni niz u stablu preskoči letvu prije ručnih očitanja:
// ništa od nje nije zabilježeno kao uloženo.
func TestPokvarenIspravljeniPrijeRucnih(t *testing.T) {
	u, koren := cvor(t)
	sirovo := 205
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, &sirovo, nil, "")
	rucno(t, u, "r1", zg(2026, 11, 24, 7), 209, "", "")
	pokvaren := filepath.Join(koren, "dunav", "proba", "proba_hv-uzivo-ispravljeno_vodostaj_satni_2026.csv")
	if err := os.WriteFile(pokvaren, []byte("vrijeme_utc;vodostaj_cm\nnije-datum;1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
	if err != nil || !preskocenaSamo(iz, "proba") {
		t.Fatalf("pokvaren ispravljeni niz: %+v (%v)", iz, err)
	}
	if r := redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj"); len(r) != 0 {
		t.Errorf("ručna su uložena iza pokvarenog niza: %+v", r)
	}
}

// Greška popisa upisanih pri upisu i micanju, arhive pri pitanju za
// zatečeni niz i baze pri izboru letava ne prolazi tiho.
func TestRucnaKvarPopisaIArhive(t *testing.T) {
	t.Run("upis u popis odbijen", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("prava na mapi ovdje ne zaustavljaju upis")
		}
		u, koren := cvor(t)
		rucno(t, u, "r1", zg(2026, 11, 24, 7), 205, "", "")
		// u mapu letve smije se pisati, a u korijen stabla, gdje stoji popis, ne
		if err := os.MkdirAll(filepath.Join(koren, "dunav", "proba"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(koren, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(koren, 0o755) }) //nolint:errcheck // da TempDir može obrisati stablo
		if iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil || !preskocenaSamo(iz, "proba") {
			t.Errorf("upis odbijen: %+v (%v)", iz, err)
		}
	})
	t.Run("micanje iz popisa odbijeno", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("prava na mapi ovdje ne zaustavljaju upis")
		}
		u, koren := cvor(t)
		rucno(t, u, "r1", zg(2026, 11, 24, 7), 205, "", "")
		if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
			t.Fatal(err)
		}
		if _, err := u.Baza.Exec(`DELETE FROM readings WHERE id = 'r1'`); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(koren, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(koren, 0o755) }) //nolint:errcheck // da TempDir može obrisati stablo
		if iz, err := u.Ulozi(zg(2026, 11, 26, 1), true, false); err != nil || !preskocenaSamo(iz, "proba") {
			t.Errorf("micanje odbijeno: %+v (%v)", iz, err)
		}
	})
	t.Run("arhiva bez nizova", func(t *testing.T) {
		u, _ := cvor(t)
		rucno(t, u, "r1", zg(2026, 11, 24, 7), 205, "", "")
		prazna, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "prazna.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = prazna.Close() }) // prazna baza samo za čitanje
		u.Arhiva = prazna
		if iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil || !preskocenaSamo(iz, "proba") {
			t.Errorf("arhiva bez nizova: %+v (%v)", iz, err)
		}
	})
}

// Kad svježa iz stabla makne ručno očitanje (obrisano u programu ili više
// ne ulazi), letva dobije veliku promjenu, da ga maknu i drugi čvorovi koji
// su ga dobili paketom. Vrijedi i za letvu sa samo ručnima i za živu letvu;
// novo i ispravljeno ručno nije velika promjena. Nalaz pregleda #1113.
func TestMaknutoRucnoJeVelikaPromjena(t *testing.T) {
	for _, ziva := range []bool{false, true} {
		u, _ := cvor(t)
		zivo := func(dan int) {
			if ziva {
				upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, dan, 10), 210, nil, nil, "")
			}
		}
		zivo(24)
		rucno(t, u, "r1", zg(2026, 11, 23, 7), 205, "", "")
		rucno(t, u, "r2", zg(2026, 11, 24, 7), 206, "", "")
		if iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil || !slices.Contains(iz.Letve, "proba") {
			t.Fatalf("živa %v, prva noć: %+v (%v)", ziva, iz, err)
		}
		velika(t, u, "proba")
		zivo(25)
		if _, err := u.Baza.Exec(`UPDATE readings SET level_cm = 204 WHERE id = 'r1'`); err != nil {
			t.Fatal(err)
		}
		if iz, err := u.Ulozi(zg(2026, 11, 26, 1), true, false); err != nil || len(iz.Velike) != 0 || velika(t, u, "proba") {
			t.Errorf("živa %v, ispravak: velike %v (%v)", ziva, iz.Velike, err)
		}
		zivo(26)
		if _, err := u.Baza.Exec(`DELETE FROM readings WHERE id = 'r2'`); err != nil {
			t.Fatal(err)
		}
		if iz, err := u.Ulozi(zg(2026, 11, 27, 1), true, false); err != nil || !slices.Equal(iz.Velike, []string{"proba"}) || !velika(t, u, "proba") {
			t.Errorf("živa %v, brisanje: velike %v (%v)", ziva, iz.Velike, err)
		}
	}
}

// Popis upisanih koji postoji, a ne da se pročitati, ne smije se pregaziti
// praznim: ručna se te noći preskaču, ostatak ulaganja ide, a greška se
// javi jednom. Kad se popis opet da pročitati, ručna se ulože i maknu kao
// inače. Nalaz pregleda #1113.
func TestPopisRucnihKojiSeNeDaProcitati(t *testing.T) {
	for _, ziva := range []bool{false, true} {
		u, koren := cvor(t)
		zivo := func(dan int) {
			if ziva {
				upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, dan, 10), 210, nil, nil, "")
			}
		}
		zivo(24)
		rucno(t, u, "r1", zg(2026, 11, 24, 7), 205, "", "")
		if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
			t.Fatal(err)
		}
		put := filepath.Join(koren, datotekaRucnih)
		if err := os.Rename(put, put+".sa-strane"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(put, 0o755); err != nil { // mapa umjesto datoteke: postoji, a ne da se pročitati
			t.Fatal(err)
		}
		zivo(25)
		if _, err := u.Baza.Exec(`DELETE FROM readings WHERE id = 'r1'`); err != nil {
			t.Fatal(err)
		}
		rucno(t, u, "r2", zg(2026, 11, 25, 7), 206, "", "")
		iz, err := u.Ulozi(zg(2026, 11, 26, 1), true, false)
		if err == nil || strings.Count(err.Error(), "ručna te noći nisu uložena") != 1 || len(iz.Preskocene) != 0 {
			t.Errorf("živa %v, nečitljiv popis: %+v, %v", ziva, iz, err)
		}
		if r := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj")); len(r) != 1 || r[zg(2026, 11, 24, 7).UTC()] != 205 {
			t.Errorf("živa %v, uz nečitljiv popis ručna su %v, želim ih netaknuta", ziva, r)
		}
		if st, err := os.Stat(put); err != nil || !st.IsDir() {
			t.Errorf("živa %v, nečitljiv popis je pregažen: %v", ziva, err)
		}
		if err := os.Remove(put); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(put+".sa-strane", put); err != nil {
			t.Fatal(err)
		}
		zivo(26)
		if _, err := u.Ulozi(zg(2026, 11, 27, 1), true, false); err != nil {
			t.Fatal(err)
		}
		if r := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj")); len(r) != 1 || r[zg(2026, 11, 25, 7).UTC()] != 206 {
			t.Errorf("živa %v, nakon popravka ručna su %v", ziva, r)
		}
	}
}

// Popis upisanih čita se i kad su mu redci završeni s „\r\n”.
func TestPopisRucnihSCRLF(t *testing.T) {
	p, err := razumiPopisRucnih(glavaRucnih + "\r\nproba;2026-11-24T06:00:00Z;205\r\n")
	if err != nil || p["proba"][zg(2026, 11, 24, 7).Unix()] != 205 {
		t.Errorf("popis %v, %v", p, err)
	}
}

// Mjerni uređaj šuti od prve noći, a operater ispravi staro ručno očitanje
// i upiše novo: iduće noći oba su u stablu, letva se gradi i čeka paket,
// koji ide kad je na redu. Letva koja ima samo ručno bez vodostaja ne broji
// se među letvama bez mape. Nalaz pregleda #1113.
func TestUredjajSutiOdPrveNoci(t *testing.T) {
	u, koren := cvor(t)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 210, nil, nil, "")
	rucno(t, u, "staro", zg(2026, 11, 1, 7), 190, "", "")
	if _, err := u.Baza.Exec(`INSERT INTO readings (id, station_id, measured_at, temp_c, source, origin, created_at, updated_at)
		VALUES ('samo-temp', 'st-bez-mape', ?, 4.5, ?, '', datetime('now'), datetime('now'))`, zg(2026, 11, 24, 7).UTC(), models.ReadingSourceManual); err != nil {
		t.Fatal(err)
	}
	prva, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
	if err != nil || !slices.Equal(prva.Letve, []string{"proba"}) || len(prva.RucneBezMape) != 0 {
		t.Fatalf("prva noć: %+v (%v)", prva, err)
	}
	if err := Izdano(u.Baza, []string{"proba"}, 1, zg(2026, 11, 25, 2)); err != nil {
		t.Fatal(err)
	}

	// uređaj od tada ne javlja ništa
	if _, err := u.Baza.Exec(`UPDATE readings SET level_cm = 191 WHERE id = 'staro'`); err != nil {
		t.Fatal(err)
	}
	rucno(t, u, "novo", zg(2026, 11, 25, 7), 207, "", "")
	druga, err := u.Ulozi(zg(2026, 11, 26, 1), true, false)
	if err != nil || !slices.Equal(druga.Letve, []string{"proba"}) || len(druga.Preskocene) != 0 {
		t.Fatalf("druga noć: %+v (%v)", druga, err)
	}
	if r := vrijednosti(redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj")); len(r) != 2 ||
		r[zg(2026, 11, 1, 7).UTC()] != 191 || r[zg(2026, 11, 25, 7).UTC()] != 207 {
		t.Errorf("ručna u stablu: %v", r)
	}
	if naRedu, err := NaRedu(u.Baza, zg(2026, 11, 26, 2)); err != nil || len(naRedu) != 0 {
		t.Errorf("paket prije reda: %v (%v)", naRedu, err)
	}
	if naRedu, err := NaRedu(u.Baza, zg(2026, 11, 25, 2).Add(IzdajSvakih)); err != nil || !slices.Equal(naRedu, []string{"proba"}) {
		t.Errorf("paket kad je na redu: %v (%v)", naRedu, err)
	}
}

// Nalaz pregleda #1113: letva bez paketa više ne čeka, a velika promjena i
// vrijeme zadnjeg paketa ostaju, pa iduće ulaganje odmah ide paketom.
func TestBezPaketaZadrziVelikuPromjenu(t *testing.T) {
	u, _ := cvor(t)
	if err := Pripremi(u.Baza); err != nil {
		t.Fatal(err)
	}
	sada := zg(2026, 12, 19, 1)
	prije := sada.AddDate(0, 0, -2).Unix()
	if _, err := u.Baza.Exec(`INSERT INTO svjeza_arhiva (kljuc, vrsta, do, ulozeno, ceka, velika, izdano)
		VALUES ('proba', 'letva', ?, ?, 1, 1, ?)`, sada.Unix(), sada.Unix(), prije); err != nil {
		t.Fatal(err)
	}
	if err := BezPaketa(u.Baza, []string{"proba"}); err != nil {
		t.Fatal(err)
	}
	var ceka, velika int
	var izdano int64
	if err := u.Baza.QueryRow(`SELECT ceka, velika, izdano FROM svjeza_arhiva WHERE kljuc = 'proba'`).Scan(&ceka, &velika, &izdano); err != nil ||
		ceka != 0 || velika != 1 || izdano != prije {
		t.Errorf("ceka %d, velika %d, izdano %d (%v)", ceka, velika, izdano, err)
	}
	if naRedu, err := NaRedu(u.Baza, sada); err != nil || len(naRedu) != 0 {
		t.Errorf("na redu bez novog ulaganja: %v (%v)", naRedu, err)
	}
	if _, err := u.Baza.Exec(`UPDATE svjeza_arhiva SET ceka = 1`); err != nil {
		t.Fatal(err)
	}
	if naRedu, err := NaRedu(u.Baza, sada.Add(time.Hour)); err != nil || !slices.Equal(naRedu, []string{"proba"}) {
		t.Errorf("na redu nakon idućeg ulaganja: %v (%v)", naRedu, err)
	}
}
