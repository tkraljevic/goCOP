package svjeza

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gocop/internal/arhiva"
	"gocop/internal/db"
	"gocop/internal/javnivodostaji"
)

// Letve, vode i brojevi u ovim provjerama su izmišljeni.

// letvaNaVodi upiše letvu uz vodotok (šifra i ime) i jedno očitanje
// 24. 11. u 10 h.
func letvaNaVodi(t *testing.T, u *Ulagac, letva, sifraVode, imeVode string) {
	t.Helper()
	if _, err := u.Baza.Exec(`INSERT INTO stations (id, code, name, watercourse, watercourse_code, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, datetime('now'), datetime('now'))`, "st-"+letva, letva, "Letva "+letva, imeVode, sifraVode); err != nil {
		t.Fatal(err)
	}
	upisi(t, u, letva, javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 120, nil, nil, "")
}

// vodotok upiše vodotok u registar.
func upisiVodotok(t *testing.T, u *Ulagac, sifra, ime, utok string) {
	t.Helper()
	if _, err := u.Baza.Exec(`INSERT INTO watercourses (code, official_name, name, flows_into) VALUES (?, ?, ?, ?)`,
		sifra, ime, ime, utok); err != nil {
		t.Fatal(err)
	}
}

// mapeStabla su mape u stablu: letva → sliv.
func mapeStabla(t *testing.T, koren string) map[string]string {
	t.Helper()
	m, err := arhiva.Letve(koren)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Letva bez mape i bez arhive dobije mapu po toku vode: drava kad njezina
// voda lancem „ulijeva se u” stiže do Drave, a inače dunav. Ide se po
// šifri vodotoka, jer isto ime nose dvije vode; po imenu samo kad je
// jednoznačno.
func TestNovaMapaPoTokuVode(t *testing.T) {
	u, koren := cvor(t)
	upisiVodotok(t, u, "proba-karasica-1", "Proba Karašica", "proba-vucica")
	upisiVodotok(t, u, "proba-vucica", "Proba Vučica", "Drava")
	upisiVodotok(t, u, "proba-karasica-2", "Proba Karašica", "Dunav")
	upisiVodotok(t, u, "proba-potok", "Proba Potok", "proba-vucica")
	letvaNaVodi(t, u, "uz-dravu", "proba-karasica-1", "Proba Karašica")
	letvaNaVodi(t, u, "uz-dunav", "proba-karasica-2", "Proba Karašica")
	letvaNaVodi(t, u, "po-imenu", "", "Proba Potok")          // bez šifre, ime jednoznačno
	letvaNaVodi(t, u, "dvije-vode", "", "Proba Karašica")     // bez šifre, ime nose dvije vode
	letvaNaVodi(t, u, "kruzni-tok", "proba-kruzi-1", "Kruži") // lanac koji se vrti u krug
	upisiVodotok(t, u, "proba-kruzi-1", "Kruži", "proba-kruzi-2")
	upisiVodotok(t, u, "proba-kruzi-2", "Kruži dalje", "proba-kruzi-1")

	iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(iz.NoveMape) != 5 || len(iz.BezMape) != 0 || len(iz.Preskocene) != 0 {
		t.Fatalf("nove mape %v, bez mape %v, preskočene %v", iz.NoveMape, iz.BezMape, iz.Preskocene)
	}
	m := mapeStabla(t, koren)
	for letva, sliv := range map[string]string{"uz-dravu": "drava", "uz-dunav": "dunav", "po-imenu": "drava",
		"dvije-vode": "dunav", "kruzni-tok": "dunav"} {
		if m[letva] != sliv {
			t.Errorf("%s je u %q, želim %q", letva, m[letva], sliv)
		}
	}
	if r := redci(t, koren, "drava", "uz-dravu", "hv-uzivo", "vodostaj"); len(r) != 1 || r[0].Vrijednost != 120 {
		t.Errorf("uloženo u novu mapu: %+v", r)
	}
}

// Registar vodotoka koji se ne da pročitati ne smije poslati letvu u
// krivi sliv: letva se preskoči s greškom, a mapa se ne napravi.
func TestNovaMapaBezRegistraVodotoka(t *testing.T) {
	u, koren := cvor(t)
	letvaNaVodi(t, u, "bez-registra", "proba-voda", "Proba Voda")
	if _, err := u.Baza.Exec(`ALTER TABLE watercourses RENAME TO watercourses_pokvareno`); err != nil {
		t.Fatal(err)
	}
	iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(iz.NoveMape) != 0 || len(iz.Preskocene) != 1 || iz.Preskocene[0].Kljuc != "bez-registra" {
		t.Errorf("nove mape %v, preskočene %v", iz.NoveMape, iz.Preskocene)
	}
	if m := mapeStabla(t, koren); m["bez-registra"] != "" {
		t.Errorf("napravljena je mapa bez registra u %q", m["bez-registra"])
	}
}

// probnaArhiva izgradi arhivu iz zasebnog stabla i otvori je samo za
// čitanje.
func probnaArhiva(t *testing.T, datoteke map[string]string) (put string, ro *sql.DB) {
	t.Helper()
	stablo := t.TempDir()
	for ime, sadrzaj := range datoteke {
		p := filepath.Join(stablo, ime)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(sadrzaj), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put = filepath.Join(t.TempDir(), "vodostaji.db")
	if _, err := arhiva.Izgradi(stablo, put, "", nil); err != nil {
		t.Fatal(err)
	}
	ro, err := sql.Open("sqlite", db.SamoZaCitanje(put))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ro.Close() })
	return put, ro
}

