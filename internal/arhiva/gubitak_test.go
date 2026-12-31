package arhiva

import (
	"bytes"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Brojevi su izmišljeni; važna su samo vremena očitanja.

const pocetakProbe = int64(1_800_000_000)

// satni su očitanja svakog sata od sata od do sata do (uključivo), bez
// zadanih sati
func satni(od, do int, bez ...int) []zapis {
	var z []zapis
	for h := od; h <= do; h++ {
		if !slices.Contains(bez, h) {
			z = append(z, zapis{t: pocetakProbe + int64(h)*3600, v: float64(100 + h)})
		}
	}
	return z
}

func sat(h int) time.Time { return time.Unix(pocetakProbe+int64(h)*3600, 0).UTC() }

type nizProbe struct {
	izvor, velicina string
	z               []zapis
}

// arhivaSNizovima je prazna arhiva s nizovima letve vodograd
func arhivaSNizovima(t *testing.T, nizovi ...nizProbe) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := PripremiPraznu(db); err != nil {
		t.Fatal(err)
	}
	for _, n := range nizovi {
		upisiNiz(t, db, "vodograd", n.izvor, n.velicina, "satni", n.z...)
	}
	return db
}

// paketSNizovima je paket letve vodograd s tim nizovima, pročitan
func paketSNizovima(t *testing.T, nizovi ...nizProbe) *Sadrzaj {
	t.Helper()
	return paketOd(t, "cvor-b", 1, nizovi...)
}

