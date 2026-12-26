package web

import (
	"archive/zip"
	"bytes"
	"context"
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/obracun"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/xlsxw"
)

func tekstIzXLSX(t *testing.T, podaci []byte) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(podaci), int64(len(podaci)))
	if err != nil {
		t.Fatalf("čitanje xlsx zipa: %v", err)
	}
	var sve strings.Builder
	for _, f := range zr.File {
		if !strings.HasSuffix(f.Name, ".xml") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		sve.Write(b)
	}
	return sve.String()
}

// Kad je koeficijent za redovno radno vrijeme na terenu promijenjen u
// postavkama (npr. na 0,35), napomena ispod tablice u Excelu obračuna mora
// pisati taj koeficijent po hrvatski, a ne ugrađenih 0,2.
func TestIzvoziObracunPiseStvarniKoeficijent(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "obracun.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('F', 'Sektor F', 'VGO Primjerovo', 'COP Primjerovo')`); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	journalRepo := repository.NewJournalRepository(baza, rec)
	journals := service.NewJournalService(journalRepo, nil, nil)
	obrRepo := repository.NewObracunRepository(baza, rec)
	ctx := context.Background()
	if err := obrRepo.Osiguraj(ctx); err != nil {
		t.Fatal(err)
	}
	obrSvc := service.NewObracunService(obrRepo)

	u := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	admin := &models.UserPermissions{IsGlobalAdmin: true, User: *u}
	poc := time.Date(2026, 3, 2, 0, 0, 0, 0, models.Zagreb)
	kraj := time.Date(2026, 3, 10, 0, 0, 0, 0, models.Zagreb)
	j := &models.Journal{
		Kind:         models.JournalKindDefense,
		CentarSektor: "F",
		CentarNaziv:  "COP Primjerovo",
		Title:        "Dnevnik COP F",
		Year:         2026,
		StartedAt:    &poc,
		EndedAt:      &kraj,
	}
	if err := journalRepo.SaveJournal(ctx, j); err != nil {
		t.Fatal(err)
	}
	potvrdeno := time.Date(2026, 3, 2, 13, 0, 0, 0, models.Zagreb)
	d := &models.Dezurstvo{
		JournalID:   j.ID,
		UserID:      u.ID.String(),
		UserName:    u.FullName,
		Od:          time.Date(2026, 3, 2, 8, 0, 0, 0, models.Zagreb),
		Do:          time.Date(2026, 3, 2, 12, 0, 0, 0, models.Zagreb),
		Opis:        "Obilazak nasipa",
		Mjesto:      models.MjestoTeren,
		Potvrdio:    "Ana Anić",
		PotvrdenoAt: &potvrdeno,
	}
	if err := journalRepo.SaveDezurstvo(ctx, d); err != nil {
		t.Fatal(err)
	}
	koef, err := obrSvc.Koeficijenti(ctx)
	if err != nil {
		t.Fatal(err)
	}
	koef[obracun.Teren][obracun.RRV] = 0.35
	if err := obrSvc.SpremiKoeficijente(ctx, koef); err != nil {
		t.Fatal(err)
	}

	jh := &JournalsHandler{
		journals: journals,
		users:    users,
		obracun:  func() *service.ObracunService { return obrSvc },
	}
	req := httptest.NewRequest(http.MethodGet, "/dnevnici/"+j.ID+"/obracun.xlsx?od=2026-03-02&do=2026-03-02", nil)
	req.SetPathValue("id", j.ID)
	req = req.WithContext(context.WithValue(context.WithValue(req.Context(), contextKeyUser, u), contextKeyPerms, admin))
	w := httptest.NewRecorder()
	jh.IzvoziObracun(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, tijelo: %s", w.Code, w.Body.String())
	}
	tekst := tekstIzXLSX(t, w.Body.Bytes())
	if !strings.Contains(tekst, "koeficijentom 0,35.") {
		t.Errorf("Excel obračuna ne sadrži stvarni koeficijent „koeficijentom 0,35.”")
	}
	if strings.Contains(tekst, "koeficijentom 0,2.") {
		t.Errorf("Excel obračuna i dalje piše ugrađeni „koeficijentom 0,2.”")
	}
}