// primljenaArhiva je arhiva ovog računala u koju su ugrađeni paketi letvi
// koje je izdalo drugo računalo iz svog stabla. Otvorena je samo za čitanje.
func primljenaArhiva(t *testing.T, datoteke map[string]string, letve ...string) *sql.DB {
	t.Helper()
	_, izvor := probnaArhiva(t, datoteke)
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	a, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	if err := arhiva.PripremiPraznu(a); err != nil {
		t.Fatal(err)
	}
	for _, l := range letve {
		var b bytes.Buffer
		if _, err := arhiva.Izvezi(izvor, l, 1, "drugo-racunalo", &b); err != nil {
			t.Fatal(err)
		}
		paket, err := arhiva.Procitaj(bytes.NewReader(b.Bytes()), int64(b.Len()))
		if err != nil {
			t.Fatal(err)
		}
		if err := arhiva.Ugradi(a, put, paket); err != nil {
			t.Fatal(err)
		}
	}
	ro, err := sql.Open("sqlite", db.SamoZaCitanje(put))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ro.Close() })
	return ro
}

// dvaSata su dva sata vodostaja u ožujku 2025.
const dvaSata = "vrijeme_utc;vodostaj_cm\n2025-03-01 00:00:00;50\n2025-03-01 01:00:00;51\n"

// Mapa se pravi samo za letvu bez ikakve povijesti. Letva čiji je paket
// ovdje ugrađen, i to pod drugim izvorom, i letva čiji je paket u mreži, a
// ovdje nije ugrađen, mapu ne dobiju: gradnja iz nove mape i paket koji iz
// nje nastane potisnuli bi tu povijest. Takve ostaju u poruci.
func TestNovaMapaSamoBezPovijesti(t *testing.T) {
	u, koren := cvor(t)
	u.Arhiva = primljenaArhiva(t, map[string]string{
		"dunav/iz-paketa/iz-paketa_his2000_vodostaj_satni_2025.csv": dvaSata,
	}, "iz-paketa")
	var pitano []string
	u.UMrezi = func(kljuc string) (bool, error) {
		pitano = append(pitano, kljuc)
		return kljuc == "u-mrezi", nil
	}
	upisiVodotok(t, u, "proba-pritok", "Proba Pritok", "Drava")
	for _, l := range []string{"iz-paketa", "nova", "u-mrezi"} {
		letvaNaVodi(t, u, l, "proba-pritok", "Proba Pritok")
	}

	iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(iz.NoveMape, []string{"nova"}) || !slices.Equal(iz.BezMape, []string{"iz-paketa", "u-mrezi"}) ||
		iz.BezMapeTocaka != 0 || len(iz.Preskocene) != 0 {
		t.Fatalf("nove mape %v, bez mape %v (točaka %d), preskočene %v", iz.NoveMape, iz.BezMape, iz.BezMapeTocaka, iz.Preskocene)
	}
	if !slices.Equal(pitano, []string{"nova", "u-mrezi"}) {
		t.Errorf("mreža je pitana za %v; za letvu s poviješću u arhivi ne treba", pitano)
	}
	m := mapeStabla(t, koren)
	if m["nova"] != "drava" || m["iz-paketa"] != "" || m["u-mrezi"] != "" {
		t.Errorf("mape: nova u %q, iz-paketa u %q, u-mrezi u %q; želim drava i nijednu", m["nova"], m["iz-paketa"], m["u-mrezi"])
	}
	if s := iz.BezMapeUkratko(); !strings.Contains(s, "2 letvi i 0 točaka") || !strings.Contains(s, "iz-paketa, u-mrezi") {
		t.Errorf("poruka: %q", s)
	}
}

