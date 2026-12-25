package repository

// Zakašnjele promjene prava. Računalo koje dugo nije bilo na mreži javi se s
// promjenom prava tek kad je računalo s ključem mreže o istom računu ili
// dužnosti već potpisalo kasniju odluku. Ta odluka vrijedi, a zakašnjela je
// promjena zamijenjena čim stigne. Administrator za nju nije znao kad je
// odlučivao, pa na tom računalu, i na onom koje je poslije preuzelo ključ,
// ostaje na popisu, s napomenom da nije provedena, dok je ne odbije ili dok se
// ne provede.
//
// Izračun prava (apply_potvrda_stanje.go) se zbog toga ne mijenja. Oduzimanje
// se provodi novom izmjenom na računalu s ključem, koja mijenja samo ono što se
// oduzima: potvrda na mjestu zakašnjele promjene ne bi mijenjala ništa, a s
// njom bi se vratila i lozinka iz te promjene.

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"database/sql"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/razmjena"
)

// oduzimanja su promjene koje se mogu provesti i kad su zakasnile: svaka
// oduzima prava, pa se s njom ne vraća ništa staro
var oduzimanja = []string{opisOduzetaZastavica, opisIskljucen, opisObrisan, opisOduzetaDuznost}

// oduzimanje javlja oduzima li opisana promjena prava
func oduzimanje(opis string) bool {
	return slices.ContainsFunc(oduzimanja, func(o string) bool { return strings.HasPrefix(opis, o) })
}

// promjeneIz su pojedine promjene iz teksta popisa
func promjeneIz(tekst string) []string { return strings.Split(tekst, razmakPromjena) }

// kasnePromjeneBaze su zakašnjele promjene za stranicu, najnovija prva; izvan
// mreže (bez ključa mreže) ih nema
func kasnePromjeneBaze(ctx context.Context, baza *sql.DB, rec *ledger.Recorder, potpis PotpisMreze, kljuc ed25519.PublicKey) ([]PromjenaPrava, error) {
	if kljuc == nil {
		return nil, nil
	}
	tx, err := baza.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	return kasnePromjene(ctx, tx, rec, potpis, kljuc)
}

// gledateljKasnih kaže čije su odluke za zakašnjele promjene mjerodavne na
// ovom računalu: vlastite, a na računalu koje drži ključ mreže i odluke drugih
// računala koje je imalo prije svog prvog potpisa. Njih je donijelo računalo
// koje je ključ držalo prije ovog, pa bi zakašnjele promjene inače ostale bez
// ikoga tko o njima smije odlučiti. Kad ključ drže dva računala, odluku drugoga
// koja stigne poslije gleda to drugo.
type gledateljKasnih struct {
	kljuc ed25519.PublicKey
	cvor  string
	prije int64 // redak knjige prvog vlastitog potpisa; 0 bez ključa mreže
}

