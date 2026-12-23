package svjeza

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// odZaostalih je prvi trenutak koji se ulaže u letvu kad neki njezin niz u
// stablu zaostaje: datoteka mu završava prije trenutka od, a baza ima
// očitanja tog niza poslije kraja datoteke. Ulaganje tada kreće od kraja
// datoteke (s preklopom), pa niz dobije dane koje nije dobio, na primjer
// dok je bio preskočen ili kad je stablo vraćeno iz starije kopije. Niz
// kojemu je izvor prestao javljati početak ne pomiče. Niz bez datoteke i
// ispravljeni niz ovdje se ne gledaju, a ni letva bez mape u stablu (prazan
// sliv): mapu joj tek daje slivZa, pa nema datoteke koja bi zaostajala.
func (u *Ulagac) odZaostalih(sliv, letva string, od time.Time) (time.Time, error) {
	if sliv == "" {
		return od, nil
	}
	krajevi, err := krajeviPrije(u.Koren, sliv, letva, od)
	if err != nil || len(krajevi) == 0 {
		return od, err
	}
	najstariji := od
	for _, k := range krajevi {
		najstariji = minVrijeme(najstariji, k)
	}
	ocitanja, err := u.ocitanja(letva, najstariji, od)
	if err != nil {
		return od, err
	}
	pocetak := od
	for n, k := range krajevi {
		if _, ima := poNizovima(ocitanja, k.Add(time.Second))[n]; ima {
			pocetak = minVrijeme(pocetak, k.In(models.Zagreb).AddDate(0, 0, -preklop))
		}
	}
	return pocetak, nil
}

// odPromijenjenih je početak ulaganja letve (zapis.pocetak), a ranije kad je
// poslije zadnjeg ulaganja upisano ili promijenjeno starije očitanje: tada od
// njega. Inače bi obrisana vrijednost koju je izvor poslije dao ispravnu
// izašla iz popisa kvarova, a u stablu bi ostala stara, kriva. Promjena se
// traži i preklop dana prije zadnjeg ulaganja, jer očitanje s drugog računala
// zna stići kasnije nego što je promijenjeno. Kad stigne još kasnije, početak
// pomiče sat iz popisa kvarova (odIzdvojenih).
func (u *Ulagac) odPromijenjenih(letva string, z zapis) (time.Time, error) {
	od := z.pocetak()
	args := append([]any{letva, models.ReadingSourceImport}, podrijetla()...)
	args = append(args, od.UTC(), time.Unix(z.ulozeno, 0).UTC().AddDate(0, 0, -preklop))
	var kad time.Time
	err := u.Baza.QueryRow(`SELECT r.measured_at FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE s.code = ? AND r.source = ? AND r.origin IN (`+mjesta(len(IzvoriUzivo))+`)
			AND r.measured_at < ? AND r.updated_at >= ? ORDER BY r.measured_at LIMIT 1`, args...).Scan(&kad)
	switch {
	case err == nil:
		od = kad
	case !errors.Is(err, sql.ErrNoRows):
		return od, err
	}
	return u.odIzdvojenih(letva, od)
}

// odIzdvojenih je početak ulaganja od, a ranije kad popis kvarova programa
// izdvaja stariji sat letve za koji baza sad ima drugu vrijednost nego
// stablo. Redak popisa piše se prema bazi, pa bi nestao, a u arhivu bi se iz
// stabla vratila stara, kriva vrijednost.
func (u *Ulagac) odIzdvojenih(letva string, od time.Time) (time.Time, error) {
	izdvojeni := u.izdvojeniPrije(letva, od)
	najstariji := od
	for _, m := range izdvojeni {
		prvi, _ := m.razdoblje()
		najstariji = minVrijeme(najstariji, prvi)
	}
	if najstariji.Equal(od) {
		return od, nil
	}
	uBazi, err := u.vrijednostiBaze(letva, najstariji, od)
	if err != nil {
		return od, err
	}
	pocetak := od
	for n, m := range izdvojeni {
		prvi, err := u.prviRazlicit(n, m, uBazi[n], od)
		if err != nil {
			return od, err
		}
		pocetak = minVrijeme(pocetak, prvi)
	}
	return pocetak, nil
}

