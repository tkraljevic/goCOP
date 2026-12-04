package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/propisi"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Alati Propisa (Dokumenti › Propisi). Propise na webu čita svaki
// prijavljeni, i vodočuvar (/propisi nije vezan uz modul), pa su i ovi
// alati Uvijek. Samo čitaju: učitavanje, izmjene i slaganje pročišćenog
// teksta radi globalni administrator na webu. Što model smije reći o
// pravnom tekstu piše u sjemenki propisi.md (dogovor 2. 12. 2026.).

// Propisi su propisi i njihove izmjene (service.PropisiService)
type Propisi interface {
	Popis(ctx context.Context) ([]service.SkupinaPropisa, error)
	Trazi(ctx context.Context, upit, adresa string) (*service.RezultatPretrage, error)
	PropisUStanju(ctx context.Context, adresa string, izbor service.IzborStanja) (*service.StranicaPropisa, error)
	DioUStanju(ctx context.Context, adresa, oznaka string, izbor service.IzborStanja) (*service.StranicaDijela, error)
	Stanja(ctx context.Context, adresa, dan string) (*service.StranicaStanja, error)
}

// IzvoriPropisa su servisi alata propisa
type IzvoriPropisa struct {
	Propisi Propisi
}

// AlatiPropisa su alati Propisa: popis, pretraga, jedan dio propisa i
// stanja s izmjenama
func AlatiPropisa(iz IzvoriPropisa) []Alat {
	return []Alat{alatListRegulations(iz), alatSearchRegulations(iz), alatGetRegulationPart(iz),
		alatGetRegulationHistory(iz)}
}

// napomenaSluzbeni stoji uz pročišćeni tekst, kao u Pomoći
const napomenaSluzbeni = "Pročišćeni tekst u programu služi za snalaženje. Službeni tekst je onaj u Narodnim novinama."

// Greške traženja propisa i dijela
var (
	ErrNepoznatPropis = errors.New("tog propisa nema u programu")
	ErrNepoznatDio    = errors.New("u propisu nema tog dijela")
	errBezPropisa     = errors.New("propisi nisu dostupni na ovom računalu")
)

// PropisUkratko je propis uz odgovor: naziv, stalna adresa, izdanje i
// poveznice. Akt koji nije u Narodnim novinama umjesto izdanja NN ima mjesto
// gdje je objavljen ili odobren, a poveznice na NN nema.
type PropisUkratko struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	NN      string `json:"published_in"`
	Link    string `json:"link"`
	NNLink  string `json:"nn_link,omitempty"`
}

func propisUkratko(naziv, adresa, izdanje string, nn models.IzdanjeNN) PropisUkratko {
	return PropisUkratko{Name: naziv, Address: adresa, NN: izdanje, Link: "/propisi/" + adresa, NNLink: adresaNN(nn)}
}

// adresaNN je akt u Narodnim novinama; prazno za akt izvan NN
func adresaNN(nn models.IzdanjeNN) string {
	if !nn.UNN() {
		return ""
	}
	return "https://" + propisi.PosluziteljNN + nn.PutELI()
}

// sviPropisi su učitani propisi po skupinama, redom popisa
func (iz IzvoriPropisa) sviPropisi(ctx context.Context) ([]service.SkupinaPropisa, error) {
	if iz.Propisi == nil {
		return nil, errBezPropisa
	}
	return iz.Propisi.Popis(ctx)
}

// nadjiPropis je stalna adresa propisa po adresi („zakon-o-vodama”),
// nazivu, izdanju („NN 66/19”) ili dijelu naziva, bez obzira na kvačice.
// Dio naziva mora pogoditi točno jedan propis.
func (iz IzvoriPropisa) nadjiPropis(ctx context.Context, upit string) (string, error) {
	q := svediNaziv(upit)
	if q == "" {
		return "", upita("Nedostaje obavezni parametar regulation (adresa, naziv ili izdanje NN). Pozovi ponovno s njim.")
	}
	skupine, err := iz.sviPropisi(ctx)
	if err != nil {
		return "", err
	}
	var dijelom, svi []string
	for _, sk := range skupine {
		for _, p := range sk.Propisi {
			if tocnoIme(p, upit, q) {
				return p.Adresa, nil
			}
			svi = append(svi, p.Naziv)
			if strings.Contains(svediNaziv(p.Naziv), q) {
				dijelom = append(dijelom, p.Adresa)
			}
		}
	}
	if len(dijelom) == 1 {
		return dijelom[0], nil
	}
	return "", nijeNadjen(upit, dijelom, svi)
}

