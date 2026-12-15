package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Izmišljena Ravna teče ravno prema istoku po 45° sjeverne širine (17,9°–18,4°), od
// rkm 20 (18,0° istočno) do rkm 0 (18,3°); rkm 10 je na 18,15°.
func lonRavne(rkm float64) float64 { return 18 + (20-rkm)*0.015 }

// vodeProvjere je registar voda s jednom vodom
type vodeProvjere struct{ vode []models.Watercourse }

func (v vodeProvjere) ListWatercourses(context.Context, string, string, bool) ([]models.Watercourse, error) {
	return v.vode, nil
}

// crtaGeoJSON je crta s km točkama po nasipu (km → dužina)
func crtaGeoJSON(lat float64, od, do float64, kmTocke map[string]float64) string {
	s := fmt.Sprintf(`{"type":"FeatureCollection","features":[{"type":"Feature","properties":{"autor":"Ana Anić"},`+
		`"geometry":{"type":"LineString","coordinates":[[%g,%g],[%g,%g]]}}`, od, lat, do, lat)
	for km, lon := range kmTocke {
		s += fmt.Sprintf(`,{"type":"Feature","properties":{"tip":"km","km":%q},"geometry":{"type":"Point","coordinates":[%g,%g]}}`, km, lon, lat)
	}
	return s + `]}`
}

// okolinaProvjereDionica: dvije dionice BP 91 na Ravnoj s nasipima,
// objektima i letvama, tako da se pojavi svaka vrsta nalaza
func okolinaProvjereDionica() (IzvoriRegistara, map[string]uuid.UUID) {
	id := map[string]uuid.UUID{}
	for _, ime := range []string{"ravnica", "dug", "ustava", "crpka", "letva", "bez-koordinata"} {
		id[ime] = uuid.New()
	}
	voda := `{"type":"FeatureCollection","features":[{"type":"Feature","properties":{},` +
		`"geometry":{"type":"LineString","coordinates":[[17.9,45],[18.4,45]]}},` +
		tockaRkm(18, 20, "kalibrirano") + `,` + tockaRkm(18.15, 10, "kalibrirano") + `,` + tockaRkm(18.3, 0, "kalibrirano") + `]}`
	objekti := []models.Structure{
		{ID: id["ravnica"], Name: "Ravnica", Geometry: crtaGeoJSON(45.001, lonRavne(12.5), lonRavne(9.5),
			map[string]float64{"0+000": lonRavne(12.5), "2+500": lonRavne(9.5)})},
		{ID: id["dug"], Name: "Dug", Geometry: crtaGeoJSON(45.001, lonRavne(14), lonRavne(13), nil)},
		{ID: id["ustava"], Name: "Ustava Mala", Latitude: new(45.003), Longitude: new(lonRavne(11))},
		{ID: id["crpka"], Name: "Crpka", Geometry: `{"type":"Feature","geometry":{"type":"Point","coordinates":[18.135,45.001]}}`},
	}
	letve := []models.Station{
		{ID: id["letva"], Name: "Ravnica letva", WatercourseCode: "p-ravna", Stationing: "rkm 11+800",
			Latitude: new(45.0005), Longitude: new(lonRavne(11.5))},
		{ID: id["bez-koordinata"], Name: "Letva bez koordinata", WatercourseCode: "p-ravna"},
	}
	ravnica := models.PartEmbankment{StructureID: id["ravnica"].String(), Name: "Ravnica", WaterFrom: new(10.0), WaterTo: new(12.5),
		EmbFrom: new(0.0), EmbTo: new(2.5)}
	dug := models.PartEmbankment{StructureID: id["dug"].String(), Name: "Dug", WaterFrom: new(12.4), WaterTo: new(14.0),
		EmbFrom: new(0.0), EmbTo: new(2.0)}
	bezVeze := models.PartEmbankment{Name: "Bez veze", WaterFrom: new(9.0), WaterTo: new(10.2)}
	dionice := []models.Section{
		{Code: "P.91.1", AreaID: 91, Parts: []models.SectionPart{
			{Seq: 1, WatercourseCode: "p-ravna", KmFrom: new(10.0), KmTo: new(12.5), Bank: "L",
				Embankments: []models.PartEmbankment{ravnica, bezVeze, {Name: "Bez km"}},
				Objects: []models.PartObject{{StructureID: id["ustava"].String(), Name: "Ustava Mala", Stationing: new(11.0)},
					{StructureID: id["crpka"].String(), Name: "Crpka", Stationing: new(1.0), OnEmbankment: "ravnica"},
					{Name: "Propust bez veze"}},
				StationIDs: []string{id["letva"].String(), id["bez-koordinata"].String()}},
			{Seq: 2, WatercourseCode: "p-ravna", KmFrom: new(12.4), KmTo: new(14.0), Bank: "L",
				Embankments: []models.PartEmbankment{dug}, StationIDs: []string{id["letva"].String()}},
		}},
		{Code: "P.91.2", AreaID: 91, Parts: []models.SectionPart{
			{Seq: 1, WatercourseCode: "p-ravna", KmFrom: new(14.8), KmTo: new(16.0), Bank: "LD"},
			{Seq: 2},
		}},
	}
	return IzvoriRegistara{Dionice: lazniRegistri{dionice: dionice}, Objekti: lazniRegistri{objekti: objekti},
		Letve: lazneLetve{postaje: letve}, Vode: vodeProvjere{vode: []models.Watercourse{{Code: "p-ravna", Name: "Ravna", Geometry: voda}}}}, id
}

