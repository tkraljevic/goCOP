package web

// Kartica „Model snijega” na stranici Postavke prognoze: je li model snijega
// uključen, brzina i temperatura topljenja. Mijenja se kao model letve:
// spremi kao nacrt, isprobaj na povijesti, primijeni s razlogom. Vide je svi
// koji vide stranicu, a mijenja je globalni administrator na računalu koje
// izdaje prognozu (smijeUreditiModel).

import (
	"errors"
	"log"
	"maps"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"gocop/internal/models"
	"gocop/internal/poslovi"
	"gocop/internal/prognoza"
)

// natragSnijeg je kartica snijega na stranici postavki.
const natragSnijeg = "/prognoze/postavke#snijeg"

// UrednikSnijega sprema, proba i primjenjuje postavke snijega. Daje ga isti
// urednik koji slaže model letve.
type UrednikSnijega interface {
	SpremiSnijeg(p prognoza.PostavkeSnijega, tko string) error
	ObrisiNacrtSnijega() error
	// ProbajSnijeg proba nacrt na povijesti; traje, pa ide kao posao.
	ProbajSnijeg(p *poslovi.Posao) error
	PrimijeniSnijeg(tko, razlog string) error
}

// urednikSnijega je urednik postavki snijega, kad ga ovo računalo ima.
func (h *PrognozeHandler) urednikSnijega() (UrednikSnijega, error) {
	u := h.urednik
	if p, omotan := u.(urednikPosluzitelja); omotan {
		u = p.s.urednikModela
	}
	if s, zna := u.(UrednikSnijega); zna {
		return s, nil
	}
	return nil, errBezUrednika
}

// KarticaSnijega je kartica „Model snijega” s rezultatom probe.
type KarticaSnijega struct {
	// Stanje je rečenica o primijenjenim postavkama, a Nacrt o nacrtu.
	Stanje, Nacrt string
	// Ukljucen, Topljenje i Prag su u obrascu: iz nacrta, a bez njega
	// primijenjeni.
	Ukljucen        bool
	Topljenje, Prag string
	// Poravnaj je prekidač „Poravnaj zalihu prema SNOWGRID-u”.
	Poravnaj     bool
	ImaNacrt     bool
	SmijeUrediti bool
	ZastoNe      string
	Proba        *ProbaSnijegaStranice
	// PoSlivu je tablica postavki po međuslivu; nil bez međuslivova.
	PoSlivu *TablicaSlivova
	// Granice polja, za obrazac.
	NajmanjeTopljenje, NajviseTopljenje, NajnizaTemperatura, NajvisaTemperatura string
}

// TablicaSlivova je tablica „Po međuslivu”: stupac za svako polje
// (prognoza.PoljaSliva), redak za svaki međusliv.
type TablicaSlivova struct {
	Stupci []StupacSliva
	Redovi []RedSliva
}

// StupacSliva je naslov stupca.
type StupacSliva struct{ Naziv, Jedinica string }

// RedSliva je jedan međusliv u tablici.
type RedSliva struct {
	Sliv, Naziv string
	// IzvanPrognoze je međusliv s postavkama koji dnevni model više ne
	// koristi ili ga nema u registru; redak ostaje da se postavke ne izgube.
	IzvanPrognoze bool
	Polja         []PoljeRedaSliva
}

// PoljeRedaSliva je jedno polje u retku: Vrijednost je prazna kad međusliv
// računa sa zajedničkom, a Zajednicka se tada pokazuje blijedo u polju.
type PoljeRedaSliva struct {
	Ime, Oznaka, Vrijednost, Zajednicka, Najmanje, Najvise, Korak string
}

// ProbaSnijegaStranice je rezultat probe kako ga kartica pokazuje.
type ProbaSnijegaStranice struct {
	Kad, Razdoblje string
	Letve          []RedProbeSnijega
	Natpisi        []string
	Losijih        int
	// Pojasi su zaliha snijega po visinskom pojasu prema SNOWGRID-u.
	Pojasi []RedSnijegaPojasa
	// Zastarjela je proba napravljena prema postavkama koje više nisu
	// primijenjene; takva se ne primjenjuje.
	Zastarjela bool
}

