package pomocnik

import (
	"cmp"
	"context"
	"encoding/json"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Zadano razdoblje povijesti obrane dionice
const zadanaPovijestObrane = 365 * 24 * time.Hour

// BezObrane je stanje dionice na kojoj ne traje nijedan stadij obrane
// (Odluke (6. 11. 2026.): dionica bez stadija je u preventivnoj obrani)
const BezObrane = "preventivna obrana (nema proglašenog stadija)"

func alatGetDefenseStatus(iz IzvoriRegistara) Alat {
	return Alat{
		Ime: "get_defense_status",
		Opis: "Zovi za pitanje traje li obrana: proglašeni stadij po dionicama i koliko ih je u kojem (by_phase), a uz " +
			"section i povijest proglašenja (zadano zadnjih godinu dana; uz section se only_in_defense zanemaruje). " +
			"Stadij ne zaključuj iz vodostaja ni prognoze; pragove i zadužene daje get_section.",
		Modul: Uvijek, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"section":{"type":"string","description":"šifra dionice, oblik slovo sektora.područje.broj; daje i povijest"},` +
			`"sector":{"type":"string","description":"oznaka sektora, npr. B"},` +
			`"area":{"type":"integer","description":"broj branjenog područja"},` +
			`"only_in_defense":{"type":"boolean","description":"samo dionice u obrani (uz section se zanemaruje)"},` +
			`"from":{"type":"string","description":"početak povijesti, YYYY-MM-DD ili YYYY-MM-DDTHH:MM (naše vrijeme); zadano godinu dana prije kraja"},` +
			`"to":{"type":"string","description":"kraj povijesti; zadano sada"}},` +
			`"additionalProperties":false}`),
		Izvedi: iz.getDefenseStatus,
	}
}

// upitObrane je ulaz alata get_defense_status
type upitObrane struct {
	Section       string `json:"section"`
	Sector        string `json:"sector"`
	Area          int    `json:"area"`
	OnlyInDefense bool   `json:"only_in_defense"`
	From          string `json:"from"`
	To            string `json:"to"`
}

// OdgovorObrane je odgovor alata get_defense_status
type OdgovorObrane struct {
	CurrentTime time.Time         `json:"current_time"`
	CurrentDay  string            `json:"current_day"`
	Total       int               `json:"total"`
	InDefense   int               `json:"in_defense"`
	ByPhase     []PoStadijuJa     `json:"by_phase"`
	Sections    []StanjeDioniceJa `json:"sections"`
}

// PoStadijuJa su dionice u jednom proglašenom stadiju, da ih model ne
// broji sam (izvanredno stanje nije izvanredna obrana)
type PoStadijuJa struct {
	Phase    string   `json:"phase"`
	Count    int      `json:"count"`
	Sections []string `json:"section_codes"`
}

// StanjeDioniceJa je stanje obrane jedne dionice
type StanjeDioniceJa struct {
	Code       string      `json:"code"`
	SectorID   string      `json:"sector_id"`
	AreaID     int         `json:"area_id"`
	Phase      string      `json:"phase"`
	InForce    bool        `json:"in_force"`
	Since      *time.Time  `json:"since,omitempty"`
	FromActs   bool        `json:"from_acts"`
	Background []StadijJa  `json:"background"`
	Act        *AktJa      `json:"act,omitempty"`
	DeclaredBy string      `json:"declared_by,omitempty"`
	Announced  []NajavaJa  `json:"announced"`
	History    []EpizodaJa `json:"history,omitempty"`
	Page       string      `json:"page"`
}

// StadijJa je niži stadij koji traje ispod najvišeg
type StadijJa struct {
	Phase string    `json:"phase"`
	Since time.Time `json:"since"`
}

// AktJa je ovjeren akt kojim je stadij proglašen
type AktJa struct {
	ID          string     `json:"id"`
	Number      string     `json:"number"`
	Title       string     `json:"title"`
	ValidFrom   time.Time  `json:"valid_from"`
	Signatory   string     `json:"signatory,omitempty"`
	CertifiedBy string     `json:"certified_by,omitempty"`
	CertifiedAt *time.Time `json:"certified_at,omitempty"`
	Page        string     `json:"page"`
}

// NajavaJa je ovjeren akt koji još nije stupio na snagu
type NajavaJa struct {
	Title     string    `json:"title"`
	Action    string    `json:"action"`
	Phase     string    `json:"phase"`
	ValidFrom time.Time `json:"valid_from"`
	Number    string    `json:"number,omitempty"`
}

// EpizodaJa je jedno razdoblje obrane na dionici
type EpizodaJa struct {
	StartedAt   time.Time  `json:"started_at"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
	Ongoing     bool       `json:"ongoing"`
	Phase       string     `json:"highest_phase"`
	Station     string     `json:"station,omitempty"`
	Basis       string     `json:"basis,omitempty"`
	DeclaredBy  string     `json:"declared_by,omitempty"`
	EndedBy     string     `json:"ended_by,omitempty"`
	ThresholdAt *time.Time `json:"threshold_crossed_at,omitempty"`
	PeakCm      *int       `json:"peak_cm,omitempty"`
	Note        string     `json:"note,omitempty"`
}

