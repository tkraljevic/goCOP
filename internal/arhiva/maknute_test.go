package arhiva

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Brojevi su izmišljeni; važni su samo nizovi koji ostaju ili odlaze.

// racunaloProbe je arhiva jednog računala. Gradi iz vlastitog stabla, kao
// računalo koje preuzima izvore, i prima pakete, kao svako drugo.
type racunaloProbe struct {
	t           *testing.T
	ime         string
	koren, baza string
	db          *sql.DB
	izdanje     int
}

func novoRacunalo(t *testing.T, ime string) *racunaloProbe {
	t.Helper()
	mapa := t.TempDir()
	r := &racunaloProbe{t: t, ime: ime, koren: filepath.Join(mapa, "stablo"), baza: filepath.Join(mapa, "arhiva.db")}
	db, err := sql.Open("sqlite", r.baza)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := PripremiPraznu(db); err != nil {
		t.Fatal(err)
	}
	r.db = db
	return r
}

// upisi stavlja u stablo satni vodostaj izvora za letvu vodograd i vraća
// stazu datoteke.
func (r *racunaloProbe) upisi(izvor string, od, do int) string {
	r.t.Helper()
	var redci []Redak
	for h := od; h <= do; h++ {
		redci = append(redci, Redak{Vrijeme: sat(h), Vrijednost: float64(100 + h)})
	}
	put, err := Upisi(r.koren, "dunav", "vodograd", izvor, "vodostaj", "satni", redci)
	if err != nil {
		r.t.Fatal(err)
	}
	return put
}

func (r *racunaloProbe) gradi() {
	r.t.Helper()
	if _, err := Izgradi(r.koren, r.baza, "vodograd", nil); err != nil {
		r.t.Fatal(err)
	}
}

// makni briše datoteku niza iz stabla i miče niz iz arhive, kako to radi
// čovjek na stranici nizova bez datoteke.
func (r *racunaloProbe) makni(izvor, put string) {
	r.t.Helper()
	if err := os.Remove(put); err != nil {
		r.t.Fatal(err)
	}
	if _, err := MakniNiz(r.db, r.baza, r.koren, "vodograd", izvor, "vodostaj", "satni"); err != nil {
		r.t.Fatal(err)
	}
}

// paket izdaje iduće izdanje letve vodograd. Paket putuje do primatelja, pa
// je nastao malo prije ugradnje: gradnja na primatelju u istoj sekundi u
// kojoj je paket nastao izgledala bi kao niz koji gradnja nije dirala.
func (r *racunaloProbe) paket() *Sadrzaj {
	r.t.Helper()
	r.izdanje++
	var b bytes.Buffer
	if _, err := Izvezi(r.db, "vodograd", r.izdanje, r.ime, &b); err != nil {
		r.t.Fatal(err)
	}
	s, err := Procitaj(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		r.t.Fatal(err)
	}
	s.Manifest.Nastalo = s.Manifest.Nastalo.Add(-time.Minute)
	return s
}

func (r *racunaloProbe) ugradi(s *Sadrzaj) {
	r.t.Helper()
	if err := Ugradi(r.db, r.baza, s); err != nil {
		r.t.Fatal(err)
	}
}

// nizovi su izvori nizova letve vodograd, abecedom.
func (r *racunaloProbe) nizovi() []string {
	r.t.Helper()
	rows, err := r.db.Query(`SELECT izvor FROM nizovi WHERE letva = 'vodograd' ORDER BY izvor`)
	if err != nil {
		r.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var izvor string
		if err := rows.Scan(&izvor); err != nil {
			r.t.Fatal(err)
		}
		out = append(out, izvor)
	}
	return out
}

func (r *racunaloProbe) imaNizove(sto string, ocekivano ...string) {
	r.t.Helper()
	if got := r.nizovi(); !slices.Equal(got, ocekivano) {
		r.t.Errorf("%s: %s ima nizove %v, a treba %v", sto, r.ime, got, ocekivano)
	}
}

// maknute su izvori s popisa maknutih letve vodograd, abecedom.
func (r *racunaloProbe) maknute() []string {
	r.t.Helper()
	m, err := maknuteZaPaket(r.db, "vodograd", nil)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for _, s := range m {
		out = append(out, s.Izvor)
	}
	return out
}

func izvoriPopisa(s *Sadrzaj) []string {
	var out []string
	for _, m := range s.Manifest.Maknuto {
		out = append(out, m.Izvor)
	}
	return out
}

func (r *racunaloProbe) sagradenoOvdje() bool {
	r.t.Helper()
	ovdje, err := sagradenoNakonPrimanja(r.db, "vodograd")
	if err != nil {
		r.t.Fatal(err)
	}
	return ovdje
}

