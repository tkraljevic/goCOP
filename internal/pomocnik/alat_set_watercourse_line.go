package pomocnik

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"gocop/internal/geometrija"
	"gocop/internal/models"
	"gocop/internal/service"
)

// Alat set_watercourse_line (Odluke (9. 12. 2026.)): tok vode iz GeoJSON-a,
// isto kao učitavanje toka na stranici vode i samo za globalnog
// administratora. Provjera je ona stranice (service.PripremiGeometrijuVode).
// Uz crtu smiju ići sidra stacionaže (rkm), kao kod Vuke. Prijedlog nikad
// ne vraća crtu, nego sažetak prije i poslije. Novi tok zamjenjuje cijelu
// geometriju vode; kad voda već ima tok ili sidra, potvrda traži izričito
// replace=true. Stara geometrija ostaje u knjizi verzija.

// TokVode je tok vode iz registra (service.WatercourseService)
type TokVode interface {
	GetWatercourse(ctx context.Context, code string) (*models.Watercourse, error)
	HasGeometry(ctx context.Context, code string) bool
	GetWatercourseGeometry(ctx context.Context, code string) ([]byte, error)
	SetWatercourseGeometry(ctx context.Context, perms *models.UserPermissions, code, geojson string) error
}

const (
	// najviseSidara je granica sidara stacionaže u jednom pozivu
	najviseSidara = 200
	// sidroDoCrteKm: sidro dalje od crte toka znači krivu točku ili krivu vodu
	sidroDoCrteKm = 0.5
)

// SidroJa je sidro stacionaže: rkm u točki uz tok
type SidroJa struct {
	Rkm float64 `json:"rkm"`
	Lon float64 `json:"lon"`
	Lat float64 `json:"lat"`
}

// ulazToka je ulaz alata set_watercourse_line
type ulazToka struct {
	Watercourse string          `json:"watercourse_code"`
	GeoJSON     json.RawMessage `json:"geojson"`
	Anchors     []SidroJa       `json:"anchors"`
	Replace     bool            `json:"replace"`
	PotvrdaUpisa
}

// SazetakTokaJa je tok vode u brojkama, bez same crte
type SazetakTokaJa struct {
	Lines    int        `json:"lines"`
	Points   int        `json:"points"`
	Polygons int        `json:"polygons,omitempty"`
	LengthKm float64    `json:"length_km"`
	BBox     []float64  `json:"bbox,omitempty"`
	Anchors  int        `json:"anchors"`
	RkmRange []float64  `json:"rkm_range,omitempty"`
	izvor    [][]tocka2 // crte toka, za sidra
	sidra    []SidroJa  // točke rkm iz GeoJSON-a i poslana sidra
}

type tocka2 = [2]float64

// PrijedlogTokaJa je prijedlog novog toka; ništa još nije upisano
type PrijedlogTokaJa struct {
	Proposal    string        `json:"proposal,omitempty"`
	ExpiresAt   *time.Time    `json:"expires_at,omitempty"`
	Watercourse string        `json:"watercourse"`
	Before      SazetakTokaJa `json:"before"`
	After       SazetakTokaJa `json:"after"`
	Warnings    []string      `json:"warnings,omitempty"`
	Note        string        `json:"note"`
}

// UpisTokaJa je upisan tok
type UpisTokaJa struct {
	Watercourse string        `json:"watercourse"`
	Code        string        `json:"code"`
	Before      SazetakTokaJa `json:"before"`
	After       SazetakTokaJa `json:"after"`
	Note        string        `json:"note"`
}

// Trag: voda, točke, duljina i sidra prije i poslije
func (u *UpisTokaJa) Trag() string {
	if u == nil {
		return ""
	}
	return fmt.Sprintf("set_watercourse_line %s: %d → %d točaka, %s km, sidra %d → %d", u.Code, u.Before.Points,
		u.After.Points, strings.Replace(fmt.Sprintf("%.1f", u.After.LengthKm), ".", ",", 1), u.Before.Anchors, u.After.Anchors)
}

// izmjenaToka je ono što prijedlog pamti do potvrde
type izmjenaToka struct {
	Code    string
	Naziv   string
	GeoJSON string
	Prije   string // sažetak spremljene geometrije u trenutku prijedloga
	Before  SazetakTokaJa
	After   SazetakTokaJa
}

