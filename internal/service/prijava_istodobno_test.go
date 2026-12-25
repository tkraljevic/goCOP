package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Isti nacrt prijave otvoren na dva mjesta. Osobe i tekstovi su izmišljeni.

func unosRampe(opis string) UnosPrijave {
	return UnosPrijave{Vrsta: models.PrijavaObavijest, Naslov: "Oštećena rampa", Opis: opis, Datum: time.Now()}
}

// Spremanje započeto prije objave ne vraća objavljenu prijavu u nacrt, a
// njegova fotografija ne ostaje u spremištu.
func TestSpremanjePoslijeObjaveNeVracaNacrt(t *testing.T) {
	ctx, o := t.Context(), novaOkolinaPrijava(t)
	p, err := o.prijave.Spremi(ctx, o.pero, "", unosRampe("brava odrezana"))
	if err != nil {
		t.Fatal(err)
	}
	star, err := o.prijave.nacrtZaUnos(ctx, o.pero, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	objavljena, _, err := o.objavi(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	foto := probneFotografije(t, "rampa.png")
	if err := o.prijave.spremiSFotografijama(ctx, star, foto); !errors.Is(err, repository.ErrPrijavaObjavljena) {
		t.Errorf("spremanje poslije objave: %v", err)
	}
	if b, err := o.repo.Slika(ctx, foto[0].opis.ID); err != nil || b != nil {
		t.Error("fotografija nespremljenog nacrta ostala je u spremištu")
	}
	u, err := o.repo.Get(ctx, p.ID)
	if err != nil || u.Status != models.PrijavaObjavljena || u.Broj != objavljena.Broj || u.Opis != "brava odrezana" {
		t.Errorf("%+v %v", u, err)
	}
	// druga objava iste prijave ne kaže da je prijava promijenjena
	star.Status, star.ObjavljenoAt = models.PrijavaObjavljena, u.ObjavljenoAt
	if err := o.prijave.objaviSBrojem(ctx, star, func(*models.PrijavaSTerena) ([]byte, error) { return []byte("%PDF-1.4\n%%EOF\n"), nil }); !errors.Is(err, repository.ErrPrijavaObjavljena) {
		t.Errorf("druga objava: %v", err)
	}
}

// Nacrt promijenjen dok se izrađuje PDF ne objavljuje se sa starim tekstom, a
// ponovljena objava nosi novi.
func TestIzmjenaZaVrijemeObjave(t *testing.T) {
	ctx, o := t.Context(), novaOkolinaPrijava(t)
	p, err := o.prijave.Spremi(ctx, o.pero, "", unosRampe("stari opis"))
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = o.prijave.Objavi(ctx, o.pero, p.ID, nil, func(*models.PrijavaSTerena) ([]byte, error) {
		_, err := o.prijave.Spremi(ctx, o.pero, p.ID, unosRampe("novi opis"))
		return []byte("%PDF-1.4\n%%EOF\n"), err
	})
	if !errors.Is(err, repository.ErrPrijavaIzmijenjena) || !strings.HasPrefix(err.Error(), "Prijava nije objavljena jer") {
		t.Errorf("objava: %v", err)
	}
	if u, err := o.repo.Get(ctx, p.ID); err != nil || u.Status != models.PrijavaNacrt || u.Opis != "novi opis" {
		t.Errorf("%+v %v", u, err)
	}
	if u, _, err := o.objavi(p.ID); err != nil || u.Opis != "novi opis" {
		t.Errorf("ponovljena objava: %+v %v", u, err)
	}
}

// Od dva istodobna spremanja istog nacrta drugo se odbije, pa fotografija prvog
// ostaje. Ponovljeno spremanje doda i drugu.
func TestDvijeFotografijeIstodobno(t *testing.T) {
	ctx, o := t.Context(), novaOkolinaPrijava(t)
	p, err := o.prijave.Spremi(ctx, o.pero, "", unosRampe("brava odrezana"))
	if err != nil {
		t.Fatal(err)
	}
	a, errA := o.prijave.nacrtZaUnos(ctx, o.pero, p.ID)
	b, errB := o.prijave.nacrtZaUnos(ctx, o.pero, p.ID)
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	if err := o.prijave.spremiSFotografijama(ctx, a, probneFotografije(t, "prva.png")); err != nil {
		t.Fatal(err)
	}
	druga := probneFotografije(t, "druga.png")
	if err := o.prijave.spremiSFotografijama(ctx, b, druga); !errors.Is(err, repository.ErrPrijavaIzmijenjena) || !strings.HasPrefix(err.Error(), "Nacrt nije spremljen jer") {
		t.Errorf("drugo spremanje: %v", err)
	}
	if s, err := o.repo.Slika(ctx, druga[0].opis.ID); err != nil || s != nil {
		t.Error("nespremljena fotografija ostala je u spremištu")
	}
	if u, err := o.prijave.Spremi(ctx, o.pero, p.ID, unosRampe("brava odrezana"), probneFotografije(t, "druga.png")...); err != nil || len(u.Slike) != 2 {
		t.Errorf("ponovljeno spremanje: %+v %v", u, err)
	}
}

// Nacrt obrisan u međuvremenu ne nastaje ponovno
func TestObrisanNacrtSeNeVraca(t *testing.T) {
	ctx, o := t.Context(), novaOkolinaPrijava(t)
	p, err := o.prijave.Spremi(ctx, o.pero, "", unosRampe("brava odrezana"))
	if err != nil {
		t.Fatal(err)
	}
	if err := o.repo.Delete(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if err := o.repo.Save(ctx, p); !errors.Is(err, repository.ErrPrijavaIzmijenjena) {
		t.Errorf("spremanje obrisanog: %v", err)
	}
}
