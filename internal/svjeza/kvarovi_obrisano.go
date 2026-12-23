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

// maknuta su očitanja živih izvora čije vrijednosti baza čvora više ne drži
// za izmjerene: po letvi i nizu, trenuci u sekundama s oznakama zapisa
// očitanja.
type maknuta map[string]map[niz]map[int64][]string

// dodaj zabilježi da niz u trenutku kad više nema vrijednost iz očitanja s
// oznakom zapisa id.
func (m maknuta) dodaj(letva, podrijetlo, velicina string, kad time.Time, id string) {
	n, t := niz{letva, IzvoriUzivo[podrijetlo], velicina}, kad.Unix()
	if m[letva] == nil {
		m[letva] = map[niz]map[int64][]string{}
	}
	if m[letva][n] == nil {
		m[letva][n] = map[int64][]string{}
	}
	m[letva][n][t] = append(m[letva][n][t], id)
}

// retciObrisanih su retci za uložene vrijednosti živih izvora kojih u bazi
// više nema. Pišu se iznova svaki put, bez obzira na starost i na to je li
// letva noćas uložena: kad izvor istu vrijednost ponovno da, ili je operater
// potvrdi, redak nestane i sat se vrati u arhivu. Očitanje koje je baza samo
// zaboravila, jer ga arhiva drži, ostaje u arhivi (zaboravljeno). Kad se baza ne da pročitati, ostaju svi stari retci, a kad se stablo letve ne
// da pročitati, njezini; greška se javi.
func (u *Ulagac) retciObrisanih(stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	m, errM := u.maknuta(stari)
	out, err := u.obrisaniBezLetve(stari)
	if err := errors.Join(errM, err); err != nil {
		return stariObrisani(stari, ""), fmt.Errorf("obrisana očitanja: %w", err)
	}
	var greske error
	for _, letva := range slices.Sorted(maps.Keys(m)) {
		retci, err := u.retciObrisanihLetve(m[letva], stari)
		if err != nil {
			greske = errors.Join(greske, fmt.Errorf("obrisana očitanja letve %s: %w", letva, err))
			retci = stariObrisani(stari, letva)
		}
		out = append(out, retci...)
	}
	return out, greske
}

// obrisaniBezLetve su upisani retci letvi kojih u registru više nema: letva
// je obrisana zajedno s očitanjima, pa se iz baze o njima više ništa ne zna, a
// u arhivi je ostala.
func (u *Ulagac) obrisaniBezLetve(stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	registar := map[string]bool{}
	err := zaRetke(u.Baza, `SELECT code FROM stations`, nil, func(r *sql.Rows) error {
		var letva string
		err := r.Scan(&letva)
		registar[letva] = true
		return err
	})
	return slices.DeleteFunc(stariObrisani(stari, ""), func(k arhiva.KvarPrograma) bool { return registar[k.Letva] }), err
}

// stariObrisani su upisani retci obrisanih očitanja živih izvora letve;
// prazna letva znači sve letve.
func stariObrisani(stari []arhiva.KvarPrograma, letva string) []arhiva.KvarPrograma {
	return slices.DeleteFunc(slices.Clone(stari), func(k arhiva.KvarPrograma) bool {
		return k.Razlog != arhiva.RazlogObrisano || !ziv(k.Izvor) || (letva != "" && k.Letva != letva)
	})
}

// retciObrisanihLetve su retci jedne letve: po jedan za svaki neprekinut dio
// niza u stablu čijih vrijednosti u bazi više nema. Protok stabla ne mora
// biti iz očitanja, jer u isti niz ulaze i uvezene datoteke, pa se izdvaja
// samo onaj koji je izvor dao uz očitanje.
func (u *Ulagac) retciObrisanihLetve(nizovi map[niz]map[int64][]string, stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	var out []arhiva.KvarPrograma
	for _, n := range poredani(nizovi) {
		trenuci := nizovi[n]
		var greske error
		po := slices.Sorted(maps.Keys(trenuci))
		do := time.Unix(po[len(po)-1], 0)
		dijelovi, err := arhiva.DijeloviNiza(u.Koren, arhiva.KvarPrograma{Letva: n.letva, Izvor: n.izvor, Velicina: n.velicina,
			Od: time.Unix(po[0], 0), Do: &do, Napomena: napomenaObrisanog, Razlog: arhiva.RazlogObrisano},
			func(t int64, v float64) bool {
				oznake, maknut := trenuci[t]
				if !maknut || n.velicina != "protok" {
					return maknut
				}
				dao, err := u.protokOcitanja(n, time.Unix(t, 0), v, oznake, stari)
				greske = errors.Join(greske, err)
				return dao
			})
		if err := errors.Join(err, greske); err != nil {
			return nil, err
		}
		out = append(out, dijelovi...)
	}
	return out, nil
}

