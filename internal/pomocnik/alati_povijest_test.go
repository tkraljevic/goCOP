package pomocnik

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// laznaPovijest vraća zadanu povijest i profil (sve izmišljeno) i pamti
// s čime je pozvana
type laznaPovijest struct {
	pov            PovijestLetve
	profil         UzduzniProfil
	greska, gProfa error
	letva          string
	upit           UpitPovijesti
	voda           string
	sat            time.Time
}

func (l *laznaPovijest) Povijest(_ context.Context, st models.Station, u UpitPovijesti) (PovijestLetve, error) {
	l.letva, l.upit = st.Code, u
	return l.pov, l.greska
}

func (l *laznaPovijest) Profil(_ context.Context, voda string, sat time.Time) (UzduzniProfil, error) {
	l.voda, l.sat = voda, sat
	return l.profil, l.gProfa
}

// servisPovijesti je servis s alatima povijesti nad pravim letvama okoline
func (o *okolinaOcitanja) servisPovijesti(t *testing.T, l *laznaPovijest) *Servis {
	t.Helper()
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza),
		Alati: AlatiPovijesti(IzvoriPovijesti{Letve: o.letve, Povijest: l, Profili: l,
			Sat: func() time.Time { return sadOcitanja }})})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// dan je ponoć izmišljenog dana u našem vremenu
func dan(g int, m time.Month, d int) time.Time { return time.Date(g, m, d, 0, 0, 0, 0, models.Zagreb) }

// izmisljenaPovijest: niz u arhivi, krajnosti iz arhive i očitanja, viši
// vrh, sadašnji vodostaj, zadnji put u oba smjera i dva vala obrane
func izmisljenaPovijest() PovijestLetve {
	razina := 412.4
	val := func(od time.Time, vrh float64, faze ...models.DefensePhase) models.Val {
		v := models.Val{Pocelo: od, Zavrsilo: od.Add(30 * time.Hour), VrhCm: vrh, VrhKad: od.Add(12 * time.Hour), Korak: "satni"}
		for _, f := range faze {
			v.Stupnjevi = append(v.Stupnjevi, models.StupanjVala{Stupanj: f, TrajanjeIznad: 26*time.Hour + 15*time.Minute})
		}
		return v
	}
	valovi := []models.Val{val(dan(2025, 4, 2), 455.6, models.PhasePrep, models.PhaseRegular), val(dan(2024, 6, 1), 330)}
	for i := 0; i < 12; i++ {
		valovi = append(valovi, val(dan(2010+i/2, 1, 1+i), 301, models.PhasePrep))
	}
	return PovijestLetve{ImaArhive: true, Niz: &NizArhive{Od: "1990-01-01", Do: "2026-03-09", Zapisa: 13212, Srednjak: 201.6},
		Krajnosti: []models.KrajnostIzNiza{
			{Kind: models.ExtremeMax, LevelCm: 640, OnDate: "2014-09-16", Izvor: "his2000", Odakle: "arhiva"},
			{Kind: models.ExtremeMax, LevelCm: 690, OnDate: "1965-07-01", Izvor: "preracun-gornja", Odakle: "arhiva"},
			{Kind: models.ExtremeMin, LevelCm: -40, OnDate: "2026-03-01", Izvor: "ručno", Odakle: "očitanja"}},
		VisiVrh: &models.VisiVrh{Vrijednost: 642.6, Kad: "2014-09-16 14:00", Izvor: "letva-hv", Sati: 8},
		Sada:    &VrijednostLetve{Cm: razina, Kad: sadOcitanja.Add(-2 * time.Hour), Izvor: "očitanja"}, Razina: &razina,
		ZadnjiPut: []ZadnjiPut{
			{SadaJest: true, Od: dan(2026, 3, 8), Ima: true, Kad: dan(2025, 4, 3), Cm: 455.6, DoDana: dan(2026, 3, 9)},
			{Ispod: true, Ima: true, Kad: dan(2026, 3, 2), Cm: 399.5, DoDana: dan(2026, 3, 9)}},
		Valovi: valovi, NizValova: models.RazdobljeNiza{Od: dan(1990, 1, 1), Do: dan(2026, 3, 9)},
		ZbrojValova: []models.ZbrojStupnja{
			{Stupanj: models.PhasePrep, PragCm: 300, Valova: 14, Ukupno: 90*time.Hour + 6*time.Minute, Najdulji: 40 * time.Hour,
				NajduljiKad: dan(2025, 4, 2)},
			{Stupanj: models.PhaseRegular, PragCm: 400, Valova: 1, Ukupno: 26 * time.Hour}}}
}

