package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	gocopdb "gocop/internal/db"
	"gocop/internal/models"
)

// Čitanje hidrološke arhive. Arhiva je zasebna datoteka i program u nju ne
// piše — otvara se samo za čitanje, i njezin izostanak nije greška nego
// stanje: čvor koji je nije preuzeo radi bez povijesti.

type ArhivaRepository struct {
	db *sql.DB
	// imaNapomenu javlja podnosi li ova arhiva napomenu uz niz. Starija izdanja
	// je nemaju, a čitanje mora raditi i s njima.
	imaNapomenu bool
	// imaCrtaj javlja zna li ova arhiva da se neka snimka profila ne crta.
	// Starija izdanja to ne znaju i ondje se crtaju sve.
	imaCrtaj bool

	// put je datoteka arhive; prazno kad je čitač nastao bez nje (testovi),
	// pa se ništa ne pamti.
	put string
	// zapamceno drži izračune iz arhive (sati satnog vodostaja, dosezi i
	// sažetak spojenih nizova, pregled niza) dok se datoteka arhive ne
	// promijeni (OtisakDatoteke). Arhiva se mijenja samo ugradnjom paketa ili
	// alatom arhive, a te brojke stranice traže pri svakom otvaranju; s
	// otiskom se ne mogu razići s podacima iz kojih su nastale.
	zapamcenoMu     sync.Mutex
	zapamceno       map[string]any
	zapamcenoOtisak OtisakDatoteke
}

// satniLetve je ishod SatniVodostaj.
type satniLetve struct {
	sati int
	kraj time.Time
}

// zapamti vraća izračun iz arhive pod ključem: zapamćen dok se otisak
// datoteke arhive ne promijeni, inače izračunat iznova. Ne pamti se greška ni
// izračun prekinutog zahtjeva (mogao je ostati nepotpun). Vraćena vrijednost
// je zajednička svim pozivateljima i ne smije se mijenjati.
func zapamti[T any](ctx context.Context, r *ArhivaRepository, kljuc string, izracun func() (T, error)) (T, error) {
	if r.put == "" {
		return izracun()
	}
	otisak := r.otisakArhive()
	r.zapamcenoMu.Lock()
	if r.zapamceno == nil || r.zapamcenoOtisak != otisak {
		r.zapamceno, r.zapamcenoOtisak = map[string]any{}, otisak
	}
	v, ima := r.zapamceno[kljuc]
	r.zapamcenoMu.Unlock()
	if ima {
		return v.(T), nil
	}
	x, err := izracun()
	if err != nil || ctx.Err() != nil {
		return x, err
	}
	r.zapamcenoMu.Lock()
	if r.zapamcenoOtisak == otisak {
		r.zapamceno[kljuc] = x
	}
	r.zapamcenoMu.Unlock()
	return x, nil
}

// OtisakDatoteke su veličina i vrijeme izmjene arhive i njezina dnevnika
// (-wal): svaki upis u arhivu mijenja barem jedno od toga.
type OtisakDatoteke [4]int64

// OtisakArhive je sadašnji otisak datoteke arhive; nula kad čitač nema datoteku.
func (r *ArhivaRepository) OtisakArhive() OtisakDatoteke {
	if r == nil || r.put == "" {
		return OtisakDatoteke{}
	}
	return r.otisakArhive()
}

// otisakArhive je sadašnji otisak datoteke arhive.
func (r *ArhivaRepository) otisakArhive() OtisakDatoteke {
	var o OtisakDatoteke
	for i, dodatak := range []string{"", "-wal"} {
		if fi, err := os.Stat(r.put + dodatak); err == nil {
			o[2*i], o[2*i+1] = fi.Size(), fi.ModTime().UnixNano()
		}
	}
	return o
}

// OpenArhiva otvara arhivu za čitanje. Vraća nil bez greške samo kad datoteke
// nema ili je prazna (0 bajtova, ostane kad se prvo pisanje prekine);
// oštećena, zauzeta ili nečitljiva datoteka vraća grešku, a datoteku ne dira.
func OpenArhiva(path string) (*ArhivaRepository, error) {
	ima, err := postojiArhiva(path)
	if err != nil || !ima {
		return nil, err
	}
	db, err := sql.Open("sqlite", gocopdb.SamoZaCitanje(path)+"&_pragma=busy_timeout(3000)")
	if err != nil {
		return nil, err
	}
	if err := provjeriBazuArhive(db, path); err != nil {
		db.Close()
		return nil, err
	}
	// Arhiva se otvara samo za čitanje, pa se ovdje ne može dopuniti. Starije
	// arhive nemaju napomenu uz niz; čitanje mora raditi i s njima, jer čvor
	// koji je preuzeo staro izdanje ne smije ostati bez povijesti.
	r := &ArhivaRepository{db: db, put: path}
	r.procitajStupceArhive()
	return r, nil
}

func postojiArhiva(path string) (bool, error) {
	fi, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("arhiva %s: %w", path, err)
	}
	if fi.IsDir() {
		return false, fmt.Errorf("arhiva %s je mapa, a ne datoteka", path)
	}
	return fi.Size() > 0, nil
}

func provjeriBazuArhive(db *sql.DB, path string) error {
	if err := db.Ping(); err != nil {
		return fmt.Errorf("otvaranje arhive %s: %w", path, err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM nizovi`).Scan(&n); err != nil {
		return fmt.Errorf("čitanje arhive %s: %w", path, err)
	}
	return nil
}

func (r *ArhivaRepository) procitajStupceArhive() {
	var ima int
	if err := r.db.QueryRow(
		`SELECT count(*) FROM pragma_table_info('nizovi') WHERE name = 'napomena'`).Scan(&ima); err == nil {
		r.imaNapomenu = ima > 0
	}
	if err := r.db.QueryRow(
		`SELECT count(*) FROM pragma_table_info('profili') WHERE name = 'crtaj'`).Scan(&ima); err == nil {
		r.imaCrtaj = ima > 0
	}
}

func (r *ArhivaRepository) Close() error {
	if r == nil || r.db == nil {
		return nil
	}
	return r.db.Close()
}

// Nizovi vraća sve nizove jedne letve, poredane tako da ovjereno dolazi prvo.
func (r *ArhivaRepository) Nizovi(ctx context.Context, letva string) ([]models.HidroNiz, error) {
	if r == nil {
		return nil, nil
	}
	napomena := "'' AS napomena"
	if r.imaNapomenu {
		napomena = "napomena"
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id, sliv, letva, izvor, velicina, vrsta, po_danu,
		od, do_, zapisa, otisak, `+napomena+` FROM nizovi WHERE letva = ?`, letva)
	if err != nil {
		return nil, fmt.Errorf("dohvat nizova arhive: %w", err)
	}
	defer rows.Close()
	var out []models.HidroNiz
	for rows.Next() {
		var n models.HidroNiz
		var poDanu int
		if err := rows.Scan(&n.ID, &n.Sliv, &n.Letva, &n.Izvor, &n.Velicina, &n.Vrsta,
			&poDanu, &n.Od, &n.Do, &n.Zapisa, &n.Otisak, &n.Napomena); err != nil {
			return nil, err
		}
		n.PoDanu = poDanu == 1
		out = append(out, n)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := rangIzvora(out[i].Izvor), rangIzvora(out[j].Izvor); a != b {
			return a < b
		}
		if out[i].Velicina != out[j].Velicina {
			return rangVelicine(out[i].Velicina) < rangVelicine(out[j].Velicina)
		}
		return out[i].Vrsta < out[j].Vrsta
	})
	return out, rows.Err()
}

// rangIzvora je poredak povjerenja: ovjereno prije sirovog, sirovo prije
// preračunatog. Isti poredak kojim se bira kad se izvori ne slažu.
func rangIzvora(i string) int {
	switch {
	case i == "his2000":
		return 0
	case i == "cop":
		return 1
	case i == "letva-dhmz":
		return 2
	case i == "letva-hv":
		return 3
	case i == "vituki", i == "vizugy-ddvizig":
		return 4
	}
	return 9
}

func rangVelicine(v string) int {
	for i, x := range []string{"vodostaj", "protok", "temperatura", "koncentracija", "pronos"} {
		if x == v {
			return i
		}
	}
	return 9
}

