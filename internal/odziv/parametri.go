// Package odziv računa satnu prognozu niz rijeku iz ploha odziva. Svaka letva
// čita jednu ili dvije uzvodne i pretvara njihovih zadnjih šest dana u svoju
// vrijednost, a razliku od izmjerenog nosi dalje spor pomak i brži ostatak.
//
// Paket je čist račun: parametri i nizovi ulaze, prognoza izlazi. Nema baze,
// sata računala ni mreže. Sve što se uči (popis čvorova, plohe, filtri,
// vrhovi, popuna, raspon) stoji u datoteci parametara, pa je drukčije naučen model
// druga datoteka, a ne izmjena programa. Ta datoteka sadrži razine stvarnih
// letava i ne ide u repozitorij.
package odziv

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Oblik je broj oblika datoteke parametara koji ovaj program zna čitati.
const Oblik = 1

// Mjere nizova.
const (
	MjeraVodostaj = "cm"
	MjeraProtok   = "m3/s"
	MjeraKisa     = "mm" // kiša i otopljeni snijeg zadnjeg završenog dana
)

// Parametri je sadržaj datoteke parametara.
type Parametri struct {
	Oblik    int    `json:"oblik"`
	Inacica  string `json:"inacica"`
	UcenoDo  string `json:"uceno_do"` // zadnji dan podataka u učenju
	DosegSat int    `json:"doseg_h"`

	// Letva se računa dok joj zadnje mjerenje nije starije od roka letve, a
	// zadnji ostatak (mjereno manje ploha) od roka ostatka.
	RokLetve   int `json:"rok_letve_h"`
	RokOstatka int `json:"rok_ostatka_h"`

	Nizovi         []Niz                  `json:"nizovi"`
	Osnovice       map[string][][]float64 `json:"osnovice"`
	Cvorovi        []Cvor                 `json:"cvorovi"`
	Lanac          []Karika               `json:"lanac"`
	Vrhovi         []Vrh                  `json:"vrhovi"`
	RezervniVrhovi []Vrh                  `json:"rezervni_vrhovi,omitempty"`
	Umjeravanje    []Umjeravanje          `json:"umjeravanje_kise,omitempty"`
	Tlo            []Tlo                  `json:"tlo,omitempty"`
	Popuna         *Popuna                `json:"popuna,omitempty"`
	Raspon         *Raspon                `json:"raspon,omitempty"`
}

// Niz je satni niz koji model čita. Rupa do PremostiSat sati između dvaju
// mjerenja popunjava se pravcem. U rupi do DrziSat sati, i kad još traje, stoji
// zadnja vrijednost. Koristi se jedno ili drugo. Uz NulaJeRupa točna nula nije
// mjerenje: elektrana i kad stoji nešto propušta.
type Niz struct {
	Ime         string `json:"ime"`
	Mjera       string `json:"mjera"`
	PremostiSat int    `json:"premosti_h,omitempty"`
	DrziSat     int    `json:"drzi_h,omitempty"`
	NulaJeRupa  bool   `json:"nula_je_rupa,omitempty"`
}

// Cvor pretvara uzvodne vrijednosti u vrijednost svoje letve.
type Cvor struct {
	Ime     string       `json:"ime"`
	Letva   string       `json:"letva"`
	Glavni  Ploha        `json:"glavni"`
	Dodatni *Ploha       `json:"dodatni,omitempty"`
	Uvjetni *UvjetniUlaz `json:"uvjetni,omitempty"`
	Filtar  Filtar       `json:"filtar"`
}

// UvjetniUlaz je ulaz koji na letvu ne djeluje uvijek jednako: rijeka koju
// uspori druga rijeka, ili inundacija koja je ljeti obrasla. Dio vrijednosti
// iznad praga množi se težinom, pa prolazi kroz svoju plohu.
type UvjetniUlaz struct {
	Ploha
	Prag   float64 `json:"prag,omitempty"`
	Tezina Tezina  `json:"tezina"`
}

// Tezina ide od nule do jedan, na jedan od dva načina: po razini niza (na razini
// Jedan i dalje od Nula je jedan, na razini Nula nula, a između pravac) ili po
// danu u godini (NajveciDan je dan od 1. siječnja u kojem je jedan, a pola
// godine od njega je nula).
type Tezina struct {
	Niz        string   `json:"niz,omitempty"`
	Jedan      float64  `json:"jedan,omitempty"`
	Nula       float64  `json:"nula,omitempty"`
	NajveciDan *float64 `json:"najveci_dan,omitempty"`
}

// Ploha je doprinos jednog ulaza: po razini ulaza (između zadanih razina
// pravac, izvan njih produljen rubni) i po kašnjenju u satima. Doprinos na
// zadanoj razini je red Koeficijenata pomnožen osnovicom.
type Ploha struct {
	Niz          string      `json:"niz"`
	Razine       []float64   `json:"razine"`
	Osnovica     string      `json:"osnovica"`
	Koeficijenti [][]float64 `json:"koeficijenti"` // razina × funkcija osnovice
}

