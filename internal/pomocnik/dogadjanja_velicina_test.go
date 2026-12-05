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

// zidDugihRedaka su Događanja s dugim izmišljenim retcima, najnoviji prvi,
// sa straničenjem kao zid: Prije je oznaka zadnjeg prikazanog retka.
// Prebroji broji najvise, pa javlja nepotpuno kad redaka ima više.
type zidDugihRedaka struct {
	redaka, tekst, najvise int
	pozivi                 *int
	greskaU                int // poziv Zadnji (od 1) koji javlja grešku
}

func oznakaRetka(i int) string { return fmt.Sprintf("019a0000-0000-7000-8000-%012d", i) }

func (z zidDugihRedaka) Zadnji(_ context.Context, _ *models.UserPermissions, f service.FiltarZida) ([]service.Dogadjaj, string, error) {
	*z.pozivi++
	if *z.pozivi == z.greskaU {
		return nil, "", errIzmisljena
	}
	od := 0
	if f.Prije != "" {
		for od < z.redaka && oznakaRetka(od) != f.Prije {
			od++
		}
		od++
	}
	var out []service.Dogadjaj
	kad := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	for i := od; i < z.redaka && len(out) < f.Limit; i++ {
		out = append(out, service.Dogadjaj{VersionID: oznakaRetka(i), Modul: "obrana", Naslov: "Izmišljeni upis",
			Tekst: strings.Repeat("izmišljeni tekst ", z.tekst), Tko: "Ana Anić", Kad: kad.Add(-time.Duration(i) * time.Minute),
			Link: "/dionice/izmisljena"})
	}
	if len(out) == 0 || od+len(out) >= z.redaka {
		return out, "", nil
	}
	return out, out[len(out)-1].VersionID, nil
}

func (z zidDugihRedaka) Prebroji(context.Context, *models.UserPermissions, service.FiltarZida) (int, bool, error) {
	return min(z.redaka, z.najvise), z.redaka <= z.najvise, nil
}

// sadDogadjanja je izmišljeni trenutak upita, dan najnovijeg retka, pa
// poziv uz retke dopiše i dan riječima
func sadDogadjanja() time.Time { return time.Date(2026, 3, 10, 13, 0, 0, 0, time.UTC) }

// dogadjanja zove list_events i vraća odgovor i njegovu veličinu u JSON-u
// kakav ide modelu, s danima
func dogadjanja(t *testing.T, z zidDugihRedaka, ulaz string) (OdgovorDogadjanja, int) {
	t.Helper()
	k := korisnik("rukovoditelj", false, rukovoditeljPodrucja())
	rez, err := IzvoriRegistara{Zid: z, Moduli: lazneVidljivosti{}, Sat: sadDogadjanja}.listEvents(context.Background(), k, json.RawMessage(ulaz))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(rez)
	if err != nil {
		t.Fatal(err)
	}
	return rez.(OdgovorDogadjanja), len(uzDane(b, sadDogadjanja()))
}

// Dvjesto dugih redaka Događanja ne stane u granicu: list_events vrati
// najnovije koji stanu, truncated, napomenu o straničenju i next iza
// zadnjeg prikazanog, pa iduća stranica nastavlja bez rupe.
func TestListEventsStaneUGranicu(t *testing.T) {
	z := zidDugihRedaka{redaka: 200, tekst: 30, najvise: 10000, pozivi: new(int)}
	prva, velicina := dogadjanja(t, z, `{"limit":200}`)
	n := len(prva.Events)
	if !prva.Truncated || n == 0 || n >= 200 || velicina > najviseBajtovaDogadjaja || prva.Total != 200 {
		t.Fatalf("prva stranica: %d događaja, %d bajtova, total %d, truncated %v", n, velicina, prva.Total, prva.Truncated)
	}
	if prva.Next != oznakaRetka(n-1) || !strings.Contains(prva.Note, fmt.Sprintf("Prikazano je %d najnovijih od 200 ", n)) ||
		!strings.Contains(prva.Note, "before jednakim next") {
		t.Errorf("next %q, napomena %q", prva.Next, prva.Note)
	}
	druga, _ := dogadjanja(t, z, `{"limit":200,"before":"`+prva.Next+`"}`)
	if len(druga.Events) == 0 || !druga.Events[0].At.Equal(prva.Events[n-1].At.Add(-time.Minute)) {
		t.Errorf("druga stranica ne nastavlja iza prve: %+v", druga.Events[:min(1, len(druga.Events))])
	}
	// na kasnijoj stranici prikazani nisu najnoviji: napomena kaže samo koliko
	if zeli := fmt.Sprintf("Prikazano je %d događaja; za starije pozovi s before jednakim next.", len(druga.Events)); !druga.Truncated || druga.Note != zeli {
		t.Errorf("napomena druge stranice %q, želim %q", druga.Note, zeli)
	}

	// brojanje stalo na granici: napomena kaže najmanje
	z = zidDugihRedaka{redaka: 300, tekst: 30, najvise: 250, pozivi: new(int)}
	if vise, _ := dogadjanja(t, z, `{"limit":200}`); !vise.Truncated || !vise.TotalAtLeast || !strings.Contains(vise.Note, "od najmanje 250 ") {
		t.Errorf("nepotpuno brojanje: %q", vise.Note)
	}
	// kratki redci stanu: bez truncated i bez napomene
	z = zidDugihRedaka{redaka: 200, tekst: 1, najvise: 10000, pozivi: new(int)}
	if kratki, _ := dogadjanja(t, z, `{"limit":200}`); kratki.Truncated || len(kratki.Events) != 200 || kratki.Note != "" {
		t.Errorf("kratki redci: %d, %v, %q", len(kratki.Events), kratki.Truncated, kratki.Note)
	}
	// greška zida kad se stranica čita ponovno
	z = zidDugihRedaka{redaka: 200, tekst: 30, najvise: 10000, pozivi: new(int), greskaU: 2}
	k := korisnik("rukovoditelj", false, rukovoditeljPodrucja())
	if _, err := (IzvoriRegistara{Zid: z, Moduli: lazneVidljivosti{}, Sat: sadDogadjanja}).listEvents(context.Background(), k, json.RawMessage(`{"limit":200}`)); err == nil {
		t.Error("greška ponovnog čitanja nije javljena")
	}
	if savjetSuzenja("list_events") == savjetSuzenja("get_station") {
		t.Error("list_events nema svoj savjet")
	}
}
