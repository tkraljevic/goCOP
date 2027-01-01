package pomocnik

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/svjeza"
)

// Alat get_archive_series: vodostaj ili protok letve po danima ili satima iz
// spojenog niza arhive, istog koji pokazuje historijat letve. Ispravke i
// bilješke arhive iz CSV-a historijat stavlja tek pri prikazu, pa ih ovaj
// niz nema.

// NizoviArhive je ono što alat čita iz arhive vodostaja
// (repository.ArhivaRepository)
type NizoviArhive interface {
	SpojDoseziZapamceni(ctx context.Context, letva string) ([]models.SpojDoseg, error)
	SpojRaspon(ctx context.Context, letva, velicina, korak string, od, do time.Time, granica, odmak int, poredak string) ([]models.SpojenaVrijednost, error)
	SatiIzdvojeniVelicine(ctx context.Context, letva, velicina string, od, do time.Time) ([]repository.IzdvojenSat, error)
}

// OznakeKvara su ručne oznake kvara mjernog uređaja letve
// (repository.KvarUredjajaRepository)
type OznakeKvara interface {
	ZaLetvu(ctx context.Context, letva string) ([]models.KvarUredjaja, error)
}

// Granice alata get_archive_series: najdulje razdoblje po koraku, najviše
// redaka jednog čitanja arhive (dnevnih je u 50 godina manje) i najviše
// ispisanih rupa.
const (
	najviseDanaSatnog   = 31
	najviseGodinaDnevno = 50
	najviseRedakaArhive = 20000
	najviseRupa         = 15
)

