package novilanac

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"gocop/internal/models"
)

// Usporedba stare i nove prognoze: za svaki protekli dan sva izdanja koja su ga
// prognozirala, na istim satima i letvama, prema onome što je letva izmjerila.
// Sprema se zbrojeno, pa se poslije može zbrojiti za više dana.

const shemaUsporedbe = `
CREATE TABLE IF NOT EXISTS usporedeni_dani (
	dan         TEXT PRIMARY KEY, -- naš dan
	izdanja     INTEGER NOT NULL, -- izdanja nove prognoze tog dana
	starih      INTEGER NOT NULL, -- izdanja stare
	nepotpunih  INTEGER NOT NULL  -- letava bez cijele nove prognoze, u svim izdanjima
);
CREATE TABLE IF NOT EXISTS usporedba (
	dan           TEXT NOT NULL,
	vrsta         TEXT NOT NULL,    -- satna | dnevna (srednjak 24 sata)
	letva         TEXT NOT NULL,
	unaprijed     INTEGER NOT NULL, -- dan prognoze, od 1
	parova        INTEGER NOT NULL,
	stara         REAL NOT NULL,    -- zbroj promašaja bez predznaka (cm)
	nova          REAL NOT NULL,
	stara_unutar  INTEGER NOT NULL, -- koliko ih je u granicama iz Dopusteno
	nova_unutar   INTEGER NOT NULL,
	pojasa        INTEGER NOT NULL, -- parova u kojima obje prognoze imaju pojas; dnevni ga nemaju
	stara_pojas   INTEGER NOT NULL, -- u koliko je njih izmjereno palo u pojas
	nova_pojas    INTEGER NOT NULL,
	PRIMARY KEY (dan, vrsta, letva, unaprijed)
) WITHOUT ROWID;
`

const (
	satna  = "satna"
	dnevna = "dnevna"
)

// danaUnatrag je koliko se proteklih dana provjerava jesu li uspoređeni, da dan u
// kojem program nije radio ne ostane bez usporedbe.
const danaUnatrag = 7

// najmanjeSatiDana je koliko sati dana mora biti izmjereno da mu se uzme srednjak.
const najmanjeSatiDana = 20

// Dopusteno je najveći prihvatljiv promašaj (cm) za dan prognoze.
func Dopusteno(unaprijed int) float64 {
	switch {
	case unaprijed <= 2:
		return 10
	case unaprijed <= 4:
		return 20
	default:
		return 30
	}
}

// Zbroj su promašaji stare i nove prognoze na istim parovima.
type Zbroj struct {
	Parova                  int
	Stara, Nova             float64 // zbroj promašaja bez predznaka, cm
	StaraUnutar, NovaUnutar int
	Pojasa                  int // parova u kojima obje imaju pojas
	StaraPojas, NovaPojas   int // u koliko je njih izmjereno palo u pojas
}

// prognozirano je jedna prognozirana vrijednost s pojasom, u centimetrima.
type prognozirano struct{ vrijednost, dolje, gore float64 }

func bezPojasa(v float64) prognozirano { return prognozirano{v, math.NaN(), math.NaN()} }

func (p prognozirano) imaPojas() bool { return !math.IsNaN(p.dolje) && !math.IsNaN(p.gore) }

func (z *Zbroj) dodaj(stara, nova prognozirano, mjereno, dopusteno float64) {
	ds, dn := math.Abs(stara.vrijednost-mjereno), math.Abs(nova.vrijednost-mjereno)
	if math.IsNaN(ds) || math.IsNaN(dn) {
		return
	}
	z.Parova++
	z.Stara += ds
	z.Nova += dn
	z.StaraUnutar += jedan(ds <= dopusteno)
	z.NovaUnutar += jedan(dn <= dopusteno)
	if stara.imaPojas() && nova.imaPojas() {
		z.Pojasa++
		z.StaraPojas += jedan(stara.dolje <= mjereno && mjereno <= stara.gore)
		z.NovaPojas += jedan(nova.dolje <= mjereno && mjereno <= nova.gore)
	}
}

