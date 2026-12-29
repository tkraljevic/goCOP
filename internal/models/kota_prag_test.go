package models

import (
	"strings"
	"testing"
)

func letvaHEP(s *Station) { s.Code, s.KotaNM = "gvb-izmisljena", true }

// Prag se upisuje u centimetrima ili kao kota, ovisno o tome što letva prima
// za vodostaj. Poruka je nastavak rečenice koja kaže u kojem polju što piše.
func TestPragIzUnosa(t *testing.T) {
	obicna := jezerce(bezOznake, sNulom(210))
	sNulomSt, bezNuleSt := jezerce(sNulom(210)), jezerce()
	const uCm = "upiši prag u centimetrima na letvi, npr. 350"
	for _, c := range []struct {
		opis     string
		st       Station
		v        float64
		uMetrima bool
		cm       int
		greska   string
	}{
		{"cm na običnoj letvi", obicna, 350, false, 350, ""},
		{"negativan prag", obicna, -20, false, -20, ""},
		{"decimale na običnoj letvi", obicna, 12.5, true, 0, "a prag je cijeli broj centimetara na letvi, npr. 350"},
		{"kota u metrima na običnoj letvi", obicna, 213.5, true, 0, "a to su metri nad morem. Prag se uspoređuje s vodostajem na letvi, pa po koti nema stadija obrane: " +
			uCm + ". Kotu prima samo letva s uključenom kvačicom „Akumulacija ili retencija”"},
		{"kota u cm na običnoj letvi", obicna, 21350, false, 0, "a to izgleda kao kota vode. Prag se uspoređuje s vodostajem na letvi, pa po koti nema stadija obrane: " +
			uCm + ". Kotu prima samo letva s uključenom kvačicom „Akumulacija ili retencija”"},

		{"kota na akumulaciji s nulom", sNulomSt, 213.5, true, 21350, ""},
		{"kota ispod nule", sNulomSt, 209.8, true, 20980, ""},
		{"cm na akumulaciji s nulom", sNulomSt, 350, false, 350, ""},
		{"najviši vodostaj", sNulomSt, 240, true, 24000, ""},
		{"kota iznad najvišeg vodostaja", sNulomSt, 240.01, true, 0, "a to bi bilo 3001 cm na letvi, što nije moguće. Provjeri broj i kotu nule letve (210,00 m n. J. m.)"},
		{"kota daleko ispod nule", sNulomSt, 112.5, true, 0, "a to bi bilo −9750 cm na letvi, što nije moguće. Provjeri broj i kotu nule letve (210,00 m n. J. m.)"},
		{"kota u cm uz nulu", sNulomSt, 21350, false, 0, "a to izgleda kao kota vode. Kotu upiši u metrima, npr. 213,50"},
		{"preniska kota", sNulomSt, 49.99, true, 0, "a kota vode je od 50 do 400 m"},

		{"kota bez nule", bezNuleSt, 213.5, true, 21350, ""},
		{"najniža kota bez nule", bezNuleSt, 50, true, 5000, ""},
		{"najviša kota bez nule", bezNuleSt, 400, true, 40000, ""},
		{"kota u cm bez nule", bezNuleSt, 21350, false, 21350, ""},
		{"previsoka kota bez nule", bezNuleSt, 400.01, true, 0, "a kota vode je od 50 do 400 m"},
		{"cm bez nule", bezNuleSt, 350, false, 0, "a letva nema kotu nule, pa se prag upisuje kao kota vode u m n. J. m., npr. 112,50"},
		{"cm uz privremenu nulu", jezerce(bezOznake, sNulom(0)), 350, false, 0, "a letva nema kotu nule, pa se prag upisuje kao kota vode u m n. J. m., npr. 112,50"},
		{"cm bez nule, a prag već upisan", jezerce(sPragom(21350)), 350, false, 0, "npr. 213,50"},

		{"kota na letvi s uređajem bez nule", jezerce(sUredjajem), 213.5, true, 0, "a to je kota vode. Letva nema kotu nule u Trstu, a uređaj šalje centimetre: " + uCm},
		{"cm na letvi s uređajem bez nule", jezerce(sUredjajem), 350, false, 350, ""},

		{"kota na letvi HEP-a", jezerce(letvaHEP), 213.5, true, 21350, ""},
		{"kota u cm na letvi HEP-a", jezerce(letvaHEP), 21350, false, 21350, ""},
	} {
		cm, err := c.st.PragIzUnosa(c.v, c.uMetrima)
		switch {
		case c.greska == "" && (err != nil || cm != c.cm):
			t.Errorf("%s: %d, %v; treba %d", c.opis, cm, err, c.cm)
		case c.greska != "" && (err == nil || !strings.HasSuffix(err.Error(), c.greska)):
			t.Errorf("%s: greška %v, a treba reći %q", c.opis, err, c.greska)
		}
	}
}

