---
ime: prognoza
naslov: Kako pročitati prognozu vodostaja
alati: get_forecast, get_forecasts_summary, compare_forecasts, get_rain, get_snow, get_ice
kada: kad korisnik pita što kaže prognoza, traži pregled jutarnjeg izdanja, pita zašto letva nema prognozu, zašto se satni lanac i dnevni model razilaze, kakva je tuđa prognoza, koliko je kiše ili snijega, hoće li biti leda
---
## Što je cilj

Dežurnom ili rukovoditelju za minutu reći: kakvo je stanje sada, što
prognoza kaže za 24, 48 i 72 sata, što je sumnjivo i što nedostaje. To je
**opis izdanja, ne ocjena modela**. Ne predlaži ispravak modela i ne nudi
analizu točnosti dok korisnik to sam ne otvori. Kad nešto izgleda krivo,
opiši to i reci „vjerojatno”, a ne „treba promijeniti”.

## Kojim alatom

- **Pregled izdanja, npr. jutarnji, za više letava**: `get_forecasts_summary`,
  jednim pozivom, po izboru samo za vodu (`water`, npr. Drava), sektor ili
  branjeno područje. Letve su po vodama; za svaku daje sada, zaslon u
  terminima iz `terms` (+24 h do +96 h, u zagradi pojas nesigurnosti), vrh i
  što je upitno. Ne zovi `get_forecast` letvu po letvu za pregled.
- **Što kaže prognoza za letvu**: `get_forecast`. Zadano je zadnje
  izdanje; za jutarnje ili ranije izdanje zadaj `issued_at` (sat bez
  izdanja daje najbliže ranije). Letvu zadaješ id-om, šifrom ili imenom
  iz `list_stations`. Daje i satni lanac, dnevni model i napomene, pa
  ga zovi kad o jednoj letvi treba više od retka pregleda.
- **Kad je izdana prognoza**: sat je u `issue.issued_at` svakog od ta dva
  alata; za cijelo izdanje dovoljan je `get_forecasts_summary` bez filtra.
  Za to ne treba `get_node_status`.
- **Naša prema mađarskoj, srpskoj i austrijskoj**: `compare_forecasts`, za
  sve ciljne sate tuđih prognoza ili za jedan (`target`). Kad korisnik ne
  navede letvu, zovi ga bez `station`: dobiješ sve skupine letava s tuđim
  prognozama, pa ne pitaj za koju letvu.
- **Kiša po slivovima**: `get_rain`; za jedan međusliv zadaj `basin`, a za
  cijelu rijeku `basin` s imenom rijeke (Drava, Mura ili Dunav).
- **Snijeg u Alpama i uzbuna o topljenju**: `get_snow`.
- **Led na Dunavu i Dravi** (zbroj hladnih dana, motrenje, ledostaj):
  `get_ice`; kako ga čitati, kaže uputa za led.
- Za izmjereno stanje sada služi `get_latest_readings`, a za tijek
  vodostaja `get_readings`; prognoza nije mjerenje.

## Uživo je javni izvor prvi

Baza ovog računala je ono što je zadnje preuzeto. Uz svaku brojku reci koliko je
stara: vrijeme izdanja (`issue.issued_at`) i zadnjeg mjerenja. Kad je
izdanje staro, `issue.stale` to kaže rečenicom; tada ne govori o
„današnjoj” prognozi. `issue.stale` govori koliko je izdanje staro, a ne
do kada prognoza vrijedi. Ako korisnik pita što je baš sada na
rijeci, uputi ga na javni izvor mjerenja letve (adresa je uz letvu u
`get_station`).

## Izdanje

`issue` kaže tko je izdao (`issued_by`, `received_from_other_node` kad je
stiglo s drugog računala), kad je izračunato i kad je namješten model
(`model_fitted_at`, `model_age_days`). Reci tko je izdao i koliko je model
star. `display_mode` kaže koji model daje dane na zaslonu (način prikaza
iz postavki prognoze). Kad stoji `unread_note`, dio izdanja (dnevne prognoze,
upozorenja, ili podaci o rezervama i kiši) trenutačno se ne da pročitati:
prenesi to korisniku i ne govori da toga u izdanju nema.

