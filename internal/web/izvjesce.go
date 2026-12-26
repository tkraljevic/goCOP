package web

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/docx"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/service"
)

// Izvješće o letvi: sve što program o njoj zna i sve što je iz njezina niza
// izračunao, u dokumentu koji se dalje uređuje rukom. Ne zamjenjuje stranicu
// nego joj daje oblik koji se prilaže i potpisuje.
//
// Grafova nema. Za sliku bi trebao pretvarač SVG-a u rastersku sliku, a to je
// vanjska ovisnost radi ukrasa; brojke koje graf pokazuje ionako stoje u
// tablicama ispod, i ondje se mogu prepisati.

// IzvjesceLetve su podaci od kojih se izvješće sastavlja. Isti su oni koje
// prikazuje kartica letve — izvješće ništa ne računa iznova, da se dokument i
// stranica ne mogu razići.
type IzvjesceLetve struct {
	Station     models.Station
	Sastavio    string
	Kad         time.Time
	PragoviKote []PragKota
	PragoviQ    []PragProtok
	Krivulje    []models.HQKrivulja
	Nizovi      []models.HidroNiz // izvorni nizovi, radi ograda uz njih
	Profili     []models.ProfilKorita
	Profil      *models.ProfilKorita
	Crtez       *KoritoCrtez
	Sazetak     []models.SazetakVelicine
	Spojevi     []models.SpojDoseg
	Zadnji      *models.HidroTocka
	ZadnjiIzvor string
	Valovi      []models.Val
	ValoviZbroj []models.ZbrojStupnja
	ValoviNiz   models.RazdobljeNiza
	Sections    []models.Section
	Episodes    []models.DefenseEpisode
	Karta       *KartaSlika // položaj letve kao slika; nil kad pločice nisu dostupne

	// Zaglavlje je memorandum centra iz kojeg dokument izlazi. Prazno kad
	// program ne zna kojem sektoru letva pripada; dokument tada nastaje bez
	// memoranduma, kao i dosad.
	Zaglavlje docx.Zaglavlje

	// Dio kaže koju stranicu izvješće preslikava. Dokument nosi ono što je na
	// toj stranici i ništa više: tko ga sastavlja s kartice, prilaže podatke o
	// letvi; tko s historijata, prilaže što se dogodilo.
	Dio string

	// Očitanja s operativne stranice: ono što su ljudi upisali u odabranom
	// razdoblju. Cijelo razdoblje, ne samo prikazana stranica.
	Ocitanja      []models.Reading
	OcitanjaOpis  string // koje je razdoblje odabrano, npr. „zadnjih 30 dana"
	OcitanjaFazne []models.PragObrane
	// KvarOcitanja je slučaj kvara mjernog uređaja očitanja, kao na stranici
	// letve (kvarNaStranici); prazno bez kvara
	KvarOcitanja map[uuid.UUID]service.StanjeOcitanja
	// TraziKvar: program sam traži kvar mjernog uređaja ove letve (nije
	// izuzeta, a računalo ima prepoznavanje kvara)
	TraziKvar bool
}

// stadijOcitanja je stupac „Stadij obrane”: naziv stadija, u B i C s
// dodatkom („Redovna obrana · nije potvrđeno”); prazno ispod praga i za
// vrijednost uređaja pod ručnom oznakom kvara.
func (iz IzvjesceLetve) stadijOcitanja(o models.Reading) string {
	if !o.Phase.InForce() {
		return ""
	}
	if k, ima := iz.KvarOcitanja[o.ID]; ima && k.Dodatak() != "" {
		return o.Phase.Label() + " · " + k.Dodatak()
	}
	return o.Phase.Label()
}

// napomenaOcitanja je stupac „Napomena”: napomena očitanja, a uz vrijednost
// uređaja pod ručnom oznakom kvara i „mjerni uređaj je u kvaru”.
func (iz IzvjesceLetve) napomenaOcitanja(o models.Reading) string {
	k, ima := iz.KvarOcitanja[o.ID]
	if !ima || k.Slucaj != service.KvarOznacen {
		return o.Note
	}
	if n := strings.TrimSpace(o.Note); n != "" {
		return k.Razlog + " · " + n
	}
	return k.Razlog
}

