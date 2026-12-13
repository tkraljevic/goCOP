---
ime: dogadjanja
naslov: Kako čitati Događanja
alati: list_events, get_defense_status
kada: kad korisnik pita što se dogodilo, tko je što upisao ili promijenio, koliko je čega bilo u razdoblju (prijava, upisa, proglašenja) ili što je novo na zidu
---
## Koliko ih je

Koliko je događaja u razdoblju kaže `total`. Retke na stranici ne brojiš
sam: stranica ima najviše `limit` redaka (zadano 50), a `total` broji sve
što prolazi filtar u cijelom razdoblju. Kad je `total_at_least` true,
brojanje je stalo na granici, pa reci „najmanje” toliko.

Za „koliko prijava s terena ovaj mjesec” pozovi `list_events` s
`module` prijave i `from` prvim danom mjeseca. Za „na mom području”
najprije `whoami`, pa `area`.

## Starije stranice

Kad odgovor ima `next`, starijih ima još. Za njih pozovi isti upit s
`before` jednakim `next`. Za broj ne treba listati: `total` je već za
cijelo razdoblje.

Kad je `truncated` true, stranica je kraća od `limit` jer svi retci ne
stanu u jedan odgovor. Starije dobiješ isto, s `before` jednakim `next`.

## Što redak nije

Redak s `deleted` je zapis koji je poslije obrisan, npr. očitanje iznad
praga obrisano kao kvar mjernog uređaja. To nije stvarno stanje. Napiši
što je obrisano, kad i tko.

Događanja su kronologija, ne stanje. Koji stadij obrane sada vrijedi daje
`get_defense_status`.

Događanja nisu cijeli dnevnik. Uvezeni prijepis starog dnevnika u njima
ima samo jedan redak o uvozu, a zapisi dnevnika održavanja A.2 i A.3 u
njima nisu. Kad zapisa nema u Događanjima, reci samo to, a ne da ga nema
u dnevniku.
