package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Obnova površine nakon što administrator iz knjige obriše neispravne verzije
// (ledger.Recorder.ObrisiNeispravne). Obrisana je verzija mogla stajati na
// površini, pa svaki pogođeni zapis dobiva onu koju po istim pravilima daje
// ono što je u knjizi ostalo (ApplyVersions), i kad mu redak već postoji.
// Nove verzije ne nastaju. Zapis kojem u knjizi nije ostala nijedna verzija
// za površinu ostaje kakav jest: nema se na što vratiti, a administrator
// dobije koliko ih je.

// ObnovaNakonBrisanja kaže što je ObnoviNakonBrisanja vratila, a što nije
type ObnovaNakonBrisanja struct {
	Obnovljeno int            // zapisi vraćeni na ono što stoji u knjizi
	BezVerzije map[string]int // zapisi bez ijedne verzije za površinu, po entitetu
	Neuspjelo  int            // zapisi kojima primjena nije prošla; čekaju među nedovršenima
	NaPotvrdi  int            // računi i dužnosti čija promjena prava čeka potvrdu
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
		for _, v := range obrisane {
			cekaOslonac(v)
		}
	}
	return o, err
}

func obnoviObrisane(ctx context.Context, db *sql.DB, rec *ledger.Recorder, obrisane []ledger.Version) (ObnovaNakonBrisanja, error) {
	o := ObnovaNakonBrisanja{BezVerzije: map[string]int{}}
	pogodjeni, err := o.saVerzijom(ctx, rec, obrisane)
	if err == nil {
		err = makniTragoveObrisanih(ctx, db, obrisane)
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
		o.Obnovljeno = max(0, len(pogodjeni)-o.Neuspjelo-o.NaPotvrdi)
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

// saVerzijom su različiti zapisi obrisanih verzija kojima je u knjizi ostala
// verzija koja smije na površinu (ispravnaZaPovrsinu); ostale prebroji
func (o *ObnovaNakonBrisanja) saVerzijom(ctx context.Context, rec *ledger.Recorder, obrisane []ledger.Version) ([]zapisKnjige, error) {
	var out []zapisKnjige
	vidjen := map[zapisKnjige]bool{}
	for _, v := range obrisane {
		z := zapisKnjige{v.Entity, v.EntityID}
		if vidjen[z] {
			continue
		}
		vidjen[z] = true
		povijest, err := rec.History(ctx, z.entitet, z.id)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(povijest, ispravnaZaPovrsinu) {
			o.BezVerzije[z.entitet]++
			continue
		}
		out = append(out, z)
	}
	return out, nil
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
// računalu, a primjena to ne bi maknula: potvrde prava i dvojnike listova
func makniTragoveObrisanih(ctx context.Context, db *sql.DB, obrisane []ledger.Version) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, v := range obrisane {
		if _, prava := ogradePrava[v.Entity]; prava {
			err = makniPotvrduObrisane(ctx, tx, v)
		} else if v.Entity == EntityVodocuvarski {
			err = makniDvojnikObrisane(ctx, tx, v)
		}
		if err != nil {
			return fmt.Errorf("ostatak obrisane verzije: %w", err)
		}
	}
	return tx.Commit()
}

// makniPotvrduObrisane miče promjenu prava koja je čekala potvrdu, a verzije
// više nema: potvrditi se ne može, a zapis se dotad ne bi dao mijenjati.
// Promjena iz sada zadnje verzije, koju je obrisana zamijenila, odlučuje se
// ponovno kao da je upravo stigla.
func makniPotvrduObrisane(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM prava_na_potvrdi WHERE (version_id = ? AND stanje = ?)
		OR (stanje = ? AND version_id = (SELECT MAX(version_id) FROM record_versions
			WHERE entity = ? AND entity_id = ? AND `+ledger.UvjetVremena("created_at")+`))`,
		v.VersionID, PravaCeka, PravaZamijenjeno, v.Entity, v.EntityID)
	return err
}

// makniDvojnikObrisane miče s površine list potpisa koji je nosila samo
// obrisana verzija v, kad je u knjizi ostala neka verzija tog lista. Primjena
// zna samo za potpise iz knjige (upisiDvojnike), pa bi takav dvojnik ostao, a
// drugo računalo s istom knjigom ga ne bi imalo.
func makniDvojnikObrisane(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	var l models.VodocuvarskiList
	if json.Unmarshal(v.Payload, &l) != nil || !l.Predan() {
		return nil // nečitljiv ili nepredan list nema dvojnika
	}
	verzije, err := verzijeListaTx(ctx, tx, v.EntityID)
	if err != nil || len(verzije) == 0 || slices.ContainsFunc(potpisiVerzija(verzije), l.PredanoAt.Equal) {
		return err
	}
	dvojnik := models.IDDvostrukogLista(v.EntityID, *l.PredanoAt)
	if err := upisiIzvornikLista(ctx, tx, v.EntityID, dvojnik, nil); err != nil {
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
