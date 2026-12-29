---
ime: letve-i-ocitanja
naslov: Letve i očitanja
alati: list_stations, get_station, get_readings, get_latest_readings
kada: kad korisnik pita za vodostaj, raste li ili pada, koliko je do praga, koje su letve najbliže pragu, protok, srednji ili prosječni protok, najviši ili najniži izmjereni vodostaj, letvu, stanje na vodama, kvar mjernog uređaja ili razliku ručnog i telemetrije
---
## Kojim alatom

- **Kakvo je stanje sada** (na svim vodama, na jednoj vodi, u sektoru ili
  branjenom području): `get_latest_readings`. Vraća zadnje očitanje svake
  letve, koliko je staro i je li neki stadij obrane po pragovima letve.
- **Koja letva, kako se točno zove, koje letve su na vodi ili u
  području**: `list_stations`. Vraća id i šifru koje koristiš u drugim
  alatima. Kad ne znaš pouzdano koja je letva, prvo nju.
- **Sve o jednoj letvi** (sadašnji vodostaj i protok, najviši i najniži
  vodostaj i protok izmjereni u nizu, kota nule, pragovi, tko je prati, odakle
  se preuzima, kvar uređaja, ispravak telemetrije): `get_station`.
- **Kako se vodostaj kretao** (danas, jučer, zadnji tjedan, oko nekog
  datuma): `get_readings`. Zadano je zadnjih 7 dana, najviše 31 dan u
  jednom upitu; dulje razdoblje podijeli u više upita. Kad je
  `truncated` true, vraćena su samo najnovija očitanja; `note` kaže
  koliko je starijih izostavljeno i s kojim `to` doći do njih.
  Očitanja starija od 90 dana većinom su samo u arhivi, koju ovaj alat ne
  čita. Prazan odgovor za staro razdoblje zato ne znači da podataka nema:
  reci to korisniku i uputi ga na historijat letve, a najviše i najniže
  vodostaje i valove potraži s `get_history`.

Letvu zadaješ id-om, šifrom ili imenom. Kad više letava ima isto ime,
alat to javi; tada uzmi šifru iz `list_stations`.

Ime možeš dati kako ga je korisnik rekao, i u padežu: „na Dalju”, „kod
Iloka”, „u Donjem Miholjcu”, i s vodom: „Dunav kod Dalja”, „Drava
Belišće”. `list_stations` tada uz letvu ima
`matched_as`: „po osnovi” je isto ime u drugom padežu, a „približno” je
ime s krivim slovom ili dva. Uz „približno” pitaj korisnika misli li tu
letvu, npr. „Misliš li na Dalj?”. Kad alat letvu dobije po imenu koje nije
sigurno, javi „Možda je to …” sa šifrom; tada pozovi ponovno s tom šifrom
ili pitaj korisnika. Kad ni tada nema pogotka, letve nema: ne pokušavaj
drugim oblikom istog imena.

## Kako čitati letvu

- **Vodostaj** je visina vode na letvi iznad njezine nule, u centimetrima.
  Nije dubina vode i nije visina nad morem. Vodostaj može biti i ispod
  nule (negativan broj), to nije greška.
- **Kota nule** je visina nule letve nad morem, u metrima. `get_station`
  daje je u visinskom sustavu u kojem je upisana: novi (HVRS71), stari
  (Trst) i ponekad izvorna baltička. Sustavi se ne preračunavaju jedan u
  drugi; razlika između njih nije pomak letve. Visina vode nad morem je
  kota nule plus vodostaj pretvoren u metre, u istom sustavu.
- Kad je uz letvu `level_is_elevation`, letva ne vodi vodostaj nego kotu
  vodnog lica nad morem (razina akumulacije). Takav broj ne uspoređuj s
  vodostajima drugih letava. Letva na akumulaciji ili retenciji koja još
  nema kotu nule u očitanju ima `elevation_m`: reci samo tu kotu u metrima
  („216,38 m n. J. m.”), a `level_cm` ne spominji.
