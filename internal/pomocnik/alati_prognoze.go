package pomocnik

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"gocop/internal/models"
)

// Alati prognoze (modul Očitanja, u kojem su i Prognoze; plan „Pomoćnik i
// MCP”, PR 4). Brojke daje izvor Prognoze istim putem kao stranica Prognoze
// i kartice Naslovne (web.PrognozePomocnika), bez vlastitih pravila; ovdje
// se samo biraju dosezi i slaže odgovor. Prognozu vidi svatko tko ima
// modul, kao i stranicu.

// Prognoze su izdanja prognoze, kiša i snijeg kako ih pokazuju stranica
// Prognoze, kartica Jače oborine i kartica Snijeg u Alpama
type Prognoze interface {
	// Izdanje je letva (šifra) u izdanju zadanog sata ili najbližem
	// ranijem; nula je zadnje izdanje
	Izdanje(ctx context.Context, letva string, sat time.Time) (IzdanjeLetve, error)
	// IzdanjeSvih su sve letve izdanja zadanog sata (kao Izdanje), redom
	// kao na stranici; izdanje se računa jednom za sve
	IzdanjeSvih(ctx context.Context, sat time.Time) ([]LetvaUIzdanju, error)
	// Tude su mađarska, srpska i austrijska prognoza letve uz izdanje sata
	// izdano: ona koja je bila u izdanju i novija, stigla poslije
	Tude(ctx context.Context, letva string, izdano time.Time) ([]TudaPrognoza, error)
	// Kisa je kiša po međuslivovima: s kojom je računalo izdanje (sat kao
	// kod Izdanje) i kakva je sada na kartici Jače oborine
	Kisa(ctx context.Context, sat time.Time) (KisaSlivova, error)
	// Snijeg je snijeg u Alpama kao kartica Snijeg u Alpama
	Snijeg(ctx context.Context) (SnijegAlpa, error)
	// Led je procjena leda kao stranica Prognoze › Led
	Led(ctx context.Context) (StanjeLeda, error)
}

// IzvoriPrognoze su servisi alata prognoze: letve iz registra (letva se
// zadaje id-om, šifrom ili imenom) i prognoze
type IzvoriPrognoze struct {
	Letve    Letve
	Prognoze Prognoze
	Sat      func() time.Time // prazno: time.Now; kaže je li vrh vala već prošao
	// Obrana čita proglašeni stadij dionica letve uz get_forecast; nil:
	// stanje obrane nije pročitano
	Obrana *IzvoriRegistara
	// Skupine daju skupine letava za compare_forecasts bez letve; nil: nema
	Skupine SkupineTudih
}

// sada je trenutak upita
func (iz IzvoriPrognoze) sada() time.Time {
	if iz.Sat != nil {
		return iz.Sat()
	}
	return time.Now()
}

// AlatiPrognoze su alati prognoze: get_forecast, get_forecasts_summary,
// compare_forecasts, get_rain, get_snow i get_ice
func AlatiPrognoze(iz IzvoriPrognoze) []Alat {
	return []Alat{alatGetForecast(iz), alatGetForecastsSummary(iz), alatCompareForecasts(iz), alatGetRain(iz), alatGetSnow(iz),
		alatGetIce(iz)}
}

// Izdanje je jedno izdanje prognoze
type Izdanje struct {
	Izdano, Nastalo time.Time
	Izdavac         string // čvor koji je izdao
	Primljeno       bool   // stiglo razmjenom s drugog čvora
	Verzija         int    // veća od 1 kad je sat izdan iznova
	Model           string // kad je namješten satni lanac (RFC 3339); prazno kad se ne zna
	Nacin           string // koji model daje dane na zaslonu, opisno
	Zastarjelo      string // upozorenje stranice kad je izdanje staro
	// Dio izdanja koji se trenutačno ne da pročitati: bez ovoga bi izgledalo
	// kao da ga u izdanju nema
	DnevneNeprocitane, UpozorenjaNeprocitana, IzborNeprocitan bool
}

// SatNiza je vrijednost niza u jednom satu od izdanja; Model kaže iz čega
// je, kao oznaka uz broj na stranici
type SatNiza struct {
	Ima                     bool
	Vrijednost, Dolje, Gore float64
	Model                   string
}

// DanModela je dan dnevnog modela: 0 je izmjereni srednjak, 1–6 prognoza
type DanModela struct {
	Dan                     int
	Kraj                    time.Time // sat kojim dan završava
	Vrijednost, Dolje, Gore float64
	Q                       *float64 // protok iz krivulje, gdje je ima
}

// StupacDana je stupac dana na stranici Prognoze (7 h)
type StupacDana struct {
	Naslov string
	Kad    time.Time
}

