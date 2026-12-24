package svjeza

import (
	"database/sql"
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
		if _, ima := poNizovima(zaUlaganje(odTrenutka(ocitanja, k.Add(time.Second))))[n]; ima {
			pocetak = minVrijeme(pocetak, k.In(models.Zagreb).AddDate(0, 0, -preklop))
		}
	}
	return pocetak, nil
}

// opsegUlozene je opseg letve koja je već ulagana: sve od zapis.pocetak, a
// prije toga očitanja upisana ili promijenjena poslije zadnjeg ulaganja.
// Bez njih bi obrisana vrijednost koju je izvor poslije dao ispravnu izašla
// iz popisa kvarova, a u stablu bi ostala stara, kriva. Promjena se traži i
// preklop dana prije zadnjeg ulaganja, jer očitanje s drugog računala zna
// stići kasnije nego što je promijenjeno. Kad stigne još kasnije, sat doda
// popis kvarova (dodajIzdvojene). Dani između tih sati i početka ne ulažu se
// ponovno: u njih su u međuvremenu mogle ući službene vrijednosti.
func (u *Ulagac) opsegUlozene(letva string, z zapis) (opseg, error) {
	o := opseg{od: z.pocetak(), stari: map[satIzvora]bool{}}
	args := append([]any{letva, models.ReadingSourceImport}, podrijetla()...)
	args = append(args, o.od.UTC(), time.Unix(z.ulozeno, 0).UTC().AddDate(0, 0, -preklop))
	err := zaRetke(u.Baza, `SELECT r.measured_at, r.origin FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE s.code = ? AND r.source = ? AND r.origin IN (`+mjesta(len(IzvoriUzivo))+`)
			AND r.measured_at < ? AND r.updated_at >= ?`, args, func(r *sql.Rows) error {
		var kad time.Time
		var podrijetlo string
		err := r.Scan(&kad, &podrijetlo)
		o.stari[satIzvora{IzvoriUzivo[podrijetlo], kad.Unix()}] = true
		return err
	})
	if err != nil {
		return o, err
	}
	return o, u.dodajIzdvojene(letva, o)
}

// dodajIzdvojene doda u opseg starije sate koje popis kvarova programa
// izdvaja, a baza za njih sad ima drugu vrijednost nego stablo. Redak popisa
// piše se prema bazi, pa bi nestao, a u arhivu bi se iz stabla vratila
// stara, kriva vrijednost.
func (u *Ulagac) dodajIzdvojene(letva string, o opseg) error {
	izdvojeni := u.izdvojeniPrije(letva, o.od)[letva]
	najstariji := o.od
	for _, m := range izdvojeni {
		prvi, _ := m.razdoblje()
		najstariji = minVrijeme(najstariji, prvi)
	}
	if najstariji.Equal(o.od) {
		return nil
	}
	uBazi, err := u.vrijednostiBaze(letva, najstariji, o.od)
	if err != nil {
		return err
	}
	for n, m := range izdvojeni {
		if err := u.dodajRazlicite(n, m, uBazi[n], o); err != nil {
			return err
		}
	}
	return nil
}

// dodajRazlicite doda u opseg sate jednog niza u kojima popis izdvaja
// vrijednost iz stabla, a baza ima drugu.
func (u *Ulagac) dodajRazlicite(n niz, m *maknutiNiz, uBazi map[int64][]float64, o opseg) error {
	pocetak, kraj := m.razdoblje()
	_, err := arhiva.DijeloviNiza(u.Koren, arhiva.KvarPrograma{Letva: n.letva, Izvor: n.izvor, Velicina: n.velicina, Od: pocetak, Do: &kraj},
		func(t int64, v float64) bool {
			if drukcija(uBazi[t], v) && m.vrijednostUPopisu(t, v) {
				o.stari[satIzvora{n.izvor, t}] = true
			}
			return false
		})
	return err
}

// drukcija javlja da baza za trenutak ima vrijednost, ali nijednu jednaku v.
func drukcija(uBazi []float64, v float64) bool {
	return len(uBazi) > 0 && !slices.ContainsFunc(uBazi, func(x float64) bool { return math.Abs(x-v) < istiZapis })
}

// izdvojeniPrije su nizovi letve koje popis kvarova programa izdvaja prije
// trenutka od, s retcima popisa. Kad se popis ne da pročitati, nema ih:
// tada se popis ni ne piše iznova, a grešku javlja popisiKvarove.
func (u *Ulagac) izdvojeniPrije(letva string, od time.Time) maknuta {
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
	return m
}

// zivRedak javlja je li redak popisa program sam napisao za živi niz.
func zivRedak(k arhiva.KvarPrograma) bool {
	return k.Do != nil && ziv(k.Izvor) && razlogPrograma(k.Razlog)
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