// get_history: registar letve (ekstremi, rekord, povratni), krajnosti iz
// niza, sadašnji vodostaj i zadnji put na razini, valovi obrane; razina,
// smjer i dan do kojeg se gleda idu izvoru
func TestGetHistory(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	ctx := context.Background()
	o.ravnica.Extremes = []models.StationExtreme{{Kind: models.ExtremeMax, LevelCm: new(645), OnDate: "2014-09-16", Source: "DHMZ"},
		{Kind: models.ExtremeMin, LevelCm: new(-35), OnDate: "2003", Quality: models.QualityReconstructed, Method: "iz susjedne"}}
	o.ravnica.ReturnLevels = []models.StationReturnLevel{{Years: 100, LevelCm: new(700), LowCm: new(680), HighCm: new(730),
		Method: "GEV", Series: "1990.–2025."}}
	if err := o.letve.UpdateStation(ctx, &models.UserPermissions{IsGlobalAdmin: true}, o.ravnica); err != nil {
		t.Fatal(err)
	}
	lp := &laznaPovijest{pov: izmisljenaPovijest()}
	s := o.servisPovijesti(t, lp)
	k := izmisljeni("aanic", vodocuvar())

	out := pozovi[OdgovorPovijesti](t, s, k, "get_history", `{"station":"Ravnica"}`)
	if lp.letva != "p-ravnica" || lp.upit.Razina != nil || lp.upit.Smjer != "" || !lp.upit.Do.IsZero() {
		t.Errorf("upit izvoru: %q %+v", lp.letva, lp.upit)
	}
	if out.Station.Code != "p-ravnica" || out.Page != "/stations/"+o.ravnica.ID.String()+"/historijat" || !out.HasArchive ||
		out.Note != "" || out.Series == nil || out.Series.MeanCm != 202 || out.Series.Days != 13212 || out.Series.From != "1990-01-01" {
		t.Errorf("letva i niz: %+v", out)
	}
	if len(out.RecordedExtremes) != 2 || out.RecordedExtremes[0].Kind != "najviši upisan u registar letve" || *out.RecordedExtremes[0].LevelCm != 645 ||
		out.RecordedExtremes[0].Quality != "izmjereno" || out.RecordedExtremes[1].Kind != "najniži upisan u registar letve" ||
		out.RecordedExtremes[1].Quality != "rekonstruirano" || out.RecordedExtremes[1].Method != "iz susjedne" {
		t.Errorf("zabilježeni ekstremi: %+v", out.RecordedExtremes)
	}
	if out.Record == nil || *out.Record.Cm != 650 || len(out.ReturnLevels) != 1 || *out.ReturnLevels[0].HighCm != 730 {
		t.Errorf("rekord i povratni: %+v %+v", out.Record, out.ReturnLevels)
	}
	if len(out.FromSeries) != 3 || out.FromSeries[0].Kind != "najviši u nizu od 1. 1. 1990." || !out.FromSeries[0].Measured ||
		out.FromSeries[1].Measured || out.FromSeries[2].Kind != "najniži u očitanjima u programu" || out.FromSeries[2].From != "očitanja" {
		t.Errorf("krajnosti iz niza: %+v", out.FromSeries)
	}
	if out.HigherPeak == nil || out.HigherPeak.LevelCm != 643 || out.HigherPeak.Hours != 8 {
		t.Errorf("viši vrh: %+v", out.HigherPeak)
	}
	if out.Now == nil || out.Now.LevelCm != 412 || out.Now.At.Location() != models.Zagreb || out.Now.Source != "očitanja" ||
		out.Now.AgeHours != 2 || out.Now.Stale {
		t.Errorf("sada: %+v", out.Now)
	}
	z := out.LastTime
	if z == nil || z.LevelCm != 412 || z.LevelIs != "sadašnji vodostaj" || z.SeriesFrom != "1990-01-01" || z.SeriesTo != "2026-03-09" || len(z.Results) != 2 {
		t.Fatalf("zadnji put: %+v", z)
	}
	if r := z.Results[0]; r.Direction != SmjerIznad || !r.AtLevelNow || r.Since != "2026-03-08" || r.LastDay != "2025-04-03" ||
		*r.DayLevelCm != 456 || r.NeverBefore {
		t.Errorf("iznad: %+v", r)
	}
	if r := z.Results[1]; r.Direction != SmjerIspod || r.AtLevelNow || r.Since != "" || r.LastDay != "2026-03-02" || *r.DayLevelCm != 400 {
		t.Errorf("ispod: %+v", r)
	}
	w := out.Waves
	if w == nil || w.Total != 14 || len(w.Recent) != najviseValova || w.SeriesFrom != "1990-01-01" || len(w.ByStage) != 2 {
		t.Fatalf("valovi: %+v", w)
	}
	if b := w.ByStage[0]; b.Phase != models.PhasePrep.Label() || b.ThresholdCm != 300 || b.TotalHours != 90.1 ||
		b.LongestHours != 40 || b.LongestFrom != "2025-04-02" || w.ByStage[1].LongestFrom != "" {
		t.Errorf("po stadiju: %+v", w.ByStage)
	}
	if v := w.Recent[0]; v.PeakCm != 456 || v.HighestThresh != pragStadija(models.PhaseRegular) || v.HoursAbovePrep != 26.3 ||
		v.Resolution != "satni" || v.Start.Location() != models.Zagreb || w.Recent[1].HighestThresh != "" {
		t.Errorf("najnoviji val: %+v", w.Recent[:2])
	}

	// zadana razina, smjer i dan do kojeg se gleda
	lp.pov.ZadnjiPut = lp.pov.ZadnjiPut[:1]
	lp.pov.ZadnjiPut[0] = ZadnjiPut{}
	out = pozovi[OdgovorPovijesti](t, s, k, "get_history", `{"station":"p-ravnica","level_cm":500,"direction":"above","until":"2013-12-31"}`)
	if *lp.upit.Razina != 500 || lp.upit.Smjer != SmjerIznad || !lp.upit.Do.Equal(time.Date(2013, 12, 31, 23, 59, 59, 0, models.Zagreb)) {
		t.Errorf("zadani upit: %+v", lp.upit)
	}
	if out.LastTime.LevelIs != "zadana" || out.LastTime.SeriesTo != "" || !out.LastTime.Results[0].NeverBefore ||
		out.LastTime.Results[0].DayLevelCm != nil {
		t.Errorf("nikad prije: %+v", out.LastTime)
	}
	if got := razdobljeKrajnosti("arhiva", nil) + "|" + danRijecju("1990."); got != " u nizu arhive|1990." {
		t.Errorf("krajnost bez niza i godina bez dana: %q", got)
	}

	// letva bez arhive: jasna poruka, bez zadnjeg puta i valova
	lp.pov = PovijestLetve{Krajnosti: lp.pov.Krajnosti[2:]}
	out = pozovi[OdgovorPovijesti](t, s, k, "get_history", `{"station":"p-ravnica"}`)
	if out.HasArchive || !strings.Contains(out.Note, "nema niz") || out.Series != nil || out.LastTime != nil || out.Waves != nil ||
		out.Now != nil || out.HigherPeak != nil || len(out.FromSeries) != 1 {
		t.Errorf("bez arhive: %+v", out)
	}
	// letva bez ičega u registru
	if out := pozovi[OdgovorPovijesti](t, s, k, "get_history", `{"station":"p-tiho"}`); out.Record != nil ||
		len(out.RecordedExtremes) != 0 || out.RecordedExtremes == nil || out.ReturnLevels != nil {
		t.Errorf("prazan registar: %+v", out)
	}

	for _, ulaz := range []string{`{"station":1}`, `{"station":"p-ravnica","direction":"gore"}`,
		`{"station":"p-ravnica","until":"lani"}`, `{"station":"nema-je"}`} {
		greskaAlata(t, s, k, "get_history", ulaz, nil)
	}
	lp.greska = errors.New("izmišljena greška")
	greskaAlata(t, s, k, "get_history", `{"station":"p-ravnica"}`, lp.greska)
}

