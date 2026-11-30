package web

import (
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Zaglavlje akta po potpisniku (Odluke (30. 11. 2026.)): akt koji potpisuje
// rukovoditelj sektora i akt područja izravno sektoru nose odjel i centar
// sektora kao prije; akt koji potpisuje rukovoditelj branjenog područja s
// ispostavom nosi ispostavu i podcentar tog područja. Sektor, područja,
// adrese i osobe su izmišljeni.

var (
	sektorZaglavlja = &models.Sector{ID: "P", Name: "Sektor P", VgoName: "VGO za Primjericu i Probnu, Primjerovo",
		Address: "Probna 1, 31000 Primjerovo", Phone: "031/000-001", Email: "cop@primjer.test", VgoPhone: "031/000-000"}
	ispostavaZaglavlja = &models.Area{ID: 16, SectorID: "P", Name: "Mali sliv Primjerica", VgiName: "VGI Primjerica, Probnovo",
		VgiPhone: "031/111-111", VgiAddress: "Ulica izmišljena 9, 31999 Probnovo", Subcenter: "Podcentar Probnovo",
		SubcenterAddress: "Nasipska 7, 31999 Probnovo", SubcenterPhone: "031/111-222", SubcenterEmail: "podcentar@primjer.test"}
	izravnoSektoru = &models.Area{ID: 34, SectorID: "P", Name: "Međudržavne rijeke", VgiName: "VGI Primjerica, Probnovo", DirectToSector: true}
)

// aktZaZaglavlje je nacrt akta zadanog stupnja za područje, s potpisnikom
// kakvog mu daje servis
func aktZaZaglavlje(stupanj models.DefensePhase, podrucje int) *models.Akt {
	kad := time.Date(2026, 11, 30, 8, 0, 0, 0, models.Zagreb)
	cm := 412
	a := &models.Akt{ID: "0193aaaa-bbbb-cccc-dddd-eeeeffff0001", Sektor: "P", AreaID: podrucje, Radnja: models.AktUspostava, Stupanj: stupanj,
		StationName: "Probnovo", Watercourse: "r. Primjerica", VodostajCm: &cm, VodostajKad: kad, Vrijedi: kad,
		Status: models.AktNacrt, Izradio: "Ivo Ivić", IzradenoAt: kad, Dionice: []models.AktDionica{{Code: "P.16.1", Opis: "nasip Probnovo"}}}
	a.Potpisnik = models.PotpisnikPodrucja(podrucje)
	if stupanj == models.PhaseEmergency || stupanj == models.PhaseState {
		a.Potpisnik = "Rukovoditelj obrane od poplava Sektora P"
	}
	return a
}

func TestZaglavljeAktaPoPotpisniku(t *testing.T) {
	terms := models.DefaultTerms()
	vgo := memorandumSektora(sektorZaglavlja)
	bezVGI := *ispostavaZaglavlja
	bezVGI.VgiName = "  "
	drugoPodrucje := *ispostavaZaglavlja
	drugoPodrucje.ID = 17

	for _, s := range []struct {
		ime  string
		a    *models.Akt
		area *models.Area
	}{
		{"sektor potpisuje izvanrednu obranu", aktZaZaglavlje(models.PhaseEmergency, 16), ispostavaZaglavlja},
		{"sektor potpisuje izvanredno stanje", aktZaZaglavlje(models.PhaseState, 16), ispostavaZaglavlja},
		{"područje izravno sektoru", aktZaZaglavlje(models.PhaseRegular, 34), izravnoSektoru},
		{"područje bez upisane ispostave", aktZaZaglavlje(models.PhasePrep, 16), &bezVGI},
		{"podaci područja nisu pronađeni", aktZaZaglavlje(models.PhasePrep, 16), nil},
		{"podaci drugog područja", aktZaZaglavlje(models.PhasePrep, 16), &drugoPodrucje},
		{"akt bez potpisnika", &models.Akt{AreaID: 16}, ispostavaZaglavlja},
		{"bez akta", nil, ispostavaZaglavlja},
	} {
		if m := memorandumAkta(s.a, terms, UstrojAkta{Sektor: sektorZaglavlja, Podrucje: s.area}); !reflect.DeepEqual(m, vgo) {
			t.Errorf("%s: zaglavlje nije VGO kao prije: %+v", s.ime, m)
		}
	}

	// rukovoditelj područja: nacrt pripremnog stanja i izvanredno stanje u
	// hitnom slučaju (servis tada upisuje potpisnika područja)
	is := aktZaZaglavlje(models.PhaseState, 16)
	is.Potpisnik = models.PotpisnikPodrucja(16)
	zeli := memorandum{jedinica: []string{"VODNOGOSPODARSKA ISPOSTAVA", "ZA MALI SLIV „PRIMJERICA”"}, mjesto: "31999 Probnovo, Ulica izmišljena 9",
		telefon: "031/111-111", centar: "Podcentar obrane od poplava Probnovo", adresa: "31999 Probnovo, Nasipska 7",
		telCentra: "031/111-222", epostaCentra: "podcentar@primjer.test"}
	for _, a := range []*models.Akt{aktZaZaglavlje(models.PhasePrep, 16), aktZaZaglavlje(models.PhaseRegular, 16), is} {
		if m := memorandumAkta(a, terms, UstrojAkta{Sektor: sektorZaglavlja, Podrucje: ispostavaZaglavlja}); !reflect.DeepEqual(m, zeli) {
			t.Errorf("%s: zaglavlje ispostave\n dobio %+v\n  želi %+v", a.Stupanj, m, zeli)
		}
	}

	// bez upisane adrese: naziv i mjesto, a podcentar samo s nazivom
	samoNaziv := models.Area{ID: 16, SectorID: "P", VgiName: "VGI Primjerica, Probnovo", Subcenter: "Podcentar Probnovo"}
	zeli = memorandum{jedinica: []string{"VODNOGOSPODARSKA ISPOSTAVA", "ZA MALI SLIV „PRIMJERICA”"}, mjesto: "Probnovo",
		centar: "Podcentar obrane od poplava Probnovo"}
	if m := memorandumAkta(aktZaZaglavlje(models.PhasePrep, 16), terms, UstrojAkta{Sektor: sektorZaglavlja, Podrucje: &samoNaziv}); !reflect.DeepEqual(m, zeli) {
		t.Errorf("bez adrese\n dobio %+v\n  želi %+v", m, zeli)
	}
}

func TestNazivIspostaveIPodcentra(t *testing.T) {
	for _, s := range []struct{ vgi, sliv, mjesto string }{
		{"VGI Primjerica, Probnovo", "Primjerica", "Probnovo"},
		{"vgi Karašica-Vučica, Probnovo", "Karašica-Vučica", "Probnovo"},
		{"Ispostava Primjerica", "Ispostava Primjerica", ""},
		{"VGI Primjerica", "Primjerica", ""},
		{"VGI, Probnovo", "", "Probnovo"},
		{"", "", ""},
	} {
		if sliv, mjesto := slivIMjesto(s.vgi, "VGI"); sliv != s.sliv || mjesto != s.mjesto {
			t.Errorf("%q: sliv %q, mjesto %q", s.vgi, sliv, mjesto)
		}
	}
	// druga organizacija ispostavu zove drukčije, a kratica je u nazivima
	if sliv, _ := slivIMjesto("IS Primjerica, Probnovo", "IS"); sliv != "Primjerica" {
		t.Errorf("kratica iz naziva ustroja: %q", sliv)
	}
	tr := models.DefaultTerms()
	tr.AreaOffice = "Ispostava za slivove"
	if m := memorandumIspostave(tr, &models.Area{ID: 3, VgiName: "Primjerica"}); m.jedinica[0] != "ISPOSTAVA ZA SLIVOVE" || m.mjesto != "" {
		t.Errorf("naziv ispostave iz naziva ustroja: %+v", m)
	}
	if m := memorandumIspostave(tr, &models.Area{ID: 3, VgiName: "VGI , Probnovo"}); len(m.jedinica) != 1 || m.mjesto != "Probnovo" {
		t.Errorf("bez naziva sliva nema retka „ZA MALI SLIV”: %+v", m)
	}

	for _, s := range []struct{ upisano, zeli string }{
		{"Podcentar Probnovo", "Podcentar obrane od poplava Probnovo"},
		{"podcentar obrane Probnovo", "Podcentar obrane od poplava Probnovo"},
		{"Podcentar obrane od poplava Probnovo", "Podcentar obrane od poplava Probnovo"},
		{"Probnovo", "Podcentar obrane od poplava Probnovo"},
		{"Podcentar", "Podcentar obrane od poplava"},
		{"", "Podcentar obrane od poplava branjenog područja 16"},
	} {
		if dobio := nazivPodcentra(&models.Area{ID: 16, Subcenter: s.upisano}); dobio != s.zeli {
			t.Errorf("%q: %q, želi %q", s.upisano, dobio, s.zeli)
		}
	}
}

// PDF akta iz baze: rukovatelj čita područje s novim poljima i s oznakom
// „izravno sektoru”, pa tekst PDF-a nosi ispostavu i podcentar ili, za
// akt sektora i područje izravno sektoru, odjel i centar kao prije
func TestPDFAktaNosiZaglavljePotpisnika(t *testing.T) {
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zaglavlje.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer baza.Close()
	rec := ledger.New(baza, "test")
	org := repository.NewOrgRepository(baza, rec)
	ctx := t.Context()
	if err := org.SaveSector(ctx, sektorZaglavlja); err != nil {
		t.Fatal(err)
	}
	bezAdrese := &models.Area{ID: 17, SectorID: "P", Name: "Mali sliv Probna", VgiName: "VGI Probna, Primjerovo", Subcenter: "Podcentar Primjerovo"}
	for _, a := range []*models.Area{ispostavaZaglavlja, izravnoSektoru, bezAdrese} {
		if err := org.SaveArea(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	userRepo := repository.NewUserRepository(baza, rec)
	users := service.NewUserService(userRepo, service.NewAuthService(userRepo, repository.NewSessionRepository(baza)), service.NewSSEBroker())
	h := NewAktiHandler(func() *service.AktService { return nil }, users, nil, nil, nil, nil, nil)

	akt := func(stupanj models.DefensePhase, podrucje int) []byte {
		a := aktZaZaglavlje(stupanj, podrucje)
		u := h.ustrojAkta(a)
		if u.Podrucje == nil || u.Sektor == nil {
			t.Fatalf("BP %d: nema sektora ili područja", podrucje)
		}
		if podrucje == 34 && !u.Podrucje.DirectToSector {
			t.Fatal("rukovatelj ne čita oznaku „izravno sektoru”")
		}
		return PDFAkta(a, models.DefaultTerms(), u)
	}
	sektorPotpisuje := akt(models.PhaseEmergency, 16)
	bp34 := akt(models.PhaseRegular, 34)
	bp16 := akt(models.PhasePrep, 16)
	bp17 := akt(models.PhasePrep, 17)
	ispis := PDFAktaZaIspis(aktZaZaglavlje(models.PhaseRegular, 16), models.DefaultTerms(), UstrojAkta{Sektor: sektorZaglavlja, Podrucje: ispostavaZaglavlja})

	// isti akt BP-a ovjeren: rukovoditelj sektora u zamjeni daje zaglavlje
	// sektora, zamjenik rukovoditelja BP-a i nositelj funkcije ispostavu
	sektor, podrucje := "P", 16
	ovjeritelj := func(korisnik string, d *models.Duty) *models.User {
		t.Helper()
		u := &models.User{Username: korisnik, PasswordHash: "x", FullName: "Probni " + korisnik, OrgType: models.OrgHrvatskeVode, IsActive: true}
		if err := userRepo.CreateUser(u, d); err != nil {
			t.Fatal(err)
		}
		return u
	}
	ovjereno := func(u *models.User, uz bool) (*models.Akt, UstrojAkta) {
		t.Helper()
		a := aktZaZaglavlje(models.PhasePrep, 16)
		kad := time.Now().Add(time.Hour)
		a.Status, a.OvjerioID, a.Ovjerio, a.OvjerenoAt, a.UZamjeni, a.OvjeraKod = models.AktOvjeren, u.ID.String(), u.FullName, &kad, uz, "PROBA1"
		ust := h.ustrojAkta(a)
		if uz && (ust.Ovjeritelj == nil || ust.Ovjeritelj.ID != u.ID) {
			t.Fatalf("rukovatelj nije pročitao ovjeritelja %s", u.Username)
		}
		return a, ust
	}
	sektorUZ, ustSektor := ovjereno(ovjeritelj("rsektora", &models.Duty{Title: "Rukovoditelj Sektora P", Role: models.RoleSectorLeader,
		ScopeType: models.ScopeSector, SectorID: &sektor, IsPrimary: true}), true)
	zamjenikUZ, ustZamjenik := ovjereno(ovjeritelj("zbp16", &models.Duty{Title: "Zamjenik rukovoditelja BP 16", Role: models.RoleAreaDeputy,
		ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &podrucje, IsPrimary: true}), true)
	nositelj, ustNositelj := ovjereno(ovjeritelj("rbp16", &models.Duty{Title: "Rukovoditelj BP 16", Role: models.RoleAreaLeader,
		ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &podrucje, IsPrimary: true}), false)
	if ustNositelj.Ovjeritelj != nil {
		t.Error("ovjeritelj se čita i kad akt nije ovjeren u zamjeni")
	}
	ovjerenSektor := PDFAktaSaZigom(sektorUZ, models.DefaultTerms(), ustSektor, models.OtisciAkta{})
	ovjerenZamjenik := PDFAktaSaZigom(zamjenikUZ, models.DefaultTerms(), ustZamjenik, models.OtisciAkta{})
	ovjerenNositelj := PDFAktaSaZigom(nositelj, models.DefaultTerms(), ustNositelj, models.OtisciAkta{})

	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext nije dostupan; tekst PDF-a se ne provjerava")
	}
	vgo := []string{"VODNOGOSPODARSKI ODJEL", "ZA PRIMJERICU I PROBNU", "31000 PRIMJEROVO, Probna 1", "Telefon: 031/000-000",
		"Centar obrane od poplava Sektora P", "Telefon: 031/000-001", "e-mail: cop@primjer.test"}
	provjeri := func(ime string, pdf []byte, ima, nema []string) {
		t.Helper()
		tekst := pdfTekst(t, pdf)
		for _, z := range ima {
			if !strings.Contains(tekst, z) {
				t.Errorf("%s: u PDF-u nema %q:\n%s", ime, z, tekst)
			}
		}
		for _, z := range nema {
			if strings.Contains(tekst, z) {
				t.Errorf("%s: u PDF-u ne bi smjelo biti %q", ime, z)
			}
		}
	}
	provjeri("sektor potpisuje", sektorPotpisuje, vgo, []string{"ISPOSTAVA", "Podcentar"})
	provjeri("BP izravno sektoru", bp34, vgo, []string{"ISPOSTAVA", "Podcentar"})
	ispostava := []string{"HRVATSKE VODE", "VODNOGOSPODARSKA ISPOSTAVA", "ZA MALI SLIV „PRIMJERICA”", "31999 Probnovo, Ulica izmišljena 9",
		"Telefon: 031/111-111", "Podcentar obrane od poplava Probnovo", "31999 Probnovo, Nasipska 7", "Telefon: 031/111-222",
		"e-mail: podcentar@primjer.test", "Rukovoditelj obrane od poplava za branjeno područje 16"}
	provjeri("BP s ispostavom", bp16, ispostava, []string{"VODNOGOSPODARSKI ODJEL", "Centar obrane od poplava Sektora P"})
	provjeri("ispis za potpis", ispis, ispostava, []string{"VODNOGOSPODARSKI ODJEL", "Centar obrane od poplava Sektora P"})
	provjeri("rukovoditelj sektora u.z.", ovjerenSektor, append(vgo, "u.z. Probni rsektora"), []string{"ISPOSTAVA", "Podcentar"})
	provjeri("zamjenik rukovoditelja BP-a u.z.", ovjerenZamjenik, append(ispostava, "u.z. Probni zbp16"), []string{"VODNOGOSPODARSKI ODJEL", "Centar obrane od poplava Sektora P"})
	provjeri("rukovoditelj BP-a", ovjerenNositelj, ispostava, []string{"VODNOGOSPODARSKI ODJEL", "Centar obrane od poplava Sektora P", "u.z."})
	provjeri("BP bez adrese", bp17, []string{"VODNOGOSPODARSKA ISPOSTAVA", "ZA MALI SLIV „PROBNA” Primjerovo", "Podcentar obrane od poplava Primjerovo"},
		[]string{"VODNOGOSPODARSKI ODJEL", "Telefon:", "e-mail:"})
}

// Podcentar bez upisane adrese ima adresu ispostave; upisana adresa vrijedi.
func TestAdresaPodcentra(t *testing.T) {
	a := &models.Area{VgiAddress: "Ulica izmišljena 9, 31999 Probnovo"}
	if got := adresaPodcentra(a); got != a.VgiAddress {
		t.Errorf("bez adrese podcentra: %q", got)
	}
	a.SubcenterAddress = "Nasipska 7, 31999 Probnovo"
	if got := adresaPodcentra(a); got != a.SubcenterAddress {
		t.Errorf("s adresom podcentra: %q", got)
	}
}
