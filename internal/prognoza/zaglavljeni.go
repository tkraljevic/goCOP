package prognoza

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
)

// Kvar mjerila u očitanjima za prognozu (Odluke (25. 10. 2026.)): uređaj
// zaglavljen na jednoj vrijednosti ili mjerilo koje je odskočilo i ondje se
// drži (paket plato). Kad kvar potvrđuje susjedna letva, prognoza te sate ne
// uzima i radi kao da mjerenja nema: rupu premoste zamjena s druge obale,
// rekonstrukcija iz susjeda ili rezerva, kao i svaku drugu. Bez potvrde
// susjeda vrijednosti ostaju u računu. U oba slučaja uz izdanje stoji
// napomena. Očitanja se ne brišu. Iznimka je vrijednost na dnu mjerila
// (plato.Kvar.BezPrognoze): ostaje u računu, uz napomenu. Vrh lanca kojem
// kvar traje do kraja niza drži zadnju vrijednost prije kvara
// (drziVrhoveUKvaru), kao što vrh drži zadnje mjerenje za sate poslije
// izdanja.
//
// Kvar koji je operater ručno označio (plato.Oznaka, Odluke (18. 12.
// 2026.)) prognoza ne uzima nikad, ni bez potvrde susjeda ni na dnu
// mjerila, a napomena kaže da ga je označio operater.
//
// Isto vrijedi za vrijednosti uređaja koje čekaju ručno očitanje (Odluke
// (19. 12. 2026.), cekanjeRucnog): poslije dokazanog ispada, uz novu
// razliku koja čeka drugo ručno i uz razliku veću od 150 cm prognoza do
// ručnog očitanja radi kao da mjerenja nema, a napomena kaže zašto.
//
// Filtar ide iza filtra lažnog skoka (bezSkokova) i gleda samo automatska
// očitanja: ručno upisano uvijek ulazi. Kad je sat pripao uređaju jer je
// bliže punom satu, a uređaj se izbaci, u račun ide ručno iz istog sata
// (izbaciUredjaj).

// PrepoznavacKvarova prepoznaje kvar mjerila u automatskim očitanjima
// letve (plato.Procjenitelj).
//
// Uz grešku smije vratiti kvarove po ručnim oznakama, a kad se ni oznake ne
// daju pročitati, greška mora biti plato.ErrOznake.
type PrepoznavacKvarova interface {
	Kvarovi(ctx context.Context, letva string, tocke []plato.Tocka) ([]plato.Kvar, error)
}

// KvarMjerila je kvar mjerila jedne letve u očitanjima izdanja.
type KvarMjerila struct {
	Letva string
	plato.Kvar
	// Drzi: letva je vrh lanca, pa prognoza kroz sate kvara drži zadnju
	// vrijednost prije njega (drziVrhoveUKvaru).
	Drzi bool
	// Rucni su sati kvara (od epohe) u kojima je u računu ručno očitan
	// vodostaj, a RucniProtok oni samo s ručno izmjerenim protokom, redom.
	// DrziRucno: vrh lanca od zadnjeg takvog sata drži ručno, a ne
	// vrijednost prije kvara.
	Rucni, RucniProtok []int64
	DrziRucno          bool
}

// Izbacen javlja je li prognoza sate kvara izbacila (potvrdila ga je
// susjedna letva, a nije dno mjerila: plato.Kvar.BezPrognoze).
func (k KvarMjerila) Izbacen() bool { return k.BezPrognoze() }

// kvaroviKruga skuplja kvarove jednog izdanja: ista letva čita se više puta,
// a u napomeni stoji jednom.
type kvaroviKruga struct {
	mu sync.Mutex
	po map[kvarLetve]KvarMjerila
}

type kvarLetve struct {
	letva string
	od    int64
}

type kljucKvarova struct{}

// sBiljeznikomKvarova daje kontekst izdanja koji pamti kvarove mjerila i
// letve kojima se kvar nije dao provjeriti.
func sBiljeznikomKvarova(ctx context.Context) context.Context {
	return context.WithValue(sBiljeznikomNeprovjerenih(ctx), kljucKvarova{}, &kvaroviKruga{po: map[kvarLetve]KvarMjerila{}})
}