// Pregled računa karakteristične vrijednosti niza po godinama. Ništa se ne
// pamti u bazi: brojevi se izvode iz niza pri svakom čitanju, pa se ne mogu
// razići s podacima iz kojih su nastali.
func (r *ArhivaRepository) Pregled(ctx context.Context, nizID int64) (*models.HidroPregled, error) {
	if r == nil {
		return nil, nil
	}
	var p models.HidroPregled
	if err := r.db.QueryRowContext(ctx, `SELECT id, sliv, letva, izvor, velicina, vrsta, po_danu,
		od, do_, zapisa, otisak FROM nizovi WHERE id = ?`, nizID).Scan(&p.Niz.ID, &p.Niz.Sliv,
		&p.Niz.Letva, &p.Niz.Izvor, &p.Niz.Velicina, &p.Niz.Vrsta, new(int),
		&p.Niz.Od, &p.Niz.Do, &p.Niz.Zapisa, &p.Niz.Otisak); err != nil {
		return nil, err
	}
	var err error
	if p.Godine, err = r.godine(ctx, nizID); err != nil {
		return nil, err
	}
	if len(p.Godine) == 0 {
		return &p, nil
	}
	po, err := r.ekstremiPoGodini(ctx, nizID)
	if err != nil {
		return nil, err
	}
	upisiDatumeEkstrema(p.Godine, po)
	sazmiGodine(&p)

	if p.Mjeseci, err = r.mjeseci(ctx, nizID); err != nil {
		return nil, err
	}
	if p.Trajanje, err = r.trajanje(ctx, nizID); err != nil {
		return nil, err
	}
	return &p, nil
}

// godine čita zbir niza po kalendarskoj godini, poredan po godini. Godina je
// po našem vremenu, kao u SpojGodine: Nova godina je uvijek u zimskom
// računanju, pa se vrijeme pomiče za sat. Dnevni zapis u ponoć UTC-a time
// ostaje u istom danu.
func (r *ArhivaRepository) godine(ctx context.Context, nizID int64) ([]models.HidroGodina, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT strftime('%Y', vrijeme + 3600, 'unixepoch') AS g, count(*),
		       min(vrijednost), max(vrijednost), avg(vrijednost), sum(vrijednost)
		FROM ocitanja WHERE niz = ? GROUP BY g ORDER BY g`, nizID)
	if err != nil {
		return nil, fmt.Errorf("karakteristične vrijednosti: %w", err)
	}
	defer rows.Close()
	var out []models.HidroGodina
	for rows.Next() {
		var g models.HidroGodina
		var god string
		if err := rows.Scan(&god, &g.Zapisa, &g.Min, &g.Max, &g.Srednjak, &g.Zbroj); err != nil {
			return nil, err
		}
		fmt.Sscanf(god, "%d", &g.Godina)
		out = append(out, g)
	}
	return out, rows.Err()
}

// ekstremGodine pamti najnižu i najvišu vrijednost godine i dan kad su bile.
type ekstremGodine struct {
	min, max     float64
	minNa, maxNa string
}

// uzmi pomiče ekstrem na vrijednost koja ga dostiže ili prelazi. Jednaka
// vrijednost također pomiče datum, pa izjednačen ekstrem nosi kasniji dan.
func (e *ekstremGodine) uzmi(v float64, kad string) {
	if v <= e.min || e.minNa == "" {
		e.min, e.minNa = v, kad
	}
	if v >= e.max || e.maxNa == "" {
		e.max, e.maxNa = v, kad
	}
}

// ekstremiPoGodini nalazi datume ekstrema svake godine jednim prolazom kroz
// niz. Zbirni upit zna vrijednost ekstrema, ali ne i kad je bio. Godina i
// dan su po našem vremenu, jer je satni zapis pravi trenutak.
func (r *ArhivaRepository) ekstremiPoGodini(ctx context.Context, nizID int64) (map[int]*ekstremGodine, error) {
	dat, err := r.db.QueryContext(ctx, `
		SELECT strftime('%Y', vrijeme + 3600, 'unixepoch') AS g, vrijeme, vrijednost
		FROM ocitanja WHERE niz = ? ORDER BY vrijeme`, nizID)
	if err != nil {
		return nil, err
	}
	defer dat.Close()
	po := map[int]*ekstremGodine{}
	for dat.Next() {
		var god string
		var t int64
		var v float64
		if err := dat.Scan(&god, &t, &v); err != nil {
			return nil, err
		}
		var y int
		fmt.Sscanf(god, "%d", &y)
		e := po[y]
		if e == nil {
			e = &ekstremGodine{min: v, max: v}
			po[y] = e
		}
		e.uzmi(v, danNaseg(t))
	}
	return po, dat.Err()
}

// upisiDatumeEkstrema prepisuje dane ekstrema u godine zbirnog upita.
func upisiDatumeEkstrema(godine []models.HidroGodina, po map[int]*ekstremGodine) {
	for i := range godine {
		if e := po[godine[i].Godina]; e != nil {
			godine[i].MinNa, godine[i].MaxNa = e.minNa, e.maxNa
		}
	}
}

// sazmiGodine izvodi pregled cijelog niza iz godina. Uz izjednačen ekstrem
// ostaje ranija godina, a srednjak je vagan brojem zapisa svake godine.
// Godine moraju postojati.
func sazmiGodine(p *models.HidroPregled) {
	p.Min, p.Max = p.Godine[0].Min, p.Godine[0].Max
	p.MinNa, p.MaxNa = p.Godine[0].MinNa, p.Godine[0].MaxNa
	// gomila je zbroj pronosa; zbraja se uz ostalo, godinu po godinu
	var zbroj, gomila float64
	var n int
	for _, g := range p.Godine {
		if g.Min < p.Min {
			p.Min, p.MinNa = g.Min, g.MinNa
		}
		if g.Max > p.Max {
			p.Max, p.MaxNa = g.Max, g.MaxNa
		}
		zbroj += g.Srednjak * float64(g.Zapisa)
		n += g.Zapisa
		gomila += g.Zbroj
	}
	if n > 0 {
		p.Srednjak = zbroj / float64(n)
	}
	if models.SeZbraja(p.Niz.Velicina) {
		p.ZbrojIma = true
		p.Zbroj = gomila
	}
}

// mjeseci računa godišnji hod: isti mjesec kroz sve godine niza.
func (r *ArhivaRepository) mjeseci(ctx context.Context, nizID int64) ([]models.HidroMjesec, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT strftime('%m', vrijeme, 'unixepoch') AS m, count(*),
		       min(vrijednost), max(vrijednost), avg(vrijednost)
		FROM ocitanja WHERE niz = ? GROUP BY m ORDER BY m`, nizID)
	if err != nil {
		return nil, fmt.Errorf("godišnji hod: %w", err)
	}
	defer rows.Close()
	var out []models.HidroMjesec
	for rows.Next() {
		var m models.HidroMjesec
		var mj string
		if err := rows.Scan(&mj, &m.Zapisa, &m.Min, &m.Max, &m.Srednjak); err != nil {
			return nil, err
		}
		fmt.Sscanf(mj, "%d", &m.Mjesec)
		out = append(out, m)
	}
	return out, rows.Err()
}

// trajanje računa krivulju trajanja: koja je vrijednost dosegnuta ili
// premašena zadani postotak vremena. Ekstremi kažu koliko je najviše bilo,
// trajanje koliko je često bilo — a za obranu je drugo jednako važno.
func (r *ArhivaRepository) trajanje(ctx context.Context, nizID int64) ([]models.TrajanjeTocka, error) {
	postoci := []int{1, 5, 10, 30, 50, 70, 90, 95, 99}
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM ocitanja WHERE niz = ?`, nizID).Scan(&n); err != nil {
		return nil, err
	}
	if n < 100 {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT rn, vrijednost FROM (
			SELECT vrijednost, row_number() OVER (ORDER BY vrijednost DESC) rn
			FROM ocitanja WHERE niz = ?
		) WHERE rn IN (SELECT value FROM json_each(?))`, nizID, redniBrojevi(n, postoci))
	if err != nil {
		return nil, fmt.Errorf("krivulja trajanja: %w", err)
	}
	defer rows.Close()
	poRednom := map[int]float64{}
	for rows.Next() {
		var rn int
		var v float64
		if err := rows.Scan(&rn, &v); err != nil {
			return nil, err
		}
		poRednom[rn] = v
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []models.TrajanjeTocka
	for _, p := range postoci {
		if v, ok := poRednom[redniBroj(n, p)]; ok {
			out = append(out, models.TrajanjeTocka{Postotak: p, Vrijednost: v})
		}
	}
	return out, nil
}

