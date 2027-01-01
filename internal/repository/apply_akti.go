package repository

import (
	"context"
	"database/sql"
	"encoding/json"

	"gocop/internal/led"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/posta"
	"gocop/internal/sadrzaj"
)

// primjeneAkata su akti s izvornicima i slanjima, špance, oznake rješenja,
// primatelji, potpisi e-pošte, žigovi sektora i opće postavke
var primjeneAkata = map[string]primjena{
	EntityAkti:           {upis: primijeniAkt, brisanje: obrisi(`DELETE FROM akti WHERE id = ?`)},
	EntityIzvornici:      {upis: primijeniIzvornikAkta, brisanje: obrisi(`DELETE FROM akti_izvornici WHERE akt_id = ?`)},
	EntitySlanja:         {upis: primijeniSlanje, brisanje: obrisi(`DELETE FROM akti_slanja WHERE id = ?`)},
	EntitySprance:        {upis: primijeniSprancu, brisanje: obrisi(`DELETE FROM akti_sprance WHERE sektor = ?`)},
	EntityRjesenjaOznaka: {upis: primijeniRjesenjeOznake, brisanje: obrisi(`DELETE FROM akti_rjesenja_oznaka WHERE id = ?`)},
	EntityPrimatelji:     {upis: primijeniPrimatelja, brisanje: obrisi(`DELETE FROM primatelji WHERE id = ?`)},
	EntityPotpisi:        {upis: primijeniPotpisPoste, brisanje: obrisi(`DELETE FROM posta_potpisi WHERE user_id = ?`)},
	EntityZigovi:         {upis: primijeniZig, brisanje: obrisi(`DELETE FROM zigovi WHERE sektor = ?`)},
	EntityPostavke:       {upis: primijeniPostavku, brisanje: makniPostavku},
}

// izCijelePovijesti su zapisi čija se verzija za površinu bira ili slaže iz
// svih verzija zapisa, i funkcija koja to radi
var izCijelePovijesti = map[string]func([]ledger.Version) ledger.Version{
	EntityAkti:     aktNaPovrsini,
	EntityJournals: dnevnikNaPovrsini,
	EntityUsers:    vazeciRacun,
	EntityPrijave:  prijavaNaPovrsini,
}

// verzijaZaPovrsinu je verzija zapisa koja ide na površinu kad razmjena
// donese v, i javlja treba li je primijeniti. Za većinu zapisa to je
// zadnja verzija u knjizi, i to samo kad je v ta zadnja: starija verzija
// koja stigne zaobilazno ne vraća površinu unatrag. Iznimke su akt
// (aktNaPovrsini), dnevnik (dnevnikNaPovrsini), upis, list i dežurstvo
// ovjerenog dnevnika (dijeteDnevnikaZaPovrsinu), list i upis dnevnika složen
// iz svih svojih verzija (slozenoDijeteZaPovrsinu), prijava s terena
// (prijavaNaPovrsini), njezin izvornik (izvornikPrijaveZaPovrsinu), račun
// (vazeciRacun) i opoziv (opozivZaPovrsinu). Verzija koja u sadržaju nosi
// drugu oznaku zapisa ne broji se (istaOznaka).
func verzijaZaPovrsinu(ctx context.Context, rec *ledger.Recorder, v ledger.Version) (ledger.Version, bool, error) {
	if slozi := izCijelePovijesti[v.Entity]; slozi != nil {
		return izPovijesti(ctx, rec, v, slozi)
	}
	switch v.Entity {
	case EntityJournalSheets, EntityJournalEntries:
		return slozenoDijeteZaPovrsinu(ctx, rec, v)
	case EntityDezurstva:
		return dijeteDnevnikaZaPovrsinu(ctx, rec, v)
	case entitetOpozivi:
		return opozivZaPovrsinu(ctx, rec, v)
	}
	return ostaloZaPovrsinu(ctx, rec, v)
}

