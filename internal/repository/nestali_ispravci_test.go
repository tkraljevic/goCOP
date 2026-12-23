package repository

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// parVerzija upisuje u knjigu verziju kojoj je sat bio dva sata naprijed i
// ispravak napisan poslije nje, a u poretku ispred
type parVerzija struct {
	entitet, zapis     string
	vidi, pisalo       string // sadržaj
	obrisano, brisanje bool   // vidljiva je brisanje, ispravak je brisanje
	nastao             time.Duration
}

func (p parVerzija) upisi(t *testing.T, c *cvor, n int) (ispravak string) {
	t.Helper()
	sad := time.Now().Add(-24 * time.Hour)
	vidljiva := oznakaU(sad.Add(2*time.Hour), 2*n)
	ispravak = oznakaU(sad, 2*n+1)
	for _, v := range []struct {
		id, cvor, prije, sadrzaj string
		brisanje                 bool
		kad                      time.Time
	}{{vidljiva, "laptop-b", "", p.vidi, p.obrisano, sad}, {ispravak, "laptop-a", vidljiva, p.pisalo, p.brisanje, sad.Add(p.nastao)}} {
		if _, err := c.db.Exec(`INSERT INTO record_versions (version_id, entity, entity_id, node_id, supersedes, archived, payload, created_at, channel)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, '')`, v.id, p.entitet, p.zapis, v.cvor, v.prije, v.brisanje, v.sadrzaj, v.kad.UTC()); err != nil {
			t.Fatal(err)
		}
	}
	return ispravak
}

func nestaliNa(t *testing.T, c *cvor) []NestaoIspravak {
	t.Helper()
	n, err := NestaliIspravci(ctxRaz, c.db, c.rec)
	nuzno(t, err)
	return n
}

// Na popis ide samo ispravak koji nešto mijenja, a administrator ga može
// ponovno upisati
func TestNestaliIspravciZaPopis(t *testing.T) {
	letva, sluzba, akt := uuid.NewString(), uuid.NewString(), uuid.NewString()
	letvaS := func(ime string) string { return `{"id":"` + letva + `","name":"` + ime + `","code":"x"}` }
	aktS := func(status string) string {
		return `{"id":"` + akt + `","status":"` + status + `","napomena":"` + status + `"}`
	}
	for ime, p := range map[string]struct {
		par         parVerzija
		naPopisu    bool
		izPovijesti bool
	}{
		"drugi naziv letve":                 {parVerzija{entitet: EntityStations, zapis: letva, vidi: letvaS("Batina"), pisalo: letvaS("Batina 2")}, true, false},
		"brisanje":                          {parVerzija{entitet: EntityStations, zapis: letva, vidi: letvaS("Batina"), pisalo: letvaS("Batina"), brisanje: true}, true, false},
		"ispravak nakon brisanja":           {parVerzija{entitet: EntityStations, zapis: letva, vidi: letvaS("Batina"), pisalo: letvaS("Batina"), obrisano: true}, true, false},
		"isti sadržaj":                      {parVerzija{entitet: EntityStations, zapis: letva, vidi: letvaS("Batina"), pisalo: letvaS("Batina")}, false, false},
		"oba brisanja":                      {parVerzija{entitet: EntityStations, zapis: letva, vidi: letvaS("Batina"), pisalo: letvaS("B"), obrisano: true, brisanje: true}, false, false},
		"samo vrijeme izmjene":              {parVerzija{entitet: EntitySluzbe, zapis: sluzba, vidi: `{"id":"` + sluzba + `","updated_at":"2026-10-05T10:00:00Z","last_login_at":"2026-10-05T10:00:00Z"}`, pisalo: `{"id":"` + sluzba + `","updated_at":"2026-10-05T11:00:00Z"}`}, false, false},
		"isto vrijeme u drugoj zoni":        {parVerzija{entitet: EntitySluzbe, zapis: sluzba, vidi: `{"id":"` + sluzba + `","x":"2026-10-05T10:00:00Z"}`, pisalo: `{"id":"` + sluzba + `","x":"2026-10-05T12:00:00+02:00"}`}, false, false},
		"prazno polje":                      {parVerzija{entitet: EntitySluzbe, zapis: sluzba, vidi: `{"id":"` + sluzba + `","a":"","b":[],"c":{},"d":null,"e":0}`, pisalo: `{"id":"` + sluzba + `"}`}, false, false},
		"sadržaj druge oznake":              {parVerzija{entitet: EntityStations, zapis: letva, vidi: letvaS("Batina"), pisalo: `{"id":"` + sluzba + `","name":"B"}`}, false, false},
		"model prognoze":                    {parVerzija{entitet: "prognoza_model", zapis: "x", vidi: `{"a":1}`, pisalo: `{"a":2}`}, false, false},
		"brisanje ponovljeno iza tuđeg":     {parVerzija{entitet: EntityStations, zapis: letva, vidi: letvaS("Batina"), pisalo: letvaS("Batina"), brisanje: true, nastao: time.Hour}, false, false},
		"nacrt akta ispred ovjerenog":       {parVerzija{entitet: EntityAkti, zapis: akt, vidi: aktS("OVJEREN"), pisalo: aktS("NACRT")}, true, true},
		"ovjeren akt koji program pokazuje": {parVerzija{entitet: EntityAkti, zapis: akt, vidi: aktS("NACRT"), pisalo: aktS("OVJEREN")}, false, true},
	} {
		c := noviCvor(t, "laptop-c")
		ispravak := p.par.upisi(t, c, 1)
		n := nestaliNa(t, c)
		if !p.naPopisu {
			if len(n) != 0 {
				t.Errorf("%s: na popisu %+v", ime, n)
			}
			continue
		}
		if len(n) != 1 || n[0].Ispravak.VersionID != ispravak || n[0].Vidljiva.NodeID != "laptop-b" || n[0].IzPovijesti != p.izPovijesti {
			t.Errorf("%s: %+v", ime, n)
		}
	}
}

