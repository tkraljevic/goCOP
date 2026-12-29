package web

import (
	"bytes"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Kartice Naslovne po ulozi. Globalni administrator ima sve; glavni
// rukovoditelj i voditelj Glavnog centra isto, bez Sustava (Odluke
// (31. 10. 2026.)).
const (
	kStanjeObrane = "stanje-obrane"
	kZaRijesiti   = "za-rijesiti"
	kVodostaji    = "vodostaji"
	kVrijeme      = "vrijeme"
	kJaceOborine  = "jace-oborine"
	kDogadjanja   = "dogadjanja"
	kSustav       = "sustav"
)

// Uloge s vlastitom Naslovnom. Osoba s više dužnosti vidi kartice svih
// svojih uloga, redom prednosti i bez ponavljanja; traka i raspored su po
// prvoj (Odluke 17. 11. 2026.).
const (
	uAdmin     = "admin"
	uUprava    = "uprava"
	uSektor    = "sektor"
	uDezurni   = "dezurni"
	uPodrucje  = "podrucje"
	uDionica   = "dionica"
	uVodocuvar = "vodocuvar"
	uSkladiste = "skladiste"
	uUgovor    = "ugovor"  // ovlaštenik za praćenje ugovora A.02 ili A.03
	uUsluga    = "usluga"  // voditelj usluga izvođača
	uIzvObrana = "obrana"  // rukovoditelj obrane izvođača i zamjenik: kao usluga, uz stanje obrane i prognozu sektora
	uObjekt    = "objekt"  // strojar, rukovatelj, voditelj posade
	uPregled   = "pregled" // preglednik: samo čita, uz imena dežurnih i događanja
	uGost      = "gost"    // gost obrane i analitičar: samo gledaju, bez imena
	// uCeka je račun bez dužnosti: samo čita kao preglednik (Odluke
	// (21. 11. 2026.)), ali nema sektor, pa nema ni stanje obrane ni
	// događanja, koja se filtriraju po sektoru osobe
	uCeka = "ceka"
	// uNepotpuno je račun s važećom dužnošću po kojoj nije prepoznata
	// nijedna uloga Naslovne, najčešće jer joj nije upisano područje ili
	// sektor. Ima kartice kao uCeka i traku koja kaže što fali (Odluke
	// 5. 12. 2026.).
	uNepotpuno = "nepotpuno"
)

// ulogaNaslovne je prva uloga osobe, po kojoj su traka i raspored Naslovne;
// prazno samo bez prava
func ulogaNaslovne(perms *models.UserPermissions, sad time.Time) string {
	if u := ulogeNaslovne(perms, sad); len(u) > 0 {
		return u[0]
	}
	return ""
}

// ulogeNaslovne su sve uloge osobe s vlastitom Naslovnom, redom prednosti
func ulogeNaslovne(perms *models.UserPermissions, sad time.Time) []string {
	if perms == nil {
		return nil
	}
	var out []string
	for _, p := range pravilaUloga {
		if p.ima(perms, sad) {
			out = append(out, p.uloga)
		}
	}
	if len(out) == 0 {
		out = append(out, uNepotpuno)
	}
	return out
}

// ulogaKartice je prva uloga osobe koja ima tu karticu; po njoj se kartica
// slaže (vodostaji rukovoditelja dionice nisu vodostaji dežurnog)
func ulogaKartice(perms *models.UserPermissions, id string, sad time.Time) string {
	for _, u := range ulogeNaslovne(perms, sad) {
		if slices.Contains(karticeZaUlogu[u], id) {
			return u
		}
	}
	return ""
}

// pravilaUloga su uloge Naslovne redom prednosti, svaka s pravilom
var pravilaUloga = []struct {
	uloga string
	ima   func(*models.UserPermissions, time.Time) bool
}{
	{uAdmin, func(p *models.UserPermissions, _ time.Time) bool { return p.IsGlobalAdmin }},
	{uUprava, func(p *models.UserPermissions, _ time.Time) bool { return p.DrzavnaUprava() }},
	{uSektor, func(p *models.UserPermissions, sad time.Time) bool { return duznostSektora(&p.User, sad) != nil }},
	{uDezurni, func(p *models.UserPermissions, sad time.Time) bool { return dezurnaDuznost(&p.User, sad) != nil }},
	{uPodrucje, func(p *models.UserPermissions, sad time.Time) bool { return duznostPodrucja(&p.User, sad) != nil }},
	{uUgovor, func(p *models.UserPermissions, sad time.Time) bool { return duznostUgovora(&p.User, sad) != nil }},
	{uDionica, func(p *models.UserPermissions, sad time.Time) bool { return len(duznostiDionica(&p.User, sad)) > 0 }},
	{uVodocuvar, func(p *models.UserPermissions, sad time.Time) bool { return terenskaDuznost(&p.User, sad) != nil }},
	{uIzvObrana, func(p *models.UserPermissions, sad time.Time) bool {
		return duznostObraneIzvodjaca(&p.User, sad) != nil
	}},
	{uUsluga, func(p *models.UserPermissions, sad time.Time) bool { return duznostUsluga(&p.User, sad) != nil }},
	{uObjekt, func(p *models.UserPermissions, sad time.Time) bool { return duznostNaObjektu(&p.User, sad) != nil }},
	{uSkladiste, func(p *models.UserPermissions, sad time.Time) bool { return duznostSkladista(&p.User, sad) != nil }},
	{uPregled, func(p *models.UserPermissions, sad time.Time) bool { return imaUlogu(&p.User, models.RoleViewer, sad) }},
	{uGost, func(p *models.UserPermissions, sad time.Time) bool {
		return imaUlogu(&p.User, models.RoleGuest, sad) || imaUlogu(&p.User, models.RoleAnalyst, sad)
	}},
	{uCeka, func(p *models.UserPermissions, _ time.Time) bool { return cekaUlogu(&p.User) }},
}

// karticeZaUlogu su kartice Naslovne po ulozi, redom
var karticeZaUlogu = map[string][]string{
	uAdmin:     {kStanjeObrane, kZaRijesiti, kVodostaji, kVrijeme, kJaceOborine, kSnijeg, kLed, kDogadjanja, kSustav},
	uUprava:    {kStanjeObrane, kZaRijesiti, kVodostaji, kVrijeme, kJaceOborine, kSnijeg, kLed, kDogadjanja},
	uSektor:    {kStanjeSektora, kZaRijesiti, kDnevnikCOP, kNaloziDao, kVodostaji, kVrijeme, kJaceOborine, kSnijeg, kLed},
	uDezurni:   {kMojeDezurstvo, kZaRijesiti, kStanjeSektora, kDnevnikCOP, kVodostaji, kVrijeme, kJaceOborine, kSnijeg, kLed},
	uPodrucje:  {kPodrucje, kZaRijesiti, kZadaciPodrucja, kCrpneStanice, kUstave, kNaloziDao, kVodostaji, kVrijeme, kJaceOborine, kSnijeg, kLed},
	uDionica:   {kMojeDionice, kZaRijesiti, kObjektiDionica, kNaloziDao, kVodostaji, kVrijeme, kJaceOborine, kSnijeg, kLed},
	uVodocuvar: {kDnevniList, kZadaci, kMojeLetve, kVrijeme, kLed},
	uUgovor:    {kUgovor, kZaRijesiti, kNalozi, kVodostaji, kVrijeme, kJaceOborine, kSnijeg, kLed},
	uUsluga:    {kDnevnikRadova, kNaloziOvl, kLjudiNaTerenu, kVrijeme},
	uIzvObrana: {kStanjeObrane, kDnevnikRadova, kNaloziOvl, kLjudiNaTerenu, kVodostaji, kVrijeme, kJaceOborine, kSnijeg, kLed},
	uObjekt:    {kMojiObjekti, kNaloziObjektu, kVrijeme},
	uSkladiste: {kZaRijesiti, kSkladiste, kSredstvaTeren, kPrometSredstva},
	uPregled:   {kStanjeObrane, kDogadjanja, kVodostaji, kVrijeme, kJaceOborine, kSnijeg, kLed},
	uGost:      {kStanjeObrane, kVodostaji, kVrijeme, kJaceOborine, kSnijeg, kLed},
	uCeka:      {kVodostaji, kVrijeme, kJaceOborine, kSnijeg, kLed},
	uNepotpuno: {kVodostaji, kVrijeme, kJaceOborine, kSnijeg, kLed},
}

// imaUlogu: osoba ima valjanu dužnost s ulogom
func imaUlogu(u *models.User, uloga models.Role, sad time.Time) bool {
	return slices.ContainsFunc(models.VazecaZaduzenja(u.Duties, sad), func(d models.Duty) bool { return d.Role == uloga })
}

// TrakaPregleda je napomena iznad kartica gosta i preglednika
const TrakaPregleda = "Račun za pregled: možeš gledati, ali ne i upisivati."

// TrakaCekaUlogu je napomena iznad kartica računa koji još nema dužnost
const TrakaCekaUlogu = "Tvoj račun čeka da mu administrator dodijeli ulogu. Dotad možeš samo gledati."

// Trake računa čijoj dužnosti fali područje ili sektor (uNepotpuno)
const (
	TrakaBezPodrucja = "Tvojoj dužnosti nije upisano branjeno područje. Javi administratoru."
	TrakaBezSektora  = "Tvojoj dužnosti nije upisan sektor. Javi administratoru."
	TrakaBezNaslovne = "Tvoja dužnost još nema svoje kartice na Naslovnoj. Ostale stranice otvori iz izbornika."
)

// trakaNepotpune kaže što fali važećoj dužnosti po kojoj Naslovna nije
// prepoznala ulogu: branjeno područje, ako ga uloga traži, pa sektor
func trakaNepotpune(u *models.User, sad time.Time) string {
	duznosti := models.VazecaZaduzenja(u.Duties, sad)
	for _, d := range duznosti {
		if d.AreaID == nil && trebaPodrucje(d.Role) {
			return TrakaBezPodrucja
		}
	}
	for _, d := range duznosti {
		if d.SectorID == nil || *d.SectorID == "" {
			return TrakaBezSektora
		}
	}
	return TrakaBezNaslovne
}

// trebaPodrucje: uloga ima Naslovnu tek uz upisano branjeno područje
func trebaPodrucje(r models.Role) bool {
	switch r {
	case models.RoleWaterGuard, models.RoleAreaLeader, models.RoleAreaDeputy, models.RoleSectionLeader, models.RoleSectionDeputy,
		models.RoleMachinist, models.RoleFacilityOperator, models.RoleCrewLeader:
		return true
	}
	return r.ProgramUgovora() != "" || r.Izvodjac()
}

// karticeUloge su kartice Naslovne svih uloga osobe: najprije kartice prve
// uloge, pa nove kartice svake sljedeće; nil samo bez prava. Za
// riješiti koju donosi tek sljedeća uloga ide na vrh, da posao ne padne
// ispod kartica prve uloge.
func karticeUloge(perms *models.UserPermissions) []string {
	var out []string
	for _, u := range ulogeNaslovne(perms, time.Now()) {
		for _, id := range karticeZaUlogu[u] {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	if i := slices.Index(out, kZaRijesiti); i > 0 && !slices.Contains(karticeZaUlogu[ulogaNaslovne(perms, time.Now())], kZaRijesiti) {
		out = slices.Insert(slices.Delete(out, i, i+1), 0, kZaRijesiti)
	}
	return dodajKarticeDuznosti(out, perms, time.Now())
}

// brojDuznostiKartice: kartice koje se slažu po jednoj dužnosti, i koliko
// osoba ima takvih dužnosti (bez ponavljanja istog područja ili ugovora).
// Osoba s više njih dobije karticu za svaku (dodajKarticeDuznosti).
var brojDuznostiKartice = map[string]func(*models.User, time.Time) int{
	kPodrucje: brojPodrucjaKartica, kZadaciPodrucja: brojPodrucjaKartica, kCrpneStanice: brojPodrucjaKartica, kUstave: brojPodrucjaKartica,
	kUgovor: brojUgovoraKartica, kNalozi: brojUgovoraKartica,
	kDnevnikRadova: brojUslugaKartica, kNaloziOvl: brojUslugaKartica, kLjudiNaTerenu: brojUslugaKartica,
	kSkladiste: brojSkladistaKartica, kSredstvaTeren: brojSkladistaKartica, kPrometSredstva: brojSkladistaKartica,
}

// dodajKarticeDuznosti iza svake kartice koja se slaže po dužnosti dodaje
// istu karticu za drugu i svaku daljnju dužnost, redom kojim su upisane:
// „podrucje@2”, „podrucje@3”. Prva ostaje bez broja, pa osobi s jednom
// dužnošću Naslovna ostaje ista.
func dodajKarticeDuznosti(ids []string, perms *models.UserPermissions, sad time.Time) []string {
	var out []string
	for _, id := range ids {
		out = append(out, id)
		if broj, ima := brojDuznostiKartice[id]; ima {
			for n := 2; n <= broj(&perms.User, sad); n++ {
				out = append(out, id+"@"+strconv.Itoa(n))
			}
		}
	}
	return out
}

// osnovaKartice je vrsta kartice bez rednog broja dužnosti
func osnovaKartice(id string) string {
	osnova, _, _ := strings.Cut(id, "@")
	return osnova
}

// rbDuznosti je indeks dužnosti po kojoj se kartica slaže: 0 bez broja,
// n-1 za „…@n”
func rbDuznosti(id string) int {
	_, broj, ima := strings.Cut(id, "@")
	n, err := strconv.Atoi(broj)
	if !ima || err != nil || n < 1 {
		return 0
	}
	return n - 1
}

// duznostKartice je dužnost po kojoj se slaže kartica id iz dužnosti te
// vrste; nil kad je u međuvremenu istekla
func duznostKartice(svi []models.Duty, id string) *models.Duty {
	if i := rbDuznosti(id); i < len(svi) {
		return &svi[i]
	}
	return nil
}

// naslovDuznosti dopisuje naslovu kartice područje ili ugovor dužnosti kad
// osoba ima više dužnosti te vrste; s jednom naslov ostaje kakav jest
func naslovDuznosti(broj int, oznaka string) func(KarticaNaslovne) KarticaNaslovne {
	return func(k KarticaNaslovne) KarticaNaslovne {
		if broj > 1 && !strings.Contains(k.Naslov, oznaka) {
			k.Naslov += " · " + oznaka
		}
		return k
	}
}

// kartice slaže kartice Naslovne za osobu. Spore kartice dobiju samo glavu i
// adresu s koje se tijelo učita nakon stranice.
func (h *DashboardHandler) kartice(r *http.Request, perms *models.UserPermissions, data *DashboardViewData) []KarticaNaslovne {
	var out []KarticaNaslovne
	for _, id := range karticeUloge(perms) {
		if k, ima := h.karticaKojaPostoji(r, perms, data, id); ima {
			out = append(out, poveznicaKojuVidi(k, data.Modules))
		}
	}
	return out
}

// karticaKojaPostoji slaže karticu po oznaci; Snijeg u Alpama postoji samo
// dok ima puno snijega, a Led na rijekama samo u sezoni leda kad zbroj hladnih dana krene
func (h *DashboardHandler) karticaKojaPostoji(r *http.Request, perms *models.UserPermissions, data *DashboardViewData, id string) (KarticaNaslovne, bool) {
	if id == kSnijeg {
		return h.karticaSnijega(data.Modules)
	}
	if id == kLed {
		return h.karticaLeda(data.Modules)
	}
	return h.kartica(r, perms, data, id), true
}

// preusmjeriKisuBezRegistara preusmjerava karticu Jača kiša bez modula
// Registri na /prognoze/vrijeme (otvoreno svima s Očitanjima), jer je ondje
// ista kiša po međuslivovima.
func preusmjeriKisuBezRegistara(k KarticaNaslovne, vis models.Visibility) KarticaNaslovne {
	if k.ID == kJaceOborine && !vis.Sees(models.ModuleRegisters) && vis.Sees(models.ModuleReadings) {
		k.Poveznica, k.URL = "Vrijeme", "/prognoze/vrijeme"
	}
	return k
}

// poveznicaKojuVidi skida poveznicu kartice koja vodi u modul koji račun ne
// vidi, da ne vodi na zabranjenu stranicu (voditelj usluga ima karticu
// Vrijeme, a modul Očitanja s Prognozama zadano nema)
func poveznicaKojuVidi(k KarticaNaslovne, vis models.Visibility) KarticaNaslovne {
	k = preusmjeriKisuBezRegistara(k, vis)
	if !vidiPutanju(k.URL, vis) {
		k.Poveznica, k.URL = "", ""
	}
	if len(k.Redovi) > 0 {
		k.Redovi = slices.Clone(k.Redovi)
		for i := range k.Redovi {
			if !vidiPutanju(k.Redovi[i].URL, vis) {
				k.Redovi[i].URL = ""
			}
		}
	}
	if p, ok := k.Podaci.(KisaNaslovne); ok && !vis.Sees(models.ModuleRegisters) {
		k.Podaci = ocistiPovezniceKise(p)
	}
	return k
}

func vidiPutanju(u string, vis models.Visibility) bool {
	putanja, _, _ := strings.Cut(u, "?")
	putanja, _, _ = strings.Cut(putanja, "#")
	m := moduleForPath(putanja)
	return m == "" || vis.Sees(m)
}

func ocistiPovezniceKise(p KisaNaslovne) KisaNaslovne {
	p.ViseURL = ""
	p.Lanac = slices.Clone(p.Lanac)
	for i := range p.Lanac {
		p.Lanac[i].Polja = slices.Clone(p.Lanac[i].Polja)
		for j := range p.Lanac[i].Polja {
			p.Lanac[i].Polja[j].URL = ""
		}
	}
	p.Retci = slices.Clone(p.Retci)
	for i := range p.Retci {
		p.Retci[i].URL = ""
	}
	return p
}

// kartica slaže jednu karticu po oznaci
func (h *DashboardHandler) kartica(r *http.Request, perms *models.UserPermissions, data *DashboardViewData, id string) KarticaNaslovne {
	switch osnovaKartice(id) {
	case kStanjeObrane:
		return h.karticaStanja(perms, data)
	case kDogadjanja:
		return karticaDogadjanja(data.Zid, data.uVodostajima(), time.Now())
	case kDnevniList, kZadaci:
		return h.karticaKnjige(r, id)
	case kMojeDezurstvo, kDnevnikCOP, kStanjeSektora:
		return h.karticaDezurnog(r, perms, data, id)
	case kPodrucje:
		return lijenaKarticaPodrucja(perms, id)
	}
	return lijenaKartica(id)
}

// karticaStanja je Stanje obrane. Izvođač ne vidi dnevnik COP-a ni
// dežurstva (Odluke (30. 10. 2026.), 2), pa mu redak ne vodi u dnevnik i
// ne kaže tko dežura; gost ne vidi imena.
func (h *DashboardHandler) karticaStanja(perms *models.UserPermissions, data *DashboardViewData) KarticaNaslovne {
	vidiCOP := !service.JeIzvodjacZaCOP(&perms.User)
	return karticaStanjaObrane(data.Stanja, h.imenaSektora(), vidiCOP && data.Modules.Sees(models.ModuleJournals),
		vidiCOP && ulogaNaslovne(perms, time.Now()) != uGost)
}

// karticaKnjige su kartice iz vodočuvarskog dnevnika: današnji list i
// otvoreni zadaci rukovoditelja
func (h *DashboardHandler) karticaKnjige(r *http.Request, id string) KarticaNaslovne {
	sad := time.Now()
	u, _ := r.Context().Value(contextKeyUser).(*models.User)
	var vs *service.VodocuvarService
	if h.vodocuvar != nil {
		vs = h.vodocuvar()
	}
	if vs == nil || u == nil {
		return nedostupna(id, "Dnevnik trenutačno nije dostupan.")
	}
	if id == kZadaci {
		return karticaZadatakaOsobe(r.Context(), vs, u, sad)
	}
	l, err := vs.DanasnjiList(r.Context(), u)
	if err != nil {
		return nedostupna(id, "Dnevnik trenutačno nije dostupan.")
	}
	return karticaDnevnogLista(l, sad)
}

// imenaSektora su imena sektora iz registra po oznaci
func (h *DashboardHandler) imenaSektora() map[string]string {
	out := map[string]string{}
	sektori, _ := h.userService.ListSectors() // bez registra kartica piše samo „Sektor B”
	for _, s := range sektori {
		out[s.ID] = s.Name
	}
	return out
}

// glaveKartica su naslov i poveznica spore kartice, prije nego se tijelo učita
var glaveKartica = map[string]KarticaNaslovne{
	kZaRijesiti:  {Naslov: "Čeka tebe"},
	kVodostaji:   {Naslov: "Vodostaji", Poveznica: "Prognoze", URL: "/prognoze"},
	kVrijeme:     {Naslov: "Vrijeme", Poveznica: "Prognoze", URL: "/prognoze/vrijeme"},
	kJaceOborine: {Naslov: "Jača kiša", Poveznica: "Slivovi", URL: "/slivovi#kisa"},
	kSustav:      {Naslov: "Sustav", Poveznica: "Administracija", URL: "/administracija"},
	kMojeLetve:   {Naslov: "Moje letve", Poveznica: "Sve letve područja", URL: "/readings"},
	kDnevniList:  {Naslov: "Dnevni list"},
	kZadaci:      {Naslov: "Zadaci rukovoditelja"},
	// rukovoditelj branjenog područja
	kPodrucje:       {Naslov: "Branjeno područje", Poveznica: "Akti", URL: "/akti"},
	kZadaciPodrucja: {Naslov: "Zadaci vodočuvarima"},
	kCrpneStanice:   {Naslov: "Crpne stanice"},
	kUstave:         {Naslov: "Ustave"},
	// rukovoditelj dionice
	kMojeDionice:    {Naslov: "Moje dionice"},
	kObjektiDionica: {Naslov: "Objekti na dionicama"},
	// skladištar
	kSkladiste:      {Naslov: "Skladište"},
	kSredstvaTeren:  {Naslov: "Na terenu", Poveznica: "Sve na terenu", URL: "/sredstva/na-terenu"},
	kPrometSredstva: {Naslov: "Zadnji promet", Poveznica: "Sav promet", URL: "/sredstva/promet"},
	// ovlaštenik i voditelj usluga
	kUgovor:        {Naslov: "Ugovor"},
	kNalozi:        {Naslov: "Nalozi"},
	kDnevnikRadova: {Naslov: "Dnevnik radova"},
	kNaloziOvl:     {Naslov: "Nalozi"},
	kLjudiNaTerenu: {Naslov: "Na terenu danas"},
	// rukovoditelj dionice, uprava područja i sektora
	kNaloziDao: {Naslov: "Nalozi koje sam dao"},
	// strojar, rukovatelj, voditelj posade
	kMojiObjekti:   {Naslov: "Moji objekti", Poveznica: "Očitanja", URL: "/readings"},
	kNaloziObjektu: {Naslov: "Nalozi"},
}

// lijenaKartica je glava spore kartice s adresom tijela
func lijenaKartica(id string) KarticaNaslovne {
	k := glaveKartica[osnovaKartice(id)]
	k.ID, k.Lijeno = id, "/naslovna/kartica/"+id
	return k
}

// ShowKartica šalje jednu sporu karticu Naslovne, cijelu, kad je stranica
// već na zaslonu. Kartica koju uloga nema na Naslovnoj ne postoji (404).
func (h *DashboardHandler) ShowKartica(w http.ResponseWriter, r *http.Request) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	id := r.PathValue("id")
	if !slices.Contains(karticeUloge(perms), id) || glaveKartica[osnovaKartice(id)].Naslov == "" {
		http.NotFound(w, r)
		return
	}
	vis, _ := r.Context().Value(contextKeyModules).(models.Visibility)
	k := poveznicaKojuVidi(h.sporaKartica(r, perms, id), vis)
	var b bytes.Buffer
	if err := h.tmpl.ExecuteTemplate(&b, "karticaNaslovne", k); err != nil {
		log.Printf("kartica naslovne %s: %v", id, err)
		http.Error(w, "Kartica se nije dala složiti.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = b.WriteTo(w) // greška znači samo da je preglednik otišao
}

// sporaKartica računa tijelo spore kartice; kartica druge i daljnje
// dužnosti nosi svoju oznaku (dodajKarticeDuznosti)
func (h *DashboardHandler) sporaKartica(r *http.Request, perms *models.UserPermissions, id string) KarticaNaslovne {
	k := h.tijeloSporeKartice(r, perms, id)
	k.ID = id
	return k
}

// tijeloSporeKartice bira po vrsti kartice tko slaže njezino tijelo
func (h *DashboardHandler) tijeloSporeKartice(r *http.Request, perms *models.UserPermissions, id string) KarticaNaslovne {
	sad := time.Now()
	if ulogaKartice(perms, osnovaKartice(id), sad) == uDionica && !slices.Contains(zajednickeKartice, id) {
		return h.karticaRukovoditeljaDionice(r, perms, id, sad)
	}
	if f, ima := sporeKartice[osnovaKartice(id)]; ima {
		return f(h, r, perms, id, sad)
	}
	return h.sustav(r.Context(), sad)
}

// zajednickeKartice rukovoditelj dionice ima kao i ostale uloge; ostale
// njegove kartice slaže karticaRukovoditeljaDionice
var zajednickeKartice = []string{kVrijeme, kJaceOborine, kSnijeg, kLed, kZaRijesiti, kNaloziDao}

// sporeKartice: kako se računa tijelo koje spore kartice; ostalo je Sustav
var sporeKartice = map[string]func(h *DashboardHandler, r *http.Request, perms *models.UserPermissions, id string, sad time.Time) KarticaNaslovne{
	kZaRijesiti: func(h *DashboardHandler, r *http.Request, perms *models.UserPermissions, _ string, sad time.Time) KarticaNaslovne {
		return h.zaRijesiti(r, perms, sad)
	},
	kVodostaji: func(h *DashboardHandler, r *http.Request, perms *models.UserPermissions, _ string, sad time.Time) KarticaNaslovne {
		return h.vodostaji(r.Context(), perms, sad)
	},
	kVrijeme: func(h *DashboardHandler, r *http.Request, _ *models.UserPermissions, _ string, _ time.Time) KarticaNaslovne {
		return h.vrijeme(r)
	},
	kJaceOborine: func(h *DashboardHandler, r *http.Request, _ *models.UserPermissions, _ string, _ time.Time) KarticaNaslovne {
		return h.jaceOborine(r.Context())
	},
	kMojeLetve: func(h *DashboardHandler, r *http.Request, perms *models.UserPermissions, _ string, sad time.Time) KarticaNaslovne {
		return h.mojeLetve(r.Context(), perms, sad)
	},
	kPodrucje:       (*DashboardHandler).karticaRukovoditeljaBP,
	kZadaciPodrucja: (*DashboardHandler).karticaRukovoditeljaBP,
	kCrpneStanice:   (*DashboardHandler).karticaRukovoditeljaBP,
	kUstave:         (*DashboardHandler).karticaRukovoditeljaBP,
	kSkladiste:      (*DashboardHandler).karticaSkladistara,
	kSredstvaTeren:  (*DashboardHandler).karticaSkladistara,
	kPrometSredstva: (*DashboardHandler).karticaSkladistara,
	kUgovor:         (*DashboardHandler).karticaUsluga,
	kNalozi:         (*DashboardHandler).karticaUsluga,
	kDnevnikRadova:  (*DashboardHandler).karticaUsluga,
	kNaloziOvl:      (*DashboardHandler).karticaUsluga,
	kLjudiNaTerenu:  (*DashboardHandler).karticaUsluga,
	kNaloziDao:      (*DashboardHandler).karticaNalogaDavatelja,
	kMojiObjekti:    (*DashboardHandler).karticaNaObjektu,
	kNaloziObjektu:  (*DashboardHandler).karticaNaObjektu,
}
