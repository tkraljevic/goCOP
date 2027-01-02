package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Stariji program zna samo naziv i prag; noviji je dodao vodotok i
// opomenu. Kad stariji izmijeni zapis, polja novijeg ostaju.
type stariZapis struct {
	Naziv string `json:"naziv"`
	Prag  int    `json:"prag,omitempty"`
}

func payloadMapa(t *testing.T, rec *Recorder, entity, id string) map[string]any {
	t.Helper()
	v, err := rec.Latest(context.Background(), entity, id)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(v.Payload, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

var brojac int

// novijaVerzija upisuje verziju kakvu bi napisao noviji program na drugom čvoru
func novijaVerzija(t *testing.T, rec *Recorder, entity, id, payload string, shema int) {
	t.Helper()
	brojac++
	vid := fmt.Sprintf("01990000-0000-7000-8000-%012d", brojac)
	if _, err := rec.Apply(context.Background(), []Version{{VersionID: vid, Entity: entity, EntityID: id, NodeID: "noviji",
		Payload: json.RawMessage(payload), CreatedAt: time.Now(), SchemaVersion: shema}}); err != nil {
		t.Fatal(err)
	}
}

func TestStarijiProgramCuvaNepoznataPolja(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "stari")
	ctx := context.Background()

	novijaVerzija(t, rec, "polja_a", "st-1", `{"naziv":"Županja","prag":600,"vodotok":"Sava","opomena":{"cm":650}}`, 1)
	if _, err := rec.Record(ctx, db, "polja_a", "st-1", stariZapis{Naziv: "Županja (Sava)", Prag: 610}); err != nil {
		t.Fatal(err)
	}
	m := payloadMapa(t, rec, "polja_a", "st-1")
	if m["naziv"] != "Županja (Sava)" || m["prag"] != float64(610) {
		t.Errorf("poznata polja nisu iz nove verzije: %v", m)
	}
	if m["vodotok"] != "Sava" || m["opomena"] == nil {
		t.Errorf("nepoznata polja novijeg programa izgubljena: %v", m)
	}

	// Ispražnjeno poznato polje (omitempty ga izbaci iz tijela) ne smije
	// oživjeti iz prethodne verzije
	if _, err := rec.Record(ctx, db, "polja_a", "st-1", stariZapis{Naziv: "Županja"}); err != nil {
		t.Fatal(err)
	}
	m = payloadMapa(t, rec, "polja_a", "st-1")
	if _, ima := m["prag"]; ima {
		t.Errorf("ispražnjeni prag je oživio: %v", m)
	}
	if m["vodotok"] != "Sava" {
		t.Errorf("nepoznato polje se izgubilo pri drugoj izmjeni: %v", m)
	}

	// Arhiviranje također čuva nepoznato
	if _, err := rec.Archive(ctx, db, "polja_a", "st-1", stariZapis{Naziv: "Županja"}); err != nil {
		t.Fatal(err)
	}
	if m = payloadMapa(t, rec, "polja_a", "st-1"); m["vodotok"] != "Sava" {
		t.Errorf("spomenik je izgubio nepoznato polje: %v", m)
	}
}

// Ugrađena struktura i polje s json:"-": poznata su kako ih vidi encoding/json
type ugradjeni struct {
	Naziv string `json:"naziv"`
	Tajna string `json:"-"`
}
type omotac struct {
	ugradjeni
	Lozinka string `json:"lozinka,omitempty"`
}

func TestPoznataPoljaUgradjeneStrukture(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "stari")
	ctx := context.Background()

	novijaVerzija(t, rec, "polja_b", "u-1", `{"naziv":"a","lozinka":"x","Tajna":"stara","novo":1}`, 1)
	if _, err := rec.Record(ctx, db, "polja_b", "u-1", omotac{ugradjeni: ugradjeni{Naziv: "b"}}); err != nil {
		t.Fatal(err)
	}
	m := payloadMapa(t, rec, "polja_b", "u-1")
	if _, ima := m["lozinka"]; ima {
		t.Errorf("polje ugrađene/omotane strukture je oživjelo: %v", m)
	}
	if m["novo"] != float64(1) {
		t.Errorf("nepoznato polje izgubljeno: %v", m)
	}
	// "Tajna" ima json:"-": ovaj je program nikad ne piše, pa je za njega nepoznata
	if m["Tajna"] != "stara" {
		t.Errorf("polje koje program ne zapisuje (json:\"-\") treba prenijeti: %v", m)
	}
}

