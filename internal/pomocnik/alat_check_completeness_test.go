package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// potpunostOkoline dodaje okolini registara letvu Bezprag (s kotom nule i
// stacionažom, bez pragova) na novoj dionici P.91.3 s neporavnanim
// prijepisom, i vodu Ucrtana s tokom na karti
func potpunostOkoline(t *testing.T) *okolinaRegistara {
	t.Helper()
	o := novaOkolinaRegistara(t)
	ctx := context.Background()
	if err := repository.NewWatercourseRepository(o.baza, o.knjiga).CreateWatercourse(ctx, &models.Watercourse{
		Code: "p-ucrtana", Name: "Ucrtana", OfficialName: "potok Ucrtana", Kind: "potok",
		Geometry: `{"type":"FeatureCollection","features":[]}`}); err != nil {
		t.Fatal(err)
	}
	bez := o.postaja(t, repository.NewStationRepository(o.baza, o.knjiga), models.Station{Code: "p-bezprag", Name: "Bezprag",
		Watercourse: "Ucrtana", WatercourseCode: "p-ucrtana", Stationing: "rkm 3+200", ZeroDatumNew: new(88.5)})
	if err := repository.NewSectionRepository(o.baza, o.knjiga).SaveSection(ctx, &models.Section{Code: "P.91.3", AreaID: 91,
		Parts: []models.SectionPart{{Seq: 1, WatercourseCode: "p-ucrtana", Unaligned: true, StationIDs: []string{bez.ID.String()},
			Embankments: []models.PartEmbankment{{Name: "Ustava Ravnica", StructureID: o.ustava.ID.String()}}}}}); err != nil {
		t.Fatal(err)
	}
	return o
}

// nedostatak je vrsta iz odgovora po ključu
func nedostatak(t *testing.T, out PotpunostJa, vrsta string) NedostatakJa {
	t.Helper()
	for _, n := range out.Gaps {
		if n.Kind == vrsta {
			return n
		}
	}
	t.Fatalf("nema vrste %s u %+v", vrsta, out.Gaps)
	return NedostatakJa{}
}

// Sektor P iz okoline (sve izmišljeno): letve bez kote nule i stacionaže,
// neucrtani objekti, objekti i vode bez podataka, dionice bez nasipa i
// letve, neporavnan prijepis i letva dionice
// bez pragova. Svaka vrsta je u odgovoru, i kad je nema.
func TestCheckCompletenessSektor(t *testing.T) {
	o := potpunostOkoline(t)
	s := o.servisPomocnika(t)
	out := pozovi[PotpunostJa](t, s, korisnik("preglednik", false, preglednikSektora()), "check_completeness", `{"sector":"p"}`)

	if out.Scope != "sektor P" || out.Checked.Sections != 4 || out.Checked.Stations != 3 || out.Checked.Structures != 6 ||
		out.Checked.Watercourses != 3 || len(out.Gaps) != len(redNedostataka) {
		t.Fatalf("opseg %+v", out)
	}
	za := func(vrsta string, broj int) NedostatakJa {
		t.Helper()
		n := nedostatak(t, out, vrsta)
		if n.Count != broj || len(n.Examples) != broj || n.Label == "" {
			t.Errorf("%s: %d primjera od %d, treba %d (%+v)", vrsta, len(n.Examples), n.Count, broj, n)
		}
		return n
	}
	if n := za(nemaKoteNule, 2); n.Examples[0].Name != "Brdo" || !strings.HasSuffix(n.Examples[0].FixPage, "/edit") {
		t.Errorf("bez kote nule %+v", n)
	}
	if n := za(nemaPragova, 1); n.Examples[0].Name != "Bezprag" || !strings.Contains(n.Examples[0].Detail, "P.91.3") {
		t.Errorf("bez pragova %+v", n)
	}
	za(nemaStacionaze, 2)
	za(nemaVodeLetve, 2)
	if n := za(nijeNaProfilu, 1); n.Examples[0].Name != "Bezprag" || !strings.Contains(n.Examples[0].Detail, "mBf") {
		t.Errorf("izvan profila %+v", n)
	}
	za(nemaGeometrije, 6)
	za(nemaVodeObjekta, 4)
	if n := za(nemaToka, 2); n.Examples[0].FixPage != "/watercourses/"+n.Examples[0].Code+"/edit" {
		t.Errorf("voda bez toka %+v", n)
	}
	if n := za(nemaNasipa, 2); n.Examples[0].FixPage != "/sections/"+n.Examples[0].Code+"/edit" {
		t.Errorf("dionica bez nasipa %+v", n)
	}
	za(poddionicaBezLetve, 2)
	if n := za(neporavnanPrijepis, 1); n.Examples[0].Name != "P.91.3, poddionica 1" {
		t.Errorf("neporavnan %+v", n)
	}
	if out.Total != 25 || !strings.Contains(out.Note, "Privitkom 1") {
		t.Errorf("ukupno %d, %q", out.Total, out.Note)
	}
}

