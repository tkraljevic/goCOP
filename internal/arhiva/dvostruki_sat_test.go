package arhiva

import (
	"path/filepath"
	"testing"
	"time"
)

// Sat koji se pri povratku na zimsko vrijeme javlja dvaput ne da se razlikovati
// u našem CSV-u, i to je poznata granica zapisa.
//
// Hrvatski izvori drže LOKALNO vrijeme u stupcu nazvanom vrijeme_utc i mi ih
// tako i pišemo. Pri povratku na zimsko vrijeme 02 h dolazi dvaput — jednom po
// ljetnom, jednom po zimskom — a oba ispadnu isti redak "…02:00:00". Vrijednost
// se ne gubi pri pisanju: oba retka su u datoteci. Dopuna ih po redu u datoteci
// opet razdvoji i oba zadrži (ponovljeni_sat.go), a gradnja od njih u arhivu
// upiše jednu vrijednost, onu zadnju.
//
// Na Dalju je to bila točno jedna vrijednost od 225.622. Više od toga ne može
// ni biti: po jedna po postaji i po jesenskom prijelazu, i to samo ondje gdje je
// izvor uopće razlikovao ta dva sata — HIS2000 izvozi lokalno vrijeme, pa je kod
// njega razlika izgubljena već u njihovoj datoteci.
//
// Pravi lijek je zapisati pomak u samom vremenu (…02:00:00+02:00). To mijenja
// oblik svake datoteke u stablu i čitanje u gradnji, pa stoji kao zaseban posao.
func TestDvostrukiSatPriPovratkuNaZimsko(t *testing.T) {
	zg, err := time.LoadLocation("Europe/Zagreb")
	if err != nil {
		t.Fatal(err)
	}
	// 28.9.1986. sat se vratio s 03 na 02.
	poLjetnom := time.Date(1986, 9, 28, 0, 0, 0, 0, time.UTC)
	poZimskom := time.Date(1986, 9, 28, 1, 0, 0, 0, time.UTC)
	if poLjetnom.In(zg).Format("15:04") != poZimskom.In(zg).Format("15:04") {
		t.Fatalf("test ne gleda dvostruki sat: %s i %s",
			poLjetnom.In(zg).Format("15:04 MST"), poZimskom.In(zg).Format("15:04 MST"))
	}

	koren := t.TempDir()
	redci := []Redak{{Vrijeme: poLjetnom, Vrijednost: 111}, {Vrijeme: poZimskom, Vrijednost: 222}}
	if _, err := Upisi(koren, "dunav", "proba", "his2000", "vodostaj", "satni", redci); err != nil {
		t.Fatal(err)
	}

	natrag, err := PostojeciRedci(koren, "dunav", "proba", "his2000", "vodostaj", "satni")
	if err != nil {
		t.Fatal(err)
	}
	// Pisanje ne baca ništa, a čitanje za dopunu vraća oba sata kakva su bila.
	if !istiRedci(natrag, redci) {
		t.Errorf("upisano %+v, pročitano %+v", redci, natrag)
	}
	// Gradnja oba čita kao isti trenutak.
	n := &niz{letva: "proba", izvor: "his2000", velicina: "vodostaj", vrsta: "satni",
		datoteke: []string{filepath.Join(koren, "dunav", "proba", "proba_his2000_vodostaj_satni_1986.csv")}}
	zapisi, _, err := procitajNiz(n)
	if err != nil {
		t.Fatal(err)
	}
	if len(zapisi) != 2 || zapisi[0].t != zapisi[1].t || zapisi[1].v != 222 {
		t.Errorf("gradnja je pročitala %+v", zapisi)
	}
}
