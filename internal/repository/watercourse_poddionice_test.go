package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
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

type probnaDionicaVoda struct {
	sifra     string
	stupac    string
	poddion   []string
	pokvaren  bool
	prazanRaw bool
}

func upisiProbniSkupVoda(t *testing.T, baza *sql.DB, vode []string, dionice []probnaDionicaVoda, letve map[string]string) {
	t.Helper()
	nuzno(t, func() error {
		_, err := baza.Exec(`
			INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('X', 'Sektor Proba', 'VGO Proba', 'COP Proba');
			INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (99, 'X', 'Područje Proba', 'VGI Proba');
		`)
		return err
	}())
	repo := NewWatercourseRepository(baza, ledger.New(baza, "cvor-proba"))
	ctx := context.Background()
	for i, kod := range vode {
		nuzno(t, repo.CreateWatercourse(ctx, &models.Watercourse{
			Code: kod, OfficialName: fmt.Sprintf("voda Uzorak %02d", i), Name: fmt.Sprintf("Uzorak %02d", i), Kind: "potok",
		}))
	}
	const kad = "2026-03-01 08:00:00"
	for _, d := range dionice {
		partsRaw := "[]"
		switch {
		case d.pokvaren:
			partsRaw = "{neispravan-json"
		case !d.prazanRaw:
			parts := make([]models.SectionPart, len(d.poddion))
			for i, v := range d.poddion {
				parts[i] = models.SectionPart{Seq: i + 1, WatercourseCode: v}
			}
			b, err := json.Marshal(parts)
			nuzno(t, err)
			partsRaw = string(b)
		}
		_, err := baza.Exec(`INSERT INTO sections (code, area_id, sector_id, description, watercourse_code, parts, created_at, updated_at)
			VALUES (?, 99, 'X', 'proba', ?, ?, ?, ?)`, d.sifra, d.stupac, partsRaw, kad, kad)
		nuzno(t, err)
	}
	for id, voda := range letve {
		_, err := baza.Exec(`INSERT INTO stations (id, code, name, watercourse_code, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)`, id, id, "Letva "+id, voda, kad, kad)
		nuzno(t, err)
	}
}

func vodeJedneDionice(d probnaDionicaVoda) map[string]bool {
	skup := map[string]bool{}
	if d.stupac != "" {
		skup[d.stupac] = true
	}
	if d.pokvaren || d.prazanRaw {
		return skup
	}
	for _, v := range d.poddion {
		if v != "" {
			skup[v] = true
		}
	}
	return skup
}

func ocekivaniBrojeviUGo(dionice []probnaDionicaVoda, letve map[string]string) (poVodi, letvePoVodi map[string]int, nevezaneDion, nevezaneLetve int) {
	poVodi = map[string]int{}
	letvePoVodi = map[string]int{}
	for _, d := range dionice {
		skup := vodeJedneDionice(d)
		if len(skup) == 0 {
			nevezaneDion++
		}
		for v := range skup {
			poVodi[v]++
		}
	}
	for _, v := range letve {
		if v == "" {
			nevezaneLetve++
		} else {
			letvePoVodi[v]++
		}
	}
	return poVodi, letvePoVodi, nevezaneDion, nevezaneLetve
}

func provjeriBrojeveVoda(t *testing.T, repo *WatercourseRepository, vode []string, poVodi, letvePoVodi map[string]int, nevezaneDion, nevezaneLetve int) {
	t.Helper()
	ctx := context.Background()
	sve, err := repo.ListWatercourses(ctx, "", "", false)
	nuzno(t, err)
	if len(sve) != len(vode) {
		t.Fatalf("ListWatercourses vratio %d, htio %d", len(sve), len(vode))
	}
	ocekivanoUUpotrebi := 0
	for _, w := range sve {
		if w.SectionCount != poVodi[w.Code] || w.StationCount != letvePoVodi[w.Code] {
			t.Errorf("%s: (%d dionica, %d letvi), očekivano (%d, %d)",
				w.Code, w.SectionCount, w.StationCount, poVodi[w.Code], letvePoVodi[w.Code])
		}
		if poVodi[w.Code]+letvePoVodi[w.Code] > 0 {
			ocekivanoUUpotrebi++
		}
	}
	uUpotrebi, err := repo.ListWatercourses(ctx, "", "", true)
	nuzno(t, err)
	if len(uUpotrebi) != ocekivanoUUpotrebi {
		t.Errorf("onlyUsed: %d voda, očekivano %d", len(uUpotrebi), ocekivanoUUpotrebi)
	}
	ukupno, koristeno, nevD, nevL, err := repo.CountWatercourses(ctx)
	nuzno(t, err)
	got := [4]int{ukupno, koristeno, nevD, nevL}
	want := [4]int{len(vode), ocekivanoUUpotrebi, nevezaneDion, nevezaneLetve}
	if got != want {
		t.Errorf("CountWatercourses = %v, očekivano %v", got, want)
	}
}

