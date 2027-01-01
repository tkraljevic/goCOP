package web

import (
	"fmt"
	"slices"
	"strings"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// porukaNakonBrisanja kaže što je obrisano i jesu li zapisi obnovljeni.
// Provjeru traži samo za ono što nije obnovljeno. Prvi rezultat je vrsta
// poruke („success” ili „error”).
func porukaNakonBrisanja(obrisano int, o repository.ObnovaNakonBrisanja, err error) (vrsta, poruka string) {
	verzija := obrisaneNeispravneVerzije(obrisano)
	if err != nil {
		return "error", fmt.Sprintf("%s, ali zapisi nisu obnovljeni iz povijesti izmjena: %v. Pokreni Obnovi zapise iz povijesti.", velikimSlovom(verzija), err)
	}
	vrsta, dijelovi := "success", []string{"Iz povijesti izmjena " + verzija + "."}
	if o.Obnovljeno > 0 {
		dijelovi = append(dijelovi, "Zapisi su obnovljeni iz povijesti izmjena.")
	}
	if n := o.NaPotvrdi; n > 0 {
		dijelovi = append(dijelovi, fmt.Sprintf("Promjena prava čeka potvrdu za %d %s i dotad ne vrijedi.", n, models.UzBrojHR(n, "račun ili dužnost", "računa ili dužnosti", "računa ili dužnosti")))
	}
	if n := o.Neuspjelo; n > 0 {
		vrsta = "error"
		dijelovi = append(dijelovi, fmt.Sprintf("%d %s. Program će pokušati ponovno uz sljedeću razmjenu, a dotad provjeri što se vidi.",
			n, models.UzBrojHR(n, "zapis nije obnovljen", "zapisa nisu obnovljena", "zapisa nije obnovljeno")))
	}
	if o.Ostaci {
		vrsta = "error"
		dijelovi = append(dijelovi, "Na ovom računalu možda je ostao zapis kojeg u povijesti izmjena više nema. Pokreni Obnovi zapise iz povijesti.")
	}
	if n, vrste := bezVerzije(o.BezVerzije); n > 0 {
		dijelovi = append(dijelovi, fmt.Sprintf("Bez ijedne ispravne verzije u povijesti izmjena ostalo je %d %s (%s). Program ih nije mijenjao, a drugim računalima ne idu dok ih netko ponovno ne spremi. Provjeri ih.",
			n, models.UzBrojHR(n, "zapis", "zapisa", "zapisa"), vrste))
	}
	return vrsta, strings.Join(dijelovi, " ")
}

// obrisaneNeispravneVerzije slaže glagol i imenicu uz broj obrisanih
// neispravnih verzija u poruci nakon čišćenja povijesti izmjena.
func obrisaneNeispravneVerzije(n int) string {
	return fmt.Sprintf("%s %d %s",
		models.UzBrojHR(n, "obrisana je", "obrisane su", "obrisano je"),
		n,
		models.UzBrojHR(n, "neispravna verzija", "neispravne verzije", "neispravnih verzija"))
}

// bezVerzije zbroji zapise i složi njihove vrste riječima, npr. „Letve: 2,
// Očitanja: 1”; vrsta koju program ne zna imenovati ide u „ostalo”
func bezVerzije(poVrsti map[string]int) (ukupno int, vrste string) {
	poNazivu := map[string]int{}
	for entitet, n := range poVrsti {
		naziv := naziviVrstaKnjige[entitet]
		if naziv == "" {
			naziv = "ostalo"
		}
		poNazivu[naziv] += n
		ukupno += n
	}
	var out []string
	for naziv, n := range poNazivu {
		out = append(out, fmt.Sprintf("%s: %d", naziv, n))
	}
	slices.Sort(out)
	return ukupno, strings.Join(out, ", ")
}
