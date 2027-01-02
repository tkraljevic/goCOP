package repository

// Potvrda promjene prava ključem mreže (Odluke (30. 10. 2026.), dopuna 16).
// Promjena prava ne potvrđuje se na svakom računalu, nego jednom, na
// računalu koje drži ključ mreže:
//
//   - izmjena računa ili dužnosti na tom računalu koja mijenja prava odmah
//     dobiva potvrdu potpisanu ključem mreže (potvrdiIzmjenu), pa vrijedi
//     svugdje čim stigne razmjenom;
//   - promjena s drugog računala na njemu čeka kao i drugdje, a globalni
//     administrator je ondje potvrđuje ili odbija; odluka se potpisuje
//     (odluciKljucem);
//   - potvrda je nov zapis u knjizi (EntityPotvrdePrava, zajednički kanal),
//     pa putuje razmjenom, paketom i arhivom kao i svaki drugi. Nosi
//     vrijednosti polja prava koja vrijede nakon odluke.
//
// Svako računalo potvrdu provjerava ključem mreže iz svoje mreže kad računa
// što vrijedi (valjaneOdluke), ne pri primjeni same potvrde, koja površinu
// nema. Što vrijedi računa se iz knjige (apply_potvrda_stanje.go), pa je
// svejedno stigne li potvrda prije ili poslije verzije; potvrda koja stigne
// poslije stavlja verziju na površinu (primijeniPotpisane, i u obnovi
// površine pri pokretanju). Primjena primljenog ni tada ne stvara novu
// verziju.
//
// Računalo koje nije u mreži odlučuje samo za sebe, kao do sada: tada nema
// ključa mreže kojim bi se odluka provjerila.

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/razmjena"
)

// EntityPotvrdePrava su odluke o promjenama prava potpisane ključem mreže
const EntityPotvrdePrava = "potvrde_prava"

// PotpisMreze potpisuje odluku o promjeni prava ključem mreže (peers.Service)
type PotpisMreze interface {
	DrziKljucMreze() bool
	PotpisiPotvrdu(razmjena.PotvrdaPrava) (razmjena.PotvrdaPrava, bool)
}

// Gdje se odlučuje o promjeni prava koja čeka na ovom računalu
const (
	OdlukaOvdje   = "ovdje"   // računalo nije u mreži: odluka vrijedi samo ovdje
	OdlukaKljucem = "kljucem" // računalo drži ključ mreže: odluka vrijedi svugdje
	OdlukaDrugdje = "drugdje" // odlučuje se na računalu s ključem mreže
)

// ErrOdlukaNaRacunaluSKljucem: računalo je u mreži, a ne drži ključ mreže
var ErrOdlukaNaRacunaluSKljucem = errors.New("promjene prava za cijelu mrežu potvrđuje ili odbija globalni administrator na računalu koje drži ključ mreže; " +
	"njegova odluka stigne ovamo razmjenom")

// NacinOdlukePrava kaže gdje se odlučuje o promjeni prava koja čeka na ovom
// računalu
func NacinOdlukePrava(ctx context.Context, baza *sql.DB, potpis PotpisMreze) (string, error) {
	return nacinOdluke(ctx, baza, potpis)
}

// drziKljuc: ovo računalo potpisuje ključem mreže
func drziKljuc(potpis PotpisMreze) bool { return potpis != nil && potpis.DrziKljucMreze() }

func nacinOdluke(ctx context.Context, q rowQuerier, potpis PotpisMreze) (string, error) {
	kljuc, err := kljucMreze(ctx, q)
	switch {
	case err != nil:
		return "", err
	case kljuc == nil:
		return OdlukaOvdje, nil
	case drziKljuc(potpis):
		return OdlukaKljucem, nil
	}
	return OdlukaDrugdje, nil
}

// kljucMreze je javni ključ mreže ovog računala; nil kad računalo nije u
// mreži
func kljucMreze(ctx context.Context, q rowQuerier) (ed25519.PublicKey, error) {
	var tekst string
	err := q.QueryRowContext(ctx, `SELECT public_key FROM network WHERE id = 1`).Scan(&tekst)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return razmjena.ParsePublicKey(tekst)
}

// ---- valjane odluke ----

// odlukeZapisa su valjane potpisane odluke o verzijama jednog zapisa, po
// oznaci verzije
type odlukeZapisa struct {
	potvrde, odbijanja map[string]razmjena.PotvrdaPrava
	upisane            map[string]string // oznaka verzije kojom je odluka upisana u knjigu, po potpisu
	uzUpravu           bool              // račun se računa kao da ima upravu, i kad joj je rok prošao (vlastitaBezUprave)
}

func (o odlukeZapisa) prazne() bool { return len(o.potvrde)+len(o.odbijanja) == 0 }

// odbijena: o verziji postoji potpisano odbijanje
func (o odlukeZapisa) odbijena(versionID string) bool {
	_, ima := o.odbijanja[versionID]
	return ima
}

// tocna je odluka o verziji v kad se otisak njezina sadržaja slaže s
// potpisanim; kad o njoj postoje i potvrda i odbijanje, vrijedi odbijanje
func (o odlukeZapisa) tocna(v ledger.Version) (razmjena.PotvrdaPrava, bool) {
	otisak := razmjena.OtisakVerzije(v.Archived, v.Payload)
	if p, ima := o.odbijanja[v.VersionID]; ima && p.Otisak == otisak {
		return p, true
	}
	p, ima := o.potvrde[v.VersionID]
	return p, ima && p.Otisak == otisak
}

