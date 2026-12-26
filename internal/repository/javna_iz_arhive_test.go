package repository

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"

	"github.com/google/uuid"
)

// Letva Lipovac je izmišljena. Podrijetlo „hv-javno” arhiva drži pod izvorom
// „hv-uzivo”, kao ulaganje živih izvora.
const (
	letvaJavna  = "11111111-2222-3333-4444-555555555555"
	podrijetloJ = "hv-javno"
)

func satJavni(d, h int) time.Time { return time.Date(2026, 3, d, h, 0, 0, 0, time.UTC) }

// bazaSJavnim složi bazu s letvom, jednim javnim i jednim ručnim očitanjem
// i arhivu s javnim vodostajem 1.–3. 3. 2026. u 6 h i protokom 2. 3. Vodostaj
// 3. 3. ispravljen je po ručnom očitanju na 143, a 2. 3. u 8 h izdvojen je u
// niz kvarova. Dodatno su naredbe koje arhivi dodaju još vrijednosti.
func bazaSJavnim(t *testing.T, dodatno ...string) (*ReadingRepository, *ArhivaRepository) {
	t.Helper()
	// razdoblja zaborava drže se u memoriji paketa; svaki test kreće bez njih
	zaboravljenaJavna.Store(nil)
	t.Cleanup(func() { zaboravljenaJavna.Store(nil) })
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "proba.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
		VALUES (?, 'lipovac', 'Lipovac', '2026-01-01 00:00:00', '2026-01-01 00:00:00')`, letvaJavna); err != nil {
		t.Fatal(err)
	}
	repo := NewReadingRepository(baza, ledger.New(baza, "cvor"))
	cm := func(v int) *int { return &v }
	javno := models.Reading{ID: db.StableID("reading", letvaJavna+"|"+podrijetloJ+":"+satJavni(3, 6).Format(time.RFC3339)),
		StationID: letvaJavna, MeasuredAt: satJavni(3, 6), LevelCm: cm(140),
		Source: models.ReadingSourceImport, Origin: podrijetloJ}
	rucno := models.Reading{ID: uuid.New(), StationID: letvaJavna, MeasuredAt: satJavni(2, 7), LevelCm: cm(131),
		Source: models.ReadingSourceManual, Origin: models.ReadingOriginGoCOP}
	if _, err := repo.ImportBatch(context.Background(), []models.Reading{javno, rucno}); err != nil {
		t.Fatal(err)
	}
	arh := slozArhivu(t, nil, append([]string{`CREATE TABLE nizovi (id INTEGER PRIMARY KEY, zona TEXT NOT NULL DEFAULT '', sliv TEXT NOT NULL,
			letva TEXT NOT NULL, izvor TEXT NOT NULL, velicina TEXT NOT NULL,
			vrsta TEXT NOT NULL, po_danu INTEGER NOT NULL DEFAULT 0,
			od TEXT NOT NULL DEFAULT '', do_ TEXT NOT NULL DEFAULT '',
			zapisa INTEGER NOT NULL DEFAULT 0, otisak TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE ocitanja (niz INTEGER NOT NULL, vrijeme INTEGER NOT NULL,
			vrijednost REAL, PRIMARY KEY (niz, vrijeme)) WITHOUT ROWID`,
		`INSERT INTO nizovi (id, sliv, letva, izvor, velicina, vrsta) VALUES
			(1, 'drava', 'lipovac', 'hv-uzivo', 'vodostaj', 'satni'),
			(2, 'drava', 'lipovac', 'hv-uzivo', 'protok', 'satni'),
			(3, 'drava', 'lipovac', 'his2000', 'vodostaj', 'dnevni'),
			(4, 'drava', 'lipovac', 'hv-uzivo', 'temperatura', 'satni'),
			(5, 'drava', 'lipovac', 'hv-uzivo-ispravljeno', 'vodostaj', 'satni'),
			(6, 'drava', 'lipovac', 'hv-uzivo-kvar', 'vodostaj', 'satni')`,
		`INSERT INTO ocitanja VALUES
			(1, ` + itoa64(satJavni(1, 6).Unix()) + `, 120.4),
			(1, ` + itoa64(satJavni(2, 6).Unix()) + `, 130),
			(1, ` + itoa64(satJavni(3, 6).Unix()) + `, 140),
			(2, ` + itoa64(satJavni(2, 6).Unix()) + `, 55.5),
			(4, ` + itoa64(satJavni(2, 6).Unix()) + `, 7.5),
			(3, ` + itoa64(satJavni(1, 0).Unix()) + `, 999),
			(5, ` + itoa64(satJavni(3, 6).Unix()) + `, 143),
			(6, ` + itoa64(satJavni(2, 8).Unix()) + `, 999)`}, dodatno...)...)
	repo.PostaviJavnaIzArhive(func() *ArhivaRepository { return arh }, map[string]string{podrijetloJ: "hv-uzivo"})
	return repo, arh
}

func razine(ocitanja []models.Reading) []int {
	var out []int
	for _, rd := range ocitanja {
		if rd.LevelCm != nil {
			out = append(out, *rd.LevelCm)
		}
	}
	return out
}

func jednako(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Bez zaboravljenih razdoblja popis je isti kao prije: arhiva se ne čita.
func TestJavnaIzArhiveBezZaboravaNistaNeDodaje(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	sva, err := repo.List(ctx, ReadingFilter{StationID: letvaJavna})
	if err != nil {
		t.Fatal(err)
	}
	if got := razine(sva); !jednako(got, []int{140, 131}) {
		t.Errorf("popis bez zaborava: %v, a u bazi su 140 i 131", got)
	}
}

// U zaboravljenom razdoblju javna očitanja dolaze iz arhive, poredana od
// najnovijeg, s ručnim između; ono što je još u bazi ne udvostručuje se, a
// tuđi izvor arhive (his2000) se ne miješa.
func TestJavnaIzArhiveDopunjujePopis(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(1, 0), Do: satJavni(4, 0)}); err != nil {
		t.Fatal(err)
	}
	sva, err := repo.List(ctx, ReadingFilter{StationID: letvaJavna})
	if err != nil {
		t.Fatal(err)
	}
	if got := razine(sva); !jednako(got, []int{140, 131, 130, 120}) {
		t.Fatalf("popis sa zaboravom: %v, očekivano 140, 131, 130, 120", got)
	}
	if sva[0].IzArhive {
		t.Error("očitanje koje je još u bazi označeno je kao iz arhive")
	}
	iz := sva[2]
	if !iz.IzArhive || iz.Origin != podrijetloJ || iz.Source != models.ReadingSourceImport {
		t.Errorf("očitanje iz arhive: iz arhive %v, podrijetlo %q, izvor %q", iz.IzArhive, iz.Origin, iz.Source)
	}
	if iz.FlowM3s == nil || *iz.FlowM3s != 55.5 {
		t.Errorf("protok iz arhive nije uz vodostaj istog sata: %v", iz.FlowM3s)
	}
	if iz.TempC == nil || *iz.TempC != 7.5 {
		t.Errorf("temperatura iz arhive nije uz vodostaj istog sata: %v", iz.TempC)
	}
	if want := db.StableID("reading", letvaJavna+"|"+podrijetloJ+":"+satJavni(2, 6).Format(time.RFC3339)); iz.ID != want {
		t.Errorf("identitet očitanja iz arhive %s, pri preuzimanju je bio %s", iz.ID, want)
	}

	// razdoblje popisa reže i arhivu: do je uključen, kao u bazi
	dio, err := repo.List(ctx, ReadingFilter{StationID: letvaJavna, From: satJavni(1, 12), To: satJavni(2, 6)})
	if err != nil {
		t.Fatal(err)
	}
	if got := razine(dio); !jednako(got, []int{130}) {
		t.Errorf("popis 1. 3. 12 h – 2. 3. 6 h: %v, očekivano samo 130", got)
	}
	// granica broja vrijedi i s dopunom
	prva, err := repo.List(ctx, ReadingFilter{StationID: letvaJavna, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got := razine(prva); !jednako(got, []int{140, 131}) {
		t.Errorf("dva najnovija: %v", got)
	}
	// popis više letava čita isto
	vise, err := repo.ListForGauges(ctx, []string{letvaJavna}, nil, satJavni(1, 0), satJavni(5, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(razine(vise)) != 4 {
		t.Errorf("popis za letve: %v", razine(vise))
	}
}

// Podrijetlo bez arhivskog izvora, letva koje nema i arhiva koje nema ne
// ruše popis.
func TestJavnaIzArhiveRubovi(t *testing.T) {
	repo, arh := bazaSJavnim(t)
	ctx := context.Background()
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: "nepoznato",
		Od: satJavni(1, 0), Do: satJavni(4, 0)}); err != nil {
		t.Fatal(err)
	}
	sva, err := repo.List(ctx, ReadingFilter{StationID: letvaJavna})
	if err != nil || len(sva) != 2 {
		t.Fatalf("podrijetlo bez izvora arhive: %d očitanja, %v", len(sva), err)
	}
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(4, 0), Do: satJavni(4, 0)}); err == nil {
		t.Error("razdoblje bez trajanja je upisano")
	}
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: "nema", Origin: podrijetloJ,
		Od: satJavni(1, 0), Do: satJavni(4, 0)}); err != nil {
		t.Fatal(err)
	}
	if sva, err := repo.List(ctx, ReadingFilter{StationID: "nema"}); err != nil || len(sva) != 0 {
		t.Errorf("obrisana letva: %d očitanja, %v", len(sva), err)
	}
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(1, 0), Do: satJavni(4, 0)}); err != nil {
		t.Fatal(err)
	}
	repo.PostaviJavnaIzArhive(func() *ArhivaRepository { return nil }, map[string]string{podrijetloJ: "hv-uzivo"})
	if sva, err := repo.List(ctx, ReadingFilter{StationID: letvaJavna}); !errors.Is(err, ErrArhivaZaboravljenih) || len(sva) != 2 {
		t.Errorf("bez arhive uz zaborav: %d očitanja, %v", len(sva), err)
	}
	if z, err := repo.Zaboravljeno(ctx, nil, time.Time{}, time.Time{}); err != nil || z != nil {
		t.Errorf("bez letava: %v, %v", z, err)
	}
	var prazna *ArhivaRepository
	if v, err := prazna.JavneVrijednosti(ctx, "lipovac", "hv-uzivo", satJavni(1, 0), satJavni(4, 0)); v != nil || err != nil {
		t.Errorf("arhiva koje nema: %v, %v", v, err)
	}
	arh.Close()
	if _, err := arh.JavneVrijednosti(ctx, "lipovac", "hv-uzivo", satJavni(1, 0), satJavni(4, 0)); err == nil {
		t.Error("zatvorena arhiva prošla je bez greške")
	}
}

// Greška čitanja zaboravljenih razdoblja ide pozivatelju, ne tiho.
func TestJavnaIzArhiveGreskaBaze(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	if _, err := repo.db.Exec(`DROP TABLE zaboravljena_javna`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.List(ctx, ReadingFilter{StationID: letvaJavna}); err == nil {
		t.Error("popis bez tablice zaborava prošao je bez greške")
	}
	if _, err := repo.ListForGauges(ctx, []string{letvaJavna}, nil, time.Time{}, time.Time{}); err == nil {
		t.Error("popis letava bez tablice zaborava prošao je bez greške")
	}
}

// Sat s ispravkom po ručnom očitanju iz arhive dolazi s ispravljenim
// vodostajem, a uz njega stoji što je rekao izvor, kao u bazi; sat bez
// ispravka ostaje kakav je bio.
func TestJavnaIzArhiveIspravljeno(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	if _, err := repo.db.Exec(`DELETE FROM readings WHERE level_cm = 140`); err != nil {
		t.Fatal(err)
	}
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(1, 0), Do: satJavni(4, 0)}); err != nil {
		t.Fatal(err)
	}
	sva, err := repo.List(ctx, ReadingFilter{StationID: letvaJavna})
	if err != nil {
		t.Fatal(err)
	}
	if got := razine(sva); !jednako(got, []int{143, 131, 130, 120}) {
		t.Fatalf("popis: %v, očekivano 143, 131, 130, 120", got)
	}
	if isp := sva[0]; !isp.IzArhive || isp.SirovoCm == nil || *isp.SirovoCm != 140 || isp.IspravakPoRucnom(models.Umjerenje{}) != 3 {
		t.Errorf("ispravljeno očitanje: iz arhive %v, izvor %v, ispravak %d", isp.IzArhive, isp.SirovoCm, isp.IspravakPoRucnom(models.Umjerenje{}))
	}
	if sva[2].SirovoCm != nil {
		t.Errorf("sat bez ispravka nosi vrijednost izvora %d", *sva[2].SirovoCm)
	}
	if cmIz(nil) != nil {
		t.Error("vodostaj kojeg nema dobio je vrijednost")
	}
}

// Vodostaj izvora odvojen u niz kvarova ne vraća se na popis ni kao
// ispravljeni: i on je izračunat iz krive vrijednosti. Protok i temperatura
// istog sata ostaju, bez vodostaja.
func TestIspravljenoIzKvaraNijeNaPopisu(t *testing.T) {
	kvar, uzTemperaturu := itoa64(satJavni(2, 8).Unix()), itoa64(satJavni(2, 9).Unix())
	repo, arh := bazaSJavnim(t, `INSERT INTO ocitanja VALUES (5, `+kvar+`, 1010),
		(6, `+uzTemperaturu+`, 999), (5, `+uzTemperaturu+`, 1010), (4, `+uzTemperaturu+`, 7.0)`)
	ctx := context.Background()
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(1, 0), Do: satJavni(4, 0)}); err != nil {
		t.Fatal(err)
	}
	iz, err := repo.JavnaIzArhive(ctx, letvaJavna, satJavni(1, 0), satJavni(4, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got := razine(iz); !jednako(got, []int{143, 130, 120}) {
		t.Errorf("vodostaji iz arhive %v, želim 143, 130 i 120", got)
	}
	v, err := arh.JavneVrijednosti(ctx, "lipovac", "hv-uzivo", satJavni(2, 8), satJavni(2, 10))
	if err != nil {
		t.Fatal(err)
	}
	if len(v) != 1 || !v[0].Kad.Equal(satJavni(2, 9)) || v[0].Ispravljeno != nil || v[0].Temperatura == nil {
		t.Errorf("iz sati u kvaru: %+v, želim samo temperaturu iz 9 h", v)
	}
}

// JavnaIzArhive daje samo ono što čita arhiva, i za sat koji je još u bazi:
// izvoz starog izdanja tako dopuni rupe, a sat iz baze ionako ima.
func TestJavnaIzArhiveSamoIzArhive(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	if nista, err := repo.JavnaIzArhive(ctx, letvaJavna, satJavni(1, 0), satJavni(4, 0)); err != nil || len(nista) != 0 {
		t.Errorf("bez zaborava: %v (%v)", razine(nista), err)
	}
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(1, 0), Do: satJavni(4, 0)}); err != nil {
		t.Fatal(err)
	}
	iz, err := repo.JavnaIzArhive(ctx, letvaJavna, satJavni(1, 12), satJavni(4, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got := razine(iz); !jednako(got, []int{143, 130}) {
		t.Errorf("iz arhive od 1. 3. u 12 h: %v, očekivano 143 i 130", got)
	}
	for _, rd := range iz {
		if !rd.IzArhive || rd.StationID != letvaJavna {
			t.Errorf("očitanje %+v nije iz arhive ili nije s letve", rd)
		}
	}
	// izvan zaboravljenog nema se što čitati, i bez arhive
	repo.PostaviJavnaIzArhive(func() *ArhivaRepository { return nil }, nil)
	if nista, err := repo.JavnaIzArhive(ctx, letvaJavna, satJavni(4, 0), satJavni(5, 0)); err != nil || len(nista) != 0 {
		t.Errorf("izvan zaborava bez arhive: %v (%v)", razine(nista), err)
	}
	// u zaboravljenom razdoblju arhiva mora biti, inače greška
	if _, err := repo.JavnaIzArhive(ctx, letvaJavna, satJavni(1, 0), satJavni(2, 0)); !errors.Is(err, ErrArhivaZaboravljenih) {
		t.Errorf("zaboravljeno, a arhive nema: %v", err)
	}
	repo.javna = nil
	if _, err := repo.JavnaIzArhive(ctx, letvaJavna, satJavni(3, 23), satJavni(4, 0)); !errors.Is(err, ErrArhivaZaboravljenih) {
		t.Errorf("zaboravljeno bez dopune iz arhive: %v", err)
	}
}

// ImaZaboravljenih gleda samo letvu i razdoblje, bilo kojeg podrijetla, s
// rubovima kao u bazi: razdoblje [od, do) siječe popis [od, do].
func TestImaZaboravljenih(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	if ImaZaboravljenih(letvaJavna, satJavni(1, 0), satJavni(9, 0)) {
		t.Error("bez ijednog razdoblja letva ima zaborav")
	}
	if err := repo.ZapamtiZaboravljeno(context.Background(), ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: "dhmz",
		Od: satJavni(2, 0), Do: satJavni(3, 0)}); err != nil {
		t.Fatal(err)
	}
	for _, k := range []struct {
		letva  string
		od, do time.Time
		ima    bool
	}{
		{letvaJavna, satJavni(1, 0), satJavni(2, 0), true},
		{letvaJavna, satJavni(2, 23), satJavni(4, 0), true},
		{letvaJavna, satJavni(3, 0), satJavni(4, 0), false},
		{letvaJavna, satJavni(1, 0), satJavni(1, 23), false},
		{"druga", satJavni(1, 0), satJavni(9, 0), false},
	} {
		if ima := ImaZaboravljenih(k.letva, k.od, k.do); ima != k.ima {
			t.Errorf("%s od %v do %v: %v, želi %v", k.letva, k.od, k.do, ima, k.ima)
		}
	}
}
