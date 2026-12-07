package service_test

import (
	"context"
	"testing"
	"time"

	"gocop/internal/models"
)

// Ovjera skenom koju baza ne primi ne ostavlja sken kao izvornik nacrta:
// sken postaje izvornik tek zajedno s ovjerom. Osobe su izmišljene.
func TestNeuspjelaOvjeraSkenomNeOstavljaIzvornik(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	sken := []byte("%PDF-1.4 potpisani akt")
	a := o.nacrtDezurnog(t, models.AktUspostava, time.Now().Add(-time.Hour).Truncate(time.Minute))
	ruk := o.rukovod.ID.String()
	izvornika := func() int {
		t.Helper()
		var n int
		if err := o.baza.QueryRow(`SELECT COUNT(*) FROM akti_izvornici WHERE akt_id = ?`, a.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	o.izvrsi(t, `CREATE TRIGGER zabrana BEFORE UPDATE OF status ON akti BEGIN SELECT RAISE(ABORT, 'zabranjeno'); END`)
	if _, _, err := o.akti.UcitajSkenirani(ctx, o.ovlasti, o.rukovod, a.ID, sken, ruk, potvrdaPrimatelja); err == nil {
		t.Fatal("ovjera skenom koju baza ne primi prošla je")
	}
	if x, err := o.akti.Get(ctx, a.ID); err != nil || x.Ovjeren() {
		t.Errorf("akt nakon neuspjele ovjere: %+v %v", x, err)
	}
	if n := izvornika(); n != 0 {
		t.Errorf("uz neovjeren nacrt ostao je izvornik (%d)", n)
	}

	o.izvrsi(t, `DROP TRIGGER zabrana`)
	if _, _, err := o.akti.UcitajSkenirani(ctx, o.ovlasti, o.rukovod, a.ID, sken, ruk, potvrdaPrimatelja); err != nil {
		t.Fatal(err)
	}
	if pdf, err := o.akti.Izvornik(ctx, a.ID); err != nil || string(pdf) != string(sken) {
		t.Errorf("izvornik nakon ovjere skenom: %q %v", pdf, err)
	}
}
