package pomocnik

import (
	"context"
	"encoding/json"
	"log"
	"math"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
)

// LetvaJa je odgovor alata get_station
type LetvaJa struct {
	ID                  string       `json:"id"`
	Code                string       `json:"code,omitempty"`
	Name                string       `json:"name"`
	Water               string       `json:"water,omitempty"`
	WaterArea           string       `json:"water_area,omitempty"`
	Stationing          string       `json:"stationing,omitempty"`
	Country             string       `json:"country,omitempty"`
	LevelIsElevation    bool         `json:"level_is_elevation,omitempty"`
	Now                 *SadaLetveJa `json:"now,omitempty"`
	Highest             *VodostajJa  `json:"highest,omitempty"`
	Lowest              *VodostajJa  `json:"lowest,omitempty"`
	HighestFlow         *ProtokNizJa `json:"highest_flow,omitempty"`
	LowestFlow          *ProtokNizJa `json:"lowest_flow,omitempty"`
	ExtremesNote        string       `json:"extremes_note,omitempty"`
	ZeroDatums          []KotaNuleJa `json:"zero_datums"`
	Thresholds          []PragJa     `json:"thresholds"`
	Record              *PragJa      `json:"record,omitempty"`
	Sections            []string     `json:"sections"`
	FollowedBy          PracenjeJa   `json:"followed_by"`
	AutomaticSource     string       `json:"automatic_source,omitempty"`
	PublicURL           string       `json:"public_url,omitempty"`
	MeterFault          KvarJa       `json:"meter_fault"`
	TelemetryCorrection *IspravakJa  `json:"telemetry_correction,omitempty"`
	DeviceCalibration   *UmjerenjeJa `json:"device_calibration,omitempty"`
	Registry            *RegistarJa  `json:"registry,omitempty"`
	Page                string       `json:"page"`
}

// SadaLetveJa je zadnji vodostaj letve s protokom. FlowHow kaže je li
// protok izmjeren ili procijenjen iz krivulje (i je li izvan njezina
// raspona); krivulja sama nije u odgovoru.
type SadaLetveJa struct {
	LevelCm int       `json:"level_cm"`
	At      time.Time `json:"at"`
	Source  string    `json:"source"`
	FlowM3s *float64  `json:"flow_m3s,omitempty"`
	FlowHow string    `json:"flow_how,omitempty"`
}

// VodostajJa je najviši ili najniži vodostaj izmjeren na letvi, s protokom
// izmjerenim istog dana kad ga niz ima
type VodostajJa struct {
	LevelCm int      `json:"level_cm"`
	Date    string   `json:"date"`
	Source  string   `json:"source,omitempty"`
	From    string   `json:"from"`
	FlowM3s *float64 `json:"flow_m3s_that_day,omitempty"`
}

// ProtokNizJa je najveći ili najmanji protok izmjeren na letvi
type ProtokNizJa struct {
	FlowM3s float64 `json:"flow_m3s"`
	Date    string  `json:"date"`
	Source  string  `json:"source,omitempty"`
}

// Kako je dobiven sadašnji protok (SadaLetveJa.FlowHow)
const (
	ProtokIzmjeren       = "izmjeren"
	ProtokIzKrivulje     = "procjena iz krivulje"
	ProtokIzvanKrivulje  = "procjena izvan raspona krivulje"
	napomenaBezArhive    = "Letva nema niz u arhivi: najviši i najniži su iz evidencije očitanja, koja ide od "
	napomenaBezKrajnosti = "Najviši i najniži vodostaj na ovom računalu nisu poznati."
)

// KotaNuleJa je kota nule letve u jednom visinskom sustavu, u metrima
type KotaNuleJa struct {
	System string  `json:"system"`
	M      float64 `json:"m"`
	Note   string  `json:"note,omitempty"`
}

// PragJa je prag stadija obrane na letvi; Cm je prazan kad je prag upisan
// samo kao tekst iz dokumentacije (Raw)
type PragJa struct {
	Phase string `json:"phase"`
	Cm    *int   `json:"cm,omitempty"`
	Raw   string `json:"raw,omitempty"`
}

// PracenjeJa su sektori i branjena područja koji letvu prate, preko
// dionica i upisano
type PracenjeJa struct {
	Sectors []SektorJa   `json:"sectors"`
	Areas   []PodrucjeJa `json:"areas"`
}