// Područje 92 uzima i letvu koju prati; dionica samo svoje letve i
// objekte upisane na nju; opseg bez dionica to kaže.
func TestCheckCompletenessPodrucjeIDionica(t *testing.T) {
	o := potpunostOkoline(t)
	s := o.servisPomocnika(t)
	k := korisnik("preglednik", false, preglednikSektora())
	p := pozovi[PotpunostJa](t, s, k, "check_completeness", `{"area":92}`)
	if p.Scope != "branjeno područje 92" || p.Checked.Sections != 1 || p.Checked.Stations != 1 || nedostatak(t, p, nemaKoteNule).Examples[0].Name != "Brdo" {
		t.Errorf("područje 92 %+v", p)
	}
	d := pozovi[PotpunostJa](t, s, k, "check_completeness", `{"section":"p.91.3"}`)
	if d.Scope != "dionica P.91.3" || d.Checked.Sections != 1 || d.Checked.Stations != 1 || d.Checked.Structures != 1 ||
		nedostatak(t, d, nemaKoteNule).Count != 0 || nedostatak(t, d, nemaToka).Count != 1 || nedostatak(t, d, nemaPragova).Count != 1 {
		t.Errorf("dionica P.91.3 %+v", d)
	}
	prazno := pozovi[PotpunostJa](t, s, k, "check_completeness", `{"sector":"Q"}`)
	if prazno.Checked.Sections != 0 || prazno.Total != 0 || !strings.Contains(prazno.Note, "nema dionica") {
		t.Errorf("sektor bez dionica %+v", prazno)
	}
}

// Bez opsega, s dva opsega i s nepoznatom dionicom je greška upita.
func TestCheckCompletenessGreske(t *testing.T) {
	o := potpunostOkoline(t)
	s := o.servisPomocnika(t)
	k := korisnik("preglednik", false, preglednikSektora())
	for _, ulaz := range []string{`{}`, `{"sector":"P","area":91}`, `{"section":"P.99.9"}`} {
		_, err := s.Pozovi(context.Background(), k, "check_completeness", json.RawMessage(ulaz), "test")
		var g *GreskaUpita
		if !errors.As(err, &g) {
			t.Errorf("%s: %v", ulaz, err)
		}
	}
	errProbe := errors.New("izmišljena greška")
	for ime, pokvari := range map[string]func(*IzvoriRegistara){
		"letve":   func(iz *IzvoriRegistara) { iz.Letve = lazneLetve{popis: errProbe} },
		"objekti": func(iz *IzvoriRegistara) { iz.Objekti = lazniObjekti{err: errProbe} },
		"vode":    func(iz *IzvoriRegistara) { iz.Vode = lazneVode{err: errProbe} },
	} {
		iz := o.izvori()
		pokvari(&iz)
		if _, err := alatCheckCompleteness(iz).Izvedi(context.Background(), k, json.RawMessage(`{"sector":"P"}`)); !errors.Is(err, errProbe) {
			t.Errorf("%s: %v", ime, err)
		}
	}
}

// lazniObjekti i lazne vode javljaju zadanu grešku
type lazniObjekti struct{ err error }

func (l lazniObjekti) List(context.Context, string, int, string, string) ([]models.Structure, error) {
	return nil, l.err
}
func (l lazniObjekti) Get(context.Context, uuid.UUID) (*models.Structure, error) { return nil, l.err }
func (l lazniObjekti) Sklop(_ context.Context, st *models.Structure) (*models.Structure, []models.Structure) {
	return st, nil
}

type lazneVode struct{ err error }

