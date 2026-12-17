package pomocnik

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"gocop/internal/db"
	"gocop/internal/propisi"
)

// Vrste zapisa u znanju: ugrađena sjemenka (ide s programom), sjemenka
// administratora čvora i odlomak Pomoći
const (
	VrstaUgradjena     = "ugradjena"
	VrstaAdministrator = "administrator"
	VrstaPomoc         = "pomoc"
)

// Granice pogotka: prvi pogodak dolazi cijeli do najviseZnakovaPogotka
// (podnaslov Pomoći ima do oko 2 500 znakova), a ostali kao isječak od
// rijeciIsjecka riječi oko traženih riječi (oko 300 znakova)
const (
	najviseZnakovaPogotka = 2500
	rijeciIsjecka         = 40
)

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

// slaziKazalo slaže kazalo iznova iz odjeljaka svih uputa (sjemenki) i
// odlomaka Pomoći
func slaziKazalo(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM kazalo`); err != nil {
		return err
	}
	if err := upisiUputeUKazalo(ctx, tx); err != nil {
		return err
	}
	// Odlomak Pomoći nema alata, pa u taj stupac idu riječi sidra
	// („prognoze-metoda” → „prognoze metoda”): sidro često kaže o čemu je
	// odlomak bolje od naslova i vrijedi više od riječi u tekstu
	_, err := tx.ExecContext(ctx, `INSERT INTO kazalo (naslov, alati, kada, tekst, vrsta, kljuc, poveznica)
		SELECT naslov, replace(sidro, '-', ' '), '', tekst, ?, CAST(id AS TEXT), '/pomoc#' || sidro FROM odlomci_pomoci`, VrstaPomoc)
	return err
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

// Pogodak je jedan rezultat pretrage znanja: odjeljak upute (sjemenke)
// ili odlomak Pomoći, s cijelim tekstom i isječkom oko traženih riječi
type Pogodak struct {
	Vrsta     string // VrstaPomoc, VrstaUgradjena ili VrstaAdministrator
	Kljuc     string // ime upute ili broj odlomka Pomoći
	Naslov    string
	Tekst     string // cijeli tekst, do najviseZnakovaPogotka
	Isjecak   string
	Poveznica string // /pomoc#sidro ili uputa:ime#odjeljak
	sidro     string // sidro odlomka Pomoći
	podnaslov string // sidro podnaslova h3 kojem odlomak Pomoći pripada
	poglavlje string // sidro poglavlja odlomka Pomoći
}

// Uputa: pogodak je odjeljak upute, ne odlomak Pomoći
func (p Pogodak) Uputa() bool { return p.Vrsta != VrstaPomoc }

// odlomakH3 je odlomak samog podnaslova h3 (ne njegova h4)
func (p Pogodak) odlomakH3() bool {
	return !p.Uputa() && p.podnaslov != "" && p.sidro == p.podnaslov
}

// odlomakH4 je odlomak h4 s vlastitim sidrom ispod podnaslova h3
func (p Pogodak) odlomakH4() bool {
	return !p.Uputa() && p.podnaslov != "" && p.sidro != p.podnaslov
}

// Trazi vraća najviše n odjeljaka uputa i odlomaka Pomoći koji najbolje
// odgovaraju upitu, bez ponavljanja (sazmiPogotke), s najboljim odlomkom
// Pomoći na prvom mjestu (pomocPrva). Upit su obične riječi;
// svaka riječ traži i svoje oblike (početak riječi), bez obzira na kvačice.
// Prvo dolaze odlomci sa svim riječima upita, a iza njih oni s bar jednom:
// inače odlomak koji jednu riječ ponavlja mnogo puta pretekne onaj u kojem
// stoje sve.
func (z *Znanje) Trazi(ctx context.Context, upit string, n int) ([]Pogodak, error) {
	dijelovi := dijeloviPretrage(upit)
	if len(dijelovi) == 0 {
		return nil, nil
	}
	izrazi := []string{strings.Join(dijelovi, " AND ")}
	if len(dijelovi) > 1 {
		izrazi = append(izrazi, strings.Join(dijelovi, " OR "))
	}
	var sve []Pogodak
	for _, izraz := range izrazi {
		p, err := z.trazi(ctx, izraz, n)
		if err != nil {
			return nil, err
		}
		sve = append(sve, p...)
	}
	return pomocPrva(sazmiPogotke(sve, n)), nil
}

// trazi vraća do 3n pogodaka izraza FTS5, najbolji prvi
func (z *Znanje) trazi(ctx context.Context, izraz string, n int) ([]Pogodak, error) {
	rows, err := z.db.QueryContext(ctx, `SELECT h.vrsta, h.kljuc, h.naslov, h.tekst, h.isjecak, h.poveznica,
			COALESCE(o.sidro, ''), COALESCE(o.podnaslov, ''), COALESCE(o.poglavlje, '')
		FROM (SELECT vrsta, kljuc, naslov, tekst, poveznica, snippet(kazalo, 3, '', '', '…', ?) AS isjecak,
				bm25(kazalo, 5.0, 3.0, 2.0, 1.0) AS rang
			FROM kazalo WHERE kazalo MATCH ? ORDER BY rang LIMIT ?) AS h
		LEFT JOIN odlomci_pomoci o ON h.vrsta = ? AND o.id = CAST(h.kljuc AS INTEGER)
		ORDER BY h.rang`, rijeciIsjecka, izraz, 3*n, VrstaPomoc)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sve []Pogodak
	for rows.Next() {
		var p Pogodak
		if err := rows.Scan(&p.Vrsta, &p.Kljuc, &p.Naslov, &p.Tekst, &p.Isjecak, &p.Poveznica, &p.sidro, &p.podnaslov, &p.poglavlje); err != nil {
			return nil, err
		}
		p.Tekst, p.Isjecak = skratiNa(p.Tekst, najviseZnakovaPogotka), strings.TrimSpace(p.Isjecak)
		sve = append(sve, p)
	}
	return sve, rows.Err()
}

// pomocPrva stavlja najbolji odlomak Pomoći na prvo mjesto, a ostale
// ostavlja istim redom. Prvi pogodak dolazi cijeli, a model ga navodi kao
// izvor; Pomoć je za korisnika, a uputa samo za model.
func pomocPrva(p []Pogodak) []Pogodak {
	i := slices.IndexFunc(p, func(x Pogodak) bool { return !x.Uputa() })
	if i <= 0 {
		return p
	}
	return slices.Concat(p[i:i+1], p[:i], p[i+1:])
}

// sazmiPogotke uzima prvih n pogodaka bez ponavljanja: ista poveznica samo
// jednom, a podnaslov h3 se ne ponavlja uz svoj h4. Kad su pogođeni i h3 i
// njegov h4, ostaje h4, na boljem od dva mjesta.
func sazmiPogotke(sve []Pogodak, n int) []Pogodak {
	var out []Pogodak
	vidjeno := map[string]bool{}
	mjestoH3 := map[string]int{} // podnaslov h3 → mjesto u out dok je ondje sam h3
	imaH4 := map[string]bool{}
	for _, p := range sve {
		if len(out) == n {
			break
		}
		if vidjeno[p.Poveznica] || (p.odlomakH3() && imaH4[p.podnaslov]) {
			continue
		}
		vidjeno[p.Poveznica] = true
		if p.odlomakH4() {
			imaH4[p.podnaslov] = true
			if i, ok := mjestoH3[p.podnaslov]; ok {
				out[i] = p
				delete(mjestoH3, p.podnaslov)
				continue
			}
		}
		if p.odlomakH3() {
			mjestoH3[p.podnaslov] = len(out)
		}
		out = append(out, p)
	}
	return out
}

// najviseRijeciUpita: dugi upit ne raste u golem izraz pretrage
const najviseRijeciUpita = 12

// izrazPretrage slaže izraz FTS5 iz riječi upita: dvoslovna oznaka traži
// se točno, a česte kratke riječi se preskaču (izrazRijeci); duža riječ
// traži se po početku (korijen), da „obrane” nađe i „obrana”. Uz riječ
// idu i njezini padežni oblici (oblici) i istoznačnice
// (istoznacniceRijeci), u istoj zagradi. Riječi
// su samo slova i znamenke, pa navodnici u izrazu ne mogu ništa otvoriti.
func izrazPretrage(upit string) string {
	return strings.Join(dijeloviPretrage(upit), " OR ")
}

// dijeloviPretrage su dijelovi izraza FTS5, po jedan za svaku riječ upita
// koja nešto nosi, najviše najviseRijeciUpita
func dijeloviPretrage(upit string) []string {
	var dijelovi []string
	for _, r := range strings.FieldsFunc(strings.ToLower(upit), nijeSlovo) {
		d := izrazRijeci(r)
		if d == "" || len(dijelovi) == najviseRijeciUpita {
			continue
		}
		if alt := slices.Concat(oblici(r), istoznacniceRijeci(r)); len(alt) > 0 {
			d = "(" + strings.Join(append([]string{d}, alt...), " OR ") + ")"
		}
		dijelovi = append(dijelovi, d)
	}
	return dijelovi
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

// padezniNastavci su nastavci kojima se kratka imenica traži u drugim
// padežima (oblici)
var padezniNastavci = []string{"a", "e", "i", "u", "om", "ama", "ima"}

// oblici su cijeli padežni oblici riječi od četiri slova sa samoglasnikom
// na kraju, bez nje same: „nula” nalazi „nule”. Traže se cijeli, jer bi
// početak „vod” uz „voda” našao i svaki vodostaj i vodotok.
func oblici(rijec string) []string {
	r := []rune(rijec)
	if len(r) != 4 || !strings.ContainsRune("aeiou", r[3]) {
		return nil
	}
	var out []string
	for _, n := range padezniNastavci {
		if o := string(r[:3]) + n; o != rijec {
			out = append(out, `"`+o+`"`)
		}
	}
	return out
}

// cesteKratke su česte dvoslovne riječi koje u pretrazi ne nose ništa
var cesteKratke = map[string]bool{
	"na": true, "uz": true, "od": true, "do": true, "iz": true, "je": true, "se": true, "si": true, "su": true,
	"za": true, "ne": true, "ni": true, "li": true, "da": true, "to": true, "ta": true, "te": true, "ti": true,
	"mi": true, "vi": true, "on": true, "ga": true, "mu": true, "im": true, "ih": true, "me": true, "ja": true,
	"pa": true, "po": true, "no": true, "tu": true, "bi": true, "sa": true, "ka": true, "ko": true, "al": true,
}

// izrazRijeci je dio izraza pretrage za jednu riječ upita: duža riječ po
// korijenu, a dvoslovna oznaka („ds”, „hq”) točno, jer bi po početku
// našla gotovo sve; česte kratke riječi i jedno slovo se preskaču. Riječ
// upisana s „dj” umjesto „đ” traži oba oblika: kazalo „đ” ne svodi na „d”,
// pa „uredjaj” inače ne bi našao „uređaj”.
func izrazRijeci(rijec string) string {
	k := korijen(rijec)
	switch {
	case k != "" && strings.Contains(k, "dj"):
		return `("` + k + `"* OR "` + strings.ReplaceAll(k, "dj", "đ") + `"*)`
	case k != "":
		return `"` + k + `"*`
	case len([]rune(rijec)) == 2 && !cesteKratke[rijec]:
		return `"` + rijec + `"`
	}
	return ""
}

// skupineZnanja su riječi istog pojma kojima se služe korisnik i Pomoć:
// tko pita za padaline, traži i kišu i oborine, a tko pita za unos, traži
// i upis, jer Pomoć piše „upisuje”. Korijeni su svedeni, kao iz
// propisi.Korijen.
var skupineZnanja = [][]string{
	{"padalin", "obori", "kis"},
	{"unos", "upis"},
}

// obliciKise: „kiša” se kao istoznačnica traži samo u cijelim oblicima,
// jer bi početak „kiš” našao i svaki kišomjer
var obliciKise = []string{"kisa", "kise", "kisi", "kisu", "kisom"}

// istoznacniceRijeci su dijelovi izraza za druge riječi istog pojma:
// službene riječi kao u pretrazi propisa (obveze i dužnosti, prava i
// ovlasti) i riječi iz skupineZnanja
func istoznacniceRijeci(rijec string) []string {
	k := propisi.Korijen(propisi.Svedi(rijec))
	alt := propisi.Istoznacnice(k)[1:]
	for _, sk := range skupineZnanja {
		if len(alt) == 0 {
			alt = drugeIzSkupine(k, sk)
		}
	}
	out := make([]string, 0, len(alt))
	for _, a := range alt {
		if a == "kis" {
			for _, o := range obliciKise {
				out = append(out, `"`+o+`"`)
			}
			continue
		}
		if oblik, cijela := propisi.BezOznake(a); cijela {
			out = append(out, `"`+oblik+`"`)
		} else {
			out = append(out, `"`+oblik+`"*`)
		}
	}
	return out
}

// drugeIzSkupine su ostali korijeni skupine kad korijen k počinje nekim od
// njih; inače ništa
func drugeIzSkupine(k string, skupina []string) []string {
	i := slices.IndexFunc(skupina, func(a string) bool { return strings.HasPrefix(k, a) })
	if i < 0 {
		return nil
	}
	return slices.Concat(skupina[:i], skupina[i+1:])
}

// skratiNa reže tekst na najviše n znakova
func skratiNa(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
