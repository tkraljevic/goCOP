package web

import (
	"strings"

	"gocop/internal/prognoza"
)

// ocjenaKise razdvaja međuslivove koji se mogu ocijeniti od onih bez podataka
// o kiši, bez povijesti (pragova) za usporedbu ili s nepotpunom kišom.
type ocjenaKise struct {
	ocijenjeno   int
	bezPodataka  []string
	bezUsporedbe []string
	nepotpuni    []string
}

func (o *ocjenaKise) dodaj(ime string, st prognoza.StanjeSliva) {
	switch {
	case st.Razina > 0 || (st.Ima && st.Pragovi.Ima()):
		o.ocijenjeno++
		if st.NepotpunaOcjena() {
			o.nepotpuni = append(o.nepotpuni, ime)
		}
	case !st.Ima:
		o.bezPodataka = append(o.bezPodataka, ime)
	default:
		o.bezUsporedbe = append(o.bezUsporedbe, ime)
	}
}

func ocjeniSlivove(slivovi []SlivUKisi) ocjenaKise {
	var o ocjenaKise
	for _, s := range slivovi {
		o.dodaj(imeSliva(s), s.StanjeSliva)
	}
	return o
}

func ocjeniStanjaKise(stanja []prognoza.StanjeSliva) ocjenaKise {
	var o ocjenaKise
	for _, st := range stanja {
		o.dodaj(st.Sliv, st)
	}
	return o
}

// neocijenjeno je rečenica kad nijedan sliv nema ni podatke ni usporedbu.
func (o ocjenaKise) neocijenjeno(prefiks string) string {
	return prefiks + ": " + razlogNeocijenjene(o.bezPodataka, o.bezUsporedbe) + "."
}

func razlogNeocijenjene(bezPodataka, bezUsporedbe []string) string {
	switch {
	case len(bezPodataka) > 0 && len(bezUsporedbe) > 0:
		return "za dio slivova podaci o kiši nisu stigli, a za ostale nema povijesti za usporedbu"
	case len(bezUsporedbe) > 0:
		return "nema povijesti s kojom bi se kiša usporedila"
	default:
		return "podaci o kiši nisu stigli"
	}
}

// napomena navodi slivove koji se ne mogu ocijeniti ili kojima kiša nije
// potpuna kad je ostatak ocijenjen.
func (o ocjenaKise) napomena() string {
	var dijelovi []string
	switch {
	case len(o.bezPodataka) > 0 && len(o.bezUsporedbe) > 0:
		dijelovi = append(dijelovi, "Ne može se ocijeniti: nema podataka o kiši ("+strings.Join(o.bezPodataka, ", ")+
			"), nema povijesti za usporedbu ("+strings.Join(o.bezUsporedbe, ", ")+").")
	case len(o.bezPodataka) > 0:
		dijelovi = append(dijelovi, "Ne može se ocijeniti (nema podataka o kiši): "+strings.Join(o.bezPodataka, ", ")+".")
	case len(o.bezUsporedbe) > 0:
		dijelovi = append(dijelovi, "Ne može se ocijeniti (nema povijesti za usporedbu): "+strings.Join(o.bezUsporedbe, ", ")+".")
	}
	if len(o.nepotpuni) > 0 {
		dijelovi = append(dijelovi, "Kiša nije potpuna (nedostaje dan podataka): "+strings.Join(o.nepotpuni, ", ")+".")
	}
	return strings.Join(dijelovi, " ")
}

// praznaKarticaKise vraća stanje kartice Jače oborine kad nema redaka jake kiše.
func praznaKarticaKise(p kisaSlivovaPodaci, o ocjenaKise) *PraznaKartica {
	switch {
	case p.Greska != "":
		return &PraznaKartica{Vrsta: PraznoNedostupno, Tekst: p.Greska}
	case o.ocijenjeno == 0:
		return &PraznaKartica{Vrsta: PraznoNedostupno, Tekst: o.neocijenjeno("Jača kiša se ne može ocijeniti")}
	case o.napomena() != "":
		return &PraznaKartica{Vrsta: PraznoNedostupno, Tekst: "Nema jače kiše. " + o.napomena()}
	default:
		return &PraznaKartica{Vrsta: PraznoGotovo, Tekst: "Nema jače kiše."}
	}
}

// postaviOcjenuKise puni poruku kad se pločica kiše po slivovima ne može
// ocijeniti u cijelosti ili za dio slivova.
func postaviOcjenuKise(p *kisaSlivovaPodaci) {
	if p.Greska != "" {
		return
	}
	o := ocjeniSlivove(p.Slivovi)
	if o.ocijenjeno == 0 {
		p.Neocijenjeno = o.neocijenjeno("Jača kiša se ne može ocijeniti")
		return
	}
	p.Djelomicno = o.napomena()
}

// spojiNapomenuKise dodaje rečenici o kiši popis slivova za koje se ne zna.
func spojiNapomenuKise(osnova, napomena string) string {
	if napomena == "" {
		return osnova
	}
	return osnova + " " + napomena
}
