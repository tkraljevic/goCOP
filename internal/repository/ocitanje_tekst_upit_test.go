package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Provjera upita koji JSON čitaju kao tekst (upitOdlukaOcitanja) i brze
// procjene (brzaOdlukaOcitanja) prema odlukaOsobe, na slučajnim povijestima
// svih oblika zapisa (iz starijih, današnjih i budućih izdanja).

type oblikZapisaOcitanja struct {
	v    ledger.Version
	opis string
}

func tekstJSONOcitanja(r *rand.Rand, m map[string]any, redom bool) string {
	kljucevi := make([]string, 0, len(m))
	for k := range m {
		kljucevi = append(kljucevi, k)
	}
	sort.Strings(kljucevi)
	if !redom {
		r.Shuffle(len(kljucevi), func(i, j int) { kljucevi[i], kljucevi[j] = kljucevi[j], kljucevi[i] })
	}
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range kljucevi {
		if i > 0 {
			b.WriteByte(',')
		}
		x, err := json.Marshal(m[k])
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(&b, "%q:%s", k, x)
	}
	b.WriteByte('}')
	return b.String()
}

// nasumicnaPovijestOcitanja gradi povijest jednog očitanja u različitim
// oblicima JSON-a; buduci uključuje ugniježđena polja kakva današnji program
// ne piše, a stvarni ostavlja oblike koje pišu današnji i raniji programi.
func nasumicnaPovijestOcitanja(r *rand.Rand, buduci, stvarni bool) []oblikZapisaOcitanja {
	id, letva := uuid.NewString(), uuid.NewString()
	t := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(r.IntN(100000)) * time.Minute)
	zona := models.Zagreb
	vrijeme := func(t time.Time) any {
		switch r.IntN(6) {
		case 0:
			return t.In(zona)
		case 1:
			return t.Truncate(time.Second)
		}
		return t
	}
	podrijetla := []string{"hdv.voda.hr", "hdv.voda.hr", "hdv.voda.hr", "hidroview", "", models.ReadingOriginGoCOP, models.ReadingOriginBP16, models.ReadingOriginArchive, models.ReadingOriginPomocnik}
	izvori := []string{models.ReadingSourceImport, models.ReadingSourceImport, models.ReadingSourceImport, models.ReadingSourceImport, models.ReadingSourceManual, models.ReadingSourceAutomatic}
	izvor, podrijetlo := izvori[r.IntN(len(izvori))], podrijetla[r.IntN(len(podrijetla))]
	var out []oblikZapisaOcitanja
	var odluke []string
	n := 1 + r.IntN(5)
	for i := 0; i < n; i++ {
		t = t.Add(time.Duration(1+r.IntN(5000)) * 7 * time.Millisecond)
		m := map[string]any{"id": id, "station_id": letva, "measured_at": t.Truncate(time.Hour), "source": izvor, "created_at": t, "updated_at": t}
		if podrijetlo != "" || r.IntN(2) == 0 {
			m["origin"] = podrijetlo
		}
		if r.IntN(5) > 0 {
			m["level_cm"] = 100 + r.IntN(400)
		}
		switch r.IntN(8) {
		case 0:
			m["note"] = `napomena "program":{"kad":"x","iza":""} i "source":"UVOZ"`
		case 1:
			m["note"] = "obična"
		}
		opis := izvor + "/" + podrijetlo
		iza := ""
		if len(odluke) > 0 && r.IntN(3) > 0 {
			iza = odluke[r.IntN(len(odluke))]
		} else if r.IntN(12) == 0 {
			iza = mjerenjeOznaka(r, t.Add(-time.Hour))
		}
		prvo := i == 0 || r.IntN(8) == 0
		if stvarni && iza == "" && len(odluke) > 0 && !(models.Reading{Source: izvor, Origin: podrijetlo}).JePreuzeto() {
			iza = odluke[0]
		}
		vrsta := r.IntN(8)
		if stvarni && prvo {
			vrsta = 7
		}
		switch vrsta {
		case 0, 1, 2:
			u := vrijeme(t)
			m["updated_at"] = u
			m["program"] = map[string]any{"kad": u, "iza": iza}
			opis += " program"
			if r.IntN(6) == 0 {
				m["program"] = map[string]any{"kad": t.In(zona), "iza": iza}
				m["updated_at"] = t
				opis += " druga zona"
			}
		case 3:
			m["program"] = map[string]any{"kad": t.Add(-time.Minute), "iza": iza}
			opis += " preneseno"
		case 4:
			if r.IntN(4) == 0 {
				m["program"] = nil
				opis += " null"
			}
		}
		if buduci {
			switch r.IntN(4) {
			case 0:
				m["povijest_x"] = map[string]any{"kad": t.Add(-time.Hour), "iza": "", "source": models.ReadingSourceImport, "program": 1}
				opis += " ugniježđeno"
			case 1:
				if p, ok := m["program"].(map[string]any); ok {
					p["jos"] = map[string]any{"updated_at": p["kad"], "iza": ""}
					opis += " prošireno"
				}
			}
		}
		v := ledger.Version{VersionID: mjerenjeOznaka(r, t), Entity: EntityReadings, EntityID: id, NodeID: []string{"a", "b", "c"}[r.IntN(3)],
			Archived: r.IntN(7) == 0 && !(stvarni && prvo), CreatedAt: t, SchemaVersion: 1, Channel: "ocitanja/16/2026"}
		if !prvo {
			v.Supersedes = out[r.IntN(len(out))].v.VersionID
		} else {
			opis += " prvo"
		}
		if v.Archived {
			opis += " obrisano"
		}
		if r.IntN(3) == 0 {
			b := tekstJSONOcitanja(r, m, true)
			var rd models.Reading
			if json.Unmarshal([]byte(b), &rd) == nil && !buduci {
				c, err := json.Marshal(rd)
				if err != nil {
					panic(err)
				}
				v.Payload = c
			} else {
				v.Payload = []byte(b)
			}
		} else {
			v.Payload = []byte(tekstJSONOcitanja(r, m, r.IntN(2) == 0))
		}
		out = append(out, oblikZapisaOcitanja{v, opis})
		if odlukaOsobe(v) == v.VersionID {
			odluke = append(odluke, v.VersionID)
		}
	}
	return out
}

