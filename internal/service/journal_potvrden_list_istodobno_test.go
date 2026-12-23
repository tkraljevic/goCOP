package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/weather"
)

// sporaPrognoza je poslužitelj prilika koji, dok je zadržan, na svaki upit
// najprije javi da je upit stigao, a odgovori tek kad ga test pusti.
// Temperatura u odgovoru je redni broj upita. Prilike su izmišljene.
type sporaPrognoza struct {
	zadrzi atomic.Bool
	poziva atomic.Int32
	stigao chan struct{}
	pusti  chan struct{}
}

func novaSporaPrognoza(t *testing.T, s *JournalService) *sporaPrognoza {
	t.Helper()
	sp := &sporaPrognoza{stigao: make(chan struct{}, 1), pusti: make(chan struct{})}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := sp.poziva.Add(1)
		if sp.zadrzi.Load() {
			sp.stigao <- struct{}{}
			<-sp.pusti
		}
		fmt.Fprintf(w, `{"hourly":{"time":["%sT12:00"],"temperature_2m":[%d],"wind_speed_10m":[18],"surface_pressure":[1015],"precipitation":[0],"weather_code":[3]}}`,
			r.URL.Query().Get("start_date"), n)
	}))
	t.Cleanup(srv.Close)
	s.weather = &weather.Client{BaseURL: srv.URL, Archive: srv.URL}
	return sp
}

// osvjeziUPozadini pokrene povlačenje prilika i čeka da upit stigne do
// poslužitelja; greška povlačenja stiže kanalom kad test pusti odgovor
func (sp *sporaPrognoza) osvjeziUPozadini(t *testing.T, p *upisiProba, j *models.Journal, id string) <-chan error {
	t.Helper()
	sp.zadrzi.Store(true)
	gotovo := make(chan error, 1)
	go func() {
		_, perms := sektorski("B")
		kopija := models.JournalSheet{ID: id}
		_, err := p.s.RefreshWeather(context.Background(), perms, p.oUB, j, &kopija)
		gotovo <- err
	}()
	select {
	case <-sp.stigao:
	case <-time.After(5 * time.Second):
		t.Fatal("upit za prilike nije stigao do poslužitelja")
	}
	return gotovo
}

func (sp *sporaPrognoza) pustiOdgovor(t *testing.T, gotovo <-chan error) error {
	t.Helper()
	sp.zadrzi.Store(false)
	sp.pusti <- struct{}{}
	select {
	case err := <-gotovo:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("povlačenje prilika nije završilo")
		return nil
	}
}

// dnevnikSKoordinatama je dnevnik usluge B s koordinatama za prilike
func (p *upisiProba) dnevnikSKoordinatama() *models.Journal {
	j := *p.uslugaB
	lat, lon := 45.5, 18.5
	j.Latitude, j.Longitude = &lat, &lon
	return &j
}

func (p *upisiProba) list(t *testing.T, id string) *models.JournalSheet {
	t.Helper()
	sh, err := p.s.GetSheet(context.Background(), id)
	if err != nil || sh == nil {
		t.Fatalf("list %s: %+v, %v", id, sh, err)
	}
	return sh
}

// Dok Open-Meteo sporo odgovara, nadzor potvrdi list. Povučene prilike
// tada se upišu uz potvrdu, a ne preko nje. Kad za vrijeme drugog
// povlačenja potvrdi i izvođač, list je potvrđen s obje strane i prilike
// se više ne upisuju; potvrde ostaju.
func TestPotvrdaDokPrilikeCekaju(t *testing.T) {
	p := novaUpisiProba(t)
	ctx := context.Background()
	sp := novaSporaPrognoza(t, p.s)
	j := p.dnevnikSKoordinatama()
	list, _ := p.nalog(t, j, p.oUB)
	nadzor, ovlNadzor := ovlastenik(15, models.RoleContractOfficerA2)
	izvodjac, ovlIzv := osobaUSektoruB(models.RoleServiceLeaderForeman, models.ScopeArea, 15)

	gotovo := sp.osvjeziUPozadini(t, p, j, list.ID)
	if err := p.s.ConfirmSheet(ctx, nadzor, ovlNadzor, p.oUB, j, list.ID); err != nil {
		t.Fatal(err)
	}
	if err := sp.pustiOdgovor(t, gotovo); err != nil {
		t.Fatalf("prilike nakon potvrde nadzora: %v", err)
	}
	sh := p.list(t, list.ID)
	if sh.SupervisorConfirmedAt == nil || sh.Temperature == nil || *sh.Temperature != 2 {
		t.Fatalf("nakon prvog povlačenja: potvrda nadzora %v, temperatura %v", sh.SupervisorConfirmedAt, sh.Temperature)
	}

	gotovo = sp.osvjeziUPozadini(t, p, j, list.ID)
	if err := p.s.ConfirmSheet(ctx, izvodjac, ovlIzv, p.oUB, j, list.ID); err != nil {
		t.Fatal(err)
	}
	if err := sp.pustiOdgovor(t, gotovo); err == nil || err.Error() != porukaPotvrdenList {
		t.Errorf("prilike na listu potvrđenom za vrijeme povlačenja: %v", err)
	}
	sh = p.list(t, list.ID)
	if !sh.IsConfirmed() || sh.Temperature == nil || *sh.Temperature != 2 {
		t.Errorf("nakon drugog povlačenja: potvrđen %v, temperatura %v", sh.IsConfirmed(), sh.Temperature)
	}
}

