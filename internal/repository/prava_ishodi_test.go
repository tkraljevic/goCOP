package repository

// Odluke o pravima računa iz niza verzija, bez baze: što daje pristup, što
// promjena u čekanju zamijeni i na što se odnosi zadnja potpisana odluka.
// Imena su izmišljena.

import (
	"database/sql"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/razmjena"
)

// racunS su prava računa za test
func racunS(uprava, aktivan bool, lozinka string) string {
	return uJSON(pravaRacuna{Zastavica: uprava, Aktivan: aktivan, Lozinka: lozinka})
}

// ishodBr je verzija n, na računalu cvor, koja prava mijenja iz prije u prava
func ishodBr(n int, cvor, prije, prava, stanje string) ishodVerzije {
	return ishodVerzije{v: ledger.Version{VersionID: vid(n), NodeID: cvor}, prije: prije, prava: prava, stanje: stanje}
}

func TestDajePristup(t *testing.T) {
	obican, uprava, iskljucen := racunS(false, true, "a"), racunS(true, true, "a"), racunS(false, false, "a")
	for _, s := range []struct {
		ime           string
		prije, prava  string
		daje, obratno bool
	}{
		{"uprava", obican, uprava, true, false},
		{"uključenje", iskljucen, obican, true, false},
		{"druga lozinka", obican, racunS(false, true, "b"), true, true},
		{"uprava ostaje", uprava, racunS(true, true, "a"), false, false},
		{"brisanje", uprava, pravaObrisanog, false, true},
		{"isključenje iz uprave", uprava, racunS(true, false, "a"), false, true},
	} {
		if ima := dajePristup(s.prije, s.prava); ima != s.daje {
			t.Errorf("%s: %v", s.ime, ima)
		}
		if ima := dajePristup(s.prava, s.prije); ima != s.obratno {
			t.Errorf("%s, obratno: %v", s.ime, ima)
		}
	}
}

// Vlastita verzija koja čeka potpis zamjenjuje samo promjene u čekanju s
// istim pravima, a odluka sve koje čekaju
func TestStoZamijeniVlastitaVerzija(t *testing.T) {
	a, b := racunS(false, true, "a"), racunS(true, true, "a")
	novo := func() stanjePrava {
		return stanjePrava{verzije: []ishodVerzije{
			ishodBr(1, "ured", a, b, PravaCeka), ishodBr(2, "ured", a, racunS(false, false, "a"), PravaCeka), ishodBr(3, "ured", a, b, PravaOdbijeno)}}
	}
	for _, x := range []struct {
		ime      string
		promjena func(*stanjePrava)
		treba    []string
	}{
		{"vlastita", func(s *stanjePrava) { s.vrijedi(vid(4), b) }, []string{PravaZamijenjeno, PravaCeka, PravaOdbijeno}},
		{"odluka", func(s *stanjePrava) { s.postavi(vid(4), vid(4), b) }, []string{PravaZamijenjeno, PravaZamijenjeno, PravaOdbijeno}},
	} {
		s := novo()
		x.promjena(&s)
		var ima []string
		for _, i := range s.verzije {
			ima = append(ima, i.stanje)
		}
		if !slices.Equal(ima, x.treba) || s.prava != b || s.izvor != vid(4) {
			t.Errorf("%s: %v, prava %s", x.ime, ima, s.prava)
		}
	}
}

// Prava uz zadnju odluku čitaju se iz prve verzije poslije nje. Lozinka je
// odbačena kad je na računu bila prije te odluke ili ju je donijela odbijena
// verzija, a nije kad je tek stigla.
func TestOdbacenaLozinka(t *testing.T) {
	a, b, c := racunS(false, true, "a"), racunS(false, true, "b"), racunS(false, true, "c")
	s := stanjePrava{prava: c, tocka: vid(3), verzije: []ishodVerzije{
		ishodBr(1, "ured", "", a, ""), ishodBr(3, "ured", a, b, PravaPotvrdeno), ishodBr(5, "laptop", b, c, "")}}
	if l := s.uzOdluku().Lozinka; l != "b" {
		t.Errorf("uz odluku vrijedi lozinka %q", l)
	}
	for _, x := range []struct {
		lozinka string
		n       int
		treba   bool
	}{{"a", 7, true}, {"b", 7, false}, {"c", 7, false}, {"c", 5, false}, {"a", 1, false}, {"d", 7, false}} {
		if ima := s.odbacena(x.lozinka, vid(x.n)); ima != x.treba {
			t.Errorf("lozinka %q u verziji %d: odbačena %v", x.lozinka, x.n, ima)
		}
	}
	s.verzije[2].stanje = PravaOdbijeno
	if !s.odbacena("c", vid(7)) || s.odbacena("c", vid(5)) {
		t.Error("lozinka iz odbijene verzije")
	}
	s.verzije[2].prije = c
	if s.odbacena("c", vid(7)) {
		t.Error("odbijena verzija koja lozinku nije promijenila")
	}
}

