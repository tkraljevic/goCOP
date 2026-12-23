package ulaganje

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Odluke (19. 12. 2026.): ručno očitanje mlađe od trinaest dana ostaje u
// bazi i kad je uloženo, jer ga svježa arhiva svake noći iznova upisuje iz
// baze. Starije ručno i dojava se zaborave kao i dosad. Brojevi su
// izmišljeni.
func TestMladoRucnoSeNeZaboravlja(t *testing.T) {
	stari := sat
	sat = func() time.Time { return pocetak.AddDate(0, 0, 5) }
	t.Cleanup(func() { sat = stari })
	baza := operativa(t)
	upisiOcitanja(t, baza, idBatine,
		probno{id: "m1", sat: 1, cm: cm(-120)},
		probno{id: "r0", sat: -20 * 24, cm: cm(-110), izvor: models.ReadingSourceManual},
		probno{id: "r1", sat: 7, cm: cm(-125), izvor: models.ReadingSourceManual},
	)
	koren := stablo(t)
	arh := izgradenaArhiva(t, koren)
	ctx := context.Background()
	knjiga := ledger.New(baza, "cvor-probni")
	z := Zahtjev{Baza: baza, Koren: koren, ArhivaPut: arh, Cvor: "cvor-probni", Letva: "batina",
		Od: pocetak.AddDate(0, 0, -30), Do: pocetak.Add(24 * time.Hour), Izdanje: "2026-09-15", Knjiga: knjiga}
	p, err := Pripremi(ctx, z)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Ulozi(ctx, z, nil); err != nil {
		t.Fatalf("ulaganje: %v", err)
	}
	pos, err := Pospremivo(ctx, baza)
	if err != nil || len(pos) != 1 || pos[0].Broj != 2 {
		t.Fatalf("na pospremanje ponuđeno %+v (%v), želim dojavu i staro ručno", pos, err)
	}
	ip, err := Zaboravi(ctx, baza, arh, idBatine, nil)
	if err != nil || ip.Obrisano != 2 {
		t.Fatalf("zaboravljanje: %+v (%v)", ip, err)
	}
	var id string
	if err := baza.QueryRow(`SELECT id FROM readings`).Scan(&id); err != nil || id != idOcitanja("r1") {
		t.Errorf("ostalo je %q (%v), želim samo mlado ručno", id, err)
	}
}

// Granica zaborava ručnog je zagrebačka ponoć prije trinaest kalendarskih
// dana, kao i prepis svježe arhive, a ne trinaest puta 24 sata po UTC-u:
// pola sata iza ponoći ručno s početka dana prije trinaest dana ostaje, a
// i preko pomaka sata granica ostaje u ponoć.
func TestGranicaRucnogPoZagrebackojPonoci(t *testing.T) {
	stari := sat
	t.Cleanup(func() { sat = stari })
	for _, s := range []struct{ sada, granica time.Time }{
		{time.Date(2026, 12, 19, 0, 30, 0, 0, models.Zagreb), time.Date(2026, 12, 6, 0, 0, 0, 0, models.Zagreb)},
		{time.Date(2026, 3, 30, 12, 0, 0, 0, models.Zagreb), time.Date(2026, 3, 17, 0, 0, 0, 0, models.Zagreb)},
		{time.Date(2026, 10, 26, 23, 59, 0, 0, models.Zagreb), time.Date(2026, 10, 13, 0, 0, 0, 0, models.Zagreb)},
	} {
		sat = func() time.Time { return s.sada.UTC() }
		arg := mladoRucno()
		if g, ok := arg[1].(time.Time); !ok || !g.Equal(s.granica) || arg[0] != models.ReadingSourceManual {
			t.Errorf("%v: granica %v, želim %v", s.sada, arg, s.granica)
		}
	}
}