// RedProbeSnijega je jedna letva u rezultatu probe.
type RedProbeSnijega struct {
	Ime    string
	Dani   []DanProbeSnijega
	Ocjena StanjeModela
	Greska string
}

// karticaSnijega slaže karticu iz baze prognoza; nil kad baze nema.
func (h *PrognozeHandler) karticaSnijega(r *http.Request) *KarticaSnijega {
	if h.citac == nil {
		return nil
	}
	c := h.citac()
	if c == nil || c.db == nil {
		return nil
	}
	z, ima, err := prognoza.PrimijenjeneSnijega(c.db)
	k := &KarticaSnijega{Stanje: stanjeSnijega(z, ima, err),
		NajmanjeTopljenje: brojPolja(prognoza.NajmanjeTopljenje), NajviseTopljenje: brojPolja(prognoza.NajviseTopljenje),
		NajnizaTemperatura: brojPolja(prognoza.NajnizaTemperatura), NajvisaTemperatura: brojPolja(prognoza.NajvisaTemperatura)}
	k.SmijeUrediti, k.ZastoNe = h.smijeUreditiModel(r)
	p := z.Postavke
	n, imaNacrt, err := prognoza.NacrtSnijegaIz(c.db)
	if imaNacrt {
		p, k.ImaNacrt, k.Nacrt = n.Postavke, true, opisNacrtaSnijega(n)
		k.Proba = probaSnijegaStranice(n.Proba, z.Postavke, h.postaje(r.Context()))
	} else if err != nil {
		k.Nacrt = "Nacrt se ne da pročitati (" + err.Error() + ")."
	}
	k.Ukljucen, k.Topljenje, k.Prag, k.Poravnaj = p.Ukljucen, brojPolja(p.Topljenje), brojPolja(p.Prag), p.PoravnajSnowgrid
	k.PoSlivu = tablicaSlivova(h.sviSlivovi(r), prognoza.SlivoviUPrognozi(), p)
	return k
}

// sviSlivovi su svi međuslivovi registra.
func (h *PrognozeHandler) sviSlivovi(r *http.Request) []models.Sliv {
	if h.slivoviRegistra == nil {
		return nil
	}
	return h.slivoviRegistra(r.Context())
}

// tablicaSlivova slaže tablicu „Po međuslivu” za postavke p. Međusliv koji
// ima postavke, a nema ga u registru, ostaje u tablici, da se spremanjem ne
// izgubi. Bez ijednog međusliva tablice nema.
func tablicaSlivova(registar []models.Sliv, uPrognozi map[string][]string, p prognoza.PostavkeSnijega) *TablicaSlivova {
	t := &TablicaSlivova{}
	for _, f := range prognoza.PoljaSliva {
		t.Stupci = append(t.Stupci, StupacSliva{Naziv: f.Naziv, Jedinica: f.Jedinica})
	}
	naziv := map[string]string{}
	for _, s := range registar {
		naziv[s.Oznaka] = s.Naziv
		if _, ima := uPrognozi[s.Oznaka]; ima {
			t.Redovi = append(t.Redovi, redSliva(s.Oznaka, s.Naziv, p))
		}
	}
	for _, sliv := range slices.Sorted(maps.Keys(p.PoSlivu)) {
		_, registar := naziv[sliv]
		if _, model := uPrognozi[sliv]; !registar || !model {
			red := redSliva(sliv, naziv[sliv], p)
			red.IzvanPrognoze = true
			t.Redovi = append(t.Redovi, red)
		}
	}
	if len(t.Redovi) == 0 {
		return nil
	}
	return t
}

// redSliva je redak tablice za međusliv sliv.
func redSliva(sliv, naziv string, p prognoza.PostavkeSnijega) RedSliva {
	red := RedSliva{Sliv: sliv, Naziv: naziv}
	for _, f := range prognoza.PoljaSliva {
		polje := PoljeRedaSliva{Ime: f.Kljuc + "_" + sliv, Oznaka: f.Naziv + " za " + sliv,
			Zajednicka: brojSlivaHR(f.Zajednicka(p)), Najmanje: brojPolja(f.Najmanje), Najvise: brojPolja(f.Najvise), Korak: brojPolja(f.Korak)}
		if v, ima := f.Uzmi(p.PoSlivu[sliv]); ima {
			polje.Vrijednost = brojPolja(v)
		}
		red.Polja = append(red.Polja, polje)
	}
	return red
}

