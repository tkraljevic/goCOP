package web

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"gocop/internal/dhmz"
	"gocop/internal/led"
	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/snijeg"
)

// IzvoriNaslovne su izvori podataka sporih kartica. Postavlja ih poslužitelj,
// jer su to iste funkcije koje pune Prognoze, pločicu razmjene i brojke;
// izvor koji nije postavljen daje karticu „podaci nisu dostupni”.
type IzvoriNaslovne struct {
	Kisa func(context.Context) kisaSlivovaPodaci
	// Snijeg je snijeg na tlu u alpskim međuslivovima (SNOWGRID)
	Snijeg func() ([]snijeg.StanjeSliva, error)
	// Led je procjena leda na Dravi i Dunavu po postajama
	Led        func() ([]led.Stanje, error)
	Razmjena   func(context.Context) (RazmjenaStanje, bool)
	Brojke     func(context.Context) *BrojkePodataka
	Vrijeme    func(*http.Request) PlocaVremena
	Letve      func(context.Context) ([]models.GaugeSummary, error)
	Prije      func(context.Context, models.GaugeSummary) *int // vodostaj 24 h prije zadnjeg očitanja
	Prava      func(context.Context) (ceka int, nacin string, err error)
	Djelatnici func() ([]models.User, error)
	// UredjajiLetava je stanje mjernih uređaja letava iznad praga; pamti se
	// uz pregled letava. Nil bez provjere kvara.
	UredjajiLetava func(context.Context, []models.GaugeSummary) map[string]service.UredjajLetve
	// UzKvar je kopija pregleda letava sa stadijem uz kvar mjernog uređaja
	// (service.ReadingService.UzKvar); ručne oznake čita svaki put
	UzKvar func(context.Context, []models.GaugeSummary, map[string]service.UredjajLetve) []models.GaugeSummary
	// KvaroviOcitanja provjerava kvar mjernog uređaja za očitanja letava
	// ispod praga obrane na karticama područja, sektora i dionica
	KvaroviOcitanja func(context.Context, []service.ProvjeraOcitanja) []service.StanjeOcitanja
	// Tjedna je stanje tjedne pripreme lanca prognoze; nil bez nje
	Tjedna func() *StanjeTjedne
	// SaZaduzenjem su računi koji imaju ili su imali zaduženje: račun bez
	// uloge koji je među njima nije nov, nego je ostao bez zaduženja
	SaZaduzenjem func() (map[uuid.UUID]bool, error)
	Nepredani    func(context.Context, *models.UserPermissions, string) ([]models.VodocuvarskiList, error)
	// Teren je terenski pogled osobe: letve koje redovito očitava
	Teren func(context.Context, *models.UserPermissions, *models.User) (*service.FieldOverview, error)
	// StanjaSektora su stanja obrane dionica sektora iz akata i dionice
	// sektora s područjem kojem pripadaju
	StanjaSektora func(context.Context, string) (map[string]models.StanjeObrane, []models.Section, error)
	// Osobe su osobe s valjanom ulogom u sektoru i, kad je zadano, području
	Osobe func(sektor string, area int, uloga models.Role) ([]models.User, error)
	// Podrucja su branjena područja sektora
	Podrucja func(sektor string) ([]models.Area, error)
	// Dezurstva su plan dežurstava dnevnika COP-a, Zapisi njegovi upisi
	Dezurstva func(ctx context.Context, dnevnik string) ([]models.Dezurstvo, error)
	Zapisi    func(ctx context.Context, dnevnik string) ([]models.JournalEntry, error)
	// Listovi su dnevni listovi vodočuvara koje osoba smije čitati, po filtru
	Listovi func(context.Context, *models.UserPermissions, repository.FiltarListova) ([]models.VodocuvarskiList, error)
	// Prijave su prijave s terena koje osoba smije vidjeti, po filtru
	Prijave func(context.Context, *models.UserPermissions, repository.FiltarPrijava) ([]models.PrijavaSTerena, error)
	// ZadaciPodrucja su zadaci vodočuvara područja kojima osoba smije
	// zadavati zadatke, otvoreni i zaključeni od trenutka od, uz imena
	ZadaciPodrucja func(ctx context.Context, perms *models.UserPermissions, area int, od time.Time) ([]models.Zadatak, map[string]string, error)
	// CekajuParafu su listovi područja koje osoba smije parafirati, a još
	// ih nije parafirala
	CekajuParafu func(ctx context.Context, perms *models.UserPermissions, area int) ([]models.VodocuvarskiList, error)
	// AktiNaPotpis su nacrti akata sektora koje osoba smije ovjeriti
	AktiNaPotpis func(ctx context.Context, perms *models.UserPermissions, sektor string) ([]models.Akt, error)
	// PonudeLeda su letve na kojima opaženi led nudi akt o obrani od leda
	// sektoru u kojem osoba sastavlja nacrte (service.AktService.PonudeLeda)
	PonudeLeda func(ctx context.Context, perms *models.UserPermissions, sad time.Time) ([]service.PonudaLeda, error)
	// Sredstva za obranu: skladišta sektora ili područja, stanje skladišta,
	// sredstva na terenu sektora, promet, godišnji popisi i katalog
	Skladista        func(ctx context.Context, sektor string, area int) ([]models.Skladiste, error)
	StanjeSkladista  func(ctx context.Context, skladiste string) ([]models.StanjeVrste, error)
	SredstvaNaTerenu func(ctx context.Context, sektor string) ([]models.Stanje, error)
	PrometSredstava  func(ctx context.Context, f repository.FiltarPrometa) ([]models.Promet, error)
	PopisiSredstava  func(ctx context.Context, sektor, skladiste string, godina int) ([]models.Popis, error)
	VrsteSredstava   func(ctx context.Context) ([]models.VrstaSredstva, error)
	Posiljke         func(ctx context.Context, f repository.FiltarPosiljki) ([]models.Posiljka, error)
	// DnevniciUsluga su otvoreni dnevnici radova A.02 i A.03 područja, a
	// ListoviDnevnika dnevni listovi dnevnika
	DnevniciUsluga func(ctx context.Context, area int) ([]models.Journal, error)
	// NaloziDavatelja su nalozi koje je osoba dala izvođačima, za karticu
	// „Nalozi koje sam dao”
	NaloziDavatelja func(ctx context.Context, u *models.User) ([]models.NalogIzvodjacu, error)
	ListoviDnevnika func(ctx context.Context, dnevnik string) ([]models.JournalSheet, error)
}

// SetIzvori daje Naslovnoj izvore sporih kartica i zaboravlja zapamćene
// letve
func (h *DashboardHandler) SetIzvori(i IzvoriNaslovne) {
	h.izvori = i
	h.pamcenje.mu.Lock()
	h.pamcenje.letve = nil
	h.pamcenje.mu.Unlock()
}

// PamtiLetve je koliko dugo Naslovna pamti pregled letava. Kartice jedne
// Naslovne (područje, crpne stanice, ustave, vodostaji) traže ga u isto
// vrijeme, a pregled traje i dvije sekunde.
const PamtiLetve = 30 * time.Second

// PamtiNestiglo je koliko se dugo pamti pregled u kojem se stanje uređaja
// bar jedne letve nije dalo provjeriti (nije stiglo u roku, letva još nije
// naučena): kratko, da „nije provjereno” ne stoji pola minute, ali
// dovoljno da kartice jedne Naslovne ne čekaju svaka svoj rok.
var PamtiNestiglo = 5 * time.Second