// Napomena je upozorenje izdanja kako ga stranica piše
type Napomena struct {
	Sto, Upitno string
	Upozorenje  bool // otvoreno upozorenje; inače sklopljena napomena
}

// Inacica je izbor računa letve u izdanju: ključ izbora i inačica (0
// glavna, 1… rezerve, −1 bez svježeg ulaza). S −1 letva drži zadnje
// mjerenje, a kad ni ona ni ulaz nemaju mjerenja dulje od 12 sati
// (prognoza.ZaostatakBezPrognoze), u tom izdanju nema prognoze.
type Inacica struct {
	Kljuc   string
	Inacica int
}

// LetvaBezPrognoze je letva izdanja bez prognoze i zašto
type LetvaBezPrognoze struct {
	Letva, Ime, Zasto string
}

// IzdanjeLetve je letva u izdanju. Zaslon je niz koji stoji na stranici
// Prognoze (tablica, graf), Satni satni lanac, Dnevni dnevni model; indeks
// niza je sat od izdanja.
type IzdanjeLetve struct {
	Izdanje
	UIzdanju      bool
	Racuna        string // u čemu model radi (vodostaj ili protok)
	Nepovezana    string // poruka kad letva nije spojena sa živom vodom
	BezRacuna     string // zašto je satni lanac ne računa, kao kartica stranice (BezRacuna…)
	SadaCm, SadaQ *float64
	// Kad letva u satu izdanja nije izmjerena, SadaCm je zadnje mjerenje:
	// SadaKad je kad je izmjereno, a SadaRacun broj koji je lanac za sat
	// izdanja izračunao iz uzvodnih letvi (nil kad se ne razlikuje)
	SadaKad   *time.Time
	SadaRacun *float64
	// BezMjerenja je razlog kad letva u satu izdanja nema mjerenja (npr.
	// „u zadnja 24 h nema mjerenja”): tada SadaCm i SadaQ nema, a SadaRacun
	// je broj prognoze.
	BezMjerenja string
	// RacunIzKvara je razlog kad SadaRacun nije račun iz uzvodnih letvi,
	// nego očitanje mjernog uređaja od kojeg lanac polazi (kvar, čekanje
	// ručnog)
	RacunIzKvara string
	// UredjajNeSlaze je rečenica kad je SadaCm ručno očitanje, a mjerni
	// uređaj iz istog sata se od njega razlikuje više od 150 cm
	UredjajNeSlaze string
	// StanjeUredjaja je rečenica kad je SadaCm mjerenje, a vrijednosti
	// mjernog uređaja prognoza ne uzima (npr. „mjerni uređaj je u kvaru od
	// 20. 12. u 0 h”); SadaRucno: SadaCm je ručno očitanje
	StanjeUredjaja  string
	SadaRucno       bool
	Zaslon, ZaslonQ []SatNiza
	Satni           []SatNiza
	Dnevni          []DanModela
	Dani            []StupacDana
	Upitno          []string // redci kartice: što je u prognozi letve upitno
	Napomene        []Napomena
	Rezerva         string // iz koje je inačice letva računata
	Preneseno       string // srpska letva: odakle je prognoza prenesena; Nagybajcs: dokle je računat unatrag iz Komároma
	Inacice         []Inacica
	KisaModela      string // s kakvom je kišom dnevni model računao
	BezPrognoze     []LetvaBezPrognoze
}

// Zašto satni lanac letvu ne računa, kao kartica letve na stranici
// Prognoze; prazno: računa je ili se ne zna
const (
	BezRacunaVrh       = "vrh"        // vrh lanca, uzvodno nemamo ništa
	BezRacunaVrhModela = "vrh-modela" // vrh lanca koji dalje ide po dnevnom ili drugom modelu
	// BezRacunaTudiVrh: vrh lanca koji je u tom izdanju išao po tuđoj
	// prognozi (stara vrsta vrha, izdanja do 22. 10. 2026.; prepoznaje se po
	// izboru izdanja, ne po datumu)
	BezRacunaTudiVrh   = "tudi-vrh"
	BezRacunaUlaz      = "ulaz"      // ulaz dnevne prognoze
	BezRacunaPregledna = "pregledna" // mjerenje, u model ne ulazi
	BezRacunaDnevni    = "dnevni"    // letvu računa samo dnevni model
)