// U Excelu potvrde o robi (8 stupaca) moraju stajati sva tri potpisa
// (skladištar, druga strana i naložio), a ostale tablice koje zovu
// potpisiLista moraju zadržati isti raspored stupaca.
func TestPotpisiListaPotvrdaORobiIOstali(t *testing.T) {
	dan := time.Date(2026, 4, 10, 9, 0, 0, 0, models.Zagreb)
	p := &potvrdaZahvata{
		redci: []models.Promet{{
			VezaID:     "12345678-aaaa-bbbb-cccc-1234567890ab",
			Vrsta:      models.PrometIzdano,
			Datum:      dan,
			CreatedAt:  dan,
			VrstaID:    "vrece",
			VrstaNaziv: "Vreće za pijesak",
			Jedinica:   "kom",
			Kolicina:   -100,
			UserName:   "Ivo Skladištar",
			Preuzeo:    "Pero Primatelj",
			Nalozio:    "Ana Nalogodavac",
		}},
		z: ZaglavljeIzvoza{Organizacija: "Hrvatske vode", Mjesto: "Primjerovo", Datum: dan},
	}
	knjiga := KnjigaPotvrde(p)
	var b bytes.Buffer
	if err := knjiga.Zapisi(&b); err != nil {
		t.Fatal(err)
	}
	tekst := tekstIzXLSX(t, b.Bytes())
	for _, zeli := range []string{"Ivo Skladištar", "Pero Primatelj", "Ana Nalogodavac", "naložio"} {
		if !strings.Contains(tekst, zeli) {
			t.Errorf("Excel potvrde o robi nema %q", zeli)
		}
	}
	redImenaPotvrde := knjiga.Listovi[0].Redci[len(knjiga.Listovi[0].Redci)-1]
	if redImenaPotvrde[0].Tekst != "Ivo Skladištar" || redImenaPotvrde[3].Tekst != "Pero Primatelj" || redImenaPotvrde[6].Tekst != "Ana Nalogodavac" {
		t.Errorf("potpisnici potvrde u krivim stupcima: [0]=%q [3]=%q [6]=%q", redImenaPotvrde[0].Tekst, redImenaPotvrde[3].Tekst, redImenaPotvrde[6].Tekst)
	}

	// Ostale tablice: isti stupci kao dosad
	slucajevi := []struct {
		ime     string
		stupaca int
		imena   []string
		stupci  []int
	}{
		{"inventura 10/3", 10, []string{"A", "B", "C"}, []int{0, 3, 6}},
		{"obračun 25/2", 25, []string{"A", "B"}, []int{0, 12}},
		{"iors 14/2", 14, []string{"A", "B"}, []int{0, 7}},
		{"dnevnik 8/2", 8, []string{"A", "B"}, []int{0, 4}},
		{"izvješće 10/1", 10, []string{"A"}, []int{0}},
	}
	for _, s := range slucajevi {
		k := &xlsxw.Knjiga{}
		l := k.NoviList("Test")
		var potp []PotpisnikIzvoza
		for _, ime := range s.imena {
			potp = append(potp, PotpisnikIzvoza{Funkcija: "f-" + ime, Ime: ime})
		}
		potpisiLista(l, ZaglavljeIzvoza{Mjesto: "Primjerovo", Datum: dan}, s.stupaca, potp)
		redImena := l.Redci[len(l.Redci)-1]
		for i, c := range s.stupci {
			if redImena[c].Tekst != s.imena[i] {
				t.Errorf("%s: stupac %d = %q, očekivano %q", s.ime, c, redImena[c].Tekst, s.imena[i])
			}
		}
	}
}

