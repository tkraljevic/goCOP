package pomocnik

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"

	"gocop/internal/db"
)

// Vrste zapisa u znanju: ugrađena sjemenka (ide s programom), sjemenka
// administratora čvora i odlomak Pomoći
const (
	VrstaUgradjena     = "ugradjena"
	VrstaAdministrator = "administrator"
	VrstaPomoc         = "pomoc"
)

// najviseZnakovaPogotka: duži tekst pogotka (dugo poglavlje Pomoći) se reže
const najviseZnakovaPogotka = 6000

// Znanje je baza sjemenke.db uz gocop.db (kao prognoze.db i oborine.db):
// ugrađene sjemenke, sjemenke administratora čvora, odlomci Pomoći i
// kazalo za pretragu (FTS5) nad svima. Ne putuje razmjenom: svaki čvor ima
// isti program, a sjemenke administratora su pravila njegova čvora.
type Znanje struct {
	db *sql.DB
}

// shemaZnanja; kazalo se uvijek slaže iznova iz sjemenki i odlomaka
var shemaZnanja = []string{
	`CREATE TABLE IF NOT EXISTS sjemenke (
		vrsta TEXT NOT NULL CHECK (vrsta IN ('ugradjena', 'administrator')),
		ime TEXT NOT NULL,
		naslov TEXT NOT NULL,
		alati TEXT NOT NULL DEFAULT '',
		kada TEXT NOT NULL DEFAULT '',
		tekst TEXT NOT NULL,
		izdanje TEXT NOT NULL DEFAULT '',
		upisano DATETIME NOT NULL,
		PRIMARY KEY (vrsta, ime)
	)`,
	`CREATE TABLE IF NOT EXISTS odlomci_pomoci (
		id INTEGER PRIMARY KEY,
		sidro TEXT NOT NULL,
		naslov TEXT NOT NULL,
		tekst TEXT NOT NULL,
		poglavlje TEXT NOT NULL DEFAULT '',
		naslov_poglavlja TEXT NOT NULL DEFAULT '',
		podnaslov TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE VIRTUAL TABLE IF NOT EXISTS kazalo USING fts5(
		naslov, alati, kada, tekst,
		vrsta UNINDEXED, kljuc UNINDEXED, poveznica UNINDEXED,
		tokenize = 'unicode61 remove_diacritics 2'
	)`,
}

// OtvoriZnanje otvara (i po potrebi stvara) sjemenke.db
func OtvoriZnanje(put string) (*Znanje, error) {
	d, err := db.OpenDB(put)
	if err != nil {
		return nil, err
	}
	for _, q := range shemaZnanja {
		if _, err := d.Exec(q); err != nil {
			return nil, errors.Join(err, d.Close())
		}
	}
	if err := dopuniOdlomke(d); err != nil {
		return nil, errors.Join(err, d.Close())
	}
	return &Znanje{db: d}, nil
}

// PripremiZnanje otvara sjemenke.db i upiše u nju ugrađene sjemenke i
// odlomke Pomoći iz predloška Pomoći (izdanje je inačica programa). Kad
// nešto ne uspije, baza se zatvara i vraća se greška.
func PripremiZnanje(ctx context.Context, put, pomoc, izdanje string) (*Znanje, error) {
	sjemenke, err := UgradjeneSjemenke()
	if err != nil {
		return nil, err
	}
	z, err := OtvoriZnanje(put)
	if err != nil {
		return nil, err
	}
	if err := z.Ucitaj(ctx, sjemenke, OdlomciPomoci(pomoc), izdanje); err != nil {
		return nil, errors.Join(err, z.Zatvori())
	}
	return z, nil
}

// Zatvori zatvara bazu znanja
func (z *Znanje) Zatvori() error {
	return z.db.Close()
}

