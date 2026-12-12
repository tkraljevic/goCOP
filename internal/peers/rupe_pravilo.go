package peers

// Pravilo čuvanja kao sučelje aplikacije (N05-PR19, PR20). Jezgra rupa
// (pocetakRupa, podOgradom, uskladiPravilo, prviKorak, nejamci) o pravilu
// zna samo ono što daju PraviloPrihvata i StanjePravila: kakvo je pravilo
// sada, kako se čita i zapisuje uz rupe, je li šire od zapisanoga, odbija
// li ograda išta i koji kanal ograda pokriva. Pravilo daje aplikacija
// (PostaviPraviloPrihvata); bez njega nema ograde ni prvog koraka i ništa
// se ne zapisuje (Odluke glavnog agenta (12. 12. 2026.), pitanje 4b).
// goCOP-ovo pravilo (mjeseci tuđih očitanja, praćene letve i rub ograde)
// je zasad ovdje, kao praviloOcitanja (PraviloOcitanja).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"gocop/internal/ledger"
)

// PraviloPrihvata je pravilo čuvanja koje aplikacija daje razmjeni: po
// njemu razmjena zna je li pravilo prošireno, pa traži ono što je dotad
// odbijala, i za koje kanale ne jamči dok jednokratni korak nije zapisan
type PraviloPrihvata interface {
	// Sada je pravilo sada; pod bravom upisa čita se prije stanja ograde
	Sada() StanjePravila
	// Procitaj je pravilo pod kojim su rupe zapisane; zapisano je false
	// dok jednokratni korak nije napravljen
	Procitaj(ctx context.Context, q Upitnik) (p StanjePravila, zapisano bool, err error)
	// Upisi zapiše pravilo uz zapis rupa, u istoj transakciji; kad je
	// vrijeme zapisa rupa
	Upisi(ctx context.Context, tx *sql.Tx, p StanjePravila, kad time.Time) error
	// PodOgradom javlja da ograda odbija verzije u kanalu
	PodOgradom(kanal string) bool
}

// StanjePravila je pravilo čuvanja u jednom trenutku. Jezgra ga ne gleda
// iznutra: samo pita ograđuje li, je li šire od staroga i što se zapisuje.
type StanjePravila interface {
	// Ograduje javlja da ograda nešto odbija
	Ograduje() bool
	// ProsirenoOd javlja da ovo pravilo možda prima nešto što je staro
	// odbijalo
	ProsirenoOd(staro StanjePravila) bool
	// ZaZapis je pravilo koje se zapisuje uz rupe, nakon proširenja (sire)
	// ili bez njega
	ZaZapis(staro StanjePravila, sire bool) StanjePravila
}

// praviloRupa je pravilo čuvanja koje jezgra rupa koristi; bez
// PostaviPraviloPrihvata je to bezPravila
func (s *Service) praviloRupa() PraviloPrihvata {
	if s.pravilo == nil {
		return bezPravila{}
	}
	return s.pravilo
}

// PostaviPraviloPrihvata daje razmjeni pravilo čuvanja (u programu
// PraviloOcitanja s repository.PraviloCuvanjaOcitanja). Bez njega (i uz
// nil) nema ograde ni prvog koraka, a pravilo se ne zapisuje.
func (s *Service) PostaviPraviloPrihvata(p PraviloPrihvata) {
	s.pravilo = p
}

// bezPravila je pravilo kad ga aplikacija nije dala: ništa ne ograđuje,
// nikad nije zapisano i ne zapisuje se
type bezPravila struct{}

func (bezPravila) Sada() StanjePravila { return bezPravila{} }

func (bezPravila) Procitaj(context.Context, Upitnik) (StanjePravila, bool, error) {
	return bezPravila{}, false, nil
}

func (bezPravila) Upisi(context.Context, *sql.Tx, StanjePravila, time.Time) error { return nil }

func (bezPravila) PodOgradom(string) bool { return false }

func (bezPravila) Ograduje() bool { return false }

func (bezPravila) ProsirenoOd(StanjePravila) bool { return false }

func (bezPravila) ZaZapis(StanjePravila, bool) StanjePravila { return bezPravila{} }

// praviloOcitanja je goCOP-ovo pravilo čuvanja očitanja kao PraviloPrihvata:
// pravilo (nil: bez ograde) i rub ograde prihvata
type praviloOcitanja struct {
	pravilo func() (mjeseci int, pracene []string)
	rub     func() time.Time
}

// PraviloOcitanja je goCOP-ovo pravilo čuvanja očitanja (fn: koliko
// mjeseci tuđih očitanja računalo prima i koje letve prati u cijelosti; u
// programu repository.PraviloCuvanjaOcitanja), uz rub ograde
// (PostaviStanjePrihvata) ovog servisa. Za PostaviPraviloPrihvata.
func (s *Service) PraviloOcitanja(fn func() (mjeseci int, pracene []string)) PraviloPrihvata {
	return praviloOcitanja{pravilo: fn, rub: func() time.Time { return s.ogradaSada().rub }}
}

// Sada čita rub ograde, pa pravilo, istim redom kao prije sučelja
func (o praviloOcitanja) Sada() StanjePravila {
	p := praviloCuvanja{rub: o.rub()}
	if o.pravilo != nil {
		p.mjeseci, p.pracene = o.pravilo()
	}
	return p
}

func (praviloOcitanja) Procitaj(ctx context.Context, q Upitnik) (StanjePravila, bool, error) {
	return citajPravilo(ctx, q)
}

func (praviloOcitanja) Upisi(ctx context.Context, tx *sql.Tx, p StanjePravila, kad time.Time) error {
	return upisiPravilo(ctx, tx, kaoPraviloCuvanja(p), kad)
}

func (praviloOcitanja) PodOgradom(kanal string) bool { return kanalOcitanja(kanal) }

// kaoPraviloCuvanja je stanje pravila kao praviloCuvanja; drugo (i nil)
// je pravilo bez ograde
func kaoPraviloCuvanja(p StanjePravila) praviloCuvanja {
	c, _ := p.(praviloCuvanja)
	return c
}

func (p praviloCuvanja) Ograduje() bool { return p.mjeseci > 0 }

func (p praviloCuvanja) ProsirenoOd(staro StanjePravila) bool {
	return siriOd(kaoPraviloCuvanja(staro), p)
}

func (p praviloCuvanja) ZaZapis(staro StanjePravila, sire bool) StanjePravila {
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
func citajPravilo(ctx context.Context, q Upitnik) (p praviloCuvanja, zapisano bool, err error) {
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