func TestMapaIIskljuceniEntitetiNePrenoseNista(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "stari")
	ctx := context.Background()

	novijaVerzija(t, rec, "polja_c", "m-1", `{"a":"1","b":"2"}`, 1)
	if _, err := rec.Record(ctx, db, "polja_c", "m-1", map[string]string{"a": "3"}); err != nil {
		t.Fatal(err)
	}
	if m := payloadMapa(t, rec, "polja_c", "m-1"); len(m) != 1 {
		t.Errorf("mapa zna sva svoja polja, ništa se ne prenosi: %v", m)
	}

	BezPrijenosaPolja("polja_d")
	novijaVerzija(t, rec, "polja_d", "p-1", `{"naziv":"x","potpisano":"staro"}`, 1)
	if _, err := rec.Record(ctx, db, "polja_d", "p-1", stariZapis{Naziv: "y"}); err != nil {
		t.Fatal(err)
	}
	if m := payloadMapa(t, rec, "polja_d", "p-1"); m["potpisano"] != nil {
		t.Errorf("potpisanom zapisu staro polje ne smije prijeći u novu verziju: %v", m)
	}

	UmiroviPolja("polja_e", "ukinuto")
	novijaVerzija(t, rec, "polja_e", "p-2", `{"naziv":"x","ukinuto":1,"novo":2}`, 1)
	if _, err := rec.Record(ctx, db, "polja_e", "p-2", stariZapis{Naziv: "y"}); err != nil {
		t.Fatal(err)
	}
	if m := payloadMapa(t, rec, "polja_e", "p-2"); m["ukinuto"] != nil || m["novo"] != float64(2) {
		t.Errorf("umirovljeno polje mora otpasti, novo ostati: %v", m)
	}
}

func TestZapisNovijeShemeSeNeUredjuje(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "stari")
	ctx := context.Background()

	var javljeno []Novost
	rec.NaNovost(func(n Novost) { javljeno = append(javljeno, n) })
	novijaVerzija(t, rec, "shema_a", "z-1", `{"naziv":"x"}`, 3)

	_, err := rec.Record(ctx, db, "shema_a", "z-1", stariZapis{Naziv: "y"})
	var ns *NovijaShemaError
	if !errors.As(err, &ns) || !errors.Is(err, ErrNovijaShema) || ns.Shema != 3 || ns.Lokalna != SchemaVersion {
		t.Fatalf("očekivana NovijaShemaError, dobiveno %v", err)
	}
	if !strings.HasSuffix(err.Error(), "— nadogradi program prije uređivanja") {
		t.Errorf("bez imena aplikacije: %q", err)
	}
	rec.PostaviImeAplikacije("goCOP")
	if _, err := rec.Record(ctx, db, "shema_a", "z-1", stariZapis{Naziv: "y"}); err == nil ||
		!strings.HasSuffix(err.Error(), "— nadogradi goCOP prije uređivanja") {
		t.Errorf("poruka ne kaže što učiniti: %v", err)
	}
	if _, err := rec.Archive(ctx, db, "shema_a", "z-1", stariZapis{}); !errors.Is(err, ErrNovijaShema) {
		t.Errorf("ni arhivirati se ne smije: %v", err)
	}
	if err := rec.SmijePisati(ctx, db, "shema_a", "z-1"); !errors.Is(err, ErrNovijaShema) {
		t.Errorf("provjera prije upisa ne kaže što i upis: %v", err)
	}
	if err := rec.SmijePisati(ctx, db, "shema_a", "nema-ga"); err != nil {
		t.Errorf("zapis bez verzija smije se pisati: %v", err)
	}
	if len(javljeno) != 1 || javljeno[0].Shema != 3 {
		t.Errorf("novost nije javljena: %+v", javljeno)
	}

	// Kad se program nadogradi i zna shemu 3, uređuje i piše shemu 3. Sheme
	// su zajedničke cijelom procesu, pa se na kraju testa vraćaju.
	PostaviShemu("shema_a", 3)
	t.Cleanup(func() {
		shemeMu.Lock()
		defer shemeMu.Unlock()
		delete(sheme, "shema_a")
	})
	if err := rec.SmijePisati(ctx, db, "shema_a", "z-1"); err != nil {
		t.Errorf("nakon nadogradnje smije se pisati: %v", err)
	}
	if _, err := rec.Record(ctx, db, "shema_a", "z-1", stariZapis{Naziv: "y"}); err != nil {
		t.Fatal(err)
	}
	v, _ := rec.Latest(ctx, "shema_a", "z-1")
	if v.SchemaVersion != 3 {
		t.Errorf("verzija nosi shemu %d, očekivano 3", v.SchemaVersion)
	}
	// ostali entiteti i dalje pišu prvu shemu
	rec.Record(ctx, db, "shema_b", "z-2", stariZapis{Naziv: "y"})
	if v, _ := rec.Latest(ctx, "shema_b", "z-2"); v.SchemaVersion != SchemaVersion {
		t.Errorf("shema drugog entiteta: %d", v.SchemaVersion)
	}
}

