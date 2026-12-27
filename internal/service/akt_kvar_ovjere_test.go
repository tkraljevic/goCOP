package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Nacrt akta sastavljen prije nego što je operater mjerni uređaj označio kao
// pokvaren: ovjera ne smije proći bez pitanja, a vodostaj može zamijeniti
// samo osoba koja je nacrt sastavila. Letva, osobe i brojevi su izmišljeni.

// oznakeProbe su ručne oznake kvara koje se u testu mijenjaju.
type oznakeProbe struct {
	oznake []models.KvarUredjaja
	err    error
}

func (o *oznakeProbe) zaLetvu(context.Context, string) ([]models.KvarUredjaja, error) {
	return o.oznake, o.err
}

func (o *oznakeProbe) stavi(od time.Time) {
	o.oznake = []models.KvarUredjaja{{Letva: "primjerovo", Od: od}}
}

// nacrtUredjaja je nacrt s vodostajem 420 cm koji je uređaj dao prije sat
// vremena, dok oznake kvara još nema.
func nacrtUredjaja(t *testing.T) (*okolinaAkta, *oznakeProbe, *models.Akt, time.Time) {
	t.Helper()
	o, oz := novaOkolinaAkta(t), &oznakeProbe{}
	o.akti.SetProvjeraKvara(service.NovaProvjeraKvara(lazanKvar{}, oz.zaLetvu, nil))
	kad := time.Now().Truncate(time.Minute).Add(-time.Hour)
	id := o.uredjaj(t, 420, kad, models.ReadingSourceAutomatic)
	a, err := o.akti.Pripremi(context.Background(), o.dezOvl, o.dezurni, o.zahtjev(id.String()))
	if err != nil {
		t.Fatal(err)
	}
	if err := o.akti.Spremi(context.Background(), o.dezOvl, a); err != nil {
		t.Fatal(err)
	}
	return o, oz, a, kad
}

const pitanjeKvara420 = "Vodostaj 420 cm u aktu dao je mjerni uređaj letve Primjerovo, a on je za to vrijeme označen kao pokvaren."

// Ovjera u goCOP-u i ovjera skenom: bez oznake prolaze kao i dosad, s
// oznakom traže potvrdu, a potvrda se bilježi uz akt.
func TestOvjeraNacrtaKadJeUredjajPoslijeOznacen(t *testing.T) {
	ctx := context.Background()
	putevi := map[string]func(o *okolinaAkta, id string, p service.PotvrdaOvjere) (*models.Akt, error){
		"u goCOP-u": func(o *okolinaAkta, id string, p service.PotvrdaOvjere) (*models.Akt, error) {
			a, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, id, p)
			return a, err
		},
		"skenom": func(o *okolinaAkta, id string, p service.PotvrdaOvjere) (*models.Akt, error) {
			a, _, err := o.akti.UcitajSkenirani(ctx, o.ovlasti, o.rukovod, id, []byte("%PDF-1.4 potpisani akt"), o.rukovod.ID.String(), p)
			return a, err
		},
	}
	for naziv, ovjeri := range putevi {
		t.Run(naziv, func(t *testing.T) {
			o, oz, a, kad := nacrtUredjaja(t)
			if p := o.akti.PitanjeKvaraZaOvjeru(ctx, a); p != "" {
				t.Fatalf("pitanje bez oznake kvara: %q", p)
			}
			oz.stavi(kad.Add(-10 * time.Minute))
			if p := o.akti.PitanjeKvaraZaOvjeru(ctx, a); p != pitanjeKvara420 {
				t.Fatalf("pitanje: %q", p)
			}
			var treba *service.TrebaPotvrduError
			if _, err := ovjeri(o, a.ID, potvrdaPrimatelja); !errors.As(err, &treba) || !strings.Contains(err.Error(), pitanjeKvara420) || !strings.Contains(err.Error(), "samo osoba koja je sastavila nacrt: "+o.dezurni.FullName+".") {
				t.Fatalf("ovjera bez potvrde: %v", err)
			}
			if x, err := o.akti.Get(ctx, a.ID); err != nil || x.Ovjeren() {
				t.Fatalf("akt je ovjeren bez potvrde: %+v %v", x, err)
			}
			ovjeren, err := ovjeri(o, a.ID, service.PotvrdaOvjere{Primatelji: true, Kvar: true})
			if err != nil || !ovjeren.Ovjeren() || !ovjeren.ImaPotvrdu(models.PotvrdaKvar) || *ovjeren.VodostajCm != 420 {
				t.Fatalf("ovjera uz potvrdu: %+v %v", ovjeren, err)
			}
			if p := o.akti.PitanjeKvaraZaOvjeru(ctx, ovjeren); p != "" {
				t.Errorf("pitanje uz ovjeren akt: %q", p)
			}
			x, err := o.akti.Get(ctx, a.ID)
			if err != nil || len(x.Potvrde) == 0 || x.Potvrde[0].Tekst != pitanjeKvara420+" Svejedno ovjereno." || x.Potvrde[0].Tko != o.rukovod.FullName {
				t.Errorf("zabilježena potvrda: %+v %v", x, err)
			}
		})
	}
	t.Run("bez oznake", func(t *testing.T) {
		o, _, a, _ := nacrtUredjaja(t)
		if ovjeren, err := putevi["u goCOP-u"](o, a.ID, potvrdaPrimatelja); err != nil || ovjeren.ImaPotvrdu(models.PotvrdaKvar) {
			t.Errorf("ovjera bez oznake kvara: %+v %v", ovjeren, err)
		}
	})
}

