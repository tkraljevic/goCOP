package repository

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"

	"github.com/google/uuid"
)

// izmjeneRacuna su prave izmjene računa: svaka mora vrijediti i kad se osoba
// prije razmjene prijavi na drugom računalu
var izmjeneRacuna = map[string]struct {
	radi    func(t *testing.T, r *UserRepository, id uuid.UUID)
	stupac  string
	ocekuje string
}{
	"lozinka": {func(t *testing.T, r *UserRepository, id uuid.UUID) { nuzno(t, r.ChangePassword(id, "nova")) }, "password_hash", "nova"},
	"privremena lozinka": {func(t *testing.T, r *UserRepository, id uuid.UUID) { nuzno(t, r.ResetPassword(id, "nova")) },
		"must_change_password", "1"},
	"telefon": {func(t *testing.T, r *UserRepository, id uuid.UUID) {
		izmijeniRacun(t, r, id, func(u *models.User) { u.Phone = "2" })
	}, "phone", "2"},
	"isključen": {func(t *testing.T, r *UserRepository, id uuid.UUID) {
		izmijeniRacun(t, r, id, func(u *models.User) { u.IsActive = false })
	}, "is_active", "0"},
	"odlazak": {func(t *testing.T, r *UserRepository, id uuid.UUID) {
		_, err := r.OdlazakIzSluzbe(id, models.OdlazakMirovina, time.Now())
		nuzno(t, err)
	}, "is_active", "0"},
	"prava": {func(t *testing.T, r *UserRepository, id uuid.UUID) {
		izmijeniRacun(t, r, id, func(u *models.User) { u.IsGlobalAdmin = !u.IsGlobalAdmin })
	}, "is_global_admin", ""},
}

func izmijeniRacun(t *testing.T, r *UserRepository, id uuid.UUID, izmjena func(*models.User)) {
	t.Helper()
	u, err := r.GetUserByID(id)
	nuzno(t, err)
	izmjena(u)
	nuzno(t, r.UpdateUser(u))
}

// Izmjena računa vrijedi i kad se osoba prije razmjene prijavi na računalu
// koje je još nije primilo. Zadnja prijava pritom ostaje zapisana.
func TestPrijavaNeVracaIzmjenuRacuna(t *testing.T) {
	for naziv, s := range izmjeneRacuna {
		for _, admin := range []bool{false, true} {
			t.Run(naziv+map[bool]string{true: "/administrator", false: "/korisnik"}[admin], func(t *testing.T) {
				m := novaMreza(t, laptopMreze)
				k, b := m.kljucem, m.ostala[0]
				uzDrugogAdministratora(t, k)
				u := noviRacun("ana.anic")
				u.PasswordHash, u.Phone, u.IsGlobalAdmin = "stara", "1", admin
				nuzno(t, m.racuni(k).CreateUser(&u, nil))
				posalji(t, k, b)
				time.Sleep(3 * time.Millisecond)
				s.radi(t, m.racuni(k), u.ID)
				time.Sleep(3 * time.Millisecond)
				prijava := time.Now()
				nuzno(t, m.racuni(b).MarkLogin(u.ID, prijava))
				posalji(t, b, k)
				posalji(t, k, b)
				pokreniIznova(t, k, b)
				ocekuje := s.ocekuje
				if ocekuje == "" {
					ocekuje = map[bool]string{true: "0", false: "1"}[admin]
				}
				for _, c := range []*cvor{k, b} {
					if v := stupacRacuna(t, c, u.ID, s.stupac); v != ocekuje {
						t.Errorf("%s: %s = %q, a treba %q", c.ime, s.stupac, v, ocekuje)
					}
					if ceka := cekajuVerzije(t, c); len(ceka) != 0 {
						t.Errorf("%s: čeka %v", c.ime, ceka)
					}
					if na := korisnikNa(t, c, u.ID); na.LastLoginAt == nil || !na.LastLoginAt.Equal(prijava) {
						t.Errorf("%s: zadnja prijava %v, a treba %v", c.ime, na.LastLoginAt, prijava)
					}
				}
			})
		}
	}
}

