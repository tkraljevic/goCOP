package prognoza

// Lanac: od čega se koja letva računa, koje su joj rezerve, u čemu se vodi i
// kako se namješta. Stajalo je u naredbi namjesti-prognozu; ovdje je da isti
// postupak radi i aplikacija (Prognoze → Pripremi model) i naredba.

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
)

// Velicine kaže u čemu se koja letva vodi — i kao cilj, i kad ulazi drugamo.
// Ne bira se sama: na gornjoj Dravi ispod lanca hidroelektrana vodostaj kroz
// desetljeća mijenja značenje (pomiče se odnos vodostaja i protoka), pa Novo
// Virje iz vodostaja drži r 0,49–0,61 umjesto 0,87–0,97 iz protoka. Na Dunavu je
// obrnuto, ondje je vodostaj bolji. Donji Miholjac i Belišće idu u protoku
// (HIS-2000 od 29. 9. 2026.): na niskim vodama ljeta 2026. pogreška na 6 h
// pala je s 11,6 na 4,4 cm (Donji Miholjac) i s 4,2 na 1,7 cm (Belišće).
// Vrbovka, Moslavina, Ilok i Osijek protok u arhivi nemaju, pa im izbora ni nema.
var Velicine = map[string]string{
	"donja-dubrava":            "protok",
	"he-dubrava":               "protok",
	"he-varazdin":              "protok",
	"brana-he-varazdin":        "protok",
	"varazdin":                 "vodostaj",
	"letenye":                  "vodostaj",
	"gorican":                  "protok",
	"tikves":                   "vodostaj",
	"mursko-sredisce":          "protok",
	"gornja-radgona":           "protok",
	"komarno":                  "vodostaj",
	"bogojevo":                 "vodostaj",
	"bezdan":                   "vodostaj",
	"kotoriba":                 "vodostaj",
	"zeleznica":                "protok",
	"tuhovec":                  "protok",
	"ludbreg":                  "protok",
	"botovo":                   "protok",
	"novo-virje":               "protok",
	"terezino-polje":           "protok",
	"vrbovka":                  "vodostaj",
	"moslavina":                "vodostaj",
	"donji-miholjac":           "protok",
	"belisce":                  "protok",
	"batina":                   "vodostaj",
	"aljmas":                   "vodostaj",
	"dalj":                     "vodostaj",
	"vukovar":                  "vodostaj",
	"sotin":                    "vodostaj",
	"mohovo":                   "vodostaj",
	"ilok":                     "vodostaj",
	"osijek":                   "vodostaj",
	"kapelna":                  "vodostaj",
	"miholjacki-porec":         "vodostaj",
	"benicanci-prkos":          "vodostaj",
	"marjancaci":               "vodostaj",
	"jelengrad":                "vodostaj",
	"siga":                     "vodostaj",
	"petres":                   "vodostaj",
	"ustava-draz-nizvodno":     "vodostaj",
	"dunav-zmajevac":           "vodostaj",
	"zlatna-greda":             "vodostaj",
	"ustava-kopacevo-nizvodno": "vodostaj",
	// Mađarske letve uzvodno od Batine i uz lijevu obalu Drave. Nisu naše, ali
	// su na istoj vodi i imaju satnu povijest — a val ne mari za granicu.
	"nagybajcs":     "vodostaj",
	"achleiten":     "vodostaj",
	"kienstock":     "vodostaj",
	"wildungsmauer": "vodostaj",
	"komarom":       "vodostaj",
	"esztergom":     "vodostaj",
	"budapest":      "vodostaj",
	"dunafoldvar":   "vodostaj",
	"paks":          "vodostaj",
	"baja":          "vodostaj",
	"dunaszekcso":   "vodostaj",
	"mohacs":        "vodostaj",
	"szentborbas":   "vodostaj",
	"dravaszabolcs": "vodostaj",
	"ortilos":       "vodostaj",
	"vizvar":        "vodostaj",
	"barcs":         "vodostaj",
}

// Racun je jedna letva i ono iz čega se računa. Prvi ulaz je glavni tok: po
// njemu se dijele pojasi vodnosti.
type Racun struct {
	Letva string
	Ulazi []string
}

