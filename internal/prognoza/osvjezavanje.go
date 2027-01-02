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
	"sort"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/potrosnja"
	"gocop/internal/skok"
)

// Osvježavanje: jedan prolaz koji iz zatečenih očitanja izračuna prognozu i
// zapiše je.
//
// Ovo stoji u paketu, a ne u naredbi, jer ga zovu dvoje: naredba kad se pokreće
// rukom, i poslužitelj čim preuzme nove vodostaje. Prognoza koja se osvježava
// jednom na dan zastarjela je devetnaest sati od dvadeset četiri; ova se
// obnavlja kako voda stiže.

// Lanac ne čita nijednu tuđu prognozu (Odluke (22. 10. 2026.)). Vrh lanca
// budućnost dobiva iz našeg dnevnog modela (VrhoviIzDnevnog) ili iz modela
// ispuštanja elektrane, a inače drži zadnje mjerenje. Tuđe prognoze
// (mađarska, austrijska, srpska) preuzimaju se i stoje uz našu samo radi
// usporedbe.
//
// Dotad su vrhove vodile tuđe prognoze:
//   - Wildungsmauer, vrh Dunava, od 25. 9. 2026. slijedio je 48-satnu
//     prognozu Donje Austrije (noel.gv.at). Dok je mađarska prognoza
//     Komároma svježa, austrijska je mijenjala samo Nagybajcs, a ni točna
//     austrijska ne popravlja Batinu i Ilok unutar 96 sati.
//   - Komárom je od 23. 9. 2026. slijedio mađarsku prognozu (hydroinfo.hu)
//     dok je svježa, a od 25. 9. bez nje se računao iz Nagybajcsa i
//     Wildungsmauera. Na 27 mađarskih izdanja 2024.–2026. (uglavnom valovi)
//     taj lanac Komárom promaši 18, 38, 61, 90, 113 i 131 cm za 1.–6. dan
//     prema njihovih 12, 20, 28, 38, 47 i 59, ali pogrešku satne prognoze
//     naših letvi na 96 sati mađarska mijenja za 0–3 cm, a tablicu dana
//     nimalo (dnevni model tuđe prognoze ne čita). Pomaže samo mađarskom
//     Dunavu u valu (pogreška Budimpešte na 96 h 34 cm s njom, 78 bez nje),
//     a pri maloj vodi naš je lanac ondje bolji (11,1 prema 13,2 cm).
//   - Letenye je mađarsku prognozu uzimao samo kad mu budućnost ne da naš
//     dnevni model; u 589 izdanja od 26. 9. 2026. to se nije dogodilo.

// PregledneLetve se na pregledu prognoza pokazuju s mjerenjem, iako u model ne
// ulaze: Bratislava i Komárno stoje u svakoj uredskoj tablici za Dunav, a
// srpske letve nasuprot našima nose srpsku prognozu. Mursko Središće tu više
// ne stoji, jer je ulaz dnevne prognoze Drave.
var PregledneLetve = []string{"bratislava", "komarno",
	"bezdan", "apatin", "bogojevo", "backa-palanka",
	// razine akumulacija HEP-ovih brana na Dravi: kota nad morem, na
	// uzdužnom profilu točka uz branu
	"gvb-he-varazdin", "gvb-he-cakovec", "gvb-he-dubrava",
	// inundacija Dunava uz Tikveš: vanjske letve na dunavcima od Draža do Kopačeva
	"ustava-draz-nizvodno", "dunav-zmajevac", "zlatna-greda",
	"ustava-kopacevo-nizvodno"}

// Unatrag je koliko se očitanja čita unatrag. Dva tjedna su dosta i najduljem
// lancu, a manje bi ostavilo rupe kod letvi koje se očitavaju rjeđe.
const Unatrag = 14 * 24 * time.Hour

// Osvjezivac drži veze i postavke jednog osvježavanja.
type Osvjezivac struct {
	Baza     *sql.DB // baza prognoza, otvorena za pisanje
	Ocitanja *sql.DB // operativna baza, samo za čitanje
	Arhiva   *sql.DB // arhiva, zbog krivulja protoka
	// ArhivaPut je staza datoteke arhive. Samo po njoj se zna da arhive
	// nema (čvor smije raditi bez nje); prazna znači da se ne zna.
	ArhivaPut string
	// arhivaJavljena je 1 dok je javljeno da se sati kvara ne daju
	// pročitati iz arhive (javiArhivu).
	arhivaJavljena int32
	Najdalje       int    // dokle se računa, u satima
	Model          string // oznaka pod kojom se prognoza zapisuje
	// Iznova računa i kad je za taj sat prognoza već izdana. Treba nakon
	// namještanja: bez toga se učinak novih pojasa ne vidi do idućeg sata.
	Iznova bool
	// Oborine daju dnevnom modelu kišu po međuslivovima; nil znači da se
	// dnevni model uči i izdaje bez oborine.
	Oborine *OborinskiIzvor
	// Cvor je naziv čvora koji izdaje; ide uz zapis o izdanju i putuje s njim.
	Cvor string
	// Pragovi su pragovi lažnog skoka po letvi (bezSkokova); nil znači
	// skok.ZadaniPrag za svaku letvu.
	Pragovi *skok.Pragovi
	// Kvarovi prepoznaju kvar mjerila (bezZaglavljenih); nil znači da se
	// ne provjerava.
	Kvarovi PrepoznavacKvarova
	// CekanjeRucnog kaže čekaju li vrijednosti mjernog uređaja letve ručno
	// očitanje, od kada i zašto (cekanjeRucnog). nil znači da ništa ne čeka.
	CekanjeRucnog func(ctx context.Context, letva string) (models.CekanjeRucnog, error)
	// Granica je gornja granica letve, ista kao pri preuzimanju
	// (plato.Procjenitelj.GornjaGranica): automatsko očitanje iznad nje ne
	// ulazi u prognozu (bezSkokova). Netočno kad je letva nema; nil znači da
	// je nema nijedna.
	Granica func(ctx context.Context, letva string) (models.GranicaLetve, bool)
}

// Ishod je što je jedno osvježavanje dalo.
type Ishod struct {
	Sada           int64                      // sat za koji je prognoza izdana
	Vrhovi         map[Izvor]int64            // zadnji izmjereni sat svakog vrha lanca
	Izdane         []Izdana                   // sve izračunate vrijednosti
	Promasaji      map[Izvor]map[int]Promasaj // po letvi i veličini
	Preskoceno     bool                       // isti ili noviji sat već je izdan, ništa se nije mijenjalo
	ZadnjeIzdano   int64                      // uz Preskoceno: sat zadnjeg izdanja
	BezPrognoze    map[string]error           // letve koje nisu dale nijedan sat
	Dnevne         []DnevnaIzdana             // dnevna prognoza za 1.–6. dan
	OperaterVrhovi []string                   // vrhovi kojima je budućnost dao model ispuštanja elektrane
	NasiVrhovi     []string                   // vrhovi kojima je budućnost dao naš dnevni model
	BezDnevne      map[string]error           // letve s dnevnim modelom koje ga nisu dale
	Izbor          map[string]Izbor           // letve koje su računate iz rezerve, i iz koje
	// Kisa je oborina po međuslivovima koju je dnevni model imao: dan 0 je
	// 24 sata do izdanja, negativni dani pala kiša, pozitivni prognoza.
	Kisa map[string]DnevniNiz
	// Verzija je redni broj zapisa ovog sata izdanja, kad je zapisan.
	Verzija int
	// Ceka su vrhovi lanca koji kasne više od ZaostatakVrha i zato drže sat
	// izdanja iza najsvježijih očitanja: letva → zadnji izmjereni sat. Bez
	// ovoga je prognoza satima tiho stajala („za ovaj sat već je izdana”), a
	// nije se vidjelo da čeka letvu kojoj je izvor zapeo.
	Ceka map[string]int64
	// Upozorenja kažu što pri izdavanju nije radilo i koji su rezultati
	// zbog toga upitni (Upozori); zapisuju se s izdanjem i putuju s njim.
	Upozorenja []Upozorenje
	// Rekonstruirano su rupe letvi koje su susjedi popunili, a sežu u
	// zadnja četiri dana prije izdanja: letva → rupe redom.
	Rekonstruirano map[string][]RekonstruiranaRupa
	// NeuredneTude su upozorenja o tuđim prognozama s neurednim datumima
	// (ZapamtiNeuredne) koje je izdavač imao.
	NeuredneTude []Upozorenje
	// Uzvodno je što je uzvodni ispravak dnevne prognoze imao u izdanju.
	Uzvodno UzvodnoIzdanja
	// Skokovi su sati letvi koje filtar lažnog skoka nije pustio u
	// prognozu (bezSkokova).
	Skokovi []IzbaceniSkok
	// Kvarovi su kvarovi mjerila u očitanjima izdanja (bezZaglavljenih).
	Kvarovi []KvarMjerila
}

// KoCeka opisuje vrhove koji drže sat izdanja, npr. „kotoriba (zadnje 29.9. u
// 04:00)”; prazno kad nitko ne kasni.
func (i *Ishod) KoCeka() string {
	var s []string
	for letva, z := range i.Ceka {
		s = append(s, fmt.Sprintf("%s (zadnje %s)", letva, time.Unix(z*3600, 0).In(models.Zagreb).Format("2.1. u 15:04")))
	}
	sort.Strings(s)
	return strings.Join(s, ", ")
}

// Letvi je koliko ih je prognoza dotaknula.
func (i *Ishod) Letvi() int {
	vidjeno := map[string]bool{}
	for _, x := range i.Izdane {
		vidjeno[x.Letva] = true
	}
	return len(vidjeno)
}

// Zaostatak je koliko je izdanje starije od sadašnjeg sata. Izvori objavljuju
// sa zakašnjenjem, pa se izdaje za zadnji sat koji imaju sve ulazne letve —
// a koliko je to star podatak, dežurni mora vidjeti.
func (i *Ishod) Zaostatak(sada time.Time) time.Duration {
	return sada.UTC().Truncate(time.Hour).Sub(time.Unix(i.Sada*3600, 0).UTC())
}

