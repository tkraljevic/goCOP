package ulaganje

import (
	"context"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Odluke (19. 12. 2026.): ručno očitanje mlađe od trinaest dana ostaje u
// bazi i kad je uloženo, jer ga svježa arhiva svake noći iznova upisuje iz
// baze. Starije ručno i dojava se zaborave kao i dosad. Brojevi su
// izmišljeni.
func TestMladoRucnoSeNeZaboravlja(t *testing.T) {
	stari := sat
	sat = func() time.Time { return pocetak.AddDate(0, 0, 5) }
	t.Cleanup(func() { sat = stari })
	baza := operativa(t)
	upisiOcitanja(t, baza, idBatine,
		probno{id: "m1", sat: 1, cm: cm(-120)},
		probno{id: "r0", sat: -20 * 24, cm: cm(-110), izvor: models.ReadingSourceManual},
		probno{id: "r1", sat: 7, cm: cm(-125), izvor: models.ReadingSourceManual},
	)
	koren := stablo(t)
	arh := izgradenaArhiva(t, koren)
	ctx := context.Background()
	knjiga := ledger.New(baza, "cvor-probni")
	z := Zahtjev{Baza: baza, Koren: koren, ArhivaPut: arh, Cvor: "cvor-probni", Letva: "batina",
		Od: pocetak.AddDate(0, 0, -30), Do: pocetak.Add(24 * time.Hour), Izdanje: "2026-09-15", Knjiga: knjiga}
	p, err := Pripremi(ctx, z)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Ulozi(ctx, z, nil); err != nil {
		t.Fatalf("ulaganje: %v", err)
	}
	pos, err := Pospremivo(ctx, baza)
	if err != nil || len(pos) != 1 || pos[0].Broj != 2 {
		t.Fatalf("na pospremanje ponuđeno %+v (%v), želim dojavu i staro ručno", pos, err)
	}
	ip, err := Zaboravi(ctx, baza, arh, idBatine, nil)
	if err != nil || ip.Obrisano != 2 {
		t.Fatalf("zaboravljanje: %+v (%v)", ip, err)
	}
	var id string
	if err := baza.QueryRow(`SELECT id FROM readings`).Scan(&id); err != nil || id != idOcitanja("r1") {
		t.Errorf("ostalo je %q (%v), želim samo mlado ručno", id, err)
	}
}
