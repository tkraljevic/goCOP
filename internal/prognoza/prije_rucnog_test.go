package prognoza

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
)

// Sati mjernog uređaja prije ručnog očitanja koje se s njim ne slaže. Letve i
// brojevi su izmišljeni, a čekanje ručnog računa se iz pravih upisa.

// prijeRucnog je letva „srednja” kojoj uređaj stoji na 100 cm, a susjedna
// „gornja” raste 2 cm na sat, uz val od 6 cm u svakom desetom satu. Letva
// „nasuprot” nema očitanja dok ih test ne upiše.
type prijeRucnog struct {
	t       *testing.T
	baza    *sql.DB
	ocitano *repository.ReadingRepository
	pocetak time.Time
	letve   map[string]*models.Station
	sada    time.Time
}

const satiProbe = 100

func susjedCm(h int) int {
	if h%10 == 0 {
		return 306 + 2*h
	}
	return 300 + 2*h
}

func novaPrijeRucnog(t *testing.T, susjed func(h int) bool) *prijeRucnog {
	t.Helper()
	postavi(t, &Rekonstrukcije, map[string][]Susjed{"srednja": {{Letva: "gornja", Zastoj: 0, Prosla: 3, Traje: 5}}})
	postavi(t, &RasponProvjere, map[string]Raspon{"srednja": {Od: 0, Do: 500}})
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "proba.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "proba")
	pocetak := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	p := &prijeRucnog{t: t, baza: baza, ocitano: repository.NewReadingRepository(baza, rec), pocetak: pocetak,
		letve: map[string]*models.Station{}, sada: pocetak.Add((satiProbe + 1) * time.Hour)}
	for i, sifra := range []string{"srednja", "gornja", "nasuprot"} {
		st := &models.Station{ID: uuid.New(), Code: sifra, Name: sifra, JavniUvoz: true,
			JavniURL: fmt.Sprintf("https://vodostaji.voda.hr/Home/PregledVodostajaPostaje?postajaID=%d", i+1)}
		if err := repository.NewStationRepository(baza, rec).CreateStation(context.Background(), st); err != nil {
			t.Fatal(err)
		}
		p.letve[sifra] = st
	}
	p.preuzeto("srednja", func(int) (int, bool) { return 100, true })
	p.preuzeto("gornja", func(h int) (int, bool) { return susjedCm(h), susjed(h) })
	return p
}

func svaki(int) bool { return true }

func (p *prijeRucnog) kad(h int) time.Time { return p.pocetak.Add(time.Duration(h) * time.Hour) }

func (p *prijeRucnog) preuzeto(sifra string, cm func(h int) (int, bool)) {
	p.t.Helper()
	var rs []models.Reading
	for h := range satiProbe {
		if v, ima := cm(h); ima {
			rs = append(rs, models.Reading{ID: uuid.New(), StationID: p.letve[sifra].ID.String(), MeasuredAt: p.kad(h),
				LevelCm: &v, Source: models.ReadingSourceImport, Origin: "vodostaji.voda.hr"})
		}
	}
	if _, err := repository.NewJavniSpremiste(p.baza, p.ocitano).Upisi(context.Background(), rs); err != nil {
		p.t.Fatal(err)
	}
}

// rucno upiše ručno očitanje letve „srednja” 25 minuta iza punog sata h, pa
// taj sat bez čekanja pripada uređaju.
func (p *prijeRucnog) rucno(h, cm int) *models.Reading { p.t.Helper(); return p.rucnoU(h, 25, cm) }

// rucnoU je rucno u zadanoj minuti iza punog sata h.
func (p *prijeRucnog) rucnoU(h, minuta, cm int) *models.Reading {
	p.t.Helper()
	r := &models.Reading{ID: uuid.New(), StationID: p.letve["srednja"].ID.String(), MeasuredAt: p.kad(h).Add(time.Duration(minuta) * time.Minute),
		LevelCm: &cm, Source: models.ReadingSourceManual, Origin: models.ReadingOriginGoCOP, Observer: "Pero Perić"}
	if err := p.ocitano.Create(context.Background(), r); err != nil {
		p.t.Fatal(err)
	}
	return r
}

func (p *prijeRucnog) osvjezivac() *Osvjezivac {
	return &Osvjezivac{Ocitanja: p.baza, CekanjeRucnog: func(ctx context.Context, letva string) (models.CekanjeRucnog, error) {
		return p.ocitano.CekanjeRucnogZaPrognozu(ctx, letva, p.sada)
	}}
}

// ulaz je niz letve „srednja” kakav ulazi u prognozu, po satu od početka.
func (p *prijeRucnog) ulaz() map[int]float64 { p.t.Helper(); return p.niz((*Osvjezivac).ucitajNiz) }

func (p *prijeRucnog) niz(citaj func(*Osvjezivac, context.Context, Izvor, time.Time) (Niz, error)) map[int]float64 {
	p.t.Helper()
	return p.nizLetve("srednja", citaj)
}

func (p *prijeRucnog) nizLetve(letva string, citaj func(*Osvjezivac, context.Context, Izvor, time.Time) (Niz, error)) map[int]float64 {
	p.t.Helper()
	n, err := citaj(p.osvjezivac(), context.Background(), Izvor{Letva: letva, Velicina: "vodostaj"}, p.pocetak)
	if err != nil {
		p.t.Fatal(err)
	}
	out := map[int]float64{}
	for i, s := range n.Sati {
		out[int(s-p.pocetak.Unix()/3600)] = n.Iznosi[i]
	}
	return out
}

// uredjajDo provjerava da su u ulazu do sata b vrijednosti uređaja, a u satu
// b ručno: bez zamjene sati prije ručnog.
func uredjajDo(t *testing.T, ime string, ulaz map[int]float64, b int, rucno float64) {
	t.Helper()
	for h := range b {
		if ulaz[h] != 100 {
			t.Errorf("%s: %d. sat %v, želim 100 s uređaja", ime, h, ulaz[h])
		}
	}
	if ulaz[b] != rucno {
		t.Errorf("%s: u satu ručnog %v, želim %v", ime, ulaz[b], rucno)
	}
}

