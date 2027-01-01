package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Kad osoba preuzme ili preda dežurstvo na temelju ranije učitanog dnevnika,
// a naslovnica je u međuvremenu promijenjena u bazi, dežurstvo ne smije
// vratiti staru naslovnicu. Isto vrijedi i obratno: spremanje zaglavlja ne
// briše dežurnog koji je u međuvremenu preuzeo dežurstvo.
func TestDezurstvoINaslovnicaNeGazeJednoDrugo(t *testing.T) {
	o := novaOkolinaDezurstava(t)
	ctx := context.Background()

	stari := *o.dnevnik
	stari2 := *o.dnevnik
	izm := *o.dnevnik
	izm.Title = "Dnevnik COP-a — ažurirano zaglavlje"
	izm.Notes = "nova napomena uprave"
	if err := o.svc.SpremiCOPDnevnik(ctx, o.uprava, o.ovlUprav, &izm); err != nil {
		t.Fatalf("SpremiCOPDnevnik: %v", err)
	}

	// preuzimanje sa starom kopijom dnevnika ne vraća stari naziv ni napomenu
	if err := o.svc.PreuzmiDezurstvo(ctx, o.pperic, o.ovlPero, o.opseg, &stari); err != nil {
		t.Fatalf("PreuzmiDezurstvo: %v", err)
	}
	got, err := o.svc.GetJournal(ctx, o.dnevnik.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Dnevnik COP-a — ažurirano zaglavlje" || got.Notes != "nova napomena uprave" || got.DezurniID != o.pperic.ID.String() {
		t.Fatalf("nakon preuzimanja: naziv=%q napomena=%q dezurni=%q", got.Title, got.Notes, got.DezurniID)
	}

	// spremanje zaglavlja čuva aktivnog dežurnog
	kraj := time.Now().In(models.Zagreb).AddDate(0, 0, 1)
	izm2 := models.Journal{ID: o.dnevnik.ID, Title: "Dnevnik COP-a — kraj", StartedAt: got.StartedAt, EndedAt: &kraj, Notes: "zaključuje se"}
	if err := o.svc.SpremiCOPDnevnik(ctx, o.uprava, o.ovlUprav, &izm2); err != nil {
		t.Fatalf("SpremiCOPDnevnik s dežurnim: %v", err)
	}
	if izm2.DezurniID != o.pperic.ID.String() {
		t.Fatalf("spremanje zaglavlja izgubilo je dežurnog: %+v", izm2)
	}

	// predaja sa starijom kopijom dnevnika ne briše noviji naziv ni kraj
	stariZaPredaju := *got
	stariZaPredaju2 := *got
	if err := o.svc.PredajDezurstvo(ctx, o.pperic, o.ovlPero, &stariZaPredaju); err != nil {
		t.Fatalf("PredajDezurstvo: %v", err)
	}
	got2, err := o.svc.GetJournal(ctx, o.dnevnik.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got2.Title != "Dnevnik COP-a — kraj" || got2.EndedAt == nil || got2.NetkoDezura() {
		t.Fatalf("nakon predaje: naziv=%q kraj=%v dezura=%v", got2.Title, got2.EndedAt, got2.NetkoDezura())
	}

	// preuzimanje sa starom kopijom odbija se ako je dnevnik u bazi u međuvremenu zaključen
	if err := o.svc.PreuzmiDezurstvo(ctx, o.pperic, o.ovlPero, o.opseg, &stari2); err == nil || !strings.Contains(err.Error(), "zaključen") {
		t.Errorf("preuzimanje na zaključenom dnevniku preko stare kopije: %v", err)
	}

	// predaja odbija ako je dnevnik u bazi u međuvremenu ovjeren
	ovjera := time.Now().UTC()
	if _, err := o.baza.Exec(`UPDATE journals SET zakljucio_id = 'u-vod', zakljucio = 'Pero', zakljuceno_at = ? WHERE id = ?`, ovjera, o.dnevnik.ID); err != nil {
		t.Fatal(err)
	}
	if err := o.svc.PredajDezurstvo(ctx, o.pperic, o.ovlPero, &stariZaPredaju2); err == nil || !strings.Contains(err.Error(), "ovjereni") {
		t.Errorf("predaja na ovjerenom dnevniku preko stare kopije: %v", err)
	}
}

// Greške za nepostojeći dnevnik i zapis spajanja na zidu.
func TestDnevnikPomocneGraneIZidSpajanje(t *testing.T) {
	if err := poNestalomDnevniku(repository.ErrDnevnikNijePronaden); err == nil || !strings.Contains(err.Error(), "nije pronađen") {
		t.Errorf("poNestalomDnevniku: %v", err)
	}
	if err := poNestalomDnevnikuCOP(repository.ErrDnevnikNijePronaden); err == nil || !strings.Contains(err.Error(), "nije pronađen") {
		t.Errorf("poNestalomDnevnikuCOP: %v", err)
	}
	o := novaOkolinaDezurstava(t)
	ctx := context.Background()
	// spremanje zaglavlja kad je dnevnik u međuvremenu ovjeren između čitanja i upisa
	pocetak := *o.dnevnik.StartedAt
	if err := o.svc.spremiZaglavljeCOP(ctx, o.ovlUprav, &models.Journal{ID: o.dnevnik.ID, StartedAt: &pocetak, EndedAt: nil, Title: "Novi"}); err != nil {
		t.Fatalf("spremiZaglavljeCOP: %v", err)
	}
	// smijeZaglavljeCOP unutar IzmijeniDnevnik: neovlaštena osoba pada u provjeri
	if err := o.svc.SpremiCOPDnevnik(ctx, o.pperic, o.ovlPero, &models.Journal{ID: o.dnevnik.ID, StartedAt: &pocetak}); err == nil {
		t.Error("neovlaštena izmjena zaglavlja je prošla")
	}
	// nedostaje početak kod otvaranja i kraj prije početka kod izmjene zaglavlja
	if err := o.svc.SpremiCOPDnevnik(ctx, o.uprava, o.ovlUprav, &models.Journal{CentarSektor: o.dnevnik.CentarSektor}); err == nil || !strings.Contains(err.Error(), "početak") {
		t.Errorf("otvaranje bez početka: %v", err)
	}
	prijePocetka := pocetak.AddDate(0, 0, -2)
	if err := o.svc.SpremiCOPDnevnik(ctx, o.uprava, o.ovlUprav, &models.Journal{ID: o.dnevnik.ID, StartedAt: &pocetak, EndedAt: &prijePocetka}); err == nil || !strings.Contains(err.Error(), "prije početka") {
		t.Errorf("kraj prije početka: %v", err)
	}
	// zapis spajanja (isto UpdatedAt kao prethodna verzija) ne stvara dvostruki događaj na zidu
	kraj := time.Date(2026, 9, 22, 0, 0, 0, 0, models.Zagreb)
	isto := time.Date(2026, 9, 22, 10, 0, 0, 0, time.UTC)
	var d Dogadjaj
	if promjenaDnevnika(&d, models.Journal{EndedAt: &kraj, UpdatedAt: isto}, models.Journal{UpdatedAt: isto}) {
		t.Errorf("zapis spajanja stvorio je događaj na zidu: %+v", d)
	}
	// stvarno zaključenje (različito UpdatedAt) i dalje stvara događaj na zidu
	if !promjenaDnevnika(&d, models.Journal{EndedAt: &kraj, UpdatedAt: isto.Add(time.Second)}, models.Journal{UpdatedAt: isto}) || d.Naslov != "Zaključen dnevnik COP-a" {
		t.Errorf("stvarno zaključenje nije stvorilo događaj: %+v", d)
	}
}