// zapamceneLetve su zadnji pregled letava i kada je složen
type zapamceneLetve struct {
	mu    sync.Mutex
	kad   time.Time
	traje time.Duration // PamtiLetve ili PamtiNestiglo
	letve []models.GaugeSummary
	// uredjaji je stanje uređaja letava iznad praga u tom pregledu
	uredjaji map[string]service.UredjajLetve
}

// errBezLetava je greška dok poslužitelj nema pregled letava
var errBezLetava = errors.New("pregled letava nije postavljen")

// letve su letve iz izvora. Unutar PamtiLetve od zadnjeg pregleda vraća
// isti, a kartice koje ih traže u isto vrijeme čekaju jedan pregled.
func (h *DashboardHandler) letve(ctx context.Context) ([]models.GaugeSummary, error) {
	l, _, err := h.pregledLetava(ctx)
	return l, err
}

// pregledLetava su zapamćene letve i stanje mjernih uređaja onih iznad
// praga, složeno uz isti pregled.
func (h *DashboardHandler) pregledLetava(ctx context.Context) ([]models.GaugeSummary, map[string]service.UredjajLetve, error) {
	if h.izvori.Letve == nil {
		return nil, nil, errBezLetava
	}
	p := &h.pamcenje
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.letve != nil && time.Since(p.kad) < p.traje {
		return p.letve, p.uredjaji, nil
	}
	l, err := h.izvori.Letve(ctx)
	if err != nil {
		return l, nil, err
	}
	var u map[string]service.UredjajLetve
	if h.izvori.UredjajiLetava != nil {
		// pregled pamte i drugi, pa ga prekinut zahtjev ne smije pokvariti
		u = h.izvori.UredjajiLetava(context.WithoutCancel(ctx), l)
	}
	p.letve, p.uredjaji, p.kad, p.traje = l, u, time.Now(), PamtiLetve
	for _, x := range u {
		if x.Neprovjereno() {
			p.traje = PamtiNestiglo
			break
		}
	}
	return l, u, nil
}

// letveUzKvar su zapamćene letve sa stadijem uz kvar mjernog uređaja, za
// karticu Vodostaji. Ručne oznake kvara čitaju se svaki put, pa se oznaka
// i njezino poništenje vide odmah. Stanje uređaja uz novi pregled i stanje
// označenih letava čekaju zajedno jedan rok (service.SJednimRokom), a ne
// svaki svoj.
func (h *DashboardHandler) letveUzKvar(ctx context.Context) ([]models.GaugeSummary, error) {
	ctx = service.SJednimRokom(ctx)
	l, u, err := h.pregledLetava(ctx)
	if err != nil || h.izvori.UzKvar == nil {
		return l, err
	}
	return h.izvori.UzKvar(ctx, l, u), nil
}

// nedostupna je kartica čiji izvor podataka nije stigao
func nedostupna(id, tekst string) KarticaNaslovne {
	k := glavaKartice(id)
	k.Prazno = &PraznaKartica{Vrsta: PraznoNedostupno, Tekst: tekst}
	return k
}

// glavaKartice je kartica s naslovom i poveznicom, bez tijela
func glavaKartice(id string) KarticaNaslovne {
	k := glaveKartica[id]
	k.ID = id
	return k
}

// vodostaji: letve iznad praga u cijeloj državi, od najvišeg stupnja; za
// dežurnog i rukovoditelja obrane izvođača samo letve njegova sektora, za
// rukovoditelja područja sve letve područja
func (h *DashboardHandler) vodostaji(ctx context.Context, perms *models.UserPermissions, sad time.Time) KarticaNaslovne {
	ctx = service.SJednimRokom(ctx) // i dopuna kvara ispod praga čeka u istom roku
	letve, err := h.letveUzKvar(ctx)
	if err != nil {
		return nedostupna(kVodostaji, "Vodostaji trenutačno nisu dostupni.")
	}
	prije := bezPrije
	if h.izvori.Prije != nil {
		prije = func(g models.GaugeSummary) *int { return h.izvori.Prije(ctx, g) }
	}
	dopuni := func(l []models.GaugeSummary) []models.GaugeSummary { return h.dopuniKvarIspodPraga(ctx, l, sad) }
	return karticaVodostajaZa(letve, perms, prije, dopuni, sad)
}

// bezDopune vraća letve bez dopune kvara ispod praga, kad su dovoljne samo
// letve vidljive na kartici.
func bezDopune(l []models.GaugeSummary) []models.GaugeSummary { return l }

// dopuniKvarIspodPraga upisuje kvar mjernog uređaja letvama ispod praga
// obrane koje kartica mjesta prikazuje, da se umjesto lažne promjene u 24 h
// pokaže napomena o kvaru.
func (h *DashboardHandler) dopuniKvarIspodPraga(ctx context.Context, letve []models.GaugeSummary, sad time.Time) []models.GaugeSummary {
	if h.izvori.KvaroviOcitanja == nil {
		return letve
	}
	zaProvjeru, indeksi := kandidatiIspodPraga(letve, sad)
	if len(zaProvjeru) == 0 {
		return letve
	}
	out := slices.Clone(letve)
	for j, s := range h.izvori.KvaroviOcitanja(ctx, zaProvjeru) {
		if s.Slucaj != service.BezKvara {
			g := out[indeksi[j]]
			g.Kvar = &models.StadijUzKvar{Dodatak: s.Dodatak(), Neprovjereno: s.Slucaj == service.KvarNeprovjeren, Razlog: s.Razlog, Faza: g.Phase}
			out[indeksi[j]] = g
		}
	}
	return out
}

// kandidatiIspodPraga bira svježe letve ispod praga obrane čije je zadnje
// očitanje s mjernog uređaja i još nema izračunat kvar.
func kandidatiIspodPraga(letve []models.GaugeSummary, sad time.Time) ([]service.ProvjeraOcitanja, []int) {
	var zaProvjeru []service.ProvjeraOcitanja
	var indeksi []int
	for i, g := range letve {
		if !zaProvjeruIspodPraga(g, sad) {
			continue
		}
		zaProvjeru = append(zaProvjeru, service.ProvjeraOcitanja{
			Sifra: g.Sifra, Umjerenje: g.Umjerenje, Ocitanje: *g.Latest,
		})
		indeksi = append(indeksi, i)
	}
	return zaProvjeru, indeksi
}

// zaProvjeruIspodPraga javlja treba li letvi provjeriti kvar uređaja izvan
// obrane od poplava.
func zaProvjeruIspodPraga(g models.GaugeSummary, sad time.Time) bool {
	if g.StructureID != "" || g.Kvar != nil || g.Phase.InForce() || g.Sifra == "" {
		return false
	}
	return svjeze(g, sad) && g.Latest.LevelCm != nil && g.Latest.Source != models.ReadingSourceManual
}

// bezPrije: promjena u 24 h se ne zna
func bezPrije(models.GaugeSummary) *int { return nil }

