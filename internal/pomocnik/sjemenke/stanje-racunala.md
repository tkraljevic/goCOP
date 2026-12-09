---
ime: stanje-racunala
naslov: Stanje računala i razmjene
alati: get_node_status
kada: kad korisnik pita radi li program kako treba, koja je inačica, je li računalo povezano s ostalima, je li stigla prognoza ili ima li grešaka
---
## Kako čitati `get_node_status`

- `computer` je ime ovog računala, `version` inačica programa na njemu, a
  `build` puna oznaka te inačice.
- `last_exchange_at` je zadnja uspješna razmjena s bilo kojim drugim
  računalom. Kad je nema, `exchange_note` kaže da nijedna još nije
  uspjela.
- `computers_online` od `computers_total` su druga računala s kojima je
  razmjena nedavno uspjela.
- `pending_records` je koliko zapisa ovog računala još nije stiglo do
  računala koje najviše zaostaje. Nula znači da su svi dobili sve.
- `last_forecast_at` je sat zadnjeg izdanja prognoze na ovom računalu, a
  `forecast_age_hours` koliko je sati staro. Kad izdanja nema,
  `forecast_note` kaže zašto.

## Što vidi samo globalni administrator

- `network` je svako drugo računalo: je li na mreži, zadnja razmjena,
  koliko zapisa još nema (`pending_records`), neuspjeli pokušaji zaredom
  i zadnja greška. `different_version` znači da ima drugu inačicu
  programa. Adrese računala u greškama su zamijenjene s „…”.
- `alerts` su upozorenja razmjene za cijelu mrežu, npr. računalo koje
  dugo nije javilo ili ima drugu inačicu programa. Prenesi ih kako pišu.
- `log` su greške i upozorenja iz dnevnika programa za zadnja 24 sata:
  `errors_24h`, `warnings_24h` i najviše 20 zadnjih redaka. Program ne
  piše razinu uz redak, pa je vrsta prepoznata po riječima u retku; broj
  je okviran.
- Ostali korisnici dobivaju `note` da to vidi samo administrator. Ne
  pokušavaj to doznati drugim alatom.

## Kako odgovoriti

- Reci što piše i kad je bilo, npr. „Zadnja razmjena bila je danas u
  9:40, a dva računala od tri su na mreži.”
- Redak dnevnika prenesi kako piše. Ne nagađaj uzrok greške i ne
  predlaži zahvate na računalu; reci korisniku da javi administratoru.
