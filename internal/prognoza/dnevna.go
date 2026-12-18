package prognoza

// Dnevna prognoza za 1.–6. dan. Satni lanac pogađa prve dane i sat vrha, ali
// dalje od puta vode kroz lanac zna samo reći „ostat će kako je sad". Dnevni
// model gleda sve uzvodne letve odjednom, i to koliko rastu ili padaju, a uči
// se na stoljeću dnevnih srednjaka — pa zna kako se dunavski val tipično
// razvija i kad ga lanac još ne vidi.
//
// Provjeren je na valovima 2012.–2024. modelom naučenim samo na 1901.–2011.:
// na Iloku i Vukovaru pogreška dnevnog vrha 2.–4. dan upola je manja nego iz
// satnog lanca, a 5.–6. dan ostaje 25–36 cm, dok postojanost promaši sto i
// više. Batina 6. dan i dalje podcjenjuje: za to treba znati što je iznad
// Komároma.
//
// Prognoza je prosjek dviju metoda. Regresija na promjene i analogija —
// dvadeset pet najsličnijih dana iz povijesti, po razini i po tome kako su
// letve rasle — griješe na suprotne strane, pa im prosjek ima najmanju
// pristranost. Raspon je rasipanje onoga što se u tim analognim danima
// doista dogodilo: u mirnoj vodi uzak, u valu širok.

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"gocop/internal/models"
)

// ModelDnevni je oznaka pod kojom se dnevna prognoza zapisuje; ModelDnevniKisa
// kad je računata s kišom (palom i prognoziranom), da se u svakom izdanju i
// izvozu vidi s čime je vrijednost dobivena. Nastavak „-uzv” znači da je
// računata s uzvodnim ispravkom (UzvodniIspravak), da se izdanja s njim i
// bez njega mogu uspoređivati. Program oznaku nigdje ne tumači, nego je samo
// zapisuje i prenosi, pa je i stariji čvorovi primaju bez promjene u prikazu.
const (
	ModelDnevni        = "dnevni-1"
	ModelDnevniKisa    = "dnevni-1-kisa"
	ModelDnevniUzv     = "dnevni-1-uzv"
	ModelDnevniKisaUzv = "dnevni-1-kisa-uzv"
)

// DnevniDosezi je koliko se dana unaprijed prognozira.
const DnevniDosezi = 6

// DnevnihAnalogija je koliko se najsličnijih dana iz povijesti uzima.
var DnevnihAnalogija = 25

// DnevniUdioRegresije je udio linearne regresije u spoju dviju procjena;
// ostatak nosi srednjak analogija. Analogije vrh velikog vala vuku prema
// srednjem danu, jer rijetkoj velikoj kiši nema dovoljno sličnih dana: na 11
// dravskih valova 2012.–2023. (naučeno do 2012., kiša iz arhive) vrh Botova
// 2.–6. dan sam srednjak analogija promaši 64, 102, 119, 156 i 143 cm, sama
// regresija 33, 68, 87, 111 i 104, pola-pola 48, 85, 102, 134 i 123. Sama
// regresija pak s pravim prognozama kiše 2024.–2026. pojačava njihovu
// pogrešku 4.–6. dan (Botovo 37 → 40 cm preko svih dana, na mađarskim
// izdanjima 25, 34, 36 → 32, 41, 43). Tri četvrtine regresije zadržava
// dobitak prvih dana (Donji Miholjac 1. dan 7 → 5, Belišće 6 → 4), 4.–6. dan
// ne gubi (Botovo 38, Aljmaš 35 → 34), a vrh Botova hvata za 8–12 cm bolje
// (41, 76, 94, 122 i 114). Težinske analogije, manji broj analogija i veća
// težina kiše u udaljenosti ne mijenjaju ništa. Alat provjeri-dnevnu i
// usporedi-dnevnu imaju kotačić -udio-regresije.
var DnevniUdioRegresije = 0.75

// DnevneAnalogijeTezinske kaže da se analogije usrednjavaju s težinom
// obrnuto razmjernom udaljenosti, umjesto običnim srednjakom. Pokusni kotačić.
var DnevneAnalogijeTezinske = false

// DnevniRezimKise je udio dana (kvantil) iznad kojega dan po zbroju kiše —
// pala tri dana i prognozirana četiri, po svim međuslivovima — ulazi u
// zaseban, treći režim regresije, bez obzira na razinu; 0 isključuje.
// Pokusni kotačić: na 11 dravskih valova 2012.–2023. sa savršenom kišom
// režim 0,9 vrh Botova 4.–6. dan skida s 94, 122 i 114 na 80, 105 i 88 cm,
// ali s pravim prognozama kiše 2024.–2026. je preko svih dana 1–2 cm
// lošiji, a prema mađarskoj prognozi Belišće 30 → 33, Osijek 64 → 70 i
// Aljmaš 62 → 67 cm 6. dan: dobitak postoji samo kad je prognoza kiše
// dobra, pa ne ulazi.
var DnevniRezimKise = 0.0

// DnevneKvadratneKise dodaje regresiji kvadrate značajki kiše, da veća kiša
// smije dizati vodu više nego razmjerno; u udaljenost analogija ne ulaze.
// Pokusni kotačić: sa savršenom kišom vrh Botova 2.–6. dan 28, 70, 80, 109 i
// 85 cm (bolje od 41, 76, 94, 122 i 114), s pravim prognozama preko svih
// dana jasno lošije (Botovo 6. dan 38 → 43), pa ne ulazi.
var DnevneKvadratneKise = false

// DnevniRasponMnozitelj množi standardno odstupanje analogija da raspon
// dnevnog modela cilja isti udio kao satni lanac (UdioURasponu): jedno
// odstupanje pokriva 68 %, a 70 % traži 1,04 odstupanja pri normalnoj
// raspodjeli. Izmjereno na valovima 2012.–2024., raspon od jednog odstupanja
// pokrivao je 66–92 %, više na bliskim danima — množitelj ga ne kvari.
const DnevniRasponMnozitelj = 1.04

// DnevniCilj je letva i letve iz kojih se njezin dnevni vodostaj prognozira.
type DnevniCilj struct {
	Letva string
	Ulazi []string
	// Slivovi su međuslivovi (oznake iz registra slivova) čija oborina ulazi
	// u značajke: kiša koja je pala, a nijedna letva je još ne vidi. Prazno
	// znači bez oborine.
	Slivovi []string
	// NajmanjeDana je koliko dana sa svim ulazima model treba da bi se učio;
	// nula znači NajmanjeDanaDnevnog. Letva iz zapisa smije manje
	// (NajmanjeDanaZapisa).
	NajmanjeDana int `json:",omitempty"`
	// PorastUlaza dodaje značajke koje vide dulji porast: za svaku letvu
	// promjenu od sedmog do trećeg dana unatrag, a za uzvodne letve i
	// današnju razinu. Na Dunavu uz uzvodni ispravak tako je greška vrha
	// velikog vala manja za četvrtinu do polovinu, a prosječna greška i lažni
	// porasti nisu veći. Uključuje se kvačicom u bloku „dnevni”.
	PorastUlaza bool `json:",omitempty"`
}

// NajmanjeDanaDnevnog je koliko dana sa svim ulazima traži dnevni model letve
// upisane u programu.
const NajmanjeDanaDnevnog = 3000

// NajmanjeDanaZapisa je isto za letvu iz zapisa, kojoj je arhiva često kraća.
// Izmjereno 22. 11. 2026. na četiri letve s dugom arhivom: učenje na zadnjih
// 900 do 950 dana daje na godini koju model nije vidio isti promašaj kao učenje
// na cijeloj arhivi. Ispod toga visoka voda nema 200 dana za svoj pravac, pa
// model ionako odustaje. Kraće učenje možda nije vidjelo veliki val; to piše
// uz probu (NatpisKratkoUcenje).
const NajmanjeDanaZapisa = 900

// najmanjeDana je granica dana učenja ovog cilja.
func (c DnevniCilj) najmanjeDana() int {
	if c.NajmanjeDana > 0 {
		return c.NajmanjeDana
	}
	return NajmanjeDanaDnevnog
}

