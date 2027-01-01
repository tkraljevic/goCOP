package repository

import (
	"database/sql"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Verzija koja stoji iza druge kojoj je sat bio naprijed ima oznaku ispred
// svog vremena nastanka. Pravila koja pitaju kad je nešto napisano gledaju
// zato i vrijeme nastanka.

// pomaknuta je verzija v napisana u trenutku kad, s oznakom za toliko ispred
func pomaknuta(v ledger.Version, kad time.Time, ispred time.Duration, n int) ledger.Version {
	v.VersionID, v.CreatedAt = oznakaU(kad.Add(ispred), n), kad
	return v
}

func imaDezurstvo(t *testing.T, c *cvor, id string) bool {
	t.Helper()
	var ima bool
	nuzno(t, c.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM dezurstva WHERE id = ?)`, id).Scan(&ima))
	return ima
}

// Dežurstvo maknuto prije ovjere ostaje maknuto i kad mu je oznaka brisanja
// iza ovjere; maknuto poslije ovjere bez razloga i dalje se vraća
func TestDezurstvoMaknutoPrijeOvjereSPomaknutomOznakom(t *testing.T) {
	sNedovrsenima(t)
	d := ovjerenSDjecom(t, time.Date(2026, 10, 30, 15, 0, 0, 0, time.UTC))
	for _, s := range []struct {
		opis   string
		kad    time.Time
		ispred time.Duration
		ostaje bool
	}{
		{"maknuto prije ovjere, oznaka iza nje", d.kad.Add(-2 * time.Hour), 20 * time.Hour, false},
		{"maknuto poslije ovjere", d.kad.Add(time.Hour), 20 * time.Hour, true},
	} {
		b := d.pocetak[3]
		b.NodeID, b.Archived = "laptop", true
		b = pomaknuta(b, s.kad, s.ispred, 30)
		for i, paketi := range [][][]ledger.Version{
			{spoji(d.pocetak, d.ovjera), {b}},
			{spoji(d.pocetak, []ledger.Version{b}), d.ovjera},
		} {
			c := noviCvor(t, "cop-dezurstvo-sat")
			for _, p := range paketi {
				nuzno(t, primiPaket(t, c, p...))
			}
			// dežurstvo kojem je brisanje stiglo prije ovjere vraća tek obnova
			// površine pri pokretanju, i kad su satovi točni
			if ima := imaDezurstvo(t, c, d.dezura); ima != s.ostaje && (i == 0 || ima) {
				t.Errorf("%s: dežurstvo u planu %v, očekivano %v", s.opis, ima, s.ostaje)
			}
			_, err := ObnoviPovrsinu(ctxRaz, c.db, c.rec)
			nuzno(t, err)
			if ima := imaDezurstvo(t, c, d.dezura); ima != s.ostaje {
				t.Errorf("%s: nakon obnove površine dežurstvo u planu %v, očekivano %v", s.opis, ima, s.ostaje)
			}
		}
	}
}

// Brisanje cijelog dnevnika s računala koje ovjeru nije imalo prepoznaje se i
// kad je oznaka brisanja dežurstva, ili samog dnevnika, pomaknuta
func TestBrisanjeDnevnikaSPomaknutomOznakom(t *testing.T) {
	sNedovrsenima(t)
	prije := time.Date(2026, 10, 30, 13, 0, 0, 0, time.UTC)
	for _, s := range []struct {
		opis    string
		entitet string
	}{{"pomaknuto dežurstvo", EntityDezurstva}, {"pomaknut dnevnik", EntityJournals}} {
		d := ovjerenSDjecom(t, prije)
		for i, b := range d.brisanje {
			if b.Entity == s.entitet {
				d.brisanje[i] = pomaknuta(b, prije.Add(time.Duration(i)*time.Millisecond), 20*time.Minute, 50+i)
			}
		}
		for red, paketi := range map[string][][]ledger.Version{
			"ovjera pa brisanje": {spoji(d.pocetak, d.ovjera), d.brisanje},
			"brisanje pa ovjera": {spoji(d.pocetak, d.brisanje), d.ovjera},
		} {
			c := noviCvor(t, "cop-brisanje-sat")
			for _, p := range paketi {
				nuzno(t, primiPaket(t, c, p...))
			}
			if n := stanjeOvjerenog(t, c, d); len(n) > 0 {
				t.Errorf("%s, %s: s površine je otišlo %v", s.opis, red, n)
			}
		}
	}
}

func TestKadJeNapisana(t *testing.T) {
	kad := time.Date(2026, 10, 30, 14, 0, 0, 0, time.UTC)
	for _, s := range []struct {
		opis            string
		oznaka, nastala time.Time
		ocekivano       time.Time
	}{
		{"oznaka ispred nastanka", kad.Add(time.Hour), kad, kad},
		{"ponovljeno tuđe brisanje", kad, kad.Add(time.Hour), kad},
		{"ista milisekunda", kad, kad.Add(700 * time.Microsecond), kad},
		{"nastanak u milisekundi prije oznake", kad.Add(time.Millisecond), kad.Add(700 * time.Microsecond), kad},
		{"bez vremena nastanka", kad, time.Time{}, kad},
	} {
		if got := kadJeNapisana(ledger.Version{VersionID: oznakaU(s.oznaka, 1), CreatedAt: s.nastala}); !got.Equal(s.ocekivano) {
			t.Errorf("%s: %v, očekivano %v", s.opis, got, s.ocekivano)
		}
	}
}

// Dionica obrisana s pomaknutom oznakom pa ponovno upisana: epizoda
// proglašena nakon brisanja ostaje, a ona od prije brisanja ne
func TestEpizodaNakonBrisanjaDioniceSPomaknutomOznakom(t *testing.T) {
	sNedovrsenima(t)
	kad := time.Date(2026, 10, 30, 8, 0, 0, 0, time.UTC)
	const prijasnja, nova = "01a0951e-0000-7000-8000-0000000000b1", "01a0951e-0000-7000-8000-0000000000b2"
	dionica := func(opis string) ledger.Version {
		return verzijaZa(t, EntitySections, obrisanaDionica, vid(1), probnaDionica(opis))
	}
	epizoda := func(id string, kad time.Time, n int) ledger.Version {
		return pomaknuta(verzijaZa(t, EntityEpisodes, id, vid(1), probnaEpizoda(id, obrisanaDionica)), kad, 0, n)
	}
	verzije := []ledger.Version{
		pomaknuta(dionica("upisana"), kad, 20*time.Hour, 1),
		epizoda(prijasnja, kad.Add(time.Minute), 2),
		spomenikOd(pomaknuta(dionica("upisana"), kad.Add(time.Hour), 19*time.Hour+2*time.Millisecond, 3)),
		pomaknuta(dionica("ponovno upisana"), kad.Add(2*time.Hour), 18*time.Hour+4*time.Millisecond, 4),
		epizoda(nova, kad.Add(3*time.Hour), 5),
	}
	c := noviCvor(t, "ured")
	for _, v := range verzije {
		nuzno(t, primiPaket(t, c, v))
	}
	d := noviCvor(t, "teren")
	nuzno(t, primiPaket(t, d, verzije...))
	for _, x := range []*cvor{c, d} {
		if !epizodaNaPovrsini(t, x, nova) {
			t.Errorf("%s: epizode proglašene nakon brisanja dionice nema", x.ime)
		}
		if epizodaNaPovrsini(t, x, prijasnja) {
			t.Errorf("%s: epizoda od prije brisanja dionice je na površini", x.ime)
		}
	}
}

// Brisanje i epizoda iz iste milisekunde: odlučuje red oznaka. Epizoda
// proglašena prije brisanja ostaje prije njega i s pomaknutom oznakom.
func TestDionicaObrisanaIstaMilisekunda(t *testing.T) {
	kad := time.Date(2026, 10, 30, 8, 0, 0, 0, time.UTC)
	c := noviCvor(t, "ured")
	e := pomaknuta(verzijaZa(t, EntityEpisodes, "e", vid(1), map[string]string{"id": "e"}), kad, 0, 5)
	ranija := pomaknuta(verzijaZa(t, EntityEpisodes, "f", vid(1), map[string]string{"id": "f"}), kad.Add(-time.Hour), 20*time.Hour, 7)
	izravnoUKnjigu(t, c.db, e, ranija,
		spomenikOd(pomaknuta(verzijaZa(t, EntitySections, "B.16.8", vid(1), models.Section{Code: "B.16.8"}), kad, 0, 6)),
		spomenikOd(pomaknuta(verzijaZa(t, EntitySections, "B.16.9", vid(1), models.Section{Code: "B.16.9"}), kad, 0, 4)))
	nuzno(t, uTransakciji(t, c, func(tx *sql.Tx) error {
		for code, ocekivano := range map[string]bool{"B.16.8": true, "B.16.9": false} {
			if obrisana, err := dionicaObrisanaNakon(ctxRaz, tx, code, e.VersionID); err != nil || obrisana != ocekivano {
				t.Errorf("%s: obrisana %v (%v), očekivano %v", code, obrisana, err, ocekivano)
			}
			if obrisana, err := dionicaObrisanaNakon(ctxRaz, tx, code, ranija.VersionID); err != nil || !obrisana {
				t.Errorf("%s, epizoda od prije brisanja: obrisana %v (%v)", code, obrisana, err)
			}
		}
		return nil
	}))
	tx, err := c.db.Begin()
	nuzno(t, err)
	nuzno(t, tx.Rollback())
	if _, err := dionicaObrisana(ctxRaz, tx, "B.16.8", e.VersionID); err == nil {
		t.Error("čitanje u završenoj transakciji nije javilo grešku")
	}
}
