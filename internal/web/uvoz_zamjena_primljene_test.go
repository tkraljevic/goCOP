package web

import (
	"bytes"
	"database/sql"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/arhiva"
	"gocop/internal/db"
	"gocop/internal/models"
)

// primljenaArhiva priprema arhivu primatelja s paketom letve primjerovo koji
// nosi 20 satnih očitanja izvora izvor, pa vraća put arhive, korijen stabla
// i otvorenu bazu arhive.
func primljenaArhiva(t *testing.T, izvor string) (arhPut, koren string, arhDB *sql.DB) {
	t.Helper()
	dirIzd, dirPrim := t.TempDir(), t.TempDir()
	korenIzd := filepath.Join(dirIzd, "stablo")
	arhIzd := filepath.Join(dirIzd, "izd.db")
	var redci []arhiva.Redak
	for i := range 20 {
		redci = append(redci, arhiva.Redak{Vrijeme: time.Date(2026, 2, 1, i, 0, 0, 0, time.UTC), Vrijednost: float64(100 + i)})
	}
	if _, err := arhiva.Upisi(korenIzd, "sutla", "primjerovo", izvor, "vodostaj", "satni", redci); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Izgradi(korenIzd, arhIzd, "primjerovo", nil); err != nil {
		t.Fatal(err)
	}
	dbIzd, err := sql.Open("sqlite", arhIzd)
	if err != nil {
		t.Fatal(err)
	}
	defer dbIzd.Close()
	var buf bytes.Buffer
	if _, err := arhiva.Izvezi(dbIzd, "primjerovo", 1, "izdavac", &buf); err != nil {
		t.Fatal(err)
	}
	paket, err := arhiva.Procitaj(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	paket.Manifest.Nastalo = paket.Manifest.Nastalo.Add(-time.Minute)

	arhPut = filepath.Join(dirPrim, "arhiva.db")
	koren = filepath.Join(dirPrim, "stablo")
	arhDB, err = sql.Open("sqlite", arhiva.AdresaZaPisanje(arhPut))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { arhDB.Close() })
	if err := arhiva.PripremiPraznu(arhDB); err != nil {
		t.Fatal(err)
	}
	if err := arhiva.Ugradi(arhDB, arhPut, paket); err != nil {
		t.Fatal(err)
	}
	return arhPut, koren, arhDB
}

// brojOcitanjaVode vraća broj očitanja letve i izvora u arhivi.
func brojOcitanjaVode(t *testing.T, db *sql.DB, letva, izvor string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM ocitanja o JOIN nizovi n ON n.id = o.niz WHERE n.letva = ? AND n.izvor = ?`, letva, izvor).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Na računalu koje je letvu primilo paketom: dopuna preko zastarjele lokalne
// datoteke u UpisiUvoz ne smije vratiti arhivu unatrag, a izričita zamjena
// (nacin=zamijeni) i dalje prolazi kroz Server.IzgradiLetvuUzZamjenu.
func TestUpisUvozaStitiPrimljenuLetvuIDopustaIzricituZamjenu(t *testing.T) {
	arhPut, koren, arhDB := primljenaArhiva(t, "cop")
	// Zastarjela lokalna datoteka sa samo prvih 5 sati.
	var stari []arhiva.Redak
	for i := range 5 {
		stari = append(stari, arhiva.Redak{Vrijeme: time.Date(2026, 2, 1, i, 0, 0, 0, time.UTC), Vrijednost: float64(100 + i)})
	}
	if _, err := arhiva.Upisi(koren, "sutla", "primjerovo", "cop", "vodostaj", "satni", stari); err != nil {
		t.Fatal(err)
	}
	srv := &Server{podaciDir: koren, arhivaPut: arhPut}
	t.Cleanup(func() { srv.zamijeniArhivu(nil) })

	h := NewUvozHandler(func() string { return arhPut }, func() string { return koren }, srv.IzgradiLetvu, predlozakVrata(t))
	h.SetIzgradiUzZamjenu(srv.IzgradiLetvuUzZamjenu)
	u := &models.User{ID: uuid.New(), FullName: "Probni"}
	perms := &models.UserPermissions{IsGlobalAdmin: true}

	posalji := func(csv string) string {
		t.Helper()
		var tijelo bytes.Buffer
		mw := multipart.NewWriter(&tijelo)
		fw, err := mw.CreateFormFile("datoteka", "primjerovo_cop_vodostaj_satni.csv")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write([]byte(csv)); err != nil {
			t.Fatal(err)
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/administracija/uvoz-niza/pregled", &tijelo)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		w := httptest.NewRecorder()
		h.PregledUvoza(w, zahtjevSKorisnikom(r, u, perms))
		m := regexp.MustCompile(`name="id" value="([^"]+)"`).FindStringSubmatch(w.Body.String())
		if m == nil {
			t.Fatalf("pregled nema id:\n%s", w.Body.String())
		}
		return m[1]
	}

	csvNovi := "vrijeme_utc;vodostaj_cm\n2026-02-01 05:00:00;105\n2026-02-01 06:00:00;106\n"
	// 1. Dopuna (zadano): u stablu ostaje samo 7 sati od 20 iz paketa -> odbija se.
	id := posalji(csvNovi)
	w := odgovor(h.UpisiUvoz, obicniObrazac("/administracija/uvoz-niza/upisi", "id="+id+"&nacin=dopuni"), u, perms)
	p := posaoSaStranice(t, h.poslovi, w.Body.String(), u)
	if !strings.Contains(p.Greska(), "primljenog paketa") {
		t.Fatalf("dopuna nad starim datotekama morala je javiti grešku paketa, dobiveno: %q", p.Greska())
	}
	if n := brojOcitanjaVode(t, arhDB, "primjerovo", "cop"); n != 20 {
		t.Errorf("arhiva nakon odbijene dopune ima %d očitanja, očekivano 20", n)
	}

	// 2. Izričita zamjena (nacin=zamijeni): prolazi i zamjenjuje niz s 2 sata.
	id = posalji(csvNovi)
	w = odgovor(h.UpisiUvoz, obicniObrazac("/administracija/uvoz-niza/upisi", "id="+id+"&nacin=zamijeni"), u, perms)
	p = posaoSaStranice(t, h.poslovi, w.Body.String(), u)
	if p.Greska() != "" {
		t.Fatalf("izričita zamjena pala: %s", p.Greska())
	}
	if n := brojOcitanjaVode(t, arhDB, "primjerovo", "cop"); n != 2 {
		t.Errorf("arhiva nakon izričite zamjene ima %d očitanja, očekivano 2", n)
	}
}

