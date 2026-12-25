package service

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"gocop/internal/models"
)

// Ugroženo područje stiže iz Privitka kao rečenica, a program ga treba kao
// vezu na registar: "**Osječko-baranjska**; Draž: Draž, Gajić, Topolje".
// Prepisivanje rukom znači šest odabira po poddionici, puta 465 dionica, pa se
// isplati upariti ono što se dade upariti jednoznačno, a ostalo pošteno
// prijaviti — pogođeno naselje krivo upisano gore je od nijednog.

// PrijedlogUgrozeno je ono što se iz rečenice dalo pročitati.
type PrijedlogUgrozeno struct {
	Territories   []models.PartTerritory `json:"territories"`
	Labels        []string               `json:"labels"` // natpis za svaku vezu, istim redom
	Nerazrijeseno []string               `json:"nerazrijeseno"`
	Poruka        string                 `json:"poruka"`
}

var reZupanija = regexp.MustCompile(`\*\*([^*]+)\*\*`)

type dioZupanije struct {
	naziv string
	rep   string
}

func dijeloviPoZupanijama(tekst string) (prije string, dijelovi []dioZupanije) {
	mjesta := reZupanija.FindAllStringSubmatchIndex(tekst, -1)
	if len(mjesta) == 0 {
		return "", nil
	}
	prije = tekst[:mjesta[0][0]]
	dijelovi = make([]dioZupanije, 0, len(mjesta))
	for i, m := range mjesta {
		kraj := len(tekst)
		if i+1 < len(mjesta) {
			kraj = mjesta[i+1][0]
		}
		dijelovi = append(dijelovi, dioZupanije{
			naziv: ocisti(tekst[m[2]:m[3]]),
			rep:   tekst[m[1]:kraj],
		})
	}
	return prije, dijelovi
}

func nadjiZupaniju(counties []models.County, naziv string) *models.County {
	trazeno := kljucZupanije(naziv)
	for i := range counties {
		if kljucZupanije(counties[i].Name) == trazeno {
			return &counties[i]
		}
	}
	return nil
}

func (p *PrijedlogUgrozeno) dodajVezu(vidjeno map[string]bool, t models.PartTerritory, label string) {
	k := kljucTeritorija(t)
	if vidjeno[k] {
		return
	}
	vidjeno[k] = true
	p.Territories = append(p.Territories, t)
	p.Labels = append(p.Labels, label)
}

// stavkaUgrozenog je jedan zapis iz repa županije: ili slobodno ime mjesta
// (bez općine), ili općina/grad s popisom svojih naselja (iza dvotočke ili u
// zagradi).
type stavkaUgrozenog struct {
	opcina  string
	naselja []string
}

type indeksZupanije struct {
	zupanija       *models.County
	poNazivu       map[string][]models.Settlement
	poOpcini       map[int]map[string][]models.Settlement
	opcinaPoNazivu map[string][]models.Municipality
	imeOpcine      map[int]string
}

func noviIndeksZupanije(zupanija *models.County, naselja []models.Settlement, opcine []models.Municipality) *indeksZupanije {
	idx := &indeksZupanije{
		zupanija:       zupanija,
		poNazivu:       map[string][]models.Settlement{},
		poOpcini:       map[int]map[string][]models.Settlement{},
		opcinaPoNazivu: map[string][]models.Municipality{},
		imeOpcine:      map[int]string{},
	}
	for _, n := range naselja {
		k := kljuc(n.Name)
		idx.poNazivu[k] = append(idx.poNazivu[k], n)
		if idx.poOpcini[n.MunicipalityID] == nil {
			idx.poOpcini[n.MunicipalityID] = map[string][]models.Settlement{}
		}
		idx.poOpcini[n.MunicipalityID][k] = append(idx.poOpcini[n.MunicipalityID][k], n)
	}
	for _, o := range opcine {
		idx.opcinaPoNazivu[kljuc(o.Name)] = append(idx.opcinaPoNazivu[kljuc(o.Name)], o)
		idx.imeOpcine[o.ID] = o.Name
	}
	return idx
}

