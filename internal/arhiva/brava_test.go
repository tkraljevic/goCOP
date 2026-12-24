package arhiva

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Zaključava da se brava koja se nije dala zapisati ne ostavlja. Posao se
// tada ne pokreće, pa je nitko ne bi pustio, a s brojem živog procesa
// držala bi arhivu zauzetom do ponovnog pokretanja.
func TestNezapisanaBravaNeOstaje(t *testing.T) {
	put := filepath.Join(t.TempDir(), "vodostaji.db"+ImeBrave)
	f, err := os.Create(put)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	err = zapisiBravu(f, stanjeBrave{Sto: "gradnja letve batina", PID: os.Getpid()})
	if err == nil || !strings.Contains(err.Error(), "brava posla nije zapisana") {
		t.Errorf("greška %v, očekivano da brava nije zapisana", err)
	}
	if _, err := os.Stat(put); !os.IsNotExist(err) {
		t.Errorf("nezapisana brava je ostala: %v", err)
	}
	// Ni u mapi koje nema brava ne nastaje, i to se javlja.
	if _, err := Uzmi(filepath.Join(t.TempDir(), "nema", "vodostaji.db"), "gradnja letve batina", ""); err == nil {
		t.Error("brava u mapi koje nema javljena je kao uzeta")
	}
}

