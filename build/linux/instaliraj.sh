#!/usr/bin/env bash
# Postavlja ili nadograđuje goCOP čvor na Linuxu kao uslugu sustava.
#
#   sudo bash instaliraj.sh [-ime IME_ČVORA] PUT/gocop-linux-amd64
#   sudo bash instaliraj.sh -ukloni
#
# Uz program, u istoj mapi, moraju biti SHA256SUMS, SHA256SUMS.sig i
# gocop.service istog izdanja s GitHuba. Skripta:
#   1. provjeri potpis SHA256SUMS ključem izdanja te SHA-256 programa i
#      jedinice;
#   2. stvori korisnika sustava gocop, ako ga nema;
#   3. postavi program u /usr/local/bin/gocop; ako je ondje drugi program,
#      najprije zaustavi uslugu i spremi kopiju baze u /var/lib/gocop/kopije;
#   4. upiše ime čvora u /var/lib/gocop/gocop.toml (gocop -pripremi);
#   5. postavi jedinicu gocop.service iz izdanja, uključi je i pokrene;
#   6. pričeka da čvor odgovori na /zdravlje.
#
# Ako uz program stoji i gocop-postava-linux-amd64 istog izdanja (ikona u
# traci), skripta mu provjeri SHA-256 kao i programu i, prije čvora, postavi
# ga u /usr/local/bin/gocop-postava, s unosom goCOP u izborniku programa i
# ikonom. Bez te datoteke Postavu ne dira.
#
# Skripta se smije pokretati više puta: s istim programom ne mijenja ništa,
# s novim programom je nadogradnja. Podatke u /var/lib/gocop nikad ne briše,
# ni s -ukloni. Upute: docs/linux.md.

set -euo pipefail

PROGRAM=/usr/local/bin/gocop
PODACI=/var/lib/gocop
JEDINICA=/etc/systemd/system/gocop.service
KORISNIK=gocop
KOPIJA_ZADRZI=3
IME_POSTAVE=gocop-postava-linux-amd64
POSTAVA=/usr/local/bin/gocop-postava
IZBORNIK=/usr/share/applications/gocop-postava.desktop
IKONA=/usr/share/icons/hicolor/256x256/apps/gocop.png

# Javni ključ izdanja (Ed25519), isti kao u internal/izdanje/izdanje.go
# (qFBwYywODKstemglL46NTo1shJ8MeSzwkByRPoi+J8w=), u obliku za OpenSSL
KLJUC_IZDANJA='-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAqFBwYywODKstemglL46NTo1shJ8MeSzwkByRPoi+J8w=
-----END PUBLIC KEY-----'
DOMENA_POTPISA='goCOP izdanje v1'

greska() {
	echo "Greška: $*" >&2
	exit 1
}

poruka() {
	echo "→ $*"
}

upotreba() {
	sed -n '2,6p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
	exit "${1:-0}"
}

trebaju() {
	local n
	for n in "$@"; do
		command -v "$n" >/dev/null 2>&1 || greska "nedostaje naredba $n"
	done
}

# ---------- argumenti ----------

IME=""
UKLONI=0
IZVOR=""
while [ $# -gt 0 ]; do
	case "$1" in
	-ime | --ime)
		[ $# -ge 2 ] || greska "-ime traži ime čvora"
		IME=$2
		shift 2
		;;
	-ukloni | --ukloni)
		UKLONI=1
		shift
		;;
	-h | -pomoc | --pomoc | --help)
		upotreba 0
		;;
	-*)
		greska "nepoznata zastavica $1"
		;;
	*)
		[ -z "$IZVOR" ] || greska "navedite samo jedan program"
		IZVOR=$1
		shift
		;;
	esac
done

[ "$(id -u)" -eq 0 ] || greska "pokrenite kao root (sudo $0 …)"
trebaju systemctl install cmp

# ---------- uklanjanje ----------

