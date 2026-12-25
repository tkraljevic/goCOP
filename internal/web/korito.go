package web

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"gocop/internal/models"
)

// Crtež poprečnog profila korita s vodom u njemu.
//
// Snimka korita je niz točaka (udaljenost od početka, apsolutna kota dna).
// Vodostaj je u centimetrima iznad kote nule letve, pa se obje veličine svode
// na istu apsolutnu kotu i onda na koordinate crteža. Time se vidi ono što se
// iz broja ne vidi: koliko je vode u koritu i gdje su obale.

// KoritoPostavke biraju kako se korito crta. Na kartici letve dovoljna je
// slika korita s vodom; ispod grafa očitanja treba i pojas kroz koji je voda
// išla i stupnjevi obrane, jer se tek s njima vidi koliko korita ostaje.
type KoritoPostavke struct {
	Sirina, Visina float64
	Lijevo         float64      // rub za oznake osi; uži crtež traži širi rub
	Pragovi        []PragKorita // stupnjevi obrane ucrtani na korito
	PojasOd        int          // najniži vodostaj razdoblja, cm
	PojasDo        int          // najviši
	ImaPojas       bool
	OsUCm          bool    // podjele na okruglim centimetrima na letvi, ne na okruglim metrima
	Desno          float64 // rub za brojke druge osi; nula znači uski rub bez nje

	// KotaNova je kota nule letve u novom visinskom sustavu. Profil je snimljen
	// u onom sustavu u kojem mu stoji KotaNule — na Batini u TRST-u — pa se
	// razlika računa iz same letve i ne upisuje se nigdje kao konstanta.
	// Nula znači da novog sustava nema i da se kote prikazuju kako su snimljene.
	KotaNova   float64
	NazivNovog string
}

// PragKorita je jedan stupanj obrane iskazan u centimetrima na letvi.
type PragKorita struct {
	Cm    int
	Label string
	Class string
}

// KoritoCrtez je profil pripremljen za crtanje, u koordinatama slike.
type KoritoCrtez struct {
	Sirina, Visina int     // veličina slike
	Korito         string  // točke dna, za polyline
	Voda           string  // površina vode, za polygon
	ImaVode        bool    // vodostaj je iznad dna
	VodostajCm     int     // vodostaj koji je nacrtan
	KotaVode       float64 // apsolutna kota vodne plohe, m
	YVode          float64 // gdje crta vodne plohe stoji na slici
	Dno            float64 // najniža kota korita, m
	DubinaM        float64 // dubina nad najnižom točkom
	SirinaVodeM    float64 // širina vodne plohe
	KoteY          []KotaOznaka
	Datum          string

	// Ucrtani stupnjevi obrane i pojas kroz koji je voda išla u razdoblju
	// koje graf iznad prikazuje.
	Pragovi          []KotaOznaka
	PojasY, PojasH   float64
	ImaPojas         bool
	PojasOd, PojasDo int
	// Krajevi snimka u centimetrima na letvi. Snimanje počinje na lijevoj
	// obali — tako je označeno na izvornim listovima HIS-2000, okomitim
	// natpisima „Lijeva obala“ i „Desna obala“ na krajevima crteža.
	LijevaCm, DesnaCm int
	NizaObalaCm       int  // niža od dvije: preko nje voda prva izlazi iz snimka
	OdrezanSnimak     bool // voda je viša od niže obale, pa snimak razinu ne pokriva
	DnoCm             int
	VodaX0, VodaX1    float64 // dokle vodna ploha seže na slici
	VodaNatpis        string  // vodostaj i kota, ispisani na samoj plohi
	VodaNatpisX       float64
	VodaNatpisSidro   string
	VodaNatpisDy      float64
	// Protok ispisan ispod natpisa vode, u vodi kad je ima dovoljno, inače
	// iznad; prazno kad se protok ne zna
	ProtokNatpis string
	ProtokDy     float64
	// Stacionaža krajeva snimka. Koja je to obala izvorne datoteke ne kažu,
	// pa crtež govori ono što zna: koliko je metara od početka snimanja.
	PocetakM, KrajM float64
	PocetakX, KrajX float64
	Lijevo          float64 // rub za oznake osi
	SirinaPlohe     float64 // od lijevog ruba do desnog kraja slike
	OsUCm           bool    // os govori u centimetrima na letvi, inače u metrima nad morem

	// Druga os. Ista visina čita se s dvije strane: lijevo apsolutna kota,
	// desno vodostaj koji bi joj na letvi odgovarao — ili obrnuto, ovisno o
	// tome čemu crtež služi.
	DvijeOsi bool
	Desno    float64

	// Sustav je visinski sustav u kojem su ispisane kote, i koliko je za to
	// pomaknuto od onoga u kojem je profil snimljen.
	Sustav       string
	PomakSustava float64
	SustavSnimke string
}

