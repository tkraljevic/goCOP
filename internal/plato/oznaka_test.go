package plato

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// oznaci upisuje ručnu oznaku kvara letve u bazu čvora; do nula je otvorena.
func oznaci(t *testing.T, baza *sql.DB, id, sifra string, od, do time.Time) {
	t.Helper()
	var kraj any
	if !do.IsZero() {
		kraj = do.UTC()
	}
	if _, err := baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, 'izmišljen razlog', 'Ana Anić', 'aanic', '', '', ?, ?)`, id, sifra, od.UTC(), kraj, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
}

// Otvorena oznaka pokrije sve do zadnje točke, s vrijednošću prije oznake;
// automatski kvar pod njom otpada, a od onog koji je počeo prije nje ostaje
// dio prije nje. Zatvorena izvan prozora ne ulazi, a ona u prozoru ulazi i
// ne traje.
func TestSOznakama(t *testing.T) {
	tocke := niz(0, spoji([]float64{100, 101}, isto(150, 10))...)
	auto := []Kvar{{Vrsta: Zaglavljen, Od: sat(4), Do: sat(8)}, {Vrsta: Zaglavljen, Od: sat(0), Do: sat(3)}}
	if k := sOznakama(auto, nil, tocke, sat(20)); len(k) != 2 {
		t.Fatalf("bez oznaka %+v", k)
	}
	oznake := []Oznaka{
		{ID: "a", Od: sat(-30), Do: sat(-20)},
		{ID: "b", Od: sat(1), Do: sat(2)},
		{ID: "c", Od: sat(2)},
		{ID: "d", Od: sat(40), Do: sat(41)},
	}
	k := sOznakama(auto, oznake, tocke, sat(20))
	if len(k) != 3 || k[0].Oznaka != nil || !k[0].Do.Equal(sat(0)) || k[1].Oznaka == nil || k[1].Oznaka.ID != "b" || k[2].Oznaka == nil {
		t.Fatalf("s oznakama %+v", k)
	}
	if k[1].Traje || !k[1].Do.Equal(sat(2)) {
		t.Errorf("zatvorena %+v", k[1])
	}
	o := k[2]
	if !o.Traje || !o.Od.Equal(sat(2)) || !o.Do.Equal(sat(11)) || !o.ImaPrije || o.Prije != 101 || !o.BezPrognoze() || o.Oznaka.Mijenja {
		t.Errorf("otvorena %+v", o)
	}
	if kvarKojiTraje(k) != &k[2] {
		t.Error("kvar koji traje")
	}
	if kvarKojiTraje(k[:2]) != nil {
		t.Error("kvar koji traje bez ijednog koji traje")
	}
	// otvorena oznaka poslije zadnjeg očitanja: uređaj ništa ne javlja
	k = sOznakama(nil, []Oznaka{{Od: sat(30)}}, tocke, sat(40))
	if len(k) != 1 || !k[0].Od.Equal(sat(30)) || !k[0].Do.Equal(sat(30)) || !k[0].Traje || !k[0].ImaPrije || k[0].Prije != 150 {
		t.Errorf("bez očitanja pod oznakom %+v", k)
	}
	// bez točaka (elektrana javlja samo protok) otvorena oznaka traje do
	// kraj, a zatvorena ulazi kad je bila u zadnjih NajdaljeUnatrag
	k = sOznakama(nil, []Oznaka{{Od: sat(3)}, {Od: sat(1), Do: sat(2)}, {Od: sat(-2000), Do: sat(-1990)}}, nil, sat(9))
	if len(k) != 2 || !k[0].Do.Equal(sat(2)) || k[0].Traje || !k[1].Do.Equal(sat(9)) || k[1].ImaPrije {
		t.Errorf("bez točaka %+v", k)
	}
}

// Od automatskog kvara ostaje dio prije oznake, koji ne traje, i dio
// poslije zatvorene oznake od prvog punog sata, koji traje kao i prije i
// opisuje se od izvornog početka.
func TestIzvanOznaka(t *testing.T) {
	auto := Kvar{Vrsta: Zaglavljen, Od: sat(8), Do: sat(20), Traje: true, Cm: 150}
	zatvorena := Kvar{Od: sat(8), Do: sat(15).Add(37 * time.Minute)}
	d := izvanOznaka(auto, []Kvar{zatvorena})
	if len(d) != 1 || !d[0].Od.Equal(sat(16)) || !d[0].Do.Equal(sat(20)) || !d[0].Traje || !d[0].Pocetak().Equal(sat(8)) {
		t.Fatalf("poslije zatvorene %+v", d)
	}
	if got := Opis(d[0], func(s string) string { return s }); got != "mjerenje stoji na 150 cm od 20. 10. u 8 h, već 12 h" {
		t.Errorf("opis dijela poslije zatvorene oznake %q", got)
	}
	if UzimaOd(d[0]) != "od 20. 10. u 16 h" || UzimaOd(auto) != "" {
		t.Errorf("od kada prognoza uzima: %q, %q", UzimaOd(d[0]), UzimaOd(auto))
	}
	// obrezan dva puta: izvorni početak ostaje prvi, a dio prije prve oznake
	// prognoza je uzela, pa se ne kaže od kada kvar uzima
	if d := izvanOznaka(auto, []Kvar{{Od: sat(9), Do: sat(10)}, {Od: sat(12), Do: sat(13)}}); len(d) != 3 || !d[2].Pocetak().Equal(sat(8)) || !d[1].Pocetak().Equal(sat(8)) ||
		!d[2].DioPrijeOznake || UzimaOd(d[2]) != "" || d[0].DioPrijeOznake {
		t.Errorf("dva puta obrezan %+v", d)
	}
	auto = Kvar{Vrsta: Zaglavljen, Od: sat(10), Do: sat(20), Traje: true, BaremOd: true}
	otvorena := Kvar{Od: sat(12), Do: sat(20), Traje: true}
	if d := izvanOznaka(auto, []Kvar{otvorena}); len(d) != 1 || !d[0].Od.Equal(sat(10)) || !d[0].Do.Equal(sat(11)) || d[0].Traje {
		t.Errorf("prije otvorene %+v", d)
	}
	usred := Kvar{Od: sat(12), Do: sat(14)}
	if d := izvanOznaka(auto, []Kvar{usred, {Od: sat(30), Do: sat(31)}}); len(d) != 2 || !d[0].Do.Equal(sat(11)) || !d[1].Od.Equal(sat(15)) {
		t.Errorf("oznaka usred kvara %+v", d)
	}
}

// Kvar koji traje: ručna oznaka, i to najranija, ima prednost; zatim kvar
// čije sate prognoza ne uzima (zaglavljen s potvrdom susjeda unutar odskoka
// bez potvrde), inače zadnji.
func TestKvarKojiTraje(t *testing.T) {
	odskok := Kvar{Vrsta: Odskocio, Od: sat(4), Do: sat(13), Traje: true}
	zaglavljen := Kvar{Vrsta: Zaglavljen, Od: sat(4), Do: sat(13), Traje: true, Susjed: &Pomak{Letva: "gornji-brod", Cm: 360}}
	for _, kvarovi := range [][]Kvar{{odskok, zaglavljen}, {zaglavljen, odskok}} {
		if k := kvarKojiTraje(kvarovi); k == nil || k.Vrsta != Zaglavljen || !k.BezPrognoze() {
			t.Errorf("bez oznake %+v", k)
		}
	}
	drugi := odskok
	drugi.Od = sat(6)
	if k := kvarKojiTraje([]Kvar{odskok, drugi}); k == nil || !k.Od.Equal(sat(6)) {
		t.Errorf("bez potvrde susjeda zadnji %+v", k)
	}
	rana, kasna := Kvar{Od: sat(2), Traje: true, Oznaka: &Oznaka{ID: "a"}}, Kvar{Od: sat(3), Traje: true, Oznaka: &Oznaka{ID: "b"}}
	if k := kvarKojiTraje([]Kvar{rana, kasna, zaglavljen}); k == nil || k.Oznaka == nil || k.Oznaka.ID != "a" {
		t.Errorf("dvije oznake %+v", k)
	}
}

// Uređaj pod oznakom se opet mijenja kad zadnja očitanja imaju barem tri
// različite vrijednosti; ±1 cm šuma i promjene prije oznake se ne broje.
func TestOpetSeMijenja(t *testing.T) {
	for _, s := range []struct {
		ime  string
		cm   []float64
		od   int
		mijn bool
	}{
		{"stoji", isto(150, 12), 2, false},
		{"šum", spoji(isto(150, 8), []float64{151, 150, 151, 150}), 0, false},
		{"opet radi", spoji(isto(150, 8), []float64{152, 155, 158}), 2, true},
		{"šum s tri vrijednosti", spoji(isto(150, 8), []float64{149, 150, 151}), 2, false},
		{"mijenjao se prije", spoji([]float64{100, 120, 140}, isto(150, 9)), 3, false},
		{"dugo stoji pa krene", spoji(isto(150, 20), []float64{160, 170}), 0, true},
	} {
		if got := opetSeMijenja(niz(0, s.cm...), sat(s.od)); got != s.mijn {
			t.Errorf("%s: %v", s.ime, got)
		}
	}
}

// Promjena uređaja gleda se otkad je oznaka stavljena: uređaj koji se
// mijenjao prije stavljanja, a sad stoji, ne javlja da se opet mijenja.
func TestMijenjaOtkadJeStavljena(t *testing.T) {
	tocke := niz(0, 150, 152, 154, 156, 158, 158, 158)
	if k := kvarIzOznake(Oznaka{Od: sat(0)}, tocke, sat(6)); !k.Oznaka.Mijenja {
		t.Error("bez vremena stavljanja broji se od početka")
	}
	if k := kvarIzOznake(Oznaka{Od: sat(0), Stavljeno: sat(4).Add(20 * time.Minute)}, tocke, sat(6)); k.Oznaka.Mijenja {
		t.Error("promjena prije stavljanja oznake")
	}
}

// Napomena i okvir za oznaku: od kada (i do kada, ili samo sat kad je
// oznaka unutar jednog sata), uz „označio operater”.
func TestOpisOznake(t *testing.T) {
	ime := func(s string) string { return s }
	otvorena := kvarIzOznake(Oznaka{Od: sat(15)}, nil, sat(18))
	if got := Recenica(otvorena, ime); got != "Mjerni uređaj je u kvaru od 20. 10. u 15 h (označio operater)." {
		t.Errorf("otvorena %q", got)
	}
	zatvorena := kvarIzOznake(Oznaka{Od: sat(15), Do: sat(20)}, nil, sat(30))
	if got := Opis(zatvorena, ime); got != "mjerni uređaj je bio u kvaru od 20. 10. u 15 h do 20. 10. u 20 h (označio operater)" {
		t.Errorf("zatvorena %q", got)
	}
	for _, kraj := range []time.Time{sat(15), sat(15).Add(40 * time.Minute)} {
		jedan := kvarIzOznake(Oznaka{Od: sat(15), Do: kraj}, nil, sat(30))
		if got := Opis(jedan, ime); got != "mjerni uređaj je bio u kvaru samo 20. 10. u 15 h (označio operater)" {
			t.Errorf("jedan sat do %v: %q", kraj, got)
		}
	}
}

// Vrijednosti uređaja koje čekaju ručno očitanje (Odluke (19. 12. 2026.))
// prognoza ne uzima kao cijeli uređaj u kvaru, a napomena kaže zašto i od
// kada, za svako od tri stanja.
func TestOpisCekanjaRucnog(t *testing.T) {
	for _, s := range []struct {
		stanje models.StanjeCekanja
		zelim  string
	}{
		{models.NakonIspada, "Mjerni uređaj opet javlja od 20. 10. u 15 h, poslije ispada, a ispravak od prije ispada čeka potvrdu ručnim očitanjem."},
		{models.CekaDrugoRucno, "Od 20. 10. u 15 h razlika prema ručnom očitanju čeka potvrdu drugim ručnim očitanjem."},
		{models.RazlikaVecaOd150, "Od 20. 10. u 15 h ručno očitanje i mjerni uređaj razlikuju se za više od 150 cm."},
	} {
		k := Kvar{Od: sat(15), Do: sat(18), Traje: true, CekaRucno: s.stanje}
		if !k.CijeliUredjaj() || !k.BezPrognoze() {
			t.Errorf("%s: vrijednosti koje čekaju ručno očitanje prognoza ipak uzima", s.stanje)
		}
		if got := Recenica(k, func(s string) string { return s }); got != s.zelim {
			t.Errorf("%s: %q", s.stanje, got)
		}
	}
}

// Procjenitelj: oznaka se vidi u Kvarovima, u Stanju i prije nego što su
// svojstva naučena (Stanje i BezCekanja), na izuzetoj letvi, i odmah nakon
// Zaboravi; tuđa letva je ne vidi.
func TestProcjeniteljSOznakom(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	upisi(t, baza, "d", "IMPORT", 0, isto(150, 10)...)
	upisi(t, baza, "u", "IMPORT", 0, isto(50, 10)...)
	oznaci(t, baza, "o1", "donji-brod", sat(4), time.Time{})
	oznaci(t, baza, "o2", "ustava-brod", sat(5), time.Time{})
	p := Novi(baza, nil, nil, nil)
	p.sada = func() time.Time { return sat(9).Add(10 * time.Minute) }
	if k, err := p.Stanje(ctx, "gornji-brod"); err != nil || k != nil {
		t.Fatalf("bez oznake %+v %v", k, err)
	}
	k, err := p.Stanje(ctx, "donji-brod")
	if err != nil || k == nil || k.Oznaka == nil || k.Oznaka.ID != "o1" || !k.Do.Equal(sat(9)) {
		t.Fatalf("prije učenja %+v %v", k, err)
	}
	tocke, err := p.Ocitanja(ctx, "donji-brod", sat(0), sat(20))
	if err != nil {
		t.Fatal(err)
	}
	if k, err := (BezCekanja{P: p}).Kvarovi(ctx, "donji-brod", tocke); err != nil || len(k) != 1 || k[0].Oznaka == nil {
		t.Errorf("bez čekanja %+v %v", k, err)
	}
	if k, err := p.Kvarovi(ctx, "ustava-brod", nil); err != nil || len(k) != 1 || k[0].Oznaka.ID != "o2" {
		t.Errorf("izuzeta letva %+v %v", k, err)
	}
	if k, err := p.Kvarovi(ctx, "gornji-brod", nil); err != nil || k != nil {
		t.Errorf("tuđa letva %+v %v", k, err)
	}
	// učenje u pozadini čita bazu, pa se čeka da završi prije upisa
	for _, sifra := range []string{"gornji-brod", "donji-brod"} {
		for rok := time.Now().Add(5 * time.Second); ; {
			if _, ima := p.zapamcena(p.svojstva, sifra); ima || time.Now().After(rok) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	// zapamćeno stanje briše Zaboravi
	p.mu.Lock()
	p.stanja["donji-brod"] = zapamceno{kad: p.sada()}
	p.mu.Unlock()
	if _, err := baza.Exec(`UPDATE kvarovi_uredjaja SET do_ = ? WHERE id = 'o1'`, sat(8).UTC()); err != nil {
		t.Fatal(err)
	}
	p.Zaboravi("donji-brod")
	p.mu.Lock()
	_, ima := p.stanja["donji-brod"]
	p.mu.Unlock()
	if ima {
		t.Error("stanje nije zaboravljeno")
	}
	if k, err := p.oznakaKojaTraje(ctx, "donji-brod"); err != nil || k != nil {
		t.Errorf("zatvorena oznaka traje %+v %v", k, err)
	}
}

// Oznaka koja stigne razmjenom upisuje se ravno u bazu, bez Zaboravi: stanje
// letve vidi je odmah, i kad je stavljena i kad je promijenjena, zatvorena
// ili obrisana. Dok se oznake ne mijenjaju, zapamćeno stanje vrijedi kao i
// dosad.
func TestStanjeVidiOznakuIzRazmjene(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	upisi(t, baza, "d", "IMPORT", 0, 150, 151, 153, 152, 150, 149, 151, 152, 153, 151)
	p := Novi(baza, nil, nil, nil)
	p.sada = func() time.Time { return sat(9).Add(10 * time.Minute) }
	p.zapamti(p.svojstva, "donji-brod", Svojstva{})
	stanje := func(naziv string, oznaka, razlog string) *Kvar {
		t.Helper()
		k, err := p.Stanje(ctx, "donji-brod")
		if err != nil {
			t.Fatalf("%s: %v", naziv, err)
		}
		if ima := k != nil && k.Oznaka != nil; ima != (oznaka != "") || ima && (k.Oznaka.ID != oznaka || k.Oznaka.Razlog != razlog) {
			t.Errorf("%s: %+v", naziv, k)
		}
		return k
	}
	izmijeni := func(upit string, args ...any) {
		t.Helper()
		if _, err := baza.Exec(upit, args...); err != nil {
			t.Fatal(err)
		}
	}
	stanje("bez oznake", "", "")
	oznaci(t, baza, "tudja", "ustava-brod", sat(4), time.Time{})
	stanje("oznaka druge letve", "", "")
	oznaci(t, baza, "o1", "donji-brod", sat(4), time.Time{})
	izmijeni(`UPDATE kvarovi_uredjaja SET razlog = 'stoji' WHERE id = 'o1'`)
	k := stanje("stavljena", "o1", "stoji")
	if stanje("bez promjene", "o1", "stoji") != k {
		t.Error("stanje se računa iznova i kad se oznake ne mijenjaju")
	}
	izmijeni(`UPDATE kvarovi_uredjaja SET razlog = 'struja' WHERE id = 'o1'`)
	stanje("promijenjen razlog", "o1", "struja")
	izmijeni(`UPDATE kvarovi_uredjaja SET do_ = ? WHERE id = 'o1'`, sat(7).UTC())
	stanje("zatvorena", "", "")
	izmijeni(`UPDATE kvarovi_uredjaja SET do_ = NULL WHERE id = 'o1'`)
	stanje("ponovno otvorena", "o1", "struja")
	izmijeni(`DELETE FROM kvarovi_uredjaja WHERE id = 'o1'`)
	stanje("obrisana", "", "")
	izmijeni(`DROP TABLE kvarovi_uredjaja`)
	if _, err := p.Stanje(ctx, "donji-brod"); !errors.Is(err, ErrOznake) {
		t.Errorf("oznake koje se ne daju pročitati: %v", err)
	}
}

// Oznake koje se ne daju pročitati: greška, ne prazno stanje. Isto i
// očitanja letve s otvorenom oznakom.
func TestOznakeBezTablice(t *testing.T) {
	ctx := context.Background()
	kriva := probnaBaza(t)
	oznaci(t, kriva, "o1", "donji-brod", sat(4), time.Time{})
	if _, err := kriva.Exec(`DROP TABLE readings`); err != nil {
		t.Fatal(err)
	}
	if _, err := Novi(kriva, nil, nil, nil).oznakaKojaTraje(ctx, "donji-brod"); err == nil {
		t.Error("oznaka bez očitanja")
	}
	if _, err := kriva.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id, created_at, updated_at)
		VALUES ('kriv', 'gornji-brod', 'nije vrijeme', '', '', '', '', '', 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	if _, err := Novi(kriva, nil, nil, nil).oznake(ctx, "gornji-brod"); err == nil {
		t.Error("nečitljiva oznaka")
	}
	baza := probnaBaza(t)
	if _, err := baza.Exec(`DROP TABLE kvarovi_uredjaja`); err != nil {
		t.Fatal(err)
	}
	p := Novi(baza, nil, nil, nil)
	if _, err := p.Kvarovi(ctx, "donji-brod", nil); err == nil || !strings.Contains(err.Error(), "oznake kvara") {
		t.Errorf("kvarovi %v", err)
	}
	if _, err := p.Stanje(ctx, "donji-brod"); err == nil {
		t.Error("stanje bez greške")
	}
	// novi Procjenitelj: učenje koje je pokrenulo Stanje smije dotad završiti
	if _, err := (BezCekanja{P: Novi(baza, nil, nil, nil)}).Kvarovi(ctx, "donji-brod", nil); !errors.Is(err, ErrOznake) {
		t.Errorf("bez čekanja: %v", err)
	}
}

// Kad automatsko prepoznavanje ne uspije, operaterova oznaka ne propada s
// njim: uz grešku se vraćaju kvarovi po oznakama. Greška samih oznaka je
// ErrOznake.
func TestOznakeUzGreskuPrepoznavanja(t *testing.T) {
	ctx := context.Background()
	baza := probnaBaza(t)
	tocke := niz(0, 1, 2, 3)
	oznaci(t, baza, "o1", "donji-brod", tocke[1].Kad, time.Time{})
	if _, err := baza.Exec(`DROP TABLE readings`); err != nil {
		t.Fatal(err)
	}
	k, err := Novi(baza, nil, nil, map[string][]string{"donji-brod": {"gornji-brod"}}).Kvarovi(ctx, "donji-brod", tocke)
	if err == nil || errors.Is(err, ErrOznake) || len(k) != 1 || k[0].Oznaka == nil || k[0].Oznaka.ID != "o1" {
		t.Errorf("uz grešku prepoznavanja: %+v (%v)", k, err)
	}
	if _, err := baza.Exec(`DROP TABLE kvarovi_uredjaja`); err != nil {
		t.Fatal(err)
	}
	if k, err := Novi(baza, nil, nil, nil).Kvarovi(ctx, "donji-brod", tocke); !errors.Is(err, ErrOznake) || k != nil {
		t.Errorf("bez oznaka: %+v (%v)", k, err)
	}
}
