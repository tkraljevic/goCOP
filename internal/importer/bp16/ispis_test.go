package bp16

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Pregled i uvoz daju iste brojeve, pa prvi redak kaže što je od toga
// dvoga. Tablica po letvi pokazuje kamo ide koji naziv iz BP16, koliko ih je,
// od kada do kada i u kojem rasponu. Prije su pregled i uvoz ispisali do
// slova isti redak, bez ijedne letve.
func TestIspisUvozaOcitanja(t *testing.T) {
	_, deps := registarLetvi(t)
	ctx := context.Background()
	deps.StvoriObjekte = true
	src := evidencijaLetvi()
	src.zbirke["vodostaji_na_crpnim_stanicama"] = raw(
		`{"id":1,"crpna_stanica":1,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":120}`,
		`{"id":2,"crpna_stanica":1,"datum":"2025-05-02","vrijeme":"07:00:00","vodostaj":-15}`,
		`{"id":3,"crpna_stanica":1,"datum":"2025-05-20","vrijeme":"07:00:00","vodostaj":80}`,
		`{"id":4,"crpna_stanica":1,"datum":"2025-07-01","vrijeme":"07:00:00","vodostaj":99999}`,
		`{"id":5,"crpna_stanica":1,"datum":"2025-07-02","vrijeme":"07:00:00","stanje_cs":"mirovanje"}`,
		`{"id":6,"crpna_stanica":5,"datum":"2025-07-02","vrijeme":"07:00:00","vodostaj":7}`)
	pregled := deps
	pregled.DryRun = true
	suho, err := Run(ctx, src, pregled)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(suho.Ispis(), "Vodostaji bez letve: CS Sama (unutarnja strana): 1\nUpozorenje: dok ima vodostaja bez letve, upis neće krenuti.") {
		t.Errorf("pregled ne najavi da upis staje:\n%s", suho.Ispis())
	}
	deps.BezLetve = true
	rep, err := Run(ctx, src, deps)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rep.Ispis(), "Vodostaji bez letve: CS Sama (unutarnja strana): 1\nPreskočeno") {
		t.Errorf("uvoz:\n%s", rep.Ispis())
	}
	if !strings.HasPrefix(suho.Ispis(), "PREGLED, ništa nije upisano. Vodostaji iz BP16. Za upis ponovi naredbu s -upisi.\npročitano 8, za upis 6,") {
		t.Errorf("pregled:\n%s", suho.Ispis())
	}
	if !strings.HasPrefix(rep.Ispis(), "UPISANO. Vodostaji iz BP16.\npročitano 8, upisano 6,") {
		t.Errorf("uvoz:\n%s", rep.Ispis())
	}
	for _, redak := range []string{
		"NAZIV U BP16 | LETVA U goCOP-u | PROČITANO | VEĆ POSTOJI | ISTI TRENUTAK | OBRISANO | KRIVO | ZA UPIS | OD – DO | NAJMANJE – NAJVIŠE",
		"CS Probni | zapisi bez vodostaja | 1 | 0 | 0 | 0 | 0 | 1 | 2. 7. 2025. – 2. 7. 2025. | –",
		"CS Probni (unutarnja strana) | CS Probni [cs-probni-letva] | 4 | 0 | 0 | 0 | 0 | 3 | 2. 5. 2025. – 1. 6. 2025. | -15 do 120 cm",
		"CS Sama (unutarnja strana) | NEMA LETVE, ne upisuje se | 1 | 0 | 0 | 0 | 0 | 0 | – | –",
		"Dunav - Budapest (HU) | Budapest (HU) [budapest], NOVA | 1 | 0 | 0 | 0 | 0 | 1 | 1. 6. 2025. – 1. 6. 2025. | 400 do 400 cm",
		"Ustava Kopačevo (nizvodno) | Ustava Kopačevo (nizvodno) [kopacevo-niz] | 1 | 0 | 0 | 0 | 0 | 1 | 1. 6. 2025. – 1. 6. 2025. | 90 do 90 cm",
	} {
		if !imaRedak(suho.Ispis(), redak) {
			t.Errorf("u pregledu nema retka %q:\n%s", redak, suho.Ispis())
		}
	}
	for _, redak := range []string{
		"Preskočeno, nije u goCOP-u: ustava 77, bez naziva u BP16: 1", "Nova letva u goCOP-u: Budapest (HU)",
		"Nov objekt u goCOP-u: bp16-cs-sama (bez letve)",
	} {
		if !strings.Contains(suho.Ispis(), redak+"\n") {
			t.Errorf("u pregledu nema %q:\n%s", redak, suho.Ispis())
		}
	}
	// ponovljeni uvoz: isti retci, sve već postoji
	if rep, err = Run(ctx, src, deps); err != nil || !imaRedak(rep.Ispis(), "CS Probni | zapisi bez vodostaja | 1 | 1 | 0 | 0 | 0 | 0 | – | –") {
		t.Errorf("ponovljeni uvoz: %v\n%s", err, rep.Ispis())
	}
}

