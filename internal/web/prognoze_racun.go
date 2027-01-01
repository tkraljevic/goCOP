package web

// Stranica „Slaganje računa” (plan uređivanja modela, PR 4, drugi ekran; crtež
// 13b · Prognoze · uređivanje modela, „2 · Slaganje računa”): letve vodotoka
// redom i, za odabranu, njezin račun: vodostaj ili protok, ulazi, rezerve i
// razine vode. Što je složeno vide svi prijavljeni. Nacrt sprema i odbacuje
// globalni administrator, svojim očima, na računalu koje izdaje prognozu.
// Nacrt ostaje na tom računalu i prognozu ne mijenja. Pripremi namjesti račun
// iz arhive kao posao i u nacrt upiše brojeve po razini; uz razinu se zatim
// upisuje ručno kašnjenje ili se razina isključi. Probaj mjeri pripremljeni račun
// unatrag i po dosegu kaže je li pouzdaniji od zadnjeg mjerenja. Primijeni upiše probani
// račun kao model letve, uz obavezan razlog; od tada ga izdanje računa i model
// putuje razmjenom. Ukloni briše model.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/poslovi"
	"gocop/internal/prognoza"
)

// UrednikModela sprema nacrte u bazu prognoza. Daje ga poslužitelj, jer on drži
// bazu otvorenu za pisanje; stranica bez njega samo čita.
type UrednikModela interface {
	// Izdaje kaže izdaje li ovo računalo prognozu: samo se na njemu slaže model.
	Izdaje() bool
	SpremiNacrt(n prognoza.NacrtLetve) error
	ObrisiNacrt(letva string) error
	// PripremiNacrt namjesti račun iz spremljenog nacrta; traje, pa ide kao posao.
	PripremiNacrt(letva string, p *poslovi.Posao) error
	// ProbajNacrt mjeri pripremljeni račun unatrag; traje, pa ide kao posao.
	ProbajNacrt(letva string, p *poslovi.Posao) error
	// PrimijeniNacrt upiše probani račun iz nacrta kao model letve; razlog je obavezan.
	PrimijeniNacrt(letva, tko, razlog string) error
	// UkloniModel briše primijenjeni model letve.
	UkloniModel(letva string) error
	// VratiPrethodni vraća prethodni model letve umjesto sadašnjeg; razlog je obavezan.
	VratiPrethodni(letva, tko, razlog string) error
}

// Načini zadavanja razina u obrascu.
const (
	razineZadane  = "zadano"
	razinePostoci = "postoci"
	razineGranice = "granice"
)

// Koliko ulaza i rezervi obrazac nudi. Drugi ulaz služi kad vodu diže i uspor
// rijeke u koju se vodotok ulijeva.
const (
	najviseUlazaObrasca   = 2
	najviseRezerviObrasca = 2
	// najviseRezerviLanca je koliko rezervi obrazac pokazuje letvi glavnog
	// lanca; ondje rezerva smije imati i dva ulaza.
	najviseRezerviLanca   = 4
	najviseSlivovaObrasca = 2
)

var (
	oznakaNacrt             = StanjeModela{"Nacrt", "pozor"}
	oznakaModel             = StanjeModela{"Model", "dobro"}
	oznakaULancu            = StanjeModela{"Glavni lanac", ""}
	oznakaBezRac            = StanjeModela{"Još nema račun", ""}
	porukaULancu            = "Račun ove letve ugrađen je u program i ovdje se ne mijenja. Druge letve smiju se računati iz nje."
	porukaNeIzdaje          = "Model se slaže na računalu koje izdaje prognozu. Ovdje se vidi što je složeno."
	porukaNijeAdmin         = "Model mijenja globalni administrator."
	porukaTudjeOci          = "Model se ne mijenja tuđim očima. Vrati se sebi pa pokušaj ponovno."
	porukaRacuniNeprocitani = "Računi prognoze trenutačno se ne daju pročitati. Pokušaj ponovno."
)

// LetvaRacuna je redak popisa „Letve redom”.
type LetvaRacuna struct {
	Kod, Ime, URL, Opis string
	Odabrana            bool
	Stanje              StanjeModela
}

// IzborLetve je jedna letva u izboru ulaza ili rezerve.
type IzborLetve struct{ Kod, Ime string }

// SkupinaIzbora su letve jedne vode u izboru.
type SkupinaIzbora struct {
	Voda  string
	Letve []IzborLetve
}

// ObrazacRacuna je račun odabrane letve, kako stoji u obrascu.
type ObrazacRacuna struct {
	Kod, Ime string
	Stanje   StanjeModela
	// Dnevni kaže da letva računa dnevnim modelom s kišom, a ne satnim računom;
	// Slivovi su tada međuslivovi čija kiša ulazi (uvijek najviseSlivovaObrasca polja).
	Dnevni   bool
	Slivovi  []string
	Velicina string
	Ulazi    []string // uvijek najviseUlazaObrasca polja; prvi je obavezan
	// Rezerve su uvijek najviseRezerviObrasca redaka, a letvi glavnog lanca
	// najviseRezerviLanca; prazan redak je „bez rezerve”.
	Rezerve []RezervaObrasca
	// Glavna kaže da je letva u glavnom lancu: veličina joj se ne mijenja, nema
	// dnevnog modela ni ručnog nagiba, a rezerva smije imati dva ulaza.
	Glavna      bool
	NacinRazina string
	Razine      string // granice između razina, odvojene zarezom
	Tko, Kad    string // tko je i kad spremio nacrt
	// RucniNagib i RucnoKasnjenje su račun bez dosta arhive: upisani nagib i jedno
	// kašnjenje za cijeli račun. Prazno kad se račun namješta iz arhive.
	RucniNagib, RucnoKasnjenje string
	// Pripremljen je kad je priprema dala brojeve; prazno dok nacrt nije pripremljen.
	Pripremljen string
	Doseg       int
	Ucenje      string
	Napomene    []string
	Redci       []RazinaRacuna
	Proba       *ProbaRacuna // što je proba izmjerila; nil dok račun nije proban
	// ImaModel kaže da letva ima primijenjen model; Promjene su tko ga je, kad i
	// zašto mijenjao, od najnovije.
	ImaModel bool
	Promjene []prognoza.PromjenaLetve
	// ImaPrethodni kaže da model čuva prethodnu inačicu na koju se može vratiti.
	ImaPrethodni bool
	// Zakljucano kaže zašto se račun ove letve ovdje ne slaže; prazno kad se slaže.
	Zakljucano string
}

// RezervaObrasca je jedna rezerva u obrascu: prvi i, na glavnom lancu, drugi ulaz.
type RezervaObrasca struct{ Prvi, Drugi string }

