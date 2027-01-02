package repository

// Zakašnjele promjene prava. Računalo koje dugo nije bilo na mreži javi se s
// promjenom prava tek kad je računalo s ključem mreže o istom računu ili
// dužnosti već potpisalo kasniju odluku. Ta odluka vrijedi, a zakašnjela je
// promjena zamijenjena čim stigne. Administrator za nju nije znao kad je
// odlučivao, pa na tom računalu, i na svakom koje drži ključ, ostaje na popisu,
// s napomenom da nije provedena, dok je ne odbije ili dok se ne provede.
//
// Izračun prava (apply_potvrda_stanje.go) se zbog toga ne mijenja. Oduzimanje
// se provodi novom izmjenom na računalu s ključem, koja mijenja samo ono što se
// oduzima: potvrda na mjestu zakašnjele promjene ne bi mijenjala ništa, a s
// njom bi se vratila i lozinka iz te promjene. Opoziv uprave ne može se zamijeniti,
// nego čeka i dalje (apply_duznost_opoziv.go), ali kad je poslije njega potpisano
// nešto drugo, provodi se na isti način (opozivi).

import (
	"cmp"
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
// ovom računalu: vlastite, a na računalu koje drži ključ mreže odluke svih
// računala. Ključ se seli i vraća, a mogu ga držati i dva računala, pa odluku
// nije nužno donijelo ovo. Bez toga bi zakašnjela promjena mogla ostati bez
// ikoga tko o njoj smije odlučiti.
type gledateljKasnih struct {
	kljuc ed25519.PublicKey
	cvor  string
	sve   bool // gleda i odluke drugih računala
}

// kasnePromjene su zamijenjene promjene koje su stigle nakon odluke koja ih je
// zamijenila (gledateljKasnih), a površina ih još nema. Red kojim je što
// stiglo je red upisa u knjigu (rowid), pa ne ovisi o satu. Računalo koje je
// preuzelo ključ moglo je promjenu dobiti prije odluke starog, pa se uz izmjenu
// napravljenu na starom gleda i je li ono za promjenu znalo (nijeZnala).
func kasnePromjene(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, kljuc ed25519.PublicKey) ([]PromjenaPrava, error) {
	g := gledateljKasnih{kljuc: kljuc, cvor: rec.Cvor(), sve: drziKljuc(potpis)}
	sve, err := citajPromjenePrava(ctx, tx, `p.stanje = ? AND EXISTS (
		SELECT 1 FROM record_versions o JOIN record_versions v ON v.version_id = p.version_id
		WHERE o.entity = ? AND o.entity_id >= p.entity || ':' || p.entity_id || ':' AND o.entity_id < p.entity || ':' || p.entity_id || ';'
			AND (? OR o.node_id = ?) AND (o.rowid < v.rowid OR `+bezZnanja+` IS NOT NULL)) ORDER BY p.version_id DESC`,
		PravaZamijenjeno, EntityPotvrdePrava, g.sve, g.cvor)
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
	var opozivi []PromjenaPrava
	if err == nil {
		opozivi, err = g.opozivi(ctx, tx)
		out = append(out, opozivi...)
	}
	if err == nil {
		err = spojiOduzimanja(ctx, tx, out)
	}
	return out, err
}

// opozivi su opozivi uprave koji čekaju, a poslije njih je o istoj dužnosti
// potpisano nešto drugo. Opoziv bi vrijedio i s potvrdom na svom mjestu, ali ga
// raniji programi ondje ne bi vidjeli, a račun bi u međuvremenu mogao izgubiti
// upravu prije nego što se provede ostalo što mu se oduzima. Dužnost koja nije na
// površini ne može se opozvati novom izmjenom, pa se potvrđuje kao i svaka druga.
func (g gledateljKasnih) opozivi(ctx context.Context, tx *sql.Tx) ([]PromjenaPrava, error) {
	sve, err := citajPromjenePrava(ctx, tx, `p.stanje = ? AND p.entity = ? AND p.entity_id IN (SELECT id FROM duties)
		AND `+promjenaJeOpoziv+` ORDER BY p.version_id DESC`, PravaCeka, EntityDuties)
	var out []PromjenaPrava
	for _, p := range sve {
		var iza []potvrdaIza
		if err == nil {
			iza, err = g.citajPotvrdeIza(ctx, tx, p)
		}
		if len(iza) > 0 {
			p.Kasna, p.Potvrdiva = true, true
			out = append(out, p)
		}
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

// potvrdaIza je potvrda koja u redoslijedu stoji iza promjene
type potvrdaIza struct {
	razmjena.PotvrdaPrava
	mjesto string
	ranije bool           // u knjizi je bila prije nego što je promjena stigla
	uz     sql.NullString // oznaka izmjene o kojoj je, kad ju je napisalo računalo koje za promjenu nije znalo
}

// potvrdeIza su mjerodavne potvrde koje u redoslijedu stoje iza promjene p:
// one koje su donesene bez znanja o njoj (prije) i ostale (poslije)
func (g gledateljKasnih) potvrdeIza(ctx context.Context, tx *sql.Tx, p PromjenaPrava) (prije, poslije []razmjena.PotvrdaPrava, err error) {
	sve, err := g.citajPotvrdeIza(ctx, tx, p)
	if err != nil || len(sve) == 0 {
		return nil, nil, err
	}
	slices.SortStableFunc(sve, func(a, b potvrdaIza) int { return cmp.Compare(a.mjesto, b.mjesto) })
	sve[0].ranije = sve[0].ranije || sve[0].nijeZnala()
	for _, d := range sve {
		if d.ranije {
			prije = append(prije, d.PotvrdaPrava)
		} else {
			poslije = append(poslije, d.PotvrdaPrava)
		}
	}
	return prije, poslije, nil
}

// nijeZnala: potvrda je potpisana uz izmjenu računala s ključem koje za promjenu
// tada nije znalo: prethodnica te izmjene starija je od promjene. Tako se zna i
// na računalu kojem je promjena stigla prije potvrde. Gleda se samo prva potvrda
// iza promjene, jer ju je ona zamijenila. Izmjena napisana puno prije potpisa ne
// broji se: promjena je mogla stići između.
func (d potvrdaIza) nijeZnala() bool {
	napisana, ima := ledger.VrijemeOznake(d.uz.String)
	return d.uz.Valid && ima && d.Kad.Sub(napisana) < najviseDoPotpisa
}

// najviseDoPotpisa: izmjena na računalu s ključem i njezina potvrda nastaju u
// istoj transakciji
const najviseDoPotpisa = 10 * time.Second

// bezZnanja je oznaka izmjene o kojoj je potvrda o, kad ju je napisalo isto
// računalo koje je potvrdu potpisalo, a prethodnica joj je starija od promjene v
const bezZnanja = `(SELECT w.version_id FROM record_versions w
	WHERE w.version_id = CASE WHEN json_valid(o.payload) THEN o.payload ->> '$.versionId' END
		AND w.node_id = o.payload ->> '$.racunalo' AND w.supersedes < v.version_id)`

// citajPotvrdeIza čita mjerodavne potvrde koje stoje iza promjene p
func (g gledateljKasnih) citajPotvrdeIza(ctx context.Context, tx *sql.Tx, p PromjenaPrava) ([]potvrdaIza, error) {
	od := razmjena.PrefiksPotvrda(p.Entitet, p.Zapis)
	do := od[:len(od)-1] + ";" // kao u valjaneOdluke
	var out []potvrdaIza
	err := citajRedove(ctx, tx, `SELECT o.version_id, o.payload, o.rowid < v.rowid, `+bezZnanja+`
		FROM record_versions o JOIN record_versions v ON v.version_id = ?
		WHERE o.entity = ? AND o.entity_id >= ? AND o.entity_id < ? AND (? OR o.node_id = ?)`,
		[]any{p.VersionID, EntityPotvrdePrava, od, do, g.sve, g.cvor}, func(rows *sql.Rows) error {
			var id, sadrzaj string
			var d potvrdaIza
			err := rows.Scan(&id, &sadrzaj, &d.ranije, &d.uz)
			var ok bool
			d.PotvrdaPrava, ok = procitajOdluku(id, sadrzaj, g.kljuc)
			d.mjesto = mjestoOdluke(d.PotvrdaPrava)
			if err == nil && ok && d.Odluka == razmjena.OdlukaPotvrdeno && d.mjesto > p.VersionID {
				out = append(out, d)
			}
			return err
		})
	return out, err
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
	kljuc, err := kljucMreze(ctx, tx)
	var nadjene []PromjenaPrava
	if err == nil {
		nadjene, err = kasnePromjene(ctx, tx, rec, potpis, kljuc)
		nadjene = slices.DeleteFunc(nadjene, func(p PromjenaPrava) bool { return p.VersionID != versionID })
	}
	if err == nil && len(nadjene) == 0 {
		nadjene, err = citajPromjenePrava(ctx, tx, `p.version_id = ? AND p.stanje = ?`, versionID, PravaCeka)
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
	err := oduzimanjeMozeProci(ctx, tx, rec, potpis, p.racun)
	r := &UserRepository{rec: rec, potpis: potpis, potvrdio: tko, cekaDuznost: cekaOsimOpoziva}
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

// oduzimanjeMozeProci: primljene izmjene računa uspoređene su s odlukama
// (pregledajPrijeIzmjene), a na zapisima oduzimanja z ne čeka ništa osim opoziva
func oduzimanjeMozeProci(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, z *oduzimanjaRacuna) error {
	err := pregledajPrijeIzmjene(ctx, tx, rec, potpis, z.id)
	for _, o := range z.sva {
		if err == nil {
			err = cekaOsimOpoziva(ctx, tx, o.entitet, o.zapis)
		}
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
	sad, err := vrijemeNoveIzmjene(ctx, tx, id)
	if err == nil {
		_, err = tx.ExecContext(ctx, `UPDATE users SET is_global_admin = is_global_admin AND NOT ?, is_active = is_active AND NOT ?, updated_at = ?
			WHERE id = ?`, boolToInt(zastavicu), boolToInt(iskljuci), sad, id)
	}
	if err != nil {
		return err
	}
	u, err := getUserTx(ctx, tx, id)
	if err == nil {
		_, err = r.zapisi(ctx, tx, EntityUsers, id, versionOfUser(u))
	}
	return err
}
