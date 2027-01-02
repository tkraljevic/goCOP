package web

import (
	"database/sql"
	"log"
	"math"
	"time"

	gocopdb "gocop/internal/db"
	"gocop/internal/prognoza"
)

// Čitač prognoza za prikaz. Baza prognoza stoji odvojeno od operativne i od
// arhive, pa je i ovdje zasebna veza: prognoza je račun, a ne zapis, i program
// mora raditi i kad je nema.

// CitacPrognoza čita izdane prognoze iz baze prognoza.
type CitacPrognoza struct {
	db *sql.DB
	// Prikovano izdanje (sat od epohe) kad čitač služi ranije izdanje, 0 za
	// zadnje; tuđe prognoze tada sežu do onih koje je izdavač imao u rukama.
	sat    int64
	tudeDo map[string]int64
}

// Na vraća čitač prikovan na izdanje zadanog sata: pregled, izdavač i tuđe
// prognoze čitaju se iz tog izdanja, a ne iz zadnjeg. Dijeli vezu s čitačem
// iz kojeg je nastao, pa se ne zatvara.
func (c *CitacPrognoza) Na(sat int64) *CitacPrognoza {
	if c == nil || c.db == nil {
		return c
	}
	tude, _ := prognoza.TudeIzdanja(c.db, sat)
	return &CitacPrognoza{db: c.db, sat: sat, tudeDo: tude}
}

// izdanje je sat izdanja koje čitač služi: prikovano ili zadnje.
func (c *CitacPrognoza) izdanje() (int64, bool, error) {
	if c.sat != 0 {
		return c.sat, true, nil
	}
	return prognoza.ZadnjeIzdanje(c.db)
}

// doTudih je najkasniji sat izdanja tuđe prognoze koju čitač uzima: uz
// prikovano izdanje ona koju je izdavač tada imao u rukama, a bez zapisa sat
// izdanja; uz zadnje izdanje granice nema.
func (c *CitacPrognoza) doTudih(izvor string) int64 {
	if c.sat == 0 {
		return math.MaxInt64
	}
	if sat, ima := c.tudeDo[izvor]; ima {
		return sat
	}
	return c.sat
}

// IzdanjeDo traži izdanje za sat t: taj sat kad je tada izdano, inače
// najbliže ranije; ok je false bez greške kad do t nema nijednog izdanja.
func (c *CitacPrognoza) IzdanjeDo(t time.Time) (time.Time, bool, error) {
	if c == nil || c.db == nil {
		return time.Time{}, false, nil
	}
	sat, ok, err := prognoza.IzdanjeDo(c.db, t.Unix()/3600)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return satOdEpohe(sat), true, nil
}

// ZadnjeIzdano je sat zadnjeg izdanja u bazi prognoza; bez izdanja vraća
// false bez greške.
func (c *CitacPrognoza) ZadnjeIzdano() (time.Time, bool, error) {
	if c == nil || c.db == nil {
		return time.Time{}, false, nil
	}
	sat, ok, err := prognoza.ZadnjeIzdanje(c.db)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return satOdEpohe(sat), true, nil
}

// PrvoIzdanje je najstarije izdanje u bazi prognoza; bez izdanja vraća false
// bez greške.
func (c *CitacPrognoza) PrvoIzdanje() (time.Time, bool, error) {
	if c == nil || c.db == nil {
		return time.Time{}, false, nil
	}
	sat, ok, err := prognoza.PrvoIzdanje(c.db)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return satOdEpohe(sat), true, nil
}

// PocetciZapisa kaže od kojeg sata baza ima koji dio izdanja; ok je false
// dok izdanja nema. Uz grešku ok može biti true: tada se zna samo sat prvog
// izdanja (Izdane), a za ostale dijelove ne.
func (c *CitacPrognoza) PocetciZapisa() (prognoza.Pocetci, bool, error) {
	if c == nil || c.db == nil {
		return prognoza.Pocetci{}, false, nil
	}
	p, err := prognoza.PocetciZapisa(c.db)
	return p, p.Izdane != 0, err
}

// KisaZapisana javlja je li uz izdanje zadanog sata zapisana kiša po
// međuslivovima.
func (c *CitacPrognoza) KisaZapisana(izdano time.Time) (bool, error) {
	kisa, err := c.KisaIzdanja(izdano)
	return len(kisa) > 0, err
}