// getDefenseStatus: stanje obrane dionica po filtru, a za jednu dionicu i
// povijest
func (iz IzvoriRegistara) getDefenseStatus(ctx context.Context, k Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitObrane
	if err := procitajUlaz("get_defense_status", ulaz, &u); err != nil {
		return nil, err
	}
	dionice, err := iz.dioniceObrane(u)
	if err != nil {
		return nil, err
	}
	sad := iz.Sat()
	c, err := iz.citacObrane(ctx, k, sad)
	if err != nil {
		return nil, err
	}
	out := OdgovorObrane{CurrentTime: sad.In(models.Zagreb), CurrentDay: danRijecima(sad)}
	if out.Sections, err = c.stanja(ctx, dionice, u.samoUObrani()); err != nil {
		return nil, err
	}
	out.Total, out.InDefense, out.ByPhase = len(out.Sections), brojUObrani(out.Sections), poStadiju(out.Sections)
	return out, iz.povijest(ctx, u, sad, &out)
}

// samoUObrani javlja vrijedi li filtar samo dionica u obrani; kad je zadana
// dionica zanemaruje se da njezino stanje i povijest ne izostanu.
func (u upitObrane) samoUObrani() bool {
	return u.OnlyInDefense && strings.TrimSpace(u.Section) == ""
}

// stanja dionica, one u obrani prve; po izboru samo one u obrani
func (c *citacObrane) stanja(ctx context.Context, dionice []models.Section, samoUObrani bool) ([]StanjeDioniceJa, error) {
	out := []StanjeDioniceJa{}
	for _, s := range dionice {
		st, err := c.stanje(ctx, s)
		if err != nil {
			return nil, err
		}
		if st.InForce || !samoUObrani {
			out = append(out, st)
		}
	}
	slices.SortStableFunc(out, func(a, b StanjeDioniceJa) int { return cmp.Compare(boolBroj(b.InForce), boolBroj(a.InForce)) })
	return out, nil
}

func boolBroj(b bool) int {
	if b {
		return 1
	}
	return 0
}

func brojUObrani(s []StanjeDioniceJa) int {
	n := 0
	for _, x := range s {
		n += boolBroj(x.InForce)
	}
	return n
}

// poStadiju: dionice po proglašenom stadiju od najvišeg, na kraju one bez
// stadija; stadij bez dionica se ne navodi
func poStadiju(s []StanjeDioniceJa) []PoStadijuJa {
	out := []PoStadijuJa{}
	redom := []string{BezObrane}
	for _, f := range models.StupnjeviAkta {
		redom = append([]string{f.Label()}, redom...)
	}
	for _, faza := range redom {
		g := PoStadijuJa{Phase: faza, Sections: []string{}}
		for _, x := range s {
			if x.Phase == faza {
				g.Count++
				g.Sections = append(g.Sections, x.Code)
			}
		}
		if g.Count > 0 {
			out = append(out, g)
		}
	}
	return out
}

