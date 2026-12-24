package web

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
	webassets "gocop/web"
)

// stvarneStraniceSredstava otvara stranicu skladišta ili Na terenu s pravim
// predloškom, kao uprava sektora
func stvarneStraniceSredstava(t *testing.T, o *okolinaSredstava) func(put string) string {
	t.Helper()
	predlosci, err := fs.Sub(webassets.Files, "templates")
	if err != nil {
		t.Fatal(err)
	}
	h := NewMtsHandler(func() *service.MtsService { return o.svc }, o.h.users, nil, nil, func(ime string) *template.Template {
		return template.Must(template.New("base.html").Funcs(templateFuncs()).ParseFS(predlosci, DijeloviPredloska(ime)...))
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /sredstva/skladista/{id}", h.ShowSkladiste)
	mux.HandleFunc("GET /sredstva/na-terenu", h.ShowNaTerenu)
	return func(put string) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, put, nil)
		c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, o.osoba), contextKeyPerms, upravaSredstava())
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r.WithContext(c))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", put, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
}

// Pošiljka kojoj je zaprimljeno više nego što je poslano stoji na stranici
// oba skladišta, s obje količine; otpis viška nudi samo odredište
func TestStranicaPokazujeVisakPosiljke(t *testing.T) {
	o := novaOkolinaSredstava(t)
	ctx := context.Background()
	darda := &models.Skladiste{Sektor: "B", AreaID: 34, Naziv: "Skladište Darda", Aktivno: true}
	if err := o.svc.SpremiSkladiste(ctx, upravaSredstava(), darda); err != nil {
		t.Fatal(err)
	}
	posalji := func(z service.Zahvat) {
		t.Helper()
		z.SkladisteID, z.VrstaID, z.Kolicina = o.sk.ID, "lopata", 5
		if _, err := o.svc.Provedi(ctx, o.osoba, upravaSredstava(), z); err != nil {
			t.Fatal(err)
		}
	}
	posalji(service.Zahvat{Vrsta: models.PrometPrijenos, NaSkladisteID: darda.ID})
	posalji(service.Zahvat{Vrsta: models.PrometIzdano, AreaID: 34, SectionCode: "B.34.1"})
	naPutu, err := o.svc.NaPutu(ctx, repository.FiltarPosiljki{})
	if err != nil || len(naPutu) != 2 {
		t.Fatalf("na putu: %+v %v", naPutu, err)
	}
	for _, p := range naPutu {
		_, err := o.svc.Zaprimi(ctx, o.osoba, &models.UserPermissions{IsGlobalAdmin: true}, service.Zaprimanje{VezaID: p.Slanje.VezaID, Kolicina: 5})
		if err != nil {
			t.Fatal(err)
		}
		// isto zaprimanje s drugog računala
		if _, err := o.baza.Exec(`INSERT INTO mts_promet (id, datum, vrsta_id, oblik, kolicina, vrsta, sektor, skladiste_id, area_id, section_code, veza_id, user_id, user_name, created_at, updated_at)
			SELECT id || '-2', datum, vrsta_id, oblik, kolicina, vrsta, sektor, skladiste_id, area_id, section_code, veza_id, user_id, user_name, created_at, updated_at FROM mts_promet WHERE veza_id = ? AND kolicina > 0`, p.Slanje.VezaID); err != nil {
			t.Fatal(err)
		}
	}
	stranica := stvarneStraniceSredstava(t, o)
	kolicine := []string{"Zaprimljeno više nego što je poslano", "poslano 5 kom", "zaprimljeno 10 kom", "višak 5 kom"}
	const gumb = "Otpiši višak"
	ocekuj(t, "odredište", stranica("/sredstva/skladista/"+darda.ID), append([]string{gumb, "/promet/novo?vrsta=OTPIS&amp;sredstvo=lopata"}, kolicine...), []string{"Stiže · "})
	ocekuj(t, "izvor", stranica("/sredstva/skladista/"+o.sk.ID), append([]string{"Skladište Darda"}, kolicine...), []string{gumb})
	teren := stranica("/sredstva/na-terenu?sektor=B")
	ocekuj(t, "teren", teren, append([]string{"B.34.1"}, kolicine...), []string{gumb, "Skladište Bilje → Skladište Darda"})
	if n := strings.Count(teren, "višak 5 kom"); n != 1 {
		t.Errorf("na terenu %d viškova", n)
	}
}