// RazinaRacuna je redak tablice razina: što je priprema dala i što se uz razinu
// upisuje ručno.
type RazinaRacuna struct {
	Broj      int    // redni broj razine, od 1
	Granica   string // „do 40”, „40–90”, „iznad 150”
	Kasnjenje string // po ulazu, npr. „9 h + 30 h”
	Rucno     string // ručno upisano kašnjenje, prazno kad ga nema
	Prozor    string
	Slaganje  string
	Sati      int
	Racuna    bool // razina izdaje prognozu
	BezRacuna bool // priprema joj nije dala račun: premalo sati
}

// ProbaRacuna je ishod probe na stranici.
type ProbaRacuna struct {
	Kad, Razdoblje string
	Jedinica       string
	Dosezi         []DosegProbe
	Natpisi        []string
	// Losijih je na koliko je dosega zadnje mjerenje pouzdanije od računa.
	Losijih int
	// Dnevna kaže da je proban dnevni model: redci su dani, a ne dosezi u satima.
	Dnevna bool
	// Lanac kaže da je probana letva glavnog lanca: uz račun s izmjenom stoji i
	// račun sadašnjim modelom, a Nizvodno su letve kojima se promašaj promijenio.
	Lanac    bool
	Nizvodno []RedNizvodno
	// LosijihNizvodno je na koliko je letvi nizvodno promašaj s izmjenom veći.
	LosijihNizvodno int
	// Valovi su dnevni model sada i s izmjenom na velikim valovima; nil kad ih nema.
	Valovi *ValoviProbe
}

// ValoviProbe je proba dnevnog modela na velikim valovima, za stranicu.
type ValoviProbe struct {
	Od     string
	Valova int
	Prag   string
	Redovi []RedValova
}

// RedValova je jedna mjera probe na valovima, sada i s izmjenom.
type RedValova struct {
	Mjera, Sada, SIzmjenom string
}

// RedNizvodno je promašaj jedne letve nizvodno na jednom dosegu, sada i s izmjenom.
type RedNizvodno struct {
	Kod, Ime        string
	Doseg           int
	Sada, SIzmjenom string
	Jedinica        string
	Losije          bool
}

// DosegProbe je redak tablice probe: promašaj računa i promašaj kad se kao
// prognoza uzme zadnje mjerenje (BezModela).
type DosegProbe struct {
	Dan              int // dan unaprijed u probi dnevnog modela; 0 uz satni račun
	Doseg            int
	Racun, BezModela string
	Slucaja          int
	Ocjena           StanjeModela
	Sada             string // promašaj sadašnjim modelom, uz probu letve glavnog lanca
}

// RacunPrognozePageData je stranica „Slaganje računa”.
type RacunPrognozePageData struct {
	PrognozePageData
	Sektor  SektorPrognoze
	Vodotok VodotokPrognoze
	Natrag  string
	Letve   []LetvaRacuna
	Obrazac *ObrazacRacuna
	Ulazi   []SkupinaIzbora
	// SliviIzbora su međuslivovi registra koji se mogu izabrati za kišu.
	SliviIzbora []IzborLetve
	// KisomjeriIzbora su stvarni kišomjeri čija se kiša može izabrati umjesto
	// kiše međusliva ili uz nju.
	KisomjeriIzbora []IzborLetve
	// Dnevni je obrazac dnevnog modela odabrane letve; nil kad letva nije cilj
	// dnevnog modela Drave i Dunava.
	Dnevni            *ObrazacDnevnog
	RacuniNeprocitani bool
	SmijeUrediti      bool
	ZastoNe           string
}

// IzborSOdabranim je izbor letvi s onom koja je u polju već odabrana.
type IzborSOdabranim struct {
	Skupine []SkupinaIzbora
	Odabran string
}

// IzborZa daje izbor letvi za jedno polje obrasca.
func (d RacunPrognozePageData) IzborZa(odabran string) IzborSOdabranim {
	return IzborSOdabranim{Skupine: d.Ulazi, Odabran: odabran}
}

// racuniModela je ono što stranica zna o računima letvi.
type racuniModela struct {
	nacrti      map[string]prognoza.NacrtLetve
	zapisi      map[string]prognoza.ZapisLetve
	glavni      map[string]bool
	neprocitano bool
}

// SetUrednikModela daje stranici spremanje nacrta i njezin predložak.
func (h *PrognozeHandler) SetUrednikModela(u UrednikModela, t *template.Template) {
	h.urednik, h.racunTmpl = u, t
}

// adresaRacuna je adresa letve na stranici slaganja računa.
func adresaRacuna(sektor, vodotok, letva string) string {
	q := url.Values{"sektor": {sektor}, "vodotok": {vodotok}}
	if letva != "" {
		q.Set("letva", letva)
	}
	return "/prognoze/model/racun?" + q.Encode()
}

