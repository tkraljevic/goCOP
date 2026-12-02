package pdfw

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"slices"
)

var be = binary.BigEndian

// oznakaPodskupa je šest velikih slova ispred imena fonta (ABCDEF+GoRegular),
// kako PDF traži za podskup; izvedena je iz popisa glifova, pa isti sadržaj
// daje isto ime i isti PDF
func oznakaPodskupa(glifovi []uint16) string {
	redom := slices.Clone(glifovi)
	slices.Sort(redom)
	h := sha256.New()
	for _, g := range redom {
		_, _ = h.Write([]byte{byte(g >> 8), byte(g)})
	}
	z := h.Sum(nil)
	oznaka := make([]byte, 6)
	for i := range oznaka {
		oznaka[i] = 'A' + z[i]%26
	}
	return string(oznaka)
}

// fontZaDokument vraća font koji ide u dokument i njegovo ime: podskup s
// oznakom ispred imena, ili cijeli font pod istim imenom kad se podskup ne
// da složiti (dokument je tada veći, ali ispravan)
func fontZaDokument(ttf []byte, glifovi []uint16, naziv string) ([]byte, string) {
	mali, err := podskupFonta(ttf, glifovi)
	if err != nil {
		return ttf, naziv
	}
	return mali, oznakaPodskupa(glifovi) + "+" + naziv
}

// podskupFonta vraća TrueType font u kojem su ostali samo oblici zadanih
// glifova (i dijelova od kojih su složeni), a svi ostali glifovi su prazni.
// Brojevi glifova se ne mijenjaju, pa CIDToGIDMap /Identity i širine u
// dokumentu vrijede kao i za cijeli font. Mijenjaju se samo tablice glyf i
// loca, a tablica post se svodi na inačicu 3.0 (bez imena glifova). Ostale
// tablice (hinting, metrike, cmap) ostaju kakve jesu.
//
// Cijeli Go Regular ima oko 148 kB, od toga 126 kB oblika; akt na jednoj
// stranici koristi stotinjak glifova, pa podskup ima dvadesetak kB.
func podskupFonta(ttf []byte, glifovi []uint16) ([]byte, error) {
	tablice, oznake, err := citajTablice(ttf)
	if err != nil {
		return nil, err
	}
	o, err := noviOblici(tablice)
	if err != nil {
		return nil, err
	}
	zadrzi, err := o.zatvori(glifovi)
	if err != nil {
		return nil, err
	}
	tablice["glyf"], tablice["loca"] = o.podskup(zadrzi)
	if post := tablice["post"]; len(post) >= 32 {
		nova := slices.Clone(post[:32])
		be.PutUint32(nova, 0x00030000)
		tablice["post"] = nova
	}
	head := slices.Clone(tablice["head"])
	be.PutUint32(head[8:], 0) // checkSumAdjustment se računa na kraju
	tablice["head"] = head
	return slozi(ttf[:12], oznake, tablice), nil
}

// citajTablice vraća tablice fonta po oznaci i oznake redom kojim stoje
func citajTablice(ttf []byte) (map[string][]byte, []string, error) {
	if len(ttf) < 12 {
		return nil, nil, errors.New("font prekratak")
	}
	broj := int(be.Uint16(ttf[4:]))
	if len(ttf) < 12+16*broj {
		return nil, nil, errors.New("font: kriv popis tablica")
	}
	tablice := map[string][]byte{}
	oznake := make([]string, 0, broj)
	for i := range broj {
		zapis := ttf[12+16*i:]
		oznaka := string(zapis[:4])
		poc, duz := uint64(be.Uint32(zapis[8:])), uint64(be.Uint32(zapis[12:]))
		if poc+duz > uint64(len(ttf)) {
			return nil, nil, errors.New("font: tablica " + oznaka + " izvan datoteke")
		}
		tablice[oznaka] = ttf[poc : poc+duz]
		oznake = append(oznake, oznaka)
	}
	return tablice, oznake, nil
}

// oblici su tablice glyf i loca: gdje počinje i završava oblik svakog glifa
type oblici struct {
	glyf, loca []byte
	kratki     bool // loca u kratkom obliku (pomak/2 u 16 bita)
	n          int  // broj glifova
}

// noviOblici čita glyf i locu i odmah provjeri da svaki pomak u loci
// pokazuje unutar glyf i ne ide unatrag, pa čitanje oblika ne može pasti
func noviOblici(t map[string][]byte) (*oblici, error) {
	head, maxp := t["head"], t["maxp"]
	if len(head) < 54 || len(maxp) < 6 || t["loca"] == nil || t["glyf"] == nil {
		return nil, errors.New("font: nema tablica head, loca, glyf ili maxp")
	}
	o := &oblici{glyf: t["glyf"], loca: t["loca"], kratki: be.Uint16(head[50:]) == 0, n: int(be.Uint16(maxp[4:]))}
	sirina := 4
	if o.kratki {
		sirina = 2
	}
	if len(o.loca) < sirina*(o.n+1) {
		return nil, errors.New("font: kratka loca")
	}
	prije := 0
	for g := range o.n + 1 {
		p := o.pomak(g)
		if p < prije || p > len(o.glyf) {
			return nil, errors.New("font: loca pokazuje izvan glyf")
		}
		prije = p
	}
	return o, nil
}