// imaRedak traži redak tablice; stupci su razdvojeni s „ | ”
func imaRedak(ispis, redak string) bool {
	stupci := strings.Split(redak, " | ")
	for _, r := range strings.Split(ispis, "\n") {
		if strings.Join(strings.Fields(r), " ") == strings.Join(stupci, " ") {
			return true
		}
	}
	return false
}

// Obilasci i prijave ispišu koliko zapisa ide kojoj osobi i kojem području,
// a pregled obilazaka i koliko bi listova otvorio. Prije je pisao nulu.
func TestIspisObilazakaIPrijava(t *testing.T) {
	ctx := context.Background()
	d := &lazniDnevnik{}
	deps := depsJednogObilaska(t, d)
	src := dvaObilaska()
	src.zbirke["vrijeme_za_list"] = raw(`{"datum":"2025-05-10","vrijeme_opisno":"Sunčano"}`)
	pregled := deps
	pregled.DryRun = true
	suho, err := RunObilasci(ctx, src, pregled)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := RunObilasci(ctx, src, deps)
	if err != nil {
		t.Fatal(err)
	}
	if suho.Listova != 1 || rep.Listova != 1 || suho.VrijemeIzEvidencije != 1 || rep.VrijemeIzEvidencije != 1 {
		t.Errorf("listova u pregledu %d, u uvozu %d", suho.Listova, rep.Listova)
	}
	osoba := rep.PoOsobi()[0]
	redak := fmt.Sprintf("%s | BP %d | 0 | 2 | 10. 5. 2025. – 10. 5. 2025.", osoba.Ime, osoba.Podrucje)
	if !strings.HasPrefix(suho.Ispis(), "PREGLED, ništa nije upisano. Obilasci iz BP16.") || !imaRedak(suho.Ispis(), redak) || !imaRedak(rep.Ispis(), redak) ||
		!strings.HasPrefix(rep.Ispis(), "UPISANO. Obilasci iz BP16.\n2 obilazaka: 2 upisano,") {
		t.Errorf("pregled:\n%s\nuvoz:\n%s", suho.Ispis(), rep.Ispis())
	}
	// list dana već postoji, pa ga novi obilazak ne otvara
	src.zbirke["evidencije_obilaska"] = append(src.zbirke["evidencije_obilaska"], json.RawMessage(
		`{"id_obilasci":3,"status":"arhivirano","dodijeljeno":"u-1","datum":"2025-05-10","opis_aktivnosti":"Obilazak ustave"}`))
	if suho, err = RunObilasci(ctx, src, pregled); err != nil || suho.Listova != 0 || suho.Upisano != 1 || suho.Postoje != 2 {
		t.Errorf("pregled dopune: %+v, %v", suho, err)
	}
	d.greska = "zadan"
	if _, err = RunObilasci(ctx, src, pregled); err == nil || err.Error() != "obilazak 3: list dana: baza zaključana" {
		t.Errorf("pregled uz grešku baze: %v", err)
	}

	p := PrijaveReport{Ukupno: 1, Upisano: 1, DryRun: true, Nepoznati: map[string]int{"Netko Nepoznat": 2}, Upozorenja: []string{"zbirka vode je prazna"}, osobe: poOsobi{}}
	p.osobe.redak("Marko Markić", 34).Postoji = 3
	p.osobe.redak("Marko Markić", 16).Novo.dodaj(time.Date(2025, 5, 10, 0, 0, 0, 0, models.Zagreb))
	for _, r := range []string{"Marko Markić | BP 16 | 0 | 1 | 10. 5. 2025. – 10. 5. 2025.", "Marko Markić | BP 34 | 3 | 0 | –", "Preskočeno: Netko Nepoznat: 2", "Upozorenje: zbirka vode je prazna"} {
		if !imaRedak(p.Ispis(), r) {
			t.Errorf("prijave nemaju %q:\n%s", r, p.Ispis())
		}
	}
	if s := (PrijaveReport{}).Ispis(); strings.Contains(s, "OSOBA") {
		t.Errorf("prazna tablica: %s", s)
	}
}

// Dnevnici ispišu upise po dnevniku, nove lokacije i upise bez upisivača.
func TestIspisDnevnika(t *testing.T) {
	r := JournalReport{Records: 3, DryRun: true, NoUser: 2, PerYear: map[string]int{"A.03 2025": 1, "A.02 2025": 2}, NewLocations: []string{"Kanal Probni"}, Upozorenja: []string{"zbirka vode je prazna"}}
	if s := r.Ispis(); !strings.HasPrefix(s, "PREGLED, ništa nije upisano. Dnevnici održavanja iz BP16. Za upis ponovi naredbu s -upisi.\n3 zapisa") ||
		!strings.HasSuffix(s, "\nNovih upisa po dnevniku: A.02 2025: 2\nNovih upisa po dnevniku: A.03 2025: 1\nNova lokacija: Kanal Probni\nUpisa bez poznatog upisivača: 2\nUpozorenje: zbirka vode je prazna\n") {
		t.Errorf("ispis:\n%s", s)
	}
}
