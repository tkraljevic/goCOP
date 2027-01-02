package repository

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// verzijaListaZaTest slaže potpunu verziju knjige za list s ručno zadanom
// oznakom vremena (UUIDv7) i prethodnicom, radi simulacije razlike satova.
func verzijaListaZaTest(t *testing.T, id string, kad time.Time, cvor, zamijenila string, arhivirana bool, l models.VodocuvarskiList) ledger.Version {
	t.Helper()
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	return ledger.Version{
		VersionID:     uuidV7U(t, kad),
		Entity:        EntityVodocuvarski,
		EntityID:      id,
		NodeID:        cvor,
		Supersedes:    zamijenila,
		Archived:      arhivirana,
		Payload:       b,
		CreatedAt:     kad.UTC(),
		SchemaVersion: ledger.ShemaEntiteta(EntityVodocuvarski),
		Channel:       listChannel(&l),
	}
}

// uuidV7U gradi valjani UUIDv7 s točno zadanim vremenom kad (ms od epohe).
func uuidV7U(t *testing.T, kad time.Time) string {
	t.Helper()
	u := uuid.Must(uuid.NewV7())
	ms := uint64(kad.UTC().UnixMilli())
	u[0] = byte(ms >> 40)
	u[1] = byte(ms >> 32)
	u[2] = byte(ms >> 24)
	u[3] = byte(ms >> 16)
	u[4] = byte(ms >> 8)
	u[5] = byte(ms)
	return u.String()
}

// Objava prijave, bilješka rukovoditelja ili akt koji su pročitali stariji
// tekst ne smiju prepisati vodočuvarov tekst ni kad računalu na kojem je
// tekst upisan sat kasni. Isto vrijedi za dva uzastopna spremanja iste
// kopije (kao pri objavi prijave na novom listu) te za vodočuvarov vlastiti
// upis sa sata koji kasni.
func TestListPreuzimaTekstSKasnogSata(t *testing.T) {
	n := noviCvor(t, "ured")
	repo := NewVodocuvarRepository(n.db, n.rec)
	dan := time.Date(2026, time.April, 12, 0, 0, 0, 0, models.Zagreb)
	satUreda := time.Date(2026, time.April, 12, 10, 0, 0, 0, time.UTC)
	satKasni := time.Date(2026, time.April, 12, 9, 5, 0, 0, time.UTC)
	vodID := uuid.NewString()

	l := &models.VodocuvarskiList{
		UserID: vodID, Ime: "Marko Markić", Sektor: "B", AreaID: 16, Broj: 5,
		Datum: dan, Od: "07:00", Do: "15:00", Opis: "početni tekst", NapisanoAt: &satUreda,
	}
	nuzno(t, repo.Save(ctxRaz, l))

	// Objava prijave čita list dok na njemu stoji tekst iz 10:00
	zaPrijavu, err := repo.Get(ctxRaz, l.ID)
	nuzno(t, err)

	// Vodočuvar s računala kojem sat kasni (09:05) sprema novi tekst
	novi, err := repo.Get(ctxRaz, l.ID)
	nuzno(t, err)
	novi.Opis, novi.Do, novi.NapisanoAt = "tekst sa sata koji kasni", "16:30", &satKasni
	novi.ZatekaoNapisano = &satUreda
	nuzno(t, repo.Save(ctxRaz, novi))

	// Objava prijave sprema svoju kopiju iz 10:00 s dodanom prijavom
	zaPrijavu.Broj = 0
	zaPrijavu.Prijave = append(zaPrijavu.Prijave, models.PrijavaNaListu{ID: "p-kasni", Oznaka: "B-9/2026", Naslov: "Probna prijava", Kad: satUreda})
	nuzno(t, repo.Save(ctxRaz, zaPrijavu))

	got, err := repo.Get(ctxRaz, l.ID)
	if err != nil || got == nil {
		t.Fatalf("čitanje lista: %v", err)
	}
	if got.Opis != "tekst sa sata koji kasni" || got.Do != "16:30" || got.Broj != 5 || len(got.Prijave) != 1 || got.NapisanoAt == nil || !got.NapisanoAt.Equal(satKasni) {
		t.Errorf("nakon objave prijave: opis=%q do=%q broj=%d prijave=%d napisano=%v", got.Opis, got.Do, got.Broj, len(got.Prijave), got.NapisanoAt)
	}

	// Vodočuvar bez ZatekaoNapisano sprema još raniji sat (08:30): vlastiti tekst ostaje
	satJosRaniji := time.Date(2026, time.April, 12, 8, 30, 0, 0, time.UTC)
	vlastiti, err := repo.Get(ctxRaz, l.ID)
	nuzno(t, err)
	vlastiti.Opis, vlastiti.NapisanoAt = "drugi upis s kasnog sata", &satJosRaniji
	nuzno(t, repo.Save(ctxRaz, vlastiti))
	if b, err := repo.Get(ctxRaz, l.ID); err != nil || b.Opis != "drugi upis s kasnog sata" || !b.NapisanoAt.Equal(satJosRaniji) {
		t.Errorf("vlastiti upis s kasnog sata: %+v (%v)", b, err)
	}

	// Dva uzastopna spremanja iste kopije (kao objava prijave kad list još nije spremljen)
	dan2 := dan.AddDate(0, 0, 1)
	noviList := &models.VodocuvarskiList{UserID: vodID, Ime: "Marko Markić", Sektor: "B", AreaID: 16, Broj: 6, Datum: dan2, Od: "07:00", Do: "15:00"}
	nuzno(t, repo.Save(ctxRaz, noviList))
	vodTekst, err := repo.Get(ctxRaz, noviList.ID)
	nuzno(t, err)
	vodTekst.Opis, vodTekst.NapisanoAt = "upis između dva spremanja", &satKasni
	nuzno(t, repo.Save(ctxRaz, vodTekst))
	noviList.Prijave = append(noviList.Prijave, models.PrijavaNaListu{ID: "p-dva", Oznaka: "B-10/2026", Naslov: "Druga prijava", Kad: satUreda})
	nuzno(t, repo.Save(ctxRaz, noviList))
	if b, err := repo.Get(ctxRaz, noviList.ID); err != nil || b.Opis != "upis između dva spremanja" || len(b.Prijave) != 1 {
		t.Errorf("dva spremanja iste kopije: opis=%q prijave=%d (%v)", b.Opis, len(b.Prijave), err)
	}
}

