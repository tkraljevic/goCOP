package service

import (
	"strings"
	"testing"
	"time"
)

// Nacrt započet na drugom računalu: dok sve fotografije nisu ovdje, prijava
// se ne objavljuje, broj i dnevni list ne nastaju, a poruka kaže koje
// nedostaju. Kad stignu, objava prođe.
func TestPrijavaSeNeObjavljujeBezSvihFotografija(t *testing.T) {
	ctx := t.Context()
	o := novaOkolinaPrijava(t)
	sad := time.Now()
	p := o.nacrt(t, sad, sad)
	for _, naziv := range []string{"rampa.png", "brava.png", ""} {
		if _, err := o.prijave.DodajSliku(ctx, o.pero, p.ID, naziv, sivaFotografija(t)); err != nil {
			t.Fatal(err)
		}
	}
	p, err := o.repo.Get(ctx, p.ID)
	if err != nil || len(p.Slike) != 3 {
		t.Fatalf("nacrt: %+v %v", p, err)
	}
	druga, treca := p.Slike[1].ID, p.Slike[2].ID
	bajtovi, err := o.repo.Slika(ctx, druga)
	if err != nil || len(bajtovi) == 0 {
		t.Fatal("fotografija nije spremljena")
	}
	for _, k := range []struct{ makni, zeli string }{
		{druga, "Prijava nije objavljena: na ovom računalu nema fotografije 2 (brava.png). Pričekaj da stigne razmjenom ili prijavu objavi na računalu na kojem je dodana. Ako ne stigne, ukloni je s nacrta i dodaj ponovno."},
		{treca, "Prijava nije objavljena: na ovom računalu nema fotografija 2 (brava.png) i 3. Pričekaj da stignu razmjenom ili prijavu objavi na računalu na kojem su dodane. Ako ne stignu, ukloni ih s nacrta i dodaj ponovno."},
	} {
		if err := o.repo.DeleteSlika(ctx, p.ID, k.makni); err != nil {
			t.Fatal(err)
		}
		if _, _, err := o.objavi(p.ID); err == nil || err.Error() != k.zeli {
			t.Errorf("objava bez fotografije:\n%v\nželim:\n%s", err, k.zeli)
		}
	}
	nacrt, err := o.repo.Get(ctx, p.ID)
	if err != nil || nacrt.Objavljena() || nacrt.Broj != 0 || nacrt.ListID != "" {
		t.Fatalf("nacrt nakon odbijene objave: %+v %v", nacrt, err)
	}
	if l, err := o.vs.repo.ZaDan(ctx, o.pero.ID.String(), sad); err != nil || l != nil {
		t.Errorf("odbijena objava otvorila je dnevni list: %+v %v", l, err)
	}
	for _, id := range []string{druga, treca} {
		if err := o.repo.SaveSlika(ctx, id, p.ID, bajtovi); err != nil {
			t.Fatal(err)
		}
	}
	if objavljena, _, err := o.objavi(p.ID); err != nil || !objavljena.Objavljena() {
		t.Fatalf("objava sa svim fotografijama: %v", err)
	}
}

// Prazna fotografija računa se kao da je nema
func TestProvjeriFotografije(t *testing.T) {
	o := novaOkolinaPrijava(t)
	sad := time.Now()
	p := o.nacrt(t, sad, sad)
	if err := ProvjeriFotografije(p, nil, "x"); err != nil {
		t.Errorf("prijava bez fotografija: %v", err)
	}
	p, err := o.prijave.DodajSliku(t.Context(), o.pero, p.ID, "rampa.png", sivaFotografija(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := ProvjeriFotografije(p, map[string][]byte{p.Slike[0].ID: {}}, "x"); err == nil || !strings.Contains(err.Error(), "1 (rampa.png)") {
		t.Errorf("prazna fotografija: %v", err)
	}
	if err := ProvjeriFotografije(p, o.prijave.Slike(t.Context(), p), "x"); err != nil {
		t.Errorf("fotografija je ovdje: %v", err)
	}
}
