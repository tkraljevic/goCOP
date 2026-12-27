package pomocnik

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// PrimjerIspravkaJa je jedno očitanje iz prijedloga: vrijednost koja je sada
// na očitanju i ona koja bi se upisala; bez nove vrijednost odlazi, a bez
// stare je sada nema
type PrimjerIspravkaJa struct {
	Time time.Time `json:"time"`
	Old  *float64  `json:"old,omitempty"`
	New  *float64  `json:"new,omitempty"`
	// Later, samo uz vraćanje: sadašnje stanje je od kasnije ili ručne izmjene
	Later bool `json:"later_edit,omitempty"`
}

// LetvaIspravkaJa je ono što prijedlog kaže o jednoj letvi
type LetvaIspravkaJa struct {
	Code            string              `json:"code"`
	Replace         int                 `json:"replace,omitempty"`
	Remove          int                 `json:"remove,omitempty"`
	NoSourceValue   int                 `json:"no_source_value,omitempty"`
	Unchanged       int                 `json:"unchanged,omitempty"`
	Restore         int                 `json:"restore,omitempty"`
	Reinsert        int                 `json:"reinsert,omitempty"`
	LaterEdits      int                 `json:"later_edits,omitempty"`
	AlreadyRestored int                 `json:"already_restored,omitempty"`
	NotRestorable   int                 `json:"not_restorable,omitempty"`
	Examples        []PrimjerIspravkaJa `json:"examples,omitempty"`
}

// PrijedlogIspravkaOcitanjaJa je prijedlog ispravka; ništa još nije upisano
type PrijedlogIspravkaOcitanjaJa struct {
	Proposal  string            `json:"proposal,omitempty"`
	ExpiresAt *time.Time        `json:"expires_at,omitempty"`
	Action    string            `json:"action"`
	Quantity  string            `json:"quantity"`
	From      time.Time         `json:"from"`
	To        time.Time         `json:"to"`
	Total     int               `json:"total"`
	Stations  []LetvaIspravkaJa `json:"stations"`
	Warnings  []string          `json:"warnings,omitempty"`
	Note      string            `json:"note"`
}

// BrojLetveJa je koliko je očitanja letve ispravljeno ili vraćeno
type BrojLetveJa struct {
	Code  string `json:"code"`
	Count int    `json:"count"`
}

// UpisIspravkaOcitanjaJa je izvršen ispravak
type UpisIspravkaOcitanjaJa struct {
	Action     string        `json:"action"`
	Quantity   string        `json:"quantity"`
	Correction string        `json:"correction"`
	Total      int           `json:"total"`
	Stations   []BrojLetveJa `json:"stations"`
	Note       string        `json:"note"`
}

// Trag je ono što ide u zapis poziva: radnja, veličina, oznaka i broj po
// letvi, bez vrijednosti; prazno kad ništa nije upisano
func (u *UpisIspravkaOcitanjaJa) Trag() string {
	if u == nil || u.Total == 0 {
		return ""
	}
	dijelovi := make([]string, 0, len(u.Stations))
	for _, l := range u.Stations {
		dijelovi = append(dijelovi, fmt.Sprintf("%s %d", l.Code, l.Count))
	}
	return fmt.Sprintf("%s %s %s %s: %s", imeIspravkaOcitanja, u.Action, u.Quantity, u.Correction, strings.Join(dijelovi, ", "))
}

// planIspravka je ono što prijedlog pamti do potvrde: zahtjev i stavke
type planIspravka struct {
	zahtjev  zahtjevIspravka
	ulaz     ulazIspravkaOcitanja
	stavke   []repository.StavkaIspravka
	vracanja []repository.StavkaVracanja
}

// ukupno je broj očitanja koja plan mijenja
func (p planIspravka) ukupno() int {
	if p.zahtjev.vracanje {
		return len(p.vracanja)
	}
	return len(p.stavke)
}