if [ "$UKLONI" -eq 1 ]; then
	if [ -f "$JEDINICA" ]; then
		poruka "zaustavljam i isključujem uslugu gocop"
		systemctl disable --now gocop.service >/dev/null 2>&1 || true
		rm -f "$JEDINICA"
		systemctl daemon-reload
	fi
	if [ -f "$PROGRAM" ]; then
		poruka "uklanjam $PROGRAM"
		rm -f "$PROGRAM"
	fi
	BILA_POSTAVA=0
	for f in "$POSTAVA" "$IZBORNIK" "$IKONA"; do
		if [ -f "$f" ]; then
			poruka "uklanjam $f"
			rm -f "$f"
			BILA_POSTAVA=1
		fi
	done
	echo
	echo "goCOP je uklonjen. Podaci su ostali u $PODACI, a korisnik $KORISNIK u sustavu."
	echo "U toj mapi je i ključ čvora (node-key): tko ga ima, predstavlja se kao ovaj čvor."
	echo "Ako ih više ne trebate (nakon što ste napravili kopiju), uklonite ih ručno:"
	echo "  sudo rm -rf $PODACI"
	echo "  sudo userdel $KORISNIK"
	if [ "$BILA_POSTAVA" -eq 1 ]; then
		echo
		echo "Ikona u traci radi do odjave. Unos za pokretanje pri prijavi"
		echo "(~/.config/autostart/gocop-postava.desktop) svaki korisnik briše sam."
	fi
	exit 0
fi

# ---------- provjera izdanja ----------

[ -n "$IZVOR" ] || upotreba 2
[ -f "$IZVOR" ] || greska "nema datoteke $IZVOR"
[ "$(uname -m)" = x86_64 ] || greska "izdanja goCOP-a za Linux postoje samo za x86_64 (amd64), a ovo je $(uname -m)"
trebaju openssl sha256sum base64 runuser useradd

MAPA_IZDANJA=$(cd "$(dirname "$IZVOR")" && pwd)
IME_DATOTEKE=$(basename "$IZVOR")
[ "$IME_DATOTEKE" != "$IME_POSTAVE" ] || greska "$IME_POSTAVE je ikona u traci, a ne program čvora; navedite gocop-linux-amd64"
ZBROJEVI=$MAPA_IZDANJA/SHA256SUMS
POTPIS=$MAPA_IZDANJA/SHA256SUMS.sig
[ -f "$ZBROJEVI" ] || greska "uz program nema SHA256SUMS (preuzmite ga uz isto izdanje)"
[ -f "$POTPIS" ] || greska "uz program nema SHA256SUMS.sig (preuzmite ga uz isto izdanje)"
[ -f "$MAPA_IZDANJA/gocop.service" ] || greska "uz program nema gocop.service (preuzmite je uz isto izdanje)"
case "$(openssl version)" in
OpenSSL\ [3-9].*) ;;
*) greska "za provjeru potpisa treba OpenSSL 3 ili noviji (ovdje: $(openssl version))" ;;
esac

PRIVREMENO=$(mktemp -d)
trap 'rm -rf "$PRIVREMENO"' EXIT

# Sve se provjerava i postavlja iz kopija u privremenoj mapi, koja je samo
# rootova, da se datoteka ne može zamijeniti između provjere i postavljanja.
cp "$ZBROJEVI" "$POTPIS" "$IZVOR" "$MAPA_IZDANJA/gocop.service" "$PRIVREMENO/"
ZBROJEVI=$PRIVREMENO/SHA256SUMS
POTPIS=$PRIVREMENO/SHA256SUMS.sig
IZVOR=$PRIVREMENO/$IME_DATOTEKE
JEDINICA_IZDANJA=$PRIVREMENO/gocop.service
POSTAVA_IZVOR=""
if [ -f "$MAPA_IZDANJA/$IME_POSTAVE" ]; then
	cp "$MAPA_IZDANJA/$IME_POSTAVE" "$PRIVREMENO/"
	POSTAVA_IZVOR=$PRIVREMENO/$IME_POSTAVE
fi