// provjeriDionice zove check_sections izravno
func provjeriDionice(t *testing.T, iz IzvoriRegistara, ulaz string) ProvjeraDionicaJa {
	t.Helper()
	rez, err := iz.checkSections(context.Background(), Korisnik{}, json.RawMessage(ulaz))
	if err != nil {
		t.Fatalf("check_sections %s: %v", ulaz, err)
	}
	return rez.(ProvjeraDionicaJa)
}

// Svaka vrsta nalaza s razlikom u metrima, najveća prva, i ono što se
// nije dalo provjeriti
func TestCheckSectionsNalazi(t *testing.T) {
	iz, _ := okolinaProvjereDionica()
	out := provjeriDionice(t, iz, `{"area":91}`)
	nadjeno := map[string]int{}
	for _, n := range out.Findings {
		nadjeno[n.Kind+" "+n.Name] = n.DiffM
	}
	ocekivano := map[string][2]int{
		nalazPreklop + " P.91.1/1":         {100, 100},
		nalazRupa + " P.91.1/2":            {800, 800},
		nalazNasipiPreklop + " Bez veze":   {200, 200},
		nalazNasipiPreklop + " Ravnica":    {100, 100},
		nalazNasipIzvan + " Bez veze":      {1000, 1000},
		nalazKrajNasipa + " Ravnica":       {500, 500},
		nalazDuljinaNasipa + " Dug":        {800, 840},
		nalazObjektDaleko + " Ustava Mala": {215, 230},
		nalazObjektKm + " Crpka":           {250, 250},
	}
	for k, raspon := range ocekivano {
		if d, ok := nadjeno[k]; !ok || d < raspon[0] || d > raspon[1] {
			t.Errorf("nalaz %s: %d (ima %v)", k, d, ok)
		}
	}
	if out.Total != len(ocekivano) || out.More != 0 || out.Findings[0].DiffM != 1000 || out.ByKind[nalazNasipiPreklop] != 2 {
		t.Errorf("ukupno %d, još %d, prvi %+v, po vrsti %v", out.Total, out.More, out.Findings[0], out.ByKind)
	}
	if out.Checked != (ProvjerenoDionicaJa{Sections: 2, Parts: 4, Embankments: 3, Structures: 2, Stations: 1}) {
		t.Errorf("provjereno: %+v", out.Checked)
	}
	razlozi := map[string]int{}
	for _, n := range out.Unchecked {
		razlozi[n.Reason] = n.Count
	}
	for _, r := range []string{"poddionica bez vode ili km od–do", "nasip nije vezan na registar objekata", "nasip bez km uz vodu",
		"na nasipu nisu ucrtani km (treba barem dvije točke km)", "objekt nije vezan na registar objekata", "letva nema koordinate"} {
		if razlozi[r] != 1 {
			t.Errorf("neprovjereno %q: %d (%v)", r, razlozi[r], razlozi)
		}
	}
	b, err := json.Marshal(out)
	if err != nil || strings.Contains(string(b), "Ana Anić") || out.Tolerances != (TolerancijeJa{Gap: 50, OffLine: 100, End: 200, Station: 500, StationKm: 500}) {
		t.Errorf("odgovor: %v %s", err, b)
	}
}

