// Package bp16 uvozi očitanja vodostaja iz Directus evidencije VGI Baranja
// (BP 16). Evidencija ima tri tablice očitanja — na crpnim stanicama, na
// ustavama i na ostalim vodomjerima — koje ovdje postaju jedan tok očitanja
// vezan na objekte i postaje iz naših registara.
//
// Uvoz se smije ponavljati: identitet svakog očitanja izveden je iz
// Directus identifikatora, pa ponovni uvoz preskače što već ima i donosi
// samo nova jutarnja očitanja dok stari sustav još radi.
//
// Uvoz je privremen i drži se izdvojen: briše se kad BP16 prestane, zajedno
// sa zastavicama -import-bp16* u cmd/gocop (Odluke (13. 10. 2026.), Uvoz iz
// BP16).
package bp16

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gocop/internal/db"
	"gocop/internal/hydro"
	"gocop/internal/models"
	"gocop/internal/repository"

	"github.com/google/uuid"
)

// Source daje zapise jedne Directus zbirke
type Source interface {
	Items(ctx context.Context, collection string) ([]json.RawMessage, error)
}

// HTTPSource čita izravno iz Directusa, samo GET, stranicu po stranicu
type HTTPSource struct {
	URL    string
	Token  string
	Client *http.Client
}

func (s HTTPSource) Items(ctx context.Context, collection string) ([]json.RawMessage, error) {
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}
	const page = 1000
	var out []json.RawMessage
	for offset := 0; ; offset += page {
		u := strings.TrimRight(s.URL, "/") + "/items/" + url.PathEscape(collection) +
			"?limit=" + strconv.Itoa(page) + "&offset=" + strconv.Itoa(offset) + "&sort=" + url.QueryEscape(primaryKey(collection))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+s.Token)
		req.Header.Set("User-Agent", "gocop-import/0.1")
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", collection, err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s: Directus odgovorio %d: %.200s", collection, resp.StatusCode, body)
		}
		var env struct {
			Data []json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			return nil, fmt.Errorf("%s: %w", collection, err)
		}
		out = append(out, env.Data...)
		if len(env.Data) < page {
			return out, nil
		}
	}
}

// primaryKey je stupac po kojem se zbirka listа; većina ih ima "id", a
// tablice stavki vlastiti ključ
func primaryKey(collection string) string {
	switch collection {
	case "a02_stavke", "a03_stavke":
		return "id_stavke"
	case "evidencije_obilaska":
		return "id_obilasci"
	}
	return "id"
}

// DirSource čita ranije skinute datoteke <dir>/<zbirka>.json (za probu i rad bez mreže)
type DirSource struct{ Dir string }

func (s DirSource) Items(_ context.Context, collection string) ([]json.RawMessage, error) {
	put := filepath.Join(s.Dir, collection+".json")
	raw, err := os.ReadFile(put)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("nema datoteke %s", put)
	}
	if err != nil {
		return nil, err
	}
	var out []json.RawMessage
	if err := json.Unmarshal(ocistiIzvoz(raw), &out); err != nil {
		return nil, fmt.Errorf("%s: datoteka nije popis zapisa u obliku JSON: %w", collection, err)
	}
	return out, nil
}

// Asset dohvaća datoteku iz Directusa (/assets/{id}); upit su Directusove
// pretvorbe, npr. "width=1600&fit=inside&format=jpg", ili prazno za izvornu
func (s HTTPSource) Asset(ctx context.Context, id, upit string) ([]byte, error) {
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}
	u := strings.TrimRight(s.URL, "/") + "/assets/" + url.PathEscape(id)
	if upit != "" {
		u += "?" + upit
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.Token)
	req.Header.Set("User-Agent", "gocop-import/0.1")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("assets/%s: Directus odgovorio %d", id, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 60<<20))
}

// LoadEnv čita DIRECTUS_URL i DIRECTUS_TOKEN iz datoteke oblika KLJUČ=vrijednost
func LoadEnv(path string) (HTTPSource, error) {
	f, err := os.Open(path)
	if err != nil {
		return HTTPSource{}, err
	}
	defer f.Close()
	var src HTTPSource
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch strings.TrimSpace(k) {
		case "DIRECTUS_URL":
			src.URL = v
		case "DIRECTUS_TOKEN":
			src.Token = v
		}
	}
	if src.URL == "" || src.Token == "" {
		return src, fmt.Errorf("%s ne sadrži DIRECTUS_URL i DIRECTUS_TOKEN", path)
	}
	return src, nil
}

