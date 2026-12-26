package web

// Vrata pomoćnika na /mcp (plan „Pomoćnik i MCP”, PR 2). Program s modelom
// ulazi osobnim ključem iz Profila (Authorization: Bearer …), samo s ovog
// računala, iz lokalne mreže ili preko Tailscalea, nikad kroz tunel ni s
// javne adrese. Ključ daje korisnika, a ovlasti su njegove trenutne, kao
// kod prijave na webu: isključen račun, račun s privremenom lozinkom, račun
// koji zaključava stara početna lozinka i račun bez važeće dužnosti (osim
// globalnog administratora) ne prolaze.
// Broj upita ograničen je po korisniku (svi njegovi ključevi zajedno) i
// ukupno. Odbijeni ključevi broje se po adresi: nakon granice ta adresa
// minutu dobiva 429.

import (
	"context"
	"errors"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/pomocnik"
)

// Pomocnik je ono što web treba od pomoćnika: MCP poslužitelj i osobni
// ključevi
type Pomocnik struct {
	MCP      http.Handler
	Kljucevi *pomocnik.Kljucevi
}

// Granice upita na /mcp u minuti: po korisniku, za sve zajedno i odbijenih
// ključeva s jedne adrese
const (
	upitaPoKorisniku       = 60
	upitaUkupno            = 300
	prozorUpita            = time.Minute
	krivihKljucevaPoAdresi = 10
)

// porukaSamoLokalno je odgovor na zahtjev izvana
const porukaSamoLokalno = "Pomoćnik radi samo s ovog računala i iz lokalne mreže."

// SetPomocnik spaja vrata /mcp i ključeve u Profilu s pomoćnikom čvora
func (s *Server) SetPomocnik(p Pomocnik) {
	s.pomocnik = p
}

// rutePomocnika su vrata /mcp (GET i DELETE odbija sam MCP, bez stanja) i
// ključevi na profilu
func (s *Server) rutePomocnika(usersH *UsersHandler) {
	s.ogranicenjeMCP = novoOgranicenjeUpita(upitaPoKorisniku, upitaUkupno, prozorUpita)
	s.odbijeniMCP = novoOgranicenjeUpita(krivihKljucevaPoAdresi, math.MaxInt, prozorUpita)
	s.mux.Handle("/mcp", samoLokalno(http.HandlerFunc(s.posluziMCP)))
	usersH.SetKljuceviPomocnika(func() *pomocnik.Kljucevi { return s.pomocnik.Kljucevi })
	s.mux.Handle("POST "+putKljucaPomocnika, s.authMiddleware(http.HandlerFunc(usersH.HandleNoviKljucPomocnika)))
	s.mux.Handle("POST "+putKljucaPomocnika+"/{id}/opozovi", s.authMiddleware(http.HandlerFunc(usersH.HandleOpozoviKljucPomocnika)))
	s.mux.Handle("POST "+putKljucaPomocnika+"/{id}/upis", s.authMiddleware(http.HandlerFunc(usersH.HandleUpisKljucaPomocnika)))
}

// samoLokalno odbija zahtjev izvana (kroz posrednika, s javne adrese, na
// tuđe ime, na Tailscale uz isključen [web] tailscale_lokalno) s 403
func samoLokalno(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if klijentIz(r).Izvana() {
			http.Error(w, porukaSamoLokalno, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// posluziMCP provjerava ključ i broj upita pa predaje zahtjev MCP-u
func (s *Server) posluziMCP(w http.ResponseWriter, r *http.Request) {
	p := s.pomocnik
	if p.MCP == nil || p.Kljucevi == nil {
		http.Error(w, "Pomoćnik nije pokrenut na ovom računalu.", http.StatusServiceUnavailable)
		return
	}
	k, kljuc, ok := s.korisnikKljuca(r, p.Kljucevi)
	if !ok {
		s.odbijKljuc(w, klijentIz(r).Adresa.String())
		return
	}
	if cekaj, ok := s.ogranicenjeMCP.dopusti(kljuc.KorisnikID); !ok {
		previseUpita(w, cekaj, "Previše upita. Pričekaj malo pa pokušaj ponovno.")
		return
	}
	if err := p.Kljucevi.Upotrijebljen(r.Context(), kljuc.ID); err != nil {
		log.Printf("pomoćnik: zadnja upotreba ključa nije upisana: %v", err)
	}
	p.MCP.ServeHTTP(w, r.WithContext(kontekstMCP(r.Context(), k)))
}

const porukaOdbijenogKljuca = "Ključ ne vrijedi, istekao je ili je opozvan. Novi ključ izradi na stranici Profil pod Ključevi za pomoćnika."

// odbijKljuc odgovara na ključ koji ne vrijedi: 401, a 429 kad je s iste
// adrese u minuti već previše takvih. Ključ se provjerava prije adrese, pa
// ispravan ključ nikad ne dobije 429 zbog adrese: svi klijenti na istom
// računalu dijele 127.0.0.1, a klijent koji se s isteklim ključem sam
// ponovno spaja inače bi zaključao sve ostale.
func (s *Server) odbijKljuc(w http.ResponseWriter, adresa string) {
	n, cekaj := s.odbijeniMCP.zabiljezi(adresa)
	if n == 1 || n == krivihKljucevaPoAdresi {
		log.Printf("pomoćnik: odbijen ključ na /mcp s adrese %s (%d. u minuti)", adresa, n)
	}
	if n > krivihKljucevaPoAdresi {
		previseUpita(w, cekaj, "Previše odbijenih ključeva s ove adrese. Pričekaj minutu pa pokušaj ponovno.")
		return
	}
	w.Header().Set("WWW-Authenticate", `Bearer realm="goCOP"`)
	http.Error(w, porukaOdbijenogKljuca, http.StatusUnauthorized)
}

// previseUpita je odgovor 429 s Retry-After
func previseUpita(w http.ResponseWriter, cekaj time.Duration, poruka string) {
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(cekaj.Seconds()))))
	http.Error(w, poruka, http.StatusTooManyRequests)
}

