package repository

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"

	"github.com/google/uuid"
)

// Vodostaj upisan kao kota na izmišljenoj akumulaciji Jezerce. Kota nule je
// 210,00 m n. J. m., pa je kota 216,38 vodostaj 638 cm.

var kadJezerce = time.Date(2026, 11, 20, 7, 0, 0, 0, models.Zagreb)

func jezerceNa(t *testing.T, c *cvor, uredi ...func(*models.Station)) *models.Station {
	t.Helper()
	st := &models.Station{Code: "jezerce", Name: "Jezerce", AkumulacijaRetencija: true,
		Prep: models.Threshold{Cm: cmPreko(21700)}, Regular: models.Threshold{Cm: cmPreko(21800)}}
	for _, f := range uredi {
		f(st)
	}
	nuzno(t, NewStationRepository(c.db, c.rec).CreateStationOnSection(ctxRaz, st, ""))
	return st
}

func nulaTrst(kota *float64) func(*models.Station) {
	return func(s *models.Station) { s.ZeroDatum, s.ZeroDatumSystem = kota, models.ZeroDatumSystemOld }
}

func kotaNule(v float64) *float64 { return &v }

// izmijeniLetvuNa mijenja letvu kao obrazac: pročita je, promijeni i upiše
func izmijeniLetvuNa(t *testing.T, c *cvor, id uuid.UUID, uredi func(*models.Station)) {
	t.Helper()
	repo := NewStationRepository(c.db, c.rec)
	st, err := repo.GetStationByID(ctxRaz, id)
	nuzno(t, err)
	uredi(st)
	nuzno(t, repo.UpdateStation(ctxRaz, st))
}

func ocitanjeJezerca(t *testing.T, c *cvor, letva uuid.UUID, cm int, uredi ...func(*models.Reading)) *models.Reading {
	t.Helper()
	rd := &models.Reading{StationID: letva.String(), MeasuredAt: kadJezerce, LevelCm: &cm, Jedinica: models.JedinicaM,
		Source: models.ReadingSourceManual, Origin: models.ReadingOriginGoCOP}
	for _, f := range uredi {
		f(rd)
	}
	nuzno(t, NewReadingRepository(c.db, c.rec).Create(ctxRaz, rd))
	return rd
}

// provjeriVodostaj uspoređuje što stoji na površini i što u knjizi
func provjeriVodostaj(t *testing.T, opis string, c *cvor, id uuid.UUID, povrsina, knjiga int, stadij bool) {
	t.Helper()
	rd, err := getReadingTx(ctxRaz, c.db, id.String())
	nuzno(t, err)
	if rd == nil || rd.LevelCm == nil {
		t.Fatalf("%s: očitanja nema na površini", opis)
	}
	if *rd.LevelCm != povrsina || rd.VodostajZaStadij() != stadij {
		t.Errorf("%s: na površini %d (stadij %v), a treba %d (%v)", opis, *rd.LevelCm, rd.VodostajZaStadij(), povrsina, stadij)
	}
	v, err := c.rec.Latest(ctxRaz, EntityReadings, id.String())
	nuzno(t, err)
	var u models.Reading
	nuzno(t, json.Unmarshal(v.Payload, &u))
	if u.LevelCm == nil || *u.LevelCm != knjiga {
		t.Errorf("%s: u knjizi %s, a treba %d", opis, v.Payload, knjiga)
	}
}

// Kota nule se upiše, promijeni, makne i vrati: u knjizi stoji uvijek ista
// kota, a na površini vodostaj po trenutnoj nuli. Nova verzija očitanja ne
// nastaje ni jednom.
func TestKotaSePreracunaKadSeUpiseNula(t *testing.T) {
	c := noviCvor(t, "cop-proba-a")
	st := jezerceNa(t, c)
	rd := ocitanjeJezerca(t, c, st.ID, 21638)
	provjeriVodostaj(t, "bez nule", c, rd.ID, 21638, 21638, true)
	for _, korak := range []struct {
		opis     string
		nula     *float64
		povrsina int
	}{
		{"upisana nula", kotaNule(210), 638},
		{"ista nula još jednom", kotaNule(210), 638},
		{"ispravljena nula", kotaNule(210.5), 588},
		{"kriva nula", kotaNule(110), 21638},
		{"maknuta nula", nil, 21638},
		{"privremena nula", kotaNule(0), 21638},
		{"vraćena nula", kotaNule(210), 638},
	} {
		izmijeniLetvuNa(t, c, st.ID, nulaTrst(korak.nula))
		provjeriVodostaj(t, korak.opis, c, rd.ID, korak.povrsina, 21638, korak.povrsina < 5000 || korak.nula == nil || *korak.nula == 0)
	}
	if n := verzijaZapisa(t, c.db, EntityReadings, rd.ID.String()); n != 1 {
		t.Errorf("očitanje ima %d verzija, a mijenjala se samo letva", n)
	}
}