// Deps su spremišta u koja uvoz piše
type Deps struct {
	Readings   *repository.ReadingRepository
	Stations   *repository.StationRepository
	Structures *repository.StructureRepository
	Knjiga     Knjiga // zna što je u goCOP-u obrisano
	Log        func(format string, args ...any)
	// DryRun samo broji: ne stvara postaje ni objekte i ne upisuje očitanja
	DryRun bool
	// StvoriObjekte upisuje crpnu stanicu ili ustavu koje registar nema, s
	// istom šifrom kakvu daje sjeme (bp16-…), i veže je na letve istog
	// imena. Bez toga se njihova očitanja preskaču.
	StvoriObjekte bool
	BezLetve      bool // upiši i kad neka strana objekta u goCOP-u nema letvu
}

// Report je sažetak jednog uvoza
type Report struct {
	Fetched  int
	Inserted int
	Skipped  int // već postojala
	// Obrisano su očitanja koja je netko u goCOP-u obrisao; uvoz ih ne vraća.
	// Među njima su i drugi zapisi iz BP16 za isti trenutak, koje nabraja
	// ObrisaniTrenuci.
	Obrisano        int
	ObrisaniTrenuci []string
	// IstiTrenutak su vodostaji koji nisu upisani jer letva za taj trenutak
	// već ima očitanje, a RazlikeTrenutka oni među njima s drugom vrijednošću
	IstiTrenutak    int
	RazlikeTrenutka []string
	// Krivo su vodostaji uređaja („Telemetrija”) koji nisu upisani jer su za
	// taj trenutak u goCOP-u označeni kao krivi, obrisani ili ispražnjeni
	Krivo int
	// Razlike su prije uvezena očitanja koja se razlikuju od evidencije: u
	// njoj ili u goCOP-u su poslije ispravljena. Uvoz ih ne mijenja.
	Razlike []string
	// ObrisanoIzRegistra su letve i objekti koje je netko u goCOP-u obrisao;
	// uvoz ih ne stvara opet, a njihova očitanja preskače
	ObrisanoIzRegistra []string
	// IzvanRaspona su vrijednosti izvan raspona ručnog upisa, koje se ne
	// upisuju. Ostatak zapisa se upiše, a Odbaceno su zapisi kojima bez tih
	// vrijednosti ne ostane ništa ili im je nemoguće vrijeme. Njih uvoz
	// upiše kad se u evidenciji isprave. IzvanRasponaZapisi ih sve nabraja.
	IzvanRaspona       int
	Odbaceno           int
	IzvanRasponaZapisi []string
	// BezLetve su vodostaji objekata koji se ne upisuju jer strana objekta u
	// goCOP-u nema letvu, po objektu i strani. Dok ih ima, upis staje.
	// Prazno su zapisi u kojima, i kad se takav vodostaj izuzme, nema ničega
	// za upis: ni vodostaja ni napomene ni stanja. Ne upisuju se, kao ni u
	// ručnom upisu.
	BezLetve      map[string]int
	Prazno        int
	smijeBezLetve bool // upis je dopušten i s takvim vodostajima
	Unmapped      map[string]int
	// Nepoznata su stanja crpnih stanica i zapornica kojih goCOP nema na
	// popisu; uvoz ih upisuje u napomenu očitanja
	Nepoznata map[string]int
	// Necitljivi su zapisi koji se preskaču jer im datum ili vrijeme nije
	// čitljivo, a USedam očitanja bez vremena, kojima se uzima 07:00
	Necitljivi  []string
	USedam      int
	Upozorenja  []string // primjedbe na izvoz koje uvoz ne prekidaju
	DryRun      bool     // pregled: ništa nije upisano
	poLetvi     map[kljucLetve]*RedakLetve
	NewStations []string
	NoviObjekti []string
	// DopunjeniPogoni su crpne stanice kojima su prazni kapacitet, vodostaji
	// pogona ili kota nule dopunjeni iz evidencije
	DopunjeniPogoni []string
	// DopunjeneKote su letve crpnih stanica koje su dobile kotu nule iz
	// evidencije
	DopunjeneKote []string
	// DopunjeneVeze su postojeći objekti koji su dobili letvu koju nisu imali
	DopunjeneVeze []string
}

type lookupRow struct {
	ID     int    `json:"id"`
	Naziv  string `json:"naziv"`
	Status string `json:"status"`
	// samo crpne stanice: kapacitet (m³/s), vodostaj uključenja i
	// zaustavljanja (cm) i kota nule letve (m n. m., Trst)
	Kapacitet     *string `json:"kapacitet"`
	Rad           *string `json:"rad"`
	Zaustavljanje *string `json:"zaustavljanje"`
	NulaLetve     *string `json:"nula_letve"`
}

type csRow struct {
	ID          int     `json:"id"`
	CS          int     `json:"crpna_stanica"`
	Datum       string  `json:"datum"`
	Vrijeme     string  `json:"vrijeme"`
	Stanje      string  `json:"stanje_cs"`
	Vodostaj    *int    `json:"vodostaj"`
	Ag1         *int    `json:"ag_1"`
	Ag2         *int    `json:"ag_2"`
	Ag3         *int    `json:"ag_3"`
	Napomena    *string `json:"napomena"`
	DateCreated string  `json:"date_created"`
}

