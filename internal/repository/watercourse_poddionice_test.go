package repository

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

func probaVodaUPoddionicama(t *testing.T) *WatercourseRepository {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "poddionice.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baza.Close() })

	if _, err := baza.Exec(`
		INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('X', 'Sektor Proba', 'VGO Proba', 'COP Proba');
		INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (99, 'X', 'Područje Proba', 'VGI Proba');
	`); err != nil {
		t.Fatal(err)
	}

	repo := NewWatercourseRepository(baza, ledger.New(baza, "cvor-proba"))
	ctx := context.Background()

	for _, w := range []*models.Watercourse{
		{Code: "rijeka-uzorak-a", OfficialName: "rijeka Uzorak A", Name: "Uzorak A", Kind: "rijeka"},
		{Code: "potok-uzorak-b", OfficialName: "potok Uzorak B", Name: "Uzorak B", Kind: "potok"},
		{Code: "kanal-uzorak-c", OfficialName: "kanal Uzorak C", Name: "Uzorak C", Kind: "kanal"},
	} {
		nuzno(t, repo.CreateWatercourse(ctx, w))
	}

	dionice := []*models.Section{
		{
			Code: "X.99.1", AreaID: 99, SectorID: "X", Description: "Prva probna dionica",
			Parts: []models.SectionPart{
				{WatercourseCode: "rijeka-uzorak-a", Description: "rijeka Uzorak A"},
				{WatercourseCode: "potok-uzorak-b", Description: "potok Uzorak B lijevo"},
				{WatercourseCode: "potok-uzorak-b", Description: "potok Uzorak B desno"},
			},
		},
		{
			Code: "X.99.2", AreaID: 99, SectorID: "X", Description: "Druga probna dionica",
			Parts: []models.SectionPart{
				{Description: "nevezana prva poddionica"},
				{WatercourseCode: "potok-uzorak-b", Description: "potok Uzorak B nizvodno"},
			},
		},
		{
			Code: "X.99.3", AreaID: 99, SectorID: "X", Description: "Treća probna dionica bez vode",
			Parts: []models.SectionPart{{Description: "bez vode"}},
		},
	}
	for _, s := range dionice {
		nuzno(t, db.WriteSection(ctx, baza, s))
	}
	return repo
}

// Voda koja je na dionici tek u drugoj ili kasnijoj poddionici mora se brojati
// u upotrebi i prikazati dionicu jednom čak i kad je u više poddionica iste dionice.
func TestVodaUKasnijojPoddionici(t *testing.T) {
	repo := probaVodaUPoddionicama(t)
	ctx := context.Background()

	brDionica, brLetvi, err := repo.CountUsage(ctx, "potok-uzorak-b")
	nuzno(t, err)
	if brDionica != 2 || brLetvi != 0 {
		t.Errorf("CountUsage(potok-uzorak-b) = (%d, %d), očekivano (2, 0)", brDionica, brLetvi)
	}

	sifre, err := repo.ListSectionsForWatercourse(ctx, "potok-uzorak-b")
	nuzno(t, err)
	if want := []string{"X.99.1", "X.99.2"}; !reflect.DeepEqual(sifre, want) {
		t.Errorf("ListSectionsForWatercourse(potok-uzorak-b) = %v, očekivano %v", sifre, want)
	}

	voda, err := repo.GetWatercourse(ctx, "potok-uzorak-b")
	nuzno(t, err)
	if voda == nil || voda.SectionCount != 2 {
		t.Errorf("GetWatercourse(potok-uzorak-b) = %+v, očekivano SectionCount=2", voda)
	}
}

// Voda iz kasnije poddionice ulazi među vode u upotrebi i u zbirne brojke.
func TestVodaUKasnijojPoddioniciUUpotrebi(t *testing.T) {
	repo := probaVodaUPoddionicama(t)
	ctx := context.Background()

	uUpotrebi, err := repo.ListWatercourses(ctx, "", "", true)
	nuzno(t, err)
	if got, want := sifreVoda(uUpotrebi), []string{"rijeka-uzorak-a", "potok-uzorak-b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ListWatercourses(onlyUsed) = %v, očekivano %v", got, want)
	}

	ukupno, koristeno, nevezaneDionice, nevezaneLetve, err := repo.CountWatercourses(ctx)
	nuzno(t, err)
	if ukupno != 3 || koristeno != 2 || nevezaneDionice != 1 || nevezaneLetve != 0 {
		t.Errorf("CountWatercourses = (%d, %d, %d, %d), očekivano (3, 2, 1, 0)",
			ukupno, koristeno, nevezaneDionice, nevezaneLetve)
	}
}
