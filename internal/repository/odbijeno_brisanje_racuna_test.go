package repository

// Brisanje računa uprave nosi i brisanje njegovih dužnosti, a o svakom se odlučuje zasebno.
// Imena su izmišljena.

import (
	"database/sql"
	"fmt"
	"reflect"
	"slices"
	"testing"
)

// Ured obriše račun s upravom, a računalo s ključem mreže brisanje odbije. Kojim god redom
// odluke o računu i o dužnosti stigle uredu, zajedno ili odvojeno, račun i dužnost odmah su
// na svim računalima, i na novom. S njima se ne vrati dužnost kojoj je brisanje potvrđeno, ni
// ona koja je prije toga opozvana, pa njezino brisanje odluku nije ni čekalo.
func TestOdbijenoBrisanjeRacunaVracaDuznost(t *testing.T) {
	for ime, x := range map[string]struct{ duznostPrva, potvrdiDuznost bool }{
		"račun pa dužnost": {false, false}, "dužnost pa račun": {true, false}, "brisanje dužnosti potvrđeno": {false, true},
	} {
		for _, zajedno := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, zajedno %v", ime, zajedno), func(t *testing.T) {
				m, k, _, ured := mrezaSUpravom(t)
				u := noviRacun("jura.juric")
				d, opozvana := upravaZa(u.ID), upravaZa(u.ID)
				nuzno(t, m.racuni(k).CreateUser(&u, nil))
				nuzno(t, m.racuni(k).AddDuty(&opozvana))
				nuzno(t, m.racuni(k).AddDuty(&d))
				novaMilisekunda()
				nuzno(t, m.racuni(k).RevokeDuty(opozvana.ID))
				razmijeniKanalom(t, m.sva())
				novaMilisekunda()
				nuzno(t, m.racuni(ured).DeleteUser(u.ID))
				razmijeniKanalom(t, m.sva())
				novaSekunda()

				popis := cekaju(t, k)
				slices.SortFunc(popis, func(a, b PromjenaPrava) int {
					if (a.Entitet == EntityDuties) == x.duznostPrva {
						return -1
					}
					return 1
				})
				for _, p := range popis {
					odluci := OdbijPromjenuPrava
					if x.potvrdiDuznost && p.Entitet == EntityDuties {
						odluci = PotvrdiPromjenuPrava
					}
					nuzno(t, odluci(ctxRaz, k.db, k.rec, m.potpis, p.VersionID, tkoOdlucuje))
					if !zajedno {
						razmijeniKanalom(t, m.sva())
					}
					novaMilisekunda()
				}
				razmijeniKanalom(t, m.sva())
				novo := noviCvor(t, "novo-racunalo")
				uMrezu(t, novo, m.potpis.kljuc.Public)
				posaljiKanalom(t, k, novo, "")
				treba := [][]string{{d.ID.String(), "1"}}
				if x.potvrdiDuznost {
					treba = nil
				}
				n := nizPrava{t: t}
				for _, kada := range []string{"odmah", "poslije pokretanja"} {
					for _, c := range append(m.sva(), novo) {
						if ima := n.redci(c, `SELECT id, is_active FROM duties WHERE user_id = ?`, u.ID.String()); !reflect.DeepEqual(ima, treba) {
							t.Errorf("%s, %s: dužnosti %v, a treba %v", kada, c.ime, ima, treba)
						}
					}
					pokreniIznova(t, append(m.sva(), novo)...)
				}
			})
		}
	}
}

// Kad se odluke o dužnostima obrisanog računa ne daju pročitati, račun se ne vrati bez njih,
// nego povratak javi grešku
func TestOdbijenoBrisanjeNecitljiveOdluke(t *testing.T) {
	m, k, _, ured := mrezaSUpravom(t)
	u := noviRacun("jura.juric")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	for range 2 {
		d := upravaZa(u.ID)
		nuzno(t, m.racuni(k).AddDuty(&d))
	}
	razmijeniKanalom(t, m.sva())
	novaMilisekunda()
	nuzno(t, m.racuni(ured).DeleteUser(u.ID))
	nuzno(t, uTransakciji(t, ured, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctxRaz, `ALTER TABLE prava_vlastite RENAME TO vlastite_drugdje`)
		nuzno(t, err)
		if vratiDjecu(ctxRaz, tx, EntityUsers, u.ID.String()) == nil {
			t.Error("povratak je prošao, a odluke se ne daju pročitati")
		}
		return nil
	}))
}