// verzijaRacuna je verzija računa u napisana u trenutku kad, sa zadnjom
// izmjenom u trenutku izmjena
func verzijaRacuna(t *testing.T, u models.User, kad, izmjena time.Time, n int, uredi func(*models.User)) ledger.Version {
	t.Helper()
	u.UpdatedAt = izmjena
	if uredi != nil {
		uredi(&u)
	}
	v := verzijaZa(t, EntityUsers, u.ID.String(), oznakaU(kad, n), versionOfUser(u))
	v.NodeID, v.CreatedAt = []string{"ured", "teren", "skladiste"}[n%3], kad
	return v
}

// sPoljem je verzija v s drugom vrijednošću jednog polja u sadržaju
func sPoljem(t *testing.T, v ledger.Version, polje string, vrijednost any) ledger.Version {
	t.Helper()
	sadrzaj := map[string]any{}
	nuzno(t, json.Unmarshal(v.Payload, &sadrzaj))
	sadrzaj[polje] = vrijednost
	var err error
	v.Payload, err = json.Marshal(sadrzaj)
	nuzno(t, err)
	return v
}

// slucajnaPovijest su verzije jednog računa: izmjene, prijave sa starim
// podacima, izmjene s računala kojem sat kasni i brisanja
func slucajnaPovijest(t *testing.T, r *rand.Rand, u models.User) []ledger.Version {
	t.Helper()
	pocetak := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	var out []ledger.Version
	izmjene := []time.Time{pocetak}
	for n := range 3 + r.IntN(7) {
		kad := pocetak.Add(time.Duration(n) * time.Minute)
		izmjena := izmjene[r.IntN(len(izmjene))]
		if r.IntN(2) == 0 {
			izmjena = kad
			izmjene = append(izmjene, kad)
		}
		prijava := kad.Add(time.Duration(r.IntN(100)-100) * time.Minute)
		v := verzijaRacuna(t, u, kad, izmjena, n, func(u *models.User) {
			u.PasswordHash, u.LastLoginAt = izmjena.Format(time.RFC3339), &prijava
		})
		v.Archived = n > 0 && r.IntN(6) == 0
		out = append(out, v)
	}
	return out
}

// odlucujePoOpisu je isto pravilo napisano kako stoji u opisu: kasnija od
// žive s najkasnijom izmjenom i zadnjeg spomenika
func odlucujePoOpisu(verzije []ledger.Version) (odlucuje ledger.Version) {
	var ziva, spomenik ledger.Version
	for _, v := range verzije {
		if v.Archived {
			spomenik = v
		} else if ziva.VersionID == "" || !vrijemeIzmjene(v).Before(vrijemeIzmjene(ziva)) {
			ziva = v
		}
	}
	if spomenik.VersionID > ziva.VersionID {
		return spomenik
	}
	return ziva
}

