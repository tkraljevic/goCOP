package web

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/service"
)

// greskaIzBaze prepoznaje standardne greške baze preko errors.Is, bez oslanjanja
// na tekst. Istekao rok nije greška baze: razmjena ga javi i kad drugo računalo ne
// odgovara. Poruka uz zahvat i tada ostaje bez sirovog teksta.
func TestGreskaIzBazePrekoErrorsIs(t *testing.T) {
	if greskaIzBaze(nil) {
		t.Error("nil nije greška baze")
	}
	for _, err := range []error{
		fmt.Errorf("omot: %w", sql.ErrConnDone),
		fmt.Errorf("omot: %w", sql.ErrTxDone),
		errors.New("database is locked"),
	} {
		if !greskaIzBaze(err) {
			t.Errorf("%v nije prepoznat kao greška baze", err)
		}
	}
	if greskaIzBaze(errors.New("u skladištu stoji 0 kom")) {
		t.Error("poslovna poruka prepoznata je kao greška baze")
	}
	for _, err := range []error{fmt.Errorf("čvor: %w", context.DeadlineExceeded), fmt.Errorf("čvor: %w", context.Canceled)} {
		if greskaIzBaze(err) {
			t.Errorf("%v nije greška baze", err)
		}
		if p := porukaBaze("sredstva", "Zahvat nije upisan", "Pokušaj ponovno.", err); strings.Contains(p, "context") || !strings.HasPrefix(p, "Zahvat nije upisan.") {
			t.Errorf("poruka uz %v: %q", err, p)
		}
	}
}

// provjeriPorukuBezBaze provjerava da poruka korisniku nema sirovog teksta
// baze, ima najviše tri kratke rečenice s uputom i da je puni razlog u
// dnevniku programa.
func provjeriPorukuBezBaze(t *testing.T, naziv, tijelo, ocekivano, dnevnik, razlogUDnevniku string) {
	t.Helper()
	if !strings.Contains(tijelo, ocekivano) || !strings.Contains(tijelo, "dnevniku programa") {
		t.Errorf("%s: poruka nema %q i uputu na dnevnik: %q", naziv, ocekivano, tijelo)
	}
	for _, zabranjeno := range []string{"sql:", "SQLITE_", "SQL logic error", "constraint failed", "database is locked", "database is closed", "no such table"} {
		if strings.Contains(tijelo, zabranjeno) {
			t.Errorf("%s: poruka korisniku sadrži sirov tekst baze %q: %q", naziv, zabranjeno, tijelo)
		}
	}
	if !strings.Contains(dnevnik, razlogUDnevniku) {
		t.Errorf("%s: dnevnik programa nema puni razlog %q: %q", naziv, razlogUDnevniku, dnevnik)
	}
}