// protokOcitanja javlja je li protok q iz stabla onaj koji je izvor dao uz
// očitanje: stoji u nekoj verziji očitanja u knjizi. Kad u knjizi nema
// verzije s protokom, vrijedi ono što je u popisu već bilo.
func (u *Ulagac) protokOcitanja(n niz, kad time.Time, q float64, oznake []string, stari []arhiva.KvarPrograma) (bool, error) {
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
	return isti || (!ima && imaVrijednost(stari, n, kad, q)), err
}

// istiProtok je najveća razlika do koje su dva zapisa istog protoka jednaka;
// bilješka protoka izvora drži šest decimala.
const istiProtok = 1e-5

// maknuta su očitanja živih izvora obrisana iz baze i ona koja su u bazi, a
// više nemaju vrijednost ili nisu pouzdana. stari su dosadašnji retci popisa.
func (u *Ulagac) maknuta(stari []arhiva.KvarPrograma) (maknuta, error) {
	m := maknuta{}
	return m, errors.Join(u.dodajObrisana(m, stari), u.dodajIspraznjena(m))
}

// zaboravljeno su razdoblja u kojima je baza obrisala stara javna očitanja,
// jer ih arhiva drži, po letvi i podrijetlu.
type zaboravljeno map[[2]string]models.RazdobljaKvara

// zaboravljeno čita razdoblja zaborava ovog računala; kraj ne ulazi.
func (u *Ulagac) zaboravljeno() (zaboravljeno, error) {
	out := zaboravljeno{}
	err := zaRetke(u.Baza, `SELECT s.code, z.origin, z.od, z.do_ FROM zaboravljena_javna z JOIN stations s ON s.id = z.station_id`, nil,
		func(r *sql.Rows) error {
			var k [2]string
			var od, do time.Time
			err := r.Scan(&k[0], &k[1], &od, &do)
			out[k] = append(out[k], models.RazdobljeKvara{Od: od, Do: do.Add(-time.Nanosecond)})
			return err
		})
	return out, err
}

// imaVrijednost javlja je li vrijednost v niza već u popisu kao obrisana.
func imaVrijednost(stari []arhiva.KvarPrograma, n niz, kad time.Time, v float64) bool {
	return slices.ContainsFunc(stari, func(k arhiva.KvarPrograma) bool {
		return k.Razlog == arhiva.RazlogObrisano && k.Letva == n.letva && k.Velicina == n.velicina && k.Pogada(n.izvor, kad, v)
	})
}

// imaRedak javlja je li sat niza već u popisu kao obrisan.
func imaRedak(stari []arhiva.KvarPrograma, n niz, kad time.Time) bool {
	return slices.ContainsFunc(stari, func(k arhiva.KvarPrograma) bool {
		return k.Razlog == arhiva.RazlogObrisano && n == niz{k.Letva, k.Izvor, k.Velicina} &&
			!kad.Before(k.Od) && k.Do != nil && !kad.After(*k.Do)
	})
}

// upitObrisanih su preuzeta očitanja kojima je zadnji trag u knjizi
// brisanje, a u bazi ih nema. Brisanja su rijetka i imaju svoj indeks; bez
// njega upit prolazi sve verzije očitanja.
var upitObrisanih = `SELECT v.entity_id, s.code, json_extract(v.payload, '$.origin'), json_extract(v.payload, '$.measured_at')
	FROM record_versions v INDEXED BY idx_versions_arhivirane JOIN stations s ON s.id = json_extract(v.payload, '$.station_id')
	WHERE v.entity = 'readings' AND v.archived = 1 AND json_extract(v.payload, '$.source') = ?
		AND json_extract(v.payload, '$.origin') IN (` + mjesta(len(IzvoriUzivo)) + `)
		AND NOT EXISTS (SELECT 1 FROM readings r WHERE r.id = v.entity_id)`

