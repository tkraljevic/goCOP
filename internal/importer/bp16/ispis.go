package bp16

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"gocop/internal/models"
)

// Ispis izvješća na zaslon. Prvi redak uvijek kaže je li ovo pregled ili je
// upisano, jer su brojevi u oba slučaja isti.

// Izvjesce je izvješće jednog od četiriju uvoza
type Izvjesce interface {
	Summary() string
	Ispis() string
}

// naslovIzvjesca kaže što je uvezeno i je li upisano
func naslovIzvjesca(sto string, pregled bool) string {
	if pregled {
		return "PREGLED, ništa nije upisano. " + sto + ". Za upis ponovi naredbu s -upisi.\n"
	}
	return "UPISANO. " + sto + ".\n"
}

// upisanoIliZaUpis je riječ uz broj novih zapisa
func upisanoIliZaUpis(pregled bool) string {
	if pregled {
		return "za upis"
	}
	return "upisano"
}

// Ispis je izvješće uvoza očitanja: sažetak, tablica po letvi i popis onoga
// što se preskače ili stvara
func (r Report) Ispis() string {
	var b strings.Builder
	b.WriteString(naslovIzvjesca("Vodostaji iz BP16", r.DryRun) + r.Summary() + "\n\n")
	retci := [][]string{{"NAZIV U BP16", "LETVA U goCOP-u", "PROČITANO", "VEĆ POSTOJI", "ISTI TRENUTAK", "OBRISANO", "KRIVO", strings.ToUpper(upisanoIliZaUpis(r.DryRun)), "OD – DO", "NAJMANJE – NAJVIŠE"}}
	for _, l := range r.PoLetvi() {
		retci = append(retci, []string{l.Naziv, l.Letva, strconv.Itoa(l.Procitano), strconv.Itoa(l.Postoji),
			strconv.Itoa(l.IstiTrenutak), strconv.Itoa(l.Obrisano), strconv.Itoa(l.Krivo), strconv.Itoa(l.Novo.Broj),
			razdoblje(l.Novo), rasponCm(l.Najmanje, l.Najvise)})
	}
	tablica(&b, retci)
	r.ispisBezLetve(&b)
	popis(&b, "Preskočeno, nije u goCOP-u", brojevi(r.Unmapped))
	popis(&b, "Preskočeno, treba datum kao 2025-06-01 i vrijeme kao 07:00:00", prvih(r.Necitljivi))
	popis(&b, "Nije upisano zbog raspona", r.IzvanRasponaZapisi) // svi, jer svaki treba pogledati
	popis(&b, "goCOP nema na popisu, upisuje se u napomenu očitanja", brojevi(r.Nepoznata))
	if r.USedam > 0 {
		popis(&b, "Očitanja bez vremena, uzima se 07:00", []string{strconv.Itoa(r.USedam)})
	}
	popis(&b, "Obrisano u goCOP-u, ne vraća se", r.ObrisanoIzRegistra)
	popis(&b, "Uvezeno prije, u goCOP-u ostaje kako jest", prvih(r.Razlike))
	popis(&b, "Letva za taj trenutak već ima očitanje", prvih(r.RazlikeTrenutka))
	popis(&b, "Uvezeno očitanje za taj trenutak u goCOP-u je obrisano, ne upisuje se ni drugo", prvih(r.ObrisaniTrenuci))
	popis(&b, "Nova letva u goCOP-u", r.NewStations)
	popis(&b, "Nov objekt u goCOP-u", r.NoviObjekti)
	popis(&b, "Objekt dobiva letvu", r.DopunjeneVeze)
	popis(&b, "Crpna stanica dobiva podatke o pogonu", r.DopunjeniPogoni)
	popis(&b, "Letva dobiva kotu nule", r.DopunjeneKote)
	popis(&b, "Upozorenje", r.Upozorenja)
	return b.String()
}

// Ispis je izvješće uvoza obilazaka: sažetak i tablica po osobi i području
func (r ObilasciReport) Ispis() string {
	upozorenja := r.Upozorenja
	if n := len(r.TraziVrijeme); n > 0 {
		upozorenja = append(slices.Clone(upozorenja), fmt.Sprintf("vremena u BP16 nema za dana: %d. Pri upisu se traži na internetu (Open-Meteo), pa računalo tada mora imati internet", n))
	}
	return ispisPoOsobi{sto: "Obilasci iz BP16", pregled: r.DryRun, sazetak: r.Summary(), osobe: r.PoOsobi(), preskoceno: r.Nepoznati, spojenaImena: r.SpojenaImena,
		razlike: r.Razlike, dopune: r.Dopune, fotografije: r.Fotografije, neprenesene: r.Neprenesene, bezVremena: r.ListoviBezVremena, upozorenja: upozorenja}.String()
}

// Ispis je izvješće uvoza prijava: sažetak i tablica po osobi i području
func (r PrijaveReport) Ispis() string {
	upozorenja := r.Upozorenja
	if r.SkenovaOstaje > 0 {
		upozorenja = append(slices.Clone(upozorenja), fmt.Sprintf("skenovi potpisanih ispisa se ne prenose (%d). Ostaju samo u staroj evidenciji, pa ih sačuvaj prije nego što se ugasi", r.SkenovaOstaje))
	}
	return ispisPoOsobi{sto: "Prijave s terena iz BP16", pregled: r.DryRun, sazetak: r.Summary(), osobe: r.PoOsobi(), preskoceno: r.Nepoznati, spojenaImena: r.SpojenaImena,
		razlike: r.Razlike, dopune: r.Dopune, fotografije: r.Fotografije, neprenesene: r.Neprenesene, upozorenja: upozorenja}.String()
}