// Očitanje upisano u cm na letvi s nulom ostaje isti broj i kad se nula
// poslije promijeni.
func TestVodostajUCmNePratiNulu(t *testing.T) {
	c := noviCvor(t, "cop-proba-a")
	st := jezerceNa(t, c, nulaTrst(kotaNule(210)))
	rd := ocitanjeJezerca(t, c, st.ID, 638)
	izmijeniLetvuNa(t, c, st.ID, nulaTrst(kotaNule(211)))
	provjeriVodostaj(t, "nova nula", c, rd.ID, 638, 638, true)
	izmijeniLetvuNa(t, c, st.ID, nulaTrst(nil))
	provjeriVodostaj(t, "bez nule", c, rd.ID, 638, 638, true)
}

// Isti skup verzija daje istu površinu kojim god redom stigao, a tako ostaje
// i poslije ponovnog pokretanja.
func TestKotaIstaKojimGodRedomStigla(t *testing.T) {
	a := noviCvor(t, "cop-proba-a")
	st := jezerceNa(t, a)
	kota := ocitanjeJezerca(t, a, st.ID, 21638)
	izmijeniLetvuNa(t, a, st.ID, nulaTrst(kotaNule(210)))
	uCm := ocitanjeJezerca(t, a, st.ID, 702, func(r *models.Reading) {
		r.MeasuredAt, r.Jedinica = kadJezerce.Add(24*time.Hour), models.JedinicaCm
	})
	verzije, err := a.rec.Since(ctxRaz, "", 0)
	nuzno(t, err)
	verzije = slices.DeleteFunc(verzije, func(v ledger.Version) bool {
		return v.Entity != EntityReadings && v.Entity != EntityStations || v.EntityID != st.ID.String() && v.EntityID != kota.ID.String() && v.EntityID != uCm.ID.String()
	})
	if len(verzije) != 4 {
		t.Fatalf("%d verzija, a treba 4", len(verzije))
	}
	naopako := slices.Clone(verzije)
	slices.Reverse(naopako)
	for opis, red := range map[string][]ledger.Version{"redom": verzije, "naopako": naopako} {
		b := noviCvor(t, "cop-proba-b")
		for _, v := range red { // svaka svojim paketom
			_, err := b.rec.Apply(ctxRaz, []ledger.Version{v})
			nuzno(t, err)
			nuzno(t, ApplyVersions(ctxRaz, b.db, b.rec, []ledger.Version{v}))
		}
		for _, kad := range []string{"", ", poslije pokretanja"} {
			provjeriVodostaj(t, opis+kad, b, kota.ID, 638, 21638, true)
			provjeriVodostaj(t, opis+kad+", u cm", b, uCm.ID, 702, 702, true)
			_, err := ReplaySurface(ctxRaz, b.db, b.rec)
			nuzno(t, err)
			_, err = ObnoviPovrsinu(ctxRaz, b.db, b.rec)
			nuzno(t, err)
		}
		if n := verzijaZapisa(t, b.db, EntityReadings, kota.ID.String()); n != 1 {
			t.Errorf("%s: primatelj je stvorio verziju očitanja, ima ih %d", opis, n)
		}
	}
}