// ostaloZaPovrsinu bira verziju izvornika prijave prema važećoj urudžbi,
// verziju očitanja bez automatskog ispravka preko brisanja ili pražnjenja, a
// za ostale entitete primjenjuje pravilo zadnje verzije.
func ostaloZaPovrsinu(ctx context.Context, rec *ledger.Recorder, v ledger.Version) (ledger.Version, bool, error) {
	switch v.Entity {
	case EntityPrijaveIzvornici:
		return izvornikPrijaveZaPovrsinu(ctx, rec, v)
	case EntityReadings:
		return verzijaOcitanjaZaPovrsinu(ctx, rec, v)
	}
	return zadnjaZaPovrsinu(ctx, rec, v)
}

// izvornikPrijaveZaPovrsinu bira verziju izvornika prijave za površinu iz
// povijesti izvornika i same prijave, pa i kad stigne starija verzija.
func izvornikPrijaveZaPovrsinu(ctx context.Context, rec *ledger.Recorder, v ledger.Version) (ledger.Version, bool, error) {
	prijave, err := rec.History(ctx, EntityPrijave, v.EntityID)
	if err != nil {
		return v, false, err
	}
	p := sIstomOznakom(prijave)
	return izPovijesti(ctx, rec, v, func(izvornici []ledger.Version) ledger.Version {
		return izvornikPrijaveNaPovrsini(izvornici, p)
	})
}

// zadnjaZaPovrsinu je pravilo zadnje verzije: na površinu ide v kad je
// zadnja u knjizi, a kad zadnja nosi drugu oznaku, zadnja koja nosi pravu
func zadnjaZaPovrsinu(ctx context.Context, rec *ledger.Recorder, v ledger.Version) (ledger.Version, bool, error) {
	top, err := rec.Latest(ctx, v.Entity, v.EntityID)
	if err != nil {
		return v, false, err
	}
	if !istaOznaka(*top) {
		return zadnjaSIstomOznakom(ctx, rec, v)
	}
	// Dnevni list vodočuvara i njegov izvornik slažu površinu iz svih verzija
	// (predan list ima prednost, dva potpisa ostaju dva lista), pa ide svaka
	// primljena verzija (primjenjujeSe; Odluke (8. 10. 2026.), pitanje 7).
	return v, primjenjujeSe(top, v), nil
}

// izPovijesti je verzija akta, dnevnika ili prijave koja ide na površinu kad
// razmjena donese bilo koju njegovu verziju: izbor je bira iz povijesti
// zapisa, od najnovije prema najstarijoj. Primjena je ista kad je površina
// već njezina, pa se primjenjuje uvijek: tako i starija verzija, ovjera s
// drugog čvora, dođe na površinu kad je u knjizi poslije nje neovjerena.
// Bira se samo među verzijama koje u sadržaju nose oznaku zapisa.
func izPovijesti(ctx context.Context, rec *ledger.Recorder, v ledger.Version, izbor func([]ledger.Version) ledger.Version) (ledger.Version, bool, error) {
	povijest, err := rec.History(ctx, v.Entity, v.EntityID)
	if err == nil && len(povijest) == 0 {
		err = ledger.ErrNoVersion
	}
	if err != nil {
		return v, false, err
	}
	// verzija s drugom oznakom u sadržaju ne broji se ni kao ovjera
	if povijest = sIstomOznakom(povijest); len(povijest) == 0 {
		return v, false, nil
	}
	return izbor(povijest), true, nil
}

