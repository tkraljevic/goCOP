package repository

import (
	"context"
	"database/sql"
	"math/rand/v2"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/db"
	"gocop/internal/ledger"
)

// Prekid paketnog sažimanja na pola (uz provjeru točnog broja obrisanih
// spremljenih paketa) i istodobni prijem na slučajnim povijestima očitanja.

func ocekivanoIzPovijesti(p []oblikZapisaOcitanja) ledger.Version {
	var h []ledger.Version
	for i := len(p) - 1; i >= 0; i-- {
		h = append(h, p[i].v)
	}
	return ocitanjeNaPovrsini(sIstomOznakom(h))
}

func usporediPovijesti(t *testing.T, ctx context.Context, rec *ledger.Recorder, sve [][]oblikZapisaOcitanja, opis string) {
	t.Helper()
	krivo, ostalo := 0, 0
	for _, p := range sve {
		h, err := rec.History(ctx, EntityReadings, p[0].v.EntityID)
		if err != nil {
			t.Fatal(err)
		}
		ostalo += len(h)
		if ocitanjeNaPovrsini(sIstomOznakom(h)).VersionID != ocekivanoIzPovijesti(p).VersionID {
			krivo++
		}
	}
	t.Logf("%s: u knjizi %d verzija, drugi izbor na površini: %d od %d", opis, ostalo, krivo, len(sve))
	if krivo > 0 {
		t.Errorf("%s: izbor se promijenio", opis)
	}
}

func TestSazimanjePrekidIIstodobniPrijem(t *testing.T) {
	n := brojIzOkoline("POVIJESTI", 2000)
	r := rand.New(rand.NewPCG(21, 22))
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = baza.Close() }()
	rec := ledger.New(baza, "a")
	tx, err := baza.Begin()
	if err != nil {
		t.Fatal(err)
	}
	var sve [][]oblikZapisaOcitanja
	var kasne []ledger.Version
	for i := 0; i < n; i++ {
		p := nasumicnaPovijestOcitanja(r, false, true)
		sve = append(sve, p)
		for j, z := range p {
			if i%2 == 1 && j > 0 && r.IntN(2) == 0 {
				kasne = append(kasne, z.v) // stiže tek za vrijeme sažimanja
				continue
			}
			upisiVerzijuOcitanjaTest(t, tx, z.v)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	pozadina := context.Background()
	prazne := sve[:0:0]
	for i, p := range sve {
		if i%2 == 0 {
			prazne = append(prazne, p)
		}
	}
	granica := time.Now().Add(time.Hour)

	// prekid: kontekst istekne usred brisanja, nekoliko puta zaredom; broj
	// obrisanih mora točno odgovarati stvarno obrisanim redcima u bazi.
	for k := 0; k < 3; k++ {
		ctx, odustani := context.WithCancel(pozadina)
		ids, err := popisZaSazimanje(ctx, baza, rec, granica)
		if err != nil {
			t.Fatal(err)
		}
		poc := brojVerzijaUBazi(t, baza)
		gotovo := make(chan struct{})
		go func() {
			defer close(gotovo)
			for brojVerzijaUBazi(t, baza) == poc && len(ids) > 5000 {
				time.Sleep(time.Millisecond)
			}
			odustani()
		}()
		o, err := rec.ObrisiVerzijeUPaketima(ctx, ids)
		<-gotovo
		poslije := brojVerzijaUBazi(t, baza)
		stvarno := int64(poc - poslije)
		t.Logf("prekid %d: za brisanje %d, obrisano %d (u bazi %d), greška: %v", k+1, len(ids), o, stvarno, err)
		if o != stvarno {
			t.Errorf("prekid %d: vraćeno obrisano %d, a u bazi je obrisano %d", k+1, o, stvarno)
		}
		usporediPovijesti(t, pozadina, rec, prazne, "poslije prekida")
	}

	// istodobni prijem ostatka za vrijeme cijelog sažimanja
	gotovo := make(chan error, 1)
	go func() {
		for i := 0; i < len(kasne); i += 200 {
			dio := kasne[i:min(i+200, len(kasne))]
			if _, err := rec.Apply(pozadina, dio); err != nil {
				gotovo <- err
				return
			}
			if err := ApplyVersions(pozadina, baza, rec, dio); err != nil {
				gotovo <- err
				return
			}
		}
		gotovo <- nil
	}()
	for k, kraj := 0, false; !kraj; k++ {
		select {
		case err := <-gotovo:
			if err != nil {
				t.Fatal(err)
			}
			kraj = true
		default:
		}
		o, err := SazmiKnjigu(pozadina, baza, rec, granica)
		if err != nil {
			t.Fatal(err)
		}
		if k < 3 || kraj {
			t.Logf("sažimanje %d uz prijem: obrisano %d", k+1, o)
		}
	}
	usporediPovijesti(t, pozadina, rec, sve, "poslije istodobnog prijema")
}

func brojVerzijaUBazi(t *testing.T, q citacRedaka) (n int) {
	t.Helper()
	err := citajRedove(context.Background(), q, `SELECT COUNT(*) FROM record_versions`, nil, func(rows *sql.Rows) error { return rows.Scan(&n) })
	if err != nil {
		t.Error(err)
	}
	return n
}
