package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Vrijednosti u ovim testovima su izmišljene.

// kadVrste je izmišljeno jutarnje očitanje 4. 2. 2015. u 7 h
var kadVrste = time.Date(2015, 2, 4, 7, 0, 0, 0, models.Zagreb)

// vrstaOcitanja čita vrstu bilješke očitanja iz baze
func vrstaOcitanja(t *testing.T, p *posluziteljOcitanja, id uuid.UUID) string {
	t.Helper()
	rd, err := p.ocitanja.Get(context.Background(), id)
	if err != nil || rd == nil {
		t.Fatalf("očitanje %s: %+v, %v", id, rd, err)
	}
	return rd.VrstaBiljeske
}

// Obrazac izmjene pokazuje zapisanu vrstu bilješke odabranom, i vrstu iz
// novijeg programa koje na popisu nema, a uz nju nosi vrstu kakva je bila
// pri otvaranju.
func TestObrazacIzmjenePokazujeVrstuBiljeske(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	for vrsta, opcija := range map[string]string{
		models.BiljeskaProcjena: `<option value="PROCJENA" selected>`,
		"PLIMA":                 `<option value="PLIMA" selected>PLIMA (vrsta iz novijeg programa)</option>`,
	} {
		rd := p.upisi(t, "dežurni", kadVrste, -41, func(r *models.Reading) { r.VrstaBiljeske = vrsta })
		w := p.posalji("dežurni", http.MethodGet, "/readings/edit/"+rd.ID.String(), nil, "")
		html := w.Body.String()
		if w.Code != http.StatusOK || !strings.Contains(html, opcija) ||
			!strings.Contains(html, `<input type="hidden" name="vrsta_biljeske_prije" value="`+vrsta+`">`) {
			t.Errorf("%s: obrazac %d nema odabranu vrstu", vrsta, w.Code)
		}
		if strings.Count(html, `value="`+vrsta+`" selected`) != 1 {
			t.Errorf("%s: vrsta je odabrana više puta", vrsta)
		}
	}
}

// Spremanje izmjene mijenja vrstu bilješke samo kad ju je obrazac
// promijenio. Vrsta koja je s drugog računala stigla dok je obrazac bio
// otvoren ostaje, kao i vrsta iz novijeg programa.
func TestIzmjenaOcitanjaCuvaVrstuBiljeske(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	for _, sl := range []struct {
		ime                    string
		zapisana               string // vrsta u bazi pri spremanju
		uObrascu, priOtvaranju string
		bezPolja               bool // obrazac bez vrste pri otvaranju (stariji)
		ocekivana              string
	}{
		{"nepromijenjena", models.BiljeskaProcjena, models.BiljeskaProcjena, models.BiljeskaProcjena, false, models.BiljeskaProcjena},
		{"promijenjena", models.BiljeskaProcjena, "", models.BiljeskaProcjena, false, ""},
		{"druga", models.BiljeskaProcjena, models.BiljeskaNepouzdano, models.BiljeskaProcjena, false, models.BiljeskaNepouzdano},
		{"stigla dok je obrazac otvoren", models.BiljeskaNepouzdano, "", "", false, models.BiljeskaNepouzdano},
		{"iz novijeg programa", "PLIMA", "PLIMA", "PLIMA", false, "PLIMA"},
		{"iz novijeg programa, stariji obrazac", "PLIMA", "PLIMA", "", true, "PLIMA"},
		{"stariji obrazac mijenja", models.BiljeskaProcjena, "", "", true, ""},
	} {
		rd := p.upisi(t, "dežurni", kadVrste, -41, func(r *models.Reading) { r.VrstaBiljeske = sl.zapisana })
		polja := url.Values{"id": {rd.ID.String()}, "measured_at": {kadVrste.Format("2006-01-02T15:04")},
			"measured_at_utc": {rd.MeasuredAt.Format(time.RFC3339Nano)}, "level_cm": {"-41"}, "source": {models.ReadingSourceManual},
			"note": {"letva zamućena"}, "vrsta_biljeske": {sl.uObrascu}}
		if !sl.bezPolja {
			polja.Set("vrsta_biljeske_prije", sl.priOtvaranju)
		}
		if _, poruka := porukaPreusmjerenja(t, p.obrazac("dežurni", "/readings/update", polja), "success"); poruka == "" {
			t.Fatalf("%s: izmjena nije spremljena", sl.ime)
		}
		if v := vrstaOcitanja(t, p, rd.ID); v != sl.ocekivana {
			t.Errorf("%s: vrsta %q, očekivana %q", sl.ime, v, sl.ocekivana)
		}
	}
}

// Ispravak iz datoteke koji mijenja samo napomenu ne dira vrstu bilješke:
// datoteka vrstu nema, pa ostaje zapisana.
func TestIspravakIzDatotekeCuvaVrstuBiljeske(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	rd := p.upisi(t, "dežurni", kadVrste, -41, func(r *models.Reading) { r.VrstaBiljeske = models.BiljeskaProcjena })
	put := "/readings/station/" + p.letva.ID.String()
	datoteka := "id;vrijeme;vodostaj_cm;napomena\n" + rd.ID.String() + ";2015-02-04 07:00;-41;letva zamućena\n"
	w := p.datoteka(t, "dežurni", put+"/ocitanja/uvoz", "ispravak.csv", datoteka, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("pregled %d", w.Code)
	}
	akcija, polja := poslaniObrazac(t, w.Body.String())
	if _, poruka := porukaPreusmjerenja(t, p.obrazac("dežurni", akcija, polja), "success"); poruka == "" {
		t.Fatal("ispravak nije potvrđen")
	}
	nakon, err := p.ocitanja.Get(context.Background(), rd.ID)
	if err != nil || nakon == nil || nakon.Note != "letva zamućena" || nakon.VrstaBiljeske != models.BiljeskaProcjena {
		t.Errorf("nakon ispravka: %+v, %v", nakon, err)
	}
}
