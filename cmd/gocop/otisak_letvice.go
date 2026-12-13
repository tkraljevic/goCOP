package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// ispisOtiska je izlaz naredbe -otisak-letvice: uputa i alati kako ih
// model dobije, i otisak izdanja (uvijek nad cijelim popisom alata)
type ispisOtiska struct {
	System string               `json:"system"`
	Tools  []pomocnik.OpisAlata `json:"tools"`
	Otisak string               `json:"otisak"`
}

// bezModula i bezZapisa su servisu potrebni, a za ispis otiska se ne
// koriste: alati se samo opisuju, ne pozivaju
type bezModula struct{}

func (bezModula) Visibility(context.Context, *models.User, *models.UserPermissions) (models.Visibility, error) {
	return models.Visibility{}, nil
}

type bezZapisa struct{}

func (bezZapisa) Zapisi(context.Context, pomocnik.Poziv) error { return nil }

// servisZaOtisak je servis sa svim alatima izdanja; izvori podataka nisu
// potrebni, jer se alati ne pozivaju
func servisZaOtisak(moduli pomocnik.Vidljivost) (*pomocnik.Servis, error) {
	return pomocnik.Novi(pomocnik.Postavke{Alati: alatiPomocnika(izvoriPomocnika{}, nil),
		Moduli: moduli, Zapis: bezZapisa{}})
}

// otisakLetvice je naredba -otisak-letvice za učenje modela (adaptera):
// ispiše JSON s uputom, alatima i otiskom ovog izdanja i završi. Bez baze
// su to svi alati i uputa bez retka s vremenom (nad tim se računa otisak).
// S bazom i korisnikom je to točno ono što Letvica šalje modelu za tog
// korisnika (njegovi alati, uputa s vremenom); baza se otvara samo za
// čitanje, pa radi i dok čvor radi na istoj bazi.
func otisakLetvice(dbPath, korisnik, vrijeme string, izlaz io.Writer) int {
	b, err := ispisOtiskaLetvice(dbPath, korisnik, vrijeme)
	if err == nil {
		_, err = fmt.Fprintf(izlaz, "%s\n", b)
	}
	if err != nil {
		log.Printf("Otisak Letvice: %v", err)
		return 1
	}
	return 0
}

// ispisOtiskaLetvice je JSON naredbe -otisak-letvice; otisak je uvijek
// nad svim alatima i uputom bez vremena
func ispisOtiskaLetvice(dbPath, korisnik, vrijeme string) ([]byte, error) {
	svi, err := servisZaOtisak(bezModula{})
	if err != nil {
		return nil, err
	}
	uvod := svi.ZaOtisak()
	otisak := uvod.Otisak()
	if dbPath != "" || korisnik != "" {
		if uvod, err = uvodZaKorisnika(dbPath, korisnik, vrijeme); err != nil {
			return nil, err
		}
	}
	return pomocnik.JSONBezRazmaka(ispisOtiska{System: uvod.System, Tools: uvod.Tools, Otisak: otisak})
}

// uvodZaKorisnika čita korisnika iz baze (samo za čitanje) i slaže uputu i
// alate koje bi Letvica poslala modelu u trenutku vrijeme
func uvodZaKorisnika(dbPath, ime, vrijeme string) (pomocnik.UputaIAlati, error) {
	if dbPath == "" || ime == "" {
		return pomocnik.UputaIAlati{}, errors.New("uz -db treba i -korisnik, i obratno")
	}
	sad, err := trenutakUpute(vrijeme)
	if err != nil {
		return pomocnik.UputaIAlati{}, err
	}
	if _, err := os.Stat(dbPath); err != nil {
		return pomocnik.UputaIAlati{}, fmt.Errorf("baza %s: %w", dbPath, err)
	}
	baza, err := sql.Open("sqlite", db.SamoZaCitanje(dbPath))
	if err != nil {
		return pomocnik.UputaIAlati{}, err
	}
	defer baza.Close() //nolint:errcheck // baza je otvorena samo za čitanje
	k, err := korisnikIzBaze(baza, ime)
	if err != nil {
		return pomocnik.UputaIAlati{}, err
	}
	servis, err := servisZaOtisak(service.NewModuleService(repository.NewModuleRepository(baza, nil)))
	if err != nil {
		return pomocnik.UputaIAlati{}, err
	}
	return servis.ZaKorisnika(context.Background(), k, sad)
}

// trenutakUpute je vrijeme u RFC 3339, a prazno je sada
func trenutakUpute(vrijeme string) (time.Time, error) {
	if vrijeme == "" {
		return time.Now(), nil
	}
	t, err := time.Parse(time.RFC3339, vrijeme)
	if err != nil {
		return t, fmt.Errorf("-vrijeme nije RFC 3339 (npr. 2026-12-03T08:00:00+01:00): %w", err)
	}
	return t, nil
}

// korisnikIzBaze je račun s pravima po korisničkom imenu
func korisnikIzBaze(baza *sql.DB, ime string) (pomocnik.Korisnik, error) {
	korisnici := repository.NewUserRepository(baza, nil)
	u, err := korisnici.GetUserByUsername(ime)
	if err != nil {
		return pomocnik.Korisnik{}, fmt.Errorf("korisnik %s: %w", ime, err)
	}
	if u == nil {
		return pomocnik.Korisnik{}, fmt.Errorf("u bazi nema korisnika %s", ime)
	}
	perms, err := korisnici.GetUserPermissions(u.ID)
	if err != nil {
		return pomocnik.Korisnik{}, fmt.Errorf("prava korisnika %s: %w", ime, err)
	}
	return pomocnik.Korisnik{User: u, Perms: perms}, nil
}
