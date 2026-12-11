package pomocnik

import (
	"encoding/json"
	"errors"
	"math"

	geom "gocop/internal/geometrija"
)

// Geometrija za model: GeoJSON iz registra ili s diska čvora pročita se u
// oblike, pojednostavi do zadanog broja točaka i složi natrag, s malo
// decimala i samo sa svojstvima koja opisuju geometriju (nikad osobe ni
// kontakti).

// Pojednostavljenje: od ~10 m nadalje, udvostručuje se dok broj točaka ne
// stane u granicu; najviše 1° (~110 km), pa i vrlo duga crta stane
const (
	pocetnaTolerancija = 0.00009 // stupnjeva, ~10 m
	najvecaTolerancija = 1.0     // ~110 km: i vrlo duga crta stane u max_points
	metaraPoStupnju    = 111000.0
	decimalaKoordinata = 1e5 // 5 decimala, ~1 m
)

// svojstvaModela su svojstva značajke koja idu modelu; sve ostalo (imena
// čelnika, kontakti, oznake crtanja) ostaje na čvoru
var svojstvaModela = map[string]bool{"tip": true, "km": true, "rkm": true, "status": true, "bp": true, "sektor": true, "naziv": true, "vgo": true}

// oblik je jedna značajka: točka, crte (LineString je jedna) ili poligoni
// (Polygon je jedan, svaki s prstenima)
type oblik struct {
	vrsta    string
	tocka    [2]float64
	crte     [][][2]float64
	poligoni [][][][2]float64
	svojstva map[string]any
}

// jeKm: točka stacionaže (km nasipa ili rkm toka)
func (o oblik) jeKm() bool {
	t, _ := o.svojstva["tip"].(string)
	return o.vrsta == "Point" && (t == "km" || t == "rkm")
}

// ulaznaZnacajka je značajka kako stoji u GeoJSON-u
type ulaznaZnacajka struct {
	Type       string         `json:"type"`
	Properties map[string]any `json:"properties"`
	Geometry   *struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	} `json:"geometry"`
}

// citajOblike čita zbirku značajki ili jednu značajku; geometrija koje ne
// zna (npr. GeometryCollection) se preskače
func citajOblike(b []byte) ([]oblik, error) {
	var root struct {
		Type     string           `json:"type"`
		Features []ulaznaZnacajka `json:"features"`
		ulaznaZnacajka
	}
	if err := json.Unmarshal(b, &root); err != nil {
		return nil, errors.New("zapisana geometrija nije ispravan GeoJSON")
	}
	znacajke := root.Features
	if root.Type == "Feature" {
		znacajke = []ulaznaZnacajka{root.ulaznaZnacajka}
	}
	var out []oblik
	for _, z := range znacajke {
		if o, ok := citajOblik(z); ok {
			out = append(out, o)
		}
	}
	return out, nil
}

// citajOblik pretvara značajku u oblik, sa samo dopuštenim svojstvima
func citajOblik(z ulaznaZnacajka) (oblik, bool) {
	if z.Geometry == nil {
		return oblik{}, false
	}
	o := oblik{vrsta: z.Geometry.Type, svojstva: map[string]any{}}
	for k, v := range z.Properties {
		if svojstvaModela[k] {
			o.svojstva[k] = v
		}
	}
	c := z.Geometry.Coordinates
	var err error
	switch o.vrsta {
	case "Point":
		err = json.Unmarshal(c, &o.tocka)
	case "LineString":
		o.crte = make([][][2]float64, 1)
		err = json.Unmarshal(c, &o.crte[0])
	case "MultiLineString":
		err = json.Unmarshal(c, &o.crte)
	case "Polygon":
		o.poligoni = make([][][][2]float64, 1)
		err = json.Unmarshal(c, &o.poligoni[0])
	case "MultiPolygon":
		err = json.Unmarshal(c, &o.poligoni)
	default:
		return oblik{}, false
	}
	return o, err == nil
}

// brojTocaka je broj koordinata u svim oblicima
func brojTocaka(oblici []oblik) int {
	n := 0
	for _, o := range oblici {
		if o.vrsta == "Point" {
			n++
		}
		for _, c := range o.crte {
			n += len(c)
		}
		for _, p := range o.poligoni {
			for _, r := range p {
				n += len(r)
			}
		}
	}
	return n
}

// duljinaCrta je duljina svih crta u km, prije pojednostavljenja
func duljinaCrta(oblici []oblik) float64 {
	d := 0.0
	for _, o := range oblici {
		for _, c := range o.crte {
			d += geom.DuljinaKM(c)
		}
	}
	return d
}

