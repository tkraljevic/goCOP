package service

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"

	"gocop/internal/models"
)

// Vrsta se vodi zajedno ili odvojeno kao prazno i napunjeno, a to se mijenja
// u katalogu. Uključiti se smije uvijek: što je dotad upisano bez oblika od
// tada se čita kao prazno (VrstaSredstva.VodiKao), a sam zapis se ne mijenja.
// Isključiti se smije tek kad vrste nigdje nema, jer se poslije ne zna koliko
// je čega bilo prazno, a koliko napunjeno.

// obliciZalihe su oblici u kojima roba može stajati, redom za poruku
var obliciZalihe = []string{models.OblikPrazno, models.OblikPunjeno, models.OblikPostavljeno, models.OblikNeispravno}

// provjeriIskljucivanje odbija da se vrsta koja se vodi prazno i napunjeno
// počne voditi zajedno dok je ima u skladištima, na terenu ili na putu
func (s *MtsService) provjeriIskljucivanje(ctx context.Context, v *models.VrstaSredstva) error {
	if v.ImaOblike() {
		return nil
	}
	cur, err := s.repo.GetVrsta(ctx, v.ID)
	if err != nil || cur == nil || !cur.ImaOblike() {
		return err
	}
	zaliha, err := s.zalihaVrste(ctx, cur)
	if err != nil {
		return err
	}
	var ima []string
	for _, oblik := range obliciZalihe {
		if gdje := zaliha.gdje(func(o string) bool { return o == oblik }); len(gdje) > 0 {
			ima = append(ima, models.OblikNaziv(oblik)+" "+nabroji(gdje))
		}
	}
	if len(ima) == 0 {
		return nil
	}
	return fmt.Errorf("Izmjena nije spremljena. Vrsta „%s” mora se i dalje voditi prazno i napunjeno jer je još ima: %s. %s "+
		"Kad vrste više nigdje nema, isključi „Vodi se prazno i napunjeno” i istu količinu ispravne robe upiši kao novu primku. Neispravnu robu ne upisuj u nju.",
		cur.Naziv, strings.Join(ima, "; "), zaliha.kakoIsprazniti())
}

// kakoIsprazniti kaže redom što napraviti da vrste više nigdje nema. Što se
// vraća s terena opet je na putu, pa zaprimanje ide poslije vraćanja, a otpis
// zatim. Količina manja od nule ne može se otpisati, nego je poslije otpisa
// ispravi prazna inventura (praznaInventura).
func (z *zalihaVrste) kakoIsprazniti() string {
	koraci := "Prvo vrati u skladište što je na terenu"
	if slices.ContainsFunc(z.naPutu, func(p models.Posiljka) bool { return p.Slanje.PremaSkladisteID == "" }) {
		koraci = "Prvo zaprimi što je na putu prema terenu i sve s terena vrati u skladište"
	}
	koraci += ", zatim zaprimi sve što je na putu, pa otpiši što je u skladištima."
	if len(z.manjeOdNule()) > 0 {
		koraci += " Količinu manju od nule ne otpisuj, nego je na kraju riješi inventurom tog skladišta na današnji dan."
	}
	return koraci
}

// manjeOdNule nabraja skladišta u kojima nekog oblika po knjizi ima manje od
// nule, s količinom
func (z *zalihaVrste) manjeOdNule() []string {
	oblici := map[string][]string{}
	for _, oblik := range obliciZalihe {
		for _, st := range z.uSkladistu {
			if st.Oblik == oblik && st.Kolicina < -1e-9 {
				oblici[st.SkladisteID] = append(oblici[st.SkladisteID], models.OblikNaziv(oblik)+" "+z.kolicina(st.Kolicina))
			}
		}
	}
	var out []string
	for _, sk := range z.skladista {
		if minus := oblici[sk.ID]; len(minus) > 0 {
			out = append(out, "u skladištu „"+sk.Naziv+"” "+nabroji(minus))
		}
	}
	sort.Strings(out)
	return out
}

// UpozorenjeManjeOdNule kaže u kojim skladištima vrste koja se vodi prazno i
// napunjeno po knjizi nekog oblika ima manje od nule. Prazno je kad je sve u
// redu, i kad se vrsta vodi zajedno. Dok se vodila zajedno moglo se otpisati
// više praznih nego što ih je bilo, pa se minus vidi tek kad se podjela uključi.
func (s *MtsService) UpozorenjeManjeOdNule(ctx context.Context, v *models.VrstaSredstva) (string, error) {
	zaliha, err := s.zalihaVrste(ctx, v)
	if err != nil {
		return "", err
	}
	minus := zaliha.manjeOdNule()
	if len(minus) == 0 {
		return "", nil
	}
	return "Stanje je po knjizi manje od nule: " + strings.Join(minus, "; ") + ". Riješi to inventurom: upiši koliko je u skladištu stvarno prebrojano i zaključi je. " +
		"Ako u skladištu nema ničega, a po knjizi robe još ima, prvo je otpiši.", nil
}