// Izmjena očitanja koja vodostaj ne dira ostavlja u knjizi upisanu kotu, a
// promijenjen vodostaj je zamijeni.
func TestIzmjenaOcitanjaSKotom(t *testing.T) {
	c := noviCvor(t, "cop-proba-a")
	st := jezerceNa(t, c)
	rd := ocitanjeJezerca(t, c, st.ID, 21638)
	izmijeniLetvuNa(t, c, st.ID, nulaTrst(kotaNule(210)))
	repo := NewReadingRepository(c.db, c.rec)
	izmijeni := func(cm int, jedinica string) {
		t.Helper()
		nuzno(t, repo.Update(ctxRaz, &models.Reading{ID: rd.ID, StationID: st.ID.String(), MeasuredAt: kadJezerce, LevelCm: &cm,
			Jedinica: jedinica, Note: "led uz obalu", Source: models.ReadingSourceManual}))
	}
	izmijeni(638, "")
	provjeriVodostaj(t, "samo bilješka", c, rd.ID, 638, 21638, true)
	izmijeni(638, models.JedinicaM)
	provjeriVodostaj(t, "ista kota", c, rd.ID, 638, 21638, true)
	izmijeni(638, models.JedinicaCm)
	provjeriVodostaj(t, "odabrani centimetri", c, rd.ID, 638, 638, true)
	izmijeni(690, models.JedinicaCm)
	provjeriVodostaj(t, "ispravljen vodostaj", c, rd.ID, 690, 690, true)
	izmijeniLetvuNa(t, c, st.ID, nulaTrst(kotaNule(211)))
	provjeriVodostaj(t, "ispravljen vodostaj uz novu nulu", c, rd.ID, 690, 690, true)
	if j, err := repo.ZadnjaJedinica(ctxRaz, st.ID.String()); err != nil || j != models.JedinicaCm {
		t.Errorf("zadnja jedinica %q, %v", j, err)
	}
}

// Ispravak na starijem računalu promijeni vodostaj u cm: kota od prije više
// ne vrijedi ni kad se slaže s istim vodostajem.
func TestPrimljenVodostajZamijeniKotu(t *testing.T) {
	c := noviCvor(t, "cop-proba-a")
	st := jezerceNa(t, c)
	rd := ocitanjeJezerca(t, c, st.ID, 21638)
	izmijeniLetvuNa(t, c, st.ID, nulaTrst(kotaNule(210)))
	drugi := noviCvor(t, "cop-proba-b")
	posalji(t, c, drugi)
	kanal := readingChannel(ctxRaz, drugi.db, rd)
	_, err := drugi.rec.RecordIn(ctxRaz, drugi.db, kanal, EntityReadings, rd.ID.String(),
		ocitanjeStarijegCvora{ID: rd.ID, StationID: st.ID.String(), MeasuredAt: kadJezerce, LevelCm: cmPreko(638), Source: models.ReadingSourceManual})
	nuzno(t, err)
	posalji(t, drugi, c)
	izmijeniLetvuNa(t, c, st.ID, nulaTrst(kotaNule(211)))
	provjeriVodostaj(t, "nova nula", c, rd.ID, 638, 638, true)
}

// Letva koja kotu ne vodi: kota stigla sa starijeg računala vidi se kao kota,
// ali ne diže stadij; ni 3000 cm granica uvoza se ne mijenja.
func TestKotaNaObicnojLetviNeDizeStadij(t *testing.T) {
	c := noviCvor(t, "cop-proba-a")
	st := jezerceNa(t, c, func(s *models.Station) {
		s.AkumulacijaRetencija, s.Prep, s.Regular = false, models.Threshold{Cm: cmPreko(300)}, models.Threshold{}
	})
	rd := ocitanjeJezerca(t, c, st.ID, 21638)
	provjeriVodostaj(t, "obična letva", c, rd.ID, 21638, 21638, false)
	izmijeniLetvuNa(t, c, st.ID, func(s *models.Station) { s.AkumulacijaRetencija = true })
	provjeriVodostaj(t, "označena kao akumulacija", c, rd.ID, 21638, 21638, true)
	repo := NewReadingRepository(c.db, c.rec)
	nuzno(t, NewStationRepository(c.db, c.rec).UpdateStation(ctxRaz, func() *models.Station {
		s, err := NewStationRepository(c.db, c.rec).GetStationByID(ctxRaz, st.ID)
		nuzno(t, err)
		s.AkumulacijaRetencija = false
		return s
	}()))
	n, err := repo.ImportBatch(ctxRaz, []models.Reading{{ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: kadJezerce.Add(time.Hour),
		LevelCm: cmPreko(21638), Source: models.ReadingSourceImport, Origin: "proba"}})
	if err != nil || n != 0 {
		t.Errorf("uvoz je na običnu letvu upisao 21638 cm: %d, %v", n, err)
	}
}