// Rezerve su drugi ulazi za istu kariku, redom kojim se uzimaju kad glavni
// ulaz zakaže. Svaka se namješta zasebno (inačica 1, 2, …) i čeka u bazi;
// pri izdavanju se uzme prva čiji su ulazi svježi. Pravilo je „preskoči
// jednu”: iduća uzvodna letva, pa srpske i mađarske letve preko puta. Kad
// arhiva za rezervu nema dovoljno zajedničkih sati, namještanje je preskoči
// i javi; tablicu je potvrdio korisnik 24. 9. 2026. Rezerve Tikveša bez
// Osijeka dodane su po Odlukama (18. 12. 2026.), nakon provjere unatrag: s
// Batinom i Belišćem Tikveš griješi kao s Osijekom, a s Batinom i Aljmašem
// malo više na kratkim dosezima. Druga rezerva Komároma, samo Nagybajcs,
// dodana je po istim Odlukama: kad stane Wildungsmauer, Nagybajcs drži
// zadnje mjerenje, a Komárom se iz njega računa bolje nego da sam drži svoje
// (pri visokoj vodi na 6 h pola cm lošije).
var Rezerve = map[string][][]string{
	"varazdin":       {{"he-varazdin"}},
	"komarom":        {{"wildungsmauer"}, {"nagybajcs"}},
	"esztergom":      {{"komarno"}},
	"budapest":       {{"komarom"}},
	"dunafoldvar":    {{"esztergom"}},
	"paks":           {{"budapest"}},
	"baja":           {{"dunafoldvar"}},
	"dunaszekcso":    {{"paks"}},
	"mohacs":         {{"baja"}},
	"batina":         {{"dunaszekcso"}},
	"siga":           {{"mohacs"}},
	"petres":         {{"batina"}},
	"aljmas":         {{"mohacs", "belisce"}, {"bezdan", "belisce"}},
	"dalj":           {{"batina"}, {"bogojevo"}},
	"vukovar":        {{"aljmas"}, {"bogojevo"}},
	"sotin":          {{"dalj"}},
	"mohovo":         {{"vukovar"}},
	"ilok":           {{"sotin"}},
	"botovo":         {{"he-dubrava", "letenye"}, {"donja-dubrava", "gorican"}, {"he-dubrava", "kotoriba"}, {"he-dubrava", "mursko-sredisce"}},
	"novo-virje":     {{"he-dubrava", "gorican"}, {"he-dubrava", "letenye"}},
	"gorican":        {{"gornja-radgona"}},
	"terezino-polje": {{"botovo"}, {"vizvar"}},
	"szentborbas":    {{"barcs"}},
	"vrbovka":        {{"terezino-polje"}},
	"moslavina":      {{"szentborbas"}},
	"donji-miholjac": {{"vrbovka"}},
	"dravaszabolcs":  {{"moslavina"}},
	"belisce":        {{"dravaszabolcs"}},
	"osijek":         {{"dravaszabolcs", "aljmas"}, {"belisce", "batina"}, {"belisce", "dalj"}},
	"tikves":         {{"batina", "belisce"}, {"batina", "aljmas"}},
}

// SamoPovezane su letve koje slijede ulaz samo pri dovoljnoj vodi: pojasi u
// kojima veza ne drži (r ispod NajmanjeSlaganje) označe se nepovezanima i u
// njima se prognoza ne izdaje — kartica tada kaže da letva nije povezana sa
// živom vodom. To su Tikveš i letve u inundaciji Dunava: ispod nekog
// vodostaja Batine rit prestane reagirati, jer pregrade u dunavcima
// zadrže vodu ili je Dunav prenizak da uđe.
var SamoPovezane = map[string]bool{"tikves": true, "ustava-draz-nizvodno": true,
	"dunav-zmajevac": true, "zlatna-greda": true, "ustava-kopacevo-nizvodno": true}

// NajmanjeSlaganje je r ispod kojeg pojas letve iz SamoPovezane vrijedi kao
// nepovezan. Na Tikvešu su odvojeni pojasi na 0,12–0,20, povezani na 0,93+.
const NajmanjeSlaganje = 0.5

