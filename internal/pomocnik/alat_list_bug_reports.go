package pomocnik

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"gocop/internal/models"
)

// Prijave su prijave s ikone kukca (service.PrijavaGreskeService)
type Prijave interface {
	Popis(ctx context.Context, stanje, vrsta string) ([]models.PrijavaGreske, error)
	Get(ctx context.Context, id string) (*models.PrijavaGreske, error)
	MojePrijave(ctx context.Context, userID string) ([]models.PrijavaGreske, error)
	RedniBroj(ctx context.Context, id string) (int, error)
}

// IzvoriPrijava su servisi alata list_bug_reports
type IzvoriPrijava struct {
	Prijave Prijave
	Sat     func() time.Time // prazno: time.Now
}

// Koliko prijava alat vraća bez zadanog broja i najviše
const (
	zadanoPrijava  = 20
	najvisePrijava = 50
)

// Opseg odgovora: globalni administrator vidi sve prijave, ostali samo svoje
const (
	opsegSvePrijave = "sve prijave na ovom računalu"
	opsegSvojePrij  = "samo prijave ovog korisnika"
)

// AlatiPrijava je alat list_bug_reports: prijave grešaka, prijedlozi i
// pitanja s ikone kukca, s pravima kao u programu
func AlatiPrijava(iz IzvoriPrijava) []Alat {
	if iz.Sat == nil {
		iz.Sat = time.Now
	}
	return []Alat{{
		Ime: "list_bug_reports",
		Opis: "Zovi za prijave grešaka, prijedloge i pitanja koje su korisnici poslali ikonom kukca: tko, s koje " +
			"stranice, tekst, stanje (riješeno ili ne) i odgovori administratora. Globalni administrator vidi sve " +
			"prijave, a ostali samo svoje.",
		Modul: Uvijek, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"state":{"type":"string","enum":["nova","u_radu","rijeseno"],"description":"samo prijave u tom stanju; zadano sve"},` +
			`"kind":{"type":"string","enum":["greska","prijedlog","pitanje"],"description":"samo ta vrsta; zadano sve"},` +
			`"mine":{"type":"boolean","description":"samo prijave korisnika koji pita (administratoru); ostali ionako vide samo svoje"},` +
			`"since":{"type":"string","description":"prijave poslane od tog dana, YYYY-MM-DD"},` +
			`"limit":{"type":"integer","minimum":1,"maximum":50,"description":"najviše prijava, najnovije prvo (zadano 20)"}},` +
			`"additionalProperties":false}`),
		Izvedi: iz.listBugReports,
	}}
}

// upitPrijava je ulaz alata list_bug_reports
type upitPrijava struct {
	State string `json:"state"`
	Kind  string `json:"kind"`
	Mine  bool   `json:"mine"`
	Since string `json:"since"`
	Limit int    `json:"limit"`
}

// OdgovorPrijava je odgovor alata list_bug_reports
type OdgovorPrijava struct {
	Scope     string      `json:"scope"`
	Total     int         `json:"total"`
	Truncated bool        `json:"truncated"`
	Reports   []PrijavaJa `json:"reports"`
	Note      string      `json:"note,omitempty"`
}

// PrijavaJa je jedna prijava s kukca
type PrijavaJa struct {
	Number   int                `json:"number"`
	Kind     string             `json:"kind"`
	State    string             `json:"state"`
	Resolved bool               `json:"resolved"`
	From     string             `json:"from"`
	Role     string             `json:"role,omitempty"`
	Page     string             `json:"page,omitempty"`
	Path     string             `json:"path,omitempty"`
	Text     string             `json:"text"`
	At       time.Time          `json:"at"`
	Version  string             `json:"version,omitempty"`
	Computer string             `json:"computer,omitempty"`
	Answers  []OdgovorPrijaveJa `json:"answers"`
}

// OdgovorPrijaveJa je jedan odgovor administratora na prijavu
type OdgovorPrijaveJa struct {
	Text string    `json:"text"`
	By   string    `json:"by"`
	At   time.Time `json:"at"`
}

func (iz IzvoriPrijava) listBugReports(ctx context.Context, k Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitPrijava
	if err := procitajUlaz("list_bug_reports", ulaz, &u); err != nil {
		return nil, err
	}
	od, err := u.provjeri()
	if err != nil {
		return nil, err
	}
	sve := k.Perms.IsGlobalAdmin && !u.Mine
	prijave, err := iz.citajPrijave(ctx, k, u, sve)
	if err != nil {
		return nil, err
	}
	prijave = slices.DeleteFunc(prijave, func(p models.PrijavaGreske) bool { return !od.IsZero() && p.CreatedAt.Before(od) })
	out := OdgovorPrijava{Scope: opsegSvojePrij, Total: len(prijave), Reports: []PrijavaJa{}}
	if sve {
		out.Scope = opsegSvePrijave
	}
	najvise := u.granica()
	out.Truncated = len(prijave) > najvise
	for _, p := range prijave[:min(len(prijave), najvise)] {
		pj, err := iz.prijavaJa(ctx, p, sve)
		if err != nil {
			return nil, err
		}
		out.Reports = append(out.Reports, pj)
	}
	out.Note = napomenaPrijava(out, najvise)
	return out, nil
}

// citajPrijave: sve prijave za administratora, inače samo prijave korisnika
// (kao na Profilu), s istim sitom stanja i vrste
func (iz IzvoriPrijava) citajPrijave(ctx context.Context, k Korisnik, u upitPrijava, sve bool) ([]models.PrijavaGreske, error) {
	if sve {
		return iz.Prijave.Popis(ctx, u.State, u.Kind)
	}
	prijave, err := iz.Prijave.MojePrijave(ctx, k.User.ID.String())
	return slices.DeleteFunc(prijave, func(p models.PrijavaGreske) bool {
		return u.State != "" && p.Stanje != u.State || u.Kind != "" && models.VrstaZaPrikaz(p.Vrsta) != u.Kind
	}), err
}

// prijavaJa slaže prijavu za odgovor; popis administratora nema odgovore,
// pa se prijava čita cijela
func (iz IzvoriPrijava) prijavaJa(ctx context.Context, p models.PrijavaGreske, sve bool) (PrijavaJa, error) {
	if sve {
		cijela, err := iz.Prijave.Get(ctx, p.ID)
		if err != nil {
			return PrijavaJa{}, err
		}
		if cijela != nil {
			p = *cijela
		}
	}
	broj, err := iz.Prijave.RedniBroj(ctx, p.ID)
	if err != nil {
		return PrijavaJa{}, err
	}
	out := PrijavaJa{Number: broj, Kind: p.VrstaNaziv(), State: p.StanjeNaziv(), Resolved: p.Stanje == models.StanjePrijaveRijeseno,
		From: p.Ime, Role: p.Uloga, Page: p.NazivStranice, Path: p.Stranica, Text: p.Opis, At: p.CreatedAt.In(models.Zagreb),
		Version: p.Izdanje, Computer: p.Cvor, Answers: []OdgovorPrijaveJa{}}
	for _, o := range p.Odgovori {
		out.Answers = append(out.Answers, OdgovorPrijaveJa{Text: o.Tekst, By: o.Odgovorio, At: o.CreatedAt.In(models.Zagreb)})
	}
	return out, nil
}

// provjeri javlja nepoznato stanje ili vrstu i vraća početak dana since
func (u upitPrijava) provjeri() (time.Time, error) {
	if u.State != "" && !models.JeStanjePrijave(u.State) {
		return time.Time{}, upita("Stanje „%s” ne postoji. Stanja su nova, u_radu i rijeseno; pozovi ponovno s jednim od njih ili bez state.", u.State)
	}
	if u.Kind != "" && !models.JeVrstaPrijave(u.Kind) {
		return time.Time{}, upita("Vrsta „%s” ne postoji. Vrste su greska, prijedlog i pitanje; pozovi ponovno s jednom od njih ili bez kind.", u.Kind)
	}
	return u.odDana()
}

// odDana je početak dana since u našem vremenu; prazno: bez sita
func (u upitPrijava) odDana() (time.Time, error) {
	if u.Since == "" {
		return time.Time{}, nil
	}
	d, err := time.ParseInLocation(time.DateOnly, u.Since, models.Zagreb)
	if err != nil {
		return time.Time{}, upita("since „%s” nije datum. Pozovi ponovno sa since u obliku YYYY-MM-DD, npr. 2026-12-01, "+
			"ili bez since.", u.Since)
	}
	return d, nil
}

// granica je zadani ili traženi broj prijava, najviše najvisePrijava
func (u upitPrijava) granica() int {
	if u.Limit <= 0 {
		return zadanoPrijava
	}
	return min(u.Limit, najvisePrijava)
}

// napomenaPrijava kaže kad prijava nema ili kad su vraćene samo najnovije
func napomenaPrijava(out OdgovorPrijava, najvise int) string {
	switch {
	case out.Total == 0:
		return "Nema prijava za ovaj upit. Isti upit ne ponavljaj; reci korisniku da takvih prijava nema."
	case out.Truncated:
		return "Vraćeno je samo " + strconv.Itoa(najvise) + " najnovijih od " + strconv.Itoa(out.Total) +
			" prijava. Za starije suzi upit stanjem, vrstom ili s since."
	}
	return ""
}
