package repository

// Računalo s ključem mreže vraćeno je iz starije kopije, pa svoje odluke opet dobije od
// drugih. Izmjenu koju je dotad primilo mora prema njima ponovno pregledati. Imena i
// lozinke su izmišljeni.

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
)

// kopija je računalo c kakvo je sad, na svojoj bazi
func kopija(t *testing.T, c *cvor) *cvor {
	t.Helper()
	put := filepath.Join(t.TempDir(), "kopija.db")
	uBazi(t, c, `VACUUM INTO ?`, put)
	baza, err := db.OpenDB(put)
	nuzno(t, err)
	t.Cleanup(func() { _ = baza.Close() })
	k := naBazi(c.ime, baza)
	k.potpis = c.potpis
	return k
}

// vrati: računalo s ključem mreže od sada je kopija k
func (g gubitak) vrati(t *testing.T, k *cvor) gubitak {
	t.Helper()
	g.m.kljucem, g.k = k, k
	pokreniIznova(t, k)
	return g
}

// posaljiKojihNema šalje računalu b verzije koje ima a, a b nema. Kad vraćeno računalo nešto
// napiše, po granici razmjene se ne vidi da mu starije vlastite verzije fale (u programu to
// javljaju rupe), pa posaljiKanalom ovdje nije dovoljan.
func posaljiKojihNema(t *testing.T, a, b *cvor) {
	t.Helper()
	ima, err := b.rec.Since(ctxRaz, "", 0)
	nuzno(t, err)
	verzije, err := a.rec.Since(ctxRaz, "", 0)
	nuzno(t, err)
	primi(t, b, slices.DeleteFunc(verzije, func(v ledger.Version) bool {
		return slices.ContainsFunc(ima, func(x ledger.Version) bool { return x.VersionID == v.VersionID })
	}))
}

// vracenoPrima su redoslijedi kojima vraćeno računalo s ključem dobije izmjenu s laptopa i
// svoje odluke, koje ured ima
var vracenoPrima = map[string]func(t *testing.T, g gubitak){
	"najprije laptop": func(t *testing.T, g gubitak) {
		posaljiKanalom(t, g.laptop, g.k, "")
		posaljiKojihNema(t, g.ured, g.k)
	},
	"najprije ured": func(t *testing.T, g gubitak) {
		posaljiKojihNema(t, g.ured, g.k)
		posaljiKanalom(t, g.laptop, g.k, "")
	},
	"oboje od ureda": func(t *testing.T, g gubitak) {
		posaljiKanalom(t, g.laptop, g.ured, "")
		posaljiKojihNema(t, g.ured, g.k)
	},
	"potpis i pokretanje između": func(t *testing.T, g gubitak) {
		posaljiKanalom(t, g.laptop, g.k, "")
		pokreniIznova(t, g.k)
		_, err := PotpisiStanjePrava(ctxRaz, g.k.db, g.k.rec, g.m.potpis)
		nuzno(t, err)
		posaljiKojihNema(t, g.ured, g.k)
	},
	"program stao uz odluke": func(t *testing.T, g gubitak) {
		posaljiKanalom(t, g.laptop, g.k, "")
		uKnjigu(t, g.ured, g.k)
		pokreniIznova(t, g.k)
	},
	"račun između mijenjan": func(t *testing.T, g gubitak) {
		posaljiKanalom(t, g.laptop, g.k, "")
		g.staraIzmjena(t, g.k)
		novaMilisekunda()
		posaljiKojihNema(t, g.ured, g.k)
	},
	"prijava između": func(t *testing.T, g gubitak) {
		posaljiKanalom(t, g.laptop, g.k, "")
		nuzno(t, g.m.racuni(g.k).MarkLogin(g.u.ID, satOdluke()))
		novaMilisekunda()
		posaljiKojihNema(t, g.ured, g.k)
	},
}

