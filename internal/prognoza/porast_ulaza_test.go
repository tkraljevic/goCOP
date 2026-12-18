package prognoza

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// nizoviZaPorast su dnevni nizovi cilja i jednog ulaza od dana −7 do 0:
// cilj raste 1 cm na dan, ulaz 2 cm.
func nizoviZaPorast() map[string]DnevniNiz {
	n := map[string]DnevniNiz{"donja": {}, "gornja": {}}
	for d := int64(-7); d <= 0; d++ {
		n["donja"][d] = 100 + float64(d)
		n["gornja"][d] = 200 + 2*float64(d)
	}
	return n
}

// Porast ulaza dodaje na kraj značajki porast svake letve od sedmog do trećeg
// dana unatrag i razinu ulaza; dan bez sedmog dana unatrag nema značajki.
func TestZnacajkePorastaUlaza(t *testing.T) {
	c := DnevniCilj{Letva: "donja", Ulazi: []string{"gornja"}}
	nizovi := nizoviZaPorast()
	bez, ok := DnevneZnacajke(c, nizovi, 0)
	if !ok || c.danaUnatrag() != 4 {
		t.Fatalf("bez porasta: %v, %v, %d dana", bez, ok, c.danaUnatrag())
	}
	c.PorastUlaza = true
	sa, ok := DnevneZnacajke(c, nizovi, 0)
	if want := append(slices.Clone(bez), 4, 8, 200); !ok || !reflect.DeepEqual(sa, want) || c.danaUnatrag() != 8 {
		t.Errorf("s porastom %v (%v, %d dana), želim %v", sa, ok, c.danaUnatrag(), want)
	}
	delete(nizovi["gornja"], -7)
	if _, ok := DnevneZnacajke(c, nizovi, 0); ok {
		t.Error("bez sedmog dana unatrag porast se ne da izračunati")
	}
	if b, err := json.Marshal(DnevniCilj{Letva: "donja"}); err != nil || bytes.Contains(b, []byte("Porast")) {
		t.Errorf("cilj bez porasta zapisuje se kao i prije: %s, %v", b, err)
	}
}

// Glavnom cilju s porastom odmah slijedi isti cilj bez njega, pa letvi kojoj
// fali dan od prije tjedan dana prognoza ide kao dosad, s istim ulazima i s
// uzvodnim ispravkom.
func TestInaciceSPorastomUlaza(t *testing.T) {
	postavi(t, &DnevneRezerve, map[string][][]string{"donja": {{"rezerva"}}})
	postavi(t, &DnevniCiljevi, []DnevniCilj{{Letva: "donja", Ulazi: []string{"gornja"}, Slivovi: []string{"B"}}})
	c := DnevniCilj{Letva: "donja", Ulazi: []string{"gornja"}, Slivovi: []string{"B"}, PorastUlaza: true}
	in := c.Inacice()
	if len(in) != 6 || !in[0].PorastUlaza || in[1].PorastUlaza || !slices.Equal(in[1].Ulazi, c.Ulazi) ||
		!slices.Equal(in[1].Slivovi, c.Slivovi) || jeRezerva(in[1]) || !slices.Equal(in[2].Ulazi, []string{"rezerva"}) {
		t.Errorf("inačice s porastom: %+v", in)
	}
	// bez oborine porast ostaje, a za njim ide isti bez porasta
	if !in[3].PorastUlaza || len(in[3].Slivovi) > 0 || in[4].PorastUlaza || len(in[4].Slivovi) > 0 ||
		!slices.Equal(in[4].Ulazi, c.Ulazi) || in[5].PorastUlaza || !slices.Equal(in[5].Ulazi, []string{"rezerva"}) {
		t.Errorf("inačice bez oborine: %+v", in[3:])
	}
	c.PorastUlaza = false
	if len(c.Inacice()) != 4 {
		t.Errorf("bez porasta inačice ostaju kakve su bile: %+v", c.Inacice())
	}
	if got := opisZamjene(DnevniCilj{Letva: "donja", Ulazi: []string{"gornja"}, Slivovi: []string{"B"}, PorastUlaza: true}, in[1]); !strings.Contains(got, "bez porasta uzvodnih letvi") {
		t.Errorf("opis zamjene bez porasta: %q", got)
	}
	if got := opisZamjene(in[0], in[2]); got != "dnevni model: rezerva umjesto gornja s oborinom" {
		t.Errorf("opis rezerve: %q", got)
	}
	if got := opisZamjene(in[0], in[3]); got != "dnevni model: gornja bez oborine umjesto gornja s oborinom" {
		t.Errorf("opis inačice bez oborine: %q", got)
	}
	if got := opisZamjene(in[0], in[4]); got != "dnevni model: gornja bez oborine i bez porasta uzvodnih letvi umjesto gornja s oborinom" {
		t.Errorf("opis inačice bez oborine i bez porasta: %q", got)
	}
	if got := opisZamjene(in[0], in[5]); got != "dnevni model: rezerva bez oborine umjesto gornja s oborinom" {
		t.Errorf("opis rezerve bez oborine: %q", got)
	}
}

