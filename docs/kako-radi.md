# Kako goCOP radi

Ova stranica je za čitatelja izvana: informatičara, kolegu iz druge službe
ili nekoga tko procjenjuje program. Kaže kako je goCOP zamišljen i zašto.
Kako se program koristi, piše u samom programu, na stranici **Pomoć**. Kako
se postavlja, piše u [uputama administratoru](INSTALACIJA.md).

Program je u alfa fazi. Ovdje je opisano ono što radi danas. Što je izašlo
u kojem izdanju, piše u [popisu izmjena](../CHANGELOG.md), a što još
dolazi, u [planu razvoja](plan-razvoja.md).

## Što je goCOP

goCOP je program za obranu od poplava. Na jednom mjestu drži teren i
očitanja letvi, arhivu vodostaja i prognozu, dnevnike, akte o stadijima
obrane, registre, ljude i sredstva.

To je jedan program s ugrađenim web sučeljem. Radi na računalu, a otvara se
u pregledniku, na tom računalu ili s drugog u istoj mreži. Uz njega ne treba
poseban poslužitelj baze ni oblak.

## Svako računalo ima svoje podatke

Svako računalo s goCOP-om (u programu se zove čvor) drži svoju kopiju
podataka, u vlastitim bazama na svom disku. Zato radi i bez interneta:
unos, pregled, dnevnici, akti i dokumenti rade lokalno. Mreža treba samo za
ono što dolazi izvana: nova očitanja s javnih izvora, vrijeme, karte,
e-poštu i razmjenu s drugim računalima. Kartu bez interneta računalo drži
na svom disku, pa ona radi i bez mreže (vidi
[Karte](karta.md#karta-bez-interneta)).

Izmjena ne prepisuje stari zapis. Svaka izmjena ostaje kao nova verzija
zapisa, s računalom na kojem je nastala i vremenom, a starije verzije
ostaju u povijesti zapisa, dok ih administrator ne sažme na stranici
Održavanje baze. U programu se ta povijest zove povijest izmjena.
Kad se dva računala spoje, svako drugome pošalje verzije koje ono još nema.
Ponovljena razmjena ništa ne kvari: verzija koju računalo već ima samo se
preskoči.

Kad dva računala bez veze izmijene isti zapis, nakon razmjene oba prikazuju
noviju izmjenu, a starija ostaje u povijesti. Program takav sukob zasad ne
označava. To je u planu razvoja.

Računala ne moraju imati isto izdanje programa. Zapis koji starije izdanje
ne razumije, ono čuva i šalje dalje, a primijeni ga nakon nadogradnje. Kad
neko izdanje traži da sva računala budu na istoj inačici, to piše uz izdanje
u [popisu izmjena](../CHANGELOG.md).

S novim poljem u zapisu koji starije izdanje razumije nije tako. Kad
starije izdanje samo spremi takav zapis, novo polje ne sačuva. Primjer je
kvačica „Vrijedi i ugroženo područje cijele poddionice” uz nasip u obrascu
dionice: izdanje 0.0.45-alfa i starija ispuste je kad sama spreme
dionicu. Naselja se pritom ne gube. Zato se takve kvačice uključuju tek
kad su sva računala nadograđena.

## Kako se računala usklađuju

Računala razmjenjuju podatke samo s članovima iste mreže. Veza je šifrirana
ključevima samih računala, pa sadržaj ne vidi ni web tunel ni mreža kojom
podaci putuju. Postoje četiri puta:

| put | kako ide | stanje |
|---|---|---|
| LAN sync | računala su u istoj lokalnoj mreži, u uredu ili kod kuće, i nađu se sama | radi |
| SERVER sync | preko stalnog računala koje je dostupno s interneta, na njegovoj javnoj adresi ili kroz web tunel (HTTPS); ono je član mreže, prima podatke i šalje ih dalje | radi |
| Tailscale | oba računala su u istoj Tailscale mreži | radi od 0.0.37-alfa; u postavkama se može isključiti |
| WEB sync | izravna veza dvaju računala preko interneta, i kad su oba iza usmjerivača | radi od 0.0.43-alfa, još se dorađuje; zadano isključen |

Program uvijek prvo pokuša lokalnu mrežu. Razmjena krene sama nakon
pokretanja i ponavlja se svakih pet minuta. Na naslovnoj stranici pločica
„Razmjena s računalima” pokazuje zadnju razmjenu, put kojim je prošla (npr.
„LAN sync, 3 ms”) i napredak arhive. Kad razmjena ne ide boljim putem,
pločica rečenicom kaže zašto, bez adresa. Adrese i greške razmjene vidi
samo administrator, na stranici Stanje razmjene.

Adresu za razmjenu stalnog računala administrator upiše jednom, na bilo kojem
računalu mreže, a ostala je dobiju razmjenom. Dva računala koja se ne vide
izravno razmjenjuju preko njega, pa podatak između njih čeka do idućeg kruga
razmjene, najviše desetak minuta. WEB sync to skraćuje: stalno računalo
pomogne dvama računalima da se nađu, kratkim porukama, a podaci zatim idu
izravno. Razmjena nikad neće čekati WEB sync. Dok se veza priprema, krug ide
putem koji radi.

Prvi korak: uz `[povezivost] web_sync_prijava = true` računalo
otvori UDP port 4713 i provjeri mrežu preko dva STUN poslužitelja, a ishod
upiše u dnevnik. Administrator to može i gumbom *Provjeri vezu*, a pojedinosti
(vlastita javna adresa, adrese koje bi WEB sync nudio, kuda ide promet prema
STUN-u) vidi u bloku Dohvatljivost na stranici Stanje razmjene, gdje je i gumb. Podaci tim
putem idu tek uz treći korak. Drugi korak je prijava kod sastajališta:
stalni čvor uz `posluzi_sastajaliste` zna tko je na vezi, a ostala računala
se kod njega prijave (`sastajaliste`, `sastajaliste_cvor`) i drže vezu, i
nakon buđenja i promjene mreže. Treći korak (od 0.0.43-alfa, uz
`web_sync = true`): preko sastajališta idu kratke potpisane poruke kojima se
dva računala dogovore, probiju usmjerivače i razmjenjuju izravno. Prema
računalu s javnim ulazom, kao što je kućni server, WEB sync se ne priprema. Ako se program dvaput zaredom
prekine dok WEB sync radi, kreće bez njega dok ga administrator ponovno ne
uključi (Odluke (23. 10. 2026.)).

Kad mreže nema dulje vrijeme, odabrani podaci prenose se i bez nje. Jedno
računalo izda potpisan paket (Administracija → Održavanje baze → Izdaj
.cop), a drugo ga ugradi, na primjer s USB ključa. Paket prolazi ista
pravila kao razmjena. Računalo ugrađuje samo paket koji je izdalo računalo
iste mreže; dok još nije u mreži, ugrađuje samo vlastite pakete.

Karta bez interneta, za Sektor B oko 120 MB, stiže razmjenom, dio po dio.
Računalo koje je nema dobije je samo, i od računala koje je još preuzima,
a kad se veza prekine, nastavlja gdje je stalo. Koliko je stiglo, piše u
Administraciji → Karte. Dok je na računalu proglašen stadij obrane, karta
ide samo s računalima u istoj lokalnoj mreži; unutarnja mreža Hrvatskih
voda među gradovima, VPN, Tailscale i tunel tada se računaju kao internet
(Odluke
(29. 10. 2026.) i (30. 10. 2026.)). Računalu s 0.0.46-alfa ili starijim
kartu i dalje treba prenijeti njezinim paketom `.cop`.

### Što koje računalo dobiva

Ustroj, registri i djelatnici zajednički su i dolaze na svako računalo.
Isto vrijedi za prijave grešaka, prijedloge i pitanja poslane iz programa:
tekst, ime i uloga osobe, stranica s koje je prijava poslana i slika zaslona,
ako je osoba doda. Sliku u programu vide samo administrator i osoba koja ju je poslala.
Svako računalo samo briše sliku 30 dana nakon što je prijava riješena, a prijava
i tekst ostaju. Ako se prijava prije toga vrati iz stanja „riješeno”, slika
ostaje.
Računalo na kojem je prijava nastala javlja je e-poštom globalnim
administratorima kad na njemu radi slanje e-pošte, najviše deset poruka u satu.
Ostalo računalo prati po pravilima na stranici „Što ovo računalo prati”:
očitanja, dnevnike, prijave s terena, vodočuvarski dnevnik i arhivu
vodostaja, po sektoru ili branjenom području i po godinama. Uz zapise bira
i koliko sadržaja dohvaća: sve, samo slike bez PDF-ova ili samo popis
dokumenata. Bira i koliko dana sadržaj ostaje na računalu. Uredsko računalo
obično prati sve, a prijenosno samo svoje područje i zadnje godine. Te
izbore mijenja samo globalni administrator, s tog računala ili iz lokalne
mreže; ostali stranicu samo gledaju.

Granica je u razmjeni, ne u prikazu. Računalo ne dobiva ono što ne prati,
pa izgubljeno prijenosno računalo nosi samo zajedničke registre i svoj dio
ostalih podataka.

### Kako računala razgovaraju

Kad se dva računala spoje, najprije dokažu tko su. Svako pokaže svoj ključ
i potpisano članstvo u mreži, a s računalom koje nije član razgovor ni ne
počne. Zatim jedno drugome kažu dokle imaju podatke od svakog računala koje
ih je upisalo, a očitanja, dnevnike i ostalo što se prati po izboru još i
po području i godini. Uz to kažu što prate, koje izdanje programa imaju i
što od razmjene znaju.

Iz toga svako računalo samo vidi što drugome nedostaje i pošalje samo to:
novije verzije od onih koje drugo ima, i to samo ono što drugo prati. Šalje
i ono što je dobilo od trećih, pa podatak stigne i preko računala koje ga
nije upisalo. Računalo koje ne čuva stara tuđa očitanja javi dokle ih je
odbacilo, pa mu ih drugo više ne šalje svaki put iznova. Kad računalu
nešto možda nedostaje, jer je podatke dobilo preko računala koje nije
čuvalo sve, javi i to, pa mu taj dio pošalje računalo koje ga ima.
Računalo zatim upiše ono što je primilo i zatraži dokumente i slike uz
zapise koje prati, a na kraju oba potvrde koliko su upisala. Jedan razgovor
nosi ograničenu količinu. Kad ima više, odmah ide sljedeći.

Sat svakog računala mora biti točan na pet minuta. Svaki zapis nosi
vrijeme kad je nastao, a računalo ne prima zapis s vremenom više od pet
minuta ispred svog sata: takav stigne tek kad mu vrijeme dođe. Ako sat
jednog računala žuri više od toga, njegovi novi podaci na ostala računala
stižu sa zakašnjenjem. Ako sat kasni više od deset minuta, ono što se u to
vrijeme upiše može ostati samo na tom računalu. Stanje razmjene ondje kaže
na koja računala upisi ne stižu, a kad sat bude točan, treba ih ponovno
spremiti. Kad se satovi dvaju računala razlikuju, na oba u Stanju razmjene
piše koji ide naprijed i koliko. Razmjena, arhiva i paket `.cop` primaju
samo verziju s oznakom u obliku koji program sam daje; ostale se preskoče, a
razmjena ide dalje.

Zapise koje razmjena danas ne bi primila, a u povijest izmjena ušli su
prije, npr. s vremenom iz budućnosti, stranica Održavanje baze pokaže i nudi
njihovo brisanje. Briše samo globalni administrator, s tog računala ili iz
lokalne mreže, nakon potvrde da je sat računala točan. Dnevnik programa
zapiše tko je to napravio i odakle, a zapisi kojih se brisanje tiče zatim se
obnove iz povijesti izmjena.

Kad računala nemaju isto izdanje programa, novi dio razgovora ide samo ako
ga znaju oba. Novi dio poruke koji starije izdanje ne poznaje ono zanemari,
pa s njim razmjena ide kao i prije, a novo počne raditi kad se i ono
nadogradi. Zapise koje ne razumije ne baca, nego ih čuva i šalje dalje.
Kad računalo odbije razgovor, na primjer jer je zauzeto, javi razlog, a
razmjena se ponovi malo kasnije. Računalo koje redom odbija ili ne odgovara
zove se sve rjeđe. Pločica „Razmjena s računalima” pokazuje koliko je
stiglo zapisa koje ovaj program još ne razumije. Za svako drugo računalo
koje to javi pokazuje i koliko zapisa kod njega čeka nadogradnju, ako ih
ima.

## Zašto nijedan poslužitelj nije nužan

Obrana od poplava ne smije stati zato što je nešto palo: internet,
poslužitelj, domena organizacije ili struja u jednoj zgradi. Zato vrijedi
osnovno načelo:

> Nijedan pojedinačni servis, poslužitelj ni mrežna lokacija ne smije biti
> nužan za nastavak rada i za pristup posljednjim pouzdanim podacima.

Mreža računala nije tu da podaci putuju brže, nego da rad ne stane kad dio
nestane. Manje prijenosa i arhiva na više mjesta usputna su korist.

Stalno računalo je poželjan put, ali nikad nužan. Kad bi neka radnja tražila
da je ono dostupno, na primjer kad bi se korisnik morao prijaviti preko
uredskog računala, opet bi nastao središnji poslužitelj, samo zaobilaznim
putem. Provjera je jednostavna i treba je ponavljati: ugasiti stalno
računalo i pogledati rade li dva prijenosna računala u istoj prostoriji
jedno s drugim, bez ičega u sredini.

Otpornost dolazi od raznolikosti, a ne od broja računala. Deset računala na
istoj domeni, s istim ažuriranjima i istim pristupnim podacima, u praksi su
jedno: kad padne domena, padnu sva. Zato vrijedi imati računala koja
otkazuju iz različitih razloga, na drugoj lokaciji, s drugim pristupom
internetu ili izvan domene organizacije.

Mreža štiti od ispada, ali ne i od napada. Ako napadač uđe u jedno
računalo, mreža će njegove izmjene savjesno raznijeti na sva ostala. Zato
je ulaz u mrežu zatvoren uparivanjem i potpisanim članstvom, a uz mrežu
treba i sigurnosna kopija u koju mreža ne može pisati. Mreža daje kopije u
prostoru, a sigurnosna kopija u vremenu. Od pokvarenih zapisa pomaže samo
kopija od prije napada. Kako se takva kopija radi, piše u
[uputama administratoru](INSTALACIJA.md#kopija-u-koju-mreža-ne-piše).
Promjene prava globalnog administratora i uprave organizacije s drugog
računala ipak čekaju potvrdu ključem mreže (vidi [Tko smije u
mrežu](#tko-smije-u-mrežu)). Računalo potpisuje svaku svoju promjenu, a
poništavanje svega što je jedno računalo upisalo od nekog
trenutka u planu je razvoja.

## Uloga računala

U mreži nema glavnog računala. Uloga računala proizlazi iz onoga što ono
jest i radi, a ne iz postavke. Računalo u uredu koje je stalno upaljeno i
dostupno s interneta postaje put za druga. Prijenosno računalo na terenu
prati samo svoje područje i razmjenjuje kad ima veze.

Dvije uloge danas se ipak uključuju ručno, na stranici Administracija →
Ovo računalo i mreža, pod Uloge ovog računala: „Preuzima vodostaje s
izvora” i „Izdaje prognozu”. Svaka se uključuje na samo jednom računalu.
Tako izvore ne pita svako računalo, a za isti sat ne nastanu dvije
različite prognoze. Kad to
računalo ne radi, vodostaji s izvora i prognoza ne obnavljaju se dok
globalni administrator ne uključi ulogu na drugom. Uloge mijenja samo on,
s tog računala ili iz lokalne mreže, a isključivanje uloge traži potvrdu.
Na stranici Stanje razmjene uz svako računalo piše koje uloge ima.
Samostalno prebacivanje uloge na drugo računalo još ne postoji.

## Tko smije u mrežu

Mrežu osniva prvo računalo i drži njezin ključ. Novo računalo ulazi u mrežu
uparivanjem s računalom koje smije primati članove: s onim koje drži ključ
mreže ili s onim kojem je ono dalo ovlast za primanje. Uparivanje traži
čovjeka na oba ekrana. Oba računala pokažu isti šesteroznamenkasti kod i
oba ga potvrde. Mrežu određuje njezin ključ, a naziv je samo natpis, pa
uz naziv stoji i kratki otisak ključa mreže. Nakon uparivanja na oba
računala mora pisati isti otisak. Na novom računalu, dok je još prazno, uparivanje ide i
bez prijave, za tim računalom ili uz kod iz dnevnika programa. U mrežu ga
ipak prima prijavljeni globalni administrator na računalu koje prima.
Računalo koje drži ključ mreže ili ovlast za primanje uparivanje bez
prijave ne nudi.

Primanje u mrežu, ovlast za primanje i opoziv smiju se i izvana, kroz
tunel ili s javne adrese, ali uz lozinku računa administratora. Iz lokalne
mreže lozinka ne treba. Tko je to napravio i s koje adrese, piše u
dnevniku programa. Uređaj iz iste Tailscale mreže koji se spoji na
Tailscale adresu ovog računala vrijedi kao lokalna mreža. To se isključuje
u `gocop.toml`, s `[web] tailscale_lokalno = false`.

Računalo koje nije u istoj lokalnoj mreži s računalom koje ga prima može
ući primanjem na daljinu. Novo računalo pokaže kod za primanje i napravi
datoteku zahtjeva. Datoteka ide administratoru koji ga prima, na primjer
e-poštom, a kod mu čovjek javi telefonom. Administrator učita zahtjev,
upiše kod i vrati datoteku potvrde. Novo računalo je učita i time ulazi u
mrežu. Primanje na daljinu ostaje i u beti (Odluke (19. 10. 2026.)).

Primljeno računalo dobije potpisano članstvo, koje vrijedi godinu dana. Pri
svakoj vezi računalo dokazuje svoj ključ, a računalo bez važećeg članstva
odbija se. Zato novo računalo ne treba upariti sa svakim članom posebno.

Mjesec dana prije isteka računalo pri razmjeni samo zatraži obnovu članstva.
Zahtjev putuje razmjenom, i preko drugih računala, do računala koje prima u
mrežu, a ono izda novo članstvo s istim imenom i ključem, ako računalo nije
opozvano. Obnova se može tražiti i gumbom Obnovi članstvo na stranici Ovo
računalo i mreža, pod Mreža, u svako doba, a računalo koje prima ima gumb Obnovi uz svakog člana.
Računalo koje se ne koristi samo istekne. Isteklo članstvo vrijedi za
razmjenu još 30 dana, uz upozorenje na pločici, a u tom roku računalo ne
prima druga. Računalo s ključem mreže samo sebi obnavlja članstvo. Ovlast za
primanje vrijedi dvije godine i obnavlja je računalo s ključem mreže, isto
na zahtjev (Odluke (23. 10. 2026.)).

Rokove koji ističu ili su istekli računalo koje prima javi i e-poštom, svim
globalnim administratorima čija adresa smije primati PIN, računom za slanje
PIN-a, ako je na njemu podešen. Šalje i računalo kojem je ovlast istekla.
Svaki administrator u pravilu dobije svaku obavijest jednom, i kad je može
poslati više računala: zapis o poslanoj ide razmjenom, prvo šalje računalo
s ključem mreže (kad ih je više, jedno za drugim), a ostala čekaju po
nekoliko sati, svako po svom redu, i šalju samo ono što do tada nije
otišlo. Kad nijedan administrator
nema takvu adresu, to piše u dnevniku programa. Računalo s ključem mreže na stranici Ovo računalo i mreža, pod Mreža, sprema šifriranu
kopiju ključa za hladni disk. Lozinka kopije ima najmanje 12 znakova i čuva
se odvojeno od diska. Kad to računalo propadne, drugo računalo iste mreže
učita kopiju i od tada ono prima i obnavlja članstva i ovlasti. Kopija se
sprema i učitava samo s tog računala ili iz lokalne mreže, a spremanje
traži i lozinku računa. Svaki takav događaj ide u povijest izmjena, a
administratori s adresom za PIN o njemu dobiju e-poštu, odmah s tog računala
ili, kad ono nema račun za slanje, s drugog koje ga ima, sat ili više
kasnije. Pločica računala s ključem upozorava dok kopija nije spremljena i
dok ovlast za primanje nemaju barem dva računala.

Promjena prava koja stigne s drugog računala, razmjenom, paketom ili
arhivom, ne vrijedi dok je ne potvrdi globalni administrator. To vrijedi
za zastavicu globalnog administratora, za dužnost uprave organizacije, i
privremenu, te za lozinku, uključenost i brisanje računa globalnog
administratora. Ostale izmjene istog računa stižu odmah. U mreži se
potvrđuje ili odbija jednom, na računalu koje drži ključ mreže, na
stranici Stanje razmjene. Odluka se potpiše ključem mreže i vrijedi na
svakom računalu čim do njega stigne razmjenom; ondje se o njoj više ne
odlučuje, a popis se samo vidi. Promjena nakon koje mreža ne bi imala
nijednog trajnog globalnog administratora ne može se potvrditi (dužnost s
rokom ne broji se), a program je ne da ni napraviti. Ako takav opoziv ipak
stigne već potpisan, vrijedi, a pločica razmjene to javi na svakom računalu čim
s drugih računala stigne sve. Računalo koje učita kopiju ključa mreže potpiše
svoje ranije izmjene prava. Ako nakon njih nitko ne bi imao trajna prava
globalnog administratora, ne potpiše nijednu, nego sve ostaju na popisu i o
svakoj se odlučuje posebno. Izmjena prava napravljena na računalu s ključem
mreže ne čeka potvrdu ni na jednom računalu. Računalo koje još nije u mreži
odlučuje samo za sebe (Odluke (30. 10. 2026.)).

Opoziv dužnosti je konačan (Odluke (1. 1. 2027.)): izmjena iste dužnosti s
računala koje za opoziv nije znalo ne vraća je, a tko je treba ponovno,
dobije novu. Opoziv dužnosti uprave s drugog računala vrijedi svugdje kad se
potvrdi.

Računalo s ključem mreže treba nadograditi prvo: dok ono radi starijim
programom, promjene prava s drugih računala čekaju i nitko ih ne može
potvrditi. Računala sa starijim programom potvrde čuvaju i šalju dalje, a
na pločici pišu da čekaju nadogradnju.

Opoziv članstva je potpisan i putuje razmjenom, pa na drugom računalu
vrijedi kad ondje stigne. Kad člana opozove računalo s ključem mreže,
uvijek mu oduzme i ovlast za primanje, i onu za koju to računalo još ne
zna. Ponovni prijem nakon opoziva vrijedi odmah. Pojedinosti i granice
zaštite su u [SECURITY.md](../SECURITY.md).

Što koja osoba smije u programu, određuju njezine dužnosti. Uloge su
opisane u dokumentu [Tko što radi u programu](uloge.md).

## Arhiva vodostaja

Arhiva vodostaja odvojena je od operative. Operativna baza uz svaki zapis
nosi i njegovu povijest, jer se razmjenjuje. U mjerenju iz rujna 2026. jedno
očitanje ondje je zauzimalo oko 1.360 bajtova, a u arhivi oko 20. Sama Batina,
s 45.547 očitanja, zauzimala je 61 % glavne baze. Cijela povijest Dunava i
Drave bila bi u tom obliku oko šest gigabajta, koje bi svako računalo
moralo prenijeti i držati.

U arhivi su povijesni nizovi: službeni podaci, telemetrija, nizovi
susjednih država i nizovi produljeni iz susjednih postaja, uz protok i
temperaturu vode gdje ih ima. Arhiva ne putuje razmjenom zapis po zapis.
Računalo koje drži izvorne nizove izda potpisan paket za svaku letvu, a
razmjenom putuje samo kazalo: letva, inačica paketa, razdoblje i veličina.
Paket dohvaća računalo koje arhivu prati, od bilo kojeg računala koje ga
ima, i ugradi ga tek kad ga provjeri. Novija inačica paketa smije
promijeniti i stare godine, jer službeni podaci stižu ovjereni i godinu do
dvije kasnije. Nenamjerni povratak na stariju inačicu primatelj odbija.
Niz koji paket nosi (isti izvor, veličina i vrsta) ugradnja zamjenjuje
cijeli, zajedno s ispravljenim nizom i nizom kvarova te skupine, i kad ga
je primatelj sam sagradio. Nizovi koje paket ne nosi ostaju. Iznimka je
niz koji je primatelj dobio paketom, a poslije ga je globalni
administrator negdje u mreži namjerno maknuo. Popis takvih micanja putuje
s paketima od računala do računala. Od nizova koje paket ne nosi uvijek
ostaje niz koji je primatelj sam sagradio i niz iz paketa koji je nastao
više od deset minuta poslije micanja. Pregled
paketa prije ugradnje nabraja nizove koji odlaze.

Računalo koje preuzima izvore svaki dan poslije ponoći uloži završene dane
u arhivu. Ostalim računalima paketi idu najviše jednom tjedno, a odmah kod
velike promjene. Popis očitanja, izvozi i pomoćnik stara javna očitanja
čitaju iz arhive. Zato svako računalo jednom dnevno javno očitanje starije
od 90 dana briše iz svoje baze, ali samo kad ga njegova arhiva drži s istim
vodostajem. Očitanje s bilješkom, procijenjeno ili sumnjivo ostaje u bazi,
jer na njemu je trag čovjeka. Ostaje i sat koji je arhiva izdvojila kao
kvar. Dok traje obrana, ne briše se ništa. Operativna očitanja zatvorene
godine administrator i dalje može uložiti u arhivu i sam.

## Prognoza

Prognozu računa jedno računalo, ono s ulogom „Izdaje prognozu”, svaki sat.
Vrijednost na letvi za sat koji dolazi računa se iz uzvodnih letvi, a
njihova iz letvi još uzvodnije. Koliko daleko unaprijed prognoza seže,
ovisi o tome koliko je taj lanac letvi dug. Dnevna prognoza uzima u obzir i
kišu na slivu. Uz svaku vrijednost ide raspon: program prognozu računa i za
prošle vode iz arhive i mjeri koliko je promašila. Prognoza stiže ostalim
računalima razmjenom, pa je ne računa svako samo. Izdanja starija od 90
dana prorjeđuju se: oko dana obrane, praga ili naglog porasta ostaju sva,
uz nisku vodu jedno svakih 6 sati, a inače jedno na dan.

Prognoza je pomoć stručnoj procjeni. Ne zamjenjuje službene prognoze ni
odluke odgovornih osoba.

## Od nacrta do službenog zapisa

Dokument u goCOP-u prolazi ovaj put:

`nacrt → objava ili ovjera → službeni zapis → trajno čuvanje ili izlučivanje nakon roka`

Nacrt se smije mijenjati i brisati. Objava ili ovjera zaključa sadržaj i
priloge, i od tog trenutka zapis je službeni. Službeni zapis se više ne
otvara za uređivanje. Ispravak nastaje kao novi povezani zapis, a izvorni
ostaje čitljiv i označen kao zamijenjen ili poništen. Arhivska građa čuva se
trajno, a drugi službeni zapisi mogu imati propisani rok čuvanja. Tada se ne
brišu obično, nego zapisanom odlukom.

Tako danas rade akti, ovjereni dnevni listovi, dnevnici COP-a i objavljene
prijave s terena. Pri ovjeri ili objavi nastaje izvornik, konačan PDF ili
sken potpisanog akta. Sprema se jednom, a istu datoteku program prepoznaje
po otisku sadržaja (SHA-256). Razmjenom putuje taj otisak, a sam izvornik
dohvaća računalo koje ga prati. Zajedničko kazalo svih službenih zapisa i pravila roka čuvanja još
nisu napravljeni.

Stanje obrane dionice nitko ne upisuje ručno. Program ga računa iz
ovjerenih akata o stadijima obrane, prema vremenu njihova stupanja na
snagu. Poništen akt ostaje u evidenciji, s razlogom, ali više ne određuje
stanje. Pravila su opisana u dokumentu [Stadiji obrane](stadiji-obrane.md).

## Što još nije gotovo

WEB sync još nije gotov ni zadano uključen. Još nisu napravljeni oznaka
sukoba i starosti podatka, trenutačan opoziv, zajedničko kazalo službenih
zapisa, dogovoreno brisanje starih podataka na svim računalima i
umirovljenje računala. Kojim redom dolaze i zašto, piše u
[planu razvoja](plan-razvoja.md).
