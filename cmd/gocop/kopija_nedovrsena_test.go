package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/config"
	"gocop/internal/db"
	"gocop/internal/sadrzaj"
)

var errPunDisk = errors.New("na disku nema mjesta")

// naKopiranju mijenja kopiranje: kopiranje po redu koji odgovara broju
// (0 = baza, 1 = WAL) prepiše pola datoteke, pa radi sto
func naKopiranju(t *testing.T, broj int, sto func() error) {
	t.Helper()
	t.Cleanup(func() { prepisi = io.Copy })
	red := 0
	prepisi = func(u io.Writer, iz io.Reader) (int64, error) {
		red++
		if red != broj+1 {
			return io.Copy(u, iz)
		}
		n, err := io.CopyN(u, iz, 2000)
		if err != nil {
			t.Errorf("datoteka je prekratka za prekid na pola: %v", err)
		}
		return n, sto()
	}
}

func imenaU(t *testing.T, mapa string) []string {
	t.Helper()
	stavke, err := os.ReadDir(mapa)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range stavke {
		out = append(out, s.Name())
	}
	return out
}

// Kopija koja stane na pola, na bazi ili na WAL-u, zbog punog diska ili jer je
// program ugašen, ne smije ostati kao kopija: sljedeće pokretanje, i odmah
// zatim, radi novu i potpunu, a ranija kopija prethodnog izdanja se ne dira.
func TestNedovrsenaKopijaSeNeRacuna(t *testing.T) {
	const ranija = "gocop-20261110-060000-0.0.68-alfa.db"
	for ime, broj := range map[string]int{"na bazi": 0, "na WAL-u": 1} {
		for nacin, ostaci := range map[string]bool{"pun disk": false, "gašenje": true} {
			t.Run(nacin+" "+ime, func(t *testing.T) {
				baza := filepath.Join(t.TempDir(), "gocop.db")
				upisiBazuSWalom(t, baza, 50)
				mapa := filepath.Join(filepath.Dir(baza), mapaKopija)
				if err := os.Mkdir(mapa, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(mapa, ranija), []byte("ranija kopija"), 0o600); err != nil {
					t.Fatal(err)
				}
				stara := time.Now().AddDate(0, 0, -7)
				if err := os.Chtimes(filepath.Join(mapa, ranija), stara, stara); err != nil {
					t.Fatal(err)
				}

				sada := time.Now()
				func() {
					defer func() {
						_ = recover() // ugašen program ne stigne počistiti za sobom
					}()
					naKopiranju(t, broj, func() error {
						if ostaci {
							panic("ugašeno")
						}
						return errPunDisk
					})
					if _, err := kopijaPrijeNadogradnje(baza, "0.0.94-alfa", sada); !errors.Is(err, errPunDisk) {
						t.Errorf("greška: %v", err)
					}
				}()
				prepisi = io.Copy
				if k := kopijeBaze(t, baza); len(k) != 1 || filepath.Base(k[0]) != ranija {
					t.Errorf("nedovršena kopija izgleda kao dobra: %q", k)
				}
				if imena := imenaU(t, mapa); (len(imena) > 1) != ostaci {
					t.Errorf("u mapi kopija: %q", imena)
				}

				kopije, err := kopijaPrijeNadogradnje(baza, "0.0.94-alfa", sada.Add(time.Minute))
				if err != nil || len(kopije) != 1 {
					t.Fatalf("drugo pokretanje: %q %v", kopije, err)
				}
				provjeriJednuDatoteku(t, kopije[0], 50)
				if imena := imenaU(t, mapa); !slices.Equal(imena, []string{ranija, filepath.Base(kopije[0])}) {
					t.Errorf("poslije uspjele kopije u mapi je %q", imena)
				}
			})
		}
	}
}

