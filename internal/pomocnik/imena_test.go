package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Osnova riječi: padežni nastavak, nepostojano a i e, k, g, h na kraju
func TestOsnovaRijeci(t *testing.T) {
	for _, par := range [][2]string{
		{"dalj", "dalju"}, {"ilok", "iloka"}, {"botovo", "botova"}, {"belisce", "beliscu"},
		{"miholjac", "miholjcu"}, {"tuhovec", "tuhovcu"}, {"palanka", "palanci"}, {"beketinci", "beketincima"},
		{"beketinci", "beketinaca"}, {"donji", "donjem"}, {"donji", "donjeg"}, {"donja", "donjoj"}, {"novo", "novog"}, {"gat", "gatu"},
	} {
		if !istaRijec(osnove(par[0]), osnove(par[1]), 0) {
			t.Errorf("%s / %s: %v ≠ %v", par[0], par[1], osnove(par[0]), osnove(par[1]))
		}
	}
	if !istaRijec(osnove("ludbreg"), osnove("ludbregu"), 0) || istaRijec(osnove("vuka"), osnove("vukovar"), 0) {
		t.Error("različite riječi imaju istu osnovu")
	}
	if r := rijeciImena("Belišće (Karašica) — HŽ.m."); !slices.Equal(r, []string{"belisce", "karasica", "hz", "m"}) {
		t.Errorf("riječi: %v", r)
	}
	if razlika("miholjec", "miholjac") != 1 || razlika("", "abc") != 3 || razlika("isto", "isto") != 0 {
		t.Error("razlika slova")
	}
}

// Stupnjevi pogotka: točno, po osnovi, približno, bez pogotka
func TestPogodakImena(t *testing.T) {
	for _, sl := range []struct {
		upit, ime string
		stupanj   int
	}{
		{"Dalj", "Dalj", pogodakTocno},
		{"miholjac", "Donji Miholjac", pogodakTocno},
		{"na Dalju", "Dalj", pogodakOsnova},
		{"u Donjem Miholjcu", "Donji Miholjac", pogodakOsnova},
		{"Terezinopolje", "Terezino Polje", pogodakOsnova},
		{"Miholjec", "Donji Miholjac", pogodakOsnova},
		{"Bačkoj Palanci", "Bačka Palanka (Srbija)", pogodakOsnova},
		{"Osjeku", "Osijek", pogodakPriblizno},
		{"Vukovra", "Vukovar", pogodakPriblizno},
		{"Valpova", "Dalj", bezPogotka},
		{"Dalj", "Daljok", pogodakTocno}, // dio imena, kao i dosad
		{"", "Dalj", bezPogotka},
		{"Dalj", "()", bezPogotka},
	} {
		if s, _ := noviUpitImena(sl.upit).pogodak(imeStavke{ime: sl.ime}); s != sl.stupanj {
			t.Errorf("%q u %q: stupanj %d, želim %d", sl.upit, sl.ime, s, sl.stupanj)
		}
	}
	if !pokrivaSve("u Donjem Miholjcu", "Donji Miholjac") || pokrivaSve("Miholjcu", "Donji Miholjac") {
		t.Error("pokriva sve riječi imena")
	}
	if oznakaPogotka(pogodakTocno) != "" || oznakaPogotka(pogodakOsnova) != oznakaOsnova || oznakaPogotka(pogodakPriblizno) != oznakaPriblizno {
		t.Error("oznake pogotka")
	}
}

// najboljiPogoci uzima samo najbolji stupanj; približnih najviše tri,
// najbliži prvi
func TestNajboljiPogoci(t *testing.T) {
	imena := []string{"Donji Miholjac", "Gornji Miholjac", "Dalj", "Osijek", "Osijek Grad", "Osijeka Luka", "Osijak", "Osijeh"}
	ime := func(s string) []imeStavke { return []imeStavke{{ime: s}} }
	if p, s := najboljiPogoci("Dalju", imena, ime); s != pogodakOsnova || !slices.Equal(p, []string{"Dalj"}) {
		t.Errorf("Dalju: %v %d", p, s)
	}
	if p, s := najboljiPogoci("Miholjcu", imena, ime); s != pogodakOsnova || len(p) != 2 {
		t.Errorf("Miholjcu: %v %d", p, s)
	}
	if p, s := najboljiPogoci("Osjek", imena, ime); s != pogodakPriblizno || len(p) != najvisePribliznih || p[0] != "Osijek" {
		t.Errorf("Osjek: %v %d", p, s)
	}
	if p, s := najboljiPogoci("Valpovo", imena, ime); s != bezPogotka || p != nil {
		t.Errorf("Valpovo: %v %d", p, s)
	}
}