// Ucitaj zamijeni ugrađene sjemenke i odlomke Pomoći inačicom iz programa:
// stare ugrađene se brišu i upišu se sve iz izdanja. Sjemenke
// administratora ostaju kakve jesu. Kazalo se slaže iznova, sve u jednoj
// transakciji.
func (z *Znanje) Ucitaj(ctx context.Context, sjemenke []Sjemenka, odlomci []Odlomak, izdanje string) error {
	tx, err := z.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := upisiUgradjene(ctx, tx, sjemenke, izdanje); err != nil {
		return err
	}
	if err := upisiOdlomke(ctx, tx, odlomci); err != nil {
		return err
	}
	if err := slaziKazalo(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// upisiUgradjene briše ugrađene sjemenke i upisuje one iz programa
func upisiUgradjene(ctx context.Context, tx *sql.Tx, sjemenke []Sjemenka, izdanje string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM sjemenke WHERE vrsta = ?`, VrstaUgradjena); err != nil {
		return err
	}
	for _, s := range sjemenke {
		if err := upisiSjemenku(ctx, tx, VrstaUgradjena, s, izdanje); err != nil {
			return err
		}
	}
	return nil
}

// upisiSjemenku upisuje ili zamijeni jednu sjemenku zadane vrste
func upisiSjemenku(ctx context.Context, tx *sql.Tx, vrsta string, s Sjemenka, izdanje string) error {
	if err := s.Provjeri(); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO sjemenke (vrsta, ime, naslov, alati, kada, tekst, izdanje, upisano)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (vrsta, ime) DO UPDATE SET naslov = excluded.naslov, alati = excluded.alati,
			kada = excluded.kada, tekst = excluded.tekst, izdanje = excluded.izdanje, upisano = excluded.upisano`,
		vrsta, s.Ime, s.Naslov, strings.Join(s.Alati, ", "), s.Kada, s.Tekst, izdanje, time.Now().UTC())
	return err
}

// upisiOdlomke zamijeni sve odlomke Pomoći
func upisiOdlomke(ctx context.Context, tx *sql.Tx, odlomci []Odlomak) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM odlomci_pomoci`); err != nil {
		return err
	}
	for _, o := range odlomci {
		if _, err := tx.ExecContext(ctx, `INSERT INTO odlomci_pomoci (sidro, naslov, tekst, poglavlje, naslov_poglavlja, podnaslov)
			VALUES (?, ?, ?, ?, ?, ?)`, o.Sidro, o.Naslov, o.Tekst, o.Poglavlje, o.NaslovPoglavlja, o.Podnaslov); err != nil {
			return err
		}
	}
	return nil
}

// slaziKazalo slaže kazalo iznova iz svih sjemenki i odlomaka
func slaziKazalo(ctx context.Context, tx *sql.Tx) error {
	for _, q := range []string{
		`DELETE FROM kazalo`,
		`INSERT INTO kazalo (naslov, alati, kada, tekst, vrsta, kljuc, poveznica)
			SELECT naslov, alati, kada, tekst, vrsta, ime, '' FROM sjemenke`,
		`INSERT INTO kazalo (naslov, alati, kada, tekst, vrsta, kljuc, poveznica)
			SELECT naslov, '', '', tekst, '` + VrstaPomoc + `', CAST(id AS TEXT), '/pomoc#' || sidro FROM odlomci_pomoci`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

// SpremiSjemenkuAdministratora upisuje ili zamijeni sjemenku administratora
// čvora (npr. pravila njegova područja) i obnovi kazalo. Pokretanje
// programa je nikad ne dira. Tko smije pisati, provjerava pozivatelj.
func (z *Znanje) SpremiSjemenkuAdministratora(ctx context.Context, s Sjemenka) error {
	tx, err := z.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := upisiSjemenku(ctx, tx, VrstaAdministrator, s, ""); err != nil {
		return err
	}
	if err := slaziKazalo(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// ZapisSjemenke je sjemenka iz sjemenke.db s vrstom (ugrađena ili
// administratorova)
type ZapisSjemenke struct {
	Vrsta string
	Sjemenka
}

// Sjemenke su sve sjemenke iz sjemenke.db: prvo ugrađene, pa
// administratorove, svaka skupina po imenu
func (z *Znanje) Sjemenke(ctx context.Context) ([]ZapisSjemenke, error) {
	rows, err := z.db.QueryContext(ctx, `SELECT vrsta, ime, naslov, alati, kada, tekst FROM sjemenke
		ORDER BY vrsta = ?, ime`, VrstaAdministrator)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ZapisSjemenke
	for rows.Next() {
		var s ZapisSjemenke
		var alati string
		if err := rows.Scan(&s.Vrsta, &s.Ime, &s.Naslov, &alati, &s.Kada, &s.Tekst); err != nil {
			return nil, err
		}
		s.Alati = popisAlata(alati)
		out = append(out, s)
	}
	return out, rows.Err()
}

// Pogodak je jedan rezultat pretrage znanja s izvorom
type Pogodak struct {
	Vrsta     string   `json:"kind"`
	Kljuc     string   `json:"name"`
	Naslov    string   `json:"title"`
	Alati     []string `json:"tools,omitempty"`
	Kada      string   `json:"when,omitempty"`
	Tekst     string   `json:"text"`
	Poveznica string   `json:"link,omitempty"`
}

// Trazi vraća najviše n odlomaka sjemenki i Pomoći koji najbolje odgovaraju
// upitu. Upit su obične riječi; svaka riječ traži i svoje oblike (početak
// riječi), bez obzira na kvačice.
func (z *Znanje) Trazi(ctx context.Context, upit string, n int) ([]Pogodak, error) {
	izraz := izrazPretrage(upit)
	if izraz == "" {
		return nil, nil
	}
	rows, err := z.db.QueryContext(ctx, `SELECT vrsta, kljuc, naslov, alati, kada, tekst, poveznica
		FROM kazalo WHERE kazalo MATCH ? ORDER BY bm25(kazalo, 5.0, 3.0, 2.0, 1.0) LIMIT ?`, izraz, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pogodak
	for rows.Next() {
		var p Pogodak
		var alati string
		if err := rows.Scan(&p.Vrsta, &p.Kljuc, &p.Naslov, &alati, &p.Kada, &p.Tekst, &p.Poveznica); err != nil {
			return nil, err
		}
		p.Alati, p.Tekst = popisAlata(alati), skratiNa(p.Tekst, najviseZnakovaPogotka)
		out = append(out, p)
	}
	return out, rows.Err()
}

// najviseRijeciUpita: dugi upit ne raste u golem izraz pretrage
const najviseRijeciUpita = 12

// izrazPretrage slaže izraz FTS5 iz riječi upita: riječi kraće od tri
// slova se preskaču, a duža riječ traži se po početku bez zadnja dva slova
// (najmanje četiri), da „obrane” nađe i „obrana”. Riječi su samo slova i
// znamenke, pa navodnici u izrazu ne mogu ništa otvoriti.
func izrazPretrage(upit string) string {
	var dijelovi []string
	for _, r := range strings.FieldsFunc(strings.ToLower(upit), nijeSlovo) {
		if k := korijen(r); k != "" && len(dijelovi) < najviseRijeciUpita {
			dijelovi = append(dijelovi, `"`+k+`"*`)
		}
	}
	return strings.Join(dijelovi, " OR ")
}

// nijeSlovo dijeli upit na riječi
func nijeSlovo(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

// korijen je početak riječi po kojem se traži; prazno za kratku riječ
func korijen(rijec string) string {
	r := []rune(rijec)
	switch {
	case len(r) < 3:
		return ""
	case len(r) <= 5:
		return string(r[:min(len(r), 4)])
	}
	return string(r[:len(r)-2])
}

// skratiNa reže tekst na najviše n znakova
func skratiNa(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
