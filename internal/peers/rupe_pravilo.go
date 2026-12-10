package peers

// Pravilo čuvanja iza unutarnjeg sučelja (N05-PR19). Jezgra rupa
// (pocetakRupa, podOgradom, uskladiPravilo, prviKorak, nejamci) o pravilu
// zna samo ono što daju praviloPrihvata i stanjePravila: kakvo je pravilo
// sada, kako se čita i zapisuje uz rupe, je li šire od zapisanoga, odbija
// li ograda išta i koji kanal ograda pokriva. Današnje goCOP-ovo pravilo
// (mjeseci tuđih očitanja, praćene letve i rub ograde) je prilagodnik
// praviloOcitanja ispod.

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

// praviloPrihvata je pravilo čuvanja kako ga vidi jezgra rupa
type praviloPrihvata interface {
	// sada je pravilo sada; pod bravom upisa čita se prije stanja ograde
	// (podOgradom)
	sada() stanjePravila
	// procitaj je pravilo pod kojim su rupe zapisane; zapisano je false
	// dok jednokratni korak nije napravljen
	procitaj(ctx context.Context, q upitnik) (p stanjePravila, zapisano bool, err error)
	// upisi zapiše pravilo uz zapis rupa, u istoj transakciji
	upisi(ctx context.Context, tx *sql.Tx, p stanjePravila) error
	// podOgradom javlja da ograda odbija verzije u kanalu
	podOgradom(kanal string) bool
}

// stanjePravila je pravilo čuvanja u jednom trenutku. Jezgra ga ne gleda
// iznutra: samo pita ograđuje li, je li šire od staroga i što se zapisuje.
type stanjePravila interface {
	// ograduje javlja da ograda nešto odbija
	ograduje() bool
	// prosirenoOd javlja da ovo pravilo možda prima nešto što je staro
	// odbijalo
	prosirenoOd(staro stanjePravila) bool
	// zaZapis je pravilo koje se zapisuje uz rupe, nakon proširenja (sire)
	// ili bez njega
	zaZapis(staro stanjePravila, sire bool) stanjePravila
}

// praviloRupa je pravilo čuvanja koje jezgra rupa koristi; bez
// PostaviPraviloPrihvata je to pravilo bez ograde
func (s *Service) praviloRupa() praviloPrihvata {
	if s.pravilo == nil {
		return s.praviloOcitanja(nil)
	}
	return s.pravilo
}

// PostaviPraviloPrihvata daje razmjeni pravilo čuvanja (u programu
// repository.PraviloCuvanjaOcitanja): koliko mjeseci tuđih očitanja
// računalo prima i koje letve prati u cijelosti. Po njemu razmjena vidi da
// je pravilo prošireno, pa traži ono što je dotad odbijala. Bez njega je
// pravilo bez ograde (0 mjeseci).
func (s *Service) PostaviPraviloPrihvata(fn func() (mjeseci int, pracene []string)) {
	s.pravilo = s.praviloOcitanja(fn)
}

// praviloOcitanja je goCOP-ovo pravilo čuvanja očitanja kao praviloPrihvata:
// pravilo (nil: bez ograde), rub ograde prihvata i vrijeme zapisa
type praviloOcitanja struct {
	pravilo func() (mjeseci int, pracene []string)
	rub     func() time.Time
	sad     func() time.Time
}

// praviloOcitanja omota pravilo uz rub ograde (ogradaSada) i vrijeme
// zapisa rupa (sadRupa) ovog servisa
func (s *Service) praviloOcitanja(fn func() (mjeseci int, pracene []string)) praviloOcitanja {
	return praviloOcitanja{pravilo: fn, rub: func() time.Time { return s.ogradaSada().rub }, sad: s.sadRupa}
}

// sada čita rub ograde, pa pravilo, istim redom kao prije sučelja
func (o praviloOcitanja) sada() stanjePravila {
	p := praviloCuvanja{rub: o.rub()}
	if o.pravilo != nil {
		p.mjeseci, p.pracene = o.pravilo()
	}
	return p
}

func (praviloOcitanja) procitaj(ctx context.Context, q upitnik) (stanjePravila, bool, error) {
	return citajPravilo(ctx, q)
}

func (o praviloOcitanja) upisi(ctx context.Context, tx *sql.Tx, p stanjePravila) error {
	return upisiPravilo(ctx, tx, kaoPraviloCuvanja(p), o.sad())
}

func (praviloOcitanja) podOgradom(kanal string) bool { return kanalOcitanja(kanal) }

// kaoPraviloCuvanja je stanje pravila kao praviloCuvanja; drugo (i nil)
// je pravilo bez ograde
func kaoPraviloCuvanja(p stanjePravila) praviloCuvanja {
	c, _ := p.(praviloCuvanja)
	return c
}

func (p praviloCuvanja) ograduje() bool { return p.mjeseci > 0 }

func (p praviloCuvanja) prosirenoOd(staro stanjePravila) bool {
	return siriOd(kaoPraviloCuvanja(staro), p)
}

func (p praviloCuvanja) zaZapis(staro stanjePravila, sire bool) stanjePravila {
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
func citajPravilo(ctx context.Context, q upitnik) (p praviloCuvanja, zapisano bool, err error) {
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
	// popis teksta uvijek se da zapisati kao JSON
	pracene, _ := json.Marshal(append([]string{}, p.pracene...))
	_, err := tx.ExecContext(ctx, `INSERT INTO rupe_pravilo (id, mjeseci, pracene, rub, zapisano) VALUES (1, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET mjeseci = excluded.mjeseci, pracene = excluded.pracene, rub = excluded.rub, zapisano = excluded.zapisano`,
		p.mjeseci, string(pracene), zapisRuba(p.rub), kad)
	return err
}
