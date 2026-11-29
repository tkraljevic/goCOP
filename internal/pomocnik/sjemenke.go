package pomocnik

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

// Ugrađene sjemenke su upute modelu kako čitati goCOP i raditi s njim, svaka
// za jedan posao: kad se koristi, kojim alatima i kojim redom, kako
// protumačiti odgovor i što je zamka. Nisu znanje ni podaci (podaci se
// uvijek čitaju alatima). Tekst ide s programom, pa ne zastari kao datoteka
// na disku. Repozitorij je javan: bez vodostaja, stvarnih imena i privatnih
// staza.
//
//go:embed sjemenke/*.md
var ugradjene embed.FS

// Sjemenka je jedna uputa: ime (kao ime datoteke), naslov, alati koje
// koristi, kad se koristi i tekst upute
type Sjemenka struct {
	Ime    string
	Naslov string
	Alati  []string
	Kada   string
	Tekst  string
}

// reImeSjemenke: ime je kratko, malim slovima i crticama, kao ime datoteke
var reImeSjemenke = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// UgradjeneSjemenke čita sjemenke koje program nosi, poredane po imenu
func UgradjeneSjemenke() ([]Sjemenka, error) {
	return sjemenkeIz(ugradjene)
}

// sjemenkeIz čita sve sjemenke iz mape sjemenke u fsys
func sjemenkeIz(fsys fs.FS) ([]Sjemenka, error) {
	datoteke, err := fs.ReadDir(fsys, "sjemenke")
	if err != nil {
		return nil, err
	}
	var out []Sjemenka
	for _, d := range datoteke {
		s, err := procitajUgradjenu(fsys, d.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// procitajUgradjenu čita jednu sjemenku; ime u zaglavlju mora biti ime
// datoteke
func procitajUgradjenu(fsys fs.FS, datoteka string) (Sjemenka, error) {
	b, err := fs.ReadFile(fsys, path.Join("sjemenke", datoteka))
	if err != nil {
		return Sjemenka{}, err
	}
	s, err := ProcitajSjemenku(string(b))
	if err != nil {
		return Sjemenka{}, fmt.Errorf("sjemenka %s: %w", datoteka, err)
	}
	if s.Ime+".md" != datoteka {
		return Sjemenka{}, fmt.Errorf("sjemenka %s: ime u zaglavlju je %q", datoteka, s.Ime)
	}
	return s, nil
}

// ProcitajSjemenku čita sjemenku iz Markdowna sa zaglavljem:
//
//	---
//	ime: kako-raditi-s-gocopom
//	naslov: Kako raditi s goCOP-om
//	alati: whoami, search_knowledge
//	kada: na početku razgovora
//	---
//	tekst upute
func ProcitajSjemenku(md string) (Sjemenka, error) {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	zaglavlje, tekst, ok := strings.Cut(strings.TrimPrefix(md, "---\n"), "\n---\n")
	if !ok || !strings.HasPrefix(md, "---\n") {
		return Sjemenka{}, fmt.Errorf("nema zaglavlja među crtama ---")
	}
	s := Sjemenka{Tekst: strings.TrimSpace(tekst)}
	var alati string
	polja := map[string]*string{"ime": &s.Ime, "naslov": &s.Naslov, "kada": &s.Kada, "alati": &alati}
	for _, redak := range strings.Split(zaglavlje, "\n") {
		if err := upisiRedak(polja, redak); err != nil {
			return Sjemenka{}, err
		}
	}
	s.Alati = popisAlata(alati)
	return s, s.Provjeri()
}

// upisiRedak upisuje jedan redak zaglavlja „ključ: vrijednost”; prazan
// redak se preskače
func upisiRedak(polja map[string]*string, redak string) error {
	if strings.TrimSpace(redak) == "" {
		return nil
	}
	kljuc, vrijednost, _ := strings.Cut(redak, ":") // bez dvotočke ključ je cijeli redak i nije poznat
	polje, ok := polja[strings.TrimSpace(kljuc)]
	if !ok {
		return fmt.Errorf("nepoznat redak zaglavlja %q", redak)
	}
	*polje = strings.TrimSpace(vrijednost)
	return nil
}

// popisAlata dijeli „whoami, search_knowledge” na imena
func popisAlata(s string) []string {
	var out []string
	for _, a := range strings.Split(s, ",") {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}

// Provjeri traži ime, naslov, kad se koristi i tekst
func (s Sjemenka) Provjeri() error {
	if !reImeSjemenke.MatchString(s.Ime) {
		return fmt.Errorf("ime sjemenke %q nije malim slovima i crticama", s.Ime)
	}
	if s.Naslov == "" || s.Kada == "" || s.Tekst == "" {
		return fmt.Errorf("sjemenka %s nema naslov, kad se koristi ili tekst", s.Ime)
	}
	return nil
}
