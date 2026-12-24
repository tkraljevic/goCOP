package service

import (
	"context"
	"errors"
	"log"
	"maps"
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
// ručnom oznakom kvara; starije se ne gleda.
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
const istodobnihUredjaja = 4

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

// Uredjaji je stanje uređaja letava sifre (bez ručnih oznaka), unutar
// RokUredjaja. Letva koja ne stigne na vrijeme dobije grešku (slučaj C).
func (p *ProvjeraKvara) Uredjaji(ctx context.Context, sifre []string) map[string]UredjajLetve {
	out := map[string]UredjajLetve{}
	if p == nil || len(sifre) == 0 {
		return out
	}
	gotovo := uRoku(ctx, sifre, p.uredjaj)
	for _, s := range sifre {
		u, ima := gotovo[s]
		if !ima {
			u = nestiglo
		}
		out[s] = u
	}
	return out
}

// jedanRok je koliko je jedan prikaz već čekao stanje uređaja i već
// pročitano stanje kvara označenih letava (SJednimRokom).
type jedanRok struct {
	mu        sync.Mutex
	cekao     time.Duration
	razdoblja map[string]UredjajLetve
}

type kljucJednogRoka struct{}

// SJednimRokom daje ctx u kojem svi pozivi UzKvar i Uredjaji zajedno
// čekaju stanje mjernih uređaja najviše jedan RokUredjaja; broji se samo
// čekanje, ne i ono što prikaz radi između poziva. Svaki sljedeći poziv
// čeka barem najmanjeCekanje. Stanje označenih letava čita se jednom, a
// sljedeći poziv uzme pročitano. Za stranicu koja stanje kvara čita više
// puta (popis Očitanja).
func SJednimRokom(ctx context.Context) context.Context {
	return context.WithValue(ctx, kljucJednogRoka{}, &jedanRok{razdoblja: map[string]UredjajLetve{}})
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

// procitanoRazdoblje je stanje označene letve sifra koje je već pročitao
// raniji poziv istog prikaza.
func procitanoRazdoblje(ctx context.Context, sifra string) (UredjajLetve, bool) {
	r := jedanRokIz(ctx)
	if r == nil {
		return UredjajLetve{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ima := r.razdoblja[sifra]
	return u, ima
}

// procitanaRazdoblja je stanje označenih letava koje je prikaz već
// pročitao, i šifre onih koje tek treba pročitati.
func procitanaRazdoblja(ctx context.Context, oznacene map[string]bool) (map[string]UredjajLetve, []string) {
	out := map[string]UredjajLetve{}
	var citati []string
	for s := range oznacene {
		if u, ima := procitanoRazdoblje(ctx, s); ima {
			out[s] = u
		} else {
			citati = append(citati, s)
		}
	}
	return out, citati
}

// zapamtiRazdoblja pamti stanje označenih letava za ostatak prikaza.
func zapamtiRazdoblja(ctx context.Context, razdoblja map[string]UredjajLetve) {
	r := jedanRokIz(ctx)
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	maps.Copy(r.razdoblja, razdoblja)
}

// uRoku radi posao za svaku šifru, istodobnihUredjaja odjednom, i čeka
// najviše cekanjeUredjaja, a kad ctx ima raniji rok, do njega. Šifre čiji
// posao ne stigne nema u rezultatu, a posao se nastavlja u pozadini
// (najviše rokPozadine).
func uRoku(ctx context.Context, sifre []string, posao func(context.Context, string) UredjajLetve) map[string]UredjajLetve {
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
				u := posao(pozadina, sifra)
				mu.Lock()
				gotovo[sifra] = u
				mu.Unlock()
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
// to bile u ProzorDobrog, po šifri (Uredjaji). Samo njima B i C mijenjaju
// značku, pa se za ostale ne čita. Rezultat se smije pamtiti uz popis;
// ručne oznake se ne pamte.
func (p *ProvjeraKvara) UredjajiLetava(ctx context.Context, letve []models.GaugeSummary) map[string]UredjajLetve {
	return p.Uredjaji(ctx, p.sifreZaUredjaj(ctx, letve))
}

// sifreZaUredjaj su šifre letava popisa kojima se čita stanje uređaja: one
// iznad praga i one koje su u ProzorDobrog bile iznad najnižeg praga. U B
// stadij takve letve ne pada ispod stadija zadnjeg dobrog očitanja (Odluke
// (23. 12. 2026.)), pa joj treba znati i uređaj koji javlja nisku
// vrijednost. Kad se te letve ne daju pročitati, ostaju samo one iznad praga.
func (p *ProvjeraKvara) sifreZaUredjaj(ctx context.Context, letve []models.GaugeSummary) []string {
	sifre := sifreIznadPraga(letve)
	if p.dobra == nil {
		return sifre
	}
	bile, err := p.dobra.LetveIznadPragaOd(ctx, p.sada().Add(-ProzorDobrog))
	if err != nil {
		log.Printf("letve iznad praga u zadnjih 14 dana se ne daju pročitati: %v", err)
		return sifre
	}
	for _, g := range letve {
		if naPopisuKvara(g) && !g.Phase.InForce() && bile[g.StationID] {
			sifre = append(sifre, g.Sifra)
		}
	}
	return sifre
}

// sifreIznadPraga su šifre letava popisa čije je zadnje očitanje iznad praga.
func sifreIznadPraga(letve []models.GaugeSummary) []string {
	var sifre []string
	for _, g := range letve {
		if g.StructureID == "" && g.Sifra != "" && g.Latest != nil && g.Phase.InForce() {
			sifre = append(sifre, g.Sifra)
		}
	}
	return sifre
}

// UzKvar je kopija popisa letava u kojoj letve s kvarom imaju Kvar: one čiji
// je uređaj pod ručnom oznakom (A, KvarLetve.UredjajOznacen) i, od letava
// iznad praga, one koje su B ili C. Ručne oznake čitaju se svaki put, pa se
// oznaka i njezino poništenje vide odmah; stanje uređaja daje uredjaji
// (UredjajiLetava), a nil znači pročitati ga sad. Za letve u A čita se i
// stanje kvara u ProzorDobrog, da zadnje dobro ne bude vrijednost u kvaru;
// sve to unutar istog RokUredjaja. Letva ispod svih pragova nema značku
// stadija, pa joj B i C ništa ne mijenjaju. Prazna mapa uredjaji znači
// stanje uređaja ne čitati (za poredak prije dijeljenja na stranice).
// Kvar iz ranijeg poziva se zanemaruje i računa iznova.
func (s *ReadingService) UzKvar(ctx context.Context, p *ProvjeraKvara, letve []models.GaugeSummary, uredjaji map[string]UredjajLetve) []models.GaugeSummary {
	if p == nil {
		return letve
	}
	oznake, greska := p.Oznake(ctx)
	sada := p.sada()
	oznacene := oznaceneLetve(letve, oznake, greska, sada)
	uredjaji, razdoblja := p.uredjajiIRazdoblja(ctx, letve, uredjaji, oznacene, sada)
	out := make([]models.GaugeSummary, len(letve))
	for i, g := range letve {
		out[i] = g
		out[i].Kvar = nil
		switch {
		case oznacene[g.Sifra]:
			out[i].Kvar = s.stadijIzDobrog(ctx, p, g, KvarIz(oznake[g.Sifra], greska, razdoblja[g.Sifra]))
		case naPopisuKvara(g):
			out[i].Kvar = s.kvarUredjaja(ctx, p, g, KvarIz(oznake[g.Sifra], greska, uredjaji[g.Sifra]))
		}
	}
	if len(oznacene) > 0 {
		poStadijuUzKvar(out)
	}
	return out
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

// kvarUredjaja je kvar letve u B ili C; nil bez kvara i ispod svih pragova.
// U C stadij je iz zadnjeg očitanja. U B je viši od dvaju: iz zadnjeg
// očitanja i iz zadnjeg dobrog u ProzorDobrog, kao u A (Odluke
// (23. 12. 2026.)). Uređaj koji javlja nisku vrijednost i čeka ručno
// očitanje tako ne skine stadij; to smije samo ručna oznaka kvara ili novo
// ručno očitanje. Kad je viši iz dobrog, Dobro je to očitanje.
func (s *ReadingService) kvarUredjaja(ctx context.Context, p *ProvjeraKvara, g models.GaugeSummary, k KvarLetve) *models.StadijUzKvar {
	st := k.Za(*g.Latest)
	if st.Slucaj == BezKvara {
		return nil
	}
	out := &models.StadijUzKvar{Dodatak: st.Dodatak(), Neprovjereno: st.Slucaj == KvarNeprovjeren, Razlog: st.Razlog, Faza: g.Phase}
	if st.Slucaj == KvarNepotvrden {
		s.visiIzDobrog(ctx, p, g, k, out)
	}
	if !out.Faza.InForce() {
		return nil
	}
	return out
}

// visiIzDobrog diže stadij letve u B na stadij zadnjeg dobrog očitanja kad
// je on viši. Zadnje dobro koje se ne da pročitati ostavlja stadij zadnjeg
// očitanja.
func (s *ReadingService) visiIzDobrog(ctx context.Context, p *ProvjeraKvara, g models.GaugeSummary, k KvarLetve, out *models.StadijUzKvar) {
	d, err := p.ZadnjeDobro(ctx, g.StationID, k)
	if err != nil || d == nil || d.LevelCm == nil {
		return
	}
	if f, err := s.fazaLetve(ctx, g.StationID, *d.LevelCm); err == nil && f.Severity() > out.Faza.Severity() {
		out.Faza, out.Dobro = f, d
	}
}

// poStadijuUzKvar ponovno slaže popis po stadiju: pregled je poredan po
// stadiju zadnjeg očitanja, a letva u A ide po stadiju zadnjeg dobrog;
// poredak ostalih ostaje.
func poStadijuUzKvar(letve []models.GaugeSummary) {
	sort.SliceStable(letve, func(i, j int) bool {
		a, b := letve[i], letve[j]
		if (a.Latest == nil) != (b.Latest == nil) {
			return a.Latest != nil
		}
		return a.FazaUzKvar().Severity() > b.FazaUzKvar().Severity()
	})
}

// uredjajiIRazdoblja čita u jednom RokUredjaja stanje uređaja letava iznad
// praga (kad uredjaji nije zadan) i stanje kvara u ProzorDobrog za letve
// s oznakom. Što ne stigne, vrijedi kao slučaj C.
func (p *ProvjeraKvara) uredjajiIRazdoblja(ctx context.Context, letve []models.GaugeSummary, uredjaji map[string]UredjajLetve,
	oznacene map[string]bool, sada time.Time) (map[string]UredjajLetve, map[string]UredjajLetve) {
	var poslovi []string
	citajUredjaje := uredjaji == nil
	var sifre []string
	if citajUredjaje {
		sifre = p.sifreZaUredjaj(ctx, letve)
		for _, s := range sifre {
			poslovi = append(poslovi, "u|"+s)
		}
	}
	razdoblja, citati := procitanaRazdoblja(ctx, oznacene)
	for _, s := range citati {
		poslovi = append(poslovi, "r|"+s)
	}
	gotovo := map[string]UredjajLetve{}
	if len(poslovi) > 0 {
		gotovo = uRoku(ctx, poslovi, func(c context.Context, posao string) UredjajLetve {
			if sifra, ima := strings.CutPrefix(posao, "u|"); ima {
				return p.uredjaj(c, sifra)
			}
			return p.uredjajRazdoblja(c, strings.TrimPrefix(posao, "r|"), sada.Add(-ProzorDobrog), sada)
		})
	}
	stigao := func(posao string) UredjajLetve {
		if u, ima := gotovo[posao]; ima {
			return u
		}
		return nestiglo
	}
	if citajUredjaje {
		uredjaji = map[string]UredjajLetve{}
		for _, s := range sifre {
			uredjaji[s] = stigao("u|" + s)
		}
	}
	for _, s := range citati {
		razdoblja[s] = stigao("r|" + s)
	}
	zapamtiRazdoblja(ctx, razdoblja)
	return uredjaji, razdoblja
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
	neprovjereno := err != nil || d == nil && k.greska
	if d != nil && d.LevelCm != nil {
		f, errPraga := s.fazaLetve(ctx, g.StationID, *d.LevelCm)
		out.Faza = f
		neprovjereno = neprovjereno || errPraga != nil || k.Za(*d).Slucaj == KvarNeprovjeren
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
