package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Kad se žig sektora ili sken potpisa ovjeritelja ne da pročitati iz baze
// ili se sken ne da otključati ključem ovog računala, ovjera ne smije
// nastaviti kao da slike nema. Ostale provjere pri ovjeri ostaju istim redom.
func TestOvjeraOdbijaNecitljivZigIliPotpis(t *testing.T) {
	ctx := context.Background()
	t.Run("žig nečitljiv iz baze", func(t *testing.T) {
		o := novaOkolinaAkta(t)
		a := o.nacrtDezurnog(t, models.AktUspostava, time.Now().Add(-time.Hour).Truncate(time.Minute))
		pokvariTablicu(t, o, "zigovi")
		_, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, a.ID, potvrdaPrimatelja)
		if !errors.Is(err, service.ErrZigNeprocitan) {
			t.Fatalf("ovjera uz nečitljiv žig: %v, želi ErrZigNeprocitan", err)
		}
		if strings.Contains(err.Error(), "no such table") {
			t.Errorf("sirova greška baze u poruci za korisnika: %q", err.Error())
		}
		nacrt, greska := o.akti.Get(ctx, a.ID)
		if greska != nil || nacrt == nil || nacrt.Ovjeren() {
			t.Fatalf("akt je ostao ovjeren nakon nečitljivog žiga: %+v %v", nacrt, greska)
		}
	})

	t.Run("potpis nečitljiv iz baze", func(t *testing.T) {
		o := novaOkolinaAkta(t)
		a := o.nacrtDezurnog(t, models.AktUspostava, time.Now().Add(-time.Hour).Truncate(time.Minute))
		pokvariTablicu(t, o, "potpisi_slike")
		_, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, a.ID, potvrdaPrimatelja)
		if !errors.Is(err, service.ErrPotpisNeprocitan) {
			t.Fatalf("ovjera uz nečitljiv potpis: %v, želi ErrPotpisNeprocitan", err)
		}
		if strings.Contains(err.Error(), "no such table") {
			t.Errorf("sirova greška baze u poruci za korisnika: %q", err.Error())
		}
	})

	t.Run("potpis šifriran drugim ključem čvora", func(t *testing.T) {
		o := novaOkolinaAkta(t)
		o.akti.SetKljuc(kljucCvora(3))
		if err := o.akti.SpremiPotpisSliku(ctx, o.rukovod, slikaPNG(t, 240, 80)); err != nil {
			t.Fatal(err)
		}
		o.akti.SetKljuc(kljucCvora(4))
		a := o.nacrtDezurnog(t, models.AktUspostava, time.Now().Add(-time.Hour).Truncate(time.Minute))
		_, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, a.ID, potvrdaPrimatelja)
		if !errors.Is(err, service.ErrPotpisNeotkljucan) {
			t.Fatalf("ovjera uz neotključiv potpis: %v, želi ErrPotpisNeotkljucan", err)
		}
	})

	t.Run("ranije provjere ovjere ostaju ispred čitanja otisaka", func(t *testing.T) {
		o := novaOkolinaAkta(t)
		a := o.nacrtDezurnog(t, models.AktUspostava, time.Now().Add(-time.Hour).Truncate(time.Minute))
		pokvariTablicu(t, o, "zigovi")
		if _, _, err := o.akti.Ovjeri(ctx, o.vodOvl, o.vodocuv, a.ID, potvrdaPrimatelja); !errors.Is(err, service.ErrUnauthorized) {
			t.Errorf("ovjera bez ovlasti uz nečitljiv žig: %v, želi ErrUnauthorized", err)
		}
		if _, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, a.ID, service.PotvrdaOvjere{}); err == nil || errors.Is(err, service.ErrZigNeprocitan) {
			t.Errorf("ovjera bez potvrde primatelja uz nečitljiv žig: %v", err)
		}
	})
}

