package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"gocop/internal/models"
)

// okolinaGeometrije je okolina registara s izmišljenom geometrijom: Ravna
// teče cik-cak 0,3° prema istoku (oko 24,2 km) s rkm 20 na početku i 0 na kraju,
// nasip Dvojnik ima dvije crte i km točke, letva Ravnica koordinate, a
// datoteka granica BP 91 i sektor P
func okolinaGeometrije(t *testing.T) (*okolinaRegistara, *Servis) {
	t.Helper()
	o := novaOkolinaRegistara(t)
	var tok [][2]float64
	for i := range 101 {
		tok = append(tok, [2]float64{18 + 0.003*float64(i), 45 + 0.0005*float64(i%2)})
	}
	crta, err := json.Marshal(tok)
	if err != nil {
		t.Fatal(err)
	}
	voda := `{"type":"FeatureCollection","features":[` +
		`{"type":"Feature","properties":{},"geometry":{"type":"LineString","coordinates":` + string(crta) + `}},` +
		tockaRkm(18, 20, "kalibrirano") + `,` + tockaRkm(18.3, 0, "kalibrirano") + `,` + tockaRkm(18.15, 3, "orijentacijski")
	for i := 1; i < 20; i++ {
		voda += `,` + tockaRkm(18+0.3*float64(20-i)/20, float64(i), "kalibrirano")
	}
	voda += `]}`
	nasip := `{"type":"FeatureCollection","features":[` +
		`{"type":"Feature","properties":{"autor":"Ana Anić"},"geometry":{"type":"MultiLineString","coordinates":` +
		`[[[18.03,45.001],[18.045,45.001]],[[18.046,45.001],[18.06,45.001]]]}},` +
		`{"type":"Feature","properties":{"tip":"km","km":"0+000"},"geometry":{"type":"Point","coordinates":[18.03,45.001]}}]}`
	for _, q := range [][]any{
		{`UPDATE watercourses SET geometry = ? WHERE code = ?`, voda, "p-ravna"},
		{`UPDATE structures SET geometry = ? WHERE code = ?`, nasip, "p-nasip-dvojnik-1"},
		{`UPDATE stations SET latitude = ?, longitude = ? WHERE code = ?`, 45.0012, 18.0912, "p-ravnica"},
	} {
		if _, err := o.baza.Exec(q[0].(string), q[1:]...); err != nil {
			t.Fatal(err)
		}
	}
	iz := o.izvori()
	iz.Granice = func(datoteka string) ([]byte, error) {
		switch datoteka {
		case graniceBP:
			return []byte(`{"type":"FeatureCollection","features":[{"type":"Feature","properties":{"bp":91,"naziv":"Mali sliv Proba",` +
				`"rukovoditelj":"Ana Anić"},"geometry":{"type":"Polygon","coordinates":[[[18,45],[18.1,45],[18.1,45.1],[18,45]]]}}]}`), nil
		case graniceSektora:
			return []byte(`{"type":"FeatureCollection","features":[{"type":"Feature","properties":{"sektor":"P","vgo":"Probni odjel"},` +
				`"geometry":{"type":"MultiPolygon","coordinates":[[[[18,45],[18.2,45],[18.2,45.2],[18,45]]]]}}]}`), nil
		}
		return nil, nil
	}
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza), Alati: AlatiRegistara(iz)})
	if err != nil {
		t.Fatal(err)
	}
	return o, s
}

func tockaRkm(lon, rkm float64, status string) string {
	return fmt.Sprintf(`{"type":"Feature","properties":{"tip":"rkm","rkm":%g,"status":%q},"geometry":{"type":"Point","coordinates":[%g,45]}}`,
		rkm, status, lon)
}