// Račun i dužnost uspoređuju se s onim što program pokazuje: zadnja verzija
// može čekati potvrdu prava. Bez retka na površini zapis je obrisan.
func TestNestaliIspravciRacunaIDuznosti(t *testing.T) {
	c := noviCvor(t, "laptop-c")
	id := osnovaKorisnik.String()
	u, err := getUserTx(ctxRaz, c.db, id)
	nuzno(t, err)
	kakoPise := func(ime string) string {
		x := versionOfUser(u)
		x.FullName = ime
		b, err := json.Marshal(x)
		nuzno(t, err)
		return string(b)
	}
	duznost := uuid.NewString()
	parVerzija{entitet: EntityUsers, zapis: id, vidi: kakoPise("Čeka Potvrdu"), pisalo: kakoPise(u.FullName)}.upisi(t, c, 1)
	parVerzija{entitet: EntityDuties, zapis: duznost, vidi: `{"id":"` + duznost + `"}`, pisalo: `{"id":"` + duznost + `","title":"dežurni"}`}.upisi(t, c, 2)
	n := nestaliNa(t, c)
	if len(n) != 1 || n[0].Ispravak.Entity != EntityDuties || !n[0].Vidljiva.Archived {
		t.Fatalf("popis: %+v", n)
	}
	_, err = c.db.Exec(`UPDATE users SET full_name = 'Treće Ime' WHERE id = ?`, id)
	nuzno(t, err)
	if n = nestaliNa(t, c); len(n) != 2 {
		t.Fatalf("popis nakon izmjene na površini: %+v", n)
	}
	for _, x := range n {
		if r := RazlikaZapisa(x.Ispravak, x.Vidljiva); x.Ispravak.Entity == EntityUsers && (len(r) != 1 || !r["full_name"]) {
			t.Errorf("razlika računa: %v", r)
		}
	}
}

