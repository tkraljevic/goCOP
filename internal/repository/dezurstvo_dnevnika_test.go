package repository

import (
	"fmt"
	"testing"
	"time"

	"gocop/internal/ledger"
)

// svimRedovima vraća sve redoslijede verzija
func svimRedovima(v []ledger.Version) [][]ledger.Version {
	if len(v) < 2 {
		return [][]ledger.Version{v}
	}
	var out [][]ledger.Version
	for i := range v {
		ostale := append(append([]ledger.Version{}, v[:i]...), v[i+1:]...)
		for _, r := range svimRedovima(ostale) {
			out = append(out, append([]ledger.Version{v[i]}, r...))
		}
	}
	return out
}

// Računalo koje briše dnevnik ne zna za dežurstvo s drugog računala, pa u
// knjizi nema brisanja tog dežurstva. Ono ipak odlazi s dnevnikom, a vrati se
// s njim kad stigne ovjera. Ishod je isti kojim god redom verzije stignu, i
// nakon obnove površine pri pokretanju.
func TestDezurstvoPratiObrisanDnevnik(t *testing.T) {
	sNedovrsenima(t)
	d := ovjerenSDjecom(t, time.Date(2026, 10, 30, 13, 0, 0, 0, time.UTC))
	dnevnik, dezurstvo, brisanje := d.pocetak[0], d.pocetak[3], d.brisanje[len(d.brisanje)-1]
	for _, s := range []struct {
		opis    string
		verzije []ledger.Version
		ostaje  int
	}{
		{"neovjeren", []ledger.Version{dnevnik, dezurstvo, brisanje}, 0},
		{"ovjeren", []ledger.Version{dnevnik, dezurstvo, brisanje, d.ovjera[0]}, 1},
	} {
		for i, red := range svimRedovima(s.verzije) {
			c := noviCvor(t, fmt.Sprintf("cop-%s-%d", s.opis, i))
			for _, v := range red {
				nuzno(t, primiPaket(t, c, v))
			}
			provjeri := func(kad string) {
				t.Helper()
				var dnevnika int
				nuzno(t, c.db.QueryRow(`SELECT count(*) FROM journals WHERE id = ?`, d.j.ID).Scan(&dnevnika))
				if n := brojUDnevniku(t, c, "dezurstva", d.j.ID); n != s.ostaje || dnevnika != s.ostaje {
					t.Errorf("%s, redoslijed %d, %s: dežurstava %d, dnevnika %d, treba %d", s.opis, i, kad, n, dnevnika, s.ostaje)
				}
			}
			provjeri("nakon primanja")
			_, err := ReplaySurface(ctxRaz, c.db, c.rec)
			nuzno(t, err)
			_, err = ObnoviPovrsinu(ctxRaz, c.db, c.rec)
			nuzno(t, err)
			provjeri("nakon obnove površine")
		}
	}
}

// Dežurstvo koje stigne prije svog dnevnika ne čeka ga: odmah je na površini.
func TestDezurstvoPrijeDnevnikaNeCeka(t *testing.T) {
	sNedovrsenima(t)
	d := ovjerenSDjecom(t, time.Date(2026, 10, 30, 13, 0, 0, 0, time.UTC))
	c := noviCvor(t, "cop-prije")
	nuzno(t, primiPaket(t, c, d.pocetak[3]))
	if n := brojUDnevniku(t, c, "dezurstva", d.j.ID); n != 1 || nedovrsen(EntityDezurstva+"|"+d.dezura) {
		t.Errorf("dežurstvo prije dnevnika: na površini %d, čeka %v", n, nedovrsen(EntityDezurstva+"|"+d.dezura))
	}
	nuzno(t, primiPaket(t, c, d.pocetak[0]))
	if n := brojUDnevniku(t, c, "dezurstva", d.j.ID); n != 1 {
		t.Errorf("dežurstvo nakon dolaska dnevnika: na površini %d", n)
	}
}
