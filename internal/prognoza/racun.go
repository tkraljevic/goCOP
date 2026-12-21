package prognoza

import (
	"fmt"
	"math"
	"sort"
)

// Račun prognoze: uzme se zadnji sat, pa se niz lancem prenosi nizvodno.
//
// Vrijednost se traži rekurzivno. Za sat koji je prošao uzima se izmjereno; za
// sat koji tek dolazi računa se iz uzvodnih letvi, a one opet iz svojih. Lanac
// se sam zaustavi ondje gdje mu ponestane ulaza — i upravo to je doseg
// prognoze. Bez oborine dalje od toga nema što reći.
//
// Uz svaku vrijednost ide raspon: koliko se očekuje da promaši. Za izmjereno
// je nula, za računato je rasap pojasa, a kroz lanac se raspon prenosi
// nagibom i zbraja kvadratno — promašaji uzvodnih letvi nisu isti promašaj, pa
// se ne zbrajaju kao da jesu.

// PoluvijekIspravka je koliko brzo se zaboravlja razlika između modela i
// mjerenja u trenutku izdavanja. Model koji je u tom trenutku bio 20 cm
// prenizak bit će prenizak i sat poslije, pa se ta razlika nosi naprijed — ali
// sve slabije, jer se s vremenom gubi u onome što tek dolazi. Bez toga lanac
// na donjoj Dravi na 48 sati sustavno dodaje vodu: promašaj na Moslavini bio
// je +51 cm, na Donjem Miholjcu +37.
var PoluvijekIspravka = 48.0

// StalniIspravakSati je koliko sati unatrag se mjeri stalni dio pogreške
// modela; 0 isključuje. Ispravak se dijeli na dva dijela: stalni je medijan
// pogreške u tom prozoru i ostaje cijelim dosegom, a prolazni (razlika do
// pogreške u izdanju) blijedi s PoluvijekIspravka.
//
// Bez toga model koji na trenutnoj vodi stalno griješi vuče prognozu prema
// sebi: 27. 9. 2026. Baja je u niskoj vodi tri dana stajala 42–46 cm ispod
// modela iz Dunaföldvára, pa je blijeđenje ispravka od mirne, padajuće vode
// napravilo val od +37 cm do 72. sata, koji je lanac odnio do Iloka. Isto na
// Dravi: Varaždin 42–81 cm ispod modela, Botovo 34–62 m³/s, Osijek 24–36 cm
// iznad.
//
// Stalni dio vrijedi kad je pogreška u prozoru skladna (istog predznaka,
// raspona manjeg od nje same), kad letva ne raste (24-satni srednjak nije
// više od StalniMirnaVodaCm ili StalniMirnaVodaUdio iznad najmanjeg u
// prozoru) i nije u inundaciji. Provjera 2023.–2025. (izdanje svakih 12 h):
// 68 kombinacija letve i dosega bolje, 13 lošije za više od 2 %, zbroj
// pogrešaka −2,6 %; Dunav od Batine do Iloka 4–11 %, Varaždin 11–14 %. Na 619
// poplavnih valova Drava malo bolja (vrh 96 h 90,5 → 88,2 cm), Dunav kroz val
// 48–72 h do 0,9 cm lošiji, vrh jednak.
var StalniIspravakSati = 72

// korakStalnogIspravka je razmak mjerenja pogreške u prozoru; najmanje
// polovica prozora mora imati mjerenje, inače stalnog dijela nema.
const korakStalnogIspravka = 6

// NajveciRazmak je koliko sati smije premostiti između dva očitanja. Letve
// koje se očitavaju triput na dan ostavljaju rupe od osam sati; preko toga se
// ne premošćuje, jer se u međuvremenu val može i popeti i spustiti.
const NajveciRazmak = 12

// Najranije je koliko se unatrag smije tražiti vrijednost koje nema. Dublje
// od toga nije prognoza nego rekonstrukcija, a za nju postoji arhiva.
const Najranije = 240

// Niz su izmjerene satne vrijednosti jedne letve u jednoj veličini, poredane.
type Niz struct {
	Sati   []int64
	Iznosi []float64
}

// NoviNiz slaže niz iz nepoređanih parova.
func NoviNiz(vrijednosti map[int64]float64) Niz {
	n := Niz{Sati: make([]int64, 0, len(vrijednosti))}
	for t := range vrijednosti {
		n.Sati = append(n.Sati, t)
	}
	sort.Slice(n.Sati, func(i, j int) bool { return n.Sati[i] < n.Sati[j] })
	n.Iznosi = make([]float64, len(n.Sati))
	for i, t := range n.Sati {
		n.Iznosi[i] = vrijednosti[t]
	}
	return n
}

