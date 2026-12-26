package pomocnik

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Stanje mjernog uređaja na letvi (alat get_device_status, plan 9. 12.
// 2026.): ispravak po ručnom očitanju i od kada vrijedi, razlika ručno −
// uređaj, kvar koji traje, rupe u preuzimanju i odbačene vrijednosti. Sve
// je ono što stranica letve već zna, složeno za jedno pitanje „radi li
// uređaj kako treba”.

// Granice alata get_device_status: zadano i najdulje razdoblje u danima,
// broj stavki u svakom popisu, rupa u preuzimanju i koliko blizu ručnog
// očitanja mora biti vrijednost uređaja
const (
	daniUredjaja        = 30
	najviseDanaUredjaja = 90
	stavkiUredjaja      = 20
	rupaPreuzimanja     = 2 * time.Hour
	uredjajUzRucno      = 90 * time.Minute
	krajRupeDo          = time.Hour
)

// Razlozi odbacivanja u odgovoru (OdbacenaJa.Reason, RejectedJa.ByReason)
const (
	razlogRaspon  = "izvan raspona"
	razlogSkok    = "lažni skok"
	razlogKvar    = "kvar mjernog uređaja"
	razlogVrijeme = "stiglo unaprijed"
)

// Kako je rupa u preuzimanju završila (RupaJa.EndedWith)
const (
	krajNoviIspravak = "novi ispravak"
	krajKvar         = "kvar mjernog uređaja"
)

// Odbacene su vrijednosti letve koje program nije upisao, svih razloga
// (service.ReadingService.OdbaceneOd), isto što broji stranica letve
type Odbacene interface {
	OdbaceneOd(ctx context.Context, letva string, od time.Time) ([]models.OdbacenaVrijednost, error)
}

// UredjajJa je odgovor alata get_device_status
type UredjajJa struct {
	// DeviceState je sažeto stanje uređaja rečenicama, najvažnije prvo
	DeviceState    []string       `json:"device_state"`
	DeviceSending  bool           `json:"device_sending"`
	SilentSince    *time.Time     `json:"silent_since,omitempty"`
	LastManual     *ZadnjeRucnoJa `json:"last_manual,omitempty"`
	Station        string         `json:"station"`
	Code           string         `json:"code,omitempty"`
	PeriodDays     int            `json:"period_days"`
	Correction     *IspravakOdJa  `json:"correction,omitempty"`
	Calibration    *UmjerenjeJa   `json:"device_calibration,omitempty"`
	ManualVsDevice ParoviJa       `json:"manual_vs_device"`
	Fault          KvarJa         `json:"fault"`
	Gaps           RupeJa         `json:"gaps"`
	Rejected       OdbaceneJa     `json:"rejected"`
	Note           string         `json:"note,omitempty"`
}

// IspravakOdJa je ispravak telemetrije s trenutkom od kojeg vrijedi
// (prvo preuzeto očitanje s istim ispravkom u razdoblju). SinceBeforePeriod:
// isti ispravak ima i najstarije očitanje razdoblja, pa je počeo ranije.
type IspravakOdJa struct {
	IspravakJa
	SinceAt           *time.Time `json:"since_at,omitempty"`
	SinceBeforePeriod bool       `json:"since_before_period,omitempty"`
	TooBig            bool       `json:"too_big_to_correct,omitempty"`
	StatusText        string     `json:"status_text,omitempty"`
}

// ParoviJa su ručna očitanja s vrijednošću mjernog uređaja uz njih,
// najnovija prvo
type ParoviJa struct {
	Total     int     `json:"total"`
	Truncated bool    `json:"truncated,omitempty"`
	Pairs     []ParJa `json:"pairs"`
}

// ParJa je jedno ručno očitanje i vrijednost uređaja najbliža njemu;
// ManualMinusDeviceCm je ručno − uređaj, s predznakom
type ParJa struct {
	At                  time.Time `json:"at"`
	ManualCm            int       `json:"manual_cm"`
	DeviceCm            int       `json:"device_cm"`
	ManualMinusDeviceCm int       `json:"manual_minus_device_cm"`
}

// RupeJa su rupe u preuzetim očitanjima dulje od rupaPreuzimanja,
// najnovije prve
type RupeJa struct {
	Total     int      `json:"total"`
	Truncated bool     `json:"truncated,omitempty"`
	Gaps      []RupaJa `json:"list"`
}

// RupaJa je jedna rupa: od zadnjeg očitanja prije nje do prvog poslije;
// rupa koja traje nema ToAt. EndedWith kaže je li nakon nje došao novi
// ispravak ili kvar mjernog uređaja.
type RupaJa struct {
	FromAt    time.Time  `json:"from_at"`
	ToAt      *time.Time `json:"to_at,omitempty"`
	Hours     float64    `json:"hours"`
	Ongoing   bool       `json:"ongoing,omitempty"`
	EndedWith string     `json:"ended_with,omitempty"`
}

// OdbaceneJa su vrijednosti koje program nije upisao: broj po razlogu i
// najnovije
type OdbaceneJa struct {
	Total     int            `json:"total"`
	ByReason  map[string]int `json:"by_reason,omitempty"`
	Truncated bool           `json:"truncated,omitempty"`
	Latest    []OdbacenaJa   `json:"latest"`
}

// OdbacenaJa je jedna odbačena vrijednost
type OdbacenaJa struct {
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
	Value  string    `json:"value"`
	Source string    `json:"source,omitempty"`
}

// upitUredjaja je ulaz alata get_device_status
type upitUredjaja struct {
	Station string `json:"station"`
	Days    int    `json:"days"`
}

func alatGetDeviceStatus(iz IzvoriOcitanja) Alat {
	return Alat{
		Ime: "get_device_status",
		Opis: "Zovi kad pitaju radi li mjerni uređaj na letvi kako treba: ispravak po ručnom očitanju i od kada vrijedi, " +
			"razlika ručno − uređaj, kvar, rupe u preuzimanju i odbačene vrijednosti s razlogom. Sažetak je u device_state; " +
			"fault je samo zaglavljena vrijednost, ne prestanak slanja. Sam vodostaj daje get_station.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"station":{"type":"string","description":"šifra ili ime letve"},` +
			`"days":{"type":"integer","description":"koliko dana unatrag, zadano 30, najviše 90"}},` +
			`"required":["station"],"additionalProperties":false}`),
		Izvedi: iz.getDeviceStatus,
	}
}