poruka "provjeravam potpis izdanja"
printf '%s\n' "$KLJUC_IZDANJA" >"$PRIVREMENO/kljuc.pem"
{
	printf '%s\n' "$DOMENA_POTPISA"
	cat "$ZBROJEVI"
} >"$PRIVREMENO/poruka"
base64 -d "$POTPIS" >"$PRIVREMENO/potpis" 2>/dev/null || greska "SHA256SUMS.sig nije ispravnog oblika"
openssl pkeyutl -verify -pubin -inkey "$PRIVREMENO/kljuc.pem" -rawin \
	-in "$PRIVREMENO/poruka" -sigfile "$PRIVREMENO/potpis" >/dev/null 2>&1 ||
	greska "potpis SHA256SUMS ne odgovara ključu izdanja goCOP-a; ne postavljajte ovaj program"

provjeri_zbroj() {
	local ime=$1 savjet=$2
	poruka "provjeravam SHA-256 datoteke $ime"
	grep -E "^[0-9a-fA-F]{64}  \*?${ime//./\\.}\$" "$ZBROJEVI" >"$PRIVREMENO/zbroj" ||
		greska "u SHA256SUMS nema datoteke $ime ($savjet)"
	(cd "$PRIVREMENO" && sha256sum -c --status zbroj) ||
		greska "SHA-256 datoteke $ime ne odgovara izdanju; preuzmite je ponovno"
}
provjeri_zbroj "$IME_DATOTEKE" "ne preimenujte preuzeti program"
provjeri_zbroj gocop.service "izdanje je starije od ove skripte, pa jedinicu ne nosi"
[ -z "$POSTAVA_IZVOR" ] || provjeri_zbroj "$IME_POSTAVE" "ne miješajte datoteke različitih izdanja"

# ---------- ikona u traci (Postava) ----------

# Prije čvora: ako ovdje nešto ne uspije, čvor još nije dirnut.
POSTAVLJEN_IZBORNIK=0
if [ -n "$POSTAVA_IZVOR" ]; then
	if [ -f "$POSTAVA" ] && cmp -s "$POSTAVA_IZVOR" "$POSTAVA"; then
		poruka "Postava je već postavljena ($("$POSTAVA" -version))"
	else
		poruka "postavljam $POSTAVA"
		# preko privremenog imena: Postava koja upravo radi ostaje na
		# starom programu do sljedeće prijave
		install -o root -g root -m 0755 "$POSTAVA_IZVOR" "$POSTAVA.novi"
		mv -f "$POSTAVA.novi" "$POSTAVA"
	fi
	poruka "postavljam unos goCOP u izborniku programa i ikonu"
	"$POSTAVA" -ikona "$PRIVREMENO/gocop.png"
	install -D -o root -g root -m 0644 "$PRIVREMENO/gocop.png" "$IKONA"
	cat >"$PRIVREMENO/gocop-postava.desktop" <<UNOS
[Desktop Entry]
Type=Application
Name=goCOP
Comment=Ikona u traci: stanje, pokretanje i nadogradnja goCOP-a
Exec=$POSTAVA
Icon=gocop
Terminal=false
Categories=Network;Utility;
UNOS
	install -D -o root -g root -m 0644 "$PRIVREMENO/gocop-postava.desktop" "$IZBORNIK"
	POSTAVLJEN_IZBORNIK=1
	if command -v gtk-update-icon-cache >/dev/null 2>&1; then
		gtk-update-icon-cache -q -t /usr/share/icons/hicolor || true
	fi
	if command -v update-desktop-database >/dev/null 2>&1; then
		update-desktop-database -q /usr/share/applications || true
	fi
fi

# ---------- korisnik i mapa podataka ----------

if ! getent passwd "$KORISNIK" >/dev/null; then
	poruka "stvaram korisnika sustava $KORISNIK"
	NOLOGIN=$(command -v nologin || echo /usr/sbin/nologin)
	useradd --system --user-group --home-dir "$PODACI" --no-create-home \
		--shell "$NOLOGIN" --comment "goCOP čvor" "$KORISNIK"
fi
install -d -o "$KORISNIK" -g "$KORISNIK" -m 0750 "$PODACI"

# ---------- program ----------

