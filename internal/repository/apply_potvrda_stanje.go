package repository

// Stanje prava zapisa iz knjige i odluka potpisanih ključem mreže (Odluke
// (30. 10. 2026.), dopuna 16). Kad za račun ili dužnost u knjizi postoji
// barem jedna valjana odluka, prava koja vrijede ne računaju se prema
// površini ovog računala, nego iz cijele povijesti zapisa, redom oznaka
// verzija (izracunajStanje):
//
//   - potvrđena verzija (i potvrda verzije koje u knjizi nema, npr. nakon
//     sažimanja ili prije nego što je stigla) postavlja prava iz potvrde;
//     promjene prije nje koje su čekale su zamijenjene; odluka o verziji s
//     oznakom iz budućnosti stoji na vremenu odluke (mjestoOdluke), bila ta
//     verzija u knjizi ili ne;
//   - verzija napisana na ovom računalu (prava_vlastite) ovdje vrijedi kao
//     potvrđena, dok o njoj nije potpisano drukčije; na računalu s ključem
//     mreže vrijedi s pravima s kojima će je potpisati, a promjena s drugog
//     računala koja čeka ostaje na popisu (apply_potvrda_vlastite.go);
//   - odbijena verzija ne mijenja ništa, a ni verzija s istim pravima između
//     istih dviju potvrda (odbijanje je preneseno), i kad je napisana na
//     ovom računalu;
//   - verzija koja prema pravima koja vrijede ne mijenja prava vrijedi, ali
//     ne zamjenjuje promjenu koja prije nje čeka;
//   - ostale čekaju.
//
// Opoziv dužnosti ne ide ovim redom, nego je konačan (apply_duznost_opoziv.go).
//
// Na površinu ide zadnja živa verzija s pravima koja vrijede; zapisa kojem
// prava ne vrijede ili je obrisan na površini nema. Isti skup verzija i
// odluka zato daje istu površinu kojim god redom stigao, i na računalu koje
// je tek ušlo u mrežu. Tablica prava_na_potvrdi za takav zapis samo
// prikazuje izračun (zapisiIshode).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/razmjena"
)

// ishodVerzije je što izračun stanja kaže o jednoj verziji zapisa
type ishodVerzije struct {
	v            ledger.Version
	prije, prava string // prava koja su vrijedila prije verzije i prava u njoj
	uzPotpis     string // prava s kojima će je računalo s ključem potpisati (vlastitaPrava); inače prazno
	// stanje je PravaCeka, PravaPotvrdeno, PravaOdbijeno ili
	// PravaZamijenjeno; prazno kad verzija ne mijenja prava ili je vlastita
	stanje    string
	promjena  promjenaPrava          // što mijenja prema pravima prije nje
	odluka    *razmjena.PotvrdaPrava // potpisana odluka koja o njoj odlučuje
	preneseno bool                   // odbijanje je preneseno s verzije istih prava
}

// zaPopis: ishod ide na popis promjena prava
func (i ishodVerzije) zaPopis() bool {
	return i.stanje != "" && (i.stanje != PravaPotvrdeno || len(i.promjena.promjene) > 0)
}

// stanjePrava je stanje zapisa izračunato iz knjige i odluka
type stanjePrava struct {
	prava   string          // prava koja vrijede; prazno kad zapisa nema
	tocka   string          // mjesto zadnje potvrde ili vlastite verzije u redoslijedu
	izvor   string          // oznaka zadnje verzije s kojom ta prava vrijede
	zadnja  *ledger.Version // zadnja živa verzija koja se da pročitati
	opoziv  string          // oznaka opoziva po kojem je dužnost opozvana; prazno kad nije
	verzije []ishodVerzije
	odluke  odlukeZapisa
	// zastarjele su prijave na račun sa starim podacima (poIzmjeni). O pravima
	// ne odlučuju, ali kažu na što se nastavlja verzija napisana poslije njih.
	zastarjele []ledger.Version
}

// naPovrsini je verzija koja stoji na površini; false kad zapisa ne treba
// biti
func (s stanjePrava) naPovrsini(o ogradaPrava) (ledger.Version, bool, error) {
	if !zivaPrava(s.prava) || s.zadnja == nil {
		return ledger.Version{}, false, nil
	}
	v, err := o.sPravima(*s.zadnja, s.prava)
	return v, err == nil, err
}