// opisPoSlivu opisuje postavke po međuslivu, međuslivove istih postavki
// zajedno, npr. „na K, L temperatura topljenja 2 °C, gradijent temperature
// 0,8 °C na 100 m”; prazno kad ih nema.
func opisPoSlivu(p prognoza.PostavkeSnijega) string {
	poOpisu := map[string][]string{}
	for _, sliv := range slices.Sorted(maps.Keys(p.PoSlivu)) {
		var dijelovi []string
		for _, f := range prognoza.PoljaSliva {
			if v, ima := f.Uzmi(p.PoSlivu[sliv]); ima {
				dijelovi = append(dijelovi, f.Opis+" "+brojSlivaHR(v)+" "+f.Jedinica)
			}
		}
		if len(dijelovi) > 0 {
			o := strings.Join(dijelovi, ", ")
			poOpisu[o] = append(poOpisu[o], sliv)
		}
	}
	opisi := slices.SortedFunc(maps.Keys(poOpisu), func(a, b string) int { return strings.Compare(poOpisu[a][0], poOpisu[b][0]) })
	var out []string
	for _, o := range opisi {
		out = append(out, "na "+strings.Join(poOpisu[o], ", ")+" "+o)
	}
	return strings.Join(out, "; ")
}

// brojSlivaHR piše broj s decimalnim zarezom i pravim minusom, bez zaokruživanja.
func brojSlivaHR(v float64) string {
	return strings.Replace(strings.Replace(brojPolja(v), ".", ",", 1), "-", "−", 1)
}

// opisNacrtaSnijega kaže tko je i kad spremio nacrt i da on još ne vrijedi.
func opisNacrtaSnijega(n prognoza.NacrtSnijega) string {
	out := strings.TrimSpace("Nacrt je spremio " + n.Tko + " " + n.Kad)
	if n.Tko == "" && n.Kad == "" {
		out = "Nacrt je spremljen"
	}
	return out + ". Dok se ne primijeni, prognoza računa s primijenjenim postavkama."
}

// stanjeSnijega je rečenica o tome s kojim postavkama prognoza sada računa.
func stanjeSnijega(z prognoza.ZapisSnijega, ima bool, err error) string {
	opis := opisPostavkiSnijega(z.Postavke)
	switch {
	case err != nil:
		return "Primijenjene postavke se ne daju pročitati (" + err.Error() + "), pa vrijede postavke iz programa: " + opis + "."
	case !ima:
		return "Vrijede postavke iz programa: " + opis + "."
	}
	zadnja := z.Zadnja()
	dijelovi := []string{"Primijenjeno " + zadnja.Kad}
	if zadnja.Tko != "" {
		dijelovi = append(dijelovi, zadnja.Tko)
	}
	dijelovi = append(dijelovi, opis, "„"+zadnja.Razlog+"”")
	return strings.Join(dijelovi, " · ")
}

// opisPostavkiSnijega opisuje postavke jednom rečenicom.
func opisPostavkiSnijega(p prognoza.PostavkeSnijega) string {
	if !p.Ukljucen {
		return "model snijega isključen, prognoza dobiva oborinu kakva je pala"
	}
	opis := "topi se " + decimalaHR(p.Topljenje) + " mm vode po °C na dan iznad " + strings.Replace(decimalaHR(p.Prag), "-", "−", 1) + " °C"
	if o := opisPoSlivu(p); o != "" {
		opis += "; " + o
	}
	if p.PoravnajSnowgrid {
		opis += "; zaliha se ravna prema SNOWGRID-u"
	}
	return opis
}

