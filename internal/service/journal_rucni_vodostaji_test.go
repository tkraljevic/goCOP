package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// probaRucnih je dnevnik s jednom izmišljenom letvom i očitanjem razina
// toga jutra
func probaRucnih(t *testing.T, razina int) (*upisiProba, *models.Journal, *repository.ReadingRepository, *models.Station) {
	t.Helper()
	p := novaUpisiProba(t)
	rec := ledger.New(p.baza, "test")
	stanice := repository.NewStationRepository(p.baza, rec)
	ocitanja := repository.NewReadingRepository(p.baza, rec)
	p.s = NewJournalService(p.repo, stanice, ocitanja)
	novaSporaPrognoza(t, p.s)
	letva := &models.Station{ID: uuid.New(), Code: "PRIMJER", Name: "Primjerovo"}
	if err := stanice.CreateStation(context.Background(), letva); err != nil {
		t.Fatal(err)
	}
	ocitaj(t, p, ocitanja, letva, 7, razina)
	j := p.dnevnikSKoordinatama()
	j.Gauges = "PRIMJER"
	return p, j, ocitanja, letva
}

func ocitaj(t *testing.T, p *upisiProba, ocitanja *repository.ReadingRepository, letva *models.Station, sat, razina int) {
	t.Helper()
	if err := ocitanja.Create(context.Background(), &models.Reading{ID: uuid.New(), StationID: letva.ID.String(),
		MeasuredAt: p.pocetak.Add(time.Duration(sat) * time.Hour), LevelCm: &razina}); err != nil {
		t.Fatal(err)
	}
}

// osvjezi osvježi list i vrati stanje vodostaja i list iz baze
func (p *upisiProba) osvjezi(t *testing.T, j *models.Journal, id string) (VodostajiNaListu, *models.JournalSheet) {
	t.Helper()
	_, perms := sektorski("B")
	kopija := models.JournalSheet{ID: id}
	v, err := p.s.RefreshWeather(context.Background(), perms, p.oUB, j, &kopija)
	if err != nil {
		t.Fatal(err)
	}
	return v.Stanje, p.list(t, id)
}

func (p *upisiProba) upisiVodostaje(t *testing.T, j *models.Journal, id, vodostaji string) {
	t.Helper()
	_, perms := sektorski("B")
	upd := *p.list(t, id)
	upd.WaterLevels = vodostaji
	if err := p.s.UpdateSheet(context.Background(), perms, p.oUB, j, &upd); err != nil {
		t.Fatal(err)
	}
}

// Vodostaje koje je dežurni upisao rukom osvježavanje ne mijenja, a
// prilike osvježi. Kad dežurni polje isprazni, osvježavanje opet upiše
// očitanja.
func TestRucneVodostajeOsvjezavanjeNeMijenja(t *testing.T) {
	p, j, ocitanja, letva := probaRucnih(t, 321)
	list, _ := p.nalog(t, j, p.oUB)
	if sh := p.list(t, list.ID); sh.WaterLevels != "Primjerovo: 321 cm" || sh.RucniVodostaji() {
		t.Fatalf("novi list: vodostaji %q, programa %q", sh.WaterLevels, sh.VodostajiPrograma)
	}

	ocitaj(t, p, ocitanja, letva, 8, 330)
	if stanje, sh := p.osvjezi(t, j, list.ID); stanje != VodostajiOsvjezeni || sh.WaterLevels != "Primjerovo: 330 cm" || sh.RucniVodostaji() {
		t.Fatalf("programski vodostaji: %v, %q", stanje, sh.WaterLevels)
	}

	p.upisiVodostaje(t, j, list.ID, "Primjerovo: 300 cm")
	prije := p.list(t, list.ID)
	ocitaj(t, p, ocitanja, letva, 9, 340)
	stanje, sh := p.osvjezi(t, j, list.ID)
	if stanje != VodostajiRucni || sh.WaterLevels != "Primjerovo: 300 cm" {
		t.Errorf("ručni vodostaji: %v, %q", stanje, sh.WaterLevels)
	}
	if sh.Temperature == nil || prije.Temperature == nil || *sh.Temperature == *prije.Temperature {
		t.Errorf("prilike nisu osvježene: prije %v, poslije %v", prije.Temperature, sh.Temperature)
	}

	p.upisiVodostaje(t, j, list.ID, "")
	if stanje, sh := p.osvjezi(t, j, list.ID); stanje != VodostajiOsvjezeni || sh.WaterLevels != "Primjerovo: 340 cm" || sh.RucniVodostaji() {
		t.Errorf("ispražnjeno polje: %v, %q", stanje, sh.WaterLevels)
	}
}

// Obrazac spremljen s istim vodostajima, i kad im je promijenio razmake ili
// prijelom retka, ne čini ih ručnima.
func TestObrazacBezIzmjeneVodostajaNijeRucni(t *testing.T) {
	p, j, ocitanja, letva := probaRucnih(t, 321)
	list, _ := p.nalog(t, j, p.oUB)
	p.upisiVodostaje(t, j, list.ID, "  Primjerovo:\r\n321   cm ")
	ocitaj(t, p, ocitanja, letva, 8, 330)
	if stanje, sh := p.osvjezi(t, j, list.ID); stanje != VodostajiOsvjezeni || sh.WaterLevels != "Primjerovo: 330 cm" {
		t.Errorf("obrazac bez izmjene: %v, %q", stanje, sh.WaterLevels)
	}
}

// List nastao prije pamćenja teksta programa nema ga, pa su mu upisani
// vodostaji ručni; prazno polje se popuni.
func TestStariListImaRucneVodostaje(t *testing.T) {
	p, j, _, _ := probaRucnih(t, 321)
	ctx := context.Background()
	stari := &models.JournalSheet{JournalID: j.ID, Date: p.pocetak, WaterLevels: "Primjerovo: 280 cm"}
	prazan := &models.JournalSheet{JournalID: j.ID, Date: p.pocetak, Label: "druga ekipa"}
	for _, sh := range []*models.JournalSheet{stari, prazan} {
		if err := p.repo.SaveSheet(ctx, sh); err != nil {
			t.Fatal(err)
		}
	}
	if stanje, sh := p.osvjezi(t, j, stari.ID); stanje != VodostajiRucni || sh.WaterLevels != "Primjerovo: 280 cm" {
		t.Errorf("stari list: %v, %q", stanje, sh.WaterLevels)
	}
	if stanje, sh := p.osvjezi(t, j, prazan.ID); stanje != VodostajiOsvjezeni || sh.WaterLevels != "Primjerovo: 321 cm" {
		t.Errorf("stari prazan list: %v, %q", stanje, sh.WaterLevels)
	}
}

// Kad dežurni polje isprazni ili promijeni i spremi, a poslije rukom upiše
// baš tekst koji je program bio upisao, vodostaji su ručni.
func TestIstiTekstUpisanRukomJeRucni(t *testing.T) {
	for _, medju := range []string{"", "Primjerovo: 300 cm"} {
		p, j, ocitanja, letva := probaRucnih(t, 321)
		list, _ := p.nalog(t, j, p.oUB)
		p.upisiVodostaje(t, j, list.ID, medju)
		p.upisiVodostaje(t, j, list.ID, "Primjerovo: 321 cm")
		ocitaj(t, p, ocitanja, letva, 8, 330)
		if stanje, sh := p.osvjezi(t, j, list.ID); stanje != VodostajiRucni || sh.WaterLevels != "Primjerovo: 321 cm" {
			t.Errorf("između %q: %v, %q", medju, stanje, sh.WaterLevels)
		}
	}
}