// Uključenje se protivi isključenju samo kad račun od zadnje odluke do te
// verzije nije bio uključen; kasnija uključenja se ne broje
func TestUkljucenjeProtivnoIskljucenju(t *testing.T) {
	da, ne := racunS(false, true, "a"), racunS(false, false, "a")
	v := ledger.Version{VersionID: vid(5), Supersedes: vid(1)}
	for _, x := range []struct {
		ime   string
		druga ishodVerzije
		treba bool
	}{
		{"nitko ga nije uključio", ishodBr(4, "ured", ne, ne, ""), true},
		{"bio je uključen", ishodBr(4, "ured", da, da, ""), false},
		{"bio je uključen pri samoj verziji", ishodBr(5, "ured", da, da, ""), false},
		{"uključen je tek poslije", ishodBr(6, "ured", da, da, ""), true},
	} {
		s := stanjePrava{tocka: vid(3), verzije: []ishodVerzije{ishodBr(3, "ured", da, ne, PravaPotvrdeno), x.druga}}
		if ima := s.protivnaIskljucenju(v); ima != x.treba {
			t.Errorf("%s: %v", x.ime, ima)
		}
	}
}

// Isključenje koje je druga odluka već zamijenila ne isključuje račun, a
// ono koje je isto računalo poslije povuklo ne broji se
func TestTrebaIskljuciti(t *testing.T) {
	da, ne := racunS(false, true, "a"), racunS(false, false, "a")
	ceka := []string{vid(1), vid(2)}
	for _, x := range []struct {
		ime     string
		verzije []ishodVerzije
		treba   bool
	}{
		{"čeka", []ishodVerzije{ishodBr(1, "ured", da, ne, PravaCeka)}, true},
		{"zamijenjeno", []ishodVerzije{ishodBr(1, "ured", da, ne, PravaZamijenjeno)}, false},
		{"nije čekalo", []ishodVerzije{ishodBr(3, "ured", da, ne, PravaCeka)}, false},
		{"povučeno", []ishodVerzije{ishodBr(1, "ured", da, ne, PravaCeka), ishodBr(2, "ured", ne, da, "")}, false},
		{"uključilo ga je drugo računalo", []ishodVerzije{ishodBr(1, "ured", da, ne, PravaCeka), ishodBr(2, "laptop", ne, da, "")}, true},
	} {
		if ima := (stanjePrava{verzije: x.verzije}).trebaIskljuciti(ceka); ima != x.treba {
			t.Errorf("%s: %v", x.ime, ima)
		}
	}
}

// Uključenje koje nije prošlo broji se od zadnje odluke, zajedno s njom
func TestNeprovedenoUkljucenje(t *testing.T) {
	da, ne := racunS(false, true, "a"), racunS(false, false, "a")
	for n, treba := range map[int]bool{2: false, 3: true, 4: true} {
		s := stanjePrava{prava: ne, tocka: vid(3), verzije: []ishodVerzije{ishodBr(n, "ured", ne, da, PravaOdbijeno)}}
		if ima := s.neprovedenoUkljucenje(); ima != treba {
			t.Errorf("uključenje u verziji %d uz odluku u 3: %v", n, ima)
		}
	}
	if s := (stanjePrava{prava: da, tocka: vid(3), verzije: []ishodVerzije{ishodBr(4, "ured", ne, da, "")}}); s.neprovedenoUkljucenje() {
		t.Error("uključenje je prošlo")
	}
}

// Potpisuje se zadnja verzija s traženim pravima o kojoj nije odlučeno
func TestZadnjaVerzijaSPravima(t *testing.T) {
	a, b := racunS(false, true, "a"), racunS(true, true, "a")
	s := stanjePrava{verzije: []ishodVerzije{ishodBr(1, "ured", "", a, ""), ishodBr(2, "ured", a, a, PravaOdbijeno), ishodBr(3, "ured", a, b, "")}}
	s.verzije[1].odluka = &razmjena.PotvrdaPrava{}
	if v := s.zadnjaSPravima(a); v == nil || v.VersionID != vid(1) {
		t.Errorf("zadnja s pravima: %+v", v)
	}
	s.verzije = s.verzije[1:]
	if v := s.zadnjaSPravima(a); v != nil {
		t.Errorf("o verziji je već odlučeno, a dobivena je %s", v.VersionID)
	}
}