// Osvjezi računa prognozu iz zatečenih očitanja i zapisuje je. Kad je za taj
// sat prognoza već izdana, ne računa ništa: ista očitanja daju istu prognozu,
// pa bi ponovni upis bio samo trošak.
func (o *Osvjezivac) Osvjezi(ctx context.Context) (*Ishod, error) {
	ctx = sBiljeznikomKvarova(sBiljeznikomSkokova(uKrugu(ctx)))
	o.ucitajDnevneIzZapisa()
	inacice, err := SveInacice(o.Baza)
	if err != nil {
		return nil, err
	}
	if len(inacice) == 0 {
		return nil, fmt.Errorf("baza prognoza je prazna; prvo pokreni namjesti-prognozu")
	}
	promasaji, err := Promasaji(o.Baza)
	if err != nil {
		return nil, err
	}

	// Nizovi se čitaju za ulaze svih inačica, glavnih i rezervnih: tek po
	// njihovoj svježini bira se kojim putem prognoza ide.
	svePojase := map[string][]Pojas{}
	for letva, in := range inacice {
		for _, ps := range in {
			svePojase[letva] = append(svePojase[letva], ps...)
		}
	}
	trebani, _ := TrebaniIzvori(svePojase)
	// Modeli ispuštanja elektrana trebaju i nizove koji u lanac ne ulaze
	// (dotok uzvodnih elektrana); bez modela nema ni tih nizova.
	operateri, err := UcitajOperatere(o.Baza)
	if err != nil {
		return nil, fmt.Errorf("modeli ispuštanja: %w", err)
	}
	for _, iz := range OperaterIzvori(operateri) {
		trebani[iz] = true
	}
	od := time.Now().UTC().Add(-Unatrag)
	nizovi := map[Izvor]Niz{}
	for iz := range trebani {
		n, err := o.ucitajNiz(ctx, iz, od)
		if err != nil {
			return nil, fmt.Errorf("%s (%s): %w", iz.Letva, iz.Velicina, err)
		}
		nizovi[iz] = n
	}
	// Vrh u kvaru koji traje drži vrijednost prije kvara (drziVrhoveUKvaru).
	uKvaru := map[string]bool{}
	for _, k := range kvaroviIzdanja(ctx) {
		if k.Izbacen() && k.Traje {
			uKvaru[k.Letva] = true
		}
	}
	pojasi, izbor := odaberiInacice(inacice, nizovi, 0, uKvaru, kvaroviIzdanja(ctx))
	// Kartica letve kojoj je kraj niza došao s druge obale to kaže.
	for iz := range nizovi {
		if _, bilo := izbor["zamjena:"+iz.Letva]; bilo {
			continue
		}
		if z, ima := o.zamjenaNaKraju(ctx, iz.Letva, od); ima {
			izbor["zamjena:"+iz.Letva] = Izbor{Opis: z.Opis()}
		}
	}
	_, vrhovi := TrebaniIzvori(pojasi)
	o.drziVrhoveUKvaru(ctx, nizovi, vrhovi)
	// Vrh lanca se vodi u jednoj veličini, ali letva ima obje. Donja Dubrava
	// nema krivulju, pa joj se vodostaj ne da izračunati — a mjeren jest, i na
	// uzdužnom profilu treba stajati.
	druge := map[Izvor]Niz{}
	for iz := range vrhovi {
		suprotna := Izvor{Letva: iz.Letva, Velicina: "vodostaj"}
		if iz.Velicina == "vodostaj" {
			suprotna.Velicina = "protok"
		}
		if n, err := o.ucitajNiz(ctx, suprotna, od); err == nil {
			if _, ima := n.Zadnji(); ima {
				druge[suprotna] = n
			}
		}
	}

	sadaVrijeme := time.Now()
	sada, ok := ZadnjiZajednicki(nizovi, vrhovi, sadaVrijeme)
	if !ok {
		return nil, bezUlaznihOcitanja(ctx)
	}
	ishod := &Ishod{Sada: sada, Promasaji: promasaji, Izbor: izbor,
		Vrhovi: map[Izvor]int64{}, BezPrognoze: map[string]error{}}
	doSada := satOcitanja(sadaVrijeme.Unix())
	var najsvjeziji int64
	for iz := range vrhovi {
		if z, ima := nizovi[iz].ZadnjiSatDo(doSada); ima {
			ishod.Vrhovi[iz] = z
			najsvjeziji = max(najsvjeziji, z)
		}
	}
	if sada < najsvjeziji {
		for iz, z := range ishod.Vrhovi {
			if z+ZaostatakVrha <= sada {
				if ishod.Ceka == nil {
					ishod.Ceka = map[string]int64{}
				}
				ishod.Ceka[iz.Letva] = z
			}
		}
	}
	// Ni za sat stariji od zadnjeg izdanja: kad vrh lanca počne kasniti
	// (izvor zapne, ili se kraj niza prepozna kao kvar mjerila), sat izdanja
	// padne unatrag, a staro izdanje zapisano iznova i poslano razmjenom
	// prikazalo bi se kao zadnje.
	if zadnje, ima, err := ZadnjeIzdanje(o.Baza); err == nil && ima && zadnje >= sada && !o.Iznova {
		ishod.Preskoceno, ishod.ZadnjeIzdano = true, zadnje
		return ishod, nil
	}

	r := NovoRacunalo(pojasi, nizovi, sada)
	o.napomeneRekonstrukcije(ctx, nizovi, ishod, od)
	nasi := o.vrhoviIzDnevnog(ctx, sada, od, vrhovi)
	for iz, n := range nasi {
		r.PostaviBuducnostVrha(iz, n)
		ishod.NasiVrhovi = append(ishod.NasiVrhovi, iz.Letva)
		ishod.Izbor["vrh:"+iz.Letva] = Izbor{Inacica: 1, Opis: "budućnost vrha lanca iz našeg dnevnog modela s kišom"}
	}
	sort.Strings(ishod.NasiVrhovi)
	for iz, n := range o.cvoroviIzDnevnog(ctx, sada, od) {
		r.PostaviDnevniCvora(iz, n)
		ishod.Izbor["cvor:"+iz.Letva] = Izbor{Inacica: 1, Opis: "satni lanac ugođen našim dnevnim modelom s kišom"}
	}
	// Elektrana na vrhu lanca: budućnost iz modela ispuštanja, gdje ga ima i
	// gdje je u provjeri bio bolji od zadnjeg mjerenja.
	zauzeto := map[string]bool{}
	for iz := range nasi {
		zauzeto[iz.Letva] = true
	}
	for iz, n := range BuducnostOperatera(operateri, nizovi, sada) {
		if !vrhovi[iz] || zauzeto[iz.Letva] {
			continue
		}
		r.PostaviBuducnostVrha(iz, n)
		ishod.OperaterVrhovi = append(ishod.OperaterVrhovi, iz.Letva)
		q0, _ := nizovi[iz].ZadnjiDo(sada)
		ishod.Izbor["vrh:"+iz.Letva] = Izbor{Inacica: 3, Opis: OpisOperatera(operateri[iz.Letva], q0)}
	}
	sort.Strings(ishod.OperaterVrhovi)
	najdalje := o.Najdalje
	if najdalje <= 0 {
		najdalje = 96
	}
	for _, letva := range Redom(pojasi) {
		var izdane []Izdana
		var err error
		doseg := max(najdalje, DosegLanca[letva])
		potrosnja.Korak(ctx, potrosnja.KorakSatniLanac, func(context.Context) { izdane, err = r.Prognoziraj(letva, doseg, o.Model) })
		if err != nil {
			ishod.BezPrognoze[letva] = err
			continue
		}
		if len(izdane) == 0 {
			ishod.BezPrognoze[letva] = fmt.Errorf("nema ulaza za nijedan sat unaprijed")
			continue
		}
		// Promašaji su izmjereni puštanjem prognoze unatrag po arhivi. Ondje
		// gdje ih ima, oni kažu i koliko treba oduzeti i koliko se smije
		// obećati — bolje od rasapa namještanja, koji ne zna za ispravak.
		// Mjereni su za glavni račun, u veličini u kojoj on računa; rezervi
		// ostaje rasap namještanja. Sat izdavanja je mjerenje, pa se ne ispravlja.
		for i := range izdane {
			if izbor[letva].Inacica != 0 {
				break
			}
			iz := Izvor{Letva: letva, Velicina: izdane[i].Velicina}
			p, ima := ispravakNaDosegu(promasaji[iz], izdane[i].Ciljni-sada)
			if !ima {
				continue
			}
			izdane[i].Vrijednost -= p.Pomak
			izdane[i].Dolje = izdane[i].Vrijednost - p.Rasap
			izdane[i].Gore = izdane[i].Vrijednost + p.Rasap
		}
		ishod.Izdane = append(ishod.Izdane, izdane...)
		// Ista prognoza i u drugoj veličini, ondje gdje krivulja postoji.
		// Model radi u jednoj, a dežurni čita onu koju je navikao gledati.
		ishod.Izdane = append(ishod.Izdane, o.uDrugojVelicini(ctx, izdane)...)
	}

	// Vrhovi lanca nemaju svoju prognozu, ali imaju mjerenje. Bez njih bi
	// uzdužni profil počinjao od druge letve — Dunav bez Batine, Drava bez
	// Donje Dubrave — a upravo su to mjesta na kojima val ulazi u naš sliv.
	ishod.Izdane = append(ishod.Izdane, o.sidraVrhova(ctx, nizovi, vrhovi, sada)...)
	ishod.Izdane = append(ishod.Izdane, sidraDrugih(druge, sada)...)
	var sidra []Izdana
	var izborDnevni map[string]Izbor
	var zamijenjeno map[string][]RekonstruiranaRupa
	potrosnja.Korak(ctx, potrosnja.KorakDnevniModel, func(ctx context.Context) {
		ishod.Dnevne, sidra, ishod.BezDnevne, izborDnevni, ishod.Kisa, ishod.Uzvodno, zamijenjeno = o.dnevno(ctx, sada, od)
	})
	ishod.dodajRekonstruirano(zamijenjeno)
	for k, v := range izborDnevni {
		ishod.Izbor[k] = v
	}
	// Srpske letve nasuprot i između naših: prognoza prenesena s naše.
	pi, pd, pizb := o.prenesene(ctx, ishod, od)
	ishod.Izdane = append(ishod.Izdane, pi...)
	ishod.Dnevne = append(ishod.Dnevne, pd...)
	for k, v := range pizb {
		ishod.Izbor[k] = v
	}
	// Nagybajcs dalje od dosega svojeg lanca: unatrag iz prognoze Komároma.
	o.unatrag(ctx, ishod, od)
	// Ulazi dnevnog modela koji nisu u lancu nemaju svoju prognozu, ali na
	// pregledu moraju stajati — iz njih se računa. Zapisuje se njihovo
	// mjerenje u satu izdavanja, kao i za vrhove lanca.
	ima := map[string]bool{}
	for _, i := range ishod.Izdane {
		ima[i.Letva] = true
	}
	for _, i := range sidra {
		if !ima[i.Letva] {
			ishod.Izdane = append(ishod.Izdane, i)
			ima[i.Letva] = true
		}
	}
	// Pregledne letve u model ne ulaze, ali ih dežurni navikao gledati uz
	// ostale; stoji njihovo mjerenje u satu izdavanja.
	for _, l := range PregledneLetve {
		if ima[l] {
			continue
		}
		n, err := o.ucitajIzmjereni(ctx, Izvor{Letva: l, Velicina: "vodostaj"}, od)
		if err != nil {
			continue
		}
		if z, imaZ := n.ZadnjiSatDo(sada); imaZ && sada-z <= ZaostatakVrha {
			v, _ := n.U(z)
			ishod.Izdane = append(ishod.Izdane, Izdana{Letva: l, Velicina: "vodostaj", Izdano: sada,
				Ciljni: sada, Vrijednost: v, Dolje: v, Gore: v, Model: o.Model})
		}
	}
	donjiRubProtoka(ishod.Izdane)
	ishod.NeuredneTude = upozorenjaTudih(o.Baza, sada)
	ishod.Skokovi = skokoviIzdanja(ctx)
	ishod.Kvarovi = kvaroviIzdanja(ctx)
	ishod.Upozorenja = Upozori(ishod, pojasi, nizovi, vrhovi)
	// Letve iz zapisa modela računaju se tek sad, pa glavni račun ne mogu ni
	// srušiti ni usporiti.
	potrosnja.Korak(ctx, potrosnja.KorakSatniLanac, func(ctx context.Context) {
		o.dodatniKrug(ctx, ishod, glavniRacun{racunalo: r, inacice: inacice, pojasi: pojasi, nizovi: nizovi, od: od, najdalje: najdalje})
	})
	potrosnja.Korak(ctx, potrosnja.KorakDnevniModel, func(ctx context.Context) { o.dnevniKrugZapisa(ctx, ishod, inacice, od) })
	ishod.primiNeprovjerene(ctx)
	return ishod, nil
}