// Batina, Donja Dubrava i Letenye nemaju svoj račun: ništa uzvodno od njih
// nemamo u arhivi. Oni su ulaz, i oni određuju dokle prognoza seže.
var Tokovi = []struct {
	Ime    string
	Racuni []Racun
}{
	{"Drava", []Racun{
		// Mura: Gornja Radgona → Mursko Središće → Goričan, u protoku. Satni
		// niz Gornje Radgone postoji od rujna 2020. (DanubeHIS, očišćen), a
		// uživo ga daje ARSO-ova tablica postaje. Kašnjenje do Mursko
		// Središća 4 h, do Goričana još 0–2 h (na velikoj vodi do 7 h).
		// Provjera 2023.–2025. uz namještanje do 2023.: Goričan 49/46/28/26 %
		// bolji od postojanosti na 6/12/24/48 h, a Botovu, koje Muru dobiva
		// preko Goričana, promašaj pada 82,0 → 77,2, 133,5 → 123,2, 167,9 →
		// 156,7 i 189,9 → 182,9 m³/s na 24/48/72/96 h; Novo Virje i Terezino
		// Polje 4–7 % na 48–96 h. Mureck i Graz imaju satni niz tek od rujna
		// 2024., premalo za namještanje.
		{"mursko-sredisce", []string{"gornja-radgona"}},
		{"gorican", []string{"mursko-sredisce"}},
		// Botovo je nizvodno od ušća Mure kod Legrada. Bez Mure mu veza s
		// Donjom Dubravom drži svega R² 0,24–0,45 po pojasu, a Dubravi ispadne
		// nagib 2,07 — protok koji se na dvadeset kilometara udvostruči. To
		// nije bio val nego Mura koja se u njemu skrivala.
		// Varaždin leži u starom koritu ispod spoja s odvodnim kanalom HE
		// Varaždin, pa mu vodostaj vodi istjecanje elektrane (turbine i
		// preljev) i preljev brane, oboje satno s mletva.voda.hr od 2013.
		// Pri običnim vodama veza je slaba (r 0,2–0,4, rasap 24–37 cm,
		// prozor 31 h) — razina uz isto istjecanje po godinama luta 138–165
		// cm — a iznad 650 m³/s dobra (r 0,87, 14 cm). Dnevni model iz Borla
		// i kiše nad gornjom Dravom ne pobjeđuje postojanost od 4. dana:
		// Varaždinom upravlja elektrana, ne voda koja dolazi. Karika vrijedi
		// u valu, dok elektrana drži istjecanje; ostalo pregled označi
		// svjetlije. Korisnik ju je tražio radi pregleda, 26. 9. 2026.
		{"varazdin", []string{"he-varazdin", "brana-he-varazdin"}},
		// Bednja Botovu nije ulaz. U namještanju izgleda kao da jest — na
		// najvišem pojasu skida rasap s 93,5 na 83,9 m³/s — ali model je čita
		// kao natopljenost sliva, ne kao val: kašnjenje 26 h uz prozor od 49
		// sati, a 49 je gornja granica pretrage. Izvan namještanja od toga ne
		// ostane ništa: pogreška Botova s Bednjom i bez nje je 51,5/51,7,
		// 74,7/74,7, 95,4/95,0, 146,5/146,6 i 181,3/181,4 m³/s na 6, 12, 24,
		// 48 i 72 sata, mjereno 2023.–2025., dakle i preko svibnja 2023. kad
		// je Bednja imala pravi val. Nije ni dvostruko brojenje: ulaz je
		// ispuštanje elektrane, a Bednja i Plitvica ulaze u staro korito ispod
		// njega. Botovu nedostaje raspored ispuštanja HE Dubrava unaprijed, a
		// to nijedna pritoka ne nadomješta. (Ti brojevi su mjereni dok je niz
		// elektrane u arhivi stajao sat-dva prerano; na ispravljenom nizu
		// pogreška je 61,6/79,3/100,0/149,5/183,0 m³/s.)
		//
		// Ulaz je he-dubrava, istjecanje elektrane s mletva.voda.hr, a ne
		// donja-dubrava. U arhivi su to isti brojevi, ali uživo Donja Dubrava
		// javlja protok preračunat iz vodostaja krivuljom, a model je namješten
		// na istjecanje elektrane.
		//
		// Muru nosi Goričan, naša letva nasuprot Letenyeu (isti rkm), s
		// javnim izvorom i satnim nizom od 1982.: u probi je Botovu u
		// najvišem pojasu rasap 77,8 m³/s prema 97,0 s Letenyeom, na nižima
		// 29,5–47,1 prema 26,7–44,7 (Letenye ima kraće preklapanje s
		// elektranom). Letenye je prva rezerva; njegova mađarska prognoza
		// ostaje samo za usporedbu.
		{"botovo", []string{"he-dubrava", "gorican"}},
		{"novo-virje", []string{"botovo"}},
		{"terezino-polje", []string{"novo-virje"}},
		// Szentborbás i Drávaszabolcs leže na samoj Dravi, između naših letvi,
		// pa ulaze kao karike a ne kao sporedni ulazi. Kao sporedni ulaz letva
		// nema vlastiti račun, pa je se na dugom dosegu drži nepomičnom — i to
		// košta više nego što u namještanju donese: Belišće je tako na 48 sati
		// palo s 18,9 na 26,0 cm.
		{"szentborbas", []string{"terezino-polje"}},
		{"vrbovka", []string{"szentborbas"}},
		{"moslavina", []string{"vrbovka"}},
		{"donji-miholjac", []string{"moslavina"}},
		{"dravaszabolcs", []string{"donji-miholjac"}},
		// Belišće iz Donjeg Miholjca, protok u protok (r 0,92–0,97); Drávaszabolcs
		// daje protok samo preko svog vodostaja, pa je rezerva.
		{"belisce", []string{"donji-miholjac"}},
		// Karašica Osijeku nije ulaz, iako se u Dravu ulijeva između Belišća i
		// Osijeka (kod Petrijevaca; letva Belišće 5152 je 24,5 km uzvodno od
		// ušća, s dnevnim očitanjem u 7:30). Poreč i Kapelna traženi su i do
		// 96 sati: u vodostaju nagib −0,00, u protoku kašnjenje na granici
		// pretrage uz prozor 31–49 h i nagib 0,15–0,38 cm po m³/s — natoplje-
		// nost, ne val. Dvadesetak kubika Karašice u tisuću dravskih, uz
		// dunavski uspor s Aljmaša, u ostatku Osijeka nema se što naći. Ni
		// Belišću ne pomaže (kašnjenje 48 h, prozor 49 h), jer je ušće ispod
		// njega. Isto vrijedi za Vučicu, koja se s Karašicom sastaje pred
		// ušćem: Beničanci-Prkos na devetnaest godina satnog preklopa s
		// Osijekom (2003.–2021.) i pretragom do 96 sati ulaze u vodostaju s
		// nagibom 0,02 uz prozor od 49 sati, a u protoku s kašnjenjem 96 h —
		// rasap Osijeka ne pomakne se ni za desetinku. Nije analogija nego
		// mjerenje. Karašica, Vučica i Bednja računaju se odvojeno (OdvojeniRacuni).
		// Probni lanci namještaju se u zasebnu bazu (-baza), da živoj prognozi
		// ne podmetnu vrh bez očitanja.
	}},
	{"Dunav", []Racun{
		// Uzvodno od Batine ide niz mađarskih letvi. Batina je dugo bila vrh
		// lanca, ali samo zato što se nije pogledalo iznad nje: Mohács je 22 km
		// uzvodno, a Esztergom 294. Zbroj kašnjenja od Esztergoma do Batine je
		// 45–66 sati, i to nasljeđuje cijeli krak nizvodno.
		// Vrh je Wildungsmauer. Budućnost mu od 12. 12. 2026. daje naš dnevni
		// model s kišom (VrhoviIzDnevnog), a bez njega drži zadnje mjerenje.
		// Lanac ne čita ni mađarsku prognozu Komároma ni austrijsku
		// Wildungsmauera (noel.gv.at),
		// jer naše letve unutar 96 sati gotovo ne mijenjaju (Odluke (22. 10.
		// 2026.)).
		// Austrijski Dunav iznad njega niz je akumulacija kroz koje val
		// prolazi brzo (Achleiten → Kienstock → Wildungsmauer 2–5, 2–4 i
		// 6–7 h). Uzvodnije karike nisu dodane dok je vrh slijedio
		// austrijsku prognozu, jer je ona taj put već nosila. Uz budućnost
		// vrha iz dnevnog modela Hofkirchen i Passau ne dodaju ništa
		// (mjereno 12. 12. 2026.). Između Wildungsmauera
		// i Nagybajcsa ulaze Morava i Gabčíkovo, koje karika nosi u rasapu
		// (14–20 cm; namješteno do rujna 2024.: r 0,76–0,89, kašnjenje
		// 6–7 h); Angern na Moravi
		// ući će kao pritok kad se skupi satna povijest. Komárom iz
		// Nagybajcsa (3–4 h) i Wildungsmauera drži r 0,85–0,97 uz rasap
		// 8–15 cm; sam Nagybajcs 10–18 cm. Rajka nije karika: leži na
		// starom koritu ispod Čunova, pa pravu vodu vidi tek kad se kanal
		// Gabčíkovo prelijeva. Ni Bavarska ne pomaže: Achleiten iz
		// Hofkirchena i Inna u Passau-Inglingu (GKD, satno od 2012.) kasni
		// 0–2 h — leži dva kilometra ispod ušća Inna.
		{"nagybajcs", []string{"wildungsmauer"}},
		{"komarom", []string{"nagybajcs", "wildungsmauer"}},
		{"esztergom", []string{"komarom"}},
		{"budapest", []string{"esztergom"}},
		{"dunafoldvar", []string{"budapest"}},
		{"paks", []string{"dunafoldvar"}},
		{"baja", []string{"paks"}},
		{"dunaszekcso", []string{"baja"}},
		{"mohacs", []string{"dunaszekcso"}},
		{"batina", []string{"mohacs"}},
		// Siga (rkm 1 412) i Petreš (1 393) leže između Batine i Aljmaša uz
		// Kopački rit; Aljmašu nisu ulaz, jer mu ne daju ništa prije Batine
		// (kašnjenje nula), ali se same iz nje računaju: Siga ← Batina r
		// 0,96–0,99 uz rasap 8–10 cm i kašnjenje 0–11 h, Petreš ← Siga r
		// 0,93–0,99 uz 7–14 cm i 1–16 h (satni nizovi od 2017.).
		{"siga", []string{"batina"}},
		{"petres", []string{"siga"}},
		// Inundacija Dunava: sve što je na nebranjenoj strani puni se kako
		// Batina raste. Letve se očitavaju ručno jednom dnevno (evidencija VGI
		// Baranja u Directusu), pa su nizovi rijetki — RijetkeLetve spuštaju
		// granice namještanja. Ustava Draž (nizvodno) na Šarkanjskom dunavcu:
		// do Batine ≈ 165 cm suho (0), iznad toga ≈ Batina − 160 (r 0,91,
		// 2 452 para 2016.–2026.); Zmajevac ≈ 162 + 0,95·Batina (r 0,99);
		// Zlatna Greda, ista nula kao Tikveš, ≈ Tikveš (r 0,93). „Sakadaš
		// (Kopačevo vanjski)” iz evidencije ista je letva kao Ustava Kopačevo
		// (nizvodno) — ručna očitanja i Geolux zapisivač 2115 Kopačevo
		// poklapaju se uz r 0,999 — pa se vodi samo pod njom; Kopačevo ima
		// satni niz iz zapisivača (od 2012.), pa mu granice ne treba spuštati,
		// ali za Batinom kasni 37–59 h i ispod ≈ 430 cm slabo je vezano.
		{"ustava-draz-nizvodno", []string{"batina"}},
		{"dunav-zmajevac", []string{"batina"}},
		{"zlatna-greda", []string{"batina"}},
		{"ustava-kopacevo-nizvodno", []string{"batina"}},
		// Drava se ulijeva u Dunav kod Aljmaša, pa Aljmaš nije samo dunavska
		// letva. Ovdje se dva kraka sastaju.
		{"aljmas", []string{"batina", "belisce"}},
		{"dalj", []string{"aljmas"}},
		{"vukovar", []string{"dalj"}},
		{"sotin", []string{"vukovar"}},
		{"mohovo", []string{"sotin"}},
		{"ilok", []string{"mohovo"}},
		// Tikveš u Kopačkom ritu: pri maloj i srednjoj vodi rit je odvojen od
		// Dunava (r 0,15), a kad Batina prijeđe oko 120 cm uspor uđe u rit i
		// Tikveš ga slijedi (r 0,93–0,99, s Osijekom ±8 cm u najvišem pojasu).
		// Zato je SamoPovezan: donji pojasi se označe nepovezanima i ondje se
		// ne prognozira. Crpna stanica se zanemaruje.
		{"tikves", []string{"batina", "osijek"}},
	}},
	{"ušće", []Racun{
		// Osijek nema krivulje protoka i nikad je neće imati: blizu ušća veza
		// vodostaja i protoka nije jednoznačna. Zato ide na vodostaj, i zato mu
		// treba i Dunav — razinu mu jednako drži uspor odozdo koliko dotok
		// odozgo.
		{"osijek", []string{"belisce", "aljmas"}},
	}},
}

