package svjeza

import (
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// Retci bilješki (Odluke (19. 12. 2026.)): ručno očitanje čiji vodostaj ne
// smije u račun ostaje u stablu, a popis kvarova programa ga izdvaja u niz
// kvara, pa ne ulazi ni u prognozu, ni u arhivu, ni u učenje. Takav redak
// govori o jednom ručnom očitanju, a ne o mjernom uređaju, pa se ne prenosi
// na ostale dojave letve.

// izvorPreracuna je niz u koji pospremanje ulaže preračunat vodostaj
// ("preracun-" + ulaganje.IzvorDojave).
const izvorPreracuna = arhiva.IzvorPreracunaRucnog

// napomenaOcitanja je početak napomene retka koji je nastao iz ručnog
// očitanja u bazi čvora; iza nje stoji zašto vodostaj ne ulazi. Ostali
// retci s razlogom arhiva.RazlogBiljeska su iz bilježaka arhive.
const napomenaOcitanja = "očitanje u bazi: "

// napomenaBiljeske je početak napomene retka iz bilješke arhive.
const napomenaBiljeske = "bilješka arhive: "

// retciBiljeski su retci za ručna očitanja u bazi čiji vodostaj ne smije u
// račun i za bilješke arhive koje kažu da ručna vrijednost nije pouzdana.
// Gdje je u bazi ručno očitanje, vrijedi ono, a bilješka arhive samo za
// trenutke kojih u bazi više nema (nalaz pregleda #1123). Kad se baza ili
// stablo ne da pročitati, ostaju stari retci, a greška se javi.
func (u *Ulagac) retciBiljeski(stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	letve, err := u.rucnaSvihLetava()
	var out []arhiva.KvarPrograma
	if err == nil {
		out = retciOcitanja(letve)
		var arh []arhiva.KvarPrograma
		arh, err = u.retciBiljeskiArhive(letve)
		out = append(out, arh...)
	}
	if err != nil {
		return slices.DeleteFunc(slices.Clone(stari), func(k arhiva.KvarPrograma) bool { return k.Razlog != arhiva.RazlogBiljeska }),
			fmt.Errorf("retci bilješki: %w", err)
	}
	return out, nil
}

// rucnoOcitanje je ručno očitanje vodostaja u bazi: trenutak, kvaliteta,
// vrsta bilješke i ulazi li u račun (models.RucnoZaRacun).
type rucnoOcitanje struct {
	kad              time.Time
	kvaliteta, vrsta string
	ulazi            bool
}

// rucnaLetve su ručna očitanja vodostaja jedne letve u bazi redom kojim ih
// čita rucna (sva) i, po trenutku, koje je od njih zadnje upisano (zadnje,
// indeks u sva). U stablo ide samo zadnje upisano.
type rucnaLetve struct {
	sva    []rucnoOcitanje
	zadnje map[int64]int
}

// rucnaSvihLetava su ručna očitanja vodostaja u bazi po šifri letve,
// istim redom i istim pravilom kao u rucna. Ručno bez vodostaja ne broji
// se, a vodostaj koji nije broj ne ulazi.
func (u *Ulagac) rucnaSvihLetava() (map[string]*rucnaLetve, error) {
	r, err := u.Baza.Query(`SELECT s.code, r.measured_at,
			CASE WHEN typeof(r.level_cm) IN ('integer', 'real') THEN r.level_cm END, r.quality, r.vrsta_biljeske
		FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE r.source = ? AND r.level_cm IS NOT NULL
		ORDER BY s.code, r.measured_at, r.updated_at, r.id`, models.ReadingSourceManual)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := map[string]*rucnaLetve{}
	for r.Next() {
		var letva string
		var o rucnoOcitanje
		var cm sql.NullFloat64
		if err := r.Scan(&letva, &o.kad, &cm, &o.kvaliteta, &o.vrsta); err != nil {
			return nil, err
		}
		o.ulazi = cm.Valid && models.RucnoZaRacun(o.kvaliteta, o.vrsta, cm.Float64)
		l := out[letva]
		if l == nil {
			l = &rucnaLetve{zadnje: map[int64]int{}}
			out[letva] = l
		}
		l.zadnje[o.kad.Unix()] = len(l.sva)
		l.sva = append(l.sva, o)
	}
	return out, r.Err()
}

// naMinutu je trenutak skraćen na minutu, kako ga drži popis kvarova.
func naMinutu(t time.Time) int64 { return t.Unix() - t.Unix()%60 }

// minute su minute u kojima letva ima ručno očitanje u bazi.
func (l *rucnaLetve) minute() map[int64]bool {
	out := map[int64]bool{}
	for _, o := range l.sva {
		out[naMinutu(o.kad)] = true
	}
	return out
}

// minuteUBazi su, po letvi, minute u kojima je u bazi ručno očitanje.
func minuteUBazi(letve map[string]*rucnaLetve) map[string]map[int64]bool {
	out := make(map[string]map[int64]bool, len(letve))
	for letva, l := range letve {
		out[letva] = l.minute()
	}
	return out
}

// minuteKojeVrijede su minute u kojima zadnje upisano ručno očitanje
// nekog trenutka ulazi u račun: rucna ga stavlja u stablo.
func (l *rucnaLetve) minuteKojeVrijede() map[int64]bool {
	out := map[int64]bool{}
	for _, i := range l.zadnje {
		if l.sva[i].ulazi {
			out[naMinutu(l.sva[i].kad)] = true
		}
	}
	return out
}

// retciOcitanja su retci za ručna očitanja u bazi čiji vodostaj ne smije u
// račun (models.RucnoZaRacun), dok su u bazi. Redak pod ručnim nizom
// izdvaja minutu samo kad je isključeno upravo ono očitanje koje rucna
// stavlja u stablo i kad u toj minuti nema ručnog koje ulazi: pouzdano
// izravno očitanje uz procjenu preko objekta u istoj minuti ostaje u
// arhivi. Preračunato dobije redak i pod nizom preračuna, jer je moglo
// biti uloženo i ondje.
func retciOcitanja(letve map[string]*rucnaLetve) []arhiva.KvarPrograma {
	var out []arhiva.KvarPrograma
	for _, letva := range slices.Sorted(maps.Keys(letve)) {
		out = append(out, letve[letva].retci(letva)...)
	}
	return out
}

// retci su retci jedne letve (retciOcitanja), najviše jedan po minuti i
// nizu.
func (l *rucnaLetve) retci(letva string) []arhiva.KvarPrograma {
	vrijede, vec := l.minuteKojeVrijede(), map[string]bool{}
	var out []arhiva.KvarPrograma
	for i, o := range l.sva {
		for _, izvor := range l.izvoriRetka(i, vrijede) {
			if k := fmt.Sprint(izvor, naMinutu(o.kad)); !vec[k] {
				vec[k] = true
				out = append(out, redakBiljeske(letva, izvor, o.kad, napomenaOcitanja+zastoNeUlazi(o.kvaliteta, o.vrsta)))
			}
		}
	}
	return out
}

// izvoriRetka su nizovi pod kojima ručno očitanje i dobiva redak: ručni
// niz kad je isključeno ono koje rucna stavlja u stablo, a u minuti nema
// ručnog koje ulazi (vrijede), i niz preračuna za isključeno preračunato.
func (l *rucnaLetve) izvoriRetka(i int, vrijede map[int64]bool) []string {
	o := l.sva[i]
	if o.ulazi {
		return nil
	}
	var out []string
	if l.zadnje[o.kad.Unix()] == i && !vrijede[naMinutu(o.kad)] {
		out = append(out, IzvorRucnog)
	}
	if o.kvaliteta == models.QualityReconstructed {
		out = append(out, izvorPreracuna)
	}
	return out
}

// zastoNeUlazi je kratak razlog zašto vodostaj ručnog očitanja ne ulazi.
func zastoNeUlazi(kvaliteta, vrsta string) string {
	switch {
	case !models.RucnoZaRacun(kvaliteta, "", 0):
		return strings.ToLower(kvaliteta)
	case !pouzdanaVrsta(vrsta):
		return models.NazivVrsteBiljeske(vrsta)
	default:
		return "broj nije moguć vodostaj"
	}
}

// pouzdanaVrsta javlja je li vrsta bilješke na popisu pouzdanih ručnog
// očitanja: RucnoZaRacun uz kvalitetu i vodostaj koji uvijek prolaze.
func pouzdanaVrsta(vrsta string) bool { return models.RucnoZaRacun("", vrsta, 0) }

// retciBiljeskiArhive su retci za bilješke arhive uz vodostaj koje kažu da
// vrijednost nije pouzdana (procjena, granica letve, nepouzdano), kad im
// korak odgovara vrsti ručnog niza letve u stablu. Bilješka ne kaže uz koji
// izvor stoji, pa redak dira samo ručni niz. Bilješka minute u kojoj je u
// bazi ručno očitanje ne daje redak: vrijedi baza (retciOcitanja), jer
// ulaganje staru bilješku ne briše kad operater očitanje ispravi na
// pouzdano.
func (u *Ulagac) retciBiljeskiArhive(letve map[string]*rucnaLetve) ([]arhiva.KvarPrograma, error) {
	r, err := u.Baza.Query(`SELECT letva, korak, vrijeme, vrsta FROM arhiva_biljeske
		WHERE velicina = 'vodostaj' AND vrsta <> '' ORDER BY letva, vrijeme`)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []arhiva.KvarPrograma
	vrste, uBazi := vrsteRucnog{koren: u.Koren, letve: map[string][]string{}}, minuteUBazi(letve)
	for r.Next() {
		var b models.ArhivaBiljeska
		if err := r.Scan(&b.Letva, &b.Korak, &b.Vrijeme, &b.Vrsta); err != nil {
			return nil, err
		}
		if uBazi[b.Letva][naMinutu(b.Vrijeme)] {
			continue
		}
		ide, err := vrste.zaRucni(b)
		if err != nil {
			return nil, err
		}
		if ide {
			out = append(out, redakBiljeske(b.Letva, IzvorRucnog, b.Vrijeme, napomenaBiljeske+models.NazivVrsteBiljeske(b.Vrsta)))
		}
	}
	return out, r.Err()
}

// vrsteRucnog pamti vrste ručnog niza po letvi, da se stablo čita jednom
// po letvi.
type vrsteRucnog struct {
	koren string
	letve map[string][]string
}

// zaRucni javlja daje li bilješka redak: vrsta joj nije na popisu
// pouzdanih ručnog očitanja, a korak joj je vrsta ručnog niza letve.
func (v vrsteRucnog) zaRucni(b models.ArhivaBiljeska) (bool, error) {
	if pouzdanaVrsta(b.Vrsta) {
		return false, nil
	}
	vrste, ima := v.letve[b.Letva]
	if !ima {
		var err error
		if vrste, err = arhiva.VrsteNiza(v.koren, b.Letva, IzvorRucnog, "vodostaj"); err != nil {
			return false, err
		}
		v.letve[b.Letva] = vrste
	}
	return slices.Contains(vrste, b.Korak), nil
}

// redakBiljeske je redak jednog trenutka niza. Popis vremena drži na
// minutu, pa redak pokriva očitanje s punom minutom.
func redakBiljeske(letva, izvor string, kad time.Time, napomena string) arhiva.KvarPrograma {
	t := kad.UTC().Truncate(time.Minute)
	return arhiva.KvarPrograma{Letva: letva, Izvor: izvor, Velicina: "vodostaj", Od: t, Do: &t,
		Napomena: napomena, Razlog: arhiva.RazlogBiljeska}.KaoUPopisu()
}

// izdvojenaRucna su trenuci ručnih očitanja letve koja su u zadnjem popisu
// kvarova programa stajala kao očitanja u bazi koja ne ulaze. Takvo
// očitanje pospremanje ne briše, pa kad ga u bazi više nema, obrisano je.
func izdvojenaRucna(stari []arhiva.KvarPrograma, letva string) map[int64]bool {
	out := map[int64]bool{}
	for _, k := range stari {
		if k.Letva == letva && k.Izvor == IzvorRucnog && k.Razlog == arhiva.RazlogBiljeska && strings.HasPrefix(k.Napomena, napomenaOcitanja) {
			out[k.Od.Unix()] = true
		}
	}
	return out
}