func redniBroj(n, postotak int) int {
	i := n * postotak / 100
	if i < 1 {
		return 1
	}
	if i > n {
		return n
	}
	return i
}

func redniBrojevi(n int, postoci []int) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, p := range postoci {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%d", redniBroj(n, p))
	}
	b.WriteByte(']')
	return b.String()
}

// Profili vraća snimke poprečnog profila korita, najnoviji prvi.
func (r *ArhivaRepository) Profili(ctx context.Context, letva string) ([]models.ProfilKorita, error) {
	if r == nil {
		return nil, nil
	}
	uvjet := ""
	if r.imaCrtaj {
		uvjet = " AND crtaj <> 0"
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id, datum, COALESCE(vodostaj,0), COALESCE(kota_nule,0), COALESCE(pomak_m,0)
		FROM profili WHERE letva = ?`+uvjet+` ORDER BY datum DESC`, letva)
	if err != nil {
		return nil, fmt.Errorf("profili korita: %w", err)
	}
	defer rows.Close()
	var out []models.ProfilKorita
	for rows.Next() {
		var p models.ProfilKorita
		if err := rows.Scan(&p.ID, &p.Datum, &p.Vodostaj, &p.KotaNule, &p.PomakM); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		tocke, err := tockeProfila(ctx, r.db, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Tocke = tocke
	}
	return out, nil
}

// tockeProfila čita točke jednog poprečnog profila redom po stacionaži.
func tockeProfila(ctx context.Context, db *sql.DB, profilID int64) ([]models.TockaProfila, error) {
	t, err := db.QueryContext(ctx, `SELECT stacionaza, visina FROM profil_tocke
		WHERE profil = ? ORDER BY stacionaza`, profilID)
	if err != nil {
		return nil, err
	}
	defer t.Close()
	var out []models.TockaProfila
	for t.Next() {
		var x models.TockaProfila
		if err := t.Scan(&x.Stacionaza, &x.Visina); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, t.Err()
}

// PromjeneKote vraća zabilježena premještanja nule letve, najnovije prvo.
func (r *ArhivaRepository) PromjeneKote(ctx context.Context, letva string) ([]models.PromjenaKote, error) {
	if r == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT letva, datum, pomak_cm, izvor, napomena
		FROM promjene_kote WHERE letva = ? ORDER BY datum DESC`, letva)
	if err != nil {
		return nil, nil // starija arhiva nema tu tablicu
	}
	defer rows.Close()
	var out []models.PromjenaKote
	for rows.Next() {
		var p models.PromjenaKote
		if err := rows.Scan(&p.Letva, &p.Datum, &p.PomakCm, &p.Izvor, &p.Napomena); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Krivulje vraća HQ krivulje letve s njihovim odsječcima, najnovija prva.
func (r *ArhivaRepository) Krivulje(ctx context.Context, letva string) ([]models.HQKrivulja, error) {
	if r == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id, letva, vrijedi_od, vrijedi_do, izvor, napomena
		FROM hq_krivulje WHERE letva = ? ORDER BY vrijedi_od DESC`, letva)
	if err != nil {
		return nil, fmt.Errorf("krivulje protoka: %w", err)
	}
	defer rows.Close()
	var out []models.HQKrivulja
	po := map[int64]int{}
	for rows.Next() {
		var k models.HQKrivulja
		if err := rows.Scan(&k.ID, &k.Letva, &k.VrijediOd, &k.VrijediDo, &k.Izvor, &k.Napomena); err != nil {
			return nil, err
		}
		po[k.ID] = len(out)
		out = append(out, k)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	// Odsječci se dohvaćaju jednim upitom, ne po krivulji: dvanaest krivulja
	// znači dvanaest odlazaka u bazu pri svakom otvaranju stranice.
	od, err := r.db.QueryContext(ctx, `SELECT o.krivulja, o.od_cm, o.do_cm, o.oblik, o.p1, o.p2, o.p3, o.p4
		FROM hq_odsjecci o JOIN hq_krivulje k ON k.id = o.krivulja
		WHERE k.letva = ? ORDER BY o.krivulja, o.od_cm`, letva)
	if err != nil {
		return nil, fmt.Errorf("odsječci krivulja: %w", err)
	}
	defer od.Close()
	for od.Next() {
		var id int64
		var o models.HQOdsjecak
		if err := od.Scan(&id, &o.OdCm, &o.DoCm, &o.Oblik, &o.P1, &o.P2, &o.P3, &o.P4); err != nil {
			return nil, err
		}
		if i, ima := po[id]; ima {
			out[i].Odsjecci = append(out[i].Odsjecci, o)
		}
	}
	return out, od.Err()
}

// Zadnje vraća zadnju vrijednost niza i njezin trenutak.
func (r *ArhivaRepository) Zadnje(ctx context.Context, nizID int64) (float64, time.Time, bool) {
	if r == nil {
		return 0, time.Time{}, false
	}
	var t int64
	var v float64
	err := r.db.QueryRowContext(ctx, `SELECT vrijeme, vrijednost FROM ocitanja
		WHERE niz = ? ORDER BY vrijeme DESC LIMIT 1`, nizID).Scan(&t, &v)
	if err != nil {
		return 0, time.Time{}, false
	}
	return v, time.Unix(t, 0).UTC(), true
}

// Raspon vraća vrijednosti niza u razdoblju, poredane po vremenu.
func (r *ArhivaRepository) Raspon(ctx context.Context, nizID int64, od, do time.Time) ([]models.HidroTocka, error) {
	if r == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT vrijeme, vrijednost FROM ocitanja
		WHERE niz = ? AND vrijeme BETWEEN ? AND ? ORDER BY vrijeme`, nizID, od.Unix(), do.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.HidroTocka
	for rows.Next() {
		var t int64
		var v float64
		if err := rows.Scan(&t, &v); err != nil {
			return nil, err
		}
		out = append(out, models.HidroTocka{Kad: time.Unix(t, 0).UTC(), Vrijednost: v})
	}
	return out, rows.Err()
}

// danNaseg je dan zapisa po našem vremenu. Satni zapis je pravi trenutak, a
// dnevni stoji u ponoć UTC-a, pa mu dan ostaje isti.
func danNaseg(t int64) string {
	return time.Unix(t, 0).In(models.Zagreb).Format("2006-01-02")
}

// SpojDosezi opisuje spojene nizove letve: što pokrivaju i iz čega su
// sastavljeni. Spajanje je odluka programa, pa mora biti vidljivo od čega je
// niz sklopljen — inače je to samo broj bez podrijetla.
func (r *ArhivaRepository) SpojDosezi(ctx context.Context, letva string) ([]models.SpojDoseg, error) {
	if r == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT velicina, korak, count(*), min(vrijeme), max(vrijeme)
		FROM spoj WHERE letva = ? GROUP BY velicina, korak`, letva)
	if err != nil {
		return nil, fmt.Errorf("spojeni nizovi: %w", err)
	}
	defer rows.Close()
	var out []models.SpojDoseg
	for rows.Next() {
		d := models.SpojDoseg{Letva: letva}
		var od, do int64
		if err := rows.Scan(&d.Velicina, &d.Korak, &d.Zapisa, &od, &do); err != nil {
			return nil, err
		}
		d.Od, d.Do = danNaseg(od), danNaseg(do)
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		dijelovi, err := dijeloviSpoja(ctx, r.db, letva, out[i].Velicina, out[i].Korak)
		if err != nil {
			return nil, err
		}
		out[i].Dijelovi = dijelovi
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Velicina != out[b].Velicina {
			return rangVelicine(out[a].Velicina) < rangVelicine(out[b].Velicina)
		}
		return out[a].Korak < out[b].Korak
	})
	return out, nil
}

// dijeloviSpoja čita sažetak pojedinih izvora unutar spojenog niza letve.
func dijeloviSpoja(ctx context.Context, db *sql.DB, letva, velicina, korak string) ([]models.SpojDio, error) {
	dio, err := db.QueryContext(ctx, `
		SELECT izvor, vrsta, count(*), min(vrijeme), max(vrijeme), max(tocnost)
		FROM spoj WHERE letva=? AND velicina=? AND korak=?
		GROUP BY izvor, vrsta ORDER BY min(vrijeme)`, letva, velicina, korak)
	if err != nil {
		return nil, err
	}
	defer dio.Close()
	var out []models.SpojDio
	for dio.Next() {
		var x models.SpojDio
		var od, do int64
		if err := dio.Scan(&x.Izvor, &x.Vrsta, &x.Zapisa, &od, &do, &x.Tocnost); err != nil {
			return nil, err
		}
		x.Od, x.Do = danNaseg(od), danNaseg(do)
		out = append(out, x)
	}
	return out, dio.Err()
}

// SpojZadnje vraća zadnju vrijednost spojenog niza — brzi podatak, s izvorom
// i odstupanjem.
func (r *ArhivaRepository) SpojZadnje(ctx context.Context, letva, velicina, korak string) (*models.SpojenaVrijednost, error) {
	if r == nil {
		return nil, nil
	}
	var v models.SpojenaVrijednost
	var kad int64
	err := r.db.QueryRowContext(ctx, `SELECT vrijeme, vrijednost, izvor, vrsta, tocnost FROM spoj
		WHERE letva=? AND velicina=? AND korak=? ORDER BY vrijeme DESC LIMIT 1`,
		letva, velicina, korak).Scan(&kad, &v.Vrijednost, &v.Izvor, &v.Vrsta, &v.Tocnost)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	v.Kad = time.Unix(kad, 0).UTC()
	return &v, nil
}

// SpojRaspon vraća vrijednosti spojenog niza u razdoblju, novije prvo. Svaka
// nosi izvor i odstupanje, pa se u tablici vidi odakle je koji redak.
// Poredak listanja spojenog niza. Prazno je po vremenu, od najnovijeg —
// tako se niz i čita. Po vrijednosti se traži drugo: koji su dani u godini
// bili najviši, bez listanja dvanaest stranica.
const (
	PoVremenu  = ""
	PoNajvisem = "vrh"
	PoNajnizem = "dno"
)

func poredakSpoja(p string) string {
	switch p {
	case PoNajvisem:
		return "vrijednost DESC, vrijeme DESC"
	case PoNajnizem:
		return "vrijednost ASC, vrijeme DESC"
	default:
		return "vrijeme DESC"
	}
}

func (r *ArhivaRepository) SpojRaspon(ctx context.Context, letva, velicina, korak string,
	od, do time.Time, granica, odmak int, poredak string) ([]models.SpojenaVrijednost, error) {
	if r == nil {
		return nil, nil
	}
	// Satna godina ima 8.760 vrijednosti; niža granica tiho bi odrezala
	// početak godine, jer se čita od najnovije prema starijoj.
	if granica <= 0 || granica > 20000 {
		granica = 400
	}
	if odmak < 0 {
		odmak = 0
	}
	rows, err := r.db.QueryContext(ctx, `SELECT vrijeme, vrijednost, izvor, vrsta, tocnost FROM spoj
		WHERE letva=? AND velicina=? AND korak=? AND vrijeme BETWEEN ? AND ?
		ORDER BY `+poredakSpoja(poredak)+` LIMIT ? OFFSET ?`, letva, velicina, korak, od.Unix(), do.Unix(), granica, odmak)
	if err != nil {
		return nil, fmt.Errorf("spojeni niz: %w", err)
	}
	defer rows.Close()
	var out []models.SpojenaVrijednost
	for rows.Next() {
		var v models.SpojenaVrijednost
		var kad int64
		if err := rows.Scan(&kad, &v.Vrijednost, &v.Izvor, &v.Vrsta, &v.Tocnost); err != nil {
			return nil, err
		}
		v.Kad = time.Unix(kad, 0).UTC()
		out = append(out, v)
	}
	return out, rows.Err()
}

// SpojGodine vraća godine koje spojeni niz pokriva, najnovija prva. Godina je
// po našem vremenu: Nova godina kod nas uvijek pada u zimsko računanje, sat
// prije ponoći po UTC-u, pa se vrijeme prije čitanja godine pomiče za sat.
func (r *ArhivaRepository) SpojGodine(ctx context.Context, letva, velicina, korak string) ([]int, error) {
	if r == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT strftime('%Y', vrijeme + 3600, 'unixepoch')
		FROM spoj WHERE letva=? AND velicina=? AND korak=? ORDER BY 1 DESC`, letva, velicina, korak)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		var y int
		fmt.Sscanf(g, "%d", &y)
		out = append(out, y)
	}
	return out, rows.Err()
}

