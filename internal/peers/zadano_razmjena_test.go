package peers_test

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Novo računalo prije uparivanja samo upiše zadani katalog sredstava. Prava
// razmjena, tko god nazove, na oba računala ostavi ono što je u mreži
// promijenjeno i obrisano, a ponovljena nema što poslati.
func TestNovoRacunaloUMreziNeVracaZadano(t *testing.T) {
	t.Run("novo zove", func(t *testing.T) { novoRacunaloUMrezi(t, true) })
	t.Run("staro zove", func(t *testing.T) { novoRacunaloUMrezi(t, false) })
}

func novoRacunaloUMrezi(t *testing.T, noviZove bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	uredi := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	vrsta := func(n *node, id string) *models.VrstaSredstva {
		t.Helper()
		v, err := repository.NewMtsRepository(n.db, n.rec).GetVrsta(ctx, id)
		uredi(err)
		return v
	}

	staro, novo := startNode(t, ctx, "ured-ribnjak"), startNode(t, ctx, "novo-racunalo")
	founder(t, ctx, staro, "Izmišljena mreža")
	katalog := repository.NewMtsRepository(staro.db, staro.rec)
	uredi(katalog.OsigurajKatalog(ctx))
	v := vrsta(staro, "dalekozor")
	v.Naziv, v.Aktivna = "Dalekozor 10x50", false
	uredi(katalog.SaveVrsta(ctx, v))
	uredi(katalog.ArhivirajVrstu(ctx, vrsta(staro, "svjetiljka-rucna")))
	time.Sleep(2 * time.Millisecond) // novo računalo kreće poslije izmjena
	uredi(repository.NewMtsRepository(novo.db, novo.rec).OsigurajKatalog(ctx))

	pair(t, ctx, staro, novo)
	tko, koga := staro, novo
	if noviZove {
		tko, koga = novo, staro
	}
	// zapis o računalu s kojim se uparilo novo upiše u knjigu nakon prve
	// razmjene, pa on stiže drugom
	for range 2 {
		_, _, err := tko.svc.SyncWith(ctx, koga.id)
		uredi(err)
	}
	if primljeno, _, err := tko.svc.SyncWith(ctx, koga.id); err != nil || primljeno != 0 {
		t.Errorf("ponovljena razmjena primila je %d verzija, %v", primljeno, err)
	}
	for _, n := range []*node{staro, novo} {
		if v := vrsta(n, "dalekozor"); v == nil || v.Naziv != "Dalekozor 10x50" || v.Aktivna {
			t.Errorf("%s: promijenjena vrsta je %+v", n.id, v)
		}
		if vrsta(n, "svjetiljka-rucna") != nil {
			t.Errorf("%s: obrisana vrsta se vratila", n.id)
		}
		var svih int
		uredi(n.db.QueryRow(`SELECT count(*) FROM record_versions WHERE entity = ?`, repository.EntityMtsVrste).Scan(&svih))
		if treba := 2*len(models.KatalogSredstava()) + 2; svih != treba {
			t.Errorf("%s: u knjizi %d verzija vrsta, očekivano %d", n.id, svih, treba)
		}
	}
}
