package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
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
					defer func() { _ = recover() }() // ugašen program ne stigne počistiti za sobom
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
			kopija, err := kopirajBazu(baza, imeKopijeBaze, "0.0.92-alfa", sada)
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
			if kopija, err := kopirajBazu(baza, imeKopijeBaze, "0.0.92-alfa", sada.Add(time.Minute)); err != nil || kopija != "" {
				t.Errorf("uz potpunu svježu kopiju radi se nova: %q %v", kopija, err)
			}
		})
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
