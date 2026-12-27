package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/poslovi"
	"gocop/internal/prognoza"
	"gocop/internal/web"
)

// Odluke (8. 10. 2026.), pitanje 15: priprema modela baca naučene dnevne
// modele, pa ih idući krug uči iznova iz arhive, a ne tek iza ponoći — i kad
// namještanje lanca padne. Čvor koji prognozu ne izdaje ne priprema ništa.
func TestPripremaModelaUciDnevneIznova(t *testing.T) {
	stari := zaboraviDnevneModele
	t.Cleanup(func() { zaboraviDnevneModele = stari })
	zaboravljeno := 0
	zaboraviDnevneModele = func() { zaboravljeno++ }

	for _, izdaje := range []bool{false, true} {
		zaboravljeno = 0
		k, uvoznik := okolinaKruga(t, izdaje)
		priprema := pripremaModela(k.mreza, k.osvjezivac.Arhiva, k.prognoze, uvoznik, k.osvjezivac,
			func(context.Context, *prognoza.Ishod) error { t.Error("objava bez namještenog modela"); return nil })
		// Arhiva je prazna, pa namještanje pada; dnevni modeli su već bačeni.
		err := priprema(context.Background(), &poslovi.Posao{})
		if err == nil {
			t.Fatalf("izdaje=%v: priprema iz prazne arhive prošla", izdaje)
		}
		want := 0
		if izdaje {
			want = 1
		} else if !strings.Contains(err.Error(), "model nije pripremljen: ovo računalo ne izdaje prognozu") {
			t.Errorf("čvor koji ne izdaje: %v", err)
		}
		if zaboravljeno != want {
			t.Errorf("izdaje=%v: dnevni modeli bačeni %d puta, želim %d", izdaje, zaboravljeno, want)
		}
	}
}