// dodaj dodaje odluku; od dvije iste vrste o istoj verziji (npr. dva
// računala s ključem) ostaje kasnija, a uz isto vrijeme ona s većim
// potpisom, pa je izbor isti na svakom računalu
func (o *odlukeZapisa) dodaj(p razmjena.PotvrdaPrava) {
	m := o.potvrde
	if p.Odluka == razmjena.OdlukaOdbijeno {
		m = o.odbijanja
	}
	if q, ima := m[p.VersionID]; !ima || p.Kad.After(q.Kad) || p.Kad.Equal(q.Kad) && p.Potpis > q.Potpis {
		m[p.VersionID] = p
	}
}

// valjaneOdluke su odluke o zapisu entitet/zapis iz knjige, iz svih verzija
// zapisa potvrda, koje je potpisao ključ mreže
func valjaneOdluke(ctx context.Context, tx *sql.Tx, kljuc ed25519.PublicKey, entitet, zapis string) (odlukeZapisa, error) {
	o := odlukeZapisa{potvrde: map[string]razmjena.PotvrdaPrava{}, odbijanja: map[string]razmjena.PotvrdaPrava{}, upisane: map[string]string{}}
	od := razmjena.PrefiksPotvrda(entitet, zapis)
	do := od[:len(od)-1] + ";" // prvi niz iza svih koji počinju s od
	err := citajRedove(ctx, tx, `SELECT version_id, payload FROM record_versions WHERE entity = ? AND entity_id >= ? AND entity_id < ?`,
		[]any{EntityPotvrdePrava, od, do}, func(rows *sql.Rows) error {
			var id, sadrzaj string
			err := rows.Scan(&id, &sadrzaj)
			if p, ok := procitajOdluku(id, sadrzaj, kljuc); err == nil && ok && p.Entitet == entitet && p.Zapis == zapis {
				o.dodaj(p)
				if prva, ima := o.upisane[p.Potpis]; !ima || id < prva {
					o.upisane[p.Potpis] = id
				}
			}
			return err
		})
	return o, err
}

// procitajOdluku čita odluku iz sadržaja verzije i javlja vrijedi li
func procitajOdluku(versionID, sadrzaj string, kljuc ed25519.PublicKey) (razmjena.PotvrdaPrava, bool) {
	var p razmjena.PotvrdaPrava
	if json.Unmarshal([]byte(sadrzaj), &p) != nil {
		return p, false
	}
	return p, provjerenPotpis(versionID, sadrzaj, kljuc, p)
}

// ProvjeraPotvrde je provjera potvrde prava za razmjenu
// (peers.PrijaviSamostalne): vrijedi samo potvrda pod svojom oznakom koju je
// potpisao ključ mreže ovog računala. Tko je napisao verziju koja je nosi,
// svejedno je, i spomenik je i dalje nosi (valjaneOdluke). Potvrda potpisana
// dok je sat išao naprijed (odlukaIzBuducnosti) ne vrijedi dok joj ne dođe
// vrijeme, kao ni verzija. Vraća je u obliku u kojem je piše računalo s
// ključem. Izvan mreže ne vrijedi nijedna.
func ProvjeraPotvrde(baza *sql.DB) func(context.Context, ledger.Version) (json.RawMessage, bool) {
	return func(ctx context.Context, v ledger.Version) (json.RawMessage, bool) {
		var p razmjena.PotvrdaPrava
		if json.Unmarshal(v.Payload, &p) != nil || p.ID != v.EntityID {
			return nil, false
		}
		kljuc, err := kljucMreze(ctx, baza)
		if err != nil {
			log.Printf("razmjena: potvrda prava %.80q nije provjerena: %v", v.EntityID, err)
		}
		if kljuc == nil || !p.Vrijedi(kljuc) || odlukaIzBuducnosti(p) {
			return nil, false
		}
		b, err := json.Marshal(p.UIzdanomObliku())
		return b, err == nil
	}
}

// Vrijeme odluke razmjena gleda i u verziji koju je napisalo drugo računalo:
// starije ju je izdanje programa moglo preuzeti bez te provjere.
func init() { ledger.PostaviVrijemeZapisa(EntityPotvrdePrava, vrijemePotvrde) }

// vrijemePotvrde je vrijeme odluke koju verzija nosi; nulto kad se ne da
// pročitati
func vrijemePotvrde(v ledger.Version) time.Time {
	var p razmjena.PotvrdaPrava
	if json.Unmarshal(v.Payload, &p) != nil {
		return time.Time{}
	}
	return p.Kad
}

// odlukaIzBuducnosti: vrijeme odluke je dalje ispred sata nego što se prima i
// vrijeme verzije. Kad bi takva odluka ušla u knjigu, računalo s ključem ne bi
// moglo potpisati novu o istom zapisu ni kad mu se sat popravi (ErrSatOdluke).
func odlukaIzBuducnosti(p razmjena.PotvrdaPrava) bool {
	return p.Kad.After(ledger.Sada().Add(ledger.NajviseUnaprijed))
}

// najviseProvjera je koliko se ishoda provjere potpisa pamti; preko toga
// pamćenje kreće ispočetka (var samo zbog testa)
var najviseProvjera = 100_000

