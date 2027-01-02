package repository

// Odluke o pravima kad sat računala s ključem mreže griješi. Imena su
// izmišljena.

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
	_ "unsafe" // go:linkname

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/razmjena"
)

// Sat po kojem nastaju oznake verzija i zadnja vremena koja program pamti do
// ponovnog pokretanja

//go:linkname satOznaka github.com/google/uuid.timeNow
var satOznaka func() time.Time

//go:linkname zadnjaOznaka github.com/google/uuid.lastV7time
var zadnjaOznaka int64

//go:linkname zadnjaKnjige gocop/internal/ledger.zadnjaMs
var zadnjaKnjige atomic.Int64

// noviProces je kao ponovno pokretanje programa: zaboravlja zadnja vremena
func noviProces() {
	zadnjaOznaka = 0
	zadnjaKnjige.Store(0)
}

// uzSat radi f dok sat računala griješi za pomak; program je pokrenut s tim
// satom, a poslije ponovno s točnim
func uzSat(pomak time.Duration, f func()) {
	noviProces()
	satOznaka = func() time.Time { return time.Now().Add(pomak) }
	satOdluke, satIzmjene = satOznaka, satOznaka
	defer func() { satOznaka, satOdluke, satIzmjene = time.Now, time.Now, time.Now; noviProces() }()
	f()
}

// novaIzaPrethodne: nova verzija dobiva oznaku iza prethodne verzije istog
// zapisa i kad je ta malo ispred sata. Bez toga se izmjena prava odbije već
// pri manjem pomaku sata, a ne tek iza ledger.NajviseIzaPrethodne.
const novaIzaPrethodne = true

type slucajSata struct {
	pomak  time.Duration
	odbije bool // ne potpisuje se dok se sat ne popravi
}

// Uprava dana dok je sat išao naprijed oduzima se nakon popravka sata: ili
// oduzimanje vrijedi na svim računalima, ili ga program ne potpiše i kaže zašto
func TestOduzimanjeNakonPopravkaSata(t *testing.T) {
	for _, s := range []slucajSata{{0, false}, {4 * time.Minute, !novaIzaPrethodne}, {10 * time.Minute, !novaIzaPrethodne},
		{2 * time.Hour, !novaIzaPrethodne}, {30 * time.Hour, true}, {48 * time.Hour, true}} {
		t.Run(s.pomak.String(), func(t *testing.T) {
			m := novaMreza(t, laptopMreze, treceRacunalo)
			k := m.kljucem
			uzDrugogAdministratora(t, k)
			u := noviRacun("aanic")
			nuzno(t, m.racuni(k).CreateUser(&u, nil))
			postavi := func(admin bool) error {
				x, err := m.racuni(k).GetUserByID(u.ID)
				nuzno(t, err)
				x.IsGlobalAdmin = admin
				return m.racuni(k).UpdateUser(x)
			}
			uzSat(s.pomak, func() { nuzno(t, postavi(true)) })
			novaSekunda()
			err := postavi(false)
			if errors.Is(err, ErrSatOdluke) != s.odbije {
				t.Fatalf("oduzimanje nakon popravka sata: %v", err)
			}
			if s.odbije {
				if z := stupacRacuna(t, k, u.ID, "is_global_admin"); z != "1" {
					t.Errorf("nepotpisano oduzimanje je na površini: %q", z)
				}
				return
			}
			nuzno(t, err)
			m.svugdjeNakonPokretanja(t, u, "0")
		})
	}
}

