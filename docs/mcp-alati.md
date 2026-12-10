# Alati pomoćnika (MCP)

Program s modelom (LM Studio, goose, Claude i drugi koji znaju MCP) može
raditi s goCOP-om u ime jednog korisnika. Ovo poglavlje opisuje svaki alat
koji mu goCOP daje: čemu služi, tko ga vidi, što prima i što vraća. Kako se
program s modelom spaja, piše u [uputama administratoru](INSTALACIJA.md)
(odlomak „Pomoćnik preko MCP-a”).

## Kako alati rade

**Adresa i ključ.** Program s modelom spaja se na `/mcp` istog web porta,
npr. `http://ime-racunala/mcp`, i uz svaki upit šalje ključ. Ključ korisnik
sam izradi u Profilu, u odjeljku „Ključevi za pomoćnika”. Vrijedi samo na
računalu na kojem je izrađen, a `/mcp` prima upite samo s tog računala, iz
lokalne mreže i preko Tailscalea.

**Prava ključa su prava korisnika.** Alat vidi i vraća samo ono što
korisnik vidi u programu. Alat iz Očitanja vidi samo tko u izborniku ima
Očitanja, alat iz Registara tko ima Registre, a alat iz Dokumenata tko ima
Dokumente. Alate označene „svatko” vidi svaki korisnik. Alat koji korisnik
ne vidi ne nalazi se na popisu, a poziv takvog alata se odbije i zapiše.

**Ključ za čitanje i ključ s upisom.** Novi ključ samo čita. Na ključu se u
Profilu može uključiti upis. Tek tada program s modelom dobiva i alate za
upis, i to samo preko `/mcp`. Letvica, pomoćnik u samom programu, uvijek
dobiva samo alate za čitanje.

**Upis ide u dva koraka.** Alat za upis prvi put ništa ne upisuje, nego
vraća prijedlog „staro → novo” i oznaku prijedloga. Program s modelom ga
pokaže korisniku. Tek kad korisnik potvrdi, alat se pozove ponovno s
oznakom (`proposal`) i `confirm=true`. Prijedlog vrijedi 10 minuta, samo
jednom i samo za isti alat, istog korisnika i isti ključ. Alati za upis
ništa ne brišu osim onoga što izričito kažu, a ponovljen upis istih
podataka ništa ne udvostruči.

**Granice.** Jedan poziv alata traje najviše 30 sekundi. Po ključu prolazi
najviše 60 upita u minuti, a ukupno 300. Svaki poziv ostaje u zapisu
poziva na računalu: tko je pitao, koji alat, s kojim ulazom i koliko je
trajao.

**Vrijeme.** Sva vremena u ulazu i izlazu su naše vrijeme
(Europe/Zagreb). Datum se piše `YYYY-MM-DD`, a sat `YYYY-MM-DDTHH:MM`.

**Sjemenke.** Uz alate `/mcp` daje i gotove upute za model, npr. kako
raditi s goCOP-om ili kako čitati prognozu. Program s modelom ih nudi kao
predloške (prompts).

Primjeri u ovom poglavlju su izmišljeni.

## Ključ za pomoćnika, korak po korak

Ključ svatko izrađuje sam, na svom profilu. Odjeljak „Ključevi za
pomoćnika” vidi se na profilu samo kad je pomoćnik na tom računalu
pokrenut. Dok korisnik ne promijeni privremenu lozinku, odjeljak je
zaključan. Tuđim očima se ključevi ne vide i ne mijenjaju.

1. Otvori Profil i u popisu odjeljaka klikni „Ključevi za pomoćnika”.
2. Pod „Novi ključ” upiši *Ime ključa*, po kojem ćeš znati gdje se ključ
   koristi, npr. „LM Studio na laptopu”.
3. Klikni **Izradi ključ**. Ključ se prikaže u zelenom okviru, samo
   sada. Klikni **Kopiraj ključ**. goCOP pamti samo sažetak ključa, pa
   izgubljen ključ ne može ponovno pokazati.
