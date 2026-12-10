---
ime: citanje-dionice-po-retcima
naslov: Dionica redak po redak za usporedbu s Privitkom 1
alati: read_section_rows
kada: kad treba dionicu usporediti sa slikom ili prijepisom Privitka 1, redak po redak, ili pripremiti izmjenu dionice
---
## Kad zvati

`read_section_rows` daje dionicu onako kako je upisana, redak po redak:
poddionice, nasipe, objekte, ugrožena naselja, mjerodavne letve i
vodomjere iz Privitka. Zovi ga kad korisnik dionicu uspoređuje sa slikom
ili prijepisom Privitka 1, ili kad se sprema izmjena dionice. Djelatnike
ne daje; za njih je `get_section`.

## Što vraća

- `version` je sažetak sadržaja dionice. Mijenja se sa svakom izmjenom.
  Izmjena dionice uvijek se veže na verziju koju si pročitao.
- Svaki redak ima oznaku po položaju: `p2` je druga poddionica, `p2.o3`
  njezin treći objekt, `p2.n1` prvi nasip, `p2.t4` četvrto naselje,
  `p2.l1` prva letva, `p2.v1` prvi vodomjer iz Privitka. Oznaka vrijedi
  samo uz tu verziju.
- Prazna polja ostaju prazna: prazna obala (`bank`) ili prazna vrsta
  stacionaže nisu greška alata, nego stanje upisa. Usporedi ih s Privitkom
  i reci korisniku što se razlikuje.
- `description` i `notes` su opis i napomene cijele dionice; i njih
  usporedi s Privitkom.
- `structure` i `watercourse` su veze na registar; `null` znači da redak
  nije vezan i stoji samo kao tekst.

Velika dionica ne stane u jedan odgovor. Tada `omitted_parts` kaže koje
poddionice nisu prikazane; pročitaj ih pozivom s `part`.

## Primjer (izmišljeno)

Pitanje: „Usporedi dionicu P.91.1 sa slikom Privitka.”

Odgovor: „U programu poddionica p1 ima lijevu obalu i rkm 10,0 – 12,5.
Objekt p1.o2 „most na cesti” nije vezan na registar. Na slici je i
Ustava Brdo, koje u dionici nema. Ostali retci se slažu.”
