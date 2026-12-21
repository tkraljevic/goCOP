package analiza

import (
	"cmp"
	"database/sql"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/oborine"
	"gocop/internal/prognoza"
)

// Dnevna oborina točaka i kiša međuslivova. U izvozu za rad o modelu kišu
// međusliva računala je zasebna skripta po pravilima programa; paket je
// računa sam, iz istih dnevnih vrijednosti točaka koje piše u
// oborina_tocke_dnevno.csv.gz, pa vrijednost u kvaru ne ulazi ni u kišu.
// Račun je isti kao u prognozi (DnevneOborine i UkupneDnevneOborine): dan
// međusliva je težinski srednjak točaka koje taj dan imaju oborinu, a
// vrijednost ima samo kad te točke nose barem pola težine međusliva.

// prefiksTocke je početak šifre izvedene točke u arhivi.
const prefiksTocke = "k-"

const sekundiDana = 86400

// velicineTocke su dnevne veličine točke: na letvi točke oborina, snijeg i
// temperatura zraka, a na letvi SNOWGRID-a oko nje snijeg na tlu.
var velicineTocke = []string{"oborina", "snijeg", "temperatura-zraka", oborine.VelicinaSnijega}

// oborineTocaka su točke u paketu i zbrojevi kiše po međuslivu.
type oborineTocaka struct {
	kodovi     []string                           // šifre točaka s nizom u arhivi, poredane
	letve      map[string]bool                    // letve točaka u arhivi
	tocke      []models.Kisomjer                  // točke kiše međusliva, po međuslivu i šifri
	racun      map[string]prognoza.OborinskaTocka // iste, kako ih čita račun, po šifri
	tezina     map[string]float64                 // zbroj težina točaka po međuslivu
	dani       map[string]map[int64]*danSliva     // međusliv → redni dan UTC → zbroj
	saOborinom map[string]bool                    // točke s dnevnom oborinom u paketu
}

// danSliva je zbroj jednog dana međusliva: oborina kakva je pala i kakva
// ulazi u model, pomnožene težinom točke, s težinom i brojem točaka.
type danSliva struct {
	palo, uModel, tezina float64
	tocaka               int
}

func noveOborineTocaka() *oborineTocaka {
	return &oborineTocaka{letve: map[string]bool{}, racun: map[string]prognoza.OborinskaTocka{},
		tezina: map[string]float64{}, dani: map[string]map[int64]*danSliva{}, saOborinom: map[string]bool{}}
}

// pripremi uzme točke kiše međusliva iz registra i letve točaka iz arhive:
// izvedene točke (k-…), točke iz registra i SNOWGRID oko njih.
func (o *oborineTocaka) pripremi(registar []models.Kisomjer, imaPodatke map[string]bool) {
	o.tocke = tockeKise(registar)
	for _, k := range o.tocke {
		t := oborinskaTocka(k)
		o.racun[t.Code] = t
		if t.Tezina > 0 {
			o.tezina[t.Sliv] += t.Tezina
		}
	}
	kodovi := map[string]bool{}
	for l := range imaPodatke {
		kod := strings.TrimPrefix(l, oborine.LetvaSnijega(""))
		if _, uRegistru := o.racun[kod]; uRegistru || strings.HasPrefix(kod, prefiksTocke) {
			o.letve[l] = true
			kodovi[kod] = true
		}
	}
	o.kodovi = slices.Sorted(maps.Keys(kodovi))
}

// tockeKise su točke iz registra koje ulaze u kišu međusliva, kao u
// prognozi (OborinskeTocke): aktivne, u međuslivu, a nisu stvarni
// kišomjeri. Točka bez težine stoji u tocke.csv, ali ne ulazi u račun.
func tockeKise(registar []models.Kisomjer) []models.Kisomjer {
	var out []models.Kisomjer
	for _, k := range registar {
		if k.Aktivan && k.Sliv != "" && k.Vrsta != models.KisomjerStvarni {
			out = append(out, k)
		}
	}
	slices.SortFunc(out, func(a, b models.Kisomjer) int {
		return cmp.Or(cmp.Compare(a.Sliv, b.Sliv), cmp.Compare(a.Code, b.Code))
	})
	return out
}

