package ledger

// Popravak vremena nastanka. Verzija s vremenom nastanka izvan godina od 1.
// do 9999. (IspravnoVrijeme) inače se ponaša kao da je nema: ne šalje se, ne
// odlučuje o površini i smije se obrisati kao neispravna. Za zapise kod
// kojih bi to vratilo ranije stanje (aplikacija ih zada) popravi se zato samo
// to vrijeme: novo je iz oznake verzije, pa je isto na svakom računalu, a
// verzija je dalje obična. Oznaka, autor i sadržaj ostaju isti i ne nastaje
// nova verzija.
//
// To je uz preseljenje sadržaja (PreseliSadrzaj u aplikaciji) druga iznimka
// od pravila da se knjiga ne prepisuje. Vrijeme nastanka ne određuje
// redoslijed, a otisak za odluke računa se iz sadržaja.

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// NastanakIzOznake je vrijeme nastanka po oznaci verzije. Ne ovisi o satu
// računala; oznaka bez upotrebljivog vremena daje 1. 1. 1970.
func NastanakIzOznake(versionID string) time.Time {
	if t, ima := VrijemeOznake(versionID); ima && IspravnoVrijeme(t) {
		return t
	}
	return time.Unix(0, 0).UTC()
}

// SNastankomIzOznake je ista verzija s vremenom nastanka iz oznake. Potpis
// autora pokriva staro vrijeme, pa s novim više ne vrijedi i skida se.
func SNastankomIzOznake(v Version) Version {
	v.CreatedAt, v.Potpis, v.KljucAutora = NastanakIzOznake(v.VersionID), "", ""
	return v
}

// PopraviNastanak u knjizi popravi vrijeme nastanka verzija zadanih entiteta,
// živih i brisanja, kojima je izvan godina od 1. do 9999. (SNastankomIzOznake).
// Zove se pri pokretanju, prije svega što knjigu čita ili potpisuje. Vraća
// koliko je verzija popravljeno i kojima je pritom skinut potpis.
func (r *Recorder) PopraviNastanak(ctx context.Context, entiteti ...string) (popravljeno int, bezPotpisa []string, err error) {
	if len(entiteti) == 0 {
		return 0, nil, nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()
	verzije, err := sNemogucimNastankom(ctx, tx, entiteti)
	if err == nil {
		bezPotpisa, err = r.upisiNastanak(ctx, tx, verzije)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return 0, nil, fmt.Errorf("popravak vremena nastanka: %w", err)
	}
	return len(verzije), bezPotpisa, nil
}

// upisiNastanak upisuje verzijama vrijeme iz oznake; vraća one kojima je
// skinut potpis. Verziju ovog računala prepoznaje se po tome što joj je
// vrijeme primanja jednako vremenu nastanka (PotpisiVlastiteStare), pa mora
// ostati prepoznata: ako je bilo jednako prije popravka, mijenja se i ono.
// Ako nije bilo, verzija je pod imenom ovog računala stigla izvana i ne smije
// se potpisati ni kad je primljena baš u trenutku iz oznake; tada se vrijeme
// primanja pomakne za milisekundu.
func (r *Recorder) upisiNastanak(ctx context.Context, tx *sql.Tx, verzije []Version) ([]string, error) {
	var bezPotpisa []string
	for _, v := range verzije {
		nastanak := NastanakIzOznake(v.VersionID)
		if _, err := tx.ExecContext(ctx, `UPDATE record_versions SET created_at = ?1, potpis = '', kljuc_autora = '',
			primljeno = CASE WHEN node_id <> ?2 THEN primljeno WHEN primljeno = created_at THEN ?1
				WHEN primljeno = ?1 THEN ?3 ELSE primljeno END WHERE version_id = ?4`,
			nastanak, r.nodeID, nastanak.Add(time.Millisecond), v.VersionID); err != nil {
			return nil, err
		}
		if v.Potpis != "" {
			bezPotpisa = append(bezPotpisa, v.VersionID)
		}
	}
	return bezPotpisa, nil
}

// sNemogucimNastankom su oznaka i potpis verzija koje PopraviNastanak mijenja
func sNemogucimNastankom(ctx context.Context, tx *sql.Tx, entiteti []string) ([]Version, error) {
	args := make([]any, len(entiteti))
	for i, e := range entiteti {
		args[i] = e
	}
	rows, err := tx.QueryContext(ctx, `SELECT version_id, potpis FROM record_versions
		WHERE entity IN (?`+strings.Repeat(",?", len(entiteti)-1)+`) AND `+izvanGodina+` ORDER BY version_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Version
	for err == nil && rows.Next() {
		var v Version
		err = rows.Scan(&v.VersionID, &v.Potpis)
		out = append(out, v)
	}
	if err == nil {
		err = rows.Err()
	}
	return out, err
}
