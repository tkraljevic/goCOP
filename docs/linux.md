# goCOP čvor na Linuxu

Administratorske upute za stalni čvor na Linux poslužitelju, kao usluga
sustava (systemd). Opće upute (mreža, podaci, ograničenja alfa faze) su u
[INSTALACIJA.md](INSTALACIJA.md), a model sigurnosti u
[SECURITY.md](../SECURITY.md).

> **Status: alfa, za testiranje i daljnji razvoj.** Nije za operativnu
> upotrebu.

## Što treba

- **Linux na procesoru x86_64 (amd64).** Izdanja za Linux postoje samo za
  amd64 (`gocop-linux-amd64`); za ARM (npr. Raspberry Pi) program se prevodi
  iz izvora.
- **systemd** i uobičajeni alati sustava (`useradd`, `runuser`,
  `sha256sum`, `curl` ili `wget`).
- **OpenSSL 3 ili noviji** za provjeru potpisa izdanja (Ubuntu 22.04+,
  Debian 12+ i noviji sustavi ga imaju): `openssl version`.

Program je jedna izvršna datoteka bez drugih ovisnosti; bazu (SQLite) nosi
u sebi. Postupak je isproban na Ubuntu 24.04 LTS.

### Prije instalacije: slobodni portovi

Čvor treba port 80 (web) i portove 4710–4712 (razmjena), a uz uključen
WEB sync i UDP 4713. Treba provjeriti da ih ne drži neki drugi program:

```sh
sudo ss -ltnup | grep -E ':(80|8080|4710|4711|4712|4713)\b'
```

Ako naredba ništa ne ispiše, portovi su slobodni. Na računalu koje je prije
služilo kao poslužitelj port 80 često drži drugi web poslužitelj (nginx,
Apache). Ako ne treba, njegove se postavke spreme, a on se ukloni, npr. za nginx
na Ubuntuu:

```sh
sudo tar czf ~/nginx-kopija.tgz /etc/nginx /var/www
sudo systemctl disable --now nginx
sudo apt purge -y nginx nginx-common nginx-core
sudo apt autoremove -y
```

Ako treba, čvor će sam raditi na 8080 (u dnevniku piše `Port 80 nije
dostupan … prelazim na :8080`), ili mu se port zada u `gocop.toml`
(poglavlje 6).

## 1. Što se postavlja

| Što | Gdje | Napomena |
|---|---|---|
| program | `/usr/local/bin/gocop` | pripada korisniku root, `0755` |
| korisnik sustava | `gocop` | bez prijave i bez lozinke |
| mapa podataka | `/var/lib/gocop` | pripada korisniku `gocop`, `0750` |
| usluga | `/etc/systemd/system/gocop.service` | `gocop.service` iz izdanja |
| ikona u traci (Postava) | `/usr/local/bin/gocop-postava` | samo ako je uz program (poglavlje 12) |

U mapi podataka su:

| Datoteka ili mapa | Što je |
|---|---|
| `gocop.db` (uz `-wal` i `-shm`) | glavna baza |
| `sadrzaj.db`, `prognoze.db`, `oborine.db` | popis privitaka, prognoze, kiša |
| `sjemenke.db` | upute pomoćniku i odlomci Pomoći za pretragu |
| `sadrzaj/` | privitci (PDF-ovi, fotografije, paketi arhive), po vrsti i mjesecu: `pdf/2026-11/<otisak>.pdf` |
| `vodostaji.db` | hidrološka arhiva (može narasti na desetak GB) |
| `node-key` | ključ čvora (`0600`) — identitet ovog računala na mreži |
| `network-key` | ključ mreže (`0600`), samo na čvoru koji drži ključ: osnivač ili čvor koji je učitao kopiju ključa |
| `gocop.toml` | postavke čvora |
| `vodostaji/`, `pakete/`, `skenovi/` | izvorne datoteke arhive, `.cop` paketi, skenovi prijava |
| `kopije/` | kopije baze koje skripta napravi prije nadogradnje (ili sam program kad prvi put krene novim izdanjem); program kopira i popis sadržaja, kao `sadrzaj-…db` |
| `izdanje-baze.txt` | izdanje programa koje je bazu zadnje otvorilo |

Datoteke uz bazu (`gocop.toml`, `vodostaji.db`, `skenovi/`…) program traži
uz bazu, a relativne mape `podaci` i `pakete` (zadano `vodostaji` i `pakete`)
računa od radne mape usluge (`WorkingDirectory`). Zato je dovoljno da usluga
dobije `-db /var/lib/gocop/gocop.db` i da joj je ta mapa radna mapa. Pri
pokretanju čvor u dnevnik upiše pune putanje stabla i mape paketa.

