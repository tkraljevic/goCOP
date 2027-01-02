package novilanac

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"gocop/internal/odziv"
)

func izracunaj(t *testing.T, r *Racun, sat int64) (*Izdanje, map[string]odziv.Ishod) {
	t.Helper()
	iz, err := r.Izracunaj(context.Background(), sat, probnaKisa())
	if err != nil {
		t.Fatal(err)
	}
	if iz == nil {
		t.Fatal("izdanja nema, a parametri postoje")
	}
	po := map[string]odziv.Ishod{}
	for _, o := range iz.Ishodi {
		po[o.Letva] = o
	}
	return iz, po
}

func blizu(t *testing.T, sto string, imam, treba, dopusteno float64) {
	t.Helper()
	if math.IsNaN(imam) != math.IsNaN(treba) || math.Abs(imam-treba) > dopusteno {
		t.Errorf("%s je %.3f, a treba %.3f", sto, imam, treba)
	}
}

func TestIzdanjeIzBaza(t *testing.T) {
	r := Novi(mapaParametara(t), mirnaRijeka(), probnaArhiva(t))
	iz, po := izracunaj(t, r, satProbe)
	// Sutra padne 0,75·24 + 0,25·48 = 30 mm, pa Gornja poraste za 30 cm.
	blizu(t, "Gornja za 5 h", po["gornja"].Vrijednosti[5], 230, 1e-6)
	blizu(t, "Srednja za 5 h", po["srednja"].Vrijednosti[5], 330, 0.5)
	blizu(t, "Srednja u cm za 5 h", po["srednja"].Razine[5], 230, 0.5)
	if iz.Napomena != "" || iz.Sat != satProbe || iz.Trajanje <= 0 || iz.Parametri.Lanac.Inacica() != "izmišljeni lanac" {
		t.Errorf("izdanje: %+v", iz)
	}
}

func TestIzdanjeUzmaZadnjeDaneIzOcitanja(t *testing.T) {
	o := mirnaRijeka()
	for sat := range o.vodostaj["gornja"] {
		o.vodostaj["gornja"][sat] = 180
	}
	o.vodostaj["gornja"][satProbe+1] = 900 // poslije sata izdanja još se nije znalo
	r := Novi(mapaParametara(t), o, probnaArhiva(t))
	_, po := izracunaj(t, r, satProbe)
	blizu(t, "Gornja sada", po["gornja"].Vrijednosti[0], 180, 0)
	if h := o.od.Unix() / 3600; h != satProbe-svjeziSati-uvodSati {
		t.Errorf("očitanja su tražena od sata %d", h)
	}
}

func TestIzdanjeZamijeniLetvuKojaSuti(t *testing.T) {
	o := mirnaRijeka()
	for h := range int64(12) {
		delete(o.vodostaj["srednja"], satProbe-h)
	}
	_, po := izracunaj(t, Novi(mapaParametara(t), o, probnaArhiva(t)), satProbe)
	s := po["srednja"]
	if s.SutiSat != 12 || s.Zamjena != "nasuprotna" || s.PolaznaPogreska <= 0 {
		t.Errorf("šuti %d h, zamjena %q, pogreška %g", s.SutiSat, s.Zamjena, s.PolaznaPogreska)
	}
	blizu(t, "Srednja sada", s.Razine[0], 200, 1)
}

func TestIzdanjeBezTemperature(t *testing.T) {
	kisa := probnaKisa()
	kisa.Snijeg = func(int64, int64) (map[string]map[int64]float64, map[string]map[int64]float64, error) {
		return nil, nil, nil
	}
	r := Novi(mapaParametara(t), mirnaRijeka(), probnaArhiva(t))
	iz, err := r.Izracunaj(context.Background(), satProbe, kisa)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(iz.Napomena, "nema temperature za sliv X") {
		t.Errorf("napomena je %q", iz.Napomena)
	}
	blizu(t, "Gornja za 5 h", iz.Ishodi[0].Vrijednosti[5], 230, 1e-6)
}

// Parametri za drugu godinu daju izdanje, ali uz njega to piše.
func TestIzdanjeSParametrimaZaDruguGodinu(t *testing.T) {
	mapa := t.TempDir()
	lanac, zamjene := lanacProbe(), zamjeneProbe()
	lanac.UcenoDo, zamjene.UcenoDo = "2000-12-31", "ne zna se"
	zapisiParametre(t, mapa, "lanac", lanac)
	zapisiParametre(t, mapa, "zamjena", zamjene)
	iz, _ := izracunaj(t, Novi(mapa, mirnaRijeka(), probnaArhiva(t)), satProbe)
	if treba := `parametri nisu za ovu godinu: lanac je učen do 31. 12. 2000., zamjene do "ne zna se", a treba do 31. 12. 2001.`; iz.Napomena != treba {
		t.Errorf("napomena je %q, a treba %q", iz.Napomena, treba)
	}
}

func TestIzdanjeNeUspije(t *testing.T) {
	greska := errors.New("baza je zauzeta")
	arhiva := probnaArhiva(t)
	mapa := mapaParametara(t)
	if iz, err := Novi(t.TempDir(), mirnaRijeka(), arhiva).Izracunaj(context.Background(), satProbe, probnaKisa()); iz != nil || err != nil {
		t.Errorf("bez parametara: %v, %v", iz, err)
	}
	if _, err := Novi(mapa, &probnaOcitanja{greska: greska}, arhiva).Izracunaj(context.Background(), satProbe, probnaKisa()); !errors.Is(err, greska) {
		t.Errorf("greška očitanja: %v", err)
	}
	if _, err := Novi(mapa, mirnaRijeka(), arhiva).Izracunaj(context.Background(), satProbe, nil); err == nil {
		t.Error("bez kiše se ne smije računati")
	}
	prekinut, prekini := context.WithCancel(context.Background())
	prekini()
	if _, err := Novi(mapa, mirnaRijeka(), arhiva).Izracunaj(prekinut, satProbe, probnaKisa()); !errors.Is(err, context.Canceled) {
		t.Errorf("prekinut račun: %v", err)
	}
	uzKisu, prekini := context.WithCancel(context.Background())
	kisa := probnaKisa()
	satne := kisa.Satne
	kisa.Satne = func(od, do int64) (map[string]map[int64]float64, error) {
		prekini()
		return satne(od, do)
	}
	if _, err := Novi(mapa, mirnaRijeka(), arhiva).Izracunaj(uzKisu, satProbe, kisa); !errors.Is(err, context.Canceled) {
		t.Errorf("račun prekinut uz čitanje kiše: %v", err)
	}
	izvrsi(t, arhiva, `DROP TABLE spoj`)
	if _, err := Novi(mapa, mirnaRijeka(), arhiva).Izracunaj(context.Background(), satProbe, probnaKisa()); err == nil {
		t.Error("bez arhive se ne smije računati")
	}
}