// napomenaExcela je stupac „Napomena” u Excelu: kao napomenaOcitanja, a uz
// vrijednost uređaja koja nije potvrđena (B) ili provjerena (C) i kratki
// razlog. U C samo uz stadij, jer „nije provjereno” govori o njemu; u B
// uvijek, jer uređaj koji stoji prenisko može skrivati visoku vodu.
func (iz IzvjesceLetve) napomenaExcela(o models.Reading) string {
	k := iz.KvarOcitanja[o.ID]
	switch {
	case k.Slucaj == service.KvarNepotvrden, k.Slucaj == service.KvarNeprovjeren && o.Phase.InForce():
		return strings.TrimSuffix(k.Razlog+" · "+strings.TrimSpace(o.Note), " · ")
	}
	return iz.napomenaOcitanja(o)
}

const (
	izvjesceKartica    = "kartica"
	izvjesceHistorijat = "historijat"
	izvjesceOcitanja   = "ocitanja"
)

// valovaUIzvjescu je koliko se najviših valova ispisuje poimence. Batinin niz
// ima 693 vala; svi bi dali tablicu od dvadesetak stranica koju nitko ne čita,
// a zbroj iznad nje ionako govori o svima.
const valovaUIzvjescu = 25

// napomenaStarihKvara je rečenica ispod tablice očitanja kad u njoj ima
// očitanja starijih od plato.NajdaljeUnatrag: za njih program kvar
// mjernog uređaja sam ne traži, a ručna oznaka vrijedi. Prazno inače, i
// kad program kvar ove letve ne traži ni za novija očitanja.
func (iz IzvjesceLetve) napomenaStarihKvara() string {
	if !iz.TraziKvar {
		return ""
	}
	granica := iz.Kad.Add(-plato.NajdaljeUnatrag)
	for _, o := range iz.Ocitanja {
		if o.MeasuredAt.Before(granica) {
			return fmt.Sprintf("Za očitanja starija od %d dana program ne traži sam kvar mjernog uređaja. "+
				"Ručna oznaka kvara vrijedi i za njih.", int(plato.NajdaljeUnatrag.Hours()/24))
		}
	}
	return ""
}

// napomenaAkoIma dodaje napomenu s u dokument; prazno ništa.
func napomenaAkoIma(d *docx.Dokument, s string) {
	if s != "" {
		d.Napomena(s)
	}
}

// Sastavi gradi dokument.
func (iz IzvjesceLetve) Sastavi() *docx.Dokument {
	st := iz.Station
	naslov := "Izvješće o letvi " + st.Name
	switch iz.Dio {
	case izvjesceHistorijat:
		naslov = "Historijat letve " + st.Name
	case izvjesceOcitanja:
		naslov = "Očitanja letve " + st.Name
	}
	d := docx.Novi(naslov, iz.Sastavio, iz.Kad)
	d.PostaviZaglavlje(iz.Zaglavlje)

	// Jedan naslov, ne dva: drugi red je bio zaseban naslov i lomio se od
	// prvoga kao da su dva dokumenta.
	glava := "Letva " + st.Name
	switch iz.Dio {
	case izvjesceHistorijat:
		glava += " — historijat"
	case izvjesceOcitanja:
		glava += " — očitanja"
	}
	d.Naslov(glava)
	pod := []string{}
	if st.HasWatercourse() {
		pod = append(pod, st.Watercourse)
	}
	if st.Stationing != "" {
		pod = append(pod, st.Stationing)
	}
	d.Podnaslov(strings.Join(pod, " · "))

	iz.osnovno(d)
	if iz.Dio == izvjesceHistorijat {
		iz.povratni(d)
		iz.promjeneKote(d)
		iz.niz(d)
		iz.ogradeUzNizove(d)
		iz.krivuljeProtoka(d)
		iz.valoviObrane(d)
		iz.proglaseneObrane(d)
	} else if iz.Dio == izvjesceOcitanja {
		iz.ocitanjaPoglavlje(d)
	} else {
		iz.pragovi(d)
		iz.kotaNule(d)
		iz.ekstremi(d)
		iz.polozaj(d)
		iz.napomena(d)
	}
	iz.podrijetloPodataka(d)
	return d
}

func (iz IzvjesceLetve) osnovno(d *docx.Dokument) {
	st := iz.Station
	d.Poglavlje("Osnovni podaci")
	d.Par("Naziv", st.Name)
	d.Par("Šifra", st.Code)
	if st.HasWatercourse() {
		v := st.Watercourse
		if p := st.PodrijetloVodotoka(); p != "" {
			v += " (" + p + ")"
		}
		d.Par("Vodotok", v)
	}
	d.Par("Stacionaža", st.Stationing)
	d.Par("Vodno područje", st.WaterArea)
	if st.ImaKoordinate() {
		d.Par("Položaj", fmt.Sprintf("%s (%s, %s)", st.KoordinateHR(),
			brojHRd(st.Latitude, 6), brojHRd(st.Longitude, 6)))
	}
	if len(iz.Sections) > 0 {
		var k []string
		for _, s := range iz.Sections {
			k = append(k, s.Code)
		}
		d.Par("Mjerodavna za dionice", strings.Join(k, ", "))
	}
	if st.NeedsReview {
		d.Napomena("Podaci ove letve nisu u cijelosti potvrđeni: " + st.ReviewNote)
	}
}

