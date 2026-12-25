package prognoza

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/skok"
)

// Lažni skok u očitanjima za prognozu (Odluke (25. 10. 2026.)): ista
// zaštita kao pri preuzimanju (paket skok), za sve letve i sva očitanja osim
// ručno upisanih, kao druga ograda — očitanje može stići razmjenom s čvora
// sa starijim programom ili iz uvoza. Vrijednost koja od zadnje prihvaćene
// odskoči više od praga letve, a iduće očitanje se vrati, ne ulazi u
// prognozu; zadnja vrijednost koja je odskočila ne ulazi dok je iduće ne
// potvrdi. 24. 10. 2026. jedan takav sat (Donji Miholjac 830 cm umjesto
// −122) dizao je srednjak 24 sata dnevnog modela četrdesetak cm, 18 izdanja
// zaredom.
//
// Isto vrijedi i za gornju granicu letve (Osvjezivac.Granica,
// models.IznadNajvisegCm iznad najvišeg zabilježenog vodostaja i najvišeg
// praga obrane): vrijednost iznad nje, upisana prije te granice ili stigla
// razmjenom, ne ulazi u prognozu, a ni skok ili stepenica pred njom
// (skok.ProcijeniDo).
//
// bezSkoka (uzvodno.go) je drugo: uzvodnom ispravku zamjenjuje lažnu
// vrijednost satom prije, s pragom iz kojeg je ispravak naučen, i prepoznaje
// i skok od dva sata. Ovaj filtar ide prije njega i samo izbacuje.

// SkokNapomenaSati je koliko sati unatrag od sata izdanja izbačeni skok
// stoji u napomeni izdanja: dok ga dnevni model gleda (četiri dana
// srednjaka, PrognozirajDnevno).
const SkokNapomenaSati = 4 * 24

// IzbaceniSkok je sat letve koji filtar lažnog skoka nije pustio u prognozu.
type IzbaceniSkok struct {
	Letva string
	Sat   int64   // sat od epohe (UTC)
	Cm    float64 // izbačena vrijednost
	Prije float64 // zadnja prihvaćena vrijednost prije nje
	// Poslije je iduće očitanje, kojim se vrijednost vratila; Ceka kad
	// idućeg još nema, pa vrijednost čeka potvrdu.
	Poslije float64
	Ceka    bool
	// NakonRupe: vrijednost nema blisku razinu prije sebe (prva u nizu ili
	// nakon rupe, skok.PoRupi), pa je mjerena prema idućim očitanjima
	// (skok.ProcijeniDoSmirenja); prva dva su Poslije i Poslije2. Prije tada
	// ne znači ništa.
	NakonRupe bool
	Poslije2  float64
	// NakonIspada: vrijednost nakon rupe odbačena je jer se niz iza nje
	// smirio na drugoj razini (skok.SmirenoNa), u satu SmirenoSat na
	// SmirenoCm: mjerni uređaj nakon ispada još nije mjerio vodu.
	NakonIspada bool
	SmirenoSat  int64
	SmirenoCm   float64
	// IznadNajviseg: vrijednost je iznad gornje granice letve; Najvisi je
	// vodostaj od kojeg je granica odmjerena (models.GranicaLetve.Osnova).
	// Ostalo tada ne znači ništa.
	IznadNajviseg bool
	Najvisi       float64
	// UKvar: vrijednost je odskočila ili stigla nakon rupe, a očitanja iza
	// nje otišla su iznad gornje granice letve.
	UKvar bool
	// OdPraga: gornja granica letve odmjerena je od najvišeg praga obrane,
	// a ne od najvišeg zabilježenog vodostaja. Znači nešto samo uz
	// IznadNajviseg ili UKvar.
	OdPraga bool
}

// skokoviKruga skuplja izbačene skokove jednog izdanja: ista letva čita
// se više puta (za vodostaj, protok, susjede), a u napomeni stoji jednom.
type skokoviKruga struct {
	mu sync.Mutex
	po map[satLetve]IzbaceniSkok
}

