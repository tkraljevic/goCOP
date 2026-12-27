package web

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"sync"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/service"
)

// Upozorenja o kvaru mjerila (Odluke (25. 10. 2026.)): na vrhu stranice
// letve okvir dok uređaj stoji zaglavljen ili se drži daleko od prave
// razine (paket plato), i okvir kad mjerilo često odskoči i vrati se
// (odbačeni lažni skokovi); u popisu na stranici Operativni vodostaji znak
// uz letvu. Na naslovnoj dežurnog i e-poštom zasad ne. Stanje se računa na
// ovom čvoru iz očitanja koja ima. Letve kojima razinu vodi čovjek ili
// elektrana (ustava, crpna stanica, akumulacija) nemaju ni jedno ni drugo.

// KvaroviMjerila daje stanje kvara mjerila letve (plato.Procjenitelj).
type KvaroviMjerila interface {
	Stanje(ctx context.Context, sifra string) (*plato.Kvar, error)
	Ime(ctx context.Context, sifra string) string
	Sifra(ctx context.Context, id string) string
	Izuzeta(ctx context.Context, sifra string) bool
}

// SetKvaroviMjerila daje rukovatelju prepoznavanje kvara mjerila; bez
// njega stranica letve i popis o kvaru ne govore.
func (h *ReadingsHandler) SetKvaroviMjerila(f func() KvaroviMjerila) { h.kvarovi = f }

func (h *ReadingsHandler) mjerila() KvaroviMjerila {
	if h.kvarovi == nil {
		return nil
	}
	return h.kvarovi()
}

// KvarLetve je ono što stranica letve kaže o kvaru mjerila koji traje.
type KvarLetve struct {
	Tekst   string // npr. „Mjerenje stoji na 412 cm od 25. 10. u 7 h, već 30 h, a …”
	Izbacen bool   // prognoza ova očitanja ne uzima (potvrđuje susjedna letva)
	NaDnu   bool   // vjerojatno nije kvar, nego je voda ispod dosega mjerila; prognoza ih uzima
	Oznacen bool   // kvar je označio operater (ručna oznaka)
	UzimaOd string // od kada prognoza ipak uzima kvar koji je počeo pod zatvorenom oznakom, npr. „od 20. 10. u 16 h”
}

// NajviseUPopisu: okvir čestih skokova nabraja najviše toliko zadnjih.
const NajviseUPopisu = 20

// CestiSkokovi su lažni skokovi letve odbačeni u zadnjih
// models.CestiSkokoviDana dana, kad ih je barem models.CestiSkokovi. Popis
// ima najviše NajviseUPopisu zadnjih, a Broj sve.
type CestiSkokovi struct {
	Broj  int
	Dana  int
	Popis []SkokLetve
}

// Skraceno javlja da popis nema sve skokove.
func (c CestiSkokovi) Skraceno() bool { return len(c.Popis) < c.Broj }

// SkokLetve je jedan odbačeni skok za popis.
type SkokLetve struct {
	Kad   time.Time
	Opis  string // npr. „skok na 830 cm”
	Izvor string
}

// ZnakLetve je znak uz letvu u popisu.
type ZnakLetve struct {
	Kvar    string // rečenica o kvaru koji traje; prazno kad ga nema
	NaDnu   bool   // to nije kvar, nego je voda vjerojatno ispod dosega mjerila
	Oznacen bool   // kvar je označio operater, pa nije „vjerojatno”
	Skokova int    // odbačenih skokova u zadnjih CestiSkokoviDana dana, kad ih je barem CestiSkokovi
	// Teren je rečenica koliko mjerni uređaj odstupa od ručnog očitanja, kad
	// ga zbog toga treba ispraviti na terenu; prazno kad ne treba
	Teren string
	// CekaRucno je rečenica zašto vrijednosti uređaja čekaju ručno
	// očitanje (models.CekanjeRucnog); prazno kad ne čekaju
	CekaRucno string
	// Neprovjereno javlja da stanje kvara mjerila nije stiglo u roku ili se
	// nije dalo pročitati, pa letva ne smije izgledati kao ispravna
	Neprovjereno bool
}