type ustavaRow struct {
	ID          int     `json:"id"`
	Ustava      int     `json:"ustava"`
	Datum       string  `json:"datum"`
	Vrijeme     string  `json:"vrijeme"`
	Uzvodni     *int    `json:"vodostaj_uzvodni"`
	Nizvodni    *int    `json:"vodostaj_nizvodni"`
	Zapornica   *string `json:"zapornica"`
	Napomena    *string `json:"napomena"`
	DateCreated string  `json:"date_created"`
}

type ostaliRow struct {
	ID          int     `json:"id"`
	Vodomjer    int     `json:"vodomjer"`
	Datum       string  `json:"datum"`
	Vrijeme     string  `json:"vrijeme"`
	Vodostaj    *int    `json:"vodostaj"`
	Napomena    *string `json:"napomena"`
	DateCreated string  `json:"date_created"`
}

// stationSpec kaže na koju našu postaju ide Directus vodomjer; postaje kojih
// nema u registru (mađarske uzvodne, letve na Dunavu) uvoz stvara.
type stationSpec struct {
	Code        string
	Name        string
	Watercourse string
	Note        string
}

var gaugeStations = map[string]stationSpec{
	"Dunav - Batina":                {Code: "batina"},
	"Dunav - Tikveš":                {Code: "tikves"},
	"Drava - Belišće":               {Code: "belisce"},
	"Drava - Osijek":                {Code: "osijek"},
	"P. Karašica - Branjin vrh":     {Code: "branjin-vrh"},
	"P. Karašica - Popovac":         {Code: "popovac"},
	"O.K. Karašica - Luč":           {Code: "luc"},
	"Drava - CS Velika":             {Code: "cs-velika"},
	"Dunav - Mohacs (HU)":           {Code: "mohacs", Name: "Mohács (HU)", Watercourse: "Dunav", Note: "Mađarska uzvodna postaja na Dunavu; očitanja se prepisuju iz mađarskog hidrološkog servisa."},
	"Dunav - Budapest (HU)":         {Code: "budapest", Name: "Budapest (HU)", Watercourse: "Dunav", Note: "Mađarska uzvodna postaja na Dunavu; očitanja se prepisuju iz mađarskog hidrološkog servisa."},
	"Menetfok":                      {Code: "menetfok", Name: "Menetfok (HU)", Note: "Mađarska uzvodna postaja iz evidencije VGI Baranja; voda nije utvrđena."},
	"Dunav - Zlatna Greda":          {Code: "zlatna-greda", Name: "Zlatna Greda", Watercourse: "Dunav", Note: "Letva na Dunavu kod CS Zlatna Greda, iz evidencije VGI Baranja."},
	"Dunav - Zmajevac":              {Code: "dunav-zmajevac", Name: "Ustava Zmajevac (nizvodno)", Watercourse: "Zmajevački Dunavac", Note: "Nizvodna letva Ustave Zmajevac, na Zmajevačkom Dunavcu u inundaciji Dunava (BP 34); evidencija VGI Baranja je vodi kao „Dunav – Zmajevac“. Nije isto što i letva na lateralnom kanalu."},
	"P. Karašica - Villány (HU)":    {Code: "villany", Name: "Villány (HU)", Watercourse: "Karašica", Note: "Mađarska uzvodna postaja na Karašici."},
	"P. Karašica - Szederkény (HU)": {Code: "szederkeny", Name: "Szederkény (HU)", Watercourse: "Karašica", Note: "Mađarska uzvodna postaja na Karašici."},
	// Sakadaš je ista letva kao Ustava Kopačevo (nizvodno), pa se vodi pod njom
	"Dunav - Sakadaš (Kopačevo vanjski)": {Code: "ustava-kopacevo-nizvodno"},
}

var (
	// "Očitao Ime Prezime. ostatak" — osoba su prve dvije riječi (ili jedna,
	// kad druga ne počinje velikim slovom), ostatak je napomena
	reObserver      = regexp.MustCompile(`^[Oo]čita[ol]a?\s+(\p{L}+(?:\s+\p{Lu}\p{L}*)?)\s*(.*)$`)
	reObserverRadio = regexp.MustCompile(`^[Oo]čita[ol]a?\s+i\s+(radio|pokrenuo crpku|zaustavio crpku|pokrenuo CS|pokrenio|pokrenu crpku)\s+(\p{L}+(?:\s+\p{Lu}\p{L}*)?)\s*(.*)$`)
)

// splitNote razdvaja "Očitao Ime Prezime. ostatak" na osobu i napomenu
func splitNote(raw *string) (observer, note string) {
	if raw == nil {
		return "", ""
	}
	s := strings.TrimSpace(*raw)
	if s == "" || s == "0" {
		return "", ""
	}
	if m := reObserverRadio.FindStringSubmatch(s); m != nil {
		return strings.TrimSpace(m[2]), joinNote("i "+m[1], tidyRest(m[3]))
	}
	if m := reObserver.FindStringSubmatch(s); m != nil {
		return strings.TrimSpace(m[1]), tidyRest(m[2])
	}
	return "", s
}

