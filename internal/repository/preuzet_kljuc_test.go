package repository

// Računalo koje preuzme ključ mreže potpisuje svoje ranije izmjene računa i dužnosti, ali
// nijednu kad bi zbog njih svi ostali bez stalne uprave (apply_preuzet_kljuc.go). Imena su
// izmišljena.

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// preuzmiKljuc: ključ mreže dobiva računalo c, a dotadašnje ga više nema. Vraća koliko je
// c pritom potpisalo.
func (m *mrezaRacunala) preuzmiKljuc(c *cvor) (int, error) {
	m.predajKljuc(c)
	return PotpisiStanjePrava(ctxRaz, c.db, c.rec, m.potpis)
}

// predajKljuc: ključ mreže drži računalo c, a s njim još ništa nije potpisalo
func (m *mrezaRacunala) predajKljuc(c *cvor) {
	m.ostala = slices.DeleteFunc(m.sva(), func(x *cvor) bool { return x == c })
	m.kljucem.potpis, m.potpis.cvor = nil, c.ime
	m.kljucem, c.potpis = c, m.potpis
}

// upravaNa: na računalu c osoba u ima uključen račun i dužnost uprave
func upravaNa(t *testing.T, c *cvor, u models.User) bool {
	t.Helper()
	return brojRedaka(t, c.db, `SELECT COUNT(*) FROM users u JOIN duties d ON d.user_id = u.id
		WHERE u.id = ? AND u.is_active = 1 AND d.is_active = 1 AND d.is_temporary = 0 AND d.expires_at IS NULL AND d.role = ?`,
		u.ID.String(), models.RoleGlobalAdmin) > 0
}

// dvijeUprave su mreža u kojoj upravu dužnošću imaju samo Ana i Boris, a Iva ima običnu
// dužnost
type dvijeUprave struct {
	m                mrezaRacunala
	k, laptop, ured  *cvor
	ana, boris, iva  models.User
	dAna, dBor, dIva models.Duty
}

func noveDvijeUprave(t *testing.T) *dvijeUprave {
	t.Helper()
	p := &dvijeUprave{ana: noviRacun("ana.anic"), boris: noviRacun("boris.boric"), iva: noviRacun("iva.ivic")}
	p.m, p.k, p.laptop, p.ured = mrezaSUpravom(t)
	for _, c := range p.m.sva() {
		uBazi(t, c, `UPDATE users SET is_global_admin = 0`)
	}
	p.dAna, p.dBor, p.dIva = upravaZa(p.ana.ID), upravaZa(p.boris.ID), obicnaZa(p.iva.ID)
	r := p.m.racuni(p.k)
	for _, u := range []*models.User{&p.ana, &p.boris, &p.iva} {
		nuzno(t, r.CreateUser(u, nil))
	}
	nuzno(t, errors.Join(r.AddDuty(&p.dAna), r.AddDuty(&p.dBor), r.AddDuty(&p.dIva)))
	razmijeniKanalom(t, p.m.sva())
	novaMilisekunda()
	return p
}

// oduzimanjaNaLaptopu su izmjene prije preuzimanja ključa, kojima Ana ostaje bez uprave;
// na tom je računalu Boris tada još ima
var oduzimanjaNaLaptopu = map[string]func(r *UserRepository, p *dvijeUprave) error{
	"opoziv dužnosti": func(r *UserRepository, p *dvijeUprave) error { return r.RevokeDuty(p.dAna.ID) },
	"kraći rok pa opoziv": func(r *UserRepository, p *dvijeUprave) error {
		rok := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
		kraca := p.dAna
		kraca.IsTemporary, kraca.Reason, kraca.Rok, kraca.ExpiresAt = true, "zamjena", &rok, &rok
		err := r.UpdateDuty(&kraca)
		novaMilisekunda()
		return errors.Join(err, r.RevokeDuty(p.dAna.ID))
	},
	"isključen račun": func(r *UserRepository, p *dvijeUprave) error { return r.UpdateUser(iskljucen(p.ana)) },
	"opoziv pa isključen račun": func(r *UserRepository, p *dvijeUprave) error {
		return errors.Join(r.RevokeDuty(p.dAna.ID), r.UpdateUser(iskljucen(p.ana)))
	},
	"odlazak iz službe": func(r *UserRepository, p *dvijeUprave) error {
		_, err := r.OdlazakIzSluzbe(p.ana.ID, models.OdlazakMirovina, time.Now())
		return err
	},
	"brisanje računa": func(r *UserRepository, p *dvijeUprave) error { return r.DeleteUser(p.ana.ID) },
}