func noviGledateljKasnih(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, kljuc ed25519.PublicKey) (gledateljKasnih, error) {
	g := gledateljKasnih{kljuc: kljuc, cvor: rec.Cvor()}
	if !drziKljuc(potpis) {
		return g, nil
	}
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(MIN(rowid), ?) FROM record_versions WHERE entity = ? AND node_id = ?`,
		int64(math.MaxInt64), EntityPotvrdePrava, g.cvor).Scan(&g.prije)
	return g, err
}

// kasnePromjene su zamijenjene promjene koje su stigle nakon odluke koja ih je
// zamijenila (gledateljKasnih), a površina ih još nema. Red kojim je što
// stiglo je red upisa u knjigu (rowid), pa ne ovisi o satu.
func kasnePromjene(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, kljuc ed25519.PublicKey) ([]PromjenaPrava, error) {
	g, err := noviGledateljKasnih(ctx, tx, rec, potpis, kljuc)
	var sve []PromjenaPrava
	if err == nil {
		sve, err = citajPromjenePrava(ctx, tx, `p.stanje = ? AND EXISTS (
			SELECT 1 FROM record_versions o JOIN record_versions v ON v.version_id = p.version_id
			WHERE o.entity = ? AND o.entity_id >= p.entity || ':' || p.entity_id || ':' AND o.entity_id < p.entity || ':' || p.entity_id || ';'
				AND (o.node_id = ? OR o.rowid < ?) AND o.rowid < v.rowid) ORDER BY p.version_id DESC`,
			PravaZamijenjeno, EntityPotvrdePrava, g.cvor, g.prije)
	}
	var out []PromjenaPrava
	for _, p := range sve {
		var ostaje []string
		if err == nil {
			ostaje, err = g.neprovedeno(ctx, tx, p)
		}
		if err == nil && len(ostaje) > 0 {
			p.Promjene, p.Kasna = strings.Join(ostaje, razmakPromjena), true
			p.Potvrdiva = slices.ContainsFunc(ostaje, oduzimanje)
			out = append(out, p)
		}
	}
	if err == nil {
		err = spojiOduzimanja(ctx, tx, out)
	}
	return out, err
}

// oduzimanjeZapisa je jedno zakašnjelo oduzimanje na računu ili dužnosti
type oduzimanjeZapisa struct{ entitet, zapis, opis string }

// oduzimanjaRacuna su sva zakašnjela oduzimanja jednog računa i njegovih
// dužnosti. Provode se zajedno: kad bi se provodila jedno po jedno, račun koji
// prvim izgubi upravu više ne bi bio račun globalnog administratora, pa bi
// isključenje nestalo s popisa, a ne bi bilo provedeno.
type oduzimanjaRacuna struct {
	id  string // oznaka računa
	sva []oduzimanjeZapisa
}

// spojiOduzimanja svakoj promjeni koja se može provesti daje sva oduzimanja
// njezina računa
func spojiOduzimanja(ctx context.Context, tx *sql.Tx, kasne []PromjenaPrava) error {
	racuni := map[string]*oduzimanjaRacuna{}
	var err error
	for i := range kasne {
		p := &kasne[i]
		var id string
		if err == nil && p.Potvrdiva {
			id, err = racunZapisa(ctx, tx, p.Entitet, p.Zapis)
		}
		if id != "" {
			p.racun = cmp.Or(racuni[id], &oduzimanjaRacuna{id: id})
			p.racun.dodaj(*p)
			racuni[id] = p.racun
		}
	}
	for i := range kasne {
		if r := kasne[i].racun; r != nil {
			kasne[i].Provodi = r.opis()
		}
	}
	return err
}

// racunZapisa je oznaka računa na koji se zapis odnosi: sam račun, ili račun
// kojem dužnost sada pripada
func racunZapisa(ctx context.Context, tx *sql.Tx, entitet, zapis string) (string, error) {
	if entitet != EntityDuties {
		return zapis, nil
	}
	d, err := getDutyTx(ctx, tx, zapis)
	return d.UserID.String(), err
}

// dodaj dodaje oduzimanja iz promjene p; isto oduzimanje istog zapisa samo jednom
func (r *oduzimanjaRacuna) dodaj(p PromjenaPrava) {
	for _, opis := range promjeneIz(p.Promjene) {
		if o := (oduzimanjeZapisa{p.Entitet, p.Zapis, opis}); oduzimanje(opis) && !slices.Contains(r.sva, o) {
			r.sva = append(r.sva, o)
		}
	}
}

// opis je popis svih oduzimanja, za stranicu
func (r *oduzimanjaRacuna) opis() string {
	opisi := make([]string, len(r.sva))
	for i, o := range r.sva {
		opisi[i] = o.opis
	}
	return strings.Join(opisi, razmakPromjena)
}

// ima javlja je li među oduzimanjima ono s opisom opis
func (r *oduzimanjaRacuna) ima(opis string) bool {
	return slices.ContainsFunc(r.sva, func(o oduzimanjeZapisa) bool { return o.opis == opis })
}

// neprovedeno je što od zamijenjene promjene p još ne vrijedi, opisano prema
// sadašnjem stanju, a o čemu ovdje nije odlučeno otkad je stigla; prazno kad je stigla prije odluke koja ju je
// zamijenila, jer je tada bila na popisu
func (g gledateljKasnih) neprovedeno(ctx context.Context, tx *sql.Tx, p PromjenaPrava) ([]string, error) {
	prije, poslije, err := g.potvrdeIza(ctx, tx, p)
	if err != nil || len(prije) == 0 {
		return nil, err
	}
	o := ogradePrava[p.Entitet]
	v, err := verzijaTx(ctx, tx, p.VersionID)
	var sada promjenaPrava
	if err == nil {
		sada, err = o.promjena(ctx, tx, v)
	}
	ostaje := isteVrste(sada.promjene, promjeneIz(p.Promjene))
	uprava := upravaRacuna(ctx, tx, o.identitet(v))
	for _, d := range poslije {
		if err == nil {
			sada, err = o.promjenaOd(ctx, tx, o.identitet(v), d.Prava, v, uprava)
			ostaje = isteVrste(ostaje, sada.promjene)
		}
	}
	if err == nil {
		ostaje, err = bezPrenesene(ctx, tx, p, ostaje)
	}
	return ostaje, err
}

// bezPrenesene iz promjena miče lozinku koju promjena p nije postavila, nego
// je samo prenijela iz ranije verzije računa: računalo koje dugo nije bilo na
// mreži za noviju lozinku nije znalo. Zapis lozinke je drukčiji pri svakom
// postavljanju, pa isti u ranijoj verziji znači da je prenesen.
func bezPrenesene(ctx context.Context, tx *sql.Tx, p PromjenaPrava, promjene []string) ([]string, error) {
	var prenesena bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM record_versions r JOIN record_versions v ON v.version_id = ?
		WHERE r.entity = ? AND r.entity_id = ? AND r.version_id < v.version_id
			AND r.payload ->> '$.password_hash' = v.payload ->> '$.password_hash')`, p.VersionID, p.Entitet, p.Zapis).Scan(&prenesena)
	if prenesena {
		promjene = slices.DeleteFunc(promjene, func(x string) bool { return x == opisLozinke })
	}
	return promjene, err
}