// vrstePoOznaci vraća cijeli katalog, i ugašene vrste, po oznaci
func (s *MtsService) vrstePoOznaci(ctx context.Context) (map[string]models.VrstaSredstva, error) {
	vrste, err := s.repo.ListVrste(ctx, true)
	if err != nil {
		return nil, err
	}
	return poOznaci(vrste), nil
}

// poOznaci slaže vrste po oznaci
func poOznaci(vrste []models.VrstaSredstva) map[string]models.VrstaSredstva {
	po := make(map[string]models.VrstaSredstva, len(vrste))
	for _, v := range vrste {
		po[v.ID] = v
	}
	return po
}

// vrstaRetka je vrsta iz kataloga i oblik u kojem se zapisano sada vodi. Vrsti
// obrisanoj iz kataloga ostaje zapisan oblik, kao i u knjizi: inače bi isto
// usklađenje dobilo još jedan redak bez oblika, pa bi se knjižilo dvaput.
func vrstaRetka(vrste map[string]models.VrstaSredstva, id, oblik string) (models.VrstaSredstva, string) {
	v, uKatalogu := vrste[id]
	if !uKatalogu {
		return models.VrstaSredstva{ID: id, Naziv: "sredstvo obrisano iz kataloga (" + id + ")"}, oblik
	}
	return v, v.VodiKao(oblik)
}

// sloziStavke slaže stavke inventure koja nije zaključena po oblicima u kojima
// se vrste sada vode, s recima za neispravno, i vraća katalog i knjižno stanje
// na dan inventure (uključujući vrste obrisane iz kataloga)
func (s *MtsService) sloziStavke(ctx context.Context, p *models.Popis) (vrste map[string]models.VrstaSredstva, knjizno map[string]float64, err error) {
	if vrste, err = s.vrstePoOznaci(ctx); err != nil {
		return nil, nil, err
	}
	stanja, err := s.repo.StanjeZaPopis(ctx, p)
	if err != nil {
		return nil, nil, err
	}
	knjizno = knjiznoStanja(stanja)
	p.Stavke = stavkeNacrta(p.Stavke, vrste, knjizno)
	return vrste, knjizno, nil
}

// stavkeNacrta slaže stavke nacrta prema katalogu i knjižnom stanju (ključ
// "vrsta|oblik") na dan inventure
func stavkeNacrta(stavke []models.PopisnaStavka, vrste map[string]models.VrstaSredstva, knjizno map[string]float64) []models.PopisnaStavka {
	return dodajNeispravno(stavkePoOblicima(stavke, vrste), knjizno)
}

// osvjeziStavkeNacrta usklađuje stavke otvorenog nacrta sa sadašnjim oblicima
// kataloga, sadašnjim knjižnim stanjem na dan inventure i već upisanim
// usklađenjima te inventure
func osvjeziStavkeNacrta(stavke []models.PopisnaStavka, vrste map[string]models.VrstaSredstva, stanje []models.StanjeVrste, knjizno map[string]float64, upisana []models.Promet) []models.PopisnaStavka {
	stavke = dodajVrste(uzSadasnjeKnjizno(stavkeNacrta(stavke, vrste, knjizno), knjizno), stanje)
	return dodajUskladjenja(stavke, vrste, knjizno, upisana)
}

// dodajUskladjenja dodaje otvorenom nacrtu retke za vrste i oblike koji već
// imaju upisano usklađenje te inventure (s drugog računala), a u nacrtu ih
// nema — i kad im je knjižno stanje bez usklađenja nula. Bez toga nacrt ostane
// zapeo jer zaključenje traži da se ti retci prebroje. Kao prebrojano stoji
// koliko ih sada ima s tim usklađenjem: tko redak spremi, a ne prebroji ga, ne
// izbriše robu prebrojanu na drugom računalu.
func dodajUskladjenja(stavke []models.PopisnaStavka, vrste map[string]models.VrstaSredstva, knjizno map[string]float64, upisana []models.Promet) []models.PopisnaStavka {
	if len(upisana) == 0 {
		return stavke
	}
	ima := map[string]bool{}
	for _, st := range stavke {
		ima[st.VrstaID+"|"+st.Oblik] = true
	}
	sada := uzUskladjenja(knjizno, vrste, upisana)
	for _, x := range upisana {
		_, o := vrstaRetka(vrste, x.VrstaID, x.Oblik)
		kljuc := x.VrstaID + "|" + o
		if ima[kljuc] {
			continue
		}
		ima[kljuc] = true
		stavke = append(stavke, models.PopisnaStavka{VrstaID: x.VrstaID, Oblik: o, Utvrdjeno: max(sada[kljuc], 0), Knjizno: knjizno[kljuc], Dodano: true})
	}
	return stavke
}

