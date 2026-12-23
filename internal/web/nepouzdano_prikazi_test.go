package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Nalazi pregleda #1129 (Odluke (19. 12. 2026.)): prikazi koji uzimaju
// zadnji vodostaj gledaju pravilo za stadij, pa nepouzdano očitanje ne
// crta vodu u koritu, ne daje broj na Naslovnoj ni promjenu u 24 h i ne
// ulazi u akt. Brojevi su izmišljeni.

// Korito ispod grafa: voda i pojas su iz zadnjeg pouzdanog, a nepouzdano
// iza njega ne crta vodu.
func TestKoritoPreskaceNepouzdano(t *testing.T) {
	o := novaOkolinaPrava(t)
	arh := arhivaPrimjerova(t)
	o.h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	sad := time.Now()
	prikazano := []models.Reading{
		{LevelCm: cmPtr(820), MeasuredAt: sad, Source: models.ReadingSourceManual, VrstaBiljeske: models.BiljeskaNepouzdano},
		{LevelCm: cmPtr(120), MeasuredAt: sad.Add(-time.Hour), Source: models.ReadingSourceManual},
		{LevelCm: cmPtr(110), MeasuredAt: sad.Add(-2 * time.Hour), Source: models.ReadingSourceManual},
	}
	d := ReadingHistoryData{Station: o.st}
	o.h.koritoUzGraf(context.Background(), &d, o.st, prikazano)
	if d.Korito == nil || !strings.HasPrefix(d.KoritoOpis, "120 cm") {
		t.Fatalf("korito %v, opis %q; želim vodu po 120 cm", d.Korito != nil, d.KoritoOpis)
	}
	if d.Korito.PojasDo != 120 || d.Korito.PojasOd != 110 {
		t.Errorf("pojas %d–%d; nepouzdano ne smije biti u njemu", d.Korito.PojasOd, d.Korito.PojasDo)
	}
}

// Vrh stranice objekta: najnovije očitanje nosi stanje crpne stanice, a
// vodostaj i stadij su iz zadnjeg pouzdanog. Letvi je vrh zadnje pouzdano.
func TestVrhObjektaDrziStanjeIPouzdanVodostaj(t *testing.T) {
	sad := time.Now()
	ocitanja := []models.Reading{
		{LevelCm: cmPtr(820), MeasuredAt: sad, Source: models.ReadingSourceManual, VrstaBiljeske: models.BiljeskaNepouzdano,
			StructureState: models.StructureStateStarting, Phase: models.PhaseUnknown},
		{LevelCm: cmPtr(120), Level2Cm: cmPtr(90), MeasuredAt: sad.Add(-time.Hour), Source: models.ReadingSourceManual,
			StructureState: models.StructureStateIdle, Phase: models.PhaseNormal},
	}
	vrh := zadnjeZaVrh(ocitanja, true)
	if vrh == nil || vrh.StructureState != models.StructureStateStarting || !vrh.MeasuredAt.Equal(sad) ||
		*vrh.LevelCm != 120 || *vrh.Level2Cm != 90 || vrh.Phase != models.PhaseNormal || vrh.VrstaIzvanRacuna() != "" {
		t.Errorf("vrh objekta %+v", vrh)
	}
	if ocitanja[0].LevelCm == nil || *ocitanja[0].LevelCm != 820 {
		t.Error("vrh je promijenio očitanje u povijesti")
	}
	if l := zadnjeZaVrh(ocitanja, false); l != nil && l.StructureState != models.StructureStateIdle {
		t.Errorf("vrh letve %+v", l)
	}
	if v := zadnjeZaVrh(ocitanja[1:], true); v == nil || v.StructureState != models.StructureStateIdle {
		t.Errorf("pouzdano najnovije ostaje kakvo jest: %+v", v)
	}
	if v := zadnjeZaVrh(ocitanja[:1], true); v == nil || v.LevelCm != nil || v.Phase != models.PhaseUnknown || v.StructureState != models.StructureStateStarting {
		t.Errorf("samo nepouzdano: %+v", v)
	}
	if zadnjeZaVrh(nil, true) != nil {
		t.Error("vrh bez očitanja")
	}
}

