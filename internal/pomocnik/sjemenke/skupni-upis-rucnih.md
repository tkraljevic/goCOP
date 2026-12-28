---
ime: skupni-upis-rucnih
naslov: Skupni upis ručnih očitanja iz poruka
alati: record_manual_readings
kada: kad korisnik donese niz ručnih očitanja jedne letve iz poruka mjeritelja ili treba nadoknaditi zaostatak, i traži da se upišu
---
## Kad zvati

`record_manual_readings` je alat za upis, i to samo za skupni upis: niz
ručnih očitanja jedne letve prepisan iz poruka mjeritelja ili nadoknada
zaostatka. Imaš ga samo kad korisnik na svom ključu u Profilu uključi upis.

Nije za svakodnevno upisivanje. Kad korisnik želi upisati jedno današnje
očitanje, reci mu da ga upiše u programu (Očitanja), a alat ne zovi.

## Dva koraka

1. Pozovi alat s letvom i popisom očitanja (`at` u našem vremenu, `cm`
   vodostaj u centimetrima), najviše 50 u pozivu. Ništa se ne upisuje.
   Kad je u poruci kota vode u metrima, umjesto `cm` pošalji `elevation_m`.
   Ne preračunavaj sam.
2. Alat vraća `will_add`, `skipped` i `correction`. Pokaži korisniku što
   bi se upisalo i pitaj ga potvrđuje li. Tek kad potvrdi, pozovi alat s
   `proposal` i `confirm: true`. Nikad ne potvrđuj sam.

Prijedlog vrijedi 10 minuta i samo jednom.

## Što pokazati korisniku

- `manual_minus_device_cm`: razlika prema mjernom uređaju u istom satu.
  Velika razlika kod samo jednog očitanja često je tipfeler u poruci; pitaj
  korisnika prije potvrde.
- `skipped` s razlogom „već upisano”: ta su očitanja već u programu, pa se
  ne upisuju ponovno.
- `correction`: najnovije ručno očitanje postavlja novi ispravak mjernog
  uređaja. Reci ga riječima, npr. „ispravak bi s −7 postao −21 centimetar”.
  Kad je `needs_field_check` true, mjerni uređaj treba ispraviti na terenu.
  Kad je `too_big_to_correct` true, razlika je prevelika da bi se
  ispravljala, pa letvu treba pregledati.

Polje `observer` je tko je očitao, kako stoji u poruci. Prazno znači
korisnika ključa, kao u obrascu.

## Odbijenice

- Ključ bez upisa: reci korisniku da upis uključi u Profilu, uz ključ.
- Korisnik nema pravo upisa na letvi: pravo daje dužnost u sektoru koji
  letvu prati.
- Više od 50 očitanja: podijeli ih u nekoliko poziva.
- Kota na letvi koja prima samo centimetre, ili centimetri na letvi bez kote
  nule: prenesi korisniku poruku alata i pitaj ga što je u poruci pisalo.
- Vrijeme ili vodostaj izvan raspona: alat kaže koje očitanje, a ništa se
  ne upisuje.

## Primjer (izmišljeno)

Pitanje: „Upiši ručna očitanja Doline iz poruka: 8. 12. u 7 h 305, 9. 12.
u 7 h 312.”

Odgovor nakon prvog poziva: „Upisao bih jedno očitanje: 9. 12. u 07:00
vodostaj 312, a mjerni uređaj tada pokazuje 333. Očitanje od 8. 12. već je
upisano, pa ga preskačem. Ispravak mjernog uređaja bi s −7 postao −21
centimetar. Potvrđuješ li?”

Pitanje: „Čuvar jezera Jezerce javlja jučer u 7 h 216,38, danas u 7 h
216,41. Upiši.”

Pozovi alat s `elevation_m` 216.38 i 216.41. Odgovor nakon prvog poziva:
„Upisao bih dva očitanja jezera Jezerce: jučer u 07:00 kota 216,38 m n. J. m.
(638 centimetara na letvi) i danas u 07:00 kota 216,41 m n. J. m. (641 centimetar na letvi).
Potvrđuješ li?”
