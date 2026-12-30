package pomocnik

import (
	"fmt"
	"time"

	"gocop/internal/models"
)

// Tijek vodostaja i udaljenost do praga koje računa alat, a ne model
// (Odluke (5. 12. 2026.), alati prema greškama čitanja). Na ispitu alata
// mali model je promjenu za 24 h, najviši i najniži vodostaj i razliku do
// praga računao napamet iz redaka očitanja, i često krivo. Ista polja
// imaju isto ime u get_station i get_readings.

// Granice računa tijeka. Promjena za 24 h uzima očitanje najbliže 24 h
// prije zadnjeg, a najviše 4 h dalje od toga. Trend gleda očitanje oko 6 h
// prije zadnjeg (od 3 do 12 h), a kad ga nema, promjenu za 24 h. Promjena
// za 6 h do 2 cm je mala; uz promjenu za 24 h od 5 cm ili više voda polako
// raste ili opada (spora voda na Dunavu), a miruje samo kad su obje male.
// Odluke glavnog agenta (5. 12. 2026.).
const (
	razmakPromjene   = 24 * time.Hour
	odstupanjeDana   = 4 * time.Hour
	razmakTrenda     = 6 * time.Hour
	najkraciTrend    = 3 * time.Hour
	najduljiTrend    = 12 * time.Hour
	mirovanjeDoCm    = 2
	sporoOdCm        = 5
	trendRaste       = "raste"
	trendPada        = "pada"
	trendPolakoRaste = "polako raste"
	trendPolakoPada  = "polako opada"
	trendPadaNakon   = "pada nakon porasta"
	trendRasteNakon  = "raste nakon pada"
	trendMiruje      = "miruje"
	trendNepoznat    = "nepoznato"
	nemaPrethodnog   = "nema očitanja s vodostajem prije zadnjeg"
	nemaDanPrije     = "nema očitanja istog izvora od 20 do 28 sati prije zadnjeg"
	nemaTrendaOcitan = "nema očitanja istog izvora od 3 do 12 sati ni od 20 do 28 sati prije zadnjeg"
)

// Vrste izvora za tijek: ručno očitanje uspoređuje se samo s ručnim, a
// preuzeto (mjerni uređaj, javna stranica, arhiva) s preuzetim, jer uređaj
// zna odstupati od letve desetke centimetara dok ispravak po ručnom nije
// uveden, pa bi miješani par dao lažan rast ili pad
const (
	vrstaRucna    = "ručna očitanja"
	vrstaPreuzeta = "preuzeta očitanja"
)

// TijekJa je kako se vodostaj kretao do zadnjeg očitanja, uvijek iz para
// očitanja istog izvora. Promjena za 24 h je vodostaj na kraju para minus
// vodostaj iz Change24hFromAt, a Change24hBasis kaže od kada do kada i iz
// kojeg izvora; kad je nema, Change24hUnknown kaže zašto. TrendBasis kaže
// iz čega je trend (ili zašto nije poznat).
type TijekJa struct {
	Change24hCm      *int       `json:"change_24h_cm,omitempty"`
	Change24hFromAt  *time.Time `json:"change_24h_from_at,omitempty"`
	Change24hBasis   string     `json:"change_24h_basis,omitempty"`
	Change24hUnknown string     `json:"change_24h_unknown,omitempty"`
	Trend            string     `json:"trend,omitempty"` // prazno samo uz ručnu oznaku kvara
	TrendBasis       string     `json:"trend_basis,omitempty"`
}

// VodostajUJa je vodostaj u jednom trenutku (najviši ili najniži u
// razdoblju)
type VodostajUJa struct {
	LevelCm int       `json:"level_cm"`
	At      time.Time `json:"at"`
}

// PragoviSadaJa je zadnji vodostaj prema pragovima obrane letve. Reached
// je prag koji vodostaj doseže, Next sljedeći prag iznad njega, oba kao
// „prag redovne obrane”, da se ne pročitaju kao proglašena obrana. Kad
// usporedbe nema, Note kaže zašto.
type PragoviSadaJa struct {
	LevelCm        *int   `json:"level_cm,omitempty"`
	Reached        string `json:"reached,omitempty"`
	ReachedCm      *int   `json:"reached_cm,omitempty"`
	AboveReachedCm *int   `json:"above_reached_cm,omitempty"`
	Next           string `json:"next,omitempty"`
	NextCm         *int   `json:"next_cm,omitempty"`
	ToNextCm       *int   `json:"to_next_cm,omitempty"`
	Note           string `json:"note,omitempty"`
	// Thresholds je vodostaj prema svakom pragu letve, redom stadija
	Thresholds []PragLetveJa `json:"thresholds,omitempty"`
	// stanje praga uz kvar mjernog uređaja (get_station)
	StadijUzKvarJa
}