func alatSetWatercourseLine(iz IzvoriUpisa) Alat {
	return Alat{
		Ime: "set_watercourse_line",
		Opis: "Upisuje tok vode iz registra kao GeoJSON crtu u WGS84 (dužina pa širina), isto kao učitavanje toka na " +
			"stranici vode; samo za globalnog administratora. Uz crtu po želji sidra stacionaže (rkm u točki uz tok). " +
			"Prvi poziv ništa ne upisuje, nego vraća sažetak prije i poslije; pokaži ga korisniku, a tek kad potvrdi, " +
			"pozovi s proposal i confirm=true. Kad voda već ima tok ili sidra, novi ih zamjenjuje, pa treba replace=true.",
		Modul:  models.ModuleRegisters,
		Upis:   true,
		Ucinak: UpisMijenja,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"watercourse_code":{"type":"string","description":"Šifra vode iz registra (list_watercourses)."},` +
			`"geojson":{"type":["object","string"],"description":"GeoJSON: zbirka, značajka ili LineString/MultiLineString ` +
			`u WGS84; jezero i akumulacija kao Polygon/MultiPolygon."},` +
			`"anchors":{"type":"array","description":"Sidra stacionaže uz tok.","items":{"type":"object","properties":{` +
			`"rkm":{"type":"number"},"lon":{"type":"number"},"lat":{"type":"number"}},"required":["rkm","lon","lat"],` +
			`"additionalProperties":false}},` +
			`"replace":{"type":"boolean","description":"Zamijeni postojeći tok i sidra. Traži se kad ih voda već ima."},` +
			SvojstvaPotvrde + `},"additionalProperties":false}`),
		Izvedi: func(ctx context.Context, k Korisnik, ulaz json.RawMessage) (any, error) {
			var u ulazToka
			if err := json.Unmarshal(ulaz, &u); err != nil {
				return nil, upitaZbog(err, "Ulaz alata set_watercourse_line nije ispravan: %v.", err)
			}
			potvrda, err := u.Potvrda()
			if err != nil {
				return nil, err
			}
			if potvrda {
				return iz.upisiTok(ctx, k, u.Proposal)
			}
			return iz.predloziTok(ctx, k, u)
		},
	}
}

// predloziTok provjerava tok i sidra i pamti prijedlog do potvrde
func (iz IzvoriUpisa) predloziTok(ctx context.Context, k Korisnik, u ulazToka) (*PrijedlogTokaJa, error) {
	if k.Perms == nil || !k.Perms.IsGlobalAdmin {
		return nil, upita("Tok vode upisuje samo globalni administrator, kao na stranici vode. Ništa nije predloženo " +
			"ni upisano; reci korisniku da to napravi netko s tim pravom.")
	}
	w, err := iz.vodaZaTok(ctx, u.Watercourse)
	if err != nil {
		return nil, err
	}
	izm, upozorenja, err := iz.izmjenaToka(ctx, w, u)
	if err != nil {
		return nil, err
	}
	out := &PrijedlogTokaJa{Watercourse: opisVode(w.Code, w.Name), Before: izm.Before, After: izm.After, Warnings: upozorenja}
	if strings.TrimSpace(w.Geometry) == izm.GeoJSON {
		out.Note = "Ništa se ne bi promijenilo: voda već ima točno taj tok. Ništa nije upisano."
		return out, nil
	}
	oznaka, istjece := iz.Prijedlozi.Spremi(k, "set_watercourse_line", izm)
	out.Proposal, out.ExpiresAt = oznaka, &istjece
	out.Note = fmt.Sprintf("Ništa još nije upisano. Pokaži korisniku sažetak prije i poslije i pitaj ga; tek kad potvrdi, "+
		"pozovi set_watercourse_line s proposal %q i confirm=true. Prijedlog vrijedi %d minuta.", oznaka,
		int(TrajanjePrijedloga.Minutes()))
	return out, nil
}

// vodaZaTok je voda iz registra po šifri; tok se ne upisuje vodi koje nema
func (iz IzvoriUpisa) vodaZaTok(ctx context.Context, sifra string) (*models.Watercourse, error) {
	sifra = strings.TrimSpace(sifra)
	if sifra == "" {
		return nil, upita("Nedostaje watercourse_code (šifra vode iz registra). Nađi je alatom list_watercourses.")
	}
	w, err := iz.Tok.GetWatercourse(ctx, sifra)
	if err != nil {
		return nil, err
	}
	if w == nil {
		return nil, upita("Vode %q nema u registru. Tok se upisuje samo vodi iz registra: neka je korisnik prvo upiše "+
			"na stranici Vode, pa pozovi ponovno s njezinom šifrom.", sifra)
	}
	return w, nil
}

