package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
)

// Crpna stanica i ustava u popisu Očitanja (i u pretrazi) uz nepouzdano
// najnovije očitanje pokazuju zadnji pouzdani vodostaj s njegovim vremenom
// i samo jednu značku „nepouzdano očitanje”, dok najnovije očitanje ostaje
// zbog stanja objekta. Kad dobrog očitanja uopće nema, piše da ga nema i
// nema nepouzdanog broja u velikom prikazu.
func TestObjektNepouzdanoUPopisuOcitanja(t *testing.T) {
	p := novaPostavaKvara(t, kvaroviZadani{stanje: map[string]*plato.Kvar{}, sifre: map[string]string{}})
	ctx := context.Background()
	rec := ledger.New(p.baza, "test")
	prag := func(v int) models.Threshold { return models.Threshold{Cm: &v} }
	letva := &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo",
		Prep: prag(300), Regular: prag(500), Emergency: prag(650), State: prag(800)}
	if err := p.stanice.CreateStation(ctx, letva); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica')`,
	} {
		if _, err := p.baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	objekti := repository.NewStructureRepository(p.baza, rec)
	cs := &models.Structure{ID: uuid.New(), Code: "cs-probna", Name: "CS Probna",
		Kind: models.StructureKindPumpingStation, SectorID: "P", AreaID: 1, StationID: letva.ID.String(), Origin: "RUČNI_UNOS"}
	ustava := &models.Structure{ID: uuid.New(), Code: "ustava-probna", Name: "Ustava Probna",
		Kind: models.StructureKindSluice, SectorID: "P", AreaID: 1, StationID: letva.ID.String(), Origin: "RUČNI_UNOS"}
	for _, ob := range []*models.Structure{cs, ustava} {
		if err := objekti.CreateStructure(ctx, ob); err != nil {
			t.Fatal(err)
		}
	}

	d := time.Date(2026, 6, 15, 6, 0, 0, 0, models.Zagreb)
	upisi := func(objID string, tO time.Time, razina int, vrsta, stanje string) {
		t.Helper()
		v := razina
		if err := p.ocitanja.Create(ctx, &models.Reading{
			ID: uuid.New(), StructureID: objID, MeasuredAt: tO, LevelCm: &v,
			Source: models.ReadingSourceManual, VrstaBiljeske: vrsta, StructureState: stanje,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// CS Probna: dva dobra očitanja (100 cm u 06:00, 120 cm u 07:00), pa nepouzdano (820 cm u 09:00, POKRETANJE)
	upisi(cs.ID.String(), d, 100, "", models.StructureStateIdle)
	upisi(cs.ID.String(), d.Add(time.Hour), 120, "", models.StructureStateIdle)
	upisi(cs.ID.String(), d.Add(3*time.Hour), 820, models.BiljeskaNepouzdano, models.StructureStateStarting)
	// Ustava Probna: samo jedno nepouzdano očitanje (820 cm u 09:00)
	upisi(ustava.ID.String(), d.Add(3*time.Hour), 820, models.BiljeskaNepouzdano, "")

	// Pregled čuva najnovije očitanje zbog stanja objekta
	pregled, err := p.h.readingService.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var csSazetak *models.GaugeSummary
	for i := range pregled {
		if pregled[i].StructureID == cs.ID.String() {
			csSazetak = &pregled[i]
		}
	}
	if csSazetak == nil || csSazetak.Latest == nil || csSazetak.Latest.StructureState != models.StructureStateStarting {
		t.Fatalf("najnovije očitanje objekta nije sačuvano za stanje: %+v", csSazetak)
	}
	if tr := csSazetak.Trend(); tr == nil || *tr != 20 {
		t.Errorf("trend crpne stanice %v, želim +20 (iz pouzdanih 120-100)", tr)
	}

	// Pretraga za CS Probna: broj 120 cm, vrijeme dobrog očitanja (15. 6. 2026. 07:00), točno jedna značka „nepouzdano očitanje”
	htmlCS := zoviKao(t, p.mux, "/readings?q=CS+Probna")
	if !strings.Contains(htmlCS, `<span class="ocitanja-vrijednost">120 cm</span>`) {
		t.Errorf("CS Probna nema pouzdani vodostaj 120 cm")
	}
	if strings.Contains(htmlCS, `<span class="ocitanja-vrijednost">820 cm</span>`) {
		t.Errorf("CS Probna pokazuje nepouzdani vodostaj 820 cm")
	}
	if !strings.Contains(htmlCS, `>15. 6. 2026. 07:00 · `) {
		t.Errorf("CS Probna ne pokazuje vrijeme pouzdanog očitanja (15. 6. 2026. 07:00)")
	}
	if n := strings.Count(htmlCS, "nepouzdano očitanje"); n != 1 {
		t.Errorf("CS Probna: značka „nepouzdano očitanje” pojavila se %d puta, želim 1", n)
	}

	// Pretraga za Ustava Probna (nema dobrog očitanja): bez velikog broja 820 cm, piše da ga nema, jedna značka
	htmlUstava := zoviKao(t, p.mux, "/readings?q=Ustava+Probna")
	if strings.Contains(htmlUstava, `<span class="ocitanja-vrijednost">820 cm</span>`) {
		t.Errorf("Ustava Probna pokazuje nepouzdani vodostaj 820 cm bez dobrog očitanja")
	}
	if !strings.Contains(htmlUstava, "Nema pouzdanog vodostaja") {
		t.Errorf("Ustava Probna ne kaže da nema pouzdanog vodostaja")
	}
	if n := strings.Count(htmlUstava, "nepouzdano očitanje"); n != 1 {
		t.Errorf("Ustava Probna: značka „nepouzdano očitanje” pojavila se %d puta, želim 1", n)
	}

	// Okno (?okno=1) za CS Probna daje isti redak
	oknoCS := zoviKao(t, p.mux, "/readings?okno=1&q=CS+Probna")
	if !strings.Contains(oknoCS, `<span class="ocitanja-vrijednost">120 cm</span>`) || strings.Count(oknoCS, "nepouzdano očitanje") != 1 {
		t.Errorf("okno CS Probna nije usklađeno")
	}
}

// Objekt s nepouzdanim najnovijim očitanjem bez IzvanStadija i nemoguća
// brojka bez vrste bilješke dobivaju odgovarajuću oznaku i ne pokazuju
// nepouzdani broj.
func TestIzvanStadijaObjektaINemogucaBrojka(t *testing.T) {
	sad := time.Date(2026, 6, 15, 12, 0, 0, 0, models.Zagreb)
	kad := time.Date(2026, 6, 15, 9, 0, 0, 0, models.Zagreb)
	nemoguc := &models.Reading{LevelCm: cm(2500), Source: models.ReadingSourceManual, MeasuredAt: kad}
	if z, o := izvanStadijaURetku(nemoguc, sad); z != "izvan mogućeg raspona" || o != "09:00 · 2500 cm" {
		t.Errorf("nemoguća brojka: %q, %q", z, o)
	}
	g := models.GaugeSummary{StructureID: "cs1", Name: "CS Probna", Latest: nemoguc}
	r := redakOcitanja(g, ProtokLetve{}, ZnakLetve{}, sad)
	if r.Ocitanje != nil || r.Vrijed != "" || r.IzvanStadija != "izvan mogućeg raspona" || r.IzvanStadijaZa != "09:00 · 2500 cm" {
		t.Errorf("redak objekta s nemogućom brojkom: %+v", r)
	}
}
