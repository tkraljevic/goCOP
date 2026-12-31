# Plan razvoja

goCOP je u alfa fazi. Ova stranica kaže što dolazi, kojim redom i zašto. Kako
program radi danas, piše u dokumentu [Kako goCOP radi](kako-radi.md), a što
je već izašlo, u [popisu izmjena](../CHANGELOG.md).

Datumi nisu rokovi. Korak počne čim je gotov onaj o kojem ovisi, pa plan ne
navodi datume.

## Zašto ovim redom

- Prvo pouzdanost onoga što postoji, pa nove mogućnosti. Nova mogućnost na
  kodu koji se teško mijenja donosi greške i u starim dijelovima.
- Prvo ono što se naknadno teško popravlja. Oblik zapisa koji putuju
  mrežom poslije se mijenja samo uz prepravak svakog zapisa i svake
  razmjene, a način prijenosa može se zamijeniti kad god. Zato pravila
  razmjene idu prije novog puta preko interneta.
- Svaki korak mora biti upotrebljiv sam za sebe i ne smije zatvoriti put
  prema cilju.

## 1. Čitljiviji i pouzdaniji kod

Prvo se pišu testovi, a tek onda se složen kod dijeli na manje dijelove, bez
promjene ponašanja. Najvažniji dijelovi programa danas su gotovo potpuno
pokriveni testovima: razmjena, arhiva, prognoza, uvozi, prijava i ovlasti,
akti i stanje obrane. Najsloženiji dio, primjena podataka primljenih s
drugih računala, već je podijeljen. Ostale najsloženije funkcije
razdvajaju se jedna po jedna, uz testove prije svake izmjene i bez promjene
ponašanja. Cilj od 85 % pokrivenosti cijelog koda je dostignut: mjerenje od
9. 12. 2026. pokazuje 93,3 %.

Zašto: kod mora biti čitljiv onome tko ga mijenja, inače svaka izmjena nosi
rizik. Automatska provjera ne pušta izmjenu koja pogoršava izmjereno stanje.
Cilj i sadašnje stanje su u dokumentu [Kvaliteta koda](CODE_QUALITY.md).

## 2. Pravila razmjene i WEB sync

Veći dio ovog koraka je gotov.

Pravila razmjene izašla su u izdanjima 0.0.39-alfa i 0.0.42-alfa.
Računala na početku razgovora kažu jedno drugome što razumiju, pa novo
izdanje može dodati novu vrstu poruke, a starije je zanemari bez greške.
Računalo koje ne drži stara očitanja više ih ne dobiva svakom razmjenom
iznova. Jedan neispravan zapis više ne odbija cijeli primljeni paket.
Pločica razmjene kaže koliko je stiglo zapisa koje program još ne razumije,
a za drugo računalo koje to javi koliko zapisa kod njega čeka nadogradnju.
Globalni administrator vidi što je računalo odbilo ili nije razumjelo,
bez sadržaja poruka.

WEB sync, izravna šifrirana veza dvaju računala preko interneta, izašao je
u izdanjima 0.0.42-alfa do 0.0.44-alfa. Dva računala iza usmjerivača, kod
kuće ili u uredu, nađu se preko stalnog računala i razmjenjuju izravno.
Kroz stalno računalo idu samo kratke poruke, ne podaci. Na usmjerivačima i
vatrozidu organizacije ne otvara se ništa, a na samom računalu možda treba
dopustiti UDP port 4713. Pločica razmjene kaže kad je
razmjena išla tim putem i, kad put ne radi, zašto. Još dolazi: kad stigne
opoziv članstva, računalo će odmah zatvoriti veze s opozvanim računalom.

WEB sync je zadano isključen. Zadano se uključuje tek zasebnom odlukom,
kad dva tjedna radi bez greške na svim probnim računalima i kad informatičari
organizacije dobiju njegov opis.