# Kopija baze prije zamjene programa. Mapom podataka vlada korisnik usluge,
# pa se sve u njoj radi pod njegovim imenom. I provjera ima li baze je tu:
# greška runusera mora prekinuti nadogradnju, a ne proći kao „baze nema”.
# Radna mapa je mapa podataka jer korisnik usluge ne mora smjeti čitati onu
# iz koje je skripta pokrenuta.
spremi_kopiju_baze() {
	(cd "$PODACI" && runuser -u "$KORISNIK" -- bash -c '
		set -euo pipefail
		podaci=$1 oznaka=$2 zadrzi=$3
		[ -f "$podaci/gocop.db" ] || exit 0
		kopija="$podaci/kopije/gocop-$oznaka.db"
		echo "→ spremam kopiju baze u $kopija"
		install -d -m 0700 "$podaci/kopije"
		# kopija prekinuta ranije ostala je pod privremenim imenom. Uz ostatak
		# WAL-a i kopija pravog imena nije dovršena, pa se prvo briše ona: ako
		# se ne da obrisati, ostatak ostaje, jer se po njemu vidi da ne vrijedi
		for ostatak in "$podaci"/kopije/gocop-*.dio; do
			case "$ostatak" in
			*.db-wal.dio)
				nedovrsena=${ostatak%-wal.dio}
				if rm -f "$nedovrsena"; then
					rm -f "$ostatak"
				else
					echo "→ kopija $nedovrsena nije dovršena i ne da se obrisati, pa se ne računa kao kopija"
				fi
				;;
			*) rm -f "$ostatak" ;;
			esac
		done
		# kopira se pod privremenim imenom i tek cijela dobiva pravo ime, da
		# prekinuta kopija (pun disk, gašenje) ne izgleda kao dobra
		cp -p "$podaci/gocop.db" "$kopija.dio"
		[ ! -f "$podaci/gocop.db-wal" ] || cp -p "$podaci/gocop.db-wal" "$kopija-wal.dio"
		sync
		[ ! -f "$kopija-wal.dio" ] || mv -f "$kopija-wal.dio" "$kopija-wal"
		mv -f "$kopija.dio" "$kopija"
		# zadržava zadnje tri dovršene kopije, pa briše pomoćne datoteke
		# SQLite-a (WAL, -shm, dnevnik) kojima kopije više nema
		ls -1t "$podaci"/kopije/gocop-*.db 2>/dev/null |
			while read -r jedna; do [ -e "$jedna-wal.dio" ] || echo "$jedna"; done |
			tail -n +$((zadrzi + 1)) |
			while read -r stara; do rm -f "$stara"; done
		for pomocna in "$podaci"/kopije/gocop-*.db-wal "$podaci"/kopije/gocop-*.db-shm "$podaci"/kopije/gocop-*.db-journal; do
			[ ! -e "$pomocna" ] || [ -e "${pomocna%-*}" ] || rm -f "$pomocna"
		done
	' bash "$PODACI" "$1" "$KOPIJA_ZADRZI")
}

PONOVO_POKRENI=0
if [ -f "$PROGRAM" ] && cmp -s "$IZVOR" "$PROGRAM"; then
	poruka "program je već postavljen ($("$PROGRAM" -version))"
else
	if systemctl is-active --quiet gocop.service; then
		poruka "zaustavljam uslugu gocop"
		systemctl stop gocop.service
	fi
	STARA=$([ -x "$PROGRAM" ] && "$PROGRAM" -version 2>/dev/null | awk '{print $2}' || true)
	spremi_kopiju_baze "$(date +%Y%m%d-%H%M%S)-${STARA:-nepoznato}" ||
		greska "kopija baze nije spremljena, pa program nije zamijenjen, a usluga gocop ne radi. Provjerite pripadaju li baza i mapa kopije korisniku $KORISNIK pa ponovno pokrenite instalaciju."
	poruka "postavljam $PROGRAM"
	install -o root -g root -m 0755 "$IZVOR" "$PROGRAM"
	PONOVO_POKRENI=1
fi
VERZIJA=$("$PROGRAM" -version)

# ---------- ime čvora i gocop.toml ----------

# -pripremi traži gocop.toml i u radnoj mapi, pa se pokreće iz mape podataka.
# Ime koje je već upisano ne mijenja.
(cd "$PODACI" && runuser -u "$KORISNIK" -- "$PROGRAM" -pripremi -db "$PODACI/gocop.db" ${IME:+-node "$IME"}) ||
	greska "gocop -pripremi nije uspio (provjerite ime čvora: mala slova, brojke i crtica, 3–40 znakova)"