func (iz IzvjesceLetve) kotaNule(d *docx.Dokument) {
	st := iz.Station
	if !st.ImaKotuNule() {
		return
	}
	d.Poglavlje("Kota nule vodomjera")
	for _, k := range st.Kote(0) {
		d.Par("Kota nule — "+k.Sustav, brojHRf(k.Kota, 3)+" m")
	}
	if r := st.RazlikaVisinskihSustava(); r != 0 {
		d.Par("Razlika visinskih sustava", brojHRf(r, 3)+" m")
	}
	d.Par("Izvor kote", st.ZeroDatumSource)
	d.Par("Način", st.ZeroDatumMethod)
	if st.ZeroDatumSurveyDate != "" {
		d.Par("Izmjereno", datumHR(st.ZeroDatumSurveyDate))
	}
	if st.ZeroDatumDocumentDate != "" {
		d.Par("Elaborat", datumHR(st.ZeroDatumDocumentDate))
	}

}

// promjeneKote je poglavlje historijata: kartica prikazuje samo kotu koja
// danas vrijedi, a povijest promjena stoji ondje gdje se čita.
func (iz IzvjesceLetve) promjeneKote(d *docx.Dokument) {
	var redci [][]string
	for _, c := range iz.Station.ZeroDatumHistory {
		od := "od početka mjerenja"
		if c.ValidFrom != "" {
			od = datumHR(c.ValidFrom)
		}
		redci = append(redci, []string{od, brojHRd(c.Datum, 3) + " m", c.System, c.Note})
	}
	if len(redci) == 0 {
		return
	}
	d.Poglavlje("Promjene kote nule")
	d.Tablica([]string{"Vrijedi od", "Kota nule", "Sustav", "Napomena"}, redci)
	d.Napomena("Vodostaji u bazi svedeni su na zadnju kotu i ne preračunavaju se. " +
		"Povijest služi da se zna što je koja starija evidencija mjerila.")
}

// polozaj je karta s označenom letvom. Slika se slaže iz istog izvora pločica
// koji koristi i kartica; bez mreže je nema, pa se ispisuju samo koordinate —
// dokument se zbog karte ne odbija sastaviti.
func (iz IzvjesceLetve) polozaj(d *docx.Dokument) {
	st := iz.Station
	if !st.ImaKoordinate() {
		return
	}
	d.Poglavlje("Položaj letve")
	d.Par("Koordinate", st.KoordinateHR())
	d.Par("Decimalno", brojHRd(st.Latitude, 6)+", "+brojHRd(st.Longitude, 6))
	if iz.Karta == nil {
		d.Napomena("Karta nije priložena: pločice podloge nisu bile dostupne pri sastavljanju.")
		return
	}
	d.Slika(iz.Karta.PNG, iz.Karta.Sirina, iz.Karta.Visina, "Položaj letve "+st.Name+" na karti")
	if iz.Karta.Zasluge != "" {
		d.Napomena(iz.Karta.Zasluge)
	}
}

// napomena je slobodni zapis uz letvu; stoji na kartici, pa i u njezinu izvješću.
func (iz IzvjesceLetve) napomena(d *docx.Dokument) {
	if strings.TrimSpace(iz.Station.Notes) == "" {
		return
	}
	d.Poglavlje("Napomena")
	d.Odlomak(iz.Station.Notes)
}

// proglaseneObrane su obrane koje je netko doista proglasio — za razliku od
// valova, koji su izračun iz vodostaja.
func (iz IzvjesceLetve) proglaseneObrane(d *docx.Dokument) {
	if len(iz.Episodes) == 0 {
		return
	}
	d.Poglavlje("Obrane vođene po ovoj letvi")
	d.Odlomak("Obrane koje je netko doista proglasio. Ista letva mjerodavna je za više dionica, " +
		"a obrana se proglašava po dionici, pa u istom valu svaka može biti na svom stadiju.")
	var redci [][]string
	for _, e := range iz.Episodes {
		do := "traje"
		if e.EndedAt != nil {
			do = e.EndedAt.In(models.Zagreb).Format("2.1.2006. 15:04")
		}
		redci = append(redci, []string{
			e.SectionCode,
			e.StartedAt.In(models.Zagreb).Format("2.1.2006. 15:04"),
			do,
			fmt.Sprintf("%d %s", e.Days(), models.UzBrojHR(e.Days(), "dan", "dana", "dana")),
			e.PeakLabel(),
			e.Phase.Label(),
		})
	}
	d.Tablica([]string{"Dionica", "Od", "Do", "Trajanje", "Vrh", "Najviši stadij"}, redci)
}