// dnevniModeliZaDanas vraća naučene dnevne modele i letve kojima se nijedna
// inačica nije dala naučiti. Uče se iz arhive i vrijede do zagrebačke ponoći
// ili do promjene arhive; neuspjelo se ponavlja idući sat (zalihaDnevnih).
// U izdanju (kontekst iz uKrugu) zaliha se pita jednom, pa vrhovi lanca i
// dnevna prognoza računaju istim modelima.
func (o *Osvjezivac) dnevniModeliZaDanas(ctx context.Context) (map[string][]*DnevniModel, map[string]error) {
	k, ima := ctx.Value(kljucKruga{}).(*krugDnevnih)
	if !ima {
		return o.dnevniIzZalihe()
	}
	k.Do(func() { k.modeli, k.greske = o.dnevniIzZalihe() })
	return k.modeli, k.greske
}

// dnevniIzZalihe osvježi zalihu naučenih modela i vraća ih.
func (o *Osvjezivac) dnevniIzZalihe() (map[string][]*DnevniModel, map[string]error) {
	dnevniModeli.Lock()
	defer dnevniModeli.Unlock()
	dnevniModeli.osvjezi(o.Arhiva, o.Oborine, sadaUcenja())
	return dnevniModeli.modeli, dnevniModeli.greske
}

// oborinskiDosezi su koliko dana kiše unatrag i unaprijed dnevni model traži.
func oborinskiDosezi() (unatrag, unaprijed int) {
	for _, d := range OborinskiDani {
		unatrag = max(unatrag, d)
	}
	for _, d := range OborinskiDaniUnaprijed {
		unaprijed = max(unaprijed, d)
	}
	return unatrag, unaprijed
}

// vrhoviIzDnevnog računa dnevnu prognozu vrhova lanca iz VrhoviIzDnevnog i
// slaže je u satni niz za lanac, u veličini u kojoj lanac vrh vodi (vidi
// dnevniNizovi). Vrhovi iz VrhoviSamoSKisom uzimaju samo model s kišom.
func (o *Osvjezivac) vrhoviIzDnevnog(ctx context.Context, sada int64, od time.Time, vrhovi map[Izvor]bool) map[Izvor]Niz {
	velicina, sKisom := map[string]string{}, map[string]string{}
	for iz := range vrhovi {
		switch {
		case VrhoviSamoSKisom[iz.Letva]:
			sKisom[iz.Letva] = iz.Velicina
		case VrhoviIzDnevnog[iz.Letva]:
			velicina[iz.Letva] = iz.Velicina
		}
	}
	out := o.dnevniNizovi(ctx, sada, od, velicina, false)
	maps.Copy(out, o.dnevniNizovi(ctx, sada, od, sKisom, true))
	return out
}

// cvoroviIzDnevnog računa dnevnu prognozu karika s ugađanjem u lancu
// (UgadjanjeCvorova), samo modelom s kišom: bez kiše karika ostaje satni
// lanac, jer je ugađanje mjereno s kišom.
func (o *Osvjezivac) cvoroviIzDnevnog(ctx context.Context, sada int64, od time.Time) map[Izvor]Niz {
	velicina := map[string]string{}
	for letva := range UgadjanjeCvorova {
		if v, ima := Velicine[letva]; ima {
			velicina[letva] = v
		}
	}
	return o.dnevniNizovi(ctx, sada, od, velicina, true)
}

// dnevniNizovi slaže dnevnu prognozu zadanih letvi u satni niz za lanac, u
// zadanoj veličini: zadnje mjerenje letve, pa srednjaci dana smješteni u
// sredinu svojih 24 sata, pravocrtno između njih. Letvi u protoku dnevna
// prognoza vodostaja ide kroz krivulju protoka; bez krivulje takva letva niz
// ne dobiva. Uzima se prva inačica modela koja da niz.
func (o *Osvjezivac) dnevniNizovi(ctx context.Context, sada int64, od time.Time, velicina map[string]string, samoSKisom bool) map[Izvor]Niz {
	out := map[Izvor]Niz{}
	if o.Arhiva == nil || len(velicina) == 0 {
		return out
	}
	modeli, _ := o.dnevniModeliZaDanas(ctx)
	oborine := o.oborineZaDnevni(sada)
	for _, c := range CiljeviDnevnog() {
		if vel, treba := velicina[c.Letva]; treba {
			if n, ok := o.prviNizCilja(ctx, c, modeli[c.Letva], oborine, sada, od, vel, samoSKisom); ok {
				out[Izvor{Letva: c.Letva, Velicina: vel}] = n
			}
		}
	}
	return out
}

// oborineZaDnevni je kiša međuslivova oko sata izdavanja; kiša koja se ne da
// pročitati ne ruši račun, nego modeli s kišom ne računaju.
func (o *Osvjezivac) oborineZaDnevni(sada int64) map[string]DnevniNiz {
	unatrag, unaprijed := oborinskiDosezi()
	oborine, err := OborineOkoSada(o.Oborine, sada, unatrag, unaprijed)
	if err != nil {
		return nil
	}
	return oborine
}

// prviNizCilja je niz prve inačice dnevnog modela cilja koja ga da; s
// samoSKisom samo inačice s kišom.
func (o *Osvjezivac) prviNizCilja(ctx context.Context, c DnevniCilj, modeli []*DnevniModel, oborine map[string]DnevniNiz,
	sada int64, od time.Time, vel string, samoSKisom bool) (Niz, bool) {
	satni := o.satniCilja(ctx, c, od)
	for _, m := range modeli {
		if m == nil || (samoSKisom && len(m.Cilj.Slivovi) == 0) {
			continue
		}
		if n, ok := o.nizIzDnevnog(ctx, m, modeli, satni, oborine, sada, od, vel); ok {
			return n, true
		}
	}
	return Niz{}, false
}

// satniCilja čita satne vodostaje svih letvi koje dnevni cilj i njegove
// inačice trebaju, i uzvodnih letvi kad cilj ima uzvodni ispravak.
func (o *Osvjezivac) satniCilja(ctx context.Context, c DnevniCilj, od time.Time) map[string]Niz {
	satni := map[string]Niz{}
	for _, in := range c.Inacice() {
		for _, l := range in.letve() {
			if _, ima := satni[l]; ima {
				continue
			}
			if n, err := o.ucitajNiz(ctx, Izvor{Letva: l, Velicina: "vodostaj"}, od); err == nil {
				satni[l] = n
			}
		}
	}
	o.ucitajUzvodne(ctx, satni, c.Letva, od)
	return satni
}

// ucitajUzvodne dodaje satnim nizovima mjerenja uzvodnih letvi kad cilj ima
// uzvodni ispravak. Uzima se samo izmjereno, bez sati s druge obale i iz
// susjeda, jer je ispravak naučen na izmjerenom. Letva koja se ne da
// pročitati ostaje bez niza, pa ispravak ide bez nje (uzvodnoStanje).
func (o *Osvjezivac) ucitajUzvodne(ctx context.Context, satni map[string]Niz, letva string, od time.Time) {
	if !ImaUzvodniIspravak(letva) {
		return
	}
	for _, l := range UzvodneLetve {
		if _, ima := satni[l]; ima {
			continue
		}
		if n, err := o.ucitajIzmjereni(ctx, Izvor{Letva: l, Velicina: "vodostaj"}, od); err == nil {
			satni[l] = n
		}
	}
}

// nizIzDnevnog je satni niz jedne inačice dnevnog modela (vidi dnevniNizovi);
// ok je false kad model ne računa ili ne da barem dvije točke (npr.
// pretvorba u protok ispadne iz krivulje), pa put ostaje rezervi.
func (o *Osvjezivac) nizIzDnevnog(ctx context.Context, m *DnevniModel, modeli []*DnevniModel, satni map[string]Niz,
	oborine map[string]DnevniNiz, sada int64, od time.Time, vel string) (Niz, bool) {
	d, err := PrognozirajDnevno(m, satni, oborine, sada)
	if err != nil {
		return Niz{}, false
	}
	d = SastaviBezKise(d, m, modeli, satni, oborine, sada)
	sidro, krivulje := o.sidroDnevnog(ctx, m.Cilj.Letva, satni, od, vel)
	tocke := map[int64]float64{}
	if z, ima := sidro.ZadnjiSatDo(sada); ima {
		v, _ := sidro.U(z)
		tocke[z] = v
	}
	for _, x := range d {
		if v, ok := uVeliciniDnevne(x, vel, krivulje); ok && x.Dan > 0 {
			tocke[x.Ciljni-12] = v
		}
	}
	if len(tocke) < 2 {
		return Niz{}, false
	}
	return NizIzTocaka(tocke), true
}

// sidroDnevnog je izmjereni niz letve u veličini lanca, od čijeg zadnjeg sata
// kreće niz dnevnog modela, i krivulje protoka kad lanac letvu ne vodi u
// vodostaju.
func (o *Osvjezivac) sidroDnevnog(ctx context.Context, letva string, satni map[string]Niz, od time.Time, vel string) (Niz, []models.HQKrivulja) {
	if vel == "vodostaj" {
		return satni[letva], nil
	}
	sidro := Niz{}
	if n, err := o.ucitajNiz(ctx, Izvor{Letva: letva, Velicina: vel}, od); err == nil {
		sidro = n
	}
	krivulje, _ := o.ucitajKrivulje(ctx, letva) // bez krivulje dani se ne pretvore, pa letva niz ne dobiva
	return sidro, krivulje
}

