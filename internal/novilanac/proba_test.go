package novilanac

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/odziv"
	"gocop/internal/prognoza"
	"gocop/internal/zamjena"

	_ "modernc.org/sqlite"
)

// Izmišljena rijeka: Gornja je vrh i vodi se u centimetrima, Srednja je dva sata
// nizvodno i vodi se u protoku, a Nasuprotna stoji preko puta Srednje. Sliv X ima
// dvije točke kiše.

const satProbe = 24 * 12000 // 9. 11. 2002. u 0 h UTC

func jednaka(redaka, stupaca int, v float64) [][]float64 {
	m := make([][]float64, redaka)
	for i := range m {
		m[i] = make([]float64, stupaca)
		for j := range m[i] {
			m[i][j] = v
		}
	}
	return m
}

// lanacProbe drži Gornju na zadnjoj vrijednosti i diže je za sutrašnju kišu u
// milimetrima, a Srednju računa kao Gornju prije dva sata plus 100.
func lanacProbe() *odziv.Parametri {
	rast := make([][]float64, 48)
	for h := range rast {
		rast[h] = []float64{0, 1}
	}
	ploha := odziv.Ploha{Niz: "gornja", Razine: []float64{0, 1000}, Osnovica: "sati", Koeficijenti: [][]float64{{0, 0, 0}, {0, 0, 1000}}}
	return &odziv.Parametri{
		Oblik: odziv.Oblik, Inacica: "izmišljeni lanac", UcenoDo: "2001-12-31", DosegSat: 48, RokLetve: 5, RokOstatka: 10,
		Nizovi: []odziv.Niz{
			{Ime: "gornja", Mjera: odziv.MjeraVodostaj, PremostiSat: 4}, {Ime: "srednja", Mjera: odziv.MjeraProtok, PremostiSat: 4},
			{Ime: "srednja:cm", Mjera: odziv.MjeraVodostaj, PremostiSat: 4}, {Ime: "kisa_X", Mjera: odziv.MjeraKisa},
		},
		Osnovice: map[string][][]float64{"sati": {{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}},
		Cvorovi:  []odziv.Cvor{{Ime: "srednja", Letva: "srednja", Glavni: ploha, Filtar: odziv.Filtar{SumPomaka: 0.01, Prigusenje: 0.9, SumBrzog: 0.5, SumMjerenja: 0.1}}},
		Lanac:    []odziv.Karika{{Letva: "srednja", Cvor: "srednja"}},
		Vrhovi: []odziv.Vrh{{Letva: "gornja", Satni: odziv.Regresija{
			Znacajke: []odziv.Znacajka{{Ime: "kisa_sutra", Mjerilo: 1, Clanovi: []odziv.Clan{{Niz: "kisa_X", PomakSat: -24, SrednjakSat: 1, Tezina: 1}}}},
			PoSatu:   []odziv.RegresijaSata{{SatUTC: 0, Sredine: []float64{0}, Odstupanja: []float64{1}, Koeficijenti: rast}},
		}}},
		Umjeravanje: []odziv.Umjeravanje{{Niz: "kisa_X", Stalno: []float64{0, 0}, Nagib: []float64{1, 1}}},
		Popuna: &odziv.Popuna{RokSat: 20, Letve: []odziv.PopunaLetve{{Letva: "srednja", Razina: "srednja:cm",
			PogreskaCvora: []odziv.Pogreska{{Sati: 6, Iznos: 50}, {Sati: 12, Iznos: 50}}}}},
	}
}

func zamjeneProbe() *zamjena.Parametri {
	return &zamjena.Parametri{
		Oblik: zamjena.Oblik, Inacica: "izmišljene zamjene", UcenoDo: "2001-12-31", PuniOd: "2002-01-01", PremostiSat: 6, Prigusenje: 0.5, TrajanjaSat: []int{1, 10, 100},
		Nizovi: []zamjena.Niz{{Ime: "srednja:cm"}, {Ime: "nasuprotna:cm"}},
		Letve: []zamjena.Letva{{Letva: "srednja:cm", Zadrzano: []float64{5, 50, 500}, Zamjene: []zamjena.Zamjena{{
			Naziv: "nasuprotna", Pogreska: []float64{1, 1, 1},
			Krivulja: &zamjena.Krivulja{Nizovi: []string{"nasuprotna:cm"}, KasnjenjaSat: []int{0}, Koljena: []float64{}, Sredine: []float64{0}, Odstupanja: []float64{1}, Koeficijenti: []float64{0, 1}},
		}}}},
	}
}

// mapaParametara zapiše obje datoteke pod imenom s otiskom.
func mapaParametara(t *testing.T) string {
	t.Helper()
	mapa := t.TempDir()
	zapisiParametre(t, mapa, "lanac", lanacProbe())
	zapisiParametre(t, mapa, "zamjena", zamjeneProbe())
	return mapa
}

func datotekaVrste(t *testing.T, mapa, vrsta string) string {
	t.Helper()
	putovi, err := filepath.Glob(filepath.Join(mapa, vrsta+"-*"))
	if err != nil || len(putovi) != 1 {
		t.Fatalf("datoteke %s: %v, greška %v", vrsta, putovi, err)
	}
	return putovi[0]
}

func zapisiParametre(t *testing.T, mapa, vrsta string, p any) string {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if err := json.NewEncoder(z).Encode(p); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	zbroj := sha256.Sum256(b.Bytes())
	put := filepath.Join(mapa, vrsta+"-"+hex.EncodeToString(zbroj[:])[:16]+".json.gz")
	if err := os.WriteFile(put, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return put
}

// arhivaProbe složi arhivu jednom, a svaki test dobije svoju kopiju.
var arhivaProbe = sync.OnceValues(func() ([]byte, error) {
	mapa, err := os.MkdirTemp("", "novilanac")
	if err != nil {
		return nil, err
	}
	sadrzaj, err := slozenaArhiva(filepath.Join(mapa, "arhiva.db"))
	return sadrzaj, errors.Join(err, os.RemoveAll(mapa))
})

func slozenaArhiva(put string) ([]byte, error) {
	db, err := sql.Open("sqlite", put)
	if err != nil {
		return nil, err
	}
	_, err = db.Exec(shemaArhive, satProbe-2*365*24, satProbe+48, satProbe/24-1200, satProbe/24-4)
	if err := errors.Join(err, db.Close()); err != nil {
		return nil, err
	}
	return os.ReadFile(put)
}

const shemaArhive = `CREATE TABLE spoj (letva TEXT, velicina TEXT, korak TEXT, vrijeme INTEGER, vrijednost REAL);
	CREATE TABLE hq_krivulje (id INTEGER PRIMARY KEY, letva TEXT, vrijedi_od TEXT, vrijedi_do TEXT NOT NULL DEFAULT '');
	CREATE TABLE hq_odsjecci (krivulja INTEGER, od_cm INTEGER, do_cm INTEGER, oblik TEXT, p1 REAL, p2 REAL, p3 REAL, p4 REAL NOT NULL DEFAULT 0);
	INSERT INTO hq_krivulje (id, letva, vrijedi_od) VALUES (1, 'srednja', '1990-01-01');
	INSERT INTO hq_odsjecci VALUES (1, 0, 500, 'polinom', 0, 100, 100, 0);
	WITH RECURSIVE s(h) AS (VALUES (?1) UNION ALL SELECT h + 1 FROM s WHERE h < ?2)
		INSERT INTO spoj SELECT l.column1, 'vodostaj', 'satni', h * 3600, l.column2 FROM s, (VALUES ('gornja', 200.0), ('srednja', 200.0), ('nasuprotna', 250.0)) l;
	WITH RECURSIVE d(dan) AS (VALUES (?3) UNION ALL SELECT dan + 1 FROM d WHERE dan < ?4)
		INSERT INTO spoj SELECT t.column1, v.column1, 'dnevni', dan * 86400, v.column2 FROM d, (VALUES ('tocka-1'), ('tocka-2')) t,
			(VALUES ('oborina', 2.0), ('snijeg', 0.0), ('temperatura-zraka', 10.0)) v;
	CREATE INDEX spoj_letva ON spoj (letva, velicina, korak, vrijeme)`

// probnaArhiva ima dvije godine satnih vrijednosti Gornje, a za Srednju krivulju
// protoka i vodostaj bez protoka.
func probnaArhiva(t *testing.T) *sql.DB {
	t.Helper()
	sadrzaj, err := arhivaProbe()
	if err != nil {
		t.Fatal(err)
	}
	put := filepath.Join(t.TempDir(), "arhiva.db")
	if err := os.WriteFile(put, sadrzaj, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func izvrsi(t *testing.T, db *sql.DB, upit string, arg ...any) {
	t.Helper()
	if _, err := db.Exec(upit, arg...); err != nil {
		t.Fatalf("%s: %v", upit, err)
	}
}

// probnaOcitanja su očitanja po letvi: vodostaj i protok u satu.
type probnaOcitanja struct {
	vodostaj, protok map[string]map[int64]float64
	od               time.Time
	greska           error
}

func (p *probnaOcitanja) Izmjereno(_ context.Context, letva string, od time.Time, krivulje []models.HQKrivulja) (vodostaj, protok map[int64]float64, err error) {
	p.od = od
	q := map[int64]float64{}
	for sat, v := range p.vodostaj[letva] {
		if x := prognoza.ProtokSata(v, math.NaN(), prognoza.KrivuljaZa(krivulje, time.Unix(sat*3600, 0))); !math.IsNaN(x) {
			q[sat] = x
		}
	}
	for sat, v := range p.protok[letva] {
		q[sat] = v
	}
	return p.vodostaj[letva], q, p.greska
}

// mirnaRijeka: Gornja je na 200 cm, Srednja na 200 cm (300 m³/s), a Nasuprotna na 250.
func mirnaRijeka() *probnaOcitanja {
	p := &probnaOcitanja{vodostaj: map[string]map[int64]float64{}, protok: map[string]map[int64]float64{}}
	for letva, v := range map[string]float64{"gornja": 200, "srednja": 200, "nasuprotna": 250} {
		p.vodostaj[letva] = map[int64]float64{}
		for h := range int64(svjeziSati + 50) {
			p.vodostaj[letva][satProbe+10-h] = v
		}
	}
	return p
}

// probnaKisa je satna kiša: 24 mm dnevno na prvoj i 48 mm na drugoj točki, od
// deset dana prije izdanja nadalje, uz 10 °C.
func probnaKisa() *prognoza.OborinskiIzvor {
	sati := func(od, do int64, prva, druga float64) map[string]map[int64]float64 {
		o := map[string]map[int64]float64{"tocka-1": {}, "tocka-2": {}}
		for h := max(od, satProbe-10*24); h <= do; h++ {
			o["tocka-1"][h], o["tocka-2"][h] = prva, druga
		}
		return o
	}
	return &prognoza.OborinskiIzvor{
		Tocke: []prognoza.OborinskaTocka{{Code: "tocka-1", Sliv: "X", Tezina: 3}, {Code: "tocka-2", Sliv: "X", Tezina: 1}, {Code: "tocka-3", Sliv: "Y", Tezina: 1}},
		Satne: func(od, do int64) (map[string]map[int64]float64, error) { return sati(od, do, 1, 2), nil },
		Snijeg: func(od, do int64) (map[string]map[int64]float64, map[string]map[int64]float64, error) {
			return sati(od, do, 0, 0), sati(od, do, 10, 10), nil
		},
	}
}