// potvrdeIza su mjerodavne potvrde koje u redoslijedu stoje iza promjene p:
// one koje su u knjizi bile prije nego što je stigla i one upisane poslije
func (g gledateljKasnih) potvrdeIza(ctx context.Context, tx *sql.Tx, p PromjenaPrava) (prije, poslije []razmjena.PotvrdaPrava, err error) {
	od := razmjena.PrefiksPotvrda(p.Entitet, p.Zapis)
	do := od[:len(od)-1] + ";" // kao u valjaneOdluke
	err = citajRedove(ctx, tx, `SELECT o.version_id, o.payload, o.rowid < v.rowid
		FROM record_versions o JOIN record_versions v ON v.version_id = ?
		WHERE o.entity = ? AND o.entity_id >= ? AND o.entity_id < ? AND (o.node_id = ? OR o.rowid < ?)`,
		[]any{p.VersionID, EntityPotvrdePrava, od, do, g.cvor, g.prije}, func(rows *sql.Rows) error {
			var id, sadrzaj string
			var ranije bool
			err := rows.Scan(&id, &sadrzaj, &ranije)
			d, ok := procitajOdluku(id, sadrzaj, g.kljuc)
			switch {
			case err != nil || !ok || d.Odluka != razmjena.OdlukaPotvrdeno || mjestoOdluke(d) <= p.VersionID:
				return err
			case ranije:
				prije = append(prije, d)
			default:
				poslije = append(poslije, d)
			}
			return nil
		})
	return prije, poslije, err
}

// isteVrste su promjene iz a čija je vrsta i među promjenama b. Opis iza
// dvotočke nosi naziv uloge, a ona se u međuvremenu mogla promijeniti.
func isteVrste(a, b []string) []string {
	return slices.DeleteFunc(a, func(x string) bool {
		return !slices.ContainsFunc(b, func(y string) bool { return vrstaPromjene(x) == vrstaPromjene(y) })
	})
}