// Ured je letvu primio od laptopa, a uz to ima i niz koji je sam sagradio
// iz svog stabla. Paket laptopa taj niz ne nosi, pa ga ugradnja ne smije
// odnijeti, a spoj ga mora imati. Zbog vlastitog niza letva je sagrađena
// ovdje, pa i idući paket laptopa ide na usporedbu. Usporedba gleda samo
// skupine koje paket nosi, pa paket koji vlastiti niz ne nosi ništa ne gubi.
func TestUgradnjaCuvaVlastitiNizPrimatelja(t *testing.T) {
	laptop, ured := novoRacunalo(t, "laptop"), novoRacunalo(t, "ured")
	laptop.upisi("cop", 0, 9)
	laptop.gradi()
	ured.upisi("hv-uzivo", 10, 14)
	ured.gradi()

	ured.ugradi(laptop.paket())
	ured.imaNizove("nakon ugradnje", "cop", "hv-uzivo")
	if n := broj(t, ured.db, `SELECT count(*) FROM ocitanja WHERE niz =
		(SELECT id FROM nizovi WHERE izvor = 'hv-uzivo')`); n != 5 {
		t.Errorf("vlastiti niz ima %d očitanja, a treba 5", n)
	}
	if n := broj(t, ured.db, `SELECT count(*) FROM spoj WHERE letva = 'vodograd' AND korak = 'satni'
		AND izvor = 'hv-uzivo'`); n == 0 {
		t.Error("vlastiti niz nije ušao u spoj nakon ugradnje")
	}
	if !ured.sagradenoOvdje() {
		t.Error("vlastita skupina koju paket ne nosi ne čini letvu sagrađenom ovdje")
	}
	if g, err := GubitakUArhivi(ured.db, laptop.paket()); err != nil || g.Ima() {
		t.Errorf("paket koji ne nosi vlastiti niz odnio bi %d očitanja (%v)", g.Ocitanja, err)
	}
	ured.gradi()
	ured.imaNizove("nakon ponovne gradnje", "cop", "hv-uzivo")
}

// Popis nizova bez datoteke: niz koji je stigao paketom nije sa stabla, pa
// ga na popisu nema. Vlastiti niz koji je ugradnja zadržala jest sa stabla:
// kad mu nestane datoteka, dolazi na popis i čovjek ga može maknuti. Letvu
// kojoj u stablu nema nijedne datoteke popis ne gleda, pa ured drži još
// jedan vlastiti niz.
func TestPopisBezDatotekeNakonUgradnje(t *testing.T) {
	laptop, ured := novoRacunalo(t, "laptop"), novoRacunalo(t, "ured")
	laptop.upisi("cop", 0, 9)
	laptop.gradi()
	vlastiti := ured.upisi("hv-uzivo", 10, 14)
	ured.upisi("dhmz", 10, 12)
	ured.gradi()
	ured.ugradi(laptop.paket())

	bez := func() []string {
		t.Helper()
		s, err := Sirotani(ured.db, ured.koren)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, o := range s {
			if !o.Snimka && !o.Krivulje {
				out = append(out, o.Izvor)
			}
		}
		return out
	}
	if got := bez(); len(got) != 0 {
		t.Errorf("primljeni niz je na popisu bez datoteke: %v", got)
	}
	ured.makni("hv-uzivo", vlastiti)
	ured.imaNizove("vlastiti niz bez datoteke maknut", "cop", "dhmz")
	if got := ured.maknute(); !slices.Equal(got, []string{"hv-uzivo"}) {
		t.Errorf("maknuti vlastiti niz nije na popisu maknutih: %v", got)
	}
}

// Niz koji je stigao paketom, pa ga je ovo računalo sagradilo iz svog
// stabla, čini letvu sagrađenom ovdje. Isto vrijedi za vlastiti niz u
// skupini koja je stigla paketom, ali ne za ispravljeni niz.
func TestSagradenoOvdjeGledaPrimljeneSkupine(t *testing.T) {
	laptop, ured := novoRacunalo(t, "laptop"), novoRacunalo(t, "ured")
	laptop.upisi("cop", 0, 9)
	laptop.gradi()
	ured.ugradi(laptop.paket())
	if ured.sagradenoOvdje() {
		t.Fatal("netaknuta primljena letva izgleda sagrađena ovdje")
	}

	ured.upisi("cop"+NastavakIspravljeno, 3, 4)
	ured.gradi()
	if ured.sagradenoOvdje() {
		t.Error("vlastiti ispravljeni niz u primljenoj skupini čini letvu sagrađenom ovdje")
	}
	ured.upisi("cop"+nastavakKvara, 5, 6)
	ured.gradi()
	if !ured.sagradenoOvdje() {
		t.Error("vlastiti niz u primljenoj skupini ne čini letvu sagrađenom ovdje")
	}

	drugi := novoRacunalo(t, "drugi")
	drugi.ugradi(laptop.paket())
	drugi.upisi("cop", 0, 12)
	drugi.gradi()
	if !drugi.sagradenoOvdje() {
		t.Error("primljeni niz sagrađen ovdje ne čini letvu sagrađenom ovdje")
	}
}