// Sazetak vraća jedan redak po veličini: razdoblje, srednjak i krajnosti s
// datumima, računato iz spojenog dnevnog niza. To je pregled koji se gleda
// prvi; razrada po godinama dolazi poslije.
func (r *ArhivaRepository) Sazetak(ctx context.Context, letva string) ([]models.SazetakVelicine, error) {
	if r == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT velicina, count(*), date(min(vrijeme),'unixepoch'), date(max(vrijeme),'unixepoch'),
		       avg(vrijednost), min(vrijednost), max(vrijednost), sum(vrijednost)
		FROM spoj WHERE letva = ? AND korak = 'dnevni' GROUP BY velicina`, letva)
	if err != nil {
		return nil, fmt.Errorf("sažetak po veličinama: %w", err)
	}
	defer rows.Close()
	var out []models.SazetakVelicine
	for rows.Next() {
		var s models.SazetakVelicine
		var zbroj float64
		if err := rows.Scan(&s.Velicina, &s.Zapisa, &s.Od, &s.Do, &s.Srednjak,
			&s.Min, &s.Max, &zbroj); err != nil {
			return nil, err
		}
		if models.SeZbraja(s.Velicina) {
			s.ZbrojIma, s.Zbroj = true, zbroj
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// datumi krajnosti, po veličini
	for i := range out {
		_ = r.db.QueryRowContext(ctx, `SELECT date(vrijeme,'unixepoch'), izvor FROM spoj
			WHERE letva=? AND korak='dnevni' AND velicina=? ORDER BY vrijednost DESC, vrijeme LIMIT 1`,
			letva, out[i].Velicina).Scan(&out[i].MaxNa, &out[i].MaxIzvor)
		_ = r.db.QueryRowContext(ctx, `SELECT date(vrijeme,'unixepoch'), izvor FROM spoj
			WHERE letva=? AND korak='dnevni' AND velicina=? ORDER BY vrijednost ASC, vrijeme LIMIT 1`,
			letva, out[i].Velicina).Scan(&out[i].MinNa, &out[i].MinIzvor)
		// Izmjereno, bez preračuna iz susjedne postaje. Krajnji dan bira dnevni
		// niz, jer je on ovjeren, a satni ga potom samo izoštri.
		maxErr := r.db.QueryRowContext(ctx, `SELECT vrijednost, date(vrijeme,'unixepoch'), izvor FROM spoj
			WHERE letva=? AND velicina=? AND korak='dnevni' AND izvor NOT LIKE 'preracun%'
			ORDER BY vrijednost DESC, vrijeme LIMIT 1`,
			letva, out[i].Velicina).Scan(&out[i].MaxMjeren, &out[i].MaxMjerenNa, &out[i].MaxMjerenIzvor)
		minErr := r.db.QueryRowContext(ctx, `SELECT vrijednost, date(vrijeme,'unixepoch'), izvor FROM spoj
			WHERE letva=? AND velicina=? AND korak='dnevni' AND izvor NOT LIKE 'preracun%'
			ORDER BY vrijednost ASC, vrijeme LIMIT 1`,
			letva, out[i].Velicina).Scan(&out[i].MinMjeren, &out[i].MinMjerenNa, &out[i].MinMjerenIzvor)
		out[i].ImaMjerenih = maxErr == nil && minErr == nil
		if out[i].ImaMjerenih {
			r.izostriSatnim(ctx, letva, &out[i])
		}
		if out[i].ImaMjerenih && out[i].Velicina == "vodostaj" {
			out[i].Visi = r.visiVrh(ctx, letva, out[i].Velicina, out[i].MaxMjerenNa, out[i].MaxMjeren)
		}
		r.mjereniIPreracun(ctx, letva, &out[i])
	}
	sort.SliceStable(out, func(a, b int) bool {
		return rangVelicine(out[a].Velicina) < rangVelicine(out[b].Velicina)
	})
	return out, nil
}

// mjereniIPreracun dopuni sažetak razdobljem izmjerenih vrijednosti i
// preračunatim dijelom niza. Izmjereno je isto što i uz izmjerene
// krajnosti: izvor koji ne počinje s „preracun”.
func (r *ArhivaRepository) mjereniIPreracun(ctx context.Context, letva string, s *models.SazetakVelicine) {
	const izmjereno = `SELECT date(min(vrijeme),'unixepoch'), date(max(vrijeme),'unixepoch') FROM spoj
		WHERE letva=? AND korak='dnevni' AND velicina=? AND izvor NOT LIKE 'preracun%' HAVING count(*) > 0`
	_ = r.db.QueryRowContext(ctx, izmjereno, letva, s.Velicina).Scan(&s.MjerenOd, &s.MjerenDo) // bez izmjerenih razdoblje ostaje prazno, kao i bez arhive
	var p models.PreracunVelicine
	if err := r.db.QueryRowContext(ctx, `SELECT date(min(vrijeme),'unixepoch'), date(max(vrijeme),'unixepoch') FROM spoj
		WHERE letva=? AND korak='dnevni' AND velicina=? AND izvor LIKE 'preracun%' HAVING count(*) > 0`,
		letva, s.Velicina).Scan(&p.Od, &p.Do); err != nil {
		return
	}
	krajnost := func(smjer string, v *float64, na, izvor *string) {
		upit := `SELECT vrijednost, date(vrijeme,'unixepoch'), izvor FROM spoj
			WHERE letva=? AND korak='dnevni' AND velicina=? AND izvor LIKE 'preracun%'
			ORDER BY vrijednost ` + smjer + `, vrijeme LIMIT 1`
		_ = r.db.QueryRowContext(ctx, upit, letva, s.Velicina).Scan(v, na, izvor) // preračun postoji (upit gore), pa redak ima; greška čitanja ostavlja nulu kao i drugdje u sažetku
	}
	krajnost("DESC", &p.Max, &p.MaxNa, &p.MaxIzvor)
	krajnost("ASC", &p.Min, &p.MinNa, &p.MinIzvor)
	s.Preracun = &p
}

// najveciPomakVrha je koliko satni vrh smije stršati iznad dnevne vrijednosti
// istoga dana da bi se uzeo ozbiljno. Dnevna je srednjak pa vrh vala zaglađuje
// i satni ga s pravom nadmašuje — ali za desetke centimetara, ne za metre.
const najveciPomakVrha = 100.0

// izostriSatnim zamjenjuje dnevnu krajnost satnom iz istog vala. Dan bira
// dnevni niz, jer satni zna nositi cijele blokove kvara: Dalj 12. siječnja
// 2026. javlja 1616 cm šest sati zaredom, a Dunav ondje nikad nije prešao 950.
// Takav dan u dnevnom nizu ne pobjeđuje, pa ovamo ni ne dolazi.
func (r *ArhivaRepository) izostriSatnim(ctx context.Context, letva string, s *models.SazetakVelicine) {
	uzmi := func(dan string, silazno bool) (float64, string, string, bool) {
		smjer := "ASC"
		if silazno {
			smjer = "DESC"
		}
		var v float64
		var kad int64
		var izvor string
		err := r.db.QueryRowContext(ctx, `SELECT vrijednost, vrijeme, izvor FROM spoj
			WHERE letva=? AND velicina=? AND korak='satni' AND izvor NOT LIKE 'preracun%'
			  AND vrijeme >= CAST(strftime('%s', ?, '-1 day') AS INTEGER)
			  AND vrijeme <  CAST(strftime('%s', ?, '+2 days') AS INTEGER)
			ORDER BY vrijednost `+smjer+`, vrijeme LIMIT 1`,
			letva, s.Velicina, dan, dan).Scan(&v, &kad, &izvor)
		// satni zapis je pravi trenutak, pa je dan njegov dan u našem vremenu
		return v, danNaseg(kad), izvor, err == nil
	}
	if v, na, izvor, ok := uzmi(s.MaxMjerenNa, true); ok &&
		v > s.MaxMjeren && v-s.MaxMjeren <= najveciPomakVrha {
		s.MaxMjeren, s.MaxMjerenNa, s.MaxMjerenIzvor = v, na, izvor
	}
	if v, na, izvor, ok := uzmi(s.MinMjerenNa, false); ok &&
		v < s.MinMjeren && s.MinMjeren-v <= najveciPomakVrha {
		s.MinMjeren, s.MinMjerenNa, s.MinMjerenIzvor = v, na, izvor
	}
}

// Ograde za traženje višeg vrha. Odstupanje se mjeri prema spojenom nizu u
// istom satu: do 15 cm je razilaženje dvaju mjerila na istoj vodi, preko toga
// je kvar. Tri sata su najmanje što se smije zvati kulminacijom — dva sata su
// i DHMZ-ov skok od 13. lipnja 2013., koji susjedni sati ne potvrđuju.
const (
	najveceOdstupanjeVrha = 15.0
	najmanjeSatiVrha      = 3
)

// visiVrh traži kulminaciju koju izvorni niz drži iznad spojenoga. Vraća nil
// kad je nema — a to je uobičajeno: spojeni niz je u pravilu najbolje što
// letva ima, i samo na vrhu vala zna zaostati za pojedinačnom dojavom.
//
// Gleda se samo val koji drži rekord, u prozoru od dan prije do dan poslije.
// Ondje pitanje i ima smisla: koliko je zapravo doseglo ono što je najviše
// doseglo. Pretraga cijele povijesti trajala bi pola sekunde po učitavanju
// kartice, jer nad vrijednostima nema kazala — a našla bi razilaženja koja
// rekord ionako ne dodiruju. Niz kvarova (izvor s nastavkom -kvar) ne
// gleda se: u njemu su vrijednosti mjernog uređaja u kvaru. Ne gleda se ni
// sat u kojem spoj drži vodostaj ispravljen po ručnom očitanju: ondje viša
// vrijednost uređaja nije vrh, nego odstupanje.
func (r *ArhivaRepository) visiVrh(ctx context.Context, letva, velicina, dan string, iznad float64) *models.VisiVrh {
	rows, err := r.db.QueryContext(ctx, `
		SELECT n.izvor, o.vrijeme, o.vrijednost
		FROM ocitanja o
		  JOIN nizovi n ON n.id = o.niz
		  JOIN spoj s ON s.letva = n.letva AND s.velicina = n.velicina
		               AND s.korak = 'satni' AND s.vrijeme = o.vrijeme
		WHERE n.letva = ? AND n.velicina = ? AND n.vrsta = 'satni'
		  AND n.izvor NOT LIKE 'preracun%' AND n.izvor NOT LIKE '%-kvar'
		  AND s.izvor NOT LIKE '%-ispravljeno'
		  AND o.vrijeme >= CAST(strftime('%s', ?, '-1 day') AS INTEGER)
		  AND o.vrijeme <  CAST(strftime('%s', ?, '+2 days') AS INTEGER)
		  AND o.vrijednost > ?
		  AND o.vrijednost - s.vrijednost > 0
		  AND o.vrijednost - s.vrijednost <= ?
		ORDER BY n.izvor, o.vrijeme`, letva, velicina, dan, dan, iznad, najveceOdstupanjeVrha)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var najbolji *models.VisiVrh
	var izvor string
	var prethodni int64
	var vrh float64
	var vrhKad int64
	var sati int
	zatvori := func() {
		if sati >= najmanjeSatiVrha && (najbolji == nil || vrh > najbolji.Vrijednost) {
			najbolji = &models.VisiVrh{Vrijednost: vrh, Izvor: izvor, Sati: sati,
				Kad: time.Unix(vrhKad, 0).In(models.Zagreb).Format("2006-01-02 15:04")}
		}
		sati = 0
	}
	for rows.Next() {
		var iz string
		var kad int64
		var v float64
		if err := rows.Scan(&iz, &kad, &v); err != nil {
			return nil
		}
		if sati == 0 || iz != izvor || kad != prethodni+3600 {
			zatvori()
			izvor, vrh, vrhKad, sati = iz, v, kad, 0
		}
		if v > vrh {
			vrh, vrhKad = v, kad
		}
		prethodni = kad
		sati++
	}
	zatvori()
	if err := rows.Err(); err != nil {
		return nil
	}
	return najbolji
}

// RedoviIzvora vraća red povjerenja po izvoru, za prikaz skupine. Arhiva bez
// popisa izvora vraća prazno i tada sve pada u operativno — to je starije
// izdanje, a ne greška.
func (r *ArhivaRepository) RedoviIzvora(ctx context.Context) map[string]int {
	out := map[string]int{}
	if r == nil || r.db == nil {
		return out
	}
	rows, err := r.db.QueryContext(ctx, `SELECT naziv, red FROM izvori`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		var red int
		if err := rows.Scan(&n, &red); err == nil {
			out[n] = red
		}
	}
	if rows.Err() != nil {
		return map[string]int{}
	}
	return out
}

// SpojBroj vraća koliko vrijednosti spojeni niz ima u razdoblju — za listanje,
// da se ne mora dohvatiti cijela godina da bi se znalo koliko je ima.
func (r *ArhivaRepository) SpojBroj(ctx context.Context, letva, velicina, korak string, od, do time.Time) (int, error) {
	if r == nil {
		return 0, nil
	}
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT count(*) FROM spoj
		WHERE letva=? AND velicina=? AND korak=? AND vrijeme BETWEEN ? AND ?`,
		letva, velicina, korak, od.Unix(), do.Unix()).Scan(&n)
	return n, err
}

