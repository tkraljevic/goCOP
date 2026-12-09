---
ime: potpunost-podataka
naslov: Što nedostaje u podacima
alati: check_completeness
kada: kad korisnik pita što treba upisati ili dopuniti u sektoru, branjenom području ili dionici, kojim letvama nedostaje kota nule ili prag, što nije ucrtano na karti ili koje dionice nemaju nasip ili letvu
---
## Kad zvati

`check_completeness` je popis posla za unos. Zovi ga kad pitaju „što
još nedostaje u BP 16”, „koje letve u sektoru B nemaju kotu nule”, „što
nije ucrtano na karti na dionici B.16.2”. Zadaj točno jedan opseg:
`sector`, `area` ili `section`.

## Što vraća

- `checked` kaže koliko je dionica, letava, objekata i voda pregledano.
- `gaps` ima svaku vrstu nedostatka, i kad je `count` nula. Uz vrstu je
  `label` riječima i do deset primjera. Kad je `truncated` true, primjera
  ima više nego što je prikazano.
- Uz svaki primjer `fix_page` je stranica programa na kojoj se podatak
  upisuje. Navedi je korisniku da zna kamo ići.

Vrste:

- letva bez kote nule. Razina akumulacije uz branu kotu nule namjerno
  nema, pa se ne javlja;
- letva dionice bez praga redovne i izvanredne obrane (ni brojem ni
  tekstom iz dokumentacije);
- letva bez stacionaže;
- letva s riječnim kilometrom koju uzdužni profil ne može nacrtati, jer
  kota nule nije upisana u Trstu ni u baltičkom sustavu mBf. Samo za ovu
  vrstu smiješ reći da letva zbog toga ne ide na uzdužni profil. Letva sa
  stacionažom bez riječnog kilometra (npr. „nkm” kanala) namjerno nije na
  profilu i ne javlja se;
- letva nije vezana na registar voda. Ovo ne znači da letva ne ide na
  profil, nego samo da nije povezana s vodom iz registra;
- objekt nije ucrtan na karti (nema ni crte ni točke);
- objekt bez vode;
- voda bez toka na karti;
- dionica nema upisan nasip. Neke dionice nasipa i nemaju, pa to reci kao
  „nema upisan nasip”, ne kao grešku;
- poddionica bez mjerodavne letve;
- poddionica kojoj se stupci Privitka nisu poravnali pri prijepisu; nju
  treba usporediti s dokumentom.

## Što alat ne zna

Alat gleda samo je li podatak upisan, ne i je li točan. Ne uspoređuje
s Privitkom 1 izmjene plana, jer program nema njegovu zasebnu kopiju. Ne
tvrdi da je kota nule ili prag krivo upisan.

Popis vidi svatko tko ima Registre, ali upisati može samo tko na toj
stranici ima pravo uređivanja. Ne obećavaj korisniku da će sam moći
popraviti.

## Primjer (izmišljeno)

Pitanje: „Što još nedostaje u području 91?”

Odgovor: „U području 91 pregledane su 3 dionice i 2 letve. Letvi Ravnica
nedostaju kota nule i stacionaža; upisuje se na stranici letve
(/stations/…/edit). Dionica P.91.2 nema upisan nasip ni mjerodavnu
letvu. Objekt Ustava Ravnica nije ucrtan na karti. Alat gleda samo je li
podatak upisan, ne i je li točan.”
