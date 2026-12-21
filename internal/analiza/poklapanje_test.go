package analiza

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	gocopdb "gocop/internal/db"
)

// Paket iz arhive izgrađene prije nego što je kvar upisan u popis ne smije
// imati vrijednost koju arhiva izgrađena s tim kvarom ne bi dala. Dan s
// izbačenim satom paket računa iz ostalih sati, kao nova gradnja; jutarnje
// očitanje u kvaru otpada. Oba kvara su prije 1970., gdje je gradnja dan
// prije računala dijeljenjem prema nuli. Brojke su izmišljene.
func TestPaketSePoklapaSNovomGradnjom(t *testing.T) {
	koren := t.TempDir()
	alfa := filepath.Join(koren, "drava", "alfa")
	upisiDatoteku(t, filepath.Join(alfa, "alfa_letva-hv_vodostaj_satni_1969.csv"), satiOko1970())
	upisiDatoteku(t, filepath.Join(alfa, "alfa_cop_vodostaj_jutarnji_1960.csv"),
		"vrijeme_utc;vodostaj_cm\n1960-05-02 07:00:00;150\n1960-05-04 07:00:00;152\n")
	stara := izgradiArhivu(t, koren)
	upisiDatoteku(t, filepath.Join(koren, "kvarovi.csv"), "letva;izvor;velicina;od;do;najmanje;najvise;napomena\n"+
		"alfa;letva-hv;vodostaj;1969-12-31 20:00;1969-12-31 20:00;;;skok\n"+
		"alfa;cop;vodostaj;1960-05-02;1960-05-02;;;krivo očitano\n")
	nova := izgradiArhivu(t, koren)

	izStare, izNove := paketIz(t, stara, koren), paketIz(t, nova, koren)
	for _, ime := range []string{"satni.csv.gz", "dnevni.csv.gz"} {
		novi := map[string]bool{}
		for _, r := range strings.Split(procitaj(t, izNove, ime), "\n") {
			novi[r] = true
		}
		for _, r := range strings.Split(procitaj(t, izStare, ime), "\n") {
			if !novi[r] {
				t.Errorf("%s: redak %q nova gradnja ne bi dala", ime, r)
			}
		}
	}
	dnevni := procitaj(t, izStare, "dnevni.csv.gz")
	for dan, ostaje := range map[string]bool{"1960-05-02": false, "1960-05-04": true, "1969-12-31": true, "1970-01-01": true} {
		if strings.Contains(dnevni, ",vodostaj,"+dan+",") != ostaje {
			t.Errorf("dan %s u paketu: %v, želim %v\n%s", dan, !ostaje, ostaje, dnevni)
		}
	}
}

// satiOko1970 je satni niz od 31. 12. 1969. u 0 h do 1. 1. 1970. u 23 h po
// UTC-u, u našem satu: 200 cm, a 1970. 100 cm, osim sata 1969-12-31
// 19:00 UTC sa 320 cm.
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
		fmt.Fprintf(&b, "%s;%d\n", time.Unix(u, 0).In(arhiva.Zagreb).Format(time.DateTime), v)
	}
	return b.String()
}

func upisiDatoteku(t *testing.T, put, sadrzaj string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(put), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(put, []byte(sadrzaj), 0o644); err != nil {
		t.Fatal(err)
	}
}

// izgradiArhivu gradi arhivu iz stabla i otvara je samo za čitanje.
func izgradiArhivu(t *testing.T, koren string) *sql.DB {
	t.Helper()
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	if _, err := arhiva.Izgradi(koren, put, "", nil); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", gocopdb.SamoZaCitanje(put))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close() // samo čita, nema što spremiti
	})
	return db
}

// paketIz slaže paket iz arhive i vraća njegovu mapu.
func paketIz(t *testing.T, db *sql.DB, koren string) string {
	t.Helper()
	mapa := filepath.Join(t.TempDir(), "paket")
	letve := []Letva{{Sifra: "alfa", Naziv: "Alfa", Rijeka: "Drava", Stacionaza: "rkm 1", Drzava: "HR"}}
	if _, err := Slozi(t.Context(), Ulaz{Arhiva: db, Stablo: koren, Letve: letve, BezPrognoza: true, Snijeg: snijegProbe()}, mapa); err != nil {
		t.Fatal(err)
	}
	return mapa
}
