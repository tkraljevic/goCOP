package repository

import (
	"testing"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Brisanje nacrta i bilješka s drugog čvora (Odluke (8. 10. 2026.),
// pitanje 7): bilješke rukovoditelja iz druge verzije ne gube se, a
// brisanje nacrta odnosi ono što je čvor koji briše znao. Kad je drugi
// čvor na kopiju istog nacrta upisao bilješku, ostaje bilješka, ali ne i
// vodočuvarov tekst koji je brisanje odnijelo. Osobe su izmišljene:
// vodočuvar Ivo Ivić, rukovoditeljica Ana Anić.

// Ivo napiše nacrt na poslužitelju i on stigne na laptop. Ana na laptopu
// upiše bilješku, a Ivo na poslužitelju nacrt obriše. Nakon razmjene oba
// čvora pokazuju nacrt s Aninom bilješkom, bez Ivina teksta i stanja
// zadataka; zadatak ostaje na listu, otvoren.
func TestObrisanNacrtNeVracaTekstSBiljeskom(t *testing.T) {
	a, b := noviCvor(t, "posluzitelj"), noviCvor(t, "laptop")
	nacrt := nacrtIve(t, a, "tekst koji Ivo briše", time.Date(2026, time.October, 14, 9, 0, 0, 0, models.Zagreb))
	posalji(t, a, b)
	kopija := jedanListIve(t, b)
	kopija.Upisi = append(kopija.Upisi, upisAne("pojačati noćnu ophodnju", time.Date(2026, time.October, 14, 10, 0, 0, 0, models.Zagreb)))
	nuzno(t, NewVodocuvarRepository(b.db, b.rec).Save(ctxRaz, &kopija))
	nuzno(t, NewVodocuvarRepository(a.db, a.rec).Delete(ctxRaz, nacrt.ID))

	l := isteKnjige(t, a, b)
	if l.Opis != "" || l.Zapazanja != "" || l.NapisanoAt != nil || len(l.Upisi) != 1 || !imaUpis(l, "pojačati noćnu ophodnju") {
		t.Errorf("obrisan tekst vratio se uz bilješku: %+v", l)
	}
	if len(l.Zadaci) != 1 || l.Zadaci[0].Status != models.ZadatakOtvoren || l.Zadaci[0].Obavljeno != "" || l.Broj != 41 {
		t.Errorf("zadatak i broj lista nakon brisanja teksta: %+v, broj %d", l.Zadaci, l.Broj)
	}
	if _, err := ReplaySurface(ctxRaz, b.db, b.rec); err != nil {
		t.Fatal(err)
	}
	if l := jedanListIve(t, b); l.Opis != "" || !imaUpis(l, "pojačati noćnu ophodnju") {
		t.Errorf("nakon obnove površine: %+v", l)
	}
}

// Što brisanje nacrta odnosi s verzije koju nije pokrilo: samo nacrt s
// vodočuvarovim tekstom koji nije noviji od brisanja gubi tekst i ono što je
// brisanje imalo; predan list, nacrt bez vodočuvarova upisa i noviji tekst
// ostaju kakvi jesu. Kad dva brisanja zajedno znaju sve, od verzije ne
// ostaje ništa.
func TestOstatakNakonBrisanja(t *testing.T) {
	rano, kasno := time.Date(2026, time.October, 14, 8, 0, 0, 0, models.Zagreb), time.Date(2026, time.October, 14, 9, 0, 0, 0, models.Zagreb)
	prva, druga := upisAne("prva", rano), upisAne("druga", kasno)
	prijava := models.PrijavaNaListu{ID: "p1"}
	nacrt := func(n *time.Time, upisi ...models.UpisRukovoditelja) verzijaLista {
		return verzijaLista{list: models.VodocuvarskiList{Opis: "tekst", NapisanoAt: n, Upisi: upisi, Prijave: []models.PrijavaNaListu{prijava}}}
	}
	brisanje := func(n *time.Time, upisi ...models.UpisRukovoditelja) verzijaLista {
		v := nacrt(n, upisi...)
		v.arhivirana = true
		return v
	}
	predan := nacrt(&rano, prva)
	predan.list.PredanoAt = &kasno
	for _, s := range []struct {
		ime  string
		w, v verzijaLista
		zna  bool
	}{
		{"brisanje istog teksta", brisanje(&rano), nacrt(&rano, prva), true},
		{"noviji tekst", brisanje(&rano), nacrt(&kasno, prva), false},
		{"nacrt bez vodočuvarova upisa", brisanje(&rano), nacrt(nil, prva), false},
		{"verzija koja nije brisanje", nacrt(&kasno), nacrt(&rano, prva), false},
		{"predan list", brisanje(&kasno), predan, false},
	} {
		if got := brisanjeZnaTekst(s.w, s.v); got != s.zna {
			t.Errorf("%s: %v", s.ime, got)
		}
	}

	v, ostaje := ostatakNakonBrisanja([]verzijaLista{nacrt(&rano, prva, druga), brisanje(&rano, prva)}, 0)
	if !ostaje || v.list.Opis != "" || len(v.list.Upisi) != 1 || v.list.Upisi[0].Tekst != "druga" || len(v.list.Prijave) != 0 {
		t.Errorf("ostatak nakon jednog brisanja: %+v", v.list)
	}
	if _, ostaje := ostatakNakonBrisanja([]verzijaLista{nacrt(&rano, prva, druga), brisanje(&rano, prva), brisanje(&rano, druga)}, 0); ostaje {
		t.Error("dva brisanja koja zajedno znaju sve ne ostavljaju ništa")
	}
	if v, ostaje := ostatakNakonBrisanja([]verzijaLista{nacrt(nil), nacrt(&kasno)}, 0); !ostaje || v.list.Opis != "tekst" {
		t.Errorf("verzija bez brisanja: %+v", v.list)
	}
}

// Brisanje nacrta koje nosi nemoguće vrijeme vodočuvarova upisa (godina 0
// ili nulto vrijeme) miče nacrt čiji tekst i samo ima, bez obzira kojim
// redom verzije stignu. Drukčiji tekst ostaje, a od nacrta s kasnijom
// bilješkom ostaje samo bilješka. Ispravna vremena, brisanje bez
// vodočuvarova upisa te predani i potvrđeni listovi rade kao dosad.
func TestBrisanjeNacrtaSNeispravnimVremenom(t *testing.T) {
	t1 := time.Date(2026, time.October, 14, 9, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, time.October, 14, 10, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, time.October, 14, 11, 0, 0, 0, time.UTC)
	godinaNula := time.Date(0, time.January, 1, 0, 0, 0, 0, time.UTC)
	nulto := time.Time{}
	id := models.IDListaVodocuvara(ivoIvic, danIve)

	verzija := func(l *models.VodocuvarskiList, kad time.Time, n int, arhivirana bool) ledger.Version {
		t.Helper()
		l.ID = id
		v := verzijaZa(t, EntityVodocuvarski, id, oznakaU(kad, n), l)
		v.Archived = arhivirana
		v.Channel = listChannel(l)
		v.CreatedAt = kad
		return v
	}
	nacrt := func(opis string, napisano *time.Time) *models.VodocuvarskiList {
		l := listIve(opis)
		l.NapisanoAt = napisano
		return l
	}
	primijeniRedom := func(t *testing.T, skup []ledger.Version, red []int) []models.VodocuvarskiList {
		t.Helper()
		c := noviCvor(t, "ured")
		for _, i := range red {
			nuzno(t, primiPaket(t, c, skup[i]))
		}
		return listoviIve(t, c)
	}

	t.Run("godina 0 miče nacrt u svim redoslijedima", func(t *testing.T) {
		skup := []ledger.Version{
			verzija(nacrt("obrisan nacrt", &t1), t1, 1, false),
			verzija(nacrt("obrisan nacrt", &godinaNula), t2, 2, true),
		}
		for _, red := range sviRedoslijedi(len(skup)) {
			if listovi := primijeniRedom(t, skup, red); len(listovi) != 0 {
				t.Errorf("red %v: obrisan nacrt ostao na popisu: %+v", red, listovi)
			}
		}
	})

	t.Run("nulto vrijeme miče nacrt u svim redoslijedima", func(t *testing.T) {
		skup := []ledger.Version{
			verzija(nacrt("obrisan nacrt", &t1), t1, 1, false),
			verzija(nacrt("obrisan nacrt", &nulto), t2, 2, true),
		}
		for _, red := range sviRedoslijedi(len(skup)) {
			if listovi := primijeniRedom(t, skup, red); len(listovi) != 0 {
				t.Errorf("red %v: obrisan nacrt s nultim vremenom ostao: %+v", red, listovi)
			}
		}
	})

	t.Run("tri verzije u svih šest redoslijeda daju isti list", func(t *testing.T) {
		skup := []ledger.Version{
			verzija(nacrt("stari nacrt", &t1), t1, 1, false),
			verzija(nacrt("stari nacrt", &godinaNula), t2, 2, true),
			verzija(nacrt("novi nacrt", &t3), t3, 3, false),
		}
		for _, red := range sviRedoslijedi(len(skup)) {
			listovi := primijeniRedom(t, skup, red)
			if len(listovi) != 1 || listovi[0].Opis != "novi nacrt" {
				t.Errorf("red %v: očekivan novi nacrt, dobiveno %+v", red, listovi)
			}
		}
		obrisanaDva := []ledger.Version{
			verzija(nacrt("prvi nacrt", &t1), t1, 1, false),
			verzija(nacrt("drugi nacrt", &t2), t2, 2, false),
			verzija(nacrt("drugi nacrt", &godinaNula), t3, 3, true),
		}
		for _, red := range sviRedoslijedi(len(obrisanaDva)) {
			if listovi := primijeniRedom(t, obrisanaDva, red); len(listovi) != 0 {
				t.Errorf("dva nacrta i brisanje s godinom 0, red %v: %+v", red, listovi)
			}
		}
	})

	t.Run("ispravna vremena i brisanje bez upisa ostaju kao dosad", func(t *testing.T) {
		// Starije ispravno brisanje (t1) ne briše noviji nacrt (t3)
		skup := []ledger.Version{
			verzija(nacrt("noviji tekst", &t3), t1, 1, false),
			verzija(nacrt("stari tekst", &t1), t2, 2, true),
		}
		for _, red := range sviRedoslijedi(len(skup)) {
			listovi := primijeniRedom(t, skup, red)
			if len(listovi) != 1 || listovi[0].Opis != "noviji tekst" {
				t.Errorf("ispravna vremena, red %v: %+v", red, listovi)
			}
		}
		// Brisanje nacrta bez vodočuvarova upisa (NapisanoAt == nil) ne smije
		// pokriti nacrt koji ima vodočuvarov upis
		bezUpisa := []ledger.Version{
			verzija(nacrt("ivin nacrt", &t1), t1, 1, false),
			verzija(nacrt("", nil), t2, 2, true),
		}
		for _, red := range sviRedoslijedi(len(bezUpisa)) {
			listovi := primijeniRedom(t, bezUpisa, red)
			if len(listovi) != 1 || listovi[0].Opis != "ivin nacrt" {
				t.Errorf("brisanje bez upisa, red %v: %+v", red, listovi)
			}
		}
	})

	t.Run("predan i potvrđen list nikad ne nestaju", func(t *testing.T) {
		predan := nacrt("predan list", &t1)
		predan.PredanoAt = &t1
		skupPredan := []ledger.Version{
			verzija(predan, t1, 1, false),
			verzija(nacrt("brisanje nacrta", &godinaNula), t2, 2, true),
		}
		for _, red := range sviRedoslijedi(len(skupPredan)) {
			listovi := primijeniRedom(t, skupPredan, red)
			if len(listovi) != 1 || !listovi[0].Predan() {
				t.Errorf("predan list nestao u redu %v: %+v", red, listovi)
			}
		}

		potvrden := nacrt("potvrđen list", &t1)
		potvrden.PredanoAt = &t1
		potvrden.PotvrdioID, potvrden.Potvrdio, potvrden.PotvrdenoAt = anaAnic, "Ana Anić", &t2
		skupPotvrden := []ledger.Version{
			verzija(nacrt("stari nacrt", &t1), t1, 1, false),
			verzija(potvrden, t2, 2, false),
			verzija(nacrt("brisanje nacrta", &godinaNula), t3, 3, true),
		}
		for _, red := range sviRedoslijedi(len(skupPotvrden)) {
			listovi := primijeniRedom(t, skupPotvrden, red)
			if len(listovi) != 1 || !listovi[0].Potvrden() || listovi[0].Opis != "potvrđen list" {
				t.Errorf("potvrđen list nestao u redu %v: %+v", red, listovi)
			}
		}
	})

	t.Run("noviji tekst koji brisanje nije vidjelo ostaje", func(t *testing.T) {
		skup := []ledger.Version{
			verzija(nacrt("stari tekst", &t1), t1, 1, false),
			verzija(nacrt("noviji tekst s drugog računala", &t2), t2, 2, false),
			verzija(nacrt("stari tekst", &godinaNula), t3, 3, true),
		}
		for _, red := range sviRedoslijedi(len(skup)) {
			listovi := primijeniRedom(t, skup, red)
			if len(listovi) != 1 || listovi[0].Opis != "noviji tekst s drugog računala" {
				t.Errorf("red %v: %+v", red, listovi)
			}
		}
	})

	t.Run("od nacrta s bilješkom ostaje samo bilješka", func(t *testing.T) {
		sBiljeskom := nacrt("obrisan tekst", &t1)
		sBiljeskom.Upisi = []models.UpisRukovoditelja{{UserID: anaAnic, Ime: "Ana Anić", Tekst: "pregledati ustavu", Kad: t2}}
		skup := []ledger.Version{
			verzija(nacrt("obrisan tekst", &t1), t1, 1, false),
			verzija(sBiljeskom, t2, 2, false),
			verzija(nacrt("obrisan tekst", &godinaNula), t3, 3, true),
		}
		for _, red := range sviRedoslijedi(len(skup)) {
			listovi := primijeniRedom(t, skup, red)
			if len(listovi) != 1 || listovi[0].Opis != "" || len(listovi[0].Upisi) != 1 {
				t.Errorf("red %v: %+v", red, listovi)
			}
		}
	})

	t.Run("zadatak ili radno vrijeme koje brisanje nije vidjelo čuva nacrt", func(t *testing.T) {
		sa := func(napisano *time.Time, od, status string) *models.VodocuvarskiList {
			l := nacrt("tekst", napisano)
			l.Od, l.Zadaci = od, []models.ZadatakNaListu{{ID: "z1", Tekst: "zatvoriti ustavu", Status: status}}
			return l
		}
		for ime, noviji := range map[string]*models.VodocuvarskiList{
			"zadatak":       sa(&t2, "08:00", models.ZadatakObavljen),
			"radno vrijeme": sa(&t2, "05:00", models.ZadatakOtvoren),
		} {
			skup := []ledger.Version{
				verzija(sa(&t1, "08:00", models.ZadatakOtvoren), t1, 1, false),
				verzija(noviji, t2, 2, false),
				verzija(sa(&godinaNula, "08:00", models.ZadatakOtvoren), t3, 3, true),
			}
			for _, red := range sviRedoslijedi(len(skup)) {
				listovi := primijeniRedom(t, skup, red)
				if len(listovi) != 1 || listovi[0].Od != noviji.Od || listovi[0].Zadaci[0].Status != noviji.Zadaci[0].Status {
					t.Errorf("%s, red %v: %+v", ime, red, listovi)
				}
			}
		}
	})

	t.Run("fotografija koju brisanje nema čuva nacrt", func(t *testing.T) {
		w := verzijaLista{arhivirana: true, list: *nacrt("tekst", &godinaNula)}
		v := verzijaLista{list: *nacrt("tekst", &t1)}
		if !tekstNijeNoviji(v, w) {
			t.Error("isti tekst mora biti obrisan")
		}
		v.list.Prilozi = []models.PrilogLista{{ID: "f1"}}
		if tekstNijeNoviji(v, w) {
			t.Error("nacrt s fotografijom koju brisanje nema ne smije nestati")
		}
		if w.arhivirana = false; tekstNijeNoviji(verzijaLista{list: *nacrt("tekst", &t1)}, w) {
			t.Error("po tekstu se ravna samo brisanje")
		}
	})
}
