package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Obnova površine nakon što administrator iz knjige obriše neispravne verzije
// (ledger.Recorder.ObrisiNeispravne). Obrisana je verzija mogla stajati na
// površini, pa svaki pogođeni zapis dobiva onu koju po istim pravilima daje
// ono što je u knjizi ostalo (ApplyVersions), i kad mu redak već postoji.
// Nove verzije ne nastaju. Zapis kojem u knjizi nije ostala nijedna verzija
// za površinu ostaje kakav jest: nema se na što vratiti, a administrator
// dobije koliko ih je. Iznimka je bilješka ili ispravak arhive kad na istom
// trenutku u knjizi stoji drugi (vratiDrugiNaTrenutak).

// ObnovaNakonBrisanja kaže što je ObnoviNakonBrisanja vratila, a što nije
type ObnovaNakonBrisanja struct {
	Obnovljeno int            // zapisi vraćeni na ono što stoji u knjizi
	BezVerzije map[string]int // zapisi bez ijedne verzije za površinu, po entitetu
	Neuspjelo  int            // zapisi kojima primjena nije prošla; čekaju među nedovršenima
	NaPotvrdi  int            // računi i dužnosti čija promjena prava čeka potvrdu
	Ostaci     bool           // ostaci obrisanih verzija nisu maknuti (makniOstatke); ostalo je obnovljeno
}

// zapisKnjige je identitet zapisa u knjizi
type zapisKnjige struct{ entitet, id string }

func (z zapisKnjige) kljuc() string { return z.entitet + "|" + z.id }

// ObnoviNakonBrisanja vrati na površinu zapise obrisanih verzija. S njima ide
// i zadnje stanje entiteta iz SurfaceEntities, kao pri pokretanju
// (ReplaySurface), jer o obrisanoj verziji mogu ovisiti i drugi zapisi, npr.
// prava računa o potvrdi. Greška znači da nije vraćeno ništa; zapisi tada
// čekaju među nedovršenima, za sljedeću primjenu.
func ObnoviNakonBrisanja(ctx context.Context, db *sql.DB, rec *ledger.Recorder, obrisane []ledger.Version) (ObnovaNakonBrisanja, error) {
	o, err := obnoviObrisane(ctx, db, rec, obrisane)
	if err != nil {
		OdgodiObnovu(obrisane)
	}
	return o, err
}

// OdgodiObnovu ostavlja zapise obrisanih verzija za sljedeću primjenu, kad ih
// se sada nije moglo obnoviti
func OdgodiObnovu(obrisane []ledger.Version) {
	for _, v := range obrisane {
		cekaOslonac(v)
	}
}

func obnoviObrisane(ctx context.Context, db *sql.DB, rec *ledger.Recorder, obrisane []ledger.Version) (ObnovaNakonBrisanja, error) {
	o := ObnovaNakonBrisanja{BezVerzije: map[string]int{}}
	pogodjeni, bez, err := saVerzijom(ctx, rec, obrisane)
	if err == nil {
		err = makniTragoveObrisanih(ctx, db, obrisane)
	}
	if err == nil {
		o.Ostaci = !maknutiOstaci(ctx, db)
		err = o.bezVerzije(ctx, db, bez)
	}
	if err != nil {
		return o, err
	}
	zapisi, verzije, err := zaObnovuSDjecom(ctx, db, rec, pogodjeni)
	if err == nil {
		o.Neuspjelo, err = neuspjeliMedju(zapisi, ApplyVersions(ctx, db, rec, verzije))
	}
	if err == nil {
		o.NaPotvrdi, err = naPotvrdi(ctx, db, pogodjeni)
	}
	if err == nil {
		o.Obnovljeno += max(0, len(pogodjeni)-o.Neuspjelo-o.NaPotvrdi)
	}
	return o, err
}

// zaObnovuSDjecom su pogođeni zapisi s djecom i verzije koje idu na primjenu
func zaObnovuSDjecom(ctx context.Context, db *sql.DB, rec *ledger.Recorder, pogodjeni []zapisKnjige) ([]zapisKnjige, []ledger.Version, error) {
	zapisi, err := sDjecom(ctx, db, pogodjeni)
	if err != nil {
		return nil, nil, err
	}
	verzije, err := zadnjeZaObnovu(ctx, rec, zapisi)
	return zapisi, verzije, err
}