// Na popis ide brisanje lista koji se i dalje vidi i drugi tekst obrasca, a
// ne ide ono što je i u listu kakav vrijedi (nestaloSLista)
func TestNestaliIspravciLista(t *testing.T) {
	id := models.IDListaVodocuvara(ivoIvic, danIve)
	kad := time.Now()
	list := func(opis string) string {
		b, err := json.Marshal(models.VodocuvarskiList{ID: id, UserID: ivoIvic, Datum: danIve, Opis: opis, NapisanoAt: &kad})
		nuzno(t, err)
		return string(b)
	}
	for _, p := range []struct {
		pisalo             string
		brisanje, obrisano bool
		ocekivano          int
	}{{"nasip", false, false, 1}, {"obilazak", false, false, 0}, {"nasip", true, false, 1}, {"nasip", true, true, 0}, {"nasip", false, true, 1}} {
		c := noviCvor(t, "laptop-c")
		parVerzija{entitet: EntityVodocuvarski, zapis: id, vidi: list("obilazak"), pisalo: list(p.pisalo), brisanje: p.brisanje, obrisano: p.obrisano}.upisi(t, c, 1)
		n := nestaliNa(t, c)
		if len(n) != p.ocekivano {
			t.Errorf("%+v: %+v", p, n)
		}
		if len(n) == 1 && (n[0].Vidljiva.Archived != p.obrisano || n[0].IzPovijesti) {
			t.Errorf("%+v: vidljiva %+v", p, n[0])
		}
	}
}

// prodjeVrijeme pomakne sve oznake u knjizi unatrag, kao da je prošlo d
func prodjeVrijeme(t *testing.T, c *cvor, d time.Duration) {
	t.Helper()
	// zamijenjena verzija možda još nije stigla, a i njezina se oznaka pomiče
	rows, err := c.db.Query(`SELECT version_id FROM record_versions UNION SELECT supersedes FROM record_versions WHERE supersedes <> ''`)
	nuzno(t, err)
	var sve []string
	for rows.Next() {
		var o string
		nuzno(t, rows.Scan(&o))
		sve = append(sve, o)
	}
	nuzno(t, rows.Err())
	nuzno(t, rows.Close())
	for _, o := range sve {
		kad, ok := ledger.VrijemeOznake(o)
		if !ok {
			t.Fatalf("oznaka %s", o)
		}
		ms := uint64(kad.Add(-d).UnixMilli())
		nova := fmt.Sprintf("%08x-%04x", ms>>16, ms&0xffff) + o[13:]
		for _, stupac := range []string{"version_id", "supersedes"} {
			_, err := c.db.Exec(`UPDATE record_versions SET `+stupac+` = ? WHERE `+stupac+` = ?`, nova, o)
			nuzno(t, err)
		}
	}
}

