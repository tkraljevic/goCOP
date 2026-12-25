package web

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Kad vodočuvar priloži više neispravnih ili nečitljivih fotografija, poruka
// nabroji sve odbijene fotografije s razlogom, najviše pet imena pa „i još N”,
// kako dugačak popis ne bi pokvario adresu preusmjeravanja. Podaci su izmišljeni.
func TestPrijaveNabrojeSveOdbijeneFotografije(t *testing.T) {
	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{0x40, 0x60, 0x80, 0xff})
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	ispravniBajti := pngBuf.Bytes()

	type datoteka struct {
		ime   string
		bajti []byte
	}
	napraviZahtjev := func(polja map[string]string, datoteke []datoteka) *http.Request {
		t.Helper()
		var tijelo bytes.Buffer
		mw := multipart.NewWriter(&tijelo)
		for k, v := range polja {
			if err := mw.WriteField(k, v); err != nil {
				t.Fatal(err)
			}
		}
		for _, d := range datoteke {
			fw, err := mw.CreateFormFile("slike", d.ime)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := fw.Write(d.bajti); err != nil {
				t.Fatal(err)
			}
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/prijave", &tijelo)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		return r
	}

	// Tri odbijene fotografije različitih razloga uz jednu ispravnu: poruka navodi sve tri
	r := napraviZahtjev(nil, []datoteka{
		{"prazna.png", nil},
		{"ispravna.png", ispravniBajti},
		{"tekst.txt", []byte("ovo nije slika")},
	})
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		t.Fatal(err)
	}
	r.MultipartForm.File["slike"] = append(r.MultipartForm.File["slike"], &multipart.FileHeader{Filename: "prekinuta.jpg"})
	_, err := fotografijeIzObrasca(r)
	if err == nil {
		t.Fatal("očekivana je greška za neispravne fotografije")
	}
	msg := err.Error()
	for _, zeli := range []string{
		"prazna.png (prazna slika)",
		"tekst.txt (slika nije čitljiv JPEG ili PNG)",
		"prekinuta.jpg (nije stigla cijela)",
	} {
		if !strings.Contains(msg, zeli) {
			t.Errorf("poruka nema %q: %s", zeli, msg)
		}
	}
	if strings.Contains(msg, "ispravna.png") {
		t.Errorf("poruka ne smije spominjati ispravnu fotografiju: %s", msg)
	}

	// Sedam odbijenih fotografija kroz HandleSpremi: najviše pet imena pa „i još 2”
	o := novaOkolinaDnevnika(t)
	prijave := service.NewPrijavaService(o.prijaveOkoline(t), o.users, o.vod, "ured")
	h := NewPrijaveHandler(func() *service.PrijavaService { return prijave }, o.users, o.vodH,
		o.tmpl("prijave.html"), o.tmpl("prijava_form.html"), o.tmpl("prijava.html"))
	o.mux.HandleFunc("POST /prijave", h.HandleSpremi)

	sedam := []datoteka{
		{"prva.txt", []byte("nije")},
		{"druga.txt", []byte("nije")},
		{"treca.txt", []byte("nije")},
		{"cetvrta.txt", []byte("nije")},
		{"peta.txt", []byte("nije")},
		{"sesta.txt", []byte("nije")},
		{"sedma.txt", []byte("nije")},
	}
	req := napraviZahtjev(map[string]string{
		"vrsta":  models.PrijavaObavijest,
		"naslov": "Probna prijava",
		"opis":   "Opis s terena",
	}, sedam)
	perms := dozvole(t, o, o.vodocuvar)
	req = req.WithContext(context.WithValue(context.WithValue(req.Context(), contextKeyUser, &perms.User), contextKeyPerms, perms))
	w := httptest.NewRecorder()
	o.mux.ServeHTTP(w, req)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status: %d", w.Code)
	}
	loc, err := url.QueryUnescape(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	for _, zeli := range []string{"prva.txt", "druga.txt", "treca.txt", "cetvrta.txt", "peta.txt", "i još 2"} {
		if !strings.Contains(loc, zeli) {
			t.Errorf("adresa nema %q: %s", zeli, loc)
		}
	}
	for _, ne := range []string{"sesta.txt", "sedma.txt"} {
		if strings.Contains(loc, ne) {
			t.Errorf("adresa ne smije nabrajati više od pet imena (%s): %s", ne, loc)
		}
	}

	// Prazan naziv i jedna odbijena fotografija
	rJedna := httptest.NewRequest(http.MethodPost, "/prijave", nil)
	rJedna.MultipartForm = &multipart.Form{File: map[string][]*multipart.FileHeader{"slike": {{Filename: ""}}}}
	if _, err := fotografijeIzObrasca(rJedna); err == nil || !strings.Contains(err.Error(), "bez imena") {
		t.Errorf("prazan naziv: %v", err)
	}
}
