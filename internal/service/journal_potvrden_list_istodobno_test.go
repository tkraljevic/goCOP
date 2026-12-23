package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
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
// Kad se očitanja ne daju pročitati, vodostaji ostaju, a poruka to kaže.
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
	if err != nil || vodostaji.Stanje != VodostajiBezOcitanja {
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
	if err != nil || vodostaji.Stanje != VodostajiOsvjezeni {
		t.Fatalf("s očitanjem: vodostaji %v, %v", vodostaji, err)
	}
	sh := p.list(t, list.ID)
	if sh.WaterLevels != "Primjerica - Primjerovo: 321 cm" || sh.Conditions == "" || kopija.WaterLevels != sh.WaterLevels {
		t.Errorf("s očitanjem: vodostaji %q, uvjeti %q, kopija %q", sh.WaterLevels, sh.Conditions, kopija.WaterLevels)
	}

	// očitanja se ne daju pročitati: vodostaji ostaju, a ne kaže se da ih nema
	if _, err := p.baza.ExecContext(ctx, "ALTER TABLE readings RENAME TO readings_drugdje"); err != nil {
		t.Fatal(err)
	}
	vodostaji, err = p.s.RefreshWeather(ctx, perms, p.oUB, j, &kopija)
	if err != nil || vodostaji.Stanje != VodostajiNeCitaju {
		t.Fatalf("bez čitanja: vodostaji %v, %v", vodostaji, err)
	}
	if sh := p.list(t, list.ID); sh.WaterLevels != "Primjerica - Primjerovo: 321 cm" {
		t.Errorf("bez čitanja: vodostaji %q", sh.WaterLevels)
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

// Trideset listova uprava potvrdi u isto vrijeme, dok za područje nema
// ovlaštenika, pa nadzor čita imenik iz baze. Baza ima jednu vezu, kao kad
// sve slobodne veze drže potvrde koje čekaju upis. Sve potvrde prolaze:
// imenik se čita prije nego što potvrda uzme vezu za upis.
func TestIstodobnePotvrdeUprave(t *testing.T) {
	p := novaUpisiProba(t)
	ctx, odustani := context.WithTimeout(context.Background(), 10*time.Second)
	defer odustani()
	p.s.SetImaOvlastenika(func(int, string) (bool, error) {
		var n int
		err := p.baza.QueryRowContext(ctx, `SELECT COUNT(*) FROM journal_sheets`).Scan(&n)
		return false, err
	})
	u, perms := ovlastenik(15, models.RoleContractOfficerA2)
	var listovi []string
	for i := range 30 {
		sh, err := p.s.NewSheet(ctx, u, perms, p.oUB, p.uslugaB, p.pocetak.AddDate(0, 0, i), "")
		if err != nil {
			t.Fatal(err)
		}
		listovi = append(listovi, sh.ID)
	}
	rukovoditelj, ovlRuk := osobaUSektoruB(models.RoleAreaLeader, models.ScopeArea, 15)
	p.baza.SetMaxOpenConns(1)
	var wg sync.WaitGroup
	greske := make([]error, len(listovi))
	for i, id := range listovi {
		wg.Go(func() { greske[i] = p.s.ConfirmSheet(ctx, rukovoditelj, ovlRuk, p.oUB, p.uslugaB, id) })
	}
	wg.Wait()
	for i, err := range greske {
		if err != nil {
			t.Errorf("list %d: %v", i, err)
		} else if p.list(t, listovi[i]).SupervisorConfirmedAt == nil {
			t.Errorf("list %d: potvrda nadzora nije upisana", i)
		}
	}
}

// potvrdiDrugomVezom glumi drugi program koji piše u bazu: druga veza uzme
// pravo pisanja (BEGIN IMMEDIATE), upiše obje potvrde lista id i drži bazu
// dok spremanje ne počne čekati (spremanjeCeka). Vraća kad veza drži bazu;
// kanal javlja kraj, i grešku kad spremanje nije počelo čekati.
func (p *upisiProba) potvrdiDrugomVezom(t *testing.T, id string) <-chan error {
	t.Helper()
	ctx := context.Background()
	veza, err := p.baza.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := veza.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		t.Fatal(err)
	}
	sad := time.Now().UTC()
	if _, err := veza.ExecContext(ctx, `UPDATE journal_sheets SET contractor_confirmed_by = 'Iva Izvođačić', contractor_confirmed_at = ?,
		supervisor_confirmed_by = 'Nina Nadzorić', supervisor_confirmed_at = ? WHERE id = ?`, sad, sad, id); err != nil {
		t.Fatal(err)
	}
	gotovo := make(chan error, 1)
	go func() {
		defer veza.Close()
		ceka := p.spremanjeCeka()
		_, err := veza.ExecContext(ctx, `COMMIT`)
		if err == nil && !ceka {
			err = errors.New("spremanje nije počelo čekati drugu vezu")
		}
		gotovo <- err
	}()
	return gotovo
}

// spremanjeCeka čeka dok uz vezu koja drži bazu ne bude zauzeta još jedna,
// u dva pogleda zaredom: tada spremanje drži vezu i čeka pravo pisanja.
// Kratko čitanje prije transakcije ne traje tako dugo. Javlja false kad se
// to ne vidi za 4 s, prije nego što spremanju istekne čekanje baze (5 s).
func (p *upisiProba) spremanjeCeka() bool {
	rok := time.Now().Add(4 * time.Second)
	zaredom := 0
	for time.Now().Before(rok) {
		if p.baza.Stats().InUse >= 2 {
			zaredom++
		} else {
			zaredom = 0
		}
		if zaredom == 2 {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// Obrazac lista otvoren je prije potvrde, a drugi program potvrdi list s
// obje strane i drži bazu dok se obrazac sprema. Spremanje pričeka i odbije
// izmjenu, potvrde ostaju, a ponovni pokušaj odbije se isto.
func TestIzmjenaListaDokGaDrugaVezaPotvrdi(t *testing.T) {
	p := novaUpisiProba(t)
	ctx := context.Background()
	list, _ := p.nalog(t, p.uslugaB, p.oUB)
	_, perms := sektorski("B")
	upd := *p.list(t, list.ID)
	upd.Staff = "nova ekipa"

	gotovo := p.potvrdiDrugomVezom(t, list.ID)
	if err := p.s.UpdateSheet(ctx, perms, p.oUB, p.uslugaB, &upd); err == nil || err.Error() != porukaPotvrdenList {
		t.Errorf("izmjena dok druga veza potvrđuje: %v", err)
	}
	if err := <-gotovo; err != nil {
		t.Fatal(err)
	}
	if err := p.s.UpdateSheet(ctx, perms, p.oUB, p.uslugaB, &upd); err == nil || err.Error() != porukaPotvrdenList {
		t.Errorf("ponovni pokušaj izmjene: %v", err)
	}
	if sh := p.list(t, list.ID); !sh.IsConfirmed() || sh.Staff == "nova ekipa" {
		t.Errorf("list: potvrđen %v, osoblje %q", sh.IsConfirmed(), sh.Staff)
	}
}

// Napomena nadzora iz akta stiže dok drugi program potvrđuje list tog dana
// i drži bazu. Na potvrđeni list ne ide; upiše se točno jednom, na novi
// list istog dana. Ponovna napomena ide na taj novi list, bez trećeg lista.
// Akt i osobe su izmišljeni.
func TestNapomenaIzAktaDokDrugaVezaPotvrdi(t *testing.T) {
	p := novaUpisiProba(t)
	ctx := context.Background()
	list, _ := p.nalog(t, p.uslugaB, p.oUB)
	dan := pocetakDana(list.Date.In(models.Zagreb))
	akt := &models.Akt{OvjerioID: uuid.NewString(), Ovjerio: "Nina Nadzorić"}

	gotovo := p.potvrdiDrugomVezom(t, list.ID)
	if err := p.s.NapomenaNadzoraIzAkta(ctx, p.uslugaB, dan, akt, "redovna obrana"); err != nil {
		t.Fatalf("napomena dok druga veza potvrđuje: %v", err)
	}
	if err := <-gotovo; err != nil {
		t.Fatal(err)
	}
	if err := p.s.NapomenaNadzoraIzAkta(ctx, p.uslugaB, dan, akt, "izvanredna obrana"); err != nil {
		t.Fatalf("ponovna napomena: %v", err)
	}

	listovi, err := p.repo.ListSheets(ctx, p.uslugaB.ID)
	if err != nil || len(listovi) != 2 {
		t.Fatalf("listova %d, želim stari i jedan novi: %v", len(listovi), err)
	}
	napomene := map[string][]string{}
	for _, sh := range listovi {
		upisi, err := p.s.EntriesForSheet(ctx, sh.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range upisi {
			if strings.HasPrefix(e.Text, "Obrana od poplava: ") {
				napomene[sh.ID] = append(napomene[sh.ID], e.Text)
			}
		}
	}
	if len(napomene[list.ID]) != 0 {
		t.Errorf("na potvrđenom listu su napomene %v", napomene[list.ID])
	}
	for id, n := range napomene {
		if id != list.ID && strings.Join(n, "|") != "Obrana od poplava: redovna obrana|Obrana od poplava: izvanredna obrana" {
			t.Errorf("na novom listu napomene %v, želim svaku točno jednom", n)
		}
	}
}

// Na naslovnici su dvije letve, a očitanja jedne se ne daju pročitati.
// Novi list i dalje dobije vodostaj druge letve, kao i prije. Osvježavanje
// ne mijenja ništa i kaže da se vodostaji sad ne daju pročitati, jer bi
// nepotpuni vodostaji obrisali onaj koji se ne čita, a u dnevnik programa
// zapiše šifru letve koja se ne čita. Letve i očitanja su
// izmišljeni.
func TestVodostajiKadSeJednaLetvaNeCita(t *testing.T) {
	p := novaUpisiProba(t)
	ctx := context.Background()
	rec := ledger.New(p.baza, "test")
	stanice := repository.NewStationRepository(p.baza, rec)
	ocitanja := repository.NewReadingRepository(p.baza, rec)
	p.s = NewJournalService(p.repo, stanice, ocitanja)
	novaSporaPrognoza(t, p.s)
	citljiva := &models.Station{ID: uuid.New(), Code: "PRIMJER", Name: "Primjerovo"}
	necitljiva := &models.Station{ID: uuid.New(), Code: "DRUGA", Name: "Drugovo"}
	for _, st := range []*models.Station{citljiva, necitljiva} {
		if err := stanice.CreateStation(ctx, st); err != nil {
			t.Fatal(err)
		}
	}
	razina := 321
	if err := ocitanja.Create(ctx, &models.Reading{ID: uuid.New(), StationID: citljiva.ID.String(), MeasuredAt: p.pocetak.Add(7 * time.Hour), LevelCm: &razina}); err != nil {
		t.Fatal(err)
	}
	// očitanje s pokvarenim vremenom: ne da se pročitati
	if _, err := p.baza.ExecContext(ctx, `INSERT INTO readings (id, station_id, measured_at, level_cm, created_at, updated_at) VALUES (?, ?, ?, 99, ?, ?)`,
		uuid.NewString(), necitljiva.ID.String(), p.pocetak.UTC().Format("2006-01-02")+" 08:00:00 pokvareno", time.Now().UTC(), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	j := p.dnevnikSKoordinatama()
	j.Gauges = "DRUGA,PRIMJER"
	if _, _, err := p.s.vodostajiDana(ctx, j, p.pocetak); err == nil {
		t.Fatal("proba: očitanja druge letve se daju pročitati")
	}

	list, _ := p.nalog(t, j, p.oUB)
	if sh := p.list(t, list.ID); sh.WaterLevels != "Primjerovo: 321 cm" {
		t.Errorf("novi list: vodostaji %q", sh.WaterLevels)
	}
	_, perms := sektorski("B")
	upd := *p.list(t, list.ID)
	upd.WaterLevels = "Drugovo: 140 cm, Primjerovo: 300 cm"
	if err := p.s.UpdateSheet(ctx, perms, p.oUB, j, &upd); err != nil {
		t.Fatal(err)
	}
	kopija := models.JournalSheet{ID: list.ID}
	var zapis bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapis)
	t.Cleanup(func() { log.SetOutput(stari) })
	stanje, err := p.s.RefreshWeather(ctx, perms, p.oUB, j, &kopija)
	log.SetOutput(stari)
	if err != nil || stanje.Stanje != VodostajiNeCitaju {
		t.Fatalf("osvježavanje: %v, %v", stanje, err)
	}
	if z := zapis.String(); !strings.Contains(z, "letve DRUGA se ne da pročitati") || strings.Contains(z, "PRIMJER") {
		t.Errorf("zapis u dnevniku programa: %q; želim šifru letve koja se ne čita", z)
	}
	if sh := p.list(t, list.ID); sh.WaterLevels != upd.WaterLevels {
		t.Errorf("osvježavanje promijenilo vodostaje: %q", sh.WaterLevels)
	}
}
