package service

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Akt ovjeren 31. 12. s „Vrijedi od” u novoj godini upisan je u stari dnevnik
// s danom od kojeg vrijedi. Kad se taj dnevnik zaključi 31. 12., zapis i dalje
// ulazi u izvješće sektora za svoj dan, a ne ulazi ni u jedan drugi.
func TestAktNajavljenUnaprijedUIzvjescuPoslijeZakljucenja(t *testing.T) {
	o := novaOkolinaIzvjesca(t)
	ctx := context.Background()
	zg := func(g int, m time.Month, d int) time.Time { return time.Date(g, m, d, 0, 0, 0, 0, models.Zagreb) }
	js := NewJournalService(o.dnevnici, nil, nil)
	od, kraj, novaGodina, zadnjiDan := zg(2026, time.December, 30), zg(2026, time.December, 31), zg(2027, time.January, 1), zg(2027, time.January, 7)
	stari := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik 2026.", Year: 2026, StartedAt: &od}
	if err := o.dnevnici.SaveJournal(ctx, stari); err != nil {
		t.Fatal(err)
	}
	izAkta := func(kad time.Time, tekst string) string {
		bp := 1
		e := &models.JournalEntry{Date: kad, HappenedAt: &kad, Kind: models.EntryKindNotice, Podrucje: &bp, Text: tekst, ReportedBy: izvorAkta + "P-1/2027", UserName: "Pero Perić"}
		if err := js.ZapisIzAkta(ctx, stari, e); err != nil {
			t.Fatal(err)
		}
		return e.ID
	}
	prvi, zadnji := izAkta(novaGodina, "Redovna obrana P-2/2027"), izAkta(zadnjiDan, "Prestanak obrane P-3/2027")

	u := &models.User{ID: uuid.New(), FullName: "Pero Perić"}
	zatvoren := models.Journal{ID: stari.ID, CentarSektor: "P", Title: stari.Title, StartedAt: &od, EndedAt: &kraj}
	if err := js.SpremiCOPDnevnik(ctx, u, &models.UserPermissions{IsGlobalAdmin: true, User: *u}, &zatvoren); err != nil {
		t.Fatal(err)
	}
	if err := o.dnevnici.SaveJournal(ctx, &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik 2027.", Year: 2027, StartedAt: &novaGodina}); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		dan  time.Time
		zeli []string
	}{{kraj, nil}, {novaGodina, []string{prvi}}, {zg(2027, time.January, 2), nil}, {zadnjiDan, []string{zadnji}}} {
		if z, err := o.svc.ZapisiDana(ctx, "P", x.dan); err != nil || !slices.Equal(idZapisa(z), x.zeli) {
			t.Errorf("%s: %+v (%v), želim %v", x.dan.Format("2. 1. 2006."), z, err, x.zeli)
		}
	}
}

// Zaključen dnevnik čita se od dana otvaranja do sedmog dana poslije
// zaključenja: dalje od toga akt ne može biti najavljen
func TestMozeImatiZapisDana(t *testing.T) {
	dan := func(d int) time.Time { return time.Date(2027, time.March, d, 0, 0, 0, 0, models.Zagreb) }
	od, kraj := dan(10), dan(20)
	for _, x := range []struct {
		j    models.Journal
		dan  time.Time
		zeli bool
	}{
		{models.Journal{StartedAt: &od, EndedAt: &kraj}, dan(9), false},
		{models.Journal{StartedAt: &od, EndedAt: &kraj}, dan(10), true},
		{models.Journal{StartedAt: &od, EndedAt: &kraj}, dan(27), true}, // 28. 3. pomiče se sat
		{models.Journal{StartedAt: &od, EndedAt: &kraj}, dan(28), false},
		{models.Journal{EndedAt: &kraj}, dan(1), true},
		{models.Journal{StartedAt: &od}, dan(31), true},
	} {
		if ima := mozeImatiZapisDana(x.j, x.dan); ima != x.zeli {
			t.Errorf("%s: %v, želim %v", x.dan.Format("2. 1. 2006."), ima, x.zeli)
		}
	}
}
