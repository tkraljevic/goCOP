package repository

// Račun gubi upravu, a s drugog računala na njemu čeka isključenje. Ono prolazi i
// kad se ostatak iste promjene odbije. Imena su izmišljena.

import (
	"database/sql"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

const (
	opisLozinkeIIskljucenja = opisLozinke + razmakPromjena + opisIskljucen
	opisDobivaZastavicu     = "dobiva zastavicu globalnog administratora"
)

// Kako god je isključenje spojeno s lozinkom i što god drugo računalo u
// međuvremenu upiše, račun poslije opoziva svugdje ostaje isključen, a lozinka i
// ime su oni koji vrijede. Isključenje koje je isto računalo povuklo ne provodi se.
func TestGubitakUpraveIskljucenjeUvijekProlazi(t *testing.T) {
	lozinka := func(u *models.User) { u.PasswordHash = "s-laptopa" }
	iskljuci := func(u *models.User) { u.IsActive = false }
	oboje := func(u *models.User) { u.IsActive, u.PasswordHash = false, "s-laptopa" }
	ime := func(u *models.User) { u.FullName = "Ana Horvat" }
	for sto, x := range map[string]struct {
		sLaptopa, izUreda []func(u *models.User)
		treba, ime        string
		odbijene          []string
	}{
		"lozinka pa isključenje": {sLaptopa: []func(u *models.User){lozinka, iskljuci}, treba: "prava/0", ime: "Ana Anić",
			odbijene: []string{opisLozinke, opisLozinkeIIskljucenja}},
		"isključenje pa lozinka": {sLaptopa: []func(u *models.User){iskljuci, lozinka}, treba: "prava/0", ime: "Ana Anić",
			odbijene: []string{opisLozinke}},
		"oboje zajedno": {sLaptopa: []func(u *models.User){oboje}, treba: "prava/0", ime: "Ana Anić",
			odbijene: []string{opisLozinkeIIskljucenja}},
		"oboje, a u uredu ime": {sLaptopa: []func(u *models.User){oboje}, izUreda: []func(u *models.User){ime}, treba: "prava/0",
			ime: "Ana Horvat", odbijene: []string{opisLozinkeIIskljucenja}},
		"samo isključenje, a u uredu ime": {sLaptopa: []func(u *models.User){iskljuci}, izUreda: []func(u *models.User){ime},
			treba: "prava/0", ime: "Ana Horvat"},
		"isključenje povučeno": {sLaptopa: []func(u *models.User){iskljuci, func(u *models.User) { u.IsActive = true }},
			treba: "prava/1", ime: "Ana Anić"},
	} {
		t.Run(sto, func(t *testing.T) {
			g := saUpravom(t, noviRacun("ana.anic"))
			for _, izmjena := range x.sLaptopa {
				g.m.izmijeniNa(t, g.laptop, g.u.ID, izmjena)
			}
			for _, izmjena := range x.izUreda {
				g.m.izmijeniNa(t, g.ured, g.u.ID, izmjena)
			}
			razmijeniKanalom(t, g.m.sva())
			novaMilisekunda()
			g.opozivOstavlja(t, x.treba, x.ime, x.odbijene...)
		})
	}
}

// Zastavica globalnog administratora čekala bi i poslije opoziva. Uz isključenje se
// odbije, pa je i na računalu koje ju je upisalo račun isključen, a odbijena se vidi
// među odlukama.
func TestGubitakUpraveIskljucenjeUzZastavicu(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.IsGlobalAdmin = true })
	g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.IsActive, u.PasswordHash = false, "s-laptopa" })
	razmijeniKanalom(t, g.m.sva())
	novaMilisekunda()
	g.opozivOstavlja(t, "prava/0", "Ana Anić", opisDobivaZastavicu, opisLozinkeIIskljucenja)
}

// Isključenje koje čeka uz novu lozinku provede se i kad je administrator ranije
// odbio isključenje istog računa s drugog računala
func TestGubitakUpraveIskljucenjePoslijeOdbijenog(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.PasswordHash = "iz-ureda" })
	posaljiKanalom(t, g.ured, g.k, "")
	g.potvrdi(t, EntityUsers, false)
	g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.IsActive = false })
	posaljiKanalom(t, g.ured, g.k, "")
	nuzno(t, OdbijPromjenuPrava(ctxRaz, g.k.db, g.k.rec, g.m.potpis, cekaju(t, g.k)[0].VersionID, tkoOdlucuje))
	novaMilisekunda()
	g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.IsActive, u.PasswordHash = false, "s-laptopa" })
	razmijeniKanalom(t, g.m.sva())
	novaMilisekunda()
	g.opozivOstavlja(t, "iz-ureda/0", "Ana Anić", opisIskljucen, opisLozinkeIIskljucenja)
}

