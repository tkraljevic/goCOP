package web

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/uvoz/izvori"
)

// uvozPegela provodi uvoz jednog izvoza PEGELONLINE-a kroz pregled i
// potvrdu, za letvu koja u stablu već ima 48 satnih vrijednosti. Vraća
// stranicu pregleda i broj vrijednosti poslije uvoza. Sve je izmišljeno.
func uvozPegela(t *testing.T, potvrda url.Values) (string, int) {
	t.Helper()
	koren := t.TempDir()
	var stari []arhiva.Redak
	for i := range 48 {
		stari = append(stari, arhiva.Redak{Vrijeme: time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC), Vrijednost: 100})
	}
	if _, err := arhiva.Upisi(koren, "dunav", "primjerovo", "pegelonline", "vodostaj", "satni", stari); err != nil {
		t.Fatal(err)
	}
	h := NewUvozHandler(func() string { return "" }, func() string { return koren },
		func(string, io.Writer) (arhiva.Izvjestaj, error) { return arhiva.Izvjestaj{}, nil }, predlozakVrata(t))
	u := &models.User{ID: uuid.New(), FullName: "Probni"}
	perms := &models.UserPermissions{IsGlobalAdmin: true}

	var tijelo bytes.Buffer
	mw := multipart.NewWriter(&tijelo)
	// kvačica HIS-2000 skrivena je za druge izvore, ali je preglednik pošalje
	for polje, v := range map[string]string{"format": "pegelonline", "letva": "primjerovo", "zamijeni": "1"} {
		if err := mw.WriteField(polje, v); err != nil {
			t.Fatal(err)
		}
	}
	fw, err := mw.CreateFormFile("datoteke", "izvoz.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte(`[{"timestamp":"2026-01-01T10:00:00Z","value":250},{"timestamp":"2026-01-05T10:00:00Z","value":260}]`)); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/administracija/uvoz-izvora/pregled", &tijelo)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	h.PregledIzvora(w, zahtjevSKorisnikom(r, u, perms))
	pregled := w.Body.String()
	id := regexp.MustCompile(`name="id" value="([^"]+)"`).FindStringSubmatch(pregled)
	if id == nil {
		t.Fatalf("pregled nema broj za potvrdu:\n%s", pregled)
	}

	potvrda.Set("id", id[1])
	r = httptest.NewRequest("POST", "/administracija/uvoz-izvora/upisi", strings.NewReader(potvrda.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	h.UpisiIzvor(w, zahtjevSKorisnikom(r, u, perms))
	posao := regexp.MustCompile(`data-posao="([^"]+)"`).FindStringSubmatch(w.Body.String())
	if posao == nil {
		t.Fatalf("upis nije pokrenuo posao:\n%s", w.Body.String())
	}
	p, ima := h.poslovi.Nadi(posao[1], u.ID.String())
	if !ima {
		t.Fatal("posao se ne nalazi")
	}
	for i := 0; p.Traje() && i < 200; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if g := p.Greska(); g != "" || p.Traje() {
		t.Fatalf("posao nije uspio: %s", g)
	}
	novi, err := arhiva.PostojeciRedci(koren, "dunav", "primjerovo", "pegelonline", "vodostaj", "satni")
	if err != nil {
		t.Fatal(err)
	}
	return pregled, len(novi)
}

// Pregled kaže što dopuna mijenja, a što zamjena briše; bez izbora se niz
// dopuni, a zamijeni se samo kad je to izabrano.
func TestPosebniIzvorDopunaIZamjena(t *testing.T) {
	pregled, n := uvozPegela(t, url.Values{})
	if n != 49 {
		t.Errorf("bez izbora je ostalo %d vrijednosti, očekivano 49", n)
	}
	ravno := strings.Join(strings.Fields(pregled), " ")
	for _, dio := range []string{
		`<td>vodostaj, satni</td> <td class="text-right mono">48</td><td class="text-right mono">1</td><td class="text-right mono">1</td><td class="text-right mono">47</td>`,
		`name="nacin" value="dopuni" checked`, `name="nacin" value="zamijeni">`,
		`Ako zamijeniš niz „vodostaj, satni”, nestaje <strong>47</strong> vrijednosti iz razdoblja 01.01.2026. – 03.01.2026.`,
	} {
		if !strings.Contains(ravno, dio) {
			t.Errorf("pregled nema %q", dio)
		}
	}
	if _, n := uvozPegela(t, url.Values{"nacin": {"dopuni"}}); n != 49 {
		t.Errorf("dopuna je ostavila %d vrijednosti, očekivano 49", n)
	}
	if _, n := uvozPegela(t, url.Values{"nacin": {"zamijeni"}}); n != 2 {
		t.Errorf("zamjena je ostavila %d vrijednosti, očekivano 2", n)
	}
}

// Izbor se nudi samo kad arhiva niz već ima i kad izvor zna zamijeniti.
func TestPregledIzvoraNudiZamjenu(t *testing.T) {
	ima, nema, kvar := izvori.NizUvoza{Letva: "primjerovo", Velicina: "protok", Vrsta: "srednjak"}, izvori.NizUvoza{}, izvori.NizUvoza{Greska: "redak 2: krivo"}
	ima.Zateceno = 3
	for _, s := range []struct {
		format string
		niz    izvori.NizUvoza
		nudi   bool
	}{{"gkd", ima, true}, {"gkd", kvar, true}, {"gkd", nema, false}, {"arso", ima, false}} {
		p := PregledIzvora{Format: izvoriFormat(t, s.format), Nizovi: []izvori.NizUvoza{s.niz}}
		if p.NudiZamjenu() != s.nudi {
			t.Errorf("%s %+v: nudi %v", s.format, s.niz, p.NudiZamjenu())
		}
	}
	d := vrataZaTest()
	d.IzvorPregled = &PregledIzvora{Format: izvoriFormat(t, "gkd"), Nizovi: []izvori.NizUvoza{kvar}}
	html := iscrtaj(t, "uvoz_niza.html", d)
	for _, dio := range []string{"Što ne valja: redak 2: krivo", "ne zna se koliko vrijednosti nestaje"} {
		if !strings.Contains(html, dio) {
			t.Errorf("pregled nema %q", dio)
		}
	}
}