// provjerenePotvrde su ishodi provjere potpisa po verziji zapisa potvrde,
// njezinu sadržaju i ključu mreže. Sadržaj verzije u knjizi se ne mijenja,
// pa se isti potpis ne provjerava pri svakom izračunu (i mnoštvo lažnih
// potvrda troši procesor samo jednom).
var provjerenePotvrde = struct {
	sync.Mutex
	ishodi map[string]bool
}{ishodi: map[string]bool{}}

func provjerenPotpis(versionID, sadrzaj string, kljuc ed25519.PublicKey, p razmjena.PotvrdaPrava) bool {
	h := sha256.Sum256([]byte(sadrzaj))
	k := versionID + "|" + hex.EncodeToString(kljuc) + "|" + hex.EncodeToString(h[:])
	provjerenePotvrde.Lock()
	ishod, zna := provjerenePotvrde.ishodi[k]
	provjerenePotvrde.Unlock()
	if zna {
		return ishod
	}
	ishod = p.Vrijedi(kljuc)
	provjerenePotvrde.Lock()
	defer provjerenePotvrde.Unlock()
	if len(provjerenePotvrde.ishodi) >= najviseProvjera {
		provjerenePotvrde.ishodi = map[string]bool{}
	}
	provjerenePotvrde.ishodi[k] = ishod
	return ishod
}

// ---- prijelaz ----

// entitetPrijelaza je entitet u potvrdi prijelaza; zapis je ključ mreže
const entitetPrijelaza = "mreza"

// oznakaPrijelaza stoji umjesto oznake verzije u potvrdi prijelaza
const oznakaPrijelaza = "prijelaz"

// prijelazGotov: računalo s ključem mreže potpisalo je prijelaz. Do tada ono
// prava od prije potvrda ključem mreže još nije potpisalo, pa zapis bez
// potpisane odluke vrijedi kako je na površini ovog računala. Nakon
// prijelaza i takav zapis dobiva prava iz knjige: ono što računalo s ključem
// ima, a iz knjige ne bi slijedilo, potpisano je prije prijelaza.
func prijelazGotov(ctx context.Context, tx *sql.Tx, kljuc ed25519.PublicKey) (bool, error) {
	o, err := valjaneOdluke(ctx, tx, kljuc, entitetPrijelaza, razmjena.PublicKeyString(kljuc))
	_, ima := o.potvrde[oznakaPrijelaza]
	return ima, err
}

// potpisiPrijelaz zapisuje potvrdu prijelaza, potpisanu ključem mreže
func potpisiPrijelaz(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, kljuc ed25519.PublicKey) error {
	p, ok := potpis.PotpisiPotvrdu(razmjena.PotvrdaPrava{Odluka: razmjena.OdlukaPotvrdeno, VersionID: oznakaPrijelaza,
		Entitet: entitetPrijelaza, Zapis: razmjena.PublicKeyString(kljuc), Nacin: razmjena.NacinStanje})
	if !ok {
		return razmjena.ErrBezKljucaMreze
	}
	_, err := rec.RecordPotpisan(ctx, tx, EntityPotvrdePrava, p.ID, p)
	return err
}

// ---- stanje zapisa na površini ----

// stanjeIzKnjige je stanje zapisa izračunato iz knjige; false kad o njemu
// ne odlučuju potpisane odluke, pa vrijedi usporedba s površinom: računalo
// nije u mreži, ili o zapisu nema odluke, a računalo s ključem još nije
// potpisalo prijelaz (prijelazGotov)
func stanjeIzKnjige(ctx context.Context, tx *sql.Tx, o ogradaPrava, entitet, id string) (stanjePrava, bool, error) {
	odluke, mjerodavno, err := odlukeZaStanje(ctx, tx, entitet, id)
	var vlastite map[string]bool
	if err == nil && mjerodavno {
		vlastite, err = vlastiteBezKljuca(ctx, tx, entitet, id)
	}
	if err != nil || !mjerodavno {
		return stanjePrava{}, false, err
	}
	s, err := izracunajStanje(ctx, tx, o, entitet, id, odluke, vlastite, nil)
	if err == nil {
		s, err = uzVlastituKljucem(ctx, tx, o, entitet, id, odluke, vlastite, s)
	}
	return s, err == nil, err
}

// uzVlastituKljucem: na računalu s ključem mreže vlastita verzija koja čeka
// potpis vrijedi već prije njega, s pravima kakva će potpis nositi; promjene
// s drugih računala koje čekaju ostaju na popisu
func uzVlastituKljucem(ctx context.Context, tx *sql.Tx, o ogradaPrava, entitet, id string, odluke odlukeZapisa, vlastite map[string]bool, s stanjePrava) (stanjePrava, error) {
	sve, err := vlastiteVerzije(ctx, tx, entitet, id)
	for v := range vlastite {
		delete(sve, v)
	}
	var z vlastitaPrava
	if err == nil && s.vlastitaZaPotpis(sve) != nil {
		z, err = zaPotpis(ctx, tx, entitet, id, odluke, sve)
	}
	if err != nil || z.v == nil {
		return s, err
	}
	return izracunajStanje(ctx, tx, o, entitet, id, odluke, vlastite, &z)
}

// odlukeZaStanje su valjane odluke o zapisu i javlja odlučuju li one: u
// mreži, kad ih ima ili je prijelaz potpisan
func odlukeZaStanje(ctx context.Context, tx *sql.Tx, entitet, id string) (odlukeZapisa, bool, error) {
	kljuc, err := kljucMreze(ctx, tx)
	if err != nil || kljuc == nil {
		return odlukeZapisa{}, false, err
	}
	odluke, err := valjaneOdluke(ctx, tx, kljuc, entitet, id)
	mjerodavno := !odluke.prazne()
	if err == nil && !mjerodavno {
		mjerodavno, err = prijelazGotov(ctx, tx, kljuc)
	}
	return odluke, mjerodavno, err
}

