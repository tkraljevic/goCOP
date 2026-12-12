package prognoza

// Provjera unatrag: prognoza se pušta po arhivi i mjeri koliko je
// promašila. Uz svaki promašaj stoji i promašaj postojanosti — prognoze da se
// ništa neće promijeniti. Zapisani promašaji daju živoj prognozi ispravak i
// raspon, pa je ovo dio pripreme modela, ne samo dijagnostika. Stajalo je u
// naredbi provjeri-prognozu; ovdje je da isti postupak radi i aplikacija.

import (
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"time"
)

// DoseziProvjere su vremena za koja se promašaj ispisuje u tablici.
var DoseziProvjere = []int{6, 12, 24, 48, 72}

// OpcijeProvjere su postavke jedne provjere unatrag.
type OpcijeProvjere struct {
	Od, Do   time.Time
	Korak    int       // sati između dva izdanja
	Najdalje int       // dokle se mjeri, u satima; letve iz DosegLanca do svog dosega
	Zapisi   bool      // zapiši izmjerene promašaje u bazu prognoza
	Glacenje int       // sati na svaku stranu pri glačanju ispravka; 0 isključuje
	Ispravi  bool      // primijeni zapisane pomake i raspone, kao živa prognoza
	Udjeli   []float64 // uz tablicu ispiši polovinu raspona za zadane udjele
	CSV      io.Writer // svaki par prognoza–mjerenje na dosezima iz tablice
	Dnevnik  io.Writer
	// Mjera, kad nije nil, primi promašaj prognoze i promašaj bez modela po
	// letvi i dosegu, za sve što se i zapisuje.
	Mjera MjereProvjere
}

// MjeraProvjere je promašaj prognoze i promašaj bez modela na jednom dosegu,
// oboje istom mjerom: korijen srednjeg kvadrata promašaja, bez ispravka pomakom
// i bez glačanja. Bez modela znači da se drži mjerenje iz sata izdavanja.
type MjeraProvjere struct {
	Promasaj   float64
	BezModela  float64
	Slucaja    int
	SlucajaBez int // izdanja u kojima je mjerenje u satu izdavanja postojalo
}

// MjereProvjere su mjere po letvi i veličini, pa po dosegu u satima.
type MjereProvjere map[Izvor]map[int]MjeraProvjere

func (m MjereProvjere) zabiljezi(iz Izvor, doseg int, z *zbrojProvjere) {
	if m == nil {
		return
	}
	if m[iz] == nil {
		m[iz] = map[int]MjeraProvjere{}
	}
	m[iz][doseg] = MjeraProvjere{Promasaj: z.rms(), BezModela: z.rmsP(), Slucaja: z.n, SlucajaBez: z.np}
}

// ZadaneOpcijeProvjere su postavke s kojima se promašaji zapisuju za živu
// prognozu.
func ZadaneOpcijeProvjere() OpcijeProvjere {
	return OpcijeProvjere{Od: time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC), Do: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC),
		Korak: 12, Najdalje: 96, Glacenje: 6}
}