// Kad se kiša ne da pročitati, dnevni model s kvačicom računa bez oborine,
// ali s porastom uzvodnih letvi. Bez porasta računa tek kad ulazu fali dan
// od prije tjedan dana, i izbor to kaže.
func TestPorastUlazaBezKise(t *testing.T) {
	zadnji := time.Date(2026, 10, 2, 5, 0, 0, 0, time.UTC)
	sada := zadnji.Unix() / 3600
	c := DnevniCilj{Letva: "cilj-a", Ulazi: []string{"ulaz"}, Slivovi: []string{"X"}, PorastUlaza: true}
	var modeli []*DnevniModel
	for _, in := range c.Inacice() {
		modeli = append(modeli, &DnevniModel{Cilj: in})
	}
	// pet dana mjerenja: ulazu fali dan od prije tjedan dana
	o := dnevneProbe(t, zadnji, []DnevniCilj{c}, map[string][]*DnevniModel{"cilj-a": modeli},
		map[string]int{"cilj-a": 150, "ulaz": 100})
	o.Oborine = kisomjerSvakiSat()
	o.Oborine.Satne = func(od, do int64) (map[string]map[int64]float64, error) {
		return nil, errors.New("baza oborina zaključana")
	}
	_, _, _, izbor, _, _, _ := o.dnevno(context.Background(), sada, zadnji.Add(-Unatrag))
	want := "dnevni model: ulaz bez oborine i bez porasta uzvodnih letvi umjesto ulaz s oborinom"
	if iz := izbor["dnevni:cilj-a"]; iz.Inacica != 3 || iz.Opis != want {
		t.Errorf("bez kiše i bez starijih mjerenja: %+v, želim 3 i %q", iz, want)
	}

	for _, l := range []string{"cilj-a", "ulaz"} {
		dodajSatnaOcitanja(t, o.Ocitanja, l, zadnji.Add(-240*time.Hour), zadnji.Add(-121*time.Hour), func(int) int { return 100 })
	}
	dnevne, _, _, izbor, _, _, _ := o.dnevno(context.Background(), sada, zadnji.Add(-Unatrag))
	want = "dnevni model: ulaz bez oborine umjesto ulaz s oborinom"
	if iz := izbor["dnevni:cilj-a"]; iz.Inacica != 2 || iz.Opis != want || !modeli[iz.Inacica].Cilj.PorastUlaza {
		t.Errorf("bez kiše s deset dana mjerenja: %+v, želim 2 i %q", iz, want)
	}
	if len(dnevne) != DnevniDosezi+1 || dnevne[1].Model != ModelDnevni {
		t.Errorf("dnevne bez kiše: %+v", dnevne)
	}
}