// Ni zamijenjena lozinka ni isključen račun ne vrate se, kojim god redom vraćeno računalo
// primilo svoje odluke i izmjenu napisanu bez znanja o njima, ni kad mu opoziv stigne
// zasebno
func TestVracenaKopijaPregledaPonovno(t *testing.T) {
	for _, odluka := range []string{"samo nova lozinka", "samo isključen", "odbijena lozinka, pa isključen"} {
		x := odlukePrijeOpoziva[odluka]
		for red, primi := range vracenoPrima {
			if odluka == "odbijena lozinka, pa isključen" && red == "račun između mijenjan" {
				continue // odbijena lozinka ondje opet čeka odluku, pa se račun ne može mijenjati
			}
			for _, opoziv := range []string{"prije izmjene", "poslije izmjene", "stigne zasebno"} {
				if odluka != "samo nova lozinka" && opoziv == "poslije izmjene" {
					continue // ne ovisi o tome što je odlučeno
				}
				t.Run(odluka+", "+red+", opoziv "+opoziv, func(t *testing.T) {
					g := saUpravom(t, noviRacun("ana.anic"))
					vraceno, prije := kopija(t, g.k), g.k
					x.radi(t, g)
					if opoziv == "prije izmjene" {
						g.opozovi(t)
					}
					posaljiKanalom(t, g.k, g.ured, "")
					g.noviTelefon(t, g.laptop)
					if opoziv != "prije izmjene" {
						g.opozovi(t)
					}
					if opoziv != "stigne zasebno" {
						posaljiKanalom(t, prije, g.ured, "")
					}
					g = g.vrati(t, vraceno)
					primi(t, g)
					if opoziv == "stigne zasebno" {
						posaljiKanalom(t, prije, g.ured, "")
						posaljiKojihNema(t, g.ured, g.k)
					}
					g.svugdjeJe(t, x.treba)
				})
			}
		}
	}
}

// Ono što je ispravno ostaje: nova lozinka, isključenje, i račun koji je opet uključen uz
// znanje o odluci. Ništa se ne odbije.
func TestVracenaKopijaIspravnoOstaje(t *testing.T) {
	for ime, x := range map[string]struct {
		odluka string
		radi   func(t *testing.T, g gubitak)
		treba  string
		ceka   bool // dok vraćeno računalo ne zna za opoziv, čeka odluku, pa se uz opoziv odbije
	}{
		"nova lozinka s laptopa": {"samo nova lozinka", func(t *testing.T, g gubitak) { g.novaLozinka(t, g.laptop, "s-laptopa") }, "s-laptopa/1", true},
		"isključen na laptopu": {"samo nova lozinka", func(t *testing.T, g gubitak) {
			posaljiKanalom(t, g.ured, g.laptop, "")
			g.iskljuci(t, g.laptop)
		}, "s-kljuca/0", false},
		"opet uključen na laptopu": {"samo isključen", func(t *testing.T, g gubitak) {
			posaljiKanalom(t, g.ured, g.laptop, "")
			g.ukljuci(t, g.laptop)
		}, "prava/1", false},
	} {
		for red, primi := range vracenoPrima {
			if red == "račun između mijenjan" || x.ceka && red != "najprije ured" && red != "oboje od ureda" {
				continue // izmjena između i sama je zastarjela, pa se odbije
			}
			t.Run(ime+", "+red, func(t *testing.T) {
				g := saUpravom(t, noviRacun("ana.anic"))
				vraceno := kopija(t, g.k)
				odlukePrijeOpoziva[x.odluka].radi(t, g)
				g.opozovi(t)
				posaljiKanalom(t, g.k, g.ured, "")
				x.radi(t, g)
				novaMilisekunda()
				g = g.vrati(t, vraceno)
				primi(t, g)
				g.svugdjeJe(t, x.treba)
				if o := odbijeno(t, g.k, g.u); len(o) != 0 {
					t.Errorf("odbijeno %q", o)
				}
			})
		}
	}
}

// Kad se uz odluku izmjene računa ne daju upisati za pregled, ni odluka ne uđe u knjigu,
// pa je ured pošalje opet
func TestVracenaKopijaUzGreskuBaze(t *testing.T) {
	for ime, kvar := range map[string]string{
		"popis":    `CREATE TRIGGER kvar BEFORE INSERT ON racuni_za_pregled WHEN (SELECT node_id FROM record_versions WHERE version_id = NEW.version_id) = 'laptop-dalj' BEGIN SELECT RAISE(ABORT, 'proba kvara'); END`,
		"izmjene":  `CREATE TRIGGER kvar BEFORE INSERT ON racuni_za_pregled BEGIN SELECT RAISE(ABORT, 'proba kvara'); END`,
		"vlastite": `CREATE TRIGGER kvar BEFORE UPDATE ON prava_vlastite BEGIN SELECT RAISE(ABORT, 'proba kvara'); END`,
	} {
		t.Run(ime, func(t *testing.T) {
			g := saUpravom(t, noviRacun("ana.anic"))
			vraceno := kopija(t, g.k)
			g.novaLozinka(t, g.k, "s-kljuca")
			g.opozovi(t)
			posaljiKanalom(t, g.k, g.ured, "")
			g.noviTelefon(t, g.laptop)
			g = g.vrati(t, vraceno)
			posaljiKanalom(t, g.laptop, g.k, "")
			if ime == "vlastite" { // napisana prije nego što je računalo dobilo ključ
				uBazi(t, g.k, `INSERT OR REPLACE INTO prava_vlastite (version_id, kljucem) SELECT version_id, 0 FROM record_versions WHERE entity = ? AND node_id = ?`, EntityUsers, g.k.ime)
			}
			uBazi(t, g.k, kvar)
			verzije, err := g.ured.rec.Since(ctxRaz, "", 0)
			nuzno(t, err)
			prije := brojVerzijaUKnjizi(t, g.k)
			if n, err := g.k.rec.Apply(ctxRaz, verzije); err == nil || n != 0 || brojVerzijaUKnjizi(t, g.k) != prije {
				t.Errorf("primljeno %d, %v, u knjizi %d novih", n, err, brojVerzijaUKnjizi(t, g.k)-prije)
			}
			uBazi(t, g.k, `DROP TRIGGER kvar`)
			posaljiKojihNema(t, g.ured, g.k)
			g.svugdjeJe(t, "s-kljuca/1")
		})
	}
}