// tidyRest skida uvodnu interpunkciju i zagrade oko ostatka napomene
func tidyRest(rest string) string {
	rest = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(rest), ".,;:-–"))
	if strings.HasPrefix(rest, "(") && strings.HasSuffix(rest, ")") {
		rest = strings.TrimSpace(rest[1 : len(rest)-1])
	}
	return strings.TrimSpace(strings.TrimRight(rest, "."))
}

// mapState prevodi stanje crpne stanice; stanje kojeg na popisu nema ide u
// napomenu
func mapState(s string) (stanje, extra string) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "mirovanje":
		return models.StructureStateIdle, ""
	case "pokretanje cs", "pokretanje":
		return models.StructureStateStarting, ""
	case "zaustavljanje cs", "zaustavljanje":
		return models.StructureStateStopping, ""
	case "sifoniranje cs", "sifoniranje":
		return models.StructureStateSiphoning, ""
	case "kvar":
		return models.StructureStateFault, ""
	case "":
		return "", ""
	}
	return "", "stanje: " + strings.TrimSpace(s)
}

func mapGate(raw *string) (gate, extra string) {
	if raw == nil {
		return "", ""
	}
	switch strings.ToLower(strings.TrimSpace(*raw)) {
	case "z":
		return models.GateClosed, ""
	case "o":
		return models.GateOpen, ""
	case "do", "dz":
		return models.GatePartial, ""
	case "":
		return "", ""
	}
	return "", "zapornica: " + strings.TrimSpace(*raw)
}

func measured(datum, vrijeme string) (time.Time, error) {
	if vrijeme == "" {
		vrijeme = "07:00:00"
	}
	return time.ParseInLocation("2006-01-02 15:04:05", datum+" "+vrijeme, models.Zagreb)
}

func created(s string) time.Time {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC()
	}
	return time.Now().UTC()
}

func joinNote(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "; ")
}

func sourceFor(note string) string {
	if strings.EqualFold(strings.TrimSpace(note), "telemetrija") {
		return models.ReadingSourceAutomatic
	}
	return models.ReadingSourceManual
}

// novaLetva upisuje letvu koje u registru nema. Vraća nil kad se njezina
// očitanja preskaču: uvoz joj ne zna naziv ili ju je netko u goCOP-u obrisao.
func novaLetva(ctx context.Context, deps Deps, rep *Report, spec stationSpec, naziv string, logf func(string, ...any)) (*models.Station, error) {
	if spec.Name == "" {
		logf("Uvoz BP16: postaja „%s“ (%s) ne postoji u registru — očitanja se preskaču", naziv, spec.Code)
		return nil, nil
	}
	st := &models.Station{
		ID: db.StableID("station", spec.Code), Code: spec.Code, Name: spec.Name,
		Watercourse: spec.Watercourse, WatercourseSource: models.WatercourseFromName,
		SourceName: naziv, Notes: spec.Note, NeedsReview: true,
		ReviewNote:      "postaja uvezena iz evidencije VGI Baranja bez pragova obrane",
		ZeroDatumSystem: "TRST", ZeroDatumNewSystem: "HVRS71",
	}
	if obrisana, err := obrisanoUKnjizi(ctx, deps.Knjiga, repository.EntityStations, st.ID.String()); err != nil {
		return nil, err
	} else if obrisana {
		rep.ObrisanoIzRegistra = append(rep.ObrisanoIzRegistra, "letva "+spec.Name)
		return nil, nil
	}
	if !deps.DryRun {
		if err := deps.Stations.CreateStation(ctx, st); err != nil {
			return nil, fmt.Errorf("stvaranje postaje %s: %w", spec.Code, err)
		}
	}
	rep.NewStations = append(rep.NewStations, spec.Name)
	logf("Uvoz BP16: nova letva „%s“ (%s)", spec.Name, spec.Code)
	return st, nil
}