// pozoviGeometriju zove get_geometry preko /mcp
func pozoviGeometriju(t *testing.T, s *Servis, ulaz string) GeometrijaJa {
	t.Helper()
	rez, err := s.Pozovi(context.Background(), korisnik("preglednik", false, preglednikSektora()), "get_geometry", json.RawMessage(ulaz), IzvorMCP)
	if err != nil {
		t.Fatalf("get_geometry %s: %v", ulaz, err)
	}
	return rez.(GeometrijaJa)
}

func TestGetGeometryObjektiILetve(t *testing.T) {
	_, s := okolinaGeometrije(t)
	n := pozoviGeometriju(t, s, `{"kind":"structure","id":"p-nasip-dvojnik-1"}`)
	g := string(n.GeoJSON)
	if n.Points != 5 || n.Source != izvorRegistar || n.LengthKm == nil || *n.LengthKm < 2.2 || *n.LengthKm > 2.3 ||
		!strings.Contains(g, `"MultiLineString"`) || !strings.Contains(g, `"km":"0+000"`) || strings.Contains(g, "Ana") {
		t.Errorf("nasip: %+v %s", n, g)
	}
	if u := pozoviGeometriju(t, s, `{"kind":"structure","id":"Ustava Ravnica"}`); u.Missing != "objekt nije ucrtan na karti" || u.GeoJSON != nil {
		t.Errorf("neucrtan objekt: %+v", u)
	}
	l := pozoviGeometriju(t, s, `{"kind":"station","id":"Ravnica"}`)
	if l.Source != izvorKoordinate || !strings.Contains(string(l.GeoJSON), `[18.0912,45.0012]`) || l.LengthKm != nil {
		t.Errorf("letva: %+v %s", l, l.GeoJSON)
	}
	if b := pozoviGeometriju(t, s, `{"kind":"station","id":"p-brdo"}`); b.Missing != "letva nema koordinate" {
		t.Errorf("letva bez koordinata: %+v", b)
	}
}

func TestGetGeometryVodaIDionica(t *testing.T) {
	_, s := okolinaGeometrije(t)
	v := pozoviGeometriju(t, s, `{"kind":"watercourse","id":"Ravna","max_points":20}`)
	if v.ID != "p-ravna" || v.Points > 20 || v.ToleranceM < 50 || v.LengthKm == nil || *v.LengthKm < 23.5 || *v.LengthKm > 25 {
		t.Errorf("voda: %+v", v)
	}
	if c := strings.Count(string(v.GeoJSON), `"tip":"rkm"`); c != 5 {
		t.Errorf("rkm točaka %d, prorijeđeno na 5: %s", c, v.GeoJSON)
	}
	if puna := pozoviGeometriju(t, s, `{"kind":"watercourse","id":"p-ravna"}`); puna.Points <= 20 || puna.ToleranceM != 10 {
		t.Errorf("voda bez granice točaka: %+v", puna)
	}
	if b := pozoviGeometriju(t, s, `{"kind":"watercourse","id":"p-brdska"}`); b.Missing != "voda nije ucrtana" {
		t.Errorf("voda bez crte: %+v", b)
	}
	d := pozoviGeometriju(t, s, `{"kind":"section","id":"p.91.1"}`)
	// rkm 10–12,5 na Ravnoj je 2,5/20 od 24,2 km crte, a ne 2,5 km
	if d.ID != "P.91.1" || d.Source != izvorIzToka || d.LengthKm == nil || *d.LengthKm < 2.9 || *d.LengthKm > 3.2 ||
		!strings.Contains(string(d.GeoJSON), `"poddionica":1`) || !strings.Contains(string(d.GeoJSON), `"obala":"L"`) {
		t.Errorf("dionica: %+v %s", d, d.GeoJSON)
	}
	b := pozoviGeometriju(t, s, `{"kind":"section","id":"P.92.1"}`)
	if b.Missing == "" || len(b.Notes) != 1 || !strings.Contains(b.Notes[0], "nema vode ili km") {
		t.Errorf("dionica bez km: %+v", b)
	}
}