// karticaVodostajaZa slaže karticu Vodostaji za ulogu osobe
func karticaVodostajaZa(letve []models.GaugeSummary, perms *models.UserPermissions, prije func(models.GaugeSummary) *int, dopuni func([]models.GaugeSummary) []models.GaugeSummary, sad time.Time) KarticaNaslovne {
	switch ulogaKartice(perms, kVodostaji, sad) {
	case uSektor:
		sektor := sektorOsobe(perms, sad)
		return vodostajiSektora(dopuni(letveSektora(letve, sektor)), prije, sektor, sad)
	case uDezurni:
		letve = letveSektora(letve, *dezurnaDuznost(&perms.User, sad).SectorID)
	case uIzvObrana:
		letve = letveSektora(letve, *duznostObraneIzvodjaca(&perms.User, sad).SectorID)
	case uPodrucje:
		area := *duznostPodrucja(&perms.User, sad).AreaID
		return karticaVodostajaPodrucja(dopuni(letvePodrucja(letve, area)), prije, area, sad)
	case uUgovor:
		area := *duznostUgovora(&perms.User, sad).AreaID
		return karticaVodostajaPodrucja(dopuni(letvePodrucja(letve, area)), prije, area, sad)
	}
	return karticaVodostaja(letve, prije, sad)
}

// rokVodostaja je koliko kartica Događanja čeka pregled letava. Pregled zna
// trajati i dvije sekunde, a stranica se ne šalje dok se ne iscrta cijela.
var rokVodostaja = 300 * time.Millisecond

// letveUVodostajima su letve koje osoba vidi u kartici Vodostaji (retci
// koji se crtaju, bez onih pod „Više”). Kartica Događanja po njima ne
// ponavlja očitanje iznad praga iste letve (Odluke (17. 12. 2026.),
// prijava #19). Pregled letava kreće odmah, usporedno sa zidom, a funkcija
// koja se vrati čeka ga najviše rokVodostaja; nil kad osoba nema karticu
// Vodostaji, kad pregleda nema ili kad nije stigao na vrijeme (Događanja
// tada ništa ne preskaču, a stranica ne čeka). Kartica Vodostaji zatim isti
// pregled uzme iz pamćenja.
func (h *DashboardHandler) letveUVodostajima(ctx context.Context, perms *models.UserPermissions, sad time.Time) func() map[string]bool {
	if ulogaKartice(perms, kVodostaji, sad) == "" || ulogaKartice(perms, kDogadjanja, sad) == "" {
		return func() map[string]bool { return nil }
	}
	gotovo := make(chan map[string]bool, 1)
	go func() {
		// panic ovdje ne smije srušiti program: net/http hvata samo panic
		// u gorutini zahtjeva
		defer func() {
			if p := recover(); p != nil {
				log.Printf("naslovna: letve kartice Vodostaji: %v", p)
				gotovo <- nil
			}
		}()
		letve, err := h.letveUzKvar(ctx)
		if err != nil {
			gotovo <- nil
			return
		}
		out := map[string]bool{}
		for _, r := range karticaVodostajaZa(letve, perms, bezPrije, bezDopune, sad).Vidljivi() {
			if r.Letva != "" {
				out[r.Letva] = true
			}
		}
		gotovo <- out
	}()
	var jednom sync.Once
	var out map[string]bool
	return func() map[string]bool {
		jednom.Do(func() {
			rok := time.NewTimer(rokVodostaja)
			defer rok.Stop()
			select {
			case out = <-gotovo:
			case <-rok.C:
			}
		})
		return out
	}
}

// letveSektora su letve koje pripadaju sektoru ili ih sektor prati: prvo
// letve na dionicama sektora i objekti sektora, zatim letve koje sektor samo
// prati (Mohács, Bratislava...). Unutar svake skupine poredak ostaje.
func letveSektora(letve []models.GaugeSummary, sektor string) []models.GaugeSummary {
	var svoje, prati []models.GaugeSummary
	for _, g := range letve {
		switch {
		case g.SectorID == sektor || slices.Contains(g.SektoriDionica, sektor):
			svoje = append(svoje, g)
		case slices.Contains(g.SectorIDs, sektor):
			prati = append(prati, g)
		}
	}
	return append(svoje, prati...)
}

// karticaVodostaja slaže letve iznad praga (Odluke (31. 10. 2026.), državna
// razina); uz vodostaj piše vrijeme očitanja i promjena u 24 h, a promjenu
// računa samo za retke koji se vide
func karticaVodostaja(letve []models.GaugeSummary, prije func(models.GaugeSummary) *int, sad time.Time) KarticaNaslovne {
	k := glavaKartice(kVodostaji)
	k.HitnoNaziv = "iznad praga"
	for _, g := range letve {
		if len(k.Redovi) >= NajviseRedaka {
			prije = bezPrije
		}
		if r, ok := redakIznadPraga(g, prije, sad); ok {
			k.Redovi = append(k.Redovi, r)
		}
	}
	// letva kojoj se stadij ne zna ne broji se, pa ide iza
	slices.SortStableFunc(k.Redovi, func(a, b RedakKartice) int { return cmp.Compare(boolBroj(b.Hitno), boolBroj(a.Hitno)) })
	if len(k.Redovi) == 0 {
		k.Prazno = praznaKarticaVodostaja(letve, sad)
	}
	return k
}

// praznaKarticaVodostaja daje stanje kartice Vodostaji kad nema redaka iznad
// praga. Letve bez pragova i objekti ne broje se među letve bez svježeg
// očitanja; kad nijedna letva s pragom nema svježe očitanje, kartica ne
// pokazuje zelenu kvačicu. Tko prati samo letve bez praga, nema što čekati.
func praznaKarticaVodostaja(letve []models.GaugeSummary, sad time.Time) *PraznaKartica {
	svjezih, bez := 0, 0
	for _, g := range letve {
		if g.StructureID != "" || g.BezPraga {
			continue
		}
		if imaSvjeziVodostaj(g, sad) {
			svjezih++
		} else {
			bez++
		}
	}
	if svjezih == 0 && (bez > 0 || len(letve) == 0) {
		return &PraznaKartica{Vrsta: PraznoCeka, Tekst: "U zadnja tri dana nema očitanja letava."}
	}
	tekst := "Nijedna letva nije iznad praga."
	if bez > 0 {
		tekst += fmt.Sprintf(" %d %s očitanja u zadnja tri dana.", bez, models.UzBrojHR(bez, "letva nema", "letve nemaju", "letava nema"))
	}
	return &PraznaKartica{Vrsta: PraznoGotovo, Tekst: tekst}
}

func imaSvjeziVodostaj(g models.GaugeSummary, sad time.Time) bool {
	if g.Kvar != nil && g.Kvar.Oznacen {
		d := g.Kvar.Dobro
		return d != nil && d.LevelCm != nil && sad.Sub(d.MeasuredAt) <= NeaktualnoOcitanje
	}
	return svjeze(g, sad) && g.Latest.LevelCm != nil
}

// redakIznadPraga je redak letve na državnoj kartici Vodostaji; false kad
// letva nije iznad praga ili joj je zadnje očitanje staro. Letva kojoj se
// stadij nije dao odrediti (StadijUzKvar.StadijNepoznat) ostaje na kartici,
// bez stadija. Objekt nema retka: vodostaj upisan preko objekta stoji na
// letvi objekta, pa bi to bila ista letva još jednom.
func redakIznadPraga(g models.GaugeSummary, prije func(models.GaugeSummary) *int, sad time.Time) (RedakKartice, bool) {
	if g.StructureID != "" {
		return RedakKartice{}, false
	}
	if g.Kvar != nil && g.Kvar.Oznacen {
		return redakOznacenog(g, sad)
	}
	if !svjeze(g, sad) || g.Latest.LevelCm == nil {
		return RedakKartice{}, false
	}
	if !g.FazaUzKvar().InForce() && !stadijSeNeZna(g.Kvar) {
		return RedakKartice{}, false
	}
	return redakLetve(g, prije, sad), true
}

