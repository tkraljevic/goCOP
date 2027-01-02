# Prvo pokretanje

Ova stranica vodi od preuzimanja programa do prve prijave. Sve ostalo, od
mreže i sigurnosti do nadogradnje, opisano je u
[uputama administratoru](INSTALACIJA.md).

> goCOP je u alfi: služi za razvoj i testiranje, ne za operativni rad.

Postupak ima dva koraka. Najprije se program instalira i pokrene. Zatim se
na stranici **Postavljanje** odluči je li to računalo prvo u novoj mreži ili
se priključuje postojećoj.

## 1. Instalacija

Izdanja su na GitHubu, na
[stranici izdanja (Releases)](https://github.com/tkraljevic/goCOP/releases). Uz svako izdanje
stoje programi za Windows, Linux i macOS te datoteke `SHA256SUMS` i
`SHA256SUMS.sig`, kojima se provjerava da je program izvoran.

### Windows: Postava

Postava je mali program koji instalira goCOP, pokreće ga, drži ikonu u traci
uz sat i nudi nadogradnju. Ima svoja izdanja, s oznakom `postava-v…`.

1. Preuzmi `goCOP-postava-<izdanje>.exe` iz zadnjeg izdanja Postave i
   pokreni ga. Administratorska prava ne trebaju.
2. Čarobnjak pita za mapu (zadano `%LOCALAPPDATA%\goCOP`), za ime ovog
   računala u mreži (npr. `pperic-laptop`) i za mrežu: nova mreža samo za
   prvo računalo, postojeća za sva ostala. Ime se poslije ne mijenja.
3. Postava preuzme zadnje izdanje goCOP-a, provjeri mu potpis i pokrene ga.
   Kad goCOP odgovori, sama otvori stranicu Postavljanje u pregledniku.
4. Kad Windows vatrozid pita smije li goCOP na mrežu, dopusti samo
   privatne mreže. Uredsku ili kućnu mrežu u Windowsima označi kao
   privatnu, inače se računala u njoj ne nalaze.

Računalo bez interneta: uz instalacijski program stavi
`gocop-windows-amd64.exe`, `SHA256SUMS` i `SHA256SUMS.sig` iz istog izdanja
goCOP-a, npr. s USB-a. Postava ih uzme odande i provjeri jednako.

Windows može upozoriti da program nije potpisan. Pokreni ga samo ako je
preuzet sa stranice izdanja na GitHubu.

### Linux: skripta

Za stalno računalo na Linuxu (x86_64, sa systemd-om) uz izdanje stoji
skripta koja goCOP postavi kao uslugu sustava.

1. Preuzmi datoteke izdanja u praznu mapu i provjeri potpis, kako piše
   u [uputama za Linux, poglavlje 2](linux.md#2-preuzimanje-i-provjera-izdanja).
2. Pokreni skriptu i zadaj ime računala:

   ```sh
   sudo bash instaliraj.sh -ime pperic-posluzitelj ./gocop-linux-amd64
   ```

3. Skripta na kraju ispiše adresu i jednokratni kod za Postavljanje. Kod je
   i u dnevniku usluge: `journalctl -u gocop | grep Postavljanje`.

Kad je u istoj mapi i `gocop-postava-linux-amd64`, skripta postavi i
Postavu, s ikonom u traci.

Ostalo, od vatrozida do nadogradnje, opisano je u [uputama za Linux](linux.md).

### macOS i ručno pokretanje

Program je jedna datoteka i ne treba instalaciju. Za macOS uzmi
`gocop-darwin-arm64` (Apple silicon) ili `gocop-darwin-amd64` (Intel), a za
Windows i Linux `gocop-windows-amd64.exe` ili `gocop-linux-amd64`.

1. Stavi program u mapu u kojoj želiš podatke i pokreni ga iz nje.
   Program napravi mapu `data` u mapi iz koje je pokrenut.
2. Pokreni ga i zadaj ime računala, npr.
   `./gocop-darwin-arm64 -node pperic-laptop`. Na macOS-u i Linuxu programu
   prije toga daj pravo izvođenja (`chmod +x`).
3. Otvori adresu koju program ispiše: `http://localhost` ili, kad port 80
   nije slobodan, `http://localhost:8080`. Na stranici prijave klikni
   **Postavi ga**.

macOS može odbiti prvo pokretanje programa preuzetog preglednikom, jer
program nema Appleov potpis. Tada ga dopusti u Postavkama sustava, pod
Privatnost i sigurnost.

### Docker

Slika je `ghcr.io/tkraljevic/gocop`, za Linux amd64. Oznaka je broj izdanja
bez početnog `v` ili `latest`. Za stalno računalo biraj broj izdanja.

```sh
sudo mkdir -p /srv/gocop/data /srv/gocop/arhiva
sudo chown 99:100 /srv/gocop/data /srv/gocop/arhiva
docker run -d --name gocop --restart unless-stopped \
  -p 8080:8080 -p 4710:4710 -p 4711:4711 -p 4712:4712/udp -p 4713:4713/udp \
  -v /srv/gocop/data:/data -v /srv/gocop/arhiva:/arhiva \
  ghcr.io/tkraljevic/gocop:<izdanje> -node pperic-posluzitelj
```

Obje mape moraju biti na lokalnom disku računala, ne na mrežnom disku.
Spremnik zahtjev s tvog računala obično ne vidi kao lokalni, pa
Postavljanje traži kod iz dnevnika spremnika:
`docker logs gocop 2>&1 | grep Postavljanje`. Zatim otvori
`http://<adresa računala>:8080/postavljanje?kod=<kod>`.

Mape, sigurnosna kopija i nadogradnja spremnika opisani su u
[uputama administratoru, poglavlje 7](INSTALACIJA.md#7-stalni-čvor-spremnik-i-sigurnosna-kopija).

## 2. Postavljanje

Stranica **Postavljanje** postoji samo dok u računalu još nema djelatnika.
Radi s računala na kojem je goCOP pokrenut, a iz lokalne mreže samo uz
jednokratni kod iz dnevnika. Preko interneta je nema. Nakon deset krivih
kodova kod ne vrijedi do ponovnog pokretanja. Kad uz bazu prvog računala
stoji imenik djelatnika, stranice nema, a postupak je opisan niže, pod
[Prvo računalo s imenikom](#prvo-računalo-s-imenikom).

### Prvo računalo nove mreže

Nova mreža osniva se jednom, na prvom računalu.

1. Otvori *Nova mreža: prvo računalo*.
2. Upiši naziv mreže, svoje korisničko ime, ime i prezime, po želji
   e-poštu i lozinku od najmanje 10 znakova.
3. Potvrdi da je ovo prvo računalo nove mreže i klikni **Osnuj mrežu i
   prijavi me**.

Tako nastaje tvoj račun globalnog administratora, a računalo osnuje mrežu i
čuva njezin ključ. Početni račun `admin` se isključuje. Nova mreža je
zaseban svijet: ne vidi podatke drugih mreža i kasnije se ne može spojiti s
njima. U nedoumici izaberi postojeću mrežu.

### Prvo računalo s imenikom

Imenik djelatnika (`imenik.json`) stavlja se samo uz bazu prvog računala
mreže, u mapu `data`. Oblik je opisan u [predlošcima uvoza](predlosci/README.md).
To mora biti računalo koje osniva mrežu. Ostala računala djelatnike dobiju
razmjenom, ali tek kad se na ovom računalu preuzme popis privremenih
lozinki ili mu prođe rok. Dotad su djelatnici samo na ovom računalu.

Računalo koje primiš u postojeću mrežu ne šalje drugima djelatnike ni
organizaciju iz svoje mape `data`, ni kad ondje stoje `imenik.json` i
`organizacija.json`. Te podatke dobiva od mreže, pa izmjene napravljene u
mreži ostaju. Isto vrijedi kad mrežu osnuješ na novoj bazi, a ključ mreže
(`network-key`) ostao je uz nju od ranije. Ako je to ipak prvo računalo
nove mreže, prije osnivanja makni staru datoteku `network-key` i bazu
napuni iznova; inače djelatnici iz imenika ne stignu drugima.

Pri prvom pokretanju program upiše djelatnike iz imenika i svakome složi
njegovu privremenu lozinku. Zajedničke početne lozinke nema. Kad imenik
nema račun `admin`, i on je na popisu.

1. Otvori popis privremenih lozinki. Na tom računalu adresa je
   `http://localhost/postavljanje/lozinke` (kad port 80 nije slobodan,
   `http://localhost:8080/postavljanje/lozinke`). Iz lokalne mreže treba
   adresa s kodom koju program ispiše u dnevnik, u retku koji počinje s
   `Postavljanje:`.
2. Popis se pokazuje samo jednom i program ga nigdje ne sprema. Ispiši ga
   ili prepiši prije nego što zatvoriš stranicu.
3. Svakome predaj njegovu lozinku osobno ili telefonom. Pri prvoj prijavi
   osoba je mijenja svojom.

Popis vrijedi 24 sata od prvog punjenja. Ako ga u tom roku nitko ne
preuzme, program ga briše i to zapiše u dnevnik. Ako se računalo unutar
roka ponovno pokrene prije preuzimanja, računi koje u međuvremenu nitko
nije mijenjao dobiju nove privremene lozinke i novi popis. Kad popisa više nema, novu lozinku daje administrator na stranici
Djelatnici (**Poništi lozinku**). Ako se nitko ne može prijaviti, na
računalu na kojem goCOP radi pokreni `gocop -ponisti-lozinku
korisničko-ime` za račun globalnog administratora.

Mrežu zatim osniva globalni administrator: Administracija → Ovo računalo i
mreža, pod Mreža, gumb **Osnuj mrežu**.

### Svako sljedeće računalo

Sljedeće računalo se upari s računalom koje prima računala u mrežu. To je
prvo računalo mreže ili računalo kojemu je ono dalo ovlast za primanje. Za
uparivanje treba osoba i na drugoj strani.

1. Na novom računalu otvori *Postojeća mreža: svako sljedeće računalo* i
   klikni **Poveži s uredom**.
2. Na drugom računalu globalni administrator otvori Administracija → Ovo računalo
   i mreža → Uparivanje.
3. Jedno računalo čeka, a drugo ga nađe u lokalnoj mreži ili ga nazove po
   adresi.
4. Oba ekrana pokažu isti kod od šest znamenki. Ako je isti, oboje kliknu
   **Kod se podudara, upari**. Ako nije isti, odbij. Bez tog koda
   računala se ne upare.
   Novo računalo zatim pokaže otisak mreže u koju je primljeno, npr.
   `872E 1B7E 92D8`. Isti otisak mora pisati na drugom računalu, uz naziv
   mreže. Dvije mreže mogu se zvati isto, ali nemaju isti otisak. Ako se
   otisak razlikuje, ne upisuj ništa na novo računalo i javi
   administratoru.
5. Razmjena zatim krene sama. Na novom računalu gumb **Razmijeni**, pod
   Preuzmi podatke, pokreće je odmah, a na drugom računalu gumb **Razmijeni
   sa svima** na stranici Stanje razmjene.
   Djelatnici, registri i podaci stižu s drugog računala. Kad stignu
   djelatnici, prijavljuješ se svojim računom. Računi globalnih
   administratora i dužnosti uprave organizacije upisani ili potvrđeni na
   računalu koje drži ključ mreže vrijede odmah. Takva promjena napravljena
   na drugom računalu čeka potvrdu. Vidi se na stranici Stanje razmjene,
   pod Promjene prava koje čekaju potvrdu, a potvrđuje je globalni
   administrator na računalu s ključem mreže, jednom za cijelu mrežu.

Kad globalni administrator stranicu otvori izvana, kroz tunel ili s javne
adrese, potvrda uparivanja traži i lozinku njegova računa.

**Na daljinu.** Kad računala nisu u istoj lokalnoj mreži, na novom računalu
pod *Postojeća mreža: svako sljedeće računalo* → *Na daljinu* klikni
**Napravi zahtjev**. Računalo pokaže kod za primanje. Datoteku zahtjeva
pošalji globalnom administratoru koji prima računala, npr. e-poštom, a kod mu pročitaj telefonom, nikad porukom. On
zahtjev učita na stranici Ovo računalo i mreža, pod Primanje na daljinu, i
vrati ti potvrdu. Potvrdu učitaj na novom računalu.

### Početni račun admin

Svježe računalo bez imenika ima i početni račun `admin`, ali njegovu
lozinku nitko ne zna i ne treba ti: računalo postavljaš na stranici
Postavljanje, koja ga isključi.

### Računi sa starom zajedničkom lozinkom

Do 0.0.46-alfa računi iz imenika dobivali su istu početnu lozinku. Račun
koji je još ima sad je zaključan: ne prijavljuje se ni iz ureda, a njegova
otvorena prijava prestaje. Globalni administrator takve račune vidi na vrhu
stranice Djelatnici. Svakome otvori račun, klikni **Poništi lozinku** i
predaj mu novu privremenu. Učini to odmah, jer se na računalu sa
starijim izdanjem ti računi iz ureda još prijavljuju.

## 3. Što dalje

Na prvom računalu mreže globalni administrator nastavlja ovim redom. Dok
ustroj nije gotov, na vrhu stranice Administracija vidi **Prve korake**:
popis poslova s poveznicama i kvačicom uz svaki gotov. Ondje su i računi
za telemetriju i e-pošta za akte i PIN. Popis nestaje kad su koraci
gotovi.

1. **Ustroj.** U Administracija → Administrativna organizacija upiši
   sektore, a zatim branjena područja. Registre i imenik možeš i uvesti iz
   datoteka. Oblik datoteka opisan je u [predlošcima uvoza](predlosci/README.md).
2. **Nazivi.** Ako tvoja organizacija razine ustroja ili uloge zove drukčije,
   promijeni ih u Administracija → Nazivi i Administracija → Sudionici
   obrane.
3. **Djelatnici i dužnosti.** Djelatnici su u glavnom izborniku. Koje
   uloge postoje i što koja smije, piše u dokumentu
   [Tko što radi u programu](uloge.md). Lozinku koju upišeš djelatniku on
   pri prvoj prijavi zamijeni svojom.
4. **Drugi globalni administrator.** Neka mreža ima barem dva. Kad jedan
   zaboravi lozinku, drugi mu je poništi.
5. **Uloge računala.** U Administracija → Ovo računalo i mreža →
   Uloge ovog računala izaberi koje računalo preuzima vodostaje i koje izdaje
   prognozu. Obično je to stalno računalo, a prijenosna računala samo
   primaju. Novo
   računalo nema nijednu ulogu dok mu je ne uključiš. Uloge se mijenjaju
   na samom računalu ili iz lokalne mreže, a isključivanje traži potvrdu.
6. **Ostala računala.** Instaliraj ih i upari, kako piše gore. Što
   koje računalo prima, sektor ili područje i godine, bira globalni
   administrator na stranici Što ovo računalo prati, s tog računala ili iz
   lokalne mreže. Do nje vodi Administracija, skupina Ovo računalo i mreža,
   i poveznica na profilu. Ostali tu stranicu samo gledaju.
7. **Sigurnosna kopija.** Kopija mora obuhvatiti cijelu mapu `data`, s
   ključem računala (`node-key`), a na računalu koje drži ključ mreže i s
   ključem mreže (`network-key`). Za ključ mreže spremi i šifriranu kopiju
   na hladni disk (Ovo računalo i mreža, pod Mreža, Kopija ključa mreže). Kad je mapa `vodostaji` izvan nje, i nju; u spremniku
   obje montirane mape. Povrat probaj prije operativnog rada. Pojedinosti
   su u [uputama administratoru, poglavlje 7](INSTALACIJA.md#7-stalni-čvor-spremnik-i-sigurnosna-kopija).
8. **Nadogradnja.** Na Windowsu nadogradnju nudi ikona Postave, uvijek na
   klik, i to samo izdanje novije od postavljenog. Starije izdanje Postava
   postavi samo kad ga globalni administrator dopusti na stranici Ovo
   računalo i mreža, pod Vraćanje na starije izdanje; dopuštenje vrijedi
   30 minuta. Prije nadogradnje napravi kopiju podataka. Kad je redoslijed
   nadogradnje računala važan, piše u [popisu izmjena](../CHANGELOG.md), uz
   izdanje na koje se nadograđuje. Za 0.0.102-alfa prvo nadogradi računalo s
   ključem mreže, a ostala isti dan; dotad ne mijenjaj djelatnike i dužnosti.

Portovi i vatrozid opisani su u [uputama administratoru, poglavlje 2](INSTALACIJA.md#2-mreža).
Kako se koji posao radi u programu, piše u samom programu, na stranici
**Pomoć**.
