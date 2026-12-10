package pomocnik

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Osobni ključ pomoćnika (Odluke (29. 11. 2026.), 2): svaki korisnik sam
// izradi ključ u Profilu i upiše ga u program s modelom, koji s njim ulazi
// na /mcp u njegovo ime. Ključ nosi samo korisnika; ovlasti se čitaju pri
// svakom zahtjevu, pa dužnost koja istekne istekne i ključu. Ključ je
// lokalan za čvor (tablica pomocnik_kljucevi, ne putuje razmjenom), a u
// bazi je samo njegov sažetak.

// predmetakKljuca stoji ispred svakog ključa, da se u programu s modelom
// vidi čemu služi
const predmetakKljuca = "gocop_"

// bajtovaKljuca: ključ je 32 nasumična bajta
const bajtovaKljuca = 32

// Granice imena ključa i broja ključeva jednog korisnika
const (
	NajviseZnakovaImena = 60
	NajviseKljuceva     = 20
)

// Greške ključeva
var (
	ErrNemaKljuca       = errors.New("ključ ne postoji ili je opozvan")
	ErrImeKljuca        = fmt.Errorf("upiši ime ključa, najviše %d znakova", NajviseZnakovaImena)
	ErrPrevisheKljuceva = fmt.Errorf("imaš već %d ključeva; opozovi one koje više ne koristiš", NajviseKljuceva)
)

// KljucPomocnika je jedan ključ u popisu: bez samog ključa i bez sažetka.
// Upis: ključ smije zvati alate za upis na /mcp (uključuje ga korisnik u
// Profilu, zadano je isključeno).
type KljucPomocnika struct {
	ID             string
	KorisnikID     string
	Ime            string
	Izraden        time.Time
	ZadnjaUpotreba *time.Time
	Upis           bool
}

// Kljucevi su osobni ključevi pomoćnika u bazi čvora (gocop.db)
type Kljucevi struct {
	db  *sql.DB
	sat func() time.Time
}

// NoviKljucevi rade nad bazom čvora
func NoviKljucevi(db *sql.DB) *Kljucevi {
	return &Kljucevi{db: db, sat: time.Now}
}

// SetSat zamjenjuje sat (za testove)
func (k *Kljucevi) SetSat(sat func() time.Time) { k.sat = sat }

// sazetakKljuca je SHA-256 ključa; ključ je dug i nasumičan, pa sažetak
// bez soli ne otkriva ništa
func sazetakKljuca(kljuc string) string {
	s := sha256.Sum256([]byte(kljuc))
	return hex.EncodeToString(s[:])
}

// noviKljuc je predmetak i 32 nasumična bajta
func noviKljuc() string {
	b := make([]byte, bajtovaKljuca)
	_, _ = rand.Read(b) // crypto/rand.Read ne vraća grešku (Go 1.24+)
	return predmetakKljuca + base64.RawURLEncoding.EncodeToString(b)
}

// oblikKljuca: predmetak i 32 bajta; ostalo se i ne traži u bazi
func oblikKljuca(kljuc string) bool {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(kljuc, predmetakKljuca))
	return strings.HasPrefix(kljuc, predmetakKljuca) && err == nil && len(b) == bajtovaKljuca
}

// ImeKljuca čisti ime ključa: bez razmaka na rubovima, bez kontrolnih
// znakova, od jednog do NajviseZnakovaImena znakova
func ImeKljuca(ime string) (string, error) {
	ime = strings.TrimSpace(ime)
	if ime == "" || utf8.RuneCountInString(ime) > NajviseZnakovaImena || strings.IndexFunc(ime, unicode.IsControl) >= 0 {
		return "", ErrImeKljuca
	}
	return ime, nil
}

