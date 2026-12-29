package pomocnik

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// LetvaJa je odgovor alata get_station
type LetvaJa struct {
	ID               string         `json:"id"`
	Code             string         `json:"code,omitempty"`
	Name             string         `json:"name"`
	Water            string         `json:"water,omitempty"`
	WaterArea        string         `json:"water_area,omitempty"`
	Stationing       string         `json:"stationing,omitempty"`
	Country          string         `json:"country,omitempty"`
	LevelIsElevation bool           `json:"level_is_elevation,omitempty"`
	Latest           *SadaLetveJa   `json:"latest,omitempty"`
	LatestNote       string         `json:"latest_note,omitempty"` // zašto zadnjeg protoka nema
	VsThresholds     *PragoviSadaJa `json:"vs_thresholds,omitempty"`
	Highest          *VodostajJa    `json:"highest,omitempty"`
	Lowest           *VodostajJa    `json:"lowest,omitempty"`
	HighestFlow      *ProtokNizJa   `json:"highest_flow,omitempty"`
	LowestFlow       *ProtokNizJa   `json:"lowest_flow,omitempty"`
	// Preračunato sa susjedne letve ili iz krivulje, nije izmjereno ovdje;
	// samo kad niz ima preračunati dio
	HighestReconstructed     *PreracunVodostajaJa `json:"highest_reconstructed,omitempty"`
	LowestReconstructed      *PreracunVodostajaJa `json:"lowest_reconstructed,omitempty"`
	HighestFlowReconstructed *PreracunProtokaJa   `json:"highest_flow_reconstructed,omitempty"`
	LowestFlowReconstructed  *PreracunProtokaJa   `json:"lowest_flow_reconstructed,omitempty"`
	ExtremesNote             string               `json:"extremes_note,omitempty"`
	// MeanFlow je višegodišnji srednji protok za mjesec iz upita, iz
	// vlastitih mjerenja u arhivi; MeanFlowNote javlja grešku čitanja
	MeanFlow            *SrednjiProtokJa `json:"mean_flow,omitempty"`
	MeanFlowNote        string           `json:"mean_flow_note,omitempty"`
	ZeroDatums          []KotaNuleJa     `json:"zero_datums"`
	Thresholds          []PragJa         `json:"thresholds"`
	Record              *PragJa          `json:"record,omitempty"`
	Sections            []string         `json:"sections"`
	FollowedBy          PracenjeJa       `json:"followed_by"`
	AutomaticSource     string           `json:"automatic_source,omitempty"`
	PublicURL           string           `json:"public_url,omitempty"`
	MeterFault          KvarJa           `json:"meter_fault"`
	TelemetryCorrection *IspravakJa      `json:"telemetry_correction,omitempty"`
	DeviceCalibration   *UmjerenjeJa     `json:"device_calibration,omitempty"`
	Registry            *RegistarJa      `json:"registry,omitempty"`
	Page                string           `json:"page"`
}

// SadaLetveJa je zadnje očitanje letve: vodostaj s protokom ili samo protok
// kad letva ne javlja vodostaj (latest: ime ne tvrdi da je sada, jer zadnje
// očitanje zna biti od jučer). FlowHow kaže je li protok izmjeren, iz krivulje
// (naše ili izvora, i je li izvan njezina raspona) ili procijenjen; krivulja
// sama nije u odgovoru.
//
// AgeHours i Stale su starost zadnjeg očitanja i kasni li, kao u
// get_latest_readings: na ispitu je model očitanje od jučer davao kao
// sadašnje.
type SadaLetveJa struct {
	LevelCm    *int      `json:"level_cm,omitempty"`
	ElevationM *float64  `json:"elevation_m,omitempty"` // kota vode, na letvi bez kote nule
	At         time.Time `json:"at"`
	AgeHours   float64   `json:"age_hours"`
	Stale      bool      `json:"stale"`
	TimeNote   string    `json:"time_note,omitempty"`
	Source     string    `json:"source"`
	FlowM3s    *float64  `json:"flow_m3s,omitempty"`
	FlowHow    string    `json:"flow_how,omitempty"`
	TijekJa
	// protok je nezaokružen protok, za usporedbu sa srednjim protokom
	protok *float64
}

