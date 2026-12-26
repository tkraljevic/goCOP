package prognoza

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/skok"
)

// lanacUzOznaku je lanac u kojem donja-srebrna prati srebrnu-luku sat ranije.
// Uređaj srebrne-luke zadnja tri sata javlja 650 umjesto 200 cm, a operater
// ga je od tada označio kao pokvaren. Letva druga-luka je drugi, ispravan vrh.
func lanacUzOznaku(t *testing.T) (*Osvjezivac, *sql.DB, *plato.Procjenitelj) {
	t.Helper()
	postavi(t, &PoluvijekIspravka, 0)
	baza, err := db.OpenDB(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baza.Close() })
	if err := db.InitSchema(baza); err != nil {
		t.Fatal(err)
	}
	upisi := func(upit string, args ...any) {
		t.Helper()
		if _, err := baza.Exec(upit, args...); err != nil {
			t.Fatal(err)
		}
	}
	for i, l := range []string{"gornja-srebrna", "srebrna-luka", "donja-srebrna", "druga-luka", "donja-druga"} {
		upisi(`INSERT INTO stations (id, code, name, watercourse, watercourse_code, stationing, created_at, updated_at)
			VALUES (?, ?, ?, 'Srebrna', 'SRB', ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`, "st-"+l, l, l, fmt.Sprintf("%d+000", 100-i))
	}
	sada := time.Now().UTC().Truncate(time.Hour)
	for h := -10; h <= 0; h++ {
		kad := sada.Add(time.Duration(h) * time.Hour)
		for l, cm := range map[string]int{"srebrna-luka": 200, "donja-srebrna": 200, "druga-luka": 300, "donja-druga": 300} {
			if l == "srebrna-luka" && h >= -3 {
				cm = 650
			}
			upisi(`INSERT INTO readings (id, station_id, measured_at, level_cm, source, quality, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, fmt.Sprintf("%s%d", l, h), "st-"+l, kad, cm, models.ReadingSourceImport, models.QualityMeasured, kad, kad)
		}
	}
	upisi(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id, created_at, updated_at)
		VALUES ('o1', 'srebrna-luka', ?, 'javlja 650 cm', 'Ana', 'u1', '', '', ?, ?)`, sada.Add(-3*time.Hour), sada, sada)
	pb, err := Otvori(filepath.Join(t.TempDir(), "prognoze.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pb.Close() })
	var pojasi []Pojas
	for donja, gornja := range map[string]string{"donja-srebrna": "srebrna-luka", "donja-druga": "druga-luka"} {
		pojasi = append(pojasi, Pojas{Letva: donja, Velicina: "vodostaj", Od: -1000, Do: 2000, Rasap: 3,
			Ulazi: []Ulaz{{Letva: gornja, Velicina: "vodostaj", PomakH: 1, Sirina: 1, Nagib: 1}}})
	}
	if err := Spremi(pb, pojasi, "proba"); err != nil {
		t.Fatal(err)
	}
	p := plato.Novi(baza, nil, skok.NoviPragovi(nil), map[string][]string{"srebrna-luka": {"gornja-srebrna"}})
	return &Osvjezivac{Baza: pb, Ocitanja: baza, Najdalje: 6, Model: ModelLanac, Pragovi: skok.NoviPragovi(nil), Kvarovi: p}, baza, p
}

// susjedSeNeCita: očitanja susjedne letve ne daju se pročitati, pa ne uspije
// ni automatsko prepoznavanje kvara.
func susjedSeNeCita(p *plato.Procjenitelj) {
	p.PostaviStaraOcitanja(func(_ context.Context, id string, _, _ time.Time) ([]models.Reading, error) {
		if id == "st-gornja-srebrna" {
			return nil, errors.New("arhiva zauzeta")
		}
		return nil, nil
	})
}

// najvisa je najviša izdana vrijednost letve i koliko ih je.
func najvisa(ishod *Ishod, letva string) (v float64, n int) {
	for _, x := range ishod.Izdane {
		if x.Letva == letva && x.Velicina == "vodostaj" {
			v, n = max(v, x.Vrijednost), n+1
		}
	}
	return v, n
}

// Vrijednost koju je operater označio kao krivu ne ulazi u prognozu ni kad
// provjera kvara ne uspije, a uz izdanje piše što se nije dalo provjeriti.
func TestOznacenoNeUlaziIUzGresku(t *testing.T) {
	for ime, x := range map[string]struct {
		pokvari func(baza *sql.DB, p *plato.Procjenitelj) error
		opis    string
		tezina  int
	}{
		"susjed se ne čita": {func(_ *sql.DB, p *plato.Procjenitelj) error { susjedSeNeCita(p); return nil },
			"je li mjerni uređaj u kvaru", TezinaNapomena},
		"oznaka se ne čita": {func(baza *sql.DB, _ *plato.Procjenitelj) error {
			_, err := baza.Exec(`UPDATE kvarovi_uredjaja SET od = 'nije vrijeme'`)
			return err
		}, "prognoza nije uzela nijednu vrijednost uređaja", TezinaUpozorenje},
	} {
		o, baza, p := lanacUzOznaku(t)
		if err := x.pokvari(baza, p); err != nil {
			t.Fatal(err)
		}
		ishod, err := o.Osvjezi(context.Background())
		if err != nil {
			t.Fatalf("%s: %v", ime, err)
		}
		if v, _ := najvisa(ishod, "donja-srebrna"); v > 250 {
			t.Errorf("%s: označena vrijednost ušla je u prognozu, najviše %.0f cm", ime, v)
		}
		if v, n := najvisa(ishod, "donja-druga"); n == 0 || v != 300 {
			t.Errorf("%s: druga letva ima %d vrijednosti, najviše %.0f cm", ime, n, v)
		}
		var nasao []Upozorenje
		for _, u := range ishod.Upozorenja {
			if u.Vrsta == VrstaKvarMjerila && strings.Contains(u.Opis, x.opis) {
				nasao = append(nasao, u)
			}
		}
		if len(nasao) != 1 || nasao[0].Letva != "srebrna-luka" || nasao[0].Tezina != x.tezina {
			t.Errorf("%s: upozorenja %+v", ime, ishod.Upozorenja)
		}
	}
}

// Kad se oznake ne daju pročitati ni za jednu letvu, izdanja nema, a greška
// kaže zašto.
func TestBezIjedneOznakeNemaIzdanja(t *testing.T) {
	o, baza, _ := lanacUzOznaku(t)
	if _, err := baza.Exec(`DROP TABLE kvarovi_uredjaja`); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Osvjezi(context.Background()); err == nil || !strings.Contains(err.Error(), "srebrna-luka: oznake kvara") {
		t.Errorf("greška izdanja: %v", err)
	}
}

// Uz nečitljive oznake u računu ostaju samo ručna očitanja. Greška
// prepoznavanja i greška čekanja ne izbacuju ništa. U sva tri slučaja, i kad
// se kvarovi ne bilježe, ostaje zapisano što se nije dalo provjeriti.
func TestStoSeNijeDaloProvjeriti(t *testing.T) {
	zauzeto := errors.New("arhiva zauzeta")
	for ime, x := range map[string]struct {
		kvarovi, cekanje error
		sati             int
		opis             []string
	}{
		"oznake":              {kvarovi: fmt.Errorf("%w: %w", plato.ErrOznake, zauzeto), sati: 1, opis: []string{"oznake kvara"}},
		"prepoznavanje":       {kvarovi: zauzeto, sati: 24, opis: []string{"je li mjerni uređaj u kvaru"}},
		"čekanje":             {cekanje: zauzeto, sati: 24, opis: []string{"čeka li mjerni uređaj ručno"}},
		"čekanje kroz oznake": {cekanje: plato.ErrOznake, sati: 24, opis: []string{"čeka li mjerni uređaj ručno"}},
		"sve u redu":          {sati: 24},
	} {
		o := donjiBrodStoji(t, &kvaroviZadani{greska: x.kvarovi})
		o.CekanjeRucnog = cekaOd(time.Time{}, "", x.cekanje)
		ctx := sBiljeznikomKvarova(context.Background())
		for range 2 { // letva se u izdanju čita više puta
			sati, err := o.ucitajSirovo(bezBiljezenja{ctx}, "donji-brod", satDB(0))
			if err != nil || len(sati) != x.sati || !sati[satOd(satDB(12))].rucno {
				t.Errorf("%s: %d sati (%v), želim %d s ručnim", ime, len(sati), err, x.sati)
			}
		}
		u := upozorenjaNeprovjerenih(ctx)
		if !slices.EqualFunc(u, x.opis, func(u Upozorenje, opis string) bool {
			return u.Letva == "donji-brod" && strings.Contains(u.Opis, opis)
		}) {
			t.Errorf("%s: upozorenja %+v", ime, u)
		}
		// što je već u izdanju ne ponavlja se
		ishod := &Ishod{Upozorenja: slices.Clone(u)}
		if ishod.primiNeprovjerene(ctx); len(ishod.Upozorenja) != len(u) {
			t.Errorf("%s: ponovljeno %+v", ime, ishod.Upozorenja)
		}
	}
	if u := upozorenjaNeprovjerenih(context.Background()); u != nil {
		t.Errorf("bez bilježnika: %+v", u)
	}
}

// Letve iz zapisa modela javljaju svoju neuspjelu provjeru, a letve glavnog
// računa javlja glavni račun.
func TestNeprovjereneOdvojene(t *testing.T) {
	ctx := sBiljeznikomKvarova(context.Background())
	for _, l := range []string{"glavna", "nova"} {
		neprovjerenKvar(ctx, l, nil, errOznake)
	}
	u := upozorenjaOdvojenih(ctx, izvodOdvojenih{}, nil, nil, nil, nil, ulazOdvojenih{glavne: map[string]bool{"glavna": true}})
	if len(u) != 1 || u[0].Letva != "nova" || u[0].Tezina != TezinaUpozorenje {
		t.Errorf("upozorenja odvojenih: %+v", u)
	}
}
