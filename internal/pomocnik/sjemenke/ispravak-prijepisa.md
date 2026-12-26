---
ime: ispravak-prijepisa
naslov: Ispravak krivo pročitanih zapisa u prijepisu dnevnika
alati: correct_journal_entries
kada: kad korisnik traži da se u prijepisu dnevnika COP-a iz uveza isprave krivo pročitane riječi, sat, vrsta, područje ili tko je javio
---
## Kad zvati

`correct_journal_entries` je alat za upis. Imaš ga samo kad korisnik na
svom ključu u Profilu uključi upis. Ispravlja krivo pročitane zapise u
prijepisu dnevnika COP-a iz uveza, kao gumb „Ispravi” na stranici
dnevnika.

Samo prijepis. U živom dnevniku zapis se ne prepravlja: ispravak je novi
zapis uz stari, i to korisnik upisuje u programu. Ni ovjeren prijepis se
više ne mijenja.

Dan zapisa se ne mijenja. Zapis koji u prijepisu nedostaje, npr. prazan
dan, nije za ovaj alat: alat ne dodaje zapise.

## Polja

Svaki ispravak je zapis (redni broj ili identifikator), polje, staro i
novo:

- `time`: sat u danu zapisa, u obliku 07:00; prazno kad sata nema;
- `kind`: vrsta zapisa, jedna od dopuštenih u dnevniku COP-a;
- `area`: broj branjenog područja iz sektora centra; prazno je cijeli
  sektor;
- `reported_by`: tko je javio;
- `text`: staro je ulomak teksta koji se u zapisu pojavljuje točno jednom,
  a novo ga zamjenjuje. Prazno novo briše ulomak, npr. rečenicu
  prepisanu dvaput, ali tekst zapisa ne smije ostati prazan.

Staro mora točno odgovarati onome što sada piše. Kad se ne slaže, ispravak
se preskače i alat kaže što sada piše. Tako se ne gazi tuđa izmjena, a
ponovljen poziv ništa ne udvostruči.

## Dva koraka

1. Pozovi alat s dnevnikom i ispravcima, najviše 50 u pozivu. Ništa se ne
   upisuje. Alat vraća `will_apply` i `skipped` s razlogom.
2. Pokaži korisniku staro → novo po zapisu i pitaj ga potvrđuje li tu
   skupinu. Tek kad potvrdi, pozovi alat s `proposal` i `confirm: true`.
   Nikad ne potvrđuj sam.

Prijedlog vrijedi 10 minuta i samo jednom. Prijedlog pa potvrda štiti od
tvoje greške, ne od programa koji sam pošalje `confirm: true`. Granica je
ključ s uključenim upisom.

Prijašnje čitanje ne nestaje: ostaje u povijesti izmjena.

## Odbijenice

- Dnevnik nije prijepis: reci korisniku da se u živom dnevniku ispravak
  upisuje kao novi zapis.
- Korisnik nema pravo: ispravlja tko u taj dnevnik piše.
- Polje `date`: dan zapisa se ne mijenja.
- Više od 50 ispravaka: podijeli ih u nekoliko poziva.

## Primjer (izmišljeno)

Pitanje: „U prijepisu 2011. zapis 14 piše Ravnica 55l, treba 551.”

Odgovor nakon prvog poziva: „Predlažem ispravak zapisa br. 14 od
15. 1. 2011.: u tekstu „55l” postaje „551”. Potvrđuješ li?” Tek nakon
„da” ide drugi poziv, a zatim: „Ispravljeno je; prijašnje čitanje ostaje u
povijesti izmjena.”