// Uživo model s porastom čita osam dana unatrag; kad ulazu fali dan od prije
// tjedan dana, greška imenuje tu letvu.
func TestPrognozaUzivoSPorastomUlaza(t *testing.T) {
	sada := int64(500000)
	m := &DnevniModel{Cilj: DnevniCilj{Letva: "donja", Ulazi: []string{"gornja"}, PorastUlaza: true}}
	satni := map[string]Niz{"donja": nizSRupama(sada-200, sada), "gornja": nizSRupama(sada-200, sada)}
	if d, err := PrognozirajDnevno(m, satni, nil, sada); err != nil || len(d) != DnevniDosezi+1 {
		t.Fatalf("s osam dana mjerenja: %v, %d dana", err, len(d))
	}
	satni["gornja"] = nizSRupama(sada-200, sada, [2]int64{sada - 7*24 - 20, sada - 7*24})
	_, err := PrognozirajDnevno(m, satni, nil, sada)
	var nd *NepotpuniDani
	if !errors.As(err, &nd) || !reflect.DeepEqual(nd.Fali, []string{"gornja"}) {
		t.Errorf("rupa prije tjedan dana: %v", err)
	}
	m.Cilj.PorastUlaza = false
	if _, err := PrognozirajDnevno(m, satni, nil, sada); err != nil {
		t.Errorf("bez porasta stara rupa ne smeta: %v", err)
	}
}

// Kvačica porasta u dnevnom bloku vrijedi samo letvi koja je ima, ne mijenja
// ulaze, pa uzvodni ispravak ostaje, a naučeni modeli se bacaju.
func TestPorastUlazaIzZapisa(t *testing.T) {
	bezDnevnePostave(t)
	postavi(t, &DnevniCiljevi, []DnevniCilj{{Letva: "gornja", Slivovi: []string{"A"}}, {Letva: "donja", Ulazi: []string{"gornja"}, Slivovi: []string{"B"}}})
	if b, err := json.Marshal(DnevniLetve{Ulazi: []string{"gornja"}}); err != nil || bytes.Contains(b, []byte("porast")) {
		t.Errorf("blok bez kvačice zapisuje se kao i prije: %s, %v", b, err)
	}
	baza := otvoriProbnu(t, "p.db")
	upisiZapis(t, baza, zapisSDnevnim(t, "donja", DnevniLetve{Ulazi: []string{"gornja"}, Slivovi: []string{"B"}, PorastUlaza: true}))
	dnevniModeli.Lock()
	dnevniModeli.dan = "2026-12-11"
	dnevniModeli.Unlock()
	if _, err := UcitajDnevneIzZapisa(baza); err != nil {
		t.Fatal(err)
	}
	dnevniModeli.Lock()
	bacen := dnevniModeli.dan == ""
	dnevniModeli.Unlock()
	donja, _ := sadasnjiDnevniCilj("donja")
	gornja, _ := sadasnjiDnevniCilj("gornja")
	if !donja.PorastUlaza || gornja.PorastUlaza || DnevniRacunIzZapisa("donja") || !slices.Equal(donja.Ulazi, []string{"gornja"}) || !bacen {
		t.Errorf("porast iz zapisa: donja %+v, gornja %+v, iz zapisa %v, modeli bačeni %v", donja, gornja, DnevniRacunIzZapisa("donja"), bacen)
	}
}

// Proba na valovima bira najviše vrhove razmaknute barem 30 dana, mjeri
// grešku vrha iz izdanja prije njega i broji lažne poraste.
func TestMjereProbeValova(t *testing.T) {
	cilj := DnevniNiz{}
	for d := int64(0); d < 200; d++ {
		cilj[d] = 10
	}
	// vrh 60 je unutar deset dana od višeg 50, a vrh 75 unutar 30 dana od njega
	cilj[50], cilj[60], cilj[75], cilj[120] = 90, 70, 85, 80
	valovi := najveciValovi(cilj, 0, 200, 2)
	if !reflect.DeepEqual(valovi, []val{{50, 90}, {120, 80}}) {
		t.Fatalf("valovi %v", valovi)
	}
	pr := prognozeDana{}
	for t := int64(40); t < 50; t++ {
		var r [DnevniDosezi + 1]float64
		for k := 1; k <= DnevniDosezi; k++ {
			r[k] = cilj[t+int64(k)] - 10 // svaki dan 10 cm ispod
		}
		pr[t] = r
	}
	if g := greskaVrha(pr, valovi); math.Abs(g-10) > 1e-9 {
		t.Errorf("greška vrha %.2f, želim 10", g)
	}
	pr[100] = [DnevniDosezi + 1]float64{0, 60, 60, 60, 60, 60, 60} // najavio 50 cm, a voda stoji
	svi, lazni := greskaSvihDana(pr, cilj, 40)
	if lazni != 1 || svi <= 10 {
		t.Errorf("svi dani %.2f, lažnih %d", svi, lazni)
	}
	if pragPorasta("aljmas") != 40 || pragPorasta("osijek") != 30 {
		t.Error("prag lažnog porasta")
	}
	if !visiPrije(val{10, 50}, val{20, 50}) || visiPrije(val{20, 50}, val{10, 50}) || !visiPrije(val{20, 60}, val{10, 50}) {
		t.Error("od jednako visokih vrhova prvi je raniji")
	}
}

