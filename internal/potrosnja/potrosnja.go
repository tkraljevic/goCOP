// Paket potrosnja označava poslove programa da se u snimci procesora vidi
// koji je posao koliko radio, i bilježi koliko je svaki posao trajao.
//
// Oznake su pprof oznake (runtime/pprof): posao, korak, ruta i ostale koje
// posao sam doda (npr. ime izvora). Gorutina pokrenuta iz označenog posla
// nasljeđuje njegove oznake. Zato posao koji se pokreće iz drugog posla, a
// treba se brojati zasebno, mora sam pozvati Radi.
//
// Oznake nose samo imena poslova i uzorke ruta. Nikad korisnika, vrijednosti
// iz baze ni stvarnu adresu zahtjeva: snimka se može preuzeti i poslati
// drugome.
//
// Trajanja se drže samo u memoriji, do ponovnog pokretanja programa.
package potrosnja

import (
	"cmp"
	"context"
	"runtime/pprof"
	"slices"
	"sync"
	"time"
)

// Ključevi oznaka u snimci.
const (
	KljucPosla  = "posao"
	KljucKoraka = "korak"
	KljucRute   = "ruta"
	KljucIzvora = "izvor"
)

// PosaoWeb je oznaka posla za web zahtjeve.
const PosaoWeb = "web"

// StanjePosla je ono što se zna o jednom poslu od pokretanja programa.
type StanjePosla struct {
	Ime            string
	Pokretanja     int
	ZadnjiPocetak  time.Time
	ZadnjeTrajanje time.Duration // zadnje dovršeno pokretanje
	Prosjek        time.Duration // prosjek dovršenih pokretanja
	RadiSada       int
}

// biljeska je stanje jednog posla dok se skuplja
type biljeska struct {
	pokretanja     int
	zavrsenih      int
	zadnjiPocetak  time.Time
	zadnjeTrajanje time.Duration
	ukupno         time.Duration
	radi           int
}

// evidencija drži trajanja poslova. Sat je polje da ga test zamijeni.
type evidencija struct {
	mu      sync.Mutex
	sad     func() time.Time
	poslovi map[string]*biljeska
}

func novaEvidencija(sad func() time.Time) *evidencija {
	return &evidencija{sad: sad, poslovi: map[string]*biljeska{}}
}

// zadana je evidencija programa
var zadana = novaEvidencija(time.Now)

func (e *evidencija) pocni(ime string) time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	b := e.poslovi[ime]
	if b == nil {
		b = &biljeska{}
		e.poslovi[ime] = b
	}
	sad := e.sad()
	b.pokretanja++
	b.radi++
	b.zadnjiPocetak = sad
	return sad
}

func (e *evidencija) zavrsi(ime string, pocetak time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	b := e.poslovi[ime]
	trajanje := e.sad().Sub(pocetak)
	b.radi--
	b.zavrsenih++
	b.zadnjeTrajanje = trajanje
	b.ukupno += trajanje
}

func (e *evidencija) stanje() []StanjePosla {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]StanjePosla, 0, len(e.poslovi))
	for ime, b := range e.poslovi {
		s := StanjePosla{
			Ime: ime, Pokretanja: b.pokretanja, ZadnjiPocetak: b.zadnjiPocetak,
			ZadnjeTrajanje: b.zadnjeTrajanje, RadiSada: b.radi,
		}
		if b.zavrsenih > 0 {
			s.Prosjek = b.ukupno / time.Duration(b.zavrsenih)
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b StanjePosla) int { return cmp.Compare(a.Ime, b.Ime) })
	return out
}

// Poslovi vraća stanje svih poslova koji su se od pokretanja programa
// barem jednom pokrenuli, poredano po imenu.
func Poslovi() []StanjePosla { return zadana.stanje() }

// Posao vraća stanje jednog posla; ok je false ako se još nije pokrenuo.
func Posao(ime string) (StanjePosla, bool) {
	for _, s := range zadana.stanje() {
		if s.Ime == ime {
			return s, true
		}
	}
	return StanjePosla{}, false
}