// getDeviceStatus: stanje mjernog uređaja jedne letve u razdoblju
func (iz IzvoriOcitanja) getDeviceStatus(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitUredjaja
	if err := procitajUlaz("get_device_status", ulaz, &u); err != nil {
		return nil, err
	}
	dana, err := u.dana()
	if err != nil {
		return nil, err
	}
	st, err := iz.nadjiLetvu(ctx, u.Station)
	if err != nil {
		return nil, err
	}
	sada := iz.Sat()
	od := sada.AddDate(0, 0, -dana)
	ocitanja, err := iz.Ocitanja.List(ctx, repository.ReadingFilter{StationID: st.ID.String(), From: od, To: sada})
	if err != nil {
		return nil, err
	}
	odbacene, err := iz.odbaceneLetve(ctx, *st, od)
	if err != nil {
		return nil, err
	}
	rucna, preuzeta := razdvojiOcitanja(ocitanja)
	stanje, umjereno := iz.Ocitanja.StanjeIspravka(ctx, st.ID.String(), sada), st.Umjerenje()
	out := UredjajJa{Station: st.Name, Code: st.Code, PeriodDays: dana, Calibration: umjerenje(*st),
		Correction:     ispravakOd(stanje, preuzeta, umjereno),
		ManualVsDevice: paroviRucnoUredjaj(pouzdanaRucna(rucna), preuzeta, umjereno),
		Fault:          iz.kvarLetve(ctx, st.Code),
		Rejected:       odbaceneJa(odbacene)}
	out.Gaps = rupePreuzimanja(preuzeta, umjereno, odbacene, out.Fault, sada)
	statusIspravka(out.Correction)
	out.stanjeUredjaja(rucna, preuzeta, odbacene, stanje.Cekanje(), sada)
	if len(preuzeta) == 0 {
		out.Note = "Letva u ovom razdoblju nema preuzetih očitanja mjernog uređaja, pa nema ni rupa ni usporedbe s ručnim."
	}
	return out, nil
}

// dana je razdoblje upita u danima: zadano daniUredjaja
func (u upitUredjaja) dana() (int, error) {
	switch {
	case u.Days == 0:
		return daniUredjaja, nil
	case u.Days < 0 || u.Days > najviseDanaUredjaja:
		return 0, upita("Parametar days mora biti od 1 do %d. Pozovi ponovno s manjim brojem dana.", najviseDanaUredjaja)
	}
	return u.Days, nil
}

