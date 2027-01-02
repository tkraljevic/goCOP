package svjeza

import (
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// oznakaUTrenutku slaže ispravnu UUIDv7 oznaku verzije sa zadanim vremenom
// nastanka, kao što je ledger.Recorder upisuje u knjigu.
func oznakaUTrenutku(t time.Time, red uint16) string {
	var u uuid.UUID
	ms := uint64(t.UTC().UnixMilli())
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], ms)
	copy(u[:6], b[2:])
	u[6] = 0x70 | byte((red>>8)&0x0f)
	u[7] = byte(red & 0xff)
	u[8] = 0x80
	u[15] = byte(red)
	return u.String()
}

// zapisiVerzijuLetve upisuje verziju letve u record_versions i osvježava
// njezino trenutačno umjerenje u tablici stations.
func zapisiVerzijuLetve(t *testing.T, u *Ulagac, letva string, kad time.Time, red uint16, ods, nag *float64) {
	t.Helper()
	st := models.Station{
		Code:              letva,
		Name:              "Letva " + letva,
		UmjerenjeOdsjecak: ods,
		UmjerenjeNagib:    nag,
	}
	tijelo, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	vid := oznakaUTrenutku(kad, red)
	if _, err := u.Baza.Exec(`INSERT INTO record_versions
		(version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		VALUES (?, 'stations', ?, 'cvor-1', '', 0, ?, ?, 1, '')`,
		vid, "st-"+letva, string(tijelo), kad.UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Baza.Exec(`UPDATE stations SET umjerenje_odsjecak = ?, umjerenje_nagib = ? WHERE id = ?`,
		ods, nag, "st-"+letva); err != nil {
		t.Fatal(err)
	}
}

// Promjena umjerenja letve ne smije promijeniti preračun sati izmjerenih prije
// nje: raniji sati koriste umjerenje koje je tada vrijedilo, a kasniji novo, i
// kad se preklop ponovno ulaže sljedeće noći.
func TestPromjenaUmjerenjaNeDirajRanijeSate(t *testing.T) {
	u, koren := cvor(t)
	// Staro umjerenje: uređaj = 10 + 0,8 · letva (uređaj 170 -> letva 200).
	zapisiVerzijuLetve(t, u, "proba", zg(2026, 11, 22, 8), 1, new(10.0), new(0.8))
	// Nepovezana izmjena letve (isto umjerenje) ne pomiče početak umjerenja.
	zapisiVerzijuLetve(t, u, "proba", zg(2026, 11, 23, 10), 2, new(10.0), new(0.8))

	staroUredjaj, novoUredjaj := 170, 220
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 23, 15), 200, &staroUredjaj, nil, "")
	if _, err := u.Ulozi(zg(2026, 11, 24, 1), true, false); err != nil {
		t.Fatal(err)
	}

	// Novo umjerenje od 24. 11. u 12:25: uređaj = 20 + 1,0 · letva (uređaj 220 -> letva 200).
	// Sat 12:00 izmjeren je prije 12:25 pa još koristi staro; sat 13:00 koristi novo.
	zapisiVerzijuLetve(t, u, "proba", zg(2026, 11, 24, 12).Add(25*time.Minute), 3, new(20.0), new(1.0))
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 9), 200, &staroUredjaj, nil, "")
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 10), 205, &staroUredjaj, nil, "")
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 12), 200, &staroUredjaj, nil, "")
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 13), 200, &novoUredjaj, nil, "")

	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
		t.Fatal(err)
	}
	hv := redci(t, koren, "dunav", "proba", "hv-uzivo", "vodostaj")
	if len(hv) != 5 {
		t.Fatalf("očekivano 5 sati u hv-uzivo, dobiveno %+v", hv)
	}
	for _, r := range hv {
		if r.Vrijednost != 200 {
			t.Errorf("sat %s ima vodostaj %v, očekivano 200", r.Vrijeme, r.Vrijednost)
		}
	}
	isp := redci(t, koren, "dunav", "proba", arhiva.Ispravljeni("hv-uzivo"), "vodostaj")
	if len(isp) != 1 || !isp[0].Vrijeme.Equal(zg(2026, 11, 24, 10)) || isp[0].Vrijednost != 205 {
		t.Fatalf("ispravljeni niz nakon promjene umjerenja: %+v (očekivano samo 10:00 -> 205)", isp)
	}
}

