package odziv

// Parametri vrha. Prognoza vrha zbroj je dvaju pogleda: satni dio daje svaki
// sat dosega, a dnevni srednjake dana, koji su mu nekoliko dana unaprijed
// točniji. Kad je voda velika, račun se postupno prebacuje na drugi satni dio,
// koji je naučen na velikim vodama i čita i elektrane.

// Vrh je letva iznad koje lanac nema druge: prognozira se izravnom regresijom.
type Vrh struct {
	Letva   string    `json:"letva"`
	Dno     *float64  `json:"dno,omitempty"` // prognoza ne ide ispod
	Uzvodne []Uzvodna `json:"uzvodne,omitempty"`

	// Zadnji sat vrha često još nije stigao kad se izdanje računa. Prognoza tada
	// kreće od zadnjeg koji ima, ako nije stariji od StarostSat.
	StarostSat int `json:"starost_h,omitempty"`

	// Rupa u prošlosti vrha do PremostiSat sati premošćuje se pravcem, ali samo
	// za značajke; ostatak lanca vidi rupu kakva jest.
	PremostiSat int `json:"premosti_h,omitempty"`

	Satni      Regresija   `json:"satni"`
	Dnevni     *Dnevni     `json:"dnevni,omitempty"`
	VelikaVoda *VelikaVoda `json:"velika_voda,omitempty"`
}

// Uzvodna je postaja iznad vrha koju čitaju njegove značajke. Postaja s ritmom
// elektrane u satni dio ulazi samo kad je voda velika, jer bi inače prenijela
// taj ritam.
type Uzvodna struct {
	Niz            string `json:"niz"`
	RitamElektrane bool   `json:"ritam_elektrane,omitempty"`
}

// Regresija daje promjenu od polaznog sata za svaki sat dosega.
type Regresija struct {
	Znacajke []Znacajka `json:"znacajke"`

	// OblikDana je broj zadnjih dana iz kojih se uzima dnevni hod vrha: srednjak
	// vrijednosti u istom satu dana kao ciljni sat, manje isti srednjak za polazni
	// sat. Nula znači da te značajke nema.
	OblikDana int `json:"oblik_dana,omitempty"`

	PoSatu []RegresijaSata `json:"po_satu"`
}

// RegresijaSata su koeficijenti za prognozu koja kreće u jednom satu dana.
// Značajka se prije množenja svodi na (vrijednost − sredina) / odstupanje.
type RegresijaSata struct {
	SatUTC       int         `json:"sat_utc"`
	Sredine      []float64   `json:"sredine"`
	Odstupanja   []float64   `json:"odstupanja"`
	Koeficijenti [][]float64 `json:"koeficijenti"`     // sat dosega × (stalni član i značajke)
	Oblik        []float64   `json:"oblik,omitempty"`  // po satu dosega, uz OblikDana
	Tezine       []float64   `json:"tezine,omitempty"` // od drugog dana dosega: koliko se srednjak dana privlači dnevnom dijelu
	Dopune       []Dopuna    `json:"dopune,omitempty"`
}

// Znacajka je zbroj članova umanjen za Sredina i podijeljen s Mjerilo.
// Skupina je uzvodna postaja od koje značajka ovisi; prazno znači da je
// značajka samog vrha ili kiše. Uz Tlo se zbroj članova množi stanjem tla, a
// značajka bez članova samo je stanje tla.
type Znacajka struct {
	Ime     string       `json:"ime"`
	Skupina string       `json:"skupina,omitempty"`
	Clanovi []Clan       `json:"clanovi,omitempty"`
	Tlo     *TloZnacajke `json:"tlo,omitempty"`
	Sredina float64      `json:"sredina,omitempty"`
	Mjerilo float64      `json:"mjerilo"`
}

// Clan je Tezina puta vrijednost niza prije PomakSat sati (negativno: poslije
// polaznog sata, dopušteno samo za kišu), uzeta kao srednjak SrednjakSat sati
// koji ondje završavaju. Korijen znači da se uzima drugi korijen tog srednjaka.
// Podatak uzvodne postaje stiže s kašnjenjem, i ono je već u PomakSat.
type Clan struct {
	Niz         string  `json:"niz"`
	PomakSat    int     `json:"pomak_h"`
	SrednjakSat int     `json:"srednjak_h"`
	Korijen     bool    `json:"korijen,omitempty"`
	Tezina      float64 `json:"tezina"`
}

// TloZnacajke je koliko je tlo sliva bilo puno prije toliko dana, umanjeno za
// Sredina.
type TloZnacajke struct {
	Niz       string  `json:"niz"` // niz kiše sliva
	PrijeDana int     `json:"prije_dana,omitempty"`
	Sredina   float64 `json:"sredina"`
}

// Dopuna računa značajke uzvodne postaje koja nema podatke iz značajki koje
// postoje. Vrijedi kad su dostupne upravo skupine Postoje.
type Dopuna struct {
	Skupina      string      `json:"skupina"`
	Postoje      []string    `json:"postoje"`
	Iz           []string    `json:"iz"`
	Koeficijenti [][]float64 `json:"koeficijenti"` // značajka skupine × (stalni član i Iz)
}

// Dnevni je dnevni dio vrha: srednjak svakog dana dosega, izračunat u drugom
// korijenu. Značajka Razina je korijen srednjaka zadnja 24 sata; koeficijenti
// daju njegovu promjenu, a kad je iznad granice, vrijede drugi.
type Dnevni struct {
	Znacajke []Znacajka   `json:"znacajke"`
	Razina   string       `json:"razina"`
	PoSatu   []DnevniSata `json:"po_satu"`

	// Popravak kojim se satni dio privlači dnevnom izlomljen je pravac: nula do
	// prvog sata, lom u ostalima, a poslije zadnjeg stalan. Lomova je koliko i
	// dana dosega.
	LomoviSat []int `json:"lomovi_h"`

	hod [][]float64 // iz lomova, pripremljeno pri učitavanju
}

// DnevniSata su koeficijenti dnevnog dijela za jedan polazni sat dana.
type DnevniSata struct {
	SatUTC  int         `json:"sat_utc"`
	Granica float64     `json:"granica"`
	Ispod   [][]float64 `json:"ispod"` // dan × (stalni član i značajke)
	Iznad   [][]float64 `json:"iznad"`
	Dopune  []Dopuna    `json:"dopune,omitempty"`
}

// VelikaVoda je drugi satni dio. Udio mu je nula dok je srednjak vrha u zadnja
// 24 sata do Od, a jedan od Do nadalje. Za svaki skup elektrana koje mjere uči
// se zaseban račun; vrijedi prvi na popisu čije elektrane sve imaju podatke.
type VelikaVoda struct {
	Od     float64     `json:"od"`
	Do     float64     `json:"do"`
	Racuni []Regresija `json:"racuni"`
}

// Tlo opisuje zalihu vode u tlu jednog sliva. Računa se dan po dan od dana Od
// (UTC), kad je iznosila Zaliha: kiša je puni, a isparavanje prazni.
type Tlo struct {
	Niz         string    `json:"niz"`
	Kapacitet   float64   `json:"kapacitet_mm"`
	Od          string    `json:"od"`
	Zaliha      float64   `json:"zaliha_mm"`
	Isparavanje []float64 `json:"isparavanje_mm"` // po danu u godini, 366 vrijednosti
}
