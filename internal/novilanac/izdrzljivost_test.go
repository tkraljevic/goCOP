package novilanac

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"math/rand/v2"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gocop/internal/odziv"
	"gocop/internal/prognoza"
	"gocop/internal/zamjena"
)

// Sat izdanja prije početka povijesti ili daleko u budućnosti, npr. od krivo
// namještenog sata na računalu, smije dati grešku, a ne srušiti program.
func TestSatIzdanjaIzvanPovijesti(t *testing.T) {
	uhvatiDnevnik(t)
	r := Novi(mapaParametara(t), mirnaRijeka(), probnaArhiva(t))
	for _, sat := range []int64{
		time.Date(1969, 6, 1, 0, 0, 0, 0, time.UTC).Unix() / 3600,
		time.Date(1972, 6, 1, 0, 0, 0, 0, time.UTC).Unix() / 3600,
		time.Date(2099, 6, 1, 0, 0, 0, 0, time.UTC).Unix() / 3600,
	} {
		if iz, err := r.Izracunaj(context.Background(), sat, probnaKisa()); err == nil && iz == nil {
			t.Errorf("sat %d: nema ni izdanja ni greške", sat)
		}
	}
}

// Nijedan upis u bazu pravih prognoza ne prolazi, a izdanje i usporedba svejedno
// uspiju.
func TestProbaNePiseUBazuPravihPrognoza(t *testing.T) {
	uhvatiDnevnik(t)
	prognoze := praznePrognoze(t)
	rows, err := prognoze.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	var imena []string
	for rows.Next() {
		var ime string
		if err := rows.Scan(&ime); err != nil {
			t.Fatal(err)
		}
		imena = append(imena, ime)
	}
	rows.Close()
	if len(imena) == 0 {
		t.Fatal("baza prognoza nema tablica")
	}
	for _, tab := range imena {
		for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
			izvrsi(t, prognoze, fmt.Sprintf(`CREATE TRIGGER zabrani_%s_%s BEFORE %s ON %s BEGIN SELECT RAISE(ABORT, 'zabranjeno'); END`, tab, op, op, tab))
		}
	}
	put := filepath.Join(t.TempDir(), ImeBaze)
	p := NovaProba(context.Background(), Novi(mapaParametara(t), mirnaRijeka(), probnaArhiva(t)), put, prognoze)
	if err := p.izdaj(context.Background(), satProbe+6, probnaKisa()); err != nil {
		t.Fatal(err)
	}
}

