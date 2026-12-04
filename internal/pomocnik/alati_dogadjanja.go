package pomocnik

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Granice alata list_events: zadani i najveći broj događaja u odgovoru
const (
	zadanoDogadjaja  = 50
	najviseDogadjaja = 200
)

func alatListEvents(iz IzvoriRegistara) Alat {
	return Alat{
		Ime: "list_events",
		Opis: "Događanja (zid) kao stranica Događanja u Dokumentima: kronologija promjena, najnovije prvo, s " +
			"vremenom, modulom (obrana, dnevnik COP-a, dežurstva, izvješća, prijave, sredstva, očitanja iznad " +
			"praga, registri, djelatnici), naslovom, tekstom i tko je promjenu napravio. Stornirani zapisi stoje " +
			"kao zaseban redak. Redak čiji je zapis poslije obrisan (npr. očitanje iznad praga obrisano kao kvar " +
			"mjernog uređaja) ostaje, a u deleted piše što je obrisano, kad i tko; to nije stvarno stanje. Filtri po razdoblju, modulu, sektoru, području i osobi; za starije pošalji before " +
			"iz prethodnog odgovora.",
		Modul: models.ModuleJournals, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"from":{"type":"string","description":"početak, npr. 2026-03-01 ili 2026-03-01T07:00 (naše vrijeme)"},` +
			`"to":{"type":"string","description":"kraj, isti oblik; sam datum znači do kraja dana"},` +
			`"module":{"type":"string","description":"modul zida: ` + strings.Join(idModulaZida(), ", ") + `"},` +
			`"sector":{"type":"string","description":"oznaka sektora, npr. B"},` +
			`"area":{"type":"integer","description":"broj branjenog područja"},` +
			`"person":{"type":"string","description":"dio imena osobe koja je promjenu napravila"},` +
			`"limit":{"type":"integer","minimum":1,"maximum":200,"description":"najviše događaja (zadano 50)"},` +
			`"before":{"type":"string","description":"oznaka next iz prethodnog odgovora, za starije"}},` +
			`"additionalProperties":false}`),
		Izvedi: iz.listEvents,
	}
}

// idModulaZida su oznake modula zida redom kojim ih nudi stranica
func idModulaZida() []string {
	var out []string
	for _, m := range service.ModuliZida {
		out = append(out, m.ID)
	}
	return out
}

// vidljiviModuli su moduli zida bez skrivenih
func vidljiviModuli(skriveni []string) []string {
	var out []string
	for _, id := range idModulaZida() {
		if !slices.Contains(skriveni, id) {
			out = append(out, id)
		}
	}
	return out
}

// upitDogadjanja je ulaz alata list_events
type upitDogadjanja struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Module string `json:"module"`
	Sector string `json:"sector"`
	Area   int    `json:"area"`
	Person string `json:"person"`
	Limit  int    `json:"limit"`
	Before string `json:"before"`
}

// DogadjajJa je jedan redak Događanja
type DogadjajJa struct {
	At        time.Time `json:"at"`
	Module    string    `json:"module"`
	Title     string    `json:"title"`
	Text      string    `json:"text,omitempty"`
	Who       string    `json:"who,omitempty"`
	SectorID  string    `json:"sector_id,omitempty"`
	AreaID    int       `json:"area_id,omitempty"`
	Important bool      `json:"important,omitempty"`
	Page      string    `json:"page,omitempty"`
	// Deleted: zapis iz kojeg je redak nastao poslije je obrisan, pa je na
	// stranici Događanja redak precrtan (service.Dogadjaj.Ponisteno)
	Deleted *PonistenjeJa `json:"deleted,omitempty"`
}

// PonistenjeJa je brisanje zapisa iz kojeg je nastao redak Događanja: što
// („Očitanje obrisano”), kad i tko; tko izostaje kad se ne zna
type PonistenjeJa struct {
	What string    `json:"what"`
	At   time.Time `json:"at"`
	Who  string    `json:"who,omitempty"`
}

// ponistenjeJa je brisanje retka za odgovor, nil dok zapis vrijedi
func ponistenjeJa(p *service.Ponistenje) *PonistenjeJa {
	if p == nil {
		return nil
	}
	return &PonistenjeJa{What: p.Sto, At: p.Kad.In(models.Zagreb), Who: p.Tko}
}

// ModulZidaJa je modul Događanja koji korisnik vidi
type ModulZidaJa struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// OdgovorDogadjanja je odgovor alata list_events
type OdgovorDogadjanja struct {
	Total   int           `json:"total"`
	Events  []DogadjajJa  `json:"events"`
	Next    string        `json:"next,omitempty"`
	Modules []ModulZidaJa `json:"modules"`
	Note    string        `json:"note,omitempty"` // napomena uz prazan popis
}

// listEvents: zid s filtrima, bez modula koje korisnik ne vidi (kao
// stranica Događanja)
func (iz IzvoriRegistara) listEvents(ctx context.Context, k Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitDogadjanja
	if err := procitajUlaz("list_events", ulaz, &u); err != nil {
		return nil, err
	}
	v, err := iz.Moduli.Visibility(ctx, k.User, k.Perms)
	if err != nil {
		return nil, err
	}
	f, err := u.filtar(service.SkriveniModuliZida(func(m string) bool { return v[m] }))
	if err != nil {
		return nil, err
	}
	dogadjaji, dalje, err := iz.Zid.Zadnji(ctx, k.Perms, f)
	if err != nil {
		return nil, err
	}
	out := OdgovorDogadjanja{Total: len(dogadjaji), Events: []DogadjajJa{}, Next: dalje, Modules: moduliZida(f.Skriveni)}
	for _, d := range dogadjaji {
		out.Events = append(out.Events, DogadjajJa{At: d.Kad.In(models.Zagreb), Module: d.ModulNaziv(), Title: d.Naslov,
			Text: d.Tekst, Who: d.Tko, SectorID: d.Sektor, AreaID: d.AreaID, Important: d.Vazno, Page: d.Link,
			Deleted: ponistenjeJa(d.Ponisteno)})
	}
	out.Note = napomenaPraznog(out.Total, "proširi razdoblje ili makni filtar")
	return out, nil
}

// filtar zida iz upita; modul koji korisnik ne vidi ili koji ne postoji je
// greška, jer bi zid inače vratio prazno kao da se ništa nije dogodilo
func (u upitDogadjanja) filtar(skriveni []string) (service.FiltarZida, error) {
	f := service.FiltarZida{Modul: strings.TrimSpace(u.Module), Sektor: strings.ToUpper(strings.TrimSpace(u.Sector)),
		AreaID: u.Area, Osoba: strings.TrimSpace(u.Person), Prije: strings.TrimSpace(u.Before), Skriveni: skriveni,
		Limit: granicaDogadjaja(u.Limit)}
	if f.Modul != "" && (!slices.Contains(idModulaZida(), f.Modul) || slices.Contains(skriveni, f.Modul)) {
		return f, upita("Modula „%s” nema među Događanjima koje korisnik vidi. Pozovi bez module ili s jednim od: %s.", f.Modul, strings.Join(vidljiviModuli(skriveni), ", "))
	}
	var err error
	if f.Od, err = trenutakIli(u.From, false, time.Time{}); err != nil {
		return f, err
	}
	if f.Do, err = trenutakIli(u.To, true, time.Time{}); err != nil || f.Do.IsZero() {
		return f, err
	}
	f.Do = f.Do.Add(time.Second) // zid ne uzima sam kraj, a sam datum je do zadnje sekunde dana
	return f, nil
}

// granicaDogadjaja: od 1 do najviseDogadjaja, zadano zadanoDogadjaja
func granicaDogadjaja(n int) int {
	if n <= 0 {
		return zadanoDogadjaja
	}
	return min(n, najviseDogadjaja)
}

// moduliZida su moduli zida koje korisnik vidi
func moduliZida(skriveni []string) []ModulZidaJa {
	out := []ModulZidaJa{}
	for _, m := range service.ModuliZida {
		if !slices.Contains(skriveni, m.ID) {
			out = append(out, ModulZidaJa{ID: m.ID, Name: m.Naziv})
		}
	}
	return out
}
