package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/config"
	"gocop/internal/peers"
)

// Cijela uputa kad postojećoj bazi nedostaje ključ čvora, kako je vide
// dnevnik i ploča pod Postavom. Tekst piše goCOP, a ne peers (N05-PR09), i
// mora ostati doslovno isti: s postavkama (gocop.toml je pročitan) i bez
// njih. Mapa baze u tekstu je zamijenjena s <mapa>.
func TestUputaKljucaCijeliTekst(t *testing.T) {
	put := bazaZaOporavak(t)
	dir := filepath.Dir(put)
	cfg := config.Default()
	cfg.DB = put
	cfg.Node.ID = "pperic-thinkpad"
	postavke := filepath.Join(dir, config.FileName)

	for _, s := range []struct {
		ime, cfgFrom, tekst string
	}{
		{"s postavkama", postavke, uputaSPostavkama},
		{"bez postavki", "", uputaBezPostavki},
	} {
		err := provjeriPokretanje(cfg, s.cfgFrom, false)
		var nema *peers.KljucNedostaje
		if !errors.As(err, &nema) {
			t.Fatalf("%s: očekivano odbijanje zbog ključa, dobiveno %v", s.ime, err)
		}
		tekst := filepath.ToSlash(strings.ReplaceAll(err.Error(), dir, "<mapa>"))
		if tekst != s.tekst {
			t.Errorf("%s: tekst se promijenio\n--- dobiveno ---\n%s\n--- očekivano ---\n%s", s.ime, tekst, s.tekst)
		}
	}
}

const uputaSPostavkama = `Čvor se ne pokreće: nema ključa čvora <mapa>/node-key, a baza <mapa>/gocop.db već ima podatke.
Ključ čvora (datoteka node-key uz bazu) identitet je ovog računala u mreži. Novi ključ dao bi čvoru novi identitet: upareni čvorovi odbili bi razmjenu s njim („dokazao je drugi ključ od uparenog”), a tajne šifrirane starim ključem (npr. lozinka Exchangea, pristupni računi izvora) više se ne bi dale pročitati.
Što učiniti:
  1. Vratite izvornu datoteku node-key u <mapa>, iz sigurnosne kopije ili s mjesta na koje je premještena (u Dockeru i na NAS-u provjerite montaže i nije li je NAS premjestio na drugi disk), pa ponovno pokrenite čvor.
  2. Samo ako izvornog ključa više nema, a novi identitet je namjeran: zaustavite čvor i pokrenite ga jednom sa zastavicom -novi-kljuc-cvora uz ovu bazu (-db <mapa>/gocop.db), kao korisnik pod kojim inače radi, pa zastavicu uklonite (za Postavu, uslugu sustava, Docker i NAS vidi docs/INSTALACIJA.md, poglavlje 3). Zatim ga na čvoru koji ga je primio u mrežu zaboravite, opozovite mu članstvo i ponovno ga primite.`

const uputaBezPostavki = `Čvor se ne pokreće: nema ključa čvora <mapa>/node-key, a baza <mapa>/gocop.db već ima podatke.
Uz bazu nema ni postavki <mapa>/gocop.toml, a u njima je i ime čvora u mreži; vjerojatno su premještene zajedno s ključem.
Ključ čvora (datoteka node-key uz bazu) identitet je ovog računala u mreži. Novi ključ dao bi čvoru novi identitet: upareni čvorovi odbili bi razmjenu s njim („dokazao je drugi ključ od uparenog”), a tajne šifrirane starim ključem (npr. lozinka Exchangea, pristupni računi izvora) više se ne bi dale pročitati.
Što učiniti:
  1. Vratite izvorne datoteke node-key i gocop.toml u <mapa>, iz sigurnosne kopije ili s mjesta na koje je premještena (u Dockeru i na NAS-u provjerite montaže i nije li je NAS premjestio na drugi disk), pa ponovno pokrenite čvor.
  2. Samo ako izvornog ključa više nema, a novi identitet je namjeran: zaustavite čvor i pokrenite ga jednom sa zastavicom -novi-kljuc-cvora uz ovu bazu (-db <mapa>/gocop.db), kao korisnik pod kojim inače radi, pa zastavicu uklonite (za Postavu, uslugu sustava, Docker i NAS vidi docs/INSTALACIJA.md, poglavlje 3). Ako ni postavki više nema, prije toga ih napišite uz bazu s dosadašnjim imenom čvora (redak id = "…" pod [node]); bez njih čvor s novim ključem kreće pod zadanim imenom gocop-cvor. Zatim ga na čvoru koji ga je primio u mrežu zaboravite, opozovite mu članstvo i ponovno ga primite.`