// razloziBezPrognoze su rečenice uz letvu koja je u izdanju, a nema
// nijedne vrijednosti unaprijed, po razlogu s kartice
var razloziBezPrognoze = map[string]string{
	BezRacunaVrh:       "Letva je vrh lanca, a uzvodno od nje nemamo ništa, pa naše prognoze za nju nema.",
	BezRacunaVrhModela: "Letva je vrh lanca i dalje od mjerenja ide po modelu, ali u ovom izdanju model za nju nema nijedne vrijednosti unaprijed, pa naše prognoze nema.",
	BezRacunaTudiVrh:   "Letva je vrh lanca i u ovom je izdanju išla po prognozi susjedne zemlje, a za ostale sate naše prognoze nema.",
	BezRacunaUlaz:      "Letva je ulaz dnevne prognoze: njezino mjerenje ulazi u dnevni model, a naše prognoze za nju nema.",
	BezRacunaPregledna: "Letva je samo za pregled: njezino mjerenje ne ulazi u model, pa naše prognoze za nju nema.",
	BezRacunaDnevni:    "Letvu računa dnevni model, ali u ovom izdanju za nju nije dao nijednu vrijednost unaprijed, pa naše prognoze nema.",
	"":                 "U ovom izdanju za letvu nema nijedne vrijednosti unaprijed, pa naše prognoze nema.",
}

// bezPrognozeNeprocitano je rečenica uz letvu bez vrijednosti unaprijed kad
// se dnevne prognoze izdanja ne daju pročitati: tada se ne zna ima li je
const bezPrognozeNeprocitano = "Dnevne prognoze trenutačno se ne daju pročitati, pa se ne zna ima li naše prognoze za ovu letvu."

// Dodaci rečenici o letvi bez prognoze
const (
	bezPrognozeMjerenje = " Stoji samo zadnje mjerenje."
	bezPrognozeTuda     = " Tuđu prognozu za nju daje compare_forecasts."
)

// razlogBezPrognoze je rečenica uz letvu u izdanju bez ijedne vrijednosti
// unaprijed: zašto naše prognoze nema i, kad je ima, gdje je tuđa
func (izd IzdanjeLetve) razlogBezPrognoze(tuda bool) string {
	razlog := razloziBezPrognoze[izd.BezRacuna]
	switch izd.BezRacuna {
	case BezRacunaVrhModela, BezRacunaDnevni, "":
		if izd.DnevneNeprocitane {
			razlog = bezPrognozeNeprocitano
		}
	}
	out := razlog + bezPrognozeMjerenje
	if tuda {
		out += bezPrognozeTuda
	}
	return out
}

// imaTudu javlja ima li za letvu tuđa prognoza uz izdanje
func (iz IzvoriPrognoze) imaTudu(ctx context.Context, letva string, izdano time.Time) bool {
	t, err := iz.Prognoze.Tude(ctx, letva, izdano)
	return err == nil && len(t) > 0
}

// imaPrognozu javlja ima li zaslon letve ijednu vrijednost poslije sata
// izdanja. Bez nje ni rečenice o tome što je u prognozi upitno ne vrijede.
func (izd IzdanjeLetve) imaPrognozu() bool {
	for i, t := range izd.Zaslon {
		if i > 0 && t.Ima {
			return true
		}
	}
	for i, t := range izd.ZaslonQ {
		if i > 0 && t.Ima {
			return true
		}
	}
	return false
}

// ErrBezIzdanja: prognoza u bazi nema izdanja za traženi sat
var ErrBezIzdanja error = &GreskaUpita{Poruka: "Za taj sat nema izdanja prognoze. Pozovi ponovno bez issued_at za zadnje izdanje."}

// ErrNemaIzdanja: na računalu još nema nijednog izdanja prognoze. Je
// ErrBezIzdanja (errors.Is), ali poruka modelu ne spominje vrijeme koje
// nije ni tražio.
var ErrNemaIzdanja error = &GreskaUpita{Poruka: "Na ovom računalu još nema nijednog izdanja prognoze. " +
	"Ne ponavljaj poziv; reci korisniku da prognoza nije dostupna.", uzrok: ErrBezIzdanja}

// dosezi su sati od izdanja koje get_forecast daje uz stupce dana
var dosezi = []int{24, 48, 72, 96}

