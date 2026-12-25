package repository

// Račun gubi upravu, a računalo s ključem mreže na njemu ima vlastitu izmjenu bez
// potpisa (npr. ime). Napisana je dok za novu lozinku s laptopa još nije znalo, a
// potpis nije dobila jer ispred nje čeka i promjena iz ureda. Imena su izmišljena.

import (
	"database/sql"
	"testing"
	"time"

	"gocop/internal/models"
)

// saUpravom je mreža u kojoj račun u ima dužnost uprave i lozinku „prava”, a sva
// računala za to znaju
func saUpravom(t *testing.T, u models.User) gubitak {
	t.Helper()
	m, k, laptop, ured := mrezaSUpravom(t)
	g := gubitak{m: m, k: k, laptop: laptop, ured: ured, u: u}
	g.u.PasswordHash = "prava"
	nuzno(t, m.racuni(k).CreateUser(&g.u, nil))
	g.d = upravaZa(g.u.ID)
	nuzno(t, m.racuni(k).AddDuty(&g.d))
	razmijeniKanalom(t, m.sva())
	return g
}

// uzVlastitu: lozinka s laptopa je potvrđena, izmjena iz ureda (izUreda) čeka, a
// iza obje stoji ime upisano na računalu s ključem. Poslije imena, a prije
// razmjene, radi se još ono iz poslije.
func uzVlastitu(t *testing.T, izUreda func(u *models.User), poslije func(g gubitak)) gubitak {
	t.Helper()
	g := saUpravom(t, noviRacun("ana.anic"))
	m, k, laptop, ured := g.m, g.k, g.laptop, g.ured
	m.izmijeniNa(t, laptop, g.u.ID, func(u *models.User) { u.PasswordHash = "s-laptopa" })
	lozinka := zadnjaVerzijaRacuna(t, laptop, g.u.ID).VersionID
	m.izmijeniNa(t, ured, g.u.ID, izUreda)
	m.izmijeniNa(t, k, g.u.ID, func(u *models.User) { u.FullName = "Ana Horvat" })
	if poslije != nil {
		poslije(g)
	}
	posaljiKanalom(t, laptop, k, "")
	posaljiKanalom(t, ured, k, "")
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, lozinka, tkoOdlucuje))
	novaMilisekunda()
	return g
}

// lozinkaIzUreda je promjena koja u uzVlastitu čeka
func lozinkaIzUreda(u *models.User) { u.PasswordHash = "iz-ureda" }

// opozivOstavlja: poslije opoziva račun na svim računalima ima lozinku i
// uključenost treba, ime ime, a odbijene promjene su odbijene. Nova dodjela uprave
// to ne mijenja.
func (g gubitak) opozivOstavlja(t *testing.T, treba, ime string, odbijene ...string) {
	t.Helper()
	nuzno(t, g.m.racuni(g.k).RevokeDuty(g.d.ID))
	g.ostajeSvugdje(t, treba, odbijene...)
	g.m.stupciSvugdje(t, "poslije opoziva", g.u, map[string]string{"full_name": ime, "is_global_admin": "0"})
	novaMilisekunda()
	nova := upravaZa(g.u.ID)
	nuzno(t, g.m.racuni(g.k).AddDuty(&nova))
	g.ostajeSvugdje(t, treba, odbijene...)
	g.m.stupciSvugdje(t, "poslije nove dodjele", g.u, map[string]string{"full_name": ime, "is_global_admin": "0"})
}

// Opoziv uprave ne vraća lozinku od prije potvrđene, a ime iz vlastite izmjene
// i isključenje iz ureda ostaju
func TestGubitakUpraveCuvaPotvrdjenuLozinku(t *testing.T) {
	const opisUreda = opisLozinke + razmakPromjena + opisIskljucen
	for sto, x := range map[string]struct {
		izUreda    func(u *models.User)
		poslije    func(g gubitak)
		treba, ime string
		odbijene   []string
	}{
		"jedna vlastita": {izUreda: lozinkaIzUreda, treba: "s-laptopa/1", ime: "Ana Horvat", odbijene: []string{opisLozinke}},
		"iz ureda i isključenje": {izUreda: func(u *models.User) { u.IsActive, u.PasswordHash = false, "iz-ureda" },
			treba: "s-laptopa/0", ime: "Ana Horvat", odbijene: []string{opisUreda}},
		"dvije vlastite": {izUreda: lozinkaIzUreda, poslije: func(g gubitak) {
			g.m.izmijeniNa(t, g.k, g.u.ID, func(u *models.User) { u.FullName = "Ana Marić" })
		}, treba: "s-laptopa/1", ime: "Ana Marić", odbijene: []string{opisLozinke, opisLozinke}},
		"iza nje još jedna iz ureda": {izUreda: lozinkaIzUreda, poslije: func(g gubitak) {
			g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.IsActive, u.PasswordHash = false, "prava" })
		}, treba: "s-laptopa/0", ime: "Ana Anić", odbijene: []string{opisLozinke, opisUreda}},
	} {
		t.Run(sto, func(t *testing.T) {
			g := uzVlastitu(t, x.izUreda, x.poslije)
			g.opozivOstavlja(t, x.treba, x.ime, x.odbijene...)
		})
	}
}

