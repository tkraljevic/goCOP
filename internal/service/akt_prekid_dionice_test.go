package service_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// aktZaDionice priprema, sprema i ovjerava akt pripremnog stanja samo za
// zadane dionice letve
func (o *okolinaAkta) aktZaDionice(t *testing.T, radnja string, vrijedi time.Time, prekida string, dionice ...string) *models.Akt {
	t.Helper()
	ctx := context.Background()
	a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, service.ZahtjevAkta{StationID: o.letva.ID.String(), Radnja: radnja,
		Stupanj: models.PhasePrep, Vrijedi: vrijedi, Dionice: dionice, PrekidaAktID: prekida})
	if err != nil {
		t.Fatalf("priprema %s %v: %v", radnja, dionice, err)
	}
	if err := o.akti.Spremi(ctx, o.dezOvl, a); err != nil {
		t.Fatal(err)
	}
	a, _, err = o.akti.Ovjeri(ctx, o.ovlasti, o.rukovod, a.ID, potvrdaPrimatelja)
	if err != nil {
		t.Fatalf("ovjera %s %v: %v", radnja, dionice, err)
	}
	return a
}

// naSnazi su oznake akata koje obrazac nudi za prekid; „Prekini” mora stajati
// uz iste akte
func (o *okolinaAkta) naSnazi(t *testing.T) []string {
	t.Helper()
	ctx := context.Background()
	za, err := o.akti.AktiZaPrekid(ctx, o.letva.ID.String(), "")
	if err != nil {
		t.Fatal(err)
	}
	ovjereni, err := repository.NewAktiRepository(o.baza, ledger.New(o.baza, "test")).ListAkti(ctx, repository.FiltarAkata{Status: models.AktOvjeren})
	if err != nil {
		t.Fatal(err)
	}
	gumb := o.akti.Prekidljivi(ctx, o.dezOvl, ovjereni)
	var out []string
	for _, a := range za {
		out = append(out, a.Oznaka())
		if !gumb[a.ID] {
			t.Errorf("%s se nudi u obrascu, a nema „Prekini”", a.Oznaka())
		}
	}
	if len(gumb) != len(za) {
		t.Errorf("„Prekini” ima %d akata, a obrazac nudi %d", len(gumb), len(za))
	}
	return out
}

// Dionice iste letve ušle su u obranu s dva akta: jedan prekid za obje
// stavlja izvan snage oba, i nijedan se više ne nudi kao akt na snazi
func TestPrekidDionicaIzDvaAkta(t *testing.T) {
	o := novaOkolinaAkta(t)
	sat := time.Now().Add(-6 * time.Hour).Truncate(time.Minute)
	u1 := o.aktZaDionice(t, models.AktUspostava, sat, "", "P.1.1")
	u2 := o.aktZaDionice(t, models.AktUspostava, sat.Add(time.Hour), "", "P.1.2")

	p := o.aktZaDionice(t, models.AktPrekid, sat.Add(2*time.Hour), "", "P.1.1", "P.1.2")
	if p.PrekidaAktID != u2.ID || !strings.HasPrefix(p.IzvanSnage, "Stavljaju se izvan snage ") ||
		!strings.Contains(p.IzvanSnage, u1.Oznaka()+" od ") || !strings.Contains(p.IzvanSnage, " i Obavijest o uspostavi pripremnog stanja obrane od poplava oznake "+u2.Oznaka()) ||
		strings.Contains(p.IzvanSnage, "za dionic") {
		t.Errorf("prekid dviju uspostava: %q %q", p.PrekidaAktID, p.IzvanSnage)
	}
	if got := o.naSnazi(t); len(got) != 0 {
		t.Errorf("akti kojima su sve dionice prekinute i dalje su na snazi: %v", got)
	}
}