// Izmišljene letve s rupama, šutnjom, skokovima i zaglavljenim mjerenjem prolaze
// cijeli put od očitanja do usporedbe, na prijelazu godine i u danima kad se
// pomiče sat. Nizovi su slučajni, ali uvijek isti.
func TestSlucajniNizoviKrozCijeliPut(t *testing.T) {
	rng := rand.New(rand.NewPCG(20270102, 62004))
	mapa := t.TempDir()

	// Vrh je učen za svih 24 sata.
	lanac := lanacProbe()
	lanac.Nizovi = []odziv.Niz{
		{Ime: "p-vrh", Mjera: odziv.MjeraVodostaj, PremostiSat: 4},
		{Ime: "p-nize", Mjera: odziv.MjeraVodostaj, PremostiSat: 4},
		{Ime: "kisa_P", Mjera: odziv.MjeraKisa},
	}
	lanac.Cvorovi[0].Ime, lanac.Cvorovi[0].Letva = "p-nize", "p-nize"
	lanac.Cvorovi[0].Glavni.Niz = "p-vrh"
	lanac.Lanac[0] = odziv.Karika{Letva: "p-nize", Cvor: "p-nize"}
	lanac.Vrhovi[0].Letva = "p-vrh"
	lanac.Vrhovi[0].Satni.Znacajke[0].Clanovi[0].Niz = "kisa_P"
	bazaSata := lanac.Vrhovi[0].Satni.PoSatu[0]
	lanac.Vrhovi[0].Satni.PoSatu = make([]odziv.RegresijaSata, 24)
	for h := range 24 {
		cp := bazaSata
		cp.SatUTC = h
		lanac.Vrhovi[0].Satni.PoSatu[h] = cp
	}
	lanac.Umjeravanje[0].Niz = "kisa_P"
	lanac.Popuna = &odziv.Popuna{RokSat: 20, Letve: []odziv.PopunaLetve{{
		Letva: "p-nize", PogreskaCvora: []odziv.Pogreska{{Sati: 6, Iznos: 10}, {Sati: 12, Iznos: 20}},
	}}}
	zamj := zamjeneProbe()
	zamj.PuniOd = "2020-01-01"
	zamj.Nizovi = []zamjena.Niz{{Ime: "p-nize"}, {Ime: "p-preko:cm"}}
	zamj.Letve = []zamjena.Letva{{
		Letva: "p-nize", Zadrzano: []float64{5, 50, 500},
		Zamjene: []zamjena.Zamjena{{
			Naziv: "p-preko", Pogreska: []float64{1, 2, 5},
			Krivulja: &zamjena.Krivulja{
				Nizovi: []string{"p-preko:cm"}, KasnjenjaSat: []int{0}, Koljena: []float64{},
				Sredine: []float64{0}, Odstupanja: []float64{1}, Koeficijenti: []float64{0, 1},
			},
		}},
	}}
	zapisiParametre(t, mapa, "lanac", lanac)
	zapisiParametre(t, mapa, "zamjena", zamj)

	// Arhiva je prazna, pa su sva mjerenja iz očitanja.
	arhPut := filepath.Join(t.TempDir(), "arhiva.db")
	arhDB, err := sql.Open("sqlite", arhPut)
	if err != nil {
		t.Fatal(err)
	}
	defer arhDB.Close()
	izvrsi(t, arhDB, `CREATE TABLE spoj (letva TEXT, velicina TEXT, korak TEXT, vrijeme INTEGER, vrijednost REAL);
		CREATE TABLE hq_krivulje (id INTEGER PRIMARY KEY, letva TEXT, vrijedi_od TEXT, vrijedi_do TEXT NOT NULL DEFAULT '');
		CREATE TABLE hq_odsjecci (krivulja INTEGER, od_cm INTEGER, do_cm INTEGER, oblik TEXT, p1 REAL, p2 REAL, p3 REAL, p4 REAL NOT NULL DEFAULT 0);`)

	datumi := []time.Time{
		time.Date(2024, 3, 31, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 3, 31, 1, 0, 0, 0, time.UTC),
		time.Date(2024, 3, 31, 5, 0, 0, 0, time.UTC),
		time.Date(2024, 10, 27, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 10, 27, 1, 0, 0, 0, time.UTC),
		time.Date(2024, 10, 27, 6, 0, 0, 0, time.UTC),
		time.Date(2024, 12, 31, 23, 0, 0, 0, time.UTC),
		time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
	}

	bazaProbe := probnaBaza(t)
	progDB := praznePrognoze(t)

	for i, kad := range datumi {
		sat := kad.Unix() / 3600
		oc := &probnaOcitanja{vodostaj: map[string]map[int64]float64{"p-vrh": {}, "p-nize": {}, "p-preko": {}}}
		zaglavljen := i%3 == 0
		for letva, baz := range map[string]float64{"p-vrh": 200, "p-nize": 250, "p-preko": 260} {
			for h := int64(0); h < svjeziSati+48; h++ {
				if !zaglavljen && rng.IntN(25) == 0 {
					continue // rupa
				}
				v := baz
				if !zaglavljen {
					v += 15*math.Sin(float64(h)/12) + float64(rng.IntN(11)-5)
					if h == 5 && rng.IntN(2) == 0 {
						v += float64(rng.IntN(160) - 80) // skok
					}
				}
				oc.vodostaj[letva][sat-h] = v
			}
			// Povremeno p-nize šuti zadnjih sati.
			if letva == "p-nize" && i%2 == 1 {
				for h := int64(0); h < int64(1+rng.IntN(12)); h++ {
					delete(oc.vodostaj[letva], sat-h)
				}
			}
		}
		kisa := &prognoza.OborinskiIzvor{
			Tocke: []prognoza.OborinskaTocka{{Code: "tp-1", Sliv: "P", Tezina: 1}},
			Satne: func(od, do int64) (map[string]map[int64]float64, error) {
				m := map[int64]float64{}
				for h := max(od, sat-20*24); h <= do; h++ {
					m[h] = float64(rng.IntN(3))
				}
				return map[string]map[int64]float64{"tp-1": m}, nil
			},
			Snijeg: func(od, do int64) (map[string]map[int64]float64, map[string]map[int64]float64, error) {
				sn, te := map[int64]float64{}, map[int64]float64{}
				for h := max(od, sat-20*24); h <= do; h++ {
					sn[h], te[h] = 0, 8
				}
				return map[string]map[int64]float64{"tp-1": sn}, map[string]map[int64]float64{"tp-1": te}, nil
			},
		}
		r := Novi(mapa, oc, arhDB)
		iz, err := r.Izracunaj(context.Background(), sat, kisa)
		if err != nil {
			t.Fatalf("%s: Izracunaj: %v", kad.Format(time.RFC3339), err)
		}
		for _, o := range iz.Ishodi {
			for h, v := range o.Vrijednosti {
				if math.IsInf(v, 0) {
					t.Errorf("%s %s +%dh: Inf", kad.Format(time.RFC3339), o.Letva, h)
				}
				if !math.IsNaN(v) && math.Abs(v) > 1e5 {
					t.Errorf("%s %s +%dh: prevelik broj %g", kad.Format(time.RFC3339), o.Letva, h, v)
				}
			}
		}
		if err := Spremi(context.Background(), bazaProbe, iz, kad); err != nil {
			t.Fatalf("%s: Spremi: %v", kad.Format(time.RFC3339), err)
		}
		if _, err := usporediDan(context.Background(), bazaProbe, progDB, oc, kad); err != nil {
			t.Fatalf("%s: usporediDan: %v", kad.Format(time.RFC3339), err)
		}
	}
	if err := Prorijedi(context.Background(), bazaProbe, time.Date(2025, 2, 1, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("Prorijedi: %v", err)
	}
}

// Pregled se smije čitati dok proba računa i dok je pokreće više poziva odjednom.
func TestCitanjeDokProbaRacuna(t *testing.T) {
	uhvatiDnevnik(t)
	put := filepath.Join(t.TempDir(), ImeBaze)
	p := NovaProba(context.Background(), Novi(mapaParametara(t), mirnaRijeka(), probnaArhiva(t)), put, praznePrognoze(t))
	p.Pokreni(satProbe+6, probnaKisa())
	docekaj(t, p)

	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 5 {
				p.Pokreni(satProbe+6+int64(id+i), probnaKisa())
				time.Sleep(5 * time.Millisecond)
			}
		}(g)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		db, err := OtvoriBazu(context.Background(), put)
		if err != nil {
			t.Error(err)
			return
		}
		defer db.Close()
		for range 10 {
			if _, err := ProcitajPregled(context.Background(), db, nil, "2002-11-01", "2002-11-30", true); err != nil {
				t.Error(err)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	wg.Wait()
	docekaj(t, p)
}
