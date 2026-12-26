package godisnjak

import (
	"fmt"
	"path/filepath"
	"sort"
	"time"

	"gocop/internal/arhiva"
)

// Izvor je oznaka pod kojom nizovi iz godišnjaka stoje u stablu.
const Izvor = "hidmet"

// Niz kaže što bi upis jedne letve promijenio u nizu koji arhiva već ima.
type Niz struct {
	Letva string
	arhiva.RazlikaUpisa
	// Greska kaže zašto se zatečeni niz ne da pročitati do kraja; dopuna ga
	// tada odbije.
	Greska string
}

// nizLetve su dani jedne letve iz svih godišnjaka, spremni za upis.
type nizLetve struct {
	letva, sliv string
	redci       []arhiva.Redak
}

// dopuni upiše dane svake letve u njezin niz. Dan kojeg u ovim godišnjacima
// nema ostaje kakav je bio: prije je uvoz 1990. i 1992. obrisao 1991., jer je
// raspon godina u imenu datoteke bio isti. Sve se letve provjere prije prvog
// upisa, da uvoz ne stane napola.
func (z Zadatak) dopuni(dani map[string]map[Dan2]int, ishod *Ishod, pisi func(string, ...any)) error {
	nizovi := z.poLetvi(dani)
	for _, n := range nizovi {
		pisi("\n%-10s %6d dana, %d.-%d.\n", n.letva, len(n.redci), n.redci[0].Vrijeme.Year(), n.redci[len(n.redci)-1].Vrijeme.Year())
		ishod.Letve = append(ishod.Letve, n.letva)
		nu, err := z.usporedi(n)
		if err != nil {
			return err
		}
		ishod.Nizovi = append(ishod.Nizovi, nu)
	}
	if z.Probno {
		pisi("\nproba — ništa nije zapisano\n")
		return nil
	}
	for i, n := range nizovi {
		put, err := arhiva.Dopuni(z.Koren, n.sliv, n.letva, Izvor, "vodostaj", "srednjak", n.redci)
		if err = arhiva.JaviOstatak(err, z.Dnevnik); err != nil {
			return err
		}
		nu := ishod.Nizovi[i]
		pisi("%-10s → %s: novih %d, promijenjenih %d, ostaje kako je bilo %d\n", n.letva, filepath.Base(put), nu.Novih, nu.Promijenjenih, nu.Ostaje())
		ishod.Zapisano = append(ishod.Zapisano, put)
	}
	pisi("\nzapisano %d nizova\n", len(ishod.Zapisano))
	return nil
}

// poLetvi slaže pročitane dane u nizove, letve po abecedi. Letva bez ijednog
// dana nema niza.
func (z Zadatak) poLetvi(dani map[string]map[Dan2]int) []nizLetve {
	var out []nizLetve
	for letva, d := range dani {
		if len(d) == 0 {
			continue
		}
		n := nizLetve{letva: letva, sliv: z.slivLetve(letva)}
		for _, x := range poredaniDani(d) {
			n.redci = append(n.redci, arhiva.Redak{PoDanu: true, Vrijednost: float64(d[x]),
				Vrijeme: time.Date(x.Godina, time.Month(x.Mjesec), x.Dan, 0, 0, 0, 0, time.UTC)})
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].letva < out[j].letva })
	return out
}

// slivLetve je sliv u kojem letva već stoji u stablu, a za novu zadani.
func (z Zadatak) slivLetve(letva string) string {
	if s, ima := z.SlivZa[letva]; ima {
		return s
	}
	return z.Sliv
}

// mapaLetve je mapa letve u stablu.
func (z Zadatak) mapaLetve(letva string) (string, error) {
	return arhiva.MapaLetve(z.Koren, z.slivLetve(letva), letva)
}

// usporedi uspoređuje dane iz godišnjaka sa zatečenim nizom. Pregled pokaže
// i niz koji se ne da pročitati, a upis takav odbije.
func (z Zadatak) usporedi(n nizLetve) (Niz, error) {
	nu := Niz{Letva: n.letva}
	if _, err := z.mapaLetve(n.letva); err != nil {
		return nu, err
	}
	r, err := arhiva.UsporediUpis(z.Koren, n.sliv, n.letva, Izvor, "vodostaj", "srednjak", n.redci)
	nu.RazlikaUpisa = r
	if err == nil {
		return nu, nil
	}
	nu.Greska = err.Error()
	if z.Probno {
		return nu, nil
	}
	return nu, fmt.Errorf("ništa nije zapisano, jer se zatečeni niz ne da pročitati do kraja: %w", err)
}
