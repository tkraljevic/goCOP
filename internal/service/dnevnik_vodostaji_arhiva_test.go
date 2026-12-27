package service

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// List dnevnika ne smije napisati da očitanja nema ni uzeti stariji broj kao
// da je današnji kad su očitanja dana u zatvorenoj arhivi: javlja da se
// vodostaj ne može pročitati (VodostajiNeCitaju). Kad dan ima svježe očitanje
// u bazi, stari zaborav ne smeta.
func TestVodostajiDanaZatvorenaArhiva(t *testing.T) {
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "dnevnik-arh.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := baza.Exec(`DELETE FROM zaboravljena_javna`); err != nil {
			t.Error(err)
		}
		if err := repository.UcitajZaboravljeno(context.Background(), baza); err != nil {
			t.Error(err)
		}
		baza.Close()
	})
	rec := ledger.New(baza, "test")
	jRepo := repository.NewJournalRepository(baza, rec)
	sRepo := repository.NewStationRepository(baza, rec)
	rRepo := repository.NewReadingRepository(baza, rec)
	rRepo.PostaviJavnaIzArhive(func() *repository.ArhivaRepository { return nil }, map[string]string{"hv-javno": "hv-uzivo"})
	svc := NewJournalService(jRepo, sRepo, rRepo)

	st := &models.Station{ID: uuid.New(), Code: "PRIMJER-ARH", Name: "Primjerovo", Watercourse: "Primjerica"}
	if err := sRepo.CreateStation(ctx, st); err != nil {
		t.Fatal(err)
	}
	j := &models.Journal{ID: "j-arh", Gauges: "PRIMJER-ARH"}
	danZaborava := time.Date(2026, 1, 15, 0, 0, 0, 0, models.Zagreb)
	danDanas := time.Date(2026, 4, 10, 0, 0, 0, 0, models.Zagreb)

	// Zaboravljeno razdoblje: cijeli siječanj 2026., arhiva zatvorena.
	if err := rRepo.ZapamtiZaboravljeno(ctx, repository.ZaboravljenoRazdoblje{
		StationID: st.ID.String(), Origin: "hv-javno",
		Od: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Do: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Dan unutar zaborava, baza prazna: greška čitanja, ne „nema očitanja”.
	razine, _, err := svc.vodostajiDana(ctx, j, danZaborava)
	if !errors.Is(err, repository.ErrArhivaZaboravljenih) || razine != "" {
		t.Fatalf("prazna baza u zaboravu: razine=%q err=%v (očekivano ErrArhivaZaboravljenih)", razine, err)
	}
	if stStanje := stanjeVodostaja(1, 0, razine, err); stStanje != VodostajiNeCitaju {
		t.Fatalf("stanjeVodostaja = %v, očekivano VodostajiNeCitaju", stStanje)
	}

	// 2. Dan unutar zaborava, ali baza ima starije ručno očitanje (prosinac 2025.):
	// ne smije uzeti stariji broj kao današnji.
	stariCm := 180
	if err := rRepo.Create(ctx, &models.Reading{
		StationID: st.ID.String(), MeasuredAt: time.Date(2025, 12, 10, 7, 0, 0, 0, time.UTC),
		LevelCm: &stariCm, Source: models.ReadingSourceManual,
	}); err != nil {
		t.Fatal(err)
	}
	razine, _, err = svc.vodostajiDana(ctx, j, danZaborava)
	if !errors.Is(err, repository.ErrArhivaZaboravljenih) || razine != "" {
		t.Fatalf("starije očitanje + zaborav na dan lista: razine=%q err=%v", razine, err)
	}

	// 3. Dan poslije zaborava (10. 4.), ali bez ijednog očitanja nakon siječnja:
	// ne smije uzeti prosinačkih 180 cm jer postoje novija zaboravljena očitanja.
	razine, _, err = svc.vodostajiDana(ctx, j, danDanas)
	if !errors.Is(err, repository.ErrArhivaZaboravljenih) || razine != "" {
		t.Fatalf("dan bez očitanja nakon zaborava: razine=%q err=%v", razine, err)
	}

	// 4. Jučerašnje očitanje (9. 4.) u bazi je poslije zaborava (1. 2.): smije se uzeti s datumom.
	jucerCm := 215
	if err := rRepo.Create(ctx, &models.Reading{
		StationID: st.ID.String(), MeasuredAt: time.Date(2026, 4, 9, 12, 0, 0, 0, time.UTC),
		LevelCm: &jucerCm, Source: models.ReadingSourceManual,
	}); err != nil {
		t.Fatal(err)
	}
	razine, _, err = svc.vodostajiDana(ctx, j, danDanas)
	if err != nil || !strings.Contains(razine, "215 cm") {
		t.Fatalf("jučerašnje očitanje novije od zaborava: razine=%q err=%v", razine, err)
	}

	// 5. Današnje očitanje (10. 4.) u bazi: čita se bez greške unatoč starom zaboravu.
	danasCm := 240
	if err := rRepo.Create(ctx, &models.Reading{
		StationID: st.ID.String(), MeasuredAt: time.Date(2026, 4, 10, 7, 0, 0, 0, time.UTC),
		LevelCm: &danasCm, Source: models.ReadingSourceManual,
	}); err != nil {
		t.Fatal(err)
	}
	razine, _, err = svc.vodostajiDana(ctx, j, danDanas)
	if err != nil || razine != "Primjerica - Primjerovo: 240 cm" {
		t.Fatalf("današnje očitanje u bazi: razine=%q err=%v", razine, err)
	}

	// 6. DrugoRucnoUIstojMinuti i dalje nalazi ručno očitanje u bazi i kad je arhiva zatvorena.
	rdSvc := NewReadingService(rRepo, sRepo, repository.NewStructureRepository(baza, rec), nil, nil)
	rucno1Cm := 155
	trenutakZaborava := time.Date(2026, 1, 15, 7, 0, 0, 0, time.UTC)
	if err := rRepo.Create(ctx, &models.Reading{
		StationID: st.ID.String(), MeasuredAt: trenutakZaborava,
		LevelCm: &rucno1Cm, Source: models.ReadingSourceManual,
	}); err != nil {
		t.Fatal(err)
	}
	rucno2Cm := 160
	if drugo := rdSvc.DrugoRucnoUIstojMinuti(ctx, &models.Reading{
		ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: trenutakZaborava,
		LevelCm: &rucno2Cm, Source: models.ReadingSourceManual,
	}); drugo == nil || *drugo.LevelCm != 155 {
		t.Fatalf("DrugoRucnoUIstojMinuti uz zatvorenu arhivu: %+v", drugo)
	}
	if !greskaCitanjaBaze(errors.New("kvar")) || greskaCitanjaBaze(repository.ErrArhivaZaboravljenih) || greskaCitanjaBaze(nil) {
		t.Error("greskaCitanjaBaze ne razlikuje kvar od zatvorene arhive")
	}

	// 7. IzvjescaService.popuniVodostajU7 uz zatvorenu arhivu upisuje napomenu.
	izvSvc := NewIzvjescaService(repository.NewIzvjescaRepository(baza, rec), repository.NewSectionRepository(baza, rec),
		sRepo, rRepo, repository.NewEpisodeRepository(baza, rec), jRepo, nil)
	v := models.VodostajUIzvjescu{Postaja: st.Name, StationID: st.ID.String(), Sat: "07:00", Jedinica: "cm"}
	sedam := time.Date(2026, 1, 15, 7, 0, 0, 0, models.Zagreb)
	izvSvc.popuniVodostajU7(ctx, &v, st, st.ID.String(), sedam)
	if !strings.Contains(v.Napomena, "arhiv") {
		t.Errorf("popuniVodostajU7 bez napomene o arhivi: %+v", v)
	}

	// 8. AktService.OcitanjaZaAkt i ocitanjaPrije: s očitanjima u bazi prolaze, bez njih javljaju grešku.
	aktSvc := NewAktService(repository.NewAktiRepository(baza, rec), sRepo, repository.NewSectionRepository(baza, rec), nil, rRepo, nil, nil, "")
	if sva, err := aktSvc.OcitanjaZaAkt(ctx, st.ID.String(), 200); err != nil || len(sva) == 0 {
		t.Fatalf("OcitanjaZaAkt s očitanjima u bazi: %d, %v", len(sva), err)
	}
	if !zaustavljaIzborOcitanja(nil, repository.ErrArhivaZaboravljenih) || zaustavljaIzborOcitanja([]models.Reading{{}}, repository.ErrArhivaZaboravljenih) {
		t.Error("zaustavljaIzborOcitanja krivo odlučuje za zatvorenu arhivu")
	}
	if !zaustavljaIzborOcitanja([]models.Reading{{}}, errors.New("kvar")) {
		t.Error("zaustavljaIzborOcitanja mora stati na drugoj grešci")
	}
}
