# Alati pomoćnika (MCP)

Ovo poglavlje opisuje kako program s umjetnom inteligencijom može čitati
goCOP u tvoje ime i što sve smije pitati. Na kraju su opisana i pitanja
kojima može predložiti izmjenu podataka.

## Što je MCP

Programi s umjetnom inteligencijom (kraće: model) znaju odgovarati na
pitanja, ali ne znaju što je u goCOP-u. MCP je dogovoreni način na koji
takav program pita goCOP za podatke. Može se usporediti s utičnicom: u nju
se može priključiti bilo koji program koji poznaje isti dogovor, npr. LM
Studio, goose ili Claude Code. MCP je otvoren standard i nije vezan uz jednog
proizvođača.

**Alat** je jedno pitanje koje model smije postaviti goCOP-u, npr. „daj mi
zadnji vodostaj letve” ili „koje su dionice u ovom sektoru”. goCOP daje
popis alata, a model sam bira koji će pitati da odgovori na tvoje pitanje.

Model vidi samo ono što mu alat vrati, i samo ono što bi ti vidio u
programu. Pita preko tvog ključa i s tvojim pravima. goCOP sam od sebe ne
šalje ništa van: odgovara samo kad ga program s modelom pita. Kamo program
s modelom šalje ono što je dobio, ovisi o tom programu.

Primjeri u ovom poglavlju su izmišljeni.

## Na koje se računalo spajaš

**Ne treba ti vlastita instalacija goCOP-a.** Dovoljno je da si u istoj
lokalnoj mreži kao računalo na kojem goCOP radi, npr. u uredu. Program s
modelom radi na tvom računalu, a spaja se na goCOP tog računala. Adresa je
ona kojom goCOP tog računala otvaraš u pregledniku, s nastavkom `/mcp`, npr.
`http://ime-racunala/mcp`.

**Ključ izrađuješ baš na tom računalu.** Otvori goCOP tog računala u
pregledniku, prijavi se i ključ izradi na svom profilu. Ključ izrađen na
jednom računalu ne radi na drugom, jer ne putuje razmjenom.

**Izvana ne radi.** Od kuće ili s terena preko interneta program s modelom
do goCOP-a ne dolazi: kroz tunel i s javne adrese goCOP pitanje odbije.
Iznimka je Tailscale, ako ga je administrator uključio
(`[web] tailscale_lokalno`).

Tri primjera:

- **goCOP je na tvom laptopu.** Program s modelom spaja se na adresu kojom
  na laptopu otvaraš goCOP, a ključ izradiš u tom goCOP-u.
- **U uredu si, bez svoje instalacije.** Program s modelom spaja se na
  adresu uredskog računala, npr. `http://ime-racunala/mcp`, a ključ izradiš
  u goCOP-u uredskog računala, otvorenom u pregledniku.
- **Kod kuće si, preko interneta.** Ne radi. goCOP otvoren izvana u
  pregledniku radi kao i inače, ali pomoćnik ne.

## Kojim se programima možeš spojiti

goCOP-u se može spojiti svaki program koji zna MCP, a takvih je danas
mnogo. Dijele se u dvije skupine. Razlika je važna zbog podataka.

**Programi kojima model radi na tvom računalu.** Pitanje, podaci iz
goCOP-a i odgovor ne napuštaju računalo. Primjer: LM Studio.

**Programi kojima model radi kod proizvođača, na internetu.** Ono što alat
vrati iz goCOP-a ide na poslužitelj proizvođača modela. Primjer za
razgovor: goose. Primjeri za programere: OpenCode, Codex, Claude Code,
Gemini CLI, Google Antigravity, Cursor i VS Code s Copilotom.

Neki programi znaju oboje. OpenCode i goose, na primjer, mogu raditi i s
modelom na tvom računalu.

Neki programi spajaju MCP preko poslužitelja proizvođača, a ne s tvog
računala. Takvi do goCOP-a ne dolaze, jer goCOP prima pitanja samo s ovog
računala, iz lokalne mreže i preko Tailscalea. Tako je s razgovorom u
Claudeu i u ChatGPT-u kad se goCOP doda kao konektor. Claude Code, i kao
kartica Code u Claude aplikaciji, te Codex spajaju se izravno s tvog
računala i rade.

Za vodostaje, protoke i druge podatke koji nisu javni koristi program s
modelom na svom računalu. Ako koristiš model na internetu, proizvođač
modela vidi sve što mu goCOP vrati.

Popis nije preporuka. Programi se brzo mijenjaju, pa u uputama svog
programa provjeri kako se dodaje MCP poslužitelj.

## Kako to radi

**Ključ.** Program s modelom pita goCOP samo uz tvoj ključ. Ključ sam
izrađuješ na svom profilu, na računalu na koje se spajaš (vidi gore).