// OsX je gdje stoje brojke okomite osi, poravnate desno.
func (c *KoritoCrtez) OsX() float64 { return c.Lijevo - 4 }

// SirinaPojasa je koliko je pojas širok: do druge osi, ne do ruba slike.
func (c *KoritoCrtez) SirinaPojasa() float64 { return c.DesnaOsCrtaX() - c.Lijevo }

// DesnaOsX je gdje stoje brojke druge osi, poravnate lijevo.
func (c *KoritoCrtez) DesnaOsX() float64 { return float64(c.Sirina) - c.Desno + 4 }

// DesnaOsCrtaX je dokle sežu vodoravne crte kad postoji druga os.
func (c *KoritoCrtez) DesnaOsCrtaX() float64 {
	if c.DvijeOsi {
		return float64(c.Sirina) - c.Desno
	}
	return float64(c.Sirina)
}

// NazivOsi kaže u čemu su brojke uz lijevu os.
func (c *KoritoCrtez) NazivOsi() string {
	if c.OsUCm {
		return "cm na letvi"
	}
	if c.Sustav != "" {
		return "m n.m. " + c.Sustav
	}
	return "m n.m."
}

// NazivDesneOsi je ono drugo: uz kotu stoji vodostaj koji bi joj odgovarao,
// uz vodostaj kota. Ista crta, dvije mjere — bez toga se s presjeka ne da
// očitati koji vodostaj koju visinu korita doseže.
func (c *KoritoCrtez) NazivDesneOsi() string {
	if c.OsUCm {
		if c.Sustav != "" {
			return "m n.m. " + c.Sustav
		}
		return "m n.m."
	}
	return "cm na letvi"
}

// NatpisX je gdje počinje natpis praga. Ne uz samu os: ondje natpis pada na
// obalu, koja je na strmom profilu upravo na tom mjestu. Pomaknut je u korito,
// gdje je crtež prazan, ali ne do sredine — ondje stoji kota vode.
func (c *KoritoCrtez) NatpisX() float64 { return c.Lijevo + c.SirinaPlohe*0.28 }

// sirinaNatpisa procjenjuje koliko je natpis širok u koordinatama crteža.
// Točnu širinu zna tek preglednik, ali za razmicanje natpisa dovoljna je
// procjena — pogreška od nekoliko postotaka ne mijenja odluku sudaraju li se.
func sirinaNatpisa(tekst string, font float64) float64 {
	return float64(utf8.RuneCountInString(tekst)) * font * 0.55
}

// postaviProtok stavlja natpis protoka uz natpis vode: u vodu kad je
// dovoljno duboka da ga primi, inače iznad, u drugi red
func (c *KoritoCrtez) postaviProtok(natpis string) {
	c.ProtokNatpis = natpis
	if natpis == "" {
		return
	}
	korak := 14.0
	if c.Sirina < 600 {
		korak = 18.0
	}
	switch {
	case c.VodaNatpisDy > 0:
		c.ProtokDy = c.VodaNatpisDy + korak
	case c.VodaNatpisDy < -6:
		c.ProtokDy = c.VodaNatpisDy - korak
	case float64(c.Visina)-c.YVode > 40:
		c.ProtokDy = 14
	default:
		c.ProtokDy = -20
	}
}