func alatGetForecast(iz IzvoriPrognoze) Alat {
	return Alat{
		Ime: "get_forecast",
		Opis: "Zovi za prognozu jedne letve. Broj koji stoji na stranici je u screen i days_at_7h (vrijednost u 7 h " +
			"svakog dana, ne dnevni model), uz napomene; vrh vala je samo u peak. band_low_cm i band_high_cm su " +
			"granice pojasa nesigurnosti, ne najniži i najviši vodostaj. threshold_reached je prag letve koji " +
			"prognoza doseže, nije proglašena obrana; proglašenu daje get_defense_status. hourly_chain i daily_model " +
			"su samo za objašnjenje zašto; hourly_chain_reach_h i hourly_chain_ends_at kažu dokle seže satni lanac, " +
			"a to nije rok valjanosti prognoze. peak s passed: true je vrh koji je već prošao. issue.stale govori o " +
			"starosti izdanja, ne o roku valjanosti; kad je izdanje izdano piše u issue.issued_at. Kad letve nema u izdanju (in_issue false), razlog i " +
			"zadnje mjerenje su u notes. Za više letava " +
			"get_forecasts_summary, za tuđe prognoze compare_forecasts. now_level_cm je mjerenje; kad letva u satu " +
			"izdanja još nije izmjerena, now_measured_at kaže kad je izmjereno, a computed_now_cm je broj koji je " +
			"prognoza za sat izdanja izračunala iz letvi uzvodno, nije mjerenje. Kvar koji prognoza ne uzima (npr. ručna " +
			"oznaka) daje zadnje dobro mjerenje prije kvara, uz now_measured_at. Kad prognoza polazi od očitanja " +
			"mjernog uređaja (izdanje starije od oznake kvara, uređaj u kvaru kasni, ručno očitanje stiglo poslije ili se " +
			"od uređaja razlikuje više od 150 cm), computed_now_note kaže da computed_now_cm dolazi od očitanja " +
			"uređaja, a ne iz izračuna, i zašto; kad se uređaj i ručno razlikuju više od 150 cm, krivo može biti " +
			"bilo koje, pa reci da treba provjeriti oba. Kad je now_level_cm ručno očitanje, a mjerni uređaj iz " +
			"istog sata javlja nešto što se od njega razlikuje više od 150 cm, now_device_note kaže koliko uređaj " +
			"javlja: prognoza polazi od ručnog, a provjeriti treba oba. Kad prognoza mjerni uređaj ne uzima, npr. jer je " +
			"u kvaru, now_device_note kaže zašto i je li now_level_cm ručno očitanje: reci oboje. Kad u zadnja 24 h nema mjerenja, prognoza uzima kvar mjernog uređaja, vrijednosti čekaju " +
			"ručno očitanje ili se mjerenja ne daju provjeriti, now_level_cm nema, nego samo computed_now_cm, a " +
			"now_not_measured kaže zašto; protoka tada nema ni izmjerenog ni izračunatog.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` + ulazLetvePrognoze + `,` + ulazIzdanja +
			`},"required":["station"],"additionalProperties":false}`),
		Izvedi: iz.getForecast,
	}
}

// ulazLetvePrognoze je letva alata prognoze
const ulazLetvePrognoze = `"station":{"type":"string","description":"šifra ili ime letve"}`

// ulazIzdanja je sat izdanja prognoze
const ulazIzdanja = `"issued_at":{"type":"string","description":"sat izdanja, YYYY-MM-DDTHH:MM (naše vrijeme); zadano zadnje izdanje; sat bez izdanja daje najbliže ranije"}`

// upitPrognoze je ulaz alata prognoze
type upitPrognoze struct {
	Station  string `json:"station"`
	IssuedAt string `json:"issued_at"`
	Target   string `json:"target"`
}

// prognozaLetve je letva iz registra i njezino izdanje
type prognozaLetve struct {
	u    upitPrognoze
	st   *models.Station
	izd  IzdanjeLetve
	sada time.Time // trenutak upita; prazno: vrh se ne označava kao prošao
}

// izdanjeZa čita ulaz, nalazi letvu i čita njezino izdanje
func (iz IzvoriPrognoze) izdanjeZa(ctx context.Context, alat string, ulaz json.RawMessage) (prognozaLetve, error) {
	p := prognozaLetve{sada: iz.sada()}
	if err := procitajUlaz(alat, ulaz, &p.u); err != nil {
		return p, err
	}
	sat, err := trenutakIli(p.u.IssuedAt, false, time.Time{})
	if err != nil {
		return p, err
	}
	if p.st, err = (IzvoriOcitanja{Letve: iz.Letve}).nadjiLetvu(ctx, p.u.Station); err != nil {
		return p, err
	}
	p.izd, err = iz.Prognoze.Izdanje(ctx, p.st.Code, sat)
	return p, err
}

