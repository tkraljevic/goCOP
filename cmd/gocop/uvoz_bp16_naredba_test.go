package main

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/importer/bp16"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/repository"
	"gocop/internal/sadrzaj"
	"gocop/internal/service"
	"gocop/internal/weather"
)

// zbirkeBP16 je izmišljen izvoz za sve četiri naredbe uvoza
func zbirkeBP16() map[string]string {
	return map[string]string{
		"directus_users":                `[{"id":"u-1","first_name":"Pero","last_name":"Primjerić","email":"pero@izvodjac.example"}]`,
		"vode":                          `[{"id":1,"voda":"Kanal Primjer","vrsta":"kanal","red":"II.","stavka":"1.1.","program_radova":"A.02."}]`,
		"crpne_stanice":                 `[]`,
		"ustave":                        `[]`,
		"vodostaji_na_crpnim_stanicama": `[]`,
		"vodostaji_na_ustavama":         `[]`,
		"vodomjerna_letva":              `[{"id":8,"naziv":"Dunav - Mohacs (HU)"}]`,
		"ostali_vodostaji":              `[{"id":1,"vodomjer":8,"datum":"2025-09-04","vrijeme":"07:00:00","vodostaj":310,"napomena":null,"date_created":null}]`,
		"vrijeme_za_list":               `[{"datum":"2025-05-10","vrijeme":"07:00:00","vrijeme_opisno":"Sunčano","vodostaji_opisno":""}]`,
		"evidencije_obilaska": `[{"id_obilasci":1,"status":"arhivirano","dodijeljeno":"u-1","user_created":"u-1","datum":"2025-05-10",
			"opis_aktivnosti":"Obilazak kanala","napomena":"Bez oštećenja"}]`,
		"obavijesti_sa_terena": `[{"id":1,"status":"objavljeno","date_created":"2025-05-10T08:00:00Z","user_created":"u-1","vodocuvarsko_podrucje":"KARAŠICA SEKTOR",
			"vrsta_dokumenta":"PRIJAVA","naslov":"Odron","opis":"Odron pokosa"}]`,
		"a02_stavke":            `[{"id_stavke":5,"voda":1}]`,
		"a02_evidencija_radova": `[{"id":1,"datum":"2025-05-10","naziv_vode":5,"upis":"Košnja kanala","user_created":"u-1"}]`,
		"a03_stavke":            `[]`,
		"a03_evidencija_radova": `[]`,
	}
}

