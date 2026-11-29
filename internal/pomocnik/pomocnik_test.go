package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Neispravan popis alata ne daje servis.
func TestNoviOdbijaNeispravanPopis(t *testing.T) {
	n := 0
	dobar := alatModula("get_x", models.ModuleReadings, &n)
	bezImena := dobar
	bezImena.Ime = ""
	krivModul := dobar
	krivModul.Modul = "nepostojeci"
	pise := dobar
	pise.SamoCita = false
	losaShema := dobar
	losaShema.Ulaz = json.RawMessage(`{"type":`)
	for ime, alati := range map[string][]Alat{
		"bez imena": {bezImena}, "nepoznat modul": {krivModul}, "upis": {pise},
		"loša shema": {losaShema}, "dvaput": {dobar, dobar},
	} {
		if _, err := Novi(Postavke{Alati: alati, Moduli: lazneVidljivosti{}, Zapis: &lazniZapis{}}); err == nil {
			t.Errorf("%s: popis prošao", ime)
		}
	}
	if _, err := Novi(Postavke{Alati: []Alat{dobar}}); err == nil {
		t.Error("servis bez vidljivosti i zapisa prošao")
	}
	s, err := Novi(Postavke{Alati: []Alat{dobar}, Moduli: lazneVidljivosti{}, Zapis: &lazniZapis{}})
	if err != nil || len(s.SviAlati()) != 1 {
		t.Fatalf("dobar popis: %v", err)
	}
}

// Korisnik vidi alate modula iz svog izbornika, po istom pravilu kao web
// (ModuleService.Visibility), a alat izvan njegovih modula se ne izvodi.
func TestAlatiPoModulimaKorisnika(t *testing.T) {
	o := novaOkolina(t)
	ctx := context.Background()
	var citanja, admin, uvijek int
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza), Sat: stalniSat(), Alati: []Alat{
		alatModula("get_readings", models.ModuleReadings, &citanja),
		alatModula("get_node_status", models.ModuleAdmin, &admin),
		alatModula("probni_uvijek", Uvijek, &uvijek),
	}})
	if err != nil {
		t.Fatal(err)
	}
	cuvar := izmisljeni("aanic", vodocuvar())
	imena := func(k Korisnik) string {
		alati, err := s.Alati(ctx, k)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, a := range alati {
			out = append(out, a.Ime)
		}
		return strings.Join(out, ",")
	}
	if got := imena(cuvar); got != "get_readings,probni_uvijek" {
		t.Errorf("vodočuvar vidi %s", got)
	}
	globalni := izmisljeni("admin")
	globalni.Perms.IsGlobalAdmin = true
	if got := imena(globalni); got != "get_readings,get_node_status,probni_uvijek" {
		t.Errorf("globalni administrator vidi %s", got)
	}

	// izvodi se samo alat iz korisnikovih modula
	if rez, err := s.Pozovi(ctx, cuvar, "get_readings", json.RawMessage(`{}`), "test"); err != nil || rez != "aanic" {
		t.Errorf("očitanja: %v, %v", rez, err)
	}
	if _, err := s.Pozovi(ctx, cuvar, "get_node_status", json.RawMessage(`{}`), "test"); !errors.Is(err, ErrAlatNedostupan) {
		t.Errorf("alat administracije vodočuvaru: %v", err)
	}
	if admin != 0 {
		t.Errorf("alat izvan modula izveden %d puta", admin)
	}

	// iznimka računa koja skriva Očitanja skriva i alat
	if err := o.moduli.SetUserOverride(ctx, &models.UserPermissions{IsGlobalAdmin: true}, cuvar.User.ID.String(), nil, []string{models.ModuleReadings}); err != nil {
		t.Fatal(err)
	}
	if got := imena(cuvar); got != "probni_uvijek" {
		t.Errorf("uz skrivena očitanja vidi %s", got)
	}
	if _, err := s.Pozovi(ctx, cuvar, "get_readings", nil, "test"); !errors.Is(err, ErrAlatNedostupan) {
		t.Errorf("skriveni modul: %v", err)
	}
	if citanja != 1 {
		t.Errorf("očitanja izvedena %d puta, želim 1", citanja)
	}

	// svaki poziv je u zapisu, uz ishod; zapis ne ide u knjigu verzija
	var n, odbijeni int
	if err := o.baza.QueryRow(`SELECT count(*), sum(ishod = 'odbijeno') FROM pomocnik_pozivi WHERE korisnik_id = ?`, cuvar.User.ID.String()).Scan(&n, &odbijeni); err != nil {
		t.Fatal(err)
	}
	if n != 3 || odbijeni != 2 {
		t.Errorf("u zapisu %d poziva, odbijenih %d; želim 3 i 2", n, odbijeni)
	}
	var verzija int
	if err := o.baza.QueryRow(`SELECT count(*) FROM record_versions WHERE entity <> 'user_modules'`).Scan(&verzija); err != nil {
		t.Fatal(err)
	}
	if verzija != 0 {
		t.Errorf("zapis poziva ima %d verzija u knjizi", verzija)
	}
}