// Posebni izvor (PEGELONLINE) uz primljenu letvu: dopuna sa starom lokalnom
// datotekom ne vraća arhivu unatrag, a izričita zamjena ostaje moguća.
func TestPosebniIzvorStitiPrimljenuLetvuIDopustaZamjenu(t *testing.T) {
	arhPut, koren, arhDB := primljenaArhiva(t, "pegelonline")
	var stari []arhiva.Redak
	for i := range 5 {
		stari = append(stari, arhiva.Redak{Vrijeme: time.Date(2026, 2, 1, i, 0, 0, 0, time.UTC), Vrijednost: float64(100 + i)})
	}
	if _, err := arhiva.Upisi(koren, "sutla", "primjerovo", "pegelonline", "vodostaj", "satni", stari); err != nil {
		t.Fatal(err)
	}
	srv := &Server{podaciDir: koren, arhivaPut: arhPut}
	t.Cleanup(func() { srv.zamijeniArhivu(nil) })

	h := NewUvozHandler(func() string { return arhPut }, func() string { return koren }, srv.IzgradiLetvu, predlozakVrata(t))
	h.SetIzgradiUzZamjenu(srv.IzgradiLetvuUzZamjenu)
	u := &models.User{ID: uuid.New(), FullName: "Probni"}
	perms := &models.UserPermissions{IsGlobalAdmin: true}

	pokreni := func(nacin string) string {
		t.Helper()
		var tijelo bytes.Buffer
		mw := multipart.NewWriter(&tijelo)
		for polje, v := range map[string]string{"format": "pegelonline", "letva": "primjerovo"} {
			if err := mw.WriteField(polje, v); err != nil {
				t.Fatal(err)
			}
		}
		fw, err := mw.CreateFormFile("datoteke", "izvoz.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write([]byte(`[{"timestamp":"2026-02-01T05:00:00Z","value":250},{"timestamp":"2026-02-01T06:00:00Z","value":260}]`)); err != nil {
			t.Fatal(err)
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/administracija/uvoz-izvora/pregled", &tijelo)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		w := httptest.NewRecorder()
		h.PregledIzvora(w, zahtjevSKorisnikom(r, u, perms))
		m := regexp.MustCompile(`name="id" value="([^"]+)"`).FindStringSubmatch(w.Body.String())
		if m == nil {
			t.Fatalf("pregled nema id:\n%s", w.Body.String())
		}
		forma := url.Values{"id": {m[1]}, "nacin": {nacin}}
		r = httptest.NewRequest("POST", "/administracija/uvoz-izvora/upisi", strings.NewReader(forma.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w = httptest.NewRecorder()
		h.UpisiIzvor(w, zahtjevSKorisnikom(r, u, perms))
		p := posaoSaStranice(t, h.poslovi, w.Body.String(), u)
		return p.Greska()
	}

	if g := pokreni("dopuni"); !strings.Contains(g, "primljenog paketa") {
		t.Fatalf("dopuna posebnog izvora morala je javiti grešku paketa, dobiveno: %q", g)
	}
	if n := brojOcitanjaVode(t, arhDB, "primjerovo", "pegelonline"); n != 20 {
		t.Errorf("arhiva nakon odbijene dopune ima %d očitanja, očekivano 20", n)
	}

	if g := pokreni("zamijeni"); g != "" {
		t.Fatalf("izričita zamjena posebnog izvora pala: %s", g)
	}
	if n := brojOcitanjaVode(t, arhDB, "primjerovo", "pegelonline"); n != 2 {
		t.Errorf("arhiva nakon izričite zamjene ima %d očitanja, očekivano 2", n)
	}
}

// Ručno ulaganje iz programa (UloziOcitanja) za primljenu letvu sa starijim
// lokalnim datotekama javlja GreskaGubitka na stranici posla, čuva arhivu i
// ne označava očitanja u operativnoj bazi kao uložena.
func TestUloziOcitanjaPrikazujeGreskuGubitka(t *testing.T) {
	arhPut, koren, arhDB := primljenaArhiva(t, "cop")
	var stari []arhiva.Redak
	for i := range 5 {
		stari = append(stari, arhiva.Redak{Vrijeme: time.Date(2026, 2, 1, i, 0, 0, 0, time.UTC), Vrijednost: float64(100 + i)})
	}
	if _, err := arhiva.Upisi(koren, "sutla", "primjerovo", "cop", "vodostaj", "satni", stari); err != nil {
		t.Fatal(err)
	}
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "operativna.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	stID, rdID := uuid.New().String(), uuid.New().String()
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES (?, 'primjerovo', 'Primjerovo', '2026-01-01', '2026-01-01')`, stID); err != nil {
		t.Fatal(err)
	}
	kad := time.Date(2026, 2, 5, 10, 0, 0, 0, time.UTC)
	if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, quality, source, origin, created_at, updated_at)
		VALUES (?, ?, ?, 180, ?, ?, 'vodostaji.voda.hr', ?, ?)`,
		rdID, stID, kad, models.QualityMeasured, models.ReadingSourceImport, kad, kad); err != nil {
		t.Fatal(err)
	}
	srv := &Server{podaciDir: koren, arhivaPut: arhPut}
	t.Cleanup(func() { srv.zamijeniArhivu(nil) })

	h := NewUvozHandler(func() string { return arhPut }, func() string { return koren }, srv.IzgradiLetvu, predlozakVrata(t))
	h.SetIzgradiUzZamjenu(srv.IzgradiLetvuUzZamjenu)
	h.SetOcitanja(func() *sql.DB { return baza }, func() string { return "cvor-primjer" })
	u := &models.User{ID: uuid.New(), FullName: "Probni"}
	perms := &models.UserPermissions{IsGlobalAdmin: true}

	forma := url.Values{"ul_letva": {"primjerovo"}, "ul_od": {"2026-02-05"}, "ul_do": {"2026-02-05"}}
	w := odgovor(h.UloziOcitanja, obicniObrazac("/administracija/uvoz-niza/ulozi", forma.Encode()), u, perms)
	p := posaoSaStranice(t, h.poslovi, w.Body.String(), u)
	if !strings.Contains(p.Greska(), "primljenog paketa") {
		t.Fatalf("posao ulaganja morao je javiti grešku paketa, dobiveno: %q", p.Greska())
	}
	if n := brojOcitanjaVode(t, arhDB, "primjerovo", "cop"); n != 20 {
		t.Errorf("arhiva nakon odbijenog ulaganja ima %d očitanja, očekivano 20", n)
	}
	var izdanje string
	if err := baza.QueryRow(`SELECT izdanje FROM readings WHERE id = ?`, rdID).Scan(&izdanje); err != nil {
		t.Fatal(err)
	}
	if izdanje != "" {
		t.Errorf("očitanje u operativnoj bazi dobilo je izdanje %q", izdanje)
	}
}
