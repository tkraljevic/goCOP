package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/service"
)

// servisUpisa je servis s alatima Registara i alatima za upis; sat
// prijedloga je zadan, da test može pomaknuti vrijeme
func (o *okolinaRegistara) servisUpisa(t *testing.T, sat func() time.Time) *Servis {
	t.Helper()
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza),
		Alati: append(AlatiRegistara(o.izvori()), AlatiUpisa(IzvoriUpisa{Letve: o.letve, Vode: o.vode,
			Uredjivanje: o.letve, VodaLetve: o.vode, Tok: o.vode, Prijedlozi: NoviPrijedlozi(sat)})...)})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// upisniKorisnik je korisnik s ključem koji smije upisivati
func upisniKorisnik(k Korisnik) Korisnik {
	k.Upis, k.KljucID = true, uuid.NewString()
	return k
}

// letvaIzBaze je letva kako je sad u bazi
func (o *okolinaRegistara) letvaIzBaze(t *testing.T, id uuid.UUID) *models.Station {
	t.Helper()
	st, err := o.letve.GetStation(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// pozoviUpis zove alat kao /mcp
func pozoviUpis[T any](t *testing.T, s *Servis, k Korisnik, ulaz string) (T, error) {
	t.Helper()
	return pozoviAlatUpisa[T](t, s, k, "update_station", ulaz)
}

// pozoviAlatUpisa zove zadani alat za upis kao /mcp
func pozoviAlatUpisa[T any](t *testing.T, s *Servis, k Korisnik, alat, ulaz string) (T, error) {
	t.Helper()
	var out T
	rez, err := s.Pozovi(context.Background(), k, alat, json.RawMessage(ulaz), IzvorMCP)
	if err != nil {
		return out, err
	}
	b, err := json.Marshal(rez)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out, nil
}

func TestUpdateStationPrijedlogIPotvrda(t *testing.T) {
	o := novaOkolinaRegistara(t)
	sad := time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC)
	s := o.servisUpisa(t, func() time.Time { return sad })
	k := upisniKorisnik(korisnik("admin", true))

	p, err := pozoviUpis[PrijedlogLetveJa](t, s, k, `{"station":"p-brdo","latitude":45.6123456,"longitude":18.4,`+
		`"stationing":"rkm 12+300","watercourse_code":"p-ravna","needs_review":true,"review_note":"provjeri kotu"}`)
	if err != nil {
		t.Fatal(err)
	}
	if p.Proposal == "" || p.ExpiresAt == nil || !p.ExpiresAt.Equal(sad.Add(TrajanjePrijedloga)) || len(p.Changes) != 6 {
		t.Fatalf("prijedlog %+v", p)
	}
	if c := p.Changes[0]; c.Field != "latitude" || c.Old != "" || c.New != "45.612346" || c.Label != "geografska širina" {
		t.Errorf("širina %+v", c)
	}
	if c := p.Changes[3]; c.Old != "Brdska" || c.New != "Ravna (p-ravna)" {
		t.Errorf("voda %+v", c)
	}
	// prijedlog ništa ne upisuje
	if st := o.letvaIzBaze(t, o.brdo.ID); st.Stationing != "" || st.Latitude != nil {
		t.Fatalf("upisano bez potvrde: %+v", st)
	}

	u, err := pozoviUpis[UpisLetveJa](t, s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(u.Changes) != 6 || !strings.Contains(u.Note, "6 promjena") || !strings.Contains(u.Note, "pomoćnik (MCP)") {
		t.Errorf("upis %+v", u)
	}
	st, err := o.letve.GetStation(context.Background(), o.brdo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Stationing != "rkm 12+300" || *st.Latitude != 45.612346 || *st.Longitude != 18.4 || st.WatercourseCode != "p-ravna" ||
		st.Watercourse != "Ravna" || !st.NeedsReview || st.ReviewNote != "provjeri kotu" || st.Code != "p-brdo" {
		t.Errorf("letva nakon upisa %+v", st)
	}
	// u zapisu poziva je što je upisano, ne oznaka prijedloga
	var ulaz string
	if err := o.baza.QueryRow(`SELECT ulaz FROM pomocnik_pozivi WHERE alat = 'update_station' ORDER BY id DESC LIMIT 1`).Scan(&ulaz); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ulaz, "update_station p-brdo: latitude") || !strings.Contains(ulaz, `stationing: "" → "rkm 12+300"`) {
		t.Errorf("trag %q", ulaz)
	}

	// prijedlog vrijedi jednom
	if _, err := pozoviUpis[UpisLetveJa](t, s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`); !errors.Is(err, ErrPrijedlog) {
		t.Errorf("drugi upis istog prijedloga: %v", err)
	}
	// isti podaci ponovno: ništa se ne mijenja i nema prijedloga
	isto, err := pozoviUpis[PrijedlogLetveJa](t, s, k, `{"station":"Brdo","stationing":"rkm 12+300"}`)
	if err != nil || isto.Proposal != "" || len(isto.Changes) != 0 || !strings.Contains(isto.Note, "Ništa se ne bi promijenilo") {
		t.Errorf("isti podaci %+v %v", isto, err)
	}
}

func TestUpdateStationSamoVoda(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisUpisa(t, nil)
	k := upisniKorisnik(korisnik("admin", true))
	p, err := pozoviUpis[PrijedlogLetveJa](t, s, k, `{"station":"p-kanal","watercourse_code":"rijeka Ravna"}`)
	if err != nil || len(p.Changes) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := pozoviUpis[UpisLetveJa](t, s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`); err != nil {
		t.Fatal(err)
	}
	if st := o.letvaIzBaze(t, o.kanal.ID); st.WatercourseCode != "p-ravna" {
		t.Errorf("voda %+v", st)
	}
}

func TestUpdateStationOdbijenice(t *testing.T) {
	o := novaOkolinaRegistara(t)
	sad := time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC)
	s := o.servisUpisa(t, func() time.Time { return sad })
	admin := upisniKorisnik(korisnik("admin", true))
	ctx := context.Background()

	// ključ bez upisa: alat se ne vidi i ne izvodi
	bez := korisnik("admin", true)
	alati, err := s.Alati(ctx, bez)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range alati {
		if a.Upis {
			t.Errorf("ključ bez upisa vidi %s", a.Ime)
		}
	}
	if _, err := pozoviUpis[PrijedlogLetveJa](t, s, bez, `{"station":"p-brdo","stationing":"x"}`); !errors.Is(err, ErrAlatNedostupan) ||
		!strings.Contains(err.Error(), "nema uključen upis") {
		t.Errorf("bez upisa: %v", err)
	}
	if alati, err := s.Alati(ctx, admin); err != nil || !imaAlat(alati, "update_station") {
		t.Error("ključ s upisom ne vidi update_station")
	}
	// Letvica (izvor nije mcp) ne izvodi alat ni s ključem koji smije
	if _, err := s.Pozovi(ctx, admin, "update_station", json.RawMessage(`{"station":"p-brdo","stationing":"x"}`), "pomocnik"); !errors.Is(err, ErrAlatNedostupan) {
		t.Errorf("Letvica: %v", err)
	}

	// korisnik bez prava na letvu
	rukovoditelj := upisniKorisnik(korisnik("rukovoditelj", false, rukovoditeljPodrucja()))
	if _, err := pozoviUpis[PrijedlogLetveJa](t, s, rukovoditelj, `{"station":"p-ravnica","stationing":"rkm 1+000"}`); err == nil ||
		!strings.Contains(err.Error(), "nema pravo mijenjati letvu Ravnica") {
		t.Errorf("bez prava: %v", err)
	}

	for _, slucaj := range []struct{ ulaz, poruka string }{
		{`{"station":"p-brdo"}`, "barem jedno polje"},
		{`{"station":"p-brdo","latitude":5061234}`, "ne u metrima"},
		{`{"station":"p-brdo","longitude":-181}`, "između −180 i 180"},
		{`{"station":"p-brdo","stationing":"  "}`, "ništa ne briše"},
		{`{"station":"p-brdo","review_note":"` + strings.Repeat("a", 301) + `"}`, "najviše 300 znakova"},
		{`{"station":"p-brdo","watercourse_code":"nema-je"}`, "list_watercourses"},
		{`{"station":"nema-je","stationing":"x"}`, "nema"},
		{`{"station":"p-brdo","confirm":true}`, "bez proposal"},
		{`{"station":"p-brdo","proposal":"p-x"}`, "confirm=true"},
		{`{"proposal":"p-nepoznat","confirm":true}`, "ne vrijedi"},
		{`{"station":"p-brdo","stationing":5}`, ""},
	} {
		if _, err := pozoviUpis[PrijedlogLetveJa](t, s, admin, slucaj.ulaz); err == nil || !strings.Contains(err.Error(), slucaj.poruka) {
			t.Errorf("%s: %v", slucaj.ulaz, err)
		}
	}

	// istekao prijedlog
	p, err := pozoviUpis[PrijedlogLetveJa](t, s, admin, `{"station":"p-brdo","stationing":"rkm 2+000"}`)
	if err != nil {
		t.Fatal(err)
	}
	sad = sad.Add(TrajanjePrijedloga)
	if _, err := pozoviUpis[UpisLetveJa](t, s, admin, `{"proposal":"`+p.Proposal+`","confirm":true}`); !errors.Is(err, ErrPrijedlog) {
		t.Errorf("istekao: %v", err)
	}

	// letva se promijenila između prijedloga i potvrde
	p, err = pozoviUpis[PrijedlogLetveJa](t, s, admin, `{"station":"p-brdo","stationing":"rkm 3+000"}`)
	if err != nil {
		t.Fatal(err)
	}
	st := o.letvaIzBaze(t, o.brdo.ID)
	st.Stationing = "rkm 9+000"
	if err := o.letve.UpdateStation(ctx, admin.Perms, st); err != nil {
		t.Fatal(err)
	}
	if _, err := pozoviUpis[UpisLetveJa](t, s, admin, `{"proposal":"`+p.Proposal+`","confirm":true}`); err == nil ||
		!strings.Contains(err.Error(), "promijenila otkad je prijedlog složen") {
		t.Errorf("promijenjena letva: %v", err)
	}
	// drugi ključ istog korisnika ne potvrđuje tuđi prijedlog
	p, err = pozoviUpis[PrijedlogLetveJa](t, s, admin, `{"station":"p-brdo","stationing":"rkm 4+000"}`)
	if err != nil {
		t.Fatal(err)
	}
	drugi := admin
	drugi.KljucID = uuid.NewString()
	if _, err := pozoviUpis[UpisLetveJa](t, s, drugi, `{"proposal":"`+p.Proposal+`","confirm":true}`); !errors.Is(err, ErrPrijedlog) {
		t.Errorf("drugi ključ: %v", err)
	}
}

func TestTragUpisaLetve(t *testing.T) {
	var nista *UpisLetveJa
	if nista.Trag() != "" || (&UpisLetveJa{Code: "p-x"}).Trag() != "" {
		t.Error("prazan upis ima trag")
	}
}

func TestUpdateStationUpozorenja(t *testing.T) {
	bezPraga := &models.Station{ReviewNote: "stara"}
	da, ne := true, false
	sirina := 45.0
	if u := upozorenjaLetve(bezPraga, ulazLetve{NeedsReview: &ne, Latitude: &sirina}); len(u) != 2 ||
		!strings.Contains(u[0], "ostavlja uključenom") || !strings.Contains(u[1], "samo jedna koordinata") {
		t.Errorf("bez praga %v", u)
	}
	cm := 300
	sPragom := &models.Station{Regular: models.Threshold{Cm: &cm}}
	napomena := "provjeri kotu"
	if u := upozorenjaLetve(sPragom, ulazLetve{ReviewNote: &napomena}); len(u) != 1 || !strings.Contains(u[0], "needs_review=true") {
		t.Errorf("napomena bez pregleda %v", u)
	}
	if u := upozorenjaLetve(sPragom, ulazLetve{NeedsReview: &da, ReviewNote: &napomena}); len(u) != 0 {
		t.Errorf("uključen pregled %v", u)
	}
	// pregled bez napomene na letvi s pragom kartica ne spremi: prijedlog
	// nema promjene, a upozorenje kaže zašto
	if u := upozorenjaLetve(sPragom, ulazLetve{NeedsReview: &da}); len(u) != 1 || !strings.Contains(u[0], "review_note") {
		t.Errorf("pregled bez napomene %v", u)
	}
	if p := promjeneLetve(sPragom, ulazLetve{NeedsReview: &da}, nil); len(p) != 0 {
		t.Errorf("pregled bez napomene mijenja %+v", p)
	}
	if n := bezPromjeneLetve(sPragom, ulazLetve{NeedsReview: &da}); !strings.Contains(n, "bez napomene") {
		t.Errorf("bez promjene uz traženi pregled: %q", n)
	}
	if n := bezPromjeneLetve(sPragom, ulazLetve{}); !strings.Contains(n, "već ima te podatke") {
		t.Errorf("bez promjene: %q", n)
	}
}

// Pregled i napomena u prijedlogu su ono što kartica stvarno spremi;
// napomenu koju je napisao čovjek alat ne gasi
func TestUpdateStationPregled(t *testing.T) {
	ctx := context.Background()
	da, ne := true, false
	cm := 300
	prag := models.Threshold{Cm: &cm}
	for _, s := range []struct {
		ime      string
		st       models.Station
		u        ulazLetve
		promjene string
	}{
		{"bez praga ostaje uključen", models.Station{NeedsReview: true, ReviewNote: service.BezPragovaNapomena},
			ulazLetve{NeedsReview: &ne}, ""},
		{"s pragom gasi i napomenu programa", models.Station{NeedsReview: true, ReviewNote: service.BezPragovaNapomena, Regular: prag},
			ulazLetve{NeedsReview: &ne}, "needs_review:da→ne review_note:" + service.BezPragovaNapomena + "→"},
		{"s pragom gasi i staru napomenu programa", models.Station{NeedsReview: true, ReviewNote: "nijedan prag nije zapisan u centimetrima — faza obrane se ne računa automatski", Regular: prag},
			ulazLetve{NeedsReview: &ne}, "needs_review:da→ne review_note:nijedan prag nije zapisan u centimetrima — faza obrane se ne računa automatski→"},
		{"uključi s napomenom", models.Station{Regular: prag}, ulazLetve{NeedsReview: &da, ReviewNote: ptr(" provjeri ")},
			"needs_review:ne→da review_note:→provjeri"},
		{"napomena bez pregleda se ne sprema", models.Station{Regular: prag}, ulazLetve{ReviewNote: ptr("provjeri")}, ""},
	} {
		izm, err := IzvoriUpisa{}.izmjenaLetve(ctx, &s.st, s.u)
		if err != nil {
			t.Fatalf("%s: %v", s.ime, err)
		}
		var got []string
		for _, p := range izm.Promjene {
			got = append(got, p.Field+":"+p.Old+"→"+p.New)
		}
		if strings.Join(got, " ") != s.promjene {
			t.Errorf("%s: %q", s.ime, strings.Join(got, " "))
		}
	}
	covjek := models.Station{Name: "Brdo", NeedsReview: true, ReviewNote: "kota sumnjiva", Regular: prag}
	if _, err := (IzvoriUpisa{}).izmjenaLetve(ctx, &covjek, ulazLetve{NeedsReview: &ne}); err == nil ||
		!strings.Contains(err.Error(), "upisao operater") ||
		!strings.Contains(err.Error(), "na kartici letve") || !strings.Contains(err.Error(), "kota sumnjiva") {
		t.Errorf("napomena operatera: %v", err)
	}
	if _, err := (IzvoriUpisa{}).izmjenaLetve(ctx, &covjek, ulazLetve{NeedsReview: &da}); err != nil {
		t.Errorf("uključen pregled uz napomenu čovjeka: %v", err)
	}
}

func ptr(s string) *string { return &s }

// greskaLetve vraća grešku pri upisu, za poruke o napola upisanom
type greskaLetve struct {
	letva, voda error
	provjera    error
}

func (g greskaLetve) ProvjeriIzmjenu(*models.UserPermissions, *models.Station) error {
	return g.provjera
}
func (g greskaLetve) UpdateStation(context.Context, *models.UserPermissions, *models.Station) error {
	return g.letva
}
func (g greskaLetve) SetStationWatercourse(context.Context, *models.UserPermissions, string, string) error {
	return g.voda
}

func TestUpdateStationGreskeUpisa(t *testing.T) {
	o := novaOkolinaRegistara(t)
	k := upisniKorisnik(korisnik("admin", true))
	ctx := context.Background()
	for _, slucaj := range []struct {
		g      greskaLetve
		ulaz   string
		poruka string
	}{
		{greskaLetve{letva: errors.New("baza je zaključana")}, `{"station":"p-brdo","stationing":"rkm 1+000"}`, "nije spremljena: baza je zaključana"},
		{greskaLetve{voda: errors.New("baza je zaključana")}, `{"station":"p-brdo","watercourse_code":"p-ravna"}`, "Ništa nije upisano"},
		{greskaLetve{voda: errors.New("baza je zaključana")}, `{"station":"p-brdo","stationing":"rkm 1+000","watercourse_code":"p-ravna"}`, "jesu upisane"},
	} {
		s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza), Alati: AlatiUpisa(IzvoriUpisa{Letve: o.letve,
			Vode: o.vode, Uredjivanje: slucaj.g, VodaLetve: slucaj.g})})
		if err != nil {
			t.Fatal(err)
		}
		p, err := pozoviUpis[PrijedlogLetveJa](t, s, k, slucaj.ulaz)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pozoviUpis[UpisLetveJa](t, s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`); err == nil ||
			!strings.Contains(err.Error(), slucaj.poruka) {
			t.Errorf("%s: %v", slucaj.ulaz, err)
		}
		// u zapisu poziva je ono što je ipak upisano, ili oznaka prijedloga kad ništa nije
		var ulaz string
		if err := o.baza.QueryRow(`SELECT ulaz FROM pomocnik_pozivi ORDER BY id DESC LIMIT 1`).Scan(&ulaz); err != nil {
			t.Fatal(err)
		}
		if napola := strings.Contains(slucaj.poruka, "jesu upisane"); napola != strings.HasPrefix(ulaz, "update_station p-brdo: stationing") {
			t.Errorf("%s: trag %q", slucaj.ulaz, ulaz)
		}
	}
	// letva je u međuvremenu obrisana
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza), Alati: AlatiUpisa(IzvoriUpisa{Letve: o.letve,
		Vode: o.vode, Uredjivanje: o.letve, VodaLetve: o.vode})})
	if err != nil {
		t.Fatal(err)
	}
	p, err := pozoviUpis[PrijedlogLetveJa](t, s, k, `{"station":"p-kanal","stationing":"rkm 1+000"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.letve.DeleteStation(ctx, k.Perms, o.kanal.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pozoviUpis[UpisLetveJa](t, s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`); err == nil {
		t.Error("upis na obrisanu letvu")
	}
}

func imaAlat(alati []Alat, ime string) bool {
	for _, a := range alati {
		if a.Ime == ime {
			return true
		}
	}
	return false
}

// Dvosmislena stacionaža (tri znamenke iza točke, npr. „rkm 12.500”) odbija se
// istom provjerom i porukom kao obrazac letve; jasni zapisi i već spremljen
// zapis prolaze kao dosad.
func TestUpdateStationDvosmislenaStacionaza(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisUpisa(t, nil)
	k := upisniKorisnik(korisnik("admin", true))

	for _, slucaj := range []struct {
		zapis, zeli string
	}{
		{"rkm 12.500", "U polju „Stacionaža” piše „rkm 12.500”, a ne zna se je li to „rkm 12,5” ili „rkm 12500”. Upiši kilometar na jedan od ta dva načina."},
		{"km 100.000", "U polju „Stacionaža” piše „km 100.000”, a ne zna se je li to „km 100” ili „km 100000”. Upiši kilometar na jedan od ta dva načina."},
		{"ušće u Ravnu, rkm 1.424.", "a ne zna se je li to „rkm 1,424” ili „rkm 1424”"},
	} {
		_, err := pozoviUpis[PrijedlogLetveJa](t, s, k, `{"station":"p-brdo","stationing":"`+slucaj.zapis+`"}`)
		if err == nil {
			t.Fatalf("%q: očekivao grešku, a prijedlog je prošao", slucaj.zapis)
		}
		var gu *GreskaUpita
		if !errors.As(err, &gu) {
			t.Fatalf("%q: nije GreskaUpita: %v", slucaj.zapis, err)
		}
		if !strings.Contains(err.Error(), slucaj.zeli) {
			t.Errorf("%q: poruka %q ne sadrži %q", slucaj.zapis, err.Error(), slucaj.zeli)
		}
	}

	for _, jasan := range []string{"rkm 12+500", "rkm 12,5", "rkm 12500", "rkm 19.1", "rkm 0.620"} {
		p, err := pozoviUpis[PrijedlogLetveJa](t, s, k, `{"station":"p-brdo","stationing":"`+jasan+`"}`)
		if err != nil || p.Proposal == "" {
			t.Errorf("jasan zapis %q: %+v, %v", jasan, p, err)
		}
	}

	// već spremljen zapis ostaje dok ga nitko ne mijenja
	st := o.letvaIzBaze(t, o.brdo.ID)
	st.Stationing = "rkm 12.500"
	if err := o.letve.UpdateStation(context.Background(), k.Perms, st); err != nil {
		t.Fatal(err)
	}
	if p, err := pozoviUpis[PrijedlogLetveJa](t, s, k, `{"station":"p-brdo","stationing":"rkm 12.500","latitude":45.5}`); err != nil || len(p.Changes) != 1 {
		t.Errorf("već spremljen zapis uz drugu izmjenu: %+v, %v", p, err)
	}
}