// Dok Open-Meteo sporo odgovara, razmjenom stigne list koji su na drugom
// računalu potvrdili i izvođač i nadzor. Povučene prilike se tada ne
// upisuju i ne brišu potvrde koje su stigle.
func TestPotvrdenListStigneRazmjenomDokPrilikeCekaju(t *testing.T) {
	p := novaUpisiProba(t)
	ctx := context.Background()
	sp := novaSporaPrognoza(t, p.s)
	j := p.dnevnikSKoordinatama()
	list, _ := p.nalog(t, j, p.oUB)

	gotovo := sp.osvjeziUPozadini(t, p, j, list.ID)
	zadnja, err := p.rec.Latest(ctx, repository.EntityJournalSheets, list.ID)
	if err != nil || zadnja == nil {
		t.Fatalf("verzija lista: %v", err)
	}
	potvrden := *p.list(t, list.ID)
	kad := time.Date(2026, 10, 1, 15, 0, 0, 0, time.UTC)
	potvrden.ContractorConfirmedBy, potvrden.ContractorConfirmedAt = "Izvođač s drugog računala", &kad
	potvrden.SupervisorConfirmedBy, potvrden.SupervisorConfirmedAt = "Nadzor s drugog računala", &kad
	sadrzaj, err := json.Marshal(potvrden)
	if err != nil {
		t.Fatal(err)
	}
	oznaka, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	stigla := *zadnja
	stigla.VersionID, stigla.NodeID, stigla.Supersedes = oznaka.String(), "drugo-racunalo", zadnja.VersionID
	stigla.Payload, stigla.CreatedAt = sadrzaj, time.Now().UTC()
	stigla.Potpis, stigla.KljucAutora = "", ""
	verzije := []ledger.Version{stigla}
	if _, err := p.rec.Apply(ctx, verzije); err != nil {
		t.Fatal(err)
	}
	if err := repository.ApplyVersions(ctx, p.baza, p.rec, verzije); err != nil {
		t.Fatal(err)
	}

	if err := sp.pustiOdgovor(t, gotovo); err == nil || err.Error() != porukaPotvrdenList {
		t.Errorf("prilike na listu koji je stigao potvrđen: %v", err)
	}
	sh := p.list(t, list.ID)
	if !sh.IsConfirmed() || sh.SupervisorConfirmedBy != "Nadzor s drugog računala" || sh.Temperature == nil || *sh.Temperature != 1 {
		t.Errorf("list nakon povlačenja: %+v", sh)
	}
	if v, err := p.rec.Latest(ctx, repository.EntityJournalSheets, list.ID); err != nil || v == nil || v.VersionID != stigla.VersionID {
		t.Errorf("nastala je nova verzija lista preko one koja je stigla: %+v, %v", v, err)
	}
}