// Krivo očitanje uređaja može se poslije oznake kvara i obrisati. Nacrt s tim
// vodostajem ni tada ne prolazi ovjeru bez potvrde, a pitanje ne tvrdi da
// očitanje postoji. Kad isti vodostaj stoji kao ručno očitanje, pitanja nema.
func TestOvjeraNacrtaKadJeOcitanjeUredjajaObrisano(t *testing.T) {
	ctx := context.Background()
	o, oz, a, kad := nacrtUredjaja(t)
	oz.stavi(kad.Add(-10 * time.Minute))
	o.izvrsi(t, `DELETE FROM readings WHERE level_cm = 420`)
	p := o.akti.PitanjeKvaraZaOvjeru(ctx, a)
	if p != "Vodostaja 420 cm iz akta nema među očitanjima letve Primjerovo, a njezin je mjerni uređaj za to vrijeme označen kao pokvaren." {
		t.Errorf("pitanje: %q", p)
	}
	var treba *service.TrebaPotvrduError
	if _, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, a.ID, potvrdaPrimatelja); !errors.As(err, &treba) {
		t.Fatalf("ovjera bez potvrde: %v", err)
	}
	o.uredjaj(t, 420, kad, models.ReadingSourceManual)
	ovjeren, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, a.ID, potvrdaPrimatelja)
	if err != nil || ovjeren.ImaPotvrdu(models.PotvrdaKvar) {
		t.Errorf("ovjera uz ručno očitanje: %+v %v", ovjeren, err)
	}
}

// Pitanje se postavlja samo za vrijeme pod oznakom kvara: ne za vodostaj koji
// je u istom trenutku upisala osoba, ni za akt koji se na vodostaj ne poziva.
// Kad se oznake, očitanja ili letva ne daju pročitati, ovjera to kaže i pita.
func TestPitanjeKvaraSamoZaVodostajUredjaja(t *testing.T) {
	ctx := context.Background()
	o, oz, a, kad := nacrtUredjaja(t)
	oz.stavi(kad.Add(-10 * time.Minute))
	bezPitanja := func(naziv string, x models.Akt) {
		t.Helper()
		if p := o.akti.PitanjeKvaraZaOvjeru(ctx, &x); p != "" {
			t.Errorf("%s: %q", naziv, p)
		}
	}
	neZnaSe := func(naziv string, x models.Akt) {
		t.Helper()
		if p := o.akti.PitanjeKvaraZaOvjeru(ctx, &x); !strings.HasPrefix(p, "Ne može se provjeriti") {
			t.Errorf("%s: %q", naziv, p)
		}
	}
	x := *a
	x.Led = true
	bezPitanja("obrana od leda", x)
	x = *a
	x.VodostajCm = nil
	bezPitanja("akt po prognozi", x)
	x = *a
	x.VodostajKad = time.Time{}
	bezPitanja("vodostaj bez vremena", x)
	x = *a
	x.VodostajKad = kad.Add(-2 * time.Hour)
	bezPitanja("vodostaj prije oznake, bez očitanja", x)
	o.uredjaj(t, 420, x.VodostajKad, models.ReadingSourceAutomatic)
	bezPitanja("očitanje uređaja prije oznake", x)
	x = *a
	x.StationID = uuid.NewString()
	neZnaSe("letve nema u registru", x)
	x.StationID = "nije oznaka"
	neZnaSe("letva nije ispravno upisana", x)

	oz.err = errors.New("baza je zauzeta")
	neZnaSe("oznake se ne daju pročitati", *a)
	if _, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, a.ID, potvrdaPrimatelja); err == nil || !strings.Contains(err.Error(), "Ne može se provjeriti") {
		t.Errorf("ovjera kad se oznake ne daju pročitati: %v", err)
	}
	oz.err = nil

	x = *a
	drugi := 335
	x.VodostajCm = &drugi
	if p := o.akti.PitanjeKvaraZaOvjeru(ctx, &x); !strings.HasPrefix(p, "Vodostaja 335 cm iz akta nema među očitanjima") {
		t.Errorf("upisan vodostaj bez ručnog očitanja: %q", p)
	}
	o.uredjaj(t, drugi, kad, models.ReadingSourceManual)
	bezPitanja("dojavljen vodostaj iz istog trenutka kao uređaj", x)
	o.izvrsi(t, `UPDATE readings SET level_cm = 431, sirovo_cm = 420 WHERE level_cm = 420 AND measured_at = (SELECT MAX(measured_at) FROM readings WHERE level_cm = 420)`)
	if p := o.akti.PitanjeKvaraZaOvjeru(ctx, a); p != pitanjeKvara420 {
		t.Errorf("vodostaj uređaja koji je poslije ispravljen: %q", p)
	}

	o.uredjaj(t, 420, kad, models.ReadingSourceManual)
	bezPitanja("isti vodostaj upisala je osoba", *a)

	o.izvrsi(t, `DROP TABLE readings`)
	neZnaSe("očitanja se ne daju pročitati", *a)
}

