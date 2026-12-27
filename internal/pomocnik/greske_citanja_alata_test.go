package pomocnik

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// hvatajDnevnikPomocnika preusmjerava log na privremeni međuspremnik za
// trajanja testa i vraća ga.
func hvatajDnevnikPomocnika(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&b)
	t.Cleanup(func() { log.SetOutput(stari) })
	return &b
}

// Kad se letva dionice ili letva objekta ne da pročitati iz registra, alati
// get_section i get_structure to kratko jave bez sirovog teksta baze i
// zapišu uzrok u dnevnik, a ne zamjenjuju kvar s letvom koje nema.
func TestGreskaCitanjaLetveDioniceIObjekta(t *testing.T) {
	sve := lazneVidljivosti{v: models.Visibility{models.ModuleReadings: true, models.ModuleJournals: true}}
	id1, id2 := uuid.New(), uuid.New()
	errBaza := errors.New("SQLITE_CORRUPT: oštećena stranica 7")

	// 1. get_section: jedna nepročitana letva i dvije nepročitane letve
	for _, slucaj := range []struct {
		ime string
		ids []string
	}{
		{"jedna letva", []string{id1.String()}},
		{"dvije letve", []string{id1.String(), id2.String()}},
	} {
		t.Run("get_section "+slucaj.ime, func(t *testing.T) {
			dnevnik := hvatajDnevnikPomocnika(t)
			dionica := models.Section{Code: "P.1.1", SectorID: "P", AreaID: 1,
				Parts: []models.SectionPart{{Seq: 1, StationIDs: slucaj.ids}}}
			l := lazniRegistri{dionice: []models.Section{dionica}, postajaGr: errBaza}
			rez, err := izvedi(t, izvoriIz(l, sve, ustrojGreska{}), "get_section", `{"section":"P.1.1"}`)
			if err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(rez)
			if err != nil {
				t.Fatal(err)
			}
			js := string(b)
			if !strings.Contains(js, `"stations_note"`) || (!strings.Contains(strings.ToLower(js), "ne da") && !strings.Contains(strings.ToLower(js), "ne daju")) {
				t.Errorf("očekujem stations_note o grešci čitanja letve, dobio: %s", js)
			}
			if strings.Contains(js, "SQLITE_CORRUPT") {
				t.Errorf("tekst greške baze ne smije u odgovor: %s", js)
			}
			if !strings.Contains(dnevnik.String(), "SQLITE_CORRUPT") {
				t.Errorf("greška baze mora u dnevnik: %q", dnevnik.String())
			}
		})
	}

	// Kad letve stvarno nema, stations_note izostaje
	t.Run("get_section letve nema", func(t *testing.T) {
		dionica := models.Section{Code: "P.1.1", SectorID: "P", AreaID: 1,
			Parts: []models.SectionPart{{Seq: 1, StationIDs: []string{id1.String()}}}}
		l := lazniRegistri{dionice: []models.Section{dionica}}
		rez, err := izvedi(t, izvoriIz(l, sve, ustrojGreska{}), "get_section", `{"section":"P.1.1"}`)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(rez)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), `"stations_note"`) {
			t.Errorf("kad letve nema, ne smije biti stations_note: %s", string(b))
		}
	})

	// 2. get_structure: nepročitana letva objekta ne tvrdi in_registry:false i ima note
	t.Run("get_structure neprocitana letva", func(t *testing.T) {
		dnevnik := hvatajDnevnikPomocnika(t)
		obj := models.Structure{ID: uuid.New(), Code: "p-u1", Name: "Ustava Zapad", Kind: models.StructureKindSluice,
			StationID: id1.String(), StationName: "Zapadna letva"}
		l := lazniRegistri{objekti: []models.Structure{obj}, postajaGr: errBaza}
		rez, err := izvedi(t, izvoriIz(l, sve, ustrojGreska{}), "get_structure", `{"structure":"p-u1"}`)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(rez)
		if err != nil {
			t.Fatal(err)
		}
		js := string(b)
		if strings.Contains(js, `"in_registry":false`) {
			t.Errorf("nepročitana letva ne smije tvrditi in_registry:false: %s", js)
		}
		if !strings.Contains(js, `"note"`) || !strings.Contains(js, "ne da pročitati") {
			t.Errorf("očekujem note o grešci čitanja letve objekta, dobio: %s", js)
		}
		if strings.Contains(js, "SQLITE_CORRUPT") {
			t.Errorf("tekst greške baze ne smije u odgovor: %s", js)
		}
		if !strings.Contains(dnevnik.String(), "SQLITE_CORRUPT") {
			t.Errorf("greška baze mora u dnevnik: %q", dnevnik.String())
		}
	})

	// Kad letve objekta nema u registru, in_registry je false i nema note
	t.Run("get_structure letve nema", func(t *testing.T) {
		obj := models.Structure{ID: uuid.New(), Code: "p-u2", Name: "Ustava Istok", Kind: models.StructureKindSluice,
			StationID: id1.String(), StationName: "Istočna letva"}
		l := lazniRegistri{objekti: []models.Structure{obj}}
		rez, err := izvedi(t, izvoriIz(l, sve, ustrojGreska{}), "get_structure", `{"structure":"p-u2"}`)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(rez)
		if err != nil {
			t.Fatal(err)
		}
		js := string(b)
		if !strings.Contains(js, `"in_registry":false`) || strings.Contains(js, `"note"`) {
			t.Errorf("kad letve nema: očekujem in_registry:false bez note, dobio: %s", js)
		}
	})
}