// Paket zamjenjuje cijelu skupinu koju nosi: izvorni niz, niz -kvar i
// ispravljeni niz. Niz premješten cijeli u -kvar zamjenjuje izvorni, jer je
// to ista skupina. Ostale skupine ostaju.
func TestNosenaSkupinaZamjenjujeCijelu(t *testing.T) {
	primatelj := novoRacunalo(t, "primatelj")
	for _, n := range []nizProbe{
		{"cop", "vodostaj", satni(0, 9)},
		{"cop" + nastavakKvara, "vodostaj", satni(10, 11)},
		{"cop" + NastavakIspravljeno, "vodostaj", satni(2, 3)},
		{"his", "vodostaj", satni(0, 9)},
	} {
		upisiNiz(t, primatelj.db, "vodograd", n.izvor, n.velicina, "satni", n.z...)
	}

	s := paketSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 4)})
	primatelj.ugradi(s)
	primatelj.imaNizove("paket nosi samo izvorni niz", "cop", "his")
	if n := broj(t, primatelj.db, `SELECT zapisa FROM nizovi WHERE izvor = 'cop'`); n != 5 {
		t.Errorf("niz iz paketa ima %d zapisa, a treba 5", n)
	}

	kvar := paketSNizovima(t, nizProbe{"cop" + nastavakKvara, "vodostaj", satni(0, 4)})
	kvar.Manifest.Izdanje = 2
	primatelj.ugradi(kvar)
	primatelj.imaNizove("niz premješten u -kvar", "cop"+nastavakKvara, "his")
	if n := broj(t, primatelj.db, `SELECT count(*) FROM ocitanja WHERE niz NOT IN (SELECT id FROM nizovi)`); n != 0 {
		t.Errorf("ostalo je %d očitanja bez niza", n)
	}

	ispravljeno := paketSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 4)},
		nizProbe{"cop" + NastavakIspravljeno, "vodostaj", satni(1, 1)})
	ispravljeno.Manifest.Izdanje = 3
	primatelj.ugradi(ispravljeno)
	primatelj.imaNizove("paket s ispravljenim nizom", "cop", "cop"+NastavakIspravljeno, "his")
}

// Izdavatelj makne niz. Popis maknutih putuje paketom i briše niz koji su
// primatelji primili ranije, i kod računala koje je preskočilo izdanje s
// micanjem. Primatelj popis prepisuje u svoj i šalje ga dalje kad sam izdaje.
func TestMaknutiNizPutujePopisom(t *testing.T) {
	a := novoRacunalo(t, "a")
	a.upisi("cop", 0, 9)
	his := a.upisi("his", 0, 9)
	a.gradi()
	p1 := a.paket()
	if len(p1.Manifest.Maknuto) != 0 {
		t.Fatalf("paket bez micanja nosi popis %v", p1.Manifest.Maknuto)
	}
	b, c, d := novoRacunalo(t, "b"), novoRacunalo(t, "c"), novoRacunalo(t, "d")
	for _, r := range []*racunaloProbe{b, c, d} {
		r.ugradi(p1)
	}

	a.makni("his", his)
	if got := a.maknute(); !slices.Equal(got, []string{"his"}) {
		t.Fatalf("popis maknutih kod izdavatelja: %v", got)
	}
	p2 := a.paket()
	if got := izvoriPopisa(p2); !slices.Equal(got, []string{"his"}) {
		t.Fatalf("paket nosi popis %v", got)
	}
	b.ugradi(p2)
	b.imaNizove("primatelj izdanja s micanjem", "cop")
	if got := b.maknute(); !slices.Equal(got, []string{"his"}) {
		t.Errorf("primatelj nije prepisao popis: %v", got)
	}

	p3 := a.paket()
	c.ugradi(p3)
	c.imaNizove("primatelj koji je preskočio izdanje s micanjem", "cop")

	b.izdanje = 3
	p4 := b.paket()
	if got := izvoriPopisa(p4); !slices.Equal(got, []string{"his"}) {
		t.Fatalf("paket primatelja nosi popis %v", got)
	}
	d.ugradi(p4)
	d.imaNizove("primatelj paketa računala koje je popis primilo", "cop")
}

