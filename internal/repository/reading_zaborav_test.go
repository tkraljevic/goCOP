package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
)

// javnoUBazi je javno očitanje Lipovca s identitetom kao pri preuzimanju.
func javnoUBazi(kad time.Time, cm int, biljeska string) models.Reading {
	return models.Reading{ID: db.StableID("reading", letvaJavna+"|"+podrijetloJ+":"+kad.Format(time.RFC3339)),
		StationID: letvaJavna, MeasuredAt: kad, LevelCm: &cm, Note: biljeska,
		Source: models.ReadingSourceImport, Origin: podrijetloJ}
}

// Briše se samo ono što popis poslije pokaže iz arhive: puni sat s istim
// vodostajem i desetminutno uz puni sat u arhivi. Ostaje očitanje s
// bilješkom, sat izdvojen u niz kvarova, sat kojeg arhiva nema i sat na
// kojem arhiva pokazuje drugi vodostaj; ručno očitanje se ne dira.
func TestZaboraviJavna(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	if _, err := repo.ImportBatch(ctx, []models.Reading{
		javnoUBazi(satJavni(1, 6), 120, ""),
		javnoUBazi(satJavni(1, 6).Add(10*time.Minute), 121, ""),
		javnoUBazi(satJavni(2, 6), 130, "motritelj javio"),
		javnoUBazi(satJavni(2, 8), 999, ""),
		javnoUBazi(satJavni(2, 9), 132, ""),
		javnoUBazi(satJavni(5, 6), 150, ""), // poslije granice
	}); err != nil {
		t.Fatal(err)
	}
	iz, err := repo.ZaboraviJavna(ctx, satJavni(4, 0))
	if err != nil {
		t.Fatal(err)
	}
	if iz.Obrisano != 2 || iz.Biljeska != 1 || iz.Kvar != 1 || iz.BezArhive != 2 {
		t.Errorf("ishod %+v, očekivano obrisano 2, bilješka 1, kvar 1, bez arhive 2 (2. 3. 9 h i 3. 3. s ispravkom)", iz)
	}
	if iz.PoPodrijetlu[podrijetloJ] != 2 {
		t.Errorf("po podrijetlu: %v", iz.PoPodrijetlu)
	}
	if iz.Verzija == 0 {
		t.Error("iz knjige nije obrisana nijedna verzija")
	}
	var ostalo int
	if err := repo.db.QueryRow(`SELECT count(*) FROM readings WHERE station_id = ?`, letvaJavna).Scan(&ostalo); err != nil {
		t.Fatal(err)
	}
	if ostalo != 6 { // pet javnih i ručno
		t.Errorf("u bazi je ostalo %d očitanja, očekivano 6", ostalo)
	}
	razdoblja, err := repo.Zaboravljeno(ctx, []string{letvaJavna}, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(razdoblja) != 1 || !razdoblja[0].Od.Equal(satJavni(1, 6)) || !razdoblja[0].Do.Equal(satJavni(2, 6)) {
		t.Errorf("razdoblja zaborava: %+v, očekivano 1. 3. 6 h – 2. 3. 6 h", razdoblja)
	}
	sva, err := repo.List(ctx, ReadingFilter{StationID: letvaJavna, To: satJavni(1, 23)})
	if err != nil {
		t.Fatal(err)
	}
	if got := razine(sva); !jednako(got, []int{120}) {
		t.Errorf("1. 3. na popisu: %v, očekivano samo 120 iz arhive", got)
	}

	// drugi put nema ništa novo: ništa se ne briše ni ne upisuje
	if iz, err = repo.ZaboraviJavna(ctx, satJavni(4, 0)); err != nil || iz.Obrisano != 0 {
		t.Errorf("drugo brisanje: %+v, %v", iz, err)
	}
}

// Desetminutno očitanje vodostaja briše se samo kad arhiva za njegov puni
// sat pokazuje vodostaj. Ostaje u satu izdvojenom u niz kvarova i kad arhiva
// za taj sat ima samo protok ili temperaturu, jer popis poslije ne bi
// pokazao nijedan vodostaj za taj sat.
func TestZaboraviJavnaSatBezVodostajaUArhivi(t *testing.T) {
	repo, arh := bazaSJavnim(t)
	ctx := context.Background()
	// 2. 3. u 8 h vodostaj je u nizu kvarova, a protok, temperatura i
	// vodostaj ispravljen po ručnom ostali su u arhivi (niz ispravljenih ne
	// prolazi kroz kvarove); 1. 3. u 9 h arhiva ima samo protok. Arhiva je
	// otvorena samo za čitanje, pa se dopunjuje svojom vezom.
	upis, err := sql.Open("sqlite", arh.put)
	if err != nil {
		t.Fatal(err)
	}
	defer upis.Close()
	if _, err := upis.Exec(`INSERT INTO ocitanja VALUES
		(2, ` + itoa64(satJavni(2, 8).Unix()) + `, 60.5),
		(4, ` + itoa64(satJavni(2, 8).Unix()) + `, 8),
		(5, ` + itoa64(satJavni(2, 8).Unix()) + `, 135),
		(2, ` + itoa64(satJavni(1, 9).Unix()) + `, 50)`); err != nil {
		t.Fatal(err)
	}
	desetMin := func(kad time.Time, minuta int) time.Time { return kad.Add(time.Duration(minuta) * time.Minute) }
	if _, err := repo.ImportBatch(ctx, []models.Reading{
		javnoUBazi(satJavni(1, 6), 120, ""),                    // isti vodostaj u arhivi: briše se
		javnoUBazi(desetMin(satJavni(1, 6), 20), 122, ""),      // puni sat s vodostajem: briše se
		javnoUBazi(desetMin(satJavni(1, 6), 30), 123, "javio"), // bilješka: ostaje
		javnoUBazi(desetMin(satJavni(1, 9), 10), 125, ""),      // puni sat samo s protokom: ostaje
		javnoUBazi(satJavni(2, 8), 135, ""),                    // sat kvara s istim ispravljenim: ostaje
		javnoUBazi(desetMin(satJavni(2, 8), 10), 133, ""),      // sat kvara s ispravljenim: ostaje
	}); err != nil {
		t.Fatal(err)
	}
	iz, err := repo.ZaboraviJavna(ctx, satJavni(3, 0))
	if err != nil {
		t.Fatal(err)
	}
	if iz.Obrisano != 2 || iz.Biljeska != 1 || iz.Kvar != 2 || iz.BezArhive != 1 {
		t.Errorf("ishod %+v, očekivano obrisano 2, bilješka 1, kvar 2 (2. 3. 8:00 i 8:10), bez arhive 1 (1. 3. 9:10)", iz)
	}
	rows, err := repo.db.Query(`SELECT level_cm FROM readings WHERE station_id = ? AND source = ? AND measured_at < ?
		ORDER BY measured_at`, letvaJavna, models.ReadingSourceImport, satJavni(3, 0))
	var ostalo []int
	err = zaRedove(rows, err, func() error {
		var cm int
		err := rows.Scan(&cm)
		ostalo = append(ostalo, cm)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !jednako(ostalo, []int{123, 125, 135, 133}) {
		t.Errorf("ostala javna očitanja: %v, očekivano 123, 125, 135 i 133", ostalo)
	}

	// desetminutno očitanje bez vodostaja pokriva svaki puni sat u arhivi
	samoProtok := map[int64]JavnaVrijednost{satJavni(1, 9).Unix(): {Kad: satJavni(1, 9), Protok: new(float64)}}
	if !(kandidatZaborava{kad: desetMin(satJavni(1, 9), 10)}).pokriven(samoProtok) {
		t.Error("desetminutno očitanje bez vodostaja nije pokriveno punim satom s protokom")
	}

	// izvor koji arhiva drži i izvan punog sata: kvar je na samom trenutku
	// očitanja, a puni sat ima vodostaj
	cm, vodostaj := 125, 120.0
	uKvaru := []kandidatZaborava{{id: "9:05", kad: desetMin(satJavni(1, 9), 5), razina: &cm}}
	var izK IshodZaborava
	ids := odluci(uKvaru, map[int64]JavnaVrijednost{satJavni(1, 9).Unix(): {Kad: satJavni(1, 9), Vodostaj: &vodostaj}},
		map[int64]bool{desetMin(satJavni(1, 9), 5).Unix(): true}, &izK)
	if len(ids) != 0 || izK.Kvar != 1 {
		t.Errorf("očitanje izdvojeno u kvarove na svom trenutku: obrisano %v, ishod %+v", ids, izK)
	}
}

// Desetminutno očitanje briše se uz svoj puni sat iz arhive, pa ga popis
// poslije pokazuje i kad tog punog sata u bazi nije bilo: kad razdoblje
// počinje na desetminutnom i kad ono dobije svoju sekundu unutar već
// zapisanog vremena.
func TestZaboraviJavnaPuniSatDesetminutnog(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	for _, k := range []struct{ dan, cm, sat int }{
		{2, 131, 130}, // razdoblje 2. 3. 6:20 – 3. 3. 0 h
		{1, 121, 120}, // 1. 3. 6:20 je prije zapisanog: razdoblje od jedne sekunde
	} {
		if _, err := repo.ImportBatch(ctx, []models.Reading{
			javnoUBazi(satJavni(k.dan, 6).Add(20*time.Minute), k.cm, ""),
		}); err != nil {
			t.Fatal(err)
		}
		if iz, err := repo.ZaboraviJavna(ctx, satJavni(3, 0)); err != nil || iz.Obrisano != 1 {
			t.Fatalf("%d. 3.: %+v, %v", k.dan, iz, err)
		}
		sva, err := repo.List(ctx, ReadingFilter{StationID: letvaJavna, From: satJavni(k.dan, 0),
			To: satJavni(k.dan, 6).Add(30 * time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		if got := razine(sva); !jednako(got, []int{k.sat}) {
			t.Errorf("%d. 3. do 6:30 na popisu: %v, očekivano puni sat %d iz arhive", k.dan, got, k.sat)
		}
	}
	razdoblja, err := repo.Zaboravljeno(ctx, []string{letvaJavna}, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(razdoblja) != 2 || !razdoblja[0].Do.Equal(satJavni(1, 6).Add(20*time.Minute+time.Second)) {
		t.Errorf("razdoblja: %+v, očekivano sekunda 1. 3. u 6:20 i 2. 3. 6:20 – 3. 3. 0 h", razdoblja)
	}
}

// Razdoblje se nastavlja na zapisano, reže se kod očitanja koje ostaje, a
// očitanje obrisano unutar zapisanog vremena dobije svoje.
func TestRazdobljaZaborava(t *testing.T) {
	k := letvaZaborava{stationID: letvaJavna, origin: podrijetloJ}
	kandidati := []kandidatZaborava{
		{kad: satJavni(1, 6), brisi: true},
		{kad: satJavni(2, 0)},
		{kad: satJavni(2, 6), brisi: true},
		{kad: satJavni(2, 7), brisi: true},
		{kad: satJavni(3, 0)},
		{kad: satJavni(3, 1)},
		{kad: satJavni(3, 6), brisi: true},
	}
	got := razdobljaZaborava(k, kandidati, satJavni(2, 0), satJavni(4, 0))
	want := [][2]time.Time{
		{satJavni(1, 6), satJavni(1, 6).Add(time.Second)},
		{satJavni(2, 6), satJavni(3, 0)}, // očitanje točno na kraju zapisanog zatvara ga
		{satJavni(3, 6), satJavni(4, 0)},
	}
	if len(got) != len(want) {
		t.Fatalf("razdoblja: %+v", got)
	}
	for i, w := range want {
		if !got[i].Od.Equal(w[0]) || !got[i].Do.Equal(w[1]) {
			t.Errorf("%d: %s – %s, očekivano %s – %s", i, got[i].Od, got[i].Do, w[0], w[1])
		}
	}
	if r := razdobljaZaborava(k, []kandidatZaborava{{kad: satJavni(1, 6)}}, time.Time{}, satJavni(4, 0)); len(r) != 0 {
		t.Errorf("bez brisanja razdoblja: %+v", r)
	}
}

// Bez arhive i bez dopune iz arhive ništa se ne briše; greška baze se javi.
func TestZaboraviJavnaRubovi(t *testing.T) {
	ctx := context.Background()
	repo, _ := bazaSJavnim(t)
	if _, err := repo.ImportBatch(ctx, []models.Reading{javnoUBazi(satJavni(1, 6), 120, "")}); err != nil {
		t.Fatal(err)
	}
	arhiva := repo.javna.arhiva
	repo.javna.arhiva = func() *ArhivaRepository { return nil }
	if iz, err := repo.ZaboraviJavna(ctx, satJavni(4, 0)); err != nil || iz.Obrisano != 0 {
		t.Errorf("bez arhive: %+v, %v", iz, err)
	}
	repo.javna.arhiva = arhiva
	bez := NewReadingRepository(repo.db, repo.rec)
	if iz, err := bez.ZaboraviJavna(ctx, satJavni(4, 0)); err != nil || iz.Obrisano != 0 {
		t.Errorf("bez dopune iz arhive: %+v, %v", iz, err)
	}
	repo.db.Close()
	if _, err := repo.ZaboraviJavna(ctx, satJavni(4, 0)); err == nil {
		t.Error("zatvorena baza prošla je bez greške")
	}
}

// Greška upisa razdoblja, čitanja zapisanih razdoblja i čitanja arhive
// prekida brisanje prije nego što se išta obriše.
func TestZaboraviJavnaGreske(t *testing.T) {
	ctx := context.Background()
	repo, _ := bazaSJavnim(t)
	if _, err := repo.ImportBatch(ctx, []models.Reading{javnoUBazi(satJavni(1, 6), 120, "")}); err != nil {
		t.Fatal(err)
	}
	obrisano := func() bool {
		var n int
		if err := repo.db.QueryRow(`SELECT count(*) FROM readings WHERE level_cm = 120`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 0
	}
	if _, err := repo.db.Exec(`CREATE TRIGGER ne_upisuj BEFORE INSERT ON zaboravljena_javna
		BEGIN SELECT RAISE(ABORT, 'upis zabranjen'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ZaboraviJavna(ctx, satJavni(4, 0)); err == nil || obrisano() {
		t.Errorf("neupisano razdoblje: %v, obrisano %v", err, obrisano())
	}
	if _, err := repo.db.Exec(`DROP TABLE zaboravljena_javna`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ZaboraviJavna(ctx, satJavni(4, 0)); err == nil || obrisano() {
		t.Errorf("bez tablice razdoblja: %v, obrisano %v", err, obrisano())
	}
	if _, err := repo.db.Exec(`CREATE TABLE zaboravljena_javna (station_id TEXT, origin TEXT, od DATETIME, do_ DATETIME,
		PRIMARY KEY (station_id, origin, od))`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.db.Exec(`CREATE TRIGGER ne_brisi BEFORE DELETE ON readings
		BEGIN SELECT RAISE(ABORT, 'brisanje zabranjeno'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ZaboraviJavna(ctx, satJavni(4, 0)); err == nil || obrisano() {
		t.Errorf("brisanje koje je baza odbila: %v, obrisano %v", err, obrisano())
	}
	if _, err := repo.db.Exec(`DROP TRIGGER ne_brisi; UPDATE readings SET level_cm = 'nije broj' WHERE level_cm = 120`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ZaboraviJavna(ctx, satJavni(4, 0)); err == nil {
		t.Error("nečitljivo očitanje prošlo je bez greške")
	}
	if _, err := repo.db.Exec(`UPDATE readings SET level_cm = 120 WHERE level_cm = 'nije broj'`); err != nil {
		t.Fatal(err)
	}
	prazna := slozArhivu(t, nil, `CREATE TABLE nizovi (id INTEGER PRIMARY KEY, sliv TEXT, letva TEXT, izvor TEXT, velicina TEXT, vrsta TEXT)`)
	repo.javna.arhiva = func() *ArhivaRepository { return prazna }
	if _, err := repo.ZaboraviJavna(ctx, satJavni(4, 0)); err == nil || obrisano() {
		t.Errorf("arhiva bez očitanja: %v, obrisano %v", err, obrisano())
	}
}

// Razdoblje koje se nastavlja na zapisano produži ga, umjesto novog retka.
func TestUpisiZaboravProduzuje(t *testing.T) {
	ctx := context.Background()
	repo, _ := bazaSJavnim(t)
	for _, z := range []ZaboravljenoRazdoblje{
		{StationID: "s-1", Origin: "hv", Od: satJavni(1, 0), Do: satJavni(2, 0)},
		{StationID: "s-1", Origin: "hv", Od: satJavni(2, 0), Do: satJavni(3, 0)},
	} {
		if err := repo.upisiZaborav(ctx, z); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := repo.db.QueryRow(`SELECT count(*) FROM zaboravljena_javna WHERE station_id = 's-1'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	kraj, err := repo.krajZaborava(ctx, letvaZaborava{stationID: "s-1", origin: "hv"})
	if err != nil || n != 1 || !kraj.Equal(satJavni(3, 0)) {
		t.Errorf("%d razdoblja, kraj %v, %v", n, kraj, err)
	}
}

// Kad brisanje iz knjige padne, očitanje ostaje u bazi zajedno sa svojim
// verzijama, pa ga sljedeće brisanje obriše cijelog. Prije je očitanje već
// bilo obrisano, a verzije su ostale u knjizi zauvijek.
func TestZaboraviJavnaKnjigaPadneOcitanjeOstaje(t *testing.T) {
	ctx := context.Background()
	repo, _ := bazaSJavnim(t)
	staro := javnoUBazi(satJavni(1, 6), 120, "")
	// kasnije očitanje u istom kanalu drži najveću verziju, pa verzija
	// starog nije ona koju granica čuva
	if _, err := repo.ImportBatch(ctx, []models.Reading{staro, javnoUBazi(satJavni(5, 6), 150, "")}); err != nil {
		t.Fatal(err)
	}
	stanje := func() (ocitanja, verzija int) {
		t.Helper()
		if err := repo.db.QueryRow(`SELECT count(*) FROM readings WHERE id = ?`, staro.ID).Scan(&ocitanja); err != nil {
			t.Fatal(err)
		}
		if err := repo.db.QueryRow(`SELECT count(*) FROM record_versions WHERE entity = ? AND entity_id = ?`,
			EntityReadings, staro.ID).Scan(&verzija); err != nil {
			t.Fatal(err)
		}
		return ocitanja, verzija
	}
	if _, err := repo.db.Exec(`CREATE TRIGGER ne_brisi_verzije BEFORE DELETE ON record_versions
		BEGIN SELECT RAISE(ABORT, 'zauzeto'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ZaboraviJavna(ctx, satJavni(4, 0)); err == nil {
		t.Fatal("brisanje iz knjige palo je bez greške")
	}
	if o, v := stanje(); o != 1 || v == 0 {
		t.Fatalf("nakon pada knjige: očitanja %d, verzija %d; očekivano oboje ostaje", o, v)
	}
	if _, err := repo.db.Exec(`DROP TRIGGER ne_brisi_verzije`); err != nil {
		t.Fatal(err)
	}
	iz, err := repo.ZaboraviJavna(ctx, satJavni(4, 0))
	if err != nil {
		t.Fatal(err)
	}
	if o, v := stanje(); o != 0 || v != 0 || iz.Obrisano != 1 || iz.Verzija == 0 {
		t.Errorf("ponovno brisanje: očitanja %d, verzija %d, ishod %+v; očekivano sve obrisano", o, v, iz)
	}
}

// Letva s greškom ne zaustavlja ostale: preskoči se, a ostale letve se
// obrišu. Arhiva se uzima za svaku letvu, pa letva iza zatvorene veze na
// arhivu dobije novu vezu (gradnja svježe arhive vezu zamjenjuje).
func TestZaboraviJavnaPreskociLetvuSGreskom(t *testing.T) {
	ctx := context.Background()
	repo, arh := bazaSJavnim(t)
	const druga = "99999999-2222-3333-4444-555555555555"
	if _, err := repo.db.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
		VALUES (?, 'aljmas', 'Aljmaš', '2026-01-01 00:00:00', '2026-01-01 00:00:00')`, druga); err != nil {
		t.Fatal(err)
	}
	prvo := javnoUBazi(satJavni(1, 6), 120, "")
	drugo := javnoUBazi(satJavni(1, 6), 80, "")
	drugo.StationID = druga
	drugo.ID = db.StableID("reading", druga+"|"+podrijetloJ+":"+satJavni(1, 6).Format(time.RFC3339))
	if _, err := repo.ImportBatch(ctx, []models.Reading{prvo, drugo}); err != nil {
		t.Fatal(err)
	}
	stara := slozArhivu(t, nil, `CREATE TABLE nizovi (id INTEGER PRIMARY KEY)`)
	_ = stara.Close()
	pozivi := 0
	repo.javna.arhiva = func() *ArhivaRepository {
		pozivi++
		if pozivi == 2 { // prva letva (Aljmaš) dobije zatvorenu vezu
			return stara
		}
		return arh
	}
	iz, err := repo.ZaboraviJavna(ctx, satJavni(4, 0))
	if err == nil || !strings.Contains(err.Error(), "aljmas") {
		t.Fatalf("greška %v, treba javiti letvu aljmas", err)
	}
	if iz.Greske != 1 || iz.Obrisano != 1 {
		t.Errorf("ishod %+v, treba 1 letva s greškom i 1 obrisano (Lipovac)", iz)
	}
	var ostala int
	if err := repo.db.QueryRow(`SELECT count(*) FROM readings WHERE station_id = ?`, druga).Scan(&ostala); err != nil {
		t.Fatal(err)
	}
	if ostala != 1 {
		t.Errorf("na letvi s greškom ostalo %d očitanja, treba 1", ostala)
	}
}

// Otkazano brisanje staje prije sljedeće letve: letva iza otkazivanja se ne
// dira, a greška kaže da je otkazano.
func TestZaboraviJavnaOtkazano(t *testing.T) {
	repo, arh := bazaSJavnim(t)
	const druga = "99999999-2222-3333-4444-555555555555"
	if _, err := repo.db.Exec(`INSERT INTO stations (id, code, name, created_at, updated_at)
		VALUES (?, 'aljmas', 'Aljmaš', '2026-01-01 00:00:00', '2026-01-01 00:00:00')`, druga); err != nil {
		t.Fatal(err)
	}
	drugo := javnoUBazi(satJavni(1, 6), 80, "")
	drugo.StationID = druga
	drugo.ID = db.StableID("reading", druga+"|"+podrijetloJ+":"+satJavni(1, 6).Format(time.RFC3339))
	if _, err := repo.ImportBatch(context.Background(), []models.Reading{javnoUBazi(satJavni(1, 6), 120, ""), drugo}); err != nil {
		t.Fatal(err)
	}
	ctx, otkazi := context.WithCancel(context.Background())
	defer otkazi()
	pozivi := 0
	repo.javna.arhiva = func() *ArhivaRepository {
		pozivi++
		if pozivi == 2 { // otkazano dok se obrađuje prva letva (Aljmaš)
			otkazi()
		}
		return arh
	}
	iz, err := repo.ZaboraviJavna(ctx, satJavni(4, 0))
	if !errors.Is(err, context.Canceled) || iz.Obrisano != 0 {
		t.Errorf("otkazano: %+v, %v", iz, err)
	}
	if pozivi != 2 {
		t.Errorf("arhiva uzeta %d puta, druga letva se nije smjela obraditi", pozivi)
	}
}

// U poruci su prve tri letve s greškom, a ostale samo prebrojene.
func TestSazetakGresaka(t *testing.T) {
	var greske []error
	for _, l := range []string{"a", "b", "c", "d", "e"} {
		greske = append(greske, errors.New(l))
	}
	if got := sazetakGresaka(greske).Error(); got != "a\nb\nc\ni još 2 letvi s greškom" {
		t.Errorf("sažetak %q", got)
	}
	if sazetakGresaka(nil) != nil {
		t.Error("bez grešaka treba nil")
	}
}

// Kad arhiva nestane usred brisanja, preostale letve se ne diraju i to nije
// greška.
func TestZaboraviJavnaArhivaNestala(t *testing.T) {
	ctx := context.Background()
	repo, arh := bazaSJavnim(t)
	if _, err := repo.ImportBatch(ctx, []models.Reading{javnoUBazi(satJavni(1, 6), 120, "")}); err != nil {
		t.Fatal(err)
	}
	pozivi := 0
	repo.javna.arhiva = func() *ArhivaRepository {
		pozivi++
		if pozivi == 1 {
			return arh
		}
		return nil
	}
	if iz, err := repo.ZaboraviJavna(ctx, satJavni(4, 0)); err != nil || iz.Obrisano != 0 || iz.Greske != 0 {
		t.Errorf("arhiva nestala: %+v, %v", iz, err)
	}
}

// Očitanje s ispravkom koji se ne vidi ostaje dok ga administrator ne
// pregleda, i na površini i u knjizi; drugo iz istog sata ode
func TestZaboraviJavnaOstavljaNepregledanIspravak(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	ceka, ode := javnoUBazi(satJavni(1, 6), 120, ""), javnoUBazi(satJavni(1, 6).Add(10*time.Minute), 121, "")
	if _, err := repo.ImportBatch(ctx, []models.Reading{ceka, ode}); err != nil {
		t.Fatal(err)
	}
	vidi, err := repo.rec.Latest(ctx, EntityReadings, ceka.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	ispravak := oznakaU(time.Now().Add(-time.Hour), 41)
	if _, err := repo.db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, payload, created_at, channel)
		VALUES (?, ?, ?, 'laptop-a', ?, '{}', ?, ?)`, ispravak, EntityReadings, ceka.ID.String(), vidi.VersionID, time.Now().UTC(), vidi.Channel); err != nil {
		t.Fatal(err)
	}
	if iz, err := repo.ZaboraviJavna(ctx, satJavni(4, 0)); err != nil || iz.Obrisano != 1 || iz.Ispravak != 1 {
		t.Fatalf("prije pregleda: %+v, %v; očekivano obrisano 1, s ispravkom 1", iz, err)
	}
	if v, err := repo.rec.History(ctx, EntityReadings, ceka.ID.String()); err != nil || len(v) != 2 {
		t.Errorf("u knjizi %d verzija (%v), očekivano 2", len(v), err)
	}
	if err := repo.rec.OznaciPregledanim(ctx, ispravak, "Ana Anić"); err != nil {
		t.Fatal(err)
	}
	if iz, err := repo.ZaboraviJavna(ctx, satJavni(4, 0)); err != nil || iz.Obrisano != 1 || iz.Ispravak != 0 {
		t.Errorf("nakon pregleda: %+v, %v; očekivano obrisano 1", iz, err)
	}
}

// Očitanje kojem je čovjek promijenio vodostaj ostaje, i bez bilješke i kad
// arhiva drži isti broj: bez njega i njegovih verzija stari se vodostaj više
// ne bi mogao vratiti. Kad se vrati, očitanje je opet samo preuzeto i briše
// se kao i ostala.
func TestZaboraviJavnaOstavljaIzmijenjeno(t *testing.T) {
	ctx := context.Background()
	repo, _ := bazaSJavnim(t)
	izmijenjeno := javnoUBazi(satJavni(2, 6), 112, "")
	if _, err := repo.ImportBatch(ctx, []models.Reading{javnoUBazi(satJavni(1, 6), 120, ""), izmijenjeno}); err != nil {
		t.Fatal(err)
	}
	cm := 130 // kao u arhivi
	izmijenjeno.LevelCm = &cm
	if err := repo.Update(ctx, &izmijenjeno); err != nil {
		t.Fatal(err)
	}
	iz, err := repo.ZaboraviJavna(ctx, satJavni(3, 0))
	if err != nil || iz.Obrisano != 1 || iz.Biljeska != 1 {
		t.Fatalf("ishod %+v, %v; očekivano obrisano 1, a ostalo 1 koje je promijenio čovjek", iz, err)
	}
	stavke, _, err := repo.PlanVracanja(ctx, []LetvaIspravka{{ID: letvaJavna, Sifra: "lipovac"}}, satJavni(2, 6), satJavni(2, 6), false, "")
	if err != nil || len(stavke) != 1 {
		t.Fatalf("plan vraćanja: %+v, %v", stavke, err)
	}
	if err := repo.Vrati(ctx, stavke, time.Now()); err != nil {
		t.Fatal(err)
	}
	rd, err := repo.Get(ctx, izmijenjeno.ID)
	if err != nil || rd == nil || rd.LevelCm == nil || *rd.LevelCm != 112 {
		t.Fatalf("poslije vraćanja: %+v, %v; očekivano 112", rd, err)
	}
	if iz, err = repo.ZaboraviJavna(ctx, satJavni(3, 0)); err != nil || iz.Biljeska != 0 {
		t.Errorf("poslije vraćanja: %+v, %v; očekivano da ga trag čovjeka više ne čuva", iz, err)
	}
}