// poSatu svodi očitanja na pune sate, isto za namještanje i za živu
// prognozu. Svaki puni sat uzima očitanje najbliže sebi, najviše pola sata
// prije ili poslije; od dva jednako udaljena ostaje ranije. Očitanje točno u
// pola sata jednako je blizu i satu prije i satu poslije, pa može poslužiti
// obama: letva koja u nekom satu ima samo očitanje u :30, a sljedeći sat
// svoje u :00, inače bi ostala s rupom, a namještanje preskače prozore s
// rupom.
//
// Prije je namještanje uzimalo zadnje očitanje u satu: očitanje u 10:45
// pregazilo bi ono u 10:00, a zalutalo očitanje u 20:01 ono u 20:00. Živa
// prognoza je uzimala najbliže, pa je model učio na nizu koji je išao i do
// sat ranije od onoga na kojem radi.
type poSatu[T any] struct {
	vrijednosti map[int64]T
	kad         map[int64]int64 // sekunda očitanja koje je satu ostalo
}

func noviPoSatu[T any]() poSatu[T] {
	return poSatu[T]{vrijednosti: map[int64]T{}, kad: map[int64]int64{}}
}

// SatiOcitanja svodi očitanja (sekunda od epohe → vrijednost) na pune sate
// istim pravilom kao NizIzArhive. Treba paketu za analizu: on očitanja u
// kvaru izbaci prije svođenja, pa sat dobije drugo očitanje ako ga ima.
func SatiOcitanja(ocitanja map[int64]float64) map[int64]float64 {
	p := noviPoSatu[float64]()
	for s, v := range ocitanja {
		p.dodaj(s, v)
	}
	return p.vrijednosti
}

// KadSata je za svaki puni sat sekunda očitanja koje mu SatiOcitanja daje.
// Paket za analizu po tome zna je li model sat uzeo iz očitanja u kvaru.
func KadSata(ocitanja map[int64]float64) map[int64]int64 {
	p := noviPoSatu[float64]()
	for s, v := range ocitanja {
		p.dodaj(s, v)
	}
	return p.kad
}

// SatiZaOcitanje su puni sati kojima SatiOcitanja smije dati očitanje iz
// sekunde s: najbliži, a očitanju točno u pola sata i sat prije.
func SatiZaOcitanje(s int64) []int64 {
	sat := satOcitanja(s)
	if s-sat*3600 == -1800 {
		return []int64{sat, sat - 1}
	}
	return []int64{sat}
}

// dodaj nudi očitanje iz sekunde s od epohe satu ili satima do kojih je
// najviše pola sata.
func (p poSatu[T]) dodaj(s int64, v T) {
	sat := satOcitanja(s)
	p.ponudi(sat, s, v)
	if s-sat*3600 == -1800 {
		p.ponudi(sat-1, s, v)
	}
}

func (p poSatu[T]) ponudi(sat, s int64, v T) {
	if prije, ima := p.kad[sat]; ima {
		d, dPrije := udaljenost(s, sat), udaljenost(prije, sat)
		if d > dPrije || d == dPrije && s >= prije {
			return
		}
	}
	p.vrijednosti[sat] = v
	p.kad[sat] = s
}

// satOcitanja je puni sat od epohe najbliži sekundi s; pola sata ide gore.
func satOcitanja(s int64) int64 {
	s += 1800
	sat := s / 3600
	if s%3600 < 0 { // dijeljenje u Gou reže prema nuli, a treba prema dolje
		sat--
	}
	return sat
}

func udaljenost(s, sat int64) int64 {
	if d := s - sat*3600; d >= 0 {
		return d
	}
	return sat*3600 - s
}

// U vraća vrijednost u zadanom satu, po potrebi premošćenu između dva
// očitanja. Premošćuje se pravocrtno jer se unutar nekoliko sati vodostaj i
// ponaša pravocrtno; preko NajveciRazmak se ne premošćuje.
func (n Niz) U(t int64) (float64, bool) {
	i := sort.Search(len(n.Sati), func(i int) bool { return n.Sati[i] >= t })
	if i < len(n.Sati) && n.Sati[i] == t {
		return n.Iznosi[i], true
	}
	if i == 0 || i == len(n.Sati) {
		return 0, false
	}
	prije, poslije := n.Sati[i-1], n.Sati[i]
	if poslije-prije > NajveciRazmak {
		return 0, false
	}
	udio := float64(t-prije) / float64(poslije-prije)
	return n.Iznosi[i-1] + udio*(n.Iznosi[i]-n.Iznosi[i-1]), true
}