// Zahvati (upis zahvata, zaprimanje, otpis manjka, knjiga prometa, potvrda i
// izvoz knjige prometa) ne smiju pokazati sirov tekst baze korisniku; puni
// razlog ide u dnevnik programa, a poslovne greške i dalje se prikazuju.
func TestZahvatiBezTekstaBaze(t *testing.T) {
	// 1. Upis zahvata: kvar na upisu u bazu (okidač -> *sqlite.Error) čuva
	// obrazac i prikazuje kratku poruku, bez sirovog teksta baze.
	t.Run("upis zahvata kvar baze", func(t *testing.T) {
		o := novaOkolinaSredstava(t)
		dnevnik := hvatajDnevnik(t)
		// Poslovna greška (premalo na zalihi) ostaje čitljiva poruka korisniku
		wPosl := o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/skladista/"+o.sk.ID+"/promet", url.Values{
			"vrsta": {models.PrometOtpis}, "sredstvo": {"lopata"}, "kolicina": {"999"},
		})
		if wPosl.Code != http.StatusOK || !strings.Contains(wPosl.Body.String(), "stoji 12 kom") {
			t.Fatalf("poslovna greška nije prikazana: %d %s", wPosl.Code, wPosl.Body.String())
		}
		if _, err := o.baza.Exec(`CREATE TRIGGER kvar_prometa BEFORE INSERT ON mts_promet BEGIN SELECT RAISE(ABORT, 'database is locked'); END`); err != nil {
			t.Fatal(err)
		}
		w := o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/skladista/"+o.sk.ID+"/promet", url.Values{
			"vrsta": {models.PrometPrimka}, "sredstvo": {"lopata"}, "kolicina": {"5"},
		})
		if w.Code != http.StatusOK {
			t.Fatalf("očekivan povratak na obrazac (200), dobiveno %d %s", w.Code, w.Body.String())
		}
		provjeriPorukuBezBaze(t, "upis zahvata", w.Body.String(), "Zahvat nije upisan. Pokušaj ponovno.", dnevnik.String(), "database is locked")
	})

	// 2. Zaprimanje i otpis manjka pošiljke na putu: kvar na upisu u bazu
	t.Run("zaprimanje i otpis manjka kvar baze", func(t *testing.T) {
		o := novaOkolinaSredstava(t)
		drugo := &models.Skladiste{Sektor: "B", AreaID: 34, Naziv: "Skladište Koprivno", Aktivno: true}
		if err := o.svc.SpremiSkladiste(context.Background(), upravaSredstava(), drugo); err != nil {
			t.Fatal(err)
		}
		redci, err := o.svc.Provedi(context.Background(), o.osoba, upravaSredstava(), service.Zahvat{
			Vrsta: models.PrometPrijenos, SkladisteID: o.sk.ID, NaSkladisteID: drugo.ID, VrstaID: "lopata", Kolicina: 4,
		})
		if err != nil {
			t.Fatal(err)
		}
		veza := redci[0].VezaID
		if _, err := o.baza.Exec(`CREATE TRIGGER kvar_dolaska BEFORE INSERT ON mts_promet BEGIN SELECT RAISE(ABORT, 'database is locked'); END`); err != nil {
			t.Fatal(err)
		}
		dnevnik := hvatajDnevnik(t)
		wZap := o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/na-putu/"+veza, url.Values{"kolicina": {"2"}})
		if wZap.Code != http.StatusOK {
			t.Fatalf("zaprimanje: status %d %s", wZap.Code, wZap.Body.String())
		}
		provjeriPorukuBezBaze(t, "zaprimanje", wZap.Body.String(), "Pošiljka nije zaprimljena. Pokušaj ponovno.", dnevnik.String(), "database is locked")

		dnevnik.Reset()
		wManj := o.zovi(t, upravaSredstava(), http.MethodPost, "/sredstva/na-putu/"+veza+"/manjak", url.Values{"razlog": {"oštećeno"}})
		if wManj.Code != http.StatusOK {
			t.Fatalf("otpis manjka: status %d %s", wManj.Code, wManj.Body.String())
		}
		provjeriPorukuBezBaze(t, "otpis manjka", wManj.Body.String(), "Manjak nije otpisan. Pokušaj ponovno.", dnevnik.String(), "database is locked")
	})

	// 3. Zatvorena baza na svim putovima zahvata (upis, obrazac, knjiga,
	// pošiljka, potvrda PDF/Excel, izvoz knjige prometa)
	t.Run("zatvorena baza na putovima zahvata", func(t *testing.T) {
		o := novaOkolinaSredstava(t)
		if err := o.baza.Close(); err != nil {
			t.Fatal(err)
		}
		dnevnik := hvatajDnevnik(t)
		slucajevi := []struct {
			naziv, metoda, putanja, ocekivano string
			forma                             url.Values
		}{
			{"upis zahvata bez baze", http.MethodPost, "/sredstva/skladista/" + o.sk.ID + "/promet", "Zahvat nije upisan. Pokušaj ponovno.",
				url.Values{"vrsta": {models.PrometPrimka}, "sredstvo": {"lopata"}, "kolicina": {"5"}}},
			{"obrazac zahvata bez baze", http.MethodGet, "/sredstva/skladista/" + o.sk.ID + "/promet/novo", "Skladište sada se ne da pročitati. Osvježi stranicu.", nil},
			{"knjiga prometa bez baze", http.MethodGet, "/sredstva/promet", "Knjiga prometa sada se ne da pročitati. Osvježi stranicu.", nil},
			{"pošiljka bez baze", http.MethodGet, "/sredstva/na-putu/neka-veza", "Pošiljka sada se ne da pročitati. Osvježi stranicu.", nil},
			{"potvrda zahvata bez baze", http.MethodGet, "/sredstva/promet/neka-veza/potvrda.xlsx", "Potvrda zahvata sada se ne da izraditi. Pokušaj ponovno.", nil},
			{"izvoz knjige prometa bez baze", http.MethodGet, "/sredstva/promet.xlsx", "Knjiga prometa sada se ne da izvesti. Pokušaj ponovno.", nil},
		}
		for _, sl := range slucajevi {
			dnevnik.Reset()
			w := o.zovi(t, upravaSredstava(), sl.metoda, sl.putanja, sl.forma)
			if w.Code != http.StatusInternalServerError {
				t.Errorf("%s: status %d, očekivan 500 (%s)", sl.naziv, w.Code, w.Body.String())
			}
			provjeriPorukuBezBaze(t, sl.naziv, w.Body.String(), sl.ocekivano, dnevnik.String(), "sql: database is closed")
		}
	})
}

