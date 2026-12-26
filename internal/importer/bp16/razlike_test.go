package bp16

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/repository"
)

// izmijenjen je zapis zbirke s jednim promijenjenim poljem
func izmijenjen(t *testing.T, osnova, polje, vrijednost string) []json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(osnova), &m); err != nil {
		t.Fatal(err)
	}
	m[polje] = json.RawMessage(vrijednost)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return []json.RawMessage{b}
}

// ispravak je polje ispravljeno u BP16 poslije uvoza i razlika koju
// ponovljeni uvoz mora ispisati; prazna kad razlike nema
type ispravak struct{ polje, vrijednost, razlika string }

// osobeRazlika su dvije osobe i njihovi računi; treća osoba računa nema
func osobeRazlika() ([]json.RawMessage, map[string]KorisnikUvoza) {
	return raw(`{"id":"u-1","first_name":"Marko","last_name":"Markić"}`, `{"id":"u-2","first_name":"Ana","last_name":"Anić"}`, `{"id":"u-3","first_name":"Netko","last_name":"Treći"}`),
		map[string]KorisnikUvoza{"Marko Markić": {ID: "g-1", Ime: "Marko Markić", AreaID: 16}, "Ana Anić": {ID: "g-2", Ime: "Ana Anić", AreaID: 16}}
}

// Kad se u BP16 poslije uvoza ispravi kome, kada ili gdje obilazak pripada,
// ponovljeni uvoz to ispiše, a u goCOP-u ne mijenja ništa. Prije je pisalo
// samo da obilazak već postoji.
func TestRazlikeObilaska(t *testing.T) {
	ctx := context.Background()
	osobe, racuni := osobeRazlika()
	const osnova = `{"id_obilasci":1,"status":"arhivirano","dodijeljeno":"u-1","user_created":"u-1","datum":"2025-05-10","opis_aktivnosti":"Obilazak",` +
		`"napomena":"čisto","vrijeme_od":"07:00:00","vrijeme_do":"09:00:00","udaljenost":3,"lokacija":{"type":"Point","coordinates":[18.7,45.6]}}`
	const zapis = "obilazak 1, Marko Markić, "
	for _, s := range []ispravak{
		{"status", `"arhivirano"`, ""},
		{"lokacija", `{ "coordinates": [18.7, 45.6], "type": "Point" }`, ""},
		{"opis_aktivnosti", `"Pregled"`, zapis + "2025-05-10: zadatak"},
		{"napomena", `"odron"`, zapis + "2025-05-10: odgovor"},
		{"vrijeme_od", `"08:00:00"`, zapis + "2025-05-10: početak"},
		{"vrijeme_do", `null`, zapis + "2025-05-10: svršetak"},
		{"datum", `"2025-05-12"`, zapis + "2025-05-12: dan BP16 12. 5. 2025., goCOP 10. 5. 2025."},
		{"datum", `"12.5.2025"`, zapis + "12.5.2025: dan BP16 12.5.2025, goCOP 10. 5. 2025."},
		{"dodijeljeno", `"u-2"`, zapis + "2025-05-10: osoba BP16 Ana Anić, goCOP Marko Markić"},
		{"dodijeljeno", `"u-3"`, zapis + "2025-05-10: osoba BP16 Netko Treći, goCOP Marko Markić"},
		{"dodijeljeno", `"u-9"`, zapis + "2025-05-10: osoba BP16 u-9, goCOP Marko Markić"},
		{"udaljenost", `"4,5"`, zapis + "2025-05-10: kilometara BP16 4,5, goCOP 3"},
		{"lokacija", `null`, zapis + "2025-05-10: crtež na karti"},
	} {
		deps := ObilasciDeps{Vodocuvar: dnevnikObilazaka(t), Sektor: "B", Korisnici: racuni}
		src := probniIzvor{zbirke: map[string][]json.RawMessage{"users": osobe, "evidencije_obilaska": raw(osnova)}}
		if rep, err := RunObilasci(ctx, src, deps); err != nil || rep.Upisano != 1 {
			t.Fatalf("prvi uvoz: %+v, %v", rep, err)
		}
		src.zbirke["evidencije_obilaska"] = izmijenjen(t, osnova, s.polje, s.vrijednost)
		for _, suho := range []bool{true, false} {
			deps.DryRun = suho
			rep, err := RunObilasci(ctx, src, deps)
			if err != nil || rep.Postoje != 1 || strings.Join(rep.Razlike, "\n") != s.razlika {
				t.Errorf("%s %s, suho %v: %q, a treba %q, %v", s.polje, s.vrijednost, suho, rep.Razlike, s.razlika, err)
			}
		}
	}

	// račun na kojem je obilazak nije na popisu: ne zna se čije je ime
	u := &uvozObilazaka{osobe: osobeIz(procitano{}, nil)}
	if p := u.osobe.osoba("u-1", "g-1"); p != (polje{}) || u.osobe.imeNaZapisu("u-1", "g-1") != "" {
		t.Errorf("nepoznat račun: %+v", p)
	}
}

