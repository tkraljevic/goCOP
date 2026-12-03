package models

import (
	"errors"
	"strings"
	"time"
)

// Plan optimizacije diska, korak 3d, i Odluke (2. 12. 2026.): izdanja
// prognoze starija od 90 dana se prorjeđuju, a dan koji netko označi ostaje
// sa svim izdanjima. Oznaka putuje razmjenom (entitet cuvani_dani, zajednički
// kanal), pa sva računala čuvaju isti dan cijeli. Označavaju oni koji rukom
// pokreću prognozu (UserPermissions.SmijeGeneriratiPrognozu). Maknuta oznaka
// je spomenik u knjizi. Oznaka vrijedi samo dok dan nije prorijeđen: dan
// stariji od 90 dana prorjeđivanje obradi jednom, pa kasnija oznaka ne vraća
// obrisana izdanja, a kasnije maknuta oznaka ne briše ona koja su ostala.

// CuvaniDan je dan čija izdanja prognoze ostaju sva i nakon 90 dana.
// Identitet je sam dan, pa ponovna oznaka istog dana je nova verzija istog
// zapisa.
type CuvaniDan struct {
	Dan       string    `json:"dan"`    // dan po našem vremenu, 2006-01-02
	Razlog    string    `json:"razlog"` // zašto dan ostaje cijeli; obavezan
	Oznacio   string    `json:"oznacio"`
	OznacioID string    `json:"oznacio_id"`
	Oznaceno  time.Time `json:"oznaceno"`
}

// NajduziRazlogCuvanja je najviše znakova razloga
const NajduziRazlogCuvanja = 500

// Greške provjere oznake dana
var (
	ErrDanCuvanja    = errors.New("dan nije ispravan datum")
	ErrRazlogCuvanja = errors.New("upišite zašto dan treba ostati cijeli")
	ErrDugRazlog     = errors.New("razlog je predug; najviše 500 znakova")
)

// Provjeri ispravlja razmake u razlogu i javlja što ne valja
func (d *CuvaniDan) Provjeri() error {
	if _, err := time.ParseInLocation(time.DateOnly, d.Dan, Zagreb); err != nil {
		return ErrDanCuvanja
	}
	d.Razlog = strings.TrimSpace(d.Razlog)
	switch {
	case d.Razlog == "":
		return ErrRazlogCuvanja
	case len([]rune(d.Razlog)) > NajduziRazlogCuvanja:
		return ErrDugRazlog
	}
	return nil
}
