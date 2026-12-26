package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/importer/ugovor"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Rok sažimanja iz adrese: nula vrijedi samo kad je brisanje povijesti
// uključeno, a sve što nije broj ostavlja zadani rok.
func TestRokSazimanjaIzUpita(t *testing.T) {
	for _, s := range []struct {
		days     string
		brisanje bool
		rok      int
		vrijedi  bool
	}{
		{"30", false, 30, true},
		{"0", true, 0, true},
		{"0", false, 0, false},
		{"-5", true, 0, false},
		{"", true, 0, false},
		{"mjesec", true, 0, false},
	} {
		r := httptest.NewRequest(http.MethodGet, "/administracija/baza?days="+url.QueryEscape(s.days), nil)
		if rok, ok := rokSazimanjaIzUpita(r, s.brisanje); rok != s.rok || ok != s.vrijedi {
			t.Errorf("days=%q brisanje=%v: %d %v, želi %d %v", s.days, s.brisanje, rok, ok, s.rok, s.vrijedi)
		}
	}
}

// Veličina baze: datoteke koje nema nisu greška, a datoteka koja se ne da
// pročitati ne smije izgledati kao baza od nula bajtova.
func TestVelicinaBazeKadSeNeDaProcitati(t *testing.T) {
	put := filepath.Join(t.TempDir(), "proba.db")
	for ime, n := range map[string]int{put: 40, put + "-wal": 7} {
		if err := os.WriteFile(ime, make([]byte, n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d := DBMaintPageData{DBPath: put}
	if n := ucitajVelicinuBaze(&d); len(n) != 0 || d.SizeBytes != 40 || d.WALBytes != 7 || d.VelicinaNeprocitana {
		t.Errorf("pročitana baza: %v %+v", n, d)
	}
	d = DBMaintPageData{DBPath: put + ".nema"}
	if n := ucitajVelicinuBaze(&d); len(n) != 0 || d.VelicinaNeprocitana {
		t.Errorf("datoteke nema: %v", n)
	}
	d = DBMaintPageData{DBPath: "proba\x00.db"} // staza koju nijedan sustav ne prima
	if n := ucitajVelicinuBaze(&d); !slices.Equal(n, []string{"veličina datoteke baze"}) || !d.VelicinaNeprocitana {
		t.Errorf("nečitljiva datoteka: %v", n)
	}
}

func TestRucneVezeIzObrasca(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Form = url.Values{"veza:Kanal Proba": {" kanal-1 "}, "veza:Prazna": {"  "}, "veza:Bez": {}, "area": {"1"}}
	if v := rucneVezeIzObrasca(r); len(v) != 1 || v["Kanal Proba"] != "kanal-1" {
		t.Errorf("veze: %v", v)
	}
}

// Kvar registra na stranici Održavanja: popis lokacija i stavki ostaje, a
// poruka kaže što nije pročitano. Izvješće uvoza se ne nudi dok se lokacije
// ne daju pročitati, i datoteka koja je čekala se ukloni.
func TestOdrzavanjeKadRegistarNijeProcitan(t *testing.T) {
	o, exec := novaOkolinaOdrzavanja(t)
	for _, q := range []string{`ALTER TABLE watercourses RENAME TO watercourses_nema`, `ALTER TABLE structures RENAME TO structures_nema`} {
		if err := exec(q); err != nil {
			t.Fatal(err)
		}
	}
	d := MaintenancePageData{}
	if n := o.h.ucitajRegistarOdrzavanja(t.Context(), 1, &d); !slices.Equal(n, []string{"registar vodotoka", "popis nasipa"}) {
		t.Errorf("nedostaje: %v", n)
	}

	if err := exec(`ALTER TABLE maintained_waters RENAME TO maintained_waters_nema`); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(importDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	token := uuid.NewString()
	put := filepath.Join(importDir(), token+".xlsx")
	if err := os.WriteFile(put, []byte("proba"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ukloniPrivremeniUvoz(put) })
	w := odgovor(func(w http.ResponseWriter, r *http.Request) {
		o.h.prikaziIzvjesceUvoza(w, r, o.peroOvl, &models.Area{ID: 1, SectorID: "B"}, ugovor.Report{}, token, "ugovor.xlsx", "")
	}, httptest.NewRequest(http.MethodGet, "/odrzavanje?area=1", nil), o.pero, o.peroOvl)
	kamo, err := url.QueryUnescape(w.Header().Get("Location"))
	if err != nil || w.Code != http.StatusSeeOther || !strings.Contains(kamo, "uvoz ugovora nije ponuđen") {
		t.Errorf("odgovor %d %q %v", w.Code, kamo, err)
	}
	if _, err := os.Stat(put); !os.IsNotExist(err) {
		t.Errorf("datoteka koja je čekala nije uklonjena: %v", err)
	}
}

// Datoteka koje više nema nije greška, a puna mapa ostaje na disku.
func TestUkloniPrivremeniUvoz(t *testing.T) {
	mapa := t.TempDir()
	unutra := filepath.Join(mapa, "ostaje.xlsx")
	if err := os.WriteFile(unutra, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ukloniPrivremeniUvoz(filepath.Join(mapa, "nema.xlsx"))
	ukloniPrivremeniUvoz(mapa)
	if _, err := os.Stat(unutra); err != nil {
		t.Errorf("datoteka u mapi: %v", err)
	}
	ukloniPrivremeniUvoz(unutra)
	if _, err := os.Stat(unutra); !os.IsNotExist(err) {
		t.Errorf("datoteka nije uklonjena: %v", err)
	}
}

func TestPretplateKadSektoriNisuProcitani(t *testing.T) {
	p := novaStranicaPretplata(t)
	if _, err := p.baza.Exec(`ALTER TABLE sectors RENAME TO sectors_nema`); err != nil {
		t.Fatal(err)
	}
	s := p.prikazi(t)
	if !strings.Contains(s, "popis sektora") || strings.Contains(s, `action="/pretplate/dodaj"`) || strings.Contains(s, "no such table") {
		t.Error("bez popisa sektora nova pretplata ne smije biti ponuđena, a stranica to mora reći")
	}
}

func TestNaslovnaKadSektoriNisuProcitani(t *testing.T) {
	o := novaOkolinaSastavljaca(t)
	h := &DashboardHandler{userService: o.users}
	if s := h.sektoriNaslovne(); len(s) == 0 {
		t.Fatal("sektori prije kvara nisu pročitani")
	}
	if _, err := o.baza.Exec(`ALTER TABLE sectors RENAME TO sectors_nema`); err != nil {
		t.Fatal(err)
	}
	if s := h.sektoriNaslovne(); len(s) != 0 {
		t.Errorf("sektori uz kvar: %v", s)
	}
	if k := karticaStanjaObrane(nil, nil, true, true); k.Prazno == nil || k.Prazno.Vrsta != PraznoNedostupno {
		t.Errorf("kartica bez sektora mora reći da stanje nije dostupno: %+v", k)
	}
}

// Telemetrija: upisan račun se vidi, letva s vlastitim računom je označena, a
// letva kojoj se račun ne da pročitati ostaje na popisu.
func TestTelemetrijaRacuniLetava(t *testing.T) {
	o := novaOkolinaSastavljaca(t)
	ctx := t.Context()
	repo := repository.NewHidroViewRepository(o.baza)
	for _, x := range []repository.RacunHidroView{
		{Korisnik: "zajednicki.proba", Lozinka: []byte("x")},
		{Letva: "tel-1", Korisnik: "letva.proba", Lozinka: []byte("x")},
	} {
		if err := repo.Spremi(ctx, &x); err != nil {
			t.Fatal(err)
		}
	}
	h := NewTelemetrijaHandler(func() *repository.HidroViewRepository { return repo }, nil, o.stations, nil)
	var d TelemetrijaPageData
	if !h.ucitajHV(ctx, repo, &d) || d.Korisnik != "zajednicki.proba" || d.HVGreska {
		t.Errorf("račun: %+v", d)
	}
	svoja := models.Station{ID: uuid.New(), Code: "tel-1", Name: "Svoja"}
	if l := h.redakLetve(ctx, repo, svoja); !l.Svoj || l.Korisnik != "letva.proba" {
		t.Errorf("letva s vlastitim računom: %+v", l)
	}
	if l := h.redakLetve(ctx, nil, svoja); l.Svoj || l.Naziv != "Svoja" {
		t.Errorf("bez računa u bazi: %+v", l)
	}
	if _, err := o.baza.Exec(`ALTER TABLE hidroview_racuni RENAME TO hidroview_racuni_nema`); err != nil {
		t.Fatal(err)
	}
	if l := h.redakLetve(ctx, repo, svoja); l.Naziv != "Svoja" || l.Svoj { // zapisnik nije zadan: greška ide u dnevnik programa
		t.Errorf("letva uz kvar računa: %+v", l)
	}
}
