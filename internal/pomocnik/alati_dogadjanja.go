package pomocnik

import (
	"context"
	"encoding/json"
	"fmt"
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

// najviseBajtovaDogadjaja je najveći odgovor list_events, u bajtovima JSON-a.
// Događaj s tekstom, stranicom i brisanjem ima nekoliko stotina bajtova, pa
// 200 događaja može prijeći opću granicu (NajviseRezultata). Alat se zato
// sam skrati, na istu granicu kao očitanja.
const najviseBajtovaDogadjaja = najviseBajtovaOcitanja

// duljinaOznake je duljina oznake next (version_id, UUIDv7)
const duljinaOznake = 36

func alatListEvents(iz IzvoriRegistara) Alat {
	return Alat{
		Ime: "list_events",
		Opis: "Zovi za ono što se dogodilo: tko je što upisao, proglasio ili promijenio u razdoblju, po modulu, " +
			"području ili osobi. Redak s deleted nije stanje; stadij koji sada vrijedi daje get_defense_status. " +
			"Zapisa uvezenih prijepisa starih dnevnika (tu je samo redak o uvozu) i dnevnika A.2 i A.3 " +
			"u Događanjima nema: „nema u Događanjima” ne znači „nema u dnevniku”.",
		Modul: models.ModuleJournals, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"from":{"type":"string","description":"početak"},` +
			`"to":{"type":"string","description":"kraj; sam datum znači do kraja dana"},` +
			`"module":{"type":"string","description":"` + strings.Join(idModulaZida(), ", ") + `"},` +
			`"sector":{"type":"string","description":"oznaka sektora, npr. B"},` +
			`"area":{"type":"integer","description":"broj branjenog područja"},` +
			`"person":{"type":"string","description":"dio imena osobe"},` +
			`"limit":{"type":"integer","minimum":1,"maximum":200,"description":"najviše događaja (zadano 50)"},` +
			`"before":{"type":"string","description":"next iz prethodnog odgovora"}},` +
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

// OdgovorDogadjanja je odgovor alata list_events. Total je broj svih
// događaja koji prolaze filtar u razdoblju, ne samo onih na ovoj stranici;
// TotalAtLeast kaže da je brojanje stalo na granici. Truncated kaže da je
// stranica kraća od limita jer svi događaji ne stanu u jedan odgovor.
type OdgovorDogadjanja struct {
	Total        int           `json:"total"`
	TotalAtLeast bool          `json:"total_at_least,omitempty"`
	Truncated    bool          `json:"truncated,omitempty"`
	Events       []DogadjajJa  `json:"events"`
	Next         string        `json:"next,omitempty"`
	Modules      []ModulZidaJa `json:"modules"`
	Note         string        `json:"note,omitempty"` // uz prazan ili skraćen popis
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
	dogadjaji, dalje, err := iz.stranicaZida(ctx, k, f)
	if err != nil {
		return nil, err
	}
	out := OdgovorDogadjanja{Total: len(dogadjaji), Events: dogadjajiJa(dogadjaji), Next: dalje, Modules: moduliZida(f.Skriveni)}
	if dalje != "" || f.Prije != "" {
		// ima još stranica: broji se cijelo razdoblje
		ukupno, potpuno, err := iz.Zid.Prebroji(ctx, k.Perms, f)
		if err != nil {
			return nil, err
		}
		out.Total, out.TotalAtLeast = ukupno, !potpuno
	}
	if err := iz.skratiStranicu(ctx, k, f, &out); err != nil {
		return nil, err
	}
	out.Note = napomenaDogadjanja(out, f.Prije != "")
	return out, nil
}

// skratiStranicu ostavi najnovije događaje stranice koji stanu u odgovor.
// next mora pokazivati iza zadnjeg prikazanog događaja, a zid pazi da ne
// razdvoji potez sredstava, pa se stranica čita ponovno do njega. Ukupan
// broj ostaje: bez druge stranice to su svi događaji.
func (iz IzvoriRegistara) skratiStranicu(ctx context.Context, k Korisnik, f service.FiltarZida, out *OdgovorDogadjanja) error {
	n := staneDogadjaja(*out, f.Prije != "", iz.Sat())
	if n == len(out.Events) {
		return nil
	}
	f.Limit = max(n, 1)
	dogadjaji, dalje, err := iz.stranicaZida(ctx, k, f)
	if err != nil {
		return err
	}
	out.Events, out.Next, out.Truncated = dogadjajiJa(dogadjaji), dalje, true
	return nil
}

// stranicaZidaPuta je koliko puta alat nastavlja čitati zid dok stranica
// nije puna: zid jednim čitanjem pregleda pet puta manje knjige nego
// brojanje (Prebroji), pa bi bez nastavka total brojao događaje koje
// stranica ne vidi (uzivo16: uz uvoz prijepisa total 11, a popis prazan)
const stranicaZidaPuta = 5

// stranicaZida su najnoviji događaji filtra do f.Limit, s oznakom za
// starije; čita dalje dok stranica nije puna ili razdoblje nije pregledano
func (iz IzvoriRegistara) stranicaZida(ctx context.Context, k Korisnik, f service.FiltarZida) ([]service.Dogadjaj, string, error) {
	var out []service.Dogadjaj
	dalje, granica := f.Prije, f.Limit
	for i := 0; i < stranicaZidaPuta; i++ {
		f.Prije, f.Limit = dalje, granica-len(out)
		d, sljedeca, err := iz.Zid.Zadnji(ctx, k.Perms, f)
		if err != nil {
			return nil, "", err
		}
		out, dalje = append(out, d...), sljedeca
		if dalje == "" || len(out) >= granica {
			break
		}
	}
	return out, dalje, nil
}

// dogadjajiJa su redci zida za odgovor
func dogadjajiJa(dogadjaji []service.Dogadjaj) []DogadjajJa {
	out := []DogadjajJa{}
	for _, d := range dogadjaji {
		out = append(out, DogadjajJa{At: d.Kad.In(models.Zagreb), Module: d.ModulNaziv(), Title: d.Naslov,
			Text: d.Tekst, Who: d.Tko, SectorID: d.Sektor, AreaID: d.AreaID, Important: d.Vazno, Page: d.Link,
			Deleted: ponistenjeJa(d.Ponisteno)})
	}
	return out
}

// staneDogadjaja je broj najnovijih događaja stranice koji stanu u
// najviseBajtovaDogadjaja, mjereno na cijelom odgovoru s napomenom i
// oznakom next kakve će imati i s onim što poziv doda iza alata (uzDane uz
// sadašnji trenutak sad); kasnija je stranica s before
func staneDogadjaja(out OdgovorDogadjanja, kasnija bool, sad time.Time) int {
	svi := out.Events
	return staneNajvise(len(svi), najviseBajtovaDogadjaja, func(n int) int {
		o := out
		o.Events, o.Truncated = svi[:n], n < len(svi)
		if o.Truncated && o.Next == "" {
			o.Next = strings.Repeat("0", duljinaOznake)
		}
		o.Note = napomenaDogadjanja(o, kasnija)
		b, _ := json.Marshal(o) // DogadjajJa se uvijek da zapisati
		return len(uzDane(b, sad))
	})
}

// napomenaDogadjanja: uz prazan popis kako ga proširiti, a uz skraćen
// koliko je prikazano i kako do starijih. Na kasnijoj stranici (s before)
// prikazani nisu najnoviji, a total broji cijelo razdoblje, pa se kaže
// samo koliko ih je. Kad je brojanje stalo na granici, kaže da je total
// najmanji broj.
func napomenaDogadjanja(out OdgovorDogadjanja, kasnija bool) string {
	n := napomenaStranice(out, kasnija)
	if out.TotalAtLeast && out.Total > 0 && n != "" {
		n += fmt.Sprintf(" Brojanje je stalo kod %d: total je najmanji broj događaja, a ne točan zbroj.", out.Total)
	}
	return n
}

// napomenaStranice je napomena bez rečenice o brojanju
func napomenaStranice(out OdgovorDogadjanja, kasnija bool) string {
	if len(out.Events) == 0 && out.Next != "" {
		return "Na ovoj stranici nema događaja, ali ima ih još. Pozovi ponovno s istim upitom i before jednakim next."
	}
	if !out.Truncated && out.Next != "" {
		return fmt.Sprintf("Prikazano je %d događaja; za starije pozovi ponovno s istim upitom i before jednakim next.", len(out.Events))
	}
	if !out.Truncated {
		return napomenaPraznog(out.Total, "proširi razdoblje ili makni filtar")
	}
	if kasnija {
		return fmt.Sprintf("Prikazano je %d događaja; za starije pozovi s before jednakim next.", len(out.Events))
	}
	od := fmt.Sprint(out.Total)
	if out.TotalAtLeast {
		od = "najmanje " + od
	}
	return fmt.Sprintf("Prikazano je %d najnovijih od %s događaja, koliko stane u jedan odgovor. Za starije pozovi ponovno s istim upitom i before jednakim next.",
		len(out.Events), od)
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