// SpojSredina vraća medijan i srednjak dnevnih vrijednosti u razdoblju i
// koliko ih je bilo. Uzdužni profil medijanom mjeri uobičajenu vodu letve, a
// srednjak (srednji vodostaj, SV) crta uz nju: rijetki veliki valovi srednjak
// dižu iznad vode kakva obično jest, pa je medijan bolja nula.
func (r *ArhivaRepository) SpojSredina(ctx context.Context, letva, velicina string, od, do time.Time) (medijan, srednjak float64, n int, err error) {
	if r == nil {
		return 0, 0, 0, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT vrijednost FROM spoj
		WHERE letva=? AND velicina=? AND korak='dnevni' AND vrijeme >= ? AND vrijeme < ?`,
		letva, velicina, od.Unix(), do.Unix())
	if err != nil {
		return 0, 0, 0, err
	}
	defer rows.Close()
	var v []float64
	zbroj := 0.0
	for rows.Next() {
		var x float64
		if err := rows.Scan(&x); err != nil {
			return 0, 0, 0, err
		}
		v = append(v, x)
		zbroj += x
	}
	if err := rows.Err(); err != nil || len(v) == 0 {
		return 0, 0, 0, err
	}
	sort.Float64s(v)
	medijan = v[len(v)/2]
	if len(v)%2 == 0 {
		medijan = (v[len(v)/2-1] + medijan) / 2
	}
	return medijan, zbroj / float64(len(v)), len(v), nil
}

// SpojNajbolji vraća cijeli niz jedne veličine, uzlazno, u najboljoj
// razlučivosti koju letva ima: satnoj ondje gdje satnih mjerenja ima, dnevnoj
// prije i poslije njih. Služi izračunima koji gledaju cijelu povijest — valove
// obrane, trajanja stanja — pa se ne reže na stranice.
//
// Dva koraka se ne miješaju unutar istog razdoblja: gdje postoji satni niz,
// dnevni srednjak istog dana bio bi druga vrijednost istoga trenutka i lomio
// bi prijelaze pragova.
func (r *ArhivaRepository) SpojNajbolji(ctx context.Context, letva, velicina string) ([]models.HidroTocka, error) {
	if r == nil {
		return nil, nil
	}
	var odSat, doSat sql.NullInt64
	if err := r.db.QueryRowContext(ctx, `SELECT MIN(vrijeme), MAX(vrijeme) FROM spoj
		WHERE letva=? AND velicina=? AND korak='satni'`, letva, velicina).Scan(&odSat, &doSat); err != nil {
		return nil, fmt.Errorf("doseg satnog niza: %w", err)
	}
	// Bez satnog niza ostaje sam dnevni; granice se namjeste tako da nijedan
	// dnevni zapis ne ispadne.
	od, do := int64(1), int64(0)
	if odSat.Valid && doSat.Valid {
		od, do = odSat.Int64, doSat.Int64
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT vrijeme, vrijednost FROM spoj
		 WHERE letva=? AND velicina=? AND (korak='satni' OR (korak='dnevni' AND (vrijeme < ? OR vrijeme > ?)))
		 ORDER BY vrijeme`, letva, velicina, od, do)
	if err != nil {
		return nil, fmt.Errorf("cijeli spojeni niz: %w", err)
	}
	defer rows.Close()
	var out []models.HidroTocka
	for rows.Next() {
		var kad int64
		var v float64
		if err := rows.Scan(&kad, &v); err != nil {
			return nil, err
		}
		out = append(out, models.HidroTocka{Kad: time.Unix(kad, 0).UTC(), Vrijednost: v})
	}
	return out, rows.Err()
}

