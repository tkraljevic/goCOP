package main

// Kopija baze prije nadogradnje. Postava (internal/postava, Ugradi) i
// instalacija za Linux (build/linux/instaliraj.sh) kopiraju bazu prije nego
// zamijene program, ali čvor u slici za Docker, čvor koji netko pokrene ručno
// i čvor koji je nadograđen mimo Postave kopiju nisu imali. Zato je sad radi
// i sam program: kad bazu otvara drugo izdanje od onoga koje ju je zadnje
// otvorilo, prvo je kopira u mapu kopije uz bazu, istim imenom i istim
// brojem kopija kao Postava. Ako je Postava ili instalacija kopiju upravo
// napravila, druga se ne radi (odgovara). Uz glavnu bazu kopira se i baza sadržaja
// (sadrzaj.db): izdanje koje je bajtove PDF-ova i slika preselilo u datoteke
// ostavlja je takvu da prethodno izdanje u njoj više ne nalazi ništa.
//
// Kopija se slaže pod privremenim imenom, a ime kopije dobiva tek kad je
// cijela, s bazom i s njezinim WAL-om. Kopija koja nije uspjela do kraja (pun
// disk, gašenje usred kopiranja) zato ne izgleda kao dobra, a sljedeće
// pokretanje briše njezine ostatke i kopira iznova.

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"gocop/internal/db"
	"gocop/internal/trajno"
)

const (
	// izdanjeBazeDatoteka uz bazu pamti izdanje programa koje je bazu
	// zadnje otvorilo
	izdanjeBazeDatoteka = "izdanje-baze.txt"
	// mapaKopija je mapa uz bazu, ista kao kod Postave i instalacije
	mapaKopija = "kopije"
	// imeKopijeBaze i imeKopijeSadrzaja su početak imena kopije glavne baze
	// (kao kod Postave) i kopije baze sadržaja
	imeKopijeBaze     = "gocop"
	imeKopijeSadrzaja = "sadrzaj"
	// cuvajKopija: toliko najnovijih kopija ostaje, kao kod Postave
	cuvajKopija = 3
	// svjezaKopija: kopija mlađa od ovoga znači da je bazu upravo kopirala
	// Postava ili instalacija, dok čvor nije radio, ili sam program prije
	// nadogradnje koja se odmah vraća
	svjezaKopija = 10 * time.Minute
	// najviseUnaprijed: toliko datum svježe kopije smije biti ispred sata
	// računala. Kopija s datumom dalje u budućnosti nastala je dok je sat bio
	// kriv, pa ne govori ništa o tome je li baza upravo kopirana.
	najviseUnaprijed = time.Minute
)

// kopijaUzPokretanje je kopija baze prije prvog pokretanja ovog izdanja,
// uz redak u dnevniku kad je kopija napravljena
func kopijaUzPokretanje(baza string) error {
	kopije, err := kopijaPrijeNadogradnje(baza, izdanjePrograma(), time.Now())
	for _, kopija := range kopije {
		log.Printf("Prije prvog pokretanja izdanja %s baza je kopirana u %s", izdanjePrograma(), kopija)
	}
	return err
}

// putSadrzaja je baza sadržaja (popis PDF-ova i slika) uz glavnu bazu
func putSadrzaja(baza string) string {
	return filepath.Join(filepath.Dir(baza), "sadrzaj.db")
}

// izdanjePrograma je izdanje bez oznake commita, isto kao u imenu kopije
// koje daje Postava. Slika za Docker zadaje version s oznakom commita
// ("0.0.70-alfa (abc1234)"), pa se oznaka ovdje reže.
func izdanjePrograma() string {
	if version == "" {
		return verzijaPrograma
	}
	izdanje, _, _ := strings.Cut(version, " (")
	return izdanje
}

type novaKopija struct{ ime, put string }

// kopijaPrijeNadogradnje kopira bazu na putu baza i bazu sadržaja uz nju
// prije nego ih otvori izdanje izdanje, kad ih je zadnje otvorilo drugo
// izdanje (ili se ne zna koje). Za novu bazu samo zapamti izdanje. Vraća
// putove napravljenih kopija. Greška znači da kopije nema, pa čvor ne smije
// krenuti: novo izdanje može promijeniti bazu tako da je prethodno više ne
// otvara. Starije kopije briše tek kad sve potrebne nove kopije i oznaka
// izdanja uspiju; pri neuspjehu briše samo kopije nastale u tom pokušaju.
func kopijaPrijeNadogradnje(baza, izdanje string, sada time.Time) ([]string, error) {
	oznaka := filepath.Join(filepath.Dir(baza), izdanjeBazeDatoteka)
	staro, err := procitajIzdanjeBaze(oznaka)
	if err != nil {
		return nil, err
	}
	if staro == izdanje {
		return nil, nil
	}
	nove, err := kopirajBazePrijeNadogradnje(baza, staro, izdanje, sada)
	if err != nil {
		return nil, err
	}
	if err := trajno.Zapisi(oznaka, []byte(izdanje+"\n"), 0o600); err != nil {
		makniNoveKopije(nove)
		return nil, err
	}
	return zavrsiKopije(filepath.Join(filepath.Dir(baza), mapaKopija), nove), nil
}

