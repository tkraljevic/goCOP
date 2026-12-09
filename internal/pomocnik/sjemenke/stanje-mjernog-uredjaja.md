---
ime: stanje-mjernog-uredjaja
naslov: Stanje mjernog uređaja na letvi
alati: get_device_status
kada: kad korisnik pita radi li mjerni uređaj na letvi kako treba, otkad i za koliko se ispravlja po ručnom očitanju, kolika je razlika ručnog i uređaja, je li uređaj ispadao, ima li rupa u preuzimanju ili zašto su vrijednosti odbačene
---
## Kad zvati

`get_device_status` zovi kad pitanje nije koliki je vodostaj, nego
vjeruje li se uređaju: „radi li uređaj na Dolini”, „zašto se Dolina
ispravlja”, „je li uređaj ispadao ovaj tjedan”, „koliko odstupa od
ručnog”. Za sam vodostaj i pragove zovi `get_station`.

Zadano gleda zadnjih 30 dana; `days` može biti od 1 do 90.

## Što vraća

- `correction`: za koliko se preuzeta očitanja sada ispravljaju po
  ručnom (`offset_cm`, s predznakom) i od kada (`since_at`). Kad je
  `since_before_period` true, isti ispravak vrijedi od prije početka
  razdoblja. `needs_field_check` znači da uređaj treba ispraviti na
  terenu. `too_big_to_correct` znači da je razlika tolika da je to kvar
  i ne ispravlja se. `awaiting_confirmation` znači da zadnje ručno
  odstupa, a ispravak čeka sljedeće ručno.
- `manual_vs_device`: ručna očitanja s vrijednošću uređaja uz njih,
  najnovija prva. `manual_minus_device_cm` je ručno − uređaj: minus
  znači da uređaj pokazuje više od letve.
- `fault`: kvar koji traje, istom rečenicom kao na stranici letve. Kad
  `checked` nije true, ne tvrdi da kvara nema.
- `gaps`: rupe u preuzimanju dulje od dva sata, najnovije prve. `ongoing`
  znači da uređaj i sada šuti. `ended_with` kaže je li nakon rupe došao
  novi ispravak ili kvar mjernog uređaja.
- `rejected`: koliko vrijednosti program nije upisao, po razlogu
  (`by_reason`), i najnovije od njih. Razlozi su „izvan raspona”, „lažni
  skok”, „kvar mjernog uređaja” i „stiglo unaprijed”.

Svaki popis ima najviše 20 stavki; `total` kaže koliko ih je ukupno, a
`truncated` da nisu sve u odgovoru.

## Primjer (izmišljena letva)

Pitanje: „Zašto se Dolina ispravlja drukčije nego prekjučer?”

Alat vraća `correction.offset_cm` −7 od jučer u 3 sata, a u `gaps` rupu
od deset sati koja je završila s `ended_with` „novi ispravak”. U
`manual_vs_device` prije rupe stoji razlika −12, a poslije −7.

Odgovor: „Uređaj na Dolini prestao je slati podatke prekjučer u 17 sati i
javio se tek jučer u 3 sata. Nakon toga pokazuje drukčije: ručno očitanje
sad je 7 centimetara niže od uređaja, a prije ispada bilo je 12. Zato se
od jučer u 3 sata preuzeta očitanja ispravljaju za −7.”

Ne izmišljaj uzrok ispada. Ako ga alat ne kaže, reci da se iz podataka ne
vidi.
