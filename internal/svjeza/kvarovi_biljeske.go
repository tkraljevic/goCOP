package svjeza

import (
	"fmt"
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
const izvorPreracuna = "preracun-cop"

// napomenaOcitanja je početak napomene retka koji je nastao iz ručnog
// očitanja u bazi čvora; iza nje stoji zašto vodostaj ne ulazi. Ostali
// retci s razlogom arhiva.RazlogBiljeska su iz bilježaka arhive.
const napomenaOcitanja = "očitanje u bazi: "

// napomenaBiljeske je početak napomene retka iz bilješke arhive.
const napomenaBiljeske = "bilješka arhive: "

// retciBiljeski su retci za ručna očitanja u bazi čiji vodostaj ne smije u
// račun i za bilješke arhive koje kažu da ručna vrijednost nije pouzdana.
// Kad se baza ili stablo ne da pročitati, ostaju stari retci, a greška se
// javi.
func (u *Ulagac) retciBiljeski(stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	out, err := u.retciOcitanja()
	if err == nil {
		var arh []arhiva.KvarPrograma
		arh, err = u.retciBiljeskiArhive()
		out = append(out, arh...)
	}
	if err != nil {
		return slices.DeleteFunc(slices.Clone(stari), func(k arhiva.KvarPrograma) bool { return k.Razlog != arhiva.RazlogBiljeska }),
			fmt.Errorf("retci bilješki: %w", err)
	}
	return out, nil
}

// retciOcitanja su retci za ručna očitanja u bazi čiji vodostaj ne smije u
// račun (models.RucnoZaRacun), dok su u bazi. Redak ide pod ručni niz, a za
// preračunato i pod niz preračuna, jer je takvo očitanje moglo biti uloženo
// i ondje.
func (u *Ulagac) retciOcitanja() ([]arhiva.KvarPrograma, error) {
	uvjet, args := models.UvjetRucnogZaRacun("r")
	r, err := u.Baza.Query(`SELECT s.code, r.measured_at, r.quality, r.vrsta_biljeske
		FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE r.source = ? AND r.level_cm IS NOT NULL AND NOT `+uvjet+`
		ORDER BY s.code, r.measured_at`, append([]any{models.ReadingSourceManual}, args...)...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []arhiva.KvarPrograma
	for r.Next() {
		var letva, kvaliteta, vrsta string
		var kad time.Time
		if err := r.Scan(&letva, &kad, &kvaliteta, &vrsta); err != nil {
			return nil, err
		}
		napomena := napomenaOcitanja + zastoNeUlazi(kvaliteta, vrsta)
		out = append(out, redakBiljeske(letva, IzvorRucnog, kad, napomena))
		if kvaliteta == models.QualityReconstructed {
			out = append(out, redakBiljeske(letva, izvorPreracuna, kad, napomena))
		}
	}
	return out, r.Err()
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
// izvor stoji, pa redak dira samo ručni niz.
func (u *Ulagac) retciBiljeskiArhive() ([]arhiva.KvarPrograma, error) {
	r, err := u.Baza.Query(`SELECT letva, korak, vrijeme, vrsta FROM arhiva_biljeske
		WHERE velicina = 'vodostaj' AND vrsta <> '' ORDER BY letva, vrijeme`)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []arhiva.KvarPrograma
	vrste := vrsteRucnog{koren: u.Koren, letve: map[string][]string{}}
	for r.Next() {
		var b models.ArhivaBiljeska
		if err := r.Scan(&b.Letva, &b.Korak, &b.Vrijeme, &b.Vrsta); err != nil {
			return nil, err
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