// Zamjena vodostaja: smije je samo osoba koja je nacrt sastavila, a ne i ona
// koja ga ovjerava. Mijenja se samo rečenica o vodostaju, i ovjera poslije
// nje ništa ne pita.
func TestZamjenaVodostajaUNacrtu(t *testing.T) {
	ctx := context.Background()
	o, oz, a, kad := nacrtUredjaja(t)
	uzOcitanje := func(id uuid.UUID) service.ZahtjevAkta { return service.ZahtjevAkta{OcitanjeID: id.String()} }
	izbor, err := o.akti.IzborZaZamjenu(ctx, a)
	if err != nil || len(izbor) != 3 {
		t.Fatalf("izbor prije oznake: %+v %v", izbor, err)
	}
	kvarno, rucno := izbor[0].ID, izbor[1].ID
	if _, _, err := o.akti.ZamijeniVodostaj(ctx, o.dezOvl, o.dezurni, a.ID, uzOcitanje(rucno)); err == nil || !strings.Contains(err.Error(), "nije s uređaja koji je označen kao pokvaren") {
		t.Errorf("zamjena bez oznake kvara: %v", err)
	}
	oz.stavi(kad.Add(-10 * time.Minute))
	if izbor, err = o.akti.IzborZaZamjenu(ctx, a); err != nil || len(izbor) != 2 || izbor[0].ID != rucno {
		t.Fatalf("izbor uz oznaku: %+v %v", izbor, err)
	}

	nitko, nitkoOvl := bezOvlasti()
	for naziv, x := range map[string]struct {
		u      *models.User
		perms  *models.UserPermissions
		id     string
		z      service.ZahtjevAkta
		poruka string
	}{
		"tko ovjerava":     {o.rukovod, o.ovlasti, a.ID, uzOcitanje(rucno), service.ErrUnauthorized.Error()},
		"akt kojeg nema":   {o.dezurni, o.dezOvl, uuid.NewString(), uzOcitanje(rucno), "akt ne postoji"},
		"bez prava":        {nitko, nitkoOvl, a.ID, uzOcitanje(rucno), service.ErrUnauthorized.Error()},
		"vodočuvar":        {o.vodocuv, o.vodOvl, a.ID, uzOcitanje(rucno), service.ErrUnauthorized.Error()},
		"bez izbora":       {o.dezurni, o.dezOvl, a.ID, service.ZahtjevAkta{}, "odaberi očitanje ili upiši vodostaj"},
		"očitanje u kvaru": {o.dezurni, o.dezOvl, a.ID, uzOcitanje(kvarno), "označen kao pokvaren"},
	} {
		if _, _, err := o.akti.ZamijeniVodostaj(ctx, x.perms, x.u, x.id, x.z); err == nil || !strings.Contains(err.Error(), x.poruka) {
			t.Errorf("%s: %v", naziv, err)
		}
	}
	if x, err := o.akti.Get(ctx, a.ID); err != nil || *x.VodostajCm != 420 || x.Uvod != a.Uvod {
		t.Fatalf("odbijena zamjena promijenila je nacrt: %+v %v", x, err)
	}

	// autor je prije toga dopunio uvod; dopuna ostaje
	uvod := strings.Replace(a.Uvod, ", donosim", ", po dojavi s terena, donosim", 1)
	if _, err := o.akti.UrediTekst(ctx, o.dezOvl, o.dezurni, a.ID, uvod, "", a.Zavrsno, ""); err != nil {
		t.Fatal(err)
	}
	b, rucniUvod, err := o.akti.ZamijeniVodostaj(ctx, o.dezOvl, o.dezurni, a.ID, uzOcitanje(rucno))
	if err != nil || rucniUvod || *b.VodostajCm != 320 || !b.VodostajKad.Equal(izbor[0].MeasuredAt) {
		t.Fatalf("zamjena očitanjem: %+v %v %v", b, rucniUvod, err)
	}
	b, err = o.akti.Get(ctx, a.ID)
	if err != nil || strings.Contains(b.Uvod, "420") || !strings.Contains(b.Uvod, "vodostaj od 320 cm") || !strings.Contains(b.Uvod, "po dojavi s terena, donosim") {
		t.Fatalf("uvod poslije zamjene: %q %v", b.Uvod, err)
	}
	if b.Zavrsno != a.Zavrsno || b.Stupanj != a.Stupanj || b.IzradioID != a.IzradioID || !b.Vrijedi.Equal(a.Vrijedi) {
		t.Errorf("zamjena je promijenila i drugo: %+v", b)
	}
	ovjeren, _, err := o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, a.ID, potvrdaPrimatelja)
	if err != nil || ovjeren.ImaPotvrdu(models.PotvrdaKvar) {
		t.Fatalf("ovjera poslije zamjene: %+v %v", ovjeren, err)
	}
	if _, _, err := o.akti.ZamijeniVodostaj(ctx, o.dezOvl, o.dezurni, a.ID, uzOcitanje(rucno)); err == nil || !strings.Contains(err.Error(), "ne mijenja se") {
		t.Errorf("zamjena u ovjerenom aktu: %v", err)
	}
}

