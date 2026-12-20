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
// trenutke kojih u bazi više nema (nalaz pregleda #1123). Vrijednost koju
// je svježa upisala iz pouzdanog očitanja (popis upisanih) ne izdvaja se ni
// kad pospremanje to očitanje obriše, a vrijeme sada kaže dokle pospremanje
// ne briše (pocetakPrepisa). Kad se baza, popis upisanih ili stablo ne da
// pročitati, ostaju stari retci, a greška se javi.
func (u *Ulagac) retciBiljeski(sada time.Time, stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	out, err := u.sviRetciBiljeski(pocetakPrepisa(sada), stari)
	if err != nil {
		return slices.DeleteFunc(slices.Clone(stari), func(k arhiva.KvarPrograma) bool { return k.Razlog != arhiva.RazlogBiljeska }),
			fmt.Errorf("retci bilješki: %w", err)
	}
	return out, nil
}

// sviRetciBiljeski su retci iz ručnih očitanja u bazi i iz bilježaka arhive.
func (u *Ulagac) sviRetciBiljeski(prepis time.Time, stari []arhiva.KvarPrograma) ([]arhiva.KvarPrograma, error) {
	letve, err := u.rucnaSvihLetava()
	if err != nil {
		return nil, err
	}
	popis, err := citajPopisRucnih(u.Koren)
	if err != nil {
		return nil, err
	}
	arh, err := u.retciBiljeskiArhive(letve, popis)
	return append(retciOcitanja(letve, popis, prepis, stari), arh...), err
}

