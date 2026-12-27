package models

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Raspon u kojem očitanje ima smisla. Isti je za svaki put kojim očitanje
// ulazi u program: ručni upis i izmjenu, lijepljenje, satno preuzimanje s
// javnih stranica i telemetrije (s rezervnim izvorima), uvoz iz BP16 i uvoz
// tablice centra (Odluke (8. 10. 2026.), pitanje 21). Vrijednost izvan
// raspona nije mjerenje nego kvar mjerila ili zabuna u upisu, pa se ne
// upisuje: ručni upis je odbija s porukom, a ostali putovi je odbace,
// prebroje i pokažu na stranici letve.
const (
	VodostajNajmanjeCm = -500
	VodostajNajviseCm  = 3000
	// Letva akumulacije HEP-a ne vodi vodostaj nego kotu vodnog lica u cm
	// n. m. (Varaždin 19 089 je 190,89 m n. m.). Njoj ovaj raspon, isti kao u
	// arhivi, zamjenjuje raspon vodostaja na svim putovima upisa.
	KotaNajmanjeCm       = 5000
	KotaNajviseCm        = 40000
	TemperaturaNajmanjeC = -5.0
	TemperaturaNajviseC  = 45.0
	// Ista granica vrijedi i pri gradnji arhive
	ProtokNajviseM3s = 20000.0
	// Kiša s kišomjera uz letvu za jedan dan; najviše dnevne oborine u
	// Hrvatskoj su oko polovice toga.
	KisaNajviseMm = 300.0
	// Očitanje smije biti najviše sat unaprijed (razlika satova između
	// računala i izvora) i ne prije 1900.
	OcitanjeNajviseUnaprijed = time.Hour
	OcitanjeNajranijaGodina  = 1900
)

// LetveAkumulacijaHEP su šifre triju letvi akumulacija HEP-a uz brane na
// Dravi. One po odluci vode kotu u cm n. m. (Odluke (8. 10. 2026.), pitanje
// 21), pa oznaku kote imaju po šifri, a ne samo po polju letve: polje može
// skinuti novija verzija letve s čvora koji ga ne poznaje.
var LetveAkumulacijaHEP = []string{"gvb-he-varazdin", "gvb-he-cakovec", "gvb-he-dubrava"}

// JeLetvaAkumulacijeHEP javlja je li šifra jedne od letvi akumulacija HEP-a
func JeLetvaAkumulacijeHEP(sifra string) bool { return slices.Contains(LetveAkumulacijaHEP, sifra) }

// Polja očitanja koja provjera raspona imenuje
const (
	PoljeVodostaj    = "vodostaj"
	PoljeNizvodni    = "nizvodni vodostaj"
	PoljeKota        = "kota"
	PoljeTemperatura = "temperatura"
	PoljeProtok      = "protok"
	PoljeKisa        = "oborina"
	PoljeVrijeme     = "vrijeme"
)

// IzvanRaspona je jedna vrijednost očitanja izvan raspona: koje polje i
// vrijednost s jedinicom za prikaz. Kao greška nosi poruku ručnog upisa.
type IzvanRaspona struct {
	Polje  string
	Opis   string // npr. „−1102 cm”
	poruka string
}

func (i IzvanRaspona) Error() string { return i.poruka }

// RasponVodostaja vraća granice vrijednosti letve u cm: vodostaj ili, za
// letvu akumulacije, kotu vodnog lica u cm n. m.
func RasponVodostaja(kota bool) (int, int) {
	if kota {
		return KotaNajmanjeCm, KotaNajviseCm
	}
	return VodostajNajmanjeCm, VodostajNajviseCm
}

// VodostajURasponu javlja je li vrijednost u cm unutar raspona letve.
// Prima broj s pomičnim zarezom, da se i broj prevelik za cijeli (iz
// datoteke) usporedi bez pretvaranja koje ovisi o platformi.
func VodostajURasponu(v float64, kota bool) bool {
	od, do := RasponVodostaja(kota)
	return v >= float64(od) && v <= float64(do)
}

// VrijemeIzvanRaspona javlja je li trenutak očitanja nemoguć: više od sat
// unaprijed ili prije 1900. Nil kad je vrijeme moguće.
func VrijemeIzvanRaspona(kad, sada time.Time) *IzvanRaspona {
	switch {
	case kad.After(sada.Add(OcitanjeNajviseUnaprijed)):
		return &IzvanRaspona{Polje: PoljeVrijeme, Opis: opisVremena(kad), poruka: "vrijeme očitanja ne može biti u budućnosti"}
	case kad.Year() < OcitanjeNajranijaGodina:
		return &IzvanRaspona{Polje: PoljeVrijeme, Opis: opisVremena(kad), poruka: "vrijeme očitanja nije vjerojatno"}
	}
	return nil
}

