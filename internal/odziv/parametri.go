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
	Popuna         *Popuna                `json:"popuna,omitempty"`
	Raspon         *Raspon                `json:"raspon,omitempty"`
}

// Niz je satni niz koji model čita. Rupa do PremostiSat sati između dvaju
// mjerenja popunjava se pravcem. U rupi do DrziSat sati, i kad još traje, stoji
// zadnja vrijednost. Koristi se jedno ili drugo.
type Niz struct {
	Ime         string `json:"ime"`
	Mjera       string `json:"mjera"`
	PremostiSat int    `json:"premosti_h,omitempty"`
	DrziSat     int    `json:"drzi_h,omitempty"`
}

// Cvor pretvara jednu ili dvije uzvodne vrijednosti u vrijednost svoje letve.
type Cvor struct {
	Ime     string `json:"ime"`
	Letva   string `json:"letva"`
	Glavni  Ploha  `json:"glavni"`
	Dodatni *Ploha `json:"dodatni,omitempty"`
	Filtar  Filtar `json:"filtar"`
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

// Vrh je letva iznad koje lanac nema druge: prognozira se izravnom
// regresijom. Satni dio daje svaki sat dosega. Dnevni dio, kad ga ima, daje
// srednjake dana, a težina po danu kaže koliko se satni dio njima privlači.
type Vrh struct {
	Letva   string    `json:"letva"`
	Dno     *float64  `json:"dno,omitempty"` // prognoza ne ide ispod
	Uzvodne []Uzvodna `json:"uzvodne,omitempty"`
	Satni   Regresija `json:"satni"`
	Dnevni  *Dnevni   `json:"dnevni,omitempty"`
}

// Uzvodna je postaja iznad vrha koju čitaju njegove značajke. Postaja s ritmom
// elektrane smije ući samo u dnevni dio, jer bi satni dio prenio taj ritam.
type Uzvodna struct {
	Niz            string `json:"niz"`
	RitamElektrane bool   `json:"ritam_elektrane,omitempty"`
	KasniSat       int    `json:"kasni_h,omitempty"` // podatak stiže toliko sati poslije mjerenja
}

// Regresija daje promjenu od sata izdanja za svaki sat dosega.
type Regresija struct {
	Znacajke []Znacajka      `json:"znacajke"`
	PoSatu   []RegresijaSata `json:"po_satu"`
}

// RegresijaSata su koeficijenti za izdanja u jednom satu dana. Značajka se
// prije množenja svodi na (vrijednost − sredina) / odstupanje.
type RegresijaSata struct {
	SatUTC       int         `json:"sat_utc"`
	Sredine      []float64   `json:"sredine"`
	Odstupanja   []float64   `json:"odstupanja"`
	Koeficijenti [][]float64 `json:"koeficijenti"` // sat dosega × (stalni član i značajke)
	Dopune       []Dopuna    `json:"dopune,omitempty"`
}

// Znacajka je zbroj članova umanjen za Sredina i podijeljen s Mjerilo.
// Skupina je uzvodna postaja od koje značajka ovisi; prazno znači da je
// značajka samog vrha ili kiše.
type Znacajka struct {
	Ime     string  `json:"ime"`
	Skupina string  `json:"skupina,omitempty"`
	Clanovi []Clan  `json:"clanovi"`
	Sredina float64 `json:"sredina,omitempty"`
	Mjerilo float64 `json:"mjerilo"`
}

// Clan je Tezina puta vrijednost niza prije PomakSat sati (negativno: poslije
// izdanja, dopušteno samo za kišu), uzeta kao srednjak SrednjakSat sati koji
// ondje završavaju. Korijen znači da se uzima drugi korijen tog srednjaka.
type Clan struct {
	Niz         string  `json:"niz"`
	PomakSat    int     `json:"pomak_h"`
	SrednjakSat int     `json:"srednjak_h"`
	Korijen     bool    `json:"korijen,omitempty"`
	Tezina      float64 `json:"tezina"`
}

// Dopuna računa značajke uzvodne postaje koja u satu izdanja nema podatke, iz
// značajki koje postoje. Vrijedi kad su dostupne upravo skupine Postoje.
type Dopuna struct {
	Skupina      string      `json:"skupina"`
	Postoje      []string    `json:"postoje"`
	Iz           []string    `json:"iz"`
	Koeficijenti [][]float64 `json:"koeficijenti"` // značajka skupine × (stalni član i Iz)
}

// Dnevni je dnevni dio vrha: promjena srednjaka zadnjih SrednjakSat sati (ili
// njegova korijena) za svaki dan dosega, s posebnim koeficijentima kad je
// značajka ZnacajkaGranice iznad granice.
type Dnevni struct {
	SrednjakSat     int          `json:"srednjak_h"`
	Korijen         bool         `json:"korijen,omitempty"`
	Znacajke        []Znacajka   `json:"znacajke"`
	ZnacajkaGranice string       `json:"znacajka_granice"`
	PoSatu          []DnevniSata `json:"po_satu"`

	// Popravak satnog dijela je izlomljen pravac: nula do prvog sata, lom u
	// ostalima, a poslije zadnjeg stalan. Lomova poslije prvog ima jedan manje
	// nego dana dosega.
	LomoviSat []int `json:"lomovi_h"`
}

// DnevniSata su koeficijenti dnevnog dijela za izdanja u jednom satu dana.
type DnevniSata struct {
	SatUTC  int         `json:"sat_utc"`
	Granica float64     `json:"granica"`
	Ispod   [][]float64 `json:"ispod"` // dan × (stalni član i značajke)
	Iznad   [][]float64 `json:"iznad"`
	Tezine  []float64   `json:"tezine"` // po danu dosega, 0 = ostaje satni dio
	Dopune  []Dopuna    `json:"dopune,omitempty"`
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
