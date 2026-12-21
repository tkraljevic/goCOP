package prognoza

import (
	"slices"
	"strings"
	"testing"
)

// Uloge iz zapisa idu kako model zapise primjenjuje: glavna letva čita ulaze i
// rezerve iz retka, odvojeni su računi oni koje model računa (s veličinom iz
// zapisa), dnevni blok glavnog cilja vrijedi i na zapisu metode lanac, a
// zapis koji model odbije ne daje ulogu. Letva s namještenim lancem u bazi
// zauzeta je i za odvojeni račun, a račun iz programa s krivo namještenim
// ulazom model ne računa, ali to nije odbijeni zapis.
func TestUlogeSaZapisima(t *testing.T) {
	bezDnevnePostave(t)
	tokoviProbe(t, Racun{"cilj", []string{"ulaz"}}, Racun{"nizvodna", []string{"cilj"}})
	postavi(t, &OdvojeniRacuni, []Racun{{"kod-namjesten", []string{"ulaz"}}, {"kod-nenamjesten", []string{"ulaz"}},
		{"kod-krivi", []string{"ulaz"}}})
	postavi(t, &Rezerve, map[string][][]string{"cilj": {{"rez-c"}}, "ulaz": {{"rez-u"}}})
	postavi(t, &DnevniCiljevi, []DnevniCilj{{Letva: "nizvodna", Ulazi: []string{"cilj"}}})
	postavi(t, &Velicine, map[string]string{"cilj": "vodostaj", "nizvodna": "vodostaj", "potok-dole": "protok"})
	baza := bazaModela(t)
	if _, err := baza.Exec(`INSERT INTO pojasi (letva, velicina, pojas_od, pojas_do, odsjecak, r, rasap, sati, nepovezan, inacica)
		VALUES ('kod-namjesten', 'vodostaj', -1000, 1000, 0, 0.9, 3, 100, 0, 0),
			('kod-krivi', 'vodostaj', -1000, 1000, 0, 0.9, 3, 100, 0, 0),
			('zauzeta', 'vodostaj', -1000, 1000, 0, 0.9, 3, 100, 0, 0);
		INSERT INTO ulazi (letva, velicina, pojas_od, redni, uzvodna, uz_velicina, pomak_h, nagib)
		VALUES ('kod-namjesten', 'vodostaj', -1000, 0, 'ulaz', 'vodostaj', 2, 1),
			('kod-krivi', 'vodostaj', -1000, 0, 'drugi', 'vodostaj', 2, 1),
			('zauzeta', 'vodostaj', -1000, 0, 'ulaz', 'vodostaj', 2, 1)`); err != nil {
		t.Fatal(err)
	}
	glavni := glavniZapis("cilj", "vodostaj", " drugi-ulaz")
	glavni.Racun.Rezerve = [][]string{{"rez-z"}}
	upisiZapis(t, baza, glavni)
	potok := zapisPotoka("potok-dole", "potok-vrh", 2)
	potok.Racun.Ulazi = append(potok.Racun.Ulazi, " treci")
	potok.Racun.Rezerve = [][]string{{"potok-rez"}}
	potok.Brojevi.Inacice = append(potok.Brojevi.Inacice, []Pojas{pojasPotoka("potok-dole", "potok-rez", 3)})
	upisiZapis(t, baza, potok)
	bezOblika := zapisPotoka("potok-bez", "potok-vrh", 2)
	bezOblika.Oblik = 0
	upisiZapis(t, baza, bezOblika)
	upisiZapis(t, baza, dnevniZapis(t, "rjecica", []string{"gornja"}, nil))
	upisiZapis(t, baza, ZapisLetve{Oblik: OblikModelaLetve, Letva: "bez-bloka", Metoda: MetodaDnevni, Velicina: "vodostaj"})
	upisiZapis(t, baza, zapisSDnevnim(t, "nizvodna", DnevniLetve{Ulazi: []string{"cilj", "pritoka"}}, "cilj"))
	upisiRedak(t, baza, "potok-pokvaren", "{")
	upisiZapis(t, baza, zapisPotoka("zauzeta", "potok-vrh", 2))

	uloge, odbijeni, err := UlogeSaZapisima(baza, OkvirModela{})
	if err != nil {
		t.Fatal(err)
	}
	zeli := map[string]string{
		"cilj": "lanac-cilj,lanac-ulaz,dnevni-ulaz", "drugi-ulaz": "lanac-ulaz", "ulaz": "odvojeni-ulaz",
		"nizvodna": "lanac-cilj,dnevni-cilj", "rez-z": "lanac-rezerva-ulaz(cilj)", "kod-namjesten": "odvojeni-cilj",
		"potok-rez": "lanac-rezerva-ulaz(potok-dole)", "potok-dole": "odvojeni-cilj", "potok-vrh": "odvojeni-ulaz",
		"rjecica": "dnevni-cilj", "gornja": "dnevni-ulaz", "pritoka": "dnevni-ulaz", "rez-u": "lanac-rezerva-ulaz(ulaz)",
		"treci": "odvojeni-ulaz",
	}
	for l, z := range zeli {
		if got := strings.Join(uloge[l].Uloge, ","); !strings.HasPrefix(got, z) {
			t.Errorf("%s: %q, želim %q", l, got, z)
		}
	}
	for _, l := range []string{"rez-c", "kod-nenamjesten", "potok-bez", "bez-bloka", "potok-pokvaren", "kod-krivi", "zauzeta"} {
		if u, ima := uloge[l]; ima {
			t.Errorf("%s ne smije imati ulogu: %v", l, u.Uloge)
		}
	}
	if u := uloge["cilj"]; !slices.Equal(u.Ulazi, []string{"drugi-ulaz"}) {
		t.Errorf("ulazi glavne letve iz retka: %v", u.Ulazi)
	}
	if u := uloge["potok-dole"]; u.Velicina != "vodostaj" || !slices.Equal(u.Ulazi, []string{"potok-vrh", "treci"}) {
		t.Errorf("odvojena letva iz zapisa: %+v", u)
	}
	if len(odbijeni) != 4 || odbijeni["potok-bez"] == nil || odbijeni["bez-bloka"] == nil || odbijeni["potok-pokvaren"] == nil ||
		odbijeni["zauzeta"] == nil {
		t.Errorf("odbijeni %v", odbijeni)
	}
	if strings.Join(Tokovi[0].Racuni[0].Ulazi, ",") != "ulaz" || len(Rezerve["cilj"]) != 1 || Rezerve["cilj"][0][0] != "rez-c" {
		t.Error("račun lanca u programu se promijenio")
	}
	// program bez rezervi
	postavi(t, &Rezerve, nil)
	if uloge, _, err := UlogeSaZapisima(baza, OkvirModela{}); err != nil || strings.Join(uloge["rez-z"].Uloge, ",") != "lanac-rezerva-ulaz(cilj)" {
		t.Errorf("bez rezervi u programu: %v, %v", uloge["rez-z"], err)
	}
}

// Baza koja se ne da pročitati vraća grešku, gdje god zapne.
func TestUlogeSaZapisimaGreske(t *testing.T) {
	zatvorena := bazaModela(t)
	_ = zatvorena.Close() // baza namjerno zatvorena
	if _, _, err := UlogeSaZapisima(zatvorena, OkvirModela{}); err == nil {
		t.Error("zatvorena baza prošla")
	}
	bezPojasa := bazaModela(t)
	if _, err := bezPojasa.Exec(`DROP TABLE pojasi`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := UlogeSaZapisima(bezPojasa, OkvirModela{}); err == nil {
		t.Error("baza bez pojasa prošla, glavne")
	}
	postavi(t, &OdvojeniRacuni, []Racun{{"kod", []string{"ulaz"}}})
	if _, _, err := UlogeSaZapisima(bezPojasa, OkvirModela{Glavne: map[string][][]Pojas{}}); err == nil {
		t.Error("baza bez pojasa prošla, odvojeni računi")
	}
}