## Danas, sutra, prekosutra

Sada je `current_time` (dan `current_day`), a ne `computed_at` (kad je
izdanje izračunato). „Sutra” je sljedeći kalendarski dan od
`current_time`, ne +24 h od izdanja:
uzmi točku satnog lanca kojoj `day` riječima kaže sutra. Za dan bez
oznake napiši datum.
Broj dana od izdanja nije „sutra”: u `daily_model` to je `day_from_issue`.
Dan riječima je `ends_day`, uz kraj dana (`ends_at`); gdje `ends_day`
nema, napiši datum. U kiši po danima (`mm_by_day`) i u porastu letava uz
kišu (`max_rise_by`) dan već piše riječima („sutra 8. 12.”).

## Sada

`now_level_cm` je mjerenje. Letva koja u satu izdanja još nije izmjerena
ima uz njega `now_measured_at` (kad je izmjereno) i `computed_now_cm`: broj
koji je lanac za sat izdanja izračunao iz uzvodnih letvi. To nije mjerenje;
kad ga spominješ, reci da je izračunato.

Kad prognoza kvar mjernog uređaja ne uzima (npr. ručna oznaka kvara),
`now_level_cm` je zadnje dobro mjerenje prije kvara, a `now_measured_at`
kaže kad je bilo. Kad prognoza ipak polazi od očitanja uređaja u kvaru
(izdanje starije od oznake, uređaj u kvaru kasni ili je ručno očitanje
stiglo poslije izdanja), uz `computed_now_cm` stoji `computed_now_note`:
taj broj tada nije izračunat ni izmjeren, nego dolazi od očitanja uređaja
u kvaru, a ono nije mjerenje vode. Ne zovi ga izračunatim.

Drukčije je kad prognoza polazi od očitanja uređaja koji nije označen ni
prepoznat u kvaru, a od ručnog očitanja iz istog sata razlikuje se više
od 150 centimetara. Tada `computed_now_note` kaže da broj dolazi od
uređaja i da se jako razlikuje od ručnog. Ne tvrdi da je uređaj u kvaru:
krivo može biti bilo koje od njih, pa reci da treba provjeriti oba.

Kad je `now_level_cm` ručno očitanje, a mjerni uređaj iz istog sata javlja
nešto sasvim drugo, `now_device_note` kaže koliko uređaj javlja. Prognoza
tada polazi od ručnog; reci to i da treba provjeriti i ručno očitanje i
mjerni uređaj.

Kad prognoza mjerni uređaj ne uzima, npr. jer je operater označio kvar,
`now_device_note` kaže zašto i od kada, i je li `now_level_cm` ručno
očitanje. Reci oboje: koliko je i kad ručno očitano, i od kada je uređaj u
kvaru. Letva i tada ima prognozu. Ako ručno očitanje
dulje ne stigne, prognoza te letve i letvi nizvodno manje je točna.

Letva koja u zadnja 24 h nema mjerenja, čiji kvar mjernog uređaja
prognoza uzima, kojoj vrijednosti čekaju ručno očitanje ili kojoj se
mjerenja sad ne daju provjeriti, nema `now_level_cm`, nego samo `computed_now_cm`, a `now_not_measured`
kaže zašto. Tada ne govori o sadašnjem vodostaju kao o izmjerenom, nego
reci da mjerenja nema, od kojeg broja prognoza polazi i zašto. Taj broj
ne zovi izračunatim ni vodostajem vode: kad je uređaj u kvaru, to može
biti baš njegovo očitanje. Protoka tada u alatu nema, ni izmjerenog ni
izračunatog.

## Što stoji na zaslonu

Broj koji korisnik vidi na stranici Prognoze je `screen` (24, 48, 72 i
96 h) i `days_at_7h` (vrijednost u 7 h svakog dana, do 6. dana; to nisu
dani dnevnog modela). Uvijek odgovaraj tim
brojem, a ne satnim lancem ni dnevnim modelom posebno. Uz svaki broj
`model` kaže iz čega je:

- **Dunav** (letve s ugađanjem): zaslon je dnevni model ugođen satnim
  lancem. Udio satnog lanca je pun u satu izdanja, oko pola do 72. sata, a
  na Batini, Aljmašu, Vukovaru i Iloku od 96. do 144. sata 40 %. Na
  Komáromu udio pada na nulu do 96. sata i dalje je samo dnevni model, pa
  ondje zna biti skok između 72. i 96. sata kad se satni lanac i dnevni
  model razilaze.
- **Drava**: nema miješanja nego prijelaz. Do određenog dana stoji satni
  lanac, a od njega dnevni model; pri niskoj i srednjoj vodi dnevni model
  dolazi ranije (već od 1. ili 2. dana), pri visokoj kasnije. Zato je pri
  niskoj vodi Drava na zaslonu već rano na dnevnom modelu.
- **Ostale letve**: satni lanac dokle seže, a dalje dnevni model gdje ga
  ima.
- Letva bez vlastitog dnevnog modela dane posuđuje od susjednih postaja
  („iz susjednih postaja”); reci da je to procjena.

`hourly_chain` (satni lanac; `hourly_chain_reach_h` i
`hourly_chain_ends_at` kažu dokle seže, a to nije rok valjanosti) i
`daily_model` (dnevni model; `day_from_issue` je broj dana od izdanja, a
dan 0 je izmjereni srednjak) daj samo kad se bitno razlikuju od zaslona ili
kad korisnik pita zašto.
`band_low_cm`–`band_high_cm` je pojas nesigurnosti oko vrijednosti, a ne
najniži i najviši vodostaj. Vrh vala je samo u `peak` (unutar dosega, kad
ga ima). `peak` s `passed: true` je vrh koji je već prošao: reci da je
prošao, a ne da se očekuje. Kad `peak` nema, a `peak_beyond_reach` je
`true`, voda raste do kraja dosega: vrh je poslije, a zadnji dan nije vrh.
Napomena u `notes` kaže i kad voda pada do kraja.
`threshold_reached` je prag letve koji vrijednost doseže („prag redovne
obrane”); to nije proglašena obrana. `thresholds_in_forecast` uspoređuje
najvišu gornju granicu pojasa s pragovima; kad je „ispod prvog praga”,
navedi najbliži prag i koliko mu nedostaje. Sat te granice (`at`) često
nije ni na zaslonu ni među danima u 7 h; `at_note` kaže je li to zadnji
sat prognoze (pojas je ondje najširi, to nije vrh vala) ili sat vrha. Kad
`at_note` nema, taj sat nije ni vrh ni kraj prognoze; vrh vala je samo u
`peak`. Proglašeni stadij na dionicama
letve je u `declared_defense` (proglašeno sada, nije prognoza); kad piše
„stanje obrane nije pročitano”, pozovi `get_defense_status`, a ne zaključuj
da obrane nema.

## Dnevni ritam elektrana

Na Botovu i Novom Virju vodostaj se tijekom dana diže i spušta s radom
elektrana. Jutarnje mjerenje samo za sebe ne znači ništa; uspoređuj s
jučer u isto vrijeme ili sa srednjakom dana. Satni lanac ondje nosi oštar
zub tog ritma, ali na zaslonu je pri niskoj vodi dnevni model, pa se zub
ne vidi.

## Napomene, rezerve i letve bez prognoze

- `doubtful` su redci s kartice letve: od kojeg je dosega prognoza
  upitna i zašto. Navedi ih uz brojke.
- `notes` su upozorenja i napomene izdanja koje imenuju letvu. Stalno
  stanje (ista napomena iz izdanja u izdanje) reci jednom rečenicom.
- `variant` kaže da je letva računata iz rezervne inačice (drugi ulaz,
  druga obala, susjedi); `choices` su izbori po ključu (0 glavna, veći
  broj rezerva, −1 bez svježeg ulaza). `transferred` je prognoza
  prenesena s naših letava.