// isti: plan pri potvrdi mijenja ista očitanja na isti način
func (p planIspravka) isti(drugi planIspravka) bool {
	return slices.EqualFunc(p.stavke, drugi.stavke, istaStavka) && slices.EqualFunc(p.vracanja, drugi.vracanja, istoVracanje)
}

func istaStavka(a, b repository.StavkaIspravka) bool {
	return a.ID == b.ID && a.Stara == b.Stara && (a.Nova == nil) == (b.Nova == nil) && (a.Nova == nil || *a.Nova == *b.Nova)
}

func istoVracanje(a, b repository.StavkaVracanja) bool {
	return a.Ocitanje == b.Ocitanje && a.Vrijednost == b.Vrijednost && (a.Obrisano == nil) == (b.Obrisano == nil) &&
		(a.Sadasnja == nil) == (b.Sadasnja == nil) && (a.Sadasnja == nil || *a.Sadasnja == *b.Sadasnja)
}

// planiraj slaže plan i prijedlog po letvama prema bazi kakva je sada
func (iz IzvoriUpisa) planiraj(ctx context.Context, z zahtjevIspravka) (planIspravka, []LetvaIspravkaJa, error) {
	p := planIspravka{zahtjev: z}
	if iz.Ispravak == nil {
		return p, nil, errors.New("ispravak preuzetih očitanja nije spojen")
	}
	if z.vracanje {
		vracanja, brojevi, err := iz.Ispravak.PlanVracanja(ctx, z.isp.Letve, z.isp.Od, z.isp.Do, z.isp.Protok, z.oznaka)
		p.vracanja = vracanja
		return p, letveVracanja(brojevi, vracanja, z.primjeri), err
	}
	stavke, brojevi, err := iz.Ispravak.PlanIspravka(ctx, z.isp, iz.Podrijetla)
	p.stavke = stavke
	return p, letveIspravkaJa(brojevi, stavke, z.primjeri), err
}

// letveIspravkaJa su brojevi po letvi s primjerima
func letveIspravkaJa(brojevi []repository.BrojIspravka, stavke []repository.StavkaIspravka, primjeri bool) []LetvaIspravkaJa {
	out := make([]LetvaIspravkaJa, 0, len(brojevi))
	for _, b := range brojevi {
		l := LetvaIspravkaJa{Code: b.Letva, Replace: b.Zamjena, Remove: b.Uklanja, NoSourceValue: b.BezIzvora, Unchanged: b.Ostaje}
		if primjeri {
			var svi []PrimjerIspravkaJa
			for _, s := range stavke {
				if s.Letva == b.Letva {
					svi = append(svi, PrimjerIspravkaJa{Time: s.Kad.In(models.Zagreb), Old: new(s.Stara), New: s.Nova})
				}
			}
			l.Examples = rasporediPrimjere(svi)
		}
		out = append(out, l)
	}
	return out
}

// letveVracanja su brojevi vraćanja po letvi s primjerima
func letveVracanja(brojevi []repository.BrojVracanja, stavke []repository.StavkaVracanja, primjeri bool) []LetvaIspravkaJa {
	out := make([]LetvaIspravkaJa, 0, len(brojevi))
	for _, b := range brojevi {
		l := LetvaIspravkaJa{Code: b.Letva, Restore: b.Vraca, Reinsert: b.Ponovno, AlreadyRestored: b.VecVraceno,
			NotRestorable: b.BezVrijednosti, LaterEdits: b.Mijenjano}
		if primjeri {
			l.Examples = primjeriVracanja(b.Letva, stavke)
		}
		out = append(out, l)
	}
	return out
}