// stanjeZaStranicu je stanjeIzKnjige koje izračun usput upiše za stranicu
func stanjeZaStranicu(ctx context.Context, tx *sql.Tx, o ogradaPrava, entitet, id string) (stanjePrava, bool, error) {
	s, mjerodavno, err := stanjeIzKnjige(ctx, tx, o, entitet, id)
	if err == nil && mjerodavno {
		err = zapisiIshode(ctx, tx, entitet, id, s)
	}
	return s, mjerodavno, err
}

// poOdlukama je verzija zapisa koja ide na površinu po stanju iz knjige, i
// ide li (spomenik kad zapis treba maknuti); treći ishod javlja odlučuju li
// o zapisu potpisane odluke. Izračun se upisuje i za stranicu. Račun koji se
// preskače (preskociRacun) ostaje na površini i na popisu kakav jest.
func poOdlukama(ctx context.Context, tx *sql.Tx, entitet, id string) (ledger.Version, bool, bool, error) {
	if preskoci, err := preskociRacun(ctx, tx, entitet, id); err != nil || preskoci {
		return ledger.Version{}, false, true, err
	}
	o := ogradePrava[entitet]
	s, mjerodavno, err := stanjeZaStranicu(ctx, tx, o, entitet, id)
	if err != nil || !mjerodavno {
		return ledger.Version{}, false, mjerodavno, err
	}
	v, ide, err := naPovrsiniPoStanju(ctx, tx, o, entitet, id, s)
	return v, ide, true, err
}

// naPovrsiniPoStanju je verzija koja po stanju ide na površinu, ili
// spomenik kad zapis s površine treba maknuti
func naPovrsiniPoStanju(ctx context.Context, tx *sql.Tx, o ogradaPrava, entitet, id string, s stanjePrava) (ledger.Version, bool, error) {
	v, ide, err := s.uzTragIsteka(ctx, tx, o)
	switch {
	case err != nil:
		// prava iz potvrde ne daju se upisati u verziju; površina ostaje
		log.Printf("razmjena: stanje prava za %.80q/%.80q ne da se složiti: %v", entitet, id, err)
		return v, false, nil
	case !ide && s.zadnja == nil && zivaPrava(s.prava):
		// prava su potvrđena, a nema verzije po kojoj bi se zapis složio
		// (npr. obrisana je kao neispravna): ono što je na površini ostaje
		return v, false, nil
	case !ide:
		makni, err := trebaMaknuti(ctx, tx, o, entitet, id, s)
		return ledger.Version{Entity: entitet, EntityID: id, Archived: true}, makni, err
	}
	ceka, err := o.cekaRoditelja(ctx, tx, v)
	return v, !ceka && err == nil, err
}

// uzTragIsteka je verzija za površinu (naPovrsini), u kojoj dužnost koju je
// popravak zatekao s nečitljivim istekom ostaje istekla dok o njoj ne odluče
// novija verzija ili potpisana odluka o verziji s tim istekom
// (uzIstekPopravkom)
func (s stanjePrava) uzTragIsteka(ctx context.Context, tx *sql.Tx, o ogradaPrava) (ledger.Version, bool, error) {
	v, ide, err := s.naPovrsini(o)
	if err != nil || !ide || v.Entity != EntityDuties {
		return v, ide, err
	}
	trag, err := tragIsteka(ctx, tx, v.EntityID)
	if err == nil && !s.odluceno(trag) {
		v, err = uzIstekPopravkom(ctx, tx, v, s.izvor)
	}
	return v, true, err
}

// trebaMaknuti: zapis je na površini, a po stanju iz knjige ga nema. Dok
// knjiga o zapisu ima samo verzije s nečitljivim vremenom, ostaje s pravima
// koja ima, osim kad je brisanje potpisano ili je zadnja živa verzija
// potpisano odbijena.
func trebaMaknuti(ctx context.Context, tx *sql.Tx, o ogradaPrava, entitet, id string, s stanjePrava) (bool, error) {
	ima, err := naPovrsiniJe(ctx, tx, o, id)
	odbijena := s.zadnja != nil && s.odluke.odbijena(s.zadnja.VersionID)
	if err != nil || !ima || odbijena || s.prava == pravaObrisanog {
		return ima, err
	}
	necitljive, err := samoNecitljiveTx(ctx, tx, entitet, id)
	return !necitljive, err
}

// naPovrsiniJe: zapis je na površini
func naPovrsiniJe(ctx context.Context, tx *sql.Tx, o ogradaPrava, id string) (bool, error) {
	_, ima, err := o.pravaPovrsine(ctx, tx, id)
	return ima, err
}

// obnoviZapis stavlja na površinu stanje zapisa iz knjige, s djecom koja su
// ga čekala; zapis o kojem ne odlučuju potpisane odluke ostaje kakav jest
func obnoviZapis(ctx context.Context, tx *sql.Tx, entitet, id string) error {
	v, ide, _, err := poOdlukama(ctx, tx, entitet, id)
	if err != nil || !ide {
		return err
	}
	if err := primijeniVerziju(ctx, tx, v); err != nil || v.Archived {
		return err
	}
	return vratiDjecu(ctx, tx, entitet, id)
}