// SpojOtisak vraća broj zapisa i vrijeme zadnjega, bez čitanja samog niza.
// Služi provjeri je li zapamćen izračun još valjan: čitanje Batininog niza
// traje desetinku sekunde, a ovaj upit milisekundu.
func (r *ArhivaRepository) SpojOtisak(ctx context.Context, letva, velicina string) (int, time.Time) {
	if r == nil {
		return 0, time.Time{}
	}
	var n int
	var zadnje sql.NullInt64
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*), MAX(vrijeme) FROM spoj
		WHERE letva=? AND velicina=?`, letva, velicina).Scan(&n, &zadnje); err != nil {
		return 0, time.Time{}
	}
	if !zadnje.Valid {
		return n, time.Time{}
	}
	return n, time.Unix(zadnje.Int64, 0).UTC()
}

// SatniVodostaj vraća koliko sati ima spojeni satni vodostaj letve i kad je
// zadnji. Iz njega model prognoze uči, pa stranica „Model prognoze” po tome
// kaže što letvi fali. Sat s više očitanja broji se jednom. Ishod se pamti
// dok se datoteka arhive ne promijeni.
func (r *ArhivaRepository) SatniVodostaj(ctx context.Context, letva string) (int, time.Time) {
	if r == nil {
		return 0, time.Time{}
	}
	s, err := zapamti(ctx, r, "satni|"+letva, func() (satniLetve, error) { return r.izbrojiSatni(ctx, letva) })
	if err != nil {
		return 0, time.Time{} // greška (prekinut zahtjev) se ne pamti
	}
	return s.sati, s.kraj
}

// izbrojiSatni broji sate satnog vodostaja letve. COUNT(DISTINCT vrijeme /
// 3600) slaže privremeno stablo od svih zapisa (stotine tisuća po letvi), pa
// se broji drukčije, istim ishodom: svaki zapis na puni sat je svoj sat (u
// satu je jedini takav), a od ostalih se broje samo sati u kojima zapisa na
// puni sat nema. Takvih je zapisa malo, pa ih je jeftino složiti.
func (r *ArhivaRepository) izbrojiSatni(ctx context.Context, letva string) (satniLetve, error) {
	var s satniLetve
	var zadnje sql.NullInt64
	err := r.db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM spoj WHERE letva = ?1 AND velicina = 'vodostaj' AND korak = 'satni' AND vrijeme % 3600 = 0)
		+ (SELECT count(DISTINCT vrijeme / 3600) FROM spoj s
			WHERE s.letva = ?1 AND s.velicina = 'vodostaj' AND s.korak = 'satni' AND s.vrijeme % 3600 <> 0
			AND NOT EXISTS (SELECT 1 FROM spoj p WHERE p.letva = ?1 AND p.velicina = 'vodostaj' AND p.korak = 'satni'
				AND p.vrijeme = s.vrijeme / 3600 * 3600)),
		(SELECT max(vrijeme) FROM spoj WHERE letva = ?1 AND velicina = 'vodostaj' AND korak = 'satni')`, letva).Scan(&s.sati, &zadnje)
	if err != nil {
		if ctx.Err() != nil {
			return satniLetve{}, err
		}
		return satniLetve{}, nil // arhiva bez spoja: nema sati
	}
	if !zadnje.Valid {
		return satniLetve{}, nil
	}
	s.kraj = time.Unix(zadnje.Int64, 0).UTC()
	return s, nil
}

