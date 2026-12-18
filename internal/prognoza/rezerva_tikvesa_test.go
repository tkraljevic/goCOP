package prognoza

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/plato"
)

// Tikveš bez Osijeka (Odluke (18. 12. 2026.)): kad je mjerni uređaj Osijeka u
// kvaru, Osijek ne smije biti ulaz drugima, pa se Tikveš računa iz Batine i
// Belišća. Kad ni Belišće nije svježe, računa se iz Batine i Aljmaša. Računi
// se slažu iz prave tablice lanca i rezervi.
func TestRezervaTikvesaBezOsijeka(t *testing.T) {
	inacice := map[string][][]Pojas{}
	for _, letva := range []string{"osijek", "tikves"} {
		putovi := append([][]string{racuniLanca()[letva].Ulazi}, Rezerve[letva]...)
		for i, ulazi := range putovi {
			var u []Ulaz
			for _, x := range ulazi {
				u = append(u, Ulaz{Letva: x, Velicina: "vodostaj", Nagib: 1})
			}
			inacice[letva] = append(inacice[letva], []Pojas{{Letva: letva, Velicina: "vodostaj", Od: -1000, Do: 1000,
				Ulazi: u, Inacica: i, R: 0.9, Rasap: 5}})
		}
	}
	niz := func(do int64) Niz { return ravanNiz(do-200, do, 100, 0) }
	nizovi := map[Izvor]Niz{}
	for _, l := range []string{"batina", "belisce", "aljmas", "dravaszabolcs", "dalj", "osijek", "tikves"} {
		nizovi[Izvor{l, "vodostaj"}] = niz(1000)
	}
	kvar := []KvarMjerila{{Letva: "osijek", Kvar: plato.Kvar{Vrsta: plato.Odskocio, Od: time.Unix(995*3600, 0),
		Do: time.Unix(1000*3600, 0), Traje: true}}}

	_, izbor := odaberiInacice(inacice, nizovi, 0, nil, kvar)
	if iz := izbor["tikves"]; iz.Inacica != 1 || !strings.HasPrefix(iz.Opis, "rezerva: batina + belisce umjesto batina + osijek; osijek: kvar") {
		t.Errorf("Tikveš uz Osijek u kvaru: %+v", iz)
	}

	nizovi[Izvor{"belisce", "vodostaj"}] = niz(980)
	_, izbor = odaberiInacice(inacice, nizovi, 0, nil, kvar)
	if iz := izbor["tikves"]; iz.Inacica != 2 || !strings.HasPrefix(iz.Opis, "rezerva: batina + aljmas umjesto batina + osijek") {
		t.Errorf("Tikveš bez Osijeka i Belišća: %+v", iz)
	}
}
