package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

	"gocop/internal/ledger"
	"gocop/internal/models"

	"github.com/google/uuid"
)

// prijepisLetavaObjekta je jednokratni prijepis za 0.0.92 (Odluke
// (19. 12. 2026.)). Očitanje letve upisano preko očitanja objekta prije
// 0.0.92 nije dobilo vrstu bilješke, kvalitetu ni napomenu objekta, pa je
// procjena ili sumnjiv vodostaj s objekta na letvi ulazio u račun kao
// izmjeren. Isto vrijedi za odraze, koje su programi pisali od 15. do
// 29. 11. 2026. Prijepis ih upisuje istim putem kao izmjena objekta
// (upisiNaLetvu), s verzijom u knjizi, i samo za očitanja objekta s
// nepouzdanom vrstom ili kvalitetom. Dira samo očitanja objekta čija je
// zadnja verzija nastala na ovom računalu, i od njih samo letve čija je
// zadnja verzija također nastala ovdje: ostala računala prijepis dobiju
// razmjenom, pa svaka letva dobije jednu verziju, a letvu koju je drugo
// računalo ispravilo stari objekt ne pregazi (nalaz pregleda #1123).
// Očitanje objekta koje je zadnje mijenjalo računalo koje više ne radi zato
// ostaje kakvo jest, dok ga netko ne izmijeni. Očitanje objekta čiji se
// prijepis ne da izvesti preskoči se i zapiše u dnevnik, a program se
// pokrene. Popravak se ipak zabilježi kao izveden, pa dnevnik kaže da
// takvo očitanje objekta treba ponovno spremiti.
var prijepisLetavaObjekta = fixup{name: "letve-objekta-vrsta-kvaliteta", run: prepisiLetveObjekata}

// prepisiLetveObjekata vraća koliko je očitanja letava prepisano
func prepisiLetveObjekata(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder) (int, error) {
	ids, err := ocitanjaObjekataZaPrijepis(ctx, tx, rec.Cvor())
	if err != nil {
		return 0, err
	}
	r := &ReadingRepository{rec: rec}
	prepisano, preskoceno := 0, 0
	for _, id := range ids {
		n, preskoceno1, err := r.prepisiPodTockom(ctx, tx, id)
		prepisano += n
		if preskoceno1 {
			preskoceno++
		}
		if err != nil {
			return prepisano, err
		}
	}
	if preskoceno > 0 {
		log.Printf("Prijepis letava objekta: prepisano %d očitanja letava, preskočeno %d očitanja objekta. "+
			"Prijepis se više neće ponoviti, pa preskočena očitanja objekta treba ponovno spremiti.", prepisano, preskoceno)
	}
	return prepisano, nil
}

// prepisiPodTockom prepisuje letve jednog očitanja objekta pod točkom
// spremanja. Kad prijepis ne uspije, npr. jer se vrijeme očitanja ne da
// pročitati, vrati se sve što je za to očitanje napisano, na letvama i u
// knjizi, a očitanje se preskoči (preskoceno) i zapiše u dnevnik: koji
// objekt i koja letva, i da ga treba ponovno spremiti. Zapis novije sheme i
// greška same točke spremanja vraćaju se: prvi preskače cijeli popravak do
// nadogradnje (RunFixups), a drugi znači da baza ne radi.
func (r *ReadingRepository) prepisiPodTockom(ctx context.Context, tx *sql.Tx, id string) (n int, preskoceno bool, err error) {
	if _, err := tx.ExecContext(ctx, `SAVEPOINT prijepis_objekta`); err != nil {
		return 0, false, err
	}
	n, err = r.prepisiLetveObjekta(ctx, tx, id)
	switch {
	case errors.Is(err, ledger.ErrNovijaShema):
		return n, false, err
	case err != nil:
		log.Printf("Prijepis letava objekta: preskočeno očitanje objekta %s: %v. Kad se prijepis dovrši, za njega se više neće ponavljati; "+
			"ponovno spremi to očitanje objekta, da mu letve dobiju vrstu, kvalitetu i napomenu.", opisOcitanja(ctx, tx, id), err)
		if _, err := tx.ExecContext(ctx, `ROLLBACK TO prijepis_objekta`); err != nil {
			return 0, true, err
		}
		n, preskoceno = 0, true
	}
	_, err = tx.ExecContext(ctx, `RELEASE prijepis_objekta`)
	return n, preskoceno, err
}

// opisOcitanja je očitanje za dnevnik: objekt ili letva, vrijeme kako
// stoji u bazi i oznaka. Što se ne da pročitati, izostaje.
func opisOcitanja(ctx context.Context, tx *sql.Tx, id string) string {
	var mjesto, kad sql.NullString
	redak := tx.QueryRowContext(ctx, `SELECT COALESCE(st.name, s.name), CAST(r.measured_at AS TEXT) FROM readings r
		LEFT JOIN structures st ON st.id = r.structure_id LEFT JOIN stations s ON s.id = r.station_id
		WHERE r.id = ?`, id)
	_ = redak.Scan(&mjesto, &kad) // opis je samo za dnevnik; bez njega ostaje oznaka
	return strings.Join(slices.DeleteFunc([]string{mjesto.String, kad.String, id}, func(d string) bool { return d == "" }), ", ")
}