// uVeliciniDnevne je dnevna vrijednost vodostaja u veličini lanca; u protoku
// kroz krivulju koja tada vrijedi.
func uVeliciniDnevne(x DnevnaIzdana, vel string, krivulje []models.HQKrivulja) (float64, bool) {
	if vel == "vodostaj" {
		return x.Vrijednost, true
	}
	k := KrivuljaZa(krivulje, time.Unix(x.Ciljni*3600, 0).UTC())
	if k == nil {
		return 0, false
	}
	q, _, ok := pretvori(k, vel, x.Vrijednost)
	return q, ok
}

// dnevno izdaje dnevnu prognozu iz satnih očitanja do sata izdavanja.
//
// Kad glavni ulaz nema zadnja četiri dana (Borl I zna stati danima), ide
// prva rezerva koja ih ima; izbor se zapiše pod ključem „dnevni:letva”.
// Skup uzvodnog ispravka ide pod KljucUzvodno, a stanje ispravka za
// napomene vraća se zasebno, kao i rupe ulaza koje je popunila zamjena
// (ZamjeneUlaza).
func (o *Osvjezivac) dnevno(ctx context.Context, sada int64, od time.Time) ([]DnevnaIzdana, []Izdana, map[string]error, map[string]Izbor, map[string]DnevniNiz, UzvodnoIzdanja, map[string][]RekonstruiranaRupa) {
	bez := map[string]error{}
	izbor := map[string]Izbor{}
	zam := zamjeneDnevnog{izbor: izbor, rupe: map[string][]RekonstruiranaRupa{}}
	if o.Arhiva == nil {
		return nil, nil, bez, izbor, nil, UzvodnoIzdanja{}, nil
	}
	modeli, greske := o.dnevniModeliZaDanas(ctx)
	for l, err := range greske {
		bez[l] = err
	}
	satni := map[string]Niz{}
	unatrag, unaprijed := oborinskiDosezi()
	oborine, kisa, err := o.oborineIzdanja(sada, unatrag, unaprijed)
	if err != nil {
		log.Printf("dnevni model: oborina uživo: %v", err)
	}
	razlogBezKise := ""
	switch {
	case o.Oborine == nil || len(o.Oborine.Tocke) == 0:
		razlogBezKise = "kišomjeri slivova nisu upisani"
	case err != nil:
		razlogBezKise = "kiša nije pročitana (" + err.Error() + ")"
	default:
		razlogBezKise = fmt.Sprintf("kiša nije preuzeta za svih %d dana unatrag i %d unaprijed", unatrag, unaprijed)
	}
	sKisom, bezKise := 0, 0
	var out []DnevnaIzdana
	for _, c := range CiljeviDnevnog() {
		in := modeli[c.Letva]
		if len(in) == 0 {
			continue
		}
		var prvi *DnevniModel
		for _, m := range in {
			if m != nil {
				prvi = m
				break
			}
		}
		if prvi == nil {
			continue
		}
		for _, cilj := range c.Inacice() {
			for _, l := range cilj.letve() {
				if _, ima := satni[l]; ima {
					continue
				}
				n, err := o.ucitajNiz(ctx, Izvor{Letva: l, Velicina: "vodostaj"}, od)
				if err != nil {
					continue
				}
				satni[l] = o.uzZamjenu(ctx, l, n, od, sada, zam)
			}
		}
		o.ucitajUzvodne(ctx, satni, c.Letva, od)
		var d []DnevnaIzdana
		var err error
		for i, m := range in {
			if m == nil {
				continue
			}
			if d, err = prognozirajInacicu(m, satni, oborine, sada, err); err == nil {
				d = SastaviBezKise(d, m, in, satni, oborine, sada)
				if len(c.Slivovi) > 0 {
					if len(m.Cilj.Slivovi) > 0 {
						sKisom++
					} else {
						bezKise++
					}
				}
				if i > 0 {
					izbor["dnevni:"+c.Letva] = Izbor{Inacica: i, Opis: opisZamjene(c, m.Cilj)}
				}
				break
			}
		}
		if err != nil {
			bez[c.Letva] = err
			continue
		}
		o.protokKrozKrivulju(ctx, c.Letva, d) // bez dnevnih vrijednosti ne radi ništa
		out = append(out, d...)
	}
	// Je li dnevni model računao s kišom, mora pisati uz svako izdanje — i
	// kad je sve u redu, ne samo kad je pao na inačicu bez nje.
	switch {
	case sKisom > 0 && bezKise == 0:
		izbor["oborina"] = Izbor{Inacica: 1, Opis: fmt.Sprintf("prognoza računa s kišom: palom u zadnjih %d dana i prognoziranom za sljedećih %d (Open-Meteo, %d %s na slivovima)",
			unatrag, unaprijed, len(o.Oborine.Tocke), models.UzBrojHR(len(o.Oborine.Tocke), "točka", "točke", "točaka"))}
	case sKisom > 0:
		izbor["oborina"] = Izbor{Inacica: 1, Opis: fmt.Sprintf("prognoza računa s kišom na %d %s, a bez kiše na %d, jer %s",
			sKisom, models.UzBrojHR(sKisom, "letvi", "letve", "letvi"), bezKise, razlogBezKise)}
	case bezKise > 0:
		izbor["oborina"] = Izbor{Inacica: 2, Opis: "prognoza računa bez kiše, jer " + razlogBezKise}
	}
	// Sidra: ulazi dnevnog modela i njegovi ciljevi koji nisu u lancu
	// (Kotoriba) dobivaju mjerenje u satu izdavanja, da na pregledu stoje.
	var sidra []Izdana
	sidrene := DnevniUlazi()
	for _, c := range CiljeviDnevnog() {
		sidrene = append(sidrene, c.Letva)
	}
	for _, l := range sidrene {
		n, ucitan := satni[l]
		if !ucitan {
			continue
		}
		if v, ima := n.ZadnjiDo(sada); ima {
			sidra = append(sidra, Izdana{Letva: l, Velicina: "vodostaj", Izdano: sada, Ciljni: sada,
				Vrijednost: v, Dolje: v, Gore: v, Model: ModelDnevni})
		}
	}
	uzvodno := uzvodnoIzdanja(satni, sada, out)
	uzvodno.upisi(izbor)
	return out, sidra, bez, izbor, kisa, uzvodno, zam.rupe
}

// opisZamjene kaže kojom je inačicom dnevni model računao umjesto glavne.
func opisZamjene(glavni, uzeta DnevniCilj) string {
	bezPorasta := glavni.PorastUlaza && !uzeta.PorastUlaza && slices.Equal(glavni.Ulazi, uzeta.Ulazi)
	if bezPorasta && slices.Equal(glavni.Slivovi, uzeta.Slivovi) {
		return "dnevni model bez porasta uzvodnih letvi, jer nekoj letvi fali dan od prije tjedan dana"
	}
	opis := "dnevni model: " + strings.Join(uzeta.Ulazi, " + ")
	if uzeta.BezOborine() {
		opis += " bez oborine"
	}
	if bezPorasta {
		opis += " i bez porasta uzvodnih letvi"
	}
	return opis + " umjesto " + strings.Join(glavni.Ulazi, " + ") + map[bool]string{true: " s oborinom", false: ""}[len(glavni.Slivovi) > 0]
}

// oborineIzdanja je kiša međuslivova oko sata izdavanja: ulaz modela (s
// modelom snijega, kad ga izvor ima) i kiša koja ide uz izdanje i prikazuje
// se, a to je oborina kakva je pala. Kad se ne da pročitati, oboje je nil.
func (o *Osvjezivac) oborineIzdanja(sada int64, unatrag, unaprijed int) (model, kisa map[string]DnevniNiz, err error) {
	if model, err = OborineOkoSada(o.Oborine, sada, unatrag, unaprijed); err != nil {
		return nil, nil, err
	}
	if o.Oborine == nil || o.Oborine.Snijeg == nil {
		return model, model, nil
	}
	if kisa, err = OborineOkoSada(o.Oborine.BezSnijega(), sada, unatrag, unaprijed); err != nil {
		return nil, nil, err
	}
	return model, kisa, nil
}

// Zapisi sprema izračunato.
func (o *Osvjezivac) Zapisi(ishod *Ishod) error {
	if ishod == nil || ishod.Preskoceno || len(ishod.Izdane) == 0 {
		return nil
	}
	if o.Iznova {
		// Ponovno izdavanje gazi staro cijelo, inače bi letva koja se više
		// ne računa zadržala staru prognozu uz novo izdanje.
		if err := ObrisiIzdanje(o.Baza, ishod.Sada); err != nil {
			return err
		}
	}
	if err := SpremiIzdane(o.Baza, ishod.Izdane); err != nil {
		return err
	}
	if err := SpremiIzbor(o.Baza, ishod.Sada, ishod.Izbor); err != nil {
		return err
	}
	if err := SpremiDnevne(o.Baza, ishod.Dnevne); err != nil {
		return err
	}
	// Uz izdanje ide zapis za kalibraciju: kojim je modelom izdano, koje su
	// tuđe prognoze tada bile u rukama, kakvu je kišu dnevni model imao i
	// što pri izdavanju nije radilo.
	v, err := SpremiZapisIzdanja(o.Baza, ZapisIzdanja{Izdano: ishod.Sada, Izbor: ishod.Izbor, Kisa: ishod.Kisa, Cvor: o.Cvor,
		Upozorenja: ishod.Upozorenja})
	if err != nil {
		return fmt.Errorf("zapis o izdanju: %w", err)
	}
	ishod.Verzija = v
	return nil
}

// kljucIznova označava krug pokrenut rukom (gumb Generiraj).
type kljucIznova struct{}

// SIznova označava da se prognoza u ovom krugu računa i kad je za taj sat već
// izdana: tko pritisne Generiraj, hoće novi račun — npr. nakon popravka koda,
// kad su očitanja ista, a prognoza nije.
func SIznova(ctx context.Context) context.Context {
	return context.WithValue(ctx, kljucIznova{}, true)
}

// TraziIznova javlja je li krug pokrenut sa SIznova.
func TraziIznova(ctx context.Context) bool {
	v, _ := ctx.Value(kljucIznova{}).(bool)
	return v
}

// OdaberiInacice bira za svaku letvu kojim putem se računa u satu sada
// (nula znači: u satu najsvježijeg očitanja). Lanac se obilazi od uzvodnih
// prema nizvodnima; za kariku se uzme prva inačica čiji je svaki ulaz ili
// svjež — očitan najviše ZaostatakVrha sati prije sada — ili već sam ima svoj
// račun, pa dolazi izračunat. Kad nijedna ne prolazi, a letva sama ima
// svježe mjerenje, ona za to izdanje postaje vrh lanca: drži se zadnjeg
// mjerenja, kao svaki vrh, umjesto da nizvodne karike ostanu bez ičega.
// Kad ni toga nema, a ulaz kasni najviše ZaostatakBezPrognoze sati, ostaje
// glavna i izdanje ga čeka. Kad kasni dulje, letva u tom izdanju nema
// prognoze: na glavnoj bi njezin zastarjeli ulaz postao vrh lanca i držao sat
// izdanja svih letvi (ZadnjiZajednicki), i na drugim rijekama.
func OdaberiInacice(inacice map[string][][]Pojas, nizovi map[Izvor]Niz, sada int64) (map[string][]Pojas, map[string]Izbor) {
	return odaberiInacice(inacice, nizovi, sada, nil, nil)
}

