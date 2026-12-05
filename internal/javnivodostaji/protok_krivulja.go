package javnivodostaji

import (
	"context"
	"sync/atomic"

	"gocop/internal/models"
)

// Protok iz naše krivulje.
//
// Hrvatske vode su 6. 11. 2026. postaje prebacile na nove brojeve. Na novom
// broju dio postaja ima vodostaj, ali nema protok (Botovo, Novo Virje,
// Tuhovec…), jer je ondje protok računala letva iz krivulje upisane na starom
// zapisu. Krivulje istih letvi imamo u arhivi, pa protok izračunamo sami kad
// ga izvor ne da. Očitanje to i kaže: način je krivulja, a bilješka govori
// čija. Isto vrijedi kad izvor umjesto protoka da 0 tamo gdje rijeka teče.

// KrivuljeLetve daje krivulje protoka letve po šifri (botovo, tuhovec…),
// najnovija prva. Prazno kad letva krivulje nema.
type KrivuljeLetve func(ctx context.Context, sifra string) ([]models.HQKrivulja, error)

// BiljeskaNaseKrivulje stoji uz protok koji je izračunao goCOP
const BiljeskaNaseKrivulje = models.BiljeskaNaseKrivulje

// greskaKrivuljaJavljena: greška čitanja krivulja javlja se jednom, a ne za
// svaku letvu svaki sat (čvor bez arhive inače bi zatrpao dnevnik).
var greskaKrivuljaJavljena atomic.Bool

// protokIzKrivulje dopuni retke bez protoka protokom iz naše krivulje, a
// retcima s vodostajem ispravljenim po ručnom očitanju zamijeni protok izvora
// (protokUzIspravak)
func (u *Uvoznik) protokIzKrivulje(ctx context.Context, st *models.Station, skupine ...[]Redak) {
	var krivulje []models.HQKrivulja
	if trebaProtok(skupine...) {
		krivulje = u.krivuljeLetve(ctx, st)
	}
	for _, redci := range skupine {
		odbaciNulu(redci, krivulje)
		dopuniKrivuljom(redci, krivulje)
		protokUzIspravak(redci, krivulje)
	}
}

// krivuljeLetve su naše krivulje protoka letve; nil kad ih nema ili se ne
// mogu pročitati
func (u *Uvoznik) krivuljeLetve(ctx context.Context, st *models.Station) []models.HQKrivulja {
	if u.Krivulje == nil {
		return nil
	}
	krivulje, err := u.Krivulje(ctx, st.Code)
	if err != nil && !greskaKrivuljaJavljena.Swap(true) {
		u.Zapisnik("javni vodostaji: protok iz krivulje se ne računa, krivulje se ne mogu pročitati: %v", err)
	}
	if err != nil {
		return nil
	}
	return krivulje
}

// trebaProtok javlja ima li redak s vodostajem, a bez protoka, s protokom 0
// (vidi odbaciNulu) ili s protokom uz ispravljeni vodostaj
func trebaProtok(skupine ...[]Redak) bool {
	for _, redci := range skupine {
		for _, r := range redci {
			if r.LevelCm != nil && (r.FlowM3s == nil || *r.FlowM3s <= 0 || r.Ispravak != 0) {
				return true
			}
		}
	}
	return false
}

// protokUzIspravak: retku s vodostajem ispravljenim po ručnom očitanju protok
// izvora zamijeni naš iz ispravljenog vodostaja, a kad krivulja to ne može,
// bilješka kaže da ga je izvor dao uz neispravljenu vrijednost uređaja
// (models.ProtokOcitanja.UzVodostaj). Protok koji je izračunala naša krivulja
// već je iz ispravljenog vodostaja.
func protokUzIspravak(redci []Redak, krivulje []models.HQKrivulja) {
	for i := range redci {
		r := &redci[i]
		if r.Ispravak == 0 || r.LevelCm == nil || r.FlowM3s == nil || models.ProtokIzNaseKrivulje(r.FlowMetoda, r.FlowBiljeska) {
			continue
		}
		p := models.ProtokOcitanja{M3s: r.FlowM3s, Metoda: r.FlowMetoda, Biljeska: r.FlowBiljeska}.UzVodostaj(krivulje, r.Kad, *r.LevelCm, true)
		r.FlowM3s, r.FlowMetoda, r.FlowBiljeska = p.M3s, p.Metoda, p.Biljeska
	}
}

// odbaciNulu briše protok 0 (ili manji) koji je izvor dao uz vodostaj na
// kojem naša krivulja kaže da rijeka teče (models.HQKrivulja.NulaNijeProtok).
// Takav redak poslije dopuni naša krivulja, ako je vodostaj u njezinu
// rasponu; inače ostaje bez protoka, a prognoza ga računa iz vodostaja.
// Vraća koliko je nula odbačeno.
func odbaciNulu(redci []Redak, krivulje []models.HQKrivulja) int {
	n := 0
	for i := range redci {
		r := &redci[i]
		if r.FlowM3s == nil || *r.FlowM3s > 0 || r.LevelCm == nil {
			continue
		}
		k := models.KrivuljaUTrenutku(krivulje, r.Kad)
		if k == nil || !k.NulaNijeProtok(*r.LevelCm) {
			continue
		}
		r.FlowM3s, r.FlowMetoda, r.FlowBiljeska = nil, "", ""
		n++
	}
	return n
}

// dopuniKrivuljom upiše protok retcima koji imaju vodostaj, a nemaju protok,
// krivuljom koja vrijedi u tom trenutku. Izvan raspona krivulje protok
// ostaje prazan: ondje ga nitko nije mjerio. Vraća koliko je redaka dopunjeno.
func dopuniKrivuljom(redci []Redak, krivulje []models.HQKrivulja) int {
	n := 0
	for i := range redci {
		r := &redci[i]
		if r.FlowM3s != nil || r.LevelCm == nil {
			continue
		}
		q, ok := models.ProtokKrivuljom(krivulje, r.Kad, *r.LevelCm)
		if !ok {
			continue
		}
		r.FlowM3s = floatPtr(q)
		r.FlowMetoda = models.FlowMethodKrivulja
		r.FlowBiljeska = BiljeskaNaseKrivulje
		n++
	}
	return n
}