// saVerzijom dijeli različite zapise obrisanih verzija na one kojima je u
// knjizi ostala verzija koja smije na površinu (ispravnaZaPovrsinu) i na
// ostale, a za svaki od ostalih vraća zadnju obrisanu verziju
func saVerzijom(ctx context.Context, rec *ledger.Recorder, obrisane []ledger.Version) (ima []zapisKnjige, nema []ledger.Version, err error) {
	vidjen := map[zapisKnjige]bool{}
	for _, v := range slices.Backward(obrisane) { // redom oznake, pa je zadnja verzija zapisa prva
		z, naPovrsini := pogodjenZapis(v)
		if !naPovrsini || vidjen[z] {
			continue
		}
		povijest, err := rec.History(ctx, z.entitet, z.id)
		if err != nil {
			return nil, nil, err
		}
		if slices.ContainsFunc(povijest, ispravnaZaPovrsinu) {
			ima = append(ima, z)
		} else if v.Entity == z.entitet {
			nema = append(nema, v)
		} else {
			// brisanje potvrde računu ne uzima verziju; broji se tek kad je
			// obrisana i njegova, a ona je starija od potvrde
			continue
		}
		vidjen[z] = true
	}
	return ima, nema, nil
}

// pogodjenZapis je zapis koji brisanje verzije v dira na površini; false kad
// takvog nema. Potvrda prava nema svoj redak, nego dira račun ili dužnost o
// kojoj odlučuje. Vezu dionice i letve program slaže iz dionice, a u knjizi
// ima samo spomenike.
func pogodjenZapis(v ledger.Version) (zapisKnjige, bool) {
	if v.Entity == EntityPotvrdePrava {
		p, ok := potvrdaZapisa(v)
		return zapisKnjige{p.Entitet, p.Zapis}, ok
	}
	return zapisKnjige{v.Entity, v.EntityID}, v.Entity != EntitySectionStations
}

