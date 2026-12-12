package peers

import (
	"context"
	"fmt"

	"gocop/internal/ledger"
	"gocop/internal/pretplate"
)

// Pravila pretplate tumači goCOP-ov paket pretplate. Ovdje su samo upis
// u tablicu subscriptions i ono što razmjena pita (pretplate_pitanja.go).

// PRIVREMENO: imena ostaju u peers dok pravila ne postanu neproziran JSON
// koji tumači aplikacija (N05, PR35 i PR37).
type (
	Subscription = pretplate.Subscription
	Wants        = pretplate.Wants
)

// PRIVREMENO, kao Subscription i Wants
const (
	RazinaKazalo  = pretplate.RazinaKazalo
	RazinaPregled = pretplate.RazinaPregled
	RazinaSve     = pretplate.RazinaSve
)

// ErrIstoPravilo: PRIVREMENO, kao Subscription i Wants
var ErrIstoPravilo = pretplate.ErrIstoPravilo

// ---------- što ovaj čvor prati ----------

// SetWantsAll postavlja čvor da prati sve kanale (uredski čvor). Mijenja što
// čvor prati, pa zaboravi granicu odbijenih (granica_odbijenih.go).
func (s *Service) SetWantsAll(all bool) {
	s.mu.Lock()
	s.wantsAll = all
	s.mu.Unlock()
	s.zaboraviOdbijene()
}

// WantsAll javlja prati li čvor sve
func (s *Service) WantsAll() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wantsAll
}

// ListSubscriptions vraća pravila ovog čvora
func (s *Service) ListSubscriptions(ctx context.Context) ([]Subscription, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, sector_id, area_id, year_from, year_to, razina, drzi_dana FROM subscriptions ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Subscription
	for rows.Next() {
		var r Subscription
		if err := rows.Scan(&r.ID, &r.Kind, &r.SectorID, &r.AreaID, &r.YearFrom, &r.YearTo, &r.Razina, &r.DrziDana); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AddSubscription upisuje pravilo; sljedeća razmjena donosi što mu pripada.
// Granica odbijenih zaboravi se i kad pravilo nije upisano.
func (s *Service) AddSubscription(ctx context.Context, r Subscription) (Subscription, error) {
	defer s.zaboraviOdbijene()
	r, err := pretplate.Svedi(r)
	if err != nil {
		return r, err
	}
	if err = s.provjeriDvostruko(ctx, r); err != nil {
		return r, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO subscriptions (kind, sector_id, area_id, year_from, year_to, razina, drzi_dana) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		r.Kind, r.SectorID, r.AreaID, r.YearFrom, r.YearTo, r.Razina, r.DrziDana)
	if err != nil {
		return r, fmt.Errorf("upis pretplate: %w", err)
	}
	id, _ := res.LastInsertId()
	r.ID = int(id)
	return r, nil
}

// provjeriDvostruko odbija pravilo koje se u svemu poklapa s postojećim
func (s *Service) provjeriDvostruko(ctx context.Context, r Subscription) error {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM subscriptions WHERE kind = ? AND sector_id = ? AND area_id = ?
		AND year_from = ? AND year_to = ? AND razina = ? AND drzi_dana = ?`,
		r.Kind, r.SectorID, r.AreaID, r.YearFrom, r.YearTo, r.Razina, r.DrziDana).Scan(&n)
	switch {
	case err != nil:
		return fmt.Errorf("upis pretplate: %w", err)
	case n > 0:
		return ErrIstoPravilo
	}
	return nil
}

// RemoveSubscription briše pravilo; podaci ostaju dok ih korisnik ne obriše
// (PurgeChannel). Granica odbijenih zaboravi se i kad brisanje ne uspije.
func (s *Service) RemoveSubscription(ctx context.Context, id int) error {
	defer s.zaboraviOdbijene()
	_, err := s.db.ExecContext(ctx, `DELETE FROM subscriptions WHERE id = ?`, id)
	return err
}

// CurrentWants su pretplate ovog čvora kakve idu drugome u razmjeni
func (s *Service) CurrentWants(ctx context.Context) (Wants, error) {
	if s.WantsAll() {
		return Wants{All: true}, nil
	}
	rules, err := s.ListSubscriptions(ctx)
	if err != nil {
		return Wants{}, err
	}
	return Wants{Rules: rules}, nil
}

// ---------- brisanje s ovog računala ----------

// ChannelStat je jedan kanal na ovom čvoru s brojem verzija i zapisa
type ChannelStat struct {
	Channel  string `json:"channel"`
	Kind     string `json:"kind"`
	AreaID   int    `json:"area_id"`
	Year     int    `json:"year"`
	Versions int    `json:"versions"`
	Wanted   bool   `json:"wanted"` // pokriva ga pretplata
}

// Channels vraća kanale koje ovaj čvor drži, s brojem verzija i je li ih
// pretplata još pokriva; što nije pokriveno, smije se obrisati
func (s *Service) Channels(ctx context.Context) ([]ChannelStat, error) {
	counts, err := s.rec.CountByChannel(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.dodajKanaleSadrzaja(ctx, counts); err != nil {
		return nil, err
	}
	wants, err := s.CurrentWants(ctx)
	if err != nil {
		return nil, err
	}
	prati := s.pratiKanal(ctx, wants)
	var out []ChannelStat
	for ch, n := range counts {
		if ch == "" {
			continue
		}
		kind, area, year := ledger.SplitChannel(ch)
		out = append(out, ChannelStat{Channel: ch, Kind: kind, AreaID: area, Year: year, Versions: n, Wanted: prati(ch)})
	}
	sortChannels(out)
	return out, nil
}

// dodajKanaleSadrzaja dodaje kanale u kojima su ostali samo dokumenti s
// drugih čvorova, bez ijedne verzije: npr. kad brisanje kanala obriše
// zapise, a dokumente ne uspije. Bez toga se brisanje ne bi dalo ponoviti.
// Dodaju se samo kanali koje prijava brisanja briše (prijavaBrisanja):
// paket arhive vodostaja (arhiva/područje/0) se ne briše, a s njim na
// popisu stranica pretplata nije mogla složiti tablicu kanala.
func (s *Service) dodajKanaleSadrzaja(ctx context.Context, counts map[string]int) error {
	sp := s.spremisteSadrzaja()
	if sp == nil {
		return nil
	}
	kanali, err := sp.KanaliTudjegSadrzaja(ctx)
	prijava := s.prijavaBrisanja()
	for _, k := range kanali {
		if _, ima := counts[k]; !ima && prijava.brise(k) {
			counts[k] = 0
		}
	}
	return err
}

func sortChannels(list []ChannelStat) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && channelLess(list[j], list[j-1]); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

func channelLess(a, b ChannelStat) bool {
	if a.Kind != b.Kind {
		return a.Kind < b.Kind
	}
	if a.AreaID != b.AreaID {
		return a.AreaID < b.AreaID
	}
	return a.Year > b.Year
}

// ZeliSadrzaj javlja hoće li ovaj čvor po svojim pretplatama dohvatiti
// sadržaj kanala te vrste. Tko bilježi što treba dohvatiti, pita prije
// bilježenja: neželjene želje bi inače zauzele mjesta u redu za dohvat.
func (s *Service) ZeliSadrzaj(ctx context.Context, kanal, vrsta string) bool {
	w, err := s.CurrentWants(ctx)
	if err != nil {
		return false
	}
	return s.zeliSadrzajZa(ctx, w)(kanal, vrsta)
}