// Isključenje vrijedi i kad je drugo računalo upisalo ime dok mu je sat išao
// naprijed, pa ta izmjena stoji iza svega što se upiše sada
func TestGubitakUpraveIskljucenjeUzSatDrugogRacunala(t *testing.T) {
	for _, pomak := range []time.Duration{2 * time.Hour, 72 * time.Hour} {
		t.Run(pomak.String(), func(t *testing.T) {
			g := saUpravom(t, noviRacun("ana.anic"))
			g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.IsActive, u.PasswordHash = false, "s-laptopa" })
			uzSat(pomak, func() {
				g.m.izmijeniNa(t, g.ured, g.u.ID, func(u *models.User) { u.FullName = "Ana Horvat" })
			})
			drugi := noviRacun("iva.ivic") // sama za sebe verzija iz budućnosti ne putuje
			nuzno(t, g.m.racuni(g.ured).CreateUser(&drugi, nil))
			razmijeniKanalom(t, g.m.sva())
			novaSekunda()
			nuzno(t, g.m.racuni(g.k).RevokeDuty(g.d.ID))
			g.ostajeSvugdje(t, "prava/0", opisLozinkeIIskljucenja)
		})
	}
}

// Račun koji je zadnji mijenjao noviji program ovaj ne smije mijenjati. Opoziv i
// tada prođe, a isključenje vrijedi po potpisu na ranijoj verziji, pa odbijena
// promjena na popisu još nosi samo lozinku.
func TestGubitakUpraveIskljucenjeUzNovijiProgram(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.IsActive, u.PasswordHash = false, "s-laptopa" })
	posaljiKanalom(t, g.laptop, g.k, "")
	uBazi(t, g.k, `UPDATE record_versions SET schema_version = ? WHERE version_id = ?`,
		ledger.ShemaEntiteta(EntityUsers)+1, zadnjaVerzijaRacuna(t, g.k, g.u.ID).VersionID)
	novaSekunda()
	nuzno(t, g.m.racuni(g.k).RevokeDuty(g.d.ID))
	g.ostajeSvugdje(t, "prava/0", opisLozinke)
}

// Greška pri upisu isključenja vraća se, pa se opoziv ne spremi napola
func TestGubitakUpraveIskljucenjeGreskeBaze(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	id := g.u.ID.String()
	upisi := func(v ledger.Version) func(tx *sql.Tx) error {
		return func(tx *sql.Tx) error {
			prava, _ := pravaVerzijeRacuna(zadnjaVerzijaRacuna(t, g.laptop, g.u.ID))
			return upisiSPravima(ctxRaz, tx, g.k.rec, stanjePrava{zadnja: &v}, prava)
		}
	}
	v := zadnjaVerzijaRacuna(t, g.k, g.u.ID)
	necitljiva := v
	necitljiva.Payload = []byte(`{`)
	for sto, x := range map[string]struct {
		upit string
		radi func(tx *sql.Tx) error
	}{
		"stanje": {`DROP TABLE record_versions`, func(tx *sql.Tx) error {
			return racunPrije{id: id, ceka: []string{"x"}}.ostaviIskljucen(ctxRaz, tx, g.k.rec, g.m.potpis)
		}},
		"potpis": {`DROP TABLE record_versions`, func(tx *sql.Tx) error {
			return potpisiZadnju(ctxRaz, tx, g.k.rec, g.m.potpis, id, "")
		}},
		"vlastite": {`DROP TABLE prava_vlastite`, upisi(v)},
		"sadržaj":  {`SELECT 1`, upisi(necitljiva)},
	} {
		err := uTransakciji(t, g.k, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctxRaz, x.upit)
			nuzno(t, err)
			return x.radi(tx)
		})
		if err == nil {
			t.Errorf("%s: greška nije javljena", sto)
		}
	}
}

// Kad se odbijanje ne da upisati, nema ni opoziva: promjena i dalje čeka
func TestGubitakUpraveOdbijanjeNijeUpisano(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	g.m.izmijeniNa(t, g.laptop, g.u.ID, func(u *models.User) { u.PasswordHash = "s-laptopa" })
	posaljiKanalom(t, g.laptop, g.k, "")
	uBazi(t, g.k, `CREATE TRIGGER kvar BEFORE INSERT ON record_versions WHEN NEW.entity = '`+EntityPotvrdePrava+`' AND NEW.entity_id LIKE 'users:%' BEGIN SELECT RAISE(ABORT, 'kvar'); END`)
	if err := g.m.racuni(g.k).RevokeDuty(g.d.ID); err == nil {
		t.Error("greška nije javljena")
	}
	uBazi(t, g.k, `DROP TRIGGER kvar`)
	if ima, n := lozinkaIUkljucen(t, g.k, g.u), len(cekaju(t, g.k)); ima != "prava/1" || n != 1 {
		t.Errorf("račun %q, čeka %d; treba prava/1 i 1", ima, n)
	}
	g.opozovi(t)
	g.ostajeSvugdje(t, "prava/1", opisLozinke)
}