- **Pragovi obrane** su vodostaji na kojima počinje pojedini stadij:
  pripremno stanje, redovna obrana, izvanredna obrana i izvanredno stanje.
  Prag bez broja, samo s tekstom iz dokumentacije, ne služi za izračun.
- **Prag uz očitanje** (`threshold_reached`, npr. „prag redovne obrane”)
  samo kaže koji je prag letve vodostaj dosegnuo. To nije proglašena
  obrana: obranu na dionici proglašava čovjek aktom. Kad korisnik pita je
  li obrana proglašena ili u kojem je stadiju, pozovi `get_defense_status`;
  iz praga to ne zaključuj.
- **Prag uz kvar mjernog uređaja**: uz `threshold_reached` (u
  `get_latest_readings` i `get_readings`) i uz `vs_thresholds` (u
  `get_station`) može stajati `threshold_status` s razlogom u
  `threshold_note`. Razlog korisniku prepiši doslovno.
  - `from_last_good`: uređaj je u kvaru koji je označio operater. I
    vodostaj (`level_cm`, u `get_station` pod `latest`) i prag su iz
    zadnjeg dobrog očitanja, onog u `threshold_from`. Reci da su iz tog
    očitanja i navedi njegovo vrijeme. Što uređaj sada pokazuje, alat ne
    daje, a promjene, trenda i protoka tada nema: reci da se ne znaju.
  - `not_known`: uređaj je u kvaru koji je označio operater, a dobrog
    očitanja u zadnjih 14 dana nema. Vodostaja, praga i stadija tada nema;
    reci da se ne znaju i zašto.
  - `not_confirmed`: program je prepoznao kvar, uređaj javlja nagli pad
    vodostaja kroz prag ili njegove vrijednosti čekaju ručno očitanje. Prag navedi, ali reci da nije potvrđen. Kad uz
    njega stoje `threshold_from` i `threshold_from_cm`, prag je iz
    zadnjeg dobrog očitanja, a `level_cm` je ono što uređaj sada
    pokazuje. Tada reci oboje: vrijeme i vodostaj očitanja iz kojeg je
    prag, i da uređaj pokazuje `level_cm`, ali to nije potvrđeno.
  - `not_checked`: kvar nije provjeren (provjera ne radi ili nije
    stigla, letva je izuzeta iz provjere ili ovo računalo kvar ne
    provjerava). Prag navedi uz „nije provjereno” i razlog. Kad praga
    nema, ne zna se je li dosegnut: ne govori da je letva ispod praga.
  Bez `threshold_status` provjera kvara nije našla ništa; to ne znači da
  je vodostaj potvrđen. U `get_readings` očitanje uređaja pod oznakom
  kvara nema `threshold_reached`, nego samo `threshold_note`: taj
  vodostaj se za prag ne uzima.
- Najviši zabilježeni vodostaj (`record`) nije prag obrane.
- **Led uz očitanje** (`ice`) je ledena pojava koju je čovjek vidio na
  rijeci kod letve, npr. ledohod s postotkom površine pod plovećim ledom.
  Kad je letva pod ledom, očitanje ima samo led, bez vodostaja. Uz
  `ice_at` (u `get_latest_readings`) led je upisan u to vrijeme, a
  vodostaj je stariji, iz `at`: navedi oba vremena. Za prognozu leda
  služi `get_ice`.

## Sadašnji, najviši i najniži vodostaj i protok

Protok je u svim alatima zaokružen istim pravilom: od 10 m³/s cijeli
broj, od 1 do 10 m³/s jedna decimala, ispod 1 m³/s dvije. Prepiši ga
takvog; ne dodaj decimale i ne zaokružuj dalje.

`get_station` daje sve to u jednom pozivu:

- `latest` je zadnje očitanje s vodostajem, s vremenom i izvorom; za letvu
  koja javlja samo protok (strane letve, istjecanje elektrane) `latest`
  umjesto `level_cm` ima samo `flow_m3s` i `flow_how`, s vremenom i
  izvorom. Protok uz njega (`flow_how`) je ili izmjeren, ili iz krivulje
  protoka, ili procjena. Izmjerenim zovi samo onaj uz koji piše „izmjeren”
  ili „izmjereno”, a uz ostale reci odakle su. Kad piše da je izvan raspona
  krivulje, reci da je procjena manje pouzdana. Kad umjesto `latest` stoji
  `latest_note`, ili umjesto `mean_flow` stoji `mean_flow_note`, reci da se
  taj podatak sad ne da pročitati, a ne da ga nema.
