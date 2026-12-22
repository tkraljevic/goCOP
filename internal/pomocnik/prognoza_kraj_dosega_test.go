package pomocnik

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Bez vrha unutar dosega napomena kaže raste li voda ili pada do kraja,
// da model zadnju vrijednost ne nazove vrhom (proba uzivo9). Pravi vrh,
// ravan niz i prazan niz napomenu nemaju. Brojke su izmišljene.
func TestKrajDosega(t *testing.T) {
	izdano := time.Date(2026, 3, 10, 7, 0, 0, 0, models.Zagreb)
	niz := func(v ...float64) []SatNiza {
		out := make([]SatNiza, len(v)+1)
		for i, x := range v {
			out[i+1] = SatNiza{Ima: true, Vrijednost: x}
		}
		return out
	}
	for _, s := range []struct {
		ime      string
		zaslon   []SatNiza
		sada     *float64
		raste    bool
		napomena string
	}{
		{ime: "raste do kraja", zaslon: niz(1, 2, 3), raste: true,
			napomena: "Vrh nije unutar prognoze: voda raste do kraja dosega (do 10. 3. u 10 h). Zadnja vrijednost nije vrh."},
		{ime: "raste iznad sadašnjeg", zaslon: niz(1, 2, 3), sada: new(2.5), raste: true,
			napomena: "Vrh nije unutar prognoze: voda raste do kraja dosega (do 10. 3. u 10 h). Zadnja vrijednost nije vrh."},
		{ime: "pada do kraja", zaslon: niz(5, 4, 3), sada: new(6.0),
			napomena: "Vala nema unutar prognoze: voda pada do kraja dosega (do 10. 3. u 10 h). Zadnja vrijednost nije najniža."},
		{ime: "pravi vrh", zaslon: niz(1, 4, 2)},
		{ime: "ravno", zaslon: niz(3, 3, 3), sada: new(3.0)},
		{ime: "bez niza"},
	} {
		p := prognozaLetve{izd: IzdanjeLetve{Izdanje: Izdanje{Izdano: izdano}, Zaslon: s.zaslon, SadaCm: s.sada}}
		raste, n := p.krajDosega()
		dobiveno := ""
		if n != nil {
			dobiveno = n.What
			if n.Warning {
				t.Errorf("%s: napomena nije upozorenje", s.ime)
			}
		}
		if raste != s.raste || dobiveno != s.napomena {
			t.Errorf("%s: raste %v, napomena %q", s.ime, raste, dobiveno)
		}
	}
}

// Najviša gornja granica pojasa na zaslonu prema pragovima letve: ispod
// prvog praga s nazivom i visinom najbližeg, dosegnut prag, bez prognoze i
// razina akumulacije. Brojke su izmišljene.
func TestPragoviPrognoze(t *testing.T) {
	izdano := time.Date(2026, 3, 10, 7, 0, 0, 0, models.Zagreb)
	letva := &models.Station{Prep: models.Threshold{Cm: new(300)}, Regular: models.Threshold{Cm: new(400)}}
	zaslon := func(gore ...float64) []SatNiza {
		out := make([]SatNiza, len(gore)+1)
		for i, g := range gore {
			out[i+1] = SatNiza{Ima: true, Vrijednost: g - 10, Gore: g}
		}
		return out
	}
	ispod := prognozaLetve{st: letva, izd: IzdanjeLetve{Izdanje: Izdanje{Izdano: izdano}, Zaslon: zaslon(250, 280.4, 260)}}.pragoviPrognoze()
	if ispod.BandHighCm == nil || *ispod.BandHighCm != 280 || !ispod.At.Equal(izdano.Add(2*time.Hour)) || ispod.Reached != ispodPragova ||
		ispod.Next != "prag pripremnog stanja" || *ispod.NextCm != 300 || *ispod.ToNextCm != 20 || ispod.ReachedCm != nil {
		t.Errorf("ispod prvog praga: %+v", ispod)
	}
	iznad := prognozaLetve{st: letva, izd: IzdanjeLetve{Izdanje: Izdanje{Izdano: izdano}, Zaslon: zaslon(320)}}.pragoviPrognoze()
	if iznad.Reached != "prag pripremnog stanja" || *iznad.ReachedCm != 300 || *iznad.AboveReachedCm != 20 ||
		iznad.Next != "prag redovne obrane" || *iznad.ToNextCm != 80 {
		t.Errorf("dosegnut prag: %+v", iznad)
	}
	if ispod.AtNote != pragoviSatVrha || iznad.AtNote != pragoviZadnjiSat {
		t.Errorf("rečenica uz sat: %q, %q", ispod.AtNote, iznad.AtNote)
	}
	// pojas najširi na kraju dosega, a vrh vala ranije
	kraj := prognozaLetve{st: letva, izd: IzdanjeLetve{Izdanje: Izdanje{Izdano: izdano}, Zaslon: zaslon(250, 270, 260)}}
	kraj.izd.Zaslon[3].Gore = 290
	if k := kraj.pragoviPrognoze(); !k.At.Equal(izdano.Add(3*time.Hour)) || k.AtNote != pragoviZadnjiSat {
		t.Errorf("kraj dosega: %+v", k)
	}
	// ni vrh ni kraj: bez rečenice
	sredina := prognozaLetve{st: letva, izd: IzdanjeLetve{Izdanje: Izdanje{Izdano: izdano}, Zaslon: zaslon(250, 270, 260, 280)}}
	sredina.izd.Zaslon[2].Gore = 295
	if sr := sredina.pragoviPrognoze(); !sr.At.Equal(izdano.Add(2*time.Hour)) || sr.AtNote != "" {
		t.Errorf("sredina: %+v", sr)
	}
	// Voda pada od sada, a gornja granica je najviša u prvom satu: vrha nema,
	// pa ni rečenice o vrhu. Isto za val niži od sadašnjeg vodostaja.
	for _, s := range []struct {
		ime  string
		sada float64
		gore []float64
	}{{"pada", 260, []float64{268, 264, 260, 256, 252}}, {"niži val", 300, []float64{260, 290, 270, 280}}} {
		p := prognozaLetve{st: letva, izd: IzdanjeLetve{Izdanje: Izdanje{Izdano: izdano}, Zaslon: zaslon(s.gore...), SadaCm: new(s.sada)}}
		if k := p.pragoviPrognoze(); k.AtNote != "" || k.At.Equal(izdano.Add(time.Duration(len(s.gore))*time.Hour)) {
			t.Errorf("%s: %+v, želim sat bez rečenice", s.ime, k)
		}
	}
	if b, err := json.Marshal(ispod); err != nil || !strings.Contains(string(b), `"at_note":"`+pragoviSatVrha+`"`) {
		t.Errorf("JSON: %s %v", b, err)
	}
	if bez := (prognozaLetve{st: letva}).pragoviPrognoze(); bez.BandHighCm != nil || bez.Note != pragoviBezPrognoze {
		t.Errorf("bez prognoze: %+v", bez)
	}
	akumulacija := prognozaLetve{st: &models.Station{KotaNM: true}, izd: IzdanjeLetve{Zaslon: zaslon(9000)}}.pragoviPrognoze()
	if akumulacija.Note != pragoviKota || akumulacija.Reached != "" {
		t.Errorf("akumulacija: %+v", akumulacija)
	}
}