// Lozinka postavljena na računalu s ključem dok program nije radio ostaje i kad
// uprava ode prije nego što dobije potpis
func TestGubitakUpraveCuvaOporavljenuLozinku(t *testing.T) {
	g := cekaPristup(t)
	g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.IsActive, u.PasswordHash = true, "iz-ureda" })
	posaljiKanalom(t, g.laptop, g.k, "")
	g.potvrdi(t, EntityUsers, false)
	nuzno(t, NewUserRepository(g.k.db, g.k.rec).ChangePassword(g.u.ID, "oporavljena"))
	razmijeniKanalom(t, g.m.sva())
	nuzno(t, g.m.racuni(g.k).RevokeDuty(g.d.ID))
	g.ostajeSvugdje(t, "oporavljena/1")
}

// Zastavica globalnog administratora traži potvrdu i kad uprave nema. Opoziv je ne
// potvrdi, ali ni ne makne s popisa.
func TestGubitakUpraveNePotvrdjujeZastavicu(t *testing.T) {
	g := uzVlastitu(t, func(u *models.User) { u.IsGlobalAdmin = true }, nil)
	nuzno(t, g.m.racuni(g.k).RevokeDuty(g.d.ID))
	razmijeniKanalom(t, g.m.sva())
	for _, c := range g.m.sva() {
		if ima, z := lozinkaIUkljucen(t, c, g.u), stupacRacuna(t, c, g.u.ID, "is_global_admin"); ima != "s-laptopa/1" || z != "0" {
			t.Errorf("%s: račun %q, zastavica %q; treba s-laptopa/1 i 0", c.ime, ima, z)
		}
	}
	if p := g.m.cekajuUzKljuc(t, g.k); len(p) != 1 || p[0].Promjene != "dobiva zastavicu globalnog administratora" {
		t.Errorf("čeka %+v, a treba zastavica", p)
	}
}

// Isključenje iz ureda se s opozivom provede i kad iza njega stoji vlastita
// izmjena napisana dok za njega računalo s ključem još nije znalo
func TestGubitakUpraveProvodiOduzimanjeIzaVlastite(t *testing.T) {
	g := cekaPristup(t)
	posaljiKanalom(t, g.laptop, g.k, "")
	g.potvrdi(t, EntityUsers, false)
	razmijeniKanalom(t, g.m.sva())
	g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.IsActive = false })
	g.m.izmijeniNa(t, g.k, g.u.ID, func(u *models.User) { u.FullName = "Ana Horvat" })
	razmijeniKanalom(t, g.m.sva())
	if ima := lozinkaIUkljucen(t, g.k, g.u); ima != "s-laptopa/1" || len(cekaju(t, g.k)) != 1 {
		t.Fatalf("prije opoziva račun %q, čeka %d; treba s-laptopa/1 i 1", ima, len(cekaju(t, g.k)))
	}
	g.opozivOstavlja(t, "s-laptopa/0", "Ana Horvat")
}

// Opoziv ne zapne ni kad je na računu izmjena s oznakom iz budućnosti, a vlastita
// izmjena ni tada ne vraća staru lozinku
func TestGubitakUpraveUzVlastituISatDrugogRacunala(t *testing.T) {
	for _, pomak := range []time.Duration{2 * time.Hour, 72 * time.Hour} {
		t.Run(pomak.String(), func(t *testing.T) {
			g := uzVlastitu(t, lozinkaIzUreda, nil)
			uzSat(pomak, func() {
				g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.PasswordHash = "iz-sutra" })
			})
			drugi := noviRacun("iva.ivic") // sama za sebe verzija iz budućnosti ne putuje
			nuzno(t, g.m.racuni(g.ured).CreateUser(&drugi, nil))
			posaljiKanalom(t, g.ured, g.k, "")
			novaSekunda()
			nuzno(t, g.m.racuni(g.k).RevokeDuty(g.d.ID))
			g.ostajeSvugdje(t, "s-laptopa/1", opisLozinke, opisLozinke)
		})
	}
}