// Popis briše samo nizove koje je primatelj primio paketom prije micanja.
// Niz koji je primatelj sam sagradio ostaje. Zapis s popisa ostaje dok
// gradnja niz opet ne upiše, ali ga paket koji nosi skupinu ne šalje dalje.
// Niz primljen od paketa koji je nastao poslije micanja ostaje. Sat se gleda
// s razmakom od deset minuta.
func TestPopisMaknutihBriseSamoStaroPrimljeno(t *testing.T) {
	a := novoRacunalo(t, "a")
	a.upisi("cop", 0, 9)
	his := a.upisi("his", 0, 9)
	a.gradi()
	p1 := a.paket()

	vlastiti := novoRacunalo(t, "vlastiti")
	vlastiti.ugradi(p1)
	vlastiti.upisi("his", 0, 12)
	vlastiti.gradi()

	poslije := novoRacunalo(t, "poslije")
	kasni := *p1
	poslije.ugradi(&kasni)

	a.makni("his", his)
	p2 := a.paket()
	maknuto, err := time.Parse(time.RFC3339, p2.Manifest.Maknuto[0].Maknuto)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := poslije.db.Exec(`UPDATE nizovi SET primljen = ?, osvjezeno = ? WHERE izvor = 'his'`,
		maknuto.Add(11*time.Minute).Format(time.RFC3339), maknuto.Add(11*time.Minute).Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	unutarRazmaka := novoRacunalo(t, "unutar-razmaka")
	unutarRazmaka.ugradi(p1)
	if _, err := unutarRazmaka.db.Exec(`UPDATE nizovi SET primljen = ?, osvjezeno = ? WHERE izvor = 'his'`,
		maknuto.Add(9*time.Minute).Format(time.RFC3339), maknuto.Add(9*time.Minute).Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}

	vlastiti.ugradi(p2)
	vlastiti.imaNizove("vlastiti niz", "cop", "his")
	if got := vlastiti.maknute(); !slices.Equal(got, []string{"his"}) {
		t.Errorf("gradnja skupinu nije opet upisala, a popis maknutih je %v", got)
	}
	if p := vlastiti.paket(); len(p.Manifest.Maknuto) != 0 {
		t.Errorf("paket nosi skupinu, a šalje je i kao maknutu: %v", izvoriPopisa(p))
	}
	vlastiti.upisi("his", 0, 13)
	vlastiti.gradi()
	if got := vlastiti.maknute(); len(got) != 0 {
		t.Errorf("gradnja je opet upisala skupinu, a ona je ostala na popisu maknutih: %v", got)
	}
	poslije.ugradi(p2)
	poslije.imaNizove("niz primljen jedanaest minuta poslije micanja", "cop", "his")
	unutarRazmaka.ugradi(p2)
	unutarRazmaka.imaNizove("niz primljen devet minuta poslije micanja", "cop")
}

// Preuzimanje izvora prelazi s ureda na laptop i natrag. Ured makne niz
// kad ga prestane preuzimati, a laptop ga od tada gradi sam: popis s ureda
// ne smije odnijeti laptopov niz, a laptopov paket ga ne šalje dalje. Kad
// laptop izda letvu, ured niz opet ima, a popis maknutih se kod njega očisti.
func TestPovratakUloga(t *testing.T) {
	ured, laptop := novoRacunalo(t, "ured"), novoRacunalo(t, "laptop")
	ured.upisi("cop", 0, 9)
	his := ured.upisi("his", 0, 9)
	ured.gradi()
	laptop.ugradi(ured.paket())

	ured.makni("his", his)
	laptop.upisi("his", 0, 12)
	laptop.gradi()
	laptop.ugradi(ured.paket())
	laptop.imaNizove("laptop gradi niz koji je ured maknuo", "cop", "his")
	pl := laptop.paket()
	if len(pl.Manifest.Maknuto) != 0 {
		t.Errorf("laptopov paket nosi niz, a šalje ga i kao maknut: %v", izvoriPopisa(pl))
	}

	ured.ugradi(pl)
	ured.imaNizove("ured prima niz od laptopa", "cop", "his")
	if got := ured.maknute(); len(got) != 0 {
		t.Errorf("ured je niz primio natrag, a skupina je ostala na popisu: %v", got)
	}
	if n := broj(t, ured.db, `SELECT zapisa FROM nizovi WHERE izvor = 'his'`); n != 13 {
		t.Errorf("ured ima laptopov niz s %d zapisa, a treba 13", n)
	}
	if p := ured.paket(); len(p.Manifest.Maknuto) != 0 {
		t.Errorf("ured nakon povratka niza šalje popis %v", p.Manifest.Maknuto)
	}
}

// Paket bez popisa (0.0.88 ili izdavatelj koji je niz izgubio bez micanja)
// ne briše nijedan niz koji ne nosi, ni kod istog izdavatelja.
func TestPaketBezPopisaNeBriseNistaStoNeNosi(t *testing.T) {
	a := novoRacunalo(t, "a")
	a.upisi("cop", 0, 9)
	a.upisi("his", 0, 9)
	a.gradi()
	b := novoRacunalo(t, "b")
	b.ugradi(a.paket())

	if _, err := a.db.Exec(`DELETE FROM nizovi WHERE izvor = 'his'`); err != nil {
		t.Fatal(err)
	}
	p2 := a.paket()
	if len(p2.Manifest.Maknuto) != 0 {
		t.Fatalf("niz izgubljen bez micanja ušao je u popis %v", p2.Manifest.Maknuto)
	}
	b.ugradi(p2)
	b.imaNizove("isti izdavatelj bez naslijeđene skupine", "cop", "his")

	stari := paketSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 9)})
	stari.Manifest.Izdanje = 9
	b.ugradi(stari)
	b.imaNizove("paket drugog izdavatelja bez popisa", "cop", "his")
}

// Skupina se s popisa skida kad je gradnja opet upiše: datoteka se vratila u
// stablo, pa sljedeći paket više ne nosi popis.
func TestGradnjaSkidaVracenuSkupinuSPopisa(t *testing.T) {
	a := novoRacunalo(t, "a")
	a.upisi("cop", 0, 9)
	his := a.upisi("his", 0, 9)
	a.gradi()
	a.makni("his", his)
	if got := a.maknute(); !slices.Equal(got, []string{"his"}) {
		t.Fatalf("popis maknutih: %v", got)
	}
	a.upisi("his", 0, 9)
	a.gradi()
	if got := a.maknute(); len(got) != 0 {
		t.Errorf("vraćena skupina ostala je na popisu: %v", got)
	}
	if p := a.paket(); len(p.Manifest.Maknuto) != 0 {
		t.Errorf("paket nosi popis %v", p.Manifest.Maknuto)
	}
}