// kopirajBazePrijeNadogradnje kopira postojeće baze za nadogradnju; kad bilo
// koja ne uspije, briše kopije nastale u ovom pokušaju da starije ne nestanu.
func kopirajBazePrijeNadogradnje(baza, staro, izdanje string, sada time.Time) ([]novaKopija, error) {
	za := []struct{ put, ime string }{{baza, imeKopijeBaze}, {putSadrzaja(baza), imeKopijeSadrzaja}}
	var nove []novaKopija
	for _, b := range za {
		kopija, err := kopirajAkoPostoji(b.put, b.ime, staro, izdanje, sada)
		if err != nil {
			makniNoveKopije(nove)
			return nil, fmt.Errorf("kopija baze prije prvog pokretanja izdanja %s nije spremljena: %w", izdanje, err)
		}
		if kopija != "" {
			nove = append(nove, novaKopija{ime: b.ime, put: kopija})
		}
	}
	return nove, nil
}

// makniNoveKopije briše kopije nastale u neuspjelom pokušaju i njihove
// pomoćne datoteke; ranije kopije u mapi ne dira.
func makniNoveKopije(nove []novaKopija) {
	for _, n := range nove {
		makniRadnu(n.put)
	}
}

// zavrsiKopije briše starije kopije za svaku bazu koja je upravo kopirana
// i vraća putove novih kopija.
func zavrsiKopije(mapa string, nove []novaKopija) []string {
	var kopije []string
	for _, n := range nove {
		if err := ostaviNajnovije(mapa, n.ime, n.put); err != nil {
			log.Printf("Čišćenje starijih kopija baze %s nije uspjelo: %v", n.ime, err)
		}
		kopije = append(kopije, n.put)
	}
	return kopije
}

// kopirajAkoPostoji kopira bazu koja postoji; za bazu koje još nema nema
// što kopirati
func kopirajAkoPostoji(baza, ime, staro, novo string, sada time.Time) (string, error) {
	if _, err := os.Stat(baza); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	return kopirajBazu(baza, ime, staro, novo, sada)
}

// procitajIzdanjeBaze je zapamćeno izdanje; "" kad ga još nema
func procitajIzdanjeBaze(oznaka string) (string, error) {
	b, err := os.ReadFile(oznaka)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(b)), err
}

// kopirajBazu sprema bazu, koju je zadnje otvorilo izdanje staro, a sad je
// otvara novo, u mapu kopije uz nju, pod imenom koje počinje s ime; vraća put
// kopije, ili "" kad je svježa i potpuna kopija već tu. Starije kopije briše
// pozivatelj (ostaviNajnovije) tek kad sve potrebne baze uspiju.
func kopirajBazu(baza, ime, staro, novo string, sada time.Time) (string, error) {
	mapa := filepath.Join(filepath.Dir(baza), mapaKopija)
	if err := os.MkdirAll(mapa, 0o700); err != nil {
		return "", err
	}
	makniOstatke(mapa, ime)
	kopije, err := kopijeU(mapa, ime)
	if err != nil {
		return "", err
	}
	vrijedi := func(k kopijaBaze) bool {
		return jeSvjeza(k.kad, sada) && odgovara(izdanjeKopije(k.put, ime), staro, novo) && potpunaKopija(k.put, baza)
	}
	if slices.ContainsFunc(kopije, vrijedi) {
		return "", nil
	}
	put := filepath.Join(mapa, fmt.Sprintf("%s-%s-%s.db", ime, sada.Format("20060102-150405"), imeIzdanja(staro)))
	if err := sloziKopiju(baza, put); err != nil {
		return "", err
	}
	return put, nil
}

// jeSvjeza javlja je li kopija nastala upravo prije sada
func jeSvjeza(kad, sada time.Time) bool {
	prije := sada.Sub(kad)
	return prije < svjezaKopija && prije >= -najviseUnaprijed
}

