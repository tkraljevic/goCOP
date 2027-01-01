package repository

// Privremene dužnosti (privremeno imenovanje): zadani datum, istek s
// prestankom redovne i izvanredne obrane i dužnost privremene uprave iz koje
// je zaduženje dodijeljeno. Stvarni istek (expires_at) računa servis na svakom
// računalu; ovdje se samo čita i upisuje, bez verzije u knjizi.

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// ovisiOZapis je dužnost iz koje je zaduženje dodijeljeno, za stupac ovisi_o
func ovisiOZapis(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

// ovisiOIzZapisa čita stupac ovisi_o; prazno ili neispravno je nil
func ovisiOIzZapisa(s string) *uuid.UUID {
	id, err := uuid.Parse(s)
	if err != nil {
		return nil
	}
	return &id
}

// PrivremeneSIstekom su aktivne privremene dužnosti kojima istek ovisi o
// obrani ili o drugoj dužnosti, i one kojima je istek već prošao: poništen
// akt o prekidu obrane vraća ih. I dužnost za koju čeka potvrda promjene prava
// je među njima: na površini je onakva kakva vrijedi, pa joj se računa i istek.
func (r *UserRepository) PrivremeneSIstekom() ([]models.Duty, error) {
	ctx := context.Background()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	ids, err := idsOf(ctx, tx, `SELECT id FROM duties
		WHERE is_active = 1 AND is_temporary = 1 AND (istece_s_obranom = 1 OR ovisi_o <> '')
		ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	out := make([]models.Duty, 0, len(ids))
	for _, id := range ids {
		d, err := getDutyTx(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// PostaviIstek upisuje izračunat istek dužnosti, samo na ovom računalu. Verzije u
// knjizi nema: svako ga računalo računa samo, iz akata i dužnosti koje su svugdje
// isti, pa se time ništa ne mijenja u ime onoga tko je dužnost dodijelio. Verzija bi
// nosila cijelu dužnost, kakva je ovdje, i vratila bi opoziv ili rok za koji ovo
// računalo još ne zna.
func (r *UserRepository) PostaviIstek(id uuid.UUID, istek *time.Time) error {
	_, err := r.db.ExecContext(context.Background(), `UPDATE duties SET expires_at = ? WHERE id = ?`, nullTime(istek), id.String())
	return err
}

// istekPrimljene je istek primljene dužnosti d za površinu. Istek koji se računa ovo
// je računalo već izračunalo, pa ga primljeni zapis ne mijenja, osim kad mu je zadani
// dan raniji. Dužnost koje dotad nije bilo, ili joj se istek ne da pročitati, do
// izračuna ima istek iz zapisa, a opozvanoj se istek više ne računa.
func istekPrimljene(ctx context.Context, tx *sql.Tx, d models.Duty) (*time.Time, error) {
	if !d.IsActive || !preracunavaSe(d) {
		return d.ExpiresAt, nil
	}
	cur, err := duznostSPovrsine(ctx, tx, d.ID.String())
	if err == nil && cur != nil && preracunavaSe(*cur) && !necitljivoVrijeme(cur.ExpiresAt) {
		return ranijiKraj(cur.ExpiresAt, d.Rok), nil
	}
	return ranijiKraj(d.ExpiresAt, d.Rok), err
}

// ranijiKraj je raniji od dvaju krajeva; nil je bez kraja
func ranijiKraj(a, b *time.Time) *time.Time {
	if a == nil || b != nil && b.Before(*a) {
		return b
	}
	return a
}

// ---- kad je dužnost opozvana ----

// VrijemeOpoziva je kad je dužnost id opozvana: vrijeme iz oznake prvog opoziva koji
// vrijedi, pa je isto na svakom računalu. false kad opoziva u knjizi nema.
func (r *UserRepository) VrijemeOpoziva(id uuid.UUID) (time.Time, bool, error) {
	opoziv, err := r.opozivDuznosti(id)
	t, ima := ledger.VrijemeOznake(opoziv)
	return t, ima && err == nil, err
}

// opozivDuznosti je opozivIzKnjige u vlastitoj transakciji
func (r *UserRepository) opozivDuznosti(id uuid.UUID) (string, error) {
	ctx := context.Background()
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	return opozivIzKnjige(ctx, tx, id.String())
}

// opozivIzKnjige je oznaka opoziva po kojem je dužnost id opozvana; prazna kad
// takvog u knjizi nema
func opozivIzKnjige(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	s, mjerodavno, err := stanjeIzKnjige(ctx, tx, ogradePrava[EntityDuties], EntityDuties, id)
	if err != nil || mjerodavno {
		return s.opoziv, err
	}
	return prviOpoziv(ctx, tx, id)
}