// DoSata je niz bez očitanja kasnijih od sata t. U premošćuje rupu između
// očitanja prije i poslije traženog sata; kad je ono poslije iza sata
// izdavanja, prognoza bi pri provjeri unatrag vidjela budućnost, a uživo bi
// računala drukčije od provjere. Novi niz dijeli polja sa starim, ništa se ne
// kopira.
func (n Niz) DoSata(t int64) Niz {
	i := sort.Search(len(n.Sati), func(i int) bool { return n.Sati[i] > t })
	return Niz{Sati: n.Sati[:i:i], Iznosi: n.Iznosi[:i:i]}
}

// odrezaniDo reže svaki niz na sat sada (DoSata).
func odrezaniDo(nizovi map[Izvor]Niz, sada int64) map[Izvor]Niz {
	out := make(map[Izvor]Niz, len(nizovi))
	for iz, n := range nizovi {
		out[iz] = n.DoSata(sada)
	}
	return out
}

// Zadnji vraća sat zadnjeg očitanja.
func (n Niz) Zadnji() (int64, bool) {
	if len(n.Sati) == 0 {
		return 0, false
	}
	return n.Sati[len(n.Sati)-1], true
}

// ZadnjiDo vraća zadnje očitanje koje nije kasnije od zadanog sata. Račun smije
// posegnuti samo za onim što je u trenutku izdavanja već bilo poznato; uzeti
// zadnje očitanje cijelog niza značilo bi, pri puštanju unatrag, čitati iz
// budućnosti.
func (n Niz) ZadnjiDo(t int64) (float64, bool) {
	i := sort.Search(len(n.Sati), func(i int) bool { return n.Sati[i] > t }) - 1
	if i < 0 {
		return 0, false
	}
	return n.Iznosi[i], true
}

// ZadnjiSatDo vraća sat zadnjeg očitanja koje nije kasnije od zadanog sata.
func (n Niz) ZadnjiSatDo(t int64) (int64, bool) {
	i := sort.Search(len(n.Sati), func(i int) bool { return n.Sati[i] > t }) - 1
	if i < 0 {
		return 0, false
	}
	return n.Sati[i], true
}

// Vrijednost je jedan broj u nizu, izmjeren ili izračunat.
type Vrijednost struct {
	Iznos    float64
	Raspon   float64 // koliko se očekuje da promaši; nula za izmjereno
	Prognoza bool
}

// Racunalo drži sve što treba za jedan prolaz: namještene pojase, izmjerene
// nizove i sat do kojeg se mjerenju vjeruje.
type Racunalo struct {
	pojasi     map[string][]Pojas
	poVelicini map[Izvor][]Pojas
	mjereno    map[Izvor]Niz
	sada       int64
	zapamceno  map[kljuc]upamceno
	uTijeku    map[kljuc]bool
	ostaci     map[Izvor]ostatak
	uOstatku   map[Izvor]bool
	buducnost  map[Izvor]Niz // budućnost vrha lanca (dnevni model, model ispuštanja), satno
	dnevniCvor map[Izvor]Niz // dnevni model karike s ugađanjem u lancu (UgadjanjeCvorova), satno
}

// PostaviBuducnostVrha daje vrhu lanca budućnost za sate poslije izdavanja:
// naš dnevni model ili model ispuštanja elektrane. Vrh tada ne stoji na
// zadnjem mjerenju, nego se zadnjem mjerenju dodaje promjena koju ta
// budućnost predviđa od sata izdavanja — njezina razina ne mora se slagati s
// našim zadnjim satom, ali njezin hod od tog trenutka je ono što nam
// nedostaje.
func (r *Racunalo) PostaviBuducnostVrha(iz Izvor, prognoza Niz) {
	if r.buducnost == nil {
		r.buducnost = map[Izvor]Niz{}
	}
	r.buducnost[iz] = prognoza
}

// PostaviDnevniCvora daje karici s ugađanjem u lancu (UgadjanjeCvorova)
// njezin dnevni model kao satni niz. Za sate poslije izdavanja karika je
// tada dnevni model i satni lanac zajedno, D + w·(C − D), s težinom lanca te
// karike, a nizvodne letve računaju iz te vrijednosti.
func (r *Racunalo) PostaviDnevniCvora(iz Izvor, dnevni Niz) {
	if r.dnevniCvor == nil {
		r.dnevniCvor = map[Izvor]Niz{}
	}
	r.dnevniCvor[iz] = dnevni
}

// ugodiCvor miješa vrijednost karike s njezinim dnevnim modelom u satu t;
// karika bez dnevnog modela, ili sat za koji ga nema, ostaje satni lanac.
func (r *Racunalo) ugodiCvor(iz Izvor, t int64, v Vrijednost) Vrijednost {
	d, ima := r.dnevniCvor[iz]
	if !ima || t <= r.sada {
		return v
	}
	w, ok := TezinaCvora(iz.Letva, int(t-r.sada))
	if !ok {
		return v
	}
	dv, ok := d.U(t)
	if !ok {
		if dv, ok = d.ZadnjiDo(t); !ok {
			return v
		}
	}
	v.Iznos = dv + w*(v.Iznos-dv)
	return v
}

