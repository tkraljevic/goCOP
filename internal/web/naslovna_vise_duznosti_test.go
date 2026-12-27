package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

func TestCekaTebeViseDuznostiOvlastenika(t *testing.T) {
	sad := time.Date(2026, 11, 2, 10, 0, 0, 0, models.Zagreb)
	isteklo := sad.Add(-time.Hour)
	potv := sad.Add(-2 * time.Hour)
	rok := sad.AddDate(0, 0, -1)

	p := dozvoleNaslovne(false)
	p.User.Duties = []models.Duty{
		{Role: models.RoleContractOfficerA2, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(11)},
		{Role: models.RoleContractOfficerA3, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(11)},
		{Role: models.RoleContractDeputyA2, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(11)}, // isti (BP 11, A.02)
		{Role: models.RoleContractOfficerA2, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(22), ExpiresAt: &isteklo},
		{Role: models.RoleContractOfficerA3, IsActive: false, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(33)},
	}

	poziviPodrucja := map[int]int{}
	poziviListova := map[string]int{}
	h := &DashboardHandler{}
	h.SetIzvori(IzvoriNaslovne{
		DnevniciUsluga: func(_ context.Context, area int) ([]models.Journal, error) {
			poziviPodrucja[area]++
			if area == 11 {
				return []models.Journal{
					{ID: "dn-a2", Kind: models.JournalKindMaintenanceA02, AreaID: 11, Year: 2026, Contractor: "Gradnja Proba d.o.o."},
					{ID: "dn-a3", Kind: models.JournalKindMaintenanceA03, AreaID: 11, Year: 2026, Contractor: "Održavanje Proba d.o.o."},
				}, nil
			}
			return nil, nil
		},
		ListoviDnevnika: func(_ context.Context, id string) ([]models.JournalSheet, error) {
			poziviListova[id]++
			if id == "dn-a3" {
				return []models.JournalSheet{{ID: "l-a3", Date: sad.AddDate(0, 0, -1), ContractorConfirmedAt: &potv}}, nil
			}
			return nil, nil
		},
		Zapisi: func(_ context.Context, id string) ([]models.JournalEntry, error) {
			if id == "dn-a3" {
				return []models.JournalEntry{{SheetID: "l-a3", Kind: models.EntryKindTask, Status: models.TaskOpen, Text: "popravi propust", Date: rok, DueDate: &rok}}, nil
			}
			return nil, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	k := h.zaRijesiti(req, p, sad)
	if k.Prazno != nil || k.Broj != 2 || len(k.Redovi) != 2 {
		t.Fatalf("očekivane 2 stavke iz A.03, dobiveno: %+v", k)
	}
	if !strings.Contains(k.Redovi[0].Glavno, "1 dnevni list čeka potvrdu nadzora") || !strings.Contains(k.Redovi[0].Sporedno, "A.03 · BP 11") {
		t.Errorf("list A.03 bez oznake ugovora/područja: %+v", k.Redovi[0])
	}
	if !strings.Contains(k.Redovi[1].Glavno, "popravi propust") || !strings.Contains(k.Redovi[1].Sporedno, "A.03 · BP 11") {
		t.Errorf("nalog A.03 bez oznake ugovora/područja: %+v", k.Redovi[1])
	}
	if poziviPodrucja[11] != 1 {
		t.Errorf("DnevniciUsluga za BP 11 pozvan %d puta, očekivano 1", poziviPodrucja[11])
	}
	if poziviPodrucja[22] != 0 || poziviPodrucja[33] != 0 {
		t.Errorf("istekla/opozvana dužnost ne smije raditi upit: %v", poziviPodrucja)
	}
	if poziviListova["dn-a2"] != 1 || poziviListova["dn-a3"] != 1 {
		t.Errorf("listovi dnevnika čitani previše puta: %v", poziviListova)
	}

	// Kad nijedna dužnost nema posla: neotvoren dnevnik se kaže, a „Ništa te ne
	// čeka.” stoji samo kad su otvoreni i pročitani svi
	h.SetIzvori(IzvoriNaslovne{
		DnevniciUsluga: func(_ context.Context, area int) ([]models.Journal, error) {
			return []models.Journal{{ID: "dn-a2", Kind: models.JournalKindMaintenanceA02, AreaID: 11, Year: 2026}}, nil
		},
		ListoviDnevnika: func(context.Context, string) ([]models.JournalSheet, error) { return nil, nil },
		Zapisi:          func(context.Context, string) ([]models.JournalEntry, error) { return nil, nil },
	})
	if k := h.zaRijesiti(req, p, sad); k.Prazno == nil || k.Prazno.Vrsta != PraznoCeka || k.Prazno.Tekst != "Dnevnik radova A.03 za BP 11 još nije otvoren." {
		t.Errorf("dnevnik A.03 nije otvoren: %+v", k.Prazno)
	}
	h.SetIzvori(IzvoriNaslovne{
		DnevniciUsluga: func(context.Context, int) ([]models.Journal, error) {
			return []models.Journal{{ID: "dn-a2", Kind: models.JournalKindMaintenanceA02, AreaID: 11, Year: 2026},
				{ID: "dn-a3", Kind: models.JournalKindMaintenanceA03, AreaID: 11, Year: 2026}}, nil
		},
		ListoviDnevnika: func(context.Context, string) ([]models.JournalSheet, error) { return nil, nil },
		Zapisi:          func(context.Context, string) ([]models.JournalEntry, error) { return nil, nil },
	})
	if k := h.zaRijesiti(req, p, sad); k.Prazno == nil || k.Prazno.Vrsta != PraznoGotovo || k.Prazno.Tekst != "Ništa te ne čeka." {
		t.Errorf("prazno za obje dužnosti: %+v", k.Prazno)
	}

	// Kvar čitanja drugog područja ne smije vratiti „Ništa te ne čeka.”
	p2 := dozvoleNaslovne(false)
	p2.User.Duties = []models.Duty{
		{Role: models.RoleContractOfficerA2, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(11)},
		{Role: models.RoleContractOfficerA2, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(22)},
	}
	h.SetIzvori(IzvoriNaslovne{
		DnevniciUsluga: func(_ context.Context, area int) ([]models.Journal, error) {
			if area == 22 {
				return nil, errors.New("baza zauzeta")
			}
			return []models.Journal{{ID: "dn-11", Kind: models.JournalKindMaintenanceA02, AreaID: 11, Year: 2026}}, nil
		},
		ListoviDnevnika: func(context.Context, string) ([]models.JournalSheet, error) { return nil, nil },
		Zapisi:          func(context.Context, string) ([]models.JournalEntry, error) { return nil, nil },
	})
	if k := h.zaRijesiti(req, p2, sad); k.Prazno == nil || k.Prazno.Vrsta != PraznoNedostupno || strings.Contains(k.Prazno.Tekst, "Ništa te ne čeka.") {
		t.Errorf("kvar druge dužnosti: %+v", k)
	}

	// Kvar druge dužnosti uz postojeće stavke prve -> stavke + napomena „Popis nije cijeli.”
	h.SetIzvori(IzvoriNaslovne{
		DnevniciUsluga: func(_ context.Context, area int) ([]models.Journal, error) {
			if area == 22 {
				return nil, errors.New("baza zauzeta")
			}
			return []models.Journal{{ID: "dn-11", Kind: models.JournalKindMaintenanceA02, AreaID: 11, Year: 2026}}, nil
		},
		ListoviDnevnika: func(context.Context, string) ([]models.JournalSheet, error) { return nil, nil },
		Zapisi: func(context.Context, string) ([]models.JournalEntry, error) {
			return []models.JournalEntry{{SheetID: "l1", Kind: models.EntryKindTask, Status: models.TaskOpen, Text: "očisti kanal", Date: rok, DueDate: &rok}}, nil
		},
	})
	if k := h.zaRijesiti(req, p2, sad); k.Broj != 1 || !strings.Contains(k.Napomena, "Popis nije cijeli.") {
		t.Errorf("djelomičan kvar dviju dužnosti ugovora: %+v", k)
	}

	// Bez izvora ili greška za jednu dužnost -> nedostupna kartica
	pJedan := dozvoleNaslovne(false)
	pJedan.User.Duties = []models.Duty{{Role: models.RoleContractOfficerA2, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(11)}}
	if k := (&DashboardHandler{}).zaRijesitiUgovora(context.Background(), pJedan, sad); k.Prazno == nil || k.Prazno.Vrsta != PraznoNedostupno {
		t.Errorf("bez izvora: %+v", k)
	}
	h.SetIzvori(IzvoriNaslovne{DnevniciUsluga: func(context.Context, int) ([]models.Journal, error) { return nil, errors.New("kvar") }})
	if k := h.zaRijesitiUgovora(context.Background(), pJedan, sad); k.Prazno == nil || k.Prazno.Vrsta != PraznoNedostupno {
		t.Errorf("jedna dužnost s kvarom: %+v", k)
	}
}

func TestCekaTebeViseDuznostiPodrucja(t *testing.T) {
	sad := time.Date(2026, 11, 2, 10, 0, 0, 0, models.Zagreb)
	isteklo := sad.Add(-time.Hour)
	objavljeno := sad.Add(-time.Hour)

	p := dozvoleNaslovne(false)
	p.User.Duties = []models.Duty{
		{Role: models.RoleAreaLeader, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(11)},
		{Role: models.RoleAreaDeputy, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(22)},
		{Role: models.RoleAreaLeader, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(33), ExpiresAt: &isteklo},
		{Role: models.RoleAreaLeader, IsActive: false, SectorID: nizNaslovne("R"), AreaID: brojNaslovne(44)},
	}

	aktiPozivi, nepredaniPozivi := 0, 0
	listoviPozivi := map[int]int{}
	h := &DashboardHandler{}
	h.SetIzvori(IzvoriNaslovne{
		AktiNaPotpis: func(_ context.Context, _ *models.UserPermissions, sektor string) ([]models.Akt, error) {
			aktiPozivi++
			return []models.Akt{{ID: "akt-1", Stupanj: models.PhasePrep, AreaID: 22}}, nil
		},
		Listovi: func(_ context.Context, _ *models.UserPermissions, f repository.FiltarListova) ([]models.VodocuvarskiList, error) {
			listoviPozivi[f.AreaID]++
			if f.AreaID == 22 {
				return []models.VodocuvarskiList{{Ime: "Marko Proba", Datum: sad.AddDate(0, 0, -1)}}, nil
			}
			return nil, nil
		},
		Nepredani: func(_ context.Context, _ *models.UserPermissions, sektor string) ([]models.VodocuvarskiList, error) {
			nepredaniPozivi++
			return []models.VodocuvarskiList{{AreaID: 22, Datum: sad.AddDate(0, 0, -2)}}, nil
		},
		Prijave: func(_ context.Context, _ *models.UserPermissions, f repository.FiltarPrijava) ([]models.PrijavaSTerena, error) {
			if f.AreaID == 22 {
				return []models.PrijavaSTerena{{ID: "pr-22", Vrsta: models.PrijavaPrijava, Naslov: "odron obale", ObjavljenoAt: &objavljeno}}, nil
			}
			return nil, nil
		},
		Posiljke: func(_ context.Context, f repository.FiltarPosiljki) ([]models.Posiljka, error) {
			if f.PremaAreaID == 22 {
				return []models.Posiljka{{Slanje: models.Promet{VezaID: "v-22", Kolicina: -5}}}, nil
			}
			return nil, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	k := h.zaRijesiti(req, p, sad)
	if k.Prazno != nil || k.Broj != 5 || len(k.Redovi) != 5 {
		t.Fatalf("očekivano 5 stavki s BP 22, dobiveno: %+v", k)
	}
	if aktiPozivi != 1 || nepredaniPozivi != 1 {
		t.Errorf("upiti po sektoru P ponovljeni: akti=%d nepredani=%d", aktiPozivi, nepredaniPozivi)
	}
	if listoviPozivi[33] != 0 || listoviPozivi[44] != 0 {
		t.Errorf("istekla/opozvana dužnost ne smije raditi upit: %v", listoviPozivi)
	}
	for i := 1; i < len(k.Redovi); i++ {
		if !strings.Contains(k.Redovi[i].Sporedno, "BP 22") {
			t.Errorf("stavka %d nema oznaku BP 22: %+v", i, k.Redovi[i])
		}
	}

	// Jedna dužnost ne mijenja natpis (nema prefiksa „BP 11 · ”)
	pJedan := dozvoleNaslovne(false)
	pJedan.User.Duties = []models.Duty{{Role: models.RoleAreaLeader, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(22)}}
	k1 := h.zaRijesiti(req, pJedan, sad)
	if len(k1.Redovi) != 5 || strings.HasPrefix(k1.Redovi[1].Sporedno, "BP 22") {
		t.Errorf("jedna dužnost ne smije mijenjati natpis: %+v", k1.Redovi)
	}

	// Dva različita sektora: isti akt i ista prijava bez ponavljanja, akt bez AreaID dobije oznaku sektora
	pDvaSektora := dozvoleNaslovne(false)
	pDvaSektora.User.Duties = []models.Duty{
		{Role: models.RoleAreaLeader, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(11)},
		{Role: models.RoleAreaLeader, IsActive: true, SectorID: nizNaslovne("R"), AreaID: brojNaslovne(44)},
	}
	h.SetIzvori(IzvoriNaslovne{
		AktiNaPotpis: func(_ context.Context, _ *models.UserPermissions, _ string) ([]models.Akt, error) {
			return []models.Akt{{ID: "akt-zaj", Stupanj: models.PhaseRegular}}, nil
		},
		Prijave: func(_ context.Context, _ *models.UserPermissions, _ repository.FiltarPrijava) ([]models.PrijavaSTerena, error) {
			return []models.PrijavaSTerena{{ID: "pr-zaj", Vrsta: models.PrijavaPrijava, Naslov: "ista prijava", ObjavljenoAt: &objavljeno}}, nil
		},
	})
	kDva := h.zaRijesiti(req, pDvaSektora, sad)
	if kDva.Broj != 2 || !strings.Contains(kDva.Redovi[0].Sporedno, "Sektor P") {
		t.Errorf("dva sektora bez duplikata: %+v", kDva)
	}
	// Bez izvora AktiNaPotpis i Nepredani -> „Ništa te ne čeka.”
	if kP := (&DashboardHandler{}).zaRijesiti(req, pDvaSektora, sad); kP.Prazno == nil || kP.Prazno.Vrsta != PraznoGotovo {
		t.Errorf("bez izvora za dva područja: %+v", kP)
	}
}

func TestCekaTebeViseDuznostiSkladistara(t *testing.T) {
	prosinac := time.Date(2026, 12, 10, 10, 0, 0, 0, models.Zagreb)
	isteklo := prosinac.Add(-time.Hour)

	p := dozvoleNaslovne(false)
	p.User.Duties = []models.Duty{
		{Role: models.RoleWarehouseKeeper, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(11)},
		{Role: models.RoleWarehouseKeeper, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(22)},
		{Role: models.RoleWarehouseKeeper, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(33), ExpiresAt: &isteklo},
		{Role: models.RoleWarehouseKeeper, IsActive: false, SectorID: nizNaslovne("R"), AreaID: brojNaslovne(44)},
	}

	skladistaPozivi := map[int]int{}
	posiljkePozivi := map[string]int{}
	h := &DashboardHandler{}
	h.SetIzvori(IzvoriNaslovne{
		Skladista: func(_ context.Context, sektor string, area int) ([]models.Skladiste, error) {
			skladistaPozivi[area]++
			switch area {
			case 11:
				return []models.Skladiste{{ID: "sk-11", Sektor: sektor, AreaID: 11, Naziv: "Skladište Javor"}}, nil
			case 22:
				return []models.Skladiste{
					{ID: "sk-11", Sektor: sektor, AreaID: 11, Naziv: "Skladište Javor"}, // duplikat
					{ID: "sk-22", Sektor: sektor, AreaID: 22, Naziv: "Skladište Kamenica"},
				}, nil
			}
			return nil, nil
		},
		Posiljke: func(_ context.Context, f repository.FiltarPosiljki) ([]models.Posiljka, error) {
			posiljkePozivi[f.PremaSkladisteID]++
			if f.PremaSkladisteID == "sk-22" {
				return []models.Posiljka{{Slanje: models.Promet{VezaID: "v1", Kolicina: -3}}}, nil
			}
			return nil, nil
		},
		PopisiSredstava: func(_ context.Context, _ string, skID string, godina int) ([]models.Popis, error) {
			zak := time.Date(godina, 12, 5, 10, 0, 0, 0, models.Zagreb)
			if skID == "sk-11" {
				return []models.Popis{{ID: "p-11", Dan: zak, ZakljucenoAt: &zak}}, nil
			}
			return nil, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	k := h.zaRijesiti(req, p, prosinac)
	if k.Prazno != nil || k.Broj != 2 || len(k.Redovi) != 2 {
		t.Fatalf("očekivane 2 stavke za drugo skladište, dobiveno: %+v", k)
	}
	if !strings.Contains(k.Redovi[0].Sporedno, "Skladište Kamenica") || !strings.Contains(k.Redovi[0].Sporedno, "BP 22") {
		t.Errorf("pošiljka bez oznake skladišta/područja: %+v", k.Redovi[0])
	}
	if !strings.Contains(k.Redovi[1].Glavno, "Skladište Kamenica") || !strings.Contains(k.Redovi[1].Sporedno, "BP 22") {
		t.Errorf("popis bez oznake skladišta/područja: %+v", k.Redovi[1])
	}
	if posiljkePozivi["sk-11"] != 1 || posiljkePozivi["sk-22"] != 1 {
		t.Errorf("duplicirano skladište čitano više puta: %v", posiljkePozivi)
	}
	if skladistaPozivi[33] != 0 || skladistaPozivi[44] != 0 {
		t.Errorf("istekla/opozvana dužnost ne smije raditi upit: %v", skladistaPozivi)
	}

	// Cijeli sektor + pojedino područje u istom sektoru -> samo jedan upit Skladista(..., "P", 0)
	pSektor := dozvoleNaslovne(false)
	pSektor.User.Duties = []models.Duty{
		{Role: models.RoleWarehouseKeeper, IsActive: true, SectorID: nizNaslovne("P")},
		{Role: models.RoleWarehouseKeeper, IsActive: true, SectorID: nizNaslovne("P"), AreaID: brojNaslovne(11)},
	}
	skPozivi := 0
	h.SetIzvori(IzvoriNaslovne{
		Skladista: func(_ context.Context, _ string, area int) ([]models.Skladiste, error) {
			skPozivi++
			if area != 0 {
				t.Errorf("suvišan upit za područje %d kad već ima cijeli sektor", area)
			}
			return nil, nil
		},
	})
	if k := h.zaRijesiti(req, pSektor, prosinac); k.Prazno == nil || k.Prazno.Vrsta != PraznoGotovo || skPozivi != 1 {
		t.Errorf("cijeli sektor + područje: %+v pozivi=%d", k, skPozivi)
	}

	// Kvar čitanja svih skladišta -> nedostupna kartica; djelomičan kvar -> ne kaže „Ništa te ne čeka.”
	h.SetIzvori(IzvoriNaslovne{
		Skladista: func(context.Context, string, int) ([]models.Skladiste, error) { return nil, errors.New("kvar") },
	})
	if k := h.zaRijesiti(req, p, prosinac); k.Prazno == nil || k.Prazno.Vrsta != PraznoNedostupno {
		t.Errorf("sva skladišta s kvarom: %+v", k)
	}
	h.SetIzvori(IzvoriNaslovne{
		Skladista: func(_ context.Context, sektor string, area int) ([]models.Skladiste, error) {
			if area == 22 {
				return nil, errors.New("kvar bp 22")
			}
			return []models.Skladiste{{ID: "sk-s", Sektor: sektor, Naziv: "Središnje"}, {ID: "sk-0", Naziv: "Bez oznake"}}, nil
		},
		Posiljke: func(_ context.Context, _ repository.FiltarPosiljki) ([]models.Posiljka, error) {
			return []models.Posiljka{{Slanje: models.Promet{VezaID: "v-s", Kolicina: -1}}}, nil
		},
	})
	kDjel := h.zaRijesiti(req, p, prosinac)
	if kDjel.Broj != 2 || !strings.Contains(kDjel.Redovi[0].Sporedno, "Sektor P") || !strings.Contains(kDjel.Napomena, "skladišta") {
		t.Errorf("djelomičan kvar i oznaka sektora/prazna: %+v", kDjel)
	}
}

func TestCekaTebeViseDuznostiSektoraIDezurnog(t *testing.T) {
	sad := time.Date(2026, 11, 2, 10, 0, 0, 0, models.Zagreb)
	isteklo := sad.Add(-time.Hour)
	objavljeno := sad.Add(-time.Hour)

	pSektor := dozvoleNaslovne(false)
	pSektor.User.Duties = []models.Duty{
		{Role: models.RoleSectorLeader, IsActive: true, SectorID: nizNaslovne("P")},
		{Role: models.RoleSectorDeputy, IsActive: true, SectorID: nizNaslovne("R")},
		{Role: models.RoleSectorLeader, IsActive: true, SectorID: nizNaslovne("S"), ExpiresAt: &isteklo},
	}

	o := novaOkolinaNaslovne(t)
	o.h.SetIzvori(IzvoriNaslovne{
		AktiNaPotpis: func(_ context.Context, _ *models.UserPermissions, sektor string) ([]models.Akt, error) {
			if sektor == "R" {
				return []models.Akt{{ID: "akt-r", Stupanj: models.PhaseRegular, AreaID: 44}}, nil
			}
			return nil, nil
		},
		Nepredani: func(_ context.Context, _ *models.UserPermissions, sektor string) ([]models.VodocuvarskiList, error) {
			if sektor == "R" {
				return []models.VodocuvarskiList{{Datum: sad.AddDate(0, 0, -1)}}, nil
			}
			return nil, nil
		},
		Prijave: func(_ context.Context, _ *models.UserPermissions, f repository.FiltarPrijava) ([]models.PrijavaSTerena, error) {
			if f.Sektor == "R" {
				return []models.PrijavaSTerena{{ID: "pr-r", Vrsta: models.PrijavaPrijava, Naslov: "pukotina", ObjavljenoAt: &objavljeno}}, nil
			}
			return nil, nil
		},
		Posiljke: func(_ context.Context, f repository.FiltarPosiljki) ([]models.Posiljka, error) {
			if f.Sektor == "R" {
				return []models.Posiljka{{Slanje: models.Promet{VezaID: "v-r", VrstaID: "vrece", Kolicina: -10, Datum: sad.AddDate(0, 0, -2), CreatedAt: sad.Add(-30 * time.Hour)}}}, nil
			}
			return nil, nil
		},
	})

	req := zahtjevSDozvolama(pSektor)
	k := o.h.zaRijesiti(req, pSektor, sad)
	if k.Prazno != nil || k.Broj != 4 || len(k.Redovi) != 4 {
		t.Fatalf("očekivane 4 stavke sektora R, dobiveno: %+v", k)
	}
	for i, r := range k.Redovi {
		if !strings.Contains(r.Sporedno, "Sektor R") {
			t.Errorf("stavka %d nema oznaku Sektor R: %+v", i, r)
		}
	}

	pDez := dozvoleNaslovne(false)
	pDez.User.Duties = []models.Duty{
		{Role: models.RoleOperator, IsActive: true, SectorID: nizNaslovne("P")},
		{Role: models.RoleOperator, IsActive: true, SectorID: nizNaslovne("R")},
	}
	kDez := o.h.zaRijesiti(zahtjevSDozvolama(pDez), pDez, sad)
	if kDez.Prazno != nil || kDez.Broj != 1 || !strings.Contains(kDez.Redovi[0].Sporedno, "Sektor R") {
		t.Fatalf("dežurni u dva sektora treba vidjeti pošiljku sektora R: %+v", kDez)
	}

	// Isti akt i ista pošiljka vraćena u oba sektora ne ponavljaju se
	o.h.SetIzvori(IzvoriNaslovne{
		AktiNaPotpis: func(context.Context, *models.UserPermissions, string) ([]models.Akt, error) {
			return []models.Akt{{ID: "akt-isti", Stupanj: models.PhasePrep}}, nil
		},
		Posiljke: func(context.Context, repository.FiltarPosiljki) ([]models.Posiljka, error) {
			return []models.Posiljka{{Slanje: models.Promet{VezaID: "v-ista", VrstaID: "vrece", Kolicina: -2, Datum: sad.AddDate(0, 0, -2), CreatedAt: sad.Add(-30 * time.Hour)}}}, nil
		},
	})
	if kDup := o.h.zaRijesiti(req, pSektor, sad); kDup.Broj != 2 {
		t.Errorf("duplicirane stavke sektora: %+v", kDup)
	}
	if kDupDez := o.h.zaRijesiti(zahtjevSDozvolama(pDez), pDez, sad); kDupDez.Broj != 1 {
		t.Errorf("duplicirana pošiljka dežurnog: %+v", kDupDez)
	}
}
