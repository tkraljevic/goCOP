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

// Ručna oznaka kvara (Odluke (18. 12. 2026.)): operater smije označiti da je
// mjerni uređaj letve u kvaru (models.KvarUredjaja, tablica
// kvarovi_uredjaja u bazi čvora). Sati pod oznakom su kvar koji prognoza ne
// uzima, i kad ga susjedna letva ne potvrđuje i kad bi bio dno mjerila.
// Od automatski prepoznatog kvara ostaje samo dio izvan oznaka.

// Oznaka je ručna oznaka kvara mjernog uređaja.
type Oznaka struct {
	ID      string
	Od      time.Time
	Do      time.Time // nula dok je uređaj u kvaru
	Razlog  string
	Oznacio string
	// Stavljeno je kad je operater oznaku stavio; početak (Od) smije biti i
	// prije toga.
	Stavljeno time.Time
	// Mijenja: uređaj je u kvaru, a otkad je oznaka stavljena opet se
	// mijenja (opetSeMijenja), pa ga možda treba odznačiti.
	Mijenja bool
}

// Otvorena javlja je li uređaj još u kvaru.
func (o Oznaka) Otvorena() bool { return o.Do.IsZero() }

// ista javlja govori li druga oznaka isto što i o.
func (o Oznaka) ista(druga Oznaka) bool {
	return o.ID == druga.ID && o.Od.Equal(druga.Od) && o.Do.Equal(druga.Do) && o.Stavljeno.Equal(druga.Stavljeno) &&
		o.Razlog == druga.Razlog && o.Oznacio == druga.Oznacio
}

// Pokriva javlja je li očitanje izmjereno u t pod oznakom, istim pravilom
// kao na Naslovnoj, na popisu i u dokumentima
// (models.RazdobljeKvara.PokrivaOcitanje).
func (o Oznaka) Pokriva(t time.Time) bool {
	return models.RazdobljeKvara{Od: o.Od, Do: o.Do}.PokrivaOcitanje(t)
}

// uProzoru javlja seže li oznaka u vrijeme od pocetak do kraj; otvorena
// seže uvijek.
func (o Oznaka) uProzoru(pocetak, kraj time.Time) bool {
	return o.Otvorena() || !o.Od.After(kraj) && !o.Do.Before(pocetak)
}

const (
	// ZadnjihPodOznakom: promjenu uređaja pod oznakom gleda se u toliko
	// zadnjih satnih očitanja.
	ZadnjihPodOznakom = 6
	// RazlicitihPodOznakom: uređaj se opet mijenja kad zadnja očitanja pod
	// oznakom imaju barem toliko različitih vrijednosti, u rasponu većem od
	// SumPodOznakom. Zaglavljen uređaj ima jednu vrijednost, a šum od ±1 cm
	// (149, 150, 151) ostaje u rasponu od 2 cm.
	RazlicitihPodOznakom = 3
	SumPodOznakom        = 2.0
)

// ErrOznake: ručne oznake kvara letve ne daju se pročitati, pa se ne zna
// koje je vrijednosti uređaja operater označio kao krive.
var ErrOznake = errors.New("oznake kvara")

// oznake su ručne oznake kvara letve iz baze čvora, po početku. Greška je
// uvijek ErrOznake.
func (p *Procjenitelj) oznake(ctx context.Context, sifra string) ([]Oznaka, error) {
	out, err := p.citajOznake(ctx, sifra)
	if err != nil {
		return nil, fmt.Errorf("%w %s: %w", ErrOznake, sifra, err)
	}
	return out, nil
}

func (p *Procjenitelj) citajOznake(ctx context.Context, sifra string) ([]Oznaka, error) {
	rows, err := p.ocitanja.QueryContext(ctx, `SELECT id, od, do_, razlog, oznacio, created_at FROM kvarovi_uredjaja
		WHERE letva = ? ORDER BY od`, sifra)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Oznaka
	for rows.Next() {
		var o Oznaka
		var do sql.NullTime
		if err := rows.Scan(&o.ID, &o.Od, &do, &o.Razlog, &o.Oznacio, &o.Stavljeno); err != nil {
			return nil, err
		}
		o.Do = do.Time
		out = append(out, o)
	}
	return out, rows.Err()
}