// paketOd je paket letve vodograd s tim nizovima, izdanje izdanje, koji je
// izdalo računalo izdao
func paketOd(t *testing.T, izdao string, izdanje int, nizovi ...nizProbe) *Sadrzaj {
	t.Helper()
	db := arhivaSNizovima(t, nizovi...)
	var b bytes.Buffer
	if _, err := Izvezi(db, "vodograd", izdanje, izdao, &b); err != nil {
		t.Fatal(err)
	}
	s, err := Procitaj(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func gubitakUArhivi(t *testing.T, ovdje []nizProbe, paket ...nizProbe) Gubitak {
	t.Helper()
	g, err := GubitakUArhivi(arhivaSNizovima(t, ovdje...), paketSNizovima(t, paket...))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestGubitakNemaKadPaketNosiSve(t *testing.T) {
	ovdje := []nizProbe{{"cop", "vodostaj", satni(0, 9)}}
	if g := gubitakUArhivi(t, ovdje, nizProbe{"cop", "vodostaj", satni(0, 14)}); g.Ima() {
		t.Errorf("paket nosi sve i još pet sati, a javlja se gubitak %+v", g)
	}
}

// Zastarjelo stablo: paket seže dalje i ima više zapisa, ali mu nedostaje
// sredina koju je međuvremeni izdavatelj već objavio.
func TestGubitakRupaUSredini(t *testing.T) {
	ovdje := []nizProbe{{"cop", "vodostaj", satni(0, 19)}}
	g := gubitakUArhivi(t, ovdje, nizProbe{"cop", "vodostaj", satni(0, 30, 6, 7, 8, 9, 10, 11)})
	if g.Ocitanja != 6 || !g.Od.Equal(sat(6)) || !g.Do.Equal(sat(11)) {
		t.Errorf("gubitak = %d očitanja od %v do %v, a treba 6 od %v do %v", g.Ocitanja, g.Od, g.Do, sat(6), sat(11))
	}
}

func TestGubitakKadPaketSezeKraceOdArhive(t *testing.T) {
	ovdje := []nizProbe{{"cop", "vodostaj", satni(0, 19)}}
	if g := gubitakUArhivi(t, ovdje, nizProbe{"cop", "vodostaj", satni(0, 14)}); g.Ocitanja != 5 {
		t.Errorf("paket je stao pet sati ranije, a gubitak je %d očitanja", g.Ocitanja)
	}
}

// Odvajanje kvarova očitanja seli u -kvar niz istog izvora: ništa ne nestaje.
func TestOdvojeniKvaroviNisuGubitak(t *testing.T) {
	ovdje := []nizProbe{{"cop", "vodostaj", satni(0, 19)}}
	g := gubitakUArhivi(t, ovdje,
		nizProbe{"cop", "vodostaj", satni(0, 19, 5, 6, 7, 8, 9)},
		nizProbe{Kvarni("cop"), "vodostaj", satni(5, 9)})
	if g.Ima() {
		t.Errorf("očitanja su samo odvojena u kvar, a javlja se gubitak %+v", g)
	}
}

// I obrnuto: kad pravilo kvara prestane vrijediti, očitanja se vrate u izvorni niz.
func TestVraceniKvaroviNisuGubitak(t *testing.T) {
	ovdje := []nizProbe{{"cop", "vodostaj", satni(0, 19, 5, 6, 7)}, {Kvarni("cop"), "vodostaj", satni(5, 7)}}
	if g := gubitakUArhivi(t, ovdje, nizProbe{"cop", "vodostaj", satni(0, 19)}); g.Ima() {
		t.Errorf("očitanja su vraćena iz kvara, a javlja se gubitak %+v", g)
	}
}

// primatelj je prazna arhiva u koju su redom ugrađeni paketi
func primatelj(t *testing.T, paketi ...*Sadrzaj) *sql.DB {
	t.Helper()
	put := filepath.Join(t.TempDir(), "primatelj.db")
	db, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := PripremiPraznu(db); err != nil {
		t.Fatal(err)
	}
	for _, s := range paketi {
		if err := Ugradi(db, put, s); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

// Skupinu koju paket ne nosi ugradnja ne dira (Odluke (17. 12. 2026.)), pa
// pri primanju nije gubitak: ni kad je paket izdao isti izdavatelj, ni drugi,
// ni kad je letva sagrađena ovdje.
func TestSkupinaKojuPaketNeNosiNijeGubitak(t *testing.T) {
	cop := nizProbe{"cop", "vodostaj", satni(0, 9)}
	db := primatelj(t, paketOd(t, "cvor-a", 1, cop), paketOd(t, "cvor-b", 2, cop, nizProbe{"hv-uzivo", "vodostaj", satni(0, 9)}))
	for _, izdao := range []string{"cvor-a", "cvor-b"} {
		g, err := GubitakUArhivi(db, paketOd(t, izdao, 3, nizProbe{"cop", "vodostaj", satni(0, 14)}))
		if err != nil {
			t.Fatal(err)
		}
		if g.Ima() || len(g.Nizovi) > 0 {
			t.Errorf("paket s %s bez živog niza: gubitak %+v", izdao, g)
		}
	}

	ovdje := []nizProbe{{"cop", "vodostaj", satni(0, 9)}, {"his", "temperatura", satni(0, 1)}}
	if g := gubitakUArhivi(t, ovdje, nizProbe{"cop", "vodostaj", satni(0, 9)}); g.Ima() {
		t.Errorf("letva sagrađena ovdje: gubitak %+v", g)
	}
}

// Pri objavi drugog izdavatelja skupine kojih u novom paketu nema idu
// abecedom; rupa u skupini koju paket nosi nije skupina koje nema. Vrsta se
// piše samo kad niz nije satni.
func TestNizoviKojihNemaUGubitku(t *testing.T) {
	prije := paketOd(t, "cvor-a", 1, nizProbe{"cop", "vodostaj", satni(0, 9)}, nizProbe{"radar", "vodostaj", satni(0, 9)},
		nizProbe{"his", "temperatura", satni(0, 9)})
	g := GubitakPremaPaketu(prije, paketOd(t, "cvor-b", 2, nizProbe{"cop", "vodostaj", satni(0, 9, 3, 4, 5)}))
	if g.Ocitanja != 23 || !slices.Equal(g.Nizovi, []string{"his (temperatura)", "radar (vodostaj)"}) {
		t.Errorf("gubitak %+v", g)
	}
	if s := (skupinaNiza{"dhmz", "oborina", "dnevni"}).String(); s != "dhmz (oborina, dnevni)" {
		t.Errorf("dnevni niz riječima: %q", s)
	}
}

// Pri objavi: paket ovog računala bez niza koji je objavilo drugo računalo
// odnio bi taj niz računalu na 0.0.88, osim kad ga je ovo računalo namjerno
// maknulo (popis maknutih). Novi paket istog izdavatelja smije ga maknuti.
func TestGubitakPremaPaketuDrugogIzdavatelja(t *testing.T) {
	cop := nizProbe{"cop", "vodostaj", satni(0, 9)}
	prije := paketOd(t, "cvor-a", 1, cop, nizProbe{"hv-uzivo-kvar", "vodostaj", satni(0, 9)})
	novi := paketOd(t, "cvor-b", 2, cop)
	if g := GubitakPremaPaketu(prije, novi); g.Ocitanja != 10 || !slices.Equal(g.Nizovi, []string{"hv-uzivo (vodostaj)"}) {
		t.Errorf("drugi izdavatelj: gubitak %+v, a treba 10 očitanja niza hv-uzivo", g)
	}
	novi.Manifest.Maknuto = []MaknutaSkupina{{"hv-uzivo", "vodostaj", "satni", "2027-01-16T08:00:00Z"}}
	if g := GubitakPremaPaketu(prije, novi); g.Ima() {
		t.Errorf("drugi izdavatelj je namjerno maknuo niz, a javlja se gubitak %+v", g)
	}
	if g := GubitakPremaPaketu(prije, paketOd(t, "cvor-a", 2, cop)); g.Ima() {
		t.Errorf("isti izdavatelj je sam maknuo niz, a javlja se gubitak %+v", g)
	}
}

func TestDvaOcitanjaZaredomSeTrpe(t *testing.T) {
	ovdje := []nizProbe{{"cop", "vodostaj", satni(0, 19)}}
	if g := gubitakUArhivi(t, ovdje, nizProbe{"cop", "vodostaj", satni(0, 19, 5, 6, 12)}); g.Ima() {
		t.Errorf("nedostaju dva očitanja zaredom i jedno samo, a javlja se gubitak %+v", g)
	}
	if g := gubitakUArhivi(t, ovdje, nizProbe{"cop", "vodostaj", satni(0, 19, 5, 6, 7)}); g.Ocitanja != 3 {
		t.Errorf("nedostaju tri očitanja zaredom, a gubitak je %d", g.Ocitanja)
	}
}

// Spoj se slaže iz ostalih nizova, pa se ne uspoređuje.
func TestSpojSeNeUsporeduje(t *testing.T) {
	ovdje := []nizProbe{{"cop", "vodostaj", satni(0, 9)}, {"spoj", "vodostaj", satni(0, 19)}}
	g := gubitakUArhivi(t, ovdje, nizProbe{"cop", "vodostaj", satni(0, 9)}, nizProbe{"spoj", "vodostaj", satni(0, 9)})
	if g.Ima() {
		t.Errorf("razlika je samo u spoju, a javlja se gubitak %+v", g)
	}
}

func TestGubitakPremaPaketu(t *testing.T) {
	prije := paketSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 19)})
	novi := paketSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 30, 8, 9, 10, 11)})
	if g := GubitakPremaPaketu(prije, novi); g.Ocitanja != 4 || !g.Od.Equal(sat(8)) {
		t.Errorf("gubitak prema prethodnom paketu = %+v, a treba 4 očitanja od %v", g, sat(8))
	}
	if g := GubitakPremaPaketu(novi, novi); g.Ima() {
		t.Errorf("isti paket, a javlja se gubitak %+v", g)
	}
}

