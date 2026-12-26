package web

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/mletva"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Traka i kartica stanja obrane na Naslovnoj: kad se stanje obrane ne da
// pročitati, ne smije pisati preventivna obrana ni 0 dionica u obrani.
// Kad je pročitan samo dio, pokazuje pročitano i kaže što nedostaje.
func TestGreskeCitanja_NaslovnaStanjeObrane(t *testing.T) {
	imena := map[string]string{"P": "Sektor P — Primjerica", "Q": "Sektor Q — Druga"}

	t.Run("obrana nepročitana ne izgleda kao preventivna obrana", func(t *testing.T) {
		stanja := []service.StanjeObrane{
			{Sektor: "P", Stadij: models.PhaseNormal, ObranaNeprocitana: true, ObranaNedostaje: []string{"akti obrane", "ranija proglašenja"}},
			{Sektor: "Q", Stadij: models.PhaseNormal},
		}
		k := karticaStanjaObrane(stanja, imena, true, true)
		if len(k.Redovi) != 2 {
			t.Fatalf("redovi: %+v", k.Redovi)
		}
		prvi := k.Redovi[0]
		if prvi.Vrijednost != "nije pročitano" || strings.Contains(prvi.Vrijednost, "preventivna") || !strings.Contains(prvi.Sporedno, "stanje obrane se trenutačno ne da pročitati") {
			t.Errorf("nepročitani sektor P: %+v", prvi)
		}
		if k.Redovi[1].Glavno != "Sektor Q" || k.Redovi[1].Vrijednost != "preventivna obrana" {
			t.Errorf("mirni sektor Q mora ostati prikazan: %+v", k.Redovi[1])
		}
	})

	t.Run("djelomično čitanje: epizode pročitane, akti nisu", func(t *testing.T) {
		stanja := []service.StanjeObrane{
			{Sektor: "P", Stadij: models.PhasePrep, DionicaUObr: 1, ObranaNeprocitana: true, ObranaNedostaje: []string{"akti obrane"}},
		}
		k := karticaStanjaObrane(stanja, imena, true, true)
		if len(k.Redovi) != 1 {
			t.Fatalf("redovi: %+v", k.Redovi)
		}
		r := k.Redovi[0]
		if r.Vrijednost != models.PhasePrep.Naziv() || !strings.Contains(r.Sporedno, "1 dionica u obrani") || !strings.Contains(r.Sporedno, "nedostaju: akti obrane") {
			t.Errorf("djelomično čitanje: %+v", r)
		}
	})

	t.Run("djelomično čitanje: akti nisu, nema epizoda, dnevnik otvoren", func(t *testing.T) {
		stanja := []service.StanjeObrane{
			{Sektor: "P", Stadij: models.PhaseNormal, Dnevnik: &models.Journal{ID: "dn-1"}, Dezurni: "Ana Proba", ObranaNeprocitana: true, ObranaNedostaje: []string{"akti obrane"}},
		}
		k := karticaStanjaObrane(stanja, imena, true, true)
		r := k.Redovi[0]
		if r.URL != "/dnevnici/dn-1" || !strings.Contains(r.Sporedno, "dežurni Ana Proba") || !strings.Contains(r.Sporedno, "akti obrane") {
			t.Errorf("otvoren dnevnik uz nepročitane akte: %+v", r)
		}
	})

	t.Run("dnevnik nepročitan, obrana mirna", func(t *testing.T) {
		stanja := []service.StanjeObrane{
			{Sektor: "P", Stadij: models.PhaseNormal, DnevnikNeprocitan: true},
		}
		k := karticaStanjaObrane(stanja, imena, true, true)
		r := k.Redovi[0]
		if r.Vrijednost != "preventivna obrana" || !strings.Contains(r.Sporedno, "dnevnik COP-a se trenutačno ne da pročitati") {
			t.Errorf("dnevnik nepročitan: %+v", r)
		}
	})

	t.Run("kartice dežurnog ne tvrde preventivnu obranu kad stanje nije pročitano", func(t *testing.T) {
		st := &service.StanjeObrane{Sektor: "P", Stadij: models.PhaseNormal, ObranaNeprocitana: true}
		u := &models.User{ID: uuid.New(), FullName: "Ivo Proba"}
		sad := time.Date(2026, 5, 10, 10, 0, 0, 0, models.Zagreb)
		kd := karticaMojegDezurstva("P", st, nil, u, sad)
		if kd.Prazno == nil || kd.Prazno.Vrsta != PraznoNedostupno || strings.Contains(kd.Prazno.Tekst, "preventivnoj") {
			t.Errorf("Moje dežurstvo: %+v", kd.Prazno)
		}
		kc := karticaDnevnikaCOP(st, nil, sad)
		if kc.Prazno == nil || kc.Prazno.Vrsta != PraznoNedostupno || strings.Contains(kc.Prazno.Tekst, "preventivnoj") {
			t.Errorf("Dnevnik COP-a: %+v", kc.Prazno)
		}
	})

	t.Run("Za riješiti ne traži sektorsko izvješće kad popis sektorskih nije pročitan", func(t *testing.T) {
		perms := &models.UserPermissions{IsGlobalAdmin: true}
		k := karticaZaRijesiti(stavkeZaRijesiti{
			Perms:  perms,
			Stanja: []service.StanjeObrane{{Sektor: "P", Stadij: models.PhaseRegular, SektorskoNeprocitano: true}},
		}, time.Date(2026, 5, 10, 10, 0, 0, 0, models.Zagreb))
		if len(k.Redovi) != 0 {
			t.Errorf("ne smije nuditi sektorsko izvješće kad popis nije pročitan: %+v", k.Redovi)
		}
	})
}

