package web

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Nacrt prijave uređivan na dva računala prije razmjene zadržava kasniji
// tekst na površini, a autoru na pregledu i na obrascu uređivanja pokazuje
// upozorenje s ranijim tekstom i fotografijama. Spremanjem nacrta upozorenje
// nestaje. Greška čitanja knjige ne curi SQL nego pokazuje kratku poruku.
func TestPrijavaSukobNacrtaNaStranicama(t *testing.T) {
	k := noveKarticePrijave(t)
	id := k.noviNacrt()
	ctx := context.Background()

	// Zabilježi prvu verziju nacrta pa ubaci dvije paralelne izmjene s dva
	// različita računala nad istom prethodnicom (kao nakon razmjene).
	povijest, err := k.rec.History(ctx, repository.EntityPrijave, id)
	if err != nil || len(povijest) != 1 {
		t.Fatalf("početna povijest nacrta: %v (%d)", err, len(povijest))
	}
	v1 := povijest[0]
	var osnova models.PrijavaSTerena
	if err := json.Unmarshal(v1.Payload, &osnova); err != nil {
		t.Fatal(err)
	}

	tUred := osnova.UpdatedAt.Add(time.Minute)
	pUred := osnova
	pUred.Naslov = "Rampa na kanalu"
	pUred.Opis = "Stariji opis s ureda\nu dva retka"
	pUred.Slike = []models.SlikaPrijave{{ID: "sl-1", Naziv: "rampa-ured.jpg", Sirina: 800, Visina: 600, Bajtova: 1024}}
	pUred.UpdatedAt = tUred
	bUred, err := json.Marshal(pUred)
	if err != nil {
		t.Fatal(err)
	}

	tTeren := osnova.UpdatedAt.Add(2 * time.Minute)
	pTeren := osnova
	pTeren.Naslov = "Oštećena rampa"
	pTeren.Opis = "Kasniji opis s terena"
	pTeren.UpdatedAt = tTeren
	bTeren, err := json.Marshal(pTeren)
	if err != nil {
		t.Fatal(err)
	}

	id2 := uuid.Must(uuid.NewV7()).String()
	for id2 <= v1.VersionID {
		id2 = uuid.Must(uuid.NewV7()).String()
	}
	id3 := uuid.Must(uuid.NewV7()).String()
	for id3 <= id2 {
		id3 = uuid.Must(uuid.NewV7()).String()
	}
	v2 := ledger.Version{
		VersionID: id2,
		Entity:    repository.EntityPrijave, EntityID: id,
		NodeID: "ured-proba", Supersedes: v1.VersionID,
		Payload: bUred, CreatedAt: tUred, SchemaVersion: 1, Channel: v1.Channel,
	}
	v3 := ledger.Version{
		VersionID: id3,
		Entity:    repository.EntityPrijave, EntityID: id,
		NodeID: "teren-proba", Supersedes: v1.VersionID,
		Payload: bTeren, CreatedAt: tTeren, SchemaVersion: 1, Channel: v1.Channel,
	}
	for _, v := range []ledger.Version{v2, v3} {
		if _, err := k.baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
			VALUES (?, ?, ?, ?, ?, 0, ?, ?, ?, ?)`,
			v.VersionID, v.Entity, v.EntityID, v.NodeID, v.Supersedes, string(v.Payload), v.CreatedAt, v.SchemaVersion, v.Channel); err != nil {
			t.Fatal(err)
		}
	}
	if err := repository.ApplyVersions(ctx, k.baza, k.rec, []ledger.Version{v2, v3}); err != nil {
		t.Fatalf("ApplyVersions: %v", err)
	}

	// Ishod razmjene ostaje isti: na površini je kasniji tekst s terena.
	if got := k.nacrt(id); got.Opis != "Kasniji opis s terena" {
		t.Fatalf("površina se ne smije mijenjati: %q", got.Opis)
	}

	// Obje stranice nacrta pokazuju upozorenje s ranijim tekstom i fotografijom.
	for _, put := range []string{"/prijave/" + id, "/prijave/" + id + "/uredi"} {
		w := k.zovi(t, k.vodocuvar, http.MethodGet, put, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status %d", put, w.Code)
		}
		tijelo := w.Body.String()
		for _, mora := range []string{
			"uređivan i na drugom računalu",
			"upozorenje tada nestaje",
			"ured-proba",
			"Rampa na kanalu",
			"Stariji opis s ureda\nu dva retka",
			"rampa-ured.jpg",
		} {
			if !strings.Contains(tijelo, mora) {
				t.Errorf("%s ne sadrži %q", put, mora)
			}
		}
	}

	// Spremanjem nacrta upozorenje nestaje na obje stranice.
	_, polja := k.otvori("/prijave/"+id+"/uredi", "/prijave")
	polja.Set("opis", "Kasniji opis s terena + prepisani stariji opis")
	kamo, upit := k.spremi(polja)
	if kamo.Path != "/prijave/"+id || upit.Get("error") != "" {
		t.Fatalf("spremanje nakon sukoba: %s %v", kamo, upit)
	}
	for _, put := range []string{"/prijave/" + id, "/prijave/" + id + "/uredi"} {
		w := k.zovi(t, k.vodocuvar, http.MethodGet, put, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s nakon spremanja: status %d", put, w.Code)
		}
		tijelo := w.Body.String()
		if strings.Contains(tijelo, "uređivan i na drugom računalu") || strings.Contains(tijelo, "Stariji opis s ureda") {
			t.Errorf("%s još pokazuje upozorenje nakon spremanja", put)
		}
	}

	// Kvar čitanja knjige verzija ne ruši stranicu i ne curi SQL grešku.
	if _, err := k.baza.Exec(`DROP TABLE record_versions`); err != nil {
		t.Fatal(err)
	}
	dnevnik := hvatajDnevnik(t)
	for _, put := range []string{"/prijave/" + id, "/prijave/" + id + "/uredi"} {
		w := k.zovi(t, k.vodocuvar, http.MethodGet, put, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s uz kvar knjige: status %d", put, w.Code)
		}
		tijelo := w.Body.String()
		if !strings.Contains(tijelo, "Program trenutačno nije mogao provjeriti") {
			t.Errorf("%s uz kvar knjige nema poruku o nečitljivosti", put)
		}
		if strings.Contains(tijelo, "no such table") {
			t.Errorf("%s curi SQL grešku korisniku", put)
		}
	}
	if !strings.Contains(dnevnik.String(), "provjera nezavisnih izmjena") {
		t.Errorf("greška čitanja sukoba nije zapisana u dnevnik programa: %q", dnevnik.String())
	}
}
