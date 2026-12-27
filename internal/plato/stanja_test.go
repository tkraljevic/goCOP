package plato

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
)

// skupljenaStanja su stanja koja Stanja javi, po šifri.
func skupljenaStanja(ctx context.Context, p *Procjenitelj, sifre ...string) (map[string]*Kvar, error) {
	var mu sync.Mutex
	out := map[string]*Kvar{}
	err := p.Stanja(ctx, sifre, func(s string, k *Kvar) {
		mu.Lock()
		defer mu.Unlock()
		out[s] = k
	})
	return out, err
}

// stanjeBezSkupa računa stanje letve bez skupnog čitanja: očitanja letve i
// svakog susjeda zasebnim upitom (Ocitanja, Kvarovi), a nenaučenoj letvi
// samo ručna oznaka.
func stanjeBezSkupa(t *testing.T, p *Procjenitelj, sifra string, naucena bool) *Kvar {
	t.Helper()
	ctx, sada := context.Background(), p.sada()
	tocke, err := p.Ocitanja(ctx, sifra, sada.Add(-ProzorStanja), sada)
	if err != nil {
		t.Fatal(err)
	}
	if naucena {
		kvarovi, err := p.Kvarovi(ctx, sifra, tocke)
		if err != nil {
			t.Fatal(err)
		}
		return kvarKojiTraje(kvarovi)
	}
	oznake, err := p.oznake(ctx, sifra)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(oznake, Oznaka.Otvorena) {
		return nil
	}
	return kvarKojiTraje(sOznakama(nil, oznake, tocke, sada))
}

