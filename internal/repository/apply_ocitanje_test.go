package repository

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Obrisano ili ispražnjeno preuzeto očitanje ostaje takvo i kad s drugog
// računala stigne noviji automatski ispravak telemetrije. Letve i brojevi su
// izmišljeni.

// ocitanjeVerzija slaže jednu verziju očitanja za jedinične provjere bez baze.
func ocitanjeVerzija(t *testing.T, vid, supersedes, cvor string, archived bool, rd models.Reading) ledger.Version {
	t.Helper()
	b, err := json.Marshal(rd)
	if err != nil {
		t.Fatal(err)
	}
	return ledger.Version{
		VersionID:  vid,
		Entity:     EntityReadings,
		EntityID:   rd.ID.String(),
		NodeID:     cvor,
		Supersedes: supersedes,
		Archived:   archived,
		Payload:    b,
	}
}

// TestOcitanjeNaPovrsiniPravila provjerava izbor važeće verzije očitanja iz
// povijesti u svim graničnim slučajevima, uključujući manjak prethodne verzije
// nakon sažimanja i ručni upis vrijednosti uređaja.
func TestOcitanjeNaPovrsiniPravila(t *testing.T) {
	id := uuid.New()
	kad := time.Date(2026, 6, 4, 8, 0, 0, 0, time.UTC)
	osnovno := func(cm, sirovo *int) models.Reading {
		return models.Reading{
			ID: id, StationID: "letva-test", MeasuredAt: kad,
			LevelCm: cm, SirovoCm: sirovo,
			Source: models.ReadingSourceImport, Origin: "izvor.test",
		}
	}

	// Prazna i jedina verzija
	if got := ocitanjeNaPovrsini(nil, nil); got.VersionID != "" {
		t.Errorf("prazna povijest: %+v", got)
	}
	v0 := ocitanjeVerzija(t, "v1", "", "a", false, osnovno(cmProbe(355), nil))
	if got := ocitanjeNaPovrsini([]ledger.Version{v0}, nil); got.VersionID != "v1" {
		t.Errorf("jedna verzija: %+v", got)
	}

	// Dva normalna ispravka bez brisanja: vrijedi zadnja
	v1 := ocitanjeVerzija(t, "v2", "v1", "a", false, osnovno(cmProbe(313), cmProbe(355)))
	if got := ocitanjeNaPovrsini([]ledger.Version{v1, v0}, nil); got.VersionID != "v2" {
		t.Errorf("bez brisanja: %+v", got)
	}

	// Ručno očitanje ne ulazi u pravilo automatskog ispravka preuzetih
	rucno := osnovno(cmProbe(300), nil)
	rucno.Source, rucno.Origin = models.ReadingSourceManual, models.ReadingOriginGoCOP
	r0 := ocitanjeVerzija(t, "v1", "", "a", false, rucno)
	rDel := ocitanjeVerzija(t, "v2", "v1", "a", true, rucno)
	rLive := ocitanjeVerzija(t, "v3", "v1", "b", false, rucno)
	if got := ocitanjeNaPovrsini([]ledger.Version{rLive, rDel, r0}, nil); got.VersionID != "v3" {
		t.Errorf("ručno očitanje: %+v", got)
	}

	// Nečitljiv sadržaj verzije ne ruši izbor
	los := ledger.Version{VersionID: "v3", Entity: EntityReadings, EntityID: id.String(), NodeID: "b", Supersedes: "v1", Payload: []byte("nije-json")}
	vDel := ocitanjeVerzija(t, "v2", "v1", "a", true, osnovno(cmProbe(355), nil))
	if got := ocitanjeNaPovrsini([]ledger.Version{los, vDel, v0}, nil); got.VersionID != "v3" {
		t.Errorf("nečitljiva verzija: %+v", got)
	}

	// Dva uzastopna automatska ispravka na grani bez brisanja: brisanje pobjeđuje
	vB1 := ocitanjeVerzija(t, "v3", "v1", "b", false, osnovno(cmProbe(313), cmProbe(355)))
	vB2 := ocitanjeVerzija(t, "v4", "v3", "b", false, osnovno(cmProbe(320), cmProbe(355)))
	if got := ocitanjeNaPovrsini([]ledger.Version{vB2, vB1, vDel, v0}, nil); got.VersionID != "v2" {
		t.Errorf("dva uzastopna ispravka: %+v", got)
	}

	// Automatski ispravak poslije vraćanja (vDel je predak u više koraka): ispravak vrijedi
	vRet := ocitanjeVerzija(t, "v3", "v2", "a", false, osnovno(cmProbe(355), nil))
	vPoslije := ocitanjeVerzija(t, "v4", "v3", "b", false, osnovno(cmProbe(313), cmProbe(355)))
	if got := ocitanjeNaPovrsini([]ledger.Version{vPoslije, vRet, vDel, v0}, nil); got.VersionID != "v4" {
		t.Errorf("ispravak poslije vraćanja: %+v", got)
	}

	// Izmjena osobe (isti vodostaj + nova napomena ili drukčiji broj) pobjeđuje brisanje
	saBiljeskom := osnovno(cmProbe(313), cmProbe(355))
	saBiljeskom.Note = "provjereno na letvi"
	vNote := ocitanjeVerzija(t, "v3", "v1", "b", false, saBiljeskom)
	if got := ocitanjeNaPovrsini([]ledger.Version{vNote, vDel, v0}, nil); got.VersionID != "v3" {
		t.Errorf("izmjena s napomenom: %+v", got)
	}
	vIstiCm := ocitanjeVerzija(t, "v3", "v1", "b", false, osnovno(cmProbe(355), nil))
	if got := ocitanjeNaPovrsini([]ledger.Version{vIstiCm, vDel, v0}, nil); got.VersionID != "v3" {
		t.Errorf("isti vodostaj bez promjene: %+v", got)
	}
	vCovjek := ocitanjeVerzija(t, "v3", "v1", "b", false, osnovno(cmProbe(328), nil))
	if got := ocitanjeNaPovrsini([]ledger.Version{vCovjek, vDel, v0}, nil); got.VersionID != "v3" {
		t.Errorf("ručni broj druge osobe: %+v", got)
	}

	// Skidanje pomaka (312/355 -> 355/nil): bez traga osobe gubi od brisanja, s tragom osobe pobjeđuje
	v0Pomak := ocitanjeVerzija(t, "v1", "", "a", false, osnovno(cmProbe(312), cmProbe(355)))
	vDelPomak := ocitanjeVerzija(t, "v2", "v1", "a", true, osnovno(cmProbe(312), cmProbe(355)))
	vSkinut := ocitanjeVerzija(t, "v3", "v1", "b", false, osnovno(cmProbe(355), nil))
	if got := ocitanjeNaPovrsini([]ledger.Version{vSkinut, vDelPomak, v0Pomak}, func(ledger.Version, models.Reading) bool { return false }); got.VersionID != "v2" {
		t.Errorf("skidanje pomaka bez traga: %+v", got)
	}
	if got := ocitanjeNaPovrsini([]ledger.Version{vSkinut, vDelPomak, v0Pomak}, func(ledger.Version, models.Reading) bool { return true }); got.VersionID != "v3" {
		t.Errorf("ručni upis vrijednosti uređaja s tragom: %+v", got)
	}

	// Istodobno preuzimanje istog sata bez prethodne verzije (Supersedes == "") ne vraća obrisano
	vPreuz := ocitanjeVerzija(t, "v3", "", "b", false, osnovno(cmProbe(355), nil))
	if got := ocitanjeNaPovrsini([]ledger.Version{vPreuz, vDel, v0}, nil); got.VersionID != "v2" {
		t.Errorf("istodobno preuzimanje obrisanog sata: %+v", got)
	}

	// Nedostaje prethodna verzija (sažeta prije dolaska brisanja ili pražnjenja)
	if got := ocitanjeNaPovrsini([]ledger.Version{vB1, vDel}, nil); got.VersionID != "v2" {
		t.Errorf("bez v0, brisanje + dodani pomak: %+v", got)
	}
	if got := ocitanjeNaPovrsini([]ledger.Version{vSkinut, vDelPomak}, nil); got.VersionID != "v2" {
		t.Errorf("bez v0, brisanje + skinut pomak: %+v", got)
	}
	vPrazno := ocitanjeVerzija(t, "v2", "v1", "a", false, osnovno(nil, nil))
	if got := ocitanjeNaPovrsini([]ledger.Version{vB1, vPrazno}, nil); got.VersionID != "v2" {
		t.Errorf("bez v0, pražnjenje + dodani pomak: %+v", got)
	}
	if got := ocitanjeNaPovrsini([]ledger.Version{vCovjek, vPrazno}, nil); got.VersionID != "v3" {
		t.Errorf("bez v0, pražnjenje + ručni upis: %+v", got)
	}

	// Pražnjenje nizvodnog vodostaja (Level2Cm -> nil) ne vraća automatski ispravak glavnog
	saNiz := osnovno(cmProbe(120), nil)
	saNiz.Level2Cm = cmProbe(-1300)
	bezNiz := osnovno(cmProbe(120), nil)
	isprSaNiz := osnovno(cmProbe(80), cmProbe(120))
	isprSaNiz.Level2Cm = cmProbe(-1300)
	n0 := ocitanjeVerzija(t, "v1", "", "a", false, saNiz)
	nPraz := ocitanjeVerzija(t, "v2", "v1", "a", false, bezNiz)
	nAuto := ocitanjeVerzija(t, "v3", "v1", "b", false, isprSaNiz)
	if got := ocitanjeNaPovrsini([]ledger.Version{nAuto, nPraz, n0}, nil); got.VersionID != "v2" {
		t.Errorf("pražnjenje nizvodnog: %+v", got)
	}

	// Svi noviji zapisi preskočeni: na kraju ostaje najstarije uklanjanje (kraj petlje)
	vPrazPoc := ocitanjeVerzija(t, "v1", "", "a", false, osnovno(nil, nil))
	vAutoIza := ocitanjeVerzija(t, "v2", "v0", "b", false, osnovno(cmProbe(313), cmProbe(355)))
	if got := ocitanjeNaPovrsini([]ledger.Version{vAutoIza, vPrazPoc}, nil); got.VersionID != "v1" {
		t.Errorf("kraj petlje: %+v", got)
	}
}

