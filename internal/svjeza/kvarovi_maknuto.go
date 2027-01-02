package svjeza

import (
	"database/sql"
	"errors"
	"maps"
	"slices"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// maknuta su uložene vrijednosti živih izvora kojih u bazi čvora možda više
// nema, po letvi i nizu.
type maknuta map[string]map[niz]*maknutiNiz

// maknutiNiz su trenuci jednog niza, u sekundama, s oznakama zapisa
// očitanja.
type maknutiNiz struct {
	prazna      map[int64][]string    // očitanje je u bazi, ali vrijednost mu ne vrijedi
	obrisana    map[int64][]string    // očitanje s tom oznakom je obrisano
	premjestena map[int64][]string    // očitanje s tom oznakom premješteno je na drugu letvu
	popis       []arhiva.KvarPrograma // dosadašnji retci niza
}

// niz je zapis niza n; kad ga još nema, novi.
func (m maknuta) niz(n niz) *maknutiNiz {
	if m[n.letva] == nil {
		m[n.letva] = map[niz]*maknutiNiz{}
	}
	if m[n.letva][n] == nil {
		m[n.letva][n] = &maknutiNiz{
			prazna:      map[int64][]string{},
			obrisana:    map[int64][]string{},
			premjestena: map[int64][]string{},
		}
	}
	return m[n.letva][n]
}

// razdoblje je vrijeme od prvog do zadnjeg trenutka niza.
func (m *maknutiNiz) razdoblje() (od, do time.Time) {
	t := slices.AppendSeq(slices.Collect(maps.Keys(m.prazna)), maps.Keys(m.obrisana))
	t = slices.AppendSeq(t, maps.Keys(m.premjestena))
	for _, k := range m.popis {
		t = append(t, k.Od.Unix(), k.Do.Unix())
	}
	return time.Unix(slices.Min(t), 0), time.Unix(slices.Max(t), 0)
}

// uPopisu javlja je li trenutak već u popisu kao obrisan.
func (m *maknutiNiz) uPopisu(t int64) bool {
	return slices.ContainsFunc(m.popis, func(k arhiva.KvarPrograma) bool { return k.Od.Unix() <= t && t <= k.Do.Unix() })
}

// uPopisuPremjestenih javlja je li trenutak t u dosadašnjem popisu zabilježen
// samo s napomenom premještenog očitanja.
func (m *maknutiNiz) uPopisuPremjestenih(t int64) bool {
	ima := false
	for _, k := range m.popis {
		if k.Od.Unix() <= t && t <= k.Do.Unix() {
			if k.Napomena != napomenaPremjestenog {
				return false
			}
			ima = true
		}
	}
	return ima
}

// samoPremjesteno javlja da za trenutak t postoji samo trag premještanja na
// drugu letvu (u bazi ili u dosadašnjem popisu), bez brisanja ni ispražnjenja.
func (m *maknutiNiz) samoPremjesteno(t int64) bool {
	if len(m.prazna[t]) > 0 || len(m.obrisana[t]) > 0 {
		return false
	}
	return len(m.premjestena[t]) > 0 || m.uPopisuPremjestenih(t)
}

// imaPremjestenih javlja ima li niz ijedan premješten trenutak u bazi ili u
// dosadašnjem popisu.
func (m *maknutiNiz) imaPremjestenih() bool {
	return len(m.premjestena) > 0 || slices.ContainsFunc(m.popis, func(k arhiva.KvarPrograma) bool {
		return k.Napomena == napomenaPremjestenog
	})
}

// maknuto javlja je li uložena vrijednost trenutka t možda ona koje u bazi
// više nema, i vraća oznake tih očitanja. Kad baza za taj trenutak ima
// pouzdanu vrijednost, dalo ju je drugo očitanje istog izvora, pa vrijedi ona.
// Protok ni tada ne mora vrijediti: uz ispravljen vodostaj ostaje u bazi, a
// iz arhive izlazi (upitIspraznjenih).
func (m *maknutiNiz) maknuto(velicina string, uBazi bool, t int64) (oznake []string, je bool) {
	if oznake, je = m.prazna[t]; je {
		return oznake, !uBazi || velicina == "protok"
	}
	oznake = append(slices.Clone(m.obrisana[t]), m.premjestena[t]...)
	return oznake, !uBazi && (len(oznake) > 0 || m.uPopisu(t))
}

// vrijednostUPopisu javlja je li vrijednost v već u popisu kao obrisana.
func (m *maknutiNiz) vrijednostUPopisu(t int64, v float64) bool {
	return slices.ContainsFunc(m.popis, func(k arhiva.KvarPrograma) bool { return k.Pogada(k.Izvor, time.Unix(t, 0), v) })
}

// maknuta su očitanja živih izvora obrisana iz baze, premještena na drugu
// letvu, ona koja su u bazi, a više nemaju vrijednost ili nisu pouzdana, i
// dosadašnji retci popisa.
func (u *Ulagac) maknuta(stari []arhiva.KvarPrograma) (maknuta, error) {
	m := maknuta{}
	for _, k := range stariObrisani(stari, "") {
		n := m.niz(niz{k.Letva, k.Izvor, k.Velicina})
		n.popis = append(n.popis, k)
	}
	return m, errors.Join(u.dodajObrisana(m), u.dodajIspraznjena(m), u.dodajPremjestena(m))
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

// upitObrisanih su preuzeta očitanja kojima je zadnji trag u knjizi
// brisanje, a u bazi ih nema. Brisanja su rijetka i imaju svoj indeks; bez
// njega upit prolazi sve verzije očitanja. Spaja se s ranijim verzijama istog
// očitanja da se ulovi i stara letva kad je očitanje prije brisanja bilo
// premješteno.
var upitObrisanih = `SELECT DISTINCT v.entity_id, s.code, json_extract(v.payload, '$.origin'), json_extract(v.payload, '$.measured_at'),
		COALESCE(json_extract(p.payload, '$.station_id') <> json_extract(v.payload, '$.station_id'), 0)
	FROM record_versions v INDEXED BY idx_versions_arhivirane
	JOIN record_versions p ON p.entity = 'readings' AND p.entity_id = v.entity_id
	JOIN stations s ON s.id = json_extract(p.payload, '$.station_id')
	WHERE v.entity = 'readings' AND v.archived = 1 AND ` + ledger.UvjetVremena("v.created_at") + ` AND ` + ledger.UvjetVremena("p.created_at") + `
	  AND json_extract(v.payload, '$.source') = ?
		AND json_extract(v.payload, '$.origin') IN (` + mjesta(len(IzvoriUzivo)) + `)
		AND NOT EXISTS (SELECT 1 FROM readings r WHERE r.id = v.entity_id)`

// dodajObrisana doda očitanja obrisana iz baze: bez vodostaja i bez protoka.
// Brisanje starih javnih očitanja iz knjige makne njihove verzije, ali uvijek
// ostavi zadnju verziju svakog računala. Kad je to brisanje jednog računala,
// a očitanje je poslije njega ponovno preuzelo drugo, dobro bi očitanje
// izgledalo kao obrisano. Zato se u zaboravljenom razdoblju trag brisanja ne
// gleda, nego samo ono što je u popisu već bilo.
func (u *Ulagac) dodajObrisana(m maknuta) error {
	zaborav, err := u.zaboravljeno()
	if err != nil {
		return err
	}
	return zaRetke(u.Baza, upitObrisanih, append([]any{models.ReadingSourceImport}, podrijetla()...), func(r *sql.Rows) error {
		var id, letva, podrijetlo, kad string
		var premjesteno bool
		if err := r.Scan(&id, &letva, &podrijetlo, &kad, &premjesteno); err != nil {
			return err
		}
		t, err := time.Parse(time.RFC3339Nano, kad)
		if err != nil {
			return err
		}
		if !premjesteno {
			if _, zaboravljeno := zaborav[[2]string{letva, podrijetlo}].Pocetak(t); zaboravljeno {
				return nil
			}
		}
		dodajMaknutiSat(m, letva, podrijetlo, t, id, premjesteno)
		return nil
	})
}

// dodajMaknutiSat upiše oznaku očitanja u mapu obrisanih ili premještenih za
// vodostaj i protok zadanog niza.
func dodajMaknutiSat(m maknuta, letva, podrijetlo string, t time.Time, id string, premjesteno bool) {
	for _, velicina := range []string{"vodostaj", "protok"} {
		mn := m.niz(niz{letva, IzvoriUzivo[podrijetlo], velicina})
		if premjesteno {
			mn.premjestena[t.Unix()] = append(mn.premjestena[t.Unix()], id)
		} else {
			mn.obrisana[t.Unix()] = append(mn.obrisana[t.Unix()], id)
		}
	}
}

// upitPremjestenih su preuzeta očitanja koja su u bazi na drugoj letvi nego u
// ranijoj verziji u knjizi, pa su premještena s te stare letve. CROSS JOIN
// drži redoslijed: od izmijenjenih očitanja prema njihovim verzijama. Inače
// SQLite zna krenuti od svih verzija u knjizi.
var upitPremjestenih = `SELECT DISTINCT r.id, s.code, r.origin, r.measured_at
	FROM readings r
	CROSS JOIN record_versions v ON v.entity = 'readings' AND v.entity_id = r.id
	CROSS JOIN stations s ON s.id = json_extract(v.payload, '$.station_id')
	WHERE r.source = ? AND r.origin IN (` + mjesta(len(IzvoriUzivo)) + `) AND r.updated_at <> r.created_at
		AND json_extract(v.payload, '$.station_id') <> r.station_id AND ` + ledger.UvjetVremena("v.created_at")

// dodajPremjestena doda preuzeta očitanja premještena na drugu letvu, pod
// starom letvom iz knjige verzija, da izađu iz arhive stare letve.
func (u *Ulagac) dodajPremjestena(m maknuta) error {
	return zaRetke(u.Baza, upitPremjestenih, append([]any{models.ReadingSourceImport}, podrijetla()...), func(r *sql.Rows) error {
		var id, letva, podrijetlo string
		var kad time.Time
		if err := r.Scan(&id, &letva, &podrijetlo, &kad); err != nil {
			return err
		}
		dodajMaknutiSat(m, letva, podrijetlo, kad, id, true)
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
			p := m.niz(niz{o.letva, IzvoriUzivo[o.podrijetlo], velicina}).prazna
			p[o.kad.Unix()] = append(p[o.kad.Unix()], o.id)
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
