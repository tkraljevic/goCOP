package web

import (
	"context"
	"html"
	"net/http"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Potvrda smije promijeniti samo polja koja je pregled pokazao kao
// promijenjena, a ostala polja zapisa ostavlja netaknutima.
func TestPotvrdaIspravkaSamoPromijenjenaPolja(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	ctx := context.Background()
	kad := time.Date(2014, 3, 2, 7, 0, 0, 0, models.Zagreb)
	temp, protok, kisa := 12.5, 0.04, 3.2
	rd := p.upisi(t, "dežurni", kad, -18, func(r *models.Reading) {
		r.TempC, r.FlowM3s, r.RainMm = &temp, &protok, &kisa
		r.Observer, r.Note = "Ana Anić", "stara napomena"
	})

	put := "/readings/station/" + p.letva.ID.String()
	csv := strings.Join(stupciOcitanja, ";") + "\n" +
		rd.ID.String() + ";2014-03-02 07:00;-118;;12,5;0,04;Ana Anić;stara napomena;;;dežurni;3,2;;;;\n"
	w := p.datoteka(t, "dežurni", put+"/ocitanja/uvoz", "ispravak.csv", csv, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("pregled: %d", w.Code)
	}
	akcija, polja := poslaniObrazac(t, w.Body.String())
	if got := polja.Get("polja"); got != "vodostaj" {
		t.Fatalf("pregled šalje polja=%q, želim samo vodostaj", got)
	}
	if polja.Get("stanje") == "" {
		t.Fatal("pregled ne šalje stanje očitanja")
	}
	// U poslanom obrascu druga polja imaju drukčije vrijednosti: potvrda ih
	// ne smije dirati jer nisu u popisu promijenjenih polja.
	polja.Set("napomena", "podmetnuto")
	polja.Set("ocitao", "Netko Drugi")
	polja.Set("temperatura", "9,9")
	polja.Set("protok", "99")
	polja.Set("oborina", "50")

	_, poruka := porukaPreusmjerenja(t, p.obrazac("dežurni", akcija, polja), "success")
	if !strings.Contains(poruka, "Ispravljeno 1 očitanje") {
		t.Fatalf("potvrda: %q", poruka)
	}
	nakon, err := p.ocitanja.Get(ctx, rd.ID)
	if err != nil || nakon == nil {
		t.Fatalf("čitanje: %v", err)
	}
	if nakon.LevelCm == nil || *nakon.LevelCm != -118 {
		t.Errorf("vodostaj = %v, želim -118", nakon.LevelCm)
	}
	if nakon.Note != "stara napomena" || nakon.Observer != "Ana Anić" {
		t.Errorf("nepromijenjena tekstualna polja dirana: %q / %q", nakon.Note, nakon.Observer)
	}
	if nakon.TempC == nil || *nakon.TempC != 12.5 || nakon.FlowM3s == nil || *nakon.FlowM3s != 0.04 || nakon.RainMm == nil || *nakon.RainMm != 3.2 {
		t.Errorf("nepromijenjene decimale dirane: %v %v %v", nakon.TempC, nakon.FlowM3s, nakon.RainMm)
	}
}

// Ako se očitanje promijenilo između pregleda i potvrde, taj se redak
// preskače uz poruku koliko ih je preskočeno, koja vremena i uputu za
// ponovni pregled; ostali redci se spreme.
func TestPotvrdaIspravkaPreskacePromijenjeniRedak(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	ctx := context.Background()
	kad := time.Date(2014, 3, 2, 7, 0, 0, 0, models.Zagreb)
	prvo := p.upisi(t, "dežurni", kad, -18, func(r *models.Reading) { r.Note = "izvorno" })
	drugo := p.upisi(t, "dežurni", kad.Add(time.Hour), -19, nil)
	trece := p.upisi(t, "dežurni", kad.Add(2*time.Hour), -20, func(r *models.Reading) { r.Note = "ostaje" })

	put := "/readings/station/" + p.letva.ID.String()
	csv := "id;vrijeme;vodostaj_cm;nizvodni_cm;ocitao;napomena;obrisi\n" +
		prvo.ID.String() + ";2014-03-02 07:00;-118;;;izvorno;\n" +
		drugo.ID.String() + ";2014-03-02 08:00;-119;;;;\n" +
		trece.ID.String() + ";2014-03-02 09:00;-20;;;ostaje;da\n"
	w := p.datoteka(t, "vodočuvar", put+"/ocitanja/uvoz", "ispravak.csv", csv, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("pregled: %d", w.Code)
	}
	akcija, polja := poslaniObrazac(t, w.Body.String())

	// Između pregleda i potvrde netko ispravi prvo i treće očitanje u programu.
	prvoIzm := prvo
	prvoIzm.Note = "ispravio kolega"
	if err := p.ocitanja.Update(ctx, &prvoIzm); err != nil {
		t.Fatal(err)
	}
	treceIzm := trece
	treceIzm.Note = "ne briši"
	if err := p.ocitanja.Update(ctx, &treceIzm); err != nil {
		t.Fatal(err)
	}

	_, poruka := porukaPreusmjerenja(t, p.obrazac("vodočuvar", akcija, polja), "success")
	for _, want := range []string{"Ispravljeno 1 očitanje", "2 retka", "2.3.2014. 07:00", "2.3.2014. 09:00", "ponovno ih pregledaj"} {
		if !strings.Contains(poruka, want) {
			t.Errorf("poruka %q nema %q", poruka, want)
		}
	}
	nakonPrvog, err := p.ocitanja.Get(ctx, prvo.ID)
	if err != nil || nakonPrvog == nil || *nakonPrvog.LevelCm != -18 || nakonPrvog.Note != "ispravio kolega" {
		t.Errorf("prvo očitanje nije preskočeno: %+v (%v)", nakonPrvog, err)
	}
	nakonDrugog, err := p.ocitanja.Get(ctx, drugo.ID)
	if err != nil || nakonDrugog == nil || *nakonDrugog.LevelCm != -119 {
		t.Errorf("drugo očitanje nije spremljeno: %+v (%v)", nakonDrugog, err)
	}
	nakonTreceg, err := p.ocitanja.Get(ctx, trece.ID)
	if err != nil || nakonTreceg == nil || nakonTreceg.Note != "ne briši" {
		t.Errorf("treće očitanje obrisano iako se promijenilo: %+v (%v)", nakonTreceg, err)
	}

	// Kad je jedini redak promijenjen između pregleda i potvrde, ništa se ne
	// sprema, a osoba dobije poruku s vremenom i uputom.
	csv1 := "id;vrijeme;vodostaj_cm;nizvodni_cm;ocitao;napomena;obrisi\n" +
		drugo.ID.String() + ";2014-03-02 08:00;-125;;;;\n"
	w1 := p.datoteka(t, "dežurni", put+"/ocitanja/uvoz", "jedan.csv", csv1, nil)
	akcija1, polja1 := poslaniObrazac(t, w1.Body.String())
	drugoIzm := *nakonDrugog
	drugoIzm.Note = "druga izmjena"
	if err := p.ocitanja.Update(ctx, &drugoIzm); err != nil {
		t.Fatal(err)
	}
	_, greska := porukaPreusmjerenja(t, p.obrazac("dežurni", akcija1, polja1), "error")
	for _, want := range []string{"Nijedan redak nije promijenjen", "1 redak", "2.3.2014. 08:00", "ponovno ga pregledaj"} {
		if !strings.Contains(greska, want) {
			t.Errorf("greška %q nema %q", greska, want)
		}
	}
}

// Pregled pokazuje staru i novu vrijednost svakog od osam polja — uključujući
// male decimale — i potvrda ih točno upiše. Ako je zapis mijenjan u programu
// prije pregleda (poslije jučerašnjeg izvoza), pregled pokaže stvarnu staru i
// vrijednost iz datoteke.
func TestPregledIspravakaSvaPoljaIMaleDecimale(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	ctx := context.Background()
	kad := time.Date(2014, 3, 2, 7, 0, 0, 0, models.Zagreb)
	niz, temp, protok, kisa := 10, 12.21, 0.02, 0.12
	rd := p.upisi(t, "dežurni", kad, -18, func(r *models.Reading) {
		r.Level2Cm = &niz
		r.TempC, r.FlowM3s, r.RainMm = &temp, &protok, &kisa
		r.Observer, r.Note = "Ana", "stara"
	})

	// Zapis se u programu promijeni poslije izvoza, a prije pregleda.
	rd.Note = "ispravljeno u programu"
	if err := p.ocitanja.Update(ctx, &rd); err != nil {
		t.Fatal(err)
	}

	put := "/readings/station/" + p.letva.ID.String()
	csv := strings.Join(stupciOcitanja, ";") + "\n" +
		rd.ID.String() + ";2014-03-02 08:00;-118;15;12,24;0,04;Ivo;stara;;;dežurni;0,15;;;;\n"
	w := p.datoteka(t, "dežurni", put+"/ocitanja/uvoz", "sva.csv", csv, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("pregled: %d", w.Code)
	}
	s := html.UnescapeString(w.Body.String())
	for _, want := range []string{
		"2.3.2014. 07:00", "2.3.2014. 08:00",
		"-18 cm", "-118 cm",
		"10 cm", "15 cm",
		"12,21", "12,24",
		"0,02", "0,04",
		"0,12", "0,15",
		"Ana", "Ivo",
		"ispravljeno u programu", "stara",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("pregled nema %q", want)
		}
	}

	akcija, polja := poslaniObrazac(t, w.Body.String())
	_, poruka := porukaPreusmjerenja(t, p.obrazac("dežurni", akcija, polja), "success")
	if !strings.Contains(poruka, "Ispravljeno 1 očitanje") {
		t.Fatalf("potvrda: %q", poruka)
	}
	nakon, err := p.ocitanja.Get(ctx, rd.ID)
	if err != nil || nakon == nil || !nakon.MeasuredAt.Equal(kad.Add(time.Hour)) ||
		*nakon.LevelCm != -118 || *nakon.Level2Cm != 15 ||
		*nakon.TempC != 12.24 || *nakon.FlowM3s != 0.04 || *nakon.RainMm != 0.15 ||
		nakon.Observer != "Ivo" || nakon.Note != "stara" {
		t.Errorf("svih osam polja nije točno upisano: %+v (%v)", nakon, err)
	}

	// Nepoznato polje se preskače, a neispravna decimala vraća grešku.
	if got, err := primijeniPoljaPotvrde(*nakon, map[string][]string{"polja": {"nepoznato"}}, 0); err != nil || len(razlike(*nakon, got)) != 0 {
		t.Errorf("nepoznato polje: %v", err)
	}
	if _, err := primijeniPoljaPotvrde(*nakon, map[string][]string{"polja": {"temperatura"}, "temperatura": {"x"}}, 0); err == nil {
		t.Error("neispravna temperatura prošla bez greške")
	}
}

// Dvaput poslana potvrda preskoči sve retke; poruka ide kroz adresu stranice,
// pa ne smije rasti s brojem redaka.
func TestPorukaPreskocenihOstajeKratka(t *testing.T) {
	var puno []string
	for range 800 {
		puno = append(puno, "2.5.2026. 07:00")
	}
	if p := porukaPreskocenih(puno); len(p) > 300 || !strings.Contains(p, "i još 795") || !strings.Contains(p, "800 redaka") {
		t.Errorf("poruka (%d znakova): %.300s", len(p), p)
	}
	if p := porukaPreskocenih(puno[:5]); strings.Contains(p, "i još") || strings.Count(p, "07:00") != 5 {
		t.Errorf("pet redaka: %s", p)
	}
}
