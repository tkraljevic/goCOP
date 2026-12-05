---
ime: led
naslov: Kako pročitati prognozu leda
alati: get_ice, get_readings, read_help
kada: kad korisnik pita hoće li biti leda, kakva je prognoza leda, kad počinje motrenje leda, što znači zbroj hladnih dana ili je li na letvi upisan led
---
## Što je cilj

Dežurnom ili rukovoditelju reći: koliko se rijeka do danas hladila, što
donosi prognoza temperature za 8 dana, kad se dostiže prag motrenja i je
li ledostaj na vidiku. To je **procjena iz temperature zraka**, ne
opažanje. Obrana od leda ne proglašava se po zbroju, nego po onome što se
vidi na rijeci (ploveći led na četvrtini površine, ledostaj, ledeni čep).

## Kojim alatom

- **Prognoza leda za sve postaje ili jednu**: `get_ice`, po izboru s
  `station` (šifra ili ime, npr. Batina, ili rijeka: Drava, Dunav za sve
  njezine postaje). Jedan poziv daje sve postaje; ne zovi ga postaju po
  postaju. Kad alat javi da postaje nema, nabroji postaje iz poruke, a ne
  piši da na rijeci nema postaje leda.
- **Što je upisano uz očitanje letve** kroz dulje vrijeme: `get_readings`
  za letvu. `get_ice` već daje zadnju upisanu pojavu
  (`last_observation`).
- **Što znači pojava** (frazil, sante, obalni led, ledohod, ledostaj,
  ledeni čep) ili kako se upisuje led: `read_help`, odjeljci o ledu u
  Pomoći. Ne objašnjavaj iz glave ono što Pomoć već kaže.

## Kad procjene nema

`message` kaže zašto: prognoza je isključena u postavkama, dan je izvan
sezone (`season`) ili temperature još nisu stigle. Tada to reci tom
rečenicom i ne izmišljaj brojke. Postaja s `has_temperatures_today`
netočno nema brojki za danas: nema ni `fdd_today` ni `max_fdd_8_days`.
Tada reci da zbroj hladnih dana za danas nije poznat. Ne piši 0: nula bi
značila da hladnih dana nije bilo.

## Kako čitati brojke

- `fdd_today` je zbroj hladnih dana danas: zbroj srednjih dnevnih
  temperatura zraka ispod nule, bez predznaka. Tri dana po −5 °C daju 15.
  Počinje prvog dana niza od tri dana ispod nule, a vraća se na nulu
  nakon dva dana s +2 °C ili jednog s +4 °C; dan od 0 do +2 °C ga samo
  zaustavi. Piši ga kao cijeli broj.
- `estimated_state` i `state_sentence` su stanje leda koje se po tom
  zbroju očekuje i rečenica sa stranice. To je **procjena**, a ne led
  opažen na rijeci: opaženi led je samo `last_observation`. Reci „po
  zbroju hladnoće očekuje se…”, a ne „na rijeci je…”. Granice stanja su po postaji (`states`), na Dravi više nego
  na Dunavu.
- `ice_probability_pct` i `ice_cover_probability_pct` su udio dana s
  ledom i s ledostajem u istom stanju u zimama 1947.–1979. To **nije**
  koliki je dio rijeke pod ledom; reci „u ovakvom stanju led se javljao u
  otprilike svakom dvadesetom danu”, a ne „5 % rijeke”. Mohács i Baja
  (`upstream_only_fdd`) imaju samo zbroj: led odande stiže nizvodno.
- `max_fdd_8_days` i `max_fdd_day` su najveći zbroj do kraja prognoze
  temperature i dan kad ga doseže; `estimated_max_state` je procijenjeno stanje tada. Koliko
  dana prognoze ide u taj zbroj kaže `forecast_days`.
- `fdd_watch` je upaljen kad je zbroj na pragu motrenja (`thresholds.watch_fdd`)
  ili ga prognoza doseže unutar `watch_announced_days_ahead` dana;
  `fdd_watch_from` je taj dan. To je motrenje po zbroju, a ne upisano
  stanje ni proglašena obrana od leda. Kad prognoza prag dostiže kasnije, motrenje
  još nije najavljeno; reci kad bi moglo početi.
- `ice_cover_alarm` je upaljen kad prognoza prelazi
  `thresholds.ice_cover_likely_fdd`: ledostaj je vjerojatan. Tada to stavi
  na početak odgovora.
- `days` su dani unatrag i do kraja prognoze: srednja dnevna temperatura,
  zbroj i stanje; `forecast` znači da dan još nije prošao. Daljnji dani
  prognoze temperature su nesigurniji; osmi dan uzmi s rezervom.
- `last_observation` je zadnja ledena pojava upisana uz očitanje letve u
  sezoni, s vremenom i imenom onoga tko je očitao. Ona vrijedi više od
  zbroja: ako je upisan ledohod, a zbroj je malen, vjeruj upisu.

## Oblik odgovora

1. Jedna rečenica: kako je danas (zbroj, stanje) i kamo ide.
2. Tablica postaja redom niz vodu: zbroj danas | stanje | led / ledostaj
   | najviše u 8 dana (dan).
3. Što se izdvaja, najviše tri točke: dan kad se dostiže motrenje,
   uzbuna o ledostaju, upisana pojava na letvi, topli dani koji zbroj
   zaustavljaju.
4. Zaključak u jednoj do dvije rečenice.

Bez imena alata i polja u odgovoru dežurnom. Datume piši hrvatski, npr.
„9. 12.”, temperature s pravim minusom i decimalnim zarezom (−3,5 °C).