// Stanja javlja isto stanje kao čitanje letvu po letvu (stanjeBezSkupa) za
// sve vrste slučajeva: bez kvara, s kvarom uz susjeda, s otvorenom i sa
// zatvorenom ručnom oznakom, izuzeta letva, nenaučena letva (sa i bez
// oznake), letva sa susjedima te kvar dulji od prozora ProzorStanja.
func TestStanjaJednakoKaoStanjePoLetvama(t *testing.T) {
	ctx := context.Background()
	put := filepath.Join(t.TempDir(), "usporedba.db")
	if err := db.UpisiPredlozak(put); err != nil {
		t.Fatal(err)
	}
	baza, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })

	type defLetve struct {
		id, sifra, ime, voda, km string
	}
	letve := []defLetve{
		{"l1", "bez-kvara", "Probna Mirna", "rijeka-a", "rkm 10,0"},
		{"l2", "sa-susjedom", "Probna Zaglavljena", "rijeka-b", "rkm 100,0"},
		{"l3", "susjed-b", "Probni Susjed", "rijeka-b", "rkm 120,0"},
		{"l4", "otvorena-oznaka", "Probna Otvorena", "rijeka-c", "rkm 10,0"},
		{"l5", "zatvorena-oznaka", "Probna Zatvorena", "rijeka-d", "rkm 100,0"},
		{"l6", "zatvorena-susjed", "Probni Susjed D", "rijeka-d", "rkm 120,0"},
		{"l7", "ustava-izuzeta", "Ustava Probna", "rijeka-b", "rkm 110,0"},
		{"l8", "nenaucena-cista", "Probna Nenaučena", "rijeka-e", "rkm 10,0"},
		{"l9", "nenaucena-oznacena", "Probna Nenaučena Oz", "rijeka-f", "rkm 10,0"},
		{"l10", "dugi-kvar", "Probna Duga", "rijeka-g", "rkm 100,0"},
		{"l11", "dugi-susjed", "Probni Dugi Susjed", "rijeka-g", "rkm 120,0"},
	}
	for _, l := range letve {
		if _, err := baza.Exec(`INSERT INTO stations (id, code, name, watercourse_code, stationing, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, l.id, l.sifra, l.ime, l.voda, l.km, time.Now(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	satiDugog := int(ProzorStanja/time.Hour) + 48
	krajSata := satiDugog + 3
	pocetakKratkog := krajSata - 23
	sad := sat(krajSata).Add(10 * time.Minute)

	// 1. bez-kvara: uredno promjenjivi vodostaji
	upisi(t, baza, "l1", models.ReadingSourceImport, pocetakKratkog, od(200, 2, 24)...)
	// 2-3. sa-susjedom (zaglavljena) i susjed-b (pomiče se)
	upisi(t, baza, "l2", models.ReadingSourceImport, pocetakKratkog, spoji([]float64{404, 406, 408, 410}, isto(412, 20))...)
	upisi(t, baza, "l3", models.ReadingSourceImport, pocetakKratkog, od(300, 2, 24)...)
	// 4. otvorena-oznaka: otvorena ručna oznaka
	upisi(t, baza, "l4", models.ReadingSourceImport, pocetakKratkog, od(180, 1, 24)...)
	oznaci(t, baza, "oz-otv", "otvorena-oznaka", sat(pocetakKratkog+10), time.Time{})
	// 5-6. zatvorena-oznaka: zatvorena ručna oznaka usred kvara koji nastavlja
	upisi(t, baza, "l5", models.ReadingSourceImport, pocetakKratkog, spoji([]float64{404, 406, 408, 410}, isto(412, 20))...)
	upisi(t, baza, "l6", models.ReadingSourceImport, pocetakKratkog, od(300, 2, 24)...)
	oznaci(t, baza, "oz-zatv", "zatvorena-oznaka", sat(pocetakKratkog+6), sat(pocetakKratkog+12))
	// 7. ustava-izuzeta: zaglavljena, ali izuzeta (ustava)
	upisi(t, baza, "l7", models.ReadingSourceImport, pocetakKratkog, isto(50, 24)...)
	// 8-9. nenaučene (čista i s otvorenom ručnom oznakom)
	upisi(t, baza, "l8", models.ReadingSourceImport, pocetakKratkog, isto(350, 24)...)
	upisi(t, baza, "l9", models.ReadingSourceImport, pocetakKratkog, od(190, 1, 24)...)
	oznaci(t, baza, "oz-nen", "nenaucena-oznacena", sat(pocetakKratkog+12), time.Time{})
	// 10-11. dugi-kvar dulji od ProzorStanja + dugi-susjed unutar arhivskog raspona
	upisi(t, baza, "l10", models.ReadingSourceImport, 0, spoji([]float64{404, 406, 408, 410}, isto(412, satiDugog))...)
	gNiz := make([]float64, satiDugog+4)
	for i := range gNiz {
		k := i % 40
		if k > 20 {
			k = 40 - k
		}
		gNiz[i] = 300 + float64(k)*2
	}
	upisi(t, baza, "l11", models.ReadingSourceImport, 0, gNiz...)

	arhiva := probnaArhiva(t, map[string][]Tocka{
		"bez-kvara":        godisnjiSvakih(2020, 200, 30, 8, 100),
		"sa-susjedom":      godisnjiSvakih(2020, 400, 30, 8, 100),
		"susjed-b":         godisnji(2020, 320, 1, 0),
		"otvorena-oznaka":  godisnjiSvakih(2020, 180, 30, 8, 100),
		"zatvorena-oznaka": godisnjiSvakih(2020, 400, 30, 8, 100),
		"zatvorena-susjed": godisnji(2020, 320, 1, 0),
		"ustava-izuzeta":   godisnjiSvakih(2020, 50, 10, 8, 100),
		"dugi-kvar":        godisnjiSvakih(2020, 400, 30, 8, 100),
		"dugi-susjed":      godisnji(2020, 320, 1, 0),
	})

	skup := Novi(baza, arhiva, nil, nil)
	pojed := Novi(baza, arhiva, nil, nil)
	skup.sada = func() time.Time { return sad }
	pojed.sada = func() time.Time { return sad }

	// Nauči sve osim dviju nenaučenih letava
	naucene := []string{"bez-kvara", "sa-susjedom", "susjed-b", "otvorena-oznaka", "zatvorena-oznaka", "zatvorena-susjed", "ustava-izuzeta", "dugi-kvar", "dugi-susjed"}
	for _, s := range naucene {
		if _, err := skup.Svojstva(ctx, s); err != nil {
			t.Fatal(err)
		}
		if _, err := pojed.Svojstva(ctx, s); err != nil {
			t.Fatal(err)
		}
	}

	var sveSifre []string
	for _, l := range letve {
		sveSifre = append(sveSifre, l.sifra)
	}
	got, err := skupljenaStanja(ctx, skup, append(append([]string{""}, sveSifre...), "sa-susjedom")...)
	if err != nil {
		t.Fatalf("Stanja: %v", err)
	}
	for _, s := range sveSifre {
		want := stanjeBezSkupa(t, pojed, s, slices.Contains(naucene, s))
		if !reflect.DeepEqual(got[s], want) {
			t.Errorf("%s: skupno %+v, letva po letva %+v", s, got[s], want)
		}
		if jedno, err := pojed.Stanje(ctx, s); err != nil || !reflect.DeepEqual(jedno, want) {
			t.Errorf("%s: Stanje %+v (%v), letva po letva %+v", s, jedno, err, want)
		}
	}

	// Provjera očekivanih ishoda po vrstama slučajeva
	if got["bez-kvara"] != nil || got["susjed-b"] != nil || got["ustava-izuzeta"] != nil || got["nenaucena-cista"] != nil {
		t.Errorf("letve bez kvara moraju biti nil: bez=%v susjed=%v ustava=%v nenaucena=%v",
			got["bez-kvara"], got["susjed-b"], got["ustava-izuzeta"], got["nenaucena-cista"])
	}
	if got["sa-susjedom"] == nil || got["sa-susjedom"].Susjed == nil {
		t.Errorf("sa-susjedom mora imati kvar sa susjedom: %+v", got["sa-susjedom"])
	}
	if got["otvorena-oznaka"] == nil || got["otvorena-oznaka"].Oznaka == nil {
		t.Errorf("otvorena-oznaka mora vratiti ručnu oznaku: %+v", got["otvorena-oznaka"])
	}
	if got["zatvorena-oznaka"] == nil || got["zatvorena-oznaka"].Oznaka != nil || got["zatvorena-oznaka"].Izvorni.IsZero() {
		t.Errorf("zatvorena-oznaka mora vratiti nastavak kvara iza oznake: %+v", got["zatvorena-oznaka"])
	}
	if got["nenaucena-oznacena"] == nil || got["nenaucena-oznacena"].Oznaka == nil {
		t.Errorf("nenaucena-oznacena mora vratiti otvorenu ručnu oznaku: %+v", got["nenaucena-oznacena"])
	}
	if got["dugi-kvar"] == nil || got["dugi-kvar"].Susjed == nil || !got["dugi-kvar"].Od.Before(sad.Add(-ProzorStanja)) {
		t.Errorf("dugi-kvar mora imati početak prije ProzorStanja i susjeda: %+v", got["dugi-kvar"])
	}

	// Drugi poziv Stanja vraća iz predmemorije iste pokazivače
	gotToplo, err := skupljenaStanja(ctx, skup, naucene...)
	if err != nil || gotToplo["sa-susjedom"] != got["sa-susjedom"] {
		t.Fatalf("toplo Stanja nije uzelo predmemoriju: %+v %v", gotToplo["sa-susjedom"], err)
	}
	// Prazan skup i samo prazne šifre
	if prazan, err := skupljenaStanja(ctx, skup); err != nil || len(prazan) != 0 {
		t.Fatalf("prazan skup: %+v %v", prazan, err)
	}
	if prazan, err := skupljenaStanja(ctx, skup, "", ""); err != nil || len(prazan) != 0 {
		t.Fatalf("prazne šifre: %+v %v", prazan, err)
	}
}

// Greške čitanja i otkazani kontekst u Stanja: zatvorena baza, greška arhive
// (stara očitanja), nedostajuća tablica readings i otkazivanje konteksta.
func TestProcjeniteljStanjaGreskeIOtkaz(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	upisi(t, baza, "d", models.ReadingSourceImport, 0, od(300, 2, 24)...)
	oznaci(t, baza, "oz-1", "ustava-brod", sat(18), time.Time{})
	sad := sat(23).Add(10 * time.Minute)

	// Greška dopune starim očitanjima (p.stara) kroz zajednički ocistiOcitanja
	pStara := Novi(baza, nil, nil, nil)
	pStara.sada = func() time.Time { return sad }
	pStara.PostaviStaraOcitanja(func(context.Context, string, time.Time, time.Time) ([]models.Reading, error) {
		return nil, errors.New("arhiva nedostupna")
	})
	if _, err := pStara.Svojstva(ctx, "donji-brod"); err != nil {
		t.Fatal(err)
	}
	if _, err := skupljenaStanja(ctx, pStara, "ustava-brod"); err == nil {
		t.Error("očekivana greška p.stara za označenu letvu")
	}
	if _, err := skupljenaStanja(ctx, pStara, "donji-brod"); err == nil {
		t.Error("očekivana greška p.stara za naučenu letvu")
	}

	// Greška čitanja susjeda unutar automatski (stara očitanja padaju za susjeda)
	pSusjedErr := Novi(baza, nil, nil, nil)
	pSusjedErr.sada = func() time.Time { return sad }
	if _, err := pSusjedErr.Svojstva(ctx, "donji-brod"); err != nil {
		t.Fatal(err)
	}
	pSusjedErr.PostaviStaraOcitanja(func(_ context.Context, stanicaID string, _, _ time.Time) ([]models.Reading, error) {
		if stanicaID == "g" {
			return nil, errors.New("greška susjeda")
		}
		return nil, nil
	})
	if _, err := skupljenaStanja(ctx, pSusjedErr, "donji-brod"); err == nil {
		t.Error("greška čitanja susjeda mora vratiti grešku u Stanja")
	}

	// Otkazan kontekst ne javlja nijedno stanje
	pOtkaz := Novi(baza, nil, nil, nil)
	pOtkaz.sada = func() time.Time { return sad }
	otkazan, odustani := context.WithCancel(ctx)
	odustani()
	citaj := pOtkaz.citacIzSkupa(map[string][]Tocka{}, sad.Add(-ProzorStanja), sad)
	if _, err := pOtkaz.izracunajStanje(otkazan, letvaStanja{sifra: "donji-brod", naucena: true}, citaj, sad); !errors.Is(err, context.Canceled) {
		t.Errorf("izracunajStanje uz otkazan ctx: %v", err)
	}
	if got, err := skupljenaStanja(otkazan, pOtkaz, "donji-brod"); !errors.Is(err, context.Canceled) || len(got) != 0 {
		t.Errorf("Stanja uz otkazan ctx: %v %v", got, err)
	}

	// Greška baze u oznakeZaSifre
	zatvorena := probnaBaza(t)
	pZatv := Novi(zatvorena, nil, nil, nil)
	pZatv.sada = func() time.Time { return sad }
	if _, err := pZatv.Svojstva(ctx, "donji-brod"); err != nil {
		t.Fatal(err)
	}
	zatvorena.Close()
	if _, err := skupljenaStanja(ctx, pZatv, "donji-brod"); !errors.Is(err, ErrOznake) {
		t.Errorf("zatvorena baza oznakeZaSifre: %v", err)
	}

	// Greška čitanja očitanja nakon uspješnih oznaka (bez tablice readings)
	bezOcitanja := probnaBaza(t)
	pBezOc := Novi(bezOcitanja, nil, nil, nil)
	pBezOc.sada = func() time.Time { return sad }
	if _, err := pBezOc.Svojstva(ctx, "donji-brod"); err != nil {
		t.Fatal(err)
	}
	if _, err := bezOcitanja.Exec(`DROP TABLE readings`); err != nil {
		t.Fatal(err)
	}
	if _, err := skupljenaStanja(ctx, pBezOc, "donji-brod"); err == nil {
		t.Error("nedostajuća tablica readings mora vratiti grešku u Stanja")
	}

	// Nečitljiv redak u readings (greška rows.Scan u Ocitanja i citajOcitanjaSkupa)
	krivoVrijeme := probnaBaza(t)
	if _, err := krivoVrijeme.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, created_at, updated_at)
		VALUES ('r-kriv', 'd', ?, 'nije-broj', 'IMPORT', ?, ?)`, sat(20).UTC(), sad.UTC(), sad.UTC()); err != nil {
		t.Fatal(err)
	}
	pKriv := Novi(krivoVrijeme, nil, nil, nil)
	pKriv.sada = func() time.Time { return sad }
	if _, err := pKriv.Ocitanja(ctx, "donji-brod", sad.Add(-ProzorStanja), sad); err == nil {
		t.Error("nečitljiv redak mora javiti grešku u Ocitanja")
	}
	if _, err := pKriv.citajOcitanjaSkupa(ctx, []string{"donji-brod"}, sad.Add(-ProzorStanja), sad); err == nil {
		t.Error("nečitljiv redak mora javiti grešku u citajOcitanjaSkupa")
	}

	// Greška u sPocetkom unutar automatski na zatvorenoj bazi
	zaglavljene := make([]Tocka, 20)
	for i := range zaglavljene {
		zaglavljene[i] = Tocka{Kad: sat(i), Cm: 412}
	}
	if _, err := pZatv.automatski(ctx, "donji-brod", zaglavljene, func(context.Context, string) (Svojstva, error) {
		return Svojstva{Trajanje: ZadanoTrajanje}, nil
	}, pZatv.Ocitanja); err == nil {
		t.Error("sPocetkom na zatvorenoj bazi mora vratiti grešku")
	}
}