// OdvojeniRacuni su Karašica, Vučica i Bednja: vlastite prognoze rječica, a
// ne ulazi Dravi. Pripremi model ih namješta kao i ostale račune, a brojevi im
// stoje u istim tablicama, pa putuju s modelom. Izdanje ih računa tek poslije
// glavnog računa (dodatniKrug), jer vrh bez očitanja ne smije zaustaviti cijelu
// prognozu ni povući sat izdanja svima (Odluke (6. 11. 2026.)). Čitaju glavni
// lanac, a glavni lanac njih nikad. Redak modela vrijedi umjesto ovih računa.
var OdvojeniRacuni = []Racun{
	// Karašica: Kapelna → Poreč (vodostaj r 0,89, kašnjenje 6–17 h; protok
	// r 0,88, 8 h).
	{"miholjacki-porec", []string{"kapelna"}},
	// Vučica: Beničanci → Marjančaci na poplavnom pojasu drži r 0,82 uz
	// kašnjenje 6 h i nagib 0,96 (2008.–2021.; na tri godine radara bilo je
	// 0,47, jer poplava nije bilo), a u hindcastu 2015.–2021. ide 17/29/28/13/7 %
	// bolje od postojanosti. Orahovica joj nije vrh: prema Beničancima na
	// 2003.–2021. drži r 0,60 uz kašnjenje 0 h, prozor 31–37 h i nagib 6–14 —
	// natopljenost, jer Vučica vodu dobiva od Krndije ispod Orahovice.
	{"marjancaci", []string{"benicanci-prkos"}},
	// Jelengrad kod Petrijevaca, pet kilometara od ušća Karašice i Vučice,
	// nije ulaz nego izlaz Drave: na visokoj vodi prati Osijek s nagibom
	// 0,90 bez kašnjenja (uspor), a Poreč uzvodno ne prati uopće (r 0,06
	// do 0,19). Iz Osijeka i Belišća drži r 0,92 na najvišem pojasu, pa
	// Petrijevci dobivaju prognozu iz Drave koju već imamo.
	// Jelengrad na donjoj Vučici: uspor Drave (Osijek, Belišće) plus
	// vlastita voda Vučice iz Marjančaca (2 h, nagib 0,5). Sam Marjančaci
	// ne vrijedi (r 0,2–0,5), Miholjački Poreč na Karašici ništa (r
	// 0,05–0,19), ali uz uspor Marjančaci diže r s 0,04 na 0,88–0,97 i
	// spušta rasap na 7,5–16 cm (26. 9. 2026.). Bez Marjančaca nema računa, pa
	// je i Jelengrad odvojen. Nitko ga ne čita.
	{"jelengrad", []string{"osijek", "belisce", "marjancaci"}},
	// Bednja se ulijeva u staro korito Drave, koje se s odvodnim kanalom
	// HE Dubrava spaja kod Donje Dubrave. Lanac joj ide Železnica (rkm
	// 70,4) → Tuhovec (31,4) → Ludbreg (12,7). Tuhovec Ludbregu drži r
	// 0,92 uz kašnjenje 5 h, Železnica Tuhovcu slabije (r 0,79, rasap 12,9
	// m³/s), ali kašnjenje joj raste s vodnošću 0→4 h, pa produljuje lanac:
	// Ludbreg s njom ide 37/40/26/7/2 % bolje od postojanosti umjesto
	// 32/21/7/1/lošije.
	//
	// Plitvica u Bednju ne utječe. Teče usporedno s njom, sjevernije, i
	// ulijeva se u staro korito Drave uz Bednju, kod Donje Dubrave. Zato joj
	// ni na jednoj bednjanskoj letvi nije mjesto među ulazima, iako u
	// namještanju izgleda kao pritoka: Ludbregu ulazi s kašnjenjem 0 h,
	// prozorom od sata i nagibom 0,63 (Krkanec) odnosno 0,70 (Vidovićev
	// Mlin) i diže mu r s 0,924 na 0,965 odnosno 0,952. To nije voda koja
	// stiže nego ista kiša na dva susjedna sliva, i izvan namještanja od
	// toga ne ostane ništa: Ludbreg ostaje na 1,7/2,6/5,2/8,9/10,6 m³/s.
	//
	// Botovu, kamo Plitvica stvarno pripada, ulazi kao natopljenost:
	// Vidovićev Mlin s kašnjenjem 32 h i prozorom od 49 sati (gornja
	// granica pretrage) uz nagib 7,14, Krkanec s 33 h i istim prozorom —
	// isti potpis koji je Bednja imala na Botovu, a taj izvan namještanja
	// nije donio ništa. Ni vlastiti lanac joj ne pomaže: od Krkanca do
	// Vidovićeva Mlina je 16,8 km, a kašnjenje je opet 0 h uz r 0,21–0,33
	// na srednjim vodama, pa Vidovićev Mlin iz Krkanca ide svega
	// 15/13/5/3/4 % bolje od postojanosti. Plitvica je duga pedesetak
	// kilometara sa sitnim podsljevovima: kiša padne na cijeli sliv
	// odjednom i val nastaje posvuda istodobno umjesto da putuje. Bednja
	// kašnjenje ima jer je dulja i strmija. Obje letve ostaju upisane i
	// uvoze se, samo nisu ulaz.
	//
	// Lepoglava ostaje vani. Kao sporedni ulaz Ludbregu ne vrijedi ništa
	// (8,0 → 7,7 m³/s rasapa), a ni Železnici iznad koje leži: ondje joj je
	// kašnjenje 0 h na svim pojasima uz prozor od 21 sat, dakle model je
	// čita kao oborinu. Kašnjenje nula znači i da prognoza Železnice iz nje
	// traži prognozu same Lepoglave, pa lanac ne produljuje ni za sat.
	{"tuhovec", []string{"zeleznica"}},
	{"ludbreg", []string{"tuhovec"}},
}