// VrijednostiIzvanRaspona vraća vrijednosti očitanja izvan raspona, redom
// vodostaj (ili kota), nizvodni vodostaj, temperatura i protok. Prazno kad
// su sve moguće.
func VrijednostiIzvanRaspona(rd Reading, kota bool) []IzvanRaspona {
	var out []IzvanRaspona
	for _, o := range []*IzvanRaspona{
		razinaIzvan(poljeRazine(kota), rd.LevelCm, kota),
		razinaIzvan(PoljeNizvodni, rd.Level2Cm, kota),
		temperaturaIzvan(rd.TempC),
		protokIzvan(rd.FlowM3s),
		kisaIzvan(rd.RainMm),
	} {
		if o != nil {
			out = append(out, *o)
		}
	}
	return out
}

// IzvanRasponaOcitanja vraća sve što je u očitanju izvan raspona. Kad je
// izvan raspona vrijeme, ostalo se ne gleda: cijelo očitanje otpada.
func IzvanRasponaOcitanja(rd Reading, kota bool, sada time.Time) []IzvanRaspona {
	if o := VrijemeIzvanRaspona(rd.MeasuredAt, sada); o != nil {
		return []IzvanRaspona{*o}
	}
	return VrijednostiIzvanRaspona(rd, kota)
}

// OcistiOcitanje je provjera raspona za putove bez čovjeka koji bi grešku
// ispravio (preuzimanje, uvoz). Vraća odbačeno i smije li se očitanje
// upisati.
//
// Kad je izvan raspona vrijeme ili razina (vodostaj, nizvodni vodostaj,
// kota), očitanje otpada cijelo, kao u ručnom upisu, i ostaje netaknuto:
// sve mu vrijednosti pripadaju nemogućem trenutku ili krivom zapisu (protok
// koji izvor računa iz vodostaja), a sat mora ostati slobodan za rezervni
// izvor i ispravak. Uvoz iz BP16 nemoguć vodostaj makne prije ove provjere,
// jer se ta evidencija gasi i ispravka više neće biti. Kad je izvan
// raspona samo temperatura ili protok, iz očitanja se uklanja samo ta
// vrijednost, jer pokvaren termometar ne smije odnijeti dobar vodostaj;
// očitanje se tada ne upisuje kad ne nosi više ništa od onoga što prima
// ručni upis (vrijednost, napomena, stanje objekta, zapornica) ni sate rada
// agregata.
func OcistiOcitanje(rd *Reading, kota bool, sada time.Time) ([]IzvanRaspona, bool) {
	izvan := IzvanRasponaOcitanja(*rd, kota, sada)
	if len(izvan) == 0 {
		return nil, true
	}
	if slices.ContainsFunc(izvan, odbacujeCijelo) {
		return izvan, false
	}
	for _, o := range izvan {
		ukloniVrijednost(rd, o.Polje)
	}
	return izvan, rd.ImaSadrzaj() || rd.HasAgHours()
}

// odbacujeCijelo javlja odbacuje li vrijednost izvan raspona cijelo
// očitanje: vrijeme i razina da, temperatura i protok ne
func odbacujeCijelo(o IzvanRaspona) bool {
	return o.Polje != PoljeTemperatura && o.Polje != PoljeProtok && o.Polje != PoljeKisa
}

// ukloniVrijednost briše iz očitanja odbačenu temperaturu ili protok i ono
// što o njima govori (bilješka uz temperaturu, način i bilješka uz protok)
func ukloniVrijednost(rd *Reading, polje string) {
	if polje == PoljeTemperatura {
		rd.TempC, rd.TempNote = nil, ""
		return
	}
	if polje == PoljeKisa {
		rd.RainMm = nil
		return
	}
	rd.FlowM3s, rd.FlowMethod, rd.FlowNote = nil, "", ""
}

// ImaSadrzaj javlja nosi li očitanje išta što prima ručni upis: bar jednu
// vrijednost, napomenu (zašto nije očitano), stanje objekta ili zapornicu
func (r Reading) ImaSadrzaj() bool {
	return r.HasAnyValue() || strings.TrimSpace(r.Note) != "" || r.StructureState != "" || r.Gate != ""
}

