package svjeza

import (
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

// probnaArhiva izgradi arhivu iz zasebnog stabla s nizovima koje je
// računalo dobilo paketom ili od prije, i otvori je samo za čitanje.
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

// Letva čije nizove arhiva već drži dobije mapu u njihovu slivu, i kad
// voda kaže drukčije. Letva čiji živi niz, ili ispravljeni vodostaj
// njegova izvora, arhiva već drži pod istim imenom ne dobije mapu: gradnja
// iz stabla svela bi taj niz na nove dane. Takva ostaje u poruci. Niz koji
// je stigao paketom nakon gradnje ostaje u arhivi.
func TestNovaMapaPremaArhivi(t *testing.T) {
	u, koren := cvor(t)
	glava := "vrijeme_utc;vodostaj_cm\n2025-03-01 00:00:00;50\n2025-03-01 01:00:00;51\n"
	put, ro := probnaArhiva(t, map[string]string{
		"dunav/iz-paketa/iz-paketa_his2000_vodostaj_satni_2025.csv":                glava,
		"dunav/isti-niz/isti-niz_hv-uzivo_vodostaj_satni_2025.csv":                 glava,
		"dunav/ispravljen/ispravljen_hv-uzivo-ispravljeno_vodostaj_satni_2025.csv": glava,
	})
	u.Arhiva = ro
	upisiVodotok(t, u, "proba-pritok", "Proba Pritok", "Drava")
	for _, l := range []string{"iz-paketa", "isti-niz", "ispravljen"} {
		letvaNaVodi(t, u, l, "proba-pritok", "Proba Pritok")
	}

	iz, err := u.Ulozi(zg(2026, 11, 25, 1), true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(iz.NoveMape, []string{"iz-paketa"}) || !slices.Equal(iz.BezMape, []string{"ispravljen", "isti-niz"}) ||
		iz.BezMapeTocaka != 0 || len(iz.Preskocene) != 0 {
		t.Fatalf("nove mape %v, bez mape %v (točaka %d), preskočene %v", iz.NoveMape, iz.BezMape, iz.BezMapeTocaka, iz.Preskocene)
	}
	m := mapeStabla(t, koren)
	if m["iz-paketa"] != "dunav" || m["isti-niz"] != "" || m["ispravljen"] != "" {
		t.Errorf("mape: iz-paketa u %q, isti-niz u %q, ispravljen u %q; želim dunav i nijednu", m["iz-paketa"], m["isti-niz"], m["ispravljen"])
	}
	if s := iz.BezMapeUkratko(); !strings.Contains(s, "2 letvi i 0 točaka") || !strings.Contains(s, "ispravljen, isti-niz") {
		t.Errorf("poruka: %q", s)
	}

	if _, err := arhiva.Izgradi(koren, put, "iz-paketa", nil); err != nil {
		t.Fatal(err)
	}
	izvori, err := stupac(ro, `SELECT izvor FROM nizovi WHERE letva = 'iz-paketa' ORDER BY izvor`)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(izvori, []string{"his2000", "hv-uzivo"}) {
		t.Errorf("nakon gradnje arhiva drži %v, želim [his2000 hv-uzivo]", izvori)
	}
}

// Jedno ulaganje napravi najviše NajviseNovihMapa novih mapa, abecedom;
// ostale čekaju iduću noć i poruka kaže koliko ih je.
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
	if s := iz.NoveMapeUkratko(); !strings.Contains(s, "za 10 letvi i točaka: l-01, l-02, l-03, i još 7") ||
		!strings.Contains(s, "još 2 čeka iduću noć") {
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
