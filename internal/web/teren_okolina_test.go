package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/sadrzaj"
	"gocop/internal/service"
)

// okolinaTerena je cijeli poslužitelj s dnevnikom, prijavama i skladištem u
// izmišljenom sektoru P, za ono što se radi na mobitelu na terenu. Zahtjevi idu
// kroz prijavu sesijom, kao iz preglednika.
type okolinaTerena struct {
	*okolinaSastavljaca
	posluzitelj *Server
	rec         *ledger.Recorder
	mts         *service.MtsService
	skladiste   *models.Skladiste
}

func novaOkolinaTerena(t *testing.T) *okolinaTerena {
	t.Helper()
	o := &okolinaTerena{okolinaSastavljaca: novaOkolinaSastavljaca(t)}
	spremiste, err := sadrzaj.Otvori(filepath.Join(t.TempDir(), "sadrzaj.db"))
	if err != nil {
		t.Fatal(err)
	}
	prije := repository.Spremiste()
	repository.SetSpremiste(spremiste)
	t.Cleanup(func() {
		repository.SetSpremiste(prije)
		if err := spremiste.Zatvori(); err != nil {
			t.Error(err)
		}
	})

	o.rec = ledger.New(o.baza, "test")
	ustroj := repository.NewOrgRepository(o.baza, o.rec)
	dnevnik := service.NewVodocuvarService(repository.NewVodocuvarRepository(o.baza, o.rec), o.users, "test")
	dnevnik.SetOrg(ustroj)
	skladista := repository.NewMtsRepository(o.baza, o.rec)
	o.mts = service.NewMtsService(skladista, repository.NewSectionRepository(o.baza, o.rec), o.userRepo)
	ctx := context.Background()
	o.skladiste = &models.Skladiste{ID: uuid.NewString(), Sektor: "P", AreaID: 1, Naziv: "Skladište Primjerovo", Aktivno: true}
	if err := skladista.SaveSkladiste(ctx, o.skladiste); err != nil {
		t.Fatal(err)
	}
	if err := skladista.OsigurajKatalog(ctx); err != nil {
		t.Fatal(err)
	}
	o.posluzitelj, err = NewServer("", o.auth, o.users, nil, nil, o.stations, nil, o.structures, o.readings, nil, o.moduli, nil, nil, service.NewOrgService(ustroj, service.NewSSEBroker()),
		SupportContact{}, nil, nil, nil, nil, service.NewSSEBroker())
	if err != nil {
		t.Fatal(err)
	}
	o.posluzitelj.SetVodocuvar(dnevnik, ustroj)
	o.posluzitelj.SetPrijave(service.NewPrijavaService(repository.NewPrijavaRepository(o.baza, o.rec), o.users, dnevnik, "test"))
	o.posluzitelj.SetMts(o.mts)
	return o
}

// sesija prijavi osobu i vrati oznaku njezine prijave
func (o *okolinaTerena) sesija(t *testing.T, tko string) string {
	t.Helper()
	u := o.osobe[tko]
	s := &models.Session{UserID: u.ID, IPAddress: "127.0.0.1", UserAgent: "test", ExpiresAt: time.Now().Add(time.Hour), LozinkaOtisak: repository.OtisakLozinke(u.PasswordHash)}
	if err := o.sesije.CreateSession(s); err != nil {
		t.Fatal(err)
	}
	return s.ID.String()
}

// posalji šalje obrazac kao preglednik; bez forme otvara stranicu
func (o *okolinaTerena) posalji(sesija, putanja string, forma url.Values) *httptest.ResponseRecorder {
	metoda, tijelo := http.MethodGet, ""
	if forma != nil {
		metoda, tijelo = http.MethodPost, forma.Encode()
	}
	r := httptest.NewRequest(metoda, "http://127.0.0.1"+putanja, strings.NewReader(tijelo))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return o.primi(sesija, r)
}

func (o *okolinaTerena) primi(sesija string, r *http.Request) *httptest.ResponseRecorder {
	r.RemoteAddr = "127.0.0.1:5555"
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.AddCookie(&http.Cookie{Name: imeKolacicaSesije, Value: sesija})
	w := httptest.NewRecorder()
	o.posluzitelj.Handler().ServeHTTP(w, r)
	return w
}
