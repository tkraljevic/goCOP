// Package pretplate drži goCOP-ova pravila pretplate: koje kanale
// računalo prati, koliko sadržaja uz zapise dohvaća i koliko ga dugo drži,
// i kako se pravilo čita na ekranu. Razmjena (peers) pravila ne mora
// razumjeti; ovdje su da ih goCOP tumači sam.
//
// Paket ne uvozi peers: unutarnji testovi peers ga uvoze, pa bi uvoz u
// suprotnom smjeru bio ciklus.
package pretplate

import (
	"errors"
	"fmt"
	"strings"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Pretplate: što ovo računalo prati. Zajednički kanal (ustroj, registri,
// djelatnici) drže svi; očitanja i dnevnici idu po kanalima
// "vrsta/područje/godina" i čvor ih prima samo za pretplaćena područja i
// godine. Uredski čvor prati sve (postavka [sync] sve = true); laptop
// prati svoje područje i zadnje godine, a što više ne treba obriše s
// računala. Pravila se ne upisuju u knjigu, ali idu drugome u svakoj
// granici razmjene.

// Subscription je jedno pravilo: vrsta (prazno = obje), sektor ili
// područje (prazno i 0 = sva), godine od-do (0 = bez ograde)
type Subscription struct {
	ID       int    `json:"id"`
	Kind     string `json:"kind"`      // "", "ocitanja", "dnevnici", "prijave"
	SectorID string `json:"sector_id"` // cijeli sektor
	AreaID   int    `json:"area_id"`   // jedno područje
	YearFrom int    `json:"year_from"`
	YearTo   int    `json:"year_to"`
	// Razina kaže koliko sadržaja uz zapise čvor dohvaća: "kazalo" ništa
	// (zna da dokument postoji), "pregled" samo slike, "sve" i PDF-ove.
	// DrziDana je koliko dana primljeni sadržaj ostaje na računalu; 0 = trajno.
	Razina   string `json:"razina,omitempty"`
	DrziDana int    `json:"drzi_dana,omitempty"`
}

// Razine sadržaja, od najmanje prema najvećoj
const (
	RazinaKazalo  = "kazalo"
	RazinaPregled = "pregled"
	RazinaSve     = "sve"
)

func razinaRed(r string) int {
	switch r {
	case RazinaKazalo:
		return 0
	case RazinaPregled:
		return 1
	}
	return 2
}

// Label je pravilo ljudskim jezikom
func (s Subscription) Label() string {
	when := s.godineRijecima()
	if s.Kind == ledger.ChannelArhiva {
		when = "cijela povijest" // paket je cijela letva, ne godina
	}
	return vrstaRijecima(s.Kind) + ", " + s.podrucjeRijecima() + ", " + when + s.sadrzajRijecima()
}

func vrstaRijecima(kind string) string {
	switch kind {
	case ledger.ChannelReadings:
		return "očitanja"
	case ledger.ChannelJournals:
		return "dnevnici"
	case ledger.ChannelPrijave:
		return "prijave s terena"
	case ledger.ChannelVodocuvar:
		return "vodočuvarski dnevnik"
	case ledger.ChannelArhiva:
		return "arhiva vodostaja"
	}
	return "sve vrste"
}

func (s Subscription) podrucjeRijecima() string {
	switch {
	case s.AreaID > 0:
		return fmt.Sprintf("BP %d", s.AreaID)
	case s.SectorID != "":
		return "sektor " + s.SectorID
	}
	return "sva područja"
}

func (s Subscription) godineRijecima() string {
	switch {
	case s.YearFrom > 0 && s.YearTo > 0 && s.YearFrom != s.YearTo:
		return fmt.Sprintf("%d.–%d.", s.YearFrom, s.YearTo)
	case s.YearFrom > 0 && s.YearTo > 0:
		return fmt.Sprintf("%d.", s.YearFrom)
	case s.YearFrom > 0:
		return fmt.Sprintf("od %d.", s.YearFrom)
	case s.YearTo > 0:
		return fmt.Sprintf("do %d.", s.YearTo)
	}
	return "sve godine"
}

// sadrzajRijecima je dopuna opisa o razini i roku sadržaja, sa zarezom
// ispred; prazna za puni sadržaj bez roka
func (s Subscription) sadrzajRijecima() string {
	out := ""
	switch s.Razina {
	case RazinaKazalo:
		out = ", samo kazalo"
	case RazinaPregled:
		out = ", samo pregledi"
	}
	if s.DrziDana > 0 {
		out += fmt.Sprintf(", sadržaj %d %s", s.DrziDana, models.UzBrojHR(s.DrziDana, "dan", "dana", "dana"))
	}
	return out
}

// Wants je ono što čvor traži od drugoga u razmjeni: sve, ili po pravilima
type Wants struct {
	All   bool           `json:"all"`
	Rules []Subscription `json:"rules,omitempty"`
}

// matches javlja pokriva li pravilo kanal; sectorOf daje sektor područja
func (s Subscription) matches(kind string, areaID, year int, sectorOf func(int) string) bool {
	if s.Kind != "" && s.Kind != kind {
		return false
	}
	if !s.pokrivaPodrucje(areaID, sectorOf) {
		return false
	}
	// Paket arhive nosi cijelu povijest letve i kanal mu nema godine
	// (arhiva/područje/0), pa godine pravila za njega ne vrijede: ni uz
	// pravilo „arhiva”, ni uz „sve vrste” za područje ili sektor, ni uz „sve
	// vrste” za sva područja, koje tako donosi cijelu arhivu, sa stranim i
	// meteorološkim letvama (Odluke (13. 10. 2026.)). Laptop s pravilom „sve
	// vrste, BP 16, 2025.–2026.” do 0.0.38 nije dobio arhivu svog područja.
	return kind == ledger.ChannelArhiva || s.pokrivaGodinu(year)
}

// pokrivaPodrucje: područje pravila ima prednost pred sektorom, a pravilo
// bez njih pokriva svako područje
func (s Subscription) pokrivaPodrucje(areaID int, sectorOf func(int) string) bool {
	switch {
	case s.AreaID > 0:
		return s.AreaID == areaID
	case s.AreaID == 0 && s.SectorID != "":
		return sectorOf(areaID) == s.SectorID
	}
	return true
}

// pokrivaGodinu: godina 0 u pravilu znači bez ograde s te strane
func (s Subscription) pokrivaGodinu(year int) bool {
	return (s.YearFrom <= 0 || year >= s.YearFrom) && (s.YearTo <= 0 || year <= s.YearTo)
}

// Match javlja želi li čvor s ovim pretplatama taj kanal
func (w Wants) Match(channel string, sectorOf func(int) string) bool {
	if channel == "" || w.All {
		return true
	}
	kind, areaID, year := ledger.SplitChannel(channel)
	for _, r := range w.Rules {
		if r.matches(kind, areaID, year, sectorOf) {
			return true
		}
	}
	return false
}

// RazinaZa kaže koliko sadržaja čvor želi uz zapise kanala: najviša razina
// među pravilima koja kanal pokrivaju; "sve" za zajednički kanal i za čvor
// koji prati sve
func (w Wants) RazinaZa(channel string, sectorOf func(int) string) string {
	if channel == "" || w.All {
		return RazinaSve
	}
	kind, areaID, year := ledger.SplitChannel(channel)
	best := -1
	for _, r := range w.Rules {
		if r.matches(kind, areaID, year, sectorOf) && razinaRed(r.Razina) > best {
			best = razinaRed(r.Razina)
		}
	}
	switch best {
	case 0:
		return RazinaKazalo
	case 1:
		return RazinaPregled
	case 2:
		return RazinaSve
	}
	return RazinaKazalo
}

// DrziDanaZa kaže koliko dana primljeni sadržaj kanala ostaje: najdulje
// među pravilima koja kanal pokrivaju; 0 znači trajno
func (w Wants) DrziDanaZa(channel string, sectorOf func(int) string) int {
	if channel == "" || w.All {
		return 0
	}
	kind, areaID, year := ledger.SplitChannel(channel)
	najdulje, ima := 0, false
	for _, r := range w.Rules {
		if !r.matches(kind, areaID, year, sectorOf) {
			continue
		}
		if r.DrziDana == 0 {
			return 0
		}
		if !ima || r.DrziDana > najdulje {
			najdulje, ima = r.DrziDana, true
		}
	}
	return najdulje
}

// ZeliSadrzaj javlja dohvaća li čvor s tim pretplatama taj sadržaj. Paket
// arhive stiže čim ga pravilo pokriva, bez obzira na razinu: to su podaci
// vodostaja, a ne PDF ili slika uz zapis (Odluke (13. 10. 2026.)).
func (w Wants) ZeliSadrzaj(channel, vrsta string, sectorOf func(int) string) bool {
	if kind, _, _ := ledger.SplitChannel(channel); kind == ledger.ChannelArhiva {
		return w.Match(channel, sectorOf)
	}
	switch w.RazinaZa(channel, sectorOf) {
	case RazinaSve:
		return true
	case RazinaPregled:
		return strings.HasPrefix(vrsta, "image/")
	}
	return false
}

// ---------- upis pravila ----------

// ErrIstoPravilo javlja da je isto pravilo već na popisu: drugo ne donosi
// ništa novo, a popis čini nejasnim
var ErrIstoPravilo = errors.New("Pretplata nije dodana: isto pravilo već postoji.")

// Svedi provjeri pravilo prije upisa i svede ga na zapisani oblik: vrsta i
// sektor bez razmaka, sektor velikim slovima, prazna razina je „sve”,
// negativan rok je trajno, a arhiva nema godina. Greška je rečenica za
// korisnika na stranici pretplata.
func Svedi(r Subscription) (Subscription, error) {
	r.Kind = strings.TrimSpace(r.Kind)
	if !vrstaPretplate(r.Kind) {
		return r, fmt.Errorf("Pretplata nije dodana: vrsta mora biti očitanja, dnevnici, prijave s terena, vodočuvarski dnevnik, arhiva vodostaja ili sve vrste.")
	}
	var err error
	if r.Razina, err = razinaPravila(r.Kind, r.Razina); err != nil {
		return r, err
	}
	if err = godineIRokPravila(&r); err != nil {
		return r, err
	}
	r.SectorID = strings.ToUpper(strings.TrimSpace(r.SectorID))
	return r, nil
}

// vrstaPretplate javlja smije li pretplata imati tu vrstu; prazna su sve
// vrste. Arhiva je na popisu od 0.0.38: stranica pretplata nudila ju je od
// 0.0.7, a upis ju je odbijao.
func vrstaPretplate(kind string) bool {
	switch kind {
	case "", ledger.ChannelReadings, ledger.ChannelJournals, ledger.ChannelPrijave, ledger.ChannelVodocuvar, ledger.ChannelArhiva:
		return true
	}
	return false
}

// razinaPravila provjerava razinu sadržaja pravila; prazna je „sve”. Pravilo
// samo za arhivu pamti se sa „sve”, jer paket arhive stiže bez obzira na
// razinu (Odluke (13. 10. 2026.)), pa ga opis ne smije zvati „samo kazalo”.
func razinaPravila(kind, razina string) (string, error) {
	switch razina {
	case "", RazinaSve, RazinaKazalo, RazinaPregled:
	default:
		return razina, fmt.Errorf("Pretplata nije dodana: sadržaj uz zapise mora biti sve, samo pregledi ili samo kazalo.")
	}
	if razina == "" || kind == ledger.ChannelArhiva {
		return RazinaSve, nil
	}
	return razina, nil
}

// godineIRokPravila odbija godine obrnutim redom; rok manji od nule znači
// trajno, kao i prazan rok. Pravilo za arhivu vodostaja godine ne pamti:
// paket nosi cijelu povijest letve, a obrazac sam upisuje početnu godinu,
// pa bi se ista arhiva dala dodati dvaput, sa zadanom godinom i bez nje.
func godineIRokPravila(r *Subscription) error {
	if r.Kind == ledger.ChannelArhiva {
		r.YearFrom, r.YearTo = 0, 0
	}
	if r.YearFrom > 0 && r.YearTo > 0 && r.YearTo < r.YearFrom {
		return fmt.Errorf("Pretplata nije dodana: godina u polju „Do godine” je prije godine u polju „Od godine”.")
	}
	if r.DrziDana < 0 {
		r.DrziDana = 0
	}
	return nil
}