// Letva koja se ne da izračunati ne smeta drugima: greška arhive jedne letve
// i nečitljiv redak u očitanjima ostave bez stanja samo nju i letvu kojoj je
// susjed. Letva kojoj čitanje zapne ne zadržava ostale.
func TestStanjaGreskaJedneLetve(t *testing.T) {
	ctx := context.Background()
	sad := sat(23).Add(10 * time.Minute)
	novi := func(baza *sql.DB) *Procjenitelj {
		p := Novi(baza, nil, nil, nil)
		p.sada = func() time.Time { return sad }
		for _, s := range []string{"donji-brod", "gornji-brod", "ustava-brod"} {
			p.svojstva[s], p.vlastita[s] = Svojstva{Trajanje: ZadanoTrajanje}, Svojstva{Trajanje: ZadanoTrajanje}
		}
		s := p.svojstva["donji-brod"]
		s.Susjedi = []Susjed{{Letva: "gornji-brod"}}
		p.svojstva["donji-brod"] = s
		return p
	}
	provjeri := func(t *testing.T, p *Procjenitelj, dio string) {
		t.Helper()
		got, err := skupljenaStanja(ctx, p, "donji-brod", "gornji-brod", "ustava-brod")
		if err == nil || !strings.Contains(err.Error(), "gornji-brod") {
			t.Errorf("%s: greška ne kaže koja letva: %v", dio, err)
		}
		if _, ima := got["ustava-brod"]; !ima || len(got) != 1 {
			t.Errorf("%s: stanje letve bez greške nije javljeno, ili je javljeno krivo: %v", dio, got)
		}
	}
	baza := probnaBaza(t)
	upisi(t, baza, "d", models.ReadingSourceImport, 0, od(300, 2, 24)...)
	upisi(t, baza, "g", models.ReadingSourceImport, 0, od(300, 2, 24)...)
	p := novi(baza)
	p.PostaviStaraOcitanja(func(_ context.Context, stanicaID string, _, _ time.Time) ([]models.Reading, error) {
		if stanicaID == "g" {
			return nil, errors.New("arhiva te letve se ne čita")
		}
		return nil, nil
	})
	provjeri(t, p, "arhiva")

	if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, created_at, updated_at)
		VALUES ('r-kriv', 'g', ?, 'nije-broj', 'IMPORT', ?, ?)`, sat(20).Add(20*time.Minute).UTC(), sad.UTC(), sad.UTC()); err != nil {
		t.Fatal(err)
	}
	provjeri(t, novi(baza), "nečitljiv redak")

	// nečitljiva ručna oznaka jedne letve
	losaOznaka := probnaBaza(t)
	upisi(t, losaOznaka, "d", models.ReadingSourceImport, 0, od(300, 2, 24)...)
	if _, err := losaOznaka.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id, created_at, updated_at)
		VALUES ('kriv', 'gornji-brod', 'nije vrijeme', '', '', '', '', '', 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	got, err := skupljenaStanja(ctx, novi(losaOznaka), "donji-brod", "gornji-brod", "ustava-brod")
	if !errors.Is(err, ErrOznake) || !strings.Contains(err.Error(), "gornji-brod") {
		t.Errorf("nečitljiva oznaka: %v", err)
	}
	if _, ima := got["gornji-brod"]; ima || len(got) != 2 {
		t.Errorf("nečitljiva oznaka jedne letve: javljeno %v", got)
	}
	if got, err := skupljenaStanja(ctx, novi(losaOznaka), "gornji-brod"); !errors.Is(err, ErrOznake) || len(got) != 0 {
		t.Errorf("samo letva s nečitljivom oznakom: %v %v", got, err)
	}

	// čitanje jedne letve zapne: ostale se jave prije nego što ono završi
	zapelo := novi(probnaBaza(t))
	pusti := make(chan struct{})
	zapelo.PostaviStaraOcitanja(func(_ context.Context, stanicaID string, _, _ time.Time) ([]models.Reading, error) {
		if stanicaID == "g" {
			<-pusti
		}
		return nil, nil
	})
	stiglo, kraj := make(chan string, 3), make(chan error, 1)
	go func() {
		kraj <- zapelo.Stanja(ctx, []string{"gornji-brod", "ustava-brod"}, func(s string, _ *Kvar) { stiglo <- s })
	}()
	select {
	case s := <-stiglo:
		if s != "ustava-brod" {
			t.Errorf("prva javljena letva: %s", s)
		}
	case <-time.After(5 * time.Second):
		t.Error("letva koja zapne zadržala je drugu")
	}
	close(pusti)
	if err := <-kraj; err != nil || <-stiglo != "gornji-brod" {
		t.Errorf("zapela letva nije dovršena: %v", err)
	}
}

// Desetminutna očitanja svode se na puni sat, pa razdoblje susjeda počinje i
// završava do pola sata izvan prozora: i tada se očitanja uzimaju iz skupa,
// bez posebnog upita.
func TestStanjaDesetminutnaIzSkupa(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	for i := range 24 * 6 {
		kad := sat(0).Add(time.Duration(i*10) * time.Minute)
		for id, cm := range map[string]float64{"d": 412, "g": 300 + float64(i/3)} {
			if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, created_at, updated_at)
				VALUES (?, ?, ?, ?, 'IMPORT', ?, ?)`, id+strconv.Itoa(i), id, kad.UTC(), int(cm), kad.UTC(), kad.UTC()); err != nil {
				t.Fatal(err)
			}
		}
	}
	p := Novi(baza, nil, nil, nil)
	p.sada = func() time.Time { return sat(23).Add(55 * time.Minute) }
	if _, err := p.Svojstva(ctx, "donji-brod"); err != nil {
		t.Fatal(err)
	}
	letve := []letvaStanja{{sifra: "donji-brod", naucena: true, svojstva: Svojstva{Susjedi: []Susjed{{Letva: "gornji-brod"}}}}}
	citaj := p.citacStanja(ctx, letve, p.sada())
	// odavde se iz baze više ne da čitati: sve mora doći iz skupa
	tocke, err := citaj(ctx, "donji-brod", p.sada().Add(-ProzorStanja), p.sada())
	if err != nil || len(tocke) == 0 {
		t.Fatalf("točke iz skupa: %d %v", len(tocke), err)
	}
	if _, err := baza.Exec(`DROP TABLE readings`); err != nil {
		t.Fatal(err)
	}
	prva, zadnja := tocke[0].Kad, tocke[len(tocke)-1].Kad
	if !zadnja.After(p.sada()) {
		t.Fatalf("zadnja točka %v nije iza sadašnjeg trenutka, test ne provjerava rub", zadnja)
	}
	for _, sifra := range []string{"donji-brod", "gornji-brod"} {
		if niz, err := citaj(ctx, sifra, prva.Add(-PrijeKvara), zadnja); err != nil || len(niz) == 0 {
			t.Errorf("%s izvan prozora do pola sata nije uzet iz skupa: %d %v", sifra, len(niz), err)
		}
	}
}