// redakLetve: ime, vrijeme očitanja i promjena u 24 h, vodostaj desno i
// stupanj obrane ispod, kad je letva iznad praga. U B stadij može biti iz
// zadnjeg dobrog očitanja, pa uz njega piše iz kojeg.
func redakLetve(g models.GaugeSummary, prije func(models.GaugeSummary) *int, sad time.Time) RedakKartice {
	cm, f := *g.Latest.LevelCm, g.FazaUzKvar()
	r := RedakKartice{Ikona: "minus", Glavno: g.Name, Sporedno: satOcitanja(g.Latest.MeasuredAt, sad), Vrijednost: g.Latest.VodostajTekst(),
		URL: g.URL, Letva: g.StationID, Staro: sad.Sub(g.Latest.MeasuredAt) > StaroOcitanje}
	if f.InForce() {
		r.Hitno, r.Oznaka = true, &OznakaRetka{Tekst: f.Label() + dodatakStadija(g.Kvar, sad), Razred: f.PillClass()}
	}
	if g.Kvar != nil {
		// B i C: umjesto promjene u 24 h razlog, a iza stadija dodatak; bez
		// stadija dodatak je ovdje
		if stadijSeNeZna(g.Kvar) {
			r.Sporedno += " · " + g.Kvar.Dodatak
		}
		r.Sporedno += " · " + g.Kvar.Razlog
		return r
	}
	if p := prije(g); p != nil && models.JeKota(*p) == models.JeKota(cm) {
		d := cm - *p
		r.Sporedno += fmt.Sprintf(" · %+d cm u 24 h", d)
		r.Ikona = map[bool]string{true: "trending-up", false: "trending-down"}[d >= 0]
	}
	return r
}

// redakOznacenog je redak letve pod ručnom oznakom kvara (slučaj A):
// odlučuje samo zadnje dobro očitanje. Kad je iznad praga, redak je kao za
// svaku letvu iznad praga, s vodostajem i stadijem iz njega. Vrijedi do 14
// dana (service.ProzorDobrog), kao na popisu Očitanja i na stranici letve,
// a uz staro očitanje piše datum. Kad je zadnje dobro ispod praga ili ga
// nema, letve na kartici nema, ma što uređaj pokazivao.
// Kad se kvar ili zadnje dobro nisu dali provjeriti, uz stadij piše „nije
// provjereno”, a letva bez pročitanog dobrog stoji s crticom. Kad se ne daju
// pročitati pragovi letve, redak ostaje s brojem i „nije provjereno”, bez
// stadija.
func redakOznacenog(g models.GaugeSummary, sad time.Time) (RedakKartice, bool) {
	k := g.Kvar
	d := k.Dobro
	r := RedakKartice{Ikona: "minus", Glavno: g.Name, URL: g.URL, Letva: g.StationID}
	switch {
	case d == nil || d.LevelCm == nil:
		if !k.Neprovjereno {
			return RedakKartice{}, false
		}
		// zadnje dobro se nije dalo pročitati: letva ne nestaje bez riječi
		r.Sporedno, r.Vrijednost, r.Staro = k.Dodatak+" · "+k.Razlog, "—", true
		return r, true
	case !k.Faza.InForce() && !stadijSeNeZna(k):
		return RedakKartice{}, false
	}
	r.Sporedno = satOcitanja(d.MeasuredAt, sad) + " · " + k.Razlog
	r.Vrijednost, r.Staro = d.VodostajTekst(), sad.Sub(d.MeasuredAt) > StaroOcitanje
	if stadijSeNeZna(k) {
		r.Sporedno = satOcitanja(d.MeasuredAt, sad) + " · " + k.Dodatak + " · " + k.Razlog
		return r, true
	}
	r.Hitno, r.Oznaka = true, &OznakaRetka{Tekst: k.Faza.Label(), Razred: k.Faza.PillClass()}
	if k.Dodatak != "" {
		r.Oznaka.Tekst += " · " + k.Dodatak
	}
	return r, true
}

// stadijSeNeZna javlja da se stadij letve uz kvar uređaja nije dao
// odrediti, pa ona ostaje na kartici s brojem i „nije provjereno”.
func stadijSeNeZna(k *models.StadijUzKvar) bool { return k != nil && k.StadijNepoznat }

// StaroOcitanje je koliko staro očitanje kartica pokazuje sivo: letva
// koja se očitava jednom na dan ima ga dan ranije
const StaroOcitanje = 36 * time.Hour

// NeaktualnoOcitanje je očitanje koje više ne govori o stanju: letva koja
// se tri dana nije očitala ne stoji na kartici kao da je danas iznad praga
// (npr. letva s očitanjem od prije mjesec dana)
const NeaktualnoOcitanje = 72 * time.Hour

// satOcitanja: „07:00” za današnje očitanje, inače i datum „30. 10. 07:00”
func satOcitanja(t, sad time.Time) string {
	s := kadNaslovne(t, sad)
	return strings.TrimPrefix(s, "danas ")
}

// jaceOborine: međuslivovi u kojima pada neuobičajeno jaka kiša
func (h *DashboardHandler) jaceOborine(ctx context.Context) KarticaNaslovne {
	if h.izvori.Kisa == nil {
		return nedostupna(kJaceOborine, nedostupnaKisa)
	}
	return karticaJacihOborina(h.izvori.Kisa(ctx), time.Now())
}

// karticaJacihOborina: lanac međuslivova i svaki međusliv iznad svog praga
// kiše s trakom prema pragu (posebno tijelo „kisa”, crtež 11a od 14. 11.);
// obični retci ostaju za broj hitnih i ispis bez tijela. Bez kiše iznad
// praga kartica je prazna i lanca nema (Odluke 14. 11. 2026.).
func karticaJacihOborina(p kisaSlivovaPodaci, sad time.Time) KarticaNaslovne {
	k := glavaKartice(kJaceOborine)
	k.HitnoNaziv = "s jakom kišom"
	// jača kiša ide na vrh, da ne ostane skrivena pod „Više”; ista razina
	// ostaje redom međuslivova
	slivovi := slices.Clone(p.Upozorenja)
	sort.SliceStable(slivovi, func(i, j int) bool { return slivovi[i].Razina > slivovi[j].Razina })
	for _, s := range slivovi {
		k.Redovi = append(k.Redovi, redakKarticeKise(s, opisKise(s), s.Razina >= 2))
	}
	// međusliv bez boje kojem kiša dolazi u 72 h ima svoj redak, pa kartica
	// nije prazna dan prije nego što boja dođe (Odluke (22. 12. 2026.))
	for _, s := range samoDolazi(p.Slivovi) {
		k.Redovi = append(k.Redovi, redakKarticeKise(s, prognoza.NapomenaDolazi72(s.StanjeSliva), false))
	}
	ocjena := ocjeniSlivove(p.Slivovi)
	if len(k.Redovi) > 0 {
		k.Tijelo, k.Podaci = "kisa", kisaNaslovne(p, slivovi, sad)
		k.Napomena = ocjena.napomena()
	} else {
		k.Prazno = praznaKarticaKise(p, ocjena)
	}
	return k
}

// redakKarticeKise je obični redak kartice za međusliv
func redakKarticeKise(s SlivUKisi, sporedno string, hitno bool) RedakKartice {
	return RedakKartice{Glavno: imeSliva(s), Sporedno: sporedno, Istaknuto: "kisa", Hitno: hitno, URL: "/slivovi#sliv-" + s.Sliv}
}