// Izvoz registara (CSV sektora, područja, firmi, županija, općina, naselja i
// Excel popisa dionica) kod greške baze ne smije ispisati sirov tekst baze;
// puni razlog ide u dnevnik programa.
func TestIzvozRegistaraBezTekstaBaze(t *testing.T) {
	t.Run("CSV izvozi registara", func(t *testing.T) {
		e := novoCSVOkruzenje(t)
		if err := e.baza.Close(); err != nil {
			t.Fatal(err)
		}
		dnevnik := hvatajDnevnik(t)
		slucajevi := []struct {
			naziv, ocekivano string
			izvoz            http.HandlerFunc
		}{
			{"sektori", "Popis sektora sada se ne da izvesti. Pokušaj ponovno.", e.oh.ExportSectorsCSV},
			{"područja", "Popis branjenih područja sada se ne da izvesti. Pokušaj ponovno.", e.oh.ExportAreasCSV},
			{"firme", "Popis licenciranih firmi sada se ne da izvesti. Pokušaj ponovno.", e.oh.ExportContractorsCSV},
			{"županije", "Popis županija sada se ne da izvesti. Pokušaj ponovno.", e.th.ExportCountiesCSV},
			{"općine", "Popis gradova i općina sada se ne da izvesti. Pokušaj ponovno.", e.th.ExportMunicipalitiesCSV},
			{"naselja", "Popis naselja sada se ne da izvesti. Pokušaj ponovno.", e.th.ExportSettlementsCSV},
		}
		for _, sl := range slucajevi {
			dnevnik.Reset()
			w := httptest.NewRecorder()
			sl.izvoz(w, httptest.NewRequest(http.MethodGet, "/izvoz.csv", nil))
			if w.Code != http.StatusInternalServerError || strings.Contains(w.Header().Get("Content-Type"), "csv") {
				t.Errorf("%s: status %d, vrsta %q", sl.naziv, w.Code, w.Header().Get("Content-Type"))
			}
			provjeriPorukuBezBaze(t, sl.naziv, w.Body.String(), sl.ocekivano, dnevnik.String(), "sql: database is closed")
		}
	})

	t.Run("Excel popis dionica", func(t *testing.T) {
		o := novaOkolinaDionica(t)
		if err := o.exec(`ALTER TABLE sections RENAME TO nema_sections`); err != nil {
			t.Fatal(err)
		}
		dnevnik := hvatajDnevnik(t)
		w := o.zovi(o.h.IzvoziPopisDionica, o.markOvl, dohvati("/sections/dionice.xlsx"), nil)
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("očekivan status 500, dobiveno %d %s", w.Code, w.Body.String())
		}
		provjeriPorukuBezBaze(t, "popis dionica", w.Body.String(), "Popis dionica sada se ne da izvesti. Pokušaj ponovno.", dnevnik.String(), "no such table")
	})
}
