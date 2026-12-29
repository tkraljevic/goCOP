package web

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/xlsxw"
)

// datumXLSX ispisuje datum iz baze kroz postojeći models.DatumHRProcitan, ali
// s razmakom koji se ne lomi (U+00A0) da ga Excel ne prelomi usred datuma.
func datumXLSX(s string) string {
	d, ok := models.DatumHRProcitan(s)
	if !ok {
		return d
	}
	return strings.ReplaceAll(d, " ", "\u00a0")
}

// vrijemeXLSX ispisuje trenutak u domaćem vremenu zajedničkim zapisom datuma
// s razmakom koji se ne lomi (U+00A0).
func vrijemeXLSX(t time.Time) string {
	return t.In(models.Zagreb).Format("2.\u00a01.\u00a02006. 15:04")
}

const stupacaLetve = 9

type listLetve struct{ l *xlsxw.List }

func (x listLetve) naslov(s string) {
	x.l.Dodaj()
	r := x.l.Redak()
	x.l.Dodaj(xlsxw.T(s, xlsxw.Podnaslov))
	x.l.Spoji(0, r, stupacaLetve-1, r)
}

func (x listLetve) polje(ime, vrijednost string) {
	r := x.l.Redak()
	x.l.Dodaj(xlsxw.T(ime, xlsxw.TablicaPod), xlsxw.T(vrijednost, xlsxw.TablicaTekst))
	x.l.Spoji(1, r, stupacaLetve-1, r)
	x.l.Visina(r, visinaTeksta(vrijednost, 88, 18, 0))
}

func (x listLetve) napomena(s string) {
	if strings.TrimSpace(s) != "" {
		napomenaLista(x.l, s, stupacaLetve, visinaTeksta(s, 105, 25, 18))
	}
}

func (x listLetve) tablica(glave []string, redci [][]string) {
	if len(redci) == 0 {
		return
	}
	cols := len(glave)
	if cols > stupacaLetve {
		cols = stupacaLetve
	}
	g := make([]xlsxw.Celija, cols)
	for i := range g {
		g[i] = xlsxw.T(glave[i], xlsxw.Zaglavlje)
	}
	x.l.Dodaj(g...)
	for _, red := range redci {
		c := make([]xlsxw.Celija, cols)
		visina := 18.0
		for i := range c {
			v := ""
			if i < len(red) {
				v = red[i]
			}
			c[i] = xlsxw.T(v, xlsxw.TablicaTekst)
			visina = visinaTeksta(v, 24, 18, visina)
		}
		r := x.l.Redak()
		x.l.Dodaj(c...)
		x.l.Visina(r, visina)
	}
}

// KnjigaLetve daje tri vrste oblikovanog izvoza istim podacima kao stranica:
// karticu, historijat ili operativna očitanja. CSV i .cop ostaju zasebni jer
// služe sirovim podacima i prijenosu, a ova knjiga čitanju i ispisu.
func KnjigaLetve(iz IzvjesceLetve, z ZaglavljeIzvoza) *xlsxw.Knjiga {
	k := &xlsxw.Knjiga{LogoPNG: z.LogoPNG}
	naziv, naslov := "Kartica", "LETVA "+strings.ToUpper(iz.Station.Name)
	switch iz.Dio {
	case izvjesceHistorijat:
		naziv, naslov = "Historijat", "HISTORIJAT LETVE "+strings.ToUpper(iz.Station.Name)
	case izvjesceOcitanja:
		naziv, naslov = "Očitanja", "OČITANJA LETVE "+strings.ToUpper(iz.Station.Name)
	}
	l := k.NoviList(naziv)
	l.Vodoravno = true
	l.Sirine = []float64{18, 14, 14, 18, 14, 18, 20, 20, 28}
	pod := strings.Trim(strings.Join([]string{iz.Station.Watercourse, iz.Station.Stationing}, " · "), " ·")
	zaglavljeLista(l, z, naslov, pod, stupacaLetve)
	x := listLetve{l}
	x.osnovno(iz)
	switch iz.Dio {
	case izvjesceHistorijat:
		x.historijat(iz)
	case izvjesceOcitanja:
		x.ocitanja(iz)
	default:
		x.kartica(iz)
	}
	x.naslov("O ovom izvozu")
	x.polje("Sastavio", iz.Sastavio)
	x.polje("Sastavljeno", vrijemeXLSX(iz.Kad))
	x.napomena("Excel je sastavljen iz istih podataka koje prikazuje otvorena stranica i ne mijenja podatke u programu.")
	return k
}

