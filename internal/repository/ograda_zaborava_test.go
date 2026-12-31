package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// verzijaOcitanja je primljena verzija očitanja letve Lipovac.
func verzijaOcitanja(t *testing.T, source, origin string, kad time.Time) ledger.Version {
	t.Helper()
	cm := 150
	payload, err := json.Marshal(models.Reading{StationID: letvaJavna, MeasuredAt: kad, LevelCm: &cm,
		Source: source, Origin: origin})
	if err != nil {
		t.Fatal(err)
	}
	return ledger.Version{Entity: EntityReadings, Payload: payload}
}

// Primljeno javno očitanje iz obrisanog razdoblja ne prima se; ručno, drugo
// podrijetlo i vrijeme izvan razdoblja prolaze. Ograda vrijedi i za letvu
// koju čvor prati u cijelosti.
func TestOgradaZaboravaUPrimanju(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	if v := verzijaOcitanja(t, models.ReadingSourceImport, podrijetloJ, satJavni(2, 6)); !KeepVersion(v) {
		t.Fatal("bez razdoblja zaborava javno očitanje je odbijeno")
	}
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(1, 0), Do: satJavni(3, 0)}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { SetReadingHistoryPolicy(ReadingHistoryPolicy{}) })
	SetReadingHistoryPolicy(ReadingHistoryPolicy{Followed: map[string]bool{letvaJavna: true}})
	slucajevi := []struct {
		ime            string
		source, origin string
		kad            time.Time
		prima          bool
	}{
		{"javno u razdoblju", models.ReadingSourceImport, podrijetloJ, satJavni(2, 6), false},
		{"javno na početku razdoblja", models.ReadingSourceImport, podrijetloJ, satJavni(1, 0), false},
		{"javno na kraju razdoblja", models.ReadingSourceImport, podrijetloJ, satJavni(3, 0), true},
		{"ručno u razdoblju", models.ReadingSourceManual, models.ReadingOriginGoCOP, satJavni(2, 7), true},
		{"drugo podrijetlo", models.ReadingSourceImport, "zalijepljeno", satJavni(2, 6), true},
	}
	for _, s := range slucajevi {
		if got := KeepVersion(verzijaOcitanja(t, s.source, s.origin, s.kad)); got != s.prima {
			t.Errorf("%s: prima %v, očekivano %v", s.ime, got, s.prima)
		}
	}
	// ograda razdoblja i dalje radi uz ogradu zaborava
	SetReadingHistoryPolicy(ReadingHistoryPolicy{Months: 1})
	if KeepVersion(verzijaOcitanja(t, models.ReadingSourceManual, models.ReadingOriginGoCOP, satJavni(2, 7))) {
		t.Error("ručno očitanje starije od razdoblja ograde je primljeno")
	}
	if !KeepVersion(verzijaOcitanja(t, models.ReadingSourceManual, models.ReadingOriginGoCOP, time.Now())) {
		t.Error("svježe ručno očitanje je odbijeno")
	}
}

// Ponovno preuzimanje ili uvoz ne vraća obrisano javno očitanje; ono izvan
// razdoblja upisuje se kao i prije.
func TestOgradaZaboravaUUvozu(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(1, 0), Do: satJavni(3, 0)}); err != nil {
		t.Fatal(err)
	}
	javno := func(kad time.Time) models.Reading {
		cm := 125
		return models.Reading{ID: db.StableID("reading", letvaJavna+"|"+podrijetloJ+":"+kad.Format(time.RFC3339)),
			StationID: letvaJavna, MeasuredAt: kad, LevelCm: &cm, Source: models.ReadingSourceImport, Origin: podrijetloJ}
	}
	n, err := repo.ImportBatch(ctx, []models.Reading{javno(satJavni(2, 6)), javno(satJavni(4, 6))})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("upisano %d očitanja, očekivano samo ono izvan obrisanog razdoblja", n)
	}
	var u int
	if err := repo.db.QueryRow(`SELECT count(*) FROM readings WHERE station_id = ? AND measured_at < ?`,
		letvaJavna, satJavni(3, 0)).Scan(&u); err != nil {
		t.Fatal(err)
	}
	if u != 1 { // samo ručno očitanje 2. 3.
		t.Errorf("u obrisanom razdoblju je %d očitanja, očekivano samo ručno", u)
	}
}