## 2. Preuzimanje i provjera izdanja

Uz svako izdanje na GitHubu stoje program, instalacijska skripta
`instaliraj.sh`, jedinica `gocop.service`, `SHA256SUMS` i `SHA256SUMS.sig`
(potpis datoteke `SHA256SUMS` ključem izdanja). `SHA256SUMS` nosi i skriptu i
jedinicu, pa ih pokriva isti potpis kao i program. Datoteke se preuzimaju
zasebno, u praznu mapu (oznaka izdanja zamijeni se onom koja se postavlja):

```sh
IZDANJE=v0.0.47-alfa
mkdir -p ~/gocop-$IZDANJE && cd ~/gocop-$IZDANJE
for f in gocop-linux-amd64 gocop-postava-linux-amd64 instaliraj.sh gocop.service SHA256SUMS SHA256SUMS.sig; do
  curl -fLO "https://github.com/tkraljevic/goCOP/releases/download/$IZDANJE/$f"
done
```

Skripta iz poglavlja 3 sama provjerava potpis te SHA-256 programa i
jedinice. Samu skriptu treba provjeriti prije pokretanja, ovom ručnom provjerom:

```sh
cat > kljuc-izdanja.pem <<'KLJUC'
-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAqFBwYywODKstemglL46NTo1shJ8MeSzwkByRPoi+J8w=
-----END PUBLIC KEY-----
KLJUC
{ printf 'goCOP izdanje v1\n'; cat SHA256SUMS; } > poruka
base64 -d SHA256SUMS.sig > potpis
openssl pkeyutl -verify -pubin -inkey kljuc-izdanja.pem -rawin -in poruka -sigfile potpis
sha256sum -c --ignore-missing SHA256SUMS
```

Ispravno izdanje ispiše `Signature Verified Successfully` te
`gocop-linux-amd64: OK`, `gocop.service: OK` i `instaliraj.sh: OK` (uz
Postavu i `gocop-postava-linux-amd64: OK`). **Ako bilo koja provjera ne
prođe, ništa od izdanja ne postavljati.**

Skripta i jedinica stoje uz izdanja od prvog izdanja nakon 0.0.33-alfa, a
Postava za Linux (`gocop-postava-linux-amd64`, poglavlje 12) od 0.0.36-alfa.
Starija izdanja ih nemaju; za njih vrijedi ručni postupak na kraju
poglavlja 3, a jedinica se uzima iz repozitorija za istu oznaku
(`build/linux/gocop.service`), bez potpisa.

Potpisuje se tekst `goCOP izdanje v1` (s prelaskom u novi red) i odmah iza
njega sadržaj `SHA256SUMS`. Javni ključ izdanja je u kodu, u
`internal/izdanje/izdanje.go` (`JavniKljucevi`, base64). PEM iznad je isti
ključ u obliku za OpenSSL; tko ga ne želi prepisati iz uputa, složi ga sam
iz ključa u kodu:

```sh
{ printf '\x30\x2a\x30\x05\x06\x03\x2b\x65\x70\x03\x21\x00'
  printf '%s' 'qFBwYywODKstemglL46NTo1shJ8MeSzwkByRPoi+J8w=' | base64 -d
} | openssl pkey -pubin -inform DER
```

## 3. Instalacija skriptom

Skripta i jedinica stižu uz izdanje (poglavlje 2) i u repozitoriju su u
`build/linux/`. Kratke su, pa ih vrijedi pregledati prije pokretanja. Iz mape
s preuzetim izdanjem:

```sh
sudo bash instaliraj.sh -ime pperic-posluzitelj ./gocop-linux-amd64
```

Skripta se ne pokreće kroz cjevovod (`curl … | sh`): preuzima se, čita i tek
onda pokreće.

Što skripta radi:

1. provjeri potpis `SHA256SUMS` ključem izdanja te SHA-256 programa i
   jedinice (bez valjanog potpisa ne radi ništa). Provjerava i postavlja
   kopije u privremenoj mapi, pa se datoteka ne može zamijeniti između
   provjere i postavljanja;
2. stvori korisnika sustava `gocop`, ako ga nema;
3. postavi program u `/usr/local/bin/gocop`; ako je ondje drugi program,
   najprije zaustavi uslugu i kopira `gocop.db` (i `gocop.db-wal`) u
   `/var/lib/gocop/kopije` (zadržava zadnje tri kopije);
4. upiše ime čvora u `/var/lib/gocop/gocop.toml` naredbom
   `gocop -pripremi` — ime koje je već upisano ne mijenja, a uz postojeću
   bazu bez `gocop.toml` ne zapisuje ništa, nego javlja da datoteke nema;
