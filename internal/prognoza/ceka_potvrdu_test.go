package prognoza

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/plato"
)

// Brojevi u ovim provjerama su izmišljeni.

// cekaOd vraća zadano prvo očitanje poslije ispada i grešku, kao stanje
// ispravka po ručnom očitanju.
func cekaOd(od time.Time, err error) func(context.Context, string) (time.Time, error) {
	return func(context.Context, string) (time.Time, error) { return od, err }
}

// Dok ispravak od prije ispada čeka potvrdu ručnim očitanjem (Odluke
// (19. 12. 2026.)), prognoza ne uzima automatske sate od prvog očitanja
// poslije ispada do zadnjeg, ni bez prepoznavača kvara; ručno upisano
// ostaje, a napomena kaže zašto. Bez čekanja i kad se stanje ne da
// pročitati, sati ostaju.
func TestCekaPotvrduIzbacujeSate(t *testing.T) {
	o := donjiBrodStoji(t, nil)
	o.Kvarovi = nil
	o.CekaPotvrdu = cekaOd(satDB(14).Add(20*time.Minute), nil)
	ctx := sBiljeznikomKvarova(context.Background())
	sati, err := o.ucitajSirovo(ctx, "donji-brod", satDB(0))
	if err != nil {
		t.Fatal(err)
	}
	// ostaju automatski sati 0–13 h, bez ručnog u 12 h, i ručno očitanje
	if _, ima := sati[satOd(satDB(14))]; ima || !sati[satOd(satDB(12))].rucno || len(sati) != 14 {
		t.Errorf("sati koji čekaju potvrdu ostali u računu: %d", len(sati))
	}
	kv := kvaroviIzdanja(ctx)
	opis := ""
	if len(kv) == 1 {
		opis = opisKvara(kv[0])
	}
	if len(kv) != 1 || !kv[0].Izbacen() || !kv[0].Do.Equal(satDB(23)) ||
		opis != "mjerni uređaj se 22. 10. u 14 h javio poslije ispada, a ispravak od prije ispada čeka potvrdu ručnim očitanjem; "+
			"prognoza ne uzima vrijednosti uređaja dok ih ručno očitanje ne potvrdi" {
		t.Errorf("kvar %+v: %s", kv, opis)
	}
	kv[0].Drzi = true
	if !strings.HasSuffix(opisKvara(kv[0]), "dok ih ručno očitanje ne potvrdi, nego drži zadnju vrijednost prije kvara") {
		t.Errorf("vrh lanca: %s", opisKvara(kv[0]))
	}

	for ime, ceka := range map[string]func(context.Context, string) (time.Time, error){
		"ne čeka":      cekaOd(time.Time{}, nil),
		"ne da se":     cekaOd(satDB(14), errors.New("baza zaključana")),
		"bez provjere": nil,
	} {
		o.CekaPotvrdu = ceka
		sati, err := o.ucitajSirovo(context.Background(), "donji-brod", satDB(0))
		if err != nil || len(sati) != 24 {
			t.Errorf("%s: u računu %d sati, %v", ime, len(sati), err)
		}
	}
}

// Sito uz čekanje potvrde izbaci iste sate kao lanac, a svježa arhiva od
// sita ne dobiva čekanje kao kvar koji je potvrdila susjedna letva (ono ide
// u arhivu svojim retkom).
func TestSitoCekaPotvrdu(t *testing.T) {
	ctx := context.Background()
	k := &kvaroviZadani{kvarovi: []plato.Kvar{{Vrsta: plato.Zaglavljen, Od: satDB(5), Do: satDB(6), CekaPotvrdu: true}}}
	s := donjiBrodUKvaru(t, k).SCekanjemPotvrde(cekaOd(satDB(20), nil))
	p, err := s.Prosij(ctx, "donji-brod", satDB(0), satDB(23))
	if err != nil {
		t.Fatal(err)
	}
	for h := 16; h <= 23; h++ {
		if izbacen := h >= 20; p.Izbaceno(satDB(h)) != izbacen {
			t.Errorf("sat %d h: izbačen %v, želim %v", h, p.Izbaceno(satDB(h)), izbacen)
		}
	}
	if kvarovi, err := s.PotvrdjeniKvarovi(ctx, "donji-brod", satDB(0), satDB(23)); err != nil || len(kvarovi) != 0 {
		t.Errorf("čekanje potvrde među potvrđenim kvarovima: %+v %v", kvarovi, err)
	}
}
