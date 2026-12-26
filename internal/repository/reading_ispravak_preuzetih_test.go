package repository

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"gocop/internal/models"

	"github.com/google/uuid"
)

// Odluke (10. 12. 2026.): ispravak preuzetih očitanja kroz pomoćnika, uz
// trag sa starom vrijednošću i vraćanje. Letva i brojevi su izmišljeni.

// ocitanjeSProtokom upisuje preuzeto očitanje s vodostajem i protokom kao
// verziju u knjizi; razmjena ga stavi na površinu primatelja.
func ocitanjeSProtokom(t *testing.T, c *cvorZaRazmjenu, st *models.Station, kad time.Time, cm int, q float64) models.Reading {
	t.Helper()
	rd := models.Reading{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: kad.UTC(), LevelCm: &cm, FlowM3s: &q,
		FlowMethod: models.FlowMethodDrugo, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr", CreatedAt: kad.UTC(), UpdatedAt: kad.UTC()}
	if _, err := c.rec.Record(context.Background(), c.db, EntityReadings, rd.ID.String(), rd); err != nil {
		t.Fatal(err)
	}
	return rd
}

func ocitanjeProbe(t *testing.T, repo *ReadingRepository, id uuid.UUID) *models.Reading {
	t.Helper()
	rd, err := repo.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return rd
}

func TestIspravakVodostajaIVracanje(t *testing.T) {
	ctx := context.Background()
	izvor := noviCvorZaRazmjenu(t, "izvor")
	laptop := noviCvorZaRazmjenu(t, "laptop")
	ured := noviCvorZaRazmjenu(t, "ured")
	letva := letvaUPodrucju(t, izvor, "letva-probna")
	sat := func(h int) time.Time { return time.Date(2026, 3, 2, h, 0, 0, 0, models.Zagreb) }
	dobro := staroOcitanje(t, izvor, letva, sat(8), 210, false)
	krivo := staroOcitanje(t, izvor, letva, sat(9), 812, false)
	rucno := staroOcitanje(t, izvor, letva, sat(10), 900, true)
	sProtokom := ocitanjeSProtokom(t, izvor, letva, sat(11), 950, 1234.5)
	izvor.posalji(t, laptop, "")

	repo := NewReadingRepository(laptop.db, laptop.rec)
	letve := []LetvaIspravka{{ID: letva.ID.String(), Sifra: "letva-probna"}}
	najvise := 500.0
	isp := IspravakOcitanja{Letve: letve, Od: sat(0), Do: sat(23), Radnja: RadnjaZamijeni, Uvjet: UvjetIzvan, Najvise: &najvise,
		Izvor: map[int64]float64{krivo.MeasuredAt.Unix(): 214}}
	stavke, brojevi, err := repo.PlanIspravka(ctx, isp, podrijetlaProbe)
	if err != nil {
		t.Fatal(err)
	}
	// 950 s protokom je izvan raspona, ali drugi izvor za taj sat nema
	// vrijednost; ručno se ne broji ni ne dira
	if len(stavke) != 1 || stavke[0].ID != krivo.ID.String() || stavke[0].Stara != 812 || *stavke[0].Nova != 214 ||
		brojevi[0] != (BrojIspravka{Letva: "letva-probna", Zamjena: 1, BezIzvora: 1, Ostaje: 1}) {
		t.Fatalf("plan: %+v %+v", stavke, brojevi)
	}
	if err := repo.IspraviPreuzeta(ctx, isp, stavke, "p-zamjena", time.Now()); err != nil {
		t.Fatal(err)
	}
	if rd := ocitanjeProbe(t, repo, krivo.ID); rd == nil || *rd.LevelCm != 214 {
		t.Errorf("zamijenjeno: %+v", rd)
	}
	// prijedlog nakon upisa više ne vrijedi: vrijednost nije ona iz prijedloga
	if err := repo.IspraviPreuzeta(ctx, isp, stavke, "p-zamjena", time.Now()); !errors.Is(err, ErrIspravakZastario) {
		t.Errorf("ponovljena potvrda: %v", err)
	}

	// uklanjanje: očitanje s protokom ostaje bez vodostaja (i bez protoka
	// iz krivulje, a izmjereni ostaje), ono bez ičeg drugog odlazi
	ukloni := IspravakOcitanja{Letve: letve, Od: sat(0), Do: sat(23), Radnja: RadnjaUkloni, Uvjet: UvjetIzvan, Najvise: &najvise}
	stavke, _, err = repo.PlanIspravka(ctx, ukloni, podrijetlaProbe)
	if err != nil || len(stavke) != 1 || stavke[0].ID != sProtokom.ID.String() {
		t.Fatalf("plan uklanjanja: %+v %v", stavke, err)
	}
	sve := IspravakOcitanja{Letve: letve, Od: sat(8), Do: sat(8), Radnja: RadnjaUkloni, Uvjet: UvjetSve}
	stavkeSve, _, err := repo.PlanIspravka(ctx, sve, podrijetlaProbe)
	if err != nil || len(stavkeSve) != 1 {
		t.Fatalf("plan svih: %+v %v", stavkeSve, err)
	}
	if err := repo.IspraviPreuzeta(ctx, ukloni, stavke, "p-uklanjanje", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := repo.IspraviPreuzeta(ctx, sve, stavkeSve, "p-uklanjanje", time.Now()); err != nil {
		t.Fatal(err)
	}
	if rd := ocitanjeProbe(t, repo, sProtokom.ID); rd == nil || rd.LevelCm != nil || rd.FlowM3s == nil {
		t.Errorf("ispražnjeno: %+v", rd)
	}
	if imaOcitanje(t, repo, dobro.ID) || !imaOcitanje(t, repo, rucno.ID) {
		t.Error("uklonjeno očitanje je ostalo ili je ručno otišlo")
	}
	if s, err := repo.SazetakOdbacenih(ctx, models.Reading{StationID: letva.ID.String()}.GaugeKey()); err != nil || s != nil {
		t.Errorf("trag ispravka broji se među odbačenima: %+v %v", s, err)
	}

	// trag razmjenom stiže s brojem, oznakom i očitanjem
	laptop.posalji(t, ured, "")
	var vrijednost float64
	var ispravak, ocitanje string
	if err := ured.db.QueryRow(`SELECT vrijednost, ispravak, ocitanje FROM odbacena_ocitanja WHERE polje = ? AND kad = ?`,
		models.PoljeIspravakVodostaja, krivo.MeasuredAt.UTC()).Scan(&vrijednost, &ispravak, &ocitanje); err != nil ||
		vrijednost != 812 || ispravak != "p-zamjena" || ocitanje != krivo.ID.String() {
		t.Errorf("trag na drugom računalu: %v %q %q %v", vrijednost, ispravak, ocitanje, err)
	}

	// vraćanje: zamijenjeno dobiva staru vrijednost, obrisano se upisuje
	// ponovno iz knjige; trag bez broja se ne vraća
	if _, err := laptop.db.Exec(`INSERT INTO odbacena_ocitanja (id, letva, kad, polje, izvor, opis, zabiljezeno)
		VALUES ('stari', ?, ?, ?, 'hdv.voda.hr', 'ispravak vodostaja, bilo 1 cm', CURRENT_TIMESTAMP)`,
		models.Reading{StationID: letva.ID.String()}.GaugeKey(), sat(12).UTC(), models.PoljeIspravakVodostaja); err != nil {
		t.Fatal(err)
	}
	vrati, bv, err := repo.PlanVracanja(ctx, letve, sat(0), sat(23), false, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(vrati) != 3 || bv[0] != (BrojVracanja{Letva: "letva-probna", Vraca: 3, Ponovno: 1, BezVrijednosti: 1}) {
		t.Fatalf("plan vraćanja: %+v %+v", vrati, bv)
	}
	if samoZamjena, _, err := repo.PlanVracanja(ctx, letve, sat(0), sat(23), false, "p-zamjena"); err != nil || len(samoZamjena) != 1 {
		t.Errorf("vraćanje jednog ispravka: %+v %v", samoZamjena, err)
	}
	if err := repo.Vrati(ctx, vrati, time.Now()); err != nil {
		t.Fatal(err)
	}
	if rd := ocitanjeProbe(t, repo, krivo.ID); rd == nil || *rd.LevelCm != 812 {
		t.Errorf("vraćeno: %+v", rd)
	}
	if rd := ocitanjeProbe(t, repo, dobro.ID); rd == nil || *rd.LevelCm != 210 || rd.Origin != "hdv.voda.hr" {
		t.Errorf("ponovno upisano: %+v", rd)
	}
	if rd := ocitanjeProbe(t, repo, sProtokom.ID); rd == nil || *rd.LevelCm != 950 {
		t.Errorf("vraćen vodostaj uz protok: %+v", rd)
	}
	if opet, bv, err := repo.PlanVracanja(ctx, letve, sat(0), sat(23), false, ""); err != nil || len(opet) != 0 || bv[0].VecVraceno != 3 {
		t.Errorf("drugo vraćanje: %+v %+v %v", opet, bv, err)
	}
	// vraćeno i ponovno upisano stiže razmjenom
	laptop.posalji(t, ured, "")
	if rd := ocitanjeProbe(t, NewReadingRepository(ured.db, ured.rec), dobro.ID); rd == nil || *rd.LevelCm != 210 {
		t.Errorf("ponovno upisano na drugom računalu: %+v", rd)
	}
}

func TestIspravakProtoka(t *testing.T) {
	ctx := context.Background()
	izvor := noviCvorZaRazmjenu(t, "izvor")
	laptop := noviCvorZaRazmjenu(t, "laptop")
	letva := letvaUPodrucju(t, izvor, "letva-protok")
	sat := func(h int) time.Time { return time.Date(2026, 3, 2, h, 0, 0, 0, models.Zagreb) }
	krivo := ocitanjeSProtokom(t, izvor, letva, sat(8), 400, 1)
	malo := ocitanjeSProtokom(t, izvor, letva, sat(9), 120, 3)
	pravo := ocitanjeSProtokom(t, izvor, letva, sat(10), 410, 1180.5)
	izvor.posalji(t, laptop, "")
	repo := NewReadingRepository(laptop.db, laptop.rec)
	letve := []LetvaIspravka{{ID: letva.ID.String(), Sifra: "letva-protok"}}
	dhis := map[int64]float64{krivo.MeasuredAt.Unix(): 1001.2, malo.MeasuredAt.Unix(): 300, pravo.MeasuredAt.Unix(): 1180}

	// zaštita: mijenja se samo krivo pročitan protok uz DanubeHIS ≥ 1.000
	najvise := 19.0
	isp := IspravakOcitanja{Letve: letve, Od: sat(0), Do: sat(23), Protok: true, Radnja: RadnjaZamijeni, Uvjet: UvjetIzvan,
		Najvise: &najvise, Izvor: dhis, SamoKrivi: true}
	isp.Najvise = nil
	najmanje := 20.0
	isp.Najmanje = &najmanje
	stavke, brojevi, err := repo.PlanIspravka(ctx, isp, podrijetlaProbe)
	if err != nil {
		t.Fatal(err)
	}
	if len(stavke) != 1 || stavke[0].ID != krivo.ID.String() || brojevi[0].Ostaje != 2 {
		t.Fatalf("plan: %+v %+v", stavke, brojevi)
	}
	if err := repo.IspraviPreuzeta(ctx, isp, stavke, "p-protok", time.Now()); err != nil {
		t.Fatal(err)
	}
	if rd := ocitanjeProbe(t, repo, krivo.ID); rd == nil || *rd.FlowM3s != 1001.2 || *rd.LevelCm != 400 {
		t.Errorf("zamijenjen protok: %+v", rd)
	}

	// razlika od drugog izvora i brisanje samo protoka
	isprazni := IspravakOcitanja{Letve: letve, Od: sat(0), Do: sat(23), Protok: true, Radnja: RadnjaIsprazni, Uvjet: UvjetRazlika,
		Razlika: 100, Izvor: dhis}
	stavke, _, err = repo.PlanIspravka(ctx, isprazni, podrijetlaProbe)
	if err != nil || len(stavke) != 1 || stavke[0].ID != malo.ID.String() {
		t.Fatalf("plan brisanja: %+v %v", stavke, err)
	}
	if err := repo.IspraviPreuzeta(ctx, isprazni, stavke, "p-brisanje", time.Now()); err != nil {
		t.Fatal(err)
	}
	if rd := ocitanjeProbe(t, repo, malo.ID); rd == nil || rd.FlowM3s != nil || *rd.LevelCm != 120 {
		t.Errorf("obrisan protok: %+v", rd)
	}
	vrati, _, err := repo.PlanVracanja(ctx, letve, sat(0), sat(23), true, "")
	if err != nil || len(vrati) != 2 {
		t.Fatalf("vraćanje protoka: %+v %v", vrati, err)
	}
	if err := repo.Vrati(ctx, vrati, time.Now()); err != nil {
		t.Fatal(err)
	}
	if rd := ocitanjeProbe(t, repo, malo.ID); rd == nil || rd.FlowM3s == nil || *rd.FlowM3s != 3 {
		t.Errorf("vraćen protok: %+v", rd)
	}
	if _, _, err := repo.PlanIspravka(ctx, isp, nil); err == nil {
		t.Error("bez podrijetla")
	}
}

// Preuzimanje koje teče u isto vrijeme kao potvrda ispravka ne vraća staru
// vrijednost: isto očitanje se pri preuzimanju preskače, a novo se upiše.
func TestIspravakUzIstodobnoPreuzimanje(t *testing.T) {
	ctx := context.Background()
	izvor := noviCvorZaRazmjenu(t, "izvor")
	laptop := noviCvorZaRazmjenu(t, "laptop")
	letva := letvaUPodrucju(t, izvor, "letva-istodobno")
	sat := func(h int) time.Time {
		return time.Date(2026, 3, 2, 0, 0, 0, 0, models.Zagreb).Add(time.Duration(h) * time.Hour)
	}
	var stara []models.Reading
	izvorSata := map[int64]float64{}
	for h := 0; h < 48; h++ {
		rd := staroOcitanje(t, izvor, letva, sat(h), 700+h, false)
		stara = append(stara, rd)
		izvorSata[rd.MeasuredAt.Unix()] = float64(200 + h)
	}
	izvor.posalji(t, laptop, "")
	repo := NewReadingRepository(laptop.db, laptop.rec)
	isp := IspravakOcitanja{Letve: []LetvaIspravka{{ID: letva.ID.String(), Sifra: "letva-istodobno"}}, Od: sat(0), Do: sat(47),
		Radnja: RadnjaZamijeni, Uvjet: UvjetSve, Izvor: izvorSata}
	stavke, _, err := repo.PlanIspravka(ctx, isp, podrijetlaProbe)
	if err != nil || len(stavke) != 48 {
		t.Fatalf("plan: %d %v", len(stavke), err)
	}

	ponovno := make([]models.Reading, 0, 60)
	for _, rd := range stara {
		ponovno = append(ponovno, rd)
	}
	var nova []models.Reading
	for h := 48; h < 60; h++ {
		v := 300
		nova = append(nova, models.Reading{ID: uuid.New(), StationID: letva.ID.String(), MeasuredAt: sat(h).UTC(), LevelCm: &v,
			Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"})
	}
	ponovno = append(ponovno, nova...)
	greske := make(chan error, 2)
	go func() { _, err := repo.ImportBatch(ctx, ponovno); greske <- err }()
	go func() { greske <- repo.IspraviPreuzeta(ctx, isp, stavke, "p-istodobno", time.Now()) }()
	for range 2 {
		if err := <-greske; err != nil {
			t.Fatal(err)
		}
	}
	for h, rd := range stara {
		if got := ocitanjeProbe(t, repo, rd.ID); got == nil || *got.LevelCm != 200+h {
			t.Fatalf("sat %d nakon preuzimanja: %+v", h, got)
		}
	}
	for _, rd := range nova {
		if !imaOcitanje(t, repo, rd.ID) {
			t.Fatal("novo preuzeto očitanje nije upisano")
		}
	}
}

// Računalo sa starijim programom trag ispravka upiše bez novih polja, ali ga
// iz knjige prosljeđuje kakav je stigao, pa treće računalo dobije i staru
// vrijednost, oznaku i očitanje.
func TestTragIspravkaPrekoStarijegRacunala(t *testing.T) {
	ctx := context.Background()
	izvor := noviCvorZaRazmjenu(t, "izvor")
	laptop := noviCvorZaRazmjenu(t, "laptop")
	stari := noviCvorZaRazmjenu(t, "stari")
	treci := noviCvorZaRazmjenu(t, "treci")
	letva := letvaUPodrucju(t, izvor, "letva-posrednik")
	krivo := staroOcitanje(t, izvor, letva, time.Date(2026, 3, 2, 9, 0, 0, 0, models.Zagreb), 812, false)
	izvor.posalji(t, laptop, "")
	repo := NewReadingRepository(laptop.db, laptop.rec)
	isp := IspravakOcitanja{Letve: []LetvaIspravka{{ID: letva.ID.String(), Sifra: "letva-posrednik"}}, Od: krivo.MeasuredAt,
		Do: krivo.MeasuredAt, Radnja: RadnjaZamijeni, Uvjet: UvjetSve, Izvor: map[int64]float64{krivo.MeasuredAt.Unix(): 214}}
	stavke, _, err := repo.PlanIspravka(ctx, isp, podrijetlaProbe)
	if err != nil || len(stavke) != 1 {
		t.Fatalf("plan: %+v %v", stavke, err)
	}
	if err := repo.IspraviPreuzeta(ctx, isp, stavke, "p-posrednik", time.Now()); err != nil {
		t.Fatal(err)
	}
	laptop.posalji(t, stari, "")
	// stariji program novih stupaca nema: na površini ostaje samo opis
	if _, err := stari.db.Exec(`UPDATE odbacena_ocitanja SET vrijednost = NULL, ispravak = '', ocitanje = '', sirovo_cm = NULL`); err != nil {
		t.Fatal(err)
	}
	stari.posalji(t, treci, "")
	var vrijednost float64
	var sirovo int
	var ispravak, ocitanje string
	if err := treci.db.QueryRow(`SELECT vrijednost, ispravak, ocitanje, sirovo_cm FROM odbacena_ocitanja WHERE polje = ?`,
		models.PoljeIspravakVodostaja).Scan(&vrijednost, &ispravak, &ocitanje, &sirovo); err != nil ||
		vrijednost != 812 || ispravak != "p-posrednik" || ocitanje != krivo.ID.String() || sirovo != 812 {
		t.Errorf("trag preko starijeg računala: %v %q %q %d %v", vrijednost, ispravak, ocitanje, sirovo, err)
	}
}

// Odluke o jednom očitanju, bez baze
func TestIspravakJednogOcitanja(t *testing.T) {
	najmanje, najvise := 100.0, 500.0
	isp := IspravakOcitanja{Uvjet: UvjetIzvan, Najmanje: &najmanje, Najvise: &najvise}
	for v, izvan := range map[float64]bool{50: true, 100: false, 500: false, 501: true} {
		if isp.ispunjava(v, 0, false) != izvan {
			t.Errorf("raspon %v", v)
		}
	}
	if (IspravakOcitanja{Uvjet: "nepoznat"}).ispunjava(1, 1, true) {
		t.Error("nepoznat uvjet")
	}
	if (IspravakOcitanja{Uvjet: UvjetSve, SamoKrivi: true}).ispunjava(1.5, 1200, true) {
		t.Error("protok s decimalom nije krivo pročitan")
	}
	// zamjena istom vrijednošću ne mijenja ništa
	cm := 300
	rd := models.Reading{ID: uuid.New(), LevelCm: &cm, MeasuredAt: time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC)}
	zamjena := IspravakOcitanja{Uvjet: UvjetSve, Radnja: RadnjaZamijeni, Izvor: map[int64]float64{rd.MeasuredAt.Unix(): 300}}
	var b BrojIspravka
	if _, ok := zamjena.stavka(rd, "l", &b); ok || b.Ostaje != 1 {
		t.Errorf("ista vrijednost: %+v", b)
	}
	// uz vodostaj odlazi i protok izračunat krivuljom
	q := 12.5
	rd.FlowM3s, rd.FlowMethod = &q, models.FlowMethodKrivulja
	if novo := zamjena.promijenjeno(rd, new(310.4)); *novo.LevelCm != 310 || novo.FlowM3s != nil || novo.FlowMethod != "" {
		t.Errorf("krivulja: %+v", novo)
	}
}

// Greške baze se vraćaju, a nijedna ne upiše dio ispravka
func TestIspravakGreskeBaze(t *testing.T) {
	ctx := context.Background()
	izvor := noviCvorZaRazmjenu(t, "izvor")
	laptop := noviCvorZaRazmjenu(t, "laptop")
	letva := letvaUPodrucju(t, izvor, "letva-greske")
	kad := time.Date(2026, 3, 2, 9, 0, 0, 0, models.Zagreb)
	rd := staroOcitanje(t, izvor, letva, kad, 812, false)
	izvor.posalji(t, laptop, "")
	repo := NewReadingRepository(laptop.db, laptop.rec)
	letve := []LetvaIspravka{{ID: letva.ID.String(), Sifra: "letva-greske"}}
	isp := IspravakOcitanja{Letve: letve, Od: kad, Do: kad, Radnja: RadnjaUkloni, Uvjet: UvjetSve}
	stavke, _, err := repo.PlanIspravka(ctx, isp, podrijetlaProbe)
	if err != nil || len(stavke) != 1 {
		t.Fatalf("plan: %+v %v", stavke, err)
	}

	// očitanja koje više nema
	nema := []StavkaIspravka{{ID: uuid.NewString(), Letva: "letva-greske", Kad: kad, Stara: 812}}
	if err := repo.IspraviPreuzeta(ctx, isp, nema, "p-g", time.Now()); !errors.Is(err, ErrIspravakZastario) {
		t.Errorf("nema očitanja: %v", err)
	}
	// vraćanje očitanja kojeg nema ni u knjizi ne upisuje ništa
	if err := repo.Vrati(ctx, []StavkaVracanja{{Ocitanje: uuid.NewString(), Vrijednost: 1}}, time.Now()); err != nil {
		t.Errorf("vraćanje bez očitanja: %v", err)
	}
	// trag s brojem, a očitanja nema ni u knjizi; trag s nečitljivom verzijom
	bezKnjige, kriva := uuid.NewString(), uuid.NewString()
	if _, err := laptop.rec.Record(ctx, laptop.db, EntityReadings, kriva, "nije očitanje"); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{bezKnjige, kriva} {
		if _, err := laptop.db.Exec(`INSERT INTO odbacena_ocitanja (id, letva, kad, polje, izvor, opis, zabiljezeno, vrijednost, ocitanje)
			VALUES (?, ?, ?, ?, 'hdv.voda.hr', 'ispravak', CURRENT_TIMESTAMP, 5, ?)`, id, models.Reading{StationID: letva.ID.String()}.GaugeKey(),
			kad.Add(time.Duration(i+1)*time.Minute).UTC(), models.PoljeIspravakProtoka, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, bv, err := repo.PlanVracanja(ctx, letve, kad, kad.Add(time.Minute), true, ""); err != nil || bv[0].BezVrijednosti != 1 {
		t.Errorf("bez knjige: %+v %v", bv, err)
	}
	if _, _, err := repo.PlanVracanja(ctx, letve, kad, kad.Add(2*time.Minute), true, ""); err == nil {
		t.Error("nečitljiva verzija")
	}
	if _, err := laptop.db.Exec(`ALTER TABLE record_versions RENAME TO knjiga_stara`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.PlanVracanja(ctx, letve, kad, kad.Add(time.Minute), true, ""); err == nil {
		t.Error("vraćanje bez knjige")
	}
	if _, err := laptop.db.Exec(`ALTER TABLE knjiga_stara RENAME TO record_versions`); err != nil {
		t.Fatal(err)
	}
	// nečitljiva vrijednost traga
	if _, err := laptop.db.Exec(`INSERT INTO odbacena_ocitanja (id, letva, kad, polje, izvor, opis, zabiljezeno, vrijednost)
		VALUES ('x', ?, ?, ?, 'a', 'b', CURRENT_TIMESTAMP, 'nije broj')`, models.Reading{StationID: letva.ID.String()}.GaugeKey(),
		kad.Add(30*time.Minute).UTC(), models.PoljeIspravakVodostaja); err != nil {
		t.Fatal(err)
	}

	// trag se ne da upisati: ništa se ne mijenja
	if _, err := laptop.db.Exec(`ALTER TABLE odbacena_ocitanja RENAME TO odbacena_stara`); err != nil {
		t.Fatal(err)
	}
	if err := repo.IspraviPreuzeta(ctx, isp, stavke, "p-g", time.Now()); err == nil || !imaOcitanje(t, repo, rd.ID) {
		t.Errorf("bez tablice traga: %v", err)
	}
	if _, _, err := repo.PlanVracanja(ctx, letve, kad, kad, false, ""); err == nil {
		t.Error("vraćanje bez tablice traga")
	}
	if _, err := laptop.db.Exec(`ALTER TABLE odbacena_stara RENAME TO odbacena_ocitanja`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.PlanVracanja(ctx, letve, kad, kad.Add(time.Hour), false, ""); err == nil {
		t.Error("nečitljiva vrijednost traga")
	}

	// očitanja se ne daju pročitati
	if _, err := laptop.db.Exec(`ALTER TABLE readings RENAME TO readings_stara`); err != nil {
		t.Fatal(err)
	}
	if err := repo.IspraviPreuzeta(ctx, isp, stavke, "p-g", time.Now()); err == nil {
		t.Error("ispravak bez tablice očitanja")
	}
	if err := repo.Vrati(ctx, []StavkaVracanja{{Ocitanje: rd.ID.String()}}, time.Now()); err == nil {
		t.Error("vraćanje bez tablice očitanja")
	}
	if _, _, err := repo.PlanVracanja(ctx, letve, kad, kad.Add(time.Minute), true, ""); err == nil {
		t.Error("plan vraćanja bez tablice očitanja")
	}
	if _, _, err := repo.PlanIspravka(ctx, isp, podrijetlaProbe); err == nil {
		t.Error("plan bez tablice očitanja")
	}
	if _, err := laptop.db.Exec(`ALTER TABLE readings_stara RENAME TO readings`); err != nil {
		t.Fatal(err)
	}

	// zatvorena baza
	laptop.db.Close()
	if err := repo.IspraviPreuzeta(ctx, isp, stavke, "p-g", time.Now()); err == nil {
		t.Error("ispravak u zatvorenoj bazi")
	}
	if err := repo.Vrati(ctx, nil, time.Now()); err == nil {
		t.Error("vraćanje u zatvorenoj bazi")
	}
}

// Drugi ispravak istog trenutka ne piše novi trag: vraćanje uz njegovu
// oznaku ne nađe ništa, a vraćanje bez oznake vrati izvornu vrijednost.
func TestDrugiIspravakIstogTrenutka(t *testing.T) {
	ctx := context.Background()
	izvor := noviCvorZaRazmjenu(t, "izvor")
	laptop := noviCvorZaRazmjenu(t, "laptop")
	letva := letvaUPodrucju(t, izvor, "letva-dvaput")
	kad := time.Date(2026, 3, 2, 9, 0, 0, 0, models.Zagreb)
	rd := staroOcitanje(t, izvor, letva, kad, 812, false)
	izvor.posalji(t, laptop, "")
	repo := NewReadingRepository(laptop.db, laptop.rec)
	letve := []LetvaIspravka{{ID: letva.ID.String(), Sifra: "letva-dvaput"}}
	for i, nova := range []float64{500, 214} {
		isp := IspravakOcitanja{Letve: letve, Od: kad, Do: kad, Radnja: RadnjaZamijeni, Uvjet: UvjetSve,
			Izvor: map[int64]float64{kad.Unix(): nova}}
		stavke, _, err := repo.PlanIspravka(ctx, isp, podrijetlaProbe)
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.IspraviPreuzeta(ctx, isp, stavke, fmt.Sprint("p-", i+1), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if s, _, err := repo.PlanVracanja(ctx, letve, kad, kad, false, "p-2"); err != nil || len(s) != 0 {
		t.Errorf("vraćanje drugog ispravka: %+v %v", s, err)
	}
	s, _, err := repo.PlanVracanja(ctx, letve, kad, kad, false, "")
	if err != nil || len(s) != 1 || s[0].Vrijednost != 812 {
		t.Fatalf("vraćanje bez oznake: %+v %v", s, err)
	}
	if err := repo.Vrati(ctx, s, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := ocitanjeProbe(t, repo, rd.ID); got == nil || *got.LevelCm != 812 {
		t.Errorf("vraćeno: %+v", got)
	}
}