func (iz IzvjesceLetve) pragovi(d *docx.Dokument) {
	if len(iz.PragoviKote) == 0 {
		return
	}
	d.Poglavlje("Pragovi obrane od poplava")
	// Protok stoji uz svoj prag, spojen po centimetrima još u rukovatelju —
	// izvješće ga ne traži po nazivu stupnja, jer je naziv tekst za prikaz.
	glave := []string{"Stadij", "Vodostaj", "Kota vodne plohe"}
	imaQ := imaProtok(iz.PragoviKote)
	if imaQ {
		glave = append(glave, "Protok po krivulji")
	}
	var redci [][]string
	for _, p := range iz.PragoviKote {
		var k []string
		for _, v := range p.Kote {
			k = append(k, brojHRf(v.Kota, 2)+" m "+v.Sustav)
		}
		r := []string{p.Naziv, brojHR(p.Cm) + " cm", strings.Join(k, "\n")}
		if imaQ {
			q := "—"
			if p.Q != nil {
				q = brojProtoka(*p.Q) + " m³/s"
			}
			r = append(r, q)
		}
		redci = append(redci, r)
	}
	d.Tablica(glave, redci)
	d.Napomena("Prag je propisana granica pri kojoj se poduzimaju mjere obrane. " +
		"Protok je preračunat službenom krivuljom DHMZ-a koja je vrijedila u trenutku očitanja.")
}

func (iz IzvjesceLetve) ekstremi(d *docx.Dokument) {
	st := iz.Station
	if len(st.Extremes) == 0 {
		return
	}
	d.Poglavlje("Zabilježeni ekstremi")
	var redci [][]string
	for _, e := range st.Extremes {
		vrsta := "najniži"
		if e.Kind == models.ExtremeMax {
			vrsta = "najviši"
		}
		datum := "—"
		if e.OnDate != "" {
			datum = datumHR(e.OnDate)
		}
		podrijetlo := "izmjereno"
		if !e.IsMeasured() {
			podrijetlo = models.QualityLabel(e.Quality)
		}
		opis := e.Source
		if e.Method != "" {
			opis += " — " + e.Method
		}
		if e.Note != "" {
			opis += "\n" + e.Note
		}
		redci = append(redci, []string{vrsta, e.Label(), datum, podrijetlo, opis})
	}
	d.Tablica([]string{"Vrsta", "Vodostaj", "Datum", "Podrijetlo", "Izvor i način"}, redci)
	d.Napomena("Vrijednost koja nije izmjerena na ovoj letvi ne ulazi u pragove " +
		"ni u izračun stadija obrane.")
}

func (iz IzvjesceLetve) povratni(d *docx.Dokument) {
	pv := iz.Station.PovratniVodostaji()
	if len(pv) == 0 {
		return
	}
	d.Poglavlje("Povratni vodostaji")
	var redci [][]string
	for _, p := range pv {
		raspon := "—"
		if p.ImaRaspon() {
			raspon = p.RasponLabel()
		}
		redci = append(redci, []string{p.GodineLabel(), p.Label(), raspon, p.SansaLabel()})
	}
	d.Tablica([]string{"Jednom u", "Vodostaj", "Raspon", "Izgled u godini"}, redci)

	prvi := pv[0]
	d.Par("Metoda", prvi.Method)
	d.Par("Niz", prvi.Series)
	d.Par("Izračunao", prvi.Source)
	if prvi.ComputedOn != "" {
		d.Par("Izračunato", datumHR(prvi.ComputedOn))
	}
	if prvi.Note != "" {
		d.Napomena(prvi.Note)
	}
	d.Napomena("Procjena iz niza, ne mjerenje i ne propis. „Jednom u 100 godina“ znači " +
		"1 % izgleda svake pojedine godine, a ne da se neće ponoviti prije isteka stoljeća — " +
		"dvije takve vode mogu doći uzastopce.")
}