// Kad čitanje tuđih prognoza letve u skupini ili čitanje srednjeg protoka iz
// arhive padne, alati compare_forecasts i get_station kratko jave da se taj
// dio sad ne da pročitati i zapišu uzrok u dnevnik.
func TestGreskaCitanjaTudihISrednjegProtoka(t *testing.T) {
	errBaza := errors.New("SQLITE_BUSY: baza zaključana")

	// 3. compare_forecasts bez letve: greška čitanja tuđih prognoza
	t.Run("compare_forecasts greska tudih", func(t *testing.T) {
		dnevnik := hvatajDnevnikPomocnika(t)
		o := novaOkolinaOcitanja(t)
		lp := &laznaPrognoza{svih: []LetvaUIzdanju{{Letva: "p-ravnica", Izdanje: valIzdanja()}}, gTude: errBaza}
		// ista letva u dvije skupine: u napomeni i u dnevniku je jednom
		ls := &lazneSkupine{s: []SkupinaTudih{{Letve: []LetvaSkupine{{Letva: "p-ravnica"}}}, {Letve: []LetvaSkupine{{Letva: "p-ravnica"}}}}}
		s := o.servisSkupina(t, lp, ls)
		k := izmisljeni("aanic", vodocuvar())
		out := pozovi[OdgovorSkupina](t, s, k, "compare_forecasts", `{}`)
		if out.Note == "" || out.Note == porukaPrazneSkupine {
			t.Errorf("očekujem napomenu o grešci čitanja tuđih prognoza, dobio: %q", out.Note)
		}
		if !strings.Contains(out.Note, "ne daju pročitati") || strings.Count(out.Note, "Ravnica") != 1 {
			t.Errorf("napomena mora navesti što se ne da pročitati: %q", out.Note)
		}
		if strings.Contains(out.Note, "SQLITE_BUSY") {
			t.Errorf("tekst baze ne smije u odgovor: %q", out.Note)
		}
		if strings.Count(dnevnik.String(), "SQLITE_BUSY") != 1 {
			t.Errorf("greška mora u dnevnik, jednim retkom: %q", dnevnik.String())
		}
	})

	// 4. get_station: greška čitanja srednjeg protoka iz arhive
	t.Run("get_station greska srednjeg protoka", func(t *testing.T) {
		dnevnik := hvatajDnevnikPomocnika(t)
		o := novaOkolinaOcitanja(t)
		kr := &krajnostiSaSrednjim{greska: errBaza}
		s := o.servisSKrajnostima(t, kr)
		k := izmisljeni("aanic", vodocuvar())
		raw, err := pozoviJSON(t, s, k, "get_station", `{"station":"p-ravnica"}`)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(raw, `"mean_flow_note"`) || !strings.Contains(raw, "ne da pročitati") {
			t.Errorf("očekujem mean_flow_note o grešci čitanja srednjeg protoka, dobio: %s", raw)
		}
		if strings.Contains(raw, "SQLITE_BUSY") {
			t.Errorf("tekst baze ne smije u odgovor: %s", raw)
		}
		if !strings.Contains(dnevnik.String(), "SQLITE_BUSY") {
			t.Errorf("greška mora u dnevnik: %q", dnevnik.String())
		}
	})

	// Kad je srednji protok uredno pročitan, mean_flow_note ne postoji u JSON-u
	t.Run("get_station srednji protok uredan", func(t *testing.T) {
		o := novaOkolinaOcitanja(t)
		kr := &krajnostiSaSrednjim{srednji: izmisljeniSrednji()}
		s := o.servisSKrajnostima(t, kr)
		k := izmisljeni("aanic", vodocuvar())
		raw, err := pozoviJSON(t, s, k, "get_station", `{"station":"p-ravnica"}`)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(raw, `"mean_flow_note"`) {
			t.Errorf("uredan odgovor ne smije imati mean_flow_note: %s", raw)
		}
	})
}
