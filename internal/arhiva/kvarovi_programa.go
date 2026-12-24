package arhiva

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/trajno"
)

// Popis kvarova koji piše program (kvarovi-programa.csv, Odluke (19. 12.
// 2026.)). Piše ga svježa arhiva na računalu koje preuzima vodostaje, prije
// gradnje, a gradnja ga čita uz ručni popis (citajKvarove), istim pravilima.
// Zato i vremena stoje kao u ručnom popisu: na minutu, u satu izvora.

// Razlozi retka u popisu programa. Uz njih su i razlozi čekanja ručnog
// očitanja: imena stanja models.StanjeCekanja (models.JeCekanje).
const (
	RazlogOznaka   = "oznaka"   // ručna oznaka kvara mjernog uređaja
	RazlogSusjed   = "susjed"   // kvar koji je potvrdila susjedna letva
	RazlogSkok     = "skok"     // vrijednost koju ni prognoza ne uzima: lažan skok, iznad gornje granice ili poslije ispada
	RazlogObrisano = "obrisano" // očitanje uređaja je obrisano, ispražnjeno ili nepouzdano
	RazlogBiljeska = "biljeska" // ručno očitanje čiji vodostaj ne smije u račun
)

// NapomenaSusjeda je početak napomene retka s razlogom RazlogSusjed; iza
// nje stoji šifra susjedne letve.
const NapomenaSusjeda = "potvrdila susjedna letva "

// KvarPrograma je redak popisa kvarova koji piše program.
type KvarPrograma struct {
	Letva, Izvor, Velicina string
	Od                     time.Time
	Do                     *time.Time // nil: bez kraja (oznaka koja traje)
	// Najmanje i Najvise su raspon vrijednosti koje se odvajaju; nil: sve.
	// Imaju ga retci preneseni na ostale dojave letve (PreneseniRetci),
	// retci obrisanih očitanja (DijeloviNiza) i skokovi u nizovima koji drže
	// i službene vrijednosti (Sluzbeni).
	Najmanje, Najvise *float64
	Napomena, Razlog  string
}

// glavaPopisaPrograma je zaglavlje popisa programa. Gradnja ga preskače, pa
// zadnji stupac nosi upozorenje onome tko datoteku otvori.
var glavaPopisaPrograma = []string{"letva", "izvor", "velicina", "od", "do", "najmanje", "najvise", "napomena", "razlog",
	"popis piše program i ne uređuje se ručno, ručni kvar ide u " + datotekaKvarova}

// oblikVremena je oblik od i do u popisu programa.
const oblikVremena = "2006-01-02 15:04"

// CitajKvarovePrograma čita popis kvarova programa; bez datoteke je prazan.
// Čita ga jednako blago kao gradnja (procitajKvar): prazan redak preskoči,
// a od i do primi sa sekundama ili kao sam datum. Razlog je deveti stupac i
// smije ga ne biti.
func CitajKvarovePrograma(koren string) ([]KvarPrograma, error) {
	return citajPopisKvarova(koren, datotekaKvarovaPrograma)
}

// CitajRucneKvarove čita ručni popis kvarova (kvarovi.csv) istim pravilima
// kao gradnja; bez datoteke je prazan. Razloga u njemu nema.
func CitajRucneKvarove(koren string) ([]KvarPrograma, error) {
	popis, err := citajPopisKvarova(koren, datotekaKvarova)
	for i := range popis {
		popis[i].Razlog = ""
	}
	return popis, err
}

// citajPopisKvarova čita jedan popis kvarova iz korijena stabla.
func citajPopisKvarova(koren, ime string) ([]KvarPrograma, error) {
	b, err := os.ReadFile(filepath.Join(koren, ime))
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	cr := csv.NewReader(bytes.NewReader(b))
	cr.Comma = ';'
	cr.FieldsPerRecord = -1
	sve, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ime, err)
	}
	return retciPopisa(ime, sve)
}

// retciPopisa su retci popisa kvarova bez glave i praznih redaka.
func retciPopisa(ime string, sve [][]string) ([]KvarPrograma, error) {
	out := make([]KvarPrograma, 0, len(sve))
	for i, r := range sve {
		if i == 0 || strings.TrimSpace(strings.Join(r, "")) == "" {
			continue
		}
		k, err := kvarPrograma(r)
		if err != nil {
			return nil, fmt.Errorf("%s, redak %d: %w", ime, i+1, err)
		}
		out = append(out, k)
	}
	return out, nil
}

