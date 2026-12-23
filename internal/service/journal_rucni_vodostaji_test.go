package service

import (
	"context"
	"strings"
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

// Obrazac u kojem vodostaji nisu dirani ostavlja one koji su sad na listu,
// i kad nosi stariji tekst: ne vraća ga i ne čini vodostaje ručnima.
func TestObrazacBezDiranihVodostaja(t *testing.T) {
	p, j, ocitanja, letva := probaRucnih(t, 321)
	list, _ := p.nalog(t, j, p.oUB)
	stari := *p.list(t, list.ID)
	ocitaj(t, p, ocitanja, letva, 8, 330)
	p.osvjezi(t, j, list.ID)
	_, perms := sektorski("B")
	stari.Label = "druga ekipa"
	if err := p.s.UpdateSheetObrasca(context.Background(), perms, p.oUB, j, &stari, false); err != nil {
		t.Fatal(err)
	}
	if sh := p.list(t, list.ID); sh.WaterLevels != "Primjerovo: 330 cm" || sh.RucniVodostaji() || sh.Label != "druga ekipa" {
		t.Fatalf("obrazac bez diranih vodostaja: %q, %q, %q", sh.WaterLevels, sh.VodostajiPrograma, sh.Label)
	}
	ocitaj(t, p, ocitanja, letva, 9, 340)
	if stanje, sh := p.osvjezi(t, j, list.ID); stanje != VodostajiOsvjezeni || sh.WaterLevels != "Primjerovo: 340 cm" {
		t.Errorf("osvježavanje poslije: %v, %q", stanje, sh.WaterLevels)
	}
}

// Dok povlačenje prilika čeka Open-Meteo, dežurni spremi dojavljeni broj.
// Kad odgovor stigne, broj ostaje.
func TestRucniBrojSpremljenDokPovlacenjeCeka(t *testing.T) {
	p, j, ocitanja, letva := probaRucnih(t, 321)
	sp := novaSporaPrognoza(t, p.s)
	list, _ := p.nalog(t, j, p.oUB)
	ocitaj(t, p, ocitanja, letva, 8, 330)
	gotovo := sp.osvjeziUPozadini(t, p, j, list.ID)
	_, perms := sektorski("B")
	if err := p.s.UpisiVodostaje(context.Background(), perms, p.oUB, j, &models.JournalSheet{ID: list.ID}, " Primjerovo: 300 cm "); err != nil {
		t.Fatal(err)
	}
	if err := sp.pustiOdgovor(t, gotovo); err != nil {
		t.Fatal(err)
	}
	if sh := p.list(t, list.ID); sh.WaterLevels != "Primjerovo: 300 cm" || !sh.RucniVodostaji() {
		t.Errorf("nakon povlačenja: %q, programa %q", sh.WaterLevels, sh.VodostajiPrograma)
	}

	// i tekst koji je program bio upisao, spremljen prije povlačenja, ručni je
	p.upisiVodostaje(t, j, list.ID, "")
	if _, sh := p.osvjezi(t, j, list.ID); sh.WaterLevels != "Primjerovo: 330 cm" {
		t.Fatalf("ispražnjeno: %q", sh.WaterLevels)
	}
	if err := p.s.UpisiVodostaje(context.Background(), perms, p.oUB, j, &models.JournalSheet{ID: list.ID}, "Primjerovo: 330 cm"); err != nil {
		t.Fatal(err)
	}
	ocitaj(t, p, ocitanja, letva, 9, 340)
	if stanje, sh := p.osvjezi(t, j, list.ID); stanje != VodostajiRucni || sh.WaterLevels != "Primjerovo: 330 cm" {
		t.Errorf("rukom tekst programa: %v, %q", stanje, sh.WaterLevels)
	}
}

// Vodostaje, ni prije povlačenja ni s obrascem, ne sprema ni osoba bez
// prava pisanja u dnevnik ni dnevnik COP-a, koji nema listova.
func TestUpisiVodostajeBezPrava(t *testing.T) {
	p, j, _, _ := probaRucnih(t, 321)
	ctx := context.Background()
	list, _ := p.nalog(t, j, p.oUB)
	_, tudji := sektorski("A")
	if err := p.s.UpisiVodostaje(ctx, tudji, p.oUB, j, &models.JournalSheet{ID: list.ID}, "Primjerovo: 300 cm"); err == nil || err.Error() != "nemaš pravo pisati u ovaj dnevnik" {
		t.Errorf("bez prava: %v", err)
	}
	obrazac := *p.list(t, list.ID)
	obrazac.WaterLevels = "Primjerovo: 300 cm"
	if err := p.s.UpdateSheetObrasca(ctx, tudji, p.oUB, j, &obrazac, true); err == nil || err.Error() != "nemaš pravo pisati u ovaj dnevnik" {
		t.Errorf("obrazac bez prava: %v", err)
	}
	_, perms := sektorski("B")
	cop := *j
	cop.CentarSektor = "B"
	if err := p.s.UpisiVodostaje(ctx, perms, p.oUB, &cop, &models.JournalSheet{ID: list.ID}, "Primjerovo: 300 cm"); err == nil || !strings.Contains(err.Error(), "dnevnik COP-a nema listova") {
		t.Errorf("dnevnik COP-a: %v", err)
	}
	if err := p.s.UpdateSheetObrasca(ctx, perms, p.oUB, &cop, &obrazac, true); err == nil || !strings.Contains(err.Error(), "dnevnik COP-a nema listova") {
		t.Errorf("obrazac u dnevniku COP-a: %v", err)
	}
	if sh := p.list(t, list.ID); sh.WaterLevels != "Primjerovo: 321 cm" || sh.RucniVodostaji() {
		t.Errorf("list se promijenio: %q, programa %q", sh.WaterLevels, sh.VodostajiPrograma)
	}
}

// Stariji program je promijenio ili ispraznio vodostaje, a tekst programa
// ostao je iz prethodne verzije. Kad se na listu spremi samo osoblje, tekst
// programa se briše, pa rukom upisan isti tekst kasnije ne izgleda kao
// programski. Rukom upisan tekst programa uvijek je ručni.
func TestRucnoIstoKaoTekstPrograma(t *testing.T) {
	for _, naListu := range []string{"Primjerovo: 12 cm", ""} {
		p, j, ocitanja, letva := probaRucnih(t, 321)
		ctx := context.Background()
		_, perms := sektorski("B")
		list, _ := p.nalog(t, j, p.oUB)
		sh := p.list(t, list.ID)
		sh.WaterLevels, sh.VodostajiPrograma = naListu, "Primjerovo: 10 cm"
		if err := p.repo.SaveSheet(ctx, sh); err != nil {
			t.Fatal(err)
		}
		samoOsoblje := *p.list(t, list.ID)
		samoOsoblje.Staff = "RADNIK 2"
		if err := p.s.UpdateSheetObrasca(ctx, perms, p.oUB, j, &samoOsoblje, false); err != nil {
			t.Fatal(err)
		}
		if sh := p.list(t, list.ID); sh.VodostajiPrograma != "" || sh.WaterLevels != naListu {
			t.Errorf("na listu %q, samo osoblje: %q, programa %q", naListu, sh.WaterLevels, sh.VodostajiPrograma)
		}
		sh = p.list(t, list.ID)
		sh.VodostajiPrograma = "Primjerovo: 10 cm"
		if err := p.repo.SaveSheet(ctx, sh); err != nil {
			t.Fatal(err)
		}
		p.upisiVodostaje(t, j, list.ID, "Primjerovo: 10 cm")
		ocitaj(t, p, ocitanja, letva, 8, 330)
		if stanje, sh := p.osvjezi(t, j, list.ID); stanje != VodostajiRucni || sh.WaterLevels != "Primjerovo: 10 cm" {
			t.Errorf("na listu %q, rukom tekst programa: %v, %q", naListu, stanje, sh.WaterLevels)
		}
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
