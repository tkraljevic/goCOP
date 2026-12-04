package main

// Noćno sažimanje baza (plan optimizacije diska, korak 7): glavna baza i
// baza prognoza sažmu se same kad je u njima prazno barem četvrtina
// (db.TrebaSazeti), noću i izvan obrane. Dok traje sažimanje, upis u tu
// bazu čeka, pa se bira doba kad se najmanje radi: od 4:30 do 4:55, i ne
// u subotu, kad noću radi tjedna priprema modela.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gocop/internal/db"
	"gocop/internal/disk"
	"gocop/internal/models"
	"gocop/internal/potrosnja"
	"gocop/internal/prognoza"
)

// bazaZaSazimanje je jedna baza koju noćno sažimanje gleda
type bazaZaSazimanje struct {
	ime  string
	put  string
	baza *sql.DB
}

// nocnoSazimanje skuplja baze i provjere; testovi ih zamjenjuju
type nocnoSazimanje struct {
	baze        []bazaZaSazimanje
	trajeObrana func(time.Time) (bool, error)
	slobodno    func(put string) (uint64, error) // slobodno na disku mape
	treba       func(db.Zauzece) bool            // db.Zauzece.TrebaSazeti; testovi sažimaju i malu bazu

	mu  sync.Mutex
	dan string // dan zadnjeg pregleda
}

// uProzoru: noćni termin sažimanja po našem vremenu, osim subote
func uProzoru(sad time.Time) bool {
	l := sad.In(models.Zagreb)
	minuta := l.Hour()*60 + l.Minute()
	return l.Weekday() != time.Saturday && minuta >= 4*60+30 && minuta < 4*60+55
}

// jednomNocu pregleda baze jednom u noćnom terminu, ako ne traje obrana
func (n *nocnoSazimanje) jednomNocu(ctx context.Context, sad time.Time) {
	dan := sad.In(models.Zagreb).Format(time.DateOnly)
	n.mu.Lock()
	defer n.mu.Unlock()
	if !uProzoru(sad) || n.dan == dan {
		return
	}
	n.dan = dan
	traje, err := n.trajeObrana(sad)
	if err != nil || traje {
		if err != nil {
			log.Printf("sažimanje baza: %v", err)
		}
		return
	}
	potrosnja.Radi(ctx, potrosnja.SazimanjeBaza, func(ctx context.Context) {
		for _, b := range n.baze {
			n.sazmi(ctx, b)
		}
	})
}

// sazmi sažme bazu kad treba i kad na disku ima mjesta; ishod ide u
// dnevnik programa
func (n *nocnoSazimanje) sazmi(ctx context.Context, b bazaZaSazimanje) {
	z, err := db.ZauzeceBaze(ctx, b.baza)
	if err != nil || !n.treba(z) {
		if err != nil {
			log.Printf("sažimanje baza, %s: %v", b.ime, err)
		}
		return
	}
	slobodno, err := n.slobodno(filepath.Dir(b.put))
	if err != nil || slobodno < z.PotrebnoMjesta() {
		log.Printf("sažimanje baza, %s: na disku nema dovoljno mjesta (treba %d MB, slobodno %d MB, %v)",
			b.ime, z.PotrebnoMjesta()>>20, slobodno>>20, err)
		return
	}
	pocetak := time.Now()
	err = db.Sazmi(ctx, b.baza)
	if err != nil && !errors.Is(err, db.ErrDnevnikNijeSkracen) {
		log.Printf("sažimanje baza, %s: %v", b.ime, err)
		return
	}
	log.Printf("sažimanje baza, %s: %d MB → %d MB za %s%s", b.ime, z.Ukupno>>20, (z.Ukupno-z.Prazno)>>20,
		time.Since(pocetak).Round(time.Second), napomenaDnevnika(b.put, err))
}

// napomenaDnevnika dopuni redak o sažimanju kad dnevnik (-wal) nije
// skraćen, s njegovom veličinom: prostor koji je sažimanje oslobodilo tada
// drži dnevnik.
func napomenaDnevnika(put string, err error) string {
	if !errors.Is(err, db.ErrDnevnikNijeSkracen) {
		return ""
	}
	if fi, errS := os.Stat(put + "-wal"); errS == nil {
		return fmt.Sprintf("; %v, %s-wal ostaje %d MB", err, filepath.Base(put), fi.Size()>>20)
	}
	return fmt.Sprintf("; %v", err)
}

// novoNocnoSazimanje veže sažimanje na glavnu bazu i bazu prognoza
func novoNocnoSazimanje(glavna *sql.DB, glavnaPut string, pb *sql.DB, prognozePut string) *nocnoSazimanje {
	return &nocnoSazimanje{
		baze: []bazaZaSazimanje{{"glavna baza", glavnaPut, glavna}, {"baza prognoza", prognozePut, pb}},
		trajeObrana: func(sad time.Time) (bool, error) {
			return prognoza.TrajeObrana(pb, sad)
		},
		slobodno: func(put string) (uint64, error) {
			m, err := disk.Sustav{}.Izmjeri(put)
			return m.Slobodno, err
		},
		treba: db.Zauzece.TrebaSazeti,
	}
}

// razmakSazimanja: koliko se često gleda je li noćni termin; termin traje
// 25 minuta, pa ga desetminutni razmak ne promaši
var razmakSazimanja = 10 * time.Minute

// pokreniNocnoSazimanje vrti sažimanje u pozadini dok se program ne ugasi
func pokreniNocnoSazimanje(ctx context.Context, n *nocnoSazimanje) {
	t := time.NewTicker(razmakSazimanja)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case sad := <-t.C:
			n.jednomNocu(ctx, sad)
		}
	}
}