// Izradi izrađuje novi ključ korisnika i vraća ga jedini put: u bazu ide
// samo sažetak
func (k *Kljucevi) Izradi(ctx context.Context, korisnikID, ime string) (string, KljucPomocnika, error) {
	ime, err := ImeKljuca(ime)
	if err != nil {
		return "", KljucPomocnika{}, err
	}
	var n int
	if err := k.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pomocnik_kljucevi
		WHERE korisnik_id = ? AND opozvan IS NULL`, korisnikID).Scan(&n); err != nil {
		return "", KljucPomocnika{}, err
	}
	if n >= NajviseKljuceva {
		return "", KljucPomocnika{}, ErrPrevisheKljuceva
	}
	tajna := noviKljuc()
	kp := KljucPomocnika{ID: uuid.NewString(), KorisnikID: korisnikID, Ime: ime, Izraden: k.sat().UTC()}
	_, err = k.db.ExecContext(ctx, `INSERT INTO pomocnik_kljucevi (id, korisnik_id, ime, sazetak, izraden)
		VALUES (?, ?, ?, ?, ?)`, kp.ID, kp.KorisnikID, kp.Ime, sazetakKljuca(tajna), kp.Izraden)
	if err != nil {
		return "", KljucPomocnika{}, err
	}
	return tajna, kp, nil
}

// Popis su ključevi korisnika koji nisu opozvani, najnoviji prvi
func (k *Kljucevi) Popis(ctx context.Context, korisnikID string) ([]KljucPomocnika, error) {
	rows, err := k.db.QueryContext(ctx, `SELECT id, korisnik_id, ime, izraden, zadnja_upotreba, upis
		FROM pomocnik_kljucevi WHERE korisnik_id = ? AND opozvan IS NULL
		ORDER BY izraden DESC, id`, korisnikID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KljucPomocnika
	for rows.Next() {
		var kp KljucPomocnika
		var zadnja sql.NullTime
		if err := rows.Scan(&kp.ID, &kp.KorisnikID, &kp.Ime, &kp.Izraden, &zadnja, &kp.Upis); err != nil {
			return nil, err
		}
		if zadnja.Valid {
			kp.ZadnjaUpotreba = &zadnja.Time
		}
		out = append(out, kp)
	}
	return out, rows.Err()
}

// Opozovi opoziva ključ korisnika; tuđi ili već opozvan ključ je ErrNemaKljuca
func (k *Kljucevi) Opozovi(ctx context.Context, korisnikID, id string) error {
	res, err := k.db.ExecContext(ctx, `UPDATE pomocnik_kljucevi SET opozvan = ?
		WHERE id = ? AND korisnik_id = ? AND opozvan IS NULL`, k.sat().UTC(), id, korisnikID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNemaKljuca
	}
	return err
}

// PostaviUpis uključuje ili isključuje upis na vlastitom ključu; tuđi ili
// opozvan ključ je ErrNemaKljuca
func (k *Kljucevi) PostaviUpis(ctx context.Context, korisnikID, id string, upis bool) error {
	res, err := k.db.ExecContext(ctx, `UPDATE pomocnik_kljucevi SET upis = ?
		WHERE id = ? AND korisnik_id = ? AND opozvan IS NULL`, upis, id, korisnikID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNemaKljuca
	}
	return err
}

// Provjeri traži ključ koji nije opozvan i vraća korisnika i ključ.
// Neispravan, nepoznat ili opozvan ključ je ErrNemaKljuca.
func (k *Kljucevi) Provjeri(ctx context.Context, tajna string) (KljucPomocnika, error) {
	if !oblikKljuca(tajna) {
		return KljucPomocnika{}, ErrNemaKljuca
	}
	var kp KljucPomocnika
	err := k.db.QueryRowContext(ctx, `SELECT id, korisnik_id, ime, izraden, upis FROM pomocnik_kljucevi
		WHERE sazetak = ? AND opozvan IS NULL`, sazetakKljuca(tajna)).Scan(&kp.ID, &kp.KorisnikID, &kp.Ime, &kp.Izraden, &kp.Upis)
	if errors.Is(err, sql.ErrNoRows) {
		return KljucPomocnika{}, ErrNemaKljuca
	}
	return kp, err
}

// Upotrijebljen upisuje zadnju upotrebu ključa
func (k *Kljucevi) Upotrijebljen(ctx context.Context, id string) error {
	_, err := k.db.ExecContext(ctx, `UPDATE pomocnik_kljucevi SET zadnja_upotreba = ? WHERE id = ?`, k.sat().UTC(), id)
	return err
}