// odbaceneLetve su odbačene vrijednosti letve od trenutka od; bez izvora
// prazne
func (iz IzvoriOcitanja) odbaceneLetve(ctx context.Context, st models.Station, od time.Time) ([]models.OdbacenaVrijednost, error) {
	if iz.Odbacene == nil {
		return nil, nil
	}
	return iz.Odbacene.OdbaceneOd(ctx, models.Reading{StationID: st.ID.String()}.GaugeKey(), od)
}

// razdvojiOcitanja dijeli očitanja s vodostajem na ručna i preuzeta s
// mjernog uređaja, oba od starijeg prema novijem. Javna očitanja iz arhive
// nisu preuzimanje ovog računala, pa ne zatvaraju rupu.
func razdvojiOcitanja(ocitanja []models.Reading) (rucna, preuzeta []models.Reading) {
	for _, rd := range ocitanja {
		switch {
		case rd.LevelCm == nil:
		case rd.Source == models.ReadingSourceManual:
			rucna = append(rucna, rd)
		case rd.Source == models.ReadingSourceImport && rd.Origin != models.ReadingOriginArchive:
			preuzeta = append(preuzeta, rd)
		}
	}
	poVremenu := func(a, b models.Reading) int { return a.MeasuredAt.Compare(b.MeasuredAt) }
	slices.SortFunc(rucna, poVremenu)
	slices.SortFunc(preuzeta, poVremenu)
	return rucna, preuzeta
}

// pouzdanaRucna su ručna očitanja koja smiju postaviti ispravak
// (models.Reading.RucnoPouzdano). Samo ona stoje u parovima s uređajem i
// kao zadnje ručno, da se slažu s ispravkom: procjena ili nepouzdano
// očitanje ne mjeri uređaj.
func pouzdanaRucna(rucna []models.Reading) []models.Reading {
	var out []models.Reading
	for _, rd := range rucna {
		if rd.RucnoPouzdano() {
			out = append(out, rd)
		}
	}
	return out
}

// ispravakOd je ispravak telemetrije letve s umjerenjem u i trenutak od
// kojeg vrijedi; nil kad ga nema i nema ručnog očitanja
func ispravakOd(s models.StanjeIspravka, preuzeta []models.Reading, u models.Umjerenje) *IspravakOdJa {
	osnova := ispravakJa(s)
	if osnova == nil {
		return nil
	}
	out := &IspravakOdJa{IspravakJa: *osnova, TooBig: s.PrevelikaRazlika()}
	if s.PomakCm == 0 || len(preuzeta) == 0 {
		return out
	}
	i := len(preuzeta)
	for i > 0 && preuzeta[i-1].IspravakPoRucnom(u) == s.PomakCm {
		i--
	}
	if i == len(preuzeta) {
		return out
	}
	od := preuzeta[i].LocalTime()
	out.SinceAt, out.SinceBeforePeriod = &od, i == 0
	return out
}

// paroviRucnoUredjaj su ručna očitanja s vrijednošću uređaja najbližom
// njima (unutar uredjajUzRucno), preračunatom umjerenjem letve u, najnovija
// prva
func paroviRucnoUredjaj(rucna, preuzeta []models.Reading, u models.Umjerenje) ParoviJa {
	out := ParoviJa{Pairs: []ParJa{}}
	for i := len(rucna) - 1; i >= 0; i-- {
		uredjaj, ok := uredjajUz(preuzeta, u, rucna[i].MeasuredAt)
		if !ok {
			continue
		}
		out.Total++
		if len(out.Pairs) == stavkiUredjaja {
			out.Truncated = true
			continue
		}
		out.Pairs = append(out.Pairs, ParJa{At: rucna[i].LocalTime(), ManualCm: *rucna[i].LevelCm, DeviceCm: uredjaj,
			ManualMinusDeviceCm: *rucna[i].LevelCm - uredjaj})
	}
	return out
}

