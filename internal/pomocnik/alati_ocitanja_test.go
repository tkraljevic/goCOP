package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// pozovi izvodi alat u ime korisnika i vraća odgovor zadanog oblika
func pozovi[T any](t *testing.T, s *Servis, k Korisnik, alat, ulaz string) T {
	t.Helper()
	rez, err := s.Pozovi(context.Background(), k, alat, json.RawMessage(ulaz), "test")
	if err != nil {
		t.Fatalf("%s %s: %v", alat, ulaz, err)
	}
	return rez.(T)
}

func imenaLetava(l []LetvaPopisa) []string {
	var out []string
	for _, x := range l {
		out = append(out, strings.TrimSpace(x.Name))
	}
	return out
}

// Prava kao na webu: stranica Očitanja pokazuje svakome tko ima modul sve
// letve (ReadingService.Overview, bez obzira na područje), pa ih jednako
// vide i vodočuvar područja 91 i rukovoditelj područja 92, i letvu tuđeg
// područja. Tko modul nema, alate ne vidi i ne može ih pozvati. Napomene iz
// registra daje samo onome tko vidi Registre.
func TestAlatiOcitanjaPravaKaoWeb(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	ctx := context.Background()
	s := o.servis(t, nil)
	sazeci, err := o.ocitanja.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var naWebu []string
	for _, g := range sazeci {
		if g.StationID != "" {
			naWebu = append(naWebu, strings.TrimSpace(g.Name))
		}
	}
	vodocuvar91, rukovoditelj92 := izmisljeni("aanic", vodocuvar()), izmisljeni("mmarkic", rukovoditeljPodrucja())
	for _, k := range []Korisnik{vodocuvar91, rukovoditelj92} {
		l := pozovi[OdgovorLetava](t, s, k, "list_stations", `{}`)
		if !slices.Equal(imenaLetava(l.Stations), naWebu) || !slices.Contains(naWebu, "Brdo") {
			t.Errorf("%s vidi %v, web %v", k.User.Username, imenaLetava(l.Stations), naWebu)
		}
		z := pozovi[OdgovorZadnjih](t, s, k, "get_latest_readings", `{}`)
		if z.Total != 3 {
			t.Errorf("%s: zadnja očitanja %d letava", k.User.Username, z.Total)
		}
	}
	if l := pozovi[LetvaJa](t, s, vodocuvar91, "get_station", `{"station":"p-ravnica"}`); l.Registry != nil {
		t.Errorf("vodočuvar bez Registara vidi napomene %+v", l.Registry)
	}
	if l := pozovi[LetvaJa](t, s, rukovoditelj92, "get_station", `{"station":"p-ravnica"}`); l.Registry == nil ||
		l.Registry.Notes != "napomena o letvi" || l.Registry.GaugeDesc == "" || !l.Registry.NeedsReview || l.Registry.ReviewNote == "" {
		t.Errorf("rukovoditelj ne vidi napomene: %+v", l.Registry)
	}

	// pregledniku je administrator sakrio Očitanja
	admin := izmisljeni("admin")
	admin.Perms.IsGlobalAdmin = true
	if err := o.moduli.SetRoleRule(ctx, admin.Perms, models.RoleViewer, []string{models.ModuleField}); err != nil {
		t.Fatal(err)
	}
	preglednik := izmisljeni("ppreglednik", models.Duty{ID: uuid.New(), Title: "Preglednik", Role: models.RoleViewer,
		ScopeType: models.ScopeAll, IsActive: true})
	alati, err := s.Alati(ctx, preglednik)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range alati {
		if a.Modul == models.ModuleReadings {
			t.Errorf("preglednik bez Očitanja vidi alat %s", a.Ime)
		}
	}
	for _, alat := range []string{"list_stations", "get_station", "get_readings", "get_latest_readings", "get_device_status"} {
		if _, err := s.Pozovi(ctx, preglednik, alat, json.RawMessage(`{"station":"p-ravnica"}`), "test"); !errors.Is(err, ErrAlatNedostupan) {
			t.Errorf("%s bez Očitanja: %v", alat, err)
		}
	}
}