// Isti skup verzija daje isti račun kojim god redom stigao, i kad svako
// računalo u međuvremenu sažima knjigu kad hoće. Najkasnija prijava pritom
// ne nestane.
func TestRacunIstiZaSvakiRedoslijedISazimanje(t *testing.T) {
	m := novaMreza(t, laptopMreze, treceRacunalo)
	r := rand.New(rand.NewPCG(232, 23))
	for i := range 60 {
		u := noviRacun("racun" + uuid.NewString()[:8])
		povijest := slucajnaPovijest(t, r, u)
		odlucuje := odlucujePoOpisu(povijest)
		prijava, _ := najkasnijaPrijava(povijest)
		for _, c := range append([]*cvor{m.kljucem}, m.ostala...) {
			red := slices.Clone(povijest)
			r.Shuffle(len(red), func(a, b int) { red[a], red[b] = red[b], red[a] })
			for _, v := range red {
				primi(t, c, []ledger.Version{v})
				if r.IntN(3) == 0 {
					_, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().Add(time.Hour))
					nuzno(t, err)
				}
			}
			if r.IntN(2) == 0 {
				pokreniIznova(t, c)
			}
			lozinka := ""
			if !odlucuje.Archived {
				lozinka = racunIzVerzije(t, odlucuje).PasswordHash
			}
			if ima := stupacRacuna(t, c, u.ID, "password_hash"); ima != lozinka {
				t.Fatalf("povijest %d, %s: lozinka %q, a treba %q", i, c.ime, ima, lozinka)
			}
			if lozinka != "" && !korisnikNa(t, c, u.ID).LastLoginAt.Equal(zadnjaPrijava(prijava)) {
				t.Fatalf("povijest %d, %s: prijava %v, a treba %v", i, c.ime, korisnikNa(t, c, u.ID).LastLoginAt, zadnjaPrijava(prijava))
			}
			if ceka := cekajuVerzije(t, c); len(ceka) != 0 {
				t.Fatalf("povijest %d, %s: čeka %v", i, c.ime, ceka)
			}
		}
	}
}

func racunIzVerzije(t *testing.T, v ledger.Version) models.User {
	t.Helper()
	var uv userVersion
	err := json.Unmarshal(v.Payload, &uv)
	u := uv.User
	u.PasswordHash = uv.PasswordHash
	nuzno(t, err)
	return u
}

// Sažimanje ne dira povijest računa, pa zadnja izmjena vrijedi i poslije njega
func TestSazimanjeCuvaZadnjuIzmjenuRacuna(t *testing.T) {
	c := noviCvor(t, "ured-proba")
	u := noviRacun("ana.anic")
	sat := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	min := func(n int) time.Time { return sat.Add(time.Duration(n) * time.Minute) }
	prijava := func(n int) func(*models.User) {
		return func(u *models.User) { p := min(n); u.LastLoginAt = &p }
	}
	stara := verzijaRacuna(t, u, min(0), min(0), 0, nil)
	medju := verzijaRacuna(t, u, min(1), min(1), 3, prijava(1))
	spomenik := verzijaRacuna(t, u, min(2), min(1), 6, nil)
	spomenik.Archived = true
	zadnja := verzijaRacuna(t, u, min(3), min(3), 9, func(u *models.User) { u.Phone = "nova" })
	kasna := verzijaRacuna(t, u, min(4), min(0), 12, prijava(4))
	jos := verzijaRacuna(t, u, min(5), min(0), 15, prijava(1))
	primi(t, c, []ledger.Version{stara, medju, spomenik, zadnja, kasna, jos})
	_, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().Add(time.Hour))
	nuzno(t, err)
	var ostale []string
	for _, v := range verzijeZapisa(t, c, func(v ledger.Version) bool { return v.Entity == EntityUsers && v.EntityID == u.ID.String() }) {
		ostale = append(ostale, v.VersionID)
	}
	if treba := []string{stara.VersionID, medju.VersionID, spomenik.VersionID, zadnja.VersionID, kasna.VersionID, jos.VersionID}; !slices.Equal(ostale, treba) {
		t.Errorf("ostalo %v, a treba %v", ostale, treba)
	}
	pokreniIznova(t, c)
	if na := korisnikNa(t, c, u.ID); na.Phone != "nova" || !na.LastLoginAt.Equal(min(4)) {
		t.Errorf("nakon sažimanja: telefon %q, prijava %v", na.Phone, na.LastLoginAt)
	}
}