// Obrazac kotu u polju praga nudi samo na letvi koja je prima i za vodostaj.
func TestPragUKoti(t *testing.T) {
	for _, c := range []struct {
		opis string
		st   Station
		kota bool
	}{
		{"akumulacija s nulom", jezerce(sNulom(210)), true},
		{"akumulacija bez nule", jezerce(), true},
		{"privremena nula", jezerce(bezOznake, sNulom(0)), true},
		{"akumulacija bez nule, a s uređajem", jezerce(sUredjajem), false},
		{"obična letva", jezerce(bezOznake, sNulom(210)), false},
		{"letva HEP-a po oznaci kote", Station{KotaNM: true}, true},
		{"letva HEP-a po šifri", Station{Code: "gvb-izmisljena"}, true},
	} {
		if k := c.st.PragUKoti(); k != c.kota {
			t.Errorf("%s: prima kotu %v, a treba %v", c.opis, k, c.kota)
		}
	}
}

// Kota se u polju piše u metrima, vodostaj s predznakom, a prag bez broja
// onako kako je zapisan u Planu.
func TestPragZaPolje(t *testing.T) {
	for treba, prag := range map[string]Threshold{
		"+350":                 {Cm: cmK(350)},
		"-20":                  {Cm: cmK(-20)},
		"213,50":               {Cm: cmK(21350)},
		"50,00":                {Cm: cmK(5000)},
		"prema uputi iz Plana": {Raw: "prema uputi iz Plana"},
		"":                     {},
	} {
		if p := prag.ZaPolje(); p != treba {
			t.Errorf("polje %q, a treba %q", p, treba)
		}
	}
	uzNulu := jezerce(sNulom(210), sPragom(21350))
	uzNulu.PreracunajPragove()
	if *uzNulu.Prep.Cm != 350 || uzNulu.Prep.ZaPolje() != "213,50" {
		t.Errorf("uz nulu prag je %d cm, u polju %q; treba 350 i 213,50", *uzNulu.Prep.Cm, uzNulu.Prep.ZaPolje())
	}
}

// Letva HEP-a vodi samo kotu, pa joj se nijedan prag ne izostavlja; ostalima
// ostaju samo pragovi u istoj vrsti broja kao vodostaj.
func TestUsporediviPragovi(t *testing.T) {
	pragovi := func(s *Station) {
		s.Prep, s.Regular = Threshold{Cm: cmK(21350)}, Threshold{Cm: cmK(400)}
	}
	for _, c := range []struct {
		opis             string
		st               Station
		vodostaj         int
		pripremno, redov bool
	}{
		{"kota", jezerce(pragovi), 21400, true, false},
		{"vodostaj u cm", jezerce(pragovi), 410, false, true},
		{"letva HEP-a", jezerce(letvaHEP, pragovi), 21400, true, true},
	} {
		u := c.st.UsporediviPragovi(c.vodostaj)
		if (u.Prep.Cm != nil) != c.pripremno || (u.Regular.Cm != nil) != c.redov {
			t.Errorf("%s: pripremno %v, redovna %v", c.opis, u.Prep.Cm != nil, u.Regular.Cm != nil)
		}
		if c.st.Prep.Cm == nil || c.st.Regular.Cm == nil {
			t.Errorf("%s: zadana letva ostala je bez praga", c.opis)
		}
	}
}

// U knjigu ide letva s pragovima kakvi su upisani, a ona na površini zadrži
// preračunate.
func TestLetvaZaKnjigu(t *testing.T) {
	st := jezerce(sNulom(210), sPragom(21350), func(s *Station) { s.Regular = Threshold{Cm: cmK(400)} })
	st.PreracunajPragove()
	u := st.ZaKnjigu()
	if *u.Prep.Cm != 21350 || *u.Regular.Cm != 400 || u.State.Cm != nil {
		t.Errorf("u knjigu bi išli pragovi %d i %d, izvanredno stanje %v", *u.Prep.Cm, *u.Regular.Cm, u.State.Cm)
	}
	if *st.Prep.Cm != 350 {
		t.Errorf("na površini je prag %d, a treba 350", *st.Prep.Cm)
	}
	u.PreracunajPragove()
	if *u.Prep.Cm != 350 {
		t.Errorf("ponovno pročitana letva ima prag %d, a treba 350", *u.Prep.Cm)
	}
}