// Isto vrijedi za prijavu: osoba, dan, područje, voda i mjesto na karti.
// Mjesto koje je prijava uzela s fotografije nije razlika.
func TestRazlikePrijave(t *testing.T) {
	ctx := context.Background()
	osobe, racuni := osobeRazlika()
	const osnova = `{"id":1,"status":"objavljeno","date_created":"2024-07-02T22:30:00Z","user_created":"u-1","vodocuvarsko_podrucje":"KARAŠICA SEKTOR",` +
		`"naslov":"Odron","opis":"obala","naziv_vodotoka":1,"slika_1":"s1","lokacija":{"type":"Point","coordinates":[18.7,45.6]}}`
	bezMjesta := string(izmijenjen(t, osnova, "lokacija", "null")[0])
	const zapis = "obavijest 1, Marko Markić, 3. 7. 2024.: "
	for _, s := range []struct {
		osnova string
		ispravak
	}{
		{osnova, ispravak{"date_updated", `"2025-01-01T08:00:00Z"`, ""}},
		{bezMjesta, ispravak{"status", `"objavljeno"`, ""}},
		{osnova, ispravak{"opis", `"nasip"`, zapis + "opis"}},
		{osnova, ispravak{"user_created", `"u-2"`, zapis + "osoba BP16 Ana Anić, goCOP Marko Markić"}},
		{osnova, ispravak{"vodocuvarsko_podrucje", `"DRUGI SEKTOR"`, zapis + "branjeno područje BP16 34, goCOP 16"}},
		{osnova, ispravak{"naziv_vodotoka", `2`, zapis + "voda BP16 Kanal Drugi, goCOP Kanal Prvi"}},
		{osnova, ispravak{"lokacija", `{"type":"Point","coordinates":[18.9,45.9]}`, zapis + "mjesto na karti BP16 45.90000 N 18.90000 E, goCOP 45.60000 N 18.70000 E"}},
		{osnova, ispravak{"date_created", `"2024-07-04T08:00:00Z"`, zapis + "dan BP16 4. 7. 2024., goCOP 3. 7. 2024."}},
		{osnova, ispravak{"date_created", `null`, ""}},
	} {
		baza, repo := bazaPrijava(t)
		slika := jpegSPolozajem(t)
		deps := PrijaveDeps{Prijave: repo, Knjiga: ledger.New(baza, "cvor-b"), Korisnici: racuni, Podrucja: map[string]int{"KARAŠICA SEKTOR": 16, "DRUGI SEKTOR": 34},
			Sektor: "B", Datoteka: func(context.Context, string, string) ([]byte, error) { return slika, nil }}
		src := probniIzvor{zbirke: map[string][]json.RawMessage{"users": osobe, "vode": raw(`{"id":1,"voda":"Kanal Prvi"}`, `{"id":2,"voda":"Kanal Drugi"}`),
			"obavijesti_sa_terena": raw(s.osnova)}}
		if rep, err := RunPrijave(ctx, src, deps); err != nil || rep.Upisano != 1 || rep.Slika != 1 {
			t.Fatalf("prvi uvoz: %+v, %v", rep, err)
		}
		src.zbirke["obavijesti_sa_terena"] = izmijenjen(t, s.osnova, s.polje, s.vrijednost)
		for _, suho := range []bool{true, false} {
			deps.DryRun = suho
			rep, err := RunPrijave(ctx, src, deps)
			if err != nil || rep.Postoje != 1 || strings.Join(rep.Razlike, "\n") != s.razlika {
				t.Errorf("%s %s, suho %v: %q, a treba %q, %v", s.polje, s.vrijednost, suho, rep.Razlike, s.razlika, err)
			}
		}
	}
}