func iskljucen(u models.User) *models.User {
	u.IsActive = false
	return &u
}

// Na laptopu je uprava oduzeta Ani, uz ključ mreže Borisu, a zatim ključ prelazi na
// laptop. Ništa se s laptopa ne potpiše, ni pri sljedećem pokretanju, a na popisu piše
// zašto. Borisu se uprava ne vraća. Potvrda ne može oduzeti zadnju upravu dok je ne dobije
// još netko, a nakon toga sve s popisa prođe.
func TestPreuzetKljucNeOduzimaZadnjuUpravu(t *testing.T) {
	for opis, oduzmi := range oduzimanjaNaLaptopu {
		t.Run(opis, func(t *testing.T) {
			p := noveDvijeUprave(t)
			nuzno(t, oduzmi(p.m.racuni(p.laptop), p))
			nuzno(t, p.m.racuni(p.k).RevokeDuty(p.dBor.ID))
			razmijeniKanalom(t, p.m.sva())

			n, err := p.m.preuzmiKljuc(p.laptop)
			if n != 0 || !errors.Is(err, ErrZadnjiAdministrator) || !strings.Contains(err.Error(), "čekaju odluku na stranici Stanje razmjene") {
				t.Errorf("preuzet ključ: %d, %v", n, err)
			}
			p.upravuImaSamoAna(t, "nakon preuzimanja ključa")
			pokreniIznova(t, p.m.sva()...)
			if n, err := PotpisiStanjePrava(ctxRaz, p.laptop.db, p.laptop.rec, p.m.potpis); n != 0 || err != nil {
				t.Errorf("sljedeće pokretanje: %d, %v", n, err)
			}
			p.upravuImaSamoAna(t, "nakon sljedećeg pokretanja")
			if !p.potvrdiSve(t) {
				t.Error("nijedna potvrda nije odbijena zbog zadnje uprave")
			}
			p.upravuImaSamoAna(t, "nakon pokušaja potvrde")

			d := upravaZa(p.iva.ID)
			nuzno(t, p.m.racuni(p.laptop).AddDuty(&d))
			if p.potvrdiSve(t) || len(cekaju(t, p.laptop)) != 0 {
				t.Errorf("uz Ivinu upravu s popisa nije potvrđeno sve: %+v", cekaju(t, p.laptop))
			}
			razmijeniKanalom(t, p.m.sva())
			for _, c := range p.m.sva() {
				if upravaNa(t, c, p.ana) || upravaNa(t, c, p.boris) || !upravaNa(t, c, p.iva) {
					t.Errorf("%s: na kraju upravu treba imati samo Iva", c.ime)
				}
			}
		})
	}
}

// upravuImaSamoAna provjerava poslije razmjene, i da popis laptopa za svaku promjenu kaže
// da je zadržana
func (p *dvijeUprave) upravuImaSamoAna(t *testing.T, kada string) {
	t.Helper()
	razmijeniKanalom(t, p.m.sva())
	for _, c := range p.m.sva() {
		if !upravaNa(t, c, p.ana) || upravaNa(t, c, p.boris) || upravaNa(t, c, p.iva) {
			t.Errorf("%s, %s: upravu treba imati samo Ana", kada, c.ime)
		}
	}
	ceka := cekaju(t, p.laptop)
	if len(ceka) == 0 || slices.ContainsFunc(ceka, func(x PromjenaPrava) bool { return !x.Zadrzana }) {
		t.Errorf("%s: na popisu laptopa trebaju biti zadržane promjene: %+v", kada, ceka)
	}
}

// potvrdiSve potvrđuje promjene s popisa jednu po jednu, najstarije prve; javlja je li
// koja odbijena zbog zadnje uprave
func (p *dvijeUprave) potvrdiSve(t *testing.T) bool {
	t.Helper()
	odbijena := false
	popis := cekaju(t, p.laptop)
	slices.Reverse(popis)
	for _, x := range popis {
		novaMilisekunda()
		err := PotvrdiPromjenuPrava(ctxRaz, p.laptop.db, p.laptop.rec, p.m.potpis, x.VersionID, tkoOdlucuje)
		if err != nil && !errors.Is(err, ErrZadnjiAdministrator) && !errors.Is(err, ErrNemaPromjenePrava) {
			t.Errorf("potvrda %q: %v", x.Promjene, err)
		}
		odbijena = odbijena || errors.Is(err, ErrZadnjiAdministrator)
	}
	return odbijena
}

