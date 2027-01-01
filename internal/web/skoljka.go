package web

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Školjka je ono što je isto na svakoj stranici (base.html): izbornik sa
// strane, gornja traka s naslovom, oznakom razmjene, zvonom i osobom, te
// donja traka na mobitelu. Stavke izbornika i njihov redoslijed su iz
// sustava dizajna (Odluke (31. 10. 2026.)).

// naslovi su natpisi stavki izbornika po skupini stranice (navSkupina)
var naslovi = map[string]string{
	"dashboard": "Naslovna", "readings": "Očitanja", "prognoze": "Prognoze", "journals": "Dokumenti",
	"karta": "Karta", "sredstva": "Sredstva", "registri": "Registri", "users": "Djelatnici i dežurstva",
	"admin": "Administracija", "pomoc": "Pomoć", "profile": "Profil", "posta": "Sandučić",
}

// navNaslov je naslov stranice u gornjoj traci: stavka izbornika kojoj
// stranica pripada, kako je vidi korisnik
func navNaslov(activeNav string) string {
	if naslov, ok := naslovi[navSkupina(activeNav)]; ok {
		return naslov
	}
	return "goCOP"
}

// navSkupina je stavka izbornika kojoj stranica pripada: registri (i
// registri objekata, objekti-*) i administracija imaju više stranica, pa ih
// izbornik ističe kao jednu
func navSkupina(activeNav string) string {
	if jeNavObjekta(activeNav) {
		return "registri"
	}
	switch activeNav {
	case "", "dashboard":
		return "dashboard"
	case "registers", "organizacija", "sections", "territories", "stations", "structures",
		"watercourses", "slivovi", "maintenance", "firme":
		return "registri"
	case "admin", "sync", "moduli", "settings":
		return "admin"
	}
	return activeNav
}

// sidroPomoci je odjeljak Pomoći na koji vodi znak „?” stranice: oznaka
// stranice u izborniku, a za registre objekata zajednički odjeljak Objekti.
// Stranica s užim odjeljkom zadaje ga sama (define "sidroPomoci").
func sidroPomoci(activeNav string) string {
	if jeNavObjekta(activeNav) {
		return "structures"
	}
	return activeNav
}

// inicijali su slova za krug osobe u gornjoj traci: prvo slovo prvog i
// zadnjeg imena, najviše dva
func inicijali(ime string) string {
	rijeci := strings.Fields(ime)
	if len(rijeci) == 0 {
		return "?"
	}
	prvo := func(s string) string {
		r, _ := utf8.DecodeRuneInString(s)
		return string(unicode.ToUpper(r))
	}
	if len(rijeci) == 1 {
		return prvo(rijeci[0])
	}
	return prvo(rijeci[0]) + prvo(rijeci[len(rijeci)-1])
}

// stanjeRazmjene je stanje razmjene s upozorenjima WEB synca, isto za
// pločicu na naslovnoj i za oznaku u gornjoj traci
func (s *Server) stanjeRazmjene(ctx context.Context) RazmjenaStanje {
	ctx, otkazi := context.WithTimeout(ctx, rokRacunaZnaka)
	defer otkazi()
	st := s.razmjena(ctx)
	st.Signal = s.redakSignala()
	st.Upozorenja = append(st.Upozorenja, s.upozorenjaPovezivosti()...)
	return st
}

// znakRazmjene pamti oznaku razmjene za gornju traku: traži je svaka
// otvorena stranica, pa se čvorovi ne pitaju iznova za svaku. Dok jedan
// račun traje (radi != nil), ostali zahtjevi dijele isti račun umjesto da
// pokreću nove ili čekaju jedan za drugim.
type znakRazmjene struct {
	mu     sync.Mutex
	stanje string
	do     time.Time
	radi   chan struct{}
}

// trajanjeZnaka je koliko dugo oznaka razmjene vrijedi bez novog računa;
// stranica je traži svake minute
const trajanjeZnaka = 30 * time.Second

// najstarijiZnak je koliko dugo nakon isteka zadnja poznata oznaka još stoji
// kad se novo stanje razmjene ne da pročitati
const najstarijiZnak = 5 * time.Minute

// rokRacunaZnaka je vlastiti rok čekanja za račun stanja razmjene, neovisan
// o tome je li osoba otišla sa stranice
const rokRacunaZnaka = 10 * time.Second

