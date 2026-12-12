package peers

import (
	"context"
	"sync"
)

// Pitanja o pretplatama: ostatak paketa pita samo ovdje prati li čvor
// kanal, želi li sadržaj i koliko ga dugo drži. Pravila pretplate i ustroj
// (sektor područja) čitaju se samo u ovoj datoteci, pa se poslije mogu
// zamijeniti onim što daje aplikacija.

// sectorLookup vraća sektor područja iz ustroja, s predmemorijom za jednu razmjenu
func (s *Service) sectorLookup(ctx context.Context) func(int) string {
	var once sync.Once
	cache := map[int]string{}
	return func(areaID int) string {
		once.Do(func() {
			rows, err := s.db.QueryContext(ctx, `SELECT id, sector_id FROM areas`)
			if err != nil {
				return
			}
			defer rows.Close()
			for rows.Next() {
				var id int
				var sector string
				if rows.Scan(&id, &sector) == nil {
					cache[id] = sector
				}
			}
		})
		return cache[areaID]
	}
}

// wantsFunc pretvara tuđe (ili vlastite) pretplate u ogradu za Delta; nil
// znači sve, što vrijedi za čvor koji pretplate još ne šalje
func (s *Service) wantsFunc(ctx context.Context, w *Wants) func(string) bool {
	if w == nil || w.All {
		return nil
	}
	sectorOf := s.sectorLookup(ctx)
	return func(channel string) bool { return w.Match(channel, sectorOf) }
}

// pratiKanal javlja pokrivaju li pretplate w kanal; za razliku od
// wantsFunc nikad nije nil, pa ga zove tko pita za jedan kanal
func (s *Service) pratiKanal(ctx context.Context, w Wants) func(string) bool {
	sectorOf := s.sectorLookup(ctx)
	return func(kanal string) bool { return w.Match(kanal, sectorOf) }
}

// zeliSadrzajZa javlja dohvaća li čvor s pretplatama w sadržaj te vrste
// u tom kanalu
func (s *Service) zeliSadrzajZa(ctx context.Context, w Wants) func(kanal, vrsta string) bool {
	sectorOf := s.sectorLookup(ctx)
	return func(kanal, vrsta string) bool { return w.ZeliSadrzaj(kanal, vrsta, sectorOf) }
}

// rokoviZa daje najkraći rok držanja primljenog sadržaja među pravilima
// (0 kad nijedno pravilo nema roka ili čvor prati sve) i rok za pojedini
// kanal
func (s *Service) rokoviZa(ctx context.Context, w Wants) (int, func(kanal string) int) {
	najkraci := 0
	if !w.All {
		for _, r := range w.Rules {
			if r.DrziDana > 0 && (najkraci == 0 || r.DrziDana < najkraci) {
				najkraci = r.DrziDana
			}
		}
	}
	sectorOf := s.sectorLookup(ctx)
	return najkraci, func(kanal string) int { return w.DrziDanaZa(kanal, sectorOf) }
}