func (iz IzvjesceLetve) niz(d *docx.Dokument) {
	if len(iz.Sazetak) == 0 && len(iz.Spojevi) == 0 {
		return
	}
	d.Poglavlje("Niz mjerenja")
	var redci [][]string
	for _, s := range iz.Sazetak {
		redci = append(redci, []string{
			models.NazivVelicine(s.Velicina),
			datumHR(s.Od) + " – " + datumHR(s.Do),
			brojHR(s.Zapisa),
			vrijednostSazetka(s, s.Srednjak),
			vrijednostSazetka(s, s.Min) + " (" + datumHR(s.MinNa) + ")",
			vrijednostSazetka(s, s.Max) + " (" + datumHR(s.MaxNa) + ")",
		})
	}
	d.Tablica([]string{"Veličina", "Razdoblje", "Zapisa", "Srednjak", "Najmanje", "Najviše"}, redci)

	var izvori [][]string
	for _, s := range iz.Spojevi {
		var d1 []string
		for _, dio := range s.Dijelovi {
			d1 = append(d1, fmt.Sprintf("%s %s", dio.Izvor, dio.UdioHR(s.Zapisa)))
		}
		izvori = append(izvori, []string{
			models.NazivVelicine(s.Velicina), s.Korak,
			datumHR(s.Od) + " – " + datumHR(s.Do), brojHR(s.Zapisa), strings.Join(d1, ", "),
		})
	}
	if len(izvori) > 0 {
		d.Odjeljak("Odakle podaci dolaze")
		d.Tablica([]string{"Veličina", "Korak", "Razdoblje", "Zapisa", "Izvori"}, izvori)
	}
	if iz.Zadnji != nil {
		d.Par("Zadnje očitanje", fmt.Sprintf("%s cm, %s, %s",
			brojHRf(iz.Zadnji.Vrijednost, 0), iz.Zadnji.Kad.In(models.Zagreb).Format("2.1.2006. 15:04"),
			models.NazivIzvora(iz.ZadnjiIzvor)))
	}
}

func (iz IzvjesceLetve) valoviObrane(d *docx.Dokument) {
	if len(iz.ValoviZbroj) == 0 {
		return
	}
	d.Poglavlje("Valovi obrane u nizu")
	d.Odlomak("Kada bi po vodostaju počelo i završilo koje stanje i koliko bi trajalo, " +
		"izračunato iz cijelog niza mjerenja — ne iz proglašenih obrana. Odgovara na pitanje " +
		"što bi po vodi bilo, a ne što je odlučeno.")

	var zbroj [][]string
	for _, z := range iz.ValoviZbroj {
		valova := "—"
		if z.Valova > 0 {
			valova = brojHR(z.Valova)
		}
		najdulje := z.NajduljeHR()
		if z.Valova > 0 {
			najdulje += fmt.Sprintf(" (%d.)", z.NajduljiKad.Year())
		}
		zbroj = append(zbroj, []string{
			z.Stupanj.Label(), fmt.Sprintf("%+d cm", z.PragCm), valova,
			z.UkupnoHR(), z.UkupnoIznadHR() + " (" + z.UdioHR(iz.ValoviNiz.Trajanje()) + ")", najdulje,
		})
	}
	d.Odjeljak("Zbroj za cijeli niz")
	d.Tablica([]string{"Stanje", "Prag", "Valova", "Ukupno u stanju", "Ukupno iznad praga", "Najdulje u jednom valu"}, zbroj)
	if iz.ValoviNiz.Ima() {
		d.Napomena(fmt.Sprintf("Računato na %s mjerenja od %d. do %d. "+
			"„U stanju“ se broji kao u obrascu obrane — stanja se ne preklapaju, pa dok traje "+
			"redovna obrana pripremno stanje ne teče, a kad se redovna prekine pripremno se "+
			"nastavlja. „Iznad praga“ broji sve vrijeme iznad te kote, uključujući i više stadije.",
			brojHR(iz.ValoviNiz.Zapisa), iz.ValoviNiz.Od.Year(), iz.ValoviNiz.Do.Year()))
	}

	najvisi := najvisiValovi(iz.Valovi, valovaUIzvjescu)
	if len(najvisi) == 0 {
		return
	}
	glave := []string{"Val", "Vrh", "Najviši stadij"}
	for _, z := range iz.ValoviZbroj {
		glave = append(glave, z.Stupanj.Label())
	}
	var redci [][]string
	for _, v := range najvisi {
		r := []string{v.PoceloHR() + "\ndo " + v.ZavrsiloHR(),
			v.VrhLabel() + "\n" + v.VrhKadHR(), v.NajviseDosegnuto().Label()}
		redci = append(redci, append(r, celijeStupnjevaVala(v, iz.ValoviZbroj)...))
	}
	d.Odjeljak(fmt.Sprintf("Najviši valovi (%d)", len(najvisi)))
	d.Tablica(glave, redci)
	d.Napomena("Prijelaz praga se traži pravocrtno između dva mjerenja, pa i dnevni niz daje " +
		"trajanje točnije od dana. Pad ispod pripremnog stanja kraći od tri dana ne prekida val.")
}