// Micanje dijela skupine ne upisuje skupinu u popis; tek kad nestane i
// zadnji njezin niz. Ponovno micanje pomiče trenutak, a primljeni popis
// zadržava kasnije micanje.
func TestMicanjeDijelaSkupine(t *testing.T) {
	r := novoRacunalo(t, "r")
	upisiNiz(t, r.db, "vodograd", "cop", "vodostaj", "satni", satni(0, 1)...)
	upisiNiz(t, r.db, "vodograd", "cop"+nastavakKvara, "vodostaj", "satni", satni(2, 3)...)
	if err := makniIzNizova(r.db, "vodograd", "cop", "vodostaj", "satni"); err != nil {
		t.Fatal(err)
	}
	if got := r.maknute(); len(got) != 0 {
		t.Fatalf("skupina s nizom -kvar ušla je u popis: %v", got)
	}
	if err := makniIzNizova(r.db, "vodograd", "cop"+nastavakKvara, "vodostaj", "satni"); err != nil {
		t.Fatal(err)
	}
	if got := r.maknute(); !slices.Equal(got, []string{"cop"}) {
		t.Fatalf("popis nakon zadnjeg niza skupine: %v", got)
	}

	if err := primiMaknute(r.db, "vodograd", []MaknutaSkupina{{"cop", "vodostaj", "satni", "2020-01-01T00:00:00Z"}}); err != nil {
		t.Fatal(err)
	}
	m, err := maknuteZaPaket(r.db, "vodograd", nil)
	if err != nil {
		t.Fatal(err)
	}
	if m[0].Maknuto == "2020-01-01T00:00:00Z" {
		t.Error("ranije micanje iz paketa pregazilo je kasnije")
	}
	if err := primiMaknute(r.db, "vodograd", []MaknutaSkupina{{"cop", "vodostaj", "satni", "2999-01-01T00:00:00Z"}}); err != nil {
		t.Fatal(err)
	}
	m, err = maknuteZaPaket(r.db, "vodograd", nil)
	if err != nil {
		t.Fatal(err)
	}
	if m[0].Maknuto != "2999-01-01T00:00:00Z" {
		t.Errorf("kasnije micanje iz paketa nije upisano: %v", m)
	}
}

func TestOsnovnaSkupina(t *testing.T) {
	for izvor, osnovni := range map[string]string{
		"cop":                         "cop",
		"cop-kvar":                    "cop",
		"cop-ispravljeno":             "cop",
		"cop-ispravljeno-kvar":        "cop",
		"cop-kvar-ispravljeno":        "cop",
		"hv-uzivo":                    "hv-uzivo",
		"kvar":                        "kvar",
		"cop-ispravljeno-ispravljeno": "cop",
	} {
		if got := osnovnaSkupina(izvor, "vodostaj", "satni").izvor; got != osnovni {
			t.Errorf("osnovni izvor od %q = %q, a treba %q", izvor, got, osnovni)
		}
	}
}

// Paket bez popisa potpisuje se kao i prije popisa. Popis je u potpisu:
// paket kojem je popis maknut ili promijenjen ne prolazi provjeru.
func TestPopisMaknutihUPotpisu(t *testing.T) {
	m := Manifest{Inacica: 2, Letva: "vodograd", Izdanje: 3, Izdao: "a", Otisak: "abc",
		Nizova: 1, Zapisa: 10, Od: "2027-01-15", Do: "2027-01-16"}
	dijelovi := []DioPaketa{{Ime: "nizovi.json", Otisak: "x", Bajtova: 4}}
	staro := "inacica\t2\nletva\tvodograd\nizdanje\t3\nizdao\ta\notisak\tabc\nnizova\t1\nzapisa\t10\n" +
		"od\t2027-01-15\ndo\t2027-01-16\ndio\tnizovi.json x 4\n"
	if got := string(kanonski(m, dijelovi)); got != staro {
		t.Errorf("paket bez popisa potpisuje se drukčije nego prije:\n%s", got)
	}
	m.Maknuto = []MaknutaSkupina{{"his", "vodostaj", "satni", "2027-01-16T08:00:00Z"}}
	if got := string(kanonski(m, dijelovi)); !strings.Contains(got, "do\t2027-01-16\nmaknuto\this vodostaj satni 2027-01-16T08:00:00Z\ndio\t") {
		t.Errorf("popis nije u potpisu:\n%s", got)
	}

	_, tajni, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	p := potpisi(m, dijelovi, tajni)
	if _, err := ProvjeriPotpis(m, dijelovi, p); err != nil {
		t.Fatalf("potpis s popisom ne prolazi: %v", err)
	}
	bez := m
	bez.Maknuto = nil
	if _, err := ProvjeriPotpis(bez, dijelovi, p); err == nil {
		t.Error("paket kojem je popis maknut prošao je provjeru potpisa")
	}
	drugo := m
	drugo.Maknuto = []MaknutaSkupina{{"his", "vodostaj", "satni", "2027-01-16T09:00:00Z"}}
	if _, err := ProvjeriPotpis(drugo, dijelovi, p); err == nil {
		t.Error("paket s promijenjenim popisom prošao je provjeru potpisa")
	}
}

// Potpisan paket s popisom čita se i ugrađuje.
func TestPotpisanPaketSPopisom(t *testing.T) {
	_, tajni, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	PostaviKljucIzdavaca(tajni)
	defer PostaviKljucIzdavaca(nil)
	a := novoRacunalo(t, "a")
	a.upisi("cop", 0, 9)
	his := a.upisi("his", 0, 9)
	a.gradi()
	b := novoRacunalo(t, "b")
	b.ugradi(a.paket())
	a.makni("his", his)
	p := a.paket()
	if len(p.PotpisaoKljuc) == 0 || len(p.Manifest.Maknuto) != 1 {
		t.Fatalf("potpisan paket s popisom: ključ %d, popis %v", len(p.PotpisaoKljuc), p.Manifest.Maknuto)
	}
	b.ugradi(p)
	b.imaNizove("potpisan paket s popisom", "cop")
}