// ostatak je razlika između mjerenja i modela u zadnjem izmjerenom satu letve.
type ostatak struct {
	iznos  float64
	stalni float64 // stalni dio pogreške (medijan u prozoru); ostaje cijelim dosegom
	sat    int64   // sat mjerenja od kojeg se ispravak nosi naprijed
	ima    bool
	// poStanju: ispravak nosi poluvijek i udio stalnog dijela iz
	// IspravakPoStanju umjesto PoluvijekIspravka i cijelog stalnog dijela.
	poStanju  bool
	poluvijek float64
	udio      float64
}

// ispravakU je ispravak modela u satu t: stalni dio cijeli, prolazni blijedi.
// S ispravkom po stanju vode ostaje samo udio stalnog dijela, a ostatak
// razlike blijedi s poluvijekom tog stanja; u satu mjerenja ispravak je i
// dalje cijela razlika.
func (o ostatak) ispravakU(t int64) float64 {
	poluvijek, stalni := PoluvijekIspravka, o.stalni
	if o.poStanju {
		poluvijek, stalni = o.poluvijek, o.udio*o.stalni
	}
	return stalni + (o.iznos-stalni)*math.Exp2(-float64(t-o.sat)/poluvijek)
}

// IspravakPoStanju, kad nije nil, daje za kariku (letvu i inačicu koja je u
// izdanju računa) poluvijek prolaznog dijela
// ispravka (sati) i udio stalnog dijela koji ostaje (0–1), prema stanju vode
// u satu izdavanja; mjereno je niz karike do tog sata. ok=false ostavlja
// današnji ispravak. Živa prognoza ga ne postavlja: zasad služi samo
// mjerenju ispravka po stanju vode (plan u goCOP-private, 3. 12. 2026.).
var IspravakPoStanju func(k Karika, mjereno Niz, sat int64) (poluvijek, udio float64, ok bool)

// upamceno pamti i neuspjeh: sat za koji ulaza nema neće ih dobiti ni kad se
// za njim posegne drugi put, a lanac za njim poseže iz svakog nizvodnog sata.
type upamceno struct {
	v  Vrijednost
	ok bool
}

type kljuc struct {
	Izvor
	sat int64
}

// NovoRacunalo slaže račun. Pojasi dolaze iz baze prognoza, nizovi iz
// očitanja, a sada je zadnji sat kojem se vjeruje kao izmjerenom. Očitanja
// kasnija od sada račun ne vidi, ni kad bi premostila rupu u satu izdavanja:
// uživo i u provjeri unatrag vrijedi isto pravilo.
func NovoRacunalo(pojasi map[string][]Pojas, mjereno map[Izvor]Niz, sada int64) *Racunalo {
	mjereno = odrezaniDo(mjereno, sada)
	po := map[Izvor][]Pojas{}
	for letva, ps := range pojasi {
		for _, x := range ps {
			if len(x.Ulazi) > 0 {
				iz := Izvor{Letva: letva, Velicina: x.Velicina}
				po[iz] = append(po[iz], x)
			}
		}
	}
	return &Racunalo{
		pojasi: pojasi, poVelicini: po, mjereno: mjereno, sada: sada,
		zapamceno: map[kljuc]upamceno{},
		uTijeku:   map[kljuc]bool{},
		ostaci:    map[Izvor]ostatak{},
		uOstatku:  map[Izvor]bool{},
	}
}

// Sada je sat do kojeg se mjerenju vjeruje.
func (r *Racunalo) Sada() int64 { return r.sada }

