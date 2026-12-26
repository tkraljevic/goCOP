package repository

import (
	"context"
	"strings"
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
	if err := repo.OvjeriAktSaSkenom(ctx, &pokusaj, ovjeren, &Izvornik{AktID: a.ID, PDF: sken, Sazetak: sadrzaj.Otisak(sken)}, ""); err == nil {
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

// Upis nacrta i ovjera kad baza ne primi upis ili se prekine: greška se vraća,
// a akt ostaje kakav je bio
func TestUpisAktaKadBazaOdbije(t *testing.T) {
	ctx := context.Background()
	for _, x := range []struct{ ime, kvar, greska string }{
		{"upis akta", `CREATE TRIGGER kvar BEFORE UPDATE ON akti WHEN NEW.napomena <> OLD.napomena BEGIN SELECT RAISE(ABORT, 'disk je pun'); END`, "disk je pun"},
		{"zapis u knjigu", `CREATE TRIGGER kvar BEFORE INSERT ON record_versions BEGIN SELECT RAISE(ABORT, 'knjiga ne prima'); END`, "knjiga ne prima"},
	} {
		baza, repo := bazaAkata(t)
		a := nacrtAkta(t, repo, "Primjerovo")
		_, err := baza.Exec(x.kvar)
		nuzno(t, err)
		for ime, spremi := range map[string]func(context.Context, *models.Akt) error{"SaveAkt": repo.SaveAkt, "SaveNacrt": repo.SaveNacrt} {
			izmjena := *a
			izmjena.Napomena = "nova napomena"
			if err := spremi(ctx, &izmjena); err == nil || !strings.Contains(err.Error(), x.greska) {
				t.Errorf("%s, %s: %v", x.ime, ime, err)
			}
		}
		if y, err := repo.GetAkt(ctx, a.ID); err != nil || y == nil || y.Napomena != a.Napomena {
			t.Errorf("%s: akt nakon neuspjelog upisa: %+v %v", x.ime, y, err)
		}
	}
}

// Broj se ne dodijeli kad ga baza ne upiše ili ne upiše brojač
func TestBrojAktaKadBazaOdbije(t *testing.T) {
	ctx := context.Background()
	for _, x := range []struct{ kvar, greska string }{
		{`CREATE TRIGGER kvar BEFORE UPDATE OF broj ON akti BEGIN SELECT RAISE(ABORT, 'broj ne ide'); END`, "dodjela broja akta"},
		{`CREATE TRIGGER kvar BEFORE INSERT ON akti_brojac BEGIN SELECT RAISE(ABORT, 'brojač ne ide'); END`, "brojač akata"},
	} {
		baza, repo := bazaAkata(t)
		a := nacrtAkta(t, repo, "Primjerovo")
		_, err := baza.Exec(x.kvar)
		nuzno(t, err)
		pokusaj := *a
		if err := repo.OvjeriAkt(ctx, &pokusaj, ovjeren); err == nil || !strings.Contains(err.Error(), x.greska) {
			t.Errorf("ovjera: %v, treba %q", err, x.greska)
		}
		if y, err := repo.GetAkt(ctx, a.ID); err != nil || y == nil || y.Broj != 0 || y.Ovjeren() {
			t.Errorf("akt nakon neuspjele ovjere: %+v %v", y, err)
		}
	}
}
