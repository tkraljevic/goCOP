package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Bilješka i ispravak arhivske vrijednosti vezani su uz trenutak niza
// (letva, veličina, korak, vrijeme), i tablica na jednom trenutku drži samo
// jedan zapis. Knjiga ih zna imati dva s različitim identitetom: isti trenutak
// zapisan dvaput, na dva čvora ili prije nego što je jedan vidio drugi. Bez
// pravila bi na svakom čvoru ostao onaj koji je prvi stigao, a drugi bi pri
// svakoj razmjeni padao na jedinstvenom ključu. Zato na trenutku ostaje
// noviji zapis, isti na svim čvorovima ma kojim redom verzije stigle. Kad
// onaj koji stoji na trenutku bude obrisan, trenutak dobiva noviji od onih
// koji su u knjizi još živi (makniSTrenutka). Brisanje bilješke na izvoru
// zato daje spomenik svim bilješkama trenutka (BiljeskaRepository.Spremi).

// trenutakNiza je trenutak arhivskog niza uz koji stoji bilješka ili ispravak
type trenutakNiza struct {
	letva, velicina, korak string
	vrijeme                time.Time
}

// novijiNaTrenutku javlja ima li zapis a prednost pred zapisom b na istom
// trenutku: kasnije izmijenjen, a uz isto vrijeme izmjene veći identitet
func novijiNaTrenutku(aKad time.Time, aID string, bKad time.Time, bID string) bool {
	if !aKad.Equal(bKad) {
		return aKad.After(bKad)
	}
	return aID > bID
}

// mjestoNaTrenutku javlja smije li zapis id, izmijenjen u izmijenjeno, stati
// na trenutak u tablici. Kad trenutak drži drugi zapis, ostaje noviji: ako je
// to pridošli, drugi se miče s površine; ako nije, pridošli se preskače bez
// greške. Knjiga ostaje kakva jest, s obje verzije.
func mjestoNaTrenutku(ctx context.Context, tx *sql.Tx, tablica string, t trenutakNiza, id string, izmijenjeno time.Time) (bool, error) {
	var drugi string
	var drugiIzmijenjen time.Time
	err := tx.QueryRowContext(ctx, `SELECT id, updated_at FROM `+tablica+`
		WHERE letva=? AND velicina=? AND korak=? AND vrijeme=? AND id <> ?`,
		t.letva, t.velicina, t.korak, t.vrijeme.UTC(), id).Scan(&drugi, &drugiIzmijenjen)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil || !novijiNaTrenutku(izmijenjeno, id, drugiIzmijenjen, drugi) {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM `+tablica+` WHERE id = ?`, drugi)
	return err == nil, err
}

// zivNaTrenutku je verzija bilješke ili ispravka koji je u knjizi živ, ona
// koja po knjizi stoji na površini
type zivNaTrenutku struct {
	id, kanal  string
	sadrzaj    json.RawMessage // nil kad se sadržaj ne da pročitati
	trenutak   trenutakNiza
	izmijenjen time.Time
}

// naTrenutku javlja stoji li zapis na trenutku t; sadržaj koji se ne da
// pročitati ne stoji ni na jednom
func (z zivNaTrenutku) naTrenutku(t trenutakNiza) bool {
	return z.sadrzaj != nil && z.trenutak.letva == t.letva && z.trenutak.velicina == t.velicina &&
		z.trenutak.korak == t.korak && z.trenutak.vrijeme.Equal(t.vrijeme)
}

// ziviNaNizu: živa verzija stoji na nizu (letva, veličina, korak). Sadržaj
// koji nije JSON preskače se, da jedna pokvarena verzija ne zaustavi čitanje.
const ziviNaNizu = `CASE WHEN json_valid(w.payload) THEN json_extract(w.payload, '$.letva') = ?
	AND json_extract(w.payload, '$.velicina') = ? AND json_extract(w.payload, '$.korak') = ? END`

// ziviNaTrenutku su bilješke ili ispravci (entitet) koji su u knjizi živi i
// stoje na trenutku t, i oni kojih na površini nema jer je trenutak dobio
// noviji. Za svaki zapis gleda se verzija koja po knjizi stoji na površini
// (zadnjeZiveSIstomOznakom). Vrijeme se uspoređuje kao trenutak, ne kao
// tekst, jer ga sadržaj zna nositi u drugoj vremenskoj zoni.
func ziviNaTrenutku(ctx context.Context, tx *sql.Tx, entitet string, t trenutakNiza) ([]zivNaTrenutku, error) {
	rows, err := tx.QueryContext(ctx, verzijeKandidataUpit(ziviNaNizu)+redoslijedKandidata,
		entitet, entitet, t.letva, t.velicina, t.korak)
	if err != nil {
		return nil, err
	}
	zive, err := zadnjeZiveSIstomOznakom(rows, entitet)
	var out []zivNaTrenutku
	for _, v := range zive {
		if z := procitajZivog(v); z.naTrenutku(t) {
			out = append(out, z)
		}
	}
	return out, err
}

// procitajZivog čita živu verziju zapisa na trenutku; sadržaj s drugom
// oznakom zapisa ostaje prazan
func procitajZivog(v ledger.Version) zivNaTrenutku {
	z := zivNaTrenutku{id: v.EntityID, kanal: v.Channel}
	var polja struct {
		ID        uuid.UUID `json:"id"`
		Letva     string    `json:"letva"`
		Velicina  string    `json:"velicina"`
		Korak     string    `json:"korak"`
		Vrijeme   time.Time `json:"vrijeme"`
		UpdatedAt time.Time `json:"updated_at"`
	}
	if json.Unmarshal(v.Payload, &polja) == nil && polja.ID.String() == z.id {
		z.sadrzaj, z.izmijenjen = v.Payload, polja.UpdatedAt
		z.trenutak = trenutakNiza{polja.Letva, polja.Velicina, polja.Korak, polja.Vrijeme}
	}
	return z
}

// najnoviji je od živih zapisa trenutka onaj koji ima prednost (novijiNaTrenutku)
func najnoviji(zivi []zivNaTrenutku) zivNaTrenutku {
	n := zivi[0]
	for _, z := range zivi[1:] {
		if novijiNaTrenutku(z.izmijenjen, z.id, n.izmijenjen, n.id) {
			n = z
		}
	}
	return n
}

// makniSTrenutka miče s površine bilješku ili ispravak kojem je v (spomenik)
// zadnja verzija. Kad je on stajao na trenutku, trenutak dobiva onaj od
// zapisa koji su u knjizi još živi koji ima prednost, kao da maknuti nikad
// nije bio upisan. Bez toga bi trenutak ostao prazan na čvoru koji je imao
// oba zapisa, a pun na čvoru kojem je stariji stigao nakon brisanja i pri
// ponovnom pokretanju (ObnoviPovrsinu). primijeni stavlja zapis na površinu.
func makniSTrenutka(ctx context.Context, tx *sql.Tx, tablica string, v ledger.Version,
	primijeni func(context.Context, *sql.Tx, []byte) error) error {
	t, err := trenutakNaPovrsini(ctx, tx, tablica, v.EntityID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // nije na površini: trenutak drži drugi zapis ili nitko
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM `+tablica+` WHERE id = ?`, v.EntityID)
	}
	var zivi []zivNaTrenutku
	if err == nil {
		zivi, err = ziviNaTrenutku(ctx, tx, v.Entity, t)
	}
	if err != nil || len(zivi) == 0 {
		return err
	}
	return primijeni(ctx, tx, najnoviji(zivi).sadrzaj)
}