func TestProvjeraPopisaMaknutih(t *testing.T) {
	dobar := MaknutaSkupina{"his", "vodostaj", "satni", "2027-01-16T08:00:00Z"}
	m := Manifest{Inacica: 2, Letva: "vodograd", Maknuto: []MaknutaSkupina{dobar}}
	if err := provjeriManifest(m); err != nil {
		t.Fatalf("ispravan popis odbijen: %v", err)
	}
	for ime, s := range map[string]MaknutaSkupina{
		"prazan izvor":        {"", "vodostaj", "satni", dobar.Maknuto},
		"kriva veličina":      {"his", "dubina", "satni", dobar.Maknuto},
		"izvor -kvar":         {"his-kvar", "vodostaj", "satni", dobar.Maknuto},
		"ispravljeni izvor":   {"his-ispravljeno", "vodostaj", "satni", dobar.Maknuto},
		"vrijeme bez zone":    {"his", "vodostaj", "satni", "2027-01-16 08:00:00"},
		"vrijeme izvan UTC-a": {"his", "vodostaj", "satni", "2027-01-16T09:00:00+01:00"},
		"vrijeme s dijelom":   {"his", "vodostaj", "satni", "2027-01-16T08:00:00.5Z"},
	} {
		m.Maknuto = []MaknutaSkupina{s}
		if err := provjeriManifest(m); err == nil || !strings.Contains(err.Error(), "maknuta skupina") {
			t.Errorf("%s: %v", ime, err)
		}
	}
	m.Maknuto = make([]MaknutaSkupina, najviseMaknutih+1)
	if err := provjeriManifest(m); err == nil || !strings.Contains(err.Error(), "smije najviše") {
		t.Errorf("predug popis: %v", err)
	}
}