// Kad se očitanja letve ne daju pročitati, uz odgovor get_history stoji
// unread_note, pa to ne izgleda kao da vodostaja nema; inače ga nema.
func TestGetHistoryNeprocitanaOcitanja(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	lp := &laznaPovijest{pov: PovijestLetve{SadaNapomena: "Očitanja letve sad se ne daju pročitati."}}
	s := o.servisPovijesti(t, lp)
	k := izmisljeni("aanic", vodocuvar())
	out := pozovi[OdgovorPovijesti](t, s, k, "get_history", `{"station":"p-ravnica"}`)
	if out.UnreadNote != "Očitanja letve sad se ne daju pročitati." || out.Now != nil {
		t.Errorf("uz nepročitana očitanja: napomena %q, now %+v", out.UnreadNote, out.Now)
	}
	lp.pov = izmisljenaPovijest()
	if out := pozovi[OdgovorPovijesti](t, s, k, "get_history", `{"station":"p-ravnica"}`); out.UnreadNote != "" {
		t.Errorf("napomena bez greške čitanja: %q", out.UnreadNote)
	}
}

// izmisljeniProfil: dvije letve i akumulacija nizvodno, termini sada,
// +12 h i dan 1
func izmisljeniProfil() UzduzniProfil {
	return UzduzniProfil{Voda: "Ravna", Izdanje: Izdanje{Izdano: izdanoProbe, Izdavac: "cvor-p"},
		Termini: []TerminProfila{{Oznaka: "sada", Naslov: "sada", Opis: "sada, zadnje mjerenje", Kad: izdanoProbe},
			{Oznaka: "12h", Naslov: "+12 h", Opis: "za 12 h", Doseg: 12, Kad: izdanoProbe.Add(12 * time.Hour)},
			{Oznaka: "1", Naslov: "sri 11. 3.", Opis: "odabrani dan, sri 11. 3. u 7 h", Doseg: 24, Kad: izdanoProbe.Add(24 * time.Hour)}},
		Jutro: "jutro 10. 3. u 7 h", Nula: "zadnjih 30 dana", Pad: "voda pada 3,2 m na 25 km",
		Letve: []LetvaUzduznog{
			{Sifra: "p-ravnica", Ime: "Ravnica", Rkm: 52.34, JutroCm: 310.4, NulaCm: 250.2, DugiMedijanCm: 240.6, SrednjakCm: 255,
				Razina: "prep", Termini: map[int]VrijednostTermina{0: {Cm: 312, Dolje: 312, Gore: 312},
					12: {Cm: 330.6, Dolje: 320.2, Gore: 340.7}}},
			{Sifra: "p-donja", Ime: "Donja", Rkm: 30, JutroCm: 150, NulaCm: 160, Termini: map[int]VrijednostTermina{0: {Cm: 149, Dolje: 149, Gore: 149}}},
			{Sifra: "gvb-p", Ime: "Razina akumulacije P", Rkm: 27.05, Akumulacija: true, JutroCm: 12050, NulaCm: 12040}},
		Izostavljeno: []string{"Tiho — mjerni uređaj stoji"}}
}