// sOznakama je kontekst roditelja (rok, otkazivanje, vrijednosti) s
// vlastitim oznakama umjesto roditeljevih. pprof.WithLabels oznake uvijek
// spaja s onima iz konteksta, a posao pokrenut iz web zahtjeva ne smije
// ponijeti oznaku rute. Kontekst oznaka nastaje iz praznog, pa za svaki
// drugi ključ vraća nil i pitanje ide roditelju.
type sOznakama struct {
	context.Context
	oznake context.Context
}

func (c sOznakama) Value(k any) any {
	if v := c.oznake.Value(k); v != nil {
		return v
	}
	return c.Context.Value(k)
}

// noveOznake vraća kontekst s točno ovim oznakama, bez roditeljevih
func noveOznake(ctx context.Context, kv ...string) context.Context {
	return sOznakama{Context: ctx, oznake: pprof.WithLabels(context.Background(), pprof.Labels(kv...))}
}

// pod pokreće f s oznakama iz ctx na ovoj gorutini i poslije vraća
// oznake iz roditelja (kao pprof.Do). Ako je ime zadano, bilježi trajanje.
func (e *evidencija) pod(roditelj, ctx context.Context, ime string, f func(context.Context)) {
	if ime != "" {
		pocetak := e.pocni(ime)
		defer e.zavrsi(ime, pocetak)
	}
	defer pprof.SetGoroutineLabels(roditelj)
	pprof.SetGoroutineLabels(ctx)
	f(ctx)
}

// Radi pokreće posao pod oznakom posla i bilježi koliko je trajao. Oznake
// roditelja (npr. ruta web zahtjeva iz kojeg je posao pokrenut) se ne
// prenose: posao ima samo svoju oznaku. Kontekst koji f dobije nosi oznaku,
// pa ga treba predati Koraku i Oznaci.
func Radi(ctx context.Context, ime string, f func(context.Context)) {
	zadana.pod(ctx, noveOznake(ctx, KljucPosla, ime), ime, f)
}

// Stalno označava posao koji traje dok radi program (WEB sync, pronalaženje
// na LAN-u, povezivost). Oznake su iste kao uz Radi, ali se trajanje ne
// bilježi: jedno pokretanje koje traje danima ne kaže ništa. Gorutine koje
// posao pokrene nasljeđuju oznaku.
func Stalno(ctx context.Context, ime string, f func(context.Context)) {
	zadana.pod(ctx, noveOznake(ctx, KljucPosla, ime), "", f)
}

// Korak označava dio posla (npr. „izračun prognoze” u satnom krugu). Oznaka
// posla ostaje iz ctx; trajanje koraka se ne bilježi.
func Korak(ctx context.Context, ime string, f func(context.Context)) {
	pprof.Do(ctx, pprof.Labels(KljucKoraka, ime), f)
}

// Oznaci dodaje oznake (parovi ključ, vrijednost) onima iz ctx dok radi f,
// npr. ime izvora uz korak uvoza. Vrijednost ne smije nositi korisnika ni
// podatke iz baze.
func Oznaci(ctx context.Context, f func(context.Context), kv ...string) {
	pprof.Do(ctx, pprof.Labels(kv...), f)
}

// Web označava web zahtjev uzorkom rute (GET /stations/{id}, ne stvarnom
// adresom). mjeri kaže bilježi li se trajanje pod poslom web; tok događaja i
// tunel razmjene traju satima i iskrivili bi prosjek. Zahtjev koji već nosi
// oznaku weba (rukovatelj koji poziva drugi rukovatelj) ostaje kakav jest.
func Web(ctx context.Context, ruta string, mjeri bool, f func(context.Context)) {
	if v, ok := pprof.Label(ctx, KljucPosla); ok && v == PosaoWeb {
		f(ctx)
		return
	}
	ime := ""
	if mjeri {
		ime = PosaoWeb
	}
	zadana.pod(ctx, noveOznake(ctx, KljucPosla, PosaoWeb, KljucRute, ruta), ime, f)
}