// ostaoNaPovrsini kaže stoji li zapis obrisane verzije još na površini. Zapis
// žive verzije se ne provjerava, a zapis entiteta koji površina ne zna ne
// stoji.
func ostaoNaPovrsini(ctx context.Context, db *sql.DB, v ledger.Version) (stoji bool, err error) {
	if _, zna := primjene[v.Entity]; !zna || !v.Archived {
		return !v.Archived, nil
	}
	err = db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM `+v.Entity+` WHERE `+kljucZapisa(v.Entity)+` = ?)`, v.EntityID).Scan(&stoji)
	return stoji, err
}

// bezVerzije prebroji zapise kojima u knjizi nije ostalo ništa za površinu;
// v je zadnja obrisana verzija svakog. Kad je ona brisanje, zapis se broji
// samo ako na površini još stoji: brisanje ne miče opoziv, ovjeren dnevnik i
// akt ni predan dnevni list.
func (o *ObnovaNakonBrisanja) bezVerzije(ctx context.Context, db *sql.DB, zadnje []ledger.Version) error {
	for _, v := range zadnje {
		ostao, err := ostaoNaPovrsini(ctx, db, v)
		if err != nil {
			return err
		}
		if !ostao {
			continue
		}
		vracen, err := vratiDrugiNaTrenutak(ctx, db, v)
		if err != nil {
			return err
		}
		if vracen {
			o.Obnovljeno++
		} else {
			o.BezVerzije[v.Entity]++
		}
	}
	return nil
}

// vezaDezurstvaDnevnika nije strani ključ, ali dežurstvo ide za ovjerom i
// brisanjem svog dnevnika (dijeteDnevnikaZaPovrsinu)
var vezaDezurstvaDnevnika = vezaNaRoditelja{EntityDezurstva, "journal_id", EntityJournals}

// sDjecom su zapisi i sva njihova djeca iz knjige, i djeca djece. O obrisanoj
// verziji roditelja ovisi i dijete: njezinim je brisanjem s njim otišlo s
// površine, a njezinom je ovjerom na površini ostalo.
func sDjecom(ctx context.Context, db *sql.DB, zapisi []zapisKnjige) ([]zapisKnjige, error) {
	out := slices.Clone(zapisi)
	ima := map[zapisKnjige]bool{}
	for _, z := range zapisi {
		ima[z] = true
	}
	for i := 0; i < len(out); i++ {
		djeca, err := djecaIzKnjige(ctx, db, out[i])
		if err != nil {
			return nil, err
		}
		for _, d := range djeca {
			if !ima[d] {
				ima[d] = true
				out = append(out, d)
			}
		}
	}
	return out, nil
}

// djecaIzKnjige su zapisi kojima neka verzija u polju veze nosi zapis z
func djecaIzKnjige(ctx context.Context, db *sql.DB, z zapisKnjige) ([]zapisKnjige, error) {
	veze := vezeRoditelja[z.entitet]
	if z.entitet == EntityJournals {
		veze = append(slices.Clone(veze), vezaDezurstvaDnevnika)
	}
	var out []zapisKnjige
	for _, r := range veze {
		ids, err := idsOf(ctx, db, `SELECT DISTINCT w.entity_id FROM record_versions w WHERE w.entity = ? AND `+ziveDjeceUvjet,
			r.dijete, "$."+r.stupac, z.id)
		if err != nil {
			return nil, fmt.Errorf("djeca zapisa: %w", err)
		}
		for _, id := range ids {
			out = append(out, zapisKnjige{r.dijete, id})
		}
	}
	return out, nil
}

// zadnjeZaObnovu su zadnje verzije zapisa i svih zapisa iz SurfaceEntities;
// koja od verzija zapisa ide na površinu, odluči primjena
func zadnjeZaObnovu(ctx context.Context, rec *ledger.Recorder, zapisi []zapisKnjige) ([]ledger.Version, error) {
	verzije, err := rec.LatestOf(ctx, SurfaceEntities)
	if err != nil {
		return nil, err
	}
	for _, z := range zapisi {
		if slices.Contains(SurfaceEntities, z.entitet) {
			continue
		}
		v, err := rec.Latest(ctx, z.entitet, z.id)
		if errors.Is(err, ledger.ErrNoVersion) {
			continue // dijete kojem je vrijeme svih verzija nečitljivo
		}
		if err != nil {
			return nil, err
		}
		verzije = append(verzije, *v)
	}
	return verzije, nil
}

// neuspjeliMedju broji zapise koje primjena nije stavila na površinu; zapis
// izvan popisa čekao je i prije brisanja, pa se ne broji. Greška cijelog
// paketa vraća se.
func neuspjeliMedju(zapisi []zapisKnjige, err error) (int, error) {
	var djelomicno *greskaNedovrsenih
	if !errors.As(err, &djelomicno) {
		return 0, err
	}
	log.Printf("Obnova nakon brisanja neispravnih verzija: %v", err)
	n := 0
	for _, z := range zapisi {
		if slices.Contains(djelomicno.zapisi, z.kljuc()) {
			n++
		}
	}
	return n, nil
}

// makniTragoveObrisanih miče ono što je uz obrisane verzije ostalo na ovom
// računalu, a primjena to ne bi maknula: promjene prava koje su čekale
// potvrdu. Ostalo miče makniOstatke.
func makniTragoveObrisanih(ctx context.Context, db *sql.DB, obrisane []ledger.Version) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, v := range obrisane {
		if _, prava := ogradePrava[v.Entity]; prava {
			err = makniPotvrduObrisane(ctx, tx, v)
		}
		if err != nil {
			return fmt.Errorf("ostatak obrisane verzije: %w", err)
		}
	}
	return tx.Commit()
}

// maknutiOstaci miče ostatke (makniOstatke). Greška se zapiše u dnevnik i ne
// zaustavlja obnovu, da zapisi obrisanih verzija ne ostanu neobnovljeni.
func maknutiOstaci(ctx context.Context, db *sql.DB) bool {
	err := makniOstatke(ctx, db)
	if err != nil {
		log.Printf("Obnova nakon brisanja neispravnih verzija: %v", err)
	}
	return err == nil
}

// makniOstatke miče ostatke verzija kojih u knjizi više nema i kad se popis
// obrisanih izgubio, jer je program stao između brisanja i obnove. Zove se
// pri obnovi iz knjige (ReplaySurface).
func makniOstatke(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := makniOstatkeTx(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func makniOstatkeTx(ctx context.Context, tx *sql.Tx) error {
	err := makniPotvrdeBezVerzije(ctx, tx)
	if err == nil {
		err = makniDvojnikeBezPotpisa(ctx, tx)
	}
	if err != nil {
		return fmt.Errorf("ostatak obrisane verzije: %w", err)
	}
	return nil
}

// cekaBezVerzije: promjena prava p čeka potvrdu, a verzije u knjizi nema
const cekaBezVerzije = `p.stanje = '` + PravaCeka + `' AND NOT EXISTS (SELECT 1 FROM record_versions v WHERE v.version_id = p.version_id)`

// makniPotvrdeBezVerzije je makniPotvrduObrisane za sve promjene prava koje
// čekaju potvrdu, a verzije u knjizi nemaju
func makniPotvrdeBezVerzije(ctx context.Context, tx *sql.Tx) error {
	var zapisi []zapisKnjige
	err := citajRedove(ctx, tx, `SELECT DISTINCT p.entity, p.entity_id FROM prava_na_potvrdi p WHERE `+cekaBezVerzije, nil, func(rows *sql.Rows) error {
		var z zapisKnjige
		err := rows.Scan(&z.entitet, &z.id)
		zapisi = append(zapisi, z)
		return err
	})
	for _, z := range zapisi {
		if err == nil {
			err = ponovnoOdluci(ctx, tx, z)
		}
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM prava_na_potvrdi AS p WHERE `+cekaBezVerzije)
	}
	return err
}