- Izbor `unatrag:nagybajcs` s 1 znači da je Nagybajcs dalje od 10. sata
  računat iz naše prognoze Komároma; to nije rezerva. S −1 Nagybajcs ima
  prognozu samo do 10. sata, a napomena kaže zašto (npr. Komárom nema
  svježih mjerenja). Uz 1 `transferred` nosi rečenicu s kartice: dokle je
  lanac, koliko voda putuje do Komároma i koliko se dnevni vodostaji
  dviju letava obično razilaze. Prenesi je tim riječima.
- `stations_without_forecast` su letve izdanja bez prognoze i zašto (nema
  mjerenja, nije spojena sa živom vodom, ili dnevni model nije imao pune
  dane jer letvi ili ulazu fale mjerenja ili nema kiše sliva). Jedna letva
  je jedna stavka; više razloga stoji u istoj rečenici. Kad letve nema
  u izdanju (`in_issue` netočno), to reci i ne izmišljaj brojke.
- Letva može biti u izdanju, a bez ijedne vrijednosti unaprijed (npr.
  strana letva na vrhu lanca, ulaz dnevne prognoze, letva samo za
  pregled ili letva za koju dnevni model u tom izdanju nije dao
  vrijednosti): u `get_forecasts_summary` tada ima `no_forecast`, a u
  `get_forecast` istu rečenicu u `notes`. Rečenica kaže zašto naše
  prognoze nema, istim razlogom kao kartica letve na stranici. Takva letva
  nema `doubtful`, a `thresholds_in_forecast` ima samo napomenu, bez
  pragova; reci da naše prognoze nema i navedi zadnje mjerenje. Kad rečenica upućuje na `compare_forecasts`,
  tuđa prognoza postoji: pozovi ga i navedi je kao tuđu.
- Kad uzvodna letva (ulaz) i sama letva nemaju novih mjerenja, izdanje ih
  čeka do 12 sati: prognoza se tada izdaje za raniji sat. Kad kasne dulje od
  12 sati, letva u tom izdanju nema prognoze, a ostale letve idu dalje.
  Napomena tada kaže koji ulaz nema svježih mjerenja i kad su ulaz i letva
  zadnji put izmjereni. Reci to tim riječima i navedi zadnje mjerenje.

## Tuđe prognoze

`compare_forecasts` uz našu (na zaslonu) daje tuđu za isti ciljni sat.
Pazi koje je izdanje tuđe prognoze bilo u našem izdanju
(`in_issue_issued_at`), a koje je stiglo poslije (`newer_issued_at`):
novija tuđa prognoza nije bila pred izdavačem, pa razlika prema njoj nije
greška našeg izdanja. Tuđa prognoza ima svoj raspon (±).
`in_issue_minus_ours_cm` i `newer_minus_ours_cm` su gotove razlike, tuđa
minus naša u istom satu: negativno znači da je tuđa niža od naše. Ne
računaj ih sam. Napomena `issue.stale` uvijek govori o našoj prognozi.

Bez `station` odgovor ima `groups`. Skupina su letve iste vode, npr. naša
letva i letva preko puta na drugoj obali. U `compared` je za svaku letvu s
tuđom prognozom, po danima u 7 h, naša i tuđa na istoj letvi, s gotovom
rečenicom u `says`; prepiši je, ne računaj. `note` kaže kad je naša
prognoza prenesena s naše letve, pa se uspoređuje na istoj letvi.
`other_bank` je razlika nula prema letvi s druge obale (`add_cm`, na
`common_hours` zajedničkih sati), a `on_other_bank_cm` je tuđa vrijednost
već preračunata na tu letvu. Kad `add_cm` nema, preračuna nema: ne
preračunavaj napamet. Kad `note` uz `groups` kaže da se tuđe prognoze neke
letve sad ne daju pročitati, reci to; ne reci da ih nema. Izdanje tuđe prognoze je u `foreign_issues`; tuđa
vrijednost iz starijeg izdanja nosi svoj `issued_at`. `timing` znači da se prognoze najviše razlikuju u
vremenu dolaska vala, jer se dan kasnije opet slažu.

## Kiša i snijeg

