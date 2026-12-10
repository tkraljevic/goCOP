---
ime: geometrija
naslov: Crta ili točka zapisa na karti
alati: get_geometry
kada: kad korisnik traži gdje je nasip, objekt, letva, voda, dionica ili granica branjenog područja, koliko je crta duga ili je li nešto ucrtano
---
## Kad zvati

`get_geometry` vraća geometriju jednog zapisa kako je ucrtana na Karti:

- `structure`: objekt. Nasip je crta, često u više dijelova, s točkama
  km (`tip: km`). Ti km su stacionaža PO NASIPU, a ne rkm uz vodu.
  Ostali objekti su točka.
- `station`: letva, točka iz njezinih koordinata.
- `watercourse`: voda, crta toka s točkama rkm (`tip: rkm`), a jezero ili
  retencija kao površina.
- `section`: dionica nema svoju crtu. Alat za svaku poddionicu izreže dio
  crte vode između njezinih km od–do. To je približno mjesto uz vodu, a ne
  crta nasipa.
- `area` i `sector`: granica branjenog područja (broj, npr. 16) ili
  sektora (oznaka, npr. B). Granice nisu u bazi: stoje u datoteci na ovom
  računalu i ne idu razmjenom. Kad datoteke nema, alat to kaže.

Zapis traži istim imenom ili šifrom kao drugi alati: objekt iz
`list_structures`, voda iz `list_watercourses`, dionica iz `list_sections`.

## Što vraća

Pojednostavljeni GeoJSON u WGS84 (dužina pa širina, 5 decimala), broj
točaka (`points`), koliko je crta pojednostavljena (`tolerance_m`, od
oko 10 m nadalje) i duljinu crte u km (`length_km`, izmjerenu prije
pojednostavljenja). Zadano je najviše 300 točaka, a `max_points` dopušta
do 1000. Kad crte nema, `missing` kaže zašto. Kod dionice `notes` nabraja
poddionice bez mjesta.

Koordinate ne prepisuj korisniku. Reci što je ucrtano, koliko je dugo i
što nedostaje. Crtu uzmi samo kad je treba usporediti ili predati drugom
programu.

## Primjer (izmišljeno)

Pitanje: „Je li ucrtan nasip Ravnica i koliko je dug?”

Odgovor: „Nasip Ravnica je ucrtan, crta u dva dijela duga 2,48 km, s
km točkama 0+000 do 2+500 po nasipu.”
