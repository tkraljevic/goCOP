package peers_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Verzija s popisa za brisanje koja između slaganja popisa i paketnog brisanja
// postane zadnja (npr. jer brisanje kanala ukloni tuđu noviju verziju) ne smije
// biti obrisana.
func TestSazimanjeNeBriseVerzijuKojaJePostalaZadnja(t *testing.T) {
	n := rubniCvorSBazom(t, "laptop-baranja")
	drugi := ledger.New(n.db, "cop-osijek-ured")
	kad := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	kanal := ledger.ChannelFor(ledger.ChannelReadings, 16, 2026)
	l, m := 300, 310
	upis := func(r *ledger.Recorder, id uuid.UUID, cm *int) {
		t.Helper()
		rd := models.Reading{ID: id, StationID: uuid.NewString(), MeasuredAt: kad, LevelCm: cm, Source: models.ReadingSourceManual, Origin: models.ReadingOriginGoCOP, CreatedAt: kad, UpdatedAt: kad}
		if _, err := r.RecordIn(ctxRub, n.db, kanal, repository.EntityReadings, id.String(), rd); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	id := uuid.New()
	upis(n.rec, id, &l)         // upisano ovdje
	upis(drugi, id, &m)         // ispravljeno u uredu
	upis(n.rec, uuid.New(), &l) // da prvo nije zadnji upis ovog računala u kanalu
	broj := func() (k int) {
		if err := n.db.QueryRow(`SELECT COUNT(*) FROM record_versions WHERE entity_id = ?`, id.String()).Scan(&k); err != nil {
			t.Fatal(err)
		}
		return k
	}
	ids, err := n.rec.PopisSazimljivih(ctxRub, n.db, time.Now().Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	prije := broj()
	b := obrisiKanal(t, n, kanal) // brisanje kanala između 2. i 3. koraka
	poslije := broj()
	o, err := n.rec.ObrisiVerzijeUPaketima(ctxRub, ids)
	if err != nil {
		t.Fatalf("ObrisiVerzijeUPaketima: %v", err)
	}
	t.Logf("na popisu %d; verzija zapisa: prije %d, poslije brisanja kanala %d (%+v), poslije sažimanja %d (obrisano %d, %v)", len(ids), prije, poslije, b, broj(), o, err)
	if broj() == 0 {
		t.Errorf("vlastiti zapis nestao je iz knjige")
	}
	if o != 0 {
		t.Errorf("obrisano %d, očekivano 0 jer je verzija postala zadnja", o)
	}
}
