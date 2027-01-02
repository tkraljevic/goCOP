package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Slučajni testovi razmjene, sažimanja i primjene očitanja na tri računala
// (uključujući računalo na starijem izdanju). Letve i brojevi su izmišljeni.

type korakOsobe struct {
	vid  string
	vrst string // upis, biljeska, brisanje, praznjenje, vracanje
	cm   int
}

type zapisTesta struct {
	id    uuid.UUID
	kad   time.Time
	l     int
	radnj []string
	cov   []korakOsobe
}

type mrezaOcitanja struct {
	t     *testing.T
	r     *rand.Rand
	cv    [3]*cvorZaRazmjenu
	repo  [3]*ReadingRepository
	letva *models.Station
	z     []*zapisTesta
	sve   map[string]ledger.Version // unija svih verzija ikad upisanih
	korak int
	stari bool
}

func novaMrezaOcitanja(t *testing.T, seed uint64, n int) *mrezaOcitanja {
	t.Helper()
	m := &mrezaOcitanja{t: t, r: rand.New(rand.NewPCG(seed, 7)), sve: map[string]ledger.Version{}}
	for i, ime := range []string{"a", "b", "c"} {
		m.cv[i] = noviCvorZaRazmjenu(t, ime)
		m.repo[i] = NewReadingRepository(m.cv[i].db, m.cv[i].rec)
	}
	m.letva = letvaUPodrucju(t, m.cv[0], "letva-izmisljena")
	m.posalji(0, 1, 0)
	m.posalji(0, 2, 0)
	for i := 1; i < 3; i++ {
		for _, q := range []string{
			`INSERT OR IGNORE INTO sections (code, area_id, sector_id, description, created_at, updated_at) VALUES ('B.16.1', 16, 'B', 'Probna dionica', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
			`INSERT INTO section_stations (id, section_code, station_id, created_at) VALUES ('` + uuid.NewString() + `', 'B.16.1', '` + m.letva.ID.String() + `', CURRENT_TIMESTAMP)`,
		} {
			if _, err := m.cv[i].db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := 0; i < n; i++ {
		z := &zapisTesta{id: uuid.New(), kad: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Hour), l: 100 + m.r.IntN(200)}
		m.z = append(m.z, z)
		p := m.r.IntN(3)
		m.uvezi(p, z)
		if m.r.IntN(6) == 0 {
			m.uvezi((p+1)%3, z) // dva računala istodobno preuzmu isti sat
		}
	}
	return m
}

func (m *mrezaOcitanja) biljezi(z *zapisTesta, n int, s string, a ...any) {
	z.radnj = append(z.radnj, fmt.Sprintf("%s:%s", m.cv[n].rec.Cvor(), fmt.Sprintf(s, a...)))
}

func (m *mrezaOcitanja) uvezi(n int, z *zapisTesta) {
	l := z.l
	k := 1.0
	rd := models.Reading{ID: z.id, StationID: m.letva.ID.String(), MeasuredAt: z.kad, LevelCm: &l, RainMm: &k, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
	c, err := m.repo[n].ImportBatch(context.Background(), []models.Reading{rd})
	if err != nil {
		m.t.Fatal(err)
	}
	if c > 0 {
		m.biljezi(z, n, "preuzmi %d", l)
	}
}

func (m *mrezaOcitanja) posalji(a, b, ogr int) int {
	ctx := context.Background()
	g, err := m.cv[b].rec.Frontier(ctx)
	if err != nil {
		m.t.Fatal(err)
	}
	vs, err := m.cv[a].rec.Delta(ctx, g, func(string) bool { return true }, ogr)
	if err != nil {
		m.t.Fatal(err)
	}
	for _, v := range vs {
		if v.Entity == EntityReadings {
			m.sve[v.VersionID] = v
		}
	}
	if _, err := m.cv[b].rec.Apply(ctx, vs); err != nil {
		m.t.Fatal(err)
	}
	if m.staroIzdanje(b) {
		m.primijeniStaro(b, vs)
		return len(vs)
	}
	if err := ApplyVersions(ctx, m.cv[b].db, m.cv[b].rec, vs); err != nil {
		m.t.Fatal(err)
	}
	return len(vs)
}

// staroIzdanje: računalo c primjenjuje i piše po pravilu starijeg izdanja.
func (m *mrezaOcitanja) staroIzdanje(n int) bool { return m.stari && n == 2 }

// poStarom daje knjizi pravilo prethodne verzije iz starijeg izdanja dok traje f.
func (m *mrezaOcitanja) poStarom(n int, f func()) {
	if !m.staroIzdanje(n) {
		f()
		return
	}
	ledger.PostaviPrethodnu(EntityReadings, func(p []ledger.Version) ledger.Version { return p[0] })
	defer vratiNovuPrethodnuOcitanja()
	f()
}

// primijeniStaro stavlja na površinu zadnju verziju svakog primljenog zapisa.
func (m *mrezaOcitanja) primijeniStaro(n int, vs []ledger.Version) {
	ctx := context.Background()
	var ostalo []ledger.Version
	vidio := map[string]bool{}
	tx, err := m.cv[n].db.BeginTx(ctx, nil)
	if err != nil {
		m.t.Fatal(err)
	}
	for _, v := range vs {
		if v.Entity != EntityReadings {
			ostalo = append(ostalo, v)
			continue
		}
		if vidio[v.EntityID] {
			continue
		}
		vidio[v.EntityID] = true
		top, err := m.cv[n].rec.Latest(ctx, v.Entity, v.EntityID)
		if err != nil {
			m.t.Fatal(err)
		}
		if err := primijeniVerziju(ctx, tx, *top); err != nil {
			m.t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		m.t.Fatal(err)
	}
	if err := ApplyVersions(ctx, m.cv[n].db, m.cv[n].rec, ostalo); err != nil {
		m.t.Fatal(err)
	}
}

func (m *mrezaOcitanja) zadnja(n int, id uuid.UUID) string {
	v, err := m.cv[n].rec.Latest(context.Background(), EntityReadings, id.String())
	if err != nil {
		m.t.Fatal(err)
	}
	m.sve[v.VersionID] = *v
	return v.VersionID
}

// ispraviStaro glumi automatski ispravak starijeg izdanja (bez polja program).
func (m *mrezaOcitanja) ispraviStaro(n int, i models.IspravljenoOcitanje) {
	ctx := context.Background()
	tx, err := m.cv[n].db.BeginTx(ctx, nil)
	if err != nil {
		m.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	var id string
	err = tx.QueryRowContext(ctx, `SELECT id FROM readings WHERE id = ? AND source = ? AND level_cm IS NOT NULL AND NOT `+models.UvjetZamijenjenog("readings"),
		i.ID.String(), models.ReadingSourceImport).Scan(&id)
	if err != nil {
		return
	}
	if _, err := tx.ExecContext(ctx, `UPDATE readings SET level_cm = ?, sirovo_cm = ?, updated_at = ? WHERE id = ?`,
		i.LevelCm, i.SirovoCm, time.Now().UTC(), i.ID.String()); err != nil {
		m.t.Fatal(err)
	}
	if _, err := m.repo[n].zabiljeziUTx(ctx, tx, i.ID.String()); err != nil {
		m.t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		m.t.Fatal(err)
	}
}

// auto je ispravak kakav upisuje program (uskladjeno u javnivodostaji).
func (m *mrezaOcitanja) auto(n int, z *zapisTesta, rd *models.Reading, p int) bool {
	if rd == nil || rd.LevelCm == nil {
		return false
	}
	sirovo := *rd.LevelCm
	if rd.SirovoCm != nil {
		sirovo = *rd.SirovoCm
	}
	novo := sirovo + p
	if novo == *rd.LevelCm || rd.SirovoCm == nil && p == 0 {
		return false
	}
	i := models.IspravljenoOcitanje{ID: z.id, LevelCm: novo, PomakCm: p}
	if p != 0 {
		i.SirovoCm = &sirovo
	}
	prije := m.zadnja(n, z.id)
	if m.staroIzdanje(n) {
		m.ispraviStaro(n, i)
	} else if err := m.repo[n].IspraviTelemetriju(context.Background(), []models.IspravljenoOcitanje{i}, nil); err != nil {
		m.t.Fatal(err)
	}
	if m.zadnja(n, z.id) == prije {
		return false
	}
	m.biljezi(z, n, "auto %d/%v", novo, formatBroja(i.SirovoCm))
	return true
}

func formatBroja(p *int) string {
	if p == nil {
		return "-"
	}
	return strconv.Itoa(*p)
}

func (m *mrezaOcitanja) radnja(n int, z *zapisTesta) {
	ctx := context.Background()
	rd, err := m.repo[n].Get(ctx, z.id)
	if err != nil {
		m.t.Fatal(err)
	}
	covjek := func(vrst string, cm int) {
		z.cov = append(z.cov, korakOsobe{m.zadnja(n, z.id), vrst, cm})
		m.biljezi(z, n, "%s %d", vrst, cm)
	}
	pomaci := []int{0, -42, 15}
	switch x := m.r.IntN(100); {
	case x < 45:
		m.auto(n, z, rd, pomaci[m.r.IntN(3)])
	case x < 60:
		if rd == nil || rd.LevelCm == nil {
			return
		}
		if m.r.IntN(2) == 0 {
			if err := m.repo[n].ObrisiKao(ctx, z.id, "osoba"); err != nil {
				m.t.Fatal(err)
			}
			covjek("brisanje", 0)
			return
		}
		rd.LevelCm = nil
		if err := m.repo[n].Update(ctx, rd); err != nil {
			m.t.Fatal(err)
		}
		covjek("praznjenje", 0)
	case x < 80:
		if rd == nil {
			return
		}
		v := z.l + append(pomaci, 77)[m.r.IntN(4)]
		if rd.LevelCm != nil && *rd.LevelCm == v {
			return
		}
		rd.LevelCm = &v
		if err := m.repo[n].Update(ctx, rd); err != nil {
			m.t.Fatal(err)
		}
		covjek("upis", v)
	case x < 86:
		if rd == nil || os.Getenv("BEZ_BILJESKE") != "" {
			return
		}
		rd.Note = fmt.Sprintf("napomena %d", m.korak)
		if err := m.repo[n].Update(ctx, rd); err != nil {
			m.t.Fatal(err)
		}
		cm := -1
		if rd.LevelCm != nil {
			cm = *rd.LevelCm
		}
		covjek("biljeska", cm)
	case x < 93:
		// uklanjanje alatom, koje ostavlja trag pa se može vratiti
		if rd == nil || rd.LevelCm == nil {
			return
		}
		if err := m.repo[n].IspraviPreuzeta(ctx, IspravakOcitanja{Radnja: RadnjaUkloni, Uvjet: UvjetSve},
			[]StavkaIspravka{{ID: z.id.String(), Letva: m.letva.Code, Kad: z.kad, Stara: float64(*rd.LevelCm)}}, "p-1", time.Now()); err != nil {
			m.t.Fatal(err)
		}
		covjek("praznjenje", 0)
	default:
		st, _, err := m.repo[n].PlanVracanja(ctx, []LetvaIspravka{{ID: m.letva.ID.String(), Sifra: m.letva.Code}}, z.kad, z.kad, false, "")
		if err != nil {
			m.t.Fatal(err)
		}
		if len(st) == 0 {
			return
		}
		prije := m.zadnja(n, z.id)
		if err := m.repo[n].Vrati(ctx, st, time.Now()); err != nil {
			m.t.Fatal(err)
		}
		if m.zadnja(n, z.id) != prije {
			covjek("vracanje", int(st[0].Vrijednost))
		}
	}
}

func (m *mrezaOcitanja) sazmi(n int) {
	k, err := SazmiKnjigu(context.Background(), m.cv[n].db, m.cv[n].rec, time.Now().Add(time.Hour))
	if err != nil {
		m.t.Fatal(err)
	}
	if k > 0 {
		for _, z := range m.z {
			m.biljezi(z, n, "SAZMI")
		}
	}
}

func (m *mrezaOcitanja) doMira() {
	for k := 0; k < 40; k++ {
		n := 0
		for a := 0; a < 3; a++ {
			for b := 0; b < 3; b++ {
				if a != b {
					n += m.posalji(a, b, 0)
				}
			}
		}
		if n == 0 {
			return
		}
	}
	m.t.Fatal("razmjena se ne smiri")
}

func (m *mrezaOcitanja) povrsina(n int) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	rows, err := m.cv[n].db.Query(`SELECT id, level_cm, sirovo_cm, note FROM readings`)
	if err != nil {
		m.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, note string
		var l, s *int
		if err := rows.Scan(&id, &l, &s, &note); err != nil {
			m.t.Fatal(err)
		}
		out[uuid.MustParse(id)] = formatBroja(l) + "/" + formatBroja(s) + "/" + note
	}
	return out
}

func sadrzajVerzijeOcitanja(v ledger.Version) string {
	if v.Archived {
		return "nema"
	}
	var rd models.Reading
	if err := json.Unmarshal(v.Payload, &rd); err != nil {
		return "neispravno"
	}
	return formatBroja(rd.LevelCm) + "/" + formatBroja(rd.SirovoCm) + "/" + rd.Note
}

func brojIzOkoline(kljuc string, zadano int) int {
	n, err := strconv.Atoi(os.Getenv(kljuc))
	if err != nil || n == 0 {
		return zadano
	}
	return n
}

func ukloniDatoteku(put string) {
	if err := os.Remove(put); err != nil && !os.IsNotExist(err) {
		return
	}
}

type slucajniPostav struct {
	krugova, pocetni, zapisa, ograda int
	sazimanje, stari                 bool
}

func pokreniSlucajnoOcitanja(t *testing.T, ps slucajniPostav) {
	t.Helper()
	broj := map[string]int{}
	primjeri := map[string][]string{}
	dodaj := func(vrsta string, z *zapisTesta, opis string) {
		broj[vrsta]++
		primjeri[vrsta] = append(primjeri[vrsta], fmt.Sprintf("%v => %s", z.radnj, opis))
	}
	for k := 0; k < ps.krugova; k++ {
		m := novaMrezaOcitanja(t, uint64(ps.pocetni+k), ps.zapisa)
		m.stari = ps.stari
		for m.korak = 0; m.korak < 26; m.korak++ {
			n := m.r.IntN(3)
			if x := m.r.IntN(10); x < 4 {
				b := (n + 1 + m.r.IntN(2)) % 3
				og := 0
				if ps.ograda > 0 {
					og = 1 + m.r.IntN(ps.ograda)
				}
				if m.posalji(n, b, og) > 0 {
					for _, z := range m.z {
						z.radnj = append(z.radnj, fmt.Sprintf("%s>%s", m.cv[n].rec.Cvor(), m.cv[b].rec.Cvor()))
					}
				}
			} else if x == 4 && ps.sazimanje {
				m.sazmi(n)
			} else {
				for _, z := range m.z {
					if m.r.IntN(4) == 0 {
						m.poStarom(n, func() { m.radnja(n, z) })
					}
				}
			}
		}
		m.doMira()
		pov := [3]map[uuid.UUID]string{m.povrsina(0), m.povrsina(1), m.povrsina(2)}
		po := map[string][]ledger.Version{}
		for _, v := range m.sve {
			po[v.EntityID] = append(po[v.EntityID], v)
		}
		daj := func(x map[uuid.UUID]string, id uuid.UUID) string {
			if s, ok := x[id]; ok {
				return s
			}
			return "nema"
		}
		for _, z := range m.z {
			vs := po[z.id.String()]
			sort.Slice(vs, func(i, j int) bool { return vs[i].VersionID > vs[j].VersionID })
			broj["povijesti"]++
			if len(vs) > 1 {
				broj["povijesti s više verzija"]++
			}
			s := [3]string{daj(pov[0], z.id), daj(pov[1], z.id), daj(pov[2], z.id)}
			opis := fmt.Sprintf("a=%s b=%s c=%s; zadnja verzija %s", s[0], s[1], s[2], sadrzajVerzijeOcitanja(vs[0]))
			if m.stari && s[0] == s[1] && s[1] != s[2] {
				broj["staro računalo c pokazuje drugo nego a i b"]++
				if s[0] == "nema" || s[0][0] == '-' {
					broj["  od toga: a i b obrisano/prazno, c broj"]++
				}
			} else if s[0] != s[1] || s[1] != s[2] {
				dodaj("RAZLIČITA POVRŠINA", z, opis)
			}
			if len(z.cov) == 0 {
				continue
			}
			sort.Slice(z.cov, func(i, j int) bool { return z.cov[i].vid < z.cov[j].vid })
			c := z.cov[len(z.cov)-1]
			opis += fmt.Sprintf("; zadnja osoba: %s %d", c.vrst, c.cm)
			top := sadrzajVerzijeOcitanja(vs[0])
			for i := range s {
				if m.staroIzdanje(i) {
					continue
				}
				imaBroj := func(x string) bool {
					return x != "nema" && len(x) > 0 && x[:len(strconv.Itoa(c.cm))] == strconv.Itoa(c.cm)
				}
				switch c.vrst {
				case "upis", "vracanje":
					if !imaBroj(s[i]) {
						if imaBroj(top) {
							dodaj("NESTAO BROJ OSOBE ("+c.vrst+"), zadnja verzija ga ima", z, opis)
						} else {
							broj["broj osobe prekriven i po starom pravilu"]++
						}
						i = 3
					}
				case "brisanje", "praznjenje":
					if s[i] != "nema" && s[i][0] != '-' {
						if m.stari && vs[0].NodeID == m.cv[2].rec.Cvor() {
							broj["staro izdanje c bez polja program prekrilo brisanje"]++
						} else {
							dodaj("obrisano/ispražnjeno se vratilo", z, opis)
						}
						i = 3
					}
				}
				if i == 3 {
					break
				}
			}
			if (c.vrst == "brisanje" || c.vrst == "praznjenje") && top != "nema" && top[0] != '-' {
				broj["vratilo bi se po starom pravilu"]++
			}
		}
		// ponovno pokretanje ne smije ništa promijeniti
		for n := 0; n < 3; n++ {
			if _, err := ObnoviPovrsinu(context.Background(), m.cv[n].db, m.cv[n].rec); err != nil {
				t.Fatal(err)
			}
			nova := m.povrsina(n)
			for _, z := range m.z {
				if !m.staroIzdanje(n) && daj(nova, z.id) != daj(pov[n], z.id) {
					dodaj("PONOVNO POKRETANJE MIJENJA POVRŠINU", z, fmt.Sprintf("%s: bilo %s, poslije %s", m.cv[n].rec.Cvor(), daj(pov[n], z.id), daj(nova, z.id)))
				}
			}
		}
		if m.stari { // c je nadograđen: površina je upravo obnovljena po novom pravilu
			x, y := m.povrsina(0), m.povrsina(2)
			for _, z := range m.z {
				if daj(x, z.id) != daj(y, z.id) {
					dodaj("POSLIJE NADOGRADNJE c SE I DALJE RAZLIKUJE", z, daj(x, z.id)+" / "+daj(y, z.id))
				}
			}
		}
	}
	var v []string
	for k := range broj {
		v = append(v, k)
	}
	sort.Strings(v)
	for _, k := range v {
		t.Logf("%-70s %d", k, broj[k])
		p := primjeri[k]
		sort.Slice(p, func(i, j int) bool { return len(p[i]) < len(p[j]) })
		for i := 0; i < len(p) && i < 3; i++ {
			t.Logf("      %s", p[i])
		}
		if len(p) > 0 {
			t.Errorf("%s: %d slučajeva (prvi: %s)", k, broj[k], p[0])
		}
	}
}

// TestOcitanjeSlucajno provjerava slučajnim nizovima radnji na tri računala da
// broj osobe nikad ne nestaje, da obrisano/ispražnjeno ne vraća program te da
// sva računala dolaze do iste površine i nakon sažimanja i ponovnog pokretanja.
func TestOcitanjeSlucajno(t *testing.T) {
	if krugova := brojIzOkoline("KRUGOVA", 0); krugova > 0 {
		pokreniSlucajnoOcitanja(t, slucajniPostav{
			krugova:   krugova,
			pocetni:   brojIzOkoline("SJEME", 0),
			zapisa:    brojIzOkoline("ZAPISA", 150),
			ograda:    brojIzOkoline("OGRADA", 0),
			sazimanje: os.Getenv("SAZIMANJE") != "",
			stari:     os.Getenv("STARI") != "",
		})
		return
	}
	t.Run("osnovno", func(t *testing.T) {
		pokreniSlucajnoOcitanja(t, slucajniPostav{krugova: 1, pocetni: 1, zapisa: 35})
	})
	t.Run("sazimanje_i_ograda", func(t *testing.T) {
		pokreniSlucajnoOcitanja(t, slucajniPostav{krugova: 1, pocetni: 11, zapisa: 35, sazimanje: true, ograda: 4})
	})
	t.Run("staro_izdanje", func(t *testing.T) {
		pokreniSlucajnoOcitanja(t, slucajniPostav{krugova: 1, pocetni: 21, zapisa: 35, sazimanje: true, stari: true})
	})
}
