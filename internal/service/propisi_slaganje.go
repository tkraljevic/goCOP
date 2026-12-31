package service

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"gocop/internal/models"
	"gocop/internal/propisi"
)

// Slaganje pročišćenog teksta (Odluke 25. i 29. 11. 2026., izvedba stanja
// 30. 11. 2026., crtež 15g, ekrani 6b i 7): za svaki članak koji izmjena
// dira program predloži novi tekst, a globalni administrator ga usporedi s
// prethodnim stanjem i odredbom izmjene pa potvrdi ili ispravi. Sprema se
// samo potvrda članka; stanje je potvrđeno kad su potvrđeni svi članci
// svih izmjena do njega, i tada ga čitatelji vide kao zadano.

// Greške slaganja; rečenice za korisnika slaže web
var (
	ErrClanakNeCeka        = errors.New("izmjena ne dira taj članak")
	ErrClanakPromijenjen   = errors.New("članak se u međuvremenu promijenio")
	ErrRazlogIspravka      = errors.New("razlog ispravka je obavezan")
	ErrIspravakBrisanog    = errors.New("brisan članak se ne ispravlja u uređivaču")
	ErrPotvrdaBezPotpisa   = errors.New("potvrda bez osobe")
	errNemaIzmjenaZaStanje = errors.New("propis nema izmjena")
)

// Vrste članka pri slaganju (ClanakNaSlaganju.Vrsta)
const (
	ClanakIzmijenjen = "izmijenjen"
	ClanakNov        = "nov"
	ClanakBrisan     = "brisan"
)

// ClanakNaSlaganju je članak koji izmjena dira, kako ga pokazuje stranica
// slaganja
type ClanakNaSlaganju struct {
	propisi.ClanakIzmjene
	Naziv     string // „Članak 224.”
	NazivMalo string // „članak 224.”
	Cjelina   string // „Glava XV. PREKRŠAJNE ODREDBE”
	Vrsta     string // Clanak* (izmijenjen, nov, brisan)
	Redni     int    // 1… među člancima izmjene
	Odredbe   []OdredbaIzmjene
	Promjene  PromjeneDijela // prema prethodnom stanju: prijedlog, a kod potvrđenog potvrđen tekst
	Poveznica string         // stranica slaganja s ovim člankom
}

// Potvrden javlja ima li članak važeću potvrdu
func (c ClanakNaSlaganju) Potvrden() bool { return c.Potvrda != nil }

// StranicaSlaganja je stranica „Složi pročišćeni tekst” za jednu izmjenu
type StranicaSlaganja struct {
	Propis      *models.Propis
	Izmjena     *models.IzmjenaPropisa
	Stanje      string // „NN 66/19, 84/21, 47/23”
	Prethodno   string // „NN 66/19, 84/21”
	PrethodnoOK bool   // prethodno stanje je potvrđeno
	Clanci      []ClanakNaSlaganju
	Potvrdjeno  int
	Opis        string // „13 izmijenjenih, 6 novih i 2 brisana”
	Zadnja      *models.PotvrdaClanka
	ZadnjaUz    string // „članak 100.”
	Odabran     *ClanakNaSlaganju
	Sljedeci    string // poveznica na sljedeći članak koji čeka
	Izmjene     []IzmjenaNaSlaganju
	Boje        []BojaIzmjene
	Poveznica   string // stranica slaganja ove izmjene
}

// boje su boje izmjena propisa kao u legendi
func (s StranicaSlaganja) boje() map[models.IzdanjeNN]int {
	out := make(map[models.IzdanjeNN]int, len(s.Boje))
	for _, b := range s.Boje {
		out[b.NN] = b.Boja
	}
	return out
}

// Gotovo javlja jesu li potvrđeni svi članci izmjene
func (s StranicaSlaganja) Gotovo() bool { return s.Potvrdjeno == len(s.Clanci) }