// opisKise: „52 mm u 3 dana (0 mm u zadnja 24 h) · još 15 mm u 2 dana ·
// ovoliko kiše padne prosječno jednom godišnje (u 3 dana) · porast u
// prognozi: …”. Pokazuje sva tri razdoblja, jer prag može prijeći kiša bilo
// kojeg od njih, a uz učestalost kaže kojeg. Kad nekog dana nema, piše
// „barem” i zbroj dana koji se znaju.
func opisKise(s SlivUKisi) string {
	palo := brojHRf(s.Palo24, 0) + " mm u zadnja 24 h"
	if u72 := s.BaremPalo72(); s.ImaPalo72 && u72 > 0 || math.Round(u72) > math.Round(s.Palo24) {
		palo = barem(s.ImaPalo72) + brojHRf(u72, 0) + " mm u 3 dana (" + palo + ")"
	}
	dijelovi := []string{palo}
	if u48 := s.BaremDolazi48(); math.Round(u48) > 0 {
		dijelovi = append(dijelovi, "još "+barem(s.ImaDolazi48)+brojHRf(u48, 0)+" mm u 2 dana")
	}
	if s.Ucestalost != "" {
		u := s.Ucestalost
		if prozor := prozoriOpisa[s.Zasto]; prozor != "" {
			u += " (" + prozor + ")"
		}
		dijelovi = append(dijelovi, u)
	}
	if p := porastRetka(s); p != "" {
		dijelovi = append(dijelovi, p)
	}
	return strings.Join(dijelovi, " · ")
}

// barem stoji ispred zbroja kiše kojem nedostaje neki dan
func barem(potpun bool) string {
	if potpun {
		return ""
	}
	return "barem "
}

// prozoriOpisa kažu u retku kartice iz kojeg je razdoblja učestalost
var prozoriOpisa = map[string]string{"palo u zadnja 72 sata": "u 3 dana", "palo i očekuje se u 72 sata": "u 3 dana s prognozom"}

// vrijeme: upozorenja DHMZ-a, trenutno vrijeme i prognoza regije za mjesto
// osobe
func (h *DashboardHandler) vrijeme(r *http.Request) KarticaNaslovne {
	if h.izvori.Vrijeme == nil {
		return nedostupna(kVrijeme, "Podaci DHMZ-a trenutačno nisu dostupni.")
	}
	return karticaVremena(h.izvori.Vrijeme(r))
}

// karticaVremena: najprije upozorenja za županiju mjesta, pa ostala po
// regijama, onda „Sada” i prognoza regije. Upozorenje DHMZ-a nikad nema
// plohu u boji faze, samo crtu i natpis (Odluke (31. 10. 2026.)).
func karticaVremena(p PlocaVremena) KarticaNaslovne {
	k := glavaKartice(kVrijeme)
	if p.Mjesto != "" {
		k.Naslov = "Vrijeme · " + p.Mjesto
	}
	for _, u := range p.Upozorenja {
		k.Redovi = append(k.Redovi, redakUpozorenja(u))
	}
	if r, ima := redakOstalihUpozorenja(p.Ostala, time.Now()); ima {
		k.Redovi = append(k.Redovi, r)
	}
	if r, ima := redakSada(p); ima {
		k.Redovi = append(k.Redovi, r)
	}
	// prognoza regije stoji cijela: DHMZ je piše u nekoliko rečenica, a
	// odrezana na kraju gubi baš temperaturu i vjetar
	if p.Prognoza != "" {
		k.Redovi = append(k.Redovi, RedakKartice{Ikona: "calendar", Glavno: "Prognoza · " + p.Regija, Sporedno: p.Prognoza})
	}
	return uzNepoznataUpozorenja(k, p, time.Now())
}

// uzNepoznataUpozorenja stavlja na vrh kartice da se upozorenja ne daju
// pročitati: kartica bez njih izgledala bi kao da upozorenja nema. Kad se od
// DHMZ-a ne zna ništa, stoji samo da podaci nisu dostupni.
func uzNepoznataUpozorenja(k KarticaNaslovne, p PlocaVremena, sada time.Time) KarticaNaslovne {
	switch {
	case p.BezUpozorenja && (len(k.Redovi) > 0 || p.zastarjelaUpozorenja() || p.imaJedanDanUpozorenja()):
		k.Redovi = append([]RedakKartice{redakNedostupnihUpozorenja(p, sada)}, k.Redovi...)
	case len(k.Redovi) == 0:
		k.Prazno = &PraznaKartica{Vrsta: PraznoNedostupno, Tekst: "Podaci DHMZ-a trenutačno nisu dostupni."}
	}
	return k
}

func redakNedostupnihUpozorenja(p PlocaVremena, sada time.Time) RedakKartice {
	if p.zastarjelaUpozorenja() {
		return RedakKartice{
			Ikona:    "triangle-alert",
			Glavno:   "Upozorenja DHMZ-a ne daju se pročitati",
			Sporedno: "zadnja su pročitana " + kadProcitano(p.UpozorenjaProcitano, sada) + " i više ne vrijede",
		}
	}
	return RedakKartice{Ikona: "triangle-alert", Glavno: p.porukaNedostupnihUpozorenja()}
}

// razineUpozorenja su riječi i razredi crte za razine upozorenja DHMZ-a
var razineUpozorenja = map[int]string{2: "žuto", 3: "narančasto", 4: "crveno"}

// redakUpozorenja: „DHMZ · Žuto upozorenje za kišu”, područje i vrijeme
func redakUpozorenja(u dhmz.Upozorenje) RedakKartice {
	sporedno := []string{u.Podrucje}
	if !u.Od.IsZero() {
		sporedno = append(sporedno, u.Od.In(models.Zagreb).Format("2. 1. 15:04")+"–"+u.Do.In(models.Zagreb).Format("15:04"))
	}
	return RedakKartice{Ikona: "triangle-alert", Glavno: "DHMZ · " + nazivUpozorenja(u),
		Sporedno: strings.Join(sporedno, " · "), Istaknuto: fmt.Sprintf("dhmz-%d", u.Razina), Hitno: u.Razina >= 3}
}

// nazivUpozorenja: DHMZ ga piše cijelog („Narančasto upozorenje za vjetar”);
// samo događaj („vjetar”) dobije razinu riječima
func nazivUpozorenja(u dhmz.Upozorenje) string {
	if strings.Contains(strings.ToLower(u.Dogadjaj), "upozorenje") {
		return u.Dogadjaj
	}
	return razineUpozorenja[u.Razina] + " upozorenje: " + u.Dogadjaj
}

// redakOstalihUpozorenja sažme upozorenja drugih područja u jedan redak
// („DHMZ · 18 upozorenja drugdje”, „u 7 područja · najviše narančasto”) s
// crtom najviše razine. Broj je isti kao na Prognozama › Vrijeme, a klik
// ondje otvara popis po područjima.
func redakOstalihUpozorenja(ostala []dhmz.Upozorenje, sada time.Time) (RedakKartice, bool) {
	d := upozorenjaDrugdje(ostala, sada)
	if d == nil {
		return RedakKartice{}, false
	}
	return RedakKartice{Ikona: "triangle-alert", Glavno: "DHMZ · " + brojUpozorenjaRijecima(d.Ukupno) + " drugdje",
		Sporedno:  "u " + uPodrucja(len(d.Podrucja)) + " · najviše " + razineUpozorenja[d.Razina],
		Istaknuto: fmt.Sprintf("dhmz-%d", d.Razina), URL: "/prognoze/vrijeme?drugdje=1"}, true
}