// primijeniPotpisane: primljena potvrda stavlja na površinu stanje svog
// zapisa, bez nove verzije, s djecom koja su ga čekala. Kad stanje ne prođe
// na površinu, primjena ostalog ide dalje (obnoviUSavepointu).
func primijeniPotpisane(ctx context.Context, tx *sql.Tx, verzije []ledger.Version) error {
	var err error
	for _, v := range verzije {
		if p, ok := potvrdaZapisa(v); ok && err == nil {
			err = obnoviUSavepointu(ctx, tx, p.Entitet, p.Zapis)
		}
	}
	return err
}

// obnoviUSavepointu je obnoviZapis koji ne zaustavlja ostalo: kad stanje ne
// prođe na površinu (npr. drugi oslonac još nije stigao), zapis ide među
// nedovršene. Javlja samo greške samog savepointa.
func obnoviUSavepointu(ctx context.Context, tx *sql.Tx, entitet, id string) error {
	return uSavepointu(ctx, tx, func() error { return obnoviZapis(ctx, tx, entitet, id) }, func(e error) {
		log.Printf("razmjena: stanje prava za %.80q/%.80q nije stavljeno na površinu: %v", entitet, id, e)
		cekaOslonac(ledger.Version{Entity: entitet, EntityID: id})
	})
}

// potvrdaZapisa je potvrda iz verzije, kad je to potvrda računa ili dužnosti
func potvrdaZapisa(v ledger.Version) (razmjena.PotvrdaPrava, bool) {
	var p razmjena.PotvrdaPrava
	if v.Entity != EntityPotvrdePrava || json.Unmarshal(v.Payload, &p) != nil {
		return p, false // nije potvrda; ostaje u knjizi
	}
	_, ograda := ogradePrava[p.Entitet]
	return p, ograda
}

