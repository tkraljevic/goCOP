package arhiva

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Usporedba prije upisa broji ono što će se poslije stvarno pročitati iz
// datoteke. Letva i brojke su izmišljene.
func TestUsporediUpis(t *testing.T) {
	koren := t.TempDir()
	sat := func(s string) time.Time {
		v, err := time.Parse("2006-01-02 15:04", s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	usporedi := func(novi ...Redak) RazlikaUpisa {
		t.Helper()
		r, err := UsporediUpis(koren, "dunav", "primjerovo", "pegelonline", "vodostaj", "satni", novi)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := usporedi(Redak{Vrijeme: sat("2026-10-24 10:00"), Vrijednost: 1}); r != (RazlikaUpisa{Novih: 1}) {
		t.Errorf("prazno stablo: %+v", r)
	}
	// 0:00 i 1:00 UTC 25. 10. kod nas su oba 2 sata; u datoteci je to jedan sat
	stari := []Redak{
		{Vrijeme: sat("2026-10-24 10:00"), Vrijednost: 1},
		{Vrijeme: sat("2026-10-25 00:00"), Vrijednost: 2},
		{Vrijeme: sat("2026-10-25 01:00"), Vrijednost: 3},
		{Vrijeme: sat("2026-10-26 10:00"), Vrijednost: 4},
	}
	if _, err := Upisi(koren, "dunav", "primjerovo", "pegelonline", "vodostaj", "satni", stari); err != nil {
		t.Fatal(err)
	}
	if r := usporedi(stari...); r != (RazlikaUpisa{Zateceno: 3}) {
		t.Errorf("isti niz: %+v", r)
	}
	r := usporedi(Redak{Vrijeme: sat("2026-10-25 01:00"), Vrijednost: 9}, Redak{Vrijeme: sat("2026-10-27 10:00"), Vrijednost: 5})
	if r.Zateceno != 3 || r.Novih != 1 || r.Promijenjenih != 1 || r.Ostaje() != 2 || r.Nestaje != 2 ||
		!r.OdNestaje.Equal(sat("2026-10-24 10:00")) || !r.DoNestaje.Equal(sat("2026-10-26 10:00")) {
		t.Errorf("preklapanje: %+v", r)
	}

	put := filepath.Join(koren, "dunav", "primjerovo", "primjerovo_pegelonline_vodostaj_satni_2027.csv")
	if err := os.WriteFile(put, []byte("vrijeme_utc;vodostaj_cm\nkrivo;1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := UsporediUpis(koren, "dunav", "primjerovo", "pegelonline", "vodostaj", "satni", stari); err == nil {
		t.Error("niz koji se ne da pročitati je prošao")
	}
}