// Napomene uz usporedbu s pragovima
const (
	ispodPragova      = "ispod prvog praga"
	iznadSvihPragova  = "Vodostaj je na najvišem pragu ili iznad njega; viših pragova nema."
	pragoviBezBroja   = "Pragovi letve nisu upisani brojem, pa se vodostaj s njima ne uspoređuje."
	pragoviKota       = "Letva vodi kotu akumulacije, a ne vodostaj; s pragovima se ne uspoređuje."
	pragoviBezOcitanj = "Letva nema očitanja s vodostajem."
)

// sVodostajem su očitanja s vodostajem koji ide u račun, a na letvi bez kote
// nule s kotom vode, redom kako su došla (najnovije prvo). Procjena ili
// nepouzdano očitanje ostaje u popisu očitanja, ali ne ulazi u sažetak ni u
// trend.
func sVodostajem(ocitanja []models.Reading) []models.Reading {
	out := make([]models.Reading, 0, len(ocitanja))
	for _, rd := range ocitanja {
		if rd.VodostajZaGraf() {
			out = append(out, rd)
		}
	}
	return out
}

// vrstaTijeka: ručno ili preuzeto
func vrstaTijeka(rd models.Reading) string {
	if vrstaIzvora(rd) == IzvorRucno {
		return vrstaRucna
	}
	return vrstaPreuzeta
}

// istaVrsta su očitanja zadane vrste, redom (najnovije prvo)
func istaVrsta(ocitanja []models.Reading, vrsta string) []models.Reading {
	var out []models.Reading
	for _, rd := range ocitanja {
		if vrstaTijeka(rd) == vrsta {
			out = append(out, rd)
		}
	}
	return out
}

// parTijeka je najnovije očitanje jedne vrste i očitanja iste vrste oko
// 24 h i oko 6 h prije njega
type parTijeka struct {
	vrsta     string
	kraj      models.Reading
	dan, sest *models.Reading
}

func noviPar(niz []models.Reading, vrsta string) parTijeka {
	p := parTijeka{vrsta: vrsta, kraj: niz[0]}
	p.dan = najblizePrije(niz, p.kraj.MeasuredAt.Add(-razmakPromjene), razmakPromjene-odstupanjeDana, razmakPromjene+odstupanjeDana)
	p.sest = najblizePrije(niz, p.kraj.MeasuredAt.Add(-razmakTrenda), najkraciTrend, najduljiTrend)
	return p
}

func (p parTijeka) ima() bool { return p.dan != nil || p.sest != nil }

// tijekVodostaja računa promjenu za 24 h i trend do prvog (najnovijeg)
// očitanja; očitanja su najnovije prvo i sva s vodostajem. Par se traži
// među očitanjima iste vrste kao zadnje; kad ga nema, iz druge vrste, ako
// joj je najnovije očitanje najviše 12 h starije od zadnjeg.
func tijekVodostaja(ocitanja []models.Reading) TijekJa {
	if len(ocitanja) < 2 {
		return TijekJa{Change24hUnknown: nemaPrethodnog, Trend: trendNepoznat, TrendBasis: nemaPrethodnog}
	}
	zadnje := ocitanja[0]
	vrsta := vrstaTijeka(zadnje)
	p := noviPar(istaVrsta(ocitanja, vrsta), vrsta)
	if !p.ima() {
		druga := vrstaPreuzeta
		if vrsta == vrstaPreuzeta {
			druga = vrstaRucna
		}
		if niz := istaVrsta(ocitanja, druga); len(niz) > 0 && zadnje.MeasuredAt.Sub(niz[0].MeasuredAt) <= najduljiTrend {
			if q := noviPar(niz, druga); q.ima() {
				p = q
			}
		}
	}
	if !p.ima() {
		return TijekJa{Change24hUnknown: nemaDanPrije, Trend: trendNepoznat, TrendBasis: nemaTrendaOcitan}
	}
	return p.tijek()
}

