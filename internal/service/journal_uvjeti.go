package service

import (
	"context"
	"errors"
	"maps"
	"strconv"
	"strings"

	"gocop/internal/models"
)

// PoljaLista označava koja su polja obrasca uvjeta lista dirana ili imaju
// vrijednost koju je obrazac prikazao.
type PoljaLista struct {
	Label         bool
	Conditions    bool
	Temperature   bool
	WindFrom      bool
	WindTo        bool
	Pressure      bool
	Precipitation bool
	WaterLevels   bool
	Rating        bool
	RatingNote    bool
	Staff         bool
	Machines      bool
}

func svaPoljaLista(diraniVodostaji bool) PoljaLista {
	return PoljaLista{
		Label: true, Conditions: true,
		Temperature: true, WindFrom: true, WindTo: true, Pressure: true, Precipitation: true,
		WaterLevels: diraniVodostaji,
		Rating:      true, RatingNote: true, Staff: true, Machines: true,
	}
}

func (p PoljaLista) imaPriliku() bool {
	return p.Temperature || p.WindFrom || p.WindTo || p.Pressure || p.Precipitation
}

// ObrazacUvjeta su podaci s obrasca uvjeta lista: nove vrijednosti (List),
// ono što je obrazac prikazao (Prije), koja je polja osoba dirala (Dirano)
// i za koja je obrazac poslao skriveno polje Prije (ImaPrije).
type ObrazacUvjeta struct {
	List     models.JournalSheet
	Prije    models.JournalSheet
	Dirano   PoljaLista
	ImaPrije PoljaLista
}

// SukobPolja bilježi da je druga osoba u međuvremenu promijenila isto polje
// lista. Bilo je ono što je ondje pisalo; Zadrzano znači da je to i ostalo
// (ispražnjeno polje Vodostaji ne briše broj koji je upisala druga osoba).
type SukobPolja struct {
	Polje    string
	Bilo     string
	Zadrzano bool
}

// SpremiUvjeteLista sprema samo polja obrasca koja je osoba dirala. Kad je
// isto polje u međuvremenu promijenila druga osoba, sprema se novi unos i
// vraća se popis takvih polja s onim što je ondje pisalo; ispražnjeno polje
// Vodostaji ne briše broj koji je u međuvremenu upisala druga osoba.
func (s *JournalService) SpremiUvjeteLista(ctx context.Context, perms *models.UserPermissions, o models.Opseg, j *models.Journal,
	ob ObrazacUvjeta) (*models.JournalSheet, []SukobPolja, error) {
	if err := bezListova(j); err != nil {
		return nil, nil, err
	}
	if !s.CanWrite(perms, o) {
		return nil, nil, errors.New("nemaš pravo pisati u ovaj dnevnik")
	}
	var sukobi []SukobPolja
	novi, err := s.repo.IzmijeniList(ctx, ob.List.ID, upisiObrazac(ob, &sukobi))
	if err != nil {
		return nil, nil, poNestalomListu(err)
	}
	return novi, sukobi, nil
}

func spojiPoljaLista(cur *models.JournalSheet, ob ObrazacUvjeta, sukobi *[]SukobPolja) {
	spojiTekstLista(&cur.Label, ob.List.Label, ob.Prije.Label, ob.Dirano.Label, ob.ImaPrije.Label, "Ekipa / gradilište", sukobi)
	spojiTekstLista(&cur.Conditions, ob.List.Conditions, ob.Prije.Conditions, ob.Dirano.Conditions, ob.ImaPrije.Conditions, "Hidrometeorološki uvjeti", sukobi)
	diranaPrilika := spojiPrilikeLista(cur, ob, sukobi)
	spojiVodostajeLista(cur, ob.List.WaterLevels, ob.Prije.WaterLevels, ob.Dirano.WaterLevels, ob.ImaPrije.WaterLevels, sukobi)
	spojiOcjenuLista(&cur.Rating, ob.List.Rating, ob.Prije.Rating, ob.Dirano.Rating, ob.ImaPrije.Rating, sukobi)
	spojiTekstLista(&cur.RatingNote, ob.List.RatingNote, ob.Prije.RatingNote, ob.Dirano.RatingNote, ob.ImaPrije.RatingNote, "Obrazloženje", sukobi)
	spojiStavkeLista(&cur.Staff, ob.List.Staff, ob.Prije.Staff, ob.Dirano.Staff, ob.ImaPrije.Staff, "Struktura osoblja", sukobi)
	spojiStavkeLista(&cur.Machines, ob.List.Machines, ob.Prije.Machines, ob.Dirano.Machines, ob.ImaPrije.Machines, "Strojevi, alati i oprema", sukobi)
	postaviIzvorPrilika(cur, ob, diranaPrilika)
}

func spojiPrilikeLista(cur *models.JournalSheet, ob ObrazacUvjeta, sukobi *[]SukobPolja) bool {
	t := spojiBrojLista(&cur.Temperature, ob.List.Temperature, ob.Prije.Temperature, ob.Dirano.Temperature, ob.ImaPrije.Temperature, "Temperatura", "°C", sukobi)
	wf := spojiBrojLista(&cur.WindFrom, ob.List.WindFrom, ob.Prije.WindFrom, ob.Dirano.WindFrom, ob.ImaPrije.WindFrom, "Vjetar od", "m/s", sukobi)
	wt := spojiBrojLista(&cur.WindTo, ob.List.WindTo, ob.Prije.WindTo, ob.Dirano.WindTo, ob.ImaPrije.WindTo, "Vjetar do", "m/s", sukobi)
	p := spojiBrojLista(&cur.Pressure, ob.List.Pressure, ob.Prije.Pressure, ob.Dirano.Pressure, ob.ImaPrije.Pressure, "Tlak", "hPa", sukobi)
	r := spojiBrojLista(&cur.Precipitation, ob.List.Precipitation, ob.Prije.Precipitation, ob.Dirano.Precipitation, ob.ImaPrije.Precipitation, "Oborine", "mm", sukobi)
	return t || wf || wt || p || r
}

