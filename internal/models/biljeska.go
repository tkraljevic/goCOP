package models

import (
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Bilješka uz arhivsku vrijednost.
//
// Ispravak kaže da je vrijednost pogrešna i mijenja ju. Bilješka ne mijenja
// ništa — govori što ta vrijednost jest. „Očitan maksimum" uz 772 cm u 11:11
// nije ispravak nego ono najvrednije što o toj vrijednosti postoji: čovjek je
// stajao pred letvom i vidio vrh.
//
// Stoji odvojeno od arhive, kao i ispravak: arhiva je obnovljiva iz datoteka i
// mora ostati onakva kakvu su je izvori dali. Bilješka je naša, ide kroz knjigu
// verzija i preživljava ulaganje očitanja u arhivu — inače bi se pri
// pospremanju baze izgubilo upravo ono zbog čega se očitanje i pamti.
type ArhivaBiljeska struct {
	ID       uuid.UUID `json:"id"`
	Letva    string    `json:"letva"`
	Velicina string    `json:"velicina"`
	Korak    string    `json:"korak"` // satni | dnevni
	Vrijeme  time.Time `json:"vrijeme"`
	// Vrsta je tvrdnja s posljedicom — vrh, dno, granica, procjena. Prazno
	// znači obična napomena. Prije se to pogađalo iz teksta; pogađanje sada
	// služi samo da obrazac predloži vrstu, a odlučuje čovjek.
	Vrsta string `json:"vrsta,omitempty"`
	Tekst string `json:"tekst"`
	// Tko je bilješku ostavio: promatrač s terena, ili korisnik koji je upisao.
	Tko       string    `json:"tko,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Vrste bilježaka. Zatvoren popis, i to namjerno: ovo nisu oznake nego
// tvrdnje s posljedicom na brojke, pa svaka mora imati određeno značenje.
// Sve ostalo što čovjek ima reći ide u slobodan tekst.
const (
	BiljeskaVrh        = "VRH"        // ovo je bila kulminacija
	BiljeskaDno        = "DNO"        // ovo je bio najniži vodostaj
	BiljeskaIznad      = "IZNAD"      // voda preko letve — vrijednost je donja granica
	BiljeskaIspod      = "ISPOD"      // letva na suhom — vrijednost je gornja granica
	BiljeskaProcjena   = "PROCJENA"   // nije očitano nego procijenjeno
	BiljeskaNepouzdano = "NEPOUZDANO" // zaleđeno, val, zatrpano, oštećeno
	BiljeskaDogadaj    = "DOGADAJ"    // proboj, izljev, zatvorena ustava
)

// VrsteBiljeske su ponuđene vrste s objašnjenjem, po redu kojim se nude.
var VrsteBiljeske = []struct{ Vrsta, Naziv, Opis string }{
	{"", "obična napomena", "samo tekst, bez posljedice na brojke"},
	{BiljeskaVrh, "očitan maksimum", "očitan je vrh vala; zabilježeni najviši vodostaj letve zasad se ne mijenja"},
	{BiljeskaDno, "očitan minimum", "očitano je dno vala; zabilježeni najniži vodostaj letve zasad se ne mijenja"},
	{BiljeskaIznad, "voda preko letve", "vrijednost je donja granica, ne mjerenje"},
	{BiljeskaIspod, "letva na suhom", "vrijednost je gornja granica"},
	{BiljeskaProcjena, "procjena, nije očitano", "vrijednost je procjena mjeritelja"},
	{BiljeskaNepouzdano, "nepouzdano očitanje", "vrijednost je upitna; uz nju stoji siva značka, a vodostaj se i dalje broji kao očitan"},
	{BiljeskaDogadaj, "događaj", "kontekst; ne dira brojku"},
}

// NazivVrsteBiljeske je vrsta ispisana za čovjeka.
func NazivVrsteBiljeske(v string) string {
	for _, x := range VrsteBiljeske {
		if x.Vrsta == v {
			return x.Naziv
		}
	}
	return v
}

// JeVrsta javlja je li vrijednost iz zatvorenog popisa.
func JeVrstaBiljeske(v string) bool {
	for _, x := range VrsteBiljeske {
		if x.Vrsta == v {
			return true
		}
	}
	return false
}

// JeVrh i JeDno javljaju tvrdi li bilješka da je to bila krajnost. Takva
// tvrdnja vrijedi više od svakog nagađanja iz razilaženja dojava: program iz
// njihova neslaganja tek pokušava zaključiti ono što je ovdje netko vidio.
func (b ArhivaBiljeska) JeVrh() bool { return b.Vrsta == BiljeskaVrh }
func (b ArhivaBiljeska) JeDno() bool { return b.Vrsta == BiljeskaDno }

// JeKrajnost javlja tvrdi li bilješka bilo koju krajnost.
func (b ArhivaBiljeska) JeKrajnost() bool { return b.JeVrh() || b.JeDno() }

// Pouzdana javlja smije li vrijednost odlučivati o ekstremu i o fazi obrane.
// Procjena, granica i nepouzdano očitanje ne smiju — svako iz svog razloga.
func (b ArhivaBiljeska) Pouzdana() bool {
	return !slices.Contains(NepouzdaneVrsteBiljeske, b.Vrsta)
}

// NepouzdaneVrsteBiljeske su vrste uz koje vrijednost nije mjerenje:
// procjena, granica i nepouzdano očitanje
var NepouzdaneVrsteBiljeske = []string{BiljeskaIznad, BiljeskaIspod, BiljeskaProcjena, BiljeskaNepouzdano}

// PouzdaneVrsteRucnog su vrste bilješke uz koje je ručno očitanje mjerenje
// s letve: obična napomena, očitan vrh ili dno i događaj. Vrsta koje nema na
// popisu, i ona iz novijeg programa, nije pouzdana.
var PouzdaneVrsteRucnog = []string{"", BiljeskaVrh, BiljeskaDno, BiljeskaDogadaj}

// PouzdaneKvalitete su kvalitete izmjerene vrijednosti, kao u IsMeasured.
var PouzdaneKvalitete = []string{"", QualityMeasured}

// VrstaZaLetveObjekta je vrsta bilješke koju očitanje objekta daje
// vodostajima na obje letve. Obrazac objekta ima jedno polje vrste za oba
// vodostaja, pa se ne zna na koju se stranu vrh, dno ili događaj odnose: te
// vrste ostaju samo na objektu, a letve dobiju praznu. Procjena, granica,
// nepouzdano i vrsta iz novijeg programa idu na obje letve, jer je bolje
// izgubiti jednu ispravnu vrijednost nego pustiti krivu u ispravak i arhivu
// (Odluke (19. 12. 2026.)). U 0.0.92 obrazac dobiva vrstu za svaku stranu.
func VrstaZaLetveObjekta(vrsta string) string {
	if slices.Contains(PouzdaneVrsteRucnog, vrsta) {
		return ""
	}
	return vrsta
}

// RucnoPouzdano javlja smije li ručno očitanje postaviti ispravak mjernom
// uređaju i stajati uz njega kao usporedba: vrsta bilješke i kvaliteta su mu
// na popisu pouzdanih. Isto pravilo u upitima računa repository
// (rucnoPouzdano).
func (r Reading) RucnoPouzdano() bool {
	return slices.Contains(PouzdaneVrsteRucnog, r.VrstaBiljeske) && slices.Contains(PouzdaneKvalitete, r.Quality)
}

// oznakeVrha i oznakeDna služe SAMO da se pri upisu predloži vrsta. Odluka je
// čovjekova; pogađanje iz teksta ne smije odlučivati o brojkama, jer "nije bio
// maksimum" sadrži istu riječ kao i "očitan maksimum".
var (
	oznakeVrha = []string{"maksimum", "maximum", "kulminacij", "vrh vala", "vrhunac", "najviš"}
	oznakeDna  = []string{"minimum", "najniž", "dno vala", "mala voda"}
)

// PredloziVrstu pogađa vrstu iz teksta, za predodabir u obrascu.
func PredloziVrstu(tekst string) string {
	t := strings.ToLower(tekst)
	for _, o := range oznakeDna {
		if strings.Contains(t, o) {
			return BiljeskaDno
		}
	}
	for _, o := range oznakeVrha {
		if strings.Contains(t, o) {
			return BiljeskaVrh
		}
	}
	return ""
}
