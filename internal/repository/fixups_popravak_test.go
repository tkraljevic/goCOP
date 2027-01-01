package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"

	"github.com/google/uuid"
)

// cvorSEpizodom je čvor s dionicom B.16.1 i jednom epizodom utvrđenom iz
// očitanja, bez osnove — kakve su bile prije nego što je epizoda znala za prag
func cvorSEpizodom(t *testing.T, ime string) (*cvorZaRazmjenu, *models.DefenseEpisode) {
	t.Helper()
	c := noviCvorZaRazmjenu(t, ime)
	ctx := context.Background()
	if err := NewSectionRepository(c.db, c.rec).SaveSection(ctx,
		&models.Section{Code: "B.16.1", AreaID: 16, SectorID: "B", Description: "probna"}); err != nil {
		t.Fatal(err)
	}
	e := novaEpizoda(t, c)
	return c, e
}

func novaEpizoda(t *testing.T, c *cvorZaRazmjenu) *models.DefenseEpisode {
	t.Helper()
	e := &models.DefenseEpisode{SectionCode: "B.16.1", StartedAt: time.Date(2013, 3, 1, 6, 0, 0, 0, time.UTC),
		Phase: models.PhaseRegular, Origin: models.EpisodeFromReadings}
	if err := NewEpisodeRepository(c.db, c.rec).SaveEpisode(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	return e
}

func brojVerzija(t *testing.T, c *cvorZaRazmjenu, entity, id string) int {
	t.Helper()
	h, err := c.rec.History(context.Background(), entity, id)
	if err != nil {
		t.Fatal(err)
	}
	return len(h)
}

// popravi u transakciji, kao što to radi RunFixups
func popraviUTx(t *testing.T, c *cvorZaRazmjenu, entity, id string, f func(map[string]json.RawMessage) (bool, error)) (bool, error) {
	t.Helper()
	ctx := context.Background()
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	ok, err := popraviZapis(ctx, tx, c.rec, entity, id, f)
	if err != nil {
		return ok, err
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return ok, nil
}

// Popravak koji ne promijeni sadržaj ne piše verziju, i kad vrati da je
// nešto mijenjao, i kad JSON napiše drukčijim redom
func TestPopraviZapisBezPromjeneNePise(t *testing.T) {
	c, e := cvorSEpizodom(t, "a")
	id := e.ID.String()
	ok, err := popraviUTx(t, c, EntityEpisodes, id, func(m map[string]json.RawMessage) (bool, error) {
		m["phase"] = json.RawMessage(` "` + string(models.PhaseRegular) + `" `)
		return true, nil
	})
	if err != nil || ok {
		t.Fatalf("popravak bez promjene: %v, %v", ok, err)
	}
	if n := brojVerzija(t, c, EntityEpisodes, id); n != 1 {
		t.Errorf("verzija: %d, očekivana 1", n)
	}
	// i popravak koji kaže da nema što
	ok, err = popraviUTx(t, c, EntityEpisodes, id, func(map[string]json.RawMessage) (bool, error) { return false, nil })
	if err != nil || ok || brojVerzija(t, c, EntityEpisodes, id) != 1 {
		t.Errorf("popravak bez posla upisao je verziju: %v, %v", ok, err)
	}
}

// Popravak koji promijeni sadržaj piše točno jednu verziju, a površina je
// nakon njega jednaka knjizi
func TestPopraviZapisPiseJednuVerzijuIOsvjezavaPovrsinu(t *testing.T) {
	c, e := cvorSEpizodom(t, "a")
	id := e.ID.String()
	napomena := func(m map[string]json.RawMessage) (bool, error) {
		m["note"] = json.RawMessage(`"rekonstruirano"`)
		return true, nil
	}
	ok, err := popraviUTx(t, c, EntityEpisodes, id, napomena)
	if err != nil || !ok {
		t.Fatalf("popravak: %v, %v", ok, err)
	}
	if n := brojVerzija(t, c, EntityEpisodes, id); n != 2 {
		t.Errorf("verzija: %d, očekivane 2", n)
	}
	var note string
	if err := c.db.QueryRow(`SELECT note FROM defense_episodes WHERE id = ?`, id).Scan(&note); err != nil {
		t.Fatal(err)
	}
	if note != "rekonstruirano" {
		t.Errorf("površina nije osvježena: %q", note)
	}
	// drugi prolaz istog popravka nema što mijenjati
	if ok, err := popraviUTx(t, c, EntityEpisodes, id, napomena); err != nil || ok {
		t.Errorf("ponovljeni popravak: %v, %v", ok, err)
	}
	if n := brojVerzija(t, c, EntityEpisodes, id); n != 2 {
		t.Errorf("ponovljeni popravak upisao je verziju: %d", n)
	}
}

// Polja koja je u zapis dodao noviji program ostaju i nakon popravka
func TestPopraviZapisCuvaNepoznataPolja(t *testing.T) {
	ctx := context.Background()
	c, e := cvorSEpizodom(t, "a")
	id := e.ID.String()
	top, err := c.rec.Latest(ctx, EntityEpisodes, id)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(top.Payload, &m); err != nil {
		t.Fatal(err)
	}
	m["novo_polje"] = json.RawMessage(`{"razina":3}`)
	tijelo, _ := json.Marshal(m)
	vid, _ := uuid.NewV7()
	if _, err := c.rec.Apply(ctx, []ledger.Version{{VersionID: vid.String(), Entity: EntityEpisodes, EntityID: id,
		NodeID: "noviji", Supersedes: top.VersionID, Payload: tijelo, CreatedAt: time.Now(), SchemaVersion: 1}}); err != nil {
		t.Fatal(err)
	}

	ok, err := popraviUTx(t, c, EntityEpisodes, id, func(m map[string]json.RawMessage) (bool, error) {
		m["note"] = json.RawMessage(`"rekonstruirano"`)
		return true, nil
	})
	if err != nil || !ok {
		t.Fatalf("popravak: %v, %v", ok, err)
	}
	novi, err := c.rec.Latest(ctx, EntityEpisodes, id)
	if err != nil {
		t.Fatal(err)
	}
	var poslije map[string]json.RawMessage
	if err := json.Unmarshal(novi.Payload, &poslije); err != nil {
		t.Fatal(err)
	}
	if string(poslije["novo_polje"]) != `{"razina":3}` {
		t.Errorf("nepoznato polje izgubljeno: %s", novi.Payload)
	}
	if string(poslije["note"]) != `"rekonstruirano"` {
		t.Errorf("popravak nije upisan: %s", novi.Payload)
	}
}

// Popravak osnove praga: epizoda dobiva osnovu PRAG i prag u trenutku
// početka, bez satnog updated_at u tijelu — pa čvor koji je verziju već
// primio od drugoga ne piše svoju
func TestPopravakOsnovePragaJednaVerzijaUMrezi(t *testing.T) {
	ctx := context.Background()
	a, e := cvorSEpizodom(t, "a")
	id := e.ID.String()
	prije, err := a.rec.Latest(ctx, EntityEpisodes, id)
	if err != nil {
		t.Fatal(err)
	}
	b := noviCvorZaRazmjenu(t, "b")
	a.posalji(t, b, "")

	if err := RunFixups(ctx, a.db, a.rec); err != nil {
		t.Fatal(err)
	}
	poslije, err := a.rec.Latest(ctx, EntityEpisodes, id)
	if err != nil {
		t.Fatal(err)
	}
	var p models.DefenseEpisode
	if err := json.Unmarshal(poslije.Payload, &p); err != nil {
		t.Fatal(err)
	}
	var stari models.DefenseEpisode
	json.Unmarshal(prije.Payload, &stari)
	if p.Basis != models.BasisThreshold || p.ThresholdAt == nil || !p.ThresholdAt.Equal(p.StartedAt) {
		t.Errorf("osnova %q, prag %v", p.Basis, p.ThresholdAt)
	}
	if !p.UpdatedAt.Equal(stari.UpdatedAt) {
		t.Errorf("popravak je promijenio updated_at: %v → %v", stari.UpdatedAt, p.UpdatedAt)
	}
	var basis string
	var prag *time.Time
	if err := a.db.QueryRow(`SELECT basis, threshold_at FROM defense_episodes WHERE id = ?`, id).Scan(&basis, &prag); err != nil {
		t.Fatal(err)
	}
	if basis != models.BasisThreshold || prag == nil || !prag.Equal(e.StartedAt) {
		t.Errorf("površina: osnova %q, prag %v", basis, prag)
	}

	// drugi čvor primi popravljenu verziju prije svog popravka
	a.posalji(t, b, "")
	if err := RunFixups(ctx, b.db, b.rec); err != nil {
		t.Fatal(err)
	}
	if n := brojVerzija(t, b, EntityEpisodes, id); n != 2 {
		t.Errorf("na drugom čvoru %d verzija, očekivane 2 (izvorna i jedan popravak)", n)
	}
}

// Zapis koji je zadnji izmijenio noviji program popravak preskače: ostali
// se poprave, pokretanje ne pada, a popravak se ne bilježi kao izveden.
// Dnevnik kaže da treba nadogradnja, istom riječju kao pločica.
func TestRunFixupsPreskaceZapisNovijeSheme(t *testing.T) {
	ctx := context.Background()
	var dnevnik bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&dnevnik)
	t.Cleanup(func() { log.SetOutput(stari) })
	c, e := cvorSEpizodom(t, "a")
	novija := novaEpizoda(t, c)

	top, err := c.rec.Latest(ctx, EntityEpisodes, novija.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	vid, _ := uuid.NewV7()
	if _, err := c.rec.Apply(ctx, []ledger.Version{{VersionID: vid.String(), Entity: EntityEpisodes,
		EntityID: novija.ID.String(), NodeID: "noviji", Supersedes: top.VersionID, Payload: top.Payload,
		CreatedAt: time.Now(), SchemaVersion: ledger.ShemaEntiteta(EntityEpisodes) + 1}}); err != nil {
		t.Fatal(err)
	}

	if err := RunFixups(ctx, c.db, c.rec); err != nil {
		t.Fatalf("pokretanje palo na zapisu novije sheme: %v", err)
	}
	if z := dnevnik.String(); !strings.Contains(z, "nije dovršen: promijenjeno 1 zapisa") || !strings.Contains(z, ") — nadogradi goCOP\n") || strings.Contains(z, "ažurirajte") {
		t.Errorf("dnevnik: %q", z)
	}
	var basis string
	c.db.QueryRow(`SELECT basis FROM defense_episodes WHERE id = ?`, e.ID.String()).Scan(&basis)
	if basis != models.BasisThreshold {
		t.Errorf("obična epizoda nije popravljena: %q", basis)
	}
	if n := brojVerzija(t, c, EntityEpisodes, novija.ID.String()); n != 2 {
		t.Errorf("zapis novije sheme je prepisan: %d verzija", n)
	}
	var izveden int
	if err := c.db.QueryRow(`SELECT COUNT(*) FROM data_fixups WHERE name = 'epizode-osnova-prag'`).Scan(&izveden); err != nil {
		t.Fatal(err)
	}
	if izveden != 0 {
		t.Error("popravak s preskočenim zapisom zabilježen je kao izveden")
	}
	// sljedeće pokretanje opet ne pada i ništa ne udvostručuje
	if err := RunFixups(ctx, c.db, c.rec); err != nil {
		t.Fatal(err)
	}
	if n := brojVerzija(t, c, EntityEpisodes, e.ID.String()); n != 2 {
		t.Errorf("ponovljeni popravak: %d verzija", n)
	}
}

// Drugom čvoru sat žuri, pa je njegova verzija na vrhu i iznad one koju
// popravak upravo upiše. Popravak ostaje u povijesti, površina pokazuje
// noviju verziju, a pokretanje ne staje.
func TestPopraviZapisIspodVerzijeSaSatomKojiZuri(t *testing.T) {
	c, e := cvorSEpizodom(t, "spori")
	ctx := context.Background()
	top, err := c.rec.Latest(ctx, EntityEpisodes, e.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.rec.Apply(ctx, []ledger.Version{{VersionID: "ffffffff-ffff-7fff-bfff-ffffffffffff",
		Entity: EntityEpisodes, EntityID: e.ID.String(), NodeID: "brzi", Payload: top.Payload,
		CreatedAt: time.Now(), SchemaVersion: ledger.SchemaVersion, Channel: top.Channel}}); err != nil {
		t.Fatal(err)
	}
	ok, err := popraviUTx(t, c, EntityEpisodes, e.ID.String(), func(m map[string]json.RawMessage) (bool, error) {
		m["note"] = json.RawMessage(`"popravljeno"`)
		return true, nil
	})
	if err != nil || !ok {
		t.Fatalf("popravak ispod tuđe novije verzije: ok=%v err=%v", ok, err)
	}
	if n := brojVerzija(t, c, EntityEpisodes, e.ID.String()); n != 3 {
		t.Errorf("očekivane 3 verzije (izvorna, tuđa, popravak), ima %d", n)
	}
	if v, _ := c.rec.Latest(ctx, EntityEpisodes, e.ID.String()); v.NodeID != "brzi" {
		t.Errorf("na vrhu mora ostati tuđa verzija, a je %s", v.NodeID)
	}
}

// Dva računala imaju isti stari zapis (epizoda, letva ili grad). Na računalu B
// nastane novija prava izmjena, a na računalu A se naknadno pri pokretanju
// izvede jednokratni popravak (RunFixups) prije nego što izmjena s B stigne.
// U oba redoslijeda razmjene (A→B→A i B→A→B) prava izmjena s B mora ostati.
func TestPopravakPriPokretanjuNeGaziNovijuIzmjenu(t *testing.T) {
	ctx := context.Background()
	razmijeni := func(t *testing.T, redoslijed string, a, b *cvorZaRazmjenu) {
		t.Helper()
		if redoslijed == "A-B-A" {
			a.posalji(t, b, "")
			b.posalji(t, a, "")
		} else {
			b.posalji(t, a, "")
			a.posalji(t, b, "")
		}
	}

	for _, red := range []string{"A-B-A", "B-A-B"} {
		t.Run("epizoda/"+red, func(t *testing.T) {
			a, e := cvorSEpizodom(t, "a")
			b := noviCvorZaRazmjenu(t, "b")
			a.posalji(t, b, "")

			time.Sleep(5 * time.Millisecond)
			eB := *e
			eB.Note = "izmijenjeno na B"
			if err := NewEpisodeRepository(b.db, b.rec).SaveEpisode(ctx, &eB); err != nil {
				t.Fatal(err)
			}

			time.Sleep(5 * time.Millisecond)
			if err := RunFixups(ctx, a.db, a.rec); err != nil {
				t.Fatal(err)
			}
			razmijeni(t, red, a, b)

			for _, c := range []*cvorZaRazmjenu{a, b} {
				var note string
				if err := c.db.QueryRow(`SELECT note FROM defense_episodes WHERE id = ?`, e.ID.String()).Scan(&note); err != nil {
					t.Fatal(err)
				}
				if note != "izmijenjeno na B" {
					t.Errorf("%s (%s): prava izmjena izgubljena, note = %q", c.rec.Cvor(), red, note)
				}
			}
		})

		t.Run("letva/"+red, func(t *testing.T) {
			a := noviCvorZaRazmjenu(t, "a")
			b := noviCvorZaRazmjenu(t, "b")
			sifra := models.LetveAkumulacijaHEP[0]
			st := &models.Station{Code: sifra, Name: "Staro ime letve", Watercourse: "Primjerica"}
			if err := NewStationRepository(a.db, a.rec).CreateStation(ctx, st); err != nil {
				t.Fatal(err)
			}
			a.posalji(t, b, "")

			time.Sleep(5 * time.Millisecond)
			stB := *st
			stB.Name = "Novo ime s B"
			if err := NewStationRepository(b.db, b.rec).UpdateStation(ctx, &stB); err != nil {
				t.Fatal(err)
			}

			time.Sleep(5 * time.Millisecond)
			if err := RunFixups(ctx, a.db, a.rec); err != nil {
				t.Fatal(err)
			}
			razmijeni(t, red, a, b)

			for _, c := range []*cvorZaRazmjenu{a, b} {
				var name string
				if err := c.db.QueryRow(`SELECT name FROM stations WHERE id = ?`, st.ID.String()).Scan(&name); err != nil {
					t.Fatal(err)
				}
				if name != "Novo ime s B" {
					t.Errorf("%s (%s): prava izmjena letve izgubljena, name = %q", c.rec.Cvor(), red, name)
				}
			}
		})

		t.Run("grad/"+red, func(t *testing.T) {
			a := noviCvorZaRazmjenu(t, "a")
			b := noviCvorZaRazmjenu(t, "b")
			for _, c := range []*cvorZaRazmjenu{a, b} {
				for _, q := range []string{
					`INSERT INTO counties (id, name, seat) VALUES (1, 'Zagrebačka županija', 'Zagreb')`,
					`INSERT INTO counties (id, name, seat) VALUES (5, 'Varaždinska županija', 'Varaždin')`,
				} {
					if _, err := c.db.Exec(q); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := RunFixups(ctx, b.db, b.rec); err != nil {
				t.Fatal(err)
			}
			time.Sleep(5 * time.Millisecond)
			mB := &models.Municipality{ID: 555, CountyID: 5, Name: "Ivanec", Type: "GRAD", HeadTitle: "Gradonačelnik", HeadName: "Ana Anić", PostalCode: "42240"}
			if err := NewTerritoryRepository(b.db, b.rec).UpdateMunicipality(ctx, mB); err != nil {
				t.Fatal(err)
			}

			time.Sleep(5 * time.Millisecond)
			if err := RunFixups(ctx, a.db, a.rec); err != nil {
				t.Fatal(err)
			}
			razmijeni(t, red, a, b)

			for _, c := range []*cvorZaRazmjenu{a, b} {
				var head string
				if err := c.db.QueryRow(`SELECT head_name FROM municipalities WHERE id = 555`).Scan(&head); err != nil {
					t.Fatal(err)
				}
				if head != "Ana Anić" {
					t.Errorf("%s (%s): prava izmjena grada izgubljena, head_name = %q", c.rec.Cvor(), red, head)
				}
			}
		})
	}
}

// upisiGradPopravka preskače grad koji već postoji na površini ili u knjizi
// (npr. ranije obrisan), a vraća grešku kad čitanje ili upis zakažu.
func TestUpisiGradPopravkaRuboviIGreske(t *testing.T) {
	ctx := context.Background()
	c := noviCvorZaRazmjenu(t, "a")
	if _, err := c.db.Exec(`INSERT INTO counties (id, name, seat) VALUES (5, 'Varaždinska županija', 'Varaždin')`); err != nil {
		t.Fatal(err)
	}
	grad := models.Municipality{ID: 555, CountyID: 5, Name: "Ivanec", Type: "GRAD", HeadTitle: "Gradonačelnik", PostalCode: "42240"}

	// Grad obrisan u knjizi (nema ga na površini) ne vraća se ponovno
	if _, err := c.rec.Archive(ctx, c.db, EntityMunicipalities, "555", grad); err != nil {
		t.Fatal(err)
	}
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := upisiGradPopravka(ctx, tx, c.rec, grad)
	tx.Rollback()
	if err != nil || ok {
		t.Fatalf("obrisani grad: ok=%v err=%v", ok, err)
	}

	// Grad koji već postoji na površini preskače se
	grad2 := models.Municipality{ID: 556, CountyID: 5, Name: "Primjergrad", Type: "GRAD", HeadTitle: "Gradonačelnik", PostalCode: "42000"}
	tx, err = c.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := upisiGradPopravka(ctx, tx, c.rec, grad2); err != nil || !ok {
		tx.Rollback()
		t.Fatalf("prvi upis grada: ok=%v err=%v", ok, err)
	}
	if ok, err := upisiGradPopravka(ctx, tx, c.rec, grad2); err != nil || ok {
		tx.Rollback()
		t.Fatalf("ponovljeni upis grada: ok=%v err=%v", ok, err)
	}
	tx.Rollback()

	// Kriva županija (strani ključ) ruši INSERT u municipalities
	gradLos := models.Municipality{ID: 557, CountyID: 999, Name: "Nepoznati", Type: "GRAD", HeadTitle: "Gradonačelnik"}
	tx, err = c.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := upisiGradPopravka(ctx, tx, c.rec, gradLos); err == nil || ok {
		tx.Rollback()
		t.Fatalf("očekivana greška stranog ključa: ok=%v err=%v", ok, err)
	}
	tx.Rollback()

	// Otkazana transakcija ruši upit provjere postojanja
	tx, err = c.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	tx.Rollback()
	if ok, err := upisiGradPopravka(ctx, tx, c.rec, grad2); err == nil || ok {
		t.Fatalf("očekivana greška zatvorene transakcije: ok=%v err=%v", ok, err)
	}
}

// popraviZapis mirno preskače zapis bez verzije u knjizi, a vraća grešku kad
// čitanje, sastavljanje novog JSON-a ili osvježenje površine zakažu.
func TestPopraviZapisRuboviIGreske(t *testing.T) {
	ctx := context.Background()
	c, e := cvorSEpizodom(t, "a")
	id := e.ID.String()

	// Zapis bez verzije u knjizi preskače se bez greške
	if ok, err := popraviUTx(t, c, EntityEpisodes, uuid.NewString(), func(map[string]json.RawMessage) (bool, error) {
		return true, nil
	}); err != nil || ok {
		t.Fatalf("zapis bez verzije: ok=%v err=%v", ok, err)
	}

	// Nevaljan JSON koji vrati popravak ruši Marshal
	if ok, err := popraviUTx(t, c, EntityEpisodes, id, func(m map[string]json.RawMessage) (bool, error) {
		m["pokvareno"] = json.RawMessage("{")
		return true, nil
	}); err == nil || ok {
		t.Fatalf("očekivana greška JSON-a: ok=%v err=%v", ok, err)
	}

	// Osvježenje površine koje ruši ograničenje tablice vraća grešku
	if ok, err := popraviUTx(t, c, EntityEpisodes, id, func(m map[string]json.RawMessage) (bool, error) {
		m["section_code"] = json.RawMessage(`"NEPOSTOJI"`)
		return true, nil
	}); err == nil || ok {
		t.Fatalf("očekivana greška osvježenja površine: ok=%v err=%v", ok, err)
	}

	// Zatvorena transakcija ruši čitanje zadnje verzije
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	tx.Rollback()
	if ok, err := popraviZapis(ctx, tx, c.rec, EntityEpisodes, id, func(map[string]json.RawMessage) (bool, error) {
		return true, nil
	}); err == nil || ok {
		t.Fatalf("očekivana greška zatvorene transakcije: ok=%v err=%v", ok, err)
	}
}
