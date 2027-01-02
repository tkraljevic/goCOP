package svjeza

import (
	"database/sql"
	"fmt"
	"slices"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Službeni nizovi (arhiva.Sluzbeni) u istoj datoteci stabla drže i živa
// očitanja i uvezene vrijednosti službe koja letvu vodi. Uvezena vrijednost
// vrijedi više od žive, pa je ulaganje ne smije prepisati.

// podrijetloVrijednosti kaže tko je dao vrijednost koja stoji u stablu.
type podrijetloVrijednosti int

const (
	izUvoza   podrijetloVrijednosti = iota // očitanje je nikad nije imalo
	izZivog                                // dalo ju je živo očitanje
	nepoznato                              // knjiga više nema sve verzije očitanja
)

// cuvajSluzbene makne iz nizova za ulaganje vrijednosti službenih nizova za
// trenutke u kojima stablo drži drugu, a nije ju dalo živo očitanje: tada
// ostaje ona iz stabla. Kad se ne zna odakle je, isto ostaje, a niz ide u
// iz.Neprovjereni.
func (u *Ulagac) cuvajSluzbene(sliv, letva string, nizovi map[niz][]arhiva.Redak, ocitanja []ocitanje, kraj time.Time, iz *Ishod) error {
	sluzbeni := slices.DeleteFunc(poredani(nizovi), func(n niz) bool { return !arhiva.Sluzbeni(n.izvor) })
	if len(sluzbeni) == 0 {
		return nil
	}
	oznake := map[satIzvora][]string{}
	for _, o := range ocitanja {
		s := satIzvora{o.izvor, o.kad.Unix()}
		oznake[s] = append(oznake[s], o.id)
	}
	izdvojeni := u.izdvojeniPrije(letva, kraj)
	for _, n := range sluzbeni {
		redci, neprovjereno, err := u.bezSluzbenih(sliv, n, nizovi[n], oznake, izdvojeni.niz(n))
		if err != nil {
			return fmt.Errorf("%s/%s: %w", n.izvor, n.velicina, err)
		}
		if nizovi[n] = redci; len(redci) == 0 {
			delete(nizovi, n)
		}
		if neprovjereno > 0 {
			iz.Neprovjereni = append(iz.Neprovjereni, fmt.Sprintf("%s %s/%s (%d)", letva, n.izvor, n.velicina, neprovjereno))
		}
	}
	return nil
}

// bezSluzbenih su redci službenog niza n koji se smiju upisati u stablo, i
// broj onih koji se ne upisuju jer se ne zna odakle je vrijednost u stablu.
// Knjiga se pita samo za trenutke u kojima se stablo i baza razlikuju.
func (u *Ulagac) bezSluzbenih(sliv string, n niz, redci []arhiva.Redak, oznake map[satIzvora][]string, izdvojeno *maknutiNiz) ([]arhiva.Redak, int, error) {
	stablo, err := u.uStablu(sliv, n)
	if err != nil {
		return nil, 0, err
	}
	var ostaju []arhiva.Redak
	neprovjereno := 0
	for _, r := range redci {
		odakle, err := u.zateceno(n, r, stablo, oznake, izdvojeno)
		if err != nil {
			return nil, 0, err
		}
		switch odakle {
		case izZivog:
			ostaju = append(ostaju, r)
		case nepoznato:
			neprovjereno++
		}
	}
	return ostaju, neprovjereno, nil
}

// zateceno kaže tko je dao vrijednost koju bi redak r zamijenio u stablu.
// Kad stablo za taj trenutak nema vrijednost ili ima istu, nema se što čuvati.
func (u *Ulagac) zateceno(n niz, r arhiva.Redak, stablo map[int64]float64, oznake map[satIzvora][]string, izdvojeno *maknutiNiz) (podrijetloVrijednosti, error) {
	t := r.Vrijeme.Unix()
	v, ima := stablo[t]
	if !ima || !drukcija([]float64{r.Vrijednost}, v) {
		return izZivog, nil
	}
	return u.odakle(n.velicina, t, v, oznake[satIzvora{n.izvor, t}], izdvojeno)
}

// uStablu su vrijednosti koje stablo drži u satnom nizu n, po trenutku.
func (u *Ulagac) uStablu(sliv string, n niz) (map[int64]float64, error) {
	redci, err := arhiva.PostojeciRedci(u.Koren, sliv, n.letva, n.izvor, n.velicina, "satni")
	out := make(map[int64]float64, len(redci))
	for _, r := range redci {
		out[r.Vrijeme.Unix()] = r.Vrijednost
	}
	return out, err
}

// odakle kaže tko je dao vrijednost v koju stablo drži u trenutku t: živo
// očitanje kad stoji u nekoj njegovoj verziji ili tragu ispravka. Kad verzije
// više nisu sve u knjizi (sažimanje), vrijedi popis kvarova programa: on
// izdvaja vrijednosti živih očitanja.
func (u *Ulagac) odakle(velicina string, t int64, v float64, oznake []string, izdvojeno *maknutiNiz) (podrijetloVrijednosti, error) {
	stoji, sve, err := u.uPovijesti(velicina, time.Unix(t, 0).UTC(), v, oznake)
	switch {
	case err != nil:
		return nepoznato, err
	case stoji:
		return izZivog, nil
	case sve:
		return izUvoza, nil
	case izdvojeno.vrijednostUPopisu(t, v):
		return izZivog, nil
	}
	return nepoznato, nil
}

// upitPovijesti su sve vrijednosti koje baza pamti za zadana očitanja:
// verzije u knjizi, tragovi ispravaka i samo očitanje. Zadnji stupac kaže da
// je to prva vrijednost očitanja, jer su mu vrijeme upisa i promjene isti; bez
// nje je knjiga sažeta, pa se ne zna što je očitanje prije imalo.
func upitPovijesti(n int) string {
	return `SELECT COALESCE(s.id, ''), json_extract(v.payload, '$.level_cm'), json_extract(v.payload, '$.sirovo_cm'), json_extract(v.payload, '$.flow_m3s'),
			COALESCE(json_extract(v.payload, '$.flow_method'), ''), COALESCE(json_extract(v.payload, '$.flow_note'), ''),
			json_extract(v.payload, '$.temp_c'), s.umjerenje_odsjecak, s.umjerenje_nagib,
			COALESCE(json_extract(v.payload, '$.updated_at') = json_extract(v.payload, '$.created_at'), 0)
		FROM record_versions v LEFT JOIN stations s ON s.id = json_extract(v.payload, '$.station_id')
		WHERE v.entity = 'readings' AND v.entity_id IN (` + mjesta(n) + `) AND ` + ledger.UvjetVremena("v.created_at") + `
		UNION ALL SELECT COALESCE(s.id, ''), CASE WHEN o.polje = '` + models.PoljeIspravakVodostaja + `' THEN CAST(o.vrijednost AS INTEGER) END, o.sirovo_cm,
			CASE WHEN o.polje = '` + models.PoljeIspravakProtoka + `' THEN o.vrijednost END, '', '', NULL,
			s.umjerenje_odsjecak, s.umjerenje_nagib, 0
		FROM odbacena_ocitanja o LEFT JOIN stations s ON o.letva = 'station:' || s.id
		WHERE o.ocitanje IN (` + mjesta(n) + `)
		UNION ALL SELECT s.id, r.level_cm, r.sirovo_cm, r.flow_m3s, r.flow_method, r.flow_note, r.temp_c,
			s.umjerenje_odsjecak, s.umjerenje_nagib, r.updated_at = r.created_at
		FROM readings r JOIN stations s ON s.id = r.station_id WHERE r.id IN (` + mjesta(n) + `)`
}

// citajPovijest čita sve pohranjene vrijednosti zadanih očitanja iz knjige,
// tragova ispravaka i tablice očitanja, te javlja zna li baza prvu verziju.
func (u *Ulagac) citajPovijest(oznake []string) (redci []redakOcitanja, sve bool, err error) {
	args := make([]any, 0, 3*len(oznake))
	for range 3 {
		for _, id := range oznake {
			args = append(args, id)
		}
	}
	err = zaRetke(u.Baza, upitPovijesti(len(oznake)), args, func(r *sql.Rows) error {
		var o redakOcitanja
		var prva bool
		if err := r.Scan(&o.letvaID, &o.razina, &o.sirovo, &o.protok, &o.metoda, &o.biljeska, &o.temp, &o.odsjecak, &o.nagib, &prva); err != nil {
			return err
		}
		redci = append(redci, o)
		sve = sve || prva
		return nil
	})
	return redci, sve, err
}

// uPovijesti javlja je li neko od zadanih očitanja ikad imalo vrijednost v,
// i zna li baza sve vrijednosti koje su imala.
func (u *Ulagac) uPovijesti(velicina string, kad time.Time, v float64, oznake []string) (stoji, sve bool, err error) {
	redci, sve, err := u.citajPovijest(oznake)
	if err != nil {
		return false, false, err
	}
	umj, err := u.umjerenjaRedaka(redci)
	if err != nil {
		return false, false, err
	}
	for _, o := range redci {
		if dao := o.ocitanje("", umj[o.letvaID].za(kad)).vrijednost(velicina); dao != nil {
			stoji = stoji || !drukcija([]float64{*dao}, v)
		}
	}
	return stoji, sve, nil
}

// satiStabla su vrijednosti nizova letve u stablu od od do do; svaki se niz
// pročita jednom, kad zatreba (niz).
type satiStabla struct {
	u      *Ulagac
	od, do time.Time
	nizovi map[niz]map[int64]float64
}

// niz su vrijednosti niza n u stablu, po trenutku.
func (s satiStabla) niz(n niz) (map[int64]float64, error) {
	if s.nizovi[n] != nil {
		return s.nizovi[n], nil
	}
	v := map[int64]float64{}
	_, err := arhiva.DijeloviNiza(s.u.Koren, arhiva.KvarPrograma{Letva: n.letva, Izvor: n.izvor, Velicina: n.velicina, Od: s.od, Do: &s.do},
		func(t int64, x float64) bool { v[t] = x; return false })
	if err == nil {
		s.nizovi[n] = v
	}
	return v, err
}

// drukcijiVodostaj javlja je li upisani vodostaj očitanja drukčiji od onoga
// u stablu, i u kojem ga nizu stablo drži: ispravljenom, a bez njega u onom s
// uređaja. Kad ga za taj trenutak nema, vodostaj je drukčiji, a izvor prazan.
func (s satiStabla) drukcijiVodostaj(o ocitanje) (bool, string, error) {
	for _, izvor := range []string{arhiva.Ispravljeni(o.izvor), o.izvor} {
		stablo, err := s.niz(niz{o.letva, izvor, "vodostaj"})
		if err != nil {
			return false, "", err
		}
		if v, ima := stablo[o.kad.Unix()]; ima {
			return drukcija([]float64{o.upisaniVodostaj()}, v), izvor, nil
		}
	}
	return true, "", nil
}

// mijenjaVodostaj javlja je li upisani vodostaj očitanja drukčiji od onoga
// po kojem je sat izdvojen: ispravljenog iz stabla, a bez njega onog s
// uređaja. Služba je u stablu mogla zamijeniti vrijednost uređaja svojom, pa
// za njezin niz to kaže raspon retka skoka u popisu.
func (s satiStabla) mijenjaVodostaj(o ocitanje, popis []arhiva.KvarPrograma) (bool, error) {
	drukciji, izvor, err := s.drukcijiVodostaj(o)
	if err != nil || !arhiva.Sluzbeni(o.izvor) || izvor == arhiva.Ispravljeni(o.izvor) {
		return drukciji, err
	}
	return !slices.ContainsFunc(popis, func(k arhiva.KvarPrograma) bool {
		return k.Velicina == "vodostaj" && k.Pogada(o.izvor, o.kad, o.upisaniVodostaj())
	}), nil
}