func (idx *indeksZupanije) nadjiOpcinu(naziv string) *models.Municipality {
	k := kljuc(naziv)
	if o := idx.opcinaPoNazivu[k]; len(o) == 1 {
		return &o[0]
	}
	if rest, ok := strings.CutPrefix(k, "općina "); ok {
		return idx.nadjiOpcinuPoVrsti(rest, "OPCINA")
	}
	if rest, ok := strings.CutPrefix(k, "grad "); ok {
		return idx.nadjiOpcinuPoVrsti(rest, "GRAD")
	}
	return nil
}

func (idx *indeksZupanije) nadjiOpcinuPoVrsti(naziv, vrsta string) *models.Municipality {
	var nadjene []models.Municipality
	for _, o := range idx.opcinaPoNazivu[strings.TrimSpace(naziv)] {
		if strings.EqualFold(o.Type, vrsta) {
			nadjene = append(nadjene, o)
		}
	}
	if len(nadjene) == 1 {
		return &nadjene[0]
	}
	return nil
}

func (idx *indeksZupanije) dodajNaselje(vidjeno map[string]bool, out *PrijedlogUgrozeno, n models.Settlement) {
	id := n.ID
	out.dodajVezu(vidjeno, models.PartTerritory{CountyID: idx.zupanija.ID, MunicipalityID: n.MunicipalityID, SettlementID: &id},
		models.TerritoryLabel(n.Name, "", idx.imeOpcine[n.MunicipalityID], idx.zupanija.Name))
}

func (idx *indeksZupanije) dodajOpcinu(vidjeno map[string]bool, out *PrijedlogUgrozeno, o models.Municipality) {
	out.dodajVezu(vidjeno, models.PartTerritory{CountyID: idx.zupanija.ID, MunicipalityID: o.ID},
		models.TerritoryLabel("", o.Type, o.Name, idx.zupanija.Name))
}

func (idx *indeksZupanije) razrijesiSlobodno(ime string, vidjeno map[string]bool, out *PrijedlogUgrozeno) {
	if n, ok := idx.poNazivu[kljuc(ime)]; ok && len(n) == 1 {
		idx.dodajNaselje(vidjeno, out, n[0])
		return
	}
	if o := idx.nadjiOpcinu(ime); o != nil {
		idx.dodajOpcinu(vidjeno, out, *o)
		return
	}
	out.Nerazrijeseno = append(out.Nerazrijeseno, ime)
}

func (idx *indeksZupanije) razrijesiNaseljeUOpcini(opcID int, ime string, vidjeno map[string]bool, out *PrijedlogUgrozeno) {
	k := kljuc(ime)
	if opcID != 0 {
		if n := idx.poOpcini[opcID][k]; len(n) == 1 {
			idx.dodajNaselje(vidjeno, out, n[0])
			return
		}
	}
	if n := idx.poNazivu[k]; len(n) == 1 {
		idx.dodajNaselje(vidjeno, out, n[0])
		return
	}
	out.Nerazrijeseno = append(out.Nerazrijeseno, ime)
}

func (idx *indeksZupanije) razrijesiStavku(st stavkaUgrozenog, vidjeno map[string]bool, out *PrijedlogUgrozeno) {
	if st.opcina == "" {
		for _, ime := range st.naselja {
			idx.razrijesiSlobodno(ime, vidjeno, out)
		}
		return
	}
	o := idx.nadjiOpcinu(st.opcina)
	if len(st.naselja) == 0 {
		if o != nil {
			idx.dodajOpcinu(vidjeno, out, *o)
		} else {
			out.Nerazrijeseno = append(out.Nerazrijeseno, st.opcina)
		}
		return
	}
	opcID := 0
	if o != nil {
		opcID = o.ID
	} else {
		out.Nerazrijeseno = append(out.Nerazrijeseno, st.opcina)
	}
	for _, ime := range st.naselja {
		idx.razrijesiNaseljeUOpcini(opcID, ime, vidjeno, out)
	}
}

