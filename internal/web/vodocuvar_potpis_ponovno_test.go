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
	"gocop/internal/service"
)

const gumbPonovno = `value="potpisi-ponovno"`

// okolinaBezIzvornika je dnevnik s ključevima vodočuvara i rukovoditeljice u
// kojem se PDF lista ne da spremiti dok kvar traje
type okolinaBezIzvornika struct {
	*okolinaDnevnika
	potpisi *service.PotpisService
	dan     time.Time
}

func novaOkolinaBezIzvornika(t *testing.T) *okolinaBezIzvornika {
	t.Helper()
	o := &okolinaBezIzvornika{okolinaDnevnika: novaOkolinaDnevnika(t), dan: time.Date(2025, 6, 11, 0, 0, 0, 0, models.Zagreb)}
	o.mux.HandleFunc("POST /vodocuvar/{id}/radnja", o.vodH.HandleRadnja)
	o.vod.SetSat(func() time.Time { return o.dan.Add(16 * time.Hour) })
	o.potpisi = potpisiOkoline(t, o.okolinaDnevnika, o.vodocuvar, o.rukovodi)
	return o
}

func (o *okolinaBezIzvornika) kvar(t *testing.T, traje bool) {
	t.Helper()
	q := `DROP TRIGGER kvar_izvornika`
	if traje {
		q = `CREATE TRIGGER kvar_izvornika BEFORE INSERT ON vodocuvarski_izvornici BEGIN SELECT RAISE(ABORT, 'disk je pun'); END`
	}
	if _, err := o.baza.Exec(q); err != nil {
		t.Fatal(err)
	}
}

func (o *okolinaBezIzvornika) predaj(t *testing.T) string {
	t.Helper()
	forma := upisanList(o.dan, o.zadatakPeri(t, o.dan))
	forma.Set("radnja", "predaj")
	forma.Set("lozinka", "probnalozinka")
	return ishodSpremanja(o.zovi(t, o.vodocuvar, http.MethodPost, "/vodocuvar/spremi", forma))
}

func (o *okolinaBezIzvornika) list(t *testing.T) *models.VodocuvarskiList {
	t.Helper()
	l, err := o.repo.ZaDan(t.Context(), o.vodocuvar.ID.String(), o.dan)
	if err != nil || l == nil {
		t.Fatalf("list: %v", err)
	}
	return l
}

func (o *okolinaBezIzvornika) radnja(t *testing.T, u *models.User, radnja string, potvrde ...string) string {
	t.Helper()
	forma := url.Values{"radnja": {radnja}, "lozinka": {"probnalozinka"}}
	for _, p := range potvrde {
		forma.Set(p, "1")
	}
	return ishodSpremanja(o.zovi(t, u, http.MethodPost, "/vodocuvar/"+o.list(t).ID+"/radnja", forma))
}

func (o *okolinaBezIzvornika) stranica(t *testing.T, u *models.User) string {
	t.Helper()
	return o.zovi(t, u, http.MethodGet, "/vodocuvar/"+o.list(t).ID, nil).Body.String()
}

// potpisnici su imena valjanih potpisa u izvorniku, redom
func (o *okolinaBezIzvornika) potpisnici(t *testing.T) string {
	t.Helper()
	iz, err := o.repo.GetIzvornik(t.Context(), o.list(t).ID)
	if err != nil {
		t.Fatal(err)
	}
	if iz == nil {
		return "nema izvornika"
	}
	var imena []string
	for _, p := range o.potpisi.Provjeri(t.Context(), iz.PDF) {
		if !p.Valjan {
			t.Errorf("potpis nije valjan: %+v", p)
		}
		imena = append(imena, p.Ime)
	}
	return strings.Join(imena, ", ")
}