// Bez tablice čitanje razdoblja javlja grešku i ne mijenja ogradu; prazna
// tablica isključuje ogradu.
func TestUcitajZaboravljeno(t *testing.T) {
	repo, _ := bazaSJavnim(t)
	ctx := context.Background()
	if err := UcitajZaboravljeno(ctx, repo.db); err != nil || zaboravljenaJavna.Load() != nil {
		t.Fatalf("prazna tablica: %v, ograda %v", err, zaboravljenaJavna.Load())
	}
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(1, 0), Do: satJavni(3, 0)}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.db.Exec(`INSERT INTO zaboravljena_javna VALUES ('x', 'y', 'nije vrijeme', 'ni ovo')`); err != nil {
		t.Fatal(err)
	}
	if err := UcitajZaboravljeno(ctx, repo.db); err == nil {
		t.Error("nečitljivo razdoblje prošlo je bez greške")
	}
	if _, err := repo.db.Exec(`DROP TABLE zaboravljena_javna`); err != nil {
		t.Fatal(err)
	}
	if err := UcitajZaboravljeno(ctx, repo.db); err == nil {
		t.Error("bez tablice čitanje je prošlo bez greške")
	}
	if !uZaboravu(letvaJavna, podrijetloJ, models.ReadingSourceImport, satJavni(2, 0)) {
		t.Error("neuspjelo čitanje maknulo je ogradu")
	}
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(5, 0), Do: satJavni(6, 0)}); err == nil {
		t.Error("upis bez tablice prošao je bez greške")
	}
}

