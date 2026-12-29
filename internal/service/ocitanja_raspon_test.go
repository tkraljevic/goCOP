package service

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Odluke (8. 10. 2026.), pitanje 21: letva s oznakom „kota u cm n. m.”
// (razina akumulacije HEP-a) prima vrijednost u rasponu kote, 5000…40 000 cm,
// a ne vodostaja, i to i pri ručnom upisu, izmjeni i lijepljenju. Ostale
// letve ostaju na −500…3000 cm.
func TestRucniUpisNaLetvuSKotom(t *testing.T) {
	o := novaOkolinaCitanja(t)
	ctx := context.Background()
	stations := repository.NewStationRepository(o.baza, ledger.New(o.baza, "test"))
	akumulacija := &models.Station{ID: uuid.New(), Code: "akumulacija-probna", Name: "Razina akumulacije Probna", KotaNM: true}
	if err := stations.CreateStation(ctx, akumulacija); err != nil {
		t.Fatal(err)
	}
	kad := time.Now().Add(-time.Hour)
	ocitanje := func(stanica *models.Station, cm int) *models.Reading {
		return &models.Reading{StationID: stanica.ID.String(), MeasuredAt: kad, LevelCm: cmP(cm)}
	}

	// sama provjera: raspon ovisi o oznaci letve
	for _, s := range []struct {
		cm     int
		kota   bool
		greska string
	}{
		{19089, true, ""}, {5000, true, ""}, {40000, true, ""},
		{4999, true, "kota 4999 cm n. m. je izvan raspona: program prima od 5000 do 40 000 cm n. m."},
		{40001, true, "kota 40001 cm n. m."},
		{300, true, "kota 300 cm n. m."},
		{19089, false, "vodostaj 19089 cm je izvan raspona: program prima od −500 do 3000 cm."},
		{300, false, ""},
	} {
		err := o.rs.validate(ocitanje(akumulacija, s.cm), LetveOcitanja{{KotaNM: s.kota}}, nil)
		if (s.greska == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), s.greska)) {
			t.Errorf("%d cm, kota %v: %v, očekivano %q", s.cm, s.kota, err, s.greska)
		}
	}

	// upis: kota akumulacije prolazi, vodostaj na njoj ne; na običnoj letvi obrnuto
	rd := ocitanje(akumulacija, 19089)
	if err := o.rs.Create(ctx, o.adminOvl, rd); err != nil {
		t.Fatalf("kota akumulacije: %v", err)
	}
	if err := o.rs.Create(ctx, o.adminOvl, ocitanje(akumulacija, 300)); err == nil || !strings.Contains(err.Error(), "kota 300 cm n. m.") {
		t.Errorf("vodostaj na letvi s kotom: %v", err)
	}
	if err := o.rs.Create(ctx, o.adminOvl, ocitanje(o.primjerovo, 19089)); err == nil || !strings.Contains(err.Error(), "vodostaj 19089 cm") {
		t.Errorf("kota na običnoj letvi: %v", err)
	}

	// izmjena drži raspon letve
	izmjena := *rd
	izmjena.LevelCm = cmP(300)
	if err := o.rs.Update(ctx, o.adminOvl, &izmjena); err == nil || !strings.Contains(err.Error(), "kota 300 cm n. m.") {
		t.Errorf("izmjena u vodostaj: %v", err)
	}
	izmjena.LevelCm = cmP(19095)
	if err := o.rs.Update(ctx, o.adminOvl, &izmjena); err != nil {
		t.Errorf("izmjena kote: %v", err)
	}

	// lijepljenje: cijeli niz prolazi ili pada, po rasponu letve
	if n, err := o.rs.UveziZalijepljena(ctx, o.adminOvl, akumulacija, []models.Reading{
		{ID: uuid.New(), StationID: akumulacija.ID.String(), MeasuredAt: kad.Add(-time.Hour), LevelCm: cmP(19080)},
	}); err != nil || n != 1 {
		t.Errorf("zalijepljena kota: %d, %v", n, err)
	}
	if _, err := o.rs.UveziZalijepljena(ctx, o.adminOvl, akumulacija, []models.Reading{
		{ID: uuid.New(), StationID: akumulacija.ID.String(), MeasuredAt: kad.Add(-2 * time.Hour), LevelCm: cmP(150)},
	}); err == nil || !strings.Contains(err.Error(), "kota 150 cm n. m.") {
		t.Errorf("zalijepljen vodostaj na letvi s kotom: %v", err)
	}
}