// makniPotvrduObrisane miče promjenu prava koja je čekala potvrdu, a verzije
// više nema: potvrditi se ne može, a zapis se dotad ne bi dao mijenjati.
func makniPotvrduObrisane(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM prava_na_potvrdi WHERE version_id = ? AND stanje = ?`, v.VersionID, PravaCeka)
	if err == nil {
		err = ponovnoOdluci(ctx, tx, zapisKnjige{v.Entity, v.EntityID})
	}
	return err
}

// ponovnoOdluci: o promjeni prava iz verzije koja sada odlučuje o zapisu, a
// obrisana ju je zamijenila, odlučuje se ponovno kao da je upravo stigla. Za
// račun to ne mora biti zadnja verzija u knjizi (poIzmjeni).
func ponovnoOdluci(ctx context.Context, tx *sql.Tx, z zapisKnjige) error {
	v, err := zadnjaIspravnaTx(ctx, tx, z.entitet, z.id)
	if err == nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM prava_na_potvrdi WHERE version_id = ? AND stanje = ?`, v.VersionID, PravaZamijenjeno)
	}
	return osimNemaVerzije(err)
}

// makniDvojnikeBezPotpisa miče s površine dvojnike lista
// (models.IDDvostrukogLista) čiji potpis nije ni u jednoj verziji tog lista,
// a u knjizi je ostala neka verzija. Primjena zna samo za potpise iz knjige
// (upisiDvojnike), pa bi takav dvojnik ostao, a drugo računalo s istom
// knjigom ga ne bi imalo. List kojem se neka verzija ne da pročitati
// preskoči se: o njemu se ne zna, a ostali ne ovise o njemu.
func makniDvojnikeBezPotpisa(ctx context.Context, tx *sql.Tx) error {
	type par struct {
		dvojnik, list string
		predan        time.Time
	}
	var parovi []par
	err := citajRedove(ctx, tx, `SELECT d.id, l.id, d.predano_at FROM vodocuvarski_listovi d
		JOIN vodocuvarski_listovi l ON l.user_id = d.user_id AND l.datum = d.datum AND l.id != d.id
		WHERE d.predano_at IS NOT NULL AND `+ledger.UvjetVremena("d.predano_at"), nil, func(rows *sql.Rows) error {
		var p par
		err := rows.Scan(&p.dvojnik, &p.list, &p.predan)
		if err == nil && p.dvojnik == models.IDDvostrukogLista(p.list, p.predan) {
			parovi = append(parovi, p)
		}
		return err
	})
	for _, p := range parovi {
		if err == nil {
			err = preskociNecitljivList(makniDvojnikBezPotpisa(ctx, tx, p.list, p.dvojnik, p.predan))
		}
	}
	return err
}

// preskociNecitljivList zapiše u dnevnik list koji se ne da pročitati, a
// drugu grešku vraća
func preskociNecitljivList(err error) error {
	var g greskaVerzijeLista
	if !errors.As(err, &g) {
		return err
	}
	log.Printf("Dvojnik dnevnog lista nije provjeren: %v", g)
	return nil
}

func makniDvojnikBezPotpisa(ctx context.Context, tx *sql.Tx, id, dvojnik string, predan time.Time) error {
	verzije, err := verzijeListaTx(ctx, tx, id)
	if err != nil || len(verzije) == 0 || slices.ContainsFunc(potpisiVerzija(verzije), predan.Equal) {
		return err
	}
	if err := upisiIzvornikLista(ctx, tx, id, dvojnik, nil); err != nil {
		return err
	}
	return upisiDvojnika(ctx, tx, dvojnik, nil)
}

// naPotvrdi broji zapise čija promjena prava čeka potvrdu administratora
func naPotvrdi(ctx context.Context, db *sql.DB, zapisi []zapisKnjige) (int, error) {
	n := 0
	for _, z := range zapisi {
		if _, prava := ogradePrava[z.entitet]; !prava {
			continue
		}
		var ceka bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM prava_na_potvrdi
			WHERE entity = ? AND entity_id = ? AND stanje = ?)`, z.entitet, z.id, PravaCeka).Scan(&ceka); err != nil {
			return 0, err
		}
		if ceka {
			n++
		}
	}
	return n, nil
}