func jedan(da bool) int {
	if da {
		return 1
	}
	return 0
}

type kljucUsporedbe struct {
	vrsta, letva string
	unaprijed    int
}

// usporednik čita jedan protekli dan iz obiju baza i iz očitanja.
type usporednik struct {
	proba, prognoze *sql.DB
	citac           Citac
	od, do          int64 // prvi sat dana i prvi sat poslije njega
	mjereno         map[string]map[int64]float64
	zbroj           map[kljucUsporedbe]*Zbroj
}

// usporediProtekle usporedi dane prije današnjeg koji još nisu uspoređeni i svaki
// zapiše u dnevnik programa. Bez baze pravih prognoza nema se s čim usporediti.
func usporediProtekle(ctx context.Context, proba, prognoze *sql.DB, citac Citac, danas time.Time) error {
	if prognoze == nil {
		return nil
	}
	for k := danaUnatrag; k > 0; k-- {
		dan := danas.AddDate(0, 0, -k)
		oznaka := dan.Format(time.DateOnly)
		var gotovo bool
		if err := proba.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM usporedeni_dani WHERE dan = ?)`, oznaka).Scan(&gotovo); err != nil {
			return err
		}
		if gotovo {
			continue
		}
		ima, err := usporediDan(ctx, proba, prognoze, citac, dan)
		if err != nil {
			return err
		}
		if ima {
			if err := uDnevnik(ctx, proba, prognoze, oznaka); err != nil {
				return err
			}
		}
	}
	return nil
}

func uDnevnik(ctx context.Context, proba, prognoze *sql.DB, dan string) error {
	p, err := ProcitajPregled(ctx, proba, prognoze, dan, dan, false)
	for _, redak := range p.Tekst() {
		log.Printf("novi lanac (proba), usporedba za %s: %s", dan, redak)
	}
	return err
}

// usporediDan usporedi zadani dan i spremi ishod umjesto prijašnjeg. Vraća false
// kad za taj dan nema nijednog izdanja nove prognoze.
func usporediDan(ctx context.Context, proba, prognoze *sql.DB, citac Citac, dan time.Time) (bool, error) {
	d := dan.In(models.Zagreb)
	pocetak := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, models.Zagreb)
	u := &usporednik{proba: proba, prognoze: prognoze, citac: citac, od: pocetak.Unix() / 3600, do: pocetak.AddDate(0, 0, 1).Unix() / 3600,
		mjereno: map[string]map[int64]float64{}, zbroj: map[kljucUsporedbe]*Zbroj{}}
	izdanja, err := citajSate(ctx, proba, `SELECT izdano FROM izdanja WHERE izdano >= ? AND izdano < ? ORDER BY izdano`, u.od-6*24, u.do)
	if err != nil || len(izdanja) == 0 {
		return false, err
	}
	for _, izdano := range izdanja {
		if err := u.izdanje(ctx, izdano); err != nil {
			return false, fmt.Errorf("izdanje za %s: %w", naseVrijeme(izdano), err)
		}
	}
	return true, u.spremi(ctx, pocetak.Format(time.DateOnly))
}

func citajSate(ctx context.Context, db *sql.DB, upit string, arg ...any) ([]int64, error) {
	var o []int64
	err := citaj(ctx, db, func(r *sql.Rows) error {
		var sat int64
		err := r.Scan(&sat)
		o = append(o, sat)
		return err
	}, upit, arg...)
	return o, err
}

// citaj redom predaje retke upita.
func citaj(ctx context.Context, db *sql.DB, red func(*sql.Rows) error, upit string, arg ...any) error {
	r, err := db.QueryContext(ctx, upit, arg...)
	if err != nil {
		return err
	}
	defer r.Close()
	for r.Next() {
		if err := red(r); err != nil {
			return err
		}
	}
	return r.Err()
}

// izdanje uspoređuje jedno izdanje na satima ovog dana.
func (u *usporednik) izdanje(ctx context.Context, izdano int64) error {
	nove := map[string][]prognozirano{}
	err := citaj(ctx, u.proba, func(r *sql.Rows) error {
		var letva string
		var v, dolje, gore sql.NullInt64
		err := r.Scan(&letva, &v, &dolje, &gore)
		nove[letva] = append(nove[letva], prognozirano{centimetri(v), centimetri(dolje), centimetri(gore)})
		return err
	}, `SELECT letva, vodostaj_mm, dolje_mm, gore_mm FROM vrijednosti WHERE izdano = ? ORDER BY letva, doseg`, izdano)
	if err != nil {
		return err
	}
	for letva, nova := range nove {
		mjereno, err := u.izmjereno(ctx, letva)
		if err != nil {
			return err
		}
		if err := u.satne(ctx, letva, izdano, nova, mjereno); err != nil {
			return err
		}
		if err := u.dnevne(ctx, letva, izdano, nova, mjereno); err != nil {
			return err
		}
	}
	return nil
}

func centimetri(mm sql.NullInt64) float64 {
	if !mm.Valid {
		return math.NaN()
	}
	return float64(mm.Int64) / 10
}

// uDosegu je prognoza za zadani sat od izdanja, a prazna izvan izračunatih sati.
func uDosegu(nova []prognozirano, doseg int) prognozirano {
	if doseg < 0 || doseg >= len(nova) {
		return bezPojasa(math.NaN())
	}
	return nova[doseg]
}

// izmjereno je vodostaj letve po satima, od dana prije zbog dnevnih srednjaka.
func (u *usporednik) izmjereno(ctx context.Context, letva string) (map[int64]float64, error) {
	if m, ima := u.mjereno[letva]; ima {
		return m, nil
	}
	m, _, err := u.citac.Izmjereno(ctx, letva, time.Unix((u.od-uvodSati)*3600, 0), nil)
	u.mjereno[letva] = m
	return m, err
}

func (u *usporednik) dodaj(vrsta, letva string, unaprijed int, stara, nova prognozirano, mjereno float64) {
	k := kljucUsporedbe{vrsta, letva, unaprijed}
	if u.zbroj[k] == nil {
		u.zbroj[k] = &Zbroj{}
	}
	u.zbroj[k].dodaj(stara, nova, mjereno, Dopusteno(unaprijed))
}

func (u *usporednik) satne(ctx context.Context, letva string, izdano int64, nova []prognozirano, mjereno map[int64]float64) error {
	return citaj(ctx, u.prognoze, func(r *sql.Rows) error {
		var ciljni int64
		var stara prognozirano
		if err := r.Scan(&ciljni, &stara.vrijednost, &stara.dolje, &stara.gore); err != nil {
			return err
		}
		m, ima := mjereno[ciljni]
		if ima {
			doseg := int(ciljni - izdano)
			u.dodaj(satna, letva, (doseg+23)/24, stara, uDosegu(nova, doseg), m)
		}
		return nil
	}, `SELECT ciljni, vrijednost, dolje, gore FROM izdane WHERE letva = ? AND velicina = 'vodostaj' AND izdano = ? AND ciljni >= ? AND ciljni < ?`,
		letva, izdano, max(u.od, izdano+1), u.do)
}

// dnevne uspoređuje srednjake dana. Nova prognoza za njih nema pojas, pa se ni
// stari ne broji.
func (u *usporednik) dnevne(ctx context.Context, letva string, izdano int64, nova []prognozirano, mjereno map[int64]float64) error {
	return citaj(ctx, u.prognoze, func(r *sql.Rows) error {
		var unaprijed int
		var ciljni int64
		var stara float64
		if err := r.Scan(&unaprijed, &ciljni, &stara); err != nil {
			return err
		}
		n := srednjakDana(ciljni, 24, func(sat int64) float64 { return uDosegu(nova, int(sat-izdano)).vrijednost })
		m := srednjakDana(ciljni, najmanjeSatiDana, func(sat int64) float64 {
			if v, ima := mjereno[sat]; ima {
				return v
			}
			return math.NaN()
		})
		u.dodaj(dnevna, letva, unaprijed, bezPojasa(stara), bezPojasa(n), m)
		return nil
	}, `SELECT dan, ciljni, vrijednost FROM dnevne WHERE letva = ? AND izdano = ? AND dan > 0 AND ciljni > ? AND ciljni <= ?`,
		letva, izdano, u.od, u.do)
}

// srednjakDana je srednjak 24 sata koja završavaju u zadanom satu, a NaN kad ih
// je poznato manje od najmanje.
func srednjakDana(zadnji int64, najmanje int, vrijednost func(sat int64) float64) float64 {
	zbroj, n := 0.0, 0
	for sat := zadnji - 23; sat <= zadnji; sat++ {
		if v := vrijednost(sat); !math.IsNaN(v) {
			zbroj += v
			n++
		}
	}
	if n < najmanje {
		return math.NaN()
	}
	return zbroj / float64(n)
}

func (u *usporednik) spremi(ctx context.Context, dan string) error {
	var starih int
	if err := u.prognoze.QueryRowContext(ctx, `SELECT count(DISTINCT izdano) FROM izdanja WHERE izdano >= ? AND izdano < ?`, u.od, u.do).Scan(&starih); err != nil {
		return err
	}
	tx, err := u.proba.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	z := zapis{ctx: ctx, tx: tx}
	z.pisi(`DELETE FROM usporedba WHERE dan = ?`, dan)
	z.pisi(`INSERT OR REPLACE INTO usporedeni_dani SELECT ?, (SELECT count(*) FROM izdanja WHERE izdano >= ? AND izdano < ?), ?,
		(SELECT count(*) FROM letve WHERE razlog <> '' AND izdano >= ? AND izdano < ?)`, dan, u.od, u.do, starih, u.od, u.do)
	for k, v := range u.zbroj {
		if v.Parova > 0 {
			z.pisi(`INSERT INTO usporedba VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, dan, k.vrsta, k.letva, k.unaprijed, v.Parova, v.Stara, v.Nova, v.StaraUnutar, v.NovaUnutar, v.Pojasa, v.StaraPojas, v.NovaPojas)
		}
	}
	if z.err != nil {
		return z.err
	}
	return tx.Commit()
}

