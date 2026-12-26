package arhiva

// Ispravljeni niz je vodostaj živog izvora ispravljen po ručnom očitanju
// (ispravak telemetrije, Odluke (21. 11. 2026.)). Ulaže se uz izvorni niz,
// pod istim izvorom s nastavkom -ispravljeno, i samo za sate u kojima je
// ispravak vrijedio. Izvorni niz i dalje drži što je izvor rekao, a u spoju
// ispravljeni vodostaj stoji umjesto njega (ispraviSatne, Odluke (19. 12.
// 2026.)). Treba ga i popis starih očitanja kojih u bazi čvora više nema
// (plan optimizacije diska, korak 4), da pokaže isti vodostaj koji je
// čovjek vidio dok je očitanje bilo u bazi.

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"gocop/internal/trajno"
)

// NastavakIspravljeno je oznaka izvora ispravljenog po ručnom očitanju.
const NastavakIspravljeno = "-ispravljeno"

// napomenaIspravljeno stoji uz takav izvor na popisu izvora.
const napomenaIspravljeno = "vodostaj ispravljen po ručnom očitanju, samo sati s ispravkom; u spojenom nizu stoji umjesto vrijednosti uređaja"

// napomenaPrijeSpoja je napomena iz vremena kad ispravljeni vodostaj nije
// ulazio u spoj; arhiva koja je ima dobije novu.
const napomenaPrijeSpoja = "vodostaj ispravljen po ručnom očitanju, samo sati s ispravkom; ne ulazi u spoj"

// JeIspravljeno javlja je li izvor ispravljen po ručnom očitanju.
func JeIspravljeno(izvor string) bool { return strings.HasSuffix(izvor, NastavakIspravljeno) }

// Ispravljeni je izvor pod kojim se ulaže ispravljeni vodostaj izvora.
func Ispravljeni(izvor string) string { return izvor + NastavakIspravljeno }

// PrepisiSate zamijeni zadanim retcima retke niza u trenucima za koje
// mijenja javlja istinu, a ostale ostavi. Ispravak se mijenja i unatrag, kad
// stigne ručno očitanje, pa sat kojem je u međuvremenu ukinut, i zato nije
// među zadanim retcima, nestane iz niza. Niz koji ostane bez ijednog retka
// makne se iz stabla. Nepromijenjen niz se ne prepisuje.
func PrepisiSate(koren, sliv, letva, izvor, velicina, vrsta string, mijenja func(time.Time) bool, redci []Redak) error {
	return zamijeniRetke(koren, sliv, letva, izvor, velicina, vrsta, func(stare []Redak) []Redak {
		return prepisani(stare, redci, mijenja)
	})
}

// MakniRetke makne iz niza retke zadanih trenutaka, a ostale ostavi. Niz
// koji ostane bez ijednog retka makne se iz stabla, a prije toga ide na
// popis ispražnjenih (zabiljeziIspraznjen), da ga gradnja makne i iz
// arhive. Kad se to ne da zapisati, niz ostaje kakav jest. Nepromijenjen
// niz se ne prepisuje, a niza kojeg nema nema ni što maknuti.
func MakniRetke(koren, sliv, letva, izvor, velicina, vrsta string, trenuci []time.Time) error {
	makni := make(map[int64]bool, len(trenuci))
	for _, t := range trenuci {
		makni[t.Unix()] = true
	}
	var popis error
	err := zamijeniRetke(koren, sliv, letva, izvor, velicina, vrsta, func(stare []Redak) []Redak {
		ostaju := slices.DeleteFunc(slices.Clone(stare), func(r Redak) bool { return makni[r.Vrijeme.Unix()] })
		if len(stare) == 0 || len(ostaju) > 0 {
			return ostaju
		}
		if popis = zabiljeziIspraznjen(koren, ispraznjen{letva, izvor, velicina, vrsta}, time.Now()); popis != nil {
			return stare
		}
		return ostaju
	})
	return errors.Join(popis, err)
}

