package arhiva

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"io"
	"os"
	"slices"
	"testing"
	"time"
)

// starijiProgram vraća arhivu u stanje u kakvom je ostavlja program 0.0.88:
// nizovi nemaju stupac primljen. Ugradnja 0.0.88 upisuje nizu osvježeno
// jednako nastanku paketa, a evidencija nosi nastanak i njegov otisak, kao
// i sad.
func (r *racunaloProbe) starijiProgram() {
	r.t.Helper()
	if _, err := r.db.Exec(`ALTER TABLE nizovi DROP COLUMN primljen`); err != nil {
		r.t.Fatal(err)
	}
}

// Računalo je letvu primilo pod 0.0.88, a onda se nadogradilo. Nizovi koje
// je paket donio dobiju trenutak primanja, pa ih popis bez datoteke ne
// javlja, a popis maknutih ih briše. Vlastiti niz u istoj skupini ostaje.
// Isto vrijedi i kad se računalo vrati na 0.0.88 pa opet nadogradi.
func TestNizoviPrimljeniPrijeNadogradnje(t *testing.T) {
	a := novoRacunalo(t, "a")
	a.upisi("cop", 0, 9)
	his := a.upisi("his", 0, 9)
	a.gradi()
	p1 := a.paket()
	p1.Manifest.Nastalo = p1.Manifest.Nastalo.Add(-time.Hour)

	b := novoRacunalo(t, "b")
	b.upisi("dhmz", 0, 3)
	b.gradi()
	b.ugradi(p1)
	for i := range 2 {
		b.starijiProgram()
		if err := PripremiPraznu(b.db); err != nil {
			t.Fatal(err)
		}
		if n := broj(t, b.db, `SELECT count(*) FROM nizovi WHERE primljen <> '' AND primljen = osvjezeno`); n != 2 {
			t.Errorf("nadogradnja %d: primljenih nizova je %d, a treba 2", i+1, n)
		}
		if n := broj(t, b.db, `SELECT count(*) FROM nizovi WHERE izvor = 'dhmz' AND primljen <> ''`); n != 0 {
			t.Errorf("nadogradnja %d: vlastiti niz dobio je trenutak primanja", i+1)
		}
	}
	b.upisi(Ispravljeni("his"), 2, 3)
	b.gradi()

	s, err := Sirotani(b.db, b.koren)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range s {
		t.Errorf("niz koji je stigao paketom javlja se bez datoteke: %s", o.Izvor)
	}

	a.makni("his", his)
	b.ugradi(a.paket())
	b.imaNizove("nakon popisa maknutih", "cop", "dhmz", Ispravljeni("his"))
}

// Gradnja ispravljenog niza bez datoteke miče i zadnji niz skupine. Tada
// skupina ide na popis maknutih, kao da ju je maknuo čovjek, pa je
// primatelj briše.
func TestIspravljeniBezDatotekeIdeNaPopis(t *testing.T) {
	a := novoRacunalo(t, "a")
	a.upisi("cop", 0, 9)
	his := a.upisi("his", 0, 9)
	ispravljeni := a.upisi(Ispravljeni("his"), 2, 3)
	a.gradi()
	b := novoRacunalo(t, "b")
	b.ugradi(a.paket())

	a.makni("his", his)
	if got := a.maknute(); len(got) != 0 {
		t.Fatalf("skupina još ima ispravljeni niz, a na popisu je: %v", got)
	}
	if err := os.Remove(ispravljeni); err != nil {
		t.Fatal(err)
	}
	a.gradi()
	if got := a.maknute(); !slices.Equal(got, []string{"his"}) {
		t.Fatalf("nakon zadnjeg niza skupine popis je %v", got)
	}
	b.ugradi(a.paket())
	b.imaNizove("nakon popisa", "cop")
}