// Run izvodi uvoz: pročita šifrarnike, preslika ih na naše registre, pa
// očitanja upiše u serijama po 1000 s verzijama u knjizi
func Run(ctx context.Context, src Source, deps Deps) (Report, error) {
	rep := Report{Unmapped: map[string]int{}, Nepoznata: map[string]int{}, BezLetve: map[string]int{}, smijeBezLetve: deps.BezLetve, DryRun: deps.DryRun, poLetvi: map[kljucLetve]*RedakLetve{}}
	logf := deps.Log
	if logf == nil {
		logf = func(string, ...any) {}
	}
	zbirke, upozorenja, err := procitajOcitanja(ctx, src, deps)
	rep.Upozorenja = upozorenja
	if err != nil {
		return rep, err
	}

	structures, err := deps.Structures.ListMaticne(ctx, "", 16, "", "")
	if err != nil {
		return rep, err
	}
	structByName := map[string]string{}
	postojeci := map[string]models.Structure{}
	for _, st := range structures {
		structByName[strings.ToLower(st.Name)] = st.ID.String()
		postojeci[strings.ToLower(st.Name)] = st
	}
	letve, err := deps.Stations.ListStations(ctx, "", "", "", false)
	if err != nil {
		return rep, err
	}
	objekti := map[string]models.Structure{}
	letvaPoImenu := map[string]string{}
	kote, opisi := map[string]bool{}, map[string]string{}
	for _, l := range letve {
		opisi[l.ID.String()] = opisLetve(l)
		letvaPoImenu[strings.ToLower(strings.TrimSpace(l.Name))] = l.ID.String()
		kote[l.ID.String()] = l.KotaNM
	}
	resolveStructure := func(collection, vrsta string, rows []lookupRow) (map[int]string, error) {
		out := map[int]string{}
		for _, r := range rows {
			naziv := strings.TrimSpace(r.Naziv)
			if id, ok := structByName[strings.ToLower(naziv)]; ok {
				out[r.ID] = id
				// objekt postoji, ali mu letva možda tek sad postoji: dopuni
				// samo prazna polja, ručno upisano se ne dira
				if st, ima := postojeci[strings.ToLower(naziv)]; ima && deps.StvoriObjekte {
					d := dopuna{ctx: ctx, deps: deps, rep: &rep, logf: logf, letve: letve}
					if err := d.postojeci(&st, r, vrsta, letvaPoImenu); err != nil {
						return out, err
					}
					postojeci[strings.ToLower(naziv)] = st
				}
				objekti[id] = postojeci[strings.ToLower(naziv)]
				continue
			}
			if r.Status == "archived" {
				continue
			}
			if !deps.StvoriObjekte {
				logf("Uvoz BP16: %s „%s“ nema objekt u registru — očitanja se preskaču", collection, r.Naziv)
				continue
			}
			o, err := noviObjekt(naziv, vrsta, letvaPoImenu)
			if err != nil {
				return out, err
			}
			if obrisan, err := obrisanoUKnjizi(ctx, deps.Knjiga, repository.EntityStructures, o.ID.String()); err != nil {
				return out, err
			} else if obrisan {
				rep.ObrisanoIzRegistra = append(rep.ObrisanoIzRegistra, collection+" "+naziv)
				continue
			}
			d := dopuna{ctx: ctx, deps: deps, rep: &rep, logf: logf, letve: letve}
			d.pogon(o, r)
			if !deps.DryRun {
				if err := deps.Structures.CreateStructure(ctx, o); err != nil {
					return out, fmt.Errorf("stvaranje objekta %s: %w", naziv, err)
				}
			}
			structByName[strings.ToLower(naziv)] = o.ID.String()
			out[r.ID] = o.ID.String()
			postojeci[strings.ToLower(naziv)] = *o
			objekti[o.ID.String()] = *o
			rep.NoviObjekti = append(rep.NoviObjekti, opisObjekta(o, letve))
			logf("Uvoz BP16: nov objekt „%s“ (%s)", naziv, opisObjekta(o, letve))
			if err := d.kota(o, r); err != nil {
				return out, err
			}
		}
		return out, nil
	}

	csLookup := redovi[lookupRow](zbirke, "crpne_stanice")
	ustavaLookup := redovi[lookupRow](zbirke, "ustave")
	gaugeLookup := redovi[lookupRow](zbirke, "vodomjerna_letva")

	// Nove letve nastaju prije povezivanja objekata, kako bi ustave (npr.
	// Ustava Zmajevac) odmah dobile vezu i na novonastalu nizvodnu letvu.
	gaugeMap, nazivi := map[int]string{}, map[string]string{}
	for _, g := range gaugeLookup {
		spec, ok := gaugeStations[strings.TrimSpace(g.Naziv)]
		if !ok {
			logf("Uvoz BP16: vodomjer „%s“ nije preslikan na postaju — očitanja se preskaču", g.Naziv)
			continue
		}
		st, err := deps.Stations.GetStationByCode(ctx, spec.Code)
		if err != nil {
			return rep, err
		}
		if st == nil {
			if st, err = novaLetva(ctx, deps, &rep, spec, g.Naziv, logf); err != nil {
				return rep, err
			}
			if st == nil {
				continue
			}
			letve = append(letve, *st)
			opisi[st.ID.String()] = opisLetve(*st) + ", NOVA"
			letvaPoImenu[strings.ToLower(strings.TrimSpace(st.Name))] = st.ID.String()
			kote[st.ID.String()] = st.KotaNM
		}
		gaugeMap[g.ID] = st.ID.String()
		nazivi[st.ID.String()] = g.Naziv
	}

	csMap, err := resolveStructure("crpna stanica", models.StructureKindPumpingStation, csLookup)
	if err != nil {
		return rep, err
	}
	ustavaMap, err := resolveStructure("ustava", models.StructureKindSluice, ustavaLookup)
	if err != nil {
		return rep, err
	}

	u := &uvozOcitanja{ctx: ctx, deps: deps, rep: &rep, kote: kote, objekti: objekti, letve: opisi, nazivi: nazivi, zauzeto: map[trenutakLetve][]models.Reading{}, odbaceno: map[string]map[int64]bool{}}
	if err := u.citajUvezeno(); err != nil {
		return rep, err
	}

	// 1. Crpne stanice
	for _, r := range redovi[csRow](zbirke, "vodostaji_na_crpnim_stanicama") {
		sid, ok := csMap[r.CS]
		if !ok {
			rep.Unmapped[opisNepoznatog("crpna stanica", r.CS, csLookup)]++
			continue
		}
		at, ok := u.vrijeme("vodostaji_na_crpnim_stanicama", r.ID, r.Datum, r.Vrijeme)
		if !ok {
			continue
		}
		observer, note := splitNote(r.Napomena)
		stanje, extra := mapState(r.Stanje)
		u.nepoznato(extra)
		rd := models.Reading{
			ID: db.StableID("reading-bp16-cs", strconv.Itoa(r.ID)), StructureID: sid, MeasuredAt: at.UTC(),
			LevelCm: r.Vodostaj, Source: sourceFor(note), Origin: models.ReadingOriginBP16,
			SourceRef: "directus:vodostaji_na_crpnim_stanicama:" + strconv.Itoa(r.ID),
			Observer:  observer, StructureState: stanje, AgHours1: r.Ag1, AgHours2: r.Ag2, AgHours3: r.Ag3,
			Note: joinNote(note, extra), CreatedAt: created(r.DateCreated),
		}
		rd.UpdatedAt = rd.CreatedAt
		if err := u.dodaj(rd); err != nil {
			return rep, err
		}
	}

	// 2. Ustave
	for _, r := range redovi[ustavaRow](zbirke, "vodostaji_na_ustavama") {
		sid, ok := ustavaMap[r.Ustava]
		if !ok {
			rep.Unmapped[opisNepoznatog("ustava", r.Ustava, ustavaLookup)]++
			continue
		}
		at, ok := u.vrijeme("vodostaji_na_ustavama", r.ID, r.Datum, r.Vrijeme)
		if !ok {
			continue
		}
		observer, note := splitNote(r.Napomena)
		gate, extra := mapGate(r.Zapornica)
		u.nepoznato(extra)
		rd := models.Reading{
			ID: db.StableID("reading-bp16-ustava", strconv.Itoa(r.ID)), StructureID: sid, MeasuredAt: at.UTC(),
			LevelCm: r.Uzvodni, Level2Cm: r.Nizvodni, Source: sourceFor(note), Origin: models.ReadingOriginBP16,
			SourceRef: "directus:vodostaji_na_ustavama:" + strconv.Itoa(r.ID),
			Observer:  observer, Gate: gate, Note: joinNote(note, extra), CreatedAt: created(r.DateCreated),
		}
		rd.UpdatedAt = rd.CreatedAt
		if err := u.dodaj(rd); err != nil {
			return rep, err
		}
	}

	// 3. Ostali vodomjeri
	for _, r := range redovi[ostaliRow](zbirke, "ostali_vodostaji") {
		sid, ok := gaugeMap[r.Vodomjer]
		if !ok {
			rep.Unmapped[opisNepoznatog("vodomjer", r.Vodomjer, gaugeLookup)]++
			continue
		}
		at, ok := u.vrijeme("ostali_vodostaji", r.ID, r.Datum, r.Vrijeme)
		if !ok {
			continue
		}
		observer, note := splitNote(r.Napomena)
		rd := models.Reading{
			ID: db.StableID("reading-bp16-vodomjer", strconv.Itoa(r.ID)), StationID: sid, MeasuredAt: at.UTC(),
			LevelCm: r.Vodostaj, Source: sourceFor(note), Origin: models.ReadingOriginBP16,
			SourceRef: "directus:ostali_vodostaji:" + strconv.Itoa(r.ID),
			Observer:  observer, Note: note, CreatedAt: created(r.DateCreated),
		}
		rd.UpdatedAt = rd.CreatedAt
		if err := u.dodaj(rd); err != nil {
			return rep, err
		}
	}
	if err := u.upisi(); err != nil {
		return rep, err
	}
	return rep, nil
}

