# Popis izmjena

Verzije prate [shemu iz administratorskih uputa](docs/INSTALACIJA.md#8-verzije): alfa `0.0.x` (oznaka `v0.0.1-alfa`), beta
`0.y.x` od `0.1.0` (`v0.1.0-beta`), stabilno `z.y.x` od `1.0.0` (`v1.0.0`).
Alfa traje dok se ne zaokruže funkcionalnosti koje program treba imati.

## 0.0.102-alfa — 2. 1. 2027.

Na grafu uz našu prognozu stoje i mađarska i srpska. Novi model prognoze počinje
računati usporedno s dosadašnjim, a na zaslonu se prognoza zasad ne mijenja.
Popravljeno je više od sto grešaka.

**Prognoza i graf**

- **Tri prognoze na istom grafu.** Naša je plava s rasponom, izmjereno je crno,
  mađarska narančasta, a srpska zelena. Dodirni dan na grafu i ispod njega piše
  što koja služba očekuje. Dodirom na naziv crta se sakrije.
- **Obližnja letva.** Kad služba ne izdaje prognozu za našu letvu, prikaže se ona
  za letvu nasuprot ili malo uzvodno, pomaknuta na naš izmjereni vodostaj. Uz nju
  piše za koju je letvu izdana i da je preračunata. Služi samo za usporedbu.
- **Novi model.** Na računalu koje izdaje prognozu radi skriveno i ništa ne šalje
  drugima. Ako zapne, redovita prognoza izlazi kao i dosad.
- **Kartica „Jača kiša”.** Traka se vidi i za kišu koja tek dolazi, a piše i koliko
  je već palo.
- **Priprema modela.** Dok traje, postavke računa i snijega ne mogu se mijenjati,
  pa izmjena više ne nestane. Izdanje uvijek nastaje iz jednog potpunog modela.
- **Kiša koja kasni.** Napomena kaže otkad podaci kasne. Sati poslije zadnjeg
  preuzimanja više se ne zovu palom kišom.
- **Uzdužni profil.** Letva više ne nestaje zato što joj je uređaj kratko stao.
  Crta „voda zadnjih 30 dana” osvježi se čim se označi kvar ili ispravi očitanje.

**Očitanja i arhiva**

- **Obrisano očitanje.** Više se ne vraća, ni idućim preuzimanjem ni razmjenom.
- **Kvar uređaja.** Vodostaj u kvaru ne ulazi u trenutak prelaska praga ni u zadnje
  mjerenje. Protok izračunat iz njega izlazi iz arhive.
- **Kota vode.** Na letvama bez kote nule piše u m n. J. m. i u izvozu, popisima i
  porukama, a ne u centimetrima.
- **Ručno i uređaj.** Ručno upisan protok više ne skriva vodostaj u istom satu.
  Kad su dva ručna očitanja jako različita, profil uzima ono s kojim se slaže
  ispravan uređaj.
- **Pomak sata.** U noći povratka na zimsko vrijeme čuvaju se oba očitanja između
  2 i 3 sata.
- **Paketi arhive.** Paket više ne može otići nepotpun ni prepisati novija
  očitanja. Letve kojima datoteke treba dopuniti vide se na „Izvori arhive”.
- **Izvori.** Pišu se nazivom, a ne šifrom.

**Dnevnici, prijave i akti**

- **Rad na dva računala.** Izmjene istog upisa, naloga, naslovnice ili dežurstva
  napravljene na dva računala prije razmjene ostaju obje. Uz nacrt prijave vidi se
  i raniji tekst.
- **Ovjereni dnevnik COP-a.** Zapis koji je stigao poslije ovjere nosi oznaku „nije
  u ovjerenom PDF-u”.
- **Redni brojevi.** Dnevnici upozore na ponovljene brojeve i na rupe.
- **Potvrđen list.** Uz nalog promijenjen poslije potvrde piše dan i sat promjene.
- **Akt.** Kad se žig ili sken potpisa ne daju pročitati, akt se ne šalje bez njih.
- **Listovi iz BP 16.** Na njima jasno piše da se ovdje ne mijenjaju i kome se
  javiti.

**Registri i propisi**

- **Dva upisa iste stvari.** Nova naselja, općine, županije i objekti upisani na dva
  računala više se ne miješaju. Uz dionicu upisanu dvaput stoji upozorenje i raniji
  upis.
- **Nasipi istog naziva.** Na popisu se razlikuju po opisu, vodi ili šifri, a
  odabireš ih sam. Novi naziv nasipa prenosi se i na dionice.
- **Propisi.** Prilozi se prepoznaju u izmjenama i pretrazi. Uređivanje čuva tablice
  i prijelome redaka, a prikaz promjena je točniji. Gdje nije siguran, program traži
  provjeru umjesto da pogađa.

**Računi i dužnosti**

- **Opoziv dužnosti je konačan.** Tko je treba ponovno, dobije novu.
- **Zadnja uprava.** Ne može se opozvati dok upravu nema još netko. Vlastiti račun
  ne možeš isključiti.
- **Lozinka i isključen račun.** Ostaju kako su zadnji put upisani i kad izmjene
  stignu krivim redom.
- **Isto ime.** Pri otvaranju računa program upozori ako osoba tog imena već ima
  račun. Kome je dužnost istekla, više nije na popisima ni u potpisu izvoza.

**Razmjena i održavanje**

- **Članstvo računala.** Opoziv vrijedi i kad stigne poslije obnove članstva. U
  popisu članova piše kad je i gdje računalo opozvano, a Stanje razmjene upozori kad
  ga treba ponovno primiti.
- **Isto ime dvaju računala.** Ime zadržava ono koje je primljeno ključem mreže.
- **Sat koji kasni.** Stanje razmjene javi kad zbog sata novi upisi ne stižu drugima
  i kaže što učiniti.
- **Sažmi povijest.** Ne zaustavlja druge upise i ne može obrisati zapis koji upravo
  stiže.
- **Nečitljivi podaci.** Kad se popis pročita samo dopola, program to kaže i ne
  briše ništa po nepotpunom popisu. Oštećena slika ili PDF ponovno se zatraži.
- **Poruke.** Kažu što nije uspjelo i što možeš učiniti. Tehnički razlog je u
  dnevniku programa.

**Rad na mobitelu i u pregledniku**

- **Otvaranje stranica.** Traka se vidi odmah, i u Safariju. Kad je veza spora,
  slanje se može prekinuti.
- **Više obrazaca na stranici.** Kad pošalješ jedan, upisano u drugom ostaje.
- **Cijeli zaslon.** Obavijesti i traka otvaranja vide se i na karti preko cijelog
  zaslona. Na srednje širokim zaslonima brojevi u prognozi više ne izlaze iz polja.

**Administratorima**

- **Dužnosti opozvane prije ovog izdanja** ostaju opozvane. Prije nadogradnje ih
  ispiši naredbom `gocop -pregled-opoziva <kopija baze>`.
- **Redoslijed.** Prvo nadogradi računalo koje drži ključ mreže.

## 0.0.101-alfa — 1. 1. 2027.

Isključen račun i nova lozinka vrijede na svim računalima i kad se osoba prijavi
na računalu koje za promjenu još ne zna. Veliko preuzimanje prolazi i sporom
vezom. Kad se satovi računala razlikuju, na oba piše koliko.

- **Prijava i stari podaci računa.** Prijava mijenja samo vrijeme zadnje prijave.
  Isključen račun i nova lozinka ostaju kako su upisani. Pri prvom pokretanju
  program vrati izmjene koje su prije tako nestale. Popis tih računa je u
  Održavanju baze, pod „Računi s vraćenim izmjenama”.
- **Isključen račun.** Ostaje isključen i kad mu istekne ili se opozove uprava, i
  kad se odbije druga promjena istog računa.
- **Promjene prava.** Odluka na računalu s ključem mreže vrijedi jednako na svim
  računalima, bez obzira na red kojim promjene stignu. Na popisu za potvrdu je i
  oduzimanje prava koje je stiglo kasno. Izmjena napravljena na računalu s ključem
  mreže odmah je i na njegovu popisu zadnjih odluka.
- **Zadnji globalni administrator.** Promjena nakon koje mreža ne bi imala
  globalnog administratora ne može se potvrditi. Poruka kaže da prava najprije
  daš još nekome. Dužnost s rokom ne broji se.
- **Dužnosti.** Dužnost vrijedi i kad je obrisan račun koji ju je dodijelio.
- **Različiti satovi.** Kad se satovi dvaju računala razlikuju, na oba piše koji
  ide naprijed i koliko.
- **Ispravak i sat koji ide naprijed.** Ispravak vrijedi i kad je drugom računalu
  sat bio nekoliko minuta naprijed. Ispravci koji se ipak ne vide su u Održavanju
  baze, pod „Ispravci koji se ne vide”. Zapis ondje ispravi ponovno ili označi
  ispravak pregledanim.
- **Zapis s nemogućim datumom.** Ne zaustavlja razmjenu ni druge zapise. Kad se
  da, program mu datum popravi pri pokretanju.
- **Spora veza.** Velika razmjena ne prekida se dok podaci stižu. Razmjena s jednim
  sporim računalom ne zadržava ostala. „Razmijeni” i „Dodaj i preuzmi” rade do 30
  minuta. Za najveće razmjene novo izdanje treba na oba računala.
- **Uparivanje.** Potvrda vrijedi za kod koji vidiš na ekranu. Drugi klik na
  „Nazovi” ne prekida poziv koji traje, a kad poziv ne uspije, piše zašto.
- **Sažimanje povijesti izmjena.** Računi i dužnosti zadržavaju cijelu povijest.
  Broj zapisa koji će se obrisati je točan.
- **Brisanje neispravnih zapisa.** Prije brisanja piše što se gubi i traži se
  potvrda da je sat računala točan. Zapisi kojih se brisanje tiče zatim se sami
  obnove.
- **Brisanje podataka koje računalo više ne prati.** Što je drugo računalo obrisalo
  ostaje obrisano, osim npr. ovjerenog dnevnika koji je obrisalo računalo bez te
  ovjere. Prije brisanja piše koliko zapisa ostaje.
- **Dežurstva u dnevniku COP-a.** Plan dežurstava isti je na svim računalima, bez
  obzira na red kojim zapisi stignu.
- **Uvoz arhive i COP paketa.** Oštećena arhiva se ne uvozi. Kad se podaci mreže
  trenutačno ne daju pročitati, uvoz stane. Poruka kaže je li dio zapisa već
  upisan. Tada istu datoteku uvezi ponovno, pa se upiše i ostatak.
- **Pomoć: Održavanje baze.** Piše što znače ispravci koji se ne vide, računi s
  vraćenim izmjenama i gumb „Obriši neispravne zapise”, i što ondje napraviti.
- **Pomoćnik: stari vodostaji i protoci.** Na pitanje kao „koliki je bio vodostaj u
  lipnju 2013.” pomoćnik sad pročita arhivu po danima ili satima. Kaže i odakle su
  vrijednosti i za koje dane podatka nema.
- **Očitanja: jutarnji vodostaji u Excelu.** Do izvoza sad vodi i ikona Excela na
  Očitanjima.

**Uz nadogradnju:** prvo nadogradi računalo s ključem mreže, a ostala isti dan. Dok sva
nisu na ovom izdanju, ne mijenjaj djelatnike i dužnosti.

Poznato: kad se isti račun promijeni na dva računala prije nego što se razmijene,
vrijedi kasnija izmjena. Zato nakon isključenja računa pokreni razmjenu sa svima,
pa provjeri je li račun i dalje isključen.

## 0.0.100-alfa — 29. 12. 2026.

Jutarnji vodostaji više letava mogu se preuzeti u jednoj Excel tablici. Na akumulacijama
i retencijama vodostaj se upisuje u centimetrima ili u m n. J. m., a kvar mjernog uređaja
može se označiti na svakoj letvi koja se sama očitava.

- **Letve: jutarnji vodostaji u Excelu.** Na stranici Letve odabereš letve i razdoblje, a
  program složi tablicu spremnu za ispis. Letve su Dunav, Drava i Mura, mali vodotoci ili
  mjerodavne letve područja. Razdoblje je zadnjih 30 dana, jedan mjesec ili godina.
- **Očitanja: cm ili m n. J. m.** Na letvi s oznakom „Akumulacija ili retencija” uz polje
  biraš jedinicu, a program odmah pokaže isti vodostaj u drugoj. Tako se može upisati i
  kota vode na letvi koja još nema kotu nule. Upisana kota ostaje ista i kad se kota nule
  poslije ispravi.
- **Kvar mjernog uređaja.** Gumb „Označi kvar uređaja” sad stoji na svakoj letvi čija se
  očitanja preuzimaju, a ne samo na letvama iz prognoze.
- **Prognoze: ručno očitanje.** Uz letvu kojoj je uređaj u kvaru piše da je zadnji broj
  ručno očitanje i od kada kvar traje. Isto piše u Excelu i u odgovorima pomoćnika.
- **Prognoze: odabrani dan.** Odabrani dan u kartici letve ima cijeli okvir i natpis „na
  profilu”. Kad je graf iz novijeg izdanja od kartice, stranica to kaže i nudi osvježavanje.
- **Stranica letve: presjek korita.** Voda je ucrtana po zadnjem dobrom očitanju, a ne po
  uređaju u kvaru.
- **Naslovna: Led na rijekama.** Kartica se pojavi tek kad se hladni dani počnu zbrajati ili
  ih prognoza najavi, a ne zbog jednog dana malo ispod nule.
- **Naslovna: više istih dužnosti.** Tko vodi dva branjena područja, dva ugovora ili dva
  skladišta vidi kartice za svako, s područjem ili ugovorom u naslovu.
- **Dionice.** Letva koju makneš s poddionice ne vraća se kad poddionici promijeniš vodu.
- **Izvješće sektora.** Stranica za dva istodobno spremljena izvješća nalazi otvoren dnevnik
  COP-a.
- **Pomoćnik.** Za stare datume kaže da su očitanja u arhivi, a ne da ih nema. U povijesti
  letve nalazi zadnji vodostaj i kad su iza njega samo temperatura ili kiša. Na uzdužnom
  profilu kaže kad prognoza polazi od uređaja u kvaru.
- **Paket za analizu.** Očitanja koja je COP zapisao nose oznaku „izmjereno”.

**Uz nadogradnju:** kotu vode u m n. J. m., kao vodostaj ili kao prag, ne upisuj dok sva
računala nisu na ovom izdanju. Starije izdanje takvo očitanje pokazuje kao golem vodostaj u
centimetrima, a po takvom pragu ne vidi obranu.

## 0.0.99-alfa — 27. 12. 2026.

Preglednik, gost i analitičar na Naslovnoj sad vide stanje obrane. Prognoze jasnije
kažu što je izmjereno, a Pomoć pokazuje kako izgleda Naslovna za svaku ulogu.

- **Naslovna: stanje obrane.** Pregledniku, gostu i analitičaru pisalo je da stanje
  nije dostupno. Sad vide sve sektore, a preglednik u Događanjima i zapise pojedinih
  sektora.
- **Događanja: roba na terenu.** Uz mjesto više ne piše dvaput „teren”.
- **Naslovna: riječ uz broj.** U zadnjem retku kartice piše „od toga 1 važan”, a ne
  „1 važnih”.
- **Pomoć: Naslovna.** Uz opis kartice stoji slika s označenim dijelovima, a ispod
  popisa uloga slika Naslovne za svaku ulogu. Tekst jasnije kaže tko što vidi.
- **Dnevni listovi: paraf.** Svugdje u programu piše „paraf”, a ne „parafa”.
- **Prognoze: uređaj u kvaru koji čeka i ručno očitanje.** Kartica, oblačić, izvoz i
  pomoćnik navode oba razloga.
- **Prognoze: uređaj koji se oporavio.** Kad mjerni uređaj proradi u satu izdanja,
  kartica više ne piše da prognoza polazi od kvara.
- **Prognoze: očitanje s krivim satom.** Očitanje s vremenom u budućnosti više ne
  pomiče sat izdanja.
- **Prognoze: protok.** Kad se krivulja protoka ne da pročitati, izdanje to kaže u
  napomenama, a prognoza vodostaja izađe kao i inače.
- **Uzdužni profil.** Crta „sada” prekida se na letvi bez dobrog mjerenja.
- **Sažetak u Excelu.** Kad se očitanje poslije izdanja ispravi pa se ne zna raste li
  voda ili pada, piše crtica, a u napomeni od kojeg je broja prognoza krenula.
- **Izvješće sektora.** Nacrt spremljen prije otvaranja dnevnika COP-a pronađe dnevnik
  čim se otvori.

## 0.0.98-alfa — 27. 12. 2026.

Na Karti se opet vide gumbi uz alate za crtanje, pa se crtež može izvesti. U aktu uz
vodostaj piše i datum kad nije od dana s kojeg akt vrijedi. Popis Očitanja otvara se
brže, a Pomoć za crtanje na karti ima slike i animacije.

- **Akti: datum uz vodostaj.** Kad vodostaj u aktu nije od dana s kojeg akt vrijedi, uz
  sat piše i datum, npr. „dana 09.03.2026. u 19:00 sati”. Prije je pisao samo sat.
- **Akti: sken potpisanog nacrta.** Uz polje za sken stoji popis primatelja iz nacrta, da
  se usporedi s papirom. Kad ga netko u međuvremenu ponovno složi, sken se ne prima dok
  popis opet ne pogledaš.
- **Prognoze: kad se nešto ne da pročitati.** Kad se tuđe prognoze, podaci o
  rezervama i kiši, spremljeni način prikaza ili prognoza na grafu letve ne daju
  pročitati, stranica to kaže. Isto piše i u Excelu. Prije je izgledalo da ih nema.
- **Kartica letve u Prognozama.** Kad je u zadnja 24 sata upisana samo procjena,
  piše „samo procjena”. Kad se mjerenja ne daju provjeriti, više ne piše da je
  mjerni uređaj u kvaru. Na mobitelu dulji natpis više ne stišće ime letve.
- **Zašto nema dnevne prognoze.** Napomena običnim riječima kaže što nedostaje, npr.
  mjerenja neke letve ili kiša sliva.
- **Uzdužni profil.** Uz vodostaj na ušću piše i sat kad mjerenje nije iz sata
  izdanja. Ucrtano je i ušće vode kojoj je umjesto imena rijeke upisana šifra.
  Stranica se više ne zaustavi kad su na kraju toka dva ušća.
- **Sažetak u Excelu.** Najviši i najniži vodostaj i stadij gledaju i +6 h i +12 h.
  Uz dosegnuti prag sad piše i vodostaj.
- **Primjena modela letve.** Kad se nova prognoza ne uspije zapisati za ostala
  računala, poruka to kaže. Model ostaje primijenjen.
- **Kiša po slivovima.** Kad nedostaje dan kiše, umjesto 0 mm piše crtica ili „barem”
  i ono što se zna, uz napomenu da kiša nije potpuna. Poznata kiša i dalje diže
  upozorenje.
- **Popis Očitanja.** Stanje mjernih uređaja čita se odjednom za sve letve, pa se popis
  brže otvara. Kad se kvar neke letve ne stigne provjeriti, uz nju to piše, a pri
  sljedećem otvaranju stanje je gotovo.
- **Vode.** Na popisu voda i na stranici vode uz „Ulijeva se u” stoji ime i kad je
  upisana šifra.
- **Izvori arhive.** Na računalu na kojem arhive još nema više ne piše greška.
- **List vodočuvara.** Obrisan nacrt nestaje s popisa i kad brisanje nosi neispravno
  vrijeme. Drukčiji tekst napisan na drugom računalu ostaje.
- **Opće opcije.** Kad se ne daju pročitati, stranica kaže da se tada ne mogu ni
  spremiti i gdje prijaviti grešku.
- **Pomoćnik.** Kaže kad se tuđe prognoze ili kiša izdanja ne daju pročitati.
- **Crtanje na Karti.** U tamnoj temi ikone alata sad se dobro vide, a uključen alat,
  npr. prianjanje, označen je bojom.
- **Crtanje na Karti: gumbi uz alate.** Opet se vide *Završi*, *Makni zadnju točku* i
  *Odustani* uz novu crtu, *Gotovo* uz brisanje vrhova te *GeoJSON* i *KML* uz izvoz.
  Prije su bili odrezani, pa se crtež s Karte nije mogao izvesti. Kad s brisanja
  vrhova prijeđeš na pomicanje, vrhovi se vide odmah. Poruke više nisu ispod ploče.
  Pri generiranju stacionaže oznake km više ne prekrivaju krajeve A i B.
- **Pomoć.** Crtanje na karti ima slike i dvije animacije: kako se crta i ispravlja
  crta i kako se prekine. Uz svaki alat stoji njegova ikona. U Pojmovniku su novi
  pojmovi WGS84, HTRS96/TM, KML, GeoJSON i ENC.

## 0.0.97-alfa — 27. 12. 2026.

Kad dvije osobe istodobno uređuju isto izvješće ili nacrt akta, program to javi i
ne prepiše tuđi rad. Letva maknuta s dionice ostaje maknuta. Na još više mjesta
piše što se nije dalo pročitati, umjesto da izgleda kao da podatka nema.

- **Karta: ostali objekti.** Sifoni, čepovi, propusti, pragovi i pregrade
  isključeni su kad se Karta otvori. Uključiš ih prekidačem „Ostali objekti” u
  ploči Slojevi. Kad takav objekt otvoriš s popisa „Ucrtano” ili ga upravo
  ucrtaš, sloj se uključi sam.
- **Pojmovnik u Pomoći.** Vodostaj, kota nule letve, visinski sustavi TRST i
  HVRS71, HQ krivulja i stadij obrane opisani su točnije. Uz stadije sad piše i
  tko koji proglašava.
- **Vodostaji na Naslovnoj.** „Nijedna letva nije iznad praga.” više ne piše kad u
  zadnja tri dana nema očitanja. Kad ih nema samo dio letava, piše koliko ih je.
- **Paket historijata.** Kad se arhiva ne da pročitati, pregled paketa to kaže i
  nudi novi pokušaj. Prije je pisalo da se ugradnjom ništa ne briše.
- **Historijat letve.** Kad se ispravci, bilješke, popis godina ili sažetak ne daju
  pročitati, iznad tablice piše što nedostaje.
- **Excel historijata.** Dodana je tablica „Ograde uz nizove”, ista kao na stranici.
- **Oznaka kvara uređaja.** Pitanje prije brisanja otvorene oznake kaže kad dio
  očitanja i dalje ostaje pod drugom oznakom.
- **Povijest s HydroViewa.** Kad se neka veličina ne da preuzeti, na kraju piše koja
  i da posao možeš ponoviti. Prije je izgledalo da vrijednosti nema.
- **Nacrt prijave s terena.** Kad brisanje nacrta ne uspije, njegove fotografije
  ostaju.
- **Arhiva vodostaja.** Za oštećenu ili zauzetu arhivu u dnevniku programa piše
  razlog, a ne da je nema. Program dotad radi s onom koju je već otvorio.
- **Čeka tebe.** Tko ima više istih dužnosti, na Naslovnoj vidi posao svih: oba
  ugovora, sva svoja područja i sva svoja skladišta. Uz stavku piše na što se
  odnosi.
- **Inventura.** Nacrt nudi i sredstva koja je drugo računalo po istoj inventuri
  već prebrojalo, pa više ne zapne. Sredstvo obrisano iz kataloga pri zaključenju
  više ne udvostruči zalihu.
- **Ispravak očitanja iz datoteke.** Redak koji ima samo napomenu ili stanje
  objekta više se ne odbija.
- **Izvori.** Uz sate mjernog uređaja u kvaru piše da ne ulaze u račun, a kvačice
  više nema.
- **Nizovi bez datoteke.** Popis se otvori i kad među njima ima ispravljenih
  nizova.
- **Najviši i najniži vodostaj na Prognozama.** Kad stigne nova arhiva, računaju se
  iznova isti dan, a ne tek sutradan.
- **Led.** Temperatura vode iz registra vidi se i kad se arhiva ne da otvoriti.
- **Sati rada agregata.** U očitanje crpne stanice upisuješ sate rada svih
  agregata, a ne samo prva tri. Računalo sa starijim izdanjem sate od četvrtog
  agregata dalje ne prikazuje, ali ih čuva i pokaže kad se nadogradi.
- **Najveći protok.** Program prima protok do 20 000 m³/s. Prije je primao do
  100 000, pa je prošao i broj s nulom viška.
- **Nova letva.** „Dodaj na dionicu” stvarno doda letvu na dionicu, uz njezinu
  vodu, pa je možeš i dalje uređivati.
- **Najviši i najniži vodostaj godine.** Očitanje od 1. siječnja u 0 h više se ne
  broji u staru godinu.
- **Paket arhive koji čeka.** Kad se paket ne da pročitati ili ugraditi, npr. jer je
  disk pun, pločica razmjene kaže što provjeriti. Program pokušava ponovno, bez
  ponovnog pokretanja.
- **Paket arhive i područje letve.** Kad se područje ne da pročitati, paket čeka
  idući krug. Prije ga računala koja prate samo to područje nisu dobila.
- **Kiša s kišomjera u arhivi.** Kad je arhiva noću zauzeta, program pokuša ponovno
  isti dan, a ne tek sutradan.
- **Mapa arhive.** Stari sati se ne gube ni kad je u nazivu mape uglata zagrada.
- **Ovjera akta.** Kad se nacrt promijeni dok ti je stranica otvorena, ovjera stane
  i pokaže nov tekst. Isto vrijedi i kad učitavaš sken.
- **Izvješća dionice i sektora.** Kad isto izvješće u isto vrijeme uređuju dvije
  osobe, drugo spremanje više ne prepiše prvo. Program pokaže u čemu se razlikuju,
  a tvoj unos ostane u obrascu. Ostane i kad je izvješće u međuvremenu predano ili
  obrisano.
- **Letva maknuta s dionice.** Ostaje maknuta i kad njezin redak stoji u Planu.
  Prije se vraćala pri svakom spremanju dionice i pokretanju programa. Letvu koju
  si u registar upisao poslije dionice dodaj gumbom „Dodaj letvu”.
- **Ponovni uvoz ugovora.** Veza lokacije na vodu ili nasip koju je netko već
  postavio ostaje. Pregled pokaže gdje bi uvoz izabrao drukčije.
- **Koordinate područja.** Traženje koordinata mijenja samo koordinate, pa ne
  poništi ono što je netko upisao dok je traženje trajalo.
- **Starija očitanja.** Kad arhiva vodostaja nije otvorena, stranica letve i Excel
  kažu da starija očitanja nedostaju. Dnevnik u tom slučaju ne uzima stariji broj.
  Skupni unos i ispravci iz datoteke i dalje rade za novija očitanja.
- **Održavanje baze.** „Sažmi” odbija krivo upisan broj dana. Prije je tada uzimao
  90 dana.
- **Karta na kartici letve.** U oblačiću uz zadnji vodostaj piše kad je mjerni
  uređaj u kvaru, kad se čeka ručno očitanje ili kad kvar nije provjeren.
- **Promjena u 24 h na Naslovnoj.** Kad je mjerni uređaj u kvaru ili kvar još nije
  provjeren, umjesto porasta ili pada piše razlog. Prije je i vrijednost iz kvara
  ulazila u promjenu.
- **Pomoćnik i kvar uređaja.** Najviši i najniži vodostaj razdoblja računa bez sati u
  kvaru i kaže koliko ih je izostavio. Javlja i česte lažne skokove uređaja.
- **Valovi u historijatu.** Rupa u podacima dulja od tri dana više ne produlji val.
  Trajanje tada ide do zadnjeg mjerenja, uz znak +.
- **Vraćanje ispravka očitanja.** Uz stari broj vrate se i način mjerenja i napomena
  protoka te protok izračunat iz krivulje, ako su još u povijesti izmjena. Prije
  potvrde piše koliko je očitanja netko mijenjao poslije ispravka, jer vraćanje
  poništava i to.
- **Snimke korita iz HIS-2000.** Uvoz izvoza postaje više ne prepiše snimku koja već
  postoji i ne upiše snimku kojoj ne zna visinski sustav. Za svaku kaže zašto.
- **Prognoze kad se baza ne da pročitati.** Kad se ne daju pročitati samo dnevne
  prognoze, stranica i Excel pokazuju satne i kažu što nedostaje. Kad se ne da
  pročitati cijelo izdanje, to piše i možeš pokušati ponovno. Prije je pisalo da
  nijedna prognoza još nije izdana.
- **Ranija prognoza.** Izvozi se i kad se dio izdanja ne da pročitati, a u datoteci
  piše što nedostaje.
- **Stadij uz prognozu.** Boja i stadij prate broj koji piše. Prognoza koja se
  zaokruži na prag ima isti stadij na kartici, u Excelu i u odgovoru pomoćnika.
  Obojena su i polja +6 h i +12 h.
- **Uzdužni profil.** Oblačić pokazuje isti broj kao kartica letve.
- **Izvoz prognoze.** Kad se mjerenja ili arhiva ne daju pročitati, to piše u
  datoteci. Kad se ne daju pročitati izdanja, umjesto prazne datoteke dobiješ poruku.
- **Postavke prognoze.** Kad se spremljeni način prikaza ne da pročitati, stranica to
  kaže i ne dopušta spremanje, da se tvoj izbor ne izgubi.
- **Letva izvan prognoze.** Kartica razlikuje letvu koja čeka ručno očitanje od one
  kojoj je uređaj u kvaru, i kaže kad se to nije dalo provjeriti.
- **Pomoćnik i protok.** Za letvu koja javlja samo protok daje zadnji protok i kaže je
  li izmjeren ili procijenjen. Kad se podatak ne da pročitati, kaže to, a ne da ga
  nema.
- **Pomoćnik i obrana.** Za zadanu dionicu daje povijest obrane i kad dionica
  trenutačno nije u obrani.
- **Strane prognoze.** Mađarska, austrijska i srpska prognoza preuzimaju se svaka u
  svom roku. Kad je jedna stranica spora, ostale više ne ostanu bez podataka.
- **Prognoza koja nije otišla drugima.** Kad se izračunata prognoza ne zapiše za
  razmjenu, satni krug i „Pripremi model” pišu da je ostala na ovom računalu. Prije
  su pisali da je izdana.
- **Kiša po danima.** Na stranici Prognoze › Vrijeme oborina od 23 do 24 sata broji
  se u dan u kojem je pala.
- **Snijeg u Alpama.** Uz sliv s puno snijega piše kad upozorenje na topljenje nije
  provjereno i zašto.
- **Trajanje vala u Excelu.** Uz val koji dodiruje početak ili kraj niza ili dugu rupu
  u podacima stoji znak +, kao i na stranici. I pomoćnik kaže da je trajanje
  najmanje toliko.
- **Premještena letva.** Kad letvu iz Plana premjestiš na drugu poddionicu iste vode,
  zadrži vezu na registar. Ako istodobno dodaš ili obrišeš poddionicu te vode, provjeri
  je li letva i dalje na dionici.
- **Pomoćnik i izmjene.** Programima koji rade s pomoćnikom javlja se koji alat
  mijenja postojeće podatke, pa mogu tražiti potvrdu.
- **Izvoz pitanja za učenje.** Dva pitanja iz iste minute više nemaju istu oznaku.
- **Upis i popis očitanja u Pomoći.** Koraci pokazuju gumbe kakvi su u programu, a
  nazivi polja pisani su kao u obrascu.

## 0.0.96-alfa — 26. 12. 2026.

Kad se neki podaci ne daju pročitati, program to sad kaže, umjesto da pokaže
prazan popis ili nulu. Upisano u obrascima ostaje i kad spremanje ne uspije, a
postojeći podaci više se ne brišu samo zato što se trenutačno nisu dali
pročitati. Kad je mjerni uređaj letve u kvaru, stadij, akt, izvješće i dnevnik
više ne uzimaju njegov broj kao da je dobar.

- **Čeka tebe.** Rukovoditelj branjenog područja i zamjenik na Naslovnoj vide
  nacrte akata koje smiju ovjeriti. „Ništa te ne čeka.” piše samo kad je sve
  pročitano; inače piše što nije.
- **Stadij uz kvar uređaja.** Kad je uređaj označen u kvaru, stadij je iz zadnjeg
  dobrog očitanja u 14 dana, a uz njega piše iz kojeg, npr. „(iz očitanja u
  07:00, 398 cm)”. Kad program sam posumnja u kvar, stadij ostaje, a uz njega
  piše „nije potvrđeno”. Kad se kvar ne da provjeriti, piše „nije provjereno”.
  Tako je na Naslovnoj, u Očitanjima, u Događanjima i u izvješću letve. Kad
  klikneš „Uređaj opet radi”, uređaj opet vrijedi od te minute.
- **Nagli pad u obrani.** Kad uređaj letve u obrani odjednom padne na nisku vodu, a
  to ne potvrdi ni susjedna letva ni ručno očitanje, letva ostaje na Naslovnoj sa
  stadijem prije pada i natpisom „nije potvrđeno”. Prije je s Naslovne nestala.
  Kad je pad stvaran, upiši ručno očitanje.
- **Akt, izvješće i dnevnik uz kvar uređaja.** Broj uređaja u kvaru više se ne
  upisuje sam. U izvješću i dnevniku umjesto njega je crtica s razlogom, a nacrt
  akta ima napomenu da vodostaj provjeriš prije ovjere. Ručno očitanje vrijedi i
  usred kvara, a u istoj minuti ide ispred uređaja.
- **Ovjera uz kvar uređaja.** Kad je uređaj označen u kvaru tek poslije
  sastavljanja nacrta, stranica nacrta to kaže, a ovjera, i ona skenom, traži
  potvrdu. Tako je i kad je krivo očitanje u međuvremenu obrisano. Osoba koja je
  nacrt sastavila može u njemu zamijeniti vodostaj drugim očitanjem ili ga
  upisati. Ostalima piše od koga će zatražiti ispravak.
- **Ručno ide ispred uređaja.** Kad ručno očitanje i uređaj imaju isto vrijeme, a
  ne slažu se, svugdje vrijedi ručno: na Naslovnoj, u Očitanjima, na karti, u aktu
  i u odgovoru Letvice. Prije je vrijedilo ono koje je kasnije upisano.
- **Oznaka kvara s drugog računala.** Kad uređaj označiš u kvaru, ili tu oznaku
  zatvoriš ili obrišeš, drugo računalo to pokaže čim promjena stigne razmjenom.
  Prije je na stranici letve još pet minuta pisalo staro.
- **Raste ili pada.** Kad je uređaj označen u kvaru, a vodostaj se očitava rukom,
  strelica i promjena u 24 h više se ne računaju prema krivom broju s uređaja.
- **Upis bez vodostaja.** Kad upišeš samo temperaturu vode ili led, letva u
  obrani više ne ostane bez stadija.
- **Ispravljen vodostaj ostaje.** Kad preuzetom očitanju promijeniš vodostaj,
  program ga više ne prepiše ni ne obriše kad zastari, pa se prijašnji može
  vratiti.
- **Ispravak po ručnom očitanju.** Ručno očitanje iz vremena kvara više ne mijenja
  ispravak uređaja, a kad krivo ručno obrišeš, nestane i ispravak koji je dalo.
  Letva s umjerenjem više ne čeka ručno očitanje samo zato što se broj s uređaja
  preračunava. Na njezinoj stranici uz okvir o umjerenju sad stoji i upozorenje
  kad se uređaj i ručno očitanje jako razlikuju ili se čeka ručno. Dulja šutnja
  uređaja prepozna se i kad je baš za sat prije nje upisano ručno očitanje.
- **Prognoza uz kvar uređaja.** Oznaka kvara vrijedi do zadnje minute, i kad
  provjera uređaja ne uspije. Kad se oznake ne daju pročitati, prognoza ne uzima
  uređaj te letve i to piše uz izdanje. Ručno očitanje vrijedi i kad je uređaj u
  istom satu u kvaru, a između dva ručna više nema lažnog vala. Uređaj koji na
  vrhu vala odjednom padne na nisku vodu i ondje stane više se ne tumači kao voda
  ispod njegova dosega, pa ga prognoza ne uzima.
- **Arhiva uz kvar uređaja.** Kad očitanje obrišeš ili mu makneš vodostaj, iduće
  noći izađe i iz arhive. Lažni skokovi u nju ne ulaze. Ispravljeni vodostaj u
  spojenom nizu stoji umjesto broja s uređaja, a uvezene službene vrijednosti
  ostaju.
- **Najviši i najniži vodostaj.** Očitanje pod oznakom kvara više nije ni najviše
  ni najniže. Kad se ne daju pročitati, to i piše.
- **Kad se podaci ne daju pročitati.** Naslovna, dnevnici, izvješća, prijave s
  terena, organizacija, teritorij i skladište kažu što nije pročitano. Prazan
  ispis, izvješće ili inventura tada se ne mogu spremiti, a obračun sati ne
  računa tiho sa zadanim blagdanima i koeficijentima. Traka stanja obrane na
  Naslovnoj više ne može pokazati preventivnu obranu usred obrane. Telemetrija,
  Povezanost objekata, Pretplate, Održavanje i Baza ne nude obrasce za dio koji
  nije pročitan.
- **Postavke i registri ostaju sačuvani.** Lozinka e-pošte, postavke karata i
  tema, tok i letve vode, letva i crpna stanica objekta te preuzeta karta bez
  interneta više se ne brišu kad se pri spremanju ne daju pročitati.
- **Pretraga i popisi s našim slovima.** Pretraga nađe „Čvorovo” i kad upišeš
  „čvor”. Nazivi na Č, Ć, Đ, Š i Ž stoje na svojem mjestu u abecedi, a ne iza Z.
- **Više otvorenih kartica.** Program radi i kad ga držiš otvorenog u više od
  šest kartica preglednika.
- **Dnevno izvješće dionice.** Kad promijeniš dan, vodostaji se učitaju za taj
  dan, a prije brisanja upisanog program pita. „Novo izvješće” preuzme dan
  odabran na popisu, a za prijašnji dan i stadij obrane koji je vrijedio tada u
  7 h. Površina se može upisati i s jedinicom, „12 ha”, a kod
  dvosmislenog „1.500” program pita što si mislio.
- **Dnevnik COP-a.** Ne prima zapis za budući dan. Kad ga odbije, upisano ostaje
  u obrascu. Kraj dnevnika ne može biti prije zadnjeg zapisa, a početak poslije
  prvog. Kad je kraj upisan, a netko još dežura, dežurstvo se i dalje može
  predati.
- **Obrana preko Nove godine.** Kad je dnevnik COP-a zaključen 31. 12., a novi
  otvoren 1. 1., akt od 31. 12. i dalje se može ovjeriti. Naslovna pokaže tko
  dežura i kad su otvorena oba dnevnika. Listovi i nalozi iz prosinca ostaju na
  Naslovnoj dok se ne potvrde i zatvore, uz godinu.
- **Izvješće sektora.** Stadij u zaglavlju, na popisu i u Excelu uzima i dionice
  bez upisanog vodotoka.
- **Izvješće o satima.** Na svojem izvješću možeš izabrati razdoblje, a Excel
  uzme isto.
- **Isti obrazac poslan dvaput.** Kad pukne veza pa zapis u dnevniku COP-a, nov
  akt ili nov dnevnik pošalješ ponovno, upiše se jednom, a program otvori ono
  što je već upisano. Ako je to u međuvremenu poništeno, obrisano ili ovjereno,
  to i piše.
- **Ovjeren zapis ostaje.** Iz Događanja se više ne može obrisati zapis koji
  program upravo prikazuje, npr. ovjeren dnevnik COP-a.
- **Napomena iz akta.** Kad se ne uspije upisati u dnevnik održavanja, u njemu
  više ne ostane prazan list. Upisuje se u dnevnik godine u koju pada dan akta,
  a kad takvog nema, to piše uz ovjeru.
- **Inventura na dva računala.** Kad je zaključe oba, a samo jedno vrstu vodi
  prazno i napunjeno, stanje je na oba jednako prebrojanom.
- **Dnevnici A.02 i A.03.** Krivo upisana temperatura, vjetar, tlak ili oborina
  više ne briše staru vrijednost, nego piše koje polje treba ispraviti. Kad
  spremiš naslovnicu prepisanog dnevnika, oznaka da je prepisan ostaje. List se
  ne može otvoriti za dan izvan razdoblja dnevnika.
- **Skupni unos očitanja.** Kad se postojeća očitanja ne daju pročitati,
  program to javi, a zalijepljeni tekst ostaje. Prije su svi retci pisali kao
  novi.
- **Vodočuvari.** Zadatak i bilješka rukovoditelja ne upišu se dvaput kad pukne
  veza. Uz prijavu s terena piše koje fotografije nisu dodane i zašto.
- **Dva ručna očitanja u istoj minuti.** Drugo se spremi kako je upisano, a
  poruka upozori na prvo.
- **Jače oborine.** Kad podaci o kiši nisu stigli ili nema povijesti za
  usporedbu, piše da se jača kiša ne može ocijeniti i za koje slivove. Prije
  je i tada pisalo „Nema jače kiše”.
- **Sažetak prognoze u Excelu.** Kad mađarska prognoza nije stigla, to i
  piše. Prije je pisalo da se slaže s našom.
- **Mali protok.** Na stranici Prognoze, u Sažetku, na grafu, u arhivi letve,
  u izvozu i u izvješću letve protok ispod 10 m³/s piše se s decimalama. Prije
  je na maloj vodi pisalo 0. Izvezena datoteka vraćena bez izmjena ne mijenja
  ništa, ni kad je izvezena starijom verzijom.
- **Stacionaža objekta na dionici.** Upisana vrsta (npr. nkm) ostaje kakva je
  upisana; prije je pri spremanju postala ona iz teksta stacionaže.
- **Pohrana i opcije.** Prazan ili neispravan rok čuvanja fotografija se odbija;
  prije je bez upozorenja postao 180 dana. Kad se opće postavke ne daju
  pročitati, ništa se ne sprema.
- **Poveznice.** Naslovna, Događanja, kartica objekta, unos očitanja, Pretplate
  i Pomoć ne nude poveznice na stranice koje osoba ne smije otvoriti.
- **Uvoz tablica u registre.** Tablice teritorija, organizacije i licenciranih
  firmi prihvaćaju se samo kad odgovaraju izabranoj vrsti. Prije je tablica
  naselja, uz izbor ostavljen na županijama, prepisala županije. Retci bez
  izmjene ne upisuju se ponovno, a poruka kaže koliko ih je.
- **Uvoz SEBA i ARSO.** Datoteka bez temperature uveze vodostaj i napiše da je
  temperatura preskočena; prije je zamijenila vodostaj pa javila grešku. Kad
  uvoz ne može proći, ništa se ne mijenja.
- **Uvoz iz posebnih izvora.** PEGELONLINE, eHYD, GKD, SEBA i godišnjak
  dopunjuju niz koji arhiva već ima. Prije je uvoz kratkog razdoblja izbrisao
  ostatak niza. Na pregledu piše koliko je vrijednosti novih, a koliko
  promijenjenih, a ako izabereš „Zamijeni”, i koliko ih nestaje.
- **Uvoz niza u arhivu.** Isti dan više se ne upisuje dvaput kad jedna tablica
  uz datum piše 0:00, a druga samo datum. Nova vrijednost zamijeni staru i za
  sat koji se u jesen ponavlja.
- **Protok iz krivulje.** U popisu očitanja, na karti, u izvješću letve i u
  odgovorima Letvice protok iz krivulje i procjena više se ne zovu izmjerenim.
- **Ispravak očitanja iz datoteke.** Mijenja samo ono što je pregled pokazao.
  Ako je netko očitanje izmijenio poslije pregleda, redak se preskoči i piše
  koji je; prije bi njegova izmjena bila pregažena.
- **Očitanje koje se ne da pročitati.** Izmjena očitanja i oznaka kvara uređaja
  tada to i kažu; prije je pisalo da očitanje ili oznaka ne postoji.
- **Izmjena očitanja.** Drugi vodostaj, zapornica, stanje crpne stanice i sati
  rada više se ne brišu kad ih objekt danas više nema.
- **Nova letva.** Kad je letva s tom šifrom već upisana, obrazac zadrži upisano
  i ponudi poveznicu na nju.
- **Brisanje letve.** Kad se očitanja letve ne daju prebrojiti, letva se ne može
  obrisati. Prije upozorenje o njima nije ništa reklo.
- **Obrazac dionice.** Objekti branjenog područja dionice opet su prvi u
  izborniku, a uz naselja piše „Općina” i „Grad”. Gumb „Dodaj tekst iz Plana”
  otvara polje za tekst iz Plana i ondje gdje ga još nema.
- **Provjera dionice.** Kilometri se računaju i na nasipu nacrtanom u više
  dijelova.
- **Opis objekta.** Naslovi, podnaslovi i poveznice ostaju ispravni kad obrazac
  prebaciš na „Markdown” i natrag.
- **Otpis u skladištu.** U otpisu se nude i isključene vrste kojih u skladištu
  još ima. Poruke uz praznu inventuru kažu treba li otpis ili inventura na
  današnji dan.
- **Događanja u Excelu.** Izvoz uzima cijelo odabrano razdoblje, a kad je
  skraćen, to piše u podnaslovu. Na stranici bez pogodaka možeš tražiti dalje
  unatrag.
- **Izvozi u Excel i CSV.** Znakovi kopirani iz Worda više ne kvare tablicu,
  telefon zadrži vodeću nulu, a datumi su svugdje napisani isto. Napomena koja
  počinje crticom ili znakom „=” ostaje tekst, i kad tablicu vratiš u program.
  U sažetku prognoze „Danas” je stvarno današnji dan i prije 7 h.
- **Slanje e-pošte.** Gumb ostane zaključan dok slanje traje, pa pismo ne može
  otići dvaput. Veliki privitci preuzimaju se jedan po jedan.
- **Upozorenja DHMZ-a.** Kad upozorenja za danas ili sutra nisu dostupna, to
  piše, umjesto da upozorenja nema.
- **Preuzimanje vodostaja.** Kad ne uspije upit za protok ili temperaturu vode,
  vodostaj se svejedno upiše. Kad je javna stranica jednog sektora nedostupna,
  popis postaja ostaje potpun.
- **Promjena lozinke.** Kad je lozinka u međuvremenu promijenjena na drugom
  mjestu, program kaže da se prijaviš novom, a ne da radiš nov potpisni ključ.
- **Kota nule.** Uz nju piše visinski sustav koji je stvarno upisan.
- **Slike u PDF-u.** Slika s poluprozirnim rubovima više ne potamni.
- **Puni zaslon karte.** Na stranici Karta gumb za puni zaslon radi i u pregledniku
  koji nema svoj puni zaslon, npr. na iPhoneu. Prije se promijenila samo ikona.
- **Mobitel.** Gumb „Karta” na Teritoriju i kartica „Protok” u novom očitanju
  više nisu odrezani.
- **Letvica.** Uz zadnje očitanje kaže i led. Uz prag letve kaže kad je uređaj u
  kvaru i iz kojeg je očitanja prag. U najviši, najniži i zadnji vodostaj
  razdoblja ne ulazi uređaj pod oznakom kvara. Kad skupni upis stane na pola, kaže
  koliko je upisano. Za ključ koji više ne vrijedi piše kako napraviti nov.
- **Graf letve.** Prognoza na grafu ista je kao u tablici i dok letva kasni s
  mjerenjem.
- **Dodaj i preuzmi.** Pravilo na stranici „Što ovo računalo prati” doda se
  odmah, a preuzimanje ide u pozadini. Prije je poslije 45 sekundi pisalo da
  odgovor nije stigao.
- **Popis računala.** U Stanju razmjene vidi se i računalo primljeno na daljinu.
  Ponovno uparivanje ne briše naziv koji je računalo već imalo.
- **List dnevnika.** „Spremi uvjete” mijenja samo ono što je u tom obrascu
  promijenjeno, pa ostaje i ono što je netko drugi u međuvremenu upisao. Kad je
  promijenjeno isto polje, poruka kaže što je prije pisalo.
- **List dnevnika na dva računala.** Kad izvođač potvrdi list na jednom
  računalu, a nadzor na drugom, ostaju obje potvrde, a ostaje i vodostaj upisan
  rukom. Potvrđen list više ne mijenja potvrda koja s trećeg računala stigne
  poslije.
- **Prijave s terena na dva računala.** Kad na jednom računalu upišeš klasu, a na
  drugom rješenje, ostaje oboje, i poslije sažimanja povijesti. Filtar
  „riješene” nađe i prijave riješene u starijem izdanju.
- **Crpne stanice i ustave u Očitanjima.** Kad je zadnje očitanje nepouzdano,
  popis pokaže zadnji pouzdani vodostaj i kad je izmjeren.
- **Obilazak letava.** Kad se ne zna je li letva danas očitana, to uz nju i
  piše, a upisati se i dalje može. Kad se letva trenutačno ne da pročitati,
  program više ne kaže da ne postoji.
- **Prevelika datoteka.** Čim je odabereš, piše kolika smije biti. Prije se pri
  slanju otvorila prazna stranica.
- **„Natrag” poslije slanja.** I kad se na poslani obrazac vratiš više puta,
  pokaže ono što je zadnje poslano. Prije je vratio starije vrijeme, a polje
  „Očitao” ostalo je prazno.
- **Povijest izmjena.** Tako se sad u cijelom programu i Pomoći zove ono što je
  prije bilo „knjiga verzija”, a gumb za sažimanje zove se „Sažmi povijest”.
- **Akt bez obavijesti u dnevniku COP-a.** Kad je obavijest o ovjerenom aktu
  završila u već zaključenom dnevniku, otvoreni dnevnik COP-a to kaže, a gumb
  otvori nov zapis s već upisanim tekstom.
- **Prekid obrane od poplava i leda.** Kad su označene dionice s obje vrste
  obrane, program traži zaseban prekid za svaku i kaže koje su dionice u kojoj.
- **Roba na putu u tablici za Glavni centar.** Ispod tablice stoji zaseban popis
  robe koja je tog dana bila na putu. U zbroj skladišta ne ulazi.
- **Led u CSV tablici očitanja.** Izvoz očitanja letve ima ledenu pojavu i
  postotak leda, a ispravci se čitaju natrag. Starija tablica led ne dira.
- **Županija općine.** Kad općini promijeniš županiju, s njom prijeđu i njezina
  naselja i veze s dionicama.
- **Ikona na Linuxu.** Instalacija na kraju kaže kako se ikona u traci uključuje.
- **Pomoć.** Početno poglavlje je kraće. Piše i zašto prijavu greške treba
  otvoriti na stranici na koju se odnosi, i zašto vrijedi slati greške, prijedloge
  i pitanja. Uz gumbe na karti stoje njihove ikone, a kratka animacija pokazuje
  kako se po karti kreće.

## 0.0.95-alfa — 26. 12. 2026.

Uz svaku letvu na Prognozama sad možeš otvoriti graf, a sam graf je
pregledniji: vrijednost za svaki dan, crta za „sada” i pragovi s nazivom.
Akt o prekidu obrane navodi sve akte koje stavlja izvan snage. Kad na terenu
nestane signala, upisano ostaje sačuvano, a isti obrazac poslan dvaput upiše se
jednom. Uvoz iz tablica više ne briše ono što u tablici ne piše.

- **Graf na Prognozama.** Na kartici letve je gumb „Prikaži graf”, za 7 ili 30
  dana. Možeš otvoriti više letvi odjednom.
- **Pregledniji graf vodostaja i prognoze.** Uz prognozu piše vrijednost za
  svaki dan u 7 h, a zadnje izmjereno označeno je crtom „sada”. Vidi se i
  idući prag obrane, s nazivom i visinom, a „Približi” ga makne kad je daleko
  iznad vode. Uz pokazivač se opet vide crta i točka na grafu, a uz očitanje i
  prognoza za isti sat. Rupa u očitanjima vidi se kao rupa, očitanja uređaja u
  kvaru nisu na grafu, a sati na osi su po našem vremenu.
- **Graf uz popis letvi.** Na računalu se brojevi na grafu i na presjeku korita
  mogu pročitati i kad je letva otvorena uz popis.
- **Jače oborine na Naslovnoj.** Porast letve uz kišu ide do istog vrha koji
  pokazuje stranica Prognoze; dosad je na početku vala znao biti niži i za
  metar. Kad traka pokazuje samo zadnja 24 sata, to uz nju piše. Kad kiša padne
  ispod praga po kojem je dobila oznaku, piše da oznaka ostaje najviše 6 sati.
- **Donja traka na mobitelu.** Natpisima se više ne odreže donji dio slova.
- **Akt o prekidu.** Kad na istim dionicama vrijedi više akata, nacrt navodi sve,
  i akt donesen po drugoj letvi. Za djelomičan prekid piše za koje dionice akt
  prestaje vrijediti. „Prekini” označi samo dionice na kojima obrana još traje.
  Ako se to do ovjere promijeni, program kaže što i traži novi nacrt.
- **Nacrt akta.** Obrazac poslije greške zadrži sve upisano, a bez označene
  dionice nacrt ne nastaje. Novi akt umjesto poništenog nosi iste dionice.
  Ponuda akta o ledu prati traje li ta obrana.
  Kad letva vrijedi za dva područja, a obrazac se vrati s greškom, i na drugom
  području ostaju označeni dijelovi dionica.
- **Špranca akta.** Uvod akta sad glasi „odredbi točke XXII Državnog plana”, jer
  se dijelovi tog plana zovu točke. Uz Glavni provedbeni plan navodi se i
  njegova 2. izmjena iz ožujka 2025., a poveznica na plan opet radi. Ako na dnu
  šprance piše „Zadnje uredio”, spremljeni tekst ostaje kakav je: klikni „Vrati
  zadano” ili ga ispravi sam.
- **Akt u dnevnicima.** Akt stiže i na drugo područje vodočuvara koji radi u dva.
  List otvoren zbog akta više nema tuđe osoblje i strojeve. Kad se akt ne može
  upisati u neki dnevnik ili u već zaključenu knjigu, to piše uz ovjeru.
- **Dnevnik COP-a.** U PDF-u uz zapis piše branjeno područje, a uz poništen tko ga
  je i kada poništio. Poništen zapis ne može se poništiti drugi put.
- **Izvješće sektora na prijelazu godine.** Ulaze i zapisi iz starog dnevnika
  COP-a, i akt ovjeren 31. 12. koji vrijedi od 1. 1.
- **Kad nema signala.** Upisano ostaje u kartici i vraća se u obrazac, uz poruku
  da možda nije spremljeno. Fotografije treba dodati ponovno.
- **Dvaput poslan obrazac.** Očitanje, nova prijava s terena i zahvat u skladištu
  upišu se jednom i kad isti obrazac pošalješ dvaput ili se na njega vratiš
  gumbom „Natrag”. Na vrhu tada piše kad je poslan, uz gumb za prazan obrazac.
  Ako u njemu nešto promijeniš, program pita je li to novi upis. Ista fotografija
  nacrtu se doda samo jednom.
- **Fotografije na slaboj mreži.** Dok se šalju, ponovni pritisak na gumb više ne
  prekida slanje. Ako ne želiš čekati, pritisni „Prekini slanje”.
- **Inventura i zahvat u skladištu.** Upisano se vrati i kad te program odjavi ili
  nestane signala, a redak kojem se stanje u međuvremenu promijenilo označen je
  za ponovno brojanje. Za vreće i box barijere bira se prazno, napunjeno ili
  neispravno, a „osnovno” se više ne nudi.
- **Nova letva.** Pri prvom spremanju ostaju i početak rada, opis vodokaza,
  povijest i telemetrija.
- **Izmjena letve.** Kad letvu uređuješ na računalu na kojem nije upisan račun
  za telemetriju, čitanje s telemetrije ostaje uključeno. Prije ga je svako
  spremanje ugasilo, i na ostalim računalima.
- **Izmjena očitanja.** Protok, kiša i temperatura ostaju kakvi su upisani. Prije
  ih je svaka izmjena, i samo napomene, zaokružila na jednu decimalu, pa je mali
  protok mogao postati 0.
- **Uvoz iz tablica.** Tablica kojoj nedostaju zadnji stupci ili ima praznu
  ćeliju više ne briše što je već upisano. Kad se postojeći zapisi ne daju
  pročitati, uvoz stane i ne upisuje iste zapise dvaput. Broj retka u poruci
  odgovara retku u Excelu. Naselje se uvozom više ne seli u drugu općinu.
- **Uvoz iz HIS-2000, godišnjaka i vodomjerenja.** Izvozi iste veličine spajaju
  se u jedan niz i ne udvostručuju se. Kad se dva izvoza razlikuju ili su s
  dvije postaje, uvoz za taj niz stane i kaže koje su to datoteke. Od dva
  izvoza krivulja protoka vrijedi noviji. Vrijeme se čita i kad ga Excel napiše
  drukčije. Na kraju piše što je s kojom datotekom.
- **Uvoz niza iz Excela.** Vrijednost u ponoć ostaje na svom satu i više ne
  istisne neku drugu, a dnevna ostaje na svom danu. U pregledu piše čitaju li se
  dnevne ili satne vrijednosti.
- **Preuzimanje vodostaja.** U detaljima postupka uz letvu piše koliko je
  vrijednosti odbačeno i koliko ih čeka, umjesto „ništa novo”.
- **Prelazak praga.** Uz obranu piše kad je prag prijeđen u tom valu, a ne u
  nekom ranijem.
- **Izvoz očitanja u CSV** ima kakvoću i ispravak, a kvarom se zove samo ono
  što je uređaj javio u kvaru.
- **Uvoz iz BP 16.** Prije upisa pregled pokaže što će se upisati i što neće.
  Upis vodostaja ne kreće dok neki objekt nema letvu. Vodostaj koji je u
  programu obrisan ili odbačen kao kvar ne vraća se, a na potvrđen list
  dnevnika ništa se ne dopisuje. Nemoguć vodostaj ne ulazi, a ostatak zapisa
  se upiše i piše koji je to zapis. Na kraju piše koji je zapis preskočen i
  zašto, i što se u BP 16 promijenilo poslije uvoza. Uvoz možeš prekinuti i
  nastaviti istom naredbom.
- **Uvoz ugovora** istu novu lokaciju više ne otvara dvaput.
- **Tablica vodostaja.** Kad je isti dan upisan dvaput s različitim vodostajem,
  to piše u pregledu prije uvoza.
- **Kišomjer.** Kad prognoze kiše nema ili je nepotpuna, to piše umjesto 0,0 mm.
  Zbrojevi za 24 i 72 sata isti su kao na Prognozama. Kad jedna postaja ne
  odgovori, ostale se i dalje čitaju.
- **Vrijeme.** Kad DHMZ ne radi, ostaju zadnji dobri podaci i piše od kada su.
  Upozorenja tako vrijede šest sati, a poslije piše da se ne daju pročitati. Na
  dan pomicanja sata piše točan sat mjerenja. Kartica na Naslovnoj više ne čeka
  hidrološki bilten.
- **Prazno mjerenje s austrijskih i njemačkih letvi** više se ne upisuje kao
  0 cm.
- **Letva.** Uz kotu nule piše visinski sustav te letve, a ne uvijek „Trst”.
  Točnost izvora ne zaokružuje se pri spremanju, a koordinate više nemaju 60″.
- **Visinski sustav.** Uz kotu nule objekta i u povijesti kote letve može se
  upisati samo TRST ili HVRS71. Stare oznake ostaju dok ih ne promijeniš.
- **Naslovnica dnevnika.** Kriva koordinata više ne obriše staru, nego dobiješ
  poruku.
- **Dnevnik radova.** Nalog je u roku cijeli zadnji dan, a kasni od idućeg. Kad
  je upisana samo jedna brzina vjetra, u ispisu više nema nule.
- **Vodočuvarski dnevnik.** „Ispiši list” na Naslovnoj opet otvara dnevni list,
  a dosad je javljao da stranice nema. Kad se knjige ili sektori ne daju
  pročitati, to piše umjesto praznog popisa.
- **Obrazac dionice.** Naselja koja si označio ostaju i kad promijeniš općinu
  ili županiju. Kad se letve ili ugroženo područje ne daju pročitati, stranica
  i izvoz to kažu.
- **Ugroženo područje iz Plana.** Naselja se traže u svojoj županiji. Ona
  napisana prije prve županije više ne nestaju, nego su među neriješenima.
  Općina ispred dvotočke više se ne upisuje i kao naselje, a čitaju se i
  naselja u zagradi.
- **Branjeno područje.** Spremanje više ne briše firmu koja ima ugovor.
- **Skladište.** Razlike u otvorenoj inventuri računaju se prema sadašnjem
  stanju i na popisu. Neispravna roba vidi se u Excelu skladišta i u zahvatu, a
  potvrda o robi ima mjesta za sva tri potpisa.
- **Obračun u Excelu.** Napomena navodi i dežurstva koja čekaju potvrdu te
  koeficijent koji je stvarno upisan.
- **Fotografije i PDF prijave.** Oštećena fotografija više ne zaustavlja rad, a
  prozirna podloga postaje bijela, a ne crna. Prijava bez fotografija više ne
  piše da su sve ugrađene.
- **Pisma i akti.** Pismo ne odlazi kad je privitak prazan ili se ne da
  otvoriti, a obrazac se vrati s popisom ostalih privitaka. Adrese s
  navodnicima i zarezom u imenu čitaju se ispravno. Kad se tvoje vlastite mape
  ne daju pročitati, Sandučić to kaže.
- **Upis iz adresara tvrtke.** Uz svakog djelatnika koji nije upisan piše ime i
  pravi razlog.
- **Karta teritorija.** Novi čelnik, telefon i e-adresa vide se odmah, a karta
  se preuzima ponovno samo kad se nešto promijeni.
- **Karta i vode.** Kilometar se na karti upisuje jednako kao drugdje u
  programu. Stranica vode bez opisa više ne tvrdi da je uz nju vezana dionica.
  Voda iz druge ili kasnije poddionice pokazuje svoje dionice i ne može se
  obrisati dok je vezana. Podloga karte sa znakom < ili > u nazivu više ne
  nestaje pri spremanju postavki.
- **PDF s potpisom.** Oštećen potpis u PDF-u više ne ruši stranicu s dokumentom.

## 0.0.94-alfa — 25. 12. 2026.

Upisano se više ne gubi kad spremanje ne uspije: dnevni list, prijava s
terena, inventura i obrasci registara vraćaju se s onim što je u njih već
upisano. Listovi iz prosinca
mogu se predati do 15. siječnja. Kad mađarska stranica ne radi, vodostaji
njezinih letvi stižu iz drugog izvora.

Nadogradi sva računala prije iduće inventure, jer je računalo sa starijim
programom još broji po starom. Novo računalo prvi put pokreni ovim
izdanjem. Ako je na njemu već pokretano starije izdanje, a računalo još
nije upareno, kreni s praznom mapom podataka.

- **Dnevni list koji se ne spremi.** Kad spremanje ili predaja ne uspije,
  npr. zbog krive lozinke ili radnog vremena koje nije upisano, vodočuvar
  dobiva natrag isti obrazac sa svim upisanim i s razlogom. Lozinka se ne
  vraća. Ponovljena predaja otvara list koji je već predan.
- **Listovi i prijave iz prosinca.** Nepredane listove iz prosinca vodočuvar
  može dopuniti i predati do 15. siječnja. Do tada se objavljuju i prijave s
  terena spremljene prošle godine. List za 31. prosinca otvoren prije ponoći
  sprema se i poslije nje. Novi list za prošlu godinu i dalje se ne otvara.
- **Listovi koji čekaju.** Broj na Naslovnoj i popis koji se otvori sad se
  slažu, i kad su listovi iz različitih godina. Listovi iz ranije evidencije
  više se ne broje među one koji čekaju ovjeru. Kad se listovi ne daju
  pročitati, popis to kaže umjesto da bude prazan.
- **Prijava s terena koja se ne može objaviti.** Nacrt to kaže već kad ga
  spremiš, s razlogom, a gumba za objavu nema.
- **Trajanje obrane.** Svugdje se broji po danima u kalendaru, s prvim i
  zadnjim danom. Izvješće letve, Excel i stranice letve i dionice dosad su
  brojili puna 24 sata, pa se njihov broj nije slagao s dnevnikom COP-a.
- **Mađarske letve.** Kad vizugy.hu ne odgovara, vodostaji stižu s
  DanubeHIS-a. Prva se čita letva s najstarijim vodostajem.
- **Letva čija stranica Hrvatskih voda ne radi** dobiva vodostaj s popisa
  postaja svaki sat, a ne jednom na dan. Kad je i taj vodostaj star, uz letvu
  piše od kada je.
- **Mađarska prognoza.** Bez jutrošnjeg vodostaja više nije pomaknuta za dan.
  Kad jedna od dviju tablica, dunavska ili dravska, ne odgovori, zapiše se
  druga.
- **Inventura.** Neispravna roba broji se u svom retku. Kad se stanje
  promijeni nakon spremanja nacrta, inventura se ne zaključuje, nego piše
  koje retke treba ponovno prebrojiti. Roba koja je u međuvremenu stigla više
  se ne otpisuje. Kad istu inventuru zaključe dva računala prije razmjene,
  razlika se upiše jednom i vrijedi kasnije zaključenje. To ne vrijedi ako je
  svatko otvorio svoju inventuru istog skladišta i dana.
- **Katalog sredstava.** „Vodi se prazno i napunjeno” ostaje isključeno kad
  ga isključiš, a dok takve robe ima, program ga ne da isključiti i kaže gdje
  je roba.
- **Novo računalo u mreži** više ne vraća katalog sredstava, blagdane i
  koeficijente obračuna na zadano.
- **Kopija baze prije nadogradnje.** Nedovršena kopija više se ne računa kao
  dobra, a njezin se ostatak briše. Vraćeno starije izdanje pokreće se i kad
  na disku nema mjesta za novu kopiju. I drugo izdanje pokrenuto odmah
  poslije prvog ima svoju kopiju baze.
- **Fotografije s terena.** Kad se rok čuvanja ne da pročitati, program taj
  dan ne briše ništa. Stranice Opcije i Pohrana kažu kad spremljeno nije
  pročitano, da se ne spremi krivo preko dobrog.
- **Paket arhive** koji stigne dok je arhiva zauzeta čeka i ugradi se sam, a
  na Naslovnoj piše koliko ih čeka.
- **Kontakt za pomoć.** Administrator u Administraciji, na stranici Nazivi,
  upisuje kome se korisnici javljaju za pomoć. Kontakt se vidi na stranici
  prijave i na vrhu Pomoći. Dok nije upisan, ondje piše administrator iz
  registra djelatnika.
- **Vremenske prilike.** Kad usluga nema temperaturu, vjetar, tlak ili
  oborinu, na list se više ne upisuje nula. Temperatura od 0 °C na dnevnom
  listu vodočuvara više ne izostane.
- **Traženje koordinata područja.** Naziv mjesta od više riječi više se ne
  skraćuje, a bez interneta poruka je na hrvatskom.
- **Upisano se vraća i u ostale obrasce.** Kad program ne primi zadatak
  vodočuvaru, prijavu s terena, dionicu, objekt, vodu, letvu, sektor,
  područje, firmu, županiju ili općinu, upisano ostane u obrascu, zajedno s
  poddionicama i ostalim retcima. Isto vrijedi kad te program u međuvremenu
  odjavi: poslije prijave ponudi ti da nastaviš. Samo fotografije treba
  dodati ponovno. Tako se vraćaju i tekst nacrta akta, bilješka na dnevnom
  listu i urudžba prijave. Uz vraćeni tekst stoji gumb „Odbaci upisano”.
- **Krivo utipkan broj** u obrascu letve, dionice, objekta, vode, prijave s
  terena, područja, županije, općine i naselja više ne briše staru
  vrijednost. Obrazac se ne pošalje, a poruka kaže koje polje ne valja.
- **Kilometar s točkom.** „rkm 19.1” čita se kao 19,1 km, a ne 191. Za
  „rkm 12.500” obrazac letve, vode i dionice pita misliš li 12,5 ili 12500.
- **Količina s točkom.** U Sredstvima se „4.200” više ne čita kao 4,2:
  program traži da upišeš „4200” ili „4,2”. Roba koja se broji na komade ili
  parove ne prima decimale.
- **Dnevni list bez PDF-a.** Predan ili ovjeren list kojem PDF nije nastao
  ima gumb „Potpiši ponovno”. PDF se dovrši i kad se veza s mobitelom
  prekine.
- **Potpisni ključ koji se ne da pročitati.** List se tada ne predaje i ne
  ovjerava bez potpisa, a ni lozinka se ne mijenja. Program kaže zašto i da
  pokušaš ponovno.
- **Prijava s terena bez fotografije.** Objavljuje se tek kad su na računalu
  sve njezine fotografije, a stranica nacrta kaže koje nedostaju.
- **Slanje akta.** Kad je jedna dodatna adresa krivo upisana, akt se ne
  šalje nikome, a poruka kaže koja adresa ne valja. Poslije probnog slanja
  označeni primatelji i upisane adrese ostaju u obrascu. Kad veza pukne usred
  slanja, poruka odmah poslije slanja kaže za koje se adrese ne zna je li akt
  otišao i da prije ponovnog slanja pitaš primatelja, da akt ne ode dvaput.
  Primateljima s popisa to piše i uz adresu.
- **Nasip na dionici.** Nasip ili objekt bez naziva više ne nestane pri
  spremanju: program stane i pokaže redak. Nasip koji je u registru prešao u
  drugo područje ostaje vezan uz dionicu, a novi, prazan nasip istog naziva
  više se ne upisuje.
- **Oštećen zapis.** Kad se dio letve, vode, dionice, akta, dnevnog lista
  ili prijave ne da pročitati, stranica to kaže i spremanje odbije, da se
  stari sadržaj ne izgubi. Jedna oštećena prijava s terena više ne
  sprječava pokretanje programa. Vodočuvarski dnevnik kaže kad listovi ili
  područja nisu pročitani.
- **Pregled Sredstava** na manjem zaslonu više ne ispisuje jedinicu preko
  naziva vrste. Poruka o uspjehu ili grešci više se ne ponavlja dvaput, u
  Sredstvima, pošti, izvješćima i Administraciji.
- **Dnevni list otvoren na dva mjesta.** Stariji obrazac više ne prepiše
  noviji tekst: program pokaže što je na listu, a upisano ostane u obrascu.
  Tekst koji spremiš dok se objavljuje prijava, bilješka ili akt više se ne
  gubi.
- **Prijava s terena** sprema se odjednom s fotografijama. Kad jedna
  fotografija ne valja, ne sprema se ništa, a upisano ostaje u obrascu. Nacrt
  otvoren u dvije kartice više ne prepiše ono što je spremljeno u drugoj:
  program pokaže što je sada spremljeno, a upisano ostane u obrascu. Kad je
  prijava u međuvremenu objavljena ili obrisana, program to kaže i upisano
  možeš kopirati.
- **Kad zaduženje prestane.** Vodočuvar na Naslovnoj i dalje vidi svoje
  nepredane listove iz vremena zaduženja, a sam ih otvara, dopuni i preda.
- **Vodočuvarski dnevnik** kaže kad se zadaci, popis vodočuvara ili nepredani
  listovi ne daju pročitati, umjesto da izgleda kao da ih nema.
- **Vreće na terenu.** Punjenje i pražnjenje bez odabrane obrane pripiše se
  obrani kojoj su vreće izdane, pa se njihov broj ne udvostruči. Može se
  odabrati i završena obrana dok uz nju na terenu još ima robe. Više robe
  nego što je na mjestu ima ne može se vratiti ni potrošiti.
- **Pošiljka zaprimljena dvaput.** Kad je zaprimljeno više nego što je
  poslano, pošiljka se vidi na stranicama skladišta i Na terenu, s obje
  količine.
- **Potvrda o izdavanju robe** ostaje ista i poslije zaprimanja, a zaprimanje
  piše ispod potpisa.
- **Vremena** u skladištu, dnevnicima, na kartici dionice, u telemetriji i
  postavkama pišu se po našem satu, ljeti i zimi.
- **Privitak iz Sandučića** do 50 MB može se preuzeti i proslijediti. Kad
  proslijeđeno pismo ne ode, privitak koji smeta može se maknuti.
- **Letva i naselje bez klika na „Dodaj”.** Upisani u obrazac dionice ili
  vode, dodaju se pri spremanju. Ako letve nema u registru, program to kaže.
  Letve istog naziva razlikuju se po vodi ili šifri.
- **Obrazac letve i vode.** Nedovršen redak u povijesti ili ekstremima više ne
  nestane bez poruke. Stranica koja se nije učitala do kraja više ne briše
  povratne vodostaje, kote, ograde ni ekstreme.
- **Brojevi u registrima.** Obrazac vode, objekta, dionice i općine pokazuje
  broj točno kako je upisan. Prije bi se zaokružio i pri izmjeni drugog polja.
  Ni dnevnik usluge više ne zaokružuje spremljene vremenske prilike i koordinate.
- **Tko mijenja registre.** Dionice, objekte, letve i popis održavanja
  mijenjaju samo uprava i rukovoditelji, svatko u svom dosegu. Skladištar i
  dežurni operater ih gledaju. Skladište, očitanja i dnevnik vode kao i dosad.
  Upravi područja i sektora sad se otvara i obrazac letve, koji je dosad
  vidio samo rukovoditelj dionice.
- **Poruke poslije spremanja** točno kažu što je spremljeno, npr. kad prijava
  nije upisana na dnevni list ili kad se neka letva ne da vezati na vodu.
- **Promjena lozinke.** Kad ne uspije, potpisni ključ ostaje na dosadašnjoj
  lozinci, a poruka kaže koja lozinka vrijedi.
- **Zvono i kartice letve.** Tko nema Dokumente, više nema zvono Događanja, a
  tko nema Registre, na očitanjima letve više nema Karticu i Historijat.
  Program te stranice ionako nije otvarao.

## 0.0.93-alfa — 24. 12. 2026.

Broj bez mjerenja više ne izgleda kao mjerenje. Kartica Prognoze, alati i
izvoz kažu kad prognoza polazi od broja koji nije izmjeren, a nova oznaka
kvara vrijedi odmah. Na listu dnevnika potvrda i rukom upisani vodostaji
više se ne gube. Dodana je uloga Analitičar.

Sva računala nadogradi isti dan, prvo ono koje izdaje prognozu. List
dnevnika dobiva novo polje koje putuje razmjenom. Računalo sa starijim
programom ga čuva, ali na njemu „Povuci vrijeme i vodostaje” i dalje može
prepisati rukom upisane vodostaje. Zato rukom upisani vodostaji vrijede do
kraja tek kad su sva računala na 0.0.93. Ulogu Analitičar dodijeli tek
tada. Ako su Pravilnik NN 121/2025 i Pravilnik NN 26/2020 već učitani u
Propise, poslije nadogradnje učitaj ih ponovno.

- **Broj bez mjerenja na kartici Prognoze.** Kad letva u zadnja 24 h nema
  mjerenja, kad joj je mjerni uređaj u kvaru ili vrijednosti čekaju ručno
  očitanje, ispod broja od kojeg prognoza polazi piše „nije izmjereno” i
  razlog. Kad prognoza polazi od očitanja uređaja u kvaru, natpis kaže
  „prognoza polazi od … cm, mjerni uređaj je u kvaru”. Uzdužni profil od
  takvog broja više ne računa prag, Sažetak ne računa kretanje, a izvoz u
  Excel te letve navodi u napomeni.
- **Ručno očitanje i uređaj.** Kad se ručno očitanje i mjerni uređaj iz
  istog sata razlikuju više od 150 cm, uz ručno piše „mjerni uređaj javlja
  … cm, ne slaže se s ručnim očitanjem”. Kartica, graf u Excelu i „Zadnje
  mjerenje” u istom satu biraju isto: ručno očitanje ima prednost kad je
  bliže punom satu, kad je uređaj u kvaru ili se od ručnog razlikuje više
  od 150 cm.
- **Nova oznaka kvara vrijedi odmah.** Stranica Prognoze pamtila je do pet
  minuta stari odgovor o kvaru. Sad oznaka stavljena ovdje ili primljena s
  drugog računala, zatvorena ili obrisana vrijedi već pri idućem otvaranju
  stranice, izvoza ili pitanju pomoćniku.
- **Graf u Excelu.** Graf više ne crta sate koje je prognoza izbacila. Na
  njihovu mjestu ostaje rupa, a dva ručna očitanja i dalje spaja crta.
  „Zadnje mjerenje” u izvozu izostavlja kvar, kao i kartica.
- **Kvar koji je već prošao.** Obrazac „Označi kvar uređaja” ima polje „Do
  kada”. Tako se može isključiti i nekoliko krivih sati u prošlosti. Dok
  uređaj ima otvorenu oznaku, ispod nje se može označiti i raniji kvar.
- **Čekanje ručnog očitanja.** Kad je uređaj satima slao samo vrijednosti
  koje program odbaci, to se sad broji kao ispad, pa poslije njega
  vrijednosti čekaju ručno očitanje. Ručno očitanje čeka se najdulje 10
  dana: na letvi koju nitko nije ručno očitao dulje od toga vrijednosti
  ulaze s dosadašnjim ispravkom, a okvir na stranici letve kaže zašto.
  Razlika veća od 150 cm čeka i dalje.
- **Najviši i najniži vodostaj.** Za javne letve krajnosti se čitaju i iz
  arhive, ne samo iz zadnjih dana koje baza drži. Očitanja koja su kvar
  ili čekaju ručno očitanje u njih ne ulaze, a kad se to ne da provjeriti,
  piše „Najviši i najniži vodostaj sad se ne daju provjeriti.” Datum
  krajnosti na kartici letve i na stranici dionice piše se kao i ostali
  datumi u programu, s razmacima. Isti oblik dobila su razdoblja u Excelu
  letve i na stranicama računa prognoze. Vodostaj u „Što stoji u
  podacima” na mobitelu se više ne lomi u dva retka.
- **Arhiva.** Dnevni vodostaji prije 1970. stoje u svom danu. Jutarnje
  očitanje više ne pada u idući dan, a srednjak dana računa se iz sati tog
  dana. Na računalu se to vidi kad se arhiva letve ponovno složi, npr. kad
  stigne idući paket arhive.
- **Protok.** Mali protok više ne pada na nulu. Na kartici letve, u
  popisu letava, na karti, u izvješću i u alatima protok od 10 m³/s piše
  se kao cijeli broj, od 1 do 10 s jednom decimalom, a ispod 1 s dvije.
- **Uzdužni profil.** Voda zadnjih 30 dana sad svaki dan broji jednako, pa
  letva s danima samo jutarnjeg očitanja više ne crta udubinu. Natpis u
  kutu za svaku vodu koja ne stane u crtež kaže je li iznad ili ispod
  njega, a vodu koju letve nemaju ne spominje. Na osi visine i u grafu
  očitanja više ne piše „-0”.
- **Jače oborine.** Kad kiša u sljedeća 72 h prelazi viši prag od boje
  međusliva, kartica to piše u retku međusliva.
- **Dnevnik: potvrda lista.** Povlačenje prilika, spremanje uvjeta i
  potvrda više ne prepisuju potvrdu, osoblje ni list potvrđen na drugom
  računalu. Prilike se ne upisuju na list koji je u međuvremenu potvrđen.
  Napomena nadzora iz akta tada ide na novi list tog dana. Kad vodostaji
  nisu osvježeni, poruka kaže zašto: nema očitanja, na naslovnici nema
  letve ili letve nema u registru. Kad vremenska usluga ne odgovori, list
  to kaže kratko i na hrvatskom, i da pokušaš ponovno za nekoliko minuta.
- **Dnevnik: rukom upisani vodostaji.** Vodostaje upisane ili ispravljene
  rukom program više ne mijenja, ni kad se pritisne „Povuci vrijeme i
  vodostaje”. To vrijedi i za broj koji još nije spremljen: gumb ga
  najprije spremi, pa ostaje i kad se vremenske prilike ne uspiju povući.
  Za nova očitanja isprazni polje Vodostaji i opet pritisni gumb. Obrazac
  otvoren ranije, u kojem je mijenjana samo ekipa, više ne vraća stare
  vodostaje.
- **Dnevnik: nespremljeni uvjeti.** Kad pritisneš „Upiši”, a uvjeti nisu
  spremljeni, program pita treba li ih spremiti zajedno s upisom. Ostali
  gumbi pitaju prije nego što nešto odbace. „Spremi uvjete” više ne briše
  započet upis. Kad spremanje ne uspije ili veza pukne, piše zašto, a ono
  što si upisao ostaje. Broj osoba ili komada mora biti cijeli broj do
  999.999, i kad se isti naziv upiše dvaput. Naziv s dvotočkom ili
  točkom-zarezom, npr. „BAGER: veliki”, više se ne gubi.
- **Uloga Analitičar.** Vidi isto što i Gost i ništa ne upisuje, a smije
  preuzeti R skriptu i opis modela s „O prognozi”. Uloga koju računalo ne
  poznaje sad vidi samo ono što i Gost.
- **Naslovna vodočuvara.** Vodočuvar s dužnošću u više branjenih područja
  vidi stanje obrane svakog od njih, a u „Nazovi” uz ime stoji dionica
  tog područja.
- **Akti.** Zaglavlje akta na zaslonu isto je kao u PDF-u.
- **Propisi.** Čitač prepoznaje priloge s rimskim brojem i slovom, pa
  Pravilnik NN 26/2020 dobiva svoje priloge. U Prilogu 3. Pravilnika NN
  121/2025 točke stoje pod pravim podstavkom. PDF propisa ispisuje i tekst
  i tablice priloga. „Ispravi” bez izmjene više ne mijenja brojeve točaka,
  a nabrajanje koje bi promijenio uređuje se u polju. „Pokaži promjene”
  pokazuje i promjene u prilogu, a točke iza tablice stoje iza nje.
  Zamjena, brisanje i dodavanje riječi mijenjaju i tablice. Što program ne
  može promijeniti sam, npr. riječ pisanu velikim slovima, uputa traži da
  se provjeri. Raspored točaka iza tablice u već učitanom propisu mijenja
  se tek kad se propis ponovno učita. U dvanaest propisa na kojima je
  čitač provjeren takvih točaka nema.
- **Letve i poveznice.** Letva uz kotu nule prima samo visinski sustav
  TRST ili HVRS71. Poveznica u opisu objekta vodi samo na web, e-poštu,
  telefon ili stranicu u programu. U historijatu letve oznaka visinskog
  sustava uz staru kotu ostaje kakva je upisana dok je ne promijeniš.
- **Dionica: tekst iz Plana.** Naziv letve ili uputa, pragovi, opis
  poddionice i ugroženo područje prepisani iz Plana mogu se ispraviti u
  obrascu dionice. Letvu iz registra koju ondje upišeš program pri
  spremanju pridruži dionici.
- **Prianjanje na karti.** Isključeno prianjanje sad vrijedi i za
  povučeni vrh, i kad ga isključiš usred uređivanja ili vratiš crtu s
  Ctrl+Z. Nova crta tada se ne spaja s krajem postojeće.
- **Letvica.** Alati kažu kad je mjerni uređaj u kvaru ili čeka ručno
  očitanje, zašto letva nema prognozu i zašto je sat praga baš taj. Broj
  bez mjerenja alati ne daju kao mjerenje. Alat za dio propisa daje i
  rečenicu iza podtočaka.
- **Natpisi.** Umjesto „faza obrane” piše stadij obrane, umjesto „mjerač”
  mjerni uređaj. Način prikaza prognoza mijenja globalni administrator, i
  sad tako i piše. Pregled ispravaka iz datoteke više ne obećava da se
  pamti ime onoga tko je ispravio očitanje.
- **Pomoć.** Ispravljena su četiri mjesta gdje je tvrdila suprotno od
  programa. Opisuje gumb „Povuci vrijeme i vodostaje” i natpis „nije
  izmjereno” na kartici Prognoze. Slike su snimljene s izmišljenim
  podacima.

## 0.0.92-alfa — 20. 12. 2026.

Ručno očitanje koje nije izmjereno ili nije pouzdano sad izlazi i iz
arhive u koju je ušlo prije 0.0.91. Ispravljeno očitanje ulaže se
ponovno, a izvoz za R, led i kišomjeri ručna očitanja sude istim pravilom
kao prognoza.

Baza programa se ne mijenja. Pri prvom pokretanju svako računalo jednom
prepiše vrstu i kvalitetu na letve upisane preko očitanja objekta, a
razmjena to nosi ostalima. Zato prije nadogradnje svakog računala na
pločici razmjene provjeri da je nedavno razmijenilo podatke s ostalima.
Prvo nadogradi računalo koje izdaje prognozu. Ako „Pripremi model” iz
0.0.91 još nisi pokrenuo, pokreni ga dan poslije ove nadogradnje, kad
noćna arhiva već izbaci stara ručna očitanja.

- **Stara ručna očitanja u arhivi.** Procjena, granica letve, nepouzdano,
  sumnjivo i preračunato ručno očitanje koje je administrator uložio prije
  0.0.91 iduće noći izlazi iz arhive. Paket arhive to nosi do ostalih
  računala, pa ni njihova prognoza iz njega ne uči. Stranica letve za
  takav sat piše „ručno očitanje nije izmjereno ili nije pouzdano”.
- **Ispravak ručnog očitanja.** Kad operater pouzdano očitanje iz zadnjih
  12 dana ispravi u procjenu, stara vrijednost iduće noći izlazi iz
  arhive.
- **Letve upisane preko objekta.** Očitanje letve upisano preko očitanja
  objekta, npr. ustave, nije dobivalo vrstu ni kvalitetu, pa je procjena s
  objekta ulazila u račun kao izmjereni vodostaj. Pri prvom pokretanju
  program jednom prepiše vrstu i kvalitetu na te letve. U dnevnik piše
  koliko je letava prepisao i je li neko očitanje preskočio.
- **Ispravljeno očitanje u arhivi.** Uloženo očitanje koje se poslije
  ispravi ulaže se ponovno i u arhivi zamijeni staru vrijednost. Dosad je
  ondje ostajala stara vrijednost, a pospremanje letve je stajalo.
  Ispražnjeno očitanje bez ijedne vrijednosti ostaje u bazi. Oznaku da je
  očitanje uloženo svako računalo vodi samo i više je ne preuzima od
  drugoga.
- **Izvoz za R.** Izmjereni protok uz ručnu procjenu vodostaja ulazi u
  izvoz kao u prognozu, samo u sat bez drugog očitanja. Iz sata u kojem je
  arhiva izdvojila ručno očitanje ispada samo ono, a dojava mjernog
  uređaja ostaje. Kad arhiva nije otvorena, izvoz više ne piše izmjereno
  za sate koji su samo u arhivi.
- **Led i kišomjeri.** Prognoza leda i kišomjer uz letvu više ne uzimaju
  temperaturu i kišu uz sumnjivo ni uz nepouzdano ručno očitanje.
  Temperatura uz ručnu procjenu vodostaja i dalje ulazi.
- **Ulaganje.** Ručno očitanje bez vodostaja s vrstom procjena više ne
  ulaže bilješku procjene uz prazan vodostaj, a temperatura i protok i
  dalje ulaze. Jutarnje ručno očitanje popunjava samo dan bez srednjaka.
- **Pomoć.** Opisuje što se događa kad se uloženo očitanje ispravi.

## 0.0.91-alfa — 20. 12. 2026.

Označena kriva vrijednost više ne ulazi u račun. Operater može označiti
kvar mjernog uređaja, a sati pod oznakom ne ulaze u prognozu, u arhivu ni
u učenje modela. Ručno očitanje s procjenom ili nepouzdanim brojem više ne
ulazi u prognozu ni u arhivu i ne diže stadij obrane.

Baza programa dobiva tablicu za oznake kvara. Oznaka putuje razmjenom.
Računalo na 0.0.90 je čuva, a primijeni je tek kad se nadogradi. Dotad mu
pločica razmjene piše koliko zapisa čeka nadogradnju. Prvo nadogradi
računalo koje izdaje prognozu, a ostala isti dan, jer 0.0.90 i dalje
ispravlja mjerni uređaj i po nepouzdanom ručnom očitanju. Dan poslije
nadogradnje jednom pokreni „Pripremi model” na računalu koje izdaje
prognozu, da nauči nove rezerve za Tikveš i Komárom. Ako ga ne pokreneš,
to napravi tjedna priprema.

- **Oznaka kvara mjernog uređaja.** Na stranici letve je gumb „Označi
  kvar uređaja”. Sati pod oznakom prognoza ne uzima, a prepoznavanje
  kvara iz njih više ne uči koliko letva smije mirovati. Oznaku vide sva
  računala i piše tko ju je stavio.
- **Kvar u arhivi.** Sati pod oznakom i kvar koji je potvrdila susjedna
  letva svake se noći izdvajaju iz arhive, pa prognoza iz njih ne uči.
  Ispravan drugi uređaj iste letve ostaje. Stranica letve piše koliko je
  sati izdvojeno i zašto.
- **Ručna očitanja u računu.** Procjena, nepouzdano očitanje, voda preko
  letve, letva na suhom te sumnjivo i preračunato ručno očitanje više ne
  ulaze u prognozu, u arhivu, u najviši i najniži vodostaj letve ni u
  ispravak mjernog uređaja. Vide se uz sivu značku.
- **Stadij obrane.** Procjena i nepouzdano ručno očitanje više ne dižu
  stadij ni događaj, ni na Naslovnoj ni u aktu. Voda preko letve diže
  stadij i događaj, uz natpis „voda preko letve”, ali ni ona ne ulazi u
  prognozu.
- **Ručna očitanja u arhivi.** Ulaze u arhivu svake noći, ne tek kad ih
  administrator uloži. Ručno očitanje koje je obrisano ili je poslije
  dobilo bilješku procjene iduće noći izlazi iz arhive. Ono što je
  administrator uložio prije ovog izdanja ostaje u arhivi do 0.0.92.
- **Izmjena očitanja.** Obrazac je pri izmjeni gubio odabir „Što ovo
  očitanje jest”. Sad ga sprema. Nepouzdano ručno očitanje više ne
  postavlja ispravak mjernog uređaja.
- **Čekanje na ručno očitanje.** Prognoza ne uzima vrijednosti mjernog
  uređaja dok ispravak po ručnom očitanju nije potvrđen: poslije
  dokazanog ispada, kad zadnje ručno očitanje pokaže novu razliku prema
  uređaju i kad se razlikuju više od 150 cm. Zašto letva čeka, piše na
  stranici letve i u popisu Očitanja.
- **Ispravak poslije ispada.** Kad uređaj poslije ispada proradi s
  drukčijom razlikom prema letvi, novi ispravak vrijedi od kraja ispada,
  najviše deset dana unatrag.
- **Rezerve prognoze.** Dnevni model bez Botova računa Dravu od Terezinog
  Polja do Osijeka s Donjom Dubravom, a bez Osijeka Aljmaš, Vukovar i
  Ilok s Belišćem. Satni lanac bez Osijeka računa Tikveš iz Batine i
  Belišća, a Komárom bez Wildungsmauera iz Nagybajcsa.
- **Napomene prognoze.** Uz letvu u kvaru piše „mjerni uređaj je u kvaru
  od …”, a sat je svugdje u istom obliku, npr. „15. 12. u 15 h”.
- **O prognozi.** Djelatnici mogu preuzeti R skriptu koja iz izdanja.csv
  računa koliko je prognoza točna po dosegu i koliko je promašila vrh
  vala. U izdanja.csv sati u kvaru te sumnjiva i rekonstruirana očitanja
  više nemaju izmjerenu vrijednost.
- **Gašenje programa.** Web pri gašenju prvo prestane primati zahtjeve, a
  započeti imaju pet sekundi da završe.
- **Pomoć.** Opisuje oznaku kvara, čekanje na ručno očitanje, ručna
  očitanja u arhivi i preuzimanje podataka.

## 0.0.90-alfa — 18. 12. 2026.

Kad je mjerni uređaj na Botovu u kvaru, dnevni model Drave više ne
staje i ne računa sa zaglavljenom vrijednošću. Vodostaj Botova procijeni
iz Novog Virja te Donje Dubrave s Goričanom, a pod Napomene piše koliko
je procjena točna. Baza programa se ne mijenja, a „Pripremi model” ne
treba. Prvo nadogradi računalo koje izdaje prognozu. Kvar uređaja svako
računalo prepoznaje samo, pa ga na stranici letve pokazuje tek kad se
nadogradi.

- **Kvar mjernog uređaja.** Uređaj koji danima stoji na istoj
  vrijednosti opet se prepoznaje kao kvar. Prepoznavanje je slabilo jer
  je program pri pokretanju granicu susjedne letve učio i iz samog
  kvara, pa ju je podigao. Sad dugo stajanje na istoj vrijednosti u to
  učenje ne ulazi. Dugi kvar više ne prelazi u „dno mjerila” kad se
  susjedna letva digla samo na početku kvara.
- **Botovo bez mjerenja.** Kad je Botovo dulje bez mjerenja ili mu je
  uređaj u kvaru, dnevni model nije računao ni Botovo ni letve nizvodno
  do Osijeka, jer Botovo nema rezervu. Sad se rupa popuni procjenom iz
  susjednih letava, preko protoka. Ostali ulazi dnevnog modela rade kao
  i dosad.
- **Napomena o procjeni iz susjeda.** Kad prognoza ne uzima očitanja
  letve jer je mjerni uređaj u kvaru, napomena više ne piše „nema
  mjerenja od …”, nego „mjerni uređaj je u kvaru od …”, a za završen
  kvar „mjerni uređaj je bio u kvaru od … do …”. To vrijedi za sve
  letve koje popunjavaju susjedi.
- **Kiša po slivovima.** Na računalu koje izdaje prognozu stupac
  „Očekivano 6 dana” imao je samo crtice. Sad ima brojke, kao i na
  ostalim računalima.
- **Razmjena arhive.** Redak „Odbijeno” na pločici razmjene ostajao je
  do ponovnog pokretanja i kad je računalo poslije samo objavilo noviji
  paket iste letve. Sad tada nestaje.
- **Svježa arhiva.** Niz kojemu datoteka u stablu završava ranije, npr.
  nakon vraćanja stabla iz starije kopije, nije dobivao dane između. Sad
  ih dobije, dok su očitanja u bazi.
- **Pomoć.** Opisuje kvar mjernog uređaja, procjenu ulaza dnevnog modela
  i nestajanje retka „Odbijeno”.

## 0.0.89-alfa — 18. 12. 2026.

Paket letve s drugog računala više ne briše nizove koje ne nosi. Svježa
arhiva sama pravi mapu letvama koje još nemaju povijest, a jedan
pokvaren niz više ne zaustavlja gradnju cijele letve. Mjerni uređaj koji
danima javlja istu vrijednost ostaje prepoznat kao kvar. Baza programa
se ne mijenja. Arhiva vodostaja sama dobiva novu tablicu i stupce kad ih
prvi put zatreba. „Pripremi model” ne treba.

**Nadogradnja ide ovim redom:**

1. Na računalu koje izdaje arhivu, još pod 0.0.88-alfa, otvori
   Administracija → Unos u arhivu i pritisni „Izdaj sve promijenjeno”.
   Pričekaj da sva računala prime pakete i pokazuju „Čeka 0”.
2. To računalo nadogradi prvo, a ostala poslije.
3. Dok sva računala nisu na 0.0.89-alfa, arhivu izdaje samo ono, i nitko
   ne miče nizove.

Računalo vraćeno na 0.0.88-alfa odbija pakete s popisom maknutih nizova.
U dnevniku piše „potpis ne odgovara sadržaju paketa”, a na pločici
„Odbijeno”. Paket nije krivotvoren i ništa se ne gubi: kad se računalo
opet nadogradi, primi ga normalno.

- **Arhiva: paket ne briše tuđe nizove.** Ugradnja paketa letve brisala
  je sve nizove te letve, pa i one koje je računalo samo sagradilo ili
  primilo od drugog računala. Sad briše samo nizove koje paket nosi.
  Niz koji je netko namjerno maknuo ide na popis maknutih u paketu, pa
  nestaje i na drugim računalima. Pregled paketa nabraja što ugradnja
  briše. Računalo s vlastitim nizom letve više ne odbija svaki paket te
  letve, a poruka o objavi imenuje niz koji paketu nedostaje.
- **Arhiva: niz cijeli u kvaru.** Kad popis kvarova pokrije sve retke
  jednog niza, gradnja letve stajala je s greškom svaki put. Sad se svi
  ti retci premjeste u niz kvarova, a letva se sagradi bez njega.
- **Svježa arhiva.** Letva koja ne prolazi zbog svoje datoteke više se
  ne pokušava svaki sat, nego se javi jednim retkom na dan. Letve i
  točke sa živim podacima koje nemaju mapu u stablu dobiju mapu, ali
  samo kad nigdje u mreži nemaju povijest. Poruka o letvama bez mape
  broji letve i točke odvojeno, a točke temperature za led više ne
  ulaze u nju.
- **Kvar mjernog uređaja.** Uređaj koji je dulje stajao na istoj
  vrijednosti prognoza je s vremenom prestala prepoznavati kao kvar
  (Botovo). Sad se val susjedne letve traži i u kraćim razdobljima, pa
  kvar ostaje prepoznat i kad traje danima.
- **Kiša po slivovima.** Tablica na Prognoze → Vrijeme i na stranici
  Slivovi ima stupac „Očekivano 6 dana”. Kad izdanju fali neki dan, piše
  crtica. Kartica kraja ima dio „Uzvodno” s međuslivovima s kojih voda
  dolazi.
- **Naslovna.** Vodostaj upisan na objektu i očitanje iznad praga više
  ne stoje dvaput. Prognoza regije u kartici Vrijeme više nije odrezana.
  Događanja se ne čekaju sporo slaganje Vodostaja.
- **Pomoć, propisi i pomoćnik (MCP).** Pomoć opisuje vodostaj, kišu
  kroz 6 dana i odbijeni paket letve kako stvarno rade. Pretraga Pomoći
  nalazi „uredjaj”, „nula” i padaline. „Vodočuvar” u propisima prvo daje
  članke Zakona o vodama o vodočuvarima, a Pravilnik za led više ne
  stoji ispred Državnog plana. Pomoćnik napominje kad su riječi upita
  propisa razbacane.
- **Provjere i testovi.** Testovi razmjene čekaju da čvor završi
  primljene razmjene i uzmu drugi port kad je prvi zauzet. Testovi
  prolaze i kad se ponove, a provjere na GitHubu rade brže.

## 0.0.88-alfa — 15. 12. 2026.

Akti za dionicu s više dijelova sad kažu na kojem je dijelu problem.
Registar voda više ne mijenja kategoriju vode pri spremanju, a prognoza
u srednjak dana ne uzima sate kad mjerni uređaj ne radi. Paket arhive
s drugog računala više ne briše primljena očitanja. Baza programa se ne
mijenja. Arhiva vodostaja sama dobiva dva stupca kad prvi put ugradi
paket ili sagradi letvu. Razmjena s 0.0.87-alfa ide kao i dosad. Prvo se
nadograđuje računalo koje izdaje prognozu.

- **Akt po dijelovima dionice.** Obavijest i rješenje za dionicu s više
  dijelova nabrajaju odabrane dijelove, svaki u svom retku: obala, voda,
  km i opseg. Obrazac uz takvu dionicu nudi kvačice za dijelove, a
  unaprijed su označeni dijelovi kojima je letva akta mjerodavna. Akt se
  i dalje proglašava za cijelu dionicu. Ovjereni akti se ne mijenjaju.
- **Voda u aktu.** Uvod akta i e-pošta pišu vodu kako je upisana u
  registru voda, s kraticom vrste: „p. Karašica”, a ne „r. Karašica”.
- **Registar voda.** Spremanje izmjene vode više ne mijenja kategoriju:
  kanal I. reda ostaje kanal, a ne postaje „voda I. reda”. Vode kojima se
  kategorija tako već promijenila ovo izdanje ne ispravlja samo. Stranica
  vode pokazuje i letve kojima je na letvi upisan drugi naziv vode, npr.
  nakon preimenovanja. Pod „Štićene dionice” svaka dionica ima cijeli
  raspon s vrstom stacionaže, npr. „kkm 0+000 – 40+976”. Ušće piše
  „→ Drava”, a letva bez pragova u cm na pregledu nosi „bez pragova”.
  Nova voda sprema se bez greške.
- **Prognoza: kvar mjernog uređaja.** Letve kojima dnevni dio daju
  susjedi više ne uzimaju u srednjak dana sate u kojima je mjerni uređaj
  u kvaru, ni kad kvar susjedna letva ne potvrđuje. „Sada” u satu
  izdanja pokazuje mjerenje, osim kad je ono iz kvara.
- **Druga obala.** Kad mjerenje Esztergoma zakasni, prognoza uzima
  Štúrovo s druge obale, kao što Komárom uzima Komárno. Na stranici
  Model prognoze letva s parom ima redak „Druga obala” s razlikom
  između letava.
- **Provjera dionica.** Letve na potocima i kanalima (pkm, kkm, bkm) sad
  se provjeravaju. Kad se letva ne može provjeriti, piše točno što fali.
- **Pomoćnik (MCP) i Letvica.** Letva daje višegodišnji srednji protok za
  mjesec i za godinu. Pretraga propisa gleda i naslove glava, a obveze,
  dužnosti i zadaće uzima kao isto. Događanja se čitaju do kraja.
  Napomena kad nijedna letva nije na samoj vodi sad je jasnija.
- **Arhiva: paket bez gubitka.** Kad uloge prijeđu na računalo sa
  zastarjelom arhivom, njegov paket letve mogao je primateljima obrisati
  razdoblje koje je prethodno računalo već objavilo. Sad se paket prije
  ugradnje usporedi s arhivom. Ako bi nestalo više od dva očitanja
  zaredom, paket se ne ugrađuje, a pločica razmjene piše „Odbijeno” s
  letvom, računalom i danima. Na računalu koje je izdalo takav paket
  treba dopuniti izvorne datoteke. Izdavatelj sam ne objavi paket koji bi
  smanjio niz („Nije objavljeno”).
- **Razmjena.** Pokvaren podatak o karti s drugog računala više ne
  prekida razmjenu.

## 0.0.87-alfa — 14. 12. 2026.

Brzo izdanje zbog Dalja. Kad mjerni uređaj na Dalju ne javlja, prognoza
Dalja više ne stoji iznad Aljmaša i Vukovara, a ni protok mu više nije
veći nego na Vukovaru. Baza se ne mijenja, a razmjena s 0.0.86-alfa ide
kao i dosad. Prvo se nadograđuje računalo koje izdaje prognozu.
„Pripremi model” nije potrebno pokretati.

- **Dalj i druge letve između dvije letve na Dunavu.** Kad mjerni uređaj
  prestane javljati, pa ostane samo jutarnje ručno očitanje, letva je
  pokazivala samo satni lanac, a njezini susjedi lanac i dnevni model
  zajedno. U valu je lanac viši od dnevnog modela, pa je letva na
  uzdužnom profilu stajala iznad oba susjeda kao grba, a protok joj je
  bio prevelik. Sad dnevni dio od susjeda dobiva i bez satnih mjerenja:
  kreće od satnog lanca u satu izdanja. Isto vrijedi za sve takve letve
  Dunava, od Esztergoma do Mohova.
- **Ulazi dnevnog modela.** Obrazac na Računima letvi Wildungsmauer,
  Kienstock i Achleiten nudi samo Wildungsmaueru. Njihov dnevni niz
  počinje tek 2012., pa bi kvačica kod druge letve skratila učenje i
  izbacila poplave 2002. i 2006.
- **Potrošnja resursa.** Globalni administrator stranicu sad otvara i
  izvana, ne samo s računala ili iz lokalne mreže.
- **Propisi.** Isječak pogotka u pretrazi kreće od početka rečenice ili
  stavka, pa se više ne gubi tko što radi.
- **Letvica.** Prvo pročita podatak alatom, pa tek onda odgovara.
  Postupke obrane čita iz Pomoći, a imena zaduženih i propise iz alata.
  Koje su letve najbliže pragu, alat sam poreda i izračuna. Na
  stranicama se Letvica još ne vidi.
- **Pomoćnik (MCP).** Stanje mjernog uređaja prvo kaže šalje li uređaj
  uopće. Letva razdvaja izmjereni i preračunati dio niza. Prognoza kaže
  kad vrh vala nije u dosegu i što je proglašeno. Usporedba s tuđim
  prognozama bez zadane letve uspoređuje skupine letava. Pretraga znanja
  bolje broji riječi iz pitanja i dvoslovne oznake.

## 0.0.86-alfa — 13. 12. 2026.

Prognoza Dunava bolje prati val iz Austrije, a od Mohácsa do Iloka satni
lanac pomaže i 4., 5. i 6. dan, pa vrh vala stiže bliže stvarnom vremenu.
Razmjena je iznutra preuređena, a s 0.0.85-alfa radi kao i dosad. Baza
se ne mijenja. Prvo se nadograđuje računalo koje izdaje prognozu, a na
njemu se nakon nadogradnje jednom pokrene „Pripremi model” (Prognoze →
Postavke). Dok druga računala nisu na 0.0.86-alfa, ona 5. i 6. dan
na Dunavu pokazuju samo dnevni model.

- **Dunav od Mohácsa do Iloka.** Satni lanac dosad je nestajao do 96.
  sata, pa je od 4. dana na zaslonu bio samo dnevni model. Sad se satni
  lanac i dnevni model miješaju do 144. sata. Na jutarnjim izdanjima od
  2000. do 2026. greška 5. i 6. dana manja je za 1–3 cm, a vrh velikog
  vala stiže 7–11 sati točnije. Na Vukovaru i Iloku vrh velikog vala zna
  izaći previsok, u prosjeku 13–15 cm. Uzdužni profil iza 96. sata više
  nema grba.
- **Komárom i Budimpešta.** Wildungsmauer, vrh satnog lanca, dosad je
  držao zadnje mjerenje. Sad prognozu dobiva iz dnevnog modela s kišom i
  snijegom nad gornjim Dunavom, Innom, Traunom i Ennsom, pa Komárom i
  Budimpešta manje kasne za porastom iz Austrije. Budimpešta se pokazuje
  do 144. sata. Kad prognoze kiše nema, vrh drži zadnje mjerenje kao
  prije, a napomena uz izdanje to kaže.
- **Tekst o prognozi.** Stranica Prognoze, Pomoć i izvoz u Excel sad
  kažu da kod velikog vala voda od trećeg dana češće izađe iznad raspona
  nego ispod, i zašto se tuđe prognoze razlikuju od naše.
- **Ranija prognoza.** Na Prognoze → Postavke → Ranija prognoza opet se
  pojavljuje gumb „Čuvaj cijeli dan”. Nije ga bilo od 0.0.76.
- **Letve u razmjeni.** Na računalu koje je ponovno pokrenuto razmjena
  je katkad javljala neprimijenjene verzije jer je padala na šifri letve,
  pa izmjene te letve, njezina očitanja i dionice nisu stizali. Sad nova
  letva odmah dobiva stalnu oznaku. Očitanja obrisane letve koja se
  vratila pod novom oznakom pokretanjem programa prelaze na nju.
- **Pomoćnik (MCP).** Kad podatka nema, na primjer kiše za nepostojeći
  međusliv, alat to kaže i nabroji što postoji, umjesto da javi kvar
  računala. Kiša se može tražiti i imenom rijeke: Drava, Mura ili Dunav.
  Sat izdanja prognoze stoji u prognozi, ne u stanju računala.
- **Razmjena iznutra.** Poruke razmjene na ploči, u uparivanju i u
  e-pošti sad piše goCOP, a pretplate, pravilo čuvanja očitanja, uloge
  računala i kartu u znanju razmjena dobiva od programa. Poruke koje
  idu između računala ostale su iste, bajt po bajt.
- **Letvica.** Program zna pitati jezični model alatima za čitanje, s
  pravima korisnika i bez ijednog alata za upis. Na stranicama se još ne
  vidi.

## 0.0.85-alfa — 11. 12. 2026.

Dnevni model prognoze može učiti i iz duljeg porasta uzvodnih letvi, pa
na Dunavu od Batine do Iloka i na Osijeku manje podcjenjuje vrh velikog
vala. Rukovoditelj branjenog područja sad sam sastavlja akte svog
područja i upisuje u dnevnik COP-a. Model snijega može se ravnati prema
SNOWGRID-u. Baza se ne mijenja, a razmjena s 0.0.84-alfa ide kao i
dosad. Nove postavke prognoze su isključene i uključuju se kroz nacrt,
probu i primjenu. Dok sva računala nisu na 0.0.85-alfa, Račun letve i
postavke prognoze mijenjaj samo na računalu s 0.0.85-alfa: postavka
spremljena na starijem računalu izgubi novu kvačicu. Prvo se nadograđuje
računalo koje preuzima vodostaje i izdaje prognozu.

- **Prognoza velikih valova.** U Računu letve nova kvačica „Uči i iz
  duljeg porasta uzvodnih letvi”. Uz nju dnevni model gleda i koliko je
  voda na letvama narasla od sedmog do trećeg dana unatrag i koliko je
  voda sada visoko na uzvodnim letvama, a ne samo zadnja tri dana. Na
  dvanaest najvećih valova od 2011. greška vrha na Aljmašu, Vukovaru i
  Iloku pada za oko trećinu do pola, a lažnih porasta ima manje. Proba
  pokazuje to u novoj tablici „Veliki valovi”, za model iz nacrta i
  kakav je sada. Kad prognoza kiše ne stigne, model računa bez kiše, ali
  i dalje s porastom. Kad nekoj letvi fali dan od prije tjedan dana,
  prognoza ide bez porasta, a izbor izdanja to kaže. Ispravak po
  uzvodnim letvama ostaje kakav je bio.
- **Drava, vrh satnog lanca.** U Računu letve nova kvačica „Gledaj i vrh
  satnog lanca”: letva prelazi na pravilo za visoku vodu i kad
  predviđeni vrh satnog lanca u 96 h prijeđe granicu, a ne samo kad je
  vodostaj u satu izdanja već iznad nje. Pomaže Osijeku i Belišću.
- **Akti rukovoditelja područja.** Rukovoditelj branjenog područja i
  njegov zamjenik sastavljaju i ovjeravaju obavijest i rješenje za letve
  i dionice svog područja, bez voditelja COP-a. Sastavljaju i akt o
  izvanrednoj obrani, ali njega ovjerava i potpisuje rukovoditelj
  sektora, kojem nacrt stoji u kartici „Čeka tebe”. Zaglavlje akta ovisi
  o tome tko potpisuje, a ne o tome tko je sastavio. Za letvu tuđeg
  područja program odmah kaže da za nju ne možeš sastaviti akt. Ponudu
  akta o ledu na Naslovnoj rukovoditelj područja dobiva za letve svog
  područja.
- **Dnevnik COP-a.** Rukovoditelj područja i zamjenik mogu otvoriti
  dnevnik COP-a sektora. Upisuju samo za svoje područje i poništavaju
  samo svoje zapise, a zaglavlje i kraj dnevnika i dalje mijenja
  voditelj COP-a. Vodočuvar i rukovoditelj dionice također upisuju samo
  za svoje područje. Kad rukovoditelj područja pokuša ovjeriti dnevnik,
  program kaže da ga ovjerava voditelj centra.
- **Stadij obrane u istom trenutku.** Niži stadij s istim „vrijedi” više
  se ne može ovjeriti dok traje viši. Kad dva akta vrijede od istog
  trenutka, odlučuje redoslijed ovjere. Ovjeren akt koji program nije
  uzeo u obzir stranica dionice i stranica akta navode s razlogom,
  umjesto da ga tiho preskoče.
- **Model snijega.** Nova postavka „Poravnaj zalihu prema SNOWGRID-u”
  postavlja zalihu snijega na početku dana na ono što je SNOWGRID
  izmjerio dan prije. Model je dosad u Alpama držao dva do tri puta više
  snijega nego što ga ima, pa je Komárom kod topljenja kasno i previsoko
  dizao vodostaj.
- **Snijeg na oborinskim točkama.** Stranica točke pokazuje snijeg u
  svakom međuslivu koji model čita, i u Bavarskoj i Gornjoj Austriji, a
  ne samo u alpskim slivovima.
- **Pomoć.** Novo poglavlje „Alati pomoćnika (MCP)” opisuje što je MCP i
  sve alate pomoćnika, i one za upis. Uz ključeve za pomoćnika na
  Profilu stoji kratko objašnjenje.
- **Pomoćnik.** Novi alat check_sections uspoređuje km upisane u
  dionicama s crtama na Karti i javlja rupe, preklapanja i letve daleko
  od svoje crte. Ništa ne ispravlja i radi samo na /mcp.
- **Razmjena.** Pravila pretplate čitaju se na jednom mjestu, a
  ponašanje je isto.

## 0.0.84-alfa — 11. 12. 2026.

Pomoćnik na /mcp dobiva alate za upis uz potvrdu i alat koji čita crtu
nasipa, vodotoka ili dionice, a svi su opisani u novom poglavlju
dokumentacije. Letve gornjeg Dunava i letve s DanubeHIS-a uz vodostaj
dobivaju i protok. Postavke modela snijega upisuju se po međuslivu, u
jednu tablicu. Glavna baza dobiva tri stupca u tablici odbačenih
očitanja; program ih doda sam pri pokretanju. Razmjena s 0.0.83-alfa ide
kao i dosad. Prvo se nadograđuje računalo koje preuzima vodostaje i
izdaje prognozu.

- **Protok uz vodostaj.** Hofkirchen i Schwabelweis dobivaju protok s
  PEGELONLINE-a, a Achleiten, Kienstock i Wildungsmauer s eHYD-a, s
  oznakom da ga je služba izračunala iz vodostaja. Austrijski protok
  stiže samo uz zadanu minutu preuzimanja (45.). Letve koje se
  preuzimaju s DanubeHIS-a isto dobivaju protok istog sata. Kad izvor
  protoka ne odgovori, vodostaj stiže kao i prije.
- **Model snijega.** Temperatura topljenja, brzina topljenja i
  gradijent temperature upisuju se po međuslivu, u tablicu „Po
  međuslivu” pod Prognoze → Postavke. Prazno polje znači vrijednost za
  cijeli model, pa se prognoza ne mijenja dok se nove postavke ne
  isprobaju i primijene. Proba postavki uspoređuje zalihu snijega modela
  sa SNOWGRID-om, po visinskom pojasu.
- **Jutarnje izdanje prognoze ostaje.** Nakon 90 dana u bazi prognoza
  uvijek ostaje i naše izdanje iz 7 h, par mađarskoj i srpskoj prognozi
  istog jutra. Tuđe prognoze se ne prorjeđuju.
- **Prognoza.** Izdanje koje krene odmah iza prethodnog više ne ostaje
  bez letvi s dnevnim modelom iz zapisa.
- **Jače oborine.** Kad je kiša na međuslivu tik oko praga, upozorenje
  se više ne gasi i pali iz sata u sat. Razina se spušta tek kad je kiša
  šest izdanja zaredom ispod praga, a dotad kartica piše „sad malo ispod
  praga, prognoza se mijenja”.
- **Led na rijekama.** Kartica piše „Zbroj hladnih dana” i
  „Vjerojatnost: led …, ledostaj …” umjesto golih brojeva.
- **Naslovna.** Upozorenje da na disku ostaje malo mjesta stoji i na
  kartici Sustav, s poveznicom na Prostor na disku.
- **Potpisi.** Kad računalo dobije novi ključ, potpisi dani starim
  ključem i dalje vrijede, na tom i na drugim računalima.
- **Akti.** Kad se akt na jednom računalu poništi, a na drugom mu se
  prije razmjene zamijeni sken, poslije razmjene ostaju obje radnje.
- **Unos u arhivu.** CSV s ćelijama u navodnicima, npr. izvoz s
  DanubeHIS-a, čita se bez ručnog brisanja navodnika. Novi gumb
  „Izgradi letvu iznova” gradi jednu letvu odmah, bez čekanja noćne
  gradnje; smije ga samo globalni administrator.
- **Pomoćnik.** Ključ s uključenim upisom na /mcp dobiva alate za tok
  vode na karti, za ispravak prijepisa dnevnika COP-a, za skupni upis
  ručnih očitanja jedne letve i za ispravak krivo preuzetih očitanja.
  Svaki prvo pokaže prijedlog, a upisuje tek uz potvrdu. Stara vrijednost
  ispravljenog očitanja ostaje zapisana, pa se ispravak može vratiti.
  Novi alat get_geometry čita crtu ili točku nasipa, objekta, letve,
  vodotoka ili dionice; radi samo na /mcp. Letvica i dalje samo čita.
- **Dokumentacija.** Novo poglavlje „Alati pomoćnika (MCP)” objašnjava
  što je MCP, da se program s modelom spaja samo na računalo u istoj
  lokalnoj mreži, kako se na tom računalu izrađuje ključ i što radi
  svaki alat. Test pazi da poglavlje prati alate u programu.
- **Razmjena.** Poruka s previše zapisa odbija se prije nego što potroši
  memoriju, a odbijanje se vidi na obje strane, u dnevniku i na stranici
  Sinkronizacija. Računalo s 0.0.83-alfa takvo odbijanje pokaže kao
  grešku razmjene, bez rušenja. Koraci brisanja kanala preseljeni su iz
  razmjene u goCOP, a pravilo čuvanja povijesti očitanja razmjena sad
  pita kroz jedno sučelje; oboje radi isto kao prije.
- **Linux.** Nadogradnja uz web na drugom portu više ne javlja da čvor
  ne odgovara, a prekinuta kopija baze ne istiskuje dobre kopije.
- **Razvoj.** Novi testovi za osam funkcija bez testa i za stanje
  razmjene kad baza nije dostupna; jedna riječ u Sandučiću sad je na
  „ti”.

## 0.0.83-alfa — 10. 12. 2026.

Malo izdanje s dvije izmjene. Baza se ne mijenja, a razmjena s
0.0.82-alfa ide kao i dosad. Prvo se nadograđuje računalo koje preuzima
vodostaje i izdaje prognozu.

- **Dnevni model na sporijem računalu.** Na sporijem računalu letve s
  dnevnim modelom iz zapisa nisu ulazile u izdanje prognoze. Računanje je
  imalo rok od 20 sekundi, prekidalo se prije kraja i ništa nije naučilo,
  pa je i sljedeće izdanje ostalo bez tih letvi. Sad rok ovisi o tome
  koliko je računanje zadnji put trajalo na tom računalu, a računanje koje
  prijeđe rok završi u pozadini, za iduće izdanje.
- **Ispravak krivih mađarskih protoka.** Protoci mađarskih letvi iznad
  1.000 m³/s koji su se prije 0.0.82-alfa krivo upisali ispravljaju se
  novom naredbom `gocop -ispravi-protoke`. Naredba krivi protok zamijeni
  protokom s DanubeHIS-a za isti sat, a gdje toga nema, briše samo
  protok; vodostaj ostaje kakav jest. Administrator je pokreće jednom, na
  računalu koje preuzima vodostaje, dok program ne radi: prvo bez
  `-upisi`, da vidi koliko će sati ispraviti, a tek onda s `-upisi`.
  Ostala računala ispravak dobiju razmjenom.

## 0.0.82-alfa — 10. 12. 2026.

Nagybajcs dalje od 10. sata više ne stoji ravno, nego se računa iz naše
prognoze Komároma. Protok mađarskih letvi iznad 1.000 m³/s više se ne
upisuje kao 1, strane letve koje sektor prati vide se u tom sektoru, a
dežurni čita napomene prognoze običnim riječima. Glavna baza dobiva jednu
tablicu i jedan stupac; program ih doda sam pri pokretanju. Razmjena s
0.0.81-alfa ide kao i dosad. Računalo s 0.0.81-alfa novi objekt ili nasip
bez upisane vrste stacionaže pokazuje bez nje dok se ne nadogradi. Prvo se
nadograđuje računalo koje preuzima vodostaje i izdaje prognozu.

- **Nagybajcs.** Nagybajcs se računa iz Wildungsmauera, koji nema
  prognozu, pa je dalje od 10. sata stajao na zadnjem mjerenju, i kad su
  Komárom i mađarska prognoza pokazivali val. Sad se od 11. sata računa
  unatrag iz naše prognoze Komároma, uz pet sati putovanja vode, i satna
  prognoza završava pet sati prije Komároma. Na kartici to piše. Na
  starim izdanjima od 48. sata dalje promašaj je manji nego prije i blizu
  mađarske prognoze.
- **Protok mađarskih letvi.** Protok iznad 1.000 m³/s s vizugy.hu
  upisivao se kao 1 m³/s, jer je broj s razmakom između tisućica bio
  odrezan. Sad se čita cijeli, a isto vrijedi za vodostaje iznad 999 cm sa
  shmu.sk i hidmet.gov.rs. Protoci koji su već krivo upisani ostaju dok se
  ne isprave zasebno.
- **Ispravak po ručnom očitanju.** Kad mjerni uređaj više od šest sati ne
  javlja, a zatim proradi s drukčijim odstupanjem, prvo ručno očitanje
  poslije toga odmah postavlja novi ispravak. Dotad okvir na stranici
  letve ima oznaku „čeka potvrdu” i kaže od kada do kada uređaj nije
  javljao. Svako računalo ispad prepoznaje po svojim preuzimanjima.
- **Strane letve u sektoru.** Mađarske i slovačke letve koje sektor prati
  sad su na Očitanjima i na kartici Vodostaji tog sektora. Na kartici su
  prvo letve na dionicama sektora, a zatim letve koje sektor samo prati.
- **Prognoze i profil običnim riječima.** Napomene izdanja, razlozi na
  uzdužnom profilu i okvir o umjerenju na stranici letve pisani su
  riječima službe, bez „nule”, „rupe” i „ulaza”. Značenje i brojke su
  isti; starija izdanja zadržavaju stari tekst.
- **Registri.** Šifra iz naziva više ne gubi slovačka i mađarska slova
  (Váh → vah, Šaľa → sala). Nova letva u istom upisu dobiva vodotok iz
  registra. Spremanje dionice više ne dopisuje vrstu stacionaže objektu i
  nasipu kojima je nitko nije upisao.
- **Pomoćnik.** Ključ pomoćnika u Profilu ima prekidač „upis”, isključen
  dok ga korisnik ne uključi. Samo takav ključ, i samo na /mcp, dobiva
  prvi alat za upis: položaj, stacionažu i vodu letve. Alat prvo pokaže
  „staro → novo”, a upisuje tek uz potvrdu. Letvica u programu ne upisuje
  ništa. Novi alati samo za čitanje daju stanje računala i razmjene,
  prijave s kukca (svakome samo njegove, globalnom administratoru sve),
  stanje mjernog uređaja na letvi, popis onoga što nedostaje u podacima
  sektora, područja ili dionice te dionicu redak po redak, za usporedbu
  s Privitkom 1.
- **Pomoć** opisuje novosti iz 0.0.81-alfa: prag lažnog skoka od 20 cm,
  zadnje mjerenje i izračunati broj na kartici prognoze, ponudu akta o
  obrani od leda i temperaturu vode na stranici Led.
- **Razvoj.** Lokalna provjera koda na Macu zaustavi zapeli test nakon 25
  minuta i ispiše gdje stoji, a provjera na GitHubu više ne pada zbog
  zastarjelog datuma u testu. Odluke više nisu na javnom GitHubu, a README
  i dokumentacija opisuju program kakav je nakon 0.0.81-alfa.

## 0.0.81-alfa — 8. 12. 2026.

Prognoza više ne diže letve nizvodno zbog kvara ili ispada mjernog uređaja
uzvodno, stranica Led pokazuje temperaturu vode, a propis se može izvesti
u PDF. Glavna baza dobiva nekoliko stupaca u prijavama grešaka; program ih
doda sam pri pokretanju. Razmjena s 0.0.80-alfa ide kao i dosad; računalo
sa starijim programom uvršteno pitanje prima i prenosi, ali ne pokazuje da
je uvršteno. Prvo se nadograđuje računalo koje preuzima vodostaje i izdaje
prognozu.

- **Prognoza.** Letva čiji je mjerni uređaj u zadnja 24 sata bio u kvaru
  nije ulaz drugim letvama; letva nizvodno računa se iz rezerve, a izdanje
  piše zašto. Prva očitanja nakon ispada mjernog uređaja ne ulaze u račun
  dok se uređaj ne smiri, a izdanje ih navodi u napomeni. U „sada” stoji
  zadnje mjerenje s vremenom, a broj koji je lanac izračunao za sat izdanja
  stoji uz oznaku „izračunato”, na kartici letve, na uzdužnom profilu i u
  izvozu.
- **Lažni skokovi.** Najmanji prag lažnog skoka je 20 cm u satu umjesto
  50, pa mirne letve Dunava i donje Drave dobiju prag koji im daje arhiva.
  Letve ispod elektrana zadržavaju svoj veći prag. Prag vrijedi pri
  preuzimanju i u prognozi; prava promjena zbog toga katkad kasni sat.
- **Led.** Stranica Led pokazuje zadnju temperaturu vode s izvorom i
  vremenom, a tablica dana ima stupac „Voda” i temperature na dvije
  decimale. Uz dan koji pravila broje kao topao piše koji je to topli dan
  i kad se zbroj vraća na nulu. Kad vodočuvar ili dežurni uz mjerodavnu
  letvu upiše ledostaj ili ledohod, COP sektora na Naslovnoj dobije ponudu
  da sastavi akt o obrani od leda. Obranu i dalje proglašava čovjek.
- **Propisi.** Na stranici propisa je gumb „Izvezi PDF”. PDF nosi stanje
  izabrano na stranici, a promjene samo uz kvačicu „Pokaži promjene”.
  Pomoć opisuje Pravilnik za obranu od leda na Dunavu i vodi na njega.
- **Akti.** Ovjera i slanje dovršavaju se i kad veza s preglednikom pukne.
  Ovjera skenom, brisanje nacrta i poništenje više ne gaze jedno drugo.
  Poništen akt upisuje se u iste dnevnike kao ovjera. Probno pismo koje
  nije stiglo više se ne javlja kao poslano.
- **Dnevnik i Sredstva.** Ovjeren list vodočuvara ne može se ovjeriti
  ponovno, a nacrt se predaje i nakon prestanka dužnosti. Roba se više ne
  vraća ni zaprima dvaput. Uvezen prijepis starog dnevnika COP-a u
  Događanjima je jedan redak.
- **Najčešća pitanja.** Globalni administrator može pitanje poslano kukcem,
  s odgovorom, uvrstiti u Najčešća pitanja i izvesti uvrštena pitanja za
  učenje pomoćnika. U Pomoći se uvrštena pitanja još ne prikazuju.
- **Brisanje starih javnih očitanja.** Kad brisanje zapne, verzije više ne
  ostaju u knjizi. Bilješka koju netko upiše na očitanje koje je drugo
  računalo već obrisalo više se ne gubi.
- **Stari kvarovi.** Nova jednokratna naredba `gocop -ukloni-kvarove
  <datoteka>` ispiše koliko bi očitanja s popisa kvarova otišlo, a uz
  `-upisi` ih ukloni. Sama se ne pokreće.
- **Pomoćnik.** Pregled prognoza i kiša stanu u razgovor bez rezanja, a
  pomoćnik zna Pravilnik za obranu od leda na Dunavu. Poruke razmjene i
  knjige obraćaju se s „ti”. Program se brže pokreće.

## 0.0.80-alfa — 7. 12. 2026.

Ispravci i jasniji natpisi nakon 0.0.79-alfa: protok prati ispravak
vodostaja po ručnom očitanju, prognoza više ne stoji zbog jedne letve bez
podataka, a pomoćnik bolje čita prognozu i očitanja. Baza i razmjena se ne
mijenjaju; razmjena s 0.0.79-alfa ide kao i dosad. Prvo se nadograđuje
računalo koje preuzima vodostaje i izdaje prognozu.

- **Protok po ispravku.** Kad se vodostaj mjernog uređaja ispravi po ručnom
  očitanju, protok iz krivulje računa se iz ispravljenog vodostaja. Kad
  letva ima našu krivulju, njezin protok zamjenjuje protok izvora, a izvorni
  broj ostaje u bilješci. Pločica Protok na stranici letve više ne piše
  „izmjereno” uz protok izračunat iz krivulje.
- **Prognoza.** Letva bez svježih podataka više od 12 sati više ne drži
  izdanje svih letvi na satu svog zadnjeg mjerenja; nakon dva tjedna krug
  prognoze više ne javlja grešku. Najviši i najniži vodostaj iz očitanja ne
  uzimaju očitanja mjernog uređaja u kvaru. Komárom i Budimpešta bez
  dnevnog modela više ne pišu „zajedno”, a crtica u tablici kaže zašto
  prognoze nema.
- **Arhiva.** Isti ulaz uvijek daje isti spoj, do zadnje znamenke. Spoj
  veličine kojoj je maknut jedini niz više ne ostaje. Sat višeg vrha i dan
  krajnosti računaju se po našem vremenu, ne dva sata ranije ljeti. Svježa
  arhiva ne staje zbog letve s greškom i ne odgađa sve letve za sat kad
  naiđe na gradnju kišomjera, nego pričeka da ta letva završi.
- **Održavanje.** Noćno sažimanje baze više ne promaši termin zbog satnog
  kruga. Uz obrisane stare kopije baze brišu se i njihove pomoćne
  datoteke (`-wal`, `-shm`), i one koje su ostale od ranije. Preglednik koji napusti Očitanja prije učitavanja više
  ne ostavlja retke greške u dnevniku.
- **Natpisi.** Mjesto mjerenja svugdje se zove letva. Svugdje piše „stadij
  obrane”, a mirno stanje je „preventivna obrana”. Zapis u dnevniku se
  poništava, ne stornira. Gumbi na dnevnom listu, u dnevniku COP-a i u
  Događanjima kažu što otvaraju ili brišu. Kartica dionice objašnjava
  kratice pragova. Naslovna ima jasnije poveznice i karticu „Čeka tebe”;
  dužnost bez upisanog područja ili sektora dobiva kartice i traku koja kaže
  što fali.
- **Obrazac dionice.** Spremanje više ne upisuje obalu poddionice
  objektima bez obale, pa most ili propust ostaje uz obje obale. Novi
  redak odmah nudi obalu, a gumb „Dodaj objekt ispod” umeće ga ispod
  svojega retka.
- **Pomoćnik.** Alati kažu koliko je staro zadnje očitanje i kasni li,
  promjenu za 24 sata, trend i udaljenost do praga, prag i pojas prognoze,
  prošli vrh, dan riječima, led po zbroju hladnoće i obalu dionice, pa ih
  model ne mora sam računati. Granica upita na `/mcp` broji se po osobi, a
  jedan zahtjev više ne može nositi niz poziva.
- **Pomoć i upute.** Što je novo od 0.0.72, prijelaz praga i skok u
  stepenicama kako ih program sad radi, natpisi u uputama kao u programu.

## 0.0.79-alfa — 4. 12. 2026.

Dnevni poslovi više se ne ponavljaju poslije ponovnog pokretanja, brisanje
starih javnih očitanja više ne dira sat kvara, a program se korisniku
obraća s „ti” i govori „računalo” umjesto „čvor”. Izdanje 0.0.78-alfa nije
instalirano ni na jedno računalo, pa tko nadograđuje s 0.0.77-alfa dobiva i
sve iz 0.0.78-alfa (odjeljak niže). Glavna baza dobiva jednu tablicu koja
ostaje na računalu; program je doda sam pri pokretanju. Razmjena s
0.0.78-alfa i 0.0.77-alfa ide kao i dosad. Prvo se nadograđuje računalo koje
preuzima vodostaje i izdaje prognozu.

Brisanje starih javnih očitanja iz 0.0.78-alfa na računalima počinje s ovim
izdanjem. Prije prvog pokretanja program, kao i uvijek, sam kopira bazu u
mapu `kopije`; tko želi trajnu kopiju stanja prije brisanja, neka tu
datoteku spremi na drugo mjesto, jer program čuva samo tri najnovije.

- **Brisanje starih javnih očitanja.** Desetminutna očitanja u satu u kojem
  je mjerni uređaj bio u kvaru više se ne brišu. Ne brišu se ni kad arhiva
  za taj puni sat ima samo protok ili temperaturu, bez vodostaja. Letva s
  greškom više ne zaustavlja brisanje ostalih letvi, a dnevnik kaže koje
  letve nisu prošle.
- **Dnevni poslovi.** Svježa arhiva, brisanje starih javnih očitanja i
  prepoznavanje dana događaja pamte u bazi kojeg su dana zadnji put radili.
  Poslije ponovnog pokretanja, na kućnom serveru svaku noć u 4:00, isti dan
  ne rade ponovno. Svježa arhiva je dosad svaki dan dvaput gradila sve
  letve, oko 21 minutu.
- **Noćno sažimanje baza.** Radi od 3:00 do 3:25, prije kopije na kućnom
  serveru, i ne kreće dok radi satni krug ili drugi veliki posao. Dosad je
  kretalo u 4:30, pa je upis tih poslova znao pasti jer je baza bila
  zauzeta. Kad je bazu za vrijeme sažimanja netko čitao, dnevnik sad kaže da
  dnevnik promjena (`-wal`) nije skraćen.
- **Prognoza za srpske letve.** Kad se odnos Bezdana, Apatina, Bogojeva ili
  Bačke Palanke jednom nije dao naučiti, letva je ostala bez prognoze do
  kraja dana. Sad se pokuša opet idući sat, uz redak u dnevniku.
- **Ispravak po ručnom očitanju.** Ispravak mjernog uređaja više ne nestaje
  kad novo ručno očitanje nitko ne upiše desetak dana. Okvir ispravka na
  stranici letve kaže i kad zadnje ručno očitanje daje drukčiju razliku.
- **Prava.** Održavanje baze i popis računala u mreži vidi samo globalni
  administrator, a ne svatko s modulom Administracija. Najviše izmjerene
  vodostaje u brojkama Naslovne dobiva samo tko ima Očitanja; kartica
  Vodostaji ostaje i za goste. Dnevnik COP-a ovjerava i zamjenik voditelja
  centra.
- **Karta objekta.** Naziv objekta i km u oblačiću više se ne upisuju kao
  HTML. Naziv sa šiljastim zagradama mogao je tako u tuđem pregledniku
  pokrenuti kod.
- **„Ti” i „računalo”.** Program i Pomoć obraćaju se korisniku s „ti”
  (Odluke (4. 12. 2026.)). Umjesto „čvor” pišu „računalo”, a „program” kad
  je riječ o programu koji radi, npr. „ponovno pokreni program”. „Dnevnik
  čvora” je sad „Dnevnik programa”. PDF novog akta kaže „ključem računala”;
  stari akti se ne mijenjaju i potpis im vrijedi kao i dosad.
- **Propisi.** Popis propisa pokazuje pročišćeni tekst kao i stranica
  propisa, a gumb „Složi stanje” zove se „Složi pročišćeni tekst”.
- **Letvica.** Pretraga znanja vraća prvi pogodak cijeli, a ostale kao
  isječak, pa je odgovor alata oko 2,6 puta kraći. Opisi alata su kraći i
  kažu kad se alat zove. Broj događaja vrijedi za cijelo razdoblje, uz
  branjeno područje dolaze rukovoditelj obrane i zamjenik, a letva, dionica i
  objekt nalaze se i po imenu u padežu. Jedan alat daje sadašnji, najviši i
  najniži vodostaj letve, uz protok. Poruka o grešci alata kaže što dalje.
- **Arhiva.** Pripremljen je manji oblik arhive vodostaja, sa šiframa
  umjesto teksta u svakom retku. Postojeće arhive se ne mijenjaju i rade kao
  dosad; u novi oblik prebacit će ih jedno od sljedećih izdanja.
- **Pokretanje.** Dnevnik pri pokretanju upisuje svaki korak koji traje
  dulje od pola sekunde. Redak „Poslužitelj spreman” više ne piše krivu
  adresu kad je uz `-addr` zadano računalo.
- **Pomoć.** Maknute su stare napomene o izdanjima od 0.0.26 do 0.0.47, a
  poglavlje Arhiva opisuje brisanje starih javnih očitanja.

## 0.0.78-alfa — 4. 12. 2026.

Javna očitanja starija od 90 dana brišu se iz glavne baze kad ih arhiva
drži, svježa arhiva gradi letve i kad je pri prvom pokušaju bila zauzeta, a
Pomoć je dobila slike. Baza se ne mijenja. Razmjena s 0.0.77-alfa ide kao i
dosad. Prije prvog pokretanja program, kao i uvijek, sam kopira bazu u mapu
`kopije`; tko želi trajnu kopiju stanja prije brisanja, neka tu datoteku
spremi na drugo mjesto, jer program čuva samo tri najnovije.

- **Brisanje starih javnih očitanja.** Svako računalo jednom dnevno briše
  iz svoje baze javna očitanja starija od 90 dana, ali samo ona koja njegova
  arhiva drži s istim vodostajem. Popis očitanja, izvozi i pomoćnik ih od
  0.0.77-alfa čitaju iz arhive. Ostaju ručna očitanja, očitanja s bilješkom,
  procijenjena i sumnjiva, te sat koji je arhiva izdvojila kao kvar. Dok
  traje obrana, ne briše se ništa. Prvo brisanje kreće dvadesetak minuta
  nakon pokretanja; ako u to vrijeme svježa arhiva gradi letve, brisanje
  taj put odustane i ponovi se idući sat.
- **Svježa arhiva.** Kad je arhiva pri gradnji bila zauzeta, npr. ugradnjom
  paketa, letve uložene toga dana nisu se gradile do sutra. Sad ih gradi
  idući satni krug, istog dana, a zauzetost javi jednim retkom u dnevniku.
- **Dnevni list vodočuvara.** Nacrt lista pri svakom otvaranju i spremanju
  pokupi vodostaje koje je vodočuvar očitao toga dana. Dosad su do predaje
  ostajali samo oni zatečeni kad je list otvoren. Predan list se ne mijenja.
- **Natpisi.** Opis bilješki „očitan maksimum”, „očitan minimum” i
  „nepouzdano očitanje” više ne obećava ono što program ne radi. Kišomjer i
  Slivovi govore o reanalizi ERA5, a zaprimanje robe o skladištu.
- **Pomoć.** Poglavlja su dobila slike u svijetloj i tamnoj temi: prijava
  greške, Administracija, Djelatnici i odlazak iz službe, stranica dionice,
  pragovi i zabilježeni ekstremi letve, kartica Vodostaji, Sredstva i
  Profil. Sve slike su snimljene na pokaznoj kopiji s izmišljenim podacima i
  sve pokazuju branjeno područje 34; ranije su neke pokazivale BP 16 uz
  Dravu i Dunav.
- **Pomoćnik.** Opis modula Dokumenti sad spominje propise, a alat koji
  kaže tko pita navodi da propise i Pomoć čita svatko prijavljen. Pomoćnik
  je zbog toga znao reći da korisnik ne smije čitati propise.
- **Pokretanje.** U dnevnik pri pokretanju ide redak o tome koliko je
  trajala obnova površine iz knjige i koliko očitanja ima više verzija.
  Služi za mjerenje; ponašanje je isto.
- **Dokumentacija.** `README.md`, `docs/kako-radi.md`, `docs/plan-razvoja.md`
  i `docs/uloge.md` usklađeni su s programom.
- **Testovi.** Krivulje protoka, snimke korita i isječci nizova u testovima
  zamijenjeni su izmišljenima.

## 0.0.77-alfa — 3. 12. 2026.

Mjerni uređaj u kvaru više ne upisuje nemoguć vodostaj i ne kvari prognozu,
stara javna očitanja čitaju se iz arhive, a Pomoć je prepisana u kraće
odlomke. Glavna baza dobiva dvije tablice koje ostaju na računalu; program ih
doda sam pri pokretanju. Razmjena s 0.0.76-alfa ide kao i dosad. Prvo se
nadograđuje računalo koje preuzima vodostaje i izdaje prognozu.

- **Vodostaj iznad granice letve.** Vrijednost s javne stranice, telemetrije
  ili rezervnog izvora koja je više od 100 cm iznad najvišeg zabilježenog
  vodostaja letve ne upisuje se, a ne upisuju se ni skokovi koji do nje vode.
  Kad je najviši prag obrane viši od najvišeg zabilježenog, 100 cm se mjeri
  od praga. Odbačeno se vidi na stranici letve. Letva bez najvišeg
  zabilježenog u centimetrima ima ovu provjeru samo uz upisan prag
  izvanrednog stanja. Nemaju je ni objekti kojima razinu vodi čovjek ili
  elektrana. Ručni upis se ovako ne provjerava.
- **Ispravak po ručnom očitanju.** Program više ne izvodi ispravak iz
  vrijednosti koju je odbacio, a razliku veću od 150 cm između mjernog
  uređaja i ručnog očitanja ne ispravlja. Očitanja koja su prije ovog izdanja
  upisana uz preveliki ispravak treba obrisati rukom.
- **Prognoze uz kvar mjernog uređaja.** Dok je mjerni uređaj letve u kvaru,
  kartica više ne pokazuje porast od nekoliko metara u danima koje letvi daju
  susjedi, a jutarnja točka i mjerilo uzdužnog profila ne uzimaju očitanja iz
  kvara. Ručno očitanje unutar pola sata od 7 h ima prednost pred automatskim.
- **Stara javna očitanja iz arhive.** Popis očitanja letve, izvozi i
  pomoćnik znaju javna očitanja pročitati iz arhive vodostaja, uz vodostaj
  ispravljen po ručnom očitanju kakav je bio u bazi. Svježa arhiva zato uz
  izvorni niz ulaže i ispravljeni, a svaku letvu jednom uloži od početka
  njezine povijesti u bazi, pa prvo ulaganje nakon nadogradnje traje dulje.
  Brisanje javnih očitanja starijih od 90 dana iz baze u ovom je izdanju
  isključeno; uključit će ga sljedeće, kad sva računala budu čitala iz arhive.
- **Prijelaz praga nakon proglašenja.** Kad je obrana proglašena dok je voda
  još bila ispod praga, kartica dionice sad zabilježi prijelaz čim ga
  očitanja pokažu. Dosad je i dalje pisalo da vodostaj nije prešao prag.
- **Arhiva.** Datoteka krivulja koja ispod zaglavlja ima samo prazne retke
  više ne briše krivulje letve; gradnja stane s porukom.
- **Pomoćnik.** Alati za propise spojeni u 0.0.76-alfa nisu bili na popisu
  alata, pa ih pomoćnik nije mogao koristiti. Sad jesu.
- **Propisi.** Mjesto objave upisano s točkom na kraju više ne završava s dvije
  točke.
- **Pomoć.** Profil, Kako se program koristi, Karta, Administracija,
  Djelatnici, Prognoze, Dionice, Letve, Arhiva, Slivovi, Registri, Naslovna,
  Očitanja, Sredstva, Sandučić i Potpisi imaju kraće odlomke i više
  podnaslova. Usput je tekst usklađen s onim što program stvarno radi.
- **Razmjena.** Priprema za izdvajanje razmjene u zaseban paket: poruke pri
  pokretanju i pravilo za ime računala sad piše program. Tekstovi su isti i
  korisnik ne vidi promjenu.

## 0.0.76-alfa — 3. 12. 2026.

Prorjeđivanje starih izdanja prognoze i noćno sažimanje baza, nova stranica
Potrošnja resursa, brže pokretanje, manji PDF-ovi, precrtana obrisana očitanja
u Događanjima i pomoćnik koji čita propise. Glavna baza dobiva dvije tablice, a
baza prognoza dvije; program ih doda sam pri pokretanju. Razmjena s
0.0.75-alfa ide kao i dosad. Dan označen da se čuva 0.0.75-alfa sprema i
prosljeđuje, a primijeni ga tek nakon nadogradnje.

- **Stara izdanja prognoze.** Program svaki dan zapiše dane događaja: obranu
  na dionici, ovjerene akte, vodu na pragu, prognozu praga (i kad se nije
  ostvarila) i nagli porast. Izdanja starija od 90 dana zatim se prorjeđuju:
  oko dana događaja ostaju sva, uz nisku vodu jedno svakih 6 sati, a inače
  jedno na dan. Prvo brisanje bit će oko 20. 12. Ne radi dok traje obrana ni
  na računalu bez arhive vodostaja.
- **Čuvaj cijeli dan.** U Ranijoj prognozi dežurni, voditelj centra i uprava
  sektora mogu označiti dan s razlogom, pa ostaju sva njegova izdanja. Oznaka
  stiže na sva računala. Već prorijeđen dan ne može se vratiti.
- **Sažimanje baza.** Glavna baza i baza prognoza same se sažmu noću, između
  4:30 i 4:55 i ne subotom, kad je barem četvrtina baze prazna, a baza veća od
  100 MB. Ne radi dok traje obrana ni kad na disku nema dovoljno mjesta. Prvo
  sažimanje očekuje se mjesec dana nakon što prorjeđivanje krene.
- **Manji PDF-ovi.** PDF nosi samo slova koja koristi. Akt od jedne stranice
  pao je sa 150 na 33 kB.
- **Potrošnja resursa.** Nova stranica u Administraciji pokazuje procesor,
  memoriju, poslove u pozadini i disk, uz osvježavanje svakih 5 sekundi. Vidi
  je samo globalni administrator, na ovom računalu ili iz lokalne mreže. Gumb
  „Snimi 30 s” sprema snimku za programere.
- **Brže pokretanje.** Provjera stare početne lozinke pamti ishod na disku.
  Na velikoj bazi pokretanje je trošilo oko 30 sekundi procesora, a sad oko
  jedne. Prvo pokretanje nakon nadogradnje još traje kao prije. Račun koji
  stara lozinka otvara i dalje se ne prijavljuje.
- **Obrisano očitanje u Događanjima.** Očitanje iznad praga koje je poslije
  obrisano ostaje precrtano, s kad i tko ga je obrisao, i na kartici na
  Naslovnoj i u izvozu u Excel. Pomoćnik ga više ne navodi kao obranu.
- **Vodočuvarski dnevnik.** Kartica Zadaci rukovoditelja više ne izostavlja
  stari otvoreni zadatak kad vodočuvar ima više od 100 zadataka. Arhivirana
  knjiga sad kaže ono što program i radi: više se ne upisuje, a predane listove
  rukovoditelji i dalje mogu parafirati i ovjeriti.
- **Pomoćnik.** Čita propise i navodi članak i Narodne novine. Zna koje su
  stranice u kojem modulu i smije li korisnik ondje upisivati. Razine kiše,
  snijeg i led dobiva napisane riječima, a bez današnjih temperatura više ne
  javlja zbroj leda 0. Broj sektora, područja i objekata dobiva gotov, a vode
  može tražiti po sektoru.
- **Propisi.** Akt kojeg nema u Narodnim novinama, npr. pravilnik odobren u
  međudržavnoj komisiji, može se učitati tekstom, uz mjesto objave. Program sam
  primjenjuje izmjene podstavaka, uvodnih rečenica i točaka poput „5a)”, a
  rečenica iza slova točke ostaje uz svoju točku. Već učitani propisi novo
  čitanje dobivaju tek kad se ponovno učitaju.
- **Pomoć.** Rješenja i obavijesti, Vodočuvarski dnevnik, Prijave i Dokumenti
  imaju kraće odlomke i manje podnaslove, a pomoćnik Pomoć čita i po njima.

## 0.0.75-alfa — 2. 12. 2026.

Pitanje kukcem, kvar mjerila u stepenicama, otisak mreže pri uparivanju,
vodočuvareva knjiga s Naslovne i nova Naslovna za račun bez uloge. Baza se ne mijenja, a razmjena s
0.0.74-alfa ide kao i dosad. Stariji program pitanje poslano s novijeg
pokazuje kao grešku.

- **Pitanje kukcem.** Uz grešku i prijedlog kukcem u gornjoj traci sad se
  može poslati i pitanje („Što te zanima?”). Odgovor stiže u Moje prijave.
  Pitanje s odgovorom može, bez imena, poslije ući u Najčešća pitanja u
  Pomoći i u učenje pomoćnika. U Administraciji se prijave filtriraju i
  po vrsti, a stranica se zove Prijave grešaka, prijedlozi i pitanja.
- **Kvar mjerila u stepenicama.** Mjerilo koje svaki sat javi sve više,
  dok susjedne letve stoje, više se ne upisuje kao izmjereno. Skok iza
  kojeg niz ide dalje u istom smjeru čeka do šest sati: ako se niz vrati
  na staru razinu, odbacuje se, a ako stane, prihvaća se. Pravi val koji
  brzo raste zato se može pojaviti do šest sati kasnije.
- **Otisak mreže.** Pri uparivanju uz naziv mreže stoji i kratki otisak
  njezina ključa. Dvije mreže istog naziva tako se mogu razlikovati, a na
  oba računala mora pisati isti otisak.
- **Vodočuvareva knjiga.** Kartica Dnevni list na Naslovnoj uz „Otvori
  list” ima i „Moja knjiga”, pa vodočuvar opet nalazi svoje ranije
  listove.
- **Naslovna računa bez uloge.** Djelatnik kojem administrator još nije
  dodijelio ulogu više ne dobiva staru Naslovnu s velikim zaglavljem. Vidi
  novu, s napomenom da čeka ulogu, i kartice vodostaja, vremena, jače kiše,
  snijega i leda.
- **Pomoćnik.** Novi alat daje prognozu leda po postajama i zadnju ledenu
  pojavu upisanu uz očitanje. Poveznice na Pomoć piše bez adrese
  poslužitelja.
- **Pomoć.** U Pojmovniku su objašnjene ledene pojave, od frazila do
  ledenog čepa. Temperatura, protok, led i kiša uz vodostaj imaju svoj
  odlomak.

## 0.0.74-alfa — 1. 12. 2026.

Led uz očitanje letve, sezona leda u postavkama i potpun zbroj hladnih
dana na svim računalima. Baza se mijenja: očitanja dobivaju dva polja za
led; program ih doda sam pri pokretanju. **Ovo izdanje mora biti na svim
računalima prije nego se počne upisivati led bez vodostaja.** Stariji
program takvo očitanje pokazuje kao „—”. Ostala razmjena s 0.0.73-alfa ide
kao i dosad.

- **Led uz očitanje.** U obrascu očitanja letve je polje Led: nema leda,
  sitni led i sige, obalni led, ledohod (uz postotak površine pod ledom) i
  ledostaj. Očitanje smije imati samo led, kad se vodostaj ne može
  očitati. Led se vidi na popisu očitanja i u povijesti letve, a na
  Prognoze › Led uz svaku postaju stoji zadnje opažanje i kad je upisano.
  Iz CSV-a letve „led” umjesto vodostaja upisuje se kao led bez vrste.
- **Sezona leda.** U Postavkama prognoze je kartica Led: uključeno ili
  isključeno, početak i kraj sezone (zadano 1. 12. do 31. 3.). Mijenja je
  globalni administrator, a vrijedi na svim računalima. Temperature se
  počinju čitati 30 dana prije početka sezone.
- **Zbroj hladnih dana na svim računalima.** Računalo koje izdaje
  prognozu prvim izdanjem nakon pokretanja i zatim jednom na dan šalje
  sve izmjerene temperature od početka sezone, ne samo zadnjih 48 sati.
  Računalo koje se uključilo usred hladnoće tako ima isti zbroj kao
  izdavač. Najprije treba nadograditi kućni server, jer on izdaje
  prognozu.
- **Propisi.** Globalni administrator slaže pročišćeni tekst zakona:
  za svaki članak koji izmjena dira vidi prethodni tekst, odredbu izmjene
  i prijedlog s promjenama u boji, pa članak potvrdi ili ispravi. Kad su
  potvrđeni svi članci izmjene, stranica propisa pokazuje pročišćeni
  tekst. Čitatelj bira stanje ili dan, a „Pokaži promjene” prekriži
  izbrisano i podcrta dodano. Učitavanje propisa iz Narodnih novina više
  ne gubi priloge iz drugog i trećeg stupca stranice, poput popisa
  melioracijskih građevina po branjenim područjima.
- **Pomoć.** Objašnjena je dubina nad dnom ispod presjeka korita, kako
  arhiva sama ulaže završene dane, akti o obrani od leda, zaglavlje
  ispostave, mađarska i srpska prognoza, stranica Led sa sezonom i upisom
  leda uz očitanje, tko računu bez uloge daje prvu dužnost i što znači ±
  uz prognozu.
- **Pomoćnik preko MCP-a.** Novi alat računa razlike i postotke i
  pretvara jedinice, pa model ne računa napamet. Pregled prognoza nosi
  napomene izdanja, a letva se nalazi i bez države u zagradi i bez
  kvačica. Izvor navodi riječima korisnika, bez imena alata, i ne dodaje
  ništa što izvor ne kaže. Kad ga se traži da nešto upiše ili preda, kaže
  da to radi korisnik sam i daje uputu iz Pomoći.
- **Iznutra.** Prijenos karte bez interneta odvojen je od dijela razmjene
  koji postaje zasebna biblioteka. Na žici se ništa ne mijenja.

## 0.0.73-alfa — 30. 11. 2026.

Prognoza leda, akti o obrani od leda i zaglavlje ispostave na aktima.
Baza se mijenja: akti i branjena područja dobivaju nova polja, a propisi
tablicu potvrda članaka; program ih doda sam pri pokretanju. **Ovo izdanje
mora biti na svim računalima prije prvog ovjerenog akta o obrani od
leda.** Stariji program za takav akt pokazuje neispravan potpis. Ostala
razmjena s 0.0.72-alfa ide kao i dosad.

- **Led na rijekama.** Od 1. 12. do 31. 3. program iz temperature zraka
  (Open-Meteo) računa zbroj hladnih dana (FDD) za Mohács, Baju, Batinu,
  Aljmaš, Vukovar, Ilok, Donji Miholjac i Osijek, danas i za 8 dana
  prognoze. Zbroj se razvrstava u stanja iz tablice „pojava leda”, od
  „Bez leda” do „Ledostaj vjerojatan”, uz vjerojatnost leda i ledostaja
  iz zima 1947.–1979. Kad je hladno, na Naslovnoj se pojavi kartica „Led
  na rijekama” s porukom kad treba početi motrenje leda (zbroj 20) i kad
  je ledostaj vjerojatan (iznad 100). Kartica vodi na novu stranicu
  Prognoze › Led: zbroj danas i najviši u 8 dana, izvješće riječima,
  grafikon zbroja kroz zimu s ključem stanja i tablica dana prognoze.
  Obrana od leda i dalje se proglašava prema opažanju na rijeci.
  Temperature preuzima računalo koje izdaje prognozu, a ostala ih dobivaju
  uz izdanje, za zadnjih 48 sati. Zato je na njima zbroj potpun tek kad
  su prognozu primala od početka hladnoće.
- **Akti o obrani od leda.** U obrascu Novi akt je kvačica „Obrana od
  leda”. Akt tada glasi „obrane od leda”, umjesto vodostaja navodi pojavu
  leda, a razdoblje obrane dobiva osnovu „ledene pojave”. Špranča sektora
  ima karticu „Obrana od leda”.
- **Zaglavlje ispostave na aktima.** Akt koji potpisuje rukovoditelj
  branjenog područja s vlastitom ispostavom ima gore ispostavu, a ispod
  podcentar obrane od poplava. Adresa ispostave te adresa, telefon i
  e-pošta podcentra upisuju se u Administracija › Administrativna
  organizacija › branjeno područje. Akti sektora ostaju kakvi jesu.
- **Prognoze.** Dnevni model Dunava (Batina, Aljmaš, Vukovar, Ilok,
  Osijek) računa i kad Budimpešta ne javlja: umjesto nje uzima
  Dunaföldvár, pa Esztergom. Uzdužni profil piše „vodno lice jutros
  miruje” umjesto „pada -0,0 m”, a kad je nizvodno više, „raste”.
- **Očitanja.** Uz temperaturu vode je gumb ±, pa se s mobitela može
  upisati temperatura ispod nule.
- **Pomoćnik preko MCP-a.** Novi alati: pregled cijelog izdanja prognoze
  jednim pozivom, povijest letve (krajnosti, rekord, valovi obrane),
  uzdužni profil i čitanje cijelog poglavlja Pomoći. Upit za cijeli
  listopad ili ožujak više se ne odbija, a uz svaki vodostaj stoji i
  vrijeme očitanja.
- **Iznutra.** Propisi dobivaju potvrdu članka nakon izmjene, iz koje će
  se slagati pročišćeni tekst; u programu se to još ne vidi.

## 0.0.72-alfa — 29. 11. 2026.

Pomoćnik preko MCP-a, vodostaj ustava i crpnih stanica na letvama i objekti
koje prate i druga područja. Baza se mijenja: objekti i očitanja dobivaju
po jedno ili dva nova polja, a uz bazu nastaje `sjemenke.db`; program ih
doda sam pri pokretanju. **Ovo izdanje mora biti na svim računalima prije
nego se počne upisivati očitanje na ustavi ili crpnoj stanici.** Stariji
program vodostaj takvog novog upisa na objektu pokazuje kao „—”. Ostala
razmjena s 0.0.71-alfa ide kao i dosad.

- **Pomoćnik preko MCP-a.** Program s modelom (LM Studio, goose i drugi
  koji znaju MCP) može čitati goCOP u ime jednog korisnika, samo s
  njegovim pravima. Ključ za to svatko sam izradi i opozove u Profilu, u
  odjeljku „Ključevi za pomoćnika”. Pomoćnik samo čita: letve i očitanja,
  prognozu, kišu i snijeg, usporedbu s mađarskom, srpskom i austrijskom
  prognozom, dionice, objekte, stanje obrane, Događanja, vodotoke i
  područja. Vidi samo ono što korisnik vidi u izborniku. Spaja se samo s
  ovog računala, iz lokalne mreže i preko Tailscalea. Upute su u
  administratorskim uputama.
- **Vodostaj upisan na ustavi ili crpnoj stanici ide na letve.** Uzvodni
  ili unutarnji vodostaj upisuje se na letvu objekta, a nizvodni ili
  vanjski na drugu letvu. Na objektu ostaje samo zapornica, odnosno stanje
  i sati agregata. Zato se novi upisi vide i u grafu letve, u provjeri
  kvara i u prognozi. Stranica objekta, popis očitanja, naslovna,
  izvješća i dnevnik vodočuvara pokazuju isto kao prije. Stara očitanja
  zasad ostaju na objektu.
- **Objekt prate i druga područja.** Kao letvu, i objekt sad mogu pratiti
  sektori i branjena područja uz matično. Ustava Kopačevo je u BP 16, a
  prati je i BP 34, kojem pripada nizvodna letva. Takav objekt vidi se u
  registru, povezanosti, prijavama s terena i obrascu dionice područja
  koje ga prati.
- **Sakadaš je nizvodna letva Ustave Kopačevo.** Ista letva bila je
  upisana dvaput, pa su ručna i javna očitanja stajala na dvije letve.
  Očitanja su premještena na Ustavu Kopačevo (nizvodno), a uvoz iz
  evidencije VGI Baranja Sakadaš sad upisuje ondje.
- **Prognoze.** Letva bez dnevne prognoze više ne nestaje bez riječi: uz
  izdanje piše zašto, npr. da letva uzvodno nema mjerenja i od kada. Na
  letvama sa samo dnevnim modelom prvi dan u tablici sad je isti kao na
  grafu; prije se znao razlikovati do jednog i pol centimetra.
- **Iznutra.** Pripremljen je prijedlog pročišćenog teksta propisa nakon
  izmjene i usporedba teksta riječ po riječ; u programu se to još ne
  vidi. Karta bez interneta razmjenu sad koristi kroz zasebno sučelje, kao
  priprema za izdvojeni paket razmjene. Za razmjenu se ništa ne mijenja.

## 0.0.71-alfa — 27. 11. 2026.

Ispravci nakon 0.0.70 te dopune Propisa i Pomoći. Baza se ne mijenja.
Računalo pri prvom pokretanju jednom potpiše svoje stare zapise prava i
mreže. Računala na 0.0.70-alfa razmjenjuju s novima kao i dosad, pa se
mogu nadograditi bilo kojim redom.

- **Zapis koji čeka provjeru potpisa više se ne gubi.** Računalo koje primi
  zapis potpisan ključem koji još ne poznaje čeka da stigne članstvo
  autora. Ako je u istoj razmjeni stigao i noviji zapis istog autora, onaj
  koji je čekao više mu nitko nije poslao, ni kad je članstvo stiglo. Sad
  ga računalo pamti i traži u sljedećim razmjenama. Isto vrijedi kod uvoza
  paketa i arhive.
- **Stari zapisi prava stižu i na novo računalo.** Korisnici, dužnosti,
  ovlasti, članstva i opozivi upisani prije 0.0.70 nemaju potpis, pa ih
  novo ili iznova instalirano računalo razmjenom nije primalo. Računalo sad
  pri pokretanju jednom potpiše svoje stare zapise prava i mreže i svaki
  upiše u dnevnik. To ne pomaže kad je računalo autora iznova instalirano
  s novim ključem ili više ne radi; takve zapise i dalje donosi samo uvoz
  paketa.
- **Karta: granice branjenih područja i sektora.** Računalo koje pokreće
  Postava nije nalazilo granice područja i sektora, ni granice naselja na
  stranici županije. Tražilo ih je u mapi iz koje je program pokrenut, a
  sad ih traži uz bazu.
- **Izvoz vodostaja: cijela satna godina.** Satni izvoz godine za letvu
  koja mjeri češće od jednom na sat nije imao početak godine. Godina se sad
  izvozi cijela i reže po našem vremenu: prva vrijednost je 1. 1. u 0:00,
  a zadnja 31. 12. u 23:00. Isto vrijedi za uvoz ispravaka i za stranicu
  arhive letve.
- **Ikona razmjene.** Tko nema Administraciju, klikom na ikonu razmjene u
  gornjoj traci dobivao je odbijanje. Njemu je ikona sad samo oznaka, a
  administratora vodi na Stanje razmjene. Kad se mišem stane na nju, piše
  je li sve usklađeno.
- **Propisi.** Brisani članak je prekrižen i nosi oznaku „brisan NN …”,
  a ne „mijenjan”. Izmjena koja još nije stupila na snagu piše „stupa na
  snagu”, a članke mijenja tek od toga dana. Pretraga nalazi samo riječi
  koje počinju upisanim izrazom, a isječak pokazuje mjesto gdje su sve
  riječi zajedno. Obrasci za učitavanje propisa i izmjene uredno su
  složeni, i na mobitelu.
- **Pomoć.** Poglavlje Dokumenti opisuje tok obrane korak po korak, od
  otvaranja dnevnika COP-a do zaključenja. Poglavlje Prognoze usklađeno je
  s programom. Oba imaju nove slike.

## 0.0.70-alfa — 26. 11. 2026.

Propisi iz Narodnih novina u programu, potpis računala na svakoj promjeni i
PDF-ovi kao obične datoteke. Baza se mijenja: knjiga promjena dobiva tri
stupca za potpis, propisi svoje tablice, a punjenje imenika jednu
pomoćnu; program ih doda sam pri pokretanju. Prije toga sam kopira
glavnu bazu i popis sadržaja. Ovo izdanje ide najprije na jedno računalo,
a na ostala nakon dana rada bez greške.
Računala na 0.0.69-alfa dotad razmjenjuju kao i dosad.

- **Propisi.** U Dokumentima je nova skupina Propisi. Administrator učita
  propis iz Narodnih novina brojem glasila i akta, ili zalijepi tekst kad
  nema interneta. Program ga podijeli na glave, članke, točke i priloge i
  pokaže podjelu prije spremanja. Izmjena se veže uz članke koje mijenja, pa
  uz njih stoji npr. „mijenjan NN 84/21”. Propis stiže na sva računala u
  mreži. Ondje ga čitaju i pretražuju svi prijavljeni, i bez interneta.
- **Potpis računala na promjenama.** Svaka promjena koju računalo upiše
  nosi potpis njegova ključa. Računalo koje je primi potpis provjerava.
  Promjenu s potpisom koji ne vrijedi ne upisuje i to javlja na pločici
  razmjene, s imenom računala od kojeg je stigla. Računala na starijem
  izdanju potpis ne dobivaju i rade kao dosad.
- **Opozvano računalo ostaje opozvano.** Računalo koje prima članove, a
  opoziv još nije dobilo, moglo je opozvanom računalu izdati novo članstvo.
  Sad takvo članstvo ne vrijedi: opozvano računalo u mrežu vraća samo
  računalo s ključem mreže. Računalu s ključem mreže poruke o isteku
  članstva više ne pišu da ga treba ponovno primiti; ono se obnavlja gumbom.
- **Djelatnici iz imenika na svim računalima.** Djelatnici, dužnosti,
  sektori i područja iz imenika upisivali su se pri prvom pokretanju samo
  na prvo računalo i razmjenom nisu stizali dalje. Sad ih računalo koje
  osnuje mrežu šalje ostalima. Račune šalje tek kad se preuzme popis
  privremenih lozinki ili mu prođe rok, a stižu s obaveznom promjenom
  lozinke. Postojeće baze program ne dira.
- **PDF-ovi i fotografije izvan baze.** Dosad su bili u bazi sadržaja, koja
  je rasla sa svakim dokumentom. Sad su obične datoteke u mapi `sadrzaj` uz
  bazu, složene po vrsti i mjesecu. Postojeće program preseli sam, pet
  minuta nakon pokretanja, dok se normalno radi.
- **PDF koji nije na računalu.** Računalo koje PDF dokumenta po pretplati
  ne prati, ili ga još čeka, dosad je umjesto izvornika slagalo novi crtež
  bez potpisa. Takav se crtež mogao poslati kao rješenje, a ovjera dnevnog
  lista njime bi zamijenila izvornik s potpisom vodočuvara na svim
  računalima. Sad stranica kaže da PDF nije na ovom računalu. Dnevni list
  se ovjerava, rješenje šalje, a prijava urudžbira na računalu koje ima
  PDF. Ovjeren dnevnik COP-a u tom slučaju više ne javlja da mu je
  izvornik neispravan.
- **Kopija prije nadogradnje.** Kad prvi put krene novim izdanjem, program
  sam kopira glavnu bazu i popis sadržaja u mapu `kopije` i čuva tri
  najnovije. To vrijedi i u slici za Docker i kad se program pokrene ručno.
  Ne može li kopiju spremiti, ne kreće, a razlog piše u dnevniku. Povratak
  na prethodno izdanje opisan je u
  [administratorskim uputama](docs/INSTALACIJA.md).
- **Očitanja.** Kad je upisana vrijednost izvan raspona, poruka kaže koji
  raspon program prima, a upisano ostaje u obrascu.
- **Dnevni list vodočuvara.** Očitanje ustave ili crpne stanice piše s
  imenom objekta i oba vodostaja, npr. „Bakanka: uzvodno +70 cm, nizvodno
  +250 cm”, i više se ne ponavlja.
- **Prijava i dnevni list bez potpisnog ključa.** PDF je imao okvir
  „Elektronički potpisano u goCOP-u” i kad potpisa nije bilo. Sad tada piše
  „Objavljeno u goCOP-u”, odnosno „Predano” i „Ovjereno”, a ispis se
  potpisuje vlastoručno.
- **Pomoć.** Nove su upute za Naslovnu, prijave s terena i upis vodostaja,
  sa slikama.

## 0.0.69-alfa — 26. 11. 2026.

Arhiva se sama puni svježim podacima, a model prognoze sam se priprema
jednom tjedno. Glavna baza dobiva jedan indeks i dvije male tablice, a
baza prognoza dvije; program ih doda sam pri pokretanju. Razmjena se ne mijenja: svježa arhiva putuje postojećim
.cop paketima.

- **Svježa arhiva.** Računalo koje preuzima izvore svaki dan poslije ponoći
  uloži završene dane u arhivu: vodostaje, protoke i temperaturu vode s
  letava (nakon umjerenja uređaja, prije ispravka po ručnom očitanju) te
  kišu, snijeg i temperaturu oborinskih točaka (Open-Meteo). Letve gradi
  svaki dan, pa dnevni model uči i na zadnjim danima. Ostalima paketi idu
  najviše jednom tjedno, a odmah kod velike promjene. Provjereni izvori i
  ERA5 i dalje imaju prednost. Stanje je na kartici „Svježa arhiva” u
  Izvorima arhive.
- **Tjedna priprema modela.** Svake subote u 2:00 računalo koje izdaje
  prognozu samo pripremi satni lanac, isproba ga na zadnjih 12 tjedana i
  primijeni samo ako nije lošiji; dok traje obrana od poplava, preskače.
  Kad 3 puta zaredom ne prođe ili prognoza postane primjetno lošija nego
  kad je lanac primijenjen, upozorenje stoji na Postavkama prognoze i u Za
  riješiti globalnog administratora. Ručni „Pripremi model” ostaje.
- **Brže stranice.** Naslovna i Događanja oko 2 s → 0,06 s; brisanje i
  čitanje izdanja prognoze (pri svakom primljenom izdanju) 13 s → ispod
  0,3 s; Pretplate 1,1 → 0,7 s.
- **Uvoz očitanja.** Skupni unos prima i CSV iz hrvatskog Excela i Excel s
  dva stupca (vrijeme i vodostaj) ili s pravim Excelovim datumom.

## 0.0.68-alfa — 25. 11. 2026.

Snijeg sad ide kao vodostaji, a najsporije stranice otvaraju se odmah.
Ovo izdanje zamjenjuje 0.0.67, koje nije trebalo instalirati. Baza
oborina dobiva jednu tablicu, a glavna baza i baza dokumenata po jedan
indeks; program ih doda sam pri pokretanju (glavna baza oko 2 s jednom).

- **Snijeg preuzima samo računalo koje izdaje prognozu.** SNOWGRID
  (GeoSphere Austria) skida samo ono; povijest snijega na tlu ide ostalima
  .cop paketima arhive (zaseban paket po točki, najviše jednom tjedno), a
  svježe stanje uz svako izdanje prognoze. Pragovi „jednom u 3, 5 i 10
  zima” i „za ovo doba” zato su isti na svim računalima i rade i bez
  interneta. Novi izdavač nastavlja skidanje od zadnjeg dana koji već ima.
- **Brže stranice.** Na kopiji baze s laptopa:
  - Naslovna, Jače oborine: 8–20 s → ispod 0,1 s
  - Naslovna, Sustav i Za riješiti: oko 2 s → ispod 0,1 s
  - Slivovi: 9–22 s → ispod 0,1 s
  - Model prognoze: 2–4 s → oko 0,4 s
  - Povijest letve: oko 2,5 s → ispod 0,1 s
  - Pretplate: oko 3 s → oko 1 s

## 0.0.67-alfa — 25. 11. 2026.

Prognoza vodostaja sad računa sa snijegom u Alpama, a Naslovna javlja kad
ga je puno i kad na njega pada kiša. Baza oborina dobiva dvije tablice za
snijeg na tlu, a baza prognoza tablicu postavki modela; program ih doda sam
pri pokretanju. Prvo pokretanje skida povijest snijega od 1961. (oko 20
minuta, u pozadini). Razmjena se ne mijenja, osim što primijenjene postavke
snijega putuju s modelom, kao i do sada model letve.

- **Snijeg u prognozi.** Snijeg koji padne na slivovima ostaje na tlu i u
  prognozu ulazi tek kad se otopi, isto pri učenju modela i uživo. Na
  povijesti 2012.–2025. promašaj 6. dana u snježnim zimama manji je za
  oko petinu (npr. Botovo 2012./13. s 48 na 36 cm, Komárom 2018./19. s 58
  na 42 cm); ljeti se ništa ne mijenja. Kartica Jače oborine i kiša uz
  izdanje i dalje pokazuju svu oborinu koja je pala.
- **Kartica „Snijeg u Alpama”.** Na Naslovnoj, dok u gornjoj Dravi, Muri,
  Innu i Salzachu ili Traunu i Ennsu ima snijega kao jednom u 3 zime ili
  više nego obično za to doba godine. Snijeg na tlu je iz SNOWGRID-a
  (GeoSphere Austria), koji svako računalo samo preuzima svaki dan.
- **Uzbuna „Kiša i topljenje na puno snijega!”.** Crveni natpis kad je
  snijega neobično puno za to doba godine, a u idućih 5 dana s Alpa stiže
  voda (kiša i otopljeni snijeg) kakva bude jednom u 2 godine ili rjeđe.
  Na povijesti od 1962. upalila bi se 7–11 dana prije velikih voda 1965.,
  1975. i 2006., i nijednom bez velike vode.
- **Snijeg na kišomjeru i na Slivovima.** Kišomjer u alpskom slivu ima
  oznaku, snijeg kao svijetli dio stupca oborine, stupac „od toga snijeg” i
  krivulju snijega na tlu; Slivovi imaju snijeg na tlu sliva kroz sezonu s
  pragovima za 3, 5 i 10 zima.
- **Model snijega u Postavkama prognoze.** Uključuje se i ugađa (brzina i
  temperatura topljenja) kroz nacrt, probu na zimama od 2012. i primjenu.

## 0.0.66-alfa — 24. 11. 2026.

Popravci nakon prvog dana rada s 0.0.65: obrana se prekida i sa stranice
akta, Safari prima vrijeme u obrascima, a dnevni list, Događanja i
Naslovna više ne griješe. Baza i razmjena se ne mijenjaju, pa računala ne
treba nadograditi isti dan.

- **Prekid obrane s akta.** Uz ovjereno rješenje ili obavijest o
  uspostavi koji još vrijede stoji gumb „Prekini”, na stranici akta i na
  popisu akata. Otvara obrazac prekida s istom letvom, stupnjem i
  područjem. Vidi ga onaj tko smije sastaviti akt (Centar obrane od
  poplava sektora).
- **Vrijeme u obrascima na iPhoneu i Macu.** Safari je polje „u vrijeme”
  znao odbiti kao nevažeće, pa se obrana nije dala prekinuti. Isto je
  vrijedilo za vrijeme u dnevnicima i očitanjima.
- **Ispis dnevnog lista.** Kad je naredbi rukovoditelja više (npr. šest
  akata u jednom danu), okvir raste s tekstom, a rubrika koja ne stane ide
  na sljedeću stranicu. Prije je tekst izlazio preko rubrike ispod.
- **Događanja.** Zaključenje i ovjera dnevnika COP-a više se ne javljaju
  kao dva zaključenja: drugi redak sad je „Ovjeren dnevnik COP-a” s
  imenom onoga tko je ovjerio.
- **Dnevni list koji je otvorio samo akt.** Kad ovjereni akt obrane
  otvori list vodočuvaru, list više ne stoji kao nepredan: vremenske
  prilike koje program sam upiše ne broje se kao vodočuvarev upis.
- **Naslovna.** Oznaka faze obrane u kartici Vodostaji u uskom prozoru
  više ne izlazi iz pilule.

## 0.0.65-alfa — 24. 11. 2026.

Izvođači dobivaju svoje mjesto u obrani: rukovoditelj obrane izvođača i
zamjenik kao nove uloge, nalozi u obrani u dnevniku A.02 i primljeni nalog.
Baza dobiva sedam stupaca, koje program doda sam pri pokretanju. Nove uloge
i polja naloga putuju razmjenom. Starije izdanje dužnost s novom ulogom
prima i čuva, ali joj ne daje prava, pa se te dužnosti dodjeljuju tek kad
su sva računala na ovom izdanju.

- **Rukovoditelj obrane izvođača i zamjenik.** Nove uloge u Sudionicima
  obrane, skupina Vanjski suradnici. Imaju sve što i voditelj usluga, a uz
  to vide stanje obrane i vodostaje svog sektora, rješenja i obavijesti
  svog područja i upisuju vodostaj na letvama svog područja. Dužnost daju
  uprava sektora i globalni administrator, i to samo osobi iz firme koja je
  aktivna i vezana na to područje. Opis vodočuvara i strojara sad kaže tko
  rukuje ustavama i zapornicama.
- **Prilog 2 na stranici Organizacija.** Za svako branjeno područje stoji
  firma izvođača s adresom i telefonom, a ispod rukovoditelj obrane i
  zamjenici.
- **Nalozi u obrani.** Dok traje redovna ili izvanredna obrana, nalog u
  dnevnik A.02 pišu i rukovoditelji dionica, uprava područja i uprava
  sektora. Izvođač u svoj dnevnik upisuje primljeni nalog i tko ga je dao;
  davatelj ga vidi na Naslovnoj („Nalozi koje sam dao”) i na stranici
  dionice („Radovi izvođača na dionici”) te ga potvrđuje. Izvođačeva
  kartica na Naslovnoj zove se Nalozi.
- **Akti.** Sken ovjerenog akta može se zamijeniti (nečitak, fali stranica),
  uz razlog; stari sken ostaje u povijesti akta. U obrascu novog akta
  vodostaj i vrijeme mogu se upisati rukom kad automatika ne pokazuje
  dobro, a upisani vodostaj ide i u Očitanja letve.
- **Dnevnik COP-a.** Upis iz akta pokazuje vrijeme po našem, a ne sat
  ranije.
- **Prognoze u Excelu.** Letve Vuke ulaze u izvoz, a Sažetak ima i Vuku,
  Karašicu i Vučicu. Uz mađarsku je i usporedba sa srpskom prognozom, za
  Batinu, Aljmaš, Vukovar i Ilok preračunatom sa susjednih srpskih letvi.
  Mirna voda piše se „stagnacija”.
- **Protok na Vuki.** Dnevni model iz zapisa računa i protok kroz krivulju,
  pa Bračevci imaju m³/s.
- **Kiša.** Rečenice o kiši su ujednačene: kartica na Naslovnoj zove se
  Jača kiša, a uz izdanje piše „prognoza računa s kišom”.

## 0.0.64-alfa — 23. 11. 2026.

Mjerni uređaj na letvi koji krivo mjeri promjenu vodostaja sad se može
umjeriti u registru letve. Baza dobiva dva stupca, koje program doda sam
pri pokretanju. Umjerenje putuje razmjenom s letvom. Starije izdanje ga
ne poznaje i preuzeta očitanja ne preračunava, pa se umjerenje upisuje
tek kad su sva računala na ovom izdanju.

- **Umjerenje mjernog uređaja.** U obrascu letve, u odjeljku „Umjerenje
  mjernog uređaja”, upisuju se odsječak i nagib pravca između uređaja i
  letve. Program svako preuzeto očitanje uređaja preračuna na letvu, a
  vrijednost uređaja ostaje spremljena uz očitanje. Ispravak po ručnom
  očitanju računa se od preračunate vrijednosti. Stranica očitanja letve
  javlja „Mjerni uređaj treba umjeriti na terenu.” i pokazuje pravac.
- **Graf prognoze.** Na letvi bez satne prognoze dnevni model kreće od
  izmjerenog vodostaja, a razlika nestaje kroz 24 sata. Graf više nema
  šiljak na početku.
- **Javni vodostaji.** Kad izvor u krugu preuzimanja dvaput zaredom ne
  odgovori, ostale letve tog izvora u tom krugu idu ravno na rezervu.
  Prognoza zato ne kasni pola sata kad mađarska stranica ne radi.

## 0.0.63-alfa — 22. 11. 2026.

Uz jutarnje očitanje letve sad se upisuje i kiša s kišomjera koji uz nju
stoji. Baza dobiva dva stupca, koje program doda sam pri pokretanju. Kiša
putuje razmjenom s očitanjem. Starije izdanje kišu ne poznaje i pri
ispravku očitanja bi je izbrisalo. Zato se kišomjer veže na letvu tek kad
su sva računala na ovom izdanju.

- **Kišomjer uz letvu.** U obrascu stvarnog kišomjera bira se letva uz
  koju stoji. Jedna letva ima najviše jedan kišomjer. Stranica kišomjera
  pokazuje letvu s poveznicom na njezina očitanja.
- **Kiša uz očitanje.** Na letvi s kišomjerom obrazac očitanja ima polje
  „Oborina (mm)”, od 0 do 300 mm. Kiša očitana ujutro vrijedi za
  prethodni dan. Prazno polje znači da kiša nije očitana, a 0 da nije
  padala. Kiša se vidi u popisu Očitanja i na stranici očitanja letve, a
  u izvozu tablice je zadnji stupac oborina_mm, koji se vraća s
  ispravcima.
- **Kiša na kišomjeru.** Svaki sat kiša s očitanja prelazi na kišomjer uz
  letvu. Ispravak očitanja ispravi i kišu, a brisanje je odnese.
- **Prognoze.** Na Vuki je Borovik na vrhu popisa, a letve s dnevnim
  modelom iz zapisa idu redom toka i pišu iz čega se računaju.
- **O prognozi i Pomoć.** Opisani su kiša kišomjera u dnevnom modelu
  rječice, prognoza Vuke, kiša uz očitanje letve i ručni kišomjer uz
  letvu. Ograničenja spominju uspor Dunava na donjoj Vuki i letve s
  mjernim uređajem u kvaru.

## 0.0.62-alfa — 22. 11. 2026.

Model prognoze sad se slaže i mijenja sa stranice, bez novog izdanja: za
novu letvu, za letve Drave i Dunava i za njihov dnevni model. Baza dobiva
četiri stupca, koje program doda sam pri pokretanju. Zapisi modela putuju
razmjenom. Zato se prvo nadograđuje računalo koje izdaje prognozu, a model
se mijenja tek kad su sva računala na ovom izdanju: starije izdanje zapis
letve preskače.

- **Model prognoze.** Stranica Model prognoze pokazuje vodotoke po
  sektorima i što kojoj letvi fali za račun. Na stranici Računi letvi račun
  se slaže u obrascu: ulazi, rezerve, razine vode i kašnjenje. Sprema se
  kao nacrt, priprema iz arhive i proba unatrag. Tek proban račun se
  primjenjuje, uz obavezan razlog, a prethodni se vraća jednim gumbom.
- **Ocjena probe.** Proba uspoređuje račun s onim što bi se dobilo da se
  kao prognoza uzme zadnje mjerenje, istom mjerom. Uz svaki doseg piše
  „Pouzdanije od zadnjeg mjerenja”, „Kao zadnje mjerenje”, „Zadnje mjerenje
  je pouzdanije” ili „Nije provjereno”.
- **Letva s malo arhive** dobiva ručni račun: upisano kašnjenje i nagib.
- **Dnevni model s kišom za rječice.** Letva izvan glavnog lanca može
  umjesto satnog računa dobiti dnevni model: iz uzvodnih letvi i kiše sliva
  daje vodostaj za šest dana. Treba 900 dana arhive. Uz kišu međusliva može
  se izabrati i kiša jednog stvarnog kišomjera.
- **Letve Drave i Dunava.** I njima se sa stranice mijenjaju ulazi, rezerve
  i razine. Proba mjeri cijeli lanac sadašnjim modelom i modelom s izmjenom
  i pokazuje letve nizvodno kojima se promašaj promijenio. Primjena odmah
  izdaje prognozu, a ako izdavanje ne uspije, vraća model kakav je bio.
  Gumb Pripremi model slaže model u privremenoj bazi, pa prekinuta priprema
  ne ostavlja pola modela.
- **Dnevni model Drave i Dunava.** Ulazi, međuslivovi i dan od kojeg
  dnevni model vrijedi mijenjaju se u zasebnom obrascu, uz probu na zadnje
  dvije godine arhive.
- **Očitanja.** Vodostaj preuzet s mjernog uređaja ispravlja se po ručnom
  očitanju kad dva ručna očitanja zaredom pokažu odstupanje. Izvorni
  vodostaj se čuva, a kod odstupanja od 10 cm i više piše da mjerni uređaj
  treba ispraviti na terenu.
- **Djelatnici.** Promjene ovlasti vide se u Događanjima, s imenom onoga
  tko ih je mijenjao. Na djelatniku se upisuje odlazak iz službe.
- **Vodotoci.** U obrazac se upisuje red vode i skupina.
- **Arhiva.** Od svake letve ostaju zadnja dva izdanja paketa; stariji se
  brišu pri pokretanju i svakih šest sati. Nizovi i snimke primljeni
  paketom nisu više „bez datoteke”, a preračun se u Izvorima arhive ne
  prikazuje kao isključen.

## 0.0.61-alfa — 20. 11. 2026.

Administracija je dobila novo ponašanje iz crteža: odbijenicu, stranicu
Prijave izvana, pregled paketa prije ugradnje i niz manjih pomoći. Baza
dobiva jedan stupac, koji program doda sam pri pokretanju, a razmjena samo
jedan podatak za prikaz koji stariji program zanemari, pa se računala
nadograđuju kad odgovara.

- **Odbijenica.** Tko otvori stranicu za koju nema prava, dobije stranicu
  s izbornikom, rečenicom tko to smije i imenom administratora koga pitati,
  umjesto gole poruke.
- **Prijava izvana (PIN)** ima svoju stranicu i karticu u Ustroju i
  ljudima. Na vrhu su kvačice što treba prije uključivanja i broj
  djelatnika bez adrese za PIN.
- **Ulaz u Administraciju.** Sudionici obrane, Vidljivost modula i Nazivi
  pokazuju broj, brojke na kartici Djelatnici vode na popis tih ljudi, a
  popis djelatnika ima filtar „Čeka promjenu lozinke”. Kad su uključene
  testne opcije, traka to kaže na Opcijama i na ulazu, a uključivanje
  opasne opcije traži potvrdu. Nakon osnivanja mreže program vodi na Prve
  korake.
- **Vidljivost modula.** Prilagođena uloga ima „Vrati zadano”, a nova
  kartica nabraja iznimke pojedinih računa.
- **Ovo računalo i mreža.** Kartica Adrese pokazuje adresu za prijavu
  izvana. Izvana su kvačice uloga zaključane i piše zašto. Uz preuzimanje
  vodostaja piše minuta u satu.
- **Stanje razmjene.** Uloge računala su čipovi u svom stupcu, ispod puta
  zadnje razmjene piše zašto ide tim putem, a novi stupac kaže ima li
  računalo kartu bez interneta. Svako „Upari” vodi u čarobnjak s
  upisanom adresom.
- **Održavanje baze.** Kartica „Što zauzima prostor” nabraja datoteke od
  najveće. Paket kanala se prije ugradnje pregleda: tko ga je izdao, po
  kanalu koliko zapisa nosi i koliko ih još nema; ugrađuje se tek gumbom
  „Ugradi”.
- **Telemetrija, Izvori arhive, E-pošta, Potpisi.** Telemetrija pokazuje
  zadnji dohvat po letvi i ima „Provjeri sada”. Izvori arhive imaju čipove
  filtra s brojem. E-pošta ima „Pošalji probno pismo meni”. Potpisi
  pokazuju stanje računa uz ključ i tko smije ovjeriti akte sektora.
- **Očitanja.** Protok izračunat iz krivulje više ne piše „izmjereno”, a
  dugi redak s kotama i protokom ostaje u kartici.
- **Naslovna.** Prijave prenesene iz ranije evidencije više nisu u „Za
  riješiti”. Kartica Jače oborine govori isto u oznaci, traci i porastu.
- **Uvoz iz HIS2000.** Krivulje protoka i snimke korita s hrvatskim
  zapisom datuma („17.8.1977.”) više se ne preskaču.

## 0.0.60-alfa — 18. 11. 2026.

Administracija je u novom izgledu, sa svim podstranicama. Baza i razmjena se
ne mijenjaju, pa se računala nadograđuju kad odgovara.

- **Ulaz u Administraciju.** Kartice su u skupinama, a uz svaku piše vrijedi
  li promjena samo na ovom računalu (R), u cijeloj mreži (M) ili dijelom
  ovdje, dijelom u mreži (R+M). Prvi koraci pokazuju koliko je gotovo.
- **Ustroj i ljudi.** Nazivi, Sudionici obrane, Vidljivost modula (prije
  „Moduli”) i Uvozi podataka su po crtežu. Nazivi pokazuju znak na svijetloj
  i tamnoj podlozi i tekst prijave kako će izgledati.
- **Ovo računalo i mreža.** Ovo računalo je u dva stupca. Stanje razmjene,
  Što ovo računalo prati, Održavanje baze, Uparivanje i Postavljanje su po
  crtežu. Knjiga verzija preselila je u Održavanje baze, s hrvatskim imenima
  vrsta zapisa.
- **Vodostaji i arhiva.** Telemetrija, Izvori arhive i Unos u arhivu su po
  crtežu. Unos u arhivu bira vrstu unosa čipovima, a pregled je na vrhu.
- **Akti i izgled.** E-pošta, Elektronički potpisi, Obračun sati, Tema,
  Karte i Opcije su po crtežu. Blagdani u Obračunu sati pišu dan u tjednu i
  imaju „Uredi”. Probna simulacija u Opcijama je ispod upisa tuđim očima i
  može se uključiti tek kad je on uključen.
- **Sitnice.** Tekstovi Teme, Karata i Opcija kažu da ih mijenja globalni
  administrator. „Makni kartu” se nudi samo na računalu na kojem je karta
  učitana.

## 0.0.59-alfa — 17. 11. 2026.

Sredstva su u novom izgledu i roba koja se premješta sad je na putu dok je
odredište ne zaprimi. Profil, Sandučić, Djelatnici i Pomoć su u novom
izgledu. Baza se mijenja: knjiga prometa sredstava pamti kamo roba ide, a
skladište dobiva kratko ime. Računala na kojima se radi sa Sredstvima
nadograđuju se zajedno, a ostala kad odgovara.

- **Sredstva u novom izgledu.** Pregled, skladište, zahvat, knjiga prometa,
  „Gdje ima”, Na terenu, inventura, potrebe i katalog složeni su po crtežu,
  s karticama modula i sektorom iznad njih. „Svi sektori” na pregledu sad
  zbraja sva skladišta svih sektora. Obrasci nakon greške zadrže upisano, a
  krivo upisan broj u inventuri i potrebama javlja grešku umjesto nule.
- **Roba na putu.** Prijenos među skladištima, izdavanje na teren i povrat
  više nisu odmah na odredištu: roba je na putu dok je odredište ne zaprimi.
  Skladište i teren imaju „Stiže” s gumbom „Zaprimi” i „Poslano, na putu”.
  Zaprima se ono što je stvarno stiglo, a razlika se otpiše kao manjak pri
  prijevozu, uz razlog. Pregled sektora i „Gdje ima” imaju stupac „od toga na
  putu”. Na Naslovnoj skladištar i rukovoditelj vide „Stiže”, a sektor i
  dežurni pošiljke koje su na putu dulje od 24 sata. Stari upisi smatraju se
  zaprimljenima.
- **Zahvati.** Potvrda i otpremnica zahvata su PDF za ispis, s crtama za
  potpis, a Excel ostaje uz njih. Pražnjenje vreća je zaseban zahvat, a
  oštećeno ide u otpis. Obrazac zahvata kaže koliko sredstva stoji u
  skladištu i na odabranom mjestu, a upozori kad je dan zahvata prije
  zaključene inventure. Na terenu je kartica po mjestu s gumbima „Povrat” i
  „Utrošak”.
- **Knjiga, skladište i inventura.** Knjiga prometa spaja retke istog
  zahvata, ima filtar „Zahvat” i lista po 100 redaka. Skladište pokazuje
  kamo je roba otišla ili odakle je došla i potrebe za godinu, a u obrascu
  se objekt i firma biraju iz registra. Skladište može dobiti kratko ime
  („D. Miholjac”) za uske stupce. Iznad tablica su čipovi „ima / sve”, pa se
  ne prikazuje cijeli katalog. Inventura ima sažetak, razlika prema knjizi
  računa se dok se upisuje, a prazan nacrt može se obrisati. Potrebe sektora
  imaju svoj Excel.
- **Naslovna.** Osoba s više uloga, npr. strojar i skladištar, vidi kartice
  svih svojih uloga.
- **Profil.** Odjeljci su lijevo, a odabrani desno, s kratkim stanjem uz
  svaki. Uz privremenu lozinku odjeljci su zaključani. Rezervni kodovi sa
  zaslona preuzimaju se bez novog niza, a stranica se više sama ne osvježi
  dok se nešto upisuje. Izvođaču piše da njegova dežurstva i sate vodi
  njegova tvrtka. Lozinka za ulaz svugdje se zove „Lozinka za goCOP”.
- **Sandučić.** Mape su lijevo, pisma kao redci, a na pismu su „Arhiviraj” i
  „Premjesti”. Neuspjelo slanje više ne briše napisano pismo. Bez adrese
  tvrtke nema ni Sandučića ni e-pošte tvrtke.
- **Djelatnici.** Popis, osoba, obrasci, Adresar i dežurstva su po crtežu.
  Obrazac zaduženja pokazuje samo doseg koji uloga traži. Uprava u svom
  dosegu isključuje i uključuje račun, a u Adresaru tvrtke traži svatko s
  računom. Ime i prezime ne može se izbrisati izmjenom računa.
- **Pomoć.** Ulaz ima pretragu, česte zadatke i teme u pet skupina, a na
  zaslonu je jedno poglavlje s popisom podnaslova. Znak „?” vodi na odjeljak
  o stranici na kojoj ste. Uz Očitanja su prve slike zaslona.
- **Objekti i letve.** Vodostaj upisan na objektu ide i na letvu objekta, a
  letve crpne stanice i ustave imaju jasne natpise.
- **Jače oborine.** Legenda ima sličice boja, uz dane piše mm, a porast letve
  računa se od trenutnog vodostaja.
- **Primjeri u praznim poljima** više nisu stvarni podaci.

## 0.0.58-alfa — 15. 11. 2026.

Mađarske letve opet se čitaju. Stranica Teren je ukinuta, a obilazak letava
je na vrhu Očitanja. Registri, teritorij i dnevnici usluga su u novom
izgledu. Baza i razmjena se ne mijenjaju. Računalo koje preuzima vodostaje i
izdaje prognozu nadograđuje se prvo, a ostala kad odgovara.

- **Mađarske letve.** Od 13. 11. u 7 h s vizugy.hu nije stiglo nijedno
  očitanje, pa je prognoza za Dunav i Dravu Szentborbás i Dunaszekcső
  procjenjivala iz susjednih letava. Mađarska služba preselila je stranicu
  na novu adresu. goCOP sad uzima poslužitelj iz adrese letve i sam prati
  preseljenje, pa adrese letava ne treba mijenjati.
- **Obilazak u Očitanjima.** Na vrhu Očitanja su Moje letve: koliko je danas
  očitano, gumb „Nastavi obilazak” i „Upiši” uz svaku letvu. Letva je danas
  očitana samo kad je čovjek na nju ručno upisao očitanje, i tada piše tko.
  Moje letve broje samo ono što je osoba sama očitala, ne i ispis koji je
  zalijepila. „Upiši” i „Nastavi obilazak” vidi samo onaj tko na letvi smije
  upisivati. Stranica Teren je ukinuta, a stare poveznice vode na Očitanja.
  Poslovođa izvođača sad zadano vidi i Očitanja. Kome je administrator sam
  namjestio module, ostaje kako je namjestio.
- **Uvoz i izvoz.** Pregledi skupnog unosa i ispravaka iz datoteke su u
  kartici letve „Uvoz i izvoz”, a nakon upisa program se vraća u nju.
  Ispravci iz CSV-a na letvi opet se upisuju. Redak s vodostajem izvan
  raspona ili vremenom u budućnosti vidi se u pregledu s razlogom i ne
  upisuje se, a ostali se upisuju. Prije je jedan takav redak odbio cijeli
  unos. Pregled piše kad zaokružuje vrijeme na puni sat („07:25 → upisuje
  se 07:00”). Duga datoteka lista se po 50 redaka, a nepromijenjeni ispravci
  samo se broje. Crpna stanica i ustava imaju svoju karticu Uvoz i izvoz s
  izvozom u CSV i ispravcima.
- **Jače oborine i slivovi.** Kartica na Naslovnoj pokazuje lanac
  međuslivova niz Dravu i Dunav, s kišom u 72 sata i trakom prema pragu, a
  svaki redak vodi na svoj međusliv. Stranica Slivova ima tablicu kiše po
  međuslivovima kroz pet dana, oznake na karti i kišomjere. Kartica kišomjera
  ima oborine zadnjih sedam dana.
- **Registri u novom izgledu.** Dionice, letve, objekti, vode, kišomjeri,
  administrativna organizacija, teritorij, licencirane firme i održavanje
  složeni su po crtežu: popisi kao tablice s čipovima, kartice u dva stupca,
  obrasci u pločama. Imena polja i adrese su ista. Usput: spremanje objekta
  bez izmjena više ne mijenja nasip, kota nule letve objekta i koordinate
  branjenog područja više se ne zaokružuju, CSV branjenih područja ne gubi
  koordinate, a brojevi općina i naselja dolaze iz baze.
- **Dokumenti.** Događanja, špranca i primatelji akata te dnevnik usluge
  (naslovnica, list, upisi i potvrđen list) su u novom izgledu. Sažetak
  prognoze u Excelu ima prave datume.

## 0.0.57-alfa — 12. 11. 2026.

Manje izdanje s ispravkom prognoze i popisom upozorenja DHMZ-a. Baza i
razmjena se ne mijenjaju. Računalo koje preuzima vodostaje i izdaje prognozu
nadograđuje se prvo, a ostala kad odgovara.

- **Prognoza uz nisku Dravu kod Belišća.** Kad vodostaj Belišća padne ispod
  krivulje protoka koju koriste Hrvatske vode, HidroView umjesto protoka
  upiše 0,0 m³/s. goCOP je tu nulu uzimao kao pravi protok Drave, pa je
  prognoza Osijeka i Aljmaša nekoliko sati stajala previsoko, a Belišće je
  počinjalo od protoka blizu nule. Sad se protok 0 ne uzima kao protok kad
  naša krivulja kaže da rijeka uz taj vodostaj teče: uvoz ga zamijeni našim
  protokom, a prognoza ga računa iz vodostaja. Na potoku čija krivulja i
  sama dolazi do nule, nula ostaje.
- **Upozorenja DHMZ-a drugdje u Hrvatskoj.** Naslovna je pisala koliko
  upozorenja ima u drugim županijama, ali se ona nisu mogla otvoriti. Sad
  redak „DHMZ · 30 upozorenja drugdje” vodi na Prognoze › Vrijeme, gdje su
  upozorenja složena po područjima: jedno područje je jedan redak, s brojem
  upozorenja i razinama, a najviša razina je prva. Klik na županiju pokazuje
  njezina upozorenja i vrijeme, a pomorsko područje otvara svoja upozorenja
  ispod retka. Broj je isti na Naslovnoj i na Prognozama.

## 0.0.56-alfa — 11. 11. 2026.

Brzinsko izdanje s jednim popravkom. Baza i razmjena se ne mijenjaju, pa se
računala mogu nadograditi kad odgovara, a ona na 0.0.54-alfa mogu odmah na
ovo izdanje.

- **Izgled na računalu.** U 0.0.55-alfa na računalu su bez stila ostale
  Očitanja i druge stranice, među njima popis akata i dnevna izvješća: popis
  je imao točke i podcrtane poveznice, a filtri su stajali kao goli tekst. Na
  mobitelu je sve izgledalo dobro. Uzrok su bila dva nezatvorena bloka u
  datoteci stilova. Sad su zatvoreni, a test pazi da se to ne ponovi.

## 0.0.55-alfa — 10. 11. 2026.

Dokumenti su u novom izgledu, od vodočuvarskog dnevnika i prijava s terena do
akata, dnevnika COP-a, dnevnih izvješća i dnevnika usluga. Akt je uvijek za jedno branjeno područje, a poništen akt više se ne
šalje. Gdje Hrvatske vode više ne daju protok, goCOP ga računa sam. Baza i
razmjena se ne mijenjaju. Računala na kojima se sastavljaju i šalju akti
treba nadograditi prva, a ostala kad odgovara.

- **Dokumenti, novi izgled.** Ulaz je složen u skupine Obrana, Teren, Usluge i
  Kronologija. Vodočuvar na mobitelu ima Moju knjigu s gumbom „Današnji list”,
  jednostavniji obrazac dnevnog lista, predan list kao karticu za čitanje i
  kalendar kao popis dana. Preneseni list više nema praznih redaka ni obrasca.
  Rukovoditelj ovjeru, parafu i upis ima u ploči uz list, a Knjige vodočuvara
  su kartice. Prijave s terena imaju novi popis, obrazac s kartom na vrhu i
  stranicu prijave u dva stupca. Stanje lista piše se „čeka ovjeru” i
  „ovjeren”. Imena polja, adrese i prava su ista kao prije.
- **Dnevnik COP-a, novi izgled.** Stranica sektora ima čipove sektora i traku
  aktivne obrane s otvorenim dnevnikom i onim tko dežura. U preventivnoj obrani
  voditelj i zamjenik centra imaju gumb „Otvori dnevnik COP-a”, a raniji
  dnevnici su tablica sa stanjem. Zapisi, plan dežurstava i obračun sati imaju
  isto zaglavlje i kartice. Zapisi su složeni po danima: najnoviji dan je
  otvoren, stariji su sklopljeni, a unos je jedan redak na dnu, na mobitelu
  gore. U planu dežurstava najnovije dežurstvo stoji prvo, a „Dodaj dežurstvo”
  otvara obrazac iznad popisa. Obrazac zaglavlja, obračun sati i IORS osobe su
  u karticama.
- **Dnevna izvješća, novi izgled.** Popis ima kartice Dan i Svi i čipove
  sektora. Svi je jedan popis izvješća dionica i sektora, noviji dan prvi, a
  Dan pokazuje jedan dan sa strelicama, izvješćem sektora i izvješćima dionica.
  Izvješće dionice i izvješće sektora imaju isto zaglavlje sa stupnjem i
  stanjem predaje, a odjeljci su kartice redom Privitka 4. Brojke ljudi i
  strojeva su pločice, a nula se piše kao „—”. Obrasci obaju izvješća su u
  karticama, s kraćim natpisima polja, a puni tekst Privitka 4 stoji uz polje
  kao pomoć. Stupanj se piše punim nazivom, ne kraticom.
- **Dnevnici usluga, novi izgled.** Popis i stranica dnevnika usluga A.02 i
  A.03 su po crtežu. Rekonstrukcija je u boji upozorenja, uz list piše
  temperatura, a nalozi i listovi su na mobitelu kartice.
- **Akti, novi izgled.** Popis Rješenja i obavijesti ima čipove sektora i
  stanja, a redak otvara akt. Novi akt je jedna stranica: uz letvu je kartica sa
  zadnjim vodostajem i pragovima, a promjena letve ne briše radnju, stupanj,
  „Vrijedi od”, prognozu ni napomenu. Na stranici akta tekst stoji lijevo, a
  ovjera, slanje i poništenje desno, s koracima Nacrt, Ovjera i Slanje. Ono što
  treba vidjeti prvo stoji u traci na vrhu, a preko poništenog akta žig
  PONIŠTEN.
- **Stranica akta.** Nacrt ima karticu Ovjera koja kaže tko je akt sastavio i
  tko ga ovjerava, a ispis i sken, ispravak teksta i brisanje su u „Još”.
  Kartica Slanje kaže koliko je primatelja akt dobilo i pokazuje prvih pet, a
  ostali su pod „Još”. Poništavanje je također u „Još”. Kad ga program odbije
  jer poslije akta vrijedi kasniji akt, upisani razlog ostaje, a traka nudi da
  se otvori kasniji akt.
- **Akt na mobitelu.** Mobitel više ne pokazuje cijeli papir akta, sitan i
  dug. Ovjera ili slanje su na vrhu, a ispod njih kartica s letvom i
  vodostajem, područjem, dionicama, danom, potpisnikom i ovjerom te gumbom
  „Otvori PDF”. Tekst nacrta ispravlja se na računalu.
- **Novi akt umjesto poništenog.** Na poništenom aktu je gumb Novi akt, a novi
  akt u napomeni kaže koji akt zamjenjuje.
- **Novi akt u preventivnoj obrani.** Kad sektor nema otvoren dnevnik COP-a,
  umjesto obrasca stoji objašnjenje, a voditelj COP-a i zamjenik dobivaju gumb
  za otvaranje dnevnika. Na mobitelu piše da se akt sastavlja na računalu.
- **Akt za jedno branjeno područje.** Obavijest i rješenje više ne mogu
  obuhvatiti dionice dvaju područja. Kad je letva mjerodavna za dva područja,
  kao Batina za BP 16 i BP 34, na obrascu se bira područje, a za svako se
  izdaje zaseban akt. Prekid se veže samo na akt istog područja, a primatelji
  su samo iz područja akta.
- **Poništen akt se ne šalje.** Poništen akt i akt čiji elektronički potpis ne
  vrijedi ne šalju se, ni probno. Na poništenom aktu stoji popis adresa na koje
  je otišao prije poništenja. Ako akt treba ispraviti, izdaje se novi akt, a
  inače dežurni primateljima javlja običnom e-poštom.
- **Primatelji.** Služba upisana i u registru primatelja sektora i u službama
  po županijama, s različitim adresama, na papiru akta stoji jednom, a akt ide
  na obje adrese.
- **Očitanja.** Popis uz letvu stiže brže i stranica letve više ne skače kad se
  popis učita.
- **Vidi se da program radi.** Filtri koji se šalju čim se promijeni izbor i
  listanje popisa pokazuju traku pri vrhu. Gumbi koji znaju potrajati, kao
  razmjena s jednim računalom, pretraga lokalne mreže, uparivanje, učitavanje
  geometrije iz datoteke te „Uredi” i „Spremi” na Karti, pokazuju da čekaju.
  Greška pri učitavanju granica i naselja na karti, bočnog popisa očitanja te
  općina i naselja u obrascu dionice više ne prolazi bez poruke.
- **Protok iz naše krivulje.** Od 6. 11. 2026. Hrvatske vode za neke postaje
  na Muri i Dravi daju vodostaj bez protoka. goCOP tada protok izračuna
  krivuljom iz arhive i uz očitanje piše da je protok izračunat. Očitanja od
  6. 11. do nadogradnje ostaju bez protoka.
- **Prijava greške.** Naslov prozora je „Prijavi grešku ili predloži
  poboljšanje”.
- **Prognoze.** Upozorenja uz prognozu napisana su običnim riječima, umjesto
  dugog niza letvi i sati u jednoj rečenici.
- **Obrazac letve.** Spremanje više ne briše opis uz najviši zabilježeni
  vodostaj, npr. „(14.6.2013.)”, i ne zaokružuje koordinate ni kote nule.
- **Vodočuvarski dnevnik.** Zadatak zadan između ponoći i 2 sata više ne nosi
  jučerašnji datum.
- **Prognoza, za stručnjake.** Račun nove letve namješta se iz zapisa, i uz
  kratak niz mjerenja, a za mjeru njegove točnosti stranica još ne postoji.

## 0.0.54-alfa — 7. 11. 2026.

Bednja, Karašica i Vučica više ne mogu zaustaviti prognozu, a program ima
prijavu greške s ikonom kukca. Računala ne treba nadograditi isti dan. Prognoza
se popravlja tek kad se nadogradi računalo koje je izdaje, a prijave i njihove
slike vide se samo na računalima s ovim izdanjem.

- **Prognoza.** Kad Železnica, Kapelna ili Beničanci stanu ili kasne, prognoza
  za Dravu i Dunav ide dalje. Bednja, Karašica i Vučica računaju se zasebno,
  poslije ostalih letvi, a ostale letve za isti sat izdanja imaju iste brojeve.
  Kad vrh stane, te letve ostaju bez prognoze ili drže zadnje mjerenje, uz
  napomenu. Letve bez prognoze tada nemaju karticu na Prognozama ni mjesto na
  uzdužnom profilu.
- **MIN i MAX na karticama.** Pri prvom otvaranju Prognoza nakon pokretanja
  programa pločice su mogle pokazati samo ono što je u evidenciji očitanja, a
  ne najniži i najviši izmjereni vodostaj. Sad ih do kraja čitanja arhive, oko
  15 sekundi, nema, a stižu kad se stranica ponovno učita.
- **Podaci koji nedostaju.** Traka na Prognozama sad imenuje letve kojima na tom
  računalu nedostaju vodostaj ili protok. Letva je na popisu kad mjerenja kasne
  više od 6 sati, a u zadnjih 14 dana je još stizala. Izvoru koji javlja rjeđe
  računa se dvostruki njegov prosječni razmak, najviše 7 dana. Globalni
  administrator na Postavkama prognoze može dodati napomenu, npr. o radovima na
  izvoru, a nju vide svi na Prognozama.
- **Prijava greške.** Kukac u gornjoj traci otvara obrazac za grešku ili
  prijedlog, s jednom slikom zaslona po želji (PNG, JPEG ili WebP, najviše
  2 MB). Program sam dodaje ime i ulogu osobe, stranicu, izdanje, računalo,
  preglednik, sustav, veličinu prozora i zadnje greške stranice. Administrator
  vidi prijave u Administraciji i odgovara na njih, a osoba stanje prati na
  Profilu, pod Moje prijave. Prijava i slika idu na sva računala u mreži koja
  imaju ovo izdanje. Kad je na računalu s kojeg je prijava poslana podešena
  e-pošta, globalni administratori dobiju poruku s imenom osobe i do 1000 znakova
  teksta, bez slike. Samo ta poruka izlazi iz mreže. Slika se briše 30 dana nakon
  što je prijava riješena.
- **Dnevnik usluga.** Obrazac novog upisa više nema polje za trajanje, a polje za
  opis je veće. Radovi po satu pišu se u tekst. Stari upisi i dalje pokazuju
  trajanje.
- **Telefon.** Na uskom zaslonu izbor svijetle ili tamne teme je u izborniku, jer
  je u gornju traku došao kukac.
- **Linux.** Kopiju baze pri nadogradnji radi korisnik usluge. Ako on ne može
  pročitati bazu ili pisati u mapu `kopije`, nadogradnja staje prije zamjene
  programa i kaže što provjeriti.

## 0.0.53-alfa — 5. 11. 2026.

Očitanja i Prognoze u novom izgledu, izbor sektora i vodotoka, kartica
Vrijeme i upis vodostaja na tuđu letvu uz izvor. Baza i razmjena se ne
mijenjaju, pa računala ne treba nadograditi isti dan.

- **Očitanja.** Popis je po vodama, s čipovima Moje letve, Sektor i
  Područje; na širokom zaslonu popis stoji uz otvorenu letvu. Letva ima
  kartice Kartica, Očitanja, Historijat te Uvoz i izvoz. Zadnje očitanje je
  krupno, s kotom vode i protokom, a upis je uži dijalog. Zabilježeni
  ekstremi su pločice.
- **Prognoze, vodostaji.** Prvo se bira sektor, pa vodotok; Dunav je
  podijeljen kod Batine i Bezdana. Letva koju sektor samo prati nosi
  natpis „sektor A”. Gore je glavno upozorenje, a sva su sklopljena ispod
  letvi. Kartica letve ima oznaku „↑ pripremno od …”, dane iznad praga u
  boji faze i tuđe prognoze tirkizno. Uzdužni profil bira dan čipovima
  umjesto klizača, uz pojas od 70 % i za peti i šesti dan. Izvoz u Excel
  slijedi odabir, a uz njega je i izvoz cijelog izdanja.
- **Prognoze, vrijeme.** Nova kartica Vrijeme: regije DHMZ-a, upozorenje,
  Sada, kišomjer, kiša po slivovima i prognoza regije, za istočnu i
  središnju Hrvatsku i po danima.
- **O prognozi i Postavke** u novom rasporedu; Postavke imaju popis
  modela po branjenim područjima (uređivanje dolazi poslije).
- **Upis na tuđu letvu.** Vodostaj letve drugog sektora, dobiven npr.
  telefonom kad telemetrija ne radi, smije upisati svatko tko igdje
  upisuje očitanja, uz obavezan izvor u polju „Očitao”.
- **Belišće bez mjerenja** procjenjuje se iz Drávaszabolcsa, Osijeka i
  Donjeg Miholjca, pa dnevni model i dalje računa Belišće i Osijek.
- **Telemetrija.** Kad na Geoluxu više zapisivača nosi isti naziv, letva se
  veže na onaj koji zalijepiš u polje „Postaja na telemetriji”, a ne na
  onaj koji se zadnji javio.
- **Karta.** Okvir ispisa u zadanom mjerilu povlači se po karti; ispis
  radi i u Safariju, a legenda ispisuje i crte. Paket karte koji ne
  odgovara svom opisu više ne briše kartu koju računalo već ima.

## 0.0.52-alfa — 4. 11. 2026.

Iste kontrole na svim kartama, ravnalo, ispis Karte u mjerilu i bolji
uređivač. Baza i razmjena se ne mijenjaju, pa računala ne treba
nadograditi isti dan.

- **Iste kontrole na svim kartama.** Gore desno su puni zaslon, položaj,
  ravnalo i, na Karti, ispis. Dolje desno je stupac strelica, zuma i
  gumba Slojevi, a dolje lijevo mjerilo i zasluge. Gumb Slojevi je kvadrat
  s ikonom i više ne prekriva puni zaslon. Male karte u stranicama otvaraju
  malu ploču s podlogom, karta teritorija i sa slojevima županija, gradova,
  općina i naselja. Na niskoj karti nema strelica, a na najnižoj ni
  položaja i ravnala; puni zaslon ih vraća. Na mobitelu i tabletu ploča
  Slojeva zatvara se i povlačenjem prema dolje.
- **Ravnalo.** Mjeri udaljenost točku po točku, površinu u hektarima i
  duljinu po nasipu ili vodi između dviju točaka, s km stacionaže na
  krajevima, na primjer „od km 1+223 do km 3+363, 2,14 km po nasipu”.
  Ništa se ne sprema, a rezultat se može kopirati. Na mobitelu se karta
  pomakne pod križić, pa „Dodaj točku”.
- **Ispis Karte.** A4 do A0, uspravno ili položeno. Okvir onoga što ide
  na papir povlači se po karti, a mjerilo je obavezno: „Kao na zaslonu”
  ili okruglo, od 1 : 5 000 do 1 : 100 000, koje namjesti okvir na sebe.
  Na listu su legenda uključenih slojeva i naslov, mjerilo i sjever te
  datum, podloga i tko je ispisao. Ispisuje se kroz preglednik, na pisač
  ili u PDF.
- **Poništi i Ponovi.** U uređivaču gumbi na traci ili Ctrl+Z i
  Ctrl+Shift+Z vraćaju i ponavljaju izmjene, do 50 koraka.
- **Briši vrhove i prianjanje.** Alat „Briši vrhove” briše vrh dodirom, za
  tablet. Prianjanje se pali i gasi gumbom s magnetom, a dok se drži Alt,
  isključeno je samo za taj potez.
- **Nastavak crte i preklapanje.** Nova crta s kraja postojeće nastavlja
  je u jednu crtu. Kad se nasip dulje od 50 m poklapa s drugim nasipom,
  ploča upozori i pokaže gdje. Kad ostanu samo točke km bez crte, ploča to
  kaže i ne da spremiti.
- **Učitaj i Izvezi.** Ikone su među alatima na karti; izvoz daje GeoJSON
  ili KML za Google Earth.

## 0.0.51-alfa — 4. 11. 2026.

Crtanje na samoj Karti, područja i vodotoci po redu, retencije i
akumulacije kao površine. Baza i razmjena se ne mijenjaju, pa računala ne
treba nadograditi isti dan.

- **Crta se na Karti.** Nasipi, objekti, tokovi vode i letve crtaju se i
  ispravljaju samo na Karti, gdje se vide i susjedni nasipi i tokovi.
  Crtanje se otvara gumbom „Uredi na karti” u prozorčiću, gumbom „Ucrtaj”
  u popisu onoga što nedostaje ili gumbom „Uredi na Karti” na stranici
  objekta i vode. Te stranice sad samo prikazuju kartu i učitavaju KML ili
  GeoJSON. Ploča desno pokazuje koliko je nacrtano prema duljini nasipa po
  dionicama, na primjer „2,21 km, po dionici 2,19 km”.
- **Stacionaža iz nacrtanog.** „Generiraj stacionažu” postavi točke km na
  svaki puni kilometar i na krajeve, po želji rastegnuto na duljinu po
  dionici. Nasip nacrtan u više dijelova složi se u niz od kraja do kraja,
  a praznina između dijelova, na primjer na ušću spojnog kanala, ulazi u
  km. Kad nasip prolazi kroz više dionica, svaki dio može dobiti km svoje
  dionice. Prekidač „Oznake km” samo skriva oznake.
- **Prekini crtu i prianjanje.** „Prekini crtu” makne komad crte između
  dva klika, a nasip ostaje isti zapis u dva dijela. Nova točka i
  pomaknuti vrh lijepe se na susjedne vodotoke, nasipe i objekte, pa ušće
  kanala sjedne na tok u koji se ulijeva.
- **Letve.** Letve na Karti imaju svoju ikonu iz Administracije › Karte i
  pomiču se povlačenjem; letva bez položaja postavi se klikom na kartu.
- **Opširnije.** Uz svaki sloj stoji „opširnije”, a pogled ima dva popisa,
  „Nedostaje” i „Ucrtano”. Uz ucrtano su „Pokaži” i „Uredi”.
- **Područja.** Uz županije su gradovi i općine te branjena područja, svako
  s granicom i imenom. Gradovi i općine zadano su isključeni. Granice su
  pojednostavljene i bez imena čelnika i kontakata, pa se Karta brže
  otvara.
- **Vodotoci po redu.** Vodotoci su u slojevima: međudržavni, I. reda, II.
  reda te III. i IV. reda, s debljom crtom za veći red. Vodotok kojemu red
  nije upisan stoji u zasebnom sloju.
- **Retencije, akumulacije i jezera.** Spadaju pod Vode: u registru voda
  imaju vrstu jezero, akumulacija ili retencija i crtaju se kao površina,
  alatom „Novi poligon”, uz površinu u hektarima. Na Karti su u sloju
  „Retencije, akumulacije i jezera”.
- **Odziv na klik.** Pritisnuti gumb odmah pokaže da radi, a obrazac se ne
  šalje dvaput. Kad odgovor kasni, piše „Učitavanje traje dulje nego
  obično…”, a nakon 45 sekundi „Odgovor nije stigao. Provjerite vezu i
  pokušajte ponovno.”
- **Kanal II. reda.** Stranica kanala izvan popisa voda I. reda piše svoju
  skupinu, na primjer „kanal II. reda”, umjesto „nije voda I. reda”.
- **MIN i MAX s datumom.** Pločica vodostaja uz najniži i najviši vodostaj
  piše kad je izmjeren, na primjer „−87 cm · 14. 3. 2026.”. Letva više ne
  pokazuje stari minimum kad je noviji rekord niži.

## 0.0.50-alfa — 3. 11. 2026.

Nova stranica Karta i duljina dok se crta. Baza i razmjena se ne mijenjaju.
Karta samo čita ono što je već upisano, pa računala ne treba nadograditi
isti dan.

- **Karta.** Nova stavka u izborniku, iza Terena, za sve prijavljene. Na
  jednoj karti su nasipi, crpne stanice, ustave, brane i ostali objekti,
  vodotoci, letve i granice županija. Slojevi se pale i gase u ploči
  „Slojevi”. Na računalu je ploča desno, a na tabletu i mobitelu izlazi
  odozdo. Uz svaki sloj piše koliko ga je ucrtano, na primjer „26 od 76
  ucrtano”. Ikone se smanjuju kad se karta odzumira. Adresa stranice pamti
  položaj, podlogu i uključene slojeve, pa se poveznica može poslati
  kolegi. S Karte se zasad ne crta; crta se na stranici objekta ili
  vodotoka.
- **Što nedostaje.** Kad sloj nije sav ucrtan, ispod broja stoji „što
  nedostaje”. Klik otvara popis po branjenim područjima. Uz svaki nasip
  piše dionica, vodotok i km, na primjer „B.16.1 · kanal Travnik · kkm
  0+000 – 1+850”. Ako je vodotok ucrtan s km, uz njega se iscrtkano vidi
  približno mjesto nasipa, uz lijevu ili desnu obalu. Objekt i letva
  dobiju iscrtkani krug na svom km. Gdje mjesta nema, popis kaže zašto.
  „Preuzmi popis” sprema popis kao tablicu za Excel.
- **Duljina i površina dok se crta.** Na karti objekta i vodotoka uz
  pokazivač piše duljina crte i koliko je dodao zadnji dio, na primjer
  „1,24 km (+570 m)”. Kod površine piše površina i opseg. Broj se mijenja i
  dok se pomiče vrh.

## 0.0.49-alfa — 3. 11. 2026.

Naslovna po ulozi, te broj agregata i smjer rada crpnih stanica. Baza
dobiva dva nova stupca crpnih stanica sama pri pokretanju. Nova polja
putuju razmjenom; starije izdanje ih čuva, ali ih ne prikazuje, pa sva
računala nadograditi isti dan.

- **Naslovna po ulozi.** Naslovna više nije ista za sve. Slaže se iz
  kartica prema nacrtu novog izgleda i odlukama od 31. 10. i 1. 11. 2026.,
  pa svatko na njoj vidi svoj posao za danas. Kartica ima najviše pet
  redaka, a na mobitelu tri; zadnji redak kaže koliko je još skriveno.
  Prazna kartica kaže je li posao gotov ili podaci nisu stigli. Tko ima
  više uloga, dobiva Naslovnu one sa širim pregledom.
  - Globalni administrator, glavni rukovoditelj i voditelj Glavnog
    centra: stanje obrane, Za riješiti, letve iznad praga, vrijeme, jače
    oborine i događanja; administrator i stanje sustava i razmjene.
  - Uprava sektora: stanje svakog branjenog područja s rukovoditeljem i
    brojem vodočuvara na terenu, akti koji čekaju potpis, sektorsko
    izvješće, dnevnik COP-a i vodostaji sektora.
  - Dežurni: do kada traje smjena i tko je preuzima, Za riješiti u
    sektoru, stanje obrane po područjima, dnevnik COP-a i letve sektora
    iznad praga.
  - Rukovoditelj branjenog područja: vodočuvari s današnjim listom,
    listovi za ovjeru, nepredani listovi i prijave s terena, zadaci
    vodočuvarima, crpne stanice koje rade ili su u kvaru i ustave kojima
    se promijenila zapornica.
  - Rukovoditelj dionice: Moje dionice sa stanjem obrane, vodočuvarima
    područja i objektima, listovi za parafu, prijave, te objekti i
    vodostaji dionica.
  - Vodočuvar: današnji dnevni list, otvoreni zadaci, letve koje redovito
    očitava s gumbom „Upiši”, vrijeme područja i gumbi „Nova prijava” i
    „Nazovi”.
  - Strojar, rukovatelj i voditelj posade: crpne stanice i ustave koje
    obično očitavaju, sa stanjem i vodostajem ili gumbom „Upiši”.
  - Ovlaštenik za ugovore A.02 i A.03 i voditelj usluga: isti dnevnik
    radova, svaki sa svoje strane, s nalozima i ljudima na terenu.
  - Skladištar: stanje skladišta, sredstva izdana na teren, zadnji promet
    i, od prosinca, godišnji popis.
  - Gost i preglednik: stanje obrane, vodostaji, vrijeme i jače oborine.

  Prognoze prelaska praga, vremena za tri dana, očitanja koja nisu
  stigla, naloga strojarima ni zahtjeva za sredstva u programu još nema,
  pa ih nema ni na Naslovnoj ili stoji „U izradi”.
- **Crpne stanice: broj agregata.** Obrazac crpne stanice ima polje „Broj
  agregata”, od 1 do 20. Prazno polje znači da se broj čita iz kapaciteta
  po crpkama. Obrazac očitanja nudi onoliko polja za sate rada koliko
  stanica ima agregata, a kad se broj ne zna, tri. Očitanje zasad bilježi
  najviše tri agregata, pa stanica s više njih dobiva napomenu.
- **Crpne stanice: smjer rada.** Umjesto kvačice „Reverzibilna” obrazac ima
  polje „Smjer rada”: odvodnja, navodnjavanje, ili odvodnja i
  navodnjavanje. Stanica označena kao reverzibilna sad je „odvodnja i
  navodnjavanje”, a ostale su „odvodnja” dok ih netko ne promijeni. Kod
  stanice koja samo navodnjava Naslovna kao dovodni vodostaj pokazuje
  vanjsku stranu, a ne kanal.
- **Uvoz Baranje dopunjuje crpne stanice.** Uvoz iz evidencije BP 16
  popuni prazan kapacitet, okvirne vodostaje uključenja i zaustavljanja i
  kotu nule letve stanice. Ručno upisano ne mijenja.
- **Uzdužni profil: letva čiji je mjerni uređaj stajao.** Dok je voda ispod
  mjernog uređaja, letva tjednima pokazuje istu vrijednost. Kad se uređaj
  opet pomakne, letva je na profilu crtala udubinu, jer joj se nula
  računala i iz dana stajanja (npr. Siga i Petreš na Dunavu). Sad se nula
  računa tek od pomaka: letva nije na profilu dok ne skupi 14 dana novih
  mjerenja, a ispod crteža piše zašto.
- **Dugi popisi upozorenja na dnu stranice.** Upozorenja uz izdanje
  prognoze i popis računa sa starom zajedničkom lozinkom na stranici
  Djelatnici i dežurstva sad su na dnu. Na vrhu ostaje jedan redak s
  brojem.
- **Održavanje baze: brisanje spomenika više ne vraća obrisane zapise.**
  Gumb „Obriši spomenike” brisao je sve zapise o brisanju, a starije
  verzije istih zapisa ostajale su u knjizi, pa ih je program pri idućem
  pokretanju vratio. Sad briše samo spomenik zapisa koji u knjizi više
  nema nijednu živu verziju. Sažimanje i brisanje spomenika upisuju se u
  dnevnik programa, s osobom i brojem obrisanih verzija. Prekidač
  „Brisanje povijesti verzija” u Opcijama treba samo pri čišćenju probnog
  računala; u radu neka bude isključen.

## 0.0.48-alfa — 1. 11. 2026.

Novi izgled, prvi dio: temelj za sve stranice, te ustave i crpne stanice
spremne za povezivanje s vodotocima i letvama. Baza dobiva nove stupce sama
pri pokretanju. Nova polja ustava, crpnih stanica i očitanja putuju
razmjenom; starije izdanje ih čuva, ali ih ne prikazuje, pa sva računala
nadograditi isti dan.

- **Izbornik sa strane, gornja traka i donja traka na mobitelu.**
  Navigacija više nije u zaglavlju nad sadržajem. Na računalu je izbornik
  lijevo i može se suziti na traku s ikonama, na tabletu je uska traka koja
  se otvara preko sadržaja, a na mobitelu donja traka s pet stavki i
  ladica na „Više”. Gornja traka nosi naslov stranice, oznaku razmjene
  (zelena točka kad je sve usklađeno), zvono za događanja, pomoć, temu i
  inicijale prijavljene osobe. Modul „Dokumentacija” u izborniku se zove
  „Dokumenti”, a „Sredstva” su vlastita stavka. Radi tipkovnicom, s
  čitačem ekrana i bez skripte.
- **Boje iz jednog sustava dizajna.** Podloge, rubovi i tekst dolaze iz
  tokena dizajna, istih u svijetloj i tamnoj temi; glavnu boju i naglasak
  i dalje mijenja Administracija › Tema. Crte redovne i izvanredne obrane
  tamnije su radi kontrasta.
- **Gumbi, oznake, kartice i poruke jednaki na svim stranicama.** Gumb je
  pilula visoka 40 px (na mobitelu 48); oznake stanja imaju kut 8 px i
  slova 13 px, a oznake faze obrane točku u boji faze; kartice imaju kut
  12 px i tanki obrub bez sjene; poruke crtu u boji razine i ikonu lijevo.
- **Prijava: valovi.** Na računalu plava ploha uz prijavu nosi tihu
  animaciju valova; uz postavku sustava „smanji pokrete” je nema.
- **Plan razvoja: mobilna aplikacija nakon bete.** Dok se web ne dovrši,
  terenske uloge na mobitelu koriste web u novom izgledu; sučelje za
  mobilnu aplikaciju nastaje uz dovršene ekrane weba (Odluke (31. 10.
  2026.)).
- **Tablice stanu u karticu.** Naslovi stupaca se lome, a ikonski gumbi u
  tablici su uži, pa gumbi na kraju retka više nisu odrezani; na mobitelu se
  široka tablica lista unutar kartice. Kartica „Kiša po slivovima” kaže da
  podaci nisu dostupni umjesto da prikaže poruku baze.
- **Zapornica s postotkom otvorenosti.** Na ustavi se bira zatvorena ili
  otvorena, a uz otvorenu koliko posto (1–100). Crpna stanica s ugrađenom
  ustavom (gravitacijsko upuštanje i ispuštanje) dobiva kvačicu, pa i
  njezino očitanje nosi zapornicu. Stari zapisi „djelomično” ostaju.
- **Ustava u sklopu crpne stanice.** Na ustavi se bira crpna stanica u čijem
  je sklopu (npr. Ustava Bakanka u CS Bakanka); zapornica se tada upisuje u
  očitanju stanice. Crpna stanica s drugim vodomjerom u očitanju ima oba
  vodostaja, unutarnju stranu (kanal) i vanjsku.
- **Povezivanje ustava i crpnih stanica.** Obrazac objekta nudi vodotok iz
  registra za obje strane (uzvodno ili kanal, te nizvodno ili vanjska strana).
  Crpna stanica dobiva kvačice „Reverzibilna” (odvodnja i navodnjavanje) i
  „Ima sifon” s najnižim vodostajem vanjske strane za vakumiranje; stanje
  „sifoniranje” nudi se samo stanici sa sifonom. Nova stranica „Povezanost
  ustava i crpnih stanica” pokazuje sve te objekte s vodotokom i letvom obje
  strane i ističe što nedostaje.
- **Negativni vodostaj na iPhoneu.** Brojčana tipkovnica nema minus, pa uz
  polje vodostaja stoji gumb ± koji mijenja predznak.
- Test opoziva člana više ne ovisi o satu, pa ne pada povremeno na CI-ju.

## 0.0.47-alfa — 30. 10. 2026.

Najveće izdanje dosad: provjere prava na svim stranicama i u razmjeni među
računalima, odluke o pravima od 30. 10. 2026., nova administracija i
pokrivenost testovima 90 %. Prije nadogradnje pročitati odjeljak o
nadogradnji u `docs/INSTALACIJA.md`: najprije računalo s ključem mreže,
sva računala isti dan, lozinke sa starom zajedničkom lozinkom promijeniti
prije, sat točan na pet minuta.

- **Izvođač ne ulazi u IORS ni u obračun sati.** Izvođača koji dežura
  plaća njegova firma, a ne Hrvatske vode, pa njegova dežurstva ne ulaze u
  obračun sati centra, a on svoj IORS više ne otvara.
- **Vraćanje na starije izdanje iz ikone u traci.** Postava postavlja
  starije izdanje, najstarije 0.0.37-alfa, samo kad ga globalni
  administrator dopusti na stranici Ovo računalo i mreža, s računala s
  čvorom ili iz lokalne mreže. Dopuštenje vrijedi 30 minuta, a izdanje se
  provjerava kao i pri nadogradnji (Odluke (30. 10. 2026.)).
- **Održavanje baze: brisanje neispravnih zapisa iz knjige.** Kad u knjizi
  ima zapisa koje razmjena danas ne bi primila, npr. s vremenom iz
  budućnosti, stranica to kaže i nudi njihovo brisanje. Briše samo globalni
  administrator, s ovog računala ili iz lokalne mreže; dnevnik programa
  zapiše tko je to napravio i odakle, a zapisi se zatim obnove iz knjige.
- **Stara .db arhiva, paketi letve i novi sliv.** Računalo koje još nije u
  mreži ne uvozi staru .db arhivu, jer ona nema potpis, ni paket letve
  drugog računala; poruka kaže da računalo najprije treba primiti u mrežu.
  Vlastiti .cop paket i paket letve ugrađuje i dalje. Novi sliv u arhivi
  uvozom otvara samo globalni administrator, a ostali novu letvu uvoze u
  sliv koji već postoji (Odluke (30. 10. 2026.)).
- **Izvješće dionice kad autor više ne vodi dionicu.** Predano izvješće
  mijenja onaj tko ga je izradio. Kad on više nije rukovoditelj ni zamjenik
  te dionice, izvješće mijenja bilo koji rukovoditelj ili zamjenik dionice.
- **Izvana: više radnji traži lozinku vašeg računa.** Kroz tunel ili s
  javne adrese lozinku vlastitog računa sad traže i osnivanje mreže,
  zaborav čvora, obnova članstva, adrese i oznaka „stalno izložen”, svaka
  potvrda uparivanja, kod za prijavu izvana i potvrda adrese za PIN. Isto
  vrijedi za novog globalnog administratora, davanje i oduzimanje tog prava
  oznakom ili dužnošću uprave organizacije, te za lozinku, uključenost i
  brisanje računa koji to pravo ima. Iz lokalne mreže lozinka ne treba
  (Odluke (30. 10. 2026.)).
- **Promjene prava s drugog računala čekaju potvrdu.** Promjena zastavice,
  lozinke ili uključenosti globalnog administratora i dužnosti uprave
  organizacije vrijedi tek kad je potvrdi globalni administrator, jednom za
  cijelu mrežu, na računalu koje drži ključ mreže (stranica Stanje
  razmjene). Potvrda ili odbijanje potpiše se ključem mreže i vrijedi na
  svakom računalu čim do njega stigne razmjenom, pa se na ostalima više ne
  odlučuje. Izmjena prava napravljena na računalu s ključem mreže ne čeka
  potvrdu ni na jednom računalu. Računalo koje još nije u mreži odlučuje
  samo za sebe (Odluke (30. 10. 2026.)). Najprije nadogradite računalo koje
  drži ključ mreže: dok ono radi starijim programom, promjene prava s
  drugih računala čekaju i nitko ih ne može potvrditi. Računala koja još
  rade starijim programom potvrde čuvaju i prosljeđuju, a na pločici pišu
  da čekaju nadogradnju.
- **Primanje verzija: oznaka u sadržaju mora biti oznaka zapisa.** Zapis
  primljen s drugog računala upisuje se samo kad oznaka u njegovu sadržaju
  odgovara oznaci zapisa. Verzija s drugom oznakom ostaje zapisana i dalje
  se prenosi, ali ne mijenja podatke na ovom računalu, a u dnevniku
  programa ostaje bilješka o tome. Primljeno brisanje područja, županije,
  općine ili naselja provodi se samo kad je oznaka zapisa običan broj, bez
  vodećih nula i predznaka.
- **Nadogradnja: samo novije izdanje.** Ikona u traci nudi i postavlja
  samo izdanje novije od postavljenog, na svim sustavima. Na Linuxu
  preuzeti program mora javiti baš to izdanje, a instalacijska skripta
  pokreće se iz kopije u mapi koju piše samo root, nakon još jedne provjere
  SHA-256. Nadogradnju s 0.0.46-alfa najbolje je napraviti ručno.
- **Početne lozinke: svaki račun iz imenika dobije svoju.** Zajedničke
  početne lozinke više nema. Pri prvom punjenju iz imenika svaki račun
  dobije svoju privremenu lozinku; popis se jednom preuzme na tom računalu
  (stranica Postavljanje › privremene lozinke) i preda ljudima, a lozinka se
  mijenja pri prvoj prijavi. Popis koji nitko nije preuzeo sljedeće
  pokretanje složi iznova. U bazi je samo sažetak (Odluke (30. 10. 2026.)).
- **Početne lozinke: popis vrijedi 24 sata, a stara zajednička lozinka više
  ne otvara račun.** Popis privremenih lozinki koji nitko ne preuzme u 24
  sata od prvog punjenja program briše, uz redak u dnevniku; lozinke se tada
  daju poništenjem. Račun koji još ima staru zajedničku lozinku ne
  prijavljuje se ni iz ureda dok mu administrator ne poništi lozinku, a
  njegova već otvorena prijava prestaje. Globalni administrator takve
  račune vidi na stranici Djelatnici (Odluke (30. 10. 2026.)).
- **Provjere prava: sredstva za obranu.** Skladište i nacrt inventure
  provjeravaju se prema onome što je već upisano, a s terena se vraća i
  troši samo ono što je onamo izdao sektor skladišta.
- **Provjere prava: fotografija prijave i ovjera vlastitog lista.** Uz svoj
  nacrt prijave vodočuvar miče samo fotografiju koja je na tom nacrtu. Tko je
  uz vodočuvara i rukovoditelj ili zamjenik, svoj list ne ovjerava i svoju
  prijavu ne označava riješenom; to radi netko drugi.
- **Provjere prava: dnevnik COP-a i obračun sati.** Izvođač više ne otvara
  dnevnik COP-a ni plan dežurstava i ne piše u njih. Obračun sati vidi
  uprava centra, a izvješće o satima još i osoba sama, osim izvođača. Storno i stanje naloga mijenjaju samo upis iz
  dnevnika koji je otvoren. Ovjeren dnevnik COP-a više ne prima zapise,
  storno, ispravke ni promjenu naloga, a u dnevniku COP-a ne otvaraju se
  listovi.
- **Provjere prava: potpisi, akti i lozinke e-pošte.** Potpis e-pošte
  zadržava samo dopušteno oblikovanje, a sken potpisa ide samo u izvornik.
  Sken ovjere učitava samo onaj tko akt smije ovjeriti, tuđim očima se akt
  ne ovjerava, a nacrt drugog sektora se ne otvara.
  Lozinka e-pošte ide samo poslužitelju za koji je upisana.
- **Provjere prava: mreža izvana i uparivanje novog računala.** Izvana se
  računalo prima u mrežu, ovlast za primanje daje i oduzima, a članstvo
  opoziva samo uz lozinku računa. Dnevnik programa zapiše tko je to
  napravio i s koje adrese. Iz lokalne mreže lozinka ne treba. Uparivanje
  bez prijave iz lokalne mreže traži kod iz dnevnika, i bez Postave.
  Tuđim očima se mreža ne mijenja, a ovo računalo ne zaboravlja samo sebe.
- **Provjere prava: paketi, uvoz i postavke ovog računala.** Paket letve
  učitan s diska ugrađuje se samo potpisan, ključem ovog računala ili člana
  mreže, a pregled kaže tko ga je potpisao. Staru .db arhivu, izvore arhive
  i „Čuvaj povijest” globalni administrator mijenja samo s ovog računala ili
  iz lokalne mreže (Odluke (30. 10. 2026.)). Isto vrijedi za paket s diska
  dok računalo još nije u mreži, jer tada ne zna čiji je potpis. Gumb Makni prije micanja niza ili
  snimke korita još jednom provjeri da im datoteke i dalje nema, a s
  oglasne ploče briše se samo zapis koji se na njoj prikazuje.
- **Provjere prava: dnevnik usluge i plan dežurstava.** U dnevniku usluge
  nalog i ocjenu piše, nalog otkazuje i list za nadzor potvrđuje ovlaštenik
  za praćenje ugovora. Naslovnicu mijenjaju on i uprava, a dnevnik briše
  uprava sektora. Upis na listu koji su potvrdile obje strane više se ne
  stornira. Ovjera dnevnika COP-a traži potvrđen plan i zaključava ga;
  poslije nje plan ispravlja samo uprava centra, uz razlog. U plan ulazi
  osoba s dužnošću u sektoru centra, a iz drugog sektora uz privremenu
  dužnost u njemu (Odluke (30. 10. 2026.)). Poslovođa izvođača ne ulazi u
  plan, vrsta dnevnika usluge ne mijenja se nakon otvaranja, a svaka strana
  list potvrđuje jednom.
- **Dnevnici: nadzor bez ovlaštenika, plan po sektoru, predaja smjene
  izvođača.** Dok za program na području nema ovlaštenika za praćenje
  ugovora, nadzor u dnevniku usluge rade uprava područja i uprava sektora;
  čim ovlaštenik postoji, samo on. Plan dežurstava i dežurstva u Excel
  izvozu dnevnika COP-a vide sektor centra, uprava organizacije i globalni
  administrator. U dnevniku COP-a izvođač je samo tko danas ima dužnost
  poslovođe, a njegovu smjenu predaje uprava centra; ta smjena ne ulazi u
  plan ni u obračun sati (Odluke (30. 10. 2026.)).
- **Provjere prava: izvješća dionica, dnevni listovi, ugovori i moduli.**
  Dnevno izvješće dionice pišu i predaju samo rukovoditelj dionice i
  zamjenik; uprava ga čita i briše. Dnevni list ovjerava rukovoditelj
  branjenog područja ili zamjenik, i onaj tko je zadao zadatak na listu;
  uprava sektora i glavni rukovoditelj ovjeravaju umjesto njih uz potvrdu.
  Svoj list ne ovjerava nitko. Novu vodu iz ugovora o održavanju u registar
  dodaje uprava branjenog područja, a ugovor drugog područja se ne upisuje.
  Akti, događanja i vodočuvarski dnevnik traže Dokumentaciju; vodočuvar svoj
  dnevnik vodi i bez nje. Izvođač na zidu ne vidi dnevnik COP-a ni
  dežurstva.
- **Opoziv člana oduzima i ovlast za primanje.** Kad računalo s ključem
  mreže opozove člana, uvijek mu opozove i ovlast za primanje novih
  računala, svaku izdanu do tog trenutka, i onu za koju to računalo još ne
  zna, i kad je članu članstvo već isteklo. Program opoziv provjerava i u
  knjizi primljenih zapisa, ne samo u popisu opoziva. U popis opoziva
  ulazi samo opoziv čija oznaka odgovara sadržaju i potpisu.
- **Opozivi i ovlasti za primanje: vrijeme i prikaz.** Opoziv ključem
  mreže vrijedi i za članstvo izdano na drugom računalu, a ponovni prijem i
  nova ovlast nakon opoziva vrijede odmah. Članovi i ovlasti prikazuju se
  iz tablice i knjige, opozvana ovlast se više ne prikazuje, a računalo s
  ključem mreže upozori kad primatelj opozove člana s ovlašću (Odluke
  (30. 10. 2026.)).
- **Razgovor razmjene: ograde onoga što stiže s drugog računala.** Svaka
  vrsta poruke ima svoju najveću veličinu, a verzija koja se ne bi dala
  poslati dalje ne prima se. Od onoga što drugo računalo javi pamti se
  najviše 32 oznake mogućnosti, kratak razlog odbijanja, kratko izdanje
  programa i kratko ime računala. Sadržaj se prima samo kad ga je ovo
  računalo tražilo.
- **Vrata razmjene i tunel: mjesta po adresi i rok rukovanja.** Na portu
  razmjene i kroz tunel veze se ograđuju po adresi, a veza koja ne započne
  rukovanje u 2 s (kroz tunel 3 s) zatvara se.
- **Provjere pri uvozu: paketi, vodomjerenja i godišnjaci.** Paket arhive i
  kazalo primaju samo letvu čiji naziv vrijedi i kao naziv mape, najviše
  64 bajta. Izdavanje piše pakete samo u mapu paketa i preskače letvu koja se
  od druge razlikuje samo po velikim i malim slovima. Paket kanala (.cop)
  prvo provjeri potpis i izdavača, svaki dio čita do njegove granice, zapise
  i popis sadržaja samo do broja iz manifesta, a sadržaj uzima samo kad ga
  navodi zapis iz paketa. Tablica vodomjerenja HIS-2000 s redom ili stupcem
  izvan radne tablice ili s previše ćelija javlja grešku. Čitanje godišnjaka
  iz PDF-a staje nakon dvije minute ili kad se pregled zatvori. Kućni server
  nadogradite prvi.
- **Javni izvori vodostaja čitaju se i otvaraju samo na poslužitelju izvora.**
  Odgovori vanjskih usluga čitaju se do granice, certifikat mletva.voda.hr
  provjerava se po otisku, a poruka o prijavi na HydroView navodi samo put.
- **Ugradnja .cop paketa: samo iz iste mreže.** Računalo ugrađuje paket
  podataka samo kad ga je izdalo računalo iste mreže. Računalo koje još
  nije u mreži ugrađuje samo vlastite pakete.
- **Administracija je složena u skupine, s Prvim koracima za novi čvor.**
  Dvadeset kartica stajalo je jedna do druge, bez reda, a nijedna nije
  govorila vrijedi li postavka samo za ovo računalo ili za cijelu mrežu.
  Sad su u šest skupina, s Testnim prekidačima na dnu, a uz karticu piše
  gdje vrijedi. Dok ustroj nije gotov, administrator iznad skupina vidi
  Prve korake s kvačicama. Stranica Čvor, mreža i sinkronizacija sad se
  zove „Ovo računalo i mreža” i ima svoj odjeljak za WEB sync, a
  Sinkronizacija se zove „Stanje razmjene”. Ručna razmjena, pretraga
  lokalne mreže i provjera veze su samo ondje (Odluke (30. 10. 2026.)).
- **Žig centra je na stranici sektora, a Djelatnici imaju svoju stavku u
  izborniku.** Uprava sektora nije mogla promijeniti svoj žig, jer je bio u
  Administraciji, koju zadano ne vidi. Sad je na stranici sektora, pod
  Registri › Administrativna organizacija; kartica u Administraciji i stare
  adrese vode onamo. Djelatnici su u glavnom izborniku, a ne više u
  padajućem izborniku Registri. Rok čuvanja fotografija s terena je na
  Održavanju baze, u dijelu „Pohrana” (Odluke (30. 10. 2026.)). Adresa za
  QR kod na dokumentima zasad je na stranici Elektronički potpisi, a adresa
  u Domenskim čvorovima zove se „adresa za razmjenu”.

- **Dnevna prognoza više ne izlazi bez kiše jednom dnevno.** U prvom izdanju
  novog dana po UTC-u, zimi u 0:45, a ljeti u 1:45, dnevni model računao je
  bez kiše za sve letve, uz upozorenje da oborine nisu preuzete za svih
  dana. Prognoza kiše preuzeta je još prethodnog dana, pa je zadnjem danu
  koji model gleda falio zadnji sat. Sad se s Open-Meteo preuzima dan više.
  (#202)
- **U dnevniku programa vidi se zašto sat nije izdan.** Kad privremena
  očitanja Hrvatskih voda za idući sat u :45 još nisu stigla, prognoza tog
  sata ne izađe, a u dnevniku programa o tome nije bilo ni retka. Sad piše
  za koji je sat zadnja prognoza izdana i da za sljedeći još nema novih
  očitanja. (#202)
- **Prava u administraciji prema Odlukama (30. 10. 2026.).** Tko smije
  uređivati letvu, sad joj i unosi podatke u arhivu, gumbom „Unos u arhivu”
  na kartici letve. Dosad je do te stranice vodila samo Administracija.
  Ulaganje, izdanja i brisanje nizova ostaju globalnom administratoru, a
  drugi ih više ne vide. Stranicu „Što ovo računalo prati” mijenja samo
  globalni administrator, s tog računala ili iz lokalne mreže, a ostali je
  samo gledaju. Prognozu rukom pokreću dežurni operater, voditelj centra,
  uprava sektora i globalni administrator.

  Lozinka svugdje mora imati najmanje 10 znakova. Dosad je na profilu bilo
  dovoljno 6, a za novi račun nije bilo granice. Uprava branjenog područja
  otvara račune u svom području, ali daje samo uloge niže od svoje, npr.
  vodočuvara ili rukovoditelja dionice. Dosad je mogla postaviti i novog
  rukovoditelja ili zamjenika područja; to sad rade uprava sektora i
  globalni administrator. Takvu dužnost uprava područja i dalje može
  izmijeniti, ali je ne može produljiti ni učiniti stalnom. To pravilo
  vrijedi kad se nadograde sva računala: računalo na 0.0.46 i dalje pušta
  upravu područja da postavi upravu područja, a razmjena tu dužnost prenese
  i na ostala. U obrascu novog djelatnika i novog zaduženja uloga više nije
  unaprijed odabrana (bio je dežurni operater). Naziv sektora na popisu
  organizacije vodi na stranicu sektora, a ne više na Dionice; do njih vodi
  gumb „Dionice sektora”. Isključivanje uloge računala traži potvrdu, a na
  Stanju razmjene uz svako računalo piše koje uloge ima.

- **Karta bez interneta stiže razmjenom.** Kartu bez interneta trebalo je
  paketom `.cop` prenijeti na svako računalo. Sad ju računalo koje je nema
  dobije razmjenom, samo od sebe, dio po dio, i od računala koje je još
  preuzima. Kad se veza prekine, nastavlja od dijela na kojem je stala.
  Koliko je stiglo, piše u Administraciji › Karte. Dok je na računalu
  proglašen stadij obrane, karta stiže i šalje se samo s računalima u istoj
  lokalnoj mreži, ista kuća ili ured, a unutarnja mreža Hrvatskih voda među
  gradovima i VPN tada se računaju kao internet (Odluke (29. 10. 2026.) i
  (30. 10. 2026.)). Računalu s 0.0.46-alfa ili starijim kartu i dalje treba
  prenijeti paketom `.cop`. (#197)
- **Provjere prava: uvoz u arhivu piše samo u mapu letve.** Sliv mora biti
  obična mapa u stablu, a letva koja u stablu već stoji upisuje se u svoj
  sliv. Sliv, letva i izvor smiju imati samo slova, brojke, crticu i točku.
  Svi ZIP-ovi jednog uvoza zajedno smiju imati najviše 1000 datoteka i
  256 MB kad se raspakiraju.

- **Provjere prava: vodotok i šifra letve, novo očitanje.** Vodotok letve
  mijenja samo tko smije uređivati letvu, izmjena letve ne mijenja šifru, a
  novo očitanje identifikator dobije od programa.
- **Provjere datoteka: prevelika tablica ili slika odbija se porukom.**
  Excel izvan granica Excela, s previše ćelija ili s previše teksta više
  se ne čita. Isto vrijedi za fotografiju, žig, potpis i sken kojem bi za
  čitanje trebalo previše memorije, a vodočuvar vidi koja fotografija
  prijave nije priložena.
- **Provjere prava: uparivanje bez prijave, moduli i brojanje krivih
  prijava.** Na svježem računalu bez prijave računala se samo upare, a u
  mrežu drugo računalo prima tek prijavljeni globalni administrator.
  Računalo koje drži ključ mreže ili ovlast za primanje uparivanje bez
  prijave više ne nudi. Prognoze, izvješća, sredstva za obranu, popis
  firmi u CSV-u i ucrtavanje objekta sad traže svoj modul i kad se otvore
  izravnom adresom, a brojke podataka s početne stranice vidi samo
  prijavljeni. Zid događanja, njegov izvoz i prečaci na početnoj stranici
  pokazuju samo module koje račun vidi. Krive prijave s adresom koju javlja posrednik broje se
  odvojeno od izravnih, a prijava s javne adrese bez tunela broji se kao
  prijava kroz tunel.

- **Provjere prava: stalna uprava organizacije i registri.** Privremena
  uprava organizacije stalnoj više ne daje lozinku ni kod za prijavu
  izvana, ne uključuje ni ne isključuje joj račun i ne mijenja ni ne
  opoziva joj dužnost razine 1. To i dalje radi stalna uprava
  organizacije. Tuđim očima se lozinka, uključenost računa, zastavica
  globalnog administratora i dužnosti uprave ne mijenjaju, ni uz uključene
  upise tuđim očima. Objekt u registru uvijek dobiva
  sektor svog branjenog područja. Uprava sad može maknuti svoje mjesto rada
  s firme koja radi i drugdje. Obavijesti o djelatnicima više ne nose ime
  osobe, a granice županija i općina s kontaktima čuva samo preglednik.

- **Prijem verzija: oznaka verzije mora biti ispravnog oblika.** Razmjena,
  arhiva i COP paket primaju samo oznaku u obliku koji program sam daje, s
  vremenom najviše pet minuta ispred sata, a granica razmjene broji samo
  takve. Ostale se preskoče, a razmjena ide dalje. Stanje razmjene javi
  kad sat drugog računala odstupa.
- **Prijava i sesije.** Promijenjena ili poništena lozinka sad zatvara
  prijave te osobe i na drugim računalima, kad promjena stigne razmjenom,
  i ondje prijave koje čekaju PIN. Nakon nadogradnje svi se jednom ponovno
  prijave. Granica krivih lozinki i PIN-ova vrijedi i kad mnogo pokušaja
  stigne u istom trenutku, a krivi upisi lozinke u jednoj prijavi ne
  zaključavaju promjenu lozinke u drugoj. Otvorena stranica prestaje
  primati novosti kad prijava prestane. Prijava na ime koje ne vodi na ovo
  računalo vrijedi kao prijava izvana; na adresu, ime računala u mreži,
  localhost, upisanu javnu adresu i imena iz `[web] lokalna_imena` sve radi
  kao prije.
- **Dnevnik COP-a: ovjera ostaje kad stigne zapis s drugog računala.**
  Zapis upisan na drugom računalu nakon ovjere ostaje u dnevniku i u izvozu
  u Excel s oznakom „nastao nakon ovjere” i vremenom upisa; ispravljen ili
  storniran zapis dobije oznaku „izmijenjen” ili „storniran nakon ovjere”.
  Izmjena zaglavlja ni brisanje dnevnika s računala koje ovjeru još nije
  primilo ne skidaju ovjeru ni zapise i plan dežurstava (Odluke
  (30. 10. 2026.)).

## 0.0.46-alfa — 29. 10. 2026.

- **Karta radi i bez interneta.** Obična karta i satelitska snimka čitaju
  se s interneta, pa bez njega karte u programu ostaju prazne. Sad čvor može
  držati vektorsku kartu OpenStreetMapa na svom disku. Na karti se bira kao
  podloga „Karta bez interneta”, s nazivima na hrvatskom, svijetla ili tamna
  po temi. Globalni administrator je učitava u Administraciji › Karte:
  izvezenu `.pmtiles` na jednom računalu, a na ostalima njezin paket `.cop`,
  koji se preuzme na istoj stranici. Paket se prima samo od računala iste
  mreže. Razmjenom ide samo koja je karta zadana. Samu datoteku, za Sektor B
  oko 120 MB, treba paketom prenijeti na svako računalo. Karta se daje samo
  prijavljenima. (#172, #192)
- **Tok vodotoka crta se istim alatom kao objekt.** Karta vodotoka imala je
  stari uređivač, a tok koji još nije bio ucrtan nije se mogao nacrtati, pa
  se karta nije ni pokazivala. Sad ima isti alat kao karta objekta, s
  učitavanjem iz GeoJSON-a, a globalni administrator kartu dobije i kad toka
  još nema. Kad se tok crta na karti, spremaju se samo crte, a točke
  stacionaže, npr. rkm na Dunavu i Dravi, ostaju kakve su bile. Učitani
  GeoJSON i dalje zamijeni cijeli tok. Tok i dalje mijenja samo globalni
  administrator. Uz to naslov stranice objekta nosi ikonu svoje vrste iz
  Administracije › Karte, a ne isti znak građevine za sve vrste. (#180,
  #187)
- **Ugroženo područje cijele poddionice može vrijediti i uz nasip.** Na
  poddionici s više nasipa i istim ugroženim područjem naselja su se morala
  upisati uz svaki nasip posebno. Inače su stajala u retku „Bez nasipa”, a uz
  nasipe je pisalo 0. Sad uz svaki nasip u obrascu dionice stoji kvačica
  „Vrijedi i ugroženo područje cijele poddionice”. Nasip s kvačicom pokazuje
  svoja naselja i ona upisana za cijelu poddionicu, a nasip bez kvačice samo
  svoja. Naselja koja nisu uz nijedan nasip stajala su iznad tablice, a redak
  „Bez nasipa” pokazivao je nula ugroženih; sad su u tom retku. Izvoz dionice
  u Excel ide istim pravilom. Kvačice uključiti kad su sva računala na
  0.0.46: stariji program kvačicu briše kad sam spremi dionicu, a naselja
  ostaju. (#174, #188)
- **Objekt bez nasipa stoji uz nasipe svoje obale.** Kad je poddionica imala
  nasip uz lijevu i nasip uz desnu obalu s istim rasponom, objekti bez
  upisanog nasipa stajali su samo uz prvi nasip, a obala objekta se nije
  gledala. Sad objekt bez nasipa stoji uz nasip svoje obale čiji raspon
  pokriva njegovu stacionažu, a od više takvih uz onaj s najužim rasponom.
  Kad ih je više s jednakim rasponom, stoji uz sve. Objekt lijeve obale ide
  samo uz nasip lijeve obale, desne uz desni, a objekt bez obale ili s
  obalom LD uz najuži nasip svake obale, i kad rasponi nisu jednaki: most
  Petrova Slatina na B.15.2 stoji uz nasip l.o. i uz nasip d.o. Vuke. Obala nasipa čita se iz naziva („l.o.”, „d.o.”,
  „Lijevi…”, „Desni…”), a nasip bez obale u nazivu prima sve. Objekt čiju
  stacionažu ne pokriva nijedan nasip njegove obale ide u redak „Bez
  nasipa”. Objekt s upisanim nasipom ostaje na svom, a izvoz u Excel ide
  istim pravilom. Nasip uz kanal upisuje se kao dva nasipa, l.o. i d.o.,
  kad tako stoji u planu i GIS-u. Most, propust ili ušće, koji prelaze
  vodotok, upisuju se jednom, bez nasipa, s obalom LD (Odluke (29. 10.
  2026.)). (#190, #193)
- **Stranica nasipa i brane pokazuje mjerodavne vodomjere.** Većina nasipa
  nema svoju letvu, pa je u bloku „Vodomjer na objektu” pisalo „Objekt nema
  pridružen vodomjer”, iako svaka poddionica u planu obrane ima mjerodavni
  vodomjer. Sad nasip i brana imaju blok „Mjerodavni vodomjeri”, složen iz
  poddionica na kojima objekt stoji. Uz svaku letvu stoje voda, stacionaža,
  pragovi sa same letve, kao na stranici dionice, i oznake dionica s
  poveznicom. Ista letva na više poddionica pokaže se jednom. Nasip s
  vlastitom letvom zadržava i blok „Vodomjer na objektu”. (#189)
- **Naselju se može promijeniti broj stanovnika.** Polje je bilo samo u
  obrascu za novo naselje, pa se upisanom naselju broj nije dao ni upisati
  ni promijeniti. Sad je u retku naselja na stranici općine, uz naziv i
  poštanski broj. (#173)
- **Račun telemetrije mijenja samo globalni administrator.** Stranica
  Administracija › Telemetrija tražila je samo modul Administracija, pa je
  svatko s tim modulom mogao promijeniti ili obrisati račun kojim letve bez
  javne stranice čitaju vodostaje. Sad su stranica i spremanje samo za
  globalnog administratora, kao Izvori, Karte i Tema. (#194)
- **Testovi i sređivanje koda, bez promjene ponašanja.** Najsloženiji
  dijelovi programa, npr. potpis i pečat na PDF-u ili crtanje uzdužnog
  profila, dobili su testove i rastavljeni su na manje korake. Program radi
  kao i prije. (#175–#179, #181–#186)

## 0.0.45-alfa — 28. 10. 2026.

- **Nasipi i drugi objekti ucrtavaju se na kartu.** Objekt je dosad imao
  samo jednu točku, pa se nasip nije mogao ucrtati. Sad nosi crtu cijelog
  nasipa s točkama stacionaže, a nasip koji dijele dvije dionice ostaje
  jedan objekt. Crta se učitava iz GeoJSON-a (npr. iz QGIS-a) ili crta
  ravno na karti objekta: gumbom „Uredi na karti” dodaju se, pomiču i brišu
  točke, crte i poligoni, a nova točka na nasipu pita za km. (#164, #169)
- **Nasipi, crpne stanice, ustave i brane imaju svoje registre.** Svi su
  objekti bili na jednom popisu. Sad svaki registar ima svoju stavku u
  izborniku, svoju pretragu i adresu (npr. `/nasipi/…`); stare poveznice
  vode na novu adresu. Sifoni, pregrade i dodane vrste čep, propust i prag
  su u Ostalim objektima, pa se retci dionica imaju na što vezati. (#165,
  #167, #168)
- **Dionice idu redom brojeva.** B.34.2 je stajala iza B.34.19, jer su se
  šifre slagale kao tekst. Sad se uspoređuju po brojevima. (#166)
- **Na karti se može upaliti satelitska snimka.** Uz običnu kartu, na svim
  kartama u programu, gumbom sa slojevima gore desno. U tamnoj temi snimka
  ostaje u pravim bojama. Nasipi su narančasti, a od većeg povećanja naziv
  nasipa piše uz crtu. (#169)
- **Izgled karata bira se u Administraciji › Karte.** Za svaku vrstu
  objekta i za vodomjernu letvu bira se boja, debljina crte i ikona točke,
  a podloge se dodaju i uklanjaju, s adresom i ključem. Vrijedi na svim
  čvorovima. Točke su ikone bez kruga, a crpna stanica, sifon, čep, propust,
  prag i pregrada imaju nove ikone. Učitati se mogu i vlastite SVG ikone.
  Obična karta ovog čvora prešla je s Opcija na istu stranicu. (#170)
- **Prijava ima novi izgled.** Stranica prijave prva je prenesena iz novog
  sustava dizajna, za mobitel, tablet i računalo, u obje teme. (#163)

## 0.0.44-alfa — 26. 10. 2026.

- **WEB sync: računala koja se nikad nisu izravno razgovarala sad se
  spoje.** Uredsko i kućno računalo imali su uključen WEB sync, ali se nisu
  ni pokušali spojiti. WEB sync se pripremao samo prema računalu koje je u
  izravnoj razmjeni javilo da ga ima, a ta dva nikad nisu bila na istoj
  mreži. Sad se WEB sync pokuša i kad se ne zna ima li ga drugo računalo.
  Ako ga nema, sastajalište to odmah javi i nakon tri pokušaja par čeka 30
  minuta. Računalo koje je javilo da WEB sync nema i dalje se ne zove.
  (#158)
- **Uzdužni profil više ne nestaje do sutra.** Na kućnom serveru je nakon
  nadogradnje cijeli dan pisalo „Uzdužnog profila nema”, iako su letve imale
  i očitanja i arhivu. Profil vodostaje zadnjih 30 dana čita jednom na dan i
  pamti ih; kad to čitanje nije uspjelo, zapamtio je prazno do sutra. Sad se
  neuspjelo čitanje ne pamti, pa iduće otvaranje stranice čita iznova. Uz to
  se Excel šalje tek kad je cijeli složen, pa prekid veze usred preuzimanja
  više ne ostavlja grešku u dnevniku poslužitelja. (#157)
- **`gocop` iz instalacije Postave bez `-db` više ne pravi novi čvor.**
  Pokrenut ručno iz mape `program`, koja je u PATH-u, program je napravio
  novu bazu u `program\data`, s novim ključem i imenom, i u mreži bi se
  javio kao novo računalo. Sad bez `-db` ne kreće, nego kaže gdje su podaci
  čvora i kako ga ručno pokrenuti. Isto vrijedi za oporavak lozinke s
  konzole. (#159)
- **Kad srpski zavod nema podataka, dnevnik to i kaže.** Za Novi Sad je
  svaki sat pisalo „na stranici nema tablice očitanja — je li se stranica
  promijenila?”, a na stranici RHMZ-a stajalo je „Podaci nisu raspoloživi”.
  Sad poruka kaže da RHMZ trenutno nema podataka za postaju. (#160)

## 0.0.43-alfa — 25. 10. 2026.

- **WEB sync: dva računala iza usmjerivača razmjenjuju izravno.** Do sada
  su laptop kod kuće i računalo u uredu podatke izmjenjivali samo preko
  stalnog čvora, do 10 minuta kasnije. Sad se, kad je WEB sync uključen na
  oba, nađu preko sastajališta, probiju kućni i uredski usmjerivač i
  razmjenjuju izravno. Razmjena ide redom: najprije lokalna mreža, zatim
  živa WEB sync veza, a ako nje nema, zajedno Tailscale, upisane javne
  adrese i tunel do stalnog čvora; vrijedi prvi put koji se spoji, a
  spajanje traje najviše 45 s. WEB sync se priprema u pozadini i ništa ne
  zaustavlja; kad je spreman, razmjena kreće odmah. Prema računalu s javnim
  ulazom, kao što je kućni server, ne priprema se. Nakon tri neuspjela
  pokušaja par čeka 30 minuta, zatim do sat vremena, a pločica kaže zašto.
  Računalo s isključenim WEB syncom drugome odmah javi da ga nema. Jedan
  krug zove najviše 8 adresa istim putem, i *Provjeri vezu s računalom*
  isto. Pločica razmjene uz računalo piše „WEB sync” kad razmjena ide tim
  putem. WEB sync je i dalje zadano isključen; kako se uključuje, piše u
  uputama za nadogradnju. (#142, #144, #147, #148, #150, #154, #156)
- **Lažni skok s javne stranice više ne ulazi u bazu ni u prognozu.**
  Jedno krivo očitanje, stotine centimetara iznad prave razine, prošlo je
  kroz raspon letve i desecima centimetara dizalo dnevnu prognozu, sve dok
  ga netko nije ručno ispravio. Sad preuzimanje vrijednost koja od
  prethodne odskoči više od praga letve ne upisuje odmah, nego čeka iduće
  očitanje: kad se ono vrati na staru razinu, skok se odbacuje i broji na
  stranici letve kao „skok”, a kad ostane na novoj, upišu se obje.
  Očitanje nakon dužeg ispada uspoređuje se s iduća dva. Prag je po letvi
  iz arhive, najmanje 50 cm u satu, pa letve ispod elektrana dobiju veći.
  Prognoza isto pravilo primjenjuje na sva očitanja osim ručnih, uz
  napomenu uz izdanje. (#151)
- **Zaglavljen ili odskočen mjerni uređaj vidi se na letvi.** Kad
  automatsko očitanje stoji dulje nego što ta letva inače stoji (najmanje
  6 h), a susjedna letva iste rijeke se u to vrijeme pomaknula, u
  vrijednost se skočilo ili je ona daleko izvan uobičajenog raspona, na
  vrhu stranice letve je okvir „Mjerni uređaj je vjerojatno u kvaru”, a u
  popisu operativnih vodostaja znak uz letvu. Isto za uređaj koji odskoči
  i drži se. Kad se susjedi samo spuštaju, okvir kaže „Voda je vjerojatno
  ispod dosega mjernog uređaja”. Uređaj koji u tjedan dana barem tri puta
  lažno odskoči dobije okvir s popisom tih skokova. Ustave, crpne stanice,
  elektrane i akumulacije se ne provjeravaju. Očitanja se ne brišu. Kad
  kvar potvrđuje susjedna letva, prognoza ta očitanja ne uzima i računa
  kao da mjerenja nema; inače ih uzima, uz napomenu uz izdanje. (#155)
- **Dnevna prognoza Dunava vidi val izmjeren u Austriji.** Dnevni model
  Batine, Aljmaša, Vukovara i Iloka nije znao za val koji su Wildungsmauer i
  Achleiten već izmjerili, pa je 4.–6. dan podbacivao porast. Sad se
  prognoza pomiče prema promjeni na tim dvjema letvama u zadnja 24 i 48
  sati. Ne spušta je dok voda raste više od 5 cm na dan i ne diže je više od
  100 cm; kad je digne više od 50 cm ili kad neka od tih letvi ne javlja, to
  piše u napomeni uz izdanje. Isti ispravak dobivaju letve koje dnevni dio
  uzimaju od tih postaja. Satni lanac, Komárom i Budimpešta se ne mijenjaju.
  U provjeri na 2024.–2026. pogreška 4.–6. dana pala je s 17,8 na 16,0 cm.
  (#141)
- **Izmjena očitanja više ne mijenja njegov datum i vrijeme.** Kad se u
  postojećem očitanju ispravio samo vodostaj, obrazac je pri spremanju
  vrijeme postavljao na trenutak ispravka. Sad izmjena čuva izvorni
  trenutak, i sekunde i sat na dan pomaka sata; izmjena bez datuma i
  vremena se odbija. Novo očitanje i dalje dobiva trenutak spremanja. (#149)
- **Kraća i jednostavnija objašnjenja prognoze.** Natpis ispod uzdužnog
  profila i odjeljak na dnu stranice prognoze sad kažu samo kako čitati
  sliku i karticu, a pojedinosti su na stranici O prognozi. Kraće su i
  napomene u izvozu u Excel i nekoliko upozorenja uz izdanje. Napomena koja
  završava datumom više nema dvije točke. (#145, #146)
- **O prognozi: znanstveni radovi i literatura.** Pod Detaljima je novo
  poglavlje: radovi na kojima se temelji naš način prognoze, što koji
  potvrđuje i što iz njega primjenjujemo, te pristupi koje ne primjenjujemo
  i zašto. (#143)

## 0.0.42-alfa — 24. 10. 2026.

- **Srpska prognoza s krivim datumima više ne stoji pod krivim danom.**
  RHMZ Srbije je uz pomak sata 22.–24. 10. 2026. u tablici napisao jedan dan
  dvaput (subota 24., nedjelja 25., nedjelja 25., ponedjeljak 26. i utorak
  27. 10.), pa su njihove vrijednosti za 26.–28. 10. stajale dan prerano, a
  jedna je nestala. Takvu tablicu goCOP sad čita redom po danima, uz
  napomenu uz izdanje. Svaki drugi slijed datuma koji ne ide dan za danom, u
  srpskoj i mađarskoj tablici, sprema se samo do prvog neurednog datuma,
  ništa se ne premješta, a izdanje nosi upozorenje dok tablica ne bude
  ispravljena. Gdje RHMZ upiše „-”, granice obrane moravskih postaja više ne
  ulaze među dane prognoze. Pri prvom pokretanju novog izdanja program jednom
  ispravi stare srpske retke: dane uz pomak sata premjesti na pravi dan, a
  granice obrane spremljene kao prognoza obriše. (#139)
- **Pločica razmjene kaže kojim putem razmjena ide i zašto.** Uz svako
  računalo piše put zadnje razmjene, npr. „LAN sync, 3 ms” ili „SERVER sync,
  35 ms”, a kad razmjena ne ide boljim putem, rečenica kaže zašto. Dok je
  stalni čvor na mreži, uz računalo koje ne odgovara piše „SERVER sync,
  preko cop.primjer.hr: podaci stižu do 10 min kasnije.” Program pritom ne
  provjerava radi li to računalo, pa isti natpis stoji i uz ugašeno. Adrese i
  sirove greške razmjene više nisu na pločici. Vidi ih samo globalni
  administrator, na stranicama Sinkronizacija i Čvor, mreža i
  sinkronizacija; drugi s modulom Administracija više ih ne vide, a nemaju ni
  gumb *Pretraži lokalnu mrežu*. (#133, #136)
- **Članstvo u mreži i ovlast za primanje imaju rok koji se vidi i obnavlja
  samo.** Rok piše u Administraciji, na stranici Čvor, mreža i
  sinkronizacija, pod Mreža, a pločica upozorava 30 dana prije isteka.
  Članstvo vrijedi godinu dana, ovlast za primanje dvije. Računalo kojem rok
  ističe samo zatraži obnovu uz uspješnu razmjenu, a globalni administrator
  može je zatražiti i gumbom *Obnovi članstvo*. Novo članstvo izda računalo
  koje prima nova računala kad do njega stigne zahtjev, a ovlast samo
  računalo s ključem mreže. Isteklo članstvo vrijedi za razmjenu još 30 dana,
  ali u tom roku računalo ne prima druga računala; nakon toga računalo treba
  ponovno primiti u mrežu. (#130)
- **E-pošta o roku i šifrirana kopija ključa mreže.** Globalni
  administratori čija adresa smije primati PIN dobiju e-poštu kad članstvu
  ili ovlasti nekog računala ostane manje od 30 dana ili istekne, i za svaku
  spremljenu ili učitanu kopiju ključa mreže (tko, na kojem računalu, kada).
  Kopiju na računalu s ključem mreže sprema globalni administrator gumbom
  *Spremi šifriranu kopiju*, uz posebnu lozinku od najmanje 12 znakova;
  preglednik preuzme datoteku koju treba spremiti na hladni disk, a lozinku
  program ne pamti. Drugo računalo iste mreže kopiju učita gumbom *Učitaj
  kopiju ključa* i od tada i ono prima nova računala. Oboje samo s tog
  računala ili iz lokalne mreže. (#131)
- **Globalni administrator vidi što je odbijeno.** Na stranici
  Sinkronizacija vidi zadnjih 7 dana: veze koje vrata razmjene nisu pustila,
  razmjene koje je ovo računalo odbilo, odbijenice drugih računala i ono što
  ovaj program ne razumije, bez adresa i sadržaja. Svako računalo pokazuje
  samo svoj zapis. Kad poznato računalo u zadnja 24 sata zove ovo, a ovdje
  nije član, to piše na pločici, koju vide svi prijavljeni. (#129)
- **Pronalaženje u lokalnoj mreži je brže i otpornije.** Proba ide tri puta
  i završi čim se jave tražena računala, a jedno pronalaženje vrijedi za sve
  razmjene u krugu. Računalo na probe odgovara samo iz mreža na koje je
  spojeno, a kad odgovaranje stane, samo se ponovno pokrene (to piše samo u
  dnevniku). Mostovi Dockera, libvirta, Hyper-V-a i WSL-a, mostovi i VPN na
  macOS-u i Tailscale više se ne vide kao lokalna mreža; VirtualBox, VMware
  i neke VPN-ove program još ne prepoznaje. (#128)
- **Prvi dio WEB synca: provjera mreže i prijava kod sastajališta, zadano
  isključeni.** Uz `[povezivost] web_sync_prijava = true` računalo otvori UDP
  port 4713 i pita dva STUN poslužitelja (Googleov i Cloudflareov) kojom ga
  javnom adresom vide; na vatrozidu za to ne treba otvarati ništa. Stalni
  čvor uz `posluzi_sastajaliste = true` postaje sastajalište, a ostala
  računala uz `sastajaliste` i `sastajaliste_cvor` prijave se kod njega
  preko njegove web adrese i drže vezu, i nakon buđenja i promjene mreže.
  Prijava za WEB sync mora biti uključena na svima, i na sastajalištu.
  Sastajalište prima najviše 64 računala, a s iste javne adrese 8. Pločica
  kaže kod koga je računalo prijavljeno, a na stalnom čvoru koliko je
  računala prijavljeno. Kopiju istog goCOP-a na drugom računalu sastajalište
  odbija i javlja na oba. Podaci tim putem još ne idu; izravnu vezu donosi
  iduća faza. (#127, #132, #134, #136, #138)
- **Prekidač WEB synca pri padu.** Ako se program prekine dok WEB sync radi
  i idući put opet se prekine u prvih 10 minuta rada, sljedeće pokretanje
  kreće bez WEB synca, a pločica to kaže. Na stalnom čvoru tada ne radi ni
  sastajalište. Globalni administrator ga ponovno uključuje gumbom *Ponovno
  uključi WEB sync* u kartici *Ovaj čvor*, s tog računala ili iz lokalne
  mreže; WEB sync proradi kad se čvor ponovno pokrene. (#132)
- **Gumbi Provjeri vezu i Provjeri vezu s računalom.** *Provjeri vezu* u
  kartici *Ovaj čvor* izmjeri mrežu ovog računala, i kad je WEB sync
  isključen. Blok *Dohvatljivost ovog računala* na stranici Sinkronizacija
  pokazuje ishod zadnje provjere: javnu adresu, adrese koje bi WEB sync
  nudio, koje ne nudi i zašto. *Provjeri vezu s računalom* nazove svaku
  adresu koju ovo računalo zna za izabrano računalo i za svaku kaže kako je
  prošlo, bez razmjene podataka; radi samo za članove mreže. Gumbe vidi i
  pokreće samo globalni administrator, s tog računala ili iz lokalne mreže.
  (#135, #137)

## 0.0.41-alfa — 22. 10. 2026.

- **Kiša ulazi u satni lanac Dunava.** Lanac Dunava nije vidio kišu: vrh
  (Wildungsmauer) drži zadnje mjerenje, pa su Komárom, Budimpešta i Mohács
  pri porastu od kiše kasnili za Batinom, koja uz lanac ima i dnevni model.
  Sad Komárom i Budimpešta imaju dnevni model s kišom (gornji Dunav i
  Morava; Váh, Hron i Ipeľ), a lanac na njima miješa oba modela, pa kišu
  nose i sve letve nizvodno (oznaka ds). Na 2024.–2026. s pravim
  prognozama kiše Batina za 96 sati griješi 16,2 cm umjesto 18,9, a kad
  voda raste 23,3 umjesto 28,5. Kad kiša padne nakon suhih dana, prognoza
  zna biti previsoka, kao i dosad dnevni model Batine. Novi dnevni model
  program nauči sam pri prvom izračunu nakon nadogradnje (Odluke (22. 10.
  2026.)). (#125)
- **Letve između dunavskih postaja prate susjede.** Siga, Petreš,
  Bogojevo, Dalj, Sotin i Mohovo te mađarske letve od Esztergoma do
  Mohácsa nemaju dnevni model, pa na uzdužnom profilu nisu rasle sa
  susjedima. Sad dnevni dio posuđuju od susjeda, prema položaju na rijeci
  (oznaka p). Uz p raspon je procijenjen iz susjeda, a protok daje krivulja
  letve gdje je ima. (#124, #125)
- **Srpske letve s našom prognozom pokazuju isto što i letve s kojih se
  prenose.** Bezdan, Apatin i Bačka Palanka dobivaju ugađanje kao Batina i
  Ilok (oznaka ds). (#124)
- **Uzdužni profil Dunava kreće od Komároma.** Nagybajcs i Wildungsmauer
  imaju samo satni lanac, pa bi na profilu Komárom rastao sam; u tablici
  prognoza i dalje stoje. (#124, #125)
- **Stranica O prognozi i slika lanca** opisuju kišu u lancu i letve koje
  prate susjede. (#124, #125)

## 0.0.40-alfa — 22. 10. 2026.

- **Prognoza više ne ovisi ni o jednoj tuđoj prognozi.** Komárom je vodila
  mađarska prognoza, a Wildungsmauer austrijska. Austrijska je 21. 10.
  nestala preko noći, kad je Donja Austrija ugasila svoje stranice.
  Provjera je pokazala da mađarska prognoza našim letvama na Dunavu donosi
  najviše nekoliko centimetara na 96 sati, a u dnevnoj tablici ništa. Sad
  lanac računa sve sam, a mađarska, austrijska i srpska prognoza stoje uz
  našu samo radi usporedbe (Odluke (22. 10. 2026.)). Letenye budućnost
  dobiva samo iz našeg dnevnog modela, a bez njega drži zadnje mjerenje, uz
  upozorenje. (#115)
- **Na Dunavu satni lanac i dnevni model zajedno.** Na Batini, Aljmašu,
  Vukovaru i Iloku prognoza do 96. sata više ne prelazi s jednoga na drugi,
  nego ih uzima otprilike pola-pola, pri svakom vodostaju. Tako je
  izmjereno točnije, i na živim izdanjima i na valovima od 2012. U vrhu
  vala 3. dan Batina pokaže nekoliko centimetara više. Na Dravi ostaje
  prijelaz s jednoga na drugi (Odluke (22. 10. 2026.)). (#118, #119)
- **Uz svaku vrijednost prognoze stoji slovo** koje kaže iz čega je: s satni
  lanac, d dnevni model, ds oboje zajedno, p susjedi. Slovo s u drugoj boji
  znači da dnevnog modela u izdanju nema. U Excelu je slovo uz broj, a
  ćelija ostaje broj. (#118, #119)
- **Graf i tablica pokazuju isto.** Graf u Excelu držao je satni lanac do
  96. sata pa skočio na dnevni model, iako ga tablica uzima ranije, pa su se
  graf i tablica dan-dva razilazili. Sad tablica, uzdužni profil, graf letve
  i graf u Excelu čitaju isti niz: u 7 h svakog dana to je broj iz tablice,
  a između dana koje daju različiti modeli crta postupno prelazi s jednoga
  na drugi. Graf letve sad seže do kraja šestog dana. U Postavkama prognoze
  jedan je izbor modela umjesto tri. Šesti dan ima vrijednost i kad je
  izdanje bilo danju (Odluke (22. 10. 2026.)). (#117)
- **Novo Virje, Szentborbás, Vrbovka, Moslavina i Drávaszabolcs prate
  susjede u danima unaprijed.** Te letve nemaju dnevni model s kišom, pa su
  im dani ostajali ravni dok su Botovo, Terezino Polje i Donji Miholjac
  rasli. Sad se njihovi dani od 2. do 6. računaju iz onoga što pokazuju
  susjedi, prema položaju na rijeci (oznaka p). Prate susjede i kad
  najavljeni porast ne dođe. U Postavkama prognoze to se može isključiti.
  (#116)
- **Na visokoj vodi dnevni model na Dravi preuzima ranije.** Botovo od 2.
  dana (prije 5.), Donji Miholjac od 3. (prije 4.), Belišće od 4. (prije
  5.). (#116)
- **HE Dubrava i HE Varaždin opet imaju model ispuštanja za veliku vodu.**
  Režim velike vode uči se samo kad u zadnje dvije godine ima barem sto sati
  velike vode za ocjenu. Te dvije elektrane imale su ih 98, pa je režim
  tiho otpao i vrh Drave je pri velikoj vodi držao zadnje istjecanje. Sad
  se ocjena tada uzima na zadnjih sto sati velike vode. Na valovima od
  2014. to lanac Botova popravlja na svim dosezima. Kad režima ipak nema,
  to piše u izvještaju „Pripremi model” i na kartici vrha (Odluke (22. 10.
  2026.)). (#122)
- **Stranica O prognozi je kraća.** Na vrhu piše kako čitati prognozu
  (vrijednost, raspon, oznake, boje faza), a odmah ispod je grafički
  prikaz lanca. Formule, provjere i povijest izmjena sklopljeni su pod
  „Detalji”, a zastarjeli odlomci o tuđim prognozama kao vrhu lanca su
  izbačeni. (#119, #121)
- **Raspon prognoze više ne pada na nulu gdje krivulja protoka prestaje.**
  Pri maloj vodi protok je skakao iz sata u sat između raspona bez širine i
  širokog raspona, a donji rub protoka znao je pasti ispod nule. (#110)
- **Vodostaj iz protoka više ne zapinje na rubu krivulje.** Na Ludbregu je
  prognoza vodostaja pri maloj vodi stajala na istom broju, a Tuhovec
  prognozu vodostaja nije imao. (#111)
- **Model prognoze uči se na istim satima na kojima radi.** Za letve koje
  se očitavaju češće od jednom na sat učenje je uzimalo zadnje očitanje u
  satu, a živa prognoza najbliže punom satu. Nakon nadogradnje treba
  jednom pokrenuti „Pripremi model”. (#112)
- **Ugašen tuđi izvor više ne izgleda kao promijenjen oblik datoteke.**
  Dnevnik sad kaže da je izvor vratio web-stranicu umjesto datoteke i
  navodi njezin naslov. (#109)
- **Vodostaji i prognoza osvježavaju se svaki sat u istoj minuti**, a ne
  od trenutka pokretanja programa. (#91)
- **Mađarska vodoprivreda kao izvor arhive.** Nizovi Mađarske
  vodoprivrede (DDVIZIG) imaju ime i stoje među ovjerenim izvorima. Uvoz
  krivulja protoka prima i datoteku krivulja u obliku arhive, s izvorom i
  napomenom iz datoteke. (#102)
- **Razmjena se priprema za vezu preko interneta (WEB sync, korak F0).** Za
  korisnika se ništa ne mijenja, a s računalima 0.0.37–0.0.39 razmjena ide
  kao i prije. Novo je ovo:
  - računala s različitim imenom protokola ne razmjenjuju podatke, pa se
    prava mreža (`gocop`) i testna simulacija (`gocop-sim`) ne mogu
    pomiješati; kopirana mapa podataka s drugim imenom ne kreće
    (Odluke (21. 10. 2026.));
  - adrese koje računalo nauči ostaju samo na njemu i ne stvaraju nove
    verzije zapisa računala;
  - tunel se spaja istim putem kao razmjena na portu, a računalo koje
    zove ne šalje svoj certifikat strani s drugim ključem.
  (#103, #104, #106, #108, #113)
- **Zahvale** sad navode Mađarsku vodoprivredu i Republički
  hidrometeorološki zavod Srbije. (#100)
- **Upute:** kratak opis razmjene među računalima; primanje na daljinu
  ostaje uključeno, a o početnoj lozinki piše točnije. Plan razvoja
  navodi pregled knjige verzija i manje mjesta na disku. (#92, #98, #114)
- Testovi su četiri puta brži, a nekoliko testova koji su padali sami od
  sebe sad prolazi stabilno. Provjera javnog teksta gleda i `docs/`.
  (#93, #94, #95, #96, #97, #101, #105, #107)

**Nakon nadogradnje** računala koje izdaje prognozu jednom pokrenuti
„Pripremi model” (#112, #122). **Prije povratka na 0.0.39-alfa** zaustaviti sve
instance `gocop-sim`, jer 0.0.39-alfa ne provjerava ime protokola.

## 0.0.39-alfa — 18. 10. 2026.

- **Član mreže više ne može podmetnuti ključ drugog računala.** Član mreže
  mogao je drugim računalima poslati zapis o trećem računalu sa svojim
  ključem i adresom. Razmjena je tada išla s njim kao da je on to treće
  računalo, i izravno i kroz tunel. Slično je bilo s članstvom: obični član
  mogao je krivotvorenim članstvom isključiti drugo računalo iz razmjene, a
  ovlašteni primatelj članstvom pod tuđim imenom preuzeti to ime. Za to je
  trebao izmijenjen program ili ručni upis u bazu. Sad program ključ
  računala uzima samo iz članstva koje vrijedi: s ispravnim potpisom, bez
  isteklog roka i bez opoziva. Kad pod istim imenom vrijede dva članstva s
  različitim ključem, vrijedi prvo izdano, a dnevnik programa javi da pod
  tim imenom valjano članstvo imaju dva računala. Ovlašteni primatelj s
  izmijenjenim programom i dalje može preuzeti ime računala koje je
  primljeno nakon što je on dobio ovlast; protiv toga pomaže samo
  oduzimanje ovlasti za primanje. Opoziv imena ukida sva članstva pod tim
  imenom. Podmetnut zapis računala još može promijeniti adrese i tako
  usporiti vezu s pravim računalom, ali razmjena više ne ide s krivim.
  Zaštićeno je samo računalo s 0.0.39-alfa.
- **Potvrđen upis ostaje i kad se računalo sruši.** Kad se računalo
  srušilo ili mu je nestalo struje, mogli su nestati zadnji upisi koje je
  program već potvrdio. Ovjeren akt koji je već poslan e-poštom ili
  ispisan vratio bi se u nacrt, a njegov broj dobio bi sljedeći ovjereni
  akt. Gradnja arhive vodostaja nije čekala disk, pa je nestanak struje
  usred gradnje mogao pokvariti cijelu arhivu. Popis izdanih paketa arhive
  mogao se vratiti na stariji, pa bi sljedeće izdanje pod istim brojem
  imalo drukčiji sadržaj, a računala koja taj broj već imaju ne bi ga
  uzela. Novi ključ računala ili mreže mogao je ostati prazna datoteka,
  iako su ga druga računala već upoznala. Sad program svaki upis u svoje
  baze potvrdi tek kad ga disk zapiše. Na Linuxu i Windowsu baza bi tako
  trebala podnijeti i nestanak struje, ali to nije ispitano. Na Macu baza
  podnosi samo pad sustava: nestanak struje ili prisilno gašenje i dalje
  mogu odnijeti zadnje upise, pa i pokvariti bazu, jer Mac pri zapisu baze
  ne prazni predmemoriju samog diska. Ključeve, pakete i popis izdanih
  paketa program sad spremi na disk prije nego ih upotrijebi. Na Windowsu
  to nije sasvim zajamčeno: nestanak struje odmah nakon izdavanja još može
  vratiti stari popis izdanih paketa.
- **Računalo koje ne čuva sva tuđa očitanja više ih ne dobiva iznova.**
  Računalo s upisanom postavkom „Povijest tuđih očitanja (mjeseci)”, npr.
  terenski laptop, starija tuđa očitanja ne čuva. Svakom razmjenom ipak ih
  je dobivalo iznova i odmah bacalo. Kad ih je od istog računala za isto
  područje i godinu bilo 5000 ili više zaredom, razmjena je ondje zapela, pa
  nije stizalo ni ono iza njih, a pločica razmjene stalno je pisala „prima
  se još”. Sad računalo pošiljatelju javi dokle je odbacilo ono što mu je
  poslao, pa mu pošiljatelj šalje samo novije. To se pamti samo dok program
  radi. Nakon ponovnog pokretanja, kad se promijeni što računalo čuva ili
  prati, ili kad pošiljatelj poslije dobije starije očitanje, npr. ugradnjom
  .cop paketa ili stare .db arhive, stara očitanja stignu još jednom. Isto
  se dogodi jednom na dan, kad zapamćeno istekne, i katkad na prijelazu
  mjeseca. „Šalje se još” na računalu pošiljatelja više ne broji ono što je
  drugo računalo javilo da je odbilo. „Prima se još” na svakom računalu
  gleda samo ono što ono prati. Od računala na 0.0.38-alfa stara očitanja i
  dalje stižu svakom razmjenom, dok se ono ne nadogradi.
- **Očitanje se više ne gubi kad putuje preko računala koje ne čuva sve.**
  Računalo s upisanom postavkom „Povijest tuđih očitanja (mjeseci)” drugima
  je predavalo niz s rupom: starija tuđa očitanja nije imalo, a novija jest.
  Računalo koje je od njega primilo takav niz mislilo je da ima sve, pa mu
  autor ono što nedostaje više nije slao, a rupa je išla dalje. Isto je bilo
  s nizom primljenim ugradnjom .cop paketa ili stare .db arhive. Sad svako
  računalo trajno pamti koja je tuđa očitanja izostavilo i što mu nedostaje,
  a uz poslane podatke javi za koji dio ne jamči. Isti zapis ide i u .cop
  paket kanala i u staru .db arhivu. Primatelj taj dio traži od računala
  koje ga ima cijelog. Kad računalo poslije zaprati letvu ili produlji
  razdoblje, zatraži i starija očitanja koja je dotad izostavljalo. Pločica
  razmjene upozorava u dva slučaja: kad je postavka upisana, a neko računalo
  u mreži ima stariji program ili s njim ovo računalo od nadogradnje još
  nije razmijenilo podatke, i kad od nekog računala dulje od dana možda
  nedostaju starija očitanja. Niz s rupom koji je neko računalo primilo
  prije nadogradnje ostaje takav.
- **Kota nule snimke korita više ne gubi decimale.** HIS-2000 kotu nule
  letve zna pisati decimalnim zarezom, npr. 85,21. Gradnja arhive čitala
  je takvu kotu kao 85 m, pa su na crtežu korita na stranici letve voda i
  crte stupnjeva obrane stajale prenisko, za decimalni dio kote, do gotovo
  jednog metra. Sad gradnja čita i decimalni zarez. Snimke koje su već u
  arhivi ispravljaju se tek kad se njihova letva ponovno izgradi, kako
  piše pod Nadogradnjom. Snimka u čijem se zaglavlju vodostaj ili kota
  nule ne da pročitati kao broj sad zaustavi gradnju, a poruka kaže koja je
  to datoteka. Dosad se tada upisivala nula, kao da je izmjerena.
- **Greška pri zapisu ili čitanju više ne prolazi tiho.** Na nekoliko mjesta
  program nije gledao je li zapis ili čitanje uspjelo, pa je radio dalje s
  nepotpunim ili krivim podacima. Uvoz hidrološkog godišnjaka RHMZ Srbije
  koji nije mogao zapisati cijeli niz, npr. jer je disk pun, javio je da je
  niz zapisan, a gradnja ga je poslije čitala kao cijeli. Sad uvoz javi
  grešku i nepotpun niz makne. Kad čitanje naziva iz registara uz dionicu
  nije uspjelo, dionica se prikazala bez njih, a brana bi u izvozu dionica
  izašla kao nasip. Sad program javi grešku. Kad se pri upisu novog niza u
  stablo starija datoteka istog niza nije dala maknuti, npr. jer je bila
  otvorena u Excelu, gradnja je obje čitala kao jedan niz. Sad program
  upozori koju datoteku treba maknuti ručno, a posao ide dalje. Dok je ne
  maknete, gradnja i dalje čita obje. Kod kišomjera, čija mjerenja program
  sam ulaže u arhivu, upozorenje je samo u dnevniku programa.
- **goCOP se skriva od tražilica.** Ništa nije priječilo tražilici da
  stranicu za prijavu uvrsti u rezultate čim negdje nađe adresu čvora. Sad
  svaki odgovor programa nosi oznaku da ga tražilica ne uvrsti, ne prati
  poveznice i ne čuva kopiju. `robots.txt` tražilici dopušta samo ulaz i
  prijavu, gdje tu oznaku vidi, a sve ostalo zabranjuje. Postavke za to
  nema, skriveno je uvijek. Prijavu to ne zamjenjuje. Razmjena kroz tunel
  radi kao i prije.
- **Upozorenje kad na disku ostane malo mjesta.** Program nije javljao kad
  se puni disk s bazom, arhivom, stablom izvornih datoteka ili paketima. Sad
  te diskove pogleda svakih deset minuta. Kad na nekom ostane manje od 10 GB
  ili manje od 10 % diska, pločica razmjene na naslovnoj kaže na kojem
  računalu, koliko je mjesta ostalo i što učiniti. Isto upozorenje stiže
  e-poštom, jednom na dan dok mjesta bude malo. Primaju ga osobe koje su na
  tom računalu spremile lozinku sandučića, svaka sa svog računa na svoju
  adresu. Kad slanje ne uspije, program ga ne ponavlja u sljedeća 24 sata,
  da poslužitelj e-pošte ne zaključa račun zbog krive lozinke. Razmjena zbog
  malo mjesta ne staje.
- **Stablo izvornih datoteka i paketi ne počinju iznova kad program radi iz
  druge mape.** Relativne putanje u postavkama `podaci` i `pakete` računaju
  se od mape iz koje je goCOP pokrenut. Pod Postavom je to mapa baze, pa
  računalo koje se prije pokretalo iz druge mape više nije vidjelo ni
  stablo ni izdane pakete. Uvoz bi tada pisao u novo, prazno stablo, a
  izdavanje bi krenulo od prvog broja. Jedini trag bila je sitna poruka na
  stranici Unos u arhivu. Sad dnevnik programa pri pokretanju upiše pune
  putanje stabla i paketa, a Unos u arhivu kaže koja se mapa traži, da je
  nema i što upisati u postavke. Upis u stablo, uvoz izvora i izdavanje
  odbiju se kad relativne mape nema, a mapa istog imena stoji jednu razinu
  iznad mape iz koje je goCOP pokrenut. U svim ostalim slučajevima mapa
  nastaje kao i prije.
- **Kriva očitanja s popisa kvarova ne vraćaju se novim uvozom.** Kriva
  očitanja telemetrije, npr. kad mjerilo zapne ili nasjedne pri maloj vodi,
  dosad su se ručno selila u zasebne datoteke s nastavkom `-kvar`. Svaki novi
  uvoz telemetrije napiše izvornu datoteku iznova, pa bi se kvar tiho vratio
  u spojeni niz i u prognozu. Sad gradnja arhive čita popis kvarova, datoteku
  `kvarovi.csv` u stablu izvornih datoteka: letva, izvor, veličina, od i do
  te po želji raspon vrijednosti. Takve retke gradnja sama odvoji u
  isključeni niz s nastavkom `-kvar`, a ispis gradnje kaže koliko ih je
  odvojeno. Kad se redak makne s popisa, očitanja se vraćaju u svoj niz.
  Redak popisa koji se ne da pročitati zaustavi gradnju, a poruka kaže koji
  je to redak.
- **Jedan neispravan zapis više ne odbija sve što je stiglo.** Kad je među
  primljenim zapisima bio jedan bez oznake, vrste ili identifikatora,
  računalo je odbilo sve što je u toj razmjeni stiglo, i tako svakom
  razmjenom. Ugradnja .cop paketa ili stare .db arhive s takvim zapisom
  pala je. Sad se takav zapis preskoči i upiše u dnevnik programa, a ostali
  se upišu. Računalo s 0.0.39-alfa takav zapis ni ne šalje.
- **Računala na početku razmjene javljaju što razumiju.** Zato nove poruke
  iz ovog izdanja idu samo između računala koja ih oba razumiju, a s
  0.0.38-alfa razmjena ide kao i prije.
- **Pločica razmjene kaže koliko zapisa čeka nadogradnju.** Kad stignu
  zapisi koje ovaj program još ne razumije, pločica razmjene pisala je imena
  tablica i broj verzija, a o drugim računalima ništa. Sad kaže koliko je
  zapisa stiglo, npr. „Stiglo je 120 zapisa koje ovaj program još ne
  razumije. Primijenit će ih nakon nadogradnje goCOP-a.” Kaže i koliko ih
  čuva svako računalo s kojim ovo izravno razmjenjuje podatke, npr. „Windows
  čuva 120 zapisa koje će primijeniti nakon nadogradnje.” Kad taj broj nije
  javljen danas, redak kaže kad je javljen. Računalo na 0.0.38-alfa broj ne
  javlja, pa uz njega toga retka nema. Između 0.0.38-alfa i 0.0.39-alfa
  takvih zapisa nema, pa se ti redci prvi put mogu pojaviti uz sljedeće
  izdanje. Upozorenja, poruke i Pomoć sad govore o nadogradnji, a ne o
  ažuriranju.
- **Napomena uz izvor RHMZ-a navodi i Bačku Palanku.** Napomena uz izvor
  `rhmz` govorila je o Bezdanu, Apatinu i Bogojevu do 2022. Sad navodi i
  Bačku Palanku i godine do 2025. Brojke u arhivi se ne mijenjaju. Računalo
  koje arhivu već ima zadržava staru napomenu. Novu može upisati globalni
  administrator u polje Napomena na stranici Izvori arhive.
- **Upute su sređene.** README je kraći. Upute u mapi `docs` imaju kazalo
  i četiri dijela: o aplikaciji, instalacija, plan razvoja i kvaliteta
  koda. Nove su upute za prvo pokretanje i opis uloga u programu.
- **Nadogradnja.** 0.0.39-alfa radi uz 0.0.38-alfa: nove poruke razmjene
  idu samo između računala koja ih oba razumiju, a 0.0.38-alfa nova polja
  zanemari, pa je razmjena s njom kakva je i bila. Ispravak ključa iz prve
  stavke štiti samo nadograđeno računalo, pa stalna računala nadogradite
  odmah, a ostala čim mogu. Dok u mreži ima računala na 0.0.38-alfa,
  nijedno računalo ne smije imati upisanu postavku „Povijest tuđih očitanja
  (mjeseci)” (`[vodostaji] povijest_mjeseci` u `gocop.toml`), ni novi
  terenski laptop, iako mu program uz polje nudi 12 mjeseci. Stari program
  ne zna koja su očitanja izostavljena, pa bi se mogla izgubiti. Postavku
  isključuje globalni administrator upisom 0 na stranici „Što ovo računalo
  prati”, s tog računala ili iz lokalne mreže, i zatim ponovno pokrene
  program; do tada postavka i dalje vrijedi. Računalo koje tu postavku već
  ima ne isključujte prije nadogradnje: nadogradite ga nakon stalnih
  računala, s još upisanom postavkom, i pokrenite. Zatim upišite 0 i
  ponovno ga pokrenite, pa od stalnih računala zatraži starija očitanja koja
  je dotad izostavljalo. Isključi li se postavka još na 0.0.38-alfa, tom
  računalu ta očitanja trajno nedostaju, a da to nigdje ne piše. Računalu
  na 0.0.38-alfa ne šaljite staru .db arhivu, nego .cop paket: arhivu
  uveze, ali ne vidi što u njoj nedostaje. Na računalu koje gradi arhivu
  ili izdaje pakete nakon nadogradnje pogledajte u dnevniku programa retke
  „Stablo arhive” i „Mapa paketa”. Snimke korita s kotom nule pisanom
  zarezom ostaju u arhivi krive dok se njihova letva ponovno ne izgradi.
  Na računalu koje gradi arhivu zato nakon nadogradnje ponovno izgradite
  takve letve: letvu izgradi svaki upis za nju pod Unos u arhivu, npr.
  ponovni uvoz njezinih snimki korita. Zatim im izdajte nove pakete, da
  ispravak stigne i na druga računala. Kako se takve snimke prepoznaju i
  kako se vratiti na 0.0.38-alfa, piše u administratorskim uputama, u
  odjeljku o nadogradnji.

## 0.0.38-alfa — 14. 10. 2026.

- **Brisanje s računala ne dira ono što je nastalo na njemu.** Na
  stranici „Što ovo računalo prati” gumbi „Obriši s računala” i „Makni i
  obriši” brisali su sve iz te vrste, područja i godine, i zapise, PDF-ove
  i fotografije nastale na tom računalu. Laptop bez veze tako je mogao
  izgubiti list koji još nije stigao u ured. Sad se briše samo ono što je
  stiglo s drugih računala. „Makni” uz pravilo samo makne pravilo, a
  „Makni i obriši” više nema. Uz „Obriši s računala” piše koliko će se
  zapisa i dokumenata obrisati i koliko ih ostaje jer su nastali na tom
  računalu. Iste brojeve kaže potvrda prije brisanja, a poruka nakon
  brisanja kaže što je obrisano i što je ostalo. Ako je ured poslije
  mijenjao zapis nastao na tom računalu, brisanje ga vrati na stanje kakvo
  je napisano na računalu. Zapis koji je ured obrisao ostaje obrisan i
  nakon ponovnog pokretanja. Ostaje i fotografija iz ureda uz list koji se
  mijenjao na tom računalu. Kad je u postavci „Povijest tuđih očitanja
  (mjeseci)” upisan broj mjeseci, potvrda kaže da se starija tuđa očitanja
  ne vraćaju, osim za letve koje računalo prati. U tablici „Što računalo
  drži” stoje i područje i godina u kojima su ostali samo dokumenti s
  drugih računala, pa se brisanje može ponoviti. Gumb „Obriši s računala”
  stoji samo ondje gdje ima što obrisati, a vrste pišu imenom, npr.
  Vodočuvarski dnevnik.
- **Pretplate: prijedlog iz zaduženja i stroži obrazac.** Prijedlog iz
  zaduženja dodavao je samo dnevnike radova i prijave, pa vodočuvaru nisu
  stizali njegovi dnevni listovi, zadaci iz ureda ni očitanja njegova
  područja. Sad dodaje i vodočuvarski dnevnik i očitanja, a poruka nabroji sva
  dodana pravila. Tko je stari prijedlog već prihvatio, dobije ponudu za ono
  što mu nedostaje. Obrazac je primao godinu i rok bez provjere: „2025.” s
  točkom tiho je postajalo „sve godine”, a „90 dana” u roku „trajno”. Sad
  obrazac na takav upis javi što treba upisati, a isto pravilo ne može se
  dodati dvaput. Zadana početna godina sad je prošla godina, jer vodočuvarski
  dnevnik i zadaci prelaze preko Nove godine. Natpisi su ispravljeni: nema
  više „PDF na zahtjev”, kojeg u programu nema, ni „ostaje u uredu”. Uz
  dnevnike piše da su to dnevnici radova po branjenom području, a na vrhu
  stranice piše ime računala.
- **Zaključena inventura može se otključati.** Kad se poslije zaključenja
  upiše promet s danom prije inventure, stanje skladišta ga pokaže, a
  zaključena inventura i njezin izvoz ne. Inventura se nije dala ponovno
  otvoriti. Sad na stranici zaključene inventure postoji gumb „Otključaj
  inventuru”: inventura se vraća u nacrt s knjižnim stanjem toga dana, a
  usklađenja koja je zaključenje upisalo brišu se. Ponovno zaključenje
  razliku računa iznova. Gumb vidi samo globalni administrator. Kad
  skladište iza inventure ima noviju zaključenu, najprije se otključava
  novija; noviji nacrt ne smeta. U napomenu inventure upiše se tko ju je i
  kada otključao, a na zidu događanja piše „Inventura vraćena u nacrt”.
- **Izvoz inventure više ne piše dvije točke na kraju napomene.** Napomena
  koja završava točkom u izvozu inventure dobila je još jednu. Sad se točka
  dodaje samo napomeni koja je nema.
- **Fotografije uz dnevne listove stižu i na druga računala.** Fotografije
  uz dnevni list vodočuvara, npr. uz obilaske prenesene iz stare
  evidencije, ostajale su samo na računalu na kojem su upisane. Drugo
  računalo dobilo je list, ali fotografiju nije ni tražilo, ni kad prati
  sve. Sad je traži prema praćenju vodočuvarskog dnevnika za to područje:
  uz „samo kazalo” ne, uz preglede ili sve da. Isto vrijedi za listove
  primljene ranije: program ih pri prvom pokretanju nove inačice pregleda
  i zatraži fotografije koje nedostaju. Fotografije sad pripadaju području
  i godini svog lista, pa na drugim računalima za njih vrijede razina i rok
  iz praćenja, kao za fotografije prijava.
- **Dohvat dokumenata i fotografija više ne zastaje.** Računalo u jednoj
  razmjeni traži najviše 200 dokumenata i fotografija koje mu nedostaju.
  Kad je na vrhu popisa stajalo 200 onih koje po praćenju ne dohvaća (npr.
  PDF-ovi uz „samo pregledi”), ostali iza njih nisu stizali nikad. Sad se
  takvi preskaču, pa se traže oni koje računalo zaista dohvaća.
- **Nakon uparivanja razmjena s tim računalom kreće odmah.** Kad računalo ne
  odgovara, automatska razmjena zove ga sve rjeđe, na kraju tek svaki osmi
  krug, što je uz zadani razmak od pet minuta jednom u 40 minuta. Laptop je
  tako od kuće dugo zvao uredsku adresu koja se izvana ne vidi. Kad se zatim s
  uredom upario preko Tailscalea, automatska razmjena ured i dalje nije zvala
  dok nije prošlo tih 40 minuta; radilo je samo „Sinkroniziraj sa svima”. Sad
  potvrda uparivanja briše raniji niz neuspjeha za to računalo, pa razmjena s
  njim kreće odmah. Pokreće je računalo koje je nazvalo, da isti podaci ne idu
  dvaput. Za ostala računala ništa se ne mijenja. Kad je automatska razmjena
  isključena, razmjena i dalje ide samo na ručni zahtjev.
- **Obrisana dionica ne ostavlja epizode obrane za sobom.** Brisanje dionice
  odnosilo je i njezine epizode obrane, ali to nije bilježilo, pa drugi
  čvorovi za to nisu znali. Novi čvor takvu je epizodu čekao pri svakoj
  razmjeni, a pri svakom pokretanju programa u dnevniku programa stajala je
  greška, i na računalu na kojem je dionica obrisana. Sad brisanje dionice kao
  obrisane bilježi i sve njezine epizode. Epizoda koja je zadnji put mijenjana
  prije brisanja dionice preskače se i ne vraća ni kad se dionica ponovno
  upiše pod istom šifrom. Epizoda koju je drugo računalo otvorilo ili
  mijenjalo poslije brisanja, dok za brisanje još nije znalo, vraća se s
  dionicom kad se ona ponovno upiše.
- **Dionica s obrisanom letvom ili objektom stiže na druge čvorove.** Kad se
  iz registra obriše letva ili objekt koji dionica još navodi, novi čvor tu
  dionicu nije dobio, ni njezine epizode obrane. Pri svakom pokretanju
  programa u dnevniku programa stajala je greška za dionicu, i na računalu
  na kojem je letva obrisana, a ondje se dionica više nije dala ni
  spremiti. Sad se
  obrisana letva ili objekt uz dionicu preskače. Letvu ili objekt koji na
  čvor još nisu stigli dionica i dalje čeka.
- **Obrisana bilješka arhive ne vraća se.** Kad su za isti sat postojale
  dvije bilješke, upisane na dva računala, brisanje je obrisalo samo onu
  koja se vidjela. Druga se vratila pri idućem pokretanju programa, a novi
  čvor ju je znao dobiti odmah. Sad brisanje bilješke briše sve bilješke tog
  sata koje to računalo ima. Kad je drugo računalo za isti sat upisalo
  bilješku za koju računalo koje briše još nije znalo, nakon brisanja sva
  računala odmah pokazuju nju, ne tek nakon ponovnog pokretanja.
- **Brisanje naselja ili općine koju navodi dionica stiže svuda.** Na
  računalima koja imaju takvu dionicu obrisano naselje ili općina ostajali
  su, a razmjena je svaki put javljala grešku. Novi čvor dionicu nije
  dobio, a pri pokretanju programa u dnevniku programa stajala je greška za
  dionicu, i na računalu na kojem je naselje ili općina obrisana. Sad
  obrisano naselje ili općina nestane svuda, a dionica ostaje bez veze s
  njim.
- **Brisanje dok drugo računalo upisuje.** Jedno računalo obriše područje,
  sektor, općinu, županiju ili korisnika, a drugo u isto vrijeme uz njih upiše
  objekt, naselje ili dužnost. Računala su se tada trajno razišla: jedno je
  novi zapis čekalo zauvijek, a drugo nije moglo provesti brisanje. Sad
  brisanje ima prednost, pa se takav zapis ne pokazuje. Kad se područje
  ponovno upiše pod istim brojem ili sektor pod istom oznakom, zapis se vraća
  s njim. Pravilo vrijedi na računalima s 0.0.38-alfa; što to znači dok se
  mreža nadograđuje, piše u stavci „Nadogradnja”. Brisanje korisnika ili
  općine sad kao obrisane bilježi i dužnosti i naselja koja to računalo nije
  imalo na popisu.
- **Riječ uz broj i nazivi ustroja pišu se pravilno.** Na stranicama, u
  porukama i izvozima pisalo je „21 očitanja”, „1 listova”, „2 ispravaka”
  ili „2 pisma premješteno”. Program je uz broj razlikovao samo jedan i
  sve ostalo, a ponegdje ni to. Sad se riječ uz broj, i glagol uz nju,
  slaže po hrvatskom pravilu: 1 list, 2 lista, 5 listova, 21 list;
  2 pisma su premještena. Na karticama dnevnika A.02 i A.03 pisalo je „Po
  sektoru i podrucju.”, a uz izbor uloge „uloga branjeno područjea”; te i
  slične rečenice s nazivima ustroja su prepravljene. Prvi prag letve na
  prognozi zove se „pripremno stanje”, kao i drugdje u programu.
- **Hrvatska slova u svojstvima PDF-a.** U svojstvima PDF-ova koje program
  izrađuje (naslov, autor, predmet) slova č, ć, đ, š i ž bila su upitnici,
  npr. „Rje?enje o uspostavi”. Sad se vide kako treba. Već spremljeni i
  potpisani PDF-ovi ostaju bajt za bajt isti.
- **Ispuštanje elektrana pri običnoj vodi uračunava vodu s međusliva.** Pri
  običnoj vodi prognoza istjecanja HE Varaždin, Čakovec i Dubrava drži
  dnevni srednjak uz dotok uzvodne elektrane, pomnožen omjerom istjecanja i
  dotoka zadnjeg tjedna. Program je umjesto istjecanja uzimao sam dotok, pa
  je omjer bio uvijek 1 i voda s međusliva se gubila. Sad se uzima pravo
  istjecanje. Najviše se mijenja HE Varaždin. U provjeri za 2023.–2025., s
  ispravkom koji vidi dežurni, prosječna pogreška na Dravi mijenja se
  najviše 0,3 cm ili m³/s, a prognoza je u prosjeku do 1 cm ili m³/s viša.
  Na poplavnim valovima od 2013. najavljeni vrh se gotovo ne mijenja,
  najviše 7 cm na Novom Virju. Ispravak prognoze dosad je izmjeren uz ovu
  grešku, pa nakon nadogradnje na 0.0.38 globalni administrator na čvoru
  koji izdaje prognozu treba pokrenuti Prognoze → Postavke → *Pripremi
  model* (Odluke (13. 10. 2026.)).
- **Kiša po slivovima radi i s nepotpunim nizom.** Kad u nizu kiše nekog
  međusliva nema nijedna tri uzastopna dana, npr. jer fali svaki drugi dan,
  izračun uobičajene kiše se srušio, a s njim i kiša po slivovima na
  naslovnoj.
  Sad takav međusliv zadrži pragove jednog dana, a pragova triju dana
  nema. Prag od 0 mm, kakav ispadne u takvom ili gotovo suhom nizu, sad
  znači da praga nema; dosad je dizao razinu kiše i kad nije palo ništa. U
  tablici kiše po međuslivovima umjesto njega stoji crtica (Odluke (13. 10.
  2026.)). Rušenje je našao test; s nizovima iz arhive nije primijećeno ni
  jedno ni drugo.
- **Krivulje protoka opet se potvrđuju, a stranica pita za sustav snimke
  korita.** Na stranici Unos podataka u arhivu pregled krivulja protoka iz
  HIS-2000 prekidao se na pola, bez gumba „Upiši i izgradi”, pa se krivulje
  nisu dale upisati. Kad program ne prepozna kotu nule snimke korita,
  stranica nikad nije pitala u kojem je sustavu, pa se takva snimka uvijek
  preskakala.
  Uzrok je isti: pitanje o sustavu stajalo je u obrascu krivulja, a ne u
  obrascu snimki. Sad stoji uz snimke, a pregled krivulja iscrta se do
  kraja.
- **Uvoz krivulja protoka ne briše starije krivulje.** Uvoz krivulja iz
  HIS-2000 zamijenio je cijelu datoteku krivulja letve krivuljama iz
  izvoza. Izvoz s manje godina tako je brisao starije krivulje. Na Donjem
  Miholjcu izvoz postaje 5150 ima krivulje 1993.–2026., pa bi odnio
  krivulje 1926.–1992. koje je donio izvoz spojene postaje 5555. Sad se
  krivulje spajaju po razdoblju: razdoblje iz izvoza dodaje se ili
  zamjenjuje isto razdoblje, a razdoblja kojih u izvozu nema ostaju.
  Stariji izvoz uvezen poslije novijeg ne odnosi krivulje koje ima samo
  noviji, pa ne ostavlja godine bez krivulje. Kad oba izvoza imaju krivulju
  koja počinje istog dana, vrijedi ona iz izvoza uvezenog zadnjeg. Prije
  upisa pregled kaže
  koje se zatečene krivulje razlikuju od izvoza i koliko ih ostaje. Kad
  zatečena krivulja počinje usred krivulje iz izvoza, pregled kaže i to, jer
  od tog dana vrijedi zatečena krivulja. Izvornik novog izvoza sprema se uz
  stari, pod drugim imenom.
  Kad zatečena datoteka ima redak koji se ne da pročitati, krivulje se ne
  spajaju, a poruka kaže koji je to redak.
- **Uvoz niza bez letve kaže da letva nije zadana.** Administrator područja
  koji je potvrdio niz bez letve u nazivu datoteke i u obrascu dobio je
  poruku „Nemate pravo uvoziti podatke letve  — …”, bez imena letve. Sad
  dobije isto što i globalni administrator: da letva nije zadana.
- **Broj točaka snimke korita.** Poruka o snimci s premalo točaka pisala
  je „snimka ima samo 2 točaka” i „1 točaka”. Uvoz izvoza iz HIS-2000 uz
  dvije snimke istog dana pisao je „(3 točaka)”. Sad piše „2 točke”,
  „1 točku” i „3 točke”.
- **Snimka korita koja se ne da zapisati.** Kad se nijedna snimka nije dala
  zapisati, poruka je uvijek govorila da je odabir vjerojatno istekao i da
  datoteke treba poslati ponovno, i kad su odmah iza stajali pravi razlozi.
  Odabir tada nije istekao, a ponovno slanje ne pomaže. Sad poruka navodi
  samo razloge, a o isteku govori samo kad snimki koje čekaju više nema.
- **Vrijeme bez sekundi u datoteci niza čita se kao sat.** Gradnja arhive
  čitala je vrijeme bez sekundi, npr. „2024-03-01 07:00”, kao sam datum.
  Satne vrijednosti istog dana tako su se sažele u jednu, a ostala je
  zadnja. Datum kraći od deset znakova, npr. „2024-3-1”, srušio je gradnju.
  Sad se vrijeme sa satom i minutama čita kao sat, a krivo zapisan datum
  gradnja javi greškom s imenom datoteke i brojem retka. Datoteke koje
  piše program uvijek imaju sekunde, pa se to događalo samo s ručno
  složenim datotekama.
- **Dopuna niza više ne briše zatečene retke.** Kad se niz u arhivi
  dopunjuje, kroz vrata arhive, ulaganjem očitanja, s kišomjera ili s
  HydroViewa, program pročita što datoteka niza već ima i zapiše sve
  zajedno. Retke s trećim stupcem, polja u navodnicima i vrijeme bez
  sekundi pritom nije razumio, pa su tiho nestali iz datoteke, iako ih je
  gradnja čitala. Isto se događalo s retkom u kojem je datum ili vrijednost
  krivo upisana. Sad dopuna datoteku čita kao i gradnja. Kad neki redak ne
  razumije, ili iza vrijednosti nešto piše, upis odbije i kaže koji je to
  redak, a datoteka ostane kakva je bila. Pregled pod Unos u arhivu to kaže
  već prije upisa, u okviru „Niz već postoji”, i nudi zamjenu.
- **Katalog izdanja bez praznog retka.** Kad je čvor prvi put izdavao letvu
  koju je primio paketom, a paket s novim brojem nije se dao složiti, u
  katalog izdanja ušao je redak bez letve i bez datoteke. Taj je redak
  prelazio u svako sljedeće izdavanje, a objava arhive pokušavala ga je
  pročitati i u dnevnik programa pisala grešku. Sad se takva letva samo
  preskoči, kao i kad ne uspije prvo sastavljanje paketa. To se događalo
  rijetko, npr. kad se zadnji niz letve makne usred izdavanja. Objava arhive
  sad preskoči prazan redak koji je u katalog ušao prije 0.0.38, pa više ne
  puni dnevnik programa greškom. Sljedeće izdavanje arhive taj redak izbaci iz
  kataloga i to navede u ispisu.
- **Krivulje protoka prate svoju datoteku.** Krivulja protoka maknuta iz
  datoteke krivulja letve ostajala je u arhivi i nakon ponovne gradnje. Ista
  mapa tako je davala drukčiju arhivu, ovisno o tome gradi li se iznova ili
  preko stare. Sad gradnja letve koja u stablu ima datoteku krivulja u arhivu
  postavi točno krivulje iz te datoteke, a ispis gradnje kaže koja je krivulja
  maknuta i kad je vrijedila. Iznimka je letva koja je stigla paketom s drugog
  čvora: krivulje koje ta letva već ima u arhivi ostaju i kad ih u datoteci
  nema, a krivulja iz datoteke ne zamijeni krivulju koja u arhivi vrijedi od
  istog dana. Iz datoteke se upišu samo krivulje kojih u arhivi još nema.
  Ispis gradnje kaže koja krivulja nije maknuta ili nije upisana i zašto. Uvoz
  iz HIS-2000 krivulje spaja s datotekom, pa krivulja koje u novom izvozu nema
  ostaje i u datoteci i u arhivi. Krivulje letve koja u stablu nema datoteku
  krivulja gradnja ne dira (vidi Krivulje protoka bez datoteke čekaju odluku).
  Gradnja stane i ne makne nijednu krivulju letve kad datoteka krivulja nema
  zaglavlje kakvo treba, kad je prazna ili ispod zaglavlja ima samo prazne
  retke, ili kad neki njezin redak nema svih osam stupaca, ne počinje datumom,
  u stupcu za broj ima nešto što nije broj, npr. zbog zareza umjesto
  točke-zareza, ili u stupcu oblik nešto drugo nego polinom ili potencija.
  Poruka kaže koja je datoteka, a za neispravan redak i njegov broj. Uvoz
  izvoza HIS-2000 zaglavlje i retke zatečene datoteke provjerava istim
  pravilima i prazne retke, kao i gradnja, preskače; praznu zatečenu datoteku,
  ili onu koja ispod zaglavlja ima samo prazne retke, zamijeni izvozom.
- **Snimka korita bez datoteke čeka odluku, kao i niz.** Snimka korita kojoj
  je datoteka maknuta iz stabla ostajala je u arhivi, a nigdje se nije vidjelo
  da joj datoteke više nema. Ispravak dana snimke u datoteci tako je ostavljao
  dvije snimke istog korita. Sad gradnja takvu snimku ne briše, nego je pokaže
  pod Administracija → Unos u arhivu → Nizovi bez datoteke u stablu, s danom
  snimke i brojem točaka, a gumb Makni je miče iz arhive. Snimke letve koja u
  stablu nema svoju mapu na popis ne idu, npr. letve koju čvor samo prima
  paketom. Datoteke u stablu se ne diraju. Datoteka snimke koja se ne da
  pročitati stoji na popisu kao zaseban redak, s razlogom i bez gumba Makni.
  Ostatak popisa se i dalje vidi, osim snimki te letve kojima nema datoteke:
  one dođu na popis tek kad se nečitljiva datoteka popravi, jer se dotad ne
  zna koju snimku ona drži.
- **Arhiva koje nema ne nastaje prazna.** Na čvoru bez arhive vodostaja
  program je pri pokretanju i na stranicama arhive na njezinu mjestu
  ostavljao praznu datoteku vodostaji.db. Program je arhivu vodostaja,
  bazu očitanja i bazu prognoza i onda kad ih je samo čitao otvarao s
  pravom upisa. Sad ih tada otvara samo za čitanje, pa prazna datoteka više
  ne nastaje.
- **Krivulje protoka bez datoteke čekaju odluku.** Kad je iz stabla nestala
  cijela datoteka krivulja letve, krivulje su tiho ostajale u arhivi. Sad ih
  gradnja pokaže na istom popisu, pod Nizovi bez datoteke u stablu, s brojem
  krivulja i danom od kojeg vrijedi najstarija, a gumb Makni ih miče iz
  arhive. Krivulje letve koja u stablu nema svoju mapu, ili je stigla paketom
  s drugog čvora, na popis ne idu. Ako je letva otkad je stranica otvorena
  dobila datoteku krivulja ili stigla paketom, gumb Makni njezine krivulje ne
  miče, nego to javi.
- **Prognoza bira krivulju protoka po hrvatskom danu.** Prognoza je dan za
  izbor krivulje protoka određivala po svjetskom vremenu (UTC), a stranice po
  hrvatskom. Zato je u prvom satu dana kad počinje nova krivulja, ljeti u prva
  dva sata, prognoza računala protok iz prethodne krivulje. Na Donjem Miholjcu
  od 2017. to su bile tri satne vrijednosti. Sad prognoza i stranice biraju
  istu krivulju.
- **Historijat letve opet pokazuje proglašene obrane.** Odjeljak „Obrane
  vođene po ovoj letvi” nije se pokazivao ni na jednoj letvi, a obrana nije
  bilo ni u izvješću letve, iako su bile proglašene. Program je opis dionice
  tražio pod imenom kojeg u bazi nema, pa čitanje nije uspjelo, a stranica je
  grešku prešutjela. Sad se vide obrane svih dionica letve. Na stranici letve
  uz šifru dionice stoji kratki opis: voda, obala i obuhvat, npr. „rijeka
  Dunav, d.o.; Zeleni otok – Ludaš”. Stacionaža i duljina dionice ne pišu se,
  one su na stranici dionice. U izvješću letve, u Wordu i Excelu, stoji samo
  šifra dionice. Ako se obrane ne daju pročitati, stranica se i dalje otvori,
  a greška se zapiše u dnevnik programa.
- **Drugo brisanje iste letve.** Kad se letva obrisala dvaput, npr. drugim
  klikom ili iz druge otvorene kartice, program je i drugi put javio da je
  obrisana. Pritom je zabilježio brisanje prazne letve, bez imena i šifre,
  koje je razmjenom putovalo na druga računala. Sad javlja da letve više
  nema u registru, vraća na popis letvi i ništa ne bilježi. Brisanje letve
  koja postoji radi kao i prije.
- **Pretplata na sve vrste donosi i arhivu vodostaja.** Laptop s
  pretplatom npr. „sve vrste, BP 16, 2025.–2026.” nikad nije dobio pakete
  arhive svog područja. Paket nosi cijelu povijest letve i nema godinu, a
  pretplata je gledala godine. Paket nije stizao ni kad je sadržaj uz
  zapise bio „Samo pregledi” ili „Samo kazalo”, a vrsta „Arhiva vodostaja”
  s popisa na stranici pretplata nije se dala dodati. Sad pretplata na sve
  vrste i pretplata samo na arhivu donose pakete arhive bez obzira na
  godine i na sadržaj uz zapise, jer su u paketu podaci, a ne slike.
  Pretplata na sve vrste za sva područja tako donosi cijelu arhivu, i
  strane i meteorološke letve. Rok držanja i dalje otpušta primljeni paket
  s računala, a arhiva ostaje. Kad pretplata na sve vrste ima godinu
  početka, pakete računala razmjenjuju tek kad su oba na 0.0.38 ili
  novijem. Cijela arhiva je oko 300 paketa i oko 50 MB razmjene, a
  ugrađena na računalu zauzima oko 10 GB. Za sve ostale vrste godine i
  sadržaj vrijede kao i dosad.
- **Jedan neispravan zapis više ne ruši razmjenu.** Kad je u bazi računala
  bio zapis koji nije ispravan, pa se ne da poslati, pukla je svaka
  razmjena s računalom koje ga još nema, pa nisu stizali ni ostali podaci.
  Sad razmjena takav zapis preskoči, a ostalo pošalje. Zapis se jednom
  upiše u dnevnik programa i stoji kao upozorenje na stranici
  Sinkronizacija i na pločici razmjene na naslovnoj. Isto je s izdanjem
  .cop paketa u Održavanju baze: takav zapis rušio je cijelo izdanje, a sad
  se preskoči i ostali zapisi idu u paket.
- **Primanje računala koje ne uspije ne ostavlja članstvo.** Kad se novo
  računalo primalo u mrežu zahtjevom s kodom, a program je zapeo pri čitanju
  popisa računala koji ide uz potvrdu ili pri upisu ovlasti, računalo je
  ostalo upisano kao član iako potvrdu nije dobilo. Sad program popis
  pročita prije upisa, a članstvo i ovlast upiše zajedno. Računalo koje ne
  dobije potvrdu ne ostaje član, a isti se zahtjev može poslije ponovno
  primiti.
- **Uvoz iz stare evidencije BP16 staje kad ne može pročitati ono što
  već ima.** Prije upisa uvoz obilazaka, obavijesti s terena i evidencije
  radova provjerava što je već preneseno i koje nasipe i vode registar ima.
  Kad se to nije dalo pročitati, uvoz je išao dalje kao da nema ničega.
  Obilazak je tako mogao doći na list dana dvaput, prenesena prijava dobiti
  novi broj, a nasip ući u registar drugi put. Kad Directus nije dao popis
  voda, obavijesti su ostale bez vode i nakon ponovnog uvoza. Sad uvoz u
  takvom slučaju stane i kaže što nije mogao pročitati.
- **Fotografije obilaska stižu i nakon prekinutog uvoza.** Kad se
  fotografija obilaska nije dala spremiti, uvoz je javio grešku, ali
  zadatak je već bio upisan. Ponovni uvoz ga je zato preskočio, pa je na
  listu ostao opis fotografije bez slike. Sad uvoz prvo spremi fotografije,
  onda list, a zadatak tek na kraju. Ponovni uvoz zato obilazak dovrši, a
  list ne dobije ni opis fotografije koje nema ni isti zadatak dvaput.
- **Obavijest s terena bez vremena upisa uzima vrijeme izmjene.**
  Obavijest iz stare evidencije BP16 kojoj nije zapisano kad je upisana
  dobivala je dan uvoza. Objavljena bi tako dobila broj u tekućoj godini, a
  ne u godini kad je nastala. Sad uvoz uzima vrijeme zadnje izmjene.
  Obavijest kojoj nema ni njega ne uvozi se, nego se u izvješću uvoza broji
  pod nepoznato.
- **Obavijesti s terena dovršavaju se nakon prekinutog uvoza.** Kad se
  fotografija, sken ili izvornik obavijesti iz BP16 nisu dali spremiti,
  uvoz je javio grešku, ali prijava je već bila upisana. Ponovni uvoz ju je
  zato preskočio, pa je ostala bez onoga što nije spremljeno. Sad uvoz prvo
  spremi fotografije i sken, a prijavu zajedno s izvornikom tek na kraju.
  Ponovni uvoz zato prijavu prenese cijelu.
- **Fotografija koju Directus nije dao stiže ponovnim uvozom.** Kad
  Directus pri uvozu obilazaka ili obavijesti s terena iz BP16 nije dao
  fotografiju, uvoz je to samo zapisao, a obilazak ili prijavu upisao bez
  nje. Ponovni uvoz preneseno preskače, pa fotografija nije stigla nikad.
  Sad ponovni uvoz fotografiju koja nedostaje traži opet. Obilazak je dobije
  na list na kojem stoji, a zadatak ostaje kakav je bio. Kad vodočuvar za
  taj dan ima dva lista, fotografija ne ide na onaj na kojem obilaska nema.
  Prijava je dobije pod istim brojem, a izvornik se izradi iznova, s njom.
  Nacrt i urudžbirana prijava ne dopunjuju se, a u zapisniku uvoza piše
  zašto.
- **Brisanje nacrta prijave i dnevnog lista ostaje u svom području.**
  Nacrt prijave s terena i nacrt dnevnog lista vodočuvara idu samo na
  računala koja prate to područje i godinu. Brisanje nacrta išlo je ipak na
  sva računala, s cijelim tekstom nacrta, i ondje je ostajalo i kad
  računalo prestane pratiti područje. Sad brisanje ide istim putem kao i
  nacrt.
- **Paket izdanja pod tuđim imenom ne blokira prave pakete.** Član mreže
  mogao je svojim ključem potpisati paket izdanja (.cop) pod imenom drugog
  računala i s visokim brojem izdanja. Računalo koje ga je uvezlo zatim je
  prave pakete tog računala odbijalo kao starija izdanja. Sad računalo
  koje je u mreži ugrađuje paket samo kad ga je potpisalo računalo koje je
  u njemu navedeno kao izdavač. Računalo koje još nije u mreži to ne može
  provjeriti, pa paket ugradi kao i dosad, a u poruci nakon uvoza piše da
  članstvo izdavača nije provjereno.
- **Čekanje na uparivanje nakon prekida.** Kad se čekanje na uparivanje
  prekine i odmah pokrene ponovno, prvo čekanje je pri gašenju brisalo
  zapis o drugom. Stranica tada nije pokazivala da računalo čeka, a drugo
  čekanje nije se dalo prekinuti do isteka od deset minuta. Sad prekinuto
  čekanje ne dira novo. Kad se čekanje prekine i odmah pokrene ponovno,
  računalo koje je nazvalo baš u trenutku prekida dobije odmah poruku da
  je uparivanje odbijeno, pa može nazvati ponovno. Kad se čekanje samo
  prekine, takav se poziv kao i dosad pokaže na stranici uparivanja za
  potvrdu.
- **Brisanje s oglasne ploče ne briše ono što bi razmjena vratila.** Uprava
  je s ploče mogla obrisati objavu prijave poslanu s terenskog laptopa, a
  objava se vratila već sljedećom razmjenom. To se događalo kad s laptopa
  otad nije stigla nijedna nova prijava ni izmjena prijave za to područje i
  godinu. Sad program takvo brisanje odbije i javi zašto. Zapis se može
  obrisati kad to računalo upiše nešto novije iste vrste za isto područje i
  godinu. Kod zajedničkih podataka, npr. ustroja ili registara, dovoljan je
  bilo koji noviji upis tog računala u te podatke.
- **Nadogradnja.** 0.0.38-alfa radi uz 0.0.37-alfa i nadograđuje se redom, po
  mogućnosti istoga dana: najprije stalni čvor koji izdaje prognozu, zatim
  ostala računala. Odmah nakon nadogradnje tog čvora globalni administrator na
  njemu, izvan poplavnog vala, pokrene Prognoze → Postavke → *Pripremi model*.
  Pri prvom pokretanju program zatraži fotografije dnevnih listova koje
  nedostaju; ima ih samo računalo na kojem su upisane, pa neka bude uključeno
  dok ih stalni čvor ne preuzme, oko tri sata po gigabajtu fotografija. Dok
  sva računala nisu na 0.0.38-alfa, ne brišite područja, sektore, općine,
  naselja, županije, korisnike ni dionice, ni letve i objekte koje navodi neka
  dionica. Na računalu koje je još na 0.0.37-alfa ne koristite ni „Obriši s
  računala” ni „Makni i obriši”, nego pravilo maknite samo gumbom „Makni”.
  Pravilo „Sve vrste” za sva područja s godinom početka, ili sa sadržajem
  „Samo pregledi” ili „Samo kazalo”, nakon nadogradnje počne dohvaćati i
  cijelu arhivu vodostaja, oko 10 GB na disku. Na Windowsu nakon nadogradnje
  provjerite vide li se historijat letve i graf prognoze. Pojedinosti su u
  administratorskim uputama, u odjeljku o nadogradnji.

## 0.0.37-alfa — 13. 10. 2026.

- **Očitanja koja su stigla, a nisu bila upisana.** Kad dva čvora šalju u
  isto vrijeme ili se računalo ugasi usred razmjene, primljena očitanja
  znala su ostati spremljena, ali se nisu pokazivala, a razmjena ih više
  nije slala. Jednom su čvoru tako nedostajali cijeli dani za Osijek,
  Aljmaš, Belišće, Donji Miholjac i Terezino Polje, oko 21 000 očitanja.
  Sad ih program vrati sam pri pokretanju i u dnevnik zapiše koliko ih je
  vratio. Isto vrijedi za izmjene koje su ostale samo spremljene, npr.
  ispravljen vodostaj ili potvrđeno dežurstvo, te za listove i upise
  dnevnika, dežurstva, bilješke i ispravke arhive. Razmjena koja se ne
  upiše do kraja sad se ponovi s idućom razmjenom.
- **Zapis o brisanju više se ne briše s oglasne ploče.** Kad bi uprava s
  ploče obrisala zapis o brisanju, npr. „Maknuto dežurstvo”, obrisani zapis
  vratio bi se pri idućem pokretanju programa, a dežurstvo i u plan i u
  obračun sati. Program sad takvo brisanje odbije, kao i brisanje zadnje
  verzije živog zapisa. Zapis obrisan s ploče još na 0.0.36-alfa ili
  starijem ovo ne popravlja: takvo dežurstvo 0.0.37-alfa vrati pri prvom
  pokretanju, a u dnevniku programa piše „Obnova površine: … dežurstva N”.
  Treba ga opet maknuti.
- **Opoziv čvora vrijedi i kad stigne zajedno s poništenjem.** Opoziv se ne
  poništava, ali kad je čvor primio opoziv i njegovo poništenje u istoj
  razmjeni, opoziv nije upisao, pa je opozvani čvor za njega ostao
  vjerodostojan.
- **Postavke iz gocop.toml i u Administraciji.** Dosad se `gocop.toml`
  mijenjao samo u uređivaču teksta, a na NAS-u i uz uslugu sustava za to
  treba pristup disku ili `sudo`. Sad dio postavki globalni administrator
  mijenja na stranici kojoj pripadaju. Na stranici Čvor, mreža i
  sinkronizacija, u kartici Ovaj čvor, su javna adresa te centar i telefon
  sa stranice prijave, a pod Mreža razmak sinkronizacije i razmjena preko
  Tailscalea. „Prati sve” i povijest tuđih očitanja su na stranici Što ovo
  računalo prati, do koje sad vodi i kartica u Administraciji, a izvor karte
  pod Opcije. Održavanje baze pokazuje gdje su baza, arhiva i datoteka
  postavki te njezine kopije. Radi samo s ovog računala ili iz lokalne
  mreže, ne kroz tunel. Program novu datoteku prije spremanja provjeri kao
  pri pokretanju, staru ostavi kao kopiju (zadnjih pet), a ručni komentari
  ostaju. Naziv čvora, portovi, putanje i posrednici samo se prikazuju.
- **Natpis o podrijetlu karte je običan tekst.** Karta ga sad uvijek
  pokazuje kao tekst, i kad je u `gocop.toml` upisan s HTML oznakama, a iz
  programa se znakovi `<` i `>` u natpisu ne mogu spremiti.
- **Ponovno pokretanje čvora iz programa.** Gumb u kartici Ovaj čvor uredno
  ugasi čvor, a pokrene ga Postava, usluga sustava ili Docker (samo uz
  `--restart`). Postava takvo gašenje zasad broji kao pad: kad se čvor ugasi
  treći put u deset minuta, ostane ugašen dok ga ne pokrenete u izborniku
  ikone u traci. Ručno pokrenut čvor gumba nema, nego piše što napraviti.
  Dok spremljena promjena čeka, stranice s postavkama to javljaju na vrhu.
  Usluga sustava i spremnik za to čvoru javljaju tko ga pokreće
  (`GOCOP_NADZOR`).
- **Prijava preko Tailscalea bez PIN-a.** Na računalu s Tailscaleom prijava
  na njegovu Tailscale adresu (npr. `http://100.x.y.z`) tražila je PIN kao
  izvana. PIN radi samo preko HTTPS-a, pa se tako nije moglo prijaviti. Sad
  zahtjev koji stigne izravno na Tailscale adresu računala vrijedi kao iz
  lokalne mreže, a kroz posrednika i dalje kao izvana. Na računalu bez
  Tailscalea ništa se ne mijenja. Na Macu se Tailscale prepozna samo kad uz
  adresu 100.x ima i svoju IPv6 adresu, jer adresu 100.x daju i drugi
  VPN-ovi, npr. Cloudflare WARP, NetBird i NordVPN Meshnet. Mac u Tailscale
  mreži s isključenim IPv6 zato radi kao računalo bez Tailscalea, i za
  prijavu i za razmjenu. Isključuje se u `gocop.toml` s
  `[web] tailscale_lokalno = false`; tada prijava preko Tailscalea traži
  PIN, i preko IPv6.
- **Razmjena preko Tailscalea.** Laptop kod kuće nije mogao izravno do
  uredskog čvora, iako ih Tailscale spaja; sve je išlo preko kućnog servera i
  tunela. Sad čvor s Tailscaleom zove i Tailscale adrese drugih vaših
  čvorova, iza adresa iz lokalne mreže, a ispred tunela. Prvu adresu čvor
  zapamti kad se dva čvora jednom upare preko Tailscale adrese, a ostale
  adrese jave jedan drugome u razgovoru preko Tailscalea. Te adrese svaki
  čvor pamti samo kod sebe. Nikad ne ulaze u popis adresa čvora, koji
  dobivaju svi čvorovi mreže, i ne idu u razgovor koji ne ide preko
  Tailscalea. Čvorovi bez Tailscalea ih zato ne vide i ne zovu, a razmjena
  im je ista kao prije. Tailscale adresa se više ne upisuje ručno među
  adrese čvora; program javi grešku. Tailscale adrese koje su već u popisu,
  upisane ručno ili zapamćene pri uparivanju u 0.0.36-alfa, program više ne
  pokazuje i ne zove. Zato i već uparene čvorove treba jednom upariti preko
  Tailscale adrese.
- **Postavka `[sync] tailscale`.** Zadano je uključena. Uz `false` razmjena
  radi kao da Tailscalea nema, npr. za probu razmjene preko interneta, a
  razmjenu koja stigne na Tailscale adresu tog računala odbije. Na prijavu
  ne utječe. Mijenja se i u programu, na stranici Čvor, mreža i
  sinkronizacija pod Mreža.
- **Zaboravljen čvor u knjizi nema bilješke o razmjeni.** Kad administrator
  zaboravi čvor, zapis u knjizi nosio je i zadnju poruku o grešci razmjene,
  a u njoj zna stajati adresa koju ostali čvorovi ne trebaju vidjeti. Taj
  zapis razmjena nosi svim čvorovima mreže. Sad ide bez bilješke.
- **Istodobne razmjene bez „database is locked”.** Uredski čvor je pri
  istodobnom primanju s kućnog servera javio tu grešku i verzija nije ušla u
  knjigu. Na Windowsu je istodobni rad vjerojatno ostavio dio očitanja samo
  u knjizi. Sad primljeno upisuje jedna razmjena u isto vrijeme. Razgovor
  koji nema ništa za upis ne čeka. Kad je upis zauzet dulje od pola minute,
  razgovor završi bez upisa i primljeno stigne sljedećom razmjenom; ploča
  razmjene to pokaže kao grešku s razlogom.
- **Nadogradnja.** 0.0.37-alfa radi uz 0.0.36-alfa i nadograđuje se redom
  (stalni čvor prvi). Čvorove s Tailscaleom treba nadograditi zajedno:
  stariji program Tailscale adresu koju vidi upiše u popis adresa čvora, a
  taj popis dobivaju svi čvorovi mreže.

## 0.0.36-alfa — 12. 10. 2026.

- **Novi čvor nakon prve razmjene ima sve dionice.** Neke dionice, i
  epizode obrane uz njih, nisu se pojavile na novom čvoru, a razmjena nije
  javila grešku. Događalo se kad je novija izmjena dionice stigla prije
  letve, objekta ili naselja o koje se oslanja, a starija tek poslije. Sad
  dionica dođe s najnovijom izmjenom čim stigne ono što joj treba. Epizode
  obrane program obnavlja i pri pokretanju, kao dionice.
- **Bilješka ili ispravak arhive upisan dvaput za isti sat.** Na novom
  čvoru druga bilješka za isti sat javljala je grešku pri svakoj razmjeni,
  a čvorovi su mogli pokazivati različitu bilješku, ovisno o tome koja je
  prva stigla. Sad svi pokazuju noviju od dviju. Isto vrijedi za ispravke
  arhive.
- **Obrisan dnevnik ne ostavlja upise za sobom.** Upisi dnevnika obrisanog
  ranije na novom su čvoru javljali grešku pri svakoj razmjeni. Sad se
  preskaču, kao i na čvoru na kojem je dnevnik obrisan. Brisanje dnevnika
  sad kao obrisan bilježi i upis koji to računalo nije imalo u dnevniku, pa
  ga drugi čvorovi više ne primaju.
- **Linux: ikona u traci uz uslugu sustava.** Uz izdanje sad stoji i
  Postava za Linux, a `instaliraj.sh` je postavlja s unosom goCOP u
  izborniku programa. Kad je čvor usluga sustava, Postava ne pokreće drugi
  čvor, nego pokazuje stanje usluge, zaustavlja je i pokreće, otvara njezin
  dnevnik i nadograđuje je na novo izdanje. Za to sustav traži lozinku
  administratora. Izlaz iz ikone uslugu ne zaustavlja. Upute su u
  docs/linux.md, poglavlje 12.
- **Bačka Palanka: najviši i najniži vodostaj s Iloka.** Letva nema
  vlastiti dugi niz, pa su MAX i MIN na kartici bili samo ono što smo
  zabilježili od 14. 9. 2026. Sad ih preuzima s Iloka, letve nasuprot s
  istom kotom nule, uz oznaku „s letve Ilok”. Vlastito očitanje koje ih
  nadmaši i dalje ima prednost.
- **Dionice: isto ugroženo područje uz više nasipa.** Općina ili naselje
  upisano uz jedan nasip nije se dalo upisati uz drugi nasip ni uz cijelu
  poddionicu: obrazac je drugi upis tiho preskakao, i pri ručnom dodavanju
  i pri prijepisu iz dokumentacije. Sad se odbija samo isto područje uz
  isti nasip.
- **Kartica dionice bez nasipa: ugroženo područje uz objekte.** Na
  poddionici bez nasipa ugroženo područje stoji u retku uz objekte, po
  županijama i općinama, kao i uz nasip na drugim dionicama, a ne više
  iznad tablice; tako ga piše i izvoz kartice. Ugroženo područje bez nasipa
  na poddionici koja nasipe ima ostaje iznad tablice.
- **Dnevnik: istodobni upisi se ne gube.** Kad dvoje u isto vrijeme upiše
  bilješku ili naredbu na isti list, ili jedan upisuje dok drugi parafira,
  ovjerava ili objavljuje prijavu, ili dok vodočuvar sprema ili predaje
  obrazac, list zadržava sve upisano. Dosad su oba spremanja javljala
  uspjeh, a na listu je ostajalo samo zadnje; u knjizi verzija bilo je
  zapisano oboje.
- **Dnevni list otvoren prije ponoći sprema se na svoj dan** (Odluke (11.
  10. 2026.)). Obrazac otvoren prije ponoći, a prvi put spremljen poslije
  nje, više se ne odbija jer je dan prošao: upisano se sprema na list dana
  za koji je obrazac otvoren. Obrazac to dokazuje oznakom otvaranja koju
  potpisuje program; nakon ponovnog pokretanja programa oznaka više ne
  vrijedi i obrazac se otvara iznova.
- **Vrh vala ispod nule** ispisivao se za centimetar previsoko (−15,7 cm kao
  −15 umjesto −16). Sad se zaokružuje na najbliži centimetar.
- **Ugradnja arhive s drugog čvora.** Dok se jedna letva namjerno vraća na
  starije izdanje, druga ugradnja u isto vrijeme mogla je preskočiti
  provjeru starosti paketa. Sad svaka ugradnja provjerava svoj paket.
- **Prognoza: rekonstrukcija iz susjeda.** Letvama bez letve na drugoj obali
  rupu dulju od šest sati u računu popunjavaju susjedi na istoj rijeci,
  pomaknuti za vrijeme putovanja vode: Szentborbás iz Barcsa (4 h uzvodno),
  Mohács iz Bezdana (5 h nizvodno), Dunaszekcsőa i Baje, a tako i
  Dunaszekcső, Siga, Aljmaš, Mohovo, Vukovar, Mursko Središće, Vízvár, Novo
  Virje, Vrbovka i Moslavina.
  - Rupa koja je završila može imati najviše 48 sati. Rupa koja traje
    popunjava se najviše 24 sata i nikad dalje od zadnjeg mjerenja susjeda.
  - Na arhivi je 95 % grešaka unutar ±1 do ±20 cm (Drava uz elektrane više,
    Dunav manje), a zadržano zadnje mjerenje griješi i do ±61 cm.
  - Upozorenje „nema mjerenja” postaje napomena odakle su sati i koliko su
    točni. Rekonstruirani sati ne pokazuju se kao mjerenje i ne upisuju se u
    očitanja.
  - Točnost vrijedi samo u rasponu razina na kojem je provjerena (arhiva od
    2015.). Izvan njega (Odluke 11. 10. 2026.) rekonstrukcija i dalje računa,
    pa dnevna prognoza ostaje izdana, ali uz izdanje stoji upozorenje da
    točnost nije provjerena; dnevna koja iz nje računa i satna niz rijeku
    označene su upitnima.
- **Očitanja iz prvog sata nove godine.** Takvo očitanje upisivalo se u
  novu godinu, a kad bi ga netko ispravio ili obrisao, prelazilo je u
  prethodnu. Čvor koji prati samo novu godinu tako nije vidio ni ispravak ni
  brisanje. Godina se sad uvijek računa po hrvatskom vremenu.
- **Karta na čvoru koji pokreće Postava.** Granice sektora, branjenih
  područja i naselja program je tražio u mapi gledano od mjesta iz kojeg je
  pokrenut. Postava čvor pokreće iz same mape podataka, pa karta na takvom
  čvoru nije imala granica. Sad se granice traže uz bazu.
- **Poveznica za poziv** sad ispravno pretvara broj upisan s prefiksom 00
  (npr. 00385 31 123 456).
- **Uvoz niza** sam popunjava sliv postojeće letve i kad je letvu upisao
  korisnik, a ne naziv datoteke.
- **Upute za Linux dopunjene iskustvom s prvim uredskim čvorom**
  (docs/linux.md): što kad port 80 drži drugi web poslužitelj (nginx),
  SSH na Ubuntu Desktopu i preko Tailscalea, uključivanje u postojeću
  mrežu, `sve = true` za uredski čvor i što se tada vidi u dnevniku, `sudo`
  i za čitanje `gocop.toml`, obavezan restart nakon izmjene te vatrozid
  koji je na Ubuntuu zadano isključen.

## 0.0.35-alfa — 11. 10. 2026.

**Odluke od 8. i 11. 10. 2026., upozorenja uz prognozu i sređen uzdužni profil.
Sve čvorove treba nadograditi: nova pravila vrijede tek na čvorovima s ovom
inačicom, a čvor na 0.0.34 zadržava staro ponašanje i ne ruši se na novim
poljima.**

- **Prognoza: upozorenja uz izdanje.** Kad nešto zakaže, prognoza to sama
  kaže. Okvir „Upozorenja uz ovo izdanje” javlja što ne radi i od kada (npr.
  „Mohács (vizugy.hu): nema mjerenja od 7. 10. u 11 h”) i koji su rezultati
  zbog toga upitni: koje letve i od kojeg najranijeg dosega, ili koji dani
  dnevne prognoze. Sitnice su u sklopljenim napomenama: rezervna inačica,
  krivulja izvan raspona, letva bez prognoze. Upozorenje se zapisuje uz
  izdanje i putuje razmjenom, pa ga svaki čvor pokazuje jednako. Ide i u
  Excel, na graf letve i na pločicu kiše. Kad je izdanje starije od 3 sata,
  stranica kaže da je prognoza zastarjela.
- **Satna uskače kad dnevne nema.** Dani bez dnevne prognoze pokazuju satnu
  vrijednost s oznakom „s”, a peti i šesti dan ostaju prazni, s objašnjenjem.
  Stranica čita dnevnu prognozu istog izdanja kao satnu, pa se starija dnevna
  više ne miješa s novijom satnom.
- **Ranija prognoza.** U postavkama prognoze bira se dan i sat, a dobiva se
  Excel kakav je tada izdan, s upozorenjima toga izdanja.
- **Dnevni model** (odluka 15): neuspjelo učenje ponavlja se već idući sat,
  modeli se uče iznova nakon uvoza u arhivu i nakon „Pripremi model”, a dan se
  računa po zagrebačkom vremenu. Popis letvi bez dnevne prognoze ne navodi
  letvu koju je pokrila rezerva.
- **Provjera unatrag** (odluka 16) mjeri i ispravlja promašaje samo na glavnom
  računu, kao živa prognoza; doseg 0 nigdje se ne ispravlja.
- **Uzdužni profil.** Nula se računa iz istih dana na cijelom toku, pa
  mađarske i naše letve stoje usporedivo. S profila ispada mjerilo koje danima
  stoji dok se susjedi miču (na rekordno niskoj vodi Siga, Petreš i Vrbovka) i
  letva koja nakon prekida mjerenja nastavi na drugoj razini. Ispod crteža piše
  koje su izostavljene i zašto.
- **Knjiga vodočuvara i prijave s terena** (odluka 1):
  - Dežurni operater u COP-u čita dnevne listove i prijave svog sektora i
    upisuje bilješku, ali ne parafira i ne zadaje zadatke.
  - Voditelj usluga / Poslovođa ne vidi ni knjigu vodočuvara ni prijave, a u
    dnevnicima usluga A.02 i A.03 samo dnevnik svoje firme.
  - Rukovoditelj dionice čita listove svog područja, a parafira, upisuje i
    (u obrani) zadaje samo ono što se tiče njegove dionice.
  - Ovlaštenik za praćenje ugovora ima sve na svom području.
- **Pregled tuđim očima** (odluka 2): isključen račun gleda se samo za čitanje,
  i kad su upisi tuđim očima uključeni.
- **Lozinka operateru** (odluka 3): uprava sektora daje Dežurnom operateru u
  COP-u svog sektora privremenu lozinku i kod za prijavu izvana.
- **Akti o obrani:**
  - Broj je jedinstven na čvoru; ista oznaka s drugog čvora označi se crveno,
    a sukob rješava voditelj Centra obrane od poplava ili zamjenik
    (odluka 4).
  - „Vrijedi od” se odbija prije otvaranja Dnevnika COP-a i više od 7 dana
    unaprijed; za više od 24 h unatrag ili 3 dana unaprijed traži se potvrda
    (odluka 17).
  - Popis primatelja: kad izvor zakaže ili dionica nema teritorij, nacrt
    nastaje uz upozorenje, a ovjera traži potvrdu. Popis se slaže iznova pri
    ovjeri i pokazuje razliku, a na njemu su firme i rukovoditelji svih
    područja akta (odluka 19).
  - Nacrt akta o stupnju obrane sastavljaju samo voditelj Centra obrane od
    poplava, njegov zamjenik i Dežurni operater u COP-u sektora; ovjera ostaje
    kao dosad. Gumb „Proglasi / prekini” i „Novi akt” vidi samo tko sastavlja
    (odluka 18).
- **Dnevni list vodočuvara:**
  - Za budući dan postoji samo nacrt, bez broja, najviše 30 dana unaprijed;
    predaja je moguća od 00:00 toga dana (odluka 5).
  - Isti vodočuvar i isti dan na svim čvorovima daju isti list, a predan list
    ima prednost; postojeći dvojnici se prijavljuju, ne brišu (odluka 7).
  - List za dan koji je prošao više se ne otvara: tko ga nije otvorio na svoj
    dan, taj dan nije radio. Akt ili prijava za takav dan ide na današnji
    list, uz napomenu. Brojevi idu redom dana; postojeći se ne mijenjaju
    (odluka 6).
  - Nacrt otvoren unaprijed vodočuvar dopisuje dok ga ne preda, i kad mu je
    dan prošao (Odluke 11. 10.).
  - Vodočuvar dobiva upozorenje na listove kojima je dan prošao, a nije ih
    potpisao i predao: na početnoj stranici i u svom dnevniku, s poveznicom
    na svaki list. Upozorava samo list na koji je sam nešto upisao; list koji
    je otvorio samo program (upis akta, „Upiši” rukovoditelja) ne upozorava
    (Odluke 11. 10.).
- **Dežurstva** (odluka 10): zapis bez poznatog mjesta rada program prvo
  pokuša prepoznati iz opisa, a inače je „za provjeru”, izvan zbroja, dok
  uprava centra ne izabere opis.
- **Izvješća** (odluka 12): izmjena predanog izvješća vraća ga u nacrt i traži
  novu predaju. Pamti se prvo vrijeme predaje i tko je mijenjao, a predano se
  povlači, ne briše.
- **Zid događanja:**
  - Objavljene i riješene prijave s terena, samo onima koji ih smiju čitati
    (odluka 20).
  - Prijenos sredstava u drugi sektor javlja se ciljnom sektoru (odluka 11).
- **Rasponi** (odluka 21): preuzimanje i uvoz ne upisuju vodostaj izvan
  raspona, isto kao ručni upis. Stranica letve pokazuje koliko je vrijednosti
  odbačeno i zadnju od njih, a tri akumulacije HEP-a imaju raspon kote.
- **Upis očitanja** (odluke 8 i 9): letva pamti sektore i područja koji je
  prate. Očitanje upisuje svatko s dužnošću u sektoru letve (ne Gost ni
  Preglednik); letva bez ikakvog sektora zadržava dosadašnje pravilo. Autor
  ispravlja svoje očitanje dok je u sektoru, a nakon toga još 72 sata; briše
  samo onaj tko odgovara za letvu.
- **Obrana** (odluka 14): uklonjen je stari kod ručnog proglašenja i računanja
  obrane iz vodostaja. „Valovi obrane u nizu” na historijatu letve pokazuju
  kada bi koji stadij bio dosegnut, samo kao prikaz.
- **Ključ čvora:** kad baza postoji, a datoteke `node-key` uz nju nema,
  čvor ne kreće i kaže što nedostaje i kako ga vratiti. Novi identitet čvora
  moguć je samo izričito, zastavicom `-novi-kljuc-cvora`. Kad nema
  `gocop.toml`, ime čvora uzima se iz baze.
- **Postavke čvora:** opisi u `gocop.toml` su kraći, uz komentirane primjere
  koji se uključuju micanjem znaka `#`, a uvod navodi najčešće izmjene. Uz
  bazu program pri svakom pokretanju zapiše `gocop.toml.primjer` s opisima
  tekuće inačice, pa ih vidi i čvor nadograđen sa starije inačice; postojeći
  `gocop.toml` ne dira, a primjer ne čita.
- **Testovi** (odluka 13): provjere djelatnika, uvoza i razmjene rade na
  izmišljenim osobama sektora P, a provjere registara posebno, prije izdanja.
- **Privremeno imenovanje i rokovi dužnosti** (odluke 5. 10.):
  - Dužnosti su stalne. Privremena ispomoć ističe s prestankom obrane prema
    ovjerenom aktu ili zaključno sa zadanim danom.
  - „Vrijedi zaključno s 14. 10.” prestaje 15. 10. u 0 h.
  - Profil kaže odakle je istek.
- **Pomoć:** u Zahvalama je opet stvarno ime (Mario Spajić); izmišljena imena
  služe samo za primjere i testove.

## 0.0.34-alfa — 4. 10. 2026.

**Stanje obrane iz ovjerenih akata, poništenje akta i ispravci nađeni
sređivanjem koda. Sve čvorove treba nadograditi.**

- **Stadiji obrane se slažu.** Pripremno stanje, redovna i izvanredna obrana i
  izvanredno stanje proglašavaju se prema gore, a ukidaju obrnutim redom: kad
  se ukine redovna obrana, i dalje vrijedi pripremno stanje, dok se i ono ne
  ukine. Veći stadij smije se proglasiti odmah; kad se ukine, a uvjeti za niži
  postoje, niži se proglašava novim aktom. Stanje dionice računa se iz
  ovjerenih akata, pa ga svaki čvor iz istih akata vidi isto. Dosad prekid
  redovne obrane nije mijenjao stanje, a akt koji vrijedi unaprijed nikad nije
  otvorio obranu.
- **Akt stupa na snagu kad u njemu piše.** Kartica dionice pokazuje stadij koji
  vrijedi, od kada i kojim aktom, niže stadije u pozadini i akte koji tek
  stupaju na snagu („stupa na snagu 04.11.2026 09:00”). Isto stanje čitaju
  dnevno izvješće, zid sektora i knjiga dionice.
- **Ovjera pušta samo moguć slijed.** Ne ovjerava se prekid stadija koji ne
  traje, prekid nižeg dok viši traje, ni proglašenje nižeg dok viši traje;
  poruka kaže što tada traje. Ovjera skenom potpisanog akta ima iste uvjete
  kao ovjera u programu, i aktivnu obranu u sektoru, a provjerava se prije
  nego što se sken spremi.
- **Poništenje (storno) akta.** Ovjeren akt koji uopće nije trebao biti izdan
  poništava onaj tko ga je pripremio ili tko ga smije ovjeriti, uz razlog
  (*Akti* → akt → *Poništi akt (storno)*). Poništava se najkasniji akt
  dionice. Poništen akt ostaje u popisu, označen, a ne ulazi u stanje obrane;
  poništenje se potpisuje ključem čvora i razmjenjuje. Ispravak ide novim
  aktom.
- **Povijest obrane** (razdoblja na kartici dionice i historijatu letve)
  izvodi se iz akata, pa poništen akt nestaje i iz nje.
- **Izravne rute obrane uklonjene.** Proglašenje, podizanje i prekid obrane
  mimo akta (adrese koje nijedna stranica nije koristila) više ne postoje.
- **Prava.**
  - Izvješće dionice ili sektora više se ne može prepisati poznatim ID-om iz
    druge dionice ili sektora.
  - Privremena uprava (privremeno imenovanje, zamjena) ne dijeli trajnu
    upravu: dužnosti uprave koje dodijeli, i na nižoj razini, istječu s
    njezinom ovlasti; terenske dužnosti ostaju kako su dodijeljene.
  - Zastavicu globalnog administratora skida samo stalna uprava organizacije.
  - Uloga koju program ne zna (npr. stigla s novijeg čvora) ne daje pravo
    pisanja i ne može se dodijeliti.
  - Isključenom računu briše se sesija i kolačić, pa ponovno uključenje ne
    vraća staru prijavu.
- **Dežurstva.** Ponovljena predaja nakon greške više ne upisuje drugi razmak
  istih sati, pa se isti sati ne plaćaju dvaput. Dežurstvo dulje od 24 sata
  bez stanke upisuje se cijelo (npr. 72 sata kod spašavanja), ali ne
  prešutno: ne potvrđuje se samo, ni kad ga upiše uprava, nego dobiva
  napomenu i čeka da ga uprava pogleda.
- **List vodočuvara.** Odbijena predaja (nema opisa, neobrazložen zadatak) više
  ne briše upisano: list se spremi kao nacrt, a poruka kaže zašto predaja
  nije prošla.
- **Prognoza.** Kreće od izmjerene vrijednosti: ispravak promašaja više se ne
  primjenjuje na sam sat izdavanja (dosad je prognoza kretala nekoliko
  centimetara pored mjerenja). *Generiraj* gazi staro izdanje istog sata, kao
  i čvorovi koji izdanje primaju razmjenom.
- **Ostali ispravci.** Stadij vodotoka u izvješću sektora je najviši stadij
  njegovih dionica, bez obzira na redoslijed izvješća; temperatura i protok
  NaN se ne primaju; kraj dana je ispravan i na dan pomaka sata (vodostaji na
  listu dnevnika COP-a i listu vodočuvara); ovjera akta s neispravnom letvom
  više ne ruši program.
- **Linux.** Upute i instalacijska skripta s provjerom potpisa izdanja
  (docs/linux.md); od ovog izdanja uz izdanje ide i jedinica systemd.
  SECURITY.md: prijava ranjivosti i model povjerenja.
- **Nadogradnja.** Sve čvorove nadograditi na 0.0.34: stariji program ne zna
  za poništen akt pa bi ga i dalje brojao u stanje obrane.
- **Razvoj: sređivanje koda** (radni plan, izvan GitHuba). Pokrivenost testovima
  52,5 → oko 58 %, kritičnog koda 52,5 → oko 61 %, prosječni CRAP 42,5 → oko
  26; `main` rastavljen na korake pokretanja s testom životnog ciklusa čvora.
  Oko 66 sumnjivih ponašanja zapisano je i zaključano testovima; ispravci iz
  ovog izdanja među njima su. Vrata kvalitete znaju za premještaje (funkcija
  izdvojena iz postojeće nasljeđuje njezino stanje) i stabilniji su na
  testovima koji su ovisili o sreći.

## 0.0.33-alfa — 4. 10. 2026.

**Ovlašteni primatelj, primanje na daljinu i članstvo koje čvor sam pokaže.
Sve čvorove treba nadograditi.**

0.0.32-alfa je povučen: njegova Docker slika stigla je na ghcr.io prije nego
što su u članstvu nađene dvije slabosti (rok članstva koje izda primatelj i
nepotpisani opozivi, ispravljeno niže); izdanje za Windows nije izašlo.
Nadograditi izravno na 0.0.33.

- **Članstvo u certifikatu.** Čvor pri svakom spajanju pokaže svoju potvrdu
  članstva (i ovlast za primanje, ako je ima). Drugi član je provjeri ključem
  mreže, pa novo računalo ne treba uparivati sa svakim čvorom: dovoljno je da
  ga primi jedan, a s ostalima se sinkronizira odmah, i prije nego što im
  njegova potvrda stigne razmjenom. Stariji programi taj dio certifikata
  preskaču.
- **Ovlašteni primatelj.** Nositelj ključa mreže može članu dati ovlast da
  prima druge (Administracija → Čvor, mreža i sinkronizacija → *Daj ovlast za
  primanje*), npr. uredskom poslužitelju, a ključ mreže ostaje kod nositelja.
  Članstvo koje primatelj izda nosi njegovu ovlast, pa ga svaki član provjeri
  sam. Ovlast vrijedi dvije godine, a članstvo koje primatelj izda najviše
  dok vrijedi njegova ovlast; to provjerava svaki član, pa ni ključ primatelja
  nakon isteka ovlasti ne može izdati članstvo s datumom unatrag. Ovlast daje
  samo nositelj ključa mreže.
- **Potpisan opoziv, koji vrijedi i za potvrdu koju čvor pokaže sam.**
  Opoziv članstva ili ovlasti zapisuje se u knjigu i putuje svim čvorovima;
  opozvana potvrda ne vrijedi ni kad je čvor pokaže pri spajanju. Opoziv
  ovlasti potpisuje ključ mreže, a opoziv članstva ključ mreže ili primatelj
  koji je to članstvo izdao; nepotpisan opoziv ne vrijedi, a opoziv se ne
  poništava (ponovno primanje izdaje novo članstvo). Oduzeta ovlast poništava
  članstva svih računala koja je primatelj primio, a ekran ih nabroji da ih
  se po potrebi primi ponovno. Opoziv članstva ovlaštenog primatelja oduzima
  mu i ovlast, pa ga može napraviti samo nositelj ključa mreže.
- **Primanje na daljinu.** Kad novo računalo i ured nisu u istoj lokalnoj
  mreži: na novom računalu *Postavljanje → Postojeća mreža → Napravi
  zahtjev*. Ono pokaže **kod za primanje** (8 znakova, npr. `7KQ4-M2XD`);
  datoteka zahtjeva ide primatelju e-poštom, a kod mu čovjek pročita
  telefonom. Primatelj učita zahtjev pod *Primanje na daljinu*, upiše kod i
  preuzme potvrdu, a novo računalo je učita na *Postavljanju*. Zahtjev i
  potvrda nose dokaz ključem izvedenim iz koda (scrypt), pa se podmetnuta
  datoteka odbija na obje strane, a kod se iz presretnute datoteke ne može
  pogoditi. Potvrda nosi i čvorove s adresom, pa sinkronizacija kreće odmah,
  a kad stignu djelatnici, stranica sama vodi na prijavu.
- **Kod uparivanja s obvezom unaprijed.** Strana koja zove obveže se na
  nasumičan broj prije nego što vidi broj druge strane, a kod ovisi o oba
  broja i oba ključa. Dosad je napadač u sredini mogao za nekoliko sekundi
  naći ključ koji daje isti kod na oba ekrana; sada je kod za njega slučajan
  (1 : 1 000 000). Uparivanje sa starijim programom se odbija.
- **Početna lozinka i svjež čvor samo iz lokalne mreže.** Početna lozinka
  računa `admin`, uparivanje svježeg čvora bez prijave i stranica
  *Postavljanje* vrijede samo s ovog računala ili s privatne adrese, kao za
  PIN. Dosad ih je odbijao samo zahtjev kroz tunel, pa je svjež čvor
  izravno izložen internetu (npr. kroz proslijeđen port) mogao preuzeti
  svatko tko zna početnu lozinku.
- **Nadogradnja.** Sve čvorove nadograditi na 0.0.33: stariji program
  ne prepoznaje članstvo koje je izdao ovlašteni primatelj i ne uparuje se s
  novim.
- **Razvoj: provjera kvalitete koda** (`make quality`, docs/CODE_QUALITY.md).
  Mjeri testove, race, coverage, složenost, CRAP, duplikacije i lint, a novi kod
  uspoređuje s izmjerenim početnim stanjem: zatečeni dug ne ruši provjeru, ali
  pogoršanje da. Kod iz ovog izdanja je prošao, uz vremenski ograničenu iznimku
  za rast primjene sinkroniziranih zapisa (`applyOne`), koja je prva stavka
  sređivanja. Uz to su riješena tri statička nalaza iz 0.0.31, bez promjene
  ponašanja.

## 0.0.31-alfa — 4. 10. 2026.

**Karte s OpenStreetMapa stvarno rade.**

- OpenStreetMapov poslužitelj pločica svakom zahtjevu preglednika bez adrese
  stranice vraća pločicu „Access blocked” (osm.wiki/Blocked). Stranice
  goCOP-a imaju `Referrer-Policy: same-origin`, pa adresa nikad nije išla
  van. Karte sada pločicama šalju samo ishodište (npr.
  `https://cop.primjer.hr`), bez putanje i upita; ostali zahtjevi stranice i
  dalje ne odaju ništa. Pločice koje poslužitelj slaže u PDF već su prolazile.
- Slika za spremnik je klasični Docker manifest: od ovog izdanja NAS sam
  javlja nadogradnju (za prelazak na ovu još jednom *Force update*).

## 0.0.30-alfa — 4. 10. 2026.

**Karte ponovno rade; NAS sam javlja nadogradnju.**

- **Pločice karte s OpenStreetMapa.** Wikimedia je svoje pločice zatvorila
  za sve osim vlastitih stranica (403), pa karte nisu radile ni na jednom
  čvoru. Zadani izvor je sada OpenStreetMap (`tile.openstreetmap.org`), s
  istim podacima i izgledom. Čvor koji u `gocop.toml` ima upisan stari
  Wikimedijin izvor sam prelazi na OpenStreetMap i to zapiše u dnevnik.
  Vidi docs/karta.md (pravila korištenja; za stotine računala vlastiti
  poslužitelj pločica ili podloge DGU-a).
- **Slika za spremnik bez potvrde podrijetla.** S njom je registar davao OCI
  indeks, a provjera nadogradnje na NAS-u traži klasični Docker manifest,
  pa nikad nije javljala novo izdanje (trebao je *Force update*). Od ove
  slike NAS sam pokaže nadogradnju; za prelazak na nju još jednom
  *Force update*.
- Slika nosi ikonu (valovi) i poveznicu *WebUI* za popis spremnika na NAS-u.

## 0.0.29-alfa — 4. 10. 2026.

**Ime čvora, Postavljanje bez javne lozinke i Postava 1.1.0.** Postojeći
čvorovi ništa ne osjete: zadržavaju svoja imena i račune.

- **Jedinstveno ime čvora.** Dosad je svaki čvor kojem nitko ne upiše ime
  bio `gocop-cvor`, pa bi dva takva računala u mreži tiho prepisivala ključ
  jedno drugome i miješala zapise. Ime se sada zadaje prije prvog pokretanja
  (instalacijski program, `gocop.toml`, `-node`), a inače ga svjež čvor
  izabere sam (ime računala i četiri nasumična znaka) i upiše u `gocop.toml`.
  Postojeća baza bez upisanog imena zadržava `gocop-cvor`.
- **Uparivanje odbija dvojnike**: računalo koje nosi ime ovog čvora ili ime
  poznatog čvora s drugim ključem, uz poruku što učiniti; ključ poznatog
  čvora više se nigdje ne prepisuje tiho.
- **Postavljanje svježeg čvora** (`/postavljanje`): nova mreža s vlastitim
  računom globalnog administratora (početni `admin` se isključuje), uz
  izričitu potvrdu da je to prvo računalo nove mreže, ili put do uparivanja
  s postojećom. Radi samo s tog računala ili uz jednokratni kod iz dnevnika
  (poslužitelji, npr. NAS s Dockerom); kroz tunel ne.
- **Početna lozinka pod Postavom samo s tog računala**: čvor sluša za cijelu
  lokalnu mrežu, pa u uredu javnu lozinku iz uputa više ne može upotrijebiti
  nitko osim vlasnika.
- **`gocop -pripremi`**: Postava prije prvog pokretanja upiše ime čvora iz
  instalacijskog programa; postojeće ime nikad ne mijenja. Dio ugovora s
  Postavom, uz test.
- **Postava 1.1.0** (zasebno izdanje `postava-v1.1.0`): u instalacijskom
  programu ime računala u mreži i važan izbor nove ili postojeće mreže (uz
  potvrdu za novu), pri prvom pokretanju otvara *Postavljanje*; *Ukloni goCOP*
  u izborniku Start i u izborniku ikone; ponovno pokrenut instalacijski
  program nudi *Popravi ili nadogradi* ili *Ukloni goCOP*.

## 0.0.28-alfa — 3. 10. 2026.

**goCOP Postava: instalacija, nadogradnja i ikona u traci.** Prvo izdanje s
gotovim programima na GitHubu; od njega Postava može instalirati i nadograditi
čvor.

- **Programi uz izdanje.** Uz svako izdanje na GitHubu stoje programi za
  Windows (amd64), Linux (amd64) i macOS (arm64, amd64), `SHA256SUMS` i
  potpis `SHA256SUMS.sig` ključem izdanja. Ključ ne odlazi na GitHub: izdanje
  nastaje kao nacrt i objavljuje se tek nakon potpisa.
- **goCOP Postava** (`gocop-postava.exe`, svoja izdanja `postava-v…`): mali
  program koji instalira goCOP za korisnika bez administratorskih prava,
  preuzme najnovije potpisano izdanje (ili ga uzme s USB-a), pali i gasi
  čvor, drži ikonu valova u traci, stavlja `gocop` u PATH i u pokretanje pri
  prijavi. Nadogradnja je na klik: provjera potpisa, kopija baze, zamjena,
  provjera da novo izdanje odgovara, a ako ne odgovori, vraćanje prethodnog.
  Postava nikad ne mijenja samu sebe, pa na Windowsu ne treba prepisivati
  program koji radi. Instalacijski program za Windows (`goCOP-postava-….exe`,
  Inno Setup) i upute u poglavlju 6 administratorskih uputa.
- **Za Postavu u čvoru:** `gocop -version` ispiše samo izdanje,
  `gocop -upravitelj` se uredno gasi kad mu se zatvori standardni ulaz
  (Windows nema SIGTERM), a `GET /zdravlje` javlja izdanje samo zahtjevu s
  istog računala (kroz tunel i iz mreže je 404). Taj ugovor čuva test.
- **Ikona programa** (valovi) i podaci o izdanju u programima za Windows.

## 0.0.27-alfa — 3. 10. 2026.

**Ovlasti, oporavak administratora i novi izgled.** Nadograditi najprije čvor
dostupan kroz tunel. Nakon nadogradnje dio djelatnika treba ponovno upisati
lozinku e-pošte (vidi Sandučić), a pravo pisanja suženo je na doseg dužnosti
(vidi Ovlasti).

- **Adresa koju potvrdi administrator.** PIN za prijavu izvana ide i na adresu
  izvan dopuštene domene (npr. djelatnika licencirane firme) kad je globalni
  administrator na tuđem računu, ne tuđim očima, u uređivanju profila označi
  *Adresa je provjerena*. Potvrda pamti tko ju je dao i kada, stiže na sve
  čvorove i vrijedi samo za tu adresu; vlastita promjena adrese je briše.
  Adresu koju ima još netko PIN ne dobiva ni potvrđenu.
- **Oporavak lozinke s konzole.** `gocop -ponisti-lozinku ime` na računalu na
  kojem čvor radi (u Dockeru kroz `docker exec`, vidi upute) postavlja
  privremenu lozinku i ispiše je jednom; gasi prijave, zapamćena računala,
  prijave na čekanju i privremene kodove, uklanja potpisni ključ i spremljenu
  lozinku e-pošte. Prava računa ne mijenja; isključen račun uključuje tek
  izričita zastavica `-aktiviraj`. Kroz web i razmjenu se ne može pokrenuti.
- **Lozinka koju postavi netko drugi** (poništenje, lozinka upisana u obrascu
  djelatnika, oporavak s konzole) uklanja osobni potpisni ključ, zaključan
  starom lozinkom: dosad je obavezna promjena lozinke na njemu zapinjala.
  Već potpisani dokumenti ostaju provjerljivi; novi ključ osoba napravi na
  profilu. Lozinka iz obrasca sada se mora zamijeniti pri prvoj prijavi.
- **Sandučić.** Spremljena lozinka e-pošte briše se uz poništenje i lozinku
  od administratora, a na svim čvorovima prestaje vrijediti čim se promijeni
  lozinka za goCOP (i vlastitom promjenom). Pri prvom pokretanju ovog
  izdanja brišu se i lozinke e-pošte za koje se ne može potvrditi da su
  spremljene uz sadašnju lozinku za goCOP; te treba upisati ponovno. Tko
  poništi tuđu lozinku više ne čita tuđu poštu, a tuđim očima sandučić se
  ne otvara.
- **Ovlasti.**
  - Pravo pisanja ide po dosegu dužnosti: dužnost sektora piše u sektoru,
    dužnost područja u svom području, dužnost na dionicama na tim dionicama,
    njihovim objektima i aktima te u dnevnicima svog područja i COP-a.
    Dosad je dužnost područja ili dionice pisala po cijelom sektoru.
  - Sektor dužnosti uvijek se uzima iz područja, a dionice moraju biti iz
    tog područja; uprava ne dodjeljuje dužnost sama sebi.
  - Račun bez aktivne dužnosti, isključen račun i globalnog administratora
    zadužuje samo globalni administrator; uprava koja ne smije uređivati
    cijeli račun dodaje samo ispomoć (bez primarnosti i vlastitog naziva).
  - Lozinku i privremeni kod uprava daje samo osobama niže razine kojima
    smije uređivati cijeli račun; osobama s dužnošću na njezinoj razini
    uprave ili višoj daje ih viša razina ili globalni administrator.
    Dužnost koja daje upravu na njezinoj razini privremena uprava dodjeljuje
    najdulje do isteka vlastite uprave nad tim sektorom ili područjem, a
    spremanje tuđe postojeće dužnosti joj ne skraćuje rok.
  - Zastavicu globalnog administratora postavlja samo stalna uprava
    organizacije, ne privremena.
  - Tuđim očima tuđa spremljena lozinka e-pošte ne koristi se nigdje (ni
    sandučić, ni adresar i njegova usporedba s imenikom, ni slanje akta).
  - Adresa e-pošte koju već ima drugi aktivni račun odbija se svima;
    korisničko ime koje postoji i drugim slovima se odbija.
  - Uklanjanje potpisnog ključa traži lozinku; tuđim očima ključ se ne
    pravi ni ne uklanja. Novi certifikati nose „Ime Prezime (korisničko)”.
- **Izgled u bojama Hrvatskih voda.** Jedan jezik ploča u cijeloj aplikaciji,
  sređena tamna tema i *Administracija › Tema*: glavna boja, naglasak i gumb
  za svijetlu i tamnu temu, s pregledom i provjerom čitljivosti (ispod 3:1
  tema se ne sprema). Tema putuje razmjenom. Karta u tamnoj temi, ikone koje
  su nedostajale i čitljiviji sitni tekst.
- **Uzdužni profil na mobitelu.** Crtež je visok za čitljive natpise i lista
  se vodoravno od nizvodnog kraja; preko cijelog zaslona popuni vidljivi dio
  zaslona (i na iPhoneu), a oblačić s vrijednostima radi i na dodir.

## 0.0.26-alfa — 3. 10. 2026.

**PIN za prijavu izvana.** Nadograditi najprije čvor dostupan kroz tunel.
Prekidač je zadano isključen: dok ga administrator ne uključi, PIN se ne
traži. Odmah vrijede pravila za vlastitu adresu e-pošte, brojanje prijava na
Exchange i gašenje prijava uz lozinku od administratora (stavke ispod).

- **Drugi korak prijave izvana.** Prijava kroz posrednika ili s javne adrese
  nakon točne lozinke traži šesteroznamenkasti PIN poslan na službenu
  e-poštu osobe (zadano samo `@voda.hr`), rezervni kod s profila (deset
  jednokratnih) ili privremeni kod administratora (24 h, jednom). Prijava iz
  lokalne mreže PIN nikad ne traži. PIN vrijedi 10 minuta i jednom; pet
  krivih upisa poništi prijavu na čekanju, deset u satu zaključa upis kodova
  na sat. Preglednik se može zapamtiti na 30 dana; promjena lozinke, na bilo
  kojem čvoru, to poništi. Radi samo preko HTTPS-a (posrednik mora slati
  `X-Forwarded-Proto: https`, što cloudflared radi sam); izvana preko
  nešifriranog http-a prijava se odbija jasnom porukom.
- **Pošiljatelj PIN-a.** Račun u domeni upisuje se na čvoru iza tunela
  (Administracija → E-pošta), provjeri prijavom na Exchange i čuva šifriran
  ključem čvora. PIN se šalje bez kopije u Poslanim stavkama i ne piše u
  dnevnik. Kad Exchange odbije lozinku, slanje staje dok je administrator ne
  upiše ponovno; kad poslužitelj nije dostupan, stane na pet minuta. Najviše
  tri PIN-a osobi u 15 minuta i 60 na sat po čvoru.
- **Prekidač** je zajednička postavka, a uključuje se samo izvana preko
  HTTPS-a, na čvoru koji ima pošiljatelja i nakon uspješnog probnog PIN-a;
  isključuje se odasvud. Čvor koji je u zadnjih sedam dana (otkad program
  radi) primio prijavu izvana, a PIN nema čime slati, diže uzbunu na
  stranicama administracije i u dnevniku; čvor samo u lokalnoj mreži je ne
  diže.
- **Prijave računa u domeni** (lozinka osobnog sandučića i pošiljatelj PIN-a)
  broje se po osobi i računu: najviše tri u pola sata, da goCOP ne zaključa
  račun u domeni. Prijava koju poslužitelj primi briše brojač tog računa i
  osobi ne troši upis; uz to vrijede najviše tri neprihvaćena upisa lozinke
  osobe u 15 minuta po obrascu, pa je pogađanje tuđih lozinki kroz goCOP
  sporo (vlastita točna lozinka više ne briše tu granicu).
- **Veza prema Exchangeu po imenu i lozinci.** Prijavljena veza dosad se
  dijelila po imenu računa, pa je druga lozinka istog imena (i druga osoba
  koja upiše tuđe ime) prolazila vezom vlasnika: kriva lozinka spremala se
  kao provjerena, a tuđi sandučić se mogao čitati. Sada svaka lozinka ima
  svoju vezu, a upis lozinke uvijek se provjerava novom prijavom.
- **Profil i Korisnici.** Osoba vidi svoja zapamćena računala i rezervne
  kodove; administrator izdaje privremeni kod. Vlastitu adresu e-pošte osoba
  mijenja samo iz lokalne mreže, uz trenutnu lozinku i tek nakon zamjene
  početne lozinke; adresa mora biti u
  dopuštenoj domeni (zadano `voda.hr`) i ne smije pripadati drugom aktivnom
  djelatniku, a promjena se javlja na staru adresu.
- **Lozinka koju administrator postavi** kroz obrazac korisnika gasi i
  otvorene prijave te osobe, kao poništenje lozinke.
- **Vremena iz razmjene** s pomakom koji mjesna zona nema (npr. čvor s
  `TZ=UTC`) spremaju se čitljivo u svim tablicama, ne samo u dnevnicima.

## 0.0.25-alfa — 2. 10. 2026.

**Sigurnosno učvršćivanje.** Nadograditi najprije čvor dostupan kroz tunel.

- **Uparivanje i primanje u mrežu samo administrator.** Dosad je svaki
  prijavljeni korisnik, i kroz tunel, mogao upariti svoje računalo i dobiti
  članstvo u mreži, a s njim sve podatke. Sada uparivanje pokreće i potvrđuje
  globalni administrator; svjež čvor bez računa nudi uparivanje samo iz
  lokalne mreže, nikad kroz tunel.
- **Zadana lozinka izvana ne vrijedi.** Javna je, pa prva prijava njome ide iz
  lokalne mreže; izvana s privremenom lozinkom od administratora.
- **Prijava.** Poruka ne otkriva postoji li račun ni je li deaktiviran (ni
  vremenom odgovora). Pokušaji se broje po imenu s adrese, po adresi i, za
  prijave izvana, po imenu, pa napadač više ne zaključava tuđi račun s pet
  pokušaja, a napad s interneta ne zaključava prijavu iz ureda. Ponovni upis
  lozinke (potpis, ovjera, e-pošta) ograničen je na tri pokušaja u 15 min.
  Promjena lozinke gasi ostale prijave te osobe na istom čvoru.
- **Sesija.** Kolačić je iza HTTPS-a (tunel) i `Secure`; identifikator sesije
  je nasumičan (UUIDv4, 122 bita) umjesto vremenskog.
- **Zaštita od tuđih stranica.** Izmjene (POST) koje pokrene tuđa web-stranica
  odbijaju se; usporedba imenika s Exchangeom, koja mijenja podatke, ide
  preko POST-a umjesto GET-a.
- **XSS.** Geometrija vodotoka, nazivi iz registra u obrascu dionice i nazivi
  koje javljaju računala s lokalne mreže (uparivanje) idu u stranicu samo kao
  tekst. Privici e-pošte i slike poslužuju se u pješčaniku; u pregledniku se
  otvaraju samo PNG, JPEG, GIF i WebP, a SVG i HTML se preuzimaju.
- **Zaglavlja.** `nosniff`, `Referrer-Policy: same-origin`, zabrana ugradnje u
  okvir, osnovni CSP i `Permissions-Policy`; iza HTTPS-a HSTS.
- **Pouzdani posrednici.** Adresa klijenta iz `CF-Connecting-IP` vrijedi samo
  od pouzdanog posrednika (zadano ovo računalo i privatne mreže; suzi se u
  `gocop.toml` `[web] pouzdani_posrednici`); zahtjev sa zaglavljem posrednika
  uvijek je vanjski. Krivo zadan posrednik zapisuje se u dnevnik.
- **Ograničenja.** Rokovi po ruti (obična stranica minuta, uvozi i izvozi 30
  min, tok događaja bez roka uz ping), tijelo zahtjeva zadano 2 MB, rute s
  datotekama svoje granice; prevelika datoteka odbija se umjesto da se reže.
  Poruka razmjene najviše 256 MiB, delta 32 MiB (ostatak odmah u nastavku),
  tunel 32 veze i 2 po klijentu uz rukovanje od 5 s, port razmjene 32
  rukovanja, a razmjena najviše 4 odjednom (višak dobije „čvor je zauzet”).
- **`/api/areas`** samo prijavljenima; sigurne povratne adrese.
- **GitHub provjera.** `go vet`, testovi i `govulncheck` na svako slanje i
  tjedno; slika za spremnik gradi se tek kad provjera prođe.
- **Vremena dnevnika iz razmjene** čitljiva su i na čvoru čija zona nije
  hrvatska.

## 0.0.24-alfa — 2. 10. 2026.

**Nadogradnja redom** — najprije stalni čvor, odmah zatim ostali. Dok svi ne
rade na ovom izdanju, ne mijenjati djelatnike ni zaduženja: 0.0.23-alfa i
starija izdanja pri pokretanju još prekodiraju korisnike i zaduženja.

**Tok obavijesti samo prijavljenima** — `/api/events` bio je otvoren bez
prijave i drugim web-stranicama, a pri izmjeni djelatnika slao je njegov cijeli
zapis, s telefonima i e-poštom; na čvoru dostupnom kroz tunel mogao ga je
čitati bilo tko. Sada ga dobivaju samo prijavljeni, s iste stranice, a
obavijest o djelatniku ili zaduženju nosi samo identifikator.

**Razmjena javlja izdanje programa** — čvorovi u razmjeni javljaju na kojem
izdanju rade. Pločica „Razmjena s čvorovima” i stranica Sinkronizacija
pokazuju izdanje svakog čvora. Za čvor na drugom izdanju stoji upozorenje da
treba ažurirati stariji od dvaju čvorova, a za čvor koji izdanje ne javlja da
njega treba ažurirati. Pločica tada ne javlja da je sve usklađeno.

**Izmjena čuva polja novijeg programa** — kad čvor izmijeni zapis, polja koja
njegov program ne poznaje (dodao ih je noviji program) prepisuju se iz
prethodne verzije. Dosad ih je čvor sa starijim programom svakom izmjenom
tiho brisao. Polje koje je korisnik ispraznio ne vraća se. Isto vrijedi za
popravke podataka pri pokretanju, koji sad polaze od zadnje verzije u knjizi.

**Zapis novije sheme se ne prepisuje** — svaka verzija nosi shemu svog
entiteta (zasad je svima 1). Zapis koji je zadnji izmijenio program s novijom
shemom ovaj ne prepisuje, nego javlja da prije uređivanja treba ažurirati
goCOP. Popravci podataka, postavke obračuna i katalog sredstava takav zapis
pri pokretanju preskoče i to zapišu, a čvor se normalno pokrene. Zapisi
novije sheme i entiteti koje program ne poznaje spremaju se i prenose dalje,
a zapisnik i pločica razmjene javljaju da treba ažurirati goCOP. Paket `.cop`
starije inačice i dalje se ugrađuje, a paket novijeg programa odbija se uz istu
poruku.

**Arhivirano nestaje i na drugim čvorovima** — obrisana bilješka uz arhivsku
vrijednost ostajala je na čvorovima koji su je primili; sada se i tamo
uklanja. Isto vrijedi za vezu dionice s obrisanom letvom te za epizode
obrane, ispravke arhive i nazive razina ustroja kad stignu arhivirani (nazivi
se tada vraćaju na zadane).

**Korisnici i zaduženja se više ne prekodiraju** — novi korisnik odmah dobije
stalni identifikator iz korisničkog imena, kao i korisnici iz početnih
podataka; kad je taj već zauzet (obrisan ili preimenovan račun), dobije
nasumični. Pokretanje zato više ne prekodira ni korisnike ni zaduženja.
Prekodiranje je mijenjalo već razmijenjene verzije na mjestu, pa je ista
verzija na dva čvora imala različit sadržaj, a brojanje zaduženja jednom je
spriječilo pokretanje čvora (0.0.17-alfa).

**Sažimanje knjige čuva granicu svakog čvora** — „Sažmi knjigu” (Administracija
→ Održavanje baze) više ne briše zadnju verziju koju je neki čvor upisao u
kanal, ni kad je zapis poslije izmijenio drugi čvor. Bez nje bi granica tog
čvora pala, a drugi čvorovi slali bi te verzije natrag svakom razmjenom.

## 0.0.23-alfa — 2. 10. 2026.

**Arhiva kiše raste i na čvoru koji ne preuzima** — čvor nije primao pakete
za letve koje je nekad sam sagradio iz svog stabla, pa je laptop, otkad
vodostaje i kišu preuzima kućni server, ostao bez novih zapisa 35 Pljuskovih i 6
DHMZ-ovih kišomjera. Čvor koji sam preuzima i dalje čuva svoje letve; čvor
koji ne preuzima ugrađuje paket kad on nosi sve što lokalna letva ima (do
istog ili kasnijeg dana i barem jednako zapisa). Paket koji seže kraće se ne
ugrađuje, pa se ništa ne gubi.

## 0.0.22-alfa — 2. 10. 2026.

**Ploča razmjene više ne broji poslano kao neposlano** — čvor je pamtio dokle
drugi čvor zna onako kako mu je ovaj javio na početku razmjene, pa je ono što
mu je u istoj razmjeni poslao do sljedeće razmjene brojao kao da još čeka
(kućni server je laptopu stalno „slao još 101 verziju”, a laptop je bio usklađen).
Zapamćena granica sada uključuje i poslane verzije.

## 0.0.21-alfa — 2. 10. 2026.

**Prva razmjena odmah nakon pokretanja** — pola minute nakon pokretanja, a ne
nakon punog razmaka od pet minuta: ažuriranje ili nekoliko pokretanja zaredom
više ne ostavljaju čvorove neusklađene četvrt sata.

**Kazalo arhive bez starih verzija** — pri pokretanju i svakih šest sati iz
knjige se brišu zamijenjene verzije kazala arhive (vrijedi samo zadnje izdanje
letve). Uklanja i oko 4.700 zapisa nakupljenih dok su se čvorovi nadglasavali.

## 0.0.20-alfa — 2. 10. 2026.

**Naziv čvora stiže do drugih čvorova** — naziv upisan u `gocop.toml` nakon
uparivanja čvor pri pokretanju sam objavi, pa ga drugi čvorovi vide umjesto
imena računala iz uparivanja. Mijenja se samo naziv; javne adrese ostaju.

## 0.0.19-alfa — 2. 10. 2026.

**Kazalo arhive bez nadglasavanja** — čvor objavljuje paket arhive samo kad je
njegovo izdanje novije od onoga što kazalo već ima. Kad je stalni čvor kao novi
izdavač izdao novija izdanja kišomjera, laptop je svake dvije minute ponovno
objavljivao svoja starija, a stalni čvor svoja: knjiga je rasla po 1.200
zapisa na sat, a pločica je stalno javljala „šalje se još 40 verzija”.

**„Javlja se sam” umjesto „ne odgovara”** — čvor s nedavnom uspješnom
razmjenom prikazuje se kao na mreži i kad ga ovaj čvor ne može nazvati (laptop
izvan kuće sam zove kroz tunel), uz tu napomenu umjesto greške mreže.

## 0.0.18-alfa — 2. 10. 2026.

**Izvoz prognoze uvijek svjež** — poveznice „Izvoz u Excel” i „Pričuvni
izračun” pri svakom učitavanju stranice dobivaju novu adresu, pa preglednik
ne može dati staru spremljenu datoteku (kopija spremljena dok je Cloudflare
slao „čuvaj 4 sata” inače bi i dalje stizala iz preglednika).

## 0.0.17-alfa — 2. 10. 2026.

**Čvor se pokreće bez obzira na redoslijed zaduženja** — pri pokretanju se
zaduženja prekodiraju na stalne identifikatore „korisnik + redni broj”, a broj
se uzimao iz redoslijeda redaka u lokalnoj bazi. Razmjena upiše zaduženja kako
stignu, pa je na drugom čvoru redoslijed bio obrnut: prekodiranje je zamijenilo
dva zaduženja, palo na jedinstvenosti i čvor se nije dao pokrenuti. Zaduženje
koje već nosi stalni identifikator svog korisnika sad ostaje kakvo jest, a
staro nasumično dobije prvi slobodan broj.

## 0.0.16-alfa — 2. 10. 2026.

**Ništa u priručnu memoriju posrednika** — svaki odgovor osim `/static/` nosi
`Cache-Control: private, no-store`. Cloudflare je izvoz prognoze (`.xlsx`)
prema nastavku čuvao do 4 sata i davao ga svakome, i bez prijave: drugi
korisnik dobivao je staru prognozu, a izvoz se dao preuzeti bez računa. Uz
ovo je na Cloudflareu dodano pravilo da se za domenu poslužitelja ništa ne sprema.

## 0.0.15-alfa — 2. 10. 2026.

**Upozorenja DHMZ-a pregledno** — zeleno upozorenje (DHMZ-ovo „nema
upozorenja”) više se ne prikazuje kao upozorenje: umjesto sedam istih kartica
stoji jedan redak „županija: nema upozorenja” s razdobljem, a „drugdje u
Hrvatskoj” broji samo prava upozorenja. Redak unutar kartice nosio je klasu
crvenog upozorenja (ružičasta traka u svakoj kartici), a obojena upozorenja
dobila su tamnu temu, pa su čitljiva.

## 0.0.14-alfa — 2. 10. 2026.

**Letva razmjenom sa svim poljima** — primljena letva nije upisivala šest
polja koja zapis nosi: uvoz s Geolux HydroViewa (`telemetrija_site`,
`telemetrija_uvoz`), ograde niza, povijest, opis vodokaza i datum osnivanja.
Stalni čvor zato nije preuzimao 31 HydroView letvu, među njima dva vrha lanca
(Beničanci – Prkos, Kapelna), i prognoza je stala. Čvor pri pokretanju letve
obnovi iz knjige, pa se polja popune sama. Novi test prenosi letvu sa svim
poljima s čvora na čvor i pada čim letva dobije polje koje razmjena ne prenosi.

## 0.0.13-alfa — 2. 10. 2026.

**Razmjena kroz tunel bez rušenja** — WebSocket na strani poslužitelja nema
adresu druge strane, a bilješka o razmjeni ju je ispisivala: prva veza kroz
tunel srušila je čvor. Veza kroz tunel sad ima svoju adresu, a greška u jednoj
vezi razmjene više ne može srušiti cijeli čvor — veza se zatvori i zapiše.

## 0.0.12-alfa — 2. 10. 2026.

**Razmjena kroz web tunel** — čvor koji izvana smije samo na web (Cloudflare
tunel, bez otvorenog porta) prima razmjenu i na `https://<adresa>/razmjena/tunel`,
kroz WebSocket. Unutra teče isti TLS s ključevima čvorova kao na portu razmjene:
nepoznati ključ ne dobiva ni bajt, a tunel vidi samo šifrirane bajtove. Druga
strana se onamo spaja kad je adresa čvora `https://domena` (Postavke →
Domenski čvorovi); u istoj mreži prvo se pokušava port razmjene.

**Razmjena na naslovnoj** — pločica „Razmjena s čvorovima”: za svaki upareni
čvor zadnja razmjena, primljeno i poslano i koliko se još šalje ili prima;
napredak arhive (ugrađeno od koliko paketa, što se upravo ugrađuje, koliko se
još dohvaća); sadržaj koji čeka dohvat; tko izdaje prognozu i kad je stiglo
zadnje izdanje, s upozorenjem kad je starije od tri sata. Kad je sve usklađeno,
jedan redak. Osvježava se sama.

## 0.0.11-alfa — 2. 10. 2026.

**Kiša razmjenom** — uz svako izdanje prognoze idu mjerenja kišomjera zadnjih
48 sati i satna kiša Open-Meteo po točkama slivova s prognozom (oko 80 kB po
izdanju). Čvor koji ne izdaje prognozu kišu upiše u svoju bazu oborina, pa i
on ima svježa očitanja kišomjera, ne samo arhivu.

**Arhiva kiše raste sama** — nakon noćnog ulaganja kiše izdavač odmah izda
pakete promijenjenih kišomjera i kazalo pošalje razmjenom, bez ručnog
izdavanja arhive.

**Izdavanje nastavlja primljeni niz** — čvor koji je letvu primio paketom, a
sam je još nije izdavao, nastavlja broj izdanja onoga od koga ju je primio:
isti sadržaj zadrži broj, novi dobije sljedeći. Inače bi čvor koji preuzme
izdavanje krenuo od v1, a ostali bi ga odbili kao starije izdanje.

## 0.0.10-alfa — 2. 10. 2026.

**Kiša se ne ulaže bez stabla izvornih datoteka** — čvor koji izdaje prognozu
jednom dnevno ulaže izmjerenu kišu u arhivu i letvu iznova gradi iz stabla.
Čvor koji je arhivu dobio paketima stabla nema, pa bi gradnja meteorološkim
postajama povijest svela na zadnja četiri dana. Bez stabla se ulaganje sad
preskače i javlja u ispisu kruga.

**Telemetrija jasnije** — računi nose naziv sustava i adresu (Geolux HydroView,
hdv.voda.hr; mobilna stranica Hrvatskih voda, mletva.voda.hr), a stranica kaže
treba li ih ovaj čvor: računi trebaju samo čvoru koji preuzima vodostaje.

## 0.0.9-alfa — 2. 10. 2026.

Popravci koje je pokazao prvi stalni čvor (kućni server) pri prvoj razmjeni.

**Prva razmjena bez rupa na površini** — novi čvor registar prima u paketima
po 5000 verzija, pa je naselje znalo stići prije svoje općine i ostati samo u
knjizi (2205 naselja i jedna dionica). Neuspjeli zapisi sad se pokušavaju
iznova u istom prijenosu i sa svakom sljedećom razmjenom, dok ne prođu.

**Prva razmjena odjednom** — dok je razgovor pun (5000 verzija), razmjena
nastavlja odmah, do 200 razgovora zaredom, umjesto po 5000 svakih pet minuta.

**Brava arhive u spremniku** — program je u spremniku uvijek proces 1, pa je
brava prekinute ugradnje paketa nakon ponovnog pokretanja izgledala živom i
zaustavila bi ugradnju arhive. Brava sad razlikuje dva života istog procesa.

**Osnivanje mreže uz zatečeni ključ** — datoteka ključa mreže bez zapisa u
bazi više ne zaustavlja osnivanje: ključ se preuzme, ne pregazi.

## 0.0.8-alfa — 2. 10. 2026.

**Novi čvor s praznom bazom se pokreće** — jednokratni popravak registra
(gradovi Ivanec i Vrbovec) padao je na praznoj bazi jer županija još nema dok
registar ne stigne razmjenom, pa se novi čvor u spremniku nije dao pokrenuti.
Sad se preskače; gradovi stižu razmjenom s čvora na kojem je popravak izveden.

## 0.0.7-alfa — 2. 10. 2026.

**Uloge čvora** — u Postavkama čvora (Uloge ovog čvora) uključuje se preuzima
li čvor vodostaje s izvora i izdaje li prognozu. Vodostaje dovoljno je da
preuzima jedan čvor: očitanja putuju razmjenom. Čvor od prije zadržava što je
radio; novi ne radi ni jedno dok mu se uloga ne uključi.

**Prognoza razmjenom** — svako izdanje (satno i dnevno, izbor rezervi, kiša po
međuslivovima i tuđe prognoze zadnjih 48 sati) ide u knjigu verzija, a
namješteni model kad se promijeni. Ostali čvorovi izdanje upišu u svoju bazu
prognoza i prikazuju ga s oznakom čvora koji ga je izdao; kiša po slivovima na
naslovnoj kod njih dolazi iz izdanja. U razmjeni izdanja stoje sedam dana (oko
100 kB po izdanju), u bazi prognoza ostaju.

**Arhiva razmjenom** — kazalo .cop paketa (letva, izdanje, razdoblje, veličina)
drže svi čvorovi; sam paket dohvaća čvor kojemu ga pokriva pretplata (nova
vrsta „Arhiva vodostaja”, po području letve) ili koji prati sve, od bilo kojeg
čvora koji ga ima, i ugradi ga nakon provjere otiska. Starije izdanje se ne
ugrađuje, a letva sagrađena na samom čvoru se ne gazi.

**Slika za spremnik** — `ghcr.io/tkraljevic/gocop` gradi se za svako izdanje;
`/data` za bazu i postavke, `/arhiva` za arhivu, stablo, skenove i pakete.

**Izvoz prognoze** — redak „model” (satni/dnevni) skriven je u grupi i otkriva
se gumbom „+” uz rub. Gornja Radgona maknuta je s uzdužnog profila Mure jer za
nju nema prognoze.

## 0.0.6-alfa — 1. 10. 2026.

**Vukovar sa svojim protokom** — iz HIS-2000 uvezeni su protoci Vukovara
2001.–2025. (satni i, prvi put, dnevni; dotad satni samo do 2018.) i krivulja
2025.–2026. koja seže niže nego dotad, pa sažetak više ne uzima protok Iloka;
godišnji protoci Vukovara imaju i 2019.–2025. Izdan je `vukovar_v6.cop`.

## 0.0.5-alfa — 1. 10. 2026.

**Čitljivost izvoza** — usporedba s mađarskom prognozom na sažetku dobiva
zaglavlje u dva retka (termin preko triju stupaca, ispod naša · HU · razlika),
a razlika je pravi broj s predznakom iz formata ćelije (bez Excelova upozorenja
„broj kao tekst”); provjera na poplavnim valovima na listu „O prognozi” ima
naslov skupine preko cijele širine (rijeka, model, broj valova) umjesto
odrezanog naziva u uskom stupcu; napomene uz godišnje vodostaje i protoke
dobivaju zalihu visine na uskim listovima.

## 0.0.4-alfa — 1. 10. 2026.

**Sažetak prognoze u Excelu** — novi prvi list „Sažetak” za čitatelje kojima je
puni izvoz previše, A4 položeno: rečenice „Ukratko” koje program sam slaže iz
brojki (rijeka pada, raste ili je stabilna, najveća promjena s protokom, mogući
novi najniži ili najviši zabilježeni vodostaj, pragovi obrane, kiša po
slivovima, razlike prema mađarskoj prognozi od 10 cm naviše), tablica naših
postaja s vodostajem i protokom za sada, sutra, za 3 dana i zadnji dan
prognoze, kretanjem, stanjem obrane i napomenom, te usporedba s mađarskom
prognozom. Protok Vukovara u sažetku je protok Iloka (mjerenih protoka
Vukovara nema od 2019.), označen kurzivom. Najniži i najviši zabilježeni
vodostaj čitaju se iz arhive prije sažetka, da odmah nakon pokretanja ne
stoje samo ovogodišnji.

**Prelamanje teksta i visina redaka u izvozu** — podnaslov svakog lista,
odlomci i tablice lista „O prognozi” te napomene uz godišnje vodostaje i
protoke dobivaju visinu prema duljini teksta (Excel spojenim ćelijama visinu
ne prilagodi sam), pa se tekst ne reže.

**Protok dnevnog modela** — ostaje i kad granica raspona ispadne iz krivulje
protoka (Vukovar 5. i 6. dan).

## 0.0.3-alfa — 1. 10. 2026.

**Ispravak brojki na naslovnoj (Podaci u sustavu)** — pravi kišomjeri broje se
kao različite postaje (109, prije 107: DHMZ-ove postaje sa samo satnim ili samo
dnevnim nizom brojale su se po većem nizu); popuna kratkih rupa pravih
kišomjera iz ERA5 više se ne broji kao oborina po slivovima nego stoji uz
kišomjere; oborina po slivovima navodi obje reanalize (ERA5 i CERRA); padeži
uz brojeve.

## 0.0.2-alfa — 1. 10. 2026.

**Kiša po slivovima na naslovnoj** — za svaki međusliv koji ulazi u prognozu
kiša pala u zadnja 24 i 72 sata i očekivana u sljedećih 48 sati, prema onome
što je za taj međusliv uobičajeno (ERA5 od 1990.): žuto kad toliko padne
prosječno tri puta godišnje, narančasto jednom godišnje, crveno jednom u pet
godina. Upozorenje kaže na kojim će letvama porasti voda, redom niz tok, s
najvećim porastom i danom iz zadnje dnevne prognoze; gleda i kišu koja tek
dolazi, pa se može pojaviti dan-dva prije kiše. Provjereno na kolovozu 2023. i
rujnu 2024. (crveno na Dravi i Muri dva dana prije vrha kiše).

## 0.0.1-alfa — 1. 10. 2026.

Prvo označeno izdanje. Program se koristi i provjerava, ali
nije za operativnu upotrebu bez nadzora: sve se još mijenja.

**Operativa obrane** — teren i očitanja, pragovi i akti o stupnjevima obrane,
dnevnik COP-a, dežurstva i obračun IORS, vodočuvarska knjiga, prijave s
terena, dnevna izvješća dionica i sektora, dnevnici usluga A.02 i A.03.

**Registri** — ustroj organizacije, dionice, vodomjerne postaje, vodotoci,
objekti, teritorijalne jedinice s kartom sektora i branjenih područja,
djelatnici, izvođači, međuslivovi s izvedenim točkama i pravim kišomjerima
(DHMZ, pljusak.com, nacionalne službe s DanubeHIS-a), materijalno-tehnička
sredstva.

**Hidrološka prognoza** — satni lanac do 96 sati i dnevni model do 6 dana s
kišom po međuslivovima; model ispuštanja HE Dubrava, Čakovec i Varaždin (i iz
razine akumulacija); rezerve za svaki izvor (letve na suprotnoj obali,
DanubeHIS za mađarske letve, ponovni pokušaj kad upit istekne); uzdužni profil;
satni, dnevni ili kombinirani prikaz po izboru; pričuvni izračun u Excelu za
dane kad prognoza ne radi; izvoz u Excel; stranica O prognozi s metodom i
provjerom (doprinos kiše izmjeren s kišom poznatom u trenutku izdanja).

**Hidrološka arhiva** — dnevni i satni nizovi vodostaja, protoka i oborine iz
više izvora, spojeni po točnosti; arhiva se može držati na zasebnom disku
(postavka `arhiva`).

**Dokumenti i razmjena** — PDF i Excel obrasci, PAdES potpisi, žig, slanje
e-poštom, Exchange sandučić; knjiga verzija, sinkronizacija uparenih čvorova
(TLS s ključevima čvora), potpisana `.cop` izdanja.

**Poznato** — veliki dravski val od 3. dana prognoza podcjenjuje (dotok iz
Slovenije i Austrije, prognoza kiše u Alpama); Dunav iznad Komároma oslanja se
na mađarsku prognozu dok je svježa. Ostala ograničenja su u
[administratorskim uputama](docs/INSTALACIJA.md) (odjeljak 4) i na stranici
O prognozi.