func TestNovostiNakonPokretanja(t *testing.T) {
	db := openTestDB(t)
	pisac := New(db, "noviji")
	novijaVerzija(t, pisac, "shema_c", "z-1", `{}`, 2)
	novijaVerzija(t, pisac, "nepoznati_ent", "n-1", `{}`, 1)
	novijaVerzija(t, pisac, "poznati_ent", "p-1", `{}`, 1)

	PoznatiEntiteti("shema_c", "poznati_ent")
	t.Cleanup(func() {
		shemeMu.Lock()
		poznatiEnt = map[string]bool{}
		shemeMu.Unlock()
	})
	rec := New(db, "stari")
	if err := rec.UcitajNovosti(context.Background()); err != nil {
		t.Fatal(err)
	}
	n := rec.Novosti()
	if len(n) != 2 || n[0].Entity != "nepoznati_ent" || !n[0].Nepoznat || n[1].Entity != "shema_c" || n[1].Shema != 2 {
		t.Errorf("novosti: %+v", n)
	}
}

// Sažimanje ne smije spustiti granicu autora: zadnja verzija svakog autora
// ostaje i kad je zapis poslije izmijenio netko drugi.
func TestSazimanjeCuvaGranicuAutora(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	a, b := New(db, "a"), New(db, "b")
	a.Record(ctx, db, "zapisi", "z-1", stariZapis{Naziv: "1"})
	a.Record(ctx, db, "zapisi", "z-1", stariZapis{Naziv: "2"})
	time.Sleep(2 * time.Millisecond)
	b.Record(ctx, db, "zapisi", "z-1", stariZapis{Naziv: "3"})
	prije, _ := a.Frontier(ctx)
	if _, err := a.Compact(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	poslije, _ := a.Frontier(ctx)
	if poslije["a"] != prije["a"] || poslije["b"] != prije["b"] {
		t.Errorf("granica se pomaknula: prije %v, poslije %v", prije, poslije)
	}
	if h, _ := a.History(ctx, "zapisi", "z-1"); len(h) != 2 {
		t.Errorf("ostaju zadnja verzija zapisa i zadnja verzija autora a, ostalo %d", len(h))
	}
}

// Nepoznat entitet čije su neke verzije i novije sheme broji se jednom
func TestNovostiNepoznatogEntitetaBezDvostrukogBrojanja(t *testing.T) {
	db := openTestDB(t)
	pisac := New(db, "noviji")
	novijaVerzija(t, pisac, "buduci_ent", "b-1", `{}`, 1)
	novijaVerzija(t, pisac, "buduci_ent", "b-2", `{}`, 2)
	novijaVerzija(t, pisac, "buduci_ent", "b-3", `{}`, 2)

	PoznatiEntiteti("nesto_drugo")
	t.Cleanup(func() {
		shemeMu.Lock()
		poznatiEnt = map[string]bool{}
		shemeMu.Unlock()
	})
	rec := New(db, "stari")
	var javljeno []Novost
	rec.NaNovost(func(n Novost) { javljeno = append(javljeno, n) })
	if err := rec.UcitajNovosti(context.Background()); err != nil {
		t.Fatal(err)
	}
	n := rec.Novosti()
	if len(n) != 1 || !n[0].Nepoznat || n[0].Verzija != 3 || n[0].Shema != 2 {
		t.Errorf("novosti: %+v", n)
	}
	if len(javljeno) != 1 || javljeno[0].Verzija != 3 {
		t.Errorf("javljeno: %+v", javljeno)
	}
}

// Nepoznati entiteti pamte se zasebno do ograde, a ime koje nije ime
// entiteta i sve iznad ograde pod jednim imenom; javi se jednom po imenu.
// Poznat entitet novije sheme pamti se i kad je ograda puna.
func TestNovostiOgradjene(t *testing.T) {
	PoznatiEntiteti("poznati_ent")
	t.Cleanup(func() {
		shemeMu.Lock()
		poznatiEnt = map[string]bool{}
		shemeMu.Unlock()
	})
	rec := New(openTestDB(t), "stari")
	javljeno := 0
	rec.NaNovost(func(Novost) { javljeno++ })
	rec.nov.zabiljezi("ustave", 1, 1)
	rec.nov.zabiljezi(strings.Repeat("x", 65), 1, 1)
	rec.nov.zabiljezi("Ustave <b>", 1, 1)
	for i := range 2 * najviseNovosti {
		rec.nov.zabiljezi(fmt.Sprintf("x%d", i), 1, 1)
	}
	rec.nov.zabiljezi("ustave", 1, 1)
	rec.nov.zabiljezi("poznati_ent", 2, 1)
	n := rec.Novosti()
	poIme := map[string]Novost{}
	for _, x := range n {
		poIme[x.Entity] = x
	}
	if len(n) != najviseNovosti+1 || poIme["ustave"].Verzija != 2 || poIme[OstaliEntiteti].Verzija != najviseNovosti+4 || poIme["poznati_ent"].Shema != 2 {
		t.Errorf("%d novosti; ustave %+v, ostali %+v, poznati %+v", len(n), poIme["ustave"], poIme[OstaliEntiteti], poIme["poznati_ent"])
	}
	if javljeno != len(n) {
		t.Errorf("javljeno %d puta za %d novosti", javljeno, len(n))
	}
}

// Bez imena aplikacije (knjiga bez imena, prazno ime ili greška složena
// izvan knjige) poruka kaže „nadogradi program”
func TestImeAplikacijeBezImena(t *testing.T) {
	var bez *Recorder
	rec := New(openTestDB(t), "stari")
	rec.PostaviImeAplikacije("")
	if bez.ImeAplikacije() != "program" || rec.ImeAplikacije() != "program" {
		t.Errorf("ime bez imena: %q, %q", bez.ImeAplikacije(), rec.ImeAplikacije())
	}
	if e := (&NovijaShemaError{Entity: "letve", EntityID: "z-1"}).Error(); !strings.HasSuffix(e, "— nadogradi program prije uređivanja") {
		t.Errorf("greška bez imena programa: %q", e)
	}
}

// Polje koje se od poznatog razlikuje samo veličinom slova nije nepoznato, pa
// se u novu verziju ne prenosi; stvarno nepoznato ostaje
func TestPoljeDrukcijeSamoVelicinomSlova(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "stari")
	UmiroviPolja("polja_v", "ukinuto")
	novijaVerzija(t, rec, "polja_v", "v-1", `{"NAZIV":"x","Ukinuto":1,"Novo":2}`, 1)
	if _, err := rec.Record(context.Background(), db, "polja_v", "v-1", stariZapis{Naziv: "y"}); err != nil {
		t.Fatal(err)
	}
	m := payloadMapa(t, rec, "polja_v", "v-1")
	if m["NAZIV"] != nil || m["Ukinuto"] != nil || m["Novo"] != float64(2) || m["naziv"] != "y" {
		t.Errorf("sadržaj nove verzije: %v", m)
	}
	// poznato polje koje je u novoj verziji prazno, pa ga u njoj nema
	novijaVerzija(t, rec, "polja_v", "v-2", `{"naziv":"x","PRAG":7}`, 1)
	if _, err := rec.Record(context.Background(), db, "polja_v", "v-2", stariZapis{Naziv: "x"}); err != nil {
		t.Fatal(err)
	}
	if m := payloadMapa(t, rec, "polja_v", "v-2"); len(m) != 1 {
		t.Errorf("poznato polje je preneseno: %v", m)
	}
}