// racuniNamjestanja su svi računi koje Pripremi model namješta: glavni lanac
// i odvojeni računi.
func racuniNamjestanja() []struct {
	Ime    string
	Racuni []Racun
} {
	return append(slices.Clone(Tokovi), struct {
		Ime    string
		Racuni []Racun
	}{"Karašica, Vučica i Bednja", OdvojeniRacuni})
}

// RazaberiRacun čita "letva = ulaz + ulaz".
func RazaberiRacun(zapis string) (Racun, error) {
	strane := strings.SplitN(zapis, "=", 2)
	if len(strane) != 2 {
		return Racun{}, fmt.Errorf(`proba mora izgledati kao "letva = ulaz + ulaz"`)
	}
	r := Racun{Letva: strings.TrimSpace(strane[0])}
	for _, u := range strings.Split(strane[1], "+") {
		if u = strings.TrimSpace(u); u != "" {
			r.Ulazi = append(r.Ulazi, u)
		}
	}
	if len(r.Ulazi) == 0 {
		return Racun{}, fmt.Errorf("%s nema nijedan ulaz", r.Letva)
	}
	return r, nil
}

// RastaviLetvu vadi letvu i veličinu iz zapisa "letva" ili "letva:velicina". Druga
// se navodi kad se postavka isprobava bez diranja koda:
// "vrbovka:vodostaj = terezino-polje:protok".
func RastaviLetvu(zapis string) (string, string, error) {
	letva, velicina, ima := strings.Cut(zapis, ":")
	if ima {
		return letva, velicina, nil
	}
	v, zna := Velicine[letva]
	if !zna {
		return "", "", fmt.Errorf("za %s se ne zna u čemu se vodi; navedi %s:vodostaj ili %s:protok",
			letva, letva, letva)
	}
	return letva, v, nil
}