// Fotografija prijave koja je u BP16 poslije uvoza zamijenjena ili maknuta
// ispiše se među razlikama, a prijava ostaje kakva jest. Prije o tome nije
// pisalo ništa. Fotografija koja samo nije stigla i dalje se dopuni.
func TestRazlikeFotografijaPrijave(t *testing.T) {
	ctx := context.Background()
	osobe, racuni := osobeRazlika()
	const osnova = `{"id":1,"status":"objavljeno","date_created":"2024-07-02T22:30:00Z","user_created":"u-1","vodocuvarsko_podrucje":"KARAŠICA SEKTOR",` +
		`"naslov":"Odron","opis":"obala","slika_1":"s1","slika_2":"s2","slika_3":null}`
	const razlika = "obavijest 1, Marko Markić, 3. 7. 2024.: fotografije"
	for _, s := range []struct {
		polje, vrijednost, razlika string
		dopuna                     int
	}{
		{"slika_1", `"s9"`, razlika, 0},
		{"slika_2", `null`, razlika, 0},
		{"slika_3", `"s3"`, "", 1},
	} {
		baza, repo := bazaPrijava(t)
		slika := probnaSlika(t, 8, 6)
		deps := PrijaveDeps{Prijave: repo, Knjiga: ledger.New(baza, "cvor-b"), Korisnici: racuni, Podrucja: map[string]int{"KARAŠICA SEKTOR": 16},
			Sektor: "B", Datoteka: func(context.Context, string, string) ([]byte, error) { return slika, nil }}
		src := probniIzvor{zbirke: map[string][]json.RawMessage{"users": osobe, "obavijesti_sa_terena": raw(osnova)}}
		if rep, err := RunPrijave(ctx, src, deps); err != nil || rep.Upisano != 1 || rep.Slika != 2 {
			t.Fatalf("prvi uvoz: %+v, %v", rep, err)
		}
		verzija := brojVerzija(t, baza)
		src.zbirke["obavijesti_sa_terena"] = izmijenjen(t, osnova, s.polje, s.vrijednost)
		for _, suho := range []bool{true, false} {
			deps.DryRun = suho
			rep, err := RunPrijave(ctx, src, deps)
			if err != nil || rep.Postoje != 1 || strings.Join(rep.Razlike, "\n") != s.razlika || len(rep.Dopune) != s.dopuna {
				t.Errorf("%s %s, suho %v: razlike %q, dopune %q, %v", s.polje, s.vrijednost, suho, rep.Razlike, rep.Dopune, err)
			}
		}
		if s.dopuna == 0 && brojVerzija(t, baza) != verzija {
			t.Errorf("%s %s: uvoz je promijenio prijavu", s.polje, s.vrijednost)
		}
	}
}

// Očitanje koje je u BP16 premješteno na drugi objekt, ili mu je ispravljeno
// ime onoga tko je očitao, ponovljeni uvoz ispiše.
func TestRazlikeMjestaOcitanja(t *testing.T) {
	const osnova = `{"id":1,"crpna_stanica":2,"datum":"2025-06-01","vrijeme":"07:00:00","vodostaj":120,"napomena":"Očitao Pero Perić"}`
	for _, s := range []ispravak{
		{"napomena", `"Očitao Pero Perić"`, ""},
		{"crpna_stanica", `1`, "CS Probni, 1. 6. 2025. 07:00: objekt ili letva BP16 CS Probni, goCOP CS Vezana"},
		{"napomena", `"Očitao Ivo Ivić"`, "CS Vezana, 1. 6. 2025. 07:00: očitao BP16 Ivo Ivić, goCOP Pero Perić"},
	} {
		_, deps := registarLetvi(t)
		src := probniIzvor{zbirke: map[string][]json.RawMessage{
			"crpne_stanice":                 raw(`{"id":1,"naziv":"CS Probni","status":"published"}`, `{"id":2,"naziv":"CS Vezana","status":"published"}`),
			"vodostaji_na_crpnim_stanicama": raw(osnova),
		}}
		if rep := dvaputUvezi(t, src, deps); rep.Inserted != 1 {
			t.Fatalf("prvi uvoz: %s", rep.Summary())
		}
		src.zbirke["vodostaji_na_crpnim_stanicama"] = izmijenjen(t, osnova, s.polje, s.vrijednost)
		if rep := dvaputUvezi(t, src, deps); rep.Inserted != 0 || rep.Skipped != 1 || strings.Join(rep.Razlike, "\n") != s.razlika {
			t.Errorf("%s: %q, a treba %q", s.polje, rep.Razlike, s.razlika)
		}
	}

	// očitanje je u goCOP-u na objektu kojeg u BP16 nema
	_, deps := registarLetvi(t)
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"crpne_stanice":                 raw(`{"id":2,"naziv":"CS Vezana","status":"published"}`),
		"vodostaji_na_crpnim_stanicama": raw(osnova),
	}}
	dvaputUvezi(t, src, deps)
	src.zbirke["crpne_stanice"] = raw(`{"id":2,"naziv":"CS Probni","status":"published"}`)
	if rep := dvaputUvezi(t, src, deps); len(rep.Razlike) != 1 || !strings.HasSuffix(rep.Razlike[0], "objekt ili letva BP16 CS Probni, goCOP drugo mjesto") {
		t.Errorf("objekt kojeg nema u BP16: %q", rep.Razlike)
	}
}