**Vidiš li stranicu, vidiš i alat.** Alat za letve i vodostaje dobiva samo
tko u izborniku ima Očitanja, alat za dionice i objekte tko ima Registre, a
alat za događanja tko ima Dokumente. Alate označene „svatko” dobiva svaki
korisnik. Ako model ipak pita alat koji ti ne pripada, goCOP ga odbije i to
zapiše.

**Čitanje i upis.** Novi ključ samo čita. Na ključu možeš uključiti upis.
Tek tada program s modelom dobiva i alate za upis.

**Upis uvijek u dva koraka.** Alat za upis prvi put ništa ne upisuje, nego
složi prijedlog: što piše sada, a što bi pisalo poslije. Program s modelom
ti ga pokaže. Upisuje se tek kad potvrdiš. Prijedlog vrijedi 10 minuta i
može se potvrditi samo jednom. Ponovljen upis istih podataka ništa ne
udvostruči.

**Zapis.** Svako pitanje ostaje zapisano na računalu: tko je pitao, koji
alat i koliko je trajalo.

**Granice.** Jedno pitanje traje najviše 30 sekundi. Preko jednog ključa
može se pitati najviše 60 puta u minuti.

## Ključ za pomoćnika, korak po korak

Odjeljak „Ključevi za pomoćnika” vidi se na profilu samo kad je pomoćnik na
tom računalu pokrenut. Dok ne promijeniš privremenu lozinku, odjeljak je
zaključan. Tuđim očima se ključevi ne vide i ne mijenjaju.

1. U pregledniku otvori goCOP računala na koje će se spajati program s
   modelom i prijavi se. Otvori Profil i klikni „Ključevi za pomoćnika”.
2. Pod „Novi ključ” upiši *Ime ključa*, po kojem ćeš znati gdje se ključ
   koristi, npr. „LM Studio na laptopu”.
3. Klikni **Izradi ključ**. Ključ se prikaže u zelenom okviru, samo
   tada. Klikni **Kopiraj ključ**. goCOP ključ poslije ne može ponovno
   pokazati.
4. U programu s modelom upiši adresu tog računala s nastavkom `/mcp` i
   ključ.
   Gdje se to upisuje, ovisi o programu. Obično izgleda ovako:

   ```json
   {"mcpServers": {"goCOP": {"type": "http", "url": "http://ime-racunala/mcp",
     "headers": {"Authorization": "Bearer gocop_…"}}}}
   ```

   Umjesto `ime-racunala` upiši ime ili adresu računala na kojem je ključ
   izrađen, a umjesto `gocop_…` ključ koji si kopirao.