// aktNaPovrsini je verzija akta koja stoji na površini, iz povijesti od
// najnovije prema najstarijoj: najnovija ovjerena, a dok akt nije ovjeren
// nijednom verzijom, najnovija. Nacrt (i brisanje nacrta) s čvora koji
// ovjeru još nije primio tako ne vraća ovjeren akt u nacrt bez broja i ne
// briše ga: objavljena oznaka ne nestaje i čvor njegov broj ne daje ponovno
// (Odluke (8. 10. 2026.), pitanje 4). Ovjeren akt u nacrt ne vraća nijedna
// radnja programa, pa se tako ne gubi ništa što je nastalo poslije ovjere.
// Pravilo drže čvorovi od 0.0.35; čvor na 0.0.34 i dalje pokazuje
// najnoviju verziju, dok se ne nadogradi (površina se tada obnovi iz knjige).
// Poništenje i zamjene skena iste ovjere ne gube se (sPonistenjemIZamjenama).
func aktNaPovrsini(povijest []ledger.Version) ledger.Version {
	return sPonistenjemIZamjenama(najnovijaOvjerena(povijest, verzijaOvjerenogAkta), povijest)
}

// ovjeraAkta su polja verzije akta koja poništenje i zamjene skena vežu uz
// ovjeru
type ovjeraAkta struct {
	Status    string            `json:"status"`
	OvjeraKod string            `json:"ovjera_kod"`
	Storno    json.RawMessage   `json:"storno"`
	Zamjene   []json.RawMessage `json:"zamjene_skena"`
}

// sPonistenjemIZamjenama je ovjerena verzija v s poništenjem i zamjenama
// skena iz povijesti iste ovjere (isti kod ovjere). Poništenje i zamjenu
// skena svako računalo upisuje kao cijeli akt kakav ga zna, pa verzija s
// računala koje drugu radnju još nije primilo nju ne nosi: zamjena skena
// vratila bi poništen akt u stanje obrane, a poništenje bi izbrisalo zapis o
// zamjeni. Kad v nema poništenja, uzima se najnovije iz povijesti; zamjene
// idu redom kojim su se prvi put pojavile. Potpisi poništenja i zamjene
// pokrivaju kod ovjere, pa vrijede i na spojenom aktu.
func sPonistenjemIZamjenama(v ledger.Version, povijest []ledger.Version) ledger.Version {
	akt, izabrana, ok := ovjereniAkt(v)
	if !ok {
		return v
	}
	storno, zamjene := izIsteOvjere(izabrana, povijest)
	if !dopuniAkt(akt, izabrana, storno, zamjene) {
		return v
	}
	if p, err := json.Marshal(akt); err == nil {
		v.Payload = p
	}
	return v
}

// ovjereniAkt je sadržaj verzije v po poljima i ono što nosi o ovjeri;
// ok je samo za ovjeren akt koji nije obrisan
func ovjereniAkt(v ledger.Version) (akt map[string]json.RawMessage, o ovjeraAkta, ok bool) {
	ok = !v.Archived && json.Unmarshal(v.Payload, &akt) == nil && json.Unmarshal(v.Payload, &o) == nil &&
		o.Status == models.AktOvjeren
	return akt, o, ok
}

// izIsteOvjere skuplja iz povijesti iste ovjere poništenje i zamjene skena:
// najnovije poništenje kad ga izabrana nema, i svaku zamjenu jednom, redom
// kojim se prvi put pojavila
func izIsteOvjere(izabrana ovjeraAkta, povijest []ledger.Version) (storno json.RawMessage, zamjene []json.RawMessage) {
	storno = izabrana.Storno
	vidjena := map[string]bool{}
	for i := len(povijest) - 1; i >= 0; i-- { // od najstarije
		if x, ok := istaOvjera(povijest[i], izabrana.OvjeraKod); ok {
			if !ponisten(izabrana.Storno) && ponisten(x.Storno) {
				storno = x.Storno
			}
			zamjene = dodajZamjene(zamjene, vidjena, x.Zamjene)
		}
	}
	return storno, zamjene
}

// istaOvjera je ono što verzija nosi o ovjeri, kad je to ovjera s kodom kod.
// Verzija s nemogućim vremenom u sadržaju ne nosi ništa, ni kad je brisanje:
// s njezinim poništenjem ili zamjenom akt ne bi mogao na površinu.
func istaOvjera(v ledger.Version, kod string) (x ovjeraAkta, ok bool) {
	var a models.Akt
	ok = json.Unmarshal(v.Payload, &x) == nil && x.Status == models.AktOvjeren && x.OvjeraKod == kod &&
		json.Unmarshal(v.Payload, &a) == nil && vremenaIspravna(&a)
	return x, ok
}

