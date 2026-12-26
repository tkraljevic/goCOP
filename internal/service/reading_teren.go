package service

import (
	"context"
	"log"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

const (
	porukaPodaciLetveNeCitaju   = "podaci letve trenutačno se ne daju pročitati; upis nije spremljen"
	porukaPodaciObjektaNeCitaju = "podaci objekta trenutačno se ne daju pročitati; upis nije spremljen"
)

func (fo *FieldOverview) dodajNeprocitano(dio string) {
	if !slices.Contains(fo.Neprocitano, dio) {
		fo.Neprocitano = append(fo.Neprocitano, dio)
	}
}

// PorukaNeprocitanog je kratka poruka iznad popisa kad se dio podataka
// terenskog pogleda nije dao pročitati; prazno kad je sve pročitano.
func (fo FieldOverview) PorukaNeprocitanog() string {
	if len(fo.Neprocitano) == 0 {
		return ""
	}
	return "Popis možda nije potpun; trenutačno se nije dalo pročitati: " + strings.Join(fo.Neprocitano, ", ") + "."
}

func (s *ReadingService) letvePodrucja(ctx context.Context, areaID int, fo *FieldOverview) map[string]bool {
	inArea := map[string]bool{}
	if areaID <= 0 {
		return inArea
	}
	secs, err := s.sectionService.ListSections("", areaID, "")
	if err != nil {
		log.Printf("terenski pogled: popis dionica područja %d: %v", areaID, err)
		fo.dodajNeprocitano("popis dionica područja")
		return inArea
	}
	for _, sec := range secs {
		sts, err := s.stationRepo.GetStationsForSection(ctx, sec.Code)
		if err != nil {
			log.Printf("terenski pogled: letve dionice %s: %v", sec.Code, err)
			fo.dodajNeprocitano("letve dijela dionica")
			continue
		}
		for _, st := range sts {
			inArea["station:"+st.ID.String()] = true
		}
	}
	return inArea
}

func (s *ReadingService) navikeOsobe(ctx context.Context, u *models.User, fo *FieldOverview) map[string]repository.GaugeHabit {
	if u == nil {
		return nil
	}
	habits, err := s.repo.HabitsFor(ctx, u.ID.String(), u.FullName, time.Now().AddDate(0, 0, -90))
	if err != nil {
		log.Printf("terenski pogled: navike osobe: %v", err)
		fo.dodajNeprocitano("tvoje uobičajene letve")
		return nil
	}
	return habits
}

func zbrojiDanas(fo *FieldOverview) {
	for _, g := range fo.Mine {
		if g.DanasNepoznato {
			fo.NepoznatoDanas++
			continue
		}
		fo.Total++
		if g.DoneToday {
			fo.Done++
		}
	}
}
