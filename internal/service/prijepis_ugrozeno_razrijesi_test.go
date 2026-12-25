package service

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/repository"
)

// Testovi TerritoryService.RazrijesiUgrozeno: iz rečenice o ugroženom području
// uparuje se samo ono što je u registru jednoznačno, a ostalo se vraća kao
// nerazriješeno. Registar je izmišljen: Primjerska županija (grad Primjerovo i
// Krajnje, općine Oglednica i Rubno, dvije jedinice imena Dvojnik) i Ogledna
// županija s općinom Drugdje.

func novaOkolinaUgrozenog(t *testing.T) (*sql.DB, *TerritoryService) {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "ugrozeno.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`DELETE FROM settlements`, `DELETE FROM municipalities`, `DELETE FROM counties`,
		`INSERT INTO counties (id, code, name, seat) VALUES (1, 'PR', 'Primjerska županija', 'Primjerovo'), (2, 'OG', 'Ogledna županija', 'Drugdje')`,
		`INSERT INTO municipalities (id, county_id, name, type) VALUES (10, 1, 'Primjerovo', 'GRAD'), (11, 1, 'Oglednica', 'OPCINA'),
			(12, 1, 'Rubno', 'OPCINA'), (13, 1, 'Dvojnik', 'OPCINA'), (14, 1, 'Dvojnik', 'GRAD'), (15, 1, 'Krajnje', 'GRAD'), (20, 2, 'Drugdje', 'OPCINA')`,
		// Novo Selo i Rubno postoje dvaput u Primjerskoj; Oglednica postoji i u Oglednoj županiji
		`INSERT INTO settlements (id, municipality_id, county_id, name) VALUES (100, 10, 1, 'Primjerovo'), (101, 11, 1, 'Oglednica'),
			(102, 11, 1, 'Gornja Oglednica'), (103, 11, 1, 'Novo Selo'), (104, 12, 1, 'Novo Selo'), (105, 12, 1, 'Rubno'), (106, 11, 1, 'Rubno'),
			(200, 20, 2, 'Oglednica')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return baza, NewTerritoryService(repository.NewTerritoryRepository(baza, ledger.New(baza, "test")), nil)
}

// vezeUgrozenog ispisuje veze kao "županija/općina/naselje", da se usporede s očekivanim
func vezeUgrozenog(p PrijedlogUgrozeno) []string {
	var out []string
	for _, v := range p.Territories {
		naselje := 0
		if v.SettlementID != nil {
			naselje = *v.SettlementID
		}
		out = append(out, fmt.Sprintf("%d/%d/%d", v.CountyID, v.MunicipalityID, naselje))
	}
	return out
}

func TestRazrijesiUgrozenoBezVeza(t *testing.T) {
	_, svc := novaOkolinaUgrozenog(t)
	for _, s := range []struct{ ime, tekst, poruka string }{
		{"prazno", "", "nema zapisa u dokumentaciji"},
		{"samo razmaci", " \n\t ", "nema zapisa u dokumentaciji"},
		{"bez županije", "Oglednica: Oglednica, Rubno", "u zapisu nema županije, pa se naselja nemaju uz što vezati"},
		{"nepoznata županija", "**Nepostojeća**; Oglednica", `županija "Nepostojeća" nije u registru`},
	} {
		p, err := svc.RazrijesiUgrozeno(context.Background(), s.tekst)
		if err != nil {
			t.Errorf("%s: %v", s.ime, err)
		}
		if p.Poruka != s.poruka || len(p.Territories) != 0 || len(p.Labels) != 0 || len(p.Nerazrijeseno) != 0 {
			t.Errorf("%s: poruka %q, veze %v, nerazriješeno %v; očekivana samo poruka %q", s.ime, p.Poruka, vezeUgrozenog(p), p.Nerazrijeseno, s.poruka)
		}
	}
}

func TestRazrijesiUgrozenoUparuje(t *testing.T) {
	_, svc := novaOkolinaUgrozenog(t)
	for _, s := range []struct {
		ime, tekst          string
		veze, natpisi, osta []string
	}{
		// Općina ispred dvotočja daje kontekst naseljima iza njega; naselje se
		// nađe bez obzira na velika slova i razmake; ime koje u županiji nosi više
		// naselja (bez navedene općine) ili više jedinica ostaje nerazriješeno, kao i ono kojeg nema.
		{"zapis iz Privitka", "**Primjerska**; Oglednica: Oglednica, GORNJA   oglednica; Novo Selo, Dvojnik, Nigdjevo.\n Primjerovo",
			[]string{"1/11/101", "1/11/102", "1/10/100"},
			[]string{"Oglednica (Oglednica, Primjerska)", "Gornja Oglednica (Oglednica, Primjerska)", "Primjerovo (Primjerovo, Primjerska)"},
			[]string{"Novo Selo", "Dvojnik", "Nigdjevo"}},
		// Kad naselja tog imena ima više ili ga nema, a jedinica je jedna, veže se cijela općina ili grad
		{"općina i grad bez naselja", "** primjerska ŽUPANIJA **: Rubno, Krajnje, krajnje",
			[]string{"1/12/0", "1/15/0"}, []string{"Općina Rubno (Primjerska)", "Grad Krajnje (Primjerska)"}, nil},
		// Isto ime u drugoj županiji ne smeta: gleda se samo županija iz zapisa
		{"druga županija", "**Ogledna**; Oglednica, Drugdje, Primjerovo",
			[]string{"2/20/200", "2/20/0"}, []string{"Oglednica (Drugdje, Ogledna)", "Općina Drugdje (Ogledna)"}, []string{"Primjerovo"}},
		{"samo županija", "**Primjerska**", nil, nil, nil},
	} {
		p, err := svc.RazrijesiUgrozeno(context.Background(), s.tekst)
		if err != nil {
			t.Fatalf("%s: %v", s.ime, err)
		}
		if got := vezeUgrozenog(p); !reflect.DeepEqual(got, s.veze) {
			t.Errorf("%s: veze %v, očekivano %v", s.ime, got, s.veze)
		}
		if !reflect.DeepEqual(p.Labels, s.natpisi) {
			t.Errorf("%s: natpisi %q, očekivano %q", s.ime, p.Labels, s.natpisi)
		}
		if !reflect.DeepEqual(p.Nerazrijeseno, s.osta) {
			t.Errorf("%s: nerazriješeno %q, očekivano %q", s.ime, p.Nerazrijeseno, s.osta)
		}
		if p.Poruka != "" {
			t.Errorf("%s: neočekivana poruka %q", s.ime, p.Poruka)
		}
		for _, v := range p.Territories {
			if v.OnEmbankment != "" {
				t.Errorf("%s: veza %+v nosi nasip, a zapis ga ne navodi", s.ime, v)
			}
		}
	}
}

func TestRazrijesiUgrozenoGreskeBaze(t *testing.T) {
	for _, s := range []struct{ ime, kvar, greska string }{
		{"čitanje županija", `ALTER TABLE counties RENAME TO zupanije_stare`, "greška pri dohvatu županija"},
		{"čitanje naselja", `ALTER TABLE settlements RENAME TO naselja_stara`, "greška pri dohvatu naselja"},
		{"čitanje općina", `ALTER TABLE municipalities RENAME TO opcine_stare`, "greška pri dohvatu općina/gradova"},
	} {
		baza, svc := novaOkolinaUgrozenog(t)
		if _, err := baza.Exec(s.kvar); err != nil {
			t.Fatal(err)
		}
		p, err := svc.RazrijesiUgrozeno(context.Background(), "**Primjerska**; Oglednica")
		if err == nil || !strings.Contains(err.Error(), s.greska) {
			t.Errorf("%s: očekivano „%s”, dobiveno %v", s.ime, s.greska, err)
		}
		if len(p.Territories) != 0 || len(p.Nerazrijeseno) != 0 || p.Poruka != "" {
			t.Errorf("%s: uz grešku je vraćen prijedlog %+v", s.ime, p)
		}
	}
}

func TestRazrijesiUgrozenoDvijeZupanije(t *testing.T) {
	_, svc := novaOkolinaUgrozenog(t)

	// Istoimeno naselje Oglednica u drugom dijelu mora se vezati na Oglednu, a ne na Primjersku županiju.
	p, err := svc.RazrijesiUgrozeno(context.Background(), "**Primjerska**; Primjerovo; **Ogledna**; Oglednica, Drugdje")
	if err != nil {
		t.Fatal(err)
	}
	wantVeze := []string{"1/10/100", "2/20/200", "2/20/0"}
	if got := vezeUgrozenog(p); !reflect.DeepEqual(got, wantVeze) {
		t.Errorf("dvije županije: veze %v, očekivano %v", got, wantVeze)
	}
	wantNatpisi := []string{
		"Primjerovo (Primjerovo, Primjerska)",
		"Oglednica (Drugdje, Ogledna)",
		"Općina Drugdje (Ogledna)",
	}
	if !reflect.DeepEqual(p.Labels, wantNatpisi) {
		t.Errorf("dvije županije: natpisi %q, očekivano %q", p.Labels, wantNatpisi)
	}
	if len(p.Nerazrijeseno) != 0 || p.Poruka != "" {
		t.Errorf("dvije županije: nerazriješeno %v, poruka %q", p.Nerazrijeseno, p.Poruka)
	}

	// Dvije županije u dva retka s istoimenim naseljima u obje
	p2, err := svc.RazrijesiUgrozeno(context.Background(), "**Primjerska**; Oglednica: Gornja Oglednica\n**Ogledna**; Drugdje: Oglednica")
	if err != nil {
		t.Fatal(err)
	}
	wantVeze2 := []string{"1/11/102", "2/20/200"}
	if got := vezeUgrozenog(p2); !reflect.DeepEqual(got, wantVeze2) {
		t.Errorf("dva retka: veze %v, očekivano %v", got, wantVeze2)
	}
	if len(p2.Nerazrijeseno) != 0 || p2.Poruka != "" {
		t.Errorf("dva retka: nerazriješeno %v, poruka %q", p2.Nerazrijeseno, p2.Poruka)
	}

	// Jedna poznata i jedna nepoznata županija: prva se razriješi, druga javi poruku i nerazriješeno
	p3, err := svc.RazrijesiUgrozeno(context.Background(), "**Primjerska**; Primjerovo; **Nepostojeća**; Neko Selo")
	if err != nil {
		t.Fatal(err)
	}
	if got := vezeUgrozenog(p3); !reflect.DeepEqual(got, []string{"1/10/100"}) {
		t.Errorf("djelomično poznata: veze %v", got)
	}
	if !strings.Contains(p3.Poruka, `županija "Nepostojeća" nije u registru`) {
		t.Errorf("djelomično poznata: poruka %q", p3.Poruka)
	}
	if !reflect.DeepEqual(p3.Nerazrijeseno, []string{"Neko Selo"}) {
		t.Errorf("djelomično poznata: nerazriješeno %v", p3.Nerazrijeseno)
	}

	// Naselja napisana ispred prve županije moraju ući u Nerazrijeseno umjesto da nestanu
	p4, err := svc.RazrijesiUgrozeno(context.Background(), "Zaboravljeno, Usputno; **Primjerska**; Primjerovo")
	if err != nil {
		t.Fatal(err)
	}
	if got := vezeUgrozenog(p4); !reflect.DeepEqual(got, []string{"1/10/100"}) {
		t.Errorf("ispred prve županije: veze %v", got)
	}
	if !reflect.DeepEqual(p4.Nerazrijeseno, []string{"Zaboravljeno", "Usputno"}) {
		t.Errorf("ispred prve županije: nerazriješeno %v, očekivano [Zaboravljeno Usputno]", p4.Nerazrijeseno)
	}
}

// Ime ispred dvotočke čita se samo kao općina ili grad (ne upisuje istoimeno
// naselje), zagrade iza općine su popis njezinih naselja, isto ime iza
// dvotočke upisuje naselje, a tekst bez dvotočke i zagrada radi kao dosad.
func TestRazrijesiUgrozenoDvotockaIZagrade(t *testing.T) {
	_, svc := novaOkolinaUgrozenog(t)
	slucajevi := []struct {
		ime, tekst string
		veze       []string
		osta       []string
	}{
		{
			"općina ispred dvotočke ne dodaje istoimeno naselje",
			"**Primjerska**; Oglednica: Gornja Oglednica",
			[]string{"1/11/102"},
			nil,
		},
		{
			"općina ispred dvotočke razrješava istoimeno naselje unutar te općine",
			"**Primjerska**; Oglednica: Gornja Oglednica, Novo Selo",
			[]string{"1/11/102", "1/11/103"},
			nil,
		},
		{
			"isto ime i iza dvotočke upisuje naselje",
			"**Primjerska**; Oglednica: Oglednica, Gornja Oglednica",
			[]string{"1/11/101", "1/11/102"},
			nil,
		},
		{
			"naselja u zagradi iza imena općine",
			"**Primjerska**; Oglednica (Gornja Oglednica, Novo Selo)",
			[]string{"1/11/102", "1/11/103"},
			nil,
		},
		{
			"dvije općine sa zagradama odvojene zarezom",
			"**Primjerska**; Oglednica (Oglednica, Gornja Oglednica), Rubno (Novo Selo)",
			[]string{"1/11/101", "1/11/102", "1/12/104"},
			nil,
		},
		{
			"prefiks općina uz zagrade",
			"**Primjerska**; Općina Rubno (Novo Selo)",
			[]string{"1/12/104"},
			nil,
		},
		{
			"općina s dvotočkom bez navedenih naselja veže samo općinu",
			"**Primjerska**; Oglednica:",
			[]string{"1/11/0"},
			nil,
		},
		{
			"ime naselja ispred dvotočke ne uparuje se kao naselje",
			"**Primjerska**; Gornja Oglednica: Primjerovo",
			[]string{"1/10/100"},
			[]string{"Gornja Oglednica"},
		},
		{
			"dvije općine s dvotočkom odvojene samo zarezom",
			"**Primjerska**; Oglednica: Oglednica, Novo Selo, Rubno: Novo Selo",
			[]string{"1/11/101", "1/11/103", "1/12/104"},
			nil,
		},
		{
			"dvije dvotočke zaredom: prva općina nema svojih naselja",
			"**Primjerska**; Oglednica: Rubno: Novo Selo",
			[]string{"1/11/0", "1/12/104"},
			nil,
		},
		{
			"slobodno ime prije općine s dvotočkom",
			"**Primjerska**; Primjerovo, Oglednica: Gornja Oglednica",
			[]string{"1/10/100", "1/11/102"},
			nil,
		},
		{
			"dvotočka bez općine ispred sebe",
			"**Primjerska**; Oglednica; : Primjerovo",
			[]string{"1/11/101", "1/10/100"},
			nil,
		},
		{
			"zagrada bez općine ispred sebe",
			"**Primjerska**; (Primjerovo, Oglednica)",
			[]string{"1/10/100", "1/11/101"},
			nil,
		},
		{
			"ime iza zagrade",
			"**Primjerska**; Oglednica (Gornja Oglednica) Primjerovo",
			[]string{"1/11/102", "1/10/100"},
			nil,
		},
		{
			"nezatvorena zagrada i prazna mjesta",
			"**Primjerska**; Primjerovo, , Nigdjevo (",
			[]string{"1/10/100"},
			[]string{"Nigdjevo"},
		},
		{
			"nepoznata općina s naseljem kojeg nema",
			"**Primjerska**; Nigdjevo: Nestalo",
			nil,
			[]string{"Nigdjevo", "Nestalo"},
		},
		{
			"nepoznata općina bez naselja",
			"**Primjerska**; Nigdjevo:",
			nil,
			[]string{"Nigdjevo"},
		},
		{
			"grad i općina istog imena razlikuju se po vrsti",
			"**Primjerska**; Grad Dvojnik:",
			[]string{"1/14/0"},
			nil,
		},
		{
			"tekst bez dvotočke i zagrada kao dosad",
			"**Primjerska**; Oglednica, Primjerovo",
			[]string{"1/11/101", "1/10/100"},
			nil,
		},
	}
	for _, s := range slucajevi {
		p, err := svc.RazrijesiUgrozeno(context.Background(), s.tekst)
		if err != nil {
			t.Fatalf("%s: %v", s.ime, err)
		}
		if got := vezeUgrozenog(p); !reflect.DeepEqual(got, s.veze) {
			t.Errorf("%s: veze %v, očekivano %v", s.ime, got, s.veze)
		}
		if !reflect.DeepEqual(p.Nerazrijeseno, s.osta) {
			t.Errorf("%s: nerazriješeno %v, očekivano %v", s.ime, p.Nerazrijeseno, s.osta)
		}
	}
}

// Popis u idućem retku pripada općini ispred dvotočke, neprepoznato uz ime ne
// smije nestati ni povući cijelu općinu, nezatvorena zagrada ne guta ostatak
// zapisa, a iza "Općine:" i "Gradovi:" stoje cijele općine i gradovi.
func TestRazrijesiUgrozenoRetciDijeloviICijeleOpcine(t *testing.T) {
	_, svc := novaOkolinaUgrozenog(t)
	for _, s := range []struct {
		ime, rep   string
		veze, osta []string
	}{
		{"popis u retku ispod općine", "\nOglednica:\nOglednica, Gornja Oglednica", []string{"1/11/101", "1/11/102"}, nil},
		{"popis ispod praznog retka", "Oglednica: \r\n\r\n Gornja Oglednica, Novo Selo", []string{"1/11/102", "1/11/103"}, nil},
		{"dvije općine s popisom u idućem retku", "Oglednica:\nNovo Selo\nRubno:\nNovo Selo", []string{"1/11/103", "1/12/104"}, nil},

		{"dio naselja u zagradi", "Primjerovo (dio), Oglednica (dijelom), Gornja Oglednica",
			[]string{"1/10/100", "1/11/101", "1/11/102"}, []string{"Primjerovo (dio)", "Oglednica (dijelom)"}},
		{"površina iza dvotočke", "Primjerovo: 100 ha, Gornja Oglednica: 20 ha",
			[]string{"1/10/100", "1/11/102"}, []string{"Primjerovo (100 ha)", "Gornja Oglednica (20 ha)"}},
		{"više neprepoznatih uz ime", "Oglednica: Nestalo, Zaboravljeno", []string{"1/11/101"}, []string{"Oglednica (Nestalo, Zaboravljeno)"}},
		{"neprepoznato uz ime koje je već upisano", "Primjerovo; Primjerovo (dio)", []string{"1/10/100"}, []string{"Primjerovo (dio)"}},
		{"prepoznato, a već upisano naselje ne upisuje i općinu", "Gornja Oglednica; Rubno (Gornja Oglednica)", []string{"1/11/102"}, nil},
		{"dio popisa prepoznat", "Oglednica: Gornja Oglednica, Nestalo", []string{"1/11/102"}, []string{"Nestalo"}},
		{"prazna zagrada", "Primjerovo ()", []string{"1/10/100"}, nil},

		{"nezatvorena zagrada do točke sa zarezom", "Oglednica (Gornja Oglednica, Novo Selo; Primjerovo, Krajnje",
			[]string{"1/11/102", "1/11/103", "1/10/100", "1/15/0"}, nil},
		{"nezatvorena zagrada do kraja retka", "Oglednica (Gornja Oglednica\nPrimjerovo", []string{"1/11/102", "1/10/100"}, nil},
		{"nezatvorena zagrada na kraju zapisa", "Oglednica (Gornja Oglednica, Novo Selo", []string{"1/11/102", "1/11/103"}, nil},
		{"iza nezatvorene zagrade dolazi zatvorena", "Oglednica (Gornja Oglednica; Rubno (Novo Selo), Primjerovo",
			[]string{"1/11/102", "1/12/104", "1/10/100"}, nil},
		{"zatvorena zagrada smije prijeći u idući redak", "Oglednica (Gornja Oglednica;\nNovo Selo), Primjerovo",
			[]string{"1/11/102", "1/11/103", "1/10/100"}, nil},

		{"cijeli gradovi i cijele općine", "Gradovi: Primjerovo, Krajnje; Općine: Oglednica, Rubno",
			[]string{"1/10/0", "1/15/0", "1/11/0", "1/12/0"}, nil},
		{"jednina i isti naziv", "Općina: Dvojnik, Grad: Dvojnik", []string{"1/13/0", "1/14/0"}, nil},
		{"cijele općine u idućem retku", "OPĆINE:\nOglednica, Rubno", []string{"1/11/0", "1/12/0"}, nil},
		{"među cijelim općinama jedna sa svojim naseljima", "Općine: Oglednica (Gornja Oglednica), Rubno", []string{"1/11/102", "1/12/0"}, nil},
		{"među općinama ime koje nije općina", "Općine: Gornja Oglednica, Nestalo", []string{"1/11/102"}, []string{"Nestalo"}},
		{"riječ općine bez popisa", "Primjerovo; Općine:", []string{"1/10/100"}, []string{"Općine"}},
	} {
		p, err := svc.RazrijesiUgrozeno(context.Background(), "**Primjerska**; "+s.rep)
		if err != nil {
			t.Fatalf("%s: %v", s.ime, err)
		}
		if got := vezeUgrozenog(p); !reflect.DeepEqual(got, s.veze) {
			t.Errorf("%s: veze %v, očekivano %v", s.ime, got, s.veze)
		}
		if !reflect.DeepEqual(p.Nerazrijeseno, s.osta) {
			t.Errorf("%s: nerazriješeno %q, očekivano %q", s.ime, p.Nerazrijeseno, s.osta)
		}
	}
}
