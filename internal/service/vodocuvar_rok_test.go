package service

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Listovi iz prosinca smiju se predati do 15. siječnja iduće godine,
// uključujući taj dan; novi list za prošlu godinu ne otvara se, a prijava s
// terena napisana u staroj godini objavljuje se do istog roka (Odluke
// (23. 12. 2026.)). Osobe su izmišljene: vodočuvar Pero Perić,
// rukovoditeljica Ana Anić.

// Trenuci oko Nove godine i oko roka, po hrvatskom vremenu
var (
	rokPredPonoc   = time.Date(2026, time.December, 31, 23, 59, 0, 0, models.Zagreb)
	rokNovaGodina  = time.Date(2027, time.January, 1, 0, 1, 0, 0, models.Zagreb)
	rokZadnjiDan   = time.Date(2027, time.January, 15, 23, 59, 0, 0, models.Zagreb)
	rokProsao      = time.Date(2027, time.January, 16, 0, 1, 0, 0, models.Zagreb)
	silvestrovo26  = danKnjige2026(time.December, 31)
	petiSijecnja27 = time.Date(2027, time.January, 5, 0, 0, 0, 0, models.Zagreb)
)

func (o *okolinaVodocuvara) uTrenutku(t time.Time) { o.vs.sad = func() time.Time { return t } }

// kanaliZapisa su kanali svih verzija zapisa u knjizi, svaki jednom
func (o *okolinaVodocuvara) kanaliZapisa(t *testing.T, entitet, id string) []string {
	t.Helper()
	redovi, err := o.baza.Query(`SELECT DISTINCT channel FROM record_versions WHERE entity = ? AND entity_id = ? ORDER BY channel`, entitet, id)
	if err != nil {
		t.Fatal(err)
	}
	defer redovi.Close()
	var out []string
	for redovi.Next() {
		var k string
		if err := redovi.Scan(&k); err != nil {
			t.Fatal(err)
		}
		out = append(out, k)
	}
	return out
}

func TestRokKnjige(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	for _, c := range []struct {
		sad                    time.Time
		zakljucena, uPredaji   bool
		godine                 []int
		pretproslaJeZakljucena bool
	}{
		{rokPredPonoc, false, false, []int{2026}, true},
		{rokNovaGodina, false, true, []int{2026, 2027}, true},
		{rokZadnjiDan, false, true, []int{2026, 2027}, true},
		{rokZadnjiDan.UTC(), false, true, []int{2026, 2027}, true},
		{rokProsao.Add(-time.Minute), true, false, []int{2027}, true}, // točno 00:00
		{rokProsao, true, false, []int{2027}, true},
		{rokProsao.UTC(), true, false, []int{2027}, true},
	} {
		o.uTrenutku(c.sad)
		if got := o.vs.Arhivirana(2026); got != c.zakljucena {
			t.Errorf("%s: knjiga 2026. zaključena %v", c.sad, got)
		}
		if got := o.vs.ProslaUPredaji(2026); got != c.uPredaji {
			t.Errorf("%s: listovi iz 2026. još se predaju kao prošlogodišnji %v", c.sad, got)
		}
		if got := o.vs.godineZaPredaju(); !slices.Equal(got, c.godine) {
			t.Errorf("%s: godine za predaju %v, želim %v", c.sad, got, c.godine)
		}
		if got := o.vs.Arhivirana(2025); got != c.pretproslaJeZakljucena {
			t.Errorf("%s: knjiga 2025. zaključena %v", c.sad, got)
		}
	}
	if got := RokKnjigeTekst(2026); got != "15. siječnja 2027." {
		t.Errorf("rok knjige 2026.: %s", got)
	}
}