// Isto vrijedi kad je opoziv i ime upisalo računalo koje ključ dobije tek poslije
func TestGubitakUpraveUzVlastituIPreuzetKljuc(t *testing.T) {
	g := cekaPristup(t)
	g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.IsActive = false })
	g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.FullName = "Ana Horvat" })
	razmijeniKanalom(t, g.m.sva())
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, g.k.db, g.k.rec, g.m.potpis, cekaju(t, g.k)[1].VersionID, tkoOdlucuje))
	razmijeniKanalom(t, g.m.sva())
	nuzno(t, g.m.racuni(g.ured).RevokeDuty(g.d.ID))
	_, err := PotpisiStanjePrava(ctxRaz, g.ured.db, g.ured.rec, g.m.potpis)
	nuzno(t, err)
	g.ostajeSvugdje(t, "s-laptopa/0")
	g.m.stupciSvugdje(t, "poslije opoziva", g.u, map[string]string{"full_name": "Ana Horvat"})
}

// Greška pri čitanju vlastite izmjene vraća se, pa se opoziv ne
// spremi napola
func TestGubitakUpraveVlastitaGreskeBaze(t *testing.T) {
	g := uzVlastitu(t, lozinkaIzUreda, nil)
	id := g.u.ID.String()
	for sto, upit := range map[string]string{"knjiga": `DROP TABLE record_versions`, "vlastite": `DROP TABLE prava_vlastite`} {
		if err := uTransakciji(t, g.k, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctxRaz, upit)
			nuzno(t, err)
			_, err = vlastitaBezUprave(ctxRaz, tx, id, false)
			return err
		}); err == nil {
			t.Errorf("%s: greška pri čitanju nije javljena", sto)
		}
	}
}

// Laptop skine zastavicu pa isključi račun, a računalo s ključem je poslije toga
// upisalo ime. Kad potvrdi skidanje i opozove dužnost uprave, ime dobije potpis i
// ni na jednom računalu ništa ne čeka, pa se račun može mijenjati.
func TestGubitakUpravePotpisujePreostaluVlastitu(t *testing.T) {
	g := saUpravom(t, noviAdmin("iva.ivic"))
	m, k, laptop, ured := g.m, g.k, g.laptop, g.ured
	m.izmijeniNa(t, laptop, g.u.ID, func(u *models.User) { u.IsGlobalAdmin = false })
	m.izmijeniNa(t, laptop, g.u.ID, func(u *models.User) { u.IsActive = false })
	m.izmijeniNa(t, k, g.u.ID, func(u *models.User) { u.FullName = "Iva Horvat" })
	razmijeniKanalom(t, m.sva())
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, cekaju(t, k)[1].VersionID, tkoOdlucuje))
	novaMilisekunda()
	nuzno(t, m.racuni(k).RevokeDuty(g.d.ID))
	g.ostajeSvugdje(t, "prava/0")
	m.stupciSvugdje(t, "poslije opoziva", g.u, map[string]string{"full_name": "Iva Horvat", "is_global_admin": "0"})
	nuzno(t, m.racuni(ured).ChangePassword(g.u.ID, "nova"))
}

// Lozinka s laptopa koju je administrator odbio ostaje odbijena i kad ju je laptop
// poslije ponovio uz telefon, a uz opoziv se potpiše vlastita izmjena između njih
func TestGubitakUpraveOdbijenaOstajeOdbijena(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.PasswordHash = "iz-ureda" })
	g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.PasswordHash = "s-laptopa" })
	g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.IsActive = false })
	g.m.izmijeniNa(t, g.k, g.u.ID, func(u *models.User) { u.FullName = "Ana Horvat" })
	g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.Phone = "031 000 000" })
	posaljiKanalom(t, g.ured, g.k, "")
	posaljiKanalom(t, g.laptop, g.k, "")
	popis := cekaju(t, g.k) // novije prvo: telefon, isključenje, lozinka s laptopa, lozinka iz ureda
	if len(popis) != 4 {
		t.Fatalf("čeka %+v, a trebaju četiri promjene", popis)
	}
	nuzno(t, PotvrdiPromjenuPrava(ctxRaz, g.k.db, g.k.rec, g.m.potpis, popis[3].VersionID, tkoOdlucuje))
	nuzno(t, OdbijPromjenuPrava(ctxRaz, g.k.db, g.k.rec, g.m.potpis, popis[2].VersionID, tkoOdlucuje))
	novaSekunda()
	nuzno(t, g.m.racuni(g.k).RevokeDuty(g.d.ID))
	g.ostajeSvugdje(t, "iz-ureda/0", opisLozinke, opisPristupa)
}
