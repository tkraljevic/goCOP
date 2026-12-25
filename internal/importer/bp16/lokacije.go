package bp16

import (
	"context"
	"fmt"
	"strings"

	"gocop/internal/hydro"
	"gocop/internal/importer/ugovor"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Lokacije radova iz evidencije: voda ili nasip iz zbirke vode ide na
// lokaciju održavanja koju goCOP već ima, a ako je nema, uvoz je stvori
// zajedno s vodom ili nasipom u registru.

// zapisRegistra je lokacija ili nasip koji goCOP već ima
type zapisRegistra struct{ id, naziv string }

// popisNaziva traži zapis registra po nazivu
type popisNaziva struct {
	nazivi     map[string]string          // po oznaci
	puni       map[string]zapisRegistra   // naziv s pojašnjenjem iz zagrade
	bezZagrade map[string][]zapisRegistra // naziv bez zagrade
}

func noviPopisNaziva() popisNaziva {
	return popisNaziva{nazivi: map[string]string{}, puni: map[string]zapisRegistra{}, bezZagrade: map[string][]zapisRegistra{}}
}

// pojasnjenje je tekst iz zagrade u nazivu, za usporedbu
func pojasnjenje(naziv string) string {
	return strings.ToLower(hydro.FoldDiacritics(strings.TrimSpace(hydro.Qualifier(naziv))))
}

// puniKljuc je ključ naziva s pojašnjenjem iz zagrade: „Kanal Uzorak
// (Istok)” i „Kanal Uzorak (Zapad)” dvije su vode
func puniKljuc(naziv string) string {
	return ugovor.MatchKey(naziv) + " (" + pojasnjenje(naziv) + ")"
}

func (p popisNaziva) dodaj(z zapisRegistra) {
	p.nazivi[z.id], p.puni[puniKljuc(z.naziv)] = z.naziv, z
	k := ugovor.MatchKey(z.naziv)
	p.bezZagrade[k] = append(p.bezZagrade[k], z)
}

// nadji traži zapis istog naziva. Naziv koji se razlikuje samo pojašnjenjem u
// zagradi vrijedi kad pojašnjenje ima samo jedan od njih, a zapis takvog
// naziva je jedini; samoPuni to isključi.
func (p popisNaziva) nadji(naziv string, samoPuni bool) (zapisRegistra, bool) {
	if z, ima := p.puni[puniKljuc(naziv)]; ima {
		return z, true
	}
	slicni := p.bezZagrade[ugovor.MatchKey(naziv)]
	if samoPuni || len(slicni) != 1 {
		return zapisRegistra{}, false
	}
	return slicni[0], pojasnjenje(naziv) == "" || pojasnjenje(slicni[0].naziv) == ""
}

// lokacijeRadova nalaze i stvaraju lokacije za upise dnevnika
type lokacijeRadova struct {
	ctx         context.Context
	deps        JournalDeps
	rep         *JournalReport
	sektor      string
	vode        map[int]vodaRow
	uEvidenciji map[string]map[string]bool // naziv bez zagrade → puni nazivi u evidenciji
	postoje     popisNaziva                // lokacije održavanja područja
	nasipi      popisNaziva
	sifre       map[string]bool   // zauzete šifre voda
	izBP16      map[string]string // šifra vode koju je uvoz upisao, po službenom nazivu
	nadjene     map[int]string    // lokacija po oznaci vode; prazno: upis ostaje bez nje
	opisane     map[string]bool   // spojeni nazivi koji su već u izvješću
}

// citajLokacije čita što registar već ima. Bez popisa nasipa i voda uvoz bi
// upisao nasip drugi put, a vodi dao zauzetu šifru, pa greška čitanja
// prekida uvoz.
func citajLokacije(ctx context.Context, deps JournalDeps, rep *JournalReport, sektor string, vode []vodaRow) (*lokacijeRadova, error) {
	l := &lokacijeRadova{ctx: ctx, deps: deps, rep: rep, sektor: sektor, vode: map[int]vodaRow{}, uEvidenciji: map[string]map[string]bool{},
		postoje: noviPopisNaziva(), nasipi: noviPopisNaziva(), sifre: map[string]bool{}, izBP16: map[string]string{}, nadjene: map[int]string{}, opisane: map[string]bool{}}
	for _, v := range vode {
		l.vode[v.ID] = v
		k := ugovor.MatchKey(v.Voda)
		if l.uEvidenciji[k] == nil {
			l.uEvidenciji[k] = map[string]bool{}
		}
		l.uEvidenciji[k][puniKljuc(v.Voda)] = true
	}
	postojece, err := deps.Maintenance.ListWaters(ctx, deps.AreaID)
	if err != nil {
		return nil, err
	}
	for _, mw := range postojece {
		l.postoje.dodaj(zapisRegistra{mw.ID, mw.Name})
	}
	return l, l.citajRegistar()
}

// citajRegistar čita nasipe područja i sve vode
func (l *lokacijeRadova) citajRegistar() error {
	nasipi, err := l.deps.Structures.ListMaticne(l.ctx, "", l.deps.AreaID, models.StructureKindEmbankment, "")
	if err != nil {
		return fmt.Errorf("čitanje nasipa područja: %w", err)
	}
	for _, n := range nasipi {
		l.nasipi.dodaj(zapisRegistra{n.ID.String(), n.Name})
	}
	vode, err := l.deps.Waters.ListWatercourses(l.ctx, "", "", false)
	if err != nil {
		return fmt.Errorf("čitanje voda: %w", err)
	}
	for _, w := range vode {
		l.sifre[w.Code] = true
		if w.Origin == models.ReadingOriginBP16 {
			l.izBP16[w.OfficialName] = w.Code
		}
	}
	return nil
}

// lokacija je lokacija održavanja za vodu evidencije; prazna kad je nema
func (l *lokacijeRadova) lokacija(voda *int) (string, error) {
	if voda == nil {
		return "", nil
	}
	if loc, ima := l.nadjene[*voda]; ima {
		return loc, nil
	}
	loc, err := l.odredi(l.vode[*voda])
	if err == nil {
		l.nadjene[*voda] = loc
	}
	return loc, err
}

// odredi nalazi postojeću lokaciju ili stvara novu
func (l *lokacijeRadova) odredi(v vodaRow) (string, error) {
	if placeholder(v.Voda) {
		return "", nil
	}
	naziv := strings.Join(strings.Fields(v.Voda), " ")
	if z, ima := l.postojeca(naziv); ima {
		l.spojeno(naziv, z.naziv)
		return z.id, nil
	}
	return l.nova(v, naziv)
}

// postojeca traži lokaciju istog naziva, a prije toga onu iz ugovora kojoj se
// naziv razlikuje samo u pisanju (nameAliases). Kad evidencija ima više voda
// koje se razlikuju samo pojašnjenjem u zagradi, traži se i ono.
func (l *lokacijeRadova) postojeca(naziv string) (zapisRegistra, bool) {
	if drugi, ima := nameAliases[naziv]; ima {
		if z, ima := l.postoje.nadji(drugi, false); ima {
			return z, true
		}
	}
	return l.postoje.nadji(naziv, l.viseVoda(naziv))
}

// viseVoda javlja da evidencija ima više voda koje se razlikuju samo
// pojašnjenjem u zagradi
func (l *lokacijeRadova) viseVoda(naziv string) bool {
	return len(l.uEvidenciji[ugovor.MatchKey(naziv)]) > 1
}

// spojeno zapiše da upisi idu na lokaciju drukčijeg naziva
func (l *lokacijeRadova) spojeno(bp16, gocop string) {
	if opis := bp16 + " → " + gocop; bp16 != gocop && !l.opisane[opis] {
		l.opisane[opis] = true
		l.rep.Spojene = append(l.rep.Spojene, opis)
	}
}

// nova stvara lokaciju, osim one koju je netko u goCOP-u obrisao
func (l *lokacijeRadova) nova(v vodaRow, naziv string) (string, error) {
	program, order, group, kind, nasip := classify(v)
	mw := models.MaintainedWater{
		ID: repository.MaintainedWaterID(l.deps.AreaID, naziv), AreaID: l.deps.AreaID, Program: program, Name: naziv,
		Order: order, Group: group, Kind: kind, Seq: tekstPolja(v.Stavka), Source: "evidencija app.bp16.xyz (vode)",
	}
	obrisana, err := obrisanoUKnjizi(l.ctx, l.deps.Knjiga, repository.EntityMaintainedWaters, mw.ID)
	if err != nil {
		return "", err
	}
	if obrisana {
		l.rep.Obrisano = append(l.rep.Obrisano, "lokacija "+naziv)
		return "", nil
	}
	l.rep.NewLocations = append(l.rep.NewLocations, fmt.Sprintf("%s %s [%s %s]", program, naziv, order, kind))
	if !l.deps.DryRun {
		if err := l.upisi(&mw, v, nasip); err != nil {
			return "", err
		}
	}
	l.postoje.dodaj(zapisRegistra{mw.ID, naziv})
	return mw.ID, nil
}

// upisi upisuje lokaciju, a prije nje nasip ili vodu na koju pokazuje. Uvoz
// prekinut između ta dva upisa ponovljeni nastavi: nasip ili vodu koju je
// već upisao nađe po nazivu.
func (l *lokacijeRadova) upisi(mw *models.MaintainedWater, v vodaRow, nasip bool) error {
	var err error
	if nasip {
		mw.StructureID, err = l.nasip(mw.Name)
	} else {
		mw.WatercourseCode, err = l.voda(mw.Name, tekstPolja(v.Vrsta))
	}
	if err != nil {
		return err
	}
	return l.deps.Maintenance.UpsertWater(l.ctx, mw)
}

// nasip je oznaka nasipa u registru; ako ga nema, upiše ga
func (l *lokacijeRadova) nasip(naziv string) (string, error) {
	if z, ima := l.nasipi.nadji(naziv, l.viseVoda(naziv)); ima {
		return z.id, nil
	}
	st := models.Structure{
		Code: fmt.Sprintf("bp%d-%s", l.deps.AreaID, hydro.Slug(naziv)), Name: naziv,
		Kind: models.StructureKindEmbankment, SectorID: l.sektor, AreaID: l.deps.AreaID, Origin: models.ReadingOriginBP16,
	}
	if err := l.deps.Structures.CreateStructure(l.ctx, &st); err != nil {
		return "", err
	}
	l.nasipi.dodaj(zapisRegistra{st.ID.String(), naziv})
	return st.ID.String(), nil
}

// voda je šifra vode u registru; upiše je, osim ako ju je uvoz već upisao
func (l *lokacijeRadova) voda(naziv, vrsta string) (string, error) {
	if sifra, ima := l.izBP16[naziv]; ima {
		return sifra, nil
	}
	w := models.Watercourse{Code: l.slobodnaSifra(naziv), OfficialName: naziv, Name: naziv, Kind: strings.ToLower(vrsta), Origin: models.ReadingOriginBP16}
	if prva, ostatak, ok := strings.Cut(naziv, " "); ok && hydro.NormalizeWaterKind(prva) != "" && ostatak != "" {
		w.Name, w.Kind = ostatak, hydro.NormalizeWaterKind(prva)
	}
	if err := l.deps.Waters.CreateWatercourse(l.ctx, &w); err != nil {
		return "", err
	}
	l.sifre[w.Code], l.izBP16[naziv] = true, w.Code
	return w.Code, nil
}

// slobodnaSifra je šifra iz naziva; zauzetoj se dodaje područje, pa broj
func (l *lokacijeRadova) slobodnaSifra(naziv string) string {
	sifra := hydro.Slug(naziv)
	if !l.sifre[sifra] {
		return sifra
	}
	sifra += fmt.Sprintf("-bp%d", l.deps.AreaID)
	out := sifra
	for n := 2; l.sifre[out]; n++ {
		out = fmt.Sprintf("%s-%d", sifra, n)
	}
	return out
}
