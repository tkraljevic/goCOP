package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// bezGreske je pročitani popis; greška čitanja ruši test
func bezGreske[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// Kad se zadaci, vodočuvari ili dvostruki listovi ne daju pročitati, popis,
// list, kalendar i Naslovna to kažu umjesto da izgleda kao da ih nema.
func TestStraniceKazuStoNijeProcitano(t *testing.T) {
	const (
		naPopisu  = "Zadaci uz knjige sada se ne mogu prikazati."
		uzList    = "Popis zadataka ispod lista sada se ne može prikazati."
		popis     = "/vodocuvar?godina=2025"
		naKarticu = "Zadaci trenutačno nisu dostupni."
	)
	o := novaOkolinaDnevnika(t)
	l := o.nacrtLista(t, time.Date(2025, 1, 9, 0, 0, 0, 0, models.Zagreb))
	list := "/vodocuvar/" + l.ID
	for _, putanja := range []string{popis, list} {
		ocekuj(t, "pročitano "+putanja, o.stranica(t, o.rukovodi, putanja), nil, []string{naPopisu, uzList, ucitajPonovno})
	}
	kartica := func() KarticaNaslovne {
		return karticaZadatakaOsobe(t.Context(), o.vod, o.vodocuvar, time.Now())
	}
	if k := kartica(); k.Prazno == nil || k.Prazno.Vrsta != PraznoGotovo {
		t.Errorf("kartica bez zadataka: %+v", k.Prazno)
	}
	o.preimenuj(t, "vodocuvarski_zadaci")
	s := o.stranica(t, o.rukovodi, popis+"&error="+url.QueryEscape("Zadatak nije zadan."))
	ocekuj(t, "zadaci na popisu", s, []string{"Zadatak nije zadan. " + naPopisu, ucitajPonovno}, []string{vodocuvariNisuProcitani, dvostrukiNisuProcitani})
	if strings.Count(s, naPopisu) != 1 || strings.Count(s, ucitajPonovno) != 1 {
		t.Error("poruka o zadacima ili savjet piše više puta")
	}
	ocekuj(t, "tuđi list", o.stranica(t, o.rukovodi, list), []string{uzList, ucitajPonovno}, []string{drugiListoviNisuProcitani, spremiPaUcitaj})
	ocekuj(t, "vlastiti nacrt", o.stranica(t, o.vodocuvar, list), []string{uzList, spremiPaUcitaj}, nil)
	if k := kartica(); k.Prazno == nil || k.Prazno.Tekst != naKarticu || k.Naslov == "" {
		t.Errorf("kartica nepročitanih zadataka: %+v", k)
	}

	// na vraćenom obrascu nema savjeta koji bi odnio upisano
	d := VodocuvarPageData{List: &models.VodocuvarskiList{UserID: l.UserID, PredanoAt: &l.Datum}, Moj: true, Vracen: true}
	d.ErrorMessage = "List nije spremljen."
	d.procitajUzList(prekinutiZahtjev(t), o.vod, dozvole(t, o, o.rukovodi))
	ocekuj(t, "vraćen list", d.ErrorMessage, []string{"List nije spremljen. " + drugiListoviNisuProcitani, uzList}, []string{"itaj stranicu"})
	d = VodocuvarPageData{}
	d.procitajDvostruke(prekinutiZahtjev(t), o.vod, dozvole(t, o, o.rukovodi))
	if len(d.Neprocitano) != 1 || d.Neprocitano[0] != dvostrukiNisuProcitani {
		t.Errorf("dvostruki: %q", d.Neprocitano)
	}
}

// Kad se popis vodočuvara ne da pročitati, stranice ne tvrde da vodočuvara
// nema. Vodočuvara koji nikome ne zadaje zadatke to se ne tiče.
func TestStraniceKazuDaVodocuvariNisuProcitani(t *testing.T) {
	const (
		nemaIh       = "nema vodočuvara s terenskim zaduženjem"
		nemaKalendar = "Nema vodočuvara čiji kalendar možeš vidjeti."
		kalendar     = "/vodocuvar/kalendar"
		popis        = "/vodocuvar?sektor=P&podrucje=1"
	)
	o := novaOkolinaDnevnika(t)
	o.vodH.SetKalendar(o.tmpl("vodocuvar_kalendar.html"))
	o.mux.HandleFunc("GET "+kalendar, o.vodH.ShowKalendar)
	rukovodi, vodocuvar := dozvole(t, o, o.rukovodi), dozvole(t, o, o.vodocuvar)
	stranica := func(perms *models.UserPermissions, putanja string) string {
		r := httptest.NewRequest(http.MethodGet, putanja, nil)
		w := httptest.NewRecorder()
		o.mux.ServeHTTP(w, r.WithContext(context.WithValue(context.WithValue(r.Context(), contextKeyUser, &perms.User), contextKeyPerms, perms)))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d", putanja, w.Code)
		}
		return w.Body.String()
	}
	const nepoznat = "?vodocuvar=nepoznat"
	ocekuj(t, "popis", stranica(rukovodi, popis), nil, []string{vodocuvariNisuProcitani})
	ocekuj(t, "kalendar", stranica(rukovodi, kalendar+"?mjesec=2025-01"), []string{"U tom mjesecu nema zadataka."}, []string{vodocuvariNisuUKalendaru})
	ocekuj(t, "kalendar bez osobe", stranica(rukovodi, kalendar+nepoznat), []string{nemaKalendar}, nil)
	o.preimenuj(t, "users")
	ocekuj(t, "popis, nepročitano", stranica(rukovodi, popis), []string{vodocuvariNisuProcitani}, []string{nemaIh})
	ocekuj(t, "kalendar, nepročitano", stranica(rukovodi, kalendar), []string{vodocuvariNisuUKalendaru}, []string{nemaKalendar})
	ocekuj(t, "vodočuvar, popis", stranica(vodocuvar, popis), nil, []string{vodocuvariNisuProcitani})
	ocekuj(t, "vodočuvar, kalendar", stranica(vodocuvar, kalendar), nil, []string{vodocuvariNisuUKalendaru, nemaKalendar})
}

// preimenuj miče tablicu, pa se iz nje više ne može čitati
func (o *okolinaDnevnika) preimenuj(t *testing.T, tablica string) {
	t.Helper()
	if _, err := o.baza.Exec(`ALTER TABLE ` + tablica + ` RENAME TO ` + tablica + `_nema`); err != nil {
		t.Fatal(err)
	}
}

// prekinutiZahtjev je zahtjev koji je prekinut, pa ni jedno čitanje ne uspije
func prekinutiZahtjev(t *testing.T) context.Context {
	t.Helper()
	ctx, prekini := context.WithCancel(t.Context())
	prekini()
	return ctx
}