// ispisPoOsobi je izvješće obilazaka ili prijava
type ispisPoOsobi struct {
	sto          string
	pregled      bool
	sazetak      string
	osobe        []RedakOsobe
	preskoceno   map[string]int
	spojenaImena []string
	razlike      []string
	dopune       []string
	fotografije  Fotografije
	neprenesene  []string
	bezVremena   []string
	upozorenja   []string
}

func (i ispisPoOsobi) String() string {
	var b strings.Builder
	b.WriteString(naslovIzvjesca(i.sto, i.pregled) + i.sazetak + "\n\n")
	retci := [][]string{{"OSOBA", "PODRUČJE", "VEĆ POSTOJI", strings.ToUpper(upisanoIliZaUpis(i.pregled)), "OD – DO"}}
	for _, o := range i.osobe {
		retci = append(retci, []string{o.Ime, fmt.Sprintf("BP %d", o.Podrucje), strconv.Itoa(o.Postoji), strconv.Itoa(o.Novo.Broj), razdoblje(o.Novo)})
	}
	tablica(&b, retci)
	popis(&b, "Preskočeno", brojevi(i.preskoceno))
	popis(&b, "Ime se razlikuje samo razmakom ili zapisom slova", i.spojenaImena)
	popis(&b, "Uvezeno prije, u goCOP-u ostaje kako jest", prvih(i.razlike))
	popis(&b, "Uvezeno prije, dobiva fotografije koje ranije nisu stigle", prvih(i.dopune))
	i.fotografije.ispis(&b)
	popis(&b, "Nije preneseno", prvih(i.neprenesene))
	popis(&b, "List bez vremena, ponovljeni uvoz ga ne dopunjava", prvih(i.bezVremena))
	popis(&b, "Upozorenje", i.upozorenja)
	return b.String()
}

// Ispis je izvješće uvoza dnevnika: sažetak, broj po godini i nove lokacije
func (r JournalReport) Ispis() string {
	var b strings.Builder
	b.WriteString(naslovIzvjesca("Dnevnici održavanja iz BP16", r.DryRun) + r.Summary() + "\n")
	popis(&b, "Novih upisa po dnevniku", brojevi(r.PerYear))
	popis(&b, "Preskočeno, treba datum kao 2025-06-01", prvih(r.Necitljivi))
	popis(&b, "Nova lokacija", r.NewLocations)
	popis(&b, "Lokacija u goCOP-u ima drukčiji naziv", r.Spojene)
	popis(&b, "Obrisano u goCOP-u, ne vraća se", r.Obrisano)
	popis(&b, "Uvezeno prije, u goCOP-u ostaje kako jest", prvih(r.Razlike))
	popis(&b, "List su potvrdili izvođač i nadzor, upisi nisu dodani", prvih(r.PotvrdeniListovi()))
	if r.NoUser > 0 {
		popis(&b, "Upisa bez poznatog upisivača", []string{strconv.Itoa(r.NoUser)})
	}
	popis(&b, "Upozorenje", r.Upozorenja)
	return b.String()
}

// tablica piše retke poravnate u stupce; prvi redak je zaglavlje, a bez
// ijednog drugog tablice nema
func tablica(b *strings.Builder, retci [][]string) {
	if len(retci) < 2 {
		return
	}
	t := tabwriter.NewWriter(b, 0, 0, 2, ' ', 0)
	for _, r := range retci {
		_, _ = io.WriteString(t, strings.Join(r, "\t")+"\n") // piše u memoriju, greške nema
	}
	_ = t.Flush() // isto
}

// popis piše svaku stavku u svoj redak pod zajedničkim naslovom
func popis(b *strings.Builder, naslov string, stavke []string) {
	for _, s := range stavke {
		b.WriteString(naslov + ": " + s + "\n")
	}
}

// najvisePopisa je koliko se razlika ispiše; ostatak se samo prebroji
const najvisePopisa = 100

// prvih skraćuje dug popis razlika i na kraju kaže koliko ih još ima
func prvih(stavke []string) []string {
	if len(stavke) <= najvisePopisa {
		return stavke
	}
	return append(slices.Clone(stavke[:najvisePopisa]), fmt.Sprintf("i još %d", len(stavke)-najvisePopisa))
}

// brojevi su „naziv: broj” po abecedi
func brojevi(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k, n := range m {
		out = append(out, fmt.Sprintf("%s: %d", k, n))
	}
	slices.Sort(out)
	return out
}

// razdoblje je „1. 5. 2025. – 3. 6. 2025.”; crtica kad nema ničeg novog
func razdoblje(n Novo) string {
	if n.Broj == 0 {
		return "–"
	}
	return n.Od.In(models.Zagreb).Format("2. 1. 2006.") + " – " + n.Do.In(models.Zagreb).Format("2. 1. 2006.")
}

// rasponCm je „-20 do 310 cm”; crtica kad nema vodostaja
func rasponCm(najmanje, najvise *int) string {
	if najmanje == nil {
		return "–"
	}
	return fmt.Sprintf("%d do %d cm", *najmanje, *najvise)
}
