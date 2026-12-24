package service

import (
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
)

// Obrazac koji se vraća nosi i odgovor na zadatak kojeg na listu više nema,
// ali ne i tuđi zadatak; radi i kad osoba više nema zaduženje vodočuvara.
// Osobe su izmišljene.
func TestListSUpisanimZadrzavaOdgovoreNaZadatke(t *testing.T) {
	dan := vdDan(time.March, 10)
	bezDuznosti := vdPperic()
	for ime, u := range map[string]*models.User{"vodočuvar": vdVodocuvar(), "bez zaduženja": bezDuznosti} {
		o := novaOkolinaVodocuvara(t)
		o.vs.sad = func() time.Time { return dan.Add(12 * time.Hour) }
		zadano := dan.Add(-24 * time.Hour)
		for _, z := range []*models.Zadatak{
			{ID: "zakljucen", UserID: u.ID.String(), Tekst: "Pokosi krunu nasipa", Zadao: "Ana Anić", Status: models.ZadatakObavljen},
			{ID: "tudji", UserID: "netko-drugi", Tekst: "Tuđi zadatak", Zadao: "Ana Anić", Status: models.ZadatakObavljen},
		} {
			z.Sektor, z.AreaID, z.ZadanoAt = "P", 1, zadano
			if err := o.vs.repo.SaveZadatak(t.Context(), z); err != nil {
				t.Fatal(err)
			}
		}
		unos := vdUnos("obilazak nasipa")
		unos.Od = "sedam"
		unos.Zadaci = map[string]UnosZadatka{"zakljucen": {Status: models.ZadatakOdbacen, Obavljeno: "kosilica u kvaru"}, "tudji": {Status: models.ZadatakObavljen, Obavljeno: "x"}, "nema ga": {}}
		l := o.vs.ListSUpisanim(t.Context(), u, dan, unos)
		if l.ID != "" || l.UserID != u.ID.String() || l.Ime != u.FullName || !istiDan(l.Datum, dan) || l.Od != "sedam" || l.Opis != "obilazak nasipa" {
			t.Errorf("%s: %+v", ime, l)
		}
		if len(l.Zadaci) != 1 || l.Zadaci[0].Tekst != "Pokosi krunu nasipa" || l.Zadaci[0].Status != models.ZadatakOdbacen || l.Zadaci[0].Obavljeno != "kosilica u kvaru" {
			t.Errorf("%s, zadaci: %+v", ime, l.Zadaci)
		}
		if uBazi, err := o.vs.repo.ZaDan(t.Context(), u.ID.String(), dan); err != nil || uBazi != nil {
			t.Errorf("%s: vraćanje obrasca spremilo je list: %+v %v", ime, uBazi, err)
		}
	}
}

