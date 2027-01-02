package repository

// Izmjene računa i dužnosti s računala koje tek dobije ključ mreže. Inače ih ono potpiše
// (potpisiVlastitu) i vrijede svugdje. Kad nakon toga stalna prava globalnog
// administratora ne bi imao nitko, a bez tih izmjena bi ih netko imao, ne potpisuje se
// nijedna: sve čekaju na popisu kao da su stigle s drugog računala, a na površini je ono
// što vrijedi i drugdje. Gledaju se sve zajedno, jer uprava zna ovisiti o više njih, npr. o
// računu i njegovoj dužnosti. Administrator zatim odlučuje o jednoj po jednoj, a
// ostajeUprava zaustavi onu koja bi oduzela zadnja stalna prava.

import (
	"cmp"
	"context"
	"database/sql"
	"errors"

	"gocop/internal/ledger"
)

// vlastiteCekaju je ErrZadnjiAdministrator za izmjene koje preuzimanje ključa mreže nije
// potpisalo
type vlastiteCekaju struct{}

func (vlastiteCekaju) Error() string {
	return "izmjene računa i dužnosti s ovog računala čekaju odluku na stranici Stanje razmjene, " +
		"jer nakon svih njih nitko ne bi imao trajna prava globalnog administratora"
}

func (vlastiteCekaju) Is(target error) bool { return target == ErrZadnjiAdministrator }

// potpisiUzPregled je potpisiBezGubitkaUprave poslije nadoknadiPregled: što je računalo
// primilo bez ključa usporedi se s odlukama prije nego što išta potpiše
func potpisiUzPregled(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze) (int, error) {
	if err := nadoknadiPregled(ctx, tx); err != nil {
		return 0, err
	}
	return potpisiBezGubitkaUprave(ctx, tx, rec, potpis)
}

// potpisiBezGubitkaUprave je potpisiSve koji vlastite izmjene ne potpiše kad bi zbog njih
// svi ostali bez uprave; tada vraća vlastiteCekaju, uz ono što je preskočeno
// (odvojiPreskoceno) kad je i toga bilo.
// Kad uprave nema ni bez njih, potpisuje ih. Ako je pritom neki račun preskočen, čekaju:
// možda je upravo on uprava, a to se ne vidi dok se ne da pročitati.
func potpisiBezGubitkaUprave(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze) (int, error) {
	var neuskladjeni *NeuskladjeniRacuni
	sve := func() (int, error) {
		n, err := potpisiSve(ctx, tx, rec, potpis)
		errors.As(err, &neuskladjeni)
		return n, err
	}
	bezVlastitih := func() (int, error) {
		if err := zadrziVlastite(ctx, tx, obnoviOsimIsteklih); err != nil {
			return 0, err
		}
		return sve()
	}
	n, err := akoOstajeUprava(ctx, tx, sve)
	if !errors.Is(err, ErrZadnjiAdministrator) {
		return n, err
	}
	neuskladjeni = nil
	n, err = akoOstajeUprava(ctx, tx, bezVlastitih)
	if errors.Is(err, ErrZadnjiAdministrator) {
		if neuskladjeni == nil {
			return sve()
		}
		n, err = bezVlastitih()
	}
	if err == nil || ostaloPotpisano(err) {
		err = errors.Join(vlastiteCekaju{}, err)
	}
	return n, err
}

// obnoviOsimIsteklih je obnoviUzRacun koji preskače račun kojem je uprava istekla, a još nije
// usklađen. Uz njega bi promjena koja čeka prošla bez odluke; uskladiIstekle je poslije ovoga
// najprije odbije, pa račun obnovi. Preskače i račun koji se ne da pročitati: njega poslije
// ovoga javi potpisiZapise, a ostali se zbog njega ne zaustavljaju.
func obnoviOsimIsteklih(ctx context.Context, tx *sql.Tx, entitet, id string) error {
	if entitet != EntityUsers {
		return obnoviUzRacun(ctx, tx, entitet, id)
	}
	p, err := procitajRacunPrije(ctx, tx, id)
	switch {
	case err != nil && !greskaBaze(ctx, err):
		cekaOslonac(ledger.Version{Entity: entitet, EntityID: id})
		return nil
	case err != nil || p.istekla:
		return err
	}
	return obnoviUzRacun(ctx, tx, entitet, id)
}

