package prognoza

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
)

// Letva kojoj se kvar mjernog uređaja nije dao provjeriti jer čitanje nije
// uspjelo. Greška u izdanju ne smije izgledati kao da kvara nema, pa uz njega
// piše što se nije dalo pročitati i što je prognoza zato uzela.
//
// Kad se ne daju pročitati ručne oznake kvara, ne zna se koje je vrijednosti
// operater označio kao krive. Prognoza tada ne uzima nijednu vrijednost tog
// uređaja, samo ručna očitanja. Kad ne uspije automatsko prepoznavanje ili
// čitanje čekanja ručnog očitanja, vrijednosti ostaju u računu.

// errOznake je greška čitanja ručnih oznaka same letve. Čekanje ručnog
// očitanja u sebi čita i oznake susjeda, pa njegova greška (errCekanje) nije
// errOznake ni kad je u njoj plato.ErrOznake.
var (
	errOznake  = errors.New("ručne oznake")
	errCekanje = errors.New("čeka li ručno očitanje")
)

// neprovjereno je jedna stvar koja se za letvu nije dala pročitati, kako
// stoji uz izdanje.
type neprovjereno struct {
	letva, opis string
	tezina      int
}

// neprovjereneKruga skuplja što se u jednom izdanju nije dalo provjeriti.
// Letva se čita više puta, a u popisu stoji jednom.
type neprovjereneKruga struct {
	mu sync.Mutex
	po map[neprovjereno]bool
}

// kljucNeprovjerenih nije dio kljucKvarova: i čitanje koje kvarove ne
// bilježi (bezBiljezenja) mora reći da provjera nije uspjela.
type kljucNeprovjerenih struct{}

func sBiljeznikomNeprovjerenih(ctx context.Context) context.Context {
	return context.WithValue(ctx, kljucNeprovjerenih{}, &neprovjereneKruga{po: map[neprovjereno]bool{}})
}

// neprovjerenKvar bilježi što se za letvu nije dalo provjeriti, a kad su to
// ručne oznake, iz sati miče sve vrijednosti uređaja. Sat s ručnim očitanjem
// tada pripada njemu (izbaciUredjaj).
func neprovjerenKvar(ctx context.Context, letva string, sati map[int64]sirovoOcitanje, greska error) {
	sto := stoNijeProvjereno(letva, greska)
	if errors.Is(greska, errOznake) {
		for _, sat := range slices.Collect(maps.Keys(sati)) {
			if !sati[sat].rucno {
				izbaciUredjaj(sati, sat)
			}
		}
	}
	b, ima := ctx.Value(kljucNeprovjerenih{}).(*neprovjereneKruga)
	if !ima {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.po[sto] = true
}

// stoNijeProvjereno je opis greške provjere za korisnika.
func stoNijeProvjereno(letva string, greska error) neprovjereno {
	switch {
	case errors.Is(greska, errOznake):
		return neprovjereno{letva, "oznake kvara mjernog uređaja nisu se dale pročitati, pa prognoza nije uzela nijednu vrijednost uređaja", TezinaUpozorenje}
	case errors.Is(greska, errCekanje):
		return neprovjereno{letva, "nije se dalo provjeriti čeka li mjerni uređaj ručno očitanje, pa je prognoza možda uzela i vrijednosti koje ga čekaju", TezinaNapomena}
	}
	return neprovjereno{letva, "nije se dalo provjeriti je li mjerni uređaj u kvaru, pa je prognoza možda uzela i krive vrijednosti", TezinaNapomena}
}

// upozorenjaNeprovjerenih su upozorenja o letvama kojima se kvar nije dao
// provjeriti.
func upozorenjaNeprovjerenih(ctx context.Context) []Upozorenje {
	b, ima := ctx.Value(kljucNeprovjerenih{}).(*neprovjereneKruga)
	if !ima {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Upozorenje, 0, len(b.po))
	for n := range b.po {
		out = append(out, Upozorenje{Vrsta: VrstaKvarMjerila, Tezina: n.tezina, Letva: n.letva, Opis: n.opis})
	}
	poredajUpozorenja(out)
	return out
}

// primiNeprovjerene dodaje izdanju upozorenja o letvama kojima se kvar nije
// dao provjeriti, osim onih koja je već dao odvojeni račun.
func (i *Ishod) primiNeprovjerene(ctx context.Context) {
	for _, u := range upozorenjaNeprovjerenih(ctx) {
		if !slices.ContainsFunc(i.Upozorenja, func(x Upozorenje) bool { return x.Letva == u.Letva && x.Opis == u.Opis }) {
			i.Upozorenja = append(i.Upozorenja, u)
		}
	}
	poredajUpozorenja(i.Upozorenja)
}

// bezUlaznihOcitanja je greška izdanja kad nijedan vrh lanca nema očitanja.
// Kad je letva ostala bez njih jer joj se oznake kvara nisu dale pročitati,
// greška to kaže: izvor tada radi, a ne valja čitanje iz baze.
func bezUlaznihOcitanja(ctx context.Context) error {
	err := errors.New("nijedna ulazna letva nema svježa očitanja")
	for _, u := range upozorenjaNeprovjerenih(ctx) {
		if u.Tezina == TezinaUpozorenje {
			err = fmt.Errorf("%w; %s: %s", err, u.Letva, u.Opis)
		}
	}
	return err
}