// redakSada: temperatura i opis s najbliže postaje, vjetar i kiša s
// najbližeg kišomjera
func redakSada(p PlocaVremena) (RedakKartice, bool) {
	if p.Postaja == nil {
		return RedakKartice{}, false
	}
	glavno := p.Postaja.Opis
	if p.Postaja.Temp != nil {
		glavno = strings.TrimSuffix(brojHRf(*p.Postaja.Temp, 0)+" °C · "+p.Postaja.Opis, " · ")
	}
	var sporedno []string
	if v := vjetarRijecima(p.Postaja.VjetarSmjer, p.Postaja.VjetarBrzina); v != "" { // isto kao na Prognozama › Vrijeme
		sporedno = append(sporedno, v)
	}
	if i := p.Izmjereno; i != nil && i.Danas != nil {
		sporedno = append(sporedno, "kišomjer "+i.Naziv+": "+brojHRf(*i.Danas, 1)+" mm danas")
	}
	return RedakKartice{Ikona: "cloud-rain", Glavno: glavno, Sporedno: strings.Join(sporedno, " · ")}, true
}

// skrati reže tekst na granici riječi i dodaje tri točke
func skrati(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	i := strings.LastIndex(string(r[:n]), " ")
	if i < 0 {
		i = len(string(r[:n]))
	}
	return strings.TrimRight(string(r[:n])[:i], " ,.;") + "…"
}

// sustav: razmjena s ostalim računalima, zadnja prognoza i koliko podataka
// sustav nosi
func (h *DashboardHandler) sustav(ctx context.Context, sad time.Time) KarticaNaslovne {
	if h.izvori.Razmjena == nil {
		return nedostupna(kSustav, "Stanje sustava trenutačno nije dostupno.")
	}
	r, ima := h.izvori.Razmjena(ctx)
	if !ima {
		return nedostupna(kSustav, "Stanje sustava trenutačno nije dostupno.")
	}
	var b *BrojkePodataka
	if h.izvori.Brojke != nil {
		b = h.izvori.Brojke(ctx)
	}
	return karticaSustava(r, b, sad)
}

// karticaSustava: jedan redak za razmjenu, prognozu i podatke; pune brojke
// su u Administraciji (Odluke (31. 10. 2026.)). Malo mjesta na disku stoji
// prvo, istim riječima kao u e-pošti, jer pun disk ruši program, a
// administrator bez spremljenog sandučića e-poštu ne dobiva (Odluke 5. 12. 2026.).
func karticaSustava(r RazmjenaStanje, b *BrojkePodataka, sad time.Time) KarticaNaslovne {
	k := glavaKartice(kSustav)
	for _, d := range r.Disk {
		k.Redovi = append(k.Redovi, RedakKartice{Ikona: "triangle-alert", Glavno: d.Poruka, Sporedno: d.Savjet,
			URL: "/administracija/potrosnja#pot-disk", Hitno: true})
	}
	k.Redovi = append(k.Redovi, redakRazmjene(r, sad))
	if n := r.NevidljivihIspravaka; n > 0 {
		k.Redovi = append(k.Redovi, RedakKartice{Ikona: "triangle-alert", Glavno: glavnoIspravaka(n), Sporedno: savjetIspravaka, URL: putIspravaka, Hitno: true})
	}
	if r.Prognoza.Ima {
		p := RedakKartice{Ikona: "gauge", Glavno: "Prognoza izdana " + kadNaslovne(r.Prognoza.Izdano, sad), URL: "/prognoze"}
		if r.Prognoza.Izdavac != "" {
			p.Sporedno = "izračunalo računalo " + r.Prognoza.Izdavac
		}
		if r.PrognozaKasni() {
			p.Sporedno, p.Hitno = "zadnja prognoza je starija od tri sata", true
		}
		k.Redovi = append(k.Redovi, p)
	}
	if b != nil && b.Zapisa > 0 {
		k.Redovi = append(k.Redovi, RedakKartice{Ikona: "layers", Glavno: "Podaci na ovom računalu", Sporedno: opisPodataka(b)})
	}
	return k
}

// redakRazmjene: koliko je računala usklađeno i kad je bila zadnja razmjena
func redakRazmjene(r RazmjenaStanje, sad time.Time) RedakKartice {
	red := RedakKartice{Ikona: "refresh-cw", URL: "/sinkronizacija"}
	if !r.UMrezi {
		red.Glavno, red.Sporedno = "Razmjena: računalo nije u mreži", "podaci se ne razmjenjuju s drugim računalima"
		return red
	}
	uskladjenih := 0
	var zadnja time.Time
	for _, c := range r.Cvorovi {
		if c.uskladjen() {
			uskladjenih++
		}
		if c.Zadnja != nil && c.Zadnja.After(zadnja) {
			zadnja = *c.Zadnja
		}
	}
	n := len(r.Cvorovi)
	red.Glavno = fmt.Sprintf("Razmjena: %d od %d %s usklađeno", uskladjenih, n, models.UzBrojHR(n, "računala", "računala", "računala"))
	if r.Sredeno() {
		red.Glavno = fmt.Sprintf("Razmjena: %d %s usklađen%s", n, models.UzBrojHR(n, "računalo", "računala", "računala"), models.UzBrojHR(n, "o", "a", "o"))
	}
	red.Sporedno = "zadnja " + kadNaslovne(zadnja, sad)
	if len(r.Upozorenja) > 0 {
		red.Sporedno, red.Hitno = r.Upozorenja[0], true
	}
	return red
}

// opisPodataka: „48,3 mil. zapisa · 212 letava · vodostaji od 1. 1. 1900.”
func opisPodataka(b *BrojkePodataka) string {
	zapisa := brojHRf(float64(b.Zapisa), 0) + " zapisa"
	if b.Zapisa >= 1_000_000 {
		zapisa = brojHRf(float64(b.Zapisa)/1e6, 1) + " mil. zapisa"
	}
	dijelovi := []string{zapisa, fmt.Sprintf("%d %s", b.Letvi, models.UzBrojHR(b.Letvi, "letva", "letve", "letava"))}
	if b.NajstarijiDan != "" {
		dijelovi = append(dijelovi, "vodostaji od "+b.NajstarijiDan)
	}
	return strings.Join(dijelovi, " · ")
}

// stavkeZaRijesiti su izvori kartice Čeka tebe globalnog administratora
type stavkeZaRijesiti struct {
	Perms      *models.UserPermissions
	Stanja     []service.StanjeObrane
	Nepredani  map[string][]models.VodocuvarskiList // sektor → nepredani listovi
	PravaCeka  int
	PravaNacin string
	BezUloge   []models.User
	// BezZaduzenja su računi koji su imali zaduženje, a više nemaju nijedno
	BezZaduzenja []models.User
	// uprava sektora: akti na potpis i prijave s terena sektora
	Akti    []models.Akt
	Prijave []models.PrijavaSTerena
	Sektor  string
	NaPutu  []RedakKartice // COP: pošiljke dugo na putu
	// Model je upozorenje tjedne pripreme lanca prognoze (globalni
	// administrator); prazno bez njega
	Model       string
	Neprocitano neprocitanoNaslovne
}

