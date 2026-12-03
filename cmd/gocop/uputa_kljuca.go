package main

import (
	"errors"
	"fmt"
	"path/filepath"

	"gocop/internal/imecvora"
	"gocop/internal/peers"
)

// porukaPokretanja daje tekst za korisnika kad provjera pokretanja ne pusti
// čvor. peers vraća grešku s podacima i kratkim tekstom, a uputu (Exchange,
// Docker, NAS, docs/INSTALACIJA.md, zadano ime čvora) piše goCOP, na ovom
// jednom mjestu, za pokretanje s gocop.toml i bez njega. Prevedena greška
// omata izvornu, pa errors.As i dalje nalazi *peers.KljucNedostaje. Ostale
// greške prolaze kakve jesu.
func porukaPokretanja(err error) error {
	var nema *peers.KljucNedostaje
	if errors.As(err, &nema) {
		return &odbijenoPokretanje{tekst: uputaKljuca(nema), uzrok: err}
	}
	return err
}

// odbijenoPokretanje je greška provjere pokretanja s tekstom za korisnika
type odbijenoPokretanje struct {
	tekst string
	uzrok error
}

func (e *odbijenoPokretanje) Error() string { return e.tekst }
func (e *odbijenoPokretanje) Unwrap() error { return e.uzrok }

// uputaKljuca je tekst kad postojećoj bazi nedostaje ključ čvora: što
// nedostaje, zašto novi ključ nije svejedno i kako dalje. Kad uz bazu nema
// ni postavki (e.Postavke), kaže i za njih i za ime čvora.
func uputaKljuca(e *peers.KljucNedostaje) string {
	vratite, bezPostavki, ime := "izvornu datoteku "+peers.KeyFileName, "", ""
	if e.Postavke != "" {
		vratite = "izvorne datoteke " + peers.KeyFileName + " i " + filepath.Base(e.Postavke)
		bezPostavki = fmt.Sprintf("\nUz bazu nema ni postavki %s, a u njima je i ime čvora u mreži; vjerojatno su premještene zajedno s ključem.", e.Postavke)
		ime = fmt.Sprintf(" Ako ni postavki više nema, prije toga ih napišite uz bazu s dosadašnjim imenom čvora (redak id = \"…\" pod [node]); bez njih čvor s novim ključem kreće pod zadanim imenom %s.", imecvora.Stari)
	}
	return fmt.Sprintf(`Čvor se ne pokreće: nema ključa čvora %s, a baza %s već ima podatke.%s
Ključ čvora (datoteka %s uz bazu) identitet je ovog računala u mreži. Novi ključ dao bi čvoru novi identitet: upareni čvorovi odbili bi razmjenu s njim („dokazao je drugi ključ od uparenog”), a tajne šifrirane starim ključem (npr. lozinka Exchangea, pristupni računi izvora) više se ne bi dale pročitati.
Što učiniti:
  1. Vratite %s u %s, iz sigurnosne kopije ili s mjesta na koje je premještena (u Dockeru i na NAS-u provjerite montaže i nije li je NAS premjestio na drugi disk), pa ponovno pokrenite čvor.
  2. Samo ako izvornog ključa više nema, a novi identitet je namjeran: zaustavite čvor i pokrenite ga jednom sa zastavicom -%s uz ovu bazu (-db %s), kao korisnik pod kojim inače radi, pa zastavicu uklonite (za Postavu, uslugu sustava, Docker i NAS vidi docs/INSTALACIJA.md, poglavlje 3).%s Zatim ga na čvoru koji ga je primio u mrežu zaboravite, opozovite mu članstvo i ponovno ga primite.`,
		e.Kljuc, e.Baza, bezPostavki, peers.KeyFileName, vratite, filepath.Dir(e.Kljuc), peers.ZastavicaNovogKljuca, e.Baza, ime)
}