// tijek je promjena za 24 h i trend iz para. Trend i promjena za 24 h
// nikad ne govore suprotno: kad promjena za 6 h ide drugim smjerom od one
// za 24 h, trend to kaže („pada nakon porasta”), a osnova navodi obje.
func (p parTijeka) tijek() TijekJa {
	out, d24, osnova24 := p.promjena24()
	if p.sest == nil {
		out.Trend, out.TrendBasis = trendDan(*d24), osnova24
		return out
	}
	d6 := *p.kraj.LevelCm - *p.sest.LevelCm
	out.Trend, out.TrendBasis = trendSest(d6, d24), osnovaPara(p.kraj, *p.sest, p.vrsta)
	if d24 != nil {
		out.TrendBasis += "; za 24 h " + promjenaCm(*d24)
	}
	if out.Trend == trendPolakoRaste || out.Trend == trendPolakoPada {
		out.TrendBasis = osnova24 + fmt.Sprintf("; u zadnjih %.0f h %s", satiPara(p.kraj, *p.sest), promjenaCm(d6))
	}
	return out
}

// promjena24 je promjena za 24 h iz para; d24 i osnova su prazni kad
// očitanja od prije 24 h nema
func (p parTijeka) promjena24() (out TijekJa, d24 *int, osnova string) {
	if p.dan == nil {
		return TijekJa{Change24hUnknown: nemaDanPrije}, nil, ""
	}
	d := *p.kraj.LevelCm - *p.dan.LevelCm
	kad := p.dan.LocalTime()
	out.Change24hCm, out.Change24hFromAt = &d, &kad
	out.Change24hBasis = fmt.Sprintf("%s od %s do %s, %s", promjenaCm(d), vrijemeTijeka(*p.dan), vrijemeTijeka(p.kraj), p.vrsta)
	return out, &d, osnovaPara(p.kraj, *p.dan, p.vrsta)
}

// trendSest je trend iz promjene za 6 h, a kad je ona mala, iz promjene
// za 24 h; kad idu suprotnim smjerom, trend kaže „nakon”
func trendSest(d6 int, d24 *int) string {
	velik6 := abs(d6) > mirovanjeDoCm
	switch {
	case velik6 && d24 != nil && abs(*d24) > mirovanjeDoCm && (d6 > 0) != (*d24 > 0):
		return smjer(d6, trendRasteNakon, trendPadaNakon)
	case velik6:
		return smjer(d6, trendRaste, trendPada)
	case d24 != nil && abs(*d24) >= sporoOdCm:
		return smjer(*d24, trendPolakoRaste, trendPolakoPada)
	}
	return trendMiruje
}

// trendDan je trend kad je poznata samo promjena za 24 h. Riječi su iste
// kao uz očitanje od prije 6 h: „raste” tek kad je porast brži od
// mirovanja u svakih 6 h, a manji porast od sporoOdCm je „polako raste”.
func trendDan(d24 int) string {
	if abs(d24) > 4*mirovanjeDoCm {
		return smjer(d24, trendRaste, trendPada)
	}
	if abs(d24) >= sporoOdCm {
		return smjer(d24, trendPolakoRaste, trendPolakoPada)
	}
	return trendMiruje
}

// smjer: pozitivna promjena raste, ostale padaju; zove se samo za
// promjenu koja nije mirovanje
func smjer(d int, raste, pada string) string {
	if d > 0 {
		return raste
	}
	return pada
}

func abs(d int) int {
	if d < 0 {
		return -d
	}
	return d
}

// osnovaPara: „+8 cm u 6 h (od 4. 12. u 01:00, preuzeta očitanja)”
func osnovaPara(kraj, prije models.Reading, vrsta string) string {
	return fmt.Sprintf("%s u %.0f h (od %s, %s)", promjenaCm(*kraj.LevelCm-*prije.LevelCm), satiPara(kraj, prije), vrijemeTijeka(prije), vrsta)
}

func satiPara(kraj, prije models.Reading) float64 {
	return kraj.MeasuredAt.Sub(prije.MeasuredAt).Round(time.Hour).Hours()
}

// vrijemeTijeka: „4. 12. u 01:00”, naše vrijeme
func vrijemeTijeka(rd models.Reading) string {
	t := rd.LocalTime()
	return fmt.Sprintf("%d. %d. u %s", t.Day(), t.Month(), t.Format("15:04"))
}