// Niz koji se kod izvora pojavi kad letva već ima mapu ne ulaže se ako ga
// arhiva već drži (stigao je paketom), a u stablu nema datoteku: gradnja bi
// ga svela na nove dane. Isto vrijedi za ispravljeni vodostaj. Ostali
// nizovi letve ulože se, i novi niz koji arhiva nema.
func TestNoviNizKojiArhivaVecDrzi(t *testing.T) {
	u, koren := cvor(t)
	letvaNaVodi(t, u, "dvije-noci", "", "")
	if iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil || !slices.Equal(iz.NoveMape, []string{"dvije-noci"}) {
		t.Fatalf("prva noć: nove mape %v (%v)", iz.NoveMape, err)
	}
	sliv := mapeStabla(t, koren)["dvije-noci"]
	u.Arhiva = primljenaArhiva(t, map[string]string{
		sliv + "/dvije-noci/dvije-noci_hv-uzivo_vodostaj_satni_2025.csv":             dvaSata,
		sliv + "/dvije-noci/dvije-noci_hv-uzivo-ispravljeno_vodostaj_satni_2025.csv": dvaSata,
		sliv + "/dvije-noci/dvije-noci_hv-uzivo_protok_satni_2025.csv": "vrijeme_utc;protok_m3s\n" +
			"2025-03-01 00:00:00;300\n2025-03-01 01:00:00;301\n",
	}, "dvije-noci")
	sirovo, protok := 118, 305.5
	upisi(t, u, "dvije-noci", javnivodostaji.Podrijetlo, zg(2026, 11, 25, 10), 121, &sirovo, &protok, "")
	upisi(t, u, "dvije-noci", javnivodostaji.PodrijetloHidroView, zg(2026, 11, 25, 10), 122, nil, nil, "")

	iz, err := u.Ulozi(zg(2026, 11, 26, 1), true, false)
	if err != nil {
		t.Fatal(err)
	}
	zateceni := []string{"dvije-noci hv-uzivo/protok", "dvije-noci hv-uzivo-ispravljeno/vodostaj"}
	if !slices.Equal(iz.Zateceni, zateceni) || !slices.Equal(iz.Letve, []string{"dvije-noci"}) || len(iz.Preskocene) != 0 {
		t.Fatalf("zatečeni %v, uloženo %v, preskočene %v", iz.Zateceni, iz.Letve, iz.Preskocene)
	}
	for _, n := range []struct {
		izvor, velicina string
		redaka          int
	}{{"hv-uzivo", "protok", 0}, {"hv-uzivo-ispravljeno", "vodostaj", 0}, {"hv-uzivo", "vodostaj", 2}, {"geolux-uzivo", "vodostaj", 1}} {
		if r := redci(t, koren, sliv, "dvije-noci", n.izvor, n.velicina); len(r) != n.redaka {
			t.Errorf("%s/%s u stablu ima %d redaka, želim %d", n.izvor, n.velicina, len(r), n.redaka)
		}
	}
	if s := iz.ZateceniUkratko(); !strings.HasPrefix(s, "2 nizova nije uloženo") || !strings.HasSuffix(s, strings.Join(zateceni, ", ")) {
		t.Errorf("poruka: %q", s)
	}
}

