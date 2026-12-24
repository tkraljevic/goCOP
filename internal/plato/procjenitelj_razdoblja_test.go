package plato

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
)

// Kvarovi za dokument (akt, izvješće, list dnevnika): gleda se razdoblje
// dokumenta, pa i kvar koji je prestao; nenaučena letva uči se odmah, a
// kad se ne da naučiti, kvar se ne da provjeriti. Letve i brojevi su
// izmišljeni (probnaBaza).
func TestKvaroviRazdoblja(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	arhiva := probnaArhiva(t, map[string][]Tocka{
		"donji-brod":  godisnjiSvakih(2020, 400, 30, 8, 100),
		"gornji-brod": godisnji(2020, 320, 1, 0),
	})
	// uređaj stoji na 412 od 4 do 23 h, a susjed raste; zatim opet radi
	upisi(t, baza, "d", models.ReadingSourceImport, 0, spoji([]float64{404, 406, 408, 410}, isto(412, 20), od(380, 2, 10))...)
	upisi(t, baza, "g", models.ReadingSourceImport, 0, od(300, 2, 34)...)
	upisi(t, baza, "u", models.ReadingSourceImport, 0, isto(50, 34)...)
	p := Novi(baza, arhiva, nil, nil)
	p.sada = func() time.Time { return sat(33) }

	// prvi poziv uči odmah i ne čeka pozadinu; kvar je prestao, a vidi se
	kv, err := p.KvaroviRazdoblja(ctx, "donji-brod", sat(20), sat(33))
	if err != nil || len(kv) != 1 || kv[0].Cm != 412 || kv[0].Traje || !kv[0].U(sat(20)) || kv[0].U(sat(25)) {
		t.Fatalf("kvarovi %+v %v", kv, err)
	}
	if k, err := p.Stanje(ctx, "donji-brod"); err != nil || k != nil {
		t.Errorf("stanje gleda samo kvar koji traje: %+v %v", k, err)
	}
	// razdoblje bez kvara
	if kv, err := p.KvaroviRazdoblja(ctx, "donji-brod", sat(30), sat(33)); err != nil || len(kv) != 1 {
		// početak se traži dva tjedna unatrag, pa je kvar i dalje na popisu,
		// ali nijedno očitanje razdoblja nije u njemu
		t.Errorf("kratko razdoblje %+v %v", kv, err)
	} else if kv[0].U(sat(30)) {
		t.Errorf("očitanje nakon kvara u kvaru: %+v", kv[0])
	}
	// izuzeta letva nema automatski prepoznatih kvarova
	if kv, err := p.KvaroviRazdoblja(ctx, "ustava-brod", sat(0), sat(33)); err != nil || kv != nil {
		t.Errorf("ustava %+v %v", kv, err)
	}

	// arhiva bez tablice: kvar se ne da provjeriti, i ne pamti se
	pokvarena := probnaArhiva(t, map[string][]Tocka{"donji-brod": godisnji(2020, 400, 1, 0)})
	if _, err := pokvarena.Exec(`DROP TABLE spoj`); err != nil {
		t.Fatal(err)
	}
	p2 := Novi(baza, pokvarena, nil, nil)
	for range 2 {
		if kv, err := p2.KvaroviRazdoblja(ctx, "donji-brod", sat(0), sat(33)); !errors.Is(err, ErrNijeNauceno) || kv != nil {
			t.Errorf("pokvarena arhiva %+v %v", kv, err)
		}
	}

	// računalo bez datoteke arhive ne prepoznaje kvar, kao ni stranica
	nema, err := sql.Open("sqlite", db.SamoZaCitanje(filepath.Join(t.TempDir(), "nema.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nema.Close() })
	if kv, err := Novi(baza, nema, nil, nil).KvaroviRazdoblja(ctx, "donji-brod", sat(0), sat(33)); err != nil || kv != nil {
		t.Errorf("bez arhive %+v %v", kv, err)
	}

	// učenje koje traje dulje: dokument ne čeka, a letva se nauči u pozadini
	p3 := Novi(baza, arhiva, nil, nil)
	p3.ucenjeZaDokument = 20 * time.Millisecond
	p3.uciMu.Lock()
	if _, err := p3.KvaroviRazdoblja(ctx, "donji-brod", sat(0), sat(33)); !errors.Is(err, ErrNijeNauceno) {
		t.Errorf("dugo učenje %v", err)
	}
	p3.uciMu.Unlock()
	for rok := time.Now().Add(5 * time.Second); ; {
		if _, ima := p3.zapamcena(p3.svojstva, "donji-brod"); ima || time.Now().After(rok) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if kv, err := p3.KvaroviRazdoblja(ctx, "donji-brod", sat(0), sat(33)); err != nil || len(kv) != 1 {
		t.Errorf("nakon učenja u pozadini %+v %v", kv, err)
	}
}

// Dugo razdoblje dokumenta gleda se najviše NajdaljeUnatrag od kraja: kvar
// od prije toga nije na popisu, a onaj unutar granice jest.
func TestKvaroviRazdobljaDugogDokumenta(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	arhiva := probnaArhiva(t, map[string][]Tocka{
		"donji-brod":  godisnjiSvakih(2020, 400, 30, 8, 100),
		"gornji-brod": godisnji(2020, 320, 1, 0),
	})
	dana := int(NajdaljeUnatrag/(24*time.Hour)) + 30
	// uređaj dvaput stoji na 412 dok susjed raste: na početku i pri kraju
	for _, h := range []int{0, 24 * dana} {
		upisiNiz(t, baza, "d", h, spoji([]float64{404, 406, 408, 410}, isto(412, 20), od(380, 2, 10))...)
		upisiNiz(t, baza, "g", h, od(300, 2, 34)...)
	}
	p := Novi(baza, arhiva, nil, nil)
	kraj := sat(24*dana + 33)
	p.sada = func() time.Time { return kraj }
	kv, err := p.KvaroviRazdoblja(ctx, "donji-brod", sat(0), kraj)
	if err != nil || len(kv) != 1 || !kv[0].U(sat(24*dana+20)) || kv[0].U(sat(20)) {
		t.Errorf("kvarovi dugog razdoblja: %+v, %v", kv, err)
	}
	// i prvi je kvar, kad je razdoblje dokumenta oko njega
	if kv, err := p.KvaroviRazdoblja(ctx, "donji-brod", sat(0), sat(33)); err != nil || len(kv) != 1 || !kv[0].U(sat(20)) {
		t.Errorf("prvi kvar u svom razdoblju: %+v, %v", kv, err)
	}
}

// Kad se očitanja ne daju pročitati ili korisnik odustane dok se letva uči,
// kvar se ne da provjeriti: vraća se greška, a ne prazan popis kvarova.
func TestKvaroviRazdobljaKadSeNeDajuProvjeriti(t *testing.T) {
	baza := probnaBaza(t)
	arhiva := probnaArhiva(t, map[string][]Tocka{"donji-brod": godisnji(2020, 400, 1, 0)})
	p := Novi(baza, arhiva, nil, nil)
	odustao, odustani := context.WithCancel(context.Background())
	odustani()
	p.uciMu.Lock() // arhivu upravo uči netko drugi
	if kv, err := p.KvaroviRazdoblja(odustao, "donji-brod", sat(0), sat(33)); !errors.Is(err, ErrNijeNauceno) || !errors.Is(err, context.Canceled) || kv != nil {
		t.Errorf("odustajanje: %+v, %v", kv, err)
	}
	p.uciMu.Unlock()

	if _, err := p.Svojstva(context.Background(), "donji-brod"); err != nil {
		t.Fatal(err)
	}
	if _, err := baza.Exec(`ALTER TABLE readings RENAME TO nema_readings`); err != nil {
		t.Fatal(err)
	}
	if kv, err := p.KvaroviRazdoblja(context.Background(), "donji-brod", sat(0), sat(33)); err == nil || errors.Is(err, ErrNijeNauceno) || kv != nil {
		t.Errorf("očitanja se ne daju pročitati: %+v, %v", kv, err)
	}
}