// Pragovi upisani kao kota u knjizi ostaju kota, a letva ih daje na letvi čim
// ima nulu; izmjena drugog podatka letve ih ne prepisuje preračunatima.
func TestPragoviKaoKotaUKnjizi(t *testing.T) {
	c := noviCvor(t, "cop-proba-a")
	st := jezerceNa(t, c)
	izmijeniLetvuNa(t, c, st.ID, nulaTrst(kotaNule(210)))
	izmijeniLetvuNa(t, c, st.ID, func(s *models.Station) { s.Notes = "čuvar javlja u 7 h" })
	drugi := noviCvor(t, "cop-proba-b")
	posalji(t, c, drugi)
	for _, cv := range []*cvor{c, drugi} {
		s, err := NewStationRepository(cv.db, cv.rec).GetStationByID(ctxRaz, st.ID)
		nuzno(t, err)
		if *s.Prep.Cm != 700 || *s.Prep.UKnjizi() != 21700 || s.CalculateDefensePhase(810) != models.PhaseRegular || !s.AkumulacijaRetencija {
			t.Errorf("%s: prag %d (u knjizi %d), oznaka %v", cv.ime, *s.Prep.Cm, *s.Prep.UKnjizi(), s.AkumulacijaRetencija)
		}
	}
	v, err := c.rec.Latest(ctxRaz, EntityStations, st.ID.String())
	nuzno(t, err)
	var u models.Station
	nuzno(t, json.Unmarshal(v.Payload, &u))
	if *u.Prep.Cm != 21700 || *u.Regular.Cm != 21800 {
		t.Errorf("u knjizi su pragovi %d i %d", *u.Prep.Cm, *u.Regular.Cm)
	}
	ocitanjeJezerca(t, c, st.ID, 705)
	iznad, err := NewReadingRepository(c.db, c.rec).LetveIznadPragaOd(ctxRaz, kadJezerce.Add(-time.Hour))
	if err != nil || !iznad[st.ID.String()] {
		t.Errorf("letva na 705 cm nije iznad praga 217,00 m n. J. m.: %v, %v", iznad, err)
	}
}

// Preko objekta: kota ide na letvu objekta, a prikaz objekta zna da je kota.
func TestKotaPrekoObjekta(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	_, err := o.db.Exec(`UPDATE stations SET akumulacija_retencija = 1 WHERE id = ?`, o.gornja)
	nuzno(t, err)
	rd := ocitanjeObjekta(o.ustava, cmPreko(21638), cmPreko(120))
	rd.Jedinica = models.JedinicaM
	nuzno(t, o.repo.Create(ctxRaz, rd))
	letva := o.naPovrsini(t, idPrekoObjekta(rd.ID, prvaStrana))
	if !letva.JeKota() || !letva.VodostajZaStadij() || letva.Jedinica != models.JedinicaM {
		t.Errorf("očitanje letve: %s, jedinica %q", letva.VodostajTekst(), letva.Jedinica)
	}
	if objekt := o.naPovrsini(t, rd.ID); objekt.LevelCm != nil || objekt.Jedinica != "" {
		t.Errorf("na objektu ne smije ostati ni vodostaj ni jedinica: %+v", objekt)
	}
	prikaz, err := o.repo.Get(ctxRaz, rd.ID)
	nuzno(t, err)
	if prikaz.VodostajTekst() != "216,38 m n. J. m." || prikaz.Jedinica != models.JedinicaM {
		t.Errorf("prikaz objekta: %q", prikaz.VodostajTekst())
	}
	list, err := NewVodocuvarRepository(o.db, o.rec).OcitanjaDana(ctxRaz, rd.UserID, kadPreko)
	if err != nil || len(list) != 1 || !list[0].Kota || list[0].Kota2 {
		t.Errorf("dnevni list ne zna da je kota: %+v, %v", list, err)
	}

	// letva dobije nulu, a na objektu se promijeni samo drugi vodostaj
	_, err = o.db.Exec(`UPDATE stations SET zero_datum = 210, zero_datum_system = 'TRST' WHERE id = ?`, o.gornja)
	nuzno(t, err)
	tx, err := o.db.Begin()
	nuzno(t, err)
	nuzno(t, preracunajOcitanja(ctxRaz, tx, o.gornja))
	nuzno(t, tx.Commit())
	prikaz, err = o.repo.Get(ctxRaz, rd.ID)
	nuzno(t, err)
	if prikaz.VodostajTekst() != "638 cm" {
		t.Fatalf("prikaz objekta s nulom: %q", prikaz.VodostajTekst())
	}
	izmjena := *prikaz
	izmjena.KotaCm, izmjena.Level2Cm = nil, cmPreko(125) // obrazac kotu ne zna
	nuzno(t, o.repo.Update(ctxRaz, &izmjena))
	letva = o.naPovrsini(t, letva.ID)
	if u := letva.ZaKnjigu(); *letva.LevelCm != 638 || *u.LevelCm != 21638 {
		t.Errorf("izmjena druge strane: na letvi %d, u knjizi %d", *letva.LevelCm, *u.LevelCm)
	}
}

