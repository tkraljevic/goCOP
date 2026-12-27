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

// Vraćanje ispravka vraća i podrijetlo protoka (metodu i bilješku), vrijednost
// mjernog uređaja i protok izračunat iz vodostaja iz povijesti izmjena, a čuva
// polja koja je u međuvremenu upisala druga osoba (bilješku, temperaturu,
// vodostaj ili ručno izmjeren protok).
func TestVracanjeVracaCijeloOcitanjeICuvaTudjeIzmjene(t *testing.T) {
	ctx := context.Background()
	c := noviCvorZaRazmjenu(t, "laptop")
	letva := letvaUPodrucju(t, c, "letva-cijelost")
	repo := NewReadingRepository(c.db, c.rec)
	letve := []LetvaIspravka{{ID: letva.ID.String(), Sifra: "letva-cijelost"}}
	sat := func(h int) time.Time { return time.Date(2026, 4, 3, h, 0, 0, 0, models.Zagreb) }

	// 1. Ispravak protoka (zamjena i brisanje) + tuđa izmjena bilješke, temperature i vodostaja
	qZam, qBris := 1.0, 3.0
	rdZam := &models.Reading{StationID: letva.ID.String(), MeasuredAt: sat(8), LevelCm: cmProbe(400),
		FlowM3s: &qZam, FlowMethod: models.FlowMethodDrugo, FlowNote: "izvor mjerenje",
		Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
	rdBris := &models.Reading{StationID: letva.ID.String(), MeasuredAt: sat(9), LevelCm: cmProbe(410),
		FlowM3s: &qBris, FlowMethod: models.FlowMethodKrivulja, FlowNote: models.BiljeskaNaseKrivulje,
		Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
	for _, r := range []*models.Reading{rdZam, rdBris} {
		if err := repo.Create(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	ispZam := IspravakOcitanja{Letve: letve, Od: sat(8), Do: sat(8), Protok: true, Radnja: RadnjaZamijeni,
		Uvjet: UvjetSve, Izvor: map[int64]float64{sat(8).UTC().Unix(): 1001.2}}
	stZam, _, err := repo.PlanIspravka(ctx, ispZam, podrijetlaProbe)
	if err != nil || len(stZam) != 1 {
		t.Fatalf("plan zamjene protoka: %+v %v", stZam, err)
	}
	if err := repo.IspraviPreuzeta(ctx, ispZam, stZam, "p-q1", time.Now()); err != nil {
		t.Fatal(err)
	}
	ispBris := IspravakOcitanja{Letve: letve, Od: sat(9), Do: sat(9), Protok: true, Radnja: RadnjaIsprazni, Uvjet: UvjetSve}
	stBris, _, err := repo.PlanIspravka(ctx, ispBris, podrijetlaProbe)
	if err != nil || len(stBris) != 1 {
		t.Fatalf("plan brisanja protoka: %+v %v", stBris, err)
	}
	if err := repo.IspraviPreuzeta(ctx, ispBris, stBris, "p-q2", time.Now()); err != nil {
		t.Fatal(err)
	}
	// druga osoba u međuvremenu dopisuje temperaturu, bilješku i vodostaj
	temp := 8.5
	uredjeno := ocitanjeProbe(t, repo, rdZam.ID)
	uredjeno.TempC, uredjeno.Note, uredjeno.LevelCm = &temp, "led uz obalu", cmProbe(405)
	if err := repo.Update(ctx, uredjeno); err != nil {
		t.Fatal(err)
	}
	vrQ, _, err := repo.PlanVracanja(ctx, letve, sat(8), sat(9), true, "")
	if err != nil || len(vrQ) != 2 {
		t.Fatalf("plan vraćanja protoka: %+v %v", vrQ, err)
	}
	if err := repo.Vrati(ctx, vrQ, time.Now()); err != nil {
		t.Fatal(err)
	}
	gotZam := ocitanjeProbe(t, repo, rdZam.ID)
	if gotZam.FlowM3s == nil || *gotZam.FlowM3s != 1.0 || gotZam.FlowMethod != models.FlowMethodDrugo || gotZam.FlowNote != "izvor mjerenje" {
		t.Errorf("vraćen zamijenjeni protok: %+v", gotZam)
	}
	if gotZam.TempC == nil || *gotZam.TempC != 8.5 || gotZam.Note != "led uz obalu" || gotZam.LevelCm == nil || *gotZam.LevelCm != 405 {
		t.Errorf("izgubljena tuđa izmjena uz protok: %+v", gotZam)
	}
	gotBris := ocitanjeProbe(t, repo, rdBris.ID)
	if gotBris.FlowM3s == nil || *gotBris.FlowM3s != 3.0 || gotBris.FlowMethod != models.FlowMethodKrivulja || gotBris.FlowNote != models.BiljeskaNaseKrivulje {
		t.Errorf("vraćen obrisani protok: %+v", gotBris)
	}

	// 2. Ispravak vodostaja + vraćanje uređaja i protoka iz krivulje + očuvanje tuđih izmjena
	qKriv1, qKriv2 := 120.5, 130.5
	rdV1 := &models.Reading{StationID: letva.ID.String(), MeasuredAt: sat(10), LevelCm: cmProbe(312), SirovoCm: cmProbe(355),
		FlowM3s: &qKriv1, FlowMethod: models.FlowMethodKrivulja, FlowNote: models.BiljeskaNaseKrivulje,
		Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
	rdV2 := &models.Reading{StationID: letva.ID.String(), MeasuredAt: sat(11), LevelCm: cmProbe(318), SirovoCm: cmProbe(360),
		FlowM3s: &qKriv2, FlowMethod: models.FlowMethodKrivulja, FlowNote: models.BiljeskaNaseKrivulje,
		Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
	for _, r := range []*models.Reading{rdV1, rdV2} {
		if err := repo.Create(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	ispV := IspravakOcitanja{Letve: letve, Od: sat(10), Do: sat(11), Radnja: RadnjaZamijeni, Uvjet: UvjetSve,
		Izvor: map[int64]float64{sat(10).UTC().Unix(): 214, sat(11).UTC().Unix(): 218}}
	stV, _, err := repo.PlanIspravka(ctx, ispV, podrijetlaProbe)
	if err != nil || len(stV) != 2 {
		t.Fatalf("plan zamjene vodostaja: %+v %v", stV, err)
	}
	if err := repo.IspraviPreuzeta(ctx, ispV, stV, "p-v1", time.Now()); err != nil {
		t.Fatal(err)
	}
	// na prvom druga osoba dodaje bilješku i temperaturu; na drugom upisuje izmjeren protok
	temp2 := 11.2
	u1 := ocitanjeProbe(t, repo, rdV1.ID)
	u1.TempC, u1.Note = &temp2, "nanos grana"
	if err := repo.Update(ctx, u1); err != nil {
		t.Fatal(err)
	}
	qADCP := 140.0
	u2 := ocitanjeProbe(t, repo, rdV2.ID)
	u2.FlowM3s, u2.FlowMethod, u2.FlowNote = &qADCP, models.FlowMethodADCP, "mjerenje čamcem"
	if err := repo.Update(ctx, u2); err != nil {
		t.Fatal(err)
	}
	vrV, _, err := repo.PlanVracanja(ctx, letve, sat(10), sat(11), false, "")
	if err != nil || len(vrV) != 2 {
		t.Fatalf("plan vraćanja vodostaja: %+v %v", vrV, err)
	}
	if err := repo.Vrati(ctx, vrV, time.Now()); err != nil {
		t.Fatal(err)
	}
	gotV1 := ocitanjeProbe(t, repo, rdV1.ID)
	if *gotV1.LevelCm != 312 || gotV1.SirovoCm == nil || *gotV1.SirovoCm != 355 {
		t.Errorf("vraćen vodostaj/uređaj: %+v", gotV1)
	}
	if gotV1.FlowM3s == nil || *gotV1.FlowM3s != 120.5 || gotV1.FlowMethod != models.FlowMethodKrivulja || gotV1.FlowNote != models.BiljeskaNaseKrivulje {
		t.Errorf("protok iz krivulje nije vraćen: %+v", gotV1)
	}
	if gotV1.TempC == nil || *gotV1.TempC != 11.2 || gotV1.Note != "nanos grana" {
		t.Errorf("izgubljena tuđa bilješka/temperatura: %+v", gotV1)
	}
	gotV2 := ocitanjeProbe(t, repo, rdV2.ID)
	if *gotV2.LevelCm != 318 || gotV2.SirovoCm == nil || *gotV2.SirovoCm != 360 {
		t.Errorf("vraćen vodostaj uz izmjeren protok: %+v", gotV2)
	}
	if gotV2.FlowM3s == nil || *gotV2.FlowM3s != 140.0 || gotV2.FlowMethod != models.FlowMethodADCP || gotV2.FlowNote != "mjerenje čamcem" {
		t.Errorf("tuđi izmjeren protok je pregažen: %+v", gotV2)
	}

	// 3. Prazna povijest u knjizi i greške čitanja knjige pri vraćanju
	qPraz := 5.0
	rdPraz := &models.Reading{StationID: letva.ID.String(), MeasuredAt: sat(12), LevelCm: cmProbe(300),
		FlowM3s: &qPraz, FlowMethod: models.FlowMethodDrugo, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
	if err := repo.Create(ctx, rdPraz); err != nil {
		t.Fatal(err)
	}
	ispPraz := IspravakOcitanja{Letve: letve, Od: sat(12), Do: sat(12), Protok: true, Radnja: RadnjaIsprazni, Uvjet: UvjetSve}
	stPraz, _, err := repo.PlanIspravka(ctx, ispPraz, podrijetlaProbe)
	if err != nil || len(stPraz) != 1 {
		t.Fatalf("plan bez knjige: %+v %v", stPraz, err)
	}
	if err := repo.IspraviPreuzeta(ctx, ispPraz, stPraz, "p-praz", time.Now()); err != nil {
		t.Fatal(err)
	}
	vrPraz, _, err := repo.PlanVracanja(ctx, letve, sat(12), sat(12), true, "")
	if err != nil || len(vrPraz) != 1 {
		t.Fatalf("plan vraćanja bez knjige: %+v %v", vrPraz, err)
	}
	// nečitljiva verzija u knjizi ne zaustavlja vraćanje: broj stoji u tragu
	if _, err := c.db.Exec(`UPDATE record_versions SET payload = '[]' WHERE entity = ? AND entity_id = ?`, EntityReadings, rdPraz.ID.String()); err != nil {
		t.Fatal(err)
	}
	if err := repo.Vrati(ctx, vrPraz, time.Now()); err != nil {
		t.Errorf("vraćanje uz nečitljivu verziju: %v", err)
	}
	if got := ocitanjeProbe(t, repo, rdPraz.ID); got.FlowM3s == nil || *got.FlowM3s != 5.0 {
		t.Errorf("uz nečitljivu verziju vrijednost nije vraćena: %+v", got)
	}
	if _, err := c.db.Exec(`UPDATE readings SET flow_m3s = NULL WHERE id = ?`, rdPraz.ID.String()); err != nil {
		t.Fatal(err)
	}
	// nestala tablica knjige javlja grešku
	if _, err := c.db.Exec(`ALTER TABLE record_versions RENAME TO knjiga_priv`); err != nil {
		t.Fatal(err)
	}
	if err := repo.Vrati(ctx, vrPraz, time.Now()); err == nil {
		t.Error("očekivana greška bez tablice knjige")
	}
	if _, err := c.db.Exec(`ALTER TABLE knjiga_priv RENAME TO record_versions`); err != nil {
		t.Fatal(err)
	}
	// bez verzija u knjizi vraća barem vrijednost iz traga
	if _, err := c.db.Exec(`DELETE FROM record_versions WHERE entity = ? AND entity_id = ?`, EntityReadings, rdPraz.ID.String()); err != nil {
		t.Fatal(err)
	}
	if err := repo.Vrati(ctx, vrPraz, time.Now()); err != nil {
		t.Fatalf("vraćanje bez verzija u knjizi: %v", err)
	}
	if got := ocitanjeProbe(t, repo, rdPraz.ID); got.FlowM3s == nil || *got.FlowM3s != 5.0 {
		t.Errorf("vrijednost bez knjige: %+v", got)
	}
}
