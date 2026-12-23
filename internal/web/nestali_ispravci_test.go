package web

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"html"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// oznakaIspravka je oznaka verzije u zadano vrijeme
func oznakaIspravka(kad time.Time) string {
	u := uuid.Must(uuid.NewV7())
	ms := uint64(kad.UnixMilli())
	for i := range 6 {
		u[i] = byte(ms >> (40 - 8*i))
	}
	return u.String()
}

// nestaoZapis upisuje verziju kojoj je sat naprijed i ispravak iza nje;
// vraća oznaku ispravka
func nestaoZapis(t *testing.T, baza *sql.DB, entitet, zapis, vidi, pisalo string, naprijed time.Duration) string {
	t.Helper()
	sad := time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC)
	vidljiva, ispravak := oznakaIspravka(time.Now().Add(naprijed)), oznakaIspravka(time.Now().Add(-time.Hour))
	for _, v := range [][]any{{vidljiva, "laptop-b", "", vidi}, {ispravak, "laptop-a", vidljiva, pisalo}} {
		if _, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, payload, created_at, channel)
			VALUES (?, ?, ?, ?, ?, ?, ?, '')`, v[0], entitet, zapis, v[1], v[2], v[3], sad); err != nil {
			t.Fatal(err)
		}
	}
	return ispravak
}

const letvaIspravka = "0199b000-0000-7000-8000-000000000001"

func letvaSNazivom(ime string) string {
	return `{"id":"` + letvaIspravka + `","code":"vrbik","name":"` + ime + `"}`
}

// stranicaBaze je Održavanje baze kakvo vidi globalni administrator
func stranicaBaze(t *testing.T, h *DBMaintHandler) string {
	t.Helper()
	w := httptest.NewRecorder()
	h.ShowMaintenance(w, zahtjevPostavki(http.MethodGet, "/administracija/baza", nil, kaoAdmin))
	return html.UnescapeString(w.Body.String())
}

// Ispravak koji se ne vidi stoji na stranici dok ga administrator ne označi
// pregledanim ili dok zapis ne ispravi ponovno
func TestIspravakKojiSeNeVidiNaStranici(t *testing.T) {
	ps, rec, baza := cvorZaUvoz(t, "laptop-c")
	h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec, peers: ps, dbPath: func() string { return "" }, tmpl: predlozakStranice(t, "baza.html")}
	ruta := samoNaCvoru(zaIspravke, http.HandlerFunc(h.HandleIspravakPregledan))
	const naslov = "Ispravci koji se ne vide"
	if s := stranicaBaze(t, h); strings.Contains(s, naslov) {
		t.Fatal("prazan popis stoji na stranici")
	}
	ispravak := nestaoZapis(t, baza, repository.EntityStations, letvaIspravka, letvaSNazivom("Vrbik"), letvaSNazivom("Vrbik gornja"), time.Hour)
	s := stranicaBaze(t, h)
	for _, dio := range []string{naslov, "<b>Vrbik</b>", "Naziv: Vrbik gornja", "5. 10. 2026. u 10:00", "laptop-a", ispravak, "Označi pregledanim", "program poslije smije trajno obrisati ovaj ispravak.", "Pregledava se na svakom računalu zasebno, a označava ga globalni administrator"} {
		if !strings.Contains(s, dio) {
			t.Errorf("na stranici nema %q", dio)
		}
	}
	w := httptest.NewRecorder()
	h.ShowMaintenance(w, zahtjevPostavki(http.MethodGet, "/administracija/baza", nil, uvjetiZahtjeva{perms: &models.UserPermissions{}, adresa: adresaLokalno, korisnik: adminIvic}))
	if strings.Contains(w.Body.String(), ispravak) {
		t.Error("popis vidi i tko nije globalni administrator")
	}
	oznaci := func(u uvjetiZahtjeva) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		ruta.ServeHTTP(w, zahtjevPostavki(http.MethodPost, "/administracija/baza/ispravak-pregledan", url.Values{"version_id": {ispravak}}, u))
		return w
	}
	for _, x := range uvjetiRacunala(zaIspravke) {
		if x.poruka == "" {
			continue
		}
		if w := oznaci(x.u); w.Code != http.StatusForbidden || strings.TrimSpace(w.Body.String()) != x.poruka {
			t.Errorf("%s: %d %q", x.opis, w.Code, w.Body.String())
		}
	}
	if !strings.Contains(stranicaBaze(t, h), ispravak) {
		t.Fatal("odbijen zahtjev je maknuo ispravak")
	}
	var zapisnik bytes.Buffer
	log.SetOutput(&zapisnik)
	defer log.SetOutput(os.Stderr)
	if _, upit := preusmjerenje(t, oznaci(kaoAdmin)); upit.Get("success") != "Ispravak je označen pregledanim." {
		t.Errorf("odgovor %v", upit)
	}
	if z := zapisnik.String(); !strings.Contains(z, "označio pregledanim ispravak: "+naziviVrstaKnjige[repository.EntityStations]+", 5. 10. 2026. u 10:00") ||
		strings.Contains(z, "Vrbik") || strings.Contains(z, ispravak) {
		t.Errorf("zapisnik o pregledu: %q", z)
	}
	if o := h.opisZaZapisnik(t.Context(), "nema-je"); o != "vrsta zapisa se ne da pročitati" {
		t.Errorf("opis nepoznatog ispravka: %q", o)
	}
	if strings.Contains(stranicaBaze(t, h), naslov) {
		t.Error("pregledan ispravak je ostao na stranici")
	}
	if _, upit := preusmjerenje(t, oznaci(kaoAdmin)); !strings.HasPrefix(upit.Get("error"), "Ispravka više nema na popisu") {
		t.Errorf("drugi put: %v", upit)
	}

	nestaoZapis(t, baza, repository.EntityStations, letvaIspravka, letvaSNazivom("Vrbik"), letvaSNazivom("Vrbik donja"), 2*time.Hour)
	if !strings.Contains(stranicaBaze(t, h), "Vrbik donja") {
		t.Fatal("novi ispravak nije na stranici")
	}
	if _, err := rec.Record(t.Context(), baza, repository.EntityStations, letvaIspravka, json.RawMessage(letvaSNazivom("Vrbik donja"))); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stranicaBaze(t, h), naslov) {
		t.Error("ponovno ispravljen zapis je ostao na popisu")
	}
	if _, err := baza.Exec(`DROP TABLE record_versions`); err != nil {
		t.Fatal(err)
	}
	if _, upit := preusmjerenje(t, oznaci(kaoAdmin)); upit.Get("error") != "Ispravak nije označen pregledanim: "+oznakaNijeUBazi {
		t.Errorf("bez knjige: %v", upit)
	}
	if !strings.Contains(stranicaBaze(t, h), "Popis ispravaka koji se ne vide sada se ne može prikazati: "+popisSeNeCita) {
		t.Error("greška popisa se ne vidi")
	}
}

// Na karticu Sustav i na Stanje razmjene dođe koliko ispravaka čeka pregled.
// Stanje razmjene to kaže samo globalnom administratoru; karticu Sustav samo
// on i ima.
func TestUpozorenjeNaIspravke(t *testing.T) {
	ps, rec, baza := cvorZaUvoz(t, "laptop-c")
	s := &Server{db: baza, recorder: rec, razmjena: func(context.Context) RazmjenaStanje { return RazmjenaStanje{} }}
	h := NewSyncHandler(ps, predlozakStranice(t, "sinkronizacija.html"))
	h.ispravaka = func(ctx context.Context) int { return brojIspravaka(ctx, s.db, s.recorder) }
	const recenica = "Ispravaka koji se ne vide: 1."
	const poveznica = `<a href="/administracija/baza#baz-ispravci">Pregledaj ih u Održavanju baze.</a>`
	provjeri := func(kad string, ima bool) {
		t.Helper()
		for tko, u := range map[string]uvjetiZahtjeva{"administrator": kaoAdmin,
			"drugi": {perms: &models.UserPermissions{}, adresa: adresaLokalno, korisnik: adminIvic}} {
			w := httptest.NewRecorder()
			h.ShowDashboard(w, zahtjevPostavki(http.MethodGet, "/sinkronizacija", nil, u))
			treba := ima && tko == "administrator"
			if s := w.Body.String(); w.Code != http.StatusOK || strings.Contains(s, recenica+" "+poveznica) != treba || strings.Contains(s, "Ispravaka koji se ne vide") != treba {
				t.Errorf("%s, %s: %d, upozorenje treba stajati: %v", kad, tko, w.Code, treba)
			}
		}
		r, _ := s.razmjenaNaslovne(t.Context())
		k := karticaSustava(r, nil, time.Now())
		if stoji := len(k.Redovi) == 2; stoji != ima || stoji && (k.Redovi[1].Glavno != recenica || k.Redovi[1].Sporedno != "Pregledaj ih u Održavanju baze." ||
			k.Redovi[1].URL != "/administracija/baza#baz-ispravci" || !k.Redovi[1].Hitno) {
			t.Errorf("%s: kartica Sustav %+v", kad, k.Redovi)
		}
	}
	provjeri("bez ispravaka", false)
	ispravak := nestaoZapis(t, baza, repository.EntityStations, letvaIspravka, letvaSNazivom("Vrbik"), letvaSNazivom("Vrbik gornja"), time.Hour)
	provjeri("nepregledan", true)
	if err := rec.OznaciPregledanim(t.Context(), ispravak, "Ana Anić"); err != nil {
		t.Fatal(err)
	}
	provjeri("pregledan", false)
	h.ispravaka = nil
	provjeri("bez brojača", false)
	if brojIspravaka(t.Context(), nil, rec) != 0 || brojIspravaka(t.Context(), baza, nil) != 0 {
		t.Error("broj bez baze ili bez knjige")
	}
}

// Greška u zapisniku ne ponavlja što piše u zapisu
func TestZapisnikIspravakaBezVrijednosti(t *testing.T) {
	_, rec, baza := cvorZaUvoz(t, "laptop-c")
	var zapisnik bytes.Buffer
	log.SetOutput(&zapisnik)
	defer log.SetOutput(os.Stderr)
	id := models.IDListaVodocuvara("0199b000-0000-7000-8000-000000000003", time.Date(2026, 10, 5, 0, 0, 0, 0, models.Zagreb))
	for _, tajno := range []string{`{"id":"` + id + `","datum":"091 555 123"}`, `{"id":"` + id + `","broj":"091 555 123"}`, `{"id":"` + id + `","broj":91555.123}`} {
		if _, err := baza.Exec(`DELETE FROM record_versions`); err != nil {
			t.Fatal(err)
		}
		zapisnik.Reset()
		nestaoZapis(t, baza, repository.EntityVodocuvarski, id, tajno, tajno, time.Hour)
		if n := brojIspravaka(t.Context(), baza, rec); n != 0 {
			t.Errorf("broj uz nečitljiv zapis: %d", n)
		}
		if z := zapisnik.String(); !strings.Contains(z, "sadržaj zapisa se ne da pročitati") || strings.Contains(z, "555") {
			t.Errorf("zapisnik uz %s: %q", tajno, z)
		}
	}
	var l models.VodocuvarskiList
	if err := zaZapisnik(json.Unmarshal([]byte(`{"broj":x}`), &l)); err == nil || err.Error() != "sadržaj zapisa se ne da pročitati" {
		t.Errorf("pokvaren zapis: %v", err)
	}
	if err := errors.New("baza je zaključana"); zaZapisnik(err) != err {
		t.Error("obična greška ne smije se skratiti")
	}
}

// Kad je vidljivi zapis više od dana ispred sata, gumba nema, nego uputa
func TestIspravakUzSatDanNaprijed(t *testing.T) {
	_, rec, baza := cvorZaUvoz(t, "laptop-c")
	nestaoZapis(t, baza, repository.EntityStations, letvaIspravka, letvaSNazivom("A"), letvaSNazivom("B"), 30*time.Hour)
	p, err := slozeniPopis(t.Context(), baza, rec, time.Now())
	if err != nil || len(p.Redci) != 1 || !p.Redci[0].SatNaprijed {
		t.Fatalf("%+v, %v", p, err)
	}
	for ponovno, uputa := range map[bool]string{
		false: "prepiši što je pisalo u ispravku, jer ga nakon brisanja ovdje više neće biti, i pokreni Obriši neispravne zapise",
		true:  "Najprije ponovno pokreni program, kako piše gore.",
	} {
		var b bytes.Buffer
		if err := predlozakStranice(t, "baza.html").ExecuteTemplate(&b, "baza.html", DBMaintPageData{CurrentUser: adminIvic, Ispravci: p, PonovnoPokreni: ponovno,
			Permissions: &models.UserPermissions{User: *adminIvic, IsGlobalAdmin: true}}); err != nil {
			t.Fatal(err)
		}
		if s := b.String(); strings.Contains(s, "Označi pregledanim") || !strings.Contains(s, uputa) {
			t.Errorf("uz sat dan naprijed (ponovno pokretanje: %v) treba stajati uputa, a ne gumb", ponovno)
		}
	}
}

// Popis pokazuje samo dopuštena polja; lozinka se nikad ne ispisuje, a za
// vrstu bez dopuštenih polja stoji samo da se podaci razlikuju
func TestRedakIspravkaPokazujeSamoDopusteno(t *testing.T) {
	_, _, baza := cvorZaUvoz(t, "laptop-c")
	imena := imenaOznaka{ctx: t.Context(), db: baza}
	const osoba = "0199b000-0000-7000-8000-000000000002"
	for _, q := range []string{
		`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES ('` + letvaIspravka + `', 'vrbik', 'Vrbik', '2026-01-01', '2026-01-01')`,
		`INSERT INTO users (id, username, password_hash, full_name, org_type, created_at, updated_at) VALUES ('` + osoba + `', 'aanic', 'x', 'Ana Anić', 'HRVATSKE_VODE', '2026-01-01', '2026-01-01')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	const skriveno = "Razlikuju se i podaci koji se ovdje ne pokazuju."
	for _, p := range []struct {
		opis, entitet, vidi, pisalo string
		brisanje, obrisano          bool
		ime                         string
		stoji, pisaloJe             []string
	}{
		{"očitanje", repository.EntityReadings, `{"station_id":"` + letvaIspravka + `","measured_at":"2026-10-05T05:00:00Z","level_cm":120,"temp_c":7.5}`,
			`{"station_id":"` + letvaIspravka + `","measured_at":"2026-10-05T05:00:00Z","level_cm":125}`, false, false,
			"Vrbik, 5. 10. 2026. u 07:00", []string{"Vodostaj (cm): 120", "Temperatura vode (°C): 7,5"}, []string{"Vodostaj (cm): 125", "Temperatura vode (°C): nije upisano"}},
		{"lozinka", repository.EntityUsers, `{"full_name":"Ana Anić","password_hash":"tajna1","is_active":true}`, `{"full_name":"Ana Anić","password_hash":"tajna2"}`, false, false,
			"Ana Anić", []string{"Račun je aktivan: da"}, []string{"Račun je aktivan: ne", skriveno}},
		{"dužnost", repository.EntityDuties, `{"user_id":"` + osoba + `","title":"dežurni","area_id":16}`, `{"user_id":"nema je","title":"dežurni","area_id":16}`, false, false,
			"Ana Anić, dežurni", []string{"Osoba: Ana Anić"}, []string{"Osoba: nije upisano"}},
		{"brisanje", repository.EntityStations, letvaSNazivom("Vrbik"), "", true, false, "Vrbik", []string{"Zapis se vidi."}, []string{"Zapis je bio obrisan."}},
		{"vidljiva obrisana", repository.EntityStations, "", letvaSNazivom("Vrbik"), false, true, "Vrbik",
			[]string{"Zapis je obrisan."}, []string{"Naziv: Vrbik", "Oznaka: vrbik"}},
		{"nepoznata vrsta", "potpisni_kljucevi", `{"kljuc":"tajni1"}`, `{"kljuc":"tajni2"}`, false, false, "", nil, []string{"Razlikuju se podaci koji se ovdje ne pokazuju."}},
		{"dan", repository.EntityMtsPromet, `{"datum":"2026-10-05T00:00:00Z","kolicina":1000000}`, `{"datum":"5.10.","kolicina":2}`, false, false,
			"5. 10. 2026.", []string{"Datum: 5. 10. 2026.", "Količina: 1000000"}, []string{"Datum: 5.10.", "Količina: 2"}},
	} {
		r := redakNestalog(repository.NestaoIspravak{
			Ispravak: ledger.Version{Entity: p.entitet, Payload: []byte(p.pisalo), Archived: p.brisanje},
			Vidljiva: ledger.Version{Entity: p.entitet, Payload: []byte(p.vidi), Archived: p.obrisano}}, imena, time.Now())
		if r.Ime != p.ime || !slices.Equal(r.Vidi, p.stoji) || !slices.Equal(r.Pisalo, p.pisaloJe) {
			t.Errorf("%s: %q\nvidi %q\npisalo %q", p.opis, r.Ime, r.Vidi, r.Pisalo)
		}
	}
	if r := redakNestalog(repository.NestaoIspravak{Ispravak: ledger.Version{Entity: "nova_vrsta"}}, imena, time.Now()); r.Vrsta != "nova_vrsta" {
		t.Errorf("vrsta %q", r.Vrsta)
	}
	if s := obicanTekst(strings.Repeat("č", 300)); len([]rune(s)) != najduljiTekstIspravka+1 {
		t.Errorf("dug tekst ima %d slova", len([]rune(s)))
	}
	if obicanTekst(true) != "true" || obicanTekst([]any{1}) != "" {
		t.Error("vrijednost koja nije tekst")
	}
}