// Riječ upita smije pogoditi i vodu letve („Dunav kod Dalja”), ali barem
// jedna mora pogoditi ime: sama voda nije letva
func TestImeIVoda(t *testing.T) {
	for _, sl := range []struct {
		upit, ime, voda string
		stupanj         int
	}{
		{"Dunav kod Dalja", "Dalj", "Dunav", pogodakOsnova},
		{"Drava Belišće", "Belišće", "Drava", pogodakOsnova},
		{"Drava Belišće", "Belišće (Karašica)", "Karašica", bezPogotka},
		{"Belišće Karašica", "Belišće", "Drava", bezPogotka},
		{"Vuka Borovik", "Borovik", "Vuka", pogodakOsnova},
		{"Vuka Borovik", "Vuka", "Vuka", bezPogotka},
		{"Dunav", "Dalj", "Dunav", bezPogotka},
		{"Dunava kod Dalja", "Dalj", "Dunav", pogodakOsnova},
		{"Dunv kod Dalja", "Dalj", "Dunav", pogodakPriblizno},
	} {
		if s, _ := noviUpitImena(sl.upit).pogodak(imeStavke{sl.ime, sl.voda}); s != sl.stupanj {
			t.Errorf("%q u %q (%s): stupanj %d, želim %d", sl.upit, sl.ime, sl.voda, s, sl.stupanj)
		}
	}

	postaje := []models.Station{
		{ID: uuid.New(), Code: "p-dalj", Name: "Dalj", Watercourse: "Dunav"},
		{ID: uuid.New(), Code: "p-belisce", Name: "Belišće", Watercourse: "Drava"},
		{ID: uuid.New(), Code: "p-belisce-k", Name: "Belišće (Karašica)", Watercourse: "Karašica"},
		{ID: uuid.New(), Code: "p-borovik", Name: "Borovik", Watercourse: "Vuka"},
		{ID: uuid.New(), Code: "p-vuka", Name: "Vuka", Watercourse: "Vuka"},
	}
	iz := IzvoriOcitanja{Letve: lazneLetve{postaje: postaje}}
	for upit, sifra := range map[string]string{
		"Dunav kod Dalja":  "p-dalj",
		"Drava Belišće":    "p-belisce",
		"Belišće Karašica": "p-belisce-k",
		"Vuka Borovik":     "p-borovik",
	} {
		if st, err := iz.letvaPoImenu(context.Background(), upit); err != nil || st.Code != sifra {
			t.Errorf("%q: %v, %v; želim %s", upit, st, err, sifra)
		}
	}
	if _, err := iz.letvaPoImenu(context.Background(), "Dunav"); !errors.Is(err, ErrNemaLetve) {
		t.Errorf("sama voda nije letva: %v", err)
	}
	var u *GreskaUpita
	if _, err := iz.nadjiLetvu(context.Background(), " "); !errors.As(err, &u) || !strings.Contains(err.Error(), "Nedostaje") {
		t.Errorf("prazna oznaka: %v", err)
	}
	if _, err := iz.nadjiLetvu(context.Background(), "Valpovo"); !errors.Is(err, ErrNemaLetve) || !strings.Contains(err.Error(), "Letve „Valpovo” nema") {
		t.Errorf("letve nema: %v", err)
	}
	if got := rijeciImena("Belišće (Karašica), Đurđenovac"); !slices.Equal(got, []string{"belisce", "karasica", "durdenovac"}) {
		t.Errorf("riječi imena: %v", got)
	}
}

