package postava

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Skripta traži root i systemd, pa se ovdje ne pokreće cijela: funkcija
// koja radi u mapi podataka izvodi se s lažnim runuserom, a ostatak skripte
// se samo čita.

const skriptaInstalacije = "../../build/linux/instaliraj.sh"

func procitajSkriptu(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(skriptaInstalacije)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// razdvojiKopiju vraća funkciju spremi_kopiju_baze i skriptu bez nje
func razdvojiKopiju(t *testing.T, skripta string) (funkcija, ostatak string) {
	t.Helper()
	return razdvojiFunkciju(t, skripta, "spremi_kopiju_baze")
}

// razdvojiFunkciju vraća funkciju zadanog imena i skriptu bez nje
func razdvojiFunkciju(t *testing.T, skripta, ime string) (funkcija, ostatak string) {
	t.Helper()
	pocetak := "\n" + ime + "() {\n"
	i := strings.Index(skripta, pocetak)
	if i < 0 {
		t.Fatalf("u skripti nema funkcije %s", ime)
	}
	n := strings.Index(skripta[i:], "\n}\n")
	if n < 0 {
		t.Fatalf("funkcija %s nije zatvorena", ime)
	}
	kraj := i + n + len("\n}\n")
	return skripta[i:kraj], skripta[:i] + "\n" + skripta[kraj:]
}

// lazniAlati stavlja u mapu lažni runuser i omotače oko naredbi koje rade s
// datotekama. Omotač zapiše u izvan.txt svaki poziv koji nije prošao kroz
// runuser, a runuser u radna.txt zapiše radnu mapu iz koje je pozvan.
func lazniAlati(t *testing.T, mapa string) {
	t.Helper()
	pisi := func(ime, sadrzaj string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(mapa, ime), []byte("#!/bin/sh\n"+sadrzaj), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pisi("runuser", `[ "$1 $2 $3" = "-u gocop --" ] || { echo "runuser: $*" >&2; exit 99; }
shift 3
pwd -P >>"$ZAPISI/radna.txt"
[ -z "$RUNUSER_PADA" ] || exit 1
KAO_KORISNIK=gocop exec "$@"
`)
	for _, ime := range []string{"cp", "rm", "ls", "install", "mv", "sed"} {
		pravi, err := exec.LookPath(ime)
		if err != nil {
			t.Skipf("nema %s", ime)
		}
		// uz CP_PADA lažni cp napiše pola datoteke i javi grešku, kao kad
		// se disk napuni, a uz RM_PADA lažni rm ne briše datoteku tog imena
		pad := ""
		switch ime {
		case "cp":
			pad = `if [ -n "$CP_PADA" ]; then for zadnji; do :; done; echo krnje >"$zadnji"; exit 1; fi
`
		case "rm":
			pad = `for put; do if [ "${put##*/}" = "$RM_PADA" ]; then echo "rm: $put: ne da se obrisati" >&2; exit 1; fi; done
`
		}
		pisi(ime, fmt.Sprintf(`[ "$KAO_KORISNIK" = gocop ] || echo "%s $*" >>"$ZAPISI/izvan.txt"
%sexec %q "$@"
`, ime, pad, pravi))
	}
}

// pokreniKopiju izvodi funkciju iz skripte kao skripta, uz set -euo pipefail
func pokreniKopiju(t *testing.T, funkcija, podaci, oznaka string, env ...string) (izlaz string, izvan string, radna []string, err error) {
	t.Helper()
	bash, e := exec.LookPath("bash")
	if e != nil {
		t.Skip("nema bash-a")
	}
	alati, zapisi := t.TempDir(), t.TempDir()
	lazniAlati(t, alati)
	kod := fmt.Sprintf("set -euo pipefail\nPODACI=%q\nKORISNIK=gocop\nKOPIJA_ZADRZI=3\n%s\nspremi_kopiju_baze %q\n",
		podaci, funkcija, oznaka)
	cmd := exec.Command(bash, "-c", kod)
	cmd.Env = append(os.Environ(), append(env, "PATH="+alati+string(os.PathListSeparator)+os.Getenv("PATH"), "ZAPISI="+zapisi)...)
	b, err := cmd.CombinedOutput()
	if z, e := os.ReadFile(filepath.Join(zapisi, "izvan.txt")); e == nil {
		izvan = string(z)
	}
	if z, e := os.ReadFile(filepath.Join(zapisi, "radna.txt")); e == nil {
		radna = strings.Fields(string(z))
	}
	return string(b), izvan, radna, err
}

func TestInstalirajKopijaBaze(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("samo uz bash")
	}
	funkcija, _ := razdvojiKopiju(t, procitajSkriptu(t))
	novaMapa := func(t *testing.T) string {
		t.Helper()
		m, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	pisi := func(t *testing.T, put, sadrzaj string, starost time.Duration) {
		t.Helper()
		if err := os.WriteFile(put, []byte(sadrzaj), 0o600); err != nil {
			t.Fatal(err)
		}
		v := time.Now().Add(-starost)
		if err := os.Chtimes(put, v, v); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("bez baze se ne dira ništa", func(t *testing.T) {
		podaci := novaMapa(t)
		izlaz, izvan, radna, err := pokreniKopiju(t, funkcija, podaci, "x")
		if err != nil {
			t.Fatalf("%v: %s", err, izlaz)
		}
		if izlaz != "" {
			t.Errorf("ispis bez baze: %q", izlaz)
		}
		if izvan != "" {
			t.Errorf("izvan runusera: %s", izvan)
		}
		if !slices.Equal(radna, []string{podaci}) {
			t.Errorf("radna mapa: %v", radna)
		}
		if _, err := os.Stat(filepath.Join(podaci, "kopije")); !os.IsNotExist(err) {
			t.Errorf("kopije/ bez baze: %v", err)
		}
	})

	t.Run("prva kopija stvara mapu", func(t *testing.T) {
		podaci := novaMapa(t)
		pisi(t, filepath.Join(podaci, "gocop.db"), "baza", 0)
		izlaz, izvan, _, err := pokreniKopiju(t, funkcija, podaci, "20261106-120000-0.0.53-alfa")
		if err != nil {
			t.Fatalf("%v: %s", err, izlaz)
		}
		ime := filepath.Join(podaci, "kopije", "gocop-20261106-120000-0.0.53-alfa.db")
		if want := "→ spremam kopiju baze u " + ime + "\n"; izlaz != want {
			t.Errorf("poruka: %q, a treba %q", izlaz, want)
		}
		if izvan != "" {
			t.Errorf("izvan runusera: %s", izvan)
		}
		if b, err := os.ReadFile(ime); err != nil || string(b) != "baza" {
			t.Errorf("kopija: %q %v", b, err)
		}
		if _, err := os.Stat(ime + "-wal"); !os.IsNotExist(err) {
			t.Errorf("-wal bez izvornog: %v", err)
		}
		fi, err := os.Stat(filepath.Dir(ime))
		if err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("kopije/: %v %v", fi, err)
		}
	})

	t.Run("čuvaju se zadnje tri, s pripadnim -wal", func(t *testing.T) {
		podaci := novaMapa(t)
		kopije := filepath.Join(podaci, "kopije")
		if err := os.Mkdir(kopije, 0o700); err != nil {
			t.Fatal(err)
		}
		pisi(t, filepath.Join(podaci, "gocop.db"), "baza", 0)
		pisi(t, filepath.Join(podaci, "gocop.db-wal"), "wal", 0)
		for i, ime := range []string{"gocop-d", "gocop-c", "gocop-b", "gocop-a"} { // d je najnovija
			starost := time.Duration(i+1) * time.Hour
			pisi(t, filepath.Join(kopije, ime+".db"), ime, starost)
			pisi(t, filepath.Join(kopije, ime+".db-wal"), ime, starost)
		}
		pisi(t, filepath.Join(kopije, "drugo.txt"), "ostaje", 9*time.Hour)
		// -shm obrisane kopije, i one koju je čišćenje davno obrisalo, nestaju;
		// -shm kopije koja ostaje ostaje
		pisi(t, filepath.Join(kopije, "gocop-a.db-shm"), "shm", 4*time.Hour)
		pisi(t, filepath.Join(kopije, "gocop-davna.db-shm"), "shm", 9*time.Hour)
		pisi(t, filepath.Join(kopije, "gocop-davna.db-journal"), "dnevnik", 9*time.Hour)
		pisi(t, filepath.Join(kopije, "gocop-d.db-shm"), "shm", time.Hour)
		izlaz, izvan, _, err := pokreniKopiju(t, funkcija, podaci, "novo")
		if err != nil {
			t.Fatalf("%v: %s", err, izlaz)
		}
		if izvan != "" {
			t.Errorf("izvan runusera: %s", izvan)
		}
		ulazi, err := os.ReadDir(kopije)
		if err != nil {
			t.Fatal(err)
		}
		var imena []string
		for _, u := range ulazi {
			imena = append(imena, u.Name())
		}
		want := []string{"drugo.txt", "gocop-c.db", "gocop-c.db-wal", "gocop-d.db", "gocop-d.db-shm", "gocop-d.db-wal", "gocop-novo.db", "gocop-novo.db-wal"}
		if !slices.Equal(imena, want) {
			t.Errorf("kopije: %v, a treba %v", imena, want)
		}
		if b, err := os.ReadFile(filepath.Join(kopije, "gocop-novo.db-wal")); err != nil || string(b) != "wal" {
			t.Errorf("kopija -wal: %q %v", b, err)
		}
	})

	t.Run("greška runusera prekida", func(t *testing.T) {
		podaci := novaMapa(t)
		pisi(t, filepath.Join(podaci, "gocop.db"), "baza", 0)
		izlaz, _, _, err := pokreniKopiju(t, funkcija, podaci, "x", "RUNUSER_PADA=1")
		if err == nil {
			t.Fatalf("funkcija je prošla bez kopije: %s", izlaz)
		}
		if _, err := os.Stat(filepath.Join(podaci, "kopije")); !os.IsNotExist(err) {
			t.Errorf("kopije/ uz grešku: %v", err)
		}
	})

	t.Run("prekinuta kopija ne ostaje pod pravim imenom", func(t *testing.T) {
		podaci := novaMapa(t)
		kopije := filepath.Join(podaci, "kopije")
		if err := os.Mkdir(kopije, 0o700); err != nil {
			t.Fatal(err)
		}
		pisi(t, filepath.Join(podaci, "gocop.db"), "baza", 0)
		pisi(t, filepath.Join(kopije, "gocop-staro.db.dio"), "od ranije", 0)
		izlaz, _, _, err := pokreniKopiju(t, funkcija, podaci, "x", "CP_PADA=1")
		if err == nil {
			t.Fatalf("funkcija je prošla s krnjom kopijom: %s", izlaz)
		}
		if _, err := os.Stat(filepath.Join(kopije, "gocop-x.db")); !os.IsNotExist(err) {
			t.Errorf("krnja kopija pod pravim imenom: %v", err)
		}
		if _, err := os.Stat(filepath.Join(kopije, "gocop-staro.db.dio")); !os.IsNotExist(err) {
			t.Errorf("ostatak ranije prekinute kopije nije obrisan: %v", err)
		}
	})

	// uz ostatak WAL-a kopija nije dovršena: briše se prije ostatka, a kad se
	// ne da obrisati, ostatak ostaje, ne broji se među tri i instalacija ide dalje
	for _, slucaj := range []struct{ ime, neDaSe, poruka, ostaje string }{
		{"nedovršena kopija nestaje s ostatkom", "", "",
			"gocop-b.db gocop-c.db gocop-novo.db gocop-novo.db-wal"},
		{"nedovršena kopija koja se ne da obrisati", "gocop-d.db", "gocop-d.db nije dovršena i ne da se obrisati, pa se ne računa kao kopija\n",
			"gocop-b.db gocop-c.db gocop-d.db gocop-d.db-wal.dio gocop-novo.db gocop-novo.db-wal"},
	} {
		t.Run(slucaj.ime, func(t *testing.T) {
			podaci := novaMapa(t)
			kopije := filepath.Join(podaci, "kopije")
			if err := os.Mkdir(kopije, 0o700); err != nil {
				t.Fatal(err)
			}
			pisi(t, filepath.Join(podaci, "gocop.db"), "baza", 0)
			pisi(t, filepath.Join(podaci, "gocop.db-wal"), "wal", 0)
			for i, ime := range []string{"gocop-d.db", "gocop-c.db", "gocop-b.db", "gocop-a.db"} { // d je najnovija
				pisi(t, filepath.Join(kopije, ime), ime, time.Duration(i+1)*time.Hour)
			}
			pisi(t, filepath.Join(kopije, "gocop-d.db-wal.dio"), "krnje", time.Hour)
			pisi(t, filepath.Join(kopije, "gocop-e.db-wal.dio"), "bez kopije", time.Hour)
			pisi(t, filepath.Join(kopije, "gocop-e.db.dio"), "krnje", time.Hour)
			izlaz, izvan, _, err := pokreniKopiju(t, funkcija, podaci, "novo", "RM_PADA="+slucaj.neDaSe)
			if err != nil {
				t.Fatalf("%v: %s", err, izlaz)
			}
			if izvan != "" {
				t.Errorf("izvan runusera: %s", izvan)
			}
			if jest := strings.Contains(izlaz, "nije dovršena"); jest != (slucaj.poruka != "") || !strings.Contains(izlaz, slucaj.poruka) {
				t.Errorf("poruka: %q", izlaz)
			}
			ulazi, err := os.ReadDir(kopije)
			if err != nil {
				t.Fatal(err)
			}
			var imena []string
			for _, u := range ulazi {
				imena = append(imena, u.Name())
			}
			if ima := strings.Join(imena, " "); ima != slucaj.ostaje {
				t.Errorf("kopije: %s, a treba %s", ima, slucaj.ostaje)
			}
		})
	}

	t.Run("nečitljiva baza prekida", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root čita i datoteku bez prava")
		}
		podaci := novaMapa(t)
		baza := filepath.Join(podaci, "gocop.db")
		pisi(t, baza, "baza", 0)
		if err := os.Chmod(baza, 0o000); err != nil {
			t.Fatal(err)
		}
		izlaz, _, _, err := pokreniKopiju(t, funkcija, podaci, "x")
		if err == nil {
			t.Fatalf("funkcija je prošla bez kopije: %s", izlaz)
		}
		if _, err := os.Stat(filepath.Join(podaci, "kopije", "gocop-x.db")); !os.IsNotExist(err) {
			t.Errorf("kopija uz grešku: %v", err)
		}
	})
}