// Tolerancije su ulaz: veće tolerancije ne javljaju manja neslaganja,
// a izvan granica se svode na granicu
func TestCheckSectionsTolerancije(t *testing.T) {
	iz, _ := okolinaProvjereDionica()
	out := provjeriDionice(t, iz, `{"section":"P.91.1","gap_m":5000,"off_line_m":400,"end_m":900}`)
	for _, n := range out.Findings {
		if n.DiffM <= 400 && n.Kind != nalazRupa {
			t.Errorf("nalaz ispod tolerancije: %+v", n)
		}
	}
	if out.Scope != "dionica P.91.1" || out.Tolerances != (TolerancijeJa{Gap: 5000, OffLine: 400, End: 900, Station: 500, StationKm: 500}) {
		t.Errorf("opseg %q, tolerancije %+v", out.Scope, out.Tolerances)
	}
	// letva 55 m od crte vode: sa zadanih 500 m nije nalaz, s 20 m jest
	if n := provjeriDionice(t, iz, `{"area":91,"station_m":20}`).ByKind[nalazLetvaDaleko]; n != 1 {
		t.Errorf("letva daleko uz station_m 20: %d", n)
	}
	if u := (upitProvjereDionica{GapM: new(0), EndM: new(99999)}).tolerancije(); u.Gap != 1 || u.End != najviseTolerancijeM {
		t.Errorf("granice tolerancija: %+v", u)
	}
}

// Puno nalaza: najviše 40, ostatak se broji
func TestCheckSectionsNajvise40(t *testing.T) {
	iz, _ := okolinaProvjereDionica()
	var dijelovi []models.SectionPart
	for i := range 50 {
		dijelovi = append(dijelovi, models.SectionPart{Seq: i + 1, WatercourseCode: "p-ravna", Bank: "D",
			KmFrom: new(float64(i) * 0.3), KmTo: new(float64(i)*0.3 + 0.1)})
	}
	iz.Dionice = lazniRegistri{dionice: []models.Section{{Code: "P.92.1", AreaID: 92, Parts: dijelovi}}}
	out := provjeriDionice(t, iz, `{"area":92}`)
	if len(out.Findings) != najviseNalazaDionica || out.Total != 49 || out.More != 9 {
		t.Errorf("nalaza %d, ukupno %d, još %d", len(out.Findings), out.Total, out.More)
	}
}

// Kriv ulaz i kvar registra: greška, ne prazan popis
func TestCheckSectionsGreske(t *testing.T) {
	iz, _ := okolinaProvjereDionica()
	ctx := context.Background()
	var gu *GreskaUpita
	for _, ulaz := range []string{`{}`, `{"area":91,"section":"P.91.1"}`, `{"area":7}`, `{"area":"x"}`, `{"area":-3}`} {
		ziv := iz
		if ulaz == `{"area":7}` {
			ziv.Dionice = lazniRegistri{}
		}
		if _, err := ziv.checkSections(ctx, Korisnik{}, json.RawMessage(ulaz)); !errors.As(err, &gu) {
			t.Errorf("%s: %v", ulaz, err)
		}
	}
	kvar := errors.New("baza zaključana")
	for ime, z := range map[string]IzvoriRegistara{
		"dionice": {Dionice: lazniRegistri{popisDio: kvar}, Objekti: iz.Objekti, Letve: iz.Letve, Vode: iz.Vode},
		"objekti": {Dionice: iz.Dionice, Objekti: lazniRegistri{popisObj: kvar}, Letve: iz.Letve, Vode: iz.Vode},
		"letve":   {Dionice: iz.Dionice, Objekti: iz.Objekti, Letve: lazneLetve{popis: kvar}, Vode: iz.Vode},
		"vode":    {Dionice: iz.Dionice, Objekti: iz.Objekti, Letve: iz.Letve, Vode: vodeSKvarom{}},
	} {
		if _, err := z.checkSections(ctx, Korisnik{}, json.RawMessage(`{"area":91}`)); err == nil || errors.As(err, &gu) {
			t.Errorf("kvar %s: %v", ime, err)
		}
	}
}