// Filtar opisuje kako se prati ostatak čvora: spori pomak je slučajan hod, a
// brži se dio svaki sat množi s Prigusenje.
type Filtar struct {
	SumPomaka   float64 `json:"sum_pomaka"`   // varijanca promjene pomaka u satu
	Prigusenje  float64 `json:"prigusenje"`   // koliko bržeg dijela ostaje poslije sata
	SumBrzog    float64 `json:"sum_brzog"`    // varijanca promjene bržeg dijela u satu
	SumMjerenja float64 `json:"sum_mjerenja"` // varijanca pogreške mjerenja
}

// Karika kaže kojim se čvorom računa letva i koji ga čvorovi redom zamjenjuju
// kad on nema prognozu.
type Karika struct {
	Letva   string   `json:"letva"`
	Cvor    string   `json:"cvor"`
	Rezerve []string `json:"rezerve,omitempty"`
}

// Umjeravanje svodi prognoziranu kišu jednog sliva: Stalno + Nagib × prognoza,
// za svaki dan dosega, najmanje nula.
type Umjeravanje struct {
	Niz    string    `json:"niz"`
	Stalno []float64 `json:"stalno"`
	Nagib  []float64 `json:"nagib"`
}

// Popuna opisuje kako se rupa u nizu letve premošćuje dok letva šuti. Druge
// letve čitaju se od dana DavateljiOd (UTC); starije rupe popunjava samo čvor.
type Popuna struct {
	RokSat      int           `json:"rok_h"`
	DavateljiOd string        `json:"davatelji_od"`
	Letve       []PopunaLetve `json:"letve"`
}

// PopunaLetve su davatelji jedne letve i pogreška kojom čvor sam procjenjuje
// svoju letvu, po trajanju šutnje. Razina je niz vodostaja letve.
type PopunaLetve struct {
	Letva         string     `json:"letva"`
	Razina        string     `json:"razina"`
	Davatelji     []Davatelj `json:"davatelji,omitempty"`
	PogreskaCvora []Pogreska `json:"pogreska_cvora,omitempty"`
}

// Davatelj prenosi promjenu svojeg vodostaja s kašnjenjem: spori dio je
// srednjak zadnja 24 sata, brzi je ostatak, svaki sa svojim omjerom.
type Davatelj struct {
	Niz          string     `json:"niz"`
	KasnjenjeSat int        `json:"kasnjenje_h"`
	Spori        float64    `json:"spori"`
	Brzi         float64    `json:"brzi"`
	Pogreska     []Pogreska `json:"pogreska"`
}

// Pogreska je srednja pogreška popune poslije toliko sati šutnje.
type Pogreska struct {
	Sati  int     `json:"sati"`
	Iznos float64 `json:"iznos"`
}

// Ucitaj čita i provjerava datoteku parametara i priprema model za račun.
func Ucitaj(r io.Reader) (*Model, error) {
	sadrzaj, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("parametri modela se ne mogu pročitati: %w", err)
	}
	if err := bezPraznina(sadrzaj); err != nil {
		return nil, fmt.Errorf("parametri modela: %w", err)
	}
	var p Parametri
	d := json.NewDecoder(bytes.NewReader(sadrzaj))
	d.DisallowUnknownFields()
	if err := d.Decode(&p); err != nil {
		return nil, fmt.Errorf("parametri modela nisu ispravan JSON: %w", err)
	}
	if d.More() {
		return nil, errors.New("parametri modela: poslije kraja zapisa stoji još nešto")
	}
	return pripremi(&p)
}

// bezPraznina javlja mjesto prve vrijednosti null. JSON bi je tiho pročitao
// kao nulu, a u izvozu znači koeficijent koji nije izračunat.
func bezPraznina(sadrzaj []byte) error {
	d := json.NewDecoder(bytes.NewReader(sadrzaj))
	d.UseNumber()
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("neispravan JSON: %w", err)
		}
		if t == nil {
			red := 1 + bytes.Count(sadrzaj[:d.InputOffset()], []byte("\n"))
			return fmt.Errorf("u %d. retku stoji prazna vrijednost (null)", red)
		}
	}
}

// Raspon opisuje granice prognoze: za svaki naučeni doseg donji i gornji
// percentil pogreške. Između dosega vrijedi pravac.
type Raspon struct {
	Percentili []float64 `json:"percentili"`
	DoseziSat  []int     `json:"dosezi_h"`

	// Raspon je provjeren samo dok letva ne šuti dulje od ovoliko sati.
	ProvjerenDoSat int `json:"provjeren_do_h"`

	Letve []RasponLetve `json:"letve"`
}

// RasponLetve ima po jedan red koeficijenata za svaki doseg: stalni član,
// najavljeni rast, najavljeni pad, promjena u zadnja 24 h i visina iznad
// Granice. Pogreska je prosječna pogreška izdanja koja kreću od mjerenja.
type RasponLetve struct {
	Letva    string         `json:"letva"`
	Granica  float64        `json:"granica"`
	Dolje    [][]float64    `json:"dolje"`
	Gore     [][]float64    `json:"gore"`
	Pogreska []float64      `json:"pogreska"`
	Rezerve  []OmjerRezerve `json:"rezerve,omitempty"`
}

// OmjerRezerve kaže koliko puta više od glavnog čvora griješi rezervni, po
// dosezima. Rezervni vrh piše se kao "vrh".
type OmjerRezerve struct {
	Cvor  string    `json:"cvor"`
	Omjer []float64 `json:"omjer"`
}
