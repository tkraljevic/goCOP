package repository

// Zakašnjele promjene prava. Računalo koje dugo nije bilo na mreži javi se s
// promjenom prava tek kad je računalo s ključem mreže o istom računu ili
// dužnosti već potpisalo kasniju odluku. Ta odluka vrijedi, a zakašnjela je
// promjena zamijenjena čim stigne. Administrator za nju nije znao kad je
// odlučivao, pa je na tom računalu ostaje na popisu, s napomenom da nije
// provedena, dok je ne odbije ili dok se ne provede.
//
// Izračun prava (apply_potvrda_stanje.go) se zbog toga ne mijenja. Oduzimanje
// se provodi novom izmjenom na računalu s ključem, koja mijenja samo ono što se
// oduzima: potvrda na mjestu zakašnjele promjene ne bi mijenjala ništa, a s
// njom bi se vratila i lozinka iz te promjene.

import (
	"context"
	"crypto/ed25519"
	"database/sql"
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
func kasnePromjeneBaze(ctx context.Context, baza *sql.DB, rec *ledger.Recorder, kljuc ed25519.PublicKey) ([]PromjenaPrava, error) {
	if kljuc == nil {
		return nil, nil
	}
	tx, err := baza.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	return kasnePromjene(ctx, tx, rec, kljuc, "")
}

// kasnePromjene su zamijenjene promjene koje su stigle nakon odluke ovog
// računala koja ih je zamijenila, a površina ih još nema; uz versionID samo ta.
// Red kojim je što stiglo je red upisa u knjigu (rowid), pa ne ovisi o satu.
func kasnePromjene(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, kljuc ed25519.PublicKey, versionID string) ([]PromjenaPrava, error) {
	sve, err := citajPromjenePrava(ctx, tx, `p.stanje = ? AND (? = '' OR p.version_id = ?) AND EXISTS (
		SELECT 1 FROM record_versions o JOIN record_versions v ON v.version_id = p.version_id
		WHERE o.entity = ? AND o.entity_id >= p.entity || ':' || p.entity_id || ':' AND o.entity_id < p.entity || ':' || p.entity_id || ';'
			AND o.node_id = ? AND o.rowid < v.rowid) ORDER BY p.version_id DESC`,
		PravaZamijenjeno, versionID, versionID, EntityPotvrdePrava, rec.Cvor())
	var out []PromjenaPrava
	for _, p := range sve {
		var ostaje []string
		if err == nil {
			ostaje, err = neprovedeno(ctx, tx, rec, kljuc, p)
		}
		if err == nil && len(ostaje) > 0 {
			p.Promjene, p.Kasna = strings.Join(ostaje, razmakPromjena), true
			p.Potvrdiva = slices.ContainsFunc(ostaje, oduzimanje)
			out = append(out, p)
		}
	}
	return out, err
}

// neprovedeno je što od zamijenjene promjene p još ne vrijedi, opisano prema
// sadašnjem stanju, a o čemu ovdje nije odlučeno otkad je stigla; prazno kad je stigla prije odluke koja ju je
// zamijenila, jer je tada bila na popisu
func neprovedeno(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, kljuc ed25519.PublicKey, p PromjenaPrava) ([]string, error) {
	prije, poslije, err := potvrdeIza(ctx, tx, rec, kljuc, p)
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

// potvrdeIza su potvrde ovog računala koje u redoslijedu stoje iza promjene p:
// one koje su u knjizi bile prije nego što je stigla i one upisane poslije
func potvrdeIza(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, kljuc ed25519.PublicKey, p PromjenaPrava) (prije, poslije []razmjena.PotvrdaPrava, err error) {
	od := razmjena.PrefiksPotvrda(p.Entitet, p.Zapis)
	do := od[:len(od)-1] + ";" // kao u valjaneOdluke
	err = citajRedove(ctx, tx, `SELECT o.version_id, o.payload, o.rowid < v.rowid
		FROM record_versions o JOIN record_versions v ON v.version_id = ?
		WHERE o.entity = ? AND o.entity_id >= ? AND o.entity_id < ? AND o.node_id = ?`,
		[]any{p.VersionID, EntityPotvrdePrava, od, do, rec.Cvor()}, func(rows *sql.Rows) error {
			var id, sadrzaj string
			var ranije bool
			err := rows.Scan(&id, &sadrzaj, &ranije)
			d, ok := procitajOdluku(id, sadrzaj, kljuc)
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
func promjenaZaOdluku(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, versionID string) (PromjenaPrava, error) {
	nadjene, err := citajPromjenePrava(ctx, tx, `p.version_id = ? AND p.stanje = ?`, versionID, PravaCeka)
	if err == nil && len(nadjene) == 0 {
		var kljuc ed25519.PublicKey
		if kljuc, err = kljucMreze(ctx, tx); err == nil {
			nadjene, err = kasnePromjene(ctx, tx, rec, kljuc, versionID)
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

// provediOduzimanje provodi zakašnjelo oduzimanje p kao izmjenu na ovom
// računalu, potpisanu ključem mreže u ime osobe tko. Lozinka i sve ostalo
// ostaju kakvi jesu.
func provediOduzimanje(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, p PromjenaPrava, tko string) error {
	if !p.Potvrdiva {
		return ErrNemaPromjenePrava
	}
	id, err := uuid.Parse(p.Zapis)
	if err == nil {
		err = cekaPotvrdu(ctx, tx, p.Entitet, p.Zapis)
	}
	if err != nil {
		return err
	}
	r := &UserRepository{rec: rec, potpis: potpis, potvrdio: tko}
	promjene := promjeneIz(p.Promjene)
	switch {
	case p.Entitet == EntityDuties:
		return r.opozoviDuznost(ctx, tx, id)
	case slices.Contains(promjene, opisObrisan):
		return r.obrisiKorisnika(ctx, tx, id)
	}
	return r.oduzmiRacunu(ctx, tx, p.Zapis, slices.Contains(promjene, opisOduzetaZastavica), slices.Contains(promjene, opisIskljucen))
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