// ShowRazmjenaZnak je stanje razmjene za oznaku u gornjoj traci: samo
// jedna riječ, da svaka stranica ne crta cijelu pločicu. „uskladjeno” je
// zelena točka, „ceka” žuta, „nema” bez točke.
func (s *Server) ShowRazmjenaZnak(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]string{"stanje": s.oznakaRazmjene(r.Context())}) // greška upisa je prekinuta veza; zaglavlja su već poslana, pa se nema kome javiti
}

// oznakaRazmjene je jedna riječ istim računom kao pločica: „nema” kad se
// razmjena ne prati, kad čvor nije u mreži ili je u njoj sam (nema se s kim
// uskladiti), „uskladjeno” kad je sve usklađeno, inače „ceka”; upozorenje
// WEB synca traži pozornost i izvan mreže. Račun teče s vlastitim rokom
// čekanja (rokRacunaZnaka) i ne prekida se odlaskom sa stranice; istodobni
// zahtjevi dijele jedan račun, pa drugi i treći čekaju najdulje preostali
// dio tog roka ili prekid vlastitog zahtjeva. Prekinut ili neuspio račun ne
// pamti se nego se vraća zadnje poznato stanje ili „nema”.
func (s *Server) oznakaRazmjene(ctx context.Context) string {
	if s.razmjena == nil {
		return "nema"
	}
	gotovo, stanje, svjeze := s.pokreniIliCitajZnak()
	if svjeze {
		return stanje
	}
	select {
	case <-gotovo:
		return s.zadnjaOznakaRazmjene()
	case <-ctx.Done():
		return s.zadnjaOznakaRazmjene()
	}
}

// pokreniIliCitajZnak vraća svježu zapamćenu oznaku ili kanal jedinog računa
// koji teče, pokrećući ga ako nijedan nije u tijeku
func (s *Server) pokreniIliCitajZnak() (<-chan struct{}, string, bool) {
	s.znak.mu.Lock()
	defer s.znak.mu.Unlock()
	if time.Now().Before(s.znak.do) {
		return nil, s.znak.stanje, true
	}
	if s.znak.radi == nil {
		gotovo := make(chan struct{})
		s.znak.radi = gotovo
		go s.izracunajZnak(gotovo, rokRacunaZnaka)
	}
	return s.znak.radi, "", false
}

// izracunajZnak računa oznaku razmjene s vlastitim rokom čekanja rok;
// prekinut ili neuspio račun ne upisuje u predmemoriju
func (s *Server) izracunajZnak(gotovo chan struct{}, rok time.Duration) {
	defer func() {
		s.znak.mu.Lock()
		s.znak.radi = nil
		s.znak.mu.Unlock()
		close(gotovo)
	}()
	racunCtx, otkazi := context.WithTimeout(context.Background(), rok)
	defer otkazi()
	st := s.stanjeRazmjene(racunCtx)
	if racunCtx.Err() != nil || st.Neprocitano {
		return
	}
	stanje := oznakaStanjaRazmjene(st)
	s.znak.mu.Lock()
	s.znak.stanje, s.znak.do = stanje, time.Now().Add(trajanjeZnaka)
	s.znak.mu.Unlock()
}

// zadnjaOznakaRazmjene vraća zadnju poznatu oznaku razmjene, a „nema” kad je
// nema ili je prestara: dok se stanje ne da pročitati, zelena točka od jutros
// ne smije stajati cijeli dan
func (s *Server) zadnjaOznakaRazmjene() string {
	s.znak.mu.Lock()
	stanje, do := s.znak.stanje, s.znak.do
	s.znak.mu.Unlock()
	if stanje == "" || time.Since(do) > najstarijiZnak {
		return "nema"
	}
	return stanje
}

// oznakaStanjaRazmjene pretvara pročitano stanje razmjene u jednu riječ za
// oznaku u gornjoj traci
func oznakaStanjaRazmjene(st RazmjenaStanje) string {
	switch {
	case len(st.Upozorenja) > 0:
		return "ceka"
	case !st.UMrezi || len(st.Cvorovi) == 0:
		return "nema"
	case st.Sredeno():
		return "uskladjeno"
	default:
		return "ceka"
	}
}
