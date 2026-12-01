package repository

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Adresa ispostave te adresa, telefon i e-pošta podcentra putuju s
// branjenim područjem kao svako novo polje: drugi čvor ih dobije, stariji
// program koji ih ne zna pri izmjeni područja ih ne briše, a zapis bez njih
// (iz starijeg programa) primjenjuje se bez greške. Adrese su izmišljene.

// poljaIspostave su JSON polja koja je dobilo branjeno područje
var poljaIspostave = []string{"vgi_address", "subcenter_address", "subcenter_phone", "subcenter_email"}

// podrucjeStaro je branjeno područje kako ga zna program bez polja ispostave
type podrucjeStaro struct {
	ID        int    `json:"id"`
	SectorID  string `json:"sector_id"`
	Name      string `json:"name"`
	VgiName   string `json:"vgi_name"`
	Subcenter string `json:"subcenter"`
	VgiPhone  string `json:"vgi_phone,omitempty"`
}

func podrucjeNa(t *testing.T, n *cvor, id int) *models.Area {
	t.Helper()
	a, err := NewOrgRepository(n.db, n.rec).GetArea(ctxRaz, id)
	nuzno(t, err)
	if a == nil {
		t.Fatalf("područja %d nema na čvoru %s", id, n.ime)
	}
	return a
}

func TestIspostavaIPodcentarPutujuRazmjenom(t *testing.T) {
	a, b := noviCvor(t, "ured"), noviCvor(t, "stari")
	p := &models.Area{ID: 18, SectorID: "B", Name: "Mali sliv Primjerica", VgiName: "VGI Primjerica, Probnovo", Subcenter: "Podcentar Probnovo",
		VgiAddress: "Ulica izmišljena 9, 31999 Probnovo", SubcenterAddress: "Nasipska 7, 31999 Probnovo",
		SubcenterPhone: "031/111-222", SubcenterEmail: "podcentar@primjer.test"}
	nuzno(t, NewOrgRepository(a.db, a.rec).SaveArea(ctxRaz, p))
	posalji(t, a, b)
	if na := podrucjeNa(t, b, 18); *na != *p {
		t.Fatalf("područje na drugom čvoru:\n dobio %+v\n  želi %+v", *na, *p)
	}

	// stariji program uredi naziv oblikom koji zna; knjiga prepiše polja
	// koja ne poznaje, pa ih nova verzija i dalje nosi
	tx, err := b.db.Begin()
	nuzno(t, err)
	_, err = b.rec.Record(ctxRaz, tx, EntityAreas, "18", podrucjeStaro{ID: 18, SectorID: "B", Name: "Mali sliv Primjerica (stari čvor)",
		VgiName: p.VgiName, Subcenter: p.Subcenter})
	nuzno(t, err)
	nuzno(t, tx.Commit())
	top, err := b.rec.Latest(ctxRaz, EntityAreas, "18")
	nuzno(t, err)
	var m map[string]json.RawMessage
	nuzno(t, json.Unmarshal(top.Payload, &m))
	for _, polje := range poljaIspostave {
		if len(m[polje]) == 0 {
			t.Fatalf("stari čvor izgubio je %s: %s", polje, mapaUTekst(m))
		}
	}
	posalji(t, b, a)
	na := podrucjeNa(t, a, 18)
	zeli := *p
	zeli.Name = "Mali sliv Primjerica (stari čvor)"
	if *na != zeli {
		t.Fatalf("izmjena sa starog čvora:\n dobio %+v\n  želi %+v", *na, zeli)
	}
}

// Zapis područja bez novih polja, kakav piše stariji program, primjenjuje
// se bez greške, a područje ostaje bez adresa ispostave i podcentra
func TestStariZapisPodrucjaBezIspostave(t *testing.T) {
	b := noviCvor(t, "server")
	stara := func(ime string) ledger.Version {
		tijelo, err := json.Marshal(podrucjeStaro{ID: 19, SectorID: "B", Name: ime, VgiName: "VGI Probna, Primjerovo"})
		nuzno(t, err)
		return ledger.Version{VersionID: uuid.Must(uuid.NewV7()).String(), Entity: EntityAreas, EntityID: strconv.Itoa(19),
			NodeID: "stari", Payload: tijelo, CreatedAt: time.Now().UTC(), SchemaVersion: ledger.SchemaVersion}
	}
	primi(t, b, []ledger.Version{stara("Mali sliv Probna")})
	if na := podrucjeNa(t, b, 19); na.Name != "Mali sliv Probna" || na.VgiAddress != "" || na.SubcenterAddress != "" || na.SubcenterPhone != "" || na.SubcenterEmail != "" {
		t.Fatalf("stari zapis na novom čvoru: %+v", *na)
	}
}
