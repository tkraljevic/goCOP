package service

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// List koji program otvori da bi upisao napomenu o aktu nema osoblja ni
// strojeva, a sljedeći list koji otvori izvođač dobiva ih sa zadnjeg lista
// na kojem ih ima
func TestListZbogAktaNemaPosade(t *testing.T) {
	p := novaUpisiProba(t)
	ctx := context.Background()
	izvodjac, perms := sektorski("B")
	dan := func(d int) time.Time { return time.Date(2026, time.October, d, 0, 0, 0, 0, models.Zagreb) }
	radni := &models.JournalSheet{JournalID: p.uslugaB.ID, Date: dan(5), Staff: "Radnik: 5", Machines: "Bager: 2", CreatedBy: izvodjac.ID.String()}
	if err := p.repo.SaveSheet(ctx, radni); err != nil {
		t.Fatal(err)
	}
	akt := &models.Akt{Ovjerio: "Nina Nadzorić", Dionice: []models.AktDionica{{Code: "P.1.1"}}}
	if err := p.s.NapomenaNadzoraIzAkta(ctx, p.uslugaB, dan(8), akt, "redovna obrana"); err != nil {
		t.Fatal(err)
	}
	listovi, err := p.repo.ListSheets(ctx, p.uslugaB.ID)
	if err != nil || len(listovi) != 2 {
		t.Fatalf("listova %d: %v", len(listovi), err)
	}
	if l := listovi[0]; !l.Date.Equal(dan(8)) || l.Staff != "" || l.Machines != "" || l.EntryCount != 1 {
		t.Errorf("list koji je otvorio program: osoblje %q, strojevi %q, upisa %d", l.Staff, l.Machines, l.EntryCount)
	}
	novi, err := p.s.NewSheet(ctx, izvodjac, perms, p.oUB, p.uslugaB, dan(9), "")
	if err != nil {
		t.Fatal(err)
	}
	if novi.Staff != radni.Staff || novi.Machines != radni.Machines {
		t.Errorf("novi list: osoblje %q, strojevi %q", novi.Staff, novi.Machines)
	}
}

// Preskače se samo prazan list koji je otvorio program; prazan list koji je
// otvorila osoba znači da tog dana nitko nije radio
func TestZadnjaPosada(t *testing.T) {
	pun := models.JournalSheet{Staff: "Radnik: 5", Machines: "Bager: 2", CreatedBy: "osoba"}
	for ime, z := range map[string]struct {
		listovi           []models.JournalSheet
		osoblje, strojevi string
	}{
		"bez listova":             {nil, "", ""},
		"samo list programa":      {[]models.JournalSheet{{}}, "", ""},
		"list programa pa radni":  {[]models.JournalSheet{{}, pun}, "Radnik: 5", "Bager: 2"},
		"list osobe bez posade":   {[]models.JournalSheet{{CreatedBy: "osoba"}, pun}, "", ""},
		"list programa, dopunjen": {[]models.JournalSheet{{Staff: "Radnik: 1"}, pun}, "Radnik: 1", ""},
		"list programa s bagerom": {[]models.JournalSheet{{Machines: "Bager: 1"}, pun}, "", "Bager: 1"},
		"dva lista osobe, noviji": {[]models.JournalSheet{{Staff: "Radnik: 3", CreatedBy: "osoba"}, pun}, "Radnik: 3", ""},
	} {
		if o, s := zadnjaPosada(z.listovi); o != z.osoblje || s != z.strojevi {
			t.Errorf("%s: %q, %q", ime, o, s)
		}
	}
}