// postavi su nova prava od potvrde ili vlastite verzije versionID, na mjestu
// mjesto u redoslijedu; promjene prije koje su čekale su zamijenjene
func (s *stanjePrava) postavi(mjesto, versionID, prava string) {
	s.prava, s.tocka, s.izvor = prava, mjesto, versionID
	for i := range s.verzije {
		if s.verzije[i].stanje == PravaCeka {
			s.verzije[i].stanje = PravaZamijenjeno
		}
	}
}

// vrijedi su nova prava od vlastite verzije versionID računala s ključem koja
// čeka potpis; ne čekaju više samo promjene s istim pravima
func (s *stanjePrava) vrijedi(versionID, prava string) {
	s.prava, s.izvor = prava, versionID
	for i := range s.verzije {
		if s.verzije[i].stanje == PravaCeka && s.verzije[i].prava == prava {
			s.verzije[i].stanje = PravaZamijenjeno
		}
	}
}

// ishod je ishod verzije versionID; false kad je u izračunu nema
func (s stanjePrava) ishod(versionID string) (ishodVerzije, bool) {
	for _, i := range s.verzije {
		if i.v.VersionID == versionID {
			return i, true
		}
	}
	return ishodVerzije{}, false
}

// odluceno: o verziji versionID postoji potpisana odluka
func (s stanjePrava) odluceno(versionID string) bool {
	if i, ima := s.ishod(versionID); ima {
		return i.odluka != nil
	}
	return s.odluke.odbijena(versionID)
}

// izracun je izračun stanja jednog zapisa
type izracun struct {
	o         ogradaPrava
	id        string
	uprava    func() (bool, error) // upravaRacuna
	odluke    odlukeZapisa
	vlastite  map[string]bool
	kljucem   *vlastitaPrava                           // na računalu s ključem: vlastita verzija koja čeka potpis
	potvrde   []string                                 // oznake potvrđenih verzija, redom; iste na svakom računalu
	odbijenja map[int]map[string]razmjena.PotvrdaPrava // po razdoblju između potvrda: prava → odbijanje
}

// izracunajStanje računa stanje zapisa iz njegovih verzija (redom, samo one
// s ispravnom oznakom), odluka i vlastitih verzija; kljucem je vlastita
// verzija računala s ključem koja čeka potpis (nil kad je nema)
func izracunajStanje(ctx context.Context, tx *sql.Tx, o ogradaPrava, entitet, id string, odluke odlukeZapisa, vlastite map[string]bool, kljucem *vlastitaPrava) (stanjePrava, error) {
	sve, err := sveVerzijeTx(ctx, tx, entitet, id)
	if err != nil {
		return stanjePrava{}, err
	}
	verzije, zastarjele := poIzmjeni(entitet, sve)
	z := izracun{o: o, id: id, uprava: upravaRacuna(ctx, tx, id), odluke: odluke, vlastite: vlastite, kljucem: kljucem}
	if odluke.uzUpravu {
		z.uprava = imaUpravu
	}
	racunaj := z.redom
	if entitet == EntityDuties {
		racunaj = z.stanjeDuznosti
	}
	s, err := racunaj(ctx, tx, verzije)
	s.zastarjele = zastarjele
	return s, err
}

// redom računa stanje iz verzija i potvrda redom mjesta
func (z izracun) redom(ctx context.Context, tx *sql.Tx, verzije []ledger.Version) (stanjePrava, error) {
	z.pripremi(verzije)
	s := stanjePrava{odluke: z.odluke}
	for _, d := range z.dogadjaji(verzije) {
		if d.v == nil {
			s.postavi(d.id, d.verzija, d.potvrda.Prava)
			continue
		}
		if err := z.korak(ctx, tx, &s, *d.v); err != nil {
			return s, err
		}
	}
	return s, nil
}

// dogadjaj je verzija iz knjige ili potvrda verzije koje u knjizi nema; id
// je mjesto u redoslijedu, a verzija njezina oznaka
type dogadjaj struct {
	id, verzija string
	v           *ledger.Version
	potvrda     razmjena.PotvrdaPrava
}

