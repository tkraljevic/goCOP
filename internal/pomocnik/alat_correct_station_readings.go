package pomocnik

// Ispravak preuzetih očitanja (Odluke (10. 12. 2026.)): globalni
// administrator kroz /mcp uklanja, zamjenjuje ili briše vodostaj ili protok
// preuzetih očitanja letava u razdoblju, ili vraća ono što je ispravak
// promijenio. Ručna očitanja alat ne dira. Prvi poziv vraća prijedlog s
// brojem očitanja po letvi i primjerima staro → novo, a tek potvrda upisuje.
// Stara vrijednost ostaje kao trag, pa se ispravak može vratiti radnjom
// restore. Upis ide verzijom, pa ga razmjena nosi na sva računala.

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// IspravakPreuzetih je ispravak preuzetih očitanja u bazi
// (repository.ReadingRepository)
type IspravakPreuzetih interface {
	PlanIspravka(ctx context.Context, isp repository.IspravakOcitanja, podrijetla []string) ([]repository.StavkaIspravka, []repository.BrojIspravka, error)
	IspraviPreuzeta(ctx context.Context, isp repository.IspravakOcitanja, stavke []repository.StavkaIspravka, oznaka string, sada time.Time) error
	PlanVracanja(ctx context.Context, letve []repository.LetvaIspravka, od, do time.Time, protok bool, oznaka string) ([]repository.StavkaVracanja, []repository.BrojVracanja, error)
	Vrati(ctx context.Context, stavke []repository.StavkaVracanja, sada time.Time) error
}

const imeIspravkaOcitanja = "correct_station_readings"

// Granice ulaza i prijedloga (Odluke (10. 12. 2026.))
const (
	najviseLetavaIspravka   = 20
	najviseDanaIspravka     = 366
	najviseBajtovaDanubeHIS = 4 << 20
	najviseTocakaNiza       = 10000
	najviseUPotvrdi         = 20000
	primjeraPoLetvi         = 20
)

// Veličine i radnja vraćanja, kako ih piše model
const (
	velicinaVodostaj = "level"
	velicinaProtok   = "flow"
	radnjaVrati      = "restore"
)

// tockaNiza je vrijednost drugog izvora za jedan trenutak
type tockaNiza struct {
	Time  string   `json:"time"`
	Value *float64 `json:"value"`
}

// ulazIspravkaOcitanja je ulaz alata correct_station_readings
type ulazIspravkaOcitanja struct {
	Stations   []string    `json:"stations"`
	From       string      `json:"from"`
	To         string      `json:"to"`
	Quantity   string      `json:"quantity"`
	Action     string      `json:"action"`
	Condition  string      `json:"condition"`
	Min        *float64    `json:"min"`
	Max        *float64    `json:"max"`
	Threshold  *float64    `json:"threshold"`
	DanubeHIS  string      `json:"danubehis_csv"`
	Series     []tockaNiza `json:"series"`
	Correction string      `json:"correction"`
	ShowValues bool        `json:"show_values"`
	PotvrdaUpisa
}

// zahtjevIspravka je provjeren ulaz: što se ispravlja, ili što se vraća
type zahtjevIspravka struct {
	isp         repository.IspravakOcitanja
	vracanje    bool
	oznaka      string // ispravak koji se vraća; prazno: svi u razdoblju
	primjeri    bool
	izDanubeHIS bool
}

