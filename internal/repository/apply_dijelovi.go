package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"gocop/internal/ledger"
)

// Slaganje zapisa iz povijesti po skupinama polja. Za zapise koje prije
// razmjene mogu neovisno mijenjati dva ili više računala (objavljena prijava,
// upis u dnevniku, naslovnica dnevnika COP-a), svaka verzija u knjizi nosi
// cijeli zapis kakav je tada bio na tom računalu. Svaka skupina polja zato se
// uzima iz zadnje žive verzije koja ju je svjesno promijenila prema verziji
// na koju se nastavlja (Supersedes), a ne iz zadnje verzije uopće. Ishod
// ovisi samo o skupu verzija, a ne o redu kojim su stigle, i primjena ne
// piše novu verziju.

// dioZapisa je skupina polja zapisa tipa T koja se u povijesti spaja zasebno.
// praznoVrijedi treba skupini koja se smije isprazniti (npr. predano
// dežurstvo): kad prethodnice verzije nema u knjizi (sažeta je ili još nije
// stigla), vrijedi ono što verzija nosi, i kad je prazno. Bez toga bi se
// vratila vrijednost iz starije verzije.
type dioZapisa[T any] struct {
	jednak        func(a, b *T) bool
	prepisi       func(u, iz *T)
	nepovratno    func(a *T) bool
	praznoVrijedi bool
}

// verzijaDijela je živa verzija zapisa iz knjige s pročitanim sadržajem i
// vremenom izmjene za prepoznavanje zapisa spajanja
type verzijaDijela[T any] struct {
	ledger.Version
	zapis   T
	mijenja time.Time
}

// ziveVerzijeDijelova čita žive, čitljive verzije iz povijesti (od najnovije)
// koje prolaze provjeru dopusten; nečitljive i arhivirane preskače
func ziveVerzijeDijelova[T any](povijest []ledger.Version, dopusten func(*T) bool, vrijeme func(*T) time.Time) []verzijaDijela[T] {
	var out []verzijaDijela[T]
	for _, v := range povijest {
		x := verzijaDijela[T]{Version: v}
		if v.Archived || json.Unmarshal(v.Payload, &x.zapis) != nil {
			continue
		}
		if dopusten != nil && !dopusten(&x.zapis) {
			continue
		}
		x.mijenja = vrijeme(&x.zapis)
		out = append(out, x)
	}
	return out
}

// sloziDijelove slaže zapis iz živih verzija (od najnovije): osnova je
// zadnja živa verzija, a svaka skupina dolazi iz zadnje verzije koja ju je
// svjesno promijenila; javlja je li nešto dopunjeno
func sloziDijelove[T any](zive []verzijaDijela[T], dijelovi []*dioZapisa[T]) (T, bool) {
	spojeno, promijenjeno := zive[0].zapis, false
	poOznaci := indeksVerzijaDijelova(zive)
	for _, d := range dijelovi {
		if iz := zadnjaIzmjenaPoIndeksu(zive, poOznaci, d); iz != nil && !d.jednak(&spojeno, &iz.zapis) {
			d.prepisi(&spojeno, &iz.zapis)
			promijenjeno = true
		}
	}
	return spojeno, promijenjeno
}

// zadnjaIzmjenaDijela je zadnja živa verzija koja je svjesno promijenila
// skupinu d; nil kad je nijedna nije promijenila
func zadnjaIzmjenaDijela[T any](zive []verzijaDijela[T], d *dioZapisa[T]) *verzijaDijela[T] {
	return zadnjaIzmjenaPoIndeksu(zive, indeksVerzijaDijelova(zive), d)
}

// indeksVerzijaDijelova slaže kazalo živih verzija po oznaci verzije
func indeksVerzijaDijelova[T any](zive []verzijaDijela[T]) map[string]*T {
	out := make(map[string]*T, len(zive))
	for i := range zive {
		out[zive[i].VersionID] = &zive[i].zapis
	}
	return out
}

// zadnjaIzmjenaPoIndeksu traži zadnju verziju koja je promijenila skupinu d
func zadnjaIzmjenaPoIndeksu[T any](zive []verzijaDijela[T], poOznaci map[string]*T, d *dioZapisa[T]) *verzijaDijela[T] {
	for i := range zive {
		if promijenilaDio(zive, i, poOznaci, d) {
			return &zive[i]
		}
	}
	return nil
}

