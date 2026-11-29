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
// stanja. Za testove, koji nakon toga gledaju što je na disku.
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
// internet, tunel) koje prijenos dobije od Novi. Zove se prije Prijavi.
// Za testove razgovora, da karta od nekoliko stotina kB ide kroz više
// razgovora. Prijenos koji nije napravljen s Novi ostaje bez ograda, pa ga
// Prijavi i dalje odbije.
func (p *Prijenos) SmanjiOgrade(lan, internet, tunel int64) {
	if p.d.Load() == nil {
		return
	}
	p.ograde = ogradeKarte{lan: lan, internet: internet, tunel: tunel}
}
