package pomocnik

import (
	"context"
	"encoding/json"
	"strings"

	"gocop/internal/models"
	"gocop/internal/propisi"
	"gocop/internal/service"
)

// Koliko znakova teksta dijela get_regulation_part daje bez zadanog broja,
// najmanje i najviše
const (
	zadanoZnakovaPropisa   = 12000
	najmanjeZnakovaPropisa = 1000
	najviseZnakovaPropisa  = 40000
)

func alatGetRegulationPart(iz IzvoriPropisa) Alat {
	return Alat{
		Ime: "get_regulation_part",
		Opis: "Jedan dio propisa kao njegova stalna adresa u programu: članak, točka Plana, uvod, završetak, ili glava " +
			"i prilog s popisom dijelova pod njima. Daje cijeli tekst sa stavcima i nabrajanjem, stanje teksta " +
			"(izvorni ili pročišćeni s izdanjima NN), oznake uz dio („mijenjan NN 47/23”, „brisan NN 47/23”, " +
			"„iza njega dodan članak 97.a”) s odredbama izmjena, izmjene koje nisu unesene u tekst i poveznice. " +
			"Zadano je stanje kao na stranici: zadnji potvrđeni pročišćeni tekst koji već vrijedi. Po izboru " +
			"izvorni tekst, stanje po ključu izmjene ili tekst koji je vrijedio na dan.",
		Modul: Uvijek, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"regulation":{"type":"string","description":"adresa, naziv ili izdanje propisa, npr. zakon-o-vodama"},` +
			`"part":{"type":"string","description":"broj ili oznaka dijela, npr. članak 119, 97.a, XXIII., glava II., clanak-119"},` +
			`"state":{"type":"string","description":"izvorni ili ključ izmjene iz get_regulation_history (npr. nn-2023-47-808); zadano stanje kao na stranici"},` +
			`"date":{"type":"string","description":"tekst koji je vrijedio na dan, npr. 2022-03-15"},` +
			`"max_chars":{"type":"integer","minimum":1000,"maximum":40000,"description":"najviše znakova teksta (zadano 12000)"}},` +
			`"required":["regulation","part"],"additionalProperties":false}`),
		Izvedi: iz.getRegulationPart,
	}
}

// upitDijela je ulaz alata get_regulation_part
type upitDijela struct {
	Regulation string `json:"regulation"`
	Part       string `json:"part"`
	State      string `json:"state"`
	Date       string `json:"date"`
	MaxChars   int    `json:"max_chars"`
}

// granica je broj znakova teksta dijela
func (u upitDijela) granica() int {
	if u.MaxChars <= 0 {
		return zadanoZnakovaPropisa
	}
	return min(max(u.MaxChars, najmanjeZnakovaPropisa), najviseZnakovaPropisa)
}

// izbor je izbor stanja kao na stranici propisa
func (u upitDijela) izbor() (service.IzborStanja, error) {
	dan, err := danUpisa(u.Date)
	stanje := strings.ToLower(strings.TrimSpace(u.State))
	if stanje == "original" || stanje == "izvorni tekst" {
		stanje = service.StanjeIzvorni
	}
	return service.IzborStanja{Stanje: stanje, Dan: dan}, err
}

// OdgovorDijelaPropisa je odgovor alata get_regulation_part
type OdgovorDijelaPropisa struct {
	Regulation PropisUkratko  `json:"regulation"`
	Version    StanjeTekstaJa `json:"text_version"`
	Part       DioPropisaJa   `json:"part"`
	// Marks su oznake izmjena uz dio koje nisu unesene u prikazani tekst
	Marks []OznakaJa `json:"amendment_marks,omitempty"`
	// WholeText su zamjene riječi u cijelom propisu koje nisu unesene u tekst
	WholeText []OznakaJa         `json:"whole_text_marks,omitempty"`
	NotInText []IzmjenaUkratkoJa `json:"amendments_not_in_text,omitempty"`
	Below     []DioUkratkoJa     `json:"parts_below,omitempty"`
	Previous  *DioUkratkoJa      `json:"previous,omitempty"`
	Next      *DioUkratkoJa      `json:"next,omitempty"`
	Note      string             `json:"note,omitempty"`
	Explained string             `json:"how_to_read"`
}

// StanjeTekstaJa je stanje teksta koje odgovor pokazuje
type StanjeTekstaJa struct {
	Label        string `json:"label"`
	Consolidated bool   `json:"consolidated"`
	ValidFrom    string `json:"valid_from,omitempty"`
	ValidTo      string `json:"valid_to,omitempty"`
	Key          string `json:"key,omitempty"`
	DateMessage  string `json:"date_message,omitempty"`
	Official     string `json:"official_text,omitempty"`
}

// DioPropisaJa je dio s tekstom
type DioPropisaJa struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Title        string   `json:"title,omitempty"`
	Path         []string `json:"path,omitempty"`
	Text         string   `json:"text,omitempty"`
	Truncated    bool     `json:"truncated,omitempty"`
	Deleted      bool     `json:"deleted,omitempty"`
	DeletedIn    string   `json:"deleted_in,omitempty"`
	DeletedTitle bool     `json:"title_deleted,omitempty"`
	Link         string   `json:"link"`
}

// OznakaJa je oznaka izmjene uz dio ili za cijeli tekst
type OznakaJa struct {
	Label        string   `json:"label"`
	Kind         string   `json:"kind"`
	Amendment    string   `json:"amendment"`
	AmendmentNN  string   `json:"amendment_nn"`
	FromArticles string   `json:"from_articles,omitempty"`
	Provisions   []string `json:"provisions"`
	ValidFrom    string   `json:"in_force_from,omitempty"`
	Link         string   `json:"link"`
	NNLink       string   `json:"nn_link,omitempty"`
}

// IzmjenaUkratkoJa je izmjena propisa ukratko
type IzmjenaUkratkoJa struct {
	NN            string `json:"nn"`
	Name          string `json:"name"`
	InForceFrom   string `json:"in_force_from,omitempty"`
	NotYetInForce bool   `json:"not_yet_in_force,omitempty"`
	Link          string `json:"link"`
}

// DioUkratkoJa je dio propisa bez teksta
type DioUkratkoJa struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
}

func (iz IzvoriPropisa) getRegulationPart(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitDijela
	if err := procitajUlaz("get_regulation_part", ulaz, &u); err != nil {
		return nil, err
	}
	izbor, err := u.izbor()
	if err != nil {
		return nil, err
	}
	adresa, err := iz.nadjiPropis(ctx, u.Regulation)
	if err != nil {
		return nil, err
	}
	st, err := iz.Propisi.PropisUStanju(ctx, adresa, izbor)
	if err != nil {
		return nil, err
	}
	oznaka, err := oznakaDijela(st.Propis.Dijelovi, u.Part)
	if err != nil {
		return nil, upitaZbog(ErrNepoznatDio, "Dijela „%s” nema u propisu %s. Nađi ga alatom search_regulations (query: riječi ili broj članka), pa pozovi ponovno s dijelom iz rezultata.", u.Part, st.Propis.Naziv)
	}
	sd, err := iz.Propisi.DioUStanju(ctx, adresa, oznaka, izbor)
	if err != nil {
		return nil, err
	}
	return odgovorDijela(sd, izbor, u.granica()), nil
}

// oznakaDijela nalazi dio po oznaci („clanak-119”), broju članka ili točke
// kao u pretrazi („članak 119”, „119.”, „XXIII.”, „t. 23”) ili po imenu
// dijela („Glava II.”, „Prilog 1.”)
func oznakaDijela(dijelovi []models.DioPropisa, upit string) (string, error) {
	upit = strings.TrimSpace(upit)
	ima := func(o string) bool {
		for _, d := range dijelovi {
			if d.Oznaka == o {
				return true
			}
		}
		return false
	}
	if ima(upit) {
		return upit, nil
	}
	if u := propisi.RastaviUpit(upit); u.Tocka+u.Clanak != "" && ima(u.Tocka+u.Clanak) {
		return u.Tocka + u.Clanak, nil
	}
	q := strings.TrimSuffix(svediNaziv(upit), ".")
	for _, d := range dijelovi {
		if strings.TrimSuffix(svediNaziv(d.Naziv()), ".") == q {
			return d.Oznaka, nil
		}
	}
	return "", ErrNepoznatDio
}

// odgovorDijela slaže odgovor iz stranice dijela
func odgovorDijela(sd *service.StranicaDijela, izbor service.IzborStanja, granica int) OdgovorDijelaPropisa {
	p := sd.Propis
	out := OdgovorDijelaPropisa{Regulation: propisUkratko(p.Naziv, p.Adresa, p.Izdanje(), p.NN), Version: inacica(sd.Stanje, p),
		Part: dioJa(sd.Dio, sd.Put, granica),
		Explained: "Tekst u part.text navodi se doslovno, uz propis, dio i stanje teksta (text_version.label). " +
			"amendment_marks su izmjene uz ovaj dio koje NISU unesene u prikazani tekst; reci ih prije navoda. " +
			"in_force_from znači da izmjena još ne vrijedi. Brisan dio (part.deleted) ne navodi se kao važeći. " +
			"whole_text_marks su zamjene riječi u cijelom propisu koje nisu unesene u tekst."}
	for _, o := range sd.Dio.Oznake {
		out.Marks = append(out.Marks, oznakaJa(o))
	}
	for _, o := range sd.CijeliTekst {
		out.WholeText = append(out.WholeText, oznakaJa(o))
	}
	out.NotInText, out.Note = neunesene(sd.Stanje, izbor)
	for _, d := range sd.Djeca {
		out.Below = append(out.Below, dioUkratko(d.DioPropisa))
	}
	out.Previous, out.Next = susjedJa(sd.Prethodni), susjedJa(sd.Sljedeci)
	return out
}

// neunesene su izmjene koje nisu u prikazanom tekstu, i napomena kad
// izabrano stanje nije potvrđeno pa je prikazano zadano
func neunesene(ps *service.PrikazStanja, izbor service.IzborStanja) ([]IzmjenaUkratkoJa, string) {
	if ps == nil {
		return nil, ""
	}
	var out []IzmjenaUkratkoJa
	for _, iz := range ps.NeUnesene {
		out = append(out, IzmjenaUkratkoJa{NN: iz.NN.Kratko(), Name: iz.Naziv, InForceFrom: iz.Stupila,
			NotYetInForce: iz.JosNeVrijedi, Link: iz.Poveznica})
	}
	if izbor.Stanje == "" || izbor.Dan != "" || ps.Odabrano.Kljuc == izbor.Stanje {
		return out, ""
	}
	return out, "Stanje „" + izbor.Stanje + "” nije potvrđeno ili ga nema. Prikazano je stanje " + ps.Odabrano.Natpis + "."
}

// susjedJa je prethodni ili sljedeći dio; nil kad ga nema
func susjedJa(d *models.DioPropisa) *DioUkratkoJa {
	if d == nil {
		return nil
	}
	out := dioUkratko(*d)
	return &out
}

// inacica je stanje teksta: bez izmjena izvorni tekst, inače izabrano
// stanje s datumima
func inacica(ps *service.PrikazStanja, p *models.Propis) StanjeTekstaJa {
	if ps == nil {
		return StanjeTekstaJa{Label: izvorniTekst(p) + " (propis nema učitanih izmjena)"}
	}
	o := ps.Odabrano
	in := StanjeTekstaJa{Label: izvorniTekst(p), Consolidated: ps.Procisceno, ValidFrom: o.Od, ValidTo: o.Do, Key: o.Kljuc,
		DateMessage: ps.DanPoruka}
	if ps.Procisceno {
		in.Label = "pročišćeni tekst " + o.Natpis
		in.Official = napomenaSluzbeni
		if !p.NN.UNN() {
			in.Label = "pročišćeni tekst (" + o.Natpis + ")"
		}
	}
	return in
}

// izvorniTekst: „izvorni tekst NN 12/26” ili, za akt izvan Narodnih
// novina, „izvorni tekst (gdje je objavljen)”
func izvorniTekst(p *models.Propis) string {
	if p.NN.UNN() {
		return "izvorni tekst " + p.NN.Kratko()
	}
	return "izvorni tekst (" + p.IzvanNN + ")"
}

func dioJa(d service.DioNaStranici, put []models.DioPropisa, granica int) DioPropisaJa {
	out := DioPropisaJa{ID: d.Oznaka, Name: d.Naziv(), Title: d.Naslov, Deleted: d.Brisan(), DeletedIn: d.BrisanU,
		DeletedTitle: d.BrisanNaslov(), Link: d.Poveznica}
	if d.Cjelina() && d.Naslov == d.Naziv() {
		out.Title = ""
	}
	for _, c := range put {
		out.Path = append(out.Path, nazivSNaslovom(c))
	}
	tekst := tekstDijela(d.DioPropisa)
	if len([]rune(tekst)) > granica {
		tekst, out.Truncated = skratiNa(tekst, granica), true
	}
	out.Text = tekst
	return out
}

// nazivSNaslovom: „Glava II. ČUVANJE”; glava bez broja je samo naslov
func nazivSNaslovom(d models.DioPropisa) string {
	n := d.Naziv()
	if d.Naslov != "" && d.Naslov != n {
		n += " " + d.Naslov
	}
	return n
}

func dioUkratko(d models.DioPropisa) DioUkratkoJa {
	out := DioUkratkoJa{ID: d.Oznaka, Name: d.Naziv(), Title: d.Naslov}
	if out.Title == out.Name {
		out.Title = ""
	}
	return out
}

func oznakaJa(o service.OznakaIzmjene) OznakaJa {
	out := OznakaJa{Label: o.Natpis, Kind: o.Vrsta, Amendment: o.Naziv, AmendmentNN: o.IzmjenaNN.Kratko(),
		FromArticles: o.IzClanka, ValidFrom: o.VrijediOd, Link: o.Poveznica, NNLink: o.PoveznicaNN, Provisions: []string{}}
	for _, od := range o.Odredbe {
		tekst := od.Tekst
		if len(od.Blok) > 0 {
			tekst += "\n" + strings.Join(od.Blok, "\n")
		}
		out.Provisions = append(out.Provisions, tekst)
	}
	return out
}

// tekstDijela je tekst dijela kako stoji na stranici: stavci s oznakom,
// nabrajanje uvučeno po razinama, rečenica iza nabrajanja i tablica redak
// po redak (ćelije odvojene s „ | ”). Naslov iznad članka je zasebno.
func tekstDijela(d models.DioPropisa) string {
	var redci []string
	dodaj := func(uvlaka int, oznaka, tekst string) {
		if r := strings.TrimSpace(oznaka + " " + tekst); r != "" {
			redci = append(redci, strings.Repeat("  ", uvlaka)+r)
		}
	}
	for _, s := range d.Stavci {
		dodaj(0, s.Oznaka, s.Tekst)
		tockeTeksta(s.Tocke, 1, dodaj)
		dodaj(0, "", s.Nastavak)
		if s.Tablica == nil {
			continue
		}
		for _, r := range s.Tablica.Retci {
			celije := make([]string, len(r))
			for i, c := range r {
				celije[i] = strings.TrimSpace(c.Tekst)
			}
			dodaj(0, "", strings.Join(celije, " | "))
		}
	}
	return strings.Join(redci, "\n")
}

func tockeTeksta(tocke []models.TockaPropisa, uvlaka int, dodaj func(int, string, string)) {
	for _, t := range tocke {
		oznaka := t.Oznaka
		if oznaka == "" && t.Vrsta == models.TockaPodstavak {
			oznaka = "–"
		}
		dodaj(uvlaka, oznaka, t.Tekst)
		tockeTeksta(t.Tocke, uvlaka+1, dodaj)
	}
}
