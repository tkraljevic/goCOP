// Slaganje datoteka iz pročitanog izvoza. Stoji u paketu, ne u naredbi, jer
// isti oblik mora nastati i kad datoteku pošalje čovjek iz preglednika: dva
// zapisivača za isti podatak razišla bi se prvom izmjenom.
package his2000

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"

	"gocop/internal/models"
)

// ZaglavljeKrivulja je prvi redak datoteke krivulja.
const ZaglavljeKrivulja = models.ZaglavljeDatotekeKrivulja

// KrivuljeCSV slaže datoteku krivulja iz pročitanog izvoza, kakva nastane
// kad letva krivulja dosad nije imala. Zadnjoj krivulji kraj ostaje otvoren
// (zatvoriKrajeve).
func KrivuljeCSV(s *Sadrzaj) []byte {
	return zapisiRazdoblja(zatvoriKrajeve(spoji(nil, s.razdoblja())))
}

// BrojOdsjecaka je koliko odsječaka nose sve krivulje zajedno.
func BrojOdsjecaka(s *Sadrzaj) int {
	n := 0
	for _, k := range s.Krivulje {
		n += len(k.Odsjecci)
	}
	return n
}

// ProfilCSV slaže datoteku jedne snimke poprečnog profila korita.
//
// Uz točke ide i zaglavlje s datumom, vodostajem pri mjerenju i kotom nule:
// bez njih se ne zna na što se visine odnose, a snimka bez toga nije podatak
// nego niz brojeva.
func ProfilCSV(p *Profil) []byte {
	var b bytes.Buffer
	kota := p.KotaNule
	if p.Sustav != "" {
		kota += " " + p.Sustav
	}
	fmt.Fprintf(&b, "# poprečni profil korita, mjereno %s, vodostaj pri mjerenju %d cm, kota nule %s\n",
		p.Datum.Format("2006-01-02"), p.Vodostaj, kota)
	fmt.Fprintln(&b, "stacionaza_m;visina_m")
	for _, t := range p.Tocke {
		fmt.Fprintf(&b, "%s;%s\n", t.Stacionaza, t.Visina)
	}
	return b.Bytes()
}

// ImeProfila je naziv pod kojim snimka stoji u stablu. Datum mjerenja je u
// imenu jer snimka i jest jedan dan: dvije snimke istog dana su ista snimka.
func ImeProfila(letva string, p *Profil) string {
	return fmt.Sprintf("%s_profil_%s.csv", letva, p.Datum.Format("2006-01-02"))
}

// PrepoznajSustav kaže u kojem su sustavu kote snimke (TRST ili HVRS71),
// usporedbom njezine kote nule s onima koje letva vodi. Razlika između sustava
// je na Dravi dvadesetak centimetara, a mjerenja se podudaraju na milimetre, pa
// je pola centimetra dovoljno široka mjera. Prazno znači da se kota ne poklapa
// ni s jednom. Tada se ne nagađa: snimka je s druge letve, letvi je premještena
// nula ili je kota krivo prepisana.
func PrepoznajSustav(kotaSnimke string, stara, nova float64) string {
	k, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(kotaSnimke), ",", "."), 64)
	if err != nil || k == 0 {
		return ""
	}
	switch {
	case blizuKote(k, stara):
		return models.ZeroDatumSystemOld
	case blizuKote(k, nova):
		return models.ZeroDatumSystemNew
	}
	return ""
}

// blizuKote javlja poklapa li se kota nule snimke s upisanom kotom letve unutar
// pola centimetra.
func blizuKote(k, kota float64) bool {
	const dopusteno = 0.005 // pola centimetra
	return kota != 0 && math.Abs(k-kota) <= dopusteno
}