// Izvođač i nadzor potvrđuju list u istom trenutku, a netko treći mijenja
// osoblje. Obje potvrde uvijek ostanu. Izmjena osoblja ili ostane, ili je
// odbijena jer su obje potvrde stigle prije nje. Pustiti uz -race.
func TestIstodobnePotvrdeIUredjivanje(t *testing.T) {
	p := novaUpisiProba(t)
	ctx := context.Background()
	nadzor, ovlNadzor := ovlastenik(15, models.RoleContractOfficerA2)
	izvodjac, ovlIzv := osobaUSektoruB(models.RoleServiceLeaderForeman, models.ScopeArea, 15)
	_, perms := sektorski("B")
	for i := range 30 {
		sh, err := p.s.NewSheet(ctx, nadzor, ovlNadzor, p.oUB, p.uslugaB, p.pocetak.AddDate(0, 0, i), "")
		if err != nil {
			t.Fatal(err)
		}
		osoblje := fmt.Sprintf("ekipa %d", i)
		var wg sync.WaitGroup
		kreni := make(chan struct{})
		greske := make([]error, 3)
		radi := func(k int, f func() error) {
			wg.Go(func() {
				<-kreni
				greske[k] = f()
			})
		}
		radi(0, func() error { return p.s.ConfirmSheet(ctx, nadzor, ovlNadzor, p.oUB, p.uslugaB, sh.ID) })
		radi(1, func() error { return p.s.ConfirmSheet(ctx, izvodjac, ovlIzv, p.oUB, p.uslugaB, sh.ID) })
		radi(2, func() error {
			upd := *sh
			upd.Staff = osoblje
			return p.s.UpdateSheet(ctx, perms, p.oUB, p.uslugaB, &upd)
		})
		close(kreni)
		wg.Wait()
		if greske[0] != nil || greske[1] != nil {
			t.Fatalf("list %d: potvrde %v, %v", i, greske[0], greske[1])
		}
		poslije := p.list(t, sh.ID)
		if !poslije.IsConfirmed() {
			t.Fatalf("list %d: izgubljena potvrda: izvođač %v, nadzor %v", i, poslije.ContractorConfirmedAt, poslije.SupervisorConfirmedAt)
		}
		switch {
		case greske[2] == nil && poslije.Staff != osoblje:
			t.Fatalf("list %d: izmjena osoblja javljena kao spremljena, a nema je: %q", i, poslije.Staff)
		case greske[2] != nil && greske[2].Error() != porukaPotvrdenList:
			t.Fatalf("list %d: izmjena osoblja: %v", i, greske[2])
		}
	}
}

// Kad za letve s naslovnice nema nijednog očitanja, ručno upisani vodostaji
// ostaju i poruka ne kaže da su osvježeni. Kad očitanje postoji, upiše se.
// Opis uvjeta upisan rukom ostaje, a prazan se popuni. Letva, očitanje i
// prilike su izmišljeni.
func TestVodostajiSamoIzOcitanja(t *testing.T) {
	p := novaUpisiProba(t)
	ctx := context.Background()
	rec := ledger.New(p.baza, "test")
	stanice := repository.NewStationRepository(p.baza, rec)
	ocitanja := repository.NewReadingRepository(p.baza, rec)
	p.s = NewJournalService(p.repo, stanice, ocitanja)
	novaSporaPrognoza(t, p.s)
	letva := &models.Station{ID: uuid.New(), Code: "PRIMJER", Name: "Primjerovo", Watercourse: "Primjerica"}
	if err := stanice.CreateStation(ctx, letva); err != nil {
		t.Fatal(err)
	}
	j := p.dnevnikSKoordinatama()
	j.Gauges = "PRIMJER"
	list, _ := p.nalog(t, j, p.oUB)
	_, perms := sektorski("B")
	upd := *p.list(t, list.ID)
	upd.WaterLevels, upd.Conditions = "upisano rukom", "magla"
	if err := p.s.UpdateSheet(ctx, perms, p.oUB, j, &upd); err != nil {
		t.Fatal(err)
	}

	kopija := models.JournalSheet{ID: list.ID}
	vodostaji, err := p.s.RefreshWeather(ctx, perms, p.oUB, j, &kopija)
	if err != nil || vodostaji {
		t.Fatalf("bez očitanja: vodostaji %v, %v", vodostaji, err)
	}
	if sh := p.list(t, list.ID); sh.WaterLevels != "upisano rukom" || sh.Conditions != "magla" {
		t.Errorf("bez očitanja: vodostaji %q, uvjeti %q", sh.WaterLevels, sh.Conditions)
	}

	razina := 321
	if err := ocitanja.Create(ctx, &models.Reading{ID: uuid.New(), StationID: letva.ID.String(), MeasuredAt: p.pocetak.Add(7 * time.Hour), LevelCm: &razina}); err != nil {
		t.Fatal(err)
	}
	upd = *p.list(t, list.ID)
	upd.Conditions = ""
	if err := p.s.UpdateSheet(ctx, perms, p.oUB, j, &upd); err != nil {
		t.Fatal(err)
	}
	vodostaji, err = p.s.RefreshWeather(ctx, perms, p.oUB, j, &kopija)
	if err != nil || !vodostaji {
		t.Fatalf("s očitanjem: vodostaji %v, %v", vodostaji, err)
	}
	sh := p.list(t, list.ID)
	if sh.WaterLevels != "Primjerica - Primjerovo: 321 cm" || sh.Conditions == "" || kopija.WaterLevels != sh.WaterLevels {
		t.Errorf("s očitanjem: vodostaji %q, uvjeti %q, kopija %q", sh.WaterLevels, sh.Conditions, kopija.WaterLevels)
	}
}