// Letva nosi skupinu koju je donio drugi izdavatelj, a zadnji izdavatelj je
// ne nosi. Njegov idući paket koji nosi kraću skupinu ide na usporedbu, iako
// je izdavatelj isti kao zadnji put.
func TestUsporedbaKadSkupinuNijeDonioZadnjiIzdavatelj(t *testing.T) {
	v, u, b := novoRacunalo(t, "v"), novoRacunalo(t, "u"), novoRacunalo(t, "b")
	v.upisi("cop", 0, 9)
	v.upisi("his", 0, 200)
	v.gradi()
	pv := v.paket()
	pv.Manifest.Nastalo = pv.Manifest.Nastalo.Add(-time.Hour)
	b.ugradi(pv)

	u.upisi("cop", 0, 12)
	u.gradi()
	u.izdanje = pv.Manifest.Izdanje
	b.ugradi(u.paket())
	b.imaNizove("nakon paketa bez skupine", "cop", "his")

	u.upisi("his", 175, 200)
	u.gradi()
	usporedbaPrijeUgradnje(t, b, u.paket())
}

// Primatelj sam gradi skupinu, a izdavatelj je počne nositi s kraćom
// poviješću. Paket istog izdavatelja ide na usporedbu.
func TestUsporedbaKadIzdavateljPocneNositiVlastituSkupinu(t *testing.T) {
	a, b := novoRacunalo(t, "a"), novoRacunalo(t, "b")
	a.upisi("cop", 0, 9)
	a.gradi()
	b.upisi("hv-uzivo", 0, 200)
	b.gradi()
	b.ugradi(a.paket())

	a.upisi("hv-uzivo", 195, 200)
	a.gradi()
	usporedbaPrijeUgradnje(t, b, a.paket())
}

// Skupinu je donio jedan izdavatelj, a drugi je izdao letvu dvaput: prvi put
// bez nje, drugi put s kraćom. Drugi paket ide na usporedbu.
func TestUsporedbaKadIstiIzdavateljDvaput(t *testing.T) {
	d, a, b := novoRacunalo(t, "d"), novoRacunalo(t, "a"), novoRacunalo(t, "b")
	d.upisi("cop", 0, 9)
	d.upisi("hv-uzivo", 0, 200)
	d.gradi()
	pd := d.paket()
	pd.Manifest.Nastalo = pd.Manifest.Nastalo.Add(-2 * time.Hour)
	b.ugradi(pd)

	a.upisi("cop", 0, 12)
	a.gradi()
	a.izdanje = pd.Manifest.Izdanje
	pa := a.paket()
	pa.Manifest.Nastalo = pa.Manifest.Nastalo.Add(-time.Hour)
	b.ugradi(pa)

	a.upisi("hv-uzivo", 195, 200)
	a.gradi()
	usporedbaPrijeUgradnje(t, b, a.paket())
}

// usporedbaPrijeUgradnje provjerava da letva na b nije samo izdanje zadnjeg
// izdavatelja i da bi paket s odnio očitanja koja su na b.
func usporedbaPrijeUgradnje(t *testing.T, b *racunaloProbe, s *Sadrzaj) {
	t.Helper()
	imamo, err := Primljeno(b.db, "vodograd")
	if err != nil || imamo == nil || imamo.Izdao != s.Manifest.Izdao {
		t.Fatalf("zadnji izdavatelj nije izdavatelj paketa: %+v (%v)", imamo, err)
	}
	if !b.sagradenoOvdje() {
		t.Error("letva ima skupinu koju zadnji izdavatelj nije donio, a paket bi prošao bez usporedbe")
	}
	g, err := GubitakUArhivi(b.db, s)
	if err != nil {
		t.Fatal(err)
	}
	if !g.Ima() {
		t.Error("paket s kraćom skupinom ništa ne bi odnio")
	}
}

