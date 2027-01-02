# goCOP — Centar obrane od poplava

goCOP je neprofitan program otvorenog koda za obranu od poplava, namijenjen
Hrvatskim vodama i drugim vodoprivrednim organizacijama. Na jednom mjestu
drži teren, vodostaje, prognozu, dnevnike, akte, registre, ljude i sredstva.
Svako računalo radi sa svojim podacima i bez interneta, a kad ima veze,
računala iste mreže međusobno se usklađuju.

> **Alfa: zadnje izdanje je 0.0.102-alfa, od 2. 1. 2027.** Program je za
> razvoj i testiranje, ne za operativni rad. Prognoza pomaže stručnoj
> procjeni i ne zamjenjuje službene prognoze ni odluke odgovornih osoba.

## Novo u 0.0.102-alfa

- Na grafu uz našu prognozu stoje mađarska i srpska, svaka svojom bojom. Ispod
  grafa piše što koja služba očekuje za odabrani dan.
- Novi model prognoze računa usporedno s dosadašnjim. Prognoza na zaslonu zasad
  se ne mijenja, a rezultati dvaju modela uspoređuju se prije prelaska.
- Obrisana i ispravljena očitanja ostaju takva na svim računalima, a vodostaj
  uređaja u kvaru ne ulazi u račun ni u arhivu.
- Izmjene istog upisa u dnevniku, napravljene na dva računala prije razmjene,
  ostaju obje.
- Opozvana dužnost ostaje opozvana, a zadnjoj upravi prava se ne mogu oduzeti
  dok ih ne dobije još netko.

Sve izmjene i uputa za nadogradnju su u [popisu izmjena](CHANGELOG.md).

## Kako izgleda

Naslovna stranica slaže se prema dužnosti. Lijevo je vidi dežurni operater, a
desno rukovoditelj branjenog područja:

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="web/static/img/pomoc/naslovna-uloga-dezurni-tamna.webp">
    <img src="web/static/img/pomoc/naslovna-uloga-dezurni-svijetla.webp" width="400" align="top" alt="Naslovna dežurnog operatera: dežurstvo, što ga čeka, stanje obrane sektora, dnevnik COP-a, vodostaji, vrijeme i jača kiša">
  </picture>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="web/static/img/pomoc/naslovna-uloga-bp-tamna.webp">
    <img src="web/static/img/pomoc/naslovna-uloga-bp-svijetla.webp" width="400" align="top" alt="Naslovna rukovoditelja branjenog područja: pripremno stanje, akti i prijave koje čekaju, zadaci vodočuvarima, crpne stanice, ustave, nalozi, vodostaji i jača kiša">
  </picture>
</p>

Vodostaj s prognozom, a ispod na mobitelu naslovna, dnevni list vodočuvara i
prijava s terena:

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="web/static/img/pomoc/ocitanja-graf-tamna.webp">
    <img src="web/static/img/pomoc/ocitanja-graf-svijetla.webp" width="800" alt="Graf vodostaja za 30 dana s prognozom, rasponom nesigurnosti i pragovima obrane">
  </picture>
</p>
<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="web/static/img/pomoc/naslovna-bp-tamna.webp">
    <img src="web/static/img/pomoc/naslovna-bp-svijetla.webp" width="260" align="top" alt="Naslovna stranica branjenog područja sa stanjem obrane, prijavama koje čekaju i zadacima vodočuvarima">
  </picture>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="web/static/img/pomoc/vodocuvar-list-vrh-tamna.webp">
    <img src="web/static/img/pomoc/vodocuvar-list-vrh-svijetla.webp" width="260" align="top" alt="Vodočuvarski dnevni list s radnim vremenom, vremenskim prilikama i naredbama rukovoditelja">
  </picture>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="web/static/img/pomoc/prijave-fotografija-tamna.webp">
    <img src="web/static/img/pomoc/prijave-fotografija-svijetla.webp" width="260" align="top" alt="Fotografija s terena uz prijavu, s vremenom snimanja, koordinatama i otiskom datoteke">
  </picture>
</p>

*Svi podaci na slikama su izmišljeni.*

## Što goCOP radi

- Obrana: akti o stadijima obrane, dnevnik COP-a, dežurstva, dnevna izvješća
  i događanja. Stanje obrane dionice program računa iz ovjerenih akata.
- Teren: vodočuvarski dnevnik, prijave s terena s fotografijama i očitanja
  letvi.