// brojPolja piše broj za polje obrasca: s točkom, jer ga tako čita polje za
// broj.
func brojPolja(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// probaSnijegaStranice slaže rezultat probe za karticu; nil kad proba nema.
func probaSnijegaStranice(p *prognoza.ProbaSnijega, primijenjene prognoza.PostavkeSnijega, postaje map[string]models.Station) *ProbaSnijegaStranice {
	if p == nil {
		return nil
	}
	out := &ProbaSnijegaStranice{Kad: p.Kad, Natpisi: p.Natpisi, Zastarjela: !p.Primijenjene.Jednake(primijenjene)}
	if len(p.Razdoblje) == 2 {
		out.Razdoblje = datumHR(p.Razdoblje[0]) + " do " + datumHR(p.Razdoblje[1])
	}
	for _, l := range p.Letve {
		red := RedProbeSnijega{Ime: imeLetve(postaje, l.Letva), Ocjena: oznakaOcjeneSnijega(l.Ocjena), Greska: l.Greska}
		for i := range min(len(l.Sada), len(l.Nacrt)) {
			red.Dani = append(red.Dani, DanProbeSnijega{Dan: l.Sada[i].Dan, Tekst: celijaProbeSnijega(l.Sada[i], l.Nacrt[i])})
		}
		if l.Ocjena == prognoza.SnijegLosije {
			out.Losijih++
		}
		out.Letve = append(out.Letve, red)
	}
	out.Pojasi = redoviSnijegaPojasa(p.Snijeg)
	return out
}

// RedSnijegaPojasa je jedan visinski pojas u mjeri snijega prema
// SNOWGRID-u; svaka ćelija je „sada → nacrt”.
type RedSnijegaPojasa struct {
	Pojas                           string
	Tocaka                          int
	Odstupanje, R, Omjer, Kopnjenje string
	Ocjena                          StanjeModela
}

// redoviSnijegaPojasa slažu mjeru snijega po pojasu za karticu.
func redoviSnijegaPojasa(pojasi []prognoza.ProbaSnijegaPojasa) []RedSnijegaPojasa {
	var out []RedSnijegaPojasa
	for _, p := range pojasi {
		par := func(f func(prognoza.MjeraSnijega) string) string { return f(p.Sada) + " → " + f(p.Nacrt) }
		out = append(out, RedSnijegaPojasa{Pojas: velikoPrvo(p.Pojas), Tocaka: p.Sada.Tocaka,
			Odstupanje: par(func(m prognoza.MjeraSnijega) string { return decimalaHR(m.Odstupanje) }),
			R:          par(func(m prognoza.MjeraSnijega) string { return dvijeDecimaleHR(m.R) }),
			Omjer:      par(func(m prognoza.MjeraSnijega) string { return dvijeDecimaleHR(m.Omjer) }),
			Kopnjenje:  par(kopnjenjeHR),
			Ocjena:     oznakaOcjeneSnijega(p.Ocjena)})
	}
	return out
}

// dvijeDecimaleHR piše broj s dvije decimale i zarezom.
func dvijeDecimaleHR(v float64) string {
	return strings.Replace(strings.Replace(strconv.FormatFloat(v, 'f', 2, 64), ".", ",", 1), "-", "−", 1)
}

// kopnjenjeHR je pomak kopnjenja u danima, s predznakom; bez njega crtica.
func kopnjenjeHR(m prognoza.MjeraSnijega) string {
	if !m.ImaKopni {
		return "—"
	}
	d := math.Round(m.Kopni)
	switch {
	case d > 0:
		return "+" + strconv.Itoa(int(d))
	case d < 0:
		return "−" + strconv.Itoa(int(-d))
	}
	return "0"
}

// DanProbeSnijega je „sada → nacrt” za jedan dan unaprijed.
type DanProbeSnijega struct {
	Dan   int
	Tekst string
}

// celijaProbeSnijega je „sada → nacrt” za jedan dan; dan bez slučajeva nema broj.
func celijaProbeSnijega(sada, nacrt prognoza.MjeraDana) string {
	if sada.Slucaja == 0 || nacrt.Slucaja == 0 {
		return "—"
	}
	return decimalaHR(sada.Promasaj) + " → " + decimalaHR(nacrt.Promasaj)
}

// oznakaOcjeneSnijega je čip ocjene probe snijega: bolje je dobro, lošije
// traži pozor.
func oznakaOcjeneSnijega(s prognoza.StanjeMjere) StanjeModela {
	switch s {
	case prognoza.SnijegBolje:
		return StanjeModela{string(s), "dobro"}
	case prognoza.SnijegLosije:
		return StanjeModela{string(s), "pozor"}
	}
	return StanjeModela{string(s), ""}
}

// postavkeSnijegaIzObrasca čita postavke iz obrasca; decimalni zarez vrijedi
// kao i točka.
func postavkeSnijegaIzObrasca(f url.Values) (prognoza.PostavkeSnijega, error) {
	broj := func(polje, sto string) (float64, error) {
		v, err := strconv.ParseFloat(strings.Replace(strings.TrimSpace(f.Get(polje)), ",", ".", 1), 64)
		if err != nil {
			return 0, errors.New(sto + " mora biti broj")
		}
		return v, nil
	}
	topljenje, err := broj("topljenje", "brzina topljenja")
	if err != nil {
		return prognoza.PostavkeSnijega{}, err
	}
	prag, err := broj("prag", "temperatura topljenja")
	if err != nil {
		return prognoza.PostavkeSnijega{}, err
	}
	p := prognoza.PostavkeSnijega{Ukljucen: f.Get("ukljucen") == "1", Topljenje: topljenje, Prag: prag,
		PoravnajSnowgrid: f.Get("poravnaj") == "1"}
	if p.PoSlivu, err = poSlivuIzObrasca(f); err != nil {
		return prognoza.PostavkeSnijega{}, err
	}
	return p, p.Provjeri()
}

// provjeriSlivove odbija postavke međusliva kojeg nema u registru, a nema
// ga ni u nacrtu ni u primijenjenim postavkama. Međusliv uklonjen iz
// registra s već spremljenim postavkama i dalje se sprema.
func (h *PrognozeHandler) provjeriSlivove(r *http.Request, p prognoza.PostavkeSnijega) error {
	if len(p.PoSlivu) == 0 || h.slivoviRegistra == nil {
		return nil
	}
	poznati, err := h.spremljeniSlivovi()
	if err != nil {
		log.Printf("postavke snijega po međuslivu: %v", err)
		return errors.New("spremljene postavke snijega ne daju se pročitati, pa se postavke po međuslivu ne spremaju")
	}
	for _, s := range h.slivoviRegistra(r.Context()) {
		poznati[s.Oznaka] = true
	}
	for _, sliv := range slices.Sorted(maps.Keys(p.PoSlivu)) {
		if !poznati[sliv] {
			return errors.New("međusliva " + sliv + " nema u registru, pa se za njega ne spremaju postavke")
		}
	}
	return nil
}

// spremljeniSlivovi su međuslivovi koji već imaju postavke u nacrtu ili u
// primijenjenim postavkama.
func (h *PrognozeHandler) spremljeniSlivovi() (map[string]bool, error) {
	out := map[string]bool{}
	if h.citac == nil || h.citac() == nil || h.citac().db == nil {
		return out, nil
	}
	db := h.citac().db
	z, _, err := prognoza.PrimijenjeneSnijega(db)
	if err != nil {
		return nil, err
	}
	n, _, err := prognoza.NacrtSnijegaIz(db)
	if err != nil {
		return nil, err
	}
	for _, p := range []prognoza.PostavkeSnijega{z.Postavke, n.Postavke} {
		for sliv := range p.PoSlivu {
			out[sliv] = true
		}
	}
	return out, nil
}

// poSlivuIzObrasca čita tablicu „Po međuslivu”: polja <ključ>_<međusliv>
// (prognoza.PoljaSliva). Prazno polje vrijedi kao zajednička vrijednost.
func poSlivuIzObrasca(f url.Values) (map[string]prognoza.PostavkeSliva, error) {
	out := map[string]prognoza.PostavkeSliva{}
	for _, ime := range slices.Sorted(maps.Keys(f)) {
		for _, polje := range prognoza.PoljaSliva {
			sliv, je := strings.CutPrefix(ime, polje.Kljuc+"_")
			tekst := strings.Replace(strings.TrimSpace(f.Get(ime)), ",", ".", 1)
			if !je || sliv == "" || tekst == "" {
				continue
			}
			v, err := strconv.ParseFloat(tekst, 64)
			if err != nil {
				return nil, errors.New(polje.Opis + " za " + sliv + " mora biti broj")
			}
			s := out[sliv]
			polje.Postavi(&s, v)
			out[sliv] = s
		}
	}
	maps.DeleteFunc(out, func(_ string, s prognoza.PostavkeSliva) bool { return s.Prazne() })
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// SpremiSnijeg sprema, proba, primjenjuje ili odbacuje nacrt postavki snijega
// (POST /prognoze/postavke/snijeg).
func (h *PrognozeHandler) SpremiSnijeg(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "obrazac se ne da pročitati", http.StatusBadRequest)
		return
	}
	if smije, zasto := h.smijeUreditiModel(r); !smije {
		redirectWith(w, r, natragSnijeg, "error", zasto)
		return
	}
	u, err := h.urednikSnijega()
	if err != nil {
		redirectWith(w, r, natragSnijeg, "error", velikoPrvo(err.Error())+".")
		return
	}
	poruka, err := h.izvrsiRadnjuSnijega(r, u)
	if err != nil {
		redirectWith(w, r, natragSnijeg, "error", velikoPrvo(err.Error())+".")
		return
	}
	if r.PostForm.Get("radnja") == "probaj" && h.poslovi != nil && h.tmplPosao != nil {
		h.pokreniProbuSnijega(w, r, u)
		return
	}
	redirectWith(w, r, natragSnijeg, "success", poruka)
}