// Ručno očitanje je 48 cm iznad uređaja, pa uređaj čeka. Sati između dva
// ručna slijede pravac između njih i odstupanje susjeda, a ne uređaj, pa u
// satu ručnog nema skoka. Prije prethodnog ručnog ostaje uređaj.
func TestSatiPrijeRucnogKojeSeNeSlaze(t *testing.T) {
	p := novaPrijeRucnog(t, svaki)
	p.rucno(31, 101)
	p.rucno(55, 149)
	ulaz := p.ulaz()
	for h := 31; h <= 55; h++ {
		zelim := float64(101 + 2*(h-31)) // susjed raste jednako, 2 cm na sat
		if h%10 == 0 {
			zelim += 6
		}
		if ulaz[h] != zelim {
			t.Errorf("%d. sat: %v, želim %v", h, ulaz[h], zelim)
		}
	}
	if skok := ulaz[55] - ulaz[54]; skok != 2 {
		t.Errorf("u satu ručnog skok od %v cm, želim 2 kao na susjednoj letvi", skok)
	}
	for h := range 31 {
		if ulaz[h] != 100 {
			t.Errorf("%d. sat, prije prethodnog ručnog: %v", h, ulaz[h])
		}
	}
}

// Rekonstrukcija je provjerena do 48 sati. Kad je između dva ručna više od
// toga, i kad prethodnog nema, sati uređaja ostaju u ulazu.
func TestPrijeRucnogSamoDo48Sati(t *testing.T) {
	for ime, x := range map[string]struct {
		prethodno int
		zamjena   bool
	}{"48 sati između": {31, true}, "49 sati između": {30, false}, "nema prethodnog": {-1, false}} {
		p := novaPrijeRucnog(t, svaki)
		if x.prethodno >= 0 {
			p.rucno(x.prethodno, 100)
		}
		p.rucno(80, 148)
		ulaz := p.ulaz()
		if !x.zamjena {
			uredjajDo(t, ime, ulaz, 80, 148)
		} else if ulaz[79] == 100 || ulaz[32] == 100 {
			t.Errorf("%s: sati uređaja ostali u ulazu: %v, %v", ime, ulaz[32], ulaz[79])
		}
	}
}

// U obrani se letva čita svakih nekoliko sati. Sati uređaja između dva bliska
// ručna tada ostanu prazni, a račun ih premosti pravcem, bez skoka u satu
// drugog ručnog. Susjed za to ne treba.
func TestPrijeRucnogKratakRazmak(t *testing.T) {
	for _, razmak := range []int{1, 3, 6, 7} {
		for ime, bezSusjeda := range map[string]bool{"uz susjeda": false, "bez susjeda": true} {
			p := novaPrijeRucnog(t, svaki)
			if bezSusjeda {
				Rekonstrukcije = map[string][]Susjed{}
			}
			a := 80 - razmak
			p.rucno(a, 104)
			p.rucno(80, 148)
			ulaz := p.ulaz()
			for h := a + 1; h < 80; h++ {
				if v, ima := ulaz[h]; ima {
					t.Errorf("%d h, %s: %d. sat ima %v, želim prazno", razmak, ime, h, v)
				}
			}
			for h := range a {
				if ulaz[h] != 100 {
					t.Errorf("%d h, %s: %d. sat, prije prethodnog ručnog: %v", razmak, ime, h, ulaz[h])
				}
			}
			racun := map[int64]float64{}
			for h, v := range ulaz {
				racun[int64(h)] = v
			}
			for h := a; h <= 80; h++ {
				zelim := 104 + 44*float64(h-a)/float64(razmak)
				if v, ima := NoviNiz(racun).U(int64(h)); !ima || math.Abs(v-zelim) > 1e-9 {
					t.Errorf("%d h, %s: račun u %d. satu uzima %v (%v), želim %v", razmak, ime, h, v, ima, zelim)
				}
			}
		}
	}
}

// I prethodno ručno smije biti ono koje se s uređajem ne slaže. Drugo s novom
// razlikom pomakne čekanje na sebe, a sati uređaja ne ulaze ni između njih ni
// prije prvog od njih.
func TestPrijeRucnogPoslijeNeslaganja(t *testing.T) {
	p := novaPrijeRucnog(t, svaki)
	p.rucno(31, 100)
	p.rucno(55, 149)
	prije := p.ulaz()
	p.rucno(58, 170)
	ulaz := p.ulaz()
	for h := range 56 {
		if ulaz[h] != prije[h] {
			t.Errorf("%d. sat %v, a prije drugog ručnog koje se ne slaže bio je %v", h, ulaz[h], prije[h])
		}
	}
	_, ima56 := ulaz[56]
	_, ima57 := ulaz[57]
	if ima56 || ima57 || ulaz[55] != 149 || ulaz[58] != 170 {
		t.Errorf("sati 55–58: %v, %v, %v, %v", ulaz[55], ulaz[56], ulaz[57], ulaz[58])
	}
}

