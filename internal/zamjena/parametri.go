// Package zamjena popunjava satne nizove letava koje šute iz drugih letava:
// nasuprotne, uzvodne i nizvodne. Radi prije modela prognoze i o njemu ne zna
// ništa. U nizove ulaze samo mjerenja, a izlazi niz u kojem uz svaki sat piše je
// li izmjeren ili čime je zamijenjen i koliko se zamjeni može vjerovati.
//
// Paket je čist račun, bez baze, sata računala i mreže. Koje se letve
// zamjenjuju, kojima, kojim redom i s kolikom pogreškom stoji u datoteci
// parametara. Ona sadrži razine stvarnih letava i ne ide u repozitorij.
package zamjena

import (
	"fmt"
	"io"

	"gocop/internal/strogijson"
)

// Oblik je broj oblika datoteke parametara koji ovaj program zna čitati.
const Oblik = 1

// Parametri je sadržaj datoteke parametara.
type Parametri struct {
	Oblik   int    `json:"oblik"`
	Inacica string `json:"inacica"`
	UcenoDo string `json:"uceno_do"` // zadnji dan podataka u učenju
	PuniOd  string `json:"puni_od"`  // sati prije tog dana (UTC) ostaju kakvi jesu

	// Rupa u nizu letve iz koje se računa premošćuje se pravcem kad od mjerenja do
	// mjerenja nema više od PremostiSat sati.
	PremostiSat int `json:"premosti_h"`

	// Zamjena se nastavlja na zadnje mjerenje bez skoka: razlika prema njemu svaki
	// se sat ovim brojem približi srednjoj razlici zadnjeg dana mjerenja.
	Prigusenje float64 `json:"prigusenje"`

	// TrajanjaSat su trajanja šutnje za koja su zapisane sve pogreške.
	TrajanjaSat []int `json:"trajanja_h"`

	Nizovi []Niz   `json:"nizovi"`
	Letve  []Letva `json:"letve"`
}

// Niz je satni niz koji adapter čita. Uz svaki sat uzima ono što je izmjereno
// PomakSat sati ranije, jer je tako niz bio složen u učenju. KasniSat kaže koliko
// zadnjih sati u satu izdanja obično još nije stiglo iako letva mjeri. Uz NulaJeRupa točna nula nije
// mjerenje, a uz NajnizaRazina nije ni ono ispod nje: letva u rukavcu pri niskoj
// vodi ostane na suhom i više ne prati rijeku. Iz nje se opet zamjenjuje tek kad
// je dan iznad te razine.
type Niz struct {
	Ime           string   `json:"ime"`
	PomakSat      int      `json:"pomak_h,omitempty"`
	KasniSat      int      `json:"kasni_h,omitempty"`
	NulaJeRupa    bool     `json:"nula_je_rupa,omitempty"`
	NajnizaRazina *float64 `json:"najniza_razina,omitempty"`
}

// Letva se u rupi računa prvom zamjenom po redu koja tada postoji i za toliko
// trajanje griješi manje nego kad se zadnje mjerenje samo ostavi (Zadrzano).
type Letva struct {
	Letva    string    `json:"letva"`
	Zadrzano []float64 `json:"zadrzano"` // po trajanjima
	Zamjene  []Zamjena `json:"zamjene"`
}

// Zamjena računa letvu iz drugih letava, krivuljom ili padom vode. Naziv se
// ispisuje uz popunjene sate. ZaNuzdu znači da se uzima samo u satu u kojem
// nijedna druga zamjena te letve ne može dati broj.
type Zamjena struct {
	Naziv    string    `json:"naziv"`
	ZaNuzdu  bool      `json:"za_nuzdu,omitempty"`
	Krivulja *Krivulja `json:"krivulja,omitempty"`
	Pad      *Pad      `json:"pad,omitempty"`
	Pogreska []float64 `json:"pogreska"` // srednja, po trajanjima
}

// Krivulja računa letvu iz razina drugih letava. Svaka ulazi s više kašnjenja, a
// njezin srednjak još jednom iznad svakog koljena. Koeficijenti su redom: stalni
// član, po jedan za svaki niz i kašnjenje, po jedan za svaki niz i koljeno.
type Krivulja struct {
	Nizovi       []string  `json:"nizovi"`
	KasnjenjaSat []int     `json:"kasnjenja_h"`
	Koljena      []float64 `json:"koljena"`
	Sredine      []float64 `json:"sredine"`
	Odstupanja   []float64 `json:"odstupanja"`
	Koeficijenti []float64 `json:"koeficijenti"`
}

// Pad računa letvu iz nizvodne letve i protoka koji dolazi odozgo:
//
//	letva = nizvodna + Razlika + pad + Promjena · (promjena nizvodne u 12 h)
//	pad   = Mnozitelj · protok^EksponentProtoka / dubina^EksponentDubine
//
// Dubina je nizvodna razina, pola pada i Dno. Isti protok uz višu nizvodnu vodu
// daje manji pad, pa račun vrijedi i kad su obje rijeke više nego u učenju.
type Pad struct {
	Protok   string `json:"protok"`
	KasniSat int    `json:"kasni_h"` // koliko protok putuje do letve
	Nizvodna string `json:"nizvodna"`

	Razlika          float64 `json:"razlika"`
	Mnozitelj        float64 `json:"mnozitelj"`
	EksponentProtoka float64 `json:"eksponent_protoka"`
	EksponentDubine  float64 `json:"eksponent_dubine"`
	Dno              float64 `json:"dno"`
	NajmanjaDubina   float64 `json:"najmanja_dubina"`
	Promjena         float64 `json:"promjena"`

	// Dok se voda mijenja, letva još nije stigla do ustaljenog pada. Koliko se od
	// prije toliko sati razlikovao protok, a koliko nizvodna razina, ulazi
	// razmjerno tome koliko letva na njih odgovara. Neosjetljivo uzima razinu
	// razmjerno dijelu na koji letva ne odgovara.
	PutProtoka   []Clan `json:"put_protoka"`
	PutRazine    []Clan `json:"put_razine"`
	Neosjetljivo []Clan `json:"neosjetljivo"`

	// Ispravak je zapisan za zadane protoke i razine; između njih je pravac, a
	// izvan njih rubna vrijednost.
	Protoci  []float64   `json:"protoci"`
	Razine   []float64   `json:"razine"`
	Ispravak [][]float64 `json:"ispravak"` // protok × razina
}

// Clan je koeficijent uz vrijednost od prije toliko sati.
type Clan struct {
	Sati  int     `json:"sati"`
	Iznos float64 `json:"iznos"`
}

// Ucitaj čita i provjerava datoteku parametara i priprema adapter za račun.
func Ucitaj(r io.Reader) (*Adapter, error) {
	var p Parametri
	if err := strogijson.Procitaj(r, &p); err != nil {
		return nil, fmt.Errorf("parametri zamjene: %w", err)
	}
	a, err := pripremi(&p)
	if err != nil {
		return nil, fmt.Errorf("parametri zamjene: %w", err)
	}
	return a, nil
}