// get_longitudinal_profile: letve nizvodno sa stacionažom, jutrom,
// vrijednošću u terminu (s rasponom), odstupanjem od nule i medijana i
// stadijem sada; termin po oznaci čipa, izdanje po satu
func TestGetLongitudinalProfile(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	lp := &laznaPovijest{profil: izmisljeniProfil()}
	s := o.servisPovijesti(t, lp)
	k := izmisljeni("aanic", vodocuvar())

	out := pozovi[OdgovorProfila](t, s, k, "get_longitudinal_profile", `{"water":" ravna "}`)
	if lp.voda != "ravna" || !lp.sat.IsZero() || out.Water != "Ravna" || out.Page != "/prognoze" ||
		!out.Issue.IssuedAt.Equal(izdanoProbe) || out.Term.Code != "sada" || len(out.Terms) != 3 ||
		out.Morning != "jutro 10. 3. u 7 h" || out.ZeroLine != "medijan vode zadnjih 30 dana" || out.Drop == "" ||
		len(out.Omitted) != 1 || len(out.Stations) != 3 {
		t.Fatalf("profil: %+v", out)
	}
	r := out.Stations[0]
	if r.Code != "p-ravnica" || r.Rkm != 52.3 || r.MorningCm != 310 || r.MorningVsZero != 60 || *r.LevelCm != 312 ||
		r.LowCm != nil || *r.VsZeroCm != 62 || r.ZeroCm != 250 || *r.Median10yCm != 241 || *r.Mean10yCm != 255 ||
		*r.VsMedian10yCm != 71 || r.Threshold != pragStadija(models.PhasePrep) {
		t.Errorf("letva sada: %+v", r)
	}
	if d := out.Stations[1]; d.MorningVsZero != -10 || *d.VsZeroCm != -11 || d.Median10yCm != nil || d.VsMedian10yCm != nil || d.Threshold != "" {
		t.Errorf("letva bez medijana: %+v", d)
	}
	if a := out.Stations[2]; !a.Reservoir || a.LevelCm != nil || a.MorningCm != 12050 {
		t.Errorf("akumulacija: %+v", a)
	}

	out = pozovi[OdgovorProfila](t, s, k, "get_longitudinal_profile", `{"water":"Ravna","term":"12h","issued_at":"2026-03-09T07:00"}`)
	if !lp.sat.Equal(time.Date(2026, 3, 9, 6, 0, 0, 0, time.UTC)) || out.Term.Code != "12h" ||
		!out.Term.At.Equal(izdanoProbe.Add(12*time.Hour)) {
		t.Errorf("termin +12 h: %+v, sat %v", out.Term, lp.sat)
	}
	if r := out.Stations[0]; *r.LevelCm != 331 || *r.LowCm != 320 || *r.HighCm != 341 || *r.VsZeroCm != 80 {
		t.Errorf("prognoza za +12 h: %+v", r)
	}
	if d := out.Stations[1]; d.LevelCm != nil || d.VsZeroCm != nil {
		t.Errorf("letva bez prognoze za +12 h: %+v", d)
	}

	for _, ulaz := range []string{`{"water":1}`, `{"water":"  "}`, `{"water":"Ravna","issued_at":"jučer"}`,
		`{"water":"Ravna","term":"6"}`} {
		greskaAlata(t, s, k, "get_longitudinal_profile", ulaz, nil)
	}
	lp.gProfa = ErrNemaProfila
	greskaAlata(t, s, k, "get_longitudinal_profile", `{"water":"Ravna"}`, ErrNemaProfila)
}