// primjeriVracanja su primjeri vraćanja letve; prvo oni kojima bi se
// izgubila kasnija ili ručna izmjena, jer njih osoba mora vidjeti
func primjeriVracanja(letva string, stavke []repository.StavkaVracanja) []PrimjerIspravkaJa {
	var kasnije, ostali []PrimjerIspravkaJa
	for _, s := range stavke {
		if s.Letva != letva {
			continue
		}
		p := PrimjerIspravkaJa{Time: s.Kad.In(models.Zagreb), Old: s.Sadasnja, New: new(s.Vrijednost), Later: s.Mijenjano}
		if s.Mijenjano {
			kasnije = append(kasnije, p)
		} else {
			ostali = append(ostali, p)
		}
	}
	out := slices.Concat(rasporediPrimjere(kasnije), rasporediPrimjere(ostali))
	return out[:min(len(out), primjeraPoLetvi)]
}

// rasporediPrimjere uzima najviše primjeraPoLetvi primjera, ravnomjerno
// kroz razdoblje
func rasporediPrimjere(svi []PrimjerIspravkaJa) []PrimjerIspravkaJa {
	if len(svi) <= primjeraPoLetvi {
		return svi
	}
	out := make([]PrimjerIspravkaJa, 0, primjeraPoLetvi)
	for i := range primjeraPoLetvi {
		out = append(out, svi[i*len(svi)/primjeraPoLetvi])
	}
	return out
}

// predloziIspravak slaže prijedlog i pamti ga do potvrde
func (iz IzvoriUpisa) predloziIspravak(ctx context.Context, k Korisnik, u ulazIspravkaOcitanja) (*PrijedlogIspravkaOcitanjaJa, error) {
	z, err := iz.zahtjevIzUlaza(ctx, u, iz.Prijedlozi.sat())
	if err != nil {
		return nil, err
	}
	p, letve, err := iz.planiraj(ctx, z)
	if err != nil {
		return nil, err
	}
	p.ulaz = u
	out := &PrijedlogIspravkaOcitanjaJa{Action: u.Action, Quantity: u.Quantity, From: z.isp.Od.In(models.Zagreb),
		To: z.isp.Do.In(models.Zagreb), Total: p.ukupno(), Stations: letve, Warnings: upozorenjaIspravka(z, letve)}
	switch {
	case out.Total == 0:
		out.Note = "Ništa se ne bi promijenilo: nijedno preuzeto očitanje u razdoblju ne ispunjava uvjet. Ništa nije upisano."
		return out, nil
	case out.Total > najviseUPotvrdi:
		return nil, upita("Prijedlog bi mijenjao %d očitanja, a jedna potvrda smije najviše %d. Suzi razdoblje ili "+
			"broj letava pa pozovi ponovno.", out.Total, najviseUPotvrdi)
	}
	oznaka, istjece := iz.Prijedlozi.Spremi(k, imeIspravkaOcitanja, p)
	out.Proposal, out.ExpiresAt = oznaka, &istjece
	out.Note = fmt.Sprintf("Ništa još nije upisano. Pokaži korisniku po letvi koliko se očitanja mijenja i primjere "+
		"staro → novo, pa ga pitaj; tek kad potvrdi, pozovi %s s proposal %q i confirm=true. Prijedlog vrijedi %d minuta.",
		imeIspravkaOcitanja, oznaka, int(TrajanjePrijedloga.Minutes()))
	return out, nil
}