// Prekid samo jedne dionice stavlja akt izvan snage samo za nju: akt za
// ostale vrijedi i dalje i nudi se za prekid, a stari akt druge obrane ne
func TestPrekidJedneDioniceAkta(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	sat := time.Now().Add(-9 * time.Hour).Truncate(time.Minute)
	stari := o.aktZaDionice(t, models.AktUspostava, sat, "", "P.1.1")
	o.aktZaDionice(t, models.AktUspostava, sat.Add(time.Hour), "", "P.1.2")
	o.aktZaDionice(t, models.AktPrekid, sat.Add(2*time.Hour), "", "P.1.1", "P.1.2")

	u := o.aktZaDionice(t, models.AktUspostava, sat.Add(3*time.Hour), "", "P.1.1", "P.1.2")
	p1 := o.aktZaDionice(t, models.AktPrekid, sat.Add(4*time.Hour), u.ID, "P.1.1")
	if p1.PrekidaAktID != u.ID || !strings.HasSuffix(p1.IzvanSnage, " sati za dionicu P.1.1.") {
		t.Errorf("djelomičan prekid: %q", p1.IzvanSnage)
	}
	if got := o.naSnazi(t); !reflect.DeepEqual(got, []string{u.Oznaka()}) {
		t.Errorf("na snazi nakon djelomičnog prekida: %v, želim %s", got, u.Oznaka())
	}
	if d, err := o.akti.DioniceZaPrekid(ctx, u.ID); err != nil || !reflect.DeepEqual(d, []string{"P.1.2"}) {
		t.Errorf("„Prekini” označava dionice %v (%v)", d, err)
	}

	// akt čija dionica nije među označenima ne može se odabrati
	for ime, z := range map[string]struct{ prekida, dionica string }{
		"dionica već prekinuta": {u.ID, "P.1.1"},
		"davno prekinut akt":    {stari.ID, "P.1.2"},
	} {
		if _, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, service.ZahtjevAkta{StationID: o.letva.ID.String(), Radnja: models.AktPrekid,
			Stupanj: models.PhasePrep, Vrijedi: sat.Add(5 * time.Hour), Dionice: []string{z.dionica}, PrekidaAktID: z.prekida}); err == nil || !strings.Contains(err.Error(), "odabrani akt") {
			t.Errorf("%s: %v", ime, err)
		}
	}

	p2 := o.aktZaDionice(t, models.AktPrekid, sat.Add(5*time.Hour), "", "P.1.2")
	if p2.PrekidaAktID != u.ID || !strings.Contains(p2.IzvanSnage, u.Oznaka()) || !strings.HasSuffix(p2.IzvanSnage, " sati za dionicu P.1.2.") || strings.Contains(p2.IzvanSnage, stari.Oznaka()) {
		t.Errorf("prekid ostatka: %q", p2.IzvanSnage)
	}
	if got := o.naSnazi(t); len(got) != 0 {
		t.Errorf("na snazi nakon prekida svih dionica: %v", got)
	}
}

// Obrazac nudi najviše 20 akata po letvi, najnovije
func TestAktiZaPrekidNajvise(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	repo := repository.NewAktiRepository(o.baza, ledger.New(o.baza, "test"))
	sat := time.Now().Add(-48 * time.Hour).Truncate(time.Minute)
	for i := 1; i <= 21; i++ {
		if err := repo.SaveAkt(ctx, &models.Akt{ID: fmt.Sprintf("u%d", i), Sektor: "P", AreaID: 1, Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
			Status: models.AktOvjeren, Broj: i, Godina: sat.Year(), StationID: o.letva.ID.String(), Vrijedi: sat.Add(time.Duration(i) * time.Hour),
			Dionice: []models.AktDionica{{Code: fmt.Sprintf("P.9.%d", i)}}}); err != nil {
			t.Fatal(err)
		}
	}
	za, err := o.akti.AktiZaPrekid(ctx, o.letva.ID.String(), models.PhasePrep)
	if err != nil || len(za) != 20 || za[0].ID != "u21" || za[19].ID != "u2" {
		t.Errorf("ponuđeno %d akata (%v)", len(za), err)
	}
	if za, err := o.akti.AktiZaPrekid(ctx, o.letva.ID.String(), models.PhaseRegular); err != nil || len(za) != 0 {
		t.Errorf("drugi stadij: %d akata (%v)", len(za), err)
	}
}

// Akt koji više ne traje nema dionica za prekid, a razlog kaže zašto
func TestZastoAktNeTraje(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	sat := time.Now().Add(-9 * time.Hour).Truncate(time.Minute)
	zasto := func(id string) string {
		t.Helper()
		dionice, err := o.akti.DioniceZaPrekid(ctx, id)
		if err == nil || len(dionice) != 0 {
			t.Fatalf("akt ne traje, a nudi se %v (%v)", dionice, err)
		}
		return err.Error()
	}
	u := o.aktZaDionice(t, models.AktUspostava, sat, "", "P.1.1", "P.1.2")
	p1 := o.aktZaDionice(t, models.AktPrekid, sat.Add(time.Hour), "", "P.1.1", "P.1.2")
	if z := zasto(u.ID); z != "akt "+u.Oznaka()+" već je prekinut aktom "+p1.Oznaka() {
		t.Error(z)
	}
	u2 := o.aktZaDionice(t, models.AktUspostava, sat.Add(2*time.Hour), "", "P.1.1", "P.1.2")
	p2 := o.aktZaDionice(t, models.AktPrekid, sat.Add(3*time.Hour), "", "P.1.1")
	p3 := o.aktZaDionice(t, models.AktPrekid, sat.Add(4*time.Hour), "", "P.1.2")
	if z := zasto(u2.ID); z != "akt "+u2.Oznaka()+" već je prekinut aktima "+p2.Oznaka()+" i "+p3.Oznaka() {
		t.Error(z)
	}
	if z := zasto(p3.ID); z != "akt "+p3.Oznaka()+" nije proglasio stadij koji se može prekinuti" {
		t.Error(z)
	}
	u3 := o.aktZaDionice(t, models.AktUspostava, sat.Add(5*time.Hour), "", "P.1.1")
	if _, _, err := o.akti.Storniraj(ctx, o.ovlasti, o.rukovod, u3.ID, "proglašeno prerano"); err != nil {
		t.Fatal(err)
	}
	if z := zasto(u3.ID); z != "akt "+u3.Oznaka()+" je poništen" {
		t.Error(z)
	}
	if z := zasto("nema-ga"); z != "odabrani akt nije među ovjerenim aktima" {
		t.Error(z)
	}
}
