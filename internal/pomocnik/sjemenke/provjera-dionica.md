---
ime: provjera-dionica
naslov: Provjera dionica prema karti
alati: check_sections
kada: kad treba provjeriti slažu li se km dionica, nasipa, objekata i letava branjenog područja s crtama na Karti
---
## Kad zvati

`check_sections` uspoređuje ono što je upisano u dionicama s onim što je
ucrtano na Karti, za jedno branjeno područje (`area`) ili jednu dionicu
(`section`). Ništa ne ispravlja, samo javlja.

Provjerava:

- rupe i preklapanja susjednih poddionica uz istu vodu i obalu, po km;
- nasipe uz istu obalu koji pokrivaju iste km i nasip upisan izvan km
  svoje poddionice; u poddionici uz obje obale obalu nasipa čita iz naziva
  („l.o.”, „d.o.”), a sekundarni i obuhvatni nasip i obaloutvrda smiju se
  preklapati s glavnim;
- krajeve nasipa: kraj crte nasipa prenese se na crtu vode i usporedi s
  upisanim km uz vodu;
- duljinu nasipa: upisani km po nasipu ne smiju biti dulji od crte;
- objekte i letve daleko od crte vode ili nasipa, i njihov km na karti
  prema upisanom.

Km letve na karti dolazi iz točaka rkm na crti vode. Kad voda ima barem
tri letve i medijan njihove razlike karta − upis je velik, dolazi jedan
nalaz `rkm_calibration` za vodu, s medijanom i rasponom razlika:
vjerojatno su krive točke rkm, a ne letve. Medijan se računa od svih
letava te vode, ne samo onih u području, bez letava dalje od crte vode
nego `station_m`. Letva dolazi samo kad i njezina
razlika i razlika bez medijana prelaze `station_km_m`.
Letva na potoku (pkm), bujici (bkm) ili kanalu (kkm) provjerava se kad je
voda te vrste i na njoj su ucrtani km; letva na rkm provjerava se na svakoj
vodi. Inače `unchecked` kaže što fali, npr. „letva je na pkm, a km na vodi
su rkm” ili „na vodi nisu ucrtani km”.

Tolerancije su u metrima: `gap_m` (zadano 50), `off_line_m` (zadano 100),
`end_m` (zadano 200), `station_m` za letvu od crte vode (zadano 500) i
`station_km_m` za pomak km letava (zadano 500).
Crta vode ide sredinom rijeke, a letva stoji na obali; Dunav je širok do
oko 800 m.

## Što vraća

`findings` su neslaganja, najveća prva, najviše 40; `more` kaže koliko ih
je još, a `by_kind` koliko ih je koje vrste. `diff_m` je razlika u
metrima. `unchecked` kaže što se nije dalo provjeriti i zašto, npr. voda
bez točaka rkm, nasip koji nije ucrtan ili nasip bez poznate obale.

Rupa između dionica može biti namjerna, uz visoku obalu bez nasipa. Nalaz
je mjesto za pogledati, a ne sigurna greška.

## Primjer (izmišljeno)

Pitanje: „Slažu li se dionice područja 91 s kartom?”

Odgovor: „Dva nalaza. Između P.91.1/1 i P.91.2/1 na Ravnoj, lijeva obala,
nije upisano 800 m. Kraj nasipa Ravnica na karti pada 450 m dalje uz vodu
nego što je upisano. Nije provjerena jedna letva, jer nema koordinate.”
