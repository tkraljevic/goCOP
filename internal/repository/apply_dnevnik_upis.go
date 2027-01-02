package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Primjena verzija upisa dnevnika. Isti upis mogu prije razmjene mijenjati
// dva ili tri računala: na jednom se nalog poništi, na drugom označi
// izvedenim, a na trećem davatelj upiše odgovor. Svaka verzija u knjizi nosi
// cijeli upis kakav je tada bio na tom računalu, pa zadnja sama ne zna za
// izmjene s drugih računala. Površina se zato slaže iz svih živih verzija
// u knjizi (apply_dijelovi.go): poništenje, stanje naloga i odgovor davatelja
// uzimaju se iz zadnje verzije koja ih je svjesno promijenila prema verziji
// na koju se nastavlja (Supersedes). Poništenje se u programu ne povlači, pa
// jednom upisano poništenje nikad ne nestaje.
//
// Ishod ovisi samo o skupu verzija, a ne o redu kojim su stigle. Primjena ne
// piše novu verziju. Sažimanje zato čuva različite verzije i prethodnice
// (pravilaSazimanja). Računalo na starijem izdanju i dalje pokazuje zadnju
// verziju, a nakon nadogradnje mu površinu ispravi obnova pri pokretanju.

var (
	dioPonistenjeUpisa = &dioZapisa[models.JournalEntry]{
		jednak: func(a, b *models.JournalEntry) bool {
			return a.Voided == b.Voided && a.VoidReason == b.VoidReason && a.VoidedBy == b.VoidedBy
		},
		prepisi: func(u, iz *models.JournalEntry) {
			u.Voided, u.VoidReason, u.VoidedBy = iz.Voided, iz.VoidReason, iz.VoidedBy
			if !iz.UpdatedAt.IsZero() {
				u.UpdatedAt = iz.UpdatedAt
			}
		},
		nepovratno: func(a *models.JournalEntry) bool { return a.Voided },
	}
	dioStanjeUpisa = &dioZapisa[models.JournalEntry]{
		jednak:  func(a, b *models.JournalEntry) bool { return a.Status == b.Status },
		prepisi: func(u, iz *models.JournalEntry) { u.Status = iz.Status },
	}
	dioOdgovorUpisa = &dioZapisa[models.JournalEntry]{
		jednak: func(a, b *models.JournalEntry) bool {
			return a.Odgovor == b.Odgovor && a.OdgovorNapomena == b.OdgovorNapomena && istiTrenutak(a.OdgovorAt, b.OdgovorAt)
		},
		prepisi: func(u, iz *models.JournalEntry) {
			u.Odgovor, u.OdgovorNapomena, u.OdgovorAt = iz.Odgovor, iz.OdgovorNapomena, iz.OdgovorAt
		},
	}
	dijeloviUpisa = []*dioZapisa[models.JournalEntry]{dioPonistenjeUpisa, dioStanjeUpisa, dioOdgovorUpisa}
)

// vrijemeUpisa vraća vrijeme zadnje izmjene upisa za prepoznavanje zapisa spajanja
func vrijemeUpisa(e *models.JournalEntry) time.Time { return e.UpdatedAt }

// primijeniUpisDnevnika stavlja na površinu upis primljene verzije v, složen
// iz svih njegovih živih verzija u knjizi
func primijeniUpisDnevnika(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	var e models.JournalEntry
	if err := json.Unmarshal(v.Payload, &e); err != nil {
		return err
	}
	return postaviUpisDnevnika(ctx, tx, v.EntityID, e)
}

// postaviUpisDnevnika stavlja na površinu upis id složen iz njegovih živih
// verzija u knjizi, a upis e kad ih knjiga nema
func postaviUpisDnevnika(ctx context.Context, tx *sql.Tx, id string, e models.JournalEntry) error {
	povijest, err := povijestTx(ctx, tx, EntityJournalEntries, id)
	if err != nil {
		return err
	}
	if zive := ziveVerzijeDijelova(povijest, nil, vrijemeUpisa); len(zive) > 0 {
		e, _ = sloziDijelove(zive, dijeloviUpisa)
	}
	_, err = tx.ExecContext(ctx, entryUpsert, entryArgs(&e)...)
	return err
}

// zabiljeziSpojeniUpis prije lokalnog spremanja upisuje spojeno stanje upisa
// s površine u knjigu kad ga zadnja verzija nema, da sljedeća izmjena ima
// točnu prethodnicu
func (r *JournalRepository) zabiljeziSpojeniUpis(ctx context.Context, tx *sql.Tx, kanal string, e *models.JournalEntry) error {
	zateceni, err := upisUTx(ctx, tx, e.ID)
	if errors.Is(err, ErrUpisNijePronaden) {
		return nil
	}
	if err != nil {
		return err
	}
	if e.UpdatedAt.Equal(zateceni.UpdatedAt) {
		e.UpdatedAt = e.UpdatedAt.Add(time.Nanosecond)
	}
	return zabiljeziSpojeno(ctx, tx, r.rec, kanal, EntityJournalEntries, e.ID, zateceni, dijeloviUpisa)
}