// TestInstalirajMapaPodatakaIzvanKorisnika: izvan funkcije za kopiju skripta
// u mapi podataka smije samo ovo, a sve ostalo ide kroz spremi_kopiju_baze.
func TestInstalirajMapaPodatakaIzvanKorisnika(t *testing.T) {
	_, ostatak := razdvojiKopiju(t, procitajSkriptu(t))
	dopusteno := []*regexp.Regexp{
		regexp.MustCompile(`^PODACI=/var/lib/gocop$`),
		regexp.MustCompile(`^echo "`), // poruke korisniku
		// sama mapa je u /var/lib, pa je stvara root
		regexp.MustCompile(`^install -d -o "\$KORISNIK" -g "\$KORISNIK" -m 0750 "\$PODACI"$`),
		regexp.MustCompile(`^useradd --system .*--home-dir "\$PODACI" `),
		regexp.MustCompile(`^\(cd "\$PODACI" && runuser -u "\$KORISNIK" -- "\$PROGRAM" `),
		// port weba iz gocop.toml čita korisnik usluge
		regexp.MustCompile(`^\(cd "\$PODACI" && runuser -u "\$KORISNIK" -- sed -nE `),
	}
	poziv, korisnik := -1, -1
	for i, red := range strings.Split(ostatak, "\n") {
		red = strings.TrimSpace(red)
		if strings.HasPrefix(red, "#") {
			continue
		}
		if strings.HasPrefix(red, `spremi_kopiju_baze "`) {
			poziv = i
		}
		if strings.HasPrefix(red, "useradd ") {
			korisnik = i
		}
		if !strings.Contains(red, "PODACI") {
			continue
		}
		if !slices.ContainsFunc(dopusteno, func(r *regexp.Regexp) bool { return r.MatchString(red) }) {
			t.Errorf("redak %d radi u mapi podataka izvan korisnika usluge: %s", i+1, red)
		}
	}
	if poziv < 0 || korisnik < 0 || poziv < korisnik {
		t.Errorf("kopija se mora pozvati nakon stvaranja korisnika (useradd %d, poziv %d)", korisnik, poziv)
	}
}