// DnevniCiljevi su letve s dnevnom prognozom, redom kako voda teče. Nizvodno
// od Batine ulazi i Drava, jer ušće stoji između.
//
// Na Dravi je dobitak manji nego na Dunavu. Učeno do 2012. i mjereno na
// dravskim valovima 2012.–2024., Botovu Borl i Letenye skidaju pogrešku
// dnevnog vrha 1. dan s 46 cm satnog lanca na 21, a 2. dan sa 139 na 79 —
// ali od 3.–4. dana veliki val ostaje podcijenjen, jer nastaje iz kiše koju
// još nijedna letva ne vidi. Lavamünd ne dodaje ništa povrh Borla. Belišću,
// Donjem Miholjcu i Osijeku satni lanac prva 3–4 dana pogađa bolje; dnevni
// im vrijedi za 5.–6. dan, gdje postojanosti prepolovi pogrešku.
//
// Muru nosi Mursko Središće, a ne Letenye. Na istoj provjeri Botovu daje
// 17,9, 30,6, 39,4 i 52,5 cm pogreške 1., 2., 3. i 6. dan, prema 18,9, 31,0,
// 39,9 i 52,9 s Letenyeom; oba zajedno ne dodaju ništa. Niz mu je potpuniji
// (11 dravskih valova prema 8), a letva je naša i javna, pa dnevna prognoza
// Drave ne čeka mađarske podatke. Letenye ostaje vrh satnog lanca, s
// budućnošću iz svojeg dnevnog modela (VrhoviIzDnevnog).
//
// Na Dravi ulazi i oborina međuslivova uzvodno od cilja (registar slivova):
// kiša koja je pala, a nijedna letva je još ne vidi, i prognozirana kiša
// sljedećih dana. Provjereno na dravskim valovima 2012.–2024. modelom
// naučenim 1990.–2011.: sama pala kiša skida pogrešku vrha 5. i 6. dana u
// Osijeku sa 70 i 108 cm na 54 i 71, u Belišću s 80 i 119 na 60 i 94, u
// Donjem Miholjcu sa 110 i 172 na 86 i 141; sa stvarnom budućom kišom
// umjesto prognoze (gornja granica) Botovo 3.–6. dan pada sa 90, 134, 156 i
// 166 na 62, 74, 100 i 96, Belišće 6. dan na 70, Donji Miholjac na 92.
// S arhiviranim prognozama Open-Meteo 2024.–2026. (učeno do 2023.) Botovo
// preko svih dana 3.–6. dan: bez prognoze kiše 33, 40, 44, 46 cm, s pravom
// prognozom 24, 28, 32, 37, sa savršenom 24, 27, 29, 29 — prognoza donese
// gotovo sve do 4. dana, pola 6. dana. 1.–2. dan se ne mijenja. Bez oborine
// (nema je uživo, ili je registar prazan) ide inačica bez nje.
//
// Na Dunavu ulaze međuslivovi H (Komárom → Budimpešta, s Váhom, Hronom i
// Ipeľom), I (Budimpešta → Mohács) i J (Mohács → Aljmaš bez Drave). Dunavske
// dnevne ulaze imamo tek od 2000-ih, pa je provjera samo 2024.–2026. (učeno do
// 2023.), sa stvarnom budućom kišom: Batina 4.–6. dan 23, 37 i 50 cm → 21, 30 i
// 39; Aljmaš 23, 34, 45 → 21, 28, 35; Vukovar 17, 26, 35 → 16, 22, 28; Ilok 16,
// 24, 33 → 16, 21, 27. Prva tri dana lošija su za pola do jedan centimetar.
// Dravski međuslivovi uz dunavske nizvodnim letvama ne pomažu.
//
// Letenye je vrh satnog lanca Mure; njegov dnevni model iz Murskog Središća i
// kiše nad Murom (B) daje lancu budućnost vrha umjesto mađarske prognoze
// (VrhoviIzDnevnog).
//
// Mura ima svoju dnevnu prognozu: Mursko Središće samo iz vlastite razine i
// kiše nad Murom (uzvodno nema satne letve), Goričan, Letenye i Kotoriba iz
// uzvodnih. Goričan je naša letva nasuprot Letenyeu (isti rkm, javni izvor,
// satni niz od 1982.) i u dnevnom modelu nosi Kotoribu; Letenye ostaje vrh
// satnog lanca Botova. Na 2024.–2026. s tada izdanim prognozama kiše,
// pogreška 1.–6. dan: Mursko Središće 9, 13, 15, 17, 18 i 21 cm (postojanost
// 14–28), Goričan 7, 14, 15, 19, 20 i 23 (postojanost 14–31), Kotoriba 11,
// 18, 20, 23, 26 i 29 (postojanost 18–41).
// Osijek nosi uspor Dunava, pa uz dravske ulaze dobiva i mađarske dunavske
// letve (Mohács, Budimpešta, Komárom), koje val vide dva-tri dana prije
// Batine, te dunavsku kišu H, I, J. Provjereno 2024.–2026. modelom naučenim
// do 2024. s tada izdanim prognozama kiše: pogreška preko svih dana 4.–6.
// dan 32, 37 i 42 cm → 29, 34 i 38; na 28 mađarskih izdanja 5.–6. dan 70 i
// 81 → 60 i 67 (njihovih 58 i 62).
//
// Komárom i Budimpešta imaju dnevni model da kiša uđe u satni lanac Dunava
// (UgadjanjeCvorova): Komárom iz vlastite razine i kiše gornjeg Dunava i
// Morave (N, M, L, K, O; austrijske letve dnevno imamo tek od 2012.),
// Budimpešta iz Komároma i kiše H i N.
//
// Wildungsmauer je vrh satnog lanca Dunava; njegov dnevni model iz
// Kienstocka, Achleitena i kiše i snijega uzvodnih međuslivova (O iznad
// Hofkirchena, K Inn, L Traun i Enns, M do Wildungsmauera) daje lancu
// budućnost vrha (VrhoviIzDnevnog). Međuslivovi N i H leže nizvodno od
// Wildungsmauera, pa ovdje ne ulaze.
var DnevniCiljevi = []DnevniCilj{
	{Letva: "mursko-sredisce", Ulazi: nil, Slivovi: []string{"B"}},
	{Letva: "gorican", Ulazi: []string{"mursko-sredisce"}, Slivovi: []string{"B"}},
	{Letva: "letenye", Ulazi: []string{"mursko-sredisce"}, Slivovi: []string{"B"}},
	{Letva: "kotoriba", Ulazi: []string{"gorican", "mursko-sredisce"}, Slivovi: []string{"B"}},
	{Letva: "botovo", Ulazi: []string{"mursko-sredisce", "borl-i"}, Slivovi: []string{"A", "B", "C"}},
	{Letva: "terezino-polje", Ulazi: []string{"botovo", "mursko-sredisce", "borl-i"}, Slivovi: []string{"A", "B", "C", "D"}},
	{Letva: "donji-miholjac", Ulazi: []string{"terezino-polje", "botovo", "mursko-sredisce", "borl-i"}, Slivovi: []string{"A", "B", "C", "D", "E"}},
	{Letva: "belisce", Ulazi: []string{"donji-miholjac", "terezino-polje", "botovo", "borl-i"}, Slivovi: []string{"A", "B", "C", "D", "E", "F"}},
	{Letva: "osijek", Ulazi: []string{"belisce", "donji-miholjac", "botovo", "aljmas", "mohacs", "budapest", "komarom"}, Slivovi: []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J"}},
	{Letva: "wildungsmauer", Ulazi: []string{"kienstock", "achleiten"}, Slivovi: []string{"O", "K", "L", "M"}},
	{Letva: "komarom", Ulazi: nil, Slivovi: []string{"N", "M", "L", "K", "O"}},
	{Letva: "budapest", Ulazi: []string{"komarom"}, Slivovi: []string{"H", "N"}},
	{Letva: "batina", Ulazi: []string{"komarom", "budapest", "mohacs"}, Slivovi: []string{"H", "I", "J"}},
	{Letva: "aljmas", Ulazi: []string{"komarom", "budapest", "mohacs", "batina", "osijek", "donji-miholjac"}, Slivovi: []string{"H", "I", "J"}},
	{Letva: "vukovar", Ulazi: []string{"komarom", "budapest", "mohacs", "batina", "osijek", "donji-miholjac"}, Slivovi: []string{"H", "I", "J"}},
	{Letva: "ilok", Ulazi: []string{"komarom", "budapest", "mohacs", "batina", "osijek", "donji-miholjac"}, Slivovi: []string{"H", "I", "J"}},
}

// KratakDnevniNiz su letve kojima dnevni niz počinje tek 2012.: Wildungsmauer
// i njegovi ulazi Kienstock i Achleiten. Kao ulaz drugoj letvi skratili bi joj
// učenje na godine od 2012., pa bi ispale poplave 2002. i 2006. Zato ih
// obrazac dnevnog modela nudi samo letvi koja i sama ima kratak niz.
var KratakDnevniNiz = map[string]bool{"wildungsmauer": true, "kienstock": true, "achleiten": true}

// VrhoviIzDnevnog su vrhovi satnog lanca kojima budućnost daje naš dnevni
// model; tuđu prognozu lanac ne čita (Odluke (22. 10. 2026.)). Provjereno na 28
// mađarskih izdanja 2024.–2026. modelom naučenim prije njih: naš dnevni model
// Letenyea (Mursko Središće + kiša nad Murom, tada izdana prognoza kiše)
// griješi 13, 22, 18, 22, 30 i 24 cm za 1.–6. dan, njihova prognoza Letenyea
// 13, 23, 28, 37, 42 i 50. Kad dnevni model vrhu ne da budućnost, vrh drži
// zadnje mjerenje.
//
// Wildungsmauer, vrh lanca Komároma, budućnost dobiva od 12. 12. 2026.
// Mađarsku prognozu Komároma naš dnevni model Dunava ne dostiže, ali lanac
// nije s njom ni uspoređen, nego s vrhom koji drži zadnje mjerenje: na
// izdanjima 2023.–2026. (lanac namješten do 2023.) Komárom i Budimpešta kad
// gornji Dunav raste do 3. dana manje podbacuju, a kad opada manje
// prebacuju; kod ravne vode su malo lošiji. Mohács se ne mijenja. Bez kiše
// budućnost vrha u zbroju nije pomagala, pa je Wildungsmauer dobiva samo iz
// modela s kišom (VrhoviSamoSKisom). Produženje lanca uzvodno do Hofkirchena
// i Passaua donosi tek nekoliko sati izmjerene vode, a uz budućnost vrha ne
// dodaje ništa.
//
// Goričan je vrh lanca Botova u protoku: dnevna prognoza vodostaja ide kroz
// njegovu krivulju protoka, kao i sve dnevne vrijednosti letvi s krivuljom.
var VrhoviIzDnevnog = map[string]bool{"letenye": true, "gorican": true, "wildungsmauer": true}

// VrhoviSamoSKisom su vrhovi iz VrhoviIzDnevnog kojima budućnost daje samo
// dnevni model s kišom; bez kiše drže zadnje mjerenje.
var VrhoviSamoSKisom = map[string]bool{"wildungsmauer": true}

// DnevneRezerve su drugi ulazi dnevnog modela za istu letvu, redom kojim se
// uzimaju kad glavni ulaz nema zadnja četiri dana. Borl I (ARSO) zna
// zakazati danima; Varaždin je između Borla i Botova, dnevni niz ima od
// 1900. i javna je letva uživo. Svaka rezerva je zaseban naučen model.
//
// Bez Botova Terezino Polje, Donji Miholjac, Belišće i Osijek računaju se
// iz rezerve s Donjom Dubravom umjesto Botova (Odluke (18. 12. 2026.)).
// Donja Dubrava je ispod HE Dubrava, uzvodno od ušća Mure. Dnevni model
// čita njezin vodostaj, iz arhive i uživo, i uzima samo njegove dnevne
// promjene.
// Na provjeri 2022.–2026. (učeno do 2022.) rezerva griješi gotovo kao glavni
// model: preko svih dana 1.–6. dan najviše 1,1 cm više (Osijek 2. dan), a
// na danima visoke vode (iznad VisokaVoda) najviše 2,5 cm više, Terezino
// Polje 1. dan ±16,7 prema ±14,2 cm.
//
// Budimpešta (vizugy.hu, a s njom i DanubeHIS) zna danima ne objaviti
// mjerenja, a tada dnevni model Dunava i Osijeka nije računao. Rezerva je
// najprije Dunaföldvár (nizvodno, bliže Batini), pa Esztergom (uzvodno);
// obje imaju dnevni niz od 1901. Nagymaros i Vác javljaju se uživo, ali u
// arhivi nemaju povijesti (Odluke (30. 11. 2026.)).
//
// Bez Osijeka Aljmaš, Vukovar i Ilok računaju se iz rezerve s Belišćem
// umjesto Osijeka (Odluke (18. 12. 2026.)). Na provjeri 2022.–2026. (učeno
// do 2022.) rezerva griješi preko svih dana 1.–6. dan najviše 0,3 cm više
// od glavnog modela, a na danima visoke vode (iznad VisokaVoda) najviše
// 1,1 cm više, Aljmaš 5. dan ±38,0 prema ±36,9 cm. Uzvodni ispravak
// rezervi ne pripada, pa njegove tablice ostaju kakve jesu.
var DnevneRezerve = map[string][][]string{
	"botovo":         {{"mursko-sredisce", "varazdin"}},
	"terezino-polje": {{"botovo", "mursko-sredisce", "varazdin"}, umjesto("terezino-polje", "botovo", "donja-dubrava")},
	"donji-miholjac": {{"terezino-polje", "botovo", "mursko-sredisce", "varazdin"}, umjesto("donji-miholjac", "botovo", "donja-dubrava")},
	"belisce":        {{"donji-miholjac", "terezino-polje", "botovo", "varazdin"}, umjesto("belisce", "botovo", "donja-dubrava")},
	"osijek":         append(bezBudimpeste("belisce", "donji-miholjac", "botovo", "aljmas", "mohacs", "budapest", "komarom"), umjesto("osijek", "botovo", "donja-dubrava")),
	"batina":         bezBudimpeste("komarom", "budapest", "mohacs"),
	"aljmas":         append(bezBudimpeste("komarom", "budapest", "mohacs", "batina", "osijek", "donji-miholjac"), umjesto("aljmas", "osijek", "belisce")),
	"vukovar":        append(bezBudimpeste("komarom", "budapest", "mohacs", "batina", "osijek", "donji-miholjac"), umjesto("vukovar", "osijek", "belisce")),
	"ilok":           append(bezBudimpeste("komarom", "budapest", "mohacs", "batina", "osijek", "donji-miholjac"), umjesto("ilok", "osijek", "belisce")),
}

// RezerveBudimpeste su letve koje u rezervama dnevnog modela redom
// zamjenjuju Budimpeštu.
var RezerveBudimpeste = []string{"dunafoldvar", "esztergom"}

// bezBudimpeste su rezerve ulaza: isti ulazi, a umjesto Budimpešte redom
// RezerveBudimpeste.
func bezBudimpeste(ulazi ...string) [][]string {
	var out [][]string
	for _, z := range RezerveBudimpeste {
		r := slices.Clone(ulazi)
		r[slices.Index(r, "budapest")] = z
		out = append(out, r)
	}
	return out
}

// umjesto je rezerva letve: ulazi njezina glavnog dnevnog modela, a na
// mjestu letve stari letva novi.
func umjesto(letva, stari, novi string) []string {
	c, _ := ciljIzPrograma(letva)
	r := slices.Clone(c.Ulazi)
	r[slices.Index(r, stari)] = novi
	return r
}

// jeRezerva javlja je li inačica cilja jedna od njegovih rezervi.
func jeRezerva(c DnevniCilj) bool {
	return slices.ContainsFunc(DnevneRezerve[c.Letva], func(r []string) bool { return slices.Equal(r, c.Ulazi) })
}

// Inacice vraća cilj i njegove rezerve kao zasebne ciljeve, redom: glavni pa
// rezerve, a kad cilj ima oborinu, za njima isti redom bez oborine — jer
// rezerva s oborinom vrijedi više od glavnog ulaza bez nje. Glavni s
// porastom ulaza i bez oborine zadržava porast, jer porast vidi val i kad
// prognoza kiše ne stigne; i s oborinom i bez nje odmah mu slijedi isti bez
// porasta.
func (c DnevniCilj) Inacice() []DnevniCilj {
	out := saBezPorasta(nil, c)
	for _, r := range DnevneRezerve[c.Letva] {
		out = append(out, DnevniCilj{Letva: c.Letva, Ulazi: r, Slivovi: c.Slivovi})
	}
	if len(c.Slivovi) > 0 {
		out = saBezPorasta(out, DnevniCilj{Letva: c.Letva, Ulazi: c.Ulazi, PorastUlaza: c.PorastUlaza})
		for _, r := range DnevneRezerve[c.Letva] {
			out = append(out, DnevniCilj{Letva: c.Letva, Ulazi: r})
		}
	}
	return out
}

// saBezPorasta dodaje cilj, a kad on uči i iz porasta ulaza, za njim i isti
// bez porasta, za letvu kojoj fali dan od prije tjedan dana.
func saBezPorasta(out []DnevniCilj, c DnevniCilj) []DnevniCilj {
	out = append(out, c)
	if c.PorastUlaza {
		c.PorastUlaza = false
		out = append(out, c)
	}
	return out
}

// DnevniBezKiseDoDana je do kojeg dana (uključivo) letva uzima inačicu bez
// kiše iako model s kišom radi. Goričan i Letenye su vrhovi satnog lanca
// Botova, pa njihova prva dva dana ulaze izravno u prognozu. Ondje kiša
// kvari: onu vodu letve već vide. Mjereno s kišom poznatom u trenutku
// izdanja (2024.–2026., model naučen do 2023., prave prognoze kiše), preko
// svih dana 1. i 2. dan: Goričan 9,8 i 19,4 cm bez kiše prema 11,1 i 21,1 s
// kišom, Letenye 10,8 i 20,1 prema 12,4 i 22,0; na vrhovima Goričana
// 2012.–2024. 2. dan 68 prema 72. Od 3. dana kiša pomaže (Goričan 23,8 →
// 19,7).
var DnevniBezKiseDoDana = map[string]int{"gorican": 2, "letenye": 2}

// SastaviBezKise zamjenjuje prve dane prognoze modela s kišom prognozom
// inačice bez kiše iz istog popisa, kad letva to traži (DnevniBezKiseDoDana).
// Bez takve inačice, ili kad ona ne može računati, vraća d kakav jest.
func SastaviBezKise(d []DnevnaIzdana, m *DnevniModel, modeli []*DnevniModel, satni map[string]Niz,
	oborine map[string]DnevniNiz, sada int64) []DnevnaIzdana {
	do := DnevniBezKiseDoDana[m.Cilj.Letva]
	if do == 0 || len(m.Cilj.Slivovi) == 0 {
		return d
	}
	for _, b := range modeli {
		if b == nil || len(b.Cilj.Slivovi) > 0 {
			continue
		}
		bez, err := PrognozirajDnevno(b, satni, oborine, sada)
		if err != nil {
			continue
		}
		po := map[int]DnevnaIzdana{}
		for _, x := range bez {
			po[x.Dan] = x
		}
		out := append([]DnevnaIzdana(nil), d...)
		for i, x := range out {
			if y, ima := po[x.Dan]; ima && x.Dan >= 1 && x.Dan <= do {
				out[i].Vrijednost, out[i].Dolje, out[i].Gore, out[i].Model = y.Vrijednost, y.Dolje, y.Gore, y.Model
			}
		}
		return out
	}
	return d
}

// BezOborine javlja da inačica nema oborinu, a glavni cilj je ima.
func (c DnevniCilj) BezOborine() bool {
	if len(c.Slivovi) > 0 {
		return false
	}
	for _, g := range CiljeviDnevnog() {
		if g.Letva == c.Letva {
			return len(g.Slivovi) > 0
		}
	}
	return false
}

// DnevnaOdDana kaže od kojeg dana na pregledu vrijednost daje dnevni model;
// prije toga satni lanac. Granica je ondje gdje je provjera na valovima
// pokazala da dnevni počinje pogađati bolje: na Dunavu je satni lanac bolji
// samo prvi dan, a na Dravi dulje, jer ondje satni lanac nosi i istjecanje
// HE Dubrava; granice su određene dok je vrh Letenye još nosio mađarsku
// prognozu. Satni lanac seže do 96 sati, pa dalje od toga ionako stoji
// dnevni.
//
// Botovo, Donji Miholjac i Belišće prelaze ranije (Odluke (22. 10. 2026.)):
// pri visokoj vodi 2024.–2026., s tada izdanim prognozama kiše, dnevni model
// pobjeđuje lanac od 2., 3. i 4. dana (Botovo 2. dan 24,7 prema 27,7 cm).
// Model ispuštanja HE Dubrava i HE Varaždin za veliku vodu nema, pa vrh
// dravskog lanca tada drži zadnje istjecanje i val od kiše ne vidi.
var DnevnaOdDana = map[string]int{
	"batina": 2, "aljmas": 2, "vukovar": 2, "ilok": 2,
	"botovo": 2, "terezino-polje": 3, "donji-miholjac": 3, "belisce": 4, "osijek": 5,
}

// DnevnaOdDanaNiska je isto za nisku i srednju vodu: vodostaj u satu
// izdavanja nije iznad VisokaVoda. Usporedba oba modela prema izmjerenom u
// ciljnom satu (siječanj 2024. – rujan 2026., modeli naučeni prije, dnevni s
// tada izdanim prognozama kiše): na niskoj i srednjoj vodi dnevni model na
// Dravi pogađa bolje već od 1. ili 2. dana — satni lanac nosi dnevni val
// elektrana, koji u 7 h ne znači ništa (Terezino Polje 1. dan 27,9 prema
// 13,1 cm) — a na Vukovaru i Iloku satni je bolji i 2. dan (Ilok 5,3 prema
// 6,6). Pri visokoj vodi vrijedi DnevnaOdDana.
var DnevnaOdDanaNiska = map[string]int{
	"batina": 2, "aljmas": 2, "vukovar": 3, "ilok": 3,
	"botovo": 1, "terezino-polje": 1, "donji-miholjac": 1, "belisce": 2, "osijek": 2,
}

// VisokaVoda je 75. percentil dnevnih vodostaja 2016.–2025. (cm): iznad
// njega vrijedi DnevnaOdDana, ispod DnevnaOdDanaNiska.
var VisokaVoda = map[string]float64{
	"batina": 229, "aljmas": 274, "vukovar": 240, "ilok": 267,
	"botovo": 151, "terezino-polje": -181, "donji-miholjac": 86, "belisce": 203, "osijek": 68,
}

// UgadjanjeLetve su letve na kojima prikaz nije ni satni lanac ni dnevni
// model, nego oboje zajedno (Odluke (22. 10. 2026.)): osnova je dnevni
// model, a satni lanac je ugađanje s težinom TezinaLanca, pri svakom
// vodostaju. Mjereno 22. 10. 2026. bolje od prijelaza s jednoga na drugi: na
// živim izdanjima od 26. 9. za 0,3–0,5 cm u prosjeku, a na 76–87 valova po
// letvi od 2012. (dnevni model naučen do 2011.) pri visokoj vodi za 0,4–2,0
// cm i 4. dan za 2–5 cm, pri niskoj i srednjoj za 0,8–2,8 cm. U vrhu vala 3.
// dan Batina prebacuje 4–5 cm više nego uz prijelaz, jer satni lanac u vrhu
// ide previsoko; malo previsoko je prihvaćeno, bez posebnog pravila. Na
// Dravi je ugađanje bilo lošije (kaskada HE), pa ondje ostaje prijelaz dok se
// ne popravi model ispuštanja.
var UgadjanjeLetve = []string{"batina", "aljmas", "vukovar", "ilok"}

// cvoroviTezine su sati unaprijed i težina satnog lanca u njima; između se
// ide pravocrtno. Od 6. do 72. sata lanac i dnevni model dijele otprilike
// pola-pola, a od 96. do 144. sata lanac nosi 0,4. Osam namještenih čvorova
// do 96. sata nije davalo ništa više od jedne težine (razlika do 0,03 cm).
//
// Do 12. 12. 2026. lanac je do 96. sata nestajao, pa je 4.–6. dan bio samo
// dnevni model. Kad je gornji Dunav rastao, vrh je u prognozi na Mohácsu i
// od Batine do Iloka stizao u prosjeku oko pola dana kasnije nego na rijeci,
// a 5. i 6. dan prognoza je bila preniska. Mjereno je na jutarnjim
// izdanjima 2023.–2026. s dnevnim modelima naučenima prije svake godine, uz
// porast uzvodnih letvi u dnevnom modelu Batine–Iloka: s lancem do 144.
// sata vrh kasni oko pet sati manje, 5. i 6. dan nisu preniski, a greška
// 4.–6. dana je ista ili manja. Vrh tada zna biti malo previsok, što je
// prihvaćeno (Odluke (12. 12. 2026.)). Težina 0,56 i iza 72. sata vrh je
// pokazivala jednako rano, ali nizvodno od Drave još više; 0,3 je na
// Mohácsu bila malo preniska. Bez prognoze kiše vrh i dalje kasni, jer tada
// ni vrh satnog lanca na Wildungsmaueru ne zna za val koji tek dolazi.
var cvoroviTezine = [][2]float64{{0, 1}, {6, 0.56}, {72, 0.56}, {96, 0.4}, {144, 0.4}}

// cvoroviKomaroma su težine lanca na Komáromu: kao na letvama ugađanja do
// 72. sata, a do 96. sata lanac nestaje. Dulji lanac Komárom kvari (vidi
// UgadjanjeCvorova).
var cvoroviKomaroma = [][2]float64{{0, 1}, {6, 0.56}, {72, 0.56}, {96, 0}}

// TezinaLanca je težina satnog lanca h sati unaprijed na letvama ugađanja.
func TezinaLanca(h int) float64 { return tezinaIzCvorova(cvoroviTezine, h) }

// tezinaIzCvorova je težina u satu h, pravocrtno između čvorova; iza
// zadnjeg čvora lanca nema.
func tezinaIzCvorova(cvorovi [][2]float64, h int) float64 {
	x := float64(h)
	for i := 1; i < len(cvorovi); i++ {
		a, b := cvorovi[i-1], cvorovi[i]
		if x <= b[0] {
			return a[1] + (x-a[0])/(b[0]-a[0])*(b[1]-a[1])
		}
	}
	return 0
}

// UgadjanjeCvorova su karike satnog lanca kojima se ugađanje radi u samom
// lancu (Odluke (22. 10. 2026.)): njihova vrijednost unaprijed je dnevni model
// s kišom i satni lanac zajedno, težinom lanca iz čvorova, pa nizvodne letve
// tu kišu dobivaju kroz lanac. Kiša kao ulaz u pojedinu vezu nije pomogla
// (susjedne letve su 3–18 sati jedna od druge, pa je voda već na uzvodnoj);
// pomaže kiša koja tek dolazi u rijeku.
//
// Mjereno 22. 10. 2026. puštanjem lanca kroz izdanja s dnevnim modelima
// naučenima prije njih. Na 1.881 izdanju 2024.–2026. (učeno do 2023., kiša
// kakva je tada bila prognozirana) srednji promašaj za 96 h: Komárom 36,3 →
// 29,5 cm, Budimpešta 30,5 → 29,6, Mohács 19,5 → 17,0, Batina 18,9 → 16,2; za
// 72 h Mohács 14,0 → 11,5 i Batina 12,6 → 11,5. Kad voda raste 30 cm i više,
// Komárom 96 h 67 → 45, Batina 28,5 → 23,3. Na 8.063 izdanja 2012.–2026.
// (učeno do 2011., kiša koja je pala) Batina 96 h 22,1 → 19,0. Prvih 48 sati
// se ne mijenja.
//
// Mana: kad kiša digne prognozu za 20 cm i više, Batina za 96 h u prosjeku
// prebaci 14 cm, a lanac je u istim izdanjima podbacivao 15 (2024.–2026.,
// 142 izdanja). Isto rade i dnevni modeli Batine i Aljmaša na kiši nakon
// suhih dana; ovo samo čini da i mađarske letve pokazuju isto.
//
// Komárom do 72. sata ima težinu kao letve ugađanja; s ranijim ulaskom
// dnevnog modela Komárom je bio malo bolji, ali Batina i Mohács lošiji i
// češće previsoki. Težina Komároma do 96. sata pada na nulu: odande je
// prikaz dnevni model, pa tablica, graf i lanac pokazuju isto. Dulje
// zadržan lanac Komárom kvari: kad gornji Dunav raste, lanac iza 96. sata
// podbacuje više od dnevnog modela, jer vrh lanca na Wildungsmaueru u
// velikom valu ostaje prenizak i uz kišu koja je doista pala (mjereno i
// 12. 12. 2026.).
//
// Budimpešti lanac već nosi Komárom, pa ostaje jači, i to do 144. sata
// (DosegLanca), od 12. 12. 2026. Na izdanjima 2023.–2026. Budimpešta tako od
// 4. do 6. dana bolje prati i porast i opadanje, a malo lošija je samo kod
// ravne vode kad nema kiše.
var UgadjanjeCvorova = map[string][][2]float64{
	"komarom":  cvoroviKomaroma,
	"budapest": {{0, 1}, {6, 0.8}, {72, 0.8}, {144, 0.8}},
}

// DosegLanca su letve čiji se satni lanac računa i izdaje dalje od zadanih
// 96 sati, u satima. Budimpešti lanac ugađanja vrijedi do 144. sata
// (UgadjanjeCvorova), a letvama ugađanja i letvama između njih
// (MedjuletveDunava u webu) lanac ide uz dnevni model do 144. sata
// (TezinaLanca), od Dunaföldvára do Iloka, da uzdužni profil iza 96. sata
// nema grba. Ostale letve uzvodno računaju se onoliko koliko treba, ali se
// izdaju samo do 96. sata. Promašaji ovih letvi mjere se do istog sata
// (ProvjeriUnatrag), pa ispravak i raspon vrijede i iza 96. sata.
var DosegLanca = map[string]int{
	"budapest": 144, "dunafoldvar": 144, "paks": 144, "baja": 144, "dunaszekcso": 144, "mohacs": 144,
	"batina": 144, "siga": 144, "petres": 144, "aljmas": 144, "dalj": 144, "vukovar": 144,
	"sotin": 144, "mohovo": 144, "ilok": 144,
}

// TezinaCvora je težina satnog lanca h sati unaprijed na karici s ugađanjem
// u lancu; ok je false za letvu koja nije takva karika.
func TezinaCvora(letva string, h int) (w float64, ok bool) {
	c, ok := UgadjanjeCvorova[letva]
	if !ok {
		return 0, false
	}
	return tezinaIzCvorova(c, h), true
}

// Ugadja javlja ima li letva ugađanje. Imaju ga i karike s ugađanjem u lancu
// (UgadjanjeCvorova) i srpske letve kojima se prognoza prenosi samo s letvi s
// ugađanjem (Bezdan, Apatin, Bačka Palanka): one su ista voda uz pomak, pa
// moraju pokazivati isto što i izvor.
func Ugadja(letva string) bool {
	if _, ima := UgadjanjeCvorova[letva]; ima || slices.Contains(UgadjanjeLetve, letva) {
		return true
	}
	for _, p := range PreneseneLetve {
		if p.Letva == letva {
			return len(p.Izvori) > 0 && !slices.ContainsFunc(p.Izvori, func(l string) bool { return !slices.Contains(UgadjanjeLetve, l) })
		}
	}
	return false
}

// DnevnaOdDanaZa vraća od kojeg dana dnevni model daje vrijednost, prema
// vodostaju letve u satu izdavanja (imaSada false: kao pri visokoj vodi).
// vrh je najviši vodostaj satnog lanca u izdanju: letvi kojoj je to u zapisu
// uključeno (VisokaPoVrhuLancaLetve) dan za visoku vodu vrijedi i kad vrh
// prijeđe granicu, iako je vodostaj u satu izdavanja ispod nje.
func DnevnaOdDanaZa(letva string, sada float64, imaSada bool, vrh float64, imaVrh bool) int {
	if niskaVodaIzdanja(letva, sada, imaSada, vrh, imaVrh) {
		if d, ima := OdDanaNiskeLetve(letva); ima {
			return d
		}
	}
	d, _ := DnevnaOdDanaLetve(letva)
	return d
}

// niskaVodaIzdanja javlja vrijedi li za izdanje dan niske i srednje vode:
// vodostaj u satu izdavanja nije iznad granice, a nije ni vrh satnog lanca kad
// letva gleda i njega.
func niskaVodaIzdanja(letva string, sada float64, imaSada bool, vrh float64, imaVrh bool) bool {
	g, ima := VisokaVodaLetve(letva)
	if !ima || !imaSada || sada > g {
		return false
	}
	return !imaVrh || vrh <= g || !VisokaPoVrhuLancaLetve(letva)
}

// DnevniUlazi su letve koje dnevni model čita, a koje nisu i same njegov cilj.
func DnevniUlazi() []string {
	cilj := map[string]bool{}
	for _, c := range CiljeviDnevnog() {
		cilj[c.Letva] = true
	}
	vidjeno := map[string]bool{}
	var out []string
	for _, c := range CiljeviDnevnog() {
		for _, in := range c.Inacice() {
			for _, u := range in.Ulazi {
				if !cilj[u] && !vidjeno[u] {
					vidjeno[u] = true
					out = append(out, u)
				}
			}
		}
	}
	return out
}

// DnevniNiz je dnevni vodostaj: redni broj dana → cm. Značajke gledaju samo
// razmake među danima, pa brojanje može početi bilo gdje.
type DnevniNiz map[int64]float64

// DnevniModel je naučeni model jedne letve.
type DnevniModel struct {
	Cilj     DnevniCilj
	prag     float64 // razina iznad koje vrijedi zasebna regresija za visoku vodu
	pragKise float64 // zbroj kiše iznad kojega vrijedi treći režim; 0 kad ga nema
	koef     [DnevniDosezi + 1][3][]float64
	uzorci   []dnevniUzorak
	sd       []float64
}

// kvadratiOd je prva kvadratna značajka kiše (iza svih linearnih); jednako
// duljini značajki kad kvadrata nema.
func (m *DnevniModel) kvadratiOd() int {
	n := m.oborinaOd() + len(m.Cilj.Slivovi)*len(OborinskiDani)
	if OborinaUnaprijed {
		n += len(m.Cilj.Slivovi) * len(OborinskiDaniUnaprijed)
	}
	return n
}

// zbrojKise je mjera kišnog dana za treći režim: po svakom međuslivu pala
// kiša tri dana i prognozirana četiri.
func (m *DnevniModel) zbrojKise(x []float64) float64 {
	var z float64
	po := len(OborinskiDani)
	if OborinaUnaprijed {
		po += len(OborinskiDaniUnaprijed)
	}
	for i := 0; i < len(m.Cilj.Slivovi); i++ {
		o := m.oborinaOd() + i*po
		if o+1 < len(x) {
			z += x[o+1] // tri dana unatrag
		}
		if OborinaUnaprijed && o+len(OborinskiDani)+1 < len(x) {
			z += x[o+len(OborinskiDani)+1] // četiri dana unaprijed
		}
	}
	return z
}

// rezim bira regresiju za dan: 2 kad je kišni, inače 1 pri visokoj vodi, 0 inače.
func (m *DnevniModel) rezim(x []float64) int {
	if m.pragKise > 0 && m.zbrojKise(x) >= m.pragKise {
		return 2
	}
	if x[1] >= m.prag {
		return 1
	}
	return 0
}

// Uzoraka je koliko je dana ušlo u učenje.
func (m *DnevniModel) Uzoraka() int { return len(m.uzorci) }

// oborinaOd je prva značajka oborine: iza jedinice, razine cilja i dviju
// promjena po letvi.
func (m *DnevniModel) oborinaOd() int { return 2 + 2*len(m.Cilj.letve()) }

type dnevniUzorak struct {
	x  []float64
	y  [DnevniDosezi + 1]float64 // promjena cilja k dana unaprijed
	ok [DnevniDosezi + 1]bool
}

// letve su cilj pa ulazi, redom kojim ulaze u značajke.
func (c DnevniCilj) letve() []string { return append([]string{c.Letva}, c.Ulazi...) }

// OborinaKljuc je ključ pod kojim dnevna oborina međusliva stoji među
// dnevnim nizovima, uz letve: „oborina:A”.
func OborinaKljuc(sliv string) string { return "oborina:" + sliv }

// OborinaUnaprijedKljuc je ključ niza iz kojega se uči buduća kiša međusliva
// kad pala dolazi iz drugog izvora nego prognoza; bez njega vrijedi OborinaKljuc.
func OborinaUnaprijedKljuc(sliv string) string { return "oborina-unaprijed:" + sliv }

// OborinskiDani su prozori, u danima, u kojima se oborina međusliva zbraja u
// značajke: jučerašnja kiša, kiša zadnja tri dana i zadnjeg tjedna. Kratki
// prozor nosi val koji tek kreće, dugi zasićenost tla.
var OborinskiDani = []int{1, 3, 7}

// OborinskiDaniUnaprijed su prozori prognozirane kiše: zbroj sljedeća dva,
// četiri i šest dana. Model se uči na kiši koja je doista pala (savršena
// prognoza iz arhive), a uživo dobiva prognozu s Open-Meteo — pa je
// provjera iz arhive gornja granica onoga što prognoza kiše može dati.
var OborinskiDaniUnaprijed = []int{2, 4, 6}

// OborinaUnaprijed uključuje prognoziranu kišu u značajke; isključuje se
// samo za usporedbu u provjeri.
var OborinaUnaprijed = true

// PrognozaKise, kad je zadana, daje kišu međusliva za dan t+d kakva je bila
// prognozirana na dan t (d = 1 …), umjesto kiše koja je poslije doista pala.
// Služi provjeri na arhiviranim prognozama; uživo je nil, jer ondje
// buduće dane nosi sam niz.
var PrognozaKise func(sliv string, t int64, d int) (float64, bool)

// OborinaKorijen kaže ulazi li oborina u značajke kao korijen zbroja: velike
// kiše su rijetke i teške u repu, a korijen ih primakne ostalima.
var OborinaKorijen = false

// OborinaTezinaKNN je težina značajki oborine u udaljenosti analogija; 1 kao
// promjene letvi, 0 znači da analogije oborinu ne gledaju (samo regresija).
// Mjereno na dravskim valovima 2012.–2024.: s 1 su 1.–2. dan lošiji za
// 1–2 cm nego bez oborine, s 0 se gubi trećina dobitka 5.–6. dana; polovica
// zadrži dobitak, a 1.–2. dan vrati na staro.
var OborinaTezinaKNN = 0.5

// DnevneZnacajke slaže značajke za dan t: razinu cilja, pa za svaku letvu
// promjenu zadnjeg dana i promjenu u dva dana prije toga. Promjene ne ovise o
// nuli letve, a nula se kroz stoljeće i mijenjala. Za svaki međusliv cilja
// slijede zbrojevi oborine po prozorima; dan bez oborine za koji međusliv
// nema značajke, pa učenje s oborinom počinje gdje oborina počinje.
func DnevneZnacajke(c DnevniCilj, nizovi map[string]DnevniNiz, t int64) ([]float64, bool) {
	x := []float64{1}
	for i, l := range c.letve() {
		n := nizovi[l]
		a, ok1 := n[t]
		b, ok2 := n[t-1]
		d, ok3 := n[t-3]
		if !ok1 || !ok2 || !ok3 {
			return nil, false
		}
		if i == 0 {
			x = append(x, a)
		}
		x = append(x, a-b, b-d)
	}
	for _, s := range c.Slivovi {
		n := nizovi[OborinaKljuc(s)]
		// Buduća kiša uči se iz niza u mjerilu prognoze kad ga ima: pala
		// smije biti izmjerena (SPARTACUS), a prognoza Open-Meteo je u mjerilu
		// reanalize, pa bi učenje na izmjerenoj budućoj kiši krivo vagnulo.
		nu, ima := nizovi[OborinaUnaprijedKljuc(s)]
		if !ima {
			nu = n
		}
		for _, dana := range OborinskiDani {
			var zbroj float64
			for d := 0; d < dana; d++ {
				v, ok := n[t-int64(d)]
				if !ok {
					return nil, false
				}
				zbroj += v
			}
			if OborinaKorijen {
				zbroj = math.Sqrt(zbroj)
			}
			x = append(x, zbroj)
		}
		if !OborinaUnaprijed {
			continue
		}
		for _, dana := range OborinskiDaniUnaprijed {
			var zbroj float64
			for d := 1; d <= dana; d++ {
				var v float64
				var ok bool
				if PrognozaKise != nil {
					v, ok = PrognozaKise(s, t, d)
				} else {
					v, ok = nu[t+int64(d)]
				}
				if !ok {
					return nil, false
				}
				zbroj += v
			}
			if OborinaKorijen {
				zbroj = math.Sqrt(zbroj)
			}
			x = append(x, zbroj)
		}
	}
	return dodatneZnacajke(x, c, nizovi, t)
}

// dodatneZnacajke dodaje iza kiše kvadrate kiše (DnevneKvadratneKise) i
// porast ulaza (DnevniCilj.PorastUlaza), kad su uključeni.
func dodatneZnacajke(x []float64, c DnevniCilj, nizovi map[string]DnevniNiz, t int64) ([]float64, bool) {
	if DnevneKvadratneKise {
		od := 2 + 2*len(c.letve())
		n := len(x)
		for i := od; i < n; i++ {
			x = append(x, x[i]*x[i]/100)
		}
	}
	if c.PorastUlaza {
		return znacajkePorastaUlaza(x, c, nizovi, t)
	}
	return x, true
}

// znacajkePorastaUlaza dodaje na kraj značajki porast svake letve od sedmog
// do trećeg dana unatrag, a uz porast uzvodne letve i njezinu razinu. Stoje
// iza kiše, pa ih analogije važu kao kišu (OborinaTezinaKNN); tako su i
// mjerene. Dan bez sedmog dana unatrag nema značajki.
func znacajkePorastaUlaza(x []float64, c DnevniCilj, nizovi map[string]DnevniNiz, t int64) ([]float64, bool) {
	for i, l := range c.letve() {
		n := nizovi[l]
		d, ok1 := n[t-3]
		h, ok2 := n[t-danaPorastaUlaza]
		if !ok1 || !ok2 {
			return nil, false
		}
		x = append(x, d-h)
		if i > 0 {
			x = append(x, n[t])
		}
	}
	return x, true
}

// danaPorastaUlaza je najstariji dan unatrag koji traže značajke porasta ulaza.
const danaPorastaUlaza = 7

// danaUnatrag je koliko dnevnih srednjaka, s današnjim, značajke cilja traže.
func (c DnevniCilj) danaUnatrag() int {
	if c.PorastUlaza {
		return danaPorastaUlaza + 1
	}
	return 4
}

// OborinskaTocka je kvazi-kišomjer iz registra slivova: kojem međuslivu
// pripada i s kojom težinom u njemu sudjeluje.
type OborinskaTocka struct {
	Code   string
	Sliv   string
	Tezina float64
	// SlivMjesta je, kod stvarnog kišomjera (KisomjeriKise), međusliv u kojem
	// kišomjer stoji; iz njega je kiša za sate bez mjerenja i za iduće dane.
	SlivMjesta string
	// Pojas je visinski pojas izvedene točke iz registra; treba ga samo
	// proba snijega (PojasiTocaka), pa ga živi rad ne čita.
	Pojas string
	// Visina je visina točke, a SrednjaVisina srednja visina dijela sliva
	// koji točka predstavlja (m); 0 kad ih registar nema. Iz njih se
	// temperatura svodi na visinu sliva (PostavkeSnijega.ZaTocku).
	Visina, SrednjaVisina float64
}

// SlivoviUPrognozi vraća međuslivove čija oborina ulazi u dnevnu prognozu i,
// za svaki, letve kojima ulazi, redom kako voda teče.
func SlivoviUPrognozi() map[string][]string {
	out := map[string][]string{}
	for _, c := range CiljeviDnevnog() {
		for _, s := range c.Slivovi {
			out[s] = append(out[s], c.Letva)
		}
	}
	return out
}

// UlaziUPrognozu javlja čita li dnevni model oborinu ove točke, a kad ne,
// zašto — isti uvjeti kao OborinskeTocke i DnevneOborine.
func UlaziUPrognozu(stvarni, aktivan bool, sliv string, tezina float64, slivovi map[string][]string) (bool, string) {
	switch {
	case stvarni:
		return false, "pravi kišomjer ne ulazi u kišu međusliva; model letve ga može uzeti zasebno (Prognoze, Model, Računi letvi)"
	case !aktivan:
		return false, "točka nije aktivna"
	case sliv == "":
		return false, "točka nije u međuslivu"
	case tezina <= 0:
		return false, "točka nema težinu u međuslivu"
	case len(slivovi[sliv]) == 0:
		return false, "kiša međusliva " + sliv + " ne ulazi u dnevnu prognozu"
	}
	return true, ""
}

// OborinskeTocke čita aktivne izvedene točke iz registra (gocop.db).
// Stvarni kišomjeri mjere samo svoje mjesto i ne ulaze u oborinu sliva.
func OborinskeTocke(registar *sql.DB) ([]OborinskaTocka, error) {
	r, err := registar.Query(`SELECT code, sliv, COALESCE(tezina, 0) FROM kisomjeri
		WHERE aktivan = 1 AND sliv <> '' AND vrsta <> 'stvarni'`)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out []OborinskaTocka
	for r.Next() {
		var t OborinskaTocka
		if err := r.Scan(&t.Code, &t.Sliv, &t.Tezina); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	err = r.Err()
	if err == nil {
		err = dopuniVisine(registar, out)
	}
	return out, err
}

// dopuniVisine upisuje točkama visinu i srednju visinu iz registra. Registar
// bez tih stupaca (stara baza) ostavlja ih na nuli.
func dopuniVisine(registar *sql.DB, tocke []OborinskaTocka) error {
	r, err := registar.Query(`SELECT code, COALESCE(visina, 0), COALESCE(srednja_visina, 0) FROM kisomjeri`)
	if err != nil {
		if strings.Contains(err.Error(), "no such column") {
			return nil
		}
		return err
	}
	defer r.Close()
	visine := map[string][2]float64{}
	for r.Next() {
		var code string
		var v [2]float64
		if err := r.Scan(&code, &v[0], &v[1]); err != nil {
			return err
		}
		visine[code] = v
	}
	for i := range tocke {
		v := visine[tocke[i].Code]
		tocke[i].Visina, tocke[i].SrednjaVisina = v[0], v[1]
	}
	return r.Err()
}

// OborinskiIzvor je odakle živi rad uzima oborinu: točke s težinama iz
// registra i satni nizovi zadnjih dana (oborine.db).
type OborinskiIzvor struct {
	Tocke []OborinskaTocka
	// Satne vraća oborinu po kišomjeru i satu (mm) za sate od–do, uključivo.
	Satne func(od, do int64) (map[string]map[int64]float64, error)
	// Kisomjeri su stvarni kišomjeri (KisomjeriKise) koje model letve iz zapisa
	// smije uzeti kao ulaz, a Izmjerene njihova izmjerena kiša po kišomjeru i
	// satu (mm) za sate od–do. Bez njih kiše kišomjera nema.
	Kisomjeri []OborinskaTocka
	Izmjerene func(od, do int64) (map[string]map[int64]float64, error)
	// Snijeg je satni snijeg i temperatura zraka točaka, a ZalihaSnijega
	// zaliha snijega točke na početku dana UTC (ZalihaSnijega.NaPocetku).
	// S njima model dobiva kišu i otopljeni snijeg, kao u učenju
	// (DnevneOborine); bez njih oborinu kakva je pala.
	Snijeg        SatniSnijeg
	ZalihaSnijega func(tocka string, dan int64) (float64, error)
	// SnijegNaTlu je dnevni SNOWGRID točke od dana od do dana do
	// (isključivo), za poravnanje zalihe (ZalihaSnijega.SnijegNaTlu); bez
	// njega se ne ravna.
	SnijegNaTlu func(tocka string, od, do int64) (map[int64]float64, error)
}

// OborineOkoSada slaže dnevnu oborinu međuslivova za živu prognozu, kao
// DnevniIzSatnog: dan 0 je zbroj 24 sata koji završavaju u satu izdavanja,
// dan -1 prethodna 24 sata i tako unatrag dana, a dan +1 sljedeća 24 sata iz
// prognoze i tako unaprijed dana. Dan kojem na točki fali ijedan sat izostaje
// s te točke; međusliv dobiva dan kad ima barem polovicu težine. Ključevi su
// OborinaKljuc(sliv). S izvorom snijega oborina je kiša i otopljeni snijeg
// (satneOkoSada), a bez njega (BezSnijega) kakva je pala.
func OborineOkoSada(iz *OborinskiIzvor, sada int64, unatrag, unaprijed int) (map[string]DnevniNiz, error) {
	out := map[string]DnevniNiz{}
	if iz == nil || len(iz.Tocke) == 0 || iz.Satne == nil {
		return out, nil
	}
	satne, err := iz.satneOkoSada(sada-int64(24*unatrag)+1, sada+int64(24*unaprijed))
	if err != nil {
		return nil, err
	}
	type dio struct{ zbroj, tezina float64 }
	poSlivu := map[string]map[int64]*dio{}
	ukupno := map[string]float64{}
	for _, t := range iz.Tocke {
		if t.Tezina <= 0 {
			continue
		}
		ukupno[t.Sliv] += t.Tezina
		n := satne[t.Code]
		for d := -(unaprijed); d < unatrag; d++ {
			kraj := sada - int64(24*d)
			var s float64
			k := 0
			for h := kraj - 23; h <= kraj; h++ {
				if v, ima := n[h]; ima {
					s += v
					k++
				}
			}
			if k < 24 {
				continue
			}
			m := poSlivu[t.Sliv]
			if m == nil {
				m = map[int64]*dio{}
				poSlivu[t.Sliv] = m
			}
			z := m[int64(-d)]
			if z == nil {
				z = &dio{}
				m[int64(-d)] = z
			}
			z.zbroj += t.Tezina * s
			z.tezina += t.Tezina
		}
	}
	for sliv, m := range poSlivu {
		n := DnevniNiz{}
		for d, z := range m {
			if z.tezina >= ukupno[sliv]/2 {
				n[d] = z.zbroj / z.tezina
			}
		}
		out[OborinaKljuc(sliv)] = n
	}
	iz.dodajKisomjere(out, satne, sada, unatrag, unaprijed)
	return out, nil
}

// DnevneOborine slaže dnevni ulaz oborine po međuslivu iz arhive: težinski
// srednjak dnevnih zbrojeva kišomjera međusliva, u mm, s modelom snijega
// (kiša i otopljeni snijeg, vidi KorakSnijega). Dan ulazi kad ga ima barem
// polovica težine međusliva; težine se svedu na one prisutne. Ključevi su
// OborinaKljuc(sliv), da nizovi stanu uz letve u istu mapu. Snijeg ide po
// primijenjenim postavkama (PostavkeSnijegaURadu).
func DnevneOborine(arhiva *sql.DB, tocke []OborinskaTocka) (map[string]DnevniNiz, error) {
	return dnevneOborine(arhiva, tocke, PostavkeSnijegaURadu())
}

// UkupneDnevneOborine je DnevneOborine bez modela snijega: oborina kakva je
// pala, za pragove kartice „Jače oborine”.
func UkupneDnevneOborine(arhiva *sql.DB, tocke []OborinskaTocka) (map[string]DnevniNiz, error) {
	return dnevneOborine(arhiva, tocke, PostavkeSnijega{})
}

// dnevneOborine je DnevneOborine s postavkama snijega p; isključene daju
// oborinu kakva je pala.
func dnevneOborine(arhiva *sql.DB, tocke []OborinskaTocka, p PostavkeSnijega) (map[string]DnevniNiz, error) {
	poTocki := make([]map[int64]float64, len(tocke))
	for i, t := range tocke {
		if t.Tezina <= 0 {
			continue
		}
		var err error
		if poTocki[i], err = dnevnaOborinaTocke(arhiva, t.Code, p.ZaTocku(t)); err != nil {
			return nil, err
		}
	}
	return srednjakSlivova(tocke, poTocki), nil
}

// dioSliva je zbroj oborine točaka međusliva jednog dana, s težinom točaka
// koje ga imaju.
type dioSliva struct{ zbroj, tezina float64 }

// srednjakSlivova je težinski srednjak dnevnih nizova točaka (poTocki, istim
// redom kao tocke) po međuslivu; točka bez težine ne ulazi.
func srednjakSlivova(tocke []OborinskaTocka, poTocki []map[int64]float64) map[string]DnevniNiz {
	poSlivu := map[string]map[int64]*dioSliva{}
	ukupno := map[string]float64{}
	for i, t := range tocke {
		if t.Tezina <= 0 {
			continue
		}
		ukupno[t.Sliv] += t.Tezina
		m := poSlivu[t.Sliv]
		if m == nil {
			m = map[int64]*dioSliva{}
			poSlivu[t.Sliv] = m
		}
		for d, v := range poTocki[i] {
			z := m[d]
			if z == nil {
				z = &dioSliva{}
				m[d] = z
			}
			z.zbroj += t.Tezina * v
			z.tezina += t.Tezina
		}
	}
	return nizoviSlivova(poSlivu, ukupno)
}

// nizoviSlivova slaže dnevne nizove međuslivova: dan ulazi kad ga ima barem
// polovica težine međusliva.
func nizoviSlivova(poSlivu map[string]map[int64]*dioSliva, ukupno map[string]float64) map[string]DnevniNiz {
	out := map[string]DnevniNiz{}
	for sliv, m := range poSlivu {
		n := DnevniNiz{}
		for d, z := range m {
			if z.tezina >= ukupno[sliv]/2 {
				n[d] = z.zbroj / z.tezina
			}
		}
		out[OborinaKljuc(sliv)] = n
	}
	return out
}

// DnevniIzArhive čita dnevne srednjake vodostaja iz arhive.
func DnevniIzArhive(arhiva *sql.DB, letva string) (DnevniNiz, error) {
	r, err := arhiva.Query(`SELECT vrijeme, vrijednost FROM spoj
		WHERE letva = ? AND velicina = 'vodostaj' AND korak = 'dnevni'`, letva)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	n := DnevniNiz{}
	for r.Next() {
		var t int64
		var v float64
		if err := r.Scan(&t, &v); err != nil {
			return nil, err
		}
		// Dnevni zapis stoji na ponoći po lokalnom vremenu; pola dana
		// pomaka svodi ga na njegov datum bez obzira na ljetno računanje.
		n[(t+43200)/86400] = v
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	// Dan kojeg u dnevnom nizu nema, a satnih ima dovoljno, dobiva srednjak
	// satnih po lokalnom danu. Letenye u dnevnom nizu 2004.–2017. ima tek
	// 120–320 dana na godinu, a satni mu je potpun od 1984.
	s, err := arhiva.Query(`SELECT vrijeme, vrijednost FROM spoj
		WHERE letva = ? AND velicina = 'vodostaj' AND korak = 'satni'`, letva)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	type zbroj struct {
		s float64
		n int
	}
	satni := map[int64]*zbroj{}
	for s.Next() {
		var t int64
		var v float64
		if err := s.Scan(&t, &v); err != nil {
			return nil, err
		}
		lok := time.Unix(t, 0).In(models.Zagreb)
		d := time.Date(lok.Year(), lok.Month(), lok.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400
		if _, ima := n[d]; ima {
			continue
		}
		z := satni[d]
		if z == nil {
			z = &zbroj{}
			satni[d] = z
		}
		z.s += v
		z.n++
	}
	for d, z := range satni {
		if z.n >= 18 {
			n[d] = z.s / float64(z.n)
		}
	}
	return n, s.Err()
}

// NamjestiDnevni uči model iz dnevnih nizova. doDana je prvi dan koji učenje
// više ne vidi (0 znači sve), da se model može provjeriti na valovima koje
// nije vidio.
func NamjestiDnevni(nizovi map[string]DnevniNiz, c DnevniCilj, doDana int64) (*DnevniModel, error) {
	return NamjestiDnevniOd(nizovi, c, 0, doDana)
}

// NamjestiDnevniOd uči kao NamjestiDnevni, ali tek od dana odDana (0 znači
// od početka niza) — da se model bez oborine može pošteno usporediti s onim
// s oborinom, koji uči samo otkad oborine ima.
func NamjestiDnevniOd(nizovi map[string]DnevniNiz, c DnevniCilj, odDana, doDana int64) (*DnevniModel, error) {
	cilj := nizovi[c.Letva]
	if len(cilj) == 0 {
		return nil, fmt.Errorf("%s: nema dnevnog niza", c.Letva)
	}
	dani := make([]int64, 0, len(cilj))
	for t := range cilj {
		if (doDana == 0 || t+DnevniDosezi < doDana) && t >= odDana {
			dani = append(dani, t)
		}
	}
	sort.Slice(dani, func(i, j int) bool { return dani[i] < dani[j] })

	m := &DnevniModel{Cilj: c}
	for _, t := range dani {
		x, ok := DnevneZnacajke(c, nizovi, t)
		if !ok {
			continue
		}
		u := dnevniUzorak{x: x}
		for k := 1; k <= DnevniDosezi; k++ {
			if v, ima := cilj[t+int64(k)]; ima {
				u.y[k], u.ok[k] = v-cilj[t], true
			}
		}
		m.uzorci = append(m.uzorci, u)
	}
	if len(m.uzorci) < c.najmanjeDana() {
		return nil, fmt.Errorf("%s: samo %d dana sa svim ulazima", c.Letva, len(m.uzorci))
	}

	razine := make([]float64, len(m.uzorci))
	for i, u := range m.uzorci {
		razine[i] = u.x[1]
	}
	sort.Float64s(razine)
	m.prag = razine[len(razine)*3/4]
	rezima := 2
	if DnevniRezimKise > 0 && len(c.Slivovi) > 0 {
		kise := make([]float64, len(m.uzorci))
		for i, u := range m.uzorci {
			kise[i] = m.zbrojKise(u.x)
		}
		sort.Float64s(kise)
		m.pragKise = kise[int(float64(len(kise))*DnevniRezimKise)]
		if m.pragKise > 0 {
			rezima = 3
		}
	}
	for k := 1; k <= DnevniDosezi; k++ {
		for g := 0; g < rezima; g++ {
			var X [][]float64
			var Y []float64
			for _, u := range m.uzorci {
				if u.ok[k] && m.rezim(u.x) == g {
					X, Y = append(X, u.x), append(Y, u.y[k])
				}
			}
			if len(X) < 200 {
				return nil, fmt.Errorf("%s: premalo dana za %d. dan (režim %d)", c.Letva, k, g)
			}
			m.koef[k][g] = najmanjiKvadrati(X, Y)
		}
	}

	d := len(m.uzorci[0].x)
	m.sd = make([]float64, d)
	for i := 1; i < d; i++ {
		var s, s2 float64
		for _, u := range m.uzorci {
			s += u.x[i]
			s2 += u.x[i] * u.x[i]
		}
		n := float64(len(m.uzorci))
		m.sd[i] = math.Sqrt(math.Max(s2/n-(s/n)*(s/n), 1e-9))
	}
	return m, nil
}

// Prognoziraj vraća promjenu dnevnog vodostaja cilja za 1.–6. dan u odnosu na
// dan značajki, i raspon (±) za svaki dan.
func (m *DnevniModel) Prognoziraj(x []float64) (promjena, raspon [DnevniDosezi + 1]float64) {
	g := m.rezim(x)
	var regr [DnevniDosezi + 1]float64
	for k := 1; k <= DnevniDosezi; k++ {
		b := m.koef[k][g]
		for i := range b {
			regr[k] += b[i] * x[i]
		}
	}

	type blizina struct {
		d float64
		i int
	}
	bl := make([]blizina, len(m.uzorci))
	doKvadrata := len(x)
	if DnevneKvadratneKise {
		doKvadrata = m.kvadratiOd()
	}
	for j, u := range m.uzorci {
		var s float64
		for i := 1; i < doKvadrata; i++ {
			z := (x[i] - u.x[i]) / m.sd[i]
			w := 1.0
			if i == 1 {
				w = 2 // razina cilja teže: isti porast drukčije završi pri visokoj vodi
			}
			if i >= m.oborinaOd() {
				w = OborinaTezinaKNN
			}
			s += w * z * z
		}
		bl[j] = blizina{s, j}
	}
	sort.Slice(bl, func(a, b int) bool { return bl[a].d < bl[b].d })

	for k := 1; k <= DnevniDosezi; k++ {
		var zbroj, kv, tez float64
		n := 0
		for _, b := range bl {
			u := m.uzorci[b.i]
			if !u.ok[k] {
				continue
			}
			w := 1.0
			if DnevneAnalogijeTezinske {
				w = 1 / (math.Sqrt(b.d) + 0.5)
			}
			zbroj += w * u.y[k]
			kv += w * u.y[k] * u.y[k]
			tez += w
			n++
			if n == DnevnihAnalogija {
				break
			}
		}
		analog := regr[k]
		if n > 0 {
			analog = zbroj / tez
			raspon[k] = math.Sqrt(math.Max(kv/tez-analog*analog, 0))
		}
		promjena[k] = DnevniUdioRegresije*regr[k] + (1-DnevniUdioRegresije)*analog
		raspon[k] = math.Max(DnevniRasponMnozitelj*raspon[k], 1)
	}
	return promjena, raspon
}

// satiZaDan je koliko sati s vrijednošću od 24 dan treba da bi ga
// DnevniIzSatnog složio: dan kojem fali više od šest sati izostaje.
const satiZaDan = 18

// DnevniIzSatnog slaže dnevne vrijednosti iz satnog niza: dan 0 je srednjak
// 24 sata koji završavaju u satu izdavanja, dan -1 prethodna 24 sata i tako
// unatrag. Kalendarski dan čekao bi ponoć; ovako prognoza ide sa svakim
// satom. Dan u kojem nedostaje više od šest sati izostaje.
func DnevniIzSatnog(n Niz, sada int64, dana int) DnevniNiz {
	out := DnevniNiz{}
	for d := 0; d < dana; d++ {
		kraj := sada - int64(24*d)
		var s float64
		k := 0
		for t := kraj - 23; t <= kraj; t++ {
			if v, ima := n.U(t); ima {
				s += v
				k++
			}
		}
		if k >= satiZaDan {
			out[int64(-d)] = s / float64(k)
		}
	}
	return out
}

// DnevnaIzdana je jedna dnevna vrijednost izdane prognoze. Dan 0 je izmjereni
// srednjak zadnjih 24 sata; dan k srednjak 24 sata koja završavaju u satu
// Ciljni.
type DnevnaIzdana struct {
	Letva       string
	Izdano      int64 // sat izdavanja
	Dan         int
	Ciljni      int64 // sat kojim završava dan
	Vrijednost  float64
	Dolje, Gore float64
	// Protok iz krivulje letve, gdje je ima.
	Q, QDolje, QGore float64
	ImaQ             bool
	Model            string
	// uzvodno je koliko je uzvodni ispravak pomaknuo vrijednost (cm), za
	// napomenu uz izdanje; ne zapisuje se.
	uzvodno float64
}

// Raspon je polovina širine raspona.
func (d DnevnaIzdana) Raspon() float64 { return (d.Gore - d.Dolje) / 2 }

// RupaUlaza je rupa u satnom nizu ulaza dnevnog modela: Zadnje je sat
// zadnjeg očitanja prije nje, Sljedece prvog poslije; Sljedece je 0 dok rupa
// traje do sata izdavanja. Mohács 7.–8. 10. 2026.: zadnje u 9 h UTC, sljedeće
// tek idućeg dana u 7 h — dvadeset jedan sat, preko NajveciRazmak.
type RupaUlaza struct {
	Letva            string
	Zadnje, Sljedece int64
}

// NepotpuniDani je greška dnevnog modela kad ulazima fale dani od kojih se
// slažu značajke. Fali su letve (i „oborina X”) kojima fali dan 0, −1 ili
// −3; Rupe kažu gdje je u satnom nizu tih letvi rupa, da upozorenje uz
// izdanje može reći od kada do kada letva nema mjerenja. Kad padnu sve
// inačice cilja, Fali i Rupe skupljaju sve njih (spojiNepotpune). Tekst
// greške ostaje kakav je bio, jer ga dnevnik i alati već ispisuju.
type NepotpuniDani struct {
	Letva string
	Fali  []string
	Rupe  []RupaUlaza
}

func (e *NepotpuniDani) Error() string {
	return fmt.Sprintf("%s: nepotpuna zadnja četiri dana na %v", e.Letva, e.Fali)
}

// imaDaneZnacajki javlja ima li dnevni niz dane koje DnevneZnacajke cilja
// traže za dan 0: 0, −1 i −3, a uz porast ulaza i −7. Dan −2 se ne gleda;
// greška je dosad imenovala i letvu kojoj fali samo on, iako model bez njega
// računa.
func imaDaneZnacajki(n DnevniNiz, c DnevniCilj) bool {
	dani := []int64{0, -1, -3}
	if c.PorastUlaza {
		dani = append(dani, -danaPorastaUlaza)
	}
	for _, d := range dani {
		if _, ima := n[d]; !ima {
			return false
		}
	}
	return true
}

// rupaUlaza nalazi rupu zbog koje niz nema dan značajki. Rupa koja traje do
// sata izdavanja i sama obara dan 0 (rupaKojaTraje) ima prednost: stara
// zatvorena rupa, ni dulja, ne smije je sakriti, jer bi upozorenje reklo da
// su se mjerenja vratila. Inače najdulji slijed sati bez vrijednosti (ni
// premošćene, NajveciRazmak) u danima 0, −1 i −3 kojima fali više od šest
// sati. Najdulji, a ne zadnji: ulaz koji kasni sat iza izdanja ima kratku
// rupu na samom kraju, a dan je oborila duga prije nje. Zadnje je zadnje
// očitanje prije rupe, Sljedece prvo poslije nje do sata izdavanja, 0 dok
// rupa traje.
func rupaUlaza(n Niz, sada int64) (RupaUlaza, bool) {
	if r, traje := rupaKojaTraje(n, sada); traje {
		return r, true
	}
	var kraj, duljina int64
	for _, d := range []int64{0, 1, 3} {
		k := sada - 24*d
		if _, ima := DnevniIzSatnog(n, k, 1)[0]; ima {
			continue
		}
		if t, l := najduljaRupa(n, k-23, k); l > duljina {
			kraj, duljina = t, l
		}
	}
	if duljina == 0 {
		return RupaUlaza{}, false
	}
	var r RupaUlaza
	r.Zadnje, _ = n.ZadnjiSatDo(kraj)
	i := sort.Search(len(n.Sati), func(i int) bool { return n.Sati[i] > kraj })
	if i < len(n.Sati) && n.Sati[i] <= sada {
		r.Sljedece = n.Sati[i]
	}
	return r, true
}

// rupaKojaTraje je rupa od zadnjeg sata s vrijednošću do sata izdavanja kad
// je dulja od onoga što dan 0 smije nemati (24 − satiZaDan sati), pa ga
// sama obara. Sljedećeg očitanja nema, rupa traje.
func rupaKojaTraje(n Niz, sada int64) (RupaUlaza, bool) {
	t := sada
	for ; t > sada-24; t-- {
		if _, ima := n.U(t); ima {
			break
		}
	}
	if sada-t <= 24-satiZaDan {
		return RupaUlaza{}, false
	}
	z, _ := n.ZadnjiSatDo(sada)
	return RupaUlaza{Zadnje: z}, true
}

// najduljaRupa vraća zadnji sat i duljinu najduljeg slijeda sati od od do do
// za koje niz nema vrijednosti; od dva jednako duga uzima kasniji.
func najduljaRupa(n Niz, od, do int64) (kraj, duljina int64) {
	var tek int64
	for t := od; t <= do; t++ {
		if _, ima := n.U(t); ima {
			tek = 0
			continue
		}
		tek++
		if tek >= duljina {
			kraj, duljina = t, tek
		}
	}
	return kraj, duljina
}

// rupeUlaza su rupe zbog kojih zadanim letvama fale dani značajki, u četiri
// dana do sata izdavanja koliko dnevni model gleda unatrag.
func rupeUlaza(satni map[string]Niz, letve []string, sada int64) []RupaUlaza {
	var out []RupaUlaza
	for _, l := range letve {
		if r, ima := rupaUlaza(satni[l], sada); ima {
			r.Letva = l
			out = append(out, r)
		}
	}
	return out
}

// prognozirajInacicu računa jednu inačicu dnevnog modela cilja. Kad padne,
// njezina se greška spaja s greškom inačica koje su pale prije nje (prije),
// da se zna svaki ulaz bez mjerenja, a ne samo onaj zadnje inačice: kad
// stanu i Borl I i Varaždin iz rezerve, upozorenje mora imenovati oba.
func prognozirajInacicu(m *DnevniModel, satni map[string]Niz, oborine map[string]DnevniNiz, sada int64, prije error) ([]DnevnaIzdana, error) {
	d, err := PrognozirajDnevno(m, satni, oborine, sada)
	if err != nil {
		return nil, spojiNepotpune(prije, err)
	}
	return d, nil
}

// spojiNepotpune spaja greške dviju inačica istog cilja: svaka letva kojoj
// fale dani jednom, redom kojim su inačice pale i letve prije oborina, te
// rupa svake letve. Bez ranije greške, ili kad nije NepotpuniDani, ostaje
// zadnja.
func spojiNepotpune(prije, err error) error {
	var a, b *NepotpuniDani
	if !errors.As(prije, &a) || !errors.As(err, &b) {
		return err
	}
	s := &NepotpuniDani{Letva: a.Letva}
	for _, f := range slices.Concat(a.Fali, b.Fali) {
		if !slices.Contains(s.Fali, f) {
			s.Fali = append(s.Fali, f)
		}
	}
	slices.SortStableFunc(s.Fali, func(x, y string) int { return cmp.Compare(redFali(x), redFali(y)) })
	for _, r := range slices.Concat(a.Rupe, b.Rupe) {
		if _, ima := rupaLetve(s.Rupe, r.Letva); !ima {
			s.Rupe = append(s.Rupe, r)
		}
	}
	return s
}

// redFali stavlja letve kojima fale dani ispred oborina koje fale.
func redFali(f string) int {
	if strings.HasPrefix(f, "oborina ") {
		return 1
	}
	return 0
}

// PrognozirajDnevno izdaje dnevnu prognozu cilja iz satnih nizova uživo.
// oborine su dnevni zbrojevi međuslivova unatrag i unaprijed (OborineOkoSada); bez njih
// inačica s oborinom javlja što joj fali. Cilj s uzvodnim ispravkom pomiče
// se za UzvodniIspravak kad satni nizovi nose uzvodne letve; bez njih je
// račun isti kao bez ispravka.
func PrognozirajDnevno(m *DnevniModel, satni map[string]Niz, oborine map[string]DnevniNiz, sada int64) ([]DnevnaIzdana, error) {
	dnevni := map[string]DnevniNiz{}
	for _, l := range m.Cilj.letve() {
		dnevni[l] = DnevniIzSatnog(satni[l], sada, m.Cilj.danaUnatrag())
	}
	for _, s := range m.Cilj.Slivovi {
		dnevni[OborinaKljuc(s)] = oborine[OborinaKljuc(s)]
	}
	x, ok := DnevneZnacajke(m.Cilj, dnevni, 0)
	if !ok {
		var fali []string
		for _, l := range m.Cilj.letve() {
			if !imaDaneZnacajki(dnevni[l], m.Cilj) {
				fali = append(fali, l)
			}
		}
		rupe := rupeUlaza(satni, fali, sada)
		for _, s := range m.Cilj.Slivovi {
			if !imaOborinu(m.Cilj.Letva, s, dnevni) {
				fali = append(fali, "oborina "+s)
			}
		}
		return nil, &NepotpuniDani{Letva: m.Cilj.Letva, Fali: fali, Rupe: rupe}
	}
	promjena, raspon := m.Prognoziraj(x)
	// uzvodni ispravak naučen je na greškama glavnog modela; rezervi s
	// drugim ulazima ne pripada
	var pomak [DnevniDosezi + 1]float64
	var skup int
	if !jeRezerva(m.Cilj) {
		pomak, skup = UzvodniIspravak(m.Cilj.Letva, satni, sada, x[2])
	}
	sad := x[1]
	model := oznakaDnevnog(len(m.Cilj.Slivovi) > 0, skup)
	out := []DnevnaIzdana{{Letva: m.Cilj.Letva, Izdano: sada, Dan: 0, Ciljni: sada,
		Vrijednost: sad, Dolje: sad, Gore: sad, Model: model}}
	for k := 1; k <= DnevniDosezi; k++ {
		v := sad + promjena[k] + pomak[k]
		out = append(out, DnevnaIzdana{Letva: m.Cilj.Letva, Izdano: sada, Dan: k,
			Ciljni: sada + int64(24*k), Vrijednost: v, Dolje: v - raspon[k], Gore: v + raspon[k],
			Model: model, uzvodno: pomak[k]})
	}
	return out, nil
}

// imaOborinu javlja ima li međusliv kišu za značajke dana 0. Letvi cilja
// podmeće pune dane: provjera je prije išla s njezinim pravim danima, pa je
// rupa u mjerenjima letve okrivila i kišu koja je uredno stigla (Vuka i
// Borovik 28. 11. 2026.).
func imaOborinu(letva, sliv string, dnevni map[string]DnevniNiz) bool {
	proba := map[string]DnevniNiz{letva: {0: 0, -1: 0, -3: 0}}
	for _, k := range []string{OborinaKljuc(sliv), OborinaUnaprijedKljuc(sliv)} {
		if n, ima := dnevni[k]; ima {
			proba[k] = n
		}
	}
	_, ok := DnevneZnacajke(DnevniCilj{Letva: letva, Slivovi: []string{sliv}}, proba, 0)
	return ok
}

// najmanjiKvadrati rješava normalne jednadžbe s djelićem grebena na
// dijagonali, da skoro jednake značajke ne rasprsnu rješenje.
func najmanjiKvadrati(X [][]float64, Y []float64) []float64 {
	m := len(X[0])
	A := make([][]float64, m)
	for i := range A {
		A[i] = make([]float64, m)
	}
	b := make([]float64, m)
	for r, x := range X {
		for i := 0; i < m; i++ {
			b[i] += x[i] * Y[r]
			for j := 0; j < m; j++ {
				A[i][j] += x[i] * x[j]
			}
		}
	}
	for i := 1; i < m; i++ {
		A[i][i] *= 1 + 1e-6
	}
	return rijesiSRezervom(A, b)
}