// KvarJa je kvar mjernog uređaja koji traje, kako ga vidi stranica letve
type KvarJa struct {
	Checked        bool       `json:"checked"`
	WhyNotChecked  string     `json:"why_not_checked,omitempty"`
	Active         bool       `json:"active"`
	Text           string     `json:"text,omitempty"`
	Since          *time.Time `json:"since,omitempty"`
	Last           *time.Time `json:"last,omitempty"`
	ProbablyBottom bool       `json:"probably_meter_bottom,omitempty"`
	ForecastSkips  bool       `json:"forecast_skips_fault,omitempty"`
}

// IspravakJa je ispravak telemetrije po ručnom očitanju
type IspravakJa struct {
	OffsetCm             int        `json:"offset_cm"`
	LastManualAt         *time.Time `json:"last_manual_at,omitempty"`
	LastManualCm         *int       `json:"last_manual_cm,omitempty"`
	DeviceCm             *int       `json:"device_cm,omitempty"`
	NeedsFieldCheck      bool       `json:"needs_field_check"`
	AwaitingConfirmation bool       `json:"awaiting_confirmation"`
}

// UmjerenjeJa opisuje uređaj koji krivo mjeri promjenu:
// uređaj = intercept + slope · letva, u centimetrima
type UmjerenjeJa struct {
	InterceptCm float64 `json:"intercept_cm"`
	Slope       float64 `json:"slope"`
}

// RegistarJa su napomene iz registra letve (stranica letve u Registrima)
type RegistarJa struct {
	Notes       string `json:"notes,omitempty"`
	GaugeDesc   string `json:"gauge_description,omitempty"`
	NeedsReview bool   `json:"needs_review,omitempty"`
	ReviewNote  string `json:"review_note,omitempty"`
}

// upitLetve je ulaz alata get_station i get_readings
type upitLetve struct {
	Station string `json:"station"`
}