// I izmjena koju je vraćeno računalo samo napisalo, prije nego što su mu odluke stigle, ne
// vrati lozinku, a ono što je njome promijenjeno ostane
func TestVracenaKopijaVlastitaIzmjena(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	vraceno := kopija(t, g.k)
	g.novaLozinka(t, g.k, "s-kljuca")
	g.opozovi(t)
	posaljiKanalom(t, g.k, g.ured, "")
	g = g.vrati(t, vraceno)
	g.staraIzmjena(t, g.k)
	novaMilisekunda()
	d := upravaZa(g.u.ID)
	nuzno(t, errors.Join(g.m.racuni(g.k).AddDuty(&d), g.m.racuni(g.k).RevokeDuty(d.ID)))
	posaljiKojihNema(t, g.ured, g.k)
	g.svugdjeJe(t, "s-kljuca/1")
	g.m.stupciSvugdje(t, "na kraju", models.User{ID: g.u.ID}, map[string]string{"mobile_phone": "091 1"})
}

// Ključ mreže mogu držati dva računala. Svako uz odluke drugoga ponovno pregleda račun, ali
// već odbijeno ne odbija opet, pa razmjena stane.
func TestDvaKljucaPregledStane(t *testing.T) {
	g := saUpravom(t, noviRacun("ana.anic"))
	drugi := g.m.potpis
	drugi.cvor = g.ured.ime
	g.ured.potpis = drugi
	_, err := PotpisiStanjePrava(ctxRaz, g.ured.db, g.ured.rec, drugi)
	nuzno(t, err)
	g.novaLozinka(t, g.k, "s-kljuca")
	g.opozovi(t)
	g.noviTelefon(t, g.laptop)
	posaljiKanalom(t, g.laptop, g.ured, "")
	posaljiKanalom(t, g.k, g.ured, "")
	posaljiKanalom(t, g.laptop, g.k, "")
	for range 2 {
		g.svugdjeJe(t, "s-kljuca/1")
		razmijeniKanalom(t, g.m.sva())
	}
	prije := brojVerzijaUKnjizi(t, g.k)
	g.svugdjeJe(t, "s-kljuca/1")
	razmijeniKanalom(t, g.m.sva())
	if n := brojVerzijaUKnjizi(t, g.k); n != prije || len(odbijeno(t, g.k, g.u)) != 1 {
		t.Errorf("u knjizi %d novih verzija, odbijeno %q", n-prije, odbijeno(t, g.k, g.u))
	}
}

// Ured dobije ključ, a odluke dotadašnjeg računala s ključem stignu mu tek poslije toga,
// prije nego što svoje izmjene potpiše ili poslije. Ni njegova ranija izmjena, napisana bez
// znanja o njima, ne vrati lozinku, ni kad dotad o računu nije znao nijednu odluku.
func TestOdlukaStignePoslijeKljuca(t *testing.T) {
	for ime, potpisi := range map[string]bool{"prije potpisa stanja": false, "poslije potpisa stanja": true} {
		t.Run(ime, func(t *testing.T) {
			m, k, laptop, ured := mrezaSUpravom(t)
			g := gubitak{m: m, k: k, laptop: laptop, ured: ured, u: noviRacun("ana.anic")}
			g.u.PasswordHash = "prava"
			nuzno(t, m.racuni(laptop).CreateUser(&g.u, nil))
			razmijeniKanalom(t, m.sva())
			g.d = upravaZa(g.u.ID)
			nuzno(t, m.racuni(k).AddDuty(&g.d))
			g.novaLozinka(t, g.k, "s-kljuca")
			g.opozovi(t)
			g.noviTelefon(t, g.ured)
			g.m.predajKljuc(g.ured)
			pokreniIznova(t, g.ured)
			if potpisi {
				_, err := PotpisiStanjePrava(ctxRaz, g.ured.db, g.ured.rec, g.m.potpis)
				nuzno(t, err)
			}
			posaljiKojihNema(t, g.k, g.ured)
			g.svugdjeJe(t, "s-kljuca/1")
		})
	}
}