// Ručno očitanje koje svježa arhiva ne bi uložila (procjena, broj koji ne
// može biti vodostaj) ne ulaže ni „Uloži”, a pospremanje ga ne traži u
// arhivi i ne briše: ni kad je uloženo prije ovog pravila, ni kad je
// uloženo očitanje poslije označeno kao sumnjivo. Letva koja ima samo takva
// uložena očitanja ne nudi se za pospremanje. Nalaz pregleda #1113.
// Brojevi su izmišljeni.
func TestNepouzdanoRucnoOstajeIzvanArhive(t *testing.T) {
	stari := sat
	sat = func() time.Time { return pocetak.AddDate(0, 0, 20) }
	t.Cleanup(func() { sat = stari })
	baza := operativa(t)
	upisiOcitanja(t, baza, idBatine,
		probno{id: "m1", sat: 1, cm: cm(-120)},
		probno{id: "s1", sat: 2, cm: cm(-121)},
		probno{id: "r1", sat: 7, cm: cm(-125), izvor: models.ReadingSourceManual},
		probno{id: "r2", sat: 8, cm: cm(-126), izvor: models.ReadingSourceManual, vrstaBilj: models.BiljeskaProcjena, napomena: "magla"},
		probno{id: "r3", sat: 9, cm: cm(2500), izvor: models.ReadingSourceManual},
		probno{id: "r4", sat: 10, temp: br(12.5), izvor: models.ReadingSourceManual},
	)
	koren := stablo(t)
	arh := izgradenaArhiva(t, koren)
	ctx := context.Background()
	z := Zahtjev{Baza: baza, Koren: koren, ArhivaPut: arh, Cvor: "cvor-probni", Letva: "batina",
		Od: pocetak, Do: pocetak.Add(24 * time.Hour), Izdanje: "2026-09-15", Knjiga: ledger.New(baza, "cvor-probni")}
	p, err := Pripremi(ctx, z)
	if err != nil {
		t.Fatal(err)
	}
	if p.Rucno != 1 || p.NepouzdanoRucno != 2 || p.Sumnjivo != 0 || p.SBiljeskom != 0 {
		t.Fatalf("pregled: ručno %d, nepouzdano ručno %d, sumnjivo %d, s bilješkom %d", p.Rucno, p.NepouzdanoRucno, p.Sumnjivo, p.SBiljeskom)
	}
	if _, err := p.Ulozi(ctx, z, nil); err != nil {
		t.Fatalf("ulaganje: %v", err)
	}
	for id, zelim := range map[string]string{"r1": "2026-09-15", "r2": "", "r3": "", "r4": "2026-09-15"} {
		if g := izdanjeOcitanja(t, baza, id); g != zelim {
			t.Errorf("%s: izdanje %q, želim %q", id, g, zelim)
		}
	}
	// r2 je uloženo prije ovog pravila, a s1 je poslije ulaganja označeno
	// kao sumnjivo: ni jedno nije u nizu u kojem bi se tražilo
	if _, err := baza.Exec(`UPDATE readings SET izdanje = '2026-09-14' WHERE id = ?`, idOcitanja("r2")); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`UPDATE readings SET quality = ? WHERE id = ?`, models.QualityUncertain, idOcitanja("s1")); err != nil {
		t.Fatal(err)
	}
	pos, err := Pospremivo(ctx, baza)
	if err != nil || len(pos) != 1 || pos[0].Broj != 3 {
		t.Fatalf("na pospremanje ponuđeno %+v (%v), želim dojavu i dva ručna koja su u arhivi", pos, err)
	}
	ip, err := Zaboravi(ctx, baza, arh, idBatine, nil)
	if err != nil || ip.Obrisano != 3 || ip.Provjereno != 3 {
		t.Fatalf("zaboravljanje: %+v (%v)", ip, err)
	}
	var ostala []string
	r, err := baza.Query(`SELECT id FROM readings ORDER BY measured_at`)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for r.Next() {
		var id string
		if err := r.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ostala = append(ostala, id)
	}
	if want := []string{idOcitanja("s1"), idOcitanja("r2"), idOcitanja("r3")}; !slices.Equal(ostala, want) {
		t.Errorf("ostala su %v, želim %v", ostala, want)
	}
	if pos, err := Pospremivo(ctx, baza); err != nil || len(pos) != 0 {
		t.Errorf("letva sa samo nepouzdanim i sumnjivim uloženim ponuđena je za pospremanje: %+v (%v)", pos, err)
	}
	if _, err := Zaboravi(ctx, baza, arh, idBatine, nil); err == nil {
		t.Error("pospremanje bez ičega za brisanje nije javilo grešku")
	}
}