func TestGetGeometryGranice(t *testing.T) {
	o, s := okolinaGeometrije(t)
	bp := pozoviGeometriju(t, s, `{"kind":"area","id":"BP 91"}`)
	if bp.Name != "Mali sliv Proba" || bp.Source != izvorDatoteka || !strings.Contains(string(bp.GeoJSON), `"Polygon"`) ||
		strings.Contains(string(bp.GeoJSON), "Ana") {
		t.Errorf("granica BP: %+v %s", bp, bp.GeoJSON)
	}
	if n := pozoviGeometriju(t, s, `{"kind":"area","id":"93"}`); n.Missing != "u datoteci granica branjenih područja nema 93" {
		t.Errorf("BP kojeg nema: %+v", n)
	}
	if sek := pozoviGeometriju(t, s, `{"kind":"sector","id":"p"}`); sek.Name != "Probni odjel" || !strings.Contains(string(sek.GeoJSON), `"MultiPolygon"`) {
		t.Errorf("sektor: %+v", sek)
	}
	bez, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza), Alati: AlatiRegistara(o.izvori())})
	if err != nil {
		t.Fatal(err)
	}
	if g := pozoviGeometriju(t, bez, `{"kind":"sector","id":"P"}`); g.Missing != "na ovom računalu nema datoteke granica sektora" {
		t.Errorf("bez datoteke: %+v", g)
	}
}

// Alat je samo za /mcp: s drugog izvora (Letvica) ne radi; krivi ulaz je
// pitanje modelu
func TestGetGeometrySamoMCPIKriviUlaz(t *testing.T) {
	_, s := okolinaGeometrije(t)
	k := korisnik("preglednik", false, preglednikSektora())
	if _, err := s.Pozovi(context.Background(), k, "get_geometry", json.RawMessage(`{"kind":"station","id":"p-ravnica"}`), "pomocnik"); !errors.Is(err, ErrAlatNedostupan) {
		t.Errorf("izvan /mcp: %v", err)
	}
	for _, ulaz := range []string{`{"kind":"planet","id":"x"}`, `{"kind":"area","id":"sjever"}`, `{"kind":"watercourse","id":"Nepostojeća"}`,
		`{"kind":"section","id":"P.99.9"}`, `{"kind":"structure","id":"nasip dvojnik"}`} {
		_, err := s.Pozovi(context.Background(), k, "get_geometry", json.RawMessage(ulaz), IzvorMCP)
		var gu *GreskaUpita
		if !errors.As(err, &gu) {
			t.Errorf("%s: %v", ulaz, err)
		}
	}
}

// Rubovi čitanja: pokvaren GeoJSON, jedna značajka, nepoznata geometrija,
// prsten bez površine, voda bez km i km izvan ucrtanih
func TestGeometrijaRubovi(t *testing.T) {
	if _, err := citajOblike([]byte("nije json")); err == nil {
		t.Error("pokvaren GeoJSON prošao")
	}
	o, err := citajOblike([]byte(`{"type":"Feature","properties":{"ime":"x"},"geometry":{"type":"Point","coordinates":[18,45]}}`))
	if err != nil || len(o) != 1 || len(o[0].svojstva) != 0 {
		t.Errorf("jedna značajka: %+v %v", o, err)
	}
	if o, err := citajOblike([]byte(`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"GeometryCollection"}},` +
		`{"type":"Feature"}]}`)); err != nil || len(o) != 0 {
		t.Errorf("nepoznata geometrija: %+v %v", o, err)
	}
	mali := oblik{vrsta: "MultiPolygon", poligoni: [][][][2]float64{{{{18, 45}, {18.00001, 45}, {18, 45.00001}, {18, 45}}},
		{{{18, 45}, {18.1, 45}, {18.1, 45.1}, {18, 45}}, {{18.01, 45.01}, {18.01001, 45.01}, {18.01, 45.01001}, {18.01, 45.01}}}}}
	if p := pojednostavi([]oblik{mali}, pocetnaTolerancija); len(p) != 1 || len(p[0].poligoni) != 1 || len(p[0].poligoni[0]) != 1 {
		t.Errorf("sitni poligon i rupa: %+v", p)
	}
	if tok := citajTok(""); tok.imaCrtu || tok.razlog() != "voda nije ucrtana" {
		t.Errorf("prazan tok: %+v", tok)
	}
	bezKm := citajTok(`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"LineString","coordinates":[[18,45],[18.1,45]]}}]}`)
	if !bezKm.imaCrtu || bezKm.valjano || !strings.Contains(bezKm.razlog(), "nisu ucrtani km") {
		t.Errorf("tok bez km: %+v", bezKm)
	}
	sKm := citajTok(`{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"LineString","coordinates":[[18,45],[18.1,45]]}},` +
		tockaRkm(18, 10, "kalibrirano") + `,` + tockaRkm(18.1, 0, "kalibrirano") + `]}`)
	if _, ok := sKm.dio(20, 30); ok || !sKm.valjano {
		t.Errorf("km izvan ucrtanih: %+v", sKm)
	}
	if prvoNeprazno(" ", "Ravna") != "Ravna" {
		t.Error("prvoNeprazno")
	}
}