// odgovara javlja da kopija baze koju je zadnje otvorilo izdanje kopirano
// može zamijeniti novu, kad je bazu zadnje otvorilo izdanje staro, a sad je
// otvara novo. To je kopija koju je prije nadogradnje napravila Postava, ili
// ona od prije nadogradnje s koje se program upravo vraća na novo. Kad se
// odmah zatim pokrene neko treće izdanje, ranija kopija nema ono što je u bazu
// upisalo staro, pa treba nova. Dok se staro ne zna, ime kopije nema s čime
// usporediti, i vrijedi svaka.
func odgovara(kopirano, staro, novo string) bool {
	return staro == "" || kopirano == imeIzdanja(staro) || kopirano == imeIzdanja(novo)
}

// izdanjeKopije je izdanje iz imena kopije (<ime>-<datum>-<vrijeme>-<izdanje>.db);
// "" kad ga u imenu nema
func izdanjeKopije(put, ime string) string {
	dijelovi := strings.SplitN(strings.TrimPrefix(filepath.Base(put), ime+"-"), "-", 3)
	if len(dijelovi) < 3 {
		return ""
	}
	return imeIzdanja(strings.TrimSuffix(dijelovi[2], ".db"))
}

// sloziKopiju slaže kopiju baze pod privremenim imenom i tek je na kraju
// preimenuje u put. Baza i njezin WAL kopiraju se kakvi jesu, a WAL se zatim
// upisuje u kopiju (spojiWAL), pa je kopija jedna datoteka. Kad WAL ostane uz
// kopiju, ime dobiva prije nje: dok baza nema svoje ime, kopije nema. Kad išta
// ne uspije, briše se sve što je dotad napravljeno.
//
// Kad se program pokrene dvaput, drugo pokretanje obriše ono što prvo još
// slaže (makniOstatke). Prvo tada javlja grešku, jer svoje kopije nema. Zato
// svako slaganje ima svoje privremeno ime: pod zajedničkim bi prvo pokretanje
// iz iste sekunde uzelo za svoju kopiju onu koju drugo još slaže.
func sloziKopiju(baza, put string) error {
	radna := put + "." + rand.Text() + nastavakRadne
	err := kopirajSWalom(baza, radna)
	if err == nil {
		if _, err = os.Stat(radna); err != nil {
			err = fmt.Errorf("nedovršene kopije više nema, možda je program pokrenut dvaput: %w", err)
		}
	}
	if err == nil {
		if greska := spojiWAL(radna); greska != nil {
			log.Printf("Kopija %s %s: %v", filepath.Base(put), nespojena(radna), greska)
		}
		err = dajIme(radna, put)
	}
	if err != nil {
		makniRadnu(radna)
	}
	return err
}

// nespojena kaže što je s kopijom u koju SQLite nije upisao WAL. WAL ne stoji
// uvijek uz nju: baza ga nije ni imala, ili ga je SQLite obrisao.
func nespojena(radna string) string {
	if _, err := os.Stat(radna + "-wal"); err != nil {
		return "nema WAL uz sebe, a SQLite je nije uspio urediti"
	}
	return "ostaje s WAL-om uz sebe, bez njega nije potpuna"
}

// dajIme preimenuje dovršenu kopiju i datoteke uz nju u put; baza dolazi
// zadnja, i mora postojati
func dajIme(radna, put string) error {
	for _, nastavak := range pomocneDatoteke {
		if _, err := os.Stat(radna + nastavak); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := trajno.Preimenuj(radna+nastavak, put+nastavak); err != nil {
			return err
		}
	}
	return trajno.Preimenuj(radna, put)
}

// kopirajSWalom kopira bazu i njezin WAL. WAL kojeg nema se preskače, a onaj
// koji se ne da pročitati je greška, jer kopija bez njega nije potpuna.
func kopirajSWalom(baza, u string) error {
	for _, nastavak := range []string{"", "-wal"} {
		if _, err := os.Stat(baza + nastavak); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := kopirajDatoteku(baza+nastavak, u+nastavak); err != nil {
			return err
		}
	}
	return nil
}

// nastavakRadne nosi kopija dok nije dovršena; po njemu ostatke briše i
// instalacija za Linux
const nastavakRadne = ".dio"

// ostatakWALa stoji uz kopiju baze čiji WAL nije dovršen. Do izdanja 0.0.93
// baza je ime kopije dobila prije nego je WAL bio kopiran, pa kopija uz koju je
// takav ostatak nije potpuna.
const ostatakWALa = "-wal" + nastavakRadne