// Isti skup verzija dnevnog lista s dva računala čiji se satovi razlikuju
// mora dati isti ishod bez obzira kojim redom verzije stignu: vrijedi tekst
// koji je po lancu supersedes zamijenio raniji, uz prijavu s drugog čvora.
// Knjiga laptopu kojem sat kasni oznaku stavlja iza verzije koju zamjenjuje,
// pa samo vrijeme upisa teksta ostaje ranije.
func TestListKasniSatObaRedoslijedaRazmjene(t *testing.T) {
	dan := time.Date(2026, time.April, 12, 0, 0, 0, 0, models.Zagreb)
	vodID := uuid.NewString()
	id := models.IDListaVodocuvara(vodID, dan)
	tUred := time.Date(2026, time.April, 12, 10, 0, 0, 0, time.UTC)
	tPrijava := tUred.Add(time.Minute)
	tLaptop := time.Date(2026, time.April, 12, 9, 5, 0, 0, time.UTC)
	tLaptopPrijava := tLaptop.Add(time.Minute)

	osnova := models.VodocuvarskiList{
		ID: id, UserID: vodID, Ime: "Marko Markić", Sektor: "B", AreaID: 16, Broj: 5,
		Datum: dan, Od: "07:00", Do: "15:00", Opis: "početni tekst", NapisanoAt: &tUred,
		CreatedAt: tUred, UpdatedAt: tUred,
	}
	sLaptopa := osnova
	sLaptopa.Opis, sLaptopa.NapisanoAt, sLaptopa.UpdatedAt = "tekst s kasnog sata", &tLaptop, tLaptop
	prijava := models.PrijavaNaListu{ID: "p-kasni", Oznaka: "B-9/2026", Naslov: "Probna prijava", Kad: tPrijava}

	v1 := verzijaListaZaTest(t, id, tUred, "ured", "", false, osnova)
	v2 := verzijaListaZaTest(t, id, tLaptop, "laptop", v1.VersionID, false, sLaptopa)
	v2.VersionID = uuidV7U(t, tUred.Add(2*time.Millisecond))

	sPrijavomUred := osnova
	sPrijavomUred.Prijave, sPrijavomUred.UpdatedAt = []models.PrijavaNaListu{prijava}, tPrijava
	v3Ured := verzijaListaZaTest(t, id, tPrijava, "ured", v1.VersionID, false, sPrijavomUred)

	sPrijavomLaptop := sLaptopa
	sPrijavomLaptop.Prijave, sPrijavomLaptop.UpdatedAt = []models.PrijavaNaListu{prijava}, tLaptopPrijava
	v3Laptop := verzijaListaZaTest(t, id, tLaptopPrijava, "laptop", v1.VersionID, false, sPrijavomLaptop)
	v3Laptop.VersionID = uuidV7U(t, tUred.Add(4*time.Millisecond))

	primijeni := func(t *testing.T, verzije []ledger.Version) *models.VodocuvarskiList {
		t.Helper()
		c := noviCvor(t, "primatelj")
		for _, v := range verzije {
			if _, err := c.rec.Apply(ctxRaz, []ledger.Version{v}); err != nil {
				t.Fatal(err)
			}
			if err := ApplyVersions(ctxRaz, c.db, c.rec, []ledger.Version{v}); err != nil {
				t.Fatal(err)
			}
		}
		l, err := NewVodocuvarRepository(c.db, c.rec).Get(ctxRaz, id)
		if err != nil || l == nil {
			t.Fatalf("čitanje nakon primjene: %v", err)
		}
		return l
	}

	for _, sc := range []struct {
		ime   string
		prvo  []ledger.Version
		drugo []ledger.Version
	}{
		{
			"istodobna prijava na uredu i izmjena teksta na laptopu kojem sat kasni",
			[]ledger.Version{v1, v2, v3Ured},
			[]ledger.Version{v3Ured, v2, v1},
		},
		{
			"izmjena teksta pa objava prijave na laptopu kojem sat kasni",
			[]ledger.Version{v1, v2, v3Laptop},
			[]ledger.Version{v3Laptop, v2, v1},
		},
	} {
		t.Run(sc.ime, func(t *testing.T) {
			a, b := primijeni(t, sc.prvo), primijeni(t, sc.drugo)
			for naziv, l := range map[string]*models.VodocuvarskiList{"prvi redoslijed": a, "obrnuti redoslijed": b} {
				if l.Opis != "tekst s kasnog sata" || l.NapisanoAt == nil || !l.NapisanoAt.Equal(tLaptop) || len(l.Prijave) != 1 || l.Prijave[0].ID != "p-kasni" {
					t.Errorf("%s: opis=%q napisano=%v prijave=%+v", naziv, l.Opis, l.NapisanoAt, l.Prijave)
				}
			}
		})
	}
}

