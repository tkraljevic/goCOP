package pomocnik

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Alat read_section_rows (Odluke (9. 12. 2026.)): dionica redak po redak za
// usporedbu s Privitkom 1, bez djelatnika. Svaki redak ima oznaku po
// položaju (p2.o3), a version je sažetak sadržaja dionice: oznaka vrijedi
// unutar te verzije, pa alat za izmjenu dionice odbija izmjenu kad se
// dionica u međuvremenu promijenila. Stalni identifikator retka se ne
// uvodi, jer bi promijenio zapis dionice koji putuje razmjenom.

// najviseBajtovaRedaka je granica odgovora; veća dionica čita se po
// poddionicama (part)
const najviseBajtovaRedaka = 24 << 10

// RetciDioniceJa je dionica redak po redak
type RetciDioniceJa struct {
	Code        string          `json:"code"`
	Area        int             `json:"area"`
	Description string          `json:"description"`
	Notes       string          `json:"notes,omitempty"`
	Version     string          `json:"version"`
	Parts       []RetciDijelaJa `json:"parts"`
	Omitted     []int           `json:"omitted_parts,omitempty"`
	Note        string          `json:"note,omitempty"`
}

// RetciDijelaJa je poddionica s retcima; prazna polja ostaju prazna
type RetciDijelaJa struct {
	Row            string          `json:"row"`
	Watercourse    *VezaJa         `json:"watercourse"`
	StationingKind string          `json:"stationing_kind"`
	KmFrom         *float64        `json:"km_from"`
	KmTo           *float64        `json:"km_to"`
	Bank           string          `json:"bank"`
	Extent         string          `json:"extent,omitempty"`
	LengthKm       *float64        `json:"length_km"`
	Description    string          `json:"description,omitempty"`
	ProtectedText  string          `json:"protected_text,omitempty"`
	Unaligned      bool            `json:"unaligned,omitempty"`
	Embankments    []RedakNasipaJa `json:"embankments"`
	Objects        []RedakObjektJa `json:"objects"`
	Settlements    []RedakNaseljaJ `json:"settlements"`
	Stations       []RedakLetveJa  `json:"stations"`
	Gauges         []RedakKriterij `json:"gauges"`
}

// VezaJa je veza retka na registar: šifra ili identifikator i naziv
type VezaJa struct {
	ID   string `json:"id,omitempty"`
	Code string `json:"code,omitempty"`
	Name string `json:"name,omitempty"`
	Kind string `json:"kind,omitempty"`
}

// RedakNasipaJa je nasip na poddionici
type RedakNasipaJa struct {
	Row                string   `json:"row"`
	Name               string   `json:"name"`
	Structure          *VezaJa  `json:"structure"`
	WaterKind          string   `json:"water_kind,omitempty"`
	WaterFrom          *float64 `json:"water_from,omitempty"`
	WaterTo            *float64 `json:"water_to,omitempty"`
	EmbFrom            *float64 `json:"emb_from,omitempty"`
	EmbTo              *float64 `json:"emb_to,omitempty"`
	LengthKm           *float64 `json:"length_km,omitempty"`
	UgrozenoPoddionice bool     `json:"whole_part_settlements,omitempty"`
}

// RedakObjektJa je objekt na poddionici
type RedakObjektJa struct {
	Row            string   `json:"row"`
	Name           string   `json:"name"`
	Structure      *VezaJa  `json:"structure"`
	Watercourse    *VezaJa  `json:"watercourse,omitempty"`
	Bank           string   `json:"bank,omitempty"`
	StationingKind string   `json:"stationing_kind,omitempty"`
	Stationing     *float64 `json:"stationing,omitempty"`
	StationingText string   `json:"stationing_text,omitempty"`
	OnEmbankment   string   `json:"on_embankment,omitempty"`
}

// RedakNaseljaJ je ugroženo naselje ili općina iz registra
type RedakNaseljaJ struct {
	Row          string `json:"row"`
	Name         string `json:"name"`
	OnEmbankment string `json:"on_embankment,omitempty"`
}

// RedakLetveJa je mjerodavna letva iz registra
type RedakLetveJa struct {
	Row  string `json:"row"`
	ID   string `json:"id"`
	Code string `json:"code,omitempty"`
	Name string `json:"name,omitempty"`
}

