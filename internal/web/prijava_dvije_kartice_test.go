package web

import (
	"bytes"
	"context"
	"image/color"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// karticePrijave je nacrt prijave kroz rute, za obrazac otvoren u više kartica
type karticePrijave struct {
	*okolinaDnevnika
	t    *testing.T
	repo *repository.PrijavaRepository
}

func noveKarticePrijave(t *testing.T) *karticePrijave {
	t.Helper()
	o := novaOkolinaDnevnika(t)
	k := &karticePrijave{okolinaDnevnika: o, t: t, repo: repository.NewPrijavaRepository(o.baza, o.rec)}
	prijave := service.NewPrijavaService(k.repo, o.users, o.vod, "cop-primjer")
	h := NewPrijaveHandler(func() *service.PrijavaService { return prijave }, o.users, o.vodH, o.tmpl("prijave.html"), o.tmpl("prijava_form.html"), o.tmpl("prijava.html"))
	o.mux.HandleFunc("POST /prijave", h.HandleSpremi)
	o.mux.HandleFunc("GET /prijave/nova", h.ShowForm)
	o.mux.HandleFunc("GET /prijave/{id}", h.ShowPrijava)
	o.mux.HandleFunc("GET /prijave/{id}/uredi", h.ShowForm)
	o.mux.HandleFunc("POST /prijave/{id}/radnja", h.HandleRadnja)
	return k
}

// otvori vraća stranicu i polja njezina obrasca
func (k *karticePrijave) otvori(putanja, akcija string) (string, url.Values) {
	k.t.Helper()
	w := k.zovi(k.t, k.vodocuvar, http.MethodGet, putanja, nil)
	if w.Code != http.StatusOK {
		k.t.Fatalf("%s: %d", putanja, w.Code)
	}
	return w.Body.String(), poljaObrasca(k.t, w.Body.String(), akcija)
}

// spremi šalje obrazac nacrta kao preglednik i vraća kamo vodi i s kojom porukom
func (k *karticePrijave) spremi(v url.Values, slike ...[]byte) (*url.URL, url.Values) {
	k.t.Helper()
	var tijelo bytes.Buffer
	m := multipart.NewWriter(&tijelo)
	for polje, vrijednosti := range v {
		for _, x := range vrijednosti {
			if err := m.WriteField(polje, x); err != nil {
				k.t.Fatal(err)
			}
		}
	}
	for _, slika := range slike {
		fw, err := m.CreateFormFile("slike", "rampa.png")
		if err != nil {
			k.t.Fatal(err)
		}
		if _, err := fw.Write(slika); err != nil {
			k.t.Fatal(err)
		}
	}
	if err := m.Close(); err != nil {
		k.t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/prijave", &tijelo)
	r.Header.Set("Content-Type", m.FormDataContentType())
	cijeli, err := k.users.GetUserByID(k.vodocuvar.ID)
	if err != nil {
		k.t.Fatal(err)
	}
	w := httptest.NewRecorder()
	c := context.WithValue(context.WithValue(r.Context(), contextKeyUser, cijeli), contextKeyPerms, models.NewUserPermissions(*cijeli))
	k.mux.ServeHTTP(w, r.WithContext(c))
	kamo, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		k.t.Fatal(err)
	}
	return kamo, kamo.Query()
}

func (k *karticePrijave) nacrt(id string) *models.PrijavaSTerena {
	k.t.Helper()
	p, err := k.repo.Get(k.t.Context(), id)
	if err != nil || p == nil {
		k.t.Fatalf("nacrt %s: %v", id, err)
	}
	return p
}

// noviNacrt sprema nacrt kroz obrazac nove prijave i vraća njegov broj zapisa
func (k *karticePrijave) noviNacrt() string {
	k.t.Helper()
	_, v := k.otvori("/prijave/nova", "/prijave")
	v.Set("naslov", "Oštećena rampa")
	v.Set("opis", "odrezana brava")
	kamo, q := k.spremi(v)
	if !q.Has("success") {
		k.t.Fatalf("novi nacrt: %s", kamo)
	}
	return strings.TrimPrefix(kamo.Path, "/prijave/")
}

// Nacrt otvoren u dvije kartice: druga ne prepiše tiho ono što je spremila
// prva. Vrati se na obrazac, iznad kojeg piše što je sada spremljeno, pa
// iduće spremanje prođe.
func TestNacrtPrijaveUDvijeKartice(t *testing.T) {
	k := noveKarticePrijave(t)
	id := k.noviNacrt()
	uredi := "/prijave/" + id + "/uredi"
	_, a := k.otvori(uredi, "/prijave")
	_, b := k.otvori(uredi, "/prijave")
	a.Set("opis", "odrezana brava i savijen stup")
	if kamo, q := k.spremi(a); !q.Has("success") {
		t.Fatalf("prva kartica: %s", kamo)
	}
	b.Set("naslov", "Rampa bez brave")
	for _, slike := range [][][]byte{nil, {probnaSlika(40, 30, color.RGBA{200, 30, 30, 255})}} {
		kamo, q := k.spremi(b, slike...)
		if kamo.Path != uredi || !q.Has("izmijenjen") || !strings.HasPrefix(q.Get("error"), "Nacrt nije spremljen jer je u međuvremenu promijenjen") {
			t.Errorf("druga kartica s %d fotografija: %s", len(slike), kamo)
		}
		if p := k.nacrt(id); p.Naslov != "Oštećena rampa" || p.Opis != "odrezana brava i savijen stup" || len(p.Slike) != 0 {
			t.Errorf("druga kartica je prepisala prvu: %+v", p)
		}
	}

	stranica, c := k.otvori(uredi+"?izmijenjen=1&error=x", "/prijave")
	mora(t, stranica, "obrazac poslije odbijenog spremanja", "Što je sada spremljeno", `<dd class="upisano-tekst">odrezana brava i savijen stup</dd>`, "data-zadrzi data-ne-vracaj>")
	b.Set("napisano", c.Get("napisano")) // upisano vrati preglednik, a vrijeme ostaje sa stranice
	if kamo, q := k.spremi(b); !q.Has("success") {
		t.Errorf("ponovno spremanje: %s", kamo)
	}
	if p := k.nacrt(id); p.Naslov != "Rampa bez brave" {
		t.Errorf("poslije ponovnog spremanja: %+v", p)
	}
}

// Nastavak rada u istoj kartici i dvaput pritisnut gumb nisu sukob, a obična
// greška ne pokazuje što je spremljeno.
func TestNacrtPrijaveUIstojKartici(t *testing.T) {
	k := noveKarticePrijave(t)
	uredi := "/prijave/" + k.noviNacrt() + "/uredi"
	for _, opis := range []string{"savijen stup", "savijen stup i rupa uz njega"} {
		_, v := k.otvori(uredi, "/prijave")
		v.Set("opis", opis)
		for range 2 {
			if kamo, q := k.spremi(v); !q.Has("success") {
				t.Errorf("%s: %s", opis, kamo)
			}
		}
	}
	if stranica, _ := k.otvori(uredi+"?error=x", "/prijave"); strings.Contains(stranica, "Što je sada spremljeno") || strings.Contains(stranica, "data-zadrzi data-ne-vracaj") {
		t.Error("obična greška ne smije pokazati spremljeni nacrt ni zamijeniti njegovo vrijeme")
	}
}

// Nacrt promijenjen otkad ga je vodočuvar otvorio ne objavljuje se dok ga
// ponovno ne pročita.
func TestObjavaPromijenjenogNacrta(t *testing.T) {
	k := noveKarticePrijave(t)
	id := k.noviNacrt()
	radnja := "/prijave/" + id + "/radnja"
	_, objava := k.otvori("/prijave/"+id, radnja)
	_, v := k.otvori("/prijave/"+id+"/uredi", "/prijave")
	v.Set("opis", "savijen stup")
	if kamo, q := k.spremi(v); !q.Has("success") {
		t.Fatalf("izmjena: %s", kamo)
	}
	w := k.zovi(t, k.vodocuvar, http.MethodPost, radnja, objava)
	if l := mustUnescape(w.Header().Get("Location")); !strings.Contains(l, "Prijava nije objavljena jer je nacrt u međuvremenu promijenjen") {
		t.Errorf("objava staroga: %s", l)
	}
	if p := k.nacrt(id); p.Status != models.PrijavaNacrt {
		t.Errorf("objavljen je nacrt koji vodočuvar nije pročitao: %+v", p)
	}
	_, objava = k.otvori("/prijave/"+id, radnja)
	w = k.zovi(t, k.vodocuvar, http.MethodPost, radnja, objava)
	if p := k.nacrt(id); p.Status != models.PrijavaObjavljena || p.Opis != "savijen stup" {
		t.Errorf("objava pročitanoga: %s %+v", mustUnescape(w.Header().Get("Location")), p)
	}
}
