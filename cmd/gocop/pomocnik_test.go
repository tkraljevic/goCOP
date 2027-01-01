package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/pomocnik"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/web"
)

// Čvor slaže pomoćnika uz bazu: sjemenke.db nastane uz gocop.db, a alati su
// na popisu. Kad sjemenke.db, Pomoć ili popis alata ne valjaju, čvor radi
// dalje bez pomoćnika.
func TestPokreniPomocnika(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gocop.db")
	baza, err := db.OpenDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	if err := db.InitSchema(baza); err != nil {
		t.Fatal(err)
	}
	knjiga := ledger.New(baza, "cvor-p")
	moduli := service.NewModuleService(repository.NewModuleRepository(baza, knjiga))
	ustroj := service.NewOrgService(repository.NewOrgRepository(baza, knjiga), nil)
	postaje := repository.NewStationRepository(baza, knjiga)
	dionice := service.NewSectionService(repository.NewSectionRepository(baza, knjiga), service.NewSSEBroker())
	iz := izvoriPomocnika{moduli: moduli, ustroj: ustroj,
		letve: service.NewStationService(postaje, dionice, service.NewSSEBroker()),
		ocitanja: service.NewReadingService(repository.NewReadingRepository(baza, knjiga), postaje,
			repository.NewStructureRepository(baza, knjiga), dionice, nil)}

	p := pokreniPomocnika(dbPath, baza, iz, "0.0.0-test")
	if p.servis == nil {
		t.Fatalf("pomoćnik bez servisa: %+v", p)
	}
	var imena []string
	for _, a := range p.servis.SviAlati() {
		imena = append(imena, a.Ime)
	}
	if strings.Join(imena, ",") != "search_knowledge,whoami,read_help,calculate,list_stations,get_station,get_readings,get_latest_readings,get_device_status,"+
		"get_forecast,get_forecasts_summary,compare_forecasts,get_rain,get_snow,get_ice,"+
		"list_sections,get_section,read_section_rows,list_structures,get_structure,get_defense_status,list_events,list_watercourses,list_areas,check_completeness,get_geometry,check_sections,"+
		"get_history,get_archive_series,get_longitudinal_profile,search_regulations,get_regulation_part,get_regulation_history,get_node_status,"+
		"list_bug_reports,update_station,set_watercourse_line,correct_journal_entries,record_manual_readings,correct_station_readings" {
		t.Errorf("alati na čvoru: %v", imena)
	}
	if _, ok, err := zadnjeIzdanjeServera(&web.Server{})(); ok || err != nil {
		t.Error("izdanje prognoze bez baze prognoza")
	}
	if a := nizoviServera(&web.Server{})(); a != nil {
		t.Errorf("nizovi bez otvorene arhive: %v", a) // alat tada javi da arhive nema
	}
	if w := p.Web(); w.MCP == nil || w.Kljucevi == nil {
		t.Errorf("web bez MCP-a ili ključeva: %+v", w)
	}
	if _, err := os.Stat(filepath.Join(dir, "sjemenke.db")); err != nil {
		t.Errorf("sjemenke.db nije uz bazu: %v", err)
	}
	if err := p.Zatvori(); err != nil {
		t.Fatal(err)
	}

	// sjemenke.db je mapa: nema pomoćnika, a ni greške pri zatvaranju
	blokiran := t.TempDir()
	if err := os.Mkdir(filepath.Join(blokiran, "sjemenke.db"), 0o755); err != nil {
		t.Fatal(err)
	}
	if p := pokreniPomocnika(filepath.Join(blokiran, "gocop.db"), baza, iz, ""); p.servis != nil || p.Zatvori() != nil {
		t.Error("pomoćnik bez sjemenke.db")
	} else if w := p.Web(); w.MCP != nil || w.Kljucevi == nil {
		// bez MCP-a /mcp javlja da pomoćnik nije pokrenut, a ključevi ostaju
		t.Errorf("web bez sjemenki: %+v", w)
	}

	// Pomoć se ne čita
	stari := predlozakPomoci
	predlozakPomoci = "templates/nema.html"
	if p := pokreniPomocnika(dbPath, baza, iz, ""); p.servis != nil {
		t.Error("pomoćnik bez Pomoći")
	}
	predlozakPomoci = stari

	// neispravan popis alata: znanje se ipak zatvara
	stariAlati := alatiPomocnika
	alatiPomocnika = func(izvoriPomocnika, *pomocnik.Znanje) []pomocnik.Alat { return []pomocnik.Alat{{Ime: "bez_opisa"}} }
	defer func() { alatiPomocnika = stariAlati }()
	p = pokreniPomocnika(dbPath, baza, iz, "")
	if p.servis != nil || p.znanje == nil {
		t.Fatalf("neispravan popis alata: %+v", p)
	}
	if err := p.Zatvori(); err != nil {
		t.Fatal(err)
	}
}

// Čitač arhive uzima se pri svakom pozivu alata: arhiva otvorena poslije
// pokretanja pomoćnika odmah je na raspolaganju.
func TestNizoviServeraCitajuOtvorenuArhivu(t *testing.T) {
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	baza, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`CREATE TABLE nizovi (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if err := baza.Close(); err != nil {
		t.Fatal(err)
	}
	s := &web.Server{}
	nizovi := nizoviServera(s)
	if a := nizovi(); a != nil {
		t.Fatalf("nizovi prije otvaranja arhive: %v", a)
	}
	arhiva, err := repository.OpenArhiva(put)
	if err != nil {
		t.Fatal(err)
	}
	defer arhiva.Close()
	s.SetArhiva(arhiva)
	if a := nizovi(); a != pomocnik.NizoviArhive(arhiva) {
		t.Errorf("čitač nije otvorena arhiva: %v", a)
	}
}
