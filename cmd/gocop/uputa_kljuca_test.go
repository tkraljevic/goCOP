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

const uputaSPostavkama = `Program se ne pokreće: nema ključa računala <mapa>/node-key, a baza <mapa>/gocop.db već ima podatke.
Ključ računala (datoteka node-key uz bazu) identitet je ovog računala u mreži. Novi ključ dao bi mu novi identitet: uparena računala odbila bi razmjenu s njim („dokazalo je drugi ključ od uparenog”), a tajne šifrirane starim ključem (npr. lozinka Exchangea, pristupni računi izvora) više se ne bi dale pročitati.
Što učiniti:
  1. Vrati izvornu datoteku node-key u <mapa>, iz sigurnosne kopije ili s mjesta na koje je premještena (u Dockeru i na NAS-u provjeri montaže i nije li je NAS premjestio na drugi disk), pa ponovno pokreni program.
  2. Samo ako izvornog ključa više nema, a novi identitet je namjeran: zaustavi program i pokreni ga jednom sa zastavicom -novi-kljuc-cvora uz ovu bazu (-db <mapa>/gocop.db), kao korisnik pod kojim inače radi, pa zastavicu ukloni (za Postavu, uslugu sustava, Docker i NAS vidi docs/INSTALACIJA.md, poglavlje 3). Zatim ovo računalo na računalu koje ga je primilo u mrežu zaboravi, opozovi mu članstvo i ponovno ga primi.`

const uputaBezPostavki = `Program se ne pokreće: nema ključa računala <mapa>/node-key, a baza <mapa>/gocop.db već ima podatke.
Uz bazu nema ni postavki <mapa>/gocop.toml, a u njima je i ime računala u mreži; vjerojatno su premještene zajedno s ključem.
Ključ računala (datoteka node-key uz bazu) identitet je ovog računala u mreži. Novi ključ dao bi mu novi identitet: uparena računala odbila bi razmjenu s njim („dokazalo je drugi ključ od uparenog”), a tajne šifrirane starim ključem (npr. lozinka Exchangea, pristupni računi izvora) više se ne bi dale pročitati.
Što učiniti:
  1. Vrati izvorne datoteke node-key i gocop.toml u <mapa>, iz sigurnosne kopije ili s mjesta na koje je premještena (u Dockeru i na NAS-u provjeri montaže i nije li je NAS premjestio na drugi disk), pa ponovno pokreni program.
  2. Samo ako izvornog ključa više nema, a novi identitet je namjeran: zaustavi program i pokreni ga jednom sa zastavicom -novi-kljuc-cvora uz ovu bazu (-db <mapa>/gocop.db), kao korisnik pod kojim inače radi, pa zastavicu ukloni (za Postavu, uslugu sustava, Docker i NAS vidi docs/INSTALACIJA.md, poglavlje 3). Ako ni postavki više nema, prije toga ih napiši uz bazu s dosadašnjim imenom računala (redak id = "…" pod [node]); bez njih program s novim ključem kreće pod zadanim imenom gocop-cvor. Zatim ovo računalo na računalu koje ga je primilo u mrežu zaboravi, opozovi mu članstvo i ponovno ga primi.`
