package plato

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"gocop/internal/models"
)

// Pad je nagli pad vodostaja s mjernog uređaja kroz prag obrane koji ništa
// ne potvrđuje: ni susjedna letva, ni ručno očitanje poslije njega. Voda u
// satu ne pada toliko, ali vrijednost na koju je uređaj pao može biti
// posve obična, pa Prepoznaj kvar vidi tek kad ona potraje (Trajanje).
// Pad zato nije Kvar: prognoza i arhiva ga ne gledaju. Služi samo stadiju,
// koji dotad ostaje uz „nije potvrđeno”, da letva u obrani ne nestane s
// popisa čim uređaj zakaže (Odluke (23. 12. 2026.)). Na satnoj arhivi 120
// letava pravih padova te veličine s visoke vode nema.
type Pad struct {
	Od, Do time.Time // prvo i zadnje očitanje poslije pada
	// Prije je razina s koje se palo, a Cm prva poslije pada.
	Prije, Cm float64
	Traje     bool // zadnje očitanje niza još je u padu
}

// padovi su nagli padovi u točkama letve (po vremenu, bez lažnih skokova)
// koje ne potvrđuje nijedan susjed. Pad traje dok se razina ne vrati iznad
// polovice pada, a najviše ProzorStanja: dulje se ni zadnje dobro očitanje
// ne traži.
func padovi(t []Tocka, s Svojstva, susjedi map[string][]Tocka) []Pad {
	var out []Pad
	for i := 1; i < len(t); i++ {
		if !nagliPad(t[i-1], t[i], s.Prag) || susjedPao(t[i-1], t[i], s.Susjedi, susjedi) {
			continue
		}
		p := Pad{Od: t[i].Kad, Prije: t[i-1].Cm, Cm: t[i].Cm}
		for i+1 < len(t) && t[i+1].Cm < (p.Prije+p.Cm)/2 && t[i+1].Kad.Sub(p.Od) <= ProzorStanja {
			i++
		}
		p.Do, p.Traje = t[i].Kad, i == len(t)-1
		out = append(out, p)
	}
	return out
}

// nagliPad javlja je li razina od a do b pala za više od dvostrukog praga
// skoka. Za svaki sat razmaka preko prvog dodaje se još jedan prag, da pad
// kroz rupu u očitanjima ne bude nagao samo zato što rupa traje.
func nagliPad(a, b Tocka, prag float64) bool {
	return a.Cm-b.Cm > prag*(1+math.Max(1, b.Kad.Sub(a.Kad).Hours()))
}

// susjedPao javlja je li neki susjed oko pada s a na b i sam pao barem za
// pola toga: tada je pala voda, a ne uređaj. Gleda se od srednje razine u
// UlazDna prije pada do najniže u UlazDna poslije njega. Susjed bez
// očitanja s obje strane ili u vlastitom kvaru (NaN) ne govori ništa.
func susjedPao(a, b Tocka, susjedi []Susjed, nizovi map[string][]Tocka) bool {
	return slices.ContainsFunc(susjedi, func(s Susjed) bool {
		prije := vrijednosti(izmedju(nizovi[s.Letva], a.Kad.Add(-UlazDna), a.Kad))
		poslije := vrijednosti(izmedju(nizovi[s.Letva], b.Kad, b.Kad.Add(UlazDna)))
		nepoznato := func(cm float64) bool { return math.IsNaN(cm) || s.Raspon.Daleko(cm) }
		if len(prije) == 0 || len(poslije) == 0 || slices.ContainsFunc(slices.Concat(prije, poslije), nepoznato) {
			return false
		}
		return medijan(prije)-slices.Min(poslije) >= (a.Cm-b.Cm)/2
	})
}

// krozPrag javlja je li pad skinuo letvu ispod nekog praga obrane iznad
// kojeg je bila.
func (p Pad) krozPrag(pragovi []float64) bool {
	return slices.ContainsFunc(pragovi, func(x float64) bool { return p.Prije >= x && p.Cm < x })
}

// potvrda je vodostaj ispod kojeg ručno očitanje potvrđuje pad: niže od
// polovice pada i od svakog praga obrane ispod kojeg je uređaj pao. Više
// ručno očitanje kaže da je voda ostala gore, pa uređaju koji i dalje javlja
// nisko ne treba vjerovati.
func (p Pad) potvrda(pragovi []float64) float64 {
	granica := (p.Prije + p.Cm) / 2
	for _, x := range pragovi {
		if x > p.Cm {
			granica = min(granica, x)
		}
	}
	return granica
}