// Uključivanje umjerenja, ukidanje umjerenja i povratak na staro umjerenje
// primjenjuju na svaki sat ono umjerenje koje je tada vrijedilo.
func TestUmjerenjeUkljucenoUkinutoIVraceno(t *testing.T) {
	u, koren := cvor(t)
	// 1) Bez umjerenja (20. 11.), 2) uključeno (10, 0.8) 22. 11. u 12:00,
	// 3) ukinuto 23. 11. u 12:00, 4) vraćeno (10, 0.8) 24. 11. u 12:00.
	zapisiVerzijuLetve(t, u, "proba", zg(2026, 11, 20, 8), 1, nil, nil)
	zapisiVerzijuLetve(t, u, "proba", zg(2026, 11, 22, 12), 2, new(10.0), new(0.8))
	zapisiVerzijuLetve(t, u, "proba", zg(2026, 11, 23, 12), 3, nil, nil)
	zapisiVerzijuLetve(t, u, "proba", zg(2026, 11, 24, 12), 4, new(10.0), new(0.8))

	// Svaki sat ima sirovo=170: bez umjerenja vrijedi 170, uz (10, 0.8) vrijedi 200.
	sirovo := 170
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 22, 11), 175, &sirovo, nil, "") // bez umjerenja (+5 ručno)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 22, 12), 200, &sirovo, nil, "") // s umjerenjem (granica)
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 23, 13), 170, &sirovo, nil, "") // ukinuto
	upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 13), 200, &sirovo, nil, "") // vraćeno

	if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
		t.Fatal(err)
	}
	hv := redci(t, koren, "dunav", "proba", "hv-uzivo", "vodostaj")
	zelim := []float64{170, 200, 170, 200}
	if len(hv) != len(zelim) {
		t.Fatalf("očekivano %d redaka, dobiveno %+v", len(zelim), hv)
	}
	for i, v := range zelim {
		if hv[i].Vrijednost != v {
			t.Errorf("sat #%d (%s): dobiveno %v, očekivano %v", i, hv[i].Vrijeme, hv[i].Vrijednost, v)
		}
	}
	isp := redci(t, koren, "dunav", "proba", arhiva.Ispravljeni("hv-uzivo"), "vodostaj")
	if len(isp) != 1 || !isp[0].Vrijeme.Equal(zg(2026, 11, 22, 11)) || isp[0].Vrijednost != 175 {
		t.Fatalf("ispravljeni niz: %+v", isp)
	}
}