// zabiljeziKvar pamti kvar, kad kontekst ima bilježnik. Kvar koji vrh već
// drži (Drzi) to ostaje i kad se letva pročita opet.
func zabiljeziKvar(ctx context.Context, k KvarMjerila) {
	b, ima := ctx.Value(kljucKvarova{}).(*kvaroviKruga)
	if !ima {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	kljuc := kvarLetve{k.Letva, k.Od.Unix()}
	k.Drzi = k.Drzi || b.po[kljuc].Drzi
	k.DrziRucno = k.DrziRucno || b.po[kljuc].DrziRucno
	b.po[kljuc] = k
}

// kvaroviIzdanja su kvarovi izdanja, po letvi i početku.
func kvaroviIzdanja(ctx context.Context) []KvarMjerila {
	b, ima := ctx.Value(kljucKvarova{}).(*kvaroviKruga)
	if !ima {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := slices.Collect(maps.Values(b.po))
	slices.SortFunc(out, func(a, b KvarMjerila) int { return cmp.Or(cmp.Compare(a.Letva, b.Letva), a.Od.Compare(b.Od)) })
	return out
}

// bezZaglavljenih je kvaroviIIzbaci za lanac: kad se kvar ili čekanje ne da
// provjeriti (baza), izbačeno je ono što se dalo pročitati, a greška stoji
// uz izdanje. Kad se ne daju pročitati ručne oznake, izbačene su sve
// vrijednosti uređaja (neprovjerenKvar).
func (o *Osvjezivac) bezZaglavljenih(ctx context.Context, letva string, sati map[int64]sirovoOcitanje) []plato.Kvar {
	kvarovi, err := o.kvaroviIIzbaci(ctx, letva, sati)
	if err != nil {
		log.Printf("prognoza: kvar mjerila %s se ne da provjeriti: %v", letva, err)
		neprovjerenKvar(ctx, letva, sati, err)
	}
	return kvarovi
}

// kvaroviIIzbaci izbaci iz sati letve sate kvara mjerila koje potvrđuje
// susjedna letva i sate koji čekaju ručno očitanje, a svaki kvar zabilježi
// za napomenu i vrati, i onaj koji ostaje u računu. Kad se kvar ili
// čekanje ne da provjeriti, izbaci ono što se dalo pročitati i vrati grešku.
func (o *Osvjezivac) kvaroviIIzbaci(ctx context.Context, letva string, sati map[int64]sirovoOcitanje) ([]plato.Kvar, error) {
	redom, tocke := automatskiSati(sati)
	kvarovi, err := o.kvaroviICekanje(ctx, letva, tocke)
	sada := time.Now()
	for i := range kvarovi {
		kvarovi[i] = doZadnjegSata(kvarovi[i], sati, sada)
		k := kvarovi[i]
		if k.BezPrognoze() {
			izbaciSate(sati, redom, k)
			oznaciNeslaganje(sati, k)
		}
		rucni, rucniProtok := rucniUKvaru(sati, k)
		zabiljeziKvar(ctx, KvarMjerila{Letva: letva, Kvar: k, Rucni: rucni, RucniProtok: rucniProtok})
	}
	return kvarovi, err
}

// kvaroviICekanje su kvarovi mjerila koje prepoznavač nađe u točkama
// letve i, kad vrijednosti uređaja čekaju ručno očitanje, kvar čekanja.
// Greška jednog dijela ne baca drugi: vraća se što se dalo pročitati,
// uz grešku.
func (o *Osvjezivac) kvaroviICekanje(ctx context.Context, letva string, tocke []plato.Tocka) ([]plato.Kvar, error) {
	kvarovi, errKvarova := o.prepoznati(ctx, letva, tocke)
	k, ceka, errCekanja := o.cekanjeRucnog(ctx, letva)
	if ceka {
		kvarovi = append(kvarovi, k)
	}
	return kvarovi, errors.Join(errKvarova, errCekanja)
}

// prepoznati su kvarovi mjerila koje prepoznavač nađe u točkama letve;
// bez prepoznavača nijedan. Kad prepoznavač javi grešku, samo ručne oznake:
// dio izračuna koji je pao nije kvar, a oznaka je operaterova.
func (o *Osvjezivac) prepoznati(ctx context.Context, letva string, tocke []plato.Tocka) ([]plato.Kvar, error) {
	if o.Kvarovi == nil {
		return nil, nil
	}
	kvarovi, err := o.Kvarovi.Kvarovi(ctx, letva, tocke)
	if err == nil {
		return kvarovi, nil
	}
	return slices.DeleteFunc(slices.Clone(kvarovi), func(k plato.Kvar) bool { return k.Oznaka == nil }), greskaKvarova(err)
}

// greskaKvarova je greška prepoznavača; kad se ručne oznake kvara nisu dale
// pročitati, i errOznake, po kojoj letva ostaje bez vrijednosti uređaja.
func greskaKvarova(err error) error {
	if errors.Is(err, plato.ErrOznake) {
		return fmt.Errorf("%w: %w", errOznake, err)
	}
	return err
}

// cekanjeRucnog je kvar od sata od kojega vrijednosti uređaja čekaju
// ručno očitanje. Traje do zadnjeg sata (doZadnjegSata), jer ručnog još
// nema. Kad se stanje ne da pročitati, vraća grešku, kao i kad se kvar ne
// da provjeriti.
func (o *Osvjezivac) cekanjeRucnog(ctx context.Context, letva string) (plato.Kvar, bool, error) {
	if o.CekanjeRucnog == nil {
		return plato.Kvar{}, false, nil
	}
	c, err := o.CekanjeRucnog(ctx, letva)
	if err != nil {
		return plato.Kvar{}, false, fmt.Errorf("%w: %w", errCekanje, err)
	}
	if !c.Ceka() {
		return plato.Kvar{}, false, nil
	}
	od := time.Unix(satOcitanja(c.Od.Unix())*3600, 0).UTC()
	k := plato.Kvar{Od: od, Do: od, Traje: true, CekaRucno: c.Stanje}
	if c.CekaRazliku() {
		k.RucnaOd = c.PrvoRucno()
	}
	return k, true, nil
}

// doZadnjegSata produlji otvorenu ručnu oznaku i čekanje ručnog do
// zadnjeg automatskog sata letve bilo koje vrste, i sata samo s protokom, a
// najdalje do sada: prepoznavanje je vodi samo do zadnje točke vodostaja,
// a elektrana zna javljati protok i kad vodostaja nema. Tako izbaciSate i
// vrh lanca (drziVrhoveUKvaru) pokriju i te sate.
func doZadnjegSata(k plato.Kvar, sati map[int64]sirovoOcitanje, sada time.Time) plato.Kvar {
	if !k.CijeliUredjaj() || !k.Traje {
		return k
	}
	for sat, s := range sati {
		if t := time.Unix(sat*3600, 0).UTC(); !s.rucno && t.After(k.Do) && !t.After(sada) {
			k.Do = t
		}
	}
	return k
}

// drziVrhoveUKvaru: vrh lanca kojem prognoza ne uzima sate kvara mjerila
// koji traje do kraja niza kroz te sate drži zadnju vrijednost prije kvara.
// Bez toga bi sat izdanja (ZadnjiZajednicki) pao na početak kvara i ondje
// stajao dok kvar traje: vrh prepoznat kao zaglavljen tek nakon naučenog
// trajanja vratio bi izdanje desetke sati unatrag. Vrh koji je izbor
// inačica (OdaberiInacice) već zaobišao rezervom ili nizvodnom letvom ovdje
// nije vrh. Sati koje je popunila druga obala ili rekonstrukcija ostaju.
func (o *Osvjezivac) drziVrhoveUKvaru(ctx context.Context, nizovi map[Izvor]Niz, vrhovi map[Izvor]bool) {
	for _, k := range kvaroviIzdanja(ctx) {
		if !k.Izbacen() || !k.Traje {
			continue
		}
		for iz := range vrhovi {
			if iz.Letva != k.Letva {
				continue
			}
			nizovi[iz] = o.drziKrozKvar(ctx, iz, nizovi[iz], &k)
			if k.Drzi {
				zabiljeziKvar(ctx, k)
			}
		}
	}
}

// drziKrozKvar je niz vrha lanca koji kroz sate kvara bez vrijednosti drži
// zadnje ručno očitanje iz kvara, a do prvog ručnog vrijednost prije kvara.
// U k upiše što drži.
func (o *Osvjezivac) drziKrozKvar(ctx context.Context, iz Izvor, n Niz, k *KvarMjerila) Niz {
	for _, sat := range slices.Backward(k.rucniZa(iz.Velicina)) {
		if i, ima := slices.BinarySearch(n.Sati, sat); ima {
			odRucnog := k.Kvar
			odRucnog.Od = time.Unix(sat*3600, 0).UTC()
			n = drzi(n, odRucnog, n.Iznosi[i])
			k.Drzi, k.DrziRucno = true, true
		}
	}
	if v, ima := o.prijeKvara(ctx, iz, n, k.Kvar); ima {
		n = drzi(n, k.Kvar, v)
		k.Drzi = true
	}
	return n
}

// prijeKvara je zadnja vrijednost niza prije kvara; kad je kvar počeo prije
// niza, razina prije kvara (u protoku iz krivulje).
func (o *Osvjezivac) prijeKvara(ctx context.Context, iz Izvor, n Niz, k plato.Kvar) (float64, bool) {
	if v, ima := n.ZadnjiDo(k.Od.Unix()/3600 - 1); ima {
		return v, true
	}
	if !k.ImaPrije {
		return 0, false
	}
	var krivulje []models.HQKrivulja
	if iz.Velicina == "protok" {
		var err error
		if krivulje, err = o.ucitajKrivulje(ctx, iz.Letva); err != nil {
			return 0, false
		}
	}
	return uVelicini(iz.Velicina, sql.NullInt64{Int64: int64(math.Round(k.Prije)), Valid: true}, sql.NullFloat64{}, krivulje, k.Od)
}

// drzi je niz s vrijednošću v u satima kvara koji nemaju vrijednost.
func drzi(n Niz, k plato.Kvar, v float64) Niz {
	vr := make(map[int64]float64, len(n.Sati))
	for i, s := range n.Sati {
		vr[s] = n.Iznosi[i]
	}
	for sat := k.Od.Unix() / 3600; sat <= k.Do.Unix()/3600; sat++ {
		if _, ima := vr[sat]; !ima {
			vr[sat] = v
		}
	}
	return NoviNiz(vr)
}

// automatskiSati su sati s automatskim vodostajem u rasponu, redom, i
// njihove točke.
func automatskiSati(sati map[int64]sirovoOcitanje) ([]int64, []plato.Tocka) {
	var redom []int64
	for sat, s := range sati {
		if s.cm.Valid && !s.rucno && models.VodostajURasponu(float64(s.cm.Int64), false) {
			redom = append(redom, sat)
		}
	}
	slices.Sort(redom)
	tocke := make([]plato.Tocka, len(redom))
	for i, sat := range redom {
		tocke[i] = plato.Tocka{Kad: time.Unix(sat*3600, 0).UTC(), Cm: float64(sati[sat].cm.Int64)}
	}
	return redom, tocke
}

// izbaciSate miče uređaj iz automatskih sati s vodostajem unutar kvara
// (izbaciUredjaj), a pod ručnom oznakom i dok vrijednosti čekaju ručno
// očitanje iz svih automatskih sati, i onih bez vodostaja (elektrana javlja
// samo protok).
func izbaciSate(sati map[int64]sirovoOcitanje, redom []int64, k plato.Kvar) {
	if k.CijeliUredjaj() {
		redom = slices.Collect(maps.Keys(sati))
	}
	for _, sat := range redom {
		if s := sati[sat]; !s.rucno && s.uKvaru(sat, k) {
			izbaciUredjaj(sati, sat)
		}
	}
}

// uKvaru javlja je li očitanje iz sata unutar kvara. Ručna oznaka smije
// završiti usred sata, a očitanje se svodi na najbliži puni sat, pa se pod
// njom gleda kad je izmjereno: iz 11:45 ide u 12 h, a pod oznakom do 11:50
// je krivo.
func (s sirovoOcitanje) uKvaru(sat int64, k plato.Kvar) bool {
	if s.kad != 0 && k.Oznaka != nil {
		return k.Oznaka.Pokriva(time.Unix(s.kad, 0))
	}
	return k.U(time.Unix(sat*3600, 0))
}

// usredKvara javlja da je zadnje mjerenje ispred rupe usred kvara: kvar je
// počeo najkasnije u tom satu, a pokriva i idući. Tako je iza ručnog
// očitanja u kvaru: rupu ostavlja uređaj kojega prognoza ne uzima. Kad je
// kvar završio u satu ručnog, uređaj poslije toga samo šuti, pa rupa nije od
// kvara.
func usredKvara(k KvarMjerila, zadnje int64) bool {
	return k.Od.Unix()/3600 <= zadnje && k.U(time.Unix((zadnje+1)*3600, 0))
}

// rucniUKvaru su sati unutar kvara koji pripadaju ručnom očitanju, redom:
// oni s vodostajem i, odvojeno, oni samo s protokom.
func rucniUKvaru(sati map[int64]sirovoOcitanje, k plato.Kvar) (vodostaj, samoProtok []int64) {
	for sat, s := range sati {
		switch {
		case !s.rucno || !k.U(time.Unix(sat*3600, 0)):
		case s.cm.Valid:
			vodostaj = append(vodostaj, sat)
		default:
			samoProtok = append(samoProtok, sat)
		}
	}
	slices.Sort(vodostaj)
	slices.Sort(samoProtok)
	return vodostaj, samoProtok
}

// rucniZa su sati kvara u kojima ručno očitanje daje zadanu veličinu, redom.
// Vodostaj u satu ručnog protoka došao je iz susjeda ili s druge obale, pa
// ga vrh lanca ne drži kao ručno očitanje.
func (k KvarMjerila) rucniZa(velicina string) []int64 {
	if velicina != "protok" {
		return k.Rucni
	}
	return slices.Sorted(slices.Values(slices.Concat(k.Rucni, k.RucniProtok)))
}

// upozorenjaKvarova su napomene o kvarovima mjerila koji su trajali u
// zadnjih SkokNapomenaSati sati izdanja (koliko unatrag gleda dnevni model),
// jedna po letvi.
func upozorenjaKvarova(kvarovi []KvarMjerila, sada int64) []Upozorenje {
	po := map[string][]KvarMjerila{}
	var letve []string
	for _, k := range kvarovi {
		if k.Do.Unix()/3600 <= sada-SkokNapomenaSati {
			continue
		}
		if _, bilo := po[k.Letva]; !bilo {
			letve = append(letve, k.Letva)
		}
		po[k.Letva] = append(po[k.Letva], k)
	}
	out := make([]Upozorenje, 0, len(letve))
	for _, l := range letve {
		out = append(out, Upozorenje{Vrsta: VrstaKvarMjerila, Tezina: TezinaNapomena, Letva: l, Opis: opisKvarova(po[l])})
	}
	return out
}

// opisKvarova je napomena o kvarovima jedne letve, npr. „mjerenje stoji na
// 412 cm od 25. 10. u 7 h, već 30 h, a susjedna letva gornji-brod se u tom
// vremenu pomaknula za 38 cm; prognoza ga ne uzima”. Šifra susjeda stoji
// kao zasebna riječ, da je stranica zamijeni imenom. Automatski kvar koji su
// ručne oznake razrezale opisuje jednom (jednomPoKvaru), a oznake i
// čekanje ručnog svako za sebe.
func opisKvarova(kvarovi []KvarMjerila) string {
	kvarovi = jednomPoKvaru(kvarovi)
	dijelovi := make([]string, len(kvarovi))
	for i, k := range kvarovi {
		dijelovi[i] = opisKvara(k)
	}
	return strings.Join(dijelovi, "; ")
}

// jednomPoKvaru od dijelova istog automatskog kvara (isti Pocetak) ostavi
// samo zadnji: on ima izvorni početak, kraj i trajanje kvara. Redom po
// početku.
func jednomPoKvaru(kvarovi []KvarMjerila) []KvarMjerila {
	gdje := map[int64]int{}
	var out []KvarMjerila
	for _, k := range kvarovi {
		i, bilo := gdje[k.Pocetak().Unix()]
		switch {
		case k.CijeliUredjaj() || !bilo:
			if !k.CijeliUredjaj() {
				gdje[k.Pocetak().Unix()] = len(out)
			}
			out = append(out, k)
		case k.Do.After(out[i].Do):
			out[i] = k
		}
	}
	slices.SortStableFunc(out, func(a, b KvarMjerila) int { return a.Pocetak().Compare(b.Pocetak()) })
	return out
}

// drziPrije je dodatak napomeni za vrh lanca koji kroz kvar drži ručno
// očitanje ili, kad ga u kvaru nema, zadnju vrijednost prije čega (npr.
// „kvara”).
func drziPrije(k KvarMjerila, cega string) string {
	switch {
	case !k.Drzi:
		return ""
	case k.DrziRucno:
		return ", nego drži zadnje ručno očitanje"
	}
	return ", nego drži zadnju vrijednost prije " + cega
}

// dodatakCekanja kaže dokle prognoza ne uzima vrijednosti uređaja koje
// čekaju ručno očitanje, i koju vrijednost vrh lanca drži.
func dodatakCekanja(k KvarMjerila) string {
	dok, prije := "; dok ono ne stigne, prognoza ne uzima vrijednosti uređaja", "ručnog očitanja"
	switch k.CekaRucno {
	case models.NakonIspada:
		if k.DrziRucno && len(k.Rucni) > 0 {
			return "; ručno očitanje je stiglo; dok se uređaj poslije njega ne javi, prognoza drži to očitanje"
		}
		prije = "ispada"
	case models.RazlikaVecaOd150:
		dok = "; dok se opet ne slože, prognoza ne uzima vrijednosti uređaja"
	}
	return dok + drziPrije(k, prije)
}

// dodatakOznake kaže koja očitanja uređaja pod ručnom oznakom prognoza ne
// uzima: dok oznaka traje sva, a za zatvorenu samo ona iz vremena kvara.
func dodatakOznake(k KvarMjerila) string {
	if !k.Oznaka.Otvorena() {
		return ", prognoza ne uzima njegova očitanja iz tog vremena"
	}
	return ", prognoza ne uzima njegova očitanja" + drziPrije(k, "kvara")
}

func opisKvara(k KvarMjerila) string {
	o := plato.Opis(k.Kvar, func(s string) string { return s })
	if k.Oznaka != nil {
		return o + dodatakOznake(k)
	}
	if k.CekaRucno != "" {
		return o + dodatakCekanja(k)
	}
	switch {
	case k.Izbacen():
		return o + "; prognoza ga ne uzima" + drziPrije(k, "kvara")
	case k.Susjed != nil:
		return o + ipakUzima(k) + ", jer je voda ispod dosega mjernog uređaja"
	}
	return o + ipakUzima(k) + ", jer to susjedna letva ne potvrđuje"
}

// ipakUzima kaže da prognoza kvar uzima, a za kvar koji je počeo prije
// zatvorene oznake i od kada (sate pod oznakom ne uzima).
func ipakUzima(k KvarMjerila) string {
	if od := plato.UzimaOd(k.Kvar); od != "" {
		return "; prognoza ga " + od + " ipak uzima"
	}
	return "; prognoza ga ipak uzima"
}