// opisRaspona je dio sažetka o odbačenom izvan raspona; prazan kad ga nema
func (r Report) opisRaspona() string {
	if r.IzvanRaspona == 0 {
		return ""
	}
	return fmt.Sprintf(", nije upisano zbog raspona: vrijednosti %d, cijelih zapisa %d", r.IzvanRaspona, r.Odbaceno)
}

// Summary je jedan redak izvješća za dnevnik
func (r Report) Summary() string {
	s := fmt.Sprintf("pročitano %d, %s %d, već postojalo %d", r.Fetched, upisanoIliZaUpis(r.DryRun), r.Inserted, r.Skipped) + r.opisPreskocenog() + r.opisRaspona() + r.opisBezLetve() +
		akoIma(", preskočeno zbog nečitljivog datuma ili vremena %d", len(r.Necitljivi))
	if len(r.NewStations) > 0 {
		s += ", nove postaje: " + strings.Join(r.NewStations, ", ")
	}
	for _, b := range []struct {
		tekst string
		n     int
	}{
		{", novih objekata %d", len(r.NoviObjekti)},
		{", crpnih stanica s dopunjenim pogonom %d", len(r.DopunjeniPogoni)},
		{", letava s dopunjenom kotom nule %d", len(r.DopunjeneKote)},
		{", objekata s dopunjenim letvama %d", len(r.DopunjeneVeze)},
	} {
		if b.n > 0 {
			s += fmt.Sprintf(b.tekst, b.n)
		}
	}
	if len(r.Unmapped) > 0 {
		s += ", preskočeno bez veze: " + strings.Join(brojevi(r.Unmapped), ", ")
	}
	return s
}