func poljeRazine(kota bool) string {
	if kota {
		return PoljeKota
	}
	return PoljeVodostaj
}

func razinaIzvan(polje string, v *int, kota bool) *IzvanRaspona {
	if v == nil || VodostajURasponu(float64(*v), kota) {
		return nil
	}
	if polje == PoljeKota {
		return &IzvanRaspona{Polje: polje, Opis: cijeliHR(*v) + " cm n. m.",
			poruka: fmt.Sprintf("kota %s cm n. m. je izvan raspona: program prima od %s do %s cm n. m. Provjeri broj.", cijeliHR(*v), cijeliHR(KotaNajmanjeCm), tisuceHR(KotaNajviseCm))}
	}
	opis := cijeliHR(*v) + " cm"
	if polje == PoljeNizvodni {
		opis += " nizvodno"
	}
	return &IzvanRaspona{Polje: polje, Opis: opis, poruka: fmt.Sprintf("vodostaj %s cm je izvan raspona: program prima od %s do %s cm. Provjeri broj.", cijeliHR(*v), cijeliHR(VodostajNajmanjeCm), cijeliHR(VodostajNajviseCm))}
}

// uvjeti su obrnuti da i NaN (koji nije ni manji ni veći) padne
func temperaturaIzvan(v *float64) *IzvanRaspona {
	if v == nil || (*v >= TemperaturaNajmanjeC && *v <= TemperaturaNajviseC) {
		return nil
	}
	return &IzvanRaspona{Polje: PoljeTemperatura, Opis: "temperatura " + decimalniHR(*v) + " °C",
		poruka: fmt.Sprintf("temperatura vode %s °C je izvan raspona: program prima od %s do %s °C. Provjeri broj.", decimalniHR(*v), cijeliHR(int(TemperaturaNajmanjeC)), cijeliHR(int(TemperaturaNajviseC)))}
}

func protokIzvan(v *float64) *IzvanRaspona {
	if v == nil || (*v >= 0 && *v <= ProtokNajviseM3s) {
		return nil
	}
	return &IzvanRaspona{Polje: PoljeProtok, Opis: "protok " + decimalniHR(*v) + " m³/s",
		poruka: fmt.Sprintf("protok %s m³/s je izvan raspona: program prima od 0 do %s m³/s. Provjeri broj.", decimalniHR(*v), tisuceHR(int(ProtokNajviseM3s)))}
}

func kisaIzvan(v *float64) *IzvanRaspona {
	if v == nil || (*v >= 0 && *v <= KisaNajviseMm) {
		return nil
	}
	return &IzvanRaspona{Polje: PoljeKisa, Opis: "oborina " + decimalniHR(*v) + " mm",
		poruka: fmt.Sprintf("oborina %s mm je izvan raspona: program prima od 0 do %s mm. Provjeri broj.", decimalniHR(*v), cijeliHR(int(KisaNajviseMm)))}
}

func opisVremena(kad time.Time) string {
	return "vrijeme " + kad.In(Zagreb).Format("2. 1. 2006. 15:04")
}

// cijeliHR piše cijeli broj s pravim znakom minus, kako se piše u tekstu
func cijeliHR(v int) string { return strings.Replace(strconv.Itoa(v), "-", "−", 1) }

// tisuceHR piše velik cijeli broj s razmakom među tisućicama, kako stoji u
// Pomoći („20 000”, „40 000”)
func tisuceHR(v int) string {
	s := strconv.Itoa(v)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + " " + s[i:]
	}
	return s
}

// decimalniHR piše broj na jednu decimalu s decimalnim zarezom
func decimalniHR(v float64) string {
	return strings.Replace(strings.Replace(strconv.FormatFloat(v, 'f', 1, 64), ".", ",", 1), "-", "−", 1)
}

