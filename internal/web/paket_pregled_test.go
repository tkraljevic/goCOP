package web

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"

	"github.com/google/uuid"
)

func probniPaket() PaketData {
	return PaketData{
		CurrentUser: &models.User{FullName: "P"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Station:     models.Station{ID: uuid.New(), Name: "Batina", Code: "batina"},
		Kljuc:       "abc123",
		Manifest: arhiva.Manifest{Inacica: 1, Letva: "batina", Izdanje: 2,
			Nastalo: time.Now(), Izdao: "cop-osijek-node",
			Otisak: "a7edfb39f1f4c8b2", Nizova: 16, Zapisa: 933686,
			Od: "1901-01-01", Do: "2026-09-07"},
	}
}

// Ugradnja briše nizove koje paket nosi, pa se prije potvrde mora vidjeti što
// odlazi. Tiho zamijenjena povijest je gubitak koji nitko ne primijeti dok ne
// zatreba stara brojka.
func TestPregledPaketaKazeStoOdlazi(t *testing.T) {
	pd := probniPaket()
	pd.Zateceno = &models.StanjeLetve{Nizova: 16, Zapisa: 921004,
		Od: "1901-01-01", Do: "2025-12-31"}
	pd.Odlazi = &arhiva.Odlazak{
		Zamjena: []arhiva.OdlazeciNiz{{Izvor: "cop", Velicina: "vodostaj", Vrsta: "satni", Zapisa: 800000},
			{Izvor: "hv-uzivo", Velicina: "vodostaj", Vrsta: "satni", Zapisa: 15002}},
		Micanje: []arhiva.OdlazeciNiz{{Izvor: "his2000", Velicina: "vodostaj", Vrsta: "satni", Zapisa: 1000}}}
	pd.Manifest.Maknuto = []arhiva.MaknutaSkupina{{Izvor: "his2000", Velicina: "vodostaj", Vrsta: "satni",
		Maknuto: "2026-12-15T08:00:00Z"}}
	html := iscrtaj(t, "paket_pregled.html", pd)

	for _, want := range []string{
		"933.686",       // što paket nosi
		"921.004",       // što arhiva drži
		"815.002",       // što odlazi
		"briše 815.002", // bez uljepšavanja
		"u 2 niza",      // koliko nizova
		"hv-uzivo",      // koji: i vlastiti niz koji paket nosi
		"Paket nosi te izvore i zamjenjuje ih cijele",
		"negdje u mreži", // popis nije nužno s računala izdavatelja
		"briše još 1 niz</strong>",
		"koji je stigao paketom",
		"je namjerno maknut:",
		"(vodostaj, satni).",
		"Nizovi izvora koje paket ne nosi ostaju",
		"Ugradi historijat",
		"Odustani",
		"abc123", // ključ pripreme putuje u potvrdu
	} {
		if !strings.Contains(html, want) {
			t.Errorf("pregled nema %q", want)
		}
	}
	if strings.Contains(html, "2025..") {
		t.Error("dvostruka točka iza datuma")
	}

	// ništa ne odlazi, ili se ne da izračunati
	pd.Odlazi = &arhiva.Odlazak{}
	if html := iscrtaj(t, "paket_pregled.html", pd); !strings.Contains(html, "ne briše nijedan niz") {
		t.Error("ne kaže da ništa ne odlazi")
	}
	// odlazi samo ono što je maknuto, a popis je stigao prije
	pd.Manifest.Maknuto = nil
	pd.Odlazi = &arhiva.Odlazak{Micanje: []arhiva.OdlazeciNiz{{Izvor: "his2000", Velicina: "vodostaj", Vrsta: "satni"},
		{Izvor: "dhmz", Velicina: "vodostaj", Vrsta: "dnevni"}}}
	html = iscrtaj(t, "paket_pregled.html", pd)
	if strings.Contains(html, "ne briše nijedan niz") || strings.Contains(html, "briše još") {
		t.Error("uz same maknute nizove pregled govori o zamjeni")
	}
	for _, want := range []string{"briše 2 niza</strong>", "koja su stigla paketom", "su namjerno maknuta:",
		"(vodostaj, dnevni)."} {
		if !strings.Contains(html, want) {
			t.Errorf("pregled maknutih nizova nema %q", want)
		}
	}
	pd.Odlazi = nil
	if html := iscrtaj(t, "paket_pregled.html", pd); !strings.Contains(html, "briše i zamjenjuje") {
		t.Error("bez izračuna ne kaže da se nošeni nizovi brišu")
	}

	// prazna arhiva: nema što izgubiti, i to se kaže
	pd.Zateceno = nil
	prazna := iscrtaj(t, "paket_pregled.html", pd)
	if strings.Contains(prazna, "briše i zamjenjuje") {
		t.Error("prijeti brisanjem ondje gdje ništa ne postoji")
	}
	if !strings.Contains(prazna, "ne odlazi nijedan zapis") {
		t.Error("ne kaže da se ništa ne gubi")
	}
}

// Paket za drugu letvu ne smije se ugraditi na otvorenoj: ugradnja briše
// nizove koje paket nosi, pa bi promašaj obrisao tuđu povijest.
func TestPaketZaDruguLetvuSeNeNudiNaUgradnju(t *testing.T) {
	pd := probniPaket()
	pd.Manifest.Letva = "vukovar"
	pd.DrugaLetva = true
	html := iscrtaj(t, "paket_pregled.html", pd)

	if !strings.Contains(html, "Ovaj paket je za letvu vukovar.") || !strings.Contains(html, "Nije ugrađen") {
		t.Error("ne kaže da je paket za drugu letvu")
	}
	if strings.Contains(html, "Ugradi historijat") {
		t.Error("nudi ugradnju paketa za drugu letvu")
	}
}

// Pokvarena datoteka daje razumljivu poruku, ne praznu stranicu.
func TestPokvarenPaketDajePoruku(t *testing.T) {
	pd := probniPaket()
	pd.Greska = "otisak se ne poklapa: paket kaže a7edfb39f1f4…, izračunato 91c78d2ab001…"
	html := iscrtaj(t, "paket_pregled.html", pd)

	if !strings.Contains(html, "otisak se ne poklapa") {
		t.Error("greška se ne vidi")
	}
	if strings.Contains(html, "Ugradi historijat") {
		t.Error("nudi ugradnju pokvarenog paketa")
	}
	if !strings.Contains(html, "Natrag na historijat") {
		t.Error("nema izlaza sa stranice")
	}
}

// Paket letve istog naziva uz drukčija velika i mala slova je paket druge
// letve; paket iste letve nije.
func TestPaketDrugeLetve(t *testing.T) {
	for _, p := range []struct {
		uPaketu, letva string
		druga          bool
	}{
		{"batina", "batina", false},
		{"BATINA", "batina", true},
		{"vukovar", "batina", true},
	} {
		if got := drugaLetva(p.uPaketu, p.letva); got != p.druga {
			t.Errorf("%s uz %s: %v", p.uPaketu, p.letva, got)
		}
	}
}