Zašto: razmjena je temelj svemu što radi na više računala. Pravila idu prva
jer WEB sync mijenja isti dio programa. WEB sync zatim daje put koji ne vodi
podatke kroz jedno računalo.

## 3. Proširenja

Veći dio ovog koraka je gotov. Prema Odlukama (29. 10. 2026.) išlo je ovim
redom:

1. karte, tako da većina onoga što program vodi ima svoje mjesto na karti;
2. sređivanje dionica sektora B. U 0.0.46-alfa objekt bez nasipa stoji uz
   nasipe svoje obale, a ugroženo područje poddionice može vrijediti uz
   više nasipa;
3. objekti;
4. dizajn sučelja. Ekrani se jedan po jedan prenose u novi izgled, a uz
   prijenos se usput dorađuju i funkcije tog ekrana. Prva je prenesena
   stranica prijave (0.0.45-alfa), a zadnja Administracija (0.0.60-alfa).

Uz to su izašli propisi s pročišćenim tekstom (od 0.0.70-alfa), procjena
leda na Dunavu i Dravi s aktima o obrani od leda (od 0.0.73-alfa) i snijeg
u prognozi (0.0.67-alfa).

Proširenja su:

- Prognoza po branjenim područjima i vodotocima. Dio je gotov
  (0.0.62-alfa): stranica Model prognoze pokazuje vodotoke po sektorima, a
  globalni administrator na stranici Računi letvi, bez novog izdanja
  programa, slaže račun letve: ulaze, rezerve, razine vode i kašnjenje.
  Račun se prije primjene isproba unatrag na arhivi i uspoređuje sa zadnjim
  mjerenjem. Od 0.0.69-alfa računalo koje izdaje prognozu svake subote samo
  pripremi satni lanac, isproba ga i primijeni samo ako nije lošiji.

  Još dolazi:

  - **Novi model prognoze, jedan umjesto dosadašnja dva.** Umjesto odvojenog
    satnog lanca i dnevnog modela koji se danas miješaju, dolazi jedinstveni
    model prognoze za sve korake unaprijed. Uz to dolazi ispravak prognoze
    koji uči koliko model griješi pri kojem stanju vode (na niskoj vodi
    drukčije nego na srednjoj), učen na jednim valovima, a ispitan na
    drugima, koje nije vidio.
  - **Stranica za provjeru točnosti prognoze.** Svatko u programu moći će na
    jednoj stranici pogledati koliko je prognoza griješila na prošlim
    valovima, bez preuzimanja datoteka i vanjskih alata.
- Arhiva vodostaja. Još dolazi **stranica za ispravke arhive vodostaja**, na
  kojoj se pogrešne vrijednosti u arhivi pregledavaju i ispravljaju izravno
  u programu, bez izvoza i ponovnog uvoza datoteka.
- Ustave i crpne stanice. Dio je gotov (0.0.48-alfa do 0.0.72-alfa):
  - zapornica se uz očitanje upisuje kao otvorena, zatvorena ili otvorena
    koliko posto;
  - vodostaj upisan na objektu ide na njegove letve;
  - crpna stanica uz očitanje bilježi stanje (mirovanje, pokretanje,
    zaustavljanje, sifoniranje, kvar) i sate rada svih agregata;
  - stanica ima broj agregata i smjer rada.

  Još dolazi: početak i kraj rada svakog agregata posebno i dnevnik
  strojara, u koji ulaze vodostaji na početku rada, tijekom rada i na kraju.
  Dolaze i nalozi rukovoditelja područja strojaru i rukovatelju; na
  Naslovnoj ih zasad čeka kartica „U izradi”.
- Karte. Svaki objekt, od vodotoka do crpne stanice, ima svoje mjesto na
  karti. Gotovo je: nasipi i drugi objekti ucrtavaju se na kartu i imaju
  svoje registre, izgled karata bira se u Administraciji › Karte
  (0.0.45-alfa), tok vodotoka crta se i uređuje istim alatom kao objekt, a
  karta bez interneta drži se na samom računalu (0.0.46-alfa) i stiže
  razmjenom (0.0.47-alfa). Karta je u izborniku od 0.0.50-alfa: nasipi,
  objekti, vodotoci, letve i granice na jednoj karti, sa slojevima koji se
  pale i gase. Još dolaze obuhvati poplava iz karata opasnosti od
  poplava.
