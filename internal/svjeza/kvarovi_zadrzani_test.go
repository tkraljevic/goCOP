package svjeza

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/db"
	"gocop/internal/javnivodostaji"
)

// sagradi izgradi arhivu iz stabla, kao gradnja nakon svježe, i postavi je
// ulagaču samo za čitanje.
func sagradi(t *testing.T, u *Ulagac, koren string) {
	t.Helper()
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	if _, err := arhiva.Izgradi(koren, put, "", nil); err != nil {
		t.Fatal(err)
	}
	ro, err := sql.Open("sqlite", db.SamoZaCitanje(put))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ro.Close() }) // samo za čitanje, ništa se ne gubi
	u.Arhiva = ro
}

// pisiNiz upiše satni niz vodostaja izvora letve proba: vrijednost po
// trenutku, redom.
func pisiNiz(t *testing.T, koren, izvor string, kad []time.Time, cm func(time.Time) int) {
	t.Helper()
	var b strings.Builder
	b.WriteString("vrijeme;vodostaj_cm\n")
	for _, k := range kad {
		fmt.Fprintf(&b, "%s;%d\n", k.Format("2006-01-02 15:04:05"), cm(k))
	}
	if err := os.WriteFile(filepath.Join(koren, "dunav", "proba", "proba_"+izvor+"_vodostaj_satni_2026.csv"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// sati su puni sati od od, n njih, u našem vremenu.
func sati(od time.Time, n int) []time.Time {
	out := make([]time.Time, n)
	for i := range out {
		out[i] = od.Add(time.Duration(i) * time.Hour)
	}
	return out
}

// preneseniUPopisu su retci popisa programa s rasponom.
func preneseniUPopisu(t *testing.T, koren string) []arhiva.KvarPrograma {
	t.Helper()
	return slices.DeleteFunc(popisPrograma(t, koren), func(k arhiva.KvarPrograma) bool { return k.Najmanje == nil })
}

// Nalaz ponovnog pregleda #1117: umjerenje letve promijeni se (A→B) ili se
// makne (A→bez) dok oznaka traje. Uvezeni niz istog uređaja s današnjim
// umjerenjem više ne nosi istu krivu vrijednost, ali preneseni redak ostaje
// za zapise koje je zadnja gradnja odvojila, i iza izdanih sati i na letvi
// koja još nije izdana (nalaz pregleda do bcee41ec, B). Izdani sati se ne
// mijenjaju i iduća noć ne mijenja ništa. Oznaka koja počne kasnije vraća
// sate prije sebe, a obrisana oznaka sve.
func TestPreneseniUzPromjenuUmjerenja(t *testing.T) {
	for ime, s := range map[string]struct {
		promjena string
		izdana   bool
	}{
		"A→B":           {`UPDATE stations SET umjerenje_odsjecak = 20, umjerenje_nagib = 2 WHERE code = 'proba'`, true},
		"A→bez":         {`UPDATE stations SET umjerenje_odsjecak = NULL, umjerenje_nagib = NULL WHERE code = 'proba'`, true},
		"A→B, neizdana": {`UPDATE stations SET umjerenje_odsjecak = 20, umjerenje_nagib = 2 WHERE code = 'proba'`, false},
	} {
		t.Run(ime, func(t *testing.T) {
			u, koren := zaglavljenaLetva(t)
			if _, err := u.Baza.Exec(`UPDATE stations SET umjerenje_odsjecak = 10, umjerenje_nagib = 2 WHERE code = 'proba'`); err != nil {
				t.Fatal(err)
			}
			for _, k := range sati(zg(2026, 11, 21, 0), 5) {
				upisi(t, u, "proba", javnivodostaji.Podrijetlo, k, 350, nil, nil, "")
			}
			// uvezeni niz seže do zadnjeg uloženog sata živog izvora, pa je
			// redak bez kraja
			pisiNiz(t, koren, "letva-hv", sati(zg(2026, 11, 20, 6), 21), func(time.Time) int { return 2*350 + 10 })
			if _, err := u.Ulozi(zg(2026, 11, 21, 5), true, false); err != nil {
				t.Fatal(err)
			}
			if s.izdana {
				izdana(t, u)
			}
			velika(t, u, "proba")
			sagradi(t, u, koren)
			if _, err := u.Baza.Exec(s.promjena); err != nil {
				t.Fatal(err)
			}
			iz, err := u.Ulozi(zg(2026, 11, 21, 6), true, false)
			if err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) || (s.izdana && velika(t, u, "proba")) {
				t.Errorf("promjena umjerenja: %v %v", iz.Kvarovi, err)
			}
			p := preneseniUPopisu(t, koren)
			if len(p) != 1 || p[0].Izvor != "letva-hv" || arhiva.BrojUPopisu(p[0].Najmanje) != "709" || arhiva.BrojUPopisu(p[0].Najvise) != "711" ||
				!p[0].Od.Equal(zg(2026, 11, 20, 6)) || p[0].Do == nil || !p[0].Do.Equal(zg(2026, 11, 21, 2)) {
				t.Errorf("preneseni retci nakon promjene umjerenja: %+v", p)
			}
			// novo izdanje ne mijenja zadržane retke
			if err := Izdano(u.Baza, []string{"proba"}, 2, zg(2026, 11, 21, 6)); err != nil {
				t.Fatal(err)
			}
			if iz, err := u.Ulozi(zg(2026, 11, 21, 7), true, false); err != nil || len(iz.Kvarovi) != 0 {
				t.Errorf("iduća noć nakon novog izdanja: %v %v", iz.Kvarovi, err)
			}
			// dva ista stara retka daju jedan zadržani
			zivi := slices.DeleteFunc(popisPrograma(t, koren), func(k arhiva.KvarPrograma) bool { return k.Najmanje != nil })
			if z, err := u.zadrzaniPreneseni("proba", zivi, []arhiva.KvarPrograma{p[0], p[0]}, nil); err != nil || len(z) != 1 {
				t.Errorf("dvaput isti stari redak: %+v %v", z, err)
			}
			// oznaka počinje kasnije: sati prije nje izlaze iz kvara
			if _, err := u.Baza.Exec(`UPDATE kvarovi_uredjaja SET od = ?`, zg(2026, 11, 20, 10).UTC()); err != nil {
				t.Fatal(err)
			}
			if _, err := u.Ulozi(zg(2026, 11, 21, 7).Add(30*time.Minute), true, false); err != nil {
				t.Fatal(err)
			}
			if p := preneseniUPopisu(t, koren); len(p) != 1 || !p[0].Od.Equal(zg(2026, 11, 20, 10)) {
				t.Errorf("kasniji početak oznake: %+v", p)
			}
			if _, err := u.Baza.Exec(`DELETE FROM kvarovi_uredjaja`); err != nil {
				t.Fatal(err)
			}
			if iz, err := u.Ulozi(zg(2026, 11, 21, 8), true, false); err != nil || !slices.Equal(iz.Kvarovi, []string{"proba"}) ||
				len(popisPrograma(t, koren)) != 0 {
				t.Errorf("obrisana oznaka: %v %v %+v", iz.Kvarovi, err, popisPrograma(t, koren))
			}
		})
	}
}

// Nalaz pregleda do bcee41ec (A): uređaj zanosi, pa preneseni redak ima
// širok raspon. HV ispravi svoj niz u satima oznake, bez promjene
// umjerenja, a ispravljene vrijednosti padnu u stari raspon. Ispravljeni
// sati izlaze iz kvara i idu u spoj; neispravljeni ostaju u kvaru.
// Brojevi su izmišljeni.
func TestZadrzaniBezIspravljenih(t *testing.T) {
	u, koren := cvor(t)
	krivo := func(k time.Time) int { return 350 + k.Hour() - 6 } // uređaj zanosi od 6 h
	dan := sati(zg(2026, 11, 20, 6), 18)
	for _, k := range dan {
		upisi(t, u, "proba", javnivodostaji.Podrijetlo, k, krivo(k), nil, nil, "")
	}
	pisiNiz(t, koren, "letva-hv", dan, krivo)
	if _, err := u.Baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, created_at, updated_at)
		VALUES ('o-1', 'proba', ?, 'zanosi', datetime('now'), datetime('now'))`, zg(2026, 11, 20, 6).UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Ulozi(zg(2026, 11, 21, 5), true, false); err != nil {
		t.Fatal(err)
	}
	izdana(t, u)
	sagradi(t, u, koren)
	ispravljen := func(k time.Time) bool { return k.Hour() >= 8 && k.Hour() <= 21 }
	pisiNiz(t, koren, "letva-hv", dan, func(k time.Time) int {
		if ispravljen(k) {
			return krivo(k) - 3 // HV-ov ispravak, unutar starog raspona
		}
		return krivo(k)
	})
	if _, err := u.Ulozi(zg(2026, 11, 21, 6), true, false); err != nil {
		t.Fatal(err)
	}
	p := preneseniUPopisu(t, koren)
	for _, k := range dan {
		v := float64(krivo(k))
		if ispravljen(k) {
			v -= 3
		}
		n := 0
		for _, r := range p {
			if r.Pogada("letva-hv", k, v) {
				n++
			}
		}
		if (n == 1) == ispravljen(k) || n > 1 { // svaki zapis u kvaru pokriva jedan redak
			t.Errorf("%v: u kvaru %d puta, ispravljen %v; retci %+v", k, n, ispravljen(k), p)
		}
	}
}

// Stari redak ostaje samo kao preneseni redak (dojava koja nije živa, s
// rasponom i razlogom programa) i samo u satima retka živog izvora istog
// razloga; napomena i početak oznake smiju se promijeniti. Bez arhive ne
// ostaje ništa, a stablo koje se ne da pročitati vrati grešku, pa preneseni
// zadrže stare retke.
func TestZadrzaniRetciPoOznaci(t *testing.T) {
	dolje, gore := 709.0, 711.0
	stari := arhiva.KvarPrograma{Letva: "proba", Izvor: "letva-hv", Velicina: "vodostaj", Od: zg(2026, 11, 20, 6),
		Najmanje: &dolje, Najvise: &gore, Napomena: "stoji", Razlog: arhiva.RazlogOznaka}
	for ime, k := range map[string]func(k *arhiva.KvarPrograma){
		"živ izvor":    func(k *arhiva.KvarPrograma) { k.Izvor = "hv-uzivo" },
		"bez raspona":  func(k *arhiva.KvarPrograma) { k.Najmanje = nil },
		"ručni razlog": func(k *arhiva.KvarPrograma) { k.Razlog = "" },
		"druga letva":  func(k *arhiva.KvarPrograma) { k.Letva = "druga" },
	} {
		r := stari
		k(&r)
		if prenesenRedak(r, "proba") {
			t.Errorf("%s: prošao kao preneseni redak", ime)
		}
	}
	if !prenesenRedak(stari, "proba") {
		t.Error("preneseni redak nije prepoznat")
	}
	kraj := zg(2026, 11, 20, 18)
	ziv := arhiva.KvarPrograma{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: zg(2026, 11, 20, 8), Do: &kraj,
		Napomena: "prepisan razlog", Razlog: arhiva.RazlogOznaka}
	if !uOznaci(stari, []arhiva.KvarPrograma{ziv}, zg(2026, 11, 20, 10)) {
		t.Error("prepisan razlog i kasniji početak oznake: sat u oznaci nije u njoj")
	}
	for _, kad := range []time.Time{zg(2026, 11, 20, 7), zg(2026, 11, 20, 19)} {
		if uOznaci(stari, []arhiva.KvarPrograma{ziv}, kad) {
			t.Errorf("%v je izvan oznake", kad)
		}
	}
	susjed := ziv
	susjed.Razlog = arhiva.RazlogSusjed
	if uOznaci(stari, []arhiva.KvarPrograma{susjed}, zg(2026, 11, 20, 10)) {
		t.Error("redak živog izvora drugog razloga")
	}
	u := &Ulagac{Koren: filepath.Join(t.TempDir(), "nema")}
	if k, err := u.zadrzaniPreneseni("proba", []arhiva.KvarPrograma{ziv}, []arhiva.KvarPrograma{stari}, nil); err != nil || k != nil {
		t.Errorf("bez arhive: %+v %v", k, err)
	}
	u.Arhiva = praznaBaza(t)
	if k, err := u.zadrzaniPreneseni("proba", []arhiva.KvarPrograma{ziv}, []arhiva.KvarPrograma{stari}, nil); err == nil || k != nil {
		t.Errorf("nečitljivo stablo: %+v %v", k, err)
	}
}

// Nalaz pregleda #1117: arhiva se na računalu otvara tek pri prvom čitanju,
// pa se greška vidi tek u zadržanim retcima. Uređaj sutradan stoji na
// drugoj vrijednosti, izvan raspona starog retka. Kad se arhiva ne da
// pročitati, popis ipak dobije redak za nove sate, a stari redak ostane i
// ne stoji dvaput, kao uz izgrađenu arhivu. Brojevi su izmišljeni.
func TestPreneseniKadSeArhivaNeDaProcitati(t *testing.T) {
	for ime, arhivaZa := range map[string]func(t *testing.T, u *Ulagac, koren string){
		"nema datoteke": func(t *testing.T, u *Ulagac, _ string) {
			nema, err := sql.Open("sqlite", db.SamoZaCitanje(filepath.Join(t.TempDir(), "nema.db")))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = nema.Close() }) // samo za čitanje, ništa se ne gubi
			u.Arhiva = nema
		},
		"bez tablica": func(t *testing.T, u *Ulagac, _ string) { u.Arhiva = praznaBaza(t) },
		"izgrađena":   sagradi,
	} {
		t.Run(ime, func(t *testing.T) {
			u, koren := zaglavljenaLetva(t)
			if _, err := u.Ulozi(zg(2026, 11, 21, 5), true, false); err != nil {
				t.Fatal(err)
			}
			izdana(t, u)
			stari := preneseniUPopisu(t, koren)
			if len(stari) != 1 || !stari[0].Pogada("letva-hv", zg(2026, 11, 20, 12), 350) {
				t.Fatalf("prvi preneseni redak: %+v", stari)
			}
			arhivaZa(t, u, koren)
			drugiDan := zg(2026, 11, 21, 0)
			for _, k := range sati(drugiDan, 24) {
				upisi(t, u, "proba", javnivodostaji.Podrijetlo, k, 360, nil, nil, "")
			}
			pisiNiz(t, koren, "letva-hv", sati(zg(2026, 11, 20, 0), 48), func(k time.Time) int {
				switch {
				case !k.Before(drugiDan):
					return 360
				case k.Before(zg(2026, 11, 20, 6)):
					return 340 + k.Hour()
				}
				return 350
			})
			_, err := u.Ulozi(zg(2026, 11, 22, 1), true, false)
			if (ime == "izgrađena") != (err == nil) {
				t.Errorf("greška ulaganja: %v", err)
			}
			p := preneseniUPopisu(t, koren)
			pogada := func(kad time.Time, v float64) bool {
				return slices.ContainsFunc(p, func(k arhiva.KvarPrograma) bool { return k.Pogada("letva-hv", kad, v) })
			}
			if !pogada(zg(2026, 11, 21, 12), 360) || !pogada(zg(2026, 11, 20, 12), 350) {
				t.Errorf("preneseni retci drugog dana: %+v", p)
			}
			if ime != "izgrađena" && !slices.ContainsFunc(p, stari[0].IstiUPopisu) {
				t.Errorf("stari redak nije ostao uz arhivu koja se ne da pročitati: %+v", p)
			}
			for i, k := range p {
				if slices.ContainsFunc(p[i+1:], k.IstiUPopisu) {
					t.Errorf("redak dvaput u popisu: %+v", k)
				}
			}
			if s := sStarima(stari, []arhiva.KvarPrograma{stari[0], stari[0]}); len(s) != 1 {
				t.Errorf("stari redak koji novi izračun ponavlja: %+v", s)
			}
		})
	}
}