// Proba dnevnog bloka s kvačicom porasta mjeri i velike valove: sadašnji
// model i nacrt na istim izdanjima, od deset godina prije kraja arhive.
func TestProbaDnevnogBlokaNaValovima(t *testing.T) {
	bezDnevnePostave(t)
	postavi(t, &DnevniCiljevi, []DnevniCilj{{Letva: "donja", Ulazi: []string{"gornja"}, Slivovi: []string{"B"}}})
	arhiva, _ := arhivaUDatoteci(t)
	upisiDnevne(t, arhiva, "gornja", "vodostaj", 7000, valIzmisljeni)
	upisiDnevne(t, arhiva, "donja", "vodostaj", 7000, func(d int64) float64 { return valIzmisljeni(d-2) + 20 })
	upisiDnevne(t, arhiva, "tocka-b", "oborina", 7000, kisaIzmisljena)
	baza := otvoriProbnu(t, "p.db")
	nacrt := NacrtDnevnog{Letva: "donja", Blok: DnevniLetve{Ulazi: []string{"gornja"}, Slivovi: []string{"B"}, PorastUlaza: true}}
	if err := SpremiDnevniNacrt(baza, nacrt); err != nil {
		t.Fatal(err)
	}
	n, err := ProbajDnevniGlavni(arhiva, baza, tockeB, "donja", "08:00")
	if err != nil {
		t.Fatal(err)
	}
	v := n.Proba.Valovi
	if v == nil || v.Valova == 0 || v.Od == "" || v.Prag != 30 || math.IsNaN(v.Vrh[0]+v.Vrh[1]+v.Svi[0]+v.Svi[1]) || v.Svi[0] == 0 {
		t.Fatalf("proba na valovima: %+v", v)
	}
	if nacrti, err := DnevniNacrti(baza); err != nil || nacrti["donja"].Proba.Valovi == nil || !nacrti["donja"].Blok.PorastUlaza {
		t.Errorf("proba na valovima i kvačica ostaju u nacrtu: %+v, %v", nacrti["donja"], err)
	}
	// kratka arhiva valove ne mjeri, a proba po danu svejedno vrijedi
	kratka := arhivaDnevnogGlavnog(t)
	if p := probaValova(kratka, tockeB, DnevniCilj{Letva: "donja", Ulazi: []string{"gornja"}}, DnevniCilj{Letva: "donja", Ulazi: []string{"gornja"}, PorastUlaza: true}); p != nil {
		t.Errorf("arhiva od 4.500 dana nema deset godina za učenje: %+v", p)
	}
	sada := DnevniCilj{Letva: "donja", Ulazi: []string{"gornja"}}
	if a, b, err := nizoviProbe(kratka, tockeB, sada, DnevniCilj{Letva: "donja"}); err != nil || len(a) != 2 || len(b) != 1 {
		t.Errorf("nacrt s drugim ulazima čita svoje nizove: %d, %d, %v", len(a), len(b), err)
	}
}

