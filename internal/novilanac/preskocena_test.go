package novilanac

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"
)

// Stara prognoza ima izdanja od 1. do 12. sata osim 6. i 7. Nova je prvi put
// računata u 3. satu, 4. i 9. nije uspjela, 10. nije ni pokrenuta, a 8. i 11.
// imaju napomenu. Zapis uz 5. sat ostao je od računa prije „Generiraj”.
func TestPropusti(t *testing.T) {
	proba, prognoze := probnaBaza(t), praznePrognoze(t)
	pocetak := danUsporedbe.Unix() / 3600
	for h := int64(1); h <= 12; h++ {
		if h != 6 && h != 7 {
			izvrsi(t, prognoze, `INSERT INTO izdanja (izdano, verzija, nastalo) VALUES (?, 1, 0)`, pocetak+h)
		}
	}
	for h, napomena := range map[int64]string{3: "", 5: "", 8: "nema temperature", 11: "nema temperature", 12: ""} {
		izvrsi(t, proba, `INSERT INTO izdanja VALUES (?, 0, '', '', '', '', 0, ?)`, pocetak+h, napomena)
	}
	for h, razlog := range map[int64]string{4: razlogUgasen, 5: razlogZauzet, 9: razlogUgasen} {
		if err := zapisiRazlog(context.Background(), proba, prijeRacuna, pocetak+h, razlog); err != nil {
			t.Fatal(err)
		}
	}
	tekst := func(prognoze *sql.DB, dan string) []string {
		t.Helper()
		p, err := ProcitajPregled(context.Background(), proba, prognoze, dan, dan, false)
		if err != nil {
			t.Fatal(err)
		}
		return p.Tekst()[1:]
	}
	treba := []string{
		"preskočenih izdanja nove prognoze: 3",
		"preskočeno 2 sata (od 10. 3. u 04:00 do 10. 3. u 09:00): program je ugašen usred računa",
		"preskočeno 1 sat (10. 3. u 10:00): razlog nije zapisan, vidi dnevnik programa",
		"bez ijedne prognoze 2 sata (od 10. 3. u 06:00 do 10. 3. u 07:00): program nije radio ili nije bilo novih očitanja",
		"napomena uz 2 sata (od 10. 3. u 08:00 do 10. 3. u 11:00): nema temperature",
	}
	if imam := tekst(prognoze, "2020-03-10"); !slices.Equal(imam, treba) {
		t.Errorf("redci:\n%s", strings.Join(imam, "\n"))
	}
	treba[0] = "preskočenih izdanja nove prognoze: 2"
	if imam := tekst(nil, "2020-03-10"); !slices.Equal(imam, []string{treba[0], treba[1], treba[4]}) {
		t.Errorf("bez baze prognoza:\n%s", strings.Join(imam, "\n"))
	}
	if imam := tekst(prognoze, "2020-03-09"); !slices.Equal(imam, []string{"preskočenih izdanja nove prognoze nema"}) {
		t.Errorf("dan prije prvog računa:\n%s", strings.Join(imam, "\n"))
	}
}

func TestPropustiPrazneProbe(t *testing.T) {
	prognoze := praznePrognoze(t)
	izvrsi(t, prognoze, `INSERT INTO izdanja (izdano, verzija, nastalo) VALUES (?, 1, 0)`, danUsporedbe.Unix()/3600)
	p, err := ProcitajPregled(context.Background(), probnaBaza(t), prognoze, "2020-03-10", "2020-03-10", false)
	if err != nil || len(p.Propusti.BezNove) != 0 {
		t.Errorf("proba još nije pokrenuta, a preskočeno je %v (%v)", p.Propusti, err)
	}
}

func TestPropustiJavljajuGreske(t *testing.T) {
	sat := danUsporedbe.Unix() / 3600
	for ime, pokvari := range map[string]func(proba, prognoze *sql.DB){
		"izdanja":        func(b, _ *sql.DB) { izvrsi(t, b, `DROP TABLE izdanja`) },
		"napomene":       func(b, _ *sql.DB) { izvrsi(t, b, `ALTER TABLE izdanja RENAME napomena TO x`) },
		"razlozi":        func(b, _ *sql.DB) { izvrsi(t, b, `DROP TABLE preskocena`) },
		"stara prognoza": func(_, b *sql.DB) { izvrsi(t, b, `DROP TABLE izdanja`) },
	} {
		proba, prognoze := probnaBaza(t), praznePrognoze(t)
		izvrsi(t, proba, `INSERT INTO izdanja VALUES (?, 0, '', '', '', '', 0, '')`, sat)
		pokvari(proba, prognoze)
		if _, err := citajPropuste(context.Background(), proba, prognoze, sat, sat+24); err == nil {
			t.Errorf("%s: greška nije javljena", ime)
		}
	}
}

// Stari zapisi o preskočenim izdanjima brišu se sa starim izdanjima.
func TestProrijediZapiseOPreskocenima(t *testing.T) {
	proba := probnaBaza(t)
	for _, sat := range []int64{1, danUsporedbe.Unix() / 3600} {
		if err := zapisiRazlog(context.Background(), proba, umjestoRacuna, sat, razlogZauzet); err != nil {
			t.Fatal(err)
		}
	}
	if err := Prorijedi(context.Background(), proba, danUsporedbe.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	provjeriRed(t, proba, "1", `SELECT count(*) FROM preskocena`)
}