// Povijest i profil su u modulu Očitanja: korisnik koji ga ne vidi ne vidi
// alate i ne može ih pozvati, a izvor se ne pita
func TestPovijestSamoSOcitanjima(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	lp := &laznaPovijest{pov: izmisljenaPovijest(), profil: izmisljeniProfil()}
	s, err := Novi(Postavke{Moduli: lazneVidljivosti{v: models.Visibility{models.ModuleRegisters: true}}, Zapis: &lazniZapis{},
		Alati: AlatiPovijesti(IzvoriPovijesti{Letve: o.letve, Povijest: lp, Profili: lp})})
	if err != nil {
		t.Fatal(err)
	}
	k := izmisljeni("aanic", vodocuvar())
	if alati, err := s.Alati(context.Background(), k); err != nil || len(alati) != 0 {
		t.Errorf("bez Očitanja vidi %v, %v", alati, err)
	}
	greskaAlata(t, s, k, "get_history", `{"station":"p-ravnica"}`, ErrAlatNedostupan)
	greskaAlata(t, s, k, "get_longitudinal_profile", `{"water":"Ravna"}`, ErrAlatNedostupan)
	if lp.letva != "" || lp.voda != "" {
		t.Errorf("izvor pitan bez prava: %q %q", lp.letva, lp.voda)
	}
}

// Val na rubu niza ili uz dugu rupu nosi oznaku da je trajanje najmanje
// toliko, i uz val i u zbroju po stadiju; ostali valovi je nemaju.
func TestValoviJaNajmanjeTrajanje(t *testing.T) {
	od := time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC)
	val := func(rub bool) models.Val {
		return models.Val{Pocelo: od, Zavrsilo: od.Add(52 * time.Hour), VrhKad: od, VrhCm: 310,
			Stupnjevi: []models.StupanjVala{{Pocelo: od, Zavrsilo: od.Add(52 * time.Hour), KrajNaRubu: rub}}}
	}
	out := valoviJa(PovijestLetve{Valovi: []models.Val{val(true), val(false)},
		ZbrojValova: []models.ZbrojStupnja{{Valova: 2, NaRubu: true}, {Valova: 1}}})
	if out == nil || len(out.Recent) != 2 || len(out.ByStage) != 2 {
		t.Fatalf("valovi: %+v", out)
	}
	if !out.Recent[0].AtLeast || out.Recent[1].AtLeast || !out.ByStage[0].AtLeast || out.ByStage[1].AtLeast {
		t.Errorf("najmanje toliko: valovi %+v, zbroj %+v", out.Recent, out.ByStage)
	}
}