- Mobilna aplikacija za teren (goCOP-mobile, Flutter), kao pojednostavljen
  goCOP za mobitel: svima prognoza, stanje letvi i upis očitanja, vodočuvaru
  dnevni zadaci i dnevni list, rukovoditelju dionice dnevno izvješće. Nije
  zasebno računalo mreže: s računalom razgovara preko sučelja (API), a na
  mobitelu drži samo upise spremljene dok nema veze i zadnje dohvaćeno.
  Dolazi tek nakon bete (Odluke (31. 10. 2026.)): do tada mobitel pokriva
  web u novom izgledu. Od 0.0.95-alfa upisano u obrascu već ostaje u kartici
  kad na terenu nestane signala, a još dolazi red upisa u pregledniku za
  očitanja koji se pošalje čim se veza vrati. Sučelje (API) nastaje uz
  dovršene ekrane weba, prvo za očitanja i dnevnik, pa ga mobilna aplikacija
  preuzme gotovo.
- Akti: rješenje o privremenom imenovanju kao akt, čijom ovjerom privremena
  dužnost počinje, a stornom prestaje; QR kod na aktu za provjeru izvornika,
  kad program dobije javnu adresu; dopis županu uz proglašenje izvanrednog
  stanja.

## 4. Poliranje i unos podataka

Kad su proširenja gotova, slijedi poliranje onoga što postoji i unos
podataka. Uz to dvije stvari za izvore podataka, jer će ih biti još, a
postojeći mijenjaju svoje stranice:

- upozorenje kad izvor šuti, na primjer „ARSO ne javlja nove podatke od 6
  sati”, s rokom prema tome koliko često taj izvor inače javlja. Prvi dio
  postoji od 0.0.64-alfa: kad izvor dvaput zaredom ne odgovori, njegove
  letve idu ravno na rezervu;
- kratak opis svakog izvora na jednom mjestu: odakle dolazi, koliko
  često, pod kojom licencom i tko je kontakt.

Novi izvor i dalje ulazi kao zaseban dio programa i isključen, dok ga netko
ne pogleda.

Uz poliranje dolazi i pregled povijesti izmjena, jer je ona jedini pravi
zapis o tome tko je što radio:

- na stranici svakog zapisa njegova povijest: tko je i kada što promijenio
  i tko ga je obrisao, s imenima ljudi umjesto šifri;
- za administratora pregled po računalu, kanalu i vremenu: što je stiglo s
  kojeg računala i što ovo računalo drži, a još ne razumije;
- u Događanjima poništeno i obrisano ostaje vidljivo, precrtano, uz
  vrijeme, osobu i razlog (Odluke (14. 10. 2026.)). Prvi dio izašao je u
  0.0.76-alfa: obrisano očitanje iznad praga ostaje precrtano, s vremenom i
  osobom.

## 5. Testna simulacija

Simulacija je odvojeni goCOP za probu i vježbu, s vlastitim bazama,
dokumentima i vlastitom mrežom. Arhivu vodostaja samo čita. Na svakoj
stranici, PDF-u i aktu piše „TESTNA SIMULACIJA”. Služi za probu novog
izdanja prije nadogradnje pravih računala i za vježbu osoblja na povijesnim
valovima: simulacija se vrati na početak nekog vala i krene s tadašnjim
vodostajima. Za to program mora znati raditi i s vremenom simulacije, a ne
samo sa stvarnim satom.