// Rubovi crte nasipa i toka: km kao broj, nasip bez crte, km izvan
// ucrtanih, točka izvan km vode
func TestCrtaNasipaRubovi(t *testing.T) {
	n := citajNasip(`{"type":"FeatureCollection","features":[` +
		`{"type":"Feature","geometry":{"type":"LineString","coordinates":[[18,45],[18.1,45]]}},` +
		`{"type":"Feature","properties":{"tip":"km","km":0},"geometry":{"type":"Point","coordinates":[18,45]}},` +
		`{"type":"Feature","properties":{"tip":"km","km":7.9},"geometry":{"type":"Point","coordinates":[18.1,45]}},` +
		`{"type":"Feature","properties":{"tip":"km","km":true},"geometry":{"type":"Point","coordinates":[18.05,45]}}]}`)
	if !n.valjano || n.max != 7.9 {
		t.Fatalf("nasip: %+v", n)
	}
	if _, _, razlog := n.krajevi(new(1.0), new(9.0)); razlog != "km po nasipu su izvan km ucrtanih na nasipu" {
		t.Errorf("km izvan: %q", razlog)
	}
	if k, ok := n.km([2]float64{18.05, 45.001}); !ok || k < 3.9 || k > 4.0 {
		t.Errorf("km na nasipu: %v %v", k, ok)
	}
	if prazan := citajNasip(`nije json`); prazan.linija != nil || prazan.valjano {
		t.Errorf("pokvaren nasip: %+v", prazan)
	}
	if _, ok := (crtaNasipa{}).km([2]float64{18, 45}); ok {
		t.Error("km bez kalibracije")
	}
	if _, _, ok := (tokVode{}).rkm([2]float64{18, 45}); ok {
		t.Error("rkm bez crte")
	}
	if x, ok := tockaObjekta(models.Structure{Geometry: "pokvareno", Latitude: new(45.0), Longitude: new(18.0)}); !ok || x[0] != 18 {
		t.Errorf("pokvarena geometrija objekta: %v %v", x, ok)
	}
	if _, ok := tockaObjekta(models.Structure{}); ok {
		t.Error("objekt bez ičega ima točku")
	}
	bezKm := tokVode{imaCrtu: true, linija: [][2]float64{{18, 45}, {18.1, 45}}}
	if _, odM, ok := bezKm.rkm([2]float64{18.05, 45.001}); ok || odM < 100 || odM > 120 {
		t.Errorf("voda bez km: %v %v", odM, ok)
	}
	p := &provjeraDionica{tol: TolerancijeJa{Gap: 50}}
	p.nasipUnutarPoddionice(models.Section{}, models.SectionPart{}, models.PartEmbankment{WaterFrom: new(1.0), WaterTo: new(2.0)})
	if len(p.nalazi) != 0 {
		t.Errorf("poddionica bez km: %+v", p.nalazi)
	}
}

// Vrlo duga vijugava crta i s max_points 20 stane u 20 točaka (nalaz
// PROVJERE uz #978: tolerancija je stajala na 0,1°)
func TestPojednostavljenoDugaCrta(t *testing.T) {
	var crta [][2]float64
	for i := range 400 {
		crta = append(crta, [2]float64{14 + 0.02*float64(i), 45 + 0.3*float64(i%2)})
	}
	oblici, tolerancija := pojednostavljeno([]oblik{{vrsta: "LineString", crte: [][][2]float64{crta}}}, 20)
	if n := brojTocaka(oblici); n > 20 || tolerancija <= 11100 {
		t.Errorf("točaka %d, tolerancija %d m", n, tolerancija)
	}
}

// check_sections je samo za /mcp
func TestCheckSectionsSamoMCP(t *testing.T) {
	if a := alatCheckSections(IzvoriRegistara{}); !a.SamoMCP || !a.SamoCita || a.Modul != models.ModuleRegisters {
		t.Errorf("alat: %+v", a)
	}
}