func zaglavljeIzvozaLetve(t models.OrgTerms, s *models.Sector) ZaglavljeIzvoza {
	z := ZaglavljeIzvoza{Organizacija: t.OrgName}
	if t.HasLogo() && t.LogoMime == "image/png" {
		z.LogoPNG = t.Logo
	}
	if s != nil {
		z.Sektor, z.Odjel, z.Centar = s.ID, s.VgoName, s.CenterCop
		z.Mjesto = strings.TrimSpace(strings.TrimPrefix(s.CenterCop, t.CenterShort))
	}
	return z
}

func (x listLetve) osnovno(iz IzvjesceLetve) {
	st := iz.Station
	x.naslov("Osnovni podaci")
	x.polje("Naziv", st.Name)
	x.polje("Šifra", st.Code)
	if st.HasWatercourse() {
		x.polje("Vodotok", st.Watercourse)
	}
	x.polje("Stacionaža", st.Stationing)
	x.polje("Vodno područje", st.WaterArea)
	if st.ImaKoordinate() {
		x.polje("Položaj", st.KoordinateHR()+" ("+brojHRd(st.Latitude, 6)+", "+brojHRd(st.Longitude, 6)+")")
	}
	if len(iz.Sections) > 0 {
		šifre := make([]string, 0, len(iz.Sections))
		for _, s := range iz.Sections {
			šifre = append(šifre, s.Code)
		}
		x.polje("Mjerodavna za dionice", strings.Join(šifre, ", "))
	}
	if st.NeedsReview {
		x.napomena("Podaci nisu u cijelosti potvrđeni: " + st.ReviewNote)
	}
}

// pragovi je tablica pragova obrane; bez pragova je nema. Prag koji je kota
// piše se samo u stupcu s kotom, da ga nitko ne pročita kao cm na letvi.
func (x listLetve) pragovi(pragovi []PragKota) {
	if len(pragovi) == 0 {
		return
	}
	x.naslov("Pragovi obrane od poplava")
	var rows [][]string
	for _, p := range pragovi {
		kote := make([]string, 0, len(p.Kote))
		for _, k := range p.Kote {
			kote = append(kote, brojHRf(k.Kota, 2)+" m "+k.Sustav)
		}
		q := ""
		if p.Q != nil {
			q = brojProtoka(*p.Q) + " m³/s"
		}
		cm := strconv.Itoa(p.Cm)
		if models.JeKota(p.Cm) {
			cm, kote = "", []string{p.Tekst}
		}
		rows = append(rows, []string{p.Naziv, cm, strings.Join(kote, "\n"), q})
	}
	x.tablica([]string{"Stadij", "Vodostaj (cm)", "Kota vodne plohe", "Protok"}, rows)
}