// celijeStupnjevaVala daje po jednu ćeliju za svaki stupanj iz zbroja: koliko
// bi val bio u tom stanju te kada bi ono po vodostaju počelo i završilo, kao
// na stranici. Stupanj koji val nije dosegnuo dobiva crticu.
func celijeStupnjevaVala(v models.Val, zbroj []models.ZbrojStupnja) []string {
	celije := make([]string, 0, len(zbroj))
	for _, z := range zbroj {
		s := v.StupanjZa(z.Stupanj)
		if s == nil {
			celije = append(celije, "—")
			continue
		}
		c := fmt.Sprintf("%s h\n%s → %s", brojHR(s.Sati()), s.PoceloHR(), s.ZavrsiloHR())
		if s.Prekidan() {
			c += fmt.Sprintf("\nu %d %s", s.Navrata, models.UzBrojHR(s.Navrata, "navratu", "navrata", "navrata"))
		}
		celije = append(celije, c)
	}
	return celije
}

// najvisiValovi bira valove po vrhu, pa ih vraća od najnovijeg. Popis od
// sedamsto valova nitko ne čita; zbroj iznad njega ionako govori o svima.
func najvisiValovi(valovi []models.Val, koliko int) []models.Val {
	if len(valovi) == 0 {
		return nil
	}
	po := append([]models.Val(nil), valovi...)
	sort.SliceStable(po, func(i, j int) bool { return po[i].VrhCm > po[j].VrhCm })
	if len(po) > koliko {
		po = po[:koliko]
	}
	sort.SliceStable(po, func(i, j int) bool { return po[i].Pocelo.After(po[j].Pocelo) })
	return po
}

func (iz IzvjesceLetve) koritoOpis(d *docx.Dokument) {
	c := iz.Crtez
	if c == nil {
		return
	}
	d.Poglavlje("Korito")
	if iz.Profil != nil && iz.Profil.Spojen() {
		var dijelovi []string
		for _, s := range iz.Profil.Sastav {
			dijelovi = append(dijelovi, fmt.Sprintf("%s (%s–%s m)",
				datumHR(s.Datum), brojHRf(s.OdM, 0), brojHRf(s.DoM, 0)))
		}
		d.Par("Presjek spojen iz snimaka", strings.Join(dijelovi, ", "))
	} else {
		d.Par("Presjek snimljen", c.Datum)
	}
	d.Par("Voda ucrtana po", fmt.Sprintf("%s cm, kota %s m", brojHR(c.VodostajCm), brojHRf(c.KotaVode, 2)))
	d.Par("Dubina nad dnom", brojHRf(c.DubinaM, 2)+" m")
	if c.SirinaVodeM > 0 {
		d.Par("Širina vode", brojHRf(c.SirinaVodeM, 0)+" m")
	}
	d.Par("Dno korita", fmt.Sprintf("%s cm na letvi, kota %s m", brojHR(c.DnoCm), brojHRf(c.Dno, 2)))
	d.Par("Obale snimka", fmt.Sprintf("lijeva %s cm, desna %s cm", brojHR(c.LijevaCm), brojHR(c.DesnaCm)))
	if c.Sustav != "" {
		d.Napomena(fmt.Sprintf("Kote su preračunate u %s; profil je snimljen u sustavu %s. "+
			"Razlika se računa iz kota nule same letve.", c.Sustav, iz.Station.ZeroDatumSystem))
	}
	if c.OdrezanSnimak {
		d.Napomena(fmt.Sprintf("Snimak seže do %s cm, a voda je iznad toga — koliko korita "+
			"ostaje iznad te razine iz njega se ne vidi.", brojHR(c.NizaObalaCm)))
	}
}

func (iz IzvjesceLetve) krivuljeProtoka(d *docx.Dokument) {
	if len(iz.Krivulje) == 0 {
		return
	}
	d.Poglavlje("Krivulje protoka")
	var redci [][]string
	for _, k := range iz.Krivulje {
		do := k.VrijediDo
		if do == "" {
			do = "do danas"
		} else {
			do = datumHR(do)
		}
		var opseg []string
		for _, o := range k.Odsjecci {
			opseg = append(opseg, fmt.Sprintf("%s do %s cm", brojHR(o.OdCm), brojHR(o.DoCm)))
		}
		redci = append(redci, []string{
			datumHR(k.VrijediOd) + " – " + do,
			brojHR(len(k.Odsjecci)),
			strings.Join(opseg, "\n"),
			k.Izvor,
		})
	}
	d.Tablica([]string{"Vrijedi", "Odsječaka", "Raspon vodostaja", "Izvor"}, redci)
	d.Napomena("Protok se računa krivuljom koja je vrijedila u trenutku očitanja. " +
		"Kad je vodostaj izvan raspona za koji je krivulja postavljena, protok se ne ispisuje: " +
		"izmišljen protok gori je od nikakvog.")
}

