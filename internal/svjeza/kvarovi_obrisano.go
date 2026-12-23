package svjeza

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// Obrisana očitanja uređaja. Ulaganje stablo samo dopunjuje, pa vrijednost
// koja je već uložena ostane u njemu i kad se očitanje u bazi poslije obriše,
// kad mu se vodostaj ili protok makne kao kvar ili kad dobije lošu kakvoću.
// Iz stabla se ne miče, jer se ono što je izvor rekao ne prepisuje, nego je
// popis kvarova programa izdvaja u niz kvara.

// napomenaObrisanog stoji u popisu uz sate čijih vrijednosti u bazi više
// nema.
const napomenaObrisanog = "očitanje je u bazi obrisano, ostalo bez te vrijednosti ili nije pouzdano"

// retciObrisanih su retci za uložene vrijednosti živih izvora kojih u bazi
// više nema. Pišu se iznova svaki put, bez obzira na starost i na to je li
// letva noćas uložena: kad izvor istu vrijednost ponovno da, ili je operater
// potvrdi, redak nestane i sat se vrati u arhivu. Upisani redak ostaje dok
// baza za njegov sat nema vrijednost, i kad joj o tome više nema traga: letva
// je obrisana iz registra, kanal se više ne prati ili je knjiga očišćena.
// Očitanje koje je baza samo zaboravila, jer ga arhiva drži, ostaje u arhivi
// (zaboravljeno). Kad se baza ne da pročitati, ostaju svi stari retci, a kad
// se stablo letve ne da pročitati, njezini; greška se javi.
func (u *Ulagac) retciObrisanih(stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	m, err := u.maknuta(stari)
	if err != nil {
		return stariObrisani(stari, ""), fmt.Errorf("obrisana očitanja: %w", err)
	}
	var out []arhiva.KvarPrograma
	var greske error
	for _, letva := range slices.Sorted(maps.Keys(m)) {
		retci, err := u.retciObrisanihLetve(letva, m[letva])
		if err != nil {
			greske = errors.Join(greske, fmt.Errorf("obrisana očitanja letve %s: %w", letva, err))
			retci = stariObrisani(stari, letva)
		}
		out = append(out, retci...)
	}
	return out, greske
}

// stariObrisani su upisani retci obrisanih očitanja živih izvora letve;
// prazna letva znači sve letve.
func stariObrisani(stari []arhiva.KvarPrograma, letva string) []arhiva.KvarPrograma {
	return slices.DeleteFunc(slices.Clone(stari), func(k arhiva.KvarPrograma) bool {
		return k.Razlog != arhiva.RazlogObrisano || !ziv(k.Izvor) || k.Do == nil || (letva != "" && k.Letva != letva)
	})
}

// retciObrisanihLetve su retci jedne letve: po jedan za svaki neprekinut dio
// niza u stablu čijih vrijednosti u bazi više nema.
func (u *Ulagac) retciObrisanihLetve(letva string, nizovi map[niz]*maknutiNiz) ([]arhiva.KvarPrograma, error) {
	vrijede, err := u.vrijedeUBazi(letva, nizovi)
	if err != nil {
		return nil, err
	}
	var out []arhiva.KvarPrograma
	for _, n := range poredani(nizovi) {
		var greske error
		od, do := nizovi[n].razdoblje()
		dijelovi, err := arhiva.DijeloviNiza(u.Koren, arhiva.KvarPrograma{Letva: n.letva, Izvor: n.izvor, Velicina: n.velicina,
			Od: od, Do: &do, Napomena: napomenaObrisanog, Razlog: arhiva.RazlogObrisano},
			func(t int64, v float64) bool {
				maknuta, err := u.jeMaknuta(n, nizovi[n], vrijede[n], t, v)
				greske = errors.Join(greske, err)
				return maknuta
			})
		if err := errors.Join(err, greske); err != nil {
			return nil, err
		}
		out = append(out, dijelovi...)
	}
	return out, nil
}

// vrijedeUBazi su trenuci u kojima baza za nizove letve ima pouzdanu
// vrijednost izvora, bez obzira na oznaku zapisa očitanja. Gledaju se samo
// razdoblja obrisanih očitanja i upisanih redaka.
func (u *Ulagac) vrijedeUBazi(letva string, nizovi map[niz]*maknutiNiz) (map[niz]map[int64]bool, error) {
	var od, do time.Time
	for _, m := range nizovi {
		o, d := m.razdoblje()
		if od.IsZero() || o.Before(od) {
			od = o
		}
		do = maxVrijeme(do, d)
	}
	ocitanja, err := u.ocitanja(letva, od, do.Add(time.Second))
	redci := map[niz][]arhiva.Redak{}
	for _, o := range ocitanja {
		dodajOcitanje(redci, o)
	}
	out := map[niz]map[int64]bool{}
	for n, r := range redci {
		out[n] = map[int64]bool{}
		for _, x := range r {
			out[n][x.Vrijeme.Unix()] = true
		}
	}
	return out, err
}

// jeMaknuta javlja je li vrijednost v iz stabla u trenutku t ona koje u bazi
// više nema. Protok stabla ne mora biti iz očitanja, jer u isti niz ulaze i
// uvezene datoteke, pa se izdvaja samo onaj koji je izvor dao uz očitanje.
func (u *Ulagac) jeMaknuta(n niz, m *maknutiNiz, vrijede map[int64]bool, t int64, v float64) (bool, error) {
	oznake, prazno := m.prazna[t]
	if !prazno {
		var obrisano bool
		if oznake, obrisano = m.obrisana[t]; vrijede[t] || (!obrisano && !m.uPopisu(t)) {
			return false, nil
		}
	}
	if n.velicina != "protok" {
		return true, nil
	}
	return u.protokOcitanja(m, t, v, oznake)
}

// protokOcitanja javlja je li protok q iz stabla onaj koji je izvor dao uz
// očitanje: stoji u nekoj verziji očitanja u knjizi. Kad u knjizi nema
// verzije s protokom, vrijedi ono što je u popisu već bilo.
func (u *Ulagac) protokOcitanja(m *maknutiNiz, t int64, q float64, oznake []string) (bool, error) {
	ima, isti := false, false
	var args []any
	for _, id := range oznake {
		args = append(args, id)
	}
	err := zaRetke(u.Baza, `SELECT json_extract(payload, '$.flow_m3s'), COALESCE(json_extract(payload, '$.flow_method'), ''),
			COALESCE(json_extract(payload, '$.flow_note'), '')
		FROM record_versions WHERE entity = 'readings' AND entity_id IN (`+mjesta(len(oznake))+`)`, args, func(r *sql.Rows) error {
		var protok sql.NullFloat64
		var metoda, biljeska string
		err := r.Scan(&protok, &metoda, &biljeska)
		if dao := models.ProtokIzvora(nullBroj(protok), metoda, biljeska); dao != nil {
			ima, isti = true, isti || math.Abs(*dao-q) < istiProtok
		}
		return err
	})
	return isti || (!ima && m.vrijednostUPopisu(t, q)), err
}

// istiProtok je najveća razlika do koje su dva zapisa istog protoka jednaka;
// bilješka protoka izvora drži šest decimala.
const istiProtok = 1e-5