// Prijava sa stanjem starijim od obrisanog ne vraća račun, a prijava s istim
// stanjem ga vraća, kao i dosad
func TestPrijavaPoslijeBrisanjaRacuna(t *testing.T) {
	sat := time.Now().Add(-time.Hour)
	for naziv, s := range map[string]struct {
		izmjena time.Time
		obrisan bool
	}{"starije stanje": {sat, true}, "isto stanje": {sat.Add(time.Minute), false}} {
		c := noviCvor(t, "ured-proba")
		u := noviRacun("ana.anic")
		brisanje := verzijaRacuna(t, u, sat.Add(2*time.Minute), sat.Add(time.Minute), 2, nil)
		brisanje.Archived = true
		primi(t, c, []ledger.Version{
			verzijaRacuna(t, u, sat, sat, 0, nil), verzijaRacuna(t, u, sat.Add(time.Minute), sat.Add(time.Minute), 1, nil), brisanje,
			verzijaRacuna(t, u, sat.Add(3*time.Minute), s.izmjena, 3, nil),
		})
		if obrisan, err := NewUserRepository(c.db, c.rec).RacunObrisan(u.ID); err != nil || obrisan != s.obrisan {
			t.Errorf("%s: obrisan %v, greška %v", naziv, obrisan, err)
		}
		if ime := stupacRacuna(t, c, u.ID, "username"); (ime == "") != s.obrisan {
			t.Errorf("%s: na površini %q", naziv, ime)
		}
	}
}

// Vrijeme izmjene iz budućnosti ne zaustavlja kasnije izmjene, a verzija kojoj
// se vrijeme ne da pročitati odlučuje po oznaci
func TestVrijemeIzmjeneRacuna(t *testing.T) {
	sat := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	u := noviRacun("ana.anic")
	bezVremenaIzmjene := verzijaRacuna(t, u, sat, sat, 1, nil)
	bezVremenaIzmjene.Payload = []byte(`{"updated_at":"jučer"}`)
	for naziv, s := range map[string]struct {
		v     ledger.Version
		treba time.Time
	}{
		"starija izmjena": {verzijaRacuna(t, u, sat, sat.Add(-time.Minute-300*time.Microsecond), 1, nil), sat.Add(-time.Minute - time.Millisecond)},
		"iz budućnosti":   {verzijaRacuna(t, u, sat, sat.Add(100*time.Hour), 1, nil), sat},
		"bez vremena":     {verzijaRacuna(t, u, sat, time.Time{}, 1, nil), sat},
		"nečitljivo":      {bezVremenaIzmjene, sat},
	} {
		if ima := vrijemeIzmjene(s.v); !ima.Equal(s.treba) {
			t.Errorf("%s: %v, a treba %v", naziv, ima, s.treba)
		}
	}

	c := noviCvor(t, "ured-proba")
	primi(t, c, []ledger.Version{verzijaRacuna(t, u, sat, sat.Add(100*time.Hour), 0, nil)})
	if na := korisnikNa(t, c, u.ID); !na.UpdatedAt.Equal(sat) {
		t.Errorf("na površini vrijeme izmjene %v, a treba %v", na.UpdatedAt, sat)
	}
	nuzno(t, NewUserRepository(c.db, c.rec).ChangePassword(u.ID, "nova"))
	pokreniIznova(t, c)
	if l := stupacRacuna(t, c, u.ID, "password_hash"); l != "nova" {
		t.Errorf("izmjena poslije vremena iz budućnosti ne vrijedi: %q", l)
	}
}