// Bez potpisnika ispisuju se samo mjesto i datum; u uskoj tablici višak
// potpisnika prelazi u novi red, a u tablici od jednog stupca potpis stane bez
// preljeva preko ruba.
func TestPotpisiListaPraznoPrelomIUskaTablica(t *testing.T) {
	dan := time.Date(2026, 4, 10, 9, 0, 0, 0, models.Zagreb)
	z := ZaglavljeIzvoza{Mjesto: "Primjerovo", Datum: dan}

	t.Run("bez potpisnika", func(t *testing.T) {
		k := &xlsxw.Knjiga{}
		l := k.NoviList("Prazno")
		potpisiLista(l, z, 6, nil)
		if len(l.Redci) != 2 {
			t.Fatalf("očekivana 2 retka (razmak i mjesto/datum), dobiveno %d", len(l.Redci))
		}
		if l.Redci[1][0].Tekst != "Primjerovo, 10.04.2026." {
			t.Errorf("mjesto i datum: %q", l.Redci[1][0].Tekst)
		}
	})

	t.Run("prelom u drugi red", func(t *testing.T) {
		k := &xlsxw.Knjiga{}
		l := k.NoviList("Prelom")
		potp := []PotpisnikIzvoza{
			{Funkcija: "Prvi", Ime: "Ana Anić"},
			{Funkcija: "Drugi", Ime: "Ivo Ivić"},
			{Funkcija: "Treći", Ime: "Pero Perić"},
		}
		potpisiLista(l, z, 5, potp)
		// Prva dva potpisnika u prvom redu potpisa, treći u drugom redu ispod
		prviRedImena := l.Redci[6]
		drugiRedImena := l.Redci[len(l.Redci)-1]
		if prviRedImena[0].Tekst != "Ana Anić" || prviRedImena[3].Tekst != "Ivo Ivić" {
			t.Errorf("prvi red potpisa: [0]=%q [3]=%q", prviRedImena[0].Tekst, prviRedImena[3].Tekst)
		}
		if drugiRedImena[0].Tekst != "Pero Perić" {
			t.Errorf("drugi red potpisa: [0]=%q", drugiRedImena[0].Tekst)
		}
	})

	t.Run("tablica od jednog stupca", func(t *testing.T) {
		k := &xlsxw.Knjiga{}
		l := k.NoviList("Uska")
		potpisiLista(l, z, 1, []PotpisnikIzvoza{{Funkcija: "Voditelj", Ime: "Maja Majić"}})
		redImena := l.Redci[len(l.Redci)-1]
		if len(redImena) != 1 || redImena[0].Tekst != "Maja Majić" {
			t.Errorf("uska tablica: %+v", redImena)
		}
	})
}

// Bez registra organizacije obračun nema nazive područja, ali se složi.
func TestNaziviPodrucjaBezRegistra(t *testing.T) {
	if nazivi := (&JournalsHandler{}).naziviPodrucja("P"); nazivi == nil || len(nazivi) != 0 {
		t.Errorf("nazivi: %v", nazivi)
	}
}