// odaberiInacice je OdaberiInacice uz letve kojima kvar mjerila traje do kraja
// niza (uKvaru). Vrh lanca drži njihovu vrijednost prije kvara
// (drziVrhoveUKvaru), pa karika kojoj su samo one stari ulazi ostaje na glavnoj.
// Ostali kvarovi izdanja (kvarovi) isključuju letvu kao ulaz drugima
// (ulaziUKvaru).
func odaberiInacice(inacice map[string][][]Pojas, nizovi map[Izvor]Niz, sada int64, uKvaru map[string]bool,
	kvarovi []KvarMjerila) (map[string][]Pojas, map[string]Izbor) {
	b := &biracInacica{nizovi: nizovi, sada: najnovijiSat(nizovi, sada), uKvaru: uKvaru,
		odabrano: map[string][]Pojas{}, izbor: map[string]Izbor{}}
	b.losi = ulaziUKvaru(kvarovi, b.sada)
	for _, letva := range Redom(glavneInacice(inacice)) {
		b.odaberi(letva, inacice[letva])
	}
	return b.odabrano, b.izbor
}

// biracInacica bira inačicu računa letvu po letvu, redom lanca: karika
// koja je već odabrana daje svoj račun letvama nizvodno.
type biracInacica struct {
	nizovi   map[Izvor]Niz
	sada     int64
	uKvaru   map[string]bool
	losi     map[string]KvarMjerila // ne smiju biti ulaz drugima (ulaziUKvaru)
	odabrano map[string][]Pojas
	izbor    map[string]Izbor
}

// glavneInacice su prve (glavne) inačice letvi koje ih imaju.
func glavneInacice(inacice map[string][][]Pojas) map[string][]Pojas {
	glavne := map[string][]Pojas{}
	for letva, in := range inacice {
		if len(in) > 0 {
			glavne[letva] = in[0]
		}
	}
	return glavne
}

// najnovijiSat je sada, a kad je nula, najnoviji sat svih nizova do sata
// iza sadašnjeg. Očitanje s vremenom u budućnosti (krivi sat izvora ili
// računala) ne pomiče taj sat, inače bi svi ulazi izgledali zastarjelo i
// gotovo sve letve ostale bez prognoze.
func najnovijiSat(nizovi map[Izvor]Niz, sada int64) int64 {
	if sada != 0 {
		return sada
	}
	granica := time.Now().Unix()/3600 + 1
	for _, n := range nizovi {
		if z, ima := n.ZadnjiSatDo(granica); ima && z > sada {
			sada = z
		}
	}
	return sada
}

// odaberi bira inačicu jedne letve: prvu kojoj svi ulazi prolaze, inače
// letva sama postaje vrh, ostaje na glavnoj ili u izdanju nema prognoze.
func (b *biracInacica) odaberi(letva string, in [][]Pojas) {
	uzeta := b.prvaKojaProlazi(in)
	kvar := b.kvarUlaza(in[0])
	switch {
	case uzeta > 0:
		b.odabrano[letva] = in[uzeta]
		b.izbor[letva] = Izbor{Inacica: uzeta, Opis: "rezerva: " + imenaUlaza(in[uzeta]) + " umjesto " + imenaUlaza(in[0]) + kvar}
	case uzeta == 0:
		b.odabrano[letva] = in[0]
	case b.svjez(Izvor{Letva: letva, Velicina: in[0][0].Velicina}):
		// Nijedan ulaz nije svjež ili ispravan, a letva jest: vrh lanca za
		// ovo izdanje.
		b.izbor[letva] = Izbor{Inacica: -1, Opis: "bez svježeg ulaza (" + imenaUlaza(in[0]) + "): drži se zadnje mjerenje" + kvar}
	case kvar != "":
		b.izbor[letva] = Izbor{Inacica: -1, Opis: "bez ispravnog ulaza (" + imenaUlaza(in[0]) + ") ni svježeg mjerenja na letvi: nema prognoze u ovom izdanju" + kvar}
	case b.prolazi(in[0], true), !b.zastario(in[0]):
		// Stari su samo ulazi u kvaru, a oni kao vrhovi drže vrijednost
		// prije kvara; ili ulazi kasne, ali ne više od
		// ZaostatakBezPrognoze, pa ih izdanje čeka, kao dosad.
		b.odabrano[letva] = in[0]
	default:
		b.izbor[letva] = Izbor{Inacica: -1, Opis: opisBezPodataka + imenaUlaza(in[0]) + ") ni na letvi: nema prognoze u ovom izdanju" +
			zadnjaMjerenja(b.nizovi, b.sada, letva, in[0])}
	}
}

// prvaKojaProlazi je redni broj prve inačice s ulazima koji svi prolaze, ili
// -1 kad nijedna.
func (b *biracInacica) prvaKojaProlazi(in [][]Pojas) int {
	for i, ps := range in {
		if len(ps) > 0 && len(ps[0].Ulazi) > 0 && b.prolazi(ps, false) {
			return i
		}
	}
	return -1
}

// svjez: izvor ima mjerenje najviše ZaostatakVrha sati staro.
func (b *biracInacica) svjez(iz Izvor) bool {
	z, ima := b.nizovi[iz].ZadnjiSatDo(b.sada)
	return ima && z+ZaostatakVrha >= b.sada
}

// prolazi: svaki ulaz inačice ima svoj račun ili je svjež; uz kvar može
// biti i letva u kvaru.
func (b *biracInacica) prolazi(ps []Pojas, kvar bool) bool {
	for _, u := range ps[0].Ulazi {
		if !b.imaUlaz(u, kvar) {
			return false
		}
	}
	return true
}

func (b *biracInacica) imaUlaz(u Ulaz, kvar bool) bool {
	if _, los := b.losi[u.Letva]; los {
		return false
	}
	_, racunata := b.odabrano[u.Letva]
	return racunata || b.svjez(Izvor{Letva: u.Letva, Velicina: u.Velicina}) || (kvar && b.uKvaru[u.Letva])
}

// NakonKvaraSati je koliko sati nakon zadnjeg očitanja u kvaru letva ne
// smije biti ulaz za račun druge letve (Odluke (7. 12. 2026.)). Uređaj
// zna nakon kvara još nekoliko sati javljati krive vrijednosti, pa lanac
// letvu nizvodno izračuna krivo, iako je kvar već završio.
const NakonKvaraSati = 24

// ulaziUKvaru su letve s kvarom mjerila koji je završio najviše
// NakonKvaraSati prije sada ili još traje. Kvar koji traje i čije sate
// prognoza ne uzima tu nije: vrh lanca drži vrijednost prije njega
// (drziVrhoveUKvaru). Letva tada ostaje u svom računu, ali drugima nije
// ulaz. Dijelove kvara i ručne oznake koji se nastavljaju jedan na drugi
// gleda kao jedan kvar (spojiNastavke): dio kvara prije oznake nije kvar
// koji je upravo završio.
func ulaziUKvaru(kvarovi []KvarMjerila, sada int64) map[string]KvarMjerila {
	out := map[string]KvarMjerila{}
	for _, s := range spojiNastavke(kvarovi) {
		if (s.izbacen && s.Traje) || s.Do.Unix()/3600+NakonKvaraSati < sada {
			continue
		}
		if p, ima := out[s.Letva]; !ima || s.Do.After(p.Do) {
			out[s.Letva] = s.KvarMjerila
		}
	}
	return out
}

// spojeniKvar su dijelovi kvara i ručne oznake iste letve koji se
// nastavljaju jedan na drugi: kraj je zadnjeg dijela, početak (Pocetak)
// prvog, traje kad traje ijedan dio (otvorena oznaka zna završiti prije
// zatvorene koju nastavlja), a izbačen je samo kad su izbačeni svi.
type spojeniKvar struct {
	KvarMjerila
	izbacen bool
}

// spojiNastavke spaja kvarove letve u kojima sljedeći počinje najkasnije
// sat iza kraja prethodnog (odrezi ih tako razreže oko ručne oznake).
func spojiNastavke(kvarovi []KvarMjerila) []spojeniKvar {
	redom := slices.Clone(kvarovi)
	slices.SortStableFunc(redom, func(a, b KvarMjerila) int { return cmp.Or(cmp.Compare(a.Letva, b.Letva), a.Od.Compare(b.Od)) })
	var out []spojeniKvar
	for _, k := range redom {
		n := len(out)
		if n == 0 || out[n-1].Letva != k.Letva || k.Od.After(out[n-1].Do.Add(time.Hour)) {
			out = append(out, spojeniKvar{KvarMjerila: k, izbacen: k.Izbacen()})
			continue
		}
		out[n-1] = out[n-1].uz(k)
	}
	return out
}

// uz je spojeni kvar s dijelom k koji ga nastavlja.
func (s spojeniKvar) uz(k KvarMjerila) spojeniKvar {
	pocetak, traje := s.Pocetak(), s.Traje || k.Traje
	if k.Do.After(s.Do) {
		s.KvarMjerila = k
	}
	if pocetak.Before(s.Pocetak()) {
		s.Izvorni = pocetak
	}
	s.Traje = traje
	s.izbacen = s.izbacen && k.Izbacen()
	return s
}

// kvarUlaza je nastavak opisa izbora kad je neki ulaz glavne inačice u
// kvaru: „; Siga: kvar mjernog uređaja do 5. 12. u 10 h, ne ulazi u račun
// drugih letvi”. Prazno kad nijedan nije.
func (b *biracInacica) kvarUlaza(ps []Pojas) string {
	var s []string
	for _, u := range ps[0].Ulazi {
		if k, los := b.losi[u.Letva]; los {
			kad := "do " + satOpisa(k.Do.Unix()/3600)
			if k.Traje {
				kad = "od " + satOpisa(k.Pocetak().Unix()/3600)
			}
			s = append(s, u.Letva+": kvar mjernog uređaja "+kad)
		}
	}
	if len(s) == 0 {
		return ""
	}
	return "; " + strings.Join(s, ", ") + ", ne ulazi u račun drugih letvi"
}

// zastario: neki ulaz bez svog računa nema mjerenja dulje od
// ZaostatakBezPrognoze (ni jednog), a nije u kvaru koji traje.
func (b *biracInacica) zastario(ps []Pojas) bool {
	for _, u := range ps[0].Ulazi {
		if _, racunata := b.odabrano[u.Letva]; racunata || b.uKvaru[u.Letva] {
			continue
		}
		z, ima := b.nizovi[Izvor{Letva: u.Letva, Velicina: u.Velicina}].ZadnjiSatDo(b.sada)
		if !ima || z+ZaostatakBezPrognoze < b.sada {
			return true
		}
	}
	return false
}