// VodostajJa je najviši ili najniži vodostaj izmjeren na letvi, s protokom
// izmjerenim istog dana kad ga niz ima. Period je razdoblje podataka iz
// kojeg je krajnost, da je model ne nazove najvišom ili najnižom ikad.
type VodostajJa struct {
	LevelCm int      `json:"level_cm"`
	Date    string   `json:"date"`
	Period  string   `json:"period,omitempty"`
	Source  string   `json:"source,omitempty"`
	From    string   `json:"from"`
	FlowM3s *float64 `json:"flow_m3s_that_day,omitempty"`
}

// ProtokNizJa je najveći ili najmanji protok izmjeren na letvi, s
// razdobljem niza protoka
type ProtokNizJa struct {
	FlowM3s float64 `json:"flow_m3s"`
	Date    string  `json:"date"`
	Period  string  `json:"period,omitempty"`
	Source  string  `json:"source,omitempty"`
}

// PreracunJa je zajedničko krajnostima preračunatog dijela niza: dan,
// letva s koje je preračunato (prazno uz krivulju protoka), razdoblje
// preračuna i napomena da vrijednost nije izmjerena na ovoj letvi
type PreracunJa struct {
	Date        string `json:"date"`
	FromStation string `json:"from_station,omitempty"`
	Period      string `json:"period,omitempty"`
	Note        string `json:"note"`
}

// PreracunVodostajaJa je najviši ili najniži vodostaj u preračunatom
// dijelu niza
type PreracunVodostajaJa struct {
	LevelCm int `json:"level_cm"`
	PreracunJa
}

// PreracunProtokaJa je najveći ili najmanji protok u preračunatom dijelu
// niza
type PreracunProtokaJa struct {
	FlowM3s float64 `json:"flow_m3s"`
	PreracunJa
}

// Napomene uz preračunate krajnosti
const (
	napomenaSaSusjedne   = "preračunato sa susjedne letve, nije izmjereno ovdje"
	napomenaIzKrivulje   = "preračunato iz krivulje protoka, nije izmjereno ovdje"
	napomenaIzvanOdnosa  = ", izvan mjerenog odnosa dviju letvi"
	napomenaIzvanKrivulj = ", izvan raspona krivulje"
)

// Kako je dobiven sadašnji protok (SadaLetveJa.FlowHow)
const (
	ProtokIzmjeren       = "izmjeren"
	ProtokIzKrivulje     = "procjena iz krivulje"
	ProtokIzvanKrivulje  = "procjena izvan raspona krivulje"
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
	// ForecastUsesFrom: kvar je počeo pod zatvorenom oznakom operatera, a
	// prognoza ga uzima tek od tog sata (sate pod oznakom ne uzima)
	ForecastUsesFrom *time.Time `json:"forecast_uses_from,omitempty"`
	// odskocio i cm su vrsta kvara i vrijednost na kojoj stoji, a oznacen
	// kaže da je kvar ručno označio operater, za sažeto stanje uređaja
	// (get_device_status)
	odskocio bool
	cm       float64
	oznacen  bool
}

