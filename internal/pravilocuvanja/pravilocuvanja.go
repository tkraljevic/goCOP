// Paket pravilocuvanja je goCOP-ovo pravilo čuvanja očitanja za razmjenu
// (N05-PR21): koliko mjeseci tuđih očitanja računalo prima, koje letve
// prati u cijelosti i rub ograde prihvata. Razmjena (peers) ga vidi samo
// kroz sučelje peers.PraviloPrihvata: po njemu zna je li pravilo
// prošireno, pa traži ono što je dotad odbijala, i za koje kanale ne
// jamči dok jednokratni korak nije zapisan. Pravilo se zapisuje u
// goCOP-ovu tablicu rupe_pravilo, uz zapis rupa.
package pravilocuvanja

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/peers"
)

// praviloOcitanja je goCOP-ovo pravilo čuvanja očitanja kao
// peers.PraviloPrihvata: pravilo (nil: bez ograde) i stanje ograde
// prihvata (nil: bez ruba)
type praviloOcitanja struct {
	pravilo func() (mjeseci int, pracene []string)
	stanje  func() (narastaj uint64, rub time.Time)
}

// Novo je goCOP-ovo pravilo čuvanja očitanja za razmjenu
// (peers.Service.PostaviPraviloPrihvata). pravilo kaže koliko mjeseci
// tuđih očitanja računalo prima i koje letve prati u cijelosti (u programu
// repository.PraviloCuvanjaOcitanja), a stanje rub ograde prihvata
// (repository.StanjeOgradePovijesti).
func Novo(pravilo func() (mjeseci int, pracene []string), stanje func() (narastaj uint64, rub time.Time)) peers.PraviloPrihvata {
	return praviloOcitanja{pravilo: pravilo, stanje: stanje}
}

// rub je rub ograde prihvata sada; bez stanja ograde nema ruba
func (o praviloOcitanja) rub() time.Time {
	if o.stanje == nil {
		return time.Time{}
	}
	_, rub := o.stanje()
	return rub
}

// Sada čita rub ograde, pa pravilo, istim redom kao prije sučelja
func (o praviloOcitanja) Sada() peers.StanjePravila {
	p := praviloCuvanja{rub: o.rub()}
	if o.pravilo != nil {
		p.mjeseci, p.pracene = o.pravilo()
	}
	return p
}

func (praviloOcitanja) Procitaj(ctx context.Context, q peers.Upitnik) (peers.StanjePravila, bool, error) {
	return citajPravilo(ctx, q)
}

func (praviloOcitanja) Upisi(ctx context.Context, tx *sql.Tx, p peers.StanjePravila, kad time.Time) error {
	return upisiPravilo(ctx, tx, kaoPraviloCuvanja(p), kad)
}

func (praviloOcitanja) PodOgradom(kanal string) bool { return kanalOcitanja(kanal) }

// kaoPraviloCuvanja je stanje pravila kao praviloCuvanja; drugo (i nil)
// je pravilo bez ograde
func kaoPraviloCuvanja(p peers.StanjePravila) praviloCuvanja {
	c, _ := p.(praviloCuvanja)
	return c
}

func (p praviloCuvanja) Ograduje() bool { return p.mjeseci > 0 }

func (p praviloCuvanja) ProsirenoOd(staro peers.StanjePravila) bool {
	return siriOd(kaoPraviloCuvanja(staro), p)
}

func (p praviloCuvanja) ZaZapis(staro peers.StanjePravila, sire bool) peers.StanjePravila {
	return p.zapis(kaoPraviloCuvanja(staro), sire)
}

// tolerancijaRuba: AddDate na kraju mjeseca rub ograde pomakne unatrag
// najviše tri dana, pa to još nije sat vraćen unatrag (rubUnatrag)
const tolerancijaRuba = 96 * time.Hour

// praviloCuvanja je pravilo pod kojim ograda prihvata odbija: koliko
// mjeseci tuđih očitanja računalo prima (0: sva), letve koje prati u
// cijelosti (poredane) i rub razdoblja, prije kojega odbija
type praviloCuvanja struct {
	mjeseci int
	pracene []string
	rub     time.Time
}