// makniRadnu briše nedovršenu kopiju i datoteke uz nju
func makniRadnu(radna string) {
	for _, nastavak := range slices.Concat(pomocneDatoteke, []string{""}) {
		_ = os.Remove(radna + nastavak) // ako ostane, briše je makniOstatke pri sljedećem kopiranju
	}
}

// makniOstatke briše ostatke kopija koje nisu dovršene: sve što je ostalo pod
// privremenim imenom, od programa, od Postave i od instalacije, i kopiju uz
// koju je ostatak WAL-a. Što se sad ne da obrisati, briše sljedeće kopiranje.
func makniOstatke(mapa, ime string) {
	stavke, _ := os.ReadDir(mapa) // grešku čitanja mape javlja kopijeU odmah zatim
	for _, s := range stavke {
		if !strings.HasPrefix(s.Name(), ime+"-") {
			continue
		}
		if _, izaBaze, _ := strings.Cut(s.Name(), ".db"); !strings.Contains(izaBaze, nastavakRadne) {
			continue
		}
		if err := makniOstatak(filepath.Join(mapa, s.Name())); err == nil {
			log.Printf("Obrisan je ostatak kopije baze koja nije dovršena: %s", s.Name())
		} else if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("Kopija baze koja nije dovršena ne da se obrisati, pa se ne računa kao kopija: %v", err)
		}
	}
}

// makniOstatak briše ostatak na putu put. Uz ostatak WAL-a prvo se briše
// kopija: dok se ona ne da obrisati (npr. drži je antivirus), ostaje i ostatak,
// jer se samo po njemu vidi da kopija nije potpuna (kopijeU).
func makniOstatak(put string) error {
	if kopija, bezWALa := strings.CutSuffix(put, ".db"+ostatakWALa); bezWALa {
		if err := os.Remove(kopija + ".db"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return os.Remove(put)
}

// potpunaKopija javlja ima li kopija sve što i baza. Kopija nije potpuna kad
// baza ima WAL sa zapisima, a kopija ga nema uz sebe, iako je u obliku koji ga
// traži: tako je ostala kad se kopiranje WAL-a do izdanja 0.0.93 nije uspjelo.
// Potpuna kopija koju je složio program više nije u tom obliku (spojiWAL).
func potpunaKopija(kopija, baza string) bool {
	st, err := os.Stat(baza + "-wal")
	if errors.Is(err, fs.ErrNotExist) || err == nil && st.Size() == 0 {
		return true
	}
	if _, err := os.Stat(kopija + "-wal"); err == nil {
		return true
	}
	return !uOblikuWAL(kopija)
}

// uOblikuWAL javlja piše li u zaglavlju SQLite baze da se u nju piše preko
// WAL-a (bajtovi 18 i 19 su 2)
func uOblikuWAL(put string) bool {
	f, err := os.Open(put)
	if err != nil {
		return false
	}
	defer f.Close() //nolint:errcheck // datoteka se samo čita
	zaglavlje := make([]byte, 20)
	if _, err := io.ReadFull(f, zaglavlje); err != nil || !bytes.HasPrefix(zaglavlje, []byte("SQLite format 3\x00")) {
		return false
	}
	return zaglavlje[18] == 2 || zaglavlje[19] == 2
}

// spojiWAL upisuje WAL kopije u samu kopiju i briše ga. Na kućnom Windowsu
// kopija baze sadržaja imala je uz sebe WAL od 4 MB bez kojeg nije bila
// potpuna, a tko kopiju vraća lako uzme samo nju. SQLite otvara kopiju, a ne
// bazu: kopiranje bazu ne dira ni čitanjem, jer SQLite pri zatvaranju briše
// WAL koji ne prepozna. (Glavnu bazu provjere pokretanja otvore prije kopije,
// pa njezin WAL dotad u pravilu više ne postoji.) Kad upis ne uspije, kopija ostaje
// s WAL-om, kakva je bila i dosad.
//
// I kopija uredno zatvorene baze, koja WAL-a nema, prelazi na običan dnevnik.
// Po tome je potpunaKopija razlikuje od kopije kojoj WAL nedostaje, i kad baza
// WAL dobije tek poslije nje.
func spojiWAL(put string) error {
	if _, err := os.Stat(put + "-wal"); err != nil && !uOblikuWAL(put) {
		return nil // kopija je već jedna datoteka
	}
	// Prelaskom s WAL-a na običan dnevnik SQLite upiše WAL u kopiju i
	// obriše ga, a kopija se poslije da otvoriti i samo za čitanje. Uz
	// mode=rw kopija koje u međuvremenu više nema ne nastaje kao prazna baza.
	veza, _ := sql.Open("sqlite", db.ZaPisanje(put, "mode=rw")) // upravljač je upisan, a adresu provjerava tek prva naredba
	_, err := veza.Exec(`PRAGMA journal_mode=DELETE`)
	return errors.Join(err, veza.Close())
}

// ostaviNajnovije briše sve kopije tog imena u mapi osim tri najnovije, pa
// pomoćne datoteke kojima kopije više nema. Kopija nova, koju je program
// upravo napravio, jedna je od te tri i kad ostale nose datum u budućnosti,
// od vremena dok je sat računala bio kriv.
func ostaviNajnovije(mapa, ime, nova string) error {
	kopije, err := kopijeU(mapa, ime)
	if err != nil {
		return err
	}
	ranije := slices.DeleteFunc(slices.Clone(kopije), func(k kopijaBaze) bool { return k.put == nova })
	cuvaj := cuvajKopija - (len(kopije) - len(ranije))
	for _, k := range ranije[min(cuvaj, len(ranije)):] {
		_ = os.Remove(k.put) // stara kopija; ako ostane, briše je sljedeće čišćenje
	}
	makniPomocneBezKopije(mapa, ime)
	return nil
}

// pomocneDatoteke su nastavci datoteka koje SQLite drži uz bazu: WAL,
// zajednička memorija i dnevnik vraćanja
var pomocneDatoteke = []string{"-wal", "-shm", "-journal"}

// makniPomocneBezKopije briše pomoćne datoteke kojima kopije uz njih više
// nema. -shm nastane kad netko kopiju otvori, a čišćenje je brisalo samo
// kopiju i WAL; na kućnom Windowsu tako su ostale datoteke -shm kopija od
// 0.0.64 do 0.0.70. Pomoćne datoteke kopije koja ostaje se ne diraju: WAL
// kopije složene bez VACUUM INTO dio je kopije.
func makniPomocneBezKopije(mapa, ime string) {
	stavke, _ := os.ReadDir(mapa) // mapu je kopijeU upravo pročitao; bez nje nema ni čega brisati
	for _, s := range stavke {
		for _, nastavak := range pomocneDatoteke {
			kopija, jest := strings.CutSuffix(s.Name(), ".db"+nastavak)
			if !jest || !strings.HasPrefix(kopija, ime+"-") {
				continue
			}
			if _, err := os.Stat(filepath.Join(mapa, kopija+".db")); errors.Is(err, fs.ErrNotExist) {
				_ = os.Remove(filepath.Join(mapa, s.Name())) // ako ostane, briše je sljedeće čišćenje
			}
		}
	}
}

// imeIzdanja je izdanje za ime datoteke: samo slova, brojke, točka i
// crtica; nepoznato kad ga nema
func imeIzdanja(izdanje string) string {
	out := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-':
			return r
		}
		return -1
	}, izdanje)
	if out == "" {
		return "nepoznato"
	}
	return out
}

