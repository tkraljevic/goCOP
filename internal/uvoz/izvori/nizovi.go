package izvori

import (
	"errors"
	"fmt"
	"io"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/uvoz/godisnjak"
)

// niz je jedan niz pročitan iz datoteke, spreman za upis.
type niz struct {
	velicina, vrsta string
	redci           []arhiva.Redak
}

// NizUvoza kaže što bi upis jednog niza promijenio u zatečenom.
type NizUvoza struct {
	Letva, Velicina, Vrsta string
	arhiva.RazlikaUpisa
	// Greska kaže zašto se zatečeni niz ne da pročitati do kraja. Dopuna ga
	// tada odbije, a za zamjenu se ne zna što nestaje.
	Greska string
}

// neprazni ostavlja nizove koji u datoteci imaju bar jednu vrijednost, a za
// ostale u dnevnik napiše da su preskočeni. Zatečeni niz preskočene veličine
// ostaje kakav je, i kad se traži zamjena.
func neprazni(nizovi []niz, w io.Writer) []niz {
	var out []niz
	for _, n := range nizovi {
		if len(n.redci) == 0 {
			_, _ = fmt.Fprintf(w, "%s: nema valjanih vrijednosti, preskočeno\n", n.velicina) // dnevnik posla
			continue
		}
		out = append(out, n)
	}
	return out
}

// upisiNizove upiše nizove jedne datoteke koji imaju vrijednosti. Zadano ih
// dopuni, a zatečeni niz baci samo kad zadatak izričito traži zamjenu. Svi se
// nizovi provjere prije prvog upisa, da niz koji se ne da dopuniti ne ostavi
// uvoz napola.
func upisiNizove(z Zadatak, procitani []niz, w io.Writer) (Ishod, error) {
	nizovi := neprazni(procitani, w)
	if len(nizovi) == 0 {
		return Ishod{}, errors.New("u datoteci nema nijedne valjane vrijednosti, pa ništa nije zapisano")
	}
	usporedbe, err := usporediNizove(z, nizovi)
	ishod := Ishod{Letve: []string{z.Letva}, Nizovi: usporedbe}
	if err != nil {
		return ishod, err
	}
	if z.Probno {
		_, _ = fmt.Fprintln(w, "probni prolaz — ništa nije zapisano") // dnevnik posla; pregled ne staje zbog njega
		return ishod, nil
	}
	upis := arhiva.Dopuni
	if z.Zamijeni {
		upis = arhiva.Upisi
	}
	for i, n := range nizovi {
		put, err := upis(z.Koren, z.Sliv, z.Letva, z.Izvor, n.velicina, n.vrsta, n.redci)
		if err = arhiva.JaviOstatak(err, w); err != nil {
			return ishod, fmt.Errorf("niz „%s, %s” nije zapisan i ostao je kakav je bio (zapisano prije njega: %d). Ponovi uvoz: %w",
				n.velicina, n.vrsta, len(ishod.Zapisano), err)
		}
		_, _ = fmt.Fprintln(w, put)                              // dnevnik posla; upis ne staje zbog retka koji se nije ispisao
		_, _ = fmt.Fprintln(w, ishod.Nizovi[i].opis(z.Zamijeni)) // kao i redak iznad
		ishod.Zapisano = append(ishod.Zapisano, put)
	}
	return ishod, nil
}

// usporediNizove uspoređuje redom sve nizove i staje na prvom koji se ne smije
// dopuniti; vraća i njega, da se vidi što ne valja.
func usporediNizove(z Zadatak, nizovi []niz) ([]NizUvoza, error) {
	var out []NizUvoza
	for _, n := range nizovi {
		nu, err := usporediNiz(z, n)
		out = append(out, nu)
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

// usporediNiz uspoređuje niz iz datoteke sa zatečenim. Zatečeni koji se ne da
// pročitati zaustavi samo dopunu koja bi pisala: pregled ga pokaže, a zamjena
// ga ionako baca.
func usporediNiz(z Zadatak, n niz) (NizUvoza, error) {
	nu := NizUvoza{Letva: z.Letva, Velicina: n.velicina, Vrsta: n.vrsta}
	r, err := arhiva.UsporediUpis(z.Koren, z.Sliv, z.Letva, z.Izvor, n.velicina, n.vrsta, n.redci)
	nu.RazlikaUpisa = r
	if err == nil {
		return nu, nil
	}
	nu.Greska = err.Error()
	if z.Probno || z.Zamijeni {
		return nu, nil
	}
	return nu, fmt.Errorf("ništa nije zapisano, jer se zatečeni niz ne da pročitati do kraja: %w", err)
}

// opis je redak dnevnika o tome što je upis promijenio.
func (n NizUvoza) opis(zamjena bool) string {
	ime := n.Velicina + ", " + n.Vrsta
	switch {
	case !zamjena:
		return fmt.Sprintf("%s: novih %d, promijenjenih %d, ostaje kako je bilo %d", ime, n.Novih, n.Promijenjenih, n.Ostaje())
	case n.Greska != "":
		return ime + ": zamjena; koliko vrijednosti nestaje ne zna se, jer se stari niz nije dao pročitati"
	case n.Nestaje == 0:
		return ime + ": zamjena, ne nestaje ništa"
	}
	return fmt.Sprintf("%s: zamjena, nestaje %d vrijednosti (%s)", ime, n.Nestaje, n.RazdobljeNestanka())
}

// RazdobljeNestanka je razdoblje iz kojeg bi zamjena odnijela vrijednosti.
func (n NizUvoza) RazdobljeNestanka() string {
	const dan = "02.01.2006."
	return n.OdNestaje.In(models.Zagreb).Format(dan) + " – " + n.DoNestaje.In(models.Zagreb).Format(dan)
}

// ishodGodisnjaka je ishod uvoza godišnjaka u obliku zajedničkom svim
// izvorima. Godišnjak nosi samo dnevne vodostaje.
func ishodGodisnjaka(g godisnjak.Ishod) Ishod {
	ishod := Ishod{Letve: g.Letve, Zapisano: g.Zapisano}
	for _, n := range g.Nizovi {
		ishod.Nizovi = append(ishod.Nizovi, NizUvoza{Letva: n.Letva, Velicina: "vodostaj", Vrsta: "srednjak",
			RazlikaUpisa: n.RazlikaUpisa, Greska: n.Greska})
	}
	return ishod
}
