package bp16

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// mapaIzvoza sprema zbirke izvora kao datoteke, kako ih Directus izveze
func mapaIzvoza(t *testing.T, src probniIzvor, zbirke []zbirka) string {
	t.Helper()
	mapa := t.TempDir()
	for _, z := range zbirke {
		zapisi, err := zapisiZbirke(context.Background(), src, z.ime)
		if err != nil {
			t.Fatal(err)
		}
		if zapisi == nil {
			zapisi = []json.RawMessage{}
		}
		writeJSON(t, mapa, z.ime, zapisi)
	}
	return mapa
}

func pisiZbirku(t *testing.T, mapa, zbirka, sadrzaj string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(mapa, zbirka+".json"), []byte(sadrzaj), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Izvoz s greškom u zadnjoj zbirci ne smije upisati ni prvu. Poruka kaže
// zbirku, zapis i što s njim nije u redu. Prije je uvoz bez jednog stupca
// upisao prazna polja, a kasniji ispravan izvoz ih je preskočio.
func TestUvozBP16ProvjeriIzvozPrijeUpisa(t *testing.T) {
	baza, deps := registarLetvi(t)
	deps.StvoriObjekte = true
	ctx := context.Background()
	prije := brojVerzija(t, baza)
	for _, s := range []struct{ ime, zbirka, sadrzaj, poruka string }{
		{"bez stupca", "ostali_vodostaji", `[{"id":1,"vodomjer":2,"datum":"2025-06-01","vrijeme":"06:00:00","vodostaj":1},{"id":7,"vodomjer":2,"datum":"2025-06-01","vrijeme":"06:00:00"}]`,
			"zbirka ostali_vodostaji, 2. zapis (id 7): nema stupca vodostaj. Izvezi zbirku ponovno, sa svim stupcima"},
		{"bez oznake", "ostali_vodostaji", `[{"vodomjer":2}]`, "zbirka ostali_vodostaji, 1. zapis: nema stupca id. Izvezi zbirku ponovno, sa svim stupcima"},
		{"oznaka 0", "ustave", `[{"id":0,"naziv":"Ustava Probna"}]`, "zbirka ustave, 1. zapis (id 0): stupac id je prazan ili 0"},
		{"prazna oznaka", "ustave", `[{"id":null,"naziv":"Ustava Probna"}]`, "zbirka ustave, 1. zapis (id null): stupac id je prazan ili 0"},
		{"ista oznaka", "vodomjerna_letva", `[{"id":1,"naziv":"A"},{"id":2,"naziv":"B"},{"id":1,"naziv":"C"}]`,
			"zbirka vodomjerna_letva, 3. zapis (id 1): oznaka se ponavlja, istu ima 1. zapis"},
		{"vodostaj kao tekst", "ostali_vodostaji", `[{"id":1,"vodomjer":2,"datum":"2025-06-01","vrijeme":"06:00:00","vodostaj":"visok"}]`,
			"zbirka ostali_vodostaji, 1. zapis (id 1): u stupcu vodostaj piše tekst, a treba cijeli broj"},
		{"vodostaj s decimalama", "ostali_vodostaji", `[{"id":1,"vodomjer":2,"datum":"2025-06-01","vrijeme":"06:00:00","vodostaj":310.5}]`,
			"zbirka ostali_vodostaji, 1. zapis (id 1): u stupcu vodostaj piše broj 310.5, a treba cijeli broj"},
		{"cijeli objekt umjesto oznake", "vodostaji_na_crpnim_stanicama", `[{"id":1,"crpna_stanica":{"id":3},"datum":"2025-06-01","vrijeme":"06:00:00","vodostaj":1}]`,
			"zbirka vodostaji_na_crpnim_stanicama, 1. zapis (id 1): u stupcu crpna_stanica piše cijeli zapis, a treba cijeli broj"},
		{"broj umjesto teksta", "ustave", `[{"id":1,"naziv":5}]`, "zbirka ustave, 1. zapis (id 1): u stupcu naziv piše broj, a treba tekst"},
		{"zapis kao tekst", "vodomjerna_letva", `[{"id":1,"naziv":{"hr":"A"}}]`, "zbirka vodomjerna_letva, 1. zapis (id 1): u stupcu naziv piše cijeli zapis, a treba tekst"},
		{"nije zapis", "ustave", `["Ustava Probna"]`, "zbirka ustave, 1. zapis: nije zapis sa stupcima"},
		{"nije popis", "ustave", `{"errors":[]}`, "ustave: datoteka nije popis zapisa u obliku JSON: "},
	} {
		mapa := mapaIzvoza(t, evidencijaLetvi(), zbirkeOcitanja)
		pisiZbirku(t, mapa, s.zbirka, s.sadrzaj)
		if rep, err := Run(ctx, DirSource{Dir: mapa}, deps); err == nil || !strings.HasPrefix(err.Error(), s.poruka) || rep.Fetched != 0 {
			t.Errorf("%s: %+v, %v", s.ime, rep, err)
		}
	}
	// sve što izvozu nedostaje kaže odjednom
	mapa := mapaIzvoza(t, evidencijaLetvi(), zbirkeOcitanja)
	for _, z := range []string{"ustave", "ostali_vodostaji"} {
		if err := os.Remove(filepath.Join(mapa, z+".json")); err != nil {
			t.Fatal(err)
		}
	}
	_, err := Run(ctx, DirSource{Dir: mapa}, deps)
	if err == nil || err.Error() != fmt.Sprintf("nema datoteke %[1]s/ustave.json\nnema datoteke %[1]s/ostali_vodostaji.json", mapa) {
		t.Errorf("dvije datoteke manje: %v", err)
	}
	if n := brojVerzija(t, baza); n != prije {
		t.Errorf("neispravan izvoz upisao je %d zapisa", n-prije)
	}
	if rep, err := Run(ctx, DirSource{Dir: mapaIzvoza(t, evidencijaLetvi(), zbirkeOcitanja)}, deps); err != nil || rep.Inserted != 3 {
		t.Errorf("ispravan izvoz: %+v, %v", rep, err)
	}
}

// Isto vrijedi za obilaske, prijave i dnevnike: bez obveznog stupca u bilo
// kojoj zbirci nema nijednog upisa.
func TestOstaliUvoziProvjereIzvozPrijeUpisa(t *testing.T) {
	ctx := context.Background()
	baza, dnevnici := bazaDnevnika(t)
	prije := brojVerzija(t, baza)
	obilasci := &lazniDnevnik{}
	_, prijave := bazaPrijava(t)
	for _, n := range []struct {
		ime    string
		src    probniIzvor
		zbirke []zbirka
		uvoz   func(Source) error
	}{
		{"dnevnici", izvorRadova(), zbirkeDnevnika, func(s Source) error { _, err := RunJournals(ctx, s, dnevnici); return err }},
		{"obilasci", jedanObilazak(), zbirkeObilazaka, func(s Source) error { _, err := RunObilasci(ctx, s, depsJednogObilaska(t, obilasci)); return err }},
		{"prijave", probniIzvor{}, zbirkePrijava, func(s Source) error { _, err := RunPrijave(ctx, s, PrijaveDeps{Prijave: prijave}); return err }},
	} {
		for _, z := range n.zbirke {
			mapa := mapaIzvoza(t, n.src, n.zbirke)
			pisiZbirku(t, mapa, z.ime, `[{"id":1,"id_stavke":1,"id_obilasci":1}]`)
			if err := n.uvoz(DirSource{Dir: mapa}); err == nil || !strings.HasPrefix(err.Error(), "zbirka "+z.ime+", 1. zapis") ||
				!strings.Contains(err.Error(), "nema stupca ") {
				t.Errorf("%s, %s: %v", n.ime, z.ime, err)
			}
		}
	}
	if n := brojVerzija(t, baza); n != prije || len(obilasci.zadaci)+len(obilasci.listovi) != 0 {
		t.Errorf("neispravan izvoz upisao je %d zapisa dnevnika i %d obilazaka", n-prije, len(obilasci.zadaci))
	}
}

// Izvoz s omotačem {"data": […]} i oznakom BOM čita se kao i goli popis.
func TestCitanjeIzMapeOmotacIBOM(t *testing.T) {
	mapa := t.TempDir()
	for ime, sadrzaj := range map[string]string{
		"goli": `[{"id":1}]`, "omotac": ` {"data":[{"id":1}]}`, "bom": "\xef\xbb\xbf[{\"id\":1}]", "oboje": "\xef\xbb\xbf{\"data\":[{\"id\":1}]}\n",
	} {
		pisiZbirku(t, mapa, ime, sadrzaj)
		zapisi, err := DirSource{Dir: mapa}.Items(context.Background(), ime)
		if err != nil || len(zapisi) != 1 || string(zapisi[0]) != `{"id":1}` {
			t.Errorf("%s: %s, %v", ime, zapisi, err)
		}
	}
}

// Prazna zbirka, zbirka bez stupca koji nije nužan i zbirka točno okruglog
// broja zapisa ne prekidaju uvoz, ali se ispišu.
func TestUpozorenjaIzvoza(t *testing.T) {
	src := evidencijaLetvi()
	var letve []string
	for i := 1; i <= 100; i++ {
		letve = append(letve, fmt.Sprintf(`{"id":%d,"naziv":"Letva %d"}`, i, i))
	}
	mapa := mapaIzvoza(t, src, zbirkeOcitanja)
	pisiZbirku(t, mapa, "vodomjerna_letva", "["+strings.Join(letve, ",")+"]")
	pisiZbirku(t, mapa, "ustave", `[{"id":1,"naziv":"Ustava Probna"}]`)
	pisiZbirku(t, mapa, "ostali_vodostaji", `[]`)
	_, upozorenja, err := procitaj(context.Background(), DirSource{Dir: mapa}, zbirkeOcitanja, false)
	if err != nil || !slices.Equal(upozorenja, []string{
		"zbirka ustave nema stupce status, pa se ti podaci ne prenose",
		"zbirka vodomjerna_letva ima točno 100 zapisa. Provjeri nije li izvoz odrezan",
		"zbirka ostali_vodostaji je prazna",
	}) {
		t.Errorf("upozorenja: %q, %v", upozorenja, err)
	}
	for n, odrezano := range map[int]bool{1: false, 10: false, 50: false, 100: true, 101: false, 200: false, 250: true, 500: true, 1000: true, 2500: true, 5000: true, 10000: true, 38366: false} {
		if izgledaOdrezano(n) != odrezano {
			t.Errorf("%d zapisa: odrezano %v", n, !odrezano)
		}
	}
}

// Upis koji pokazuje na stavku koje nema ostaje bez lokacije, a izvješće
// kaže koliko ih je: tako izgleda odrezan izvoz stavki.
func TestUvozDnevnikaBezStavki(t *testing.T) {
	_, deps := bazaDnevnika(t)
	deps.DryRun = true
	src := izvorRadova()
	src.zbirke["a02_stavke"], src.zbirke["a03_evidencija_radova"] = nil, nil
	rep, err := RunJournals(context.Background(), src, deps)
	if err != nil || rep.Unmatched == 0 || !slices.ContainsFunc(rep.Upozorenja, func(u string) bool {
		return strings.HasPrefix(u, "zapisa kojima u zbirci a02_stavke nema stavke: ")
	}) {
		t.Errorf("bez stavki: %+v, %v", rep, err)
	}
}

// Izvoz obavijesti bez stupca s vodom ne ruši uvoz: prijava ostaje bez vode,
// a upozorenje kaže da stupca nema.
func TestObavijestBezStupcaVode(t *testing.T) {
	if v := vodotokObavijesti(nil, map[int]string{0: "Kanal Probni"}); v != "" {
		t.Errorf("voda: %q", v)
	}
}

// Mjesto prijave izvezeno kao tekst zaustavi uvoz porukom koja kaže što
// treba. Prije je pisalo „piše tekst, a treba tekst”.
func TestMjestoPrijaveKaoTekst(t *testing.T) {
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"users":                raw(`{"id":"u-1","first_name":"Marko","last_name":"Markić"}`),
		"obavijesti_sa_terena": raw(`{"id":7,"status":"objavljeno","date_created":"2024-07-03T08:00:00Z","user_created":"u-1","naslov":"Odron","lokacija":"45.6, 18.7"}`),
	}}
	_, err := RunPrijave(context.Background(), src, PrijaveDeps{DryRun: true})
	if err == nil || !strings.HasSuffix(err.Error(), "(id 7): u stupcu lokacija piše tekst, a treba cijeli zapis") {
		t.Errorf("mjesto kao tekst: %v", err)
	}
}