Zašto: da se može proći stvarna simulacija neke povijesne obrane od
poplava, uvježbati osoblje i isprobati sučelje, a da se pravi i probni
podaci ne miješaju, pa ni brojevi akata. Simulacija dolazi kad je sve
ispolirano. Ono što simulacija pokaže dorađuje se poslije nje.

## 6. Priručnici i beta

Kad je sve ispolirano, slijede prezentacija programa i priručnici za
korištenje, posebno za svaku vrstu korisnika (vidi [Uloge](uloge.md)).
Priručnik je digitalan, s videom, i ugrađen u program. Uz njega dolazi
bolja tražilica Pomoći, koja nalazi odgovor i kad je pitanje drukčije
sročeno od teksta. S priručnicima program izlazi kao beta.

## Za stabilnu inačicu

Digitalni pomoćnik u programu. Prvi dio postoji od 0.0.72-alfa: vanjski
program s modelom spaja se na goCOP preko MCP-a u ime jednog korisnika, samo
s njegovim pravima (ključ se izrađuje u Profilu, pod Ključevi za pomoćnika).
Novi ključ samo čita. Od 0.0.82-alfa i 0.0.84-alfa korisnik na svom ključu
može uključiti i upis, pa program s modelom dobiva odabrane alate za upis
(popis je u [Alatima pomoćnika (MCP)](mcp-alati.md)). Svaki upis ide u dva
koraka: alat najprije složi prijedlog „sada → poslije”, a upisuje tek kad ga
korisnik potvrdi, samo u okviru njegovih prava. Od 0.0.72-alfa do
0.0.101-alfa dodani su i alati za propise, prognozu leda, kišu, snijeg,
geometriju, provjeru dionica, stanje mjernih uređaja i čitanje arhive
vodostaja, a alati kažu koliko je staro zadnje očitanje. Od 0.0.81-alfa
globalni administrator pitanje poslano kukcem, s odgovorom, može uvrstiti u
Najčešća pitanja i izvesti ga za učenje pomoćnika. Od 0.0.86-alfa ugrađeni
pomoćnik (Letvica) u kodu već zna pozivati alate za čitanje s pravima
korisnika, ali se na stranicama programa još ne prikazuje.

Ugrađeni pomoćnik pomaže na četiri načina:

- odgovara kako se što radi, samo iz priručnika, uz poveznicu na odjeljak,
  a kad odgovora nema, kaže da ne zna;
- objašnjava upozorenje koje je dao program: što se dogodilo, zašto i što
  učiniti;
- sažima stanje iz dnevnika i izvješća, na primjer jutarnji pregled za
  voditelja centra iz dnevnih izvješća rukovoditelja, dnevnih listova i
  dnevnika COP-a, uz popis onoga što nije predano;
- administratoru sažima dnevnik programa, na primjer zašto razmjena s
  nekim računalom ne prolazi.

Pravila:

- Ugrađeni pomoćnik (Letvica) samo čita. Ne mijenja zapise, ne ovjerava i
  ne šalje; može predložiti radnju, a nju napravi operater ili drugi
  ovlašteni korisnik. Vanjski program s modelom preko MCP-a zadano također
  samo čita, a uz ključ s uključenim upisom može upisati samo predviđene
  izmjene, uvijek nakon korisnikove potvrde prijedloga i samo u okviru
  njegovih prava.
- Vidi samo ono što smije vidjeti osoba koja pita.
- Upozorenja daju pravila u programu, uvijek ista. Pomoćnik ih ne
  odlučuje, nego objašnjava.
- Svaki broj dolazi iz baze, a uz odgovor ide poveznica na izvor: akt,
  list, izvješće ili redak dnevnika.
- Sažetak je pomoć, a ne službeno izvješće. Službeno izvješće i dalje
  piše i ovjerava ovlaštena osoba.
- Pregled toga tko je što radio smiju tražiti samo uloge koje to i danas
  vide, a upiti pomoćnika se bilježe.
- Stvarni podaci ne ulaze u učenje. Pomoćnik ih čita u trenutku pitanja.