// Akt vrijedi od danas, a vodostaj je od prekjučer: uz sat piše i datum. Nacrt
// koji je sastavila ranija inačica programa datuma nema, pa zamjena mora
// prepoznati i takvu rečenicu i ne dirati ono što je autor dopisao.
func TestZamjenaVodostajaUNacrtuBezDatuma(t *testing.T) {
	ctx := context.Background()
	o, oz := novaOkolinaAkta(t), &oznakeProbe{}
	o.akti.SetProvjeraKvara(service.NovaProvjeraKvara(lazanKvar{}, oz.zaLetvu, nil))
	kad := time.Now().Truncate(time.Minute).Add(-48 * time.Hour)
	id := o.uredjaj(t, 420, kad, models.ReadingSourceAutomatic)
	a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, o.zahtjev(id.String()))
	if err != nil {
		t.Fatal(err)
	}
	if datum := "420 cm dana " + kad.In(models.Zagreb).Format("2. 1. 2006. u 15:04") + " sati"; !strings.Contains(a.Uvod, datum) {
		t.Fatalf("uvod %q nema %q", a.Uvod, datum)
	}
	if err := o.akti.Spremi(ctx, o.dezOvl, a); err != nil {
		t.Fatal(err)
	}
	stari := strings.Replace(strings.Replace(a.Uvod, a.Osnova(), a.OsnovaBezDatuma(), 1), ", donosim", ", po dojavi s terena, donosim", 1)
	if _, err := o.akti.UrediTekst(ctx, o.dezOvl, o.dezurni, a.ID, stari, "", a.Zavrsno, ""); err != nil {
		t.Fatal(err)
	}
	oz.stavi(kad.Add(-10 * time.Minute))
	cm := 320
	b, rucniUvod, err := o.akti.ZamijeniVodostaj(ctx, o.dezOvl, o.dezurni, a.ID, service.ZahtjevAkta{RucniCm: &cm, RucnoKad: kad.Add(20 * time.Minute)})
	if err != nil || rucniUvod {
		t.Fatalf("zamjena u nacrtu bez datuma: rukom ispravljen %v, greška %v", rucniUvod, err)
	}
	if strings.Contains(b.Uvod, "420") || !strings.Contains(b.Uvod, "320 cm dana ") || !strings.Contains(b.Uvod, "po dojavi s terena, donosim") {
		t.Errorf("uvod poslije zamjene: %q", b.Uvod)
	}
}