// Pogada javlja odvaja li redak u niz -kvar zapis izvora s vremenom t i
// vrijednošću v, kao gradnja: od i do uključeni, nula ili bez kraja znači
// da s te strane granice nema, a raspon suzuje na vrijednosti u njemu.
func (k KvarPrograma) Pogada(izvor string, t time.Time, v float64) bool {
	return k.Izvor == izvor && (k.Od.IsZero() || !t.Before(k.Od)) && (k.Do == nil || !t.After(*k.Do)) &&
		uRasponu(k.Najmanje, v, k.Najvise)
}

// kvarPrograma čita jedan redak popisa programa pravilima gradnje.
func kvarPrograma(r []string) (KvarPrograma, error) {
	letva, p, err := procitajKvar(r)
	if err != nil {
		return KvarPrograma{}, err
	}
	k := KvarPrograma{Letva: letva, Izvor: p.izvor, Velicina: p.velicina, Najmanje: p.najmanje, Najvise: p.najvise,
		Napomena: nth(r, 7), Razlog: strings.TrimSpace(nth(r, 8))}
	if p.od != 0 {
		k.Od = time.Unix(p.od, 0).UTC()
	}
	if p.do != 0 {
		do := time.Unix(p.do, 0).UTC()
		k.Do = &do
	}
	return k, nil
}

// Susjed je šifra susjedne letve koja je kvar potvrdila; prazna kad razlog
// nije susjed.
func (k KvarPrograma) Susjed() string {
	if s, ima := strings.CutPrefix(k.Napomena, NapomenaSusjeda); ima && k.Razlog == RazlogSusjed {
		return strings.TrimSpace(s)
	}
	return ""
}

// redak je kvar kako stoji u datoteci.
func (k KvarPrograma) redak() []string {
	zona := zonaIzvora(k.Izvor)
	do := ""
	if k.Do != nil {
		do = k.Do.In(zona).Format(oblikVremena)
	}
	od := ""
	if !k.Od.IsZero() {
		od = k.Od.In(zona).Format(oblikVremena)
	}
	return []string{k.Letva, k.Izvor, k.Velicina, od, do,
		BrojUPopisu(k.Najmanje), BrojUPopisu(k.Najvise), cistaNapomena(k.Napomena), k.Razlog}
}

// IstiUPopisu javlja bi li dva retka u popisu programa stajala jednako:
// isti niz, početak, kraj, raspon, napomena i razlog.
func (k KvarPrograma) IstiUPopisu(d KvarPrograma) bool {
	return slices.Equal(k.redak(), d.redak())
}