// RijetkeLetve se očitavaju ručno jednom dnevno, pa im se granice
// namještanja spuštaju: dovoljno je stotinjak očitanja, a pojasu dvadesetak.
var RijetkeLetve = map[string]bool{"ustava-draz-nizvodno": true, "dunav-zmajevac": true, "zlatna-greda": true}

// postaviGraniceSati mijenja granice namještanja i vraća funkciju koja ih
// vraća. Granice su zajedničke postavke paketa, pa se mijenjaju samo dok se drži
// namjestanjeTraje.
func postaviGraniceSati(sati, pojasa int) func() {
	staro, staroPojas := NajmanjeSati, NajmanjeSatiPojasa
	NajmanjeSati, NajmanjeSatiPojasa = sati, pojasa
	return func() { NajmanjeSati, NajmanjeSatiPojasa = staro, staroPojas }
}

// namjestiRacun namjesti jedan račun lanca i njegove rezerve. Račun koji se
// ne da namjestiti (premalo podataka, nepoznata veličina) samo se napiše i
// ne daje pojase. Greška čitanja arhive (ErrArhiva) vraća se, jer bez nje
// bi veza tiho ispala iz modela.
func namjestiRacun(arhiva *sql.DB, r Racun, w io.Writer) ([]Pojas, error) {
	if kod, _, _ := strings.Cut(r.Letva, ":"); RijetkeLetve[strings.TrimSpace(kod)] {
		defer postaviGraniceSati(100, 20)()
	}
	letva, vel, err := RastaviLetvu(r.Letva)
	if err != nil {
		fmt.Fprintln(w, err)
		return nil, nil
	}
	izvori := make([]Izvor, 0, len(r.Ulazi))
	imena := make([]string, 0, len(r.Ulazi))
	for _, u := range r.Ulazi {
		l, v, err := RastaviLetvu(u)
		if err != nil {
			fmt.Fprintln(w, err)
			return nil, nil
		}
		izvori = append(izvori, Izvor{Letva: l, Velicina: v})
		imena = append(imena, l+" ("+jedinicaVelicine(v)+")")
	}
	zaglavlje := letva + " ← " + strings.Join(imena, " + ")

	pojasi, err := NamjestiLetvu(arhiva, letva, vel, izvori)
	if err != nil {
		return nil, preskociIliPrekini(w, err, fmt.Sprintf("%-56s", zaglavlje))
	}
	fmt.Fprintf(w, "%-56s %s\n", zaglavlje, vel)
	ispisiPojase(w, pojasi, letva)
	rezervni, err := namjestiRezerve(arhiva, letva, vel, w)
	if err != nil {
		return nil, err
	}
	return append(pojasi, rezervni...), nil
}