// Ispravak preuzetog očitanja zamijeni i kotu uvezenu iz tablice, a izmjena
// koja vodostaj ne dira je ostavi.
func TestIspravakUvezeneKote(t *testing.T) {
	c := noviCvor(t, "cop-proba-a")
	st := jezerceNa(t, c, nulaTrst(kotaNule(210)))
	repo := NewReadingRepository(c.db, c.rec)
	rd := ocitanjeJezerca(t, c, st.ID, 21638, func(r *models.Reading) { r.Source = models.ReadingSourceImport })
	for _, k := range []struct {
		cm, knjiga int
		jedinica   string
	}{{638, 21638, models.JedinicaM}, {640, 640, models.JedinicaCm}} {
		nuzno(t, repo.IspraviTelemetriju(ctxRaz, []models.IspravljenoOcitanje{{ID: rd.ID, LevelCm: k.cm, SirovoCm: cmPreko(638)}}, nil))
		provjeriVodostaj(t, "ispravak", c, rd.ID, k.cm, k.knjiga, true)
		provjeriJedinicu(t, "ispravak", c, rd.ID, k.jedinica)
	}
}

func provjeriJedinicu(t *testing.T, opis string, c *cvor, id uuid.UUID, jedinica string) {
	t.Helper()
	rd, err := getReadingTx(ctxRaz, c.db, id.String())
	nuzno(t, err)
	if rd.Jedinica != jedinica {
		t.Errorf("%s: jedinica %q, a treba %q", opis, rd.Jedinica, jedinica)
	}
}

// Ispravak preuzetih očitanja zamijeni upisanu kotu vodostajem u cm, a
// vraćanje ispravka vrati kotu, imala letva kotu nule ili ne.
func TestVracanjeIspravkaVratiKotu(t *testing.T) {
	for _, k := range []struct {
		opis        string
		nula        *float64
		stari, novi int
		jedinica    string
	}{
		{"s nulom", kotaNule(210), 638, 640, models.JedinicaCm},
		{"bez nule", nil, 21638, 21640, models.JedinicaM},
	} {
		c := noviCvor(t, "cop-proba-a")
		st := jezerceNa(t, c, nulaTrst(k.nula))
		repo := NewReadingRepository(c.db, c.rec)
		rd := ocitanjeJezerca(t, c, st.ID, 21638, func(r *models.Reading) { r.Source, r.Origin = models.ReadingSourceImport, "proba" })
		letve := []LetvaIspravka{{ID: st.ID.String(), Sifra: st.Code}}
		od, do := kadJezerce.Add(-time.Hour), kadJezerce.Add(time.Hour)
		isp := IspravakOcitanja{Letve: letve, Od: od, Do: do, Radnja: RadnjaZamijeni, Uvjet: UvjetSve,
			Izvor: map[int64]float64{kadJezerce.Unix(): float64(k.novi)}}
		stavke, _, err := repo.PlanIspravka(ctxRaz, isp, []string{"proba"})
		if err != nil || len(stavke) != 1 || stavke[0].Stara != float64(k.stari) {
			t.Fatalf("%s: plan %+v, %v", k.opis, stavke, err)
		}
		nuzno(t, repo.IspraviPreuzeta(ctxRaz, isp, stavke, "p-proba", time.Now()))
		provjeriVodostaj(t, k.opis+", ispravak", c, rd.ID, k.novi, k.novi, true)
		provjeriJedinicu(t, k.opis+", ispravak", c, rd.ID, k.jedinica)

		vrati, _, err := repo.PlanVracanja(ctxRaz, letve, od, do, false, "")
		if err != nil || len(vrati) != 1 || vrati[0].Mijenjano {
			t.Fatalf("%s: plan vraćanja %+v, %v", k.opis, vrati, err)
		}
		nuzno(t, repo.Vrati(ctxRaz, vrati, time.Now()))
		provjeriVodostaj(t, k.opis+", vraćeno", c, rd.ID, k.stari, 21638, true)
		provjeriJedinicu(t, k.opis+", vraćeno", c, rd.ID, models.JedinicaM)
	}
}

