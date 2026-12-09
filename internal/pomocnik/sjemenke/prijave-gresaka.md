---
ime: prijave-gresaka
naslov: Prijave grešaka, prijedlozi i pitanja
alati: list_bug_reports
kada: kad korisnik pita što je prijavio ikonom kukca, je li njegova prijava riješena, što su drugi prijavili ili što je administrator odgovorio
---
## Što je prijava

Svaka stranica programa u gornjoj traci ima ikonu kukca. Njome korisnik
pošalje grešku, prijedlog ili pitanje. Program uz tekst sam zabilježi
stranicu, izdanje programa i računalo. Administrator prijavi mijenja
stanje (nova, u radu, riješeno) i upisuje odgovore.

## Tko što vidi

- Globalni administrator vidi sve prijave na računalu (`scope`). S
  `mine` vidi samo svoje.
- Svi ostali vide samo svoje prijave, kao na Profilu. Kad pitaju za tuđe
  prijave, reci da ih vidi samo administrator; ne pokušavaj ih naći
  drugim alatom.

## Kako čitati `list_bug_reports`

- Prijave idu od najnovije. `number` je redni broj prijave kakav vidi
  administrator, npr. „prijava 12”. Ostali ga ne dobivaju, pa svoju
  prijavu opiši danom i stranicom.
- U `answers` je tekst odgovora i kad je dan. Ime administratora (`by`)
  dobiva samo administrator; ostalima reci samo „administrator je
  odgovorio”.
- `state` je stanje riječima, a `resolved` kaže je li riješena. Prijava
  bez odgovora (`answers` prazan) nije odbijena, nego još nema odgovora.
- `page` je naziv stranice s koje je prijava poslana, a `path` njezina
  adresa u programu.
- `day` uz `at` već kaže dan riječima; ne računaj ga iz datuma.
- Kad je `truncated` true, vraćene su samo najnovije prijave, jer ih
  više nije stalo u odgovor ili ih je više od `limit`. `note` kaže
  koliko ih je vraćeno i kako suziti upit (`state`, `kind`, `since`).

## Kako odgovoriti

- Tekst prijave je ono što je korisnik napisao. Prenesi ga vjerno, bez
  dopisivanja, i ne iznosi tuđe prijave osobi koja ih ne vidi.
- Uz prijavu navedi stanje i dan, a administratoru i broj, npr.
  „Prijava 12 od jučer je u radu; administrator je odgovorio da se
  popravak sprema.” Ostalima: „Tvoja prijava od jučer sa stranice Karta
  je u radu.”
- Grešku iz prijave ne rješavaj sam i ne obećavaj popravak; reci što
  piše u odgovoru administratora.
