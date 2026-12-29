package web

import (
	"math"
	"strings"

	"gocop/internal/models"
	"gocop/internal/xlsxw"
)

// rasponProtoka piše raspon protoka s istim brojem decimala kao sama vrijednost
// (models.DecimaleProtoka); za velike protoke (>= 10 m³/s) isto kao rasponUz.
func rasponProtoka(v, dolje, gore float64) string {
	if gore <= dolje {
		return ""
	}
	dec := models.DecimaleProtoka(v)
	if dec == 0 {
		return rasponUz(v, dolje, gore)
	}
	m := math.Pow(10, float64(dec))
	rv, rd, rg := math.Round(v*m)/m, math.Round(dolje*m)/m, math.Round(gore*m)/m
	d, g := rv-rd, rg-rv
	if math.Abs(d-g) <= 1.0/m+1e-9 {
		return "±" + brojHRf(math.Max(d, g), dec)
	}
	return rasponHR(rd, rg, dec)
}

// brojProtokaCelija je brojčana ćelija Excela za protok zaokružen po
// zajedničkom pravilu (models.ZaokruziProtok); prazna ćelija kad protoka nema.
func brojProtokaCelija(v *float64, stil int) xlsxw.Celija {
	if v == nil {
		return xlsxw.T("", stil)
	}
	return xlsxw.N(models.ZaokruziProtok(*v), stil)
}

// vrijednostSazetka piše vrijednost iz sažetka arhive u izvješću letve: protok
// po pravilu protoka, a ostale veličine s jednom decimalom kao i dosad.
func vrijednostSazetka(s models.SazetakVelicine, v float64) string {
	if s.Velicina == "protok" {
		return brojProtoka(v)
	}
	return brojHRf(v, 1)
}

// oznakaVelicine piše vrijednost točke na grafu s jedinicom; protok ide po
// zajedničkom pravilu, pa mali protok ne ispada 0.
func oznakaVelicine(velicina string, dec int, v float64, jed string) string {
	if velicina == "protok" {
		return brojProtoka(v) + " " + jed
	}
	if velicina == velicinaKota {
		return models.KotaTekst(int(math.Round(v)))
	}
	return brojHRf(v, dec) + " " + jed
}

// oznakaPrognozeVelicine piše vrijednost i raspon prognozirane točke na grafu.
func oznakaPrognozeVelicine(velicina string, dec int, q TockaPrognoze, jed string) string {
	v, dolje, gore := q.Vrijednost, q.Dolje, q.Gore
	if velicina != "protok" && dec == 0 {
		v, dolje, gore = math.Round(v), math.Round(dolje), math.Round(gore)
	}
	oznaka := oznakaVelicine(velicina, dec, v, jed)
	if q.Gore <= q.Dolje {
		return oznaka
	}
	if velicina == "protok" {
		dec = models.DecimaleProtoka(q.Vrijednost)
	}
	return oznaka + " (" + rasponHR(dolje, gore, dec) + ")"
}

// graniceOsiVelicine računa raspon i korak okomite osi grafa. Za mali protok
// (< 10 m³/s) radi u decimalama da crta ne leži na dnu, a za veliki protok i
// ostale veličine čuva cijele granice (os ne dobiva decimale).
func graniceOsiVelicine(najn, najv float64, velicina string, prog *PrognozaNiza) (float64, float64, float64) {
	if velicina != "protok" || najv >= 10 {
		mn, mx, k := graniceOsi(najn, najv, jeGrafPrognozeVodostaja(velicina, prog))
		return float64(mn), float64(mx), k
	}
	if najv == najn {
		najv += math.Max(0.1, math.Abs(najv)*0.05)
	}
	pad := (najv - najn) / 10
	korak := niceStep((najv - najn + 2*pad) / 6)
	dno := math.Floor((najn-pad)/korak) * korak
	if najn >= 0 && dno < 0 {
		dno = 0
	}
	vrh := math.Ceil((najv+pad)/korak) * korak
	return dno, vrh, korak
}

// kakoJeIzvezeno je broj koji za tu vrijednost stoji u izvezenoj datoteci.
func kakoJeIzvezeno(v float64, dec int) float64 {
	x, _ := parseBroj(unos(v, dec))
	return x
}

// imaStvarnePromjene javlja mijenja li broj iz stupca „ispravak” vrijednost u
// arhivi. Prepisana izvezena vrijednost nije ispravak: zaokružena je, pa bi
// pregazila točnu. Protok se nekad izvozio kao cijeli broj, pa isto vrijedi i
// za takav broj kad je baš on stajao u datoteci.
func imaStvarnePromjene(staro, novo float64, dec int, izvezeno float64, imaIzvezeno bool) bool {
	if novo == staro || novo == kakoJeIzvezeno(staro, dec) {
		return false
	}
	return !imaIzvezeno || novo != izvezeno || izvezeno != kakoJeIzvezeno(staro, 0)
}

// stupacVrijednosti traži u zaglavlju CSV-a stupac izvezene vrijednosti.
func stupacVrijednosti(glava []string) int {
	for i, g := range glava {
		switch strings.ToLower(strings.TrimSpace(g)) {
		case "vodostaj_cm", "protok_m3s", "temperatura_c", "koncentracija_gm3", "pronos_t":
			return i
		}
	}
	return -1
}

func izvezenaVrijednost(r []string, idx int) (float64, bool) {
	if idx < 0 || len(r) <= idx {
		return 0, false
	}
	return parseBroj(strings.TrimSpace(r[idx]))
}

// provjeriPromjenuRetka označava je li redak stvarna promjena i zahtijeva
// razlog samo kad promjena postoji.
func provjeriPromjenuRetka(red *RedakIspravka, dec int, r []string, iVrijednost int) {
	izvezeno, ima := izvezenaVrijednost(r, iVrijednost)
	if !imaStvarnePromjene(red.Staro, red.Novo, dec, izvezeno, ima) {
		red.bezPromjene = true
		return
	}
	if red.Razlog == "" {
		red.Greska = "ispravak bez razloga — upiši zašto se mijenja"
	}
}