// U vraća vrijednost letve u zadanom satu — izmjerenu ako je ima, inače
// izračunatu iz uzvodnih letvi.
func (r *Racunalo) U(iz Izvor, t int64) (Vrijednost, bool) {
	k := kljuc{iz, t}
	if u, ima := r.zapamceno[k]; ima {
		return u.v, u.ok
	}
	if t < r.sada-Najranije {
		return Vrijednost{}, false
	}
	if r.uTijeku[k] {
		return Vrijednost{}, false // lanac se vrti u krug
	}
	if t <= r.sada {
		if v, ima := r.mjereno[iz].U(t); ima {
			return r.zapamti(k, Vrijednost{Iznos: v}, true)
		}
	}
	// Letva bez vlastitog računa je vrh lanca: uzvodno od nje nemamo ništa.
	// Za sate koji dolaze drži se zadnja izmjerena vrijednost. To nije
	// prognoza nego pretpostavka da se gore ništa neće promijeniti, i ona s
	// vremenom postaje sve slabija — ali granica dokle vrijedi ne postavlja se
	// ovdje, nego je mjeri provjera: ondje gdje prognoza prestane pobjeđivati
	// postojanost, prestaje i smisao izdavanja.
	//
	// Isto vrijedi i za sate prije izdavanja kad vrh kasni, ali najviše
	// ZaostatakVrha: elektrane na mletva.voda.hr javljaju sat-dva iza
	// ostalih letvi, a bez toga bi ih se čekalo s cijelom prognozom.
	if len(r.poVelicini[iz]) == 0 {
		if z, ima := r.mjereno[iz].ZadnjiSatDo(r.sada); ima && t > z &&
			(t > r.sada || r.sada-z <= ZaostatakVrha) {
			v, _ := r.mjereno[iz].ZadnjiDo(r.sada)
			if f, ima := r.buducnost[iz]; ima && t > r.sada {
				ft, ok1 := f.U(t)
				if !ok1 {
					ft, ok1 = f.ZadnjiDo(t)
				}
				f0, ok2 := f.U(r.sada)
				if ok1 && ok2 {
					v += ft - f0
				}
			}
			// Karika s ugađanjem koja je u ovom izdanju vrh (ulazi joj nisu
			// svježi) drži zadnje mjerenje samo kao satni dio ugađanja.
			return r.zapamti(k, r.ugodiCvor(iz, t, Vrijednost{Iznos: v, Prognoza: true}), true)
		}
	}
	r.uTijeku[k] = true
	defer delete(r.uTijeku, k)

	v, ok := r.izracunaj(iz, t)
	if !ok {
		return r.zapamti(k, Vrijednost{}, false)
	}
	// Ispravak se nosi samo naprijed od zadnjeg mjerenja: za sat koji je
	// izmjeren mjerenje je već reklo svoje. Letva koja kasni sat-dva za satom
	// izdavanja ispravlja se od svog zadnjeg sata — inače bi baš ondje ostao
	// goli model, a Baja je tako krenula od 59 cm dok je stajala na 15.
	if PoluvijekIspravka > 0 {
		if o := r.ostatakZa(iz); o.ima && t > o.sat {
			v.Iznos += o.ispravakU(t)
		}
	}
	return r.zapamti(k, r.ugodiCvor(iz, t, v), true)
}

// ZaostatakIspravka je koliko sati zadnje mjerenje karike smije biti staro, a
// da se prognoza njime ispravi. Karika koja kasni za satom izdavanja bez
// ispravka ostaje goli model, a on na niskoj vodi zna promašiti desetke
// centimetara: 30. 9. 2026. vizugy.hu je kasnio četiri sata, Komárom je
// preuzelo Komárno pa prognoza nije stala, a Baja je bez ispravka krenula s
// 36 cm dok je stajala na −7 — lažni val od 45 cm otišao je Mohácsom do Iloka.
// Isti dan vizugy.hu je stajao i dulje od 12 sati. Starije mjerenje ne smeta:
// prolazni dio ispravka blijedi od sata mjerenja (PoluvijekIspravka), pa
// mjerenje staro 12 sati nosi još 84 % svoje razlike, a stalni dio ostaje —
// uvijek bolje od golog modela. Preko dva dana letva je ionako izvan igre.
const ZaostatakIspravka = 48

// ostatakZa mjeri koliko je model promašio u samom trenutku izdavanja.
func (r *Racunalo) ostatakZa(iz Izvor) ostatak {
	if o, ima := r.ostaci[iz]; ima {
		return o
	}
	if r.uOstatku[iz] {
		return ostatak{}
	}
	r.uOstatku[iz] = true
	defer delete(r.uOstatku, iz)

	o := ostatak{}
	sat := r.sada
	mj, ima := r.mjereno[iz].U(sat)
	if !ima {
		// Letva nema mjerenje u satu izdavanja; uzima se njezin zadnji sat,
		// ako nije stariji od ZaostatakIspravka.
		if z, imaZ := r.mjereno[iz].ZadnjiSatDo(r.sada); imaZ && r.sada-z <= ZaostatakIspravka {
			sat = z
			mj, ima = r.mjereno[iz].U(z)
		}
	}
	if ima {
		k := kljuc{iz, sat}
		bilo := r.uTijeku[k]
		r.uTijeku[k] = true
		if v, ok := r.izracunaj(iz, sat); ok {
			o = ostatak{iznos: mj - v.Iznos, sat: sat, ima: true}
		}
		if !bilo {
			delete(r.uTijeku, k)
		}
		if o.ima && r.slijediStalno(iz) {
			o.stalni = r.stalniDio(iz, sat)
		}
		o = r.poStanju(iz, o)
	}
	r.ostaci[iz] = o
	return o
}