// rucnoOcitanje je ručno očitanje vodostaja u bazi: trenutak, vodostaj
// (kad je broj), kvaliteta, vrsta bilješke i ulazi li u račun
// (models.RucnoZaRacun).
type rucnoOcitanje struct {
	kad              time.Time
	cm               sql.NullFloat64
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
		if err := r.Scan(&letva, &o.kad, &o.cm, &o.kvaliteta, &o.vrsta); err != nil {
			return nil, err
		}
		o.ulazi = o.cm.Valid && models.RucnoZaRacun(o.kvaliteta, o.vrsta, o.cm.Float64)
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

// uBazi javlja ima li letva u bazi ručno očitanje iz točno tog trenutka.
func (l *rucnaLetve) uBazi(t int64) bool {
	return l != nil && imaTrenutak(l.zadnje, t)
}

// imaTrenutak javlja ima li popis po trenutku trenutak t.
func imaTrenutak(m map[int64]int, t int64) bool {
	_, ima := m[t]
	return ima
}

// retciOcitanja su retci za ručna očitanja u bazi čiji vodostaj ne smije u
// račun (models.RucnoZaRacun), dok su u bazi. Redak drži minutu, a gradnja
// njime izdvaja samo vrijednost iz pune minute (hh:mm:00), pa ga dobiva
// samo očitanje iz pune minute: drugo bi izdvojilo tuđu vrijednost (nalaz
// pregleda #1123). Pod ručnim nizom redak nastaje samo kad je isključeno
// upravo ono očitanje koje rucna stavlja u stablo, a u stablu može biti
// njegova vrijednost (moguceUStablu). Preračunato dobije redak i pod
// nizom preračuna, jer je moglo biti uloženo i ondje.
func retciOcitanja(letve map[string]*rucnaLetve, popis popisRucnih, prepis time.Time, stari []arhiva.KvarPrograma) []arhiva.KvarPrograma {
	var out []arhiva.KvarPrograma
	for _, letva := range slices.Sorted(maps.Keys(letve)) {
		upisana := upisanaLetve{vrijednosti: popis[letva], prepis: prepis.Unix(), izdvojena: izdvojenaRucna(stari, letva)}
		out = append(out, letve[letva].retci(letva, upisana)...)
	}
	return out
}

// upisanaLetve su ručna očitanja letve iz popisa upisanih, trenutak od
// kojeg pospremanje ručno očitanje ne briše (prepis) i trenuci koje je
// zadnji popis kvarova već izdvajao kao očitanja u bazi koja ne ulaze.
type upisanaLetve struct {
	vrijednosti map[int64]float64
	prepis      int64
	izdvojena   map[int64]bool
}

// retci su retci jedne letve (retciOcitanja), najviše jedan po trenutku i
// nizu.
func (l *rucnaLetve) retci(letva string, upisana upisanaLetve) []arhiva.KvarPrograma {
	vec := map[string]bool{}
	var out []arhiva.KvarPrograma
	for i, o := range l.sva {
		for _, izvor := range l.izvoriRetka(i, upisana) {
			if k := fmt.Sprint(izvor, o.kad.Unix()); !vec[k] {
				vec[k] = true
				out = append(out, redakBiljeske(letva, izvor, o.kad, napomenaOcitanja+zastoNeUlazi(o.kvaliteta, o.vrsta)))
			}
		}
	}
	return out
}

// izvoriRetka su nizovi pod kojima isključeno ručno očitanje iz pune
// minute dobiva redak: ručni niz kad je ono zadnje upisano u svom trenutku
// i u stablu može biti njegova vrijednost, i niz preračuna za preračunato.
func (l *rucnaLetve) izvoriRetka(i int, upisana upisanaLetve) []string {
	o := l.sva[i]
	if o.ulazi || o.kad.Unix()%60 != 0 {
		return nil
	}
	var out []string
	if l.zadnje[o.kad.Unix()] == i && o.moguceUStablu(upisana) {
		out = append(out, IzvorRucnog)
	}
	if o.kvaliteta == models.QualityReconstructed {
		out = append(out, izvorPreracuna)
	}
	return out
}

// moguceUStablu javlja može li u stablu biti vrijednost koju ovo očitanje
// isključuje. Ista vrijednost u popisu upisanih znači da je očitanje
// poslije upisa postalo isključeno. Druga vrijednost znači ili da je
// operater očitanje ispravio, ili da je došla iz drugog, pouzdanog očitanja
// iz istog trenutka koje je pospremanje u međuvremenu obrisalo, pa ostaje u
// arhivi. Pospremanje ne briše od trenutka prepis, pa je razlika ondje
// ispravak i vrijednost se izdvaja, a jednom izdvojen trenutak ostaje
// izdvojen i kad postane stariji (drugi pregled #1123). Ispravak starijeg
// očitanja koje još nije pospremljeno svježa ne razlikuje od pospremanja.
func (o rucnoOcitanje) moguceUStablu(upisana upisanaLetve) bool {
	t := o.kad.Unix()
	v, upisano := upisana.vrijednosti[t]
	return !upisano || o.cm.Valid && o.cm.Float64 == v || t >= upisana.prepis || upisana.izdvojena[t]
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
// izvor stoji, pa redak dira samo ručni niz. Bilješka trenutka u kojem je
// u bazi ručno očitanje ili u koji je svježa upisala vrijednost pouzdanog
// očitanja ne daje redak: vrijedi baza (retciOcitanja), jer ulaganje staru
// bilješku ne briše kad operater očitanje ispravi na pouzdano, a ni
// pospremanje kad ispravljeno očitanje obriše (bezRetka).
func (u *Ulagac) retciBiljeskiArhive(letve map[string]*rucnaLetve, popis popisRucnih) ([]arhiva.KvarPrograma, error) {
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
		if bezRetka(b, letve[b.Letva], popis[b.Letva]) {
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

// bezRetka javlja da bilješka arhive ne daje redak: trenutak joj nije puna
// minuta, pa redak ne bi pogodio njezinu vrijednost, u bazi je ručno
// očitanje iz tog trenutka ili je svježa u njega upisala vrijednost
// pouzdanog očitanja.
func bezRetka(b models.ArhivaBiljeska, l *rucnaLetve, upisana map[int64]float64) bool {
	t := b.Vrijeme.Unix()
	_, upisano := upisana[t]
	return t%60 != 0 || l.uBazi(t) || upisano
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