// Kad povijest u record_versions ne seže dovoljno daleko (sažeta ili prazna),
// kad je jedna stara verzija nečitljiva ili ima stariju oznaku bez UUIDv7,
// te za službeni niz pri usporedbi s poviješću živog očitanja.
func TestUmjerenjeSazetaPovijestRuboviISluzbeni(t *testing.T) {
	t.Run("sažeta povijest na jednu verziju ostaje kao dosad", func(t *testing.T) {
		u, koren := cvor(t)
		// Ostala je samo zadnja verzija (sažimanje obrisalo ranije).
		zapisiVerzijuLetve(t, u, "proba", zg(2026, 11, 24, 12), 1, new(20.0), new(1.0))
		sirovo := 220
		upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 23, 10), 200, &sirovo, nil, "")
		if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
			t.Fatal(err)
		}
		hv := redci(t, koren, "dunav", "proba", "hv-uzivo", "vodostaj")
		if len(hv) != 1 || hv[0].Vrijednost != 200 {
			t.Fatalf("sažeta povijest: %+v", hv)
		}
	})

	t.Run("nečitljiva srednja verzija se preskače, a nečitljiva zadnja vraća na sadašnje", func(t *testing.T) {
		u, koren := cvor(t)
		zapisiVerzijuLetve(t, u, "proba", zg(2026, 11, 22, 8), 1, new(10.0), new(0.8))
		// Srednja verzija s pokvarenim JSON-om.
		if _, err := u.Baza.Exec(`INSERT INTO record_versions
			(version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
			VALUES (?, 'stations', 'st-proba', 'cvor-1', '', 0, 'nije json', ?, 1, '')`,
			oznakaUTrenutku(zg(2026, 11, 23, 8), 2), zg(2026, 11, 23, 8).UTC()); err != nil {
			t.Fatal(err)
		}
		// Arhivirana verzija (spomenik) s drugim umjerenjem mora se zanemariti.
		if _, err := u.Baza.Exec(`INSERT INTO record_versions
			(version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
			VALUES (?, 'stations', 'st-proba', 'cvor-1', '', 1, '{"umjerenje_odsjecak":99,"umjerenje_nagib":1}', ?, 1, '')`,
			oznakaUTrenutku(zg(2026, 11, 23, 12), 3), zg(2026, 11, 23, 12).UTC()); err != nil {
			t.Fatal(err)
		}
		zapisiVerzijuLetve(t, u, "proba", zg(2026, 11, 24, 12), 4, new(20.0), new(1.0))

		staro, novo := 170, 220
		upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 9), 200, &staro, nil, "")
		upisi(t, u, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 13), 200, &novo, nil, "")
		if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
			t.Fatal(err)
		}
		hv := redci(t, koren, "dunav", "proba", "hv-uzivo", "vodostaj")
		if len(hv) != 2 || hv[0].Vrijednost != 200 || hv[1].Vrijednost != 200 {
			t.Fatalf("uz nečitljivu srednju verziju: %+v", hv)
		}

		// Kad je zadnja verzija pokvarena pa zadnja čitljiva ne odgovara stations,
		// pada na sadašnje umjerenje.
		if _, err := u.Baza.Exec(`UPDATE stations SET umjerenje_odsjecak = 30, umjerenje_nagib = 1 WHERE id = 'st-proba'`); err != nil {
			t.Fatal(err)
		}
		p, err := u.umjerenjeLetve("st-proba", models.Station{UmjerenjeOdsjecak: new(30.0), UmjerenjeNagib: new(1.0)}.Umjerenje())
		if err != nil {
			t.Fatal(err)
		}
		if got := p.za(zg(2026, 11, 24, 9)).Umjeri(230); got != 200 {
			t.Errorf("pad na sadašnje umjerenje: dobiveno %d, očekivano 200", got)
		}
	})

	t.Run("oznaka bez UUIDv7 pada na created_at", func(t *testing.T) {
		u, _ := cvor(t)
		t1, t2 := zg(2026, 11, 22, 8).UTC(), zg(2026, 11, 24, 12).UTC()
		if _, err := u.Baza.Exec(`INSERT INTO record_versions
			(version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel) VALUES
			('v1', 'stations', 'st-proba', 'c', '', 0, '{"umjerenje_odsjecak":10,"umjerenje_nagib":0.8}', ?, 1, ''),
			('v2', 'stations', 'st-proba', 'c', 'v1', 0, '{"umjerenje_odsjecak":20,"umjerenje_nagib":1}', ?, 1, '')`, t1, t2); err != nil {
			t.Fatal(err)
		}
		sadasnje := models.Station{UmjerenjeOdsjecak: new(20.0), UmjerenjeNagib: new(1.0)}.Umjerenje()
		p, err := u.umjerenjeLetve("st-proba", sadasnje)
		if err != nil {
			t.Fatal(err)
		}
		if got := p.za(zg(2026, 11, 24, 11)).Umjeri(170); got != 200 {
			t.Errorf("prije v2: dobiveno %d, očekivano 200", got)
		}
		if got := p.za(zg(2026, 11, 24, 12)).Umjeri(220); got != 200 {
			t.Errorf("od v2: dobiveno %d, očekivano 200", got)
		}
	})

	t.Run("službeni niz prepoznaje staru vrijednost živog očitanja nakon promjene umjerenja", func(t *testing.T) {
		u, koren := cvor(t)
		zapisiVerzijuLetve(t, u, "proba", zg(2026, 11, 22, 8), 1, new(10.0), new(0.8))
		repo := repository.NewReadingRepository(u.Baza, ledger.New(u.Baza, "proba"))
		kad := zg(2026, 11, 24, 9)
		rd := uSluzbenom(kad, 200)
		rd.SirovoCm = new(170)
		preuzmi(t, repo, rd)
		if _, err := u.Ulozi(zg(2026, 11, 25, 1), true, false); err != nil {
			t.Fatal(err)
		}
		if r := redci(t, koren, "dunav", "proba", "vituki", "vodostaj"); len(r) != 1 || r[0].Vrijednost != 200 {
			t.Fatalf("prvo ulaganje vituki: %+v", r)
		}
		// Umjerenje se mijenja 24. 11. u 12:00, a živo očitanje za 09:00 dobije
		// ispravljenu vrijednost uređaja (178 -> po starom umjerenju 210).
		zapisiVerzijuLetve(t, u, "proba", zg(2026, 11, 24, 12), 2, new(20.0), new(1.0))
		izmijeni(t, u, `UPDATE readings SET level_cm = 210, sirovo_cm = 178, updated_at = ? WHERE id = ?`,
			zg(2026, 11, 25, 10).UTC(), rd.ID.String())
		if _, err := u.Ulozi(zg(2026, 11, 26, 1), true, false); err != nil {
			t.Fatal(err)
		}
		if r := redci(t, koren, "dunav", "proba", "vituki", "vodostaj"); len(r) != 1 || r[0].Vrijednost != 210 {
			t.Fatalf("vituki nakon promjene umjerenja i ispravka živog: %+v (očekivano 210)", r)
		}
	})
}