// izdvojeniPrije su nizovi letve koje popis kvarova programa izdvaja prije
// trenutka od, s retcima popisa. Kad se popis ne da pročitati, nema ih:
// tada se popis ni ne piše iznova, a grešku javlja popisiKvarove.
func (u *Ulagac) izdvojeniPrije(letva string, od time.Time) map[niz]*maknutiNiz {
	popis, err := arhiva.CitajKvarovePrograma(u.Koren)
	if err != nil {
		popis = nil
	}
	m := maknuta{}
	for _, k := range popis {
		if k.Letva == letva && k.Od.Before(od) && zivRedak(k) {
			n := m.niz(niz{letva, k.Izvor, k.Velicina})
			n.popis = append(n.popis, k)
		}
	}
	return m[letva]
}

// zivRedak javlja je li redak popisa program sam napisao za živi niz.
func zivRedak(k arhiva.KvarPrograma) bool {
	return k.Do != nil && ziv(k.Izvor) && razlogPrograma(k.Razlog)
}

// prviRazlicit je prvi izdvojeni trenutak niza u kojem baza ima vrijednost,
// ali drukčiju od one u stablu; bez njega je od.
func (u *Ulagac) prviRazlicit(n niz, m *maknutiNiz, uBazi map[int64][]float64, od time.Time) (time.Time, error) {
	prvi := od
	pocetak, kraj := m.razdoblje()
	_, err := arhiva.DijeloviNiza(u.Koren, arhiva.KvarPrograma{Letva: n.letva, Izvor: n.izvor, Velicina: n.velicina, Od: pocetak, Do: &kraj},
		func(t int64, v float64) bool {
			ista := slices.ContainsFunc(uBazi[t], func(x float64) bool { return math.Abs(x-v) < istiZapis })
			if len(uBazi[t]) > 0 && !ista && m.uPopisu(t) {
				prvi = minVrijeme(prvi, time.Unix(t, 0))
			}
			return false
		})
	return prvi, err
}

func minVrijeme(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// krajeviPrije su krajevi satnih nizova živih izvora letve u stablu koji
// završavaju prije trenutka od.
func krajeviPrije(koren, sliv, letva string, od time.Time) (map[niz]time.Time, error) {
	mapa, err := arhiva.MapaLetve(koren, sliv, letva)
	if err != nil {
		return nil, err
	}
	puts, err := filepath.Glob(filepath.Join(mapa, letva+"_*_satni_*.csv"))
	out := map[niz]time.Time{}
	procitani := map[niz]bool{}
	for _, p := range puts {
		n, ok := nizDatoteke(letva, filepath.Base(p))
		if !ok || procitani[n] {
			continue
		}
		procitani[n] = true
		kraj, ima, err := krajNiza(koren, sliv, n)
		if err != nil {
			return nil, fmt.Errorf("niz %s/%s se u stablu ne da pročitati do kraja: %w", n.izvor, n.velicina, err)
		}
		if ima && kraj.Before(od) {
			out[n] = kraj
		}
	}
	return out, err
}

// nizDatoteke je niz živog izvora po imenu datoteke u mapi letve.
func nizDatoteke(letva, ime string) (niz, bool) {
	d := strings.Split(strings.TrimSuffix(ime, ".csv"), "_")
	if len(d) != 5 || d[0] != letva || !jeZiviIzvor(d[1]) {
		return niz{}, false
	}
	return niz{letva, d[1], d[2]}, true
}

func jeZiviIzvor(izvor string) bool {
	for _, i := range IzvoriUzivo {
		if i == izvor {
			return true
		}
	}
	return false
}

// krajNiza je zadnji trenutak satnog niza u stablu.
func krajNiza(koren, sliv string, n niz) (time.Time, bool, error) {
	redci, err := arhiva.PostojeciRedci(koren, sliv, n.letva, n.izvor, n.velicina, "satni")
	var kraj time.Time
	for _, r := range redci {
		if r.Vrijeme.After(kraj) {
			kraj = r.Vrijeme
		}
	}
	return kraj, !kraj.IsZero(), err
}
