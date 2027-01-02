package zamjena

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
)

func sPadom() *Parametri {
	p := probni()
	p.Nizovi = append(p.Nizovi, Niz{Ime: "dotok"})
	p.Letve[0].Zamjene = append(p.Letve[0].Zamjene, Zamjena{Naziv: "dotok i donja", Pad: probniPad(), Pogreska: jednaka(1)})
	return p
}

func TestUcitaj(t *testing.T) {
	b, err := json.Marshal(sPadom())
	if err != nil {
		t.Fatal(err)
	}
	a, err := Ucitaj(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if a.Inacica() != "proba" || a.UcenoDo() != sPadom().UcenoDo || !slices.Equal(a.Letve(), []string{"srednja"}) || !slices.Contains(a.Nizovi(), "dotok") {
		t.Errorf("inačica %q, učeno do %q, letve %v, nizovi %v", a.Inacica(), a.UcenoDo(), a.Letve(), a.Nizovi())
	}
	for sadrzaj, poruka := range map[string]string{`{"oblik":1,"boja":2}`: "boja", `{"oblik":7}`: "oblik datoteke je 7"} {
		if _, err := Ucitaj(strings.NewReader(sadrzaj)); err == nil || !strings.Contains(err.Error(), poruka) {
			t.Errorf("greška je %v, a treba spomenuti %q", err, poruka)
		}
	}
}

func TestProvjeraParametara(t *testing.T) {
	letva := func(p *Parametri) *Letva { return &p.Letve[0] }
	kriv := func(p *Parametri) *Krivulja { return p.Letve[0].Zamjene[1].Krivulja }
	pad := func(p *Parametri) *Pad { return p.Letve[0].Zamjene[3].Pad }
	nijeBroj := math.NaN()
	for ime, x := range map[string]struct {
		kvari  func(*Parametri)
		poruka string
	}{
		"oblik":                 {func(p *Parametri) { p.Oblik = 2 }, "oblik datoteke"},
		"inačica":               {func(p *Parametri) { p.Inacica = "" }, "inačice"},
		"premošćivanje":         {func(p *Parametri) { p.PremostiSat = 0 }, "premošćivanje"},
		"prigušenje":            {func(p *Parametri) { p.Prigusenje = 1 }, "prigušenje"},
		"bez letava":            {func(p *Parametri) { p.Letve = nil }, "nijedne letve"},
		"dan":                   {func(p *Parametri) { p.PuniOd = "1. 1." }, "nije ispravan"},
		"trajanja ne rastu":     {func(p *Parametri) { p.TrajanjaSat = []int{1, 1, 2} }, "trajanja"},
		"niz dvaput":            {func(p *Parametri) { p.Nizovi[1].Ime = "srednja" }, "dvaput"},
		"kašnjenje niza":        {func(p *Parametri) { p.Nizovi[1].KasniSat = -1 }, "neispravan pomak, kašnjenje"},
		"pomak niza":            {func(p *Parametri) { p.Nizovi[1].PomakSat = -1 }, "neispravan pomak"},
		"pomaknuta letva":       {func(p *Parametri) { p.Nizovi[0].PomakSat = 1 }, "ne smije biti pomaknut"},
		"najniža razina":        {func(p *Parametri) { p.Nizovi[1].NajnizaRazina = &nijeBroj }, "najnižu razinu"},
		"letva dvaput":          {func(p *Parametri) { p.Letve = append(p.Letve, p.Letve[0]) }, "dvaput"},
		"nepoznata letva":       {func(p *Parametri) { letva(p).Letva = "druga" }, "nije među nizovima"},
		"bez zamjena":           {func(p *Parametri) { letva(p).Zamjene = nil }, "nijedne zamjene"},
		"zadržano":              {func(p *Parametri) { letva(p).Zadrzano = jednaka(0) }, "zadržano"},
		"naziv":                 {func(p *Parametri) { letva(p).Zamjene[0].Naziv = Izmjereno }, "naziv"},
		"ni krivulja ni pad":    {func(p *Parametri) { letva(p).Zamjene[0].Krivulja = nil }, "ili krivulju ili pad"},
		"pogreška po trajanju":  {func(p *Parametri) { letva(p).Zamjene[0].Pogreska = []float64{1, 2} }, "treba 3 pogrešaka"},
		"čita samu sebe":        {func(p *Parametri) { kriv(p).Nizovi[0] = "srednja" }, "ne može čitati"},
		"čita nepoznati niz":    {func(p *Parametri) { pad(p).Protok = "drugi" }, "ne može čitati"},
		"kašnjenja krivulje":    {func(p *Parametri) { kriv(p).KasnjenjaSat = []int{-1} }, "kašnjenja"},
		"koeficijenti krivulje": {func(p *Parametri) { kriv(p).Koeficijenti = []float64{1} }, "koeficijenata"},
		"odstupanje nula":       {func(p *Parametri) { kriv(p).Odstupanja[0] = 0 }, "neispravan broj"},
		"pad nije broj":         {func(p *Parametri) { pad(p).Dno = nijeBroj }, "neispravan broj"},
		"pad bez dubine":        {func(p *Parametri) { pad(p).NajmanjaDubina = 0 }, "veći od nule"},
		"putovanje vode":        {func(p *Parametri) { pad(p).PutRazine[0].Sati = -1 }, "putovanje"},
		"razine ispravka":       {func(p *Parametri) { pad(p).Razine = []float64{200, 0} }, "ispravak"},
		"redci ispravka":        {func(p *Parametri) { pad(p).Ispravak = pad(p).Ispravak[1:] }, "redaka"},
		"stupci ispravka":       {func(p *Parametri) { pad(p).Ispravak[2] = []float64{1} }, "3. redak"},
	} {
		t.Run(ime, func(t *testing.T) {
			p := sPadom()
			x.kvari(p)
			if _, err := pripremi(p); err == nil || !strings.Contains(err.Error(), x.poruka) {
				t.Fatalf("greška je %v, a treba spomenuti %q", err, x.poruka)
			}
		})
	}
	if _, err := pripremi(sPadom()); err != nil {
		t.Fatal(err)
	}
}