// Nepotpune kopije od ranijih izdanja: uz jednu je WAL ostao pod privremenim
// imenom, a uz drugu od njega nema traga. Ni jedna nije svježa kopija. Prva
// se briše. Druga ostaje, jer se iz nje same ne vidi da nije potpuna.
func TestNepotpunaKopijaRanijegIzdanja(t *testing.T) {
	for ime, c := range map[string]struct {
		ostatak string
		ostaje  bool
	}{"WAL pod privremenim imenom": {".dio", false}, "bez WAL-a": {"", true}} {
		t.Run(ime, func(t *testing.T) {
			baza := filepath.Join(t.TempDir(), "gocop.db")
			upisiBazuSWalom(t, baza, 50)
			mapa := filepath.Join(filepath.Dir(baza), mapaKopija)
			if err := os.Mkdir(mapa, 0o700); err != nil {
				t.Fatal(err)
			}
			sada := time.Now()
			nepotpuna := filepath.Join(mapa, "gocop-"+sada.Add(-time.Minute).Format("20060102-150405")+"-0.0.92-alfa.db")
			if err := kopirajDatoteku(baza, nepotpuna); err != nil {
				t.Fatal(err)
			}
			if c.ostatak != "" {
				if err := os.WriteFile(nepotpuna+"-wal"+c.ostatak, []byte("pola WAL-a"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			kopija, err := kopirajBazu(baza, imeKopijeBaze, "0.0.92-alfa", "0.0.94-alfa", sada)
			if err != nil || kopija == "" {
				t.Fatalf("nepotpuna kopija računa se kao svježa: %q %v", kopija, err)
			}
			provjeriJednuDatoteku(t, kopija, 50)
			if _, err := os.Stat(nepotpuna); (err == nil) != c.ostaje {
				t.Errorf("nepotpuna kopija: %v", err)
			}
			if imena := strings.Join(imenaU(t, mapa), " "); strings.Contains(imena, ".dio") {
				t.Errorf("ostaci: %s", imena)
			}
			// nova je potpuna, pa se treća ne radi
			if kopija, err := kopirajBazu(baza, imeKopijeBaze, "0.0.92-alfa", "0.0.94-alfa", sada.Add(time.Minute)); err != nil || kopija != "" {
				t.Errorf("uz potpunu svježu kopiju radi se nova: %q %v", kopija, err)
			}
		})
	}
}

// ostaviWAL zatvori spremište kao da se program srušio: baza sadržaja ostaje
// s WAL-om u kojem su zadnji upisi
func ostaviWAL(t *testing.T, sp *sadrzaj.Spremiste) {
	t.Helper()
	for _, nastavak := range []string{"", "-wal"} {
		if err := kopirajDatoteku(sp.Put()+nastavak, sp.Put()+nastavak+".s"); err != nil {
			t.Fatal(err)
		}
	}
	if st, err := os.Stat(sp.Put() + "-wal"); err != nil || st.Size() == 0 {
		t.Fatalf("baza sadržaja nema WAL sa zapisima: %v", err)
	}
	if err := sp.Zatvori(); err != nil {
		t.Fatal(err)
	}
	for _, nastavak := range []string{"", "-wal"} {
		if err := os.Rename(sp.Put()+nastavak+".s", sp.Put()+nastavak); err != nil {
			t.Fatal(err)
		}
	}
}

// nadogradjenaMapa je mapa u kojoj je bazu zadnje otvorilo izdanje 0.0.94, pa
// je novo 0.0.95 kopiralo uredno zatvorene baze, upisalo sliku i palo
func nadogradjenaMapa(t *testing.T) (cfg config.Config, kopije []string) {
	t.Helper()
	staro := version
	t.Cleanup(func() { version, prepisi = staro, io.Copy })
	cfg = config.Default()
	cfg.DB = mapa0039(t)
	otvori := func(slika string) *sadrzaj.Spremiste {
		sp, err := sadrzaj.Otvori(putSadrzaja(cfg.DB))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sp.Upisi(context.Background(), "image/jpeg", []byte(slika), ""); err != nil {
			t.Fatal(err)
		}
		return sp
	}
	if err := otvori("izmišljena slika").Zatvori(); err != nil {
		t.Fatal(err)
	}
	mapa := filepath.Dir(cfg.DB)
	if err := os.WriteFile(filepath.Join(mapa, izdanjeBazeDatoteka), []byte("0.0.94-alfa\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pokreniIzdanje(cfg, "0.0.95-alfa"); err != nil {
		t.Fatal(err)
	}
	kopije = imenaU(t, filepath.Join(mapa, mapaKopija))
	if len(kopije) != 2 {
		t.Fatalf("poslije novog izdanja u mapi kopija je %q", kopije)
	}
	ostaviWAL(t, otvori("druga izmišljena slika"))
	return cfg, kopije
}

// pokreniIzdanje prolazi provjere pokretanja, s kopijom baze, kao zadano izdanje
func pokreniIzdanje(cfg config.Config, izdanje string) error {
	version = izdanje
	return provjeriPokretanje(cfg, filepath.Join(filepath.Dir(cfg.DB), config.FileName), false)
}

// Kad se poslije nadogradnje odmah vrati prethodno izdanje, ono kreće i na
// punom disku: kopija od prije minutu je potpuna, iako je baza poslije nje
// dobila WAL.
func TestVracenoIzdanjeNePraviDruguKopiju(t *testing.T) {
	dnevnikTesta(t)
	cfg, kopije := nadogradjenaMapa(t)
	prepisi = func(io.Writer, io.Reader) (int64, error) { return 0, errPunDisk }
	if err := pokreniIzdanje(cfg, "0.0.94-alfa"); err != nil {
		t.Errorf("vraćeno izdanje ne kreće: %v", err)
	}
	if imena := imenaU(t, filepath.Join(filepath.Dir(cfg.DB), mapaKopija)); !slices.Equal(imena, kopije) {
		t.Errorf("u mapi kopija je %q, želim samo prve dvije %q", imena, kopije)
	}
}

// Kad poslije nadogradnje odmah krene treće izdanje, kopija od prije minutu
// nema ono što je u baze upisalo drugo, pa se obje baze kopiraju opet.
func TestTreceIzdanjePraviSvojuKopiju(t *testing.T) {
	dnevnikTesta(t)
	cfg, kopije := nadogradjenaMapa(t)
	if err := pokreniIzdanje(cfg, "0.0.96-alfa"); err != nil {
		t.Fatal(err)
	}
	mapa := filepath.Join(filepath.Dir(cfg.DB), mapaKopija)
	nove := slices.DeleteFunc(imenaU(t, mapa), func(ime string) bool { return slices.Contains(kopije, ime) })
	if len(nove) != 2 || !strings.HasPrefix(nove[0], "gocop-") || !strings.HasPrefix(nove[1], "sadrzaj-") {
		t.Fatalf("prije trećeg izdanja kopirano je %q", nove)
	}
	for _, ime := range nove {
		if !strings.HasSuffix(ime, "-0.0.95-alfa.db") {
			t.Errorf("kopija %s nema u imenu izdanje koje je bazu zadnje otvorilo", ime)
		}
	}
	if n := slikaU(t, filepath.Join(mapa, nove[1])); n != 2 {
		t.Errorf("u kopiji baze sadržaja slika je %d, želim 2", n)
	}
}

// slikaU je broj zapisa u kopiji baze sadržaja
func slikaU(t *testing.T, kopija string) (n int) {
	t.Helper()
	veza, err := sql.Open("sqlite", db.SamoZaCitanje(kopija))
	if err != nil {
		t.Fatal(err)
	}
	defer veza.Close()
	if err := veza.QueryRow(`SELECT count(*) FROM sadrzaj`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Svježa kopija vrijedi kad je u njezinu imenu izdanje koje je bazu zadnje
// otvorilo ili ono koje sad kreće; ime je isto od programa, Postave i
// instalacije.
func TestSvjezaKopijaPremaIzdanju(t *testing.T) {
	for ime, c := range map[string]struct {
		kopija, staro, novo string
		vrijedi             bool
	}{
		"Postava prije nadogradnje":  {"gocop-20261224-060000-0.0.93-alfa.db", "0.0.93-alfa", "0.0.94-alfa", true},
		"vraćeno izdanje":            {"gocop-20261224-060000-0.0.93-alfa.db", "0.0.94-alfa", "0.0.93-alfa", true},
		"treće izdanje":              {"gocop-20261224-060000-0.0.93-alfa.db", "0.0.94-alfa", "0.0.95-alfa", false},
		"sličan broj":                {"gocop-20261224-060000-0.0.9.db", "0.0.93", "0.0.94", false},
		"oznaka s više crtica":       {"gocop-20261224-060000-0.0.93-alfa-2.db", "0.0.93-alfa-2", "0.0.94-alfa", true},
		"znakovi kojih u imenu nema": {"gocop-20261224-060000-0.0.93proba.db", "0.0.93+proba", "0.0.94-alfa", true},
		"zadnje izdanje se ne zna":   {"gocop-20261224-060000-0.0.93-alfa.db", "", "0.0.95-alfa", true},
		"kopija nepoznatog izdanja":  {"gocop-20261224-060000-nepoznato.db", "0.0.94-alfa", "0.0.95-alfa", false},
		"ime bez izdanja":            {"gocop-rucna.db", "0.0.94-alfa", "0.0.95-alfa", false},
	} {
		if v := odgovara(izdanjeKopije(filepath.Join("kopije", c.kopija), imeKopijeBaze), c.staro, c.novo); v != c.vrijedi {
			t.Errorf("%s: %v, želim %v", ime, v, c.vrijedi)
		}
	}
}

// Program pokrenut dvaput: drugo pokretanje obriše kopiju koju prvo još slaže
// i napravi svoju. Prvo tada javlja grešku, a ne kopiju koje nema, i za njim ne
// ostaje prazna datoteka s imenom kopije.
func TestKopijaUzDvaPokretanja(t *testing.T) {
	for ime, sWALom := range map[string]bool{"baza s WAL-om": true, "baza bez WAL-a": false} {
		t.Run(ime, func(t *testing.T) {
			baza := filepath.Join(t.TempDir(), "gocop.db")
			upisiBazuSWalom(t, baza, 50)
			if !sWALom {
				if err := spojiWAL(baza); err != nil {
					t.Fatal(err)
				}
			}
			var druge []string
			sada := time.Now()
			naKopiranju(t, 0, func() error {
				prepisi = io.Copy
				var err error
				if druge, err = kopijaPrijeNadogradnje(baza, "0.0.94-alfa", sada.Add(time.Second)); err != nil || len(druge) != 1 {
					t.Errorf("drugo pokretanje: %q %v", druge, err)
				}
				return nil
			})
			if kopije, err := kopijaPrijeNadogradnje(baza, "0.0.94-alfa", sada); !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "možda je program pokrenut dvaput") || len(kopije) != 0 {
				t.Errorf("prvo pokretanje: %q %v", kopije, err)
			}
			if imena := imenaU(t, filepath.Join(filepath.Dir(baza), mapaKopija)); len(imena) != 1 || imena[0] != filepath.Base(druge[0]) {
				t.Fatalf("u mapi kopija je %q, želim samo %q", imena, druge)
			}
			provjeriJednuDatoteku(t, druge[0], 50)
		})
	}
}

// Dva pokretanja u istoj sekundi: drugo je stiglo do pola svoje kopije kad
// prvo završi kopiranje. Prvo tu polovicu ne smije uzeti za svoju, a kopija
// drugoga na kraju je cijela.
func TestKopijaUzDvaPokretanjaUIstojSekundi(t *testing.T) {
	for ime, sWALom := range map[string]bool{"baza s WAL-om": true, "baza bez WAL-a": false} {
		t.Run(ime, func(t *testing.T) {
			baza := filepath.Join(t.TempDir(), "gocop.db")
			upisiBazuSWalom(t, baza, 50)
			if !sWALom {
				if err := spojiWAL(baza); err != nil {
					t.Fatal(err)
				}
			}
			sada := time.Now()
			drugoNaPola, prvoGotovo, drugoGotovo := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var druge []string
			var errDrugo error
			t.Cleanup(func() { prepisi = io.Copy })
			prepisi = func(u io.Writer, iz io.Reader) (int64, error) { // prvo pokretanje kopira bazu
				prepisi = func(u io.Writer, iz io.Reader) (int64, error) { // drugo kopira bazu
					prepisi = io.Copy
					pola, err := io.CopyN(u, iz, 2000)
					close(drugoNaPola)
					<-prvoGotovo
					ostatak, errOstatka := io.Copy(u, iz)
					return pola + ostatak, errors.Join(err, errOstatka)
				}
				go func() {
					defer close(drugoGotovo)
					druge, errDrugo = kopijaPrijeNadogradnje(baza, "0.0.94-alfa", sada)
				}()
				<-drugoNaPola
				return io.Copy(u, iz)
			}
			kopije, err := kopijaPrijeNadogradnje(baza, "0.0.94-alfa", sada)
			if !errors.Is(err, os.ErrNotExist) || len(kopije) != 0 || len(kopijeBaze(t, baza)) != 0 {
				t.Errorf("prvo pokretanje: %q %v, u mapi %q", kopije, err, kopijeBaze(t, baza))
			}
			close(prvoGotovo)
			<-drugoGotovo
			if errDrugo != nil || len(druge) != 1 {
				t.Fatalf("drugo pokretanje: %q %v", druge, errDrugo)
			}
			provjeriJednuDatoteku(t, druge[0], 50)
			if imena := imenaU(t, filepath.Join(filepath.Dir(baza), mapaKopija)); len(imena) != 1 {
				t.Errorf("u mapi kopija je %q", imena)
			}
		})
	}
}

// Ostaci se prepoznaju u svim oblicima: od programa, od njegovih ranijih
// izdanja, od Postave i od instalacije. Gotove kopije i kopije druge baze ostaju.
func TestOstaciKopijaSvihOblika(t *testing.T) {
	mapa := t.TempDir()
	const kopija = "gocop-20261224-060000-0.0.93-alfa.db"
	ostaju := []string{kopija, kopija + "-shm", kopija + "-wal", "sadrzaj-20261224-060000-0.0.93-alfa.db.dio"}
	const ranija = "gocop-20261223-060000-0.0.92-alfa.db"
	for _, ime := range append([]string{ranija + ".dio", ranija + ".dio-wal", ranija + "-wal.dio", ranija + ".IZMISLJENO.dio", ranija + ".IZMISLJENO.dio-wal"}, ostaju...) {
		if err := os.WriteFile(filepath.Join(mapa, ime), []byte("izmišljeno"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	makniOstatke(mapa, imeKopijeBaze)
	if imena := imenaU(t, mapa); !slices.Equal(imena, ostaju) {
		t.Errorf("ostalo je %q, želim %q", imena, ostaju)
	}
}

// Nepotpuna kopija koja se ne da obrisati (npr. drži je antivirus) ostaje, a s
// njom i ostatak WAL-a po kojem se vidi da nije potpuna. Dotad ne vrijedi kao
// svježa kopija, ni kad baza nema WAL, i ne istiskuje nijednu od tri dobre.
// Čim se da obrisati, sljedeće kopiranje makne oboje. Datoteku koja se ne da
// obrisati glumi mapa koja nije prazna.
func TestNepotpunaKopijaKojaSeNeDaObrisati(t *testing.T) {
	dnevnik := dnevnikTesta(t)
	baza := bazaZaKopiju(t)
	if err := os.Remove(baza + "-wal"); err != nil {
		t.Fatal(err)
	}
	mapa, sada := filepath.Join(filepath.Dir(baza), mapaKopija), time.Now()
	const nepotpuna = "gocop-20261224-055900-0.0.92-alfa.db"
	drzi := filepath.Join(mapa, nepotpuna, "drzi")
	if err := errors.Join(os.MkdirAll(drzi, 0o700), os.WriteFile(filepath.Join(mapa, nepotpuna+"-wal.dio"), []byte("pola WAL-a"), 0o600)); err != nil {
		t.Fatal(err)
	}
	dobre := []string{"gocop-20261201-060000-0.0.89-alfa.db", "gocop-20261202-060000-0.0.90-alfa.db", "gocop-20261203-060000-0.0.91-alfa.db"}
	for i, ime := range dobre {
		put, kad := filepath.Join(mapa, ime), sada.AddDate(0, 0, i-20)
		if err := errors.Join(os.WriteFile(put, []byte("dobra kopija"), 0o600), os.Chtimes(put, kad, kad)); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(filepath.Join(filepath.Dir(baza), izdanjeBazeDatoteka), []byte("0.0.92-alfa\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	kopije, err := kopijaPrijeNadogradnje(baza, "0.0.94-alfa", sada)
	if err != nil || len(kopije) != 1 {
		t.Fatalf("nepotpuna kopija vrijedi kao svježa: %q %v", kopije, err)
	}
	nova := kopije[0]
	zelim := []string{dobre[1], dobre[2], nepotpuna, nepotpuna + "-wal.dio", filepath.Base(nova)}
	slices.Sort(zelim)
	if imena := imenaU(t, mapa); !slices.Equal(imena, zelim) {
		t.Errorf("dok se nepotpuna ne da obrisati u mapi je %q, želim %q", imena, zelim)
	}
	if pise := dnevnik.String(); !strings.Contains(pise, "ne da se obrisati, pa se ne računa kao kopija") || strings.Contains(pise, "Obrisan je ostatak") {
		t.Errorf("dnevnik: %s", pise)
	}

	if err := os.Remove(drzi); err != nil {
		t.Fatal(err)
	}
	if kopija, err := kopirajBazu(baza, imeKopijeBaze, "0.0.92-alfa", "0.0.94-alfa", sada.Add(time.Minute)); err != nil || kopija != "" {
		t.Errorf("uz dobru svježu kopiju radi se nova: %q %v", kopija, err)
	}
	zelim = slices.DeleteFunc(zelim, func(ime string) bool { return strings.HasPrefix(ime, nepotpuna) })
	if imena := imenaU(t, mapa); !slices.Equal(imena, zelim) {
		t.Errorf("poslije sljedećeg kopiranja u mapi je %q, želim %q", imena, zelim)
	}
}

// Kopija koje više nema ne nastaje kao prazna baza kad joj treba upisati WAL
func TestSpojiWALBezKopije(t *testing.T) {
	put := filepath.Join(t.TempDir(), "gocop.db"+nastavakRadne)
	if err := os.WriteFile(put+"-wal", []byte("ostatak"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := spojiWAL(put); err == nil {
		t.Error("spajanje kopije koje nema prošlo je")
	}
	if _, err := os.Stat(put); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("nastala je prazna kopija: %v", err)
	}
}

// WAL koji je ostao uz kopiju dobiva ime prije baze: kad se WAL ne da
// preimenovati, baze pod imenom kopije nema, jer bez njega nije potpuna.
func TestKopijaDobivaImePoslijeWALa(t *testing.T) {
	put := filepath.Join(t.TempDir(), "gocop-kopija.db")
	radna := put + nastavakRadne
	for _, nastavak := range []string{"", "-wal"} {
		if err := os.WriteFile(radna+nastavak, []byte("izmišljeno"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(put+"-wal", "puna"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := dajIme(radna, put); err == nil {
		t.Error("kopija bez svojeg WAL-a prošla je")
	}
	if _, err := os.Stat(put); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("baza bez WAL-a dobila je ime kopije: %v", err)
	}
	if err := os.RemoveAll(put + "-wal"); err != nil {
		t.Fatal(err)
	}
	if err := dajIme(radna, put); err != nil {
		t.Error(err)
	}
	if imena := imenaU(t, filepath.Dir(put)); !slices.Equal(imena, []string{"gocop-kopija.db", "gocop-kopija.db-wal"}) {
		t.Errorf("u mapi kopija je %q", imena)
	}
}

// WAL koji postoji, a ne da se ni pogledati, zaustavlja kopiju: preskočiti se
// smije samo onaj kojeg nema.
func TestKopijaUzWALKojiSeNeDaPogledati(t *testing.T) {
	baza := bazaZaKopiju(t)
	if err := os.Remove(baza + "-wal"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(baza+"-wal", baza+"-wal"); err != nil {
		t.Skipf("poveznica se ovdje ne da napraviti: %v", err)
	}
	if kopija, err := kopirajBazu(baza, imeKopijeBaze, "0.0.93-alfa", "0.0.94-alfa", time.Now()); err == nil {
		t.Errorf("kopija bez WAL-a koji se ne da pogledati prošla je: %q", kopija)
	}
	if imena := imenaU(t, filepath.Join(filepath.Dir(baza), mapaKopija)); len(imena) != 0 {
		t.Errorf("u mapi kopija je ostalo %q", imena)
	}
}

// Kopija nastala dok je sat računala bio naprijed ne računa se kao svježa kad
// se sat ispravi, inače se do tog datuma baza ne bi kopirala ni prije jedne
// nadogradnje. Razlika do minute se dopušta.
func TestKopijaIzBuducnostiNijeSvjeza(t *testing.T) {
	sada := time.Now()
	for unaprijed, nova := range map[time.Duration]bool{
		60 * 24 * time.Hour: true, 2 * time.Minute: true, 30 * time.Second: false, -9 * time.Minute: false, -11 * time.Minute: true,
	} {
		baza := bazaZaKopiju(t)
		mapa := filepath.Join(filepath.Dir(baza), mapaKopija)
		if err := os.Mkdir(mapa, 0o700); err != nil {
			t.Fatal(err)
		}
		ranija := filepath.Join(mapa, "gocop-20270301-080000-0.0.93-alfa.db")
		if err := os.WriteFile(ranija, []byte("ranija kopija"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(ranija, sada.Add(unaprijed), sada.Add(unaprijed)); err != nil {
			t.Fatal(err)
		}
		if kopija, err := kopirajBazu(baza, imeKopijeBaze, "0.0.93-alfa", "0.0.94-alfa", sada); err != nil || (kopija != "") != nova {
			t.Errorf("uz kopiju s datumom %s od sada: nova kopija %q, %v", unaprijed, kopija, err)
		}
	}
}

// Kopija koju je program upravo napravio ostaje i kad sve ranije nose datum u
// budućnosti; od njih ostaju dvije najnovije.
func TestNovaKopijaOstajeUzKopijeIzBuducnosti(t *testing.T) {
	sada := time.Now()
	for ranijih := range 6 {
		baza := bazaZaKopiju(t)
		mapa := filepath.Join(filepath.Dir(baza), mapaKopija)
		if err := os.Mkdir(mapa, 0o700); err != nil {
			t.Fatal(err)
		}
		var ostaju []string
		for i := range ranijih {
			ime := fmt.Sprintf("gocop-2027030%d-080000-0.0.80-alfa.db", i+1)
			kad := sada.AddDate(0, 2, i)
			if err := errors.Join(os.WriteFile(filepath.Join(mapa, ime), []byte("ranija kopija"), 0o600), os.Chtimes(filepath.Join(mapa, ime), kad, kad)); err != nil {
				t.Fatal(err)
			}
			if i >= ranijih-2 {
				ostaju = append(ostaju, ime)
			}
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(baza), izdanjeBazeDatoteka), []byte("0.0.93-alfa\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		kopije, err := kopijaPrijeNadogradnje(baza, "0.0.94-alfa", sada)
		if err != nil || len(kopije) != 1 {
			t.Fatalf("uz %d ranijih: kopije %q, %v", ranijih, kopije, err)
		}
		kopija := kopije[0]
		ostaju = append(ostaju, filepath.Base(kopija))
		slices.Sort(ostaju)
		var imena []string
		for _, put := range kopijeBaze(t, baza) {
			imena = append(imena, filepath.Base(put))
		}
		if !slices.Equal(imena, ostaju) {
			t.Errorf("uz %d ranijih u mapi je %q, želim %q", ranijih, imena, ostaju)
		}
	}
}

// Potpuna kopija od Postave ima WAL uz sebe ili ga baza nije ni imala
func TestPotpunaKopijaOdPostave(t *testing.T) {
	mapa := t.TempDir()
	baza, kopija := filepath.Join(mapa, "gocop.db"), filepath.Join(mapa, "kopija.db")
	upisiBazuSWalom(t, baza, 5)
	if err := kopirajSWalom(baza, kopija); err != nil {
		t.Fatal(err)
	}
	if !potpunaKopija(kopija, baza) {
		t.Error("kopija s WAL-om uz sebe nije potpuna")
	}
	if err := os.Remove(kopija + "-wal"); err != nil {
		t.Fatal(err)
	}
	if potpunaKopija(kopija, baza) {
		t.Error("kopija bez WAL-a koji baza ima je potpuna")
	}
	if err := os.Truncate(baza+"-wal", 0); err != nil {
		t.Fatal(err)
	}
	if !potpunaKopija(kopija, baza) {
		t.Error("baza s praznim WAL-om nema što kopirati uz sebe")
	}
	if uOblikuWAL(filepath.Join(mapa, "nema.db")) {
		t.Error("kopija koje nema je u obliku WAL")
	}
}

// Kad se dovršena kopija ne da preimenovati, greška zaustavlja pokretanje, a
// za kopijom ništa ne ostaje
func TestKopijaKojaSeNeDaPreimenovati(t *testing.T) {
	baza := bazaZaKopiju(t)
	put := filepath.Join(t.TempDir(), "gocop-kopija.db")
	if err := os.MkdirAll(filepath.Join(put, "puna"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := sloziKopiju(baza, put); err == nil {
		t.Error("kopija preko pune mape prošla je")
	}
	if imena := imenaU(t, filepath.Dir(put)); strings.Contains(strings.Join(imena, " "), ".dio") {
		t.Errorf("ostaci: %q", imena)
	}
}
