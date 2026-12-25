package repository

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Zapisi iz obrasca s jednokratnom oznakom (models.ZapisIzObrasca). Postoji li
// zapis već gleda se u istoj transakciji u kojoj se upisuje, pa ni dva
// istodobna slanja istog obrasca ne upišu dva.

// ErrObrazacUpisan: zapis iz istog obrasca već postoji, ništa nije upisano
var ErrObrazacUpisan = errors.New("ovaj obrazac je već upisan")

// SavePrometJednom upisuje retke jednog poteza, osim kad potez s istom vezom
// već postoji
func (r *MtsRepository) SavePrometJednom(ctx context.Context, veza string, redci []models.Promet) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var ima bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM mts_promet WHERE veza_id = ?)`, veza).Scan(&ima); err != nil {
		return err
	}
	if ima {
		return ErrObrazacUpisan
	}
	if err := r.upisiPromet(ctx, tx, redci); err != nil {
		return err
	}
	return tx.Commit()
}

// oznakaIzObrasca vraća oznaku pod kojom se upisuje zapis iz obrasca. Obrisan
// zapis ne oživljava, nego ponovno upisan dobije drugu oznaku, izvedenu iz
// njegove. I ona je stalna, pa isto poslano dvaput ni tada ne upiše dva.
func oznakaIzObrasca(id string, obrisan func(id string) (bool, error)) (string, error) {
	for {
		da, err := obrisan(id)
		if err != nil || !da {
			return id, err
		}
		id = models.ZapisIzObrasca("poslije-brisanja", "", id).String()
	}
}

// CreateJednom upisuje novo očitanje kojem je oznaku dao obrazac, osim kad
// takvo već postoji. Poslije poziva rd.ID je oznaka upisanog, i kad je upisano
// ranije.
func (r *ReadingRepository) CreateJednom(ctx context.Context, rd *models.Reading) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id, err := oznakaIzObrasca(rd.ID.String(), func(id string) (bool, error) { return zapisObrisan(ctx, tx, EntityReadings, id) })
	if err != nil {
		return err
	}
	rd.ID = uuid.MustParse(id)
	postojece, err := getReadingTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if postojece != nil {
		return ErrObrazacUpisan
	}
	now := time.Now().UTC()
	rd.CreatedAt, rd.UpdatedAt = now, now
	if err := r.upisiNovo(ctx, tx, rd); err != nil {
		return err
	}
	return tx.Commit()
}

// OznakaIzObrasca vraća oznaku pod kojom se nacrt iz obrasca sprema ili je već
// spremljen
func (r *PrijavaRepository) OznakaIzObrasca(ctx context.Context, id string) (string, error) {
	return oznakaIzObrasca(id, func(id string) (bool, error) {
		v, err := r.rec.Latest(ctx, EntityPrijave, id)
		if errors.Is(err, ledger.ErrNoVersion) {
			return false, nil
		}
		return err == nil && v.Archived, err
	})
}

// SaveZadatakJednom upisuje zadatak kojem je oznaku dao obrazac, osim kad
// takav već postoji. Poslije poziva z.ID je oznaka upisanog, i kad je upisan
// ranije.
func (r *VodocuvarRepository) SaveZadatakJednom(ctx context.Context, z *models.Zadatak) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id, err := oznakaIzObrasca(z.ID, func(id string) (bool, error) { return zapisObrisan(ctx, tx, EntityZadaci, id) })
	if err != nil {
		return err
	}
	z.ID = id
	var ima bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM vodocuvarski_zadaci WHERE id = ?)`, id).Scan(&ima); err != nil {
		return err
	}
	if ima {
		return ErrObrazacUpisan
	}
	if err := r.upisiZadatak(ctx, tx, z); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveUpisJednom dodaje bilješku rukovoditelja na list, osim kad na listu već
// stoji bilješka s istom oznakom obrasca. Poslije poziva l.ID je oznaka lista.
func (r *VodocuvarRepository) SaveUpisJednom(ctx context.Context, l *models.VodocuvarskiList, upis models.UpisRukovoditelja) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if l.ID == "" {
		l.ID = models.IDListaVodocuvara(l.UserID, l.Datum)
	}
	if err := dopuniSPovrsine(ctx, tx, l); err != nil {
		return err
	}
	if upis.Oznaka != "" && slices.ContainsFunc(l.Upisi, func(u models.UpisRukovoditelja) bool { return u.Oznaka == upis.Oznaka }) {
		return ErrObrazacUpisan
	}
	l.Upisi = append(l.Upisi, upis)
	if err := r.upisiListStanja(ctx, tx, l); err != nil {
		return err
	}
	return tx.Commit()
}