// Kad se ne da pročitati koja uložena očitanja ostaju u bazi, popis za
// pospremanje javlja grešku umjesto da ponudi pogrešan broj.
func TestPospremivoKadSeOstalaNeDajuProcitati(t *testing.T) {
	stari := sat
	sat = func() time.Time { return pocetak.AddDate(0, 0, 20) }
	t.Cleanup(func() { sat = stari })
	baza := operativa(t)
	upisiOcitanja(t, baza, idBatine,
		probno{id: "r1", sat: 7, cm: cm(-125), izvor: models.ReadingSourceManual, izdanje: "2026-09-15"})
	if _, err := baza.Exec(`UPDATE readings SET level_cm = 'nije broj'`); err != nil {
		t.Fatal(err)
	}
	if _, err := Pospremivo(context.Background(), baza); err == nil {
		t.Error("nečitljiv vodostaj nije javio grešku")
	}
	if _, err := baza.Exec(`ALTER TABLE readings DROP COLUMN vrsta_biljeske`); err != nil {
		t.Fatal(err)
	}
	if _, err := Pospremivo(context.Background(), baza); err == nil {
		t.Error("upit bez stupca nije javio grešku")
	}
	// letva bez naziva ne da se pročitati ni u popisu uloženog
	druga := probnaBaza(t)
	defer druga.Close()
	if _, err := druga.Exec(`UPDATE stations SET name = NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := Pospremivo(context.Background(), druga); err == nil {
		t.Error("letva bez naziva nije javila grešku")
	}
}

// Uloženo očitanje s ispravkom koji se ne vidi, a nitko ga nije pregledao,
// ne nudi se za pospremanje i ne briše se
func TestNepregledanIspravakSeNeZaboravlja(t *testing.T) {
	const idVrbika = "6f1c2a3e-0000-4000-8000-000000000002" // izmišljena letva
	baza := operativa(t)
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at) VALUES (?, 'vrbik', 'Vrbik', ?, ?)`, idVrbika, pocetak, pocetak); err != nil {
		t.Fatal(err)
	}
	upisiOcitanja(t, baza, idVrbika, probno{id: "m1", sat: 1, cm: cm(-120)}, probno{id: "m2", sat: 2, cm: cm(-121)})
	koren := stablo(t)
	if err := os.MkdirAll(filepath.Join(koren, "dunav", "vrbik"), 0o755); err != nil {
		t.Fatal(err)
	}
	arh := izgradenaArhiva(t, koren)
	ctx := context.Background()
	z := Zahtjev{Baza: baza, Koren: koren, ArhivaPut: arh, Cvor: "cvor-probni", Letva: "vrbik",
		Od: pocetak, Do: pocetak.Add(24 * time.Hour), Izdanje: "2026-09-15", Knjiga: ledger.New(baza, "cvor-probni")}
	p, err := Pripremi(ctx, z)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Ulozi(ctx, z, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, payload, created_at) VALUES
		('0199c82c-c3e8-7000-8000-000000000002', 'readings', ?1, 'laptop-b', '', '{}', '2026-09-05 07:00:00 +0000 UTC'),
		('0199c82c-c000-7000-8000-000000000001', 'readings', ?1, 'laptop-a', '0199c82c-c3e8-7000-8000-000000000002', '{}', '2026-09-05 08:00:00 +0000 UTC')`,
		idOcitanja("m1")); err != nil {
		t.Fatal(err)
	}
	if pos, err := Pospremivo(ctx, baza); err != nil || len(pos) != 1 || pos[0].Broj != 1 {
		t.Errorf("na pospremanje ponuđeno %+v (%v), očekivano 1 očitanje", pos, err)
	}
	if ip, err := Zaboravi(ctx, baza, arh, idVrbika, nil); err != nil || ip.Obrisano != 1 {
		t.Fatalf("zaboravljanje: %+v (%v)", ip, err)
	}
	var id string
	if err := baza.QueryRow(`SELECT id FROM readings`).Scan(&id); err != nil || id != idOcitanja("m1") {
		t.Errorf("ostalo je %q (%v), očekivano očitanje s ispravkom", id, err)
	}
}