// zadnjaMjerenja je nastavak opisa letve bez prognoze: kad su ulazi i sama
// letva zadnji put izmjereni, šiframa, npr. „; zadnje mjerenje: gornja
// 4. 12. u 22 h, donja 4. 12. u 20 h”. Letva bez ijednog mjerenja piše
// „nema”, a protok uz šifru nosi „(protok)”.
func zadnjaMjerenja(nizovi map[Izvor]Niz, sada int64, letva string, ps []Pojas) string {
	var s []string
	dodaj := func(iz Izvor) {
		ime := iz.Letva
		if iz.Velicina != "vodostaj" {
			// vodostaj može biti svjež dok protok stoji
			ime += " (" + iz.Velicina + ")"
		}
		if z, ima := nizovi[iz].ZadnjiSatDo(sada); ima {
			s = append(s, ime+" "+satOpisa(z))
		} else {
			s = append(s, ime+" nema")
		}
	}
	for _, u := range ps[0].Ulazi {
		dodaj(Izvor{Letva: u.Letva, Velicina: u.Velicina})
	}
	dodaj(Izvor{Letva: letva, Velicina: ps[0].Velicina})
	return "; zadnje mjerenje: " + strings.Join(s, ", ")
}

// opisBezPodataka je početak opisa izbora letve koja u izdanju nema
// prognoze jer joj ni ulaz ni ona sama nemaju svježih podataka.
const opisBezPodataka = "bez svježih podataka ni na ulazu ("

// NemaPrognoze kaže zašto letva u ovom izdanju nema prognoze, ili nil kad je
// ima. Uz letve čiji račun nije dao nijedan sat (BezPrognoze) to su i letve
// koje izdanje nije ni računalo, jer im ulaz kasni dulje od
// ZaostatakBezPrognoze.
func (i *Ishod) NemaPrognoze(letva string) error {
	if err := i.BezPrognoze[letva]; err != nil {
		return err
	}
	if iz, ima := i.Izbor[letva]; ima && iz.Inacica < 0 && strings.HasPrefix(iz.Opis, opisBezPodataka) {
		return errors.New(iz.Opis)
	}
	return nil
}

func imenaUlaza(ps []Pojas) string {
	if len(ps) == 0 {
		return ""
	}
	var s []string
	for _, u := range ps[0].Ulazi {
		s = append(s, u.Letva)
	}
	return strings.Join(s, " + ")
}

// TrebaniIzvori nabraja sve letve koje račun dira, i posebno one koje nemaju
// svoj račun — vrhove lanca, o kojima ovisi dokle prognoza seže.
func TrebaniIzvori(pojasi map[string][]Pojas) (svi, vrhovi map[Izvor]bool) {
	svi = map[Izvor]bool{}
	vrhovi = map[Izvor]bool{}
	for letva, ps := range pojasi {
		for _, p := range ps {
			svi[Izvor{Letva: letva, Velicina: p.Velicina}] = true
			for _, u := range p.Ulazi {
				iz := Izvor{Letva: u.Letva, Velicina: u.Velicina}
				svi[iz] = true
				if len(pojasi[u.Letva]) == 0 {
					vrhovi[iz] = true
				}
			}
		}
	}
	return svi, vrhovi
}

// ZaostatakVrha je koliko sati vrh lanca smije kasniti za ostalima, a da se
// prognoza ipak izda za sat najsvježijih. U satima koji mu nedostaju drži se
// njegova zadnja vrijednost, kao i za sate poslije izdavanja. Izdati prognozu
// ranije, za sat kad je i on javio, ne bi dalo ništa više od te iste
// vrijednosti — a izgubilo bi zadnja mjerenja svih ostalih letvi.
const ZaostatakVrha = 3

// ZaostatakBezPrognoze je koliko sati ulaz karike smije kasniti, kad ni
// karika ni njezin ulaz nisu svježi, a da izdanje ipak čeka (ZaostatakVrha
// i ZadnjiZajednicki). Preko toga karika u izdanju nema prognoze, da njezin
// stari ulaz ne drži sat izdanja svih letvi. Satne vrijednosti s javnih
// stranica znaju kasniti i 4–6 sati; 12 sati je pola dana bez ijednog
// mjerenja (Odluke (5. 12. 2026.), glavni agent).
const ZaostatakBezPrognoze = 12

// ZadnjiZajednicki je sat za koji se prognoza izdaje: zadnji do sadašnjeg
// sata (zaokruženog na puni sat kao očitanja, satOcitanja) koji imaju sve
// ulazne letve, s tim da vrh smije kasniti do ZaostatakVrha. Očitanja u
// budućnosti ne pomiču sat izdanja. Uzeti kasniji značilo bi računati iz
// onoga čega još nema.
func ZadnjiZajednicki(nizovi map[Izvor]Niz, vrhovi map[Izvor]bool, sada time.Time) (int64, bool) {
	do := satOcitanja(sada.Unix())
	var najkasniji, granica int64
	prvi := true
	for iz := range vrhovi {
		z, ima := nizovi[iz].ZadnjiSatDo(do)
		if !ima {
			return 0, false
		}
		if prvi || z > najkasniji {
			najkasniji = z
		}
		if prvi || z+ZaostatakVrha < granica {
			granica = z + ZaostatakVrha
		}
		prvi = false
	}
	return min(najkasniji, granica), !prvi
}

// ucitajNiz čita satni niz iz očitanja. Protok se uzima kako je izmjeren, a
// gdje ga nema računa se iz krivulje — Terezino Polje šalje samo centimetre, a
// model mu traži kubike. Sate koji letvi nedostaju popuni letva s druge obale
// (Zamjenske), a dulje rupe susjedi (Rekonstrukcije), prije preračuna u protok.
func (o *Osvjezivac) ucitajNiz(ctx context.Context, iz Izvor, od time.Time) (Niz, error) {
	return o.ucitajNizZ(ctx, iz, od, true)
}

// ucitajIzmjereni čita samo ono što je letva sama izmjerila, bez sati s druge
// obale — za mjerenje koje se pokazuje kao mjerenje.
func (o *Osvjezivac) ucitajIzmjereni(ctx context.Context, iz Izvor, od time.Time) (Niz, error) {
	return o.ucitajNizZ(ctx, iz, od, false)
}

func (o *Osvjezivac) ucitajNizZ(ctx context.Context, iz Izvor, od time.Time, zamjena bool) (Niz, error) {
	var krivulje []models.HQKrivulja
	if iz.Velicina == "protok" {
		var err error
		if krivulje, err = o.ucitajKrivulje(ctx, iz.Letva); err != nil {
			return Niz{}, err
		}
	}
	sirovo, err := o.ucitajSirovo(ctx, iz.Letva, od)
	if err != nil {
		return Niz{}, err
	}
	if zamjena {
		o.popuniRupe(ctx, iz.Letva, sirovo, od)
	}
	vrijednosti := map[int64]float64{}
	for sat, s := range sirovo {
		if v, ima := uVelicini(iz.Velicina, s.cm, s.q, krivulje, time.Unix(sat*3600, 0).UTC()); ima {
			vrijednosti[sat] = v
		}
	}
	return NoviNiz(vrijednosti), nil
}

// sirovoOcitanje je očitanje letve svedeno na puni sat, kako je u evidenciji.
type sirovoOcitanje struct {
	cm    sql.NullInt64
	q     sql.NullFloat64
	rucno bool // upisao ga je čovjek; filtar skoka ga ne dira
	// kad je sekunda u kojoj je očitanje izmjereno, a ne sat na koji je
	// svedeno; nula kad je sat popunjen
	kad int64
	// istisnuto je ručno očitanje istog sata, kad je sat pripao uređaju jer
	// je bliže punom satu. U račun ulazi tek kad se uređaj iz tog sata
	// izbaci (izbaciUredjaj).
	istisnuto istisnutoRucno
	// rucnoKad je sekunda ručnog vodostaja iz tog sata, svojeg ili
	// istisnutog; nula kad ga nema. Ručno u pola sata stoji u dva sata.
	rucnoKad int64
	// umjestoUredjaja: sat je ručnom pripao tek kad je uređaj izbačen
	umjestoUredjaja bool
	// neSlazeSe: ručno očitanje iz tog sata ne slaže se s uređajem, a od
	// njega ili od kasnijeg takvog uređaj čeka (oznaciNeslaganje)
	neSlazeSe bool
}

// izmjeren javlja da se sat ne popunjava s druge obale ni iz susjeda. Ručni
// protok bez vodostaja iz sata izbačenog uređaja nije dovoljan: bez uređaja
// bi taj sat bio rupa, pa se vodostaj i dalje računa.
func (s sirovoOcitanje) izmjeren() bool {
	return s.cm.Valid || s.q.Valid && !s.umjestoUredjaja
}

// upisiCm upisuje popunjeni vodostaj u sat letve; protok izmjeren u tom
// satu ostaje.
func upisiCm(letva map[int64]sirovoOcitanje, sat, cm int64) {
	letva[sat] = sirovoOcitanje{cm: sql.NullInt64{Int64: cm, Valid: true}, q: letva[sat].q}
}

// istisnutoRucno su vrijednosti ručnog očitanja iz sata koji je pripao
// uređaju; bez ijedne kad ručnog u tom satu nema.
type istisnutoRucno struct {
	cm sql.NullInt64
	q  sql.NullFloat64
}

// izbaciUredjaj miče iz sata očitanje uređaja. Sat tada pripada ručnom
// očitanju kad ga u tom satu ima, a inače ostaje bez vrijednosti.
func izbaciUredjaj(sati map[int64]sirovoOcitanje, sat int64) {
	if r := sati[sat].istisnuto; r.cm.Valid || r.q.Valid {
		sati[sat] = sirovoOcitanje{cm: r.cm, q: r.q, rucno: true, rucnoKad: sati[sat].rucnoKad, umjestoUredjaja: true}
		return
	}
	delete(sati, sat)
}

// ucitajSirovo čita očitanja letve po satima, bez lažnih skokova
// (bezSkokova) i bez sati kvara mjerila koji potvrđuje susjed
// (bezZaglavljenih).
func (o *Osvjezivac) ucitajSirovo(ctx context.Context, letva string, od time.Time) (map[int64]sirovoOcitanje, error) {
	sati, err := o.citajSate(ctx, letva, od, time.Time{})
	if sati == nil {
		return nil, err
	}
	o.bezSkokova(ctx, letva, sati)
	o.bezZaglavljenih(ctx, letva, sati)
	return sati, err
}