- `highest` i `lowest` su najviši i najniži vodostaj izmjeren na toj
  letvi, s danom. Vodostaj preračunat sa susjedne postaje tu nije.
- `period` uz njih kaže od kada do kada su podaci u kojima su to krajnosti,
  npr. „u nizu od 1. 1. 1990. do 3. 12. 2026.”. Navedi ga uz broj. Kad
  piše „u očitanjima”, letva nema niza u arhivi i krajnosti su samo iz
  očitanja na ovom računalu: tada ih ne zovi rekordom letve.
- `flow_m3s_that_day` uz njih je protok izmjeren istog dana. Kad ga nema,
  reci da za taj dan nema izmjerenog protoka. Rekordni vodostaj ne
  preračunavaj u protok ni krivuljom ni napamet.
- `highest_flow` i `lowest_flow` su najveći i najmanji izmjereni protok,
  svaki sa svojim danom i razdobljem niza protoka (`period`). Najveći
  protok i najviši vodostaj ne moraju biti istog dana.
- `highest_reconstructed` i `lowest_reconstructed` (i `_flow_` za protok)
  su krajnosti dijela niza preračunatog sa susjedne letve (`from_station`)
  ili iz krivulje, s razdobljem preračuna. Nisu izmjerene na toj letvi:
  navedi ih uz napomenu iz `note` i nikad ih ne zovi najvišim izmjerenim.
- `extremes_note` kaže kad krajnosti na ovom računalu nisu poznate, ili
  koliko je očitanja izostavljeno kao kvar mjernog uređaja. Kad piše da se
  najviši i najniži vodostaj sad ne daju provjeriti ili pročitati,
  krajnosti nema: ne zna se jesu li očitanja kvar, ili se očitanja ne daju
  pročitati. Reci to, ne navodi krajnosti napamet.

Koliko je sadašnji vodostaj iznad najnižeg ili ispod najvišeg izračunaj
alatom `calculate`.

## Srednji protok

Služba kaže „srednji protok”. Kad korisnik kaže „prosječni protok”, misli
isto, a ti u odgovoru piši „srednji protok”.

- Srednji protok je za jedno mjesto, kroz vrijeme: npr. srednji protok
  Drave u Donjem Miholjcu u prosincu. Nikad ga ne računaj kao prosjek
  protoka više letava na istoj vodi.
- Višegodišnji srednji protok letve daje `get_station` u `mean_flow`: za
  mjesec (`month`, zadano sadašnji) i za godinu, s godinama iz kojih je
  izračunat. Računa se samo iz protoka izmjerenih na toj letvi. Broj
  dolazi tek kad letva ima najmanje 5 potpuno izmjerenih godina (ili
  mjeseci); inače `text` kaže koliko ih ima. Tada broja nema: ne računaj
  ga sam iz nekoliko očitanja i ne navodi ga iz sjećanja.
- Za usporedbu sadašnjeg protoka sa srednjim uzmi rečenicu iz `text`; za
  drugi mjesec pozovi `get_station` s `month`.
- Kad korisnik ne kaže mjesto („koliki je srednji protok Drave?”), daj
  za glavne letve te vode koje imaju protok, za Dravu npr. Botovo,
  Terezino Polje i Donji Miholjac, sadašnji protok s vremenom očitanja i
  višegodišnji srednji protok iz `mean_flow`, svaki za svoju letvu.
- `list_stations` za vodu broji i letve na drugim vodama sličnog imena
  (Stara Drava), na akumulacijama i kod elektrana. Koliko ih je na samoj
  vodi kaže `water_note`. Broj letava nije broj mjesta na kojima se mjeri
  protok.