// ProvjeriUnatrag pušta prognozu po arhivi od Od do Do i ispiše promašaje; s
// Zapisi ih upiše u bazu prognoza i vrati koliko ih je zapisano. CSV koji se
// nije dao zapisati do kraja vraća grešku, a promašaji se svejedno upišu.
func ProvjeriUnatrag(arhiva, baza *sql.DB, o OpcijeProvjere) (zapisano int, err error) {
	w := o.Dnevnik
	if w == nil {
		w = io.Discard
	}
	if o.Korak <= 0 {
		return 0, fmt.Errorf("korak mora biti barem 1 sat")
	}
	inacice, err := sveNamjesteno(baza)
	if err != nil {
		return 0, err
	}
	// pojasi su glavne inačice (za veličine i popis letvi); ulazi se čitaju
	// za sve inačice, a za svako izdanje bira se kao uživo.
	pojasi := map[string][]Pojas{}
	svePojase := map[string][]Pojas{}
	for letva, in := range inacice {
		if len(in) > 0 {
			pojasi[letva] = in[0]
		}
		for _, ps := range in {
			svePojase[letva] = append(svePojase[letva], ps...)
		}
	}
	// Zapisani promašaji smiju se primijeniti samo na razdoblju na kojem nisu
	// mjereni; inače se provjerava sam sebe i svaka brojka izlazi bolja.
	zapisani := map[Izvor]map[int]Promasaj{}
	if o.Ispravi {
		if zapisani, err = Promasaji(baza); err != nil {
			return 0, err
		}
	}

	// Modeli ispuštanja elektrana: vrh lanca u provjeri dobiva istu budućnost
	// kao uživo, iz nizova koji u sam lanac ne ulaze.
	operateri, err := UcitajOperatere(baza)
	if err != nil {
		return 0, err
	}
	potrebni := trebaniProvjere(svePojase)
	for _, iz := range OperaterIzvori(operateri) {
		potrebni[iz] = true
	}
	nizovi := map[Izvor]Niz{}
	for iz := range potrebni {
		v, err := NizIzArhive(arhiva, iz.Letva, iz.Velicina)
		if err != nil {
			return 0, err
		}
		nizovi[iz] = NoviNiz(v)
	}

	csvW := noviCSVProvjere(o.CSV)
	defer csvW.zakljuci(&err)
	uDosezima := map[int]bool{}
	for _, d := range DoseziProvjere {
		uDosezima[d] = true
	}
	promasaji := map[string]map[int]*zbrojProvjere{}
	izdanja := 0
	for t := o.Od.Unix() / 3600; t <= o.Do.Unix()/3600; t += int64(o.Korak) {
		// Izdanje se ne smije osloniti na ono što tek dolazi: ulaz vidi samo
		// očitanja do svojeg sata, pa ni rupu u satu izdavanja ne premošćuje
		// kasnijim očitanjem. Uživo kasnijih očitanja ni nema; NovoRacunalo i
		// BuducnostOperatera nizove režu i sami, pa obje strane računaju isto.
		ulaz := odrezaniDo(nizovi, t)
		odabrani, izbor := OdaberiInacice(inacice, ulaz, t)
		r := NovoRacunalo(odabrani, ulaz, t)
		_, vrhovi := TrebaniIzvori(odabrani)
		for iz, n := range BuducnostOperatera(operateri, ulaz, t) {
			if vrhovi[iz] {
				r.PostaviBuducnostVrha(iz, n)
			}
		}
		imalo := false
		for letva, ps := range pojasi {
			// Letva čiji se lanac izdaje dalje (DosegLanca) mjeri se do kraja
			// lanca, kao uživo; inače iza zadanog dosega ne bi imala ispravka, a
			// raspon bi na tom satu naglo pao na raspon pojasa.
			izdane, err := prognozaGlavnog(r, izbor, letva, max(o.Najdalje, DosegLanca[letva]))
			if err != nil || len(izdane) == 0 {
				continue
			}
			imalo = true
			iz := Izvor{Letva: letva, Velicina: ps[0].Velicina}
			// Postojanost je ono što se u satu izdavanja znalo, a ne
			// vrijednost premošćena kasnijim očitanjem.
			sada, imaSad := ulaz[iz].U(t)
			for _, i := range izdane {
				if p, ima := ispravakNaDosegu(zapisani[iz], i.Ciljni-t); ima {
					// Isto što radi živa prognoza: pomak se oduzme, a raspon
					// je zapisani — pa „u rasponu” mjeri baš njega. Sat
					// izdavanja je mjerenje i ne ispravlja se.
					i.Vrijednost -= p.Pomak
					i.Dolje, i.Gore = i.Vrijednost-p.Rasap, i.Vrijednost+p.Rasap
				}
				stvarno, ima := nizovi[iz].U(i.Ciljni)
				if !ima {
					continue
				}
				d := int(i.Ciljni - t)
				if promasaji[letva] == nil {
					promasaji[letva] = map[int]*zbrojProvjere{}
				}
				if promasaji[letva][d] == nil {
					promasaji[letva][d] = &zbrojProvjere{}
				}
				z := promasaji[letva][d]
				z.dodaj(i.Vrijednost-stvarno, i.Raspon())
				if imaSad {
					z.dodajPostojanost(sada - stvarno)
				}
				if csvW != nil && uDosezima[d] {
					post := ""
					if imaSad {
						post = strconv.FormatFloat(math.Round(sada*10)/10, 'f', -1, 64)
					}
					csvW.redak([]string{
						time.Unix(t*3600, 0).UTC().Format("2006-01-02 15:04"), letva, iz.Velicina,
						time.Unix(i.Ciljni*3600, 0).UTC().Format("2006-01-02 15:04"), strconv.Itoa(d),
						strconv.FormatFloat(math.Round(i.Vrijednost*10)/10, 'f', -1, 64),
						strconv.FormatFloat(math.Round(i.Dolje*10)/10, 'f', -1, 64),
						strconv.FormatFloat(math.Round(i.Gore*10)/10, 'f', -1, 64),
						strconv.FormatFloat(math.Round(stvarno*10)/10, 'f', -1, 64), post,
					})
				}
			}
		}
		if imalo {
			izdanja++
		}
	}

	fmt.Fprintf(w, "provjera od %s do %s, izdanja svakih %d h — %d izdanja\n\n",
		o.Od.Format("2006-01-02"), o.Do.Format("2006-01-02"), o.Korak, izdanja)
	fmt.Fprintf(w, "%-16s %5s %8s %9s %9s %9s %7s\n",
		"letva", "doseg", "slučaja", "pomak", "promašaj", "postojanost", "u rasponu")
	for _, letva := range poredaneProvjere(promasaji) {
		vel := pojasi[letva][0].Velicina
		for _, d := range DoseziProvjere {
			z := promasaji[letva][d]
			if z == nil || z.n == 0 {
				continue
			}
			bolje := ""
			if z.np > 0 {
				if z.rms() < z.rmsP() {
					bolje = fmt.Sprintf("  %.0f%% bolje", 100*(1-z.rms()/z.rmsP()))
				} else {
					bolje = "  LOŠIJE"
				}
			}
			fmt.Fprintf(w, "%-16s %4d h %8d %8.1f %8.1f %10.1f %6.0f %%%s\n",
				letva, d, z.n, z.pomak(), z.rms(), z.rmsP(), 100*z.uRasponu(), bolje)
		}
		fmt.Fprintf(w, "%-16s %s\n", "", jedinicaVelicine(vel))
	}

	if len(o.Udjeli) > 0 {
		udjeli := o.Udjeli
		fmt.Fprintf(w, "\npolovina raspona po udjelu (brojanjem), i koliko je šira od one za %.0f %%\n", 100*UdioURasponu)
		fmt.Fprintf(w, "%-16s %5s", "letva", "doseg")
		for _, u := range udjeli {
			fmt.Fprintf(w, " %13s", fmt.Sprintf("%.0f %%", 100*u))
		}
		fmt.Fprintln(w)
		for _, letva := range poredaneProvjere(promasaji) {
			for _, d := range DoseziProvjere {
				z := promasaji[letva][d]
				if z == nil || z.n < 100 {
					continue
				}
				osnova := z.odstupanjeUdio(UdioURasponu)
				fmt.Fprintf(w, "%-16s %4d h", letva, d)
				for _, u := range udjeli {
					r := z.odstupanjeUdio(u)
					fmt.Fprintf(w, " %7.1f ×%4.2f", r, r/osnova)
				}
				fmt.Fprintln(w)
			}
		}
	}

	if !o.Zapisi {
		fmt.Fprintf(w, "\nništa nije zapisano; -zapisi upisuje promašaje u bazu prognoza\n")
		return 0, nil
	}
	var upis []Promasaj
	for letva, po := range promasaji {
		for d, z := range po {
			if z.n < 100 {
				continue // premalo slučaja da bi brojka išta značila
			}
			o.Mjera.zabiljezi(Izvor{Letva: letva, Velicina: pojasi[letva][0].Velicina}, d, z)
			upis = append(upis, Promasaj{
				Letva: letva, Velicina: pojasi[letva][0].Velicina, DosegH: d,
				Pomak: z.pomak(), Rasap: z.odstupanje(),
				Postojanost: z.rmsP(), Slucaja: z.n,
			})
		}
	}
	upis = zagladiPromasaje(upis, o.Glacenje)
	kad := fmt.Sprintf("%s..%s, svakih %d h, poluvijek %.0f h",
		o.Od.Format("2006-01-02"), o.Do.Format("2006-01-02"), o.Korak, PoluvijekIspravka)
	if err := SpremiPromasaje(baza, upis, kad); err != nil {
		return 0, err
	}
	fmt.Fprintf(w, "\nzapisano %d izmjerenih promašaja\n", len(upis))
	return len(upis), nil
}