4. Upiši adresu `/mcp` tog računala i ključ u program s modelom. Oblik
   ovisi o programu, a obično je ovakav:

   ```json
   {"mcpServers": {"goCOP": {"type": "http", "url": "http://ime-racunala/mcp",
     "headers": {"Authorization": "Bearer gocop_…"}}}}
   ```

   `ime-racunala` je ime ili adresa računala na kojem je ključ izrađen, a
   `gocop_…` je ključ koji si kopirao.

**Ključ za čitanje i ključ s upisom.** Novi ključ samo čita; u popisu uz
njega piše „samo čita”. Upis se uključuje gumbom **Uključi upis** uz ključ,
nakon potvrde. Tada uz ključ piše „čita i upisuje uz tvoju potvrdu”, a
program s modelom dobiva i alate za upis. Upis može uključiti svatko na
svom ključu, ali alat upisuje samo ono što bi korisnik smio upisati i u
programu (vidi odjeljak [Upis](#upis)). **Isključi upis** vraća ključ na
čitanje.

**Opoziv.** Ključ koji više ne koristiš ili si ga izgubio opozovi gumbom
**Opozovi** uz ključ. Opozvan ključ odmah prestaje raditi. Korisnik može
imati najviše 20 ključeva.

## Pomoć, znanje i osnovno

### `search_knowledge`

Traži u Pomoći programa i u uputama kako čitati goCOP. Model ga zove prije
odgovora o tome kako se nešto radi u programu.

- Tko: svatko.
- Ulaz: `query` (obavezno), riječi koje se traže; `limit`, najviše
  odlomaka (zadano 5, najviše 10).
- Vraća: odlomke s poveznicom na Pomoć (`/pomoc#sidro`) ili na uputu
  (`uputa:ime#odjeljak`). Prvi pogodak je cijeli, ostali su isječci.
- Granice: podatke (vodostaje, dionice, ljude) ne daje; za njih su drugi
  alati.
- Primjer: „Kako se proglašava redovna obrana na dionici?”

### `read_help`

Čita poglavlje Pomoći ili uputu po poveznici koju je vratio
`search_knowledge`.

- Tko: svatko.
- Ulaz: `anchor` (obavezno), npr. `/pomoc#prognoze` ili `uputa:prognoza`;
  `max_chars`, najviše znakova (zadano 8.000, najviše 30.000).
- Vraća: tekst poglavlja. Dugo poglavlje se reže, a odlomci koji ne stanu
  navode se sa sidrom.
- Primjer: „Pročitaj mi cijelo poglavlje o dnevnom listu.”

### `whoami`

Kaže tko pita: ime, uloga, dužnosti, sektori i područja, te što korisnik
smije upisivati i koje stranice vidi.

- Tko: svatko.
- Ulaz: nema.
- Vraća: korisnika s ulogom i dužnostima, sektore i područja, te module s
  `can_write` i popisom stranica koje vidi (`contains`).
- Model ga zove samo kad odgovor ovisi o korisniku.
- Primjer: „Koja je moja dionica?”, „Smijem li ja upisati očitanje?”

### `calculate`

Računa umjesto modela: razliku, koliko je do praga, zbroj, prosjek,
postotak i pretvorbu jedinica.

- Tko: svatko.
- Ulaz: ili `expression` (brojevi i `+ - * / ( )`, bez jedinica), ili
  `value`, `from` i `to` za pretvorbu, npr. iz `m3/s` u `l/s`.
- Vraća: rezultat računa.
- Primjer: „Koliko je to u litrama u sekundi?”

## Letve i očitanja

### `list_stations`

Popis letvi sa šiframa, na vodi, u sektoru ili području.

- Tko: tko ima Očitanja.
- Ulaz: `water` (dio naziva vode), `sector` (npr. `B`), `area` (broj
  branjenog područja), `query` (dio imena ili šifre),
  `only_with_readings` (samo letve s očitanjima).
- Vraća: letve sa šifrom, vodom, sektorom i područjem.
- Granice: vodostaje ne daje; za njih su `get_latest_readings` i
  `get_station`.
- Primjer: „Koje letve ima Sektor B na Dunavu?”

### `get_station`

Jedna letva sada: zadnji vodostaj s protokom i koliko je star, raste li,
koliko je do pragova letve, najviši i najniži vodostaj u nizu, kota nule i
kvar mjernog uređaja.

- Tko: tko ima Očitanja. Podatke iz registra (kota, pragovi, stacionaža)
  vidi tko ih vidi i u programu.
- Ulaz: `station` (obavezno), šifra ili ime letve.
- Vraća: `latest` sa `trend` i `change_24h_cm`, `vs_thresholds`, krajnosti
  niza i stanje uređaja. `stale` znači da očitanje kasni.
- Granice: proglašenu obranu ne daje; za nju je `get_defense_status`.
- Primjer: „Raste li Drava kod Osijeka?”

### `get_readings`

Tijek jedne letve kroz razdoblje, najnovije očitanje prvo, s najvišim i
najnižim vodostajem po danima.

- Tko: tko ima Očitanja.
- Ulaz: `station` (obavezno); razdoblje s `from` i `to`, ili `hours`
  (najviše 744), ili `days` (najviše 31); `limit` (zadano 500, najviše
  2.000).
- Vraća: očitanja i sažetak (`summary`) s promjenom za 24 sata i trendom.
- Granice: najviše 31 dan; zadano zadnjih 7 dana. Za staru povijest je
  `get_history`.
- Primjer: „Kako se kretala Karašica zadnjih tjedan dana?”

### `get_latest_readings`

Stanje svih letvi sada, ili na jednoj vodi, u sektoru ili području.

- Tko: tko ima Očitanja.
- Ulaz: `water`, `sector`, `area`.
- Vraća: zadnje očitanje svake letve. `change_cm` je promjena prema
  prethodnom očitanju, ne za 24 sata. `threshold_reached` je prag letve koji
  vodostaj doseže, ne proglašena obrana.
- Primjer: „Kakvo je stanje na Dravi?”

### `get_history`

Daleka prošlost letve iz arhive: povratni vodostaji, kad je zadnji put bilo
ovoliko i veliki valovi.

- Tko: tko ima Očitanja.
- Ulaz: `station` (obavezno); `level_cm`, vodostaj za pitanje „kad je
  zadnji put” (zadano sadašnji); `direction`, `above` ili `below` (zadano
  oba); `until`, gleda se samo do tog dana.
- Vraća: sadašnji vodostaj (`now`) sa starošću, povratne vodostaje i
  valove iz arhive.
- Granice: val iz arhive nije proglašena obrana.
- Primjer: „Kad je Dunav kod Batine zadnji put bio ovako visok?”

### `get_longitudinal_profile`

Val uzduž rijeke: letve redom nizvodno, sada ili u terminu prognoze.

- Tko: tko ima Očitanja.
- Ulaz: `water` (obavezno), npr. Drava ili Dunav; `term`, `sada`, `12h` ili
  dan `1`–`6` u 7 h (zadano `sada`); `issued_at`, sat izdanja prognoze.
- Vraća: letve redom nizvodno. Nula profila (`zero_cm`, `vs_zero_cm`) je
  medijan vode zadnjih dana, a ne nula letve. Letva koja u satu izdanja još
  nije izmjerena ima `measured_at` i `computed_cm`, broj koji je izračunat,
  a nije izmjeren.
- Primjer: „Gdje je sada vrh vala na Dravi?”

## Prognoza

### `get_forecast`

Prognoza jedne letve, s brojevima kakvi stoje na stranici prognoze.

- Tko: tko ima Očitanja.
- Ulaz: `station` (obavezno); `issued_at`, sat izdanja (zadano zadnje
  izdanje; sat bez izdanja daje najbliže ranije).
- Vraća: `screen` i `days_at_7h` (vrijednost u 7 h svakog dana), vrh vala
  u `peak`, pojas nesigurnosti (`band_low_cm`, `band_high_cm`), napomene
  izdanja i zadnje mjerenje. `hourly_chain` i `daily_model` služe samo za
  objašnjenje zašto prognoza tako izgleda.
- Granice: `threshold_reached` je prag letve koji prognoza doseže, ne
  proglašena obrana. Kad letve nema u izdanju (`in_issue: false`), razlog
  je u napomenama.
- Primjer: „Što kaže prognoza za Aljmaš?”

### `get_forecasts_summary`

Prognoza više letvi odjednom: cijelo izdanje, jedna voda, sektor ili
područje.

- Tko: tko ima Očitanja.
- Ulaz: `water`, `sector`, `area`, `issued_at`.
- Vraća: za svaku letvu vrh vala, dosegnuti prag i napomene.
- Primjer: „Hoće li ijedna letva u Sektoru B doseći prag ovaj tjedan?”

### `compare_forecasts`

Mađarska, srpska ili austrijska prognoza letve, usporedo s našom.

- Tko: tko ima Očitanja.
- Ulaz: `station` (obavezno); `issued_at`, sat našeg izdanja; `target`,
  jedan ciljni sat (bez njega svi sati tuđih prognoza).
- Vraća: tuđa izdanja koja su bila u našem izdanju (`in_issue_*`) i ona
  koja su stigla poslije (`newer_*`). `*_minus_ours_cm` je tuđa minus naša,
  pa je negativno kad je tuđa prognoza niža.
- Primjer: „Kako se naša prognoza za Mohács slaže s mađarskom?”

## Kiša, snijeg i led

### `get_rain`

Kiša po međuslivovima: koliko je palo, koliko se očekuje i upozorenje Jače
oborine.

- Tko: tko ima Očitanja.
- Ulaz: `basin`, oznaka ili ime međusliva (zadano svi); `issued_at`, sat
  izdanja (mijenja samo izdanje, kartica je uvijek sadašnja).
- Vraća: gotove zbrojeve (`fell_24h_mm`, `fell_72h_mm`, `next_48h_mm`,
  `fell_last_7_days_mm`), kišu po danima i karticu upozorenja s letvama
  koje bi mogle porasti.
- Primjer: „Koliko je kiše palo iznad Borla zadnja tri dana?”

### `get_snow`

Snijeg u Alpama i opasnost od topljenja.

- Tko: tko ima Očitanja.
- Ulaz: nema.
- Vraća: rijeke i slivove s vodom koja se u idućih pet dana očekuje od
  kiše i topljenja, koliko je od toga snijeg, i uzbunu kad je ima.
- Primjer: „Ima li u Alpama snijega koji bi se mogao naglo otopiti?”

### `get_ice`

Prognoza leda na Dunavu i Dravi.

- Tko: tko ima Očitanja.
- Ulaz: `station`, postaja leda ili rijeka za sve njezine postaje (zadano
  sve).
- Vraća: procjenu stanja (`estimated_state`) i motrenje po zbroju hladnoće
  (`fdd_watch`), uz zadnje opaženo stanje leda (`last_observation`).
- Granice: procjena nije opaženi led ni proglašena obrana. Postaja bez
  današnjih temperatura nema zbroja.
- Primjer: „Prijeti li led na Dunavu ovaj tjedan?”

## Dionice, objekti i područja

### `list_sections`

Popis dionica sa šiframa, na vodi, u sektoru ili području.

- Tko: tko ima Registre.
- Ulaz: `sector`, `area`, `query` (dio šifre, opisa, vode ili područja).
- Vraća: dionice sa šifrom, vodom i branjenim područjem.
- Primjer: „Koje su dionice u branjenom području 16?”

### `get_section`

Jedna dionica: nasipi, objekti, ugrožena naselja, mjerodavne letve s
pragovima i zaduženi djelatnici.

- Tko: tko ima Registre.
- Ulaz: `section` (obavezno), šifra oblika slovo sektora.područje.broj,
  npr. `B.16.2`.
- Vraća: dionicu s nasipima, objektima, naseljima, letvama i ljudima.
- Primjer: „Tko je rukovoditelj na dionici B.16.2?”

### `read_section_rows`

Dionica redak po redak, za usporedbu s Privitkom 1: opis, poddionice,
nasipi, objekti, naselja, letve i vodomjeri, i kad su prazni.

- Tko: tko ima Registre.
- Ulaz: `section` (obavezno); `part`, redni broj poddionice kad treba samo
  jedna.
- Vraća: retke s oznakom svakog retka i verzijom dionice.
- Granice: djelatnika nema; za njih je `get_section`.
- Primjer: „Usporedi dionicu B.16.2 s Privitkom 1.”

### `list_structures`

Popis objekata po vrsti, nazivu, sektoru ili području.

- Tko: tko ima Registre.
- Ulaz: `kind`, vrsta (`CRPNA_STANICA`, `USTAVA`, `SIFON`, `PREGRADA`,
  `NASIP`, `BRANA`, `CEP`, `PROPUST`, `PRAG`, `OSTALO`; zadano crpne
  stanice i ustave); `sector`, `area`, `query`.
- Vraća: objekte sa šifrom, vrstom i mjestom, i koliko ih je.
- Primjer: „Koliko crpnih stanica ima Sektor B?”

### `get_structure`

Jedan objekt: pogon, letve uz objekt i zadnja očitanja zapornica i
agregata.

- Tko: tko ima Registre.
- Ulaz: `structure` (obavezno), id, šifra ili naziv; `readings`, broj
  zadnjih očitanja (zadano 10, najviše 100).
- Vraća: objekt s očitanjima i njihovom starošću (`age_hours`, `stale`).
- Primjer: „Radi li crpna stanica Zlatna Greda?”

### `list_areas`

Ustroj obrane: sektori, branjena područja s rukovoditeljem obrane i
zamjenikom te ugovorne pravne osobe.

- Tko: tko ima Registre.
- Ulaz: `sector`.
- Vraća: sektore i područja s ljudima i tvrtkama.
- Primjer: „Tko je rukovoditelj obrane u branjenom području 17?”

### `get_defense_status`

Traje li obrana: proglašeni stadij po dionicama, koliko ih je u kojem
stadiju i, za jednu dionicu, povijest proglašenja.

- Tko: svatko.
- Ulaz: `section` (daje i povijest), `sector`, `area`, `only_in_defense`;
  `from` i `to` za povijest (zadano zadnjih godinu dana).
- Vraća: stadij po dionicama i zbroj po stadijima (`by_phase`).
- Granice: stadij se čita iz proglašenja, ne zaključuje se iz vodostaja ni
  prognoze.
- Primjer: „Je li igdje u Sektoru B proglašena obrana?”

### `list_events`

Što se dogodilo: tko je što upisao, proglasio ili promijenio u razdoblju.

- Tko: tko ima Dokumente.
- Ulaz: `from`, `to`; `module` (obrana, dnevnik, dezurstva, izvjesca,
  prijave, sredstva, ocitanja, registar, djelatnici); `sector`, `area`,
  `person`; `limit` (zadano 50, najviše 200); `before` za sljedeću
  stranicu.
- Vraća: događaje redom. Redak s `deleted` je obrisan zapis, ne sadašnje
  stanje.
- Primjer: „Što je jučer upisano u dnevnik COP-a?”

### `check_completeness`

Što nedostaje u podacima sektora, branjenog područja ili dionice: letve bez
kote nule, pragova ili stacionaže, neucrtani objekti i vode, dionice bez
nasipa ili letve.

- Tko: tko ima Registre.
- Ulaz: `sector`, `area`, `section`.
- Vraća: popis posla za unos.
- Primjer: „Što još treba upisati za branjeno područje 16?”

## Vodotoci

### `list_watercourses`

Vode iz registra: kategorija, red, kamo se ulijeva i koliko ih je.

- Tko: tko ima Registre.
- Ulaz: `query` (dio naziva), `category`, `only_used` (samo vode s
  dionicom ili letvom), `sector`.
- Vraća: vode sa šifrom, kategorijom i ušćem.
- Primjer: „U što se ulijeva Vučica?”

## Propisi

### `search_regulations`

Traži u propisima po riječima ili po broju članka i točke. Bez upita daje
popis propisa u programu.

- Tko: svatko.
- Ulaz: `query`, riječi ili broj (npr. „članak 119”); `regulation`, samo u
  tom propisu; `limit` (zadano 20, najviše 50).
- Vraća: pogotke s propisom, dijelom i isječkom.
- Primjer: „Što propis kaže o izvanrednoj obrani?”

### `get_regulation_part`

Tekst jednog dijela propisa (članak, točka, glava, prilog), kako sada
vrijedi ili kako je vrijedio na dan.

- Tko: svatko.
- Ulaz: `regulation` (obavezno), adresa, naziv ili NN propisa; `part`
  (obavezno), npr. „članak 119”; `state` ili `date` za stariji tekst;
  `max_chars` (zadano 12.000, najviše 40.000).
- Vraća: tekst dijela.
- Primjer: „Pročitaj mi članak 119.”

### `get_regulation_history`

Kad je i čime propis mijenjan, i koje je stanje vrijedilo na dan.

- Tko: svatko.
- Ulaz: `regulation` (obavezno); `date`.
- Vraća: izmjene redom, s ključem svake izmjene za `get_regulation_part`.
- Primjer: „Kad je Plan zadnji put mijenjan?”

## Stanje računala i uređaja

### `get_node_status`

Radi li ovo računalo kako treba: inačica programa, zadnja uspješna
razmjena s drugim računalima, koliko zapisa još nije stiglo do njih i kad je
zadnje izdanje prognoze.

- Tko: svatko. Globalni administrator dobiva i stanje svakog računala u
  mreži te greške i upozorenja iz dnevnika za zadnja 24 sata.
- Ulaz: nema.
- Primjer: „Je li razmjena s uredom prošla?”

### `get_device_status`

Radi li mjerni uređaj na letvi kako treba: ispravak po ručnom očitanju i od
kada vrijedi, razlika ručno − uređaj, kvar, rupe u preuzimanju i odbačene
vrijednosti s razlogom.

- Tko: tko ima Očitanja.
- Ulaz: `station` (obavezno); `days` (zadano 30, najviše 90).
- Vraća: stanje uređaja kroz razdoblje.
- Primjer: „Zašto su vrijednosti s mjernog uređaja na Vukovaru odbačene?”

### `list_bug_reports`

Prijave grešaka, prijedlozi i pitanja poslani ikonom kukca: tko, s koje
stranice, tekst, stanje i odgovori administratora.

- Tko: svatko. Globalni administrator vidi sve prijave, a ostali samo svoje.
- Ulaz: `state` (`nova`, `u_radu`, `rijeseno`), `kind` (`greska`,
  `prijedlog`, `pitanje`), `mine`, `since`; `limit` (zadano 20, najviše 50).
- Vraća: prijave, najnovije prvo.
- Primjer: „Je li netko odgovorio na moju prijavu?”

## Upis

Ovi alati su samo na ključu s uključenim upisom i samo preko `/mcp`. Svaki
radi u dva koraka opisana na početku: prijedlog, pa potvrda s `proposal` i
`confirm=true`.

### `update_station`

Mijenja položaj i veze letve: koordinate, stacionažu, vodu iz registra i
oznaku da letva traži pregled.

- Tko: korisnik koji smije uređivati barem jednu dionicu te letve.
- Ulaz: `station`; po potrebi `latitude` i `longitude` (WGS84),
  `stationing` (npr. „rkm 271+900”), `watercourse_code`, `needs_review` i
  `review_note`. Šalju se samo polja koja se mijenjaju.
- Vraća: prijedlog „staro → novo”, a nakon potvrde ono što je upisano.
- Granice: kotu nule i pragove ne mijenja i ništa ne briše.
- Primjer: „Letva Ilok stoji na krivom mjestu na karti, pomakni je ovamo.”

### `set_watercourse_line`

Upisuje tok vode iz registra kao crtu, isto kao učitavanje toka na
stranici vode, po želji sa sidrima stacionaže.

- Tko: samo globalni administrator.
- Ulaz: `watercourse_code`; `geojson`, crta u WGS84 (dužina pa širina),
  a jezero i akumulacija kao poligon; `anchors`, sidra s `rkm`, `lon` i
  `lat`; `replace=true` kad voda već ima tok ili sidra.
- Vraća: sažetak prije i poslije.
- Granice: sidro smije biti najviše 0,5 km od crte toka; inače alat
  odbije prijedlog i kaže zašto.
- Primjer: „Ucrtaj tok Vuke iz ove datoteke.”

### `correct_journal_entries`

Ispravlja krivo pročitane zapise u prijepisu dnevnika COP-a iz uveza,
kao gumb Ispravi: sat, vrstu, branjeno područje, tko je javio i tekst.

- Tko: korisnik koji smije ispravljati taj prijepis u programu.
- Ulaz: `journal`, prijepis; `corrections`, ispravci sa zapisom, poljem
  (`time`, `kind`, `area`, `reported_by`, `text`), starim i novim.
- Vraća: prijedlog „staro → novo”, a nakon potvrde ispravljene zapise.
- Granice: najviše 50 ispravaka u pozivu. Samo prijepis, nikad živi
  dnevnik; dan zapisa se ne mijenja. Staro mora točno odgovarati onome što
  sada piše.
- Primjer: „U prijepisu za 1965. sat u trećem zapisu nije 17:30 nego
  11:30.”

### `record_manual_readings`

Skupni upis ručnih očitanja jedne letve iz poruka motritelja ili za
nadoknadu zaostatka.

- Tko: korisnik koji smije upisati ručno očitanje na toj letvi, tj. ima
  dužnost u sektoru koji letvu prati.
- Ulaz: `station`; `readings`, očitanja s vremenom (`at`) i vodostajem u
  centimetrima (`cm`); `observer`, tko je očitao (prazno: korisnik
  ključa).
- Vraća: prijedlog s onim što bi se upisalo, onim što se preskače jer već
  postoji, razlikom prema mjernom uređaju i novim ispravkom, a nakon
  potvrde upisana očitanja.
- Granice: najviše 50 očitanja u pozivu. Nije za svakodnevni upis: jedno
  današnje očitanje upisuje se u programu.
- Primjer: „Upiši jutarnja očitanja iz ovih poruka motritelja.”

### `correct_station_readings`

Ispravlja preuzeta očitanja letvi: uklanja očitanje, zamjenjuje ili briše
vodostaj ili protok u razdoblju, ili vraća ono što je ispravak promijenio.

- Tko: samo globalni administrator.
- Ulaz: `stations` (najviše 20), `from`, `to`; `quantity`, `level`
  (vodostaj) ili `flow` (protok); `action`, `remove`, `replace`, `clear`
  ili `restore`; `condition` (`out_of_range` s `min` i `max`, `all`, ili
  `differs_from` s `threshold`); drugi izvor kao `danubehis_csv` ili
  `series`; `correction` uz `restore`; `show_values`.
- Vraća: prijedlog s brojem očitanja po letvi i primjerima „staro → novo”,
  a nakon potvrde oznaku ispravka.
- Granice: razdoblje najviše 366 dana, `series` najviše 10.000 vrijednosti,
  `danubehis_csv` najviše 4 MB. `remove` samo za očitanja starija od 3
  dana. Ručna očitanja ne dira. Stara vrijednost ostaje kao trag, pa se
  ispravak vraća radnjom `restore`.
- Primjer: „Protok na mađarskoj letvi od 1. do 10. 10. zamijeni protokom s
  DanubeHIS-a.”