// Što se ne da provjeriti: nepoznat i neucrtan nasip, voda bez crte,
// kraj nasipa izvan km vode, nepoznat nasip objekta, letva bez rkm i
// letva izvan km vode
func TestCheckSectionsNeprovjereno(t *testing.T) {
	iz, id := okolinaProvjereDionica()
	neucrtan, predug := uuid.New(), uuid.New()
	objekti := append(iz.Objekti.(lazniRegistri).objekti, models.Structure{ID: neucrtan, Name: "Neucrtan"},
		models.Structure{ID: predug, Name: "Predug", Geometry: crtaGeoJSON(45.001, lonRavne(1), 18.35, nil)})
	bezRkm, izvan, bezToka := uuid.New(), uuid.New(), uuid.New()
	letve := append(iz.Letve.(lazneLetve).postaje,
		models.Station{ID: bezRkm, Name: "Bez rkm", WatercourseCode: "p-ravna", Stationing: "nkm 3", Latitude: new(45.0), Longitude: new(18.2)},
		models.Station{ID: izvan, Name: "Izvan", WatercourseCode: "p-ravna", Stationing: "rkm 0+100", Latitude: new(45.0), Longitude: new(18.35)},
		models.Station{ID: bezToka, Name: "Bez toka", WatercourseCode: "p-nema", Latitude: new(45.0), Longitude: new(18.2)})
	iz.Objekti, iz.Letve = lazniRegistri{objekti: objekti}, lazneLetve{postaje: letve}
	iz.Dionice = lazniRegistri{dionice: []models.Section{{Code: "P.91.3", AreaID: 91, Parts: []models.SectionPart{
		{Seq: 1, WatercourseCode: "p-nema", KmFrom: new(1.0), KmTo: new(2.0),
			Embankments: []models.PartEmbankment{
				{StructureID: uuid.NewString(), Name: "Nepoznat", WaterFrom: new(1.0), WaterTo: new(2.0)},
				{StructureID: neucrtan.String(), Name: "Neucrtan", WaterFrom: new(1.0), WaterTo: new(2.0), EmbFrom: new(0.0), EmbTo: new(1.0)}},
			Objects:    []models.PartObject{{StructureID: id["ustava"].String(), Name: "Ustava bez crte"}},
			StationIDs: []string{bezToka.String()}},
		{Seq: 2, WatercourseCode: "p-ravna", KmFrom: new(0.5), KmTo: new(1.0), Bank: "D",
			Embankments: []models.PartEmbankment{{StructureID: predug.String(), Name: "Predug", WaterFrom: new(0.0), WaterTo: new(1.0)}},
			Objects: []models.PartObject{{StructureID: id["crpka"].String(), Name: "Crpka", Stationing: new(1.0), OnEmbankment: "Nema takvog"},
				{StructureID: id["crpka"].String(), Name: "Crpka kod nasipa", Stationing: new(1.0), OnEmbankment: "Predug"}},
			StationIDs: []string{bezRkm.String(), izvan.String()}},
	}}}}
	out := provjeriDionice(t, iz, `{"section":"P.91.3"}`)
	razlozi := map[string]int{}
	for _, n := range out.Unchecked {
		razlozi[n.Reason] = n.Count
	}
	for _, r := range []string{"nasipa nema u registru objekata", "nasip nije ucrtan na karti", "voda nije ucrtana",
		"kraj nasipa pada izvan km ucrtanih na vodi", "uz objekt nema ucrtane vode ni nasipa",
		"km objekta se ne da izmjeriti na karti (nema ucrtanih km)", "stacionaža letve nije km uz vodu (rkm, pkm, bkm ili kkm)",
		"letva je izvan km ucrtanih na vodi"} {
		if razlozi[r] == 0 {
			t.Errorf("neprovjereno %q nije javljeno (%v)", r, razlozi)
		}
	}
	if obale("")[0] != "?" || len(obale("dl")) != 2 {
		t.Errorf("obale: %v %v", obale(""), obale("dl"))
	}
}

// Poruke za kriv ulaz: decimalni broj metara i nepoznat parametar
func TestCheckSectionsPorukeUlaza(t *testing.T) {
	iz, _ := okolinaProvjereDionica()
	for ulaz, ocekivano := range map[string]string{
		`{"area":91,"gap_m":50.5}`:    "Parametar gap_m mora biti cijeli broj, bez decimala",
		`{"area":91,"tolerance":100}`: "Parametar tolerance ne postoji u alatu check_sections. Dopušteni su: area, section, gap_m",
		`{"area":-3}`:                 "mora biti 1 ili veći, a zadan je -3",
		`nije json`:                   "nije valjan JSON objekt",
	} {
		_, err := iz.checkSections(context.Background(), Korisnik{}, json.RawMessage(ulaz))
		if err == nil || !strings.Contains(err.Error(), ocekivano) {
			t.Errorf("%s: %v", ulaz, err)
		}
	}
	if err := procitajUlazStrogo("check_sections", nil, &upitProvjereDionica{}); err != nil {
		t.Errorf("prazan ulaz: %v", err)
	}
}