// Ispravak po uzvodnim letvama proba dodaje samo letvi koja ga ima, i samo
// dok su joj ulazi i slivovi iz programa; nepročitana arhiva ostaje bez niza.
func TestProbaValovaUzvodniIspravak(t *testing.T) {
	postavi(t, &DnevniCiljevi, []DnevniCilj{{Letva: "batina", Ulazi: []string{"mohacs"}, Slivovi: []string{"B"}}})
	if !uzvodniVrijedi(DnevniCilj{Letva: "batina", Ulazi: []string{"mohacs"}, Slivovi: []string{"B"}, PorastUlaza: true}) ||
		uzvodniVrijedi(DnevniCilj{Letva: "batina", Ulazi: []string{"dalj"}, Slivovi: []string{"B"}}) || uzvodniVrijedi(DnevniCilj{Letva: "donja"}) {
		t.Error("ispravak vrijedi samo letvi koja ga ima, uz ulaze iz programa")
	}
	arhiva, _ := arhivaUDatoteci(t)
	for h := int64(0); h < 30; h++ {
		if _, err := arhiva.Exec(`INSERT INTO spoj VALUES ('wildungsmauer', 'vodostaj', 'satni', ?, ?)`, h*3600, valIzmisljeni(h)); err != nil {
			t.Fatal(err)
		}
	}
	if satni := uzvodniIzArhive(arhiva, "batina"); len(satni) != len(UzvodneLetve) || len(satni["wildungsmauer"].Sati) != 30 {
		t.Errorf("uzvodni nizovi za Batinu: %v", satni)
	}
	if uzvodniIzArhive(arhiva, "donja") != nil {
		t.Error("letva bez ispravka ne čita uzvodne letve")
	}
	zatvorena, _ := arhivaUDatoteci(t)
	zatvorena.Close()
	if satni := uzvodniIzArhive(zatvorena, "batina"); len(satni) != 0 {
		t.Errorf("iz nepročitane arhive nema nizova: %v", satni)
	}
	if probaValova(zatvorena, nil, DnevniCilj{Letva: "batina"}, DnevniCilj{Letva: "batina"}) != nil {
		t.Error("nepročitana arhiva nema probe na valovima")
	}
}

// Usporedba gleda samo dane koje imaju oba modela; model koji se ne da
// naučiti ili razdoblje bez valova javljaju grešku.
func TestMjerenjeValovaBezValova(t *testing.T) {
	a, b := prognozeDana{1: {}, 2: {}}, prognozeDana{2: {}, 3: {}}
	if a, b = istaIzdanja(a, b); len(a) != 1 || len(b) != 1 || a[2] != b[2] {
		t.Errorf("ista izdanja: %v, %v", a, b)
	}
	nizovi := map[string]DnevniNiz{"donja": {}, "gornja": {}}
	for d := int64(0); d < 4500; d++ {
		nizovi["donja"][d], nizovi["gornja"][d] = valIzmisljeni(d-2)+20, valIzmisljeni(d)
	}
	c := DnevniCilj{Letva: "donja", Ulazi: []string{"gornja"}}
	if _, err := mjeriValove(nizovi, nizovi, c, c, nil, 4000, 4000); err == nil {
		t.Error("razdoblje bez dana nema valova")
	}
	if _, err := mjeriValove(nizovi, nizovi, c, DnevniCilj{Letva: "donja", Ulazi: []string{"nema"}}, nil, 4000, 4500); err == nil {
		t.Error("nacrt koji se ne da naučiti nema usporedbe")
	}
	if _, err := mjeriValove(map[string]DnevniNiz{}, nizovi, c, c, nil, 4000, 4500); err == nil {
		t.Error("sadašnji model bez niza nema usporedbe")
	}
	delete(nizovi["gornja"], 4100) // tri dana bez značajki
	p, err := mjeriValove(nizovi, nizovi, c, c, nil, 4000, 4500)
	if err != nil || p.Valova == 0 || p.Vrh[0] != p.Vrh[1] || p.Lazni[0] != p.Lazni[1] {
		t.Errorf("isti model dvaput: %+v, %v", p, err)
	}
	// letva s ispravkom bez mjerenja uzvodnih letvi izdaje isto kao bez njega
	nb := map[string]DnevniNiz{"batina": nizovi["donja"], "gornja": nizovi["gornja"]}
	m, err := NamjestiDnevni(nb, DnevniCilj{Letva: "batina", Ulazi: []string{"gornja"}}, 4000)
	if err != nil {
		t.Fatal(err)
	}
	bez, _ := izdanjeDana(m, nb, nil, false, 4200)
	if sa, ok := izdanjeDana(m, nb, map[string]Niz{}, true, 4200); !ok || sa != bez {
		t.Errorf("bez uzvodnih mjerenja: %v, a bez ispravka %v", sa, bez)
	}
}
