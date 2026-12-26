package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/sadrzaj"
)

// Nacrt, ovjera skenom, poništenje i zamjena skena kad se dvije radnje na
// istom aktu preklope. Osobe i letve su izmišljene.

// procitanoAkta je vrijeme izmjene akta kakvo program pročita prije izmjene
func procitanoAkta(t *testing.T, repo *AktiRepository, id string) time.Time {
	t.Helper()
	a, err := repo.GetAkt(context.Background(), id)
	if err != nil || a == nil {
		t.Fatalf("akt %s: %+v %v", id, a, err)
	}
	return a.UpdatedAt
}

// Nacrt koji netko ovjeri između čitanja i brisanja ostaje ovjeren, s
// brojem; brisanje javlja zašto ga nije obrisalo. Nacrt bez ovjere briše se.
func TestBrisanjeNeBriseNacrtOvjerenUMedjuvremenu(t *testing.T) {
	baza, repo := bazaAkata(t)
	ctx := context.Background()
	a := nacrtAkta(t, repo, "Primjerovo")
	ovjera := *a
	t.Cleanup(func() { prijeBrisanjaNacrta = func() {} })
	prijeBrisanjaNacrta = func() {
		prijeBrisanjaNacrta = func() {}
		nuzno(t, repo.OvjeriAkt(ctx, &ovjera, ovjeren))
	}
	if err := repo.DeleteAkt(ctx, a.ID); !errors.Is(err, ErrNijeNacrtZaBrisanje) {
		t.Errorf("brisanje nacrta ovjerenog u međuvremenu: %v", err)
	}
	if x, err := repo.GetAkt(ctx, a.ID); err != nil || x == nil || !x.Ovjeren() || x.Broj != 1 {
		t.Fatalf("ovjeren akt nakon brisanja: %+v %v", x, err)
	}

	b := nacrtAkta(t, repo, "Drugovo")
	nuzno(t, repo.DeleteAkt(ctx, b.ID))
	if x, err := repo.GetAkt(ctx, b.ID); err != nil || x != nil {
		t.Errorf("nacrt nije obrisan: %+v %v", x, err)
	}
	if err := repo.DeleteAkt(ctx, a.ID); err == nil {
		t.Error("ovjeren akt je obrisan")
	}

	// nacrt koji je u međuvremenu već obrisan (dvostruki klik): drugo
	// brisanje ne javlja da je ovjeren i ne arhivira ga drugi put
	c := nacrtAkta(t, repo, "Trećevo")
	prijeBrisanjaNacrta = func() {
		prijeBrisanjaNacrta = func() {}
		nuzno(t, repo.DeleteAkt(ctx, c.ID))
	}
	if err := repo.DeleteAkt(ctx, c.ID); err != nil {
		t.Errorf("brisanje nacrta obrisanog u međuvremenu: %v", err)
	}
	var arhiva int
	nuzno(t, baza.QueryRow(`SELECT COUNT(*) FROM record_versions WHERE entity = ? AND entity_id = ? AND archived = 1`, EntityAkti, c.ID).Scan(&arhiva))
	if arhiva != 1 {
		t.Errorf("nacrt je arhiviran %d puta", arhiva)
	}
}

// Sken potpisanog akta postaje izvornik samo zajedno s ovjerom: kad baza
// ovjeru ne primi, ne ostaje ni izvornik
func TestOvjeraSkenomIzvornikSamoUzOvjeru(t *testing.T) {
	baza, repo := bazaAkata(t)
	sSpremistemAkata(t)
	ctx := context.Background()
	a := nacrtAkta(t, repo, "Primjerovo")
	sken := []byte("%PDF-1.4 potpisani akt")
	iz := &Izvornik{AktID: a.ID, PDF: sken, Sazetak: sadrzaj.Otisak(sken)}

	_, err := baza.Exec(`CREATE TRIGGER zabrana BEFORE UPDATE OF status ON akti BEGIN SELECT RAISE(ABORT, 'zabranjeno'); END`)
	nuzno(t, err)
	pokusaj := *a
	if err := repo.OvjeriAktSaSkenom(ctx, &pokusaj, ovjeren, iz, ""); err == nil {
		t.Fatal("ovjera koju baza ne primi prošla je")
	}
	if z, err := repo.ZapisIzvornika(ctx, a.ID); err != nil || z != nil {
		t.Errorf("izvornik uz ovjeru koje nema: %+v %v", z, err)
	}
	if x, err := repo.GetAkt(ctx, a.ID); err != nil || x == nil || x.Ovjeren() || x.Broj != 0 {
		t.Errorf("akt nakon neuspjele ovjere: %+v %v", x, err)
	}

	_, err = baza.Exec(`DROP TRIGGER zabrana`)
	nuzno(t, err)
	nuzno(t, repo.OvjeriAktSaSkenom(ctx, a, ovjeren, iz, ""))
	if x, err := repo.GetIzvornik(ctx, a.ID); err != nil || x == nil || string(x.PDF) != string(sken) {
		t.Errorf("izvornik nakon ovjere skenom: %+v %v", x, err)
	}
}

