package service

import (
	"context"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
)

// Izvješće za 31. 12. slaže se 1. 1. ujutro, kad je novi godišnji dnevnik
// COP-a već otvoren: zapisi od jučer su u starom dnevniku, bio on još otvoren
// ili zaključen
func TestIzvjesceSektoraNaPrijelazuGodine(t *testing.T) {
	zg := func(g int, m time.Month, d, h int) time.Time { return time.Date(g, m, d, h, 0, 0, 0, models.Zagreb) }
	silvestrovo, novaGodina := zg(2026, time.December, 31, 0), zg(2027, time.January, 1, 0)
	for ime, kraj := range map[string]*time.Time{"stari otvoren": nil, "stari zaključen": &silvestrovo} {
		t.Run(ime, func(t *testing.T) {
			o := novaOkolinaIzvjesca(t)
			ctx := context.Background()
			dnevnik := func(sektor, naziv string, od time.Time, do *time.Time, prijepis bool) *models.Journal {
				j := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: sektor, Title: naziv, Year: od.Year(), StartedAt: &od, EndedAt: do, Reconstruction: prijepis}
				if err := o.dnevnici.SaveJournal(ctx, j); err != nil {
					t.Fatal(err)
				}
				return j
			}
			studeni := zg(2026, time.November, 20, 0)
			raniji := dnevnik("P", "Dnevnik COP-a, studeni", zg(2026, time.November, 10, 0), &studeni, false)
			stari := dnevnik("P", "Dnevnik COP-a, 2026.", zg(2026, time.December, 30, 9), kraj, false)
			novi := dnevnik("P", "Dnevnik COP-a, 2027.", novaGodina, nil, false)
			prijepis := dnevnik("P", "Prijepis", zg(2026, time.December, 1, 0), nil, true)
			tudji := dnevnik("Q", "Dnevnik drugog sektora", zg(2026, time.December, 1, 0), nil, false)
			zapis := func(j *models.Journal, kad time.Time, vrsta, tekst string) string {
				e := &models.JournalEntry{JournalID: j.ID, Date: pocetakDana(kad), HappenedAt: &kad, Kind: vrsta, Text: tekst, UserName: "Ana Anić"}
				if err := o.dnevnici.SaveEntry(ctx, e); err != nil {
					t.Fatal(err)
				}
				return e.ID
			}
			zapis(raniji, zg(2026, time.November, 15, 10), models.EntryKindReport, "dojava iz studenog")
			dojava := zapis(stari, zg(2026, time.December, 31, 14), models.EntryKindReport, "voda na nasipu")
			zapis(stari, zg(2026, time.December, 31, 19), models.EntryKindDuty, "preuzimanje dežurstva")
			zapis(stari, zg(2026, time.December, 30, 12), models.EntryKindReport, "dojava dan prije")
			nova := zapis(novi, zg(2027, time.January, 1, 6), models.EntryKindReport, "dojava na Novu godinu")
			zapis(prijepis, zg(2026, time.December, 31, 10), models.EntryKindReport, "iz prijepisa")
			zapis(tudji, zg(2026, time.December, 31, 11), models.EntryKindReport, "iz drugog sektora")

			for _, x := range []struct {
				dan  time.Time
				zeli []string
			}{{silvestrovo, []string{dojava}}, {silvestrovo.UTC(), []string{dojava}}, {novaGodina, []string{nova}}, {zg(2026, time.November, 16, 0), nil}} {
				z, err := o.svc.ZapisiDana(ctx, "P", x.dan)
				if err != nil || !slices.Equal(idZapisa(z), x.zeli) {
					t.Errorf("%s: %+v, želim %v (%v)", x.dan, z, x.zeli, err)
				}
			}
			iz, err := o.svc.PredlozakSektora(ctx, "P", silvestrovo)
			if err != nil || !slices.Equal(idZapisa(iz.Sadrzaj.Zapisi), []string{dojava}) || iz.JournalID != novi.ID {
				t.Fatalf("predložak: %+v (%v)", iz, err)
			}
		})
	}
}

// Kad se izvješća ili dnevnici ne daju pročitati, predložak se ne slaže od
// onoga što je ostalo, nego se javi greška.
func TestPredlozakSektoraKadSeNeCita(t *testing.T) {
	for _, tablica := range []string{"sektorska_izvjesca", "dnevna_izvjesca", "journals"} {
		t.Run(tablica, func(t *testing.T) {
			o := novaOkolinaIzvjesca(t)
			if _, err := o.baza.Exec(`ALTER TABLE ` + tablica + ` RENAME TO maknuta`); err != nil {
				t.Fatal(err)
			}
			if iz, err := o.svc.PredlozakSektora(context.Background(), "P", danas()); err == nil || iz != nil {
				t.Errorf("predložak: %+v (%v)", iz, err)
			}
		})
	}
}

func idZapisa(zapisi []models.ZapisUIzvjescu) []string {
	var out []string
	for _, z := range zapisi {
		out = append(out, z.ID)
	}
	return out
}

// Kad su istog dana otvorena dva dnevnika sektora, u izvješće mogu zapisi
// oba, najprije iz ranije otvorenog
func TestZapisiDanaIzDvaDnevnika(t *testing.T) {
	o := novaOkolinaIzvjesca(t)
	ctx := context.Background()
	dan := danas()
	var zeli []string
	for i, danaPrije := range []int{5, 2} {
		od := dan.AddDate(0, 0, -danaPrije)
		j := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: "Dnevnik COP-a", Year: od.Year(), StartedAt: &od}
		if err := o.dnevnici.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
		podrucje := 1 + 98*i
		e := &models.JournalEntry{JournalID: j.ID, Date: dan, Kind: models.EntryKindReport, Podrucje: &podrucje, Place: "Primjerovo", Text: "voda raste", ReportedBy: "Iva Ivić"}
		if err := o.dnevnici.SaveEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
		zeli = append(zeli, e.ID)
	}
	z, err := o.svc.ZapisiDana(ctx, "P", dan)
	if err != nil || !slices.Equal(idZapisa(z), zeli) {
		t.Fatalf("zapisi: %+v (%v)", z, err)
	}
	if z[0].Tekst != "Primjerovo: voda raste" || z[0].Javio != "Iva Ivić" || z[0].Vrijeme != "" || z[0].Podrucje == "" || z[1].Podrucje != "BP 99" {
		t.Errorf("zapis u izvješću: %+v", z)
	}
	if z, err := o.svc.ZapisiDana(ctx, "", dan); err != nil || z != nil {
		t.Errorf("bez sektora: %+v (%v)", z, err)
	}
	// greška čitanja se javlja, ne izgleda kao dan bez zapisa
	if _, err := o.baza.Exec(`DROP TABLE journal_entries`); err != nil {
		t.Fatal(err)
	}
	if _, err := o.svc.ZapisiDana(ctx, "P", dan); err == nil {
		t.Error("nečitljivi zapisi moraju dati grešku")
	}
	o.baza.Close()
	if _, err := o.svc.ZapisiDana(ctx, "P", dan); err == nil {
		t.Error("nečitljivi dnevnici moraju dati grešku")
	}
}
