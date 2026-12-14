package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"gocop/internal/hydro"
	"gocop/internal/models"
)

// Granica točaka get_geometry: zadano i najviše
const (
	zadanoTocakaGeometrije   = 300
	najviseTocakaGeometrije  = 1000
	najmanjeTocakaGeometrije = 20
)

// Vrste zapisa koje get_geometry čita
const (
	geoObjekt  = "structure"
	geoLetva   = "station"
	geoVoda    = "watercourse"
	geoDionica = "section"
	geoBP      = "area"
	geoSektor  = "sector"
)

// Odakle je geometrija u odgovoru
const (
	izvorRegistar   = "registar (ucrtano na Karti)"
	izvorKoordinate = "koordinate iz registra"
	izvorIzToka     = "izvedeno iz crte vode između km poddionice; to nije crta nasipa"
	izvorDatoteka   = "datoteka granica na ovom računalu; ne ide razmjenom"
)

// Datoteke granica na disku čvora
const (
	graniceBP      = "branjena-podrucja"
	graniceSektora = "sektori"
)

func alatGetGeometry(iz IzvoriRegistara) Alat {
	return Alat{
		Ime: "get_geometry",
		Opis: "Zovi kad trebaš crtu ili točku jednog zapisa: objekta (nasip je crta s km po nasipu), letve, vode (crta s " +
			"točkama rkm), dionice (dio crte vode između km poddionice) ili granicu branjenog područja i sektora. " +
			"Vraća pojednostavljeni GeoJSON (WGS84, dužina pa širina, 5 decimala), broj točaka, toleranciju u metrima " +
			"i duljinu crte. Koordinate ne prepisuj korisniku; reci što je ucrtano i koliko je dugo. Kad crte nema, " +
			"missing kaže zašto.",
		Modul: models.ModuleRegisters, SamoCita: true, SamoMCP: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"kind":{"type":"string","enum":["structure","station","watercourse","section","area","sector"],` +
			`"description":"vrsta zapisa: objekt (i nasip), letva, voda, dionica, branjeno područje, sektor"},` +
			`"id":{"type":"string","description":"id, šifra ili naziv; za dionicu šifra (npr. B.16.1), za područje broj (16), za sektor oznaka (B)"},` +
			`"max_points":{"type":"integer","minimum":20,"maximum":1000,"description":"najviše točaka (zadano 300)"}},` +
			`"required":["kind","id"],"additionalProperties":false}`),
		Izvedi: iz.getGeometry,
	}
}

// upitGeometrije je ulaz alata get_geometry
type upitGeometrije struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	MaxPoints *int   `json:"max_points"`
}

// najvise točaka u odgovoru, unutar granica
func (u upitGeometrije) najvise() int {
	if u.MaxPoints == nil {
		return zadanoTocakaGeometrije
	}
	return max(najmanjeTocakaGeometrije, min(*u.MaxPoints, najviseTocakaGeometrije))
}

// GeometrijaJa je odgovor alata get_geometry
type GeometrijaJa struct {
	Kind       string          `json:"kind"`
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Source     string          `json:"source,omitempty"`
	GeoJSON    json.RawMessage `json:"geojson,omitempty"`
	Points     int             `json:"points,omitempty"`
	ToleranceM int             `json:"tolerance_m,omitempty"`
	LengthKm   *float64        `json:"length_km,omitempty"`
	Missing    string          `json:"missing,omitempty"` // zašto geometrije nema
	Notes      []string        `json:"notes,omitempty"`   // npr. poddionice bez crte
}

// zapisGeometrije je ono što vrsta zapisa daje prije pojednostavljenja
type zapisGeometrije struct {
	id, naziv, izvor, nema string
	oblici                 []oblik
	napomene               []string
}

func (iz IzvoriRegistara) getGeometry(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitGeometrije
	if err := procitajUlaz("get_geometry", ulaz, &u); err != nil {
		return nil, err
	}
	z, err := iz.zapisGeometrije(ctx, u)
	if err != nil {
		return nil, err
	}
	out := GeometrijaJa{Kind: u.Kind, ID: z.id, Name: z.naziv, Missing: z.nema, Notes: z.napomene}
	if len(z.oblici) == 0 {
		return out, nil
	}
	oblici, tolerancija := pojednostavljeno(z.oblici, u.najvise())
	out.Source, out.GeoJSON, out.Points, out.ToleranceM = z.izvor, geojsonModela(oblici), brojTocaka(oblici), tolerancija
	if d := duljinaCrta(z.oblici); d > 0 {
		out.LengthKm = new(math.Round(d*1000) / 1000)
	}
	return out, nil
}

// zapisGeometrije čita zapis po vrsti
func (iz IzvoriRegistara) zapisGeometrije(ctx context.Context, u upitGeometrije) (zapisGeometrije, error) {
	switch strings.TrimSpace(u.Kind) {
	case geoObjekt:
		return iz.geometrijaObjekta(ctx, u.ID)
	case geoLetva:
		return iz.geometrijaLetve(ctx, u.ID)
	case geoVoda:
		return iz.geometrijaVode(ctx, u.ID)
	case geoDionica:
		return iz.geometrijaDionice(ctx, u.ID)
	case geoBP:
		return iz.granicaBP(u.ID)
	case geoSektor:
		return iz.granicaSektora(u.ID)
	}
	return zapisGeometrije{}, upita("Vrste „%s” nema. Vrste su: structure, station, watercourse, section, area, sector.", u.Kind)
}

func (iz IzvoriRegistara) geometrijaObjekta(ctx context.Context, oznaka string) (zapisGeometrije, error) {
	o, err := iz.nadjiObjekt(ctx, oznaka)
	if err != nil {
		return zapisGeometrije{}, err
	}
	z := zapisGeometrije{id: o.ID.String(), naziv: o.Name, izvor: izvorRegistar}
	switch {
	case o.HasGeometry():
		z.oblici, err = citajOblike([]byte(o.Geometry))
	case o.Latitude != nil && o.Longitude != nil:
		z.izvor, z.oblici = izvorKoordinate, []oblik{tockaZapisa(*o.Longitude, *o.Latitude)}
	}
	if len(z.oblici) == 0 {
		z.nema = "objekt nije ucrtan na karti"
	}
	return z, err
}

func (iz IzvoriRegistara) geometrijaLetve(ctx context.Context, oznaka string) (zapisGeometrije, error) {
	st, err := IzvoriOcitanja{Letve: iz.Letve}.nadjiLetvu(ctx, oznaka)
	if err != nil {
		return zapisGeometrije{}, err
	}
	z := zapisGeometrije{id: st.Code, naziv: st.Name, izvor: izvorKoordinate}
	if st.Latitude == nil || st.Longitude == nil {
		z.nema = "letva nema koordinate"
		return z, nil
	}
	z.oblici = []oblik{tockaZapisa(*st.Longitude, *st.Latitude)}
	return z, nil
}

// tockaZapisa je točka bez svojstava
func tockaZapisa(lon, lat float64) oblik {
	return oblik{vrsta: "Point", tocka: [2]float64{lon, lat}, svojstva: map[string]any{}}
}

func (iz IzvoriRegistara) geometrijaVode(ctx context.Context, oznaka string) (zapisGeometrije, error) {
	v, err := iz.nadjiVodu(ctx, oznaka)
	if err != nil {
		return zapisGeometrije{}, err
	}
	z := zapisGeometrije{id: v.Code, naziv: prvoNeprazno(v.OfficialName, v.Name), izvor: izvorRegistar}
	if v.HasGeometry() {
		z.oblici, err = citajOblike([]byte(v.Geometry))
	}
	if len(z.oblici) == 0 {
		z.nema = "voda nije ucrtana"
	}
	return z, err
}

// nadjiVodu traži vodu po šifri, a bez nje jedinu tog naziva
func (iz IzvoriRegistara) nadjiVodu(ctx context.Context, oznaka string) (*models.Watercourse, error) {
	oznaka = strings.TrimSpace(oznaka)
	vode, err := iz.Vode.ListWatercourses(ctx, "", "", false)
	if err != nil {
		return nil, err
	}
	var poImenu []models.Watercourse
	for i := range vode {
		if strings.EqualFold(vode[i].Code, oznaka) {
			return &vode[i], nil
		}
		if strings.EqualFold(vode[i].Name, oznaka) || strings.EqualFold(vode[i].OfficialName, oznaka) {
			poImenu = append(poImenu, vode[i])
		}
	}
	switch len(poImenu) {
	case 0:
		return nil, upita("Vode „%s” nema. Nađi je alatom list_watercourses (query: dio naziva), pa pozovi ponovno sa šifrom.", oznaka)
	case 1:
		return &poImenu[0], nil
	}
	return nil, upita("Više voda se zove „%s”. Pozovi ponovno sa šifrom iz list_watercourses.", oznaka)
}

// prvoNeprazno je prvi tekst koji nije prazan
func prvoNeprazno(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// geometrijaDionice: za svaku poddionicu dio crte njezine vode između km
// od i do; poddionica bez mjesta ide u napomene s razlogom
func (iz IzvoriRegistara) geometrijaDionice(ctx context.Context, sifra string) (zapisGeometrije, error) {
	d, err := iz.nadjiDionicu(sifra)
	if err != nil {
		return zapisGeometrije{}, err
	}
	z := zapisGeometrije{id: d.Code, naziv: d.Description, izvor: izvorIzToka}
	tokovi := map[string]tokVode{}
	for _, p := range d.Parts {
		o, razlog, err := iz.crtaPoddionice(ctx, p, tokovi)
		if err != nil {
			return zapisGeometrije{}, err
		}
		if razlog != "" {
			z.napomene = append(z.napomene, fmt.Sprintf("poddionica %d: %s", p.Seq, razlog))
			continue
		}
		z.oblici = append(z.oblici, o)
	}
	if len(z.oblici) == 0 {
		z.nema = "nijedna poddionica nema mjesta na crti vode"
	}
	return z, nil
}

// crtaPoddionice je dio crte vode poddionice, ili razlog zašto ga nema
func (iz IzvoriRegistara) crtaPoddionice(ctx context.Context, p models.SectionPart, tokovi map[string]tokVode) (oblik, string, error) {
	if p.WatercourseCode == "" || p.KmFrom == nil || p.KmTo == nil {
		return oblik{}, "nema vode ili km od–do", nil
	}
	t, err := iz.tokPoddionice(ctx, p.WatercourseCode, tokovi)
	if err != nil {
		return oblik{}, "", err
	}
	crta, ok := t.dio(*p.KmFrom, *p.KmTo)
	if !ok {
		if t.valjano {
			return oblik{}, fmt.Sprintf("km %s–%s su izvan km ucrtanih na vodi", models.FormatStationing(*p.KmFrom), models.FormatStationing(*p.KmTo)), nil
		}
		return oblik{}, t.razlog(), nil
	}
	svojstva := map[string]any{"poddionica": p.Seq, "voda": p.WatercourseCode, "km_od": *p.KmFrom, "km_do": *p.KmTo}
	if p.Bank != "" {
		svojstva["obala"] = p.Bank
	}
	return oblik{vrsta: "LineString", crte: [][][2]float64{crta}, svojstva: svojstva}, "", nil
}

// tokPoddionice je tok vode poddionice, pročitan jednom po dionici; voda
// koje nema u registru je tok bez crte
func (iz IzvoriRegistara) tokPoddionice(ctx context.Context, kod string, tokovi map[string]tokVode) (tokVode, error) {
	if t, ok := tokovi[kod]; ok {
		return t, nil
	}
	var t tokVode
	v, err := iz.nadjiVodu(ctx, kod)
	var gu *GreskaUpita
	switch {
	case err == nil:
		t = citajTok(v.Geometry)
		t.ime, t.vrstaKm = v.Name, hydro.VrstaKmVode(v.Kind)
	case !errors.As(err, &gu):
		return tokVode{}, err
	}
	tokovi[kod] = t
	return t, nil
}

// granicaBP je granica branjenog područja iz datoteke na disku čvora
func (iz IzvoriRegistara) granicaBP(oznaka string) (zapisGeometrije, error) {
	broj, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(oznaka)), "BP")))
	if err != nil {
		return zapisGeometrije{}, upita("Branjeno područje se traži brojem, npr. 16. Pozovi ponovno s brojem.")
	}
	return iz.granica(graniceBP, "branjenih područja", strconv.Itoa(broj), func(s map[string]any) bool {
		return fmt.Sprint(s["bp"]) == strconv.Itoa(broj)
	})
}

// granicaSektora je granica sektora iz datoteke na disku čvora
func (iz IzvoriRegistara) granicaSektora(oznaka string) (zapisGeometrije, error) {
	s := strings.ToUpper(strings.TrimSpace(oznaka))
	return iz.granica(graniceSektora, "sektora", s, func(p map[string]any) bool {
		v, _ := p["sektor"].(string)
		return strings.EqualFold(v, s)
	})
}

// granica čita datoteku granica i izdvaja značajke koje odgovaraju
func (iz IzvoriRegistara) granica(datoteka, cega, id string, odgovara func(map[string]any) bool) (zapisGeometrije, error) {
	z := zapisGeometrije{id: id, izvor: izvorDatoteka}
	var b []byte
	var err error
	if iz.Granice != nil {
		b, err = iz.Granice(datoteka)
	}
	if err != nil || len(b) == 0 {
		z.nema = "na ovom računalu nema datoteke granica " + cega
		return z, nil
	}
	oblici, err := citajOblike(b)
	if err != nil {
		return zapisGeometrije{}, err
	}
	for _, o := range oblici {
		if odgovara(o.svojstva) {
			z.oblici = append(z.oblici, o)
			if z.naziv == "" {
				z.naziv = nazivGranice(o.svojstva)
			}
		}
	}
	if len(z.oblici) == 0 {
		z.nema = fmt.Sprintf("u datoteci granica %s nema %s", cega, id)
	}
	return z, nil
}

// nazivGranice: područje ima naziv, sektor naziv odjela (vgo)
func nazivGranice(s map[string]any) string {
	n, _ := s["naziv"].(string)
	if n == "" {
		n, _ = s["vgo"].(string)
	}
	return n
}
