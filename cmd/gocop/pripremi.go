package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"gocop/internal/config"
	"gocop/internal/imecvora"
)

// pripremiPostavke je gocop -pripremi (ugovor s Postavom): prije prvog
// pokretanja zapiše gocop.toml uz bazu s imenom čvora iz instalacijskog
// programa. Bazu samo čita, za ime čvora. Ime koje postavke već imaju
// ostaje: pod njim su zapisi čvora, pa se ponovnom instalacijom ne smije
// promijeniti. Uz postojeću bazu bez postavki ne zapisuje ništa.
func pripremiPostavke(cfg config.Config, cfgFrom, imeIzDatoteke string, out io.Writer) int {
	if err := imecvora.Provjeri(cfg.Node.ID); err != nil {
		_, _ = fmt.Fprintf(out, "Ime računala %q: %v\n", cfg.Node.ID, err) // ispis na konzolu; neuspio ispis ne mijenja postavke
		return 2
	}
	put := filepath.Join(filepath.Dir(cfg.DB), config.FileName)
	_, bazaPostoji := os.Stat(cfg.DB)
	switch {
	case cfgFrom == "" && bazaPostoji == nil:
		// Postojeća baza bez postavki: datoteka je premještena ili izgubljena
		// (kućni server, 5. 10. 2026.). Primjer se ne zapisuje, kao ni pri
		// pokretanju: zamijenio bi izvorne postavke, a ime u njemu nadjačalo
		// bi ime koje baza zna. Instalacijska skripta se zato ne prekida.
		_, _ = fmt.Fprintf(out, "Postavke: nema %s, a baza %s već postoji. Primjer se ne zapisuje, da ne zamijeni izvorne postavke; bez njih računalo kreće pod imenom %s. Vrati izvornu datoteku iz sigurnosne kopije ili s diska na koji je premještena.\n", // ispis na konzolu; neuspio ispis ne mijenja postavke
			put, cfg.DB, imeIzBaze(cfg.DB))
		return 0
	case cfgFrom == "":
		primjer := config.Default()
		primjer.Node.ID = cfg.Node.ID
		primjer.Node.Name = cfg.Node.Name
		if _, err := config.WriteExample(put, primjer); err != nil {
			fmt.Fprintf(out, "Postavke se ne mogu zapisati: %v\n", err)
			return 1
		}
	case imeIzDatoteke != "":
		_, _ = fmt.Fprintf(out, "Ime računala ostaje %s (%s)\n", imeIzDatoteke, cfgFrom) // ispis na konzolu; neuspio ispis ne mijenja postavke
		return 0
	default:
		if bazaPostoji == nil {
			// baza postoji, a ime nije upisano: ostaje ono pod kojim baza
			// zna ključ čvora, inače staro zadano (odrediImeCvora)
			_, _ = fmt.Fprintf(out, "Ime računala ostaje %s: baza već postoji\n", imeIzBaze(cfg.DB)) // ispis na konzolu; neuspio ispis ne mijenja postavke
			return 0
		}
		put = cfgFrom
		if err := config.UpisiIme(put, cfg.Node.ID); err != nil {
			_, _ = fmt.Fprintf(out, "Ime računala se ne može upisati: %v\n", err) // ispis na konzolu; neuspio ispis ne mijenja postavke
			return 1
		}
	}
	_, _ = fmt.Fprintf(out, "Ime računala %s upisano u %s\n", cfg.Node.ID, put) // ispis na konzolu; neuspio ispis ne mijenja postavke
	return 0
}