func (x listLetve) kartica(iz IzvjesceLetve) {
	st := iz.Station
	x.pragovi(iz.PragoviKote)
	if st.ImaKotuNule() || st.ZeroDatumBaltic != nil {
		x.naslov("Kota nule vodomjera")
		for _, k := range st.Kote(0) {
			x.polje(k.Sustav, brojHRf(k.Kota, 3)+" m")
		}
		if st.ZeroDatumBaltic != nil {
			x.polje("Baltička", brojHRf(*st.ZeroDatumBaltic, 3)+" m")
			x.polje("Baltički sustav", st.ZeroDatumBalticSystem)
			x.polje("Izvor baltičke kote", st.ZeroDatumBalticSource)
		}
		x.polje("Izvor", st.ZeroDatumSource)
		x.polje("Način", st.ZeroDatumMethod)
	}
	if len(st.Extremes) > 0 {
		x.naslov("Zabilježeni ekstremi")
		var rows [][]string
		for _, e := range st.Extremes {
			vrsta := "najniži"
			if e.Kind == models.ExtremeMax {
				vrsta = "najviši"
			}
			rows = append(rows, []string{vrsta, e.Label(), datumXLSX(e.OnDate), models.QualityLabel(e.Quality), strings.Trim(e.Source+" — "+e.Method+"\n"+e.Note, " —\n")})
		}
		x.tablica([]string{"Vrsta", "Vodostaj", "Datum", "Podrijetlo", "Izvor i način"}, rows)
		x.napomena("Vrijednost koja nije izmjerena na ovoj letvi ne ulazi u pragove ni u izračun stadija obrane.")
	}
	if strings.TrimSpace(st.Notes) != "" {
		x.naslov("Napomena")
		x.napomena(st.Notes)
	}
}

func (x listLetve) historijat(iz IzvjesceLetve) {
	if pv := iz.Station.PovratniVodostaji(); len(pv) > 0 {
		x.naslov("Povratni vodostaji")
		var rows [][]string
		for _, p := range pv {
			raspon := ""
			if p.ImaRaspon() {
				raspon = p.RasponLabel()
			}
			rows = append(rows, []string{p.GodineLabel(), p.Label(), raspon, p.SansaLabel(), p.Method, p.Series, p.Source})
		}
		x.tablica([]string{"Jednom u", "Vodostaj", "Raspon", "Izgled u godini", "Metoda", "Niz", "Izračunao"}, rows)
		x.napomena("Procjena iz niza, ne mjerenje i ne propis.")
	}
	if len(iz.Station.ZeroDatumHistory) > 0 {
		x.naslov("Promjene kote nule")
		var rows [][]string
		for _, c := range iz.Station.ZeroDatumHistory {
			od := "od početka mjerenja"
			if c.ValidFrom != "" {
				od = datumXLSX(c.ValidFrom)
			}
			rows = append(rows, []string{od, brojHRd(c.Datum, 3), c.System, c.Note})
		}
		x.tablica([]string{"Vrijedi od", "Kota nule (m)", "Sustav", "Napomena"}, rows)
	}
	if len(iz.Sazetak) > 0 {
		x.naslov("Niz mjerenja")
		var rows [][]string
		for _, s := range iz.Sazetak {
			rows = append(rows, []string{models.NazivVelicine(s.Velicina), datumXLSX(s.Od) + " – " + datumXLSX(s.Do), brojHR(s.Zapisa), vrijednostSazetka(s, s.Srednjak), vrijednostSazetka(s, s.Min) + " (" + datumXLSX(s.MinNa) + ")", vrijednostSazetka(s, s.Max) + " (" + datumXLSX(s.MaxNa) + ")"})
		}
		x.tablica([]string{"Veličina", "Razdoblje", "Zapisa", "Srednjak", "Najmanje", "Najviše"}, rows)
	}
	if len(iz.Spojevi) > 0 {
		x.naslov("Odakle podaci dolaze")
		var rows [][]string
		for _, s := range iz.Spojevi {
			var izvori []string
			for _, d := range s.Dijelovi {
				izvori = append(izvori, models.NazivIzvora(d.Izvor)+" "+d.UdioHR(s.Zapisa))
			}
			rows = append(rows, []string{models.NazivVelicine(s.Velicina), s.Korak, datumXLSX(s.Od) + " – " + datumXLSX(s.Do), brojHR(s.Zapisa), strings.Join(izvori, ", ")})
		}
		x.tablica([]string{"Veličina", "Korak", "Razdoblje", "Zapisa", "Izvori"}, rows)
	}
	x.ogradeUzNizove(iz)
	if len(iz.Krivulje) > 0 {
		x.naslov("Krivulje protoka")
		var rows [][]string
		for _, k := range iz.Krivulje {
			do := "do danas"
			if k.VrijediDo != "" {
				do = datumXLSX(k.VrijediDo)
			}
			var raspon []string
			for _, o := range k.Odsjecci {
				raspon = append(raspon, fmt.Sprintf("%d do %d cm", o.OdCm, o.DoCm))
			}
			rows = append(rows, []string{datumXLSX(k.VrijediOd) + " – " + do, strconv.Itoa(len(k.Odsjecci)), strings.Join(raspon, "\n"), k.Izvor})
		}
		x.tablica([]string{"Vrijedi", "Odsječaka", "Raspon vodostaja", "Izvor"}, rows)
	}
	if len(iz.ValoviZbroj) > 0 {
		x.valoviZbroj(iz)
	}
	x.najvisiValovi(iz)
	if len(iz.Episodes) > 0 {
		x.naslov("Proglašene obrane")
		var rows [][]string
		for _, e := range iz.Episodes {
			do := "traje"
			if e.EndedAt != nil {
				do = vrijemeXLSX(*e.EndedAt)
			}
			rows = append(rows, []string{e.SectionCode, vrijemeXLSX(e.StartedAt), do, strconv.Itoa(e.Days()), e.PeakLabel(), e.Phase.Label()})
		}
		x.tablica([]string{"Dionica", "Od", "Do", "Dana", "Vrh", "Najviši stadij"}, rows)
	}
}

