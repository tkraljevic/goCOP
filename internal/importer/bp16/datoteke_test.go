package bp16

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gocop/internal/models"
)

// pisiDatoteku stavlja datoteku u podmapu assets izvoza
func pisiDatoteku(t *testing.T, mapa, ime string, sadrzaj []byte) {
	t.Helper()
	dir := filepath.Join(mapa, mapaDatoteka)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ime), sadrzaj, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Datoteka se nađe pod svojom oznakom, s nastavkom ili bez njega. Oznaka
// koja bi vodila izvan mape ne čita se.
func TestDatotekeIzMape(t *testing.T) {
	mapa := t.TempDir()
	src := DirSource{Dir: mapa}
	if err := src.ProvjeriFotografiju("aa-1"); err == nil || !strings.Contains(err.Error(), "nema datoteke ") {
		t.Errorf("bez mape assets: %v", err)
	}
	slika := probnaSlika(t, 4, 3)
	pisiDatoteku(t, mapa, "aa-1", slika)
	pisiDatoteku(t, mapa, "bb-2.png", slika)
	pisiDatoteku(t, mapa, "cc-3.jpg", []byte("nije slika"))
	pisiZbirku(t, mapa, "tajna", "{}")
	for _, id := range []string{"aa-1", "bb-2"} {
		b, err := src.Asset(context.Background(), id, "width=1600")
		if err != nil || !slices.Equal(b, slika) || src.ProvjeriFotografiju(id) != nil {
			t.Errorf("%s: %d bajtova, %v", id, len(b), err)
		}
	}
	for id, poruka := range map[string]string{
		"../tajna": "nije valjana", "../tajna.json": "nije valjana", "": "nije valjana", "*": "nije valjana",
		"dd-4": "nema datoteke ", "cc-3": "nije čitljiv JPEG ili PNG",
	} {
		if err := src.ProvjeriFotografiju(id); err == nil || !strings.Contains(err.Error(), poruka) {
			t.Errorf("provjera %q: %v", id, err)
		}
	}
	if _, err := src.Asset(context.Background(), "../tajna", ""); err == nil {
		t.Error("oznaka izvan mape je pročitana")
	}
	pisiDatoteku(t, mapa, "ee-5", slika)
	if err := os.Chmod(filepath.Join(mapa, mapaDatoteka, "ee-5"), 0); err != nil {
		t.Fatal(err)
	}
	if err := src.ProvjeriFotografiju("ee-5"); err == nil && os.Getuid() != 0 {
		t.Error("datoteka bez prava čitanja prošla je provjeru")
	}
}

// Fotografija kojoj nedostaje kraj ne prolazi provjeru, pa upis ne krene.
// Prije se gledao samo početak datoteke: pregled je javio da je nađena, a
// obilazak se upisao bez nje. Fotografija koju navode dva zapisa provjeri se
// jednom.
func TestOdrezanaFotografijaNeProlaziProvjeru(t *testing.T) {
	src := izvorObilazaka()
	src.zbirke["evidencije_obilaska"] = raw(
		`{"id_obilasci":1,"status":"arhivirano","dodijeljeno":"u-1","datum":"2025-05-10","opis_aktivnosti":"Obilazak","foto_1":"cijela","foto_2":"odrezana"}`,
		`{"id_obilasci":2,"status":"arhivirano","dodijeljeno":"u-1","datum":"2025-05-11","opis_aktivnosti":"Obilazak","foto_1":"cijela"}`)
	mapa := mapaIzvoza(t, src, zbirkeObilazaka)
	slika := probnaSlika(t, 200, 150)
	pisiDatoteku(t, mapa, "cijela.png", slika)
	pisiDatoteku(t, mapa, "odrezana.png", slika[:len(slika)/2])
	dir := DirSource{Dir: mapa}
	provjereno := map[string]int{}
	var zapisnik []string
	d := &lazniDnevnik{}
	deps := ObilasciDeps{Vodocuvar: d, Korisnici: map[string]KorisnikUvoza{"Ana Anić": {ID: "g-ana", Ime: "Ana Anić", AreaID: 16}}, Sektor: "B", Datoteka: dir.Asset,
		ProvjeriFotografiju: func(id string) error { provjereno[id]++; return dir.ProvjeriFotografiju(id) },
		DryRun:              true, Log: func(f string, a ...any) { zapisnik = append(zapisnik, fmt.Sprintf(f, a...)) }}
	rep, err := RunObilasci(context.Background(), dir, deps)
	if ispis := rep.Ispis(); err != nil || rep.Slika != 2 || !strings.Contains(ispis, "nađeno 1, nedostaje 1\n") ||
		!strings.Contains(ispis, "obilazak 1 od 2025-05-10, fotografija odrezana: datoteka ") || !strings.Contains(ispis, "nije čitljiv JPEG ili PNG") {
		t.Fatalf("pregled: %v\n%s", err, ispis)
	}
	if provjereno["cijela"] != 1 || provjereno["odrezana"] != 1 || len(zapisnik) != 1 || !strings.Contains(zapisnik[0], "ukupno 3") {
		t.Errorf("provjereno %v, zapisnik %q", provjereno, zapisnik)
	}
	deps.DryRun = false
	if rep, err := RunObilasci(context.Background(), dir, deps); err == nil || !strings.HasPrefix(err.Error(), "fotografija koje nedostaju: 1 od 2;") || len(d.zadaci) != 0 {
		t.Errorf("upis uz odrezanu fotografiju: %+v, %v", rep, err)
	}
}