// imenaLetavaHR su imena hrvatskih letava kako stoje u registru (samo
// imena, bez ikakvih brojki)
var imenaLetavaHR = []string{"Aljmaš", "Batina", "Beketinci", "Belišće", "Beljevina", "Bjelkovac", "Blatnica", "Borovik",
	"Botovo", "Branjin Vrh", "Bračevci", "Bušetina", "Crnac", "Dalj", "Donja Dubrava", "Donji Miholjac", "Goričan",
	"Gornje Bazje", "Gornji Miholjac", "Hrastin", "Ilok", "Javorica", "Jelengrad", "Kapelna", "Kešinci", "Klisa",
	"Koritnjak", "Kotoriba", "Krkanec", "Kusac", "Lepoglava", "Lisičine", "Ludbreg", "Medinci", "Mikleuš", "Mohovo",
	"Moslavina", "Mursko Središće", "Novo Virje", "Opatovac", "Orahovica", "Orešac", "Osijek", "Petreš", "Popovac",
	"Radosavci", "Razbojište", "Rogovac", "Rušani", "Seginac", "Siga", "Sladojevci", "Slanac", "Sotin", "Stipanovci",
	"Svinjčina", "Teodorovac", "Terezino Polje", "Tikveš", "Tordinci", "Tuhovec", "Varaždin", "Vaška", "Vidovićev Mlin",
	"Vladislavci", "Vrbovka", "Vuka", "Vukovar", "Zidine", "Zlatna Greda", "Čačinci", "Čepinski Martinci", "Čitluk",
	"Špišić Bukovica", "Železnica", "Žubrica", "Brana HE Dubrava", "HE Dubrava", "Razina akumulacije Dubrava"}

// padeziImena slaže genitiv i lokativ imena jednostavnim pravilima: zadnja
// riječ kao imenica, ostale kao pridjev
func padeziImena(ime string) (string, string) {
	rijeci := strings.Fields(ime)
	gen, lok := make([]string, len(rijeci)), make([]string, len(rijeci))
	for i, r := range rijeci {
		if i < len(rijeci)-1 {
			gen[i], lok[i] = pridjev(r)
		} else {
			gen[i], lok[i] = imenica(r)
		}
	}
	return strings.Join(gen, " "), strings.Join(lok, " ")
}

func pridjev(r string) (string, string) {
	k := strings.TrimRight(r, "iaoe")
	switch {
	case strings.HasSuffix(r, "o"):
		return k + "og", k + "om"
	case strings.HasSuffix(r, "i") || strings.HasSuffix(r, "e"):
		return k + "eg", k + "em"
	case strings.HasSuffix(r, "a"):
		return k + "e", k + "oj"
	}
	return r, r
}

func imenica(r string) (string, string) {
	switch {
	case strings.HasSuffix(r, "ci"):
		k := strings.TrimSuffix(r, "ci")
		return k + "aca", k + "cima"
	case strings.HasSuffix(r, "a"):
		k := strings.TrimSuffix(r, "a")
		return k + "e", k + "i"
	case strings.HasSuffix(r, "o") || strings.HasSuffix(r, "e"):
		k := r[:len(r)-1]
		return k + "a", k + "u"
	case strings.HasSuffix(r, "ac") || strings.HasSuffix(r, "ec"):
		k := r[:len(r)-2] + "c"
		return k + "a", k + "u"
	}
	return r + "a", r + "u"
}

