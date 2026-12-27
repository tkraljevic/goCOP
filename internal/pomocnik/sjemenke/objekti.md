---
ime: objekti
naslov: Objekti: ustave i crpne stanice
alati: list_structures, get_structure
kada: kad korisnik pita za ustavu, crpnu stanicu, zapornicu, rad agregata ili vodostaj na objektu
---
## Kojim alatom

- **Koji objekti postoje** na području, u sektoru ili na vodi, i kako se
  točno zovu: `list_structures`. Zadano vraća crpne stanice i ustave; za
  nasipe, sifone, propuste i ostalo zadaj vrstu. Vraća id i šifru koje
  koristiš u `get_structure`.
- **Sve o jednom objektu** (letve, pogon, ustava u sklopu, zadnja
  očitanja): `get_structure`. Objekt zadaješ id-om, šifrom ili nazivom.
  Kad više objekata ima isti naziv, alat to javi; tada uzmi id iz
  `list_structures`.
- **Koliko ih ima**: čitaj `total` i `total_by_kind` (broj po vrsti, npr.
  koliko je ustava, a koliko crpnih stanica). Ne broji stavke sam.

## Matično područje i područja koja prate

Svaki objekt ima **matično područje** (`home_area_id`): ono ga održava i
vodi. Objekt mogu **pratiti** i druga područja ili sektori
(`followed_by`), npr. kad mu je nizvodna letva u drugom području. Filtar
po području u `list_structures` daje i objekte koje to područje samo
prati. Kad korisnik pita čiji je objekt, odgovori matičnim područjem, a
praćenje navedi posebno.

## Ustava

- Ustava ima **zapornicu** i drži dvije vode, s letvom s obje strane:
  **uzvodno** i **nizvodno** (`gauges`, polje `side`). Ustava nema
  agregate ni sate rada; oni postoje samo na crpnoj stanici. Nizvodna letva može biti u
  drugom branjenom području od same ustave; to nije greška.
- **Zapornica** je zatvorena ili otvorena, a uz otvorenu može pisati
  koliko je otvorena u postocima. Položaj zapornice čitaš iz zadnjeg
  očitanja (`gate`), ne iz registra.
- Ustava **u sklopu crpne stanice** (`in_complex_of`) nema svoju
  zapornicu u očitanju: zapornica se upisuje u očitanju te crpne stanice.
  Tada pogledaj očitanje stanice.

## Crpna stanica

- Letve crpne stanice su **unutarnja strana (kanal)** i **vanjska
  strana** (vodotok, retencija).
- U `operation` su broj agregata (crpki), kapacitet kako je zapisan,
  vodostaji uključenja i zaustavljanja, smjer rada (odvodnja,
  navodnjavanje ili oboje), ima li sifon i najniži vanjski vodostaj na
  kojem se sifon još može vakumirati, i ima li ugrađenu ustavu.
- U očitanju `state` kaže je li stanica u mirovanju, pokretanju,
  zaustavljanju, sifoniranju ili u kvaru, a `pump_hours` sate rada
  svakog agregata redom (prazno mjesto znači da za taj agregat nije
  upisano). Agregat iza kraja popisa isto nema upisanih sati, a koliko ih
  stanica ima, piše u `operation`.

## Vodostaj na objektu stoji na letvama

Vodostaj upisan u očitanju objekta program upiše na letve objekta, a na
samom objektu ostaju zapornica, stanje i sati agregata. Zato su u
`get_structure` vodostaji očitanja (`level_cm` za prvu stranu,
`level_other_side_cm` za drugu) pročitani s letava objekta. Za cijeli
niz vodostaja jedne strane koristi alate letava s id-om letve iz
`gauges`; to su ista očitanja. Kad uz letvu stoji `note` da se sad ne da
pročitati, a `in_registry` nema, reci to; ne reci da letve nema u registru.

Uz zadnja očitanja objekta stoji koliko je sati staro najnovije
(`age_hours`) i kasni li (`stale`, starije od 36 sati). Kad kasni, reci da
je stanje zapornice ili crpki od tada, a ne sada.

Zadnja očitanja objekta vidi samo korisnik koji vidi modul Očitanja.
Kad ih u odgovoru nema (`readings` izostaje), reci da ih korisnik ne
vidi ili da se na tom objektu ništa ne očitava (nasip, brana, propust),
i ne pogađaj stanje zapornice.

## Kako odgovoriti

- Uz stanje zapornice ili stanice navedi objekt, vrijeme očitanja i tko je
  očitao, npr. „Ustava X, 7:00, zapornica zatvorena, očitao vodočuvar”.
- Staro očitanje nije sadašnje stanje: reci kad je zadnji put očitano.
- Ne zaključuj iz vodostaja je li zapornica otvorena; pročitaj je iz
  očitanja.