// Drugo ručno je razliku potvrdilo i uređaj se od njega ispravlja, pa niz
// ručnih koja se ne slažu počinje tek iza njega. Sati prije njega ostaju
// kakvi jesu.
func TestPrijeRucnogStaneNaPotvrdjenom(t *testing.T) {
	p := novaPrijeRucnog(t, svaki)
	p.rucno(52, 148)
	p.rucno(55, 149)
	if _, err := p.baza.Exec(`UPDATE readings SET sirovo_cm = level_cm, level_cm = level_cm + 49
		WHERE station_id = ? AND source = ? AND measured_at > ?`,
		p.letve["srednja"].ID.String(), models.ReadingSourceImport, p.kad(55)); err != nil {
		t.Fatal(err)
	}
	bez := p.ulaz()
	if bez[54] != 100 || bez[55] != 100 || bez[56] != 149 {
		t.Fatalf("uz potvrđenu razliku sati 54–56: %v, %v, %v", bez[54], bez[55], bez[56])
	}
	p.rucno(59, 190)
	ulaz := p.ulaz()
	for h := range 55 {
		if ulaz[h] != bez[h] {
			t.Errorf("%d. sat %v, želim %v kao prije novog ručnog", h, ulaz[h], bez[h])
		}
	}
	for h := 56; h < 59; h++ {
		if v, ima := ulaz[h]; ima {
			t.Errorf("%d. sat %v, želim ga prazna", h, v)
		}
	}
	if ulaz[55] != 149 || ulaz[59] != 190 {
		t.Errorf("u satima ručnih %v i %v", ulaz[55], ulaz[59])
	}
}

// uzKvar upiše vrijednosti uređaja letve „srednja”: 400 cm od 44. do 50. sata,
// a inače 100. Letva je uz ustavu, pa program na njoj sam ne traži kvar i
// vrijede samo oznake operatera.
func (p *prijeRucnog) uzKvar() {
	p.t.Helper()
	id := p.letve["srednja"].ID.String()
	for _, x := range []struct {
		upit string
		args []any
	}{
		{`UPDATE stations SET name = 'Ustava Srednja' WHERE id = ?`, []any{id}},
		{`UPDATE readings SET level_cm = 400 WHERE station_id = ? AND measured_at BETWEEN ? AND ?`, []any{id, p.kad(44), p.kad(50)}},
	} {
		if _, err := p.baza.Exec(x.upit, x.args...); err != nil {
			p.t.Fatal(err)
		}
	}
}

// oznaciKvar označi da je uređaj u kvaru od 44. sata, do zadanog trenutka ili
// bez kraja; vraća id oznake.
func (p *prijeRucnog) oznaciKvar(do *time.Time) string {
	p.t.Helper()
	k := &models.KvarUredjaja{Letva: "srednja", Od: p.kad(44), Do: do, Razlog: "proba", Oznacio: "Pero Perić", OznacioID: "pero"}
	if err := repository.NewKvarUredjajaRepository(p.baza, ledger.New(p.baza, "proba")).Oznaci(context.Background(), k, p.sada); err != nil {
		p.t.Fatal(err)
	}
	return k.ID
}

// ulazUzOznake je ulaz kad prognoza zna i za oznake kvara.
func (p *prijeRucnog) ulazUzOznake() map[int]float64 {
	p.t.Helper()
	return p.niz(func(o *Osvjezivac, ctx context.Context, iz Izvor, od time.Time) (Niz, error) {
		o.Kvarovi = plato.Novi(p.baza, nil, nil, nil)
		return o.ucitajNiz(ctx, iz, od)
	})
}

// Ručno očitano dok je uređaj označen kao pokvaren govori o kvaru, a ne o
// odstupanju uređaja. Kad se poslije kvara novo ručno ne slaže s uređajem,
// dobri sati uređaja prije kvara zato ostaju u prognozi, a sati u kvaru i
// sati do novog ručnog ne ulaze. Bez oznake se ni prvo ručno ne slaže, pa
// kao i dosad ne ulaze ni sati prije njega.
func TestPrijeRucnogPreskociRucnoIzKvara(t *testing.T) {
	for ime, oznacen := range map[string]bool{"označen kvar": true, "bez oznake": false} {
		p := novaPrijeRucnog(t, svaki)
		p.uzKvar()
		p.rucno(40, 100)
		p.rucno(47, 103)
		p.rucno(56, 149)
		if oznacen {
			do := p.kad(50).Add(30 * time.Minute)
			p.oznaciKvar(&do)
		}
		ulaz := p.ulazUzOznake()
		for h := 41; h < 44; h++ {
			if v := ulaz[h]; (v == 100) != oznacen {
				t.Errorf("%s: %d. sat, prije kvara: %v", ime, h, v)
			}
		}
		for h := 44; h < 56; h++ {
			if v := ulaz[h]; v == 400 || v == 100 {
				t.Errorf("%s: %d. sat uređaja ušao je u prognozu: %v", ime, h, v)
			}
		}
		if ulaz[39] != 100 || ulaz[47] != 103 || ulaz[56] != 149 {
			t.Errorf("%s: sati 39, 47 i 56: %v, %v, %v", ime, ulaz[39], ulaz[47], ulaz[56])
		}
	}
}

// Oznaka bez „Do kada” drži uređaj izvan prognoze dok je netko ne zatvori, i
// kad se ručna očitanja poslije nje opet slažu s uređajem. Od zatvaranja
// uređaj opet ulazi, a sati u kvaru i dalje ne.
func TestOtvorenaOznakaDrziUredjajVani(t *testing.T) {
	p := novaPrijeRucnog(t, svaki)
	p.uzKvar()
	p.rucno(40, 100)
	p.rucno(47, 103)
	p.rucno(56, 104)
	id := p.oznaciKvar(nil)
	uredjajOd := func(ime string, od int) {
		t.Helper()
		ulaz := p.ulazUzOznake()
		for h := 41; h < satiProbe; h++ {
			if v := ulaz[h]; v == 400 || h != 56 && (v == 100) != (h < 44 || h >= od) {
				t.Errorf("%s: %d. sat %v", ime, h, v)
			}
		}
	}
	uredjajOd("otvorena oznaka", satiProbe)
	kraj := p.kad(50).Add(30 * time.Minute)
	if _, err := repository.NewKvarUredjajaRepository(p.baza, ledger.New(p.baza, "proba")).Zatvori(context.Background(), id, "Pero Perić", "pero", kraj); err != nil {
		t.Fatal(err)
	}
	uredjajOd("zatvorena oznaka", 51)
}

