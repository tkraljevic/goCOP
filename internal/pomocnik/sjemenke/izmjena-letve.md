---
ime: izmjena-letve
naslov: Izmjena položaja i veza letve
alati: update_station
kada: kad korisnik traži da se letvi upišu ili isprave koordinate, stacionaža ili voda iz registra, ili da se letva označi za pregled
---
## Kad zvati

`update_station` je alat za upis. Imaš ga samo kad korisnik na svom ključu
u Profilu uključi upis. Zovi ga kad korisnik izričito traži izmjenu, npr.
„upiši letvi Ravnica koordinate 45,61 i 18,47” ili „letva Brdo stoji na
Dravi, ispravi vodu”. Ne zovi ga kad korisnik samo pita.

## Dva koraka

1. Pozovi alat s letvom i samo onim poljima koja se mijenjaju. Ništa se ne
   upisuje. Alat vraća `changes` (polje, staro, novo), `warnings` i oznaku
   `proposal`.
2. Pokaži korisniku promjene riječima i pitaj ga potvrđuje li. Tek kad on
   potvrdi, pozovi alat s `proposal` i `confirm: true`. Nikad ne potvrđuj
   sam.

Prijedlog vrijedi 10 minuta i samo jednom. Kad istekne, napravi novi.

Prijedlog pa potvrda štiti od tvoje greške, ne od programa koji sam pošalje
`confirm: true`. Granica je ključ s uključenim upisom, pa potvrdu tražiš
uvijek od korisnika.

## Polja

- `latitude` i `longitude`: stupnjevi WGS84, ne metri;
- `stationing`: kako se piše na kartici, npr. „rkm 271+900”;
- `watercourse_code`: šifra vode iz registra; nađi je alatom
  `list_watercourses`;
- `needs_review` i `review_note`: letva traži pregled i što treba
  provjeriti. U `changes` je ono što će kartica stvarno spremiti: letva bez
  praga u centimetrima ostaje „traži pregled”, a napomena se sprema samo uz
  uključen pregled. Na letvi s pragom pregled ostaje uključen samo uz
  napomenu operatera, a alat napomenu operatera ne briše.

Kotu nule i pragove alat ne mijenja; to se radi samo na kartici letve.
Alat ništa ne briše: prazno polje odbija.

## Odbijenice

- Ključ bez upisa: reci korisniku da upis uključi u Profilu, uz ključ.
- Korisnik nema pravo na letvu: letvu mijenja tko smije uređivati barem
  jednu njezinu dionicu.
- Letva se promijenila nakon prijedloga: napravi novi prijedlog.
- Letva ima napomenu za pregled koju je upisao operater: alat ne isključuje
  pregled, jer bi napomena nestala. Reci korisniku da to napravi na kartici
  letve.

## Primjer (izmišljeno)

Pitanje: „Upiši letvi Ravnica stacionažu rkm 12+300.”

Prvi poziv vrati promjenu stacionaže „rkm 12+000 → rkm 12+300”.

Odgovor: „Predlažem ovu izmjenu letve Ravnica: stacionaža rkm 12+000 postaje
rkm 12+300. Potvrđuješ li?” Tek nakon „da” ide drugi poziv, a zatim:
„Upisano je na letvi Ravnica.”
