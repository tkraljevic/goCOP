package models

import (
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

func TestTragIspravka(t *testing.T) {
	cm := 812
	rd := Reading{ID: uuid.New(), StationID: "s1", MeasuredAt: time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC), LevelCm: &cm, Origin: "izmisljeni.izvor"}
	o := TragIspravka(rd, false, 812, "p-1")
	if o.Polje != PoljeIspravakVodostaja || o.Opis != "ispravak vodostaja, bilo 812 cm" || *o.Vrijednost != 812 ||
		o.Ispravak != "p-1" || o.Ocitanje != rd.ID.String() || o.Letva != "station:s1" || o.Izvor != "izmisljeni.izvor" {
		t.Errorf("vodostaj: %+v", o)
	}
	o = TragIspravka(rd, true, 1234.5, "p-2")
	if o.Polje != PoljeIspravakProtoka || o.Opis != "ispravak protoka, bilo 1234,5 m³/s" || *o.Vrijednost != 1234.5 {
		t.Errorf("protok: %+v", o)
	}
}

// cmIliNema je broj, ili −1 kad ga nema, da se vrijednosti usporede jednim pogledom.
func cmIliNema(v *int) int {
	if v == nil {
		return -1
	}
	return *v
}

func cmProbe(v int) *int { return &v }

// Trag izmjene pamti vodostaj prije izmjene i ono što je dao uređaj, a kaže i
// što je čovjek upisao, i kad je vodostaj maknuo. Kad vodostaja prije nije
// bilo, nema se što ni vratiti.
func TestTragIzmjene(t *testing.T) {
	for _, x := range []struct {
		ime                 string
		cm, sirovo, upisano *int
		opis                string
		stara, uredjaj      int
	}{
		{"ispravljen po ručnom", cmProbe(312), cmProbe(355), cmProbe(331), "ispravak vodostaja, bilo 312 cm", 312, 355},
		{"bez ispravka", cmProbe(355), nil, cmProbe(331), "ispravak vodostaja, bilo 355 cm", 355, 355},
		{"vodostaj maknut", cmProbe(355), nil, nil, "ispravak vodostaja, bilo 355 cm", 355, 355},
		{"prije bez vodostaja", nil, nil, cmProbe(331), "ispravak vodostaja, prije bez vodostaja", -1, -1},
	} {
		rd := Reading{ID: uuid.New(), StationID: "s1", MeasuredAt: time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC), Origin: "izmisljeni.izvor",
			LevelCm: x.cm, SirovoCm: x.sirovo}
		o := TragIzmjene(rd, x.upisano)
		if o.Polje != PoljeIspravakVodostaja || o.Ispravak != RucnaIzmjena || o.Ocitanje != rd.ID.String() ||
			o.Letva != "station:s1" || !o.Kad.Equal(rd.MeasuredAt) || o.Izvor != "izmisljeni.izvor" {
			t.Errorf("%s: trag ne pokazuje na očitanje: %+v", x.ime, o)
		}
		stara := -1
		if o.Vrijednost != nil {
			stara = int(*o.Vrijednost)
		}
		if o.Opis != x.opis || stara != x.stara || cmIliNema(o.SirovoCm) != x.uredjaj {
			t.Errorf("%s: „%s”, stara %d, uređaj %d", x.ime, o.Opis, stara, cmIliNema(o.SirovoCm))
		}
		if o.Upisano == nil || cmIliNema(o.Upisano.Cm) != cmIliNema(x.upisano) {
			t.Errorf("%s: upisano %+v", x.ime, o.Upisano)
		}
	}
}