// inacica je inačica računa kojom se karika računa u ovom izdanju; 0 kad
// karika nema račun.
func (r *Racunalo) inacica(iz Izvor) int {
	if ps := r.poVelicini[iz]; len(ps) > 0 {
		return ps[0].Inacica
	}
	return 0
}

// poStanju ostatku dodaje poluvijek i udio stalnog dijela iz
// IspravakPoStanju, kad je postavljen i za ovu kariku nešto kaže.
func (r *Racunalo) poStanju(iz Izvor, o ostatak) ostatak {
	if !o.ima || IspravakPoStanju == nil {
		return o
	}
	k := Karika{Izvor: iz, Inacica: r.inacica(iz)}
	if p, u, ok := IspravakPoStanju(k, r.mjereno[iz], r.sada); ok && p > 0 {
		o.poStanju, o.poluvijek, o.udio = true, p, math.Min(math.Max(u, 0), 1)
	}
	return o
}

// slijediStalno javlja slijedi li letva model pri svakoj vodi. Letva vezana samo pri
// višoj vodi (inundacija) i letva s isključenom razinom ne slijede ga, pa ni njihova
// pogreška nije stalna.
func (r *Racunalo) slijediStalno(iz Izvor) bool {
	return !SamoPovezane[iz.Letva] && !imaNepovezanih(r.poVelicini[iz])
}

// stalniDio je medijan pogreške modela (mjereno − model) u prozoru prije
// sata izdavanja; nula kad ga se ne da izmjeriti.
func (r *Racunalo) stalniDio(iz Izvor, sat int64) float64 {
	if StalniIspravakSati <= 0 {
		return 0
	}
	var p []float64
	uzoraka := 0
	var najmanje float64
	for tau := sat - int64(StalniIspravakSati); tau < sat; tau += korakStalnogIspravka {
		uzoraka++
		mj, ima := r.mjereno[iz].U(tau)
		if !ima {
			continue
		}
		k := kljuc{iz, tau}
		bilo := r.uTijeku[k]
		r.uTijeku[k] = true
		v, ok := r.izracunaj(iz, tau)
		if !bilo {
			delete(r.uTijeku, k)
		}
		if ok {
			p = append(p, mj-v.Iznos)
		}
	}
	if len(p) == 0 || 2*len(p) < uzoraka {
		return 0
	}
	// Ne kad dolazi val: kad je letva sada osjetno iznad najniže vrijednosti
	// u prozoru, pogreška od prije vala u valu više ne vrijedi. Na 619
	// poplavnih valova stalni dio bez ovoga je Dunavu kroz val dodao 1–2 cm
	// pogreške. Opadanje i mirna voda prolaze: Baja je 24.–27. 9. 2026. pala
	// 55 cm, a model je cijelo vrijeme stajao 42–46 cm iznad nje.
	// Porast se mjeri na 24-satnim srednjacima: dnevni rad elektrana diže i
	// spušta Dravu svaki dan, a to nije val.
	dnevni := func(t int64) (float64, bool) { return srednjakDo(r.mjereno[iz], t-24, t) }
	sad, ima := dnevni(sat)
	if !ima {
		return 0
	}
	najmanje = sad
	for tau := sat - int64(StalniIspravakSati) + 24; tau < sat; tau += korakStalnogIspravka {
		if v, ok := dnevni(tau); ok {
			najmanje = math.Min(najmanje, v)
		}
	}
	granica := StalniMirnaVodaCm
	if iz.Velicina == "protok" {
		granica = StalniMirnaVodaUdio * math.Max(najmanje, 1)
	}
	if sad-najmanje > granica {
		return 0
	}
	sort.Float64s(p)
	med := p[len(p)/2]
	if len(p)%2 == 0 {
		med = (p[len(p)/2-1] + p[len(p)/2]) / 2
	}
	// Stalna je samo pogreška koja se u prozoru ne mijenja: svaka istog
	// predznaka, a raspon manji od nje same. Pogreška koja skače (val koji
	// model hvata kasnije ili ranije) nije stalna i blijedi kao prolazna.
	if StalniSamoSkladan && (p[0] < 0) != (p[len(p)-1] < 0) || StalniSamoSkladan && p[len(p)-1]-p[0] > math.Abs(med) {
		return 0
	}
	return med
}

// Stalni dio ne vrijedi kad je letva sada više od StalniMirnaVodaCm
// (vodostaj) ili StalniMirnaVodaUdio (protok) iznad najniže vrijednosti u
// prozoru — tada dolazi val.
var (
	StalniMirnaVodaCm   = 20.0
	StalniMirnaVodaUdio = 0.15
)