// Kota upisana dok letva ima nulu ide u knjigu kao kota, u očitanju i u pragu.
// Poslije ispravljene nule mijenja se samo vodostaj na letvi, a isto se dobije
// kojim god redom verzije stigle na drugo računalo.
func TestKotaUpisanaUzNulu(t *testing.T) {
	a := noviCvor(t, "cop-proba-a")
	st := jezerceNa(t, a, nulaTrst(kotaNule(210)))
	rd := ocitanjeJezerca(t, a, st.ID, 21638)
	uCm := ocitanjeJezerca(t, a, st.ID, 638, func(r *models.Reading) { r.MeasuredAt, r.Jedinica = kadJezerce.Add(time.Hour), models.JedinicaCm })
	provjeriVodostaj(t, "upis", a, rd.ID, 638, 21638, true)
	izmijeniLetvuNa(t, a, st.ID, func(s *models.Station) {
		s.Emergency = models.Threshold{Cm: cmPreko(900)}
		nulaTrst(kotaNule(210.5))(s)
	})
	verzije, err := a.rec.Since(ctxRaz, "", 0)
	nuzno(t, err)
	naopako := slices.Clone(verzije)
	slices.Reverse(naopako)
	cvorovi := []*cvor{a}
	for _, red := range [][]ledger.Version{verzije, naopako} {
		b := noviCvor(t, "cop-proba-b")
		for _, v := range red {
			_, err := b.rec.Apply(ctxRaz, []ledger.Version{v})
			nuzno(t, err)
			nuzno(t, ApplyVersions(ctxRaz, b.db, b.rec, []ledger.Version{v}))
		}
		cvorovi = append(cvorovi, b)
	}
	for i, c := range cvorovi {
		for _, kad := range []string{"", ", poslije pokretanja"} {
			opis := []string{"ovdje", "redom", "naopako"}[i] + kad
			provjeriVodostaj(t, opis, c, rd.ID, 588, 21638, true)
			provjeriVodostaj(t, opis+", u cm", c, uCm.ID, 638, 638, true)
			provjeriJedinicu(t, opis, c, rd.ID, models.JedinicaM)
			s, err := NewStationRepository(c.db, c.rec).GetStationByID(ctxRaz, st.ID)
			nuzno(t, err)
			if *s.Prep.Cm != 650 || *s.Prep.UKnjizi() != 21700 || *s.Emergency.Cm != 900 {
				t.Errorf("%s: pragovi %d (u knjizi %d) i %d", opis, *s.Prep.Cm, *s.Prep.UKnjizi(), *s.Emergency.Cm)
			}
			_, err = ReplaySurface(ctxRaz, c.db, c.rec)
			nuzno(t, err)
			_, err = ObnoviPovrsinu(ctxRaz, c.db, c.rec)
			nuzno(t, err)
		}
	}
}