// Uz razliku veću od 150 cm čeka se od prvog takvog ručnog. Ispred njega je
// ručno s manjom razlikom, koju nitko nije potvrdio.
func TestPrijeRucnogUzVelikuRazliku(t *testing.T) {
	p := novaPrijeRucnog(t, svaki)
	p.rucno(40, 101)
	p.rucno(43, 180)
	p.rucno(46, 260)
	p.rucno(49, 275)
	ulaz := p.ulaz()
	for h := 41; h < 49; h++ {
		if v, ima := ulaz[h]; ima && h != 43 && h != 46 {
			t.Errorf("%d. sat %v, želim ga prazna", h, v)
		}
	}
	if ulaz[39] != 100 || ulaz[40] != 101 || ulaz[43] != 180 || ulaz[46] != 260 || ulaz[49] != 275 {
		t.Errorf("sati 39, 40, 43, 46 i 49: %v, %v, %v, %v, %v", ulaz[39], ulaz[40], ulaz[43], ulaz[46], ulaz[49])
	}
}

// Kad jedan od razmaka nema tko popuniti, uređaj ostaje od njega unatrag, a
// kasniji razmak i dalje je bez uređaja. Na prijelazu je jedan skok, a ne dva.
func TestPrijeRucnogStaneBezSusjeda(t *testing.T) {
	p := novaPrijeRucnog(t, svaki)
	Rekonstrukcije = map[string][]Susjed{}
	p.rucno(40, 110)
	p.rucno(43, 125)
	p.rucno(55, 140) // 11 sati: predugo za račun, a susjeda nema
	p.rucno(58, 155)
	ulaz := p.ulaz()
	for h := range 55 {
		if ulaz[h] != 100 {
			t.Errorf("%d. sat %v, želim 100 s uređaja", h, ulaz[h])
		}
	}
	_, ima56 := ulaz[56]
	_, ima57 := ulaz[57]
	if ima56 || ima57 || ulaz[55] != 140 || ulaz[58] != 155 {
		t.Errorf("sati 55–58: %v, %v, %v, %v", ulaz[55], ulaz[56], ulaz[57], ulaz[58])
	}
}

// Ručno koje se s uređajem slaže ne mijenja ulaz.
func TestPrijeRucnogKadSeSlazu(t *testing.T) {
	p := novaPrijeRucnog(t, svaki)
	p.rucno(31, 100)
	bez := p.ulaz()
	p.rucno(55, 101)
	if s := p.ulaz(); !maps.Equal(s, bez) || len(s) != satiProbe {
		t.Errorf("ulaz uz ručno koje se slaže: %v", s)
	}
}

// Krivo upisano ručno povuče i sate unatrag, do prethodnog ručnog. Kad se
// ispravi ili obriše, ulaz je kao da ga nije ni bilo, i za razliku koja čeka
// drugo ručno i za onu veću od 150 cm.
func TestKrivoRucnoSeVratiUnatrag(t *testing.T) {
	ctx := context.Background()
	for ime, krivo := range map[string]int{"čeka drugo ručno": 160, "veća od 150 cm": 410} {
		p := novaPrijeRucnog(t, svaki)
		p.rucno(31, 100)
		bez := p.ulaz()
		r := p.rucno(55, krivo)
		if s := p.ulaz(); s[40] == bez[40] || s[55] != float64(krivo) {
			t.Fatalf("%s: krivo ručno nije u ulazu: %v, %v", ime, s[40], s[55])
		}
		tocno := 100
		r.LevelCm = &tocno
		if err := p.ocitano.Update(ctx, r); err != nil {
			t.Fatal(err)
		}
		if s := p.ulaz(); !maps.Equal(s, bez) {
			t.Errorf("%s: ulaz poslije ispravka %v", ime, s)
		}
		for _, sat := range []int{58, 70} { // 3 i 15 sati iza prethodnog ručnog
			r = p.rucno(sat, krivo)
			if s := p.ulaz(); s[sat-1] == bez[sat-1] {
				t.Fatalf("%s: krivo ručno u %d. satu nije u ulazu", ime, sat)
			}
			if err := p.ocitano.Delete(ctx, r.ID); err != nil {
				t.Fatal(err)
			}
			if s := p.ulaz(); !maps.Equal(s, bez) {
				t.Errorf("%s: ulaz poslije brisanja ručnog u %d. satu %v", ime, sat, s)
			}
		}
	}
}

// Bez susjedne letve, i kad ona u tom razdoblju nema očitanja ili joj rupa
// nije premostiva, sati uređaja ostaju: ništa se ne izmišlja. Kraću rupu
// susjeda račun premosti sam.
func TestPrijeRucnogBezSusjeda(t *testing.T) {
	for ime, x := range map[string]struct {
		susjed  func(h int) bool
		zamjena bool
	}{
		"susjeda nema":           {nil, false},
		"susjed bez očitanja":    {func(h int) bool { return h < 20 }, false},
		"susjed šuti na početku": {func(h int) bool { return h != 31 }, false},
		"susjed s dugom rupom":   {func(h int) bool { return h < 40 || h > 51 }, false},
		"susjed s kratkom rupom": {func(h int) bool { return h < 41 || h > 51 }, true},
		"susjed bez jednog sata": {func(h int) bool { return h != 45 }, true},
	} {
		uzSusjeda := x.susjed
		if uzSusjeda == nil {
			uzSusjeda = svaki
		}
		p := novaPrijeRucnog(t, uzSusjeda)
		if x.susjed == nil {
			Rekonstrukcije = map[string][]Susjed{}
		}
		p.rucno(31, 101)
		p.rucno(55, 149)
		ulaz := p.ulaz()
		if !x.zamjena {
			uredjajDo(t, ime, ulaz, 55, 149)
			continue
		}
		if _, ima := ulaz[45]; ima || ulaz[54] != 147 {
			t.Errorf("%s: u 45. satu ima vrijednosti (%v), u 54. %v; želim prazno i 147", ime, ima, ulaz[54])
		}
	}
}