// Rukom upisan vodostaj prolazi i kad drugih očitanja nema, a uvod koji je
// netko prije ispravio tako da se stari vodostaj ne prepoznaje slaže se
// iznova.
func TestZamjenaVodostajaRukomUpisanim(t *testing.T) {
	ctx := context.Background()
	o, oz, a, kad := nacrtUredjaja(t)
	oz.stavi(kad.Add(-10 * time.Minute))
	if _, err := o.akti.UrediTekst(ctx, o.dezOvl, o.dezurni, a.ID, "Na temelju dojave o 420 cm donosim", "", "Vlastita završna rečenica.", ""); err != nil {
		t.Fatal(err)
	}
	cm := 335
	b, rucniUvod, err := o.akti.ZamijeniVodostaj(ctx, o.dezOvl, o.dezurni, a.ID, service.ZahtjevAkta{RucniCm: &cm, RucnoKad: kad.Add(20 * time.Minute)})
	if err != nil || !rucniUvod || *b.VodostajCm != 335 {
		t.Fatalf("zamjena rukom: %+v %v %v", b, rucniUvod, err)
	}
	if strings.Contains(b.Uvod, "420") || !strings.Contains(b.Uvod, "vodostaj od 335 cm") || b.Zavrsno != "Vlastita završna rečenica." {
		t.Errorf("tekst poslije zamjene: %q %q", b.Uvod, b.Zavrsno)
	}
	// stranica nacrta upisani vodostaj odmah upiše i u Očitanja letve
	o.uredjaj(t, cm, kad.Add(20*time.Minute), models.ReadingSourceManual)
	if p := o.akti.PitanjeKvaraZaOvjeru(ctx, b); p != "" {
		t.Errorf("pitanje poslije zamjene: %q", p)
	}
	if _, _, err := o.akti.ZamijeniVodostaj(ctx, o.dezOvl, o.dezurni, a.ID, service.ZahtjevAkta{RucniCm: &cm, RucnoKad: kad}); err == nil {
		t.Error("vodostaj koji nije s uređaja u kvaru zamijenjen je")
	}
}

// Kad se nešto usput ne da pročitati ili upisati, zamjena to javi, a nacrt
// ostaje kakav je bio.
func TestZamjenaVodostajaKadBazaNeRadi(t *testing.T) {
	ctx := context.Background()
	cm := 335
	for naziv, upit := range map[string]string{
		"letva":   `UPDATE stations SET created_at = 'nije vrijeme'`,
		"nacrt":   `UPDATE akti SET izradeno_at = 'nije vrijeme'`,
		"upis":    `CREATE TRIGGER zabrana BEFORE UPDATE ON akti BEGIN SELECT RAISE(ABORT, 'zabranjeno'); END`,
		"špranca": `DROP TABLE akti_sprance`,
	} {
		t.Run(naziv, func(t *testing.T) {
			o, oz, a, kad := nacrtUredjaja(t)
			oz.stavi(kad.Add(-10 * time.Minute))
			if naziv == "špranca" {
				if _, err := o.akti.UrediTekst(ctx, o.dezOvl, o.dezurni, a.ID, "Vlastiti uvod", "", a.Zavrsno, ""); err != nil {
					t.Fatal(err)
				}
			}
			o.izvrsi(t, upit)
			if _, _, err := o.akti.ZamijeniVodostaj(ctx, o.dezOvl, o.dezurni, a.ID, service.ZahtjevAkta{RucniCm: &cm, RucnoKad: kad}); err == nil {
				t.Error("greška je prešućena")
			}
			if naziv == "letva" {
				if _, err := o.akti.IzborZaZamjenu(ctx, a); err == nil {
					t.Error("izbor bez letve")
				}
			}
		})
	}
}

// Poruka imenuje osobu koja je nacrt sastavila; stari nacrt bez imena ostaje
// čitljiv.
func TestTkoMijenjaVodostaj(t *testing.T) {
	for ime, ocekivano := range map[string]string{
		"Iva Ivić": "Vodostaj može zamijeniti samo osoba koja je sastavila nacrt: Iva Ivić.",
		"":         "Vodostaj može zamijeniti samo osoba koja je sastavila nacrt.",
	} {
		if s := service.TkoMijenjaVodostaj(&models.Akt{Izradio: ime}); s != ocekivano {
			t.Errorf("%q: %s", ime, s)
		}
	}
}