func (s *TerritoryService) razrijesiDioZupanije(ctx context.Context, zupanija *models.County, rep string, vidjeno map[string]bool, out *PrijedlogUgrozeno) error {
	naselja, err := s.ListSettlements(ctx, 0, zupanija.ID, "")
	if err != nil {
		return err
	}
	opcine, err := s.ListMunicipalities(ctx, zupanija.ID, "", "")
	if err != nil {
		return err
	}
	idx := noviIndeksZupanije(zupanija, naselja, opcine)
	for _, st := range rasclaniRep(rep) {
		idx.razrijesiStavku(st, vidjeno, out)
	}
	return nil
}

// RazrijesiUgrozeno pretvara zapis iz dokumentacije u veze na registar.
// Uparuje se samo jednoznačno: naselje koje se u toj županiji zove istim
// imenom više puta ostaje nerazriješeno, kao i sve što u registru ne postoji.
func (s *TerritoryService) RazrijesiUgrozeno(ctx context.Context, tekst string) (PrijedlogUgrozeno, error) {
	var out PrijedlogUgrozeno
	tekst = strings.TrimSpace(tekst)
	if tekst == "" {
		out.Poruka = "nema zapisa u dokumentaciji"
		return out, nil
	}

	prije, dijelovi := dijeloviPoZupanijama(tekst)
	if len(dijelovi) == 0 {
		out.Poruka = "u zapisu nema županije, pa se naselja nemaju uz što vezati"
		return out, nil
	}
	out.Nerazrijeseno = append(out.Nerazrijeseno, imena(prije)...)

	counties, err := s.ListCounties(ctx)
	if err != nil {
		return PrijedlogUgrozeno{}, err
	}

	vidjeno := map[string]bool{}
	var poruke []string
	for _, dio := range dijelovi {
		zupanija := nadjiZupaniju(counties, dio.naziv)
		if zupanija == nil {
			poruke = append(poruke, fmt.Sprintf("županija %q nije u registru", dio.naziv))
			if len(dijelovi) > 1 {
				out.Nerazrijeseno = append(out.Nerazrijeseno, imena(dio.rep)...)
			}
			continue
		}
		if err := s.razrijesiDioZupanije(ctx, zupanija, dio.rep, vidjeno, &out); err != nil {
			return PrijedlogUgrozeno{}, err
		}
	}
	out.Poruka = strings.Join(poruke, "; ")
	return out, nil
}

// podijeliIzvanZagrada dijeli tekst na razdjelnicima samo kad su izvan zagrada.
func podijeliIzvanZagrada(s, razdjelnici string) []string {
	var out []string
	dubina, pocetak := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			dubina++
		case ')':
			if dubina > 0 {
				dubina--
			}
		default:
			if dubina == 0 && strings.IndexByte(razdjelnici, s[i]) >= 0 {
				out = append(out, s[pocetak:i])
				pocetak = i + 1
			}
		}
	}
	return append(out, s[pocetak:])
}

// indeksIzvanZagrada nalazi prvo pojavljivanje znaka izvan zagrada.
func indeksIzvanZagrada(s string, znak byte) int {
	dubina := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			dubina++
		case ')':
			if dubina > 0 {
				dubina--
			}
		case znak:
			if dubina == 0 {
				return i
			}
		}
	}
	return -1
}

func rasclaniRep(rep string) []stavkaUgrozenog {
	var out []stavkaUgrozenog
	for _, dio := range podijeliIzvanZagrada(rep, ";\n") {
		if strings.TrimSpace(dio) == "" {
			continue
		}
		out = append(out, rasclaniKlauzu(dio)...)
	}
	return out
}

