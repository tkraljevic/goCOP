package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Letva mjerodavna za dva branjena područja: dijelove područja koje nije
// izabrano preglednik ne šalje. Kad se obrazac vrati s greškom, oni opet
// stoje označeni kao na početku, pa se na to područje može prijeći.
func TestVracenAktNudiDijeloveDrugogPodrucja(t *testing.T) {
	o := novaOkolinaObrasca(t)
	o.izvrsi(`INSERT INTO areas (id, sector_id, name, vgi_name) VALUES (2, 'P', 'Drugo područje', 'VGI Drugo')`)
	o.izvrsi(`INSERT INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('P.2.1', 2, 'P', 'rijeka Drugica', '2026-01-01', '2026-01-01')`)
	o.izvrsi(`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES (?, 'P.2.1', ?, '2026-01-01')`, uuid.NewString(), o.letva.ID.String())
	letva := []string{o.letva.ID.String()}
	o.dijelovi("P.2.1",
		models.SectionPart{Seq: 1, Extent: "gornji dio", StationIDs: letva},
		models.SectionPart{Seq: 2, Extent: "donji dio", StationIDs: letva},
	)
	f := o.polja("USPOSTAVA", 1, "P.1.1", "P.1.3")
	f.Set("dionice", "1")
	f.Set("dijelovi", "1")
	f["dio"] = []string{"P.1.3/1"}
	f.Set("podrucje", "1")
	f.Set("vodostaj_rucno", "305,5")
	loc := o.zovi(o.mux, "dežurni", http.MethodPost, "/akti/novi", f).Header().Get("Location")
	if !strings.Contains(loc, "error=") || !strings.Contains(loc, "vraceno=1") {
		t.Fatalf("obrazac se nije vratio s greškom: %s", loc)
	}
	w := o.zovi(o.mux, "dežurni", http.MethodGet, loc, nil)
	if got := oznaceno(w.Body.String()); w.Code != http.StatusOK || strings.TrimSpace(got) != "P.1.1 P.1.3 P.1.3/1 P.2.1/1 P.2.1/2" {
		t.Errorf("označeno u vraćenom obrascu: %d %s", w.Code, got)
	}
}
