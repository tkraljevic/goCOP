package repository

// Dužnost pokazuje na račun koji ju je dodijelio (assigned_by), a taj račun može
// biti obrisan na računalu koje za dužnost još ne zna. Obrisani račun više neće
// stići, pa bi dužnost na tom računalu i na svakom novom čekala zauvijek, a
// drugdje bi vrijedila. Zato je na površini bez dodjelitelja, svugdje jednako. U
// knjizi dodjelitelj ostaje, a ako se račun vrati, vrati se i on.

import (
	"context"
	"database/sql"

	"gocop/internal/models"
)

// dodjelitelj je račun koji se uz dužnost upisuje na površinu kao njezin
// dodjelitelj; prazno kad ga nema ili je obrisan. Račun koji još nije stigao
// ostaje upisan, pa dužnost čeka njega.
func dodjelitelj(ctx context.Context, tx *sql.Tx, d models.Duty) (*string, error) {
	if d.AssignedBy == nil {
		return nil, nil
	}
	id := d.AssignedBy.String()
	ima, err := naPovrsini(ctx, tx, EntityUsers, id)
	if err != nil || ima {
		return &id, err
	}
	obrisan, err := imaSpomenik(ctx, tx, EntityUsers, id)
	if err != nil || obrisan {
		return nil, err
	}
	return &id, nil
}

// odvojiDodjele priprema račun koji odlazi s površine: dužnosti koje je
// dodijelio ostaju bez dodjelitelja. Račun koji nitko nije brisao, nego je
// odbijen, ne odlazi dok takve dužnosti ima, nego ostaje isključen i bez uprave,
// i tada javlja true; makne ga obnova pri pokretanju kad dužnosti više ne bude.
func odvojiDodjele(ctx context.Context, tx *sql.Tx, id string) (ostaje bool, err error) {
	obrisan, err := imaSpomenik(ctx, tx, EntityUsers, id)
	if err != nil {
		return false, err
	}
	if obrisan {
		_, err = tx.ExecContext(ctx, `UPDATE duties SET assigned_by = NULL WHERE assigned_by = ?`, id)
		return false, err
	}
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM duties WHERE assigned_by = ?)`, id).Scan(&ostaje)
	if err == nil && ostaje {
		_, err = tx.ExecContext(ctx, `UPDATE users SET is_global_admin = 0, is_active = 0 WHERE id = ?`, id)
	}
	return ostaje, err
}

// vratiDodjele ponovno stavlja na površinu dužnosti bez dodjelitelja koje je po
// knjizi dodijelio račun koji se vraća
func vratiDodjele(ctx context.Context, tx *sql.Tx, id string) error {
	duznosti, err := idsOf(ctx, tx, `SELECT d.id FROM duties d WHERE d.assigned_by IS NULL AND EXISTS (
		SELECT 1 FROM record_versions w WHERE w.entity = ? AND w.entity_id = d.id AND w.archived = 0 AND `+ziveDjeceUvjet+`)`,
		EntityDuties, "$.assigned_by", id)
	if err != nil {
		return err
	}
	for _, d := range duznosti {
		v, err := zadnjaIspravnaTx(ctx, tx, EntityDuties, d)
		if err == nil {
			err = vratiDijete(ctx, tx, v)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