// Pregled je usporedba zbrojena za više dana.
type Pregled struct {
	Dana, Izdanja, Starih, Nepotpunih int
	Redci                             []RedPregleda
	Propusti                          Propusti
}

// RedPregleda su promašaji jedne vrste i jednog dana prognoze. Letva je prazna u
// redcima svih letava zajedno.
type RedPregleda struct {
	Vrsta, Letva string
	Unaprijed    int
	Zbroj
}

// ProcitajPregled zbraja usporedbe od prvog do zadnjeg dana (godina-mjesec-dan), za
// sve letve zajedno i, kad se traži, za svaku posebno. Baza prognoza služi da se
// nađu izdanja kojih u probi nema; kad je nije, poznata su samo ona s razlogom.
func ProcitajPregled(ctx context.Context, proba, prognoze *sql.DB, prvi, zadnji string, poLetvama bool) (Pregled, error) {
	var p Pregled
	od, err := time.ParseInLocation(time.DateOnly, prvi, models.Zagreb)
	if err != nil {
		return p, err
	}
	do, err := time.ParseInLocation(time.DateOnly, zadnji, models.Zagreb)
	if err != nil {
		return p, err
	}
	if p.Propusti, err = citajPropuste(ctx, proba, prognoze, od.Unix()/3600, do.AddDate(0, 0, 1).Unix()/3600); err != nil {
		return p, err
	}
	err = proba.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(izdanja), 0), coalesce(sum(starih), 0), coalesce(sum(nepotpunih), 0)
		FROM usporedeni_dani WHERE dan BETWEEN ? AND ?`, prvi, zadnji).Scan(&p.Dana, &p.Izdanja, &p.Starih, &p.Nepotpunih)
	if err != nil {
		return p, err
	}
	stupci := []string{`''`}
	if poLetvama {
		stupci = append(stupci, `letva`)
	}
	for _, letva := range stupci {
		err := citaj(ctx, proba, func(r *sql.Rows) error {
			var x RedPregleda
			err := r.Scan(&x.Letva, &x.Vrsta, &x.Unaprijed, &x.Parova, &x.Stara, &x.Nova, &x.StaraUnutar, &x.NovaUnutar, &x.Pojasa, &x.StaraPojas, &x.NovaPojas)
			p.Redci = append(p.Redci, x)
			return err
		}, `SELECT `+letva+` AS l, vrsta, unaprijed, sum(parova), sum(stara), sum(nova), sum(stara_unutar), sum(nova_unutar),
			sum(pojasa), sum(stara_pojas), sum(nova_pojas)
			FROM usporedba WHERE dan BETWEEN ? AND ? GROUP BY l, vrsta, unaprijed ORDER BY l, vrsta DESC, unaprijed`, prvi, zadnji)
		if err != nil {
			return p, err
		}
	}
	return p, nil
}

// Tekst je pregled za dnevnik programa i naredbu, redak po redak.
func (p Pregled) Tekst() []string {
	if p.Dana == 0 {
		return append([]string{"nema usporedbe ni za jedan dan"}, p.Propusti.Tekst()...)
	}
	o := []string{fmt.Sprintf("dana %d; izdanja nove prognoze %d, stare %d; nepotpunih prognoza letve %d; u pojas treba pasti oko 70 %% izmjerenog", p.Dana, p.Izdanja, p.Starih, p.Nepotpunih)}
	o = append(o, p.Propusti.Tekst()...)
	for _, x := range p.Redci {
		letva := ""
		if x.Letva != "" {
			letva = x.Letva + ", "
		}
		o = append(o, letva+x.tekst())
	}
	return o
}

func (x RedPregleda) tekst() string {
	n := float64(x.Parova)
	s := fmt.Sprintf("%s prognoza, %d. dan: promašaj stare %.1f cm, nove %.1f cm; do %.0f cm stara %s, nova %s", x.Vrsta, x.Unaprijed,
		x.Stara/n, x.Nova/n, Dopusteno(x.Unaprijed), postotak(x.StaraUnutar, x.Parova), postotak(x.NovaUnutar, x.Parova))
	if x.Pojasa > 0 {
		s += fmt.Sprintf("; u pojasu stara %s, nova %s", postotak(x.StaraPojas, x.Pojasa), postotak(x.NovaPojas, x.Pojasa))
	}
	s += fmt.Sprintf(" (usporedbi %d", x.Parova)
	if x.Pojasa > 0 && x.Pojasa < x.Parova {
		s += fmt.Sprintf(", s pojasom %d", x.Pojasa)
	}
	return zarez(s + ")")
}

func postotak(dio, cijelo int) string {
	return fmt.Sprintf("%.0f %%", 100*float64(dio)/float64(cijelo))
}

// zarez zamijeni decimalne točke zarezom; točke iza rednog broja ostaju.
func zarez(s string) string {
	b := []byte(s)
	for i := 1; i+1 < len(b); i++ {
		if b[i] == '.' && znamenka(b[i-1]) && znamenka(b[i+1]) {
			b[i] = ','
		}
	}
	return string(b)
}

func znamenka(b byte) bool { return strings.IndexByte("0123456789", b) >= 0 }