// zaRijesiti spaja posao svih uloga osobe koje imaju tu karticu
func (h *DashboardHandler) zaRijesiti(r *http.Request, perms *models.UserPermissions, sad time.Time) KarticaNaslovne {
	var kartice []KarticaNaslovne
	for _, u := range ulogeNaslovne(perms, sad) {
		if slices.Contains(karticeZaUlogu[u], kZaRijesiti) {
			kartice = append(kartice, h.zaRijesitiUloge(r, perms, u, sad))
		}
	}
	if k, ima := h.ponudeLeda(r, perms, sad); ima && len(kartice) > 0 {
		kartice = append([]KarticaNaslovne{k}, kartice...) // obrana od leda ide na vrh, kao akt na potpis
	}
	return spojiZaRijesiti(kartice)
}

// spojiZaRijesiti spaja kartice Čeka tebe više uloga: retci bez
// ponavljanja, a prazna je tek kad nijedna uloga nema posla. Nedostupan
// izvor bilo koje uloge ostaje vidljiv i uz pročitane retke.
func spojiZaRijesiti(kartice []KarticaNaslovne) KarticaNaslovne {
	if len(kartice) == 0 {
		k := glavaKartice(kZaRijesiti)
		k.Prazno = &PraznaKartica{Vrsta: PraznoGotovo, Tekst: "Ništa te ne čeka."}
		return k
	}
	k := kartice[0]
	k.Redovi, k.Napomena = nil, ""
	vidjeno := map[string]bool{}
	var nedostupne []string
	for _, d := range kartice {
		nedostupne = spojiStavkeKartice(&k, d, vidjeno, nedostupne)
	}
	dovrsiSpojenuKarticu(&k, nedostupne)
	return k
}

func spojiStavkeKartice(k *KarticaNaslovne, d KarticaNaslovne, vidjeno map[string]bool, nedostupne []string) []string {
	for _, red := range d.Redovi {
		if kljuc := red.URL + "|" + red.Glavno + "|" + red.Sporedno; !vidjeno[kljuc] {
			vidjeno[kljuc] = true
			k.Redovi = append(k.Redovi, red)
		}
	}
	k.Napomena = spojiNapomenu(k.Napomena, d.Napomena)
	if d.Prazno != nil && d.Prazno.Vrsta == PraznoNedostupno {
		k.Prazno = d.Prazno
		if d.Prazno.Tekst != "" && !slices.Contains(nedostupne, d.Prazno.Tekst) {
			nedostupne = append(nedostupne, d.Prazno.Tekst)
		}
	}
	return nedostupne
}

func dovrsiSpojenuKarticu(k *KarticaNaslovne, nedostupne []string) {
	k.Broj = len(k.Redovi)
	if k.Broj > 0 {
		k.Prazno = nil
		for _, t := range nedostupne {
			k.Napomena = spojiNapomenu(k.Napomena, t)
		}
		return
	}
	if len(nedostupne) > 1 {
		k.Prazno = &PraznaKartica{Vrsta: PraznoNedostupno, Tekst: strings.Join(nedostupne, " ")}
	}
}

// zaRijesitiUloge je kartica Čeka tebe jedne uloge: područje, sektor,
// skladište, ugovor i dionica imaju svoj posao, a ostali posao uprave
func (h *DashboardHandler) zaRijesitiUloge(r *http.Request, perms *models.UserPermissions, uloga string, sad time.Time) KarticaNaslovne {
	switch uloga {
	case uPodrucje:
		return h.zaRijesitiPodrucjaSve(r.Context(), perms, duznostiPodrucja(&perms.User, sad), sad)
	case uSektor:
		return h.zaRijesitiSektore(r, perms, sektoriUprave(&perms.User, sad), sad)
	case uSkladiste:
		return h.zaRijesitiSkladistara(r.Context(), perms, sad)
	case uUgovor:
		return h.zaRijesitiUgovora(r.Context(), perms, sad)
	case uDionica:
		return h.zaRijesitiDionica(r.Context(), perms, duznostiDionica(&perms.User, sad), sad)
	}
	return h.zaRijesitiUprave(r, perms, uloga, sad)
}

// zaRijesitiUprave skuplja posao globalnog administratora, uprave i
// dežurnog: sektorsko izvješće u obrani, nepredane dnevne listove, a
// administratoru i promjene prava i nove djelatnike
func (h *DashboardHandler) zaRijesitiUprave(r *http.Request, perms *models.UserPermissions, uloga string, sad time.Time) KarticaNaslovne {
	ctx := r.Context()
	s := stavkeZaRijesiti{Perms: perms, Nepredani: map[string][]models.VodocuvarskiList{}}
	data := DashboardViewData{ViewAsBanner: viewBanner(r)}
	h.samoStanjeObrane(r, perms, &data) // kartica treba samo stanje, zid ne
	s.Stanja = data.Stanja
	h.nepredaniPoSektorima(ctx, perms, &s)
	if uloga == uDezurni {
		h.dugoNaPutuDezurnog(ctx, perms, sad, &s)
	}
	if perms.IsGlobalAdmin {
		h.stavkeAdmina(ctx, &s)
	}
	return karticaZaRijesiti(s, sad)
}

func (h *DashboardHandler) dugoNaPutuDezurnog(ctx context.Context, perms *models.UserPermissions, sad time.Time, s *stavkeZaRijesiti) {
	sektori := sektoriDezurnog(&perms.User, sad)
	vidjeni := map[string]bool{}
	for _, sektor := range sektori {
		redovi, err := h.dugoNaPutu(ctx, sektor, sad)
		s.Neprocitano.dodaj("pošiljke na putu", err)
		for _, r := range redovi {
			if r.URL != "" && vidjeni[r.URL] {
				continue
			}
			vidjeni[r.URL] = true
			if len(sektori) > 1 {
				prefiksSporednoJedan(&r, "Sektor "+sektor)
			}
			s.NaPutu = append(s.NaPutu, r)
		}
	}
}

func (h *DashboardHandler) nepredaniPoSektorima(ctx context.Context, perms *models.UserPermissions, s *stavkeZaRijesiti) {
	if h.izvori.Nepredani == nil {
		return
	}
	for _, st := range s.Stanja {
		l, err := h.izvori.Nepredani(ctx, perms, st.Sektor)
		s.Neprocitano.dodaj("nepredani dnevni listovi", err)
		if len(l) > 0 {
			s.Nepredani[st.Sektor] = l
		}
	}
}

func (h *DashboardHandler) stavkeAdmina(ctx context.Context, s *stavkeZaRijesiti) {
	if h.izvori.Prava != nil {
		var err error
		s.PravaCeka, s.PravaNacin, err = h.izvori.Prava(ctx)
		s.Neprocitano.dodaj("promjene prava", err)
	}
	var err error
	s.BezUloge, s.BezZaduzenja, err = h.racuniBezUloge()
	s.Neprocitano.dodaj("djelatnici", err)
	s.Model = upozorenjeModela(h.izvori.Tjedna)
}

// racuniBezUloge su računi koji su se prijavili, a nemaju zaduženje: novi i
// oni koji su ga imali; bez imenika nema ni jednih
func (h *DashboardHandler) racuniBezUloge() (novi, bivsi []models.User, err error) {
	if h.izvori.Djelatnici == nil {
		return nil, nil, nil
	}
	svi, err := h.izvori.Djelatnici()
	if err != nil {
		return nil, nil, err
	}
	var imali map[uuid.UUID]bool
	if h.izvori.SaZaduzenjem != nil {
		imali, _ = h.izvori.SaZaduzenjem() // bez popisa svi bez uloge su novi, kao prije
	}
	novi, bivsi = razdvojiBezUloge(noviBezUloge(svi), imali)
	return novi, bivsi, nil
}