// Rubni slučajevi grafa zamjena teksta: ciklus bez izlaza ne zastarijeva
// nijednog, ciklus s izlazom zastarijeva čvorove u ciklusu, tranzitivnost je
// neovisna o poretku, a brisanje starog teksta ne briše kasniji upis.
func TestGrafZamjenaTekstaLista(t *testing.T) {
	tA := time.Date(2026, time.April, 12, 10, 0, 0, 0, time.UTC)
	tB := time.Date(2026, time.April, 12, 9, 0, 0, 0, time.UTC)
	tC := time.Date(2026, time.April, 12, 8, 30, 0, 0, time.UTC)
	tD := time.Date(2026, time.April, 12, 9, 30, 0, 0, time.UTC)
	nacrt := func(ver, zam, opis string, kad *time.Time) verzijaLista {
		return verzijaLista{verzija: ver, zamijenila: zam, list: models.VodocuvarskiList{Opis: opis, NapisanoAt: kad}}
	}

	// Ciklus A→B→A bez izlaza: odlučuje novije vrijeme (tA)
	ciklus := []verzijaLista{
		nacrt("v1", "", "tekst A", &tA),
		nacrt("v2", "v1", "tekst B", &tB),
		nacrt("v3", "v2", "tekst A", &tA),
	}
	if l := spojiVerzijeLista(ciklus); l == nil || l.Opis != "tekst A" {
		t.Errorf("ciklus bez izlaza: %+v", l)
	}

	// Ciklus A→B→A s izlazom B→C (sat kasni na tC): pobjeđuje C
	sIzlazom := []verzijaLista{
		nacrt("v1", "", "tekst A", &tA),
		nacrt("v2", "v1", "tekst B", &tB),
		nacrt("v3", "v2", "tekst A", &tA),
		nacrt("v4", "v2", "tekst C", &tC),
	}
	if l := spojiVerzijeLista(sIzlazom); l == nil || l.Opis != "tekst C" {
		t.Errorf("ciklus s izlazom: %+v", l)
	}

	// Ispravak oznake ispod verzije koju zamjenjuje (nestao ispravak) ne
	// prekriva njezin tekst: nudi ga popis nestalih ispravaka
	nestao := []verzijaLista{nacrt("v1", "v2", "tekst B", &tB), nacrt("v2", "", "tekst A", &tA)}
	if l := spojiVerzijeLista(nestao); l == nil || l.Opis != "tekst A" {
		t.Errorf("nestao ispravak: %+v", l)
	}

	// A(10:00)→B(09:00) i nepovezani D(09:30): A je zastario, između B i D pobjeđuje D bez obzira na poredak
	mjesano1 := []verzijaLista{nacrt("v2", "v1", "tekst B", &tB), nacrt("v3", "", "tekst D", &tD), nacrt("v1", "", "tekst A", &tA)}
	mjesano2 := []verzijaLista{nacrt("v1", "", "tekst A", &tA), nacrt("v2", "v1", "tekst B", &tB), nacrt("v3", "", "tekst D", &tD)}
	if l1, l2 := spojiVerzijeLista(mjesano1), spojiVerzijeLista(mjesano2); l1.Opis != "tekst D" || l2.Opis != "tekst D" {
		t.Errorf("tranzitivnost poretka: %q i %q", l1.Opis, l2.Opis)
	}

	// Brisanje starog nacrta A(10:00) ne odnosi noviji B(09:00) koji je zamijenio A
	uzBrisanje := []verzijaLista{
		nacrt("v2", "v1", "tekst B", &tB),
		nacrt("v1", "", "tekst A", &tA),
		{arhivirana: true, verzija: "v3", zamijenila: "v1", list: models.VodocuvarskiList{Opis: "tekst A", NapisanoAt: &tA}},
	}
	if l := spojiVerzijeLista(uzBrisanje); l == nil || l.Opis != "tekst B" {
		t.Errorf("brisanje starog nacrta odnijelo je kasni upis: %+v", l)
	}

	// Verzija bez NapisanoAt (npr. samo upis rukovoditelja) ne prekriva ni zastarjeli tekst
	bezTeksta := []verzijaLista{
		nacrt("v2", "v1", "tekst B", &tB),
		nacrt("v1", "", "tekst A", &tA),
		{verzija: "v3", list: models.VodocuvarskiList{Upisi: []models.UpisRukovoditelja{{Tekst: "bilješka"}}}},
	}
	if l := spojiVerzijeLista(bezTeksta); l == nil || l.Opis != "tekst B" || len(l.Upisi) != 1 {
		t.Errorf("verzija bez teksta uz zastarjeli: %+v", l)
	}
}