// RedakKriterij je vodomjer ili kriterij kako stoji u Privitku
type RedakKriterij struct {
	Row       string `json:"row"`
	Name      string `json:"name"`
	Prep      string `json:"prep,omitempty"`
	Regular   string `json:"regular,omitempty"`
	Emergency string `json:"emergency,omitempty"`
	State     string `json:"state,omitempty"`
	Record    string `json:"record,omitempty"`
	Notes     string `json:"notes,omitempty"`
}

func alatReadSectionRows(iz IzvoriRegistara) Alat {
	return Alat{
		Ime: "read_section_rows",
		Opis: "Dionica redak po redak za usporedbu s Privitkom 1: opis i napomene dionice, poddionice, nasipi, objekti, naselja, letve i vodomjeri " +
			"kakvi su upisani, i kad su prazni, s oznakom svakog retka i verzijom dionice. Bez djelatnika; za njih je get_section.",
		Modul: models.ModuleRegisters, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"section":{"type":"string","description":"šifra dionice, oblik slovo sektora.područje.broj"},` +
			`"part":{"type":"integer","description":"redni broj poddionice, kad treba samo jedna"}},` +
			`"required":["section"],"additionalProperties":false}`),
		Izvedi: iz.readSectionRows,
	}
}

func (iz IzvoriRegistara) readSectionRows(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u struct {
		Section string `json:"section"`
		Part    int    `json:"part"`
	}
	if err := procitajUlaz("read_section_rows", ulaz, &u); err != nil {
		return nil, err
	}
	sec, err := iz.nadjiDionicu(u.Section)
	if err != nil {
		return nil, err
	}
	out := RetciDioniceJa{Code: sec.Code, Area: sec.AreaID, Description: sec.Description, Notes: sec.Notes}
	verzija, errVerzije := VerzijaDionice(*sec)
	out.Version = verzija
	out.Parts, out.Omitted, err = iz.dijeloviDionice(ctx, sec, u.Part, iz.teritorijDionice(ctx, sec.Code))
	if err := errors.Join(errVerzije, err); err != nil {
		return nil, err
	}
	if u.Part > 0 && len(out.Parts) == 0 {
		return nil, upita("Dionica %s nema poddionicu %d; ima ih %d. Pozovi bez part ili s postojećim brojem.", sec.Code, u.Part, len(sec.Parts))
	}
	if len(out.Omitted) > 0 {
		out.Note = fmt.Sprintf("Odgovor je prevelik, pa poddionice %s nisu prikazane. Pročitaj ih pozivom s part.", brojeviTekstom(out.Omitted))
	}
	return out, nil
}

// dijeloviDionice su poddionice s retcima, sve ili samo dio; one koje ne
// stanu u granicu odgovora vraćaju se kao izostavljene
func (iz IzvoriRegistara) dijeloviDionice(ctx context.Context, sec *models.Section, dio int,
	naselja map[string]string) (dijelovi []RetciDijelaJa, izostavljeni []int, err error) {
	dijelovi, velicina := []RetciDijelaJa{}, 0
	for _, p := range sec.Parts {
		if dio > 0 && p.Seq != dio {
			continue
		}
		d := iz.retciDijela(ctx, p, naselja)
		b, err := json.Marshal(d)
		if err != nil {
			return nil, nil, err
		}
		if velicina += len(b); velicina > najviseBajtovaRedaka && len(dijelovi) > 0 {
			izostavljeni = append(izostavljeni, p.Seq)
			continue
		}
		dijelovi = append(dijelovi, d)
	}
	return dijelovi, izostavljeni, nil
}

// VerzijaDionice je sažetak sadržaja dionice: mijenja se sa svakom
// izmjenom poddionica, opisa ili napomene
func VerzijaDionice(sec models.Section) (string, error) {
	b, err := json.Marshal(struct {
		Description string
		Notes       string
		Parts       []models.SectionPart
	}{sec.Description, sec.Notes, sec.Parts})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:6]), err
}

// retciDijela slaže poddionicu s oznakom svakog retka
func (iz IzvoriRegistara) retciDijela(ctx context.Context, p models.SectionPart, naselja map[string]string) RetciDijelaJa {
	dio := fmt.Sprintf("p%d", p.Seq)
	return RetciDijelaJa{Row: dio, Watercourse: veza("", p.WatercourseCode, p.WatercourseName, ""),
		StationingKind: p.StationingKind, KmFrom: p.KmFrom, KmTo: p.KmTo, Bank: p.Bank, Extent: p.Extent, LengthKm: p.LengthKm,
		Description: p.Description, ProtectedText: p.ProtectedText, Unaligned: p.Unaligned,
		Embankments: retciNasipa(dio, p.Embankments), Objects: retciObjekata(dio, p.Objects),
		Settlements: retciNaselja(dio, p.Territories, naselja), Stations: iz.retciLetava(ctx, dio, p.StationIDs),
		Gauges: retciKriterija(dio, p.Gauges)}
}

func retciNasipa(dio string, e []models.PartEmbankment) []RedakNasipaJa {
	out := []RedakNasipaJa{}
	for i, x := range e {
		out = append(out, RedakNasipaJa{Row: fmt.Sprintf("%s.n%d", dio, i+1), Name: x.Name,
			Structure: veza(x.StructureID, "", "", x.StructureKind), WaterKind: x.WaterKind, WaterFrom: x.WaterFrom, WaterTo: x.WaterTo,
			EmbFrom: x.EmbFrom, EmbTo: x.EmbTo, LengthKm: x.LengthKm, UgrozenoPoddionice: x.UgrozenoPoddionice})
	}
	return out
}

func retciObjekata(dio string, o []models.PartObject) []RedakObjektJa {
	out := []RedakObjektJa{}
	for i, x := range o {
		out = append(out, RedakObjektJa{Row: fmt.Sprintf("%s.o%d", dio, i+1), Name: x.Name,
			Structure: veza(x.StructureID, "", x.StructureName, x.StructureKind), Watercourse: veza("", x.WatercourseCode, x.WatercourseName, ""),
			Bank: x.Bank, StationingKind: x.StationingKind, Stationing: x.Stationing, StationingText: x.StationingText,
			OnEmbankment: x.OnEmbankment})
	}
	return out
}

// retciNaselja: naselje kojeg nema u registru teritorija ostaje s ključem
func retciNaselja(dio string, t []models.PartTerritory, naselja map[string]string) []RedakNaseljaJ {
	out := []RedakNaseljaJ{}
	for i, x := range t {
		ime, ima := naselja[x.Key()]
		if !ima {
			ime = "nije u registru teritorija (" + x.Key() + ")"
		}
		out = append(out, RedakNaseljaJ{Row: fmt.Sprintf("%s.t%d", dio, i+1), Name: ime, OnEmbankment: x.OnEmbankment})
	}
	return out
}

// retciLetava: letva koje više nema ostaje s identifikatorom, bez imena
func (iz IzvoriRegistara) retciLetava(ctx context.Context, dio string, ids []string) []RedakLetveJa {
	out := []RedakLetveJa{}
	for i, s := range ids {
		r := RedakLetveJa{Row: fmt.Sprintf("%s.l%d", dio, i+1), ID: s}
		if id, err := uuid.Parse(s); err == nil {
			if st, err := iz.Letve.GetStation(ctx, id); err == nil && st != nil {
				r.Code, r.Name = st.Code, st.Name
			}
		}
		out = append(out, r)
	}
	return out
}

func retciKriterija(dio string, g []models.GaugeItem) []RedakKriterij {
	out := []RedakKriterij{}
	for i, x := range g {
		out = append(out, RedakKriterij{Row: fmt.Sprintf("%s.v%d", dio, i+1), Name: x.StationName, Prep: x.PrepCm,
			Regular: x.RegularCm, Emergency: x.EmergCm, State: x.CriticalCm, Record: x.RecordCm, Notes: x.Notes})
	}
	return out
}

// veza je veza na registar, nil kad je redak nema
func veza(id, sifra, naziv, vrsta string) *VezaJa {
	if id == "" && sifra == "" {
		return nil
	}
	if vrsta != "" {
		vrsta = models.StructureKindLabel(vrsta)
	}
	return &VezaJa{ID: id, Code: sifra, Name: naziv, Kind: vrsta}
}

// brojeviTekstom: 2, 3 i 5
func brojeviTekstom(n []int) string {
	s := make([]string, len(n))
	for i, x := range n {
		s[i] = fmt.Sprint(x)
	}
	if len(s) == 1 {
		return s[0]
	}
	return strings.Join(s[:len(s)-1], ", ") + " i " + s[len(s)-1]
}
