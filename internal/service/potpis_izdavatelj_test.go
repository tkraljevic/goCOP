package service_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/pdfw"
	"gocop/internal/potpis"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Računalo koje nakon gubitka ključa dobije novi (-novi-kljuc-cvora) pod
// istim imenom izda novog izdavatelja potpisa. Potpisi koje je osoba dala
// ključem što ga je izdao stari izdavatelj moraju i dalje vrijediti, i na
// tom računalu i na drugom koje je primilo obje verzije, i nakon sažimanja
// knjige. Novi potpis istim osobnim ključem uz sebe nosi izdavatelja koji je
// stvarno potpisao certifikat osobe, ne novog.
func TestNoviKljucRacunalaNePonistavaStarePotpise(t *testing.T) {
	ctx := context.Background()
	o := novaOkolinaOporavka(t)
	users := service.NewUserService(o.repo, o.auth, service.NewSSEBroker())
	noviKljuc := func() ed25519.PrivateKey {
		_, k, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	potpisi := func(pk *potpis.Potpisnik) []byte {
		t.Helper()
		d := pdfw.Novi("Dnevni list", "goCOP")
		d.SviZnakovi()
		d.Tekst(56, 80, 12, true, "DNEVNI LIST")
		out, err := pk.PotpisiPDF(d.Bajtovi(), pdfw.Dodatak{Stranica: 1, X: 56, Y: 600, W: 200, H: 46,
			Crtaj: func(*pdfw.Doc) {}, Razlog: "Predaja", Kad: time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	valjani := func(t *testing.T, ps *service.PotpisService, pdf []byte, sto string) {
		t.Helper()
		nalaz := ps.Provjeri(ctx, pdf)
		if len(nalaz) != 1 {
			t.Fatalf("%s: potpisa u dokumentu %d", sto, len(nalaz))
		}
		if !nalaz[0].Valjan {
			t.Errorf("%s: potpis nije valjan: %s", sto, nalaz[0].Greska)
		}
	}

	// prije gubitka ključa: osoba napravi ključ i potpiše list
	stari := service.NewPotpisService(repository.NewPotpisRepository(o.db, o.rec), users, "cvor-web", noviKljuc(), o.auth.CheckPassword)
	if err := stari.Pokreni(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := stari.Novi(ctx, o.sef, "stara-lozinka"); err != nil {
		t.Fatal(err)
	}
	pk, err := stari.Potpisnik(ctx, o.sef, "stara-lozinka")
	if err != nil {
		t.Fatal(err)
	}
	prijeGubitka := potpisi(pk)

	// isto računalo s novim ključem izda novog izdavatelja pod istim imenom
	ps := service.NewPotpisService(repository.NewPotpisRepository(o.db, o.rec), users, "cvor-web", noviKljuc(), o.auth.CheckPassword)
	if err := ps.Pokreni(ctx); err != nil {
		t.Fatal(err)
	}
	if ps.Izdavatelj().Equal(stari.Izdavatelj()) {
		t.Fatal("uz novi ključ računala izdavatelj je ostao isti; test ne gleda ono što treba")
	}
	if _, err := repository.SazmiKnjigu(ctx, o.db, o.rec, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	valjani(t, ps, prijeGubitka, "potpis dan prije novog ključa, na istom računalu")

	pk, err = ps.Potpisnik(ctx, o.sef, "stara-lozinka")
	if err != nil {
		t.Fatal(err)
	}
	if len(pk.Lanac) != 1 || pk.Cert.CheckSignatureFrom(pk.Lanac[0]) != nil {
		t.Error("novi potpis uz sebe ne nosi izdavatelja koji je izdao certifikat osobe")
	}
	nakonGubitka := potpisi(pk)
	valjani(t, ps, nakonGubitka, "potpis starim osobnim ključem nakon novog ključa računala")

	// drugo računalo primi sve što je u knjizi prvoga, kao razmjenom
	bazaB, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "cvor-b.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bazaB.Close() })
	recB := ledger.New(bazaB, "cvor-b")
	verzije, err := o.rec.Since(ctx, "", 100000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := recB.Apply(ctx, verzije); err != nil {
		t.Fatal(err)
	}
	if err := repository.ApplyVersions(ctx, bazaB, recB, verzije); err != nil {
		t.Fatal(err)
	}
	psB := service.NewPotpisService(repository.NewPotpisRepository(bazaB, recB), nil, "cvor-b", noviKljuc(), nil)
	if err := psB.Pokreni(ctx); err != nil {
		t.Fatal(err)
	}
	valjani(t, psB, prijeGubitka, "potpis dan prije novog ključa, na drugom računalu")
	valjani(t, psB, nakonGubitka, "potpis nakon novog ključa, na drugom računalu")
}