// pomak je mjesto u glyf na kojem počinje oblik glifa g
func (o *oblici) pomak(g int) int {
	if o.kratki {
		return 2 * int(be.Uint16(o.loca[2*g:]))
	}
	return int(be.Uint32(o.loca[4*g:]))
}

// oblik vraća bajtove oblika glifa g (prazno za razmak i slično)
func (o *oblici) oblik(g int) []byte {
	return o.glyf[o.pomak(g):o.pomak(g+1)]
}

// zatvori vraća glifove koji ostaju: zadane, glif 0 (.notdef) i sve
// dijelove složenih glifova
func (o *oblici) zatvori(glifovi []uint16) (map[int]bool, error) {
	zadrzi := map[int]bool{}
	red := []int{0}
	for _, g := range glifovi {
		red = append(red, int(g))
	}
	for len(red) > 0 {
		g := red[len(red)-1]
		red = red[:len(red)-1]
		if g >= o.n || zadrzi[g] {
			continue
		}
		zadrzi[g] = true
		dijelovi, err := dijeloviGlifa(o.oblik(g))
		if err != nil {
			return nil, err
		}
		red = append(red, dijelovi...)
	}
	return zadrzi, nil
}

// podskup slaže nove tablice glyf i loca: zadržani glifovi pod istim
// brojem, ostali duljine 0. Podskup nije veći od cijele glyf, pa stane i u
// kratku locu.
func (o *oblici) podskup(zadrzi map[int]bool) (glyf, loca []byte) {
	pomaci := make([]int, o.n+1)
	for g := range o.n {
		pomaci[g] = len(glyf)
		if !zadrzi[g] {
			continue
		}
		glyf = append(glyf, o.oblik(g)...)
		for len(glyf)%4 != 0 {
			glyf = append(glyf, 0)
		}
	}
	pomaci[o.n] = len(glyf)
	for _, p := range pomaci {
		if o.kratki {
			loca = be.AppendUint16(loca, uint16(p/2))
		} else {
			loca = be.AppendUint32(loca, uint32(p))
		}
	}
	return glyf, loca
}

// slozi piše font: isto zaglavlje i popis tablica (abecedno, kako traži
// TrueType), tablice poravnate na 4 bajta, s novim zbrojevima
func slozi(zaglavlje []byte, oznake []string, tablice map[string][]byte) []byte {
	oznake = slices.Sorted(slices.Values(oznake))
	out := slices.Clone(zaglavlje)
	out = append(out, make([]byte, 16*len(oznake))...)
	glava := 0
	for i, o := range oznake {
		t := tablice[o]
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
		zapis := out[12+16*i:]
		copy(zapis, o)
		be.PutUint32(zapis[4:], zbroj(t))
		be.PutUint32(zapis[8:], uint32(len(out)))
		be.PutUint32(zapis[12:], uint32(len(t)))
		if o == "head" {
			glava = len(out)
		}
		out = append(out, t...)
	}
	for len(out)%4 != 0 {
		out = append(out, 0)
	}
	be.PutUint32(out[glava+8:], 0xB1B0AFBA-zbroj(out))
	return out
}

// zbroj je TrueType zbroj tablice: 32-bitne riječi, zadnja dopunjena nulama
func zbroj(b []byte) uint32 {
	var s uint32
	for i := 0; i < len(b); i += 4 {
		var w [4]byte
		copy(w[:], b[i:])
		s += be.Uint32(w[:])
	}
	return s
}

// zastavice dijela složenog glifa (TrueType, tablica glyf)
const (
	dioRijeci      = 0x0001 // pomaci su 16-bitni, inače 8-bitni
	dioMjerilo     = 0x0008
	dioJosDijelova = 0x0020
	dioMjeriloXY   = 0x0040
	dioMatrica     = 0x0080
)

// dijeloviGlifa vraća brojeve glifova od kojih je složen glif; jednostavan
// ili prazan glif nema dijelova
func dijeloviGlifa(g []byte) ([]int, error) {
	if len(g) < 10 || int16(be.Uint16(g)) >= 0 {
		return nil, nil
	}
	var dijelovi []int
	for i := 10; ; {
		if i+4 > len(g) {
			return nil, errors.New("font: složeni glif prekratak")
		}
		zastavice := be.Uint16(g[i:])
		dijelovi = append(dijelovi, int(be.Uint16(g[i+2:])))
		i += 4 + duljinaDijela(zastavice)
		if i > len(g) {
			return nil, errors.New("font: složeni glif prekratak")
		}
		if zastavice&dioJosDijelova == 0 {
			return dijelovi, nil
		}
	}
}

// duljinaDijela je broj bajtova pomaka i mjerila iza broja glifa
func duljinaDijela(zastavice uint16) int {
	n := 2
	if zastavice&dioRijeci != 0 {
		n = 4
	}
	switch {
	case zastavice&dioMjerilo != 0:
		n += 2
	case zastavice&dioMjeriloXY != 0:
		n += 4
	case zastavice&dioMatrica != 0:
		n += 8
	}
	return n
}
