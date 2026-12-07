package repository

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/sadrzaj"
)

// Ovjera skenom, brisanje nacrta i izmjena ovjerenog akta kad baza upis ne
// primi: ništa se ne upiše napola. Osobe i letve su izmišljene.

// Baza ne primi izvornik: akt ostaje nacrt bez broja
func TestOvjeraSkenomKadIzvornikNijeUpisan(t *testing.T) {
	baza, repo := bazaAkata(t)
	sSpremistemAkata(t)
	ctx := context.Background()
	a := nacrtAkta(t, repo, "Primjerovo")
	sken := []byte("%PDF-1.4 potpisani akt")
	_, err := baza.Exec(`CREATE TRIGGER bez_izvornika BEFORE INSERT ON akti_izvornici BEGIN SELECT RAISE(ABORT, 'disk je pun'); END`)
	nuzno(t, err)
	pokusaj := *a
	if err := repo.OvjeriAktSaSkenom(ctx, &pokusaj, ovjeren, &Izvornik{AktID: a.ID, PDF: sken, Sazetak: sadrzaj.Otisak(sken)}); err == nil {
		t.Fatal("ovjera skenom bez upisanog izvornika prošla je")
	}
	if x, err := repo.GetAkt(ctx, a.ID); err != nil || x == nil || x.Ovjeren() || x.Broj != 0 {
		t.Errorf("akt nakon neuspjele ovjere skenom: %+v %v", x, err)
	}
}

// Baza ne dopusti brisanje: nacrt ostaje i greška se vraća
func TestBrisanjeNacrtaKadBazaOdbije(t *testing.T) {
	baza, repo := bazaAkata(t)
	ctx := context.Background()
	a := nacrtAkta(t, repo, "Primjerovo")
	_, err := baza.Exec(`CREATE TRIGGER bez_brisanja BEFORE DELETE ON akti BEGIN SELECT RAISE(ABORT, 'zabranjeno'); END`)
	nuzno(t, err)
	if err := repo.DeleteAkt(ctx, a.ID); err == nil {
		t.Fatal("brisanje koje baza odbije prošlo je")
	}
	if x, err := repo.GetAkt(ctx, a.ID); err != nil || x == nil {
		t.Errorf("nacrt nakon odbijenog brisanja: %+v %v", x, err)
	}
}

// Izmjena ovjerenog akta (poništenje) kad je zahtjev prekinut i kad baza
// izmjenu ne primi: akt ostaje kakav je bio
func TestIzmjenaOvjerenogAktaKadUpisNeProde(t *testing.T) {
	baza, repo := bazaAkata(t)
	sSpremistemAkata(t)
	ctx := context.Background()
	a := nacrtAkta(t, repo, "Primjerovo")
	nuzno(t, repo.OvjeriAkt(ctx, a, ovjeren))
	procitano := procitanoAkta(t, repo, a.ID)
	izmjena := *a
	izmjena.Storno = &models.StornoAkta{Ponistio: "Iva Ivić", Razlog: "krivi stupanj", PonistenoAt: time.Now().UTC().Truncate(time.Second)}

	prekinut, prekini := context.WithCancel(ctx)
	prekini()
	if err := repo.SaveAktIstuVerziju(prekinut, &izmjena, procitano); err == nil {
		t.Error("izmjena uz prekinut zahtjev prošla je")
	}
	_, err := baza.Exec(`CREATE TRIGGER bez_izmjene BEFORE UPDATE ON akti BEGIN SELECT RAISE(ABORT, 'zabranjeno'); END`)
	nuzno(t, err)
	if err := repo.SaveAktIstuVerziju(ctx, &izmjena, procitano); err == nil {
		t.Error("izmjena koju baza ne primi prošla je")
	}
	if x, err := repo.GetAkt(ctx, a.ID); err != nil || x == nil || x.Storno != nil {
		t.Errorf("akt nakon neuspjele izmjene: %+v %v", x, err)
	}
}
