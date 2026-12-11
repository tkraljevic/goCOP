package pomocnik

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"gocop/internal/models"
)

// Provjera dionica po geometriji (alat check_sections, plan 10. 12. 2026.):
// slažu li se km upisani u dionicama s crtama na Karti. Alat samo javlja
// nalaze; ništa ne ispravlja. Poddionice nemaju vlastitu crtu, pa se sve
// mjeri na crti vode (kalibriranoj točkama rkm) i na crtama nasipa.

// Zadane tolerancije u metrima (Odluke (10. 12. 2026.)) i granice odgovora
const (
	zadanaRupaM          = 50  // rupe i preklapanja po km
	zadanoOdCrteM        = 100 // objekt od svoje crte i razlika km objekta
	zadanKrajM           = 200 // kraj nasipa prema rkm
	zadanoLetvaM         = 500 // letva od crte vode: crta je po sredini, letva na obali
	zadanKmLetveM        = 500 // pomak km letava jedne vode i letva prema ostalima
	najviseTolerancijeM  = 5000
	najviseNalazaDionica = 40
	primjeraNeprovjerena = 3
)

// Vrste nalaza (NalazDioniceJa.Kind)
const (
	nalazRupa          = "gap"
	nalazPreklop       = "overlap"
	nalazNasipiPreklop = "embankments_overlap"
	nalazNasipIzvan    = "embankment_outside_part"
	nalazKrajNasipa    = "embankment_end"
	nalazDuljinaNasipa = "embankment_length"
	nalazObjektDaleko  = "structure_off_line"
	nalazObjektKm      = "structure_stationing"
	nalazLetvaDaleko   = "station_off_line"
	nalazLetvaKm       = "station_stationing"
	nalazKalibracija   = "rkm_calibration"
)

// napomenaProvjere ide uz svaki odgovor
const napomenaProvjere = "Nalazi su samo za pregled; ništa nije ispravljeno. Rupa između dionica može biti namjerna " +
	"(visoka obala bez nasipa). Letva se mjeri od crte vode s većom tolerancijom (station_m), jer je crta po sredini " +
	"toka, a letva na obali, a Dunav je širok do oko 800 m. Km letve na karti dolazi iz rkm točaka na crti vode: kad je " +
	"medijan razlike karta − upis svih letava jedne vode (barem tri) velik, javlja se jedan nalaz rkm_calibration, a letva " +
	"samo kad i njezina razlika i razlika bez medijana prelaze station_km_m."

// ProvjeraDionicaJa je odgovor alata check_sections
type ProvjeraDionicaJa struct {
	Scope      string              `json:"scope"`
	Tolerances TolerancijeJa       `json:"tolerances_m"`
	Checked    ProvjerenoDionicaJa `json:"checked"`
	Total      int                 `json:"total"`
	ByKind     map[string]int      `json:"by_kind,omitempty"`
	Findings   []NalazDioniceJa    `json:"findings"`
	More       int                 `json:"more,omitempty"`
	Unchecked  []NeprovjerenoJa    `json:"unchecked,omitempty"`
	Note       string              `json:"note"`
}

// TolerancijeJa su tolerancije s kojima je provjereno, u metrima
type TolerancijeJa struct {
	Gap       int `json:"gap"`
	OffLine   int `json:"off_line"`
	End       int `json:"end"`
	Station   int `json:"station"`
	StationKm int `json:"station_km"`
}

// ProvjerenoDionicaJa je koliko je čega stvarno provjereno
type ProvjerenoDionicaJa struct {
	Sections    int `json:"sections"`
	Parts       int `json:"parts"`
	Embankments int `json:"embankments"`
	Structures  int `json:"structures"`
	Stations    int `json:"stations"`
}

// NalazDioniceJa je jedno neslaganje upisanog i ucrtanog
type NalazDioniceJa struct {
	Kind    string `json:"kind"`
	Section string `json:"section,omitempty"`
	Part    int    `json:"part,omitempty"`
	Name    string `json:"name,omitempty"`
	Detail  string `json:"detail"`
	DiffM   int    `json:"diff_m"`
}

// NeprovjerenoJa je ono što se nije dalo provjeriti, s razlogom
type NeprovjerenoJa struct {
	Reason   string   `json:"reason"`
	Count    int      `json:"count"`
	Examples []string `json:"examples"`
}

// upitProvjereDionica je ulaz alata check_sections: područje ili dionica
type upitProvjereDionica struct {
	Area       int    `json:"area"`
	Section    string `json:"section"`
	GapM       *int   `json:"gap_m"`
	OffLineM   *int   `json:"off_line_m"`
	EndM       *int   `json:"end_m"`
	StationM   *int   `json:"station_m"`
	StationKmM *int   `json:"station_km_m"`
}