// upozorenjaIspravka javljaju što prijedlog ne dira i zašto
func upozorenjaIspravka(z zahtjevIspravka, letve []LetvaIspravkaJa) []string {
	var bezIzvora, bezVrijednosti, kasnije int
	for _, l := range letve {
		kasnije += l.LaterEdits
		bezIzvora += l.NoSourceValue
		bezVrijednosti += l.NotRestorable
	}
	var out []string
	if z.izDanubeHIS {
		out = append(out, fmt.Sprintf("S DanubeHIS-a se mijenja samo krivo pročitan protok: cijeli broj ispod %d, kad "+
			"DanubeHIS za isti sat kaže barem 1.000 m³/s.", repository.NajveciKrivProtok))
	}
	if bezIzvora > 0 {
		out = append(out, fmt.Sprintf("%d %s ispunjava uvjet, ali drugi izvor za taj trenutak nema vrijednost, pa se ne mijenja.",
			bezIzvora, models.UzBrojHR(bezIzvora, "očitanje", "očitanja", "očitanja")))
	}
	if kasnije > 0 {
		out = append(out, fmt.Sprintf("%d %s netko je mijenjao rukom ili poslije ispravka. Vraćanje poništava i tu izmjenu. "+
			"Ako treba ostati, suzi razdoblje.", kasnije, models.UzBrojHR(kasnije, "očitanje", "očitanja", "očitanja")))
	}
	if bezVrijednosti > 0 {
		out = append(out, fmt.Sprintf("%d %s nema spremljenu staru vrijednost (stariji zapis), pa se ne može vratiti.",
			bezVrijednosti, models.UzBrojHR(bezVrijednosti, "zapis o ispravku", "zapisa o ispravku", "zapisa o ispravku")))
	}
	return out
}

// upisiIspravak upisuje potvrđen prijedlog. Plan se slaže iznova: ako se
// očitanja u međuvremenu promijenila, ništa se ne upisuje.
func (iz IzvoriUpisa) upisiIspravak(ctx context.Context, k Korisnik, oznaka string) (*UpisIspravkaOcitanjaJa, error) {
	oznaka = strings.TrimSpace(oznaka)
	podaci, err := iz.Prijedlozi.Uzmi(k, imeIspravkaOcitanja, oznaka)
	if err != nil {
		return nil, err
	}
	bio := podaci.(planIspravka)
	sad, _, err := iz.planiraj(ctx, bio.zahtjev)
	if err != nil {
		return nil, err
	}
	if !bio.isti(sad) {
		return nil, zastarioIspravak()
	}
	z := bio.zahtjev
	if z.vracanje {
		err = iz.Ispravak.Vrati(ctx, sad.vracanja, iz.Prijedlozi.sat())
	} else {
		err = iz.Ispravak.IspraviPreuzeta(ctx, z.isp, sad.stavke, oznaka, iz.Prijedlozi.sat())
	}
	if errors.Is(err, repository.ErrIspravakZastario) {
		return nil, zastarioIspravak()
	}
	if err != nil {
		return nil, err
	}
	return upisIspravkaJa(bio, oznaka), nil
}

func zastarioIspravak() error {
	return upitaZbog(ErrPrijedlog, "Očitanja su se promijenila otkad je prijedlog složen, pa ništa nije upisano. "+
		"Napravi novi prijedlog i pokaži ga korisniku.")
}

// upisIspravkaJa je odgovor nakon upisa: broj po letvi i kako se vraća
func upisIspravkaJa(p planIspravka, oznaka string) *UpisIspravkaOcitanjaJa {
	out := &UpisIspravkaOcitanjaJa{Action: p.ulaz.Action, Quantity: p.ulaz.Quantity, Correction: oznaka, Total: p.ukupno()}
	broj := map[string]int{}
	for _, s := range p.stavke {
		broj[s.Letva]++
	}
	for _, s := range p.vracanja {
		broj[s.Letva]++
	}
	for _, l := range p.zahtjev.isp.Letve {
		if broj[l.Sifra] > 0 {
			out.Stations = append(out.Stations, BrojLetveJa{Code: l.Sifra, Count: broj[l.Sifra]})
		}
	}
	ocitanja := models.UzBrojHR(out.Total, "očitanje", "očitanja", "očitanja")
	if p.zahtjev.vracanje {
		out.Note = fmt.Sprintf("Vraćeno je %d %s, izvor pomoćnik preko MCP-a. Zapis o ispravku ostaje kao trag.", out.Total, ocitanja)
		return out
	}
	out.Note = fmt.Sprintf("Ispravljeno je %d %s, izvor pomoćnik preko MCP-a. Stara vrijednost ostaje kao trag; "+
		"ispravak se vraća radnjom restore uz correction %q.", out.Total, ocitanja, oznaka)
	return out
}