// dioniceObrane: zadana dionica ili dionice po sektoru i području
func (iz IzvoriRegistara) dioniceObrane(u upitObrane) ([]models.Section, error) {
	if strings.TrimSpace(u.Section) != "" {
		s, err := iz.nadjiDionicu(u.Section)
		if err != nil {
			return nil, err
		}
		return []models.Section{*s}, nil
	}
	return iz.Dionice.ListSections(strings.ToUpper(strings.TrimSpace(u.Sector)), u.Area, "")
}

// citacObrane čita stanja po sektoru jednom i pamti imena
type citacObrane struct {
	iz      IzvoriRegistara
	sad     time.Time
	akti    bool // korisnik vidi Dokumente, pa i akt o proglašenju
	sektori map[string]map[string]models.StanjeObrane
	imena   map[string]string
}

func (iz IzvoriRegistara) citacObrane(ctx context.Context, k Korisnik, sad time.Time) (*citacObrane, error) {
	akti, err := iz.vidiModul(ctx, k, models.ModuleJournals)
	if err != nil {
		return nil, err
	}
	return &citacObrane{iz: iz, sad: sad, akti: akti, sektori: map[string]map[string]models.StanjeObrane{}, imena: map[string]string{}}, nil
}

// stanje dionice: iz akata kad ih dionica ima, inače zatečena epizoda koja
// traje (kao kartica dionice)
func (c *citacObrane) stanje(ctx context.Context, s models.Section) (StanjeDioniceJa, error) {
	out := StanjeDioniceJa{Code: s.Code, SectorID: s.SectorID, AreaID: s.AreaID, Phase: BezObrane,
		Background: []StadijJa{}, Announced: []NajavaJa{}, Page: "/sections/" + s.Code}
	stanja, err := c.sektor(ctx, s.SectorID)
	if err != nil {
		return out, err
	}
	if st, ok := stanja[s.Code]; ok {
		return out, c.izAkata(ctx, &out, s, st)
	}
	return out, c.izEpizode(ctx, &out, s.Code)
}

// sektor su stanja dionica sektora iz akata, pročitana jednom po sektoru
func (c *citacObrane) sektor(ctx context.Context, sektor string) (map[string]models.StanjeObrane, error) {
	if st, ok := c.sektori[sektor]; ok {
		return st, nil
	}
	st, err := c.iz.Obrana.StanjaSektora(ctx, sektor, c.sad)
	c.sektori[sektor] = st
	return st, err
}

// izAkata upisuje stadij koji vrijedi, pozadinu, akt i najave
func (c *citacObrane) izAkata(ctx context.Context, out *StanjeDioniceJa, s models.Section, st models.StanjeObrane) error {
	out.FromActs = true
	_, najave, err := c.iz.Obrana.StanjeObrane(ctx, s.SectorID, s.Code, c.sad)
	if err != nil {
		return err
	}
	for _, a := range najave {
		out.Announced = append(out.Announced, NajavaJa{Title: a.Naslov(), Action: a.RadnjaLabel(), Phase: a.Stupanj.Label(),
			ValidFrom: a.Vrijedi.In(models.Zagreb), Number: a.Oznaka()})
	}
	if !st.Traje() {
		return nil
	}
	vrh := st.Vrh()
	od := vrh.Od.In(models.Zagreb)
	out.Phase, out.InForce, out.Since = vrh.Stupanj.Label(), true, &od
	for _, x := range st.Pozadina() {
		out.Background = append(out.Background, StadijJa{Phase: x.Stupanj.Label(), Since: x.Od.In(models.Zagreb)})
	}
	out.Act = c.akt(ctx, vrh.AktID)
	return nil
}