// Letva koje nema, obična letva i objekt vode vodostaj, pa kota na njima ne
// prolazi
func TestKotaLetveBezPostaje(t *testing.T) {
	o := novaOkolinaCitanja(t)
	ctx := context.Background()
	kota := func(rd models.Reading) *models.Reading {
		rd.LevelCm = cmP(21638)
		return &rd
	}
	for _, rd := range []*models.Reading{
		kota(models.Reading{}), kota(models.Reading{StationID: "nije-uuid"}), kota(models.Reading{StationID: uuid.NewString()}),
		kota(models.Reading{StationID: o.primjerovo.ID.String()}), kota(models.Reading{StructureID: o.csProbni.ID.String()}),
	} {
		if izvan := o.rs.LetveOcitanja(ctx, rd).IzvanRaspona(*rd, nil); len(izvan) != 1 {
			t.Errorf("letva %q, objekt %q: kota prolazi", rd.StationID, rd.StructureID)
		}
	}
	if _, err := o.rs.pravoNaNovo(ctx, o.adminOvl, &models.Reading{StructureID: o.csProbni.ID.String()}); err != nil {
		t.Errorf("objekt: %v", err)
	}
	if _, err := o.rs.pravoNaNovo(ctx, o.adminOvl, &models.Reading{StationID: "nije-uuid"}); err == nil {
		t.Error("neispravna postaja mora dati grešku")
	}
}

// Preko objekta kota prolazi samo na strani čija je letva prima; drugoj strani
// ostaje granica u cm.
func TestKotaPrekoObjektaPoStrani(t *testing.T) {
	akumulacija, obicna := &models.Station{Name: "Jezerce", AkumulacijaRetencija: true}, &models.Station{Name: "Brestik"}
	for _, c := range []struct {
		opis        string
		letve       LetveOcitanja
		gore, dolje int
		izvan       int
	}{
		{"kota gore", LetveOcitanja{akumulacija, obicna}, 21638, 120, 0},
		{"kota dolje", LetveOcitanja{obicna, akumulacija}, 120, 21638, 0},
		{"kota na krivoj strani", LetveOcitanja{akumulacija, obicna}, 120, 21638, 1},
		{"kota bez letve", LetveOcitanja{akumulacija, nil}, 21638, 21590, 1},
		{"previsok vodostaj na akumulaciji", LetveOcitanja{akumulacija, obicna}, 3001, 120, 1},
	} {
		rd := models.Reading{StructureID: uuid.NewString(), LevelCm: &c.gore, Level2Cm: &c.dolje}
		if izvan := c.letve.IzvanRaspona(rd, nil); len(izvan) != c.izvan {
			t.Errorf("%s: izvan raspona %v, a treba ih biti %d", c.opis, izvan, c.izvan)
		}
		if rd.LevelCm == nil || *rd.LevelCm != c.gore || rd.Level2Cm == nil || *rd.Level2Cm != c.dolje {
			t.Errorf("%s: provjera je promijenila očitanje", c.opis)
		}
	}
}

// Obrazac nudi jedinicu u kojoj je na letvi zadnji put upisan vodostaj. Kad se
// ne da pročitati, obrazac se otvara bez nje.
func TestZadnjaJedinicaKrozServis(t *testing.T) {
	o := novaOkolinaCitanja(t)
	ctx := context.Background()
	letva := o.primjerovo.ID.String()
	if j := o.rs.ZadnjaJedinica(ctx, letva); j != "" {
		t.Errorf("bez očitanja: %q", j)
	}
	if err := o.readings.Create(ctx, &models.Reading{StationID: letva, MeasuredAt: time.Now().Add(-time.Hour), LevelCm: cmP(120),
		Jedinica: models.JedinicaCm, Source: models.ReadingSourceManual}); err != nil {
		t.Fatal(err)
	}
	if j := o.rs.ZadnjaJedinica(ctx, letva); j != models.JedinicaCm {
		t.Errorf("poslije upisa u cm: %q", j)
	}
	o.baza.Close()
	if j := o.rs.ZadnjaJedinica(ctx, letva); j != "" {
		t.Errorf("zatvorena baza: %q", j)
	}
	kota := 21638
	rd := models.Reading{StationID: letva, LevelCm: &kota}
	if letve := o.rs.LetveOcitanja(ctx, &rd); letve[0] != nil || len(letve.IzvanRaspona(rd, nil)) != 1 {
		t.Errorf("letva koja se ne da pročitati ne propušta kotu: %+v", letve)
	}
}

