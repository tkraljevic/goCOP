package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Ograda starih listova u samom servisu: bivši vodočuvar čita i sprema samo
// svoje nepredane listove iz vremena zaduženja. Vodočuvar Pero Perić je
// izmišljen.
func TestStariListoviUServisu(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	ctx := t.Context()
	pero, _ := o.vdVodocuvarUBazi(t)
	n := time.Now().In(models.Zagreb)
	danas := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, models.Zagreb)
	list := func(pomak int) *models.VodocuvarskiList {
		t.Helper()
		d := danas.AddDate(0, 0, pomak)
		l := o.upisiListZaUpozorenje(t, pero, d, d.Add(8*time.Hour))
		return l
	}
	mjesecDana := danas.AddDate(0, 0, -30).UTC()
	if _, err := o.baza.Exec(`UPDATE record_versions SET created_at = ? WHERE entity = 'duties'; UPDATE duties SET created_at = ?`, mjesecDana, mjesecDana); err != nil {
		t.Fatal(err)
	}
	danasnji, sutrasnji := list(0), list(1)
	dan := func(pomak int) func() time.Time {
		return func() time.Time { return danas.AddDate(0, 0, pomak).Add(10 * time.Hour) }
	}
	o.vs.sad = dan(1)
	u := o.osobaIzBaze(t, pero)
	if l, err := o.vs.StariListovi(ctx, u); l != nil || err != nil {
		t.Errorf("tko zaduženje ima, vodi dnevnik i bez toga: %+v %v", l, err)
	}
	if _, err := o.baza.Exec(`UPDATE duties SET is_temporary = 1, expires_at = ? WHERE user_id = ?`, time.Now().Add(-2*time.Second).UTC(), pero.ID.String()); err != nil {
		t.Fatal(err)
	}
	u = o.osobaIzBaze(t, pero)
	perms := models.NewUserPermissions(*u)

	o.vs.sad = dan(0)
	if o.vs.SmijeStari(ctx, u, danasnji.ID) {
		t.Error("list se otvara prije nego mu dan prođe")
	}
	o.vs.sad = dan(2)
	if !o.vs.SmijeStari(ctx, u, danasnji.ID) || o.vs.SmijeStari(ctx, u, sutrasnji.ID) || o.vs.SmijeStari(ctx, u, "") {
		t.Error("otvara se samo list iz vremena zaduženja")
	}
	if l, err := o.vs.Get(ctx, perms, danasnji.ID); err != nil || l == nil {
		t.Errorf("stari list: %v", err)
	}
	if _, err := o.vs.Get(ctx, perms, sutrasnji.ID); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("list poslije prestanka: %v", err)
	}
	if _, err := o.vs.Get(ctx, nil, danasnji.ID); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("bez prijave: %v", err)
	}
	if err := o.vs.Obrisi(ctx, u, danasnji.ID); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("brisanje: %v", err)
	}
	if _, err := o.vs.Knjiga(ctx, perms, pero.ID.String(), danas.Year()); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("knjiga: %v", err)
	}
	if _, err := o.vs.Spremi(ctx, u, danas.AddDate(0, 0, 1), vdUnos("nov tekst"), false); !errors.Is(err, ErrSamoStariListovi) {
		t.Errorf("spremanje drugog lista: %v", err)
	}
	if l := o.vs.SpremljeniList(ctx, u, danas.AddDate(0, 0, 1)); l != nil {
		t.Errorf("tekst drugog lista je vidljiv: %+v", l)
	}
	if o.vs.VecPredanStari(ctx, u, danas, vdUnos("obilazak")) != nil {
		t.Error("nepredan list javljen kao predan")
	}

	zatvoreno := func(sto string, x *models.User) {
		t.Helper()
		if l, err := o.vs.StariListovi(ctx, x); len(l) != 0 || err != nil {
			t.Errorf("%s: otvoreno %d listova, %v", sto, len(l), err)
		}
	}
	iskljucen := *u
	iskljucen.IsActive = false
	zatvoreno("isključen račun", &iskljucen)
	zatvoreno("bez osobe", nil)
	o.vs.SetSakrivenDnevnik(func(_ context.Context, id string) bool { return id == u.ID.String() })
	zatvoreno("sakriven dnevnik", u)
	if _, err := o.vs.Spremi(ctx, u, danas, vdUnos("nov tekst"), true); !errors.Is(err, ErrNijeVodocuvar) {
		t.Errorf("predaja uz sakriven dnevnik: %v", err)
	}
	o.vs.SetSakrivenDnevnik(func(context.Context, string) bool { return false })
	predan, err := o.vs.Spremi(ctx, u, danas, vdUnos("obilazak nasipa"), true)
	if err != nil || !predan.Predan() {
		t.Fatalf("predaja: %v", err)
	}
	zatvoreno("poslije zadnje predaje", u)
	if l := o.vs.VecPredanStari(ctx, u, danas, vdUnos("obilazak nasipa")); l == nil || l.ID != danasnji.ID {
		t.Errorf("ponovljena predaja: %+v", l)
	}
	if _, err := o.vs.Spremi(ctx, u, danas, vdUnos("još nešto"), false); !errors.Is(err, ErrStariPredan) {
		t.Errorf("spremanje predanog lista: %v", err)
	}
	if o.vs.VodioDnevnik(nil) || !o.vs.VodioDnevnik(u) || o.vs.VodioDnevnik(&models.User{ID: uuid.New(), IsActive: true}) {
		t.Error("dnevnik je vodio samo tko je bio vodočuvar")
	}
	o.baza.Close()
	if err := o.vs.provjeriStari(ctx, u, danas); !errors.Is(err, errStariNecitljivi) {
		t.Errorf("nečitljiva knjiga: %v", err)
	}
	if _, err := o.vs.StariListovi(ctx, u); err == nil {
		t.Error("nečitljiva knjiga javljena kao prazna")
	}
	if !o.vs.VodioDnevnik(u) {
		t.Error("uz nečitljivu povijest zaduženja upozorenje bi izostalo")
	}
}
