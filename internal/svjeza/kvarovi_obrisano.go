package svjeza

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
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
// za izmjerene: po letvi i nizu, trenuci u sekundama.
type maknuta map[string]map[niz]map[int64]bool

// dodaj zabilježi da niz u trenutku kad više nema vrijednost.
func (m maknuta) dodaj(letva, podrijetlo, velicina string, kad time.Time) {
	n := niz{letva, IzvoriUzivo[podrijetlo], velicina}
	if m[letva] == nil {
		m[letva] = map[niz]map[int64]bool{}
	}
	if m[letva][n] == nil {
		m[letva][n] = map[int64]bool{}
	}
	m[letva][n][kad.Unix()] = true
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
		retci, err := u.retciObrisanihLetve(m[letva])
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
// niza u stablu čijih vrijednosti u bazi više nema.
func (u *Ulagac) retciObrisanihLetve(nizovi map[niz]map[int64]bool) ([]arhiva.KvarPrograma, error) {
	var out []arhiva.KvarPrograma
	for _, n := range poredani(nizovi) {
		trenuci := nizovi[n]
		po := slices.Sorted(maps.Keys(trenuci))
		do := time.Unix(po[len(po)-1], 0)
		dijelovi, err := arhiva.DijeloviNiza(u.Koren, arhiva.KvarPrograma{Letva: n.letva, Izvor: n.izvor, Velicina: n.velicina,
			Od: time.Unix(po[0], 0), Do: &do, Napomena: napomenaObrisanog, Razlog: arhiva.RazlogObrisano},
			func(t int64) bool { return trenuci[t] })
		if err != nil {
			return nil, err
		}
		out = append(out, dijelovi...)
	}
	return out, nil
}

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
var upitObrisanih = `SELECT s.code, json_extract(v.payload, '$.origin'), json_extract(v.payload, '$.measured_at')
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
		var letva, podrijetlo, kad string
		if err := r.Scan(&letva, &podrijetlo, &kad); err != nil {
			return err
		}
		t, err := time.Parse(time.RFC3339Nano, kad)
		if err != nil {
			return err
		}
		_, zaboravljeno := zaborav[[2]string{letva, podrijetlo}].Pocetak(t)
		for _, velicina := range []string{"vodostaj", "protok"} {
			if !zaboravljeno || imaRedak(stari, niz{letva, IzvoriUzivo[podrijetlo], velicina}, t) {
				m.dodaj(letva, podrijetlo, velicina, t)
			}
		}
		return nil
	})
}

// upitIspraznjenih su preuzeta očitanja koja nisu pouzdana i ona koja su
// poslije upisa mijenjana, a vodostaja ili protoka nemaju. Očitanje bez
// vodostaja je ispražnjeno i kad je vrijednost uređaja uz njega ostala.
// Očitanje koje vrijednost nikad nije imalo nije mijenjano, pa ne ulazi.
var upitIspraznjenih = `SELECT s.code, r.origin, r.measured_at, r.level_cm IS NULL, r.flow_m3s IS NULL,
		r.quality IN (` + mjesta(len(models.PouzdaneKvalitete)) + `) AS pouzdano
	FROM readings r JOIN stations s ON s.id = r.station_id
	WHERE r.source = ? AND r.origin IN (` + mjesta(len(IzvoriUzivo)) + `) AND (NOT pouzdano
		OR (r.updated_at <> r.created_at AND (r.flow_m3s IS NULL OR r.level_cm IS NULL)))`

// dodajIspraznjena doda vrijednosti kojih u očitanju iz baze više nema, a
// uz očitanje koje nije pouzdano obje.
func (u *Ulagac) dodajIspraznjena(m maknuta) error {
	var args []any
	for _, k := range models.PouzdaneKvalitete {
		args = append(args, k)
	}
	args = append(append(args, models.ReadingSourceImport), podrijetla()...)
	return zaRetke(u.Baza, upitIspraznjenih, args, func(r *sql.Rows) error {
		var letva, podrijetlo string
		var kad time.Time
		var bezVodostaja, bezProtoka, pouzdano bool
		if err := r.Scan(&letva, &podrijetlo, &kad, &bezVodostaja, &bezProtoka, &pouzdano); err != nil {
			return err
		}
		if bezVodostaja || !pouzdano {
			m.dodaj(letva, podrijetlo, "vodostaj", kad)
		}
		if bezProtoka || !pouzdano {
			m.dodaj(letva, podrijetlo, "protok", kad)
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