// Telemetrija: kvar tablice jednog računa ili popisa letava skriva obrazac za
// taj dio, ne kaže „nije upisan”, ne curi SQL grešku i prikazuje ostatak.
func TestGreskeCitanja_Telemetrija(t *testing.T) {
	o := novaOkolinaSastavljaca(t)
	ctx := t.Context()
	hvRepo := repository.NewHidroViewRepository(o.baza)
	sysRepo := repository.NewRacuniSustavaRepository(o.baza)
	hvLetva := &models.Station{ID: uuid.New(), Code: "tel-1", Name: "Radarska Proba", JavniURL: "https://hdv.voda.hr/postaja/7", JavniUvoz: true}
	if err := repository.NewStationRepository(o.baza, ledger.New(o.baza, "test")).CreateStation(ctx, hvLetva); err != nil {
		t.Fatal(err)
	}
	if err := sysRepo.Spremi(ctx, &repository.RacunSustava{Sustav: mletva.Podrijetlo, Korisnik: "ana.proba", Lozinka: []byte("tajna")}); err != nil {
		t.Fatal(err)
	}
	var zapisani []string
	h := NewTelemetrijaHandler(func() *repository.HidroViewRepository { return hvRepo }, nil, o.stations, predlozakStranice(t, "administracija_telemetrija.html"))
	h.sustavi = func() *repository.RacuniSustavaRepository { return sysRepo }
	h.zapisnik = func(format string, args ...any) { zapisani = append(zapisani, format) }
	uprava := &models.UserPermissions{IsGlobalAdmin: true}

	prikazi := func() string {
		t.Helper()
		w := odgovor(h.Prikazi, httptest.NewRequest(http.MethodGet, "/administracija/telemetrija", nil), adminIvic, uprava)
		if w.Code != http.StatusOK {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}

	// Kvar samo HydroView računa: MLetva i popis letava se i dalje vide,
	// a HV kartica skriva obrazac i javlja da račun nije pročitan.
	if _, err := o.baza.Exec(`ALTER TABLE hidroview_racuni RENAME TO hidroview_racuni_nema`); err != nil {
		t.Fatal(err)
	}
	s := prikazi()
	for _, mora := range []string{"nije pročitano", "račun za HydroView", "ana.proba", "Radarska Proba"} {
		if !strings.Contains(s, mora) {
			t.Errorf("HV kvar nema %q", mora)
		}
	}
	for _, neSmije := range []string{`action="/administracija/telemetrija"`, "no such table", "hidroview_racuni"} {
		if strings.Contains(s, neSmije) {
			t.Errorf("HV kvar ne smije sadržavati %q", neSmije)
		}
	}
	if !strings.Contains(s, `action="/administracija/telemetrija/mletva"`) {
		t.Error("MLetva obrazac treba ostati vidljiv dok je taj dio pročitan")
	}

	// Kvar i MLetva računa i letava: ništa se ne nudi za spremanje/provjeru
	if _, err := o.baza.Exec(`ALTER TABLE racuni_sustava RENAME TO racuni_sustava_nema`); err != nil {
		t.Fatal(err)
	}
	if _, err := o.baza.Exec(`ALTER TABLE stations RENAME TO stations_nema`); err != nil {
		t.Fatal(err)
	}
	s = prikazi()
	for _, mora := range []string{"Podaci se trenutačno ne daju pročitati", "Popis letava na telemetriji trenutačno se ne da pročitati."} {
		if !strings.Contains(s, mora) {
			t.Errorf("potpuni kvar telemetrije nema %q", mora)
		}
	}
	for _, neSmije := range []string{`action="/administracija/telemetrija/mletva"`, "Provjeri sada", "nije upisan", "no such table"} {
		if strings.Contains(s, neSmije) {
			t.Errorf("potpuni kvar telemetrije ne smije sadržavati %q", neSmije)
		}
	}
	if len(zapisani) == 0 {
		t.Error("greške čitanja nisu zapisane u dnevnik")
	}
}

// Povezanost objekata: kvar čitanja letava, vodotoka ili objekata ne smije
// pisati „nema letve”, „nema vodotoka” ni „nema ustava ni crpnih stanica”.
func TestGreskeCitanja_PovezanostObjekata(t *testing.T) {
	o := novaOkolinaSastavljaca(t)
	ctx := t.Context()
	uprava := &models.UserPermissions{IsGlobalAdmin: true}
	vodSvc := service.NewWatercourseService(repository.NewWatercourseRepository(o.baza, ledger.New(o.baza, "test")))
	if err := vodSvc.CreateWatercourse(ctx, uprava, &models.Watercourse{Code: "kanal-1", Name: "Kanal Proba", OfficialName: "kanal Proba", Kind: "kanal"}); err != nil {
		t.Fatal(err)
	}
	cs := &models.Structure{Name: "CS Proba", Kind: models.StructureKindPumpingStation, AreaID: 1, StationID: o.letva.ID.String(), WatercourseCode: "kanal-1"}
	if err := o.structures.Create(ctx, uprava, cs); err != nil {
		t.Fatal(err)
	}
	h := NewStructuresHandler(o.structures, o.stations, nil, o.users, nil, nil, nil)
	h.SetPovezanost(vodSvc, o.tmpl("povezanost_objekata.html"))

	prikazi := func() string {
		t.Helper()
		w := odgovor(h.ShowPovezanost, httptest.NewRequest(http.MethodGet, "/registri/povezanost-objekata", nil), adminIvic, uprava)
		if w.Code != http.StatusOK {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}

	// Prije kvara: i vodotok i letva se vide bez upozorenja
	s := prikazi()
	if !strings.Contains(s, "Kanal Proba") || !strings.Contains(s, o.letva.Name) || strings.Contains(s, "nije pročitano") {
		t.Error("prije kvara povezanost treba pokazati vodotok i letvu bez poruke greške")
	}

	// Kvar samo tablice watercourses: objekt i letva ostaju, vodotok kaže „nije pročitano” umjesto „nema vodotoka”
	if _, err := o.baza.Exec(`ALTER TABLE watercourses RENAME TO watercourses_nema`); err != nil {
		t.Fatal(err)
	}
	s = prikazi()
	for _, mora := range []string{"CS Proba", o.letva.Name, "nije pročitano", "nedostaje: vodotoci"} {
		if !strings.Contains(s, mora) {
			t.Errorf("kvar vodotoka nema %q", mora)
		}
	}
	for _, neSmije := range []string{"nema vodotoka", "no such table"} {
		if strings.Contains(s, neSmije) {
			t.Errorf("kvar vodotoka ne smije sadržavati %q", neSmije)
		}
	}

	// Kvar i tablice stations: letve kažu „nije pročitano” umjesto „nema letve”, objekt ostaje
	if _, err := o.baza.Exec(`ALTER TABLE stations RENAME TO stations_nema`); err != nil {
		t.Fatal(err)
	}
	s = prikazi()
	if strings.Contains(s, "nema letve") || !strings.Contains(s, "letve") || !strings.Contains(s, "CS Proba") {
		t.Errorf("kvar letava: krivi prikaz")
	}

	// Kvar tablice structures i areas: prazan popis ne kaže da nema objekata
	if _, err := o.baza.Exec(`ALTER TABLE structures RENAME TO structures_nema`); err != nil {
		t.Fatal(err)
	}
	if _, err := o.baza.Exec(`ALTER TABLE areas RENAME TO areas_nema`); err != nil {
		t.Fatal(err)
	}
	s = prikazi()
	if !strings.Contains(s, "Podaci o ustavama i crpnim stanicama trenutačno se ne daju pročitati.") || strings.Contains(s, "Na ovom području nema ustava ni crpnih stanica.") {
		t.Errorf("kvar objekata: krivi prikaz prazne tablice")
	}
	if strings.Contains(s, "no such table") {
		t.Error("SQL greška procurila na stranicu povezanosti")
	}
}

// Pretplate: kvar pravila, ustroja ili kanala skriva pripadne obrasce i ne
// tvrdi da pretplata ili kanala nema.
func TestGreskeCitanja_Pretplate(t *testing.T) {
	t.Run("kvar tablice područja skriva novu pretplatu, a pravila i kanali ostaju", func(t *testing.T) {
		p := novaStranicaPretplata(t)
		p.prijava(t, "pr-1", "drugi")
		if _, err := p.baza.Exec(`ALTER TABLE areas RENAME TO areas_nema`); err != nil {
			t.Fatal(err)
		}
		s := p.prikazi(t)
		for _, mora := range []string{"nedostaje: popis područja", "dodavanje nove pretplate nije ponuđeno", "Prijave s terena"} {
			if !strings.Contains(s, mora) {
				t.Errorf("kvar područja nema %q", mora)
			}
		}
		for _, neSmije := range []string{`action="/pretplate/dodaj"`, "no such table"} {
			if strings.Contains(s, neSmije) {
				t.Errorf("kvar područja ne smije sadržavati %q", neSmije)
			}
		}
	})

	t.Run("kvar tablice pretplata skriva prijedlog i obrazac, ne kaže Bez pretplate", func(t *testing.T) {
		p := novaStranicaPretplata(t)
		p.prijava(t, "pr-1", "drugi")
		if _, err := p.baza.Exec(`ALTER TABLE subscriptions RENAME TO subscriptions_nema`); err != nil {
			t.Fatal(err)
		}
		s := p.prikazi(t)
		for _, mora := range []string{"Popis pretplata trenutačno se ne da pročitati.", "dodavanje nove pretplate nije ponuđeno"} {
			if !strings.Contains(s, mora) {
				t.Errorf("kvar pretplata nema %q", mora)
			}
		}
		for _, neSmije := range []string{"Bez pretplate ovo računalo prima", `action="/pretplate/dodaj"`, "no such table"} {
			if strings.Contains(s, neSmije) {
				t.Errorf("kvar pretplata ne smije sadržavati %q", neSmije)
			}
		}
	})

	t.Run("kvar tablice kanala ne kaže da računalo ne drži ništa", func(t *testing.T) {
		p := novaStranicaPretplata(t)
		if _, err := p.baza.Exec(`ALTER TABLE record_versions RENAME TO record_versions_nema`); err != nil {
			t.Fatal(err)
		}
		s := p.prikazi(t)
		if !strings.Contains(s, "Popis kanala na računalu trenutačno se ne da pročitati") || strings.Contains(s, "Računalo još ne drži ništa") {
			t.Error("kvar kanala krivo prikazuje prazno stanje")
		}
		if strings.Contains(s, "no such table") {
			t.Error("SQL greška procurila na stranicu pretplata")
		}
	})
}

// Održavanje baze: kvar knjige verzija ili brojki ne curi SQL grešku, skriva
// destruktivne obrasce i prikazuje dio koji je pročitan.
func TestGreskeCitanja_OdrzavanjeBaze(t *testing.T) {
	t.Run("djelomičan kvar (samo tablica readings): knjiga radi, brojke i VACUUM skriveni", func(t *testing.T) {
		put := filepath.Join(t.TempDir(), "baza1.db")
		baza, err := db.BazaIzPredloska(put)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { baza.Close() })
		cvor, err := peers.LoadNode(put, "test-cvor", "Test čvor", "test")
		if err != nil {
			t.Fatal(err)
		}
		rec := ledger.New(baza, "test-cvor")
		svc, err := peers.NewService(baza, rec, cvor, peers.Ports{})
		if err != nil {
			t.Fatal(err)
		}
		h := NewDBMaintHandler(func() *sql.DB { return baza }, rec, svc, func() string { return put }, predlozakStranice(t, "baza.html"))
		if _, err := baza.Exec(`ALTER TABLE readings RENAME TO readings_nema`); err != nil {
			t.Fatal(err)
		}
		w := odgovor(h.ShowMaintenance, httptest.NewRequest(http.MethodGet, "/administracija/baza", nil), adminIvic, &models.UserPermissions{IsGlobalAdmin: true})
		if w.Code != http.StatusOK {
			t.Fatalf("status %d", w.Code)
		}
		s := w.Body.String()
		for _, mora := range []string{"nedostaje: broj zapisa u bazi", "nije pročitano", `action="/administracija/baza/sazmi"`} {
			if !strings.Contains(s, mora) {
				t.Errorf("djelomičan kvar baze nema %q", mora)
			}
		}
		for _, neSmije := range []string{`action="/administracija/baza/vacuum"`, "0 očitanja", "no such table"} {
			if strings.Contains(s, neSmije) {
				t.Errorf("djelomičan kvar baze ne smije sadržavati %q", neSmije)
			}
		}
	})

	t.Run("kvar tablice record_versions: bez SQL greške i bez sažimanja/izvoza/ugradnje", func(t *testing.T) {
		put := filepath.Join(t.TempDir(), "baza2.db")
		baza, err := db.BazaIzPredloska(put)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { baza.Close() })
		cvor, err := peers.LoadNode(put, "test-cvor", "Test čvor", "test")
		if err != nil {
			t.Fatal(err)
		}
		rec := ledger.New(baza, "test-cvor")
		svc, err := peers.NewService(baza, rec, cvor, peers.Ports{})
		if err != nil {
			t.Fatal(err)
		}
		h := NewDBMaintHandler(func() *sql.DB { return baza }, rec, svc, func() string { return put }, predlozakStranice(t, "baza.html"))
		h.SetOpcije(func(context.Context) (models.Opcije, error) {
			return models.Opcije{BrisanjePovijestiVerzija: true}, nil
		})
		if _, err := baza.Exec(`ALTER TABLE record_versions RENAME TO record_versions_nema`); err != nil {
			t.Fatal(err)
		}
		w := odgovor(h.ShowMaintenance, httptest.NewRequest(http.MethodGet, "/administracija/baza", nil), adminIvic, &models.UserPermissions{IsGlobalAdmin: true})
		if w.Code != http.StatusOK {
			t.Fatalf("status %d", w.Code)
		}
		s := w.Body.String()
		for _, mora := range []string{"Podaci o povijesti izmjena trenutačno se ne daju pročitati", "Popis kanala trenutačno se ne da pročitati", "stanje povijesti izmjena"} {
			if !strings.Contains(s, mora) {
				t.Errorf("kvar knjige nema %q", mora)
			}
		}
		for _, neSmije := range []string{`action="/administracija/baza/sazmi"`, `action="/administracija/baza/spomenici"`, `action="/administracija/baza/obnovi"`, `action="/administracija/baza/izvoz"`, `action="/administracija/baza/uvoz"`, `action="/administracija/baza/vacuum"`, "sažimanje bi obrisalo", "Ovo računalo još ne drži nijedan kanal", "no such table"} {
			if strings.Contains(s, neSmije) {
				t.Errorf("kvar knjige ne smije sadržavati %q", neSmije)
			}
		}
	})
}