// citajSate čita očitanja letve od od po satima, kako su u evidenciji; kad
// je do zadan, samo do njega. Kad čitanje stane na pola, vraća pročitano uz
// grešku, a kad ne krene, nil. Ručno očitanje ulazi samo s onim što smije u
// račun (procitajOcitanje). Kad od njega ostane samo izmjereni protok, ulazi
// samo u sat bez ijednog drugog očitanja, da ne istisne vodostaj tog sata.
// Ručno iz sata koji je pripao uređaju ostaje uz njega (istisnuto), za
// slučaj da se uređaj iz tog sata poslije izbaci.
// Očitanja idu redom upisa, pa od dva u istom trenutku sat dobije prije
// upisano, kao u izvozu (Sito.ProsijOcitanja), i kad je jedno stiglo
// razmjenom.
func (o *Osvjezivac) citajSate(ctx context.Context, letva string, od, do time.Time) (map[int64]sirovoOcitanje, error) {
	upit := `SELECT o.measured_at, o.level_cm, o.flow_m3s, o.source = ?,
			o.quality, o.vrsta_biljeske, o.flow_method, o.flow_note
		FROM readings o JOIN stations s ON s.id = o.station_id
		WHERE s.code = ? AND o.measured_at >= ?`
	args := []any{models.ReadingSourceManual, letva, od}
	if !do.IsZero() {
		upit += ` AND o.measured_at <= ?`
		args = append(args, do)
	}
	upit += ` ORDER BY o.created_at, o.rowid`
	r, err := o.Ocitanja.QueryContext(ctx, upit, args...)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	sati := noviSatiOcitanja()
	for r.Next() {
		t, s, bezVodostaja, err := procitajOcitanje(r)
		if err != nil {
			return nil, err
		}
		sati.dodaj(t, s, bezVodostaja)
	}
	return sati.vrijednosti(), r.Err()
}

// ocitanjaPoSatu su očitanja po satima i, odvojeno, sama ručna s vodostajem
// te ručna samo s izmjerenim protokom.
type ocitanjaPoSatu struct{ sati, rucna, samoProtok poSatu[sirovoOcitanje] }

// noviSatiOcitanja su prazna očitanja po satima.
func noviSatiOcitanja() ocitanjaPoSatu {
	return ocitanjaPoSatu{noviPoSatu[sirovoOcitanje](), noviPoSatu[sirovoOcitanje](), noviPoSatu[sirovoOcitanje]()}
}

// dodaj svede očitanje na puni sat isto kao namještanje iz arhive (poSatu);
// očitanje bez ijedne vrijednosti preskoči. Ručno samo s protokom ide
// odvojeno i kad je bliže punom satu, da ne istisne ručni vodostaj istog sata.
func (p ocitanjaPoSatu) dodaj(t time.Time, s sirovoOcitanje, bezVodostaja bool) {
	s.kad = t.Unix()
	switch {
	case !s.cm.Valid && !s.q.Valid:
	case bezVodostaja:
		p.samoProtok.dodaj(t.Unix(), s)
	default:
		p.sati.dodaj(t.Unix(), s)
		if s.rucno {
			p.rucnaZa(s).dodaj(t.Unix(), s)
		}
	}
}

// rucnaZa bira kamo ide ručno očitanje s: s vodostajem ili samo s protokom.
func (p ocitanjaPoSatu) rucnaZa(s sirovoOcitanje) poSatu[sirovoOcitanje] {
	if s.cm.Valid {
		return p.rucna
	}
	return p.samoProtok
}

// vrijednosti su očitanja po satima; ručni protok bez vodostaja samo u
// satu bez ijednog drugog očitanja. Uz očitanje uređaja stoji ručno koje je
// u tom satu istisnulo.
func (p ocitanjaPoSatu) vrijednosti() map[int64]sirovoOcitanje {
	sati, rucna := p.sati.vrijednosti, p.rucna.vrijednosti
	for sat, r := range p.samoProtok.vrijednosti {
		if _, ima := rucna[sat]; !ima {
			rucna[sat] = r
		}
	}
	for sat, r := range rucna {
		s, ima := sati[sat]
		switch {
		case !ima:
			sati[sat] = r
		case !s.rucno:
			s.istisnuto = istisnutoRucno{cm: r.cm, q: r.q}
			sati[sat] = s
		}
	}
	for sat, kad := range p.rucna.kad {
		s := sati[sat]
		s.rucnoKad = kad
		sati[sat] = s
	}
	return sati
}

// procitajOcitanje čita jedan redak upita citajSate. Ručnom očitanju čiji
// vodostaj ne smije u račun (models.RucnoZaRacun) odbaci vodostaj i protok
// izračunat iz njega, a ručnom čija kvaliteta nije na popisu pouzdanih
// (sumnjivo, preračunato, nepoznato) sve (Odluke (19. 12. 2026.)).
// bezVodostaja javlja da je od takvog očitanja ostao samo izmjereni protok.
func procitajOcitanje(r *sql.Rows) (time.Time, sirovoOcitanje, bool, error) {
	// Stupac je DATETIME, pa ga upravljač sam pretvara u vrijeme; čitan
	// kao tekst dolazi u drugom zapisu nego što u bazi stoji.
	var t time.Time
	var s sirovoOcitanje
	var kvaliteta, vrsta, metoda, biljeska string
	if err := r.Scan(&t, &s.cm, &s.q, &s.rucno, &kvaliteta, &vrsta, &metoda, &biljeska); err != nil {
		return t, s, false, err
	}
	s, bezVodostaja := ocistiRucno(s, kvaliteta, vrsta, metoda, biljeska)
	return t, s, bezVodostaja, nil
}

// ocistiRucno primijeni na očitanje pravilo za ručno iz procitajOcitanje:
// vodostaj koji ne smije u račun odbaci s protokom iz krivulje, a ručno
// nepouzdane kvalitete odbaci cijelo. bezVodostaja javlja da je od ručnog
// ostao samo izmjereni protok.
func ocistiRucno(s sirovoOcitanje, kvaliteta, vrsta, metoda, biljeska string) (o sirovoOcitanje, bezVodostaja bool) {
	if !s.rucno || models.RucnoUlazi(kvaliteta, vrsta, vodostajIliNil(s.cm)) {
		return s, false
	}
	s.cm = sql.NullInt64{}
	if !models.KvalitetaRucnogPouzdana(kvaliteta) || models.ProtokIzNaseKrivulje(metoda, biljeska) {
		s.q = sql.NullFloat64{}
	}
	return s, s.q.Valid
}

// vodostajIliNil je vodostaj iz baze; nil kad ga nema.
func vodostajIliNil(cm sql.NullInt64) *int {
	if !cm.Valid {
		return nil
	}
	v := int(cm.Int64)
	return &v
}

func uVelicini(velicina string, cm sql.NullInt64, q sql.NullFloat64,
	krivulje []models.HQKrivulja, kad time.Time) (float64, bool) {
	if velicina == "vodostaj" || velicina == "kota" {
		if !cm.Valid {
			return 0, false
		}
		return float64(cm.Int64), true
	}
	return protokUVelicini(cm, q, KrivuljaZa(krivulje, kad))
}

// protokUVelicini uzima izmjereni protok, a kad ga nema ili je to nula
// koju izvor upiše ispod svoje krivulje (nulaIspodKrivulje), računa ga iz
// vodostaja krivuljom k.
func protokUVelicini(cm sql.NullInt64, q sql.NullFloat64, k *models.HQKrivulja) (float64, bool) {
	if q.Valid && !nulaIspodKrivulje(cm, q, k) {
		return q.Float64, true
	}
	if !cm.Valid || k == nil {
		return 0, false
	}
	v, _, ok := k.ProtokProsiren(int(cm.Int64))
	return v, ok
}

// nulaIspodKrivulje: protok 0 (ili manji) uz vodostaj na kojem krivulja
// kaže da rijeka teče nije protok. HidroView ga tako upiše kad vodostaj
// padne ispod njegove krivulje (Belišće, 9.–11. 11. 2026.).
func nulaIspodKrivulje(cm sql.NullInt64, q sql.NullFloat64, k *models.HQKrivulja) bool {
	return q.Float64 <= 0 && cm.Valid && k != nil && k.NulaNijeProtok(int(cm.Int64))
}

// KrivuljaZa bira krivulju koja vrijedi u zadanom trenutku.
//
// Dan valjanosti krivulje je zagrebački dan, kao i na stranicama: prognoza je
// dosad dan računala po UTC-u, pa je u prvom satu dana kad počinje nova
// krivulja (ljeti u prva dva sata) uzimala prethodnu. Na Donjem Miholjcu od
// 2017. to su bile tri satne vrijednosti (mjereno 13. 10. 2026.).
func KrivuljaZa(krivulje []models.HQKrivulja, kad time.Time) *models.HQKrivulja {
	return models.KrivuljaUTrenutku(krivulje, kad)
}

// protokKrozKrivulju dodaje dnevnim vrijednostima letve protok kroz njezinu
// krivulju, kao i satna prognoza u drugoj veličini: granice idu kroz
// krivulju, jer je ona rastuća. Granica koja iz krivulje ispadne ne briše
// protok (rasponKrozKrivulju). Bez krivulje za taj dan protoka nema.
func (o *Osvjezivac) protokKrozKrivulju(ctx context.Context, letva string, d []DnevnaIzdana) {
	if len(d) == 0 {
		return
	}
	krivulje := o.krivuljeZaPretvorbu(ctx, letva, "protok")
	if len(krivulje) == 0 {
		return
	}
	for i := range d {
		k := KrivuljaZa(krivulje, time.Unix(d[i].Ciljni*3600, 0).UTC())
		if k == nil {
			continue
		}
		q, _, ok := pretvori(k, "protok", d[i].Vrijednost)
		if !ok {
			continue
		}
		qd, qg, _ := rasponKrozKrivulju(k, "protok", q, d[i].Dolje, d[i].Gore)
		d[i].Q, d[i].QDolje, d[i].QGore, d[i].ImaQ = q, qd, qg, true
	}
}

// krivuljeZaPretvorbu čita krivulje protoka letve za pretvorbu prognoze u
// veličinu ciljna; grešku čitanja zapisuje u dnevnik programa i u upozorenja
// izdanja, a kad krivulje stvarno nema vraća nil bez upozorenja.
func (o *Osvjezivac) krivuljeZaPretvorbu(ctx context.Context, letva, ciljna string) []models.HQKrivulja {
	krivulje, err := o.ucitajKrivulje(ctx, letva)
	if err != nil {
		zabiljeziGreskuKrivulje(ctx, letva, ciljna, err)
		return nil
	}
	return krivulje
}

func (o *Osvjezivac) ucitajKrivulje(ctx context.Context, letva string) ([]models.HQKrivulja, error) {
	if o.Arhiva == nil {
		return nil, nil
	}
	return KrivuljeIzArhive(ctx, o.Arhiva, letva)
}