// Račun s vremenom izmjene prije početka računanja vremena primi se i obnovi
// pri pokretanju kao svaki drugi, izvan mreže i u njoj, i kad je sam i kad
// prije njega ima ispravnu verziju. O njemu odlučuje oznaka.
func TestVrijemeIzmjenePrijePocetka(t *testing.T) {
	sat := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	for _, kad := range []string{"0000-06-01T00:00:00Z", "0001-01-01T00:00:00+02:00", "0001-01-01T00:00:00Z", "0001-01-01T00:00:00.0004Z"} {
		u := noviRacun("ana.anic")
		cudna := sPoljem(t, verzijaRacuna(t, u, sat.Add(time.Minute), sat, 1, func(u *models.User) { u.Phone = "cudna" }), "updated_at", kad)
		if ima := vrijemeIzmjene(cudna); !ima.Equal(sat.Add(time.Minute)) {
			t.Errorf("%s: vrijeme izmjene %v, a treba vrijeme oznake", kad, ima)
		}
		for naziv, povijest := range map[string][]ledger.Version{
			"sama":            {cudna},
			"poslije druge":   {verzijaRacuna(t, u, sat, sat, 0, nil), cudna},
			"prije spomenika": {cudna, verzijaRacuna(t, u, sat.Add(2*time.Minute), sat, 2, nil)},
		} {
			telefon := "cudna"
			if naziv == "prije spomenika" {
				povijest[1].Archived, telefon = true, ""
			}
			m := novaMreza(t, laptopMreze)
			for _, c := range []*cvor{noviCvor(t, "bez-mreze"), m.kljucem, m.ostala[0]} {
				primi(t, c, povijest)
				pokreniIznova(t, c)
				if ima := stupacRacuna(t, c, u.ID, "phone"); ima != telefon {
					t.Errorf("%s, %s, %s: telefon %q, a treba %q", kad, naziv, c.ime, ima, telefon)
				} else if ima != "" && !korisnikNa(t, c, u.ID).UpdatedAt.Equal(sat.Add(time.Minute)) {
					t.Errorf("%s, %s, %s: na površini vrijeme izmjene %v", kad, naziv, c.ime, korisnikNa(t, c, u.ID).UpdatedAt)
				}
			}
		}
	}
	if v := vazeciRacun(nil); v.VersionID != "" {
		t.Errorf("iz prazne povijesti odlučuje %s", v.VersionID)
	}
}

// Svaka metoda koja piše verziju računa mora pomaknuti updated_at, i kad sat
// kasni, a prijava ga ne smije dirati: po njemu se zna koja izmjena vrijedi.
func TestSvakaIzmjenaRacunaMijenjaVrijeme(t *testing.T) {
	c := noviCvor(t, "ured-proba")
	r := NewUserRepository(c.db, c.rec)
	for naziv, s := range izmjeneRacuna {
		for _, dosad := range []time.Time{time.Now().Add(-time.Hour), time.Now().Add(time.Hour)} {
			u := noviRacun("racun" + uuid.NewString()[:8])
			nuzno(t, r.CreateUser(&u, nil))
			uBazi(t, c, `UPDATE users SET updated_at = ? WHERE id = ?`, dosad.UTC(), u.ID.String())
			nuzno(t, r.MarkLogin(u.ID, time.Now()))
			if na := korisnikNa(t, c, u.ID); !na.UpdatedAt.Equal(dosad) {
				t.Errorf("prijava je promijenila vrijeme izmjene: %v", na.UpdatedAt)
			}
			s.radi(t, r, u.ID)
			if na := korisnikNa(t, c, u.ID); !na.UpdatedAt.After(dosad) {
				t.Errorf("%s: vrijeme izmjene %v nije poslije %v", naziv, na.UpdatedAt, dosad)
			}
		}
	}
}