// Vlastita verzija računa zadrži oduzimanja s drugih računala koja čekaju
// ispred nje, a ne ono što daje pristup, što stoji iza nje ili je vlastito
func TestPravaUzOduzimanja(t *testing.T) {
	uprava, obican, iskljucen := racunS(true, true, "a"), racunS(false, true, "a"), racunS(true, false, "a")
	s := stanjePrava{verzije: []ishodVerzije{
		ishodBr(1, "laptop", uprava, obican, PravaCeka),
		ishodBr(2, "laptop", uprava, racunS(true, true, "b"), PravaCeka),
		ishodBr(3, "ured", uprava, iskljucen, PravaCeka),
		ishodBr(4, "laptop", uprava, iskljucen, PravaOdbijeno),
		ishodBr(6, "laptop", uprava, iskljucen, PravaCeka)}}
	if ima := s.uzOduzimanja(vid(6), map[string]bool{vid(3): true}, uprava); ima != obican {
		t.Errorf("uz oduzimanja: %s", ima)
	}
}

func TestVerzijePrijePrveKojaCeka(t *testing.T) {
	s := stanjePrava{verzije: []ishodVerzije{ishodBr(1, "", "", "", ""), ishodBr(2, "", "", "", ""), ishodBr(3, "", "", "", "")}}
	for treba, prva := range map[int]sql.NullString{1: {String: vid(2), Valid: true}, 3: {}, 0: {String: vid(1), Valid: true}} {
		if ima := s.prije(prva); len(ima) != treba {
			t.Errorf("prije %q: %d verzija, a treba %d", prva.String, len(ima), treba)
		}
	}
}

// Potvrda je napisana bez znanja o promjeni samo kad je nastala odmah uz
// izmjenu o kojoj je
func TestPotvrdaBezZnanjaOPromjeni(t *testing.T) {
	napisana := time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC)
	uz := sql.NullString{String: oznakaU(napisana, 1), Valid: true}
	for _, x := range []struct {
		ime   string
		uz    sql.NullString
		kad   time.Duration
		treba bool
	}{
		{"odmah", uz, time.Second, true},
		{"puno kasnije", uz, najviseDoPotpisa, false},
		{"bez izmjene", sql.NullString{}, 0, false},
		{"oznaka bez vremena", sql.NullString{String: "x", Valid: true}, -time.Hour, false},
	} {
		d := potvrdaIza{PotvrdaPrava: razmjena.PotvrdaPrava{Kad: napisana.Add(x.kad)}, uz: x.uz}
		if ima := d.nijeZnala(); ima != x.treba {
			t.Errorf("%s: %v", x.ime, ima)
		}
	}
}

// Među oduzimanja računa ide samo ono što oduzima, i to jednom
func TestSamoOduzimanjaRacuna(t *testing.T) {
	var r oduzimanjaRacuna
	p := PromjenaPrava{Entitet: EntityUsers, Zapis: "x", Promjene: oduzimanja[0] + razmakPromjena + opisLozinke}
	r.dodaj(p)
	r.dodaj(p)
	if len(r.sva) != 1 || r.sva[0].opis != oduzimanja[0] {
		t.Errorf("oduzimanja: %+v", r.sva)
	}
}

// Dužnost je istekla po tragu popravka samo dok nije opozvana i nosi baš taj
// istek
func TestIstekaoPoTragu(t *testing.T) {
	trag := oznakaU(time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC), 1)
	istek, drugi := istekPoOznaci(trag), istekPoOznaci(trag).Add(time.Hour)
	prava := func(aktivna bool, do *time.Time) string {
		return pravaDuznosti(models.Duty{Role: models.RoleGuest, IsActive: aktivna, ExpiresAt: do})
	}
	for _, x := range []struct {
		ime, prava, trag string
		treba            bool
	}{
		{"istekla", prava(true, &istek), trag, true},
		{"opozvana", prava(false, &istek), trag, false},
		{"drugi rok", prava(true, &drugi), trag, false},
		{"bez roka", prava(true, nil), trag, false},
		{"bez traga", prava(true, &istek), "", false},
		{"obrisana", pravaObrisanog, trag, false},
	} {
		if ima := istekaoPoTragu(x.prava, x.trag); ima != x.treba {
			t.Errorf("%s: %v", x.ime, ima)
		}
	}
}

