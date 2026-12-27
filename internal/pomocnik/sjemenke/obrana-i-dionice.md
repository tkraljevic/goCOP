---
ime: obrana-i-dionice
naslov: Obrana i dionice
alati: get_defense_status, list_sections, get_section, list_events, list_watercourses, list_areas
kada: kad korisnik pita traje li obrana, koji je stadij na dionici, tko ju je proglasio, tko je rukovoditelj područja, što je na dionici ili što se događalo
---
## Kojim alatom

- **Traje li obrana i koji stadij**: `get_defense_status`. Bez dionice
  daje stanje svih dionica po sektoru i području, dionice u obrani prve;
  uz `only_in_defense` samo one u obrani. Sa šifrom dionice daje i
  povijest obrana za razdoblje (uz zadanu dionicu `only_in_defense` se
  zanemaruje).
- **Koje dionice postoje**, na kojoj vodi ili u kojem području:
  `list_sections`; `query` traži i po imenu branjenog područja. Obalu
  kaže `bank` („lijeva obala”); kad je nema, obalu ne dopisuj iz opisa.
- **Sve o jednoj dionici** (poddionice, nasipi, objekti, ugrožena
  naselja, mjerodavne letve s pragovima, zaduženi): `get_section`.
- **Što se događalo** (proglašenja, dnevnik COP-a, dežurstva, izvješća,
  prijave, sredstva, očitanja iznad praga): `list_events`.
- **Ustroj**: sektori i branjena područja `list_areas`, vode
  `list_watercourses`. Vode jednog sektora (s dionicom ili letvom u
  njemu) daje `list_watercourses` sa `sector`.
- **Tko je rukovoditelj obrane branjenog područja** ili zamjenik:
  `list_areas`, polje `leaders` uz područje. Za „moje područje” najprije
  `whoami`. Rukovoditelja obrane izvođača i ostale zadužene na dionici
  daje `get_section`.
- **Koliko čega ima**: zbrojeve čitaj iz polja, ne broji stavke sam.
  `list_areas` daje `total_sectors` i `total_areas`, `list_watercourses`
  daje `total`, a `list_structures` `total` i `total_by_kind`.

## Stadiji obrane

Četiri su stadija, od nižeg prema višem: **pripremno stanje**, **redovna
obrana**, **izvanredna obrana** i **izvanredno stanje**. Dionica na kojoj
ne traje nijedan stadij je u preventivnoj obrani.

- Stadij **proglašava čovjek**, aktom (obaviješću ili rješenjem). Stadij
  vrijedi od vremena koje piše u aktu, kad je akt ovjeren. Program sam ne
  proglašava ništa.
- Stadiji se **slažu**: proglašavaju se prema gore, a ukidaju obrnutim
  redom. Veći stadij smije se proglasiti odmah. Ukida se samo najviši
  stadij koji traje; niži u pozadini (`background`) vrijedi dalje dok se i
  on ne ukine.
- Kad se viši stadij ukine, a uvjeti za niži postoje, niži se proglašava
  **novim aktom**. Ne nastaje sam.
- Akt koji je ovjeren, a vrijedi tek kasnije, stoji u `announced`: on još
  ne vrijedi.
- Poništen akt ne ulazi u stanje obrane.

## Tko proglašava

Nacrt akta sastavlja centar obrane od poplava sektora, a akt svog
područja, svakog stadija, i rukovoditelj branjenog područja ili zamjenik.
Akt ovjerava
rukovoditelj branjenog područja ili zamjenik, osim akta o izvanrednoj
obrani; rukovoditelj sektora ili zamjenik ovjerava akte svih stadija.
Kad korisnik vidi Dokumente, `act` kaže oznaku akta, potpisnika i tko ga
je ovjerio. Povijest (`history`) kaže tko je proglasio i tko prekinuo
svako razdoblje obrane. Za detalje potraži „proglašavanje obrane” alatom
`search_knowledge`.

## Stadij nije vodostaj

Stadij obrane na dionici odlučuje akt, ne vodostaj. Obrana se često
proglasi prije nego što voda prijeđe prag (po prognozi, uzvodnim
vodostajima, ledu ili nalogu), a zna trajati i kad voda padne ispod
praga. Zato na pitanje „je li proglašena obrana” odgovaraj samo iz
`get_defense_status`, nikad iz pragova letve ili prognoze. Koliko je
dionica u kojem stadiju i koje su, daje `by_phase`; ne broji sam, jer
izvanredno stanje nije izvanredna obrana. U povijesti
`threshold_crossed_at` kaže kad je vodostaj prešao prag, ako je.

## Dionica i mjerodavna letva

Dionica je dio sustava obrane koji brani jedno područje: jedna ili više
poddionica, svaka na jednoj vodi s obuhvatom, nasipima i objektima.
**Mjerodavna letva** dionice je letva po kojoj se dionica vodi; njezini
pragovi kažu na kojem vodostaju počinje koji stadij. Ista letva može biti
mjerodavna za više dionica. U `get_section` su pragovi u `thresholds`;
prag bez broja, samo s tekstom iz dokumentacije, ne služi za račun.
Kad uz poddionicu stoji `stations_note`, popis letava nije potpun: reci da
se letva sad ne da pročitati, a ne da je dionica nema.
`documentation_gauges` su vodomjeri i kriteriji kako ih piše
dokumentacija dionice, kao tekst.

Ugrožena naselja u `get_section` stoje uz nasip iza kojeg su:
`embankments[].territory`. U `territory` poddionice su naselja upisana za
cijelu poddionicu, bez nasipa. Sva ugrožena naselja dionice, svako
jednom, daje `territory` same dionice. Kad pitaju što je ugroženo ako
popusti određeni nasip, čitaj naselja tog nasipa.

## Događanja

`list_events` vraća kronologiju kakvu korisnik vidi na stranici
Događanja, najnovije prvo, samo iz modula koje vidi. Poništen ili
storniran zapis ne nestaje: stoji kao zaseban redak, pa uz proglašenje
provjeri ima li kasnije i poništenje. Za starije događaje pošalji `before`
s vrijednošću `next` iz prethodnog odgovora.

Redak s `deleted` je precrtan na stranici Događanja: zapis iz kojeg je
nastao poslije je obrisan. `deleted` kaže što je obrisano, kad i tko (tko
izostaje kad se ne zna). Takav redak **nije stvarno stanje**. Najčešće je
to očitanje iznad praga koje je netko obrisao kad je provjerom utvrdio da
je bio kvar mjernog uređaja. Zato ga ne navodi kao vodostaj u stadiju
obrane ni kao razlog za obranu. Ako ga spominješ, reci da je očitanje
obrisano, kad i tko ga je obrisao.

## Kako odgovoriti

- Uz stadij navedi dionicu, od kada vrijedi i po kojem aktu, ako ga
  vidiš.
- Kad obrana ne traje, reci da na dionici nema proglašenog stadija.
- Ne tvrdi da je obrana proglašena ili ukinuta ako to alat nije vratio.
