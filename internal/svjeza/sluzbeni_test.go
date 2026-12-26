package svjeza

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Svi brojevi u ovim provjerama su izmišljeni.

// uSluzbenom je živo očitanje letve „proba” u trenutku kad iz mađarskog
// izvora, čiji niz drži i uvezene službene vrijednosti.
func uSluzbenom(kad time.Time, cm int) models.Reading {
	rd := javnivodostaji.Ocitanje(&models.Station{}, javnivodostaji.Redak{Kad: kad, LevelCm: &cm, FlowM3s: broj(900), TempC: broj(5)},
		javnivodostaji.PodrijetloVizugy)
	rd.StationID, rd.CreatedAt, rd.UpdatedAt = "st-proba", kad.UTC(), kad.UTC()
	return rd
}

// sluzbenaLetva je letva „proba” sa živim očitanjima (300 cm, 900 m³/s,
// 5 °C) svaki sat od 1. do 25. 11., uložena do 25. 11.
func sluzbenaLetva(t *testing.T) (*Ulagac, string, *repository.ReadingRepository) {
	t.Helper()
	u, koren := cvor(t)
	repo := repository.NewReadingRepository(u.Baza, ledger.New(u.Baza, "proba"))
	var sva []models.Reading
	for kad := zg(2026, 11, 1, 0); kad.Before(zg(2026, 11, 26, 0)); kad = kad.Add(time.Hour) {
		sva = append(sva, uSluzbenom(kad, 300))
	}
	preuzmi(t, repo, sva...)
	ulozi(t, u, 25)
	return u, koren, repo
}

// uvezi uveze službene vrijednosti (305 cm, 1200 m³/s, 6 °C) od dana od do
// dana do u studenome, koji ne ulazi. Bez navedenih veličina uveze sve tri.
func uvezi(t *testing.T, koren string, od, do int, velicine ...string) {
	t.Helper()
	for velicina, v := range map[string]float64{"vodostaj": 305, "protok": 1200, "temperatura": 6} {
		if len(velicine) > 0 && !slices.Contains(velicine, velicina) {
			continue
		}
		var r []arhiva.Redak
		for kad := zg(2026, 11, od, 0); kad.Before(zg(2026, 11, do, 0)); kad = kad.Add(time.Hour) {
			r = append(r, arhiva.Redak{Vrijeme: kad.UTC(), Vrijednost: v})
		}
		if _, err := arhiva.Dopuni(koren, "dunav", "proba", "vituki", velicina, "satni", r); err != nil {
			t.Fatal(err)
		}
	}
}

// sluzbenihSati je koliko sati u stablu ima uvezenu vrijednost, po veličini:
// vodostaj, protok i temperatura.
func sluzbenihSati(t *testing.T, koren string) [3]int {
	t.Helper()
	var out [3]int
	for i, v := range []struct {
		velicina string
		uvezeno  float64
	}{{"vodostaj", 305}, {"protok", 1200}, {"temperatura", 6}} {
		for _, r := range redci(t, koren, "dunav", "proba", "vituki", v.velicina) {
			if r.Vrijednost == v.uvezeno {
				out[i]++
			}
		}
	}
	return out
}

// Živo očitanje ne prepiše uvezene službene vrijednosti: ni u zadnja dva dana
// (25. 11.), ni kad se promijeni staro očitanje, ni kad popis kvarova izdvaja
// stari sat, ni pri prvom ulaganju na novom računalu.
func TestZivoNePrepisujeSluzbeno(t *testing.T) {
	kasnije := zg(2026, 11, 26, 0).UTC()
	stari := uSluzbenom(zg(2026, 11, 3, 5), 300).ID.String()
	for _, x := range []struct {
		ime     string
		prije   func(u *Ulagac, repo *repository.ReadingRepository)
		poslije func(u *Ulagac, repo *repository.ReadingRepository)
	}{
		{ime: "ništa se nije promijenilo"},
		{ime: "napomena uz staro očitanje", poslije: func(u *Ulagac, _ *repository.ReadingRepository) {
			izmijeni(t, u, `UPDATE readings SET note = 'x', updated_at = ? WHERE id = ?`, kasnije, stari)
		}},
		{ime: "oznaka kvara", prije: func(u *Ulagac, _ *repository.ReadingRepository) {
			izmijeni(t, u, `INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, created_at, updated_at) VALUES ('o', 'proba', ?, ?, 'stoji', ?, ?)`,
				zg(2026, 11, 10, 0).UTC(), zg(2026, 11, 10, 6).UTC(), kasnije, kasnije)
		}},
		{ime: "novo računalo", poslije: func(u *Ulagac, _ *repository.ReadingRepository) {
			izmijeni(t, u, `DELETE FROM svjeza_arhiva`)
			izmijeni(t, u, `DELETE FROM svjeza_starije`)
		}},
	} {
		u, koren, repo := sluzbenaLetva(t)
		if x.prije != nil {
			x.prije(u, repo)
			ulozi(t, u, 25)
		}
		uvezi(t, koren, 8, 26)
		if x.poslije != nil {
			x.poslije(u, repo)
		}
		for _, dan := range []int{26, 27} {
			iz := ulozi(t, u, dan)
			if n := sluzbenihSati(t, koren); n != [3]int{18 * 24, 18 * 24, 18 * 24} || len(iz.Neprovjereni) > 0 {
				t.Errorf("%s, %d. 11.: službenih sati %v, neprovjereni %v; želim po %d", x.ime, dan, n, iz.Neprovjereni, 18*24)
			}
		}
	}
}