// dodajObrisana doda očitanja obrisana iz baze: bez vodostaja i bez protoka.
// Brisanje starih javnih očitanja iz knjige makne njihove verzije, ali uvijek
// ostavi zadnju verziju svakog računala. Kad je to brisanje jednog računala,
// a očitanje je poslije njega ponovno preuzelo drugo, dobro bi očitanje
// izgledalo kao obrisano. Zato u zaboravljenom razdoblju ostaje obrisano samo
// ono što je u popisu već bilo.
func (u *Ulagac) dodajObrisana(m maknuta, stari []arhiva.KvarPrograma) error {
	zaborav, err := u.zaboravljeno()
	if err != nil {
		return err
	}
	return zaRetke(u.Baza, upitObrisanih, append([]any{models.ReadingSourceImport}, podrijetla()...), func(r *sql.Rows) error {
		var id, letva, podrijetlo, kad string
		if err := r.Scan(&id, &letva, &podrijetlo, &kad); err != nil {
			return err
		}
		t, err := time.Parse(time.RFC3339Nano, kad)
		if err != nil {
			return err
		}
		_, zaboravljeno := zaborav[[2]string{letva, podrijetlo}].Pocetak(t)
		for _, velicina := range []string{"vodostaj", "protok"} {
			if !zaboravljeno || imaRedak(stari, niz{letva, IzvoriUzivo[podrijetlo], velicina}, t) {
				m.dodaj(letva, podrijetlo, velicina, t, id)
			}
		}
		return nil
	})
}

// upitIspraznjenih su preuzeta očitanja koja nisu pouzdana i ona koja su
// poslije upisa mijenjana, a vodostaja ili protoka nemaju. Očitanje bez
// vodostaja je ispražnjeno i kad je vrijednost uređaja uz njega ostala.
// Očitanje koje vrijednost nikad nije imalo nije mijenjano, pa ne ulazi. S
// njima su i očitanja službenih izvora kojima je vodostaj ispravljen: protok
// koji je izvor dao uz neispravljeni gradnja iz tih nizova ne miče sama, jer
// ga ne zna razlikovati od uvezenog službenog (arhiva.Sluzbeni).
var upitIspraznjenih = `SELECT r.id, s.code, r.origin, r.measured_at, r.level_cm IS NULL, r.flow_m3s IS NULL,
		r.flow_note LIKE '%` + models.UzNeispravljenuVrijednost + `' AS neispravljen,
		r.quality IN (` + mjesta(len(models.PouzdaneKvalitete)) + `) AS pouzdano
	FROM readings r JOIN stations s ON s.id = r.station_id
	WHERE r.source = ? AND r.origin IN (` + mjesta(len(IzvoriUzivo)) + `) AND (NOT pouzdano OR neispravljen
		OR (r.updated_at <> r.created_at AND (r.flow_m3s IS NULL OR r.level_cm IS NULL)))`

// ispraznjeno je redak upita upitIspraznjenih.
type ispraznjeno struct {
	id, letva, podrijetlo                            string
	kad                                              time.Time
	bezVodostaja, bezProtoka, neispravljen, pouzdano bool
}

// velicine su veličine čije uložene vrijednosti više ne vrijede.
func (o ispraznjeno) velicine() []string {
	if !o.pouzdano {
		return []string{"vodostaj", "protok"}
	}
	var out []string
	if o.bezVodostaja {
		out = append(out, "vodostaj")
	}
	if o.bezProtoka || (o.neispravljen && arhiva.Sluzbeni(IzvoriUzivo[o.podrijetlo])) {
		out = append(out, "protok")
	}
	return out
}

// dodajIspraznjena doda vrijednosti kojih u očitanju iz baze više nema, a
// uz očitanje koje nije pouzdano obje.
func (u *Ulagac) dodajIspraznjena(m maknuta) error {
	var args []any
	for _, k := range models.PouzdaneKvalitete {
		args = append(args, k)
	}
	args = append(append(args, models.ReadingSourceImport), podrijetla()...)
	return zaRetke(u.Baza, upitIspraznjenih, args, func(r *sql.Rows) error {
		var o ispraznjeno
		if err := r.Scan(&o.id, &o.letva, &o.podrijetlo, &o.kad, &o.bezVodostaja, &o.bezProtoka, &o.neispravljen, &o.pouzdano); err != nil {
			return err
		}
		for _, velicina := range o.velicine() {
			m.dodaj(o.letva, o.podrijetlo, velicina, o.kad, o.id)
		}
		return nil
	})
}

// zaRetke pozove redak za svaki redak upita; vraća prvu grešku.
func zaRetke(baza *sql.DB, upit string, args []any, redak func(*sql.Rows) error) error {
	r, err := baza.Query(upit, args...)
	if err != nil {
		return err
	}
	defer r.Close()
	for r.Next() {
		if err := redak(r); err != nil {
			return err
		}
	}
	return r.Err()
}
