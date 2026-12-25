package bp16

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// Zapis ide osobi samo kad je ime određuje jednoznačno i kad ima područje.
// Prije su zapisi dvaju računa istog imena tiho otišli jednom od njih, a
// obilasci osobe bez zaduženja bez područja, na sva računala u mreži.
func TestUvozPreskaceNeodredenuOsobu(t *testing.T) {
	ctx := context.Background()
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"users": raw(
			`{"id":"u-1","first_name":"Ana","last_name":"Anić"}`,
			`{"id":"u-2","first_name":"Pero","last_name":"Perić"}`,
			`{"id":"u-3","first_name":"Ivo","last_name":"Ivić"}`,
			`{"id":"u-4","first_name":"Ivo","last_name":"Ivić "}`,
			`{"id":"u-5","first_name":"Mara","last_name":"Marić"}`,
			`{"id":"u-6","first_name":"Netko","last_name":"Nov"}`),
		"evidencije_obilaska": raw(
			`{"id_obilasci":1,"status":"arhivirano","dodijeljeno":"u-1","datum":"2025-05-10","opis_aktivnosti":"a"}`,
			`{"id_obilasci":2,"status":"arhivirano","dodijeljeno":"u-2","datum":"2025-05-10","opis_aktivnosti":"b"}`,
			`{"id_obilasci":3,"status":"arhivirano","dodijeljeno":"u-3","datum":"2025-05-10","opis_aktivnosti":"c"}`,
			`{"id_obilasci":4,"status":"arhivirano","dodijeljeno":"u-4","datum":"2025-05-10","opis_aktivnosti":"d"}`,
			`{"id_obilasci":5,"status":"arhivirano","dodijeljeno":"u-5","datum":"2025-05-10","opis_aktivnosti":"e"}`,
			`{"id_obilasci":6,"status":"arhivirano","dodijeljeno":"u-6","datum":"2025-05-10","opis_aktivnosti":"f"}`,
			`{"id_obilasci":7,"status":"arhivirano","dodijeljeno":"u-7","datum":"2025-05-10","opis_aktivnosti":"g"}`,
			`{"id_obilasci":8,"status":"arhivirano","dodijeljeno":null,"datum":"2025-05-10","opis_aktivnosti":"h"}`),
		"obavijesti_sa_terena": raw(
			`{"id":1,"status":"objavljeno","date_created":"2025-05-10T08:00:00Z","user_created":"u-2","vodocuvarsko_podrucje":"KARAŠICA SEKTOR","naslov":"Odron"}`,
			`{"id":2,"status":"objavljeno","date_created":"2025-05-10T08:00:00Z","user_created":"u-5","vodocuvarsko_podrucje":"KARAŠICA SEKTOR","naslov":"Odron"}`),
	}}
	racuni := map[string]KorisnikUvoza{
		"Ana Anić":   {ID: "g-ana", Ime: "Ana Anić", AreaID: 16},
		"Pero Perić": {ID: "g-pero", Ime: "Pero Perić", AreaID: 16, Dvojnik: true},
		"Ivo Ivić":   {ID: "g-ivo", Ime: "Ivo Ivić", AreaID: 16},
		"Mara Marić": {ID: "g-mara", Ime: "Mara Marić"},
	}
	dnevnik := &lazniDnevnik{}
	for _, suho := range []bool{true, false} {
		rep, err := RunObilasci(ctx, src, ObilasciDeps{Vodocuvar: dnevnik, Korisnici: racuni, Sektor: "B", DryRun: suho})
		if err != nil || rep.Upisano != 1 || rep.BezKorisnika != 7 {
			t.Fatalf("suho %v: %+v, %v", suho, rep, err)
		}
		if got := brojevi(rep.Nepoznati); !slices.Equal(got, []string{
			"Ivo Ivić, to ime u BP16 nosi više osoba: 2",
			"Mara Marić, nema zaduženje u branjenom području: 1",
			"Netko Nov, nema računa u goCOP-u: 1",
			"Pero Perić, to ime u goCOP-u nosi više računa: 1",
			"osoba u-7, nema je u zbirci directus_users: 1",
			"zapis bez osobe: 1",
		}) {
			t.Errorf("suho %v:\n%s", suho, strings.Join(got, "\n"))
		}
	}
	if len(dnevnik.zadaci) != 1 || dnevnik.zadaci[0].AreaID != 16 || len(dnevnik.listovi) != 1 || dnevnik.listovi[0].AreaID != 16 {
		t.Errorf("upisano: %+v", dnevnik.zadaci)
	}

	// prijava područje nosi sama, pa ne ovisi o zaduženju
	_, prijave := bazaPrijava(t)
	rep, err := RunPrijave(ctx, src, PrijaveDeps{Prijave: prijave, Korisnici: racuni, Podrucja: map[string]int{"KARAŠICA SEKTOR": 16}, Sektor: "B", DryRun: true})
	if err != nil || rep.Upisano != 1 || rep.BezKorisnika != 1 || rep.Nepoznati["Pero Perić, to ime u goCOP-u nosi više računa"] != 1 {
		t.Errorf("prijave: %+v, %v", rep, err)
	}
	// područje zadano po vodočuvaru vrijedi i bez zaduženja
	if rep, err := RunObilasci(ctx, src, ObilasciDeps{Vodocuvar: dnevnik, Korisnici: racuni, Podrucja: map[string]int{"Mara Marić": 34}, Sektor: "B", DryRun: true}); err != nil || rep.Upisano != 1 || rep.Postoje != 1 {
		t.Errorf("zadano područje: %+v, %v", rep, err)
	}
}

