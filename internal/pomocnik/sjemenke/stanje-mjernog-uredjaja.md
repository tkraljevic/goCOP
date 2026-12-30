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

- `device_state`: sažeto stanje uređaja rečenicama, najvažnija prva.
  Program ih je složio iz rupe koja traje, zaglavljene vrijednosti i
  odbačenih vrijednosti. Odgovor počni njima i prepiši ih; ne zaključuj
  sam iz ostalih polja. `device_sending` false i `silent_since` znače da
  uređaj ne šalje mjerenja od tog trenutka.
- `last_manual`: zadnje ručno očitanje, kad je novije od zadnjeg para
  ručno/uređaj. Tada reci da je letva očitana ručno. Procjena, voda preko
  letve, letva na suhom, nepouzdano očitanje i sumnjiva ili
  rekonstruirana vrijednost nisu ni ovdje ni u `manual_vs_device`, jer ne
  postavljaju ispravak.
- `correction`: za koliko se preuzeta očitanja sada ispravljaju po
  ručnom (`offset_cm`, s predznakom) i od kada (`since_at`). Kad je
  `since_before_period` true, isti ispravak vrijedi od prije početka
  razdoblja. `needs_field_check` znači da uređaj treba ispraviti na
  terenu. `status_text` je to isto rečenicom; prepiši je.
  `too_big_to_correct` znači da je razlika tolika da je to kvar
  i ne ispravlja se. `awaiting_confirmation` znači da zadnje ručno
  odstupa, a ispravak čeka sljedeće ručno.
- `manual_vs_device`: ručna očitanja s vrijednošću uređaja uz njih,
  najnovija prva. `manual_minus_device_cm` je ručno − uređaj: minus
  znači da uređaj pokazuje više od letve. Kad letva ima
  `device_calibration`, `device_cm` je ovdje i u `correction` vrijednost
  uređaja već preračunata na letvu, a ne broj koji je uređaj poslao.
- `fault`: zaglavljena vrijednost koja traje, istom rečenicom kao na
  stranici letve. `fault.active` false ne znači da uređaj radi: uređaj
  koji ne šalje ništa nema zaglavljenu vrijednost. Je li uređaj prestao
  slati, kaže `device_state`. Kad `checked` nije true, ne tvrdi da
  zaglavljene vrijednosti nema. Kad rečenica završava s „(označio
  operater)”, kvar je označio čovjek, a ne program: uređaj je u kvaru,
  ne „vjerojatno”. Dok oznaka traje, njegova očitanja ne uzimaju ni
  prognoza, ni stadij obrane, ni arhiva. Takva oznaka vrijedi i na letvi
  izuzetoj iz provjere, npr. na akumulaciji.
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

Pitanje: „Je li telemetrija Doline u kvaru?”

Alat vraća u `device_state` „Mjerni uređaj ne šalje mjerenja od 8. 3. u
10 h (50 h).” i „Letva je ručno očitana 10. 3. u 7:15.”, a `fault.active` je false.

Odgovor: „Da, mjerni uređaj na Dolini ne šalje mjerenja od 8. 3. u 10 h,
dakle 50 sati. Letva je danas u 7:15 očitana ručno.” Vodostaj iz
`last_manual` reci samo kad ga korisnik traži.
Ne reci da kvar nije evidentiran: `fault` gleda samo zaglavljenu
vrijednost.

Ne izmišljaj uzrok ispada. Ako ga alat ne kaže, reci da se iz podataka ne
vidi.