// izvrsiRadnjuSnijega izvrši radnju obrasca i vrati poruku o uspjehu. Proba
// prvo spremi nacrt iz obrasca; samu probu pokreće SpremiSnijeg kao posao.
func (h *PrognozeHandler) izvrsiRadnjuSnijega(r *http.Request, u UrednikSnijega) (string, error) {
	tko := ""
	if korisnik, _ := r.Context().Value(contextKeyUser).(*models.User); korisnik != nil {
		tko = korisnik.FullName
	}
	switch r.PostForm.Get("radnja") {
	case "odbaci":
		return "Nacrt postavki snijega je odbačen.", u.ObrisiNacrtSnijega()
	case "primijeni":
		return "Postavke snijega su primijenjene. Dnevni model uči se s njima od sljedećeg računa prognoze, a postavke putuju i na ostala računala.",
			u.PrimijeniSnijeg(tko, strings.TrimSpace(r.PostForm.Get("razlog")))
	}
	p, err := postavkeSnijegaIzObrasca(r.PostForm)
	if err != nil {
		return "", err
	}
	if err := h.provjeriSlivove(r, p); err != nil {
		return "", err
	}
	return "Nacrt postavki snijega je spremljen. Prognoza se ne mijenja dok se ne isproba i primijeni.", u.SpremiSnijeg(p, tko)
}

// pokreniProbuSnijega pokreće probu spremljenog nacrta kao posao i pokazuje
// stranicu koja ga prati; kad završi, vraća na karticu snijega.
func (h *PrognozeHandler) pokreniProbuSnijega(w http.ResponseWriter, r *http.Request, u UrednikSnijega) {
	korisnik, _ := r.Context().Value(contextKeyUser).(*models.User)
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	id := ""
	if korisnik != nil {
		id = korisnik.ID.String()
	}
	p := h.poslovi.Pokreni("Proba postavki snijega", id, natragSnijeg+"-proba", u.ProbajSnijeg)
	d := PosaoData{CurrentUser: korisnik, Permissions: perms, ActiveNav: "prognoze", ViewAsBanner: viewBanner(r),
		PosaoID: p.ID, PosaoNaziv: p.Naziv, Natrag: natragSnijeg + "-proba"}
	if err := h.tmplPosao.ExecuteTemplate(w, "posao.html", d); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