// KisaIzdanja je kiša po međuslivovima s kojom je računalo izdanje zadanog
// sata (prognoza.KisaIzdanja): ključ prognoza.OborinaKljuc, dan 0 su 24 sata
// do izdanja, negativni dani pala kiša, pozitivni prognoza. Bez baze prazna.
func (c *CitacPrognoza) KisaIzdanja(izdano time.Time) (map[string]prognoza.DnevniNiz, error) {
	if c == nil || c.db == nil {
		return nil, nil
	}
	return prognoza.KisaIzdanja(c.db, izdano.Unix()/3600)
}

// OpisIzdanja opisuje zadnju verziju izdanja zadanog sata.
func (c *CitacPrognoza) OpisIzdanja(izdano time.Time) (prognoza.OpisIzdanja, bool) {
	if c == nil {
		return prognoza.OpisIzdanja{}, false
	}
	return prognoza.OpisIzdanjaZa(c.db, izdano.Unix()/3600)
}

// OtvoriPrognoze otvara bazu prognoza za čitanje.
func OtvoriPrognoze(put string) (*CitacPrognoza, error) {
	db, err := sql.Open("sqlite", gocopdb.SamoZaCitanje(put)+"&_pragma=busy_timeout(3000)")
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &CitacPrognoza{db: db}, nil
}

func (c *CitacPrognoza) Close() error {
	if c == nil || c.db == nil {
		return nil
	}
	return c.db.Close()
}

// ZaLetvu vraća najnoviju prognozu jedne letve u traženoj veličini. Letva je
// ima u obje ondje gdje postoji krivulja: model radi u jednoj, a krivulja daje
// drugu. Gdje krivulje nema — Vrbovka, Moslavina, Sotin, Mohovo, Osijek —
// postoji samo ona u kojoj se računa.
func (c *CitacPrognoza) ZaLetvu(letva, velicina string) *PrognozaNiza {
	if c == nil || c.db == nil || letva == "" {
		return nil
	}
	var izdano sql.NullInt64
	err := c.db.QueryRow(`SELECT max(izdano) FROM izdane WHERE letva = ? AND velicina = ?`,
		letva, velicina).Scan(&izdano)
	if err != nil || !izdano.Valid {
		return nil
	}
	r, err := c.db.Query(`SELECT ciljni, vrijednost, dolje, gore FROM izdane
		WHERE letva = ? AND velicina = ? AND izdano = ? ORDER BY ciljni`,
		letva, velicina, izdano.Int64)
	if err != nil {
		return nil
	}
	defer r.Close()
	p := &PrognozaNiza{
		Izdano: time.Unix(izdano.Int64*3600, 0).UTC(),
		Udio:   int(math.Round(prognoza.UdioURasponu * 100)),
	}
	for r.Next() {
		var ciljni int64
		var v, dolje, gore float64
		if err := r.Scan(&ciljni, &v, &dolje, &gore); err != nil {
			return nil
		}
		p.Tocke = append(p.Tocke, TockaPrognoze{
			Kad: time.Unix(ciljni*3600, 0).UTC(), Vrijednost: v, Dolje: dolje, Gore: gore,
		})
	}
	if r.Err() != nil || len(p.Tocke) < 2 {
		return nil
	}
	p.Upitno = c.upozorenjaLetve(p.Izdano, letva)
	return p
}

// upozorenjaLetve daje natpis upitnosti za graf letve i zapisuje grešku u
// dnevnik programa ako se upozorenja izdanja ne daju pročitati.
func (c *CitacPrognoza) upozorenjaLetve(izdano time.Time, letva string) string {
	u, _, err := c.Upozorenja(izdano)
	if err != nil {
		log.Printf("prognoza letve %s: upozorenja se ne daju pročitati: %v", letva, err)
		return ""
	}
	return upitnoLetve(u, letva)
}

// DnevnoZa čita dnevnu prognozu istog izdanja kao satna: za svaku letvu dan
// 0 (izmjereno) i 1.–6. dan. Kad dnevni model u tom izdanju nije računao,
// dnevne nema; starija se ne uzima, jer bi uz noviju satnu stajala kao da je
// iz istog izdanja.
func (c *CitacPrognoza) DnevnoZa(izdano time.Time) (map[string][]prognoza.DnevnaIzdana, error) {
	if c == nil || c.db == nil {
		return nil, nil
	}
	return prognoza.DnevneIzdanja(c.db, izdano.Unix()/3600)
}