5. postavi jedinicu `gocop.service` iz izdanja, uključi je i pokrene;
6. pričeka da čvor odgovori na `/zdravlje` i ispiše adresu.

Kad je uz program i `gocop-postava-linux-amd64`, skripta prije čvora
postavi i ikonu u traci (poglavlje 12). Bez te datoteke Postavu ne dira.

**Ime čvora** (`-ime`) je jedinstveno ime u mreži: mala slova, brojke i
crtica, 3–40 znakova (npr. `pperic-posluzitelj`). Ne mijenja se nakon prvog
pokretanja. Bez `-ime` program uzme ime računala s četiri nasumična znaka.

Skripta se smije pokretati više puta: s istim programom ne mijenja ništa,
s novim je nadogradnja (poglavlje 9).

### Ručno, bez skripte

Isto što radi skripta (nakon provjere iz poglavlja 2):

```sh
sudo useradd --system --user-group --home-dir /var/lib/gocop --no-create-home \
  --shell /usr/sbin/nologin gocop
sudo install -d -o gocop -g gocop -m 0750 /var/lib/gocop
sudo install -o root -g root -m 0755 gocop-linux-amd64 /usr/local/bin/gocop
cd /var/lib/gocop && sudo runuser -u gocop -- /usr/local/bin/gocop \
  -pripremi -db /var/lib/gocop/gocop.db -node pperic-posluzitelj
sudo install -m 0644 gocop.service /etc/systemd/system/gocop.service
sudo systemctl daemon-reload
sudo systemctl enable --now gocop
```

`gocop -pripremi` samo zapiše `gocop.toml` s imenom čvora, a bazu najviše
pročita; pokreće se iz mape podataka jer program `gocop.toml` traži i u
radnoj mapi. Kad baza već postoji, a `gocop.toml` nema (premješten ili
izgubljen), od 0.0.35-alfa ne zapisuje novi primjer, nego ispiše gdje se
datoteka očekuje i pod kojim imenom čvor bez nje kreće (ime pod kojim baza
zna ključ čvora); izvornu datoteku treba vratiti.

## 4. Usluga

Jedinica `gocop.service`:

- pokreće `/usr/local/bin/gocop -db /var/lib/gocop/gocop.db` kao korisnik
  `gocop`, s radnom mapom `/var/lib/gocop`;
- postavlja `TZ=Europe/Zagreb`, kao i spremnik: prikaz je uvijek u zoni
  Zagreba, ali neka vremena (unos epizode, vrijeme snimanja fotografije)
  čitaju se u mjesnoj zoni računala;
- ponovno pokreće program ako padne (`Restart=on-failure`) i kad ga
  administrator ponovno pokrene iz programa (izlazni kod 75);
- javlja programu da je usluga sustava (`GOCOP_NADZOR=systemd`), pa
  Administracija nudi gumb *Ponovno pokreni program*;
- daje programu samo pravo vezanja na port 80
  (`CAP_NET_BIND_SERVICE`); bez njega bi program prešao na 8080;
- ostatak sustava drži samo za čitanje (`ProtectSystem=strict`,
  `ProtectHome`, `PrivateTmp`, `NoNewPrivileges` i druga ograničenja);
  pisati može samo u `/var/lib/gocop` i privremenu mapu.

Zastavica `-upravitelj` se pod systemd-om ne koristi: s njom se čvor gasi
čim mu se zatvori standardni ulaz, a pod systemd-om je ulaz prazan.

Izmjene jedinice ne upisuju se u `/etc/systemd/system/gocop.service`
(skripta je pri nadogradnji vraća), nego u dopunu:

```sh
sudo systemctl edit gocop
```

Svakodnevno:

```sh
systemctl status gocop
journalctl -u gocop -f          # dnevnik čvora
sudo systemctl restart gocop    # nakon izmjene gocop.toml
```

Program piše dnevnik samo na standardni izlaz, pa je cijeli dnevnik u
`journalctl`.

## 5. Prvo postavljanje

Nov čvor nema administratora ni mrežu. Dok je takav, svako pokretanje u
dnevnik upiše redak `Postavljanje: svjež čvor …` s jednokratnim kodom
(skripta ga ispiše na kraju):

```sh
journalctl -u gocop | grep Postavljanje
```

Na stranici `/postavljanje` postavlja se vlastiti administrator (početni
račun `admin` se tada isključuje) i osniva nova mreža, ili se čvor uparuje
s postojećom mrežom.