// Stranica letve čita odbačene vrijednosti kroz servis
func TestSazetakOdbacenihKrozServis(t *testing.T) {
	o := novaOkolinaCitanja(t)
	ctx := context.Background()
	letva := "station:" + o.primjerovo.ID.String()
	if s, err := o.rs.SazetakOdbacenih(ctx, letva); err != nil || s != nil {
		t.Fatalf("bez odbačenih: %+v, %v", s, err)
	}
	if err := o.readings.ZabiljeziOdbacene(ctx, []models.OdbacenaVrijednost{
		{Letva: letva, Kad: time.Now().Add(-time.Hour), Polje: models.PoljeVodostaj, Opis: "−1102 cm", Izvor: "hdv.voda.hr"},
	}); err != nil {
		t.Fatal(err)
	}
	if s, err := o.rs.SazetakOdbacenih(ctx, letva); err != nil || s == nil || s.Broj != 1 {
		t.Errorf("sažetak: %+v, %v", s, err)
	}
}

// Upisana kota provjerava se kao vodostaj na letvi, i na drugoj letvi
// objekta, a upisani broj ostaje uz očitanje.
func TestProvjeraUpisaneKote(t *testing.T) {
	o := novaOkolinaCitanja(t)
	nula := 210.0
	jezero := &models.Station{AkumulacijaRetencija: true, ZeroDatum: &nula, ZeroDatumSystem: models.ZeroDatumSystemOld}
	letve := LetveOcitanja{jezero, jezero}
	rd := &models.Reading{StructureID: uuid.NewString(), MeasuredAt: time.Now().Add(-time.Hour),
		LevelCm: cmP(21638), Jedinica: models.JedinicaM, Level2Cm: cmP(21150), Jedinica2: models.JedinicaM}
	if err := o.rs.validate(rd, letve, nil); err != nil {
		t.Fatal(err)
	}
	if *rd.LevelCm != 638 || *rd.KotaCm != 21638 || *rd.Level2Cm != 150 || *rd.Kota2Cm != 21150 {
		t.Errorf("na letvama %d i %d, a treba 638 i 150", *rd.LevelCm, *rd.Level2Cm)
	}
	rd.Level2Cm, rd.Kota2Cm = cmP(3500), nil
	if err := o.rs.validate(rd, letve, nil); err == nil || !strings.Contains(err.Error(), "3500 cm") {
		t.Errorf("nemoguć drugi vodostaj: %v", err)
	}
}

// Uz ispravak se nepromijenjen vodostaj ne odbija ni kad ga letva više ne
// prima, na obje strane objekta, a promijenjen se provjerava kao i dosad.
func TestRasponNepromijenjenogVodostaja(t *testing.T) {
	letve := LetveOcitanja{{}, {}}
	staro := &models.Reading{StructureID: uuid.NewString(), LevelCm: cmP(21638), Level2Cm: cmP(21150)}
	for _, c := range []struct {
		opis        string
		prvi, drugi *int
		izvan       []string
	}{
		{"isti", cmP(21638), cmP(21150), nil},
		{"promijenjen prvi", cmP(21640), cmP(21150), []string{models.PoljeVodostaj}},
		{"promijenjen drugi", cmP(21638), cmP(21160), []string{models.PoljeNizvodni}},
		{"zamijenjeni", cmP(21150), cmP(21638), []string{models.PoljeVodostaj, models.PoljeNizvodni}},
		{"obrisani", nil, nil, nil},
	} {
		var polja []string
		for _, o := range letve.IzvanRaspona(models.Reading{StructureID: staro.StructureID, LevelCm: c.prvi, Level2Cm: c.drugi}, staro) {
			polja = append(polja, o.Polje)
		}
		if !slices.Equal(polja, c.izvan) {
			t.Errorf("%s: izvan raspona %v, a treba %v", c.opis, polja, c.izvan)
		}
	}
	bezVodostaja := &models.Reading{StructureID: staro.StructureID}
	if izvan := letve.IzvanRaspona(*staro, bezVodostaja); len(izvan) != 2 {
		t.Errorf("vodostaj dopisan u ispravku mora se provjeriti: %v", izvan)
	}
}