// dodajZamjene dodaje zamjene koje još nisu viđene
func dodajZamjene(zamjene []json.RawMessage, vidjena map[string]bool, nove []json.RawMessage) []json.RawMessage {
	for _, z := range nove {
		if k := kljucZamjene(z); !vidjena[k] {
			vidjena[k] = true
			zamjene = append(zamjene, z)
		}
	}
	return zamjene
}

// dopuniAkt upisuje u akt poništenje i zamjene koje izabrana verzija ne
// nosi; javlja je li nešto upisano
func dopuniAkt(akt map[string]json.RawMessage, izabrana ovjeraAkta, storno json.RawMessage, zamjene []json.RawMessage) bool {
	spojeno := false
	if ponisten(storno) && !ponisten(izabrana.Storno) {
		akt["storno"], spojeno = storno, true
	}
	if len(zamjene) > len(izabrana.Zamjene) {
		if p, err := json.Marshal(zamjene); err == nil {
			akt["zamjene_skena"], spojeno = p, true
		}
	}
	return spojeno
}

// ponisten javlja nosi li polje storno poništenje
func ponisten(storno json.RawMessage) bool {
	return len(storno) > 0 && string(storno) != "null"
}

// kljucZamjene razlikuje zamjene skena po starom i novom skenu
func kljucZamjene(z json.RawMessage) string {
	var s struct {
		Stari string `json:"stari_sazetak"`
		Novi  string `json:"novi_sazetak"`
	}
	if json.Unmarshal(z, &s) != nil {
		return string(z)
	}
	return s.Stari + "|" + s.Novi
}

// najnovijaOvjerena je iz povijesti od najnovije prema najstarijoj prva
// verzija koja nosi ovjeru, i brisanje kad ga nosi; bez takve, najnovija
func najnovijaOvjerena(povijest []ledger.Version, ovjerena func(ledger.Version) bool) ledger.Version {
	for _, x := range povijest {
		if ovjerena(x) {
			return x
		}
	}
	return povijest[0]
}

// verzijaOvjerenogAkta javlja nosi li verzija ovjeren akt; brisanje nosi
// akt kakav je bio kad je obrisan
func verzijaOvjerenogAkta(v ledger.Version) bool {
	var a struct {
		Status string `json:"status"`
	}
	return json.Unmarshal(v.Payload, &a) == nil && a.Status == models.AktOvjeren
}

// primijeniAkt stavlja primljeni akt na površinu
func primijeniAkt(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	var a models.Akt
	if err := json.Unmarshal(v.Payload, &a); err != nil {
		return err
	}
	// zamijenjeni skenovi ostaju uz akt i na ovom čvoru
	for _, z := range a.ZamjeneSkena {
		if err := primiSadrzajZapisa(ctx, z.StariSazetak, "application/pdf", z.StariBajtova, nil,
			sadrzaj.Veza{Entitet: EntityAkti, EntitetID: a.ID, Uloga: UlogaZamijenjenogSkena, Kanal: v.Channel}); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, aktUpsert, aktArgs(&a)...)
	return err
}

// primijeniIzvornikAkta stavlja primljeni izvornik akta na površinu, a PDF u
// spremište
func primijeniIzvornikAkta(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	var iz Izvornik
	if err := json.Unmarshal(v.Payload, &iz); err != nil {
		return err
	}
	popuniOpis(&iz.Otisak, &iz.Bajtova, &iz.Vrsta, iz.PDF)
	if err := primiSadrzajZapisa(ctx, iz.Otisak, iz.Vrsta, iz.Bajtova, iz.PDF,
		sadrzaj.Veza{Entitet: EntityAkti, EntitetID: iz.AktID, Uloga: "izvornik", Kanal: v.Channel}); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, izvornikUpsert, iz.AktID, iz.Otisak, iz.Bajtova, iz.Vrsta, iz.Sazetak, iz.CreatedAt.UTC())
	return err
}