- **S tog računala** stranica radi bez koda. Na poslužitelju bez preglednika
  isto se postiže SSH tunelom s vlastitog računala:

  ```sh
  ssh -L 8080:127.0.0.1:80 pperic@posluzitelj
  ```

  pa u pregledniku `http://localhost:8080/postavljanje`.
- **Iz lokalne mreže:** `http://<adresa poslužitelja>/postavljanje?kod=<kod iz dnevnika>`.
  Nakon 10 krivih kodova kod ne vrijedi do ponovnog pokretanja.

### Pristup na daljinu (SSH)

Ubuntu Desktop nema SSH poslužitelj. Ako se na računalo spajate s drugog
računala:

```sh
sudo apt install -y openssh-server
sudo systemctl enable --now ssh
```

Ako je na računalu Tailscale, umjesto toga se može uključiti Tailscale SSH
(`sudo tailscale set --ssh`). Tada se prijavljuje Tailscale računom, bez
lozinke i bez ključeva, preko adrese iz Tailscalea (`ssh korisnik@100.x.y.z`).
Ovisno o pravilima Tailscale mreže, povremeno se traži potvrda u
pregledniku. Taj pristup radi samo preko Tailscalea, ne preko adrese u
lokalnoj mreži.

goCOP se preko Tailscalea otvara na `http://100.x.y.z` i prijava je ista
kao iz ureda, bez PIN-a: zahtjev na Tailscale adresu računala vrijedi kao iz
lokalne mreže (`[web] tailscale_lokalno` u `gocop.toml`, zadano uključeno).

### Uključivanje u postojeću mrežu

Na stranici `/postavljanje` novog čvora (npr. s laptopa u istoj mreži,
`http://<adresa novog čvora>/postavljanje?kod=<kod>`) odabere se *Postojeća
mreža: svako sljedeće računalo* → *Poveži s uredom* i čvor se upari s računalom koje
drži ključ mreže ili ovlast za primanje. Na tom računalu uparivanje vodi i
potvrđuje prijavljeni globalni administrator, i tek tada novi čvor postaje
član mreže. Uparivanje ide preko porta 4711, koji poslije više ne treba
(poglavlje 7). Nakon uparivanja čvor sam počne razmjenu sa svim čvorovima
koje zna.

### Uredski čvor: svi podaci

Nov čvor prima samo ono što se u programu označi za praćenje. To odgovara
laptopu, a uredski poslužitelj treba imati sve: očitanja i dnevnike svih
područja i godina. Za to se u `gocop.toml` u odjeljku `[sync]` stavi
`sve = true` i ponovno pokrene usluga:

```sh
sudo sed -i 's/^sve = false$/sve = true/' /var/lib/gocop/gocop.toml
sudo grep -n '^sve' /var/lib/gocop/gocop.toml
sudo systemctl restart gocop
```

`grep` treba ispisati `sve = true`. Postavku `bootstrap` program zasad ne
čita. Čvorovi sa stalnom adresom upisuju se u Administracija → Ovo računalo i mreža → Domenski čvorovi.

Što se vidi u dnevniku (`journalctl -u gocop -f`) dok se čvor puni:

- `sinkronizacija s <čvor>: primljeno N, poslano M`. Prva razmjena ide u
  paketima od po 5000 zapisa, pa se ovakvih redaka nakupi puno;
- `arhiva: zatraženo N paketa od drugih čvorova`, a zatim po jedan redak
  `… → spojeni niz …` za svaki niz hidrološke arhive. Arhiva ima desetak GB,
  pa ovo traje dulje od ostalog;
- `database is locked` ili `EOF` dok se čvor puni: dva čvora su istodobno slala
  podatke. Ništa se ne gubi, razmjena se ponovi u sljedećem krugu (za 5
  minuta);
- `čvor … nije dostupan ni na jednoj adresi`: čvor na drugoj mreži (npr.
  kućno računalo). To je očekivano.

Ako uredski čvor treba primati nova računala u mrežu i kad računalo s
ključem mreže nije u uredu, na tom računalu u *Administracija → Ovo računalo i
mreža* uz uredski čvor klikne se *Daj ovlast za primanje*.

**Dok čvor nije postavljen, ne smije biti dostupan s interneta.** Stranice
Postavljanje i popis privremenih lozinki rade samo iz lokalne mreže, ne
kroz posrednika, tunel ni s javne adrese (vidi [SECURITY.md](../SECURITY.md)).

## 6. Postavke i mapa podataka

Postavke su u `/var/lib/gocop/gocop.toml`. Pri prvom pokretanju program
zapiše primjer sa zadanim vrijednostima i objašnjenjem svakog ključa.
Mapu podataka smiju čitati samo `gocop` i `root`, pa i za čitanje datoteke
treba `sudo` (`sudo grep …`, `sudo nano /var/lib/gocop/gocop.toml`).

