---
ime: racunanje
naslov: Računanje i pretvorba jedinica
alati: calculate, get_station, get_latest_readings
kada: kad u odgovoru treba izračunati broj (razliku, zbroj, prosjek, postotak, koliko do praga) ili pretvoriti jedinicu, i kad korisnik traži kotu vodnog lica
---
## Uvijek alatom

Svaki broj koji nije prepisan iz rezultata alata nego izračunat, računaš
alatom `calculate`, i kad je račun lagan. Napamet se lako pogriješi za
jedan znak ili jednu nulu, a u obrani se po tom broju odlučuje.

- Razlika dvaju vodostaja, zbroj kiše, prosjek, postotak: `calculate` s
  izrazom, npr. `(312 - 276) / 2`.
- Promjenu za 24 h, trend, najviši i najniži vodostaj u razdoblju i
  koliko je do praga obrane već računaju `get_station` i `get_readings`
  (vidi uputu Letve i očitanja). Prepiši ih, ne računaj ih iznova.
- Koje su letve najbliže pragu nekog stadija, s razlikom i već
  poredane, daje `get_latest_readings` s `threshold`. Ne slaži ih sam.
- Pretvorba jedinice: `calculate` s `value`, `from` i `to`, npr. protok
  iz m3/s u l/s, površina iz ha u km2, obujam iz m3 u hm3, brzina iz m/s
  u km/h. Alat zna duljine od mm do km, površine (m2, ha, km2), obujme
  (l, m3, hm3), protoke (l/s, m3/s), vrijeme (s, min, h, dan) i brzine
  (m/s, km/h).
- Brojeve u izraz prepiši točno kako ih je dao alat, s istom jedinicom.
  Ne miješaj centimetre i metre u istom izrazu: najprije pretvori.

## Kako pisati izraz

- Decimalni zarez ili točka: `3,5` i `3.5` su isto. `1.234,5` je tisuću
  dvjesto trideset četiri i pol.
- Postotak: `300 * 15 %` je 45 (petnaest posto od 300), a `300 + 15 %`
  je 345 (300 uvećano za petnaest posto).
- Alat vraća `result` i `calculation`. U odgovor napiši rezultat, a račun
  kad pomaže korisniku da ga provjeri („312 − 276 = 36”).
- Kad alat javi da jedinice nisu iste vrste (npr. protok i duljina), reci
  korisniku što bi još trebalo, npr. vrijeme da se iz protoka dobije
  obujam. Ne izmišljaj faktor.

## Kota vodnog lica

Vodostaj na letvi je visina vode iznad nule letve, u centimetrima. Kota
vodnog lica je nadmorska visina vode, u metrima:

1. `get_station` za letvu: `zero_datums` daje kotu nule letve u metrima,
   za svaki visinski sustav posebno (`system`).
2. `calculate`: kota nule + vodostaj / 100, npr. `82,15 + 312 / 100`.
3. U odgovoru navedi visinski sustav iz kojeg je kota nule. Nikad ne
   miješaj dva sustava (stari TRST, novi HVRS71, baltički) u istom računu ni u
   usporedbi dviju letava.

Kad letva ima `level_is_elevation`, vodostaj je već kota, pa se ne zbraja
s kotom nule. Kad `zero_datums` nema sustava koji korisnik traži, reci da
kote nule u tom sustavu nema.