// dogadjaji su verzije i potvrde verzija kojih u knjizi nema, redom mjesta
func (z *izracun) dogadjaji(verzije []ledger.Version) []dogadjaj {
	ima := map[string]bool{}
	out := make([]dogadjaj, 0, len(verzije))
	for i := range verzije {
		ima[verzije[i].VersionID] = true
		out = append(out, dogadjaj{id: z.mjesto(verzije[i]), verzija: verzije[i].VersionID, v: &verzije[i]})
	}
	for id, p := range z.odluke.potvrde {
		if !ima[id] && !z.odluke.odbijena(id) {
			out = append(out, dogadjaj{id: mjestoOdluke(p), verzija: id, potvrda: p})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return a.id < b.id || a.id == b.id && a.verzija < b.verzija
	})
	return out
}

// mjesto je mjesto verzije u redoslijedu: njezina oznaka, a kad je o njoj
// odlučeno, mjesto odluke
func (z *izracun) mjesto(v ledger.Version) string {
	if p, tocna := z.odluke.tocna(v); tocna {
		return mjestoOdluke(p)
	}
	return v.VersionID
}

// mjestoOdluke je mjesto odluke u redoslijedu: oznaka verzije o kojoj je.
// Verzija napisana dok je sat bio kriv može nositi oznaku iz budućnosti;
// kad je ta dalje od ledger.NajviseIzaPrethodne ispred vremena odluke, odluka
// stoji na vremenu odluke, da ne nadjača ono što je o pravima odlučeno poslije
// nje. Do te granice nova verzija staje iza prethodne, pa se mjesto ne seli.
// Tako je i dok je ta verzija u knjizi: jedno je računalo može obrisati kao
// neispravnu, a drugo zadržati i poslije vratiti. Vrijeme odluke je u potpisu
// (na sekundu, odbačenih dijelova), pa je mjesto isto na svakom računalu.
// Današnji program odluku o takvoj verziji ne potpisuje (provjeriSatOdluke);
// ovo vrijedi za ranije potpisane.
func mjestoOdluke(p razmjena.PotvrdaPrava) string {
	kad := p.Kad.Truncate(time.Second)
	t, ima := ledger.VrijemeOznake(p.VersionID)
	if !ima || t.Before(kad.Add(ledger.NajviseIzaPrethodne+time.Second)) {
		return p.VersionID
	}
	_, mjesto := ledger.OznakeGranice(kad.Add(-ledger.NajviseUnaprijed)) // najveća oznaka s vremenom kad
	return mjesto
}

// pripremi skuplja potvrde koje vrijede i odbijanja po razdobljima između
// njih. Vlastite verzije razdoblja ne dijele: drugo računalo za njih ne zna,
// a odbijanje mora svugdje pokriti iste verzije.
func (z *izracun) pripremi(verzije []ledger.Version) {
	ima := make(map[string]ledger.Version, len(verzije))
	for _, v := range verzije {
		ima[v.VersionID] = v
		if p, tocna := z.odluke.tocna(v); tocna && p.Odluka == razmjena.OdlukaPotvrdeno {
			z.potvrde = append(z.potvrde, mjestoOdluke(p))
		}
	}
	z.potvrdeBezVerzije(ima)
	z.odbijenjaPoRazdobljima(ima)
}

// potvrdeBezVerzije dodaje potvrde verzija kojih u knjizi nema, osim onih o
// kojima postoji i odbijanje, i slaže potvrde redom
func (z *izracun) potvrdeBezVerzije(ima map[string]ledger.Version) {
	for id, p := range z.odluke.potvrde {
		if _, u := ima[id]; !u && !z.odluke.odbijena(id) {
			z.potvrde = append(z.potvrde, mjestoOdluke(p))
		}
	}
	sort.Strings(z.potvrde)
}

// odbijenjaPoRazdobljima bilježi odbijena prava po razdobljima između
// potvrda; odluka o drugom sadržaju iste verzije ne vrijedi
func (z *izracun) odbijenjaPoRazdobljima(ima map[string]ledger.Version) {
	z.odbijenja = map[int]map[string]razmjena.PotvrdaPrava{}
	for id, p := range z.odluke.odbijanja {
		if v, u := ima[id]; !u || razmjena.OtisakVerzije(v.Archived, v.Payload) == p.Otisak {
			z.odbij(mjestoOdluke(p), p)
		}
	}
}

// odbij bilježi odbijena prava u razdoblju mjesta versionID
func (z *izracun) odbij(versionID string, p razmjena.PotvrdaPrava) {
	r := z.razdoblje(versionID)
	if z.odbijenja[r] == nil {
		z.odbijenja[r] = map[string]razmjena.PotvrdaPrava{}
	}
	z.odbijenja[r][p.Prava] = p
}