Prije učenja slaže se ispit s pitanjima iz stvarnog rada, i pomoćnik ide u
program tek kad ga prođe.

Pomoćnik ima lik, Letvicu: malu crveno-bijelu vodomjernu letvu s očima.
Javlja se samo kad je netko pozove ili kad program da upozorenje, za
vrijeme obrane miruje, a svatko je može isključiti.

## Prije bete

Ovi poslovi nisu vezani uz redoslijed koraka 1–6, ali svi moraju biti
gotovi prije nego program izađe iz alfa faze:

- Uredno gašenje. Prvi dio izašao je u 0.0.91-alfa: web pri gašenju prvo
  prestane primati nove zahtjeve, a započeti imaju pet sekundi da završe.
  Još treba pričekati da se uredno završe i pozadinski poslovi i upisi u
  bazu.
- Zabrana upisa za vrijeme nadogradnje i nadogradnja računala s jednog
  mjesta. Dok traje nadogradnja mreže, program će moći privremeno zabraniti
  upise da se starija i novija izdanja ne raziđu. Uz to dolazi nadogradnja
  računala s jednog mjesta, umjesto zasebnog pokretanja na svakom računalu.
- Testove i na Windowsu i na macOS-u. Danas se automatski testovi pokreću
  samo na Linuxu, a programi za Windows i macOS samo se grade, iako
  računala u mreži rade i na Windowsu.
- Pravila prijelaza baze između izdanja. Dok traje alfa, oblik baze se
  slobodno mijenja. Za betu treba pravilo što se smije promijeniti i kako se
  baza prevodi na novo izdanje.
- Probu obnove iz sigurnosne kopije na čistom Windows računalu.
- Potpis programa za Windows. Prijava je poslana i čeka odgovor; kako će
  potpis raditi, piše u [pravilima potpisivanja](CODE_SIGNING.md).
- Manje mjesta na disku, bez gubitka ijednog podatka. Veći dio je gotov:
  stara izdanja prognoze prorjeđuju se oko dana događaja, baze se noću same
  sažmu, PDF-ovi su manji (0.0.76-alfa), a svako računalo briše iz svoje
  baze javna očitanja starija od 90 dana koja njegova arhiva drži
  (0.0.78-alfa). Brisanje očitanja na svim računalima odjednom veći je
  posao i stoji pod „Poslije: službeni zapisi i arhiva”.

## Poslije: pouzdanost podataka u mreži

Ovo je smjer, bez redoslijeda unutar popisa:

- Stanje podatka uz vrijednost: odakle je, kad je izmjeren, koliko je star i
  je li sporan. „Vodostaj je 521 cm” navodi na odluku, a „posljednji poznati
  vodostaj je 521 cm, ali podatak je star 47 minuta” na provjeru. Dio je već
  u programu (0.0.79-alfa do 0.0.99-alfa: starost očitanja u alatima
  pomoćnika, oznaka kvara mjernog uređaja, „nije izmjereno”, „samo
  procjena” i „nije potvrđeno” uz vodostaj i prognozu). Još dolazi jedinstven
  prikaz starosti za svaki niz: računa se pri prikazu, a prag starosti ovisi
  o nizu (47 minuta uredno je za dnevno očitanje, a previše za satno za
  vrijeme vala).
- Sukobi: kad dva izvora daju različitu vrijednost za isto mjerenje, čuvaju
  se obje i sukob se označi. Dio je gotov: obrasci dnevnog lista, prijava s
  terena, izvješća i akata već javljaju kad netko istodobno spremi izmjenu
  (0.0.94-alfa i 0.0.97-alfa), ručno očitanje ima prednost pred uređajem u
  kvaru, a ispravci koji se ne vide zbog razlike sata stoje u Održavanju baze
  (0.0.101-alfa). Još dolazi opće označavanje sukoba u svim usklađenim
  zapisima.