// List koji je potvrdio samo izvođač još prima prilike i izmjene uvjeta, a
// potvrda izvođača ostaje.
func TestListKojiJePotvrdioSamoIzvodjac(t *testing.T) {
	p := novaUpisiProba(t)
	ctx := context.Background()
	novaSporaPrognoza(t, p.s)
	j := p.dnevnikSKoordinatama()
	list, _ := p.nalog(t, j, p.oUB)
	izvodjac, ovlIzv := osobaUSektoruB(models.RoleServiceLeaderForeman, models.ScopeArea, 15)
	if err := p.s.ConfirmSheet(ctx, izvodjac, ovlIzv, p.oUB, j, list.ID); err != nil {
		t.Fatal(err)
	}
	_, perms := sektorski("B")
	kopija := *list // kopija prije potvrde
	if _, err := p.s.RefreshWeather(ctx, perms, p.oUB, j, &kopija); err != nil {
		t.Fatalf("prilike: %v", err)
	}
	if kopija.ContractorConfirmedAt == nil || kopija.Temperature == nil || *kopija.Temperature != 2 {
		t.Errorf("kopija nakon povlačenja: potvrda izvođača %v, temperatura %v", kopija.ContractorConfirmedAt, kopija.Temperature)
	}
	upd := *list // obrazac otvoren prije potvrde
	upd.Staff = "nova ekipa"
	if err := p.s.UpdateSheet(ctx, perms, p.oUB, j, &upd); err != nil {
		t.Fatalf("uvjeti: %v", err)
	}
	sh := p.list(t, list.ID)
	if sh.ContractorConfirmedAt == nil || sh.SupervisorConfirmedAt != nil || sh.Staff != "nova ekipa" {
		t.Errorf("list: %+v", sh)
	}
}

// Upis na list koji su obje strane potvrdile trenutak prije ne prolazi, i
// kad je kopija lista u ruci još bez potvrde. Ispravak prijepisa ne mijenja
// upis s potvrđenog lista usluge.
func TestUpisIIspravakNaPotvrdenomListu(t *testing.T) {
	p := novaUpisiProba(t)
	ctx := context.Background()
	nadzor, ovlNadzor := ovlastenik(15, models.RoleContractOfficerA2)
	izvodjac, ovlIzv := osobaUSektoruB(models.RoleServiceLeaderForeman, models.ScopeArea, 15)
	prijepis := *p.uslugaB
	prijepis.ID, prijepis.Reconstruction, prijepis.Title = "", true, "A.02 B, prijepis"
	if err := p.repo.SaveJournal(ctx, &prijepis); err != nil {
		t.Fatal(err)
	}
	list, nalog := p.nalog(t, &prijepis, p.oUB)
	kopija := *list
	for _, u := range []struct {
		u *models.User
		o *models.UserPermissions
	}{{nadzor, ovlNadzor}, {izvodjac, ovlIzv}} {
		if err := p.s.ConfirmSheet(ctx, u.u, u.o, p.oUB, &prijepis, list.ID); err != nil {
			t.Fatal(err)
		}
	}

	e := &models.JournalEntry{Kind: models.EntryKindNote, Text: "napomena nakon potvrde"}
	if _, err := p.s.AddEntry(ctx, nadzor, ovlNadzor, p.oUB, &prijepis, &kopija, e); !errors.Is(err, errUpisNaPotvrden) {
		t.Errorf("upis na list potvrđen u međuvremenu: %v", err)
	}
	upisi, err := p.s.EntriesForSheet(ctx, list.ID)
	if err != nil || len(upisi) != 1 {
		t.Errorf("na potvrđenom listu ima %d upisa, želim samo nalog: %v", len(upisi), err)
	}

	nema := models.JournalSheet{ID: "nepostojeci", JournalID: prijepis.ID, Date: list.Date}
	if _, err := p.s.AddEntry(ctx, nadzor, ovlNadzor, p.oUB, &prijepis, &nema, &models.JournalEntry{Kind: models.EntryKindNote, Text: "napomena"}); err == nil || err.Error() != "list nije pronađen" {
		t.Errorf("upis na list kojeg nema: %v", err)
	}
	if err := p.s.ConfirmSheet(ctx, nadzor, ovlNadzor, p.oUB, &prijepis, nema.ID); err == nil || err.Error() != "list nije pronađen" {
		t.Errorf("potvrda lista kojeg nema: %v", err)
	}

	ispravak := models.JournalEntry{Kind: nalog.Kind, Text: "pokositi nasip i kanal"}
	if err := p.s.IspraviPrijepis(ctx, nadzor, ovlNadzor, p.oUB, &prijepis, nalog.ID, ispravak); err == nil || err.Error() != porukaIspravakPotvrdenog {
		t.Errorf("ispravak upisa s potvrđenog lista: %v", err)
	}
	if e := p.upis(t, nalog.ID); !strings.Contains(e.Text, "pokositi nasip") || e.Text != nalog.Text {
		t.Errorf("upis s potvrđenog lista promijenjen: %q", e.Text)
	}
}
