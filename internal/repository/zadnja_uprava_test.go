package repository

// Zadnja stalna uprava ne može se oduzeti nijednom izmjenom (zadnja_uprava.go). Imena su
// izmišljena.

import (
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// jedinaUprava su mreža i osoba koja u njoj jedina ima stalnu upravu: dužnošću ili
// oznakom globalnog administratora. Svi to znaju.
func jedinaUprava(t *testing.T, oznakom bool) (mrezaRacunala, models.User, models.Duty) {
	t.Helper()
	m := novaMreza(t, laptopMreze)
	for _, c := range m.sva() {
		uBazi(t, c, `UPDATE users SET is_global_admin = 0`)
	}
	u := noviRacun("iva.ivic")
	u.IsGlobalAdmin = oznakom
	d := upravaZa(u.ID)
	if oznakom {
		d = obicnaZa(u.ID)
	}
	nuzno(t, m.racuni(m.kljucem).CreateUser(&u, nil))
	nuzno(t, m.racuni(m.kljucem).AddDuty(&d))
	razmijeniKanalom(t, m.sva())
	return m, u, d
}

// oduzimanjaUprave su izmjene kojima osoba prestaje imati stalnu upravu, i početak
// poruke kad ih program odbije
var oduzimanjaUprave = map[string]struct {
	oznakom bool // upravu daje oznaka na računu, a ne dužnost
	poruka  string
	oduzmi  func(t *testing.T, r *UserRepository, u models.User, d models.Duty) error
}{
	"opoziv": {false, "Dužnost nije opozvana: ", func(_ *testing.T, r *UserRepository, _ models.User, d models.Duty) error {
		return r.RevokeDuty(d.ID)
	}},
	"druga uloga": {false, "Dužnost nije promijenjena: ", func(_ *testing.T, r *UserRepository, _ models.User, d models.Duty) error {
		d.Role = models.RoleOperator
		return r.UpdateDuty(&d)
	}},
	"rok": {false, "Dužnost nije promijenjena: ", func(_ *testing.T, r *UserRepository, _ models.User, d models.Duty) error {
		sutra := time.Now().Add(24 * time.Hour)
		d.Rok, d.ExpiresAt, d.IsTemporary = &sutra, &sutra, true
		return r.UpdateDuty(&d)
	}},
	"odlazak iz službe": {false, "Odlazak iz službe nije upisan: ", func(_ *testing.T, r *UserRepository, u models.User, _ models.Duty) error {
		_, err := r.OdlazakIzSluzbe(u.ID, models.OdlazakMirovina, time.Now())
		return err
	}},
	"brisanje računa": {false, "Račun nije obrisan: ", func(_ *testing.T, r *UserRepository, u models.User, _ models.Duty) error {
		return r.DeleteUser(u.ID)
	}},
	"isključen račun": {false, "Račun nije isključen: ", func(t *testing.T, r *UserRepository, u models.User, _ models.Duty) error {
		x, err := r.GetUserByID(u.ID)
		nuzno(t, err)
		x.IsActive = false
		return r.UpdateUser(x)
	}},
	"skinuta oznaka": {true, "Oznaka nije skinuta: ", func(t *testing.T, r *UserRepository, u models.User, _ models.Duty) error {
		x, err := r.GetUserByID(u.ID)
		nuzno(t, err)
		x.IsGlobalAdmin = false
		return r.UpdateUser(x)
	}},
}

// Izmjena koja bi oduzela zadnju stalnu upravu odbije se i uz ključ mreže i na drugom
// računalu, i ne ostavi trag. Kad stalnu upravu ima još netko, prolazi.
func TestZadnjaUpravaSeNeOduzima(t *testing.T) {
	for ime, s := range oduzimanjaUprave {
		for _, uzKljuc := range []bool{true, false} {
			t.Run(ime, func(t *testing.T) {
				m, u, d := jedinaUprava(t, s.oznakom)
				c := m.ostala[0]
				if uzKljuc {
					c = m.kljucem
				}
				r := m.racuni(c)
				prije := brojVerzijaUKnjizi(t, c)
				err := s.oduzmi(t, r, u, d)
				if !errors.Is(err, ErrZadnjiAdministrator) || !strings.HasPrefix(err.Error(), s.poruka+"nitko drugi nema trajna prava") {
					t.Fatalf("zadnja uprava: %v", err)
				}
				if n := brojVerzijaUKnjizi(t, c); n != prije || !vrijediNa(t, c, d.ID) || stupacRacuna(t, c, u.ID, "is_active") != "1" {
					t.Errorf("odbijena izmjena ostavila je trag: %d novih verzija, dužnost vrijedi %v", n-prije, vrijediNa(t, c, d.ID))
				}
				uzDrugogAdministratora(t, c)
				nuzno(t, s.oduzmi(t, r, u, d))
			})
		}
	}
}

// Privremena uprava ne računa se kao stalna: uz nju se zadnja stalna ne može oduzeti.
// Gdje stalne uprave ni prije nije bilo, izmjena prolazi.
func TestZadnjaUpravaUzPrivremenu(t *testing.T) {
	m, _, d := jedinaUprava(t, false)
	r := m.racuni(m.kljucem)
	v := noviRacun("ana.anic")
	privremena := upravaSRokom(v.ID, time.Now().Add(24*time.Hour))
	nuzno(t, r.CreateUser(&v, nil))
	nuzno(t, r.AddDuty(&privremena))
	if err := r.RevokeDuty(d.ID); !errors.Is(err, ErrZadnjiAdministrator) {
		t.Errorf("uz privremenu upravu: %v", err)
	}
	uBazi(t, m.kljucem, `UPDATE duties SET is_active = 0 WHERE id = ?`, d.ID.String())
	nuzno(t, r.RevokeDuty(privremena.ID))
}

// Opoziv s drugog računala, koje zna za još jednu upravu, čeka, pa ga ista provjera
// zaustavi pri potvrdi dok ta uprava ne vrijedi i uz ključ mreže.
func TestZadnjaUpravaPriPotvrdiOpoziva(t *testing.T) {
	m, _, d := jedinaUprava(t, false)
	k, b := m.kljucem, m.ostala[0]
	nova := noviRacun("ana.anic")
	nuzno(t, m.racuni(b).CreateUser(&nova, nil))
	novaUprava := upravaZa(nova.ID)
	nuzno(t, m.racuni(b).AddDuty(&novaUprava))
	nuzno(t, m.racuni(b).RevokeDuty(d.ID))
	razmijeniKanalom(t, m.sva())
	potvrdi := func(d models.Duty) error {
		return PotvrdiPromjenuPrava(ctxRaz, k.db, k.rec, m.potpis, jedinaDuznostCeka(t, k, d), tkoOdlucuje)
	}
	if err := potvrdi(d); !errors.Is(err, ErrZadnjiAdministrator) || !vrijediNa(t, k, d.ID) {
		t.Fatalf("potvrda opoziva zadnje uprave: %v", err)
	}
	nuzno(t, potvrdi(novaUprava))
	nuzno(t, potvrdi(d))
	razmijeniKanalom(t, m.sva())
	m.opozvanaSvugdje(t, "nakon potvrde", d.ID)
}

// Opoziv koji je računalo s ključem mreže već potpisalo vrijedi i kad oduzme zadnju
// upravu, na svakom računalu, a NemaStalneUprave to javi.
func TestPotpisanOpozivZadnjeUprave(t *testing.T) {
	m, _, d := jedinaUprava(t, false)
	k, b := m.kljucem, m.ostala[0]
	nema := func(c *cvor) bool {
		t.Helper()
		da, err := NemaStalneUprave(ctxRaz, c.db)
		nuzno(t, err)
		return da
	}
	if nema(k) || nema(b) {
		t.Error("prije opoziva stalna uprava postoji")
	}
	// kao raniji program: opoziv se potpiše bez provjere
	tx, err := k.db.BeginTx(ctxRaz, nil)
	nuzno(t, err)
	defer tx.Rollback()
	nuzno(t, m.racuni(k).opozoviDuznost(ctxRaz, tx, d.ID))
	nuzno(t, tx.Commit())
	razmijeniKanalom(t, m.sva())
	m.opozvanaSvugdje(t, "nakon razmjene", d.ID)
	if !nema(k) || !nema(b) {
		t.Errorf("nakon opoziva stalne uprave nema: uz ključ %v, na laptopu %v", nema(k), nema(b))
	}
	uBazi(t, b, `UPDATE users SET is_active = 0`)
	if nema(b) {
		t.Error("računalo bez uključenih računa ne broji se")
	}
	nuzno(t, b.db.Close())
	if da, err := NemaStalneUprave(ctxRaz, b.db); err == nil || da {
		t.Errorf("zatvorena baza: %v, %v", da, err)
	}
}

// Nova mreža: prvi administrator napravi svoj račun, a početni se zatim isključi.
func TestZadnjaUpravaPrviAdministrator(t *testing.T) {
	c := noviCvor(t, "ured-proba")
	uBazi(t, c, `UPDATE users SET is_global_admin = 0`)
	r := NewUserRepository(c.db, ledger.New(c.db, "ured-proba"))
	pocetni, prvi := noviAdmin("admin"), noviAdmin("iva.ivic")
	nuzno(t, r.CreateUser(&pocetni, nil))
	nuzno(t, r.CreateUser(&prvi, nil))
	pocetni.IsActive = false
	nuzno(t, r.UpdateUser(&pocetni))
	prvi.IsActive = false
	if err := r.UpdateUser(&prvi); !errors.Is(err, ErrZadnjiAdministrator) {
		t.Errorf("isključenje prvog administratora: %v", err)
	}
}