// Poništenje i zamjena skena upisuju se samo preko akta kakav je pročitan:
// izmjena upisana u međuvremenu ostaje, a ona koja polazi od starijeg
// čitanja odbija se i ništa ne upisuje
func TestIzmjenaOvjerenogAktaPrekoStarogCitanja(t *testing.T) {
	_, repo := bazaAkata(t)
	sSpremistemAkata(t)
	ctx := context.Background()
	a := nacrtAkta(t, repo, "Primjerovo")
	a.Rucno = &models.RucniPotpis{Potpisnik: "Iva Ivić", Sazetak: "aa11"}
	nuzno(t, repo.OvjeriAkt(ctx, a, ovjeren))
	procitano := procitanoAkta(t, repo, a.ID)

	prvo := *a
	prvo.Storno = &models.StornoAkta{Ponistio: "Iva Ivić", Razlog: "krivi stupanj", PonistenoAt: time.Now().UTC().Truncate(time.Second)}
	nuzno(t, repo.SaveAktIstuVerziju(ctx, &prvo, procitano))

	drugo := *a
	drugo.Storno = &models.StornoAkta{Ponistio: "Ana Anić", Razlog: "kriva dionica", PonistenoAt: time.Now().UTC().Truncate(time.Second)}
	if err := repo.SaveAktIstuVerziju(ctx, &drugo, procitano); !errors.Is(err, ErrAktPromijenjen) {
		t.Errorf("drugo poništenje preko starog čitanja: %v", err)
	}
	novi := []byte("%PDF-1.4 novi sken")
	zamjena := *a
	zamjena.ZamjeneSkena = []models.ZamjenaSkena{{StariSazetak: "aa11", NoviSazetak: sadrzaj.Otisak(novi), Zamijenio: "Ana Anić", Razlog: "nečitko"}}
	if err := repo.ZamijeniSken(ctx, &zamjena, &Izvornik{AktID: a.ID, PDF: novi, Sazetak: sadrzaj.Otisak(novi)}, procitano); !errors.Is(err, ErrAktPromijenjen) {
		t.Errorf("zamjena skena preko starog čitanja: %v", err)
	}
	x, err := repo.GetAkt(ctx, a.ID)
	if err != nil || x == nil || x.Storno == nil || x.Storno.Ponistio != "Iva Ivić" || len(x.ZamjeneSkena) != 0 {
		t.Fatalf("akt nakon preklopljenih izmjena: %+v %v", x, err)
	}
	if z, err := repo.ZapisIzvornika(ctx, a.ID); err != nil || z != nil {
		t.Errorf("izvornik uz odbijenu zamjenu: %+v %v", z, err)
	}

	// s novim čitanjem izmjena prolazi; akt kojeg nema ne mijenja se
	nuzno(t, repo.ZamijeniSken(ctx, &zamjena, &Izvornik{AktID: a.ID, PDF: novi, Sazetak: sadrzaj.Otisak(novi)}, procitanoAkta(t, repo, a.ID)))
	if err := repo.SaveAktIstuVerziju(ctx, &models.Akt{ID: "nema-ga"}, procitano); !errors.Is(err, ErrAktPromijenjen) {
		t.Errorf("akt kojeg nema: %v", err)
	}
}