func TestRazdobljeGubitka(t *testing.T) {
	dan := time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC)
	if s := (Gubitak{Ocitanja: 3, Od: dan, Do: dan.Add(5 * time.Hour)}).Razdoblje(time.UTC); s != "za 15. 12. 2026." {
		t.Errorf("isti dan: %q", s)
	}
	if s := (Gubitak{Ocitanja: 3, Od: dan, Do: dan.AddDate(0, 0, 5)}).Razdoblje(time.UTC); s != "od 15. 12. 2026. do 20. 12. 2026." {
		t.Errorf("više dana: %q", s)
	}
}

// sagradenoNakonPrimanja javlja bi li paket zadnjeg izdavatelja letve išao
// na usporedbu: je li ijedna skupina sagrađena ovdje ili primljena od
// drugog izdavatelja.
func sagradenoNakonPrimanja(db Izvrsitelj, letva string) (bool, error) {
	p, err := Primljeno(db, letva)
	if err != nil || p == nil {
		return false, err
	}
	k, err := skupineZaUsporedbu(db, letva, p.Izdao)
	return len(k) > 0, err
}

// Ured je primao pakete kućnog servera, a poslije je letvu sagradio iz svog
// stabla: tada ono što ima nije više samo primljeno izdanje.
// Arhiva nadograđena sa starijeg programa nema stupaca nastanka dok se u
// nju prvi put ne ugradi; provjera ih tada ne traži.
func TestSagradenoNakonPrimanjaBezStupacaNastanka(t *testing.T) {
	db := arhivaSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 9)})
	for _, upit := range []string{
		`ALTER TABLE primljena_izdanja DROP COLUMN nastalo_otisak`,
		`ALTER TABLE primljena_izdanja DROP COLUMN nastalo`,
		`INSERT INTO primljena_izdanja (letva, izdanje, otisak, izdao, primljeno)
			VALUES ('vodograd', 3, 'abc', 'cvor-a', '2026-12-10T08:00:00Z')`,
		`UPDATE nizovi SET osvjezeno = '2026-12-10T08:05:00Z'`,
	} {
		if _, err := db.Exec(upit); err != nil {
			t.Fatal(err)
		}
	}
	if ovdje, err := sagradenoNakonPrimanja(db, "vodograd"); err != nil || ovdje {
		t.Fatalf("sat izdavatelja pet minuta ispred: %v, %v", ovdje, err)
	}
	if _, err := db.Exec(`UPDATE nizovi SET osvjezeno = '2026-12-10T09:00:00Z'`); err != nil {
		t.Fatal(err)
	}
	if ovdje, err := sagradenoNakonPrimanja(db, "vodograd"); err != nil || !ovdje {
		t.Fatalf("gradnja sat nakon primanja: %v, %v", ovdje, err)
	}
}