func alatCorrectStationReadings(iz IzvoriUpisa) Alat {
	return Alat{
		Ime: imeIspravkaOcitanja,
		Opis: "Ispravlja preuzeta očitanja letava (samo globalni administrator): uklanja očitanje, zamjenjuje ili briše " +
			"vodostaj ili protok u razdoblju, ili vraća ono što je ispravak promijenio. Ručna očitanja ne dira. Prvi poziv " +
			"ništa ne upisuje, nego vraća prijedlog s brojem očitanja po letvi i primjerima staro → novo; pokaži ga " +
			"korisniku, a tek kad potvrdi, pozovi alat s proposal i confirm=true. Stara vrijednost ostaje kao trag, pa se " +
			"ispravak vraća radnjom restore. Kad se isti trenutak ispravi drugi put, trag ostaje od prvog ispravka: restore " +
			"tada vraća izvorno preuzetu vrijednost, a restore uz oznaku drugog ispravka ne nađe ništa.",
		Modul:  models.ModuleReadings,
		Upis:   true,
		Ucinak: UpisMijenja,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"stations":{"type":"array","items":{"type":"string"},"description":"Šifre, imena ili identifikatori letava, najviše 20."},` +
			`"from":{"type":"string","description":"Početak, YYYY-MM-DD ili YYYY-MM-DDTHH:MM (naše vrijeme)."},` +
			`"to":{"type":"string","description":"Kraj, uključivo, u istom obliku; najviše 366 dana od početka."},` +
			`"quantity":{"type":"string","enum":["level","flow"],"description":"level je vodostaj (cm), flow protok (m³/s)."},` +
			`"action":{"type":"string","enum":["remove","replace","clear","restore"],"description":"remove ukloni vodostaj ili protok (očitanje bez ičeg drugog odlazi; samo za očitanja starija od 3 dana), replace zamijeni vrijednošću drugog izvora, clear obriši samo protok, restore vrati ono što je ispravak promijenio."},` +
			`"condition":{"type":"string","enum":["out_of_range","all","differs_from"],"description":"Koja očitanja: izvan raspona min–max, sva, ili ona koja se od drugog izvora razlikuju više od threshold. Uz restore se ne šalje."},` +
			`"min":{"type":"number","description":"Uz out_of_range: najmanja ispravna vrijednost."},` +
			`"max":{"type":"number","description":"Uz out_of_range: najveća ispravna vrijednost."},` +
			`"threshold":{"type":"number","description":"Uz differs_from: dopuštena razlika od drugog izvora."},` +
			`"danubehis_csv":{"type":"string","description":"Drugi izvor za protok: tekst Results.csv s DanubeHIS-a (stupci Station code, Time (UTC), Q), najviše 4 MB. Mijenja se samo krivo pročitan protok."},` +
			`"series":{"type":"array","items":{"type":"object","properties":{"time":{"type":"string"},"value":{"type":"number"}},"required":["time","value"]},"description":"Drugi izvor: niz vrijednosti po trenutku (naše vrijeme ili s pomakom), najviše 10.000; trenutak mora biti isti kao trenutak očitanja."},` +
			`"correction":{"type":"string","description":"Uz restore: oznaka ispravka koji se vraća (proposal iz potvrde). Bez nje vraćaju se svi ispravci u razdoblju."},` +
			`"show_values":{"type":"boolean","description":"Uz protok: pokaži i primjere staro → novo. Uz vodostaj se primjeri pokazuju uvijek."},` +
			SvojstvaPotvrde + `},"additionalProperties":false}`),
		Izvedi: func(ctx context.Context, k Korisnik, ulaz json.RawMessage) (any, error) {
			var u ulazIspravkaOcitanja
			if err := json.Unmarshal(ulaz, &u); err != nil {
				return nil, upitaZbog(err, "Ulaz alata %s nije ispravan: %v.", imeIspravkaOcitanja, err)
			}
			potvrda, err := u.Potvrda()
			if err != nil {
				return nil, err
			}
			if err := samoGlobalni(k); err != nil {
				return nil, err
			}
			if potvrda {
				return iz.upisiIspravak(ctx, k, u.Proposal)
			}
			return iz.predloziIspravak(ctx, k, u)
		},
	}
}

// samoGlobalni: ispravak preuzetih očitanja smije samo globalni administrator
func samoGlobalni(k Korisnik) error {
	if k.Perms == nil || !k.Perms.IsGlobalAdmin {
		return upita("Preuzeta očitanja ispravlja samo globalni administrator, pa ništa nije predloženo ni upisano. " +
			"Reci to korisniku.")
	}
	return nil
}

// zahtjevIzUlaza provjerava ulaz i slaže zahtjev; sada je sat prijedloga
func (iz IzvoriUpisa) zahtjevIzUlaza(ctx context.Context, u ulazIspravkaOcitanja, sada time.Time) (zahtjevIspravka, error) {
	z := zahtjevIspravka{vracanje: u.Action == radnjaVrati, oznaka: strings.TrimSpace(u.Correction),
		primjeri: u.Quantity == velicinaVodostaj || u.ShowValues}
	if err := provjeriRadnju(u); err != nil {
		return z, err
	}
	od, do, err := razdobljeIspravka(u, sada)
	if err != nil {
		return z, err
	}
	letve, err := iz.letveIspravka(ctx, u.Stations)
	if err != nil {
		return z, err
	}
	z.isp = repository.IspravakOcitanja{Letve: letve, Od: od, Do: do, Protok: u.Quantity == velicinaProtok,
		Radnja: u.Action, Uvjet: u.Condition, Najmanje: u.Min, Najvise: u.Max}
	if z.vracanje {
		return z, nil
	}
	if u.Threshold != nil {
		z.isp.Razlika = *u.Threshold
	}
	z.isp.Izvor, z.izDanubeHIS, err = izvorIspravka(u)
	z.isp.SamoKrivi = z.izDanubeHIS
	return z, err
}

// provjeriRadnju: veličina, radnja i uvjet idu zajedno
func provjeriRadnju(u ulazIspravkaOcitanja) error {
	if u.Quantity != velicinaVodostaj && u.Quantity != velicinaProtok {
		return upita("quantity mora biti level (vodostaj) ili flow (protok).")
	}
	switch u.Action {
	case radnjaVrati:
		return provjeriVracanje(u)
	case repository.RadnjaIsprazni:
		if u.Quantity != velicinaProtok {
			return upita("clear briše samo protok. Vodostaj se uklanja radnjom remove ili zamjenjuje radnjom replace.")
		}
	case repository.RadnjaUkloni, repository.RadnjaZamijeni:
	default:
		return upita("action mora biti remove, replace, clear ili restore.")
	}
	return provjeriUvjet(u)
}

// provjeriVracanje: vraćanje ne traži ni uvjet ni drugi izvor
func provjeriVracanje(u ulazIspravkaOcitanja) error {
	if u.Condition != "" || u.Min != nil || u.Max != nil || u.Threshold != nil || u.DanubeHIS != "" || len(u.Series) > 0 {
		return upita("restore vraća ono što je ispravak promijenio; ne šalje se uz uvjet ni uz drugi izvor. " +
			"Pošalji samo letve, razdoblje, quantity i po želji correction.")
	}
	return nil
}

// provjeriUvjet: uvjet ima svoje granice, a zamjena drugi izvor
func provjeriUvjet(u ulazIspravkaOcitanja) error {
	if u.Correction != "" {
		return upita("correction se šalje samo uz restore.")
	}
	if err := provjeriGraniceUvjeta(u); err != nil {
		return err
	}
	if u.Action == repository.RadnjaZamijeni && !imaDrugiIzvor(u) {
		return upita("replace traži drugi izvor: danubehis_csv (samo za protok) ili series.")
	}
	return nil
}

// provjeriGraniceUvjeta: out_of_range traži raspon, differs_from prag i
// drugi izvor
func provjeriGraniceUvjeta(u ulazIspravkaOcitanja) error {
	switch u.Condition {
	case repository.UvjetSve:
		return nil
	case repository.UvjetIzvan:
		return provjeriRaspon(u.Min, u.Max)
	case repository.UvjetRazlika:
		if u.Threshold == nil || *u.Threshold < 0 || !imaDrugiIzvor(u) {
			return upita("Uz differs_from pošalji threshold (0 ili više) i drugi izvor: danubehis_csv ili series.")
		}
		return nil
	}
	return upita("condition mora biti out_of_range, all ili differs_from.")
}

// provjeriRaspon: barem jedna granica, a uz obje najmanja ispod najveće
func provjeriRaspon(najmanje, najvise *float64) error {
	switch {
	case najmanje == nil && najvise == nil:
		return upita("Uz out_of_range pošalji min, max ili oboje.")
	case najmanje != nil && najvise != nil && *najmanje >= *najvise:
		return upita("min mora biti manji od max.")
	}
	return nil
}

// imaDrugiIzvor: poslan je DanubeHIS ili niz
func imaDrugiIzvor(u ulazIspravkaOcitanja) bool {
	return strings.TrimSpace(u.DanubeHIS) != "" || len(u.Series) > 0
}

// razdobljeIspravka čita razdoblje i provjerava granice; uklanjanje samo
// za očitanja starija od repository.KvarNajmanjeDana, jer bi ih
// preuzimanje inače vratilo
func razdobljeIspravka(u ulazIspravkaOcitanja, sada time.Time) (time.Time, time.Time, error) {
	od, err := procitajTrenutak(u.From, false)
	if err != nil {
		return od, od, err
	}
	do, err := procitajTrenutak(u.To, true)
	if err != nil {
		return od, do, err
	}
	switch {
	case !do.After(od):
		return od, do, upita("Kraj razdoblja (to) mora biti nakon početka (from).")
	case do.Sub(od) > najviseDanaIspravka*24*time.Hour:
		return od, do, upita("Razdoblje ispravka ima najviše %d dana. Podijeli ga na više ispravaka.", najviseDanaIspravka)
	case u.Action == repository.RadnjaUkloni && do.After(sada.AddDate(0, 0, -repository.KvarNajmanjeDana)):
		return od, do, upita("remove smije samo očitanja starija od %d dana, jer bi ih preuzimanje inače vratilo. "+
			"Pomakni kraj razdoblja (to) na %s ili ranije.", repository.KvarNajmanjeDana,
			sada.AddDate(0, 0, -repository.KvarNajmanjeDana).In(models.Zagreb).Format("2006-01-02T15:04"))
	}
	return od, do, nil
}

// letveIspravka su letve iz registra, svaka jednom
func (iz IzvoriUpisa) letveIspravka(ctx context.Context, oznake []string) ([]repository.LetvaIspravka, error) {
	if len(oznake) == 0 || len(oznake) > najviseLetavaIspravka {
		return nil, upita("Pošalji od 1 do %d letava u stations.", najviseLetavaIspravka)
	}
	var out []repository.LetvaIspravka
	vec := map[string]bool{}
	for _, o := range oznake {
		st, err := IzvoriOcitanja{Letve: iz.Letve}.letvaPoOznaci(ctx, strings.TrimSpace(o))
		if errors.Is(err, ErrNemaLetve) {
			return nil, upitaZbog(err, "Letve „%s” nema u registru. Nađi je alatom list_stations pa pozovi ponovno.", o)
		}
		if err != nil {
			return nil, err
		}
		if !vec[st.ID.String()] {
			vec[st.ID.String()] = true
			out = append(out, repository.LetvaIspravka{ID: st.ID.String(), Sifra: st.Code})
		}
	}
	return out, nil
}

// izvorIspravka su vrijednosti drugog izvora po trenutku (unix); drugi
// rezultat kaže jesu li s DanubeHIS-a
func izvorIspravka(u ulazIspravkaOcitanja) (map[int64]float64, bool, error) {
	csv := strings.TrimSpace(u.DanubeHIS)
	switch {
	case csv != "" && len(u.Series) > 0:
		return nil, false, upita("Pošalji samo jedan drugi izvor: danubehis_csv ili series.")
	case csv != "" && u.Quantity != velicinaProtok:
		return nil, false, upita("danubehis_csv nosi samo protok; za vodostaj pošalji series.")
	case len(u.DanubeHIS) > najviseBajtovaDanubeHIS:
		return nil, false, upita("danubehis_csv ima najviše 4 MB. Podijeli razdoblje.")
	case csv != "":
		q, err := javnivodostaji.CitajCSVProtokDanubeHIS(strings.NewReader(csv))
		if err != nil {
			return nil, false, upitaZbog(err, "danubehis_csv se ne da pročitati: %v. Pošalji cijeli Results.csv s DanubeHIS-a.", err)
		}
		return q, true, nil
	}
	niz, err := citajNiz(u.Series)
	return niz, false, err
}

// citajNiz čita niz vrijednosti po trenutku
func citajNiz(niz []tockaNiza) (map[int64]float64, error) {
	if len(niz) > najviseTocakaNiza {
		return nil, upita("series ima najviše %d vrijednosti. Podijeli razdoblje.", najviseTocakaNiza)
	}
	out := make(map[int64]float64, len(niz))
	for i, t := range niz {
		kad, err := procitajTrenutak(t.Time, false)
		if err != nil {
			return nil, err
		}
		if t.Value == nil || math.IsNaN(*t.Value) || math.IsInf(*t.Value, 0) {
			return nil, upita("series[%d] nema broj u value.", i)
		}
		out[kad.Unix()] = *t.Value
	}
	return out, nil
}