// izmjenaToka slaže novi tok sa sidrima i sažetke prije i poslije
func (iz IzvoriUpisa) izmjenaToka(ctx context.Context, w *models.Watercourse, u ulazToka) (izmjenaToka, []string, error) {
	izm := izmjenaToka{Code: w.Code, Naziv: opisVode(w.Code, w.Name), Prije: sazetakTeksta(w.Geometry)}
	var upozorenja []string
	var err error
	if izm.GeoJSON, izm.After, upozorenja, err = noviTok(w, u); err != nil {
		return izm, nil, err
	}
	if izm.Before, err = iz.sadasnjiTok(ctx, w); err != nil {
		return izm, nil, err
	}
	if izm.Before.Points+izm.Before.Polygons+izm.Before.Anchors > 0 && !u.Replace {
		return izm, nil, upita("Voda %s već ima tok (%d točaka, %d sidara). Novi tok bi ih zamijenio, pa ništa nije "+
			"predloženo. Pitaj korisnika želi li zamjenu; ako želi, pozovi ponovno s replace=true.", izm.Naziv,
			izm.Before.Points, izm.Before.Anchors)
	}
	return izm, upozorenja, nil
}

// noviTok je poslani tok provjeren kao na stranici vode, sa sidrima, i
// njegov sažetak
func noviTok(w *models.Watercourse, u ulazToka) (string, SazetakTokaJa, []string, error) {
	geojson, err := tekstGeoJSONa(u.GeoJSON)
	if err != nil {
		return "", SazetakTokaJa{}, nil, err
	}
	if len(u.Anchors) > najviseSidara {
		return "", SazetakTokaJa{}, nil, upita("Najviše %d sidara u jednom pozivu.", najviseSidara)
	}
	pripremi := service.PripremiGeometrijuVode
	if w.JePovrsina() {
		pripremi = service.PripremiPovrsinuVode
	}
	zbirka, err := pripremi(geojson)
	if err != nil {
		return "", SazetakTokaJa{}, nil, upitaZbog(err, "Tok nije prihvaćen, ništa nije predloženo: %v.", err)
	}
	if zbirka, err = sSidrima(zbirka, u.Anchors); err != nil {
		return "", SazetakTokaJa{}, nil, err
	}
	sazetak, err := sazetakToka([]byte(zbirka))
	if err != nil {
		return "", SazetakTokaJa{}, nil, err
	}
	upozorenja, err := provjeriSidra(sazetak, sazetak.sidra)
	return zbirka, sazetak, upozorenja, err
}

// sadasnjiTok je sažetak toka kakav voda sada ima, iz baze ili paketa
func (iz IzvoriUpisa) sadasnjiTok(ctx context.Context, w *models.Watercourse) (SazetakTokaJa, error) {
	if !iz.Tok.HasGeometry(ctx, w.Code) {
		return SazetakTokaJa{}, nil
	}
	b, err := iz.Tok.GetWatercourseGeometry(ctx, w.Code)
	if err != nil {
		return SazetakTokaJa{}, err
	}
	return sazetakToka(b)
}

// tekstGeoJSONa: model GeoJSON šalje kao objekt ili kao tekst
func tekstGeoJSONa(raw json.RawMessage) (string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return "", upita("Nedostaje geojson s crtom toka.")
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, nil
	}
	return string(raw), nil
}

// sSidrima dodaje sidra zbirci kao točke koje karta čita kao rkm
func sSidrima(zbirka string, sidra []SidroJa) (string, error) {
	if len(sidra) == 0 {
		return zbirka, nil
	}
	var fc map[string]any
	if err := json.Unmarshal([]byte(zbirka), &fc); err != nil {
		return "", err
	}
	znacajke, _ := fc["features"].([]any)
	for _, s := range sidra {
		znacajke = append(znacajke, map[string]any{"type": "Feature",
			"geometry":   map[string]any{"type": "Point", "coordinates": []float64{s.Lon, s.Lat}},
			"properties": map[string]any{"tip": "rkm", "rkm": s.Rkm, "oznaka": fmt.Sprintf("rkm %g", s.Rkm)}})
	}
	fc["features"] = znacajke
	out, err := json.Marshal(fc)
	return string(out), err
}