// PolazistaZa čita vodostaj letava u satu izdanja; bez baze ili izdanja
// prazno, pa se porast broji od dana 0 dnevne prognoze.
func (c *CitacPrognoza) PolazistaZa(izdano time.Time) (map[string]float64, error) {
	if c == nil || c.db == nil || izdano.IsZero() {
		return nil, nil
	}
	return prognoza.PolazistaIzdanja(c.db, izdano.Unix()/3600)
}

// Upozorenja čita upozorenja koja je izdavač zapisao uz izdanje. zapisano
// je false kad ih izdavač nije bilježio (starija inačica); greška znači da se
// upozorenja nisu dala pročitati.
func (c *CitacPrognoza) Upozorenja(izdano time.Time) ([]prognoza.Upozorenje, bool, error) {
	if c == nil || c.db == nil {
		return nil, false, nil
	}
	return prognoza.UpozorenjaIzdanja(c.db, izdano.Unix()/3600)
}

// TudaVrijednost je jedna vrijednost tuđe prognoze.
type TudaVrijednost struct {
	Cm, PlusMin float64
	Izdano      int64 // sat izdanja od epohe
	// Za je obližnja letva za koju je prognoza izdana, u akuzativu, kad je
	// vrijednost preračunata na našu letvu (dodajPreracunate); inače prazno.
	Za string
}

// Tude čita najnovije izdanje tuđe prognoze za svaku letvu, ako nije starije
// od dva dana: letva → ciljni sat → vrijednost. Jutarnje mjerenje koje stoji
// uz izdanje kao sidro ne vraća se — to nije prognoza, pa se ni izdanje koje za
// letvu ima samo sidro ne uzima ispred starijeg s prognozom. Uz ranije izdanje
// novije od onoga što je izdavač tada imao ne uzima se.
func (c *CitacPrognoza) Tude(izvor string, sada time.Time) (map[string]map[int64]TudaVrijednost, error) {
	out := map[string]map[int64]TudaVrijednost{}
	if c == nil || c.db == nil {
		return out, nil
	}
	od := sada.Add(-48*time.Hour).Unix() / 3600
	r, err := c.db.Query(`SELECT t.letva, t.izdano, t.ciljni, t.vrijednost, t.raspon FROM tude t
		JOIN (SELECT letva, max(izdano) AS izdano FROM tude WHERE izvor = ? AND izdano >= ? AND izdano <= ?
			AND ciljni > izdano GROUP BY letva) z ON z.letva = t.letva AND z.izdano = t.izdano
		WHERE t.izvor = ? AND t.ciljni > t.izdano`, izvor, od, c.doTudih(izvor), izvor)
	if err != nil {
		return out, err
	}
	defer r.Close()
	for r.Next() {
		var l string
		var t int64
		var v TudaVrijednost
		if r.Scan(&l, &v.Izdano, &t, &v.Cm, &v.PlusMin) != nil {
			continue
		}
		if out[l] == nil {
			out[l] = map[int64]TudaVrijednost{}
		}
		out[l][t] = v
	}
	return out, r.Err()
}

// SidroTude je vodostaj koji služba uz svoje izdanje navodi kao izmjeren.
type SidroTude struct {
	Cm          float64
	Sat, Izdano int64 // od epohe
}

// SidraTudih su sidra istih izdanja koja vraća Tude, po letvi: zadnja
// vrijednost koja nije poslije sata izdanja. Letva bez nje u njima nije.
func (c *CitacPrognoza) SidraTudih(izvor string, sada time.Time) (map[string]SidroTude, error) {
	out := map[string]SidroTude{}
	if c == nil || c.db == nil {
		return out, nil
	}
	r, err := c.db.Query(`SELECT t.letva, t.izdano, t.ciljni, t.vrijednost FROM tude t
		JOIN (SELECT letva, max(izdano) AS izdano FROM tude WHERE izvor = ?1 AND izdano >= ?2 AND izdano <= ?3
			AND ciljni > izdano GROUP BY letva) z ON z.letva = t.letva AND z.izdano = t.izdano
		WHERE t.izvor = ?1 AND t.ciljni <= t.izdano ORDER BY t.ciljni`, izvor, sada.Add(-48*time.Hour).Unix()/3600, c.doTudih(izvor))
	if err != nil {
		return out, err
	}
	defer r.Close()
	for r.Next() {
		var l string
		var s SidroTude
		if err := r.Scan(&l, &s.Izdano, &s.Sat, &s.Cm); err != nil {
			return out, err
		}
		out[l] = s
	}
	return out, r.Err()
}

