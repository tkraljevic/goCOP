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
// nizovi nemaju stupce primljen i primljen_od. Ugradnja 0.0.88 upisuje nizu
// osvježeno jednako nastanku paketa, a evidencija nosi nastanak i njegov
// otisak, kao i sad.
func (r *racunaloProbe) starijiProgram() {
	r.t.Helper()
	for _, stupac := range []string{"primljen", "primljen_od"} {
		if _, err := r.db.Exec(`ALTER TABLE nizovi DROP COLUMN ` + stupac); err != nil {
			r.t.Fatal(err)
		}
	}
}

// starijiOd088 vraća arhivu u stanje programa 0.0.87 i starijih: nizovi
// nemaju stupac primljen, a evidencija ne zna nastanak paketa. Dopuna sheme
// te stupce doda prazne. Primanje je bilo malo prije, pa gradnja u istoj
// sekundi ne izgleda kao niz koji je stigao paketom.
func (r *racunaloProbe) starijiOd088() {
	r.t.Helper()
	r.starijiProgram()
	if _, err := r.db.Exec(`UPDATE primljena_izdanja SET nastalo = '', nastalo_otisak = '',
		primljeno = strftime('%Y-%m-%dT%H:%M:%SZ', primljeno, '-1 minutes')`); err != nil {
		r.t.Fatal(err)
	}
}

// Računalo je letvu primilo pod 0.0.87 ili ranije, kad evidencija nije
// znala nastanak paketa, a onda se nadogradilo. Nizovi koje je paket donio
// dobiju trenutak primanja po vremenu primanja, pa ih pregled i popis
// maknutih vide kao primljene. Vlastiti niz sagrađen poslije ostaje.
func TestNizoviPrimljeniPod087(t *testing.T) {
	a, b := novoRacunalo(t, "a"), novoRacunalo(t, "b")
	a.upisi("cop", 0, 9)
	his := a.upisi("his", 0, 9)
	a.gradi()
	p1 := a.paket()
	p1.Manifest.Nastalo = p1.Manifest.Nastalo.Add(-time.Hour)
	b.ugradi(p1)
	b.starijiOd088()
	// primanje usporedbu čita prije dopune, vezom samo za čitanje
	if k, err := skupineZaUsporedbu(b.db, "vodograd", "a"); err != nil || len(k) != 0 {
		t.Errorf("prije dopune paket od a uspoređivao bi %v (%v)", k, err)
	}
	if k, err := skupineZaUsporedbu(b.db, "vodograd", "c"); err != nil || len(k) != 2 {
		t.Errorf("prije dopune paket drugog izdavatelja uspoređivao bi %v (%v)", k, err)
	}
	b.upisi("dhmz", 0, 3)
	b.gradi()
	if n := broj(t, b.db, `SELECT count(*) FROM nizovi WHERE primljen <> '' AND primljen = osvjezeno
		AND primljen_od = 'a'`); n != 2 {
		t.Errorf("primljenih nizova od a je %d, a treba 2", n)
	}
	if n := broj(t, b.db, `SELECT count(*) FROM nizovi WHERE izvor = 'dhmz' AND primljen <> ''`); n != 0 {
		t.Error("vlastiti niz dobio je trenutak primanja")
	}

	a.makni("his", his)
	p2 := a.paket()
	o, err := StoOdlazi(b.db, p2)
	if err != nil || len(o.Micanje) != 1 || o.Micanje[0].Izvor != "his" {
		t.Errorf("pregled ne vidi da odlazi primljeni his: %+v (%v)", o, err)
	}
	b.ugradi(p2)
	b.imaNizove("nakon popisa maknutih", "cop", "dhmz")
}

