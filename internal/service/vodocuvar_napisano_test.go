package service

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
	_ "unsafe" // go:linkname

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Vodočuvarov upis nosi vrijeme (Odluke (8. 10. 2026.), pitanje 7): po
// njemu nacrt koji je na drugom čvoru nastao bez vodočuvarova teksta
// (rukovoditeljev „Upiši”, akt o obrani) ne prepisuje njegov tekst. Upis iz
// akta vrijeme prenosi kakvo jest. Osobe su izmišljene: vodočuvar Pero
// Perić, rukovoditeljica Ana Anić.
func TestVodocuvarovUpisNosiVrijeme(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := context.Background()
	upisan, users := o.vdVodocuvarUBazi(t)
	pero, err := users.GetUserByID(upisan.ID)
	if err != nil || pero == nil {
		t.Fatalf("vodočuvar iz baze: %v %v", pero, err)
	}
	dan := vdDan(time.March, 10)
	o.naDan(dan)

	prije := time.Now()
	l, err := o.vs.Spremi(ctx, pero, dan, vdUnos("obilazak nasipa"), false)
	if err != nil {
		t.Fatal(err)
	}
	if l.NapisanoAt == nil || l.NapisanoAt.Before(prije) {
		t.Fatalf("spremanje obrasca nije upisalo vrijeme vodočuvarova upisa: %v", l.NapisanoAt)
	}
	napisano := *l.NapisanoAt

	akt := &models.Akt{Sektor: "P", AreaID: 1, Broj: 4, Godina: dan.Year(), OvjerioID: "01900000-0000-7000-8000-0000000017a2", Ovjerio: "Ana Anić"}
	if upozorenja := o.vs.UpisiIzAkta(ctx, akt, dan, "redovna obrana"); len(upozorenja) != 0 {
		t.Fatalf("upis iz akta: %v", upozorenja)
	}
	iz := o.vdListIzBaze(t, pero, dan)
	if iz.NapisanoAt == nil || !iz.NapisanoAt.Equal(napisano) || iz.Opis != "obilazak nasipa" || len(iz.Upisi) != 1 {
		t.Errorf("upis iz akta promijenio je vodočuvarov upis: %+v", iz)
	}
}

// nacrtSaSatomNaprijed sprema nacrt kao da je sat tada bio naprijed: oznaka
// verzije i vrijeme upisa su toliko ispred
func nacrtSaSatomNaprijed(t *testing.T, o *okolinaVodocuvara, pero *models.User, dan time.Time, naprijed time.Duration) *models.VodocuvarskiList {
	t.Helper()
	l, err := o.vs.Spremi(context.Background(), pero, dan, vdUnos("prvi tekst"), false)
	if err != nil {
		t.Fatal(err)
	}
	kad := time.Now().Add(naprijed)
	u := uuid.Must(uuid.NewV7())
	for i := range 6 {
		u[i] = byte(uint64(kad.UnixMilli()) >> (40 - 8*i))
	}
	zapisano, err := kad.UTC().MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		upit string
		arg  []any
	}{
		{`UPDATE record_versions SET version_id = ?, payload = json_set(payload, '$.napisano_at', ?) WHERE entity_id = ?`, []any{u.String(), string(zapisano), l.ID}},
		{`UPDATE vodocuvarski_listovi SET napisano_at = ? WHERE id = ?`, []any{kad.UTC(), l.ID}},
	} {
		if r, err := o.baza.Exec(q.upit, q.arg...); err != nil {
			t.Fatal(err)
		} else if n, err := r.RowsAffected(); n != 1 || err != nil {
			t.Fatalf("pomaknuto %d redaka: %v", n, err)
		}
	}
	return l
}