func TestSagradenoNakonPrimanjaUZatvorenojArhivi(t *testing.T) {
	db := arhivaSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 9)})
	db.Close()
	if _, err := sagradenoNakonPrimanja(db, "vodograd"); err == nil {
		t.Fatal("zatvorena arhiva bez greške")
	}
}

func TestSagradenoNakonPrimanja(t *testing.T) {
	db := arhivaSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 9)}, nizProbe{"spoj", "vodostaj", satni(0, 9)},
		nizProbe{"cop" + NastavakIspravljeno, "vodostaj", satni(0, 9)})
	// evidencija iz programa prije stupca nastalo
	if _, err := db.Exec(`INSERT INTO primljena_izdanja (letva, izdanje, otisak, izdao, primljeno)
		VALUES ('vodograd', 3, 'abc', 'cvor-a', '2026-12-10T08:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	osvjezi := func(izvor, kad string) {
		t.Helper()
		if _, err := db.Exec(`UPDATE nizovi SET osvjezeno = ? WHERE izvor = ?`, kad, izvor); err != nil {
			t.Fatal(err)
		}
	}
	provjeri := func(ocekivano bool, sto string) {
		t.Helper()
		ovdje, err := sagradenoNakonPrimanja(db, "vodograd")
		if err != nil {
			t.Fatal(err)
		}
		if ovdje != ocekivano {
			t.Errorf("%s: sagrađeno nakon primanja = %v", sto, ovdje)
		}
	}
	osvjezi("cop", "2026-12-09T20:00:00Z")
	osvjezi("spoj", "2026-12-15T13:00:00Z")
	osvjezi("cop"+NastavakIspravljeno, "2026-12-15T13:00:00Z")
	provjeri(false, "niz iz paketa, spoj i ispravak složeni poslije")
	osvjezi("cop", "2026-12-10T08:05:00Z")
	provjeri(false, "sat izdavatelja pet minuta ispred sata primatelja")
	osvjezi("cop", "2026-12-15T13:00:00Z")
	provjeri(true, "niz sagrađen iz stabla nakon primanja")
}

// Arhiva koja se ne da pročitati nije „bez gubitka”: greška ide pozivatelju,
// koji paket tada ne ugrađuje.
func TestGubitakUArhiviKojaSeNeDaProcitati(t *testing.T) {
	paket := paketSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 9)})
	bezTablica, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "prazna.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { bezTablica.Close() })
	if _, err := GubitakUArhivi(bezTablica, paket); err == nil {
		t.Error("arhiva bez tablica: nema greške")
	}

	krivoVrijeme := arhivaSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 0)})
	if _, err := krivoVrijeme.Exec(`UPDATE ocitanja SET vrijeme = 'jučer'`); err != nil {
		t.Fatal(err)
	}
	if _, err := GubitakUArhivi(krivoVrijeme, paket); err == nil {
		t.Error("vrijeme koje nije broj: nema greške")
	}
}

// Ugrađeni niz nosi sat izdavatelja, a primanje sat primatelja. Kad je sat
// izdavatelja ispred, netaknuta letva ne smije izgledati kao sagrađena ovdje,
// inače paket istog izdavatelja ide strogo i zapne. Gradnja ovdje mora se
// vidjeti i kad sat primatelja kasni za izdavateljevim.
func TestSagradenoNakonPrimanjaUzRazliciteSatove(t *testing.T) {
	s := paketSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 9)})
	s.Manifest.Nastalo = time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	put := filepath.Join(t.TempDir(), "primatelj.db")
	db, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := PripremiPraznu(db); err != nil {
		t.Fatal(err)
	}
	if err := Ugradi(db, put, s); err != nil {
		t.Fatal(err)
	}
	provjeri := func(ocekivano bool, sto string) {
		t.Helper()
		ovdje, err := sagradenoNakonPrimanja(db, "vodograd")
		if err != nil {
			t.Fatal(err)
		}
		if ovdje != ocekivano {
			t.Errorf("%s: sagrađeno nakon primanja = %v", sto, ovdje)
		}
	}
	provjeri(false, "netaknuta letva, sat izdavatelja sat vremena ispred")
	// stariji program je poslije ugradio drugi paket: nizove je upisao bez
	// trenutka primanja, a stupce nastanka nije dirao. Zapisani nastanak ne
	// pripada tom paketu, pa se gleda trenutak primanja, koji je ovdje nakon
	// nastanka.
	if _, err := db.Exec(`UPDATE nizovi SET primljen = ''`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE primljena_izdanja SET otisak = 'drugi', nastalo = '2026-01-01T00:00:00Z', primljeno = ?`,
		time.Now().UTC().Add(2*time.Hour).Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	provjeri(false, "nastanak tuđeg paketa nakon povratka na stariji program")
	if _, err := db.Exec(`UPDATE primljena_izdanja SET nastalo_otisak = otisak`); err != nil {
		t.Fatal(err)
	}
	provjeri(true, "nastanak pripada paketu, a niz nije iz njega")
	if _, err := db.Exec(`UPDATE primljena_izdanja SET otisak = ?, nastalo = ?, nastalo_otisak = ?`,
		s.Manifest.Otisak, s.Manifest.Nastalo.UTC().Format(time.RFC3339), s.Manifest.Otisak); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE nizovi SET osvjezeno = ? WHERE izvor = 'cop'`,
		time.Now().UTC().Add(time.Minute).Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	provjeri(true, "gradnja ovdje, sat primatelja kasni")
}

// Ispravljeni niz je izračunat prema ručnim očitanjima, a izmjereno ostaje u
// izvornom nizu: kraći ispravak u paketu nije gubitak.
func TestIspravljeniNizNijeGubitak(t *testing.T) {
	ispravljeno := "cop" + NastavakIspravljeno
	ovdje := []nizProbe{{"cop", "vodostaj", satni(0, 9)}, {ispravljeno, "vodostaj", satni(0, 9)}}
	if g := gubitakUArhivi(t, ovdje, nizProbe{"cop", "vodostaj", satni(0, 9)},
		nizProbe{ispravljeno, "vodostaj", satni(0, 2)}); g.Ima() {
		t.Errorf("kraći ispravak javljen kao gubitak %+v", g)
	}
}

// Skupina bez ijednog očitanja (npr. niz bez redaka u paketu) ne broji se
// u gubitak ni kad je paket izdao drugi izdavatelj.
func TestPraznaSkupinaNijeGubitak(t *testing.T) {
	imamo := vremenaSkupina{}
	imamo.dodaj("his", "temperatura", "satni")
	if g := nestaje(imamo, vremenaSkupina{}, true); g.Ima() {
		t.Errorf("prazna skupina javlja gubitak %+v", g)
	}
}

// Ugradi s uključenom zaštitom BezGubitka zaustavlja paket koji bi odnio
// očitanja pod bravom, vraća GreskaGubitka i čuva postojeću arhivu; kvar
// čitanja u provjeri također zaustavlja ugradnju, a paket bez gubitka prolazi.
func TestUgradiBezGubitkaPodBravom(t *testing.T) {
	r := novoRacunalo(t, "primatelj")
	r.upisi("cop", 0, 14)
	r.gradi()

	kraci := paketOd(t, "drugi", 2, nizProbe{"cop", "vodostaj", satni(0, 8)})
	kraci.BezGubitka = true
	err := Ugradi(r.db, r.baza, kraci)
	var gg GreskaGubitka
	if !errors.As(err, &gg) || gg.Gubitak.Ocitanja != 6 {
		t.Fatalf("očekivana GreskaGubitka za 6 očitanja, dobiveno: %v", err)
	}
	if got := gg.Error(); !strings.Contains(got, "6 očitanja") {
		t.Errorf("poruka GreskaGubitka: %q", got)
	}

	// Kvar čitanja u provjeri gubitka zaustavlja pripremu zamjene.
	if err := provjeriGubitakUgradnje(upitSKvarom{r.db, "JOIN ocitanja o", "SELECT 1 FROM nema_takve_tablice"}, kraci); err == nil {
		t.Error("očekivana greška kad čitanje očitanja u provjeri gubitka zakaže")
	}

	// Paket bez gubitka s uključenim BezGubitka prolazi kao i prije.
	potpuni := paketOd(t, "drugi", 2, nizProbe{"cop", "vodostaj", satni(0, 14)})
	potpuni.BezGubitka = true
	if err := Ugradi(r.db, r.baza, potpuni); err != nil {
		t.Fatalf("potpuni paket s BezGubitka: %v", err)
	}
}
