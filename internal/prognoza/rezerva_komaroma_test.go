package prognoza

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/plato"
)

// Komárom bez Wildungsmauera (Odluke (18. 12. 2026.)): kad Wildungsmauer
// stane ili mu je mjerni uređaj u kvaru, Nagybajcs drži svoje zadnje mjerenje,
// a Komárom se računa samo iz Nagybajcsa. Računi se slažu iz prave tablice
// lanca i rezervi.
func TestRezervaKomaromaBezWildungsmauera(t *testing.T) {
	inacice := map[string][][]Pojas{}
	for _, letva := range []string{"nagybajcs", "komarom"} {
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
	nizovi := func(wildungsmauer int64) map[Izvor]Niz {
		return map[Izvor]Niz{{"wildungsmauer", "vodostaj"}: niz(wildungsmauer), {"nagybajcs", "vodostaj"}: niz(1000),
			{"komarom", "vodostaj"}: niz(1000)}
	}
	kvar := []KvarMjerila{{Letva: "wildungsmauer", Kvar: plato.Kvar{Vrsta: plato.Odskocio, Od: time.Unix(995*3600, 0),
		Do: time.Unix(1000*3600, 0), Traje: true}}}

	for ime, c := range map[string]struct {
		nizovi  map[Izvor]Niz
		kvarovi []KvarMjerila
	}{
		"Wildungsmauer stao":    {nizovi(980), nil},
		"Wildungsmauer u kvaru": {nizovi(1000), kvar},
	} {
		_, izbor := odaberiInacice(inacice, c.nizovi, 0, nil, c.kvarovi)
		if izbor["nagybajcs"].Inacica != -1 {
			t.Errorf("%s: Nagybajcs nije zadržao zadnje mjerenje: %+v", ime, izbor["nagybajcs"])
		}
		if iz := izbor["komarom"]; iz.Inacica != 2 || !strings.HasPrefix(iz.Opis, "rezerva: nagybajcs umjesto nagybajcs + wildungsmauer") {
			t.Errorf("%s: Komárom: %+v", ime, iz)
		}
	}
}
