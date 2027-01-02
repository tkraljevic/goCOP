package main

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// bazaZaKopiju je izmišljena baza s WAL-om u novoj mapi
func bazaZaKopiju(t *testing.T) string {
	t.Helper()
	baza := filepath.Join(t.TempDir(), "gocop.db")
	for put, sadrzaj := range map[string]string{baza: "baza", baza + "-wal": "wal"} {
		if err := os.WriteFile(put, []byte(sadrzaj), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return baza
}

func kopijeBaze(t *testing.T, baza string) []string {
	t.Helper()
	k, err := filepath.Glob(filepath.Join(filepath.Dir(baza), mapaKopija, "gocop-*.db"))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// Prvo pokretanje novog izdanja kopira bazu s imenom prethodnog izdanja,
// kao jednu datoteku u kojoj je i sve iz WAL-a; baza i njezin WAL ostaju
// netaknuti. Isto izdanje poslije ne kopira ništa.
func TestKopijaPrijeNadogradnje(t *testing.T) {
	baza := filepath.Join(t.TempDir(), "gocop.db")
	upisiBazuSWalom(t, baza, 50)
	izvor := sadrzajBaze(t, baza)
	if err := os.WriteFile(filepath.Join(filepath.Dir(baza), izdanjeBazeDatoteka), []byte("0.0.68-alfa\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sada := time.Date(2026, 11, 26, 7, 0, 0, 0, time.UTC)
	kopije, err := kopijaPrijeNadogradnje(baza, "0.0.69-alfa", sada)
	if err != nil || len(kopije) != 1 || filepath.Base(kopije[0]) != "gocop-20261126-070000-0.0.68-alfa.db" {
		t.Fatalf("kopije %q, %v", kopije, err)
	}
	provjeriJednuDatoteku(t, kopije[0], 50)
	if !reflect.DeepEqual(sadrzajBaze(t, baza), izvor) {
		t.Error("kopija je promijenila bazu ili njezin WAL")
	}
	if b, err := os.ReadFile(filepath.Join(filepath.Dir(baza), izdanjeBazeDatoteka)); err != nil || strings.TrimSpace(string(b)) != "0.0.69-alfa" {
		t.Errorf("zapamćeno izdanje %q, %v", b, err)
	}
	if kopije, err := kopijaPrijeNadogradnje(baza, "0.0.69-alfa", sada.Add(time.Hour)); err != nil || len(kopije) != 0 {
		t.Errorf("isto izdanje kopira opet: %q %v", kopije, err)
	}
	if n := len(kopijeBaze(t, baza)); n != 1 {
		t.Errorf("kopija %d", n)
	}
}

// Baza koju je program ovog oblika još nije otvorio (izdanje se ne zna)
// kopira se kao „nepoznato”; nova mapa bez baze samo zapamti izdanje.
func TestKopijaBezZapamcenogIzdanja(t *testing.T) {
	baza := bazaZaKopiju(t)
	kopije, err := kopijaPrijeNadogradnje(baza, "0.0.69-alfa", time.Now())
	if err != nil || len(kopije) != 1 || !strings.HasSuffix(kopije[0], "-nepoznato.db") {
		t.Fatalf("kopije %q, %v", kopije, err)
	}

	nova := filepath.Join(t.TempDir(), "gocop.db")
	if kopije, err := kopijaPrijeNadogradnje(nova, "0.0.69-alfa", time.Now()); err != nil || len(kopije) != 0 {
		t.Fatalf("nova baza: %q %v", kopije, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(nova), mapaKopija)); err == nil {
		t.Error("za novu bazu nastala je mapa kopija")
	}
}

// Kad je Postava ili instalacija bazu kopirala prije manje od deset
// minuta, druga kopija se ne radi; ostaju tri najnovije kopije.
func TestKopijaSvjezaITriNajnovije(t *testing.T) {
	baza := bazaZaKopiju(t)
	mapa := filepath.Join(filepath.Dir(baza), mapaKopija)
	if err := os.MkdirAll(mapa, 0o700); err != nil {
		t.Fatal(err)
	}
	sada := time.Now()
	for i, ime := range []string{"gocop-20261101-000000-0.0.60-alfa.db", "gocop-20261102-000000-0.0.61-alfa.db", "gocop-20261103-000000-0.0.62-alfa.db"} {
		put := filepath.Join(mapa, ime)
		if err := os.WriteFile(put, []byte("stara"), 0o600); err != nil {
			t.Fatal(err)
		}
		kad := sada.Add(-time.Duration(30-i) * time.Hour)
		if err := os.Chtimes(put, kad, kad); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(mapa, "gocop-20261103-000000-0.0.62-alfa.db-wal"), []byte("w"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(baza), izdanjeBazeDatoteka), []byte("0.0.68-alfa\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	kopije, err := kopijaPrijeNadogradnje(baza, "0.0.94-alfa", sada)
	if err != nil || len(kopije) != 1 {
		t.Fatalf("kopije %q, %v", kopije, err)
	}
	k := kopijeBaze(t, baza)
	if len(k) != cuvajKopija || strings.Contains(strings.Join(k, " "), "0.0.60-alfa") {
		t.Errorf("kopije nakon čišćenja: %v", k)
	}
	if kopija, err := kopirajBazu(baza, imeKopijeBaze, "0.0.68-alfa", "0.0.94-alfa", sada.Add(time.Minute)); err != nil || kopija != "" {
		t.Errorf("svježa kopija postoji, a radi se nova: %q %v", kopija, err)
	}
}

// Kopija koja ne uspije zaustavlja pokretanje i ne mijenja zapamćeno
// izdanje; bez nje novo izdanje ne smije promijeniti bazu.
func TestKopijaKojaNeUspije(t *testing.T) {
	baza := bazaZaKopiju(t)
	if err := os.WriteFile(filepath.Join(filepath.Dir(baza), mapaKopija), []byte("nije mapa"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := kopijaPrijeNadogradnje(baza, "0.0.69-alfa", time.Now()); err == nil || !strings.Contains(err.Error(), "nije spremljena") {
		t.Fatalf("greška kopije: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(baza), izdanjeBazeDatoteka)); err == nil {
		t.Error("izdanje je zapamćeno iako kopije nema")
	}
	oznaka := filepath.Join(t.TempDir(), izdanjeBazeDatoteka)
	if err := os.Mkdir(oznaka, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := procitajIzdanjeBaze(oznaka); err == nil {
		t.Error("oznaka izdanja koja se ne da pročitati prošla je")
	}
}

func TestImeIzdanja(t *testing.T) {
	for ulaz, ocekivano := range map[string]string{"0.0.69-alfa": "0.0.69-alfa", "": "nepoznato", "../x y": "..xy", "šđ": "nepoznato"} {
		if got := imeIzdanja(ulaz); got != ocekivano {
			t.Errorf("%q → %q", ulaz, got)
		}
	}
}

// Greške pri kopiranju: nema izvora, nema odredišne mape, put baze ispod
// datoteke; baza bez WAL-a kopira se bez njega.
func TestKopijaRubovi(t *testing.T) {
	mapa := t.TempDir()
	if err := kopirajDatoteku(filepath.Join(mapa, "nema"), filepath.Join(mapa, "u")); err == nil {
		t.Error("kopija nepostojeće datoteke prošla je")
	}
	izvor := filepath.Join(mapa, "izvor")
	if err := os.WriteFile(izvor, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := kopirajDatoteku(izvor, filepath.Join(mapa, "nema-mape", "u")); err == nil {
		t.Error("kopija u nepostojeću mapu prošla je")
	}
	if err := kopirajDatoteku(mapa, filepath.Join(mapa, "u")); err == nil {
		t.Error("kopija mape kao datoteke prošla je")
	}
	if _, err := os.Stat(filepath.Join(mapa, "u.dio")); err == nil {
		t.Error("napola kopirana datoteka ostala je")
	}
	if _, err := kopijaPrijeNadogradnje(filepath.Join(izvor, "gocop.db"), "0.0.69-alfa", time.Now()); err == nil {
		t.Error("baza ispod datoteke prošla je")
	}

	baza := filepath.Join(t.TempDir(), "gocop.db")
	if err := os.WriteFile(baza, []byte("baza"), 0o600); err != nil {
		t.Fatal(err)
	}
	kopija, err := kopirajBazu(baza, imeKopijeBaze, "", "0.0.94-alfa", time.Now())
	if err != nil || !strings.HasSuffix(kopija, "-nepoznato.db") {
		t.Fatalf("kopija bez WAL-a: %q %v", kopija, err)
	}
	if _, err := os.Stat(kopija + "-wal"); err == nil {
		t.Error("nastao je WAL koji baza nema")
	}

	pokvarena := filepath.Join(t.TempDir(), "gocop.db")
	if err := os.WriteFile(pokvarena, []byte("baza"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(pokvarena+"-wal", 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := kopirajBazu(pokvarena, imeKopijeBaze, "0.0.68-alfa", "0.0.94-alfa", time.Now()); err == nil {
		t.Error("kopija s WAL-om koji se ne da pročitati prošla je")
	}
}

func TestIzdanjePrograma(t *testing.T) {
	staro := version
	t.Cleanup(func() { version = staro })
	version = ""
	if got := izdanjePrograma(); got != verzijaPrograma {
		t.Errorf("bez oznake: %q", got)
	}
	version = "0.0.70-alfa"
	if got := izdanjePrograma(); got != "0.0.70-alfa" {
		t.Errorf("s oznakom: %q", got)
	}
	// slika za Docker zadaje izdanje s oznakom commita
	version = "0.0.70-alfa (abc1234)"
	if got := izdanjePrograma(); got != "0.0.70-alfa" {
		t.Errorf("izdanje s oznakom commita = %q, želim 0.0.70-alfa", got)
	}
	if got := imeIzdanja(izdanjePrograma()); got != "0.0.70-alfa" {
		t.Errorf("ime kopije = %q, želim 0.0.70-alfa", got)
	}
}

func TestOstaviNajnovijeBezMape(t *testing.T) {
	if err := ostaviNajnovije(filepath.Join(t.TempDir(), "nema"), imeKopijeBaze, ""); err == nil {
		t.Error("čišćenje nepostojeće mape prošlo je")
	}
}

// Uz glavnu bazu kopira se i baza sadržaja, pod svojim imenom: izdanje koje
// PDF-ove i slike preseli u datoteke ostavlja je takvu da prethodno izdanje
// u njoj ne nalazi ništa. Kopije jedne baze ne broje se u tri najnovije
// druge, a svježa kopija glavne baze (Postavina) ne preskače bazu sadržaja.
func TestKopijaBazeSadrzaja(t *testing.T) {
	baza := bazaZaKopiju(t)
	mapa := filepath.Dir(baza)
	upisiBazuSWalom(t, putSadrzaja(baza), 7)
	sada := time.Date(2026, 11, 27, 6, 0, 0, 0, time.UTC)
	// Postava je glavnu bazu kopirala prije minutu
	if err := os.MkdirAll(filepath.Join(mapa, mapaKopija), 0o700); err != nil {
		t.Fatal(err)
	}
	postavina := filepath.Join(mapa, mapaKopija, "gocop-20261127-055900-0.0.69-alfa.db")
	if err := os.WriteFile(postavina, []byte("baza"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(postavina, sada.Add(-time.Minute), sada.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	kopije, err := kopijaPrijeNadogradnje(baza, "0.0.70-alfa", sada)
	if err != nil || len(kopije) != 1 || filepath.Base(kopije[0]) != "sadrzaj-20261127-060000-nepoznato.db" {
		t.Fatalf("kopije %q, %v", kopije, err)
	}
	provjeriJednuDatoteku(t, kopije[0], 7)
	if n := len(kopijeBaze(t, baza)); n != 1 {
		t.Errorf("kopija glavne baze %d, želim samo Postavinu", n)
	}

	// baza sadržaja koja se ne da kopirati zaustavlja pokretanje, a izdanje
	// se ne pamti
	losa := bazaZaKopiju(t)
	if err := os.WriteFile(putSadrzaja(losa), []byte("popis"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(putSadrzaja(losa)+"-wal", 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := kopijaPrijeNadogradnje(losa, "0.0.70-alfa", sada); err == nil || !strings.Contains(err.Error(), "nije spremljena") {
		t.Errorf("greška kopije sadržaja: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(losa), izdanjeBazeDatoteka)); err == nil {
		t.Error("izdanje je zapamćeno iako kopije sadržaja nema")
	}
	if _, err := kopirajAkoPostoji(filepath.Join(losa, "ispod-datoteke"), imeKopijeSadrzaja, "", "0.0.70-alfa", sada); err == nil {
		t.Error("baza ispod datoteke prošla je")
	}
	if kopija, err := kopirajAkoPostoji(filepath.Join(filepath.Dir(losa), "nema.db"), imeKopijeSadrzaja, "", "0.0.70-alfa", sada); err != nil || kopija != "" {
		t.Errorf("baza koje nema: %q %v", kopija, err)
	}
}

// Kad se baza sadržaja ne da kopirati, ponovljeni pokušaji pokretanja (i
// poslije deset minuta) ne smiju istisnuti starije dobre kopije glavne baze.
// Tek kad obje nove kopije uspiju, brišu se najstarije iznad granice od tri.
func TestNeuspjelaKopijaSadrzajaNeBriseStareKopije(t *testing.T) {
	baza := bazaZaKopiju(t)
	dir := filepath.Dir(baza)
	mapa := filepath.Join(dir, mapaKopija)
	if err := os.MkdirAll(mapa, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, izdanjeBazeDatoteka), []byte("0.0.93-alfa\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sada := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)

	stareGlavne := []string{
		"gocop-20261201-080000-0.0.90-alfa.db",
		"gocop-20261205-080000-0.0.91-alfa.db",
		"gocop-20261210-080000-0.0.92-alfa.db",
	}
	stareSadrzaja := []string{
		"sadrzaj-20261201-080000-0.0.90-alfa.db",
		"sadrzaj-20261205-080000-0.0.91-alfa.db",
		"sadrzaj-20261210-080000-0.0.92-alfa.db",
	}
	for i, ime := range stareGlavne {
		put := filepath.Join(mapa, ime)
		kad := sada.AddDate(0, 0, i-20)
		if err := os.WriteFile(put, []byte("stara glavna"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(put, kad, kad); err != nil {
			t.Fatal(err)
		}
	}
	for i, ime := range stareSadrzaja {
		put := filepath.Join(mapa, ime)
		kad := sada.AddDate(0, 0, i-20)
		if err := os.WriteFile(put, []byte("stari sadrzaj"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(put, kad, kad); err != nil {
			t.Fatal(err)
		}
	}

	// Baza sadržaja se ne da kopirati (WAL je mapa).
	if err := os.WriteFile(putSadrzaja(baza), []byte("popis"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(putSadrzaja(baza)+"-wal", 0o700); err != nil {
		t.Fatal(err)
	}

	// Četiri neuspjela pokušaja, svaki poslije više od deset minuta.
	for i := range 4 {
		tPok := sada.Add(time.Duration(i*15) * time.Minute)
		if _, err := kopijaPrijeNadogradnje(baza, "0.0.94-alfa", tPok); err == nil {
			t.Fatalf("pokušaj %d morao je pasti", i+1)
		}
	}
	// Nijedna stara dobra kopija glavne ni baze sadržaja ne smije nestati,
	// niti se smiju gomilati kopije iz neuspjelih pokušaja.
	for _, ime := range append(append([]string(nil), stareGlavne...), stareSadrzaja...) {
		if _, err := os.Stat(filepath.Join(mapa, ime)); err != nil {
			t.Errorf("nestala postojeća dobra kopija %s: %v", ime, err)
		}
	}
	if k := kopijeBaze(t, baza); len(k) != len(stareGlavne) {
		t.Errorf("nakon neuspjelih pokušaja ostalo %d kopija glavne (%v), želim %d", len(k), k, len(stareGlavne))
	}

	// Kad se kvar baze sadržaja otkloni, obje se kopiraju i ostaju po tri
	// najnovije (dvije stare dobre + jedna nova za svaku bazu).
	if err := os.Remove(putSadrzaja(baza) + "-wal"); err != nil {
		t.Fatal(err)
	}
	tUspjeh := sada.Add(2 * time.Hour)
	kopije, err := kopijaPrijeNadogradnje(baza, "0.0.94-alfa", tUspjeh)
	if err != nil || len(kopije) != 2 {
		t.Fatalf("uspješna nadogradnja: kopije=%v err=%v", kopije, err)
	}
	if k := kopijeBaze(t, baza); len(k) != cuvajKopija {
		t.Errorf("kopije glavne nakon uspjeha: %v", k)
	}
	for _, ime := range stareGlavne[1:] {
		if _, err := os.Stat(filepath.Join(mapa, ime)); err != nil {
			t.Errorf("prethodna dobra kopija %s nestala: %v", ime, err)
		}
	}
	if _, err := os.Stat(filepath.Join(mapa, stareGlavne[0])); err == nil {
		t.Errorf("najstarija kopija %s trebala je biti obrisana", stareGlavne[0])
	}
	for _, ime := range stareSadrzaja[1:] {
		if _, err := os.Stat(filepath.Join(mapa, ime)); err != nil {
			t.Errorf("prethodna dobra kopija sadržaja %s nestala: %v", ime, err)
		}
	}
	if _, err := os.Stat(filepath.Join(mapa, stareSadrzaja[0])); err == nil {
		t.Errorf("najstarija kopija sadržaja %s trebala je biti obrisana", stareSadrzaja[0])
	}

	// Ne kopira se nijedna kad izdanje ostaje isto: postojeće ostaju.
	if kopije, err := kopijaPrijeNadogradnje(baza, "0.0.94-alfa", tUspjeh.Add(time.Hour)); err != nil || len(kopije) != 0 {
		t.Errorf("isto izdanje: kopije=%v err=%v", kopije, err)
	}

	// Kvar pri čišćenju starih kopija poslije spremanja samo se zapiše u dnevnik.
	dnevnik := zapisDnevnika(t)
	putovi := zavrsiKopije(filepath.Join(t.TempDir(), "nema"), []novaKopija{{ime: imeKopijeBaze, put: "kopija.db"}})
	if len(putovi) != 1 || putovi[0] != "kopija.db" {
		t.Errorf("zavrsiKopije: %v", putovi)
	}
	if !strings.Contains(dnevnik.String(), "Čišćenje starijih kopija baze") {
		t.Errorf("kvar čišćenja nije zapisan u dnevnik: %q", dnevnik.String())
	}
}

// Kad upis oznake izdanja ne uspije, nova kopija se briše, a stare ostaju.
func TestNeuspjelaOznakaIzdanjaNeOstavljaKopiju(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("mapa samo za čitanje ovdje ne sprječava upis")
	}
	dirSamoCitanje := t.TempDir()
	bazaRO := filepath.Join(dirSamoCitanje, "gocop.db")
	if err := os.WriteFile(bazaRO, []byte("baza"), 0o600); err != nil {
		t.Fatal(err)
	}
	mapaRO := filepath.Join(dirSamoCitanje, mapaKopija)
	if err := os.MkdirAll(mapaRO, 0o700); err != nil {
		t.Fatal(err)
	}
	staraRO := filepath.Join(mapaRO, "gocop-20261201-080000-0.0.90-alfa.db")
	if err := os.WriteFile(staraRO, []byte("stara"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dirSamoCitanje, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dirSamoCitanje, 0o700); err != nil {
			t.Error(err)
		}
	})
	if _, err := kopijaPrijeNadogradnje(bazaRO, "0.0.95-alfa", time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)); err == nil {
		t.Error("upis oznake izdanja u mapu samo za čitanje morao je pasti")
	}
	if k := kopijeBaze(t, bazaRO); len(k) != 1 || k[0] != staraRO {
		t.Errorf("nakon kvara oznake ostale kopije: %v, želim samo %s", k, staraRO)
	}
}
