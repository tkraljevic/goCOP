package analiza

import (
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// pocetakIzdanih je prvi dan zapisanih živih izdanja satnog lanca, kao u
// izvozu za rad o modelu.
var pocetakIzdanih = time.Date(2026, 9, 26, 0, 0, 0, 0, time.UTC)

// trenutak je sat računala; sat snimke baze prognoza je njegov puni sat.
var trenutak = time.Now

// datotekePrognoza su datoteke iz snimke baze prognoza; paket bez prognoza
// ih nema.
func datotekePrognoza(s *slaganje) []datoteka {
	if s.pq == nil {
		return nil
	}
	return []datoteka{
		{"izdane.csv.gz", glavaIzdanih, s.izdane},
		{"dnevne_izdane.csv", glavaDnevnihIzdanih, s.dnevneIzdane},
		{"kisa_izdanja.csv", glavaKiseIzdanja, s.kisaIzdanja},
		{"promasaji.csv", glavaPromasaja, s.promasaji},
		{"model_lanac.csv", glavaModelaLanca, s.modelLanca},
	}
}

// izmjereno je satni niz letve na puni sat, kako ga čita model, bez
// očitanja koja pogađa popis kvarova. Zadnji je zadnji sat niza: poslije
// njega nema izmjerenog, pa ni premošćivanja. Uz to drži sate kakve je model
// imao u satu izdanja, dok za kvar još nije znao: za svaki sat sekundu
// očitanja koje mu pravilo modela daje među svim očitanjima
// (prognoza.KadSata), i sekunde očitanja u kvaru.
type izmjereno struct {
	kljuc  kljucNiza
	sati   map[int64]float64
	niz    prognoza.Niz
	zadnji int64
	kad    map[int64]int64 // sat → sekunda očitanja koje mu daje model
	redom  []int64         // isti sati, poredani
	lose   map[int64]bool  // sekunde očitanja u kvaru
}

// upitIzmjerenog je satni niz od zadane sekunde nadalje, kao upitSatnog.
const upitIzmjerenog = `SELECT vrijeme, vrijednost, izvor, tocnost FROM spoj
	WHERE letva = ? AND velicina = ? AND korak = 'satni' AND vrijeme >= ? ORDER BY vrijeme`

// upitNajranijegCilja je najraniji ciljni sat dnevnih izdanja u paketu.
const upitNajranijegCilja = `SELECT MIN(ciljni) FROM dnevne
	WHERE izdano < ? AND izdano IN (SELECT izdano FROM izdanja)`

// pocetakIzmjerenog je prva sekunda izmjerenog koja treba prognozama u
// paketu: 24 sata prije najranijeg ciljnog sata, i još rupa koju srednjak
// 24 sata smije premostiti (prognoza.NajveciRazmak), da prvi prozor dobije
// očitanje prije sebe, rupa koju model puni iz susjeda, s njihovim zastojem
// (rubRekonstrukcije), i pola sata koje pravilo sata seže unatrag. Satni
// lanac ide od pocetakIzdanih. Starija povijest letve ostaje u arhivi i ne
// drži se u memoriji.
func (s *slaganje) pocetakIzmjerenog() (int64, error) {
	if s.izmjerenoOd != nil {
		return *s.izmjerenoOd, nil
	}
	var najraniji sql.NullInt64
	if err := s.pq.QueryRowContext(s.ctx, upitNajranijegCilja, s.satSnimke).Scan(&najraniji); err != nil {
		return 0, fmt.Errorf("najraniji ciljni sat: %w", err)
	}
	sat := pocetakIzdanih.Unix() / 3600
	if najraniji.Valid {
		sat = min(sat, najraniji.Int64)
	}
	od := (sat-24-prognoza.NajveciRazmak-rubRekonstrukcije())*3600 - 1800
	s.izmjerenoOd = &od
	return od, nil
}

// ocitanjaIzmjerenog su sva očitanja satnog niza od pocetakIzmjerenog i
// sekunde onih koja pogađa popis kvarova.
func (s *slaganje) ocitanjaIzmjerenog(letva, vel string) (sva map[int64]float64, lose map[int64]bool, err error) {
	od, err := s.pocetakIzmjerenog()
	if err != nil {
		return nil, nil, err
	}
	sva, lose = map[int64]float64{}, map[int64]bool{}
	return sva, lose, s.redovi(upitIzmjerenog, func(r *sql.Rows) error {
		var t int64
		var v, toc float64
		var izvor string
		err := r.Scan(&t, &v, &izvor, &toc)
		sva[t] = v
		if err == nil && s.satUKvaru(letva, vel, izvor, t, v) {
			lose[t] = true
		}
		return err
	}, letva, vel, od)
}

// izmjereniNiz čita satni niz iz snimke arhive, jednom za svaku letvu: dan 0
// letve gleda i nizove druge obale, susjeda i izvora.
func (s *slaganje) izmjereniNiz(letva, vel string) (*izmjereno, error) {
	k := kljucNiza{letva, vel}
	if m, ima := s.izmjereni[k]; ima {
		return m, nil
	}
	sva, lose, err := s.ocitanjaIzmjerenog(letva, vel)
	if err != nil {
		return nil, fmt.Errorf("izmjereno %s %s: %w", letva, vel, err)
	}
	dobra := maps.Clone(sva)
	maps.DeleteFunc(dobra, func(t int64, _ float64) bool { return lose[t] })
	m := &izmjereno{kljuc: k, sati: prognoza.SatiOcitanja(dobra), kad: prognoza.KadSata(sva), lose: lose}
	m.redom = slices.Sorted(maps.Keys(m.kad))
	m.niz = prognoza.NoviNiz(m.sati)
	if n := len(m.niz.Sati); n > 0 {
		m.zadnji = m.niz.Sati[n-1]
	}
	if s.izmjereni == nil {
		s.izmjereni = map[kljucNiza]*izmjereno{}
	}
	s.izmjereni[k] = m
	return m, nil
}

// srednjak24h je srednjak 24 sata koji završavaju u satu cilj, s
// premošćenim rupama, kad ih ima barem 18. Prozor koji siječe kraj niza
// ostaje prazan: srednjak samo dijela dana bio bi pristran.
func (m *izmjereno) srednjak24h(cilj int64) string {
	var zbroj float64
	k := 0
	for t := cilj - 23; t <= cilj; t++ {
		if v, ima := m.niz.U(t); ima {
			zbroj += v
			k++
		}
	}
	if k < 18 || cilj > m.zadnji {
		return ""
	}
	return broj(zbroj / float64(k))
}

func (s *slaganje) redoviPrognoza(upit string, fn func(*sql.Rows) error, args ...any) error {
	return s.redoviIz(s.pq, upit, fn, args...)
}

var glavaIzdanih = []string{"izdano_utc", "letva", "velicina", "ciljni_utc", "doseg_h", "prognoza", "dolje", "gore",
	"model", "izmjereno", "iz_krivulje", "izvan", "inacica", "prenesena"}

// upitIzdanih: izdane satne prognoze satnog lanca, uz vrijeme namještanja
// lanca iz zadnje verzije izdanja i inačicu računa letve. Kao i u ostalim
// upitima izdanja, ide samo izdanje sa zapisom izdanja, izdano prije sata
// snimke: izdanje tog sata možda još nastaje.
const upitIzdanih = `WITH z AS (SELECT izdano, model FROM izdanja i
		WHERE verzija = (SELECT max(verzija) FROM izdanja j WHERE j.izdano = i.izdano))
	SELECT d.letva, d.velicina, d.izdano, d.ciljni, d.vrijednost, d.dolje, d.gore, COALESCE(z.model, ''),
		COALESCE(d.racunata, 0), COALESCE(d.izvan, 0), COALESCE(b.inacica, 0)
	FROM izdane d
	JOIN z ON z.izdano = d.izdano
	LEFT JOIN izbor b ON b.izdano = d.izdano AND b.letva = d.letva
	WHERE d.model = ? AND d.izdano >= ? AND d.izdano < ? AND d.ciljni > d.izdano
	ORDER BY d.letva, d.velicina, d.izdano, d.ciljni`

func (s *slaganje) izdane(p *pisac) error {
	prenesena := map[string]bool{}
	for _, l := range prognoza.PreneseneLetve {
		prenesena[l.Letva] = true
	}
	return s.redoviPrognoza(upitIzdanih, func(r *sql.Rows) error { return s.izdana(p, r, prenesena) },
		prognoza.ModelLanac, pocetakIzdanih.Unix()/3600, s.satSnimke)
}

func (s *slaganje) izdana(p *pisac, r *sql.Rows, prenesena map[string]bool) error {
	var l, vel, model string
	var izd, cilj int64
	var v float64
	var dolje, gore sql.NullFloat64
	var rac, izvan, inac int
	if err := r.Scan(&l, &vel, &izd, &cilj, &v, &dolje, &gore, &model, &rac, &izvan, &inac); err != nil {
		return err
	}
	m, err := s.izmjereniNiz(l, vel)
	if err != nil {
		return err
	}
	izm := ""
	if x, ima := m.sati[cilj]; ima {
		izm = broj(x)
	}
	p.red(utc(izd*3600), l, vel, utc(cilj*3600), strconv.FormatInt(cilj-izd, 10), broj(v), nbroj(dolje), nbroj(gore),
		rfcUUTC(model), izm, logicki(rac != 0), logicki(izvan != 0), strconv.Itoa(inac), logicki(prenesena[l]))
	return nil
}

var glavaDnevnihIzdanih = []string{"izdano_utc", "letva", "dan", "ciljni_utc", "prognoza", "dolje", "gore", "model",
	"izmjereno_24h", "protok", "protok_dolje", "protok_gore"}

const upitDnevnihIzdanih = `SELECT letva, izdano, dan, ciljni, vrijednost, dolje, gore, COALESCE(model, ''),
		protok, protok_dolje, protok_gore
	FROM dnevne WHERE izdano < ? AND izdano IN (SELECT izdano FROM izdanja)
	ORDER BY letva, izdano, dan`

func (s *slaganje) dnevneIzdane(p *pisac) error {
	return s.redoviPrognoza(upitDnevnihIzdanih, func(r *sql.Rows) error { return s.dnevnaIzdana(p, r) }, s.satSnimke)
}

func (s *slaganje) dnevnaIzdana(p *pisac, r *sql.Rows) error {
	var l, model string
	var izd, cilj int64
	var dan int
	var v float64
	var dolje, gore, q, qd, qg sql.NullFloat64
	if err := r.Scan(&l, &izd, &dan, &cilj, &v, &dolje, &gore, &model, &q, &qd, &qg); err != nil {
		return err
	}
	m, err := s.izmjereniNiz(l, "vodostaj")
	if err != nil {
		return err
	}
	izm, protok := []string{broj(v), nbroj(dolje), nbroj(gore)}, []string{nbroj(q), nbroj(qd), nbroj(qg)}
	kvar, err := s.brisiDanNula(l, izd, dan, cilj)
	if err != nil {
		return err
	}
	if kvar {
		izm, protok = make([]string, 3), make([]string, 3)
	}
	p.red(slices.Concat([]string{utc(izd * 3600), l, strconv.Itoa(dan), utc(cilj * 3600)}, izm,
		[]string{model, m.srednjak24h(cilj)}, protok)...)
	return nil
}

// brisiDanNula javlja treba li izbrisati izmjereni dan izdanja, uz prvu
// grešku čitanja nizova pri provjeri.
func (s *slaganje) brisiDanNula(letva string, izdano int64, dan int, cilj int64) (bool, error) {
	kvar := dan == 0 && s.danNulaUKvaru(letva, izdano, cilj)
	return kvar, s.greskaMjerenog
}

var glavaKiseIzdanja = []string{"izdano_utc", "sliv", "dan", "mm"}

// upitKiseIzdanja: kiša koju je izdanje koristilo, iz zadnje verzije izdanja.
const upitKiseIzdanja = `SELECT k.izdano, k.sliv, k.dan, k.mm FROM kisa_izdanja k
	JOIN (SELECT izdano, max(verzija) v FROM izdanja GROUP BY izdano) m ON m.izdano = k.izdano AND m.v = k.verzija
	WHERE k.izdano < ?
	ORDER BY k.izdano, k.sliv, k.dan`

func (s *slaganje) kisaIzdanja(p *pisac) error {
	if err := s.oznaciKvaroveKise(); err != nil {
		return err
	}
	return s.redoviPrognoza(upitKiseIzdanja, func(r *sql.Rows) error { return s.redakKise(p, r) }, s.satSnimke)
}

// redakKise piše kišu sliva i dana izdanja, praznu kad je kvar dira.
func (s *slaganje) redakKise(p *pisac, r *sql.Rows) error {
	var izd int64
	var sliv string
	var dan int
	var mm sql.NullFloat64
	if err := r.Scan(&izd, &sliv, &dan, &mm); err != nil {
		return err
	}
	sliv, vrijednost := strings.TrimPrefix(sliv, prognoza.OborinaKljuc("")), nbroj(mm)
	if s.kisaUKvaru(sliv, izd, dan) {
		vrijednost = ""
	}
	p.red(utc(izd*3600), sliv, strconv.Itoa(dan), vrijednost)
	return nil
}

// kisaUKvaru javlja dira li kvar koje točke ili kišomjera sliva palu kišu
// dana izdanja, kao u prognozi (OborineOkoSada): dan 0 je 24 sata do sata
// izdanja, s njim, negativni su dani prije njega, a pozitivni su prognoza,
// koju popis kvarova ne dira. Sat kiše stoji na kraju svog sata, pa dan
// traje od kraj−24 h (bez njega) do kraja. Dan kiše nema premošćenih sati.
func (s *slaganje) kisaUKvaru(sliv string, izdano int64, dan int) bool {
	if dan > 0 {
		return false
	}
	kraj := izdano + 24*int64(dan)
	return slices.ContainsFunc(s.slivoviKise[sliv], func(kod string) bool { return s.danKiseUKvaru(kod, kraj) })
}

// danKiseUKvaru javlja dira li kvar kišu točke ili kišomjera kod u 24 sata
// koji završavaju u satu kraj.
func (s *slaganje) danKiseUKvaru(kod string, kraj int64) bool {
	k := kljucNiza{kod, "oborina"}
	return s.sijeceNiz(k, (kraj-24)*3600+1, kraj*3600) || s.satiUKvaru(k, kraj-23, kraj)
}

// oznaciKvaroveKise bilježi sate u kvaru svih točaka i kišomjera iz kojih je
// kiša izdanja mogla pasti.
func (s *slaganje) oznaciKvaroveKise() error {
	kisomjer := map[string]bool{}
	for _, k := range s.u.Tocke {
		kisomjer[k.Code] = k.Vrsta == models.KisomjerStvarni
	}
	for _, kod := range sifreKise(s.slivoviKise) {
		oznaci := s.oznaciSateUKvaru
		if kisomjer[kod] {
			oznaci = func(kod, _ string) error { return s.oznaciKisomjer(kod) }
		}
		if err := oznaci(kod, "oborina"); err != nil {
			return fmt.Errorf("kvar kiše %s: %w", kod, err)
		}
	}
	return nil
}

// sifreKise su sve šifre iz slivova kiše, svaka jednom, poredane.
func sifreKise(slivovi map[string][]string) []string {
	var out []string
	for _, sifre := range slivovi {
		out = append(out, sifre...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// slivoviKise su šifre iz kojih je mogla pasti kiša po slivu kiše izdanja.
// Registar ne pamti koje su točke u izdanju bile aktivne i s težinom, pa
// kvar gleda sve točke međusliva: bolje izbrisati više nego propustiti. Kiša
// jednog kišomjera je njegova, ili međusliva u kojem stoji kad kišomjer nema
// mjerenja (KisomjeriKise, dodajKisomjere).
func slivoviKise(registar []models.Kisomjer) map[string][]string {
	out := map[string][]string{}
	for _, k := range registar {
		if tockaMedjusliva(k) {
			out[k.Sliv] = append(out[k.Sliv], k.Code)
		}
	}
	for _, k := range registar {
		if k.Vrsta == models.KisomjerStvarni {
			out[prognoza.KisaKisomjera(k.Code)] = append([]string{k.Code}, out[k.Sliv]...)
		}
	}
	return out
}

// tockaMedjusliva javlja je li točka registra točka kiše nekog međusliva.
func tockaMedjusliva(k models.Kisomjer) bool {
	return k.Sliv != "" && k.Vrsta != models.KisomjerStvarni
}

var glavaPromasaja = []string{"letva", "velicina", "doseg_h", "pomak", "rasap", "postojanost", "slucaja", "mjereno"}

// upitPromasaja: ishod provjere unatrag po letvi i dosegu.
const upitPromasaja = `SELECT letva, velicina, doseg_h, pomak, rasap, postojanost, slucaja, COALESCE(mjereno, '')
	FROM promasaji ORDER BY letva, velicina, doseg_h`

func (s *slaganje) promasaji(p *pisac) error {
	return s.redoviPrognoza(upitPromasaja, func(r *sql.Rows) error {
		var l, vel, mjereno string
		var doseg, slucaja int
		var pomak, rasap, postojanost sql.NullFloat64
		// zapise koje ovdje ne bi pročitao već je odbio model (UlogeSaZapisima)
		err := r.Scan(&l, &vel, &doseg, &pomak, &rasap, &postojanost, &slucaja, &mjereno)
		if err == nil {
			p.red(l, vel, strconv.Itoa(doseg), nbroj(pomak), nbroj(rasap), nbroj(postojanost), strconv.Itoa(slucaja), mjereno)
		}
		return err
	})
}

var glavaModelaLanca = []string{"letva", "inacica", "pojas_od", "pojas_do", "uzvodna", "pomak_h", "sirina_h", "nagib",
	"odsjecak", "rasap", "velicina", "redni", "uz_velicina", "r", "sati", "nepovezan", "namjesteno_utc"}

// upitModelaLanca: naučeni satni lanac, pojas po pojas s ulazima.
const upitModelaLanca = `SELECT p.letva, p.inacica, p.pojas_od, p.pojas_do, u.uzvodna, u.pomak_h, u.sirina_h, u.nagib,
		p.odsjecak, p.rasap, p.velicina, u.redni, u.uz_velicina, p.r, p.sati, p.nepovezan, p.namjesteno
	FROM pojasi p JOIN ulazi u USING (letva, velicina, inacica, pojas_od)
	ORDER BY p.letva, p.velicina, p.inacica, p.pojas_od, u.redni`

func (s *slaganje) modelLanca(p *pisac) error {
	return s.redoviPrognoza(upitModelaLanca, func(r *sql.Rows) error {
		var l, uzvodna, vel, uzVel, namjesteno string
		var inacica, redni, sati, nepovezan int
		var od, do, pomak, sirina, nagib, odsjecak, rasap, rr sql.NullFloat64
		if err := r.Scan(&l, &inacica, &od, &do, &uzvodna, &pomak, &sirina, &nagib, &odsjecak, &rasap, &vel, &redni,
			&uzVel, &rr, &sati, &nepovezan, &namjesteno); err != nil {
			return err
		}
		p.red(l, strconv.Itoa(inacica), nbroj(od), nbroj(do), uzvodna, nbroj(pomak), nbroj(sirina), nbroj(nagib),
			nbroj(odsjecak), nbroj(rasap), vel, strconv.Itoa(redni), uzVel, nbroj(rr), strconv.Itoa(sati),
			logicki(nepovezan != 0), rfcUUTC(namjesteno))
		return nil
	})
}