// zbirkaToka je GeoJSON zbirka kakvu sažetak čita
type zbirkaToka struct {
	Features []struct {
		Geometry struct {
			Type        string          `json:"type"`
			Coordinates json.RawMessage `json:"coordinates"`
		} `json:"geometry"`
		Properties map[string]any `json:"properties"`
	} `json:"features"`
}

// sazetakToka broji crte, točke, površine i sidra i mjeri duljinu toka
func sazetakToka(b []byte) (SazetakTokaJa, error) {
	var fc zbirkaToka
	if err := json.Unmarshal(b, &fc); err != nil {
		return SazetakTokaJa{}, upitaZbog(err, "Tok nije ispravan GeoJSON: %v.", err)
	}
	var s SazetakTokaJa
	obuhvat := []float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, f := range fc.Features {
		crte, plosne, err := crteZnacajke(f.Geometry.Type, f.Geometry.Coordinates)
		if err != nil {
			return s, err
		}
		s.Polygons += plosne
		if tip, _ := f.Properties["tip"].(string); tip == "rkm" && f.Geometry.Type == "Point" {
			s.Anchors++
			dodajRkm(&s, f.Properties["rkm"], f.Geometry.Coordinates)
		}
		for _, c := range crte {
			s.Lines++
			s.Points += len(c)
			s.LengthKm += geometrija.DuljinaKM(c)
			obuhvati(obuhvat, c)
			s.izvor = append(s.izvor, c)
		}
	}
	s.LengthKm = math.Round(s.LengthKm*10) / 10
	if s.Points > 0 {
		s.BBox = obuhvat
		for i := range s.BBox {
			s.BBox[i] = math.Round(s.BBox[i]*1e4) / 1e4
		}
	}
	return s, nil
}

// crteZnacajke su crte jedne geometrije; površine se samo broje
func crteZnacajke(vrsta string, koordinate json.RawMessage) (crte [][]tocka2, plosne int, err error) {
	switch vrsta {
	case "LineString":
		var c []tocka2
		err = json.Unmarshal(koordinate, &c)
		return [][]tocka2{c}, 0, err
	case "MultiLineString":
		err = json.Unmarshal(koordinate, &crte)
		return crte, 0, err
	case "Polygon", "MultiPolygon":
		return nil, 1, nil
	}
	return nil, 0, nil
}

// dodajRkm pamti sidro i širi raspon rkm sidara; točka bez broja rkm ili
// bez koordinata se samo broji
func dodajRkm(s *SazetakTokaJa, v any, koordinate json.RawMessage) {
	r, ok := v.(float64)
	var t tocka2
	if !ok || json.Unmarshal(koordinate, &t) != nil {
		return
	}
	s.sidra = append(s.sidra, SidroJa{Rkm: r, Lon: t[0], Lat: t[1]})
	if len(s.RkmRange) == 0 {
		s.RkmRange = []float64{r, r}
		return
	}
	s.RkmRange[0], s.RkmRange[1] = min(s.RkmRange[0], r), max(s.RkmRange[1], r)
}

// obuhvati širi obuhvat [zapad, jug, istok, sjever] točkama crte
func obuhvati(o []float64, c []tocka2) {
	for _, t := range c {
		o[0], o[1], o[2], o[3] = min(o[0], t[0]), min(o[1], t[1]), max(o[2], t[0]), max(o[3], t[1])
	}
}

// sidroNaCrti je sidro smješteno na crtu toka
type sidroNaCrti struct {
	crta  int
	uzduz float64
	rkm   float64
}

// provjeriSidra: svako sidro je uz tok; rkm koji ne raste ili ne pada
// jednako uz crtu je upozorenje
func provjeriSidra(tok SazetakTokaJa, sidra []SidroJa) ([]string, error) {
	if len(sidra) == 0 {
		return nil, nil
	}
	if len(tok.izvor) == 0 {
		return nil, upita("Sidra stacionaže idu samo uz crtu toka, a u GeoJSON-u je samo površina.")
	}
	polozaji, err := smjestiSidra(tok.izvor, sidra)
	if err != nil {
		return nil, err
	}
	return redSidara(polozaji), nil
}