// Greške čitanja knjige verzija i tablice očitanja vraćaju grešku bez tihog
// upisa krivo preračunatih vodostaja.
func TestUmjerenjeGreske(t *testing.T) {
	u, _ := cvor(t)
	sadasnje := models.Station{UmjerenjeOdsjecak: new(10.0), UmjerenjeNagib: new(0.8)}.Umjerenje()
	if p, err := u.umjerenjeLetve("", sadasnje); err != nil || p.za(zg(2026, 11, 24, 9)) != sadasnje {
		t.Errorf("prazan stationID: p=%+v err=%v", p, err)
	}
	// Verzija bez vremena nastanka vrijedi kao odbijena, pa ostaje sadašnje
	// umjerenje; redak bez sadržaja ne da se pročitati i vraća grešku.
	losDB := praznaBaza(t, `CREATE TABLE record_versions (version_id TEXT, entity TEXT, entity_id TEXT, archived INTEGER, payload TEXT, created_at DATETIME)`,
		`INSERT INTO record_versions VALUES ('v1', 'stations', 'st-proba', 0, '{}', NULL)`,
		`INSERT INTO record_versions VALUES ('v2', 'stations', 'st-prazna', 0, NULL, '2026-11-24 09:00:00+00:00')`)
	if p, err := (&Ulagac{Baza: losDB}).umjerenjeLetve("st-proba", sadasnje); err != nil || p.za(zg(2026, 11, 24, 9)) != sadasnje {
		t.Errorf("verzija bez vremena nastanka: p=%+v err=%v", p, err)
	}
	if _, err := (&Ulagac{Baza: losDB}).umjerenjeLetve("st-prazna", sadasnje); err == nil {
		t.Error("verzija bez sadržaja morala je vratiti grešku")
	}

	// Oštećena tablica record_versions javlja grešku kroz ocitanja i uPovijesti.
	sirovo := 170
	upisi(t, u, "proba", javnivodostaji.PodrijetloVizugy, zg(2026, 11, 24, 9), 200, &sirovo, nil, "")
	if _, err := u.Baza.Exec(`DROP TABLE record_versions`); err != nil {
		t.Fatal(err)
	}
	if _, err := u.ocitanja("proba", zg(2026, 11, 24, 0), zg(2026, 11, 25, 0)); err == nil {
		t.Error("ocitanja bez record_versions morala su vratiti grešku")
	}
	// Pokvarena tablica record_versions samo u umjerenjaRedaka iz uPovijesti:
	// upitPovijesti čita iz readings + record_versions, pa uz NULL created_at
	// na verziji letve upitPovijesti prođe, a umjerenjaRedaka vrati grešku.
	u2, _ := cvor(t)
	upisi(t, u2, "proba", javnivodostaji.PodrijetloVizugy, zg(2026, 11, 24, 9), 200, &sirovo, nil, "")
	var id string
	if err := u2.Baza.QueryRow(`SELECT id FROM readings LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := u2.Baza.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		VALUES ('v1', 'stations', 'st-proba', 'c', '', 0, '{}', 'nije-datum', 1, '')`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := u2.uPovijesti("vodostaj", zg(2026, 11, 24, 9), 150, []string{id}); err == nil {
		t.Error("uPovijesti s nečitljivim datumom verzije letve moralo je vratiti grešku")
	}

	// Greška čitanja retka u citajOcitanja i citajPovijest (level_cm nije cijeli broj).
	u3, _ := cvor(t)
	upisi(t, u3, "proba", javnivodostaji.Podrijetlo, zg(2026, 11, 24, 9), 200, nil, nil, "")
	var id3 string
	if err := u3.Baza.QueryRow(`SELECT id FROM readings LIMIT 1`).Scan(&id3); err != nil {
		t.Fatal(err)
	}
	if _, err := u3.Baza.Exec(`UPDATE readings SET level_cm = 'nije broj'`); err != nil {
		t.Fatal(err)
	}
	if _, err := u3.ocitanja("proba", zg(2026, 11, 24, 0), zg(2026, 11, 25, 0)); err == nil {
		t.Error("citajOcitanja s krivim tipom level_cm morala su vratiti grešku")
	}
	if _, _, err := u3.uPovijesti("vodostaj", zg(2026, 11, 24, 9), 200, []string{id3}); err == nil {
		t.Error("citajPovijest s krivim tipom level_cm moralo je vratiti grešku")
	}
}

// Upit povijesti umjerenja letve mora ići izravno po indeksu
// idx_versions_entity (entity, entity_id, version_id), bez čitanja cijele
// knjige verzija i bez privremenog sortiranja, i na knjizi sa stotinama
// tisuća redaka (prije i poslije ANALYZE).
func TestUpitUmjerenjaKoristiIndeksKnjige(t *testing.T) {
	u, _ := cvor(t)
	if _, err := u.Baza.Exec(`WITH RECURSIVE cnt(x) AS (
			SELECT 1 UNION ALL SELECT x + 1 FROM cnt WHERE x < 250000
		)
		INSERT INTO record_versions
			(version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel)
		SELECT printf('01900000-%04x-7000-8000-%012x', x / 65536, x),
			CASE WHEN x <= 500 THEN 'stations' ELSE 'readings' END,
			CASE WHEN x <= 500 THEN 'st-' || (x % 100) ELSE 'r-' || x END,
			'cvor-1', '', CASE WHEN x % 50 = 0 THEN 1 ELSE 0 END, '{}', '2026-11-24 12:00:00', 1, ''
		FROM cnt`); err != nil {
		t.Fatal(err)
	}

	const upit = `SELECT version_id, payload, created_at
		FROM record_versions
		WHERE entity = 'stations' AND entity_id = ? AND archived = 0
		ORDER BY version_id ASC`
	provjeri := func(faza string) {
		t.Helper()
		plan := explainPlan(t, u.Baza, upit, "st-1")
		t.Logf("%s: %s", faza, plan)
		if !strings.Contains(plan, "USING INDEX idx_versions_entity (entity=? AND entity_id=?)") {
			t.Fatalf("%s: upit umjerenja ne koristi idx_versions_entity: %s", faza, plan)
		}
		if strings.Contains(plan, "SCAN ") || strings.Contains(plan, "TEMP B-TREE") {
			t.Fatalf("%s: upit umjerenja skenira ili sortira u privremenom stablu: %s", faza, plan)
		}
	}
	provjeri("prije ANALYZE (250000 redaka)")
	if _, err := u.Baza.Exec(`ANALYZE`); err != nil {
		t.Fatal(err)
	}
	provjeri("poslije ANALYZE (250000 redaka)")
}

// explainPlan vraća sve retke EXPLAIN QUERY PLAN za zadani upit.
func explainPlan(t *testing.T, db *sql.DB, upit string, args ...any) string {
	t.Helper()
	rows, err := db.Query("EXPLAIN QUERY PLAN "+upit, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}
