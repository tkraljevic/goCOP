package bp16

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
)

// radovi je evidencija A.02 s po jednim izvođačevim upisom za svaki zadani
// dan 2025.; oznaka zapisa je redni broj dana u godini
func radovi(dani ...string) probniIzvor {
	var redci []string
	for _, d := range dani {
		var mjesec, dan int
		if _, err := fmt.Sscanf(d, "%d-%d", &mjesec, &dan); err != nil {
			panic(err)
		}
		redci = append(redci, fmt.Sprintf(`{"id":%d,"datum":"2025-%02d-%02d","upis":"Rad %02d-%02d","user_created":"u-izv"}`, mjesec*100+dan, mjesec, dan, mjesec, dan))
	}
	src := izvorRadova()
	src.zbirke["a02_evidencija_radova"] = raw(redci...)
	src.zbirke["a03_evidencija_radova"] = nil
	return src
}

func dnevnik2025() string { return db.StableID("bp16-journal", "A.02-2025").String() }

// brojeviDnevnika su brojevi listova i upisa dnevnika 2025., svaki po redu
func brojeviDnevnika(t *testing.T, deps JournalDeps) (listovi, upisi []int) {
	t.Helper()
	ctx := context.Background()
	ls, err := deps.Journals.ListSheets(ctx, dnevnik2025())
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range ls {
		listovi = append(listovi, l.Number)
	}
	us, err := deps.Journals.EntriesForJournal(ctx, dnevnik2025())
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range us {
		upisi = append(upisi, u.Number)
	}
	slices.Sort(listovi)
	slices.Sort(upisi)
	return listovi, upisi
}

// razdobljeDnevnika je „od – do” dnevnika 2025.
func razdobljeDnevnika(t *testing.T, deps JournalDeps) string {
	t.Helper()
	j, err := deps.Journals.GetJournal(context.Background(), dnevnik2025())
	if err != nil || j == nil {
		t.Fatalf("dnevnik 2025: %v", err)
	}
	return j.StartedAt.In(models.Zagreb).Format("2006-01-02") + " – " + j.EndedAt.In(models.Zagreb).Format("2006-01-02")
}