// U poddionici uz obje obale nasipi l.o. i d.o. ne preklapaju se; nasip
// bez obale se ne uspoređuje; sporedni nasip se samo broji, a rupa između
// dviju poddionica LD javlja se jednom
func TestCheckSectionsObalaNasipa(t *testing.T) {
	iz, _ := okolinaProvjereDionica()
	nasip := func(ime string) models.PartEmbankment {
		return models.PartEmbankment{Name: ime, WaterFrom: new(1.0), WaterTo: new(3.0)}
	}
	iz.Dionice = lazniRegistri{dionice: []models.Section{{Code: "P.94.1", AreaID: 94, Parts: []models.SectionPart{
		{Seq: 1, WatercourseCode: "p-ravna", KmFrom: new(1.0), KmTo: new(3.0), Bank: "LD", Embankments: []models.PartEmbankment{
			nasip("Ravna l.o."), nasip("Ravna d.o."), nasip("Sekundarni nasip Ravna lijeva obala"), nasip("Ravna bez obale")}},
		{Seq: 2, WatercourseCode: "p-ravna", KmFrom: new(4.0), KmTo: new(5.0), Bank: "dl"},
	}}}}
	out := provjeriDionice(t, iz, `{"area":94}`)
	if out.ByKind[nalazNasipiPreklop] != 0 || out.ByKind[nalazRupa] != 1 {
		t.Fatalf("nalazi: %+v", out.Findings)
	}
	for _, n := range out.Findings {
		if n.Kind == nalazRupa && !strings.Contains(n.Detail, "obala LD") {
			t.Errorf("rupa LD: %q", n.Detail)
		}
	}
	razlozi := map[string]NeprovjerenoJa{}
	for _, n := range out.Unchecked {
		razlozi[n.Reason] = n
	}
	if n := razlozi[razlogObaleNasipa]; n.Count != 1 || n.Examples[0] != "P.94.1/1, Ravna bez obale" {
		t.Errorf("bez obale: %+v", n)
	}
	if n := razlozi[razlogSporednogPara]; n.Count != 1 || !strings.Contains(n.Examples[0], "Sekundarni") {
		t.Errorf("sporedni: %+v", n)
	}
	for ime, ob := range map[string]string{"Nasip L. O. Drava": "L", "desnoobalni nasip": "D", "Desna obala": "D",
		"nasip": "", "l.o. i d.o.": "", "Prod.o.": "", "Lijevi nasip Drave": "L", "Desni nasip": "D",
		"Nasip Lijevi Dubrovčak": "", "Desno Trebarjevo": "", "Lijevo Trebarjevo – Desno Trebarjevo": "", "Lijevi savski nasip": "L",
		"Desna obala Save": "D", "lijevoobalni": "L"} {
		if g := obalaIzNaziva(ime); g != ob {
			t.Errorf("obala %q: %q", ime, g)
		}
	}
}

// letveRavne su letve na Ravnoj: na karti na km naKarti, upisane na km upisano
func letveRavne(naKarti, upisano []float64) ([]models.Station, []string) {
	var letve []models.Station
	var ids []string
	for i := range naKarti {
		id := uuid.New()
		ids = append(ids, id.String())
		letve = append(letve, models.Station{ID: id, Name: fmt.Sprintf("Letva %d", i+1), WatercourseCode: "p-ravna",
			Stationing: "rkm " + models.FormatStationing(upisano[i]), Latitude: new(45.0005), Longitude: new(lonRavne(naKarti[i]))})
	}
	return letve, ids
}

