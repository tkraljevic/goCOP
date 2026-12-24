package javnivodostaji

import (
	"context"
	"errors"
	"time"

	"gocop/internal/potrosnja"
)

// SporIzvorNakon je koliko letvi zaredom jednom izvoru smije isteći čekanje
// prije nego što ga krug preskoči do kraja. 23. 11. 2026. vizugy.hu nije
// odgovarao, a krug je na svaku od dvadesetak mađarskih letvi čekao po
// minutu: prognoza je izašla 34 minute nakon početka kruga.
const SporIzvorNakon = 2

// Rokovi jedne letve. Svaki izvor ima svoj: dok je rezerva dijelila rok s
// izvorom letve, vizugy.hu koji šuti potrošio bi ga cijelog, pa je upit
// DanubeHIS-u pao prije nego što je krenuo. Uz SporIzvorNakon krug zbog
// izvora koji šuti čeka najviše dva takva roka.
const (
	rokIzvora  = 60 * time.Second // dva pokušaja po 30 s (vizugyKlijent)
	rokRezerve = 40 * time.Second // dva pokušaja po 20 s (zadaniKlijent), samo za vodostaje
)

// errSporIzvor je stanje letve koju krug preskače jer joj izvor ne odgovara
var errSporIzvor = errors.New("izvor u ovom krugu ne odgovara, letva je preskočena")

// ocitanjaIzvora čita letvu s izvora. Kad čekanje istekne, isti upit ide još
// jednom odmah: spora veza (mobilni internet, prvi krug nakon pokretanja)
// zna isteći i kad izvor radi; 1. 10. 2026. u 00:03 istekli su u istom krugu
// Bruck, Budimpešta, Dalj i crpne stanice, tri izvora odjednom. Izvor kojem
// je u ovom krugu isteklo SporIzvorNakon letvi zaredom više se ne zove do
// sljedećeg kruga; letva tada ide na rezervu, ako je ima.
//
// Rok teče od poziva i pripada samo ovom izvoru. Kad je istekao ili prekinut
// cijeli krug, izvor nije kriv, pa mu se to ne broji. ponovljen javlja da je
// prvom upitu isteklo čekanje, i kad je drugi uspio.
func (u *Uvoznik) ocitanjaIzvora(krug context.Context, rok time.Duration, izvor Izvor, adresa string) (redci []Redak, ponovljen bool, err error) {
	naziv := izvor.Naziv()
	if u.sporIzvor(naziv) {
		return nil, false, errSporIzvor
	}
	ctx, otkazi := context.WithTimeout(krug, rok)
	defer otkazi()
	uzOznakuIzvora(ctx, naziv, func(ctx context.Context) {
		redci, err = izvor.Ocitanja(ctx, adresa)
		if err != nil && isteklo(err) && ctx.Err() == nil {
			ponovljen = true
			redci, err = izvor.Ocitanja(ctx, adresa)
		}
	})
	if krug.Err() == nil {
		u.zabiljeziOdziv(naziv, err)
	}
	return redci, ponovljen, err
}

// uzOznakuIzvora radi posao pod oznakom izvora, pa se u snimci potrošnje vidi
// koji izvor je koliko radio
func uzOznakuIzvora(ctx context.Context, naziv string, posao func(context.Context)) {
	potrosnja.Oznaci(ctx, posao, potrosnja.KljucKoraka, potrosnja.KorakUvozVodostaja, potrosnja.KljucIzvora, naziv)
}

// sporIzvor javlja preskače li ovaj krug izvor
func (u *Uvoznik) sporIzvor(naziv string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.spori[naziv] >= SporIzvorNakon
}

// zabiljeziOdziv broji istekle upite izvora zaredom; odgovor, i greška koja
// nije istek, brojanje vraća na nulu. Kad izvor prijeđe prag, dnevnik to
// kaže jednom.
func (u *Uvoznik) zabiljeziOdziv(naziv string, err error) {
	if u.brojiIstek(naziv, err) == SporIzvorNakon {
		u.Zapisnik("javni vodostaji: %s ne odgovara (%d letve zaredom); ostale njegove letve u ovom krugu se preskaču", naziv, SporIzvorNakon)
	}
}

// brojiIstek vraća koliko je izvoru zaredom isteklo čekanje, s ovim upitom
func (u *Uvoznik) brojiIstek(naziv string, err error) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.spori == nil {
		u.spori = map[string]int{}
	}
	if err == nil || !isteklo(err) {
		u.spori[naziv] = 0
	} else {
		u.spori[naziv]++
	}
	return u.spori[naziv]
}