// Imena svih hrvatskih letava u genitivu i lokativu, s prijedlogom kao u
// pitanju („kod Iloka”, „na Dalju”): popis ih nalazi, a alat koji dobije
// ime uzima baš tu letvu. Prag je broj imena koja moraju proći; ona koja ne
// prođu test ispisuje.
func TestImenaLetavaUPadezu(t *testing.T) {
	postaje := make([]models.Station, len(imenaLetavaHR))
	for i, ime := range imenaLetavaHR {
		postaje[i] = models.Station{ID: uuid.New(), Code: "p-" + strings.ReplaceAll(strings.ToLower(ime), " ", "-"), Name: ime}
	}
	iz := IzvoriOcitanja{Letve: lazneLetve{postaje: postaje}}
	ime := func(st models.Station) []imeStavke { return []imeStavke{{ime: st.Name}} }
	uPopisu, izravno, ukupno := 0, 0, 0
	for _, st := range postaje {
		gen, lok := padeziImena(st.Name)
		for _, upit := range []string{"kod " + gen, "na " + lok} {
			ukupno++
			if p, _ := najboljiPogoci(upit, postaje, ime); slices.ContainsFunc(p, func(x models.Station) bool { return x.ID == st.ID }) {
				uPopisu++
			} else {
				t.Logf("popis ne nalazi %q (%s)", upit, st.Name)
			}
			nadjena, err := iz.letvaPoImenu(context.Background(), upit)
			if err == nil && nadjena.ID == st.ID {
				izravno++
			} else if err == nil || !errors.Is(err, ErrNemaLetve) && !strings.Contains(err.Error(), "više letava") {
				t.Errorf("%q: %v, %v", upit, nadjena, err)
			}
		}
	}
	t.Logf("u popisu %d od %d, izravno %d od %d", uPopisu, ukupno, izravno, ukupno)
	if uPopisu < pragImenaUPopisu || izravno < pragImenaIzravno {
		t.Errorf("u popisu %d (prag %d), izravno %d (prag %d) od %d", uPopisu, pragImenaUPopisu, izravno, pragImenaIzravno, ukupno)
	}
}

// Pragovi testa imena u padežu, od 2 × 79 upita: 4. 12. 2026. prolaze svi.
// Novo ime koje ne prođe test ispisuje; prag se ne spušta bez razloga.
const (
	pragImenaUPopisu = 158
	pragImenaIzravno = 158
)

// Popisi letava, dionica i objekata nalaze ime u padežu i s krivim slovom i
// to označe; get_station za približno ime predlaže letvu sa šifrom
func TestAlatiImenaUPadezu(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisPomocnika(t)
	k := korisnik("preglednik", false, preglednikSektora())
	so := novaOkolinaOcitanja(t).servis(t, nil)
	kv := izmisljeni("aanic", vodocuvar())

	if l := pozovi[OdgovorLetava](t, so, kv, "list_stations", `{"query":"na Ravnici"}`); l.Total != 1 || l.Stations[0].Code != "p-ravnica" ||
		l.Stations[0].MatchedAs != oznakaOsnova {
		t.Errorf("letva u lokativu: %+v", l)
	}
	if l := pozovi[OdgovorLetava](t, so, kv, "list_stations", `{"query":"ravnica"}`); l.Total == 0 || l.Stations[0].MatchedAs != "" {
		t.Errorf("točan pogodak bez oznake: %+v", l)
	}
	if l := pozovi[OdgovorLetava](t, so, kv, "list_stations", `{"query":"Valpovo"}`); l.Total != 0 || l.Note == "" {
		t.Errorf("letve nema: %+v", l)
	}
	if d := pozovi[OdgovorDionica](t, s, k, "list_sections", `{"query":"Brdskoj"}`); d.Total != 1 || d.Sections[0].MatchedAs != oznakaOsnova {
		t.Errorf("dionica u lokativu: %+v", d)
	}
	if ob := pozovi[OdgovorObjekata](t, s, k, "list_structures", `{"query":"Ustavi Ravnica"}`); ob.Total != 1 ||
		ob.Structures[0].Name != "Ustava Ravnica" || ob.Structures[0].MatchedAs != oznakaOsnova {
		t.Errorf("objekt u lokativu: %+v", ob)
	}
	if ob := pozovi[OdgovorObjekata](t, s, k, "list_structures", `{"query":"Ustava Ravnicca"}`); ob.Total != 1 || ob.Structures[0].MatchedAs != oznakaPriblizno {
		t.Errorf("objekt s krivim slovom: %+v", ob)
	}
	if st := pozovi[LetvaJa](t, so, kv, "get_station", `{"station":"na Ravnici"}`); st.Code != "p-ravnica" {
		t.Errorf("get_station u lokativu: %+v", st)
	}
	_, err := so.Pozovi(context.Background(), kv, "get_station", json.RawMessage(`{"station":"Ravnicca"}`), "test")
	var u *GreskaUpita
	if !errors.As(err, &u) || !errors.Is(err, ErrNemaLetve) || !strings.Contains(err.Error(), "Možda je to Ravnica (šifra p-ravnica)") {
		t.Errorf("približno ime: %v", err)
	}
}