// noviObjekt gradi crpnu stanicu ili ustavu iz naziva u evidenciji Baranje.
// Šifra je ona koju daje sjeme registra (bp16-cs-draz, bp16-ustava-…), pa
// objekt dobiva isti identitet na svakom čvoru. Letva se traži po imenu:
// ista kao objekt, a kod ustave par „(uzvodno)“ i „(nizvodno)“ — Ustava
// Kopačevo drži Kanal Kopačevo s jedne strane i Dunavac u Kopačkom ritu s
// druge, i očitanje nosi oba vodostaja.
func noviObjekt(naziv, vrsta string, letvaPoImenu map[string]string) (*models.Structure, error) {
	code := "bp16-" + hydro.Slug(naziv)
	o := &models.Structure{
		ID: db.StableID("structure", code), Code: code, Name: naziv, Kind: vrsta,
		SectorID: "B", AreaID: 16, Origin: models.ReadingOriginBP16,
	}
	k := strings.ToLower(naziv)
	if id, ok := letvaPoImenu[k]; ok {
		o.StationID = id
	}
	// crpna stanica i ustava na istom mjestu dijele letvu: „CS i ustava
	// Zmajevac“ je jedna letva za oba objekta
	for _, pred := range []string{"cs ", "ustava "} {
		if o.StationID == "" && strings.HasPrefix(k, pred) {
			if id, ok := letvaPoImenu["cs i ustava "+strings.TrimPrefix(k, pred)]; ok {
				o.StationID = id
			}
		}
	}
	// crpna stanica bez vlastite letve crpi iz glavnog dovodnog kanala, a on je
	// uzvodna strana istoimene ustave: CS Puškaš i Ustava Puškaš dijele GDK
	if vrsta == models.StructureKindPumpingStation && o.StationID == "" && strings.HasPrefix(k, "cs ") {
		if id, ok := letvaPoImenu["ustava "+strings.TrimPrefix(k, "cs ")+" (uzvodno)"]; ok {
			o.StationID = id
		}
	}
	if vrsta == models.StructureKindSluice {
		if id, ok := letvaPoImenu[k+" (uzvodno)"]; ok {
			o.StationID = id
		}
		if id, ok := letvaPoImenu[k+" (nizvodno)"]; ok {
			o.StationDownID = id
		}
	}
	return o, nil
}

func opisObjekta(o *models.Structure, letve []models.Station) string {
	ime := func(id string) string {
		for _, l := range letve {
			if l.ID.String() == id {
				return l.Code
			}
		}
		return ""
	}
	s := o.Code
	if o.StationID != "" {
		s += " → " + ime(o.StationID)
	}
	if o.StationDownID != "" {
		s += " / nizvodno " + ime(o.StationDownID)
	}
	if o.StationID == "" && o.StationDownID == "" {
		s += " (bez letve)"
	}
	return s
}

// dopuniPogon popuni prazna polja crpne stanice iz evidencije: kapacitet
// crpki i okvirne vodostaje uključenja i zaustavljanja (broj u zagradi je
// iznimka i ostaje u zapisu). Upisano u programu se ne dira.
func dopuniPogon(st *models.Structure, r lookupRow) bool {
	if !st.IsPumpingStation() {
		return false
	}
	kapacitet := popuni(&st.CapacityText, strings.ReplaceAll(tekstPolja(r.Kapacitet), ".", ","))
	rad := popuni(&st.StartText, tekstPolja(r.Rad))
	if rad {
		st.StartCm = models.VodostajPogona(st.StartText)
	}
	stop := popuni(&st.StopText, tekstPolja(r.Zaustavljanje))
	if stop {
		st.StopCm = models.VodostajPogona(st.StopText)
	}
	return kapacitet || rad || stop
}