// Javno očitanje obrisano jer ga drži arhiva vraća se kad stigne verzija s
// tragom čovjeka (bilješka, tvrdnja, kakvoća različita od izmjerenog):
// takvo očitanje brisanje ni ne bi obrisalo. Razdoblje zaborava presiječe se
// oko njega, pa prolaze i njegove sljedeće verzije, a popis za taj sat
// pokaže jedno očitanje, ono s bilješkom. Verzija bez traga i spomenik i
// dalje se ne primaju.
func TestOgradaZaboravaPropustaTragCovjeka(t *testing.T) {
	ctx := context.Background()
	repo, _ := bazaSJavnim(t)
	staro := javnoUBazi(satJavni(1, 6), 120, "")
	if _, err := repo.ImportBatch(ctx, []models.Reading{staro}); err != nil {
		t.Fatal(err)
	}
	if iz, err := repo.ZaboraviJavna(ctx, satJavni(4, 0)); err != nil || iz.Obrisano != 1 {
		t.Fatalf("brisanje: %+v, %v", iz, err)
	}
	var kanal string
	if err := repo.db.QueryRow(`SELECT channel FROM record_versions WHERE entity_id = ?`, staro.ID).Scan(&kanal); err != nil {
		t.Fatal(err)
	}
	verzija := func(rd models.Reading, spomenik bool) ledger.Version {
		t.Helper()
		payload, err := json.Marshal(rd)
		if err != nil {
			t.Fatal(err)
		}
		return ledger.Version{VersionID: uuid.Must(uuid.NewV7()).String(), NodeID: "drugo", Channel: kanal,
			Entity: EntityReadings, EntityID: rd.ID.String(), Payload: payload, Archived: spomenik,
			CreatedAt: time.Now()}
	}
	bez := verzija(staro, false)
	if KeepVersion(bez) {
		t.Error("verzija bez traga čovjeka primljena je u obrisano razdoblje")
	}
	sBiljeskom := staro
	sBiljeskom.Note = "mjerni uređaj u kvaru"
	if KeepVersion(verzija(sBiljeskom, true)) {
		t.Error("spomenik očitanja s bilješkom primljen je u obrisano razdoblje")
	}
	nepouzdano := staro
	nepouzdano.Quality = models.QualityUncertain
	for _, rd := range []models.Reading{sBiljeskom, nepouzdano} {
		if !KeepReadingVersion(verzija(rd, false).Payload) {
			t.Errorf("verzija s tragom čovjeka (%q, %q) nije primljena", rd.Note, rd.Quality)
		}
	}
	primljena := []ledger.Version{verzija(sBiljeskom, false)}
	if _, err := repo.rec.Apply(ctx, primljena); err != nil {
		t.Fatal(err)
	}
	if err := ApplyVersions(ctx, repo.db, repo.rec, primljena); err != nil {
		t.Fatal(err)
	}
	sva, err := repo.List(ctx, ReadingFilter{StationID: letvaJavna, To: satJavni(1, 23)})
	if err != nil {
		t.Fatal(err)
	}
	if len(sva) != 1 || sva[0].Note != sBiljeskom.Note {
		t.Errorf("1. 3. na popisu: %+v, očekivano jedno očitanje s bilješkom", sva)
	}
	if !KeepVersion(bez) {
		t.Error("nakon povratka očitanja njegova verzija bez bilješke se ne prima")
	}
	razdoblja, err := repo.Zaboravljeno(ctx, []string{letvaJavna}, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, z := range razdoblja {
		if !satJavni(1, 6).Before(z.Od) && satJavni(1, 6).Before(z.Do) {
			t.Errorf("razdoblje %s – %s još pokriva vraćeno očitanje", z.Od, z.Do)
		}
	}
	if len(razdoblja) != 1 || !razdoblja[0].Od.Equal(satJavni(1, 6).Add(time.Second)) {
		t.Errorf("razdoblja nakon povratka: %+v", razdoblja)
	}
}

// Sekunda se izreže samo iz razdoblja koje je sadrži; razdoblje od jedne
// sekunde nestane, a u memoriji s njim i letva.
func TestIzreziIzZaborava(t *testing.T) {
	z := func(od, do time.Time) ZaboravljenoRazdoblje {
		return ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ, Od: od, Do: do}
	}
	kad := satJavni(2, 6)
	got := izrezi([]ZaboravljenoRazdoblje{
		z(satJavni(1, 0), satJavni(2, 0)),
		z(kad, satJavni(3, 0)),
		z(satJavni(1, 0), kad.Add(time.Second)),
	}, kad)
	want := []ZaboravljenoRazdoblje{
		z(satJavni(1, 0), satJavni(2, 0)),
		z(kad.Add(time.Second), satJavni(3, 0)),
		z(satJavni(1, 0), kad),
	}
	if len(got) != len(want) {
		t.Fatalf("izrezano: %+v", got)
	}
	for i := range want {
		if !got[i].Od.Equal(want[i].Od) || !got[i].Do.Equal(want[i].Do) {
			t.Errorf("%d: %s – %s, očekivano %s – %s", i, got[i].Od, got[i].Do, want[i].Od, want[i].Do)
		}
	}

	zaboravljenaJavna.Store(nil)
	t.Cleanup(func() { zaboravljenaJavna.Store(nil) })
	izreziUMemoriji(letvaJavna, podrijetloJ, kad) // bez ograde ništa
	zaboravljenaJavna.Store(&zaborav{kljucZaborava(letvaJavna, podrijetloJ): {z(kad, kad.Add(time.Second))}})
	izreziUMemoriji(letvaJavna, podrijetloJ, kad)
	if zaboravljenaJavna.Load() != nil {
		t.Errorf("ograda nakon izrezivanja jedine sekunde: %+v", *zaboravljenaJavna.Load())
	}
}

