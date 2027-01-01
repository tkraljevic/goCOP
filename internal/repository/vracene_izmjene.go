package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Kad ovo računalo prvi put krene s pravilom o zadnjoj pravoj izmjeni
// (apply_racun_izmjena.go), obnova površine vrati izmjene računa koje je
// prije pregazila prijava s drugog računala. Administrator to mora vidjeti:
// nekome opet vrijedi druga lozinka, a netko je opet isključen ili bez uprave.
// Popis je samo na ovom računalu i ne nosi ni lozinke ni njihove sažetke.

// oznakaVracenih je ime pod kojim data_fixups pamti da je popis složen
const oznakaVracenih = "racuni-zadnja-prava-izmjena"

// VracenaIzmjena je račun kojem je prvo pokretanje vratilo pregaženu izmjenu
type VracenaIzmjena struct {
	Racun string
	Ime   string
	// Vraceno kaže što se promijenilo, riječima za administratora
	Vraceno []string
	// Pregledati: prava iz zastarjele prijave potvrđena su ključem mreže, pa
	// su ostala drukčija nego u zadnjoj izmjeni
	Pregledati bool
	Kad        time.Time
}

// pregazenRacun je račun s površine prije obnove. potvrdjeno: prava mogu ostati
// po zastarjeloj prijavi (imaPotvrdu), pa se nakon obnove uspoređuju s onima iz
// verzije koja odlučuje (vazeca).
type pregazenRacun struct {
	id         string
	u          models.User
	potvrdjeno bool
	vazeca     ledger.Version
}

// ObnoviRacunePrviPut je obnova površine (obnovi) pri pokretanju. Prvi put
// uspoređuje pregažene račune prije i poslije nje i upiše što se vratilo;
// kasnije samo obnovi. Popis je i kad obnova javi grešku, ali se tada pri
// sljedećem pokretanju slaže iznova.
func ObnoviRacunePrviPut(ctx context.Context, db *sql.DB, obnovi func() error) ([]VracenaIzmjena, error) {
	prije, prviPut, err := pregazeniRacuni(ctx, db)
	greska := obnovi()
	if err != nil || !prviPut {
		return nil, errors.Join(greska, err)
	}
	vracene, err := usporediRacune(ctx, db, prije)
	if err == nil {
		err = zapisiVracene(ctx, db, vracene, greska == nil)
	}
	return vracene, errors.Join(greska, err)
}