// uredjajUz je vrijednost uređaja (prije ispravka, preračunata umjerenjem u)
// najbliža trenutku, kao na stranici letve
func uredjajUz(preuzeta []models.Reading, u models.Umjerenje, kad time.Time) (int, bool) {
	najblize, vrijednost, ima := uredjajUzRucno+1, 0, false
	for _, rd := range preuzeta {
		if d := rd.MeasuredAt.Sub(kad).Abs(); d < najblize {
			najblize, vrijednost, ima = d, rd.UredjajNaLetvi(u), true
		}
	}
	return vrijednost, ima
}

// rupePreuzimanja su rupe između preuzetih očitanja dulje od
// rupaPreuzimanja i rupa koja traje do sada, najnovije prve
func rupePreuzimanja(preuzeta []models.Reading, u models.Umjerenje, odbacene []models.OdbacenaVrijednost, kvar KvarJa, sada time.Time) RupeJa {
	var sve []RupaJa
	for i := 1; i < len(preuzeta); i++ {
		prije, poslije := preuzeta[i-1], preuzeta[i]
		if poslije.MeasuredAt.Sub(prije.MeasuredAt) <= rupaPreuzimanja {
			continue
		}
		do := poslije.LocalTime()
		sve = append(sve, RupaJa{FromAt: prije.LocalTime(), ToAt: &do, Hours: satiIzmedju(prije.MeasuredAt, poslije.MeasuredAt),
			EndedWith: krajRupe(prije, poslije, u, odbacene, kvar)})
	}
	if n := len(preuzeta); n > 0 && sada.Sub(preuzeta[n-1].MeasuredAt) > rupaPreuzimanja {
		sve = append(sve, RupaJa{FromAt: preuzeta[n-1].LocalTime(), Hours: satiIzmedju(preuzeta[n-1].MeasuredAt, sada), Ongoing: true})
	}
	slices.Reverse(sve)
	out := RupeJa{Total: len(sve), Gaps: sve}
	if len(sve) > stavkiUredjaja {
		out.Gaps, out.Truncated = sve[:stavkiUredjaja], true
	}
	if out.Gaps == nil {
		out.Gaps = []RupaJa{}
	}
	return out
}

// satiIzmedju je razmak u satima na jednu decimalu
func satiIzmedju(od, do time.Time) float64 {
	return float64(do.Sub(od).Round(6*time.Minute)) / float64(time.Hour)
}

// krajRupe kaže je li nakon rupe došao kvar mjernog uređaja (odbačeno kao
// kvar ili kvar koji traje počeo je u rupi ili do krajRupeDo nakon nje) ili novi
// ispravak po ručnom; inače prazno
func krajRupe(prije, poslije models.Reading, u models.Umjerenje, odbacene []models.OdbacenaVrijednost, kvar KvarJa) string {
	kraj := poslije.MeasuredAt.Add(krajRupeDo)
	if kvar.Active && kvar.Since != nil && kvar.Since.After(prije.MeasuredAt) && !kvar.Since.After(kraj) {
		return krajKvar
	}
	for _, o := range odbacene {
		if o.Polje == models.PoljeKvar && o.Kad.After(prije.MeasuredAt) && !o.Kad.After(kraj) {
			return krajKvar
		}
	}
	if poslije.IspravakPoRucnom(u) != prije.IspravakPoRucnom(u) {
		return krajNoviIspravak
	}
	return ""
}

// odbaceneJa su odbačene vrijednosti po razlogu i najnovije
func odbaceneJa(odbacene []models.OdbacenaVrijednost) OdbaceneJa {
	out := OdbaceneJa{Total: len(odbacene), Latest: []OdbacenaJa{}}
	for _, o := range odbacene {
		razlog := razlogOdbacivanja(o.Polje)
		if out.ByReason == nil {
			out.ByReason = map[string]int{}
		}
		out.ByReason[razlog]++
		if len(out.Latest) == stavkiUredjaja {
			out.Truncated = true
			continue
		}
		out.Latest = append(out.Latest, OdbacenaJa{At: o.Kad.In(models.Zagreb), Reason: razlog, Value: o.Opis,
			Source: models.Reading{Origin: o.Izvor}.OriginLabel()})
	}
	return out
}

// razlogOdbacivanja je razlog odbačene vrijednosti riječima
func razlogOdbacivanja(polje string) string {
	switch polje {
	case models.PoljeSkok:
		return razlogSkok
	case models.PoljeKvar:
		return razlogKvar
	case models.PoljeVrijeme:
		return razlogVrijeme
	}
	return razlogRaspon
}