func (iz IzvjesceLetve) podrijetloPodataka(d *docx.Dokument) {
	d.Poglavlje("O ovom izvješću")
	d.Par("Letva", iz.Station.Name)
	d.Par("Sastavio", iz.Sastavio)
	d.Par("Sastavljeno", iz.Kad.In(models.Zagreb).Format("2.1.2006. u 15:04"))
	stranica := "kartica letve"
	switch iz.Dio {
	case izvjesceHistorijat:
		stranica = "historijat letve"
	case izvjesceOcitanja:
		stranica = "stranica očitanja"
	}
	d.Napomena("Izvješće je sastavljeno iz podataka programa i ne mijenja ih. Sve brojke " +
		"računaju se pri sastavljanju iz istog niza koji prikazuje " + stranica + ", pa se " +
		"dokument i stranica ne mogu razići. Grafovi nisu ugrađeni; brojke koje pokazuju " +
		"stoje u tablicama.")
}

// ocitanjaPoglavlje je operativni dio: što je u odabranom razdoblju upisano na
// ovoj letvi. Za razliku od arhive, ovo su vrijednosti koje su ljudi unijeli i
// po kojima se vodi obrana, pa uz svaku stoji tko je očitao i odakle je došla.
func (iz IzvjesceLetve) ocitanjaPoglavlje(d *docx.Dokument) {
	if len(iz.Ocitanja) == 0 {
		d.Poglavlje("Očitanja")
		d.Napomena("U odabranom razdoblju nema upisanih očitanja.")
		return
	}
	naslov := "Očitanja"
	if iz.OcitanjaOpis != "" {
		naslov += " — " + iz.OcitanjaOpis
	}
	d.Poglavlje(naslov)

	glave := []string{"Vrijeme", "Vodostaj"}
	kote := iz.Station.ImaKotuNule()
	if kote {
		glave = append(glave, "Kota vode")
	}
	if len(iz.Krivulje) > 0 {
		glave = append(glave, "Protok")
	}
	imaStupanj, imaNapomenu, imaTemp, imaIzmjeren := false, false, false, false
	for _, o := range iz.Ocitanja {
		imaStupanj = imaStupanj || o.Phase.InForce()
		imaNapomenu = imaNapomenu || strings.TrimSpace(iz.napomenaOcitanja(o)) != ""
		imaTemp, imaIzmjeren = imaTemp || o.TempC != nil, imaIzmjeren || o.FlowM3s != nil
	}
	if imaTemp {
		glave = append(glave, "Temperatura vode")
	}
	if imaIzmjeren {
		glave = append(glave, naslovProtoka(iz.Ocitanja))
	}
	if imaStupanj {
		glave = append(glave, "Stadij obrane")
	}
	glave = append(glave, "Očitao", "Odakle")
	if imaNapomenu {
		glave = append(glave, "Napomena")
	}

	var redci [][]string
	for _, o := range iz.Ocitanja {
		red := []string{o.LocalTime().Format("2.1.2006. 15:04"), ""}
		if o.LevelCm != nil {
			red[1] = brojHR(*o.LevelCm) + " cm"
			if o.Level2Cm != nil {
				red[1] += " / " + brojHR(*o.Level2Cm) + " cm nizvodno"
			}
		} else {
			red[1] = "—"
		}
		if kote {
			var k []string
			if o.LevelCm != nil {
				for _, v := range iz.Station.Kote(*o.LevelCm) {
					k = append(k, brojHRf(v.Kota, 3)+" m "+v.Sustav)
				}
			}
			red = append(red, strings.Join(k, "\n"))
		}
		if len(iz.Krivulje) > 0 {
			q := ""
			if o.LevelCm != nil {
				if kr := krivuljaZa(iz.Krivulje, o.LocalTime()); kr != nil {
					if v, ok := kr.Protok(*o.LevelCm); ok {
						q = brojProtoka(v) + " m³/s"
					}
				}
			}
			red = append(red, q)
		}
		if imaTemp {
			t := ""
			if o.TempC != nil {
				t = brojHRf(*o.TempC, 1) + " °C"
			}
			red = append(red, t)
		}
		if imaIzmjeren {
			q := ""
			if o.FlowM3s != nil {
				q = brojProtoka(*o.FlowM3s) + " m³/s"
			}
			red = append(red, q)
		}
		if imaStupanj {
			red = append(red, iz.stadijOcitanja(o))
		}
		odakle := o.OriginLabel()
		if odakle == "" {
			odakle = o.Source
		}
		red = append(red, o.Observer, odakle)
		if imaNapomenu {
			red = append(red, iz.napomenaOcitanja(o))
		}
		redci = append(redci, red)
	}
	d.Tablica(glave, redci)
	napomenaAkoIma(d, iz.napomenaStarihKvara())

	d.Napomena("Očitanja su ono što je upisano na ovoj letvi i po čemu se vodi obrana. " +
		"Kota vode i protok nisu mjereni nego preračunati — kota iz kote nule vodomjera, " +
		"protok iz službene krivulje koja je u trenutku očitanja vrijedila. " +
		"Temperatura vode i izmjereni protok su mjerenja upisana uz očitanje.")
}

