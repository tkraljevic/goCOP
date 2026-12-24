package repository

import (
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"gocop/internal/models"

	"github.com/google/uuid"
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

// sazmiSve sažme cijelu knjigu; obriše se točno onoliko koliko je najavljeno
func sazmiSve(t *testing.T, c *cvor) {
	t.Helper()
	sazmiSNajavom(t, c, time.Now().Add(time.Hour))
}

// sazmiSNajavom sažme knjigu i vraća koliko je obrisala. Najava sama ne
// mijenja knjigu.
func sazmiSNajavom(t *testing.T, c *cvor, rok time.Time) int {
	t.Helper()
	prije := brojVerzijaUKnjizi(t, c)
	najava, err := ZaSazimanje(ctxRaz, c.db, c.rec, rok)
	nuzno(t, err)
	if ima := brojVerzijaUKnjizi(t, c); ima != prije {
		t.Errorf("%s: najava je promijenila knjigu, verzija %d umjesto %d", c.ime, ima, prije)
	}
	obrisano, err := SazmiKnjigu(ctxRaz, c.db, c.rec, rok)
	nuzno(t, err)
	if int64(najava) != obrisano {
		t.Errorf("%s: najavljeno %d, a obrisano %d", c.ime, najava, obrisano)
	}
	return najava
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

// Račun nastao prije roka sažimanja dobije upravu na računalu bez veze, a
// ured u međuvremenu zabilježi prijavu i sažme knjigu. Kad promjena stigne i
// odbije se, račun i njegova dužnost ostaju u uredu kakvi su bili.
func TestSazimanjeCuvaIzmjenuIspredPrijave(t *testing.T) {
	m := novaMreza(t, laptopMreze, treceRacunalo)
	k, kasni, ured := m.kljucem, m.ostala[0], m.ostala[1]
	u := noviRacun("ana.anic")
	nuzno(t, m.racuni(k).CreateUser(&u, &models.Duty{Role: models.RoleNationalDeputy, ScopeType: models.ScopeAll, IsActive: true}))
	razmijeniPoGranici(t, k, kasni, ured)
	pricekaj()
	izmijeniRacun(t, m.racuni(kasni), u.ID, func(u *models.User) { u.IsGlobalAdmin = true })
	pricekaj()
	nuzno(t, m.racuni(ured).MarkLogin(u.ID, time.Now()))
	drugi := noviRacun("ivo.ivic") // da zadnji upis računala s ključem ne bude račun o kojem je riječ
	nuzno(t, m.racuni(k).CreateUser(&drugi, nil))
	razmijeniPoGranici(t, k, ured)
	sazmiSve(t, ured)
	razmijeniPoGranici(t, k, kasni, ured)
	provjeri := func(kada string) {
		t.Helper()
		for _, c := range []*cvor{k, ured} {
			if a, d := stupacRacuna(t, c, u.ID, "is_global_admin"), brojRedaka(t, c.db, `SELECT COUNT(*) FROM duties WHERE user_id = ?`, u.ID.String()); a != "0" || d != 1 {
				t.Errorf("%s, %s: uprava %q, a treba 0; dužnosti %d, a treba 1", kada, c.ime, a, d)
			}
		}
	}
	provjeri("dok promjena čeka")
	for _, v := range cekajuVerzije(t, k) {
		nuzno(t, OdbijPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, v, tkoOdlucuje))
	}
	razmijeniPoGranici(t, k, kasni, ured)
	pokreniIznova(t, k, kasni, ured)
	provjeri("poslije odbijanja")
}

// slikaRacuna je ono što računalo pokazuje o računu i što od njega čeka
func slikaRacuna(t *testing.T, c *cvor, id uuid.UUID) string {
	t.Helper()
	var ceka []string
	for _, p := range cekaju(t, c) {
		if p.Zapis == id.String() {
			ceka = append(ceka, p.VersionID)
		}
	}
	slices.Sort(ceka)
	out := fmt.Sprintf("dužnosti %d, čeka %v", brojRedaka(t, c.db, `SELECT COUNT(*) FROM duties WHERE user_id = ?`, id.String()), ceka)
	for _, s := range []string{"password_hash", "phone", "is_active", "is_global_admin", "COALESCE(last_login_at, '')"} {
		out += ", " + s + " " + stupacRacuna(t, c, id, s)
	}
	return out
}

// U slučajnim nizovima izmjena i prijava dva računala sažimaju kad stignu,
// jedno je cijelo vrijeme bez veze i javi se tek na kraju, a jedno samo prima
// i nikad ne sažima. Kad računalo s ključem odbije što je kasno stiglo, sva
// poslije ponovnog pokretanja pokazuju isto što i ono koje nije sažimalo.
func TestSazimanjeINajkasnijeRacunalo(t *testing.T) {
	nizova := 20
	if n, err := strconv.Atoi(os.Getenv("GOCOP_NIZOVA")); err == nil {
		nizova = n
	}
	for sjeme := range nizova {
		t.Run(strconv.Itoa(sjeme), func(t *testing.T) { nizSNajkasnijim(t, rand.New(rand.NewSource(int64(sjeme)))) })
	}
}

func nizSNajkasnijim(t *testing.T, r *rand.Rand) {
	m := novaMreza(t, laptopMreze, treceRacunalo, "ured-bez-sazimanja")
	k, kasni, ured, cijelo := m.kljucem, m.ostala[0], m.ostala[1], m.ostala[2]
	sva := []*cvor{k, kasni, ured, cijelo}
	for _, c := range sva {
		uzDrugogAdministratora(t, c)
	}
	var racuni []uuid.UUID
	for i, u := range []models.User{noviRacun("ana.anic"), noviAdmin("iva.ivic")} {
		var d *models.Duty
		if i == 0 {
			d = &models.Duty{Role: models.RoleNationalDeputy, ScopeType: models.ScopeAll, IsActive: true}
		}
		nuzno(t, m.racuni(k).CreateUser(&u, d))
		racuni = append(racuni, u.ID)
	}
	razmijeniPoGranici(t, sva...)
	odluci := func(potvrdi bool) {
		for _, v := range cekajuVerzije(t, k) {
			odluka := OdbijPromjenuPrava
			if potvrdi && r.Intn(2) == 0 {
				odluka = PotvrdiPromjenuPrava
			}
			_ = odluka(ctxRaz, k.db, k.rec, m.potpis, v, tkoOdlucuje) // prethodna odluka smije ukinuti ovu
		}
	}
	for n := range 25 {
		pricekaj()
		c, id := []*cvor{k, kasni, ured}[r.Intn(3)], racuni[r.Intn(2)]
		switch q := r.Intn(12); {
		case q < 4: // račun koji čeka odluku izmjenu odbije, što ovdje ne smeta
			if u, err := m.racuni(c).GetUserByID(id); err == nil && u != nil {
				[]func(){
					func() { u.Phone = strconv.Itoa(n) },
					func() { u.PasswordHash = "l" + strconv.Itoa(n) },
					func() { u.IsActive = !u.IsActive },
					func() { u.IsGlobalAdmin = !u.IsGlobalAdmin },
				}[r.Intn(4)]()
				_ = m.racuni(c).UpdateUser(u)
			}
		case q < 7:
			_ = m.racuni(c).MarkLogin(id, time.Now().Add(time.Duration(n)*25*time.Hour))
		case q < 9:
			razmijeniPoGranici(t, k, ured, cijelo)
		case q < 11:
			if c != kasni {
				sazmiSve(t, c)
			}
		default:
			odluci(true)
		}
	}
	razmijeniPoGranici(t, k, ured, cijelo)
	sazmiSve(t, ured)
	razmijeniPoGranici(t, []*cvor{k, ured}[r.Intn(2)], kasni)
	razmijeniPoGranici(t, sva...)
	for n := 0; len(cekajuVerzije(t, k)) > 0 && n < 10; n++ {
		odluci(false)
		razmijeniPoGranici(t, sva...)
	}
	pokreniIznova(t, sva...)
	for i, id := range racuni {
		treba := slikaRacuna(t, cijelo, id)
		for _, c := range []*cvor{k, kasni, ured} {
			if ima := slikaRacuna(t, c, id); ima != treba {
				t.Errorf("račun %d, %s:\n ima   %s\n treba %s", i, c.ime, ima, treba)
			}
		}
	}
}

// Kad se podaci za najavu ne daju pročitati, broja nema
func TestNajavaSazimanjaGreskeBaze(t *testing.T) {
	for _, kvar := range []string{
		`DROP TABLE prava_na_potvrdi`,
		`DROP TABLE network`,
		`DROP TABLE record_versions`,
	} {
		c := noviCvor(t, laptopMreze)
		u := noviRacun("ana.anic")
		nuzno(t, NewUserRepository(c.db, c.rec).CreateUser(&u, nil))
		izmijeniRacun(t, NewUserRepository(c.db, c.rec), u.ID, func(u *models.User) { u.Phone = "2" })
		_, err := c.db.Exec(kvar)
		nuzno(t, err)
		if n, err := ZaSazimanje(ctxRaz, c.db, c.rec, time.Now().Add(time.Hour)); err == nil {
			t.Errorf("%s: najavljeno %d bez greške", kvar, n)
		}
	}
	c := noviCvor(t, laptopMreze)
	nuzno(t, c.db.Close())
	if _, err := ZaSazimanje(ctxRaz, c.db, c.rec, time.Now()); err == nil {
		t.Error("zatvorena baza: nema greške")
	}
}

// Spomenik obrisanog računa ne briše se ni poslije sažimanja, kako piše i na
// Održavanju baze: uz njega ostaje i starija verzija računa
func TestSpomenikRacunaOstajePoslijeSazimanja(t *testing.T) {
	c := noviCvor(t, laptopMreze)
	r := NewUserRepository(c.db, c.rec)
	u, zadnji := noviRacun("ana.anic"), noviRacun("ivo.ivic")
	nuzno(t, r.CreateUser(&u, nil))
	pricekaj()
	nuzno(t, r.DeleteUser(u.ID))
	pricekaj()
	nuzno(t, r.CreateUser(&zadnji, nil)) // da spomenik nije zadnji upis računala
	sazmiSve(t, c)
	if n, err := c.rec.PurgeArchived(ctxRaz); err != nil || n != 0 {
		t.Errorf("obrisano spomenika %d, %v", n, err)
	}
	if obrisan, err := r.RacunObrisan(u.ID); err != nil || !obrisan {
		t.Errorf("račun obrisan %v, %v", obrisan, err)
	}
}