- Poništavanje zapisa po računalu i vremenu. Potpis računala na svakoj
  promjeni već radi (0.0.70-alfa, a u 0.0.71-alfa potpisani su i stari
  zapisi prava): promjenu bez valjanog potpisa drugo računalo ne upisuje.
  Još dolazi poništavanje po računalu i vremenu, da se pri kompromitaciji
  jednog računala sve što je ono upisalo od tog trenutka može označiti i
  ukloniti bez ručnog čišćenja svake baze.
- Ovlast za izdavanje prognoze i arhive, potpisana kao članstvo, da drugo
  računalo zna da izdanje dolazi od računala koje ga smije izdati.
- Trenutačan opoziv. Danas opoziv vrijedi na drugom računalu tek kad mu
  stigne razmjenom.

## Poslije: službeni zapisi i arhiva

- Zajedničko kazalo svih službenih zapisa, s pravilima roka čuvanja.
- Prijenos velikih datoteka po dijelovima, s nastavkom nakon prekida, i
  dohvat dokumenta na zahtjev. Danas se dokument prenosi cijeli, a u jednoj
  razmjeni ide najviše 48 MB.
- Računalo ne otpušta svoje dokumente dok ih ne drži računalo određeno da
  ih čuva.
- Brisanje uloženih očitanja na svim računalima. Smije se tek kad svako
  računalo određeno da čuva arhivu potvrdi da drži paket arhive koji ta
  očitanja sadrži. Brisanje je zapis koji putuje, inače bi ih drugo računalo pri
  idućoj razmjeni tiho vratilo. Svako računalo prije brisanja samo provjeri
  svoju arhivu.
- Umirovljenje računala. Odluku donosi administrator, a ne istek vremena,
  jer bi automatsko izbacivanje nakon duge tišine izbacilo i računalo
  djelatnika koji je bio na bolovanju. Prije umirovljenja program kaže što se gubi:
  kad je računalo zadnji put razmijenilo, što drži i ima li zapisa koje
  nitko drugi nema. Računalo koje se vrati prima se iznova, kao novo.
  Program na vrijeme upozori na računalo koje dugo ne potvrđuje paket
  arhive, jer bi zbog njega brisanje stalo.

## Kasnije, kad mreža naraste

- Uži opseg prije prvog vanjskog sudionika. Kad u mrežu uđu izvođači,
  općine i službe, svako računalo smije dobiti samo svoj dio podataka. Lakše
  je suziti prije nego oduzeti poslije.
- Razmjena s ograničenim brojem susjeda, kad u mreži budu deseci računala.
- SERVER sync i preko drugih poslužitelja organizacije.
- Lakša instalacija: brže namještanje novog računala, paketi za Linux i
  instalacijski paket za macOS. Pojedinosti su u opisu
  [Postave](postava.md).

## Kako radimo

- Svaka izmjena prolazi pregled i automatske provjere prije nego što uđe u
  program. Provjera ne pušta izmjenu koja pogoršava izmjereno stanje koda.
- Izdanje izlazi kad su sve provjere zelene. Uvjeti zapisani za izdanje
  0.0.35 traže i ovo: nakon nadogradnje sva stalna računala i računalo koje
  izdaje prognozu pokazuju isto stanje, isti broj zapisa, ista upozorenja uz
  istu prognozu i razmjenu bez grešaka, a nijedan podatak ne nestaje tiho.
- Nadograđuje se redom: najprije stalno računalo, odmah zatim ostala. Kad
  izdanje traži da sva računala budu na istoj inačici, sva se nadograđuju
  odmah. Nešto se uključuje i tek nakon nadogradnje svih računala, na
  primjer kvačica ugroženog područja uz nasip iz 0.0.46-alfa: stariji
  program je pri spremanju dionice ne čuva (Odluke (29. 10. 2026.)).
- Odluke na koje se plan oslanja vodi tim izvan javnog repozitorija. Plan i
  kod na njih upućuju datumom, npr. Odluke (29. 10. 2026.).