// akoOstajeUprava zove potpisi, a kad nakon toga stalne uprave nema na ovom računalu ili
// na ostalima, sve vrati kako je bilo, uz ErrZadnjiAdministrator
func akoOstajeUprava(ctx context.Context, tx *sql.Tx, potpisi func() (int, error)) (int, error) {
	n := 0
	var greska, preskoceno error
	err := uSavepointu(ctx, tx, func() (err error) {
		n, err = potpisi()
		preskoceno, err = odvojiPreskoceno(err)
		if err == nil {
			err = ostajeAdministrator(ctx, tx)
		}
		if err == nil && n > 0 { // bez novog potpisa drugdje se ništa ne mijenja
			err = ostajeDrugdje(ctx, tx)
		}
		return err
	}, func(e error) { n, greska = 0, e })
	return n, cmp.Or(err, greska, preskoceno)
}

// errProba vraća savepoint probe na staro
var errProba = errors.New("samo proba")

// ostajeDrugdje je ostajeAdministrator za ostala računala: uprava koju daje samo vlastita
// izmjena bez potpisa (npr. iza promjene iz ureda koja čeka) ondje ne vrijedi. Za račun s
// vlastitom izmjenom koji se ne da pročitati ne zna se što drugdje vrijedi, pa se ne broji.
func ostajeDrugdje(ctx context.Context, tx *sql.Tx) error {
	var ishod error
	err := uSavepointu(ctx, tx, func() error {
		necitljivi := map[string]bool{}
		err := zadrziVlastite(ctx, tx, func(ctx context.Context, tx *sql.Tx, entitet, id string) error {
			return obnoviUProbi(ctx, tx, entitet, id, necitljivi)
		})
		if err == nil {
			err = ostajeAdministratorBez(ctx, tx, necitljivi)
		}
		return cmp.Or(err, errProba)
	}, func(e error) { ishod = e })
	if errors.Is(ishod, errProba) {
		ishod = nil
	}
	return cmp.Or(err, ishod)
}

// obnoviUProbi je obnoviUSavepointu za ostajeDrugdje; račun koji se ne da pročitati ne
// obnavlja, nego ga doda među necitljive
func obnoviUProbi(ctx context.Context, tx *sql.Tx, entitet, id string, necitljivi map[string]bool) error {
	if entitet == EntityUsers {
		_, _, err := stanjeIzKnjige(ctx, tx, ogradePrava[entitet], entitet, id)
		if err != nil && !greskaBaze(ctx, err) {
			necitljivi[id] = true
			return nil
		}
		if err != nil {
			return err
		}
	}
	return obnoviUSavepointu(ctx, tx, entitet, id)
}

// zadrziVlastite: izmjene računa i dužnosti s ovog računala više se ne vode kao vlastite
// (vlastitaZadrzana), nego vrijede koliko i drugdje, a zapisi se obnove, računi prvi
func zadrziVlastite(ctx context.Context, tx *sql.Tx, obnovi func(ctx context.Context, tx *sql.Tx, entitet, id string) error) error {
	var zapisi [][2]string
	err := citajRedove(ctx, tx, `SELECT DISTINCT v.entity, v.entity_id FROM prava_vlastite p JOIN record_versions v ON v.version_id = p.version_id
		WHERE p.kljucem <> ? ORDER BY v.entity = ? DESC, v.entity_id`, []any{vlastitaZadrzana, EntityUsers}, func(rows *sql.Rows) error {
		var z [2]string
		err := rows.Scan(&z[0], &z[1])
		zapisi = append(zapisi, z)
		return err
	})
	if err == nil {
		_, err = tx.ExecContext(ctx, `UPDATE prava_vlastite SET kljucem = ?1 WHERE kljucem <> ?1`, vlastitaZadrzana)
	}
	for _, z := range zapisi {
		if err == nil {
			err = uZapisu(z, obnovi(ctx, tx, z[0], z[1]))
		}
	}
	return err
}