// Ispravljeni niz arhiva se pita samo kad izvor ima ispravaka. Bez njih
// prepis nema što upisati, pa dnevnik ne javlja zatečen ispravljeni niz, a
// letva s datotekom prođe i kad se arhiva ne da otvoriti (računalo bez
// vodostaji.db).
func TestIspravljeniSamoUzIspravke(t *testing.T) {
	u, koren := cvor(t)
	letvaNaVodi(t, u, "bez-ispravka", "", "")
	if iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil || !slices.Equal(iz.NoveMape, []string{"bez-ispravka"}) {
		t.Fatalf("prva noć: nove mape %v (%v)", iz.NoveMape, err)
	}
	sliv := mapeStabla(t, koren)["bez-ispravka"]
	u.Arhiva = primljenaArhiva(t, map[string]string{
		sliv + "/bez-ispravka/bez-ispravka_hv-uzivo-ispravljeno_vodostaj_satni_2025.csv": dvaSata,
	}, "bez-ispravka")
	upisi(t, u, "bez-ispravka", javnivodostaji.Podrijetlo, zg(2026, 11, 25, 10), 121, nil, nil, "")
	iz, err := u.Ulozi(zg(2026, 11, 26, 1), true, false)
	if err != nil || len(iz.Zateceni) != 0 || !slices.Equal(iz.Letve, []string{"bez-ispravka"}) || len(iz.Preskocene) != 0 {
		t.Fatalf("druga noć: zatečeni %v, uloženo %v, preskočene %v (%v)", iz.Zateceni, iz.Letve, iz.Preskocene, err)
	}

	zatvorena, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "nema", "vodostaji.db"))
	if err != nil {
		t.Fatal(err)
	}
	_ = zatvorena.Close() // arhiva koja se ne da otvoriti
	u.Arhiva = zatvorena
	upisi(t, u, "bez-ispravka", javnivodostaji.Podrijetlo, zg(2026, 11, 26, 10), 122, nil, nil, "")
	iz, err = u.Ulozi(zg(2026, 11, 27, 1), true, false)
	if err != nil || !slices.Equal(iz.Letve, []string{"bez-ispravka"}) || len(iz.Preskocene) != 0 {
		t.Fatalf("treća noć: uloženo %v, preskočene %v (%v)", iz.Letve, iz.Preskocene, err)
	}
	if r := redci(t, koren, sliv, "bez-ispravka", "hv-uzivo", "vodostaj"); len(r) != 3 {
		t.Errorf("hv-uzivo u stablu ima %d redaka, želim 3", len(r))
	}
}

// Arhiva koja se ne da pročitati ne pušta ni novu mapu ni niz koji možda
// već drži: letva se preskoči s greškom i uloži se idući put.
func TestArhivaSeNeDaProcitati(t *testing.T) {
	u, koren := cvor(t)
	letvaNaVodi(t, u, "s-mapom", "", "")
	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
		t.Fatal(err)
	}
	letvaNaVodi(t, u, "nova-letva", "", "")
	upisi(t, u, "s-mapom", javnivodostaji.PodrijetloHidroView, zg(2026, 11, 25, 10), 122, nil, nil, "")
	zatvorena, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "vodostaji.db"))
	if err != nil {
		t.Fatal(err)
	}
	zatvorena.Close()
	u.Arhiva = zatvorena

	iz, err := u.Ulozi(zg(2026, 11, 26, 1), true, false)
	if err != nil {
		t.Fatal(err)
	}
	var preskocene []string
	for _, p := range iz.Preskocene {
		preskocene = append(preskocene, p.Kljuc)
	}
	if !slices.Equal(preskocene, []string{"nova-letva", "s-mapom"}) || len(iz.NoveMape) != 0 {
		t.Fatalf("preskočene %v, nove mape %v", iz.Preskocene, iz.NoveMape)
	}
	m := mapeStabla(t, koren)
	if m["nova-letva"] != "" {
		t.Errorf("napravljena je mapa u %q", m["nova-letva"])
	}
	if r := redci(t, koren, m["s-mapom"], "s-mapom", "geolux-uzivo", "vodostaj"); len(r) != 0 {
		t.Errorf("uložen je niz koji arhiva možda drži: %+v", r)
	}
}

