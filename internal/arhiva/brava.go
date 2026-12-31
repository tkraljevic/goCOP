package arhiva

// Brava nad arhivom: jedan posao u jednom trenutku.
//
// Gradnja letve, ugradnja paketa, micanje niza i izdavanje diraju istu bazu i
// istu mapu izdanja. Dvoje istodobno može:
//   - presresti se usred gradnje, koja niz briše pa upisuje iznova;
//   - izgubiti katalog, jer ga oba pročitaju pa oba zapišu;
//   - pregaziti privremenu datoteku, jer oba izdavanja pišu isto *.novo ime;
//   - izdati krivi otisak, ako izdavanje pročita arhivu usred gradnje i taj
//     polovičan sadržaj zapiše u katalog kao pravo izdanje.
//
// Brava je DATOTEKA, ne mutex u programu. Naredbeni redak i poslužitelj su dva
// procesa: paket-arhive se pokreće iz terminala dok program radi, pa brava u
// memoriji ne bi vidjela drugu stranu.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// ImeBrave je datoteka koja stoji uz arhivu dok posao traje.
const ImeBrave = ".brava"

// rokPisanjaBrave je najdulje vrijeme za koje se prazna datoteka brave smatra
// upravo stvorenom u drugom poslu prije nego što stigne zapisati svoje stanje.
const rokPisanjaBrave = 5 * time.Second

// errPraznaBrava označava praznu datoteku brave bez upisanog stanja.
var errPraznaBrava = errors.New("prazna brava")

// stanjeBrave je ono što piše u njoj.
type stanjeBrave struct {
	Sto string    `json:"sto"` // čime se posao bavi
	Tko string    `json:"tko"` // čvor ili čovjek
	PID int       `json:"pid"`
	Od  time.Time `json:"od"`
	// Pokretanje razlikuje dva života istog broja procesa. U spremniku je
	// program uvijek pid 1, pa brava koju je ostavio prekinuti posao nosi
	// isti broj kao proces koji je nakon ponovnog pokretanja čita — i bez
	// ovoga bi se zauvijek držala živom.
	Pokretanje string `json:"pokretanje,omitempty"`
}

// pokretanje je oznaka ovog života procesa
var pokretanje = fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())

// Brava je uzeta brava; pušta se s Pusti.
type Brava struct {
	put      string
	preuzeta *stanjeBrave // ako je zatečena brava bila mrtva, tko ju je držao
}

// Preuzeta javlja je li brava oduzeta procesu kojeg više nema, i kome.
func (b *Brava) Preuzeta() (bool, string) {
	if b == nil || b.preuzeta == nil {
		return false, ""
	}
	datum, sat := kadJeUzeta(b.preuzeta.Od)
	return true, fmt.Sprintf("%s (%spid %d, od %s%s)", b.preuzeta.Sto, tkoUZagradi(b.preuzeta.Tko),
		b.preuzeta.PID, datum, sat)
}

// kadJeUzeta je vrijeme brave za poruku: sat, a ispred njega datum kad brava
// nije od danas. Bez datuma se brava prekinutog posla od prije nekoliko dana
// ne razlikuje od posla koji baš traje.
func kadJeUzeta(od time.Time) (datum, sat string) {
	od = od.In(time.Local)
	if od.Format(time.DateOnly) != time.Now().Format(time.DateOnly) {
		datum = od.Format("2. 1. 2006. u ")
	}
	return datum, od.Format("15:04:05")
}

// tkoUZagradi je onaj tko je pokrenuo posao, sa zarezom, za početak zagrade;
// prazno kad se ne zna. Gradnja i micanje ga ne upisuju, pa je u dnevniku
// ostajala zagrada koja počinje zarezom.
func tkoUZagradi(tko string) string {
	if tko == "" {
		return ""
	}
	return tko + ", "
}

// Zauzeto je greška koja kaže tko drži bravu.
type Zauzeto struct {
	Sto string
	Tko string
	PID int
	Od  time.Time
}

func (z *Zauzeto) Error() string {
	if z.Sto == "" { // tkoDrzi
		return "arhiva je zauzeta: drugi je posao upravo počeo"
	}
	datum, sat := kadJeUzeta(z.Od)
	if datum == "" {
		datum = " u "
	} else {
		datum = ", " + datum
	}
	return fmt.Sprintf("arhiva je zauzeta: %s (%spokrenuo pid %d%s%s)", z.Sto, tkoUZagradi(z.Tko), z.PID, datum, sat)
}

// Uzmi uzima bravu uz zadanu datoteku ili mapu.
//
// Ne čeka. Posao koji naiđe na zauzeto mora to javiti čovjeku, a ne tiho stati
// u red: red se ne vidi, pa izgleda kao da se ništa ne događa.
func Uzmi(uz, sto, tko string) (*Brava, error) {
	b := &Brava{put: putBrave(uz)}
	f, err := stvoriBravu(b.put)
	if os.IsExist(err) {
		if b.preuzeta, err = makniMrtvu(b.put); err != nil {
			return nil, err
		}
		// Brave sad nema: bila je mrtva ili ju je drugi posao upravo pustio.
		// Ako je opet tu, uzeo ju je netko brži.
		if f, err = stvoriBravu(b.put); os.IsExist(err) {
			return nil, tkoDrzi(b.put)
		}
	}
	if err != nil {
		return nil, err
	}
	stanje := stanjeBrave{Sto: sto, Tko: tko, PID: os.Getpid(), Od: time.Now(), Pokretanje: pokretanje}
	return b, zapisiBravu(f, stanje)
}