// Izmjena je vraćena samo kad je upisan isti vodostaj koji je bio prije, a
// zna se i što je dao uređaj. Bez toga očitanje ostaje čovjekovo.
func TestVracaVodostaj(t *testing.T) {
	stara := 312.0
	for _, x := range []struct {
		ime    string
		trag   OdbacenaVrijednost
		upisan *int
		vraca  bool
	}{
		{"isti vodostaj", OdbacenaVrijednost{Vrijednost: &stara, SirovoCm: cmProbe(355)}, cmProbe(312), true},
		{"drugi vodostaj", OdbacenaVrijednost{Vrijednost: &stara, SirovoCm: cmProbe(355)}, cmProbe(313), false},
		{"vrijednost uređaja", OdbacenaVrijednost{Vrijednost: &stara, SirovoCm: cmProbe(355)}, cmProbe(355), false},
		{"vodostaj maknut", OdbacenaVrijednost{Vrijednost: &stara, SirovoCm: cmProbe(355)}, nil, false},
		{"trag bez vrijednosti uređaja", OdbacenaVrijednost{Vrijednost: &stara}, cmProbe(312), false},
		{"trag bez stare vrijednosti", OdbacenaVrijednost{SirovoCm: cmProbe(355)}, cmProbe(312), false},
	} {
		if got := x.trag.VracaVodostaj(Reading{LevelCm: x.upisan}); got != x.vraca {
			t.Errorf("%s: %v, želim %v", x.ime, got, x.vraca)
		}
	}
}

// Preuzeto je samo ono što je došlo s javnog izvora ili telemetrije. Upis u
// goCOP-u, kroz pomoćnika i iz stare evidencije to nije, ni kad je uvezen.
func TestJePreuzeto(t *testing.T) {
	for _, x := range []struct {
		origin, source string
		preuzeto       bool
	}{
		{"izmisljeni.izvor", ReadingSourceImport, true},
		{"izmisljeni.izvor", ReadingSourceManual, false},
		{"", ReadingSourceImport, false},
		{ReadingOriginGoCOP, ReadingSourceImport, false},
		{ReadingOriginBP16, ReadingSourceImport, false},
		{ReadingOriginArchive, ReadingSourceImport, false},
		{ReadingOriginPomocnik, ReadingSourceImport, false},
	} {
		if got := (Reading{Origin: x.origin, Source: x.source}).JePreuzeto(); got != x.preuzeto {
			t.Errorf("podrijetlo „%s”, %s: %v, želim %v", x.origin, x.source, got, x.preuzeto)
		}
	}
}

// Uz promijenjen vodostaj odlazi samo protok koji je iz njega izračunao
// program. Izmjeren protok i onaj koji je dao izvor ostaju.
func TestBezRacunatogProtoka(t *testing.T) {
	q := 120.5
	for metoda, ostaje := range map[string]bool{FlowMethodKrivulja: false, FlowMethodADCP: true, FlowMethodProcjena: true, "": true} {
		rd := Reading{LevelCm: cmProbe(312), FlowM3s: &q, FlowMethod: metoda, FlowNote: "bilješka"}
		got := rd.BezRacunatogProtoka()
		zelim := rd
		if !ostaje {
			zelim = Reading{LevelCm: rd.LevelCm}
		}
		if got.FlowM3s != zelim.FlowM3s || got.FlowMethod != zelim.FlowMethod || got.FlowNote != zelim.FlowNote || cmIliNema(got.LevelCm) != 312 {
			t.Errorf("metoda „%s”: %+v", metoda, got)
		}
	}
}

// Vrijednost uređaja piše se uz vodostaj samo kad se od njega razlikuje;
// prijašnja nikad ne ostaje.
func TestSVrijednoscuUredjaja(t *testing.T) {
	for _, x := range []struct {
		ime    string
		cm     *int
		sirovo int
		zelim  int
	}{
		{"razlikuje se", cmProbe(312), 355, 355},
		{"jednaka", cmProbe(355), 355, -1},
		{"bez vodostaja", nil, 355, -1},
	} {
		got := Reading{LevelCm: x.cm, SirovoCm: cmProbe(999)}.SVrijednoscuUredjaja(x.sirovo)
		if cmIliNema(got.SirovoCm) != x.zelim || cmIliNema(got.LevelCm) != cmIliNema(x.cm) {
			t.Errorf("%s: vodostaj %d, uređaj %d, želim %d", x.ime, cmIliNema(got.LevelCm), cmIliNema(got.SirovoCm), x.zelim)
		}
	}
}