// Kad u mapi nedostaje i jedna fotografija, upis obilazaka staje prije prvog
// zapisa, a pregled kaže koje nema. Prije se obilazak upisao bez fotografije,
// što se vidjelo samo u zapisniku.
func TestUvozObilazakaStajeBezFotografije(t *testing.T) {
	src := izvorObilazaka()
	src.zbirke["evidencije_obilaska"] = raw(
		`{"id_obilasci":1,"status":"arhivirano","dodijeljeno":"u-1","datum":"2025-05-10","opis_aktivnosti":"Obilazak","foto_1":"f1","foto_2":"f-nema"}`,
		`{"id_obilasci":2,"status":"u planu","dodijeljeno":"u-1","datum":"2025-05-13","opis_aktivnosti":"Još nije obavljeno","foto_1":"f-u-planu"}`)
	mapa := mapaIzvoza(t, src, zbirkeObilazaka)
	pisiDatoteku(t, mapa, "f1", probnaSlika(t, 40, 30))
	dir := DirSource{Dir: mapa}
	d := &lazniDnevnik{}
	deps := ObilasciDeps{Vodocuvar: d, Korisnici: map[string]KorisnikUvoza{"Ana Anić": {ID: "g-ana", Ime: "Ana Anić", AreaID: 16}},
		Sektor: "B", SamoArhivirane: true, Datoteka: dir.Asset, ProvjeriFotografiju: dir.ProvjeriFotografiju, DryRun: true}

	rep, err := RunObilasci(context.Background(), dir, deps)
	if ispis := rep.Ispis(); err != nil || rep.Upisano != 1 || rep.Slika != 1 ||
		!strings.Contains(ispis, "Fotografije u podmapi assets: nađeno 1, nedostaje 1\n") || !strings.Contains(ispis, "obilazak 1 od 2025-05-10, fotografija f-nema: nema datoteke ") {
		t.Fatalf("pregled: %v\n%s", err, ispis)
	}
	deps.DryRun = false
	if rep, err = RunObilasci(context.Background(), dir, deps); err == nil || !strings.HasPrefix(err.Error(), "fotografija koje nedostaju: 1 od 2;") ||
		!strings.Contains(err.Error(), "-bp16-bez-fotografija") || rep.Upisano != 0 || len(d.zadaci)+len(d.listovi) != 0 {
		t.Fatalf("upis bez fotografije: %+v, %v", rep, err)
	}
	deps.BezFotografija = true
	rep, err = RunObilasci(context.Background(), dir, deps)
	if ispis := rep.Ispis(); err != nil || rep.Upisano != 1 || rep.Slika != 1 || len(d.prilozi) != 1 || !strings.Contains(ispis, "Nije preneseno: obilazak 1: fotografija f-nema") {
		t.Fatalf("izričito dopušten upis: %v\n%s", err, ispis)
	}
}