// korisnikKljuca je korisnik ključa iz zaglavlja Authorization s trenutnim
// ovlastima; ok je false za nepoznat, opozvan ili neispravan ključ i za
// korisnika koji sada ne smije u program
func (s *Server) korisnikKljuca(r *http.Request, kljucevi *pomocnik.Kljucevi) (pomocnik.Korisnik, pomocnik.KljucPomocnika, bool) {
	kljuc, err := kljucevi.Provjeri(r.Context(), kljucIzZaglavlja(r))
	if err != nil {
		zapisiOdbijenKljuc(err)
		return pomocnik.Korisnik{}, kljuc, false
	}
	id, err := uuid.Parse(kljuc.KorisnikID)
	if err != nil {
		return pomocnik.Korisnik{}, kljuc, false
	}
	perms, err := s.authService.PermissionsFor(id)
	if err != nil || !smijeKljucem(perms, time.Now()) || s.authService.ZakljucanaLozinka(&perms.User) {
		return pomocnik.Korisnik{}, kljuc, false
	}
	return pomocnik.Korisnik{User: &perms.User, Perms: perms, Upis: kljuc.Upis, KljucID: kljuc.ID}, kljuc, true
}

// zapisiOdbijenKljuc: nepoznat ključ je običan odgovor 401, a greška baze
// ide u dnevnik
func zapisiOdbijenKljuc(err error) {
	if !errors.Is(err, pomocnik.ErrNemaKljuca) {
		log.Printf("pomoćnik: ključ se ne može provjeriti: %v", err)
	}
}

// kljucIzZaglavlja je ključ iz „Authorization: Bearer <ključ>”
func kljucIzZaglavlja(r *http.Request) string {
	vrsta, kljuc, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(vrsta, "Bearer") {
		return ""
	}
	return strings.TrimSpace(kljuc)
}

// smijeKljucem: račun je uključen, lozinka mu je osobna, a ima važeću
// dužnost ili je globalni administrator, kao što web pušta prijavljenog
func smijeKljucem(perms *models.UserPermissions, sad time.Time) bool {
	u := perms.User
	if !u.IsActive || u.MustChangePassword {
		return false
	}
	return perms.IsGlobalAdmin || len(models.VazecaZaduzenja(u.Duties, sad)) > 0
}

// ogranicenjeUpita broji upite u prozoru po ključu (korisniku ili adresi) i
// za sve zajedno
type ogranicenjeUpita struct {
	mu       sync.Mutex
	poKljucu int
	ukupno   int
	prozor   time.Duration
	sat      func() time.Time

	pocetak time.Time
	brojevi map[string]int
	sviUpit int
}

func novoOgranicenjeUpita(poKljucu, ukupno int, prozor time.Duration) *ogranicenjeUpita {
	return &ogranicenjeUpita{poKljucu: poKljucu, ukupno: ukupno, prozor: prozor, sat: time.Now, brojevi: map[string]int{}}
}

// dopusti broji upit ključa; kad je granica dosegnuta, vraća koliko još
// treba čekati
func (o *ogranicenjeUpita) dopusti(kljuc string) (time.Duration, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	sad := o.novProzor()
	if o.sviUpit >= o.ukupno || o.brojevi[kljuc] >= o.poKljucu {
		return o.pocetak.Add(o.prozor).Sub(sad), false
	}
	o.sviUpit++
	o.brojevi[kljuc]++
	return 0, true
}

// zabiljezi broji ključ bez provjere granice i vraća koliko ga je u prozoru
// i koliko prozor još traje
func (o *ogranicenjeUpita) zabiljezi(kljuc string) (int, time.Duration) {
	o.mu.Lock()
	defer o.mu.Unlock()
	sad := o.novProzor()
	o.brojevi[kljuc]++
	return o.brojevi[kljuc], o.pocetak.Add(o.prozor).Sub(sad)
}

// novProzor počinje novi prozor kad je stari istekao i vraća sadašnji
// trenutak; zove se pod bravom
func (o *ogranicenjeUpita) novProzor() time.Time {
	sad := o.sat()
	if sad.Sub(o.pocetak) >= o.prozor {
		o.pocetak, o.brojevi, o.sviUpit = sad, map[string]int{}, 0
	}
	return sad
}

// kontekstMCP nosi korisnika ključa i mjesto za opis oznaka kvara letava
// (uzStanjeSita), koji se tada čita jednom po letvi za cijeli upit.
func kontekstMCP(ctx context.Context, k pomocnik.Korisnik) context.Context {
	return uzStanjeSita(pomocnik.SKorisnikom(ctx, k))
}