// pregazeniRacuni su računi sa zastarjelom verzijom u knjizi, kakvi su na
// površini; false kad je popis na ovom računalu već složen
func pregazeniRacuni(ctx context.Context, db *sql.DB) ([]pregazenRacun, bool, error) {
	if err := stvoriPopisPopravaka(ctx, db); err != nil {
		return nil, false, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	var slozen int
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM data_fixups WHERE name = ?`, oznakaVracenih).Scan(&slozen)
	if err != nil || slozen > 0 {
		return nil, false, err
	}
	racuni, err := idsOf(ctx, tx, `SELECT id FROM users ORDER BY username`)
	var out []pregazenRacun
	for _, id := range racuni {
		if err == nil {
			out, err = dodajPregazen(ctx, tx, out, id)
		}
	}
	return out, true, err
}

// dodajPregazen dodaje račun id kad u knjizi ima zastarjelu verziju, i kad ona
// nije zadnja: stariji program ju je mogao ostaviti na površini
func dodajPregazen(ctx context.Context, tx *sql.Tx, out []pregazenRacun, id string) ([]pregazenRacun, error) {
	verzije, err := sveVerzijeTx(ctx, tx, EntityUsers, id)
	vrijede, stare := poIzmjeni(EntityUsers, verzije)
	if err != nil || len(stare) == 0 {
		return out, err
	}
	p := pregazenRacun{id: id, vazeca: vrijede[len(vrijede)-1]}
	p.u, err = getUserTx(ctx, tx, id)
	if err == nil {
		p.potvrdjeno, err = imaPotvrdu(ctx, tx, p.vazeca, stare)
	}
	return append(out, p), err
}

// imaPotvrdu: ključ mreže je potvrdio neku od zastarjelih verzija računa.
// Zastarjela koju je odbio ne mijenja prava. Kad je odbio verziju koja
// odlučuje, prava su drukčija jer je tako odlučeno, pa ni to ne treba
// pregledati.
func imaPotvrdu(ctx context.Context, tx *sql.Tx, vazeca ledger.Version, stare []ledger.Version) (bool, error) {
	odluke, _, err := odlukeZaStanje(ctx, tx, EntityUsers, vazeca.EntityID)
	if odluke.odbijena(vazeca.VersionID) {
		return false, err
	}
	for _, z := range stare {
		if _, potvrdeno := odluke.potvrde[z.VersionID]; potvrdeno {
			return true, err
		}
	}
	return false, err
}

// usporediRacune javlja što je obnova promijenila na računima iz prije
func usporediRacune(ctx context.Context, db *sql.DB, prije []pregazenRacun) ([]VracenaIzmjena, error) {
	var out []VracenaIzmjena
	kad := time.Now().UTC()
	for _, p := range prije {
		poslije, err := getUserTx(ctx, db, p.id)
		obrisan := errors.Is(err, sql.ErrNoRows)
		if err != nil && !obrisan {
			return out, err
		}
		v := VracenaIzmjena{Racun: p.id, Ime: p.u.FullName, Pregledati: p.pregledati(poslije), Kad: kad, Vraceno: stoSeVratilo(p.u, poslije)}
		if obrisan {
			v.Vraceno, v.Pregledati = []string{"račun je opet obrisan"}, false
		}
		if len(v.Vraceno) > 0 || v.Pregledati {
			out = append(out, v)
		}
	}
	return out, nil
}

// pregledati javlja da su uprava, uključenost ili lozinka na računu nakon
// obnove ostale po potvrđenoj prijavi, a ne po verziji koja odlučuje
func (p pregazenRacun) pregledati(u models.User) bool {
	if !p.potvrdjeno {
		return false
	}
	var iz userVersion
	err := json.Unmarshal(p.vazeca.Payload, &iz)
	return err != nil || u.IsGlobalAdmin != iz.IsGlobalAdmin || u.IsActive != iz.IsActive || u.PasswordHash != iz.PasswordHash
}

// vracenaLozinka ne kaže da je lozinka stara ili nova: administrator to ne može
// znati, a osoba zna koju je zadnju postavila
const vracenaLozinka = "vrijedi zadnja postavljena lozinka"

// stoSeVratilo su razlike dvaju stanja računa, riječima
func stoSeVratilo(prije, poslije models.User) []string {
	var out []string
	if prije.IsGlobalAdmin != poslije.IsGlobalAdmin {
		out = append(out, map[bool]string{true: "osoba je opet globalni administrator", false: "osoba više nije globalni administrator"}[poslije.IsGlobalAdmin])
	}
	if prije.PasswordHash != poslije.PasswordHash || prije.MustChangePassword != poslije.MustChangePassword {
		out = append(out, vracenaLozinka)
	}
	if prije.IsActive != poslije.IsActive {
		out = append(out, map[bool]string{true: "račun je opet uključen", false: "račun je opet isključen"}[poslije.IsActive])
	}
	if ostaliPodaci(prije) != ostaliPodaci(poslije) {
		out = append(out, "ostali podaci")
	}
	return out
}

// ostaliPodaci su podaci računa bez lozinke, uprave, uključenosti i vremena
// upisa, za usporedbu
func ostaliPodaci(u models.User) string {
	u.PasswordHash, u.MustChangePassword, u.IsGlobalAdmin, u.IsActive, u.LastLoginAt, u.UpdatedAt = "", false, false, false, nil, time.Time{}
	s, _ := json.Marshal(u) // račun iz baze uvijek se da zapisati
	return string(s)
}

// zapisiVracene upisuje popis za Održavanje baze; dovrseno: popis se više ne
// slaže
func zapisiVracene(ctx context.Context, db *sql.DB, vracene []VracenaIzmjena, dovrseno bool) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, v := range vracene {
		if err == nil {
			_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO vracene_izmjene_racuna (racun, ime, vraceno, pregledati, kad) VALUES (?, ?, ?, ?, ?)`,
				v.Racun, v.Ime, strings.Join(v.Vraceno, ", "), boolToInt(v.Pregledati), v.Kad)
		}
	}
	if err == nil && dovrseno {
		_, err = tx.ExecContext(ctx, `INSERT INTO data_fixups (name, applied_at, changed) VALUES (?, ?, ?)`, oznakaVracenih, time.Now().UTC(), len(vracene))
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// VraceneIzmjene je popis računa kojima je prvo pokretanje vratilo pregaženu
// izmjenu, po imenu
func VraceneIzmjene(ctx context.Context, db *sql.DB) ([]VracenaIzmjena, error) {
	rows, err := db.QueryContext(ctx, `SELECT racun, ime, vraceno, pregledati, kad FROM vracene_izmjene_racuna ORDER BY ime, racun`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VracenaIzmjena
	for err == nil && rows.Next() {
		var v VracenaIzmjena
		var vraceno string
		if err = rows.Scan(&v.Racun, &v.Ime, &vraceno, &v.Pregledati, &v.Kad); vraceno != "" {
			v.Vraceno = strings.Split(vraceno, ", ")
		}
		out = append(out, v)
	}
	return out, errors.Join(err, rows.Err())
}
