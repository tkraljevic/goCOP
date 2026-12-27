---
ime: ispravak-ocitanja
naslov: Ispravak preuzetih očitanja
alati: correct_station_readings
kada: kad globalni administrator traži da se preuzeta očitanja letve uklone, zamijene vrijednošću drugog izvora, da se obriše krivi protok ili da se ispravak vrati
---
## Kad zvati

`correct_station_readings` je alat za upis. Imaš ga samo na ključu s
uključenim upisom, a radi samo za globalnog administratora. Zovi ga kad
korisnik izričito traži ispravak, npr. „ukloni vodostaje letve Ravnica iznad
500 od 2. do 5. ožujka” ili „zamijeni protok letve Brdo s DanubeHIS-a”. Ne
zovi ga kad korisnik samo pita je li očitanje dobro.

Alat dira samo preuzeta očitanja. Ručna očitanja, rekonstruirana i ona
upisana na objektu ostaju kakva jesu.

## Dva koraka

1. Pozovi alat s letvama, razdobljem, veličinom, radnjom i uvjetom. Ništa se
   ne upisuje. Alat vraća po letvi koliko se očitanja mijenja (`replace`,
   `remove`), koliko ostaje (`unchanged`), koliko nema vrijednost drugog
   izvora (`no_source_value`), primjere staro → novo i oznaku `proposal`.
2. Pokaži korisniku brojeve po letvi i primjere i pitaj ga potvrđuje li.
   Tek kad on potvrdi, pozovi alat s `proposal` i `confirm: true`. Nikad ne
   potvrđuj sam.

Prijedlog vrijedi 10 minuta i samo jednom. Kad se očitanja u međuvremenu
promijene, potvrda ništa ne upisuje; napravi novi prijedlog.

## Polja

- `stations`: do 20 letava; `from` i `to`: razdoblje, najviše 366 dana.
- `quantity`: `level` je vodostaj, `flow` protok.
- `action`: `remove` uklanja vodostaj ili protok, a očitanje bez ičeg
  drugog odlazi; smije samo za očitanja starija od 3 dana, jer bi ih
  preuzimanje inače vratilo. `replace` uzima vrijednost drugog izvora,
  `clear` briše samo protok, a `restore` vraća ono što je ispravak promijenio.
- `condition`: `out_of_range` uz `min` i `max`, `all`, ili `differs_from`
  uz `threshold` i drugi izvor.
- Drugi izvor: `series` (vrijednost po trenutku, trenutak isti kao kod
  očitanja) ili `danubehis_csv` (samo protok, cijeli Results.csv s
  DanubeHIS-a). S DanubeHIS-a se mijenja samo krivo pročitan protok: cijeli
  broj ispod 20, kad DanubeHIS za isti sat kaže barem 1.000 m³/s.
- Primjeri staro → novo za vodostaj dolaze uvijek, a za protok samo uz
  `show_values: true`.

Jedna potvrda mijenja najviše 20.000 očitanja.

## Vraćanje

Stara vrijednost ostaje kao zapis o ispravku. `restore` uz `correction`
(oznaka `proposal` iz potvrde) vraća samo taj ispravak; bez nje vraća sve
ispravke odabrane veličine u razdoblju. Uklonjeno očitanje vraća se cijelo.
Kad se isti trenutak ispravi drugi put, novi zapis o ispravku ne nastaje:
ostaje zapis prvog ispravka s izvorno preuzetom vrijednošću. Zato `restore`
uz oznaku drugog ispravka ne nađe ništa, a `restore` bez oznake vraća
izvornu vrijednost, ne onu između dva ispravka. Reci to korisniku prije
drugog ispravka istog razdoblja.

Stariji zapis bez spremljene vrijednosti ne može se vratiti; alat ga broji
u `not_restorable`.

`later_edits` je broj očitanja koja je netko mijenjao rukom ili poslije
ispravka, ili ih je obrisao. Vraćanje poništava i tu izmjenu. Prije potvrde to
reci korisniku i pokaži primjere s `later_edit`: `old` je broj koji je sada na
očitanju, a `new` onaj koji se vraća. Kad ta izmjena treba ostati, suzi
razdoblje.

## Odbijenice

- Korisnik nije globalni administrator: reci mu da ispravak radi samo
  globalni administrator.
- Ključ bez upisa: upis se uključuje u Profilu, uz ključ.
- `remove` za svježa očitanja: pomakni kraj razdoblja ranije.
- Prijedlog s previše očitanja: suzi razdoblje ili broj letava.

## Primjer (izmišljeno)

Pitanje: „Letva Ravnica 2. ožujka ima dva skoka na 812. Zamijeni ih
vrijednostima 212 i 216.”

Prvi poziv: letva `p-ravnica`, razdoblje 2. ožujka, `level`, `replace`,
`out_of_range` s `max` 500 i `series` s dva trenutka. Alat vrati dvije
zamjene s primjerima 812 → 212 i 815 → 216.

Odgovor: „Predlažem ispravak na letvi Ravnica: dva očitanja, u 01:00 812
postaje 212, a u 03:00 815 postaje 216. Ostala dva očitanja ostaju.
Potvrđuješ li?” Tek nakon „da” ide drugi poziv, a zatim: „Ispravljena su
dva očitanja. Ispravak se može vratiti.”