## Raste li, promjena za 24 h i koliko do praga

To računa alat, ne ti:

- `trend` kaže raste li vodostaj: raste, pada, polako raste, polako
  opada, pada nakon porasta, raste nakon pada, miruje ili nepoznato.
  `trend_basis` kaže iz čega je to izračunato: promjena, u koliko sati, od
  kojeg očitanja i iz kojeg izvora. Za pitanje raste li voda čitaj
  `trend` i navedi `trend_basis`.
- `change_24h_cm` je promjena za otprilike 24 h, a `change_24h_basis` kaže
  od kada do kada i iz kojeg izvora (`change_24h_from_at` je početak).
  Kad je nema, `change_24h_unknown` kaže zašto: tada promjenu za 24 h ne
  izmišljaj iz drugih redaka.
- Promjena i trend uvijek uspoređuju očitanja istog izvora: ručno s
  ručnim, preuzeto s preuzetim. Mjerni uređaj zna odstupati od letve dok
  se ne ispravi po ručnom, pa razlika ručnog i preuzetog očitanja nije
  rast ni pad vode. Kad je zadnje ručno, a ručnog od prije nema, tijek je
  iz preuzetih očitanja, i to piše u osnovi. Vrijednosti uređaja pod
  oznakom kvara u promjenu i trend ne ulaze.
- U `get_station` su ta polja uz `latest`. U `get_readings` su u
  `summary`, zajedno s najvišim i najnižim vodostajem razdoblja
  (`period_highest`, `period_lowest`) i zadnjim u razdoblju
  (`last_in_period`). Sažetak je iz svih očitanja razdoblja, i kad je
  popis odrezan (`truncated`), ali bez vrijednosti uređaja pod oznakom
  kvara koju je stavio operater. Kad `summary` nema, a očitanja ima,
  dobrog vodostaja u razdoblju nema: to i reci. `by_day` za svaki dan razdoblja daje prvi,
  zadnji, najniži i najviši vodostaj, dane najnovije prvo; za pitanje po
  danima čitaj njega, a ne grupiraj retke sam.
- `vs_thresholds` u `get_station` uspoređuje zadnji vodostaj s pragovima
  letve: `reached` je prag koji je dosegnut („prag redovne obrane”) i za
  koliko je iznad njega (`above_reached_cm`), a `next` sljedeći prag i
  koliko do njega nedostaje (`to_next_cm`). To je usporedba s pragovima letve, a ne
  proglašena obrana: dosegnut prag ne znači da je obrana proglašena. Kad
  korisnik pita je li obrana proglašena ili u kojem je stadiju dionica,
  pozovi `get_defense_status`. Kad usporedbe nema (pragovi samo tekstom,
  razina akumulacije, nema očitanja), `note` kaže zašto.

- `thresholds` uz `vs_thresholds` daje vodostaj prema svakom pragu letve
  upisanom brojem: `threshold_cm`, je li dosegnut (`reached`) i za koliko
  je iznad (`above_cm`) ili koliko do njega nedostaje (`missing_cm`). Za
  pitanje koliko je do praga redovne obrane čitaj taj prag, a ne `next`,
  koji je samo sljedeći prag.

**Koje su letve najbliže pragu** (na vodi, u sektoru, u području):
`get_latest_readings` s `threshold` (`prep` pripremno stanje, `regular`
redovna obrana, `emergency` izvanredna obrana, `state` izvanredno
stanje). Alat vraća najviše 15 letava najbližih pragu, svaku s
`vs_threshold`, već poredanih: prvo letve na pragu ili iznad njega, zatim
one kojima najmanje nedostaje. `order` kaže kako je poredano. Prepiši
poredak i razlike kako ih je dao alat; ne slaži letve sam ni po vodostaju.
Kad je `omitted` veći od nule, reci da ima još letava dalje od praga i da
se vide kad se pita za jednu vodu ili sektor. Letve s kvarom mjernog
uređaja ili starim mjerenjem nisu u poretku: stoje u `outside_order` s
razlogom, i korisniku ih navedi zasebno, s tim razlogom. Kad uz takvu
letvu stoji `threshold_reached`, reci i taj prag, jer je možda u obrani.
Letva kojoj je zadnje očitanje ručno ostaje u poretku i kad joj je uređaj
u kvaru.

