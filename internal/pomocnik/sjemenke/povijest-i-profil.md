---
ime: povijest-i-profil
naslov: Povijest letve i uzdužni profil
alati: get_history, get_longitudinal_profile
kada: kad korisnik pita kad je zadnji put bilo ovoliko vode, koliko je rijetka neka visina, kakvi su bili valovi obrane, ili kako stoji voda uzduž cijele rijeke
---
## Kojim alatom

- **Koliko je rijetka neka visina, kad je zadnji put bilo ovoliko,
  valovi obrane iz prošlosti, upisani ekstremi iz registra**:
  `get_history`. To je ono što pokazuju kartica i historijat letve.
- **Najviši i najniži vodostaj i protok izmjereni u nizu** jedne letve:
  `get_station`. `get_history` za to ne treba.
- **Kako stoji voda uzduž cijele rijeke, gdje je val, koliko je koja
  letva iznad ili ispod uobičajene vode**: `get_longitudinal_profile`.
  To je uzdužni profil sa stranice Prognoze.
- **Vodostaj ili protok po danima ili satima za neko staro razdoblje**:
  `get_archive_series`.
- Za sadašnji vodostaj jedne letve i njegov tijek uzmi `get_readings`, a
  za prognozu `get_forecast`. `get_history` i `get_longitudinal_profile`
  daju prošlost i sliku rijeke.

## Kako čitati get_history

- `recorded_extremes` i `record` su upisani u registar letve, s izvorom i
  načinom kako su dobiveni. To je službeni zapis.
- `extremes_from_series` su najviši i najniži vodostaj koje program ima u
  nizu: arhiva i očitanja. `kind` kaže razdoblje („najviši u nizu od
  1. 1. 1990.”); to nije „najviši ikad”, nego najviši od tog dana. Kad je `measured_here` netočno, vrijednost nije
  izmjerena na toj letvi nego preračunata iz susjedne postaje (niz seže
  dalje unatrag nego što letva postoji). Takvu vrijednost nikad ne
  predstavljaj kao mjerenje.
- `extremes_note` kaže koliko je očitanja izostavljeno kao kvar mjernog
  uređaja, ili da se najviši i najniži vodostaj sad ne daju provjeriti ili
  pročitati. Tada `extremes_from_series` nema, jer se ne zna jesu li
  očitanja kvar, ili se očitanja ne daju pročitati: reci to, ne navodi
  krajnosti napamet.
- Kad se zabilježeni ekstrem i ekstrem iz niza razlikuju, navedi oba i
  reci odakle je koji. Ne biraj sam koji je točan.
- `higher_peak_in_source` je upozorenje: jedan izvorni niz drži vrh vala
  iznad spojenoga. Nije ispravak.
- `return_levels` su statistička procjena (npr. stogodišnja voda), nisu
  mjerenje ni prag obrane.

## Kad je zadnji put bilo ovoliko

`last_time` gleda dane u nizu arhive (najviši vodostaj dana za „iznad”,
najniži za „ispod”). Bez zadane razine uzima sadašnji vodostaj (`now`) i
daje oba smjera. Uz `now` stoji koliko je sati staro (`age_hours`) i kasni
li (`stale`, starije od 36 sati); kad kasni, ne zovi ga sadašnjim. Kad
stoji `unread_note`, očitanja letve sad se ne daju pročitati: reci da se
sadašnji vodostaj ne zna, a ne da ga letva nema.

- `at_level_at_series_end` znači da je voda na toj razini zadnjeg dana
  niza, neprekidno od `since`. Tada je `last_day_before` zadnji dan na
  toj razini prije toga, odnosno prethodni put.
- Inače je `last_day_before` jednostavno zadnji dan kad je voda bila na
  toj razini.
- `since` je dan od kojeg voda bez prekida stoji na toj razini, a ne
  prvi put u nizu. Kad je `since` danas, voda je danas došla na tu
  razinu; prethodni put je `last_day_before`. Da toga nikad prije nije
  bilo, kaže samo `never_before`.
- `never_before` znači da niz nema takvog dana od `series_from`, a ne da
  toga nikad nije bilo. Reci „od 1. 1. 1990. nije bilo”.
- Niz u arhivi završava na `series_to`. Ono što je bilo poslije toga
  pročitaj s `get_readings`.

Odgovori datumom i vodostajem toga dana, npr. „zadnji put tako visoko
bilo je 3. 5. 2019.”, i reci da je to iz arhive.

## Valovi obrane

`defense_waves` su valovi izračunati iz niza po pragovima letve: kad bi
po vodostaju počeo i završio koji stadij. To nije proglašena obrana, nego
što bi bilo po vodostaju. Proglašene obrane čitaj s
`get_defense_status` i `list_events`.

Kad uz trajanje stoji `hours_are_at_least`, val dodiruje početak ili kraj
niza ili rupu u podacima dulju od tri dana, pa je mogao trajati i dulje.
Reci „najmanje 52 sata”, a ne „52 sata”.

## Kako čitati get_longitudinal_profile

- Letve idu nizvodno, sa stacionažom u riječnim kilometrima (`rkm`).
- **Nula crteža** (`zero_cm`, `zero_line`) je medijan vode te letve
  zadnjih dana (ili od dana koji piše). `morning_vs_zero_cm` i
  `vs_zero_cm` su odstupanje od nje: pozitivno je iznad uobičajene vode,
  negativno ispod. Po tome se vidi val koji putuje rijekom.
- `median_10y_cm` i `mean_10y_cm` su medijan i srednji vodostaj zadnjih
  deset godina; `vs_median_10y_cm` je odstupanje od medijana.
- `morning_cm` je jutarnje stanje u 7 h (piše u `morning`). Termin
  (`term`) je sada (zadnje mjerenje), za 12 sati ili dan u 7 h; za
  termine u budućnosti vrijednost je prognoza, s rasponom `low_cm` i
  `high_cm`.
- `threshold_reached` je prag letve koji vodostaj doseže („prag redovne
  obrane”), ne proglašena obrana; proglašenu daje `get_defense_status`.
- U terminu sada `level_cm` je mjerenje. Letva bez mjerenja (nijedno u
  zadnja 24 h, mjerni uređaj u kvaru) nema `level_cm` ni
  `threshold_reached`, nego `computed_cm`, a `not_measured` kaže zašto.
  Taj broj nije mjerenje vode; ne računaj od njega ni val ni prag.
- Kad uz `computed_cm` stoji `computed_now_note`, prognoza letve polazi od
  očitanja mjernog uređaja, a ne od izračuna; rečenica kaže zašto. Reci to.
- Uz `reservoir_elevation` broj je kota vodnog lica akumulacije nad morem,
  ne vodostaj; ne uspoređuj ga s drugim letvama.
- `omitted` su letve koje stranica ne crta i zašto (npr. mjerni uređaj
  stoji). Reci to kad korisnik pita za takvu letvu.

## Kako odgovoriti

- Uz svaki broj navedi letvu, datum ili termin i izvor (arhiva, očitanja,
  izdanje prognoze).
- Za profil reci koje je izdanje i koji termin, npr. „po izdanju od
  10. 3. u 7:00, sada”.
- Ne zaključuj o koritu rijeke iz razlika u nizu; kaži samo što brojke
  pokazuju.