// Popis voda, filtar „u upotrebi” i ukupni brojevi slažu se s izračunom u Gou
// i uz ponovljene vode u poddionicama, prazan ili neispravan parts te letve.
func TestBrojeviVodaSeSlazuSIzracunomUGo(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "usporedba.db"))
	nuzno(t, err)
	defer func() { _ = baza.Close() }()

	vode := []string{"v-01", "v-02", "v-03", "v-04", "v-05", "v-06"}
	dionice := []probnaDionicaVoda{
		{sifra: "X.99.1", stupac: "v-01", poddion: []string{"v-01", "v-02", "v-02"}},
		{sifra: "X.99.2", stupac: "", poddion: []string{"", "v-02", "v-03"}},
		{sifra: "X.99.3", stupac: "v-03", prazanRaw: true},
		{sifra: "X.99.4", stupac: "v-04", pokvaren: true},
		{sifra: "X.99.5", stupac: "", pokvaren: true},
		{sifra: "X.99.6", stupac: "", poddion: []string{""}},
	}
	letve := map[string]string{"l-1": "v-05", "l-2": "v-02", "l-3": ""}
	upisiProbniSkupVoda(t, baza, vode, dionice, letve)
	poVodi, letvePoVodi, nevezaneDion, nevezaneLetve := ocekivaniBrojeviUGo(dionice, letve)
	repo := NewWatercourseRepository(baza, ledger.New(baza, "cvor-proba"))
	provjeriBrojeveVoda(t, repo, vode, poVodi, letvePoVodi, nevezaneDion, nevezaneLetve)
}

func napuniVelikiSkupVoda(b *testing.B, brVoda, brDionica int) *WatercourseRepository {
	b.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = baza.Close() })
	const kad = "2026-03-01 08:00:00"
	tx, err := baza.Begin()
	if err != nil {
		b.Fatal(err)
	}
	_, err = tx.Exec(`
		INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('X', 'Sektor Proba', 'VGO Proba', 'COP Proba');
		INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (99, 'X', 'Područje Proba', 'VGI Proba');
	`)
	for i := 0; err == nil && i < brVoda; i++ {
		_, err = tx.Exec(`INSERT INTO watercourses (code, official_name, name, kind, category, subcategory, red, wiki_slug, origin)
			VALUES (?, ?, ?, 'potok', '', '', '', '', 'MANUAL')`,
			fmt.Sprintf("v-%04d", i), fmt.Sprintf("potok Uzorak %04d", i), fmt.Sprintf("Uzorak %04d", i))
	}
	for i := 0; err == nil && i < brDionica; i++ {
		parts := fmt.Sprintf(`[{"seq":1,"watercourse_code":"v-%04d"},{"seq":2,"watercourse_code":"v-%04d"},{"seq":3,"watercourse_code":"v-%04d"}]`,
			i, (i+brDionica)%brVoda, (i+100)%brVoda)
		_, err = tx.Exec(`INSERT INTO sections (code, area_id, sector_id, description, watercourse_code, parts, created_at, updated_at)
			VALUES (?, 99, 'X', 'proba', ?, ?, ?, ?)`,
			fmt.Sprintf("X.99.%d", i+1), fmt.Sprintf("v-%04d", i), parts, kad, kad)
	}
	if err != nil {
		b.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	return NewWatercourseRepository(baza, ledger.New(baza, "cvor-proba"))
}

func BenchmarkPopisVoda1300(b *testing.B) {
	repo := napuniVelikiSkupVoda(b, 1300, 650)
	ctx := context.Background()
	b.Run("ListWatercourses_all", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := repo.ListWatercourses(ctx, "", "", false); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("ListWatercourses_onlyUsed", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := repo.ListWatercourses(ctx, "", "", true); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("CountWatercourses", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, _, _, _, err := repo.CountWatercourses(ctx); err != nil {
				b.Fatal(err)
			}
		}
	})
}