// Dvije verzije računa razlikuju se samo po prijavi kad im je vrijeme
// izmjene isto, a nijedna nije brisanje
func TestIstaIzmjenaRacuna(t *testing.T) {
	kad := time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC)
	v := func(n int, izmjena time.Time) ledger.Version {
		return verzijaZa(t, EntityUsers, "x", vid(n), map[string]any{"updated_at": izmjena})
	}
	for _, x := range []struct {
		ime   string
		a, b  ledger.Version
		treba bool
	}{
		{"ista izmjena", v(1, kad), v(2, kad), true},
		{"druga izmjena", v(1, kad), v(2, kad.Add(time.Second)), false},
		{"ista verzija", kaoBrisanje(v(1, kad)), kaoBrisanje(v(1, kad)), true},
		{"prva je brisanje", kaoBrisanje(v(1, kad)), v(2, kad), false},
		{"druga je brisanje", v(1, kad), kaoBrisanje(v(2, kad)), false},
		{"bez vremena", v(1, time.Time{}), v(2, time.Time{}), false},
	} {
		if ima := istaIzmjenaRacuna(x.a, x.b); ima != x.treba {
			t.Errorf("%s: %v", x.ime, ima)
		}
	}
}

// Račun treba pregledati kad se uprava, uključenost ili lozinka razlikuju od
// verzije koja odlučuje, i kad se ona ne da pročitati
func TestRacunZaPregled(t *testing.T) {
	u := noviRacun("ana")
	p := pregazenRacun{potvrdjeno: true, vazeca: verzijaZa(t, EntityUsers, u.ID.String(), vid(1), versionOfUser(u))}
	drukciji := func(f func(*models.User)) models.User {
		x := u
		f(&x)
		return x
	}
	for ime, x := range map[string]struct {
		u     models.User
		treba bool
	}{
		"isti":        {u, false},
		"drugo ime":   {drukciji(func(x *models.User) { x.FullName = "Ana Anić" }), false},
		"uprava":      {drukciji(func(x *models.User) { x.IsGlobalAdmin = !x.IsGlobalAdmin }), true},
		"uključenost": {drukciji(func(x *models.User) { x.IsActive = !x.IsActive }), true},
		"lozinka":     {drukciji(func(x *models.User) { x.PasswordHash = "drugi" }), true},
	} {
		if ima := p.pregledati(x.u); ima != x.treba {
			t.Errorf("%s: %v", ime, ima)
		}
	}
	if (pregazenRacun{vazeca: p.vazeca}).pregledati(models.User{}) {
		t.Error("prijava nije potvrđena")
	}
	p.vazeca.Payload = json.RawMessage("{")
	if !p.pregledati(u) {
		t.Error("verzija se ne da pročitati")
	}
}

// Nova primarna dužnost skida oznaku s ranije primarne istog računa, i samo
// ona dobiva novu verziju; opozvana dužnost i dužnosti drugih računa ostaju
func TestNovaPrimarnaDuznost(t *testing.T) {
	c := noviCvor(t, "ured")
	r := NewUserRepository(c.db, c.rec)
	ana, iva := noviRacun("ana.anic"), noviRacun("iva.ivic")
	nuzno(t, r.CreateUser(&ana, nil))
	nuzno(t, r.CreateUser(&iva, nil))
	dodaj := func(racun uuid.UUID, primarna bool) string {
		d := upravaZa(racun)
		d.Role, d.IsPrimary = models.RoleGuest, primarna
		nuzno(t, r.AddDuty(&d))
		return d.ID.String()
	}
	ranija, obicna, tudja := dodaj(ana.ID, true), dodaj(ana.ID, false), dodaj(iva.ID, true)
	opozvana := dodaj(iva.ID, false)
	uBazi(t, c, `UPDATE duties SET is_primary = 1, user_id = ? WHERE id = ?`, ana.ID.String(), opozvana)
	nuzno(t, r.RevokeDuty(uuid.MustParse(opozvana)))
	nova := dodaj(ana.ID, true)
	for id, treba := range map[string]struct{ primarna, verzija int }{ranija: {0, 2}, opozvana: {1, 2}, obicna: {0, 1}, tudja: {1, 1}, nova: {1, 1}} {
		var primarna, verzija int
		nuzno(t, c.db.QueryRow(`SELECT is_primary, (SELECT COUNT(*) FROM record_versions WHERE entity_id = duties.id) FROM duties WHERE id = ?`, id).Scan(&primarna, &verzija))
		if primarna != treba.primarna || verzija != treba.verzija {
			t.Errorf("primarna %d, verzija %d, a treba %+v", primarna, verzija, treba)
		}
	}
	if v, err := r.verzijeZaduzenja(iva.ID, nil); err != nil || len(v) != 1 {
		t.Errorf("povijest dužnosti drugog računa: %d verzija (%v)", len(v), err)
	}
}