// IspravakLetve je ono što stranica letve kaže o ispravku telemetrije po
// ručnom očitanju (Odluke (21. 11. 2026.)).
type IspravakLetve struct {
	Teren  bool   // ispravak je toliki da mjerni uređaj treba ispraviti na terenu
	Ceka   bool   // zadnje ručno očitanje dalo je razliku koja još čeka potvrdu (i uz ispravak koji vrijedi)
	Tekst  string // rečenice iza naslova okvira
	Naslov string
}

// ispravakLetve slaže okvir o ispravku telemetrije; nil kad se nema što
// reći. Ručno koje se ne računa jer je iz vremena kvara okvir i dalje
// spominje, da se vidi zašto ga program nije uzeo.
func ispravakLetve(s models.StanjeIspravka) *IspravakLetve {
	o := okvirIspravka(s)
	if o != nil {
		o.Tekst += s.TekstUKvaru()
	}
	return o
}

// okvirIspravka je okvir o ispravku i čekanju, bez ručnih iz kvara.
func okvirIspravka(s models.StanjeIspravka) *IspravakLetve {
	switch {
	case s.PrevelikaRazlika():
		t := s.RucnoKad.In(models.Zagreb)
		return &IspravakLetve{Teren: true, Naslov: "Ručno očitanje i mjerni uređaj jako se razlikuju.",
			Tekst: fmt.Sprintf("Ručno očitanje od %d. %d. u %s je %d cm, a uređaj je tada pokazivao %d cm. "+
				"Razliku veću od %d cm program ne ispravlja, jer to nije odstupanje nego kvar uređaja. Dok uređaj ne proradi, vrijedi ručno očitanje. "+
				"Dok se ručno očitanje i uređaj opet ne slože, prognoza ne uzima vrijednosti uređaja."+models.OznakaZavrsava,
				t.Day(), int(t.Month()), t.Format("15:04"), s.RucnoCm, s.SirovoCm, models.NajveciIspravak)}
	case s.PrevelikIspravak():
		return &IspravakLetve{Teren: true, Naslov: "Mjerni uređaj je vjerojatno u kvaru.",
			Tekst: fmt.Sprintf("Zadnje preuzeto očitanje upisano je uz ispravak od %+d cm. Razliku veću od %d cm program više ne ispravlja, "+
				"jer to nije odstupanje nego kvar uređaja. Očitanja upisana uz toliki ispravak treba provjeriti.", s.PomakCm, models.NajveciIspravak)}
	case s.TrebaTeren():
		return nepotvrdjen(s, &IspravakLetve{Teren: true, Naslov: "Mjerni uređaj treba ispraviti na terenu.",
			Tekst: models.OdstupanjeUredjaja(s.PomakCm) + fmt.Sprintf(" Dok se ne ispravi, program njegova očitanja ispravlja za %+d cm, a uz svako čuva i vrijednost uređaja. "+
				"Ispravak prestaje sam kad se ručno očitanje i uređaj opet slože.", s.PomakCm)})
	case s.PomakCm != 0:
		return nepotvrdjen(s, &IspravakLetve{Naslov: "Očitanja mjernog uređaja se ispravljaju.",
			Tekst: models.OdstupanjeUredjaja(s.PomakCm) + fmt.Sprintf(" Program ih zato ispravlja za %+d cm, a uz svako čuva i vrijednost uređaja.", s.PomakCm)})
	case s.CekaPotvrdu(), s.BezRucnogDulje():
		return razlikaRucnog(s)
	}
	return nil
}

// razlikaRucnog je okvir o razlici zadnjeg ručnog očitanja koja čeka
// potvrdu sljedećeg ručnog. Kad je to ručno predugo staro, potvrda više ne
// može doći, pa okvir to kaže i ne čeka
// (models.StanjeIspravka.TekstBezRucnog).
func razlikaRucnog(s models.StanjeIspravka) *IspravakLetve {
	o := &IspravakLetve{Ceka: s.CekaPotvrdu(), Naslov: "Ručno očitanje odstupa od mjernog uređaja.", Tekst: s.TekstBezRucnog()}
	if o.Tekst == "" {
		t := s.RucnoKad.In(models.Zagreb)
		o.Tekst = fmt.Sprintf("Ručno očitanje od %d. %d. u %s je %d cm, a uređaj je tada pokazivao %d cm. "+
			"Program počinje ispravljati očitanja uređaja kad razliku potvrdi sljedeće ručno očitanje. Do tada prognoza ne uzima vrijednosti uređaja."+models.OznakaZavrsava,
			t.Day(), int(t.Month()), t.Format("15:04"), s.RucnoCm, s.SirovoCm)
	}
	return o
}