// noviBezUloge su računi koji su se prijavili, a još nemaju ulogu. Djelatnik
// iz imenika koji se nikad nije prijavio ne čeka ništa (Odluke
// (30. 10. 2026.), 15: novi račun nema zadanu ulogu).
func noviBezUloge(svi []models.User) []models.User {
	var out []models.User
	for i := range svi {
		if svi[i].IsActive && svi[i].LastLoginAt != nil && cekaUlogu(&svi[i]) {
			out = append(out, svi[i])
		}
	}
	return out
}

// razdvojiBezUloge dijeli račune bez uloge na nove i one koji su imali
// zaduženje (imali), pa su ga izgubili opozivom ili istekom
func razdvojiBezUloge(bez []models.User, imali map[uuid.UUID]bool) (novi, bivsi []models.User) {
	for _, u := range bez {
		if imali[u.ID] {
			bivsi = append(bivsi, u)
		} else {
			novi = append(novi, u)
		}
	}
	return novi, bivsi
}

// karticaZaRijesiti: najprije ono što obrana traži danas, pa listovi, pa
// prava i djelatnici; broj uz naslov je broj stavki
func karticaZaRijesiti(s stavkeZaRijesiti, sad time.Time) KarticaNaslovne {
	k := glavaKartice(kZaRijesiti)
	k.Redovi = append(k.Redovi, redakModela(s.Model)...)
	for _, a := range s.Akti {
		k.Redovi = append(k.Redovi, redakAkta(a))
	}
	for _, st := range s.Stanja {
		if trebaSektorsko(st) {
			k.Redovi = append(k.Redovi, RedakKartice{Ikona: "file-text", Glavno: "Sektorsko izvješće " + st.Sektor + " još nije sastavljeno",
				Sporedno: st.Stadij.Naziv() + " · rok 10:00", URL: urlSektorskogIzvjesca(s.Perms, st.Sektor), Hitno: true})
		}
	}
	k.Redovi = append(k.Redovi, redoviNepredanih(s.Nepredani)...)
	k.Redovi = append(k.Redovi, redoviPrijava(s.Prijave, s.Sektor, sad)...)
	k.Redovi = append(k.Redovi, s.NaPutu...)
	if s.PravaCeka > 0 {
		k.Redovi = append(k.Redovi, redakPrava(s.PravaCeka, s.PravaNacin))
	}
	if r, ima := redakBezUloge(s.BezUloge, sad); ima {
		k.Redovi = append(k.Redovi, r)
	}
	if r, ima := redakBezZaduzenja(s.BezZaduzenja); ima {
		k.Redovi = append(k.Redovi, r)
	}
	dovrsiZaRijesiti(&k, s.Neprocitano)
	return k
}

func trebaSektorsko(st service.StanjeObrane) bool {
	return st.Stadij.InForce() && !st.Sektorsko && !st.SektorskoNeprocitano
}

// urlSektorskogIzvjesca vraća poveznicu na sastavljanje sektorskog izvješća
// samo onome tko smije otvoriti ShowSektorskoNovo (UpravaSektora).
func urlSektorskogIzvjesca(perms *models.UserPermissions, sektor string) string {
	if perms == nil || sektor == "" || !perms.CanAdminister(sektor, 0) {
		return ""
	}
	return "/sektorsko-izvjesce/novo?sektor=" + sektor
}

// redoviNepredanih: po sektoru koliko listova nije predano i od kada
func redoviNepredanih(poSektoru map[string][]models.VodocuvarskiList) []RedakKartice {
	sektori := make([]string, 0, len(poSektoru))
	for s := range poSektoru {
		sektori = append(sektori, s)
	}
	sort.Strings(sektori)
	var out []RedakKartice
	for _, s := range sektori {
		l := poSektoru[s]
		najstariji := l[0].Datum
		for _, x := range l {
			if x.Datum.Before(najstariji) {
				najstariji = x.Datum
			}
		}
		n := len(l)
		out = append(out, RedakKartice{Ikona: "notebook-pen",
			Glavno:   fmt.Sprintf("%d %s", n, models.UzBrojHR(n, "dnevni list nije predan", "dnevna lista nisu predana", "dnevnih listova nije predano")),
			Sporedno: fmt.Sprintf("Sektor %s · najstariji od %d. %d.", s, najstariji.Day(), int(najstariji.Month())),
			URL:      "/vodocuvar?sektor=" + s + "&ceka=" + cekaPredaju})
	}
	return out
}

// redakPrava: promjene prava koje čekaju potvrdu i gdje se o njima odlučuje
func redakPrava(n int, nacin string) RedakKartice {
	sporedno := "Odluči na stranici Stanje razmjene"
	if nacin != repository.OdlukaOvdje {
		sporedno = "Odluči na računalu s ključem mreže"
	}
	return RedakKartice{Ikona: "key-round", Glavno: fmt.Sprintf("%d %s potvrdu", n, models.UzBrojHR(n, "promjena prava čeka", "promjene prava čekaju", "promjena prava čeka")),
		Sporedno: sporedno, URL: "/sinkronizacija"}
}

// redakBezZaduzenja: djelatnik koji je imao zaduženje, a sad nema nijedno
// (opozvano ili isteklo); uprava mu daje novo ili bilježi odlazak
func redakBezZaduzenja(bez []models.User) (RedakKartice, bool) {
	switch len(bez) {
	case 0:
		return RedakKartice{}, false
	case 1:
		return RedakKartice{Ikona: "user", Glavno: "Djelatnik bez zaduženja", Sporedno: bez[0].FullName + " · dodijeli zaduženje ili zabilježi odlazak",
			URL: "/users/" + bez[0].ID.String()}, true
	}
	var imena []string
	for _, u := range bez[:min(3, len(bez))] {
		imena = append(imena, u.FullName)
	}
	n := len(bez)
	return RedakKartice{Ikona: "users", Glavno: fmt.Sprintf("%d %s bez zaduženja", n, models.UzBrojHR(n, "djelatnik", "djelatnika", "djelatnika")),
		Sporedno: strings.Join(imena, ", "), URL: "/users"}, true
}

// redakBezUloge: novi djelatnik koji čeka ulogu, ili koliko ih čeka
func redakBezUloge(bez []models.User, sad time.Time) (RedakKartice, bool) {
	switch len(bez) {
	case 0:
		return RedakKartice{}, false
	case 1:
		u := bez[0]
		return RedakKartice{Ikona: "user", Glavno: "Novi djelatnik čeka ulogu", Sporedno: u.FullName + ", zadnja prijava: " + danNaslovne(*u.LastLoginAt, sad),
			URL: "/users/" + u.ID.String()}, true
	}
	var imena []string
	for _, u := range bez[:min(3, len(bez))] {
		imena = append(imena, u.FullName)
	}
	n := len(bez)
	return RedakKartice{Ikona: "users", Glavno: fmt.Sprintf("%d %s ulogu", n, models.UzBrojHR(n, "novi djelatnik čeka", "nova djelatnika čekaju", "novih djelatnika čeka")),
		Sporedno: strings.Join(imena, ", "), URL: "/users"}, true
}