// zamijeniRetke upiše niz kakav daje nove iz zatečenih redaka u stablu.
// Niz koji ostane bez ijednog retka makne se iz stabla, a nepromijenjen se
// ne prepisuje. Od čitanja do upisa drži redUpisa, da dopuna istog niza u isto
// vrijeme ne izgubi što je dodala; nove zato ne smije ni čitati ni pisati niz.
func zamijeniRetke(koren, sliv, letva, izvor, velicina, vrsta string, nove func([]Redak) []Redak) error {
	if err := ProvjeriDjelove(letva, izvor, velicina, vrsta); err != nil {
		return err
	}
	mapa, err := MapaLetve(koren, sliv, letva)
	if err != nil {
		return err
	}
	redUpisa.Lock()
	defer redUpisa.Unlock()
	stare, err := postojeciRedci(koren, sliv, letva, izvor, velicina, vrsta)
	if err != nil {
		return fmt.Errorf("niz nije prepisan, jer se zatečeni niz u stablu ne da pročitati do kraja: %w", err)
	}
	return upisiZamijenjene(koren, sliv, letva, izvor, velicina, vrsta, mapa, stare, nove(stare))
}

// upisiZamijenjene upiše nove retke niza umjesto zatečenih; zove se dok
// pozivatelj drži redUpisa.
func upisiZamijenjene(koren, sliv, letva, izvor, velicina, vrsta, mapa string, stare, nove []Redak) error {
	switch {
	case istiRedci(stare, nove):
		return nil
	case len(nove) == 0:
		return makniDatotekeNiza(mapa, letva, izvor, velicina, vrsta)
	}
	_, err := upisi(koren, sliv, letva, izvor, velicina, vrsta, nove)
	return err
}

// prepisani su retci niza nakon prepisa, po vremenu: zatečeni u trenucima
// koji se ne mijenjaju i novi u onima koji se mijenjaju.
func prepisani(stare, redci []Redak, mijenja func(time.Time) bool) []Redak {
	po := map[int64]Redak{}
	for _, r := range stare {
		if !mijenja(r.Vrijeme) {
			po[r.Vrijeme.Unix()] = r
		}
	}
	for _, r := range redci {
		if mijenja(r.Vrijeme) {
			po[r.Vrijeme.Unix()] = r
		}
	}
	out := make([]Redak, 0, len(po))
	for _, r := range po {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Vrijeme.Before(out[j].Vrijeme) })
	return out
}

// istiRedci javlja nosi li niz u stablu točno nove retke, istim redom.
func istiRedci(stare, nove []Redak) bool {
	if len(stare) != len(nove) {
		return false
	}
	for i := range stare {
		if !stare[i].Vrijeme.Equal(nove[i].Vrijeme) || stare[i].Vrijednost != nove[i].Vrijednost {
			return false
		}
	}
	return true
}

// makniDatotekeNiza miče sve datoteke niza iz mape letve. Datoteka koja je
// već nestala nije greška; nečitljiva mapa vraća grešku.
func makniDatotekeNiza(mapa, letva, izvor, velicina, vrsta string) error {
	puts, err := DatotekePoUzorku(mapa, strings.Join([]string{letva, izvor, velicina, vrsta}, "_")+"_*.csv")
	if err != nil {
		return err
	}
	greske := obrisiPutanje(puts)
	trajno.SpustiMapu(mapa)
	return greske
}

func obrisiPutanje(puts []string) error {
	var greske error
	for _, p := range puts {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			greske = errors.Join(greske, err)
		}
	}
	return greske
}

// jeIspravljeniNiz javlja je li sirotan ispravljeni niz (-ispravljeno), a ne
// snimka ili krivulja.
func jeIspravljeniNiz(o Sirotan) bool {
	return JeIspravljeno(o.Izvor) && !o.Snimka && !o.Krivulje
}