// Ustava kojoj donja letva smije primiti kotu: drugi vodostaj upisan kao
// kota ostaje kota i na letvi i u prikazu objekta, a izmjena napomene ga ne
// mijenja.
func TestDrugiVodostajObjektaKaoKota(t *testing.T) {
	o := novaOkolinaPreko(t, "a")
	_, err := o.db.Exec(`UPDATE stations SET akumulacija_retencija = 1, zero_datum = 210, zero_datum_system = 'TRST' WHERE id = ?`, o.donja)
	nuzno(t, err)
	rd := ocitanjeObjekta(o.ustava, cmPreko(120), cmPreko(21638))
	rd.Jedinica2 = models.JedinicaM
	nuzno(t, o.repo.Create(ctxRaz, rd))
	provjeri := func(opis string, naLetvi int, upisano *int, jedinica string) {
		t.Helper()
		letva := o.naPovrsini(t, idPrekoObjekta(rd.ID, drugaStrana))
		prikaz, err := o.repo.Get(ctxRaz, rd.ID)
		nuzno(t, err)
		if *letva.LevelCm != naLetvi || !jednakCm(letva.KotaCm, upisano) || letva.Jedinica != jedinica {
			t.Errorf("%s: na letvi %d, jedinica %q", opis, *letva.LevelCm, letva.Jedinica)
		}
		if *prikaz.Level2Cm != naLetvi || !jednakCm(prikaz.Kota2Cm, upisano) || prikaz.Jedinica2 != jedinica || *prikaz.LevelCm != 120 {
			t.Errorf("%s: prikaz objekta %d, jedinica %q, prvi vodostaj %d", opis, *prikaz.Level2Cm, prikaz.Jedinica2, *prikaz.LevelCm)
		}
	}
	provjeri("upis", 638, cmPreko(21638), models.JedinicaM)
	prikaz, err := o.repo.Get(ctxRaz, rd.ID)
	nuzno(t, err)
	prikaz.Note = "led uz ustavu"
	nuzno(t, o.repo.Update(ctxRaz, prikaz))
	provjeri("samo napomena", 638, cmPreko(21638), models.JedinicaM)
	prikaz.Level2Cm, prikaz.Kota2Cm, prikaz.Jedinica2 = cmPreko(21640), nil, models.JedinicaM
	nuzno(t, o.repo.Update(ctxRaz, prikaz))
	provjeri("nova kota", 640, cmPreko(21640), models.JedinicaM)
	prikaz.Level2Cm, prikaz.Kota2Cm, prikaz.Jedinica2 = cmPreko(645), nil, models.JedinicaCm
	nuzno(t, o.repo.Update(ctxRaz, prikaz))
	provjeri("u centimetrima", 645, nil, models.JedinicaCm)
}

// Skupni unos: kota se upiše na letvu koja je prima, a na običnu ne. Mjerni
// uređaj nema jedinicu, pa mu granica od 3000 cm ostaje i na akumulaciji, a
// kota nije kvar koji se broji uz krajnosti.
func TestSkupniUnosKote(t *testing.T) {
	c := noviCvor(t, "cop-proba-a")
	jezerce := jezerceNa(t, c)
	obicna := jezerceNa(t, c, func(s *models.Station) {
		s.Code, s.Name, s.AkumulacijaRetencija, s.Prep, s.Regular = "obicna", "Obična", false, models.Threshold{}, models.Threshold{}
	})
	repo := NewReadingRepository(c.db, c.rec)
	uvezi := func(letva uuid.UUID, jedinica string) int {
		t.Helper()
		n, err := repo.ImportBatch(ctxRaz, []models.Reading{{ID: uuid.New(), StationID: letva.String(), MeasuredAt: kadJezerce,
			LevelCm: cmPreko(21638), Jedinica: jedinica, Source: models.ReadingSourceImport, Origin: "proba"}})
		nuzno(t, err)
		return n
	}
	if uvezi(jezerce.ID, "") != 0 || uvezi(obicna.ID, models.JedinicaM) != 0 || uvezi(uuid.New(), models.JedinicaM) != 0 {
		t.Error("prošao je uređaj na akumulaciji, kota na običnoj ili nepoznatoj letvi")
	}
	if uvezi(jezerce.ID, models.JedinicaM) != 1 {
		t.Fatal("kota na akumulaciji nije upisana")
	}
	k, err := repo.KandidatiKrajnosti(ctxRaz, jezerce.ID.String(), 3)
	if err != nil || k.IzvanRaspona != 0 {
		t.Errorf("kota se broji kao kvar uređaja: %+v, %v", k, err)
	}
}