func postaviIzvorPrilika(cur *models.JournalSheet, ob ObrazacUvjeta, diranaPrilika bool) {
	if ob.ImaPrije.imaPriliku() {
		if diranaPrilika {
			cur.WeatherSource = "RUČNO"
		}
		return
	}
	if ob.List.WeatherSource != "" {
		cur.WeatherSource = ob.List.WeatherSource
	}
}

func spojiTekstLista(cur *string, novi, prije string, dirano, imaPrije bool, naziv string, sukobi *[]SukobPolja) {
	if !dirano {
		return
	}
	if imaPrije && !IstiTekstObrasca(*cur, prije) && !IstiTekstObrasca(*cur, novi) {
		*sukobi = append(*sukobi, SukobPolja{Polje: naziv, Bilo: strings.TrimSpace(*cur)})
	}
	*cur = novi
}

func spojiVodostajeLista(cur *models.JournalSheet, novi, prije string, dirano, imaPrije bool, sukobi *[]SukobPolja) {
	if !dirano {
		return
	}
	if imaPrije && !IstiTekstObrasca(cur.WaterLevels, prije) && !IstiTekstObrasca(cur.WaterLevels, novi) {
		bilo := strings.TrimSpace(cur.WaterLevels)
		if strings.TrimSpace(novi) == "" && bilo != "" {
			*sukobi = append(*sukobi, SukobPolja{Polje: "Vodostaji", Bilo: bilo, Zadrzano: true})
			return
		}
		*sukobi = append(*sukobi, SukobPolja{Polje: "Vodostaji", Bilo: bilo})
	}
	cur.WaterLevels, cur.VodostajiPrograma = novi, ""
}

func spojiBrojLista(cur **float64, novi, prije *float64, dirano, imaPrije bool, naziv, jedinica string, sukobi *[]SukobPolja) bool {
	if !dirano {
		return false
	}
	if imaPrije && !IstiBrojObrasca(*cur, prije) && !IstiBrojObrasca(*cur, novi) {
		*sukobi = append(*sukobi, SukobPolja{Polje: naziv, Bilo: brojZaPoruku(*cur, jedinica)})
	}
	*cur = novi
	return true
}

func spojiOcjenuLista(cur *int, novi, prije int, dirano, imaPrije bool, sukobi *[]SukobPolja) {
	if !dirano {
		return
	}
	if imaPrije && *cur != prije && *cur != novi {
		*sukobi = append(*sukobi, SukobPolja{Polje: "Uvjeti sveukupno", Bilo: models.RatingLabel(*cur)})
	}
	*cur = novi
}

func spojiStavkeLista(cur *string, novi, prije string, dirano, imaPrije bool, naziv string, sukobi *[]SukobPolja) {
	if !dirano {
		return
	}
	if imaPrije && !IsteStavkeObrasca(*cur, prije) && !IsteStavkeObrasca(*cur, novi) {
		*sukobi = append(*sukobi, SukobPolja{Polje: naziv, Bilo: models.CountsText(*cur)})
	}
	*cur = novi
}

func brojZaPoruku(v *float64, jedinica string) string {
	if v == nil {
		return ""
	}
	return strings.Replace(strconv.FormatFloat(*v, 'f', -1, 64), ".", ",", 1) + " " + jedinica
}

func normRazmaci(s string) string { return strings.Join(strings.Fields(s), " ") }

func bezPrijeloma(s string) string { return strings.NewReplacer("\r", "", "\n", "").Replace(s) }

// IstiTekstObrasca uspoređuje dva teksta obrasca neosjetljivo na razmake i
// prijelome redaka (preglednik šalje CRLF, a iz jednorednog polja prijelom
// izbaci).
func IstiTekstObrasca(a, b string) bool {
	na, nb := normRazmaci(a), normRazmaci(b)
	return na == nb || na == normRazmaci(bezPrijeloma(b)) || normRazmaci(bezPrijeloma(a)) == nb
}

// IstiBrojObrasca uspoređuje dva neobvezna decimalna broja.
func IstiBrojObrasca(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// normStavke svodi zapis "ULOGA:broj;ULOGA:broj" na mapu velikih slova s
// normaliziranim razmacima, da razlika u razmacima, prijelomima ili
// redoslijedu ne izgleda kao izmjena.
func normStavke(s string) map[string]int {
	out := map[string]int{}
	for _, c := range models.ParseCounts(s) {
		ime := strings.ToUpper(normRazmaci(c.Name))
		if ime != "" {
			out[ime] += c.N
		}
	}
	return out
}

// IsteStavkeObrasca uspoređuje strukturu osoblja ili strojeva neosjetljivo
// na razmake, prijelome redaka, veličinu slova i redoslijed redaka.
func IsteStavkeObrasca(a, b string) bool {
	return maps.Equal(normStavke(a), normStavke(b))
}