// StanjeLetve je kratak opis onoga što arhiva o letvi već drži: koliko
// nizova i zapisa, i koje razdoblje. Pregled paketa ga pokazuje prije
// ugradnje, a što bi ugradnja obrisala računa arhiva.StoOdlazi. Vraća
// (nil, nil) kad arhive nema ili letva nema nijednog niza, a grešku kad se
// arhiva ne da pročitati.
func (r *ArhivaRepository) StanjeLetve(ctx context.Context, letva string) (*models.StanjeLetve, error) {
	if r == nil || letva == "" {
		return nil, nil
	}
	var s models.StanjeLetve
	err := r.db.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(zapisa),0),
		coalesce(min(nullif(od,'')),''), coalesce(max(nullif(do_,'')),'')
		FROM nizovi WHERE letva = ?`, letva).Scan(&s.Nizova, &s.Zapisa, &s.Od, &s.Do)
	if err != nil {
		return nil, fmt.Errorf("stanje letve %s u arhivi: %w", letva, err)
	}
	if s.Nizova == 0 {
		return nil, nil
	}
	return &s, nil
}

// RedNizova je zbroj nizova arhive jedne veličine, vrste i izvora.
type RedNizova struct {
	Velicina, Vrsta, Izvor string
	Letvi                  int
	Zapisa                 int64
	Od                     string // najraniji dan
}

// ArhivaBrojke je koliko arhiva nosi, za brojke na naslovnoj.
type ArhivaBrojke struct {
	Redovi []RedNizova
	Letve  []string // letve s vodostajem, protokom ili kotom
	// PravihKisomjera je broj različitih postaja s izmjerenom oborinom.
	// Ista postaja može imati satni i dnevni niz (DHMZ Varaždin), a druga
	// samo jedan od njih, pa se ne smije brojati po nizu.
	PravihKisomjera int
	Profili         int64
	ProfilTocke     int64
	HQ              int64
	NajstarijiOd    string
	NajstarijaLetva string
}

// Brojke zbraja nizove iz popisa nizova, koji broj zapisa već nosi: brojanje
// samih vrijednosti u arhivi od deset gigabajta trajalo bi minutama.
func (r *ArhivaRepository) Brojke(ctx context.Context) (*ArhivaBrojke, error) {
	if r == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT velicina, vrsta, izvor, count(DISTINCT letva), sum(zapisa), min(od)
		FROM nizovi GROUP BY velicina, vrsta, izvor`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	b := &ArhivaBrojke{}
	for rows.Next() {
		var red RedNizova
		if err := rows.Scan(&red.Velicina, &red.Vrsta, &red.Izvor, &red.Letvi, &red.Zapisa, &red.Od); err != nil {
			return nil, err
		}
		b.Redovi = append(b.Redovi, red)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if b.Letve, err = letveIzArhive(ctx, r.db); err != nil {
		return nil, err
	}
	_ = r.db.QueryRowContext(ctx, `SELECT count(DISTINCT letva) FROM nizovi
		WHERE velicina = 'oborina' AND izvor LIKE 'kisomjer-%'`).Scan(&b.PravihKisomjera)
	_ = r.db.QueryRowContext(ctx, `SELECT count(*) FROM profili`).Scan(&b.Profili)
	_ = r.db.QueryRowContext(ctx, `SELECT count(*) FROM profil_tocke`).Scan(&b.ProfilTocke)
	_ = r.db.QueryRowContext(ctx, `SELECT count(*) FROM hq_krivulje`).Scan(&b.HQ)
	_ = r.db.QueryRowContext(ctx, `SELECT od, letva FROM nizovi WHERE velicina = 'vodostaj' AND od <> ''
		ORDER BY od LIMIT 1`).Scan(&b.NajstarijiOd, &b.NajstarijaLetva)
	return b, nil
}

// DesetljeceZapisa je koliko zapisa arhiva ima iz jednog desetljeća, odvojeno
// hidrologija (vodostaj, protok, temperatura vode…) i meteorologija (oborina,
// snijeg, temperatura zraka).
type DesetljeceZapisa struct {
	Desetljece    int   `json:"d"`
	Hidrologija   int64 `json:"h"`
	Meteorologija int64 `json:"m"`
}

// meteoVelicine su veličine koje nisu voda nego vrijeme nad slivom.
var meteoVelicine = map[string]bool{"oborina": true, "snijeg": true, "temperatura-zraka": true, "visina-snijega": true, "snijeg-na-tlu": true}

// letveIzArhive vraća šifre svih letava koje u arhivi imaju vodostaj, protok ili kotu.
func letveIzArhive(ctx context.Context, db *sql.DB) ([]string, error) {
	lr, err := db.QueryContext(ctx, `SELECT DISTINCT letva FROM nizovi WHERE velicina IN ('vodostaj','protok','kota')`)
	if err != nil {
		return nil, err
	}
	defer lr.Close()
	var out []string
	for lr.Next() {
		var l string
		if lr.Scan(&l) == nil {
			out = append(out, l)
		}
	}
	return out, lr.Err()
}

// velicineNizova vraća veličinu svakog niza po njegovom identifikatoru.
func velicineNizova(ctx context.Context, db *sql.DB) (map[int64]string, error) {
	velicina := map[int64]string{}
	nr, err := db.QueryContext(ctx, `SELECT id, velicina FROM nizovi`)
	if err != nil {
		return nil, err
	}
	defer nr.Close()
	for nr.Next() {
		var id int64
		var v string
		if nr.Scan(&id, &v) == nil {
			velicina[id] = v
		}
	}
	return velicina, nr.Err()
}