// tocnoIme: upit je adresa, cijeli naziv ili izdanje NN propisa
func tocnoIme(p repository.SazetakPropisa, upit, q string) bool {
	return p.Adresa == strings.TrimSpace(upit) || svediNaziv(p.Naziv) == q ||
		p.NN.UNN() && (q == svediNaziv(p.NN.Kratko()) || q == svediNaziv(p.NN.Puno()))
}

// nijeNadjen kaže zašto propis nije nađen: dio naziva pogađa više njih,
// propisa još nema, ili ga nema među učitanima (s popisom učitanih)
func nijeNadjen(upit string, dijelom, svi []string) error {
	switch {
	case len(dijelom) > 1:
		return upita("„%s” odgovara za više propisa: %s. Pozovi ponovno s adresom jednog od njih.", upit, strings.Join(dijelom, ", "))
	case len(svi) == 0:
		return upitaZbog(ErrNepoznatPropis, "Propisa „%s” nema: u programu još nema nijednog propisa. Ne ponavljaj poziv, reci korisniku da propisi nisu upisani.", upit)
	}
	return upitaZbog(ErrNepoznatPropis, "Propisa „%s” nema u programu. U programu su: %s. Pozovi ponovno s jednim od njih.", upit, strings.Join(svi, "; "))
}

// svediNaziv: mala slova bez kvačica i suvišnih razmaka
func svediNaziv(s string) string {
	return strings.Join(strings.Fields(propisi.Svedi(s)), " ")
}

func alatListRegulations(iz IzvoriPropisa) Alat {
	return Alat{
		Ime: "list_regulations",
		Opis: "Propisi učitani u program (Dokumenti › Propisi), po skupinama: naziv, stalna adresa, izdanje Narodnih " +
			"novina izvornog teksta, opseg (glave, članci, točke) i koliko je izmjena učitano. Po izboru dio naziva.",
		Modul: Uvijek, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"query":{"type":"string","description":"dio naziva propisa, npr. vodama; zadano svi"}},` +
			`"additionalProperties":false}`),
		Izvedi: iz.listRegulations,
	}
}

// OdgovorPopisaPropisa je odgovor alata list_regulations
type OdgovorPopisaPropisa struct {
	Count     int         `json:"count"`
	Groups    []SkupinaJa `json:"groups"`
	Explained string      `json:"how_to_read"`
}

// SkupinaJa je skupina propisa na popisu
type SkupinaJa struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Regulations []PropisPopisaJa `json:"regulations"`
}

// PropisPopisaJa je propis na popisu
type PropisPopisaJa struct {
	PropisUkratko
	Scope      string `json:"scope,omitempty"`
	Amendments int    `json:"amendments_loaded"`
}

func (iz IzvoriPropisa) listRegulations(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u struct {
		Query string `json:"query"`
	}
	if err := procitajUlaz("list_regulations", ulaz, &u); err != nil {
		return nil, err
	}
	skupine, err := iz.sviPropisi(ctx)
	if err != nil {
		return nil, err
	}
	q := svediNaziv(u.Query)
	out := OdgovorPopisaPropisa{Groups: []SkupinaJa{},
		Explained: "Popis kaže samo koji su propisi u programu. Tekst dijela daje get_regulation_part, izmjene i " +
			"pročišćeni tekst get_regulation_history. Propisa kojeg nema na popisu nema u programu; učitava ga " +
			"globalni administrator."}
	for _, sk := range skupine {
		g := SkupinaJa{Name: sk.Naziv, Description: sk.Opis}
		for _, p := range sk.Propisi {
			if q != "" && !strings.Contains(svediNaziv(p.Naziv), q) {
				continue
			}
			g.Regulations = append(g.Regulations, PropisPopisaJa{PropisUkratko: propisUkratko(p.Naziv, p.Adresa, p.Izdanje(), p.NN),
				Scope: p.Opseg.Opis(), Amendments: p.Izmjena})
		}
		if len(g.Regulations) > 0 {
			out.Groups = append(out.Groups, g)
			out.Count += len(g.Regulations)
		}
	}
	return out, nil
}

// Koliko pogodaka search_regulations vraća bez zadanog broja i najviše
const (
	zadanoPogodakaPropisa  = 20
	najvisePogodakaPropisa = 50
)

func alatSearchRegulations(iz IzvoriPropisa) Alat {
	return Alat{
		Ime: "search_regulations",
		Opis: "Pretraga propisa kao na stranici Propisi: riječi se traže u svim padežima, a broj („članak 119”, " +
			"„XXIII.”, „t. 23”) traži članak ili točku. Traži u izvornom tekstu i u tekstu izmjena. Po izboru samo u " +
			"jednom propisu. Vraća dio propisa, isječak i poveznicu; cijeli tekst daje get_regulation_part.",
		Modul: Uvijek, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"query":{"type":"string","description":"riječi ili broj članka ili točke, npr. pripremno stanje ili članak 119"},` +
			`"regulation":{"type":"string","description":"adresa, naziv ili izdanje propisa, npr. zakon-o-vodama; zadano svi"},` +
			`"limit":{"type":"integer","minimum":1,"maximum":50,"description":"najviše pogodaka (zadano 20)"}},` +
			`"required":["query"],"additionalProperties":false}`),
		Izvedi: iz.searchRegulations,
	}
}