func (l lazneVode) ListWatercourses(context.Context, string, string, bool) ([]models.Watercourse, error) {
	return nil, l.err
}

// Puno nedostataka: po vrsti najviše 10 primjera, a kad ni to ne stane u
// granicu odgovora, manje, uz truncated
func TestPotpunostVelicina(t *testing.T) {
	skup := skupNedostataka{}
	for _, vrsta := range redNedostataka {
		for range 30 {
			skup.dodaj(vrsta, PrimjerJa{Name: strings.Repeat("Dugo ime letve ", 3), Code: vrsta, Detail: strings.Repeat("opis ", 5),
				FixPage: "/stations/" + uuid.NewString() + "/edit"})
		}
	}
	out := PotpunostJa{Scope: "sektor P", Checked: ProvjerenoJa{Sections: 1}}
	sad := time.Date(2026, 12, 9, 12, 0, 0, 0, models.Zagreb)
	slozi(&out, skup, sad)
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	n := len(out.Gaps[0].Examples)
	if len(uzDane(b, sad)) > najviseBajtovaPotpunost || n == 0 || n >= primjeraPotpunosti || !out.Gaps[0].Truncated ||
		out.Gaps[0].Count != 30 || out.Total != 30*len(redNedostataka) {
		t.Errorf("%d bajtova, %d primjera, %+v", len(b), n, out.Gaps[0].Count)
	}
	malo := PotpunostJa{Checked: ProvjerenoJa{Sections: 1}}
	slozi(&malo, skupNedostataka{nemaToka: {{Name: "Ravna"}}}, sad)
	if nedostatak(t, malo, nemaToka).Count != 1 || nedostatak(t, malo, nemaNasipa).Examples == nil || malo.Total != 1 {
		t.Errorf("malo %+v", malo)
	}
	nista := PotpunostJa{Checked: ProvjerenoJa{Sections: 2}}
	slozi(&nista, skupNedostataka{}, sad)
	if !strings.HasPrefix(nista.Note, "Ništa od provjerenog") {
		t.Errorf("ništa ne nedostaje: %q", nista.Note)
	}
}

// Pravila za letvu: akumulacija bez kote, „nkm” kanala i kota u mBf nisu
// nedostatak; riječni kilometar s kotom u drugom sustavu jest
func TestNedostaciLetve(t *testing.T) {
	kota, mBf := 90.5, "mBf"
	puna := models.Station{Stationing: "rkm 1+000", WatercourseCode: "p-ravna", ZeroDatum: &kota}
	for _, s := range []struct {
		ime   string
		st    models.Station
		vrste []string
	}{
		{"prazna", models.Station{}, []string{nemaKoteNule, nemaStacionaze, nemaVodeLetve}},
		{"puna", puna, nil},
		{"akumulacija", models.Station{Code: "gvb-izmisljena", Stationing: "rkm 2+000", WatercourseCode: "p-ravna"}, nil},
		{"kota nad morem", models.Station{Code: "izmisljena-brana", KotaNM: true, Stationing: "rkm 3+000", WatercourseCode: "p-ravna"}, nil},
		{"kanal nkm", models.Station{Stationing: "nkm 19,55", WatercourseCode: "p-ravna", ZeroDatumBaltic: &kota}, nil},
		{"potok pkm", models.Station{Stationing: "pkm 23,37", WatercourseCode: "p-potok", ZeroDatum: &kota}, nil},
		{"baltički mBf", models.Station{Stationing: "rkm 1+000", WatercourseCode: "p-ravna", ZeroDatumBaltic: &kota,
			ZeroDatumBalticSystem: mBf}, nil},
		{"druga kota", models.Station{Stationing: "rkm 1+000", WatercourseCode: "p-ravna", ZeroDatumNew: &kota},
			[]string{nijeNaProfilu}},
		{"bez registra", models.Station{Stationing: "rkm 1+000", ZeroDatum: &kota}, []string{nemaVodeLetve}},
	} {
		if got := nedostaciLetve(s.st); !slices.Equal(got, s.vrste) {
			t.Errorf("%s: %v, treba %v", s.ime, got, s.vrste)
		}
	}
	if detaljiLetve[nijeNaProfilu] == "" {
		t.Error("letva izvan profila bez objašnjenja")
	}
}