// Dva nepoznata polja koja se razlikuju samo veličinom slova prenose se oba
func TestNepoznataPoljaRazlikeUSlovima(t *testing.T) {
	db := openTestDB(t)
	rec := New(db, "stari")
	for i := range 20 { // redoslijed mape je slučajan
		novijaVerzija(t, rec, "polja_v2", "v-1", `{"naziv":"x","novo":1,"Novo":2}`, 1)
		if _, err := rec.Record(context.Background(), db, "polja_v2", "v-1", stariZapis{Naziv: "y"}); err != nil {
			t.Fatal(err)
		}
		if m := payloadMapa(t, rec, "polja_v2", "v-1"); m["novo"] != float64(1) || m["Novo"] != float64(2) || m["naziv"] != "y" {
			t.Fatalf("%d. put: %v", i, m)
		}
	}
}

// Uz zadano pravilo nova se verzija nastavlja na onu koju ono izabere: na nju
// pokazuje, iz nje prenosi nepoznata polja i njezinu shemu gleda. Kad pravilo
// ne izabere nijednu, i kod drugih entiteta, prethodna je zadnja.
func TestPrethodnaPoPravilu(t *testing.T) {
	baza, ctx := openTestDB(t), context.Background()
	rec := New(baza, "ured")
	PostaviPrethodnu("prethodna_a", func(povijest []Version) Version { // prva koja nije prijava
		for _, v := range povijest {
			if !strings.Contains(string(v.Payload), "prijava") {
				return v
			}
		}
		return Version{}
	})
	t.Cleanup(func() {
		shemeMu.Lock()
		defer shemeMu.Unlock()
		delete(prethodne, "prethodna_a")
	})
	for _, s := range []struct {
		entitet, id string
		verzije     []string
		shema       []int
		nastavlja   int // koja od njih je prethodna
		boja        any
		novija      bool
	}{
		{"prethodna_a", "z-1", []string{`{"boja":"nova"}`, `{"boja":"stara","prijava":1}`}, []int{1, 1}, 0, "nova", false},
		{"prethodna_b", "z-1", []string{`{"boja":"nova"}`, `{"boja":"stara","prijava":1}`}, []int{1, 1}, 1, "stara", false},
		{"prethodna_a", "z-2", []string{`{"boja":"stara","prijava":1}`, `{"boja":"druga","prijava":2}`}, []int{1, 1}, 1, "druga", false},
		{"prethodna_a", "z-3", []string{`{"boja":"nova"}`, `{"boja":"stara","prijava":1}`}, []int{99, 1}, 0, nil, true},
		{"prethodna_a", "z-4", []string{`{"boja":"nova"}`, `{"boja":"stara","prijava":1}`}, []int{1, 99}, 0, "nova", false},
	} {
		for i, sadrzaj := range s.verzije {
			novijaVerzija(t, rec, s.entitet, s.id, sadrzaj, s.shema[i])
		}
		povijest, err := rec.History(ctx, s.entitet, s.id)
		if err != nil {
			t.Fatal(err)
		}
		_, err = rec.Record(ctx, baza, s.entitet, s.id, stariZapis{Naziv: "zapis"})
		if errors.Is(err, ErrNovijaShema) != s.novija || err != nil && !s.novija {
			t.Errorf("%s/%s: greška %v, a novija shema %v", s.entitet, s.id, err, s.novija)
		}
		if err != nil {
			continue
		}
		v, err := rec.Latest(ctx, s.entitet, s.id)
		if err != nil {
			t.Fatal(err)
		}
		if treba := povijest[len(povijest)-1-s.nastavlja].VersionID; v.Supersedes != treba {
			t.Errorf("%s/%s: nastavlja se na %s, a treba na %s", s.entitet, s.id, v.Supersedes, treba)
		}
		if m := payloadMapa(t, rec, s.entitet, s.id); m["boja"] != s.boja {
			t.Errorf("%s/%s: preneseno %v, a treba %v", s.entitet, s.id, m["boja"], s.boja)
		}
	}
	// VazecaVerzija, Vazeca, VazecaIn i PovijestU za prazan zapis, entitet s
	// pravilom i entitet bez pravila te zatvorenu bazu.
	if v := VazecaVerzija("prethodna_a", nil); v.VersionID != "" {
		t.Errorf("VazecaVerzija na praznoj povijesti: %+v", v)
	}
	if _, err := rec.Vazeca(ctx, "prethodna_a", "nema-takvog"); !errors.Is(err, ErrNoVersion) {
		t.Errorf("Vazeca za nepostojeći zapis: %v", err)
	}
	novijaVerzija(t, rec, "prethodna_a", "z-v", `{"boja":"prva"}`, 1)
	novijaVerzija(t, rec, "prethodna_a", "z-v", `{"boja":"druga","prijava":1}`, 1)
	if v, err := rec.Vazeca(ctx, "prethodna_a", "z-v"); err != nil || !strings.Contains(string(v.Payload), "prva") {
		t.Errorf("Vazeca s pravilom: %+v, %v", v, err)
	}
	if pov, err := rec.PovijestU(ctx, baza, "prethodna_a", "z-v"); err != nil || len(pov) != 2 {
		t.Errorf("PovijestU: len=%d err=%v", len(pov), err)
	}
	baza.Close()
	if _, err := rec.Vazeca(ctx, "prethodna_a", "z-v"); err == nil {
		t.Error("Vazeca na zatvorenoj bazi nije javio grešku")
	}
}