// Kad su na laptopu opozvane obje uprave, a treća uz ključ, ostaju obje: koja bi se
// potpisala ne smije ovisiti o oznaci dužnosti.
func TestPreuzetKljucZadrziObjeUprave(t *testing.T) {
	p := noveDvijeUprave(t)
	d := upravaZa(p.iva.ID)
	nuzno(t, p.m.racuni(p.k).AddDuty(&d))
	razmijeniKanalom(t, p.m.sva())
	novaMilisekunda()
	nuzno(t, errors.Join(p.m.racuni(p.laptop).RevokeDuty(p.dAna.ID), p.m.racuni(p.laptop).RevokeDuty(p.dBor.ID)))
	nuzno(t, p.m.racuni(p.k).RevokeDuty(d.ID))
	razmijeniKanalom(t, p.m.sva())
	if n, err := p.m.preuzmiKljuc(p.laptop); n != 0 || !errors.Is(err, ErrZadnjiAdministrator) {
		t.Errorf("preuzet ključ: %d, %v", n, err)
	}
	razmijeniKanalom(t, p.m.sva())
	for _, c := range p.m.sva() {
		if !upravaNa(t, c, p.ana) || !upravaNa(t, c, p.boris) || upravaNa(t, c, p.iva) {
			t.Errorf("%s: upravu trebaju imati Ana i Boris, a Iva ne", c.ime)
		}
	}
}

// Na laptopu je uprava dana Ivi, ali ispred te izmjene čeka ranija iz ureda, pa se još ne
// može potpisati. Drugdje Iva zato upravu nema, i Anin opoziv ne smije proći.
func TestPreuzetKljucUpravaSamoNaLaptopu(t *testing.T) {
	p := noveDvijeUprave(t)
	rok := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	zamjena := p.dIva
	zamjena.Role, zamjena.IsTemporary, zamjena.Reason, zamjena.Rok, zamjena.ExpiresAt = models.RoleNationalDeputy, true, "zamjena", &rok, &rok
	nuzno(t, p.m.racuni(p.ured).UpdateDuty(&zamjena))
	novaMilisekunda()
	uprava := p.dIva
	uprava.Role, uprava.ScopeType, uprava.SectorID = models.RoleGlobalAdmin, models.ScopeAll, nil
	nuzno(t, p.m.racuni(p.laptop).UpdateDuty(&uprava))
	nuzno(t, p.m.racuni(p.laptop).RevokeDuty(p.dAna.ID))
	nuzno(t, p.m.racuni(p.k).RevokeDuty(p.dBor.ID))
	razmijeniKanalom(t, p.m.sva())
	if !upravaNa(t, p.laptop, p.iva) || upravaNa(t, p.laptop, p.ana) {
		t.Fatal("prije preuzimanja na laptopu upravu treba imati samo Iva")
	}
	if n, err := p.m.preuzmiKljuc(p.laptop); n != 0 || !errors.Is(err, ErrZadnjiAdministrator) {
		t.Errorf("preuzet ključ: %d, %v", n, err)
	}
	razmijeniKanalom(t, p.m.sva())
	for _, c := range p.m.sva() {
		if !upravaNa(t, c, p.ana) || upravaNa(t, c, p.boris) || upravaNa(t, c, p.iva) {
			t.Errorf("%s: upravu treba imati samo Ana", c.ime)
		}
	}
}

// Dok uprava i dalje postoji, izmjene se potpisuju kao i inače i vrijede svugdje, a na
// popisu ne ostaje ništa.
func TestPreuzetKljucPotpisujeKadUpravaOstaje(t *testing.T) {
	for opis, oduzmi := range oduzimanjaNaLaptopu {
		t.Run(opis, func(t *testing.T) {
			p := noveDvijeUprave(t)
			nuzno(t, oduzmi(p.m.racuni(p.laptop), p))
			razmijeniKanalom(t, p.m.sva())
			if n, err := p.m.preuzmiKljuc(p.laptop); n == 0 || err != nil {
				t.Errorf("preuzet ključ: %d, %v", n, err)
			}
			razmijeniKanalom(t, p.m.sva())
			for _, c := range p.m.sva() {
				if upravaNa(t, c, p.ana) || !upravaNa(t, c, p.boris) || len(cekaju(t, c)) != 0 {
					t.Errorf("%s: upravu treba imati samo Boris, a na popisu ne treba biti ništa: %+v", c.ime, cekaju(t, c))
				}
			}
		})
	}
}