func alatCheckSections(iz IzvoriRegistara) Alat {
	return Alat{
		Ime: "check_sections",
		Opis: "Zovi kad treba provjeriti slažu li se km dionica branjenog područja s crtama na Karti: rupe i preklapanja " +
			"poddionica i nasipa uz istu obalu, krajevi i duljine nasipa, objekti i letve daleko od svoje crte ili s drukčijim " +
			"km. Vraća najveća neslaganja prva i što se nije dalo provjeriti. Ništa ne ispravlja.",
		Modul: models.ModuleRegisters, SamoCita: true, SamoMCP: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"area":{"type":"integer","minimum":1,"description":"broj branjenog područja, npr. 16"},` +
			`"section":{"type":"string","description":"šifra dionice, npr. B.16.2 (umjesto područja)"},` +
			`"gap_m":{"type":"integer","minimum":1,"maximum":5000,"description":"rupa ili preklapanje po km (zadano 50 m)"},` +
			`"off_line_m":{"type":"integer","minimum":1,"maximum":5000,"description":"objekt od svoje crte i razlika km objekta (zadano 100 m)"},` +
			`"end_m":{"type":"integer","minimum":1,"maximum":5000,"description":"kraj i duljina nasipa prema upisanom km (zadano 200 m)"},` +
			`"station_m":{"type":"integer","minimum":1,"maximum":5000,"description":"letva od crte vode (zadano 500 m: crta je po sredini rijeke, letva na obali)"},` +
			`"station_km_m":{"type":"integer","minimum":1,"maximum":5000,"description":"razlika km letve prema upisu, i bez medijana letava te vode (zadano 500 m)"}},` +
			`"additionalProperties":false}`),
		Izvedi: iz.checkSections,
	}
}

// tolerancije su zadane ili upisane tolerancije, unutar granica
func (u upitProvjereDionica) tolerancije() TolerancijeJa {
	uzmi := func(v *int, zadano int) int {
		if v == nil {
			return zadano
		}
		return max(1, min(*v, najviseTolerancijeM))
	}
	return TolerancijeJa{Gap: uzmi(u.GapM, zadanaRupaM), OffLine: uzmi(u.OffLineM, zadanoOdCrteM), End: uzmi(u.EndM, zadanKrajM),
		Station: uzmi(u.StationM, zadanoLetvaM), StationKm: uzmi(u.StationKmM, zadanKmLetveM)}
}

func (iz IzvoriRegistara) checkSections(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitProvjereDionica
	if err := procitajUlazStrogo("check_sections", ulaz, &u); err != nil {
		return nil, err
	}
	dionice, opseg, err := iz.dioniceProvjere(u)
	if err != nil {
		return nil, err
	}
	p, err := iz.novaProvjera(ctx, u.tolerancije())
	if err != nil {
		return nil, err
	}
	p.provjeri(dionice)
	if p.greska != nil {
		return nil, p.greska
	}
	return p.odgovor(opseg), nil
}

// dioniceProvjere su dionice područja ili jedna dionica, i opseg riječima
func (iz IzvoriRegistara) dioniceProvjere(u upitProvjereDionica) ([]models.Section, string, error) {
	sifra := strings.TrimSpace(u.Section)
	if u.Area < 0 {
		return nil, "", upita("Broj branjenog područja mora biti 1 ili veći, a zadan je %d. Pozovi ponovno s brojem iz list_areas.", u.Area)
	}
	if (sifra == "") == (u.Area == 0) {
		return nil, "", upita("Zadaj točno jedno: area (broj branjenog područja) ili section (šifra dionice). Pozovi ponovno s jednim od njih.")
	}
	if sifra != "" {
		d, err := iz.nadjiDionicu(sifra)
		if err != nil {
			return nil, "", err
		}
		return []models.Section{*d}, "dionica " + d.Code, nil
	}
	dionice, err := iz.Dionice.ListSections("", u.Area, "")
	if err == nil && len(dionice) == 0 {
		return nil, "", upita("Branjeno područje %d nema upisanih dionica. Provjeri broj alatom list_areas.", u.Area)
	}
	return dionice, fmt.Sprintf("branjeno područje %d", u.Area), err
}

// odgovor slaže nalaze: najveća neslaganja prva, najviše 40, i ono što
// se nije dalo provjeriti, najčešće prvo
func (p *provjeraDionica) odgovor(opseg string) ProvjeraDionicaJa {
	slices.SortStableFunc(p.nalazi, func(a, b NalazDioniceJa) int {
		return cmp.Or(cmp.Compare(b.DiffM, a.DiffM), cmp.Compare(a.Section, b.Section), cmp.Compare(a.Part, b.Part))
	})
	out := ProvjeraDionicaJa{Scope: opseg, Tolerances: p.tol, Checked: p.prov, Total: len(p.nalazi),
		Findings: p.nalazi[:min(len(p.nalazi), najviseNalazaDionica)], More: max(0, len(p.nalazi)-najviseNalazaDionica),
		Note: napomenaProvjere}
	if len(p.nalazi) > 0 {
		out.ByKind = map[string]int{}
		for _, n := range p.nalazi {
			out.ByKind[n.Kind]++
		}
	}
	for _, r := range slices.Sorted(maps.Keys(p.neprovjereno)) {
		out.Unchecked = append(out.Unchecked, *p.neprovjereno[r])
	}
	slices.SortStableFunc(out.Unchecked, func(a, b NeprovjerenoJa) int { return cmp.Compare(b.Count, a.Count) })
	return out
}