// oborinskaTocka je točka registra kako je čita račun; prazno polje je 0,
// kao COALESCE u OborinskeTocke.
func oborinskaTocka(k models.Kisomjer) prognoza.OborinskaTocka {
	return prognoza.OborinskaTocka{Code: k.Code, Sliv: k.Sliv, Tezina: iliNula(k.Tezina), Pojas: k.Pojas,
		Visina: iliNula(k.Visina), SrednjaVisina: iliNula(k.SrednjaVisina)}
}

func iliNula(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

var glavaOborineTocaka = []string{"code", "dan_utc", "velicina", "vrijednost", "izvor", "vrsta", "tocnost", "kakvoca"}

// oborinaTocaka piše dnevne nizove točaka bez vrijednosti u kvaru i usput
// zbraja kišu međuslivova.
func (s *slaganje) oborinaTocaka(p *pisac) error {
	for _, kod := range s.ob.kodovi {
		if err := s.ctx.Err(); err != nil {
			return err
		}
		dani, err := s.daniTocke(kod)
		if err != nil {
			return fmt.Errorf("točka %s: %w", kod, err)
		}
		for _, d := range dani {
			p.red(kod, datum(d.t), d.velicina, broj(d.v), d.izvor, d.vrsta, broj(d.tocnost), kakvoca(d.izvor))
			s.uIzvozu[d.izvor] = true
		}
		s.ob.dodajTocku(kod, dani, s.u.Snijeg)
	}
	return nil
}

// daniTocke su dnevne vrijednosti točke i SNOWGRID-a oko nje, redom dana i
// veličine; za isti dan i veličinu najprije letva točke.
func (s *slaganje) daniTocke(kod string) ([]dnevnaVrijednost, error) {
	var out []dnevnaVrijednost
	for _, letva := range []string{kod, oborine.LetvaSnijega(kod)} {
		if !s.ob.letve[letva] {
			continue
		}
		for _, vel := range velicineTocke {
			if err := s.dnevniNizTocke(letva, vel, &out); err != nil {
				return nil, fmt.Errorf("%s %s: %w", letva, vel, err)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b dnevnaVrijednost) int {
		return cmp.Or(cmp.Compare(a.t, b.t), cmp.Compare(a.velicina, b.velicina))
	})
	return out, nil
}

// dnevniNizTocke doda dnevne vrijednosti niza koje popis kvarova ne pogađa.
func (s *slaganje) dnevniNizTocke(letva, vel string, out *[]dnevnaVrijednost) error {
	if err := s.oznaciSateUKvaru(letva, vel); err != nil {
		return err
	}
	return s.redovi(upitDnevnog, func(r *sql.Rows) error {
		d, ostaje, err := s.citajDnevni(r, letva, vel)
		if ostaje {
			*out = append(*out, d)
		}
		return err
	}, letva, vel)
}

// dodajTocku pribroji točku kiši njezina međusliva: oborinu kakva je pala i
// kakva ulazi u model, za svaki dan s oborinom.
func (o *oborineTocaka) dodajTocku(kod string, dani []dnevnaVrijednost, snijeg prognoza.PostavkeSnijega) {
	n := poVelicinama(dani)
	o.saOborinom[kod] = len(n["oborina"]) > 0
	t, ima := o.racun[kod]
	if !ima || t.Tezina <= 0 {
		return
	}
	uModel := uModelTocke(n, snijeg.ZaTocku(t))
	sliv := o.dani[t.Sliv]
	if sliv == nil {
		sliv = map[int64]*danSliva{}
		o.dani[t.Sliv] = sliv
	}
	for d, v := range n["oborina"] {
		z := sliv[d]
		if z == nil {
			z = &danSliva{}
			sliv[d] = z
		}
		z.palo += t.Tezina * v
		z.uModel += t.Tezina * uModel[d]
		z.tezina += t.Tezina
		z.tocaka++
	}
}

// poVelicinama: veličina → redni dan UTC → vrijednost.
func poVelicinama(dani []dnevnaVrijednost) map[string]map[int64]float64 {
	out := map[string]map[int64]float64{}
	for _, d := range dani {
		if out[d.velicina] == nil {
			out[d.velicina] = map[int64]float64{}
		}
		out[d.velicina][arhiva.PocetakDana(d.t)/sekundiDana] = d.v
	}
	return out
}

// uModelTocke je oborina točke kakva ulazi u model, kao u prognozi: s
// modelom snijega kiša i otopljeno, dan po dan od prvog dana s oborinom, a
// bez njega oborina kakva je pala.
func uModelTocke(n map[string]map[int64]float64, p prognoza.PostavkeSnijega) map[int64]float64 {
	ob := n["oborina"]
	if !p.Ukljucen {
		return ob
	}
	out := make(map[int64]float64, len(ob))
	zaliha := 0.0
	for _, d := range slices.Sorted(maps.Keys(ob)) {
		sn, imaS := n["snijeg"][d]
		te, imaT := n["temperatura-zraka"][d]
		dan := prognoza.DanOborine{Oborina: ob[d], Snijeg: sn, Temperatura: te, ImaSnijega: imaS && imaT}
		var palo, topi float64
		zaliha, palo, topi = p.Korak(p.Poravnaj(zaliha, n[oborine.VelicinaSnijega], d), dan)
		out[d] = dan.Oborina - palo + topi
	}
	return out
}

var glavaKiseSlivova = []string{"sliv", "dan_utc", "palo_mm", "u_model_mm", "n_tocaka", "udio_tezine"}

// kisaSlivova piše kišu međuslivova po danu. Dan kad točke s oborinom nose
// manje od pola težine međusliva prognoza nema, pa su vrijednosti prazne.
func (s *slaganje) kisaSlivova(p *pisac) error {
	for _, sliv := range slices.Sorted(maps.Keys(s.ob.dani)) {
		ukupno := s.ob.tezina[sliv]
		for _, d := range slices.Sorted(maps.Keys(s.ob.dani[sliv])) {
			z := s.ob.dani[sliv][d]
			palo, uModel := "", ""
			if z.tezina >= ukupno/2 {
				palo, uModel = broj(z.palo/z.tezina), broj(z.uModel/z.tezina)
			}
			p.red(sliv, datum(d*sekundiDana), palo, uModel, strconv.Itoa(z.tocaka), broj(math.Round(z.tezina/ukupno*1e6)/1e6))
		}
	}
	return nil
}

var glavaTocaka = []string{"code", "sliv", "tezina", "visina", "pojas", "srednja_visina", "km2", "vrsta", "izvor",
	"aktivan", "latitude", "longitude", "napomena", "naziv", "u_izvozu"}

// pisiTocke piše točke kiše međusliva iz registra; u_izvozu kaže ima li
// točka dnevnu oborinu u paketu.
func (s *slaganje) pisiTocke(p *pisac) error {
	for _, k := range s.ob.tocke {
		p.red(k.Code, k.Sliv, pbroj(k.Tezina), pbroj(k.Visina), k.Pojas, pbroj(k.SrednjaVisina), pbroj(k.Km2),
			cmp.Or(k.Vrsta, models.KisomjerIzvedeni), k.Izvor, logicki(k.Aktivan), broj(k.Latitude), broj(k.Longitude),
			jedanRed(k.Napomena), jedanRed(k.Naziv), logicki(s.ob.saOborinom[k.Code]))
	}
	return nil
}