// Bez korisnika, s tuđim ovlastima ili s isključenim računom alat se ne
// izvodi; nepoznat alat javlja svoju grešku. Sve ostaje u zapisu.
func TestPozovi(t *testing.T) {
	ctx := context.Background()
	n := 0
	zapis := &lazniZapis{}
	s, err := Novi(Postavke{Alati: []Alat{alatModula("get_x", models.ModuleReadings, &n)}, Zapis: zapis,
		Moduli: lazneVidljivosti{v: models.Visibility{models.ModuleReadings: true}}})
	if err != nil {
		t.Fatal(err)
	}
	k := izmisljeni("aanic")
	tudji := izmisljeni("iivic")
	iskljucen := izmisljeni("mmarkic")
	iskljucen.User.IsActive = false
	for ime, kk := range map[string]Korisnik{
		"bez korisnika": {}, "tuđe ovlasti": {User: k.User, Perms: tudji.Perms}, "isključen": iskljucen,
	} {
		if _, err := s.Pozovi(ctx, kk, "get_x", nil, "test"); !errors.Is(err, ErrBezKorisnika) {
			t.Errorf("%s: %v", ime, err)
		}
		if _, err := s.Alati(ctx, kk); !errors.Is(err, ErrBezKorisnika) {
			t.Errorf("%s, popis: %v", ime, err)
		}
	}
	if _, err := s.Pozovi(ctx, k, "nema_ga", nil, "test"); !errors.Is(err, ErrNepoznatAlat) {
		t.Errorf("nepoznat alat: %v", err)
	}
	dugi := json.RawMessage(`{"query":"` + strings.Repeat("ž", 600) + `"}`)
	if _, err := s.Pozovi(ctx, k, "get_x", dugi, "mcp"); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("izvedeno %d puta, želim 1", n)
	}
	ishodi := ""
	for _, p := range zapis.pozivi {
		ishodi += p.Ishod + " "
	}
	if ishodi != "odbijeno odbijeno odbijeno nepoznat-alat uspjeh " {
		t.Errorf("ishodi %q", ishodi)
	}
	zadnji := zapis.pozivi[len(zapis.pozivi)-1]
	if len([]rune(zadnji.Ulaz)) != najviseZnakovaZapisa+1 || zadnji.Izvor != "mcp" || zadnji.KorisnikID != k.User.ID.String() {
		t.Errorf("zapis poziva: %d znakova, izvor %q", len([]rune(zadnji.Ulaz)), zadnji.Izvor)
	}
	bezKorisnika := 0
	for _, p := range zapis.pozivi[:3] {
		if p.KorisnikID == "" && p.Greska != "" {
			bezKorisnika++
		}
	}
	if bezKorisnika != 1 {
		t.Errorf("poziva bez korisnika s greškom %d, želim 1", bezKorisnika)
	}
}

// Greška vidljivosti, greška alata i greška zapisa: poziv vraća ono što je
// alat vratio, a nezapisan poziv ne ruši odgovor.
func TestPozoviGreske(t *testing.T) {
	ctx := context.Background()
	k := izmisljeni("aanic")
	pada := Alat{Ime: "pada", Opis: "probni", Modul: Uvijek, SamoCita: true, Ulaz: json.RawMessage(`{}`),
		Izvedi: func(context.Context, Korisnik, json.RawMessage) (any, error) { return nil, errIzmisljena }}
	n := 0
	zapis := &lazniZapis{err: errIzmisljena}
	s, err := Novi(Postavke{Alati: []Alat{pada, alatModula("get_x", models.ModuleReadings, &n)}, Zapis: zapis,
		Moduli: lazneVidljivosti{err: errIzmisljena}, Sat: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pozovi(ctx, k, "get_x", nil, "test"); !errors.Is(err, errIzmisljena) {
		t.Errorf("greška vidljivosti: %v", err)
	}
	if _, err := s.Alati(ctx, k); !errors.Is(err, errIzmisljena) {
		t.Errorf("greška vidljivosti u popisu: %v", err)
	}
	s.moduli = lazneVidljivosti{v: models.Visibility{}}
	if _, err := s.Pozovi(ctx, k, "pada", nil, "test"); !errors.Is(err, errIzmisljena) {
		t.Errorf("greška alata: %v", err)
	}
	if got := zapis.pozivi[len(zapis.pozivi)-1].Ishod; got != IshodGreska {
		t.Errorf("ishod %q", got)
	}
	// prazan skup modula ne otvara alat modula (Visibility.Sees bi ga pustio)
	s.moduli = lazneVidljivosti{}
	if _, err := s.Pozovi(ctx, k, "get_x", nil, "test"); !errors.Is(err, ErrAlatNedostupan) {
		t.Errorf("prazan skup modula: %v", err)
	}
	if n != 0 {
		t.Errorf("alat izveden uz prazan skup modula")
	}
}