// Letve Ravne su na karti 2 km uzvodnije: jedan nalaz za vodu, a letva
// samo kad odstupa i od upisa i od ostalih; letva koja se slaže s kartom
// ne izlazi, a medijan se računa od svih letava vode u registru
func TestCheckSectionsKalibracijaLetava(t *testing.T) {
	iz, _ := okolinaProvjereDionica()
	letve, ids := letveRavne([]float64{3, 5, 7, 9, 15, 17}, []float64{1, 3, 5, 7, 12.2, 17})
	// letva 6 km od crte vode ne ulazi u medijan ni u raspon
	daleko := models.Station{ID: uuid.New(), Name: "Daleko", WatercourseCode: "p-ravna", Stationing: "rkm 19+000",
		Latitude: new(45.06), Longitude: new(lonRavne(10))}
	iz.Letve = lazneLetve{postaje: append(letve, daleko)}
	// u opsegu su samo letve 5 i 6; ostale su u registru
	iz.Dionice = lazniRegistri{dionice: []models.Section{{Code: "P.93.1", AreaID: 93, Parts: []models.SectionPart{
		{Seq: 1, WatercourseCode: "p-ravna", KmFrom: new(0.0), KmTo: new(20.0), Bank: "L", StationIDs: ids[4:]}}}}}
	out := provjeriDionice(t, iz, `{"area":93}`)
	if out.Total != 2 || out.Findings[0].Kind != nalazKalibracija || out.Findings[0].Name != "Ravna" ||
		out.Findings[0].DiffM < 1990 || out.Findings[0].DiffM > 2010 ||
		!strings.Contains(out.Findings[0].Detail, "medijan 2,0 km uzvodnije (6 letava, razlike karta − upis od 0,0 do 2,8 km)") {
		t.Fatalf("nalazi: %+v", out.Findings)
	}
	if n := out.Findings[1]; n.Kind != nalazLetvaKm || n.Name != "Letva 5" || n.DiffM < 790 || n.DiffM > 810 {
		t.Errorf("letva: %+v", n)
	}
	if out := provjeriDionice(t, iz, `{"area":93,"station_km_m":3000}`); out.Total != 0 || out.Tolerances.StationKm != 3000 {
		t.Errorf("uz station_km_m 3000: %+v", out.Findings)
	}
	if smjerPomaka(-1.215) != "1,2 km nizvodnije" || medijan([]float64{-2, -1, 1, 2}) != 0 || medijan([]float64{1, 2, 3}) != 2 {
		t.Errorf("smjer %q", smjerPomaka(-1.215))
	}
}

// Dvije letve na vodi: nema pomaka vode, letva se javlja po svojoj razlici
func TestCheckSectionsDvijeLetve(t *testing.T) {
	iz, _ := okolinaProvjereDionica()
	letve, ids := letveRavne([]float64{3, 5}, []float64{1, 4.9})
	iz.Letve = lazneLetve{postaje: letve}
	iz.Dionice = lazniRegistri{dionice: []models.Section{{Code: "P.93.1", AreaID: 93, Parts: []models.SectionPart{
		{Seq: 1, WatercourseCode: "p-ravna", KmFrom: new(0.0), KmTo: new(20.0), Bank: "L", StationIDs: ids}}}}}
	out := provjeriDionice(t, iz, `{"area":93}`)
	if out.Total != 1 || out.ByKind[nalazLetvaKm] != 1 || out.Findings[0].Name != "Letva 1" || out.Findings[0].DiffM < 1990 {
		t.Errorf("nalazi: %+v", out.Findings)
	}
}

