package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Kad automatika u vrijeme akta ne pokazuje dobro, vodostaj i vrijeme
// upisuju se rukom i imaju prednost pred odabranim očitanjem. Tendencija je
// prema zadnjem očitanju letve prije upisanog vremena; bez ranijeg očitanja
// ne upisuje se sama (Odluke (23. 12. 2026.)). Bez vremena, s
// vremenom u budućnosti ili s nemogućim vodostajem nacrta nema. Brojevi su
// izmišljeni.
func TestAktSRukomUpisanimVodostajem(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	sad := time.Now().Truncate(time.Minute)
	// okolina ima očitanja 310 cm prije tri sata i 320 cm prije dva sata
	rucno := func(v int, kad time.Time) service.ZahtjevAkta {
		return service.ZahtjevAkta{StationID: o.letva.ID.String(), Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
			Vrijedi: sad.Add(-time.Hour), RucniCm: &v, RucnoKad: kad, OcitanjeID: uuid.NewString()}
	}

	a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, rucno(330, sad.Add(-90*time.Minute)))
	if err != nil {
		t.Fatal(err)
	}
	if a.VodostajCm == nil || *a.VodostajCm != 330 || !a.VodostajKad.Equal(sad.Add(-90*time.Minute)) || a.Tendencija != models.TendencijaPorast {
		t.Errorf("rukom upisan vodostaj: %v u %v, tendencija %s", a.VodostajCm, a.VodostajKad, a.Tendencija)
	}
	if a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, rucno(320, sad.Add(-90*time.Minute))); err != nil || a.Tendencija != models.TendencijaStagnacija {
		t.Errorf("isti vodostaj kao prije: %v %v", err, a)
	}
	if a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, rucno(250, sad.Add(-200*24*time.Hour))); err != nil || a.Tendencija != "" {
		t.Errorf("prije svih očitanja tendencija se ne upisuje sama (bira je onaj tko piše akt): %v %v", err, a)
	}

	for _, slucaj := range []struct {
		z      service.ZahtjevAkta
		poruka string
	}{
		{rucno(320, time.Time{}), "upiši i vrijeme"},
		{rucno(320, sad.Add(time.Hour)), "u budućnosti"},
		{rucno(5000, sad.Add(-time.Hour)), "nije moguć"},
	} {
		if _, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, slucaj.z); err == nil || !strings.Contains(err.Error(), slucaj.poruka) {
			t.Errorf("očekivana poruka %q, a dobio %v", slucaj.poruka, err)
		}
	}
}

// Na akumulaciji bez kote nule rukom upisan vodostaj je kota: akt je piše u
// metrima, tendencija se računa samo prema koti, a na običnoj letvi isti broj
// ne prolazi. Kad letva poslije dobije nulu, vodostaj akta i dalje se nađe
// među očitanjima.
func TestAktSKotomVode(t *testing.T) {
	o := novaOkolinaAkta(t)
	ctx := context.Background()
	sad := time.Now().Truncate(time.Minute)
	z := func(v int, prije time.Duration) service.ZahtjevAkta {
		return service.ZahtjevAkta{StationID: o.letva.ID.String(), Radnja: models.AktUspostava, Stupanj: models.PhasePrep,
			Vrijedi: sad.Add(-time.Hour), RucniCm: &v, RucnoKad: sad.Add(-prije), RucnaJedinica: models.JedinicaM}
	}
	if _, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, z(21638, time.Hour)); err == nil || !strings.Contains(err.Error(), "nije moguć") {
		t.Errorf("kota na običnoj letvi: %v", err)
	}
	if _, err := o.baza.Exec(`UPDATE stations SET akumulacija_retencija = 1, zero_datum = NULL WHERE id = ?`, o.letva.ID.String()); err != nil {
		t.Fatal(err)
	}
	a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, z(21638, 50*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if a.Tendencija != "" || !strings.Contains(a.Uvod, "na kojem je zabilježena kota vode 216,38 m n. J. m.") {
		t.Errorf("tendencija %q, uvod %q", a.Tendencija, a.Uvod)
	}
	if s := service.TekstObjave(a); !strings.Contains(s, o.letva.Name+" 216,38 m n. J. m.") {
		t.Errorf("objava: %s", s)
	}
	cm := 21638
	if err := repository.NewReadingRepository(o.baza, ledger.New(o.baza, "test")).Create(ctx, &models.Reading{ID: uuid.New(), StationID: o.letva.ID.String(), MeasuredAt: sad.Add(-50 * time.Minute), LevelCm: &cm,
		Jedinica: models.JedinicaM, Source: models.ReadingSourceManual}); err != nil {
		t.Fatal(err)
	}
	if a, err := o.akti.Pripremi(ctx, o.dezOvl, o.dezurni, z(21645, 20*time.Minute)); err != nil || a.Tendencija != models.TendencijaPorast {
		t.Errorf("prema ranijoj koti: %v %+v", err, a)
	}
}