// smjestiSidra smješta sidra na najbližu crtu; sidro daleko od crte se odbija
func smjestiSidra(crte [][]tocka2, sidra []SidroJa) ([]sidroNaCrti, error) {
	var out []sidroNaCrti
	for _, s := range sidra {
		crta, p, err := najblizaCrta(crte, tocka2{s.Lon, s.Lat})
		if err != nil {
			return nil, err
		}
		if p.UdaljenostKM > sidroDoCrteKm {
			return nil, upita("Sidro rkm %g je %.1f km od crte toka; najviše smije biti %.1f km. Provjeri točku sidra "+
				"(dužina pa širina) i je li to prava voda. Ništa nije predloženo.", s.Rkm, p.UdaljenostKM, sidroDoCrteKm)
		}
		out = append(out, sidroNaCrti{crta, p.UzduzKM, s.Rkm})
	}
	slices.SortFunc(out, func(a, b sidroNaCrti) int {
		if a.crta != b.crta {
			return a.crta - b.crta
		}
		return int(math.Copysign(1, a.uzduz-b.uzduz))
	})
	return out, nil
}

// redSidara: uz istu crtu rkm mora rasti ili padati jednako; inače upozorenje
func redSidara(polozaji []sidroNaCrti) []string {
	smjer := 0.0
	for i := 1; i < len(polozaji); i++ {
		a, b := polozaji[i-1], polozaji[i]
		if a.crta != b.crta {
			smjer = 0
			continue
		}
		d := math.Copysign(1, b.rkm-a.rkm)
		if b.rkm == a.rkm || (smjer != 0 && d != smjer) {
			return []string{fmt.Sprintf("Sidra rkm %g i rkm %g ne slijede crtu toka: rkm uz crtu ne raste ili ne pada "+
				"jednako. Provjeri točke sidara prije potvrde.", a.rkm, b.rkm)}
		}
		smjer = d
	}
	return nil
}

// najblizaCrta je crta toka kojoj je točka najbliža i položaj točke na njoj
func najblizaCrta(crte [][]tocka2, t tocka2) (int, geometrija.Projekcija, error) {
	naj, najP := -1, geometrija.Projekcija{UdaljenostKM: math.Inf(1)}
	for i, c := range crte {
		p, err := geometrija.Projektiraj(c, t)
		if err != nil {
			continue
		}
		if p.UdaljenostKM < najP.UdaljenostKM {
			naj, najP = i, p
		}
	}
	if naj < 0 {
		return 0, najP, upita("Crta toka nema dvije točke, pa se sidra ne mogu smjestiti.")
	}
	return naj, najP, nil
}

// sazetakTeksta je kratki otisak spremljene geometrije, za provjeru pri
// potvrdi
func sazetakTeksta(s string) string {
	h := sha256.Sum256([]byte(strings.TrimSpace(s)))
	return hex.EncodeToString(h[:8])
}

// upisiTok upisuje potvrđeni prijedlog, ako se voda u međuvremenu nije
// promijenila
func (iz IzvoriUpisa) upisiTok(ctx context.Context, k Korisnik, oznaka string) (*UpisTokaJa, error) {
	p, err := iz.Prijedlozi.Uzmi(k, "set_watercourse_line", oznaka)
	if err != nil {
		return nil, err
	}
	izm, ok := p.(izmjenaToka)
	if !ok {
		return nil, upita("Prijedlog %q nije prijedlog toka vode. Pozovi set_watercourse_line bez confirm za novi prijedlog.", oznaka)
	}
	w, err := iz.vodaZaTok(ctx, izm.Code)
	if err != nil {
		return nil, err
	}
	if sazetakTeksta(w.Geometry) != izm.Prije {
		return nil, upita("Tok vode %s promijenio se nakon prijedloga, pa ništa nije upisano. Pozovi "+
			"set_watercourse_line ponovno bez confirm za novi prijedlog.", izm.Naziv)
	}
	if err := iz.Tok.SetWatercourseGeometry(ctx, k.Perms, izm.Code, izm.GeoJSON); err != nil {
		return nil, upitaZbog(err, "Tok vode %s nije upisan: %v.", izm.Naziv, err)
	}
	return &UpisTokaJa{Watercourse: izm.Naziv, Code: izm.Code, Before: izm.Before, After: izm.After,
		Note: fmt.Sprintf("Tok vode %s je upisan.", izm.Naziv)}, nil
}