// svugdjeNakonPokretanja: zastavica je na svim računalima ista nakon
// razmjene i nakon ponovnog pokretanja, i ništa ne čeka
func (m mrezaRacunala) svugdjeNakonPokretanja(t *testing.T, u models.User, zastavica string) {
	t.Helper()
	svi := append([]*cvor{m.kljucem}, m.ostala...)
	treba := map[string]string{"is_global_admin": zastavica}
	razmijeni := func() { m.razmijeniSve(t) } // odluka s ranijom oznakom granicom ne prođe na treće računalo
	if novaIzaPrethodne {
		razmijeni = func() { razmijeniKanalom(t, svi) }
	}
	razmijeni()
	m.istoNaSvima(t, "nakon razmjene", u, treba)
	m.pokreni(t)
	pokreniIznova(t, svi...)
	razmijeni()
	m.istoNaSvima(t, "nakon pokretanja", u, treba)
}

// Sat kasni kad administrator potvrdi oduzimanje s laptopa: do dana kašnjenja
// potvrda vrijedi, a dalje se ne potpisuje i promjena i dalje čeka
func TestPotvrdaDokSatKasni(t *testing.T) {
	for _, s := range []slucajSata{{-10 * time.Minute, false}, {-2 * time.Hour, false}, {-30 * time.Hour, true}, {-48 * time.Hour, true}} {
		t.Run(s.pomak.String(), func(t *testing.T) {
			m := novaMreza(t, laptopMreze, treceRacunalo)
			k, b := m.kljucem, m.ostala[0]
			svi := append([]*cvor{k}, m.ostala...)
			uzDrugogAdministratora(t, k)
			uzDrugogAdministratora(t, b)
			u := noviAdmin("aanic")
			nuzno(t, m.racuni(k).CreateUser(&u, nil))
			razmijeniKanalom(t, svi)
			m.izmijeniRacun(t, b, u.ID, func(x *models.User) { x.IsGlobalAdmin = false })
			razmijeniKanalom(t, svi)
			ceka := cekajuVerzije(t, k)
			if len(ceka) != 1 {
				t.Fatalf("čeka %v", ceka)
			}
			odluci := func(odluka func() error) error {
				var err error
				uzSat(s.pomak, func() { err = odluka() })
				return err
			}
			potvrdi := func() error { return PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, ceka[0], tkoOdlucuje) }
			odbij := func() error { return OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, ceka[0], tkoOdlucuje) }
			if !s.odbije {
				nuzno(t, odluci(potvrdi))
				m.svugdjeNakonPokretanja(t, u, "0")
				return
			}
			for ime, odluka := range map[string]func() error{"potvrda": potvrdi, "odbijanje": odbij} {
				if err := odluci(odluka); !errors.Is(err, ErrSatOdluke) {
					t.Errorf("%s dok sat kasni: %v", ime, err)
				}
			}
			if n := len(cekajuVerzije(t, k)); n != 1 {
				t.Errorf("nakon odbijenog potpisa čeka %d promjena", n)
			}
			nuzno(t, potvrdi()) // sat je popravljen
			m.svugdjeNakonPokretanja(t, u, "0")
		})
	}
}

// Isto kad administrator dok sat kasni sam oduzme upravu
func TestOduzimanjeDokSatKasni(t *testing.T) {
	for _, s := range []slucajSata{{-10 * time.Minute, !novaIzaPrethodne}, {-2 * time.Hour, !novaIzaPrethodne},
		{-30 * time.Hour, true}, {-48 * time.Hour, true}} {
		t.Run(s.pomak.String(), func(t *testing.T) {
			m := novaMreza(t, laptopMreze, treceRacunalo)
			k := m.kljucem
			uzDrugogAdministratora(t, k)
			u := noviAdmin("aanic")
			nuzno(t, m.racuni(k).CreateUser(&u, nil))
			razmijeniKanalom(t, append([]*cvor{k}, m.ostala...))
			var err error
			uzSat(s.pomak, func() {
				x, e := m.racuni(k).GetUserByID(u.ID)
				nuzno(t, e)
				x.IsGlobalAdmin = false
				err = m.racuni(k).UpdateUser(x)
			})
			if errors.Is(err, ErrSatOdluke) != s.odbije {
				t.Fatalf("oduzimanje dok sat kasni: %v", err)
			}
			zastavica := "1"
			if !s.odbije {
				nuzno(t, err)
				zastavica = "0"
			}
			m.svugdjeNakonPokretanja(t, u, zastavica)
		})
	}
}