// TestOcitanjeTragCovjekaRazlikujeOdSkidanjaPomaka provjerava da stvarni upis
// vrijednosti uređaja u obrascu ostavlja trag koji pobjeđuje starije brisanje
// u oba redoslijeda razmjene, dok automatsko skidanje pomaka ne pobjeđuje.
func TestOcitanjeTragCovjekaRazlikujeOdSkidanjaPomaka(t *testing.T) {
	ctx := context.Background()
	kad := time.Date(2026, 6, 4, 9, 0, 0, 0, models.Zagreb)
	for _, rucniUpis := range []bool{true, false} {
		for _, prvoA := range []bool{true, false} {
			ime := "automatsko skidanje"
			if rucniUpis {
				ime = "ručni upis vrijednosti uređaja"
			}
			if prvoA {
				ime += " a->b"
			} else {
				ime += " b->a"
			}
			t.Run(ime, func(t *testing.T) {
				ca, cb := noviCvorZaRazmjenu(t, "a"), noviCvorZaRazmjenu(t, "b")
				letva := letvaUPodrucju(t, ca, "letva-trag-pomak")
				ra, rb := NewReadingRepository(ca.db, ca.rec), NewReadingRepository(cb.db, cb.rec)
				id := uuid.New()
				if err := ra.Create(ctx, &models.Reading{
					ID: id, StationID: letva.ID.String(), MeasuredAt: kad,
					LevelCm: cmProbe(312), SirovoCm: cmProbe(355),
					Source: models.ReadingSourceImport, Origin: "hdv.voda.hr",
				}); err != nil {
					t.Fatal(err)
				}
				ca.razmijeniProbe(t, cb)

				if err := ra.Delete(ctx, id); err != nil {
					t.Fatal(err)
				}
				time.Sleep(2 * time.Millisecond)
				if rucniUpis {
					rd := ocitanjeProbe(t, rb, id)
					rd.LevelCm, rd.SirovoCm = cmProbe(355), nil
					if err := rb.Update(ctx, rd); err != nil {
						t.Fatal(err)
					}
				} else {
					if err := rb.IspraviTelemetriju(ctx, []models.IspravljenoOcitanje{{ID: id, LevelCm: 355}}, nil); err != nil {
						t.Fatal(err)
					}
				}

				vB, err := rb.rec.Latest(ctx, EntityReadings, id.String())
				if err != nil {
					t.Fatal(err)
				}
				if prvoA {
					ca.razmijeniProbe(t, cb)
					cb.razmijeniProbe(t, ca)
				} else {
					cb.razmijeniProbe(t, ca)
					ca.razmijeniProbe(t, cb)
				}

				tx, err := ca.db.BeginTx(ctx, nil)
				if err != nil {
					t.Fatal(err)
				}
				if na, err := VerzijaNaPovrsiniTx(ctx, tx, *vB); err != nil || na != rucniUpis {
					t.Errorf("VerzijaNaPovrsiniTx za vB: na=%v err=%v, želim %v", na, err, rucniUpis)
				}
				_ = tx.Rollback()

				for naziv, repo := range map[string]*ReadingRepository{"a": ra, "b": rb} {
					got := ocitanjeProbe(t, repo, id)
					if rucniUpis {
						if got == nil || got.LevelCm == nil || *got.LevelCm != 355 || got.SirovoCm != nil {
							t.Errorf("%s: ručni upis 355 izgubljen: %+v", naziv, got)
						}
					} else if got != nil {
						t.Errorf("%s: automatsko skidanje vratilo obrisano očitanje: %+v", naziv, got)
					}
				}
			})
		}
	}
}