// ShowRacun je stranica „Slaganje računa” (/prognoze/model/racun?sektor=&vodotok=&letva=).
func (h *PrognozeHandler) ShowRacun(w http.ResponseWriter, r *http.Request) {
	if h.racunTmpl == nil {
		http.NotFound(w, r)
		return
	}
	postaje := h.postaje(r.Context())
	q := r.URL.Query()
	sektor, vodotok, ima := nadjiVodotok(h.skupineModela(r, postaje), q.Get("sektor"), q.Get("vodotok"))
	if !ima {
		http.Redirect(w, r, "/prognoze/model", http.StatusSeeOther)
		return
	}
	data := RacunPrognozePageData{PrognozePageData: h.zaglavlje(r), Sektor: sektor, Vodotok: vodotok,
		Natrag: adresaModela(sektor.ID, vodotok.Oznaka)}
	racuni := h.racuniModela()
	data.RacuniNeprocitani = racuni.neprocitano
	odabrana := odabranaLetva(vodotok.Letve, q.Get("letva"))
	for _, kod := range vodotok.Letve {
		data.Letve = append(data.Letve, LetvaRacuna{Kod: kod, Ime: imeLetve(postaje, kod), Odabrana: kod == odabrana,
			URL: adresaRacuna(sektor.ID, vodotok.Oznaka, kod), Stanje: racuni.stanje(kod), Opis: racuni.opis(kod, postaje)})
	}
	if odabrana != "" {
		h.popuniObrazacRacuna(r, &data, racuni, postaje, odabrana, vodotok.Ime)
	}
	data.SmijeUrediti, data.ZastoNe = h.smijeUreditiModel(r)
	if racuni.neprocitano {
		data.SmijeUrediti, data.ZastoNe = false, porukaRacuniNeprocitani
	}
	if err := h.racunTmpl.ExecuteTemplate(w, "prognoze_racun.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// popuniObrazacRacuna puni odabranu letvu za stranicu „Slaganje računa”; kad se
// računi ne daju pročitati, zaključava obrazac i ne nudi dnevni model.
func (h *PrognozeHandler) popuniObrazacRacuna(r *http.Request, data *RacunPrognozePageData, racuni racuniModela,
	postaje map[string]models.Station, odabrana, vodotok string) {
	if racuni.neprocitano {
		data.Obrazac = &ObrazacRacuna{Kod: odabrana, Ime: imeLetve(postaje, odabrana), Zakljucano: porukaRacuniNeprocitani}
		return
	}
	o := racuni.obrazac(odabrana, imeLetve(postaje, odabrana))
	o.Proba.imenuj(postaje)
	data.Obrazac = &o
	data.Ulazi = izborUlaza(postaje, odabrana, vodotok)
	data.SliviIzbora = h.sliviIzbora(r.Context())
	data.KisomjeriIzbora = h.kisomjeriIzbora(r.Context())
	data.Dnevni = h.obrazacDnevnog(odabrana, postaje, data.SliviIzbora)
}

// SetSlivovi daje stranici popis međuslivova registra, za izbor kiše.
func (h *PrognozeHandler) SetSlivovi(f func(context.Context) []models.Sliv) { h.slivoviRegistra = f }

// SetKisomjeriModela daje stranici stvarne kišomjere registra, za izbor kiše
// jednog kišomjera.
func (h *PrognozeHandler) SetKisomjeriModela(f func(context.Context) []models.Kisomjer) {
	h.kisomjeriRegistra = f
}

// kisomjeriIzbora su stvarni kišomjeri koje dnevni model smije uzeti: aktivni
// i upisani u međusliv, jer iz njega dolazi kiša idućih dana.
func (h *PrognozeHandler) kisomjeriIzbora(ctx context.Context) []IzborLetve {
	if h.kisomjeriRegistra == nil {
		return nil
	}
	var out []IzborLetve
	for _, k := range h.kisomjeriRegistra(ctx) {
		if k.JeStvarni() && k.Aktivan && k.Sliv != "" {
			out = append(out, IzborLetve{Kod: prognoza.KisaKisomjera(k.Code), Ime: k.Naziv + " · sliv " + k.Sliv})
		}
	}
	slices.SortFunc(out, func(a, b IzborLetve) int { return strings.Compare(a.Ime, b.Ime) })
	return out
}

// sliviIzbora su međuslivovi registra po oznaci, s nazivom.
func (h *PrognozeHandler) sliviIzbora(ctx context.Context) []IzborLetve {
	if h.slivoviRegistra == nil {
		return nil
	}
	var out []IzborLetve
	for _, s := range h.slivoviRegistra(ctx) {
		out = append(out, IzborLetve{Kod: s.Oznaka, Ime: s.Oznaka + " · " + s.Naziv})
	}
	return out
}

// nadjiVodotok traži vodotok sektora po oznakama iz adrese.
func nadjiVodotok(skupine []SektorPrognoze, sektor, vodotok string) (SektorPrognoze, VodotokPrognoze, bool) {
	for _, s := range skupine {
		if s.ID != strings.TrimSpace(sektor) {
			continue
		}
		for _, v := range s.Vodotoci {
			if v.Oznaka == strings.TrimSpace(vodotok) {
				return s, v, true
			}
		}
	}
	return SektorPrognoze{}, VodotokPrognoze{}, false
}

// odabranaLetva je tražena letva ako je na vodotoku, inače prva.
func odabranaLetva(letve []string, trazena string) string {
	if slices.Contains(letve, trazena) {
		return trazena
	}
	if len(letve) > 0 {
		return letve[0]
	}
	return ""
}

// imeLetve je ime iz registra, a šifra kad letve u registru nema.
func imeLetve(postaje map[string]models.Station, kod string) string {
	if st, ima := postaje[kod]; ima && st.Name != "" {
		return st.Name
	}
	return kod
}

// ucitajNacrtIZapis čita nacrte i zapise modela te greške bilježi u dnevnik.
func (h *PrognozeHandler) ucitajNacrtIZapis(c *CitacPrognoza, rm *racuniModela) {
	var err error
	if rm.nacrti, err = c.NacrtiModela(); err != nil {
		h.greske.zapisi(time.Now(), "nacrti modela", "prognoze, račun: čitanje nacrta modela: %v", err)
		rm.neprocitano = true
	}
	if rm.zapisi, err = c.ZapisiModela(); err != nil {
		h.greske.zapisi(time.Now(), "zapisi modela", "prognoze, račun: čitanje zapisa modela: %v", err)
		rm.neprocitano = true
	}
	if _, err = c.DnevniNacrti(); err != nil {
		h.greske.zapisi(time.Now(), "dnevni nacrti", "prognoze, račun: čitanje dnevnih nacrta: %v", err)
		rm.neprocitano = true
	}
}

// racuniModela čita nacrte, zapise i letve glavnog lanca iz baze prognoza.
// Kad se baza ne da pročitati, označava neprocitano i bilježi grešku u dnevnik.
func (h *PrognozeHandler) racuniModela() racuniModela {
	rm := racuniModela{glavni: map[string]bool{}}
	if h.citac == nil {
		return rm
	}
	c := h.citac()
	if c == nil {
		return rm
	}
	h.ucitajNacrtIZapis(c, &rm)
	pojasi, _, neprocitano := h.ucitajNamjesteno(c)
	if neprocitano {
		rm.neprocitano = true
	}
	for letva := range pojasi {
		rm.glavni[letva] = true
	}
	return rm
}

// definicija je račun letve koji stranica pokazuje: nacrt, pa primijenjeni model.
// Kad se baza nije dala pročitati, vraća prazno stanje bez oznake „nema račun”.
func (rm racuniModela) definicija(kod string) (prognoza.ZapisLetve, StanjeModela) {
	if rm.neprocitano {
		return prognoza.ZapisLetve{}, StanjeModela{}
	}
	if n, ima := rm.nacrti[kod]; ima {
		return n.Zapis, oznakaNacrt
	}
	if z, ima := rm.zapisi[kod]; ima {
		return zapisZaPrikaz(kod, z), oznakaModel
	}
	if z, ima := prognoza.ZapisIzLanca(kod); ima {
		return z, oznakaULancu
	}
	if rm.glavni[kod] {
		return prognoza.ZapisLetve{}, oznakaULancu
	}
	return prognoza.ZapisLetve{}, oznakaBezRac
}

// zapisZaPrikaz za letvu glavnog lanca koja u modelu nosi samo dnevni blok
// vraća njezin satni račun iz programa, a ostale zapise ostavlja kakvi jesu.
func zapisZaPrikaz(kod string, z prognoza.ZapisLetve) prognoza.ZapisLetve {
	if z.Metoda == prognoza.MetodaDnevni {
		if lanac, uLancu := prognoza.ZapisIzLanca(kod); uLancu {
			return lanac
		}
	}
	return z
}

// imaPrethodniModel javlja može li stranica za ovaj redak ponuditi povratak na
// prethodnu inačicu; za letvu glavnog lanca to vrijedi samo kad ima satni račun.
func imaPrethodniModel(model prognoza.ZapisLetve, glavna bool) bool {
	return prognoza.ImaPrethodniZapis(model) && (!glavna || model.Metoda == prognoza.MetodaLanac)
}

func (rm racuniModela) stanje(kod string) StanjeModela {
	_, s := rm.definicija(kod)
	return s
}

// opis je redak ispod imena letve na popisu: veličina, ulaz i rezerve.
func (rm racuniModela) opis(kod string, postaje map[string]models.Station) string {
	z, s := rm.definicija(kod)
	if s == oznakaULancu && len(z.Racun.Ulazi) == 0 {
		return "račun stoji u programu"
	}
	imena := func(kodovi []string) string {
		out := make([]string, 0, len(kodovi))
		for _, k := range kodovi {
			out = append(out, imeLetve(postaje, k))
		}
		return strings.Join(out, " + ")
	}
	if d, err := z.DnevniBlok(); err == nil && z.Metoda == prognoza.MetodaDnevni {
		return opisDnevnogRacuna(d, imena)
	}
	if len(z.Racun.Ulazi) == 0 {
		return ""
	}
	dijelovi := []string{z.Velicina, "ulaz: " + imena(z.Racun.Ulazi)}
	for _, r := range z.Racun.Rezerve {
		dijelovi = append(dijelovi, "rezerva: "+imena(r))
	}
	return strings.Join(dijelovi, " · ")
}

// popuniIzNacrta upisuje u obrazac tko je i kad spremio nacrt te što su priprema i
// proba dale; vraća granice razina iz pripreme. Letva bez nacrta ne mijenja ništa.
func (o *ObrazacRacuna) popuniIzNacrta(n prognoza.NacrtLetve, velicina string) []float64 {
	o.Tko, o.Kad = n.Tko, n.Kad
	o.Proba = probaRacuna(n.Proba, velicina)
	p := n.Priprema
	if p == nil {
		return nil
	}
	o.Pripremljen, o.Napomene, o.Ucenje = p.Kad, p.Napomene, opisUcenja(p.Ucenje, velicina)
	return p.Cvorovi
}

// opisDnevnogRacuna je redak ispod imena letve s dnevnim modelom.
func opisDnevnogRacuna(d prognoza.DnevniLetve, imena func([]string) string) string {
	dijelovi := []string{"dnevni model"}
	if len(d.Ulazi) > 0 {
		dijelovi = append(dijelovi, "ulaz: "+imena(d.Ulazi))
	}
	var slivovi, kisomjeri []string
	for _, sl := range d.Slivovi {
		if sifra, je := prognoza.KisomjerIzSliva(sl); je {
			kisomjeri = append(kisomjeri, sifra)
		} else {
			slivovi = append(slivovi, sl)
		}
	}
	if len(slivovi) > 0 {
		dijelovi = append(dijelovi, "kiša sliva "+strings.Join(slivovi, ", "))
	}
	if len(kisomjeri) > 0 {
		dijelovi = append(dijelovi, "kišomjer "+strings.Join(kisomjeri, ", "))
	}
	return strings.Join(dijelovi, " · ")
}

// obrazac slaže polja obrasca iz računa letve; letva bez računa dobiva prazan
// obrazac u vodostaju i sa zadanim razinama.
func (rm racuniModela) obrazac(kod, ime string) ObrazacRacuna {
	z, s := rm.definicija(kod)
	o := ObrazacRacuna{Kod: kod, Ime: ime, Stanje: s, Velicina: "vodostaj", NacinRazina: razineZadane,
		Ulazi: make([]string, najviseUlazaObrasca), Rezerve: make([]RezervaObrasca, najviseRezerviObrasca),
		Slivovi: make([]string, najviseSlivovaObrasca), Glavna: prognoza.GlavnaLetva(kod)}
	if o.Glavna {
		o.Rezerve = make([]RezervaObrasca, najviseRezerviLanca)
	}
	if s == oznakaULancu && !o.Glavna {
		o.Zakljucano = porukaULancu
		return o
	}
	if model, ima := rm.zapisi[kod]; ima {
		o.ImaModel, o.Promjene, o.ImaPrethodni = true, slices.Clone(model.Promjene), imaPrethodniModel(model, o.Glavna)
		slices.Reverse(o.Promjene)
	}
	cvorovi := o.popuniIzNacrta(rm.nacrti[kod], z.Velicina)
	if d, err := z.DnevniBlok(); err == nil && z.Metoda == prognoza.MetodaDnevni {
		o.Dnevni = true
		copy(o.Ulazi, d.Ulazi)
		copy(o.Slivovi, d.Slivovi)
		return o
	}
	if len(z.Racun.Ulazi) == 0 {
		return o
	}
	o.Doseg, o.Redci = z.Racun.Doseg, razineRacuna(z, cvorovi)
	o.Velicina = z.Velicina
	copy(o.Ulazi, z.Racun.Ulazi)
	for i, r := range z.Racun.Rezerve {
		if i < len(o.Rezerve) {
			o.Rezerve[i] = rezervaUObrascu(r)
		}
	}
	o.NacinRazina, o.Razine = razineUObrascu(z.Racun.Razine)
	o.RucniNagib, o.RucnoKasnjenje = rucniRacunUObrascu(z.Racun.Rucno)
	return o
}

// rezervaUObrascu su prva dva ulaza rezerve.
func rezervaUObrascu(ulazi []string) RezervaObrasca {
	var r RezervaObrasca
	if len(ulazi) > 0 {
		r.Prvi = ulazi[0]
	}
	if len(ulazi) > 1 {
		r.Drugi = ulazi[1]
	}
	return r
}

// rucniRacunUObrascu su nagib i kašnjenje računa bez dosta arhive, kako ih obrazac
// pokazuje; prazno kad nagib nije upisan.
func rucniRacunUObrascu(r prognoza.RucnoLetve) (nagib, kasnjenje string) {
	if r.Nagib == nil {
		return "", ""
	}
	if len(r.Kasnjenje) > 0 {
		kasnjenje = strconv.Itoa(r.Kasnjenje[0].Sati)
	}
	return strings.Replace(strconv.FormatFloat(*r.Nagib, 'f', -1, 64), ".", ",", 1), kasnjenje
}

// jedinicaRacuna je jedinica veličine u kojoj račun radi.
func jedinicaRacuna(velicina string) string {
	if velicina == "protok" {
		return "m³/s"
	}
	return "cm"
}

// opisUcenja kaže na kojoj je vodi i na koliko sati račun učio.
func opisUcenja(u prognoza.UcenjeRacuna, velicina string) string {
	if u.Sati == 0 {
		return ""
	}
	return fmt.Sprintf("Račun je učio na %s sati, na vodi od %.0f do %.0f %s.", brojHR(u.Sati), u.Od, u.Do, jedinicaRacuna(velicina))
}

// probaRacuna slaže ishod probe za stranicu; nil kad račun nije proban.
func probaRacuna(p *prognoza.ProbaNacrta, velicina string) *ProbaRacuna {
	if p == nil {
		return nil
	}
	out := &ProbaRacuna{Kad: p.Kad, Jedinica: jedinicaRacuna(velicina), Natpisi: p.Natpisi}
	if len(p.Razdoblje) == 2 {
		out.Razdoblje = datumHR(p.Razdoblje[0]) + " – " + datumHR(p.Razdoblje[1])
	}
	for _, d := range p.Dani {
		r := DosegProbe{Dan: d.Dan, Slucaja: d.Slucaja, Ocjena: oznakaOcjene(d.Stanje), Racun: "—", BezModela: "—"}
		if d.Stanje != prognoza.MjeraNijeProvjereno {
			r.Racun, r.BezModela = decimalaHR(d.Promasaj), decimalaHR(d.BezModela)
		}
		if d.Stanje == prognoza.MjeraLosije {
			out.Losijih++
		}
		out.Dosezi, out.Dnevna = append(out.Dosezi, r), true
	}
	for _, d := range p.Dosezi {
		r := DosegProbe{Doseg: d.Doseg, Slucaja: d.Slucaja, Ocjena: oznakaOcjene(d.Stanje), Racun: "—", BezModela: "—"}
		if d.Stanje != prognoza.MjeraNijeProvjereno {
			r.Racun, r.BezModela = decimalaHR(d.Promasaj), decimalaHR(d.BezModela)
		}
		if d.Stanje == prognoza.MjeraLosije {
			out.Losijih++
		}
		out.Dosezi = append(out.Dosezi, r)
	}
	out.dodajLanac(p.Lanac)
	return out
}

// dodajLanac upisuje uz probu letve glavnog lanca promašaj sadašnjim modelom po
// dosegu i letve nizvodno kojima se promašaj promijenio.
func (p *ProbaRacuna) dodajLanac(l *prognoza.ProbaLanca) {
	if l == nil {
		return
	}
	p.Lanac = true
	sada := map[int]prognoza.MjeraDosega{}
	for _, d := range l.Prije {
		sada[d.Doseg] = d
	}
	for i, d := range p.Dosezi {
		p.Dosezi[i].Sada = "—"
		if s, ima := sada[d.Doseg]; ima && s.Stanje != prognoza.MjeraNijeProvjereno {
			p.Dosezi[i].Sada = decimalaHR(s.Promasaj)
		}
	}
	losije := map[string]bool{}
	for _, n := range l.Nizvodno {
		p.Nizvodno = append(p.Nizvodno, RedNizvodno{Kod: n.Letva, Ime: n.Letva, Doseg: n.Doseg, Sada: decimalaHR(n.Prije),
			SIzmjenom: decimalaHR(n.Poslije), Jedinica: jedinicaRacuna(n.Velicina), Losije: n.Poslije > n.Prije})
		if n.Poslije > n.Prije {
			losije[n.Letva] = true
		}
	}
	p.LosijihNizvodno = len(losije)
}

// imenuj upisuje imena letvi nizvodno iz registra.
func (p *ProbaRacuna) imenuj(postaje map[string]models.Station) {
	if p == nil {
		return
	}
	for i, n := range p.Nizvodno {
		p.Nizvodno[i].Ime = imeLetve(postaje, n.Kod)
	}
}

// oznakaOcjene je čip ocjene: bolje je dobro, lošije traži pozor.
func oznakaOcjene(s prognoza.StanjeMjere) StanjeModela {
	switch s {
	case prognoza.MjeraBolje:
		return StanjeModela{string(s), "dobro"}
	case prognoza.MjeraLosije:
		return StanjeModela{string(s), "pozor"}
	}
	return StanjeModela{string(s), ""}
}

// decimalaHR piše broj s jednom decimalom i decimalnim zarezom.
func decimalaHR(v float64) string {
	return strings.Replace(strconv.FormatFloat(v, 'f', 1, 64), ".", ",", 1)
}

// razineRacuna slaže tablicu razina iz glavne inačice računa. Razine se mjere
// na prvom ulazu, pa su i granice u njegovoj vodi. Granice daje priprema; kad ih
// nema (primijenjeni model, ručni račun), razine su sami pojasi. Razina bez
// pojasa nije dobila račun.
func razineRacuna(z prognoza.ZapisLetve, cvorovi []float64) []RazinaRacuna {
	if len(z.Brojevi.Inacice) == 0 {
		return nil
	}
	glavna := z.Brojevi.Inacice[0]
	if len(cvorovi) < 2 {
		cvorovi = nil
		for _, p := range glavna {
			cvorovi = append(cvorovi, p.Od)
		}
		if len(glavna) > 0 {
			cvorovi = append(cvorovi, glavna[len(glavna)-1].Do)
		}
	}
	rucno := map[int]int{}
	for _, k := range z.Racun.Rucno.Kasnjenje {
		rucno[k.Razina] = k.Sati
	}
	jedinica := jedinicaRacuna(velicinaUlaza(glavna, z.Velicina))
	var out []RazinaRacuna
	for i := 0; i+1 < len(cvorovi); i++ {
		r := RazinaRacuna{Broj: i + 1, Granica: granicaRazine(cvorovi, i, jedinica), BezRacuna: true}
		if sati, ima := rucno[i]; ima {
			r.Rucno = strconv.Itoa(sati)
		}
		if j := slices.IndexFunc(glavna, func(p prognoza.Pojas) bool { return p.Od == cvorovi[i] }); j >= 0 {
			popuniRazinu(&r, glavna[j])
		}
		out = append(out, r)
	}
	return out
}

// velicinaUlaza je veličina u kojoj se vodi prvi ulaz; kad pojasa nema, veličina
// računa.
func velicinaUlaza(glavna []prognoza.Pojas, velicina string) string {
	if len(glavna) > 0 && len(glavna[0].Ulazi) > 0 && glavna[0].Ulazi[0].Velicina != "" {
		return glavna[0].Ulazi[0].Velicina
	}
	return velicina
}

// popuniRazinu upisuje u redak ono što je priprema namjestila za pojas.
func popuniRazinu(r *RazinaRacuna, p prognoza.Pojas) {
	var kasnjenja, prozori []string
	for _, u := range p.Ulazi {
		kasnjenja = append(kasnjenja, strconv.Itoa(u.PomakH)+" h")
		prozori = append(prozori, strconv.Itoa(u.Sirina)+" h")
	}
	r.BezRacuna, r.Racuna, r.Sati = false, !p.Nepovezan, p.Sati
	r.Kasnjenje, r.Prozor = strings.Join(kasnjenja, " + "), strings.Join(prozori, " + ")
	r.Slaganje = strings.Replace(strconv.FormatFloat(p.R, 'f', 2, 64), ".", ",", 1)
}

// granicaRazine je natpis granica razine i: najniža je „do”, najviša „iznad”.
func granicaRazine(cvorovi []float64, i int, jedinica string) string {
	od, do := strconv.FormatFloat(cvorovi[i], 'f', 0, 64), strconv.FormatFloat(cvorovi[i+1], 'f', 0, 64)
	switch {
	case len(cvorovi) == 2:
		return "sva voda"
	case i == 0:
		return "do " + do + " " + jedinica
	case i+2 == len(cvorovi):
		return "iznad " + od + " " + jedinica
	}
	return od + "–" + do + " " + jedinica
}

// razineUObrascu su način i granice kako ih obrazac pokazuje. Postoci u zapisu
// nose i krajeve 0 i 100, a u obrascu se upisuju samo granice između razina.
func razineUObrascu(r prognoza.RazineLetve) (nacin, granice string) {
	brojevi := func(v []float64) string {
		out := make([]string, 0, len(v))
		for _, x := range v {
			out = append(out, strconv.FormatFloat(x, 'f', -1, 64))
		}
		return strings.Join(out, ", ")
	}
	switch {
	case len(r.Granice) > 0:
		return razineGranice, brojevi(r.Granice)
	case len(r.Postoci) > 2:
		return razinePostoci, brojevi(r.Postoci[1 : len(r.Postoci)-1])
	case len(r.Postoci) == 2:
		return razinePostoci, ""
	}
	return razineZadane, ""
}

// izborUlaza su letve koje mogu biti ulaz ili rezerva: sve letve registra osim
// same letve, po vodama, a voda same letve prva.
func izborUlaza(postaje map[string]models.Station, letva, voda string) []SkupinaIzbora {
	var out []SkupinaIzbora
	for _, l := range letveRegistra(postaje) {
		if l.Kod == letva {
			continue
		}
		st := postaje[l.Kod]
		if n := len(out); n == 0 || out[n-1].Voda != st.Watercourse {
			out = append(out, SkupinaIzbora{Voda: st.Watercourse})
		}
		out[len(out)-1].Letve = append(out[len(out)-1].Letve, IzborLetve{Kod: l.Kod, Ime: imeLetve(postaje, l.Kod)})
	}
	slices.SortStableFunc(out, func(a, b SkupinaIzbora) int {
		return map[bool]int{true: 0, false: 1}[a.Voda == voda] - map[bool]int{true: 0, false: 1}[b.Voda == voda]
	})
	return out
}

// smijeUreditiModel kaže smije li osoba s ovog računala slagati model i, ako ne,
// zašto.
func (h *PrognozeHandler) smijeUreditiModel(r *http.Request) (bool, string) {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	gleda, _ := r.Context().Value(contextKeyViewing).(bool)
	switch {
	case perms == nil || !perms.IsGlobalAdmin:
		return false, porukaNijeAdmin
	case gleda:
		return false, porukaTudjeOci
	case h.urednik == nil || !h.urednik.Izdaje():
		return false, porukaNeIzdaje
	}
	return true, ""
}

// provjeriUredjivanjeRacuna provjerava ovlasti i da se računi modela daju
// pročitati prije nego što se dopusti spremanje obrasca.
func (h *PrognozeHandler) provjeriUredjivanjeRacuna(r *http.Request) (racuniModela, string) {
	if smije, zasto := h.smijeUreditiModel(r); !smije {
		return racuniModela{}, zasto
	}
	rm := h.racuniModela()
	if rm.neprocitano {
		return rm, porukaRacuniNeprocitani
	}
	return rm, ""
}

// SpremiRacun sprema ili odbacuje nacrt računa letve (POST /prognoze/model/racun).
func (h *PrognozeHandler) SpremiRacun(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "obrazac se ne da pročitati", http.StatusBadRequest)
		return
	}
	letva := strings.TrimSpace(r.PostForm.Get("letva"))
	natrag := adresaRacuna(r.PostForm.Get("sektor"), r.PostForm.Get("vodotok"), letva)
	rm, zasto := h.provjeriUredjivanjeRacuna(r)
	if zasto != "" {
		redirectWith(w, r, natrag, "error", zasto)
		return
	}
	poruka, err := h.izvrsiRadnjuRacuna(r, letva, rm)
	if err != nil {
		redirectWith(w, r, natrag, "error", velikoPrvo(err.Error())+".")
		return
	}
	if naziv, posao := h.posaoNacrta(r.PostForm.Get("radnja")); posao != nil && h.poslovi != nil && h.tmplPosao != nil {
		h.pokreniPosaoNacrta(w, r, naziv, letva, natrag, posao)
		return
	}
	redirectWith(w, r, natrag, "success", poruka)
}