// najblizePrije je očitanje najbliže trenutku cilj, a od prvog očitanja
// udaljeno od najmanje do najviše; nil kad takvog nema
func najblizePrije(ocitanja []models.Reading, cilj time.Time, najmanje, najvise time.Duration) *models.Reading {
	zadnje := ocitanja[0].MeasuredAt
	var out *models.Reading
	for i := 1; i < len(ocitanja); i++ {
		razmak := zadnje.Sub(ocitanja[i].MeasuredAt)
		if razmak < najmanje || razmak > najvise {
			continue
		}
		if out == nil || udaljenost(ocitanja[i].MeasuredAt, cilj) < udaljenost(out.MeasuredAt, cilj) {
			out = &ocitanja[i]
		}
	}
	return out
}

func udaljenost(a, b time.Time) time.Duration {
	if a.After(b) {
		return a.Sub(b)
	}
	return b.Sub(a)
}

// krajnostiRazdoblja su najviši i najniži vodostaj među očitanjima (prvo
// pojavljivanje, a očitanja su najnovije prvo, pa najnovije)
func krajnostiRazdoblja(ocitanja []models.Reading) (*VodostajUJa, *VodostajUJa) {
	var vrh, dno *models.Reading
	for i := range ocitanja {
		rd := &ocitanja[i]
		if vrh == nil || *rd.LevelCm > *vrh.LevelCm {
			vrh = rd
		}
		if dno == nil || *rd.LevelCm < *dno.LevelCm {
			dno = rd
		}
	}
	if vrh == nil {
		return nil, nil
	}
	return &VodostajUJa{LevelCm: *vrh.LevelCm, At: vrh.LocalTime()}, &VodostajUJa{LevelCm: *dno.LevelCm, At: dno.LocalTime()}
}

// pragoviSada uspoređuje vodostaj s pragovima letve istim pravilom kao
// stadij uz očitanje (models.Station.CalculateDefensePhase): prag je
// dosegnut kad je vodostaj na njemu ili iznad
func pragoviSada(st models.Station, razina *int) *PragoviSadaJa {
	out := &PragoviSadaJa{LevelCm: razina}
	switch {
	case st.KotaNM:
		out.Note = pragoviKota
		return out
	case razina == nil:
		out.Note = pragoviBezOcitanj
		return out
	}
	st = st.UsporediviPragovi(*razina)
	pragovi := upotrebljiviPragovi(st)
	if len(pragovi) == 0 {
		out.Note = pragoviBezBroja
		return out
	}
	out.Thresholds = sviPragoviLetve(st, razina)
	// dosegnut je najviši stadij čiji je prag ispod vodostaja, a sljedeći
	// je prvi viši stadij s pragom iznad vodostaja (i kad su pragovi upisani
	// izvan reda)
	dosegnut := -1
	for i, p := range pragovi {
		if *razina >= *p.prag.Cm {
			dosegnut = i
		}
	}
	out.Reached = ispodPragova
	if dosegnut >= 0 {
		cm := *pragovi[dosegnut].prag.Cm
		iznad := *razina - cm
		out.Reached, out.ReachedCm, out.AboveReachedCm = pragStadija(pragovi[dosegnut].faza), &cm, &iznad
	}
	for _, p := range pragovi[dosegnut+1:] {
		if cm := *p.prag.Cm; cm > *razina {
			do := cm - *razina
			out.Next, out.NextCm, out.ToNextCm = pragStadija(p.faza), &cm, &do
			return out
		}
	}
	out.Note = iznadSvihPragova
	return out
}

// pragFaze je prag letve uz svoj stadij
type pragFaze struct {
	faza models.DefensePhase
	prag models.Threshold
}

// upotrebljiviPragovi su pragovi letve upisani brojem, redom stadija
func upotrebljiviPragovi(st models.Station) []pragFaze {
	var out []pragFaze
	for _, p := range []pragFaze{{models.PhasePrep, st.Prep}, {models.PhaseRegular, st.Regular},
		{models.PhaseEmergency, st.Emergency}, {models.PhaseState, st.State}} {
		if p.prag.IsUsable() {
			out = append(out, p)
		}
	}
	return out
}

// promjenaCm je promjena s predznakom, a nula je „bez promjene”: mali
// model „+0 cm” zna pročitati kao porast
func promjenaCm(d int) string {
	if d == 0 {
		return "bez promjene"
	}
	return fmt.Sprintf("%+d cm", d)
}