// uSavepointu radi f u savepointu; kad f ne prođe, savepoint se vraća, a
// greška ide u neuspjeh. Javlja samo greške samog savepointa.
func uSavepointu(ctx context.Context, tx *sql.Tx, f func() error, neuspjeh func(error)) error {
	if _, err := tx.ExecContext(ctx, `SAVEPOINT stanje_prava`); err != nil {
		return err
	}
	if err := f(); err != nil {
		neuspjeh(err)
		if _, err := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT stanje_prava`); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `RELEASE SAVEPOINT stanje_prava`)
	return err
}

// ---- potpis na računalu s ključem mreže ----

// odluciKljucem potpisuje odluku o promjeni koja čeka i stavlja na površinu
// stanje koje iz nje slijedi. Zapis o kojem još nema potpisane odluke
// najprije dobiva potvrdu stanja koje ovo računalo ima (potpisiPolaziste),
// da se promjena drugdje uspoređuje s istim prava kao ovdje. Uz odluku se
// potpisuje i kasnija verzija ovog računala (potpisiVlastitu), inače bi
// drugdje čekala kao nova promjena i poništila odluku. Potvrda zakašnjelog
// oduzimanja provodi ga novom izmjenom (provediOduzimanje).
func odluciKljucem(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, versionID, tko, stanje string) error {
	p, err := promjenaZaOdluku(ctx, tx, rec, potpis, versionID)
	if err != nil {
		return err
	}
	if p.Kasna && stanje == PravaPotvrdeno {
		return provediOduzimanje(ctx, tx, rec, potpis, p, tko)
	}
	return potpisiOdlukuOPromjeni(ctx, tx, rec, potpis, p, tko, stanje)
}

// potpisiOdlukuOPromjeni potpisuje odluku o promjeni p i sve što uz nju mora
// biti potpisano (odluciKljucem), pa upisuje novo stanje zapisa
func potpisiOdlukuOPromjeni(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, p PromjenaPrava, tko, stanje string) error {
	entitet, zapis := p.Entitet, p.Zapis
	_, err := potpisiPolaziste(ctx, tx, rec, potpis, entitet, zapis)
	var v ledger.Version
	if err == nil {
		v, err = verzijaTx(ctx, tx, p.VersionID)
	}
	prije := racuniPrijeOdluke(ctx, tx, rec, potpis, v)
	if err == nil {
		err = potpisiOdluku(ctx, tx, rec, potpis, v, stanje, razmjena.NacinOdluka, tko)
	}
	if err == nil {
		_, err = potpisiVlastitu(ctx, tx, rec, potpis, entitet, zapis)
	}
	if err == nil {
		err = uskladiRacune(ctx, tx, rec, potpis, zapis, prije)
	}
	if err == nil {
		err = potvrdaBezRacuna(ctx, tx, v, obnoviZapis(ctx, tx, entitet, zapis))
	}
	return err
}

// potpisiOdluku zapisuje odluku o verziji v potpisanu ključem mreže, s
// pravima te verzije, kao novu verziju u knjizi, u transakciji pozivatelja
func potpisiOdluku(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, v ledger.Version, odluka, nacin, tko string) error {
	prava, citljivo := ogradePrava[v.Entity].prava(v)
	if !citljivo {
		return errNemaPrava
	}
	return potpisiSPravima(ctx, tx, rec, potpis, v, prava, odluka, nacin, tko)
}

// potpisiSPravima zapisuje odluku o verziji v s pravima koja vrijede nakon
// nje. Kad sat ne odgovara povijesti zapisa, ne potpisuje (ErrSatOdluke).
func potpisiSPravima(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, v ledger.Version, prava, odluka, nacin, tko string) error {
	sada := satOdluke()
	if err := provjeriSatOdluke(ctx, tx, v.Entity, v.EntityID, sada); err != nil {
		return err
	}
	return zapisiPotpis(ctx, tx, rec, potpis, v, razmjena.PotvrdaPrava{Prava: prava, Odluka: odluka, Nacin: nacin, Potvrdio: tko, Kad: sada})
}

// zapisiPotpis potpisuje odluku p o verziji v ključem mreže i zapisuje je
func zapisiPotpis(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, v ledger.Version, p razmjena.PotvrdaPrava) error {
	p.VersionID, p.Entitet, p.Zapis, p.Otisak = v.VersionID, v.Entity, v.EntityID, razmjena.OtisakVerzije(v.Archived, v.Payload)
	p, ok := potpis.PotpisiPotvrdu(p)
	if !ok {
		return razmjena.ErrBezKljucaMreze
	}
	_, err := rec.RecordPotpisan(ctx, tx, EntityPotvrdePrava, p.ID, p)
	return err
}

// potvrdiIzmjenu: na računalu s ključem mreže upravo upisana verzija
// (oznaka) dobiva potvrdu potpisanu ključem mreže, kad bi drugdje čekala.
// Verzija koja ne mijenja prava (npr. prijava) potvrdu ne treba. Zove se
// nakon lokalne izmjene, u njezinoj transakciji. Izmjena prava koja zbog
// krivog sata ne bi vrijedila ne prolazi (provjeriMjestoIzmjene). Potpisana
// izmjena odmah je i na popisu zadnjih odluka, kao na ostalim računalima. tko je osoba
// koja je izmjenu provela s popisa promjena; inače prazno.
func potvrdiIzmjenu(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, oznaka, tko string) error {
	if !drziKljuc(potpis) {
		return nil
	}
	v, err := verzijaTx(ctx, tx, oznaka)
	var drugdje stanjePrava
	if err == nil {
		drugdje, err = stanjeDrugdje(ctx, tx, ogradePrava[v.Entity], v.Entity, v.EntityID)
	}
	treba := drugdje.ceka(v.VersionID)
	if err == nil {
		err = provjeriMjestoIzmjene(ctx, tx, v, drugdje)
	}
	if err == nil && treba {
		err = potpisiOdluku(ctx, tx, rec, potpis, v, razmjena.OdlukaPotvrdeno, razmjena.NacinIzmjena, tko)
		if err == nil {
			_, _, err = stanjeZaStranicu(ctx, tx, ogradePrava[v.Entity], v.Entity, v.EntityID)
		}
	}
	return err
}

// ceka: verzija po ovom stanju čeka ili je odbijena
func (s stanjePrava) ceka(versionID string) bool {
	i, ima := s.ishod(versionID)
	return ima && i.stanje != "" && i.stanje != PravaPotvrdeno
}

// stanjeDrugdje je stanje zapisa kakvo računa računalo koje nema vlastitih
// verzija ovog: iz knjige i potpisanih odluka
func stanjeDrugdje(ctx context.Context, tx *sql.Tx, o ogradaPrava, entitet, id string) (stanjePrava, error) {
	odluke, _, err := odlukeZaStanje(ctx, tx, entitet, id)
	var s stanjePrava
	if err == nil {
		s, err = izracunajStanje(ctx, tx, o, entitet, id, odluke, nil, nil)
	}
	return s, err
}

// PotpisiStanjePrava na računalu s ključem mreže potpisuje ono što bez
// potpisa drugdje ne bi vrijedilo. Jednom, pri prijelazu: stanje računa i
// dužnosti od prije potvrda ključem mreže (potpisiPolaziste), pa potvrdu
// prijelaza (potpisiPrijelaz), nakon koje sva računala prava računaju iz
// knjige. Svaki put: izmjene napravljene na ovom računalu bez potpisa, npr.
// prije nego što je dobilo ključ ili oporavkom lozinke dok program nije
// radio (potpisiVlastitu). Verzija s imenom ovog računala koja je stigla
// razmjenom nije vlastita i ne potpisuje se, a kad bi vlastite izmjene svima oduzele
// stalna prava globalnog administratora, sve ostaju na popisu (potpisiBezGubitkaUprave).
// Zove se pri pokretanju i kad računalo dobije ključ mreže. Vraća koliko je potvrda
// zapisa potpisano. Uz ErrSatOdluke, NeuskladjeniRacuni i ErrZadnjiAdministrator ostalo
// je potpisano; zapisi kojima vrijeme ne odgovara satu, neusklađeni računi i prijelaz
// tada čekaju sljedeće pokretanje.
func PotpisiStanjePrava(ctx context.Context, baza *sql.DB, rec *ledger.Recorder, potpis PotpisMreze) (int, error) {
	if !drziKljuc(potpis) {
		return 0, nil
	}
	tx, err := baza.BeginTx(ctx, nil)
	n := 0
	if err == nil {
		defer tx.Rollback()
		n, err = potpisiBezGubitkaUprave(ctx, tx, rec, potpis)
	}
	preskoceno := ostaloPotpisano(err)
	if err == nil || preskoceno {
		err = errors.Join(err, tx.Commit())
	}
	if err != nil && !preskoceno {
		return 0, err
	}
	return n, err
}

// ostaloPotpisano: uz tu grešku potpisano je sve osim onoga o čemu ona govori
func ostaloPotpisano(err error) bool {
	samo, greska := odvojiPreskoceno(err)
	return samo != nil || errors.Is(greska, ErrZadnjiAdministrator)
}

// potpisiSve potpisuje polazno stanje i vlastite izmjene svih računa i
// dužnosti, pa prijelaz kad ga još nema; vraća koliko je potvrda zapisa
// potpisano. Prije toga odbija ono što je čekalo na računima kojima je uprava
// istekla (uskladiIstekle). Zapis kojem vrijeme ne odgovara satu i račun koji se nije
// dao uskladiti ili pročitati preskače, a prijelaz tada čeka: poslije njega bi taj zapis
// bez potpisa promijenio prava.
func potpisiSve(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze) (int, error) {
	neuskladjeni := &NeuskladjeniRacuni{}
	if err := uskladiIstekle(ctx, tx, rec, potpis); err != nil && !errors.As(err, &neuskladjeni) {
		return 0, err
	}
	ctx = BezNeuskladjenih(ctx, neuskladjeni.greska())
	zapisi, err := zapisiPrava(ctx, tx)
	zapisi = bezPreskocenih(ctx, zapisi)
	n, sat, err := potpisiZapise(ctx, tx, rec, potpis, zapisi, neuskladjeni, err)
	err = cmp.Or(err, errors.Join(neuskladjeni.greska(), sat))
	if err == nil {
		err = dovrsiPrijelaz(ctx, tx, rec, potpis, zapisi)
	}
	return n, err
}

// potpisiZapise je potpisiOdvojeno za sve zapise, osim kad je ranije već bila greška
// (err). Vraća koliko je potvrda potpisano i grešku zapisa kojem vrijeme ne odgovara
// satu. Ona ne zaustavlja ostale, kao ni račun koji se ne da pročitati: on ide među
// neuskladjene.
func potpisiZapise(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, zapisi [][2]string, neuskladjeni *NeuskladjeniRacuni, err error) (n int, sat, greska error) {
	for i := 0; err == nil && i < len(zapisi); i++ {
		var k int
		var r *NeuskladjenRacun
		k, r, err = potpisiOdvojeno(ctx, tx, rec, potpis, zapisi[i])
		if errors.Is(err, ErrSatOdluke) {
			sat, err = err, nil
		}
		n += k
		neuskladjeni.dodaj(r)
	}
	return n, sat, err
}

// potpisiOdvojeno je potpisiZapis u vlastitom savepointu. Kad ne uspije zbog samog
// zapisa, sve njegovo se vrati, a javi se njegov račun (uskladiOdvojeno).
func potpisiOdvojeno(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, z [2]string) (n int, neuskladjen *NeuskladjenRacun, err error) {
	var sat error
	neuskladjen, err = uskladiOdvojeno(ctx, tx, z[1], func() (greska error) {
		n, greska = potpisiZapis(ctx, tx, rec, potpis, z[0], z[1])
		if errors.Is(greska, ErrSatOdluke) {
			sat, greska = greska, nil
		}
		return greska
	})
	if neuskladjen == nil {
		return n, nil, cmp.Or(err, sat)
	}
	if racun, err := racunZapisa(ctx, tx, z[0], z[1]); err == nil {
		neuskladjen.ID, neuskladjen.Ime = racun, imeZaPopis(ctx, tx, racun)
	}
	return 0, neuskladjen, nil
}

// dovrsiPrijelaz potpisuje prijelaz kad ga još nema i stavlja na površinu
// stanje svih računa i dužnosti iz knjige, osim dužnosti bez računa
func dovrsiPrijelaz(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, zapisi [][2]string) error {
	kljuc, err := kljucMreze(ctx, tx)
	gotov := false
	if err == nil {
		gotov, err = prijelazGotov(ctx, tx, kljuc)
	}
	if err != nil || gotov {
		return err
	}
	err = potpisiPrijelaz(ctx, tx, rec, potpis, kljuc)
	for _, z := range zapisi {
		if err == nil {
			err = uZapisu(z, obnoviUzRacun(ctx, tx, z[0], z[1]))
		}
	}
	return err
}

// uZapisu dodaje grešci zapis na kojem je nastala
func uZapisu(z [2]string, err error) error {
	if err != nil {
		err = fmt.Errorf("%s/%s: %w", z[0], z[1], err)
	}
	return err
}

// zapisiPrava su svi računi i dužnosti iz knjige, računi prvi
func zapisiPrava(ctx context.Context, tx *sql.Tx) ([][2]string, error) {
	var out [][2]string
	err := citajRedove(ctx, tx, `SELECT DISTINCT entity, entity_id FROM record_versions WHERE entity IN (?, ?)
		ORDER BY entity = ? DESC, entity_id`, []any{EntityUsers, EntityDuties, EntityUsers}, func(rows *sql.Rows) error {
		var z [2]string
		err := rows.Scan(&z[0], &z[1])
		out = append(out, z)
		return err
	})
	return out, err
}

// potpisiZapis potpisuje polazno stanje i vlastitu izmjenu jednog zapisa,
// kad treba, i upisuje novo stanje; vraća koliko je potvrda potpisano.
// Vlastite verzije nakon toga vrijede samo koliko i drugdje.
func potpisiZapis(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, entitet, id string) (int, error) {
	polaziste, err := potpisiPolaziste(ctx, tx, rec, potpis, entitet, id)
	vlastita := false
	if err == nil {
		vlastita, err = potpisiVlastitu(ctx, tx, rec, potpis, entitet, id)
	}
	promijenjeno := false
	if err == nil {
		promijenjeno, err = odluceneKljucem(ctx, tx, entitet, id)
	}
	if err == nil && (polaziste || vlastita || promijenjeno) {
		err = obnoviUzRacun(ctx, tx, entitet, id)
	}
	return boolToInt(polaziste) + boolToInt(vlastita), uZapisu([2]string{entitet, id}, err)
}

// potpisiPolaziste: prije prijelaza zapis o kojem još nema potpisane
// odluke, a koji bi iz knjige ispao drukčiji nego na površini ovog
// računala, dobiva potvrdu stanja s površine (NacinStanje). Potvrda ide uz
// zadnju verziju s tim pravima prije prve promjene koja ovdje čeka (inače
// uz zadnju prije nje), pa promjena koja čeka i dalje čeka. Zapis kojeg na
// površini nema ne dobiva ništa. Istek koji je dužnosti upisao popravak ne
// potpisuje se: potvrdu dobiva stanje prije njega (polazistePrijeIsteka).
func potpisiPolaziste(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, entitet, id string) (bool, error) {
	o := ogradePrava[entitet]
	povrsina, drugdje, err := pravaZaPolaziste(ctx, tx, o, entitet, id)
	var v *ledger.Version
	if err == nil && povrsina != "" {
		v, povrsina, err = polaziste(ctx, tx, o, entitet, id, povrsina, drugdje)
	}
	if err != nil || v == nil {
		return false, err
	}
	err = potpisiSPravima(ctx, tx, rec, potpis, *v, povrsina, razmjena.OdlukaPotvrdeno, razmjena.NacinStanje, "")
	return err == nil, err
}

// pravaZaPolaziste su prava s površine kad zapis treba potvrdu stanja, uz
// stanje kakvo bi bez nje bilo drugdje; prazna kad potvrda ne treba
func pravaZaPolaziste(ctx context.Context, tx *sql.Tx, o ogradaPrava, entitet, id string) (string, stanjePrava, error) {
	_, izKnjige, err := stanjeIzKnjige(ctx, tx, o, entitet, id)
	if err != nil || izKnjige {
		return "", stanjePrava{}, err
	}
	povrsina, ima, err := o.pravaPovrsine(ctx, tx, id)
	var drugdje stanjePrava
	if err == nil && ima {
		drugdje, err = izracunajStanje(ctx, tx, o, entitet, id, odlukeZapisa{}, nil, nil)
	}
	if !ima || istaPrava(entitet, drugdje.prava, povrsina) {
		povrsina = ""
	}
	return povrsina, drugdje, err
}

// polaziste je verzija uz koju ide potvrda stanja, i prava koja se
// potvrđuju: s površine, a za dužnost kojoj je istek upisao popravak ona
// prije njega. Verzija je zadnja s tim pravima prije prve promjene istog
// zapisa koja ovdje čeka ili je zamijenjena, a kad takve nema, zadnja prije
// te promjene; nil kad ni nje nema. Verzija s drugim pravima koja je prošla
// mimo popisa (npr. dužnost računa koji čeka) tako ostaje iza potvrde i čeka.
func polaziste(ctx context.Context, tx *sql.Tx, o ogradaPrava, entitet, id, povrsina string, s stanjePrava) (*ledger.Version, string, error) {
	var prvaCeka sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT MIN(version_id) FROM prava_na_potvrdi WHERE entity = ? AND entity_id = ? AND stanje IN (?, ?)`,
		entitet, id, PravaCeka, PravaZamijenjeno).Scan(&prvaCeka)
	trag := ""
	if err == nil && entitet == EntityDuties {
		trag, err = tragIsteka(ctx, tx, id)
	}
	if err != nil {
		return nil, "", err
	}
	prije := s.prije(prvaCeka)
	if istekaoPoTragu(povrsina, trag) {
		v, prava := polazistePrijeIsteka(prije, trag)
		return v, prava, nil
	}
	return zadnjaSPravima(o, prije, povrsina), povrsina, nil
}