// Letva primljena pod 0.0.87 poslije dobije paket drugog izdavatelja koji
// nosi samo dio skupina. Zadržani primljeni nizovi i dalje vrijede kao
// primljeni: popis bez datoteke ih ne javlja, a ispravljeni niz ostaje.
func TestPrimljeniPod087PaZadrzaniPaketom(t *testing.T) {
	a, d, b := novoRacunalo(t, "a"), novoRacunalo(t, "d"), novoRacunalo(t, "b")
	a.upisi("cop", 0, 9)
	a.upisi("his", 0, 9)
	a.upisi(Ispravljeni("his"), 2, 3)
	a.gradi()
	p1 := a.paket()
	p1.Manifest.Nastalo = p1.Manifest.Nastalo.Add(-time.Hour)
	b.ugradi(p1)
	b.starijiOd088()
	b.upisi("dhmz", 0, 3)
	b.gradi()

	d.upisi("cop", 0, 12)
	d.gradi()
	d.izdanje = p1.Manifest.Izdanje
	b.ugradi(d.paket())
	b.gradi()
	b.imaNizove("nakon paketa drugog izdavatelja", "cop", "dhmz", "his", Ispravljeni("his"))
	s, err := Sirotani(b.db, b.koren)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range s {
		t.Errorf("niz koji je stigao paketom javlja se bez datoteke: %s", o.Izvor)
	}
}

// Ured preuzme izdavanje od kućnog servera, a laptop zadrži skupinu koju je
// donio kućni. Ured smije sam skratiti svoju skupinu (zamjena niza): laptop
// njegov paket ne odbija, iako letva nije samo uredovo izdanje.
func TestIstiIzdavateljSmijeSkratitiSvojuSkupinu(t *testing.T) {
	k, u, l := novoRacunalo(t, "kucni"), novoRacunalo(t, "ured"), novoRacunalo(t, "laptop")
	k.upisi("cop", 0, 19)
	k.upisi("his", 0, 30)
	k.gradi()
	pk := k.paket()
	pk.Manifest.Nastalo = pk.Manifest.Nastalo.Add(-2 * time.Hour)
	l.ugradi(pk)

	// ured ima svoj cop, drukčiji od kućnog: niz istog sadržaja ostao bi
	// kućnom (porijekla.izdavatelj)
	cop := u.upisi("cop", 0, 21)
	u.gradi()
	u.izdanje = pk.Manifest.Izdanje
	pu := u.paket()
	pu.Manifest.Nastalo = pu.Manifest.Nastalo.Add(-time.Hour)
	l.ugradi(pu)
	l.imaNizove("nakon uredova paketa", "cop", "his")
	if !l.sagradenoOvdje() {
		t.Error("laptop drži skupinu kućnog, a letva izgleda kao samo uredovo izdanje")
	}

	if err := os.Remove(cop); err != nil {
		t.Fatal(err)
	}
	u.upisi("cop", 0, 4)
	u.upisi("cop", 11, 21)
	u.gradi()
	p3 := u.paket()
	imamo, err := vremenaUArhivi(l.db, "vodograd")
	if sve := nestaje(imamo, p3.vremena(), false); err != nil || !sve.Ima() {
		t.Fatalf("proba ne skraćuje niz: %+v (%v)", sve, err)
	}
	g, err := GubitakUArhivi(l.db, p3)
	if err != nil || g.Ima() {
		t.Errorf("uredov paket sa skraćenim vlastitim nizom zapeo bi: %+v (%v)", g, err)
	}
}