// Nijedno dopušteno polje ne nosi lozinku, PIN, ključ, token ni potpis
func TestPoljaIspravkaBezTajni(t *testing.T) {
	for entitet, polja := range poljaIspravka {
		if naziviVrstaKnjige[entitet] == "" {
			t.Errorf("%s nema naziv", entitet)
		}
		for _, p := range polja {
			for _, tajno := range []string{"password", "hash", "lozinka", "pin", "kljuc", "sol", "token", "potpis", "kod"} {
				if slices.Contains(strings.Split(p.kljuc, "_"), tajno) {
					t.Errorf("%s: polje %s ne smije na popis", entitet, p.kljuc)
				}
			}
		}
	}
}

// Potvrda za svaku vrstu zapisa kaže da ispravak poslije smije biti trajno
// obrisan
func TestPotvrdaPregledaKazeDaSeBrise(t *testing.T) {
	for _, entitet := range []string{repository.EntityStations, repository.EntityAkti, repository.EntityJournalEntries} {
		ps, rec, baza := cvorZaUvoz(t, "laptop-c")
		h := &DBMaintHandler{db: func() *sql.DB { return baza }, rec: rec, peers: ps, dbPath: func() string { return "" }, tmpl: predlozakStranice(t, "baza.html")}
		nestaoZapis(t, baza, entitet, letvaIspravka, letvaSNazivom("Vrbik"), letvaSNazivom("Vrbik gornji"), time.Hour)
		if s := stranicaBaze(t, h); strings.Count(s, "a program poslije smije trajno obrisati ovaj ispravak.") != 1 {
			t.Errorf("%s: u potvrdi ne piše da se ispravak poslije smije obrisati", entitet)
		}
	}
}