// razdoblje je broj potvrda do verzije versionID, s njom
func (z *izracun) razdoblje(versionID string) int {
	return sort.Search(len(z.potvrde), func(i int) bool { return z.potvrde[i] > versionID })
}

// preneseno je odbijanje istih prava iz razdoblja verzije versionID
func (z *izracun) preneseno(versionID, prava string) (razmjena.PotvrdaPrava, bool) {
	p, ima := z.odbijenja[z.razdoblje(versionID)][prava]
	return p, ima
}

// postavlja: verzija s pravima prava napisana je na ovom računalu, a ta prava
// nisu odbijena, pa ovdje vrijedi kao potvrđena
func (z *izracun) postavlja(versionID, prava string) bool {
	_, odbijena := z.preneseno(versionID, prava)
	return z.vlastite[versionID] && !odbijena
}

// korak odlučuje o jednoj verziji i mijenja stanje
func (z *izracun) korak(ctx context.Context, tx *sql.Tx, s *stanjePrava, v ledger.Version) error {
	prava, citljivo := z.o.prava(v)
	s.zadnjaZiva(v, citljivo)
	prije := s.prava
	if z.kljucem != nil && z.kljucem.v.VersionID == v.VersionID {
		s.vrijedi(v.VersionID, z.kljucem.prava)
		s.verzije = append(s.verzije, ishodVerzije{v: v, prije: prije, prava: prava, uzPotpis: z.kljucem.prava})
		return nil
	}
	odluka, tocna := z.odluke.tocna(v)
	i, err := z.odluciVerziju(ctx, tx, s, v, prava, citljivo, tocna)
	i.prije, i.prava = prije, prava
	if tocna && odluka.Odluka == razmjena.OdlukaPotvrdeno {
		s.postavi(mjestoOdluke(odluka), v.VersionID, odluka.Prava)
	}
	s.verzije = append(s.verzije, i)
	return err
}

// zadnjaZiva pamti verziju kao zadnju živu koja se da pročitati; zadnja je
// po oznaci, a ne po mjestu odluke
func (s *stanjePrava) zadnjaZiva(v ledger.Version, citljivo bool) {
	if citljivo && !v.Archived && (s.zadnja == nil || v.VersionID > s.zadnja.VersionID) {
		s.zadnja = &v
	}
}

// odluciVerziju je ishod verzije. Verzija s istim pravima kakva vrijede
// ništa ne mijenja, pa se pravila ni ne gledaju (npr. prijava, koja piše
// verziju računa jednom na dan).
func (z *izracun) odluciVerziju(ctx context.Context, tx *sql.Tx, s *stanjePrava, v ledger.Version, prava string, citljivo, tocna bool) (ishodVerzije, error) {
	if !tocna && citljivo && prava == s.prava && !z.postavlja(v.VersionID, prava) {
		s.izvor = v.VersionID
		return ishodVerzije{v: v}, nil
	}
	p, err := z.o.promjenaOd(ctx, tx, z.id, s.prava, v, z.upravaZaOpis(v.VersionID, tocna))
	if err != nil {
		return ishodVerzije{v: v}, err
	}
	return z.razvrstaj(s, v, prava, citljivo, p), nil
}

// upravaZaOpis kaže gleda li se promjena kao na računu s upravom. Odbijena se
// tako opisuje i kad uprave više nema, da se među odlukama vidi što je odbijeno.
func (z *izracun) upravaZaOpis(versionID string, tocna bool) func() (bool, error) {
	if tocna && z.odluke.odbijena(versionID) {
		return imaUpravu
	}
	return z.uprava
}

// imaUpravu je uprava računa kad se zna da je ima ili da ju je imao
func imaUpravu() (bool, error) { return true, nil }

// razvrstaj je ishod verzije koja možda mijenja prava (p); vlastita
// postavlja prava (postavlja), a ona bez promjene ih preuzima
func (z *izracun) razvrstaj(s *stanjePrava, v ledger.Version, prava string, citljivo bool, p promjenaPrava) ishodVerzije {
	i := ishodVerzije{v: v, promjena: p}
	odluka, tocna := z.odluke.tocna(v)
	odbijena, prenesena := z.preneseno(v.VersionID, prava)
	switch {
	case tocna:
		i.stanje, i.odluka = odluka.Odluka, &odluka
	case z.postavlja(v.VersionID, prava):
		s.postavi(v.VersionID, v.VersionID, prava)
	case prenesena:
		i.stanje, i.odluka, i.preneseno = PravaOdbijeno, &odbijena, true
	case len(p.promjene) > 0:
		i.stanje = PravaCeka
	case citljivo:
		s.prava, s.izvor = prava, v.VersionID
	}
	return i
}