Uz letvu u `get_latest_readings` može stajati `device_note`: rečenica o
mjernom uređaju, ista kao znak uz letvu na stranici Očitanja (uređaj u
kvaru, česti lažni skokovi, uređaj treba ispraviti na terenu, vrijednosti
uređaja čekaju ručno očitanje). Uz kvar ili čekanje ručnog očitanja vodostaj te letve ne navodi
kao pouzdan, nego korisniku reci i rečenicu o uređaju. Kad je voda ispod
dosega uređaja, `level_cm` je samo dno dosega, a prava voda je niža. Uz
„treba ispraviti na terenu” `level_cm` je već ispravljen prema ručnom
očitanju: navedi ga, reci da je ispravljen i ne oduzimaj razliku još
jednom. Kad uz letvu stoje i kvar i ispravak na terenu, prednost ima kvar. Za ručno očitanje
i razliku prema uređaju pozovi `get_device_status`.

Neke letve vodostaj ne javljaju, nego samo protok (strane letve, istjecanje
elektrane). U `get_latest_readings` i u `latest` alata `get_station` takva
letva umjesto `level_cm` ima `flow_m3s` i `flow_how`; navedi protok i kako
je dobiven, i ne reci da vodostaja nema zbog kvara.

`change_cm` u `get_latest_readings` nije promjena za 24 h, nego prema
prethodnom očitanju, koje zna biti od prije sat ili od prije dan; uređaj
pod oznakom kvara se preskače, pa zna biti i starije. Za promjenu za 24 h
jedne letve pozovi `get_station`.

## Ručno, javna stranica i telemetrija

Uz svako očitanje piše izvor (`source`):

- **ručno**: očitao je čovjek na letvi (vodočuvar, dežurni). Tko je
  očitao piše u `observer`.
- **telemetrija**: vrijednost mjernog uređaja na letvi, preuzeta
  automatski.
- **javna stranica**: preuzeto s javne stranice službe (domaće ili strane);
  odakle, piše u `origin`.
- **arhiva**, **stara evidencija**, **uvoz**: preneseno iz starijih zapisa.

Kvaliteta (`quality`) kaže je li vrijednost izmjerena na toj letvi,
rekonstruirana iz druge postaje (`derived_from`) ili sumnjiva.
Rekonstruiranu vrijednost nikad ne predstavljaj kao mjerenje.

Napomena uz očitanje je u `note`. `note_kind` stoji kad napomena ima
vrstu. Vrsta koja nešto tvrdi o brojci (npr. „procjena, nije očitano”,
„nepouzdano očitanje”, „voda preko letve”) reci uz vrijednost. Vrsta
„događaj” je samo okolnost i ne dira broj. Obična napomena nema
`note_kind`.

Kad telemetrija ima `device_cm` i `correction`, uređaj je pokazao
`device_cm`, a program je vrijednost ispravio po ručnom očitanju ili
preračunao po umjerenju letve; što od toga, piše u `correction`. U
odgovoru navedi upisanu vrijednost i reci da je ispravljena ili
preračunata.

## Kvar mjernog uređaja

`get_station` u `meter_fault` kaže je li program prepoznao kvar koji
traje, i rečenicom opisuje kakav. Uz `probably_meter_bottom` uređaj
vjerojatno nije u kvaru, nego je voda ispod njegova dosega (dno mjernog
uređaja). Kad provjera nije napravljena (`checked` je netočno), ne tvrdi
da kvara nema. Kad rečenica završava s „(označio operater)”, kvar je
označio čovjek, a ne program: uređaj je u kvaru, ne „vjerojatno”. Dok
oznaka traje, njegova očitanja ne uzimaju ni prognoza, ni stadij obrane,
ni arhiva. Kvar se može označiti na stranici svake letve čija se očitanja
preuzimaju, gumbom „Označi kvar uređaja”.

