package javnivodostaji

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func spisakSektora(postaje []Postaja) string {
	var redom []string
	for _, x := range postaje {
		redom = append(redom, x.Naziv+":"+strconv.Itoa(x.Sektor))
	}
	return strings.Join(redom, ",")
}

// Kad se popis sektora ne da pročitati, nepotpun popis (bez sektora) vraća se
// i pamti samo nekoliko minuta, a ne do sutra; kad sektori prorade, popis se
// dopuni i pamti 24 sata.
func TestUvoznikPostajeNepotpunPopisKratkoPamcenje(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sektoriRade atomic.Bool
		u := NoviUvoznik(&probnoSpremiste{}, nil)
		p := podmetni(u, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == putPopisa {
				_, _ = w.Write([]byte(popisHV))
				return
			}
			if !sektoriRade.Load() {
				http.Error(w, "nedostupno", http.StatusServiceUnavailable)
				return
			}
			hvStranice(w, r)
		})

		ctx := context.Background()
		prvi := u.Postaje(ctx)
		if len(prvi) != 4 || prvi[0].Sektor != 0 {
			t.Fatalf("prvi nepotpun popis: %+v", prvi)
		}
		pozivaNakonPrvog := len(p.zahtjevi())

		// Unutar nekoliko minuta popis se vraća iz memorije, bez poziva poslužitelju.
		time.Sleep(2 * time.Minute)
		drugi := u.Postaje(ctx)
		if len(drugi) != 4 || len(p.zahtjevi()) != pozivaNakonPrvog {
			t.Fatalf("unutar kratkog roka ne smije ponovno zvati: len=%d zahtjeva %d (bilo %d)", len(drugi), len(p.zahtjevi()), pozivaNakonPrvog)
		}

		// Nakon isteka kratkog roka (6 min) ponovno čita; sektori sad rade.
		sektoriRade.Store(true)
		time.Sleep(4 * time.Minute)
		treci := u.Postaje(ctx)
		if got := spisakSektora(treci); got != "Donje Primjerovo:2,Gornje Primjerovo:1,Srednje Primjerovo:0,Zadnje Primjerovo:0" {
			t.Fatalf("nakon oporavka sektora: %s", got)
		}
		if len(p.zahtjevi()) == pozivaNakonPrvog {
			t.Fatal("nakon kratkog roka morao je ponovno pozvati poslužitelj")
		}

		// Potpun popis pamti se 24 sata.
		pozivaPotpun := len(p.zahtjevi())
		time.Sleep(12 * time.Hour)
		if got := spisakSektora(u.Postaje(ctx)); got != "Donje Primjerovo:2,Gornje Primjerovo:1,Srednje Primjerovo:0,Zadnje Primjerovo:0" {
			t.Fatalf("potpun popis unutar dana: %s", got)
		}
		if len(p.zahtjevi()) != pozivaPotpun {
			t.Fatalf("potpun popis ne smije zvati unutar 24 h: zahtjeva %d (bilo %d)", len(p.zahtjevi()), pozivaPotpun)
		}
	})
}

// Kad već postoji raniji potpun popis, a pri osvježavanju sektori (ili cijeli
// popis) zakažu, vraća se raniji potpun popis i pokušava ponovno nakon
// nekoliko minuta.
func TestUvoznikPostajeCuvaRanijiPotpunPopis(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var stanje atomic.Int32 // 0 = sve radi, 1 = sektori ne rade, 2 = sve ne radi
		u := NoviUvoznik(&probnoSpremiste{}, nil)
		p := podmetni(u, func(w http.ResponseWriter, r *http.Request) {
			if stanje.Load() == 2 {
				http.Error(w, "kvar", http.StatusBadGateway)
				return
			}
			if r.URL.Path == putPopisa {
				_, _ = w.Write([]byte(popisHV))
				return
			}
			if stanje.Load() == 1 {
				http.Error(w, "sektori pali", http.StatusServiceUnavailable)
				return
			}
			hvStranice(w, r)
		})

		ctx := context.Background()
		const potpun = "Donje Primjerovo:2,Gornje Primjerovo:1,Srednje Primjerovo:0,Zadnje Primjerovo:0"
		if got := spisakSektora(u.Postaje(ctx)); got != potpun {
			t.Fatalf("početni potpun popis: %s", got)
		}

		// Nakon 25 sati osvježavanje ne dobije sektore: vraća raniji potpun popis.
		stanje.Store(1)
		time.Sleep(25 * time.Hour)
		if got := spisakSektora(u.Postaje(ctx)); got != potpun {
			t.Fatalf("umjesto nepotpunog mora vratiti raniji potpun popis: %s", got)
		}
		poziva := len(p.zahtjevi())

		// Unutar nekoliko minuta ne zove ponovno.
		time.Sleep(2 * time.Minute)
		if got := spisakSektora(u.Postaje(ctx)); got != potpun || len(p.zahtjevi()) != poziva {
			t.Fatalf("unutar kratkog roka nakon neuspjeha sektora: %s zahtjeva %d (bilo %d)", got, len(p.zahtjevi()), poziva)
		}

		// Nakon 6 minuta ponovno pokuša; sad ne radi ni popis postaja — i dalje vraća raniji potpun.
		stanje.Store(2)
		time.Sleep(4 * time.Minute)
		if got := spisakSektora(u.Postaje(ctx)); got != potpun {
			t.Fatalf("pri padu popisa mora vratiti raniji potpun popis: %s", got)
		}
		if len(p.zahtjevi()) == poziva {
			t.Fatal("nakon kratkog roka morao je ponovno pokušati osvježiti")
		}

		// Kad se stranica oporavi (nakon još 6 minuta), ponovno osvježi i pamti 24 h.
		stanje.Store(0)
		time.Sleep(6 * time.Minute)
		if got := spisakSektora(u.Postaje(ctx)); got != potpun {
			t.Fatalf("nakon oporavka: %s", got)
		}
		pozivaOporavak := len(p.zahtjevi())
		time.Sleep(10 * time.Hour)
		if len(u.Postaje(ctx)) != 4 || len(p.zahtjevi()) != pozivaOporavak {
			t.Fatal("nakon oporavka potpun popis mora ostati zapamćen 24 h")
		}
	})
}