// promijenilaDio javlja je li i-ta verzija svjesno promijenila skupinu d
// prema verziji koju je zamijenila. Kad te verzije nema, promjena je svaki
// upisani dio, a uz praznoVrijedi i prazan. Zapis spajanja nije ničija
// izmjena; vrijedi samo za ono čega u starijim verzijama nema.
func promijenilaDio[T any](zive []verzijaDijela[T], i int, poOznaci map[string]*T, d *dioZapisa[T]) bool {
	v, starije := &zive[i], zive[i+1:]
	if d.nepovratno != nil && !d.nepovratno(&v.zapis) {
		return false
	}
	var nula T
	if jeZapisSpajanja(v, starije) {
		return !d.jednak(&v.zapis, &nula) && !imaDioZapisa(starije, &v.zapis, d)
	}
	if p := poOznaci[v.Supersedes]; p != nil {
		return !d.jednak(&v.zapis, p)
	}
	return bezPrethodnice(v, d) || !d.jednak(&v.zapis, &nula)
}

// bezPrethodnice javlja da se verzija nastavlja na onu koje u knjizi nema, a
// skupina d se smije isprazniti, pa vrijedi i kad je prazna
func bezPrethodnice[T any](v *verzijaDijela[T], d *dioZapisa[T]) bool {
	return d.praznoVrijedi && v.Supersedes != ""
}

// jeZapisSpajanja javlja da je verzija samo spojeno stanje starijih,
// upisano prije lokalne izmjene: nosi vrijeme izmjene jedne od starijih
func jeZapisSpajanja[T any](v *verzijaDijela[T], starije []verzijaDijela[T]) bool {
	if v.mijenja.IsZero() {
		return false
	}
	for i := range starije {
		if starije[i].mijenja.Equal(v.mijenja) {
			return true
		}
	}
	return false
}

// imaDioZapisa javlja nosi li neka od verzija skupinu d jednaku kao na p
func imaDioZapisa[T any](verzije []verzijaDijela[T], p *T, d *dioZapisa[T]) bool {
	for i := range verzije {
		if d.jednak(&verzije[i].zapis, p) {
			return true
		}
	}
	return false
}

// sviDijeloviJednaki javlja slažu li se zapisi a i b u svim skupinama
func sviDijeloviJednaki[T any](a, b *T, dijelovi []*dioZapisa[T]) bool {
	for _, d := range dijelovi {
		if !d.jednak(a, b) {
			return false
		}
	}
	return true
}

// zabiljeziSpojeno upisuje u knjigu zapis kakav je sad na površini kad ga
// zadnja verzija u knjizi nema takvog u svim skupinama polja: zatečeno
// stanje je spoj izmjena s dva računala. Zapis nosi isto vrijeme izmjene
// kao površina, pa ga slaganje prepoznaje kao zapis spajanja.
func zabiljeziSpojeno[T any](ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, kanal, entitet, id string, zateceno *T, dijelovi []*dioZapisa[T]) error {
	zadnja, ima, arhivirana, err := zadnjaVerzijaDijelaTx[T](ctx, tx, entitet, id)
	if err != nil || !ima {
		return err
	}
	if !arhivirana && sviDijeloviJednaki(&zadnja, zateceno, dijelovi) {
		return nil
	}
	_, err = rec.RecordIn(ctx, tx, kanal, entitet, id, zateceno)
	return err
}

// zadnjaVerzijaDijelaTx čita zadnju verziju zapisa iz knjige u transakciji tx
func zadnjaVerzijaDijelaTx[T any](ctx context.Context, tx *sql.Tx, entitet, id string) (zapis T, ima, arhivirana bool, err error) {
	var sadrzaj string
	err = tx.QueryRowContext(ctx, `SELECT archived, payload FROM record_versions
		WHERE entity = ? AND entity_id = ? ORDER BY version_id DESC LIMIT 1`, entitet, id).Scan(&arhivirana, &sadrzaj)
	if errors.Is(err, sql.ErrNoRows) {
		return zapis, false, false, nil
	}
	if err == nil && !arhivirana {
		err = json.Unmarshal([]byte(sadrzaj), &zapis)
	}
	if err != nil {
		return zapis, false, false, fmt.Errorf("čitanje zadnje verzije (%s): %w", entitet, err)
	}
	return zapis, true, arhivirana, nil
}

// mijenjaSlozeno javlja mijenja li uklanjanje verzije id ishod slaganja
// dijelova zapisa iz živih verzija povijesti ili uklanja jedinu čitljivu
func mijenjaSlozeno[T any](povijest []ledger.Version, id string, dopusten func(*T) bool, vrijeme func(*T) time.Time, dijelovi []*dioZapisa[T]) bool {
	sve := ziveVerzijeDijelova(povijest, dopusten, vrijeme)
	if len(sve) == 0 {
		return false
	}
	bez := ziveVerzijeDijelova(bezVerzije(povijest, id), dopusten, vrijeme)
	if len(bez) == 0 {
		return true
	}
	a, _ := sloziDijelove(sve, dijelovi)
	b, _ := sloziDijelove(bez, dijelovi)
	return !reflect.DeepEqual(a, b)
}