func mapaBP16(t *testing.T, zbirke map[string]string) string {
	t.Helper()
	mapa := t.TempDir()
	for ime, sadrzaj := range zbirke {
		if err := os.WriteFile(filepath.Join(mapa, ime+".json"), []byte(sadrzaj), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return mapa
}

// ovisnostiBP16 su baza s područjem 16 i ovisnosti uvoza nad njom
func ovisnostiBP16(t *testing.T) (ovisnostiUvozaBP16, *bytes.Buffer) {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "uvoz.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'Sektor B', 'VGO', 'COP')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (16, 'B', 'Područje 16', 'VGI')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	spremiste, err := sadrzaj.Otvori(filepath.Join(t.TempDir(), "sadrzaj.db"))
	if err != nil {
		t.Fatal(err)
	}
	prijasnje := repository.Spremiste()
	repository.SetSpremiste(spremiste)
	t.Cleanup(func() {
		repository.SetSpremiste(prijasnje)
		if err := spremiste.Zatvori(); err != nil {
			t.Error(err)
		}
	})
	rec := ledger.New(baza, "cvor-proba")
	korisnici := repository.NewUserRepository(baza, rec)
	ispis := &bytes.Buffer{}
	return ovisnostiUvozaBP16{
		baza: baza, knjiga: rec, cvor: &peers.Node{ID: "cvor-proba"},
		dnevnici: repository.NewJournalRepository(baza, rec), odrzavanje: repository.NewMaintenanceRepository(baza, rec),
		organizacija: repository.NewOrgRepository(baza, rec), ocitanja: repository.NewReadingRepository(baza, rec),
		postaje: repository.NewStationRepository(baza, rec), objekti: repository.NewStructureRepository(baza, rec),
		korisnici: korisnici, djelatnici: service.NewUserService(korisnici, service.NewAuthService(korisnici, repository.NewSessionRepository(baza)), service.NewSSEBroker()),
		vode: repository.NewWatercourseRepository(baza, rec), ispis: ispis,
	}, ispis
}

// dodajVodocuvara otvara račun sa zaduženjem u području; 0 = bez zaduženja
func dodajVodocuvara(t *testing.T, o ovisnostiUvozaBP16, racun, ime string, podrucje int) {
	t.Helper()
	var duznost *models.Duty
	if podrucje > 0 {
		sektor := "B"
		duznost = &models.Duty{Title: "Vodočuvar", Role: models.RoleWaterGuard, ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &podrucje, IsPrimary: true, IsActive: true}
	}
	u := &models.User{Username: racun, PasswordHash: "x", FullName: ime, IsActive: true, OrgType: models.OrgHrvatskeVode}
	if err := o.korisnici.CreateUser(u, duznost); err != nil {
		t.Fatal(err)
	}
}

func redakaBP16(t *testing.T, o ovisnostiUvozaBP16, tablica string) int {
	t.Helper()
	var n int
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM ` + tablica).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// obrisiSveBP16 briše sve zapise entiteta (ime je i ime tablice), s verzijom
// brisanja u knjizi, i redak u ostalim tablicama
func obrisiSveBP16(t *testing.T, o ovisnostiUvozaBP16, entitet string, ostale ...string) {
	t.Helper()
	rows, err := o.baza.Query(`SELECT id FROM ` + entitet)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var oznake []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		oznake = append(oznake, id)
	}
	if err := rows.Err(); err != nil || len(oznake) == 0 {
		t.Fatalf("%s: %d zapisa, %v", entitet, len(oznake), err)
	}
	for _, id := range oznake {
		if _, err := o.knjiga.ArchiveIn(context.Background(), o.baza, "", entitet, id, map[string]string{"id": id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tablica := range append(ostale, entitet) {
		if _, err := o.baza.Exec(`DELETE FROM ` + tablica); err != nil {
			t.Fatal(err)
		}
	}
}

// Svaka naredba bez -upisi ispiše PREGLED i ništa ne upiše, a s -upisi
// ispiše UPISANO i upiše. Prije je uvoz vodostaja u oba slučaja pisao isto.
// Ono što se zatim u goCOP-u obriše ponovljena naredba ne vraća.
func TestNaredbeUvozaBP16(t *testing.T) {
	for _, n := range []struct {
		ime, tablica string
		z            zastavice
		uIspisu      []string
		obrisi       []string // entitet, pa tablice koje idu s njim
	}{
		{"vodostaji", "readings", zastavice{zastaviceBP16: zastaviceBP16{importBP16: true}}, []string{"Dunav - Mohacs (HU)", "Mohács (HU) [mohacs], NOVA", "310 do 310 cm"}, []string{"readings"}},
		{"obilasci", "vodocuvarski_zadaci", zastavice{zastaviceBP16: zastaviceBP16{importBP16Obilasci: true}}, []string{"Pero Primjerić", "BP 16", "10. 5. 2025."}, []string{"vodocuvarski_listovi", "vodocuvarski_zadaci"}},
		{"prijave", "prijave", zastavice{zastaviceBP16: zastaviceBP16{importBP16Prijave: true}}, []string{"Pero Primjerić", "BP 16", "10. 5. 2025."}, []string{"prijave"}},
		{"dnevnici", "journal_entries", zastavice{zastaviceBP16: zastaviceBP16{importBP16Journals: true}}, []string{"1 dnevnika", "1 upisa", "Nova lokacija: A.02 Kanal Primjer"}, []string{"journals", "journal_entries", "journal_sheets"}},
	} {
		t.Run(n.ime, func(t *testing.T) {
			dnevnikTesta(t)
			o, ispis := ovisnostiBP16(t)
			dodajVodocuvara(t, o, "pprimjeric", "Pero Primjerić", 16)
			n.z.bp16Dir = mapaBP16(t, zbirkeBP16())
			if kod := uveziBP16(context.Background(), n.z, o); kod != 0 || !strings.HasPrefix(ispis.String(), "PREGLED, ništa nije upisano. ") || redakaBP16(t, o, n.tablica) != 0 {
				t.Fatalf("pregled: kod %d, %d redaka\n%s", kod, redakaBP16(t, o, n.tablica), ispis)
			}
			for _, s := range n.uIspisu {
				if !strings.Contains(ispis.String(), s) {
					t.Errorf("u pregledu nema %q:\n%s", s, ispis)
				}
			}
			ispis.Reset()
			n.z.csvWrite = true
			if kod := uveziBP16(context.Background(), n.z, o); kod != 0 || !strings.HasPrefix(ispis.String(), "UPISANO. ") || redakaBP16(t, o, n.tablica) == 0 {
				t.Fatalf("upis: kod %d, %d redaka\n%s", kod, redakaBP16(t, o, n.tablica), ispis)
			}
			obrisiSveBP16(t, o, n.obrisi[0], n.obrisi[1:]...)
			ispis.Reset()
			if kod := uveziBP16(context.Background(), n.z, o); kod != 0 || !strings.Contains(ispis.String(), "obrisano u goCOP-u 1") || redakaBP16(t, o, n.tablica) != 0 {
				t.Fatalf("poslije brisanja: kod %d, %d redaka\n%s", kod, redakaBP16(t, o, n.tablica), ispis)
			}
		})
	}
}

// Naredba koja ne uspije vraća 1 i kaže što treba popraviti; prekinut upis
// kaže i da se naredba smije ponoviti.
func TestNaredbaUvozaBP16Greske(t *testing.T) {
	o, ispis := ovisnostiBP16(t)
	bezZbirke := zbirkeBP16()
	delete(bezZbirke, "ustave")
	for _, s := range []struct {
		z      zastavice
		poruke []string
	}{
		{zastavice{csvWrite: true, zastaviceBP16: zastaviceBP16{importBP16: true, bp16Dir: mapaBP16(t, bezZbirke)}},
			[]string{"Uvoz iz BP16 nije dovršen: nema datoteke ", "ustave.json", "ponovi istu naredbu"}},
		{zastavice{zastaviceBP16: zastaviceBP16{importBP16: true, directusEnv: filepath.Join(t.TempDir(), "nema.env")}},
			[]string{"Uvoz iz BP16 nije pokrenut: ", "nema.env"}},
	} {
		zapisnik := dnevnikTesta(t)
		if kod := uveziBP16(context.Background(), s.z, o); kod != 1 || ispis.Len() != 0 {
			t.Errorf("kod %d, ispis %s", kod, ispis)
		}
		for _, p := range s.poruke {
			if !strings.Contains(zapisnik.String(), p) {
				t.Errorf("nema %q:\n%s", p, zapisnik.String())
			}
		}
	}
	// ključ za Directus traži se u korisnikovoj mapi kad put nije zadan
	t.Setenv("HOME", t.TempDir())
	zapisnik := dnevnikTesta(t)
	if kod := uveziBP16(context.Background(), zastavice{zastaviceBP16: zastaviceBP16{importBP16: true}}, o); kod != 1 || !strings.Contains(zapisnik.String(), filepath.Join(".config", "gocop", "directus.env")) {
		t.Errorf("bez ključa: kod %d\n%s", kod, zapisnik.String())
	}
	t.Setenv("HOME", "")
	if kod := uveziBP16(context.Background(), zastavice{zastaviceBP16: zastaviceBP16{importBP16: true}}, o); kod != 1 {
		t.Errorf("bez korisnikove mape: kod %d", kod)
	}
	// baza koja se ne da čitati
	dnevnikTesta(t)
	o.baza.Close()
	if kod := uveziBP16(context.Background(), zastavice{zastaviceBP16: zastaviceBP16{importBP16Journals: true, bp16Dir: mapaBP16(t, zbirkeBP16())}}, o); kod != 1 {
		t.Errorf("zatvorena baza: kod %d", kod)
	}
}

// Kad fotografije ili zbirke s vremenom dana u mapi nema, ili vodostaj nema
// letvu, upis ne kreće, a uz zastavicu ide bez njih.
func TestNaredbaUvozaBP16BezDatoteka(t *testing.T) {
	bezVremena, uzSliku, bezLetve := zbirkeBP16(), zbirkeBP16(), zbirkeBP16()
	bezLetve["ustave"] = `[{"id":1,"naziv":"Ustava Primjer","status":"published"}]`
	bezLetve["vodostaji_na_ustavama"] = `[{"id":1,"ustava":1,"datum":"2025-09-04","vrijeme":"07:00:00","vodostaj_uzvodni":150,"vodostaj_nizvodni":null,"zapornica":"z"}]`
	delete(bezVremena, "vrijeme_za_list")
	uzSliku["evidencije_obilaska"] = strings.Replace(uzSliku["evidencije_obilaska"], `"id_obilasci":1`, `"id_obilasci":1,"foto_1":"nema-slike"`, 1)
	uzSliku["obavijesti_sa_terena"] = strings.Replace(uzSliku["obavijesti_sa_terena"], `"id":1`, `"id":1,"slika_1":"nema-slike"`, 1)
	for _, n := range []struct {
		ime, tablica, zastavica string
		zbirke                  map[string]string
		z                       zastaviceBP16
		dopusti                 func(*zastaviceBP16)
	}{
		{"obilasci", "vodocuvarski_zadaci", "-bp16-bez-fotografija", uzSliku, zastaviceBP16{importBP16Obilasci: true}, func(z *zastaviceBP16) { z.bezFotografija = true }},
		{"prijave", "prijave", "-bp16-bez-fotografija", uzSliku, zastaviceBP16{importBP16Prijave: true}, func(z *zastaviceBP16) { z.bezFotografija = true }},
		{"obilasci bez vremena", "vodocuvarski_zadaci", "-bp16-bez-vremena", bezVremena, zastaviceBP16{importBP16Obilasci: true}, func(z *zastaviceBP16) { z.bezVremena = true }},
		{"dnevnici bez vremena", "journal_entries", "-bp16-bez-vremena", bezVremena, zastaviceBP16{importBP16Journals: true}, func(z *zastaviceBP16) { z.bezVremena = true }},
		{"vodostaji bez letve", "readings", "-bp16-bez-letve", bezLetve, zastaviceBP16{importBP16: true, bp16Objekti: true}, func(z *zastaviceBP16) { z.bezLetve = true }},
	} {
		t.Run(n.ime, func(t *testing.T) {
			zapisnik := dnevnikTesta(t)
			o, ispis := ovisnostiBP16(t)
			dodajVodocuvara(t, o, "pprimjeric", "Pero Primjerić", 16)
			n.z.bp16Dir = mapaBP16(t, n.zbirke)
			if kod := uveziBP16(context.Background(), zastavice{csvWrite: true, zastaviceBP16: n.z}, o); kod != 1 || redakaBP16(t, o, n.tablica) != 0 || !strings.Contains(zapisnik.String(), n.zastavica) {
				t.Fatalf("kod %d, %d redaka\n%s", kod, redakaBP16(t, o, n.tablica), zapisnik.String())
			}
			n.dopusti(&n.z)
			if kod := uveziBP16(context.Background(), zastavice{csvWrite: true, zastaviceBP16: n.z}, o); kod != 0 || redakaBP16(t, o, n.tablica) == 0 || !strings.HasPrefix(ispis.String(), "UPISANO. ") {
				t.Fatalf("uz zastavicu: kod %d, %d redaka\n%s%s", kod, redakaBP16(t, o, n.tablica), ispis, zapisnik.String())
			}
		})
	}
	// Directus se ne provjerava unaprijed
	if datoteka, provjera := datotekeBP16(bp16.HTTPSource{}); datoteka == nil || provjera != nil {
		t.Error("dohvat iz Directusa ne smije imati provjeru unaprijed")
	}
}

// Vrijeme dana kojeg u BP16 nema dolazi iz arhive, po koordinatama branjenog
// područja. Kad arhiva ne odgovori, list se upiše, a izvješće ga nabroji.
func TestNaredbaUvozaBP16VrijemeIzArhive(t *testing.T) {
	bezDana := zbirkeBP16()
	bezDana["vrijeme_za_list"] = `[{"datum":"2025-05-09","vrijeme":"07:00:00","vrijeme_opisno":"Kiša","vodostaji_opisno":""}]`
	for _, s := range []struct {
		ime, odgovor, prilike, ispis string
	}{
		{"odgovara", `{"hourly":{"time":["2025-05-10T12:00"],"temperature_2m":[18]}}`, "18°C · Open-Meteo, naknadno", "0 iz evidencije, 1 iz arhive\n"},
		{"ne odgovara", `{"reason":"preopterećeno"}`, "", "List bez vremena, ponovljeni uvoz ga ne dopunjava: Pero Primjerić, 10. 5. 2025.\n"},
	} {
		t.Run(s.ime, func(t *testing.T) {
			var upit string
			arhiva := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				upit = r.URL.Query().Get("latitude") + " " + r.URL.Query().Get("start_date")
				fmt.Fprint(w, s.odgovor)
			}))
			defer arhiva.Close()
			zapisnik := dnevnikTesta(t)
			o, ispis := ovisnostiBP16(t)
			o.arhiva = weather.Client{Archive: arhiva.URL}
			dodajVodocuvara(t, o, "pprimjeric", "Pero Primjerić", 16)
			if _, err := o.baza.Exec(`UPDATE areas SET latitude = 45.5, longitude = 18.5 WHERE id = 16`); err != nil {
				t.Fatal(err)
			}
			z := zastavice{csvWrite: true, zastaviceBP16: zastaviceBP16{importBP16Obilasci: true, bp16Dir: mapaBP16(t, bezDana)}}
			if kod := uveziBP16(context.Background(), z, o); kod != 0 || upit != "45.5000 2025-05-10" || !strings.Contains(ispis.String(), s.ispis) {
				t.Fatalf("kod %d, upit %q\n%s", kod, upit, ispis)
			}
			var prilike string
			if err := o.baza.QueryRow(`SELECT prilike FROM vodocuvarski_listovi`).Scan(&prilike); err != nil || prilike != s.prilike {
				t.Errorf("na listu piše %q, %v", prilike, err)
			}
			if s.prilike == "" && !strings.Contains(zapisnik.String(), "vrijeme za 10. 5. 2025. nije dohvaćeno: ") {
				t.Errorf("zapisnik:\n%s", zapisnik.String())
			}
		})
	}
}

// Ctrl+C zaustavi uvoz: naredba kaže da je prekinut, dotad upisano ostaje, a
// ista naredba uveze ostatak. Prije se uvoz do kraja nije dao zaustaviti.
func TestNaredbaUvozaBP16Prekid(t *testing.T) {
	zbirke := zbirkeBP16()
	zbirke["evidencije_obilaska"] = `[{"id_obilasci":1,"status":"arhivirano","dodijeljeno":"u-1","datum":"2025-05-10","opis_aktivnosti":"Obilazak kanala","napomena":null},
		{"id_obilasci":2,"status":"arhivirano","dodijeljeno":"u-1","datum":"2025-05-11","opis_aktivnosti":"Obilazak nasipa","napomena":null}]`
	ctx, prekini := context.WithCancel(context.Background())
	defer prekini()
	// prekid dolazi dok uvoz za drugi list čeka vrijeme iz arhive
	arhiva := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prekini()
		<-r.Context().Done()
	}))
	defer arhiva.Close()
	zapisnik := dnevnikTesta(t)
	o, ispis := ovisnostiBP16(t)
	o.arhiva = weather.Client{Archive: arhiva.URL}
	dodajVodocuvara(t, o, "pprimjeric", "Pero Primjerić", 16)
	if _, err := o.baza.Exec(`UPDATE areas SET latitude = 45.5, longitude = 18.5 WHERE id = 16`); err != nil {
		t.Fatal(err)
	}
	z := zastavice{csvWrite: true, zastaviceBP16: zastaviceBP16{importBP16Obilasci: true, bp16Dir: mapaBP16(t, zbirke)}}
	if kod := uveziBP16(ctx, z, o); kod != 1 || ispis.Len() != 0 || redakaBP16(t, o, "vodocuvarski_zadaci") != 1 || redakaBP16(t, o, "vodocuvarski_listovi") != 1 {
		t.Fatalf("prekid: kod %d, zadataka %d, listova %d\n%s%s", kod, redakaBP16(t, o, "vodocuvarski_zadaci"), redakaBP16(t, o, "vodocuvarski_listovi"), ispis, zapisnik.String())
	}
	if !strings.Contains(zapisnik.String(), "Uvoz iz BP16 je prekinut. Upisano ostaje. Ista naredba uveze ostatak.") || strings.Contains(zapisnik.String(), "nije dovršen") {
		t.Errorf("zapisnik:\n%s", zapisnik.String())
	}
	o.arhiva.Archive = "http://127.0.0.1:0"
	if kod := uveziBP16(context.Background(), z, o); kod != 0 || redakaBP16(t, o, "vodocuvarski_zadaci") != 2 || !strings.Contains(ispis.String(), "1 upisano, 1 već postoji") {
		t.Errorf("nastavak: kod %d\n%s", kod, ispis)
	}
	// ni pregled ne ispiše brojeve kad je prekinut
	ispis.Reset()
	z.csvWrite = false
	if kod := uveziBP16(ctx, z, o); kod != 1 || ispis.Len() != 0 || !strings.Contains(zapisnik.String(), "Pregled uvoza iz BP16 je prekinut. Ništa nije upisano.") {
		t.Errorf("prekinut pregled: kod %d\n%s", kod, ispis)
	}
}

// Dva računa istog imena označe se, a područje je iz glavne dužnosti, pa iz
// bilo koje, pa iz ugašene.
func TestRacuniBP16(t *testing.T) {
	o, _ := ovisnostiBP16(t)
	if _, err := o.baza.Exec(`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (34, 'B', 'Područje 34', 'VGI')`); err != nil {
		t.Fatal(err)
	}
	dodajVodocuvara(t, o, "pero-stari", "Pero Primjerić", 16)
	dodajVodocuvara(t, o, "pero-novi", "Pero Primjerić", 16)
	dodajVodocuvara(t, o, "ana", "Ana Primjer", 34)
	dodajVodocuvara(t, o, "bez", "Bez Zaduženja", 0)
	dodajVodocuvara(t, o, "ugasen", "Umirovljen Primjer", 34)
	if _, err := o.baza.Exec(`UPDATE duties SET is_active = 0 WHERE user_id = (SELECT id FROM users WHERE username = 'ugasen')`); err != nil {
		t.Fatal(err)
	}
	racuni, err := racuniBP16(context.Background(), o.korisnici)
	if err != nil {
		t.Fatal(err)
	}
	for ime, zelim := range map[string]bp16.KorisnikUvoza{
		"Pero Primjerić": {AreaID: 16, Dvojnik: true}, "Ana Primjer": {AreaID: 34}, "Bez Zaduženja": {}, "Umirovljen Primjer": {AreaID: 34},
	} {
		if k := racuni[ime]; k.ID == "" || k.Ime != ime || k.AreaID != zelim.AreaID || k.Dvojnik != zelim.Dvojnik {
			t.Errorf("%s: %+v", ime, k)
		}
	}
	nula, sporedno, glavno := 0, 34, 16
	if p := podrucjeBP16(context.Background(), o.korisnici, models.User{Duties: []models.Duty{{}, {AreaID: &nula}, {AreaID: &sporedno}, {AreaID: &glavno}, {AreaID: &glavno, IsPrimary: true}}}); p != 16 {
		t.Errorf("područje iz glavne dužnosti: %d", p)
	}
	if p := podrucjeBP16(context.Background(), o.korisnici, models.User{Duties: []models.Duty{{AreaID: &sporedno}, {AreaID: &glavno}}}); p != 34 {
		t.Errorf("područje iz prve dužnosti: %d", p)
	}
	o.baza.Close()
	for _, z := range []zastaviceBP16{{importBP16Obilasci: true}, {importBP16Prijave: true}} {
		zapisnik := dnevnikTesta(t)
		z.bp16Dir = mapaBP16(t, zbirkeBP16())
		if kod := uveziBP16(context.Background(), zastavice{zastaviceBP16: z}, o); kod != 1 || !strings.Contains(zapisnik.String(), "nije dovršen: čitanje računa: ") {
			t.Errorf("zatvorena baza: kod %d\n%s", kod, zapisnik.String())
		}
	}
}

// Uvoz ne stvara bazu i ne radi uz upaljen program. Prije je krivi put do
// baze dao novu praznu bazu i poruku da je sve uvezeno, a uz upaljen program
// oba su pisala u istu bazu.
func TestUvozBP16BezBazeIUzProgram(t *testing.T) {
	zapisnik := dnevnikTesta(t)
	mapa := t.TempDir()
	baza := filepath.Join(mapa, "gocop.db")
	naredba := func(baza, addr string, jos ...string) int {
		return run(context.Background(), append([]string{"-db", baza, "-node", "cvor-proba", "-addr", addr, "-sync-port", "0", "-discovery-port", "0", "-auto-sync", "0",
			"-pakete", "", "-podaci", "", "-import-bp16", "-bp16-dir", mapaBP16(t, zbirkeBP16()), "-upisi"}, jos...), strings.NewReader(""))
	}
	if kod := naredba(baza, "127.0.0.1:0"); kod != 1 || !strings.Contains(zapisnik.String(), "baze "+baza+" nema, a uvoz ne stvara novu") {
		t.Errorf("bez baze: kod %d\n%s", kod, zapisnik.String())
	}
	if ostalo, err := os.ReadDir(mapa); err != nil || len(ostalo) != 0 {
		t.Errorf("uz bazu koje nema nastalo je: %v, %v", ostalo, err)
	}

	postojeca := bazaZaOporavak(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if kod := naredba(postojeca, l.Addr().String()); kod != 1 || !strings.Contains(zapisnik.String(), "program na ovom računalu radi ("+l.Addr().String()+"). Zaustavi ga") {
		t.Errorf("uz upaljen program: kod %d\n%s", kod, zapisnik.String())
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if kod := naredba(postojeca, l.Addr().String(), "-novi-kljuc-cvora"); kod != 0 {
		t.Errorf("ugašen program: kod %d\n%s", kod, zapisnik.String())
	}
	b, err := db.OpenDB(postojeca)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if n := redakaBP16(t, ovisnostiUvozaBP16{baza: b}, "readings"); n != 1 {
		t.Errorf("upisano %d očitanja", n)
	}
	// ostale naredbe provjera ne dira
	if err := zaprekaUvozuBP16(zastavice{}, baza, "127.0.0.1:0", 0); err != nil {
		t.Errorf("bez uvoza: %v", err)
	}
}