func rasclaniKlauzu(dio string) []stavkaUgrozenog {
	i := indeksIzvanZagrada(dio, ':')
	if i < 0 {
		return rasclaniBezDvotocke(dio)
	}
	lijevo, desno := dio[:i], dio[i+1:]
	if ocisti(lijevo) == "" {
		return rasclaniKlauzu(desno)
	}
	var out []stavkaUgrozenog
	dijeloviLijevo := podijeliIzvanZagrada(lijevo, ",")
	for _, pred := range dijeloviLijevo[:len(dijeloviLijevo)-1] {
		out = append(out, rasclaniBezDvotocke(pred)...)
	}
	opc := ocisti(dijeloviLijevo[len(dijeloviLijevo)-1])
	return append(out, rasclaniDesno(opc, desno)...)
}

func rasclaniDesno(opc, desno string) []stavkaUgrozenog {
	j := indeksIzvanZagrada(desno, ':')
	if j < 0 {
		return []stavkaUgrozenog{{opcina: opc, naselja: imena(desno)}}
	}
	prije := podijeliIzvanZagrada(desno[:j], ",")
	if len(prije) <= 1 {
		out := []stavkaUgrozenog{{opcina: opc}}
		return append(out, rasclaniKlauzu(desno)...)
	}
	naselja := imena(strings.Join(prije[:len(prije)-1], ","))
	out := []stavkaUgrozenog{{opcina: opc, naselja: naselja}}
	return append(out, rasclaniKlauzu(prije[len(prije)-1]+":"+desno[j+1:])...)
}

func rasclaniBezDvotocke(dio string) []stavkaUgrozenog {
	var out []stavkaUgrozenog
	for _, x := range podijeliIzvanZagrada(dio, ",") {
		out = append(out, rasclaniElement(strings.TrimSpace(x))...)
	}
	return out
}

func rasclaniElement(x string) []stavkaUgrozenog {
	i := strings.IndexByte(x, '(')
	j := strings.LastIndexByte(x, ')')
	if i < 0 || j <= i {
		if ime := ocisti(x); ime != "" {
			return []stavkaUgrozenog{{naselja: []string{ime}}}
		}
		return nil
	}
	var out []stavkaUgrozenog
	opc := ocisti(x[:i])
	unutra := imena(x[i+1 : j])
	if opc != "" {
		out = append(out, stavkaUgrozenog{opcina: opc, naselja: unutra})
	} else {
		for _, ime := range unutra {
			out = append(out, stavkaUgrozenog{naselja: []string{ime}})
		}
	}
	if rep := ocisti(x[j+1:]); rep != "" {
		out = append(out, rasclaniBezDvotocke(rep)...)
	}
	return out
}

// imena vadi nazive iz dijela zapisa, razdvajajući ih po zarezima, točka-zarezima,
// dvotočjima, novim redovima i zagradama.
func imena(rep string) []string {
	rep = strings.NewReplacer(";", ",", ":", ",", "\n", ",", "(", ",", ")", ",").Replace(rep)
	var out []string
	for _, dio := range strings.Split(rep, ",") {
		if d := ocisti(dio); d != "" {
			out = append(out, d)
		}
	}
	return out
}

func ocisti(s string) string {
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(s), "*;:.-"))
}

// kljuc uspoređuje nazive bez obzira na velika slova i višestruke razmake
func kljuc(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

// kljucZupanije usput miče riječ "županija": registar vodi "Osječko-baranjska
// županija", a Privitak piše samo "Osječko-baranjska".
func kljucZupanije(s string) string {
	return strings.TrimSpace(strings.TrimSuffix(kljuc(s), "županija"))
}

// kljucTeritorija razlikuje veze po vrijednostima. Broj naselja se mora
// odčitati iz pokazivača: uspoređivanje samih pokazivača gleda adrese, pa je
// isto naselje dvaput ulazilo u popis kad ga zapis spomene i kao općinu i kao
// naselje ("Draž: Draž, Gajić").
func kljucTeritorija(t models.PartTerritory) string {
	naselje := 0
	if t.SettlementID != nil {
		naselje = *t.SettlementID
	}
	return fmt.Sprintf("%d/%d/%d", t.CountyID, t.MunicipalityID, naselje)
}