func alatGetArchiveSeries(iz IzvoriPovijesti) Alat {
	return Alat{
		Ime: "get_archive_series",
		Opis: "Zovi za stare vodostaje ili protoke jedne letve po danima ili satima, za zadano razdoblje iz arhive " +
			"(npr. „vodostaj u lipnju 2013.”). Najviši, najniži, broj vrijednosti i rupe su u summary i gaps, ne računaj ih iz redaka. " +
			"Za zadnjih 90 dana get_readings; kad je zadnji put bilo ovoliko, povratni vodostaji i valovi get_history; rekordi letve get_station.",
		Modul: models.ModuleReadings, SamoCita: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"station":{"type":"string","description":"šifra ili ime letve"},` +
			`"from":{"type":"string","description":"prvi dan, YYYY-MM-DD"},` +
			`"to":{"type":"string","description":"zadnji dan, YYYY-MM-DD; zadano isti dan kao from"},` +
			`"quantity":{"type":"string","enum":["level","flow"],"description":"level vodostaj (zadano), flow protok"},` +
			`"step":{"type":"string","enum":["daily","hourly"],"description":"daily po danima, do 50 godina (zadano); hourly po satima, do 31 dan"},` +
			`"summary_only":{"type":"boolean","description":"samo sažetak, izvori i rupe, bez niza; za dugo razdoblje"}},` +
			`"required":["station","from"],"additionalProperties":false}`),
		Izvedi: iz.getArchiveSeries,
	}
}

// upitNiza je ulaz alata get_archive_series
type upitNiza struct {
	Station     string `json:"station"`
	From        string `json:"from"`
	To          string `json:"to"`
	Quantity    string `json:"quantity"`
	Step        string `json:"step"`
	SummaryOnly bool   `json:"summary_only"`
}

// OdgovorNiza je odgovor alata get_archive_series. Vrijednosti su tekst u
// jedinici unit; uz vrijednost koja nije iz glavnog izvora stoji njegova
// oznaka iz sources („715 [2]”).
type OdgovorNiza struct {
	Station LetvaKratko `json:"station"`
	Page    string      `json:"page"`
	// Quantity je vodostaj, kota vode ili protok
	Quantity string        `json:"quantity"`
	Unit     string        `json:"unit"`
	Step     string        `json:"step"`
	From     string        `json:"from"`
	To       string        `json:"to"`
	Archive  RazdobljeNiza `json:"archive"`
	Summary  *SazetakNiza  `json:"summary,omitempty"`
	Sources  []IzvorNiza   `json:"sources,omitempty"`
	Gaps     []RupaNiza    `json:"gaps,omitempty"`
	// FaultHours su sati u kojima je vrijednost mjernog uređaja u kvaru
	// izostavljena, a FaultDays dnevne vrijednosti izostavljene zbog oznake
	// kvara koju arhiva još nije obradila
	FaultHours int    `json:"fault_excluded_hours,omitempty"`
	FaultDays  int    `json:"fault_excluded_days,omitempty"`
	Values     redom  `json:"values,omitempty"`
	Note       string `json:"note,omitempty"`
}

// RazdobljeNiza je što arhiva za tu veličinu i korak pokriva
type RazdobljeNiza struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// SazetakNiza je sažetak cijelog traženog razdoblja, i kad je niz skraćen
type SazetakNiza struct {
	Count   int            `json:"count"`
	Highest VrijednostNiza `json:"highest"`
	Lowest  VrijednostNiza `json:"lowest"`
}

// VrijednostNiza je vrijednost s danom ili satom, prva kad ih je više
// jednakih
type VrijednostNiza struct {
	Value string `json:"value"`
	At    string `json:"at"`
}

// IzvorNiza je izvor vrijednosti u razdoblju; Mark stoji uz njegove
// vrijednosti, a najčešći izvor je bez oznake
type IzvorNiza struct {
	Mark   string `json:"mark"`
	Source string `json:"source"`
	Kind   string `json:"kind"`
	Origin string `json:"origin"`
	Count  int    `json:"count"`
	From   string `json:"from"`
	To     string `json:"to"`
}

// RupaNiza su dani ili sati zaredom bez vrijednosti, oba kraja uključena
type RupaNiza struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Missing int    `json:"missing"`
}

// korakNiza je korak spojenog niza. Dan i sat imaju redni broj, pa se rupe
// broje jednako i preko pomaka sata.
type korakNiza struct {
	ime     string // u arhivi: dnevni | satni
	step    string // u alatu: daily | hourly
	sekundi int64
}

var (
	dnevniKorak = korakNiza{"dnevni", "daily", 24 * 3600}
	satniKorak  = korakNiza{"satni", "hourly", 3600}
)

// broj je redni broj dana (po našem datumu) ili najbližeg punog sata
func (k korakNiza) broj(t time.Time) int64 {
	if k == satniKorak {
		return t.Add(30*time.Minute).Unix() / k.sekundi
	}
	g, m, d := t.In(models.Zagreb).Date()
	return time.Date(g, m, d, 0, 0, 0, 0, time.UTC).Unix() / k.sekundi
}

// uBroj piše dan ili puni sat rednog broja
func (k korakNiza) uBroj(b int64) string {
	t := time.Unix(b*k.sekundi, 0)
	if k == satniKorak {
		return t.In(models.Zagreb).Format(time.RFC3339)
	}
	return t.UTC().Format(time.DateOnly)
}

// kad piše vrijeme vrijednosti: datum, a satnoj i sat s pomakom
func (k korakNiza) kad(t time.Time) string {
	if k == satniKorak {
		return t.In(models.Zagreb).Format(time.RFC3339)
	}
	return danZagreba(t)
}

// danZagreba je datum trenutka u našem vremenu. Dnevna vrijednost u arhivi
// stoji u ponoć po UTC-u, što je kod nas 1 ili 2 sata istog dana.
func danZagreba(t time.Time) string { return t.In(models.Zagreb).Format(time.DateOnly) }

// razdoblje su traženi dani: od je ponoć prvog dana, do ponoć iza zadnjeg
type razdoblje struct{ od, do time.Time }

func (r razdoblje) zadnji() time.Time { return r.do.Add(-time.Second) }

// dana je broj dana razdoblja
func (r razdoblje) dana() int64 { return dnevniKorak.broj(r.zadnji()) - dnevniKorak.broj(r.od) + 1 }

// korak je traženi korak niza
func (u upitNiza) korak() korakNiza {
	if u.Step == satniKorak.step {
		return satniKorak
	}
	return dnevniKorak
}

// dopusteno odbija vrijednost koju parametar ime ne poznaje; prazno je
// zadana vrijednost
func dopusteno(ime, v string, smije ...string) error {
	if v == "" || slices.Contains(smije, v) {
		return nil
	}
	return upita("Parametar %s je %s, a ne „%s”. Pozovi ponovno ili ga izostavi.", ime, strings.Join(smije, " ili "), v)
}

// razdoblje čita from i to i odbija preduga razdoblja i nepoznatu veličinu
// ili korak
func (u upitNiza) razdoblje() (razdoblje, error) {
	if err := cmp.Or(dopusteno("quantity", u.Quantity, "level", "flow"), dopusteno("step", u.Step, dnevniKorak.step, satniKorak.step)); err != nil {
		return razdoblje{}, err
	}
	if strings.TrimSpace(u.To) == "" {
		u.To = u.From
	}
	od, err := pocetakDanaUpita(u.From)
	if err != nil {
		return razdoblje{}, err
	}
	zadnji, err := pocetakDanaUpita(u.To)
	if err != nil {
		return razdoblje{}, err
	}
	r := razdoblje{od, zadnji.AddDate(0, 0, 1)}
	switch {
	case zadnji.Before(od):
		return r, upita("Kraj razdoblja (to=%s) je prije početka (from=%s). Zamijeni ih i pozovi ponovno.", u.To, u.From)
	case u.korak() == satniKorak && r.dana() > najviseDanaSatnog:
		return r, upita("Po satima se može tražiti najviše %d dan, a traženo je %d dana. Suzi from i to na najviše %d dan ili traži po danima (step=daily).",
			najviseDanaSatnog, r.dana(), najviseDanaSatnog)
	case r.do.After(od.AddDate(najviseGodinaDnevno, 0, 0)):
		return r, upita("Po danima se može tražiti najviše %d godina. Suzi from i to. Za najviši i najniži vodostaj otkad se mjeri zovi get_station.", najviseGodinaDnevno)
	}
	return r, nil
}

// pocetakDanaUpita je ponoć zadanog dana u našem vremenu; sat uz datum se
// ne gleda, jer alat daje cijele dane
func pocetakDanaUpita(s string) (time.Time, error) {
	t, err := procitajTrenutak(s, false)
	if err != nil {
		return time.Time{}, err
	}
	g, m, d := t.In(models.Zagreb).Date()
	return time.Date(g, m, d, 0, 0, 0, 0, models.Zagreb), nil
}

// getArchiveSeries: niz letve iz arhive za razdoblje. Greška čitanja vraća
// se kao greška, da ne izgleda kao da podataka nema.
func (iz IzvoriPovijesti) getArchiveSeries(ctx context.Context, _ Korisnik, ulaz json.RawMessage) (any, error) {
	var u upitNiza
	if err := procitajUlazStrogo("get_archive_series", ulaz, &u); err != nil {
		return nil, err
	}
	st, err := (IzvoriOcitanja{Letve: iz.Letve}).nadjiLetvu(ctx, u.Station)
	if err != nil {
		return nil, err
	}
	r, err := u.razdoblje()
	if err != nil {
		return nil, err
	}
	a, err := iz.otvorenaArhiva()
	if err != nil {
		return nil, err
	}
	dosezi, err := a.SpojDoseziZapamceni(ctx, st.Code)
	if err != nil {
		return nil, err
	}
	d, err := odaberiNiz(dosezi, *st, u)
	if err != nil {
		return nil, err
	}
	n, err := iz.procitajNiz(ctx, a, d, u.korak(), r)
	if err != nil {
		return nil, err
	}
	n.imaSatni = slices.ContainsFunc(dosezi, func(x models.SpojDoseg) bool {
		return x.Velicina == d.Velicina && x.Korak == satniKorak.ime
	})
	return n.odgovor(*st, u.SummaryOnly), nil
}

// otvorenaArhiva je arhiva ovog računala, ili poruka da je nema
func (iz IzvoriPovijesti) otvorenaArhiva() (NizoviArhive, error) {
	if iz.Arhiva != nil {
		if a := iz.Arhiva(); a != nil {
			return a, nil
		}
	}
	return nil, NemaPodataka("Na ovom računalu arhiva vodostaja nije otvorena, pa se stari nizovi ne mogu pročitati. To ne znači da podataka nema.")
}

// velicinaUpita je veličina arhive koja odgovara upitu. Akumulacije HEP-a u
// arhivi imaju kotu vode umjesto vodostaja.
func velicinaUpita(st models.Station, quantity string) string {
	switch {
	case quantity == "flow":
		return velicinaProtoka
	case st.JeAkumulacija():
		return velicinaKote
	}
	return "vodostaj"
}

// Veličine arhive koje se ne pišu kao cijeli centimetri; kota vode je u
// arhivi u cm nad morem
const (
	velicinaKote    = "kota"
	velicinaProtoka = "protok"
)

// odaberiNiz je spojeni niz za upit. Kad ga nema, greška kaže što arhiva za
// tu letvu ima.
func odaberiNiz(dosezi []models.SpojDoseg, st models.Station, u upitNiza) (models.SpojDoseg, error) {
	velicina, drugi := velicinaUpita(st, u.Quantity), ""
	for _, d := range dosezi {
		switch {
		case d.Velicina != velicina:
		case d.Korak == u.korak().ime:
			return d, nil
		default:
			drugi = d.Korak
		}
	}
	naziv := strings.ToLower(models.NazivVelicine(velicina))
	switch {
	case drugi == satniKorak.ime:
		return models.SpojDoseg{}, upita("Arhiva za letvu %s ima %s samo po satima. Pozovi ponovno sa step=hourly i najviše %d dan.", st.Name, naziv, najviseDanaSatnog)
	case drugi != "":
		return models.SpojDoseg{}, upita("Arhiva za letvu %s ima %s samo po danima. Pozovi ponovno sa step=daily.", st.Name, naziv)
	case len(dosezi) == 0:
		return models.SpojDoseg{}, NemaPodataka("Arhiva na ovom računalu nema nijedan niz letve %s.", st.Name)
	}
	return models.SpojDoseg{}, NemaPodataka("Arhiva na ovom računalu za letvu %s nema niz: %s. Ima: %s.", st.Name, naziv, popisNizova(dosezi))
}

// popisNizova je „protok (dnevni, od 1. 1. 1990. do 31. 12. 2020.); …”
func popisNizova(dosezi []models.SpojDoseg) string {
	var out []string
	for _, d := range dosezi {
		out = append(out, fmt.Sprintf("%s (%s, od %s do %s)", strings.ToLower(models.NazivVelicine(d.Velicina)), d.Korak, danRijecju(d.Od), danRijecju(d.Do)))
	}
	return strings.Join(out, "; ")
}

// nizArhive je pročitano razdoblje spojenog niza, bez vrijednosti u kvaru
type nizArhive struct {
	doseg       models.SpojDoseg
	korak       korakNiza
	razdoblje   razdoblje
	vrijednosti []models.SpojenaVrijednost // od najstarije
	satiKvara   int
	danaKvara   int
	imaSatni    bool
}

// procitajNiz čita razdoblje niza d i miče vrijednosti mjernog uređaja u
// kvaru
func (iz IzvoriPovijesti) procitajNiz(ctx context.Context, a NizoviArhive, d models.SpojDoseg, k korakNiza, r razdoblje) (nizArhive, error) {
	n := nizArhive{doseg: d, korak: k, razdoblje: r}
	sve, err := a.SpojRaspon(ctx, d.Letva, d.Velicina, k.ime, r.od, r.zadnji(), najviseRedakaArhive, 0, repository.PoVremenu)
	if err != nil {
		return n, err
	}
	slices.Reverse(sve) // arhiva daje najnovije prvo
	izdvojeni, err := a.SatiIzdvojeniVelicine(ctx, d.Letva, d.Velicina, r.od, r.do)
	if err != nil {
		return n, err
	}
	kv := kvarNiza{korak: k, dani: map[string]bool{}}
	sati := map[int64]bool{}
	for _, s := range izdvojeni {
		sati[s.Sat.Unix()] = true
		kv.dani[danZagreba(s.Sat)] = true
	}
	if iz.Oznake != nil {
		if kv.oznake, err = iz.Oznake.ZaLetvu(ctx, d.Letva); err != nil {
			return n, err
		}
	}
	n.vrijednosti = slices.DeleteFunc(slices.Clone(sve), kv.pokriva)
	n.satiKvara = len(sati)
	if svjezih := len(sve) - len(n.vrijednosti); k == satniKorak {
		n.satiKvara += svjezih
	} else {
		n.danaKvara = svjezih
	}
	return n, nil
}

// kvarNiza prepoznaje vrijednosti koje je operater označio kao kvar, a
// arhiva ih još nije izdvojila: to radi noću, a ostalim računalima stiže
// tek paketom.
type kvarNiza struct {
	korak  korakNiza
	oznake []models.KvarUredjaja
	dani   map[string]bool // dani iz kojih je arhiva već izdvojila sate
}

// pokriva javlja je li vrijednost u kvaru. Oznaka vrijedi za žive izvore, a
// ostale arhiva izdvaja sama i samo kad javljaju istu krivu vrijednost.
func (k kvarNiza) pokriva(v models.SpojenaVrijednost) bool {
	return arhiva.JeKvar(v.Izvor) || ziviIzvor(v.Izvor) && slices.ContainsFunc(k.oznake, func(o models.KvarUredjaja) bool {
		return k.podOznakom(o, v.Kad)
	})
}

// podOznakom javlja pokriva li oznaka vrijednost od kad. Dnevna vrijednost
// dana iz kojeg je arhiva već izdvojila sate izračunata je iz ostalih, pa
// vrijedi.
func (k kvarNiza) podOznakom(o models.KvarUredjaja, kad time.Time) bool {
	if k.korak == satniKorak {
		return o.PokrivaOcitanje(kad)
	}
	dan := danZagreba(kad)
	return !k.dani[dan] && danZagreba(o.Od) <= dan && (o.Do == nil || dan <= danZagreba(*o.Do))
}

// ziviIzvor javlja preuzima li izvor program sam s mjernih uređaja, i kad
// mu je vodostaj ispravljen po ručnom očitanju
func ziviIzvor(izvor string) bool {
	return slices.Contains(slices.Collect(maps.Values(svjeza.IzvoriUzivo)), strings.TrimSuffix(izvor, arhiva.NastavakIspravljeno))
}

// odgovor slaže odgovor alata iz pročitanog niza
func (n nizArhive) odgovor(st models.Station, samoSazetak bool) OdgovorNiza {
	out := OdgovorNiza{Station: letvaKratko(st), Page: "/stations/" + st.ID.String() + "/historijat",
		Quantity: strings.ToLower(models.NazivVelicine(n.doseg.Velicina)), Unit: jedinicaNiza(n.doseg.Velicina), Step: n.korak.step,
		From: danZagreba(n.razdoblje.od), To: danZagreba(n.razdoblje.zadnji()),
		Archive:    RazdobljeNiza{n.doseg.Od, n.doseg.Do},
		FaultHours: n.satiKvara, FaultDays: n.danaKvara}
	izvori, oznake := n.izvori()
	out.Sources, out.Summary = izvori, n.sazetak()
	rupe := n.rupe()
	out.Gaps = rupe[:min(len(rupe), najviseRupa)]
	napomene := n.napomene(len(rupe))
	if samoSazetak {
		out.Note = strings.Join(napomene, " ")
		return out
	}
	out.skrati(n.poDanima(oznake), napomene)
	return out
}

// skrati stavlja u odgovor onoliko prvih dana koliko stane
// (NajviseZnakovaSazetog), a u napomenu kako do ostalih
func (o *OdgovorNiza) skrati(dani redom, napomene []string) {
	velicina := func(k int) int {
		o.Values, o.Note = dani[:k], strings.Join(napomene, " ")
		if k < len(dani) {
			o.Note = strings.TrimSpace(fmt.Sprintf("Prikazano je prvih %d od %d dana s vrijednostima; sažetak vrijedi za cijelo razdoblje. "+
				"Za nastavak pozovi ponovno s from=%s i to=%s. %s", k, len(dani), dani[k].kljuc, o.To, o.Note))
		}
		return znakova(o)
	}
	velicina(staneNajvise(len(dani), NajviseZnakovaSazetog, velicina))
}

// jedinicaNiza je jedinica vrijednosti: kota je u metrima, kao drugdje u
// programu
func jedinicaNiza(velicina string) string {
	if velicina == velicinaKote {
		return models.JedinicaKote
	}
	return models.JedinicaVelicine(velicina)
}

// zapis piše vrijednost bez jedinice: kotu u metrima na dvije decimale,
// protok zaokružen kao drugdje (bez točke tisuća, da se ne pročita kao
// decimala), a vodostaj u cijelim cm
func (n nizArhive) zapis(v float64) string {
	switch n.doseg.Velicina {
	case velicinaKote:
		return strings.TrimSuffix(models.KotaTekst(int(math.Round(v))), " "+models.JedinicaKote)
	case velicinaProtoka:
		return strings.Replace(strconv.FormatFloat(models.ZaokruziProtok(v), 'f', -1, 64), ".", ",", 1)
	}
	return strconv.Itoa(int(math.Round(v)))
}

// sazetak su broj vrijednosti i krajnosti; nil bez vrijednosti
func (n nizArhive) sazetak() *SazetakNiza {
	if len(n.vrijednosti) == 0 {
		return nil
	}
	po := func(a, b models.SpojenaVrijednost) int { return cmp.Compare(a.Vrijednost, b.Vrijednost) }
	uz := func(v models.SpojenaVrijednost) VrijednostNiza {
		return VrijednostNiza{Value: n.zapis(v.Vrijednost), At: n.korak.kad(v.Kad)}
	}
	return &SazetakNiza{Count: len(n.vrijednosti), Highest: uz(slices.MaxFunc(n.vrijednosti, po)), Lowest: uz(slices.MinFunc(n.vrijednosti, po))}
}

// izvorVrste je izvor s vrstom vrijednosti: isti izvor daje i dnevni
// srednjak i jutarnje očitanje
type izvorVrste struct{ izvor, vrsta string }

// izvori su izvori razdoblja, najčešći prvi, i oznaka koju svaki dobiva uz
// vrijednost (najčešći praznu)
func (n nizArhive) izvori() ([]IzvorNiza, map[izvorVrste]string) {
	po := map[izvorVrste]*IzvorNiza{}
	var redoslijed []izvorVrste
	for _, v := range n.vrijednosti {
		k := izvorVrste{v.Izvor, v.Vrsta}
		x := po[k]
		if x == nil {
			x = &IzvorNiza{Source: nazivIzvoraNiza(v.Izvor), Kind: nazivVrsteNiza(v.Vrsta), Origin: podrijetloNiza(v.Izvor), From: danZagreba(v.Kad)}
			po[k], redoslijed = x, append(redoslijed, k)
		}
		x.Count++
		x.To = danZagreba(v.Kad)
	}
	slices.SortStableFunc(redoslijed, func(a, b izvorVrste) int { return po[b].Count - po[a].Count })
	oznake := map[izvorVrste]string{}
	var out []IzvorNiza
	for i, k := range redoslijed {
		po[k].Mark = "bez oznake"
		if i > 0 {
			po[k].Mark = fmt.Sprintf("[%d]", i+1)
			oznake[k] = " " + po[k].Mark
		}
		out = append(out, *po[k])
	}
	return out, oznake
}

// nazivIzvoraNiza je izvor kao na historijatu letve; ručni upis iz programa
// ondje ima samo šifru
func nazivIzvoraNiza(izvor string) string {
	if arhiva.RucniIzvor(izvor) {
		return "očitanje s letve upisano u programu"
	}
	return models.NazivIzvora(izvor)
}

// nazivVrsteNiza je koja je to vrijednost sata ili dana
func nazivVrsteNiza(vrsta string) string {
	if vrsta == "trenutna" {
		return "vrijednost u tom satu"
	}
	return models.NazivVrste(vrsta)
}

// podrijetloNiza je kako je vrijednost izvora nastala
func podrijetloNiza(izvor string) string {
	switch {
	case arhiva.JeIspravljeno(izvor):
		return "ispravljeno po ručnom očitanju"
	case izvor == arhiva.IzvorPreracunaRucnog:
		return "ručno, preračunato"
	case arhiva.RucniIzvor(izvor):
		return "ručno"
	case arhiva.JePreracun(izvor):
		return "preračunato"
	}
	return "izmjereno"
}

// poDanima su vrijednosti po danima, od najstarijeg: dnevna je tekst, a
// satne su objekt sa satom kao ključem
func (n nizArhive) poDanima(oznake map[izvorVrste]string) redom {
	var out redom
	for _, v := range n.vrijednosti {
		tekst := n.zapis(v.Vrijednost) + oznake[izvorVrste{v.Izvor, v.Vrsta}]
		dan := danZagreba(v.Kad)
		if n.korak == dnevniKorak {
			out = append(out, parRedom{dan, tekst})
			continue
		}
		if len(out) == 0 || out[len(out)-1].kljuc != dan {
			out = append(out, parRedom{dan, redom(nil)})
		}
		zadnji := &out[len(out)-1]
		zadnji.v = append(zadnji.v.(redom), parRedom{satKljucem(v.Kad), tekst})
	}
	return out
}

// satKljucem je „07” ili „07:10” kad vrijednost nije u punom satu. Sat koji
// se u jesen ponovi dobije i računanje vremena, da se ključ ne ponovi.
func satKljucem(t time.Time) string {
	z := t.In(models.Zagreb)
	s := strings.TrimSuffix(z.Format("15:04"), ":00")
	oblik := "2006-01-02 15"
	switch z.Format(oblik) {
	case z.Add(time.Hour).Format(oblik):
		return s + " ljetno"
	case z.Add(-time.Hour).Format(oblik):
		return s + " zimsko"
	}
	return s
}

// rupe su dani ili sati bez vrijednosti unutar onoga što arhiva pokriva;
// prije početka i poslije kraja niza rupa nema
func (n nizArhive) rupe() []RupaNiza {
	prvi, zadnji, ima := n.rubovi()
	if !ima {
		return nil
	}
	var out []RupaNiza
	dodaj := func(od, do int64) {
		if od <= do {
			out = append(out, RupaNiza{From: n.korak.uBroj(od), To: n.korak.uBroj(do), Missing: int(do - od + 1)})
		}
	}
	iduci := prvi
	for _, v := range n.vrijednosti {
		b := n.korak.broj(v.Kad)
		dodaj(iduci, min(b-1, zadnji))
		iduci = max(iduci, b+1)
	}
	dodaj(iduci, zadnji)
	return out
}

// rubovi su redni brojevi prvog i zadnjeg dana ili sata koje arhiva u
// razdoblju pokriva; ima je netočno kad ne pokriva nijedan. Doseg niza je po
// danima, pa satni na svom prvom danu počinje prvom vrijednošću, a na
// zadnjem završava zadnjom.
func (n nizArhive) rubovi() (prvi, zadnji int64, ima bool) {
	od, errOd := time.ParseInLocation(time.DateOnly, max(danZagreba(n.razdoblje.od), n.doseg.Od), models.Zagreb)
	do, errDo := time.ParseInLocation(time.DateOnly, min(danZagreba(n.razdoblje.zadnji()), n.doseg.Do), models.Zagreb)
	if errOd != nil || errDo != nil || do.Before(od) {
		return 0, 0, false
	}
	prvi, zadnji = n.korak.broj(od), n.korak.broj(do.AddDate(0, 0, 1).Add(-time.Hour))
	if len(n.vrijednosti) == 0 {
		return prvi, zadnji, true
	}
	if v := n.vrijednosti[0]; danZagreba(v.Kad) == n.doseg.Od {
		prvi = n.korak.broj(v.Kad)
	}
	if v := n.vrijednosti[len(n.vrijednosti)-1]; danZagreba(v.Kad) == n.doseg.Do {
		zadnji = n.korak.broj(v.Kad)
	}
	return prvi, zadnji, true
}

// napomene su rečenice uz niz: što arhiva ne pokriva, kvar, vrh unutar dana
// i koliko je rupa izostavljeno iz popisa
func (n nizArhive) napomene(rupa int) []string {
	var out []string
	dodaj := func(uvjet bool, oblik string, a ...any) {
		if uvjet {
			out = append(out, fmt.Sprintf(oblik, a...))
		}
	}
	ima := len(n.vrijednosti) > 0
	dodaj(!ima, "U arhivi za to razdoblje nema vrijednosti.")
	dodaj(danZagreba(n.razdoblje.od) < n.doseg.Od, "Niz u arhivi počinje %s", danRijecju(n.doseg.Od))
	dodaj(danZagreba(n.razdoblje.zadnji()) > n.doseg.Do, "Niz u arhivi završava %s Zadnjih %d dana daje get_readings.", danRijecju(n.doseg.Do), danaUBazi)
	dodaj(n.satiKvara > 0, "Vrijednosti mjernog uređaja u kvaru nisu u nizu (sati: %d). Gdje je drugi izvor imao dobru vrijednost, stoji ona.", n.satiKvara)
	dodaj(n.danaKvara > 0, "Izostavljene su dnevne vrijednosti iz dana za koje je operater označio kvar mjernog uređaja (dana: %d).", n.danaKvara)
	dodaj(ima && n.korak == dnevniKorak && n.imaSatni, "Dnevna vrijednost nije vrh dana: unutar dana moglo je biti i više i niže. Po satima: step=hourly, najviše %d dan.", najviseDanaSatnog)
	dodaj(rupa > najviseRupa, "Rupa je ukupno %d, a u gaps je prvih %d.", rupa, najviseRupa)
	return out
}