// Nacrt ispravljen nakon što je sat vraćen ostaje ispravljen i kad se
// zapisi obnove iz knjige. Kad je sat bio više od dana naprijed, ispravak je
// na popisu ispravaka koji se ne vide.
func TestIspravakNacrtaNakonSataNaprijed(t *testing.T) {
	ctx := context.Background()
	rec := func(o *okolinaVodocuvara) *ledger.Recorder { return ledger.New(o.baza, "test") }
	for naprijed, naPopisu := range map[time.Duration]int{0: 0, 3 * time.Minute: 0, 2 * time.Hour: 0, 72 * time.Hour: 1} {
		o := novaOkolinaVodocuvara(t)
		pero := o.vdVodocuvarSDuznosti(t)
		dan := vdDan(time.March, 10)
		o.naDan(dan)
		nacrtSaSatomNaprijed(t, o, pero, dan, naprijed)
		unos := vdUnos("drugi tekst")
		unos.Zatekao = o.vdListIzBaze(t, pero, dan).NapisanoAt // obrazac je otvoren s prvim tekstom
		if _, err := o.vs.Spremi(ctx, pero, dan, unos, false); err != nil {
			t.Fatal(err)
		}
		if _, err := repository.ReplaySurface(ctx, o.baza, rec(o)); err != nil {
			t.Fatal(err)
		}
		zelim := "drugi tekst"
		if naPopisu == 1 {
			zelim = "prvi tekst"
		}
		if l := o.vdListIzBaze(t, pero, dan); l == nil || l.Opis != zelim {
			t.Errorf("%v naprijed: nakon obnove %+v, očekivano %q", naprijed, l, zelim)
		}
		if n, err := repository.NestaliIspravci(ctx, o.baza, rec(o)); err != nil || len(n) != naPopisu {
			t.Errorf("%v naprijed: na popisu %d, očekivano %d (%v)", naprijed, len(n), naPopisu, err)
		}
	}
}

// satOznaka je sat po kojem se slažu oznake verzija
//
//go:linkname satOznaka github.com/google/uuid.timeNow
var satOznaka func() time.Time

// Sat je bio tri dana naprijed i ispravljen je, a program nije ponovno
// pokrenut: ispravak nacrta svejedno ostaje i kad se zapisi obnove iz
// knjige. Vrijeme knjige u procesu ne ide unatrag, pa test radi u zasebnom.
func TestIspravakNacrtaBezPonovnogPokretanja(t *testing.T) {
	const zaseban = "GOCOP_TEST_SAT_NAPRIJED"
	if os.Getenv(zaseban) == "" {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), zaseban+"=1")
		if izlaz, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(izlaz), "--- PASS: "+t.Name()) {
			t.Fatalf("zaseban proces: %v\n%s", err, izlaz)
		}
		return
	}
	ctx := context.Background()
	o := novaOkolinaVodocuvara(t)
	pero := o.vdVodocuvarSDuznosti(t)
	dan := vdDan(time.March, 10)
	o.naDan(dan)
	satOznaka = func() time.Time { return time.Now().Add(72 * time.Hour) }
	nacrtSaSatomNaprijed(t, o, pero, dan, 72*time.Hour)
	satOznaka = time.Now
	if ispred := time.Until(ledger.Sada()); ispred < 71*time.Hour {
		t.Fatalf("knjiga je samo %v ispred sata", ispred)
	}
	if _, err := o.vs.Spremi(ctx, pero, dan, vdUnos("drugi tekst"), false); err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(o.baza, "test")
	if _, err := repository.ReplaySurface(ctx, o.baza, rec); err != nil {
		t.Fatal(err)
	}
	if l := o.vdListIzBaze(t, pero, dan); l == nil || l.Opis != "drugi tekst" {
		t.Errorf("nakon obnove %+v, očekivan ispravak", l)
	}
	if n, err := repository.NestaliIspravci(ctx, o.baza, rec); err != nil || len(n) != 0 {
		t.Errorf("na popisu %d ispravaka (%v), očekivan nijedan", len(n), err)
	}
}

// Ispravljen pa obrisan nacrt ostaje obrisan i nakon obnove iz knjige
func TestObrisanNacrtNakonSataNaprijed(t *testing.T) {
	ctx := context.Background()
	o := novaOkolinaVodocuvara(t)
	pero := o.vdVodocuvarSDuznosti(t)
	dan := vdDan(time.March, 10)
	o.naDan(dan)
	l := nacrtSaSatomNaprijed(t, o, pero, dan, 2*time.Hour)
	if _, err := o.vs.Spremi(ctx, pero, dan, vdUnos("drugi tekst"), false); err != nil {
		t.Fatal(err)
	}
	if err := o.repo.Delete(ctx, l.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.ReplaySurface(ctx, o.baza, ledger.New(o.baza, "test")); err != nil {
		t.Fatal(err)
	}
	if l := o.vdListIzBaze(t, pero, dan); l != nil {
		t.Errorf("obrisan nacrt se vratio: %+v", l)
	}
}