// ogradeUzNizove ispisuje izdavačeve i vlastite ograde uz izvorne nizove
// istim redom i riječima kao stranica historijata; bez ograda tablice nema.
// Tekst ide kroz tablica/xlsxw.T kao inlineStr, pa vodeći =, +, - ili @
// u Excelu ostaju običan tekst.
func (x listLetve) ogradeUzNizove(iz IzvjesceLetve) {
	var rows [][]string
	for _, n := range iz.Nizovi {
		if t := strings.TrimSpace(n.Napomena); t != "" {
			rows = append(rows, []string{
				models.NazivVelicine(n.Velicina), models.NazivIzvora(n.Izvor),
				datumXLSX(n.Od) + " – " + datumXLSX(n.Do), t + " (iz izdanja)",
			})
		}
		for _, o := range iz.Station.OgradeNiza {
			if !o.VrijediZa(n.Izvor, n.Velicina) {
				continue
			}
			rows = append(rows, []string{
				models.NazivVelicine(n.Velicina), models.NazivIzvora(n.Izvor),
				razdobljeOgradeXLSX(n, o), tekstOgradeXLSX(o),
			})
		}
	}
	if len(rows) == 0 {
		return
	}
	x.naslov("Ograde uz nizove")
	x.tablica([]string{"Veličina", "Izvor", "Razdoblje", "Što treba znati"}, rows)
}

func razdobljeOgradeXLSX(n models.HidroNiz, o models.OgradaNiza) string {
	switch {
	case o.Od != "" && o.Do != "":
		return datumXLSX(o.Od) + " – " + datumXLSX(o.Do)
	case o.Od != "":
		return "od " + datumXLSX(o.Od)
	case o.Do != "":
		return "do " + datumXLSX(o.Do)
	default:
		return datumXLSX(n.Od) + " – " + datumXLSX(n.Do)
	}
}

func tekstOgradeXLSX(o models.OgradaNiza) string {
	if r := o.Raspon(); r != "" {
		return r + ": " + o.Tekst
	}
	return o.Tekst
}