// uzUskladjenja je knjižno stanje (ključ "vrsta|oblik") zajedno s već upisanim
// usklađenjima inventure
func uzUskladjenja(knjizno map[string]float64, vrste map[string]models.VrstaSredstva, upisana []models.Promet) map[string]float64 {
	out := maps.Clone(knjizno)
	for _, x := range upisana {
		_, o := vrstaRetka(vrste, x.VrstaID, x.Oblik)
		out[x.VrstaID+"|"+o] += x.Kolicina
	}
	return out
}

// osvjeziNacrt računa stavke jednog otvorenog nacrta sa sadašnjim knjižnim
// stanjem na dan inventure i već upisanim usklađenjima te inventure
func (s *MtsService) osvjeziNacrt(ctx context.Context, p *models.Popis) (map[string]models.VrstaSredstva, error) {
	vrste, err := s.repo.ListVrste(ctx, true)
	if err != nil {
		return nil, err
	}
	po := poOznaci(vrste)
	if err := s.osvjeziStavkePopisa(ctx, p, vrste, po); err != nil {
		return nil, err
	}
	return po, nil
}

// dopuniPopise računa stavke otvorenih nacrta u popisu inventura po istom
// pravilu kao otvoreni nacrt (osvjeziStavkeNacrta), da broj razlika u popisu i
// na kartici skladišta prati sadašnje knjižno stanje. Katalog vrsta čita se
// jednom, a za svaki otvoreni nacrt jednom stanje skladišta na njegov dan.
// Zaključene inventure ostaju kakve su zaključene.
func (s *MtsService) dopuniPopise(ctx context.Context, popisi []models.Popis) ([]models.Popis, error) {
	if !slices.ContainsFunc(popisi, func(p models.Popis) bool { return !p.Zakljucen() }) {
		return popisi, nil
	}
	vrste, err := s.repo.ListVrste(ctx, true)
	if err != nil {
		return nil, err
	}
	po := poOznaci(vrste)
	for i := range popisi {
		if popisi[i].Zakljucen() {
			continue
		}
		if err := s.osvjeziStavkePopisa(ctx, &popisi[i], vrste, po); err != nil {
			return nil, err
		}
	}
	return popisi, nil
}

func (s *MtsService) osvjeziStavkePopisa(ctx context.Context, p *models.Popis, vrste []models.VrstaSredstva, po map[string]models.VrstaSredstva) error {
	stanja, err := s.repo.StanjeZaPopis(ctx, p)
	if err != nil {
		return err
	}
	upisana, err := s.repo.UskladjenjaPopisa(ctx, p.ID)
	if err != nil {
		return err
	}
	p.Stavke = osvjeziStavkeNacrta(p.Stavke, po, bezPraznihUgasenih(slozi(vrste, stanja)), knjiznoStanja(stanja), upisana)
	return nil
}

// obliciPopisa su oblici u kojima inventura broji vrstu. Neispravno se broji
// samo kad ga po knjizi ima: bez svog retka netko bi ga ubrojio u ispravno, a
// u knjizi bi ostalo i kao neispravno.
func obliciPopisa(sv models.StanjeVrste) []string {
	oblici := sv.Vrsta.SviOblici()
	if math.Abs(sv.PoOblicima[models.OblikNeispravno]) > 1e-9 && !slices.Contains(oblici, models.OblikNeispravno) {
		oblici = append(slices.Clone(oblici), models.OblikNeispravno)
	}
	return oblici
}

