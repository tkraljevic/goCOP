package repository

import (
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Brisanje nacrta s nemogućim vremenom vodočuvarova upisa ne kaže što je
// vidjelo, pa nacrt s drukčijim tekstom ostaje. Osobe su izmišljene: vodočuvar
// Ivo Ivić, rukovoditeljica Ana Anić.

// vremenaPrijeUpisa su vremena od kojih je noviji svaki vodočuvarov upis
var vremenaPrijeUpisa = map[string]time.Time{
	"prije godine 0": time.Date(0, time.January, 1, 0, 0, 0, 0, time.FixedZone("", 2*3600)),
	"godina 0":       time.Date(0, time.June, 1, 0, 0, 0, 0, time.UTC),
	"nulto vrijeme":  {},
}

// nacrtIBrisanje su nacrt Ive Ivića i kasnije brisanje istog lista, s
// drukčijim tekstom i zadanim vremenom upisa
func nacrtIBrisanje(t *testing.T, upisano time.Time) (nacrt, brisanje ledger.Version) {
	t.Helper()
	kad := time.Date(2026, time.October, 14, 9, 0, 0, 0, time.UTC)
	verzija := func(opis string, napisano, nastala time.Time, n int) ledger.Version {
		l := listIve(opis)
		l.ID, l.NapisanoAt = models.IDListaVodocuvara(ivoIvic, danIve), &napisano
		v := verzijaZa(t, EntityVodocuvarski, l.ID, oznakaU(nastala, n), l)
		v.Channel, v.CreatedAt = listChannel(l), nastala
		return v
	}
	return verzija("tekst koji brisanje nije vidjelo", kad, kad, 1),
		spomenikOd(verzija("obrisan tekst", upisano, kad.Add(time.Hour), 2))
}

// bezLista provjerava da na računalima nema lista Ive, ni nakon obnove
func bezLista(t *testing.T, kada string, racunala ...*cvor) {
	t.Helper()
	for _, c := range racunala {
		if l := listoviIve(t, c); len(l) != 0 {
			t.Errorf("%s, %s: obrisan nacrt je na popisu: %+v", kada, c.ime, l)
		}
		_, err := ReplaySurface(ctxRaz, c.db, c.rec)
		nuzno(t, err)
		if l := listoviIve(t, c); len(l) != 0 {
			t.Errorf("%s, %s nakon obnove: obrisan nacrt je na popisu: %+v", kada, c.ime, l)
		}
	}
}

// Nacrt i brisanje stignu na dva računala obrnutim redom. Oba pokazuju isti
// nacrt, i nakon obnove i nakon sažimanja povijesti. Kad ga netko ponovno
// obriše, nestaje svugdje, i na računalu koje ima samo prvi nacrt i na novom,
// i ne vraća se kad se stare verzije pošalju ponovno.
func TestDrukcijiNacrtOstajePaSeBrisePonovno(t *testing.T) {
	for ime, upisano := range vremenaPrijeUpisa {
		for _, sazeto := range []bool{false, true} {
			t.Run(ime+map[bool]string{true: ", sažeto"}[sazeto], func(t *testing.T) {
				nacrt, brisanje := nacrtIBrisanje(t, upisano)
				a, b, stari, novi := noviCvor(t, "posluzitelj"), noviCvor(t, "laptop"), noviCvor(t, "ured"), noviCvor(t, "novi")
				for _, v := range []ledger.Version{nacrt, brisanje} {
					nuzno(t, primiPaket(t, a, v))
				}
				for _, v := range []ledger.Version{brisanje, nacrt} {
					nuzno(t, primiPaket(t, b, v))
				}
				nuzno(t, primiPaket(t, stari, nacrt))
				provjeri := func(kada string) {
					t.Helper()
					if l := isteKnjige(t, a, b); l.Opis != "tekst koji brisanje nije vidjelo" || l.Od != "07:00" {
						t.Fatalf("%s: na popisu je %+v", kada, l)
					}
				}
				provjeri("nakon primanja")
				for _, c := range []*cvor{a, b} {
					_, err := ReplaySurface(ctxRaz, c.db, c.rec)
					nuzno(t, err)
				}
				provjeri("nakon obnove")
				if sazeto {
					_, err := SazmiKnjigu(ctxRaz, a.db, a.rec, time.Now().Add(time.Hour))
					nuzno(t, err)
					provjeri("nakon sažimanja")
				}

				nuzno(t, NewVodocuvarRepository(b.db, b.rec).Delete(ctxRaz, nacrt.EntityID))
				for range 2 {
					posalji(t, b, a)
					posalji(t, a, stari)
					posalji(t, stari, a)
					posalji(t, a, b)
				}
				posalji(t, a, novi)
				bezLista(t, "nakon ponovnog brisanja", a, b, stari, novi)
				for _, c := range []*cvor{a, b, stari, novi} {
					nuzno(t, primiPaket(t, c, nacrt, brisanje))
				}
				bezLista(t, "kad stare verzije stignu ponovno", a, b, stari, novi)
			})
		}
	}
}

// Nacrt, brisanje koje ga nije vidjelo i ponovno brisanje daju isti ishod
// kojim god redom stignu
func TestPonovnoBrisanjeSviRedoslijedi(t *testing.T) {
	for ime, upisano := range vremenaPrijeUpisa {
		nacrt, brisanje := nacrtIBrisanje(t, upisano)
		c := noviCvor(t, "izvor")
		nuzno(t, primiPaket(t, c, nacrt, brisanje))
		nuzno(t, NewVodocuvarRepository(c.db, c.rec).Delete(ctxRaz, nacrt.EntityID))
		verzije, err := c.rec.History(ctxRaz, EntityVodocuvarski, nacrt.EntityID)
		nuzno(t, err)
		if len(verzije) != 3 {
			t.Fatalf("%s: verzija %d, očekivane 3", ime, len(verzije))
		}
		for _, red := range sviRedoslijedi(len(verzije)) {
			primatelj := noviCvor(t, "ured")
			for _, i := range red {
				nuzno(t, primiPaket(t, primatelj, verzije[i]))
			}
			bezLista(t, ime, primatelj)
		}
	}
}

// Koje nacrte miče brisanje po godini vodočuvarova upisa koju nosi: do godine
// 1 samo jednake, od običnih vremena one koji nisu noviji, a od godine 9999
// sve.
func TestBrisanjePoGodiniUpisa(t *testing.T) {
	kad := time.Date(2026, time.October, 14, 9, 0, 0, 0, time.UTC)
	godina := func(g int) time.Time { return time.Date(g, time.June, 1, 0, 0, 0, 0, time.UTC) }
	type slucaj struct {
		ime         string
		upisano     time.Time
		isti, drugi bool // miče li nacrt s istim i s drukčijim tekstom
	}
	slucajevi := []slucaj{
		{"2025.", godina(2025), false, false},
		{"2027.", godina(2027), true, true},
		{"9999.", godina(9999), true, true},
		{"10000.", godina(10000), true, true},
	}
	for ime, v := range vremenaPrijeUpisa {
		slucajevi = append(slucajevi, slucaj{ime, v, true, false})
	}
	for _, s := range slucajevi {
		for opis, treba := range map[string]bool{"isti tekst": s.isti, "drukčiji tekst": s.drugi} {
			w := verzijaLista{arhivirana: true, list: models.VodocuvarskiList{Opis: "isti tekst", NapisanoAt: &s.upisano}}
			v := verzijaLista{list: models.VodocuvarskiList{Opis: opis, NapisanoAt: &kad}}
			if got := pokriva(w, v); got != treba {
				t.Errorf("%s, %s: brisanje miče nacrt %v, očekivano %v", s.ime, opis, got, treba)
			}
		}
	}
}
