// Package propisi čita propise iz Narodnih novina i iz zalijepljenog teksta,
// dijeli ih na dijelove i slaže alate za pretragu i stalne adrese dijelova.
package propisi

import (
	"strings"
	"unicode"
)

// svedeniZnak pretvara slova s kvačicama i ćirilične dvojnike latiničnih
// slova u obična latinična slova. Ćirilični dvojnici dolaze u tekst NN
// kopiranjem i izgledaju isto kao latinica, a pretraga ih inače ne bi našla.
var svedeniZnak = map[rune]rune{
	'č': 'c', 'ć': 'c', 'š': 's', 'ž': 'z', 'đ': 'd',
	'о': 'o', 'а': 'a', 'е': 'e', 'с': 'c', 'р': 'p', 'х': 'x', 'і': 'i', 'ј': 'j',
	// mala slova ćiriličnih В, К, М, Н i Т (izgledaju kao latinična B, K, M, H, T)
	'в': 'b', 'к': 'k', 'м': 'm', 'н': 'h', 'т': 't',
}

// Svedi priprema tekst za pretragu: mala slova, bez kvačica (đ postaje d) i
// bez ćiriličnih dvojnika. Svaki znak postaje točno jedan znak, pa položaj
// pogotka u svedenom tekstu vrijedi i u izvornom.
func Svedi(s string) string {
	return strings.Map(func(r rune) rune {
		r = unicode.ToLower(r)
		if z, ok := svedeniZnak[r]; ok {
			return z
		}
		return r
	}, s)
}

// nastavci su padežni nastavci koje Korijen skida, najdulji prvi.
var nastavci = []string{"ama", "ima", "oga", "ome", "emu", "ega", "om", "em", "og", "eg", "oj", "ih", "im", "a", "e", "i", "o", "u"}

// najkraciKorijen je broj slova koji riječi ostaje nakon skidanja nastavka.
const najkraciKorijen = 4

// Korijen skida padežni nastavak sa svedene riječi, da „pripremnog stanja”
// nađe i „pripremno stanje”. Riječ od četiri slova ili kraća ostaje cijela,
// a nakon skidanja ostaju barem četiri slova.
func Korijen(r string) string {
	duljina := len([]rune(r))
	for _, n := range nastavci {
		if strings.HasSuffix(r, n) && duljina-len(n) >= najkraciKorijen {
			return strings.TrimSuffix(r, n)
		}
	}
	return r
}

// Korijeni rastavlja upit na svedene korijene riječi od barem tri znaka,
// bez ponavljanja, redom kako su upisane.
func Korijeni(upit string) []string {
	var out []string
	vidjeno := map[string]bool{}
	for _, r := range strings.FieldsFunc(Svedi(upit), nijeDioRijeci) {
		if len([]rune(r)) < 3 {
			continue
		}
		k := Korijen(r)
		if !vidjeno[k] {
			vidjeno[k] = true
			out = append(out, k)
		}
	}
	return out
}