// Upis dnevnika kojem je u BP16 ispravljena voda, upisivač ili dan ostaje
// kakav jest, a razlika se ispiše.
func TestRazlikeUpisaDnevnika(t *testing.T) {
	ctx := context.Background()
	const osnova = `{"id":1,"datum":"2025-01-10","naziv_vode":15,"upis":"Rad","user_created":"u-izv","lokacija":"0+000"}`
	const zapis = "A.02. Kanali I. i II. reda — rekonstrukcija 2025., upis 2 (u BP16 zapis 1 od "
	for _, s := range []ispravak{
		{"date_created", `null`, ""},
		{"lokacija", `"1+000"`, zapis + "2025-01-10): mjesto"},
		{"naziv_vode", `16`, zapis + "2025-01-10): voda BP16 Nasip Novi, goCOP Nasip Draž"},
		{"naziv_vode", `19`, zapis + "2025-01-10): voda BP16 Kanal Postojeći, goCOP Nasip Draž"},
		{"naziv_vode", `null`, zapis + "2025-01-10): voda BP16 –, goCOP Nasip Draž"},
		{"user_created", `"u-nadzor"`, zapis + "2025-01-10): upisivač BP16 Iva Ivić, goCOP Pero Perić"},
		{"datum", `"2025-01-12"`, zapis + "2025-01-12): dan BP16 12. 1. 2025., goCOP 10. 1. 2025."},
	} {
		_, deps := bazaDnevnika(t)
		src := izvorRadova()
		src.zbirke["a03_evidencija_radova"], src.zbirke["a02_evidencija_radova"] = nil, raw(osnova)
		if rep, err := RunJournals(ctx, src, deps); err != nil || rep.Entries != 1 {
			t.Fatalf("prvi uvoz: %+v, %v", rep, err)
		}
		src.zbirke["a02_evidencija_radova"] = izmijenjen(t, osnova, s.polje, s.vrijednost)
		for _, suho := range []bool{true, false} {
			deps.DryRun = suho
			rep, err := RunJournals(ctx, src, deps)
			if err != nil || rep.Entries != 0 || len(rep.NewLocations) != 0 || strings.Join(rep.Razlike, "\n") != s.razlika {
				t.Errorf("%s %s, suho %v: %q, a treba %q, %v", s.polje, s.vrijednost, suho, rep.Razlike, s.razlika, err)
			}
		}
	}
}

// Upis bez lokacije jer je lokacija u goCOP-u obrisana nije razlika, a upis
// bez lokacije kojem je u BP16 dodana voda jest.
func TestUpisBezLokacijeIRazlike(t *testing.T) {
	ctx := context.Background()
	_, deps := bazaDnevnika(t)
	src := izvorRadova()
	src.zbirke["a03_evidencija_radova"] = nil
	src.zbirke["a02_evidencija_radova"] = raw(`{"id":1,"datum":"2025-01-10","naziv_vode":null,"upis":"Rad","user_created":"u-izv"}`)
	if rep, err := RunJournals(ctx, src, deps); err != nil || rep.Entries != 1 {
		t.Fatalf("prvi uvoz: %+v, %v", rep, err)
	}
	src.zbirke["a02_evidencija_radova"] = raw(`{"id":1,"datum":"2025-01-10","naziv_vode":18,"upis":"Rad","user_created":"u-izv"}`)
	rep, err := RunJournals(ctx, src, deps)
	if err != nil || len(rep.Razlike) != 1 || !strings.HasSuffix(rep.Razlike[0], "voda BP16 Dunavac Probni, goCOP –") {
		t.Fatalf("dodana voda: %q, %v", rep.Razlike, err)
	}
	dunavac := repository.MaintainedWaterID(16, "Dunavac Probni")
	deps.Knjiga = obrisanaUKnjizi{dunavac}
	if rep, err := RunJournals(ctx, src, deps); err != nil || len(rep.Razlike) != 0 {
		t.Errorf("obrisana lokacija: %q, %v", rep.Razlike, err)
	}
	deps.Knjiga = laznaKnjiga{repository.EntityMaintainedWaters}
	if _, err := RunJournals(ctx, src, deps); err == nil || err.Error() != "čitanje knjige verzija: disk" {
		t.Errorf("nečitljiva knjiga: %v", err)
	}
}

