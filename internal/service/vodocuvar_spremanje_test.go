package service

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Testovi VodocuvarService.Spremi: tko vodi dnevnik, radno vrijeme,
// predan, prenesen i arhiviran list, redni broj u knjizi, zadaci na listu i
// vodostaji upisani pri predaji. Podaci su izmišljeni: sektor P, područja 1
// i 2, letva Primjerovo i vodočuvar Pero Perić (pperic).

type okolinaVodocuvara struct {
	baza     *sql.DB
	vs       *VodocuvarService
	repo     *repository.VodocuvarRepository
	readings *repository.ReadingRepository
	letva    *models.Station
}

func novaOkolinaVodocuvara(t *testing.T) *okolinaVodocuvara {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "vodocuvar.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	for _, q := range []string{
		`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('P', 'Sektor P', 'VGO Primjerovo', 'COP Primjerovo')`,
		`INSERT INTO areas (id, sector_id, name, vgi_name, subcenter) VALUES (1, 'P', 'Mali sliv Primjerica', 'VGI Primjerica', ''),
			(2, 'P', 'Mali sliv Probni', 'VGI Probni', '')`,
	} {
		if _, err := baza.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec := ledger.New(baza, "test")
	o := &okolinaVodocuvara{baza: baza, repo: repository.NewVodocuvarRepository(baza, rec), readings: repository.NewReadingRepository(baza, rec)}
	o.vs = NewVodocuvarService(o.repo, nil, "cvor-probni")
	o.vs.sad = vdSat
	// bez registra organizacije i klijenta prilike ostaju prazne, bez mreže
	o.vs.SetWeather(nil)
	o.letva = &models.Station{ID: uuid.New(), Code: "primjerovo", Name: "Primjerovo"}
	if err := repository.NewStationRepository(baza, rec).CreateStation(context.Background(), o.letva); err != nil {
		t.Fatal(err)
	}
	return o
}

// vdPperic je Pero Perić s danim zaduženjima
func vdPperic(duznosti ...models.Duty) *models.User {
	return &models.User{ID: uuid.New(), Username: "pperic", FullName: "Pero Perić", IsActive: true, Duties: duznosti}
}

// vdDuznost je aktivno zaduženje na području sektora P
func vdDuznost(uloga models.Role, podrucje int, primarna bool) models.Duty {
	sektor := "P"
	return models.Duty{Title: "Probno zaduženje", Role: uloga, ScopeType: models.ScopeArea, SectorID: &sektor, AreaID: &podrucje,
		IsActive: true, IsPrimary: primarna}
}

// vdVodocuvar je Pero Perić, vodočuvar na području 1
func vdVodocuvar() *models.User {
	return vdPperic(vdDuznost(models.RoleWaterGuard, 1, true))
}

// vdDan je dan u tekućoj godini. Sat servisa u testovima stoji na kraju
// godine (vdSat), pa je svaki takav dan već počeo i testovi ne ovise o tome
// koji je danas dan. Nov list za takav dan test otvara na sam dan (naDan).
func vdDan(mjesec time.Month, dan int) time.Time {
	return time.Date(time.Now().In(models.Zagreb).Year(), mjesec, dan, 0, 0, 0, 0, models.Zagreb)
}

// vdSat je sat servisa u testovima: podne 31. prosinca tekuće godine
func vdSat() time.Time { return vdDan(time.December, 31).Add(12 * time.Hour) }

// naDan stavlja sat servisa na podne zadanog dana. Nov list otvara se na
// svoj dan ili unaprijed, a za dan koji je prošao više ne (Odluke
// (8. 10. 2026.), pitanje 6), pa test koji otvara list za neki dan prvo
// pomakne sat na taj dan.
func (o *okolinaVodocuvara) naDan(dan time.Time) {
	o.vs.sad = func() time.Time { return pocetakDana(dan).Add(12 * time.Hour) }
}

func vdUnos(opis string) UnosLista {
	return UnosLista{Od: "07:00", Do: "15:00", Opis: opis}
}

// vdZadatak zadaje otvoren zadatak vodočuvaru za dan
func (o *okolinaVodocuvara) vdZadatak(t *testing.T, u *models.User, tekst string, za time.Time) *models.Zadatak {
	t.Helper()
	z := &models.Zadatak{UserID: u.ID.String(), Sektor: "P", AreaID: 1, Tekst: tekst, Zadao: "Pero Perić", ZadanoAt: za.AddDate(0, 0, -1),
		Za: za, Status: models.ZadatakOtvoren}
	if err := o.repo.SaveZadatak(context.Background(), z); err != nil {
		t.Fatal(err)
	}
	return z
}

func (o *okolinaVodocuvara) vdZadatakIzBaze(t *testing.T, id string) *models.Zadatak {
	t.Helper()
	z, err := o.repo.GetZadatak(context.Background(), id)
	if err != nil || z == nil {
		t.Fatalf("zadatak %s: %v %v", id, z, err)
	}
	return z
}

func (o *okolinaVodocuvara) vdListIzBaze(t *testing.T, u *models.User, dan time.Time) *models.VodocuvarskiList {
	t.Helper()
	l, err := o.repo.ZaDan(context.Background(), u.ID.String(), dan)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func vdNaListu(l *models.VodocuvarskiList, id string) *models.ZadatakNaListu {
	for i := range l.Zadaci {
		if l.Zadaci[i].ID == id {
			return &l.Zadaci[i]
		}
	}
	return nil
}

func vdGreska(t *testing.T, err error, sadrzi string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), sadrzi) {
		t.Fatalf("očekivana greška s %q, dobiveno %v", sadrzi, err)
	}
}

// Dnevnik vodi samo tko ima aktivno zaduženje vodočuvara; rukovoditelj,
// strojar i bivši vodočuvar ga nemaju, a bez osobe nema ni upisa.
func TestDnevnikVodiSamoVodocuvar(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	dan := vdDan(time.March, 10)

	if _, err := o.vs.Spremi(ctx, nil, dan, vdUnos(""), false); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("bez osobe: %v", err)
	}
	bivsi := vdDuznost(models.RoleWaterGuard, 1, true)
	bivsi.IsActive = false
	for naziv, u := range map[string]*models.User{
		"rukovoditelj područja": vdPperic(vdDuznost(models.RoleAreaLeader, 1, true)),
		"strojar":               vdPperic(vdDuznost(models.RoleMachinist, 1, true)),
		"bivši vodočuvar":       vdPperic(bivsi),
		"bez zaduženja":         vdPperic(),
	} {
		if _, err := o.vs.Spremi(ctx, u, dan, vdUnos(""), false); !errors.Is(err, ErrNijeVodocuvar) {
			t.Errorf("%s: %v", naziv, err)
		}
		if VodiDnevnik(u) {
			t.Errorf("%s vodi dnevnik", naziv)
		}
	}
	if VodiDnevnik(nil) {
		t.Error("nitko vodi dnevnik")
	}
	if n, _ := o.repo.List(ctx, repository.FiltarListova{}); len(n) != 0 {
		t.Errorf("odbijeni upisi ostavili su %d listova", len(n))
	}
}