// satLetve je sat jedne letve.
type satLetve struct {
	letva string
	sat   int64
}

type kljucSkokova struct{}

// sBiljeznikomSkokova daje kontekst izdanja koji pamti izbačene skokove.
func sBiljeznikomSkokova(ctx context.Context) context.Context {
	return context.WithValue(ctx, kljucSkokova{}, &skokoviKruga{po: map[satLetve]IzbaceniSkok{}})
}

// zabiljeziSkok pamti izbačeni skok, kad kontekst ima bilježnik.
func zabiljeziSkok(ctx context.Context, s IzbaceniSkok) {
	k, ima := ctx.Value(kljucSkokova{}).(*skokoviKruga)
	if !ima {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.po[satLetve{s.Letva, s.Sat}] = s
}

// skokoviIzdanja su izbačeni skokovi izdanja, po letvi i satu.
func skokoviIzdanja(ctx context.Context) []IzbaceniSkok {
	k, ima := ctx.Value(kljucSkokova{}).(*skokoviKruga)
	if !ima {
		return nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	out := slices.Collect(maps.Values(k.po))
	slices.SortFunc(out, func(a, b IzbaceniSkok) int { return cmp.Or(cmp.Compare(a.Letva, b.Letva), cmp.Compare(a.Sat, b.Sat)) })
	return out
}

// bezSkokova izbaci iz sati letve lažne skokove i one koji čekaju potvrdu;
// ručno upisana očitanja ostaju i služe kao razina od koje se mjeri. Sat
// izbačenog skoka pripadne ručnom očitanju kad ga u njemu ima
// (izbaciUredjaj).
// Vrijednost nakon rupe ulazi tek kad se niz iza nje smiri
// (skok.ProcijeniDoSmirenja), za razliku od preuzimanja, koje je upisuje.
// Vrijednost nakon rupe kojoj iduće ni nakon skok.NajduljeCekanje nije
// stiglo ulazi, kao i pri preuzimanju (izvor koji javlja rijetko).
// Izbacuje i vrijednosti iznad gornje granice letve, osim ručno upisanih;
// odluke skok.IznadGranice nema kad letva nema granicu.
func (o *Osvjezivac) bezSkokova(ctx context.Context, letva string, sati map[int64]sirovoOcitanje) {
	izbaciSkokove(ctx, letva, sati, o.mjereSkoka(ctx, letva))
}

// mjereSkoka su prag skoka i gornja granica letve; kad se arhiva ili registar
// ne daju pročitati, vrijedi zadani prag, a granice nema.
func (o *Osvjezivac) mjereSkoka(ctx context.Context, letva string) plato.MjereSkoka {
	return plato.MjereSkoka{Prag: o.Pragovi.Za(letva), Granica: o.granicaZa(ctx, letva)}
}

// izbaciSkokove je bezSkokova uz zadane mjere letve.
func izbaciSkokove(ctx context.Context, letva string, sati map[int64]sirovoOcitanje, mjere plato.MjereSkoka) {
	redom, tocke := tockeSirovih(sati, models.JeLetvaAkumulacijeHEP(letva))
	prag, granica := mjere.Prag, mjere.Granica
	odluke := skok.ProcijeniDoSmirenja(tocke, prag, granica.Najvise())
	z := -1
	for i, odl := range odluke {
		if ulaziUPrognozu(odl, tocke[i].Kad) {
			z = i
			continue
		}
		izbaciUredjaj(sati, redom[i])
		s := izbaceni(letva, redom, tocke, z, i, prag)
		switch {
		case odl == skok.IznadGranice:
			s = IzbaceniSkok{Letva: letva, Sat: redom[i], Cm: tocke[i].Cm, IznadNajviseg: true, Najvisi: float64(granica.Osnova())}
		case odl == skok.Odbaceno:
			s.UKvar = vodiIznadGranice(odluke[i+1:])
		}
		s.OdPraga = granicaOdPraga(granica)
		zabiljeziSkok(ctx, s)
	}
}

// ulaziUPrognozu javlja uzima li se vrijednost iz trenutka kad uz odluku
// pravila: prihvaćena, ili ona kojoj iduće ni nakon skok.NajduljeCekanje
// nije stiglo.
func ulaziUPrognozu(o skok.Odluka, kad time.Time) bool {
	return o == skok.Prihvaceno || (o == skok.CekaIduca && time.Since(kad) > skok.NajduljeCekanje)
}

// granicaZa je gornja granica letve; nil kad je nema.
func (o *Osvjezivac) granicaZa(ctx context.Context, letva string) *models.GranicaLetve {
	if o.Granica != nil {
		if g, ima := o.Granica(ctx, letva); ima {
			return &g
		}
	}
	return nil
}

// granicaOdPraga javlja je li gornja granica letve (nil kad je nema)
// odmjerena od najvišeg praga obrane.
func granicaOdPraga(g *models.GranicaLetve) bool {
	return g != nil && g.OdPraga
}

// vodiIznadGranice javlja jesu li odluke iza odbačene točke došle do
// vrijednosti iznad gornje granice letve prije prve prihvaćene: točka je
// tada odbačena kao dio kvara, a ne zato što se niz vratio.
func vodiIznadGranice(iza []skok.Odluka) bool {
	for _, o := range iza {
		if o == skok.Prihvaceno || o == skok.IznadGranice {
			return o == skok.IznadGranice
		}
	}
	return false
}

// izbaceni opisuje izbačenu točku i uz zadnju prihvaćenu z (−1 kad je nema).
func izbaceni(letva string, redom []int64, tocke []skok.Tocka, z, i int, prag float64) IzbaceniSkok {
	s := IzbaceniSkok{Letva: letva, Sat: redom[i], Cm: tocke[i].Cm, NakonRupe: z < 0}
	if z >= 0 {
		s.Prije = tocke[z].Cm
		s.NakonRupe = skok.PoRupi(&tocke[z], tocke[i], prag)
	}
	s.dopuniIduca(redom, tocke, i, prag)
	return s
}

// dopuniIduca upisuje u s ono što o izbačenoj točki i govore iduća
// očitanja: čeka li još, iduća dva i, za točku nakon rupe, gdje se niz
// smirio (NakonIspada).
func (s *IzbaceniSkok) dopuniIduca(redom []int64, tocke []skok.Tocka, i int, prag float64) {
	n := len(tocke) - i - 1
	if n == 0 {
		s.Ceka = true
		return
	}
	s.Poslije = tocke[i+1].Cm
	s.Ceka = s.NakonRupe && n < 2
	if s.Ceka || !s.NakonRupe {
		return
	}
	s.Poslije2 = tocke[i+2].Cm
	if j, ok := skok.SmirenoNa(tocke, i, prag); ok {
		s.NakonIspada, s.SmirenoSat, s.SmirenoCm = true, redom[j], tocke[j].Cm
	}
}

// tockeSirovih su sati s vodostajem, redom, i njihove točke za pravilo
// skoka. Sat bez vodostaja (samo protok) se ne mjeri, a ni vodostaj izvan
// raspona letve (kota za akumulaciju): takav upisan prije provjere raspona
// (8. 10. 2026.) nije razina od koje bi se mjerilo — inače bi ispravna
// vrijednost između dva zaglavljena −1102 cm ispala kao skok.
func tockeSirovih(sati map[int64]sirovoOcitanje, kota bool) ([]int64, []skok.Tocka) {
	var redom []int64
	for sat, s := range sati {
		if s.cm.Valid && models.VodostajURasponu(float64(s.cm.Int64), kota) {
			redom = append(redom, sat)
		}
	}
	slices.Sort(redom)
	tocke := make([]skok.Tocka, len(redom))
	for i, sat := range redom {
		s := sati[sat]
		tocke[i] = skok.Tocka{Kad: time.Unix(sat*3600, 0).UTC(), Cm: float64(s.cm.Int64), Stalna: s.rucno}
	}
	return redom, tocke
}

// upozorenjaSkokova su napomene o izbačenim skokovima u zadnja
// SkokNapomenaSati sati izdanja, jedna po letvi.
func upozorenjaSkokova(skokovi []IzbaceniSkok, sada int64) []Upozorenje {
	po := map[string][]IzbaceniSkok{}
	var letve []string
	for _, s := range skokovi {
		if s.Sat <= sada-SkokNapomenaSati {
			continue
		}
		if _, bilo := po[s.Letva]; !bilo {
			letve = append(letve, s.Letva)
		}
		po[s.Letva] = append(po[s.Letva], s)
	}
	out := make([]Upozorenje, 0, len(letve))
	for _, l := range letve {
		out = append(out, Upozorenje{Vrsta: VrstaSkok, Tezina: TezinaNapomena, Letva: l, Opis: opisSkokova(po[l])})
	}
	return out
}

// opisSkokova je napomena o izbačenim skokovima jedne letve, npr.
// „prognoza ne uzima 830 cm iz 24. 10. u 21 h: odskočilo je od −123 cm, a
// iduće očitanje vratilo se na −121 cm”.
//
// Vrijednosti iznad gornje granice letve stoje zajedno, jer ih mjerni uređaj
// u kvaru daje satima: „prognoza ne uzima 14 očitanja od 2. 12. u 23 h do
// 3. 12. u 12 h: viša su od najvišeg zabilježenog vodostaja letve (700 cm)
// za više od 100 cm”; kad je granica odmjerena od praga, „… viša su od
// najvišeg praga obrane letve (700 cm) za više od 100 cm”.
func opisSkokova(s []IzbaceniSkok) string {
	var ostali, iznad []IzbaceniSkok
	for _, x := range s {
		if x.IznadNajviseg {
			iznad = append(iznad, x)
		} else {
			ostali = append(ostali, x)
		}
	}
	dijelovi := opisiRedom(ostali)
	if len(iznad) > 0 {
		dijelovi = append(dijelovi, opisIznadNajviseg(iznad))
	}
	return "prognoza ne uzima " + strings.Join(dijelovi, "; ")
}

// opisiRedom opisuje izbačene vrijednosti redom. Očitanja nakon istog
// ispada (isti sat smirenja) opisuju se zajedno, na mjestu prvoga od njih.
func opisiRedom(s []IzbaceniSkok) []string {
	var dijelovi []string
	ispad, mjesto := map[int64][]IzbaceniSkok{}, map[int64]int{}
	for _, x := range s {
		if !x.NakonIspada || x.UKvar {
			dijelovi = append(dijelovi, opisSkoka(x))
			continue
		}
		if _, ima := mjesto[x.SmirenoSat]; !ima {
			mjesto[x.SmirenoSat] = len(dijelovi)
			dijelovi = append(dijelovi, "")
		}
		ispad[x.SmirenoSat] = append(ispad[x.SmirenoSat], x)
	}
	for sat, i := range mjesto {
		dijelovi[i] = opisNakonIspada(ispad[sat])
	}
	return dijelovi
}

// opisNakonIspada opisuje očitanja odbačena nakon ispada mjernog uređaja
// koja su se smirila u istom satu (redom vremena, barem jedno): „prvo
// očitanje nakon ispada mjernog uređaja, … cm (<dan> u <sat>); uređaj se
// smirio tek <dan> u <sat> na … cm” ili „prva 3 očitanja nakon ispada
// mjernog uređaja (od … do …, od … do … cm): …”.
func opisNakonIspada(s []IzbaceniSkok) string {
	smirio := fmt.Sprintf("uređaj se smirio tek %s na %s cm", satOpisa(s[0].SmirenoSat), cmHR(s[0].SmirenoCm))
	if len(s) == 1 {
		return fmt.Sprintf("prvo očitanje nakon ispada mjernog uređaja, %s cm (%s); %s", cmHR(s[0].Cm), satOpisa(s[0].Sat), smirio)
	}
	najm, najv := s[0].Cm, s[0].Cm
	for _, x := range s {
		najm, najv = math.Min(najm, x.Cm), math.Max(najv, x.Cm)
	}
	return fmt.Sprintf("prva %d %s nakon ispada mjernog uređaja (od %s do %s, od %s do %s cm): %s", len(s),
		models.UzBrojHR(len(s), "očitanje", "očitanja", "očitanja"), satOpisa(s[0].Sat), satOpisa(s[len(s)-1].Sat),
		cmHR(najm), cmHR(najv), smirio)
}

// opisIznadNajviseg opisuje vrijednosti iznad gornje granice letve (redom
// vremena, barem jednu).
func opisIznadNajviseg(s []IzbaceniSkok) string {
	razlog := fmt.Sprintf("od %s (%s cm) za više od %d cm", osnovaGranice(s[0].OdPraga), cmHR(s[0].Najvisi), models.IznadNajvisegCm)
	if len(s) == 1 {
		return fmt.Sprintf("%s cm (%s): više je %s", cmHR(s[0].Cm), satOpisa(s[0].Sat), razlog)
	}
	return fmt.Sprintf("%d %s od %s do %s: viša su %s", len(s), models.UzBrojHR(len(s), "očitanje", "očitanja", "očitanja"),
		satOpisa(s[0].Sat), satOpisa(s[len(s)-1].Sat), razlog)
}

func opisSkoka(s IzbaceniSkok) string {
	o := fmt.Sprintf("%s cm (%s): ", cmHR(s.Cm), satOpisa(s.Sat))
	if s.UKvar {
		return o + opisPredKvarom(s)
	}
	switch {
	case s.NakonRupe && s.Ceka:
		return o + "stiglo je nakon prekida u očitanjima i čeka potvrdu sljedećeg očitanja"
	case s.NakonRupe:
		return o + "stiglo je nakon prekida u očitanjima, a iduća dva očitanja su " + cmHR(s.Poslije) + " i " + cmHR(s.Poslije2) + " cm"
	case s.Ceka:
		return o + "odskočilo je od " + cmHR(s.Prije) + " cm, a idućeg očitanja još nema, pa čeka potvrdu"
	}
	return o + "odskočilo je od " + cmHR(s.Prije) + " cm, a iduće očitanje vratilo se na " + cmHR(s.Poslije) + " cm"
}

// opisPredKvarom kaže zašto je izbačena vrijednost iza koje su očitanja
// otišla iznad gornje granice letve.
func opisPredKvarom(s IzbaceniSkok) string {
	iza := ", a iduća očitanja su iznad " + osnovaGranice(s.OdPraga)
	if s.NakonRupe {
		return "stiglo je nakon prekida u očitanjima" + iza
	}
	return "odskočilo je od " + cmHR(s.Prije) + " cm" + iza
}

// osnovaGranice je ono od čega je gornja granica letve odmjerena, u
// genitivu: najviši zabilježeni vodostaj ili, uz odPraga, najviši prag
// obrane.
func osnovaGranice(odPraga bool) string {
	if odPraga {
		return "najvišeg praga obrane letve"
	}
	return "najvišeg zabilježenog vodostaja letve"
}

// cmHR piše cijele centimetre s pravim znakom minus, kako se piše u tekstu.
func cmHR(v float64) string {
	return strings.Replace(strconv.Itoa(int(math.Round(v))), "-", "−", 1)
}
