package service

import (
	"context"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Testovi OrgService.SaveSector i OrgService.SaveArea: tko smije upisati sektor
// i branjeno područje, provjera polja, nov zapis na zauzetoj oznaci, izmjena
// zapisa kojeg nema i greške baze. Podaci su izmišljeni, na istoj okolini kao
// testovi firmi: sektori F i E, područja 41, 42 i 43.

func TestSpremiSektorOdbijeno(t *testing.T) {
	o := novaOkolinaFirmi(t)
	ctx := context.Background()
	for _, s := range []struct {
		ime    string
		perms  *models.UserPermissions
		sektor models.Sector
		novi   bool
		greska string
	}{
		{"bez prava", nil, models.Sector{ID: "G", Name: "Sektor G"}, true, "uređivanje sektora dopušteno je samo globalnom administratoru"},
		{"uprava sektora", firmeSektorF, models.Sector{ID: "F", Name: "Sektor F"}, false, "uređivanje sektora dopušteno je samo globalnom administratoru"},
		{"prazna oznaka", firmeGlobalni, models.Sector{ID: "  ", Name: "Sektor G"}, true, "oznaka sektora je slovo ili kratka riječ velikim slovima"},
		{"oznaka s razmakom", firmeGlobalni, models.Sector{ID: "novi sektor", Name: "Sektor G"}, true, "oznaka sektora je slovo ili kratka riječ velikim slovima"},
		{"oznaka počinje brojkom", firmeGlobalni, models.Sector{ID: "1G", Name: "Sektor G"}, true, "oznaka sektora je slovo ili kratka riječ velikim slovima"},
		{"oznaka preduga", firmeGlobalni, models.Sector{ID: strings.Repeat("G", 21), Name: "Sektor G"}, true, "oznaka sektora je slovo ili kratka riječ velikim slovima"},
		{"bez naziva", firmeGlobalni, models.Sector{ID: "G", Name: "   "}, true, "naziv jedinice je obavezan"},
		{"nov na zauzetoj oznaci", firmeGlobalni, models.Sector{ID: " f ", Name: "Drugi F"}, true, "sektor F već postoji"},
		{"izmjena nepostojećeg", firmeGlobalni, models.Sector{ID: "G", Name: "Sektor G"}, false, "sektor G ne postoji"},
	} {
		sektor := s.sektor
		err := o.svc.SaveSector(ctx, s.perms, &sektor, s.novi)
		if err == nil || !strings.Contains(err.Error(), s.greska) {
			t.Errorf("%s: očekivano „%s”, dobiveno %v", s.ime, s.greska, err)
		}
		if d := o.zadnjiDogadjaj(); d != "" {
			t.Errorf("%s: odbijeno spremanje objavilo je događaj %q", s.ime, d)
		}
	}
	if n := o.brojRedaka(t, "sectors"); n != 2 {
		t.Errorf("odbijena spremanja ostavila su %d sektora, očekivano 2", n)
	}
	f, err := o.svc.GetSector(ctx, "F")
	if err != nil || f == nil || f.Name != "Sektor F" {
		t.Errorf("odbijeno spremanje promijenilo je sektor F: %+v, %v", f, err)
	}
}

// Oznaka se sprema velikim slovima i bez razmaka oko polja; razina koja nije 1
// postaje 2. Izmjena prepisuje postojeći sektor, a oba spremanja objave događaj.
func TestSpremiSektorNoviIIzmjena(t *testing.T) {
	o := novaOkolinaFirmi(t)
	ctx := context.Background()
	novi := &models.Sector{ID: " direkcija-2 ", Name: "  Krovna jedinica  ", VgoName: " VGO Primjerovo ", CenterCop: " COP Primjerovo ", Level: 1}
	if err := o.svc.SaveSector(ctx, firmeGlobalni, novi, true); err != nil {
		t.Fatal(err)
	}
	if d := o.zadnjiDogadjaj(); d != "organization_changed:Sektor DIREKCIJA-2: Krovna jedinica:DIREKCIJA-2" {
		t.Errorf("događaj nakon novog sektora: %q", d)
	}
	upisan, err := o.svc.GetSector(ctx, "direkcija-2")
	if err != nil || upisan == nil {
		t.Fatalf("novi sektor nije upisan: %v", err)
	}
	if upisan.ID != "DIREKCIJA-2" || upisan.Name != "Krovna jedinica" || upisan.VgoName != "VGO Primjerovo" || upisan.CenterCop != "COP Primjerovo" || upisan.Level != 1 {
		t.Errorf("novi sektor upisan kao %+v", *upisan)
	}

	for _, razina := range []int{0, 2, 7} {
		izmjena := &models.Sector{ID: "f", Name: "Sektor F, novi naziv", Phone: "031/000-020", Level: razina}
		if err := o.svc.SaveSector(ctx, firmeGlobalni, izmjena, false); err != nil {
			t.Fatalf("razina %d: %v", razina, err)
		}
		if izmjena.Level != 2 {
			t.Errorf("razina %d spremljena kao %d, očekivano 2", razina, izmjena.Level)
		}
	}
	if d := o.zadnjiDogadjaj(); d != "organization_changed:Sektor F: Sektor F, novi naziv:F" {
		t.Errorf("događaj nakon izmjene sektora: %q", d)
	}
	f, err := o.svc.GetSector(ctx, "F")
	if err != nil || f == nil {
		t.Fatalf("sektor F nije pročitan: %v", err)
	}
	// Izmjena prepisuje sva polja: VGO i centar iz prvog upisa više ne stoje
	if f.Name != "Sektor F, novi naziv" || f.Phone != "031/000-020" || f.VgoName != "" || f.CenterCop != "" || f.Level != 2 {
		t.Errorf("izmijenjeni sektor F: %+v", *f)
	}
	if n := o.brojRedaka(t, "sectors"); n != 3 {
		t.Errorf("u bazi je %d sektora, očekivano 3", n)
	}
	if n := o.brojVerzija(t, "sectors"); n != 4 {
		t.Errorf("u knjizi su %d verzije sektora, očekivano 4 (jedan nov i tri izmjene)", n)
	}
}

func TestSpremiSektorGreskeBaze(t *testing.T) {
	ctx := context.Background()
	for _, s := range []struct{ ime, kvar, greska string }{
		{"čitanje sektora", `ALTER TABLE sectors RENAME TO sektori_stari`, "no such table: sectors"},
		{"upis sektora", `CREATE TRIGGER bez_upisa BEFORE INSERT ON sectors BEGIN SELECT RAISE(ABORT, 'upis zabranjen'); END`, "upis sektora G: constraint failed: upis zabranjen"},
	} {
		o := novaOkolinaFirmi(t)
		if _, err := o.baza.Exec(s.kvar); err != nil {
			t.Fatal(err)
		}
		err := o.svc.SaveSector(ctx, firmeGlobalni, &models.Sector{ID: "G", Name: "Sektor G"}, true)
		if err == nil || !strings.Contains(err.Error(), s.greska) {
			t.Errorf("%s: očekivano „%s”, dobiveno %v", s.ime, s.greska, err)
		}
		if d := o.zadnjiDogadjaj(); d != "" {
			t.Errorf("%s: neuspjelo spremanje objavilo je događaj %q", s.ime, d)
		}
	}
}

func TestSpremiPodrucjeOdbijeno(t *testing.T) {
	o := novaOkolinaFirmi(t)
	ctx := context.Background()
	for _, s := range []struct {
		ime      string
		perms    *models.UserPermissions
		podrucje models.Area
		novo     bool
		greska   string
	}{
		{"bez prava", nil, models.Area{ID: 44, SectorID: "F", Name: "Mali sliv Novi"}, true, "uređivanje branjenih područja dopušteno je samo globalnom administratoru"},
		{"uprava područja", firmePodrucje41, models.Area{ID: 41, SectorID: "F", Name: "Mali sliv Primjerica"}, false, "uređivanje branjenih područja dopušteno je samo globalnom administratoru"},
		{"broj nula", firmeGlobalni, models.Area{SectorID: "F", Name: "Mali sliv Novi"}, true, "broj branjenog područja je obavezan i veći od nule"},
		{"negativan broj", firmeGlobalni, models.Area{ID: -3, SectorID: "F", Name: "Mali sliv Novi"}, true, "broj branjenog područja je obavezan i veći od nule"},
		{"bez naziva", firmeGlobalni, models.Area{ID: 44, SectorID: "F", Name: "  "}, true, "naziv branjenog područja je obavezan"},
		{"nepoznat sektor", firmeGlobalni, models.Area{ID: 44, SectorID: " g ", Name: "Mali sliv Novi"}, true, `sektor "G" ne postoji; prvo upiši sektor`},
		{"bez sektora", firmeGlobalni, models.Area{ID: 44, Name: "Mali sliv Novi"}, true, `sektor "" ne postoji; prvo upiši sektor`},
		{"novo na zauzetom broju", firmeGlobalni, models.Area{ID: 41, SectorID: "E", Name: "Mali sliv Novi"}, true, "branjeno područje 41 već postoji (Mali sliv Primjerica)"},
		{"izmjena nepostojećeg", firmeGlobalni, models.Area{ID: 44, SectorID: "F", Name: "Mali sliv Novi"}, false, "branjeno područje 44 ne postoji"},
	} {
		podrucje := s.podrucje
		err := o.svc.SaveArea(ctx, s.perms, &podrucje, s.novo)
		if err == nil || !strings.Contains(err.Error(), s.greska) {
			t.Errorf("%s: očekivano „%s”, dobiveno %v", s.ime, s.greska, err)
		}
		if d := o.zadnjiDogadjaj(); d != "" {
			t.Errorf("%s: odbijeno spremanje objavilo je događaj %q", s.ime, d)
		}
	}
	if n := o.brojRedaka(t, "areas"); n != 3 {
		t.Errorf("odbijena spremanja ostavila su %d područja, očekivano 3", n)
	}
	a, err := o.svc.GetArea(ctx, 41)
	if err != nil || a == nil || a.SectorID != "F" || a.Name != "Mali sliv Primjerica" {
		t.Errorf("odbijeno spremanje promijenilo je područje 41: %+v, %v", a, err)
	}
}

// Novo područje sprema se s oznakom sektora velikim slovima i bez razmaka oko
// polja; izmjena ga smije premjestiti u drugi sektor. Oba spremanja objave događaj.
func TestSpremiPodrucjeNovoIIzmjena(t *testing.T) {
	o := novaOkolinaFirmi(t)
	ctx := context.Background()
	novo := &models.Area{ID: 44, SectorID: " f ", Name: "  Mali sliv Novi ", VgiName: " VGI Novi ", Subcenter: " Podcentar Novi ",
		ContractorName: " Primjergradnja d.o.o. ", VgiAddress: " Primjerna 5, Primjerovo ", SubcenterAddress: " Probna 7, Primjerovo ",
		SubcenterPhone: " 031/000-030 ", SubcenterEmail: " podcentar@primjer.hr ", DirectToSector: true}
	if err := o.svc.SaveArea(ctx, firmeGlobalni, novo, true); err != nil {
		t.Fatal(err)
	}
	if d := o.zadnjiDogadjaj(); d != "organization_changed:Branjeno područje 44: Mali sliv Novi:44" {
		t.Errorf("događaj nakon novog područja: %q", d)
	}
	upisano, err := o.svc.GetArea(ctx, 44)
	if err != nil || upisano == nil {
		t.Fatalf("novo područje nije upisano: %v", err)
	}
	zeli := models.Area{ID: 44, SectorID: "F", Name: "Mali sliv Novi", VgiName: "VGI Novi", Subcenter: "Podcentar Novi",
		ContractorName: "Primjergradnja d.o.o.", VgiAddress: "Primjerna 5, Primjerovo", SubcenterAddress: "Probna 7, Primjerovo",
		SubcenterPhone: "031/000-030", SubcenterEmail: "podcentar@primjer.hr", DirectToSector: true}
	if *upisano != zeli {
		t.Errorf("novo područje upisano kao %+v, očekivano %+v", *upisano, zeli)
	}

	izmjena := &models.Area{ID: 42, SectorID: "e", Name: "Mali sliv Probni, novi naziv"}
	if err := o.svc.SaveArea(ctx, firmeGlobalni, izmjena, false); err != nil {
		t.Fatal(err)
	}
	if d := o.zadnjiDogadjaj(); d != "organization_changed:Branjeno područje 42: Mali sliv Probni, novi naziv:42" {
		t.Errorf("događaj nakon izmjene područja: %q", d)
	}
	a, err := o.svc.GetArea(ctx, 42)
	if err != nil || a == nil {
		t.Fatalf("područje 42 nije pročitano: %v", err)
	}
	// Izmjena prepisuje sva polja: ispostava iz prvog upisa više ne stoji
	if a.SectorID != "E" || a.Name != "Mali sliv Probni, novi naziv" || a.VgiName != "" {
		t.Errorf("izmijenjeno područje 42: %+v", *a)
	}
	if n := o.brojRedaka(t, "areas"); n != 4 {
		t.Errorf("u bazi su %d područja, očekivano 4", n)
	}
	if n := o.brojVerzija(t, "areas"); n != 2 {
		t.Errorf("u knjizi je %d verzija područja, očekivano 2", n)
	}
}

func TestSpremiPodrucjeGreskeBaze(t *testing.T) {
	ctx := context.Background()
	for _, s := range []struct{ ime, kvar, greska string }{
		{"čitanje sektora", `ALTER TABLE sectors RENAME TO sektori_stari`, "no such table: sectors"},
		{"čitanje područja", `ALTER TABLE areas RENAME TO podrucja_stara`, "no such table: areas"},
		{"upis područja", `CREATE TRIGGER bez_upisa BEFORE INSERT ON areas BEGIN SELECT RAISE(ABORT, 'upis zabranjen'); END`, "upis branjenog područja 44: constraint failed: upis zabranjen"},
	} {
		o := novaOkolinaFirmi(t)
		if _, err := o.baza.Exec(s.kvar); err != nil {
			t.Fatal(err)
		}
		err := o.svc.SaveArea(ctx, firmeGlobalni, &models.Area{ID: 44, SectorID: "F", Name: "Mali sliv Novi"}, true)
		if err == nil || !strings.Contains(err.Error(), s.greska) {
			t.Errorf("%s: očekivano „%s”, dobiveno %v", s.ime, s.greska, err)
		}
		if d := o.zadnjiDogadjaj(); d != "" {
			t.Errorf("%s: neuspjelo spremanje objavilo je događaj %q", s.ime, d)
		}
	}
}

// brojRedaka broji retke tablice sectors ili areas
func (o *okolinaFirmi) brojRedaka(t *testing.T, tablica string) int {
	t.Helper()
	var n int
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM ` + tablica).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// brojVerzija broji zapise knjige za jedan entitet
func (o *okolinaFirmi) brojVerzija(t *testing.T, entitet string) int {
	t.Helper()
	var n int
	if err := o.baza.QueryRow(`SELECT COUNT(*) FROM record_versions WHERE entity = ?`, entitet).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Nazive razina i kontakt za pomoć sprema samo globalni administrator; kontakt
// koji nije ispravan i greška baze ne mijenjaju ništa
func TestSpremiNazive(t *testing.T) {
	prije := models.Terms()
	t.Cleanup(func() { models.SetTerms(prije) })
	o := novaOkolinaFirmi(t)
	ctx := context.Background()
	kontakt := models.KontaktPomoci{Ime: "Služba za pomoć", Telefon: "031 000 111"}
	if err := o.svc.SaveTerms(ctx, firmeSektorF, models.OrgTerms{Pomoc: kontakt}); err == nil {
		t.Error("nazive je spremila uprava sektora")
	}
	if err := o.svc.SaveTerms(ctx, firmeGlobalni, models.OrgTerms{Pomoc: models.KontaktPomoci{Ime: "Proba", Telefon: "nije broj"}}); err == nil {
		t.Error("spremljen je kontakt s neispravnim telefonom")
	}
	if d := o.zadnjiDogadjaj(); d != "" || models.Terms().Pomoc != prije.Pomoc {
		t.Errorf("odbijeno spremanje: događaj %q, kontakt %+v", d, models.Terms().Pomoc)
	}
	if err := o.svc.SaveTerms(ctx, firmeGlobalni, models.OrgTerms{Pomoc: kontakt}); err != nil {
		t.Fatal(err)
	}
	if d := o.zadnjiDogadjaj(); !strings.HasPrefix(d, "organization_changed:") || models.Terms().Pomoc.Ime != kontakt.Ime {
		t.Errorf("spremanje: događaj %q, kontakt %+v", d, models.Terms().Pomoc)
	}
	if _, err := o.baza.Exec(`DROP TABLE org_terms`); err != nil {
		t.Fatal(err)
	}
	if err := o.svc.SaveTerms(ctx, firmeGlobalni, models.OrgTerms{}); err == nil {
		t.Error("spremanje bez tablice prošlo je")
	}
}

// Obrazac područja nema polje za ugovornu pravnu osobu; izmjena drugih polja
// ne smije je obrisati.
func TestSpremiPodrucjeCuvaUgovornuOsobu(t *testing.T) {
	o := novaOkolinaFirmi(t)
	ctx := context.Background()
	a := &models.Area{ID: 44, SectorID: "F", Name: "Mali sliv Probni", ContractorName: "Ugovorna Primjer d.o.o.", SubcenterPhone: "031/000-010"}
	if err := o.svc.SaveArea(ctx, firmeGlobalni, a, true); err != nil {
		t.Fatal(err)
	}
	izmjena := &models.Area{ID: 44, SectorID: "F", Name: "Mali sliv Probni", SubcenterPhone: "031/000-099"}
	if err := o.svc.SaveArea(ctx, firmeGlobalni, izmjena, false); err != nil {
		t.Fatal(err)
	}
	spremljeno, err := o.svc.GetArea(ctx, 44)
	if err != nil || spremljeno == nil {
		t.Fatalf("područje 44 nije pročitano: %v", err)
	}
	if spremljeno.ContractorName != "Ugovorna Primjer d.o.o." {
		t.Errorf("ugovorna pravna osoba je nestala: %q", spremljeno.ContractorName)
	}
	if spremljeno.SubcenterPhone != "031/000-099" {
		t.Errorf("telefon nije spremljen: %q", spremljeno.SubcenterPhone)
	}
}