// Vrijednost koju je u službeni niz dalo živo očitanje mijenja se kad izvor
// poslije da drugu: i kad je knjiga sažeta, ako o staroj ima traga u
// ispravku ili u popisu kvarova. Bez ikakvog traga ostaje stara, a ulaganje
// to javi.
func TestIspravljenoZivoUlaziUSluzbeniNiz(t *testing.T) {
	kad := zg(2026, 11, 10, 5)
	id := uSluzbenom(kad, 650).ID.String()
	kasnije := zg(2026, 11, 26, 0).UTC()
	sazmi := `DELETE FROM record_versions WHERE entity = 'readings' AND version_id NOT IN
		(SELECT max(version_id) FROM record_versions GROUP BY entity_id)`
	for _, x := range []struct {
		ime          string
		sazeto       bool
		trag, skok   bool
		zelim        float64
		neprovjereni []string
	}{
		{ime: "knjiga cijela", zelim: 310},
		{ime: "sažeta, trag ispravka", sazeto: true, trag: true, zelim: 310},
		{ime: "sažeta, izdvojeno kao skok", sazeto: true, skok: true, zelim: 310},
		{ime: "sažeta, bez traga", sazeto: true, zelim: 650, neprovjereni: []string{"proba vituki/vodostaj (1)"}},
	} {
		u, koren := cvor(t)
		repo := repository.NewReadingRepository(u.Baza, ledger.New(u.Baza, "proba"))
		preuzmi(t, repo, uSluzbenom(kad, 650), uSluzbenom(kad.Add(time.Hour), 300))
		ulozi(t, u, 25)
		izmijeni(t, u, `UPDATE readings SET level_cm = 310, updated_at = ? WHERE id = ?`, kasnije, id)
		izmijeni(t, u, `INSERT INTO record_versions (version_id, entity, entity_id, payload, node_id, created_at)
			SELECT 'z', entity, entity_id, json_set(payload, '$.level_cm', 310, '$.updated_at', '2026-11-25T23:00:00Z'), node_id, created_at
			FROM record_versions WHERE entity_id = ?`, id)
		if x.sazeto {
			izmijeni(t, u, sazmi)
		}
		if x.trag {
			izmijeni(t, u, `INSERT INTO odbacena_ocitanja (id, letva, kad, polje, izvor, zabiljezeno, vrijednost, ocitanje)
				VALUES ('t', 'station:st-proba', ?, ?, ?, ?, 650, ?)`, kad.UTC(), models.PoljeIspravakVodostaja, javnivodostaji.PodrijetloVizugy, kasnije, id)
		}
		if x.skok {
			do := kad.Add(29 * time.Minute)
			if err := arhiva.PisiKvarovePrograma(koren, []arhiva.KvarPrograma{{Letva: "proba", Izvor: "vituki", Velicina: "vodostaj",
				Od: kad.Add(-pola), Do: &do, Razlog: arhiva.RazlogSkok}}); err != nil {
				t.Fatal(err)
			}
		}
		iz := ulozi(t, u, 26)
		if r := redci(t, koren, "dunav", "proba", "vituki", "vodostaj"); r[0].Vrijednost != x.zelim || !slices.Equal(iz.Neprovjereni, x.neprovjereni) {
			t.Errorf("%s: u stablu %v, neprovjereni %v; želim %v, %v", x.ime, r[0].Vrijednost, iz.Neprovjereni, x.zelim, x.neprovjereni)
		}
		if x.neprovjereni != nil && !strings.Contains(iz.NeprovjereniUkratko(), "u 1 službenih nizova") {
			t.Errorf("poruka: %s", iz.NeprovjereniUkratko())
		}
	}
}