// IspravakJa je ispravak telemetrije po ručnom očitanju
type IspravakJa struct {
	OffsetCm             int        `json:"offset_cm"`
	LastManualAt         *time.Time `json:"last_manual_at,omitempty"`
	LastManualCm         *int       `json:"last_manual_cm,omitempty"`
	DeviceCm             *int       `json:"device_cm,omitempty"`
	NeedsFieldCheck      bool       `json:"needs_field_check"`
	AwaitingConfirmation bool       `json:"awaiting_confirmation"`
	// AwaitingManualAfterOutage: ispravak od prije ispada mjernog uređaja
	// čeka prvo ručno očitanje poslije ispada, koje odmah postavlja novi;
	// AwaitingManualText je ista rečenica kao na stranici letve.
	AwaitingManualAfterOutage bool   `json:"awaiting_manual_after_outage"`
	AwaitingManualText        string `json:"awaiting_manual_text,omitempty"`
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

// upitStanice je ulaz alata get_station: letva i, po izboru, mjesec
// srednjeg protoka
type upitStanice struct {
	upitLetve
	Month int `json:"month"`
}

// getStation: jedna letva sa svime što o njoj kažu stranice Očitanja
func (iz IzvoriOcitanja) getStation(ctx context.Context, k Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitStanice
	if err := procitajUlaz("get_station", ulaz, &u); err != nil {
		return nil, err
	}
	mjesec, ovaj, err := mjesecUpita(u.Month, iz.Sat())
	if err != nil {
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
	out.MeanFlow, out.MeanFlowNote = iz.srednjiProtok(ctx, *st, mjesec, ovaj, out.Latest)
	return out, nil
}

// srednjiProtok je višegodišnji srednji protok letve za mjesec, kad ga
// izvor krajnosti zna; pri grešci arhive zapisuje uzrok u dnevnik i vraća
// kratku napomenu umjesto da prešuti grešku.
func (iz IzvoriOcitanja) srednjiProtok(ctx context.Context, st models.Station, mjesec int, ovaj bool, sada *SadaLetveJa) (*SrednjiProtokJa, string) {
	izvor, ima := iz.Krajnosti.(SrednjiProtokLetve)
	if !ima {
		return nil, ""
	}
	s, err := izvor.SrednjiProtok(ctx, st)
	if err != nil {
		log.Printf("pomoćnik: srednji protok letve %s se ne da pročitati: %v", st.Code, err)
		return nil, "Višegodišnji srednji protok se sad ne da pročitati iz arhive."
	}
	var q *float64
	if sada != nil {
		q = sada.protok // postotak iz nezaokruženog; ispis zaokružuje rečenica
	}
	return srednjiProtokJa(s, mjesec, q, ovaj), ""
}

// sadaLetve je sadašnji vodostaj (sadaUzKvar.rd): starost, tijek i protok uz
// njega; nil kad vodostaja nema. Pod ručnom oznakom kvara tijeka i protoka
// nema, kao ni na zaslonu: sadašnji su samo od uređaja u kvaru.
func (iz IzvoriOcitanja) sadaLetve(ctx context.Context, st models.Station, sada sadaUzKvar) (*SadaLetveJa, error) {
	if sada.rd == nil {
		return nil, nil
	}
	rd := *sada.rd
	sati, kasni, upitno := starostOcitanja(rd.MeasuredAt, iz.Sat())
	out := &SadaLetveJa{LevelCm: new(*rd.LevelCm), ElevationM: rd.KotaVode(), At: rd.LocalTime(), AgeHours: sati, Stale: kasni, TimeNote: upitno,
		Source: vrstaIzvora(rd)}
	if sada.oznacen {
		return out, nil
	}
	var err error
	if out.TijekJa, err = iz.tijekDo(ctx, st, rd, sada.kvar); err != nil {
		return nil, err
	}
	if iz.Krajnosti != nil {
		p := iz.Krajnosti.Protok(ctx, st, rd)
		out.FlowM3s, out.FlowHow = protokJa(p)
		if p != nil {
			out.protok = &p.M3s
		}
	}
	return out, nil
}

// sadaIKrajnosti dodaje zadnji vodostaj s protokom (ili zadnji protok kad
// vodostaja nema) i krajnosti letve, kao pločice stranice letve
func (iz IzvoriOcitanja) sadaIKrajnosti(ctx context.Context, st models.Station, out *LetvaJa) error {
	rd, err := iz.Ocitanja.ZadnjeZaStadij(ctx, models.Reading{StationID: st.ID.String()})
	if err != nil {
		return err
	}
	sada := iz.stanjeSada(ctx, st, rd)
	out.VsThresholds = sada.pragovi
	if rd == nil {
		out.Latest, out.LatestNote = iz.sadaSamoProtok(ctx, st)
	} else if out.Latest, err = iz.sadaLetve(ctx, st, sada); err != nil {
		return err
	}
	zadnjiDan := zadnjiDanOcitanja(rd, out.Latest)
	if iz.Krajnosti == nil {
		out.ExtremesNote = napomenaBezKrajnosti
		return nil
	}
	k := iz.Krajnosti.Krajnosti(ctx, st)
	razdoblje := razdobljeVodostaja(k, zadnjiDan)
	out.Highest, out.Lowest = vodostajJa(k.Najvisi, razdoblje), vodostajJa(k.Najnizi, razdoblje)
	razdobljeQ := razdobljeTeksta("u nizu", k.ProtokOd, k.ProtokDo)
	out.HighestFlow, out.LowestFlow = protokNizaJa(k.NajveciQ, razdobljeQ), protokNizaJa(k.NajmanjiQ, razdobljeQ)
	iz.preracunatoJa(ctx, k, out)
	switch {
	case k.Izostavljeno != "":
		out.ExtremesNote = k.Izostavljeno
	case out.Highest == nil && out.Lowest == nil:
		out.ExtremesNote = napomenaBezKrajnosti
	}
	return nil
}

// napomenaNeprocitanogProtoka je latest_note kad se očitanja letve bez
// vodostaja ne daju pročitati.
const napomenaNeprocitanogProtoka = "Zadnji protok ove letve sad se ne da pročitati."

// sadaSamoProtok slaže zadnji protok letve koja ne javlja vodostaj, istim
// nazivima polja kao alat za zadnja očitanja. Greška čitanja ide u dnevnik
// programa, a u odgovor napomena: ostali podaci letve zbog nje ne nestaju.
func (iz IzvoriOcitanja) sadaSamoProtok(ctx context.Context, st models.Station) (*SadaLetveJa, string) {
	rd, err := iz.zadnjiProtok(ctx, st)
	if err != nil {
		log.Printf("pomoćnik: zadnji protok letve %s se ne da pročitati: %v", st.Code, err)
		return nil, napomenaNeprocitanogProtoka
	}
	if rd == nil {
		return nil, ""
	}
	sati, kasni, upitno := starostOcitanja(rd.MeasuredAt, iz.Sat())
	q := models.ZaokruziProtok(*rd.FlowM3s)
	return &SadaLetveJa{
		At:       rd.LocalTime(),
		AgeHours: sati,
		Stale:    kasni,
		TimeNote: upitno,
		Source:   vrstaIzvora(*rd),
		FlowM3s:  &q,
		FlowHow:  opisProtokaOcitanja(*rd),
		protok:   rd.FlowM3s,
	}, ""
}

// ocitanjaZaProtok je koliko se zadnjih očitanja letve pregleda za zadnji
// protok: uz očitanje svaki sat to je oko tri tjedna. Bez granice bi se za
// jedan broj čitala cijela povijest letve.
const ocitanjaZaProtok = 500

// zadnjiProtok nalazi najnovije očitanje letve s upisanim protokom, bez
// vrijednosti uređaja pod ručnom oznakom kvara.
func (iz IzvoriOcitanja) zadnjiProtok(ctx context.Context, st models.Station) (*models.Reading, error) {
	sva, err := iz.Ocitanja.List(ctx, repository.ReadingFilter{StationID: st.ID.String(), Limit: ocitanjaZaProtok})
	if len(sva) == 0 {
		return nil, err
	}
	k, _ := iz.kvarLetveZa(ctx, &st, sva[len(sva)-1].MeasuredAt)
	for _, rd := range bezOznacenih(sva, k) {
		if rd.FlowM3s != nil {
			return &rd, nil // i kad se arhiva ne da pročitati: u njoj su starija
		}
	}
	return nil, err
}

// opisProtokaOcitanja opisuje kako je dobiven protok upisan uz očitanje;
// procijenjen ili nepouzdan ne zove izmjerenim ni bez upisane metode. Uz
// vodostaj se bilješka o procjeni odnosi na njega, pa o protoku ne govori.
func opisProtokaOcitanja(rd models.Reading) string {
	if rd.FlowMethod == "" {
		switch {
		case rd.LevelCm == nil && rd.VrstaBiljeske == models.BiljeskaProcjena:
			return models.OpisProtoka(models.FlowMethodProcjena, rd.FlowNote)
		case !rd.IsMeasured():
			return models.QualityLabel(rd.Quality)
		}
	}
	return models.OpisProtoka(rd.FlowMethod, rd.FlowNote)
}

// zadnjiDanOcitanja je dan zadnjeg očitanja (YYYY-MM-DD) za razdoblje krajnosti.
func zadnjiDanOcitanja(rd *models.Reading, latest *SadaLetveJa) string {
	if rd != nil {
		return rd.LocalTime().Format(time.DateOnly)
	}
	if latest != nil {
		return latest.At.Format(time.DateOnly)
	}
	return ""
}

// preracunatoJa dodaje krajnosti preračunatog dijela niza, kad ga ima
func (iz IzvoriOcitanja) preracunatoJa(ctx context.Context, k KrajnostiLetve, out *LetvaJa) {
	if p := k.PreracunVodostaja; p != nil {
		razdoblje := razdobljeTeksta("preračunato", p.Od, p.Do)
		out.HighestReconstructed = iz.preracunVodostajaJa(ctx, p.Najvisi, razdoblje)
		out.LowestReconstructed = iz.preracunVodostajaJa(ctx, p.Najnizi, razdoblje)
	}
	if p := k.PreracunProtoka; p != nil {
		razdoblje := razdobljeTeksta("preračunato", p.Od, p.Do)
		out.HighestFlowReconstructed = iz.preracunProtokaJa(ctx, p.Najvisi, razdoblje)
		out.LowestFlowReconstructed = iz.preracunProtokaJa(ctx, p.Najnizi, razdoblje)
	}
}

func (iz IzvoriOcitanja) preracunVodostajaJa(ctx context.Context, k *KrajnostPreracuna, razdoblje string) *PreracunVodostajaJa {
	if k == nil {
		return nil
	}
	return &PreracunVodostajaJa{LevelCm: int(math.Round(k.Vrijednost)), PreracunJa: iz.preracunJa(ctx, k, razdoblje)}
}

func (iz IzvoriOcitanja) preracunProtokaJa(ctx context.Context, k *KrajnostPreracuna, razdoblje string) *PreracunProtokaJa {
	if k == nil {
		return nil
	}
	return &PreracunProtokaJa{FlowM3s: models.ZaokruziProtok(k.Vrijednost), PreracunJa: iz.preracunJa(ctx, k, razdoblje)}
}

// preracunJa iz izvora („preracun-mohacs”, „preracun-hq”, s nastavkom
// „-izvan”) slaže letvu s koje je preračunato i napomenu
func (iz IzvoriOcitanja) preracunJa(ctx context.Context, k *KrajnostPreracuna, razdoblje string) PreracunJa {
	out := PreracunJa{Date: k.Dan, Period: razdoblje, Note: napomenaSaSusjedne}
	sifra, izvan := strings.CutSuffix(strings.TrimPrefix(k.Izvor, "preracun-"), "-izvan")
	dodatak := napomenaIzvanOdnosa
	if sifra == "hq" {
		out.Note, dodatak = napomenaIzKrivulje, napomenaIzvanKrivulj
	} else {
		out.FromStation = iz.imeLetve(ctx, sifra)
	}
	if izvan {
		out.Note += dodatak
	}
	return out
}

// imeLetve je ime letve iz registra po šifri; bez nje šifra s velikim
// početnim slovom
func (iz IzvoriOcitanja) imeLetve(ctx context.Context, sifra string) string {
	if iz.Letve != nil {
		st, err := iz.Letve.GetStationByCode(ctx, sifra)
		if err != nil {
			log.Printf("pomoćnik: naziv letve %s se ne da pročitati: %v", sifra, err)
		} else if st != nil && st.Name != "" {
			return st.Name
		}
	}
	if sifra == "" {
		return ""
	}
	r := []rune(sifra)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// razdobljeVodostaja je razdoblje iz kojeg su najviši i najniži vodostaj:
// od najranijeg dana niza u arhivi ili evidencije očitanja do najkasnijeg
// dana niza ili zadnjeg očitanja (krajnost iz očitanja zna biti poslije
// kraja niza). Ispit alata 4. 12. 2026.: mali model je najviši vodostaj iz
// niza od 40 dana nazvao najvišim ikad.
func razdobljeVodostaja(k KrajnostiLetve, zadnjiDan string) string {
	od := ranijiDan(k.NizOd, k.OcitanjaOd)
	do := kasnijiDan(k.NizDo, zadnjiDan)
	if k.NizOd == "" {
		return razdobljeTeksta("u očitanjima", od, do)
	}
	return razdobljeTeksta("u nizu", od, do)
}

// razdobljeTeksta: „u nizu od 24. 10. 2026. do 3. 12. 2026.”; prazno kad
// jedan kraj nije poznat
func razdobljeTeksta(gdje, od, do string) string {
	if od == "" || do == "" {
		return ""
	}
	return gdje + " od " + datumHR(od) + " do " + datumHR(do)
}

// ranijiDan i kasnijiDan biraju između dva dana 2006-01-02; prazan se ne
// broji
func ranijiDan(a, b string) string {
	if a == "" || b != "" && b < a {
		return b
	}
	return a
}

func kasnijiDan(a, b string) string {
	if a == "" || b > a {
		return b
	}
	return a
}

// datumHR: 2026-10-24 je 24. 10. 2026.; drugo ostaje kako jest
func datumHR(d string) string {
	if t, err := time.Parse(time.DateOnly, d); err == nil {
		return fmt.Sprintf("%d. %d. %d.", t.Day(), t.Month(), t.Year())
	}
	return d
}

// sadaUzKvar je sadašnji vodostaj letve za get_station, uz kvar mjernog
// uređaja isti kao na vrhu stranice letve.
type sadaUzKvar struct {
	pragovi *PragoviSadaJa
	// rd je očitanje koje se daje kao sadašnji vodostaj: zadnje, a kad je
	// uređaj pod ručnom oznakom kvara (A) zadnje dobro; nil kad ga nema
	rd *models.Reading
	// oznacen: A, pa uz rd nema promjene, trenda ni protoka
	oznacen bool
	// kvar je stanje kvara letve, da promjena i trend preskoče vrijednosti
	// uređaja pod ručnom oznakom
	kvar service.KvarLetve
}

// stanjeSada je sadašnji vodostaj letve i pragovi prema njemu, iz zadnjeg
// očitanja rd koje diže stadij. Pod ručnom oznakom kvara i vodostaj i
// pragovi su iz zadnjeg dobrog očitanja; broj uređaja u kvaru se ne daje, ni
// kad dobrog nema. Kad kvar nije potvrđen, vodostaj je zadnji, a pragovi
// onog od dvaju čiji je stadij viši (pragoviNepotvrdeni).
func (iz IzvoriOcitanja) stanjeSada(ctx context.Context, st models.Station, rd *models.Reading) sadaUzKvar {
	if rd == nil {
		return sadaUzKvar{pragovi: pragoviSada(st, nil)}
	}
	sad := iz.Sat()
	// bez iz.Stadij k je prazan, pa nema ni A ni B
	k, bez := iz.kvarLetveZa(ctx, &st, sad)
	if k.UredjajOznacen(*rd, sad) {
		// i uređaj koji od oznake šuti, kao na zaslonu
		d, err := iz.Stadij.ZadnjeDobro(ctx, st.ID.String(), k)
		s := izDobrog(service.RazlogKvaraOperatera, d, err != nil || k.DobroNeprovjereno(d))
		return sadaUzKvar{pragovi: pragoviIzDobrog(st, d, s), rd: d, oznacen: true}
	}
	s := k.Za(*rd)
	if s.Slucaj == service.KvarNepotvrden {
		return sadaUzKvar{pragovi: iz.pragoviNepotvrdeni(ctx, st, k, *rd, s), rd: rd, kvar: k}
	}
	if neprovjerenoStaro(s, *rd, sad) {
		s = service.StanjeOcitanja{}
	}
	return sadaUzKvar{pragovi: iz.pragoviZadnjeg(st, *rd, s, bez), rd: rd, kvar: k}
}

// pragoviZadnjeg su pragovi letve prema zadnjem očitanju rd, uz njegovo
// stanje kvara s i razlog bez zašto se kvar ne provjerava.
func (iz IzvoriOcitanja) pragoviZadnjeg(st models.Station, rd models.Reading, s service.StanjeOcitanja, bez string) *PragoviSadaJa {
	out := pragoviSada(st, rd.LevelCm)
	out.StadijUzKvarJa = stadijUzKvar(s, rd, bez, iz.Ocitanja.PhaseFor(&st, rd.LevelCm).InForce())
	return out
}

// pragoviNepotvrdeni su pragovi letve čija zadnja vrijednost rd nije
// potvrđena (B): prema zadnjem dobrom očitanju kad mu je stadij viši, inače
// prema rd. Kad se zadnje dobro ne da pročitati, a rd je ispod praga, ne zna
// se je li prag dosegnut.
func (iz IzvoriOcitanja) pragoviNepotvrdeni(ctx context.Context, st models.Station, k service.KvarLetve, rd models.Reading, s service.StanjeOcitanja) *PragoviSadaJa {
	faza := iz.Ocitanja.PhaseFor(&st, rd.LevelCm)
	d, err := iz.Stadij.ZadnjeDobro(ctx, st.ID.String(), k)
	switch {
	case err != nil && !faza.InForce():
		return pragoviIzDobrog(st, nil, izDobrog(s.Razlog, nil, true))
	case d != nil && iz.Ocitanja.PhaseFor(&st, d.LevelCm).Severity() > faza.Severity():
		return pragoviIzDobrog(st, d, StadijUzKvarJa{ThresholdStatus: PragNepotvrden, ThresholdNote: s.Razlog}.iz(d))
	}
	return iz.pragoviZadnjeg(st, rd, s, "")
}

// pragoviIzDobrog su pragovi letve prema zadnjem dobrom očitanju d, uz
// stanje praga s; bez d samo s, jer očitanja ima, ali ne vrijede za prag.
func pragoviIzDobrog(st models.Station, d *models.Reading, s StadijUzKvarJa) *PragoviSadaJa {
	if d == nil {
		return &PragoviSadaJa{StadijUzKvarJa: s}
	}
	out := pragoviSada(st, d.LevelCm)
	out.StadijUzKvarJa = s
	return out
}

// tijekDo je promjena za 24 h i trend do zadnjeg očitanja: čita očitanja
// letve od 28 h prije njega, bez vrijednosti uređaja pod ručnom oznakom
// kvara k
func (iz IzvoriOcitanja) tijekDo(ctx context.Context, st models.Station, zadnje models.Reading, k service.KvarLetve) (TijekJa, error) {
	ocitanja, err := iz.Ocitanja.List(ctx, repository.ReadingFilter{StationID: st.ID.String(),
		From: zadnje.MeasuredAt.Add(-razmakPromjene - odstupanjeDana), To: zadnje.MeasuredAt})
	if err != nil {
		return TijekJa{}, err
	}
	// zadnje je prvo, i kad u istom trenutku ima još jedno očitanje
	niz := []models.Reading{zadnje}
	for _, rd := range sVodostajem(bezOznacenih(ocitanja, k)) {
		if rd.ID != zadnje.ID {
			niz = append(niz, rd)
		}
	}
	return tijekVodostaja(niz), nil
}

// protokJa je protok uz očitanje i kako je dobiven
func protokJa(p *ProtokOcitanja) (*float64, string) {
	if p == nil {
		return nil, ""
	}
	q := models.ZaokruziProtok(p.M3s)
	return &q, kakoProtok(p)
}

func kakoProtok(p *ProtokOcitanja) string {
	switch {
	case p.Opis != "":
		return p.Opis
	case p.Izmjeren:
		return ProtokIzmjeren
	case p.Izvan:
		return ProtokIzvanKrivulje
	}
	return ProtokIzKrivulje
}

func vodostajJa(k *KrajnostVodostaja, razdoblje string) *VodostajJa {
	if k == nil {
		return nil
	}
	out := &VodostajJa{LevelCm: k.Cm, Date: k.Dan, Period: razdoblje, Source: k.Izvor, From: k.Odakle}
	if k.Q != nil {
		q := models.ZaokruziProtok(*k.Q)
		out.FlowM3s = &q
	}
	return out
}

func protokNizaJa(k *KrajnostProtoka, razdoblje string) *ProtokNizJa {
	if k == nil {
		return nil
	}
	return &ProtokNizJa{FlowM3s: models.ZaokruziProtok(k.M3s), Date: k.Dan, Period: razdoblje, Source: k.Izvor}
}

// zaokruzenProtok je models.ZaokruziProtok za protok koji može izostati; nil
// ostaje nil
func zaokruzenProtok(q *float64) *float64 {
	if q == nil {
		return nil
	}
	return new(models.ZaokruziProtok(*q))
}

// osnovaLetve je ono što stoji u zapisu letve: kote, pragovi, izvor
func osnovaLetve(st models.Station) LetvaJa {
	out := LetvaJa{ID: st.ID.String(), Code: st.Code, Name: st.Name, Water: st.Watercourse, WaterArea: st.WaterArea,
		Stationing: st.Stationing, Country: st.Zemlja(), LevelIsElevation: st.KotaNM || st.VodiKotuBezNule(), ZeroDatums: koteNule(st),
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
// letve. Izuzeta letva (akumulacija, elektrana) i čvor bez provjere nemaju
// automatsku provjeru, ali kvar koji je označio operater vrijedi i na
// izuzetoj letvi.
func (iz IzvoriOcitanja) kvarLetve(ctx context.Context, sifra string) KvarJa {
	if razlog := iz.bezProvjereKvara(sifra); razlog != "" {
		return KvarJa{WhyNotChecked: razlog}
	}
	k, err := iz.Kvarovi.Stanje(ctx, sifra)
	switch {
	case k != nil && k.Oznaka != nil:
		return iz.kvarJa(ctx, *k)
	case iz.Kvarovi.Izuzeta(ctx, sifra):
		return KvarJa{WhyNotChecked: "letva je izuzeta iz provjere kvara"}
	case err != nil:
		log.Printf("pomoćnik: kvar mjerila %s se ne da provjeriti: %v", sifra, err)
		return KvarJa{WhyNotChecked: service.RazlogProvjeraNeRadi}
	case k == nil:
		return KvarJa{Checked: true}
	}
	return iz.kvarJa(ctx, *k)
}

// bezProvjereKvara je razlog zašto se kvar letve ne provjerava uopće;
// prazno kad se provjerava.
func (iz IzvoriOcitanja) bezProvjereKvara(sifra string) string {
	switch {
	case iz.Kvarovi == nil:
		return "ovo računalo ne provjerava kvar mjernog uređaja"
	case sifra == "":
		return "letva nema šifru"
	}
	return ""
}

// kvarJa je kvar koji traje, s rečenicom kao na stranici letve
func (iz IzvoriOcitanja) kvarJa(ctx context.Context, k plato.Kvar) KvarJa {
	od, do := k.Pocetak().In(models.Zagreb), k.Do.In(models.Zagreb)
	out := KvarJa{Checked: true, Active: true, Since: &od, Last: &do, ProbablyBottom: k.NaDnu, ForecastSkips: k.BezPrognoze(),
		Text: plato.Recenica(k, func(s string) string { return iz.Kvarovi.Ime(ctx, s) }), odskocio: k.Vrsta == plato.Odskocio, cm: k.Cm,
		oznacen: k.Oznaka != nil}
	if od, ima := k.UzimaTekOd(); ima && !k.BezPrognoze() {
		uzima := od.In(models.Zagreb)
		out.ForecastUsesFrom = &uzima
	}
	return out
}

// ispravakJa je ispravak telemetrije letve, kad ga ima ili kad postoji
// ručno očitanje uz koje se uređaj uspoređuje
func ispravakJa(s models.StanjeIspravka) *IspravakJa {
	if s.PomakCm == 0 && !s.ImaRucno {
		return nil
	}
	out := &IspravakJa{OffsetCm: s.PomakCm, NeedsFieldCheck: s.TrebaTeren(), AwaitingConfirmation: s.CekaPotvrdu(),
		AwaitingManualAfterOutage: s.CekaRucnoNakonIspada(), AwaitingManualText: s.TekstNakonIspada()}
	if out.AwaitingManualText != "" {
		out.AwaitingManualText += s.TekstUKvaru()
	}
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