// Kad se razdoblje ne da presjeći, očitanje ne ide na površinu i čeka
// sljedeću primjenu.
func TestPresijeciZaboravGreske(t *testing.T) {
	ctx := context.Background()
	repo, _ := bazaSJavnim(t)
	staro := javnoUBazi(satJavni(1, 6), 120, "")
	if _, err := repo.ImportBatch(ctx, []models.Reading{staro}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ZaboraviJavna(ctx, satJavni(4, 0)); err != nil {
		t.Fatal(err)
	}
	staro.Note = "mjerni uređaj u kvaru"
	payload, err := json.Marshal(staro)
	if err != nil {
		t.Fatal(err)
	}
	var kanal string
	if err := repo.db.QueryRow(`SELECT channel FROM record_versions WHERE entity_id = ?`, staro.ID).Scan(&kanal); err != nil {
		t.Fatal(err)
	}
	primljena := []ledger.Version{{VersionID: uuid.Must(uuid.NewV7()).String(), NodeID: "drugo", Channel: kanal,
		Entity: EntityReadings, EntityID: staro.ID.String(), Payload: payload, CreatedAt: time.Now()}}
	if _, err := repo.rec.Apply(ctx, primljena); err != nil {
		t.Fatal(err)
	}
	naPovrsini := func() bool {
		var n int
		if err := repo.db.QueryRow(`SELECT count(*) FROM readings WHERE id = ?`, staro.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	for _, kvar := range []string{
		`CREATE TRIGGER ne_upisuj BEFORE INSERT ON zaboravljena_javna BEGIN SELECT RAISE(ABORT, 'zauzeto'); END`,
		`DROP TABLE zaboravljena_javna`,
	} {
		if _, err := repo.db.Exec(kvar); err != nil {
			t.Fatal(err)
		}
		if err := ApplyVersions(ctx, repo.db, repo.rec, primljena); err == nil || naPovrsini() {
			t.Errorf("%s: %v, na površini %v", kvar, err, naPovrsini())
		}
	}
}

// Kad na drugom računalu osoba bez bilješke promijeni vodostaj preuzetog
// očitanja koje je ovo računalo već zaboravilo u arhivu, razmjenom stigne
// trag u odbacena_ocitanja s upisanim brojem; pri čitanju iz arhive vidi se
// taj upisani vodostaj, sat bez izmjene ostaje iz arhive, a nakon vraćanja
// traga (vraceno = 1) ponovno se vidi broj iz arhive.
func TestRukomIspravljenStariVodostajVidiSeIzTraga(t *testing.T) {
	ctx := context.Background()
	repo, _ := bazaSJavnim(t)
	if err := repo.ZapamtiZaboravljeno(ctx, ZaboravljenoRazdoblje{StationID: letvaJavna, Origin: podrijetloJ,
		Od: satJavni(1, 0), Do: satJavni(3, 0)}); err != nil {
		t.Fatal(err)
	}

	// Simulacija izmjene bez bilješke stigle razmjenom s drugog računala:
	// verzija očitanja bez traga čovjeka ograda odbija, a trag u odbacena_ocitanja prima.
	idOc := db.StableID("reading", letvaJavna+"|"+podrijetloJ+":"+satJavni(2, 6).Format(time.RFC3339))
	noviCm := 165
	rdV := verzijaOcitanja(t, models.ReadingSourceImport, podrijetloJ, satJavni(2, 6))
	if KeepVersion(rdV) {
		t.Fatal("očitanje bez bilješke u zaboravljenom razdoblju ograda mora odbiti")
	}

	stari := 130.0
	sirovo := 130
	trag := models.OdbacenaVrijednost{
		Letva:      models.Reading{StationID: letvaJavna}.GaugeKey(),
		Kad:        satJavni(2, 6),
		Polje:      models.PoljeIspravakVodostaja,
		Opis:       "130 cm → 165 cm",
		Izvor:      podrijetloJ,
		Vrijednost: &stari,
		Ocitanje:   idOc.String(),
		SirovoCm:   &sirovo,
		Upisano:    &models.UpisaniVodostaj{Cm: &noviCm},
	}
	trag.ID = idOdbacene(trag)
	trag.Zabiljezeno = satJavni(4, 0)
	payload, err := json.Marshal(trag)
	if err != nil {
		t.Fatal(err)
	}
	primljeni := []ledger.Version{{
		VersionID: uuid.Must(uuid.NewV7()).String(),
		NodeID:    "drugo",
		Channel:   "station:" + letvaJavna + ":2026-03",
		Entity:    EntityOdbacena,
		EntityID:  trag.ID,
		Payload:   payload,
		CreatedAt: satJavni(4, 0),
	}}
	if !KeepVersion(primljeni[0]) {
		t.Fatal("trag u odbacena_ocitanja mora proći ogradu")
	}
	if _, err := repo.rec.Apply(ctx, primljeni); err != nil {
		t.Fatal(err)
	}
	if err := ApplyVersions(ctx, repo.db, repo.rec, primljeni); err != nil {
		t.Fatal(err)
	}

	sva, err := repo.JavnaIzArhive(ctx, letvaJavna, satJavni(1, 0), satJavni(3, 0))
	if err != nil {
		t.Fatal(err)
	}
	poSatu := map[int64]models.Reading{}
	for _, rd := range sva {
		poSatu[rd.MeasuredAt.Unix()] = rd
	}
	// Sat 2. 3. u 6 h mora nositi ručno upisani broj 165 bez sirove vrijednosti uređaja.
	izm := poSatu[satJavni(2, 6).Unix()]
	if izm.LevelCm == nil || *izm.LevelCm != 165 || izm.SirovoCm != nil {
		t.Errorf("ispravljeni sat: level=%v sirovo=%v; želim 165 i nil", izm.LevelCm, izm.SirovoCm)
	}
	// Sat 1. 3. u 6 h (bez traga izmjene) ostaje nepromijenjen iz arhive (120).
	neizm := poSatu[satJavni(1, 6).Unix()]
	if neizm.LevelCm == nil || *neizm.LevelCm != 120 {
		t.Errorf("neizmijenjeni sat: level=%v; želim 120", neizm.LevelCm)
	}

	// Kad se trag označi vraćenim (vraceno = 1), ponovno vrijedi vrijednost iz arhive (130).
	if _, err := repo.db.Exec(`UPDATE odbacena_ocitanja SET vraceno = 1 WHERE id = ?`, trag.ID); err != nil {
		t.Fatal(err)
	}
	sva, err = repo.JavnaIzArhive(ctx, letvaJavna, satJavni(1, 0), satJavni(3, 0))
	if err != nil {
		t.Fatal(err)
	}
	for _, rd := range sva {
		if rd.MeasuredAt.Equal(satJavni(2, 6)) && (rd.LevelCm == nil || *rd.LevelCm != 130) {
			t.Errorf("nakon vraćanja traga: level=%v; želim 130", rd.LevelCm)
		}
	}

	// Greška čitanja (nečitljiv redak i nestala tablica) ne smije se prešutjeti.
	if _, err := repo.db.Exec(`UPDATE odbacena_ocitanja SET vraceno = 0, kad = '2026-03-02 nije vrijeme' WHERE id = ?`, trag.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.upisaniVodostaji(ctx, letvaJavna, podrijetloJ, satJavni(1, 0), satJavni(3, 0)); err == nil {
		t.Error("očekivana greška za nečitljiv datum u odbacena_ocitanja")
	}
	if _, err := repo.db.Exec(`DROP TABLE odbacena_ocitanja`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.JavnaIzArhive(ctx, letvaJavna, satJavni(1, 0), satJavni(3, 0)); err == nil {
		t.Error("očekivana greška kad se odbacena_ocitanja ne da pročitati")
	}
}