// Zapis kojem se datum ili vrijeme ne da pročitati nabroji se po oznaci, a
// očitanja bez vremena, kojima se uzima sedam sati, prebroje se.
func TestNecitljivoVrijemeOcitanja(t *testing.T) {
	_, deps := registarLetvi(t)
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"vodomjerna_letva": raw(`{"id":1,"naziv":"Dunav - Budapest (HU)"}`),
		"ostali_vodostaji": raw(
			`{"id":1,"vodomjer":1,"datum":"2025-06-01","vrijeme":"","vodostaj":310}`,
			`{"id":2,"vodomjer":1,"datum":"2025-06-02","vrijeme":"07:00","vodostaj":320}`,
			`{"id":3,"vodomjer":1,"datum":"2025-06-03","vrijeme":"07:00:00","vodostaj":330}`),
	}}
	rep := dvaputUvezi(t, src, deps)
	if rep.Inserted != 2 || rep.USedam != 1 || !strings.Contains(rep.Summary(), ", preskočeno zbog nečitljivog datuma ili vremena 1") {
		t.Errorf("sažetak: %s", rep.Summary())
	}
	for _, redak := range []string{
		"Preskočeno, treba datum kao 2025-06-01 i vrijeme kao 07:00:00: ostali_vodostaji, zapis 2: datum „2025-06-02”, vrijeme „07:00”\n",
		"Očitanja bez vremena, uzima se 07:00: 1\n",
	} {
		if !strings.Contains(rep.Ispis(), redak) {
			t.Errorf("nema %q:\n%s", redak, rep.Ispis())
		}
	}
	if o := ocitanjaLetve(t, deps, "budapest"); len(o) != 2 {
		t.Errorf("očitanja: %+v", o)
	}
}