// vodeSKvarom: registar voda ne odgovara
type vodeSKvarom struct{}

func (vodeSKvarom) ListWatercourses(context.Context, string, string, bool) ([]models.Watercourse, error) {
	return nil, errors.New("baza zaključana")
}

// Poddionica: km izvan ucrtanih, voda koje nema, tok pročitan jednom i
// kvar registra voda
func TestCrtaPoddionice(t *testing.T) {
	o, _ := okolinaGeometrije(t)
	iz := o.izvori()
	ctx := context.Background()
	tokovi := map[string]tokVode{}
	_, razlog, err := iz.crtaPoddionice(ctx, models.SectionPart{Seq: 2, WatercourseCode: "p-ravna", KmFrom: new(30.0), KmTo: new(40.0)}, tokovi)
	if err != nil || razlog != "km 30+000–40+000 su izvan km ucrtanih na vodi" || !tokovi["p-ravna"].valjano {
		t.Errorf("izvan km: %q %v", razlog, err)
	}
	if _, razlog, err := iz.crtaPoddionice(ctx, models.SectionPart{WatercourseCode: "p-nema", KmFrom: new(1.0), KmTo: new(2.0)}, tokovi); err != nil || razlog != "voda nije ucrtana" {
		t.Errorf("voda koje nema: %q %v", razlog, err)
	}
	iz.Vode = vodeSKvarom{}
	if _, _, err := iz.crtaPoddionice(ctx, models.SectionPart{WatercourseCode: "p-ravna", KmFrom: new(10.0), KmTo: new(11.0)}, tokovi); err != nil {
		t.Errorf("tok iz zapamćenih: %v", err)
	}
	if _, _, err := iz.crtaPoddionice(ctx, models.SectionPart{WatercourseCode: "p-brdska", KmFrom: new(1.0), KmTo: new(2.0)}, tokovi); err == nil {
		t.Error("kvar registra voda nije javljen")
	}
}

// Na /mcp alat samo za /mcp nosi oznaku u _meta, da ga drugi programi
// (sakupljač za trening Letvice) izostave; ostali alati je nemaju
func TestOznakaSamoMCPUPopisuAlata(t *testing.T) {
	samo, err := json.Marshal(alatMCP(alatGetGeometry(IzvoriRegistara{})))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(samo), `"_meta":{"gocop/samo-mcp":true}`) {
		t.Errorf("get_geometry bez oznake: %s", samo)
	}
	obican, err := json.Marshal(alatMCP(alatListWatercourses(IzvoriRegistara{})))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(obican), "_meta") {
		t.Errorf("običan alat s oznakom: %s", obican)
	}
}