// Dva istodobna zahtjeva na Uvoznik.Postaje ne smiju zvati javnu stranicu
// dvaput, ni kad sektori rade ni kad sektori zakažu.
func TestUvoznikPostajeIstodobniZahtjevi(t *testing.T) {
	for _, slucaj := range []struct {
		ime         string
		sektoriRade bool
		zeliSektor  int
	}{
		{"potpun popis", true, 2},
		{"bez sektora", false, 0},
	} {
		t.Run(slucaj.ime, func(t *testing.T) {
			u := NoviUvoznik(&probnoSpremiste{}, nil)
			krenuo := make(chan struct{})
			pusti := make(chan struct{})
			var jednom sync.Once
			var brojPopisa atomic.Int32

			podmetni(u, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == putPopisa {
					brojPopisa.Add(1)
					jednom.Do(func() {
						close(krenuo)
						<-pusti
					})
					_, _ = w.Write([]byte(popisHV))
					return
				}
				if !slucaj.sektoriRade {
					http.Error(w, "nedostupno", http.StatusServiceUnavailable)
					return
				}
				hvStranice(w, r)
			})

			var wg sync.WaitGroup
			rez := make([][]Postaja, 2)
			wg.Add(1)
			go func() {
				defer wg.Done()
				rez[0] = u.Postaje(context.Background())
			}()
			<-krenuo
			wg.Add(1)
			go func() {
				defer wg.Done()
				rez[1] = u.Postaje(context.Background())
			}()
			time.Sleep(20 * time.Millisecond)
			close(pusti)
			wg.Wait()

			if brojPopisa.Load() != 1 {
				t.Errorf("popis je zatražen %d puta, želim 1", brojPopisa.Load())
			}
			for i, r := range rez {
				if len(r) != 4 || r[0].Sektor != slucaj.zeliSektor {
					t.Errorf("zahtjev %d: len=%d prvi sektor=%d (želim %d)", i, len(r), r[0].Sektor, slucaj.zeliSektor)
				}
			}
		})
	}
}

// Kad stranica ne odgovara, zahtjev koji je čekao na red ne čeka još jednom
// puni rok, nego odmah vrati prazno. Sljedeći zahtjev pokušava iznova.
func TestUvoznikPostajeNeCekajuJedanZaDrugim(t *testing.T) {
	u := NoviUvoznik(&probnoSpremiste{}, nil)
	krenuo, pusti := make(chan struct{}), make(chan struct{})
	var jednom sync.Once
	p := podmetni(u, func(w http.ResponseWriter, _ *http.Request) {
		jednom.Do(func() {
			close(krenuo)
			<-pusti
		})
		http.Error(w, "kvar", http.StatusBadGateway)
	})
	jedan := func() {
		if popis := u.Postaje(context.Background()); popis != nil {
			t.Errorf("popis = %+v", popis)
		}
	}
	var wg sync.WaitGroup
	wg.Go(jedan)
	<-krenuo
	wg.Go(jedan)
	wg.Go(jedan)
	time.Sleep(50 * time.Millisecond) // oba čekaju na prvi
	close(pusti)
	wg.Wait()
	zajedno := len(p.zahtjevi())

	jedan()
	if sam := len(p.zahtjevi()) - zajedno; sam == 0 || zajedno != sam {
		t.Errorf("tri istodobna zahtjeva zvala su stranicu %d puta, a jedan sam %d", zajedno, sam)
	}
}
