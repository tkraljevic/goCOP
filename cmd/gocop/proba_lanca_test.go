package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/novilanac"
	"gocop/internal/prognoza"
)

// laznaProba bilježi kad je proba novog lanca pokrenuta
type laznaProba struct {
	redom   *[]string
	sat     int64
	oborine *prognoza.OborinskiIzvor
}

func (l *laznaProba) Pokreni(sat int64, oborine *prognoza.OborinskiIzvor) {
	*l.redom = append(*l.redom, "proba")
	l.sat, l.oborine = sat, oborine
}

// Proba novog lanca kreće tek kad je naše izdanje objavljeno, za isti sat i s
// istom kišom. Uz izdanje koje se nije dalo poslati i uz sat koji je već
// izdan ne kreće.
func TestProbaKreceTekPoslijeObjave(t *testing.T) {
	k, objavljeno := izdavackiKrug(t)
	k.osvjezivac.Oborine = &prognoza.OborinskiIzvor{}
	var redom []string
	objavi, greska := k.objavi, error(nil)
	k.objavi = func(ctx context.Context, ishod *prognoza.Ishod) error {
		redom = append(redom, "objava")
		return errors.Join(objavi(ctx, ishod), greska)
	}
	proba := &laznaProba{redom: &redom}
	k.proba = proba
	ctx := context.Background()

	k.izracunajIIzdaj(ctx)
	if !slices.Equal(redom, []string{"objava", "proba"}) || proba.sat != (*objavljeno)[0].Sada || proba.oborine != k.osvjezivac.Oborine {
		t.Fatalf("redom %v, sat %d", redom, proba.sat)
	}
	k.izracunajIIzdaj(ctx)
	greska = errors.New("knjiga se ne da zapisati")
	k.izracunajIIzdaj(prognoza.SIznova(ctx))
	if !slices.Equal(redom, []string{"objava", "proba", "objava"}) {
		t.Errorf("redom %v", redom)
	}
}

// Parametri i baza novog lanca stoje uz bazu prognoza. Što god da s njima nije u
// redu, naše izdanje je isto kao bez njih, i iz satnog kruga i na „Generiraj”, a
// zašto novog lanca nema piše u dnevniku.
func TestNoviLanacNeDiraNaseIzdanje(t *testing.T) {
	prekinutaDatoteka := func(t *testing.T, mapa string) {
		t.Helper()
		parametri := filepath.Join(mapa, novilanac.ImeMape)
		if err := os.Mkdir(parametri, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(parametri, "lanac-0123456789ab.json.gz"), []byte("prekinut prijenos"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for ime, x := range map[string]struct {
		pripremi func(t *testing.T, mapa string)
		dnevnik  string // prazno kad računa nema
	}{
		"bez datoteka":      {func(*testing.T, string) {}, ""},
		"prekinut prijenos": {prekinutaDatoteka, "lanac-0123456789ab.json.gz: sadržaj ne odgovara otisku"},
		"baza se ne da otvoriti": {func(t *testing.T, mapa string) {
			t.Helper()
			prekinutaDatoteka(t, mapa)
			if err := os.Mkdir(filepath.Join(mapa, novilanac.ImeBaze), 0o755); err != nil {
				t.Fatal(err)
			}
		}, "baza probnih izdanja"},
	} {
		t.Run(ime, func(t *testing.T) {
			dnevnik := dnevnikTesta(t)
			k, objavljeno := izdavackiKrug(t)
			mapa := t.TempDir()
			x.pripremi(t, mapa)
			k.proba = probaNovogLanca(context.Background(), k.osvjezivac, nil, k.prognoze, filepath.Join(mapa, "prognoze.db"))
			for puta, ctx := range []context.Context{context.Background(), prognoza.SIznova(context.Background())} {
				k.izracunajIIzdaj(ctx)
				docekajDnevnik(t, dnevnik, x.dnevnik, puta+1)
			}
			if len(*objavljeno) != 2 || !slices.Equal((*objavljeno)[0].Izdane, (*objavljeno)[1].Izdane) || len((*objavljeno)[0].Izdane) == 0 {
				t.Errorf("objavljeno je %d izdanja", len(*objavljeno))
			}
			if _, err := os.Stat(filepath.Join(mapa, novilanac.ImeBaze)); x.dnevnik == "" && !errors.Is(err, os.ErrNotExist) {
				t.Errorf("baza je nastala (%v)", err)
			}
		})
	}
}

// docekajDnevnik čeka da se tekst u dnevniku pojavi toliko puta.
func docekajDnevnik(t *testing.T, dnevnik fmt.Stringer, tekst string, puta int) {
	t.Helper()
	if tekst == "" {
		return
	}
	for kraj := time.Now().Add(20 * time.Second); strings.Count(dnevnik.String(), tekst) < puta; time.Sleep(time.Millisecond) {
		if time.Now().After(kraj) {
			t.Fatalf("u dnevniku %d. put nema %q: %s", puta, tekst, dnevnik)
		}
	}
}
