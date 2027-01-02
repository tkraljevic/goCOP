package repository

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Mjerenja sažimanja i upita na velikoj izmišljenoj bazi (700 tisuća verzija).
// U redovnom pokretanju testova preskaču se jer traže varijablu okoline BAZA.

func mjerenjeOznaka(r *rand.Rand, t time.Time) string {
	id := uuid.New()
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(t.UnixMilli()))
	copy(id[:6], b[2:])
	id[6] = 0x70 | byte(r.IntN(16))
	return id.String()
}

// izmisljeneVerzijeOcitanja slaže verzije za n očitanja: preuzeto, ispravci
// programa i brisanja osoba. Uz sPoljemProgram ispravci nose JSON polje program.
func izmisljeneVerzijeOcitanja(n, dana int, sPoljemProgram bool, daj func(ledger.Version)) {
	r := rand.New(rand.NewPCG(3, 5))
	sad := time.Now().UTC()
	letve := make([]string, 60)
	for i := range letve {
		letve[i] = uuid.New().String()
	}
	for i := 0; i < n; i++ {
		kad := sad.Add(-time.Duration(r.IntN(dana*24*60)) * time.Minute).Add(-3 * time.Hour)
		cm := 100 + r.IntN(400)
		temp := 11.5
		rd := models.Reading{ID: uuid.New(), StationID: letve[i%60], MeasuredAt: kad, LevelCm: &cm, TempC: &temp, Source: models.ReadingSourceImport,
			Origin: "hdv.voda.hr", SourceRef: "izmisljeno/letva/" + strconv.Itoa(i%60), CreatedAt: kad, UpdatedAt: kad}
		kanal := "ocitanja/" + strconv.Itoa(14+i%4) + "/" + strconv.Itoa(kad.Year())
		prije, t := "", kad
		pisi := func(cvor string, arh, jeProgram bool, iza time.Duration) {
			t = t.Add(iza)
			rd.UpdatedAt = t
			if jeProgram && sPoljemProgram {
				rd.Program = &models.UpisPrograma{Kad: t}
			} else {
				rd.Program = nil
			}
			p, err := json.Marshal(rd)
			if err != nil {
				panic(err)
			}
			v := ledger.Version{VersionID: mjerenjeOznaka(r, t), Entity: EntityReadings, EntityID: rd.ID.String(), NodeID: cvor, Supersedes: prije,
				Archived: arh, Payload: p, CreatedAt: t, SchemaVersion: 1, Channel: kanal}
			daj(v)
			prije = v.VersionID
		}
		pisi("cop", false, false, 0)
		x := r.IntN(1000)
		p0 := prije
		if x < 10 { // 1 %: osoba na drugom računalu obriše, cop ne zna
			pisi("ured", true, false, time.Minute)
			prije = p0
		}
		if x < 400 {
			s, v := cm, cm-42
			rd.LevelCm, rd.SirovoCm = &v, &s
			pisi("cop", false, true, 2*time.Minute)
			if x < 150 {
				w := cm + 15
				rd.LevelCm = &w
				pisi("cop", false, true, 2*time.Minute)
			}
		}
	}
}

func otvoriMjerenuBazu(t *testing.T, put string) (*sql.DB, *ledger.Recorder) {
	t.Helper()
	baza, err := db.OpenDB(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = baza.Close() })
	return baza, ledger.New(baza, "cop")
}

func kopirajDatoteku(t *testing.T, iz, u string) {
	t.Helper()
	a, err := os.Open(iz)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	b, err := os.Create(u)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(b, a); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestMjerenjeGradiKnjigu upiše knjigu od približno BROJ očitanja u datoteku BAZA.
func TestMjerenjeGradiKnjigu(t *testing.T) {
	put := os.Getenv("BAZA")
	if put == "" {
		t.Skip()
	}
	n := brojIzOkoline("BROJ", 450000)
	sProgram := os.Getenv("S_PROGRAMOM") != ""
	ukloniDatoteku(put)
	pr, err := db.BazaIzPredloska(put)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pr.Close() }()
	tx, err := pr.Begin()
	if err != nil {
		t.Fatal(err)
	}
	st, err := tx.Prepare(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel) VALUES (?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		t.Fatal(err)
	}
	k := 0
	izmisljeneVerzijeOcitanja(n, 400, sProgram, func(v ledger.Version) {
		k++
		a := 0
		if v.Archived {
			a = 1
		}
		if _, err := st.Exec(v.VersionID, v.Entity, v.EntityID, v.NodeID, v.Supersedes, a, string(v.Payload), v.CreatedAt, 1, v.Channel); err != nil {
			t.Fatal(err)
		}
	})
	_ = st.Close()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := pr.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	t.Logf("verzija: %d (s poljem program: %v)", k, sProgram)
}