// siriOd javlja da sadašnje pravilo možda prima nešto što je staro
// odbijalo. Suženje (manje mjeseci, maknuta letva) ne javlja ništa.
func siriOd(staro, sada praviloCuvanja) bool {
	return siriRazdoblje(staro.mjeseci, sada.mjeseci) || novaPracena(staro.pracene, sada.pracene) || rubUnatrag(staro.rub, sada.rub)
}

// siriRazdoblje: staro je razdoblje ograničeno, a sada nije ili je dulje
func siriRazdoblje(staro, sada int) bool {
	return staro > 0 && (sada == 0 || sada > staro)
}

// novaPracena: sada se prati letva koja se prije nije pratila
func novaPracena(staro, sada []string) bool {
	for _, letva := range sada {
		if !slices.Contains(staro, letva) {
			return true
		}
	}
	return false
}

// rubUnatrag: rub ograde otišao je unatrag više od tolerancijaRuba (sat
// vraćen); bez ruba se ne odbija ništa, pa to javlja siriRazdoblje
func rubUnatrag(staro, sada time.Time) bool {
	return !sada.IsZero() && sada.Before(staro.Add(-tolerancijaRuba))
}

// zapis je pravilo koje se sprema uz zapis rupa: sadašnje, s najvećim
// rubom dosad. Nakon proširenja (sire) rub je sadašnji, pa sljedeće
// proširenje mjeri od njega.
func (sada praviloCuvanja) zapis(staro praviloCuvanja, sire bool) praviloCuvanja {
	if !sire && staro.rub.After(sada.rub) {
		sada.rub = staro.rub
	}
	return sada
}

// kanalOcitanja: kanal očitanja ili zajednički kanal, gdje su očitanja
// letvi izvan dionica; samo njih odbija ograda povijesti
func kanalOcitanja(kanal string) bool {
	return kanal == "" || strings.HasPrefix(kanal, ledger.ChannelReadings+"/")
}

// citajPravilo pročita pravilo pod kojim su rupe zapisane; zapisano je
// false dok jednokratni korak nije napravljen
func citajPravilo(ctx context.Context, q peers.Upitnik) (p praviloCuvanja, zapisano bool, err error) {
	var pracene, rub string
	err = q.QueryRowContext(ctx, `SELECT mjeseci, pracene, rub FROM rupe_pravilo WHERE id = 1`).Scan(&p.mjeseci, &pracene, &rub)
	if errors.Is(err, sql.ErrNoRows) {
		return praviloCuvanja{}, false, nil
	}
	if err != nil {
		return praviloCuvanja{}, false, err
	}
	p.rub, err = procitajRub(rub)
	return p, true, errors.Join(err, json.Unmarshal([]byte(pracene), &p.pracene))
}

// procitajRub je rub ograde iz zapisa pravila; prazno je bez ruba
func procitajRub(rub string) (time.Time, error) {
	if rub == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339, rub)
}

// zapisRuba je rub ograde kako ide u zapis pravila
func zapisRuba(rub time.Time) string {
	if rub.IsZero() {
		return ""
	}
	return rub.UTC().Format(time.RFC3339)
}

// upisiPravilo zapiše pravilo pod kojim su rupe zapisane, s vremenom
// zapisa kad
func upisiPravilo(ctx context.Context, tx *sql.Tx, p praviloCuvanja, kad time.Time) error {
	pracene, _ := json.Marshal(append([]string{}, p.pracene...)) // popis teksta uvijek se da zapisati kao JSON
	_, err := tx.ExecContext(ctx, `INSERT INTO rupe_pravilo (id, mjeseci, pracene, rub, zapisano) VALUES (1, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET mjeseci = excluded.mjeseci, pracene = excluded.pracene, rub = excluded.rub, zapisano = excluded.zapisano`,
		p.mjeseci, string(pracene), zapisRuba(p.rub), kad)
	return err
}
