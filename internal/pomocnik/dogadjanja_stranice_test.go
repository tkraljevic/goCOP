package pomocnik

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// zidRijetkih je knjiga od duljina verzija u kojoj su događaji samo na
// mjestima iz na, najnoviji prvi. Jedno čitanje zida pregleda najviše
// prozor verzija, kao pravi zid (20 komada po 200), a brojanje sve.
type zidRijetkih struct {
	duljina, prozor int
	na              []int
}

func oznakaVerzije(i int) string { return fmt.Sprintf("019a0000-0000-7000-9000-%012d", i) }

func (z zidRijetkih) Zadnji(_ context.Context, _ *models.UserPermissions, f service.FiltarZida) ([]service.Dogadjaj, string, error) {
	od := 0
	if f.Prije != "" {
		_, _ = fmt.Sscanf(f.Prije[len(f.Prije)-12:], "%d", &od) // oznaku je sastavio oznakaVerzije
		od++
	}
	var out []service.Dogadjaj
	i := od
	for ; i < z.duljina && i < od+z.prozor && len(out) < f.Limit; i++ {
		for _, p := range z.na {
			if p == i {
				out = append(out, service.Dogadjaj{VersionID: oznakaVerzije(i), Modul: "dnevnik", Naslov: "Izmišljeni upis",
					Tko: "Ana Anić", Kad: time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC).Add(-time.Duration(i) * time.Second)})
			}
		}
	}
	if i >= z.duljina {
		return out, "", nil
	}
	return out, oznakaVerzije(i - 1), nil
}

func (z zidRijetkih) Prebroji(context.Context, *models.UserPermissions, service.FiltarZida) (int, bool, error) {
	return len(z.na), true, nil
}

func listajRijetke(t *testing.T, z zidRijetkih, ulaz string) OdgovorDogadjanja {
	t.Helper()
	k := korisnik("rukovoditelj", false, rukovoditeljPodrucja())
	rez, err := IzvoriRegistara{Zid: z, Moduli: lazneVidljivosti{}, Sat: sadDogadjanja}.listEvents(context.Background(), k, json.RawMessage(ulaz))
	if err != nil {
		t.Fatal(err)
	}
	return rez.(OdgovorDogadjanja)
}

// Uvoz prijepisa ostavi u knjizi tisuće verzija koje nisu događaji. Prije
// je jedno čitanje zida završilo prije prvog događaja, pa je total bio 11,
// a popis prazan (uzivo16). Sad stranica čita dalje i vrati svih 11.
func TestListEventsCitaIzaPraznogProzora(t *testing.T) {
	z := zidRijetkih{duljina: 9000, prozor: 4000}
	for i := 0; i < 11; i++ {
		z.na = append(z.na, 5000+i*100)
	}
	odg := listajRijetke(t, z, `{}`)
	if odg.Total != 11 || len(odg.Events) != 11 || odg.Next != "" || odg.Note != "" {
		t.Errorf("total %d, događaja %d, next %q, napomena %q", odg.Total, len(odg.Events), odg.Next, odg.Note)
	}
}

// 120 događaja, po 50 na stranici: svaka stranica s before nastavlja iza
// prethodne, bez ponavljanja i bez rupe, a napomena kaže kako do starijih.
func TestListEventsStraniceDoKraja(t *testing.T) {
	z := zidRijetkih{duljina: 30000, prozor: 4000}
	for i := 0; i < 120; i++ {
		z.na = append(z.na, i*200)
	}
	vidjeni, before := map[string]bool{}, ""
	for stranica := 1; ; stranica++ {
		ulaz := `{}`
		if before != "" {
			ulaz = `{"before":"` + before + `"}`
		}
		odg := listajRijetke(t, z, ulaz)
		if odg.Total != 120 {
			t.Fatalf("stranica %d: total %d", stranica, odg.Total)
		}
		for _, d := range odg.Events {
			k := d.At.String()
			if vidjeni[k] {
				t.Fatalf("stranica %d ponavlja %s", stranica, k)
			}
			vidjeni[k] = true
		}
		if odg.Next == "" {
			break
		}
		if len(odg.Events) != 50 || !strings.Contains(odg.Note, "before jednakim next") {
			t.Fatalf("stranica %d: %d događaja, napomena %q", stranica, len(odg.Events), odg.Note)
		}
		before = odg.Next
		if stranica > 5 {
			t.Fatal("straničenje ne završava")
		}
	}
	if len(vidjeni) != 120 {
		t.Errorf("kroz stranice viđeno %d od 120", len(vidjeni))
	}
}

// Kad ni pet čitanja ne stigne do kraja razdoblja, alat vrati što je
// našao, next za nastavak i napomenu; nastavci dođu do ostalih.
func TestListEventsDalekiDogadjaji(t *testing.T) {
	z := zidRijetkih{duljina: 60000, prozor: 4000, na: []int{100, 50000}}
	odg := listajRijetke(t, z, `{}`)
	if len(odg.Events) != 1 || odg.Next == "" || odg.Total != 2 || !strings.Contains(odg.Note, "before jednakim next") {
		t.Fatalf("prva: %d događaja, next %q, total %d, napomena %q", len(odg.Events), odg.Next, odg.Total, odg.Note)
	}
	nadjeno, next := 1, odg.Next
	for i := 0; i < 5 && next != ""; i++ {
		dalje := listajRijetke(t, z, `{"before":"`+next+`"}`)
		nadjeno, next = nadjeno+len(dalje.Events), dalje.Next
	}
	if nadjeno != 2 || next != "" {
		t.Errorf("nastavkom nađeno %d od 2, next %q", nadjeno, next)
	}
}

// Prazna stranica s next kaže da ima još, a ne „Prikazano je 0”; uz
// brojanje koje je stalo na granici napomena kaže da total nije točan zbroj
func TestNapomenaDogadjanjaPraznaINajmanje(t *testing.T) {
	prazna := napomenaDogadjanja(OdgovorDogadjanja{Total: 40, Next: "x"}, false)
	if prazna != "Na ovoj stranici nema događaja, ali ima ih još. Pozovi ponovno s istim upitom i before jednakim next." {
		t.Errorf("prazna: %q", prazna)
	}
	n := napomenaDogadjanja(OdgovorDogadjanja{Total: 500, TotalAtLeast: true, Events: make([]DogadjajJa, 3), Next: "x"}, false)
	if n != "Prikazano je 3 događaja; za starije pozovi ponovno s istim upitom i before jednakim next. Brojanje je stalo kod 500: total je najmanji broj događaja, a ne točan zbroj." {
		t.Errorf("najmanje: %q", n)
	}
	if n := napomenaDogadjanja(OdgovorDogadjanja{Total: 0, TotalAtLeast: true}, false); n == "" || strings.Contains(n, "Brojanje") {
		t.Errorf("prazno bez stranica: %q", n)
	}
}