// otisak su svi redci tablica, da se vidi i najmanja izmjena.
func otisak(t *testing.T, baza *sql.DB, tablice ...string) string {
	t.Helper()
	var b strings.Builder
	for _, tab := range tablice {
		rows, err := baza.Query(`SELECT * FROM ` + tab + ` ORDER BY rowid`)
		if err != nil {
			t.Fatal(err)
		}
		stupci, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			v := make([]any, len(stupci))
			for i := range v {
				v[i] = new(any)
			}
			if err := rows.Scan(v...); err != nil {
				t.Fatal(err)
			}
			for _, x := range v {
				fmt.Fprintf(&b, "%v|", *x.(*any))
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
	}
	return b.String()
}

// Zamjena vrijedi samo u računu: evidencija, knjiga i arhiva ostaju iste,
// izmjereno se i dalje pokazuje s uređaja, a sito, po kojem arhiva i stranice
// izdvajaju sate, izdvaja samo one od ručnog nadalje.
func TestPrijeRucnogNeMijenjaEvidenciju(t *testing.T) {
	t.Run("rekonstrukcija", func(t *testing.T) { neMijenjaEvidenciju(t, 31) })
	t.Run("kratak razmak", func(t *testing.T) { neMijenjaEvidenciju(t, 52) })
}

func neMijenjaEvidenciju(t *testing.T, prethodno int) {
	t.Helper()
	p := novaPrijeRucnog(t, svaki)
	p.rucno(prethodno, 101)
	p.rucno(55, 149)
	arhiva := arhivaKrivulja(t)
	dodajPravcuKrivulju(t, arhiva, 1, "srednja", "2000-01-01", "")
	o := p.osvjezivac()
	o.Arhiva = arhiva
	evidencija, krivulje := otisak(t, p.baza, "readings", "record_versions"), otisak(t, arhiva, "hq_krivulje", "hq_odsjecci")
	for _, v := range []string{"vodostaj", "protok"} {
		if n, err := o.ucitajNiz(context.Background(), Izvor{Letva: "srednja", Velicina: v}, p.pocetak); err != nil || len(n.Sati) == 0 {
			t.Fatalf("%s: %d sati, %v", v, len(n.Sati), err)
		}
	}
	if otisak(t, p.baza, "readings", "record_versions") != evidencija {
		t.Error("račun je promijenio evidenciju")
	}
	if otisak(t, arhiva, "hq_krivulje", "hq_odsjecci") != krivulje {
		t.Error("račun je promijenio arhivu")
	}
	uredjajDo(t, "izmjereno", p.niz((*Osvjezivac).ucitajIzmjereni), 55, 149)
	ceka := func(ctx context.Context, letva string) (models.CekanjeRucnog, error) {
		return p.ocitano.CekanjeRucnog(ctx, letva, p.sada)
	}
	s, err := NovoSito(p.baza, nil, nil).SCekanjemRucnog(ceka).Prosij(context.Background(), "srednja", p.pocetak, p.sada)
	if err != nil {
		t.Fatal(err)
	}
	for h := range satiProbe {
		if s.Izbaceno(p.kad(h)) != (h >= 55) {
			t.Errorf("sito, %d. sat: izbačen %v", h, s.Izbaceno(p.kad(h)))
		}
	}
}

// Čekanje poslije ispada ne počinje od ručnog, a ručni protok bez vodostaja
// se s uređajem ne uspoređuje: sati prije njih ostaju.
func TestPrijeRucnogSamoOdRucnogVodostaja(t *testing.T) {
	p := novaPrijeRucnog(t, svaki)
	p.rucno(31, 101)
	p.rucno(55, 149)
	o := p.osvjezivac()
	o.CekanjeRucnog = func(ctx context.Context, letva string) (models.CekanjeRucnog, error) {
		if letva != "srednja" {
			return models.CekanjeRucnog{}, nil
		}
		return models.CekanjeRucnog{Od: p.kad(55).Add(25 * time.Minute), Stanje: models.NakonIspada}, nil
	}
	n, err := o.ucitajNiz(context.Background(), Izvor{Letva: "srednja", Velicina: "vodostaj"}, p.pocetak)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := n.U(p.kad(54).Unix() / 3600); v != 100 {
		t.Errorf("poslije ispada sat prije ručnog je %v, želim 100 s uređaja", v)
	}
	protok := sql.NullFloat64{Float64: 90, Valid: true}
	sati := map[int64]sirovoOcitanje{p.kad(55).Unix() / 3600: {q: protok, rucno: true}}
	oznaciNeslaganje(sati, plato.Kvar{Od: p.kad(55), CekaRucno: models.CekaDrugoRucno})
	if _, ima := zadnjeNeslaganje(sati); ima {
		t.Error("ručni protok bez vodostaja vodi se kao ručno koje se ne slaže")
	}
}

// Protok koji je operater izmjerio između dva ručna vodostaja ostaje, a
// vodostaj se u tom satu računa kao i u ostalima. Protok uređaja izlazi.
func TestPrijeRucnogCuvaRucniProtok(t *testing.T) {
	q := func(v float64) sql.NullFloat64 { return sql.NullFloat64{Float64: v, Valid: true} }
	letva, gornja := map[int64]sirovoOcitanje{}, map[int64]sirovoOcitanje{}
	for h := int64(0); h <= 20; h++ {
		letva[h], gornja[h] = sirovoOcitanje{cm: cmU(100).cm, q: q(50)}, cmU(300+h)
	}
	letva[0] = sirovoOcitanje{cm: cmU(100).cm, rucno: true}
	letva[10] = sirovoOcitanje{q: q(90), rucno: true}
	letva[20] = sirovoOcitanje{cm: cmU(120).cm, rucno: true, neSlazeSe: true}
	Rekonstruiraj(letva, []Susjed{{Letva: "gornja", Prosla: 3}}, map[string]map[int64]sirovoOcitanje{"gornja": gornja})
	if s := letva[10]; s.cm.Int64 != 110 || s.q != q(90) {
		t.Errorf("sat ručnog protoka: %+v, želim 110 cm i izmjereni protok", s)
	}
	if s := letva[11]; s.cm.Int64 != 111 || s.q.Valid {
		t.Errorf("sat uređaja: %+v, želim 111 cm bez protoka uređaja", s)
	}
}

// Napomena uz izdanje kaže zašto prognoza ne uzima sate uređaja, a ne da
// mjerenja nema.
func TestOpisSatiPrijeRucnog(t *testing.T) {
	p := novaPrijeRucnog(t, svaki)
	p.rucno(31, 101)
	p.rucno(55, 149)
	ctx := sBiljeznikomKvarova(context.Background())
	rupe := p.osvjezivac().rekonstrukcijaDo(ctx, "srednja", p.pocetak, p.kad(56).Unix()/3600)
	if len(rupe) == 0 || !rupe[0].PrijeRucnog {
		t.Fatalf("rupe %+v", rupe)
	}
	zelim := "ručno očitanje 5. 11. u 8 h ne slaže se s mjernim uređajem, pa prognoza ne uzima vrijednosti uređaja od prethodnog ručnog očitanja 4. 11. u 8 h " +
		"(23 h), a vodostaj je izračunat iz letve gornja u istom satu; u provjeri na starim mjerenjima 95 % procjena bilo je unutar ±3 cm"
	if got := rupe[0].Opis(); got != zelim {
		t.Errorf("opis %q", got)
	}
}

// najveciSkok je najveća promjena u jednom satu koju račun vidi od sata od
// do sata do, s premošćenim rupama (Niz.U).
func najveciSkok(t *testing.T, ulaz map[int]float64, od, do int) float64 {
	t.Helper()
	racun := map[int64]float64{}
	for h, v := range ulaz {
		racun[int64(h)] = v
	}
	n, najveci := NoviNiz(racun), 0.0
	for h := od + 1; h <= do; h++ {
		a, imaA := n.U(int64(h - 1))
		b, imaB := n.U(int64(h))
		if !imaA || !imaB {
			t.Fatalf("račun nema vrijednosti u %d. ili %d. satu", h-1, h)
		}
		najveci = max(najveci, math.Abs(b-a))
	}
	return najveci
}

// Uređaj stoji, voda raste, a svako ručno očitanje da novu razliku. Tada se
// ni ranija ručna s njim nisu slagala, pa sati uređaja ne ulaze ni između
// njih, sve do ručnog koje se s uređajem složilo.
func TestPrijeRucnogViseZaredom(t *testing.T) {
	for ime, x := range map[string]struct {
		sati       []int
		rast       int // cm na sat
		skok       float64
		bezSusjeda bool
		minuta     int
	}{
		"svaki sat":                 {[]int{60, 61, 62, 63, 64}, 12, 12, true, 25},
		"svaka 3 sata":              {[]int{40, 43, 46, 49, 52, 55}, 4, 4, true, 25},
		"svaka 3 sata, uz susjeda":  {[]int{40, 43, 46, 49, 52, 55}, 4, 4, false, 25},
		"svaka 3 sata, u pola sata": {[]int{40, 43, 46, 49, 52, 55}, 4, 6, true, 30},
		"dugi razmaci":              {[]int{50, 62, 76}, 2, 8, false, 25}, // val susjeda od 6 cm
		"dugi razmaci, u pola sata": {[]int{50, 62, 76}, 2, 9, false, 30},
		"dugi pa kratki":            {[]int{31, 55, 58}, 2, 8, false, 25},
		"kratki pa dugi":            {[]int{31, 37, 61}, 2, 8, false, 25},
	} {
		p := novaPrijeRucnog(t, svaki)
		if x.bezSusjeda {
			Rekonstrukcije = map[string][]Susjed{}
		}
		prvo := x.sati[0]
		for i, h := range x.sati {
			cm := 100 + x.rast*(h-prvo)
			p.rucnoU(h, x.minuta, cm)
			ulaz := p.ulaz()
			if skok := najveciSkok(t, ulaz, prvo-5, h+x.minuta/30); skok > x.skok {
				t.Errorf("%s: poslije %d. ručnog skok od %v cm u satu, želim najviše %v", ime, i+1, skok, x.skok)
			}
			if i > 0 && ulaz[h] != float64(cm) {
				t.Errorf("%s: u satu %d. ručnog %v, želim %d", ime, i+1, ulaz[h], cm)
			}
			for h := range prvo {
				if ulaz[h] != 100 {
					t.Errorf("%s: %d. sat, prije ručnog koje se slaže: %v, želim 100", ime, h, ulaz[h])
				}
			}
		}
	}
}

// Očitanje točno u pola sata pripada i satu prije i satu poslije. Nije samo
// sebi prethodno, pa sati uređaja prije njega ne ulaze, ni kad je u pola sata
// prethodno ručno.
func TestPrijeRucnogUPolaSata(t *testing.T) {
	for ime, x := range map[string]struct {
		a, minutaA, cmA, b, minutaB, cmB int
		skok                             float64
	}{
		"kratak razmak":        {76, 0, 104, 80, 30, 148, 11},
		"dug razmak":           {56, 0, 100, 80, 30, 148, 9},
		"i prethodno":          {76, 30, 104, 80, 30, 144, 14},
		"samo prethodno":       {76, 30, 104, 80, 0, 140, 12},
		"prethodno sat ranije": {79, 30, 104, 80, 30, 116, 12},
	} {
		p := novaPrijeRucnog(t, svaki)
		p.rucnoU(x.a, x.minutaA, x.cmA)
		p.rucnoU(x.b, x.minutaB, x.cmB)
		ulaz := p.ulaz()
		sat := x.b + x.minutaB/30 // pola sata ide gore
		if skok := najveciSkok(t, ulaz, x.a-5, sat); skok > x.skok {
			t.Errorf("%s: skok od %v cm u satu, želim najviše %v", ime, skok, x.skok)
		}
		if ulaz[sat] != float64(x.cmB) {
			t.Errorf("%s: u satu ručnog %v, želim %d", ime, ulaz[sat], x.cmB)
		}
	}
}

// Ručno na puni sat slagalo se s uređajem, a ono pola sata poslije nije.
// Oba su u istom satu računa, ali se zbog drugog ne čiste sati prije prvog.
func TestPrijeRucnogUPolaSataPoslijeDobrog(t *testing.T) {
	for _, prethodno := range []int{73, 56} {
		p := novaPrijeRucnog(t, svaki)
		p.rucno(prethodno, 101)
		p.rucnoU(80, 0, 102)
		p.rucnoU(80, 30, 148)
		ulaz := p.ulaz()
		for h := prethodno; h < 80; h++ {
			if ulaz[h] != 100 {
				t.Errorf("prethodno u %d. satu: %d. sat %v, želim uređaj, 100", prethodno, h, ulaz[h])
			}
		}
		if ulaz[80] != 102 || ulaz[81] != 148 {
			t.Errorf("prethodno u %d. satu: ručna u nizu %v i %v", prethodno, ulaz[80], ulaz[81])
		}
	}
}

// Letva koja ne javlja popunjava se iz susjeda ili s druge obale. Kad se
// ondje ručno ne slaže s uređajem, razlika ne smije ni kroz popunu ući kao
// skok u jednom satu.
func TestPrijeRucnogNaSusjedu(t *testing.T) {
	for ime, namjesti := range map[string]func(){
		"susjed":      func() { Rekonstrukcije = map[string][]Susjed{"gornja": {{Letva: "srednja", Prosla: 3, Traje: 5}}} },
		"druga obala": func() { Rekonstrukcije = map[string][]Susjed{}; ParoviObala = [][2]string{{"gornja", "srednja"}} },
	} {
		t.Run(ime, func(t *testing.T) {
			postavi(t, &ParoviObala, nil)
			p := novaPrijeRucnog(t, func(h int) bool { return h <= 70 })
			namjesti()
			// uređaj prije rupe nije posve miran, inače se susjed ne uzima (zivi)
			if _, err := p.baza.Exec(`UPDATE readings SET level_cm = 104 WHERE station_id = ? AND measured_at = ?`,
				p.letve["srednja"].ID.String(), p.kad(66)); err != nil {
				t.Fatal(err)
			}
			p.rucno(74, 104)
			p.rucno(79, 148)
			ulaz := p.nizLetve("gornja", (*Osvjezivac).ucitajNiz)
			if skok := najveciSkok(t, ulaz, 71, 79); skok > 9 {
				t.Errorf("skok od %v cm u satu, želim najviše 9", skok)
			}
			if v := ulaz[79] - ulaz[73]; v != 48 {
				t.Errorf("od 73. do 79. sata porast %v, želim 48 kao na ručnom", v)
			}
		})
	}
}

// Dug razmak na letvi iz koje se druga popunjava ne da se premostiti, pa
// ondje ostaje uređaj. Ručno na kraju takvog razmaka i ono iza njega zato ne
// ulaze u drugu letvu: ona vidi samo uređaj, bez skoka.
func TestPrijeRucnogDugRazmakNaSusjedu(t *testing.T) {
	for ime, x := range map[string]struct {
		rucna  [][2]int
		obala  bool // popunjava druga obala, a ne susjed
		zadnji int  // zadnji popunjeni sat
	}{
		"susjed":                  {rucna: [][2]int{{60, 104}, {79, 148}}, zadnji: 78},
		"druga obala":             {rucna: [][2]int{{60, 104}, {79, 148}}, obala: true, zadnji: 78},
		"bez prethodnog":          {rucna: [][2]int{{79, 148}}, zadnji: 78},
		"kratak iza dugog":        {rucna: [][2]int{{60, 104}, {76, 140}, {79, 152}}, zadnji: 75},
		"kratak iza dugog, obala": {rucna: [][2]int{{60, 104}, {76, 140}, {79, 152}}, obala: true, zadnji: 75},
	} {
		t.Run(ime, func(t *testing.T) {
			postavi(t, &ParoviObala, nil)
			p := novaPrijeRucnog(t, func(h int) bool { return h <= 66 })
			Rekonstrukcije = map[string][]Susjed{"gornja": {{Letva: "srednja", Prosla: 3, Traje: 5}}}
			if x.obala {
				Rekonstrukcije, ParoviObala = map[string][]Susjed{}, [][2]string{{"gornja", "srednja"}}
			}
			// uređaj prije rupe nije posve miran, inače se susjed ne uzima (zivi)
			if _, err := p.baza.Exec(`UPDATE readings SET level_cm = 104 WHERE station_id = ? AND measured_at = ?`,
				p.letve["srednja"].ID.String(), p.kad(62)); err != nil {
				t.Fatal(err)
			}
			for _, r := range x.rucna {
				p.rucno(r[0], r[1])
			}
			ulaz := p.nizLetve("gornja", (*Osvjezivac).ucitajNiz)
			if zadnji := slices.Max(slices.Collect(maps.Keys(ulaz))); zadnji != x.zadnji {
				t.Errorf("zadnji sat %d, želim %d", zadnji, x.zadnji)
			}
			if skok := najveciSkok(t, ulaz, 67, x.zadnji); skok > 9 {
				t.Errorf("skok od %v cm u satu, želim najviše 9", skok)
			}
			if v := ulaz[x.zadnji] - ulaz[67]; v != 0 {
				t.Errorf("od 67. do %d. sata porast %v, a uređaj na susjedu stoji", x.zadnji, v)
			}
		})
	}
}

// Kad susjed ima svoju drugu obalu, sate koji mu se maknu iza dugog razmaka
// daje ona, na razini njegova uređaja, pa popuna ne stane na ručnom.
func TestPrijeRucnogDugRazmakSusjedSDrugomObalom(t *testing.T) {
	postavi(t, &ParoviObala, [][2]string{{"srednja", "nasuprot"}})
	p := novaPrijeRucnog(t, func(h int) bool { return h <= 66 })
	Rekonstrukcije = map[string][]Susjed{"gornja": {{Letva: "srednja", Prosla: 3, Traje: 5}}}
	p.preuzeto("nasuprot", func(int) (int, bool) { return 200, true })
	// uređaj prije rupe nije posve miran, inače se susjed ne uzima (zivi)
	if _, err := p.baza.Exec(`UPDATE readings SET level_cm = 104 WHERE station_id = ? AND measured_at = ?`,
		p.letve["srednja"].ID.String(), p.kad(62)); err != nil {
		t.Fatal(err)
	}
	p.rucno(60, 104)
	p.rucno(79, 148)
	ulaz := p.nizLetve("gornja", (*Osvjezivac).ucitajNiz)
	for h := 67; h <= 66+RekonstrukcijaTraje; h++ {
		if ulaz[h] != ulaz[66] {
			t.Errorf("%d. sat %v, želim %v: voda na susjedu stoji", h, ulaz[h], ulaz[66])
		}
	}
}

// Kartica broji samo sate koje je druga obala stvarno dala, bez ručnog koje
// se ondje ne slaže s uređajem.
func TestPrijeRucnogNapomenaDrugeObale(t *testing.T) {
	postavi(t, &ParoviObala, [][2]string{{"gornja", "srednja"}})
	p := novaPrijeRucnog(t, func(h int) bool { return h <= 66 })
	p.rucno(60, 104)
	p.rucno(79, 148)
	if z, ima := p.osvjezivac().zamjenaNaKraju(context.Background(), "gornja", p.pocetak); !ima || z.Sati != 12 {
		t.Errorf("napomena %+v (%v), želim 12 sati, od 67. do 78.", z, ima)
	}
}

// Kad je drugo ručno sedam sati iza prvog, račun rupu još premosti
// (TestPrijeRucnogKratakRazmak). Od osam sati naviše bez susjeda ostaje uređaj.
func TestPrijeRucnogGranicaBezSusjeda(t *testing.T) {
	for _, razmak := range []int{8, 9, 12} {
		p := novaPrijeRucnog(t, svaki)
		Rekonstrukcije = map[string][]Susjed{}
		p.rucno(80-razmak, 104)
		p.rucno(80, 148)
		uredjajDo(t, fmt.Sprintf("razmak %d h", razmak), p.ulaz(), 80, 148)
	}
}

// Letvi s drugom obalom sati bez uređaja popunjava ona. Sati između dva
// ručna ne vrate se s druge obale na razinu uređaja: kratak razmak premosti
// račun, a dulji popuni rekonstrukcija. Dok uređaj čeka, sate iza ručnog
// daje druga obala, kao i dosad.
func TestPrijeRucnogUzDruguObalu(t *testing.T) {
	for ime, x := range map[string]struct {
		a    int
		skok float64
	}{"kratak razmak": {75, 9}, "dug razmak": {56, 9}} {
		postavi(t, &ParoviObala, [][2]string{{"srednja", "gornja"}})
		p := novaPrijeRucnog(t, svaki)
		p.rucno(x.a, 104)
		p.rucno(80, 148)
		ulaz := p.ulaz()
		if skok := najveciSkok(t, ulaz, x.a-5, 80); skok > x.skok {
			t.Errorf("%s: skok od %v cm u satu, želim najviše %v", ime, skok, x.skok)
		}
		if ulaz[x.a] != 104 || ulaz[80] != 148 {
			t.Errorf("%s: u satima ručnih %v i %v", ime, ulaz[x.a], ulaz[80])
		}
		if _, ima := ulaz[76]; ima != (ime == "dug razmak") {
			t.Errorf("%s: 76. sat popunjen: %v", ime, ima)
		}
		if a, b := ulaz[81], ulaz[90]; b-a != float64(susjedCm(90)-susjedCm(81)) {
			t.Errorf("%s: iza ručnog 81. sat %v, 90. sat %v, a druga obala %d i %d", ime, a, b, susjedCm(81), susjedCm(90))
		}
	}
}

// Kvar koji je operater označio usred niza ne prekida ga: ručno iz kvara
// ostaje u računu, a uređaj se ne uzima ni prije njega.
func TestPrijeRucnogKvarUNizu(t *testing.T) {
	p := novaPrijeRucnog(t, svaki)
	Rekonstrukcije = map[string][]Susjed{}
	p.rucno(37, 101)
	p.rucno(43, 125)
	p.rucno(46, 140)
	p.rucno(49, 160)
	kvar := plato.Kvar{Od: p.kad(44), Do: p.kad(47), Oznaka: &plato.Oznaka{ID: "o", Od: p.kad(44), Do: p.kad(47)}}
	o := p.osvjezivac()
	o.Kvarovi = kvaroviPoLetvi{"srednja": {kvar}}
	n, err := o.ucitajNiz(context.Background(), Izvor{Letva: "srednja", Velicina: "vodostaj"}, p.pocetak)
	if err != nil {
		t.Fatal(err)
	}
	zelim := map[int]float64{37: 101, 43: 125, 46: 140, 49: 160}
	for h := range 37 {
		zelim[h] = 100
	}
	ulaz := map[int]float64{}
	for i, s := range n.Sati {
		ulaz[int(s-p.pocetak.Unix()/3600)] = n.Iznosi[i]
	}
	if !maps.Equal(ulaz, zelim) {
		t.Errorf("ulaz %v, želim %v", ulaz, zelim)
	}
}
