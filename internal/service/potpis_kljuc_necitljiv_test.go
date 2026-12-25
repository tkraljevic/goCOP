package service_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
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
	if err := ps.Prekljucaj(ctx, id, "neka-druga", "nova-lozinka-2026"); err == nil || !strings.Contains(err.Error(), "zaključan je nekom ranijom lozinkom") {
		t.Errorf("ključ s ranijom lozinkom: %v", err)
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