// OdgovorPrognoze je odgovor alata get_forecast
type OdgovorPrognoze struct {
	Station          LetvaKratko  `json:"station"`
	Issue            IzdanjeJa    `json:"issue"`
	InIssue          bool         `json:"in_issue"`
	ComputesIn       string       `json:"computes_in,omitempty"`
	NotConnected     string       `json:"not_connected,omitempty"`
	NowLevelCm       *float64     `json:"now_level_cm,omitempty"`
	NowMeasuredAt    *time.Time   `json:"now_measured_at,omitempty"`
	ComputedNowCm    *float64     `json:"computed_now_cm,omitempty"`
	NowNotMeasured   string       `json:"now_not_measured,omitempty"`
	ComputedNowNote  string       `json:"computed_now_note,omitempty"`
	NowDeviceNote    string       `json:"now_device_note,omitempty"`
	NowFlowM3s       *float64     `json:"now_flow_m3s,omitempty"`
	Screen           []TerminJa   `json:"screen"`
	Days             []TerminJa   `json:"days_at_7h"`
	Peak             *TerminJa    `json:"peak,omitempty"`
	PeakBeyondReach  bool         `json:"peak_beyond_reach,omitempty"` // voda raste do kraja dosega, vrh je poslije
	HourlyChain      []TerminJa   `json:"hourly_chain"`
	ChainReachH      int          `json:"hourly_chain_reach_h"`
	ChainEndsAt      *time.Time   `json:"hourly_chain_ends_at,omitempty"` // dokle seže satni lanac, nije rok valjanosti
	DailyModel       []DanJa      `json:"daily_model"`
	Doubtful         []string     `json:"doubtful,omitempty"`
	Notes            []NapomenaJa `json:"notes,omitempty"`
	Variant          string       `json:"variant,omitempty"`
	Transferred      string       `json:"transferred,omitempty"`
	Choices          []InacicaJa  `json:"choices,omitempty"`
	RainInDailyModel string       `json:"rain_in_daily_model,omitempty"`
	WithoutForecast  []LetvaBezJa `json:"stations_without_forecast"`
	// ThresholdsInForecast: najviša gornja granica pojasa prema pragovima
	ThresholdsInForecast PragoviPrognozeJa  `json:"thresholds_in_forecast"`
	DeclaredDefense      ProglasenaObranaJa `json:"declared_defense"`
}

// IzdanjeJa je izdanje u odgovoru
type IzdanjeJa struct {
	IssuedAt      time.Time  `json:"issued_at"`
	ComputedAt    *time.Time `json:"computed_at,omitempty"`
	IssuedBy      string     `json:"issued_by,omitempty"`
	Received      bool       `json:"received_from_other_node"`
	Version       int        `json:"version,omitempty"`
	ModelFittedAt string     `json:"model_fitted_at,omitempty"`
	ModelAgeDays  *int       `json:"model_age_days,omitempty"`
	DisplayMode   string     `json:"display_mode,omitempty"`
	Stale         string     `json:"stale,omitempty"`
	UnreadNote    string     `json:"unread_note,omitempty"` // što se od izdanja ne da pročitati
}

// TerminJa je vrijednost prognoze u jednom satu, zaokružena kao na zaslonu
type TerminJa struct {
	Label   string    `json:"label"`
	At      time.Time `json:"at"`
	Hours   int       `json:"hours_from_issue"`
	LevelCm *float64  `json:"level_cm,omitempty"`
	Low     *float64  `json:"band_low_cm,omitempty"`  // pojas nesigurnosti, ne najniži
	High    *float64  `json:"band_high_cm,omitempty"` // pojas nesigurnosti, ne vrh
	FlowM3s *float64  `json:"flow_m3s,omitempty"`
	Model   string    `json:"model,omitempty"`
	// ThresholdReached je prag letve koji vrijednost doseže, nije proglašena obrana
	ThresholdReached string `json:"threshold_reached,omitempty"`
	// Passed: vrh vala je prije trenutka upita (samo uz peak)
	Passed bool `json:"passed,omitempty"`
}

// DanJa je dan dnevnog modela u odgovoru
type DanJa struct {
	Day     int       `json:"day_from_issue"`
	Ends    time.Time `json:"ends_at"`
	LevelCm *float64  `json:"level_cm"`
	Low     *float64  `json:"band_low_cm"`
	High    *float64  `json:"band_high_cm"`
	FlowM3s *float64  `json:"flow_m3s,omitempty"`
}

// NapomenaJa je napomena izdanja u odgovoru
type NapomenaJa struct {
	What     string `json:"what"`
	Doubtful string `json:"doubtful,omitempty"`
	Warning  bool   `json:"warning"`
}

// InacicaJa je izbor računa letve u odgovoru
type InacicaJa struct {
	Key     string `json:"key"`
	Variant int    `json:"variant"`
}

// LetvaBezJa je letva bez prognoze u odgovoru
type LetvaBezJa struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Why  string `json:"why"`
}