// StalniSamoSkladan traži da pogreška u prozoru bude istog predznaka i
// raspona manjeg od nje same, da bi se nosila kao stalna.
var StalniSamoSkladan = true

func (r *Racunalo) zapamti(k kljuc, v Vrijednost, ok bool) (Vrijednost, bool) {
	r.zapamceno[k] = upamceno{v, ok}
	return v, ok
}

// izracunaj vrti sam model, bez ispravka i bez posezanja za mjerenjem cilja.
func (r *Racunalo) izracunaj(iz Izvor, t int64) (Vrijednost, bool) {
	svi := r.poVelicini[iz]
	if len(svi) == 0 {
		return Vrijednost{}, false
	}
	prvi := svi[0].Ulazi[0]
	glavni := Izvor{Letva: prvi.Letva, Velicina: prvi.Velicina}

	// Kašnjenje ovisi o vodnosti, a vodnost se čita tek kad se zna kašnjenje.
	// Krene se od kašnjenja prvog pojasa pa se popravi; dva kruga su dosta jer
	// je kašnjenje po vodnosti blago.
	pomak := float64(prvi.PomakH)
	var glavna Vrijednost
	for krug := 0; krug < 3; krug++ {
		v, ok := r.uPomaku(glavni, t, pomak, prvi.Sirina)
		if !ok {
			return Vrijednost{}, false
		}
		glavna = v
		novi := Kasnjenje(svi, v.Iznos)
		if math.Abs(novi-pomak) < 0.01 {
			break
		}
		pomak = novi
	}

	p, ima := ZaVrijednost(svi, glavna.Iznos)
	if !ima || p.Nepovezan {
		// U nepovezanom pojasu letva ne slijedi ulaz: prognoze nema, a ne
		// nagađanja iz susjednog pojasa.
		return Vrijednost{}, false
	}
	iznosi := make([]float64, len(p.Ulazi))
	raspon := p.Rasap * p.Rasap
	iznosi[0] = glavna.Iznos
	raspon += (p.Ulazi[0].Nagib * glavna.Raspon) * (p.Ulazi[0].Nagib * glavna.Raspon)
	// Sporedni ulazi imaju jedno kašnjenje za sve pojase, pa se čitaju ravno.
	for i := 1; i < len(p.Ulazi); i++ {
		u := p.Ulazi[i]
		v, ok := r.uPomaku(Izvor{Letva: u.Letva, Velicina: u.Velicina},
			t, float64(u.PomakH), u.Sirina)
		if !ok {
			return Vrijednost{}, false
		}
		iznosi[i] = v.Iznos
		raspon += (u.Nagib * v.Raspon) * (u.Nagib * v.Raspon)
	}
	iznos, err := p.Racunaj(iznosi)
	if err != nil {
		return Vrijednost{}, false
	}
	return Vrijednost{Iznos: iznos, Raspon: math.Sqrt(raspon), Prognoza: true}, true
}

// Kasnjenje je koliko val putuje pri zadanoj vodnosti glavnog ulaza. Između
// pojasa se prelijeva pravocrtno, jer se kašnjenje s vodnošću mijenja polako, a
// po pojasu bi skakalo: na Terezinu Polju ide s 10 na 16 sati, i taj skok na
// hidroelektranskom valu pomakne očitanje za pola vala — prognoza mu je iz sata
// u sat poskakivala i po 50 m³/s, a Belišću i po pola metra.
func Kasnjenje(pojasi []Pojas, vrijednost float64) float64 {
	if len(pojasi) == 0 {
		return 0
	}
	pomak := func(p Pojas) float64 { return float64(p.Ulazi[0].PomakH) }
	sredina := func(p Pojas) float64 { return (p.Od + p.Do) / 2 }
	if vrijednost <= sredina(pojasi[0]) {
		return pomak(pojasi[0])
	}
	for i := 1; i < len(pojasi); i++ {
		a, b := pojasi[i-1], pojasi[i]
		if sirina := sredina(b) - sredina(a); vrijednost <= sredina(b) && sirina > 0 {
			u := (vrijednost - sredina(a)) / sirina
			return pomak(a) + u*(pomak(b)-pomak(a))
		}
	}
	return pomak(pojasi[len(pojasi)-1])
}

