package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/peers"
	"gocop/internal/razmjena"
)

// zadnjaVerzijaRacuna je verzija računa glavniadmin na površini
func zadnjaVerzijaRacuna(t *testing.T, put string) ledger.Version {
	t.Helper()
	baza, err := db.OpenDB(put)
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	var id string
	if err := baza.QueryRow(`SELECT id FROM users WHERE username = 'glavniadmin'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	v, err := ledger.New(baza, "cvor").Latest(t.Context(), "users", id)
	if err != nil {
		t.Fatal(err)
	}
	return *v
}

// bezVremenaPrimanja: zadnja verzija računa glavniadmin u knjizi nema
// vrijeme primanja
func bezVremenaPrimanja(t *testing.T, put string) (bez bool) {
	t.Helper()
	v := zadnjaVerzijaRacuna(t, put)
	baza, err := db.OpenDB(put)
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	if err := baza.QueryRow(`SELECT primljeno IS NULL FROM record_versions WHERE version_id = ?`, v.VersionID).Scan(&bez); err != nil {
		t.Fatal(err)
	}
	return bez
}

// Kad se ključ računala vrati uz bazu, poništenje upisano bez njega dobije
// pri pokretanju valjan potpis istim ključem
func TestPonistenjeBezKljucaPotpiseSePoslije(t *testing.T) {
	put := bazaZaOporavak(t)
	node, err := peers.LoadNode(put, "cvor", "cvor", "test")
	if err != nil {
		t.Fatal(err)
	}
	datoteka := filepath.Join(filepath.Dir(put), peers.KeyFileName)
	sklonjena := filepath.Join(t.TempDir(), peers.KeyFileName)
	if err := os.Rename(datoteka, sklonjena); err != nil {
		t.Fatal(err)
	}
	dnevnik := dnevnikTesta(t)
	if kod := ponistiLozinkuSKonzole(put, "cvor", "gocop", "glavniadmin", false, &bytes.Buffer{}); kod != 0 {
		t.Fatalf("izlazni kod %d, dnevnik: %s", kod, dnevnik)
	}
	prije := zadnjaVerzijaRacuna(t, put)
	if prije.Potpis != "" {
		t.Fatalf("bez ključa potpisano: %+v", prije)
	}
	if err := os.Rename(sklonjena, datoteka); err != nil {
		t.Fatal(err)
	}

	baza, err := db.OpenDB(put)
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	potpis, err := peers.PotpisnikIzDatoteke(put, "gocop")
	if err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, "cvor")
	rec.PostaviPotpisnika(potpis)
	if n, err := rec.PotpisiVlastiteStare(t.Context(), []string{"users"}, func(ledger.Version) {}); err != nil || n == 0 {
		t.Fatalf("potpisano %d, %v", n, err)
	}
	v := zadnjaVerzijaRacuna(t, put)
	if v.VersionID != prije.VersionID || v.KljucAutora != node.PublicKey() {
		t.Fatalf("verzija %s s ključem %q, a upisana je %s (ključ računala %q)", v.VersionID, v.KljucAutora, prije.VersionID, node.PublicKey())
	}
	if err := razmjena.ProvjeriPotpisVerzije("gocop", peers.PodaciVerzije(v), v.Potpis, v.KljucAutora); err != nil {
		t.Errorf("potpis: %v", err)
	}
}

// Poništenje s konzole potpisuje verziju ključem čvora uz bazu, pod imenom
// protokola iz postavki (Odluke (26. 11. 2026.), 8). Bez ključa verzija ide
// bez potpisa i bez vremena primanja, uz zapis u dnevniku i upozorenje na
// konzoli, a ključ se ne stvara; datoteka ključa koja se ne da pročitati
// zaustavi naredbu.
func TestNaredbaPonistiLozinkuPotpisuje(t *testing.T) {
	put := bazaZaOporavak(t)
	node, err := peers.LoadNode(put, "cop-osijek-server", "cop-osijek-server", "test")
	if err != nil {
		t.Fatal(err)
	}
	dnevnik := dnevnikTesta(t)
	var izlaz bytes.Buffer
	if kod := ponistiLozinkuSKonzole(put, "cop-osijek-server", "gocop-sim", "glavniadmin", false, &izlaz); kod != 0 {
		t.Fatalf("izlazni kod %d, dnevnik: %s", kod, dnevnik)
	}
	if strings.Contains(izlaz.String(), peers.KeyFileName) {
		t.Errorf("uz ključ konzola upozorava da ga nema: %s", izlaz.String())
	}
	v := zadnjaVerzijaRacuna(t, put)
	if v.NodeID != "cop-osijek-server" || v.KljucAutora != node.PublicKey() {
		t.Fatalf("verzija u ime %s, ključ %q (čvor %q)", v.NodeID, v.KljucAutora, node.PublicKey())
	}
	if err := razmjena.ProvjeriPotpisVerzije("gocop-sim", peers.PodaciVerzije(v), v.Potpis, v.KljucAutora); err != nil {
		t.Errorf("potpis: %v", err)
	}

	bez := bazaZaOporavak(t)
	dnevnik.Reset()
	izlaz.Reset()
	if kod := ponistiLozinkuSKonzole(bez, "cvor", "gocop", "glavniadmin", false, &izlaz); kod != 0 {
		t.Fatalf("bez ključa: izlazni kod %d, dnevnik: %s", kod, dnevnik)
	}
	if !strings.Contains(izlaz.String(), filepath.Join(filepath.Dir(bez), peers.KeyFileName)+"\n") || !strings.Contains(izlaz.String(), "postavi svoju lozinku") {
		t.Errorf("konzola ne kaže da nema ključa računala: %s", izlaz.String())
	}
	if v := zadnjaVerzijaRacuna(t, bez); v.Potpis != "" || v.KljucAutora != "" {
		t.Errorf("bez ključa verzija ima potpis: %+v", v)
	}
	if !bezVremenaPrimanja(t, bez) {
		t.Error("verzija upisana bez ključa ima vrijeme primanja")
	}
	if !strings.Contains(dnevnik.String(), "promjena nije potpisana") {
		t.Errorf("dnevnik ne kaže da promjena nije potpisana: %s", dnevnik)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(bez), peers.KeyFileName)); !os.IsNotExist(err) {
		t.Errorf("naredba je stvorila ključ čvora: %v", err)
	}

	krivi := bazaZaOporavak(t)
	if err := os.WriteFile(filepath.Join(filepath.Dir(krivi), peers.KeyFileName), []byte("nije ključ"), 0o600); err != nil {
		t.Fatal(err)
	}
	if kod := ponistiLozinkuSKonzole(krivi, "cvor", "gocop", "glavniadmin", false, &bytes.Buffer{}); kod == 0 {
		t.Error("ključ koji se ne da pročitati, a naredba je prošla")
	}
	if v := zadnjaVerzijaRacuna(t, krivi); v.Potpis != "" {
		t.Errorf("verzija nakon neuspjele naredbe: %+v", v)
	}
}
