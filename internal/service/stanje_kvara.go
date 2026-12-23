package service

import (
	"context"
	"log"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// Stanje kvara mjernog uređaja za dokumente koji odlaze van programa: akt,
// izvješće u 07:00 i list dnevnika COP-a (Odluke (23. 12. 2026.), „Stadij
// obrane kad je mjerni uređaj u kvaru”). Slučaj se gleda po očitanju:
// vrijednost uređaja pod ručnom oznakom kvara je A, vrijednost uređaja u
// kvaru koji je prepoznao program ili koja čeka ručno očitanje je B, a kad
// se kvar ne da provjeriti, C. Ručno očitanje operatera uvijek je bez kvara,
// i usred kvara.

// SlucajKvara je slučaj očitanja prema kvaru mjernog uređaja.
type SlucajKvara int

const (
	// BezKvara: uređaj radi ili je očitanje ručno (slučaj 0)
	BezKvara SlucajKvara = iota
	// KvarOznacen: vrijednost uređaja pod ručnom oznakom kvara (slučaj A)
	KvarOznacen
	// KvarNepotvrden: vrijednost uređaja u kvaru koji je prepoznao program,
	// ili koja čeka ručno očitanje (slučaj B)
	KvarNepotvrden
	// KvarNeprovjeren: kvar se trenutno ne da provjeriti (slučaj C)
	KvarNeprovjeren
)

// Razlozi uz slučaj; iste riječi kao na popisu letvi i u alatima, malim slovom.
const (
	RazlogKvaraOperatera   = "mjerni uređaj je u kvaru"
	RazlogVjerojatnogKvara = "mjerni uređaj je vjerojatno u kvaru"
	RazlogVodeIspodDosega  = "voda je vjerojatno ispod dosega mjernog uređaja"
	RazlogCekanjaRucnog    = "mjerni uređaj čeka ručno očitanje"
	RazlogProvjeraNeRadi   = "provjera kvara trenutno ne radi"
)

// StanjeOcitanja je slučaj jednog očitanja i kratki razlog.
type StanjeOcitanja struct {
	Slucaj SlucajKvara
	Razlog string
}

// Dodatak je kratki dodatak iza vrijednosti: „nije potvrđeno” (B) ili „nije
// provjereno” (C); prazno inače.
func (s StanjeOcitanja) Dodatak() string {
	switch s.Slucaj {
	case KvarNepotvrden:
		return "nije potvrđeno"
	case KvarNeprovjeren:
		return "nije provjereno"
	}
	return ""
}

// Napomena je napomena uz vodostaj u dokumentu: u A razlog, u B i C dodatak
// i razlog („nije potvrđeno: mjerni uređaj je vjerojatno u kvaru”); prazno
// bez kvara.
func (s StanjeOcitanja) Napomena() string {
	switch s.Slucaj {
	case KvarOznacen:
		return s.Razlog
	case KvarNepotvrden, KvarNeprovjeren:
		return s.Dodatak() + ": " + s.Razlog
	}
	return ""
}

// KvarLetve je stanje kvara jedne letve, pročitano jednom za cijeli
// dokument; Za iz njega daje slučaj svakog očitanja.
type KvarLetve struct {
	oznake    []models.KvarUredjaja
	prepoznat time.Time // početak kvara koji je prepoznao program i traje; nula kad ga nema
	razlogB   string
	cekaOd    time.Time // od kada vrijednosti uređaja čekaju ručno očitanje; nula kad ne čekaju
	greska    bool
}

// Za je slučaj očitanja o.
func (k KvarLetve) Za(o models.Reading) StanjeOcitanja {
	if o.Source == models.ReadingSourceManual {
		return StanjeOcitanja{}
	}
	t := o.MeasuredAt
	for _, z := range k.oznake {
		if !t.Before(z.Od) && (z.Do == nil || !t.After(*z.Do)) {
			return StanjeOcitanja{Slucaj: KvarOznacen, Razlog: RazlogKvaraOperatera}
		}
	}
	switch {
	case k.greska:
		return StanjeOcitanja{Slucaj: KvarNeprovjeren, Razlog: RazlogProvjeraNeRadi}
	case !k.prepoznat.IsZero() && !t.Before(k.prepoznat):
		return StanjeOcitanja{Slucaj: KvarNepotvrden, Razlog: k.razlogB}
	case !k.cekaOd.IsZero() && !t.Before(k.cekaOd):
		return StanjeOcitanja{Slucaj: KvarNepotvrden, Razlog: RazlogCekanjaRucnog}
	}
	return StanjeOcitanja{}
}

// MjerilaKvara daje kvar mjernog uređaja koji traje (plato.Procjenitelj).
type MjerilaKvara interface {
	Stanje(ctx context.Context, sifra string) (*plato.Kvar, error)
	Izuzeta(ctx context.Context, sifra string) bool
}

// CekanjaRucnog kaže čekaju li vrijednosti uređaja letve ručno očitanje
// (repository.ReadingRepository).
type CekanjaRucnog interface {
	CekanjeRucnog(ctx context.Context, sifra string, sada time.Time) (models.CekanjeRucnog, error)
}

// ProvjeraKvara čita stanje kvara letve za dokumente. Bez nje (nil) i na
// računalu bez prepoznavanja kvara dokumenti ostaju kakvi su bili; izuzeta
// letva (elektrana, akumulacija) gleda samo ručne oznake.
type ProvjeraKvara struct {
	mjerila MjerilaKvara
	oznake  OznakeKvara
	cekanja CekanjaRucnog
	sada    func() time.Time
}

// NovaProvjeraKvara slaže provjeru; svaki dio smije biti nil. Oznake su
// ručne oznake kvara (repository.KvarUredjajaRepository.ZaLetvu).
func NovaProvjeraKvara(mjerila MjerilaKvara, oznake OznakeKvara, cekanja CekanjaRucnog) *ProvjeraKvara {
	return &ProvjeraKvara{mjerila: mjerila, oznake: oznake, cekanja: cekanja, sada: time.Now}
}

// Letve je stanje kvara letve st. Greška čitanja ne zaustavlja dokument:
// zapiše se u dnevnik programa, a očitanja uređaja dobiju slučaj C.
func (p *ProvjeraKvara) Letve(ctx context.Context, st *models.Station) KvarLetve {
	var k KvarLetve
	if p == nil || st == nil || st.Code == "" {
		return k
	}
	sifra := st.Code
	if p.oznake != nil {
		oz, err := p.oznake(ctx, sifra)
		if err != nil {
			log.Printf("oznake kvara letve %s se ne daju pročitati: %v", sifra, err)
			k.greska = true
		}
		k.oznake = oz
	}
	if p.mjerila == nil || p.mjerila.Izuzeta(ctx, sifra) {
		return k
	}
	kv, err := p.mjerila.Stanje(ctx, sifra)
	if err != nil {
		log.Printf("kvar mjernog uređaja letve %s se ne da provjeriti: %v", sifra, err)
		k.greska = true
	} else if kv != nil && kv.Oznaka == nil {
		k.prepoznat, k.razlogB = kv.Pocetak(), razlogPrepoznatog(*kv)
	}
	if p.cekanja != nil {
		c, err := p.cekanja.CekanjeRucnog(ctx, sifra, p.sada())
		if err != nil {
			log.Printf("čekanje ručnog očitanja letve %s se ne da pročitati: %v", sifra, err)
			k.greska = true
		} else if c.Ceka() {
			k.cekaOd = c.Od
		}
	}
	return k
}

// razlogPrepoznatog je razlog uz kvar koji je prepoznao program.
func razlogPrepoznatog(k plato.Kvar) string {
	switch {
	case k.CekaRucno != "":
		return RazlogCekanjaRucnog
	case k.NaDnu:
		return RazlogVodeIspodDosega
	}
	return RazlogVjerojatnogKvara
}
