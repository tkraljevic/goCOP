package web

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// brojiSito broji koliko je puta krajnost pitala sito.
type brojiSito struct {
	s      SitoOcitanja
	pitano int
}

func (b *brojiSito) Prosij(ctx context.Context, letva string, od, do time.Time) (prognoza.Prosijano, error) {
	b.pitano++
	return b.s.Prosij(ctx, letva, od, do)
}

// Srednjoj je mjerni uređaj 12 sati javljao 1400 cm umjesto 120, a jednom
// vrijednost ispod općeg raspona. Najviši i najniži iz očitanja to ne
// uzimaju, kao ni prognoza, i kažu koliko je očitanja izostavljeno. Svi
// kandidati iz istih dana prolaze kroz sito jednim pitanjem. Brojevi su
// izmišljeni.
func TestKrajnostiBezKvaraMjerila(t *testing.T) {
	r := novaRijekaSKvarom(t)
	kraj := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	od := kraj.Add(-47 * time.Hour)
	r.satno("srednja", od, kraj, uKvaru(kraj.Add(-14*time.Hour), kraj.Add(-3*time.Hour)))
	r.satno("gornja", od, kraj, mirno(60))
	r.upisi("srednja", kraj.Add(-30*time.Minute), models.VodostajNajmanjeCm-1, models.ReadingSourceImport)
	ctx := context.Background()
	id := r.postaje["srednja"].ID.String()

	rs := r.h.readings
	if k, n, _, _, err := rs.KrajnostiBezKvara(ctx, id); err != nil || n != 1 || len(k) != 2 || k[0].LevelCm != 1400 {
		t.Fatalf("bez sita: %+v, izostavljeno %d", k, n)
	}

	b := &brojiSito{s: r.sito}
	rs.SetSitoKrajnosti(sitoKrajnosti(func() SitoOcitanja { return b }))
	k, n, _, najmanje, err := rs.KrajnostiBezKvara(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(k) != 2 || k[0].Kind != models.ExtremeMax || k[0].LevelCm != 120 || k[1].LevelCm != 120 {
		t.Errorf("sa sitom: %+v", k)
	}
	if n != 13 || najmanje {
		t.Errorf("izostavljeno %d, želim 13 (12 sati kvara i jedno izvan raspona)", n)
	}
	if b.pitano > 2 {
		t.Errorf("sito pitano %d puta za kandidate iz istih dana", b.pitano)
	}
	// Rečenica o izostavljenima stoji samo kad krajnosti iz očitanja stoje
	// na kartici; uz krajnosti iz arhive ne mijenja ništa.
	sh := &StationsHandler{readingService: rs}
	if _, izost := sh.krajnostiLetve(ctx, r.postaje["srednja"], nil); izost == "" {
		t.Error("bez arhive kartica ne kaže koliko je izostavljeno")
	}
	arhiva := []models.SazetakVelicine{{Velicina: "vodostaj", Max: 2000, MaxNa: "1965-06-20", Min: -500, MinNa: "2003-08-30"}}
	if k, izost := sh.krajnostiLetve(ctx, r.postaje["srednja"], arhiva); izost != "" || len(k) != 2 {
		t.Errorf("uz krajnosti iz arhive: %+v, %q", k, izost)
	}
	if k, n, _, _, err := rs.KrajnostiBezKvara(ctx, r.postaje["gornja"].ID.String()); err != nil || len(k) != 2 || k[0].LevelCm != 60 || n != 0 {
		t.Errorf("mirna letva: %+v, izostavljeno %d", k, n)
	}
	// Kartice Prognoze traže krajnosti za sve letve odjednom, pa ne pitaju
	// sito: izostavljaju vrijednost izvan općeg raspona i vrijednosti pod
	// ručnom oznakom kvara (TestKarticaBezOznacenogKvara). Ovdje oznake nema,
	// pa kvar koji je samo prepoznat ostaje.
	if k, err := rs.Krajnosti(ctx, id); err != nil || len(k) != 2 || k[0].LevelCm != 1400 || k[1].LevelCm != 120 {
		t.Errorf("bez sita za kartice: %+v, %v", k, err)
	}

	// Ručno upisano očitanje sito ne dira.
	r.upisi("srednja", kraj.Add(-20*time.Minute), 1500, models.ReadingSourceManual)
	if k, _, _, _, err := rs.KrajnostiBezKvara(ctx, id); err != nil || len(k) == 0 || k[0].LevelCm != 1500 {
		t.Errorf("ručno upisano: %+v", k)
	}
}

// Bez sita (čvor bez provjere kvara) provjera krajnosti ne izbacuje ništa.
func TestSitoKrajnostiBezSita(t *testing.T) {
	var f service.SitoKrajnosti = sitoKrajnosti(func() SitoOcitanja { return nil })
	if iz, err := f(context.Background(), "letva")(time.Now()); iz != service.KrajnostMjerenje || err != nil {
		t.Errorf("bez sita izbačeno %v, greška %v", iz, err)
	}
}

// Kad se sito ne da pročitati, ne zna se je li kandidat kvar: stranica
// letve tada ne pokazuje krajnosti, ni uz zdravu letvu, nego rečenicu da se
// ne daju provjeriti, a ne broj izostavljenih. Očitanje iz kvara (1400 cm)
// ne stoji kao najviši vodostaj, a sito se nakon prve greške više ne pita.
func TestSitoKrajnostiKadSeSitoNeDaProcitati(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	kraj := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	r.satno("srednja", kraj.Add(-47*time.Hour), kraj, uKvaru(kraj.Add(-14*time.Hour), kraj.Add(-3*time.Hour)))
	r.satno("gornja", kraj.Add(-47*time.Hour), kraj, mirno(60))
	rs := r.h.readings
	b := &brojiSito{s: pokvarenoSito{}}
	rs.SetSitoKrajnosti(sitoKrajnosti(func() SitoOcitanja { return b }))
	sh := &StationsHandler{readingService: rs}
	arhiva := []models.SazetakVelicine{{Velicina: "vodostaj", Max: 2000, MaxNa: "1965-06-20", Min: -500, MinNa: "2003-08-30"}}
	for _, letva := range []string{"srednja", "gornja"} {
		b.pitano = 0
		k, _, _, _, err := rs.KrajnostiBezKvara(ctx, r.postaje[letva].ID.String())
		if k != nil || err == nil || b.pitano != 1 {
			t.Errorf("%s: krajnosti %+v, greška %v, sito pitano %d puta", letva, k, err, b.pitano)
		}
		for _, sazetak := range [][]models.SazetakVelicine{nil, arhiva} {
			if k, izost := sh.krajnostiLetve(ctx, r.postaje[letva], sazetak); k != nil || izost != KrajnostiNeProvjerene {
				t.Errorf("%s, arhiva %v: kartica %+v, %q", letva, sazetak != nil, k, izost)
			}
		}
	}
}

// arhivaSrednje složi arhivu s javnim satnim vodostajem Srednje (izvor
// „hv-uzivo”) od od do do; cm daje vrijednost sata, a sat s -1 izostaje.
func arhivaSrednje(t *testing.T, od, do time.Time, cm func(time.Time) int) *repository.ArhivaRepository {
	t.Helper()
	put := filepath.Join(t.TempDir(), "vodostaji.db")
	a, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.Exec(`CREATE TABLE nizovi (id INTEGER PRIMARY KEY, zona TEXT NOT NULL DEFAULT '', sliv TEXT NOT NULL DEFAULT 'primjerica',
			letva TEXT NOT NULL, izvor TEXT NOT NULL, velicina TEXT NOT NULL, vrsta TEXT NOT NULL,
			po_danu INTEGER NOT NULL DEFAULT 0, od TEXT NOT NULL DEFAULT '', do_ TEXT NOT NULL DEFAULT '',
			zapisa INTEGER NOT NULL DEFAULT 0, otisak TEXT NOT NULL DEFAULT '');
		CREATE TABLE ocitanja (niz INTEGER NOT NULL, vrijeme INTEGER NOT NULL,
			vrijednost REAL, PRIMARY KEY (niz, vrijeme)) WITHOUT ROWID;
		INSERT INTO nizovi (id, letva, izvor, velicina, vrsta) VALUES (1, 'srednja', 'hv-uzivo', 'vodostaj', 'satni');`); err != nil {
		t.Fatal(err)
	}
	for kad := od; !kad.After(do); kad = kad.Add(time.Hour) {
		if v := cm(kad); v >= 0 {
			if _, err := a.Exec(`INSERT INTO ocitanja VALUES (1, ?, ?)`, kad.Unix(), v); err != nil {
				t.Fatal(err)
			}
		}
	}
	arh, err := repository.OpenArhiva(put)
	if err != nil || arh == nil {
		t.Fatalf("arhiva: %v", err)
	}
	t.Cleanup(func() { arh.Close() })
	return arh
}

// Baza je zaboravila javna očitanja Srednje od 1. do 4. 3., a drži ih
// arhiva. U njima je mjerni uređaj nakon šest sati ispada 12 sati javljao
// 1400 cm umjesto 120, a 5. 3. dizao se do 300 cm pod ručnom oznakom kvara.
// Gornja je cijelo vrijeme mirovala, i ona je u bazi. Krajnosti iz arhive prolaze isto sito kao one iz baze, pa je najviši 120.
// Brojevi su izmišljeni.
func TestKrajnostiIzArhiveKrozSito(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	id := r.postaje["srednja"].ID.String()
	od, do := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 6, 0, 0, 0, 0, time.UTC)
	ispad := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	oznaka := time.Date(2026, 3, 5, 6, 0, 0, 0, time.UTC)
	arh := arhivaSrednje(t, od, do, func(kad time.Time) int {
		switch {
		case !kad.Before(ispad) && kad.Before(ispad.Add(6*time.Hour)):
			return -1
		case !kad.Before(ispad.Add(6*time.Hour)) && kad.Before(ispad.Add(18*time.Hour)):
			return 1400
		case !kad.Before(oznaka) && kad.Before(oznaka.Add(9*time.Hour)):
			return 120 + 20*(int(kad.Sub(oznaka)/time.Hour)+1)
		}
		return 120
	})
	r.satno("gornja", od, do, mirno(60))
	r.ocitanja.PostaviJavnaIzArhive(func() *repository.ArhivaRepository { return arh }, map[string]string{"hv-javno": "hv-uzivo"})
	if err := r.ocitanja.ZapamtiZaboravljeno(ctx, repository.ZaboravljenoRazdoblje{StationID: id,
		Origin: "hv-javno", Od: od, Do: do}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', 'srednja', ?, ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, oznaka, oznaka.Add(10*time.Hour), oznaka, oznaka); err != nil {
		t.Fatal(err)
	}
	rs := r.h.readings
	if k, _, _, _, err := rs.KrajnostiBezKvara(ctx, id); err != nil || len(k) == 0 || k[0].LevelCm != 1400 {
		t.Fatalf("bez sita: %+v, %v, proba ne pokazuje kvar iz arhive", k, err)
	}
	// kartica Prognoze bez oznaka traži jednog kandidata; zapamćeno iz
	// arhive ipak mora dati situ sve
	if k, err := rs.Krajnosti(ctx, id); err != nil || len(k) == 0 || k[0].LevelCm != 1400 {
		t.Fatalf("kartica: %+v, %v", k, err)
	}
	rs.SetSitoKrajnosti(sitoKrajnosti(func() SitoOcitanja { return r.sito }))
	rs.SetSitoArhive(sitoKrajnostiArhive(func() SitoOcitanja { return r.sito }))
	k, n, _, _, err := rs.KrajnostiBezKvara(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(k) != 2 || k[0].Kind != models.ExtremeMax || k[0].LevelCm != 120 || k[1].LevelCm != 120 {
		t.Errorf("sa sitom: %+v", k)
	}
	if n < 21 {
		t.Errorf("izostavljeno %d, želim bar 12 sati kvara i 9 pod oznakom", n)
	}
	// Ručna oznaka na satu zapamćene krajnosti djeluje odmah: zapamćeni su
	// samo vodostaji iz arhive, a sito se pita svaki put.
	if len(k) == 0 || k[0].OnDate != "2026-03-01" {
		t.Fatalf("najviši prije oznake: %+v", k)
	}
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
		VALUES ('o2', 'srednja', ?, ?, 'mulj', 'Ana Anić', ?, ?)`, od, ispad, ispad, ispad); err != nil {
		t.Fatal(err)
	}
	if k, n2, _, _, err := rs.KrajnostiBezKvara(ctx, id); err != nil || len(k) != 2 || k[0].LevelCm != 120 || k[0].OnDate != "2026-03-02" || n2 < n+24 {
		t.Errorf("nakon oznake 1. 3.: %+v, izostavljeno %d", k, n2)
	}
}

// Bez sita koje prosijava zadana očitanja sito arhive ne izbacuje ništa.
// Kad se očitanja iz arhive ne daju pročitati, javlja grešku, kao sito baze,
// i drugi put arhivu više ne pita.
func TestSitoKrajnostiArhiveBezSita(t *testing.T) {
	citaj := func(od, do time.Time) ([]models.Reading, error) { return nil, nil }
	if iz, err := sitoKrajnostiArhive(func() SitoOcitanja { return nil })(context.Background(), "letva", citaj)(time.Now()); iz != service.KrajnostMjerenje || err != nil {
		t.Errorf("bez sita: izbačeno %v, %v", iz, err)
	}
	r := novaRijekaSKvarom(t)
	citano := 0
	nece := errors.New("arhiva se ne da pročitati")
	pokvareno := func(od, do time.Time) ([]models.Reading, error) { citano++; return nil, nece }
	f := sitoKrajnostiArhive(func() SitoOcitanja { return r.sito })(context.Background(), "srednja", pokvareno)
	for range 2 {
		if iz, err := f(time.Now()); iz != service.KrajnostMjerenje || !errors.Is(err, nece) {
			t.Errorf("uz pokvarenu arhivu: izbačeno %v, %v", iz, err)
		}
	}
	if citano != 1 {
		t.Errorf("pokvarena arhiva čitana %d puta, želim jednom", citano)
	}
}

// Pod ručnom oznakom kvara Srednja je u arhivi 70 sati javljala sve više
// vodostaje, više od 50 kandidata koliko se iz arhive čita prvi put. Najviši
// je 150 cm prije oznake: do njega se stiže tek kad se iz arhive pročita
// više od prvih 50. Brojevi su izmišljeni.
func TestKrajnostiIzArhiveViseOd50Izbacenih(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	id := r.postaje["srednja"].ID.String()
	od, do := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 6, 0, 0, 0, 0, time.UTC)
	oznaka := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	vrh := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	arh := arhivaSrednje(t, od, do, func(kad time.Time) int {
		switch {
		case !kad.Before(oznaka) && kad.Before(oznaka.Add(70*time.Hour)):
			return 200 + int(kad.Sub(oznaka)/time.Hour)
		case kad.Equal(vrh):
			return 150
		}
		return 120
	})
	r.satno("gornja", od, do, mirno(60))
	r.ocitanja.PostaviJavnaIzArhive(func() *repository.ArhivaRepository { return arh }, map[string]string{"hv-javno": "hv-uzivo"})
	if err := r.ocitanja.ZapamtiZaboravljeno(ctx, repository.ZaboravljenoRazdoblje{StationID: id,
		Origin: "hv-javno", Od: od, Do: do}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', 'srednja', ?, ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, oznaka, oznaka.Add(71*time.Hour), oznaka, oznaka); err != nil {
		t.Fatal(err)
	}
	rs := r.h.readings
	rs.SetSitoKrajnosti(sitoKrajnosti(func() SitoOcitanja { return r.sito }))
	rs.SetSitoArhive(sitoKrajnostiArhive(func() SitoOcitanja { return r.sito }))
	k, n, _, _, err := rs.KrajnostiBezKvara(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(k) == 0 || k[0].Kind != models.ExtremeMax || k[0].LevelCm != 150 || k[0].OnDate != "2026-03-01" {
		t.Errorf("najviši: %+v", k)
	}
	if n < 70 {
		t.Errorf("izostavljeno %d, želim bar 70 sati pod oznakom", n)
	}
}

// Kandidat iz arhive u satu koji je sito vodilo kao ručni nema suda: sito
// arhive ga ne pušta kao krajnost i ne broji ga kao kvar. Sat prije njega je
// mjerenje. Brojevi su izmišljeni.
func TestSitoKrajnostiArhiveBezSudaURucnomSatu(t *testing.T) {
	r := novaRijekaSKvarom(t)
	kraj := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	r.satno("gornja", kraj.Add(-47*time.Hour), kraj, mirno(60))
	cm := func(v int) *int { return &v }
	var rs []models.Reading
	for kad := kraj.Add(-47 * time.Hour); kad.Before(kraj); kad = kad.Add(time.Hour) {
		rs = append(rs, models.Reading{MeasuredAt: kad, LevelCm: cm(120), Source: models.ReadingSourceImport})
	}
	rs = append(rs,
		models.Reading{MeasuredAt: kraj, LevelCm: cm(125), Source: models.ReadingSourceManual,
			Quality: models.PouzdaneKvalitete[0], VrstaBiljeske: models.PouzdaneVrsteRucnog[0]},
		models.Reading{MeasuredAt: kraj, LevelCm: cm(126), Source: models.ReadingSourceImport})
	citaj := func(od, do time.Time) ([]models.Reading, error) { return rs, nil }
	f := sitoKrajnostiArhive(func() SitoOcitanja { return r.sito })(context.Background(), "srednja", citaj)
	if sud, err := f(kraj); sud != service.KrajnostBezSuda || err != nil {
		t.Errorf("uređaj iz ručnog sata: sud %v, %v", sud, err)
	}
	if sud, err := f(kraj.Add(-5 * time.Hour)); sud != service.KrajnostMjerenje || err != nil {
		t.Errorf("sat bez ručnog: sud %v, %v", sud, err)
	}
}
