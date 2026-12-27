package web

import (
	"cmp"
	"fmt"
	"log"
	"net/url"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Upozorenja uz izdanje prognoze: što izdavaču pri izdavanju nije radilo i
// koji su rezultati zbog toga upitni. Izdavač ih zapisuje šiframa uz izdanje
// i ona putuju s njim, pa svaki čvor pokazuje isto; ovdje se samo pišu
// imenima. Jedino zastarjelost izdanja svaki čvor računa sam, po svom satu.

// PrognozaZastarijeva je koliko star sat izdanja smije biti prije nego što
// stranica upozori da novijeg nema: isto kao pločica razmjene na naslovnoj.
const PrognozaZastarijeva = 3 * time.Hour

// UpozorenjeStranice je jedno upozorenje kako ga stranica piše.
type UpozorenjeStranice struct {
	Sto    string // što ne radi
	Upitno string // što je zbog toga upitno; prazno kad ništa posebno
	letve  []string
	tezina int // prognoza.Tezina*: koje upozorenje ide u traku ispod zaglavlja
}

// glavnoUpozorenje je upozorenje za traku ispod zaglavlja: najteže, a od
// jednako teških prvo po redu. Bez upozorenja nema ni trake.
func glavnoUpozorenje(u []UpozorenjeStranice) *UpozorenjeStranice {
	if len(u) == 0 {
		return nil
	}
	g := 0
	for i := range u {
		if u[i].tezina > u[g].tezina {
			g = i
		}
	}
	return &u[g]
}

// GlavnoUpozorenje je upozorenje u traci ispod zaglavlja stranice: među
// upozorenjima koja se tiču odabranog vodotoka, a kad takvih nema, glavno
// upozorenje izdanja. „i još N” i popis na dnu i dalje nose sva.
func (d PrognozePageData) GlavnoUpozorenje() *UpozorenjeStranice {
	if d.Izbor != nil {
		if g := glavnoUpozorenje(upozorenjaLetvi(d.Upozorenja, d.Izbor.kodovi)); g != nil {
			return g
		}
	}
	return glavnoUpozorenje(d.Upozorenja)
}

// JosUpozorenja je koliko je upozorenja osim glavnoga, za poveznicu „i još N”.
func (d PrognozePageData) JosUpozorenja() int { return max(len(d.Upozorenja)-1, 0) }

// SvaUpozorenja je broj upozorenja i napomena u sklopljenom popisu.
func (d PrognozePageData) SvaUpozorenja() int { return len(d.Upozorenja) + len(d.Napomene) }

// pisacUpozorenja piše upozorenja imenima letvi i danima pregleda.
type pisacUpozorenja struct {
	postaje map[string]models.Station
	letve   []LetvaPrognoze
	dani    []string
}

// primijeniUpozorenjaStranice upisuje već pročitana upozorenja izdanja u
// podatke stranice: otvorena, sklopljene napomene, zastarjelost i redak na
// kartici svake letve kojoj je prognoza upitna. Grešku čitanja (err) bilježi
// u dnevnik i pokazuje kao upozorenje.
func primijeniUpozorenjaStranice(data *PrognozePageData, u []prognoza.Upozorenje, zapisano bool, err error, izdano, sad time.Time, postaje map[string]models.Station) {
	p := pisacUpozorenja{postaje: postaje, letve: data.Letve, dani: data.Dani}
	data.Upozorenja, data.Napomene = p.slozi(u)
	if err != nil {
		log.Printf("prognoze: čitanje upozorenja: %v", err)
		data.Upozorenja = append(data.Upozorenja, UpozorenjeStranice{
			Sto:    "Upozorenja uz ovo izdanje trenutačno se ne daju pročitati, pa se ne vidi je li pri izdavanju sve radilo.",
			tezina: prognoza.TezinaUpozorenje,
		})
	} else {
		data.Napomene = append(data.Napomene, bezZapisa(zapisano, data.IzdaoCvor)...)
	}
	data.Zastarjelo = zastarjelo(izdano, sad)
	p.oznaciLetve(u)
}

// bezZapisa je napomena uz izdanje drugog čvora koje upozorenja ne nosi.
func bezZapisa(zapisano bool, izdavac string) []UpozorenjeStranice {
	if zapisano || izdavac == "" {
		return nil
	}
	return []UpozorenjeStranice{{Sto: "Računalo koje je izdalo prognozu ima stariji program i ne šalje upozorenja, " +
		"pa se ne vidi je li mu sve radilo."}}
}

// zastarjelo upozorava kad je sat izdanja stariji od PrognozaZastarijeva.
func zastarjelo(izdano, sad time.Time) string {
	starost := sad.Sub(izdano)
	if starost <= PrognozaZastarijeva {
		return ""
	}
	return fmt.Sprintf("Zadnja prognoza je za %s, prije %d h. Novija nije stigla ni izračunata, "+
		"pa su sve vrijednosti upitne.", satUpozorenja(izdano), int(starost.Hours()))
}

// satUpozorenja je sat po mjesnom vremenu, npr. „7. 10. u 11 h”.
func satUpozorenja(t time.Time) string {
	t = t.In(models.Zagreb)
	return fmt.Sprintf("%d. %d. u %d h", t.Day(), int(t.Month()), t.Hour())
}

// satOdEpohe pretvara sat od epohe u vrijeme.
func satOdEpohe(sat int64) time.Time { return time.Unix(sat*3600, 0) }

// slozi piše upozorenja: otvorena i sklopljena.
func (p pisacUpozorenja) slozi(u []prognoza.Upozorenje) (otvorena, napomene []UpozorenjeStranice) {
	for _, x := range u {
		s := UpozorenjeStranice{Sto: p.sto(x), Upitno: p.upitno(x), letve: letveUpozorenja(x), tezina: x.Tezina}
		if x.Tezina >= prognoza.TezinaUpozorenje {
			otvorena = append(otvorena, s)
		} else {
			napomene = append(napomene, s)
		}
	}
	return otvorena, napomene
}

// ime je naziv letve bez države; šifra kad je registar ne zna.
func (p pisacUpozorenja) ime(kod string) string {
	st, ima := p.postaje[kod]
	if !ima || st.Name == "" {
		return kod
	}
	ime, _ := imeIDrzava(st.Name)
	return ime
}

// imeSIzvorom je naziv letve s izvorom mjerenja, npr. „Mohács (vizugy.hu)”.
func (p pisacUpozorenja) imeSIzvorom(kod string) string {
	if h := izvorMjerenja(p.postaje[kod].JavniURL); h != "" {
		return p.ime(kod) + " (" + h + ")"
	}
	return p.ime(kod)
}

// izvorMjerenja je poslužitelj javne stranice letve, bez „www.”.
func izvorMjerenja(adresa string) string {
	a, err := url.Parse(strings.TrimSpace(adresa))
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(a.Hostname(), "www.")
}

// imena zamijeni šifre letvi u tekstu nazivima; šifra smije stajati u
// zagradi ili uz interpunkciju („(batina):”).
func (p pisacUpozorenja) imena(tekst string) string {
	rijeci := strings.Fields(tekst)
	for i, r := range rijeci {
		kod := strings.Trim(r, "()[]:;,.")
		if _, ima := p.postaje[kod]; ima && kod != "" {
			rijeci[i] = strings.Replace(r, kod, p.ime(kod), 1)
		}
	}
	return strings.Join(rijeci, " ")
}

// opisVrste kaže kako se opis izdavača piše na stranici: što mu se skida s
// početka i čime se uvodi.
var opisVrste = map[string]struct{ prefiks, uvod string }{
	prognoza.VrstaRezerva:        {"rezerva: ", "računa se iz rezerve: "},
	prognoza.VrstaDnevnaRezerva:  {"dnevni model: ", "dnevna prognoza iz rezerve: "},
	prognoza.VrstaZamjena:        {"zamjena: ", ""},
	prognoza.VrstaRekonstrukcija: {"rekonstrukcija: ", "procijenjeno iz susjednih letvi: "},
}

// uLetvi piše tekst uz letvu („Batina: …”), ili sam kad letve nema.
func (p pisacUpozorenja) uLetvi(letva, tekst string) string {
	if letva == "" {
		return recenica(velikoSlovo(tekst))
	}
	return recenica(p.ime(letva) + ": " + tekst)
}

// recenica završava tekst točkom; opis izdavača koji već završava datumom
// („do 29. 10.”) ne dobiva drugu.
func recenica(s string) string {
	if strings.HasSuffix(s, ".") {
		return s
	}
	return s + "."
}

// sto piše što ne radi.
func (p pisacUpozorenja) sto(u prognoza.Upozorenje) string {
	switch u.Vrsta {
	case prognoza.VrstaUlaz:
		return p.stoUlaza(u)
	case prognoza.VrstaDnevni:
		return recenica("Dnevni model nije računao za " + nabroji(p.imenaDnevnih(u.Upitno, true)) + ": " + p.imena(u.Opis))
	case prognoza.VrstaVrh:
		return p.uLetvi(u.Letva, p.stoVrha(u.Opis))
	case prognoza.VrstaBezPrognoze:
		return p.uLetvi(u.Letva, "nema prognoze ("+p.imena(u.Opis)+")")
	case prognoza.VrstaCeka:
		return p.uLetvi(u.Letva, "zadnje mjerenje je od "+satUpozorenja(satOdEpohe(u.Zadnje))+
			". Prognoza čeka ovu letvu, pa je izdana za raniji sat, iako ostale letve već imaju novija mjerenja")
	case prognoza.VrstaKrivulja:
		return "Krivulja protoka ne seže do ove vode, pa je produžena preko ruba: " + p.krivulja(u.Upitno) + "."
	case prognoza.VrstaUzvodno:
		return p.stoUzvodnog(u)
	}
	// rezerva, zadržano mjerenje, dnevna rezerva, druga obala, susjedi, kiša i vrste
	// koje ova inačica još ne zna: opis izdavača imenima letvi
	if t, ima := p.putRacuna(u.Opis); ima {
		return p.uLetvi(u.Letva, t)
	}
	o := opisVrste[u.Vrsta]
	return p.uLetvi(u.Letva, o.uvod+p.imena(strings.TrimPrefix(u.Opis, o.prefiks)))
}

// stoUlaza piše letvu bez mjerenja: od kad do kad, ili od kad je mjerni
// uređaj u kvaru, i što je zbog nje stalo.
func (p pisacUpozorenja) stoUlaza(u prognoza.Upozorenje) string {
	s := p.imeSIzvorom(u.Letva) + ": " + zastoBezMjerenja(u)
	if d := p.imenaDnevnih(u.Upitno, true); len(d) > 0 {
		s += ", pa dnevni model nije računao za " + nabroji(d)
	}
	if slices.ContainsFunc(u.Upitno, func(x prognoza.Upitno) bool { return x.Letva == u.Letva && x.OdSata == 0 }) {
		s += "; vrijednost u satu izdanja izračunata je iz uzvodnih letvi"
	}
	return s + "."
}

// zastoBezMjerenja kaže zašto letvi fali mjerenje i otkad: od kvara
// mjernog uređaja ili rupe, s krajem kad je završila.
func zastoBezMjerenja(u prognoza.Upozorenje) string {
	sat := func(h int64) string { return satUpozorenja(satOdEpohe(h)) }
	switch {
	case u.KvarOd > 0 && u.KvarDo > 0:
		return "mjerni uređaj je bio u kvaru " + odKvara(u) + " do " + sat(u.KvarDo)
	case u.KvarOd > 0:
		return "mjerni uređaj je u kvaru " + odKvara(u)
	case u.Zadnje > 0 && u.Sljedece > 0:
		return "nema mjerenja od zadnjeg očitanja " + sat(u.Zadnje) + " do " + sat(u.Sljedece)
	case u.Zadnje > 0:
		return "nema mjerenja od " + sat(u.Zadnje)
	}
	return "nema mjerenja"
}

// odKvara je početak kvara iz upozorenja, „od 15. 12. u 15 h”, a kad se zna
// samo da je kvar počeo najkasnije tada, „barem od …”.
func odKvara(u prognoza.Upozorenje) string {
	od := "od " + satUpozorenja(satOdEpohe(u.KvarOd))
	if u.KvarBaremOd {
		return "barem " + od
	}
	return od
}

// stoUzvodnog piše napomenu uzvodnog ispravka kako ju je izdavač napisao:
// uz letvu s izvorom mjerenja koje mjerenje fali i kako se zato računa
// dnevna prognoza Dunava, a bez letve da je ispravak digao prognozu.
func (p pisacUpozorenja) stoUzvodnog(u prognoza.Upozorenje) string {
	if u.Letva == "" {
		return recenica(velikoSlovo(p.imena(u.Opis)))
	}
	return recenica(p.imeSIzvorom(u.Letva) + ": " + p.imena(u.Opis))
}

// imenaDnevnih su upitne letve s dnevnom prognozom: ciljevi dnevnog modela
// (cilj true) ili srpske letve s prenesenom (cilj false).
func (p pisacUpozorenja) imenaDnevnih(upitno []prognoza.Upitno, cilj bool) []string {
	var out []string
	for _, x := range upitno {
		if x.Dnevno && jeDnevniCilj(x.Letva) == cilj {
			out = append(out, p.ime(x.Letva))
		}
	}
	return out
}

// upitno piše što je zbog upozorenja manje pouzdano: satna po dosezima, dnevna s danima.
func (p pisacUpozorenja) upitno(u prognoza.Upozorenje) string {
	if u.Vrsta == prognoza.VrstaKrivulja {
		return ""
	}
	dijelovi := []string{}
	if s := p.satnaUpitna(u.Upitno); s != "" {
		dijelovi = append(dijelovi, s)
	}
	if d := p.dnevnaUpitna(u); d != "" {
		dijelovi = append(dijelovi, d)
	}
	return strings.Join(dijelovi, " ")
}

// satnaUpitna kaže na koliko letvi satna prognoza može biti manje točna, i kad
// to počinje na prvoj i na zadnjoj. Svaka letva svoj broj ima na kartici. Doseg
// je najraniji mogući: namješteno kašnjenje vala, bez prozora prosjeka i
// ispravka po zadnjem mjerenju, koji ga samo odgađaju. Među letvama su i one
// koje lanac čita zbog uspora ili prijenosa, pa tekst ne kaže da do njih stiže
// baš ta voda.
func (p pisacUpozorenja) satnaUpitna(upitno []prognoza.Upitno) string {
	po := map[int][]string{}
	var dosezi []int
	n := 0
	for _, x := range upitno {
		if x.OdSata < 0 {
			continue
		}
		if _, bilo := po[x.OdSata]; !bilo {
			dosezi = append(dosezi, x.OdSata)
		}
		po[x.OdSata] = append(po[x.OdSata], p.ime(x.Letva))
		n++
	}
	if n == 0 {
		return ""
	}
	slices.Sort(dosezi)
	prvi, zadnji := dosezi[0], dosezi[len(dosezi)-1]
	if n == 1 {
		return "Prognoza može biti manje točna na letvi " + po[prvi][0] + ", " + najranijeOd(prvi) + "."
	}
	uvod := fmt.Sprintf("Prognoza može biti manje točna na %d %s u lancu, kad to do njih stigne: ",
		n, models.UzBrojHR(n, "letvi", "letve", "letvi"))
	if prvi == zadnji {
		return uvod + nabroji(po[prvi]) + " " + najranijeOd(prvi) + "."
	}
	return uvod + "prvo " + nabroji(po[prvi]) + ", " + najranijeOd(prvi) +
		", a zadnje " + nabroji(po[zadnji]) + ", " + najranijeOd(zadnji) + "."
}

// dnevnaUpitna piše dnevnu prognozu koja nije izdana ili može biti manje
// točna, i što tablica dana zato pokazuje.
func (p pisacUpozorenja) dnevnaUpitna(u prognoza.Upozorenje) string {
	ciljevi, prenesene := p.imenaDnevnih(u.Upitno, true), p.imenaDnevnih(u.Upitno, false)
	if dnevnaIzdana(u.Vrsta) {
		return recenicaDnevne(ciljevi, prenesene, "Dnevna prognoza može biti manje točna za ",
			"Prenesena dnevna prognoza može biti manje točna za ", "prenesena dnevna")
	}
	s := recenicaDnevne(ciljevi, prenesene, "Dnevne prognoze nema za ", "Prenesene dnevne prognoze nema za ", "prenesene dnevne")
	if s == "" {
		return ""
	}
	return s + p.daniBezDnevne(u.Upitno)
}

// dnevnaIzdana: uz ovu vrstu dnevna prognoza jest izdana, samo može biti manje
// točna: računata je bez kiše, iz rezerve ili iz rekonstruiranih sati izvan
// raspona provjere.
func dnevnaIzdana(vrsta string) bool {
	return vrsta == prognoza.VrstaKisa || vrsta == prognoza.VrstaRekonstrukcija || vrsta == prognoza.VrstaDnevnaRezerva
}

// daniBezDnevne kaže koje dane tablica za upitne letve pokazuje iz satne
// prognoze, a koji su prazni. Dane koje sve te letve ne pokazuju jednako
// piše uz letve koje ih tako pokazuju.
func (p pisacUpozorenja) daniBezDnevne(upitno []prognoza.Upitno) string {
	var letve []LetvaPrognoze
	for _, l := range p.letve {
		if slices.ContainsFunc(upitno, func(x prognoza.Upitno) bool { return x.Dnevno && x.Letva == l.Kod }) {
			letve = append(letve, l)
		}
	}
	dijelovi := slices.Concat(
		p.daniPoLetvama(letve, func(c CelijaDana) bool { return c.IzSatne }, "stoji satna (oznaka s)"),
		p.daniPoLetvama(letve, func(c CelijaDana) bool { return c.BezDnevne }, "bez vrijednosti"))
	if len(dijelovi) == 0 {
		return ""
	}
	return " U tablici " + strings.Join(dijelovi, ", ") + "."
}

// daniPoLetvama skuplja letve po danima kojima je ćelija označena, npr.
// „ned 11.10. i pon 12.10. stoji satna (oznaka s) za letvu Osijek”; kad
// iste dane imaju sve zadane letve, imena se ne pišu.
func (p pisacUpozorenja) daniPoLetvama(letve []LetvaPrognoze, oznacena func(CelijaDana) bool, sto string) []string {
	po := map[string][]string{} // dani → imena letvi
	var redom []string
	for _, l := range letve {
		dani := map[int]bool{}
		for k, d := range l.Dani {
			dani[k] = oznacena(d)
		}
		n := nabroji(p.naslovi(dani))
		if n == "" {
			continue
		}
		if _, bilo := po[n]; !bilo {
			redom = append(redom, n)
		}
		po[n] = append(po[n], p.ime(l.Kod))
	}
	out := make([]string, 0, len(redom))
	for _, n := range redom {
		out = append(out, n+" "+sto+zaLetve(po[n], len(letve)))
	}
	return out
}

// zaLetve imenuje letve uz dane, osim kad su to sve od njih ukupno.
func zaLetve(imena []string, ukupno int) string {
	switch {
	case len(imena) == ukupno:
		return ""
	case len(imena) == 1:
		return " za letvu " + imena[0]
	}
	return " za letve " + nabroji(imena)
}

// naslovi su naslovi dana označenih u skupu, redom.
func (p pisacUpozorenja) naslovi(dani map[int]bool) []string {
	var out []string
	for k, n := range p.dani {
		if dani[k] {
			out = append(out, n)
		}
	}
	return out
}

// krivulja nabraja letve izvan krivulje po veličini, s dosegom od kojeg.
func (p pisacUpozorenja) krivulja(upitno []prognoza.Upitno) string {
	po := map[string][]string{}
	for _, x := range upitno {
		ime := p.ime(x.Letva)
		if x.OdSata > 0 {
			ime += fmt.Sprintf(" od +%d h", x.OdSata)
		}
		po[x.Velicina] = append(po[x.Velicina], ime)
	}
	velicine := make([]string, 0, len(po))
	for v := range po {
		velicine = append(velicine, v)
	}
	slices.SortFunc(velicine, func(a, b string) int { return cmp.Compare(b, a) }) // vodostaj pa protok
	var dijelovi []string
	for _, v := range velicine {
		dijelovi = append(dijelovi, v+" "+nabroji(po[v]))
	}
	return strings.Join(dijelovi, "; ")
}

// oznacavaLetve javlja ide li upozorenje na karticu i natpis grafa letve: otvorena
// upozorenja i napomene odvojenog računa. Rječica ne zauzima traku na vrhu stranice,
// ali njezin račun koji je upitan to na svojoj kartici mora pisati.
func oznacavaLetve(u prognoza.Upozorenje) bool {
	return u.Tezina >= prognoza.TezinaUpozorenje || u.Vrsta == prognoza.VrstaOdvojeni
}

// oznaciLetve stavlja na karticu svake letve kojoj je prognoza upitna
// kratak redak s razlogom.
func (p pisacUpozorenja) oznaciLetve(u []prognoza.Upozorenje) {
	po := map[string][]string{}
	for _, x := range u {
		if !oznacavaLetve(x) {
			continue
		}
		for _, q := range x.Upitno {
			po[q.Letva] = append(po[q.Letva], p.naKartici(x, q))
		}
	}
	for i := range p.letve {
		p.letve[i].Upozorenje = strings.Join(po[p.letve[i].Kod], " ")
	}
}

// naKartici je redak kartice: što može biti manje točno i zašto.
func (p pisacUpozorenja) naKartici(u prognoza.Upozorenje, q prognoza.Upitno) string {
	return cmp.Or(glavaUpitnog(q.OdSata, dnevnaNaGrafu(u.Vrsta, q)), "Prognoza može biti manje točna") + p.uzrok(u) + "."
}

// uzrokUlaza je uzrok za letvu bez mjerenja: dok kvar mjernog uređaja
// traje, kvar; inače da mjerenja nema ili da ga dio fali.
func (p pisacUpozorenja) uzrokUlaza(u prognoza.Upozorenje) string {
	switch {
	case u.KvarOd > 0 && u.KvarDo == 0:
		return ", jer je mjerni uređaj letve " + p.ime(u.Letva) + " u kvaru"
	case u.Sljedece > 0:
		return ", jer letvi " + p.ime(u.Letva) + " fali dio mjerenja"
	}
	return ", jer " + p.ime(u.Letva) + " nema mjerenja"
}

// uzrok je kratko zašto, za karticu, kao nastavak rečenice.
func (p pisacUpozorenja) uzrok(u prognoza.Upozorenje) string {
	switch u.Vrsta {
	case prognoza.VrstaUlaz:
		return p.uzrokUlaza(u)
	case prognoza.VrstaRezerva:
		return ", jer se " + p.ime(u.Letva) + " računa iz rezerve"
	case prognoza.VrstaDrzi, prognoza.VrstaVrh:
		return ", jer se računa iz zadnjeg mjerenja letve " + p.ime(u.Letva)
	case prognoza.VrstaKisa:
		return ", jer prognoza računa bez kiše"
	case prognoza.VrstaRekonstrukcija:
		return ", jer mjerenja letve " + p.ime(u.Letva) + " nedostaju i procijenjena su iz susjednih letvi, a voda je izvan razine na kojoj je procjena provjerena"
	case prognoza.VrstaDnevni:
		return ", jer dnevni model nije računao"
	case prognoza.VrstaOdvojeni:
		return p.uzrokOdvojenih(u)
	}
	// Vrsta koju ova inačica ne zna: s izdavača novije inačice, ili vrsta
	// koje više nema (npr. „bez-tude”, Komárom bez mađarske prognoze). Razlog
	// se ne nagađa: stoji ime letve, a opis izdavača je u okviru upozorenja.
	if u.Letva != "" {
		return " zbog letve " + p.ime(u.Letva)
	}
	return " (vidi upozorenja uz izdanje)"
}

// uzrokOdvojenih je isti kratki razlog kao u glavnom lancu. Odvojeni račun ima samo
// jednu vrstu upozorenja, a razlog stoji na početku opisa izdavača.
func (p pisacUpozorenja) uzrokOdvojenih(u prognoza.Upozorenje) string {
	switch {
	case strings.HasPrefix(u.Opis, uvodRezerve):
		return ", jer se " + p.ime(u.Letva) + " računa iz rezerve"
	case strings.HasPrefix(u.Opis, uvodBezUlaza):
		return ", jer se računa iz zadnjeg mjerenja letve " + p.ime(u.Letva)
	case strings.HasPrefix(u.Opis, "nema mjerenja"):
		return ", jer " + p.ime(u.Letva) + " nema mjerenja"
	}
	return " zbog letve " + p.ime(u.Letva)
}

// nabroji spaja riječi zarezima, a zadnju s „i”.
func nabroji(s []string) string {
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " i " + s[len(s)-1]
}

// velikoSlovo piše prvo slovo velikim.
func velikoSlovo(s string) string {
	for i, r := range s {
		return strings.ToUpper(string(r)) + s[i+len(string(r)):]
	}
	return s
}

// letveUpozorenja su letve koje upozorenje imenuje: ona koja ne radi i one
// kojima je prognoza upitna.
func letveUpozorenja(u prognoza.Upozorenje) []string {
	out := []string{u.Letva}
	for _, q := range u.Upitno {
		out = append(out, q.Letva)
	}
	return out
}

// upozorenjaIzvoza su zastarjelost, poruka o nepročitanim dnevnim prognozama
// i otvorena upozorenja koja imenuju ijednu od zadanih letvi, za napomenu
// lista izvoza; svako u svom retku.
func upozorenjaIzvoza(data PrognozePageData, letve []LetvaPrognoze) string {
	s := neprazno(data.Zastarjelo, data.BezDnevnih, data.BezDijelova, data.NacinNeprocitan)
	for _, u := range data.Upozorenja {
		if slices.ContainsFunc(letve, func(l LetvaPrognoze) bool { return slices.Contains(u.letve, l.Kod) }) {
			s = append(s, "Upozorenje: "+strings.TrimSpace(u.Sto+" "+u.Upitno))
		}
	}
	if len(s) == 0 {
		return ""
	}
	return strings.Join(s, "\n") + "\n"
}

// upozorenjaSazetka su zastarjelost, poruka o nepročitanim dnevnim
// prognozama i sva otvorena upozorenja izdanja, za odlomak na početku
// sažetka; prazno kad ih nema. Letve koje imaju samo dnevnu prognozu tada
// nemaju ni svoj list, pa sažetak kaže i to.
func upozorenjaSazetka(data PrognozePageData) string {
	s := neprazno(data.Zastarjelo, data.BezDnevnih, data.BezDijelova, data.NacinNeprocitan)
	if data.BezDnevnih != "" {
		s = append(s, "Letve koje imaju samo dnevnu prognozu nisu u ovom izvozu.")
	}
	for _, u := range data.Upozorenja {
		s = append(s, strings.TrimSpace(u.Sto+" "+u.Upitno))
	}
	if len(s) == 0 {
		return ""
	}
	return "Upozorenja uz izdanje: " + strings.Join(s, " ")
}

// neprazno su zadani tekstovi bez praznih.
func neprazno(s ...string) []string {
	return slices.DeleteFunc(s, func(x string) bool { return x == "" })
}

// upitnoLetve je kratak redak bez imena za natpis grafa letve: od kojeg je
// dosega satna upitna i je li dnevna izdana; prazno kad je sve u redu.
func upitnoLetve(u []prognoza.Upozorenje, letva string) string {
	od, dnevna := -1, dnevnaBezOznake
	for _, x := range u {
		q, ima := upitnaLetva(x, letva)
		if !ima {
			continue
		}
		od = najranije(od, q.OdSata)
		dnevna = cmp.Or(dnevna, dnevnaNaGrafu(x.Vrsta, q))
	}
	return glavaUpitnog(od, dnevna)
}

// upitnaLetva nalazi letvu među upitnima upozorenja koje označava letve.
func upitnaLetva(u prognoza.Upozorenje, letva string) (prognoza.Upitno, bool) {
	i := slices.IndexFunc(u.Upitno, func(q prognoza.Upitno) bool { return q.Letva == letva })
	if i < 0 || !oznacavaLetve(u) {
		return prognoza.Upitno{}, false
	}
	return u.Upitno[i], true
}

// najranije je manji od dva dosega; −1 znači da dosega nema.
func najranije(a, b int) int {
	if b >= 0 && (a < 0 || b < a) {
		return b
	}
	return a
}

// dnevnaNaGrafu kaže što je s dnevnom prognozom letve zbog ovog upozorenja.
func dnevnaNaGrafu(vrsta string, q prognoza.Upitno) stanjeDnevne {
	switch {
	case !q.Dnevno:
		return dnevnaBezOznake
	case dnevnaIzdana(vrsta):
		return dnevnaManjeTocna
	}
	return dnevnaNijeIzdana
}

// natpisUpitnog dodaje natpisu grafa zašto je prognoza upitna.
func natpisUpitnog(upitno string) string {
	if upitno == "" {
		return ""
	}
	return " " + upitno + "."
}