// posaoNacrta je posao koji radnja pokreće nakon spremanja nacrta: priprema ili
// proba. Ostale radnje nemaju posao.
func (h *PrognozeHandler) posaoNacrta(radnja string) (string, func(string, *poslovi.Posao) error) {
	switch radnja {
	case "pripremi":
		return "Priprema računa", h.urednik.PripremiNacrt
	case "probaj":
		return "Proba računa", h.urednik.ProbajNacrt
	case "dnevni-probaj":
		if u, err := h.urednikDnevnog(); err == nil {
			return "Proba dnevnog modela", u.ProbajDnevniGlavni
		}
	}
	return "", nil
}

// pokreniPosaoNacrta pokreće pripremu ili probu upravo spremljenog nacrta kao
// posao i pokazuje stranicu koja ga prati; kad završi, vraća na račun letve.
func (h *PrognozeHandler) pokreniPosaoNacrta(w http.ResponseWriter, r *http.Request, naziv, letva, natrag string,
	posao func(string, *poslovi.Posao) error) {
	u, _ := r.Context().Value(contextKeyUser).(*models.User)
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	korisnik := ""
	if u != nil {
		korisnik = u.ID.String()
	}
	p := h.poslovi.Pokreni(naziv+": "+imeLetve(h.postaje(r.Context()), letva), korisnik, natrag,
		func(p *poslovi.Posao) error { return posao(letva, p) })
	d := PosaoData{CurrentUser: u, Permissions: perms, ActiveNav: "prognoze", ViewAsBanner: viewBanner(r),
		PosaoID: p.ID, PosaoNaziv: p.Naziv, Natrag: natrag}
	if err := h.tmplPosao.ExecuteTemplate(w, "posao.html", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// izvrsiRadnjuRacuna odbaci nacrt ili ga složi iz obrasca i spremi; vraća poruku
// o uspjehu.
func (h *PrognozeHandler) izvrsiRadnjuRacuna(r *http.Request, letva string, rm racuniModela) (string, error) {
	ime := imeLetve(h.postaje(r.Context()), letva)
	u, _ := r.Context().Value(contextKeyUser).(*models.User)
	tko := ""
	if u != nil {
		tko = u.FullName
	}
	if poruka, obradena, err := h.izvrsiRadnjuDnevnog(r.PostForm, letva, ime, tko); obradena {
		return poruka, err
	}
	switch r.PostForm.Get("radnja") {
	case "odbaci":
		return "Nacrt za letvu " + ime + " je odbačen.", h.urednik.ObrisiNacrt(letva)
	case "primijeni":
		return h.primijeniNacrtPoruka(letva, ime, tko, strings.TrimSpace(r.PostForm.Get("razlog")))
	case "vrati-nacrt":
		return "Prethodni račun letve " + ime + " učitan je u nacrt. Pripremi ga, probaj i primijeni.", h.prethodniUNacrt(letva, tko)
	case "vrati":
		return "Prethodni model letve " + ime + " je vraćen. Vrijedi od sljedećeg računa prognoze.",
			h.urednik.VratiPrethodni(letva, tko, strings.TrimSpace(r.PostForm.Get("razlog")))
	case "ukloni":
		return "Model letve " + ime + " je uklonjen. Od sljedećeg računa prognoze letva radi kao prije njega.", h.urednik.UkloniModel(letva)
	}
	return h.spremiNacrtIzObrasca(r, letva, ime, tko, rm)
}

// ErrIzdanjeNijeZaRazmjenu javlja da je model primijenjen i prognoza
// izračunata novim modelom, ali izdanje nije zapisano za razmjenu.
var ErrIzdanjeNijeZaRazmjenu = errors.New("prognoza je izračunata novim modelom, ali nije zapisana za razmjenu; ostala je na ovom računalu")

// primijeniNacrtPoruka primjenjuje nacrt modela letve i vraća poruku o ishodu.
// Kad za letvu glavnog lanca prognoza nije zapisana za razmjenu, model ostaje
// primijenjen i poruka to jasno kaže umjesto tvrdnje da je izdana.
func (h *PrognozeHandler) primijeniNacrtPoruka(letva, ime, tko, razlog string) (string, error) {
	err := h.urednik.PrimijeniNacrt(letva, tko, razlog)
	if errors.Is(err, ErrIzdanjeNijeZaRazmjenu) {
		return "Model letve " + ime + " je primijenjen; " + ErrIzdanjeNijeZaRazmjenu.Error() + ".", nil
	}
	if err != nil {
		return "", err
	}
	if prognoza.GlavnaLetva(letva) {
		return "Model letve " + ime + " je primijenjen i prognoza je izdana novim modelom.", nil
	}
	return "Model letve " + ime + " je primijenjen. Prva prognoza stiže pri sljedećem računu prognoze.", nil
}

// prethodniUNacrt učita prethodni račun letve glavnog lanca u nacrt. Model se ne
// mijenja: račun ide kroz pripremu, probu i primjenu kao svaka izmjena.
func (h *PrognozeHandler) prethodniUNacrt(letva, tko string) error {
	if h.citac == nil {
		return errBezUrednika
	}
	z, err := h.citac().PrethodniGlavni(letva)
	if err != nil {
		return err
	}
	return h.urednik.SpremiNacrt(prognoza.NacrtLetve{Zapis: z, Tko: tko, Kad: time.Now().In(models.Zagreb).Format("2. 1. 2006. 15:04")})
}

// spremiNacrtIzObrasca složi nacrt iz polja obrasca i spremi ga.
func (h *PrognozeHandler) spremiNacrtIzObrasca(r *http.Request, letva, ime, tko string, rm racuniModela) (string, error) {
	stari, _ := rm.definicija(letva)
	z, err := zapisIzObrasca(r.PostForm, letva, stari)
	if err != nil {
		return "", err
	}
	n := prognoza.NacrtLetve{Zapis: z, Tko: tko, Kad: time.Now().In(models.Zagreb).Format("2. 1. 2006. 15:04")}
	return "Nacrt za letvu " + ime + " je spremljen. Prognoza se ne mijenja dok se model ne primijeni.", h.urednik.SpremiNacrt(n)
}

// velikoPrvo diže prvo slovo poruke, da greška iz provjere stoji kao rečenica.
func velikoPrvo(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// zapisIzObrasca slaže zapis iz polja obrasca. Ručne vrijednosti i isključene
// razine staroga računa ostaju samo dok se razine ne promijene, jer se vode po
// rednom broju razine.
func zapisIzObrasca(f url.Values, letva string, stari prognoza.ZapisLetve) (prognoza.ZapisLetve, error) {
	glavna := prognoza.GlavnaLetva(letva)
	if f.Get("metoda") == prognoza.MetodaDnevni && !glavna {
		return dnevniZapisIzObrasca(f, letva)
	}
	z := prognoza.ZapisLetve{Oblik: prognoza.OblikModelaLetve, Letva: letva, Metoda: prognoza.MetodaLanac,
		Velicina: strings.TrimSpace(f.Get("velicina"))}
	if glavna {
		// letvi glavnog lanca veličina se ne bira; ostaje ona iz lanca
		z.Velicina = stari.Velicina
	}
	z.Racun.Ulazi = odabraneLetve(f["ulaz"])
	z.Racun.Rezerve = rezerveIzObrasca(f["rezerva"], f["rezerva_b"])
	razine, err := razineIzObrasca(f.Get("razine_nacin"), f.Get("razine"))
	if err != nil {
		return z, err
	}
	z.Racun.Razine = razine
	if rucni, ima, err := rucniRacunIzObrasca(f); err != nil || ima {
		z.Racun.Rucno = rucni
		return z, err
	}
	return z, rucnoPoRazinama(f, &z, stari)
}

// rezerveIzObrasca slaže rezerve iz usporednih polja: prvi i, gdje ga obrazac
// ima, drugi ulaz iste rezerve. Prazan redak se preskače.
func rezerveIzObrasca(prvi, drugi []string) [][]string {
	var out [][]string
	for i, p := range prvi {
		par := []string{p}
		if i < len(drugi) {
			par = append(par, drugi[i])
		}
		if r := odabraneLetve(par); len(r) > 0 {
			out = append(out, r)
		}
	}
	return out
}

// dnevniZapisIzObrasca slaže zapis dnevnog modela: ulazi i međuslivovi čija kiša
// ulazi. Ostala polja obrasca pripadaju satnom računu i ne čitaju se.
func dnevniZapisIzObrasca(f url.Values, letva string) (prognoza.ZapisLetve, error) {
	z := prognoza.ZapisLetve{Oblik: prognoza.OblikModelaLetve, Letva: letva, Metoda: prognoza.MetodaDnevni, Velicina: "vodostaj"}
	blok, err := json.Marshal(prognoza.DnevniLetve{Ulazi: odabraneLetve(f["ulaz"]), Slivovi: odabraneLetve(f["sliv"])})
	z.Dnevni = blok
	return z, err
}

// rucnoPoRazinama upisuje isključene razine i ručna kašnjenja računa koji se
// namješta iz arhive: iz tablice razina kad je na stranici, inače ono što je
// stari račun imao. Vrijede samo dok se razine ne promijene, a ručni račun
// staroga nacrta ih ne ostavlja.
func rucnoPoRazinama(f url.Values, z *prognoza.ZapisLetve, stari prognoza.ZapisLetve) error {
	r, s := z.Racun.Razine, stari.Racun
	if s.Rucno.Nagib != nil || !slices.Equal(r.Postoci, s.Razine.Postoci) || !slices.Equal(r.Granice, s.Razine.Granice) {
		return nil
	}
	z.Racun.Razine.Iskljucene, z.Racun.Rucno = s.Razine.Iskljucene, s.Rucno
	redaka, err := strconv.Atoi(f.Get("razina"))
	if err != nil || redaka < 1 || redaka > 20 {
		return nil // tablica razina nije bila na stranici
	}
	z.Racun.Razine.Iskljucene, z.Racun.Rucno.Kasnjenje, err = razineIzTablice(f, redaka)
	return err
}

// rucniRacunIzObrasca čita račun bez dosta arhive: nagib i jedno kašnjenje za
// cijeli račun. ima je false kad su oba polja prazna, pa se račun namješta iz
// arhive. Nagib se piše s decimalnim zarezom ili točkom.
func rucniRacunIzObrasca(f url.Values) (rucno prognoza.RucnoLetve, ima bool, err error) {
	nagib, kasnjenje := strings.TrimSpace(f.Get("rucni_nagib")), strings.TrimSpace(f.Get("rucno_kasnjenje"))
	if nagib == "" && kasnjenje == "" {
		return rucno, false, nil
	}
	n, errN := strconv.ParseFloat(strings.Replace(nagib, ",", ".", 1), 64)
	sati, errS := strconv.Atoi(kasnjenje)
	if errN != nil || errS != nil || sati < 0 {
		return rucno, true, errors.New("za račun bez dosta arhive upiši i nagib (broj) i kašnjenje (cijeli broj sati)")
	}
	return prognoza.RucnoLetve{Nagib: &n, Kasnjenje: []prognoza.RucnoKasnjenje{{Razina: 0, Sati: sati}}}, true, nil
}

// odabraneLetve su neprazna polja izbora, redom kojim stoje u obrascu.
func odabraneLetve(polja []string) []string {
	var out []string
	for _, p := range polja {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// razineIzTablice čita tablicu razina: razina bez kvačice „Računa” je isključena,
// a upisani sati su ručno kašnjenje te razine.
func razineIzTablice(f url.Values, redaka int) (iskljucene []int, kasnjenja []prognoza.RucnoKasnjenje, err error) {
	for i := range redaka {
		broj := strconv.Itoa(i)
		if !slices.Contains(f["racuna"], broj) && f.Get("ima_racun_"+broj) == "1" {
			iskljucene = append(iskljucene, i)
		}
		upisano := strings.TrimSpace(f.Get("rucno_" + broj))
		if upisano == "" {
			continue
		}
		sati, err := strconv.Atoi(upisano)
		if err != nil || sati < 0 {
			return nil, nil, fmt.Errorf("kašnjenje razine %d nije cijeli broj sati", i+1)
		}
		kasnjenja = append(kasnjenja, prognoza.RucnoKasnjenje{Razina: i, Sati: sati})
	}
	return iskljucene, kasnjenja, nil
}

// razineIzObrasca čita način i granice između razina. Postocima se dodaju
// krajevi 0 i 100, kako ih zapis traži.
func razineIzObrasca(nacin, tekst string) (prognoza.RazineLetve, error) {
	var r prognoza.RazineLetve
	if nacin != razinePostoci && nacin != razineGranice {
		return r, nil
	}
	brojevi, err := brojeviIzTeksta(tekst)
	if err != nil {
		return r, err
	}
	if nacin == razineGranice {
		if len(brojevi) == 0 {
			return r, errors.New("upiši barem jednu granicu između razina ili izaberi zadane razine")
		}
		r.Granice = brojevi
		return r, nil
	}
	r.Postoci = slices.Concat([]float64{0}, brojevi, []float64{100})
	return r, nil
}

// brojeviIzTeksta čita brojeve odvojene zarezom, točkom sa zarezom ili razmakom.
func brojeviIzTeksta(tekst string) ([]float64, error) {
	var out []float64
	for _, dio := range strings.FieldsFunc(tekst, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' }) {
		v, err := strconv.ParseFloat(dio, 64)
		if err != nil {
			return nil, fmt.Errorf("„%s” nije broj; granice razina upiši kao brojeve odvojene zarezom", dio)
		}
		out = append(out, v)
	}
	return out, nil
}

// urednikPosluzitelja je urednik koji poslužitelj dobije tek kad otvori baze,
// pa ga stranica pita pri svakom zahtjevu.
type urednikPosluzitelja struct{ s *Server }

func urednikIliNista(s *Server) UrednikModela { return urednikPosluzitelja{s} }

func (u urednikPosluzitelja) Izdaje() bool {
	return u.s.urednikModela != nil && u.s.urednikModela.Izdaje()
}

func (u urednikPosluzitelja) SpremiNacrt(n prognoza.NacrtLetve) error {
	if u.s.urednikModela == nil {
		return errBezUrednika
	}
	return u.s.urednikModela.SpremiNacrt(n)
}

func (u urednikPosluzitelja) ObrisiNacrt(letva string) error {
	if u.s.urednikModela == nil {
		return errBezUrednika
	}
	return u.s.urednikModela.ObrisiNacrt(letva)
}

func (u urednikPosluzitelja) PripremiNacrt(letva string, p *poslovi.Posao) error {
	if u.s.urednikModela == nil {
		return errBezUrednika
	}
	return u.s.urednikModela.PripremiNacrt(letva, p)
}

func (u urednikPosluzitelja) ProbajNacrt(letva string, p *poslovi.Posao) error {
	if u.s.urednikModela == nil {
		return errBezUrednika
	}
	return u.s.urednikModela.ProbajNacrt(letva, p)
}

func (u urednikPosluzitelja) PrimijeniNacrt(letva, tko, razlog string) error {
	if u.s.urednikModela == nil {
		return errBezUrednika
	}
	return u.s.urednikModela.PrimijeniNacrt(letva, tko, razlog)
}

func (u urednikPosluzitelja) UkloniModel(letva string) error {
	if u.s.urednikModela == nil {
		return errBezUrednika
	}
	return u.s.urednikModela.UkloniModel(letva)
}

func (u urednikPosluzitelja) VratiPrethodni(letva, tko, razlog string) error {
	if u.s.urednikModela == nil {
		return errBezUrednika
	}
	return u.s.urednikModela.VratiPrethodni(letva, tko, razlog)
}

var errBezUrednika = errors.New("baza prognoza nije otvorena na ovom računalu")