// ocitanjaObjekataZaPrijepis su očitanja objekta s vrstom bilješke ili
// kvalitetom izvan popisa pouzdanih kojima je zadnja verzija s računala cvor
func ocitanjaObjekataZaPrijepis(ctx context.Context, tx *sql.Tx, cvor string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.id FROM readings r
		WHERE COALESCE(r.structure_id, '') <> ''
			AND (r.vrsta_biljeske NOT IN (`+popisSQL(models.PouzdaneVrsteRucnog)+`)
				OR r.quality NOT IN (`+popisSQL(models.PouzdaneKvalitete)+`))
			AND (SELECT v.node_id FROM record_versions v WHERE v.entity = ? AND v.entity_id = r.id
				AND `+ledger.UvjetVremena("v.created_at")+` ORDER BY v.version_id DESC LIMIT 1) = ?
		ORDER BY r.id`, EntityReadings, cvor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// popisSQL je popis stalnih vrijednosti za IN (…)
func popisSQL(vrijednosti []string) string {
	return "'" + strings.Join(vrijednosti, "', '") + "'"
}

// prepisiLetveObjekta upisuje očitanjima letava upisanima preko očitanja
// objekta id i njegovim odrazima vrstu, kvalitetu i napomenu kakve bi
// dobila izmjenom objekta; vraća koliko ih se promijenilo
func (r *ReadingRepository) prepisiLetveObjekta(ctx context.Context, tx *sql.Tx, id string) (int, error) {
	objekt, err := getReadingTx(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range letveObjekta(objekt) {
		prepisano, err := r.prepisiLetvu(ctx, tx, objekt, id)
		if err != nil {
			return n, fmt.Errorf("letva %s: %w", opisOcitanja(ctx, tx, id.String()), err)
		}
		if prepisano {
			n++
		}
	}
	return n, nil
}

// letveObjekta su moguća očitanja letava očitanja objekta, za obje strane:
// upisana preko objekta (od 29. 11. 2026.) i odrazi (od 15. do 29. 11.).
// upisiNaLetvu postojećem očitanju letve ne mijenja izvor ni oznaku
// objekta, pa odraz i nakon prijepisa ostaje odraz istog očitanja objekta.
func letveObjekta(objekt *models.Reading) []uuid.UUID {
	return []uuid.UUID{idPrekoObjekta(objekt.ID, prvaStrana), idPrekoObjekta(objekt.ID, drugaStrana),
		idOdraza(objekt.ID.String(), prvaStrana), idOdraza(objekt.ID.String(), drugaStrana)}
}

// prepisiLetvu prepisuje jedno očitanje letve očitanja objekta; javlja je
// li se promijenilo. Strana bez očitanja letve nema što prepisati, a letvu
// čiju zadnju verziju nije napisalo ovo računalo prijepis ne dira.
func (r *ReadingRepository) prepisiLetvu(ctx context.Context, tx *sql.Tx, objekt *models.Reading, id uuid.UUID) (bool, error) {
	naLetvi, err := getReadingTx(ctx, tx, id.String())
	if err != nil || naLetvi == nil {
		return false, err
	}
	o := vodostajNaLetvi(objekt, naLetvi.ID, naLetvi.StationID, naLetvi.LevelCm)
	o.KotaCm, o.Jedinica = naLetvi.KotaCm, naLetvi.Jedinica
	if isteOznake(&o, naLetvi) {
		return false, nil
	}
	ovdje, err := zadnjaVerzijaOvdje(ctx, tx, naLetvi.ID.String(), r.rec.Cvor())
	if err != nil || !ovdje {
		return false, err
	}
	return true, r.upisiNaLetvu(ctx, tx, &o)
}

// isteOznake javlja imaju li dva očitanja istu vrstu, kvalitetu i napomenu
func isteOznake(a, b *models.Reading) bool {
	return a.VrstaBiljeske == b.VrstaBiljeske && a.Quality == b.Quality && a.Note == b.Note
}

// zadnjaVerzijaOvdje javlja je li zadnju verziju očitanja id u knjizi
// napisalo računalo cvor. Očitanje bez verzije nije njegovo.
func zadnjaVerzijaOvdje(ctx context.Context, tx *sql.Tx, id, cvor string) (bool, error) {
	var autor string
	err := tx.QueryRowContext(ctx, `SELECT node_id FROM record_versions WHERE entity = ? AND entity_id = ?
		AND `+ledger.UvjetVremena("created_at")+` ORDER BY version_id DESC LIMIT 1`, EntityReadings, id).Scan(&autor)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && autor == cvor, err
}