// List nosi sektor i područje zaduženja vodočuvara: glavnog ako ga ima,
// inače prvog aktivnog. Zaduženja drugih uloga ne računaju se.
func TestListNosiPodrucjeZaduzenjaVodocuvara(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()

	o.naDan(vdDan(time.March, 10))
	glavno := vdPperic(vdDuznost(models.RoleAreaLeader, 1, true), vdDuznost(models.RoleWaterGuard, 1, false), vdDuznost(models.RoleWaterGuard, 2, true))
	l, err := o.vs.Spremi(ctx, glavno, vdDan(time.March, 10), vdUnos(""), false)
	if err != nil {
		t.Fatal(err)
	}
	if l.Sektor != "P" || l.AreaID != 2 {
		t.Errorf("glavno zaduženje: %s/%d, očekivano P/2", l.Sektor, l.AreaID)
	}
	if l.Ime != "Pero Perić" || l.UserID != glavno.ID.String() || l.Cvor != "cvor-probni" {
		t.Errorf("list: ime %q, osoba %s, čvor %q", l.Ime, l.UserID, l.Cvor)
	}

	neaktivno := vdDuznost(models.RoleWaterGuard, 2, true)
	neaktivno.IsActive = false
	prvo := vdPperic(neaktivno, vdDuznost(models.RoleWaterGuard, 1, false), vdDuznost(models.RoleWaterGuard, 2, false))
	l, err = o.vs.Spremi(ctx, prvo, vdDan(time.March, 10), vdUnos(""), false)
	if err != nil {
		t.Fatal(err)
	}
	if l.AreaID != 1 {
		t.Errorf("bez aktivnog glavnog zaduženja list je na području %d, očekivano prvo aktivno (1)", l.AreaID)
	}
}

// Radno vrijeme upisuje se kao sati i minute. Pogrešan upis odbija cijeli
// list, a razmaci se brišu iz svih polja.
func TestRadnoVrijemeNaListu(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	dan := vdDan(time.March, 10)
	o.naDan(dan)

	for _, k := range []struct{ od, do string }{
		{"", "15:00"}, {"07:00", ""}, {"7", "15:00"}, {"07:00", "15h"}, {"24:00", "15:00"}, {"07:60", "15:00"}, {"07:00:00", "15:00"},
	} {
		unos := vdUnos("obilazak nasipa")
		unos.Od, unos.Do = k.od, k.do
		_, err := o.vs.Spremi(ctx, u, dan, unos, false)
		vdGreska(t, err, "radno vrijeme upiši kao sate i minute")
	}
	if l := o.vdListIzBaze(t, u, dan); l != nil {
		t.Fatalf("odbijeni upis spremio je list %+v", l)
	}

	l, err := o.vs.Spremi(ctx, u, dan, UnosLista{Od: " 06:30 ", Do: "14:30\t", Prilike: "  sunčano ", Naredbe: " pregled ustave ",
		Opis: "\nobilazak nasipa\n", Zapazanja: "  procjedna voda kod rkm 12  "}, false)
	if err != nil {
		t.Fatal(err)
	}
	if l.Od != "06:30" || l.Do != "14:30" || l.Prilike != "sunčano" || l.Naredbe != "pregled ustave" ||
		l.Opis != "obilazak nasipa" || l.Zapazanja != "procjedna voda kod rkm 12" {
		t.Errorf("polja nisu očišćena: %+v", l)
	}
	if l.Sati() != 8 {
		t.Errorf("sati: %v", l.Sati())
	}
	// jednoznamenkasti sat prolazi, a sprema se kao i na ostalim listovima: 07:00
	unos := vdUnos("")
	unos.Od, unos.Do = "7:00", "9:05"
	l, err = o.vs.Spremi(ctx, u, dan, unos, false)
	if err != nil {
		t.Fatal(err)
	}
	if l.Od != "07:00" || l.Do != "09:05" {
		t.Errorf("radno vrijeme: %q–%q", l.Od, l.Do)
	}
	if b := o.vdListIzBaze(t, u, dan); b.Od != "07:00" || b.Do != "09:05" {
		t.Errorf("spremljeno radno vrijeme: %q–%q", b.Od, b.Do)
	}
	// noćni rad: svršetak prije početka znači rad preko ponoći
	unos = UnosLista{Od: "22:00", Do: "06:00"}
	if l, err = o.vs.Spremi(ctx, u, dan, unos, false); err != nil {
		t.Fatal(err)
	}
	if l.Sati() != 8 {
		t.Errorf("noćni rad: %v sati", l.Sati())
	}
}

// Nov list dobiva radno vrijeme iz postavki organizacije, a bez postavki
// 07:30–15:30. Upis ga ipak mora imati.
func TestPripremaListaRadnoVrijeme(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	o.naDan(vdDan(time.March, 10))

	l, err := o.vs.Pripremi(ctx, u, vdDan(time.March, 10))
	if err != nil {
		t.Fatal(err)
	}
	if l.Od != "07:30" || l.Do != "15:30" || l.ID != "" || l.Broj != 0 {
		t.Errorf("zadani list: %+v", l)
	}
	o.vs.SetRadnoVrijeme(func(context.Context) (string, string) { return "06:00", "" })
	if l, _ = o.vs.Pripremi(ctx, u, vdDan(time.March, 10)); l.Od != "07:30" || l.Do != "15:30" {
		t.Errorf("napola postavljeno radno vrijeme: %s–%s", l.Od, l.Do)
	}
	o.vs.SetRadnoVrijeme(func(context.Context) (string, string) { return "06:00", "14:00" })
	if l, _ = o.vs.Pripremi(ctx, u, vdDan(time.March, 10)); l.Od != "06:00" || l.Do != "14:00" {
		t.Errorf("radno vrijeme organizacije: %s–%s", l.Od, l.Do)
	}
	// Spremi ne nasljeđuje radno vrijeme iz pripreme: prazan upis se odbija
	_, err = o.vs.Spremi(ctx, u, vdDan(time.March, 10), UnosLista{Opis: "obilazak"}, false)
	vdGreska(t, err, "radno vrijeme")
	// pripremljen list nije spremljen
	if l := o.vdListIzBaze(t, u, vdDan(time.March, 10)); l != nil {
		t.Errorf("priprema je spremila list")
	}
	if _, err := o.vs.Pripremi(ctx, vdPperic(), vdDan(time.March, 10)); !errors.Is(err, ErrNijeVodocuvar) {
		t.Errorf("priprema bez zaduženja: %v", err)
	}
}