// Ime se nađe i kad ima razmak viška ili je slovo s kvačicom zapisano kao dva
// znaka, a izvješće kaže kojem računu zapis ide. Prije je pisalo da računa
// nema, pa je bilo lako otvoriti drugi. Dva računa kojima se ime razlikuje
// samo time isto su kao dva računa istog imena.
func TestImeSRazmakomViska(t *testing.T) {
	ctx := context.Background()
	src := probniIzvor{zbirke: map[string][]json.RawMessage{
		"users": raw(
			`{"id":"u-1","first_name":"Ana ","last_name":"Anić"}`,
			`{"id":"u-2","first_name":"Pero","last_name":"Peric\u0301"}`,
			`{"id":"u-3","first_name":"Ivo","last_name":"Ivić"}`,
			`{"id":"u-4","first_name":"Mara","last_name":"Marić"}`,
			`{"id":"u-5","first_name":"Luka","last_name":"Lukač"}`,
			`{"id":"u-6","first_name":"Jura  ","last_name":"Jurić"}`,
			`{"id":"u-7","first_name":"Jura","last_name":"Jurić"}`),
		"evidencije_obilaska": raw(
			`{"id_obilasci":1,"status":"arhivirano","dodijeljeno":"u-1","datum":"2025-05-10","opis_aktivnosti":"a"}`,
			`{"id_obilasci":2,"status":"arhivirano","dodijeljeno":"u-2","datum":"2025-05-10","opis_aktivnosti":"b"}`,
			`{"id_obilasci":3,"status":"arhivirano","dodijeljeno":"u-3","datum":"2025-05-10","opis_aktivnosti":"c"}`,
			`{"id_obilasci":4,"status":"arhivirano","dodijeljeno":"u-4","datum":"2025-05-10","opis_aktivnosti":"d"}`,
			`{"id_obilasci":5,"status":"arhivirano","dodijeljeno":"u-5","datum":"2025-05-10","opis_aktivnosti":"e"}`,
			`{"id_obilasci":6,"status":"arhivirano","dodijeljeno":"u-6","datum":"2025-05-10","opis_aktivnosti":"f"}`),
		"obavijesti_sa_terena": raw(
			`{"id":1,"status":"objavljeno","date_created":"2025-05-10T08:00:00Z","user_created":"u-1","vodocuvarsko_podrucje":"KARAŠICA SEKTOR","naslov":"Odron"}`),
	}}
	racuni := map[string]KorisnikUvoza{
		"Ana Anić":     {ID: "g-ana", Ime: "Ana Anić", AreaID: 16},
		"Pero  Perić ": {ID: "g-pero", Ime: "Pero  Perić ", AreaID: 16},
		"Ivo Ivić":     {ID: "g-ivo", Ime: "Ivo Ivić", AreaID: 16},
		"Mara Marić":   {ID: "g-mara-1", Ime: "Mara Marić", AreaID: 16},
		"Mara Marić ":  {ID: "g-mara-2", Ime: "Mara Marić ", AreaID: 16},
		"Luka Lukać":   {ID: "g-luka", Ime: "Luka Lukać", AreaID: 16},
		"Jura Jurić":   {ID: "g-jura", Ime: "Jura Jurić", AreaID: 16},
	}
	dnevnik := &lazniDnevnik{}
	for _, suho := range []bool{true, false} {
		rep, err := RunObilasci(ctx, src, ObilasciDeps{Vodocuvar: dnevnik, Korisnici: racuni, Sektor: "B", DryRun: suho})
		if err != nil || rep.Upisano != 3 {
			t.Fatalf("suho %v: %+v, %v", suho, rep, err)
		}
		if got := brojevi(rep.Nepoznati); !slices.Equal(got, []string{
			"Jura Jurić, to ime u BP16 nosi više osoba: 1",
			"Luka Lukač, nema računa u goCOP-u: 1",
			"Mara Marić, to ime u goCOP-u nosi više računa: 1",
		}) {
			t.Errorf("suho %v, preskočeno:\n%s", suho, strings.Join(got, "\n"))
		}
		if !slices.Equal(rep.SpojenaImena, []string{
			"„Ana  Anić” iz BP16 ide na račun „Ana Anić”",
			"„Pero Peric\u0301” iz BP16 ide na račun „Pero  Perić ”",
		}) {
			t.Errorf("suho %v, imena: %q", suho, rep.SpojenaImena)
		}
		if !strings.Contains(rep.Ispis(), "Ime se razlikuje samo razmakom ili zapisom slova: „Ana  Anić” iz BP16 ide na račun „Ana Anić”\n") {
			t.Errorf("ispis:\n%s", rep.Ispis())
		}
	}
	var kome []string
	for _, z := range dnevnik.zadaci {
		kome = append(kome, z.Tekst+" "+z.UserID)
	}
	slices.Sort(kome)
	if !slices.Equal(kome, []string{"a g-ana", "b g-pero", "c g-ivo"}) {
		t.Errorf("kome su otišli: %q", kome)
	}

	_, prijave := bazaPrijava(t)
	rep, err := RunPrijave(ctx, src, PrijaveDeps{Prijave: prijave, Korisnici: racuni, Podrucja: map[string]int{"KARAŠICA SEKTOR": 16}, Sektor: "B", DryRun: true})
	if err != nil || rep.Upisano != 1 || !strings.Contains(rep.Ispis(), "zapisom slova: „Ana  Anić” iz BP16 ide na račun „Ana Anić”\n") {
		t.Errorf("prijave: %+v, %v", rep, err)
	}
}
