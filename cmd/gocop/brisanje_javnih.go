package main

// Brisanje javnih očitanja starijih od 90 dana iz glavne baze i knjige
// (plan optimizacije diska, korak 4, Odluke (3. 12. 2026.)): jednom dnevno,
// samo ono što arhiva ovog računala drži (repository.ZaboraviJavna), i ne
// dok traje obrana.

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/potrosnja"
	"gocop/internal/repository"
)

// DrziJavnaDana je koliko dana se javna očitanja živih izvora drže u bazi.
const DrziJavnaDana = 90

// Prvo brisanje čeka da program nakon pokretanja odradi svoje, a poslije se
// svaki sat gleda je li novi dan.
var (
	odgodaBrisanjaJavnih = 20 * time.Minute
	razmakBrisanjaJavnih = time.Hour
)

// brisanjeJavnihUkljuceno kaže radi li dnevni posao brisanja. Brisanje je
// nepovratno, pa je čekalo da izdanje koje stara javna očitanja čita iz
// arhive bude na svim računalima mreže (Odluke (3. 12. 2026.)); uključeno je
// od izdanja 0.0.78. Prekidač ostaje da se brisanje može brzo isključiti.
var brisanjeJavnihUkljuceno = true

// brisanjeJavnih je dnevni posao brisanja; testovi zamjenjuju funkcije
type brisanjeJavnih struct {
	zaboravi func(context.Context, time.Time) (repository.IshodZaborava, error)
	obrana   func(context.Context) (string, bool)
	dan      string // dan zadnjeg uspješnog brisanja
	pamti    *pamcenjeDana
	sat      func() time.Time // nil: time.Now; test ga zamijeni
}

// sad je sadašnje vrijeme po satu posla
func (b *brisanjeJavnih) sad() time.Time {
	if b.sat != nil {
		return b.sat()
	}
	return time.Now()
}

// granicaJavnih je ponoć dana prije DrziJavnaDana dana, po zagrebačkom
// vremenu.
func granicaJavnih(sad time.Time) time.Time {
	l := sad.In(models.Zagreb).AddDate(0, 0, -DrziJavnaDana)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, models.Zagreb)
}

// jednomDnevno briše ako danas još nije, ne traje obrana i nije blizu
// noćnog sažimanja; greška se ponovi idući sat
func (b *brisanjeJavnih) jednomDnevno(ctx context.Context, sad time.Time) {
	dan := sad.In(models.Zagreb).Format(time.DateOnly)
	if b.dan == "" {
		b.dan = b.pamti.procitaj(ctx)
	}
	if b.dan == dan || blizuSazimanja(sad) {
		return
	}
	if akti, traje := b.obrana(ctx); traje {
		log.Printf("brisanje starih javnih očitanja: traje obrana (%s), danas se ne briše", akti)
		b.zavrsi(ctx, dan)
		return
	}
	potrosnja.Radi(ctx, potrosnja.BrisanjeJavnih, func(ctx context.Context) {
		iz, err := b.zaboravi(ctx, granicaJavnih(sad))
		// ono što je obrisano ide u dnevnik i kad neke letve nisu prošle
		if iz.Obrisano+iz.Biljeska+iz.Kvar+iz.BezArhive+iz.Ispravak > 0 {
			log.Printf("brisanje starih javnih očitanja do %s: obrisano %d (%s; %d verzija u knjizi); ostalo %d s bilješkom, izmijenjeno rukom ili nije izmjereno, %d u kvaru, %d bez arhive, %d s nepregledanim ispravkom",
				granicaJavnih(sad).Format(time.DateOnly), iz.Obrisano, poPodrijetlu(iz.PoPodrijetlu), iz.Verzija, iz.Biljeska, iz.Kvar, iz.BezArhive, iz.Ispravak)
		}
		if err != nil {
			log.Printf("brisanje starih javnih očitanja, ponovit će se idući sat: %v", err)
			return
		}
		b.zavrsi(ctx, dan)
	})
}

// zavrsi zapamti da je posao za dan gotov, i u bazi
func (b *brisanjeJavnih) zavrsi(ctx context.Context, dan string) {
	b.dan = dan
	b.pamti.zapisi(ctx, dan)
}

// pokreniBrisanjeJavnih vrti brisanje u pozadini: prvi put malo nakon
// pokretanja, pa svaki novi dan. Dok je brisanje isključeno
// (brisanjeJavnihUkljuceno), ne radi ništa.
func pokreniBrisanjeJavnih(ctx context.Context, b *brisanjeJavnih) {
	if !brisanjeJavnihUkljuceno {
		return
	}
	cekaj := time.NewTimer(odgodaBrisanjaJavnih)
	defer cekaj.Stop()
	select {
	case <-ctx.Done():
		return
	case <-cekaj.C:
	}
	t := time.NewTicker(razmakBrisanjaJavnih)
	defer t.Stop()
	for {
		b.jednomDnevno(ctx, b.sad())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// poPodrijetlu je broj obrisanih po podrijetlu, abecedom: „hv 120, vizugy 40”.
func poPodrijetlu(n map[string]int) string {
	podrijetla := make([]string, 0, len(n))
	for p := range n {
		podrijetla = append(podrijetla, p)
	}
	sort.Strings(podrijetla)
	dijelovi := make([]string, len(podrijetla))
	for i, p := range podrijetla {
		dijelovi[i] = fmt.Sprintf("%s %d", p, n[p])
	}
	return strings.Join(dijelovi, ", ")
}
