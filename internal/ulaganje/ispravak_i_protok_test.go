package ulaganje

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"gocop/internal/arhiva"
	"gocop/internal/db"
	"gocop/internal/models"
)

const idVodograda = "7e2b3c4d-0000-4000-8000-000000000101"

// bazaZaIspravak otvara probnu operativnu bazu s izmišljenom postajom vodograd
// i zadanim umjerenjem.
func bazaZaIspravak(t *testing.T, odsjecak, nagib *float64) *sql.DB {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "gocop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	if _, err := baza.Exec(`INSERT INTO stations (id, code, name, umjerenje_odsjecak, umjerenje_nagib, created_at, updated_at)
		VALUES (?, 'vodograd', 'Vodograd', ?, ?, ?, ?)`,
		idVodograda, odsjecak, nagib, pocetak, pocetak); err != nil {
		t.Fatal(err)
	}
	return baza
}

// stabloVodograda stvara prazno stablo arhive s izmišljenim slivom i letvom.
func stabloVodograda(t *testing.T) (string, string) {
	t.Helper()
	koren := t.TempDir()
	if err := os.MkdirAll(filepath.Join(koren, "rijeka", "vodograd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := arhiva.Upisi(koren, "rijeka", "vodograd", "dojava-proba", "vodostaj", "satni",
		[]arhiva.Redak{{Vrijeme: pocetak.AddDate(0, 0, -20), Vrijednost: 130}}); err != nil {
		t.Fatal(err)
	}
	arh := filepath.Join(t.TempDir(), "arhiva.db")
	if _, err := arhiva.Izgradi(koren, arh, "vodograd", nil); err != nil {
		t.Fatal(err)
	}
	return koren, arh
}

// vrijednostiIzArhive čita spremljene parove (vrijeme, vrijednost) jednog niza.
func vrijednostiIzArhive(t *testing.T, arhPut, letva, izvor, velicina string) map[int64]float64 {
	t.Helper()
	a, err := sql.Open("sqlite", arhPut)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	rows, err := a.Query(`SELECT o.vrijeme, o.vrijednost FROM ocitanja o
		JOIN nizovi n ON n.id = o.niz
		WHERE n.letva = ? AND n.izvor = ? AND n.velicina = ?`, letva, izvor, velicina)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[int64]float64{}
	for rows.Next() {
		var kad int64
		var v float64
		if err := rows.Scan(&kad, &v); err != nil {
			t.Fatal(err)
		}
		out[kad] = v
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Ručno ulaganje za letvu s umjerenjem i ispravkom po ručnom očitanju sprema
// umjerenu vrijednost uređaja u izvorni niz, ispravljeni vodostaj u odvojeni
// ispravljeni niz, preskače protok iz naše krivulje i čuva protok izvora uz
// ispravljeni vodostaj; pospremanje zatim potvrđuje oba niza i briše očitanja.
func TestRucnoUlaganjeRazdvajaIspravakIPreskaceNasProtok(t *testing.T) {
	baza := bazaZaIspravak(t, br(5), br(1))
	koren, arh := stabloVodograda(t)

	t1 := pocetak.Add(1 * time.Hour)
	t2 := pocetak.Add(2 * time.Hour)
	t3 := pocetak.Add(3 * time.Hour)
	t4 := pocetak.Add(4 * time.Hour)
	biljeskaIzvora := models.BiljeskaIspravljenogVodostaja + "285,5 m³/s uz neispravljenu vrijednost uređaja"

	for _, r := range []struct {
		id, metoda, bilj string
		kad              time.Time
		cm, sirovo       any
		protok           any
	}{
		// Uređaj 140 -> umjereno 135, ispravljeno na 158; protok samo iz naše krivulje (ne smije u arhivu)
		{"is1", models.FlowMethodKrivulja, models.BiljeskaNaseKrivulje, t1, 158, 140, 320.0},
		// Uređaj 142 -> umjereno 137, ispravljeno na 160; naša krivulja zamijenila protok izvora 285.5
		{"is2", models.FlowMethodKrivulja, biljeskaIzvora, t2, 160, 142, 330.0},
		// Uređaj 150 -> umjereno 145, bez ispravka po ručnom (ne smije u -ispravljeno)
		{"is3", "", "", t3, 145, 150, nil},
		// Samo protok iz naše krivulje bez vodostaja i temperature -> bez vrijednosti za arhivu
		{"is4", models.FlowMethodKrivulja, models.BiljeskaNaseKrivulje, t4, nil, nil, 250.0},
	} {
		if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, sirovo_cm,
			flow_m3s, flow_method, flow_note, quality, source, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
			uuid.NewSHA1(uuid.NameSpaceOID, []byte(r.id)).String(), idVodograda, r.kad,
			r.cm, r.sirovo, r.protok, r.metoda, r.bilj, models.QualityMeasured,
			models.ReadingSourceAutomatic, pocetak, pocetak); err != nil {
			t.Fatal(err)
		}
	}

	z := Zahtjev{
		Baza: baza, ArhivaPut: arh, Koren: koren, Cvor: "probni",
		Letva: "vodograd", Od: pocetak, Do: pocetak.Add(24 * time.Hour), Izdanje: "2026-09-12",
	}
	ctx := context.Background()
	p, err := Pripremi(ctx, z)
	if err != nil {
		t.Fatal(err)
	}
	if p.Mjereno != 3 || p.Protok != 1 || p.BezVrijednosti != 1 {
		t.Fatalf("pregled: mjereno=%d protok=%d bezVrijednosti=%d; želim 3, 1, 1",
			p.Mjereno, p.Protok, p.BezVrijednosti)
	}
	if _, err := p.Ulozi(ctx, z, nil); err != nil {
		t.Fatal(err)
	}

	mjereno := vrijednostiIzArhive(t, arh, "vodograd", IzvorDojave, "vodostaj")
	if len(mjereno) != 3 || mjereno[t1.Unix()] != 135 || mjereno[t2.Unix()] != 137 || mjereno[t3.Unix()] != 145 {
		t.Errorf("niz uređaja: %v; želim 135, 137, 145", mjereno)
	}
	ispravljeno := vrijednostiIzArhive(t, arh, "vodograd", arhiva.Ispravljeni(IzvorDojave), "vodostaj")
	if len(ispravljeno) != 2 || ispravljeno[t1.Unix()] != 158 || ispravljeno[t2.Unix()] != 160 {
		t.Errorf("ispravljeni niz: %v; želim samo 158 i 160", ispravljeno)
	}
	protoci := vrijednostiIzArhive(t, arh, "vodograd", IzvorDojave, "protok")
	if len(protoci) != 1 || protoci[t2.Unix()] != 285.5 {
		t.Errorf("protoci: %v; želim samo 285.5 iz izvora", protoci)
	}

	// Bilješka iz naše krivulje ne smije završiti među bilješkama protoka.
	var biljeski int
	if err := baza.QueryRow(`SELECT count(*) FROM arhiva_biljeske`).Scan(&biljeski); err != nil {
		t.Fatal(err)
	}
	if biljeski != 0 {
		t.Errorf("spremljeno %d bilješki, a očekuje se 0", biljeski)
	}

	// Pospremanje mora potvrditi vrijednost uređaja, ispravljeni niz i protok izvora.
	ishod, err := Zaboravi(ctx, baza, arh, idVodograda, nil)
	if err != nil {
		t.Fatalf("pospremanje nije prošlo: %v", err)
	}
	if ishod.Obrisano != 3 {
		t.Errorf("obrisano %d očitanja, želim 3", ishod.Obrisano)
	}
	// Četvrto očitanje (samo naš protok bez vodostaja) nije uloženo pa ostaje u bazi.
	var ostalo int
	if err := baza.QueryRow(`SELECT count(*) FROM readings`).Scan(&ostalo); err != nil {
		t.Fatal(err)
	}
	if ostalo != 1 {
		t.Errorf("ostalo %d očitanja, želim 1", ostalo)
	}
}

// Za letvu bez ispravka po ručnom očitanju i bez protoka iz naše krivulje
// ishod ručnog ulaganja i pospremanja ostaje jednak: vodostaj ide samo u
// izvorni niz, izmjereni protok s bilješkom ulazi, a ispravljeni niz ne nastaje.
func TestRucnoUlaganjeBezIspravkaNepromijenjeno(t *testing.T) {
	baza := bazaZaIspravak(t, nil, nil)
	koren, arh := stabloVodograda(t)

	t1 := pocetak.Add(1 * time.Hour)
	t2 := pocetak.Add(2 * time.Hour)
	for _, r := range []struct {
		id     string
		kad    time.Time
		cm     int
		protok any
		metoda string
		bilj   string
	}{
		{"ok1", t1, 210, 415.0, models.FlowMethodADCP, "mjerenje s mosta"},
		{"ok2", t2, 212, nil, "", ""},
	} {
		if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm,
			flow_m3s, flow_method, flow_note, quality, source, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			uuid.NewSHA1(uuid.NameSpaceOID, []byte(r.id)).String(), idVodograda, r.kad,
			r.cm, r.protok, r.metoda, r.bilj, models.QualityMeasured,
			models.ReadingSourceAutomatic, pocetak, pocetak); err != nil {
			t.Fatal(err)
		}
	}

	z := Zahtjev{
		Baza: baza, ArhivaPut: arh, Koren: koren, Cvor: "probni",
		Letva: "vodograd", Od: pocetak, Do: pocetak.Add(24 * time.Hour), Izdanje: "2026-09-12",
	}
	ctx := context.Background()
	p, err := Pripremi(ctx, z)
	if err != nil {
		t.Fatal(err)
	}
	if p.Mjereno != 2 || p.Protok != 1 || p.SBiljeskom != 1 {
		t.Fatalf("pregled: mjereno=%d protok=%d biljeske=%d; želim 2, 1, 1",
			p.Mjereno, p.Protok, p.SBiljeskom)
	}
	if _, err := p.Ulozi(ctx, z, nil); err != nil {
		t.Fatal(err)
	}

	mjereno := vrijednostiIzArhive(t, arh, "vodograd", IzvorDojave, "vodostaj")
	if len(mjereno) != 2 || mjereno[t1.Unix()] != 210 || mjereno[t2.Unix()] != 212 {
		t.Errorf("vodostaji: %v; želim 210 i 212", mjereno)
	}
	if ispravljeno := vrijednostiIzArhive(t, arh, "vodograd", arhiva.Ispravljeni(IzvorDojave), "vodostaj"); len(ispravljeno) != 0 {
		t.Errorf("neočekivani ispravljeni niz: %v", ispravljeno)
	}
	protoci := vrijednostiIzArhive(t, arh, "vodograd", IzvorDojave, "protok")
	if len(protoci) != 1 || protoci[t1.Unix()] != 415.0 {
		t.Errorf("protoci: %v; želim 415", protoci)
	}
	ishod, err := Zaboravi(ctx, baza, arh, idVodograda, nil)
	if err != nil {
		t.Fatalf("pospremanje bez ispravka: %v", err)
	}
	if ishod.Obrisano != 2 {
		t.Errorf("obrisano %d, želim 2", ishod.Obrisano)
	}
}

// Kad brisanje u operativi ne uspije, Zaboravi vraća grešku i ne briše ništa.
func TestZaboraviVracaGreskuPriKvaruBrisanja(t *testing.T) {
	baza := bazaZaIspravak(t, nil, nil)
	koren, arh := stabloVodograda(t)
	t1 := pocetak.Add(1 * time.Hour)
	if _, err := baza.Exec(`INSERT INTO readings (id, station_id, measured_at, level_cm, quality, source, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?)`,
		uuid.NewSHA1(uuid.NameSpaceOID, []byte("kv1")).String(), idVodograda, t1,
		190, models.QualityMeasured, models.ReadingSourceAutomatic, pocetak, pocetak); err != nil {
		t.Fatal(err)
	}
	z := Zahtjev{
		Baza: baza, ArhivaPut: arh, Koren: koren, Cvor: "probni",
		Letva: "vodograd", Od: pocetak, Do: pocetak.Add(24 * time.Hour), Izdanje: "2026-09-12",
	}
	ctx := context.Background()
	p, err := Pripremi(ctx, z)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Ulozi(ctx, z, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`CREATE TRIGGER zabrani_brisanje BEFORE DELETE ON readings BEGIN SELECT RAISE(ABORT, 'kvar brisanja'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := Zaboravi(ctx, baza, arh, idVodograda, nil); err == nil {
		t.Fatal("očekivana je greška kad brisanje ne uspije")
	}
}