// nepotvrdjen dodaje okviru ispravka koji vrijedi rečenicu kad ga zadnje
// ručno očitanje ne potvrđuje: ispravak ostaje, a drukčija razlika čeka
// potvrdu sljedećeg ručnog očitanja. Kad je zadnje ručno predugo staro,
// ništa ne čeka, a okvir kaže zašto bi čekalo i da vrijednosti uređaja
// treba provjeriti.
func nepotvrdjen(s models.StanjeIspravka, o *IspravakLetve) *IspravakLetve {
	if t := s.TekstNakonIspada() + s.TekstBezRucnog(); t != "" {
		// rečenica o ispadu zamjenjuje onu o potvrdi starog ručnog: poslije
		// ispada odlučuje prvo novo ručno, a ne sljedeće
		o.Ceka = s.CekaRucnoNakonIspada()
		o.Tekst += " " + t
		return o
	}
	if !s.CekaPotvrdu() {
		return o
	}
	t := s.RucnoKad.In(models.Zagreb)
	o.Ceka = true
	o.Tekst += fmt.Sprintf(" Zadnje ručno očitanje od %d. %d. u %s je %d cm, a uređaj je tada pokazivao %d cm. "+
		"Ta razlika čeka potvrdu sljedećeg ručnog očitanja, a do tada vrijedi dosadašnji ispravak. Do tada prognoza ne uzima vrijednosti uređaja."+models.OznakaZavrsava,
		t.Day(), int(t.Month()), t.Format("15:04"), s.RucnoCm, s.SirovoCm)
	return o
}

// umjerenjeLetve je okvir za letvu čiji se mjerni uređaj preračunava po
// umjerenju (Odluke (23. 11. 2026.)); nil kad umjerenja nema. Ima prednost
// pred okvirom o ispravku po ručnom koji vrijedi, jer se ispravak tada
// računa od već preračunate vrijednosti, a uređaj ionako treba umjeriti na
// terenu. Okvir koji traži ručno očitanje ili provjeru (trebaProvjeriti)
// stoji uz njega.
func umjerenjeLetve(st *models.Station) *IspravakLetve {
	if !st.ImaUmjerenje() {
		return nil
	}
	return &IspravakLetve{Teren: true, Naslov: "Mjerni uređaj treba umjeriti na terenu.",
		Tekst: "Uređaj krivo mjeri promjenu razine, pa program njegova očitanja preračunava po umjerenju upisanom na letvi (uređaj = " +
			brojHRf(*st.UmjerenjeOdsjecak, 1) + " + " + brojHRf(*st.UmjerenjeNagib, 4) + " · letva). " +
			"Uz svako očitanje čuva i vrijednost uređaja. Kad uređaj umjere, umjerenje na letvi treba obrisati."}
}

// trebaProvjeriti javlja da okvir o ispravku po ručnom ne kaže samo da
// ispravak vrijedi: vrijednosti uređaja čekaju ručno očitanje, ispravak je
// prevelik ili ga dugo nije potvrdilo nijedno ručno.
func trebaProvjeriti(s models.StanjeIspravka) bool {
	return s.Cekanje().Ceka() || s.PrevelikIspravak() || s.BezRucnogDulje()
}

// okviriIspravka upisuje okvir o ispravku po ručnom očitanju i okvir o
// umjerenju uređaja letve st.
func (data *ReadingHistoryData) okviriIspravka(s models.StanjeIspravka, st *models.Station) {
	data.Ispravak, data.OkvirUmjerenja = ispravakLetve(s), umjerenjeLetve(st)
	if data.OkvirUmjerenja == nil {
		return
	}
	data.Umjerenje = st.Umjerenje()
	if !trebaProvjeriti(s) {
		data.Ispravak = nil
	}
}