// ---- zapis izračuna za stranicu ----

// zapisiIshode upisuje izračun zapisa u tablicu prava_na_potvrdi: promjene
// koje čekaju, odluke i zamijenjene, a ostale retke zapisa briše. Vrijeme
// kad je promjena stigla ostaje od prvog upisa.
func zapisiIshode(ctx context.Context, tx *sql.Tx, entitet, id string, s stanjePrava) error {
	var err error
	upit := `DELETE FROM prava_na_potvrdi WHERE entity = ? AND entity_id = ? AND version_id NOT IN ('-'`
	zadrzi := []any{entitet, id}
	for _, i := range s.verzije {
		if err == nil && i.zaPopis() {
			err = zapisiIshod(ctx, tx, entitet, i)
			upit, zadrzi = upit+`, ?`, append(zadrzi, i.v.VersionID)
		}
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, upit+`)`, zadrzi...)
	}
	return err
}

func zapisiIshod(ctx context.Context, tx *sql.Tx, entitet string, i ishodVerzije) error {
	var odlucio string
	var odluceno sql.NullTime
	preneseno := i.preneseno
	if i.odluka != nil {
		odlucio, odluceno = opisOdluke(ctx, tx, *i.odluka), sql.NullTime{Time: i.odluka.Kad.UTC(), Valid: true}
		preneseno = preneseno || i.odluka.Nacin == razmjena.NacinStanje
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO prava_na_potvrdi (version_id, entity, entity_id, node_id, racun, promjene,
		otisak, preneseno, stanje, stiglo, odlucio, odluceno) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (version_id) DO UPDATE SET racun = excluded.racun, promjene = excluded.promjene, otisak = excluded.otisak,
			preneseno = excluded.preneseno, stanje = excluded.stanje, odlucio = excluded.odlucio, odluceno = excluded.odluceno`,
		i.v.VersionID, entitet, i.v.EntityID, i.v.NodeID, i.promjena.racun, strings.Join(i.promjena.promjene, razmakPromjena),
		i.promjena.otisak, boolToInt(preneseno), i.stanje, time.Now().UTC(), odlucio, odluceno)
	return err
}

// opisOdluke je tko je i gdje odlučio, za stranicu: osoba i računalo s
// ključem mreže, ili samo računalo kad je to izmjena ili stanje s njega
func opisOdluke(ctx context.Context, tx *sql.Tx, p razmjena.PotvrdaPrava) string {
	racunalo := p.Racunalo
	if err := tx.QueryRowContext(ctx, `SELECT name FROM peers WHERE node_id = ? AND name != ''`, p.Racunalo).Scan(&racunalo); err != nil {
		racunalo = p.Racunalo // ime računala nije nužno; ostaje oznaka iz potvrde
	}
	switch {
	case p.Potvrdio != "":
		return p.Potvrdio + ", na računalu s ključem mreže (" + racunalo + ")"
	case p.Nacin == razmjena.NacinStanje:
		return "stanje na računalu s ključem mreže (" + racunalo + ")"
	}
	return "izmjena na računalu s ključem mreže (" + racunalo + ")"
}

// ---- verzije iz knjige u transakciji ----

// verzijeZapisaTx su verzije koje odlučuju o zapisu, redom oznaka: samo one
// koje idu na površinu (ideNaPovrsinu), a za račun bez zastarjelih
// (poIzmjeni). Sadržaj je onakav kakav je u knjizi.
func verzijeZapisaTx(ctx context.Context, tx *sql.Tx, entitet, id string) ([]ledger.Version, error) {
	sve, err := sveVerzijeTx(ctx, tx, entitet, id)
	vrijede, _ := poIzmjeni(entitet, sve)
	return vrijede, err
}

// sveVerzijeTx su verzije zapisa redom oznaka, samo one koje idu na površinu
// (ideNaPovrsinu), a za račun i zastarjele
func sveVerzijeTx(ctx context.Context, tx *sql.Tx, entitet, id string) ([]ledger.Version, error) {
	var out []ledger.Version
	err := citajRedove(ctx, tx, `SELECT version_id, node_id, supersedes, archived, payload, created_at, schema_version, channel
		FROM record_versions WHERE entity = ? AND entity_id = ? AND `+ledger.UvjetVremena("created_at")+` ORDER BY version_id`, []any{entitet, id}, func(rows *sql.Rows) error {
		v := ledger.Version{Entity: entitet, EntityID: id}
		var sadrzaj string
		err := rows.Scan(&v.VersionID, &v.NodeID, &v.Supersedes, &v.Archived, &sadrzaj, &v.CreatedAt, &v.SchemaVersion, &v.Channel)
		v.Payload = json.RawMessage(sadrzaj)
		if err == nil && ideNaPovrsinu(v) {
			out = append(out, v)
		}
		return err
	})
	return out, err
}

// citacRedaka je baza ili transakcija iz koje se čitaju retci
type citacRedaka interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// citajRedove čita retke upita i svaki predaje funkciji red, dok ne javi
// grešku
func citajRedove(ctx context.Context, q citacRedaka, upit string, args []any, red func(*sql.Rows) error) error {
	rows, err := q.QueryContext(ctx, upit, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for err == nil && rows.Next() {
		err = red(rows)
	}
	return errors.Join(err, rows.Err())
}

// zadnjaIspravnaTx je zadnja verzija zapisa koja po oznaci ide na površinu
func zadnjaIspravnaTx(ctx context.Context, tx *sql.Tx, entitet, id string) (ledger.Version, error) {
	verzije, err := verzijeZapisaTx(ctx, tx, entitet, id)
	if err == nil && len(verzije) == 0 {
		err = ledger.ErrNoVersion
	}
	if err != nil {
		return ledger.Version{}, err
	}
	return verzije[len(verzije)-1], nil
}

// ---- vlastite verzije ----

// vlastitaZadrzana je vrijednost stupca kljucem za vlastitu verziju koju preuzimanje
// ključa mreže nije potpisalo (zadrziVlastite): vrijedi kao da je s drugog računala
const vlastitaZadrzana = 2

// zapamtiVlastitu bilježi da je verziju računa ili dužnosti napisalo ovo
// računalo; kljucem kad pritom drži ključ mreže, pa je potpisuje samo
func zapamtiVlastitu(ctx context.Context, tx *sql.Tx, versionID string, kljucem bool) error {
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO prava_vlastite (version_id, kljucem) VALUES (?, ?)`, versionID, boolToInt(kljucem))
	return err
}