// sOznakama su kvarovi uz otvorene ručne oznake i zatvorene koje sežu u
// vrijeme točaka. Kad točaka nema (elektrana javlja samo protok, akumulacija
// kotu izvan raspona vodostaja), vrijeme je NajdaljeUnatrag do kraj.
// Otvorena oznaka vrijedi i kad uređaj od njezina početka ništa ne javlja.
// Od automatskog kvara ostaje samo dio izvan oznaka (izvanOznaka). Kvarovi
// su poredani po početku.
func sOznakama(kvarovi []Kvar, oznake []Oznaka, tocke []Tocka, kraj time.Time) []Kvar {
	if len(oznake) == 0 {
		return kvarovi
	}
	pocetak := kraj.Add(-NajdaljeUnatrag)
	if len(tocke) > 0 {
		pocetak, kraj = tocke[0].Kad, tocke[len(tocke)-1].Kad
	}
	var rucni []Kvar
	for _, o := range oznake {
		if o.uProzoru(pocetak, kraj) {
			rucni = append(rucni, kvarIzOznake(o, tocke, kraj))
		}
	}
	var out []Kvar
	for _, k := range kvarovi {
		out = append(out, izvanOznaka(k, rucni)...)
	}
	out = append(out, rucni...)
	slices.SortStableFunc(out, func(a, b Kvar) int { return a.Od.Compare(b.Od) })
	return out
}

// izvanOznaka su dijelovi automatskog kvara izvan ručnih oznaka: dio prije
// oznake završava sat prije nje i ne traje, a dio poslije zatvorene oznake
// počinje prvim punim satom poslije nje, uz izvorni početak (Izvorni).
// Dijelovi služe izbacivanju sati; napomena izdanja kvar opisuje jednom, po
// zadnjem dijelu, od izvornog početka. Za kvar koji je počeo pod zatvorenom
// oznakom, a prognoza ga uzima, opis kaže od kada (UzimaOd); kad je ostao i
// dio prije oznake (DioPrijeOznake), prognoza je uzela i njega, pa ne kaže.
func izvanOznaka(k Kvar, rucni []Kvar) []Kvar {
	dijelovi := []Kvar{k}
	for _, r := range rucni {
		var ostali []Kvar
		for _, d := range dijelovi {
			ostali = append(ostali, odrezi(d, r)...)
		}
		dijelovi = ostali
	}
	return dijelovi
}

// odrezi su dijelovi kvara k prije i poslije kvara r.
func odrezi(k, r Kvar) []Kvar {
	if k.Do.Before(r.Od) || k.Od.After(r.Do) {
		return []Kvar{k}
	}
	var out []Kvar
	if prije := r.Od.Add(-time.Hour); !prije.Before(k.Od) {
		d := k
		d.Do, d.Traje = prije, false
		out = append(out, d)
	}
	if poslije := r.Do.Truncate(time.Hour).Add(time.Hour); !poslije.After(k.Do) {
		d := k
		d.Od, d.Izvorni = poslije, k.Pocetak()
		d.DioPrijeOznake = k.DioPrijeOznake || len(out) > 0
		out = append(out, d)
	}
	return out
}

// kvarIzOznake je kvar pod oznakom: otvorena oznaka traje do kraj (zadnje
// točke), a kad poslije njezina početka točaka nema, ima samo početak.
// Vrijednost prije kvara je zadnja točka prije oznake. Promjena uređaja
// gleda se samo u točkama otkad je oznaka stavljena.
func kvarIzOznake(o Oznaka, tocke []Tocka, kraj time.Time) Kvar {
	k := Kvar{Vrsta: Zaglavljen, Od: o.Od, Do: o.Do, Traje: o.Otvorena()}
	if o.Otvorena() {
		k.Do = kraj
		if kraj.Before(o.Od) {
			k.Do = o.Od
		}
		o.Mijenja = opetSeMijenja(tocke, kasnije(o.Od, o.Stavljeno))
	}
	if i := prvaOd(tocke, o.Od); i > 0 {
		k.Prije, k.ImaPrije = tocke[i-1].Cm, true
	}
	k.Oznaka = &o
	return k
}

// prvaOd je indeks prve točke u trenutku t ili poslije njega.
func prvaOd(tocke []Tocka, t time.Time) int {
	i, _ := slices.BinarySearchFunc(tocke, t, func(x Tocka, t time.Time) int { return x.Kad.Compare(t) })
	return i
}

// kasnije je kasniji od dva trenutka.
func kasnije(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// opetSeMijenja javlja ima li ZadnjihPodOznakom zadnjih točaka od trenutka
// od barem RazlicitihPodOznakom različitih vrijednosti, u rasponu većem od
// SumPodOznakom.
func opetSeMijenja(tocke []Tocka, od time.Time) bool {
	pod := tocke[prvaOd(tocke, od):]
	if len(pod) > ZadnjihPodOznakom {
		pod = pod[len(pod)-ZadnjihPodOznakom:]
	}
	razlicite := map[float64]bool{}
	najniza, najvisa := math.Inf(1), math.Inf(-1)
	for _, t := range pod {
		razlicite[t.Cm] = true
		najniza, najvisa = math.Min(najniza, t.Cm), math.Max(najvisa, t.Cm)
	}
	return len(razlicite) >= RazlicitihPodOznakom && najvisa-najniza > SumPodOznakom
}