- Vodostaji i prognoza: arhiva vodostaja, satna i dnevna prognoza s rasponom,
  uzdužni profil vala, kiša i snijeg na slivovima te uređivanje računa letve
  u programu.
- Led: procjena leda na Dunavu i Dravi iz zbroja hladnih dana, temperatura
  vode, ledene pojave uz očitanje letve i akti o obrani od leda.
- Dokumenti: PDF i Excel obrasci, ovjera, osobni potpis i žig, slanje
  e-poštom.
- Registri i sredstva: ustroj, dionice, letve, objekti, vodotoci, djelatnici,
  održavanje (dnevnici usluga A.02 i A.03), skladišta i inventura.
- Karta: objekti, vodotoci, letve i granice na jednoj karti, i bez interneta.
- Propisi i pomoćnik: propisi s izmjenama i izvozom pročišćenog teksta u PDF.
  Program s modelom može preko MCP-a čitati goCOP u ime korisnika s njegovim
  pravima, a uz ključ s dopuštenim upisom i potvrdu korisnika može i
  upisivati ([alati pomoćnika](docs/mcp-alati.md)).

Upute za rad su u programu, na stranici **Pomoć**. Grešku, prijedlog ili
pitanje šalješ kukcem u gornjoj traci.

## Kako početi

Program se preuzima sa [stranice izdanja](https://github.com/tkraljevic/goCOP/releases).

- Windows: pokreni `goCOP-postava-….exe` (bez administratorskih prava);
  Postava preuzima potpisano izdanje, drži ikonu u traci i nudi nadogradnju.
- Linux: skripta iz izdanja postavlja uslugu sustava i Postavu
  ([goCOP na Linuxu](docs/linux.md)).
- macOS i ručno pokretanje: pokreni program iz izdanja i otvori
  `http://localhost` (ili `http://localhost:8080`).
- Docker (Linux): `ghcr.io/tkraljevic/gocop`, trajno montiraj `/data` i
  `/arhiva` na lokalni disk.

Postavljanje prvog računala, privremene lozinke iz imenika i pridruživanje
ostalih računala opisani su u [Prvom pokretanju](docs/prvo-pokretanje.md), a
mreža, sigurnosna kopija i nadogradnja u
[uputama administratoru](docs/INSTALACIJA.md). Prije nadogradnje napravi
kopiju podataka i provjeri redoslijed u [popisu izmjena](CHANGELOG.md).

## Kako se računala usklađuju

Računala razmjenjuju podatke šifrirano, samo s uparenim članovima iste mreže:
u lokalnoj mreži (LAN sync), preko stalnog računala s javnom adresom (SERVER
sync) ili preko Tailscalea. Izravna veza preko interneta (WEB sync) još se
dorađuje i zadano je isključena. Pojedinosti su u dokumentu
[Kako goCOP radi](docs/kako-radi.md).

## Plan razvoja, kod i dokumentacija

Što dolazi i kojim redom piše u [planu razvoja](docs/plan-razvoja.md), cilj
i stanje koda u [Kvaliteti koda](docs/CODE_QUALITY.md), a popis svih
dokumenata u [kazalu dokumentacije](docs/README.md). Program se prevodi iz
izvora (verzija Go-a u `go.mod`, bez C prevoditelja):

```sh
go build -o bin/gocop ./cmd/gocop
go test ./...
go vet ./...
```

## Sigurnost

Ranjivost prijavi privatno, kako piše u [SECURITY.md](SECURITY.md), gdje
stoji i što program štiti, a što ne. Izdanja su potpisana ključem izdanja, a
Postava potpis provjerava. Potpisa za Windows još nema; pravila su u
[docs/CODE_SIGNING.md](docs/CODE_SIGNING.md), na engleskom.

## Licenca i zahvale

Program je pod licencom EUPL-1.2 ([LICENSE](LICENSE); hrvatski tekst u
[LICENSE_hr.txt](LICENSE_hr.txt)). Nositelj prava su Hrvatske vode, a program
je osmislio i izgradio Tomislav Kraljević. Prava nad podacima i znakovima te
iznimke navedeni su u [NOTICE](NOTICE); licenca ne daje prava nad poslovnim
podacima. Licence otvorenog koda i podataka su u Pomoći („O programu”), a
popis suradnika u [zahvalama](ZAHVALE.md).

Dijelovi programa razvijeni su uz pomoć alata umjetne inteligencije. Sav
kod prije ulaska u program prolazi ručni pregled i automatske testove, a
odgovornost za njega je isključivo ljudska.
