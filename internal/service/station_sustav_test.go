package service

import (
	"strings"
	"testing"

	"gocop/internal/models"
)

// Oznaka visinskog sustava ispisuje se uz kotu vode. Nova letva prima samo
// oznake s kojima program računa, a letva koja već ima drugu oznaku zadržava
// je i dalje se može spremiti. Poznata oznaka sprema se velikim slovima.
func TestOznakaVisinskogSustava(t *testing.T) {
	const trst, hvrs = models.ZeroDatumSystemOld, models.ZeroDatumSystemNew
	stranaOznaka := `<img src=x onerror="window.__xss=1">`
	for _, slucaj := range []struct {
		opis                        string
		zatecenaStara, zatecenaNova string
		stara, nova                 string
		zeliStaru, zeliNovu         string
		odbijeno                    bool
	}{
		{opis: "nova letva, zadani sustavi"},
		{opis: "nova letva, oba poznata", stara: trst, nova: hvrs, zeliStaru: trst, zeliNovu: hvrs},
		{opis: "nova letva, zamijenjeni", stara: hvrs, nova: trst, zeliStaru: hvrs, zeliNovu: trst},
		{opis: "nova letva, mala slova", stara: " Trst ", nova: "hvrs71", zeliStaru: trst, zeliNovu: hvrs},
		{opis: "nova letva, nepoznat stari", stara: "Jadran", odbijeno: true},
		{opis: "nova letva, nepoznat novi", nova: "Jadran", odbijeno: true},
		{opis: "nova letva, oznaka HTML-a u starom", stara: stranaOznaka, nova: hvrs, odbijeno: true},
		{opis: "nova letva, oznaka HTML-a u novom", stara: trst, nova: stranaOznaka, odbijeno: true},

		{opis: "zatečena druga oznaka ostaje", zatecenaStara: "Jadran", zatecenaNova: "EVRF", stara: "Jadran", nova: "EVRF", zeliStaru: "Jadran", zeliNovu: "EVRF"},
		{opis: "zatečena s razmakom ostaje", zatecenaStara: "Jadran ", zatecenaNova: hvrs, stara: "Jadran", nova: hvrs, zeliStaru: "Jadran ", zeliNovu: hvrs},
		{opis: "prazna ne briše zatečenu", zatecenaStara: "Jadran", zatecenaNova: hvrs, zeliStaru: "Jadran", zeliNovu: hvrs},
		{opis: "zatečena se ispravlja u poznatu", zatecenaStara: "Jadran", zatecenaNova: hvrs, stara: "trst", nova: hvrs, zeliStaru: trst, zeliNovu: hvrs},
		{opis: "zatečena mala slova", zatecenaStara: "Trst", zatecenaNova: hvrs, stara: "Trst", nova: hvrs, zeliStaru: trst, zeliNovu: hvrs},
		{opis: "zatečena se mijenja u drugu nepoznatu", zatecenaStara: "Jadran", zatecenaNova: hvrs, stara: "Baltik", nova: hvrs, odbijeno: true},
		{opis: "zatečena se ne seli u drugo polje", zatecenaStara: "Jadran", zatecenaNova: hvrs, stara: trst, nova: "Jadran", odbijeno: true},
	} {
		st := &models.Station{ZeroDatumSystem: slucaj.stara, ZeroDatumNewSystem: slucaj.nova, ZeroDatumBalticSystem: "Balti"}
		err := urediSustave(st, &models.Station{ZeroDatumSystem: slucaj.zatecenaStara, ZeroDatumNewSystem: slucaj.zatecenaNova})
		if slucaj.odbijeno {
			if err == nil || !strings.Contains(err.Error(), "visinski sustav") {
				t.Errorf("%s: prošlo ili kriva poruka: %v", slucaj.opis, err)
			}
			continue
		}
		if err != nil || st.ZeroDatumSystem != slucaj.zeliStaru || st.ZeroDatumNewSystem != slucaj.zeliNovu {
			t.Errorf("%s: %q i %q, %v", slucaj.opis, st.ZeroDatumSystem, st.ZeroDatumNewSystem, err)
		}
		// baltička kota ima vlastitu oznaku, koju ova provjera ne gleda
		if st.ZeroDatumBalticSystem != "Balti" {
			t.Errorf("%s: promijenjena baltička oznaka %q", slucaj.opis, st.ZeroDatumBalticSystem)
		}
	}
}