// stvoriBravu stvara datoteku brave koje još nema; testovi je mijenjaju da
// drugi posao bravu pusti ili uzme baš između dva koraka
var stvoriBravu = func(put string) (*os.File, error) {
	return os.OpenFile(put, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
}

// makniMrtvu briše bravu koju više nitko ne drži i vraća čija je bila, jer je
// prekinuti posao mogao ostaviti nered; nil kad se to ne zna ili kad je brave
// u međuvremenu nestalo. Brava koju netko drži ostaje, a greška je *Zauzeto.
func makniMrtvu(put string) (*stanjeBrave, error) {
	staro, nestala, err := provjeriBravu(put)
	if nestala || err != nil {
		return nil, err
	}
	if err := os.Remove(put); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return staro, nil
}

// provjeriBravu čita bravu i javlja je li u međuvremenu nestala ili je živa
// (*Zauzeto). Prazna datoteka mlađa od rokPisanjaBrave drži se živom.
func provjeriBravu(put string) (staro *stanjeBrave, nestala bool, err error) {
	staro, err = procitajBravu(put)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, true, nil
	case err == nil && staro.drzi():
		return nil, false, staro.zauzeto()
	case errors.Is(err, errPraznaBrava):
		return nil, false, stanjePrazneBrave(put)
	default:
		return staro, false, nil
	}
}

// stanjePrazneBrave provjerava praznu datoteku brave: ako je drugi posao u
// međuvremenu zapisao živo stanje vraća njegovo *Zauzeto, ako je još prazna i
// mlađa od rokPisanjaBrave vraća *Zauzeto, a inače nil da se može ukloniti.
func stanjePrazneBrave(put string) error {
	fi, err := os.Stat(put)
	if err != nil {
		return nil
	}
	if fi.Size() > 0 {
		if s, err := procitajBravu(put); err == nil && s.drzi() {
			return s.zauzeto()
		}
		return nil
	}
	return svjezaPrazna(fi)
}

// svjezaPrazna vraća *Zauzeto dok je prazna datoteka brave mlađa od
// rokPisanjaBrave; starija prazna datoteka ostala je od prekinutog posla.
func svjezaPrazna(fi fs.FileInfo) error {
	starost := time.Since(fi.ModTime())
	if starost > -time.Second && starost < rokPisanjaBrave {
		return &Zauzeto{}
	}
	return nil
}

// drzi javlja drži li bravu posao koji još traje. Bravu s brojem ovog procesa,
// a drugom oznakom pokretanja, ostavio je njegov prijašnji život.
func (s *stanjeBrave) drzi() bool {
	return ziv(s.PID) && (s.PID != os.Getpid() || s.Pokretanje == pokretanje)
}

func (s *stanjeBrave) zauzeto() *Zauzeto {
	return &Zauzeto{Sto: s.Sto, Tko: s.Tko, PID: s.PID, Od: s.Od}
}

// tkoDrzi je greška za bravu koju je drugi posao upravo uzeo. Što radi ne zna
// se ako je još nije zapisao ili ju je već pustio.
func tkoDrzi(put string) *Zauzeto {
	if s, err := procitajBravu(put); err == nil {
		return s.zauzeto()
	}
	return &Zauzeto{}
}

// zapisiBravu upisuje tko drži bravu i zatvara datoteku. Brava koja se nije
// dala zapisati miče se: posao se tada ne pokreće, pa je nitko ne bi pustio,
// a s brojem procesa koji živi držala bi arhivu zauzetom do ponovnog
// pokretanja programa.
func zapisiBravu(f *os.File, s stanjeBrave) error {
	err := errors.Join(json.NewEncoder(f).Encode(s), f.Close())
	if err != nil {
		return errors.Join(fmt.Errorf("brava posla nije zapisana: %w", err), os.Remove(f.Name()))
	}
	return nil
}

// Pusti otpušta bravu. Puštanje brave koje nema nije greška: posao je gotov
// tako ili tako.
func (b *Brava) Pusti() {
	if b == nil || b.put == "" {
		return
	}
	_ = os.Remove(b.put)
	b.put = ""
}

// putBrave stavlja bravu uz datoteku ili u mapu.
func putBrave(uz string) string {
	if st, err := os.Stat(uz); err == nil && st.IsDir() {
		return filepath.Join(uz, ImeBrave)
	}
	return uz + ImeBrave
}

func procitajBravu(put string) (*stanjeBrave, error) {
	b, err := os.ReadFile(put)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return nil, errPraznaBrava
	}
	var s stanjeBrave
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// ziv javlja radi li proces s tim brojem.
//
// Signal 0 ne šalje ništa nego samo provjerava; to je isti postupak kojim se i
// rukom gleda "ps -p". Brava bez broja procesa drži se živom, jer se o njoj ne
// zna dovoljno da bi se oduzela.
func ziv(pid int) bool {
	if pid <= 0 {
		return true
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = p.Signal(syscall.Signal(0))
	return err == nil || err == syscall.EPERM
}

// PosaoUTijeku kaže koji posao drži bravu uz arhivu (npr. „ugradnja paketa
// osijek”), za prikaz napretka; prazno kad nijedan.
func PosaoUTijeku(uz string) string {
	if s, err := procitajBravu(putBrave(uz)); err == nil {
		return s.Sto
	}
	return ""
}