// List spremljen 31. prosinca, i raniji nepredani listovi iste godine,
// spremaju se i predaju do kraja 15. siječnja. Broj i kanal ostaju u staroj
// godini. Od 16. siječnja nepredan list se ne mijenja.
func TestListIzProsincaPredajeSeDoRoka(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	studeni, bezBroja, zaboravljen := danKnjige2026(time.November, 20), danKnjige2026(time.December, 29), danKnjige2026(time.December, 30)
	for _, d := range []time.Time{studeni, zaboravljen} {
		o.naDan(d)
		if _, err := o.vs.Spremi(ctx, u, d, vdUnos("nacrt"), false); err != nil {
			t.Fatal(err)
		}
	}
	// nacrt otvoren unaprijed, koji na svoj dan nitko nije spremio, nema broj
	o.upisiListZaUpozorenje(t, u, bezBroja, danKnjige2026(time.December, 10))
	o.uTrenutku(rokPredPonoc)
	if l, err := o.vs.Spremi(ctx, u, silvestrovo26, vdUnos("nacrt"), false); err != nil || l.Broj != 4 {
		t.Fatalf("list 31. prosinca u 23:59: %+v %v", l, err)
	}

	o.uTrenutku(rokNovaGodina)
	if _, err := o.vs.Spremi(ctx, u, silvestrovo26, vdUnos("dopunjen poslije ponoći"), false); err != nil {
		t.Fatalf("dopuna 1. siječnja u 00:01: %v", err)
	}
	if _, err := o.vs.Spremi(ctx, u, silvestrovo26, vdUnos("obilazak nasipa"), true); err != nil {
		t.Fatalf("predaja 1. siječnja u 00:01: %v", err)
	}
	// prvi list nove godine ima broj 1, a stara knjiga ide svojim brojevima
	if l, err := o.vs.Spremi(ctx, u, rokNovaGodina, vdUnos("prvi list"), false); err != nil || l.Broj != 1 {
		t.Fatalf("list 1. siječnja: %+v %v", l, err)
	}

	o.uTrenutku(rokZadnjiDan)
	for _, d := range []time.Time{studeni, bezBroja} {
		if _, err := o.vs.Spremi(ctx, u, d, vdUnos("obilazak nasipa"), true); err != nil {
			t.Errorf("predaja lista od %s 15. siječnja u 23:59: %v", d.Format("2. 1."), err)
		}
	}
	for dan, broj := range map[time.Time]int{studeni: 1, bezBroja: 3, silvestrovo26: 4} {
		l := o.vdListIzBaze(t, u, dan)
		if !l.Predan() || l.Broj != broj || l.Opis != "obilazak nasipa" {
			t.Errorf("list od %s: predan %v, broj %d (želim %d), opis %q", dan.Format("2. 1."), l.Predan(), l.Broj, broj, l.Opis)
		}
		if k := o.kanaliZapisa(t, repository.EntityVodocuvarski, l.ID); !slices.Equal(k, []string{"vodocuvarski/1/2026"}) {
			t.Errorf("list od %s u kanalima %v", dan.Format("2. 1."), k)
		}
	}

	o.uTrenutku(rokProsao)
	for _, predaj := range []bool{false, true} {
		_, err := o.vs.Spremi(ctx, u, zaboravljen, vdUnos("prekasno"), predaj)
		vdGreska(t, err, "list nije spremljen: knjiga za 2026. zaključena je nakon 15. siječnja 2027. i u nju se više ne upisuje")
	}
	if l := o.vdListIzBaze(t, u, zaboravljen); l.Predan() || l.Opis != "nacrt" {
		t.Errorf("list poslije roka promijenjen: %+v", l)
	}
}

