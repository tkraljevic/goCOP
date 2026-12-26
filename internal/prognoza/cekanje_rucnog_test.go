package prognoza

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// Brojevi u ovim provjerama su izmišljeni.

// cekaOd vraća zadano čekanje ručnog očitanja i grešku, kao stanje
// ispravka po ručnom očitanju.
func cekaOd(od time.Time, stanje models.StanjeCekanja, err error) func(context.Context, string) (models.CekanjeRucnog, error) {
	return func(context.Context, string) (models.CekanjeRucnog, error) {
		return models.CekanjeRucnog{Od: od, Stanje: stanje}, err
	}
}

// Dok vrijednosti uređaja čekaju ručno očitanje (Odluke (19. 12. 2026.)),
// prognoza ne uzima automatske sate od prvog koji čeka do zadnjeg, ni bez
// prepoznavača kvara; ručno upisano ostaje, a napomena kaže zašto. Bez
// čekanja i kad se stanje ne da pročitati, sati ostaju.
func TestCekanjeRucnogIzbacujeSate(t *testing.T) {
	o := donjiBrodStoji(t, nil)
	o.Kvarovi = nil
	o.CekanjeRucnog = cekaOd(satDB(14).Add(20*time.Minute), models.NakonIspada, nil)
	ctx := sBiljeznikomKvarova(context.Background())
	sati, err := o.ucitajSirovo(ctx, "donji-brod", satDB(0))
	if err != nil {
		t.Fatal(err)
	}
	// ostaju automatski sati 0–13 h, bez ručnog u 12 h, i ručno očitanje
	if _, ima := sati[satOd(satDB(14))]; ima || !sati[satOd(satDB(12))].rucno || len(sati) != 14 {
		t.Errorf("sati koji čekaju ručno očitanje ostali u računu: %d", len(sati))
	}
	kv := kvaroviIzdanja(ctx)
	if len(kv) != 1 || !kv[0].Izbacen() || !kv[0].Do.Equal(satDB(23)) || kv[0].CekaRucno != models.NakonIspada {
		t.Fatalf("kvar %+v", kv)
	}

	for ime, ceka := range map[string]func(context.Context, string) (models.CekanjeRucnog, error){
		"ne čeka":      cekaOd(time.Time{}, "", nil),
		"ne da se":     cekaOd(satDB(14), models.NakonIspada, errors.New("baza zaključana")),
		"bez provjere": nil,
	} {
		o.CekanjeRucnog = ceka
		sati, err := o.ucitajSirovo(context.Background(), "donji-brod", satDB(0))
		if err != nil || len(sati) != 24 {
			t.Errorf("%s: u računu %d sati, %v", ime, len(sati), err)
		}
	}
}

// Napomena izdanja za svako od tri stanja čekanja kaže zašto i dokle
// prognoza ne uzima vrijednosti uređaja, a za vrh lanca i što drži.
func TestOpisCekanjaRucnog(t *testing.T) {
	for _, s := range []struct {
		stanje     models.StanjeCekanja
		opis, drzi string
	}{
		{models.NakonIspada,
			"mjerni uređaj opet javlja od 22. 10. u 14 h, poslije ispada, a ispravak od prije ispada čeka potvrdu ručnim očitanjem; " +
				"dok ono ne stigne, prognoza ne uzima vrijednosti uređaja",
			", nego drži zadnju vrijednost prije ispada"},
		{models.CekaDrugoRucno,
			"od 22. 10. u 14 h razlika prema ručnom očitanju čeka potvrdu drugim ručnim očitanjem; " +
				"dok ono ne stigne, prognoza ne uzima vrijednosti uređaja",
			", nego drži zadnju vrijednost prije ručnog očitanja"},
		{models.RazlikaVecaOd150,
			"od 22. 10. u 14 h ručno očitanje i mjerni uređaj razlikuju se za više od 150 cm; " +
				"dok se opet ne slože, prognoza ne uzima vrijednosti uređaja",
			", nego drži zadnju vrijednost prije ručnog očitanja"},
	} {
		k := KvarMjerila{Letva: "donji-brod", Kvar: plato.Kvar{Od: satDB(14), Do: satDB(23), Traje: true, CekaRucno: s.stanje}}
		if got := opisKvara(k); got != s.opis {
			t.Errorf("%s: %q", s.stanje, got)
		}
		k.Drzi = true
		if got := opisKvara(k); got != s.opis+s.drzi {
			t.Errorf("%s, vrh lanca: %q", s.stanje, got)
		}
	}
}