// List predan bez PDF-a: vodočuvar ga potpiše ponovno, a zatim i
// rukovoditeljica svoju ovjeru kojoj PDF isto nije nastao
func TestPotpisiPonovnoListBezIzvornika(t *testing.T) {
	o := novaOkolinaBezIzvornika(t)
	o.kvar(t, true)
	if s := o.predaj(t); !strings.Contains(s, "?error=List je predan, ali njegov potpisani PDF nije nastao. Na ovoj stranici pritisni „Potpiši ponovno”.") {
		t.Fatalf("predaja bez PDF-a: %s", s)
	}
	predano := *o.list(t).PredanoAt
	ocekuj(t, "stranica vodočuvara", o.stranica(t, o.vodocuvar), []string{gumbPonovno, `id="lozinka-ponovno" name="lozinka"`}, nil)
	ocekuj(t, "stranica rukovoditeljice", o.stranica(t, o.rukovodi), []string{"Potpisani PDF ovog lista nije nastao"}, []string{gumbPonovno})
	if s := o.radnja(t, o.rukovodi, "potpisi-ponovno"); !strings.Contains(s, "?error=List nije potpisan") {
		t.Errorf("tuđi list: %s", s)
	}
	if s := o.radnja(t, o.vodocuvar, "potpisi-ponovno"); !strings.Contains(s, "?error=List nije potpisan") {
		t.Errorf("kvar još traje: %s", s)
	}
	o.kvar(t, false)
	if s := o.radnja(t, o.vodocuvar, "potpisi-ponovno"); !strings.Contains(s, "?success=List je potpisan i njegov PDF je spremljen.") {
		t.Fatalf("ponovni potpis: %s", s)
	}
	if s := o.potpisnici(t); s != "Pero Perić (pperic)" {
		t.Errorf("potpisi: %s", s)
	}
	if !o.list(t).PredanoAt.Equal(predano) {
		t.Error("ponovni potpis promijenio je vrijeme predaje")
	}
	ocekuj(t, "potpisan list", o.stranica(t, o.vodocuvar), nil, []string{gumbPonovno, "nije nastao"})
	if s := o.radnja(t, o.vodocuvar, "potpisi-ponovno"); !strings.Contains(s, "?success=PDF ovog lista već postoji") {
		t.Errorf("drugi klik: %s", s)
	}

	o.kvar(t, true)
	if s := o.radnja(t, o.rukovodi, "ovjeri"); !strings.Contains(s, "?error=List je ovjeren, ali ovjera nije upisana u njegov PDF. Na ovoj stranici pritisni „Potpiši ponovno”.") {
		t.Fatalf("ovjera bez PDF-a: %s", s)
	}
	o.kvar(t, false)
	ocekuj(t, "ovjeren bez PDF-a, vodočuvar", o.stranica(t, o.vodocuvar), []string{"Ovjera nije upisana u PDF ovog lista"}, []string{gumbPonovno})
	ocekuj(t, "ovjeren bez PDF-a, rukovoditeljica", o.stranica(t, o.rukovodi), []string{gumbPonovno}, nil)
	if s := o.radnja(t, o.rukovodi, "potpisi-ponovno"); !strings.Contains(s, "?success=Ovjera je upisana u PDF lista.") {
		t.Fatalf("ponovni potpis ovjere: %s", s)
	}
	if s := o.potpisnici(t); s != "Pero Perić (pperic), Ana Anić (aanic)" {
		t.Errorf("potpisi: %s", s)
	}
	ocekuj(t, "dovršen list", o.stranica(t, o.rukovodi), nil, []string{gumbPonovno})
}

// Ovjeren list bez ijednog PDF-a: prvo potpiše vodočuvar, pa se ovjera
// dopiše na njegov potpis
func TestPotpisiPonovnoOvjerenListBezIzvornika(t *testing.T) {
	o := novaOkolinaBezIzvornika(t)
	o.kvar(t, true)
	o.predaj(t)
	if s := o.radnja(t, o.rukovodi, "ovjeri"); !strings.Contains(s, "?error=List nije ovjeren: vodočuvar se još nije potpisao u PDF-u.") || o.list(t).Potvrden() {
		t.Fatalf("ovjera prije vodočuvarova potpisa: %s", s)
	}
	o.radnja(t, o.rukovodi, "ovjeri", "bez_predaje")
	o.kvar(t, false)
	if !o.list(t).Potvrden() || o.potpisnici(t) != "nema izvornika" {
		t.Fatal("list mora biti ovjeren bez izvornika")
	}
	if s := o.radnja(t, o.rukovodi, "potpisi-ponovno"); !strings.Contains(s, "?error=Ovjera nije upisana u PDF: vodočuvar se još nije potpisao") {
		t.Errorf("ovjera prije vodočuvara: %s", s)
	}
	for _, k := range []struct {
		u    *models.User
		zeli string
	}{{o.vodocuvar, "Pero Perić (pperic)"}, {o.rukovodi, "Pero Perić (pperic), Ana Anić (aanic)"}} {
		ocekuj(t, k.u.FullName, o.stranica(t, k.u), []string{gumbPonovno}, nil)
		o.radnja(t, k.u, "potpisi-ponovno")
		if s := o.potpisnici(t); s != k.zeli {
			t.Errorf("potpisi: %s, želim %s", s, k.zeli)
		}
	}
}

// Poslije vodočuvarova potpisa ponovljeno slanje kaže čiji potpis još manjka
func TestPotpisiPonovnoKazeTkoJosNijePotpisao(t *testing.T) {
	o := novaOkolinaBezIzvornika(t)
	o.kvar(t, true)
	o.predaj(t)
	o.radnja(t, o.rukovodi, "ovjeri", "bez_predaje")
	o.kvar(t, false)
	o.radnja(t, o.vodocuvar, "potpisi-ponovno")
	if s := o.radnja(t, o.vodocuvar, "potpisi-ponovno"); !strings.Contains(s, "?success=Tvoj potpis je već u PDF-u. Još nedostaje ovjera, a nju potpisuje Ana Anić.") {
		t.Errorf("ponovljeno slanje: %s", s)
	}
}

