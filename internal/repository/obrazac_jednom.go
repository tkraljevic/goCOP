package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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

// zapisPostojiIliObrisan javlja da zapis pod oznakom iz obrasca već postoji
// na površini ili je obrisan u knjizi verzija, pa ga ponovno slanje ne smije
// ni ponovno upisati ni vratiti.
func zapisPostojiIliObrisan(ctx context.Context, tx *sql.Tx, entitet, id string) (bool, error) {
	ima, err := naPovrsini(ctx, tx, entitet, id)
	if err != nil || ima {
		return ima, err
	}
	return zapisObrisan(ctx, tx, entitet, id)
}

// SaveEntryJednom upisuje zapis kojem je oznaku dao obrazac, osim kad zapis s
// tom oznakom već postoji ili je obrisan. Redni broj dodjeljuje se tek kod
// stvarnog upisa.
func (r *JournalRepository) SaveEntryJednom(ctx context.Context, e *models.JournalEntry) error {
	now := time.Now().UTC()
	if e.CreatedAt.IsZero() {
		e.CreatedAt = now
	}
	e.UpdatedAt = now
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ima, err := zapisPostojiIliObrisan(ctx, tx, EntityJournalEntries, e.ID)
	if err != nil {
		return err
	}
	if ima {
		return ErrObrazacUpisan
	}
	if err := r.upisiUpisUTx(ctx, tx, e); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveJournalJednom otvara novi dnevnik kojem je oznaku dao obrazac, osim kad
// dnevnik s tom oznakom već postoji ili je obrisan.
func (r *JournalRepository) SaveJournalJednom(ctx context.Context, j *models.Journal) error {
	now := time.Now().UTC()
	if j.CreatedAt.IsZero() {
		j.CreatedAt = now
	}
	j.UpdatedAt = now
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ima, err := zapisPostojiIliObrisan(ctx, tx, EntityJournals, j.ID)
	if err != nil {
		return err
	}
	if ima {
		return ErrObrazacUpisan
	}
	if err := r.upisiDnevnikUTx(ctx, tx, j); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *JournalRepository) upisiDnevnikUTx(ctx context.Context, tx *sql.Tx, j *models.Journal) error {
	if _, err := tx.ExecContext(ctx, journalUpsert, journalArgs(j)...); err != nil {
		return fmt.Errorf("greška pri upisu dnevnika: %w", err)
	}
	channel := journalChannel(j)
	if _, err := tx.ExecContext(ctx, `UPDATE journals SET channel = ? WHERE id = ?`, channel, j.ID); err != nil {
		return err
	}
	_, err := r.rec.RecordIn(ctx, tx, channel, EntityJournals, j.ID, j)
	return err
}

// SaveNacrtJednom upisuje novi nacrt akta kojem je oznaku dao obrazac, osim
// kad akt s tom oznakom već postoji (nacrt ili ovjeren) ili je obrisan.
func (r *AktiRepository) SaveNacrtJednom(ctx context.Context, a *models.Akt) error {
	if a.Status != models.AktNacrt || a.Broj != 0 {
		return fmt.Errorf("upis nacrta: akt %s nije nacrt", a.Oznaka())
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ima, err := zapisPostojiIliObrisan(ctx, tx, EntityAkti, a.ID)
	if err != nil {
		return err
	}
	if ima {
		return ErrObrazacUpisan
	}
	if err := r.upisiAkt(ctx, tx, a); err != nil {
		return err
	}
	return tx.Commit()
}