// Potpis stanja pri pokretanju preskače samo račun kojem vrijeme ne odgovara
// satu, a prijelaz čeka da se to riješi
func TestPotpisStanjaPreskaceZapisIzBuducnosti(t *testing.T) {
	m := novaMrezaBezPrijelaza(t, laptopMreze)
	k := m.kljucem
	racuni := NewUserRepository(k.db, k.rec)
	losa, dobra := noviAdmin("aanic"), noviAdmin("mmaric")
	if dobra.ID.String() < losa.ID.String() { // zapisi se potpisuju redom oznaka: neispravan je prvi
		losa.ID, dobra.ID = dobra.ID, losa.ID
	}
	for _, u := range []*models.User{&losa, &dobra} {
		nuzno(t, racuni.CreateUser(u, nil))
		u.Phone = "099 1"
		nuzno(t, racuni.UpdateUser(u))
		uBazi(t, k, `UPDATE users SET password_hash = 'zatecena' WHERE id = ?`, u.ID.String())
	}
	oznaka := uBuducnost(t, k, losa.ID)
	potvrda := func(id string) int {
		return brojRedaka(t, k.db, `SELECT COUNT(*) FROM record_versions WHERE entity = ? AND entity_id LIKE '%' || ? || '%'`, EntityPotvrdePrava, id)
	}
	n, err := PotpisiStanjePrava(ctxRaz, k.db, k.rec, m.potpis)
	if n != 1 || !errors.Is(err, ErrSatOdluke) || potvrda(dobra.ID.String()) != 1 || potvrda(losa.ID.String()) != 0 || potvrda(oznakaPrijelaza) != 0 {
		t.Fatalf("potpisano %d (%v): ispravan račun %d, iz budućnosti %d, prijelaz %d", n, err,
			potvrda(dobra.ID.String()), potvrda(losa.ID.String()), potvrda(oznakaPrijelaza))
	}
	uBazi(t, k, `UPDATE record_versions SET version_id = ? WHERE version_id = ?`, oznakaU(time.Now(), 1), oznaka)
	n, err = PotpisiStanjePrava(ctxRaz, k.db, k.rec, m.potpis)
	if n != 1 || err != nil || potvrda(oznakaPrijelaza) != 1 {
		t.Errorf("nakon ispravka potpisano %d (%v), prijelaz %d", n, err, potvrda(oznakaPrijelaza))
	}
}

func TestZadnjeMjesto(t *testing.T) {
	kad := time.Now().UTC().Truncate(time.Second)
	v := ledger.Version{VersionID: oznakaU(kad, 1), Payload: []byte(`{}`)}
	if z := (odlukeZapisa{}).zadnjeMjesto(nil); z != "" {
		t.Errorf("bez verzija %q", z)
	}
	if z := (odlukeZapisa{}).zadnjeMjesto([]ledger.Version{v}); z != v.VersionID {
		t.Errorf("samo verzija: %q", z)
	}
	// odluke o verzijama kojih u knjizi više nema
	odluke := func(ms int) map[string]razmjena.PotvrdaPrava {
		id := oznakaU(kad.Add(time.Duration(ms)*time.Millisecond), 1)
		return map[string]razmjena.PotvrdaPrava{id: {VersionID: id, Kad: kad}}
	}
	for _, o := range []odlukeZapisa{{potvrde: odluke(5), odbijanja: odluke(3)}, {potvrde: odluke(3), odbijanja: odluke(5)}} {
		if z := o.zadnjeMjesto([]ledger.Version{v}); z != oznakaU(kad.Add(5*time.Millisecond), 1) {
			t.Errorf("odluka iza verzije: %q", z)
		}
	}
}