// Kiša po međuslivovima uz izvoz ranijeg izdanja je ona koju je to izdanje
// imalo, s njegovim satom za dnevnu prognozu; bez ranijeg izdanja izdavač
// uzima živu kišu, a primatelj onu iz zadnjeg izdanja.
func TestKisaZaStanjeRanijegIzdanja(t *testing.T) {
	pb, err := prognoza.Otvori(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer pb.Close()
	const staro, novo = int64(497500), int64(497600)
	for sat, mm := range map[int64]float64{staro: 4, novo: 9} {
		if err := prognoza.SpremiIzdane(pb, []prognoza.Izdana{{Letva: "gornja", Velicina: "vodostaj", Izdano: sat, Ciljni: sat + 1,
			Vrijednost: 100, Dolje: 99, Gore: 101, Model: prognoza.ModelLanac}}); err != nil {
			t.Fatal(err)
		}
		if _, err := prognoza.SpremiZapisIzdanja(pb, prognoza.ZapisIzdanja{Izdano: sat,
			Kisa: map[string]prognoza.DnevniNiz{prognoza.OborinaKljuc("A"): {0: mm}}}); err != nil {
			t.Fatal(err)
		}
	}
	ziva := func() (map[string]prognoza.DnevniNiz, error) {
		return map[string]prognoza.DnevniNiz{prognoza.OborinaKljuc("A"): {0: 30}}, nil
	}
	ranije := func(sat int64) context.Context {
		iz := time.Unix(sat*3600, 0)
		return web.UzRanijeIzdanje(context.Background(), web.RanijeIzdanje{Trazeno: iz, Izdano: iz})
	}
	kljuc := prognoza.OborinaKljuc("A")
	for _, izdaje := range []bool{true, false} {
		kisa, sat, err := kisaZaStanje(ranije(staro), pb, ziva, izdaje)
		if err != nil || sat != staro || kisa[kljuc][0] != 4 {
			t.Errorf("ranije izdanje (izdaje %v): %v %d %v", izdaje, kisa, sat, err)
		}
	}
	if kisa, sat, err := kisaZaStanje(context.Background(), pb, ziva, true); err != nil || sat != novo || kisa[kljuc][0] != 30 {
		t.Errorf("izdavač: %v %d %v", kisa, sat, err)
	}
	if kisa, sat, err := kisaZaStanje(context.Background(), pb, ziva, false); err != nil || sat != novo || kisa[kljuc][0] != 9 {
		t.Errorf("primatelj: %v %d %v", kisa, sat, err)
	}
	// Izdanje bez zapisane kiše ne smije reći da kiše nije bilo.
	if _, _, err := kisaZaStanje(ranije(staro-1), pb, ziva, true); err == nil {
		t.Error("izdanje bez zapisane kiše bez greške")
	}
}

// Izdavač kišu po slivovima uzima živu, a ostali čvorovi onu uz izdanje. I
// izdavač mora imati kišu za svih 6 dana unaprijed, inače mu stupac
// „Očekivano 6 dana” ostane prazan; razina i ostali zbrojevi ostaju isti kao
// iz kiše koju nosi izdanje.
func TestIzdavacImaKisuZaSestDana(t *testing.T) {
	var sliv string
	for s := range prognoza.SlivoviUPrognozi() {
		if sliv == "" || s < sliv {
			sliv = s
		}
	}
	if sliv == "" {
		t.Fatal("dnevni model nema nijedan međusliv")
	}
	// na jedinoj točki međusliva svaki sat padne 1 mm
	iz := &prognoza.OborinskiIzvor{
		Tocke: []prognoza.OborinskaTocka{{Code: "proba-1", Sliv: sliv, Tezina: 1}},
		Satne: func(od, do int64) (map[string]map[int64]float64, error) {
			sati := map[int64]float64{}
			for h := od; h <= do; h++ {
				sati[h] = 1
			}
			return map[string]map[int64]float64{"proba-1": sati}, nil
		},
	}
	pb, err := prognoza.Otvori(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer pb.Close()
	pragovi := map[string]prognoza.PragoviKise{sliv: {Dan1: [3]float64{10, 20, 30}, Dan3: [3]float64{60, 120, 180}, Godina: 30}}
	stanje := func(izdaje bool) prognoza.StanjeSliva {
		kisa, _, err := kisaZaStanje(context.Background(), pb, zivaKisa(iz), izdaje)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range prognoza.StanjeSlivova(kisa, pragovi) {
			if s.Sliv == sliv {
				return s
			}
		}
		t.Fatalf("međusliva %s nema u kiši po slivovima", sliv)
		return prognoza.StanjeSliva{}
	}

	izdavac := stanje(true)
	if !izdavac.ImaDolazi6 || izdavac.Dolazi6 != 144 {
		t.Errorf("izdavač: očekivano 6 dana %v mm (ima %v), želim 144 mm", izdavac.Dolazi6, izdavac.ImaDolazi6)
	}
	if izdavac.Razina != 2 {
		t.Errorf("izdavač: razina %d, želim 2 (24 mm u 24 sata)", izdavac.Razina)
	}

	// kiša uz izdanje ima onoliko dana unatrag koliko model gleda
	sat := time.Now().Unix() / 3600
	uzIzdanje, err := prognoza.OborineOkoSada(iz.BezSnijega(), sat, slices.Max(prognoza.OborinskiDani), prognoza.DaniKiseUnaprijed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prognoza.SpremiZapisIzdanja(pb, prognoza.ZapisIzdanja{Izdano: sat, Kisa: uzIzdanje}); err != nil {
		t.Fatal(err)
	}
	if primatelj := stanje(false); !reflect.DeepEqual(izdavac, primatelj) {
		t.Errorf("izdavač i čvor koji kišu čita iz izdanja se razlikuju:\n%+v\n%+v", izdavac, primatelj)
	}
}

// lazniModel zamijeni namještanje lanca i provjeru unatrag: namještanje
// spremi dva pojasa, a provjera zapiše pet promašaja ili vrati zadanu
// grešku. Obje provjere da pišu u dnevnik posla p, a provjera i da zapisuje.
func lazniModel(t *testing.T, p *poslovi.Posao, greskaProvjere error) {
	t.Helper()
	staroN, staroP, staroZ := namjestiLanac, provjeriUnatrag, zaboraviDnevneModele
	t.Cleanup(func() { namjestiLanac, provjeriUnatrag, zaboraviDnevneModele = staroN, staroP, staroZ })
	zaboraviDnevneModele = func() {}
	namjestiLanac = func(_, _ *sql.DB, o prognoza.OpcijeNamjestanja) (int, error) {
		if o.Dnevnik != io.Writer(p) || o.Korak == nil || o.Probno {
			t.Errorf("namještanje: %+v", o)
		}
		return 2, nil
	}
	provjeriUnatrag = func(_, _ *sql.DB, o prognoza.OpcijeProvjere) (int, error) {
		if o.Dnevnik != io.Writer(p) || !o.Zapisi {
			t.Errorf("provjera: dnevnik %v, zapisi %v", o.Dnevnik, o.Zapisi)
		}
		return 5, greskaProvjere
	}
}

// pripremi pokrene pripremu modela na krugu k i vrati završnu poruku i grešku
func pripremi(k *satniKrug, p *poslovi.Posao) (string, error) {
	priprema := pripremaModela(k.mreza, k.osvjezivac.Arhiva, k.prognoze, k.uvoznik, k.osvjezivac, k.objavi)
	err := priprema(context.Background(), p)
	return p.Stanje().Sazetak, err
}

// Priprema modela izda prognozu novim modelom odmah i to kaže u završnoj
// poruci, s riječima koje se slažu s brojem pojasa i promašaja.
func TestPripremaModelaIzdajeNovimModelom(t *testing.T) {
	k, objavljeno := izdavackiKrug(t)
	p := &poslovi.Posao{}
	lazniModel(t, p, nil)
	sazetak, err := pripremi(k, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(*objavljeno) != 1 {
		t.Fatalf("objavljeno %d izdanja, želim 1", len(*objavljeno))
	}
	zelim := "Namještena 2 pojasa, zapisano 5 promašaja; prognoza je izdana novim modelom za " +
		time.Unix((*objavljeno)[0].Sada*3600, 0).In(models.Zagreb).Format("2.1. u 15:04") + "."
	if sazetak != zelim {
		t.Errorf("poruka %q, želim %q", sazetak, zelim)
	}
}

// Svaki korak pripreme koji ne uspije zaustavi je i kaže što je zapelo;
// završne poruke o uspjehu tada nema, a prognoza se ne objavi.
func TestPripremaModelaKojaNijeUspjela(t *testing.T) {
	p := &poslovi.Posao{}
	lazniModel(t, p, errors.New("arhiva je prekratka za provjeru"))
	k, objavljeno := izdavackiKrug(t)
	if sazetak, err := pripremi(k, p); err == nil || err.Error() != "arhiva je prekratka za provjeru" || sazetak != "" {
		t.Errorf("provjera unatrag: %v, poruka %q", err, sazetak)
	}

	p = &poslovi.Posao{}
	lazniModel(t, p, nil)
	bezModela, _ := okolinaKruga(t, true) // prazna baza prognoza; objava ruši test
	if sazetak, err := pripremi(bezModela, p); err == nil ||
		!strings.HasPrefix(err.Error(), "model je spremljen, ali izdavanje nije uspjelo: ") || sazetak != "" {
		t.Errorf("izdavanje: %v, poruka %q", err, sazetak)
	}

	p = &poslovi.Posao{}
	lazniModel(t, p, nil)
	zabraniZapisIzdanja(t, k.prognoze)
	if sazetak, err := pripremi(k, p); err == nil ||
		!strings.HasPrefix(err.Error(), "model je spremljen, ali zapis prognoze nije uspio: ") || sazetak != "" {
		t.Errorf("zapis: %v, poruka %q", err, sazetak)
	}
	if len(*objavljeno) != 0 {
		t.Errorf("objavljeno %d izdanja, a priprema nije uspjela", len(*objavljeno))
	}
}

// Dok satni krug traje, priprema ne izdaje prognozu: novi model vrijedi od
// idućeg kruga.
func TestPripremaModelaDokKrugTraje(t *testing.T) {
	izdano, err := izdajNovimModelom(context.Background(), &poslovi.Posao{}, true, nil,
		func(context.Context, *prognoza.Ishod) error { t.Error("objava dok krug traje"); return nil })
	if err != nil || izdano != "novi model vrijedi od idućeg satnog kruga, jer krug upravo traje" {
		t.Errorf("%q, %v", izdano, err)
	}
}

// Kad u pripremi modela slanje razmjenom ne uspije, model i prognoza ostaju
// na ovom računalu, a ishod posla jasno kaže da prognoza nije zapisana za
// razmjenu.
func TestPripremaModelaKadSlanjeRazmjenomNeUspije(t *testing.T) {
	k, _ := izdavackiKrug(t)
	k.objavi = func(context.Context, *prognoza.Ishod) error {
		return errors.New("knjiga se ne da zapisati")
	}
	p := &poslovi.Posao{}
	lazniModel(t, p, nil)

	sazetak, err := pripremi(k, p)
	if err != nil {
		t.Fatalf("priprema ne smije pasti kad je prognoza već spremljena: %v", err)
	}
	if strings.Contains(sazetak, "prognoza je izdana") {
		t.Errorf("sažetak ne smije reći da je prognoza izdana: %q", sazetak)
	}
	if !strings.Contains(sazetak, "nije zapisana za razmjenu; ostala je na ovom računalu") {
		t.Errorf("sažetak: %q", sazetak)
	}
	var broj int
	if err := k.prognoze.QueryRow(`SELECT count(*) FROM izdane`).Scan(&broj); err != nil || broj == 0 {
		t.Errorf("izračunata prognoza mora ostati spremljena: broj=%d err=%v", broj, err)
	}
}

// objavljivacIzdanja vraća nil kad zapis u knjigu uspije, a kad baza ne radi
// zapiše grešku u dnevnik programa i vrati je pozivatelju.
func TestObjavljivacIzdanjaVracaGresku(t *testing.T) {
	k, _ := izdavackiKrug(t)
	rec := ledger.New(k.baza, "probni-cvor")
	objavi := objavljivacIzdanja(k.baza, rec, k.prognoze, nil, "Probni")

	ishod, err := k.osvjezivac.Osvjezi(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := k.osvjezivac.Zapisi(ishod); err != nil {
		t.Fatal(err)
	}
	if err := objavi(context.Background(), ishod); err != nil {
		t.Fatalf("uredna objava: %v", err)
	}

	if err := k.baza.Close(); err != nil {
		t.Fatal(err)
	}
	dnevnik := dnevnikTesta(t)
	if err := objavi(context.Background(), ishod); err == nil {
		t.Fatal("objava u zatvorenu bazu mora vratiti grešku")
	}
	if !strings.Contains(dnevnik.String(), "prognoza: slanje razmjenom:") {
		t.Errorf("dnevnik: %s", dnevnik)
	}
}

// Prepisivanje modela iz baze koja se ne da pročitati je greška.
func TestPrepisiModelIzZatvoreneBaze(t *testing.T) {
	iz, err := prognoza.Otvori(filepath.Join(t.TempDir(), "iz.db"))
	if err != nil {
		t.Fatal(err)
	}
	u, err := prognoza.Otvori(filepath.Join(t.TempDir(), "u.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	if err := prepisiModel(iz, u); err != nil {
		t.Fatalf("prazan model: %v", err)
	}
	if err := iz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := prepisiModel(iz, u); err == nil {
		t.Error("zatvorena baza mora javiti grešku")
	}
	if _, _, err := namjestiIProvjeri(iz, iz, &poslovi.Posao{}); err == nil {
		t.Error("priprema iz zatvorene baze mora javiti grešku")
	}
	// bez mape za privremenu bazu priprema, proba i primjena ne počinju
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "nema-takve-mape"))
	if _, _, err := namjestiIProvjeri(u, u, &poslovi.Posao{}); err == nil {
		t.Error("priprema bez privremene baze mora javiti grešku")
	}
	urednik := &urednikModela{pb: u, mreza: &probneUloge{izdaje: true}}
	if err := urednik.probajGlavni("donji-miholjac", &poslovi.Posao{}); err == nil {
		t.Error("proba bez privremene baze mora javiti grešku")
	}
	if err := urednik.primijeniGlavni("donji-miholjac", prognoza.PromjenaLetve{Razlog: "proba"}); err == nil {
		t.Error("primjena bez privremene baze mora javiti grešku")
	}
}