// upozorenjaMjerila priprema okvire o kvaru mjerila i čestim skokovima za
// stranicu letve.
func (h *ReadingsHandler) upozorenjaMjerila(ctx context.Context, data *ReadingHistoryData, st *models.Station) {
	if st == nil {
		return
	}
	// Ispravak po ručnom očitanju vrijedi i za letve izuzete iz provjere
	// kvara: razinu akumulacije vodi čovjek, ali je mjeri uređaj koji zna
	// odlutati.
	s := h.readingService.StanjeIspravka(ctx, st.ID.String(), time.Now())
	data.okviriIspravka(s, st)
	data.KvarNeprovjeren = h.kvarNeprovjeren(st)
	m := h.mjerila()
	k := stanjeMjerila(ctx, m, st.Code)
	// ručnu oznaku smije imati i izuzeta letva (elektrana), kad je prognoza čita
	h.oznakaNaStranici(ctx, data, st, k, s.Cekanje(), time.Now())
	if m != nil && m.Izuzeta(ctx, st.Code) {
		return
	}
	if k != nil && k.Oznaka == nil {
		data.KvarMjerila = okvirKvara(ctx, m, k)
	}
	data.CestiSkokovi = h.cestiSkokovi(ctx, data.GaugeKey, time.Now())
}

// kvarNeprovjeren javlja da preuzimanje na ovom računalu nije moglo
// provjeriti kvar uređaja letve; netočno na računalu koje ne preuzima.
func (h *ReadingsHandler) kvarNeprovjeren(st *models.Station) bool {
	u := h.uvoznik()
	return u != nil && u.KvarNeprovjeren(st.ID.String())
}

// stanjeMjerila je kvar mjerila (prepoznat ili ručno označen) koji traje na
// letvi; nil kad ga nema ili se ne da provjeriti.
func stanjeMjerila(ctx context.Context, m KvaroviMjerila, sifra string) *plato.Kvar {
	if m == nil || sifra == "" {
		return nil
	}
	k, err := m.Stanje(ctx, sifra)
	if err != nil {
		log.Printf("kvar mjerila %s se ne da provjeriti: %v", sifra, err)
		return nil
	}
	return k
}

// okvirKvara je ono što stranica i popis kažu o kvaru k.
func okvirKvara(ctx context.Context, m KvaroviMjerila, k *plato.Kvar) *KvarLetve {
	return &KvarLetve{Tekst: plato.Recenica(*k, func(s string) string { return m.Ime(ctx, s) }), Izbacen: k.BezPrognoze(), NaDnu: k.NaDnu,
		Oznacen: k.Oznaka != nil, UzimaOd: plato.UzimaOd(*k)}
}

// cestiSkokovi su odbačeni skokovi letve u zadnjih CestiSkokoviDana dana od
// sada, kad ih je barem CestiSkokovi; inače nil.
func (h *ReadingsHandler) cestiSkokovi(ctx context.Context, kljuc string, sada time.Time) *CestiSkokovi {
	skokovi, err := h.readingService.NedavniSkokovi(ctx, kljuc, sada.AddDate(0, 0, -models.CestiSkokoviDana))
	if err != nil {
		log.Printf("skokovi letve %s se ne daju pročitati: %v", kljuc, err)
		return nil
	}
	if len(skokovi) < models.CestiSkokovi {
		return nil
	}
	c := &CestiSkokovi{Broj: len(skokovi), Dana: models.CestiSkokoviDana}
	for _, s := range skokovi[:min(len(skokovi), NajviseUPopisu)] {
		c.Popis = append(c.Popis, SkokLetve{Kad: s.Kad, Opis: s.Opis, Izvor: models.Reading{Origin: s.Izvor}.OriginLabel()})
	}
	return c
}

// skupnaMjerila je KvaroviMjerila koje zna pročitati stanje više letava
// odjednom, bez posebnog upita za svaku letvu (plato.Procjenitelj).
type skupnaMjerila interface {
	Stanja(ctx context.Context, sifre []string) (map[string]*plato.Kvar, error)
}