type kopijaBaze struct {
	put string
	kad time.Time
}

// kopijeU su kopije baze u mapi (<ime>-*.db), najnovija prva. Kopija uz koju
// je ostatak WAL-a nije potpuna, pa se ne broji: ne smije zamijeniti novu, ni
// zauzeti mjesto jedne od tri koje ostaju.
func kopijeU(mapa, ime string) ([]kopijaBaze, error) {
	stavke, err := os.ReadDir(mapa)
	if err != nil {
		return nil, err
	}
	var out []kopijaBaze
	for _, s := range stavke {
		if !strings.HasPrefix(s.Name(), ime+"-") || !strings.HasSuffix(s.Name(), ".db") {
			continue
		}
		put := filepath.Join(mapa, s.Name())
		if _, err := os.Lstat(put + ostatakWALa); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if info, err := s.Info(); err == nil {
			out = append(out, kopijaBaze{put: put, kad: info.ModTime()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].kad.After(out[j].kad) })
	return out, nil
}

// prepisi prepisuje datoteku; testovi ga mijenjaju da glume pun disk i
// prekid usred kopiranja
var prepisi = io.Copy

// kopirajDatoteku kopira iz u i spušta kopiju na disk; napola kopiranu briše
func kopirajDatoteku(iz, u string) error {
	src, err := os.Open(iz)
	if err != nil {
		return err
	}
	defer src.Close() //nolint:errcheck // datoteka se samo čita
	dst, err := os.OpenFile(u, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = prepisi(dst, src)
	if errZ := trajno.SpustiIZatvori(dst); err == nil {
		err = errZ
	}
	if err != nil {
		_ = os.Remove(u) // napola kopirana; važnija je greška kopije
	}
	return err
}
