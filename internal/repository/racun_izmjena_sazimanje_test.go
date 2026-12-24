package repository

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Što sažimanje mora zadržati od računa da ono što stigne tek poslije njega
// vrijedi jednako kao na računalu koje nije sažimalo. Razmjena ide po granici
// (posaljiKanalom): cijela knjiga bi vratila i ono što je sažimanje obrisalo.

// razmijeniPoGranici: svako računalo dobije sve što mu nedostaje
func razmijeniPoGranici(t *testing.T, racunala ...*cvor) {
	t.Helper()
	for range 2 {
		for _, a := range racunala {
			for _, b := range racunala {
				if a != b {
					posaljiKanalom(t, a, b, "")
				}
			}
		}
	}
}

func sazmiSve(t *testing.T, c *cvor) {
	t.Helper()
	_, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().Add(time.Hour))
	nuzno(t, err)
}

// pricekaj: sljedeća verzija ima kasnije vrijeme
func pricekaj() { time.Sleep(2 * time.Millisecond) }

// Administratoru se promijeni pristup, a prijavi se na računalu koje se dugo
// nije javilo. Kad se ono javi poslije sažimanja, promjena vrijedi na svim
// računalima i nigdje ništa ne čeka, kome god se javi prvom.
func TestPrijavaKojaStignePoslijeSazimanja(t *testing.T) {
	for naziv, s := range map[string]struct {
		izmjena         func(*models.User)
		stupac, ocekuje string
	}{
		"lozinka":   {func(u *models.User) { u.PasswordHash = "nova" }, "password_hash", "nova"},
		"uprava":    {func(u *models.User) { u.IsGlobalAdmin = false }, "is_global_admin", "0"},
		"isključen": {func(u *models.User) { u.IsActive = false }, "is_active", "0"},
	} {
		for prvo := range 2 {
			m := novaMreza(t, laptopMreze, treceRacunalo)
			k, kasni, trece := m.kljucem, m.ostala[0], m.ostala[1]
			sva := []*cvor{k, kasni, trece}
			for _, c := range sva {
				uzDrugogAdministratora(t, c)
			}
			u := noviAdmin("ana.anic")
			nuzno(t, m.racuni(k).CreateUser(&u, nil))
			razmijeniPoGranici(t, sva...)
			pricekaj()
			izmijeniRacun(t, m.racuni(k), u.ID, s.izmjena)
			pricekaj()
			nuzno(t, m.racuni(kasni).MarkLogin(u.ID, time.Now()))
			pricekaj()
			izmijeniRacun(t, m.racuni(k), u.ID, func(u *models.User) { u.Phone = "2" })
			razmijeniPoGranici(t, k, trece)
			sazmiSve(t, trece)
			sazmiSve(t, k)
			razmijeniPoGranici(t, []*cvor{k, trece}[prvo], kasni)
			razmijeniPoGranici(t, sva...)
			pokreniIznova(t, sva...)
			for _, c := range sva {
				if ima := stupacRacuna(t, c, u.ID, s.stupac); ima != s.ocekuje || stupacRacuna(t, c, u.ID, "phone") != "2" {
					t.Errorf("%s, %s: %s = %q, a treba %q; telefon %q", naziv, c.ime, s.stupac, ima, s.ocekuje, stupacRacuna(t, c, u.ID, "phone"))
				}
				if ceka := cekajuVerzije(t, c); len(ceka) != 0 {
					t.Errorf("%s, %s: čeka %v", naziv, c.ime, ceka)
				}
			}
		}
	}
}