// Kad se blagdani, radno vrijeme ili koeficijenti ne daju pročitati iz baze,
// ni stranica ni Excel ne smiju tiho izračunati sa zadanim vrijednostima,
// nego moraju javiti što se nije dalo pročitati i da treba pokušati ponovno.
// Kad tablice uredno postoje, a prazne su, zadane vrijednosti vrijede bez greške.
func TestObracunIIzvozJavljajuGreskuCitanjaPostavki(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "obracun_err.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	if _, err := baza.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('F', 'Sektor F', 'VGO Primjerovo', 'COP Primjerovo')`); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "test")
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	journalRepo := repository.NewJournalRepository(baza, rec)
	journals := service.NewJournalService(journalRepo, nil, nil)
	obrRepo := repository.NewObracunRepository(baza, rec)
	obrSvc := service.NewObracunService(obrRepo)
	ctx := context.Background()

	u := &models.User{ID: uuid.New(), FullName: "Marko Markić"}
	admin := &models.UserPermissions{IsGlobalAdmin: true, User: *u}
	poc := time.Date(2026, 3, 2, 0, 0, 0, 0, models.Zagreb)
	kraj := time.Date(2026, 3, 10, 0, 0, 0, 0, models.Zagreb)
	j := &models.Journal{
		Kind:         models.JournalKindDefense,
		CentarSektor: "F",
		CentarNaziv:  "COP Primjerovo",
		Title:        "Dnevnik COP F",
		Year:         2026,
		StartedAt:    &poc,
		EndedAt:      &kraj,
	}
	if err := journalRepo.SaveJournal(ctx, j); err != nil {
		t.Fatal(err)
	}
	potvrdeno := time.Date(2026, 3, 2, 13, 0, 0, 0, models.Zagreb)
	if err := journalRepo.SaveDezurstvo(ctx, &models.Dezurstvo{
		JournalID:   j.ID,
		UserID:      u.ID.String(),
		UserName:    u.FullName,
		Od:          time.Date(2026, 3, 2, 8, 0, 0, 0, models.Zagreb),
		Do:          time.Date(2026, 3, 2, 12, 0, 0, 0, models.Zagreb),
		Opis:        "Dežurstvo u centru",
		Mjesto:      models.MjestoUred,
		Potvrdio:    "Ana Anić",
		PotvrdenoAt: &potvrdeno,
	}); err != nil {
		t.Fatal(err)
	}

	jh := &JournalsHandler{
		journals:    journals,
		users:       users,
		obracun:     func() *service.ObracunService { return obrSvc },
		tmplObracun: template.Must(template.New("dnevnik_obracun.html").Parse("OBRACUN_OK")),
		tmplIORS:    template.Must(template.New("dnevnik_iors.html").Parse("IORS_OK")),
	}
	pozovi := func(fn func(http.ResponseWriter, *http.Request), put string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, put, nil)
		req.SetPathValue("id", j.ID)
		req.SetPathValue("user", u.ID.String())
		req = req.WithContext(context.WithValue(context.WithValue(req.Context(), contextKeyUser, u), contextKeyPerms, admin))
		w := httptest.NewRecorder()
		fn(w, req)
		return w
	}

	// prazne tablice (nitko nije mijenjao) uredno rade sa zadanim vrijednostima
	for _, tab := range []string{"blagdani", "obracun_postavke", "koeficijenti"} {
		if _, err := baza.Exec(`DELETE FROM ` + tab); err != nil {
			t.Fatal(err)
		}
	}
	if w := pozovi(jh.ShowObracun, "/dnevnici/"+j.ID+"/obracun"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "OBRACUN_OK") {
		t.Fatalf("prazne tablice ShowObracun: %d %s", w.Code, w.Body.String())
	}
	if w := pozovi(jh.ShowIORS, "/dnevnici/"+j.ID+"/iors/"+u.ID.String()); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "IORS_OK") {
		t.Fatalf("prazne tablice ShowIORS: %d %s", w.Code, w.Body.String())
	}
	if w := pozovi(jh.IzvoziObracun, "/dnevnici/"+j.ID+"/obracun.xlsx"); w.Code != http.StatusOK {
		t.Fatalf("prazne tablice IzvoziObracun: %d %s", w.Code, w.Body.String())
	}
	if w := pozovi(jh.IzvoziIORS, "/dnevnici/"+j.ID+"/iors/"+u.ID.String()+".xlsx"); w.Code != http.StatusOK {
		t.Fatalf("prazne tablice IzvoziIORS: %d %s", w.Code, w.Body.String())
	}

	// kad se svaka od tablica ne da pročitati, i stranice i Excel javljaju grešku
	rute := []struct {
		ime string
		fn  func(http.ResponseWriter, *http.Request)
		put string
	}{
		{"ShowObracun", jh.ShowObracun, "/dnevnici/" + j.ID + "/obracun"},
		{"ShowIORS", jh.ShowIORS, "/dnevnici/" + j.ID + "/iors/" + u.ID.String()},
		{"IzvoziObracun", jh.IzvoziObracun, "/dnevnici/" + j.ID + "/obracun.xlsx"},
		{"IzvoziIORS", jh.IzvoziIORS, "/dnevnici/" + j.ID + "/iors/" + u.ID.String() + ".xlsx"},
	}
	for _, sl := range []struct {
		tablica string
		rijec   string
	}{
		{"blagdani", "blagdani"},
		{"obracun_postavke", "radno vrijeme"},
		{"koeficijenti", "koeficijenti"},
	} {
		if _, err := baza.Exec(`ALTER TABLE ` + sl.tablica + ` RENAME TO ` + sl.tablica + `_sakriveno`); err != nil {
			t.Fatal(err)
		}
		for _, ruta := range rute {
			w := pozovi(ruta.fn, ruta.put)
			tijelo := w.Body.String()
			if w.Code != http.StatusInternalServerError {
				t.Errorf("%s bez tablice %s: status=%d, očekivano 500", ruta.ime, sl.tablica, w.Code)
			}
			if !strings.Contains(tijelo, sl.rijec) || !strings.Contains(tijelo, "pokušaj ponovno") {
				t.Errorf("%s bez tablice %s: poruka mora navesti %q i „pokušaj ponovno”, dobiveno: %q", ruta.ime, sl.tablica, sl.rijec, tijelo)
			}
		}
		if _, err := baza.Exec(`ALTER TABLE ` + sl.tablica + `_sakriveno RENAME TO ` + sl.tablica); err != nil {
			t.Fatal(err)
		}
	}
}