// Koja preuzeta očitanja program ne smije prepisati ni uzeti kao vrijednost
// uređaja: ona uz koja stoji nevraćen trag ispravka vodostaja, i ona bez
// vrijednosti uređaja u trenutku za koji je letvi vodostaj odbačen.
func TestUvjetZamijenjenog(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	izvrsi := func(upit string, args ...any) {
		t.Helper()
		if _, err := db.Exec(upit, args...); err != nil {
			t.Fatal(err)
		}
	}
	izvrsi(`CREATE TABLE readings (id TEXT, station_id TEXT, measured_at TEXT, source TEXT, sirovo_cm INTEGER)`)
	izvrsi(`CREATE TABLE odbacena_ocitanja (letva TEXT, kad TEXT, polje TEXT, ocitanje TEXT, vraceno INTEGER)`)
	const letva, kad = "station:s1", "08:00"
	var krivo []string
	for _, x := range []struct {
		ime, source         string
		sirovo              any
		letva, kad, polje   string // trag; bez polja ga nema
		uzOcitanje, vraceno bool
		zamijenjeno         bool
	}{
		{"bez traga", ReadingSourceImport, nil, "", "", "", false, false, false},
		{"trag uz očitanje", ReadingSourceImport, 355, letva, kad, PoljeIspravakVodostaja, true, false, true},
		{"trag uz očitanje, vrijeme promijenjeno", ReadingSourceImport, 355, letva, "07:50", PoljeIspravakVodostaja, true, false, true},
		{"vraćen trag", ReadingSourceImport, 355, letva, kad, PoljeIspravakVodostaja, true, true, false},
		{"trag ispravka protoka", ReadingSourceImport, nil, letva, kad, PoljeIspravakProtoka, true, false, false},
		{"stariji trag, po trenutku", ReadingSourceImport, 355, letva, kad, PoljeIspravakVodostaja, false, false, true},
		{"stariji trag, vraćen", ReadingSourceImport, 355, letva, kad, PoljeIspravakVodostaja, false, true, false},
		{"stariji trag, drugi trenutak", ReadingSourceImport, 355, letva, "07:50", PoljeIspravakVodostaja, false, false, false},
		{"stariji trag, druga letva", ReadingSourceImport, 355, "station:s2", kad, PoljeIspravakVodostaja, false, false, false},
		{"skok, bez vrijednosti uređaja", ReadingSourceImport, nil, letva, kad, PoljeSkok, false, false, true},
		{"skok, s vrijednošću uređaja", ReadingSourceImport, 355, letva, kad, PoljeSkok, false, false, false},
		{"odbačena temperatura", ReadingSourceImport, nil, letva, kad, PoljeTemperatura, false, false, false},
		{"ručno očitanje", ReadingSourceManual, nil, letva, kad, PoljeIspravakVodostaja, true, false, false},
	} {
		izvrsi(`DELETE FROM readings`)
		izvrsi(`DELETE FROM odbacena_ocitanja`)
		izvrsi(`INSERT INTO readings VALUES ('o1', 's1', ?, ?, ?)`, kad, x.source, x.sirovo)
		if x.polje != "" {
			ocitanje := ""
			if x.uzOcitanje {
				ocitanje = "o1"
			}
			izvrsi(`INSERT INTO odbacena_ocitanja VALUES (?, ?, ?, ?, ?)`, x.letva, x.kad, x.polje, ocitanje, x.vraceno)
		}
		var got bool
		if err := db.QueryRow(`SELECT ` + UvjetZamijenjenog("r") + ` FROM readings r`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != x.zamijenjeno {
			krivo = append(krivo, x.ime)
		}
	}
	if len(krivo) > 0 {
		t.Errorf("krivo presuđeno: %q", krivo)
	}
}