// napomenaRubVala objašnjava znak + uz trajanje vala koji dodiruje rub niza ili rupu.
const napomenaRubVala = "Znak + znači da val dodiruje rub niza ili rupu u podacima dulju od tri dana i da je trajanje najmanje toliko."

// valoviZbroj ispisuje zbroj valova obrane po stupnjevima u Excelu i dodaje
// znak + i objašnjenje kad barem jedan stupanj ima val na rubu niza ili rupe.
func (x listLetve) valoviZbroj(iz IzvjesceLetve) {
	x.naslov("Valovi obrane u nizu")
	var rows [][]string
	imaRub := false
	for _, z := range iz.ValoviZbroj {
		ukupno, iznad, najdulje := z.UkupnoHR(), z.UkupnoIznadHR(), z.NajduljeHR()
		if z.NaRubu {
			imaRub = true
			ukupno, iznad, najdulje = ukupno+" +", iznad+" +", najdulje+" +"
		}
		rows = append(rows, []string{z.Stupanj.Label(), fmt.Sprintf("%+d", z.PragCm), strconv.Itoa(z.Valova), ukupno, iznad, z.UdioHR(iz.ValoviNiz.Trajanje()), najdulje})
	}
	x.tablica([]string{"Stanje", "Prag (cm)", "Valova", "Ukupno u stanju", "Iznad praga", "Udio", "Najdulje"}, rows)
	if imaRub {
		x.napomena(napomenaRubVala)
	}
}

// najvisiValovi ispisuje tablicu najviših valova u Excelu i dodaje objašnjenje
// znaka + kad barem jedan prikazani val dodiruje rub niza ili rupu.
func (x listLetve) najvisiValovi(iz IzvjesceLetve) {
	valovi := najvisiValovi(iz.Valovi, valovaUIzvjescu)
	if len(valovi) == 0 {
		return
	}
	x.naslov(fmt.Sprintf("Najviši valovi (%d)", len(valovi)))
	x.tablica(tablicaValova(valovi, iz.ValoviZbroj))
	if imaRubValova(valovi) {
		x.napomena(napomenaRubVala)
	}
}

// imaRubValova javlja dodiruje li ijedan val rub niza ili dugu rupu u podacima.
func imaRubValova(valovi []models.Val) bool {
	for _, v := range valovi {
		if v.NaRubu() {
			return true
		}
	}
	return false
}

// tablicaValova daje zaglavlje i retke tablice najviših valova: početak i
// kraj vala, vrh, najviši stupanj te za svaki stupanj iz zbroja kada bi po
// vodostaju počeo i završio — isto što stranica pokazuje po valu. Pet
// stupaca vala i najviše četiri stupnja stanu u devet stupaca lista.
func tablicaValova(valovi []models.Val, zbroj []models.ZbrojStupnja) ([]string, [][]string) {
	glave := []string{"Početak", "Završetak", "Vrh", "Vrijeme vrha", "Najviši stadij"}
	for _, z := range zbroj {
		glave = append(glave, z.Stupanj.Label())
	}
	redci := make([][]string, 0, len(valovi))
	for _, v := range valovi {
		r := []string{v.PoceloHR(), v.ZavrsiloHR(), v.VrhLabel(), v.VrhKadHR(), v.NajviseDosegnuto().Label()}
		redci = append(redci, append(r, celijeStupnjevaValaXLSX(v, zbroj)...))
	}
	return glave, redci
}

// celijeStupnjevaValaXLSX daje po jednu ćeliju za svaki stupanj iz zbroja za
// Excel, sa znakom + uz trajanje kad stupanj dodiruje rub niza ili rupu.
func celijeStupnjevaValaXLSX(v models.Val, zbroj []models.ZbrojStupnja) []string {
	celije := make([]string, 0, len(zbroj))
	for _, z := range zbroj {
		s := v.StupanjZa(z.Stupanj)
		if s == nil {
			celije = append(celije, "—")
			continue
		}
		plus := ""
		if s.NaRubu() {
			plus = " +"
		}
		c := fmt.Sprintf("%s h%s\n%s → %s", brojHR(s.Sati()), plus, s.PoceloHR(), s.ZavrsiloHR())
		if s.Prekidan() {
			c += fmt.Sprintf("\nu %d %s", s.Navrata, models.UzBrojHR(s.Navrata, "navratu", "navrata", "navrata"))
		}
		celije = append(celije, c)
	}
	return celije
}