func nijeDioRijeci(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

// KomadIsjecka je komad isječka iz teksta; Istaknuto je pogodak upita.
// UsredRecenice ima samo „…” na početku, kad isječak počinje usred
// rečenice; stranica ga ne pokazuje, a pomoćnik ga kaže riječima.
type KomadIsjecka struct {
	Tekst         string
	Istaknuto     bool
	UsredRecenice bool
}

// raspon su položaji [od, do) u runama.
type raspon struct{ od, do int }

// Isjecak vadi iz teksta oko sirina znakova oko mjesta gdje su sve riječi
// upita blizu jedna drugoj („pripremno stanje”), a kad takvog nema, oko
// prvog retka sa svim riječima ili oko prvog pogotka. Ističe svaki pogodak
// korijena, od početka riječi do njezina kraja. Isticanje je na izvornom
// tekstu, s kvačicama. Bez pogotka isječak je početak teksta; odrezan rub
// dobiva „…”. Kad rečenica ili stavak s pogotkom počinje najviše
// najviseDoPocetka znakova prije njega, isječak kreće od tog početka.
func Isjecak(tekst string, korijeni []string, sirina int) []KomadIsjecka {
	izvorno := []rune(tekst)
	sv := []rune(Svedi(tekst))
	pogoci := naciPogotke(sv, korijeni)
	p, odPocetka := prozor(izvorno, sredisteIsjecka(sv, korijeni, pogoci), sirina)
	kk := slaziKomade(izvorno, p, pogoci)
	if p.od > 0 && !odPocetka {
		kk[0].UsredRecenice = true
	}
	return kk
}

// blizina je najveći razmak u znakovima u kojem se riječi upita računaju
// kao jedan izraz
const blizina = 80

// sredisteIsjecka je položaj od kojeg isječak kreće: pogodak iza kojeg su
// sve riječi upita unutar blizine u istom retku, inače prvi pogodak u retku
// koji ima sve riječi, inače prvi pogodak
func sredisteIsjecka(sv []rune, korijeni []string, pogoci []raspon) int {
	if len(pogoci) == 0 {
		return 0
	}
	for _, p := range pogoci {
		if sviUnutar(sv, korijeni, p.od, krajBlizine(sv, p.od)) {
			return p.od
		}
	}
	if od, ok := prviURetkuSaSvima(sv, korijeni, pogoci); ok {
		return od
	}
	return pogoci[0].od
}

// prviURetkuSaSvima je prvi pogodak u prvom retku u kojem su sve riječi upita
func prviURetkuSaSvima(sv []rune, korijeni []string, pogoci []raspon) (int, bool) {
	for _, p := range pogoci {
		od := pocetakRetka(sv, p.od)
		if sviUnutar(sv, korijeni, od, krajRetka(sv, p.od)) {
			return p.od, true
		}
	}
	return 0, false
}

// pocetakRetka je položaj iza zadnjeg prijeloma retka prije do
func pocetakRetka(sv []rune, do int) int {
	for i := do; i > 0; i-- {
		if sv[i-1] == '\n' {
			return i
		}
	}
	return 0
}

// krajBlizine je kraj prozora blizine od pogotka na od: najviše blizina
// znakova, ne preko kraja retka i ne usred riječi, da prozor ne odreže
// riječ („pravovremeno” u „pravo”)
func krajBlizine(sv []rune, od int) int {
	return izaRijeci(sv, min(od+blizina, krajRetka(sv, od)))
}

// krajRetka je položaj prvog prijeloma retka od od, ili kraj teksta: izraz
// ne prelazi u sljedeću stavku
func krajRetka(sv []rune, od int) int {
	for i := od; i < len(sv); i++ {
		if sv[i] == '\n' {
			return i
		}
	}
	return len(sv)
}

// sviUnutar javlja počinje li svaki korijen neku riječ u sv[od:do]; oblik s
// oznakom cijele riječi mora biti cijela riječ
func sviUnutar(sv []rune, korijeni []string, od, do int) bool {
	for _, k := range korijeni {
		kk, cijela := BezOznake(k)
		if !rijecPocinje(sv[od:do], []rune(kk), od > 0 && !nijeDioRijeci(sv[od-1]), cijela) {
			return false
		}
	}
	return true
}

// ImaSveKorijene javlja počinje li svaki korijen neku riječ svedenog
// teksta. Pretraga u bazi traži korijen bilo gdje u tekstu, pa ovo odbacuje
// pogotke usred riječi („stanj” u „ispuštanja”).
func ImaSveKorijene(svedeno string, korijeni []string) bool {
	sv := []rune(svedeno)
	return sviUnutar(sv, korijeni, 0, len(sv))
}

// rijecPocinje javlja počinje li k neku riječ u sv; usredRijeci kaže da
// prvi znak sv nastavlja riječ s lijeve strane, a uz cijela k mora biti i
// cijela riječ
func rijecPocinje(sv, k []rune, usredRijeci, cijela bool) bool {
	for i := 0; i+len(k) <= len(sv); i++ {
		if (i == 0 && !usredRijeci || i > 0 && nijeDioRijeci(sv[i-1])) && string(sv[i:i+len(k)]) == string(k) &&
			(!cijela || i+len(k) == len(sv) || nijeDioRijeci(sv[i+len(k)])) {
			return true
		}
	}
	return false
}

// naciPogotke vraća poredane raspone riječi koje počinju korijenom, do kraja
// riječi, bez preklapanja.
func naciPogotke(sv []rune, korijeni []string) []raspon {
	oznaceno := make([]bool, len(sv))
	for _, k := range korijeni {
		kk, cijela := BezOznake(k)
		oznaciKorijen(sv, []rune(kk), cijela, oznaceno)
	}
	var out []raspon
	for i := 0; i < len(sv); i++ {
		if !oznaceno[i] {
			continue
		}
		od := i
		for i < len(sv) && oznaceno[i] {
			i++
		}
		out = append(out, raspon{od, i})
	}
	return out
}

// oznaciKorijen označi svaku riječ koja počinje korijenom, do kraja riječi.
func oznaciKorijen(sv, k []rune, cijela bool, oznaceno []bool) {
	if len(k) == 0 {
		return
	}
	for i := 0; i+len(k) <= len(sv); i++ {
		if i > 0 && !nijeDioRijeci(sv[i-1]) || string(sv[i:i+len(k)]) != string(k) {
			continue
		}
		kraj := izaRijeci(sv, i+len(k))
		if cijela && kraj != i+len(k) {
			continue
		}
		for j := i; j < kraj; j++ {
			oznaceno[j] = true
		}
	}
}

// najviseDoPocetka je koliko znakova prije pogotka isječak smije početi
// da bi krenuo od početka rečenice ili stavka
const najviseDoPocetka = 120

// prozor bira dio teksta od oko sirina znakova: od početka rečenice ili
// stavka s pogotkom kad je blizu (odPocetka), inače malo prije prvog
// pogotka. Kraj se reže na razmaku, da riječ ne ostane prepolovljena.
func prozor(t []rune, prvi, sirina int) (p raspon, odPocetka bool) {
	if sirina <= 0 || len(t) <= sirina {
		return raspon{0, len(t)}, true
	}
	if od, ima := pocetakRecenice(t, prvi, sirina); ima {
		do := min(od+sirina, len(t))
		if do < len(t) {
			do = ispred(t, do, prvi)
		}
		return raspon{od, do}, true
	}
	return prozorOkoPogotka(t, prvi, sirina), false
}

// prozorOkoPogotka počinje oko trećine širine prije prvog pogotka, na
// razmaku
func prozorOkoPogotka(t []rune, prvi, sirina int) raspon {
	od := max(prvi-sirina/3, 0)
	do := min(od+sirina, len(t))
	od = max(do-sirina, 0)
	if od > 0 {
		od = iza(t, od, prvi)
	}
	if do < len(t) {
		do = ispred(t, do, prvi)
	}
	return raspon{od, do}
}

// pocetakRecenice je najbliži početak rečenice ili stavka prije prvog
// pogotka, najviše najviseDoPocetka znakova (i dvije trećine širine)
// prije njega
func pocetakRecenice(t []rune, prvi, sirina int) (int, bool) {
	granica := max(prvi-min(najviseDoPocetka, sirina*2/3), 0)
	for i := prvi; i >= granica; i-- {
		if pocinjeRecenica(t, i) {
			return i, true
		}
	}
	return 0, false
}

// pocinjeRecenica: na i počinje tekst, redak, stavak „(2)” ili rečenica
// velikim slovom iza točke, uskličnika ili upitnika. Kratica („čl. 5.”)
// nije kraj rečenice, jer iza nje nije veliko slovo.
func pocinjeRecenica(t []rune, i int) bool {
	if i == 0 {
		return true
	}
	if unicode.IsSpace(t[i]) || !unicode.IsSpace(t[i-1]) {
		return false
	}
	j := prethodniZnak(t, i-1)
	if j < 0 || t[j] == '\n' || jeStavak(t, i) {
		return true
	}
	return strings.ContainsRune(".!?", t[j]) && unicode.IsUpper(t[i])
}

// prethodniZnak je položaj zadnjeg znaka koji nije razmak, na ili prije i;
// prijelom retka se vraća; -1 kad ga nema
func prethodniZnak(t []rune, i int) int {
	for ; i >= 0; i-- {
		if t[i] == '\n' || !unicode.IsSpace(t[i]) {
			return i
		}
	}
	return -1
}

// jeStavak: na i je oznaka stavka, „(1)” do „(99)”
func jeStavak(t []rune, i int) bool {
	j := i + 1
	for j < len(t) && j-i <= 2 && unicode.IsDigit(t[j]) {
		j++
	}
	return t[i] == '(' && j > i+1 && j < len(t) && t[j] == ')'
}

// iza pomiče početak isječka iza prvog razmaka, ali ne preko pogotka.
func iza(t []rune, od, granica int) int {
	for i := od; i < granica; i++ {
		if unicode.IsSpace(t[i]) {
			return i + 1
		}
	}
	return od
}

// ispred vraća kraj isječka na zadnji razmak, ali ne ispred pogotka.
func ispred(t []rune, do, granica int) int {
	for i := do; i > granica; i-- {
		if unicode.IsSpace(t[i-1]) {
			return i - 1
		}
	}
	return do
}

// slaziKomade reže prozor na obične i istaknute komade.
func slaziKomade(t []rune, p raspon, pogoci []raspon) []KomadIsjecka {
	var out []KomadIsjecka
	dodaj := func(od, do int, istaknuto bool) {
		if od < do {
			out = append(out, KomadIsjecka{Tekst: string(t[od:do]), Istaknuto: istaknuto})
		}
	}
	if p.od > 0 {
		out = append(out, KomadIsjecka{Tekst: "…"})
	}
	poz := p.od
	for _, r := range pogoci {
		od, do := max(r.od, p.od), min(r.do, p.do)
		if od >= do {
			continue
		}
		dodaj(poz, od, false)
		dodaj(od, do, true)
		poz = do
	}
	dodaj(poz, p.do, false)
	if p.do < len(t) {
		out = append(out, KomadIsjecka{Tekst: "…"})
	}
	return out
}

// izaRijeci je položaj iza riječi koja se nastavlja od od
func izaRijeci(sv []rune, od int) int {
	for od < len(sv) && !nijeDioRijeci(sv[od]) {
		od++
	}
	return od
}