// Računalo kojem je sat išao 30 sati naprijed zapisalo je letvu, a nakon što
// je sat namješten, na njemu je letva ispravljena. Kad vrijeme prvog zapisa
// dođe, prihvate ga i druga računala, pa se ispravak nigdje ne vidi: zato
// stoji na popisu na svima. Ponovno upisan ispravak vrijedi svuda.
func TestIspravakNakonSataTridesetSatiNaprijed(t *testing.T) {
	a, b, c := noviCvor(t, "laptop-a"), noviCvor(t, "laptop-b"), noviCvor(t, "laptop-c")
	svi := []*cvor{a, b, c}
	naziv := func(n *cvor) string {
		st, err := NewStationRepository(n.db, n.rec).GetStationByID(ctxRaz, osnovaLetva)
		nuzno(t, err)
		return st.Name
	}
	preimenuj := func(n *cvor, ime string) {
		repo := NewStationRepository(n.db, n.rec)
		st, err := repo.GetStationByID(ctxRaz, osnovaLetva)
		nuzno(t, err)
		st.Name = ime
		nuzno(t, repo.UpdateStation(ctxRaz, st))
	}
	naPopisu := func(kad string, ocekivano ...int) {
		t.Helper()
		for i, n := range svi {
			if p := nestaliNa(t, n); len(p) != ocekivano[i] {
				t.Errorf("%s, %s: na popisu %d, očekivano %d", kad, n.ime, len(p), ocekivano[i])
			}
		}
	}
	preimenuj(b, "Kriva")
	prodjeVrijeme(t, b, -30*time.Hour)
	preimenuj(b, "Prava")
	ispravak, err := b.rec.SinceByNode(ctxRaz, "laptop-b", "", "", 0)
	nuzno(t, err)
	if len(ispravak) != 2 || ispravak[0].Supersedes != ispravak[1].VersionID {
		t.Fatalf("ispravak nije u poretku ispred: %+v", ispravak)
	}
	for _, n := range []*cvor{a, c} { // zapis iz budućnosti razmjena još ne prima
		primi(t, n, ispravak[:1])
		if naziv(n) != "Prava" {
			t.Errorf("%s: letva %q", n.ime, naziv(n))
		}
	}
	naPopisu("dok vrijeme nije došlo", 0, 1, 0)

	for _, n := range svi {
		prodjeVrijeme(t, n, 31*time.Hour)
	}
	posalji(t, b, a)
	posalji(t, b, c)
	for _, n := range svi {
		_, err := ReplaySurface(ctxRaz, n.db, n.rec)
		nuzno(t, err)
		if naziv(n) != "Kriva" {
			t.Errorf("%s: letva %q", n.ime, naziv(n))
		}
	}
	naPopisu("kad je vrijeme došlo", 1, 1, 1)

	preimenuj(c, "Prava")
	posalji(t, c, a)
	posalji(t, c, b)
	for _, n := range svi {
		if naziv(n) != "Prava" {
			t.Errorf("%s: letva nakon ponovnog upisa %q", n.ime, naziv(n))
		}
	}
	naPopisu("nakon ponovnog upisa", 0, 0, 0)
}

// Nečitljiva knjiga ili površina daje grešku, a ne prazan popis
func TestNestaliIspravciGreske(t *testing.T) {
	id := models.IDListaVodocuvara(ivoIvic, danIve)
	for ime, p := range map[string]struct {
		par    parVerzija
		pokvar string
	}{
		"knjiga":  {parVerzija{entitet: EntityStations, zapis: "x", vidi: `{}`, pisalo: `{}`}, `DROP TABLE record_versions`},
		"računi":  {parVerzija{entitet: EntityUsers, zapis: osnovaKorisnik.String(), vidi: `{"id":"` + osnovaKorisnik.String() + `"}`, pisalo: `{"id":"` + osnovaKorisnik.String() + `"}`}, `ALTER TABLE users RENAME COLUMN full_name TO x`},
		"dnevnik": {parVerzija{entitet: EntityVodocuvarski, zapis: id, vidi: `{"id":"` + id + `"}`, pisalo: `{}`, brisanje: true}, ``},
	} {
		c := noviCvor(t, "laptop-c")
		p.par.upisi(t, c, 1)
		if p.pokvar == "" {
			nuzno(t, c.db.Close())
		} else if _, err := c.db.Exec(p.pokvar); err != nil {
			t.Fatal(err)
		}
		if _, err := NestaliIspravci(ctxRaz, c.db, c.rec); err == nil {
			t.Errorf("%s: bez greške", ime)
		}
	}
	c := noviCvor(t, "laptop-c")
	nuzno(t, c.db.Close())
	v := ledger.Version{Entity: EntityVodocuvarski, EntityID: id, Archived: true}
	if _, _, err := listUz(ctxRaz, c.db, v, v); err == nil {
		t.Error("list bez baze: bez greške")
	}
	if _, _, err := vidljivaUz(ctxRaz, c.db, c.rec, v); err == nil {
		t.Error("zapis bez baze: bez greške")
	}
}