// IzmjenaNaSlaganju je izmjena u izboru stanja koje se slaže
type IzmjenaNaSlaganju struct {
	Stanje     string
	Poveznica  string
	Potvrdjeno int
	Ukupno     int
	Odabrana   bool
}

// natpisStanja je „NN 66/19, 84/21, 47/23” za stanje nakon izmjena red[:k]
func natpisStanja(p *models.Propis, red []models.IzmjenaPropisa, k int) string {
	natpis := p.IzdanjeKratko()
	for _, iz := range red[:k] {
		natpis += ", " + strings.TrimPrefix(iz.NN.Kratko(), "NN ")
	}
	return natpis
}

// podaciStanja čita propis, izmjene redom stupanja i potvrde
func (s *PropisiService) podaciStanja(ctx context.Context, adresa string) (*models.Propis, []models.IzmjenaPropisa, []models.PotvrdaClanka, error) {
	p, err := s.repo.PoAdresi(ctx, adresa)
	if err != nil {
		return nil, nil, nil, err
	}
	if p == nil {
		return nil, nil, nil, ErrNemaPropisa
	}
	izmjene, err := s.repo.Izmjene(ctx, p.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	potvrde, err := s.repo.PotvrdeClanaka(ctx, p.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	return p, propisi.RedIzmjena(izmjene), potvrde, nil
}

// izmjenaZaSlaganje je redni broj izmjene (1…) po ključu „nn-2023-47-808”;
// bez ključa prva izmjena s člankom koji čeka, a kad ne čeka nijedan, zadnja
func izmjenaZaSlaganje(red []models.IzmjenaPropisa, s propisi.StanjePropisa, kljuc string) (int, error) {
	if len(red) == 0 {
		return 0, errNemaIzmjenaZaStanje
	}
	if kljuc != "" {
		k := slices.IndexFunc(red, func(iz models.IzmjenaPropisa) bool { return iz.NN.ID() == kljuc })
		if k < 0 {
			return 0, ErrNemaIzmjene
		}
		return k + 1, nil
	}
	for i, si := range s.Izmjene {
		if si.Potvrdjeno() < len(si.Clanci) {
			return i + 1, nil
		}
	}
	return len(red), nil
}

// Slaganje je stranica slaganja pročišćenog teksta za izmjenu po ključu
// („nn-2023-47-808”; prazno: prva koja čeka) s odabranim člankom (prazno:
// prvi koji čeka, a kad ne čeka nijedan, prvi)
func (s *PropisiService) Slaganje(ctx context.Context, adresa, kljuc, oznaka string) (*StranicaSlaganja, error) {
	p, red, potvrde, err := s.podaciStanja(ctx, adresa)
	if err != nil {
		return nil, err
	}
	sve := propisi.SloziStanje(*p, red, potvrde, len(red))
	k, err := izmjenaZaSlaganje(red, sve, kljuc)
	if errors.Is(err, errNemaIzmjenaZaStanje) {
		return nil, ErrNemaIzmjene
	}
	if err != nil {
		return nil, err
	}
	si := sve.Izmjene[k-1]
	boje := bojeIzmjena(red)
	st := &StranicaSlaganja{Propis: p, Izmjena: si.Izmjena, Stanje: natpisStanja(p, red, k), Prethodno: natpisStanja(p, red, k-1),
		Potvrdjeno: si.Potvrdjeno(), Zadnja: si.Zadnja(), Poveznica: poveznicaSlaganja(p, si.Izmjena.NN, "")}
	st.PrethodnoOK = k == 1 || propisi.SloziStanje(*p, red, potvrde, k-1).Potvrdeno
	for i, iz := range red {
		st.Boje = append(st.Boje, BojaIzmjene{NN: iz.NN, Boja: boje[iz.NN]})
		sik := sve.Izmjene[i]
		st.Izmjene = append(st.Izmjene, IzmjenaNaSlaganju{Stanje: natpisStanja(p, red, i+1), Poveznica: poveznicaSlaganja(p, iz.NN, ""),
			Potvrdjeno: sik.Potvrdjeno(), Ukupno: len(sik.Clanci), Odabrana: i+1 == k})
	}
	nazivi := naziviSvihDijelova(p, si)
	brojac := map[string]int{}
	for i, c := range si.Clanci {
		cs := ClanakNaSlaganju{ClanakIzmjene: c, Redni: i + 1, Naziv: velikimSlovom(nazivi[c.Oznaka]), NazivMalo: nazivi[c.Oznaka],
			Poveznica: poveznicaSlaganja(p, si.Izmjena.NN, c.Oznaka)}
		cs.Vrsta = vrstaClanka(c)
		brojac[cs.Vrsta]++
		st.Clanci = append(st.Clanci, cs)
		if st.Zadnja != nil && c.Potvrda != nil && c.Potvrda.ID == st.Zadnja.ID {
			st.ZadnjaUz = nazivi[c.Oznaka]
		}
	}
	st.Opis = opisClanaka(brojac)
	st.odaberi(oznaka, p, si.Izmjena, boje)
	return st, nil
}

// odaberi označava odabrani članak i sljedeći koji čeka, i slaže mu
// promjene, odredbe i cjelinu
func (st *StranicaSlaganja) odaberi(oznaka string, p *models.Propis, iz *models.IzmjenaPropisa, boje map[models.IzdanjeNN]int) {
	i := slices.IndexFunc(st.Clanci, func(c ClanakNaSlaganju) bool { return c.Oznaka == oznaka })
	if i < 0 {
		i = max(slices.IndexFunc(st.Clanci, func(c ClanakNaSlaganju) bool { return !c.Potvrden() }), 0)
	}
	if len(st.Clanci) == 0 {
		return
	}
	for j := 1; j < len(st.Clanci); j++ {
		if c := st.Clanci[(i+j)%len(st.Clanci)]; !c.Potvrden() {
			st.Sljedeci = c.Poveznica
			break
		}
	}
	c := &st.Clanci[i]
	novi := c.Prijedlog
	if c.Potvrda != nil {
		novi = &c.Potvrda.Dio
		if c.Potvrda.Brisan {
			novi = nil
		}
	}
	c.Promjene = promjeneDijela([]propisi.StanjeDijela{{Dio: c.Prije}, {Izmjena: iz.NN, Dio: novi}}, boje)
	c.Odredbe = odredbeZaClanak(iz, c.ClanakIzmjene)
	c.Cjelina = cjelinaDijela(p, c.ClanakIzmjene)
	st.Odabran = c
}

// vrstaClanka: izmjena ga dodaje, briše ili mijenja
func vrstaClanka(c propisi.ClanakIzmjene) string {
	switch {
	case c.Prije == nil:
		return ClanakNov
	case c.Potvrda != nil && c.Potvrda.Brisan, c.Potvrda == nil && c.Prijedlog == nil:
		return ClanakBrisan
	}
	return ClanakIzmijenjen
}

// opisClanaka: „13 izmijenjenih, 6 novih i 2 brisana”
func opisClanaka(n map[string]int) string {
	var dijelovi []string
	if v := n[ClanakIzmijenjen]; v > 0 {
		dijelovi = append(dijelovi, brojRijecju(v, "izmijenjen", "izmijenjena", "izmijenjenih"))
	}
	if v := n[ClanakNov]; v > 0 {
		dijelovi = append(dijelovi, brojRijecju(v, "nov", "nova", "novih"))
	}
	if v := n[ClanakBrisan]; v > 0 {
		dijelovi = append(dijelovi, brojRijecju(v, "brisan", "brisana", "brisanih"))
	}
	switch len(dijelovi) {
	case 0:
		return ""
	case 1:
		return dijelovi[0]
	}
	return strings.Join(dijelovi[:len(dijelovi)-1], ", ") + " i " + dijelovi[len(dijelovi)-1]
}

// brojRijecju: „1 nov”, „3 nova”, „6 novih”, po hrvatskom slaganju broja
func brojRijecju(n int, jedan, dva, pet string) string {
	r := pet
	switch {
	case n%10 == 1 && n%100 != 11:
		r = jedan
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		r = dva
	}
	return strconv.Itoa(n) + " " + r
}

// naziviSvihDijelova su imena dijelova malim slovom iz propisa i iz
// prijedloga izmjene (novi članci)
func naziviSvihDijelova(p *models.Propis, si propisi.StanjeIzmjene) map[string]string {
	out := naziviDijelova(p.Dijelovi)
	for _, c := range si.Clanci {
		for _, d := range []*models.DioPropisa{c.Prije, c.Prijedlog} {
			if d != nil {
				out[c.Oznaka] = malimSlovom(d.Naziv())
			}
		}
		if c.Potvrda != nil && !c.Potvrda.Brisan {
			out[c.Oznaka] = malimSlovom(c.Potvrda.Dio.Naziv())
		}
		if out[c.Oznaka] == "" {
			out[c.Oznaka] = c.Oznaka
		}
	}
	return out
}

// odredbeZaClanak su odredbe izmjene koje diraju članak: s člankom u cilju,
// one koje ga dodaju i zamjene u cijelom tekstu
func odredbeZaClanak(iz *models.IzmjenaPropisa, c propisi.ClanakIzmjene) []OdredbaIzmjene {
	broj := ""
	if d := cmp.Or(c.Prije, c.Prijedlog); d != nil {
		broj = strings.TrimSuffix(d.Broj, ".")
	}
	var out []OdredbaIzmjene
	for _, u := range iz.Upute {
		if u.MijenjaPropis() && odredbaDira(u, c, broj) {
			out = append(out, OdredbaIzmjene{Tekst: u.Tekst, Blok: u.Blok})
		}
	}
	return out
}

// odredbaDira: uputa ima članak u cilju, dodaje ga (broj bez točke) ili je
// zamjena u cijelom tekstu koja ga mijenja ili koju program nije primijenio
func odredbaDira(u models.UputaIzmjene, c propisi.ClanakIzmjene, broj string) bool {
	switch u.Vrsta {
	case models.UputaCijeliTekst:
		return len(c.Napomene) > 0 || c.Prije != nil && c.Prijedlog != nil
	case models.UputaDodavanjeDijela:
		if broj != "" && slices.ContainsFunc(u.NoveOznake, func(o string) bool { return strings.TrimSuffix(o, ".") == broj }) {
			return true
		}
	}
	return slices.Contains(u.Cilj.Clanci, c.Oznaka)
}

// cjelinaDijela je glava ili dio Plana pod kojim članak stoji: „Glava XV.
// PREKRŠAJNE ODREDBE”
func cjelinaDijela(p *models.Propis, c propisi.ClanakIzmjene) string {
	d := cmp.Or(c.Prije, c.Prijedlog)
	if d == nil {
		return ""
	}
	i := indeksDijela(p.Dijelovi, d.Roditelj)
	if i < 0 {
		return ""
	}
	if r := p.Dijelovi[i]; r.NaslovIzaNaziva() != "" {
		return r.Naziv() + " " + r.NaslovIzaNaziva()
	}
	return p.Dijelovi[i].Naziv()
}

// poveznicaSlaganja je stranica slaganja izmjene, s člankom kad je zadan
func poveznicaSlaganja(p *models.Propis, nn models.IzdanjeNN, oznaka string) string {
	u := "/propisi/" + p.Adresa + "/slaganje/" + nn.ID()
	if oznaka != "" {
		u += "?clanak=" + oznaka
	}
	return u
}

// clanakZaPotvrdu nalazi članak izmjene i provjerava da je prijedlog isti
// kakav je administrator gledao (otisci)
func (s *PropisiService) clanakZaPotvrdu(ctx context.Context, adresa, kljuc, oznaka, otisakIzmjene, otisakPrije string) (*models.Propis, *models.IzmjenaPropisa, *propisi.ClanakIzmjene, error) {
	p, red, potvrde, err := s.podaciStanja(ctx, adresa)
	if err != nil {
		return nil, nil, nil, err
	}
	k := slices.IndexFunc(red, func(iz models.IzmjenaPropisa) bool { return iz.NN.ID() == kljuc })
	if k < 0 {
		return nil, nil, nil, ErrNemaIzmjene
	}
	si := propisi.SloziStanje(*p, red, potvrde, k+1).Izmjene[k]
	i := slices.IndexFunc(si.Clanci, func(c propisi.ClanakIzmjene) bool { return c.Oznaka == oznaka })
	if i < 0 {
		return nil, nil, nil, ErrClanakNeCeka
	}
	c := si.Clanci[i]
	if c.OtisakIzmjene != otisakIzmjene || c.OtisakPrije != otisakPrije {
		return nil, nil, nil, ErrClanakPromijenjen
	}
	return p, si.Izmjena, &c, nil
}

// PotvrdiClanak sprema potvrdu prijedloga programa za članak izmjene:
// tekst prijedloga, a kad ga u prijedlogu nema, članak je brisan. Otisci su
// oni koje je administrator gledao; kad se izmjena ili prethodni tekst u
// međuvremenu promijene, potvrde nema (ErrClanakPromijenjen).
func (s *PropisiService) PotvrdiClanak(ctx context.Context, perms *models.UserPermissions, tko *models.User, adresa, kljuc, oznaka, otisakIzmjene, otisakPrije string) error {
	if err := requireGlobalAdmin(perms, "potvrda članka propisa"); err != nil {
		return err
	}
	if tko == nil {
		return ErrPotvrdaBezPotpisa
	}
	_, iz, c, err := s.clanakZaPotvrdu(ctx, adresa, kljuc, oznaka, otisakIzmjene, otisakPrije)
	if err != nil {
		return err
	}
	pt := &models.PotvrdaClanka{IzmjenaID: iz.ID, Oznaka: oznaka, OtisakIzmjene: c.OtisakIzmjene, OtisakPrije: c.OtisakPrije,
		Potvrdio: tko.FullName, PotvrdioID: tko.ID.String()}
	if c.Prijedlog == nil {
		pt.Brisan = true
		if c.Prije != nil {
			pt.Dio = models.DioPropisa{Oznaka: oznaka, Vrsta: c.Prije.Vrsta, Broj: c.Prije.Broj, Roditelj: c.Prije.Roditelj}
		}
	} else {
		pt.Dio = *c.Prijedlog
	}
	return s.repo.SpremiPotvrdu(ctx, pt)
}

// IspravakClanka je ono što je administrator upisao u uređivač
type IspravakClanka struct {
	Naslov, Tekst, Razlog      string
	OtisakIzmjene, OtisakPrije string
}

// UredjivanjeClanka je stranica „Ispravi članak” (crtež 15g, 7)
type UredjivanjeClanka struct {
	StranicaSlaganja
	Naslov   string // naslov iznad članka u polju
	Tekst    string // retci uređivača
	Razlog   string
	Tablica  bool           // članak ima tablicu, koja se u uređivaču ne mijenja
	Prijelom bool           // dio ima prijelom retka unutar stavka ili točke ([novi red])
	Clanak   bool           // dio je članak, pa ima polje za naslov iznad članka
	Promjene PromjeneDijela // upisani tekst prema prethodnom stanju
	Greska   string         // tekst se ne da pročitati
}

// Uredjivanje je stranica uređivača za članak izmjene; kad je ispravak
// zadan (pregled promjena prije spremanja), polja i promjene su iz njega
func (s *PropisiService) Uredjivanje(ctx context.Context, adresa, kljuc, oznaka string, ispravak *IspravakClanka) (*UredjivanjeClanka, error) {
	st, err := s.Slaganje(ctx, adresa, kljuc, oznaka)
	if err != nil {
		return nil, err
	}
	c := st.Odabran
	if c == nil || c.Oznaka != oznaka {
		return nil, ErrClanakNeCeka
	}
	osnova := osnovaIspravka(c.ClanakIzmjene)
	if osnova == nil {
		return nil, ErrIspravakBrisanog
	}
	retci := propisi.RetciDijela(*osnova)
	u := &UredjivanjeClanka{StranicaSlaganja: *st, Naslov: osnova.Naslov, Tekst: retci,
		Prijelom: strings.Contains(retci, propisi.PrijelomRetka),
		Promjene: c.Promjene, Clanak: osnova.Vrsta == models.DioClanak}
	for _, sv := range osnova.Stavci {
		u.Tablica = u.Tablica || sv.Tablica != nil
	}
	if ispravak == nil {
		return u, nil
	}
	u.Naslov, u.Tekst, u.Razlog = ispravak.Naslov, ispravak.Tekst, ispravak.Razlog
	d, err := propisi.DioIzRedaka(*osnova, ispravak.Naslov, ispravak.Tekst)
	if err != nil {
		u.Greska = err.Error()
		return u, nil
	}
	u.Promjene = promjeneDijela([]propisi.StanjeDijela{{Dio: c.Prije}, {Izmjena: st.Izmjena.NN, Dio: &d}}, st.boje())
	return u, nil
}

// osnovaIspravka je tekst koji uređivač otvara: potvrđen tekst, a bez
// potvrde prijedlog programa. Brisan članak se ne ispravlja (nil).
func osnovaIspravka(c propisi.ClanakIzmjene) *models.DioPropisa {
	switch {
	case c.Potvrda != nil && !c.Potvrda.Brisan:
		return &c.Potvrda.Dio
	case c.Potvrda == nil && c.Prijedlog != nil:
		return c.Prijedlog
	case c.StaraPotvrda != nil && !c.StaraPotvrda.Brisan:
		return &c.StaraPotvrda.Dio
	}
	return nil
}

// IspraviClanak sprema ispravljen tekst članka kao potvrdu, s razlogom.
// Prijašnji tekst ostaje u povijesti zapisa.
func (s *PropisiService) IspraviClanak(ctx context.Context, perms *models.UserPermissions, tko *models.User, adresa, kljuc, oznaka string, isp IspravakClanka) error {
	if err := requireGlobalAdmin(perms, "ispravak članka propisa"); err != nil {
		return err
	}
	if tko == nil {
		return ErrPotvrdaBezPotpisa
	}
	if strings.TrimSpace(isp.Razlog) == "" {
		return ErrRazlogIspravka
	}
	_, iz, c, err := s.clanakZaPotvrdu(ctx, adresa, kljuc, oznaka, isp.OtisakIzmjene, isp.OtisakPrije)
	if err != nil {
		return err
	}
	osnova := osnovaIspravka(*c)
	if osnova == nil {
		return ErrIspravakBrisanog
	}
	d, err := propisi.DioIzRedaka(*osnova, isp.Naslov, isp.Tekst)
	if err != nil {
		return GreskaPropisa(err.Error())
	}
	return s.repo.SpremiPotvrdu(ctx, &models.PotvrdaClanka{IzmjenaID: iz.ID, Oznaka: oznaka, Dio: d, Ispravljeno: true,
		Razlog: strings.TrimSpace(isp.Razlog), OtisakIzmjene: c.OtisakIzmjene, OtisakPrije: c.OtisakPrije,
		Potvrdio: tko.FullName, PotvrdioID: tko.ID.String()})
}
