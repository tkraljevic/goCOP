package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/pretplate"
	"gocop/internal/repository"
	"gocop/internal/sadrzaj"
)

func TestPorukaSeljenja(t *testing.T) {
	if p := porukaSeljenja(0, nil); p != "" {
		t.Errorf("ništa preseljeno: %q", p)
	}
	if p := porukaSeljenja(12, nil); !strings.Contains(p, "12") {
		t.Errorf("preseljeno 12: %q", p)
	}
	if p := porukaSeljenja(3, errors.New("disk pun")); !strings.Contains(p, "disk pun") || !strings.Contains(p, "nastavlja se") {
		t.Errorf("greška: %q", p)
	}
	cekao := false
	preseliSadrzaj(func() { cekao = true }, otvoriSpremiste(t)) // novo spremište nema što seliti
	if !cekao {
		t.Error("seljenje nije čekalo da prođe rok u kojem Postava vraća prethodni program")
	}
}

func otvoriSpremiste(t *testing.T) *sadrzaj.Spremiste {
	t.Helper()
	sp, err := sadrzaj.Otvori(filepath.Join(t.TempDir(), "sadrzaj.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sp.Zatvori() }) //nolint:errcheck // proba, zatvaranje nije predmet
	return sp
}

// Pospremanje javlja otpušten sadržaj i maknut višak datoteka, a greške
// obaju koraka idu u dnevnik i ne zaustavljaju drugi korak
func TestPospremiSadrzaj(t *testing.T) {
	ctx := context.Background()
	sp := otvoriSpremiste(t)
	visak := filepath.Join(sadrzaj.MapaUz(sp.Put()), "pdf", "2026-01", sadrzaj.Otisak([]byte("siroce"))+".pdf")
	if err := os.MkdirAll(filepath.Dir(visak), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(visak, []byte("siroce"), 0o644); err != nil {
		t.Fatal(err)
	}
	staro := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(visak, staro, staro); err != nil {
		t.Fatal(err)
	}
	otpusti := func(context.Context) (int, int64, error) { return 2, 3_000_000, nil }
	poruke := strings.Join(pospremiSadrzaj(ctx, otpusti, sp), "\n")
	if !strings.Contains(poruke, "otpušteno 2") || !strings.Contains(poruke, "maknuto 1") {
		t.Errorf("poruke: %q", poruke)
	}
	if p := pospremiSadrzaj(ctx, func(context.Context) (int, int64, error) { return 0, 0, nil }, sp); len(p) != 0 {
		t.Errorf("ništa za pospremiti: %q", p)
	}

	if err := os.Chmod(filepath.Dir(visak), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Dir(visak), 0o755) }) //nolint:errcheck // samo da TempDir može obrisati mapu
	pokvaren := func(context.Context) (int, int64, error) { return 0, 0, errors.New("baza zaključana") }
	poruke = strings.Join(pospremiSadrzaj(ctx, pokvaren, sp), "\n")
	if !strings.Contains(poruke, "baza zaključana") || !strings.Contains(poruke, "čišćenje datoteka sadržaja") {
		t.Errorf("poruke grešaka: %q", poruke)
	}

	krugova := 0
	pospremajSadrzaj(func() bool { krugova++; return krugova < 2 }, pokvaren, sp)
	if krugova != 2 {
		t.Errorf("krugova %d, treba 2", krugova)
	}
}

// Primljene fotografije neobjavljenog nacrta prijave ostaju na računalu i kad
// prođe rok držanja iz pretplate, dok se fotografije objavljene prijave
// otpuštaju kao i dosad
func TestOtpustanjeNeBriseFotografijeNacrtaPrijave(t *testing.T) {
	ctx := context.Background()
	baza, _, mreza, _ := cvorPlocice(t)
	sp := otvoriSpremiste(t)
	spojiSpremisteRazmjene(mreza, sp, baza)

	if _, err := pretplate.NovaTablica(baza, mreza.PretplatePromijenjene).AddSubscription(ctx, pretplate.Subscription{
		Kind: "prijave", AreaID: 16, DrziDana: 30,
	}); err != nil {
		t.Fatal(err)
	}

	sad := time.Now().UTC()
	objavljeno := sad.AddDate(0, 0, -40)
	if _, err := baza.Exec(`INSERT INTO prijave (id, user_id, ime, sektor, area_id, naslov, opis, datum, status, podaci, objavljeno_at, created_at, updated_at)
		VALUES ('p-nacrt', 'u-1', 'Marko Marić', 'E', 16, 'Nacrt nasipa', 'Opis', '2026-01-10', ?, '{}', NULL, ?, ?),
		       ('p-objavljena', 'u-1', 'Marko Marić', 'E', 16, 'Objavljena prijava', 'Opis', '2026-01-10', ?, '{}', ?, ?, ?)`,
		models.PrijavaNacrt, sad, sad, models.PrijavaObjavljena, objavljeno, sad, sad); err != nil {
		t.Fatal(err)
	}

	otNacrt, err := sp.Upisi(ctx, "image/jpeg", []byte("fotografija nacrta"), "cvor:teren-marko",
		sadrzaj.Veza{Entitet: repository.EntityPrijave, EntitetID: "p-nacrt", Uloga: "slika:s1", Kanal: "prijave/16/2026"})
	if err != nil {
		t.Fatal(err)
	}
	otObjavljena, err := sp.Upisi(ctx, "image/jpeg", []byte("fotografija objavljene"), "cvor:teren-marko",
		sadrzaj.Veza{Entitet: repository.EntityPrijave, EntitetID: "p-objavljena", Uloga: "slika:s2", Kanal: "prijave/16/2026"})
	if err != nil {
		t.Fatal(err)
	}

	spDB, err := sql.Open("sqlite", sp.Put())
	if err != nil {
		t.Fatal(err)
	}
	defer spDB.Close()
	if _, err := spDB.Exec(`UPDATE sadrzaj SET primljeno = ?`, sad.AddDate(0, 0, -100)); err != nil {
		t.Fatal(err)
	}

	n, _, err := mreza.OtpustiStare(ctx)
	if err != nil {
		t.Fatalf("OtpustiStare: %v", err)
	}
	if n != 1 || !sp.Ima(ctx, otNacrt) || sp.Ima(ctx, otObjavljena) {
		t.Errorf("otpušteno %d; nacrt ima=%v (treba true), objavljena ima=%v (treba false)",
			n, sp.Ima(ctx, otNacrt), sp.Ima(ctx, otObjavljena))
	}

	// kad se nacrt napokon objavi, sljedeće otpuštanje smije otpustiti i njegovu staru fotografiju
	if _, err := baza.Exec(`UPDATE prijave SET status = ?, objavljeno_at = ? WHERE id = 'p-nacrt'`, models.PrijavaObjavljena, sad); err != nil {
		t.Fatal(err)
	}
	n, _, err = mreza.OtpustiStare(ctx)
	if err != nil {
		t.Fatalf("OtpustiStare nakon objave: %v", err)
	}
	if n != 1 || sp.Ima(ctx, otNacrt) {
		t.Errorf("nakon objave otpušteno %d; nacrt ima=%v (treba false)", n, sp.Ima(ctx, otNacrt))
	}
}