// getForecast: izdanje prognoze za letvu, kao stranica Prognoze
func (iz IzvoriPrognoze) getForecast(ctx context.Context, k Korisnik, ulaz json.RawMessage) (any, error) {
	p, err := iz.izdanjeZa(ctx, "get_forecast", ulaz)
	if err != nil {
		return nil, err
	}
	izd := p.izd
	out := OdgovorPrognoze{Station: letvaKratko(*p.st), Issue: izdanjeJa(izd.Izdanje), InIssue: izd.UIzdanju,
		ComputesIn: izd.Racuna, NotConnected: izd.Nepovezana, NowLevelCm: zaokruzeno(izd.SadaCm),
		NowMeasuredAt: uNasem(izd.SadaKad), ComputedNowCm: zaokruzeno(izd.SadaRacun), NowNotMeasured: izd.nijeIzmjereno(),
		ComputedNowNote: izd.racunIzKvara(), NowDeviceNote: izd.napomenaUredjaja(), NowFlowM3s: zaokruzenProtok(izd.SadaQ), Screen: p.zaslon(), Days: p.stupciDana(), Peak: p.vrh(),
		HourlyChain: p.satniLanac(), ChainReachH: doseg(izd.Satni), ChainEndsAt: krajLanca(izd), DailyModel: daniModela(izd.Dnevni),
		Doubtful: izd.Upitno, Notes: napomeneJa(izd.Napomene), Variant: izd.Rezerva, Transferred: izd.Preneseno,
		Choices: inaciceJa(izd.Inacice), RainInDailyModel: izd.KisaModela, WithoutForecast: bezPrognozeJa(izd.BezPrognoze),
		ThresholdsInForecast: p.pragoviPrognoze(), DeclaredDefense: iz.proglasenaObrana(ctx, k, *p.st)}
	if izd.UIzdanju && !izd.imaPrognozu() {
		// bez vrijednosti unaprijed nema ni upitnog ni pragova u prognozi
		out.Doubtful, out.Notes = nil, bezUpitnog(out.Notes)
		out.ThresholdsInForecast = PragoviPrognozeJa{Note: pragoviBezPrognoze}
		if izd.Nepovezana == "" {
			out.Notes = append(out.Notes, NapomenaJa{What: izd.razlogBezPrognoze(iz.imaTudu(ctx, p.st.Code, izd.Izdano))})
		}
		return out, nil
	}
	if out.Peak == nil {
		var napomena *NapomenaJa
		if out.PeakBeyondReach, napomena = p.krajDosega(); napomena != nil {
			out.Notes = append(out.Notes, *napomena)
		}
	}
	return out, nil
}

// izdanjeJa: izdanje u našem vremenu, sa starošću modela u danima do sata
// izdanja
func izdanjeJa(i Izdanje) IzdanjeJa {
	out := IzdanjeJa{IssuedAt: i.Izdano.In(models.Zagreb), IssuedBy: i.Izdavac, Received: i.Primljeno, Version: i.Verzija,
		ModelFittedAt: i.Model, DisplayMode: i.Nacin, Stale: i.Zastarjelo, UnreadNote: i.neprocitano()}
	if !i.Nastalo.IsZero() {
		n := i.Nastalo.In(models.Zagreb)
		out.ComputedAt = &n
	}
	if m, err := time.Parse(time.RFC3339, i.Model); err == nil {
		dana := int(i.Izdano.Sub(m).Hours() / 24)
		out.ModelAgeDays = &dana
	}
	return out
}

// neprocitano su rečenice o dijelovima izdanja koji se trenutačno ne daju
// pročitati; prazno kad je pročitano sve
func (i Izdanje) neprocitano() string {
	var s []string
	if i.DnevneNeprocitane {
		s = append(s, "Dnevne prognoze ovog izdanja trenutačno se ne daju pročitati, pa su vrijednosti samo iz satne prognoze.")
	}
	if i.UpozorenjaNeprocitana {
		s = append(s, "Upozorenja uz ovo izdanje trenutačno se ne daju pročitati, pa se ne vidi je li pri izdavanju sve radilo.")
	}
	if i.IzborNeprocitan {
		s = append(s, "Podaci o rezervama i kiši ovog izdanja trenutačno se ne daju pročitati, pa se ne vidi iz čega je što računato.")
	}
	return strings.Join(s, " ")
}

// uNasem je vrijeme u našem vremenu; nil ostaje nil
func uNasem(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	z := t.In(models.Zagreb)
	return &z
}

// nijeIzmjereno je rečenica uz computed_now_cm kad letva u satu izdanja nema
// mjerenja; prazno kad ga ima
func (izd IzdanjeLetve) nijeIzmjereno() string { return recenicaBezMjerenja(izd.BezMjerenja) }

// napomenaUredjaja kaže što je s mjernim uređajem kad je u now_level_cm
// mjerenje: koliko javlja kad se s ručnim ne slaže, i zašto ga prognoza ne
// uzima; prazno kad je s njim sve u redu
func (izd IzdanjeLetve) napomenaUredjaja() string {
	if izd.StanjeUredjaja == "" {
		return izd.UredjajNeSlaze
	}
	mjerenje := "zadnje dobro mjerenje"
	if izd.SadaRucno {
		mjerenje = "ručno očitanje"
	}
	s := izd.StanjeUredjaja + ", prognoza ga ne uzima, a now_level_cm je " + mjerenje
	if izd.UredjajNeSlaze != "" {
		return izd.UredjajNeSlaze + "; " + s
	}
	return s
}