// primijeniSlanje stavlja primljeno slanje akta na površinu
func primijeniSlanje(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	var x models.SlanjeAkta
	if err := json.Unmarshal(v.Payload, &x); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, slanjeUpsert, slanjeArgs(&x)...)
	return err
}

// primijeniSprancu stavlja primljenu špancu sektora na površinu
func primijeniSprancu(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	var sp models.Spranca
	if err := json.Unmarshal(v.Payload, &sp); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, sprancaUpsert, sprancaArgs(&sp)...)
	return err
}

// primijeniRjesenjeOznake stavlja primljenu oznaku rješenja na površinu
func primijeniRjesenjeOznake(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	var x models.RjesenjeOznake
	if err := json.Unmarshal(v.Payload, &x); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, rjesenjeOznakeUpsert, rjesenjeOznakeArgs(&x)...)
	return err
}

// primijeniPrimatelja stavlja primljenog primatelja akata na površinu
func primijeniPrimatelja(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	var p models.Primatelj
	if err := json.Unmarshal(v.Payload, &p); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, primateljUpsert, primateljArgs(&p)...)
	return err
}

// primijeniPotpisPoste stavlja primljeni potpis e-pošte na površinu,
// očišćen istim čistačem kao potpis spremljen na ovom čvoru: drugi čvor
// (i stariji program) potpis možda nije očistio jednako
func primijeniPotpisPoste(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	var p PotpisPoste
	if err := json.Unmarshal(v.Payload, &p); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, potpisUpsert, p.UserID, posta.OcistiHTML(p.HTML), v.CreatedAt.UTC())
	return err
}

// primijeniZig stavlja primljeni žig sektora na površinu
func primijeniZig(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	var z models.Zig
	if err := json.Unmarshal(v.Payload, &z); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, zigUpsert, z.Sektor, z.Mime, z.Slika, z.Uredio, v.CreatedAt.UTC())
	return err
}

// primijeniPostavku stavlja primljenu opću postavku na površinu; tema,
// postavke karata i karta bez interneta odmah se uzimaju u program
func primijeniPostavku(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	var p Postavka
	if err := json.Unmarshal(v.Payload, &p); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, opcaPostavkaUpsert, p.ID, p.Vrijednost, v.CreatedAt.UTC()); err != nil {
		return err
	}
	switch p.ID {
	case PostavkaTema:
		models.SetTema(models.CitajTemu(p.Vrijednost))
	case PostavkaKarta:
		models.SetPostavkeKarte(models.CitajPostavkeKarte(p.Vrijednost))
	case PostavkaKartaBezInterneta:
		models.SetVektorskaKarta(models.CitajVektorskuKartu(p.Vrijednost))
	case PostavkaLed:
		led.SetSezona(led.CitajSezonu(p.Vrijednost))
	}
	return nil
}

// makniPostavku miče opću postavku s površine
func makniPostavku(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	if v.EntityID == PostavkaTema {
		// bez zapisa vrijede zadane boje iz style.css
		if _, err := tx.ExecContext(ctx, `DELETE FROM postavke WHERE id = ?`, v.EntityID); err != nil {
			return err
		}
		models.SetTema(models.Tema{})
		return nil
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM postavke WHERE id = ?`, v.EntityID)
	if err != nil {
		return err
	}
	switch v.EntityID {
	case PostavkaKarta:
		models.SetPostavkeKarte(models.ZadanePostavkeKarte())
	case PostavkaKartaBezInterneta:
		models.SetVektorskaKarta(nil)
	case PostavkaLed:
		led.SetSezona(led.ZadanaSezona())
	}
	return nil
}