Kad u `get_readings` vidiš da telemetrija dugo stoji na istoj vrijednosti
(ravna crta satima ili danima, a vodostaj se inače mijenja), a ručno
očitanje u istom vremenu pokazuje drukčije, vjerojatniji je kvar uređaja
ili dno mjernog uređaja nego stvarno stanje vode. Tada vjeruj ručnom
očitanju i reci to korisniku. Ne ispravljaj brojeve sam.

`telemetry_correction` u `get_station` kaže za koliko se telemetrija
trenutno ispravlja po ručnom očitanju; `needs_field_check` znači da je
razlika tolika da uređaj treba pregledati na terenu, a
`awaiting_confirmation` da zadnje ručno odstupa i čeka se sljedeće.
`awaiting_manual_after_outage` znači da je uređaj bio u ispadu (više od
6 sati bez očitanja, a izvor tada nije dao ništa novo iako ga je ovo
računalo preuzimalo), pa ispravak od prije ispada čeka prvo ručno očitanje
poslije ispada; `awaiting_manual_text` je ista rečenica kao na stranici
letve i možeš je prenijeti korisniku. Računalo koje za vrijeme ispada nije
preuzimalo (npr. bilo je ugašeno) računa po starom pravilu dok ne stigne
drugo ručno očitanje i već upisana očitanja ne prepravlja.

## Vrijeme

Sva vremena su u našem vremenu (Europe/Zagreb), s pomakom u zapisu
(+01:00 zimi, +02:00 ljeti). Tako ih i piši korisniku, npr. „7. 3. u
7:00”. U `get_readings` vrijeme bez pomaka i sam datum znače naše vrijeme.

`current_time` i `current_day` na vrhu rezultata su sadašnji trenutak i
današnji dan (uz grešku alata `current_time` stoji u zadnjem retku);
vrijeme podatka je uvijek u `at`, `since` i ostalim poljima uz podatak.
Uz vrijeme od jučer do prekosutra stoji i dan riječima (`day`: jučer,
danas, sutra, prekosutra); očitanje s `day` jučer nije „jutros”. Za
zadnje dane u `get_readings` zadaj `hours` ili `days` umjesto `from`,
samo jedno od njih.

Dan uz vrijeme ili datum već piše u polju `*_day` (`day`, `since_day`,
`ends_day`…), do šest dana s danom u tjednu i razmakom („ponedjeljak,
prije 4 dana”); ne računaj ga iz datuma, a dan bez oznake napiši datumom.

Uz zadnje očitanje (`get_latest_readings`, `latest` u `get_station`)
stoji koliko je sati staro (`age_hours`) i kasni li (`stale`): zadnje
očitanje starije od 36 sati kasni. Kad kasni, reci to uz vrijednost, i
ne govori o „trenutnom” vodostaju. Npr. „Zadnje očitanje je od prekjučer
u 7:00 i kasni.”
Kad uz očitanje stoji `time_note`, vrijeme očitanja je u budućnosti i
upitno; reci to i ne iznosi ga kao sadašnji vodostaj.

## Kako odgovoriti

- Uz svaki vodostaj navedi letvu, vrijeme očitanja i izvor, npr. „letva
  X, 7:00, ručno”.
- Ne zaokružuj i ne procjenjuj vrijednosti koje alat nije vratio. Kad
  očitanja nema, reci da ga nema.
- Za promjenu reci razdoblje: „porasla je za toliko od jučer u 7:00”.
  Razdoblje je u `change_24h_from_at` ili u `trend_basis`.
- Za prognozu ovi alati ne služe: daju samo ono što je izmjereno.

## Kad netko traži da upišeš očitanje

Ti očitanja ne upisuješ. Kad korisnik kaže vodostaj koji želi upisati
na nekoj letvi, prvo pročitaj zadnje očitanje te letve
(`get_latest_readings` ili `get_station`) i reci ga s vremenom i izvorom.
Kad se brojevi bitno razlikuju, reci to, jer je možda kriva letva ili
znamenka. Zatim uputi na *Upiši očitanje* na stranici letve.