// obrisanaUKnjizi javlja da je zapis zadane oznake obrisan
type obrisanaUKnjizi struct{ oznaka string }

func (k obrisanaUKnjizi) Latest(_ context.Context, _, oznaka string) (*ledger.Version, error) {
	if oznaka == k.oznaka {
		return &ledger.Version{Archived: true}, nil
	}
	return nil, ledger.ErrNoVersion
}

// Upis kojem je u BP16 ispravljena godina ostaje u dnevniku u koji je
// prenesen. Prije ga je ponovljeni uvoz premjestio u dnevnik druge godine:
// iz prvog je nestao, a broj se u njemu ponovio.
func TestUpisIspravljeneGodineOstaje(t *testing.T) {
	ctx := context.Background()
	baza, deps := bazaDnevnika(t)
	src := izvorRadova()
	src.zbirke["a03_evidencija_radova"] = nil
	drugi := `{"id":2,"datum":"2024-12-30","naziv_vode":15,"upis":"Rad 2","user_created":"u-izv"}`
	src.zbirke["a02_evidencija_radova"] = raw(`{"id":1,"datum":"2024-12-31","naziv_vode":15,"upis":"Rad 1","user_created":"u-izv"}`, drugi)
	if rep, err := RunJournals(ctx, src, deps); err != nil || rep.Entries != 2 {
		t.Fatalf("prvi uvoz: %+v, %v", rep, err)
	}
	const sviUpisi = `SELECT j.year || ' | ' || e.number || ' | ' || e.date || ' | ' || e.text FROM journal_entries e JOIN journals j ON j.id = e.journal_id ORDER BY j.year, e.number`
	prije := redciUpita(t, baza, sviUpisi)
	src.zbirke["a02_evidencija_radova"] = raw(`{"id":1,"datum":"2025-01-02","naziv_vode":15,"upis":"Rad 1","user_created":"u-izv"}`, drugi)
	for _, suho := range []bool{true, false} {
		deps.DryRun = suho
		rep, err := RunJournals(ctx, src, deps)
		if err != nil || rep.Journals != 0 || rep.Entries != 0 || rep.PostojiUpisa != 2 || len(rep.Razlike) != 1 ||
			!strings.HasSuffix(rep.Razlike[0], "dan BP16 2. 1. 2025., goCOP 31. 12. 2024.") {
			t.Errorf("suho %v: %+v, %v", suho, rep, err)
		}
	}
	if poslije := redciUpita(t, baza, sviUpisi); !slices.Equal(prije, poslije) {
		t.Errorf("prije\n%s\nposlije\n%s", strings.Join(prije, "\n"), strings.Join(poslije, "\n"))
	}
	if j, err := deps.Journals.GetJournal(ctx, dnevnik2025()); err != nil || j != nil {
		t.Errorf("nastao je prazan dnevnik 2025.: %+v, %v", j, err)
	}

	// upis u drugom dnevniku koji se ne da pročitati prekida uvoz
	if _, err := baza.Exec(`UPDATE journal_entries SET number = 'abc' WHERE id = ?`, db.StableID("bp16-entry", "a02_evidencija_radova-1").String()); err != nil {
		t.Fatal(err)
	}
	src.zbirke["a02_evidencija_radova"] = raw(`{"id":1,"datum":"2025-01-02","naziv_vode":15,"upis":"Rad 1","user_created":"u-izv"}`)
	if _, err := RunJournals(ctx, src, deps); err == nil || !strings.HasPrefix(err.Error(), "čitanje upisa dnevnika: ") {
		t.Errorf("nečitljiv upis: %v", err)
	}
}