// TestMjerenjeSazimanjeDrziBravu mjeri koliko dugo drugi upis čeka dok traje
// sažimanje i koliko traje ZaSazimanje (otvaranje stranice Održavanje baze).
func TestMjerenjeSazimanjeDrziBravu(t *testing.T) {
	iz := os.Getenv("BAZA")
	if iz == "" {
		t.Skip()
	}
	ctx := context.Background()
	put := filepath.Join(filepath.Dir(iz), "mjeri.db")
	for _, x := range []string{"", "-wal", "-shm"} {
		ukloniDatoteku(put + x)
	}
	kopirajDatoteku(t, iz, put)
	defer func() {
		for _, x := range []string{"", "-wal", "-shm"} {
			ukloniDatoteku(put + x)
		}
	}()
	baza, rec := otvoriMjerenuBazu(t, put)
	p := time.Now()
	nPrije, err := ZaSazimanje(ctx, baza, rec, time.Now().AddDate(0, 0, -90))
	t.Logf("ZaSazimanje (prije sažimanja): %s, %d (%v)", time.Since(p).Round(time.Millisecond), nPrije, err)
	if os.Getenv("SAMO_ZASAZIMANJE") != "" {
		return
	}
	repo := NewReadingRepository(baza, rec)
	for krug, ime := range []string{"prvo sažimanje", "ponovljeno sažimanje"} {
		stop := make(chan struct{})
		var wg sync.WaitGroup
		var trajanja []time.Duration
		var greske []string
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				case <-time.After(100 * time.Millisecond):
				}
				cm := 200
				p := time.Now()
				err := repo.Create(ctx, &models.Reading{StationID: uuid.NewString(), MeasuredAt: time.Now().UTC().Add(-time.Hour), LevelCm: &cm,
					Source: models.ReadingSourceManual, Origin: models.ReadingOriginGoCOP, Observer: "Izmišljena Osoba"})
				trajanja = append(trajanja, time.Since(p))
				if err != nil {
					greske = append(greske, time.Since(p).Round(time.Millisecond).String()+": "+err.Error())
				}
			}
		}()
		time.Sleep(400 * time.Millisecond)
		p := time.Now()
		n, err := SazmiKnjigu(ctx, baza, rec, time.Now().AddDate(0, 0, -90))
		ukupno := time.Since(p)
		close(stop)
		wg.Wait()
		sort.Slice(trajanja, func(i, j int) bool { return trajanja[i] > trajanja[j] })
		g := ""
		if len(greske) > 0 {
			g = greske[0]
		}
		naj := time.Duration(0)
		if len(trajanja) > 0 {
			naj = trajanja[0]
		}
		t.Logf("%d. %s: %s, obrisano %d (greška %v); upisa operatera %d, najdulje čekanje %s, odbijeno %d; %s",
			krug+1, ime, ukupno.Round(time.Millisecond), n, err, len(trajanja), naj.Round(time.Millisecond), len(greske), g)
	}
	p = time.Now()
	nPoslije, err := ZaSazimanje(ctx, baza, rec, time.Now().AddDate(0, 0, -90))
	t.Logf("ZaSazimanje (poslije sažimanja): %s, %d (%v)", time.Since(p).Round(time.Millisecond), nPoslije, err)
}

// TestUpitKandidataOcitanja mjeri upitKandidataSazimanjaOcitanja i provjeru po
// zapisu na zadanoj bazi BAZA.
func TestUpitKandidataOcitanja(t *testing.T) {
	iz := os.Getenv("BAZA")
	if iz == "" {
		t.Skip()
	}
	ctx := context.Background()
	baza, _ := otvoriMjerenuBazu(t, filepath.Clean(iz))
	for k := 0; k < 2; k++ {
		p := time.Now()
		n := 0
		rows, err := baza.QueryContext(ctx, upitKandidataSazimanjaOcitanja)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			n++
		}
		_ = rows.Close()
		a := time.Since(p)
		p = time.Now()
		c, err := ocitanjaZaCuvanje(ctx, baza)
		t.Logf("upit %s (%d kandidata); s provjerom %s (čuva %d, %v)", a.Round(time.Millisecond), n, time.Since(p).Round(time.Millisecond), len(c), err)
	}
}