// dodajNeispravno dodaje nacrtu inventure retke za neispravno koje nema, a po
// knjizi (ključ "vrsta|oblik") ga ima. Nacrt može biti stariji od te robe.
// Prebrojano je unaprijed jednako knjižnom, kao i u novoj inventuri.
func dodajNeispravno(stavke []models.PopisnaStavka, knjizno map[string]float64) []models.PopisnaStavka {
	zadnja, ima := map[string]int{}, map[string]bool{}
	for i, st := range stavke {
		zadnja[st.VrstaID] = i
		ima[st.VrstaID] = ima[st.VrstaID] || st.Oblik == models.OblikNeispravno
	}
	out := make([]models.PopisnaStavka, 0, len(stavke))
	for i, st := range stavke {
		out = append(out, st)
		k := knjizno[st.VrstaID+"|"+models.OblikNeispravno]
		if i == zadnja[st.VrstaID] && !ima[st.VrstaID] && math.Abs(k) > 1e-9 {
			out = append(out, models.PopisnaStavka{VrstaID: st.VrstaID, Oblik: models.OblikNeispravno, Utvrdjeno: k, Knjizno: k, Dodano: true})
		}
	}
	return out
}

// vrsteIzvanNacrta su vrste kojih po knjizi u skladištu ima, a u stavkama
// inventure ih nema ni u jednom obliku. Dodane su u katalog ili zaprimljene
// poslije spremanja nacrta, pa ih nitko nije brojao.
func vrsteIzvanNacrta(stavke []models.PopisnaStavka, stanje []models.StanjeVrste) []models.StanjeVrste {
	uNacrtu := map[string]bool{}
	for _, st := range stavke {
		uNacrtu[st.VrstaID] = true
	}
	var out []models.StanjeVrste
	for _, sv := range stanje {
		if !uNacrtu[sv.Vrsta.ID] && imaIcega(sv) {
			out = append(out, sv)
		}
	}
	return out
}

// dodajVrste dodaje otvorenom nacrtu retke za vrste kojih u njemu nema, a po
// knjizi ih ima, s količinom po knjizi. Bez toga se u nacrtu ne bi mogle
// brojati. Redci idu redom kataloga, kao u novoj inventuri.
func dodajVrste(stavke []models.PopisnaStavka, stanje []models.StanjeVrste) []models.PopisnaStavka {
	nove := vrsteIzvanNacrta(stavke, stanje)
	if len(nove) == 0 {
		return stavke
	}
	for _, sv := range nove {
		for _, o := range obliciPopisa(sv) {
			k := sv.PoOblicima[o]
			stavke = append(stavke, models.PopisnaStavka{VrstaID: sv.Vrsta.ID, Oblik: o, Utvrdjeno: k, Knjizno: k, Dodano: true})
		}
	}
	red := make(map[string]int, len(stanje))
	for i, sv := range stanje {
		red[sv.Vrsta.ID] = i - len(stanje) // vrsta koje u stanju nema ima nulu, pa ostaje na kraju
	}
	slices.SortStableFunc(stavke, func(a, b models.PopisnaStavka) int { return red[a.VrstaID] - red[b.VrstaID] })
	return stavke
}

// stavkePoOblicima slaže stavke inventure koja nije zaključena po oblicima u
// kojima se vrste sada vode. Katalog se može promijeniti dok inventura traje,
// ovdje ili na drugom računalu. Prebrojano bez oblika tada je prazno, uz redak
// napunjenog s nulom, a prebrojano po oblicima zbraja se u jedan redak. Bez
// toga bi zaključenje istu robu upisalo još jednom.
func stavkePoOblicima(stavke []models.PopisnaStavka, vrste map[string]models.VrstaSredstva) []models.PopisnaStavka {
	out := make([]models.PopisnaStavka, 0, len(stavke))
	mjesto := map[string]int{}
	dodaj := func(st models.PopisnaStavka) {
		kljuc := st.VrstaID + "|" + st.Oblik
		if i, ima := mjesto[kljuc]; ima {
			out[i] = zbrojiStavke(out[i], st)
			return
		}
		mjesto[kljuc] = len(out)
		out = append(out, st)
	}
	for _, st := range stavke {
		v, uKatalogu := vrste[st.VrstaID]
		if !uKatalogu || v.VodiKao(st.Oblik) == st.Oblik {
			dodaj(st)
			continue
		}
		st.Oblik = v.VodiKao(st.Oblik)
		dodaj(st)
		for _, o := range v.Oblici {
			dodaj(models.PopisnaStavka{VrstaID: v.ID, Oblik: o})
		}
	}
	return out
}

// zbrojiStavke spaja dvije stavke iste vrste u jednu; napomene ostaju obje
func zbrojiStavke(a, b models.PopisnaStavka) models.PopisnaStavka {
	a.Utvrdjeno += b.Utvrdjeno
	a.Knjizno += b.Knjizno
	a.Potrebno += b.Potrebno
	if a.Napomena != "" && b.Napomena != "" && a.Napomena != b.Napomena {
		a.Napomena += "; " + b.Napomena
	} else if a.Napomena == "" {
		a.Napomena = b.Napomena
	}
	return a
}