// znakoviMjerila su znakovi uz letve u popisu, po ključu letve; letva bez
// kvara, čestih skokova i neprovjerenog stanja nije u mapi. Stanja svih
// letava popisa čitaju se odjednom, unutar jednog roka za stranicu.
func (h *ReadingsHandler) znakoviMjerila(ctx context.Context, letve []models.GaugeSummary, sada time.Time) map[string]ZnakLetve {
	broj, err := h.readingService.BrojNedavnihSkokova(ctx, sada.AddDate(0, 0, -models.CestiSkokoviDana))
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("skokovi letvi se ne daju pročitati: %v", err)
	}
	ispravci := h.readingService.IspravciTelemetrije(ctx)
	cekanja := h.readingService.CekanjaRucnog(ctx, sada)
	m := h.mjerila()
	sifre, poKljucu := sifreLetavaPopisa(ctx, m, letve)
	stanja, gotovo := citajStanjaMjerila(ctx, m, sifre)
	out := map[string]ZnakLetve{}
	for _, g := range letve {
		z := znakLetve(ctx, m, g, poKljucu[g.Key], stanja, gotovo, broj[g.Key])
		if g.StationID != "" {
			z.Teren, z.CekaRucno = znakIspravka(ispravci[g.StationID], cekanja[g.StationID])
		}
		if z != (ZnakLetve{}) {
			out[g.Key] = z
		}
	}
	return out
}

// sifreLetavaPopisa skuplja jedinstvene šifre letava popisa kojima se
// provjerava kvar uređaja (bez ustava i crpnih stanica) i mapu ključ -> šifra.
func sifreLetavaPopisa(ctx context.Context, m KvaroviMjerila, letve []models.GaugeSummary) ([]string, map[string]string) {
	if m == nil {
		return nil, nil
	}
	poKljucu := map[string]string{}
	vidjeno := map[string]bool{}
	var sifre []string
	for _, g := range letve {
		if jeObjektBezZnaka(g) {
			continue
		}
		if s := sifraZnaka(ctx, m, g); s != "" {
			poKljucu[g.Key] = s
			if !vidjeno[s] {
				vidjeno[s] = true
				sifre = append(sifre, s)
			}
		}
	}
	return sifre, poKljucu
}

// jeObjektBezZnaka javlja je li stavka popisa vodomjer ustave ili crpne
// stanice, koji nema znaka kvara mjernog uređaja.
func jeObjektBezZnaka(g models.GaugeSummary) bool {
	return g.Kind == models.StructureKindSluice || g.Kind == models.StructureKindPumpingStation
}

// citajStanjaMjerila čita stanje kvara svih zadanih letava unutar jednog
// roka za stranicu (service.URokuUredjaja); mapa gotovo javlja za koje je
// šifre stanje stiglo bez greške.
func citajStanjaMjerila(ctx context.Context, m KvaroviMjerila, sifre []string) (map[string]*plato.Kvar, map[string]bool) {
	if m == nil || len(sifre) == 0 {
		return nil, nil
	}
	var mu sync.Mutex
	stanja := map[string]*plato.Kvar{}
	gotovo := map[string]bool{}
	upisi := func(s string, k *plato.Kvar) {
		mu.Lock()
		stanja[s], gotovo[s] = k, true
		mu.Unlock()
	}
	if !service.URokuUredjaja(ctx, func(rokCtx context.Context) {
		if sm, ok := m.(skupnaMjerila); ok {
			citajSkupnaStanja(rokCtx, sm, sifre, upisi)
			return
		}
		citajPojedinacnaStanja(rokCtx, m, sifre, upisi)
	}) {
		log.Printf("stanje kvara mjerila u popisu nije stiglo u roku")
	}
	mu.Lock()
	defer mu.Unlock()
	return maps.Clone(stanja), maps.Clone(gotovo)
}

