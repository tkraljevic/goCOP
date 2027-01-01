package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Dva lista istog vodočuvara u istoj godini s istim rednim brojem (nastala na
// dva nepovezana računala): upozorenje u knjizi i na listu vide osoba koja
// knjigu vodi i osoba koja je ovjerava, s brojem i oba lista. Brojevi se ne
// mijenjaju i ovjera nije zapriječena. Osoba koja knjigu samo čita ne vidi
// upozorenje, a isti broj u drugoj godini ni nacrti bez broja ne dižu uzbunu.
func TestIstiBrojeviListovaVodocuvara(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	o.mux.HandleFunc("POST /vodocuvar/{id}/radnja", o.vodH.HandleRadnja)
	ctx := context.Background()
	sektor := "P"
	userRepo := repository.NewUserRepository(o.baza, o.rec)
	citac := &models.User{ID: uuid.New(), Username: "operater", FullName: "Luka Lukić", IsActive: true}
	if err := userRepo.CreateUser(citac, &models.Duty{Title: "Dežurni operater u COP-u", Role: models.RoleOperator, ScopeType: models.ScopeSector, SectorID: &sektor, IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	citac, err := userRepo.GetUserByID(citac.ID)
	if err != nil {
		t.Fatal(err)
	}

	dan1 := time.Date(2026, time.May, 4, 0, 0, 0, 0, models.Zagreb)
	dan2 := time.Date(2026, time.May, 5, 0, 0, 0, 0, models.Zagreb)
	prosla := time.Date(2025, time.May, 4, 0, 0, 0, 0, models.Zagreb)
	spremi := func(datum time.Time, broj int, predan bool) *models.VodocuvarskiList {
		t.Helper()
		l := &models.VodocuvarskiList{
			ID: uuid.Must(uuid.NewV7()).String(), UserID: o.vodocuvar.ID.String(), Ime: "Pero Perić",
			Sektor: "P", AreaID: 1, Datum: datum, Broj: broj, Od: "07:00", Do: "15:00", Opis: "obilazak dionice",
		}
		if predan {
			kad := datum.Add(15 * time.Hour)
			l.PredanoAt = &kad
		}
		if err := o.repo.Save(ctx, l); err != nil {
			t.Fatal(err)
		}
		return l
	}

	prvi := spremi(dan1, 14, true)
	drugi := spremi(dan2, 14, true)
	// isti broj u drugoj godini i dva nacrta bez broja ne smiju dići upozorenje
	proslogodisnji := spremi(prosla, 14, true)
	spremi(time.Date(2026, time.May, 6, 0, 0, 0, 0, models.Zagreb), 0, false)
	spremi(time.Date(2026, time.May, 7, 0, 0, 0, 0, models.Zagreb), 0, false)

	// vodočuvar koji vodi knjigu vidi upozorenje u svojoj knjizi i na oba lista
	mojPopis := o.zovi(t, o.vodocuvar, http.MethodGet, "/vodocuvar?godina=2026", nil).Body.String()
	for _, mora := range []string{"U knjizi su listovi s istim brojem", "broj 14", `href="/vodocuvar/` + prvi.ID + `">4. 5. 2026.</a>`, `href="/vodocuvar/` + drugi.ID + `">5. 5. 2026.</a>`} {
		if !strings.Contains(mojPopis, mora) {
			t.Errorf("moja knjiga bez %q", mora)
		}
	}
	mojProsla := o.zovi(t, o.vodocuvar, http.MethodGet, "/vodocuvar?godina=2025", nil).Body.String()
	if strings.Contains(mojProsla, "U knjizi su listovi s istim brojem") {
		t.Error("prošla godina bez duplikata pokazuje upozorenje")
	}

	// rukovoditeljica koja ovjerava vidi upozorenje u knjizi i na stranici lista
	rukovodiPopis := o.zovi(t, o.rukovodi, http.MethodGet, "/vodocuvar?godina=2026", nil).Body.String()
	for _, mora := range []string{"U knjizi su listovi s istim brojem", "isti broj lista", "broj 14", `href="/vodocuvar/` + prvi.ID + `">4. 5. 2026.</a>`, `href="/vodocuvar/` + drugi.ID + `">5. 5. 2026.</a>`} {
		if !strings.Contains(rukovodiPopis, mora) {
			t.Errorf("knjige rukovoditeljice bez %q", mora)
		}
	}
	listStranica := o.zovi(t, o.rukovodi, http.MethodGet, "/vodocuvar/"+prvi.ID, nil).Body.String()
	for _, mora := range []string{"Isti broj lista (14)", `href="/vodocuvar/` + drugi.ID + `">list od 5. 5. 2026.</a>`} {
		if !strings.Contains(listStranica, mora) {
			t.Errorf("stranica lista rukovoditeljici bez %q", mora)
		}
	}
	if strings.Contains(o.zovi(t, o.rukovodi, http.MethodGet, "/vodocuvar/"+proslogodisnji.ID, nil).Body.String(), "Isti broj lista") {
		t.Error("list iz prošle godine bez duplikata pokazuje upozorenje")
	}

	// osoba koja knjigu samo čita (dežurni operater u COP-u) ne vidi upozorenje
	citacPopis := o.zovi(t, citac, http.MethodGet, "/vodocuvar?godina=2026", nil).Body.String()
	if strings.Contains(citacPopis, "U knjizi su listovi s istim brojem") || strings.Contains(citacPopis, "isti broj lista") {
		t.Error("čitatelj koji ne vodi ni ne ovjerava knjigu vidi upozorenje o istom broju")
	}
	citacList := o.zovi(t, citac, http.MethodGet, "/vodocuvar/"+prvi.ID, nil).Body.String()
	if strings.Contains(citacList, "Isti broj lista") {
		t.Error("čitatelj koji ne vodi ni ne ovjerava vidi upozorenje na listu")
	}

	// ovjera ostaje dopuštena i brojevi se ne mijenjaju
	loc := mustUnescape(o.zovi(t, o.rukovodi, http.MethodPost, "/vodocuvar/"+prvi.ID+"/radnja", url.Values{"radnja": {"ovjeri"}, "bez_predaje": {"1"}}).Header().Get("Location"))
	if strings.Contains(loc, "error=") {
		t.Fatalf("ovjera lista s istim brojem je odbijena: %s", loc)
	}
	p1, err := o.repo.Get(ctx, prvi.ID)
	if err != nil || p1 == nil || !p1.Potvrden() || p1.Broj != 14 {
		t.Fatalf("prvi list nakon ovjere: %+v %v", p1, err)
	}
	p2, err := o.repo.Get(ctx, drugi.ID)
	if err != nil || p2 == nil || p2.Broj != 14 {
		t.Fatalf("drugi list nakon ovjere prvog: %+v %v", p2, err)
	}

	// greška čitanja istih brojeva ne prešućuje se nego ide u Neprocitano
	d := VodocuvarPageData{}
	d.procitajIsteBrojeve(prekinutiZahtjev(t), o.vod, dozvole(t, o, o.rukovodi))
	if len(d.Neprocitano) != 1 || d.Neprocitano[0] != istiBrojeviNisuProcitani {
		t.Errorf("nepročitani isti brojevi na popisu: %q", d.Neprocitano)
	}
	dList := VodocuvarPageData{List: prvi, CurrentUser: o.rukovodi}
	dList.procitajUzList(prekinutiZahtjev(t), o.vod, dozvole(t, o, o.rukovodi))
	if !strings.Contains(dList.ErrorMessage, istiBrojeviNisuProcitani) {
		t.Errorf("nepročitani isti brojevi na stranici lista: %q", dList.ErrorMessage)
	}
}