// Poslije ispada ručno očitanje je stiglo, a uređaj se od tada još nije
// javio, pa čekanje traje: napomena ne kaže da se ručno čeka. Ručno izmjeren
// protok nije očitanje koje se čeka.
func TestOpisCekanjaKadJeRucnoStiglo(t *testing.T) {
	k := KvarMjerila{Letva: "donji-brod", Kvar: plato.Kvar{Od: satDB(14), Do: satDB(23), Traje: true, CekaRucno: models.NakonIspada},
		Drzi: true, DrziRucno: true}
	pocetak := "mjerni uređaj opet javlja od 22. 10. u 14 h, poslije ispada, a ispravak od prije ispada čeka potvrdu ručnim očitanjem; "
	for ime, x := range map[string]struct {
		rucni, protok []int64
		zelim         string
	}{
		"vodostaj": {[]int64{satOd(satDB(23))}, nil,
			"ručno očitanje je stiglo; dok se uređaj poslije njega ne javi, prognoza drži to očitanje"},
		"samo protok": {nil, []int64{satOd(satDB(23))},
			"dok ono ne stigne, prognoza ne uzima vrijednosti uređaja, nego drži zadnje ručno očitanje"},
	} {
		k.Rucni, k.RucniProtok = x.rucni, x.protok
		if got := opisKvara(k); got != pocetak+x.zelim {
			t.Errorf("%s: %q", ime, got)
		}
	}
	k.Rucni, k.Drzi, k.DrziRucno = []int64{satOd(satDB(23))}, false, false
	if got := opisKvara(k); strings.Contains(got, "drži") {
		t.Errorf("letva koja nije vrh lanca ništa ne drži: %q", got)
	}
}

// Čekanje ručnog vrijedi za cijeli uređaj: izbacuje i sate bez vodostaja
// (elektrana javlja samo protok), a ručno upisano ostaje. U napomenama
// stoji uz automatski kvar istog početka, a ne umjesto njega.
func TestCekanjeRucnogCijeliUredjaj(t *testing.T) {
	sati := map[int64]sirovoOcitanje{}
	for h := int64(0); h < 10; h++ {
		sati[satOd(satDB(int(h)))] = sirovoOcitanje{q: sql.NullFloat64{Float64: 100, Valid: true}}
	}
	sati[satOd(satDB(5))] = sirovoOcitanje{q: sql.NullFloat64{Float64: 100, Valid: true}, rucno: true}
	redom, _ := automatskiSati(sati)
	izbaciSate(sati, redom, plato.Kvar{Od: satDB(3), Do: satDB(6), CekaRucno: models.CekaDrugoRucno})
	if _, ima := sati[satOd(satDB(4))]; ima || !sati[satOd(satDB(5))].rucno || len(sati) != 7 {
		t.Errorf("uz čekanje ostalo %d sati", len(sati))
	}

	automatski := KvarMjerila{Letva: "donji-brod", Kvar: plato.Kvar{Vrsta: plato.Zaglavljen, Od: satDB(3), Do: satDB(8)}}
	ceka := KvarMjerila{Letva: "donji-brod", Kvar: plato.Kvar{Od: satDB(3), Do: satDB(6), Traje: true, CekaRucno: models.NakonIspada}}
	if out := jednomPoKvaru([]KvarMjerila{automatski, ceka}); len(out) != 2 || out[1].CekaRucno != models.NakonIspada {
		t.Errorf("čekanje i automatski kvar istog početka: %+v", out)
	}
}

// Sito uz čekanje ručnog izbaci iste sate kao lanac, a svježa arhiva od
// sita ne dobiva čekanje kao kvar koji je potvrdila susjedna letva (ono ide
// u arhivu svojim retkom).
func TestSitoCekanjeRucnog(t *testing.T) {
	ctx := context.Background()
	k := &kvaroviZadani{kvarovi: []plato.Kvar{{Vrsta: plato.Zaglavljen, Od: satDB(5), Do: satDB(6), CekaRucno: models.NakonIspada}}}
	s := donjiBrodUKvaru(t, k).SCekanjemRucnog(cekaOd(satDB(20), models.RazlikaVecaOd150, nil))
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
		t.Errorf("čekanje ručnog među potvrđenim kvarovima: %+v %v", kvarovi, err)
	}
}

// Rupa koju su ostavile vrijednosti uređaja koje čekaju ručno očitanje
// opisuje se kao čekanje, a ne kao kvar; kad u istoj rupi počne i pravi
// kvar, opis daje onaj koji je počeo prvi.
func TestRupaOdCekanjaRucnog(t *testing.T) {
	const z = 500000
	ctx := sBiljeznikomKvarova(context.Background())
	zabiljeziKvar(ctx, KvarMjerila{Letva: "srednja", Kvar: plato.Kvar{Od: time.Unix((z+2)*3600, 0), Traje: true, CekaRucno: models.CekaDrugoRucno}})
	zabiljeziKvar(ctx, kvarRupe("srednja", z+4, true))
	zabiljeziKvar(ctx, kvarRupe("donja", z+1, true))
	zabiljeziKvar(ctx, KvarMjerila{Letva: "donja", Kvar: plato.Kvar{Od: time.Unix((z+3)*3600, 0), Traje: true, CekaRucno: models.NakonIspada}})
	srednja := []RekonstruiranaRupa{{Zadnje: z, Sati: 30}, {Zadnje: z, Sljedece: z + 31, Sati: 30}}
	kvaroviRupa(ctx, "srednja", srednja)
	donja := []RekonstruiranaRupa{{Zadnje: z, Sati: 30}}
	kvaroviRupa(ctx, "donja", donja)
	if srednja[0].KvarOd != z+2 || !srednja[0].CekaRucno || donja[0].KvarOd != z+1 || donja[0].CekaRucno {
		t.Fatalf("rupe srednja %+v, donja %+v", srednja, donja)
	}
	if got, want := srednja[0].zasto(), "vrijednosti mjernog uređaja od "+satOpisa(z+2)+" čekaju ručno očitanje"; got != want {
		t.Errorf("čekanje traje: %q", got)
	}
	if got, want := srednja[1].zasto(), "vrijednosti mjernog uređaja od "+satOpisa(z+2)+" do "+satOpisa(z+31)+" čekale su ručno očitanje"; got != want {
		t.Errorf("čekanje završilo: %q", got)
	}
}