// csvProvjere je CSV provjere unatrag: svaki par prognoza–mjerenje na
// dosezima iz tablice. csv.Writer grešku pisanja pamti i vraća je iz Error
// nakon Flush, pa se ona ne gleda po retku nego jednom, na kraju.
type csvProvjere struct {
	w   *csv.Writer
	bom error // BOM ide mimo csv.Writera
}

// noviCSVProvjere počinje CSV BOM-om i zaglavljem; bez pisača CSV-a nema
// (nil).
func noviCSVProvjere(out io.Writer) *csvProvjere {
	if out == nil {
		return nil
	}
	c := &csvProvjere{w: csv.NewWriter(out)}
	c.w.Comma = ';'
	_, c.bom = io.WriteString(out, "\ufeff")
	c.redak([]string{"izdano_utc", "letva", "velicina", "ciljni_utc", "doseg_h", "prognoza", "dolje", "gore", "izmjereno", "postojanost"})
	return c
}

func (c *csvProvjere) redak(r []string) {
	_ = c.w.Write(r) // greška ostaje u csv.Writeru, javlja je zakljuci
}

// zakljuci ispiše ostatak CSV-a i u err stavi prvu grešku pisanja, ako
// provjera nije već vratila svoju.
func (c *csvProvjere) zakljuci(err *error) {
	if c == nil {
		return
	}
	c.w.Flush()
	if e := errors.Join(c.bom, c.w.Error()); e != nil && *err == nil {
		*err = fmt.Errorf("CSV provjere unatrag nije zapisan do kraja: %w", e)
	}
}