// odluceneKljucem bilježi da je računalo s ključem mreže potpisalo što treba
// od vlastitih verzija zapisa; javlja je li ijedna dosad vrijedila bez toga
func odluceneKljucem(ctx context.Context, tx *sql.Tx, entitet, id string) (bool, error) {
	r, err := tx.ExecContext(ctx, `UPDATE prava_vlastite SET kljucem = 1 WHERE kljucem = 0
		AND version_id IN (SELECT version_id FROM record_versions WHERE entity = ? AND entity_id = ?)`, entitet, id)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n > 0, err
}

// vlastiteVerzije su verzije zapisa koje je napisalo ovo računalo, bez zadržanih
// (vlastitaZadrzana)
func vlastiteVerzije(ctx context.Context, tx *sql.Tx, entitet, id string) (map[string]bool, error) {
	return oznakeVlastitih(ctx, tx, entitet, id, 1)
}

// vlastiteBezKljuca su vlastite verzije koje ovdje vrijede i bez potpisa:
// računalo nije držalo ključ mreže, pa odluku o njima čeka
func vlastiteBezKljuca(ctx context.Context, tx *sql.Tx, entitet, id string) (map[string]bool, error) {
	return oznakeVlastitih(ctx, tx, entitet, id, 0)
}

func oznakeVlastitih(ctx context.Context, tx *sql.Tx, entitet, id string, doKljucem int) (map[string]bool, error) {
	ids, err := idsOf(ctx, tx, `SELECT p.version_id FROM prava_vlastite p JOIN record_versions v ON v.version_id = p.version_id
		WHERE v.entity = ? AND v.entity_id = ? AND p.kljucem <= ?`, entitet, id, doKljucem)
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}