// Tuđim očima, i uz simulaciju ključa, stvarni list se ne potpisuje ponovno
func TestPotpisiPonovnoNeIdeTudjimOcima(t *testing.T) {
	o := novaOkolinaBezIzvornika(t)
	o.kvar(t, true)
	o.predaj(t)
	o.kvar(t, false)
	o.vodH.SetOpcije(func(context.Context) models.Opcije { return models.Opcije{SimulacijaKljuca: true} })
	cijeli, err := o.users.GetUserByID(o.vodocuvar.ID)
	if err != nil {
		t.Fatal(err)
	}
	perms := models.NewUserPermissions(*cijeli)
	ctx := t.Context()
	for k, v := range map[any]any{contextKeyUser: o.vodocuvar, contextKeyPerms: perms, contextKeyViewing: true, contextKeyUpisiTudjim: true} {
		ctx = context.WithValue(ctx, k, v)
	}
	r := httptest.NewRequest(http.MethodPost, "/vodocuvar/x/radnja", nil).WithContext(ctx)
	if _, err := o.vodH.potpisiListPonovno(r, o.vod, perms, o.vodocuvar, o.list(t).ID); err == nil || o.potpisnici(t) != "nema izvornika" {
		t.Errorf("tuđim očima: %v, %s", err, o.potpisnici(t))
	}
	if iz := o.vodH.provjeriIzvornik(ctx, o.vod, perms, o.vodocuvar, o.list(t)); !iz.BezPredaje || iz.Ponovno {
		t.Errorf("ponuda tuđim očima: %+v", iz)
	}
}

// Osoba bez ključa PDF dovrši istim gumbom, bez lozinke
func TestPotpisiPonovnoBezKljuca(t *testing.T) {
	o := novaOkolinaBezIzvornika(t)
	for _, u := range []*models.User{o.vodocuvar, o.rukovodi} {
		if err := o.potpisi.UkloniKljuc(t.Context(), u.ID.String()); err != nil {
			t.Fatal(err)
		}
	}
	o.kvar(t, true)
	o.predaj(t)
	o.kvar(t, false)
	ocekuj(t, "bez ključa", o.stranica(t, o.vodocuvar), []string{gumbPonovno}, []string{`id="lozinka-ponovno"`})
	o.radnja(t, o.vodocuvar, "potpisi-ponovno")
	o.kvar(t, true)
	o.radnja(t, o.rukovodi, "ovjeri")
	o.kvar(t, false)
	ocekuj(t, "ovjera bez ključa", o.stranica(t, o.rukovodi), []string{gumbPonovno}, nil)
	o.radnja(t, o.rukovodi, "potpisi-ponovno")
	ocekuj(t, "dovršeno", o.stranica(t, o.rukovodi), nil, []string{gumbPonovno})
}

// Veza s mobitelom pukne usred predaje i ovjere: PDF svejedno nastane
func TestPDFListaNastaneIKadVezaPukne(t *testing.T) {
	o := novaOkolinaBezIzvornika(t)
	zovi := func(u *models.User, putanja string, forma url.Values) {
		t.Helper()
		ctx, prekini := context.WithCancel(t.Context())
		defer prekini()
		o.vodH.SetPotpisSlika(func(context.Context, string) *models.PotpisSlika { prekini(); return nil })
		cijeli, err := o.users.GetUserByID(u.ID)
		if err != nil {
			t.Fatal(err)
		}
		ctx = context.WithValue(context.WithValue(ctx, contextKeyUser, cijeli), contextKeyPerms, models.NewUserPermissions(*cijeli))
		r := httptest.NewRequest(http.MethodPost, putanja, strings.NewReader(forma.Encode())).WithContext(ctx)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		o.mux.ServeHTTP(httptest.NewRecorder(), r)
	}
	forma := upisanList(o.dan, o.zadatakPeri(t, o.dan))
	forma.Set("radnja", "predaj")
	forma.Set("lozinka", "probnalozinka")
	zovi(o.vodocuvar, "/vodocuvar/spremi", forma)
	if s := o.potpisnici(t); s != "Pero Perić (pperic)" {
		t.Fatalf("predaja uz prekid veze: %s", s)
	}
	zovi(o.rukovodi, "/vodocuvar/"+o.list(t).ID+"/radnja", url.Values{"radnja": {"ovjeri"}, "lozinka": {"probnalozinka"}})
	if s := o.potpisnici(t); s != "Pero Perić (pperic), Ana Anić (aanic)" {
		t.Errorf("ovjera uz prekid veze: %s", s)
	}
}

// Izvornik koji se ne da pročitati nije izvornik kojeg nema: gumba nema i
// ništa se ne crta iznova
func TestPotpisiPonovnoNeZamjenjujeNeprocitanIzvornik(t *testing.T) {
	o := novaOkolinaBezIzvornika(t)
	o.predaj(t)
	if _, err := o.baza.Exec(`ALTER TABLE vodocuvarski_izvornici RENAME TO izvornici_kvar`); err != nil {
		t.Fatal(err)
	}
	ocekuj(t, "stranica", o.stranica(t, o.vodocuvar), nil, []string{gumbPonovno, "nije nastao"})
	if s := o.radnja(t, o.vodocuvar, "potpisi-ponovno"); !strings.Contains(s, "?error=List nije potpisan") {
		t.Errorf("radnja: %s", s)
	}
}
