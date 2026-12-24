package web

import (
	"bytes"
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

// Ovjeren list ne ovjerava se ponovno. Dvostruki klik rukovoditeljice ili
// zahtjev njezine zamjenice ne dopisuje novi blok ovjere u izvornik (koji
// putuje razmjenom), nego samo kaže tko je i kad list ovjerio. Osobe su
// izmišljene: vodočuvar Pero Perić, rukovoditeljica Ana Anić, zamjenica
// Iva Ivić.
func TestOvjerenListSeNeOvjeravaPonovno(t *testing.T) {
	o := novaOkolinaDnevnika(t)
	o.mux.HandleFunc("POST /vodocuvar/{id}/radnja", o.vodH.HandleRadnja)
	ctx := context.Background()

	p, bp := "P", 1
	iva := &models.User{ID: uuid.New(), Username: "iivic", FullName: "Iva Ivić", IsActive: true}
	if err := repository.NewUserRepository(o.baza, o.rec).CreateUser(iva, &models.Duty{Title: "Zamjenica rukovoditeljice BP 1",
		Role: models.RoleAreaDeputy, ScopeType: models.ScopeArea, SectorID: &p, AreaID: &bp, IsPrimary: true}); err != nil {
		t.Fatal(err)
	}

	dan, err := time.ParseInLocation("2006-01-02", danZaTest(0), models.Zagreb)
	if err != nil {
		t.Fatal(err)
	}
	predano := time.Now()
	l := &models.VodocuvarskiList{UserID: o.vodocuvar.ID.String(), Ime: "Pero Perić", Sektor: "P", AreaID: 1, Datum: dan, Broj: 3,
		Od: "07:00", Do: "15:00", Opis: "obilazak nasipa", PredanoAt: &predano}
	if err := o.repo.Save(ctx, l); err != nil {
		t.Fatal(err)
	}
	if err := o.vodH.izvornikPredaje(ctx, o.vod, l, nil, time.Now()); err != nil {
		t.Fatal(err)
	}

	ovjeri := func(u *models.User) url.Values {
		t.Helper()
		w := o.zovi(t, u, http.MethodPost, "/vodocuvar/"+l.ID+"/radnja", url.Values{"radnja": {"ovjeri"}})
		loc, err := url.Parse(w.Header().Get("Location"))
		if w.Code != http.StatusSeeOther || err != nil {
			t.Fatalf("ovjera (%s): %d, %v", u.FullName, w.Code, err)
		}
		return loc.Query()
	}
	izvornik := func() *models.IzvornikLista {
		t.Helper()
		iz, err := o.repo.GetIzvornik(ctx, l.ID)
		if err != nil || iz == nil || len(iz.PDF) == 0 {
			t.Fatalf("izvornik lista: %+v, %v", iz, err)
		}
		return iz
	}

	predaja := izvornik()
	if q := ovjeri(o.rukovodi); q.Get("error") != "" || !strings.Contains(q.Get("success"), "ovjeren") {
		t.Fatalf("prva ovjera: %v", q)
	}
	ovjera := izvornik()
	if !bytes.HasPrefix(ovjera.PDF, predaja.PDF) || len(ovjera.PDF) == len(predaja.PDF) {
		t.Fatal("prva ovjera nije dopisana na izvornik predaje")
	}
	prvi, err := o.repo.Get(ctx, l.ID)
	if err != nil || prvi == nil || !prvi.Potvrden() {
		t.Fatalf("list nije ovjeren: %+v, %v", prvi, err)
	}
	prva := "Ana Anić, " + prvi.PotvrdenoAt.In(models.Zagreb).Format("2. 1. 2006. u 15:04")

	// dvostruki klik i zamjenica: obavijest s imenom i vremenom prve ovjere
	for _, u := range []*models.User{o.rukovodi, iva} {
		q := ovjeri(u)
		if q.Get("error") != "" || !strings.Contains(q.Get("success"), "već ovjeren") || !strings.Contains(q.Get("success"), prva) {
			t.Errorf("ponovna ovjera (%s): %v", u.FullName, q)
		}
	}
	// vodočuvar ne ovjerava, ni ovjeren list
	if q := ovjeri(o.vodocuvar); q.Get("error") == "" {
		t.Errorf("vodočuvar ovjerava vlastiti ovjeren list: %v", q)
	}

	if iz := izvornik(); iz.Sazetak != ovjera.Sazetak || !bytes.Equal(iz.PDF, ovjera.PDF) {
		t.Errorf("ponovna ovjera promijenila je izvornik: %d bajtova, a bilo je %d", len(iz.PDF), len(ovjera.PDF))
	}
	if nakon, err := o.repo.Get(ctx, l.ID); err != nil || nakon == nil || nakon.PotvrdioID != o.rukovodi.ID.String() || nakon.Potvrdio != "Ana Anić" || !nakon.PotvrdenoAt.Equal(*prvi.PotvrdenoAt) {
		t.Errorf("ponovna ovjera promijenila je list: %+v, %v", nakon, err)
	}
}