**Upis.** Uz novi ključ piše „samo čita”. Gumbom **Uključi upis** uz ključ,
nakon potvrde, program s modelom dobiva i alate za upis. Tada uz ključ
piše „čita i upisuje uz tvoju potvrdu”. Upis može uključiti svatko na svom
ključu, ali alat upisuje samo ono što bi i sam smio upisati u programu (vidi
[Upis](#upis)). **Isključi upis** vraća ključ na čitanje.

**Opoziv.** Ključ koji više ne koristiš ili si ga izgubio ukloni gumbom
**Opozovi**. Program koji ga koristi odmah prestaje čitati goCOP. Možeš
imati najviše 20 ključeva.

## Kako čitati opis alata

Svaki alat ima ime na engleskom, npr. `get_station`. To ime vidi program s
modelom; ti ga ne moraš pamtiti. Uz svaki alat piše:

- **Tko ga dobiva:** koja stranica u izborniku treba za taj alat.
- **Što mu se zadaje:** što model upiše u pitanje. U zagradi je ime polja
  kako ga vidi model.
- **Što vraća:** što model dobije natrag.
- **Pazi:** granice i česte zamke.
- **Primjer:** kako bi ti to pitao.

Datum se zadaje kao `2026-12-10`, a sat kao `2026-12-10T07:00`. Sva vremena
su naše vrijeme.

## Pomoć i osnovno

### `search_knowledge`

Traži u Pomoći programa i u uputama kako se nešto radi u goCOP-u.

- **Tko ga dobiva:** svatko.
- **Što mu se zadaje:** riječi koje se traže (`query`); koliko odlomaka
  najviše (`limit`, zadano 5, najviše 10).
- **Što vraća:** odlomke iz Pomoći s poveznicom na poglavlje.
- **Pazi:** podatke (vodostaje, dionice, ljude) ne daje; za njih su drugi
  alati.
- **Primjer:** „Kako se proglašava redovna obrana na dionici?”

### `read_help`

Čita cijelo poglavlje Pomoći kad isječak iz `search_knowledge` nije
dovoljan.

- **Tko ga dobiva:** svatko.
- **Što mu se zadaje:** poveznicu na poglavlje (`anchor`); najviše znakova
  (`max_chars`, zadano 8.000, najviše 30.000).
- **Što vraća:** tekst poglavlja. Dugo poglavlje se skrati, a ostatak se
  navodi poveznicama.
- **Primjer:** „Pročitaj mi cijelo poglavlje o dnevnom listu.”

### `whoami`

Kaže tko pita: ime, ulogu, dužnosti, sektore i područja, što smiješ
upisivati i koje stranice vidiš.

- **Tko ga dobiva:** svatko.
- **Što mu se zadaje:** ništa.
- **Što vraća:** tvoje dužnosti i prava po stranicama.
- **Pazi:** model ga pita samo kad odgovor ovisi o tome tko pita.
- **Primjer:** „Koja je moja dionica?”, „Smijem li ja upisati očitanje?”

### `calculate`

Računa umjesto modela: razliku, koliko je do praga, zbroj, prosjek,
postotak i pretvorbu jedinica. Model ne smije računati napamet.

- **Tko ga dobiva:** svatko.
- **Što mu se zadaje:** račun od brojeva (`expression`), ili broj s
  jedinicom iz koje i u koju se pretvara (`value`, `from`, `to`).
- **Što vraća:** rezultat.
- **Primjer:** „Koliko je to u litrama u sekundi?”

## Letve i očitanja

### `list_stations`

Popis letvi sa šiframa: na jednoj vodi, u sektoru ili u branjenom
području.

- **Tko ga dobiva:** tko ima Očitanja.
- **Što mu se zadaje:** voda (`water`), sektor (`sector`), branjeno
  područje (`area`), dio imena (`query`), samo letve s očitanjima
  (`only_with_readings`).
- **Što vraća:** letve sa šifrom, vodom, sektorom i područjem.
- **Pazi:** vodostaje ne daje.
- **Primjer:** „Koje letve ima Sektor B na Dunavu?”

### `get_station`

Jedna letva sada: zadnji vodostaj i protok, koliko je očitanje staro,
raste li ili pada, koliko je do pragova, najviši i najniži vodostaj u nizu,
višegodišnji srednji protok, kota nule i kvar mjernog uređaja.

- **Tko ga dobiva:** tko ima Očitanja. Kotu, pragove i stacionažu vidi
  samo tko ih vidi i u programu.
- **Što mu se zadaje:** šifra ili ime letve (`station`); mjesec za
  srednji protok (`month`, 1–12, zadano sadašnji).
- **Što vraća:** sadašnje stanje letve i promjenu za 24 sata. Srednji
  protok stiže za godinu i za izabrani mjesec, iz arhive. U promjenu ne
  ulaze vrijednosti uređaja koji je operater označio u kvaru.
- **Pazi:** prag koji vodostaj doseže nije proglašena obrana. Je li obrana
  proglašena, kaže `get_defense_status`. Kad arhiva nema dovoljno punih
  godina, srednjeg protoka nema, a odgovor kaže koliko godina ima.
- **Primjer:** „Raste li Drava kod Osijeka?” ili „Koliki je srednji protok
  Drave kod Osijeka u ožujku?”

### `get_readings`

Kako se letva kretala kroz razdoblje, s najvišim i najnižim vodostajem po
danima.

- **Tko ga dobiva:** tko ima Očitanja.
- **Što mu se zadaje:** letva (`station`); razdoblje od–do (`from`,
  `to`) ili zadnjih toliko sati (`hours`) ili dana (`days`); najviše
  očitanja (`limit`, zadano 500).
- **Što vraća:** očitanja, najnovije prvo, i sažetak razdoblja. Vrijednosti
  uređaja koji je operater označio u kvaru ostaju na popisu, ali u sažetak ne
  ulaze.
- **Pazi:** najviše 31 dan; bez razdoblja zadnjih 7 dana. Očitanja
  starija od 90 dana daje `get_archive_series`.
- **Primjer:** „Kako se kretala Karašica zadnjih tjedan dana?”

### `get_latest_readings`

Stanje svih letvi sada, ili samo na jednoj vodi, u sektoru ili području.

- **Tko ga dobiva:** tko ima Očitanja.
- **Što mu se zadaje:** voda (`water`), sektor (`sector`), područje
  (`area`); prag stadija (`threshold`): pripremno stanje, redovna obrana,
  izvanredna obrana ili izvanredno stanje.
- **Što vraća:** zadnje očitanje svake letve. Uz prag stadija vraća
  najviše 15 letava najbližih tom pragu, već poredanih, s time koliko do
  praga nedostaje ili za koliko je voda iznad njega.
- **Pazi:** promjena je prema prethodnom očitanju, ne za 24 sata. Dosegnut
  prag nije proglašena obrana. Letve s kvarom mjernog uređaja ili starim
  mjerenjem ne ulaze u poredak, nego stoje zasebno, s razlogom. Kad je
  mjerni uređaj u kvaru, treba ga ispraviti na terenu ili čeka ručno
  očitanje, uz letvu stoji ista rečenica kao znak na stranici Očitanja.
  Kad je voda ispod dosega mjernog uređaja, prava voda je niža od
  vodostaja koji uređaj pokazuje.
  Letva koja javlja samo protok ima protok umjesto vodostaja.
- **Primjer:** „Kakvo je stanje na Dravi?” ili „Koje su letve najbliže
  redovnoj obrani?”

### `get_history`

Daleka prošlost letve iz arhive: kad je zadnji put bilo ovoliko, povratni
vodostaji i veliki valovi.

- **Tko ga dobiva:** tko ima Očitanja.
- **Što mu se zadaje:** letva (`station`); vodostaj za pitanje „kad je
  zadnji put” (`level_cm`, zadano sadašnji); iznad ili ispod
  (`direction`); gledaj samo do dana (`until`).
- **Što vraća:** sadašnji vodostaj, povratne vodostaje i valove iz
  arhive.
- **Pazi:** val iz arhive nije proglašena obrana.
- **Primjer:** „Kad je Dunav kod Batine zadnji put bio ovako visok?”

### `get_archive_series`

Stari vodostaji ili protoci jedne letve iz arhive, po danima ili satima.

- **Tko ga dobiva:** tko ima Očitanja.
- **Što mu se zadaje:** letva (`station`); prvi i zadnji dan (`from`,
  `to`); vodostaj ili protok (`quantity`, zadano vodostaj); po danima ili
  satima (`step`, zadano po danima); samo sažetak bez niza
  (`summary_only`).
- **Što vraća:** vrijednosti od najstarije, najvišu i najnižu s danom, broj
  vrijednosti, izvore i dane ili sate bez podataka. Uz svaki izvor piše je
  li vrijednost izmjerena, ručna ili preračunata, i je li dnevni srednjak
  ili jutarnje očitanje.
- **Pazi:** po satima najviše 31 dan, po danima najviše 50 godina. Dugačak
  niz dođe u dijelovima. Vrijednosti mjernog uređaja u kvaru nisu u nizu.
  Ispravci i bilješke upisani na historijatu letve ovdje se ne vide.
  Računalo bez arhive javi da je nema.
- **Primjer:** „Koliki je bio vodostaj Drave kod Osijeka u lipnju 2013.?”

### `get_longitudinal_profile`

Val uzduž rijeke: letve redom nizvodno, sada ili u nekom terminu
prognoze.

- **Tko ga dobiva:** tko ima Očitanja.
- **Što mu se zadaje:** rijeka (`water`); termin (`term`): sada, za 12
  sati ili jedan od idućih šest dana u 7 h; izdanje prognoze (`issued_at`).
- **Što vraća:** letve redom nizvodno, s vodom u odnosu na uobičajenu vodu
  zadnjih dana.
- **Pazi:** „nula” profila je uobičajena voda zadnjih dana, ne nula letve.
  Letva koja u satu izdanja još nije izmjerena ima izračunat broj, a ne
  mjerenje.
- **Primjer:** „Gdje je sada vrh vala na Dravi?”

## Prognoza

### `get_forecast`

Prognoza jedne letve, s brojevima kakvi stoje na stranici prognoze.

- **Tko ga dobiva:** tko ima Očitanja.
- **Što mu se zadaje:** letva (`station`); izdanje (`issued_at`, zadano
  zadnje).
- **Što vraća:** vodostaj u 7 h svakog dana, vrh vala, pojas nesigurnosti,
  napomene izdanja i zadnje mjerenje.
- **Pazi:** granice pojasa nisu najniži i najviši vodostaj. Dosegnut prag
  nije proglašena obrana. Kad letve nema u izdanju, razlog piše u
  napomenama. Odgovor kaže i dokle seže satni lanac; to nije rok do kojeg
  prognoza vrijedi. Kad vrha vala unutar prognoze nema, napomena kaže
  raste li voda ili pada do kraja prognoze, a vrh koji je već prošao je
  tako i označen.
- **Primjer:** „Što kaže prognoza za Aljmaš?”

### `get_forecasts_summary`

Prognoza više letvi odjednom: cijelo izdanje, jedna voda, sektor ili
područje.

- **Tko ga dobiva:** tko ima Očitanja.
- **Što mu se zadaje:** voda, sektor, područje, izdanje (`water`,
  `sector`, `area`, `issued_at`).
- **Što vraća:** za svaku letvu vrh vala, dosegnut prag i napomene.
- **Primjer:** „Hoće li ijedna letva u Sektoru B doseći prag ovaj tjedan?”

### `compare_forecasts`

Mađarska, srpska ili austrijska prognoza letve, usporedo s našom.

- **Tko ga dobiva:** tko ima Očitanja.
- **Što mu se zadaje:** letva (`station`); naše izdanje (`issued_at`);
  jedan sat koji se uspoređuje (`target`).
- **Što vraća:** tuđe prognoze i koliko su više ili niže od naše. Bez
  letve vraća skupine letava s tuđim prognozama, po danima; tuđa letva s
  druge obale preračuna se na našu.
- **Pazi:** razlika je tuđa minus naša, pa je negativna kad je tuđa niža.
- **Primjer:** „Kako se naša prognoza za Mohács slaže s mađarskom?”

## Kiša, snijeg i led

### `get_rain`

Kiša po slivovima: koliko je palo, koliko se očekuje i upozorenje Jače
oborine.

- **Tko ga dobiva:** tko ima Očitanja.
- **Što mu se zadaje:** međusliv (`basin`: oznaka ili ime, ili rijeka
  Drava, Mura ili Dunav za sve njene međuslivove; zadano svi); izdanje
  (`issued_at`).
- **Što vraća:** kišu za zadnja 24 i 72 sata, zadnjih 7 dana i iduća 48
  sati, i letve nizvodno koje bi mogle porasti.
- **Primjer:** „Koliko je kiše palo iznad Borla zadnja tri dana?”

### `get_snow`

Snijeg u Alpama i opasnost od topljenja.

- **Tko ga dobiva:** tko ima Očitanja.
- **Što mu se zadaje:** ništa.
- **Što vraća:** koliko se vode od kiše i topljenja očekuje u idućih pet
  dana po rijekama i slivovima, koliko je od toga snijeg, i uzbunu kad je
  ima.
- **Primjer:** „Ima li u Alpama snijega koji bi se mogao naglo otopiti?”

### `get_ice`

Prognoza leda na Dunavu i Dravi.

- **Tko ga dobiva:** tko ima Očitanja.
- **Što mu se zadaje:** postaja leda ili rijeka (`station`, zadano sve).
- **Što vraća:** procjenu leda po zbroju hladnoće i zadnje opaženo stanje
  leda.
- **Pazi:** procjena nije opaženi led ni proglašena obrana. Postaja bez
  današnjih temperatura nema procjene.
- **Primjer:** „Prijeti li led na Dunavu ovaj tjedan?”

## Dionice, objekti i obrana

### `list_sections`

Popis dionica sa šiframa.

- **Tko ga dobiva:** tko ima Registre.
- **Što mu se zadaje:** sektor, područje, dio šifre ili opisa (`sector`,
  `area`, `query`).
- **Što vraća:** dionice sa šifrom, vodom i branjenim područjem.
- **Primjer:** „Koje su dionice u branjenom području 16?”

### `get_section`

Jedna dionica: nasipi, objekti, ugrožena naselja, mjerodavne letve s
pragovima i zaduženi ljudi.

- **Tko ga dobiva:** tko ima Registre.
- **Što mu se zadaje:** šifra dionice (`section`), npr. `B.16.2`.
- **Što vraća:** sve što o dionici piše u registru.
- **Primjer:** „Tko je rukovoditelj na dionici B.16.2?”

### `read_section_rows`

Dionica redak po redak, za usporedbu s Privitkom 1: opis, poddionice,
nasipi, objekti, naselja i letve, i kad su prazni.

- **Tko ga dobiva:** tko ima Registre.
- **Što mu se zadaje:** šifra dionice (`section`); poddionica (`part`)
  kad treba samo jedna.
- **Što vraća:** retke s oznakom svakog retka.
- **Pazi:** ljudi nema; za njih je `get_section`.
- **Primjer:** „Usporedi dionicu B.16.2 s Privitkom 1.”

### `list_structures`

Popis objekata: crpnih stanica, ustava, sifona i ostalih.

- **Tko ga dobiva:** tko ima Registre.
- **Što mu se zadaje:** vrsta (`kind`, zadano crpne stanice i ustave),
  sektor, područje, dio naziva (`sector`, `area`, `query`).
- **Što vraća:** objekte sa šifrom, vrstom i mjestom, i koliko ih je.
- **Primjer:** „Koliko crpnih stanica ima Sektor B?”

### `get_structure`

Jedan objekt: pogon, letve uz objekt i zadnja očitanja zapornica i
agregata.

- **Tko ga dobiva:** tko ima Registre.
- **Što mu se zadaje:** naziv ili šifra objekta (`structure`); koliko
  zadnjih očitanja (`readings`, zadano 10, najviše 100).
- **Što vraća:** objekt s očitanjima i koliko su stara.
- **Primjer:** „Radi li crpna stanica Zlatna Greda?”

### `list_areas`

Ustroj obrane: sektori, branjena područja s rukovoditeljem obrane i
zamjenikom, i ugovorne tvrtke.

- **Tko ga dobiva:** tko ima Registre.
- **Što mu se zadaje:** sektor (`sector`).
- **Što vraća:** sektore i područja s ljudima i tvrtkama.
- **Primjer:** „Tko je rukovoditelj obrane u branjenom području 17?”

### `get_defense_status`

Traje li obrana: stadij koji je proglašen na svakoj dionici i, za jednu
dionicu, kad je što proglašeno.

- **Tko ga dobiva:** svatko.
- **Što mu se zadaje:** dionica (`section`, tada i povijest), sektor,
  područje, samo dionice u obrani (`sector`, `area`, `only_in_defense`);
  razdoblje povijesti (`from`, `to`, zadano zadnjih godinu dana).
- **Što vraća:** stadij po dionicama i koliko je dionica u kojem stadiju.
- **Pazi:** stadij se čita iz proglašenja, a ne iz vodostaja ni prognoze.
- **Primjer:** „Je li igdje u Sektoru B proglašena obrana?”

### `list_events`

Što se dogodilo: tko je što upisao, proglasio ili promijenio.

- **Tko ga dobiva:** tko ima Dokumente.
- **Što mu se zadaje:** razdoblje (`from`, `to`); vrsta događaja
  (`module`), npr. obrana, dnevnik, dežurstva ili očitanja; sektor,
  područje, osoba (`sector`, `area`, `person`); koliko najviše (`limit`,
  zadano 50, najviše 200); nastavak od prošlog odgovora (`before`).
- **Što vraća:** događaje redom. Kad ih ima više, odgovor kaže odakle
  nastaviti, pa se popis čita do kraja.
- **Pazi:** obrisan zapis je označen; on nije sadašnje stanje. Uvezeni
  prijepisi starih dnevnika i dnevnici A.2 i A.3 nisu u Događanjima, pa
  „nema u Događanjima” ne znači „nema u dnevniku”.
- **Primjer:** „Što je jučer upisano u dnevnik COP-a?”

### `check_completeness`

Što nedostaje u podacima: letve bez kote nule, pragova ili stacionaže,
neucrtani objekti i vode, dionice bez nasipa ili letve.

- **Tko ga dobiva:** tko ima Registre.
- **Što mu se zadaje:** sektor, područje ili dionica (`sector`, `area`,
  `section`).
- **Što vraća:** popis onoga što treba upisati.
- **Primjer:** „Što još treba upisati za branjeno područje 16?”

### `get_geometry`

Crta ili točka jednog zapisa kako je ucrtan na Karti: nasip ili drugi
objekt, letva, voda, dionica, granica branjenog područja ili sektora.

- **Tko ga dobiva:** tko ima Registre, samo preko /mcp. Letvica ga nema.
- **Što mu se zadaje:** vrsta zapisa (`kind`: `structure`, `station`,
  `watercourse`, `section`, `area`, `sector`); id, šifra ili naziv (`id`,
  za područje broj, za sektor oznaka); najviše točaka (`max_points`,
  zadano 300, najviše 1000).
- **Što vraća:** pojednostavljenu crtu ili točku (GeoJSON, dužina pa
  širina), broj točaka, koliko je crta pojednostavljena u metrima i duljinu
  crte u km. Kad crte nema, kaže zašto.
- **Pazi:** km na nasipu su km po nasipu, a ne rkm uz vodu. Dionica nema
  vlastitu crtu, pa alat vraća dio crte vode između km poddionice. Granice
  područja i sektora stoje u datoteci na računalu i ne idu razmjenom. U
  popisu alata ovaj alat nosi oznaku `gocop/samo-mcp`, po kojoj ga drugi
  programi mogu izostaviti.
- **Primjer:** „Je li nasip Ravnica ucrtan i koliko je dug?”

### `check_sections`

Slažu li se km upisani u dionicama s crtama na Karti, za jedno branjeno
područje ili jednu dionicu.

- **Tko ga dobiva:** tko ima Registre, samo preko /mcp. Letvica ga nema.
- **Što mu se zadaje:** branjeno područje (`area`) ili dionica
  (`section`); po želji tolerancije u metrima: rupa ili preklapanje po km
  (`gap_m`, zadano 50), objekt od svoje crte i razlika km objekta
  (`off_line_m`, zadano 100), kraj i duljina nasipa (`end_m`, zadano 200),
  letva od crte vode (`station_m`, zadano 500), pomak km letava
  (`station_km_m`, zadano 500). Drugi parametri se odbijaju.
- **Što vraća:** najviše 40 neslaganja, najveća prva, s razlikom u
  metrima: rupe i preklapanja poddionica uz istu obalu, nasipe koji se
  preklapaju ili izlaze iz poddionice, krajeve i duljine nasipa, objekte i
  letve daleko od crte ili s drukčijim km. Kad voda ima barem tri letve
  i medijan njihove razlike karta − upis prelazi `station_km_m`, dolazi
  jedan nalaz `rkm_calibration` za vodu, s medijanom i rasponom; letve
  dalje od crte vode nego `station_m` u medijan ne ulaze. Letva
  tada dolazi samo kad i njezina razlika i razlika bez medijana prelaze
  `station_km_m`. Uz to piše koliko ih je još i što se
  nije dalo provjeriti.
- **Pazi:** ništa ne ispravlja. Rupa između dionica može biti namjerna,
  uz visoku obalu. Letva ima veću toleranciju jer crta vode ide sredinom
  rijeke, a letva stoji na obali. Km na karti dolazi iz rkm točaka na
  crti vode, pa pomak svih letava jedne vode obično znači krive rkm
  točke. U poddionici uz obje obale obala nasipa čita se iz naziva („l.o.”,
  „d.o.”); nasip bez nje se ne uspoređuje. Sekundarni i obuhvatni nasip i
  obaloutvrda smiju se preklapati s glavnim, pa se takvi parovi samo
  broje. Bez točaka rkm na vodi km se ne mogu usporediti.
- **Primjer:** „Slažu li se dionice branjenog područja 16 s kartom?”

## Vodotoci

### `list_watercourses`

Vode iz registra: kategorija, red i kamo se ulijevaju.

- **Tko ga dobiva:** tko ima Registre.
- **Što mu se zadaje:** dio naziva (`query`), kategorija (`category`),
  samo vode s dionicom ili letvom (`only_used`), sektor (`sector`).
- **Što vraća:** vode sa šifrom, kategorijom i ušćem.
- **Primjer:** „U što se ulijeva Vučica?”

## Propisi

### `search_regulations`

Traži u propisima po riječima ili po broju članka. Bez riječi daje popis
propisa u programu.

- **Tko ga dobiva:** svatko.
- **Što mu se zadaje:** riječi ili broj članka (`query`); samo u jednom
  propisu (`regulation`); koliko najviše (`limit`, zadano 20, najviše 50).
- **Što vraća:** pogotke s propisom, dijelom i isječkom.
- **Primjer:** „Što propis kaže o izvanrednoj obrani?”

### `get_regulation_part`

Tekst jednog članka, točke, glave ili priloga, kako sada vrijedi ili kako
je vrijedio na neki dan.

- **Tko ga dobiva:** svatko.
- **Što mu se zadaje:** propis (`regulation`) i dio (`part`), npr. „članak
  119”; dan za stariji tekst (`date`) ili izvorni tekst i tekst poslije
  pojedine izmjene (`state`, iz `get_regulation_history`); najviše znakova
  (`max_chars`, zadano 12.000, najviše 40.000).
- **Što vraća:** tekst dijela.
- **Primjer:** „Pročitaj mi članak 119.”

### `get_regulation_history`

Kad je i čime propis mijenjan, i koji je tekst vrijedio na neki dan.

- **Tko ga dobiva:** svatko.
- **Što mu se zadaje:** propis (`regulation`); dan (`date`).
- **Što vraća:** izmjene redom.
- **Primjer:** „Kad je Plan zadnji put mijenjan?”

## Računalo, uređaji i prijave

### `get_node_status`

Radi li ovo računalo kako treba: inačica programa, zadnja razmjena s
drugim računalima, koliko zapisa još nije stiglo do njih i kad je zadnje
izdanje prognoze.

- **Tko ga dobiva:** svatko. Globalni administrator dobiva i stanje svakog
  računala u mreži te greške iz dnevnika za zadnja 24 sata.
- **Što mu se zadaje:** ništa.
- **Primjer:** „Je li razmjena s uredom prošla?”

### `get_device_status`

Radi li mjerni uređaj na letvi kako treba: ispravak po ručnom očitanju i
od kada vrijedi, razlika između ručnog očitanja i uređaja, kvar, rupe u
preuzimanju i odbačene vrijednosti s razlogom.

- **Tko ga dobiva:** tko ima Očitanja.
- **Što mu se zadaje:** letva (`station`); koliko dana unatrag (`days`,
  zadano 30, najviše 90).
- **Što vraća:** stanje uređaja kroz razdoblje. Na početku stoji kratak
  sažetak: šalje li uređaj uopće i od kada šuti, je li vrijednost
  zaglavljena i kad je letva zadnji put ručno očitana.
- **Pazi:** kvar znači zaglavljenu vrijednost. Uređaj koji ništa ne šalje
  nije u kvaru, nego šuti, i sažetak to kaže zasebno.
- **Primjer:** „Zašto su vrijednosti s mjernog uređaja na Vukovaru
  odbačene?”

### `list_bug_reports`

Prijave grešaka, prijedlozi i pitanja poslani ikonom kukca, s odgovorima
administratora.

- **Tko ga dobiva:** svatko. Globalni administrator vidi sve prijave, a
  ostali samo svoje.
- **Što mu se zadaje:** stanje (`state`: nova, u radu, riješeno), vrsta
  (`kind`: greška, prijedlog, pitanje), samo moje (`mine`), od dana
  (`since`), koliko najviše (`limit`, zadano 20, najviše 50).
- **Što vraća:** prijave, najnovije prvo.
- **Primjer:** „Je li netko odgovorio na moju prijavu?”

## Upis

Ove alate program s modelom dobiva samo uz ključ s uključenim upisom.
Svaki radi u dva koraka: prvo prijedlog, a upis tek kad ga potvrdiš.
Potvrda ide istim alatom s oznakom prijedloga (`proposal`) i
`confirm=true`.

### `update_station`

Mijenja položaj letve na karti, stacionažu, vodu na kojoj stoji i oznaku
da letva traži pregled.

- **Tko ga dobiva:** ključ s upisom. Upisuje samo tko smije uređivati
  barem jednu dionicu te letve.
- **Što mu se zadaje:** letva (`station`) i samo ono što se mijenja:
  koordinate (`latitude`, `longitude`), stacionaža (`stationing`, npr.
  „rkm 271+900”), šifra vode (`watercourse_code`), traži pregled i
  napomena uz pregled (`needs_review`, `review_note`).
- **Što vraća:** prijedlog „sada → poslije”, a nakon potvrde ono što je
  upisano.
- **Pazi:** kotu nule i pragove ne mijenja i ništa ne briše.
- **Primjer:** „Letva Ilok stoji na krivom mjestu na karti, pomakni je
  ovamo.”

### `set_watercourse_line`

Ucrtava tok vode na kartu, isto kao učitavanje toka na stranici vode, po
želji s točkama poznate stacionaže.

- **Tko ga dobiva:** ključ s upisom globalnog administratora.
- **Što mu se zadaje:** šifra vode (`watercourse_code`); crta toka
  (`geojson`); točke s riječnim kilometrom (`anchors`); zamijeni postojeći
  tok (`replace`).
- **Što vraća:** sažetak prije i poslije.
- **Pazi:** točka stacionaže smije biti najviše 0,5 km od crte toka.
- **Primjer:** „Ucrtaj tok Vuke iz ove datoteke.”

### `correct_journal_entries`

Ispravlja krivo prepisane zapise u prijepisu starog dnevnika COP-a, kao
gumb Ispravi: sat, vrstu, branjeno područje, tko je javio i tekst.

- **Tko ga dobiva:** ključ s upisom. Upisuje samo tko smije ispravljati
  taj prijepis i u programu.
- **Što mu se zadaje:** prijepis (`journal`) i ispravci (`corrections`):
  koji zapis, koje polje, što sada piše i što treba pisati.
- **Što vraća:** prijedlog „sada → poslije”, a nakon potvrde ispravljene
  zapise.
- **Pazi:** najviše 50 ispravaka odjednom. Samo prijepis, nikad današnji
  dnevnik. Dan zapisa se ne mijenja. „Sada” mora točno odgovarati onome što
  piše.
- **Primjer:** „U prijepisu za 1965. sat u trećem zapisu nije 17:30 nego
  11:30.”

### `record_manual_readings`

Upisuje više ručnih očitanja jedne letve odjednom, npr. iz poruka
mjeritelja ili kad treba nadoknaditi zaostatak.

- **Tko ga dobiva:** ključ s upisom. Upisuje samo tko smije upisati ručno
  očitanje na toj letvi, tj. ima dužnost u sektoru koji letvu prati.
- **Što mu se zadaje:** letva (`station`); očitanja s vremenom i
  vodostajem u centimetrima (`readings`); tko je očitao (`observer`). Na
  letvi akumulacije ili retencije umjesto centimetara može i kota vode u
  m n. J. m. (`elevation_m`).
- **Što vraća:** prijedlog: što bi se upisalo, što se preskače jer već
  postoji, i razliku prema mjernom uređaju.
- **Pazi:** najviše 50 očitanja odjednom. Jedno današnje očitanje upisuje se
  u programu, ne ovim alatom.
- **Primjer:** „Upiši jutarnja očitanja iz ovih poruka mjeritelja.”

### `correct_station_readings`

Ispravlja krivo preuzeta očitanja letvi: uklanja očitanje, zamjenjuje ili
briše vodostaj ili protok u razdoblju, ili vraća ono što je ispravak
promijenio.

- **Tko ga dobiva:** ključ s upisom globalnog administratora.
- **Što mu se zadaje:** letve (`stations`, najviše 20); razdoblje (`from`,
  `to`, najviše 366 dana); vodostaj ili protok (`quantity`); što učiniti
  (`action`): ukloniti, zamijeniti, obrisati protok ili vratiti; koja
  očitanja (`condition`): izvan raspona, sva ili ona koja se razlikuju od
  drugog izvora; drugi izvor (`danubehis_csv` ili `series`).
- **Što vraća:** prijedlog s brojem očitanja po letvi i primjerima
  „sada → poslije”, a nakon potvrde oznaku ispravka.
- **Pazi:** ručna očitanja ne dira. Uklanja samo očitanja starija od 3
  dana. Stara vrijednost ostaje zapisana, pa se ispravak može vratiti.
- **Primjer:** „Protok na mađarskoj letvi od 1. do 10. 10. zamijeni
  protokom s DanubeHIS-a.”