// Održavanje: kvar popisa područja ne smije reći „Nema branjenog područja s tim brojem”,
// a kvar samo lokacija ili samo stavki pokazuje drugu karticu i skriva obrasce nepročitane.
func TestGreskeCitanja_Odrzavanje(t *testing.T) {
	t.Run("kvar popisa područja razlikuje se od nepoznatog broja", func(t *testing.T) {
		o, exec := novaOkolinaOdrzavanja(t)
		if err := exec(`ALTER TABLE areas RENAME TO areas_nema`); err != nil {
			t.Fatal(err)
		}
		w := odgovor(o.h.ShowMaintenance, httptest.NewRequest(http.MethodGet, "/odrzavanje?area=1", nil), o.pero, o.peroOvl)
		if w.Code != http.StatusOK {
			t.Fatalf("status %d", w.Code)
		}
		s := w.Body.String()
		if !strings.Contains(s, "Popis branjenih područja trenutačno se ne da pročitati.") {
			t.Errorf("nema poruke o nepročitanim područjima")
		}
		for _, neSmije := range []string{"Nema branjenog područja s tim brojem.", `id="nova-lokacija"`, `id="uvoz"`, "no such table"} {
			if strings.Contains(s, neSmije) {
				t.Errorf("kvar područja ne smije sadržavati %q", neSmije)
			}
		}
		// POST radnja također ne smije reći „Nepoznato područje”
		if l := o.posalji(o.h.HandleAddWater, o.peroOvl, "/odrzavanje/lokacije", url.Values{"area": {"1"}, "name": {"Kanal"}}, nil); !strings.Contains(l, "Popis branjenih područja trenutačno se ne da pročitati.") {
			t.Errorf("POST bez tablice područja: %s", l)
		}
	})

	t.Run("kvar samo lokacija: stavke se vide, lokacije i uvoz skriveni", func(t *testing.T) {
		o, exec := novaOkolinaOdrzavanja(t)
		if l := o.posalji(o.h.HandleSaveItem, o.peroOvl, "/odrzavanje/stavke", url.Values{"area": {"1"}, "number": {"10"}, "description": {"Košnja nasipa"}, "unit": {"ha"}}, nil); !strings.Contains(l, "success=") {
			t.Fatalf("dodavanje stavke: %s", l)
		}
		if err := exec(`ALTER TABLE maintained_waters RENAME TO maintained_waters_nema`); err != nil {
			t.Fatal(err)
		}
		w := odgovor(o.h.ShowMaintenance, httptest.NewRequest(http.MethodGet, "/odrzavanje?area=1", nil), o.pero, o.peroOvl)
		if w.Code != http.StatusOK {
			t.Fatalf("status %d", w.Code)
		}
		s := w.Body.String()
		for _, mora := range []string{"Košnja nasipa", "Popis lokacija trenutačno se ne da pročitati", "nedostaje: lokacije izvršenja usluga"} {
			if !strings.Contains(s, mora) {
				t.Errorf("kvar lokacija nema %q", mora)
			}
		}
		for _, neSmije := range []string{`id="nova-lokacija"`, `id="uvoz"`, "još nema upisa", "no such table"} {
			if strings.Contains(s, neSmije) {
				t.Errorf("kvar lokacija ne smije sadržavati %q", neSmije)
			}
		}
	})

	t.Run("kvar samo stavki: lokacije se vide, stavke i uvoz skriveni", func(t *testing.T) {
		o, exec := novaOkolinaOdrzavanja(t)
		if l := o.posalji(o.h.HandleAddWater, o.peroOvl, "/odrzavanje/lokacije", url.Values{"area": {"1"}, "name": {"Kanal Sjever"}, "order": {"II"}, "kind": {"MELIORACIJSKA"}, "program": {"A.02"}}, nil); !strings.Contains(l, "success=") {
			t.Fatalf("dodavanje lokacije: %s", l)
		}
		if err := exec(`ALTER TABLE work_items RENAME TO work_items_nema`); err != nil {
			t.Fatal(err)
		}
		w := odgovor(o.h.ShowMaintenance, httptest.NewRequest(http.MethodGet, "/odrzavanje?area=1", nil), o.pero, o.peroOvl)
		if w.Code != http.StatusOK {
			t.Fatalf("status %d", w.Code)
		}
		s := w.Body.String()
		for _, mora := range []string{"Kanal Sjever", "Stavke radova trenutačno se ne daju pročitati", "nedostaje: stavke radova"} {
			if !strings.Contains(s, mora) {
				t.Errorf("kvar stavki nema %q", mora)
			}
		}
		for _, neSmije := range []string{`id="nova-stavka"`, `id="uvoz"`, "još nema upisa", "no such table"} {
			if strings.Contains(s, neSmije) {
				t.Errorf("kvar stavki ne smije sadržavati %q", neSmije)
			}
		}
	})
}