// OtisciAkta i OtisciIspisa razlikuju sliku koja nije spremljena (nil bez
// greške) od greške čitanja iz baze ili otključavanja ključem čvora.
func TestOtisciVracajuGreskuCitanja(t *testing.T) {
	ctx := context.Background()
	t.Run("žig nije spremljen ni potpis nije spremljen", func(t *testing.T) {
		o := novaOkolinaAkta(t)
		ovjeren := ovjerenAkt(t, o, o.rukovod.ID.String())
		ot, err := o.akti.OtisciAkta(ctx, ovjeren)
		if err != nil || ot.Zig != nil || ot.Potpis != nil {
			t.Fatalf("bez slika: %+v %v", ot, err)
		}
		isp, err := o.akti.OtisciIspisa(ctx, ovjeren)
		if err != nil || isp.Zig != nil || isp.Potpis != nil {
			t.Fatalf("ispis bez slika: %+v %v", isp, err)
		}
	})

	t.Run("nečitljiv žig ruši i OtisciAkta i OtisciIspisa", func(t *testing.T) {
		o := novaOkolinaAkta(t)
		ovjeren := ovjerenAkt(t, o, o.rukovod.ID.String())
		pokvariTablicu(t, o, "zigovi")
		if _, err := o.akti.OtisciAkta(ctx, ovjeren); !errors.Is(err, service.ErrZigNeprocitan) {
			t.Errorf("OtisciAkta: %v, želi ErrZigNeprocitan", err)
		}
		if _, err := o.akti.OtisciIspisa(ctx, ovjeren); !errors.Is(err, service.ErrZigNeprocitan) {
			t.Errorf("OtisciIspisa: %v, želi ErrZigNeprocitan", err)
		}
	})

	t.Run("nečitljiv i neotključiv potpis ruše OtisciAkta", func(t *testing.T) {
		o := novaOkolinaAkta(t)
		o.akti.SetKljuc(kljucCvora(5))
		if err := o.akti.SpremiPotpisSliku(ctx, o.rukovod, slikaPNG(t, 240, 80)); err != nil {
			t.Fatal(err)
		}
		ovjeren := ovjerenAkt(t, o, o.rukovod.ID.String())
		o.akti.SetKljuc(kljucCvora(6))
		if _, err := o.akti.OtisciAkta(ctx, ovjeren); !errors.Is(err, service.ErrPotpisNeotkljucan) {
			t.Errorf("OtisciAkta s krivim ključem: %v, želi ErrPotpisNeotkljucan", err)
		}
		pokvariTablicu(t, o, "potpisi_slike")
		if _, err := o.akti.OtisciAkta(ctx, ovjeren); !errors.Is(err, service.ErrPotpisNeprocitan) {
			t.Errorf("OtisciAkta bez tablice potpisa: %v, želi ErrPotpisNeprocitan", err)
		}
	})
}

// Kad akt nema izvornik, greška slaganja crteža (npr. nečitljiv žig)
// zaustavlja slanje; kad izvornik postoji, šalje se izvornik bez obzira na to.
func TestSlanjeAktaUzGreskuCrteza(t *testing.T) {
	ctx := context.Background()
	o := novaOkolinaSanducica(t)
	a := o.aktNaZnanje(t, models.AktOvjeren)
	por := service.PorukaAkta{Predmet: "Akt 1/2026", Tekst: "U privitku je akt.", ImeDatoteke: "akt-1-2026.pdf", GreskaPDF: service.ErrZigNeprocitan}

	if _, err := o.akti.PosaljiNaZnanje(ctx, o.anaOvl, o.ana, a.ID, []string{"opcina@probna.test"}, nil, false, por); !errors.Is(err, service.ErrZigNeprocitan) {
		t.Fatalf("slanje bez izvornika uz grešku žiga: %v, želi ErrZigNeprocitan", err)
	}
	if n := len(o.srv.Poruke()); n != 0 {
		t.Fatalf("pismo je poslano unatoč grešci žiga: %d", n)
	}

	// uz spremljeni izvornik šalje se izvornik
	if err := o.akti.SpremiIzvornikPDF(ctx, a, []byte("%PDF-1.7 izvornik\n")); err != nil {
		t.Fatal(err)
	}
	ishod, err := o.akti.PosaljiNaZnanje(ctx, o.anaOvl, o.ana, a.ID, []string{"opcina@probna.test"}, nil, false, por)
	if err != nil || ishod == nil || ishod.Poslano != 1 {
		t.Fatalf("slanje s izvornikom uz grešku žiga: %+v %v", ishod, err)
	}
}
