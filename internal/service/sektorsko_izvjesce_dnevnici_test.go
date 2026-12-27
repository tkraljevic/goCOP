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

func TestSektorskoIzvjesceNaknadniDnevnik(t *testing.T) {
	ctx := context.Background()
	otvoriDnevnik := func(t *testing.T, o *okolinaIzvjesca, naziv string, od time.Time, do *time.Time, prijepis bool) *models.Journal {
		t.Helper()
		j := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: naziv, Year: od.Year(), StartedAt: &od, EndedAt: do, Reconstruction: prijepis}
		if err := o.dnevnici.SaveJournal(ctx, j); err != nil {
			t.Fatal(err)
		}
		return j
	}
	dodajZapis := func(t *testing.T, o *okolinaIzvjesca, j *models.Journal, dan time.Time, tekst string) string {
		t.Helper()
		e := &models.JournalEntry{JournalID: j.ID, Date: dan, Kind: models.EntryKindReport, Text: tekst, UserName: "Ana Anić"}
		if err := o.dnevnici.SaveEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
		return e.ID
	}

	t.Run("nacrt bez dnevnika pa otvoren dnevnik i samo pregled", func(t *testing.T) {
		o := novaOkolinaIzvjesca(t)
		dan := danas().AddDate(0, 0, -1)
		nacrt := &models.SektorskoIzvjesce{Sektor: "P", Dan: dan, Sadrzaj: models.SektorskiSadrzaj{Hidrometeo: "Kiša."}}
		if err := o.svc.SpremiSektorsko(ctx, o.pero, o.upravaP, nacrt, nil, nil); err != nil {
			t.Fatal(err)
		}
		if nacrt.JournalID != "" {
			t.Fatalf("prije otvaranja dnevnika: JournalID = %q", nacrt.JournalID)
		}
		prijeUpdated := nacrt.UpdatedAt

		dnevnik := otvoriDnevnik(t, o, "Dnevnik COP-a", dan, nil, false)
		zapisID := dodajZapis(t, o, dnevnik, dan, "Voda raste na nasipu.")

		// Otvaranje (PredlozakSektora) nalazi dnevnik u memoriji, ali ništa ne upisuje u bazu.
		pr, err := o.svc.PredlozakSektora(ctx, "P", dan)
		if err != nil {
			t.Fatal(err)
		}
		if pr.ID != nacrt.ID || pr.JournalID != dnevnik.ID {
			t.Fatalf("predložak poslije otvaranja dnevnika: ID=%q JournalID=%q, želim %q", pr.ID, pr.JournalID, dnevnik.ID)
		}
		uBazi, err := o.svc.GetSektorsko(ctx, nacrt.ID)
		if err != nil || uBazi.JournalID != "" || !uBazi.UpdatedAt.Equal(prijeUpdated) {
			t.Fatalf("otvaranje je upisalo u bazu: JournalID=%q UpdatedAt=%v (prije %v) err=%v", uBazi.JournalID, uBazi.UpdatedAt, prijeUpdated, err)
		}

		// Ponovno spremanje prihvaća zapis, a izvješće ostaje u istom kanalu.
		izmjena := &models.SektorskoIzvjesce{ID: nacrt.ID, Sektor: "P", Dan: dan, Sadrzaj: nacrt.Sadrzaj}
		if err := o.svc.SpremiSektorsko(ctx, o.pero, o.upravaP, izmjena, nil, []string{zapisID}); err != nil {
			t.Fatal(err)
		}
		spremljeno, err := o.svc.GetSektorsko(ctx, nacrt.ID)
		if err != nil || spremljeno.JournalID != "" || !slices.Equal(idZapisa(spremljeno.Sadrzaj.Zapisi), []string{zapisID}) {
			t.Fatalf("u bazi poslije spremanja: JournalID=%q zapisi=%v err=%v", spremljeno.JournalID, spremljeno.Sadrzaj.Zapisi, err)
		}
		var kanala, verzija int
		if err := o.baza.QueryRow(`SELECT count(DISTINCT channel), count(*) FROM record_versions WHERE entity = 'sektorska_izvjesca' AND entity_id = ?`,
			nacrt.ID).Scan(&kanala, &verzija); err != nil || kanala != 1 || verzija != 2 {
			t.Fatalf("verzije izvješća: %d u %d kanala (%v), želim 2 u jednom", verzija, kanala, err)
		}
	})

	t.Run("dnevnik otvoren tek za idući dan", func(t *testing.T) {
		o := novaOkolinaIzvjesca(t)
		dan := danas().AddDate(0, 0, -2)
		iduciDan := danas().AddDate(0, 0, -1)
		nacrt := &models.SektorskoIzvjesce{Sektor: "P", Dan: dan, Sadrzaj: models.SektorskiSadrzaj{Hidrometeo: "Vedro."}}
		if err := o.svc.SpremiSektorsko(ctx, o.pero, o.upravaP, nacrt, nil, nil); err != nil {
			t.Fatal(err)
		}

		// Zaključen dnevnik od idućeg dana: novo izvješće ne dobiva dnevnik, pa ni nacrt.
		kraj := iduciDan
		otvoriDnevnik(t, o, "Zaključeni idući dan", iduciDan, &kraj, false)
		pr, err := o.svc.PredlozakSektora(ctx, "P", dan)
		if err != nil || pr.JournalID != "" {
			t.Fatalf("uz zaključeni dnevnik: JournalID=%q err=%v", pr.JournalID, err)
		}

		// Otvoren dnevnik od idućeg dana: isto pravilo kao za novo izvješće.
		otvoren := otvoriDnevnik(t, o, "Otvoreni idući dan", iduciDan, nil, false)
		novoZaUsporedbu, err := o.svc.PredlozakSektora(ctx, "P", danas().AddDate(0, 0, -3))
		if err != nil {
			t.Fatal(err)
		}
		pr, err = o.svc.PredlozakSektora(ctx, "P", dan)
		if err != nil || pr.JournalID != novoZaUsporedbu.JournalID || pr.JournalID != otvoren.ID {
			t.Fatalf("otvaranje uz dnevnik od idućeg dana: %q, novo=%q, očekivano %q (%v)", pr.JournalID, novoZaUsporedbu.JournalID, otvoren.ID, err)
		}
	})

	t.Run("dva dnevnika i čuvanje ranije veze", func(t *testing.T) {
		o := novaOkolinaIzvjesca(t)
		dan := danas().AddDate(0, 0, -1)
		nacrt := &models.SektorskoIzvjesce{Sektor: "P", Dan: dan, Sadrzaj: models.SektorskiSadrzaj{Hidrometeo: "Oblačno."}}
		if err := o.svc.SpremiSektorsko(ctx, o.pero, o.upravaP, nacrt, nil, nil); err != nil {
			t.Fatal(err)
		}
		stariji := otvoriDnevnik(t, o, "Stariji otvoreni", dan.AddDate(0, 0, -3), nil, false)
		noviji := otvoriDnevnik(t, o, "Noviji otvoreni", dan, nil, false)
		otvoriDnevnik(t, o, "Prijepis noviji", danas(), nil, true)
		z1 := dodajZapis(t, o, stariji, dan, "Dojava iz starijeg.")
		z2 := dodajZapis(t, o, noviji, dan, "Dojava iz novijeg.")

		// Nacrt bez dnevnika dobiva najnoviji otvoreni (bez prijepisa), isto kao novo izvješće.
		pr, err := o.svc.PredlozakSektora(ctx, "P", dan)
		if err != nil || pr.JournalID != noviji.ID {
			t.Fatalf("dva dnevnika pri otvaranju: JournalID=%q, očekivano %q (%v)", pr.JournalID, noviji.ID, err)
		}
		izmjena := &models.SektorskoIzvjesce{ID: nacrt.ID, Sektor: "P", Dan: dan, Sadrzaj: nacrt.Sadrzaj}
		if err := o.svc.SpremiSektorsko(ctx, o.pero, o.upravaP, izmjena, nil, []string{z1, z2}); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(idZapisa(izmjena.Sadrzaj.Zapisi), []string{z1, z2}) {
			t.Fatalf("dva dnevnika pri spremanju: zapisi=%v", izmjena.Sadrzaj.Zapisi)
		}

		// Izvješće koje je od početka uz dnevnik zadrži tu vezu i kad se
		// poslije otvori noviji.
		vezano := &models.SektorskoIzvjesce{Sektor: "P", Dan: danas(), Sadrzaj: models.SektorskiSadrzaj{Hidrometeo: "Vedro."}}
		if err := o.svc.SpremiSektorsko(ctx, o.pero, o.upravaP, vezano, nil, nil); err != nil || vezano.JournalID != noviji.ID {
			t.Fatalf("novo izvješće uz dnevnik: JournalID=%q (%v)", vezano.JournalID, err)
		}
		treci := otvoriDnevnik(t, o, "Treći najnoviji", danas(), nil, false)
		if treci.ID == noviji.ID {
			t.Fatal("isti ID dnevnika")
		}
		pr2, err := o.svc.PredlozakSektora(ctx, "P", danas())
		if err != nil || pr2.JournalID != noviji.ID {
			t.Fatalf("ranija veza pri otvaranju: JournalID=%q, očekivano %q (%v)", pr2.JournalID, noviji.ID, err)
		}
		izmjena2 := &models.SektorskoIzvjesce{ID: vezano.ID, Sektor: "P", Dan: danas(), Sadrzaj: models.SektorskiSadrzaj{Hidrometeo: "Dopunjeno."}}
		if err := o.svc.SpremiSektorsko(ctx, o.pero, o.upravaP, izmjena2, nil, nil); err != nil {
			t.Fatal(err)
		}
		if izmjena2.JournalID != noviji.ID {
			t.Fatalf("ranija veza pri spremanju: JournalID=%q, očekivano %q", izmjena2.JournalID, noviji.ID)
		}
	})

	t.Run("predano izvješće bez dnevnika ne mijenja se", func(t *testing.T) {
		o := novaOkolinaIzvjesca(t)
		dan := danas().AddDate(0, 0, -1)
		iz := &models.SektorskoIzvjesce{Sektor: "P", Dan: dan, Sadrzaj: models.SektorskiSadrzaj{Hidrometeo: "Predano bez dnevnika."}}
		if err := o.svc.SpremiSektorsko(ctx, o.pero, o.upravaP, iz, nil, nil); err != nil {
			t.Fatal(err)
		}
		if err := o.svc.PredajSektorsko(ctx, o.pero, o.upravaP, iz.ID); err != nil {
			t.Fatal(err)
		}
		predano, err := o.svc.GetSektorsko(ctx, iz.ID)
		if err != nil {
			t.Fatal(err)
		}

		otvoriDnevnik(t, o, "Naknadni dnevnik", dan, nil, false)

		pr, err := o.svc.PredlozakSektora(ctx, "P", dan)
		if err != nil || pr.JournalID != "" || !pr.Predano() {
			t.Fatalf("predložak predanog: JournalID=%q predano=%v err=%v", pr.JournalID, pr.Predano(), err)
		}
		bezPromjene := &models.SektorskoIzvjesce{ID: iz.ID, Sektor: "P", Dan: dan, Sadrzaj: iz.Sadrzaj}
		if err := o.svc.SpremiSektorsko(ctx, o.pero, o.upravaP, bezPromjene, nil, nil); err != nil {
			t.Fatal(err)
		}
		uBazi, err := o.svc.GetSektorsko(ctx, iz.ID)
		if err != nil || uBazi.JournalID != "" || !uBazi.Predano() || !uBazi.UpdatedAt.Equal(predano.UpdatedAt) {
			t.Fatalf("predano poslije spremanja bez promjene: JournalID=%q predano=%v updated=%v (prije %v) err=%v", uBazi.JournalID, uBazi.Predano(), uBazi.UpdatedAt, predano.UpdatedAt, err)
		}
		o.svc.DopuniDnevnikSektorskog(ctx, nil)
	})
}