// znakova je koliko znakova teksta sigurno stane u redak stupca i: širina
// stupca u Excelovim jedinicama (širina znamenke, a slova su uža). Stupac
// bez zadane širine ima Excelovu zadanu.
func (x listLetve) znakova(i int) int {
	sirina := 8.43
	if i < len(x.l.Sirine) {
		sirina = x.l.Sirine[i]
	}
	return max(int(sirina), 1)
}

// visinaUStupcu je visina retka u točkama za tekst prelomljen po riječima
// u stupac od znakova; najmanje jedan redak (18,5).
func visinaUStupcu(tekst string, znakova int) float64 {
	redaka := 0
	for _, crta := range strings.Split(tekst, "\n") {
		redaka++
		duljina := 0
		for _, rijec := range strings.Fields(crta) {
			n := len([]rune(rijec))
			switch {
			case duljina == 0:
				duljina = n
			case duljina+1+n <= znakova:
				duljina += 1 + n
			default:
				redaka++
				duljina = n
			}
			for duljina > znakova { // riječ dulja od stupca
				redaka++
				duljina -= znakova
			}
		}
	}
	return float64(redaka)*13.5 + 5
}

// celijaVodostaja je ćelija s vodostajem u cm, prazna kad ga nema
func celijaVodostaja(cm *int) xlsxw.Celija {
	if cm == nil {
		return xlsxw.T("", xlsxw.Tablica)
	}
	return xlsxw.N(float64(*cm), xlsxw.Tablica)
}

// celijaMjerenja je ćelija s protokom ili temperaturom, prazna kad ih nema
func celijaMjerenja(v *float64) xlsxw.Celija {
	if v == nil {
		return xlsxw.T("", xlsxw.Tablica)
	}
	return xlsxw.N(*v, xlsxw.TablicaBroj)
}

// vodostajUStupcuCm je vodostaj očitanja za stupac s cm; kota ide u svoj stupac
func vodostajUStupcuCm(o models.Reading) *int {
	if o.JeKota() {
		return nil
	}
	return o.LevelCm
}

// koteOcitanja su kote vode za očitanje, svaka u svom retku ćelije
func koteOcitanja(st models.Station, o models.Reading) string {
	if o.LevelCm == nil {
		return ""
	}
	var kote []string
	for _, k := range st.Kote(*o.LevelCm) {
		kote = append(kote, brojHRf(k.Kota, 3)+" m "+k.Sustav)
	}
	return strings.Join(kote, "\n")
}

// protokPoKrivulji je protok po krivulji koja je vrijedila u vrijeme
// očitanja; nil bez vodostaja, bez krivulje i izvan njezina raspona
func protokPoKrivulji(krivulje []models.HQKrivulja, o models.Reading) *float64 {
	if o.LevelCm == nil {
		return nil
	}
	kr := krivuljaZa(krivulje, o.LocalTime())
	if kr == nil {
		return nil
	}
	if q, ok := kr.Protok(*o.LevelCm); ok {
		return &q
	}
	return nil
}