// racunIzKvara je rečenica uz computed_now_cm kad broj nije račun iz
// uzvodnih letvi, nego dolazi od očitanja mjernog uređaja od kojeg prognoza
// polazi; prazno inače (recenicaRacunaIzKvara)
func (izd IzdanjeLetve) racunIzKvara() string {
	return recenicaRacunaIzKvara(izd.RacunIzKvara, izd.SadaRacun)
}

// recenicaRacunaIzKvara je rečenica computed_now_note za razlog polaska od
// očitanja mjernog uređaja i broj racun; prazno bez razloga ili broja. Ista
// je u get_forecast i na uzdužnom profilu.
func recenicaRacunaIzKvara(razlog string, racun *float64) string {
	if razlog == "" || racun == nil {
		return ""
	}
	if razlog == RazlogRazlikaRucno {
		return RecenicaRazlikaRucno + " Prognoza polazi od njega."
	}
	return "Ovaj broj nije izračunat iz letvi uzvodno, nego dolazi od očitanja mjernog uređaja, a ono nije mjerenje vode. " +
		"Prognoza polazi od njega: " + razlog + "."
}

// RazlogRazlikaRucno je razlog polaska od očitanja mjernog uređaja koje se
// od ručnog iz istog sata razlikuje više od 150 cm, a program kvar još nije
// prepoznao. Krivo može biti i ručno, pa RecenicaRazlikaRucno ne kaže da
// broj nije mjerenje vode.
const (
	RazlogRazlikaRucno   = "mjerni uređaj se ne slaže s ručnim očitanjem"
	RecenicaRazlikaRucno = "Ovaj broj dolazi od očitanja mjernog uređaja. Od ručnog se razlikuje više od 150 cm, pa provjeri oba."
)

// recenicaBezMjerenja je rečenica uz izračunati broj kad za sadašnji
// vodostaj nema mjerenja, s razlogom; prazno bez razloga. Broj ne zove
// izračunatim: kad lanac uzima kvar, to je baš očitanje mjernog uređaja.
func recenicaBezMjerenja(razlog string) string {
	if razlog == "" {
		return ""
	}
	return "Sadašnji vodostaj nije potvrđen mjerenjem: " + razlog +
		". Broj uz njega je onaj od kojeg prognoza polazi, a ne mjerenje vode."
}

// zaokruzeno je vodostaj kakav stoji na zaslonu (cijeli); nil ostaje nil.
// Protok se zaokružuje sa zaokruzenProtok.
func zaokruzeno(v *float64) *float64 {
	if v == nil {
		return nil
	}
	r := math.Round(*v)
	return &r
}

// satNiza je vrijednost niza u satu h od izdanja, kad je ima
func satNiza(n []SatNiza, h int) (SatNiza, bool) {
	if h < 0 || h >= len(n) || !n[h].Ima {
		return SatNiza{}, false
	}
	return n[h], true
}

// termin je vrijednost niza n u satu h od izdanja, sa stadijem po pragovima
// letve; ok je false kad je niz u tom satu nema
func (p prognozaLetve) termin(n []SatNiza, naslov string, h int) (TerminJa, bool) {
	t := TerminJa{Label: naslov, At: p.izd.Izdano.Add(time.Duration(h) * time.Hour).In(models.Zagreb), Hours: h}
	v, ok := satNiza(n, h)
	if ok {
		t.LevelCm, t.Low, t.High, t.Model = zaokruzeno(&v.Vrijednost), zaokruzeno(&v.Dolje), zaokruzeno(&v.Gore), v.Model
		t.ThresholdReached = pragPrognoze(p.st, v.Vrijednost)
	}
	return t, ok
}

// naZaslonu je vrijednost na zaslonu u satu h, s protokom gdje ga ima
func (p prognozaLetve) naZaslonu(naslov string, h int) TerminJa {
	t, _ := p.termin(p.izd.Zaslon, naslov, h)
	if q, ok := satNiza(p.izd.ZaslonQ, h); ok {
		t.FlowM3s = zaokruzenProtok(&q.Vrijednost)
	}
	return t
}

// pragPrognoze je prag letve koji zaokružena vrijednost doseže („prag redovne
// obrane”, isto pravilo kao boja ćelije na stranici); razini akumulacije
// pragovi ne pripadaju. Nije proglašena obrana: nju daje get_defense_status.
func pragPrognoze(st *models.Station, cm float64) string {
	if st.KotaNM {
		return ""
	}
	return pragStadija(st.CalculateDefensePhase(int(math.Round(cm))))
}