func TestListStations(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	s := o.servis(t, nil)
	k := izmisljeni("aanic", vodocuvar())
	for ulaz, ocekivano := range map[string]string{
		`{"water":" RAVNA "}`:                      "Ravnica,Daleko",
		`{"sector":"p","only_with_readings":true}`: "Ravnica,Daleko,Brdo",
		`{"area":92}`:                              "Daleko,Brdo",
		`{"area":91,"query":"tih"}`:                "Tiho",
		`{"query":"Q-DALEKO"}`:                     "Daleko",
		`{"sector":"X"}`:                           "",
	} {
		l := pozovi[OdgovorLetava](t, s, k, "list_stations", ulaz)
		if got := strings.Join(imenaLetava(l.Stations), ","); got != ocekivano || l.Total != len(l.Stations) {
			t.Errorf("%s: %q, želim %q", ulaz, got, ocekivano)
		}
	}
	rez, err := s.Pozovi(context.Background(), k, "list_stations", nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	var ravnica, brdo, daleko LetvaPopisa
	for _, x := range rez.(OdgovorLetava).Stations {
		switch x.Name {
		case "Ravnica":
			ravnica = x
		case "Brdo":
			brdo = x
		case "Daleko":
			daleko = x
		}
	}
	if ravnica.Code != "p-ravnica" || ravnica.ID != o.ravnica.ID.String() || ravnica.Readings != 3 || ravnica.Water != "Ravna" ||
		ravnica.Stationing == "" || ravnica.AutomaticSource != IzvorJavni || !slices.Equal(ravnica.Sectors, []string{"P"}) ||
		!slices.Equal(ravnica.Areas, []int{91}) {
		t.Errorf("Ravnica %+v", ravnica)
	}
	// Daleko nema dionica, ali ga prati područje 92, pa je i u njegovu sektoru P
	if brdo.AutomaticSource != IzvorTelemetrija || daleko.AutomaticSource != "" || !slices.Equal(daleko.Areas, []int{92}) ||
		!slices.Equal(daleko.Sectors, []string{"P"}) {
		t.Errorf("Brdo %+v, Daleko %+v", brdo, daleko)
	}
	if _, err := s.Pozovi(context.Background(), k, "list_stations", json.RawMessage(`{"area":"devedeset"}`), "test"); err == nil {
		t.Error("neispravan ulaz prošao")
	}
}

func TestGetStation(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	s := o.servis(t, nil)
	k := izmisljeni("aanic", vodocuvar())
	for _, oznaka := range []string{o.ravnica.ID.String(), "p-ravnica", " ravnica "} {
		l := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"`+oznaka+`"}`)
		if l.ID != o.ravnica.ID.String() {
			t.Errorf("%q: letva %s", oznaka, l.Name)
		}
	}
	l := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-ravnica"}`)
	if len(l.ZeroDatums) != 3 || l.ZeroDatums[0] != (KotaNuleJa{System: models.ZeroDatumSystemNew, M: 91.25, Note: "novi visinski sustav"}) ||
		l.ZeroDatums[1].System != models.ZeroDatumSystemOld || l.ZeroDatums[1].M != 91.5 || l.ZeroDatums[2].System != "MNT" {
		t.Errorf("kote nule %+v", l.ZeroDatums)
	}
	if len(l.Thresholds) != 4 || l.Thresholds[0].Phase != models.PhasePrep.Label() || *l.Thresholds[1].Cm != 400 ||
		l.Thresholds[3].Cm != nil || l.Thresholds[3].Raw != "po odluci" || l.Record == nil || *l.Record.Cm != 650 {
		t.Errorf("pragovi %+v, najviši %+v", l.Thresholds, l.Record)
	}
	if !slices.Equal(l.Sections, []string{"P.91.1"}) || len(l.FollowedBy.Sectors) != 1 || l.FollowedBy.Sectors[0].Name != "Sektor P — izmišljeni" ||
		len(l.FollowedBy.Areas) != 1 || l.FollowedBy.Areas[0].Name != "Mali sliv Ravnica" || l.FollowedBy.Areas[0].SectorID != "P" {
		t.Errorf("dionice %v, praćenje %+v", l.Sections, l.FollowedBy)
	}
	if l.AutomaticSource != IzvorJavni || l.PublicURL != "https://primjer.test/ravnica" || l.Page != "/readings/station/"+o.ravnica.ID.String() ||
		l.DeviceCalibration != nil || l.Water != "Ravna" || l.LevelIsElevation {
		t.Errorf("izvor %q %q, stranica %q", l.AutomaticSource, l.PublicURL, l.Page)
	}
	if l.MeterFault.Checked || l.MeterFault.WhyNotChecked == "" {
		t.Errorf("kvar bez provjere %+v", l.MeterFault)
	}

	brdo := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"p-brdo"}`)
	if brdo.AutomaticSource != IzvorTelemetrija || !strings.Contains(brdo.PublicURL, "000999") || brdo.DeviceCalibration == nil ||
		*brdo.DeviceCalibration != (UmjerenjeJa{InterceptCm: 2.5, Slope: 0.9}) || len(brdo.ZeroDatums) != 0 || brdo.Record != nil {
		t.Errorf("Brdo %+v", brdo)
	}
	daleko := pozovi[LetvaJa](t, s, k, "get_station", `{"station":"q-daleko"}`)
	if !daleko.LevelIsElevation || len(daleko.Sections) != 0 || len(daleko.FollowedBy.Areas) != 1 || daleko.FollowedBy.Areas[0].ID != 92 ||
		len(daleko.FollowedBy.Sectors) != 0 {
		t.Errorf("Daleko %+v", daleko)
	}

	for _, los := range []string{`{"station":""}`, `{"station":"nema-je"}`, `{"station":"` + uuid.NewString() + `"}`,
		`{"station":"Dvojnik"}`, `nije json`} {
		if _, err := s.Pozovi(context.Background(), k, "get_station", json.RawMessage(los), "test"); err == nil {
			t.Errorf("%s prošao", los)
		}
	}
	if _, err := s.Pozovi(context.Background(), k, "get_station", json.RawMessage(`{"station":"nema-je"}`), "test"); !errors.Is(err, ErrNemaLetve) {
		t.Errorf("nepoznata letva: %v", err)
	}
}

// Kvar mjernog uređaja kao okvir na stranici letve: provjera može izostati
// (čvor bez provjere, letva bez šifre, izuzeta letva, greška), kvara može
// nema, ili traje. Kvar koji je označio operater vidi se i na izuzetoj
// letvi.
func TestKvarLetve(t *testing.T) {
	ctx := context.Background()
	od := time.Date(2026, 3, 9, 6, 0, 0, 0, time.UTC)
	kvar := &plato.Kvar{Vrsta: plato.Zaglavljen, Od: od, Do: od.Add(20 * time.Hour), Cm: 12, Traje: true, NaDnu: true}
	iz := IzvoriOcitanja{Kvarovi: lazniKvarovi{kvar: map[string]*plato.Kvar{"p-brdo": kvar}, izuzeta: map[string]bool{"p-akumulacija": true},
		greska: map[string]error{"p-greska": errIzmisljena}}}
	for sifra, razlog := range map[string]string{"": "šifru", "p-akumulacija": "izuzeta", "p-greska": "nije provjeren"} {
		if k := iz.kvarLetve(ctx, sifra); k.Checked || !strings.Contains(k.WhyNotChecked, razlog) {
			t.Errorf("%q: %+v", sifra, k)
		}
	}
	if k := iz.kvarLetve(ctx, "p-ravnica"); !k.Checked || k.Active {
		t.Errorf("bez kvara %+v", k)
	}
	k := iz.kvarLetve(ctx, "p-brdo")
	if !k.Checked || !k.Active || !k.ProbablyBottom || k.ForecastSkips || k.Since.Location() != models.Zagreb ||
		!k.Last.Equal(od.Add(20*time.Hour)) || !strings.HasSuffix(k.Text, ".") {
		t.Errorf("kvar %+v", k)
	}
	if k := (IzvoriOcitanja{}).kvarLetve(ctx, "p-brdo"); k.Checked || k.WhyNotChecked == "" {
		t.Errorf("bez provjere %+v", k)
	}
	oznacen := &plato.Kvar{Vrsta: plato.Zaglavljen, Od: od, Do: od.Add(3 * time.Hour), Traje: true, Oznaka: &plato.Oznaka{ID: "o1", Od: od}}
	izOznake := IzvoriOcitanja{Kvarovi: lazniKvarovi{kvar: map[string]*plato.Kvar{"p-akumulacija": oznacen}, izuzeta: map[string]bool{"p-akumulacija": true}}}
	if k := izOznake.kvarLetve(ctx, "p-akumulacija"); !k.Checked || !k.Active || !k.ForecastSkips || !k.oznacen || !strings.Contains(k.Text, "(označio operater)") {
		t.Errorf("izuzeta letva s oznakom %+v", k)
	}
	// susjedna letva potvrđuje kvar: prognoza preskače sate kvara, a
	// rečenica susjeda zove imenom
	sa := iz.kvarJa(ctx, plato.Kvar{Vrsta: plato.Zaglavljen, Od: od, Do: od.Add(5 * time.Hour), Cm: 40, Traje: true,
		Susjed: &plato.Pomak{Letva: "p-ravnica", Cm: 30}})
	if !sa.ForecastSkips || sa.ProbablyBottom || !strings.Contains(sa.Text, "letva p-ravnica") || sa.ForecastUsesFrom != nil {
		t.Errorf("kvar sa susjedom %+v", sa)
	}
	// kvar je počeo prije zatvorene oznake: since je pravi početak, a
	// prognoza ga uzima tek iza oznake
	iza := iz.kvarJa(ctx, plato.Kvar{Vrsta: plato.Zaglavljen, Od: od.Add(4 * time.Hour), Izvorni: od, Do: od.Add(5 * time.Hour), Cm: 40, Traje: true})
	if iza.ForecastSkips || !iza.Since.Equal(od) || iza.ForecastUsesFrom == nil || !iza.ForecastUsesFrom.Equal(od.Add(4*time.Hour)) {
		t.Errorf("kvar iza zatvorene oznake %+v", iza)
	}
	if zadaniTekst("", "HVRS71") != "HVRS71" || zadaniTekst("TRST", "HVRS71") != "TRST" {
		t.Error("zadani sustav")
	}

	o := novaOkolinaOcitanja(t)
	s := o.servis(t, iz.Kvarovi)
	l := pozovi[LetvaJa](t, s, izmisljeni("aanic", vodocuvar()), "get_station", `{"station":"p-brdo"}`)
	if !l.MeterFault.Active {
		t.Errorf("kvar Brda se ne vidi: %+v", l.MeterFault)
	}
}

func TestIspravakJa(t *testing.T) {
	if ispravakJa(models.StanjeIspravka{}) != nil {
		t.Error("ispravak bez ičega")
	}
	if i := ispravakJa(models.StanjeIspravka{PomakCm: 30}); i == nil || i.OffsetCm != 30 || !i.NeedsFieldCheck || i.LastManualAt != nil {
		t.Errorf("veliki ispravak %+v", i)
	}
	kad := time.Date(2026, 3, 10, 6, 0, 0, 0, time.UTC)
	i := ispravakJa(models.StanjeIspravka{ImaRucno: true, RucnoKad: kad, RucnoCm: 120, SirovoCm: 100})
	if i == nil || i.OffsetCm != 0 || !i.AwaitingConfirmation || *i.LastManualCm != 120 || *i.DeviceCm != 100 ||
		i.LastManualAt.Location() != models.Zagreb || i.LastManualAt.Hour() != 7 {
		t.Errorf("ručno čeka potvrdu %+v", i)
	}
	// ispravak od prije ispada čeka prvo ručno poslije ispada (izmišljeni brojevi)
	ispad := models.StanjeIspravka{PomakCm: -30, IspadOd: time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC), IspadDo: time.Date(2026, 12, 8, 4, 0, 0, 0, time.UTC)}
	if i := ispravakJa(ispad); i == nil || !i.AwaitingManualAfterOutage || i.AwaitingManualText != ispad.TekstNakonIspada() || i.AwaitingManualText == "" {
		t.Errorf("nakon ispada %+v", i)
	}
	if i := ispravakJa(models.StanjeIspravka{PomakCm: -30}); i.AwaitingManualAfterOutage || i.AwaitingManualText != "" {
		t.Errorf("bez ispada %+v", i)
	}
}

func TestGetReadings(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	s := o.servis(t, nil)
	k := izmisljeni("aanic", vodocuvar())
	r := pozovi[OdgovorOcitanja](t, s, k, "get_readings", `{"station":"p-ravnica"}`)
	if r.Station.Code != "p-ravnica" || r.Total != 2 || r.Truncated || len(r.Readings) != 2 ||
		!r.To.Equal(sadOcitanja) || !r.From.Equal(sadOcitanja.Add(-zadanoRazdoblje)) || r.To.Location() != models.Zagreb {
		t.Fatalf("zadano razdoblje %+v", r)
	}
	rucno, tele := r.Readings[0], r.Readings[1]
	if rucno.Source != IzvorRucno || *rucno.LevelCm != 420 || rucno.Threshold != pragStadija(models.PhaseRegular) || rucno.Observer != "vodočuvar" ||
		rucno.Note != "voda mutna" || rucno.NoteKind != models.NazivVrsteBiljeske(models.BiljeskaDogadaj) || rucno.Quality != "izmjereno" ||
		*rucno.FlowM3s != 13 || !strings.Contains(rucno.FlowHow, "krilo") || rucno.At.Location() != models.Zagreb || rucno.At.Hour() != 7 ||
		rucno.Ice != "ledohod, 30 % površine" {
		t.Errorf("ručno %+v", rucno)
	}
	if tele.Source != IzvorTelemetrija || *tele.DeviceCm != 404 || !strings.Contains(tele.Correction, "+6") || tele.FlowHow != "" || tele.Ice != "" ||
		tele.Threshold != pragStadija(models.PhaseRegular) {
		t.Errorf("telemetrija %+v", tele)
	}
	// sažetak: zadnji, najviši i najniži u razdoblju računa alat
	if z := r.Summary; z == nil || z.LastInPeriod.LevelCm != 420 || !z.LastInPeriod.At.Equal(o.rucno.MeasuredAt) ||
		z.PeriodHighest.LevelCm != 420 || z.PeriodLowest.LevelCm != 410 || z.Trend != trendNepoznat || z.Change24hUnknown == "" {
		t.Errorf("sažetak %+v", r.Summary)
	}

	r = pozovi[OdgovorOcitanja](t, s, k, "get_readings", `{"station":"Ravnica","from":"2026-02-28","to":"2026-03-10T09:00","limit":2}`)
	if r.Total != 3 || !r.Truncated || len(r.Readings) != 2 || r.Readings[1].Source != IzvorTelemetrija {
		t.Errorf("s granicom %+v", r)
	}
	// sažetak je iz svih očitanja razdoblja, i odrezanog (310 cm od 28. 2.)
	if r.Summary == nil || r.Summary.PeriodLowest.LevelCm != 310 {
		t.Errorf("sažetak odrezanog popisa %+v", r.Summary)
	}
	r = pozovi[OdgovorOcitanja](t, s, k, "get_readings", `{"station":"p-ravnica","from":"2026-02-28","to":"2026-02-28"}`)
	if r.Total != 1 || r.Readings[0].Threshold != pragStadija(models.PhasePrep) || r.To.Hour() != 23 {
		t.Errorf("jedan dan %+v", r)
	}
	r = pozovi[OdgovorOcitanja](t, s, k, "get_readings", `{"station":"q-daleko"}`)
	if r.Readings[0].Source != IzvorArhiva || r.Readings[0].Quality != "rekonstruirano" || r.Readings[0].DerivedFrom != "postaja Ravnica" ||
		r.Readings[0].Threshold != "" {
		t.Errorf("rekonstruirano %+v", r.Readings)
	}
	if r := pozovi[OdgovorOcitanja](t, s, k, "get_readings", `{"station":"p-tiho"}`); r.Readings == nil || r.Total != 0 {
		t.Errorf("bez očitanja %+v", r)
	}
	for _, los := range []string{`{"station":"p-ravnica","from":"2026-03-10","to":"2026-03-01"}`,
		`{"station":"p-ravnica","from":"2026-01-01","to":"2026-03-01"}`, `{"station":"p-ravnica","from":"jučer"}`,
		`{"station":"p-ravnica","to":"10. 3. 2026."}`, `{"station":"nema-je"}`, `{"limit":"sto"}`} {
		if _, err := s.Pozovi(context.Background(), k, "get_readings", json.RawMessage(los), "test"); err == nil {
			t.Errorf("%s prošao", los)
		}
	}
}

func TestProcitajTrenutak(t *testing.T) {
	zg := func(d, h, m, s int) time.Time { return time.Date(2026, 3, d, h, m, s, 0, models.Zagreb) }
	for ulaz, ocekivano := range map[string]time.Time{
		"2026-03-01T07:00:00Z":      time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC),
		"2026-03-01T07:00:00+01:00": zg(1, 7, 0, 0),
		"2026-03-01T07:00":          zg(1, 7, 0, 0),
		" 2026-03-01 07:30 ":        zg(1, 7, 30, 0),
		"2026-03-01T07:00:15":       zg(1, 7, 0, 15),
		"2026-03-01":                zg(1, 0, 0, 0),
	} {
		if got, err := procitajTrenutak(ulaz, false); err != nil || !got.Equal(ocekivano) {
			t.Errorf("%q: %v (%v), želim %v", ulaz, got, err, ocekivano)
		}
	}
	if got, err := procitajTrenutak("2026-03-01", true); err != nil || !got.Equal(zg(1, 23, 59, 59)) {
		t.Errorf("kraj dana %v (%v)", got, err)
	}
	for ulaz, n := range map[int]int{0: zadanoOcitanja, -3: zadanoOcitanja, 10: 10, 99999: najviseOcitanja} {
		if g := (upitOcitanja{Limit: ulaz}).granica(); g != n {
			t.Errorf("granica %d: %d", ulaz, g)
		}
	}
}

func TestGetLatestReadings(t *testing.T) {
	o := novaOkolinaOcitanja(t)
	s := o.servis(t, nil)
	k := izmisljeni("aanic", vodocuvar())
	z := pozovi[OdgovorZadnjih](t, s, k, "get_latest_readings", `{}`)
	if z.Total != 3 || z.WithoutReadings != 3 || !z.CurrentTime.Equal(sadOcitanja) || z.CurrentTime.Location() != models.Zagreb ||
		z.CurrentDay != "utorak, 10. 3. 2026." {
		t.Fatalf("zadnja %+v", z)
	}
	po := map[string]ZadnjeJa{}
	for _, x := range z.Stations {
		po[x.Code] = x
	}
	if r := po["p-ravnica"]; *r.LevelCm != 420 || r.Source != IzvorRucno || r.AgeHours != 2 || r.Stale || *r.ChangeCm != 10 ||
		r.Threshold != pragStadija(models.PhaseRegular) || r.At.Hour() != 7 || r.Name != "Ravnica" || r.Water != "Ravna" {
		t.Errorf("Ravnica %+v", r)
	}
	if b := po["p-brdo"]; !b.Stale || b.AgeHours != 40 || b.Source != IzvorJavni || b.Origin != "primjer.test" || b.ChangeCm != nil || b.Threshold != "" {
		t.Errorf("Brdo %+v", b)
	}
	if d := po["q-daleko"]; d.Quality != "rekonstruirano" || d.Source != IzvorArhiva || *d.LevelCm != -20 {
		t.Errorf("Daleko %+v", d)
	}
	z = pozovi[OdgovorZadnjih](t, s, k, "get_latest_readings", `{"area":91}`)
	if z.Total != 1 || z.Stations[0].Code != "p-ravnica" || z.WithoutReadings != 1 {
		t.Errorf("područje 91 %+v", z)
	}
	if _, err := s.Pozovi(context.Background(), k, "get_latest_readings", json.RawMessage(`[]`), "test"); err == nil {
		t.Error("neispravan ulaz prošao")
	}
}

func TestVrstaIzvora(t *testing.T) {
	for ocekivano, rd := range map[string]models.Reading{
		IzvorRucno:       {Source: models.ReadingSourceManual, Origin: "hdv.voda.hr"},
		IzvorTelemetrija: {Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"},
		IzvorArhiva:      {Source: models.ReadingSourceImport, Origin: models.ReadingOriginArchive},
		IzvorEvidencija:  {Source: models.ReadingSourceImport, Origin: models.ReadingOriginBP16},
		IzvorJavni:       {Source: models.ReadingSourceImport, Origin: "primjer.test"},
		IzvorUredjaj:     {Source: models.ReadingSourceAutomatic, Origin: models.ReadingOriginGoCOP},
		IzvorUvoz:        {Source: models.ReadingSourceImport},
	} {
		if got := vrstaIzvora(rd); got != ocekivano {
			t.Errorf("%+v: %q, želim %q", rd, got, ocekivano)
		}
	}
}

// Greške servisa ne nestaju: svaki alat ih vraća.
func TestAlatiOcitanjaGreske(t *testing.T) {
	ctx := context.Background()
	k := izmisljeni("aanic", vodocuvar())
	st := models.Station{ID: uuid.New(), Code: "p-x", Name: "X"}
	sazetak := []models.GaugeSummary{{StationID: st.ID.String(), Name: "X"}}
	dobro := IzvoriOcitanja{Letve: lazneLetve{postaje: []models.Station{st}}, Ocitanja: laznaOcitanja{sazeci: sazetak},
		Ustroj: ustrojGreska{}, Moduli: lazneVidljivosti{}, Sat: time.Now}
	slucajevi := map[string]struct {
		mijenjaj func(*IzvoriOcitanja)
		alat     string
		ulaz     string
	}{
		"pregled":           {func(iz *IzvoriOcitanja) { iz.Ocitanja = laznaOcitanja{pregled: errIzmisljena} }, "list_stations", `{}`},
		"popis letava":      {func(iz *IzvoriOcitanja) { iz.Letve = lazneLetve{popis: errIzmisljena} }, "get_latest_readings", `{}`},
		"letva po id-u":     {func(iz *IzvoriOcitanja) { iz.Letve = lazneLetve{poID: errIzmisljena} }, "get_station", `{"station":"` + st.ID.String() + `"}`},
		"letva po šifri":    {func(iz *IzvoriOcitanja) { iz.Letve = lazneLetve{poSifri: errIzmisljena} }, "get_station", `{"station":"p-x"}`},
		"letva po imenu":    {func(iz *IzvoriOcitanja) { iz.Letve = lazneLetve{popis: errIzmisljena} }, "get_station", `{"station":"X"}`},
		"praćenje":          {func(iz *IzvoriOcitanja) { iz.Letve = lazneLetve{postaje: []models.Station{st}, dosezi: errIzmisljena} }, "get_station", `{"station":"X"}`},
		"sektori":           {func(iz *IzvoriOcitanja) { iz.Ustroj = ustrojGreska{sektori: errIzmisljena} }, "get_station", `{"station":"X"}`},
		"područja":          {func(iz *IzvoriOcitanja) { iz.Ustroj = ustrojGreska{podrucja: errIzmisljena} }, "get_station", `{"station":"X"}`},
		"moduli":            {func(iz *IzvoriOcitanja) { iz.Moduli = lazneVidljivosti{err: errIzmisljena} }, "get_station", `{"station":"X"}`},
		"očitanja":          {func(iz *IzvoriOcitanja) { iz.Ocitanja = laznaOcitanja{popis: errIzmisljena} }, "get_readings", `{"station":"X"}`},
		"pregled zadnjih":   {func(iz *IzvoriOcitanja) { iz.Ocitanja = laznaOcitanja{pregled: errIzmisljena} }, "get_latest_readings", `{}`},
		"loš ulaz očitanja": {func(*IzvoriOcitanja) {}, "get_readings", `{"station":5}`},
		"loš ulaz letve":    {func(*IzvoriOcitanja) {}, "get_station", `{"station":5}`},
		"zadnji vodostaj":   {func(iz *IzvoriOcitanja) { iz.Ocitanja = laznaOcitanja{popis: errIzmisljena} }, "get_station", `{"station":"X"}`},
	}
	for ime, sl := range slucajevi {
		iz := dobro
		sl.mijenjaj(&iz)
		var izvedba Izvedba
		for _, a := range AlatiOcitanja(iz) {
			if a.Ime == sl.alat {
				izvedba = a.Izvedi
			}
		}
		if _, err := izvedba(ctx, k, json.RawMessage(sl.ulaz)); err == nil {
			t.Errorf("%s: greška se izgubila", ime)
		}
	}
	// bez sata vrijedi time.Now; dobri izvori rade
	if _, err := AlatiOcitanja(IzvoriOcitanja{Letve: dobro.Letve, Ocitanja: dobro.Ocitanja})[3].Izvedi(ctx, k, nil); err != nil {
		t.Errorf("zadani sat: %v", err)
	}
}

// Cijeli listopad (31 dan, s prelaskom na zimsko vrijeme) prolazi, a
// 32 dana ne.
func TestRazdobljeCijeliMjesec(t *testing.T) {
	sad := time.Date(2026, 11, 30, 7, 0, 0, 0, models.Zagreb)
	if _, _, err := (upitOcitanja{From: "2026-10-01", To: "2026-10-31"}).razdoblje(sad); err != nil {
		t.Errorf("listopad: %v", err)
	}
	if _, _, err := (upitOcitanja{From: "2026-03-01", To: "2026-03-31"}).razdoblje(sad); err != nil {
		t.Errorf("ožujak (ljetno vrijeme): %v", err)
	}
	if _, _, err := (upitOcitanja{From: "2026-10-01", To: "2026-11-01"}).razdoblje(sad); err == nil {
		t.Error("32 dana prolaze")
	}
}