// BrojUPopisu je granica raspona kako stoji u popisu; bez granice prazno.
func BrojUPopisu(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

// KakoUStablu je vrijednost kakva se poslije upisa pročita iz stabla.
func KakoUStablu(v float64) float64 {
	z, _ := strconv.ParseFloat(brojUCSV(v), 64) // napisan broj uvijek se pročita
	return z
}

// cistaNapomena je napomena bez znakova koji u ručnom popisu smetaju
// čitanju: točka-zarez dijeli stupce, navodnik otvara navod, a novi red
// prelama redak. Razlog oznake piše operater, pa ih smije imati.
var cistaNapomena = strings.NewReplacer(";", ",", `"`, "'", "\r\n", " ", "\n", " ", "\r", " ").Replace

// KaoUPopisu je redak kakav se pročita iz datoteke: na minutu, a sat koji se
// pri prelasku na zimsko vrijeme ponavlja onako kako ga gradnja čita.
// Kraj koji bi tako pao prije početka postaje početak, jer gradnja popis s
// takvim retkom ne prima.
func (k KvarPrograma) KaoUPopisu() KvarPrograma {
	r := k.redak()
	zona := zonaIzvora(k.Izvor)
	od, _ := granica(r[3], zona, false) // vrijeme koje je napisao redak uvijek se pročita
	do, _ := granica(r[4], zona, true)  // i kraj koji je napisao redak
	if od != 0 && do != 0 && do < od {
		r[4] = r[3]
	}
	p, _ := kvarPrograma(r) // redak s letvom, izvorom, veličinom i početkom uvijek se pročita
	return p
}

// PoredajKvarovePrograma slaže retke redom kojim stoje u datoteci: letva,
// izvor, veličina, početak, razlog i raspon.
func PoredajKvarovePrograma(kvarovi []KvarPrograma) {
	slices.SortStableFunc(kvarovi, func(a, b KvarPrograma) int {
		return cmp.Or(cmp.Compare(a.Letva, b.Letva), cmp.Compare(a.Izvor, b.Izvor),
			cmp.Compare(a.Velicina, b.Velicina), a.Od.Compare(b.Od), cmp.Compare(a.Razlog, b.Razlog),
			cmp.Compare(granicaRaspona(a.Najmanje), granicaRaspona(b.Najmanje)),
			cmp.Compare(granicaRaspona(a.Najvise), granicaRaspona(b.Najvise)))
	})
}

// granicaRaspona je granica za redoslijed; bez granice ide prva.
func granicaRaspona(v *float64) float64 {
	if v == nil {
		return math.Inf(-1)
	}
	return *v
}

// PisiKvarovePrograma piše popis kvarova programa iznova, poredan. Prije
// upisa popis pročita isti čitač kao gradnja (procitajKvarove): loš popis
// zaustavio bi gradnju svih letvi, pa se ne upisuje, a stari ostaje. Upis
// ide preko privremene datoteke u istoj mapi, s pravima zatečenog popisa,
// pa gradnja nikad ne pročita pola popisa.
func PisiKvarovePrograma(koren string, kvarovi []KvarPrograma) error {
	sadrzaj, err := sadrzajPopisa(kvarovi)
	if err != nil {
		return err
	}
	if _, err := procitajKvarove(bytes.NewReader(sadrzaj)); err != nil {
		return fmt.Errorf("%s nije prošao provjeru, ostaje stari: %w", datotekaKvarovaPrograma, err)
	}
	put := filepath.Join(koren, datotekaKvarovaPrograma)
	prava := os.FileMode(0o644)
	if fi, err := os.Stat(put); err == nil {
		prava = fi.Mode().Perm()
	}
	return trajno.Zapisi(put, sadrzaj, prava)
}

// sadrzajPopisa je popis programa kako ide u datoteku, poredan. Redak bez
// letve, izvora ili veličine i redak s izvorom kvara gradnja ne bi primila.
func sadrzajPopisa(kvarovi []KvarPrograma) ([]byte, error) {
	kvarovi = slices.Clone(kvarovi)
	PoredajKvarovePrograma(kvarovi)
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	w.Comma = ';'
	_ = w.Write(glavaPopisaPrograma) // pisanje u memoriju ne pada
	for _, k := range kvarovi {
		if strings.TrimSpace(k.Letva) == "" || k.Izvor == "" || k.Velicina == "" || jeKvar(k.Izvor) {
			return nil, fmt.Errorf("redak popisa programa bez letve, izvora ili veličine, ili s izvorom kvara: %+v", k)
		}
		_ = w.Write(k.redak()) // pisanje u memoriju ne pada
	}
	w.Flush()
	return b.Bytes(), nil
}

// VrsteNiza su vrste (korak) u kojima niz letve ima datoteku u stablu,
// poredane.
func VrsteNiza(koren, letva, izvor, velicina string) ([]string, error) {
	nizovi, err := popisi(koren, letva)
	var out []string
	for _, n := range nizovi {
		if n.izvor == izvor && n.velicina == velicina && !slices.Contains(out, n.vrsta) {
			out = append(out, n.vrsta)
		}
	}
	slices.Sort(out)
	return out, err
}

// NizLetve je izvor i veličina satnog niza letve.
type NizLetve struct{ Izvor, Velicina string }

// SatniNizoviLetve su satni nizovi letve koji u stablu imaju datoteku,
// poredani, bez nizova kvara.
func SatniNizoviLetve(koren, letva string) ([]NizLetve, error) {
	nizovi, err := popisi(koren, letva)
	if err != nil {
		return nil, err
	}
	var out []NizLetve
	for _, n := range nizovi {
		if n.vrsta == "satni" && !jeKvar(n.izvor) {
			out = append(out, NizLetve{Izvor: n.izvor, Velicina: n.velicina})
		}
	}
	slices.SortFunc(out, func(a, b NizLetve) int {
		return cmp.Or(cmp.Compare(a.Izvor, b.Izvor), cmp.Compare(a.Velicina, b.Velicina))
	})
	return out, nil
}