Program postavke čita samo pri pokretanju. **Nakon izmjene obavezno:**
`sudo systemctl restart gocop`. Zastavice u jedinici imaju prednost pred
datotekom; jedinica zadaje samo `-db`.

Dio postavki mijenja se i u programu, bez `sudo` i uređivača: centar sa
stranice prijave, razmak sinkronizacije te prijava za WEB sync i sam WEB sync
(*Ovo računalo i mreža*), adresa za QR kod na dokumentima
(*Elektronički potpisi*), `sve` i `povijest_mjeseci` (*Što ovo računalo prati*) i
obična karta (*Karte*); do svih se dolazi iz Administracije (opis u
[INSTALACIJA.md](INSTALACIJA.md#6-pokretanje), *Postavke u programu*). Radi samo s ovog računala ili iz lokalne mreže, a ne kroz
tunel. Program prije spremanja provjeri novu datoteku, staru ostavi kao
`/var/lib/gocop/gocop.toml.<datum-vrijeme>` (zadnjih pet) i ne dira ručne
komentare. Naziv čvora, port weba i portove razmjene (i `[povezivost]
udp_port`), STUN poslužitelje, adresu u lokalnoj mreži za WEB sync, putanje
i posrednike mijenja samo datoteka. Nakon spremanja gumb *Ponovno pokreni program* ugasi
čvor, a systemd ga za pet sekundi pokrene, isto kao
`sudo systemctl restart gocop`. Vlastita jedinica bez `Restart=` ostavila bi
ga ugašenog.

Česte izmjene:

- **drugi port weba:** `addr = ':8080'`. Skripta nakon nadogradnje pita
  i taj port, a ikona u traci samo 80 i 8080, jer `gocop.toml` usluge ne
  može pročitati. Uz drugi port ikona zato ostaje crvena, iako čvor radi.
  Provjera: `curl -s http://127.0.0.1:<port>/zdravlje`;
- **čvor iza posrednika** (Cloudflare tunel, nginx): `[web]
  pouzdani_posrednici` i `zaglavlje_klijenta` (opisani u INSTALACIJA.md);
- **portovi razmjene:** `[sync] exchange_port`, `pair_port`,
  `discovery_port` (0 isključuje);
- **UDP port WEB synca:** `[povezivost] udp_port` (0 je nasumičan; WEB sync
  se uključuje s `web_sync_prijava`).

### Arhiva na drugom disku

Hidrološka arhiva može biti velika. Ako je na drugom disku, usluga u tu
mapu mora smjeti pisati. U dopuni jedinice (`sudo systemctl edit gocop`):

```ini
[Service]
ReadWritePaths=/srv/gocop-arhiva
```

a u `gocop.toml`:

```toml
arhiva = '/srv/gocop-arhiva/vodostaji.db'
podaci = '/srv/gocop-arhiva/vodostaji'
pakete = '/srv/gocop-arhiva/pakete'
skenovi = '/srv/gocop-arhiva/skenovi'
```

Mapa mora pripadati korisniku `gocop` (`sudo chown -R gocop:gocop
/srv/gocop-arhiva`). SQLite baze ne smiju biti na mrežnoj ni FUSE mapi.

### Sigurnosna kopija

- Zaustaviti uslugu (`sudo systemctl stop gocop`) i kopirati cijelu mapu
  `/var/lib/gocop`; datoteka `.db` nikad se ne kopira bez pripadne `-wal`.
- Ključ čvora (`node-key`) i ključ mreže (`network-key`) čuvati posebno i
  zaštićeno: tko ih ima, predstavlja se kao ovaj čvor, odnosno prima
  članove u mrežu. Za ključ mreže program sam sprema šifriranu kopiju za
  hladni disk (Ovo računalo i mreža, pod Mreža, Kopija ključa mreže).
- Dva čvora nikad ne smiju raditi s istim ključem čvora.
- Bez ključa čvora uz bazu koja već ima zapise čvor ne kreće (od
  0.0.35-alfa) i u dnevniku (`journalctl -u gocop`) javlja koja datoteka
  nedostaje. Izvornik vratiti iz kopije. Novi identitet samo izričito,
  jednim pokretanjem sa zastavicom `-novi-kljuc-cvora`, kao korisnik
  `gocop` i uz istu bazu (naredba pokrenuta kao `root` ostavila bi ključ
  koji usluga ne može pročitati):

  ```sh
  sudo systemctl stop gocop
  cd /var/lib/gocop && sudo runuser -u gocop -- /usr/local/bin/gocop \
    -novi-kljuc-cvora -db /var/lib/gocop/gocop.db
  # kad javi da je poslužitelj spreman (bez prava na port 80, na :8080): Ctrl+C
  sudo systemctl start gocop
  ```

  Zatim ga čvor koji ga je primio u mrežu zaboravi, opozove mu članstvo i
  ponovno ga primi (vidi [INSTALACIJA.md](INSTALACIJA.md), poglavlje 3).

## 7. Portovi i vatrozid

| Port | Protokol | Namjena | Otvoriti |
|---|---|---|---|
| 80 (ili 8080) | TCP | web sučelje i tunel razmjene (`/razmjena/tunel`) | korisnicima u lokalnoj mreži |
| 4710 | TCP | izravna razmjena s čvorovima (TLS 1.3) | samo čvorovima mreže |
| 4711 | TCP | uparivanje (TLS 1.3) | samo dok traje uparivanje |
| 4712 | UDP | pronalaženje čvorova u lokalnoj mreži (broadcast) | samo lokalnoj mreži |
| 4713 | UDP | WEB sync (STUN, kasnije QUIC), zadano isključen | samo uz uključen WEB sync, kad provjera pokaže da treba |

Web sučelje je obični HTTP. Pristup s interneta ide kroz tunel ili
posrednika s HTTPS-om ispred čvora, nikad izravno na port 80. Čvorovi koji
razmjenjuju kroz web tunel ne trebaju otvoren 4710.

Razmjena s drugim čvorovima iz iste Tailscale mreže ide na isti port 4710,
a uparivanje preko Tailscale adrese na 4711, oboje na sučelju `tailscale0`.
Pravilo `sudo ufw allow in on tailscale0` pokriva i njih. Isključuje se s `[sync] tailscale = false`; više u
[INSTALACIJA.md](INSTALACIJA.md#2-mreža).

Najprije treba provjeriti je li vatrozid uopće uključen:

```sh
sudo ufw status
```

Ako piše `Status: inactive` (zadano na Ubuntu Desktopu), portovi su već
otvoreni prema mreži na kojoj je računalo, a pravila ispod nisu potrebna.
Zato tada `ufw delete` javlja `Could not delete non-existent rule`. Kad se
vatrozid uključuje, **prvo treba dopustiti pristup kojim je ostvarena veza**, inače
`ufw enable` prekine vezu: `sudo ufw allow OpenSSH`, a za Tailscale
`sudo ufw allow in on tailscale0`.

Primjer s **ufw**, za lokalnu mrežu `192.168.1.0/24`:

```sh
sudo ufw allow from 192.168.1.0/24 to any port 80 proto tcp
sudo ufw allow from 192.168.1.0/24 to any port 4710 proto tcp
sudo ufw allow from 192.168.1.0/24 to any port 4712 proto udp
# samo dok traje uparivanje:
sudo ufw allow from 192.168.1.0/24 to any port 4711 proto tcp
sudo ufw delete allow from 192.168.1.0/24 to any port 4711 proto tcp
```

WEB sync na 4713/UDP ide posebnim pravilom, ne pod lokalnu mrežu, jer druga
računala dolaze s interneta: `sudo ufw allow 4713/udp`, a s firewalld
`sudo firewall-cmd --permanent --add-port=4713/udp` pa
`sudo firewall-cmd --reload`. Za samu provjeru mreže
pravilo ne treba, jer odgovori na odlazne upite prolaze sami.

Primjer s **firewalld**:

```sh
sudo firewall-cmd --permanent --zone=internal --add-source=192.168.1.0/24
sudo firewall-cmd --permanent --zone=internal --add-port=80/tcp --add-port=4710/tcp --add-port=4712/udp
sudo firewall-cmd --reload
# samo dok traje uparivanje (bez --permanent, nestaje s ponovnim učitavanjem):
sudo firewall-cmd --zone=internal --add-port=4711/tcp
```

## 8. Provjera rada

```sh
gocop -version
curl -s http://127.0.0.1/zdravlje
```

`gocop -version` ispiše `goCOP <izdanje>`, npr. `goCOP 0.0.38-alfa`.
`/zdravlje` vrati `{"izdanje":"0.0.38-alfa","radi":true}`, ali **samo za
zahtjev s istog računala** (127.0.0.1 ili ::1) koji ne dolazi kroz posrednika; za sve
ostale vrati 404. To je namjerno: služi provjeri na samom računalu, ne
nadzoru izvana. Ako je program prešao na 8080, adresa je
`http://127.0.0.1:8080/zdravlje`.

## 9. Ažuriranje

1. Preuzeti novo izdanje u novu mapu i provjeriti ga (poglavlje 2).
2. Pokrenuti skriptu tog izdanja s novim programom:

   ```sh
   sudo bash instaliraj.sh ./gocop-linux-amd64
   ```

   Skripta provjeri potpis, zaustavi uslugu, kopira `gocop.db` u
   `/var/lib/gocop/kopije`, zamijeni program, pokrene uslugu i pričeka
   `/zdravlje`. Ako je novo izdanje promijenilo jedinicu, postavi i nju.

Uz ikonu u traci isto se radi iz njezina izbornika, *Nadogradi na …*
(poglavlje 12).

Napomene:

- Redoslijed ažuriranja ovisi o izdanju: za 0.0.102-alfa prvo se nadograđuje
  računalo s ključem mreže, a ostala isti dan, a dotad se ne mijenjaju
  djelatnici i dužnosti (vidi [popis izmjena](../CHANGELOG.md) i
  [INSTALACIJA.md](INSTALACIJA.md)).
- Program pri pokretanju sam prilagodi bazu novom izdanju, pa starije
  izdanje s takvom bazom možda neće raditi kako treba. Iz ikone u traci
  starije izdanje postavlja se samo kad ga dopusti globalni administrator
  (poglavlje 12), i to kroz `instaliraj.sh` starijeg izdanja. Ručno:
  zaustaviti uslugu, vratiti stari program i kopiju baze iz `kopije/`
  (sve promjene nakon kopije se gube).
- Skripta kopira samo `gocop.db`; za ostale baze vrijedi sigurnosna
  kopija iz poglavlja 6.
- `gocop` se ne nadograđuje sam i ne preuzima nova izdanja; nadogradnja je
  uvijek ovaj postupak, ručno ili iz ikone u traci.

## 10. Deinstalacija

```sh
sudo bash instaliraj.sh -ukloni
```

Zaustavi i isključi uslugu, ukloni jedinicu i program, a uz njih i
Postavu, unos u izborniku i ikonu. **Podatke i korisnika `gocop` ne
briše.** Kad više ne trebaju, nakon kopije:

```sh
sudo rm -rf /var/lib/gocop
sudo userdel gocop
```

Prije brisanja mape podataka treba znati da je u njoj ključ čvora: ako
čvor ostaje upisan u mreži, na drugom čvoru ga treba zaboraviti i opozvati mu
članstvo.

## 11. Napomene

- Pri prvom pokretanju zapisani `gocop.toml` nosi zadane vrijednosti, ne
  zastavice s kojima je program pokrenut (osim imena čvora).
- Postava za Linux dolazi uz izdanje goCOP-a i postavlja je skripta
  (poglavlje 12). Zasebna izdanja Postave (`postava-v…`), s instalacijskim
  programom, su samo za Windows.
- Program preveden iz izvora skripta ne postavlja jer nema potpisa
  izdanja; za njega vrijedi ručni postupak iz poglavlja 3 (prijevod s
  `CGO_ENABLED=0 go build -trimpath ./cmd/gocop`).

## 12. Ikona u traci (Postava)

Postava je mali program s ikonom goCOP-a u traci, isti kao na Windowsu i
macOS-u. Uz izdanje stoji kao `gocop-postava-linux-amd64` (od
0.0.36-alfa). Kad je u mapi uz program, `instaliraj.sh` je provjeri istim
potpisom kao i program i postavi:

| Što | Gdje |
|---|---|
| Postava | `/usr/local/bin/gocop-postava` |
| unos u izborniku programa (goCOP) | `/usr/share/applications/gocop-postava.desktop` |
| ikona | `/usr/share/icons/hicolor/256x256/apps/gocop.png` |

U izborniku programa zove se **goCOP**. Skripta instalacije je ne pokreće
sama: ikona u traci uključi se kad jednom otvoriš **goCOP** iz popisa
programa, a poslije se pokreće sama pri prijavi; goCOP radi i bez nje.
Pokreće se kao obični korisnik, ne kao root. Kad nađe uslugu `gocop`, ne
pokreće drugi čvor, nego radi s uslugom. Pri prvom pokretanju sama uključi
*Pokreni pri prijavi* (unos u `~/.config/autostart`), samo jednom: ako ga
korisnik poslije isključi, ostaje isključeno. Svoj dnevnik piše u
`~/.local/share/gocop/data/postava.log`.

Izbornik ikone:

- **Otvori goCOP** otvara goCOP u pregledniku (isto radi dvoklik na ikonu).
- **Zaustavi** zaustavlja uslugu, nakon pitanja: dok usluga stoji, nema
  razmjene s drugim čvorovima i nitko u uredu ne može otvoriti goCOP.
  **Pokreni** je pokreće bez dodatnog pitanja.
- **Nadogradi na …** preuzme novo izdanje s GitHuba u
  `~/.local/share/gocop/data`, provjeri potpis i SHA-256 svake datoteke i
  provjeri da preuzeti program na `-version` javlja baš to izdanje. Zatim,
  kao root, kopira datoteke u novu privremenu mapu koju piše samo root,
  ondje ponovno provjeri SHA-256 i pokrene `instaliraj.sh` tog izdanja iz
  te kopije (poglavlje 9). Ispis skripte ide u dnevnik Postave.
  **Provjeri nadogradnje** odmah pita GitHub; inače Postava pita sama,
  svakih šest sati.

  Postava sama nudi i postavlja samo izdanje novije od onoga koje je sada
  postavljeno. To doznaje od usluge i od `/usr/local/bin/gocop -version`,
  a vrijedi više od ta dva. Kad ne može doznati nijedno, ne nudi
  nadogradnju, pa se goCOP nadograđuje ručno. Isto vrijedi kad je `/home`
  montiran s `noexec`: preuzeti program tada se ne da pokrenuti radi
  provjere.

  Nadogradnju s 0.0.46-alfa ili starijeg izdanja na 0.0.47-alfa radi još
  stara Postava, starim putem. Nju je bolje napraviti ručno (poglavlje 9).
  Ako se radi iz ikone, odmah nakon nje treba se odjaviti i ponovno prijaviti,
  da ikona krene s novim programom.
- **Vrati na …** postavlja starije izdanje, ali samo dok ga dopušta
  globalni administrator. Dopušta ga na stranici *Ovo računalo i mreža* u
  pregledniku, s računala s čvorom ili iz lokalne mreže, na 30 minuta.
  Izdanje se preuzima i provjerava kao i nadogradnja. Zamjenu radi
  `instaliraj.sh` starijeg izdanja, uz lozinku administratora. Postava iz
  starijeg izdanja se ne preuzima, pa ikona u traci ostaje ista. Ako
  dopuštenje istekne dok se upisuje lozinka, ništa se ne mijenja.
  Najstarije izdanje na koje se tako vraća je 0.0.37-alfa. Dopuštenje
  Postava prima samo od usluge na portu ispod 1024 (zadani 80), a ne s
  rezervnog 8080, na kojem bi mogao odgovoriti i drugi program. Uz drugi
  port vraća se ručno (poglavlje 9). Bez dopuštenja stavka je isključena.
- **Dnevnik programa** otvara zadnjih 2000 redaka iz `journalctl -u gocop`.
  Dnevnik sustava smiju čitati članovi grupe `adm` ili `systemd-journal`
  (prvi korisnik na Ubuntuu je u grupi `adm`); za ostale je prazan.
- **Pokreni pri prijavi** uključuje ili isključuje ikonu pri prijavi.
- **O programu** pokazuje izdanje Postave i čvora.
- **Izlaz** zatvara samo ikonu. Usluga radi dalje.

*Otvori mapu s podacima* uz uslugu se ne nudi, jer `/var/lib/gocop` smije
čitati samo korisnik `gocop`.

**Lozinka administratora.** Zaustavi, Pokreni i Nadogradi mijenjaju uslugu
sustava, pa sustav za njih traži lozinku administratora u svom prozoru
(polkit). Nadogradnja pita jednom, za cijelu skriptu (`pkexec`). Pri
prijavi Postava ne pita ništa i uslugu ne pali: to radi systemd pri
pokretanju računala, a uslugu koju je netko zaustavio pali samo *Pokreni*.
Ako sustav nema `pkexec`-a ili
se lozinka ne upiše, goCOP se nadograđuje ručno (poglavlje 9). Postavu koju
je donijela nadogradnja ikona koristi od sljedećeg pokretanja, npr. nakon
sljedeće prijave.

**GNOME (Ubuntu).** Ubuntu ikonu pokazuje preko ugrađenog proširenja
AppIndicator (*Ubuntu AppIndicators*), koje je uključeno samo od sebe. Na
GNOME-u bez njega (npr. Fedora) treba uključiti proširenje *AppIndicator and
KStatusNotifierItem Support*. KDE i većina drugih radnih okruženja ikonu
pokazuju bez dodataka.

Bez usluge (na računalu bez `gocop.service`) Postava na Linuxu radi kao na
macOS-u: pokreće vlastiti čvor u `~/.local/share/gocop`.
