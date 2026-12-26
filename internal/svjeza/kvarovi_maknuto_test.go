package svjeza

import (
	"context"
	"slices"
	"testing"
	"time"

	"gocop/internal/ledger"

	"github.com/google/uuid"
)

// Svi brojevi u ovim provjerama su izmišljeni.

// Sat koji je jednom izdvojen jer je očitanje obrisano kao krivo ostaje
// izvan arhive i kad trag brisanja nestane iz knjige: knjiga je sažeta i
// očišćena, ili je obrisan kanal koji se više ne prati. Vrati se tek kad
// baza za taj sat opet ima vrijednost.
func TestObrisanoOstajeKadNestaneTrag(t *testing.T) {
	ctx := context.Background()
	for ime, ocisti := range map[string]func(*Ulagac) error{
		"očišćena knjiga": func(u *Ulagac) error {
			rec := ledger.New(u.Baza, "proba")
			if _, err := rec.Compact(ctx, time.Now().Add(time.Hour)); err != nil {
				return err
			}
			_, err := rec.PurgeArchived(ctx)
			return err
		},
		"obrisan kanal": func(u *Ulagac) error {
			_, err := u.Baza.Exec(`DELETE FROM record_versions WHERE entity = 'readings'`)
			return err
		},
	} {
		u, koren, repo := letvaIzPreuzimanja(t)
		ulozi(t, u, 25)
		if err := repo.Delete(ctx, preuzeto(4, 300).ID); err != nil {
			t.Fatal(err)
		}
		// da brisanje nije najnovija verzija u kanalu, koja uvijek ostaje
		zadnje := preuzeto(23, 300)
		zadnje.ID, zadnje.MeasuredAt = uuid.New(), zg(2026, 11, 25, 0)
		preuzmi(t, repo, zadnje)
		ulozi(t, u, 26)
		if err := ocisti(u); err != nil {
			t.Fatal(err)
		}
		if n, err := tragova(u); err != nil || n != 0 {
			t.Fatalf("%s: tragova brisanja %d (%v)", ime, n, err)
		}
		ulozi(t, u, 27)
		if p := razdobljaPopisa(t, koren); !slices.Equal(p, samoCetiriSata) {
			t.Errorf("%s: popis %v, želim %v", ime, p, samoCetiriSata)
		}

		// izvor ponovno da sat, ali samo protok: vodostaj i dalje ne vrijedi
		ponovno := preuzeto(4, 310)
		ponovno.LevelCm, ponovno.UpdatedAt = nil, zg(2026, 11, 27, 10)
		preuzmi(t, repo, ponovno)
		ulozi(t, u, 28)
		if p := razdobljaPopisa(t, koren); !slices.Equal(p, []string{"vodostaj 04:00–04:00"}) {
			t.Errorf("%s, samo protok: popis %v", ime, p)
		}
		izmijeni(t, u, `UPDATE readings SET level_cm = 310, updated_at = ? WHERE id = ?`, zg(2026, 11, 28, 10).UTC(), ponovno.ID.String())
		ulozi(t, u, 29)
		if v := vrijednostiArhive(t, koren, "proba"); !slices.Contains(v["spoj"], "03=310") || len(razdobljaPopisa(t, koren)) > 0 {
			t.Errorf("%s, ispravna vrijednost nije u arhivi: %v", ime, v)
		}
	}
}

func tragova(u *Ulagac) (n int, err error) {
	err = u.Baza.QueryRow(`SELECT count(*) FROM record_versions WHERE entity = 'readings' AND archived = 1`).Scan(&n)
	return n, err
}

// Isto očitanje zapisano je pod dvije oznake. Kad se jedno obriše kao višak,
// baza za taj sat i dalje ima vrijednost, pa on ostaje u arhivi.
func TestObrisanDvojnikNeIzbacujeSat(t *testing.T) {
	u, koren, repo := letvaIzPreuzimanja(t)
	dvojnik := preuzeto(10, 300)
	dvojnik.ID = uuid.New()
	preuzmi(t, repo, dvojnik)
	ulozi(t, u, 25)
	if err := repo.Delete(context.Background(), dvojnik.ID); err != nil {
		t.Fatal(err)
	}
	ulozi(t, u, 26)
	if p := razdobljaPopisa(t, koren); len(p) > 0 {
		t.Errorf("popis %v", p)
	}
	// kad se očitanja ne daju pročitati, ne zna se vrijedi li sat: greška
	izmijeni(t, u, `UPDATE readings SET temp_c = 'toplo' WHERE id = ?`, preuzeto(10, 300).ID.String())
	if _, err := u.retciObrisanih(nil); err == nil {
		t.Error("nečitljiva očitanja prošla su bez greške")
	}
}