func brojVerzija(t *testing.T, baza *sql.DB) int {
	t.Helper()
	var n int
	if err := baza.QueryRow(`SELECT COUNT(*) FROM record_versions`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Upis koji je u goCOP-u ispravljen ili storniran ostaje takav i poslije
// ponovljenog uvoza. Prije je uvoz vratio stari tekst i maknuo storno, i to
// kao novu verziju, pa je razmjenom prepisao i druga računala.
func TestPonovniUvozDnevnikaNeDiraPostojece(t *testing.T) {
	baza, deps := bazaDnevnika(t)
	ctx := context.Background()
	src := radovi("1-10", "2-5")
	if _, err := RunJournals(ctx, src, deps); err != nil {
		t.Fatal(err)
	}
	prvi, err := deps.Journals.GetEntry(ctx, oznakaUpisa("a02_evidencija_radova", 110))
	if err != nil || prvi == nil {
		t.Fatalf("prvi upis: %v", err)
	}
	prvi.Text, prvi.Voided, prvi.VoidReason = "Ispravljeno rukom", true, "krivi dan"
	if err := deps.Journals.SaveEntry(ctx, prvi); err != nil {
		t.Fatal(err)
	}
	prije := brojVerzija(t, baza)
	for _, suho := range []bool{true, false} {
		deps.DryRun = suho
		rep, err := RunJournals(ctx, src, deps)
		if err != nil || rep.Entries != 0 || rep.Notes != 0 || rep.PostojiUpisa != 2 || rep.PostojiListova != 2 || rep.PostojiDnevnika != 1 {
			t.Fatalf("suho %v: %+v, %v", suho, rep, err)
		}
		if !strings.Contains(rep.Summary(), "već postoji i ostaje kakvo jest: 1 dnevnika, 2 listova, 2 upisa") {
			t.Errorf("sažetak: %s", rep.Summary())
		}
	}
	u, err := deps.Journals.GetEntry(ctx, prvi.ID)
	if err != nil || u.Text != "Ispravljeno rukom" || !u.Voided || u.VoidReason != "krivi dan" {
		t.Errorf("ispravljeni upis: %+v, %v", u, err)
	}
	if n := brojVerzija(t, baza); n != prije {
		t.Errorf("ponovljeni uvoz napisao je %d verzija", n-prije)
	}
}

// Datoteka s dijelom godine dopiše što dnevniku nedostaje. Brojevi se
// nastavljaju, a razdoblje se produlji. Prije su listovi i upisi drugog
// dijela dobili iste brojeve kao prvi, a početak dnevnika se pomaknuo.
func TestUvozDijelaGodineNastavljaBrojeve(t *testing.T) {
	_, deps := bazaDnevnika(t)
	ctx := context.Background()
	for _, s := range []struct {
		dani      []string
		upisa     int
		razdoblje string
	}{
		{[]string{"2-3", "2-5"}, 4, "2025-02-03 – 2025-02-05"},
		{[]string{"3-1"}, 6, "2025-02-03 – 2025-03-01"},
		{[]string{"1-10", "1-12"}, 10, "2025-01-10 – 2025-03-01"},
		{[]string{"1-10", "2-3", "2-20", "3-1"}, 12, "2025-01-10 – 2025-03-01"},
	} {
		pregled := deps
		pregled.DryRun = true
		suho, err := RunJournals(ctx, radovi(s.dani...), pregled)
		if err != nil {
			t.Fatal(err)
		}
		rep, err := RunJournals(ctx, radovi(s.dani...), deps)
		if err != nil || rep.Entries != suho.Entries || rep.Sheets != suho.Sheets || rep.PostojiUpisa != suho.PostojiUpisa {
			t.Fatalf("%v: pregled %+v, uvoz %+v, %v", s.dani, suho, rep, err)
		}
		listovi, upisi := brojeviDnevnika(t, deps)
		if len(upisi) != s.upisa || len(listovi) != s.upisa/2 {
			t.Errorf("%v: %d listova, %d upisa", s.dani, len(listovi), len(upisi))
		}
		for i, n := range listovi {
			if n != i+1 {
				t.Errorf("%v: brojevi listova %v", s.dani, listovi)
				break
			}
		}
		for i, n := range upisi {
			if n != i+1 {
				t.Errorf("%v: brojevi upisa %v", s.dani, upisi)
				break
			}
		}
		if r := razdobljeDnevnika(t, deps); r != s.razdoblje {
			t.Errorf("%v: razdoblje %s", s.dani, r)
		}
	}
}

// Na list koji su potvrdili i izvođač i nadzor uvoz ne dodaje upise, nego ih
// nabroji. Prije ih je dodao bez riječi, pa je potvrđen list nosio upis koji
// nitko nije potvrdio.
func TestUvozNeDiraPotvrdenList(t *testing.T) {
	baza, deps := bazaDnevnika(t)
	ctx := context.Background()
	if _, err := RunJournals(ctx, radovi("1-10", "2-5"), deps); err != nil {
		t.Fatal(err)
	}
	listovi, err := deps.Journals.ListSheets(ctx, dnevnik2025())
	if err != nil || len(listovi) != 2 {
		t.Fatalf("%d listova, %v", len(listovi), err)
	}
	// list od 10. 1. potvrdile su obje strane, a od 5. 2. samo izvođač
	sada := time.Now().UTC()
	for i := range listovi {
		listovi[i].ContractorConfirmedBy, listovi[i].ContractorConfirmedAt = "Pero Perić", &sada
		if listovi[i].Number == 1 {
			listovi[i].SupervisorConfirmedBy, listovi[i].SupervisorConfirmedAt = "Iva Ivić", &sada
		}
		if err := deps.Journals.SaveSheet(ctx, &listovi[i]); err != nil {
			t.Fatal(err)
		}
	}
	src := radovi("1-10", "2-5")
	src.zbirke["a02_evidencija_radova"] = append(src.zbirke["a02_evidencija_radova"], raw(
		`{"id":901,"datum":"2025-01-10","upis":"Naknadno 1","user_created":"u-izv"}`,
		`{"id":902,"datum":"2025-01-10","upis":"Naknadno 2","user_created":"u-izv","naziv_vode":16}`,
		`{"id":903,"datum":"2025-02-05","upis":"Naknadno 3","user_created":"u-izv"}`)...)
	prije := brojVerzija(t, baza)
	for _, suho := range []bool{true, false} {
		deps.DryRun = suho
		rep, err := RunJournals(ctx, src, deps)
		if err != nil || rep.Entries != 1 || rep.PostojiUpisa != 2 || len(rep.NewLocations) != 0 || rep.Unmatched != 1 {
			t.Fatalf("suho %v: %+v, %v", suho, rep, err)
		}
		if !strings.Contains(rep.Summary(), "upisa koji nisu dodani jer je list potvrđen 2") ||
			!strings.Contains(rep.Ispis(), "\nList su potvrdili izvođač i nadzor, upisi nisu dodani: A.02. Kanali I. i II. reda — rekonstrukcija 2025., 10. 1. 2025., list 1: 2 (u BP16 zapis 901, 902)\n") {
			t.Errorf("suho %v: %s", suho, rep.Ispis())
		}
	}
	if n := brojVerzija(t, baza); n != prije+1 {
		t.Errorf("napisano je %d verzija, a dodan je jedan upis", n-prije)
	}
	for _, l := range listovi {
		if n := len(upisiLista(t, deps, l.ID)); n != l.Number+1 { // napomena, izvorni upis i, na drugom listu, naknadni
			t.Errorf("list %d ima %d upisa", l.Number, n)
		}
	}
}

// Naslovnica promijenjena u goCOP-u ostaje i kad uvoz produlji razdoblje.
func TestUvozDnevnikaCuvaNaslovnicu(t *testing.T) {
	_, deps := bazaDnevnika(t)
	ctx := context.Background()
	if _, err := RunJournals(ctx, radovi("2-3"), deps); err != nil {
		t.Fatal(err)
	}
	j, err := deps.Journals.GetJournal(ctx, dnevnik2025())
	if err != nil {
		t.Fatal(err)
	}
	j.Contractor, j.EndedAt = "Vodogradnja Primjer d.o.o.", nil
	if err := deps.Journals.SaveJournal(ctx, j); err != nil {
		t.Fatal(err)
	}
	if _, err := RunJournals(ctx, radovi("2-3", "2-4"), deps); err != nil {
		t.Fatal(err)
	}
	if j, err = deps.Journals.GetJournal(ctx, dnevnik2025()); err != nil || j.Contractor != "Vodogradnja Primjer d.o.o." {
		t.Errorf("naslovnica: %+v, %v", j, err)
	}
	if r := razdobljeDnevnika(t, deps); r != "2025-02-03 – 2025-02-04" {
		t.Errorf("razdoblje %s", r)
	}
}

// Uvoz koji je stao na pola dovrši se ponovnim pokretanjem, i na listu
// kojem je prekid odnio napomenu.
func TestPrekinutUvozDnevnikaSeDovrsi(t *testing.T) {
	baza, deps := bazaDnevnika(t)
	ctx := context.Background()
	src := radovi("1-10", "2-5", "3-1")
	if _, err := baza.Exec(`CREATE TRIGGER pun_disk BEFORE INSERT ON journal_entries WHEN NEW.number = 3 BEGIN SELECT RAISE(ABORT, 'disk pun'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := RunJournals(ctx, src, deps); err == nil {
		t.Fatal("uvoz nije stao")
	}
	if _, err := baza.Exec(`DROP TRIGGER pun_disk`); err != nil {
		t.Fatal(err)
	}
	rep, err := RunJournals(ctx, src, deps)
	if err != nil || rep.PostojiListova != 2 || rep.PostojiUpisa != 1 || rep.Sheets != 1 || rep.Notes != 2 || rep.Entries != 2 {
		t.Fatalf("nastavak: %+v, %v", rep, err)
	}
	if listovi, upisi := brojeviDnevnika(t, deps); !slices.Equal(listovi, []int{1, 2, 3}) || !slices.Equal(upisi, []int{1, 2, 3, 4, 5, 6}) {
		t.Errorf("brojevi: listovi %v, upisi %v", listovi, upisi)
	}
}

// Dnevnik koji se ne da pročitati prekida uvoz prije ijednog upisa.
func TestUvozDnevnikaGreskaCitanjaPostojeceg(t *testing.T) {
	ctx := context.Background()
	predlozak, deps := bazaDnevnika(t)
	if _, err := RunJournals(ctx, radovi("1-10"), deps); err != nil {
		t.Fatal(err)
	}
	for kvar, poruka := range map[string]string{
		`UPDATE journals SET year = 'abc'`:          "čitanje dnevnika: ",
		`UPDATE journal_sheets SET number = 'abc'`:  "čitanje listova dnevnika: ",
		`UPDATE journal_entries SET number = 'abc'`: "čitanje upisa dnevnika: ",
	} {
		baza := kopijaBaze(t, predlozak)
		if _, err := baza.Exec(kvar); err != nil {
			t.Fatal(err)
		}
		prije := brojVerzija(t, baza)
		if _, err := RunJournals(ctx, radovi("1-10", "1-11"), depsDnevnika(baza)); err == nil || !strings.HasPrefix(err.Error(), poruka) {
			t.Errorf("%s: %v", kvar, err)
		}
		if n := brojVerzija(t, baza); n != prije {
			t.Errorf("%s: upisano %d verzija", kvar, n-prije)
		}
	}
}
