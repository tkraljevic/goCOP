package main

import (
	"fmt"
	"path/filepath"

	"gocop/internal/imecvora"
	"gocop/internal/peers"
)

// uputaKljuca je tekst kad postojećoj bazi nedostaje ključ čvora: što
// nedostaje, zašto novi ključ nije svejedno i kako dalje. Kad uz bazu nema
// ni postavki (e.Postavke), kaže i za njih i za ime čvora.
func uputaKljuca(e *peers.KljucNedostaje) string {
	vratite, bezPostavki, ime := "izvornu datoteku "+peers.KeyFileName, "", ""
	if e.Postavke != "" {
		vratite = "izvorne datoteke " + peers.KeyFileName + " i " + filepath.Base(e.Postavke)
		bezPostavki = fmt.Sprintf("\nUz bazu nema ni postavki %s, a u njima je i ime računala u mreži; vjerojatno su premještene zajedno s ključem.", e.Postavke)
		ime = fmt.Sprintf(" Ako ni postavki više nema, prije toga ih napiši uz bazu s dosadašnjim imenom računala (redak id = \"…\" pod [node]); bez njih program s novim ključem kreće pod zadanim imenom %s.", imecvora.Stari)
	}
	return fmt.Sprintf(`Program se ne pokreće: nema ključa računala %s, a baza %s već ima podatke.%s
Ključ računala (datoteka %s uz bazu) identitet je ovog računala u mreži. Novi ključ dao bi mu novi identitet: uparena računala odbila bi razmjenu s njim („dokazalo je drugi ključ od uparenog”), a tajne šifrirane starim ključem (npr. lozinka Exchangea, pristupni računi izvora) više se ne bi dale pročitati.
Što učiniti:
  1. Vrati %s u %s, iz sigurnosne kopije ili s mjesta na koje je premještena (u Dockeru i na NAS-u provjeri montaže i nije li je NAS premjestio na drugi disk), pa ponovno pokreni program.
  2. Samo ako izvornog ključa više nema, a novi identitet je namjeran: zaustavi program i pokreni ga jednom sa zastavicom -%s uz ovu bazu (-db %s), kao korisnik pod kojim inače radi, pa zastavicu ukloni (za Postavu, uslugu sustava, Docker i NAS vidi docs/INSTALACIJA.md, poglavlje 3).%s Zatim ovo računalo na računalu koje ga je primilo u mrežu zaboravi, opozovi mu članstvo i ponovno ga primi.`,
		e.Kljuc, e.Baza, bezPostavki, peers.KeyFileName, vratite, filepath.Dir(e.Kljuc), peers.ZastavicaNovogKljuca, e.Baza, ime)
}