// PadoviStadija su nagli padovi letve kroz prag obrane u očitanjima od od
// do do koje ništa ne potvrđuje. Ručno očitanje koje pad potvrdi (potvrda)
// ga završava, a ono iz istog sata kad i pad ga posve uklanja. Pad s razine koja je
// i sama u prepoznatom kvaru je povratak iz kvara, pa se ne broji. Kao u
// KvaroviRazdoblja, početak se traži od ProzorStanja prije od. Izuzeta
// letva i letva bez pragova nemaju padova. Letva čija svojstva nisu
// naučena vraća ErrNijeNauceno.
func (p *Procjenitelj) PadoviStadija(ctx context.Context, sifra string, od, do time.Time) ([]Pad, error) {
	st, err := p.stanica(ctx, sifra)
	if err != nil || st.Izuzeta() || len(st.Pragovi) == 0 {
		return nil, err
	}
	s, ima := p.zapamcena(p.svojstva, sifra)
	if !ima {
		return nil, ErrNijeNauceno
	}
	od = od.Add(-ProzorStanja)
	tocke, err := p.Ocitanja(ctx, sifra, od, do)
	if err != nil {
		return nil, err
	}
	bezPraga := func(x Pad) bool { return !x.krozPrag(st.Pragovi) }
	if len(slices.DeleteFunc(padovi(tocke, s, nil), bezPraga)) == 0 {
		return nil, nil // bez pada nema ni čitanja susjeda
	}
	nizovi, err := p.nizoviSusjeda(ctx, s.Susjedi, od.Add(-UlazDna), do, p.Ocitanja)
	if err != nil {
		return nil, err
	}
	kvarovi := Prepoznaj(tocke, s, nizovi)
	out := slices.DeleteFunc(padovi(tocke, s, nizovi), func(x Pad) bool {
		return bezPraga(x) || slices.ContainsFunc(kvarovi, func(k Kvar) bool { return k.U(tockaPrije(tocke, x.Od)) })
	})
	return p.doRucnog(ctx, st.ID, out, st.Pragovi)
}

// tockaPrije je vrijeme zadnje točke prije trenutka od.
func tockaPrije(t []Tocka, od time.Time) time.Time {
	i := slices.IndexFunc(t, func(x Tocka) bool { return !x.Kad.Before(od) })
	return t[max(i-1, 0)].Kad
}

// upitRucnogPoslije je prvo ručno očitanje letve od zadanog trenutka, niže od
// zadane granice, čiji vodostaj vrijedi za stadij.
var upitRucnogPoslije = `SELECT measured_at FROM readings
	WHERE station_id = ? AND measured_at >= ? AND level_cm < ? AND source = '` + models.ReadingSourceManual + `'
		AND ` + models.UvjetVodostajaZaStadij("") + `
	ORDER BY measured_at LIMIT 1`

// doRucnog su padovi skraćeni do prvog ručnog očitanja koje ih potvrđuje,
// bez onih koje je operater potvrdio u istom satu. Taj sat počinje pola sata
// prije punog, kao i za očitanja uređaja (PoSatu); ručno prije njega o padu
// ne govori ništa.
func (p *Procjenitelj) doRucnog(ctx context.Context, id string, padovi []Pad, pragovi []float64) ([]Pad, error) {
	for i := range padovi {
		var rucno time.Time
		err := p.ocitanja.QueryRowContext(ctx, upitRucnogPoslije, id, padovi[i].Od.Add(-30*time.Minute).UTC(), padovi[i].potvrda(pragovi)).Scan(&rucno)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("ručno očitanje poslije pada: %w", err)
		}
		padovi[i].zavrsi(rucno)
	}
	return slices.DeleteFunc(padovi, func(x Pad) bool { return x.Do.Before(x.Od) }), nil
}

// zavrsi završava pad ručnim očitanjem iz trenutka rucno: zadnji nepotvrđeni
// sat je onaj prije sata u koji ručno pripada.
func (p *Pad) zavrsi(rucno time.Time) {
	p.Traje = false
	if zadnji := satTocke(rucno).Add(-time.Hour); zadnji.Before(p.Do) {
		p.Do = zadnji
	}
}