// Obrazac otvoren 31. prosinca, a prvi put spremljen u siječnju, list je
// otvoren u staroj godini: do roka se sprema i predaje, s brojem i kanalom
// stare godine. Otvoren tek 1. siječnja za 31. prosinca novi je list i ne
// sprema se.
func TestObrazacOtvorenNaStaruGodinu(t *testing.T) {
	ctx := context.Background()
	prijePonoci := time.Date(2026, time.December, 31, 23, 50, 0, 0, models.Zagreb)
	poslijePonoci := time.Date(2027, time.January, 1, 0, 5, 0, 0, models.Zagreb)
	rano := time.Date(2027, time.January, 1, 0, 20, 0, 0, models.Zagreb)
	for _, c := range []struct {
		ime           string
		otvoren, sada time.Time
		predaj        bool
		greska        string // prazno kad se list sprema
	}{
		{"otvoren u 23:50, spremljen u 0:20", prijePonoci, rano, false, ""},
		{"otvoren u 23:50, predan u 0:20", prijePonoci, rano, true, ""},
		{"otvoren u 23:50, predan zadnji dan roka", prijePonoci, rokZadnjiDan, true, ""},
		{"otvoren u 23:50, spremljen 16. siječnja", prijePonoci, rokProsao, false, "list nije spremljen: knjiga za 2026. zaključena je nakon 15. siječnja 2027. i u nju se više ne upisuje"},
		{"otvoren 1. siječnja u 0:05", poslijePonoci, rano, false, "za 31.12.2026. nema dnevnog lista, a list za dan koji je prošao više se ne otvara"},
	} {
		t.Run(c.ime, func(t *testing.T) {
			o := novaOkolinaVodocuvara(t)
			u := vdVodocuvar()
			// po jedan list u staroj i novoj knjizi: brojevi idu svaki svojom
			for _, dan := range []time.Time{danKnjige2026(time.December, 30), rokNovaGodina} {
				o.uTrenutku(dan)
				if l, err := o.vs.Spremi(ctx, u, dan, vdUnos("obilazak nasipa"), false); err != nil || l.Broj != 1 {
					t.Fatalf("list od %s: %+v %v", dan.Format("2. 1."), l, err)
				}
			}
			o.uTrenutku(c.sada)
			unos := vdUnos("obilazak nasipa do ponoći")
			unos.Otvoreno = c.otvoren
			l, err := o.vs.Spremi(ctx, u, silvestrovo26, unos, c.predaj)
			if c.greska != "" {
				vdGreska(t, err, c.greska)
				if l := o.vdListIzBaze(t, u, silvestrovo26); l != nil {
					t.Errorf("odbijen list je zapisan: %+v", l)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !c.predaj { // list sada postoji, pa se predaje i bez oznake otvaranja
				if l.Predan() || l.Broj != 2 {
					t.Errorf("spremljen list: broj %d, predan %v", l.Broj, l.Predan())
				}
				if _, err := o.vs.Spremi(ctx, u, silvestrovo26, vdUnos("obilazak nasipa do ponoći"), true); err != nil {
					t.Fatalf("predaja: %v", err)
				}
			}
			l = o.vdListIzBaze(t, u, silvestrovo26)
			if l == nil || !istiDan(l.Datum, silvestrovo26) || !l.Predan() || l.Broj != 2 || l.Opis != "obilazak nasipa do ponoći" {
				t.Fatalf("list za 31. prosinca: %+v", l)
			}
			if k := o.kanaliZapisa(t, repository.EntityVodocuvarski, l.ID); !slices.Equal(k, []string{"vodocuvarski/1/2026"}) {
				t.Errorf("list u kanalima %v", k)
			}
		})
	}
}

// Novi list za prošlu godinu ne otvara se ni dok rok traje: ni vodočuvar, ni
// upis rukovoditeljice, ni akt.
func TestNoviListZaProsluGodinuSeNeOtvara(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	pero := o.vdVodocuvarSDuznosti(t)
	ana, perms := vdOsoba("Ana Anić", models.RoleAreaLeader, 1)
	akt := &models.Akt{Sektor: "P", AreaID: 1, Broj: 1, Godina: 2026, Vrijedi: silvestrovo26.Add(20 * time.Hour), OvjerioID: ana.ID.String(), Ovjerio: "Ana Anić"}
	for _, sad := range []time.Time{rokNovaGodina, rokZadnjiDan, rokProsao} {
		o.uTrenutku(sad)
		if _, err := o.vs.Pripremi(ctx, pero, silvestrovo26); !errors.Is(err, ErrProsliDan) {
			t.Errorf("%s: otvaranje lista: %v", sad, err)
		}
		if _, err := o.vs.Spremi(ctx, pero, silvestrovo26, vdUnos("obilazak nasipa"), false); !errors.Is(err, ErrProsliDan) {
			t.Errorf("%s: spremanje novog lista: %v", sad, err)
		}
		if _, err := o.vs.Upisi(ctx, perms, ana, pero.ID.String(), silvestrovo26, "nalaz obilaska"); err == nil {
			t.Errorf("%s: upis rukovoditeljice otvorio je list", sad)
		}
	}
	if n := o.verzijeListova(t); n != 0 {
		t.Fatalf("odbijeni upisi zapisali su listove: %d verzija", n)
	}

	o.uTrenutku(rokNovaGodina)
	if upozorenja := o.vs.UpisiIzAkta(ctx, akt, silvestrovo26, "redovna obrana"); len(upozorenja) != 0 {
		t.Fatalf("akt od 31. prosinca: %v", upozorenja)
	}
	if l := o.vdListIzBaze(t, pero, silvestrovo26); l != nil {
		t.Errorf("akt je otvorio list za prošlu godinu: %+v", l)
	}
	if l := o.vdListIzBaze(t, pero, rokNovaGodina); l == nil || len(l.Upisi) != 1 || !strings.Contains(l.Upisi[0].Tekst, "Akt vrijedi od 31.12.2026. u 20:00; za taj dan nema dnevnog lista") {
		t.Errorf("akt od 31. prosinca na današnjem listu: %+v", l)
	}
}

// Bilješka rukovoditeljice i ovjeren akt do roka idu na list iz prosinca koji
// postoji, i kad je predan; od 16. siječnja ne. Ovjera i parafa predanog
// lista rok nemaju.
func TestUpisiNaListIzProsinca(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	pero := o.vdVodocuvarSDuznosti(t)
	ana, perms := vdOsoba("Ana Anić", models.RoleAreaLeader, 1)
	akt := &models.Akt{Sektor: "P", AreaID: 1, Broj: 1, Godina: 2026, Vrijedi: silvestrovo26.Add(20 * time.Hour), OvjerioID: ana.ID.String(), Ovjerio: "Ana Anić"}
	list := o.upisiListZaUpozorenje(t, pero, silvestrovo26, silvestrovo26.Add(8*time.Hour), predanList)

	o.uTrenutku(rokZadnjiDan)
	if _, err := o.vs.UpisiNaList(ctx, perms, ana, pero.ID.String(), silvestrovo26, list.ID, "nalaz obilaska"); err != nil {
		t.Errorf("bilješka 15. siječnja: %v", err)
	}
	if upozorenja := o.vs.UpisiIzAkta(ctx, akt, silvestrovo26, "redovna obrana"); len(upozorenja) != 0 {
		t.Errorf("akt 15. siječnja: %v", upozorenja)
	}
	if l := o.vdListIzBaze(t, pero, silvestrovo26); len(l.Upisi) != 2 || l.Broj != 1 || !l.Predan() {
		t.Fatalf("list iz prosinca nakon upisa: %+v", l)
	}

	o.uTrenutku(rokProsao)
	_, err := o.vs.UpisiNaList(ctx, perms, ana, pero.ID.String(), silvestrovo26, list.ID, "prekasno")
	vdGreska(t, err, "bilješka nije upisana: knjiga za 2026. zaključena je nakon 15. siječnja 2027. i u nju se više ne upisuje")
	if upozorenja := o.vs.UpisiIzAkta(ctx, akt, silvestrovo26, "redovna obrana"); len(upozorenja) != 1 ||
		!strings.HasPrefix(upozorenja[0], "Pero Perić: akt nije upisan na dnevni list: knjiga za 2026. zaključena je nakon 15. siječnja 2027.") {
		t.Errorf("akt 16. siječnja: %v", upozorenja)
	}
	if l := o.vdListIzBaze(t, pero, silvestrovo26); len(l.Upisi) != 2 {
		t.Errorf("upis u zaključenu knjigu: %+v", l.Upisi)
	}
	if l, err := o.vs.Parafiraj(ctx, perms, ana, list.ID); err != nil || len(l.Parafe) != 1 {
		t.Errorf("parafa poslije roka: %v", err)
	}
	if l, err := o.vs.Ovjeri(ctx, perms, ana, list.ID, false); err != nil || !l.Potvrden() {
		t.Errorf("ovjera poslije roka: %v", err)
	}
}

// Upozorenje na nepredane listove do roka gleda i prošlu godinu, za osobu i
// za sektor
func TestNepredaniIzProsleGodine(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	pero := vdVodocuvar()
	ujutro := func(dan time.Time) time.Time { return dan.Add(8 * time.Hour) }
	studeni := o.upisiListZaUpozorenje(t, pero, danKnjige2026(time.November, 20), ujutro(danKnjige2026(time.November, 20)))
	prosinac := o.upisiListZaUpozorenje(t, pero, silvestrovo26, ujutro(silvestrovo26))
	sijecanj := o.upisiListZaUpozorenje(t, pero, petiSijecnja27, ujutro(petiSijecnja27))
	admin := &models.UserPermissions{IsGlobalAdmin: true, User: models.User{ID: uuid.New(), IsGlobalAdmin: true}}
	for _, c := range []struct {
		sad     time.Time
		listovi []string
	}{
		{rokPredPonoc, []string{studeni.ID}},
		{rokNovaGodina, []string{studeni.ID, prosinac.ID}},
		{rokZadnjiDan, []string{studeni.ID, prosinac.ID, sijecanj.ID}},
		{rokProsao, []string{sijecanj.ID}},
	} {
		o.uTrenutku(c.sad)
		usporediOznake(t, c.sad.String(), o.idNepredanih(t, pero), c.listovi...)
		sektor, err := o.vs.NepredaniUSektoru(context.Background(), admin, "P")
		if err != nil {
			t.Fatal(err)
		}
		var oznake []string
		for _, l := range sektor {
			oznake = append(oznake, l.ID)
		}
		usporediOznake(t, "sektor, "+c.sad.String(), oznake, c.listovi...)
	}
}

// okolinaPrijava su prijave s terena uz dnevnik vodočuvara
type okolinaPrijava struct {
	*okolinaVodocuvara
	pero    *models.User
	prijave *PrijavaService
	repo    *repository.PrijavaRepository
}

func novaOkolinaPrijava(t *testing.T) *okolinaPrijava {
	t.Helper()
	o := novaOkolinaVodocuvara(t)
	pero := o.vdVodocuvarSDuznosti(t)
	repo := repository.NewPrijavaRepository(o.baza, ledger.New(o.baza, "test"))
	return &okolinaPrijava{okolinaVodocuvara: o, pero: pero, repo: repo, prijave: NewPrijavaService(repo, o.vs.users, o.vs, "cvor-probni")}
}

// nacrt sprema nacrt prijave o događaju dana dan, napisan u trenutku napisan
func (o *okolinaPrijava) nacrt(t *testing.T, dan, napisan time.Time) *models.PrijavaSTerena {
	t.Helper()
	p := &models.PrijavaSTerena{ID: uuid.Must(uuid.NewV7()).String(), UserID: o.pero.ID.String(), Ime: "Pero Perić", Sektor: "P", AreaID: 1,
		Vrsta: models.PrijavaObavijest, Naslov: "Oštećena rampa", Opis: "odrezana brava na rampi nasipa", Datum: dan, Status: models.PrijavaNacrt, CreatedAt: napisan}
	if err := o.repo.Save(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	return p
}

func (o *okolinaPrijava) objavi(id string) (*models.PrijavaSTerena, string, error) {
	return o.prijave.Objavi(context.Background(), o.pero, id, nil, func(*models.PrijavaSTerena) ([]byte, error) {
		return []byte("%PDF-1.4\n% probna prijava\n%%EOF\n"), nil
	})
}

// Prijava napisana 31. prosinca, na dan za koji vodočuvar nema lista,
// objavljuje se u siječnju: broj i kanal ostaju u staroj godini, list za
// 31. prosinca ne nastaje, a upis ide na današnji list, uz dan događaja.
func TestPrijavaIzProsincaBezLista(t *testing.T) {
	o := novaOkolinaPrijava(t)
	p := o.nacrt(t, silvestrovo26.Add(22*time.Hour), silvestrovo26.Add(22*time.Hour))
	o.uTrenutku(rokZadnjiDan)
	if got := o.prijave.ObjavaDo(p); got != "15. siječnja 2027." {
		t.Errorf("rok objave: %q", got)
	}
	objavljena, upozorenje, err := o.objavi(p.ID)
	if err != nil || upozorenje != "" {
		t.Fatalf("objava 15. siječnja u 23:59: %v %s", err, upozorenje)
	}
	if objavljena.Oznaka() != "P-T-1/2026" {
		t.Errorf("oznaka prijave: %s", objavljena.Oznaka())
	}
	if k := o.kanaliZapisa(t, repository.EntityPrijave, p.ID); !slices.Equal(k, []string{"prijave/1/2026"}) {
		t.Errorf("prijava u kanalima %v", k)
	}
	if l := o.vdListIzBaze(t, o.pero, silvestrovo26); l != nil {
		t.Errorf("objava je otvorila list za prošlu godinu: %+v", l)
	}
	l := o.vdListIzBaze(t, o.pero, rokZadnjiDan)
	if l == nil || objavljena.ListID != l.ID || l.Broj != 1 || len(l.Prijave) != 1 || l.Prijave[0].Naslov != "Oštećena rampa (događaj od 31.12.2026.)" {
		t.Fatalf("prijava na današnjem listu: %+v", l)
	}
	if got := o.prijave.ObjavaDo(objavljena); got != "" {
		t.Errorf("objavljena prijava ima rok objave: %q", got)
	}
}

// Prijava za dan u prosincu za koji list postoji ide na taj list
func TestPrijavaIzProsincaNaListDana(t *testing.T) {
	o := novaOkolinaPrijava(t)
	list := o.upisiListZaUpozorenje(t, o.pero, silvestrovo26, silvestrovo26.Add(8*time.Hour), predanList)
	p := o.nacrt(t, silvestrovo26, silvestrovo26.Add(22*time.Hour))
	o.uTrenutku(rokNovaGodina)
	if _, upozorenje, err := o.objavi(p.ID); err != nil || upozorenje != "" {
		t.Fatalf("objava 1. siječnja u 00:01: %v %s", err, upozorenje)
	}
	if l := o.vdListIzBaze(t, o.pero, silvestrovo26); l.ID != list.ID || len(l.Prijave) != 1 || l.Prijave[0].Naslov != "Oštećena rampa" {
		t.Errorf("list dana događaja: %+v", l)
	}
	if l := o.vdListIzBaze(t, o.pero, rokNovaGodina); l != nil {
		t.Errorf("prijava je otvorila i današnji list: %+v", l)
	}
}

// Dan lista prošao je od ponoći, po satu servisa
func TestDanProsaoPoSatuServisa(t *testing.T) {
	s := &VodocuvarService{}
	for sad, zelim := range map[time.Time]bool{
		silvestrovo26.Add(23*time.Hour + 59*time.Minute): false,
		silvestrovo26.AddDate(0, 0, 1):                   true,
	} {
		s.SetSat(func() time.Time { return sad })
		if got := s.DanProsao(silvestrovo26); got != zelim {
			t.Errorf("%s: dan prošao %v", sad, got)
		}
	}
}

// Poslije roka prijava iz prošle godine se ne objavljuje, a dok rok traje ne
// objavljuje se ona koja je napisana tek u siječnju. Nacrt ostaje.
func TestPrijavaIzProsleGodineSeNeObjavljuje(t *testing.T) {
	o := novaOkolinaPrijava(t)
	uProsincu := o.nacrt(t, silvestrovo26, silvestrovo26.Add(22*time.Hour))
	uSijecnju := o.nacrt(t, silvestrovo26, rokNovaGodina)
	for _, c := range []struct {
		sad   time.Time
		id    string
		rijec string
	}{
		{rokProsao, uProsincu.ID, "prijava nije objavljena: knjiga za 2026. zaključena je nakon 15. siječnja 2027. i u nju se više ne upisuje"},
		{rokZadnjiDan, uSijecnju.ID, "prijava nije objavljena: događaj je iz 2026., a prijava je napisana tek 2027. Do 15. siječnja objavljuju se samo prijave napisane u godini događaja"},
	} {
		o.uTrenutku(c.sad)
		_, _, err := o.objavi(c.id)
		vdGreska(t, err, c.rijec)
		p, err := o.repo.Get(context.Background(), c.id)
		if err != nil || p == nil || p.Objavljena() || p.Broj != 0 {
			t.Errorf("odbijena objava promijenila je nacrt: %+v %v", p, err)
		}
		if got := o.prijave.ObjavaDo(p); got != "" {
			t.Errorf("nacrt koji se ne može objaviti ima rok %q", got)
		}
		if got, zelim := o.prijave.RazlogBezObjave(p), strings.Replace(c.rijec, "prijava nije objavljena", "Prijava se ne može objaviti", 1)+"."; got != zelim {
			t.Errorf("razlog na stranici %q, a treba %q", got, zelim)
		}
	}
	if n := o.verzijeListova(t); n != 0 {
		t.Errorf("odbijena objava zapisala je listove: %d verzija", n)
	}
	// prijava iz tekuće godine nema roka
	o.uTrenutku(petiSijecnja27)
	tekuca := o.nacrt(t, petiSijecnja27, petiSijecnja27)
	if got := o.prijave.ObjavaDo(tekuca) + o.prijave.RazlogBezObjave(tekuca); got != "" {
		t.Errorf("prijava iz tekuće godine ima rok ili razlog %q", got)
	}
	// ni objavljena iz zaključene godine ne kaže zašto se ne može objaviti
	if got := o.prijave.RazlogBezObjave(&models.PrijavaSTerena{ObjavljenoAt: &petiSijecnja27, Datum: silvestrovo26.AddDate(-1, 0, 0)}); got != "" {
		t.Errorf("objavljena prijava ima razlog %q", got)
	}
}

// List iz prosinca predan u siječnju drugo računalo prima kao i svaki drugi:
// primanje ne pita je li knjiga zaključena, pa ga prima i računalo sa starijim
// programom, i kad je i njemu rok prošao.
func TestListIzProsincaNaDrugomRacunalu(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	u := vdVodocuvar()
	o.uTrenutku(rokPredPonoc)
	if _, err := o.vs.Spremi(ctx, u, silvestrovo26, vdUnos("nacrt"), false); err != nil {
		t.Fatal(err)
	}
	o.uTrenutku(rokZadnjiDan)
	predan, err := o.vs.Spremi(ctx, u, silvestrovo26, vdUnos("obilazak nasipa"), true)
	if err != nil {
		t.Fatal(err)
	}
	verzije, err := ledger.New(o.baza, "test").Since(ctx, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	verzije = slices.DeleteFunc(verzije, func(v ledger.Version) bool { return v.Entity != repository.EntityVodocuvarski })

	druga, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "drugo.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { druga.Close() })
	rec := ledger.New(druga, "drugo")
	if n, err := rec.Apply(ctx, verzije); err != nil || n != len(verzije) || n < 2 {
		t.Fatalf("primljeno %d od %d verzija: %v", n, len(verzije), err)
	}
	if err := repository.ApplyVersions(ctx, druga, rec, verzije); err != nil {
		t.Fatal(err)
	}
	l, err := repository.NewVodocuvarRepository(druga, rec).ZaDan(ctx, u.ID.String(), silvestrovo26)
	if err != nil || l == nil || l.ID != predan.ID || !l.Predan() || l.Broj != 1 || l.Opis != "obilazak nasipa" {
		t.Errorf("list na drugom računalu: %+v %v", l, err)
	}
}