func upisiVerzijuOcitanjaTest(t *testing.T, q ledger.Execer, v ledger.Version) {
	t.Helper()
	a := 0
	if v.Archived {
		a = 1
	}
	if _, err := q.ExecContext(context.Background(), `INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, schema_version, channel) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		v.VersionID, v.Entity, v.EntityID, v.NodeID, v.Supersedes, a, string(v.Payload), v.CreatedAt, 1, v.Channel); err != nil {
		t.Fatal(err)
	}
}

func TestOcitanjeTekstUpitIBrzaOdluka(t *testing.T) {
	n := brojIzOkoline("POVIJESTI", 250)
	ctx := context.Background()
	for _, nacin := range []string{"stvarni", "svi", "buduci"} {
		buduci := nacin == "buduci"
		t.Run(nacin, func(t *testing.T) {
			r := rand.New(rand.NewPCG(11, 13))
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
			ukupno := 0
			for i := 0; i < n; i++ {
				p := nasumicnaPovijestOcitanja(r, buduci, nacin == "stvarni")
				ukupno += len(p)
				sve = append(sve, p)
				for _, z := range p {
					upisiVerzijuOcitanjaTest(t, tx, z.v)
				}
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			vraca := map[string]bool{}
			rows, err := baza.Query(upitOdlukaOcitanja)
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				var a, b, c, d, p string
				var ar bool
				var x any
				if err := rows.Scan(&a, &b, &c, &d, &ar, &p, &x); err != nil {
					t.Fatal(err)
				}
				vraca[b] = true
			}
			_ = rows.Close()
			promasaj, brza := map[string]int{}, map[string]int{}
			odluka, visak := 0, 0
			for _, p := range sve {
				for _, z := range p {
					o := odlukaOsobe(z.v)
					if o != "" {
						odluka++
					}
					if o != "" && !vraca[z.v.VersionID] {
						promasaj[z.opis]++
					}
					if o == "" && vraca[z.v.VersionID] {
						visak++
					}
					if b, ok := brzaOdlukaOcitanja(z.v); ok && !z.v.Archived && b != o {
						brza[z.opis]++
					}
				}
			}
			t.Logf("povijesti %d, verzija %d, s odlukom %d; upit ne vraća verziju s odlukom: %d; vraća suvišno (bezopasno): %d", n, ukupno, odluka, zbrojMape(promasaj), visak)
			ispisiMapuGresaka(t, "upit propušta", promasaj)
			t.Logf("brzaOdlukaOcitanja drukčija od odlukaOsobe: %d", zbrojMape(brza))
			ispisiMapuGresaka(t, "brza griješi", brza)
			if zbrojMape(promasaj) > 0 {
				t.Errorf("upitOdlukaOcitanja propustio %d verzija s odlukom osobe", zbrojMape(promasaj))
			}
			if zbrojMape(brza) > 0 {
				t.Errorf("brzaOdlukaOcitanja drukčija od odlukaOsobe u %d slučajeva", zbrojMape(brza))
			}

			obrisano, err := SazmiKnjigu(ctx, baza, rec, time.Now().Add(time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			krivo, krivoKasno, primjera := 0, 0, 0
			for _, p := range sve {
				var puna []ledger.Version
				for i := len(p) - 1; i >= 0; i-- {
					puna = append(puna, p[i].v)
				}
				id := puna[0].EntityID
				poslije, err := povijestOcitanjaQ(ctx, baza, id)
				if err != nil {
					t.Fatal(err)
				}
				puna = sIstomOznakom(puna)
				x, y := ocitanjeNaPovrsini(puna), ocitanjeNaPovrsini(poslije)
				if x.VersionID != y.VersionID {
					krivo++
					if primjera++; primjera <= 4 {
						t.Logf("  KRIVO %s: %v", id, opisPovijestiOcitanja(p))
					}
					continue
				}
				for k := 0; k < 4; k++ {
					iza := ""
					if k > 0 {
						iza = odlukaOsobe(puna[r.IntN(len(puna))])
					}
					kad := puna[0].CreatedAt.Add(time.Minute)
					if k == 3 {
						kad = puna[len(puna)-1].CreatedAt.Add(time.Duration(r.IntN(20000)) * time.Millisecond)
					}
					w := 77
					rd := models.Reading{ID: uuid.MustParse(id), LevelCm: &w, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr", UpdatedAt: kad}
					if k < 3 {
						rd.Program = &models.UpisPrograma{Kad: kad, Iza: iza}
					}
					b, err := json.Marshal(rd)
					if err != nil {
						t.Fatal(err)
					}
					nova := ledger.Version{VersionID: mjerenjeOznaka(r, kad), Entity: EntityReadings, EntityID: id, NodeID: "d", Supersedes: "x", Payload: b, CreatedAt: kad}
					dodaj := func(h []ledger.Version) []ledger.Version {
						h = append([]ledger.Version{nova}, h...)
						sort.Slice(h, func(i, j int) bool { return h[i].VersionID > h[j].VersionID })
						return h
					}
					a, c := ocitanjeNaPovrsini(dodaj(puna)), ocitanjeNaPovrsini(dodaj(poslije))
					if a.VersionID != c.VersionID {
						krivoKasno++
						if primjera++; primjera <= 6 {
							t.Logf("  KRIVO KASNIJE k=%d iza=%s %s: %v; ostalo %d", k, iza, id, opisPovijestiOcitanja(p), len(poslije))
						}
					}
				}
			}
			t.Logf("sažimanje obrisalo %d; poslije njega druga važeća verzija: %d; poslije kasnijeg upisa razlika: %d", obrisano, krivo, krivoKasno)
			if krivo+krivoKasno > 0 {
				t.Errorf("sažimanje mijenja izbor")
			}
		})
	}
}

func zbrojMape(m map[string]int) (n int) {
	for _, k := range m {
		n += k
	}
	return n
}

func ispisiMapuGresaka(t *testing.T, ime string, m map[string]int) {
	t.Helper()
	var k []string
	for x := range m {
		k = append(k, x)
	}
	sort.Slice(k, func(i, j int) bool { return m[k[i]] > m[k[j]] })
	for i := 0; i < len(k) && i < 12; i++ {
		t.Logf("   %s: %d × %s", ime, m[k[i]], k[i])
	}
}

func opisPovijestiOcitanja(p []oblikZapisaOcitanja) (out []string) {
	for _, z := range p {
		var rd models.Reading
		if err := json.Unmarshal(z.v.Payload, &rd); err != nil {
			continue
		}
		iza := "-"
		if rd.Program != nil {
			iza = rd.Program.Iza
			if len(iza) > 13 {
				iza = iza[:13]
			}
		}
		out = append(out, fmt.Sprintf("[%s %s iza=%s]", z.v.VersionID[:13], z.opis, iza))
	}
	return out
}