// Isto kroz stranicu crpne stanice: stanje iz najnovijeg očitanja, vodostaj
// iz pouzdanog.
func TestStranicaObjektaNepouzdanVodostaj(t *testing.T) {
	o := novaOkolinaPrava(t)
	ctx := context.Background()
	rec := ledger.New(o.baza, "test")
	objekt := &models.Structure{ID: uuid.New(), Code: "cs-primjerovo", Name: "CS Primjerovo", Kind: models.StructureKindPumpingStation,
		SectorID: "P", AreaID: 1, StationID: o.st.ID.String(), Origin: "RUČNI_UNOS"}
	if err := repository.NewStructureRepository(o.baza, rec).CreateStructure(ctx, objekt); err != nil {
		t.Fatal(err)
	}
	ocitanja := repository.NewReadingRepository(o.baza, rec)
	sad := time.Now().Truncate(time.Minute)
	for i, r := range []models.Reading{
		{LevelCm: cmPtr(120), StructureState: models.StructureStateIdle},
		{LevelCm: cmPtr(820), StructureState: models.StructureStateStarting, VrstaBiljeske: models.BiljeskaNepouzdano},
	} {
		r.ID, r.StructureID, r.MeasuredAt, r.Source = uuid.New(), objekt.ID.String(), sad.Add(time.Duration(i-2)*time.Hour), models.ReadingSourceManual
		if err := ocitanja.Create(ctx, &r); err != nil {
			t.Fatal(err)
		}
	}
	data, _, _ := o.podaciLetve(t, "/readings/structure/"+objekt.ID.String(), objekt.ID.String())
	if data.Latest == nil || data.Latest.StructureState != models.StructureStateStarting || data.Latest.LevelCm == nil || *data.Latest.LevelCm != 120 {
		t.Errorf("vrh stranice objekta %+v", data.Latest)
	}
}

// Naslovna: objekt s nepouzdanim vodostajem nema broj, nego sivi naziv vrste.
func TestRedakObjektaBezNepouzdanogBroja(t *testing.T) {
	sad := time.Now()
	g := models.GaugeSummary{Name: "CS Primjerovo", Latest: &models.Reading{MeasuredAt: sad, LevelCm: cmNaslovne(820), Level2Cm: cmNaslovne(830),
		Source: models.ReadingSourceManual, VrstaBiljeske: models.BiljeskaNepouzdano, StructureState: models.StructureStateStarting}}
	if r := redakCrpneStanice(g, sad); r.Vrijednost != "nepouzdano očitanje" || !r.Tiho {
		t.Errorf("crpna stanica: %q tiho %v", r.Vrijednost, r.Tiho)
	}
	g.SamoNavodnjava = true
	if r := redakCrpneStanice(g, sad); r.Vrijednost != "nepouzdano očitanje" {
		t.Errorf("navodnjavanje: %q", r.Vrijednost)
	}
	g.Latest.Quality, g.Latest.VrstaBiljeske = models.QualityUncertain, ""
	if r := redakCrpneStanice(g, sad); r.Vrijednost != "" {
		t.Errorf("sumnjivo: %q", r.Vrijednost)
	}
	g.Latest.Quality, g.SamoNavodnjava = "", false
	if r := redakCrpneStanice(g, sad); r.Vrijednost != "820 cm" || r.Tiho {
		t.Errorf("pouzdano: %q tiho %v", r.Vrijednost, r.Tiho)
	}
	g.Latest.LevelCm = nil
	if r := redakCrpneStanice(g, sad); r.Vrijednost != "" {
		t.Errorf("bez vodostaja: %q", r.Vrijednost)
	}
	k := karticaMojihObjekata([]models.GaugeSummary{{Name: "CS Primjerovo", Kind: models.StructureKindPumpingStation,
		Danas: &models.Reading{MeasuredAt: sad, LevelCm: cmNaslovne(820), Source: models.ReadingSourceManual, VrstaBiljeske: models.BiljeskaProcjena}}}, sad)
	if len(k.Redovi) != 1 || k.Redovi[0].Vrijednost != "procjena, nije očitano" {
		t.Errorf("moji objekti: %+v", k.Redovi)
	}
}

// Obrazac akta: kartica letve pokazuje zadnji pouzdani vodostaj, ne
// najnovije nepouzdano očitanje.
func TestObrazacAktaPreskaceNepouzdano(t *testing.T) {
	nepouzdano := models.Reading{LevelCm: cmPtr(820), Source: models.ReadingSourceManual, VrstaBiljeske: models.BiljeskaNepouzdano}
	pouzdano := models.Reading{LevelCm: cmPtr(120), Source: models.ReadingSourceManual}
	d := AktiPageData{Zadnje: &nepouzdano, Ocitanja: []service.OcitanjeZaAkt{{Reading: pouzdano}}}
	if z := d.ZadnjiVodostaj(); z == nil || *z.LevelCm != 120 {
		t.Errorf("zadnji vodostaj za akt %+v", z)
	}
	d = AktiPageData{Zadnje: &pouzdano}
	if z := d.ZadnjiVodostaj(); z == nil || z.LevelCm != pouzdano.LevelCm {
		t.Errorf("pouzdano zadnje: %+v", z)
	}
}