// namjestiRezerve namješta rezerve računa: isti cilj, drugi ulazi, svaka
// zasebna inačica. Neuspjeh rezerve ne ruši glavni račun — samo se javi.
// Greška čitanja arhive ruši.
func namjestiRezerve(arhiva *sql.DB, letva, vel string, w io.Writer) ([]Pojas, error) {
	var pojasi []Pojas
	for i, rez := range Rezerve[letva] {
		rezervni, err := namjestiInacicu(arhiva, letva, vel, rez, i+1)
		if err != nil {
			if err := preskociIliPrekini(w, err, fmt.Sprintf("   rezerva %d (%s):", i+1, strings.Join(rez, " + "))); err != nil {
				return nil, err
			}
			continue
		}
		fmt.Fprintf(w, "   rezerva %d:\n", i+1)
		ispisiPojase(w, rezervni, letva)
		pojasi = append(pojasi, rezervni...)
	}
	return pojasi, nil
}

// preskociIliPrekini razlikuje dvije vrste neuspjeha. Račun kojem fali
// podataka samo se napiše iza opisa i preskoči (nil). Greška čitanja arhive
// vraća se, jer bi inače veza tiho ispala iz modela.
func preskociIliPrekini(w io.Writer, err error, opis string) error {
	if errors.Is(err, ErrArhiva) {
		return fmt.Errorf("%s: %w", strings.TrimSuffix(strings.TrimSpace(opis), ":"), err)
	}
	_, _ = fmt.Fprintf(w, "%s %v\n", opis, err) // izvještaj namještanja; neuspio ispis ne mijenja model
	return nil
}

// namjestiInacicu namješta jednu rezervnu inačicu računa.
func namjestiInacicu(arhiva *sql.DB, letva, vel string, ulazi []string, inacica int) ([]Pojas, error) {
	izvori := make([]Izvor, 0, len(ulazi))
	for _, u := range ulazi {
		l, v, err := RastaviLetvu(u)
		if err != nil {
			return nil, err
		}
		izvori = append(izvori, Izvor{Letva: l, Velicina: v})
	}
	pojasi, err := NamjestiLetvu(arhiva, letva, vel, izvori)
	if err != nil {
		return nil, err
	}
	for i := range pojasi {
		pojasi[i].Inacica = inacica
	}
	return pojasi, nil
}

// ispisi označi nepovezane pojase letvi koje slijede ulaz samo pri dovoljnoj
// vodi i ispiše pojase.
func ispisiPojase(w io.Writer, pojasi []Pojas, letva string) {
	if SamoPovezane[letva] {
		for i := range pojasi {
			pojasi[i].Nepovezan = pojasi[i].R < NajmanjeSlaganje
		}
	}
	for _, p := range pojasi {
		// Granice pojasa mjere se u glavnom ulazu, pa nose njegovu jedinicu,
		// a rasap nosi jedinicu cilja.
		oznaka := ""
		if p.Nepovezan {
			oznaka = "  nepovezan — ne prognozira se"
		}
		fmt.Fprintf(w, "   %8.0f – %8.0f %-4s  r %.3f   rasap %7.1f %-4s  (%d sati)%s\n",
			p.Od, p.Do, jedinicaVelicine(p.Ulazi[0].Velicina), p.R, p.Rasap, jedinicaVelicine(p.Velicina), p.Sati, oznaka)
		for _, u := range p.Ulazi {
			fmt.Fprintf(w, "        %-16s -%2d h   prozor %2d h   nagib %6.2f %s\n",
				u.Letva, u.PomakH, u.Sirina, u.Nagib, poJedinici(p.Velicina, u.Velicina))
		}
	}
}

func jedinicaVelicine(velicina string) string {
	if velicina == "protok" {
		return "m³/s"
	}
	return "cm"
}

func poJedinici(cilj, ulaz string) string {
	if cilj == ulaz {
		return ""
	}
	return jedinicaVelicine(cilj) + "/" + jedinicaVelicine(ulaz)
}

// namjestanjeTraje čuva da se lanac ne namješta dvaput odjednom: rijetke
// letve na trenutak spuštaju granice namještanja, a to su zajedničke
// postavke paketa.
var namjestanjeTraje sync.Mutex

// OpcijeNamjestanja su postavke jednog namještanja lanca.
type OpcijeNamjestanja struct {
	Probno  bool      // samo ispiši što bi se namjestilo
	Dnevnik io.Writer // ispis tijeka; nil znači nikamo
	Korak   func(sto string, gotovo, ukupno int)
}