// trenutakNaPovrsini je trenutak na kojem bilješka ili ispravak stoji na
// površini; sql.ErrNoRows kad ga ondje nema
func trenutakNaPovrsini(ctx context.Context, tx *sql.Tx, tablica, id string) (t trenutakNiza, err error) {
	err = tx.QueryRowContext(ctx, `SELECT letva, velicina, korak, vrijeme FROM `+tablica+` WHERE id = ?`,
		id).Scan(&t.letva, &t.velicina, &t.korak, &t.vrijeme)
	return t, err
}

// vratiDrugiNaTrenutak: bilješka ili ispravak iz obrisane verzije v, kojeg u
// knjizi više nema, ustupa trenutak drugom koji je u knjizi na njemu živ, i
// javlja je li se to dogodilo. Bez drugoga ostaje kakav jest, kao i svaki
// zapis bez verzije.
func vratiDrugiNaTrenutak(ctx context.Context, db *sql.DB, v ledger.Version) (bool, error) {
	if v.Entity != EntityIspravci && v.Entity != EntityBiljeske {
		return false, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	ima, err := imaDrugiNaTrenutku(ctx, tx, v)
	if err != nil || !ima {
		return false, err
	}
	if err := primjene[v.Entity].brisanje(ctx, tx, v); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// imaDrugiNaTrenutku: bilješka ili ispravak iz verzije v stoji na površini, a
// na istom trenutku u knjizi je živ drugi
func imaDrugiNaTrenutku(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	t, err := trenutakNaPovrsini(ctx, tx, v.Entity, v.EntityID) // tablica se zove kao entitet
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	zivi, err := ziviNaTrenutku(ctx, tx, v.Entity, t)
	return len(zivi) > 0, err
}

// primijeniBiljesku stavlja primljenu bilješku arhive na površinu
func primijeniBiljesku(ctx context.Context, tx *sql.Tx, payload []byte) error {
	var b models.ArhivaBiljeska
	if err := json.Unmarshal(payload, &b); err != nil {
		return err
	}
	ide, err := mjestoNaTrenutku(ctx, tx, "arhiva_biljeske", trenutakNiza{b.Letva, b.Velicina, b.Korak, b.Vrijeme},
		b.ID.String(), b.UpdatedAt)
	if err != nil || !ide {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO arhiva_biljeske (id, letva, velicina, korak, vrijeme, vrsta, tekst, tko,
			created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET vrsta=excluded.vrsta, tekst=excluded.tekst,
			tko=excluded.tko, updated_at=excluded.updated_at`,
		b.ID.String(), b.Letva, b.Velicina, b.Korak, b.Vrijeme.UTC(), b.Vrsta, b.Tekst, b.Tko,
		b.CreatedAt.UTC(), b.UpdatedAt.UTC())
	return err
}

// primijeniIspravak stavlja primljeni ispravak arhive na površinu
func primijeniIspravak(ctx context.Context, tx *sql.Tx, payload []byte) error {
	var i models.ArhivaIspravak
	if err := json.Unmarshal(payload, &i); err != nil {
		return err
	}
	ide, err := mjestoNaTrenutku(ctx, tx, "arhiva_ispravci", trenutakNiza{i.Letva, i.Velicina, i.Korak, i.Vrijeme},
		i.ID.String(), i.UpdatedAt)
	if err != nil || !ide {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO arhiva_ispravci (id, letva, velicina, korak, vrijeme, vrijednost, staro,
			razlog, ispravio, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET vrijednost=excluded.vrijednost, staro=excluded.staro,
			razlog=excluded.razlog, ispravio=excluded.ispravio, updated_at=excluded.updated_at`,
		i.ID.String(), i.Letva, i.Velicina, i.Korak, i.Vrijeme.UTC(), i.Vrijednost, i.Staro,
		i.Razlog, i.Ispravio, i.CreatedAt.UTC(), i.UpdatedAt.UTC())
	return err
}