// prognozaGlavnog je prognoza letve u izdanju kad je računa glavni ulaz.
// Letva koju u tom izdanju računa rezerva, ili koja bez svježeg ulaza drži
// zadnje mjerenje, ne daje ništa: živa prognoza promašaje oduzima samo
// glavnom računu, pa se samo na njemu i mjere — inače bi promašaji rezerve
// ušli u pomak i rasap glavnog. Odluke (8. 10. 2026.), pitanje 16.
func prognozaGlavnog(r *Racunalo, izbor map[string]Izbor, letva string, najdalje int) ([]Izdana, error) {
	if izbor[letva].Inacica != 0 {
		return nil, nil
	}
	return r.Prognoziraj(letva, najdalje, "provjera")
}

// zagladiPromasaje izravnava ispravak po dosegu. Izmjereni pomak zna skočiti između
// dva susjedna sata — na Belišću s 25,7 na 48,8 cm — jer lanac na tom dosegu
// prestaje imati izmjeren ulaz za jednu kariku i prelazi na prognoziran, pa
// pogreška naraste stubom. Stuba vrijedi za prosjek mnogih izdanja, ali jedan
// niz ne smije po njoj skakati: rijeka ne zna da je nama ponestalo mjerenja.
// Sat izdavanja (doseg 0) je mjerenje, a ne prognoza: ne gladi se i ne ulazi
// u prosjek susjednih dosega, inače bi prognoza krenula pored izmjerenog.
func zagladiPromasaje(p []Promasaj, sirina int) []Promasaj {
	if sirina <= 0 {
		return p
	}
	po := map[string]map[int]Promasaj{}
	for _, x := range p {
		if po[x.Letva] == nil {
			po[x.Letva] = map[int]Promasaj{}
		}
		po[x.Letva][x.DosegH] = x
	}
	out := make([]Promasaj, 0, len(p))
	for _, x := range p {
		if x.DosegH == 0 {
			out = append(out, x)
			continue
		}
		var zbirP, zbirR float64
		n := 0
		for d := max(1, x.DosegH-sirina); d <= x.DosegH+sirina; d++ {
			s, ima := po[x.Letva][d]
			if !ima {
				continue
			}
			zbirP += s.Pomak
			zbirR += s.Rasap
			n++
		}
		x.Pomak = zbirP / float64(n)
		x.Rasap = zbirR / float64(n)
		out = append(out, x)
	}
	return out
}