// Posrednik koji tuđi niz samo prenese ne postaje njegov izdavatelj. R je his
// dobio od V-a, pa ga je U-ov paket donio nedirnutog. Kad U poslije his
// sagradi iz zastarjelog stabla, njegov paket na R-u zapne.
func TestPosrednikNePostajeIzdavateljTudegNiza(t *testing.T) {
	v, u, r := novoRacunalo(t, "v"), novoRacunalo(t, "u"), novoRacunalo(t, "r")
	v.upisi("cop", 0, 9)
	v.upisi("his", 0, 30)
	v.gradi()
	pv := v.paket()
	pv.Manifest.Nastalo = pv.Manifest.Nastalo.Add(-2 * time.Hour)
	u.ugradi(pv)
	r.ugradi(pv)

	u.upisi("cop", 0, 12)
	u.gradi()
	u.izdanje = pv.Manifest.Izdanje
	pu := u.paket()
	pu.Manifest.Nastalo = pu.Manifest.Nastalo.Add(-time.Hour)
	if len(pu.nizovi) != 2 {
		t.Fatalf("U-ov paket nosi %d nizova, a treba cop i his", len(pu.nizovi))
	}
	r.ugradi(pu)
	izdavatelj := func(izvor string) string {
		t.Helper()
		var od string
		if err := r.db.QueryRow(`SELECT primljen_od FROM nizovi WHERE izvor = ?`, izvor).Scan(&od); err != nil {
			t.Fatal(err)
		}
		return od
	}
	if od := izdavatelj("his"); od != "v" {
		t.Errorf("his koji je U samo prenio ima izdavatelja %q", od)
	}
	if od := izdavatelj("cop"); od != "u" {
		t.Errorf("cop koji je U sagradio ima izdavatelja %q", od)
	}

	// Obična gradnja odbila bi skraćeni primljeni niz; izričita zamjena daje
	// kraći his u paketu p3 (kao stariji program ili svjesna zamjena na U-u),
	// pa provjerava da R i dalje odbija taj paket jer mu je izdavatelj V.
	u.upisi("his", 0, 5)
	if _, err := IzgradiUzZamjenu(u.koren, u.baza, "vodograd", nil, ZamjenaNiza{"vodograd", "his", "vodostaj", "satni"}); err != nil {
		t.Fatal(err)
	}
	p3 := u.paket()
	if g, err := GubitakUArhivi(r.db, p3); err != nil || g.Ocitanja != 25 {
		t.Errorf("his iz zastarjelog U-ova stabla: gubitak %+v (%v), a treba 25 očitanja", g, err)
	}
}

// Uloga izdavanja ode s kućnog servera na ured i vrati se. Laptop drži
// skupinu kućnog, a zadnji je ugradio uredov paket. Kućni smije sam
// skratiti skupinu koju je donio njegov paket, ali ne i onu koju je donio
// ured. Ured paket kućnog nije ugradio, pa his kućnog nije nosio. Da ga je
// nosio, paket kućnog zapeo bi već kod kućnog (odnosiObjavljeno).
func TestIzdavateljKojemSeVratiUlogaSmijeSkratitiSvoje(t *testing.T) {
	k, u, l := novoRacunalo(t, "kucni"), novoRacunalo(t, "ured"), novoRacunalo(t, "laptop")
	k.upisi("cop", 0, 19)
	his := k.upisi("his", 0, 30)
	k.gradi()
	pk := k.paket()
	pk.Manifest.Nastalo = pk.Manifest.Nastalo.Add(-2 * time.Hour)
	l.ugradi(pk)

	u.upisi("cop", 0, 25)
	u.gradi()
	u.izdanje = pk.Manifest.Izdanje
	pu := u.paket()
	pu.Manifest.Nastalo = pu.Manifest.Nastalo.Add(-time.Hour)
	l.ugradi(pu)
	l.imaNizove("nakon uredova paketa", "cop", "his")

	if err := os.Remove(his); err != nil {
		t.Fatal(err)
	}
	k.upisi("his", 11, 30)
	k.upisi("cop", 0, 30)
	k.gradi()
	k.izdanje = pu.Manifest.Izdanje
	p3 := k.paket()
	if g, err := GubitakUArhivi(l.db, p3); err != nil || g.Ima() {
		t.Fatalf("paket kućnog sa skraćenim vlastitim nizom zapeo bi: %+v (%v)", g, err)
	}
	l.ugradi(p3)
	if n := broj(t, l.db, `SELECT zapisa FROM nizovi WHERE izvor = 'his'`); n != 20 {
		t.Errorf("his nakon paketa kućnog ima %d zapisa, a treba 20", n)
	}

	// cop koji je donio ured kućni ne smije skratiti
	l2 := novoRacunalo(t, "laptop2")
	l2.ugradi(pk)
	l2.ugradi(pu)
	stari := paketSNizovima(t, nizProbe{"cop", "vodostaj", satni(0, 19)}, nizProbe{"his", "vodostaj", satni(11, 30)})
	stari.Manifest.Izdao = "kucni"
	if g, err := GubitakUArhivi(l2.db, stari); err != nil || g.Ocitanja != 6 {
		t.Errorf("paket kućnog bez uredovih sati cop-a: gubitak %+v (%v), a treba 6 očitanja", g, err)
	}
}