// Svaki list nosi redni broj od prvog spremanja, kao stranica u knjizi:
// izmjena ga ne mijenja, nova stranica dobiva sljedeći, a knjiga svake
// godine počinje od 1. Do Odluka (8. 10. 2026.) broj je pratio redoslijed
// upisa, pa je raniji dan upisan kasnije dobivao sljedeći broj. Po pitanju
// 6 list za dan koji je prošao više se ne otvara, nego se unaprijed
// priprema kao nacrt bez broja, pa brojevi idu redom dana.
func TestRedniBrojLista(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	spremi := func(dan time.Time) *models.VodocuvarskiList {
		t.Helper()
		l, err := o.vs.Spremi(ctx, u, dan, vdUnos(""), false)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	o.naDan(vdDan(time.March, 10))
	if l := spremi(vdDan(time.March, 10)); l.Broj != 1 || l.ID == "" {
		t.Errorf("prvi list: broj %d, id %q", l.Broj, l.ID)
	}
	prvi := spremi(vdDan(time.March, 10))
	if prvi.Broj != 1 {
		t.Errorf("izmjena prvog lista promijenila je broj u %d", prvi.Broj)
	}
	// nacrti unaprijed su bez broja, i kad su upisani obrnutim redom
	for _, d := range []int{12, 11} {
		if l := spremi(vdDan(time.March, d)); l.Broj != 0 {
			t.Errorf("nacrt za %d. 3. unaprijed: broj %d", d, l.Broj)
		}
	}
	o.naDan(vdDan(time.March, 11))
	if l := spremi(vdDan(time.March, 11)); l.Broj != 2 {
		t.Errorf("list od 11. 3.: broj %d", l.Broj)
	}
	o.naDan(vdDan(time.March, 12))
	if l := spremi(vdDan(time.March, 12)); l.Broj != 3 {
		t.Errorf("list od 12. 3.: broj %d", l.Broj)
	}
	// drugi vodočuvar ima svoju knjigu
	drugi := vdVodocuvar()
	if l, err := o.vs.Spremi(ctx, drugi, vdDan(time.March, 12), vdUnos(""), false); err != nil || l.Broj != 1 {
		t.Errorf("knjiga drugog vodočuvara: %v %v", l, err)
	}
	// iduće godine knjiga počinje ispočetka; list se sprema kad je taj dan
	// došao, jer se unaprijed priprema najviše 30 dana
	iduce := vdDan(time.March, 10).AddDate(1, 0, 0)
	o.vs.sad = func() time.Time { return iduce.Add(12 * time.Hour) }
	if l := spremi(iduce); l.Broj != 1 {
		t.Errorf("iduća godina: broj %d", l.Broj)
	}
	listovi, err := o.vs.Moji(ctx, u, vdDan(time.March, 10).Year())
	if err != nil || len(listovi) != 3 {
		t.Fatalf("listovi u godini: %d %v", len(listovi), err)
	}
}

// Predan list više se ne mijenja; ni prenesen iz ranije evidencije, ni
// list iz arhivirane knjige prošle godine.
func TestZakljucenListSeNeMijenja(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	dan := vdDan(time.March, 10)
	o.naDan(dan)

	predan, err := o.vs.Spremi(ctx, u, dan, vdUnos("obilazak nasipa"), true)
	if err != nil {
		t.Fatal(err)
	}
	if !predan.Predan() || predan.PredanoAt.After(time.Now()) {
		t.Fatalf("list nije predan: %+v", predan.PredanoAt)
	}
	_, err = o.vs.Spremi(ctx, u, dan, vdUnos("drugi opis"), false)
	vdGreska(t, err, "je predan i više se ne mijenja")
	_, err = o.vs.Spremi(ctx, u, dan, vdUnos("drugi opis"), true)
	vdGreska(t, err, "je predan i više se ne mijenja")
	ponovljena := (*PonovljenaPredaja)(nil)
	if errors.As(err, &ponovljena) {
		t.Error("predaja s drugim opisom smatra se ponovljenom")
	}
	_, err = o.vs.Spremi(ctx, u, dan, vdUnos("obilazak nasipa"), true)
	vdGreska(t, err, "je predan i više se ne mijenja")
	if !errors.As(err, &ponovljena) || ponovljena.List.ID != predan.ID {
		t.Errorf("ista predaja poslana dvaput: %v", err)
	}
	if l := o.vdListIzBaze(t, u, dan); l.Opis != "obilazak nasipa" || !l.PredanoAt.Equal(*predan.PredanoAt) {
		t.Errorf("predan list promijenjen: %q %v", l.Opis, l.PredanoAt)
	}

	prenesen := &models.VodocuvarskiList{UserID: u.ID.String(), Ime: "Pero Perić", Sektor: "P", AreaID: 1, Datum: vdDan(time.March, 11),
		Opis: "obilazak iz stare evidencije", Rekonstrukcija: true, Izvor: "probni-zapis-1"}
	if err := o.repo.Save(ctx, prenesen); err != nil {
		t.Fatal(err)
	}
	o.naDan(vdDan(time.March, 11))
	const porukaPrenesen = "list za 11.03."
	for _, predaj := range []bool{false, true} {
		_, err = o.vs.Spremi(ctx, u, vdDan(time.March, 11), vdUnos("novi opis"), predaj)
		vdGreska(t, err, porukaPrenesen)
		vdGreska(t, err, "prenesen je iz starog programa, pa se ovdje ne mijenja. Ako taj dan trebaš voditi u goCOP-u, javi se rukovoditelju ili administratoru")
	}
	if l := o.vdListIzBaze(t, u, vdDan(time.March, 11)); l.Opis != "obilazak iz stare evidencije" || l.Predan() {
		t.Errorf("prenesen list promijenjen: %+v", l)
	}
	o.naDan(dan)

	// List za dan koji je prošao više se ne otvara (Odluke (8. 10. 2026.),
	// pitanje 6), pa arhivirana knjiga ima listove koji već postoje: nacrt
	// iz prošle godine ostaje kakav je bio.
	lani := vdDan(time.March, 10).AddDate(-1, 0, 0)
	silvestrovo := vdDan(time.January, 1).AddDate(0, 0, -1)
	for _, d := range []time.Time{lani, silvestrovo} {
		if err := o.repo.Save(ctx, &models.VodocuvarskiList{UserID: u.ID.String(), Ime: "Pero Perić", Sektor: "P", AreaID: 1, Datum: d, Od: "07:00", Do: "15:00", Opis: "nacrt"}); err != nil {
			t.Fatal(err)
		}
	}
	_, err = o.vs.Spremi(ctx, u, lani, vdUnos("kasni upis"), false)
	vdGreska(t, err, "list nije spremljen: knjiga za")
	if l := o.vdListIzBaze(t, u, lani); l == nil || l.Opis != "nacrt" {
		t.Errorf("upis u arhiviranu knjigu: %+v", l)
	}
	// i 31. prosinca prošle godine je u zaključenoj knjizi, a 1. siječnja nije
	_, err = o.vs.Spremi(ctx, u, vdDan(time.January, 1).Add(-time.Minute), vdUnos(""), false)
	vdGreska(t, err, "i u nju se više ne upisuje")
	o.naDan(vdDan(time.January, 1))
	if _, err := o.vs.Spremi(ctx, u, vdDan(time.January, 1), vdUnos(""), false); err != nil {
		t.Errorf("1. siječnja: %v", err)
	}
}

// Predaja traži opis rada. Odbijena predaja ne predaje list, ali upisano ne
// gubi: sprema ga kao nacrt.
func TestPredajaTraziOpis(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	dan := vdDan(time.March, 10)
	o.naDan(dan)

	_, err := o.vs.Spremi(ctx, u, dan, UnosLista{Od: "07:00", Do: "15:00", Zapazanja: "nacrt"}, true)
	vdGreska(t, err, "prije predaje upiši opis radnih aktivnosti; upisano je spremljeno kao nacrt")
	if l := o.vdListIzBaze(t, u, dan); l == nil || l.Predan() || l.Zapazanja != "nacrt" || l.Broj != 1 {
		t.Fatalf("odbijena predaja nije spremila nacrt: %+v", l)
	}

	_, err = o.vs.Spremi(ctx, u, dan, UnosLista{Od: "08:00", Do: "16:00", Zapazanja: "izmjena"}, true)
	vdGreska(t, err, "opis radnih aktivnosti")
	l := o.vdListIzBaze(t, u, dan)
	if l.Predan() || l.Zapazanja != "izmjena" || l.Od != "08:00" {
		t.Errorf("odbijena predaja izgubila je upisano: %+v", l)
	}
	// nacrt bez opisa smije se spremiti
	if l, err := o.vs.Spremi(ctx, u, dan, vdUnos(""), false); err != nil || l.Predan() {
		t.Errorf("nacrt bez opisa: %v", err)
	}
	if l, err := o.vs.Spremi(ctx, u, dan, vdUnos("obilazak nasipa"), true); err != nil || !l.Predan() || l.Broj != 1 {
		t.Errorf("predaja s opisom: %v %v", l, err)
	}
}

// Otvoreni zadaci rukovoditelja stoje na listu od dana za koji su zadani.
// Na nacrtu vodočuvar označava stanje, a u evidenciji zadataka zadatak se
// zaključuje tek predajom lista.
func TestZadaciNaListuIPredaja(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	dan := vdDan(time.March, 10)
	o.naDan(dan)

	ustava := o.vdZadatak(t, u, "pregledati ustavu", dan)
	nasip := o.vdZadatak(t, u, "obići nasip", dan)
	propust := o.vdZadatak(t, u, "očistiti propust", dan)
	kasniji := o.vdZadatak(t, u, "pregled crpne stanice", dan.AddDate(0, 0, 2))
	tudji := o.vdZadatak(t, vdVodocuvar(), "tuđi zadatak", dan)

	l, err := o.vs.Spremi(ctx, u, dan, vdUnos(""), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Zadaci) != 3 || vdNaListu(l, kasniji.ID) != nil || vdNaListu(l, tudji.ID) != nil {
		t.Fatalf("zadaci na listu: %+v", l.Zadaci)
	}
	for _, z := range l.Zadaci {
		if z.Status != models.ZadatakOtvoren || z.Zadao != "Pero Perić" {
			t.Errorf("zadatak na novom listu: %+v", z)
		}
	}

	// obavljen i odbačen zadatak traže upis što je napravljeno ili zašto nije
	for _, status := range []string{models.ZadatakObavljen, models.ZadatakOdbacen} {
		unos := vdUnos("")
		unos.Zadaci = map[string]UnosZadatka{ustava.ID: {Status: status, Obavljeno: "  "}}
		_, err := o.vs.Spremi(ctx, u, dan, unos, false)
		vdGreska(t, err, "uz zadatak „pregledati ustavu” upiši što je napravljeno ili zašto nije")
	}

	// nepoznato stanje s obrasca odbija se, i stanje iz ranije evidencije
	// (bez odgovora) koje vodočuvar ne može označiti; list ostaje kakav je bio
	for _, status := range []string{"NEPOZNATO", models.ZadatakBezOdgovora, ""} {
		unos := vdUnos("obilazak područja")
		unos.Zadaci = map[string]UnosZadatka{
			ustava.ID:  {Status: models.ZadatakObavljen, Obavljeno: "ustava pregledana"},
			propust.ID: {Status: status, Obavljeno: "nije stiglo"},
		}
		_, err := o.vs.Spremi(ctx, u, dan, unos, false)
		vdGreska(t, err, "nepoznato stanje zadatka „očistiti propust”")
	}
	if b := o.vdListIzBaze(t, u, dan); b.Opis != "" || vdNaListu(b, ustava.ID).Status != models.ZadatakOtvoren {
		t.Errorf("odbijeno stanje promijenilo je list: %+v", b)
	}

	unos := vdUnos("obilazak područja")
	unos.Zadaci = map[string]UnosZadatka{
		ustava.ID:      {Status: models.ZadatakObavljen, Obavljeno: " ustava pregledana "},
		nasip.ID:       {Status: models.ZadatakOdbacen, Obavljeno: "nasip pod vodom"},
		propust.ID:     {Status: models.ZadatakOtvoren, Obavljeno: "nije stiglo"},
		"nema-zadatka": {Status: models.ZadatakObavljen, Obavljeno: "ne postoji"},
		kasniji.ID:     {Status: models.ZadatakObavljen, Obavljeno: "unaprijed"},
	}
	l, err = o.vs.Spremi(ctx, u, dan, unos, false)
	if err != nil {
		t.Fatal(err)
	}
	if z := vdNaListu(l, ustava.ID); z.Status != models.ZadatakObavljen || z.Obavljeno != "ustava pregledana" {
		t.Errorf("obavljen: %+v", z)
	}
	if z := vdNaListu(l, nasip.ID); z.Status != models.ZadatakOdbacen || z.Obavljeno != "nasip pod vodom" {
		t.Errorf("odbačen: %+v", z)
	}
	// neobavljen zadatak ostaje otvoren, s upisanim razlogom
	if z := vdNaListu(l, propust.ID); z.Status != models.ZadatakOtvoren || z.Obavljeno != "nije stiglo" {
		t.Errorf("otvoren zadatak: %+v", z)
	}
	// zadatak kojeg nema na listu ne dolazi s obrasca
	if len(l.Zadaci) != 3 || vdNaListu(l, kasniji.ID) != nil {
		t.Errorf("zadaci nakon upisa: %+v", l.Zadaci)
	}
	// nacrt ne zaključuje zadatke u evidenciji
	if z := o.vdZadatakIzBaze(t, ustava.ID); z.Status != models.ZadatakOtvoren || z.ListID != "" {
		t.Errorf("nacrt je zaključio zadatak: %+v", z)
	}
	// ponovno spremanje bez obrasca zadataka čuva označeno stanje
	l, err = o.vs.Spremi(ctx, u, dan, vdUnos("obilazak područja"), false)
	if err != nil {
		t.Fatal(err)
	}
	if z := vdNaListu(l, ustava.ID); z == nil || z.Status != models.ZadatakObavljen {
		t.Errorf("stanje zadatka izgubljeno: %+v", l.Zadaci)
	}

	l, err = o.vs.Spremi(ctx, u, dan, unos, true)
	if err != nil {
		t.Fatal(err)
	}
	z := o.vdZadatakIzBaze(t, ustava.ID)
	if z.Status != models.ZadatakObavljen || z.Obavljeno != "ustava pregledana" || z.ListID != l.ID || z.ObavljenoAt == nil {
		t.Errorf("obavljen zadatak u evidenciji: %+v", z)
	}
	if z := o.vdZadatakIzBaze(t, nasip.ID); z.Status != models.ZadatakOdbacen || z.ListID != l.ID {
		t.Errorf("odbačen zadatak u evidenciji: %+v", z)
	}
	// otvoren zadatak ostaje otvoren i prenosi se na sljedeći list
	if z := o.vdZadatakIzBaze(t, propust.ID); z.Status != models.ZadatakOtvoren || z.ListID != "" || z.Obavljeno != "" {
		t.Errorf("otvoren zadatak u evidenciji: %+v", z)
	}
	sutra, err := o.vs.Pripremi(ctx, u, dan.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if len(sutra.Zadaci) != 1 || sutra.Zadaci[0].ID != propust.ID || sutra.Zadaci[0].Obavljeno != "" {
		t.Errorf("sljedeći list: %+v", sutra.Zadaci)
	}
	prekosutra, _ := o.vs.Pripremi(ctx, u, dan.AddDate(0, 0, 2))
	if len(prekosutra.Zadaci) != 2 || vdNaListu(prekosutra, kasniji.ID) == nil {
		t.Errorf("planirani zadatak na svom danu: %+v", prekosutra.Zadaci)
	}
}

// Predaja ne prolazi dok neobavljeni zadatak nema obrazloženje.
func TestPredajaTraziObrazlozenjeNeobavljenogZadatka(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	dan := vdDan(time.March, 10)
	o.naDan(dan)
	z := o.vdZadatak(t, u, "pregledati ustavu", dan)

	_, err := o.vs.Spremi(ctx, u, dan, vdUnos("obilazak"), true)
	vdGreska(t, err, "zadatak „pregledati ustavu” nije obavljen: prije predaje obrazloži zašto")
	unos := vdUnos("obilazak")
	unos.Zadaci = map[string]UnosZadatka{z.ID: {Status: models.ZadatakOtvoren, Obavljeno: " \t "}}
	_, err = o.vs.Spremi(ctx, u, dan, unos, true)
	vdGreska(t, err, "nije obavljen")
	if l := o.vdListIzBaze(t, u, dan); l == nil || l.Predan() || l.Opis != "obilazak" {
		t.Fatalf("odbijena predaja nije spremila nacrt: %+v", l)
	}
	if z := o.vdZadatakIzBaze(t, z.ID); !z.Otvoren() || z.ListID != "" {
		t.Errorf("odbijena predaja zaključila je zadatak: %+v", z)
	}
	unos.Zadaci[z.ID] = UnosZadatka{Status: models.ZadatakOtvoren, Obavljeno: "nije bilo vremena"}
	l, err := o.vs.Spremi(ctx, u, dan, unos, true)
	if err != nil {
		t.Fatal(err)
	}
	if nl := vdNaListu(l, z.ID); nl.Status != models.ZadatakOtvoren || nl.Obavljeno != "nije bilo vremena" {
		t.Errorf("obrazloženje na listu: %+v", nl)
	}
	if z := o.vdZadatakIzBaze(t, z.ID); !z.Otvoren() || z.ListID != "" {
		t.Errorf("neobavljen zadatak zaključen: %+v", z)
	}
}

// Isti otvoren zadatak može stajati na nacrtima više dana. Evidenciju
// zaključuje prvi predani list; kad se kasnije preda drugi, na njega se
// upisuje stanje iz evidencije s napomenom kojim je listom zaključen, a
// poruka predaje to javlja. List i evidencija tako se ne razilaze.
func TestZadatakZakljucenNaDvaLista(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	prvi, drugi := vdDan(time.March, 10), vdDan(time.March, 11)
	z := o.vdZadatak(t, u, "pregledati ustavu", prvi)

	// nacrt prvog dana: obavljen
	o.naDan(prvi)
	unos := vdUnos("obilazak")
	unos.Zadaci = map[string]UnosZadatka{z.ID: {Status: models.ZadatakObavljen, Obavljeno: "pregledana"}}
	if _, err := o.vs.Spremi(ctx, u, prvi, unos, false); err != nil {
		t.Fatal(err)
	}
	// drugi dan isti zadatak stoji otvoren (evidencija ga još drži otvorenim)
	// i predajom se odbacuje
	o.naDan(drugi)
	unos.Zadaci = map[string]UnosZadatka{z.ID: {Status: models.ZadatakOdbacen, Obavljeno: "ustava srušena"}}
	l2, napomena, err := o.vs.SpremiSPorukom(ctx, u, drugi, unos, true)
	if err != nil {
		t.Fatal(err)
	}
	if napomena != "" {
		t.Errorf("napomena uz prvo zaključivanje: %q", napomena)
	}
	// predaja prvog lista: na njemu se bilježi stanje iz evidencije, a
	// evidencija ostaje kako ju je zaključio drugi list
	l1, napomena, err := o.vs.SpremiSPorukom(ctx, u, prvi, vdUnos("obilazak"), true)
	if err != nil {
		t.Fatal(err)
	}
	gdje := "listom br. 2 od " + drugi.Format("02.01.2006.")
	if want := "Zadatak „pregledati ustavu” već je zaključen " + gdje + "; na ovaj list upisano je stanje iz evidencije."; napomena != want {
		t.Errorf("napomena:\n%q\nočekivano\n%q", napomena, want)
	}
	for _, l := range []*models.VodocuvarskiList{l1, o.vdListIzBaze(t, u, prvi)} {
		if nl := vdNaListu(l, z.ID); nl == nil || nl.Status != models.ZadatakOdbacen || nl.Obavljeno != "ustava srušena (zaključeno "+gdje+")" {
			t.Errorf("zadatak na prvom listu: %+v", l.Zadaci)
		}
	}
	if ev := o.vdZadatakIzBaze(t, z.ID); ev.Status != models.ZadatakOdbacen || ev.ListID != l2.ID || ev.Obavljeno != "ustava srušena" {
		t.Errorf("evidencija: %+v", ev)
	}

	// zadatak zaključen u evidenciji bez lista (npr. prenesen iz ranije
	// evidencije) bilježi se tako
	treci := vdDan(time.March, 12)
	o.naDan(treci)
	propust := o.vdZadatak(t, u, "očistiti propust", treci)
	unos.Zadaci = map[string]UnosZadatka{propust.ID: {Status: models.ZadatakObavljen, Obavljeno: "očišćen"}}
	if _, err := o.vs.Spremi(ctx, u, treci, unos, false); err != nil {
		t.Fatal(err)
	}
	propust.Status, propust.Obavljeno = models.ZadatakBezOdgovora, ""
	if err := o.repo.SaveZadatak(ctx, propust); err != nil {
		t.Fatal(err)
	}
	l3, napomena, err := o.vs.SpremiSPorukom(ctx, u, treci, vdUnos("obilazak"), true)
	if err != nil {
		t.Fatal(err)
	}
	if nl := vdNaListu(l3, propust.ID); nl == nil || nl.Status != models.ZadatakBezOdgovora || nl.Obavljeno != "(zaključeno u evidenciji zadataka)" {
		t.Errorf("zadatak zaključen bez lista: %+v", l3.Zadaci)
	}
	if !strings.Contains(napomena, "„očistiti propust” već je zaključen u evidenciji zadataka") {
		t.Errorf("napomena: %q", napomena)
	}
}

// Dva lista s istim otvorenim zadatkom predaju se istodobno (dvije
// kartice): drugi list zaključi zadatak nakon što je predaja prvog već
// pročitala evidenciju, a prije njezina upisa. Evidencija ostaje kako ju je
// zaključio drugi list, a na prvi se, kao kod kasnije predaje, upisuje
// stanje iz evidencije s napomenom.
func TestIstodobnaPredajaListovaSIstimZadatkom(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	prvi, drugi := vdDan(time.March, 10), vdDan(time.March, 11)
	z := o.vdZadatak(t, u, "pregledati ustavu", prvi)

	o.naDan(prvi)
	unos := vdUnos("obilazak")
	unos.Zadaci = map[string]UnosZadatka{z.ID: {Status: models.ZadatakObavljen, Obavljeno: "pregledana"}}
	if _, err := o.vs.Spremi(ctx, u, prvi, unos, false); err != nil {
		t.Fatal(err)
	}
	o.naDan(drugi)
	drugiUnos := vdUnos("obilazak")
	drugiUnos.Zadaci = map[string]UnosZadatka{z.ID: {Status: models.ZadatakOdbacen, Obavljeno: "ustava srušena"}}
	var l2 *models.VodocuvarskiList
	pozvano := 0
	o.vs.prijeUpisaPredaje = func(ctx context.Context) {
		pozvano++
		if pozvano > 1 {
			return
		}
		var err error
		if l2, _, err = o.vs.SpremiSPorukom(ctx, u, drugi, drugiUnos, true); err != nil {
			t.Fatal(err)
		}
	}
	l1, napomena, err := o.vs.SpremiSPorukom(ctx, u, prvi, vdUnos("obilazak"), true)
	if err != nil {
		t.Fatal(err)
	}
	if l2 == nil {
		t.Fatal("drugi list nije predan")
	}
	gdje := "listom br. 2 od " + drugi.Format("02.01.2006.")
	if want := "Zadatak „pregledati ustavu” već je zaključen " + gdje + "; na ovaj list upisano je stanje iz evidencije."; napomena != want {
		t.Errorf("napomena:\n%q\nočekivano\n%q", napomena, want)
	}
	for _, l := range []*models.VodocuvarskiList{l1, o.vdListIzBaze(t, u, prvi)} {
		if nl := vdNaListu(l, z.ID); nl == nil || nl.Status != models.ZadatakOdbacen || nl.Obavljeno != "ustava srušena (zaključeno "+gdje+")" {
			t.Errorf("zadatak na prvom listu: %+v", l.Zadaci)
		}
		if !l.Predan() {
			t.Errorf("prvi list nije predan: %+v", l)
		}
	}
	if ev := o.vdZadatakIzBaze(t, z.ID); ev.Status != models.ZadatakOdbacen || ev.ListID != l2.ID || ev.Obavljeno != "ustava srušena" {
		t.Errorf("evidencija: %+v", ev)
	}
}

// Vodostaji koje je vodočuvar taj dan upisao stoje na nacrtu čim ga otvori
// ili spremi, i kad ih je očitao poslije otvaranja lista. Pri predaji ulaze
// na list, a predan list ih više ne mijenja.
func TestOcitanjaNaListuPriPredaji(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	dan := vdDan(time.March, 10)
	o.naDan(dan)
	upisi := func(kad time.Time, cm *int, korisnik string) {
		t.Helper()
		if err := o.readings.Create(ctx, &models.Reading{ID: uuid.New(), StationID: o.letva.ID.String(), MeasuredAt: kad.UTC(), LevelCm: cm,
			UserID: korisnik, Source: models.ReadingSourceManual}); err != nil {
			t.Fatal(err)
		}
	}
	cm := func(v int) *int { return &v }

	l, err := o.vs.Spremi(ctx, u, dan, vdUnos(""), false)
	if err != nil {
		t.Fatal(err)
	}
	if l.Ocitanja != "" {
		t.Errorf("očitanja bez upisa: %q", l.Ocitanja)
	}
	upisi(dan.Add(8*time.Hour+15*time.Minute), cm(250), u.ID.String())
	upisi(dan.Add(23*time.Hour+50*time.Minute), cm(-30), u.ID.String())
	upisi(dan.Add(12*time.Hour), nil, u.ID.String())                        // bez vodostaja
	upisi(dan.Add(9*time.Hour), cm(400), uuid.NewString())                  // tuđe
	upisi(dan.Add(-10*time.Minute), cm(100), u.ID.String())                 // prethodni dan
	upisi(dan.AddDate(0, 0, 1).Add(10*time.Minute), cm(110), u.ID.String()) // sljedeći dan

	want := "Primjerovo: +250 cm (08:15)\nPrimjerovo: -30 cm (23:50)"
	if l, err = o.vs.Pripremi(ctx, u, dan); err != nil || l.Ocitanja != want {
		t.Errorf("otvoren nacrt ne pokazuje nova očitanja: %q %v", l.Ocitanja, err)
	}
	if l, err = o.vs.Spremi(ctx, u, dan, vdUnos(""), false); err != nil || l.Ocitanja != want {
		t.Errorf("spremljen nacrt ne nosi nova očitanja: %q %v", l.Ocitanja, err)
	}
	if b := o.vdListIzBaze(t, u, dan); b.Ocitanja != want {
		t.Errorf("očitanja spremljenog nacrta: %q", b.Ocitanja)
	}
	l, err = o.vs.Spremi(ctx, u, dan, vdUnos("očitanje letve"), true)
	if err != nil {
		t.Fatal(err)
	}
	if l.Ocitanja != want {
		t.Errorf("očitanja na listu:\n%q\nočekivano\n%q", l.Ocitanja, want)
	}
	if b := o.vdListIzBaze(t, u, dan); b.Ocitanja != l.Ocitanja {
		t.Errorf("spremljena očitanja: %q", b.Ocitanja)
	}

	// očitanje upisano poslije predaje ne mijenja predan list
	upisi(dan.Add(23*time.Hour+55*time.Minute), cm(-35), u.ID.String())
	if p, err := o.vs.Pripremi(ctx, u, dan); err != nil || p.Ocitanja != want {
		t.Errorf("predan list je promijenio očitanja: %q %v", p.Ocitanja, err)
	}

	// ni list prenesen iz ranije evidencije: ostaje kakav je prenesen
	sutra := vdDan(time.March, 11)
	prenesen := &models.VodocuvarskiList{UserID: u.ID.String(), Ime: "Pero Perić", Sektor: "P", AreaID: 1, Datum: sutra,
		Opis: "obilazak iz stare evidencije", Ocitanja: "Primjerovo: +12 cm (07:00)", Rekonstrukcija: true, Izvor: "probni-zapis-1"}
	if err := o.repo.Save(ctx, prenesen); err != nil {
		t.Fatal(err)
	}
	upisi(sutra.Add(9*time.Hour), cm(15), u.ID.String())
	if p, err := o.vs.Pripremi(ctx, u, sutra); err != nil || p.Ocitanja != prenesen.Ocitanja {
		t.Errorf("prenesen list je promijenio očitanja: %q %v", p.Ocitanja, err)
	}
	if b := o.vdListIzBaze(t, u, sutra); b.Ocitanja != prenesen.Ocitanja {
		t.Errorf("spremljena očitanja prenesenog lista: %q", b.Ocitanja)
	}
}

// Kad se očitanja ne mogu pročitati, list se i dalje otvara i predaje.
// Nacrt i predan list zadrže popis koji je nacrt imao, a nov list ostane
// bez popisa.
func TestOcitanjaKadSeNeMoguProcitati(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	dan := vdDan(time.March, 10)
	o.naDan(dan)
	cm := 250
	if err := o.readings.Create(ctx, &models.Reading{ID: uuid.New(), StationID: o.letva.ID.String(), MeasuredAt: dan.Add(8 * time.Hour).UTC(),
		LevelCm: &cm, UserID: u.ID.String(), Source: models.ReadingSourceManual}); err != nil {
		t.Fatal(err)
	}
	const want = "Primjerovo: +250 cm (08:00)"
	l, err := o.vs.Spremi(ctx, u, dan, vdUnos(""), false)
	if err != nil || l.Ocitanja != want {
		t.Fatalf("nacrt prije kvara: %q %v", l.Ocitanja, err)
	}

	// tablica očitanja više se ne može čitati
	if _, err := o.baza.Exec(`ALTER TABLE readings RENAME TO readings_nedostupna`); err != nil {
		t.Fatal(err)
	}
	if l, err = o.vs.Pripremi(ctx, u, dan); err != nil || l.Ocitanja != want {
		t.Errorf("nacrt je izgubio zatečeni popis: %q %v", l.Ocitanja, err)
	}
	if l, err = o.vs.Spremi(ctx, u, dan, vdUnos("obilazak"), true); err != nil || l.Ocitanja != want {
		t.Errorf("predaja je izgubila zatečeni popis: %q %v", l.Ocitanja, err)
	}

	sutra := vdDan(time.March, 11)
	o.naDan(sutra)
	if l, err = o.vs.Pripremi(ctx, u, sutra); err != nil || l.Ocitanja != "" {
		t.Errorf("nov list bez očitanja: %q %v", l.Ocitanja, err)
	}
}

// Kad upis lista u bazu ne uspije, Spremi vraća grešku i list ne postoji.
func TestNeuspjeliUpisLista(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	dan := vdDan(time.March, 10)
	o.naDan(dan)
	if _, err := o.baza.Exec(`CREATE TRIGGER vd_bez_upisa BEFORE INSERT ON vodocuvarski_listovi BEGIN SELECT RAISE(ABORT, 'upis zabranjen'); END`); err != nil {
		t.Fatal(err)
	}
	_, err := o.vs.Spremi(ctx, u, dan, vdUnos("obilazak"), true)
	vdGreska(t, err, "upis zabranjen")
	// i odbijena predaja javlja da se nacrt nije mogao spremiti
	_, err = o.vs.Spremi(ctx, u, dan, vdUnos(""), true)
	vdGreska(t, err, "upis zabranjen")
	if l := o.vdListIzBaze(t, u, dan); l != nil {
		t.Errorf("list postoji: %+v", l)
	}
}

// Kad se otvoreni zadaci ne mogu pročitati, list se ne sprema samo s ranije
// upisanim zadacima: Spremi i Pripremi vraćaju grešku.
func TestGreskaCitanjaOtvorenihZadataka(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	dan := vdDan(time.March, 10)
	o.naDan(dan)
	o.vdZadatak(t, u, "pregledati ustavu", dan)
	if _, err := o.vs.Spremi(ctx, u, dan, vdUnos("nacrt"), false); err != nil {
		t.Fatal(err)
	}
	if _, err := o.baza.Exec(`ALTER TABLE vodocuvarski_zadaci RENAME TO vodocuvarski_zadaci_skriveni`); err != nil {
		t.Fatal(err)
	}
	_, err := o.vs.Spremi(ctx, u, dan, vdUnos("obilazak"), true)
	vdGreska(t, err, "vodocuvarski_zadaci")
	if l := o.vdListIzBaze(t, u, dan); l.Opis != "nacrt" || l.Predan() || len(l.Zadaci) != 1 {
		t.Errorf("list nakon greške: %+v", l)
	}
	_, err = o.vs.Pripremi(ctx, u, dan.AddDate(0, 0, 1))
	vdGreska(t, err, "vodocuvarski_zadaci")
}

// Predaja je jedna cjelina: list se označi predanim u istoj transakciji u
// kojoj se zadaci zaključe u evidenciji. Ako zaključivanje ne uspije, ni list
// nije predan (ni u knjizi verzija), pa se predaja smije ponoviti.
func TestPredajaBezZakljucenogZadatka(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	dan := vdDan(time.March, 10)
	o.naDan(dan)
	z := o.vdZadatak(t, u, "pregledati ustavu", dan)
	unos := vdUnos("obilazak")
	unos.Zadaci = map[string]UnosZadatka{z.ID: {Status: models.ZadatakObavljen, Obavljeno: "pregledana"}}
	nacrt, err := o.vs.Spremi(ctx, u, dan, unos, false)
	if err != nil {
		t.Fatal(err)
	}
	verzije := func() int {
		t.Helper()
		var n int
		if err := o.baza.QueryRow(`SELECT count(*) FROM record_versions WHERE entity_id = ?`, nacrt.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	prije := verzije()
	if _, err := o.baza.Exec(`CREATE TRIGGER vd_bez_zakljucivanja BEFORE UPDATE ON vodocuvarski_zadaci BEGIN SELECT RAISE(ABORT, 'zadatak zaključan'); END`); err != nil {
		t.Fatal(err)
	}
	unos.Opis = "obilazak i pregled ustave"
	_, err = o.vs.Spremi(ctx, u, dan, unos, true)
	vdGreska(t, err, "zadatak zaključan")

	l := o.vdListIzBaze(t, u, dan)
	if l == nil || l.Predan() || l.Opis != "obilazak" {
		t.Fatalf("list nakon neuspjele predaje: %+v", l)
	}
	if n := verzije(); n != prije {
		t.Errorf("neuspjela predaja upisala je %d verzija lista u knjigu", n-prije)
	}
	if ev := o.vdZadatakIzBaze(t, z.ID); !ev.Otvoren() || ev.ListID != "" {
		t.Errorf("evidencija: %+v", ev)
	}
	if _, err := o.baza.Exec(`DROP TRIGGER vd_bez_zakljucivanja`); err != nil {
		t.Fatal(err)
	}
	// ponovljena predaja prolazi i zaključuje zadatak
	l, err = o.vs.Spremi(ctx, u, dan, unos, true)
	if err != nil {
		t.Fatal(err)
	}
	if !l.Predan() || l.ID != nacrt.ID || l.Opis != "obilazak i pregled ustave" {
		t.Errorf("ponovljena predaja: %+v", l)
	}
	if ev := o.vdZadatakIzBaze(t, z.ID); ev.Status != models.ZadatakObavljen || ev.ListID != l.ID || ev.Obavljeno != "pregledana" {
		t.Errorf("evidencija nakon predaje: %+v", ev)
	}
	// zaključen zadatak ne prelazi na sljedeći list
	sutra, err := o.vs.Pripremi(ctx, u, dan.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if vdNaListu(sutra, z.ID) != nil {
		t.Errorf("zaključen zadatak na sljedećem listu: %+v", sutra.Zadaci)
	}
}

// vdZadnjaNedjelja je zadnja nedjelja u mjesecu tekuće godine: dan kad se
// sat pomiče (ožujak 23 sata, listopad 25 sati)
func vdZadnjaNedjelja(mjesec time.Month) time.Time {
	d := vdDan(mjesec+1, 1).AddDate(0, 0, -1)
	for d.Weekday() != time.Sunday {
		d = d.AddDate(0, 0, -1)
	}
	return d
}

// Dan lista je kalendarski dan u hrvatskom vremenu i kad se sat pomiče:
// u listopadu ima 25 sati, u ožujku 23. Vodostaj i zadatak s kraja dana
// pripadaju tom danu, a ponoćni sljedećem.
func TestDanListaKadSeSatPomice(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	upisi := func(kad time.Time, cm int) {
		t.Helper()
		if err := o.readings.Create(ctx, &models.Reading{ID: uuid.New(), StationID: o.letva.ID.String(), MeasuredAt: kad.UTC(), LevelCm: &cm,
			UserID: u.ID.String(), Source: models.ReadingSourceManual}); err != nil {
			t.Fatal(err)
		}
	}
	u2330 := func(dan time.Time) time.Time {
		return time.Date(dan.Year(), dan.Month(), dan.Day(), 23, 30, 0, 0, models.Zagreb)
	}

	listopad := vdZadnjaNedjelja(time.October)
	o.naDan(listopad)
	upisi(u2330(listopad), 120)
	kasni := &models.Zadatak{UserID: u.ID.String(), Sektor: "P", AreaID: 1, Tekst: "pregled nasipa", ZadanoAt: u2330(listopad), Status: models.ZadatakOtvoren}
	if err := o.repo.SaveZadatak(ctx, kasni); err != nil {
		t.Fatal(err)
	}
	l, err := o.vs.Spremi(ctx, u, listopad, vdUnos("obilazak"), false)
	if err != nil {
		t.Fatal(err)
	}
	if vdNaListu(l, kasni.ID) == nil {
		t.Errorf("zadatak zadan u 23:30 nije na listu od %s", listopad.Format("02.01."))
	}
	unos := vdUnos("obilazak")
	unos.Zadaci = map[string]UnosZadatka{kasni.ID: {Status: models.ZadatakOtvoren, Obavljeno: "zadan na kraju dana"}}
	if l, err = o.vs.Spremi(ctx, u, listopad, unos, true); err != nil {
		t.Fatal(err)
	}
	if want := "Primjerovo: +120 cm (23:30)"; l.Ocitanja != want {
		t.Errorf("očitanja %s: %q, očekivano %q", listopad.Format("02.01."), l.Ocitanja, want)
	}

	ozujak := vdZadnjaNedjelja(time.March)
	o.naDan(ozujak)
	upisi(time.Date(ozujak.Year(), ozujak.Month(), ozujak.Day()+1, 0, 30, 0, 0, models.Zagreb), 140)
	if l, err = o.vs.Spremi(ctx, u, ozujak, vdUnos("obilazak"), true); err != nil {
		t.Fatal(err)
	}
	if l.Ocitanja != "" {
		t.Errorf("očitanje iz 00:30 sljedećeg dana na listu od %s: %q", ozujak.Format("02.01."), l.Ocitanja)
	}
}