// Popis metoda koje pišu račun: nova mora doći ovamo i u izmjeneRacuna
func TestPopisMetodaKojePisuRacun(t *testing.T) {
	poznate := map[string]string{
		"CreateUser": "vrijeme je vrijeme otvaranja", "izmijeniRacun": "izmjeneRacuna", "upisiLozinku": "izmjeneRacuna",
		"iskljuciZbogOdlaska": "izmjeneRacuna", "MarkLogin": "prijava ga ne mijenja",
		"odvojiDodjele": "samo površina, bez verzije", "oduzmiRacunu": "TestOduzimanjeIzaIzmjeneIspredSata", "primijeniKorisnika": "vrijeme je iz verzije", "upisiNajkasnijuPrijavu": "prijava ga ne mijenja",
	}
	pise := regexp.MustCompile(`(?i)(INSERT (OR \w+ )?INTO|UPDATE)\s+users\b`)
	funkcija := regexp.MustCompile(`(?m)^func (?:\([^)]*\) )?(\w+)`)
	datoteke, err := filepath.Glob("*.go")
	nuzno(t, err)
	nadjene := map[string]bool{}
	for _, d := range datoteke {
		if strings.HasSuffix(d, "_test.go") {
			continue
		}
		kod, err := os.ReadFile(d)
		nuzno(t, err)
		mjesta := funkcija.FindAllSubmatchIndex(kod, -1)
		for _, u := range pise.FindAllIndex(kod, -1) {
			ime := d
			for _, f := range mjesta {
				if f[0] < u[0] {
					ime = string(kod[f[2]:f[3]])
				}
			}
			nadjene[ime] = true
			if poznate[ime] == "" {
				t.Errorf("%s (%s) piše račun, a nije na popisu: mora mijenjati updated_at", ime, d)
			}
		}
	}
	for ime := range poznate {
		if !nadjene[ime] {
			t.Errorf("%s više ne piše račun: maknuti je s popisa", ime)
		}
	}
}

// Promjena prava koja čeka i dalje se smije potvrditi kad poslije nje stigne
// prijava sa starim podacima
func TestPrijavaNeZamjenjujePromjenuKojaCeka(t *testing.T) {
	c := noviCvor(t, "ured-proba")
	u := noviRacun("ana.anic")
	sat := time.Now().Add(-time.Hour)
	primi(t, c, []ledger.Version{verzijaRacuna(t, u, sat, sat, 0, nil)})
	ceka := verzijaRacuna(t, u, sat.Add(time.Minute), sat.Add(time.Minute), 1, func(u *models.User) { u.IsGlobalAdmin = true })
	primi(t, c, []ledger.Version{ceka})
	primi(t, c, []ledger.Version{verzijaRacuna(t, u, sat.Add(2*time.Minute), sat, 2, nil)})
	if p := jedinaCeka(t, c, ceka); !p.Zadnja || !p.Potvrdiva {
		t.Errorf("promjena koja čeka više se ne da potvrditi: %+v", p)
	}
}

// Prijava sa starijim podacima koja stigne poslije brisanja računa i sažimanja
// ne vraća račun
func TestSazimanjeObrisanogRacuna(t *testing.T) {
	c := noviCvor(t, "ured-proba")
	u := noviRacun("ana.anic")
	sat := time.Now().Add(-time.Hour)
	spomenik := verzijaRacuna(t, u, sat.Add(2*time.Minute), sat.Add(time.Minute), 6, nil)
	spomenik.Archived = true
	primi(t, c, []ledger.Version{verzijaRacuna(t, u, sat, sat, 0, nil),
		verzijaRacuna(t, u, sat.Add(time.Minute), sat.Add(time.Minute), 3, nil), spomenik})
	n, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().Add(time.Hour))
	nuzno(t, err)
	if n != 0 {
		t.Errorf("sažimanje je obrisalo %d verzija računa", n)
	}
	primi(t, c, []ledger.Version{verzijaRacuna(t, u, sat.Add(3*time.Minute), sat, 9, nil)})
	if ime := stupacRacuna(t, c, u.ID, "username"); ime != "" {
		t.Errorf("prijava sa starijim podacima vratila je obrisan račun %q", ime)
	}
}