// zaslon su vrijednosti na zaslonu za 24, 48, 72 i 96 h
func (p prognozaLetve) zaslon() []TerminJa {
	out := make([]TerminJa, 0, len(dosezi))
	for _, h := range dosezi {
		out = append(out, p.naZaslonu(fmt.Sprintf("+%d h", h), h))
	}
	return out
}

// stupciDana su stupci dana stranice (7 h), do 6. dana
func (p prognozaLetve) stupciDana() []TerminJa {
	out := make([]TerminJa, 0, len(p.izd.Dani))
	for _, d := range p.izd.Dani {
		out = append(out, p.naZaslonu(d.Naslov, int(d.Kad.Sub(p.izd.Izdano).Hours())))
	}
	return out
}

// vrh je najviša vrijednost na zaslonu kad je viša od sadašnje i kad poslije
// nje voda pada: val koji prolazi unutar dosega. Kad niz raste do kraja,
// vrha nema.
func (p prognozaLetve) vrh() *TerminJa {
	n := p.izd.Zaslon
	vrh, zadnji := najvisiSat(n)
	if vrh < 0 || n[zadnji].Vrijednost >= n[vrh].Vrijednost || p.izd.SadaCm != nil && n[vrh].Vrijednost <= *p.izd.SadaCm {
		return nil
	}
	t := p.naZaslonu("vrh", vrh)
	if !p.sada.IsZero() && t.At.Before(p.sada) {
		// Ispit 5. 12. 2026.: vrh iz staroga izdanja napisan je kao predviđen.
		// Stranica ne skriva termine koji su prošli, pa ni vrh ne nestaje.
		t.Label, t.Passed = "vrh je prošao", true
	}
	return &t
}

// najvisiSat je sat prve najviše vrijednosti niza i zadnji sat s vrijednošću;
// −1 kad niz nema vrijednosti
func najvisiSat(n []SatNiza) (vrh, zadnji int) {
	vrh, zadnji = -1, -1
	for h, v := range n {
		if !v.Ima {
			continue
		}
		if vrh < 0 || v.Vrijednost > n[vrh].Vrijednost {
			vrh = h
		}
		zadnji = h
	}
	return vrh, zadnji
}

// satniLanac su vrijednosti satnog lanca za 24, 48, 72 i 96 h, dokle seže
func (p prognozaLetve) satniLanac() []TerminJa {
	out := []TerminJa{}
	for _, h := range dosezi {
		if t, ok := p.termin(p.izd.Satni, fmt.Sprintf("+%d h", h), h); ok {
			out = append(out, t)
		}
	}
	return out
}

// doseg je zadnji sat niza s vrijednošću; 0 bez nje
func doseg(n []SatNiza) int {
	_, zadnji := najvisiSat(n)
	return max(zadnji, 0)
}

// krajLanca je trenutak do kojeg seže satni lanac (izdanje + doseg); nil
// bez satnog lanca. Ispit 5. 12. 2026.: doseg je pročitan kao „vrijedi do”.
func krajLanca(izd IzdanjeLetve) *time.Time {
	h := doseg(izd.Satni)
	if h == 0 {
		return nil
	}
	t := izd.Izdano.Add(time.Duration(h) * time.Hour).In(models.Zagreb)
	return &t
}

func daniModela(dani []DanModela) []DanJa {
	out := make([]DanJa, 0, len(dani))
	for _, d := range dani {
		out = append(out, DanJa{Day: d.Dan, Ends: d.Kraj.In(models.Zagreb), LevelCm: zaokruzeno(&d.Vrijednost),
			Low: zaokruzeno(&d.Dolje), High: zaokruzeno(&d.Gore), FlowM3s: zaokruzenProtok(d.Q)})
	}
	return out
}

// bezUpitnog su napomene bez rečenica o upitnoj prognozi; napomena koja
// je imala samo to ispada
func bezUpitnog(n []NapomenaJa) []NapomenaJa {
	out := n[:0]
	for _, x := range n {
		if x.Doubtful = ""; x.What != "" {
			out = append(out, x)
		}
	}
	return out
}

func napomeneJa(n []Napomena) []NapomenaJa {
	out := make([]NapomenaJa, 0, len(n))
	for _, x := range n {
		out = append(out, NapomenaJa{What: x.Sto, Doubtful: x.Upitno, Warning: x.Upozorenje})
	}
	return out
}

func inaciceJa(n []Inacica) []InacicaJa {
	out := make([]InacicaJa, 0, len(n))
	for _, x := range n {
		out = append(out, InacicaJa{Key: x.Kljuc, Variant: x.Inacica})
	}
	return out
}

func bezPrognozeJa(n []LetvaBezPrognoze) []LetvaBezJa {
	out := make([]LetvaBezJa, 0, len(n))
	for _, x := range n {
		out = append(out, LetvaBezJa{Code: x.Letva, Name: x.Ime, Why: x.Zasto})
	}
	return out
}