// Jedno ulaganje napravi najviše NajviseNovihMapa novih mapa, abecedom;
// ostale čekaju iduće ulaganje i poruka kaže koliko ih je.
func TestNajviseDesetNovihMapa(t *testing.T) {
	u, koren := cvor(t)
	var letve []string
	for i := 1; i <= 12; i++ {
		l := fmt.Sprintf("l-%02d", i)
		letve = append(letve, l)
		letvaNaVodi(t, u, l, "", "")
	}
	iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(iz.NoveMape, letve[:10]) || !slices.Equal(iz.CekajuMapu, letve[10:]) {
		t.Fatalf("nove mape %v, čekaju %v", iz.NoveMape, iz.CekajuMapu)
	}
	if m := mapeStabla(t, koren); m["l-10"] == "" || m["l-11"] != "" {
		t.Errorf("mape: l-10 u %q, l-11 u %q", m["l-10"], m["l-11"])
	}
	if s := iz.NoveMapeUkratko(); !strings.Contains(s, "za 10 letvi i 0 točaka: l-01, l-02, l-03, i još 7") ||
		!strings.Contains(s, "još 2 čeka iduće ulaganje") {
		t.Errorf("poruka: %q", s)
	}

	iz, err = u.Ulozi(zg(2026, 11, 26, 1), true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(iz.NoveMape, letve[10:]) || len(iz.CekajuMapu) != 0 {
		t.Errorf("iduće noći nove mape %v, čekaju %v", iz.NoveMape, iz.CekajuMapu)
	}
}

// Popis kvarova vrijedi i za letvu koja je tek dobila mapu: nakon gradnje
// sat kvara je u nizu -kvar, a ne u živom nizu.
func TestNovaMapaSKvarom(t *testing.T) {
	u, koren := cvor(t)
	letvaNaVodi(t, u, "kvarna", "", "")
	upisi(t, u, "kvarna", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 6), 900, nil, nil, "")
	upisi(t, u, "kvarna", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 14), 122, nil, nil, "")
	if err := os.WriteFile(filepath.Join(koren, "kvarovi.csv"), []byte("letva;izvor;velicina;od;do;najmanje;najvise;napomena\n"+
		"kvarna;hv-uzivo;vodostaj;2026-11-24 04:00;2026-11-24 08:00;;;izmišljen kvar\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil || !slices.Equal(iz.NoveMape, []string{"kvarna"}) {
		t.Fatalf("nove mape %v %v", iz.NoveMape, err)
	}
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	if _, err := arhiva.Izgradi(koren, put, "kvarna", nil); err != nil {
		t.Fatal(err)
	}
	a, err := sql.Open("sqlite", db.SamoZaCitanje(put))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	vrijednosti := func(izvor string) []string {
		v, err := stupac(a, `SELECT CAST(o.vrijednost AS INTEGER) FROM ocitanja o JOIN nizovi n ON n.id = o.niz
			WHERE n.letva = 'kvarna' AND n.izvor = ? AND n.velicina = 'vodostaj' ORDER BY o.vrijeme`, izvor)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if k, z := vrijednosti("hv-uzivo-kvar"), vrijednosti("hv-uzivo"); !slices.Equal(k, []string{"900"}) ||
		!slices.Equal(z, []string{"120", "122"}) {
		t.Errorf("u kvaru %v, u živom nizu %v; želim [900] i [120 122]", k, z)
	}
}

// Na računalu koje gradi arhivu letva bez mape u stablu koja u lokalnoj
// arhivi ima stari lokalno građen zapis (nije primljen paketom s drugog
// računala) dobije novu mapu i uloži svoja živa očitanja, uz upozorenje u
// poruci novih mapa. Letva bez ikakve povijesti prolazi jednako kao prije, bez
// upozorenja.
func TestNovaMapaUzLokalniStariNiz(t *testing.T) {
	u, koren := cvor(t)
	_, u.Arhiva = probnaArhiva(t, map[string]string{
		"dunav/stari-zapis/stari-zapis_cop_vodostaj_jutarnji_2020.csv": "datum;vodostaj_cm\n2020-05-01;100\n",
	})
	upisiVodotok(t, u, "proba-pritok", "Proba Pritok", "Drava")
	letvaNaVodi(t, u, "stari-zapis", "proba-pritok", "Proba Pritok")
	letvaNaVodi(t, u, "nova-bez-icega", "proba-pritok", "Proba Pritok")

	iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(iz.NoveMape, []string{"nova-bez-icega", "stari-zapis"}) || len(iz.BezMape) != 0 || len(iz.Preskocene) != 0 {
		t.Fatalf("nove mape %v, bez mape %v, preskočene %v", iz.NoveMape, iz.BezMape, iz.Preskocene)
	}
	if r := redci(t, koren, "drava", "stari-zapis", "hv-uzivo", "vodostaj"); len(r) != 1 || r[0].Vrijednost != 120 {
		t.Errorf("uloženo za stari-zapis: %+v", r)
	}
	if r := redci(t, koren, "drava", "nova-bez-icega", "hv-uzivo", "vodostaj"); len(r) != 1 || r[0].Vrijednost != 120 {
		t.Errorf("uloženo za nova-bez-icega: %+v", r)
	}
	if !slices.Equal(iz.NoveMapeSPovijescu, []string{"stari-zapis"}) {
		t.Errorf("nove mape s poviješću %v, želim [stari-zapis]", iz.NoveMapeSPovijescu)
	}
	poruka := iz.NoveMapeUkratko()
	if !strings.Contains(poruka, "upozorenje") || !strings.Contains(poruka, "stari-zapis") {
		t.Errorf("poruka bez upozorenja za lokalni stari niz: %q", poruka)
	}
}
