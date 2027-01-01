package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Primjena verzija naslovnice dnevnika. U dnevniku COP-a na jednom računalu
// operater može preuzeti ili predati dežurstvo, a na drugom prije razmjene
// uprava može promijeniti naslovnicu (naziv, početak, kraj, napomenu). Svaka
// verzija u knjizi nosi cijelu naslovnicu, pa bi bez spajanja ostala samo
// kasnija izmjena. Površina neovjerenog dnevnika zato se slaže iz svih živih
// verzija po skupinama (apply_dijelovi.go): dežurni (DezurniID, DezurniIme,
// DezurniOd) zasebno od ostalih polja naslovnice.
//
// Ovjeren dnevnik i dalje ima prednost po pravilu u apply_dnevnik_ovjera.go:
// kad u povijesti postoji ovjerena verzija, stoji najnovija ovjerena bez
// spajanja. Ishod ovisi samo o skupu verzija, a ne o redu kojim su stigle, i
// primjena ne piše novu verziju.

var (
	dioDezurniDnevnika = &dioZapisa[models.Journal]{
		jednak: func(a, b *models.Journal) bool {
			return a.DezurniID == b.DezurniID && a.DezurniIme == b.DezurniIme && istiTrenutak(a.DezurniOd, b.DezurniOd)
		},
		prepisi: func(u, iz *models.Journal) {
			u.DezurniID, u.DezurniIme, u.DezurniOd = iz.DezurniID, iz.DezurniIme, iz.DezurniOd
		},
		praznoVrijedi: true,
	}
	dioOstalaNaslovnica = &dioZapisa[models.Journal]{
		jednak: func(a, b *models.Journal) bool {
			return reflect.DeepEqual(normaliziranaNaslovnica(*a), normaliziranaNaslovnica(*b))
		},
		prepisi: func(u, iz *models.Journal) {
			id, ime, od, upd := u.DezurniID, u.DezurniIme, u.DezurniOd, u.UpdatedAt
			*u = *iz
			u.DezurniID, u.DezurniIme, u.DezurniOd, u.UpdatedAt = id, ime, od, upd
		},
	}
	dijeloviDnevnika = []*dioZapisa[models.Journal]{dioDezurniDnevnika, dioOstalaNaslovnica}
)

// vrijemeDnevnika vraća vrijeme izmjene dnevnika za prepoznavanje zapisa spajanja
func vrijemeDnevnika(j *models.Journal) time.Time { return j.UpdatedAt }

// normaliziranaNaslovnica vraća dnevnik bez polja dežurnog, vremena izmjene
// i izvedenih polja te s vremenima u UTC-u bez monotoničnog sata, za usporedbu
// ostalih polja naslovnice
func normaliziranaNaslovnica(j models.Journal) models.Journal {
	j.DezurniID, j.DezurniIme, j.DezurniOd = "", "", nil
	j.UpdatedAt = time.Time{}
	j.CentarNaziv, j.AreaName, j.SheetCount, j.LastSheetOn, j.OpenTasks = "", "", 0, "", 0
	j.CreatedAt = j.CreatedAt.UTC().Round(0)
	j.StartedAt = normaliziranoVrijeme(j.StartedAt)
	j.EndedAt = normaliziranoVrijeme(j.EndedAt)
	j.ZakljucenoAt = normaliziranoVrijeme(j.ZakljucenoAt)
	return j
}

// normaliziranoVrijeme vraća trenutak u UTC-u bez monotoničnog sata; nil za nil
func normaliziranoVrijeme(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC().Round(0)
	return &u
}

// primijeniDnevnik stavlja na površinu primljeni dnevnik složen iz njegove
// povijesti u knjizi, u kanalu važeće verzije
func primijeniDnevnik(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	var j models.Journal
	if err := json.Unmarshal(v.Payload, &j); err != nil {
		return err
	}
	return postaviDnevnik(ctx, tx, v.EntityID, v.Channel, j)
}

// postaviDnevnik stavlja na površinu dnevnik id složen iz povijesti u knjizi
// (ovjerena verzija ima prednost, a neovjereni dnevnik slaže dežurnog i
// ostala polja naslovnice zasebno), a j kad knjiga nema živih verzija
func postaviDnevnik(ctx context.Context, tx *sql.Tx, id, kanal string, j models.Journal) error {
	povijest, err := povijestTx(ctx, tx, EntityJournals, id)
	if err != nil {
		return err
	}
	if len(povijest) > 0 {
		j, kanal = dnevnikIzPovijesti(povijest, kanal, j)
	}
	if _, err := tx.ExecContext(ctx, journalUpsert, journalArgs(&j)...); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, journalChannelUpdate, kanal, j.ID)
	return err
}

// dnevnikIzPovijesti bira dnevnik i njegov kanal iz povijesti (od najnovije):
// ovjerena verzija stoji kakva jest po pravilu apply_dnevnik_ovjera.go, a
// neovjereni dnevnik slaže dežurnog i ostala polja naslovnice iz živih verzija
func dnevnikIzPovijesti(povijest []ledger.Version, kanal string, j models.Journal) (models.Journal, string) {
	if izabrana := dnevnikNaPovrsini(povijest); verzijaOvjerenogDnevnika(izabrana) {
		var ovj models.Journal
		if json.Unmarshal(izabrana.Payload, &ovj) == nil {
			return ovj, izabrana.Channel
		}
		return j, kanal
	}
	if zive := ziveVerzijeDijelova(povijest, nil, vrijemeDnevnika); len(zive) > 0 {
		slozen, _ := sloziDijelove(zive, dijeloviDnevnika)
		return slozen, kanalSlozenogDnevnika(zive)
	}
	return j, kanal
}

// kanalSlozenogDnevnika vraća kanal verzije iz koje dolaze ostala polja
// naslovnice (područje i godina), ili kanal zadnje žive verzije
func kanalSlozenogDnevnika(zive []verzijaDijela[models.Journal]) string {
	if iz := zadnjaIzmjenaDijela(zive, dioOstalaNaslovnica); iz != nil && iz.Channel != "" {
		return iz.Channel
	}
	return zive[0].Channel
}

// zabiljeziSpojeniDnevnik prije lokalnog spremanja upisuje spojeno stanje
// dnevnika s površine u knjigu kad ga zadnja verzija nema, da sljedeća
// izmjena ima točnu prethodnicu
func (r *JournalRepository) zabiljeziSpojeniDnevnik(ctx context.Context, tx *sql.Tx, kanal string, j *models.Journal) error {
	zateceni, err := dnevnikUTx(ctx, tx, j.ID)
	if err != nil || zateceni == nil {
		return err
	}
	if j.UpdatedAt.Equal(zateceni.UpdatedAt) {
		j.UpdatedAt = j.UpdatedAt.Add(time.Nanosecond)
	}
	return zabiljeziSpojeno(ctx, tx, r.rec, kanal, EntityJournals, j.ID, zateceni, dijeloviDnevnika)
}