// Kad se službeni niz ili knjiga ne daju pročitati, letva se te noći ne
// ulaže, a u stablu ostaje što je bilo.
func TestSluzbeniNizGreske(t *testing.T) {
	u, koren, repo := sluzbenaLetva(t)
	uvezi(t, koren, 8, 26)
	izmijeni(t, u, `UPDATE record_versions SET payload = 'nije JSON' WHERE entity_id = ?`, uSluzbenom(zg(2026, 11, 25, 5), 300).ID.String())
	iz, err := u.Ulozi(zg(2026, 11, 26, 1), true, false)
	if err == nil && len(iz.Preskocene) != 1 {
		t.Errorf("nečitljiva knjiga: %v, preskočene %v", err, iz.Preskocene)
	}
	if n := sluzbenihSati(t, koren); n != [3]int{18 * 24, 18 * 24, 18 * 24} {
		t.Errorf("nečitljiva knjiga: službenih sati %v", n)
	}
	if err := repo.Delete(context.Background(), uSluzbenom(zg(2026, 11, 25, 5), 300).ID); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(koren, "dunav", "proba", "proba_vituki_vodostaj_satni_2026.csv"), []byte("vrijeme_utc;vodostaj_cm\nnije vrijeme;1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nizovi := map[niz][]arhiva.Redak{{"proba", "vituki", "vodostaj"}: {{Vrijeme: zg(2026, 11, 25, 5), Vrijednost: 300}}}
	if err := u.cuvajSluzbene("dunav", "proba", nizovi, nil, zg(2026, 11, 26, 0), &Ishod{}); err == nil {
		t.Error("nečitljivo stablo prošlo je bez greške")
	}
}

// uPopisu javlja izdvaja li popis kvarova programa vrijednost v niza u
// trenutku kad.
func uPopisu(t *testing.T, koren, izvor, velicina string, kad time.Time, v float64) bool {
	t.Helper()
	return slices.ContainsFunc(popisPrograma(t, koren), func(k arhiva.KvarPrograma) bool {
		return k.Velicina == velicina && k.Pogada(izvor, kad, v)
	})
}

// Živo očitanje obrisano kao krivo izlazi iz arhive. Kad služba za taj sat
// poslije da svoj vodostaj i protok, oni ostaju, iako očitanja u bazi nema.
func TestUvezenoOstajeKadJeZivoObrisano(t *testing.T) {
	u, koren, repo := sluzbenaLetva(t)
	kad := zg(2026, 11, 10, 5)
	if err := repo.Delete(context.Background(), uSluzbenom(kad, 300).ID); err != nil {
		t.Fatal(err)
	}
	ulozi(t, u, 26)
	if !uPopisu(t, koren, "vituki", "vodostaj", kad, 300) || !uPopisu(t, koren, "vituki", "protok", kad, 900) {
		t.Fatalf("obrisano očitanje nije u popisu: %+v", popisPrograma(t, koren))
	}
	uvezi(t, koren, 8, 12)
	ulozi(t, u, 27)
	if uPopisu(t, koren, "vituki", "vodostaj", kad, 305) || uPopisu(t, koren, "vituki", "protok", kad, 1200) {
		t.Errorf("uvezeno je u popisu: %+v", popisPrograma(t, koren))
	}
}

// Kad prognoza živo očitanje ne uzme zbog skoka, u popis ide njegova
// vrijednost, a službena koju stablo drži umjesto nje ostaje u arhivi. Protok
// koji nije uvezen i dalje je izdvojen.
func TestSkokNeIzdvajaUvezeno(t *testing.T) {
	kad := zg(2026, 11, 20, 5)
	for _, x := range []struct {
		ime              string
		uvezeno          []string
		vodostaj, protok float64 // što stablo drži
		izdvojeno        [2]bool // vodostaj, protok
	}{
		{"ništa uvezeno", nil, 650, 900, [2]bool{true, true}},
		{"uvezen vodostaj", []string{"vodostaj"}, 305, 900, [2]bool{false, true}},
		{"uvezeno oboje", []string{"vodostaj", "protok"}, 305, 1200, [2]bool{false, false}},
	} {
		u, koren := cvor(t)
		skokoviSita(u)
		var sva []models.Reading
		for h := zg(2026, 11, 18, 0); h.Before(zg(2026, 11, 23, 0)); h = h.Add(time.Hour) {
			cm := 300
			if h.Equal(kad) {
				cm = 650
			}
			sva = append(sva, uSluzbenom(h, cm))
		}
		preuzmi(t, repository.NewReadingRepository(u.Baza, ledger.New(u.Baza, "proba")), sva...)
		ulozi(t, u, 23)
		if x.uvezeno != nil {
			uvezi(t, koren, 18, 23, x.uvezeno...)
		}
		ulozi(t, u, 24)
		izdvojeno := [2]bool{uPopisu(t, koren, "vituki", "vodostaj", kad, x.vodostaj), uPopisu(t, koren, "vituki", "protok", kad, x.protok)}
		if izdvojeno != x.izdvojeno {
			t.Errorf("%s: u popisu vodostaj i protok %v, želim %v", x.ime, izdvojeno, x.izdvojeno)
		}

	}
}

// Isti sat istog izvora zna u bazi stajati dvaput, a jedno od očitanja može
// ostati bez vodostaja. Dobro očitanje tada ostaje u arhivi.
func TestPrazanDvojnikNeIzdvajaDobroOcitanje(t *testing.T) {
	u, koren, _ := letvaIzPreuzimanja(t)
	ulozi(t, u, 25)
	kad := zg(2026, 11, 24, 5)
	izmijeni(t, u, `INSERT INTO readings (id, station_id, measured_at, source, origin, created_at, updated_at) VALUES ('dvojnik', 'st-proba', ?, ?, ?, ?, ?)`,
		kad.UTC(), models.ReadingSourceImport, javnivodostaji.Podrijetlo, kad.UTC(), kad.Add(time.Hour).UTC())
	ulozi(t, u, 25)
	if uPopisu(t, koren, "hv-uzivo", "vodostaj", kad, 300) {
		t.Errorf("dobro očitanje je u popisu: %+v", popisPrograma(t, koren))
	}
}

// ispravljenaSluzbena je sluzbenaLetva kojoj je svaki vodostaj ispravljen po
// ručnom očitanju, s 300 na 320 cm.
func ispravljenaSluzbena(t *testing.T) (*Ulagac, string, *repository.ReadingRepository) {
	t.Helper()
	u, koren := cvor(t)
	repo := repository.NewReadingRepository(u.Baza, ledger.New(u.Baza, "proba"))
	var sva []models.Reading
	for kad := zg(2026, 11, 1, 0); kad.Before(zg(2026, 11, 26, 0)); kad = kad.Add(time.Hour) {
		rd := uSluzbenom(kad, 300)
		rd.LevelCm, rd.SirovoCm = new(320), new(300)
		sva = append(sva, rd)
	}
	preuzmi(t, repo, sva...)
	ulozi(t, u, 25)
	return u, koren, repo
}

// vodostajSpoja je vodostaj letve „proba” u spojenom nizu arhive sagrađene iz
// stabla, u trenutku kad, i izvor iz kojeg je došao.
func vodostajSpoja(t *testing.T, koren string, kad time.Time) (v float64, izvor string) {
	t.Helper()
	put := filepath.Join(t.TempDir(), "arhiva.db")
	if _, err := arhiva.Izgradi(koren, put, "proba", nil); err != nil {
		t.Fatal(err)
	}
	a, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := a.QueryRow(`SELECT vrijednost, izvor FROM spoj WHERE letva = 'proba' AND velicina = 'vodostaj' AND korak = 'satni' AND vrijeme = ?`,
		kad.Unix()).Scan(&v, &izvor); err != nil {
		t.Fatal(err)
	}
	return v, izvor
}

// Ispravljeni vodostaj izračunat iz očitanja koje je poslije obrisano kao
// krivo ili je nepouzdano ne stoji u arhivi ispred službenog, ni kad je
// očitanje starije od sati koji se svaki put prepisuju. Očitanje koje je baza
// samo zaboravila ostaje kakvo je bilo, a obrisano koje se vrati vrati se s
// ispravkom. Susjedni sati ostaju ispravljeni.
func TestIspravljenoObrisanogNeUlaziIspredSluzbenog(t *testing.T) {
	kad := zg(2026, 11, 10, 5)
	obrisi := func(u *Ulagac, repo *repository.ReadingRepository) error {
		return repo.Delete(context.Background(), uSluzbenom(kad, 300).ID)
	}
	const sluzbeno, ispravljeno = 305, 320
	for _, x := range []struct {
		ime      string
		makni    func(u *Ulagac, repo *repository.ReadingRepository) error
		vrati    bool
		vodostaj float64
	}{
		{ime: "obrisano", makni: obrisi, vodostaj: sluzbeno},
		{ime: "nepouzdano", makni: func(u *Ulagac, _ *repository.ReadingRepository) error {
			_, err := u.Baza.Exec(`UPDATE readings SET quality = ?, updated_at = ? WHERE id = ?`, models.QualityUncertain,
				zg(2026, 11, 26, 0).UTC(), uSluzbenom(kad, 300).ID.String())
			return err
		}, vodostaj: sluzbeno},
		{ime: "zaboravljeno", makni: func(u *Ulagac, _ *repository.ReadingRepository) error {
			_, err := u.Baza.Exec(`DELETE FROM readings WHERE id = ?`, uSluzbenom(kad, 300).ID.String())
			return err
		}, vodostaj: ispravljeno},
		{ime: "obrisano pa vraćeno", makni: obrisi, vrati: true, vodostaj: ispravljeno},
	} {
		u, koren, repo := ispravljenaSluzbena(t)
		if err := x.makni(u, repo); err != nil {
			t.Fatal(err)
		}
		ulozi(t, u, 26)
		uvezi(t, koren, 8, 12, "vodostaj")
		if x.vrati {
			rd := uSluzbenom(kad, 300)
			rd.LevelCm, rd.SirovoCm, rd.UpdatedAt = new(ispravljeno), new(300), zg(2026, 11, 26, 3).UTC()
			preuzmi(t, repo, rd)
		}
		ulozi(t, u, 27)
		if v, izvor := vodostajSpoja(t, koren, kad); v != x.vodostaj {
			t.Errorf("%s: u spoju je %v (%s), želim %v", x.ime, v, izvor, x.vodostaj)
		}
		if v, izvor := vodostajSpoja(t, koren, kad.Add(time.Hour)); v != ispravljeno {
			t.Errorf("%s: idući sat ima %v (%s), želim %v", x.ime, v, izvor, float64(ispravljeno))
		}
	}
}

// Sat kojem je obrisan samo višak istog izvora ostaje ispravljen. Kad se baza
// ili ispravljeni niz ne daju pročitati, ništa se ne miče, a greška se javi.
func TestIspravljenoOstajeUzDvojnikaIGresku(t *testing.T) {
	kad := zg(2026, 11, 10, 5)
	u, koren, repo := ispravljenaSluzbena(t)
	dvojnik := uSluzbenom(kad, 300)
	dvojnik.ID = uuid.New()
	preuzmi(t, repo, dvojnik)
	if err := repo.Delete(context.Background(), dvojnik.ID); err != nil {
		t.Fatal(err)
	}
	ulozi(t, u, 26)
	sati := func() int { return len(redci(t, koren, "dunav", "proba", "vituki-ispravljeno", "vodostaj")) }
	if n := sati(); n != 25*24 {
		t.Errorf("uz dvojnika je ispravljeno %d sati, želim %d", n, 25*24)
	}
	if err := repo.Delete(context.Background(), uSluzbenom(kad, 300).ID); err != nil {
		t.Fatal(err)
	}
	sve, err := u.maknuta(nil)
	if err != nil {
		t.Fatal(err)
	}
	put, err := filepath.Glob(filepath.Join(koren, "dunav", "proba", "proba_vituki-ispravljeno_vodostaj_satni_*.csv"))
	if err != nil || len(put) != 1 {
		t.Fatalf("datoteke niza: %v %v", put, err)
	}
	dobro, err := os.ReadFile(put[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(put[0], []byte("vrijeme;vodostaj\nnije vrijeme;300\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := u.makniIspravljeneObrisanih(sve); err == nil || !strings.Contains(err.Error(), "letve proba") {
		t.Errorf("nečitljiv niz: %v", err)
	}
	if err := os.WriteFile(put[0], dobro, 0o644); err != nil {
		t.Fatal(err)
	}
	_ = u.Baza.Close() // namjerno zatvorena: čitanje baze mora javiti grešku
	if err := u.makniIspravljeneObrisanih(sve); err == nil || sati() != 25*24 {
		t.Errorf("zatvorena baza: %v, ostalo je %d sati", err, sati())
	}
}