type zbrojProvjere struct {
	n, np, uRasp int
	zbir, kvad   float64
	kvadP        float64
	promasaji    []float64 // svi, da se raspon dobije brojanjem a ne pretpostavkom
}

func (z *zbrojProvjere) dodaj(promasaj, raspon float64) {
	z.n++
	z.zbir += promasaj
	z.kvad += promasaj * promasaj
	z.promasaji = append(z.promasaji, promasaj)
	if raspon > 0 && math.Abs(promasaj) <= raspon {
		z.uRasp++
	}
}

func (z *zbrojProvjere) dodajPostojanost(p float64) { z.np++; z.kvadP += p * p }

func (z *zbrojProvjere) pomak() float64 { return z.zbir / float64(z.n) }

// odstupanje je raspon unutar kojeg promašaj ostane u UdioURasponu slučajeva,
// mjeren brojanjem. Standardno odstupanje bi tu vrijedilo samo kad bi promašaji
// bili normalno raspoređeni, a nisu — velike vode ostavljaju dug rep. Ovako
// tvrdnja "ostaje unutar raspona u 68 % slučajeva" vrijedi po izgradnji, kao
// izmjerena činjenica, a ne kao pretpostavka.
func (z *zbrojProvjere) odstupanje() float64 { return z.odstupanjeUdio(UdioURasponu) }

// odstupanjeUdio je polovina raspona u kojoj ostane zadani udio promašaja.
func (z *zbrojProvjere) odstupanjeUdio(udio float64) float64 {
	if len(z.promasaji) == 0 {
		return 0
	}
	m := z.pomak()
	odmaci := make([]float64, len(z.promasaji))
	for i, p := range z.promasaji {
		odmaci[i] = math.Abs(p - m)
	}
	sort.Float64s(odmaci)
	i := int(float64(len(odmaci)) * udio)
	if i >= len(odmaci) {
		i = len(odmaci) - 1
	}
	return odmaci[i]
}
func (z *zbrojProvjere) rms() float64 { return math.Sqrt(z.kvad / float64(z.n)) }
func (z *zbrojProvjere) rmsP() float64 {
	if z.np == 0 {
		return 0
	}
	return math.Sqrt(z.kvadP / float64(z.np))
}
func (z *zbrojProvjere) uRasponu() float64 { return float64(z.uRasp) / float64(z.n) }

func trebaniProvjere(pojasi map[string][]Pojas) map[Izvor]bool {
	svi := map[Izvor]bool{}
	for letva, ps := range pojasi {
		for _, p := range ps {
			svi[Izvor{Letva: letva, Velicina: p.Velicina}] = true
			for _, u := range p.Ulazi {
				svi[Izvor{Letva: u.Letva, Velicina: u.Velicina}] = true
			}
		}
	}
	return svi
}

func poredaneProvjere(m map[string]map[int]*zbrojProvjere) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