// prije su verzije prije one s oznakom prva; sve kad je nema
func (s stanjePrava) prije(prva sql.NullString) []ledger.Version {
	var out []ledger.Version
	for _, i := range s.verzije {
		if prva.Valid && i.v.VersionID >= prva.String {
			break
		}
		out = append(out, i.v)
	}
	return out
}

// zadnjaSPravima je zadnja verzija s tim pravima, a bez takve zadnja; nil kad
// verzija nema
func zadnjaSPravima(o ogradaPrava, verzije []ledger.Version, prava string) *ledger.Version {
	for j := len(verzije) - 1; j >= 0; j-- {
		if p, _ := o.prava(verzije[j]); p == prava {
			return &verzije[j]
		}
	}
	if len(verzije) == 0 {
		return nil
	}
	return &verzije[len(verzije)-1]
}

// verzijaTx je verzija s oznakom versionID iz knjige, u transakciji
func verzijaTx(ctx context.Context, tx *sql.Tx, versionID string) (ledger.Version, error) {
	v := ledger.Version{VersionID: versionID}
	var sadrzaj string
	err := tx.QueryRowContext(ctx, `SELECT entity, entity_id, node_id, archived, payload FROM record_versions WHERE version_id = ?`,
		versionID).Scan(&v.Entity, &v.EntityID, &v.NodeID, &v.Archived, &sadrzaj)
	v.Payload = json.RawMessage(sadrzaj)
	return v, err
}
