package ulaganje

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// racunalo je jedna instalacija: svoja baza, knjiga, stablo i arhiva
type racunalo struct {
	baza   *sql.DB
	knjiga *ledger.Recorder
	repo   *repository.ReadingRepository
	koren  string
	arh    string
}

func novoRacunalo(t *testing.T, ime string) *racunalo {
	t.Helper()
	baza := operativa(t)
	knjiga := ledger.New(baza, ime)
	koren := stablo(t)
	return &racunalo{baza: baza, knjiga: knjiga, repo: repository.NewReadingRepository(baza, knjiga),
		koren: koren, arh: izgradenaArhiva(t, koren)}
}

// prenesi predaje sve verzije računala iz računalu u, kao razmjena
func prenesi(t *testing.T, iz, u *racunalo) {
	t.Helper()
	ctx := context.Background()
	verzije, err := iz.knjiga.Since(ctx, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.knjiga.Apply(ctx, verzije); err != nil {
		t.Fatal(err)
	}
	if err := repository.ApplyVersions(ctx, u.baza, u.knjiga, verzije); err != nil {
		t.Fatal(err)
	}
}

func (r *racunalo) ulozi(t *testing.T) *Ishod {
	t.Helper()
	ctx := context.Background()
	z := Zahtjev{Baza: r.baza, Koren: r.koren, ArhivaPut: r.arh, Cvor: r.knjiga.Cvor(), Letva: "batina",
		Od: pocetak, Do: pocetak.Add(24 * time.Hour), Izdanje: "2026-09-15", Knjiga: r.knjiga}
	p, err := Pripremi(ctx, z)
	if err != nil {
		t.Fatal(err)
	}
	var j javljac
	iz, err := p.Ulozi(ctx, z, &j)
	if err != nil {
		t.Fatalf("ulaganje: %v\n%s", err, j.String())
	}
	return iz
}

// rucnaUArhivi daje ručne vodostaje Batine u arhivi računala, po vremenu.
// Iz te arhive računalo izdaje i paket letve.
func (r *racunalo) rucnaUArhivi(t *testing.T) map[int64]float64 {
	t.Helper()
	a, err := sql.Open("sqlite", r.arh)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	rows, err := a.Query(`SELECT o.vrijeme, o.vrijednost FROM ocitanja o JOIN nizovi n ON n.id = o.niz
		WHERE n.letva = 'batina' AND n.izvor = ? AND n.velicina = 'vodostaj'`, IzvorRucnog)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[int64]float64{}
	for rows.Next() {
		var kad int64
		var v float64
		if err := rows.Scan(&kad, &v); err != nil {
			t.Fatal(err)
		}
		out[kad] = v
	}
	return out
}

// Ručno očitanje uloženo je na dva računala, pa ga jedno ispravi. Oba ga
// ponovno ulože, a u arhivi svakoga ostaje jedna vrijednost u tom trenutku:
// nova. Pospremanje zatim prolazi. Da je oznaka ostala, ulaganje bi ga
// preskočilo, a pospremanje ne bi našlo novu vrijednost.
func TestIspravljenoRucnoNaDvaRacunalaUlaziJednom(t *testing.T) {
	a, b := novoRacunalo(t, "racunalo-a"), novoRacunalo(t, "racunalo-b")
	ctx := context.Background()
	kad := pocetak.Add(7 * time.Hour)
	cm := -125
	rd := &models.Reading{StationID: idBatine, MeasuredAt: kad, LevelCm: &cm,
		Source: models.ReadingSourceManual, Origin: models.ReadingOriginGoCOP, Observer: "Ivo Ivić"}
	if err := a.repo.Create(ctx, rd); err != nil {
		t.Fatal(err)
	}
	prenesi(t, a, b)
	for _, r := range []*racunalo{a, b} {
		if iz := r.ulozi(t); iz.Oznaceno != 1 {
			t.Fatalf("prvo ulaganje označilo je %d očitanja", iz.Oznaceno)
		}
	}

	g, err := b.repo.Get(ctx, rd.ID)
	if err != nil {
		t.Fatal(err)
	}
	novi := -118
	g.LevelCm = &novi
	if err := b.repo.Update(ctx, g); err != nil {
		t.Fatal(err)
	}
	prenesi(t, b, a)

	for ime, r := range map[string]*racunalo{"a": a, "b": b} {
		if iz := r.ulozi(t); iz.Oznaceno != 1 {
			t.Errorf("računalo %s: ispravljeno očitanje nije ponovno uloženo (%d)", ime, iz.Oznaceno)
		}
		u := r.rucnaUArhivi(t)
		if len(u) != 1 || u[kad.Unix()] != -118 {
			t.Errorf("računalo %s: ručna u arhivi %v, želim samo -118 u %s", ime, u, kad)
		}
		ip, err := Zaboravi(ctx, r.baza, r.arh, idBatine, nil)
		if err != nil || ip.Obrisano != 1 {
			t.Errorf("računalo %s: pospremanje %+v, %v", ime, ip, err)
		}
	}
}