// mjerenjaDo je do kojeg se trenutka uz izdanje izdano uzimaju naša mjerenja:
// uz prikovano izdanje do njegova sata, a uz zadnje sva.
func (c *CitacPrognoza) mjerenjaDo(izdano time.Time) time.Time {
	if c.sat == 0 {
		return time.Now()
	}
	return izdano
}

// TudaLetve je zadnje izdanje tuđe prognoze letve izdano od sata od do sata
// do (sati od epohe), istim pravilom kao Tude: sat izdanja i vrijednosti iza
// njega. Bez takvog izdanja vrijednosti su prazne.
func (c *CitacPrognoza) TudaLetve(izvor, letva string, od, do int64) (int64, map[int64]TudaVrijednost, error) {
	if c == nil || c.db == nil {
		return 0, nil, nil
	}
	r, err := c.db.Query(`SELECT t.izdano, t.ciljni, t.vrijednost, t.raspon FROM tude t
		WHERE t.izvor = ?1 AND t.letva = ?2 AND t.ciljni > t.izdano AND t.izdano = (SELECT max(izdano) FROM tude
			WHERE izvor = ?1 AND letva = ?2 AND izdano BETWEEN ?3 AND ?4 AND ciljni > izdano)`, izvor, letva, od, do)
	if err != nil {
		return 0, nil, err
	}
	defer r.Close()
	var izdano int64
	out := map[int64]TudaVrijednost{}
	for r.Next() {
		var t int64
		var v TudaVrijednost
		if r.Scan(&izdano, &t, &v.Cm, &v.PlusMin) == nil {
			v.Izdano = izdano
			out[t] = v
		}
	}
	return izdano, out, r.Err()
}

// Namjesteno vraća namještene pojase satnog lanca i izmjerene promašaje po
// dosegu, po letvi i veličini — ono iz čega stranica „O prognozi” opisuje
// svaku postaju. Kad se pojasi pročitaju, a promašaji ne daju pročitati,
// vraća pojase uz grešku promašaja da se lanac ne izgubi.
func (c *CitacPrognoza) Namjesteno() (map[string][]prognoza.Pojas, map[prognoza.Izvor]map[int]prognoza.Promasaj, error) {
	if c == nil || c.db == nil {
		return nil, nil, nil
	}
	pojasi, err := prognoza.SviPojasi(c.db)
	if err != nil {
		return nil, nil, err
	}
	promasaji, err := prognoza.Promasaji(c.db)
	return pojasi, promasaji, err
}

// ZapisiModela su zapisi modela po letvi (model_letve); nil, nil kad baze
// nema, a greška kad se baza ne da pročitati. Pokvaren redak se izostavlja.
func (c *CitacPrognoza) ZapisiModela() (map[string]prognoza.ZapisLetve, error) {
	if c == nil || c.db == nil {
		return nil, nil
	}
	z, _, err := prognoza.ZapisiLetvi(c.db)
	if err != nil {
		return nil, err
	}
	return z, nil
}

// DnevniNacrti su nacrti dnevnih blokova po letvi; nil, nil kad baze nema, a
// greška kad se baza ne da pročitati.
func (c *CitacPrognoza) DnevniNacrti() (map[string]prognoza.NacrtDnevnog, error) {
	if c == nil || c.db == nil {
		return nil, nil
	}
	n, err := prognoza.DnevniNacrti(c.db)
	if err != nil {
		return nil, err
	}
	return n, nil
}

// PrethodniGlavni je račun koji je letva glavnog lanca imala prije sadašnjeg
// retka u modelu.
func (c *CitacPrognoza) PrethodniGlavni(letva string) (prognoza.ZapisLetve, error) {
	if c == nil || c.db == nil {
		return prognoza.ZapisLetve{}, errBezUrednika
	}
	return prognoza.PrethodniGlavni(c.db, letva)
}

