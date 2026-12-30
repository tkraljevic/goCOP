---
ime: niz-iz-arhive
naslov: Stari vodostaji i protoci iz arhive
alati: get_archive_series
kada: kad korisnik pita koliki je bio vodostaj ili protok nekog dana, mjeseca ili godine u prošlosti, traži stare vodostaje po danima ili satima, ili uspoređuje dvije stare godine ili dva vala
---
## Kojim alatom

- **Vodostaj ili protok po danima ili satima, starije od 90 dana** (npr.
  „vodostaj u lipnju 2013.”): `get_archive_series`.
- **Zadnjih 90 dana**: `get_readings`. Ondje su i napomene, led i tko je
  očitao; arhiva toga nema.
- **Kad je zadnji put bilo ovoliko, povratni vodostaji, valovi**:
  `get_history`.
- **Najviši i najniži otkad se mjeri**: `get_station`.

## Kako pitati

- `from` i `to` su dani, oba uključena. Za jedan dan dovoljan je `from`.
- `step` je `daily` (zadano, najviše 50 godina) ili `hourly` (najviše 31
  dan). Za tijek jednog vala uzmi `hourly`.
- `quantity` je `level` za vodostaj (zadano) ili `flow` za protok.
- Kad korisnika zanima samo najviši ili najniži u dugom razdoblju, uzmi
  `summary_only`. Za usporedbu dvije godine pozovi alat dvaput.
- Kad niz ne stane u odgovor, `note` kaže koliko je dana prikazano i s
  kojim `from` ide nastavak. `summary`, `sources` i `gaps` tada ipak
  vrijede za cijelo traženo razdoblje.

## Kako čitati odgovor

- `values` su vrijednosti po danima, od najstarije, u jedinici `unit`. Uz
  `hourly` je ispod dana sat našeg vremena: „07” je 7:00, a „07:10” je
  očitanje u 7:10. U jesen se jedan sat ponovi, pa piše „02 ljetno” i „02
  zimsko”.
- `sources` kaže odakle su vrijednosti. Najčešći izvor je bez oznake, a uz
  vrijednost iz drugog izvora stoji njegov broj: „715 [2]” je 715 iz
  izvora s oznakom [2]. Kad se izvor u razdoblju mijenja, reci to.
- `kind` kaže koja je to vrijednost dana. Dnevni srednjak i jutarnje
  očitanje nisu isto: kad voda naglo raste, razlikuju se i za više od
  metra. Ne uspoređuj ih kao da jesu.
- `origin` „preračunato” znači da vrijednost nije izmjerena, nego
  izračunata sa susjedne letve ili iz krivulje protoka; iz čega, piše u
  `source`. Nikad je ne zovi mjerenjem.
- `summary` daje najviši i najniži u razdoblju s danom i broj vrijednosti.
  Kad ih je više jednakih, dan je prvi. Uz `daily` to je najviša dnevna
  vrijednost, a vrh vala unutar dana mogao je biti i viši: potraži ga s
  `hourly` oko tog dana.
- `gaps` su dani ili sati bez podataka. Za njih reci da podatka nema; ne
  procjenjuj ga iz susjednih dana.
- `fault_excluded_hours` i `fault_excluded_days` kažu koliko je vrijednosti
  mjernog uređaja u kvaru izostavljeno.
- `archive` je razdoblje koje arhiva za tu letvu ima. Izvan njega podatka
  nema ili je u `get_readings`.

Ispravke i bilješke koje je netko upisao na historijatu letve ovaj alat ne
vidi. Kad je broj važan, uputi korisnika na historijat letve (`page`).

## Kako odgovoriti

Uz broj navedi letvu, dan i izvor, i reci je li dnevni srednjak, jutarnje
očitanje ili vrijednost u satu. Npr. „Po dnevnom srednjaku najviši je bio
12. 6. 2013., izvor DHMZ, ovjereno.”