- `get_rain` u `issue` daje kišu s kojom je izdanje računalo (pala u
  zadnjih 7 dana, prognozirana za 6, po danima; dan 0 su 24 sata do
  izdanja) i je li dnevni model računao bez kiše. Kad u `issue` stoji
  `unread_note`, kiša izdanja sad se ne da pročitati: reci to, a ne da kiše
  nema. `card` je kartica Jače
  oborine sada: palo u 24 i 72 sata, očekuje se u 48, razina prema
  pragovima i koliko je rijetko. Uz međusliv su letve nizvodno
  (`stations_below`), a porast svake letve je jednom, u `card.stations_rise`:
  do istog vrha koji pokazuje stranica Prognoze, a `max_rise_by` je kad je vrh.
- `level` je razina kiše: 0 bez upozorenja, 1 žuto, 2 narančasto,
  3 crveno. Riječima je u `level_color` („narančasto (jaka kiša)”);
  prepiši je, ne prevodi broj sam. Pragovi su „10 / 20 / 30” mm za žuto,
  narančasto i crveno.
- `mm_by_day` je kiša svakog dana posebno, ne zbroj: ključ je dan u kojem
  završava tih 24 sata (dani do danas su pali, poslije prognoza). Zbrojeve alat daje
  gotove: palo u 24 i 72 sata do sada je `fell_24h_mm` i `fell_72h_mm`,
  očekuje se u 48 sati `next_48h_mm`, a za dane izdanja
  `fell_last_7_days_mm` i `forecast_next_6_days_mm`. Na pitanje „koliko
  je palo zadnja tri dana” uzmi `fell_72h_mm`; dane iz `mm_by_day` ne
  zbrajaj. Kad je kiša jaka posvuda, `mm_by_day` izostane da odgovor
  stane; tada `mm_by_day_means` kaže da za dane zadaš `basin`.
- `get_snow` daje snijeg na tlu u alpskim slivovima (mm vode), razinu
  prema pragovima za 3, 5 i 10 zima i udio istog doba ranijih godina koji je manji.
  `same_season_below_pct` 80 znači više snijega nego u 80 % dana istog
  doba ranijih godina, a ne 80 % snijega. Rečenicu za to daje
  `same_season_note`, a `how_to_read` kaže kako čitati ostale brojke.
  Koji je prag prijeđen već kaže `level` (1 prag za 3 zime, 2 za 5, 3 za
  10, 0 ispod svih) s `once_in_winters`; ne uspoređuj sam
  `snow_water_mm` s `thresholds_mm`. Kad je
  `alarm` upaljen („Kiša i topljenje na puno snijega!”), to stavi na
  početak odgovora s razlogom (koliko vode stiže idućih 5 dana i koliko
  je od toga otopljeni snijeg). Kad uz sliv stoji `melt_alarm_not_checked`,
  reci da upozorenje na topljenje nije provjereno i zašto; ne reci da
  opasnosti nema.
- Nakon kiše dnevni model zna pretjerati s porastom; tada ga čitaj kao
  gornju granicu i reci to.

## Oblik odgovora

1. Jedna rečenica: koje izdanje, tko ga je izdao, koliko su mjerenja
   stara.
2. Tablica po rijeci, letve redom niz vodu: sada | 24 h | 48 h | 72 h (i
   96 h kad se nešto događa), s brojem sa zaslona.
3. „Što se izdvaja”: najviše pet točaka (nagla promjena, razlaz satnog
   lanca i dnevnog modela, tuđa prognoza bitno drukčija, letva bez
   prognoze i zašto, uzbuna o kiši i snijegu).
4. Zaključak u dvije-tri rečenice: smjer po rijeci i razlog (kiša, suho
   vrijeme, elektrane).
5. Kad je nešto bilo sumnjivo, na kraju: „opis izdanja, ne ocjena
   modela”.

Bez imena alata, polja i tablica u odgovoru dežurnom; to samo kad
korisnik pita kako je nešto izračunato. Vremena piši našim vremenom,
npr. „29. 11. u 7 h”, a brojeve hrvatski, s decimalnim zarezom.