// OdbacenaVrijednost je zapis o vrijednosti koja nije upisana jer je izvan
// raspona. Nije očitanje, nego trag da mjerilo ili zapis nije ispravan.
// Putuje razmjenom kao i očitanja letve, jer preuzima samo jedan čvor, a
// broj se mora vidjeti na svakom koji letvu prati.
type OdbacenaVrijednost struct {
	ID          string    `json:"id"`          // izveden iz letve, trenutka, polja i izvora: isti na svakom čvoru
	Letva       string    `json:"letva"`       // ključ letve (GaugeKey)
	Kad         time.Time `json:"kad"`         // trenutak očitanja kako ga je izvor javio
	Polje       string    `json:"polje"`       // Polje*
	Opis        string    `json:"opis"`        // vrijednost s jedinicom
	Izvor       string    `json:"izvor"`       // podrijetlo očitanja (Origin)
	Zabiljezeno time.Time `json:"zabiljezeno"` // kad ju je čvor odbacio
	// Vrijednost, Ispravak i Ocitanje ima samo trag ispravka preuzetih
	// očitanja (PoljeIspravak*): stara vrijednost kao broj, oznaka potvrde i
	// očitanje, da se ispravak može vratiti. Stariji program ih ne zna, ali
	// ih razmjenom čuva i prosljeđuje.
	Vrijednost *float64 `json:"vrijednost,omitempty"`
	Ispravak   string   `json:"ispravak,omitempty"`
	Ocitanje   string   `json:"ocitanje,omitempty"`
	// SirovoCm, samo uz trag ispravka vodostaja, je vrijednost mjernog uređaja
	// prije ispravka: očitanje je poslije njega nema, a vraća se zajedno sa
	// starim vodostajem. Vraceno kaže da je vodostaj vraćen, pa očitanje opet
	// vrijedi kao preuzeto.
	SirovoCm *int `json:"sirovo_cm,omitempty"`
	Vraceno  bool `json:"vraceno,omitempty"`
	// Upisano, samo uz trag ispravka vodostaja koji nije vraćen, je ono što je
	// čovjek upisao. Stoji samo u knjizi: kad izmjenu prepiše računalo koje je
	// još nije primilo, vrati se odavde. Nema ga trag starijeg programa ni
	// trag očitanja koje je ispravak obrisao.
	Upisano *UpisaniVodostaj `json:"upisano,omitempty"`
}

// UpisaniVodostaj je vodostaj koji je čovjek upisao umjesto preuzetog; bez
// broja kad ga je maknuo.
type UpisaniVodostaj struct {
	Cm *int `json:"cm,omitempty"`
}

// OdbaceneVrijednosti pretvara ono što je provjera odbacila u zapise za
// stranicu letve
func OdbaceneVrijednosti(rd Reading, izvan []IzvanRaspona) []OdbacenaVrijednost {
	out := make([]OdbacenaVrijednost, 0, len(izvan))
	for _, o := range izvan {
		out = append(out, OdbacenaVrijednost{Letva: rd.GaugeKey(), Kad: rd.MeasuredAt, Polje: o.Polje, Opis: o.Opis, Izvor: rd.Origin})
	}
	return out
}

// SazetakOdbacenih je ono što stranica letve kaže o odbačenim vrijednostima:
// koliko ih je, koliko od njih zbog skoka (PoljeSkok) i koja je zadnja
// odbačena
type SazetakOdbacenih struct {
	Broj    int
	Skokova int
	Zadnja  OdbacenaVrijednost
}

// IzvorLabel je podrijetlo zadnje odbačene vrijednosti za prikaz
func (s SazetakOdbacenih) IzvorLabel() string { return Reading{Origin: s.Zadnja.Izvor}.OriginLabel() }

// Tekst je redak za stranicu letve, npr. „Odbačeno izvan raspona: 50,
// zadnje −1102 cm u 03 h”. Kad su među odbačenima i skokovi, redak to
// kaže: „Odbačeno izvan raspona i zbog skoka: 3, zadnje skok na 830 cm u
// 21 h”.
func (s SazetakOdbacenih) Tekst() string { return s.tekst(time.Now()) }

func (s SazetakOdbacenih) tekst(sada time.Time) string {
	zadnje := s.Zadnja.Opis
	if s.Zadnja.Polje != PoljeVrijeme {
		zadnje += " " + satOcitanja(s.Zadnja.Kad, sada)
	}
	return fmt.Sprintf("Odbačeno %s: %d, zadnje %s", s.razlog(), s.Broj, zadnje)
}

// razlog kaže zašto su vrijednosti odbačene: izvan raspona, zbog skoka ili
// oboje
func (s SazetakOdbacenih) razlog() string {
	switch {
	case s.Skokova == 0:
		return "izvan raspona"
	case s.Skokova >= s.Broj:
		return "zbog skoka"
	}
	return "izvan raspona i zbog skoka"
}

// satOcitanja piše trenutak očitanja kratko: danas samo sat, inače i dan
func satOcitanja(kad, sada time.Time) string {
	k := kad.In(Zagreb)
	if k.Format("2006-01-02") == sada.In(Zagreb).Format("2006-01-02") {
		return k.Format("u 15 h")
	}
	return k.Format("2. 1. 2006. u 15 h")
}