// akt o proglašenju, samo kad korisnik vidi Dokumente; akt koji se ne da
// pročitati ostaje bez opisa
func (c *citacObrane) akt(ctx context.Context, id string) *AktJa {
	if !c.akti || id == "" {
		return nil
	}
	a, err := c.iz.Obrana.Get(ctx, id)
	if err != nil || a == nil {
		log.Printf("pomoćnik: akt %s se ne čita: %v", id, err)
		return nil
	}
	out := &AktJa{ID: a.ID, Number: a.Oznaka(), Title: a.Naslov(), ValidFrom: a.Vrijedi.In(models.Zagreb),
		Signatory: a.Potpisnik, CertifiedBy: a.Ovjerio, Page: "/akti/" + a.ID}
	if a.OvjerenoAt != nil {
		t := a.OvjerenoAt.In(models.Zagreb)
		out.CertifiedAt = &t
	}
	return out
}

// izEpizode: dionica bez akata u obrani je kad na njoj traje zatečena
// epizoda
func (c *citacObrane) izEpizode(ctx context.Context, out *StanjeDioniceJa, dionica string) error {
	e, err := c.iz.Epizode.Open(ctx, dionica)
	if err != nil || e == nil || !e.Phase.InForce() {
		return err
	}
	od := e.StartedAt.In(models.Zagreb)
	out.Phase, out.InForce, out.Since, out.DeclaredBy = e.Phase.Label(), true, &od, c.ime(e.DeclaredBy)
	return nil
}

// ime djelatnika po identifikatoru, s pamćenjem; nepoznat je prazan
func (c *citacObrane) ime(id string) string {
	if ime, ok := c.imena[id]; ok {
		return ime
	}
	ime := ""
	if uid, err := uuid.Parse(id); err == nil && c.iz.Imenik != nil {
		if u, err := c.iz.Imenik.GetUserByID(uid); err == nil && u != nil {
			ime = u.FullName
		}
	}
	c.imena[id] = ime
	return ime
}

// povijest: za jednu dionicu razdoblja obrane koja se preklapaju s
// razdobljem upita
func (iz IzvoriRegistara) povijest(ctx context.Context, u upitObrane, sad time.Time, out *OdgovorObrane) error {
	if strings.TrimSpace(u.Section) == "" || len(out.Sections) == 0 {
		return nil
	}
	od, do, err := razdobljePovijesti(u, sad)
	if err != nil {
		return err
	}
	epizode, err := iz.Epizode.List(ctx, out.Sections[0].Code)
	if err != nil {
		return err
	}
	c := &citacObrane{iz: iz, imena: map[string]string{}}
	povijest := []EpizodaJa{}
	for _, e := range epizode {
		if preklapa(e, od, do, sad) {
			povijest = append(povijest, c.epizodaJa(e))
		}
	}
	out.Sections[0].History = povijest
	return nil
}

// razdobljePovijesti: od–do u našem vremenu, zadano zadnjih godinu dana
func razdobljePovijesti(u upitObrane, sad time.Time) (time.Time, time.Time, error) {
	do, err := trenutakIli(u.To, true, sad)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	od, err := trenutakIli(u.From, false, do.Add(-zadanaPovijestObrane))
	return od, do, err
}

// preklapa: epizoda je trajala u razdoblju; otvorena traje do sada
func preklapa(e models.DefenseEpisode, od, do, sad time.Time) bool {
	kraj := sad
	if e.EndedAt != nil {
		kraj = *e.EndedAt
	}
	return !e.StartedAt.After(do) && !kraj.Before(od)
}

func (c *citacObrane) epizodaJa(e models.DefenseEpisode) EpizodaJa {
	out := EpizodaJa{StartedAt: e.StartedAt.In(models.Zagreb), Ongoing: e.IsOpen(), Phase: e.Phase.Label(),
		Station: e.StationName, Basis: e.BasisLabel(), DeclaredBy: c.ime(e.DeclaredBy), EndedBy: c.ime(e.EndedBy),
		PeakCm: e.PeakCm, Note: e.Note}
	out.EndedAt = uZagrebu(e.EndedAt)
	out.ThresholdAt = uZagrebu(e.ThresholdAt)
	return out
}

// uZagrebu je trenutak u našem vremenu; prazan ostaje prazan
func uZagrebu(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	z := t.In(models.Zagreb)
	return &z
}
