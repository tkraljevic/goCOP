package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Iz knjige se čitaju i zamijenjeni certifikati izdavatelja, ali samo oni
// koje je objavilo računalo tog imena, i nijedan izdavatelja čiji je zapis
// poslije obrisan.
func TestIzdavateljiIzKnjige(t *testing.T) {
	baza, akti := bazaAkata(t)
	ctx := context.Background()
	repo := NewPotpisRepository(baza, akti.rec)
	verzija := func(n int, autor, cvor, cert string, obrisan bool) ledger.Version {
		p, err := json.Marshal(models.IzdavateljPotpisa{Cvor: cvor, Cert: []byte(cert)})
		nuzno(t, err)
		return ledger.Version{VersionID: vid(n), Entity: EntityPotpisniIzdavatelji, EntityID: cvor, NodeID: autor,
			Payload: p, Archived: obrisan, CreatedAt: time.Now(), SchemaVersion: 1}
	}
	if _, err := akti.rec.Apply(ctx, []ledger.Version{
		verzija(1, "cop-a", "cop-a", "a-stari", false),
		verzija(2, "cop-a", "cop-a", "a-novi", false),
		verzija(3, "cop-x", "cop-b", "b-podmetnut", false),
		verzija(4, "cop-c", "cop-c", "c-stari", false),
		verzija(5, "cop-c", "cop-c", "c-obrisan", true),
	}); err != nil {
		t.Fatal(err)
	}
	svi, err := repo.IzdavateljiIzKnjige(ctx)
	nuzno(t, err)
	var dobiveno []string
	for _, i := range svi {
		dobiveno = append(dobiveno, string(i.Cert))
	}
	if len(dobiveno) != 2 || dobiveno[0] != "a-stari" || dobiveno[1] != "a-novi" {
		t.Errorf("izdavatelji iz knjige %q, očekivano oba certifikata računala cop-a", dobiveno)
	}
}
