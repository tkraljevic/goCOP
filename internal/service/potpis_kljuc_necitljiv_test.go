package service_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"log"
	"strings"
	"testing"

	"gocop/internal/repository"
	"gocop/internal/service"
)

// Ključ koji se ne da pročitati nije isto što i ključ kojeg nema: promjena
// lozinke, uklanjanje i potpis tada javljaju grešku, a ključ ostaje netaknut.
func TestKljucKojiSeNeCitaNijeKljucKojegNema(t *testing.T) {
	ctx := t.Context()
	o := novaOkolinaOporavka(t)
	_, kljucCvora, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	users := service.NewUserService(o.repo, o.auth, service.NewSSEBroker())
	ps := service.NewPotpisService(repository.NewPotpisRepository(o.db, o.rec), users, "cvor-web", kljucCvora, o.auth.CheckPassword)
	if err := ps.Pokreni(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := ps.Novi(ctx, o.sef, "stara-lozinka"); err != nil {
		t.Fatal(err)
	}
	id := o.sef.ID.String()
	if _, err := o.db.Exec(`ALTER TABLE potpisni_kljucevi RENAME TO potpisni_kljucevi_kvar`); err != nil {
		t.Fatal(err)
	}
	if err := ps.Prekljucaj(ctx, id, "stara-lozinka", "nova-lozinka-2026"); !errors.Is(err, service.ErrKljucNijeProcitan) {
		t.Errorf("prekljucavanje: %v", err)
	}
	if err := ps.UkloniKljuc(ctx, id); err == nil || err.Error() != "potpisni ključ nije se dao pročitati" {
		t.Errorf("uklanjanje: %v", err)
	}
	if _, err := ps.Potpisnik(ctx, o.sef, "stara-lozinka"); !errors.Is(err, service.ErrKljucNijeProcitan) {
		t.Errorf("potpis: %v", err)
	}
	if _, err := o.db.Exec(`ALTER TABLE potpisni_kljucevi_kvar RENAME TO potpisni_kljucevi`); err != nil {
		t.Fatal(err)
	}
	if _, err := ps.Potpisnik(ctx, o.sef, "stara-lozinka"); err != nil {
		t.Errorf("ključ poslije kvara: %v", err)
	}
	if err := ps.Prekljucaj(ctx, id, "neka-druga", "nova-lozinka-2026"); err == nil || !strings.Contains(err.Error(), "promijenjena na drugom mjestu") {
		t.Errorf("kriva stara lozinka: %v", err)
	}
	// ključ koji je ostao na novoj lozinci ne zaustavlja ponovnu promjenu
	for range 2 {
		if err := ps.Prekljucaj(ctx, id, "stara-lozinka", "nova-lozinka-2026"); err != nil {
			t.Errorf("ponovljeno prekljucavanje: %v", err)
		}
	}
	if _, err := ps.Potpisnik(ctx, o.sef, "nova-lozinka-2026"); err != nil {
		t.Errorf("potpis novom lozinkom: %v", err)
	}
	if k, err := ps.Zapis(ctx, o.admin.User.ID.String()); k != nil || err != nil {
		t.Errorf("osoba bez ključa: %v %v", k, err)
	}
}

// Računalo čiji izdavatelj pri pokretanju nije učitan i dalje zna tko ima
// ključ i potpisuje njime
func TestKljucVrijediIBezUcitanogIzdavatelja(t *testing.T) {
	ctx := t.Context()
	o := novaOkolinaOporavka(t)
	_, kljucCvora, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	users := service.NewUserService(o.repo, o.auth, service.NewSSEBroker())
	repo := repository.NewPotpisRepository(o.db, o.rec)
	prije := service.NewPotpisService(repo, users, "cvor-web", kljucCvora, o.auth.CheckPassword)
	if err := prije.Pokreni(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := prije.Novi(ctx, o.sef, "stara-lozinka"); err != nil {
		t.Fatal(err)
	}
	bez := service.NewPotpisService(repo, users, "cvor-web", kljucCvora, o.auth.CheckPassword)
	if p, err := bez.Potpisnik(ctx, o.sef, "stara-lozinka"); err != nil || p == nil {
		t.Errorf("potpis bez učitanog izdavatelja: %v", err)
	}
}

// Kad je lozinka u međuvremenu promijenjena na drugom mjestu, Prekljucaj ne
// savjetuje izradu novog potpisnog ključa nego prijavu novom lozinkom.
// Provjeravaju se svi ishodi (stara točna, stara kriva, promijenjena drugdje,
// ključ s ranijom lozinkom, ključa nema, ključ oštećen) te da lozinka i ključ
// nikad ne idu u poruku ni u dnevnik programa.
func TestPrekljucajLozinkaPromijenjenaDrugdje(t *testing.T) {
	ctx := t.Context()
	o := novaOkolinaOporavka(t)
	_, kljucCvora, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	repo := repository.NewPotpisRepository(o.db, o.rec)
	users := service.NewUserService(o.repo, o.auth, service.NewSSEBroker())
	ps := service.NewPotpisService(repo, users, "cvor-web", kljucCvora, o.auth.CheckPassword)
	if err := ps.Pokreni(ctx); err != nil {
		t.Fatal(err)
	}

	var dnevnik bytes.Buffer
	stariIzlaz := log.Writer()
	log.SetOutput(&dnevnik)
	t.Cleanup(func() { log.SetOutput(stariIzlaz) })

	tajne := []string{"stara-lozinka", "druga-lozinka-2026", "treca-lozinka-2026", "kriva-lozinka-999"}
	provjeriBezTajni := func(opis string, err error) {
		t.Helper()
		tekst := dnevnik.String()
		if err != nil {
			tekst += " " + err.Error()
		}
		for _, tajna := range tajne {
			if strings.Contains(tekst, tajna) {
				t.Errorf("%s: tajna %q procurila u poruku ili dnevnik", opis, tajna)
			}
		}
	}

	// 1. Ključa nema -> nil
	if err := ps.Prekljucaj(ctx, o.sef.ID.String(), "stara-lozinka", "druga-lozinka-2026"); err != nil {
		t.Fatalf("bez ključa: %v", err)
	}

	// 2. Stara lozinka točna -> uspije
	if _, err := ps.Novi(ctx, o.sef, "stara-lozinka"); err != nil {
		t.Fatal(err)
	}
	id := o.sef.ID.String()
	if err := ps.Prekljucaj(ctx, id, "stara-lozinka", "druga-lozinka-2026"); err != nil {
		t.Fatalf("točna stara lozinka: %v", err)
	}
	// Račun također dobiva „druga-lozinka-2026” (kao da je promijenjena na drugom mjestu)
	if err := o.auth.ChangePassword(o.sef.ID, "stara-lozinka", "druga-lozinka-2026", o.sef.ID); err != nil {
		t.Fatal(err)
	}

	// 3. Lozinka u međuvremenu promijenjena na drugom mjestu
	err = ps.Prekljucaj(ctx, id, "stara-lozinka", "treca-lozinka-2026")
	if err == nil || strings.Contains(err.Error(), "napravi novi ključ") ||
		!strings.Contains(err.Error(), "promijenjena na drugom mjestu") || !strings.Contains(err.Error(), "prijavi se novom lozinkom") {
		t.Errorf("promijenjena drugdje: %v", err)
	}
	provjeriBezTajni("promijenjena drugdje", err)

	// 4. Stara lozinka kriva (ne odgovara računu ni ključu)
	err = ps.Prekljucaj(ctx, id, "kriva-lozinka-999", "treca-lozinka-2026")
	if err == nil || strings.Contains(err.Error(), "napravi novi ključ") ||
		!strings.Contains(err.Error(), "promijenjena na drugom mjestu") {
		t.Errorf("kriva stara lozinka: %v", err)
	}
	provjeriBezTajni("kriva stara", err)

	// 5. Stara lozinka točna za račun, a ključ je zaključan ranijom lozinkom
	if err := o.auth.ChangePassword(o.sef.ID, "druga-lozinka-2026", "treca-lozinka-2026", o.sef.ID); err != nil {
		t.Fatal(err)
	}
	err = ps.Prekljucaj(ctx, id, "treca-lozinka-2026", "stara-lozinka")
	if err == nil || !strings.Contains(err.Error(), "zaključan je nekom ranijom lozinkom") || !strings.Contains(err.Error(), "napravi novi ključ") {
		t.Errorf("ključ s ranijom lozinkom: %v", err)
	}
	provjeriBezTajni("ranija lozinka ključa", err)

	// 6a. Ključ oštećen (oštećen šifrirani sadržaj, duljina >= nonce, stara lozinka točna za račun)
	k, err := repo.GetKljuc(ctx, id)
	if err != nil || k == nil {
		t.Fatalf("dohvat ključa: %v %v", k, err)
	}
	k.Kljuc[len(k.Kljuc)-1] ^= 0xff
	if err := repo.SaveKljuc(ctx, k); err != nil {
		t.Fatal(err)
	}
	err = ps.Prekljucaj(ctx, id, "treca-lozinka-2026", "stara-lozinka")
	if err == nil || !strings.Contains(err.Error(), "napravi novi ključ") {
		t.Errorf("oštećen šifrirani zapis: %v", err)
	}
	provjeriBezTajni("oštećen šifrirani zapis", err)

	// 6b. Ključ oštećen (skraćen zapis ispod duljine nonce-a)
	k.Kljuc = []byte{1, 2, 3}
	if err := repo.SaveKljuc(ctx, k); err != nil {
		t.Fatal(err)
	}
	err = ps.Prekljucaj(ctx, id, "treca-lozinka-2026", "stara-lozinka")
	if err == nil || !strings.Contains(err.Error(), "oštećen") {
		t.Errorf("skraćen zapis ključa: %v", err)
	}
	provjeriBezTajni("skraćen zapis ključa", err)

	// Rubni slučajevi za lozinkaPromijenjenaDrugdje: bez servisa korisnika, krivi UUID, nepostojeći korisnik
	psBez := service.NewPotpisService(repo, nil, "cvor-web", kljucCvora, nil)
	k.Kljuc = make([]byte, 32)
	if err := repo.SaveKljuc(ctx, k); err != nil {
		t.Fatal(err)
	}
	if err := psBez.Prekljucaj(ctx, id, "treca-lozinka-2026", "stara-lozinka"); err == nil || !strings.Contains(err.Error(), "ranijom lozinkom") {
		t.Errorf("bez users/lozinka: %v", err)
	}
	k.UserID = "nije-uuid"
	if err := repo.SaveKljuc(ctx, k); err != nil {
		t.Fatal(err)
	}
	if err := ps.Prekljucaj(ctx, "nije-uuid", "treca-lozinka-2026", "stara-lozinka"); err == nil || !strings.Contains(err.Error(), "ranijom lozinkom") {
		t.Errorf("krivi UUID: %v", err)
	}
	k.UserID = "11111111-1111-1111-1111-111111111111"
	if err := repo.SaveKljuc(ctx, k); err != nil {
		t.Fatal(err)
	}
	if err := ps.Prekljucaj(ctx, k.UserID, "treca-lozinka-2026", "stara-lozinka"); err == nil || !strings.Contains(err.Error(), "ranijom lozinkom") {
		t.Errorf("nepostojeći korisnik: %v", err)
	}
}