// pojednostavljeno su oblici s najviše najvise točaka (koliko se da) i
// tolerancija pojednostavljenja u metrima
func pojednostavljeno(oblici []oblik, najvise int) ([]oblik, int) {
	oblici = prorijediKm(oblici, max(2, najvise/4))
	eps := pocetnaTolerancija
	out := pojednostavi(oblici, eps)
	for brojTocaka(out) > najvise && eps < najvecaTolerancija {
		eps *= 2
		out = pojednostavi(oblici, eps)
	}
	return out, int(math.Round(eps*metaraPoStupnju/10) * 10)
}

// pojednostavi pojednostavljuje crte i prstene; prsten koji bi ostao bez
// površine (manje od četiri točke) ispada
func pojednostavi(oblici []oblik, eps float64) []oblik {
	out := make([]oblik, 0, len(oblici))
	for _, o := range oblici {
		n := o
		n.crte = nil
		for _, c := range o.crte {
			n.crte = append(n.crte, geom.Pojednostavi(c, eps))
		}
		n.poligoni = nil
		for _, p := range o.poligoni {
			if q := pojednostaviPoligon(p, eps); len(q) > 0 {
				n.poligoni = append(n.poligoni, q)
			}
		}
		if o.vrsta == "Point" || len(n.crte) > 0 || len(n.poligoni) > 0 {
			out = append(out, n)
		}
	}
	return out
}

func pojednostaviPoligon(prsteni [][][2]float64, eps float64) [][][2]float64 {
	var out [][][2]float64
	for i, r := range prsteni {
		q := geom.Pojednostavi(r, eps)
		if len(q) < 4 {
			if i == 0 {
				return nil // bez vanjskog prstena poligona nema
			}
			continue
		}
		out = append(out, q)
	}
	return out
}

// prorijediKm ostavlja najviše najvise točaka stacionaže, jednoliko
// raspoređenih, s prvom i zadnjom
func prorijediKm(oblici []oblik, najvise int) []oblik {
	var km []int
	for i, o := range oblici {
		if o.jeKm() {
			km = append(km, i)
		}
	}
	if len(km) <= najvise {
		return oblici
	}
	ostaje := map[int]bool{}
	for j := range najvise {
		ostaje[km[j*(len(km)-1)/(najvise-1)]] = true
	}
	out := make([]oblik, 0, len(oblici)-len(km)+najvise)
	for i, o := range oblici {
		if !o.jeKm() || ostaje[i] {
			out = append(out, o)
		}
	}
	return out
}

// izlaznaZnacajka je značajka za model
type izlaznaZnacajka struct {
	Type       string         `json:"type"`
	Properties map[string]any `json:"properties"`
	Geometry   struct {
		Type        string `json:"type"`
		Coordinates any    `json:"coordinates"`
	} `json:"geometry"`
}

// geojsonModela slaže zbirku značajki s koordinatama na 5 decimala
func geojsonModela(oblici []oblik) json.RawMessage {
	zbirka := struct {
		Type     string            `json:"type"`
		Features []izlaznaZnacajka `json:"features"`
	}{Type: "FeatureCollection", Features: []izlaznaZnacajka{}}
	for _, o := range oblici {
		z := izlaznaZnacajka{Type: "Feature", Properties: o.svojstva}
		z.Geometry.Type = o.vrsta
		z.Geometry.Coordinates = koordinate(o)
		zbirka.Features = append(zbirka.Features, z)
	}
	b, _ := json.Marshal(zbirka) // samo brojevi, nizovi i svojstva iz JSON-a
	return b
}

// koordinate oblika u obliku njegove vrste
func koordinate(o oblik) any {
	switch o.vrsta {
	case "Point":
		return zaokruziTocku(o.tocka)
	case "LineString":
		return zaokruziCrtu(o.crte[0])
	case "MultiLineString":
		return zaokruziPrstene(o.crte)
	case "Polygon":
		return zaokruziPrstene(o.poligoni[0])
	}
	out := make([][][][2]float64, len(o.poligoni))
	for i, p := range o.poligoni {
		out[i] = zaokruziPrstene(p)
	}
	return out
}

func zaokruziTocku(t [2]float64) [2]float64 {
	return [2]float64{math.Round(t[0]*decimalaKoordinata) / decimalaKoordinata, math.Round(t[1]*decimalaKoordinata) / decimalaKoordinata}
}

func zaokruziCrtu(c [][2]float64) [][2]float64 {
	out := make([][2]float64, len(c))
	for i, t := range c {
		out[i] = zaokruziTocku(t)
	}
	return out
}

func zaokruziPrstene(p [][][2]float64) [][][2]float64 {
	out := make([][][2]float64, len(p))
	for i, c := range p {
		out[i] = zaokruziCrtu(c)
	}
	return out
}
