package service

import (
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Vrsta obrisana iz kataloga na drugom računalu dok je inventura u nacrtu ne
// smije pri zaključenju udvostručiti zalihu: knjižno stanje čita se i bez
// vrste u katalogu, pa je razlika nula. Isti put vrijedi pri otvaranju i
// otključavanju nacrta, a kad se knjižno stanje ne da pročitati, zaključenje
// staje s porukom i ništa se ne upisuje.
func TestMtsVrstaObrisanaIzKatalogaZaVrijemeInventure(t *testing.T) {
	dan := pocetakDana(time.Now().In(models.Zagreb)).AddDate(0, 0, -1)
	a, b := novoRacunalo(t, "ured"), novoRacunalo(t, "teren")

	vrsta := &models.VrstaSredstva{ID: "crpka-proba", Naziv: "Probna crpka", Jedinica: "kom", Grupa: models.GrupaOprema, Aktivna: true}
	moraProci(t, a.s.SpremiVrstu(a.ctx, vrsta))
	posaljiSve(t, a, b)

	// A zaprima 10 kom i stvara nacrt inventure s prebrojanih 10
	a.zahvat(t, a.sk, Zahvat{Vrsta: models.PrometPrimka, VrstaID: vrsta.ID, Kolicina: 10, Datum: dan.AddDate(0, 0, -5)})
	p := a.inventura(t, a.sk, vrsta.ID, dan, map[string]float64{models.OblikOsnovni: 10})

	// B briše vrstu iz kataloga dok još nema prometa ni nacrta, pa promjena stiže na A
	moraProci(t, b.s.ObrisiVrstu(b.ctx, vrsta.ID))
	posaljiSve(t, b, a)
	if v, err := a.s.repo.GetVrsta(a.ctx, vrsta.ID); err != nil || v != nil {
		t.Fatalf("vrsta mora biti obrisana iz kataloga na A: v=%+v err=%v", v, err)
	}

	// Otvaranje nacrta čuva knjižno stanje 10
	nacrt, err := a.s.Popis(a.ctx, p.ID)
	moraProci(t, err)
	if st := nacrt.StavkaZa(vrsta.ID, models.OblikOsnovni); st.Knjizno != 10 || st.Utvrdjeno != 10 {
		t.Fatalf("otvoren nacrt za obrisanu vrstu: %+v", st)
	}

	// Kad se knjižno stanje (mts_promet) ne da pročitati, zaključenje staje i ništa se ne upisuje
	if _, err := a.baza.Exec(`ALTER TABLE mts_promet RENAME TO mts_promet_sakriven`); err != nil {
		t.Fatal(err)
	}
	if err := a.s.ZakljuciPopis(a.ctx, a.u, a.prava, p.ID); err == nil {
		t.Fatal("zaključenje bez čitljivog knjižnog stanja je prošlo")
	}
	if _, err := a.baza.Exec(`ALTER TABLE mts_promet_sakriven RENAME TO mts_promet`); err != nil {
		t.Fatal(err)
	}
	if cur, err := a.s.repo.GetPopis(a.ctx, p.ID); err != nil || cur.Zakljucen() {
		t.Fatalf("inventura se ne smije zaključiti kad knjižno stanje nije pročitano: %+v %v", cur, err)
	}
	if x := uskladjenjaVrste(t, a.s, p.ID, vrsta.ID); len(x) != 0 {
		t.Fatalf("ne smiju se upisati usklađenja pri grešci čitanja: %+v", x)
	}

	// Zaključenje prolazi, razlika je 0, zaliha ostaje 10 (ne udvostručuje se na 20)
	moraProci(t, a.s.ZakljuciPopis(a.ctx, a.u, a.prava, p.ID))
	if x := uskladjenjaVrste(t, a.s, p.ID, vrsta.ID); len(x) != 0 {
		t.Errorf("očekivano 0 usklađenja za obrisanu vrstu bez razlike, dobiveno: %+v", x)
	}
	stanjeVrste := func() float64 {
		t.Helper()
		stanja, err := a.s.repo.Stanje(a.ctx, a.sk.ID, "", nil)
		moraProci(t, err)
		var sum float64
		for _, st := range stanja {
			if st.VrstaID == vrsta.ID {
				sum += st.Kolicina
			}
		}
		return sum
	}
	if got := stanjeVrste(); got != 10 {
		t.Fatalf("zaliha obrisane vrste poslije zaključenja = %v, očekivano 10", got)
	}

	// Otključavanje čuva knjižno stanje 10 (ne spušta ga na 0)
	moraProci(t, a.s.OtkljucajPopis(a.ctx, a.u, glavniAdmin, p.ID))
	otkljucan, err := a.s.repo.GetPopis(a.ctx, p.ID)
	moraProci(t, err)
	if st := otkljucan.StavkaZa(vrsta.ID, models.OblikOsnovni); st.Knjizno != 10 {
		t.Errorf("otključan nacrt za obrisanu vrstu ima knjižno %v, očekivano 10", st.Knjizno)
	}

	// Izmjena prebrojanog na 7 i ponovno zaključenje daje zalihu točno 7
	nacrt, err = a.s.Popis(a.ctx, p.ID)
	moraProci(t, err)
	postaviPrebrojano(t, nacrt, vrsta.ID, models.OblikOsnovni, 7)
	moraProci(t, a.s.SpremiPopis(a.ctx, a.u, a.prava, nacrt))
	moraProci(t, a.s.ZakljuciPopis(a.ctx, a.u, a.prava, p.ID))
	if got := stanjeVrste(); got != 7 {
		t.Fatalf("zaliha obrisane vrste poslije prebrojavanja na 7 = %v, očekivano 7", got)
	}
}

// Vrsta koja se vodila prazno i napunjeno, a obrisana je iz kataloga: drugo
// računalo je po istoj inventuri već upisalo razliku za napunjeno. Redak
// napunjenog ostaje jedini, pa se razlika ne knjiži dvaput.
func TestObrisanaVrstaSOblicimaNeDobijeDvaRetka(t *testing.T) {
	vrste := map[string]models.VrstaSredstva{}
	knjizno := map[string]float64{"probne-vrece|" + models.OblikPunjeno: 3}
	upisana := []models.Promet{{VrstaID: "probne-vrece", Oblik: models.OblikPunjeno, Kolicina: 2}}
	redak := models.PopisnaStavka{VrstaID: "probne-vrece", Oblik: models.OblikPunjeno, Utvrdjeno: 5, Knjizno: 3}
	dodan := redak
	dodan.Dodano = true

	for ime, c := range map[string]struct{ stavke, zelim []models.PopisnaStavka }{
		"redak je u nacrtu": {[]models.PopisnaStavka{redak}, []models.PopisnaStavka{redak}},
		"nacrt ga još nema": {nil, []models.PopisnaStavka{dodan}},
	} {
		got := osvjeziStavkeNacrta(c.stavke, vrste, nil, knjizno, upisana)
		if !slices.Equal(got, c.zelim) {
			t.Errorf("%s: %+v", ime, got)
		}
		if b := bezRetka(got, vrste, upisana); len(b) != 0 {
			t.Errorf("%s: zaključenje bi stalo zbog %v", ime, b)
		}
	}
	naziv := "sredstvo obrisano iz kataloga (probne-vrece) (" + models.OblikNaziv(models.OblikPunjeno) + ")"
	if b := bezRetka(nil, vrste, upisana); !slices.Equal(b, []string{naziv}) {
		t.Errorf("bez retka: %q", b)
	}
	if err := (praznaInventura{upisana: upisana}).vecPrebrojano(); err == nil || !strings.Contains(err.Error(), naziv+" 2") {
		t.Errorf("prazna inventura: %v", err)
	}
}