// vrstaPromjene je opis promjene bez naziva uloge
func vrstaPromjene(opis string) string {
	vrsta, _, _ := strings.Cut(opis, ": ")
	return vrsta
}

// promjenaZaOdluku je promjena o kojoj se na računalu s ključem mreže može
// odlučiti: ona koja čeka ili zakašnjela
func promjenaZaOdluku(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, versionID string) (PromjenaPrava, error) {
	nadjene, err := citajPromjenePrava(ctx, tx, `p.version_id = ? AND p.stanje = ?`, versionID, PravaCeka)
	if err == nil && len(nadjene) == 0 {
		var kljuc ed25519.PublicKey
		if kljuc, err = kljucMreze(ctx, tx); err == nil {
			nadjene, err = kasnePromjene(ctx, tx, rec, potpis, kljuc)
			nadjene = slices.DeleteFunc(nadjene, func(p PromjenaPrava) bool { return p.VersionID != versionID })
		}
	}
	if err == nil && len(nadjene) == 0 {
		err = ErrNemaPromjenePrava
	}
	if err != nil {
		return PromjenaPrava{}, err
	}
	return nadjene[0], nil
}

// provediOduzimanje provodi zakašnjelo oduzimanje p i ostala zakašnjela
// oduzimanja istog računa kao izmjene na ovom računalu, potpisane ključem mreže
// u ime osobe tko. Lozinka i sve ostalo ostaju kakvi jesu.
func provediOduzimanje(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, p PromjenaPrava, tko string) error {
	if !p.Potvrdiva {
		return ErrNemaPromjenePrava
	}
	for _, o := range p.racun.sva {
		if err := cekaPotvrdu(ctx, tx, o.entitet, o.zapis); err != nil {
			return err
		}
	}
	r := &UserRepository{rec: rec, potpis: potpis, potvrdio: tko}
	var err error
	for _, o := range p.racun.sva {
		if err == nil {
			err = r.oduzmiDuznost(ctx, tx, o)
		}
	}
	if err == nil {
		err = r.oduzmiSveRacunu(ctx, tx, p.racun)
	}
	return err
}

// oduzmiDuznost opoziva dužnost kad se oduzimanje o odnosi na nju
func (r *UserRepository) oduzmiDuznost(ctx context.Context, tx *sql.Tx, o oduzimanjeZapisa) error {
	if o.entitet != EntityDuties {
		return nil
	}
	id, err := uuid.Parse(o.zapis)
	if err == nil {
		err = r.opozoviDuznost(ctx, tx, id)
	}
	return err
}

// oduzmiSveRacunu provodi oduzimanja na samom računu, kad ih ima
func (r *UserRepository) oduzmiSveRacunu(ctx context.Context, tx *sql.Tx, z *oduzimanjaRacuna) error {
	zastavicu, iskljuci := z.ima(opisOduzetaZastavica), z.ima(opisIskljucen)
	switch {
	case z.ima(opisObrisan):
		id, err := uuid.Parse(z.id)
		if err == nil {
			err = r.obrisiKorisnika(ctx, tx, id)
		}
		return err
	case zastavicu || iskljuci:
		return r.oduzmiRacunu(ctx, tx, z.id, zastavicu, iskljuci)
	}
	return nil
}

// oduzmiRacunu skida računu zastavicu globalnog administratora, isključuje ga,
// ili oboje, i upisuje verziju
func (r *UserRepository) oduzmiRacunu(ctx context.Context, tx *sql.Tx, id string, zastavicu, iskljuci bool) error {
	_, err := tx.ExecContext(ctx, `UPDATE users SET is_global_admin = is_global_admin AND NOT ?, is_active = is_active AND NOT ?, updated_at = ?
		WHERE id = ?`, boolToInt(zastavicu), boolToInt(iskljuci), time.Now().UTC(), id)
	if err != nil {
		return err
	}
	u, err := getUserTx(ctx, tx, id)
	if err == nil {
		_, err = r.zapisi(ctx, tx, EntityUsers, id, versionOfUser(u))
	}
	return err
}
