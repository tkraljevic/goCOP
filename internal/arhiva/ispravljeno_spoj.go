package arhiva

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
)

// Ispravljeni vodostaj u spoju (Odluke (19. 12. 2026.)): račun i učenje
// idu po ispravljenim vrijednostima, redom ovjereni nizovi, ručno očitanje,
// ispravljeno, uređaj. Ispravljeni niz nije izvor za sebe, nego stoji
// umjesto vrijednosti uređaja u istom satu. Zato ulazi samo ondje gdje je
// izvorni niz uključen i ima vrijednost: sat koji je popis kvarova odvojio,
// i sat koji čeka ručno očitanje, ne ulazi ni ispravljen ni kakav ga je dao
// uređaj.

// ispravljeniSpoja su ispravljeni vodostaji letve koji smiju u spoj.
type ispravljeniSpoja struct {
	po     map[int64]ispravljenSat // po trenutku
	sati   map[int64]bool          // sati od 1970. s ispravljenim vodostajem
	izvori map[string]bool         // izvori kojima je vodostaj ispravljen
}

// ispravljenSat je ispravljeni vodostaj i mjesto njegova izvora u redu
// spajanja.
type ispravljenSat struct {
	spojena
	mjesto int
}

// upitIspravljenih su ispravljeni vodostaji letve u trenucima u kojima i
// izvorni niz ima vrijednost. Razlika veća od granice ispravka je kvar
// uređaja, a ne odstupanje (models.NajveciIspravak). Preuzimanje takav
// ispravak više ne stvara, pa uvjet vrijedi samo za ispravke upisane prije te
// granice.
const upitIspravljenih = `SELECT nx.izvor, i.vrijeme, i.vrijednost
	FROM nizovi nx
	JOIN nizovi ni ON ni.letva = nx.letva AND ni.velicina = nx.velicina AND ni.vrsta = nx.vrsta
		AND ni.izvor = nx.izvor || '` + NastavakIspravljeno + `'
	JOIN ocitanja i ON i.niz = ni.id
	JOIN ocitanja o ON o.niz = nx.id AND o.vrijeme = i.vrijeme
	WHERE nx.letva = ? AND nx.velicina = 'vodostaj' AND nx.vrsta = 'satni' AND abs(i.vrijednost - o.vrijednost) <= ?`

// ispravljeniZaSpoj čita ispravljene vodostaje uključenih izvora letve.
// Točnost je ona izvornog niza.
func ispravljeniZaSpoj(db Izvrsitelj, letva string, redSpajanja []string, tocnost func(string) float64) (ispravljeniSpoja, error) {
	out := ispravljeniSpoja{po: map[int64]ispravljenSat{}, sati: map[int64]bool{}, izvori: map[string]bool{}}
	rows, err := db.Query(upitIspravljenih, letva, models.NajveciIspravak)
	if err != nil {
		return out, fmt.Errorf("ispravljeni vodostaji: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var izvor string
		var kad int64
		var v float64
		if err := rows.Scan(&izvor, &kad, &v); err != nil {
			return out, fmt.Errorf("ispravljeni vodostaji: %w", err)
		}
		if mjesto := slices.Index(redSpajanja, izvor); mjesto >= 0 {
			out.dodaj(izvor, kad, ispravljenSat{spojena{v: v, izvor: Ispravljeni(izvor), vrsta: "trenutna", tocnost: tocnost(izvor)}, mjesto})
		}
	}
	return out, rows.Err()
}

// dodaj upiše ispravljeni vodostaj izvora; u istom trenutku ostaje izvor
// koji je prije u redu spajanja.
func (s ispravljeniSpoja) dodaj(izvor string, kad int64, novi ispravljenSat) {
	s.sati[kad/3600], s.izvori[izvor] = true, true
	if prije, ima := s.po[kad]; !ima || novi.mjesto < prije.mjesto {
		s.po[kad] = novi
	}
}

// sluzbeni su živi izvori u čiji niz ulaze i uvezene datoteke službe koja
// letvu vodi. Ostali živi izvori imaju svoj niz (-uzivo).
var sluzbeni = []string{"vituki", "danubehis", "pegelonline"}

// Sluzbeni javlja drži li niz živog izvora i uvezene službene vrijednosti.
func Sluzbeni(izvor string) bool { return slices.Contains(sluzbeni, izvor) }

// ispraviSatne u satnom spoju vodostaja i protoka letve primijeni njezine
// ispravljene vodostaje (primijeni). Ostale veličine ne dira.
func ispraviSatne(db Izvrsitelj, letva, velicina string, redSpajanja []string, satni map[int64]spojena, tocnost func(string) float64) error {
	if velicina != "vodostaj" && velicina != "protok" {
		return nil
	}
	isp, err := ispravljeniZaSpoj(db, letva, redSpajanja, tocnost)
	if err != nil {
		return err
	}
	isp.primijeni(satni, velicina == "vodostaj")
	return nil
}

// primijeni stavi ispravljeni vodostaj umjesto vrijednosti uređaja.
// Ovjereni nizovi i ručno očitanje ostaju. Ostale vrijednosti dojava iz
// istog sata izlaze iz spoja, jer za njih ispravljene nema: desetminutne, i
// protok koji je izvor izračunao iz neispravljenog vodostaja. Službeni
// protok nije izračunat iz tog vodostaja, pa ostaje; onaj koji je u isti niz
// došao uz živo očitanje izdvaja popis kvarova programa.
func (s ispravljeniSpoja) primijeni(satni map[int64]spojena, vodostaj bool) {
	for kad, stara := range satni {
		if !s.sati[kad/3600] || !s.zamjenjuje(stara.izvor, vodostaj) {
			continue
		}
		if nova, ima := s.po[kad]; ima && vodostaj {
			satni[kad] = nova.spojena
			continue
		}
		delete(satni, kad)
	}
}

// zamjenjuje javlja miče li ispravljeni vodostaj vrijednost izvora iz istog
// sata: vodostaj uređaja uvijek, a protok samo kad nije službeni.
func (s ispravljeniSpoja) zamjenjuje(izvor string, vodostaj bool) bool {
	return s.uredjaj(izvor) && (vodostaj || !Sluzbeni(izvor))
}

// uredjaj javlja nosi li izvor vrijednost mjernog uređaja, koju ispravljeni
// vodostaj zamjenjuje: izvor koji je ispravljen ili druga dojava automatike.
func (s ispravljeniSpoja) uredjaj(izvor string) bool { return s.izvori[izvor] || Dojava(izvor) }

// PogadaSpoj javlja pogađa li redak popisa kvarova vrijednost spojenog
// niza: kao Pogada, a ispravljeni vodostaj i kad pogađa njegov izvorni niz.
// Raspon vrijednosti tada ne vrijedi, jer govori o vrijednosti uređaja, a
// redak bez početka ne vrijedi za ispravljeni: bez raspona bi odnio sve.
func (k KvarPrograma) PogadaSpoj(izvor string, t time.Time, v float64) bool {
	if k.Pogada(izvor, t, v) {
		return true
	}
	osnovni, ispravljen := strings.CutSuffix(izvor, NastavakIspravljeno)
	k.Najmanje, k.Najvise = nil, nil
	return ispravljen && !k.Od.IsZero() && k.Pogada(osnovni, t, v)
}