// bezIspravljenihSirotana preskače ispravljene nizove bez datoteke bez
// diranja baze; briše ih tek slaganje arhive (makniIspravljeneBezDatoteke).
func bezIspravljenihSirotana(sirotani []Sirotan) []Sirotan {
	out := sirotani[:0]
	for _, o := range sirotani {
		if !jeIspravljeniNiz(o) {
			out = append(out, o)
		}
	}
	return out
}

// makniIspravljeneBezDatoteke briše iz arhive ispravljene nizove kojima je
// datoteka nestala iz stabla, a sirotane ostale vraća. Takav niz nastaje samo
// ulaganjem uz izvorni niz iste letve, pa s datotekom i nestaje: ispravak mu
// je ukinut. Ostale sirotane i dalje miče čovjek (Sirotan).
func makniIspravljeneBezDatoteke(db Izvrsitelj, sirotani []Sirotan) ([]Sirotan, error) {
	out := sirotani[:0]
	for _, o := range sirotani {
		if !jeIspravljeniNiz(o) {
			out = append(out, o)
			continue
		}
		if err := makniIspravljeni(db, o); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// makniIspravljeni briše jedan ispravljeni niz s očitanjima (makniNiz) i
// letvu ponovno spoji, da u spoj umjesto njega dođe vrijednost uređaja. Ide
// u jednoj transakciji: idući put niza više nema, pa bi ukinuti ispravak
// ostao u spoju.
func makniIspravljeni(db Izvrsitelj, o Sirotan) error {
	return uTransakcijiBaze(db, func(q Izvrsitelj) error {
		if err := makniNiz(q, o, "ispravljenog niza"); err != nil {
			return err
		}
		if _, err := SpojiU(q, o.Letva); err != nil {
			return fmt.Errorf("spajanje letve %s bez ukinutog ispravka: %w", o.Letva, err)
		}
		return nil
	})
}

// makniNiz briše jedan niz s očitanjima. Ostali nizovi skupine možda su već
// maknuti, pa je ovo mogao biti zadnji niz skupine; tada skupina ide na
// popis maknutih. Brisanje i popis idu u istoj transakciji: niz obrisan bez
// zapisa iduća gradnja više ne vidi, pa se zapis ne bi nikad upisao. Što je
// niz, kaže sto u porukama o grešci.
func makniNiz(db Izvrsitelj, o Sirotan, sto string) error {
	return uTransakcijiBaze(db, func(q Izvrsitelj) error {
		for _, upit := range brisanjeNiza {
			if _, err := q.Exec(upit, o.Letva, o.Izvor, o.Velicina, o.Vrsta); err != nil {
				return fmt.Errorf("brisanje %s %s · %s: %w", sto, o.Letva, o.Izvor, err)
			}
		}
		if err := zapamtiMaknutu(q, o.Letva, osnovnaSkupina(o.Izvor, o.Velicina, o.Vrsta)); err != nil {
			return fmt.Errorf("popis maknutih uz brisanje %s %s · %s: %w", sto, o.Letva, o.Izvor, err)
		}
		return nil
	})
}

// uTransakcijiBaze radi f u jednoj transakciji kad je q baza (uTransakciji).
// Kad je q već transakcija, f radi u njoj.
func uTransakcijiBaze(q Izvrsitelj, f func(Izvrsitelj) error) error {
	if db, ok := q.(*sql.DB); ok {
		return uTransakciji(db, f)
	}
	return f(q)
}

// brisanjeNiza su naredbe koje brišu jedan niz s očitanjima, po letvi,
// izvoru, veličini i vrsti.
var brisanjeNiza = []string{
	`DELETE FROM ocitanja WHERE niz IN (SELECT id FROM nizovi WHERE letva=? AND izvor=? AND velicina=? AND vrsta=?)`,
	`DELETE FROM nizovi WHERE letva=? AND izvor=? AND velicina=? AND vrsta=?`,
}