// TestOcitanjeSazimanjeIPostojecaIPovrsina provjerava da sažimanje knjige ne
// briše brisanje ni pražnjenje iza kojeg stoji noviji automatski ispravak, da
// Postojeca i dalje pamti obrisani sat, da VerzijaNaPovrsiniTx štiti
// ispražnjenu verziju i da IspraviTelemetriju preskače ispražnjeno očitanje.
func TestOcitanjeSazimanjeIPostojecaIPovrsina(t *testing.T) {
	ctx := context.Background()
	ca, cb := noviCvorZaRazmjenu(t, "a"), noviCvorZaRazmjenu(t, "b")
	letva := letvaUPodrucju(t, ca, "letva-sazmi-ocit")
	ra, rb := NewReadingRepository(ca.db, ca.rec), NewReadingRepository(cb.db, cb.rec)
	satBris := time.Date(2026, 6, 4, 8, 0, 0, 0, time.UTC)
	satPraz := satBris.Add(time.Hour)
	satNiz := satBris.Add(2 * time.Hour)
	satNorm := satBris.Add(3 * time.Hour)
	kisa := 5.0

	idBris, idPraz, idNiz, idNorm := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, rd := range []*models.Reading{
		{ID: idBris, StationID: letva.ID.String(), MeasuredAt: satBris, LevelCm: cmProbe(355), Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"},
		{ID: idPraz, StationID: letva.ID.String(), MeasuredAt: satPraz, LevelCm: cmProbe(355), RainMm: &kisa, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"},
		{ID: idNiz, StationID: letva.ID.String(), MeasuredAt: satNiz, LevelCm: cmProbe(120), Level2Cm: cmProbe(-1300), Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"},
		{ID: idNorm, StationID: letva.ID.String(), MeasuredAt: satNorm, LevelCm: cmProbe(355), Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"},
	} {
		if err := ra.Create(ctx, rd); err != nil {
			t.Fatal(err)
		}
	}
	ca.razmijeniProbe(t, cb)

	// A briše satBris i uklanjanjem kvarova prazni satPraz i nizvodni satNiz.
	if err := ra.Delete(ctx, idBris); err != nil {
		t.Fatal(err)
	}
	pravila := []PraviloKvara{{Letva: letva.Code, Od: satPraz, Do: satPraz}}
	if _, err := ra.UkloniKvarove(ctx, pravila, podrijetlaProbe, satNorm.AddDate(0, 0, 5), true); err != nil {
		t.Fatal(err)
	}
	vPraz, err := ra.rec.Latest(ctx, EntityReadings, idPraz.String())
	if err != nil {
		t.Fatal(err)
	}

	// B prije razmjene automatski ispravlja sva četiri sata.
	time.Sleep(2 * time.Millisecond)
	if err := rb.IspraviTelemetriju(ctx, []models.IspravljenoOcitanje{
		{ID: idBris, LevelCm: 313, SirovoCm: cmProbe(355), PomakCm: -42},
		{ID: idPraz, LevelCm: 313, SirovoCm: cmProbe(355), PomakCm: -42},
		{ID: idNiz, LevelCm: 80, SirovoCm: cmProbe(120), PomakCm: -40},
		{ID: idNorm, LevelCm: 313, SirovoCm: cmProbe(355), PomakCm: -42},
	}, nil); err != nil {
		t.Fatal(err)
	}
	vAutoPraz, err := rb.rec.Latest(ctx, EntityReadings, idPraz.String())
	if err != nil {
		t.Fatal(err)
	}

	cb.razmijeniProbe(t, ca)
	ca.razmijeniProbe(t, cb)

	// Postojeca na oba čvora i dalje zna da je satBris obrisan.
	for ime, c := range map[string]*cvorZaRazmjenu{"a": ca, "b": cb} {
		sp := NewJavniSpremiste(c.db, NewReadingRepository(c.db, c.rec))
		ima, err := sp.Postojeca(ctx, letva.ID.String(), satBris.Add(-time.Minute), satBris.Add(time.Minute))
		if err != nil || !ima[satBris.Unix()] {
			t.Errorf("%s: Postojeca bez obrisanog sata: %v (%v)", ime, ima, err)
		}
	}

	// VerzijaNaPovrsiniTx: na satPraz na površini stoji ispražnjena verzija, a ne automatski ispravak.
	tx, err := ca.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if na, err := VerzijaNaPovrsiniTx(ctx, tx, *vPraz); err != nil || !na {
		t.Errorf("ispražnjena verzija mora biti na površini: na=%v err=%v", na, err)
	}
	if na, err := VerzijaNaPovrsiniTx(ctx, tx, *vAutoPraz); err != nil || na {
		t.Errorf("preskočeni automatski ispravak ne smije biti na površini: na=%v err=%v", na, err)
	}
	_ = tx.Rollback()

	// IspraviTelemetriju izravno nad ispražnjenim očitanjem (i bez traga) ne smije vratiti vodostaj.
	if _, err := ca.db.Exec(`DELETE FROM odbacena_ocitanja WHERE kad = ?`, satPraz.UTC()); err != nil {
		t.Fatal(err)
	}
	if err := ra.IspraviTelemetriju(ctx, []models.IspravljenoOcitanje{{ID: idPraz, LevelCm: 313, SirovoCm: cmProbe(355), PomakCm: -42}}, nil); err != nil {
		t.Fatal(err)
	}
	if rd := ocitanjeProbe(t, ra, idPraz); rd == nil || rd.LevelCm != nil {
		t.Errorf("IspraviTelemetriju upisao vodostaj na ispražnjeno očitanje: %+v", rd)
	}

	// Sažimanje knjige: čuva sporna tri očitanja, a sažima normalno; nakon obnove površine stanje ostaje isto.
	rok := time.Now().Add(time.Hour)
	zaSaz, err := ZaSazimanje(ctx, ca.db, ca.rec, rok)
	if err != nil {
		t.Fatal(err)
	}
	sazeto, err := SazmiKnjigu(ctx, ca.db, ca.rec, rok)
	if err != nil {
		t.Fatal(err)
	}
	if int(sazeto) != zaSaz || sazeto == 0 {
		t.Errorf("sažeto %d, a ZaSazimanje reklo %d", sazeto, zaSaz)
	}
	if _, err := ObnoviPovrsinu(ctx, ca.db, ca.rec); err != nil {
		t.Fatal(err)
	}
	if rd := ocitanjeProbe(t, ra, idBris); rd != nil {
		t.Errorf("nakon sažimanja i obnove obrisano očitanje se vratilo: %+v", rd)
	}
	if rd := ocitanjeProbe(t, ra, idPraz); rd == nil || rd.LevelCm != nil {
		t.Errorf("nakon sažimanja i obnove ispražnjeno očitanje se vratilo: %+v", rd)
	}
	if rd := ocitanjeProbe(t, ra, idNiz); rd == nil || rd.Level2Cm != nil {
		t.Errorf("nakon sažimanja i obnove nizvodni vodostaj se vratio: %+v", rd)
	}
	if rd := ocitanjeProbe(t, ra, idNorm); rd == nil || rd.LevelCm == nil || *rd.LevelCm != 313 {
		t.Errorf("normalno očitanje nakon sažimanja: %+v", rd)
	}
}

// TestOcitanjePovrsinaGreskeIRubovi pokriva grane grešaka i rubne slučajeve
// novih pomoćnih funkcija.
func TestOcitanjePovrsinaGreskeIRubovi(t *testing.T) {
	ctx := context.Background()
	c := noviCvorZaRazmjenu(t, "a")
	letva := letvaUPodrucju(t, c, "letva-rubovi")
	repo := NewReadingRepository(c.db, c.rec)

	// Zapis kojeg nema u knjizi vraća ErrNoVersion.
	nema := ledger.Version{VersionID: "v1", Entity: EntityReadings, EntityID: uuid.NewString()}
	if _, _, err := verzijaOcitanjaZaPovrsinu(ctx, c.rec, nema); !errors.Is(err, ledger.ErrNoVersion) {
		t.Errorf("nema verzije: %v", err)
	}

	// Samo verzija s tuđom oznakom u sadržaju -> primijeni=false, bez greške.
	tudjiID := uuid.New()
	rd := models.Reading{ID: uuid.New(), StationID: letva.ID.String(), MeasuredAt: time.Now().UTC(), LevelCm: cmProbe(200),
		Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}
	vidTudji, err := c.rec.Record(ctx, c.db, EntityReadings, tudjiID.String(), rd)
	if err != nil {
		t.Fatal(err)
	}
	if _, ide, err := verzijaOcitanjaZaPovrsinu(ctx, c.rec, ledger.Version{VersionID: vidTudji, Entity: EntityReadings, EntityID: tudjiID.String()}); err != nil || ide {
		t.Errorf("tuđa oznaka: ide=%v err=%v", ide, err)
	}

	// Prekinut kontekst javlja greške iz History, ocitanjaZaCuvanje i dodajSpornaBrisanja.
	otkazan, otkazi := context.WithCancel(ctx)
	otkazi()
	if _, _, err := verzijaOcitanjaZaPovrsinu(otkazan, c.rec, nema); err == nil {
		t.Error("verzijaOcitanjaZaPovrsinu s prekinutim kontekstom nije javila grešku")
	}
	if _, err := ocitanjaZaCuvanje(otkazan, c.db); err == nil {
		t.Error("ocitanjaZaCuvanje s prekinutim kontekstom nije javila grešku")
	}
	sp := NewJavniSpremiste(c.db, repo)
	if err := sp.dodajSpornaBrisanja(otkazan, []spornoBrisanje{{id: uuid.NewString(), kad: time.Now()}}, map[int64]bool{}); err == nil {
		t.Error("dodajSpornaBrisanja s prekinutim kontekstom nije javila grešku")
	}

	// imaTragCovjekaRec i imaTragCovjekaQ: nil, prekinut kontekst, pogrešan čvor i vraćen trag.
	if imaTragCovjekaRec(ctx, nil)(ledger.Version{}, rd) {
		t.Error("nil recorder")
	}
	if imaTragCovjekaQ(ctx, nil)(ledger.Version{}, rd) {
		t.Error("nil baza")
	}
	if imaTragCovjekaRec(otkazan, c.rec)(ledger.Version{VersionID: "z", NodeID: "a"}, rd) {
		t.Error("prekinut kontekst za trag")
	}
	if verzijaTragaNosiBroj([]ledger.Version{{VersionID: "v1", NodeID: "b", Payload: []byte(`{}`)}}, "a", "v2", rd.ID.String(), 200) {
		t.Error("tuđi čvor")
	}
	if sadrzajTragaNosiBroj([]byte(`nije-json`), rd.ID.String(), 200) {
		t.Error("nevaljan JSON traga")
	}

	// cuvaSeOcitanje na zapisu s manje od 2 verzije i s prekinutim kontekstom.
	if cuvaj, err := cuvaSeOcitanje(ctx, c.db, uuid.NewString()); err != nil || cuvaj {
		t.Errorf("prazan zapis: cuvaj=%v err=%v", cuvaj, err)
	}
	if _, err := cuvaSeOcitanje(otkazan, c.db, uuid.NewString()); err == nil {
		t.Error("cuvaSeOcitanje s prekinutim kontekstom")
	}
	// ocitanjaZaCuvanje kad cuvaSeOcitanje vrati grešku (redak u readings s level_cm NULL i >1 verzija, pa greška pri čitanju povijesti).
	idK := uuid.New()
	if err := repo.Create(ctx, &models.Reading{ID: idK, StationID: letva.ID.String(), MeasuredAt: time.Now().UTC(), LevelCm: cmProbe(200),
		Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}); err != nil {
		t.Fatal(err)
	}
	rdK := ocitanjeProbe(t, repo, idK)
	rdK.LevelCm = nil
	if err := repo.Update(ctx, rdK); err != nil {
		t.Fatal(err)
	}
	if _, err := c.db.Exec(`UPDATE record_versions SET created_at = 123 WHERE entity = ? AND entity_id = ?`, EntityReadings, idK.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := ocitanjaZaCuvanje(ctx, c.db); err == nil {
		t.Error("ocitanjaZaCuvanje nije javila grešku nečitljivog vremena u povijesti")
	}

	// prihvatiObrisanoPreuzeto s greškom čitanja (Scan na zatvorenom rezultatu).
	rows, err := c.db.Query(`SELECT 1`)
	if err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if err := prihvatiObrisanoPreuzeto(rows, time.Time{}, time.Time{}, map[int64]bool{}, nil); err == nil {
		t.Error("prihvatiObrisanoPreuzeto na zatvorenim redovima")
	}

	// ostalaVerzijaNaPovrsini i zadnjaVerzijaNaPovrsini za opći entitet (npr. letvu): živa, prazna povijest i greška.
	vLetva, err := c.rec.Latest(ctx, EntityStations, letva.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	txL, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if na, err := VerzijaNaPovrsiniTx(ctx, txL, *vLetva); err != nil || !na {
		t.Errorf("ostalaVerzijaNaPovrsini za letvu: na=%v err=%v", na, err)
	}
	if na, err := VerzijaNaPovrsiniTx(ctx, txL, ledger.Version{Entity: EntityStations, EntityID: "nema", VersionID: "v0"}); err != nil || na {
		t.Errorf("zadnjaVerzijaNaPovrsini za nepostojeću letvu: na=%v err=%v", na, err)
	}
	if _, err := VerzijaNaPovrsiniTx(otkazan, txL, *vLetva); err == nil {
		t.Error("zadnjaVerzijaNaPovrsini s prekinutim kontekstom")
	}
	_ = txL.Rollback()
}