// dopuna popunjava prazna polja objekata iz evidencije i bilježi to u
// izvještaj uvoza
type dopuna struct {
	ctx   context.Context
	deps  Deps
	rep   *Report
	logf  func(string, ...any)
	letve []models.Station
}

// postojeci dopuni objektu koji već postoji prazne veze na letve, a crpnoj
// stanici i pogon i kotu nule letve
func (d dopuna) postojeci(st *models.Structure, r lookupRow, vrsta string, letvaPoImenu map[string]string) error {
	o, _ := noviObjekt(st.Name, vrsta, letvaPoImenu) // noviObjekt ne javlja grešku; potpis je zbog stvaranja
	veze := dopuniVeze(st, o)
	if pogon := d.pogon(st, r); (veze || pogon) && !d.deps.DryRun {
		if err := d.deps.Structures.UpdateStructure(d.ctx, st); err != nil {
			return fmt.Errorf("dopuna objekta %s: %w", st.Name, err)
		}
	}
	if veze {
		d.rep.DopunjeneVeze = append(d.rep.DopunjeneVeze, opisObjekta(st, d.letve))
		d.logf("Uvoz BP16: objekt „%s“ dobiva letve (%s)", st.Name, opisObjekta(st, d.letve))
	}
	return d.kota(st, r)
}

// dopuniVeze postavi objektu letve koje nema, a ima ih objekt istog imena
// građen iz evidencije; ručno postavljene letve se ne diraju
func dopuniVeze(st, iz *models.Structure) bool {
	gore := popuni(&st.StationID, iz.StationID)
	dolje := popuni(&st.StationDownID, iz.StationDownID)
	return gore || dolje
}

// popuni upiše vrijednost u prazno polje i javi je li upisala
func popuni(polje *string, v string) bool {
	if *polje != "" || v == "" {
		return false
	}
	*polje = v
	return true
}

// tekstPolja je obrezan tekst polja iz evidencije, prazan kad polja nema
func tekstPolja(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

// kotaZaLetvu je kota nule iz evidencije i letva crpne stanice na koju ide;
// nečitljiva kota ili stanica bez letve ne daju ništa
func kotaZaLetvu(st *models.Structure, r lookupRow) (float64, uuid.UUID, bool) {
	if !st.IsPumpingStation() || r.NulaLetve == nil {
		return 0, uuid.Nil, false
	}
	n, err := strconv.ParseFloat(strings.ReplaceAll(tekstPolja(r.NulaLetve), ",", "."), 64)
	if err != nil {
		return 0, uuid.Nil, false
	}
	id, err := uuid.Parse(st.StationID)
	if err != nil {
		return 0, uuid.Nil, false
	}
	return n, id, true
}

// pogon popuni prazan pogon crpne stanice i zabilježi ga
func (d dopuna) pogon(st *models.Structure, r lookupRow) bool {
	if !dopuniPogon(st, r) {
		return false
	}
	d.rep.DopunjeniPogoni = append(d.rep.DopunjeniPogoni, opisPogona(st))
	d.logf("Uvoz BP16: crpna stanica „%s“ dobiva pogon (%s)", st.Name, opisPogona(st))
	return true
}

// kota upiše kotu nule iz evidencije (m n. m., Trst) na letvu povezanu s
// crpnom stanicom, samo kad letva kotu još nema
func (d dopuna) kota(st *models.Structure, r lookupRow) error {
	n, id, ok := kotaZaLetvu(st, r)
	if !ok {
		return nil
	}
	letva, err := d.deps.Stations.GetStationByID(d.ctx, id)
	if err != nil || letva == nil || letva.ZeroDatum != nil {
		return err
	}
	letva.ZeroDatum, letva.ZeroDatumSystem = &n, "TRST"
	if !d.deps.DryRun {
		if err := d.deps.Stations.UpdateStation(d.ctx, letva); err != nil {
			return fmt.Errorf("kota nule letve %s: %w", letva.Name, err)
		}
	}
	kota := fmt.Sprintf("%s: %.2f m n. m. (Trst)", letva.Name, n)
	d.rep.DopunjeneKote = append(d.rep.DopunjeneKote, kota)
	d.logf("Uvoz BP16: letva dobiva kotu nule %s", kota)
	return nil
}

// opisPogona je kratki opis pogona za izvještaj uvoza
func opisPogona(st *models.Structure) string {
	return fmt.Sprintf("%s: crpki %d (%s m³/s), uključenje %s, zaustavljanje %s", st.Name, len(st.Crpke()), st.CapacityText, st.StartText, st.StopText)
}