// smjestiVodaNatpis stavlja kotu vodne plohe na sredinu vode, a kad ondje već
// stoji natpis praga na istoj visini — velika voda dolazi upravo do pragova —
// pomiče je iza njega. Bez toga se pri visokom vodostaju dva natpisa preklope
// i nijedan se ne može pročitati.
func (c *KoritoCrtez) smjestiVodaNatpis(font float64) {
	c.VodaNatpis = brojHR(c.VodostajCm) + " cm · " + brojHRf(c.KotaVode, 2) + " m"
	c.VodaNatpisSidro = "middle"
	c.VodaNatpisDy = -6
	sirina := sirinaNatpisa(c.VodaNatpis, font)
	sredina := (c.VodaX0 + c.VodaX1) / 2
	c.VodaNatpisX = sredina

	od, do := sredina-sirina/2, sredina+sirina/2
	pocetak := c.NatpisX()
	najdalje := 0.0
	for _, pr := range c.Pragovi {
		if math.Abs(pr.Y-c.YVode) > font+3 {
			continue // različite visine, natpisi se ne dodiruju
		}
		kraj := pocetak + sirinaNatpisa(pr.Label+" "+brojHR(pr.Cm), font)
		if kraj > od && pocetak < do && kraj > najdalje {
			najdalje = kraj
		}
	}
	if najdalje == 0 {
		return
	}
	if najdalje+10+sirina <= c.DesnaOsCrtaX()-4 {
		c.VodaNatpisX, c.VodaNatpisSidro = najdalje+10, "start"
		return
	}
	// desno nema mjesta: onda lijevo od natpisa praga
	if pocetak-10-sirina >= c.Lijevo+4 {
		c.VodaNatpisX, c.VodaNatpisSidro = pocetak-10, "end"
		return
	}
	// ni sa strane nema mjesta: pomakni iznad ili ispod crte vode
	c.smjestiVodaNatpisOkomito(font, od, do)
}

func (c *KoritoCrtez) smjestiVodaNatpisOkomito(font, od, do float64) {
	razmak := math.Round(font) + 3
	dnoGranica := float64(c.Visina) - 24
	if c.YVode+razmak <= dnoGranica && !c.preklapaPragOkomito(c.YVode+razmak, font, od, do) {
		c.VodaNatpisDy = razmak
		return
	}
	najvisi, najnizi := c.rasponSukobaPraga(font, od, do)
	yGore := najvisi - (razmak + 1)
	if yGore >= font+2 && !c.preklapaPragOkomito(yGore, font, od, do) {
		c.VodaNatpisDy = yGore - c.YVode
		return
	}
	yIspod := najnizi + razmak
	if yIspod <= dnoGranica && !c.preklapaPragOkomito(yIspod, font, od, do) {
		c.VodaNatpisDy = yIspod - c.YVode
		return
	}
	if float64(c.Visina)-c.YVode >= c.YVode {
		c.VodaNatpisDy = razmak
		return
	}
	c.VodaNatpisDy = yGore - c.YVode
}

func (c *KoritoCrtez) rasponSukobaPraga(font, od, do float64) (najvisi, najnizi float64) {
	najvisi, najnizi = c.YVode-6, c.YVode-6
	pocetak := c.NatpisX()
	for _, pr := range c.Pragovi {
		if math.Abs(pr.Y-c.YVode) > font+3 {
			continue
		}
		kraj := pocetak + sirinaNatpisa(pr.Label+" "+brojHR(pr.Cm), font)
		if kraj <= od || pocetak >= do {
			continue
		}
		yPraga := pr.Y - 4
		if yPraga < najvisi {
			najvisi = yPraga
		}
		if yPraga > najnizi {
			najnizi = yPraga
		}
	}
	return najvisi, najnizi
}

func (c *KoritoCrtez) preklapaPragOkomito(yBazna, font, od, do float64) bool {
	pocetak := c.NatpisX()
	for _, pr := range c.Pragovi {
		if math.Abs(yBazna-(pr.Y-4)) >= font+3 {
			continue
		}
		kraj := pocetak + sirinaNatpisa(pr.Label+" "+brojHR(pr.Cm), font)
		if kraj > od && pocetak < do {
			return true
		}
	}
	return false
}

// KotaOznaka je vodoravna crta s ispisanom kotom. Uz apsolutnu kotu nosi i
// vodostaj na letvi: presjek se čita ili uz kotu nule, ili uz graf koji
// govori u centimetrima.
type KotaOznaka struct {
	Y     float64
	Kota  float64
	Cm    int
	Label string
	Class string
	UCm   bool // ispisuje se u centimetrima
}

