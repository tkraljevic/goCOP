---
ime: spajanje-preko-mcp-a
naslov: Spajanje na goCOP preko MCP-a
alati: whoami, search_knowledge
kada: kad se program s modelom spaja na goCOP ili kad spajanje ne prolazi
---
## Kako se spaja

Program s modelom (npr. LM Studio, goose ili Claude) spaja se na goCOP
kao na MCP poslužitelj, preko Streamable HTTP-a:

- Adresa je `/mcp` na računalu s goCOP-om, npr.
  `http://ime-racunala/mcp` (ista adresa i vrata kao goCOP u
  pregledniku, samo s `/mcp` na kraju).
- Uz svaki upit ide osobni ključ korisnika, u zaglavlju
  `Authorization: Bearer <ključ>`.
- Ključ korisnik sam izradi u programu: Profil, odjeljak „Ključevi za
  pomoćnika”. Ključ se prikaže samo jednom; ako ga izgubi, opozove ga i
  izradi novi.
- Ključ vrijedi samo na računalu na kojem je izrađen. Na drugom računalu
  s goCOP-om treba izraditi drugi ključ.

## Samo lokalna mreža

`/mcp` radi samo s istog računala, iz lokalne mreže ureda ili preko
Tailscalea. Kroz tunel i s javne adrese ne radi, ni s ispravnim ključem.

## Kad ne prolazi

- **401:** ključa nema, krivo je prepisan ili je opozvan. Isto vrijedi
  kad je račun isključen, kad korisnik još ima privremenu lozinku ili
  nema nijednu važeću dužnost. Reci korisniku da provjeri ključ u
  Profilu; ne pogađaj drugi ključ.
- **403:** upit je stigao izvana. Reci da se `/mcp` koristi samo iz
  lokalne mreže.
- **429:** previše upita u minuti. Pričekaj koliko kaže zaglavlje
  `Retry-After` i ne ponavljaj upit u petlji.

## Što vidiš kad se spojiš

Ključ nosi korisnika i njegove trenutne ovlasti, kao prijava u
pregledniku. Vidiš samo alate modula koje on ima u izborniku. Kad mu
dužnost istekne, istekne i ključu. Zato `whoami` pozovi kad odgovor ovisi
o korisniku (njegova dionica, smije li upisivati), a upute kako se nešto
radi traži alatom `search_knowledge`. Ove upute
(sjemenke) dostupne su i kao MCP prompts; učitaj
`kako-raditi-s-gocopom` prije prvog odgovora.

Svaki poziv alata ostaje u zapisu poziva na tom računalu: tko, koji alat,
s kojim upitom i kad. Sve samo čitaš.