func (x listLetve) ocitanja(iz IzvjesceLetve) {
	naslov := "Očitanja"
	if iz.OcitanjaOpis != "" {
		naslov += " — " + iz.OcitanjaOpis
	}
	x.naslov(naslov)
	if !iz.uvodOcitanja(x.napomena) {
		return
	}
	glave := []string{"Vrijeme", "Vodostaj (cm)"}
	imaNizvodni := false
	for _, o := range iz.Ocitanja {
		imaNizvodni = imaNizvodni || o.Level2Cm != nil
	}
	if imaNizvodni {
		glave = append(glave, "Nizvodni (cm)")
	}
	// kota ne ide u stupac s cm, nego u stupac s kotom vode, i kad letva nule nema
	kote := iz.Station.ImaKotuNule() || slices.ContainsFunc(iz.Ocitanja, models.Reading.JeKota)
	if kote {
		glave = append(glave, "Kota vode")
	}
	if len(iz.Krivulje) > 0 {
		glave = append(glave, "Protok (m³/s)")
	}
	imaTemp, imaIzmjeren := false, false
	for _, o := range iz.Ocitanja {
		imaTemp, imaIzmjeren = imaTemp || o.TempC != nil, imaIzmjeren || o.FlowM3s != nil
	}
	if imaTemp {
		glave = append(glave, "Temperatura vode (°C)")
	}
	if imaIzmjeren {
		glave = append(glave, naslovProtoka(iz.Ocitanja)+" (m³/s)")
	}
	glave = append(glave, "Stadij obrane", "Očitao", "Odakle", "Napomena")
	zaglavlje := make([]xlsxw.Celija, len(glave))
	for i, g := range glave {
		zaglavlje[i] = xlsxw.T(g, xlsxw.Zaglavlje)
	}
	x.l.Dodaj(zaglavlje...)
	for _, o := range iz.Ocitanja {
		row := []xlsxw.Celija{xlsxw.T(vrijemeXLSX(o.LocalTime()), xlsxw.TablicaTekst)}
		row = append(row, celijaVodostaja(vodostajUStupcuCm(o)))
		if imaNizvodni {
			row = append(row, celijaVodostaja(o.Level2Cm))
		}
		if kote {
			row = append(row, xlsxw.T(koteOcitanja(iz.Station, o), xlsxw.TablicaTekst))
		}
		if len(iz.Krivulje) > 0 {
			row = append(row, celijaMjerenja(protokPoKrivulji(iz.Krivulje, o)))
		}
		if imaTemp {
			row = append(row, celijaMjerenja(o.TempC))
		}
		if imaIzmjeren {
			row = append(row, celijaMjerenja(o.FlowM3s))
		}
		odakle := o.OriginLabel()
		if odakle == "" {
			odakle = o.Source
		}
		napomena, stadij := iz.napomenaExcela(o), iz.stadijOcitanja(o)
		iStadij := len(row)
		row = append(row,
			xlsxw.T(stadij, xlsxw.TablicaTekst),
			xlsxw.T(o.Observer, xlsxw.TablicaTekst),
			xlsxw.T(odakle, xlsxw.TablicaTekst),
			xlsxw.T(napomena, xlsxw.TablicaTekst))
		r := x.l.Redak()
		x.l.Dodaj(row...)
		// redak mora primiti i stadij s dodatkom („· nije potvrđeno”) i
		// napomenu, svaki u svom stupcu
		x.l.Visina(r, max(visinaUStupcu(stadij, x.znakova(iStadij)), visinaUStupcu(napomena, x.znakova(len(row)-1))))
	}
	x.napomena(iz.napomenaStarihKvara())
	x.napomena("Kota vode i protok nisu mjereni nego preračunati iz kote nule vodomjera i službene krivulje protoka koja je tada vrijedila.")
}

// uvodOcitanja upisuje napomenu o nedostupnoj arhivi ili praznom razdoblju
// i javlja treba li nastaviti s tablicom očitanja.
func (iz IzvjesceLetve) uvodOcitanja(napomena func(string)) bool {
	if iz.NapomenaArhive != "" {
		napomena(iz.NapomenaArhive)
	}
	if len(iz.Ocitanja) == 0 {
		if iz.NapomenaArhive == "" {
			napomena("U odabranom razdoblju nema upisanih očitanja.")
		}
		return false
	}
	return true
}