// Ispis je brojka uz lijevu os, u onome u čemu se os vodi.
func (k KotaOznaka) Ispis() string {
	if k.UCm {
		return brojHR(k.Cm)
	}
	return brojHRf(k.Kota, 0)
}

// DesniIspis je ista visina iskazana onom drugom mjerom.
func (k KotaOznaka) DesniIspis() string {
	if k.UCm {
		return brojHRf(k.Kota, 2)
	}
	return brojHR(k.Cm)
}

// crtajKorito priprema profil za crtanje pri zadanom vodostaju.
func crtajKorito(p models.ProfilKorita, vodostajCm int) *KoritoCrtez {
	return crtajKoritoP(p, vodostajCm, KoritoPostavke{Sirina: 900, Visina: 320})
}

// Mjere presjeka ispod grafa. Uski nije samo stisnuti široki: u sustavu od
// 900 jedinica stisnutom na 340 slikovnih točaka oznake padnu na tri točke,
// pa uski ima svoj koordinatni sustav i širi lijevi rub za brojke.
var (
	// uz graf očitanja: lijevo centimetri na letvi, jer se čita zajedno s njim
	sirokoKorito = KoritoPostavke{Sirina: 900, Visina: 340, Lijevo: 52, Desno: 54, OsUCm: true}
	uskoKorito   = KoritoPostavke{Sirina: 520, Visina: 380, Lijevo: 74, Desno: 62, OsUCm: true}
	// na kartici letve: lijevo metri nad morem, jer se ondje čita uz kotu nule
	sirokoKoritoM = KoritoPostavke{Sirina: 900, Visina: 340, Lijevo: 52, Desno: 44}
	uskoKoritoM   = KoritoPostavke{Sirina: 520, Visina: 380, Lijevo: 74, Desno: 50}
)

// sKoritom dopunjuje mjere pragovima i pojasom, da se obje veličine crtaju iz
// istog opisa.
func (o KoritoPostavke) sKoritom(pragovi []PragKorita, od, do int) KoritoPostavke {
	o.Pragovi = pragovi
	o.PojasOd, o.PojasDo, o.ImaPojas = od, do, do > od
	return o
}

// uSustavu daje mjerama kotu nule u novom visinskom sustavu, da se presjek
// prikaže u njemu. Letva bez novog sustava vraća mjere neizmijenjene: kote se
// tada prikazuju kako su snimljene, jer se razlika nema iz čega izračunati.
func (o KoritoPostavke) uSustavu(st models.Station) KoritoPostavke {
	if st.ZeroDatumNew == nil {
		return o
	}
	o.KotaNova = *st.ZeroDatumNew
	o.NazivNovog = st.ZeroDatumNewSystem
	if o.NazivNovog == "" {
		o.NazivNovog = "HVRS71"
	}
	return o
}