// getStation: jedna letva sa svime što o njoj kažu stranice Očitanja
func (iz IzvoriOcitanja) getStation(ctx context.Context, k Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitLetve
	if err := procitajUlaz("get_station", ulaz, &u); err != nil {
		return nil, err
	}
	st, err := iz.nadjiLetvu(ctx, u.Station)
	if err != nil {
		return nil, err
	}
	pracenje, err := iz.pracenjeLetve(ctx, *st)
	if err != nil {
		return nil, err
	}
	out := osnovaLetve(*st)
	out.FollowedBy = pracenje
	out.MeterFault = iz.kvarLetve(ctx, st.Code)
	out.TelemetryCorrection = ispravakJa(iz.Ocitanja.StanjeIspravka(ctx, st.ID.String(), iz.Sat()))
	if out.Registry, err = iz.registarLetve(ctx, k, *st); err != nil {
		return nil, err
	}
	if err := iz.sadaIKrajnosti(ctx, *st, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// sadaIKrajnosti dodaje zadnji vodostaj s protokom i krajnosti letve, kao
// pločice stranice letve
func (iz IzvoriOcitanja) sadaIKrajnosti(ctx context.Context, st models.Station, out *LetvaJa) error {
	rd, err := iz.zadnjiVodostaj(ctx, st)
	if err != nil {
		return err
	}
	if rd != nil {
		out.Now = &SadaLetveJa{LevelCm: *rd.LevelCm, At: rd.LocalTime(), Source: vrstaIzvora(*rd)}
		if iz.Krajnosti != nil {
			out.Now.FlowM3s, out.Now.FlowHow = protokJa(iz.Krajnosti.Protok(ctx, st, *rd))
		}
	}
	if iz.Krajnosti == nil {
		out.ExtremesNote = napomenaBezKrajnosti
		return nil
	}
	k := iz.Krajnosti.Krajnosti(ctx, st)
	out.Highest, out.Lowest = vodostajJa(k.Najvisi), vodostajJa(k.Najnizi)
	out.HighestFlow, out.LowestFlow = protokNizaJa(k.NajveciQ), protokNizaJa(k.NajmanjiQ)
	switch {
	case k.EvidencijaOd != "":
		out.ExtremesNote = napomenaBezArhive + k.EvidencijaOd + "."
	case out.Highest == nil && out.Lowest == nil:
		out.ExtremesNote = napomenaBezKrajnosti
	}
	return nil
}

// zadnjiVodostaj je najnovije očitanje letve s vodostajem (kao historijat
// letve); nil kad ga nema
func (iz IzvoriOcitanja) zadnjiVodostaj(ctx context.Context, st models.Station) (*models.Reading, error) {
	ocitanja, err := iz.Ocitanja.List(ctx, repository.ReadingFilter{StationID: st.ID.String(), Limit: 20})
	if err != nil {
		return nil, err
	}
	for i := range ocitanja {
		if ocitanja[i].LevelCm != nil {
			return &ocitanja[i], nil
		}
	}
	return nil, nil
}

// protokJa je protok uz očitanje i kako je dobiven
func protokJa(p *ProtokOcitanja) (*float64, string) {
	if p == nil {
		return nil, ""
	}
	q := zaokruziProtok(p.M3s)
	switch {
	case p.Izmjeren:
		return &q, ProtokIzmjeren
	case p.Izvan:
		return &q, ProtokIzvanKrivulje
	}
	return &q, ProtokIzKrivulje
}

func vodostajJa(k *KrajnostVodostaja) *VodostajJa {
	if k == nil {
		return nil
	}
	out := &VodostajJa{LevelCm: k.Cm, Date: k.Dan, Source: k.Izvor, From: k.Odakle}
	if k.Q != nil {
		q := zaokruziProtok(*k.Q)
		out.FlowM3s = &q
	}
	return out
}

func protokNizaJa(k *KrajnostProtoka) *ProtokNizJa {
	if k == nil {
		return nil
	}
	return &ProtokNizJa{FlowM3s: zaokruziProtok(k.M3s), Date: k.Dan, Source: k.Izvor}
}

// zaokruziProtok: veliki protoki na cijeli m³/s, mali na desetinku i
// stotinku, da potok ne padne na nulu
func zaokruziProtok(q float64) float64 {
	switch a := math.Abs(q); {
	case a >= 100:
		return math.Round(q)
	case a >= 10:
		return math.Round(q*10) / 10
	}
	return math.Round(q*100) / 100
}

// osnovaLetve je ono što stoji u zapisu letve: kote, pragovi, izvor
func osnovaLetve(st models.Station) LetvaJa {
	out := LetvaJa{ID: st.ID.String(), Code: st.Code, Name: st.Name, Water: st.Watercourse, WaterArea: st.WaterArea,
		Stationing: st.Stationing, Country: st.Zemlja(), LevelIsElevation: st.KotaNM, ZeroDatums: koteNule(st),
		Thresholds: pragoviLetve(st), Sections: append([]string{}, st.SectionCodes...),
		AutomaticSource: automatskiIzvor(st), PublicURL: javnaAdresa(st), DeviceCalibration: umjerenje(st),
		Page: "/readings/station/" + st.ID.String()}
	if st.Record.Cm != nil || st.Record.Raw != "" {
		out.Record = &PragJa{Phase: "najviši zabilježeni vodostaj", Cm: st.Record.Cm, Raw: st.Record.Raw}
	}
	return out
}

// koteNule: nova kota (HVRS71), stara (Trst) i izvorna baltička, koje su
// upisane
func koteNule(st models.Station) []KotaNuleJa {
	out := []KotaNuleJa{}
	dodaj := func(m *float64, sustav, zadano, napomena string) {
		if m != nil {
			out = append(out, KotaNuleJa{System: zadaniTekst(sustav, zadano), M: *m, Note: napomena})
		}
	}
	dodaj(st.ZeroDatumNew, st.ZeroDatumNewSystem, models.ZeroDatumSystemNew, "novi visinski sustav")
	dodaj(st.ZeroDatum, st.ZeroDatumSystem, models.ZeroDatumSystemOld, "stari visinski sustav")
	dodaj(st.ZeroDatumBaltic, st.ZeroDatumBalticSystem, "baltički", "izvorna kota, ne preračunava se u druge sustave")
	return out
}

func zadaniTekst(s, zadano string) string {
	if s == "" {
		return zadano
	}
	return s
}

// pragoviLetve su četiri stadija obrane redom, s nazivom kao na stranici
func pragoviLetve(st models.Station) []PragJa {
	out := []PragJa{}
	for _, p := range []struct {
		faza models.DefensePhase
		prag models.Threshold
	}{{models.PhasePrep, st.Prep}, {models.PhaseRegular, st.Regular}, {models.PhaseEmergency, st.Emergency}, {models.PhaseState, st.State}} {
		out = append(out, PragJa{Phase: p.faza.Label(), Cm: p.prag.Cm, Raw: p.prag.Raw})
	}
	return out
}

// umjerenje uređaja letve, kad su upisana oba broja
func umjerenje(st models.Station) *UmjerenjeJa {
	if st.UmjerenjeOdsjecak == nil || st.UmjerenjeNagib == nil {
		return nil
	}
	return &UmjerenjeJa{InterceptCm: *st.UmjerenjeOdsjecak, Slope: *st.UmjerenjeNagib}
}

// pracenjeLetve su sektori i područja letve preko dionica (kao filtar
// stranice Očitanja, StationScopes) i upisanog praćenja, s nazivima iz
// registra
func (iz IzvoriOcitanja) pracenjeLetve(ctx context.Context, st models.Station) (PracenjeJa, error) {
	sektori, podrucja, err := iz.Letve.StationScopes(ctx)
	if err != nil {
		return PracenjeJa{}, err
	}
	id := st.ID.String()
	l := letvaUzSazetak{st: st, g: models.GaugeSummary{SectorIDs: sektori[id], AreaIDs: podrucja[id]}}
	return iz.naziviMjesta(ctx, sektoriLetve(l), podrucjaLetve(l))
}

// naziviMjesta dodaje sektorima i područjima nazive iz registra
func (iz IzvoriOcitanja) naziviMjesta(ctx context.Context, sektori []string, podrucja []int) (PracenjeJa, error) {
	svi, err := iz.Ustroj.ListSectors(ctx)
	if err != nil {
		return PracenjeJa{}, err
	}
	sva, err := iz.Ustroj.ListAreas(ctx, "")
	if err != nil {
		return PracenjeJa{}, err
	}
	imena, poID := map[string]string{}, map[int]models.Area{}
	for _, s := range svi {
		imena[s.ID] = s.Name
	}
	for _, a := range sva {
		poID[a.ID] = a
	}
	out := PracenjeJa{Sectors: []SektorJa{}, Areas: []PodrucjeJa{}}
	for _, s := range sektori {
		out.Sectors = append(out.Sectors, SektorJa{ID: s, Name: imena[s]})
	}
	for _, id := range podrucja {
		out.Areas = append(out.Areas, PodrucjeJa{ID: id, SectorID: poID[id].SectorID, Name: poID[id].Name})
	}
	return out, nil
}

// kvarLetve je kvar mjernog uređaja koji traje, kao okvir na stranici
// letve; izuzeta letva (akumulacija, elektrana) i čvor bez provjere nemaju
// provjeru
func (iz IzvoriOcitanja) kvarLetve(ctx context.Context, sifra string) KvarJa {
	switch {
	case iz.Kvarovi == nil:
		return KvarJa{WhyNotChecked: "ovo računalo ne provjerava kvar mjernog uređaja"}
	case sifra == "":
		return KvarJa{WhyNotChecked: "letva nema šifru"}
	case iz.Kvarovi.Izuzeta(ctx, sifra):
		return KvarJa{WhyNotChecked: "letva je izuzeta iz provjere kvara"}
	}
	k, err := iz.Kvarovi.Stanje(ctx, sifra)
	if err != nil {
		log.Printf("pomoćnik: kvar mjerila %s se ne da provjeriti: %v", sifra, err)
		return KvarJa{WhyNotChecked: "provjera kvara trenutno ne radi"}
	}
	if k == nil {
		return KvarJa{Checked: true}
	}
	return iz.kvarJa(ctx, *k)
}

// kvarJa je kvar koji traje, s rečenicom kao na stranici letve
func (iz IzvoriOcitanja) kvarJa(ctx context.Context, k plato.Kvar) KvarJa {
	od, do := k.Od.In(models.Zagreb), k.Do.In(models.Zagreb)
	return KvarJa{Checked: true, Active: true, Since: &od, Last: &do, ProbablyBottom: k.NaDnu, ForecastSkips: k.BezPrognoze(),
		Text: plato.Recenica(k, func(s string) string { return iz.Kvarovi.Ime(ctx, s) })}
}

// ispravakJa je ispravak telemetrije letve, kad ga ima ili kad postoji
// ručno očitanje uz koje se uređaj uspoređuje
func ispravakJa(s models.StanjeIspravka) *IspravakJa {
	if s.PomakCm == 0 && !s.ImaRucno {
		return nil
	}
	out := &IspravakJa{OffsetCm: s.PomakCm, NeedsFieldCheck: s.TrebaTeren(), AwaitingConfirmation: s.CekaPotvrdu()}
	if s.ImaRucno {
		kad := s.RucnoKad.In(models.Zagreb)
		out.LastManualAt, out.LastManualCm, out.DeviceCm = &kad, &s.RucnoCm, &s.SirovoCm
	}
	return out
}

// registarLetve su napomene iz registra, samo kad korisnik vidi Registre
// (stranica letve u Registrima)
func (iz IzvoriOcitanja) registarLetve(ctx context.Context, k Korisnik, st models.Station) (*RegistarJa, error) {
	v, err := iz.Moduli.Visibility(ctx, k.User, k.Perms)
	if err != nil || !v[models.ModuleRegisters] {
		return nil, err
	}
	return &RegistarJa{Notes: st.Notes, GaugeDesc: st.OpisVodokaza, NeedsReview: st.NeedsReview, ReviewNote: st.ReviewNote}, nil
}
