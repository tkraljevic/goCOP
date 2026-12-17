package pomocnik

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sjemenka(ime, tekst string) Sjemenka {
	return Sjemenka{Ime: ime, Naslov: "Naslov " + ime, Alati: []string{"whoami"}, Kada: "kad treba", Tekst: tekst}
}

// otvorenoZnanje je prazna sjemenke.db
func otvorenoZnanje(t *testing.T) *Znanje {
	t.Helper()
	z, err := OtvoriZnanje(filepath.Join(t.TempDir(), "sjemenke.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = z.Zatvori() // probna baza; test je već odlučio
	})
	return z
}

// trazi je pretraga koja ne smije javiti grešku
func trazi(t *testing.T, z *Znanje, upit string, n int) []Pogodak {
	t.Helper()
	p, err := z.Trazi(context.Background(), upit, n)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func kljucevi(p []Pogodak) string {
	var out []string
	for _, x := range p {
		out = append(out, x.Vrsta+":"+x.Kljuc)
	}
	return strings.Join(out, ",")
}

// Svako učitavanje zamijeni ugrađene sjemenke i odlomke Pomoći inačicom iz
// programa; sjemenka administratora ostaje i ostaje u kazalu.
func TestUcitajZamijeniUgradjene(t *testing.T) {
	ctx := context.Background()
	z := otvorenoZnanje(t)
	if err := z.Ucitaj(ctx, []Sjemenka{sjemenka("stara-uputa", "zastarjela uputa o crpkama")},
		[]Odlomak{{Sidro: "a", Naslov: "Stari odlomak", Tekst: "crpke stare pomoći"}}, "0.0.1"); err != nil {
		t.Fatal(err)
	}
	if err := z.SpremiSjemenkuAdministratora(ctx, sjemenka("pravila-podrucja", "crpke na području rade po rasporedu")); err != nil {
		t.Fatal(err)
	}
	p, err := z.Trazi(ctx, "crpke", 10)
	if err != nil || len(p) != 3 {
		t.Fatalf("prije novog izdanja %s, %v", kljucevi(p), err)
	}
	if err := z.Ucitaj(ctx, []Sjemenka{sjemenka("nova-uputa", "nova uputa o crpkama")},
		[]Odlomak{{Sidro: "b", Naslov: "Novi odlomak", Tekst: "crpke nove pomoći"}}, "0.0.2"); err != nil {
		t.Fatal(err)
	}
	p, err = z.Trazi(ctx, "crpke", 10)
	if err != nil {
		t.Fatal(err)
	}
	got := kljucevi(p)
	for _, treba := range []string{"ugradjena:nova-uputa", "administrator:pravila-podrucja", "pomoc:"} {
		if !strings.Contains(got, treba) {
			t.Errorf("nakon novog izdanja nema %s: %s", treba, got)
		}
	}
	if strings.Contains(got, "stara-uputa") || len(p) != 3 {
		t.Errorf("stara ugrađena ili stari odlomak ostali: %s", got)
	}
	var izdanje string
	if err := z.db.QueryRow(`SELECT izdanje FROM sjemenke WHERE ime = 'nova-uputa'`).Scan(&izdanje); err != nil || izdanje != "0.0.2" {
		t.Errorf("izdanje %q, %v", izdanje, err)
	}
	// ponovno spremanje sjemenke administratora zamijeni tekst
	if err := z.SpremiSjemenkuAdministratora(ctx, sjemenka("pravila-podrucja", "ustave se zatvaraju po nalogu")); err != nil {
		t.Fatal(err)
	}
	if p := trazi(t, z, "ustave", 5); kljucevi(p) != "administrator:pravila-podrucja" {
		t.Errorf("izmijenjena sjemenka administratora: %s", kljucevi(p))
	}
}

// Pretraga traži oblike riječi i bez kvačica, vraća izvor i poveznicu na
// Pomoć, poštuje broj pogodaka i reže dugi tekst.
func TestTrazi(t *testing.T) {
	ctx := context.Background()
	z := otvorenoZnanje(t)
	dugo := strings.Repeat("riječ ", 2000)
	if err := z.Ucitaj(ctx, []Sjemenka{sjemenka("stadij-obrane", "Kako utvrditi stadij obrane na dionici.")},
		[]Odlomak{{Sidro: "dionica-obrana", Naslov: "Dionice — Proglašavanje obrane", Tekst: "Obranu proglašava rukovoditelj."},
			{Sidro: "dugo", Naslov: "Dugi odlomak", Tekst: dugo}}, "test"); err != nil {
		t.Fatal(err)
	}
	p, err := z.Trazi(ctx, "proglasena obrana", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 2 || p[0].Vrsta != VrstaPomoc || p[0].Poveznica != "/pomoc#dionica-obrana" {
		t.Fatalf("pogoci %+v", p)
	}
	if p[1].Kljuc != "stadij-obrane" || p[1].Poveznica != "uputa:stadij-obrane" || !p[1].Uputa() || p[1].Isjecak == "" {
		t.Errorf("uputa bez poveznice ili isječka: %+v", p[1])
	}
	if p := trazi(t, z, "obrane", 1); len(p) != 1 {
		t.Errorf("najviše jedan, dobio %d", len(p))
	}
	if p := trazi(t, z, "rijec", 1); len(p) != 1 || len([]rune(p[0].Tekst)) != najviseZnakovaPogotka+1 {
		t.Errorf("dugi tekst nije skraćen")
	}
	for _, prazan := range []string{"", "i u", `"*()`} {
		if p, err := z.Trazi(ctx, prazan, 5); err != nil || p != nil {
			t.Errorf("upit %q: %v, %v", prazan, p, err)
		}
	}
	if got := izrazPretrage("Stadij OBRANE na letvi, akt"); got != `"stad"* OR "obra"* OR "letv"* OR "akt"*` {
		t.Errorf("izraz %s", got)
	}
	if got := izrazPretrage(strings.Repeat("dionica ", 20)); strings.Count(got, "OR") != najviseRijeciUpita-1 {
		t.Errorf("dug upit: %s", got)
	}
}

// Neispravna sjemenka se ne upisuje, a pokvarena baza vraća grešku iz
// svakog koraka učitavanja.
func TestUcitajGreske(t *testing.T) {
	ctx := context.Background()
	z := otvorenoZnanje(t)
	if err := z.Ucitaj(ctx, []Sjemenka{{Ime: "Krivo Ime"}}, nil, ""); err == nil {
		t.Error("neispravna ugrađena prošla")
	}
	if err := z.SpremiSjemenkuAdministratora(ctx, Sjemenka{Ime: "bez-teksta", Naslov: "x", Kada: "x"}); err == nil {
		t.Error("sjemenka bez teksta prošla")
	}
	// svaki kvar na svojoj bazi, da padne baš taj korak
	for _, kvar := range []string{
		`DROP TABLE sjemenke`,
		`DROP TABLE odlomci_pomoci`,
		`CREATE TRIGGER bez_odlomaka BEFORE INSERT ON odlomci_pomoci BEGIN SELECT RAISE(ABORT, 'kvar'); END`,
		`DROP TABLE kazalo`,
	} {
		zk := otvorenoZnanje(t)
		if _, err := zk.db.Exec(kvar); err != nil {
			t.Fatal(err)
		}
		if err := zk.Ucitaj(ctx, nil, []Odlomak{{Sidro: "a", Naslov: "a", Tekst: "a"}}, ""); err == nil {
			t.Errorf("uz %q učitavanje prošlo", kvar)
		}
	}
	if _, err := z.db.Exec(`DROP TABLE sjemenke`); err != nil {
		t.Fatal(err)
	}
	if _, err := z.db.Exec(`DROP TABLE kazalo`); err != nil {
		t.Fatal(err)
	}
	if err := z.SpremiSjemenkuAdministratora(ctx, sjemenka("x", "y")); err == nil {
		t.Error("spremanje bez tablice prošlo")
	}
	if _, err := z.Trazi(ctx, "obrana", 5); err == nil {
		t.Error("pretraga bez kazala prošla")
	}
	z2 := otvorenoZnanje(t)
	if _, err := z2.db.Exec(`DROP TABLE kazalo`); err != nil {
		t.Fatal(err)
	}
	if err := z2.SpremiSjemenkuAdministratora(ctx, sjemenka("x", "y")); err == nil {
		t.Error("spremanje bez kazala prošlo")
	}
	if err := z2.Zatvori(); err != nil {
		t.Fatal(err)
	}
	if err := z2.Ucitaj(ctx, nil, nil, ""); err == nil {
		t.Error("učitavanje u zatvorenu bazu prošlo")
	}
	if err := z2.SpremiSjemenkuAdministratora(ctx, sjemenka("x", "y")); err == nil {
		t.Error("spremanje u zatvorenu bazu prošlo")
	}
}

// Kazalo ima stupac koji nije tekst: pretraga javlja grešku čitanja retka.
// Riječ iz sidra odlomka vrijedi više od iste riječi u tekstu drugog
// odlomka, i u drugom obliku („metoda” i „metodu”). Odlomci su izmišljeni.
func TestTraziPoSidru(t *testing.T) {
	ctx := context.Background()
	z := otvorenoZnanje(t)
	if err := z.Ucitaj(ctx, nil, []Odlomak{
		{Sidro: "potok-spominje", Naslov: "Potoci — Stari zapisi", Tekst: "Za stare zapise potoka koristi se ista metodu kao za prognoze na rijekama."},
		{Sidro: "prognoze-metoda", Naslov: "Prognoze — Kako nastaje", Tekst: "Satni lanac i dnevni model računaju se svaki sat."},
	}, "test"); err != nil {
		t.Fatal(err)
	}
	p := trazi(t, z, "metoda prognoze", 5)
	if len(p) != 2 || p[0].Poveznica != "/pomoc#prognoze-metoda" || p[0].Naslov != "Prognoze — Kako nastaje" {
		t.Errorf("prvi treba biti odlomak sa sidrom …-metoda: %+v", p)
	}
	if p := trazi(t, z, "metodu", 5); len(p) != 2 || p[0].Poveznica != "/pomoc#prognoze-metoda" {
		t.Errorf("drugi oblik riječi: %+v", p)
	}
}

// Dvoslovna oznaka („ds”) traži se točno i vuče odlomak koji je nosi;
// česte kratke riječi („uz”, „na”) ne ulaze u izraz. Odlomci su izmišljeni.
func TestTraziDvoslovnuOznaku(t *testing.T) {
	if got := izrazPretrage("ds oznaka uz prognozu, na hq"); got != `"ds" OR "ozna"* OR "progno"* OR "hq"` {
		t.Errorf("izraz %s", got)
	}
	ctx := context.Background()
	z := otvorenoZnanje(t)
	if err := z.Ucitaj(ctx, nil, []Odlomak{
		{Sidro: "prognoze-dan", Naslov: "Prognoze — Cijeli dan", Tekst: "Oznaka uz prognozu kaže koji je dan sačuvan."},
		{Sidro: "prognoze-slova", Naslov: "Prognoze — Slova uz vrijednost",
			Tekst: "Slovo s, d ili ds uz prognozu kaže iz čega je vrijednost. Oznaka ds znači oboje, a ds stoji i u tablici."},
	}, "test"); err != nil {
		t.Fatal(err)
	}
	if p := trazi(t, z, "ds oznaka uz prognozu", 5); len(p) != 2 || p[0].Poveznica != "/pomoc#prognoze-slova" {
		t.Errorf("prvi treba biti odlomak s ds: %+v", p)
	}
}

// Riječ s „dj” nalazi „đ”, „nula” nalazi „nule”, padaline nalaze kišu i
// oborine (ali ne kišomjer), unos nalazi upis, obveze nalaze dužnosti, a odlomak sa svim
// riječima upita dolazi ispred odlomka koji jednu riječ samo ponavlja.
// Odlomci su izmišljeni.
func TestTraziIstoznacniceIOblike(t *testing.T) {
	if got := izrazPretrage("uredjaj nula"); got != `("uredj"* OR "uređ"*) OR ("nula"* OR "nule" OR "nuli" OR "nulu" OR "nulom" OR "nulama" OR "nulima")` {
		t.Errorf("izraz %s", got)
	}
	if got := izrazPretrage("padaline"); got != `("padali"* OR "obori"* OR "kisa" OR "kise" OR "kisi" OR "kisu" OR "kisom")` {
		t.Errorf("izraz %s", got)
	}
	if got := izrazPretrage("unos"); got != `("unos"* OR "upis"*)` {
		t.Errorf("izraz %s", got)
	}
	ctx := context.Background()
	z := otvorenoZnanje(t)
	if err := z.Ucitaj(ctx, nil, []Odlomak{
		{Sidro: "kvar", Naslov: "Očitanja — Kvar", Tekst: "Kad mjerni uređaj stane, letva se čita ručno, a dežurni " +
			"javlja kvar i upisuje vrijeme kad su očitanja prestala stizati s terena."},
		{Sidro: "kota", Naslov: "Letve — Kota", Tekst: "Kota nule letve upisuje se u metrima."},
		{Sidro: "kisa", Naslov: "Naslovna — Vrijeme", Tekst: "Kartica pokazuje kišu u zadnja 24 sata."},
		{Sidro: "kisomjer", Naslov: "Slivovi — Kišomjer", Tekst: "Stranica kišomjera ima kartu."},
		{Sidro: "duznost", Naslov: "Djelatnici — Dužnost", Tekst: "Dužnost rukovoditelja daje uprava."},
		{Sidro: "karta-uredjivanje", Naslov: "Karta — Uređivanje", Tekst: "Uređivanje crte: uređuješ točke, uređivanje spremaš."},
	}, "test"); err != nil {
		t.Fatal(err)
	}
	slucajevi := []struct{ upit, prvi string }{
		{"mjerni uredjaj", "/pomoc#kvar"},
		{"nula letve", "/pomoc#kota"},
		{"padaline", "/pomoc#kisa"},
		{"obveze", "/pomoc#duznost"},
	}
	for _, s := range slucajevi {
		if p := trazi(t, z, s.upit, 5); len(p) == 0 || p[0].Poveznica != s.prvi {
			t.Errorf("%q: prvi treba biti %s: %+v", s.upit, s.prvi, p)
		}
	}
	for _, x := range trazi(t, z, "padaline", 5) {
		if x.Poveznica == "/pomoc#kisomjer" {
			t.Error("padaline su našle kišomjer")
		}
	}
	if p := trazi(t, z, "mjerni uredjaj", 5); len(p) != 2 || p[1].Poveznica != "/pomoc#karta-uredjivanje" {
		t.Errorf("odlomak s jednom riječju ide iza: %+v", p)
	}
}

func TestTraziGreskaRetka(t *testing.T) {
	z := otvorenoZnanje(t)
	if _, err := z.db.Exec(`INSERT INTO kazalo (naslov, alati, kada, tekst, vrsta, kljuc, poveznica)
		VALUES ('obrana', '', '', 'obrana', 'pomoc', '1', NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := z.Trazi(context.Background(), "obrana", 5); err == nil {
		t.Error("redak s praznom poveznicom pročitan bez greške")
	}
}

// Otvaranje: mapa umjesto datoteke, tablica starog oblika i pokvarena
// ugrađena sjemenka javljaju grešku, a čvor zna da znanja nema.
func TestOtvaranjeZnanja(t *testing.T) {
	dir := t.TempDir()
	zapreka := filepath.Join(dir, "datoteka")
	if err := os.WriteFile(zapreka, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OtvoriZnanje(filepath.Join(zapreka, "sjemenke.db")); err == nil {
		t.Error("baza ispod datoteke otvorena")
	}
	if _, err := PripremiZnanje(context.Background(), filepath.Join(zapreka, "sjemenke.db"), "", ""); err == nil {
		t.Error("priprema ispod datoteke prošla")
	}
	put := filepath.Join(dir, "stara.db")
	z, err := OtvoriZnanje(put)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := z.db.Exec(`DROP TABLE sjemenke`); err != nil {
		t.Fatal(err)
	}
	if _, err := z.db.Exec(`CREATE TABLE sjemenke (ime TEXT)`); err != nil {
		t.Fatal(err)
	}
	if err := z.Zatvori(); err != nil {
		t.Fatal(err)
	}
	if _, err := PripremiZnanje(context.Background(), put, "", ""); err == nil {
		t.Error("tablica starog oblika prošla")
	}
	// kazalo s imenom tablice znanja: baza se otvori, a shema ne prođe
	put3 := filepath.Join(dir, "kazalo.db")
	z3, err := OtvoriZnanje(put3)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`DROP TABLE odlomci_pomoci`, `CREATE INDEX odlomci_pomoci ON sjemenke(ime)`} {
		if _, err := z3.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := z3.Zatvori(); err != nil {
		t.Fatal(err)
	}
	if _, err := OtvoriZnanje(put3); err == nil {
		t.Error("shema uz kazalo istog imena prošla")
	}
	// datoteka koja nije baza: otvori se, ali shema ne prođe
	put2 := filepath.Join(dir, "kvar.db")
	if err := os.WriteFile(put2, []byte("nije baza, nego tekst koji SQLite ne zna pročitati"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OtvoriZnanje(put2); err == nil {
		t.Error("datoteka koja nije baza otvorena")
	}
}