// Proglašeni stadij na dionicama letve uz prognozu: u obrani i bez nje,
// letva bez dionica riječima, a kad se stanje ne da pročitati, to piše,
// da model ne zaključi da obrane nema
func TestProglasenaObranaUzPrognozu(t *testing.T) {
	ctx := context.Background()
	k := korisnik("proba", true)
	sve := lazneVidljivosti{v: models.Visibility{models.ModuleJournals: true}}
	dionica := models.Section{Code: "P.1.1", SectorID: "P", AreaID: 1}
	letva := models.Station{Code: "p-ravnica", SectionCodes: []string{"P.1.1"}}
	obrana := func(l lazniRegistri, v lazneVidljivosti) IzvoriPrognoze {
		r := izvoriIz(l, v, ustrojGreska{})
		return IzvoriPrognoze{Obrana: &r}
	}
	uObrani := map[string]models.StanjeObrane{"P.1.1": {Aktivni: []models.AktivniStadij{{Stupanj: models.PhaseRegular}}}}
	o := obrana(lazniRegistri{dionice: []models.Section{dionica}, stanja: uObrani}, sve).proglasenaObrana(ctx, k, letva)
	if o.Note != obranaProglasena || len(o.Sections) != 1 || o.Sections[0] != (ObranaLetveJa{Code: "P.1.1", Phase: models.PhaseRegular.Label()}) {
		t.Errorf("u obrani: %+v", o)
	}
	o = obrana(lazniRegistri{dionice: []models.Section{dionica}}, sve).proglasenaObrana(ctx, k, letva)
	if o.Note != obranaProglasena || len(o.Sections) != 1 || o.Sections[0].Phase != BezObrane {
		t.Errorf("bez obrane: %+v", o)
	}
	if o := obrana(lazniRegistri{}, sve).proglasenaObrana(ctx, k, models.Station{Code: "p-tiho"}); o.Note != obranaBezDionica || o.Sections == nil {
		t.Errorf("letva bez dionica: %+v", o)
	}
	for ime, iz := range map[string]IzvoriPrognoze{
		"bez izvora":     {},
		"moduli":         obrana(lazniRegistri{dionice: []models.Section{dionica}}, lazneVidljivosti{err: errIzmisljena}),
		"dionica":        obrana(lazniRegistri{dionica: errIzmisljena}, sve),
		"stanja sektora": obrana(lazniRegistri{dionice: []models.Section{dionica}, stanjaSek: errIzmisljena}, sve),
	} {
		if o := iz.proglasenaObrana(ctx, k, letva); o.Note != obranaNijeProcita || o.Sections == nil || len(o.Sections) != 0 {
			t.Errorf("%s: %+v", ime, o)
		}
	}
}
