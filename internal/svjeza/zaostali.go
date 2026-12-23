package svjeza

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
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
// zna stići kasnije nego što je promijenjeno.
func (u *Ulagac) odPromijenjenih(letva string, z zapis) (time.Time, error) {
	od := z.pocetak()
	args := append([]any{letva, models.ReadingSourceImport}, podrijetla()...)
	args = append(args, od.UTC(), time.Unix(z.ulozeno, 0).UTC().AddDate(0, 0, -preklop))
	var kad time.Time
	err := u.Baza.QueryRow(`SELECT r.measured_at FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE s.code = ? AND r.source = ? AND r.origin IN (`+mjesta(len(IzvoriUzivo))+`)
			AND r.measured_at < ? AND r.updated_at >= ? ORDER BY r.measured_at LIMIT 1`, args...).Scan(&kad)
	if errors.Is(err, sql.ErrNoRows) {
		return od, nil
	}
	return kad, err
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