// Paket bez maknutih skupina u manifestu nema ni ključ popisa, pa ga 0.0.88
// čita i potpis provjerava kao i prije.
func TestManifestBezPopisaNemaKljuca(t *testing.T) {
	a := novoRacunalo(t, "a")
	a.upisi("cop", 0, 9)
	a.gradi()
	var b bytes.Buffer
	if _, err := Izvezi(a.db, "vodograd", 1, "a", &b); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	f, err := z.Open("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck // datoteka iz memorije, samo za čitanje
	m, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(m, []byte(`"maknuto"`)) {
		t.Errorf("manifest bez maknutih skupina nosi popis: %s", m)
	}
}

// Pregled paketa broji točno ono što ugradnja obriše: nizove skupina koje
// paket nosi i primljene nizove skupina koje je izdavatelj maknuo. Vlastiti
// nizovi ostaju i ne broje se.
func TestStoOdlaziKaoUgradnja(t *testing.T) {
	a, b := novoRacunalo(t, "a"), novoRacunalo(t, "b")
	a.upisi("cop", 0, 9)
	his := a.upisi("his", 0, 19)
	a.gradi()
	b.upisi("dhmz", 0, 3)
	b.gradi()
	b.ugradi(a.paket())

	a.makni("his", his)
	p2 := a.paket()
	o, err := StoOdlazi(b.db, p2)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Odlazak{Nizova: 2, Zapisa: 30, Maknutih: 1}); o != want {
		t.Errorf("pregled: %+v, a treba %+v", o, want)
	}
	prije := broj(t, b.db, `SELECT count(*) FROM nizovi`)
	b.ugradi(p2)
	if poslije := broj(t, b.db, `SELECT count(*) FROM nizovi`); prije-poslije != o.Nizova-1 {
		t.Errorf("ugradnja je od %d nizova ostavila %d, a pregled kaže da odlazi %d, a dolazi jedan",
			prije, poslije, o.Nizova)
	}
}

// Arhivu koju je zadnji dirao 0.0.88 pregled čita vezom samo za čitanje, bez
// stupca primljen i bez popisa maknutih, i ništa joj ne dodaje. Broji kao
// ugradnja nakon dopune sheme.
func TestStoOdlaziUArhiviStarijegPrograma(t *testing.T) {
	a, b := novoRacunalo(t, "a"), novoRacunalo(t, "b")
	a.upisi("cop", 0, 9)
	his := a.upisi("his", 0, 9)
	a.gradi()
	b.ugradi(a.paket())
	b.starijiProgram()
	if _, err := b.db.Exec(`DROP TABLE maknute_skupine`); err != nil {
		t.Fatal(err)
	}
	a.makni("his", his)
	p2 := a.paket()

	ro, err := sql.Open("sqlite", "file:"+b.baza+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close() //nolint:errcheck // veza samo za čitanje
	o, err := StoOdlazi(ro, p2)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Odlazak{Nizova: 2, Zapisa: 20, Maknutih: 1}); o != want {
		t.Errorf("pregled arhive starijeg programa: %+v, a treba %+v", o, want)
	}
	if ima, err := imaStupac(b.db, "nizovi", "primljen"); err != nil || ima {
		t.Errorf("pregled je arhivi dodao stupac primljen (%v)", err)
	}

	if _, err := b.db.Exec(`ALTER TABLE primljena_izdanja DROP COLUMN nastalo_otisak`); err != nil {
		t.Fatal(err)
	}
	if o, err := StoOdlazi(ro, p2); err != nil || o.Maknutih != 0 {
		t.Errorf("bez nastanka paketa nijedan niz nije primljen, a pregled briše %+v (%v)", o, err)
	}
}

// Greška baze u pregledu se javlja, umjesto da pregled pokaže da ništa ne
// odlazi.
func TestStoOdlaziGreskeBaze(t *testing.T) {
	r := novoRacunalo(t, "r")
	upisiNiz(t, r.db, "vodograd", "cop", "vodostaj", "satni", satni(0, 1)...)
	s := paketSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 4)})
	s.Manifest.Maknuto = []MaknutaSkupina{{"his", "vodostaj", "satni", "2027-01-16T08:00:00Z"}}
	for _, kvar := range []string{
		"sqlite_master",
		"FROM maknute_skupine",
		"FROM pragma_table_info(?) WHERE name = ?",
		"WHERE name IN ('nastalo'",
		"FROM nizovi n",
	} {
		if _, err := StoOdlazi(upitSKvarom{r.db, kvar, nemaTablice}, s); err == nil {
			t.Errorf("%s: greška baze se izgubila", kvar)
		}
	}
}