// TestInstalirajPortWeba: provjera rada nakon nadogradnje pita i port weba
// zadan u gocop.toml, a ne samo 80 i 8080.
func TestInstalirajPortWeba(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("samo uz bash")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("nema bash-a")
	}
	funkcija, _ := razdvojiFunkciju(t, procitajSkriptu(t), "port_weba")
	for _, s := range []struct{ ime, toml, want string }{
		{"jednostruki navodnici", "# addr = ':8080'\naddr = ':8090'\n[node]\naddr = ':9999'\n", ":8090"},
		{"dvostruki navodnici i adresa", "  addr = \"127.0.0.1:8095\" # samo ovdje\n", "127.0.0.1:8095"},
		{"addr samo u tablici", "[node]\naddr = ':7000'\n", ""},
		{"bez datoteke", "", ""},
	} {
		t.Run(s.ime, func(t *testing.T) {
			podaci, alati, zapisi := t.TempDir(), t.TempDir(), t.TempDir()
			lazniAlati(t, alati)
			if s.toml != "" {
				if err := os.WriteFile(filepath.Join(podaci, "gocop.toml"), []byte(s.toml), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			kod := fmt.Sprintf("set -euo pipefail\nPODACI=%q\nKORISNIK=gocop\n%s\nport_weba || true\n", podaci, funkcija)
			cmd := exec.Command(bash, "-c", kod)
			cmd.Env = append(os.Environ(), "PATH="+alati+string(os.PathListSeparator)+os.Getenv("PATH"), "ZAPISI="+zapisi)
			b, err := cmd.Output()
			if err != nil {
				t.Fatalf("%v: %s", err, b)
			}
			if got := strings.TrimSpace(string(b)); got != s.want {
				t.Errorf("port_weba = %q, a treba %q", got, s.want)
			}
			z, _ := os.ReadFile(filepath.Join(zapisi, "izvan.txt")) // nema datoteke: ništa nije pisano izvan runusera
			if len(z) > 0 {
				t.Errorf("izvan runusera: %s", z)
			}
		})
	}
}

// TestInstalirajUputaZaIkonu: na kraju instalacije ispisuje se uputa za ikonu
// samo kad je unos u izborniku stvarno postavljen.
func TestInstalirajUputaZaIkonu(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("samo uz bash")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("nema bash-a")
	}
	skripta := procitajSkriptu(t)
	funkcija, ostatak := razdvojiFunkciju(t, skripta, "uputa_za_ikonu")
	if !strings.Contains(ostatak, "\nuputa_za_ikonu") {
		t.Fatal("skripta ne poziva uputa_za_ikonu")
	}
	postojeci := filepath.Join(t.TempDir(), "gocop-postava.desktop")
	if err := os.WriteFile(postojeci, []byte("[Desktop Entry]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nepostojeci := filepath.Join(t.TempDir(), "nema.desktop")

	for _, s := range []struct {
		ime        string
		postavljen string
		izbornik   string
		treba      bool
	}{
		{"postavljen unos u izborniku", "1", postojeci, true},
		{"bez grafičkog unosa (nije postavljen)", "0", postojeci, false},
		{"datoteka unosa ne postoji", "1", nepostojeci, false},
		{"prazno i bez datoteke", "0", nepostojeci, false},
	} {
		t.Run(s.ime, func(t *testing.T) {
			kod := fmt.Sprintf("set -euo pipefail\nPOSTAVLJEN_IZBORNIK=%q\nIZBORNIK=%q\n%s\nuputa_za_ikonu\n",
				s.postavljen, s.izbornik, funkcija)
			b, err := exec.Command(bash, "-c", kod).CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, b)
			}
			provjeriIzlazUpute(t, string(b), s.treba)
		})
	}
}

func provjeriIzlazUpute(t *testing.T, out string, treba bool) {
	t.Helper()
	if !treba {
		if out != "" {
			t.Errorf("očekivan prazan ispis, dobiveno: %q", out)
		}
		return
	}
	for _, dio := range []string{"goCOP", "prijav", "bez nje"} {
		if !strings.Contains(out, dio) {
			t.Errorf("u uputi nedostaje %q: %q", dio, out)
		}
	}
}

func TestInstalirajSintaksa(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("samo uz bash")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("nema bash-a")
	}
	if b, err := exec.Command(bash, "-n", skriptaInstalacije).CombinedOutput(); err != nil {
		t.Fatalf("bash -n: %v: %s", err, b)
	}
}