// PoDesetljecima broji sve zapise arhive po desetljeću. Prolazi kroz svaki
// zapis — na arhivi od deset gigabajta to traje oko minute — pa ga se zove
// rijetko i u pozadini.
func (r *ArhivaRepository) PoDesetljecima(ctx context.Context) ([]DesetljeceZapisa, error) {
	if r == nil {
		return nil, nil
	}
	velicina, err := velicineNizova(ctx, r.db)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT niz, CAST(strftime('%Y', vrijeme, 'unixepoch') AS INTEGER) / 10 * 10 AS d, count(*)
		FROM ocitanja GROUP BY niz, d`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	po := map[int]*DesetljeceZapisa{}
	for rows.Next() {
		var niz int64
		var d int
		var n int64
		if err := rows.Scan(&niz, &d, &n); err != nil {
			return nil, err
		}
		z := po[d]
		if z == nil {
			z = &DesetljeceZapisa{Desetljece: d}
			po[d] = z
		}
		if meteoVelicine[velicina[niz]] {
			z.Meteorologija += n
		} else {
			z.Hidrologija += n
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]DesetljeceZapisa, 0, len(po))
	for _, z := range po {
		out = append(out, *z)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Desetljece < out[j].Desetljece })
	return out, nil
}

// NajviseIzmjereno vraća najviši vodostaj letve u arhivi i kad je bio.
// Preračun iz susjedne letve nije mjerenje i ne ulazi.
func (r *ArhivaRepository) NajviseIzmjereno(ctx context.Context, letva string) (float64, time.Time, bool) {
	if r == nil {
		return 0, time.Time{}, false
	}
	var v float64
	var t int64
	err := r.db.QueryRowContext(ctx, `SELECT vrijednost, vrijeme FROM spoj
		WHERE letva = ? AND velicina = 'vodostaj' AND izvor NOT LIKE 'preracun-%'
		ORDER BY vrijednost DESC LIMIT 1`, letva).Scan(&v, &t)
	if err != nil {
		return 0, time.Time{}, false
	}
	return v, time.Unix(t, 0).UTC(), true
}

// GodinaVodostaja su vodostaji letve u jednoj godini: srednjak dnevnih
// vrijednosti te najniži i najviši vodostaj. Najniži i najviši uzimaju se iz
// satnih vrijednosti gdje ih ima, a iz dnevnih ondje gdje satnih nema — pa
// su u starim godinama dnevni, blaži od pravog vrha vala.
type GodinaVodostaja struct {
	Godina        int
	Srednjak      float64
	Min, Max      float64
	Dana          int  // dana s dnevnom vrijednosti
	ImaSatnih     bool // najniži i najviši barem djelom iz satnih vrijednosti
	ImaVrijednost bool
	// Preracunata: više od pola dana godine nije izmjereno na letvi nego
	// preračunato sa susjedne (Batina do 1960. iz Mohácsa). Takva godina nije
	// mjerenje i ne smije nositi rekord.
	Preracunata bool
	// IzSusjedne: godina je preračunata s letve toliko bliske da se broji kao
	// izmjerena (Batina 1960.–2001. iz Bezdana, 740 m, ±5 cm) — ulazi u
	// karakteristične vrijednosti i rekorde, ali se na listu razlikuje.
	IzSusjedne bool
}

// PreracunKaoMjerenje su preračuni s letve na istom mjestu, dovoljno točni
// da se broje kao mjerenje: Bezdan je 740 m od Batine, na drugoj obali.
var PreracunKaoMjerenje = map[string]bool{"preracun-bezdan": true}

// GodisnjiVodostaji vraća po godinama srednjak, najniži i najviši vodostaj
// letve iz spojenog niza, od najstarije godine. Godina je po našem vremenu,
// kao u SpojGodine: Nova godina je uvijek u zimskom računanju, pa se vrijeme
// pomiče za sat, a dnevni zapis u ponoć UTC-a ostaje u istom danu.
func (r *ArhivaRepository) GodisnjiVodostaji(ctx context.Context, letva string) ([]GodinaVodostaja, error) {
	return r.GodisnjeVrijednosti(ctx, letva, "vodostaj")
}

// GodisnjeVrijednosti je isto za zadanu veličinu: vodostaj ili protok.
func (r *ArhivaRepository) GodisnjeVrijednosti(ctx context.Context, letva, velicina string) ([]GodinaVodostaja, error) {
	if r == nil {
		return nil, nil
	}
	po := map[int]*GodinaVodostaja{}
	kaoMjerenje := make([]string, 0, len(PreracunKaoMjerenje))
	for izvor := range PreracunKaoMjerenje {
		kaoMjerenje = append(kaoMjerenje, "'"+strings.ReplaceAll(izvor, "'", "''")+"'")
	}
	sort.Strings(kaoMjerenje)
	u := strings.Join(kaoMjerenje, ",")
	citaj := func(korak string, fn func(g *GodinaVodostaja, sr, mn, mx float64, n, preracunato, susjedno int)) error {
		rows, err := r.db.QueryContext(ctx, `SELECT CAST(strftime('%Y', vrijeme + 3600, 'unixepoch') AS INTEGER) AS g,
			avg(vrijednost), min(vrijednost), max(vrijednost), count(*),
			sum(izvor LIKE 'preracun-%' AND izvor NOT IN (`+u+`)), sum(izvor IN (`+u+`))
			FROM spoj WHERE letva = ? AND velicina = ? AND korak = ? GROUP BY g`, letva, velicina, korak)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var god, n, preracunato, susjedno int
			var sr, mn, mx float64
			if err := rows.Scan(&god, &sr, &mn, &mx, &n, &preracunato, &susjedno); err != nil {
				return err
			}
			g := po[god]
			if g == nil {
				g = &GodinaVodostaja{Godina: god}
				po[god] = g
			}
			fn(g, sr, mn, mx, n, preracunato, susjedno)
		}
		return rows.Err()
	}
	if err := citaj("dnevni", func(g *GodinaVodostaja, sr, mn, mx float64, n, preracunato, susjedno int) {
		g.Srednjak, g.Min, g.Max, g.Dana, g.ImaVrijednost = sr, mn, mx, n, true
		g.Preracunata = 2*preracunato > n
		g.IzSusjedne = !g.Preracunata && 2*susjedno > n
	}); err != nil {
		return nil, err
	}
	if err := citaj("satni", func(g *GodinaVodostaja, _, mn, mx float64, _, _, _ int) {
		if !g.ImaVrijednost {
			g.Min, g.Max = mn, mx
		}
		g.Min, g.Max = min(g.Min, mn), max(g.Max, mx)
		g.ImaSatnih = true
	}); err != nil {
		return nil, err
	}
	out := make([]GodinaVodostaja, 0, len(po))
	for _, g := range po {
		if g.ImaVrijednost {
			out = append(out, *g)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Godina < out[j].Godina })
	return out, nil
}

// Zapamćeni izračuni za stranice letve: pregled niza, dosezi i sažetak
// spojenih nizova prolaze sve zapise letve (Batina: sekunde), a ne mijenjaju
// se dok se ne promijeni arhiva. Pamte se do promjene datoteke arhive
// (zapamti); vraćena vrijednost je zajednička i ne smije se mijenjati.

// PregledZapamcen je Pregled niza, zapamćen dok se arhiva ne promijeni.
func (r *ArhivaRepository) PregledZapamcen(ctx context.Context, nizID int64) (*models.HidroPregled, error) {
	if r == nil {
		return nil, nil
	}
	return zapamti(ctx, r, fmt.Sprintf("pregled|%d", nizID), func() (*models.HidroPregled, error) { return r.Pregled(ctx, nizID) })
}

// SpojDoseziZapamceni su SpojDosezi letve, zapamćeni dok se arhiva ne
// promijeni.
func (r *ArhivaRepository) SpojDoseziZapamceni(ctx context.Context, letva string) ([]models.SpojDoseg, error) {
	if r == nil {
		return nil, nil
	}
	return zapamti(ctx, r, "dosezi|"+letva, func() ([]models.SpojDoseg, error) { return r.SpojDosezi(ctx, letva) })
}

// SazetakZapamcen je Sazetak letve, zapamćen dok se arhiva ne promijeni.
func (r *ArhivaRepository) SazetakZapamcen(ctx context.Context, letva string) ([]models.SazetakVelicine, error) {
	if r == nil {
		return nil, nil
	}
	return zapamti(ctx, r, "sazetak|"+letva, func() ([]models.SazetakVelicine, error) { return r.Sazetak(ctx, letva) })
}

// SrednjiProtokZapamcen je višegodišnji srednji protok letve iz vlastitih
// dnevnih protoka spojenog niza, bez preračuna sa susjedne letve i bez
// kvarova (models.SrednjiProtokIz), zapamćen dok se arhiva ne promijeni.
func (r *ArhivaRepository) SrednjiProtokZapamcen(ctx context.Context, letva string) (models.SrednjiProtok, error) {
	if r == nil {
		return models.SrednjiProtok{}, nil
	}
	return zapamti(ctx, r, "srednji-protok|"+letva, func() (models.SrednjiProtok, error) {
		dani, err := r.vlastitiDnevniProtoci(ctx, letva)
		return models.SrednjiProtokIz(dani), err
	})
}

// vlastitiDnevniProtoci su dnevni protoci letve izmjereni na njoj
func (r *ArhivaRepository) vlastitiDnevniProtoci(ctx context.Context, letva string) ([]models.DnevniProtok, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT vrijeme, vrijednost FROM spoj
		WHERE letva=? AND velicina='protok' AND korak='dnevni'
		  AND izvor NOT LIKE 'preracun%' AND izvor NOT LIKE '%-kvar'`, letva)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.DnevniProtok
	for rows.Next() {
		var kad int64
		var q float64
		if err := rows.Scan(&kad, &q); err != nil {
			return nil, err
		}
		out = append(out, models.DnevniProtok{Dan: time.Unix(kad, 0).UTC(), M3s: q})
	}
	return out, rows.Err()
}
