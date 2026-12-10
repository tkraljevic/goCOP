---
ime: tok-vode-iz-geojsona
naslov: Tok vode iz GeoJSON-a
alati: set_watercourse_line
kada: kad korisnik želi ucrtati ili zamijeniti tok vode iz registra datotekom GeoJSON, sa sidrima stacionaže ili bez njih
---
## Kad zvati

`set_watercourse_line` upisuje tok vode iz registra, isto kao učitavanje
toka na stranici vode. Smije ga samo globalni administrator. Vode koje
nema u registru alat ne dodaje; nju korisnik prvo upiše na stranici Vode.

## Kako

1. Prvi poziv šalje `watercourse_code` i `geojson`, po želji i `anchors`
   (sidra stacionaže: rkm u točki uz tok, dužina pa širina). Ništa se ne
   upisuje: alat vraća sažetak prije i poslije, broj crta i točaka,
   duljinu u km, obuhvat i broj sidara.
2. Pokaži sažetak korisniku. Crtu samu ne prepisuj u odgovor.
3. Tek kad korisnik potvrdi, pozovi s `proposal` i `confirm=true`.

Kad voda već ima tok ili sidra, novi tok ih zamjenjuje u cijelosti. Tada
alat bez `replace=true` odbija i kaže koliko točaka i sidara bi nestalo.
Pitaj korisnika želi li zamjenu, pa tek onda pošalji `replace=true`.

## Provjera

GeoJSON mora biti u WGS84 (EPSG:4326), redom dužina pa širina. Izvoz u
HTRS96/TM daje metre, a neki alati zamijene redoslijed; oba alat odbija s
objašnjenjem. Sidro dalje od pola kilometra od crte također se odbija;
to vrijedi i za točke rkm koje su već u GeoJSON-u (`tip: rkm`).
Kad rkm uz crtu ne raste ili ne pada jednako, alat upozorava; reci to
korisniku prije potvrde.

`length_km` je duljina poslane crte. Pojednostavljena crta je nešto
kraća od prave rijeke, pa rkm uzimaj iz sidara (`rkm_range`), a ne iz
duljine.

Upit prema programu ima najviše 1 MB. Dugu rijeku iz OSM-a prvo
pojednostavi (QGIS ili ogr2ogr s -simplify), pa tek onda pošalji.

## Primjer (izmišljeno)

Pitanje: „Ucrtaj rijeku Ravnu iz ove datoteke, sa sidrima rkm 10 i 20.”

Odgovor: „Prijedlog: Ravna dobiva tok od jedne crte s 3 točke, 16,4 km,
i 2 sidra (rkm 10–20). Do sada nije imala tok. Ništa još nije upisano;
potvrdi pa upisujem.”