// citajSkupnaStanja čita stanje svih letava jednim pozivom skupnaMjerila i
// bilježi svaku letvu koja je dovršena.
func citajSkupnaStanja(ctx context.Context, sm skupnaMjerila, sifre []string, upisi func(string, *plato.Kvar)) {
	rez, err := sm.Stanja(ctx, sifre)
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		log.Printf("stanje kvara mjerila u popisu se ne da provjeriti: %v", err)
	}
	for s, k := range rez {
		upisi(s, k)
	}
}

// citajPojedinacnaStanja čita stanje mjerila šifru po šifru kad mjerila ne
// podržavaju skupno čitanje, stajući čim istekne rok.
func citajPojedinacnaStanja(ctx context.Context, m KvaroviMjerila, sifre []string, upisi func(string, *plato.Kvar)) {
	for _, s := range sifre {
		if ctx.Err() != nil {
			return
		}
		k, err := m.Stanje(ctx, s)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("kvar mjerila %s se ne da provjeriti: %v", s, err)
			continue
		}
		upisi(s, k)
	}
}

// znakIspravka su rečenice znaka uz letvu o ispravku po ručnom očitanju:
// koliko uređaj odstupa kad ga treba ispraviti na terenu, i zašto
// vrijednosti uređaja čekaju ručno očitanje; prazno kad ništa od toga.
func znakIspravka(pomak int, ceka models.CekanjeRucnog) (teren, cekaRucno string) {
	if s := (models.StanjeIspravka{PomakCm: pomak}); s.TrebaTeren() {
		teren = models.OdstupanjeUredjaja(pomak)
	}
	return teren, ceka.Recenica()
}

// kvarIzStanja pretvara pročitano stanje šifre u okvir kvara i javlja je li
// provjera izostala (istek roka ili greška).
func kvarIzStanja(ctx context.Context, m KvaroviMjerila, sifra string, stanja map[string]*plato.Kvar, gotovo map[string]bool) (*KvarLetve, bool) {
	if sifra == "" {
		return nil, false
	}
	if !gotovo[sifra] {
		return nil, true
	}
	if kv := stanja[sifra]; kv != nil {
		return okvirKvara(ctx, m, kv), false
	}
	return nil, false
}

// znakLetve je znak uz jednu letvu iz već pročitanih stanja mjerila: kvar
// koji traje, neprovjereno stanje kad provjera nije stigla i broj nedavnih
// skokova kad ih je dosta. Vodomjer ustave ili crpne stanice nema znaka, a
// izuzeta letva samo uz ručnu oznaku kvara ili neprovjereno stanje.
func znakLetve(ctx context.Context, m KvaroviMjerila, g models.GaugeSummary, sifra string, stanja map[string]*plato.Kvar, gotovo map[string]bool, skokova int) ZnakLetve {
	if jeObjektBezZnaka(g) {
		return ZnakLetve{}
	}
	k, neprovjereno := kvarIzStanja(ctx, m, sifra, stanja, gotovo)
	if sifra != "" && m.Izuzeta(ctx, sifra) {
		return znakIzuzete(k, neprovjereno)
	}
	z := ZnakLetve{Neprovjereno: neprovjereno}
	if skokova >= models.CestiSkokovi {
		z.Skokova = skokova
	}
	if k != nil {
		z.Kvar, z.NaDnu, z.Oznacen = k.Tekst, k.NaDnu, k.Oznacen
	}
	return z
}

// sifraZnaka je šifra postaje uz letvu popisa; prazno za objekt i bez
// provjere kvara.
func sifraZnaka(ctx context.Context, m KvaroviMjerila, g models.GaugeSummary) string {
	if m == nil || g.StationID == "" {
		return ""
	}
	return m.Sifra(ctx, g.StationID)
}

// znakIzuzete je znak izuzete letve (elektrana, akumulacija): samo kvar koji
// je označio operater, ili znak da provjera nije stigla.
func znakIzuzete(k *KvarLetve, neprovjereno bool) ZnakLetve {
	if neprovjereno {
		return ZnakLetve{Neprovjereno: true}
	}
	if k == nil || !k.Oznacen {
		return ZnakLetve{}
	}
	return ZnakLetve{Kvar: k.Tekst, Oznacen: true}
}
