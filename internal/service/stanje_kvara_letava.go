package service

import (
	"context"
	"errors"
	"log"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// Stadij letve uz kvar mjernog uređaja na popisima letava: naslovna,
// popis Očitanja, stranica letve i zid (Odluke (23. 12. 2026.), „Stadij
// obrane kad je mjerni uređaj u kvaru”). Slučaj se gleda istom funkcijom
// kao u dokumentima (KvarLetve.Za), samo što se za popis ručne oznake
// čitaju jednim upitom, a stanje uređaja samo za letve kojima je važno i
// unutar roka.

// SveOznakeKvara su sve ručne oznake kvara, po šifri letve
// (repository.KvarUredjajaRepository.PoLetvama).
type SveOznakeKvara func(ctx context.Context) (map[string][]models.KvarUredjaja, error)

// DobraOcitanja daju zadnje očitanje letve čiji vodostaj diže stadij i
// koje prolazi dobro, od od, i letve (ID postaje) koje su od od bile iznad
// najnižeg praga (repository.ReadingRepository).
type DobraOcitanja interface {
	ZadnjeZaStadijGdje(ctx context.Context, stationID string, od time.Time, dobro func(models.Reading) bool) (*models.Reading, error)
	LetveIznadPragaOd(ctx context.Context, od time.Time) (map[string]bool, error)
}

// ProzorDobrog je koliko se unatrag traži zadnje dobro očitanje letve pod
// ručnom oznakom kvara (A) i one čija vrijednost uređaja nije potvrđena
// (B); starije se ne gleda.
const ProzorDobrog = 14 * 24 * time.Hour

// RokUredjaja je koliko popis letava čeka stanje mjernih uređaja. Letva čije
// stanje do tada ne stigne vrijedi kao slučaj C, a čitanje se nastavlja u
// pozadini. Stanje kvara koji traje prepoznavanje pamti, pa ga sljedeći
// prikaz nađe; kvarove razdoblja ne pamti.
var RokUredjaja = 800 * time.Millisecond

// najmanjeCekanje je koliko svaki sljedeći poziv istog prikaza smije
// čekati i kad je raniji potrošio cijeli RokUredjaja (SJednimRokom): inače
// spora označena letva u prvom pozivu ostavi drugom 0 ms, pa ispravne
// letve dobiju „nije provjereno”.
const najmanjeCekanje = 150 * time.Millisecond

// rokPozadine je koliko čitanje stanja uređaja smije trajati u pozadini.
const rokPozadine = 30 * time.Second

// istodobnihUredjaja je koliko se letava čita u isto vrijeme.
const istodobnihUredjaja = 8

// UzPopise daje provjeri ono što trebaju popisi letava: sve ručne oznake
// odjednom i zadnje dobro očitanje.
func (p *ProvjeraKvara) UzPopise(sve SveOznakeKvara, dobra DobraOcitanja) *ProvjeraKvara {
	if p != nil {
		p.sveOznake, p.dobra = sve, dobra
	}
	return p
}

// BezProvjere je razlog zašto se kvar uređaja letve ne provjerava: računalo
// bez prepoznavanja kvara ili bez datoteke arhive, ili letva izuzeta iz
// provjere (elektrana, akumulacija); prazno kad se provjerava. Izuzeta
// letva i dalje može imati ručnu oznaku kvara.
func (p *ProvjeraKvara) BezProvjere(ctx context.Context, sifra string) string {
	switch {
	case p == nil || p.mjerila == nil:
		return RazlogRacunaloBezProvjere
	case p.mjerila.Izuzeta(ctx, sifra):
		return RazlogIzuzeteLetve
	case p.naucenost(ctx, sifra) == plato.BezArhive:
		return RazlogRacunaloBezProvjere
	}
	return ""
}

// Razlozi zašto se kvar uređaja ne provjerava (BezProvjere).
const (
	RazlogRacunaloBezProvjere = "ovo računalo ne provjerava kvar mjernog uređaja"
	RazlogIzuzeteLetve        = "letva je izuzeta iz provjere kvara"
)

// Oznake su sve ručne oznake kvara po šifri letve. Greška se zapiše u
// dnevnik programa; pozivatelj tada vrijednosti uređaja gleda kao slučaj C.
func (p *ProvjeraKvara) Oznake(ctx context.Context) (map[string][]models.KvarUredjaja, bool) {
	if p == nil || p.sveOznake == nil {
		return nil, false
	}
	oz, err := p.sveOznake(ctx)
	if err != nil {
		log.Printf("oznake kvara letava se ne daju pročitati: %v", err)
		return nil, true
	}
	return oz, false
}

// UredjajiRazdoblja je stanje uređaja letava sifre (bez ručnih oznaka) sa
// svim kvarovima u ProzorDobrog, i onima koji su prestali, unutar
// RokUredjaja; za popis očitanja (Događanja), gdje svako očitanje ima svoj
// slučaj. Letva koja ne stigne na vrijeme dobije grešku (slučaj C), i kad
// se zna samo za kvar koji traje: ostala očitanja nisu provjerena.
func (p *ProvjeraKvara) UredjajiRazdoblja(ctx context.Context, sifre []string) map[string]UredjajLetve {
	if p == nil {
		return map[string]UredjajLetve{}
	}
	out := stanjaURoku(ctx, sifre, p.uredjajZida)
	for s, u := range out {
		u.greska = u.greska || u.nepotpuno
		out[s] = u
	}
	return out
}

// stanjaURoku je uRoku u kojem letva koja ne stigne dobije grešku (slučaj
// C). Kad je rok već istekao, čitanje se ne počinje.
func stanjaURoku(ctx context.Context, sifre []string, posao posaoLetve) map[string]UredjajLetve {
	out := map[string]UredjajLetve{}
	if len(sifre) == 0 {
		return out
	}
	var gotovo map[string]UredjajLetve
	if ctx.Err() == nil {
		gotovo = uRoku(ctx, sifre, posao)
	}
	for _, s := range sifre {
		u, ima := gotovo[s]
		if !ima {
			u = nestiglo
		}
		out[s] = u
	}
	return out
}

// jedanRok je koliko je jedan prikaz već čekao stanje uređaja i ono što je
// već pročitao (SJednimRokom).
type jedanRok struct {
	mu        sync.Mutex
	cekao     time.Duration
	razdoblja map[string]UredjajLetve // stanje kvara označenih letava
	uredjaji  map[string]UredjajLetve // stanje uređaja koje je stiglo u roku
	iznad     map[string]bool         // letve iznad praga u ProzorDobrog; nil dok nisu pročitane
}

type kljucJednogRoka struct{}

// SJednimRokom daje ctx u kojem svi pozivi UzKvar i UredjajiLetava zajedno
// čekaju stanje mjernih uređaja najviše jedan RokUredjaja; broji se samo
// čekanje, ne i ono što prikaz radi između poziva. Svaki sljedeći poziv
// čeka barem najmanjeCekanje. Stanje označenih letava čita se jednom, a
// sljedeći poziv uzme pročitano; stanje uređaja koje nije stiglo do kraja
// sljedeći poziv čita ponovno. Za stranicu koja stanje kvara čita više puta
// (popis Očitanja). Kad ctx već ima svoj rok, vrijedi taj: dio prikaza koji
// se zove i sam ne počinje čekati iznova.
func SJednimRokom(ctx context.Context) context.Context {
	if jedanRokIz(ctx) != nil {
		return ctx
	}
	return context.WithValue(ctx, kljucJednogRoka{}, &jedanRok{razdoblja: map[string]UredjajLetve{}, uredjaji: map[string]UredjajLetve{}})
}

func jedanRokIz(ctx context.Context) *jedanRok {
	r, _ := ctx.Value(kljucJednogRoka{}).(*jedanRok)
	return r
}

// cekanjeUredjaja je koliko uRoku smije čekati: RokUredjaja, a uz
// SJednimRokom ono što od roka nije već čekao raniji poziv, ali najmanje
// najmanjeCekanje (ni više od RokUredjaja).
func cekanjeUredjaja(ctx context.Context) time.Duration {
	r := jedanRokIz(ctx)
	if r == nil {
		return RokUredjaja
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return max(RokUredjaja-r.cekao, min(najmanjeCekanje, RokUredjaja))
}

// cekao bilježi koliko je uRoku čekao, uz SJednimRokom.
func cekao(ctx context.Context, d time.Duration) {
	if r := jedanRokIz(ctx); r != nil {
		r.mu.Lock()
		r.cekao += d
		r.mu.Unlock()
	}
}

// URokuUredjaja pokreće rad i čeka ga najviše koliko smije uRoku
// (cekanjeUredjaja), pa javlja je li stigao. Rad koji ne stigne nastavlja se
// u pozadini, najviše rokPozadine, i kad korisnik zatvori stranicu.
func URokuUredjaja(ctx context.Context, rad func(context.Context)) bool {
	if ctx.Err() != nil {
		return false
	}
	pozadina, odustani := context.WithTimeout(context.WithoutCancel(ctx), rokPozadine)
	kraj := make(chan struct{})
	go func() {
		defer odustani()
		defer close(kraj)
		rad(pozadina)
	}()
	pocetak := time.Now()
	defer func() { cekao(ctx, time.Since(pocetak)) }()
	rok := time.NewTimer(cekanjeUredjaja(ctx))
	defer rok.Stop()
	select {
	case <-kraj:
		return true
	case <-rok.C:
	case <-ctx.Done():
	}
	return false
}

// vecProcitano je stanje letava sifre koje je raniji poziv istog prikaza već
// pročitao, i šifre onih koje tek treba pročitati. zbirka bira koje se
// stanje gleda (razdoblja ili uredjaji).
func vecProcitano(ctx context.Context, sifre []string, zbirka func(*jedanRok) map[string]UredjajLetve) (map[string]UredjajLetve, []string) {
	out := map[string]UredjajLetve{}
	r := jedanRokIz(ctx)
	if r == nil {
		return out, sifre
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var citati []string
	for _, s := range sifre {
		if u, ima := zbirka(r)[s]; ima {
			out[s] = u
		} else {
			citati = append(citati, s)
		}
	}
	return out, citati
}

// zapamti pamti pročitano stanje u letve sifra za ostatak prikaza.
func zapamti(ctx context.Context, sifra string, u UredjajLetve, zbirka func(*jedanRok) map[string]UredjajLetve) {
	if r := jedanRokIz(ctx); r != nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		zbirka(r)[sifra] = u
	}
}

func razdobljaRoka(r *jedanRok) map[string]UredjajLetve { return r.razdoblja }
func uredjajiRoka(r *jedanRok) map[string]UredjajLetve  { return r.uredjaji }

// posaoLetve je čitanje stanja uređaja letve sifra. Dio koji se već zna
// smije javiti prije kraja: vrijedi ako ostatak ne stigne u roku.
type posaoLetve func(ctx context.Context, sifra string, javi func(UredjajLetve)) UredjajLetve

// uRoku radi posao za svaku šifru, istodobnihUredjaja odjednom, i čeka
// najviše cekanjeUredjaja, a kad ctx ima raniji rok, do njega. Šifre za
// koje posao do tada ništa nije javio nema u rezultatu, a posao se
// nastavlja u pozadini (najviše rokPozadine).
func uRoku(ctx context.Context, sifre []string, posao posaoLetve) map[string]UredjajLetve {
	var mu sync.Mutex
	gotovo := map[string]UredjajLetve{}
	kraj := make(chan struct{})
	red := make(chan string)
	pozadina, odustani := context.WithTimeout(context.WithoutCancel(ctx), rokPozadine)
	var wg sync.WaitGroup
	for range min(istodobnihUredjaja, len(sifre)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for sifra := range red {
				javi := func(u UredjajLetve) {
					mu.Lock()
					defer mu.Unlock()
					gotovo[sifra] = u
				}
				javi(posao(pozadina, sifra, javi))
			}
		}()
	}
	go func() {
		defer odustani()
		for _, s := range sifre {
			red <- s
		}
		close(red)
		wg.Wait()
		close(kraj)
	}()
	pocetak := time.Now()
	defer func() { cekao(ctx, time.Since(pocetak)) }()
	rok := time.NewTimer(cekanjeUredjaja(ctx))
	defer rok.Stop()
	select {
	case <-kraj:
	case <-rok.C:
		log.Printf("stanje mjernih uređaja nije stiglo u roku od %v; letve bez njega vrijede kao neprovjerene", RokUredjaja)
	case <-ctx.Done():
	}
	mu.Lock()
	defer mu.Unlock()
	return maps.Clone(gotovo)
}

// ZadnjeDobro je zadnje očitanje letve čiji vodostaj diže stadij, a nije
// ni A ni B (KvarLetve.Dobro), u ProzorDobrog do sada; nil kad ga nema.
// Očitanje u C je dobro, inače bi letva bez provjere ostala bez stadija.
// k mora znati kvarove cijelog prozora (Letve ili Trenutno), ne samo
// kvar koji traje.
func (p *ProvjeraKvara) ZadnjeDobro(ctx context.Context, stationID string, k KvarLetve) (*models.Reading, error) {
	if p == nil || p.dobra == nil || stationID == "" {
		return nil, nil
	}
	rd, err := p.dobra.ZadnjeZaStadijGdje(ctx, stationID, p.sada().Add(-ProzorDobrog), k.Dobro)
	if err != nil {
		log.Printf("zadnje dobro očitanje letve %s se ne da pročitati: %v", stationID, err)
		return nil, err
	}
	return rd, nil
}

// UredjajiLetava je stanje uređaja letava popisa koje su iznad praga ili su
// to bile u ProzorDobrog, po šifri (uredjajPopisa). Samo njima B i C
// mijenjaju značku, pa se za ostale ne čita. Rezultat se smije pamtiti uz
// popis; ručne oznake se ne pamte.
func (p *ProvjeraKvara) UredjajiLetava(ctx context.Context, letve []models.GaugeSummary) map[string]UredjajLetve {
	if p == nil {
		return map[string]UredjajLetve{}
	}
	c := p.sifreZaUredjaj(ctx, letve)
	return c.uz(stanjaURoku(ctx, c.sifre, p.uredjajPopisa))
}

// letveZaUredjaj su letve popisa kojima se čita stanje uređaja.
type letveZaUredjaj struct {
	sifre []string
	// prijeNepoznato: koje su letve u ProzorDobrog bile iznad praga nije se
	// dalo pročitati, pa su među šiframa sve letve s pragovima
	prijeNepoznato bool
}

// uz bilježi uz stanje svake letve da se ne zna je li prije bila iznad
// praga (letveZaUredjaj.prijeNepoznato).
func (l letveZaUredjaj) uz(uredjaji map[string]UredjajLetve) map[string]UredjajLetve {
	if l.prijeNepoznato {
		for s, u := range uredjaji {
			u.prijeNepoznato = true
			uredjaji[s] = u
		}
	}
	return uredjaji
}

// sifreZaUredjaj su letve popisa kojima se čita stanje uređaja: one iznad
// praga i one koje su u ProzorDobrog bile iznad najnižeg praga. U B stadij
// takve letve ne pada ispod stadija zadnjeg dobrog očitanja (Odluke
// (23. 12. 2026.)), pa joj treba znati i uređaj koji javlja nisku
// vrijednost.
func (p *ProvjeraKvara) sifreZaUredjaj(ctx context.Context, letve []models.GaugeSummary) letveZaUredjaj {
	l := p.sifreSpustenih(ctx, letve)
	for _, g := range letve {
		if naPopisuKvara(g) && g.Phase.InForce() {
			l.sifre = append(l.sifre, g.Sifra)
		}
	}
	return l
}

// sifreSpustenih su letve popisa koje su sada ispod svih pragova, a u
// ProzorDobrog su bile iznad najnižeg: u B im je stadij iz zadnjeg dobrog
// očitanja, pa na popisu idu gore. Kad se ne da pročitati koje su to, čita
// se stanje svih letava ispod praga, da nijedna ne ostane bez stadija bez
// riječi; letva bez pragova stadija nema.
func (p *ProvjeraKvara) sifreSpustenih(ctx context.Context, letve []models.GaugeSummary) letveZaUredjaj {
	bile, err := p.letveIznadPraga(ctx)
	l := letveZaUredjaj{prijeNepoznato: err != nil}
	for _, g := range letve {
		mozda := bile[g.StationID] || l.prijeNepoznato && g.Phase == models.PhaseNormal
		if mozda && naPopisuKvara(g) && !g.Phase.InForce() {
			l.sifre = append(l.sifre, g.Sifra)
		}
	}
	return l
}

// letveIznadPraga su letve (ID postaje) koje su u ProzorDobrog bile iznad
// najnižeg praga, uz SJednimRokom pročitane jednom za cijeli prikaz.
func (p *ProvjeraKvara) letveIznadPraga(ctx context.Context) (map[string]bool, error) {
	if p.dobra == nil {
		return nil, nil
	}
	r := jedanRokIz(ctx)
	if r != nil {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.iznad != nil {
			return r.iznad, nil
		}
	}
	bile, err := p.dobra.LetveIznadPragaOd(ctx, p.sada().Add(-ProzorDobrog))
	if err != nil {
		log.Printf("letve iznad praga u zadnjih 14 dana se ne daju pročitati: %v", err)
		return nil, err
	}
	if r != nil {
		r.iznad = bile
	}
	return bile, nil
}

// UzKvar je kopija popisa letava u kojoj letve s kvarom imaju Kvar: one čiji
// je uređaj pod ručnom oznakom (A, KvarLetve.UredjajOznacen) i one koje su
// B ili C, a stadij im je iznad praga ili se ne da odrediti. Ručne oznake
// čitaju se svaki put, pa se oznaka i njezino poništenje vide odmah; stanje
// uređaja daje uredjaji (UredjajiLetava), a nil znači pročitati ga sad. Za
// letve u A čita se i stanje kvara u ProzorDobrog, da zadnje dobro ne bude
// vrijednost u kvaru; sve to unutar istog RokUredjaja. Popis se zatim
// ponovno složi po stadiju. Kvar iz ranijeg poziva se zanemaruje i računa
// iznova.
//
// Popis koji se dijeli na stranice zove ga prvo za sve letve, pa u istom
// SJednimRokom za letve stranice. Letva kojoj je zadnje dobro u višem
// stadiju od zadnjeg očitanja, bilo ono ispod praga ili u nižem stadiju
// obrane, tako ne ostane na drugoj stranici, a letva stranice čije stanje
// nije stiglo čita se još jednom.
func (s *ReadingService) UzKvar(ctx context.Context, p *ProvjeraKvara, letve []models.GaugeSummary, uredjaji map[string]UredjajLetve) []models.GaugeSummary {
	if p == nil {
		return letve
	}
	var citati letveZaUredjaj
	if uredjaji == nil {
		citati = p.sifreZaUredjaj(ctx, letve)
	}
	return s.uzKvar(ctx, p, letve, uredjaji, citati)
}

// uzKvar je UzKvar koji, kad uredjaji nije zadan, čita stanje uređaja
// letava citati.
func (s *ReadingService) uzKvar(ctx context.Context, p *ProvjeraKvara, letve []models.GaugeSummary, uredjaji map[string]UredjajLetve, citati letveZaUredjaj) []models.GaugeSummary {
	oznake, greska := p.Oznake(ctx)
	sada := p.sada()
	oznacene := oznaceneLetve(letve, oznake, greska, sada)
	procitani, razdoblja := p.uredjajiIRazdoblja(ctx, citati.sifre, oznacene, sada)
	if uredjaji == nil {
		uredjaji = citati.uz(procitani)
	}
	out := make([]models.GaugeSummary, len(letve))
	for i, g := range letve {
		out[i] = g
		out[i].Kvar = nil
		switch {
		case oznacene[g.Sifra]:
			out[i].Kvar = s.stadijIzDobrog(ctx, p, g, KvarIz(oznake[g.Sifra], greska, razdoblja[g.Sifra]).UzUmjerenje(g.Umjerenje))
		case naPopisuKvara(g):
			k := KvarIz(oznake[g.Sifra], greska, uredjaji[g.Sifra]).UzUmjerenje(g.Umjerenje)
			out[i].Kvar, out[i].Previous = s.kvarUredjaja(ctx, p, g, k), p.prethodnoIzvanOznake(ctx, g, k)
		}
	}
	if slices.ContainsFunc(out, func(g models.GaugeSummary) bool { return g.FazaUzKvar() != g.Phase }) {
		poStadijuUzKvar(out)
	}
	return out
}

// prethodnoIzvanOznake je prethodno očitanje letve g za trend. Kad je
// zadnje ručno, a prethodno vrijednost uređaja pod ručnom oznakom kvara, to
// je prvo ranije koje nije pod oznakom, u ProzorDobrog; nil kad takvog nema
// ili se ne da pročitati, pa trenda tada nema.
func (p *ProvjeraKvara) prethodnoIzvanOznake(ctx context.Context, g models.GaugeSummary, k KvarLetve) *models.Reading {
	if g.Previous == nil || !k.PodOznakom(*g.Previous) {
		return g.Previous
	}
	if p.dobra == nil {
		return nil
	}
	prije := g.Previous.MeasuredAt
	rd, err := p.dobra.ZadnjeZaStadijGdje(ctx, g.StationID, prije.Add(-ProzorDobrog), func(o models.Reading) bool {
		return o.MeasuredAt.Before(prije) && !k.PodOznakom(o)
	})
	if err != nil {
		log.Printf("prethodno očitanje letve %s se ne da pročitati: %v", g.StationID, err)
		return nil
	}
	return rd
}

// naPopisuKvara javlja da letva popisa može imati kvar uređaja: ima šifru
// i zadnje očitanje, a nije objekt.
func naPopisuKvara(g models.GaugeSummary) bool {
	return g.StructureID == "" && g.Sifra != "" && g.Latest != nil
}

// oznaceneLetve su šifre letava popisa čiji je uređaj pod ručnom oznakom
// kvara (KvarLetve.UredjajOznacen).
func oznaceneLetve(letve []models.GaugeSummary, oznake map[string][]models.KvarUredjaja, greska bool, sada time.Time) map[string]bool {
	out := map[string]bool{}
	for _, g := range letve {
		if naPopisuKvara(g) && KvarIz(oznake[g.Sifra], greska, UredjajLetve{}).UredjajOznacen(*g.Latest, sada) {
			out[g.Sifra] = true
		}
	}
	return out
}

// kvarUredjaja je kvar letve u B ili C; nil bez kvara i ispod svih pragova,
// osim kad se ne zna je li letva u obrani (StadijNepoznat): u B kad se
// zadnje dobro ne da pročitati, a u C kad se ne da pročitati ni je li letva
// u ProzorDobrog bila iznad praga. U C stadij je iz zadnjeg očitanja. U B je
// viši od dvaju: iz zadnjeg očitanja i iz zadnjeg dobrog u ProzorDobrog, kao
// u A (Odluke (23. 12. 2026.)). Uređaj koji javlja nisku vrijednost i čeka
// ručno očitanje tako ne skine stadij; to smije samo ručna oznaka kvara ili
// novo ručno očitanje. Kad je viši iz dobrog, Dobro je to očitanje.
func (s *ReadingService) kvarUredjaja(ctx context.Context, p *ProvjeraKvara, g models.GaugeSummary, k KvarLetve) *models.StadijUzKvar {
	st := k.Za(*g.Latest)
	if st.Slucaj == BezKvara {
		return nil
	}
	out := &models.StadijUzKvar{Dodatak: st.Dodatak(), Neprovjereno: st.Slucaj == KvarNeprovjeren, Razlog: st.Razlog, Faza: g.Phase}
	if st.Slucaj == KvarNepotvrden {
		s.visiIzDobrog(ctx, p, g, k, out)
	} else {
		out.StadijNepoznat = k.prijeNepoznato && !out.Faza.InForce()
	}
	if !out.Faza.InForce() && !out.StadijNepoznat {
		return nil
	}
	return out
}

// visiIzDobrog diže stadij letve u B na stadij zadnjeg dobrog očitanja kad
// je on viši. Kad se zadnje dobro ili pragovi letve ne daju pročitati,
// stadij zadnjeg očitanja ostaje, a letva kojoj je ono ispod praga dobije
// StadijNepoznat i „nije provjereno”: ne zna se je li u obrani, pa ne smije
// nestati.
func (s *ReadingService) visiIzDobrog(ctx context.Context, p *ProvjeraKvara, g models.GaugeSummary, k KvarLetve, out *models.StadijUzKvar) {
	d, err := p.ZadnjeDobro(ctx, g.StationID, k)
	f := models.PhaseUnknown
	if d != nil && d.LevelCm != nil {
		f, err = s.fazaLetve(ctx, g.StationID, *d.LevelCm)
	}
	switch {
	case err != nil && !out.Faza.InForce():
		out.StadijNepoznat, out.Neprovjereno = true, true
		out.Dodatak = StanjeOcitanja{Slucaj: KvarNeprovjeren}.Dodatak()
	case err == nil && f.Severity() > out.Faza.Severity():
		out.Faza, out.Dobro = f, d
	}
}

// poStadijuUzKvar ponovno slaže popis po stadiju: pregled je poredan po
// stadiju zadnjeg očitanja, a letva u A, i ona u B kojoj je zadnje dobro
// više, ide po stadiju zadnjeg dobrog; poredak ostalih ostaje.
func poStadijuUzKvar(letve []models.GaugeSummary) {
	sort.SliceStable(letve, func(i, j int) bool {
		a, b := letve[i], letve[j]
		if (a.Latest == nil) != (b.Latest == nil) {
			return a.Latest != nil
		}
		return a.FazaUzKvar().Severity() > b.FazaUzKvar().Severity()
	})
}

// uredjajiIRazdoblja čita u jednom RokUredjaja stanje uređaja letava sifre
// i stanje kvara u ProzorDobrog za letve s oznakom. Što ne stigne, vrijedi
// kao slučaj C.
func (p *ProvjeraKvara) uredjajiIRazdoblja(ctx context.Context, sifre []string, oznacene map[string]bool, sada time.Time) (uredjaji, razdoblja map[string]UredjajLetve) {
	uredjaji, citatiUredjaj := vecProcitano(ctx, sifre, uredjajiRoka)
	razdoblja, citatiRazdoblje := vecProcitano(ctx, slices.Sorted(maps.Keys(oznacene)), razdobljaRoka)
	var poslovi []string
	for _, s := range citatiUredjaj {
		poslovi = append(poslovi, "u|"+s)
	}
	for _, s := range citatiRazdoblje {
		poslovi = append(poslovi, "r|"+s)
	}
	if len(poslovi) == 0 {
		return uredjaji, razdoblja
	}
	gotovo := uRoku(ctx, poslovi, func(c context.Context, posao string, javi func(UredjajLetve)) UredjajLetve {
		if sifra, ima := strings.CutPrefix(posao, "u|"); ima {
			return p.uredjajPopisa(c, sifra, javi)
		}
		return p.uredjajRazdoblja(c, strings.TrimPrefix(posao, "r|"), sada.Add(-ProzorDobrog), sada)
	})
	for _, s := range citatiUredjaj {
		u, ima := gotovo["u|"+s]
		switch {
		case !ima:
			u = nestiglo
		case !u.nepotpuno:
			zapamti(ctx, s, u, uredjajiRoka)
		}
		uredjaji[s] = u
	}
	for _, s := range citatiRazdoblje {
		u, ima := gotovo["r|"+s]
		if !ima {
			u = nestiglo
		}
		razdoblja[s] = u
		zapamti(ctx, s, u, razdobljaRoka)
	}
	return uredjaji, razdoblja
}

// DobroNeprovjereno javlja da uz zadnje dobro očitanje d letve u A piše
// „nije provjereno”: ono je vrijednost uređaja čiji se kvar ne da
// provjeriti, ili ga nema, a ne zna se nema li ga stvarno.
func (k KvarLetve) DobroNeprovjereno(d *models.Reading) bool {
	if d == nil {
		return k.greska
	}
	return k.Za(*d).Slucaj == KvarNeprovjeren
}

// stadijIzDobrog je stadij letve u slučaju A: iz zadnjeg dobrog očitanja,
// po pragovima letve. k zna kvarove u ProzorDobrog. Uz stadij piše „nije
// provjereno” kad se zadnje dobro ne da pročitati, kad je vrijednost
// uređaja čiji se kvar ne da provjeriti (C) ili kad se ne daju pročitati
// pragovi letve; ručno očitanje je provjereno. Bez dobrog piše kad se kvar
// ne da provjeriti, jer se ne zna je li dobrog stvarno nema. Letva tako
// ostaje na popisu, a ne nestane.
func (s *ReadingService) stadijIzDobrog(ctx context.Context, p *ProvjeraKvara, g models.GaugeSummary, k KvarLetve) *models.StadijUzKvar {
	d, err := p.ZadnjeDobro(ctx, g.StationID, k)
	out := &models.StadijUzKvar{Oznacen: true, Razlog: RazlogKvaraOperatera, Faza: models.PhaseUnknown, Dobro: d}
	neprovjereno := err != nil || k.DobroNeprovjereno(d)
	if d != nil && d.LevelCm != nil {
		f, errPraga := s.fazaLetve(ctx, g.StationID, *d.LevelCm)
		out.Faza, out.StadijNepoznat = f, errPraga != nil
		neprovjereno = neprovjereno || errPraga != nil
	}
	if neprovjereno {
		out.Neprovjereno, out.Dodatak = true, StanjeOcitanja{Slucaj: KvarNeprovjeren}.Dodatak()
	}
	return out
}

// fazaLetve je stadij vodostaja cm po pragovima letve; uz grešku
// PhaseUnknown, kad se letva ne da pročitati.
func (s *ReadingService) fazaLetve(ctx context.Context, stationID string, cm int) (models.DefensePhase, error) {
	if s == nil || s.stationRepo == nil {
		return models.PhaseUnknown, errBezPragova
	}
	id, err := uuid.Parse(stationID)
	if err != nil {
		return models.PhaseUnknown, err
	}
	st, err := s.stationRepo.GetStationByID(ctx, id)
	if err == nil && st == nil {
		err = errBezPragova
	}
	if err != nil {
		log.Printf("pragovi letve %s se ne daju pročitati: %v", stationID, err)
		return models.PhaseUnknown, err
	}
	return st.CalculateDefensePhase(cm), nil
}

// errBezPragova: letva čiji se pragovi traže nije nađena.
var errBezPragova = errors.New("letva nije nađena")

// ProvjeraOcitanja je jedno očitanje letve za skupnu provjeru kvara mjernog
// uređaja (StanjaOcitanja).
type ProvjeraOcitanja struct {
	Sifra     string
	Umjerenje models.Umjerenje
	Ocitanje  models.Reading
}

// StanjaOcitanja vraća stanje kvara mjernog uređaja za svako očitanje u
// popisu, istim redom. Ručna očitanja ostaju bez kvara, ručne oznake čitaju
// se jednim upitom (Oznake), a stanje uređaja samo za letve čije očitanje
// nije ručno i nije pod ručnom oznakom, unutar jednog RokUredjaja.
func (p *ProvjeraKvara) StanjaOcitanja(ctx context.Context, lista []ProvjeraOcitanja) []StanjeOcitanja {
	out := make([]StanjeOcitanja, len(lista))
	if p == nil || len(lista) == 0 {
		return out
	}
	kandidati := indeksiUredjaja(lista)
	if len(kandidati) == 0 {
		return out
	}
	oznake, greska := p.oznakeZaListu(ctx, lista, kandidati)
	sifre, ostali := oznaciPodOznakom(lista, kandidati, oznake, out, p.sada())
	uredjaji := stanjaURoku(ctx, sifre, p.uredjajSada)
	for _, i := range ostali {
		x := lista[i]
		k := KvarIz(oznake[x.Sifra], greska[x.Sifra], uredjaji[x.Sifra]).UzUmjerenje(x.Umjerenje)
		out[i] = k.Za(x.Ocitanje)
	}
	return out
}

// indeksiUredjaja su indeksi očitanja mjernog uređaja u listi, bez ručnih
// očitanja i letava bez šifre.
func indeksiUredjaja(lista []ProvjeraOcitanja) []int {
	var out []int
	for i, x := range lista {
		if x.Sifra != "" && x.Ocitanje.Source != models.ReadingSourceManual {
			out = append(out, i)
		}
	}
	return out
}

// oznakeZaListu čita ručne oznake kvara za kandidate: jednim upitom kad je
// postavljen skupni čitač (sveOznake), inače po šifri letve.
func (p *ProvjeraKvara) oznakeZaListu(ctx context.Context, lista []ProvjeraOcitanja, kandidati []int) (map[string][]models.KvarUredjaja, map[string]bool) {
	if p.sveOznake != nil {
		return p.skupneOznakeZaListu(ctx, lista, kandidati)
	}
	return p.pojedinacneOznakeZaListu(ctx, lista, kandidati)
}

// skupneOznakeZaListu čita sve ručne oznake kvara jednim upitom i bilježi
// grešku za sve kandidate kad čitanje ne uspije.
func (p *ProvjeraKvara) skupneOznakeZaListu(ctx context.Context, lista []ProvjeraOcitanja, kandidati []int) (map[string][]models.KvarUredjaja, map[string]bool) {
	greska := map[string]bool{}
	oz, err := p.Oznake(ctx)
	if err {
		for _, i := range kandidati {
			greska[lista[i].Sifra] = true
		}
	}
	return oz, greska
}

// pojedinacneOznakeZaListu čita ručne oznake kvara po jedinstvenoj šifri
// letve kad skupni čitač nije postavljen.
func (p *ProvjeraKvara) pojedinacneOznakeZaListu(ctx context.Context, lista []ProvjeraOcitanja, kandidati []int) (map[string][]models.KvarUredjaja, map[string]bool) {
	greska := map[string]bool{}
	if p.oznake == nil {
		return nil, greska
	}
	oznake := map[string][]models.KvarUredjaja{}
	for _, i := range kandidati {
		s := lista[i].Sifra
		if _, vec := oznake[s]; vec || greska[s] {
			continue
		}
		oz, err := p.oznakeLetve(ctx, s)
		oznake[s], greska[s] = oz, err
	}
	return oznake, greska
}

// oznaciPodOznakom upisuje ručnu oznaku kvara za letve čiji je uređaj pod
// njom (KvarLetve.UredjajOznacen), i kad uređaj od oznake šuti, i vraća
// jedinstvene šifre te indekse preostalih kandidata.
func oznaciPodOznakom(lista []ProvjeraOcitanja, kandidati []int, oznake map[string][]models.KvarUredjaja, out []StanjeOcitanja, sada time.Time) (sifre []string, ostali []int) {
	vidjeno := map[string]bool{}
	for _, i := range kandidati {
		x := lista[i]
		k := KvarIz(oznake[x.Sifra], false, UredjajLetve{}).UzUmjerenje(x.Umjerenje)
		if k.UredjajOznacen(x.Ocitanje, sada) {
			out[i] = StanjeOcitanja{Slucaj: KvarOznacen, Razlog: RazlogKvaraOperatera}
			continue
		}
		ostali = append(ostali, i)
		if !vidjeno[x.Sifra] {
			vidjeno[x.Sifra] = true
			sifre = append(sifre, x.Sifra)
		}
	}
	return sifre, ostali
}
