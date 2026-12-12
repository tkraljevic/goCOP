package prognoza

import (
	"context"
	"database/sql"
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
	for l := range DosegLanca {
		if _, ima := UgadjanjeCvorova[l]; !ima {
			t.Errorf("%s ima dulji doseg lanca, a nije karika s ugađanjem", l)
		}
	}
}