// uPomaku čita ulaz s kašnjenjem koje ne mora biti cijeli broj sati, kao
// prosjek prozora koji mu prethodi. Kašnjenje se zaokruživanjem opet lomi, pa
// se prelijeva između dva susjedna sata; prozor guši kratke valove koje rijeka
// na putu izgubi.
func (r *Racunalo) uPomaku(iz Izvor, t int64, pomak float64, sirina int) (Vrijednost, bool) {
	dolje := int64(math.Floor(pomak))
	gore := int64(math.Ceil(pomak))
	blize, ok := r.prosjek(iz, t, dolje, sirina)
	if !ok {
		return Vrijednost{}, false
	}
	if gore == dolje {
		return blize, true
	}
	dalje, ok := r.prosjek(iz, t, gore, sirina)
	if !ok {
		return Vrijednost{}, false
	}
	u := pomak - float64(dolje)
	return Vrijednost{
		Iznos:    blize.Iznos + u*(dalje.Iznos-blize.Iznos),
		Raspon:   blize.Raspon + u*(dalje.Raspon-blize.Raspon),
		Prognoza: blize.Prognoza || dalje.Prognoza,
	}, true
}

// prosjek je srednja vrijednost prozora koji završava u satu t-pomak. Promašaji
// susjednih sati nisu neovisni — isti val ih nosi — pa se raspon ne smanjuje
// prosjekom, nego ostaje najveći od njih.
func (r *Racunalo) prosjek(iz Izvor, t, pomak int64, sirina int) (Vrijednost, bool) {
	if sirina < 1 {
		sirina = 1
	}
	var zbroj, najRaspon float64
	prognoza := false
	for k := int64(0); k < int64(sirina); k++ {
		v, ok := r.U(iz, t-pomak-k)
		if !ok {
			return Vrijednost{}, false
		}
		zbroj += v.Iznos
		if v.Raspon > najRaspon {
			najRaspon = v.Raspon
		}
		prognoza = prognoza || v.Prognoza
	}
	return Vrijednost{Iznos: zbroj / float64(sirina), Raspon: najRaspon, Prognoza: prognoza}, true
}

// Izdana je jedna prognozirana vrijednost, onakva kakva ide u zapis.
type Izdana struct {
	Letva       string
	Velicina    string
	Izdano      int64
	Ciljni      int64
	Vrijednost  float64
	Dolje, Gore float64 // granice raspona
	Racunata    bool    // dobivena iz krivulje, ne iz modela
	Izvan       bool    // krivulja je pritom produljena preko svojeg ruba
	Model       string
}

// Raspon je pola širine, za ispis ondje gdje je granica simetrična.
func (i Izdana) Raspon() float64 { return (i.Gore - i.Dolje) / 2 }

// Prognoziraj računa niz po satu unaprijed, počevši od sata izdavanja.
// Zaustavi se na prvom satu za koji ulaza više nema.
func (r *Racunalo) Prognoziraj(letva string, najdalje int, model string) ([]Izdana, error) {
	pojasi := r.pojasi[letva]
	if len(pojasi) == 0 {
		return nil, fmt.Errorf("%s: nema namještenih pojasa", letva)
	}
	iz := Izvor{letva, pojasi[0].Velicina}
	// Niz počinje u samom satu izdavanja, gdje je vrijednost izmjerena. Tako
	// prognoza nosi i svoje sidro: prikaz ne mora nikamo drugamo po ono od
	// čega je krenula, a pogrešnik na tom satu mjeri nulu, kako i treba.
	var out []Izdana
	for sat := int64(0); sat <= int64(najdalje); sat++ {
		t := r.sada + sat
		v, ok := r.U(iz, t)
		if !ok {
			break
		}
		out = append(out, Izdana{
			Letva: letva, Velicina: iz.Velicina, Izdano: r.sada, Ciljni: t,
			Vrijednost: v.Iznos, Dolje: v.Iznos - v.Raspon, Gore: v.Iznos + v.Raspon,
			Model: model,
		})
	}
	if len(out) == 0 && imaNepovezanih(pojasi) {
		// Letva koja pri maloj vodi ne slijedi ulaz, a očitava se rijetko
		// (ručno, jednom dnevno): u satu izdavanja nema mjerenja, pa ni sidra,
		// i s pregleda bi nestala baš kad treba reći zašto se ne računa.
		// Zadnje očitanje do ZaostatakSidra unatrag stoji kao sidro.
		if z, ima := r.mjereno[iz].ZadnjiSatDo(r.sada); ima && r.sada-z <= ZaostatakSidra {
			v, _ := r.mjereno[iz].U(z)
			out = append(out, Izdana{Letva: letva, Velicina: iz.Velicina, Izdano: r.sada,
				Ciljni: r.sada, Vrijednost: v, Dolje: v, Gore: v, Model: model})
		}
	}
	return out, nil
}

// ZaostatakSidra je koliko sati smije biti staro zadnje očitanje letve koja
// nije povezana sa živom vodom da još stoji kao sidro na pregledu.
const ZaostatakSidra = 7 * 24

func imaNepovezanih(pojasi []Pojas) bool {
	for _, p := range pojasi {
		if p.Nepovezan {
			return true
		}
	}
	return false
}