// NamjestiLanac namjesti sve račune lanca, spremi pojase i modele ispuštanja
// elektrana u bazu prognoza i vrati broj spremljenih pojasa. Arhiva se samo
// čita. Granice NamjestiDo i NamjestiBez vrijede kako su postavljene.
func NamjestiLanac(arhiva, baza *sql.DB, o OpcijeNamjestanja) (int, error) {
	if !namjestanjeTraje.TryLock() {
		return 0, fmt.Errorf("namještanje lanca već traje")
	}
	defer namjestanjeTraje.Unlock()
	w := o.Dnevnik
	if w == nil {
		w = io.Discard
	}
	zapisi, glavne, err := zapisiZaNamjestanje(baza, w)
	if err != nil {
		return 0, err
	}
	tokovi := racuniNamjestanja()
	ukupno := 0
	for _, tok := range tokovi {
		ukupno += len(tok.Racuni)
	}
	var sve []Pojas
	gotovo := 0
	for _, tok := range tokovi {
		fmt.Fprintf(w, "\n— %s —\n", tok.Ime)
		for _, r := range tok.Racuni {
			if o.Korak != nil {
				o.Korak("namještam "+r.Letva, gotovo, ukupno)
			}
			pojasi, err := namjestiRacunLanca(arhiva, r, zapisi, glavne, w)
			if err != nil {
				return 0, fmt.Errorf("namještanje prekinuto, ništa nije spremljeno: %w", err)
			}
			sve = append(sve, pojasi...)
			gotovo++
		}
	}
	if o.Probno {
		fmt.Fprintf(w, "\nproba — ništa nije spremljeno; %d pojasa bi ušlo\n", len(sve))
		return 0, nil
	}
	if len(sve) == 0 {
		return 0, fmt.Errorf("nijedan račun lanca se nije dao namjestiti — ništa nije spremljeno")
	}
	if err := Spremi(baza, sve, time.Now().Format(time.RFC3339)); err != nil {
		return 0, err
	}
	fmt.Fprintf(w, "\nspremljeno %d pojasa\n", len(sve))

	// Modeli ispuštanja elektrana: uče se na svemu do granice (NamjestiDo ili
	// danas), a odluka je li doseg bolji od postojanosti donosi se na zadnje
	// dvije godine prije granice, modelom naučenim prije njih; kad je u njima
	// premalo sati režima, na zadnjih sto sati režima (podjelaOcjene).
	// Elektrana bez podataka samo se napiše; greška čitanja arhive vraća se
	// kao i greška spremanja, uz broj već spremljenih pojasa.
	granica := time.Now().Unix() / 3600
	if NamjestiDo > 0 {
		granica = NamjestiDo
	}
	ocjenaOd := granica - 2*365*24
	for _, op := range Operateri {
		if o.Korak != nil {
			o.Korak("model ispuštanja "+op.Letva, gotovo, ukupno)
		}
		m, err := NamjestiOperatera(arhiva, op, ocjenaOd)
		if errors.Is(err, ErrArhiva) {
			return len(sve), fmt.Errorf("model ispuštanja %s nije namješten: %w", op.Letva, err)
		}
		if err != nil {
			fmt.Fprintf(w, "model ispuštanja %s: %v\n", op.Letva, err)
			continue
		}
		if err := SpremiOperatera(baza, m); err != nil {
			return len(sve), err
		}
		ispisiOperatera(w, m)
	}
	return len(sve), nil
}

// ispisiOperatera ispiše naučeni model ispuštanja u izvještaj pripreme
// modela: prag velike vode i pogrešku po režimu i dosegu, a za režim koji se
// nije naučio da vrh tada drži zadnje istjecanje.
func ispisiOperatera(w io.Writer, m *OperaterModel) {
	var b strings.Builder
	pisi := func(format string, a ...any) { b.WriteString(fmt.Sprintf(format, a...)) }
	pisi("\nmodel ispuštanja %s ← %s, prag velike vode %.0f m³/s (MAE m³/s u ocjeni, model/postojanost; * = koristi se)\n",
		m.Letva, strings.Join(m.Ulazi, " + "), m.Prag)
	for g, ime := range []string{"obična voda", "velika voda"} {
		if !m.imaRezim(g) {
			pisi("  %-12s nije naučen (premalo sati), vrh drži zadnje istjecanje\n", ime)
			continue
		}
		pisi("  %-12s", ime)
		for _, k := range []int{3, 6, 12, 18, 24, 36, 48, 72, 96} {
			z := " "
			if m.Koristi[g][k] {
				z = "*"
			}
			pisi("  %2dh %5.1f/%5.1f%s", k, m.MAE[g][k], m.MAEPost[g][k], z)
		}
		b.WriteString("\n")
	}
	_, _ = io.WriteString(w, b.String()) // izvještaj pripreme; neuspio ispis ne mijenja spremljeni model
}

// ProbajRacun namjesti jednu postavku, npr. "aljmas = batina + belisce", i
// ispiše je; ništa ne sprema.
func ProbajRacun(arhiva *sql.DB, zapis string, w io.Writer) error {
	if !namjestanjeTraje.TryLock() {
		return fmt.Errorf("namještanje lanca već traje")
	}
	defer namjestanjeTraje.Unlock()
	r, err := RazaberiRacun(zapis)
	if err != nil {
		return err
	}
	_, err = namjestiRacun(arhiva, r, w)
	return err
}