// Kad se čekanje ručnog ne da pročitati, lanac ipak izbaci sate kvara koji
// potvrđuje susjed i sate pod ručnom oznakom, a kad se kvarovi ne daju
// provjeriti, izbaci sate koji čekaju ručno. Greška jednog dijela ne baca
// drugi, nego stoji uz izdanje.
func TestGreskaJednogDijelaNeBacaDrugi(t *testing.T) {
	k := &kvaroviZadani{kvarovi: []plato.Kvar{
		{Vrsta: plato.Zaglavljen, Od: satDB(5), Do: satDB(8), Cm: 412, Susjed: &plato.Pomak{Letva: "gornji-brod", Cm: 38}},
		{Vrsta: plato.Zaglavljen, Od: satDB(15), Do: satDB(18), Oznaka: &plato.Oznaka{ID: "o1", Od: satDB(15), Do: satDB(18)}},
	}}
	o := donjiBrodStoji(t, k)
	o.CekanjeRucnog = cekaOd(satDB(20), models.NakonIspada, errors.New("vodostaj nije cijeli broj"))
	ctx := sBiljeznikomKvarova(context.Background())
	sati, err := o.ucitajSirovo(ctx, "donji-brod", satDB(0))
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []int{5, 8, 15, 18} {
		if _, ima := sati[satOd(satDB(h))]; ima {
			t.Errorf("uz grešku čekanja sat %d h u kvaru je u računu", h)
		}
	}
	if _, ima := sati[satOd(satDB(21))]; !ima {
		t.Error("uz grešku čekanja izbačen je sat koji ne čeka")
	}
	if kv := kvaroviIzdanja(ctx); len(kv) != 2 {
		t.Errorf("kvarovi izdanja uz grešku čekanja: %+v", kv)
	}
	// sito svježe arhive grešku čekanja ne prešuti: bez nje se ne zna što
	// je u kvaru, pa mjerenje ne smije proći kao provjereno
	if _, err := donjiBrodUKvaru(t, k).SCekanjemRucnog(o.CekanjeRucnog).Prosij(context.Background(), "donji-brod", satDB(0), satDB(23)); err == nil {
		t.Error("sito uz grešku čekanja nije vratilo grešku")
	}

	k.kvarovi, k.greska = nil, errors.New("arhiva zauzeta")
	o.CekanjeRucnog = cekaOd(satDB(20), models.NakonIspada, nil)
	sati, err = o.ucitajSirovo(context.Background(), "donji-brod", satDB(0))
	if err != nil {
		t.Fatal(err)
	}
	if _, ima := sati[satOd(satDB(21))]; ima || len(sati) != 20 {
		t.Errorf("uz grešku prepoznavača u računu %d sati, i oni koji čekaju ručno", len(sati))
	}
}

// Izvoz izdanja uz grešku čekanja vraća grešku: sat koji možda čeka ručno
// ne smije uzeti kao mjerenje.
func TestProsijOcitanjaVracaGreskuCekanja(t *testing.T) {
	s := NovoSito(praznaOcitanjaRacuna(t), nil, &kvaroviZadani{}).
		SCekanjemRucnog(cekaOd(satDB(20), models.NakonIspada, errors.New("vodostaj nije cijeli broj")))
	if _, err := s.ProsijOcitanja(context.Background(), "donji-brod", ocitanjaDonjegBroda()); err == nil {
		t.Error("greška čekanja nije vraćena")
	}
}

// Stranice pitaju sito što je izmjereno. Kad se čekanje ručnog ili kvar ne
// da provjeriti, sito vraća grešku, pa vrijednost iz kvara ne ispadne
// izmjerena.
func TestProsijVracaGreskuCekanjaIKvara(t *testing.T) {
	ctx := context.Background()
	cekanje := donjiBrodUKvaru(t, &kvaroviZadani{}).
		SCekanjemRucnog(cekaOd(satDB(20), models.NakonIspada, errors.New("vodostaj nije cijeli broj")))
	if _, err := cekanje.Prosij(ctx, "donji-brod", satDB(0), satDB(23)); err == nil {
		t.Error("greška čekanja nije vraćena")
	}
	kvar := donjiBrodUKvaru(t, &kvaroviZadani{greska: errors.New("susjed se ne da pročitati")})
	if _, err := kvar.Prosij(ctx, "donji-brod", satDB(0), satDB(23)); err == nil {
		t.Error("greška prepoznavanja kvara nije vraćena")
	}
}
