package prognoza

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// Letva s duljim dosegom lanca (DosegLanca) izdaje se do svojeg dosega;
// doseg kraći od zadanog ništa ne skraćuje.
func TestDosegLancaProduljujeSamoSvojuLetvu(t *testing.T) {
	postavi(t, &PoluvijekIspravka, 0)
	zadnji := time.Now().UTC().Truncate(time.Hour)
	for _, s := range []struct {
		doseg, ocekivano int64
	}{{0, 12}, {20, 20}, {6, 12}} {
		postavi(t, &DosegLanca, map[string]int{"donja": int(s.doseg)})
		o := probniOsvjezivac(t, probneOcitanja(t, 48, zadnji))
		ishod, err := o.Osvjezi(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var najdalje int64
		for _, i := range ishod.Izdane {
			if i.Letva == "donja" {
				najdalje = max(najdalje, i.Ciljni-ishod.Sada)
			}
		}
		if najdalje != s.ocekivano {
			t.Errorf("doseg %d: donja izdana do %d. sata, očekivano %d", s.doseg, najdalje, s.ocekivano)
		}
	}
}

// Vrh iz VrhoviSamoSKisom budućnost ne uzima iz modela bez kiše, nego drži
// zadnje mjerenje; isti vrh izvan tog popisa uzme i takav model.
func TestVrhSamoSKisomNeUzimaModelBezKise(t *testing.T) {
	zadnji := time.Now().UTC().Truncate(time.Hour)
	ocitanja := probneOcitanja(t, 120, zadnji)
	arhiva, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "arhiva.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { arhiva.Close() })
	cilj := DnevniCilj{Letva: "gornja"} // bez međuslivova: model bez kiše
	postavi(t, &DnevniCiljevi, []DnevniCilj{cilj})
	postavi(t, &VrhoviIzDnevnog, map[string]bool{"gornja": true})
	podmetniDnevne(t, map[string][]*DnevniModel{"gornja": {{Cilj: cilj}}})

	o := &Osvjezivac{Ocitanja: ocitanja, Arhiva: arhiva}
	sada := zadnji.Unix() / 3600
	od := zadnji.Add(-10 * 24 * time.Hour)
	vrh := Izvor{Letva: "gornja", Velicina: "vodostaj"}
	ima := func() bool {
		_, ima := o.vrhoviIzDnevnog(context.Background(), sada, od, map[Izvor]bool{vrh: true})[vrh]
		return ima
	}

	postavi(t, &VrhoviSamoSKisom, map[string]bool{})
	if !ima() {
		t.Fatal("vrh izvan popisa nije dobio budućnost ni iz modela bez kiše")
	}
	postavi(t, &VrhoviSamoSKisom, map[string]bool{"gornja": true})
	if ima() {
		t.Error("vrh samo s kišom dobio je budućnost iz modela bez kiše")
	}
}

// Popisi vrhova, ugađanja i dosega moraju se slagati: vrh samo s kišom je i
// vrh iz dnevnog modela i ima međuslivove, svaki vrh iz dnevnog modela ima
// dnevni cilj, a karika s ugađanjem ima lanac svuda gdje mu je težina veća od
// nule (zadano 96 sati, dalje samo uz DosegLanca).
func TestPopisiVrhovaIDosegaSeSlazu(t *testing.T) {
	ciljevi := map[string]DnevniCilj{}
	for _, c := range DnevniCiljevi {
		ciljevi[c.Letva] = c
	}
	for l := range VrhoviIzDnevnog {
		if _, ima := ciljevi[l]; !ima {
			t.Errorf("vrh %s nema dnevni cilj", l)
		}
	}
	for l := range VrhoviSamoSKisom {
		if !VrhoviIzDnevnog[l] {
			t.Errorf("vrh samo s kišom %s nije u VrhoviIzDnevnog", l)
		}
		if len(ciljevi[l].Slivovi) == 0 {
			t.Errorf("vrh samo s kišom %s nema međuslivova", l)
		}
	}
	const zadaniDoseg = 96 // Najdalje u cmd/gocop
	for l := range UgadjanjeCvorova {
		doseg := max(zadaniDoseg, DosegLanca[l])
		for h := doseg + 1; h <= DnevniDosezi*24; h++ {
			if w, _ := TezinaCvora(l, h); w > 0 {
				t.Errorf("%s ima težinu lanca %.2f u %d. satu, a lanac ide do %d.", l, w, h, doseg)
				break
			}
		}
	}
	// Letva ugađanja ima težinu lanca samo dokle se lanac izdaje: iza toga
	// prikaz ne bi imao što miješati.
	for _, l := range UgadjanjeLetve {
		doseg := max(zadaniDoseg, DosegLanca[l])
		for h := doseg + 1; h <= DnevniDosezi*24; h++ {
			if TezinaLanca(h) > 0 {
				t.Errorf("%s ima težinu lanca %.2f u %d. satu, a lanac ide do %d.", l, TezinaLanca(h), h, doseg)
				break
			}
		}
	}
}

// Napomena uz vrh koji prognozu uzima samo iz dnevnog modela s kišom kaže
// razlog: nema prognoze kiše, ili dnevni model nije računao ni bez nje.
func TestNapomenaVrhaKazeRazlog(t *testing.T) {
	sada := int64(500000)
	postavi(t, &DnevniCiljevi, nil)
	postavi(t, &VrhoviIzDnevnog, map[string]bool{"gornja": true})
	postavi(t, &VrhoviSamoSKisom, map[string]bool{"gornja": true})
	nizovi := nizoviDo(map[string]int64{"gornja": sada, "srednja": sada, "donja": sada})
	vrhovi := map[Izvor]bool{{Letva: "gornja", Velicina: "vodostaj"}: true}
	for _, s := range []struct {
		bezDnevne map[string]error
		opis      string
	}{
		{nil, OpisVrhaBezKise},
		{map[string]error{"gornja": errors.New("nema arhive")}, OpisVrhaBezDnevnog},
	} {
		opis := ""
		for _, u := range Upozori(&Ishod{Sada: sada, BezDnevne: s.bezDnevne}, lanacUpozorenja(), nizovi, vrhovi) {
			if u.Vrsta == VrstaVrh && u.Letva == "gornja" {
				opis = u.Opis
			}
		}
		if opis != s.opis {
			t.Errorf("bez dnevnog %v: napomena %q, želim %q", s.bezDnevne, opis, s.opis)
		}
	}
}

// Letva s duljim dosegom lanca (DosegLanca) dobiva u provjeri promašaje do
// kraja lanca, pa živa prognoza na prvom satu iza zadanog dosega ima isti
// ispravak i isti raspon kao na zadnjem satu prije njega. Prije se mjerilo
// samo do zadanog dosega: iza njega nije bilo pomaka, a raspon je naglo pao
// na raspon pojasa.
func TestPromasajIzaZadanogDosegaBezSkoka(t *testing.T) {
	bezIspravka(t)
	postavi(t, &DosegLanca, map[string]int{"donja": 18})
	var dnevnik bytes.Buffer
	o := opcijeStalne(&dnevnik) // zadani doseg 12 h
	baza := probnaBazaPrognoza(t)
	if _, err := ProvjeriUnatrag(stalnaArhiva(t, o.Od.Add(-12*time.Hour), o.Do.Add(19*time.Hour)), baza, o); err != nil {
		t.Fatal(err)
	}
	zapisani, err := Promasaji(baza)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []int{12, 13, 18} {
		if p, ima := zapisani[donjaVodostaj][d]; !ima || p.Pomak != stalnaGornja-stalnaDonja {
			t.Errorf("promašaj na %d h: %+v (ima %v), želim pomak %v", d, p, ima, stalnaGornja-stalnaDonja)
		}
	}
	if _, ima := zapisani[donjaVodostaj][19]; ima {
		t.Error("promašaj iza dosega lanca")
	}

	zadnji := time.Now().UTC().Truncate(time.Hour)
	osv := &Osvjezivac{Baza: baza, Ocitanja: stalnaOcitanja(t, 48, zadnji), Najdalje: 12, Model: ModelLanac}
	ishod, err := osv.Osvjezi(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	prije, iza, kraj := naDosegu(ishod, "donja", 12), naDosegu(ishod, "donja", 13), naDosegu(ishod, "donja", 18)
	if prije == nil || iza == nil || kraj == nil {
		t.Fatalf("12 h %+v, 13 h %+v, 18 h %+v", prije, iza, kraj)
	}
	if iza.Vrijednost != prije.Vrijednost || iza.Raspon() != prije.Raspon() || kraj.Vrijednost != stalnaDonja {
		t.Errorf("skok iza zadanog dosega: 12 h %v ± %v, 13 h %v ± %v, 18 h %v", prije.Vrijednost, prije.Raspon(),
			iza.Vrijednost, iza.Raspon(), kraj.Vrijednost)
	}
}