// Kad je nacrt za taj dan već spremljen, vraćeni obrazac je taj list, a preko
// njega ono što je upisano. Zadatak kojeg na obrascu nije bilo ostaje kakav je
// spremljen, a novi otvoreni zadatak dođe na list. Nacrt u bazi se ne mijenja.
func TestListSUpisanimPrekoSpremljenogNacrta(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	u, dan := vdVodocuvar(), vdDan(time.March, 10)
	o.naDan(dan)
	rampa, propust := o.vdZadatak(t, u, "popraviti rampu", dan), o.vdZadatak(t, u, "očistiti propust", dan)
	prvi := vdUnos("obilazak nasipa")
	prvi.Zadaci = map[string]UnosZadatka{
		rampa.ID:   {Status: models.ZadatakOtvoren, Obavljeno: "čekam bravu"},
		propust.ID: {Status: models.ZadatakObavljen, Obavljeno: "propust čist"},
	}
	nacrt, err := o.vs.Spremi(t.Context(), u, dan, prvi, false)
	if err != nil {
		t.Fatal(err)
	}
	novi := o.vdZadatak(t, u, "obići ustavu", dan)

	unos := vdUnos("obilazak nasipa i ustave")
	unos.Zadaci = map[string]UnosZadatka{rampa.ID: {Status: models.ZadatakObavljen, Obavljeno: "brava zamijenjena"}}
	l := o.vs.ListSUpisanim(t.Context(), u, dan, unos)
	if l.ID != nacrt.ID || l.Broj != nacrt.Broj || l.Opis != "obilazak nasipa i ustave" || len(l.Zadaci) != 3 {
		t.Fatalf("vraćeni list: %+v", l)
	}
	for id, zelim := range map[string]UnosZadatka{
		rampa.ID:   {Status: models.ZadatakObavljen, Obavljeno: "brava zamijenjena"},
		propust.ID: {Status: models.ZadatakObavljen, Obavljeno: "propust čist"},
		novi.ID:    {Status: models.ZadatakOtvoren},
	} {
		if z := vdNaListu(l, id); z == nil || z.Status != zelim.Status || z.Obavljeno != zelim.Obavljeno {
			t.Errorf("zadatak na vraćenom listu: %+v, želim %+v", z, zelim)
		}
	}
	if b := o.vdListIzBaze(t, u, dan); b.Opis != "obilazak nasipa" || len(b.Zadaci) != 2 || vdNaListu(b, rampa.ID).Obavljeno != "čekam bravu" {
		t.Errorf("nacrt u bazi je promijenjen: %+v", b)
	}
}

// Predaja poslana dvaput je ponovljena samo kad su i odgovori na zadatke isti.
// Drugi odgovor, drugo stanje ili zadatak kojeg na predanom listu nema znače da
// je vodočuvar upisao nešto novo, pa ne smije dobiti poruku da je sve predano.
func TestPonovljenaPredajaGledaZadatke(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	u, dan := vdVodocuvar(), vdDan(time.March, 10)
	o.naDan(dan)
	rampa := o.vdZadatak(t, u, "popraviti rampu", dan)
	predaj := func(od string, zadaci map[string]UnosZadatka) error {
		unos := vdUnos("obilazak nasipa")
		unos.Od, unos.Zadaci = od, zadaci
		_, err := o.vs.Spremi(t.Context(), u, dan, unos, true)
		return err
	}
	odgovor := UnosZadatka{Status: models.ZadatakObavljen, Obavljeno: "brava zamijenjena"}
	if err := predaj("07:00", map[string]UnosZadatka{rampa.ID: odgovor}); err != nil {
		t.Fatal(err)
	}
	for ime, c := range map[string]struct {
		od         string
		zadaci     map[string]UnosZadatka
		ponovljena bool
	}{
		"isto":                    {"07:00", map[string]UnosZadatka{rampa.ID: odgovor}, true},
		"isto, uz razmake i 7:00": {"7:00", map[string]UnosZadatka{rampa.ID: {Status: models.ZadatakObavljen, Obavljeno: " brava zamijenjena\n"}}, true},
		"drugi odgovor":           {"07:00", map[string]UnosZadatka{rampa.ID: {Status: models.ZadatakObavljen, Obavljeno: "brava popravljena"}}, false},
		"drugo stanje":            {"07:00", map[string]UnosZadatka{rampa.ID: {Status: models.ZadatakOdbacen, Obavljeno: "brava zamijenjena"}}, false},
		"zadatak kojeg nema":      {"07:00", map[string]UnosZadatka{rampa.ID: odgovor, "nema ga": odgovor}, false},
		"neispravno vrijeme":      {"sedam", map[string]UnosZadatka{rampa.ID: odgovor}, false},
	} {
		err := predaj(c.od, c.zadaci)
		if ponovljena := (*PonovljenaPredaja)(nil); err == nil || errors.As(err, &ponovljena) != c.ponovljena {
			t.Errorf("%s: %v, ponovljena mora biti %v", ime, err, c.ponovljena)
		}
	}
}