// zaglavljaKrivuljaArhive čita razdoblja krivulja letve, bez odsječaka.
func zaglavljaKrivuljaArhive(ctx context.Context, arhiva *sql.DB, letva string) ([]models.HQKrivulja, error) {
	r, err := arhiva.QueryContext(ctx, `SELECT id, vrijedi_od, vrijedi_do FROM hq_krivulje
		WHERE letva = ? ORDER BY vrijedi_od DESC`, letva)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []models.HQKrivulja
	for r.Next() {
		var k models.HQKrivulja
		if err := r.Scan(&k.ID, &k.VrijediOd, &k.VrijediDo); err != nil {
			return nil, err
		}
		k.Letva = letva
		out = append(out, k)
	}
	return out, r.Err()
}

// KrivuljeIzArhive čita krivulje protoka letve iz arhive, najnovija prva.
func KrivuljeIzArhive(ctx context.Context, arhiva *sql.DB, letva string) ([]models.HQKrivulja, error) {
	out, err := zaglavljaKrivuljaArhive(ctx, arhiva, letva)
	if err != nil {
		return nil, err
	}
	for i := range out {
		odsjecci, err := odsjecciKrivuljeArhive(ctx, arhiva, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Odsjecci = odsjecci
	}
	return out, nil
}

// odsjecciKrivuljeArhive čita odsječke jedne H-Q krivulje iz arhive.
func odsjecciKrivuljeArhive(ctx context.Context, arhiva *sql.DB, krivuljaID int64) ([]models.HQOdsjecak, error) {
	s, err := arhiva.QueryContext(ctx, `SELECT od_cm, do_cm, oblik, p1, p2, p3, p4
		FROM hq_odsjecci WHERE krivulja = ? ORDER BY od_cm`, krivuljaID)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	var out []models.HQOdsjecak
	for s.Next() {
		var x models.HQOdsjecak
		if err := s.Scan(&x.OdCm, &x.DoCm, &x.Oblik, &x.P1, &x.P2, &x.P3, &x.P4); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, s.Err()
}

// sidraVrhova zapisuje zadnju izmjerenu vrijednost letvi koje nemaju svoj
// račun. To nije prognoza nego sidro: jedan jedini sat, onaj izdavanja, da se
// zna odakle val ulazi.
func (o *Osvjezivac) sidraVrhova(ctx context.Context, nizovi map[Izvor]Niz, vrhovi map[Izvor]bool, sada int64) []Izdana {
	var out []Izdana
	for iz := range vrhovi {
		v, ima := sidroVrha(nizovi[iz], sada)
		if !ima {
			continue
		}
		i := Izdana{Letva: iz.Letva, Velicina: iz.Velicina, Izdano: sada, Ciljni: sada,
			Vrijednost: v, Dolje: v, Gore: v, Model: o.Model}
		out = append(out, i)
		out = append(out, o.uDrugojVelicini(ctx, []Izdana{i})...)
	}
	return out
}

// sidroVrha je vrijednost vrha u satu izdanja. Vrh smije kasniti do ZaostatakVrha;
// tada stoji njegovo zadnje mjerenje, inače bi s pregleda nestao baš vrh koji vodi
// lanac.
func sidroVrha(n Niz, sada int64) (float64, bool) {
	v, ima := n.U(sada)
	if !ima {
		if z, imaZ := n.ZadnjiSatDo(sada); imaZ && sada-z <= ZaostatakVrha {
			v, ima = n.U(z)
		}
	}
	return v, ima
}

// sidraDrugih zapisuje mjerenje vrha lanca u onoj veličini u kojoj se ne
// računa. Ne prolazi kroz krivulju — mjereno je, pa ga nema smisla računati.
func sidraDrugih(druge map[Izvor]Niz, sada int64) []Izdana {
	var out []Izdana
	for iz, n := range druge {
		v, ima := n.U(sada)
		if !ima {
			continue
		}
		out = append(out, Izdana{Letva: iz.Letva, Velicina: iz.Velicina,
			Izdano: sada, Ciljni: sada, Vrijednost: v, Dolje: v, Gore: v})
	}
	return out
}

// uDrugojVelicini pretvara prognozu krivuljom: protok u vodostaj i obrnuto.
// Granice raspona idu kroz krivulju jednako kao i sama vrijednost — krivulja
// je rastuća, pa granica od 68 % ostaje granica od 68 %. Množenje nagibom bi
// pri maloj vodi, gdje je krivulja najzakrivljenija, dalo krivu širinu.
// Granicu koja iz krivulje ispadne određuje rasponKrozKrivulju.
func (o *Osvjezivac) uDrugojVelicini(ctx context.Context, izdane []Izdana) []Izdana {
	if len(izdane) == 0 {
		return nil
	}
	ciljna := "vodostaj"
	if izdane[0].Velicina == "vodostaj" {
		ciljna = "protok"
	}
	krivulje := o.krivuljeZaPretvorbu(ctx, izdane[0].Letva, ciljna)
	if len(krivulje) == 0 {
		return nil
	}
	out := make([]Izdana, 0, len(izdane))
	for _, i := range izdane {
		k := KrivuljaZa(krivulje, time.Unix(i.Ciljni*3600, 0).UTC())
		if k == nil {
			continue
		}
		v, izvanV, ok := pretvori(k, ciljna, i.Vrijednost)
		if !ok {
			continue
		}
		d, g, izvanR := rasponKrozKrivulju(k, ciljna, v, i.Dolje, i.Gore)
		n := i
		n.Velicina, n.Vrijednost, n.Dolje, n.Gore = ciljna, v, d, g
		n.Racunata = true
		n.Izvan = izvanV || izvanR
		out = append(out, n)
	}
	return out
}

// rasponKrozKrivulju vodi granice raspona kroz krivulju, oko vrijednosti v
// koja je kroz nju već prošla.
//
// Granica koja padne preko produljenja krivulje ne smije stisnuti raspon na
// vrijednost: raspon bi tada tvrdio da je prognoza sigurna upravo ondje gdje
// se krivulja nagađa. Zato granica dobiva istu udaljenost od vrijednosti kao
// ona druga, koja je prošla, a nikad nije bliže od kraja krivulje, jer je
// prava granica još dalje od njega. Pri maloj vodi svaki centimetar niže
// nosi manje vode nego onaj iznad, pa je ovako zrcaljen donji rub protoka
// niži od pravoga: raspon ispadne širi, a ne uži.
//
// Ne prođe li nijedna granica, raspona nema: obje stoje na vrijednosti.
// Protok ne ide ispod nule. Treće što se vraća javlja da je granica izašla
// iz umjerenog dijela krivulje ili iz nje cijele.
func rasponKrozKrivulju(k *models.HQKrivulja, ciljna string, v, dolje, gore float64) (float64, float64, bool) {
	krajD, krajG, _ := k.RasponProduljenja()
	d, izvanD, pravaD := granicaKrozKrivulju(k, ciljna, dolje, krajD)
	g, izvanG, pravaG := granicaKrozKrivulju(k, ciljna, gore, krajG)
	switch {
	case !pravaD && !pravaG:
		d, g = v, v
	case !pravaD:
		d = math.Min(d, v-(g-v))
	case !pravaG:
		g = math.Max(g, v+(v-d))
	}
	if ciljna == "protok" {
		d = math.Max(d, 0)
	}
	return d, g, izvanD || izvanG
}

// granicaKrozKrivulju vodi jednu granicu raspona kroz krivulju. Vraća
// granicu, je li izvan umjerenog dijela krivulje i je li stvarno prošla. Kad
// nije, vraća ono što krivulja daje na kraju produljenja s te strane (kraj,
// u cm), uz oznaku izvan.
func granicaKrozKrivulju(k *models.HQKrivulja, ciljna string, granica float64, kraj int) (float64, bool, bool) {
	if ciljna == "vodostaj" {
		// Obrat ne pada preko kraja krivulje nego na njemu stane. Je li
		// stao, vidi se po tome ide li krivulja od njega još centimetar dalje
		// na obje strane; kraj se tako ne pogađa brojem nego čita iz nje.
		cm, izvan, ok := k.Vodostaj(granica)
		if !ok {
			return float64(kraj), true, false
		}
		_, _, nize := k.ProtokProsiren(cm - 1)
		_, _, vise := k.ProtokProsiren(cm + 1)
		return float64(cm), izvan, nize && vise
	}
	if q, izvan, ok := k.ProtokProsiren(int(math.Round(granica))); ok {
		return q, izvan, true
	}
	if q, _, ok := k.ProtokProsiren(kraj); ok {
		return q, true, false
	}
	return 0, true, false
}

// donjiRubProtoka podiže donji rub raspona protoka na nulu. Raspon je iste
// širine pri maloj vodi kao i pri većoj, pa oko male vode zna pasti ispod
// nule, a protoka ondje nema — ne daje ga ni produljena krivulja
// (ProtokProsiren). Sama vrijednost se ne dira.
func donjiRubProtoka(izdane []Izdana) {
	for i := range izdane {
		if izdane[i].Velicina == "protok" && izdane[i].Dolje < 0 && izdane[i].Vrijednost >= 0 {
			izdane[i].Dolje = 0
		}
	}
}

// Pretvori vodi jednu vrijednost kroz krivulju u traženu veličinu (vodostaj
// ili protok); izvan javlja da je krivulja produljena preko mjerenog.
func Pretvori(k *models.HQKrivulja, ciljna string, v float64) (vrijednost float64, izvan, ok bool) {
	return pretvori(k, ciljna, v)
}

// pretvori vodi jednu vrijednost kroz krivulju u traženu veličinu.
// UProtok preračuna vodostaj i granice raspona u protok krivuljom, istim
// pravilom kao satni lanac; ok je false kad vrijednost ne prođe krivulju.
func UProtok(k *models.HQKrivulja, v, dolje, gore float64) (q, qd, qg float64, ok bool) {
	q, _, ok = pretvori(k, "protok", v)
	if !ok {
		return 0, 0, 0, false
	}
	qd, qg, _ = rasponKrozKrivulju(k, "protok", q, dolje, gore)
	return q, qd, qg, true
}

func pretvori(k *models.HQKrivulja, ciljna string, v float64) (float64, bool, bool) {
	if ciljna == "vodostaj" {
		cm, izvan, ok := k.Vodostaj(v)
		return float64(cm), izvan, ok
	}
	q, izvan, ok := k.ProtokProsiren(int(math.Round(v)))
	return q, izvan, ok
}

// ispravakNaDosegu vraća zapisani promašaj za doseg. Sat izdavanja (doseg 0)
// je mjerenje i nema ispravka, pa prognoza kreće točno od izmjerenog.
func ispravakNaDosegu(promasaji map[int]Promasaj, doseg int64) (Promasaj, bool) {
	if doseg == 0 {
		return Promasaj{}, false
	}
	p, ima := promasaji[int(doseg)]
	return p, ima
}