// Letve na potoku stoje na pkm i provjeravaju se kad na potoku ima
// ucrtanih km: dobra letva nema nalaza, a letva 600 m dalje od upisanog km
// ima. Letva na rkm provjerava se i na potoku. pkm na rijeci, potok bez km
// i letva bez stacionaže kažu što fali.
func TestCheckSectionsLetvaNaPotoku(t *testing.T) {
	iz, _ := okolinaProvjereDionica()
	potok := `{"type":"FeatureCollection","features":[{"type":"Feature","properties":{},` +
		`"geometry":{"type":"LineString","coordinates":[[17.9,45],[18.4,45]]}},` +
		tockaRkm(18, 20, "kalibrirano") + `,` + tockaRkm(18.3, 0, "kalibrirano") + `]}`
	bezKm := `{"type":"FeatureCollection","features":[{"type":"Feature","properties":{},` +
		`"geometry":{"type":"LineString","coordinates":[[17.9,45],[18.4,45]]}}]}`
	iz.Vode = vodeProvjere{vode: append(iz.Vode.(vodeProvjere).vode,
		models.Watercourse{Code: "p-potok", Name: "Potok Lipa", Kind: "potok", Geometry: potok},
		models.Watercourse{Code: "p-jarak", Name: "Jarak", Kind: "kanal", Geometry: bezKm})}
	letva := func(ime, voda, stac string, rkm float64) models.Station {
		return models.Station{ID: uuid.New(), Name: ime, WatercourseCode: voda, Stationing: stac,
			Latitude: new(45.0005), Longitude: new(lonRavne(rkm))}
	}
	letve := []models.Station{letva("Lipa gornja", "p-potok", "pkm 15,00", 15), letva("Lipa donja", "p-potok", "pkm 5,6", 5),
		letva("Ravna na pkm", "p-ravna", "pkm 8,00", 8), letva("Jarak", "p-jarak", "kkm 3+000", 3),
		letva("Bez stacionaže", "p-potok", "", 12), letva("Lipa na rkm", "p-potok", "rkm 10,0", 10)}
	var ids []string
	for _, l := range letve {
		ids = append(ids, l.ID.String())
	}
	iz.Letve = lazneLetve{postaje: letve}
	iz.Dionice = lazniRegistri{dionice: []models.Section{{Code: "P.91.4", AreaID: 91, Parts: []models.SectionPart{
		{Seq: 1, WatercourseCode: "p-potok", KmFrom: new(0.0), KmTo: new(20.0), StationIDs: ids}}}}}
	out := provjeriDionice(t, iz, `{"section":"P.91.4"}`)
	razlozi := map[string][]string{}
	for _, n := range out.Unchecked {
		razlozi[n.Reason] = n.Examples
	}
	for r, letva := range map[string]string{"letva je na pkm, a km na vodi su rkm": "Ravna na pkm",
		"na vodi nisu ucrtani km (treba barem dvije km točke)": "Jarak", "letva nema stacionažu": "Bez stacionaže"} {
		if !slices.Contains(razlozi[r], letva) {
			t.Errorf("neprovjereno %q bez letve %s: %v", r, letva, razlozi)
		}
	}
	// letva na rkm uz potok s pkm točkama provjerava se kao i na rijeci
	if len(razlozi) != 3 || out.Checked.Stations != 6 {
		t.Errorf("neprovjereno %v, letava %d", razlozi, out.Checked.Stations)
	}
	var km []string
	for _, n := range out.Findings {
		if n.Kind == nalazLetvaKm {
			km = append(km, n.Name+": "+n.Detail)
		}
	}
	if len(km) != 1 || !strings.Contains(km[0], "Lipa donja: letva je na karti na pkm 5+000, a upisana je na pkm 5+600 (razlika 600 m)") {
		t.Errorf("nalazi km letava: %v", km)
	}
}

// Letve na pkm ulaze u medijan pomaka vode kao letve na rkm: tri letve
// potoka 2 km uzvodnije od upisa daju jedan nalaz za potok
func TestCheckSectionsKalibracijaPotoka(t *testing.T) {
	iz, _ := okolinaProvjereDionica()
	potok := `{"type":"FeatureCollection","features":[{"type":"Feature","properties":{},` +
		`"geometry":{"type":"LineString","coordinates":[[17.9,45],[18.4,45]]}},` +
		tockaRkm(18, 20, "kalibrirano") + `,` + tockaRkm(18.3, 0, "kalibrirano") + `]}`
	iz.Vode = vodeProvjere{vode: []models.Watercourse{{Code: "p-potok", Name: "Potok Lipa", Kind: "potok", Geometry: potok}}}
	var letve []models.Station
	var ids []string
	for i, km := range []float64{3, 5, 7} {
		l := models.Station{ID: uuid.New(), Name: fmt.Sprintf("Lipa %d", i+1), WatercourseCode: "p-potok",
			Stationing: "pkm " + models.FormatStationing(km-2), Latitude: new(45.0005), Longitude: new(lonRavne(km))}
		letve, ids = append(letve, l), append(ids, l.ID.String())
	}
	iz.Letve = lazneLetve{postaje: letve}
	iz.Dionice = lazniRegistri{dionice: []models.Section{{Code: "P.93.2", AreaID: 93, Parts: []models.SectionPart{
		{Seq: 1, WatercourseCode: "p-potok", KmFrom: new(0.0), KmTo: new(20.0), StationIDs: ids}}}}}
	out := provjeriDionice(t, iz, `{"area":93}`)
	if out.Total != 1 || out.Findings[0].Kind != nalazKalibracija || out.Findings[0].Name != "Potok Lipa" ||
		out.Findings[0].DiffM < 1990 || out.Findings[0].DiffM > 2010 {
		t.Fatalf("nalazi: %+v", out.Findings)
	}
}
