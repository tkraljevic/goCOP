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

// Razlozi retka u popisu programa.
const (
	RazlogOznaka = "oznaka" // ručna oznaka kvara mjernog uređaja
	RazlogSusjed = "susjed" // kvar koji je potvrdila susjedna letva
	// RazlogCekaPotvrdu: vrijednosti uređaja poslije dokazanog ispada čekaju
	// potvrdu ručnim očitanjem.
	RazlogCekaPotvrdu = "ceka-potvrdu"
)

// NapomenaCekaPotvrdu je napomena retka s razlogom RazlogCekaPotvrdu.
const NapomenaCekaPotvrdu = "čeka potvrdu ručnim očitanjem"

// NapomenaSusjeda je početak napomene retka s razlogom RazlogSusjed; iza
// nje stoji šifra susjedne letve.
const NapomenaSusjeda = "potvrdila susjedna letva "

// KvarPrograma je redak popisa kvarova koji piše program.
type KvarPrograma struct {
	Letva, Izvor, Velicina string
	Od                     time.Time
	Do                     *time.Time // nil: bez kraja (oznaka koja traje)
	// Najmanje i Najvise su raspon vrijednosti koje se odvajaju; nil: sve.
	// Imaju ga samo retci preneseni na ostale dojave letve (PreneseniRetci).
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
func CitajKvarovePrograma(koren string) ([]KvarPrograma, error) {
	b, err := os.ReadFile(filepath.Join(koren, datotekaKvarovaPrograma))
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
		return nil, fmt.Errorf("%s: %w", datotekaKvarovaPrograma, err)
	}
	out := make([]KvarPrograma, 0, len(sve))
	for i, r := range sve[min(1, len(sve)):] {
		k, err := kvarPrograma(r)
		if err != nil {
			return nil, fmt.Errorf("%s, redak %d: %w", datotekaKvarovaPrograma, i+2, err)
		}
		out = append(out, k)
	}
	return out, nil
}

// kvarPrograma čita jedan redak popisa programa.
func kvarPrograma(r []string) (KvarPrograma, error) {
	if len(r) < 9 {
		return KvarPrograma{}, fmt.Errorf("treba devet stupaca, a ima ih %d", len(r))
	}
	k := KvarPrograma{Letva: r[0], Izvor: r[1], Velicina: r[2], Napomena: r[7], Razlog: r[8]}
	if err := k.procitajRaspon(r[5], r[6]); err != nil {
		return k, err
	}
	zona := zonaIzvora(k.Izvor)
	od, err := time.ParseInLocation(oblikVremena, r[3], zona)
	if err != nil {
		return k, fmt.Errorf("od %q: %w", r[3], err)
	}
	k.Od = od.UTC()
	if r[4] == "" {
		return k, nil
	}
	do, err := time.ParseInLocation(oblikVremena, r[4], zona)
	if err != nil {
		return k, fmt.Errorf("do %q: %w", r[4], err)
	}
	do = do.UTC()
	k.Do = &do
	return k, nil
}

// procitajRaspon čita najmanje i najvise retka.
func (k *KvarPrograma) procitajRaspon(najmanje, najvise string) (err error) {
	if k.Najmanje, err = brojIliNista(najmanje); err != nil {
		return fmt.Errorf("najmanje %q: %w", najmanje, err)
	}
	if k.Najvise, err = brojIliNista(najvise); err != nil {
		return fmt.Errorf("najvise %q: %w", najvise, err)
	}
	return nil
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
	return []string{k.Letva, k.Izvor, k.Velicina, k.Od.In(zona).Format(oblikVremena), do,
		BrojUPopisu(k.Najmanje), BrojUPopisu(k.Najvise), cistaNapomena(k.Napomena), k.Razlog}
}

// BrojUPopisu je granica raspona kako stoji u popisu; bez granice prazno.
func BrojUPopisu(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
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
	p, _ := kvarPrograma(k.redak()) // redak koji je napisao redak uvijek se pročita
	if p.Do != nil && p.Do.Before(p.Od) {
		od := p.Od
		p.Do = &od
	}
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