// ogradeUzNizove ispisuje što se o pojedinom nizu zna, a iz brojki se ne vidi
// — zaleđen mjerač, sumnjive zimske vrijednosti, prekid u mjerenju. Dokument
// putuje dalje od stranice i čita ga netko tko niz nije vidio, pa ograda
// vrijedi više ovdje nego na zaslonu.
func (iz IzvjesceLetve) ogradeUzNizove(d *docx.Dokument) {
	var redci [][]string
	for _, n := range iz.Nizovi {
		if t := strings.TrimSpace(n.Napomena); t != "" {
			redci = append(redci, []string{
				models.NazivVelicine(n.Velicina), models.NazivIzvora(n.Izvor),
				datumHR(n.Od) + " – " + datumHR(n.Do), t + " (iz izdanja)",
			})
		}
		for _, o := range iz.Station.OgradeNiza {
			if !o.VrijediZa(n.Izvor, n.Velicina) {
				continue
			}
			// Razdoblje ograde, kad je uže od niza, ispisuje se hrvatski —
			// dokument čita čovjek, ne baza.
			razdoblje := datumHR(n.Od) + " – " + datumHR(n.Do)
			switch {
			case o.Od != "" && o.Do != "":
				razdoblje = datumHR(o.Od) + " – " + datumHR(o.Do)
			case o.Od != "":
				razdoblje = "od " + datumHR(o.Od)
			case o.Do != "":
				razdoblje = "do " + datumHR(o.Do)
			}
			redci = append(redci, []string{
				models.NazivVelicine(n.Velicina), models.NazivIzvora(n.Izvor),
				razdoblje, o.Tekst,
			})
		}
	}
	if len(redci) == 0 {
		return
	}
	d.Poglavlje("Ograde uz nizove")
	d.Tablica([]string{"Veličina", "Izvor", "Razdoblje", "Što treba znati"}, redci)
}

func vrstaProtokaOcitanja(o models.Reading) string {
	switch {
	case o.FlowM3s == nil:
		return ""
	case models.ProtokIzNaseKrivulje(o.FlowMethod, o.FlowNote):
		return "nasa"
	case o.FlowMethod == models.FlowMethodKrivulja:
		return "krivulja"
	case o.FlowMethod == models.FlowMethodProcjena:
		return "procjena"
	default:
		return "izmjeren"
	}
}

var naslovJedneVrsteProtoka = map[string]string{
	"izmjeren": "Izmjereni protok",
	"krivulja": "Protok službe (iz krivulje)",
	"nasa":     "Protok iz krivulje goCOP-a",
	"procjena": "Procijenjeni protok",
}

func naslovViseVrstaProtoka(vrste map[string]bool) string {
	if len(vrste) == 0 {
		return "Izmjereni protok"
	}
	if len(vrste) == 2 && vrste["izmjeren"] && vrste["krivulja"] {
		return "Izmjereni ili preuzeti protok"
	}
	return "Protok"
}

// naslovProtoka je naslov stupca protoka s očitanja. „Izmjereni” samo kad
// nijedan nije iz krivulje ni procjena: protok iz krivulje nosi onoliko
// obavijesti koliko i vodostaj, pa se ne smije predstaviti kao mjerenje.
func naslovProtoka(ocitanja []models.Reading) string {
	vrste := map[string]bool{}
	for _, o := range ocitanja {
		if v := vrstaProtokaOcitanja(o); v != "" {
			vrste[v] = true
		}
	}
	if len(vrste) == 1 {
		for v := range vrste {
			return naslovJedneVrsteProtoka[v]
		}
	}
	return naslovViseVrstaProtoka(vrste)
}