// Poslije sažimanja prijava s oduzetim pravima i dalje ne čeka potvrdu, iako
// je oduzimanje samo stara izmjena, a poslije nje ima novijih
func TestSazimanjeNeVracaPravaIzPrijave(t *testing.T) {
	m := novaMreza(t, laptopMreze)
	k, b := m.kljucem, m.ostala[0]
	uzDrugogAdministratora(t, k)
	u := noviAdmin("ana.anic")
	nuzno(t, m.racuni(k).CreateUser(&u, nil))
	posalji(t, k, b)
	time.Sleep(2 * time.Millisecond)
	izmijeniRacun(t, m.racuni(k), u.ID, func(u *models.User) { u.IsGlobalAdmin = false })
	time.Sleep(2 * time.Millisecond)
	nuzno(t, m.racuni(b).MarkLogin(u.ID, time.Now()))
	time.Sleep(2 * time.Millisecond)
	izmijeniRacun(t, m.racuni(k), u.ID, func(u *models.User) { u.Phone = "2" })
	posalji(t, k, b)
	posalji(t, b, k)
	for _, c := range []*cvor{k, b} {
		_, err := SazmiKnjigu(ctxRaz, c.db, c.rec, time.Now().Add(time.Hour))
		nuzno(t, err)
		pokreniIznova(t, c)
		if ceka := cekajuVerzije(t, c); len(ceka) != 0 || stupacRacuna(t, c, u.ID, "is_global_admin") != "0" || stupacRacuna(t, c, u.ID, "phone") != "2" {
			t.Errorf("%s: čeka %v, uprava %q, telefon %q", c.ime, ceka, stupacRacuna(t, c, u.ID, "is_global_admin"), stupacRacuna(t, c, u.ID, "phone"))
		}
	}
}

// Pravilo vrijedi samo za račune
func TestIzmjenaSamoZaRacune(t *testing.T) {
	sat := time.Now().Add(-time.Hour)
	u := noviRacun("ana.anic")
	verzije := []ledger.Version{verzijaRacuna(t, u, sat, sat, 0, nil), verzijaRacuna(t, u, sat.Add(time.Minute), sat.Add(-time.Minute), 1, nil)}
	if vrijede, stare := poIzmjeni(EntityAreas, verzije); len(vrijede) != 2 || len(stare) != 0 {
		t.Errorf("vrijede %d, zastarjele %d", len(vrijede), len(stare))
	}
}

// Prijava s vremenom iz budućnosti, s računala kojem sat žuri ili sa stare
// površine, ne ostaje zauvijek zadnja: vrijedi najviše vrijeme oznake, pa je
// sljedeća prava prijava kasnija i vidi se na oba računala.
func TestPrijavaIzBuducnostiNeOstaje(t *testing.T) {
	for _, krivo := range []string{time.Now().AddDate(1, 0, 0).Format(time.RFC3339), "9999-12-31T23:30:00-05:00"} {
		a, b := noviCvor(t, "ured-a"), noviCvor(t, "ured-b")
		prekjucer := time.Now().Add(-48 * time.Hour)
		v := sPoljem(t, verzijaRacuna(t, noviRacun("ana.anic"), prekjucer, prekjucer, 1, nil), "last_login_at", krivo)
		oznaka, _ := ledger.VrijemeOznake(v.VersionID)
		id := uuid.MustParse(v.EntityID)
		primi(t, a, []ledger.Version{v})
		primi(t, b, []ledger.Version{v})
		uBazi(t, b, `UPDATE users SET last_login_at = ?`, time.Now().AddDate(1, 0, 0).UTC()) // kako je upisao stariji program
		pokreniIznova(t, a, b)
		for _, c := range []*cvor{a, b} {
			if ima := korisnikNa(t, c, id).LastLoginAt; ima == nil || !ima.Equal(oznaka) {
				t.Errorf("%s, %s: prijava %v, a treba %v", krivo, c.ime, ima, oznaka)
			}
		}
		prijava := time.Now()
		nuzno(t, NewUserRepository(b.db, b.rec).MarkLogin(id, prijava))
		posalji(t, b, a)
		pokreniIznova(t, a, b)
		for _, c := range []*cvor{a, b} {
			if ima := korisnikNa(t, c, id).LastLoginAt; ima == nil || !ima.Equal(prijava) {
				t.Errorf("%s, %s: poslije prijave %v, a treba %v", krivo, c.ime, ima, prijava)
			}
		}
	}
}