// Arhiva koju je zadnji dirao stariji program nema popis ni stupac
// primljen: paket se izdaje bez popisa, a gradnja nakon primanja gleda se
// po evidenciji.
func TestArhivaStarijegPrograma(t *testing.T) {
	db := arhivaSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 9)})
	if _, err := db.Exec(`DROP TABLE maknute_skupine`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE nizovi DROP COLUMN primljen`); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	m, err := Izvezi(db, "vodograd", 1, "a", &b)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Maknuto) != 0 {
		t.Errorf("paket stare arhive nosi popis %v", m.Maknuto)
	}
	if ovdje, err := sagradenoNakonPrimanja(db, "vodograd"); err != nil || ovdje {
		t.Errorf("stara arhiva bez primljenih izdanja: %v, %v", ovdje, err)
	}
	// micanje u staroj arhivi samo dopuni tablicu
	if err := makniIzNizova(db, "vodograd", "cop", "vodostaj", "satni"); err != nil {
		t.Fatal(err)
	}
	if n := broj(t, db, `SELECT count(*) FROM maknute_skupine`); n != 1 {
		t.Errorf("popis maknutih ima %d zapisa", n)
	}
}

// upitSKvarom je izvršitelj koji upit s tekstom kvar zamijeni drugim, da se
// vidi što radi kod kojem baza vrati grešku ili neočekivan redak.
type upitSKvarom struct {
	Izvrsitelj
	kvar, umjesto string
}

func (u upitSKvarom) Exec(upit string, args ...any) (sql.Result, error) {
	if strings.Contains(upit, u.kvar) {
		return u.Izvrsitelj.Exec(u.umjesto)
	}
	return u.Izvrsitelj.Exec(upit, args...)
}

func (u upitSKvarom) Query(upit string, args ...any) (*sql.Rows, error) {
	if strings.Contains(upit, u.kvar) {
		return u.Izvrsitelj.Query(u.umjesto)
	}
	return u.Izvrsitelj.Query(upit, args...)
}

func (u upitSKvarom) QueryRow(upit string, args ...any) *sql.Row {
	if strings.Contains(upit, u.kvar) {
		return u.Izvrsitelj.QueryRow(u.umjesto)
	}
	return u.Izvrsitelj.QueryRow(upit, args...)
}

const (
	nemaTablice = "SELECT * FROM nema_tablice"
	praznoPolje = "SELECT NULL, NULL, NULL, NULL, NULL, NULL"
)

// Svaka greška baze pri radu s popisom maknutih vraća se pozivatelju:
// ugradnja tada ne prolazi, umjesto da obriše krivo.
func TestGreskeBazeKodMaknutih(t *testing.T) {
	r := novoRacunalo(t, "r")
	upisiNiz(t, r.db, "vodograd", "cop", "vodostaj", "satni", satni(0, 1)...)
	if err := primiMaknute(r.db, "vodograd", []MaknutaSkupina{{"his", "vodostaj", "satni", "2027-01-16T08:00:00Z"}}); err != nil {
		t.Fatal(err)
	}
	s := paketSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 4)})
	s.Manifest.Maknuto = []MaknutaSkupina{{"his", "vodostaj", "satni", "2027-01-16T08:00:00Z"}}
	kvar := func(kvar, umjesto string) Izvrsitelj { return upitSKvarom{r.db, kvar, umjesto} }

	for ime, f := range map[string]func() error{
		"čitanje popisa za paket": func() error {
			_, err := maknuteZaPaket(kvar("FROM maknute_skupine", nemaTablice), "vodograd", nil)
			return err
		},
		"redak popisa za paket": func() error {
			_, err := maknuteZaPaket(kvar("FROM maknute_skupine", "SELECT NULL, NULL, NULL, NULL"), "vodograd", nil)
			return err
		},
		"provjera tablice": func() error {
			_, err := maknuteZaPaket(kvar("sqlite_master", nemaTablice), "vodograd", nil)
			return err
		},
		"čitanje skupina": func() error {
			_, err := skupineLetvi(kvar("FROM nizovi", nemaTablice), "nizovi", "")
			return err
		},
		"redak skupina": func() error {
			_, err := skupineLetvi(kvar("FROM nizovi", "SELECT NULL, NULL, NULL, NULL"), "nizovi", "")
			return err
		},
		"brisanje niza pri micanju": func() error {
			return makniIzNizova(kvar("DELETE FROM nizovi", nemaTablice), "vodograd", "cop", "vodostaj", "satni")
		},
		"tablica pri micanju": func() error {
			return zapamtiMaknutu(kvar("CREATE TABLE", nemaTablice), "vodograd", skupinaNiza{"cop", "vodostaj", "satni"})
		},
		"ostale skupine pri micanju": func() error {
			return zapamtiMaknutu(kvar("FROM nizovi", nemaTablice), "vodograd", skupinaNiza{"cop", "vodostaj", "satni"})
		},
		"upis primljenog popisa": func() error {
			return primiMaknute(kvar("INSERT INTO maknute_skupine", nemaTablice), "vodograd", s.Manifest.Maknuto)
		},
		"tablica pri skidanju s popisa": func() error {
			return zaboraviMaknutu(kvar("CREATE TABLE", nemaTablice), "vodograd", skupinaNiza{"cop", "vodostaj", "satni"})
		},
		"skidanje s popisa": func() error {
			return zaboraviMaknutu(kvar("DELETE FROM maknute_skupine", nemaTablice), "vodograd", skupinaNiza{"cop", "vodostaj", "satni"})
		},
		"brisanje očitanja pri gradnji": func() error {
			return isprazniNiz(kvar("DELETE FROM ocitanja", nemaTablice), 1, &niz{letva: "vodograd", izvor: "cop", velicina: "vodostaj", vrsta: "satni"})
		},
		"skidanje s popisa pri gradnji": func() error {
			return isprazniNiz(kvar("DELETE FROM maknute_skupine", nemaTablice), 1, &niz{letva: "vodograd", izvor: "cop", velicina: "vodostaj", vrsta: "satni"})
		},
		"skupine za usporedbu": func() error {
			_, err := skupineZaUsporedbu(kvar("SELECT DISTINCT n.izvor", nemaTablice), "vodograd", "a")
			return err
		},
		"redak skupina za usporedbu": func() error {
			_, err := skupineZaUsporedbu(kvar("SELECT DISTINCT n.izvor", "SELECT NULL, NULL, NULL"), "vodograd", "a")
			return err
		},
		"stupac izdavatelja za usporedbu": func() error {
			_, err := skupineZaUsporedbu(kvar("FROM pragma_table_info(?) WHERE name = ?", nemaTablice), "vodograd", "a")
			return err
		},
		"skupine pri usporedbi gubitka": func() error {
			_, err := GubitakUArhivi(kvar("SELECT DISTINCT n.izvor", nemaTablice), s)
			return err
		},
		"očitanja pri usporedbi gubitka": func() error {
			_, err := GubitakUArhivi(kvar("JOIN ocitanja o", nemaTablice), s)
			return err
		},
		"skidanje s popisa pri čišćenju": func() error {
			_, err := ocistiZaPaket(kvar("DELETE FROM maknute_skupine", nemaTablice), s)
			return err
		},
		"tablica nizova pri dopuni primljenog": func() error {
			return dopuniPrimljen(kvar("sqlite_master", nemaTablice))
		},
		"dopuna primljenog": func() error {
			return dopuniPrimljen(kvar("UPDATE nizovi SET primljen", nemaTablice))
		},
		"dopuna primljenog pri dopuni sheme": func() error {
			return dopuniShemu(kvar("UPDATE nizovi SET primljen", nemaTablice))
		},
		"popis maknutih uz ispravljeni niz": func() error {
			upisiNiz(t, r.db, "vodograd", Ispravljeni("his"), "vodostaj", "satni", satni(0, 1)...)
			_, err := makniIspravljeneBezDatoteke(kvar("CREATE TABLE IF NOT EXISTS maknute_skupine", nemaTablice),
				[]Sirotan{{Letva: "vodograd", Izvor: Ispravljeni("his"), Velicina: "vodostaj", Vrsta: "satni"}})
			return err
		},
		"zatečeni nizovi": func() error {
			_, err := zateceniNizovi(kvar("FROM nizovi", nemaTablice), "vodograd")
			return err
		},
		"redak zatečenih nizova": func() error {
			_, err := zateceniNizovi(kvar("FROM nizovi", praznoPolje), "vodograd")
			return err
		},
		"maknute letve": func() error {
			_, err := maknuteLetve(kvar("FROM maknute_skupine", nemaTablice), "vodograd")
			return err
		},
		"redak maknutih letve": func() error {
			_, err := maknuteLetve(kvar("FROM maknute_skupine", "SELECT NULL, NULL, NULL, NULL"), "vodograd")
			return err
		},
		"maknute pri odluci o brisanju": func() error {
			_, err := nizoviZaBrisanje(kvar("FROM maknute_skupine", nemaTablice), "vodograd", nil)
			return err
		},
		"nizovi pri odluci o brisanju": func() error {
			_, err := nizoviZaBrisanje(kvar("FROM nizovi", nemaTablice), "vodograd", nil)
			return err
		},
		"brisanje očitanja": func() error {
			return obrisiNizove(kvar("DELETE FROM ocitanja", nemaTablice), []int64{1})
		},
		"popis pri čišćenju": func() error {
			_, err := ocistiZaPaket(kvar("INSERT INTO maknute_skupine", nemaTablice), s)
			return err
		},
		"odluka pri čišćenju": func() error {
			_, err := ocistiZaPaket(kvar("SELECT id, izvor", nemaTablice), s)
			return err
		},
		"brisanje pri čišćenju": func() error {
			_, err := ocistiZaPaket(kvar("DELETE FROM ocitanja", nemaTablice), s)
			return err
		},
		"krivulje pri čišćenju": func() error {
			_, err := ocistiZaPaket(kvar("DELETE FROM hq_odsjecci", nemaTablice), s)
			return err
		},
		"porijekla pri čišćenju": func() error {
			_, err := ocistiZaPaket(kvar("SELECT izvor, velicina, vrsta, otisak, primljen_od", nemaTablice), s)
			return err
		},
		"redak porijekla": func() error {
			_, err := porijeklaNizova(kvar("SELECT izvor, velicina, vrsta, otisak, primljen_od",
				"SELECT NULL, NULL, NULL, NULL, NULL"), "vodograd")
			return err
		},
		"provjera gradnje po evidenciji": func() error {
			_, err := skupineZaUsporedbu(kvar("pragma_table_info", nemaTablice), "vodograd", "a")
			return err
		},
	} {
		// čišćenje koje padne tek na krivuljama već je obrisalo niz
		if broj(t, r.db, `SELECT count(*) FROM nizovi WHERE izvor = 'cop'`) == 0 {
			upisiNiz(t, r.db, "vodograd", "cop", "vodostaj", "satni", satni(0, 1)...)
		}
		if err := f(); err == nil {
			t.Errorf("%s: greška baze se izgubila", ime)
		}
	}
}

// Kad se ne da pročitati koje tablice i stupce arhiva ima, dopuna sheme
// stane s greškom, a popis nizova bez datoteke ne nastaje.
func TestCitanjeShemeKojeNeUspije(t *testing.T) {
	r := novoRacunalo(t, "r")
	for upit, greska := range map[string]string{
		"sqlite_master":     "provjera tablice",
		"pragma_table_info": "provjera stupca",
	} {
		greskaSadrzi(t, upit, dopuniShemu(upitSKvarom{r.db, upit, nemaTablice}), greska)
	}
	if err := r.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := nadiSirotane(r.db, nil, "", nil); err == nil {
		t.Error("popis nizova bez datoteke iz zatvorene arhive nastao je bez greške")
	}
}

// Dugi popis maknutih ne stane u međuspremnike ZIP-a, pa se dio manifesta
// piše na disk dok se manifest još upisuje. Kad disk ne prima, paket ne
// nastaje. Imena izvora su otisci, da se manifest ne da sažeti.
func TestIzvozDugogPopisaNaPunDisk(t *testing.T) {
	db := arhivaSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 9)})
	var popis []MaknutaSkupina
	for i := range 600 {
		ime := fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "izvor %d", i)))
		popis = append(popis, MaknutaSkupina{ime, "vodostaj", "satni", "2027-01-16T08:00:00Z"})
	}
	if err := primiMaknute(db, "vodograd", popis); err != nil {
		t.Fatal(err)
	}
	if _, err := Izvezi(db, "vodograd", 1, "a", &pokvarenPisac{}); !errors.Is(err, errPisanja) {
		t.Errorf("izvoz na pun disk: %v", err)
	}
}

// Svaka greška pri čitanju dodataka za paket vraća se, pa paket ne nastaje.
func TestIzvozBezDodatakaNeNastaje(t *testing.T) {
	for ime, kvar := range map[string]string{
		"krivulje": `DROP TABLE hq_odsjecci; DROP TABLE hq_krivulje`,
		"profili":  `DROP TABLE profil_tocke; DROP TABLE profili`,
		"promjene": `DROP TABLE promjene_kote`,
		"maknute":  `DROP TABLE maknute_skupine; CREATE TABLE maknute_skupine (x)`,
	} {
		db := arhivaSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 9)})
		if _, err := db.Exec(kvar); err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		if _, err := Izvezi(db, "vodograd", 1, "a", &b); err == nil {
			t.Errorf("%s: paket je nastao", ime)
		}
	}
}