// OdgovorPretragePropisa je odgovor alata search_regulations
type OdgovorPretragePropisa struct {
	Query     string             `json:"query"`
	TooShort  bool               `json:"too_short,omitempty"`
	Summary   string             `json:"summary,omitempty"`
	Total     int                `json:"total"`
	Results   []PogodakPropisaJa `json:"results"`
	Truncated bool               `json:"truncated,omitempty"`
	Explained string             `json:"how_to_read"`
	Note      string             `json:"note,omitempty"` // napomena uz prazan popis
}

// PogodakPropisaJa je jedan pogođeni dio propisa ili izmjene
type PogodakPropisaJa struct {
	Regulation  string `json:"regulation"`
	Address     string `json:"address"`
	Part        string `json:"part"`
	Snippet     string `json:"snippet"`
	InAmendment string `json:"in_amendment,omitempty"`
	More        string `json:"more_in_part,omitempty"`
	Exact       bool   `json:"exact_part,omitempty"`
	Link        string `json:"link"`
}

func (iz IzvoriPropisa) searchRegulations(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u struct {
		Query      string `json:"query"`
		Regulation string `json:"regulation"`
		Limit      int    `json:"limit"`
	}
	if err := procitajUlaz("search_regulations", ulaz, &u); err != nil {
		return nil, err
	}
	if iz.Propisi == nil {
		return nil, errBezPropisa
	}
	adresa := ""
	if strings.TrimSpace(u.Regulation) != "" {
		var err error
		if adresa, err = iz.nadjiPropis(ctx, u.Regulation); err != nil {
			return nil, err
		}
	}
	rez, err := iz.Propisi.Trazi(ctx, u.Query, adresa)
	if err != nil {
		return nil, err
	}
	out := OdgovorPretragePropisa{Query: rez.Upit, TooShort: rez.Prekratko, Summary: rez.Sazetak, Total: rez.Ukupno,
		Explained: "Pogodak je u izvornom tekstu ili u izmjeni (in_amendment). Prije navoda pročitaj dio alatom " +
			"get_regulation_part: pročišćeni tekst može glasiti drukčije od isječka. Bez pogodaka toga u učitanim " +
			"propisima nema."}
	if rez.Prekratko {
		out.Explained = "Upit nema ni riječi od tri slova ni broja članka ili točke. Upiši duže riječi."
	}
	out.Results, out.Truncated = pogociPretrage(rez, granicaPogodaka(u.Limit))
	if !rez.Prekratko {
		out.Note = napomenaPraznog(out.Total, "probaj druge riječi ili broj članka")
	}
	return out, nil
}

// granicaPogodaka: zadano 20, najviše 50
func granicaPogodaka(n int) int {
	if n <= 0 {
		return zadanoPogodakaPropisa
	}
	return min(n, najvisePogodakaPropisa)
}

// pogociPretrage su pogoci svih propisa redom, do granice
func pogociPretrage(rez *service.RezultatPretrage, granica int) ([]PogodakPropisaJa, bool) {
	out := []PogodakPropisaJa{}
	for _, g := range rez.PoPropisu {
		for _, pg := range g.Pogoci {
			if len(out) == granica {
				return out, true
			}
			out = append(out, PogodakPropisaJa{Regulation: g.Naziv, Address: g.Adresa, Part: pg.Put,
				Snippet: isjecak(pg.Isjecak), InAmendment: pg.IzIzmjene, More: pg.Jos, Link: pg.Adresa,
				Exact: rez.Izravno != nil})
		}
	}
	return out, false
}

// isjecak spaja komade isječka u tekst
func isjecak(kk []propisi.KomadIsjecka) string {
	var b strings.Builder
	for _, k := range kk {
		b.WriteString(k.Tekst)
	}
	return strings.TrimSpace(b.String())
}

// danUpisa čita dan kao „2022-03-15” ili „15. 3. 2022.”; prazno ostaje
// prazno
func danUpisa(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t.Format(time.DateOnly), nil
	}
	bez := strings.TrimSuffix(strings.ReplaceAll(s, " ", ""), ".")
	if t, err := time.Parse("2.1.2006", bez); err == nil {
		return t.Format(time.DateOnly), nil
	}
	return "", upita("Dan „%s” nije datum. Pozovi ponovno s danom u obliku 2022-03-15.", s)
}