# ---------- usluga ----------

if ! cmp -s "$JEDINICA_IZDANJA" "$JEDINICA"; then
	poruka "postavljam $JEDINICA"
	install -o root -g root -m 0644 "$JEDINICA_IZDANJA" "$JEDINICA"
	systemctl daemon-reload
	PONOVO_POKRENI=1
fi
systemctl enable --quiet gocop.service
if [ "$PONOVO_POKRENI" -eq 1 ]; then
	poruka "pokrećem uslugu gocop"
	systemctl restart gocop.service
elif ! systemctl is-active --quiet gocop.service; then
	poruka "pokrećem uslugu gocop"
	systemctl start gocop.service
fi

# ---------- provjera rada ----------

dohvati() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsS --max-time 3 "$1"
	else
		wget -qO- --timeout=3 "$1"
	fi
}

# port weba iz gocop.toml (npr. addr = ':8090'); datoteku čita korisnik
# usluge, a traži se samo do prve tablice, jer je addr na vrhu
port_weba() {
	(cd "$PODACI" && runuser -u "$KORISNIK" -- sed -nE "/^[[:space:]]*\[/q; s/^[[:space:]]*addr[[:space:]]*=[[:space:]]*['\"]([^'\"]*)['\"].*/\1/p" gocop.toml) 2>/dev/null | head -n 1
}

ADRESE="http://127.0.0.1/zdravlje http://127.0.0.1:8080/zdravlje"
ADRESA_WEBA=$(port_weba) || true
PORT_WEBA=${ADRESA_WEBA##*:}
case "$PORT_WEBA" in
'' | *[!0-9]* | 80 | 8080) ;;
*) ADRESE="http://127.0.0.1:$PORT_WEBA/zdravlje $ADRESE" ;;
esac

poruka "čekam da čvor odgovori na /zdravlje"
ODGOVOR=""
for _ in $(seq 1 60); do
	for adresa in $ADRESE; do
		if ODGOVOR=$(dohvati "$adresa" 2>/dev/null) && [ -n "$ODGOVOR" ]; then
			break 2
		fi
	done
	ODGOVOR=""
	sleep 1
done
if [ -z "$ODGOVOR" ]; then
	echo "Čvor ne odgovara na /zdravlje. Zadnji redci dnevnika:" >&2
	journalctl -u gocop.service -n 30 --no-pager >&2 || true
	exit 1
fi

WEB=${adresa%/zdravlje}
echo
echo "$VERZIJA radi kao usluga gocop: $ODGOVOR ($WEB)"
echo "Podaci i gocop.toml: $PODACI"
echo "Dnevnik: journalctl -u gocop -f"

# Svjež čvor pri svakom pokretanju ispiše u dnevnik kod za /postavljanje
POKRETANJE=$(systemctl show -p InvocationID --value gocop.service 2>/dev/null || true)
KOD=""
if [ -n "$POKRETANJE" ]; then
	KOD=$(journalctl "_SYSTEMD_INVOCATION_ID=$POKRETANJE" --no-pager -o cat 2>/dev/null |
		sed -n 's/.*Postavljanje: svjež čvor.*kod=\([A-Za-z0-9-]*\).*/\1/p' | tail -n 1 || true)
fi
if [ -n "$KOD" ]; then
	echo
	echo "Čvor još nije postavljen. Na ovom računalu otvorite $WEB/postavljanje,"
	echo "a s računala u lokalnoj mreži http://<adresa ovog računala>${WEB#http://127.0.0.1}/postavljanje?kod=$KOD"
	echo "Do tada čvor ne izlažite internetu (docs/linux.md, SECURITY.md)."
fi

uputa_za_ikonu() {
	if [ "${POSTAVLJEN_IZBORNIK:-0}" -eq 1 ] && [ -f "$IZBORNIK" ]; then
		echo
		echo "Ikona u traci: otvori goCOP iz popisa programa jednom da se uključi,"
		echo "a poslije se pokreće sama pri prijavi. goCOP radi i bez nje."
	fi
}
uputa_za_ikonu
