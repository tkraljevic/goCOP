// Package vektorskakarta je karta bez interneta: vektorska karta (PMTiles)
// koju računalo dobije .cop paketom (cop_karta.go) ili razmjenom, u
// dijelovima (karta_dijelovi.go), kao dodatni korak razgovora
// (karta_razgovor.go). Razmjenu (peers) koristi samo kroz njezino javno
// sučelje, a peers za kartu ne zna.
//
// goCOP (cmd/gocop/main.go) napravi prijenos s Novi, nad mapom karata uz
// bazu (MapaKarata), uz opis zadane karte i obranu, i prijavi ga razmjeni s
// Prijavi poslije PostaviProtokol, a prije Serve, Announce, RunAutoSync i
// pokretanja weba. Web isti prijenos pita za stanje (Stanje) i za ono što
// pločica razmjene pokazuje o karti ovog računala (Znanje).
package vektorskakarta

// Cekaj pričeka da prijenos pročita stanje karte s diska i završi
// slaganje karte iz dijelova, posao koji ide u pozadini. Prije čekanja
// stanje osvježi, kao Stanje, pa nakon Postavi počne i čitanje novog
// stanja. Samo za testove, koji nakon toga gledaju što je na disku; goCOP
// ga ne zove.
func (p *Prijenos) Cekaj() {
	d := p.d.Load()
	if d == nil {
		return
	}
	for range 2 {
		d.mu.Lock()
		d.osvjezi()
		d.mu.Unlock()
		d.pozadina.Wait()
	}
}

// SmanjiOgrade zamijeni ograde dijelova karte po putu (lokalna mreža,
// internet, tunel) koje prijenos dobije od Novi. Samo za testove razgovora,
// da karta od nekoliko stotina kB ide kroz više razgovora; goCOP ga ne
// zove. Ograde mijenja samo prijenosu iz Novi koji još nije prijavljen:
// nultoj vrijednosti, i uz Postavi, vrati ErrNijeNoviPrijenos, pa je Prijavi
// i dalje odbije, a prijavljenom errVecPrijavljen, jer njegove ograde
// razgovori čitaju bez brave.
func (p *Prijenos) SmanjiOgrade(lan, internet, tunel int64) error {
	p.prijava.mu.Lock()
	defer p.prijava.mu.Unlock()
	switch {
	case p.ograde == (ogradeKarte{}):
		return ErrNijeNoviPrijenos
	case p.prijava.cvor != nil:
		return errVecPrijavljen
	}
	p.ograde = ogradeKarte{lan: lan, internet: internet, tunel: tunel}
	return nil
}