// Ispravljeni niz i zapis o micanju skupine upisuju se zajedno. Kad zapis ne
// uspije, niz ostaje, pa ga iduća gradnja opet nađe bez datoteke.
func TestIspravljeniIZapisMicanjaZajedno(t *testing.T) {
	r := novoRacunalo(t, "r")
	upisiNiz(t, r.db, "vodograd", Ispravljeni("his"), "vodostaj", "satni", satni(0, 1)...)
	for _, upit := range []string{shemaMaknutih,
		`CREATE TRIGGER kvar BEFORE INSERT ON maknute_skupine BEGIN SELECT RAISE(ABORT, 'disk je pun'); END`} {
		if _, err := r.db.Exec(upit); err != nil {
			t.Fatal(err)
		}
	}
	_, err := makniIspravljeneBezDatoteke(r.db,
		[]Sirotan{{Letva: "vodograd", Izvor: Ispravljeni("his"), Velicina: "vodostaj", Vrsta: "satni"}})
	if err == nil {
		t.Fatal("kvar zapisa se izgubio")
	}
	r.imaNizove("nakon neuspjelog zapisa", Ispravljeni("his"))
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
		if n := broj(t, b.db, `SELECT count(*) FROM nizovi WHERE primljen <> '' AND primljen = osvjezeno
			AND primljen_od = 'a'`); n != 2 {
			t.Errorf("nadogradnja %d: primljenih nizova od a je %d, a treba 2", i+1, n)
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
	defer f.Close()
	m, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(m, []byte(`"maknuto"`)) {
		t.Errorf("manifest bez maknutih skupina nosi popis: %s", m)
	}
}

// istiOdlazak javlja jesu li dva odlaska jednaka
func istiOdlazak(a, b Odlazak) bool {
	return slices.Equal(a.Zamjena, b.Zamjena) && slices.Equal(a.Micanje, b.Micanje)
}

// Pregled paketa nabraja točno ono što ugradnja obriše: nizove skupina koje
// paket nosi i, posebno, primljene nizove skupina s popisa maknutih.
// Vlastiti nizovi koje paket ne nosi ostaju i ne nabrajaju se.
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
	want := Odlazak{Zamjena: []OdlazeciNiz{{"cop", "vodostaj", "satni", 10}},
		Micanje: []OdlazeciNiz{{"his", "vodostaj", "satni", 20}}}
	if !istiOdlazak(o, want) || o.Zapisa() != 10 {
		t.Errorf("pregled: %+v, a treba %+v", o, want)
	}
	prije := broj(t, b.db, `SELECT count(*) FROM nizovi`)
	b.ugradi(p2)
	odlazi := len(o.Zamjena) + len(o.Micanje)
	if poslije := broj(t, b.db, `SELECT count(*) FROM nizovi`); prije-poslije != odlazi-1 {
		t.Errorf("ugradnja je od %d nizova ostavila %d, a pregled kaže da odlazi %d, a dolazi jedan",
			prije, poslije, odlazi)
	}
}

// Arhivu koju je zadnji dirao stariji program pregled čita vezom samo za
// čitanje, bez stupca primljen i bez popisa maknutih, i ništa joj ne dodaje.
// Broji kao ugradnja nakon dopune sheme, i bez stupaca nastanka (0.0.87).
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
	defer ro.Close()
	o, err := StoOdlazi(ro, p2)
	if err != nil {
		t.Fatal(err)
	}
	want := Odlazak{Zamjena: []OdlazeciNiz{{"cop", "vodostaj", "satni", 10}},
		Micanje: []OdlazeciNiz{{"his", "vodostaj", "satni", 10}}}
	if !istiOdlazak(o, want) {
		t.Errorf("pregled arhive starijeg programa: %+v, a treba %+v", o, want)
	}
	if ima, err := imaStupac(b.db, "nizovi", "primljen"); err != nil || ima {
		t.Errorf("pregled je arhivi dodao stupac primljen (%v)", err)
	}

	if _, err := b.db.Exec(`ALTER TABLE primljena_izdanja DROP COLUMN nastalo_otisak`); err != nil {
		t.Fatal(err)
	}
	o, err = StoOdlazi(ro, p2)
	if err != nil || !istiOdlazak(o, want) {
		t.Errorf("bez nastanka paketa pregled briše %+v (%v), a treba %+v", o, err, want)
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