// Kad iz knjige nestane jedina prijava, i to s vremenom iz budućnosti, obnova
// je makne i s računa, pa se nova opet bilježi. Ranija prijava ostaje.
func TestPrijavaIzBuducnostiBezKnjige(t *testing.T) {
	c := noviCvor(t, "ured")
	r := NewUserRepository(c.db, c.rec)
	u := noviRacun("ana.anic")
	nuzno(t, r.CreateUser(&u, nil))
	jucer := time.Now().AddDate(0, 0, -1).UTC()
	uBazi(t, c, `UPDATE users SET last_login_at = ?`, jucer)
	pokreniIznova(t, c)
	if ima := korisnikNa(t, c, u.ID).LastLoginAt; ima == nil || !ima.Equal(jucer) {
		t.Errorf("ranija prijava: %v, a treba %v", ima, jucer)
	}
	uBazi(t, c, `UPDATE users SET last_login_at = ?`, time.Now().AddDate(1, 0, 0).UTC())
	pokreniIznova(t, c)
	if ima := korisnikNa(t, c, u.ID).LastLoginAt; ima != nil {
		t.Errorf("prijava iz budućnosti ostala je: %v", ima)
	}
	prijava := time.Now()
	nuzno(t, r.MarkLogin(u.ID, prijava))
	if ima := korisnikNa(t, c, u.ID).LastLoginAt; ima == nil || !ima.Equal(prijava) {
		t.Errorf("nova prijava: %v, a treba %v", ima, prijava)
	}
}

// Prijava na računalu kojem sat kasni ne zamjenjuje kasniju koja je već
// poznata, i ne upisuje se u knjigu
func TestRanijaPrijavaSeNeBiljezi(t *testing.T) {
	c := noviCvor(t, "ured")
	r := NewUserRepository(c.db, c.rec)
	u := noviRacun("ana.anic")
	nuzno(t, r.CreateUser(&u, nil))
	prijava := time.Now()
	nuzno(t, r.MarkLogin(u.ID, prijava))
	prije := brojVerzijaUKnjizi(t, c)
	nuzno(t, r.MarkLogin(u.ID, prijava.Add(-72*time.Hour)))
	if ima := korisnikNa(t, c, u.ID).LastLoginAt; !ima.Equal(prijava) || brojVerzijaUKnjizi(t, c) != prije {
		t.Errorf("prijava %v, a treba %v; verzija %d, a treba %d", ima, prijava, brojVerzijaUKnjizi(t, c), prije)
	}
}

// Račun koji je zadnji izmijenio noviji program ne mijenja se ovdje, a poruka o
// tome stigne bez uvoda o grešci baze. Tek neuspio upis u bazu ima uvod.
func TestPorukaONovijemProgramuPriPromjeniLozinke(t *testing.T) {
	c := noviCvor(t, "ured")
	r := NewUserRepository(c.db, c.rec)
	sad := time.Now().Add(-time.Minute)
	v := verzijaRacuna(t, noviRacun("ana.anic"), sad, sad, 1, nil)
	v.SchemaVersion = ledger.ShemaEntiteta(EntityUsers) + 1
	primi(t, c, []ledger.Version{v})
	err := r.ChangePassword(uuid.MustParse(v.EntityID), "nova")
	if _, jest := err.(*ledger.NovijaShemaError); !jest {
		t.Errorf("poruka %q nije sama poruka o novijem programu", err)
	}
	uBazi(t, c, `CREATE TRIGGER kvar BEFORE UPDATE OF password_hash ON users BEGIN SELECT RAISE(ABORT, 'kvar'); END`)
	if err := r.ChangePassword(uuid.MustParse(v.EntityID), "nova"); err == nil || !strings.HasPrefix(err.Error(), "greška pri ažuriranju lozinke u bazi: ") {
		t.Errorf("greška baze: %v", err)
	}
}