// Kad stalne uprave nema ni bez izmjene s ovog računala, izmjena se potpisuje. Greška baze
// zaustavlja potpis.
func TestPreuzetKljucBezIkakveUprave(t *testing.T) {
	m, k, laptop, _ := mrezaSUpravom(t)
	for _, c := range m.sva() {
		uBazi(t, c, `UPDATE users SET is_global_admin = 0`)
	}
	ana := noviRacun("ana.anic")
	rok := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	d := upravaSRokom(ana.ID, rok)
	nuzno(t, m.racuni(k).CreateUser(&ana, nil))
	nuzno(t, m.racuni(k).AddDuty(&d))
	razmijeniKanalom(t, m.sva())
	novaMilisekunda()
	nuzno(t, m.racuni(laptop).RevokeDuty(d.ID))
	uBazi(t, laptop, `CREATE TRIGGER kvar BEFORE UPDATE ON prava_vlastite WHEN NEW.kljucem = 2 BEGIN SELECT RAISE(ABORT, 'kvar'); END`)
	if n, err := m.preuzmiKljuc(laptop); err == nil || errors.Is(err, ErrZadnjiAdministrator) || n != 0 {
		t.Errorf("uz grešku baze: %d, %v", n, err)
	}
	uBazi(t, laptop, `DROP TRIGGER kvar`)
	if n, err := PotpisiStanjePrava(ctxRaz, laptop.db, laptop.rec, m.potpis); n != 1 || err != nil {
		t.Errorf("preuzet ključ: %d, %v", n, err)
	}
	razmijeniKanalom(t, m.sva())
	m.opozvanaSvugdje(t, "nakon preuzimanja ključa", d.ID)
}

// Na laptopu je Anin račun obrisan, a novi ima isto korisničko ime. Stari se zato ne može
// vratiti, pa se ne potpisuje ništa: bolje i to nego mreža bez uprave.
func TestPreuzetKljucRacunSeNeMozeVratiti(t *testing.T) {
	p := noveDvijeUprave(t)
	nuzno(t, p.m.racuni(p.laptop).DeleteUser(p.ana.ID))
	nuzno(t, p.m.racuni(p.k).RevokeDuty(p.dBor.ID))
	razmijeniKanalom(t, p.m.sva())
	nova := noviRacun(p.ana.Username)
	nuzno(t, p.m.racuni(p.laptop).CreateUser(&nova, nil))
	prije := brojVerzijaUKnjizi(t, p.laptop)
	if n, err := p.m.preuzmiKljuc(p.laptop); n != 0 || err == nil || errors.Is(err, ErrZadnjiAdministrator) || brojVerzijaUKnjizi(t, p.laptop) != prije {
		t.Errorf("preuzet ključ: %d, %v", n, err)
	}
}

// Laptop preuzme ključ dok na Ivinu računu čeka lozinka iz ureda, a uprava joj je istekla.
// Vlastite izmjene laptop ne potpiše, jer bi svi ostali bez uprave, ali ni tada lozinka iz
// ureda ne prođe bez odluke: odbije se, i to se vidi među odlukama.
func TestPreuzetKljucIsteklaUprava(t *testing.T) {
	p := noveDvijeUprave(t)
	g := gubitak{m: p.m, k: p.k, laptop: p.laptop, ured: p.ured, u: p.iva, d: upravaZa(p.iva.ID)}
	nuzno(t, p.m.racuni(p.k).AddDuty(&g.d))
	g.dajRok(t)
	novaMilisekunda()
	p.m.izmijeniNa(t, p.laptop, p.iva.ID, func(u *models.User) { u.Phone = telefon })
	p.m.izmijeniNa(t, p.ured, p.iva.ID, func(u *models.User) { u.PasswordHash = "iz-ureda" })
	nuzno(t, errors.Join(p.m.racuni(p.laptop).RevokeDuty(p.dAna.ID), p.m.racuni(p.k).RevokeDuty(p.dBor.ID)))
	razmijeniKanalom(t, p.m.sva())
	prije := lozinkaIUkljucen(t, p.laptop, p.iva)
	pomakniSat(t, 2)
	if _, err := p.m.preuzmiKljuc(p.laptop); !errors.Is(err, ErrZadnjiAdministrator) {
		t.Errorf("preuzet ključ: %v, a vlastite izmjene trebaju čekati", err)
	}
	if ima := odbijeno(t, p.laptop, p.iva); !slices.Equal(ima, []string{opisLozinke}) {
		t.Errorf("odbijeno %q, a treba samo lozinka", ima)
	}
	razmijeniKanalom(t, p.m.sva())
	for _, c := range p.m.sva() {
		if ima := lozinkaIUkljucen(t, c, p.iva); ima != prije {
			t.Errorf("%s: račun %q, a treba %q", c.ime, ima, prije)
		}
	}
}
