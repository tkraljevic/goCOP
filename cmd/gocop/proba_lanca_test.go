package main

import (
	"context"
	"errors"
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

func (l *laznaProba) Pokreni(_ context.Context, sat int64, oborine *prognoza.OborinskiIzvor) {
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

// Parametri i baza novog lanca stoje uz bazu prognoza. Dok je u mapi samo jedna
// od dviju datoteka, to piše u dnevniku, a baza ne nastane.
func TestProbaNovogLancaUzBazuPrognoza(t *testing.T) {
	dnevnik := dnevnikTesta(t)
	mapa := t.TempDir()
	parametri := filepath.Join(mapa, "prognoza-parametri")
	if err := os.Mkdir(parametri, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parametri, "lanac-0123456789ab.json.gz"), []byte("prekinut prijenos"), 0o600); err != nil {
		t.Fatal(err)
	}
	probaNovogLanca(&prognoza.Osvjezivac{}, nil, nil, filepath.Join(mapa, "prognoze.db")).Pokreni(context.Background(), 1, nil)
	for kraj := time.Now().Add(10 * time.Second); !strings.Contains(dnevnik.String(), "lanac-0123456789ab.json.gz"); time.Sleep(time.Millisecond) {
		if time.Now().After(kraj) {
			t.Fatalf("dnevnik: %s", dnevnik)
		}
	}
	if _, err := os.Stat(filepath.Join(mapa, novilanac.ImeBaze)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("baza je nastala (%v)", err)
	}
}
