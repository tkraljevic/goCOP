package bp16

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"gocop/internal/models"
)

// Tablica izvješća po letvi: iz kojeg naziva u BP16 vodostaj ide na koju
// letvu u goCOP-u, koliko ih je, od kada do kada i u kojem rasponu. Po njoj
// se prije upisa vidi kriva letva, krivi stupac i odrezan izvoz.

const (
	bezLetve     = "NEMA LETVE, ne upisuje se"
	bezVodostaja = "zapisi bez vodostaja"
)

// RedakLetve je redak tablice: jedan naziv u BP16 i letva na koju ide
type RedakLetve struct {
	Naziv     string // naziv vodomjera ili objekta sa stranom
	Letva     string // letva u goCOP-u, ili zašto je nema
	Procitano int
	Postoji   int // već uvezeno prije
	// IstiTrenutak su vodostaji koji se ne upisuju jer letva za taj trenutak
	// već ima očitanje, a Obrisano oni koje je netko u goCOP-u obrisao
	IstiTrenutak int
	Obrisano     int
	Krivo        int // vodostaji uređaja koji su u goCOP-u označeni kao krivi, obrisani ili ispražnjeni
	Novo         Novo
	Najmanje     *int // raspon onoga što se upisuje
	Najvise      *int
}

// Novo je ono što se upisuje: koliko, od kada i do kada
type Novo struct {
	Broj   int
	Od, Do time.Time
}

func (n *Novo) dodaj(kad time.Time) {
	if n.Broj == 0 || kad.Before(n.Od) {
		n.Od = kad
	}
	if n.Broj == 0 || kad.After(n.Do) {
		n.Do = kad
	}
	n.Broj++
}

// novi pribraja vodostaj koji se upisuje
func (r *RedakLetve) novi(kad time.Time, cm *int) {
	r.Novo.dodaj(kad)
	if cm == nil {
		return
	}
	v := *cm
	if r.Najmanje == nil || v < *r.Najmanje {
		r.Najmanje = &v
	}
	if r.Najvise == nil || v > *r.Najvise {
		r.Najvise = &v
	}
}

// udio je redak tablice u koji ide vodostaj jedne strane očitanja
type udio struct {
	redak *RedakLetve
	druga bool // nizvodna ili vanjska strana
}

// vodostaj je vodostaj strane kojoj redak pripada
func (d udio) vodostaj(rd *models.Reading) **int {
	if d.druga {
		return &rd.Level2Cm
	}
	return &rd.LevelCm
}

// udjeli su retci tablice za jedno očitanje: za vodomjer jedan, za objekt po
// jedan za svaku stranu s vodostajem, a za zapis bez vodostaja zaseban
func (u *uvozOcitanja) udjeli(rd *models.Reading) []udio {
	st, objekt := u.objekti[rd.StructureID]
	if !objekt {
		return []udio{{redak: u.rep.redak(u.nazivi[rd.StationID], u.letve[rd.StationID])}}
	}
	var out []udio
	if rd.LevelCm != nil {
		out = append(out, udio{redak: u.rep.redak(nazivStrane(st, false), u.letvaStrane(st.StationID))})
	}
	if rd.Level2Cm != nil {
		out = append(out, udio{redak: u.rep.redak(nazivStrane(st, true), u.letvaStrane(st.StationDownID)), druga: true})
	}
	if len(out) == 0 {
		out = append(out, udio{redak: u.rep.redak(st.Name, bezVodostaja)})
	}
	return out
}

func (u *uvozOcitanja) letvaStrane(id string) string {
	if id == "" {
		return bezLetve
	}
	return u.letve[id]
}

// upisan pribraja upisano očitanje njegovim retcima; stranu kojoj je
// vodostaj maknut ne broji
func upisan(rd *models.Reading, udjeli []udio) {
	for _, d := range udjeli {
		cm := *d.vodostaj(rd)
		if cm != nil || d.redak.Letva == bezVodostaja {
			d.redak.novi(rd.MeasuredAt, cm)
		}
	}
}

// opisLetve je naziv letve sa šifrom, kako stoji u registru
func opisLetve(l models.Station) string { return l.Name + " [" + l.Code + "]" }

// opisNepoznatog je naziv i broj objekta ili vodomjera iz BP16 kojeg u
// goCOP-u nema; naziv se čita iz šifrarnika BP16
func opisNepoznatog(vrsta string, id int, sifrarnik []lookupRow) string {
	for _, r := range sifrarnik {
		if r.ID == id {
			return fmt.Sprintf("%s „%s” (%d)", vrsta, r.Naziv, id)
		}
	}
	return fmt.Sprintf("%s %d, bez naziva u BP16", vrsta, id)
}

type kljucLetve struct{ naziv, letva string }

// redak je redak tablice za naziv i letvu; prvi put ga otvori
func (r *Report) redak(naziv, letva string) *RedakLetve {
	k := kljucLetve{naziv, letva}
	if r.poLetvi[k] == nil {
		r.poLetvi[k] = &RedakLetve{Naziv: naziv, Letva: letva}
	}
	return r.poLetvi[k]
}

// PoLetvi su retci tablice po nazivu u BP16
func (r Report) PoLetvi() []RedakLetve {
	out := make([]RedakLetve, 0, len(r.poLetvi))
	for _, red := range r.poLetvi {
		out = append(out, *red)
	}
	slices.SortFunc(out, func(a, b RedakLetve) int {
		return cmp.Or(cmp.Compare(a.Naziv, b.Naziv), cmp.Compare(a.Letva, b.Letva))
	})
	return out
}

// RedakOsobe je redak tablice obilazaka i prijava: osoba i branjeno područje
// kojem zapisi idu
type RedakOsobe struct {
	Ime      string
	Podrucje int
	Postoji  int
	Novo     Novo
}

type kljucOsobe struct {
	ime      string
	podrucje int
}

// poOsobi je tablica po osobi i području
type poOsobi map[kljucOsobe]*RedakOsobe

func (t poOsobi) redak(ime string, podrucje int) *RedakOsobe {
	k := kljucOsobe{ime, podrucje}
	if t[k] == nil {
		t[k] = &RedakOsobe{Ime: ime, Podrucje: podrucje}
	}
	return t[k]
}

// retci su retci tablice po imenu, pa po području
func (t poOsobi) retci() []RedakOsobe {
	out := make([]RedakOsobe, 0, len(t))
	for _, r := range t {
		out = append(out, *r)
	}
	slices.SortFunc(out, func(a, b RedakOsobe) int {
		return cmp.Or(cmp.Compare(a.Ime, b.Ime), cmp.Compare(a.Podrucje, b.Podrucje))
	})
	return out
}