// NacrtiModela su nacrti računa po letvi (model_nacrt); nil, nil kad baze
// nema, a greška kad se baza ne da pročitati.
func (c *CitacPrognoza) NacrtiModela() (map[string]prognoza.NacrtLetve, error) {
	if c == nil || c.db == nil {
		return nil, nil
	}
	n, err := prognoza.Nacrti(c.db)
	if err != nil {
		return nil, err
	}
	return n, nil
}

// Izbor vraća letve koje su u zadanom izdanju računate iz rezerve.
func (c *CitacPrognoza) Izbor(izdano time.Time) (map[string]prognoza.Izbor, error) {
	if c == nil || c.db == nil {
		return nil, nil
	}
	return prognoza.IzborIzdanja(c.db, izdano.Unix()/3600)
}

// Izdanja vraća sve izdane vrijednosti u razdoblju, za izvoz podataka.
func (c *CitacPrognoza) Izdanja(od, do time.Time) ([]prognoza.Izdana, error) {
	if c == nil || c.db == nil {
		return nil, nil
	}
	return prognoza.IzdaneURazdoblju(c.db, od.Unix()/3600, do.Unix()/3600)
}

// Brojke kaže koliko vrijednosti prognoza baza čuva i iz koliko izdanja:
// satni lanac, dnevni model i tuđe prognoze, sadašnje i ranije.
func (c *CitacPrognoza) Brojke() (vrijednosti int64, izdanja int) {
	if c == nil || c.db == nil {
		return 0, 0
	}
	for _, t := range []string{"izdane", "izdane_ranije", "dnevne", "dnevne_ranije", "tude"} {
		var n int64
		if err := c.db.QueryRow(`SELECT count(*) FROM ` + t).Scan(&n); err == nil {
			vrijednosti += n
		}
	}
	if c.db.QueryRow(brojIzdanjaSQL).Scan(&izdanja) != nil {
		// baza bez ključa po letvi i veličini: izbroji izravno
		_ = c.db.QueryRow(`SELECT count(DISTINCT izdano) FROM izdane`).Scan(&izdanja)
	}
	return vrijednosti, izdanja
}

// brojIzdanjaSQL broji različite sate izdanja u tablici izdane. Ključ tablice
// je (letva, velicina, izdano, ciljni), pa count(DISTINCT izdano) prolazi sve
// vrijednosti (milijuni redaka, sekunda i pol). Umjesto toga letve, veličine
// i sati izdanja preskaču se kroz ključ (prognoza.LetveIVelicine i rekurzivni
// min(izdano) > prethodni): po jedan skok za svaki sat izdanja svake letve,
// desetak puta brže.
const brojIzdanjaSQL = prognoza.LetveIVelicine + `,
	sati(letva, velicina, izdano) AS (
		SELECT letva, velicina, (SELECT min(izdano) FROM izdane WHERE letva = velicine.letva AND velicina = velicine.velicina)
			FROM velicine WHERE velicina IS NOT NULL
		UNION ALL
		SELECT letva, velicina, (SELECT min(izdano) FROM izdane
			WHERE letva = sati.letva AND velicina = sati.velicina AND izdano > sati.izdano)
			FROM sati WHERE izdano IS NOT NULL)
	SELECT count(DISTINCT izdano) FROM sati`

// Izdavac vraća čvor koji je izdao zadnje (ili prikovano) izdanje, samo kad
// je ono stiglo razmjenom; izdanje ovog čvora ne treba oznaku.
func (c *CitacPrognoza) Izdavac() string {
	if c == nil || c.db == nil {
		return ""
	}
	cvor, primljeno, err := c.izdavac()
	if err != nil || !primljeno {
		return ""
	}
	if cvor == "" {
		return "drugom računalu"
	}
	return cvor
}

// izdavac čita čvor zadnjeg izdanja ili, uz prikovano, toga izdanja.
func (c *CitacPrognoza) izdavac() (string, bool, error) {
	if c.sat == 0 {
		return prognoza.ZadnjiIzdavac(c.db)
	}
	o, _ := prognoza.OpisIzdanjaZa(c.db, c.sat)
	return o.Cvor, o.Primljeno, nil
}