// Dvoje istodobno nad arhivom može izgubiti katalog, pregaziti privremenu
// datoteku ili izdati otisak polovične gradnje. Druga brava ne prolazi.
func TestDrugaBravaNeProlaziIKazeTkoDrzi(t *testing.T) {
	uz := filepath.Join(t.TempDir(), "vodostaji.db")
	if err := os.WriteFile(uz, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	prva, err := Uzmi(uz, "gradnja letve batina", "cop-osijek-node")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(uz + ImeBrave); err != nil {
		t.Fatal("brava nije nastala")
	}

	_, err = Uzmi(uz, "izdavanje", "netko drugi")
	if err == nil {
		t.Fatal("druga brava je prošla")
	}
	var z *Zauzeto
	if !asZauzeto(err, &z) {
		t.Fatalf("greška nije Zauzeto nego %T: %v", err, err)
	}
	// Poruka mora reći ŠTO drži bravu, ne samo da je zauzeto.
	if !strings.Contains(err.Error(), "gradnja letve batina") {
		t.Errorf("poruka ne kaže tko drži: %q", err)
	}
	if z.PID != os.Getpid() {
		t.Errorf("zapisan pid %d", z.PID)
	}

	prva.Pusti()
	if _, err := os.Stat(uz + ImeBrave); !os.IsNotExist(err) {
		t.Error("brava je ostala nakon puštanja")
	}
	// Nakon puštanja druga prolazi.
	druga, err := Uzmi(uz, "izdavanje", "netko drugi")
	if err != nil {
		t.Fatalf("brava se nije dala uzeti nakon puštanja: %v", err)
	}
	druga.Pusti()
}

// Proces kojeg više nema ne drži ništa. Brava se preuzima, ali se zapisuje
// čija je bila — prekinuti posao je mogao ostaviti nered.
func TestMrtvaBravaSePreuzimaIJavlja(t *testing.T) {
	uz := filepath.Join(t.TempDir(), "vodostaji.db")
	if err := os.WriteFile(uz, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Broj procesa koji sigurno ne radi.
	mrtva := stanjeBrave{Sto: "gradnja letve dalj", Tko: "stari cvor", PID: 999999, Od: time.Now().Add(-time.Hour)}
	b, _ := json.Marshal(mrtva)
	if err := os.WriteFile(uz+ImeBrave, b, 0o644); err != nil {
		t.Fatal(err)
	}

	nova, err := Uzmi(uz, "izdavanje", "cop-osijek-node")
	if err != nil {
		t.Fatalf("mrtva brava nije preuzeta: %v", err)
	}
	defer nova.Pusti()
	preuzeta, opis := nova.Preuzeta()
	if !preuzeta {
		t.Fatal("preuzimanje se ne javlja")
	}
	if !strings.Contains(opis, "gradnja letve dalj") || !strings.Contains(opis, "stari cvor") {
		t.Errorf("opis preuzetog: %q", opis)
	}
}

// Brava bez broja procesa drži se živom: o njoj se ne zna dovoljno da bi se
// oduzela. Bolje stati nego dvaput graditi.
func TestBravaBezPidaSeNeOduzima(t *testing.T) {
	uz := filepath.Join(t.TempDir(), "vodostaji.db")
	if err := os.WriteFile(uz, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(uz+ImeBrave, []byte(`{"sto":"nepoznato","tko":"?"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Uzmi(uz, "gradnja", "ja"); err == nil {
		t.Error("brava bez pida je oduzeta")
	}
}

// Neupotrebljiv sadržaj brave ne smije zaključati arhivu zauvijek.
func TestPokvarenaBravaSePreuzima(t *testing.T) {
	uz := filepath.Join(t.TempDir(), "vodostaji.db")
	if err := os.WriteFile(uz, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(uz+ImeBrave, []byte("ovo nije json"), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := Uzmi(uz, "gradnja", "ja")
	if err != nil {
		t.Fatalf("pokvarena brava je zaključala arhivu: %v", err)
	}
	b.Pusti()
}

// Brava uz mapu stoji u njoj, ne pokraj nje.
func TestBravaUzMapuStojiUNjoj(t *testing.T) {
	mapa := t.TempDir()
	b, err := Uzmi(mapa, "izdavanje", "ja")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Pusti()
	if _, err := os.Stat(filepath.Join(mapa, ImeBrave)); err != nil {
		t.Errorf("brave nema u mapi: %v", err)
	}
}

func asZauzeto(err error, cilj **Zauzeto) bool {
	z, ok := err.(*Zauzeto)
	if ok {
		*cilj = z
	}
	return ok
}

// U spremniku je program uvijek pid 1: brava koju je ostavio prekinuti posao
// prijašnjeg života nosi isti broj kao novi proces i ne smije se držati
// živom. Brava ovog života i dalje vrijedi.
func TestBravaPrijasnjegZivotaIstogPida(t *testing.T) {
	uz := filepath.Join(t.TempDir(), "vodostaji.db")
	if err := os.WriteFile(uz, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	stara := stanjeBrave{Sto: "ugradnja paketa botovo", Tko: "cop-osijek-server", PID: os.Getpid(), Od: time.Now().Add(-time.Minute)}
	b, _ := json.Marshal(stara) // bez oznake pokretanja, kao 0.0.8-alfa
	if err := os.WriteFile(uz+ImeBrave, b, 0o644); err != nil {
		t.Fatal(err)
	}
	nova, err := Uzmi(uz, "ugradnja paketa botovo", "cop-osijek-server")
	if err != nil {
		t.Fatalf("brava prijašnjeg života nije preuzeta: %v", err)
	}
	if preuzeta, _ := nova.Preuzeta(); !preuzeta {
		t.Error("preuzimanje se ne javlja")
	}
	if _, err := Uzmi(uz, "izdavanje", "cop-osijek-server"); err == nil {
		t.Error("brava ovog života je preuzeta usred posla")
	}
	nova.Pusti()
}

// Zaključava prikaz posla u tijeku: bez brave nema posla, dok je brava uzeta
// vidi se čime se posao bavi, a nakon puštanja opet ništa. Puštanje već
// puštene ili nepostojeće brave ne radi ništa.
func TestPosaoUTijekuPremaBravi(t *testing.T) {
	baza := filepath.Join(t.TempDir(), "arhiva.db")
	if p := PosaoUTijeku(baza); p != "" {
		t.Errorf("bez brave javljen posao %q", p)
	}
	b, err := Uzmi(baza, "ugradnja paketa osijek", "cop-osijek")
	if err != nil {
		t.Fatal(err)
	}
	if p := PosaoUTijeku(baza); p != "ugradnja paketa osijek" {
		t.Errorf("posao u tijeku %q", p)
	}
	b.Pusti()
	if p := PosaoUTijeku(baza); p != "" {
		t.Errorf("nakon puštanja javljen posao %q", p)
	}
	b.Pusti()
	var nema *Brava
	nema.Pusti()
}

// Gradnja i micanje ne upisuju tko ih je pokrenuo. Poruka o zauzetoj arhivi
// i opis preuzete brave tada nemaju prazno mjesto ni zagradu koja počinje
// zarezom, a s upisanim imenom ono stoji na početku zagrade. Brava koja nije
// od danas nosi i datum: ostavio ju je posao koji je možda odavno prekinut.
func TestPorukaBrave(t *testing.T) {
	danas, ranije := time.Now(), time.Date(2026, 11, 5, 6, 48, 25, 0, time.Local)
	sat := danas.Format("15:04:05")
	for _, tc := range []struct {
		tko               string
		od                time.Time
		zauzeto, preuzeto string
	}{
		{"", danas, "arhiva je zauzeta: gradnja letve proba (pokrenuo pid 1 u " + sat + ")",
			"gradnja letve proba (pid 1, od " + sat + ")"},
		{"cop-osijek-node", danas, "arhiva je zauzeta: gradnja letve proba (cop-osijek-node, pokrenuo pid 1 u " + sat + ")",
			"gradnja letve proba (cop-osijek-node, pid 1, od " + sat + ")"},
		{"", ranije, "arhiva je zauzeta: gradnja letve proba (pokrenuo pid 1, 5. 11. 2026. u 06:48:25)",
			"gradnja letve proba (pid 1, od 5. 11. 2026. u 06:48:25)"},
	} {
		z := &Zauzeto{Sto: "gradnja letve proba", Tko: tc.tko, PID: 1, Od: tc.od}
		if z.Error() != tc.zauzeto {
			t.Errorf("zauzeto, tko %q: %q", tc.tko, z.Error())
		}
		b := &Brava{preuzeta: &stanjeBrave{Sto: "gradnja letve proba", Tko: tc.tko, PID: 1, Od: tc.od}}
		if _, opis := b.Preuzeta(); opis != tc.preuzeto {
			t.Errorf("preuzeto, tko %q: %q", tc.tko, opis)
		}
	}
}