// Isto vrijedi za prijave s terena. Sken koji se ne prenosi izvješće
// spomene, da se sačuva prije gašenja stare evidencije.
func TestUvozPrijavaStajeBezFotografije(t *testing.T) {
	_, repo := bazaPrijava(t)
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"users": raw(`{"id":"u-1","first_name":"Marko","last_name":"Markić"}`),
		"obavijesti_sa_terena": raw(`{"id":40,"status":"objavljeno","date_created":"2024-07-02T08:00:00Z","user_created":"u-1",` +
			`"vodocuvarsko_podrucje":"SEKTOR PROBNI","naslov":"Iz mape","slika_1":"s1","slika_2":"s2","datoteka":"d1"}`),
	}}
	mapa := mapaIzvoza(t, src, zbirkePrijava)
	pisiDatoteku(t, mapa, "s1.png", probnaSlika(t, 40, 30))
	dir := DirSource{Dir: mapa}
	deps := PrijaveDeps{Prijave: repo, Korisnici: map[string]KorisnikUvoza{"Marko Markić": {ID: "g-1", Ime: "Marko Markić"}},
		Podrucja: map[string]int{"SEKTOR PROBNI": 16}, Sektor: "B", Datoteka: dir.Asset, ProvjeriFotografiju: dir.ProvjeriFotografiju,
		IzradiPDF: func(*models.PrijavaSTerena, map[string][]byte) []byte { return []byte("%PDF-1.4\niz podataka") }, DryRun: true}

	rep, err := RunPrijave(context.Background(), dir, deps)
	if ispis := rep.Ispis(); err != nil || rep.Upisano != 1 || rep.Slika != 1 || rep.Skenova != 0 ||
		!strings.Contains(ispis, "nađeno 1, nedostaje 1\n") || !strings.Contains(ispis, "obavijest 40, fotografija s2: nema datoteke ") ||
		!strings.Contains(ispis, "skenovi potpisanih ispisa se ne prenose (1)") {
		t.Fatalf("pregled: %+v, %v\n%s", rep, err, ispis)
	}
	deps.DryRun = false
	if rep, err = RunPrijave(context.Background(), dir, deps); err == nil || !strings.HasPrefix(err.Error(), "fotografija koje nedostaju: 1 od 2;") || rep.Upisano != 0 {
		t.Fatalf("upis bez fotografije: %+v, %v", rep, err)
	}
	if p, err := repo.PoIzvoru(context.Background(), "bp16:obavijesti_sa_terena:40"); err != nil || p != nil {
		t.Fatalf("prijava je ipak upisana: %+v, %v", p, err)
	}
	deps.BezFotografija = true
	rep, err = RunPrijave(context.Background(), dir, deps)
	if ispis := rep.Ispis(); err != nil || rep.Upisano != 1 || rep.Slika != 1 || !strings.Contains(ispis, "Nije preneseno: obavijest 40, fotografija s2: nema datoteke ") {
		t.Fatalf("izričito dopušten upis: %v\n%s", err, ispis)
	}
}

// Bez zbirke s vremenom dana obilasci i dnevnici ne kreću: vrijeme i
// vodostaji lista poslije se ne dopunjavaju.
func TestUvozStajeBezVremena(t *testing.T) {
	const pocetak = "vrijeme_za_list nije dostupna. Bez zbirke vrijeme_za_list listovi ostaju bez vremena i vodostaja iz evidencije"
	greske := map[string]error{"vrijeme_za_list": errors.New("vrijeme_za_list nije dostupna")}
	d := &lazniDnevnik{}
	_, err := RunObilasci(context.Background(), pokvareniIzvor{probniIzvor: izvorObilazaka(), greske: greske}, ObilasciDeps{Vodocuvar: d})
	if err == nil || !strings.HasPrefix(err.Error(), pocetak) || !strings.Contains(err.Error(), "-bp16-bez-vremena") || len(d.zadaci) != 0 {
		t.Errorf("obilasci: %v", err)
	}
	_, deps := bazaDnevnika(t)
	if rep, err := RunJournals(context.Background(), pokvareniIzvor{probniIzvor: izvorRadova(), greske: greske}, deps); err == nil || !strings.HasPrefix(err.Error(), pocetak) || rep.Entries != 0 {
		t.Errorf("dnevnici: %+v, %v", rep, err)
	}
}

// Prekid zaustavi i provjeru fotografija, koja može trajati minutama, a
// razlog je prekid, a ne fotografije koje nedostaju.
func TestPrekidProvjereFotografija(t *testing.T) {
	src := jedanObilazak()
	src.zbirke["evidencije_obilaska"] = raw(`{"id_obilasci":1,"status":"arhivirano","dodijeljeno":"u-1","datum":"2025-05-10","opis_aktivnosti":"Obilazak","foto_1":"f1","foto_2":"f2"}`)
	for _, suho := range []bool{true, false} {
		ctx, prekini := context.WithCancel(context.Background())
		var provjereno []string
		d := depsJednogObilaska(t, dnevnikObilazaka(t))
		d.DryRun = suho
		d.ProvjeriFotografiju = func(id string) error {
			provjereno = append(provjereno, id)
			prekini()
			return errors.New("nema datoteke")
		}
		rep, err := RunObilasci(ctx, src, d)
		if !errors.Is(err, context.Canceled) || err.Error() != "provjera fotografija: context canceled" || !slices.Equal(provjereno, []string{"f1"}) || rep.Upisano != 0 {
			t.Errorf("suho %v: provjereno %q, %+v, %v", suho, provjereno, rep, err)
		}
	}
}