// crtajKoritoP je isti crtež, ali s postavkama.
func crtajKoritoP(p models.ProfilKorita, vodostajCm int, o KoritoPostavke) *KoritoCrtez {
	if len(p.Tocke) < 2 {
		return nil
	}
	w, h := o.Sirina, o.Visina
	if w <= 0 || h <= 0 {
		w, h = 900, 320
	}
	const gore, dolje = 14.0, 26.0
	desno := o.Desno
	if desno <= 0 {
		desno = 12
	}
	lijevo := o.Lijevo
	if lijevo <= 0 {
		lijevo = 52
	}
	x0, x1 := p.Tocke[0].Stacionaza, p.Tocke[len(p.Tocke)-1].Stacionaza
	minV, maxV := p.Tocke[0].Visina, p.Tocke[0].Visina
	for _, t := range p.Tocke {
		if t.Visina < minV {
			minV = t.Visina
		}
		if t.Visina > maxV {
			maxV = t.Visina
		}
	}
	kotaVode := p.KotaNule + float64(vodostajCm)/100
	if kotaVode > maxV {
		maxV = kotaVode
	}
	if kotaVode < minV {
		minV = kotaVode
	}
	// Prag iznad ruba snimka mora se vidjeti: upravo je to podatak koji se
	// traži — koliko korita ostaje iznad zadnjeg stupnja obrane.
	for _, pr := range o.Pragovi {
		k := p.KotaNule + float64(pr.Cm)/100
		if k > maxV {
			maxV = k
		}
	}
	// Malo zraka gore i dolje, da crta vode ne sjedne na rub. Kod visokog
	// korita razmjerni zrak postane metar i pol praznine, pa se ograničava:
	// gore treba stati samo natpis najvišeg praga.
	raspon := maxV - minV
	if raspon <= 0 {
		raspon = 1
	}
	zrakGore, zrakDolje := raspon*0.10, raspon*0.06
	if o.OsUCm {
		zrakGore = math.Min(zrakGore, 0.8)
		zrakDolje = math.Min(zrakDolje, 0.4)
	}
	minV -= zrakDolje
	maxV += zrakGore
	if x1 <= x0 {
		return nil
	}

	sx := func(s float64) float64 { return lijevo + (s-x0)/(x1-x0)*(w-lijevo-desno) }
	sy := func(v float64) float64 { return gore + (maxV-v)/(maxV-minV)*(h-gore-dolje) }

	var korito strings.Builder
	for i, t := range p.Tocke {
		if i > 0 {
			korito.WriteByte(' ')
		}
		fmt.Fprintf(&korito, "%.1f,%.1f", sx(t.Stacionaza), sy(t.Visina))
	}

	c := &KoritoCrtez{
		Sirina: int(w), Visina: int(h),
		Korito:     korito.String(),
		VodostajCm: vodostajCm,
		KotaVode:   kotaVode,
		YVode:      sy(kotaVode),
		Dno:        p.Dno(),
		DubinaM:    kotaVode - p.Dno(),
		Datum:      datumHR(p.Datum),
		DnoCm:      int((p.Dno() - p.KotaNule) * 100),
		PocetakM:   x0, KrajM: x1,
		PocetakX: sx(x0), KrajX: sx(x1),
		Lijevo: lijevo, SirinaPlohe: w - lijevo, OsUCm: o.OsUCm,
		DvijeOsi: o.Desno > 0, Desno: desno,
	}
	// Profil je snimljen u sustavu u kojem mu stoji kota nule. Kad letva ima
	// i novi sustav, kote se prikazuju u njemu — razlika se računa iz same
	// letve, pa nigdje ne stoji upisana kao konstanta i ne može zastarjeti.
	if o.KotaNova != 0 {
		c.PomakSustava = o.KotaNova - p.KotaNule
		c.Sustav = o.NazivNovog
	}
	c.KotaVode += c.PomakSustava
	c.Dno += c.PomakSustava
	c.LijevaCm = int(math.Round((p.Tocke[0].Visina - p.KotaNule) * 100))
	c.DesnaCm = int(math.Round((p.Tocke[len(p.Tocke)-1].Visina - p.KotaNule) * 100))
	c.NizaObalaCm = c.LijevaCm
	if c.DesnaCm < c.NizaObalaCm {
		c.NizaObalaCm = c.DesnaCm
	}
	// Snimak ne seže uvijek do vrha obale: mjerenje 2020. na Batini počinje
	// na +166 cm, a mjerenje 2015. tek na 110. metru. Kad je voda iznad niže
	// obale, crtež je pri toj razini presječen i to se mora reći — inače bi
	// se iz njega čitalo da korita ima koliko ga na papiru ima.
	c.OdrezanSnimak = vodostajCm > c.NizaObalaCm

	// Pojas kroz koji je voda išla u prikazanom razdoblju. Bez njega presjek
	// pokazuje samo trenutak, a graf iznad govori o razdoblju.
	if o.ImaPojas && o.PojasDo > o.PojasOd {
		y0 := sy(p.KotaNule + float64(o.PojasDo)/100)
		y1 := sy(p.KotaNule + float64(o.PojasOd)/100)
		if y1-y0 < 2 {
			y1 = y0 + 2 // razlika manja od dva piksela ipak mora biti vidljiva
		}
		c.PojasY, c.PojasH, c.ImaPojas = y0, y1-y0, true
		c.PojasOd, c.PojasDo = o.PojasOd, o.PojasDo
	}
	for _, pr := range o.Pragovi {
		k := p.KotaNule + float64(pr.Cm)/100
		c.Pragovi = append(c.Pragovi, KotaOznaka{
			Y: sy(k), Kota: k, Cm: pr.Cm, Label: pr.Label, Class: pr.Class})
	}

	// Vodna ploha: dno između mjesta gdje kota vode siječe obale, zatvoreno
	// vodoravnom crtom po vrhu. Presjecišta se traže po odsječcima, jer korito
	// nije glatko nego niz izmjerenih točaka.
	var voda []string
	var prvi, zadnji float64
	imaVode := false
	for i := 1; i < len(p.Tocke); i++ {
		a, b := p.Tocke[i-1], p.Tocke[i]
		if a.Visina > kotaVode && b.Visina > kotaVode {
			continue
		}
		if a.Visina > kotaVode {
			u := (a.Visina - kotaVode) / (a.Visina - b.Visina)
			s := a.Stacionaza + u*(b.Stacionaza-a.Stacionaza)
			if !imaVode {
				prvi = s
			}
			voda = append(voda, fmt.Sprintf("%.1f,%.1f", sx(s), sy(kotaVode)))
			imaVode = true
		}
		if !imaVode {
			prvi = a.Stacionaza
			voda = append(voda, fmt.Sprintf("%.1f,%.1f", sx(a.Stacionaza), sy(a.Visina)))
			imaVode = true
		}
		voda = append(voda, fmt.Sprintf("%.1f,%.1f", sx(b.Stacionaza), sy(nize(b.Visina, kotaVode))))
		zadnji = b.Stacionaza
		if b.Visina > kotaVode {
			u := (kotaVode - a.Visina) / (b.Visina - a.Visina)
			zadnji = a.Stacionaza + u*(b.Stacionaza-a.Stacionaza)
			voda[len(voda)-1] = fmt.Sprintf("%.1f,%.1f", sx(zadnji), sy(kotaVode))
		}
	}
	if imaVode && len(voda) > 2 {
		voda = append(voda, fmt.Sprintf("%.1f,%.1f", sx(zadnji), sy(kotaVode)),
			fmt.Sprintf("%.1f,%.1f", sx(prvi), sy(kotaVode)))
		c.Voda = strings.Join(voda, " ")
		c.ImaVode = true
		c.SirinaVodeM = zadnji - prvi
		c.VodaX0, c.VodaX1 = sx(prvi), sx(zadnji)
		// Uski crtež ima veći font, pa se natpisi ondje brže sudare.
		font := 11.0
		if w < 600 {
			font = 16
		}
		c.smjestiVodaNatpis(font)
	}

	// Vodoravne podjele. Kad se presjek čita uz graf, os govori u
	// centimetrima na letvi i podjele moraju biti okrugle u njima: kota nule
	// je 80,45 m, pa bi okrugli metar dao −845, −445, −45 i nitko to ne čita.
	if o.OsUCm {
		odCm, doCm := (minV-p.KotaNule)*100, (maxV-p.KotaNule)*100
		korakCm := niceStep((doCm - odCm) / 6)
		for k := math.Ceil(odCm/korakCm) * korakCm; k <= doCm; k += korakCm {
			cm := int(math.Round(k))
			c.KoteY = append(c.KoteY, KotaOznaka{
				Y: sy(p.KotaNule + k/100), Kota: p.KotaNule + k/100 + c.PomakSustava,
				Cm: cm, UCm: true})
		}
		return c
	}
	// Podjele moraju biti okrugle u sustavu u kojem se ispisuju, ne u onom u
	// kojem je snimljeno: pomak od 26 cm inače daje 80, 81, 82 na crti koja
	// zapravo stoji na 80,26.
	korak := 1.0
	for (maxV-minV)/korak > 8 {
		korak *= 2
	}
	odP, doP := minV+c.PomakSustava, maxV+c.PomakSustava
	for k := math.Ceil(odP/korak) * korak; k <= doP; k += korak {
		sirovo := k - c.PomakSustava
		c.KoteY = append(c.KoteY, KotaOznaka{Y: sy(sirovo), Kota: k,
			Cm: int(math.Round((sirovo - p.KotaNule) * 100))})
	}
	return c
}

// datumHR ispisuje datum onako kako se kod nas piše (models.DatumHR),
// 18. 8. 2020., u izvješću letve, snimkama korita i računima prognoze. U
// arhivi stoji kao 2020-08-18, jer se tako i sortira.
func datumHR(s string) string { return models.DatumHR(s) }

// nize vraća nižu od dvije kote
func nize(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
