package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/pomocnik"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Brojevi i letve u ovim provjerama su izmišljeni.

// Zapamćen odgovor sita prestaje vrijediti čim se ručne oznake kvara letve
// promijene: oznaka stavljena ovdje, oznaka koja je stigla razmjenom s
// drugog računala, zatvorena i obrisana. Bez toga bi stranica do pet minuta
// pokazivala kvar kao mjerenje.
func TestSitoNeVrijediNakonPromjeneOznake(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(11 * time.Hour)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", dan.Add(-70*time.Hour), izdano, mirno(120))
	r.satno("gornja", dan.Add(-70*time.Hour), izdano, mirno(60))
	b := &brojiloSita{SitoOcitanja: r.sito}
	r.h.SetSito(func() SitoOcitanja { return b })
	rec := ledger.New(r.baza, "ovdje")
	oznake := repository.NewKvarUredjajaRepository(r.baza, rec)
	r.h.SetStanjeSita(stanjeOznaka(func() *repository.KvarUredjajaRepository { return oznake }, r.h.readings.CekanjeRucnog))
	ctx := context.Background()
	pitaj := func(korak string, zelim int) []models.Reading {
		t.Helper()
		rs, err := r.h.mjerenja(ctx, r.postaje["srednja"], dan.Add(9*time.Hour), izdano)
		if err != nil {
			t.Fatalf("%s: %v", korak, err)
		}
		if b.pitano != zelim {
			t.Errorf("%s: sito pitano %d puta, želim %d", korak, b.pitano, zelim)
		}
		return rs
	}
	if rs := pitaj("prvo otvaranje", 1); len(rs) != 3 {
		t.Fatalf("mjerenja bez oznake %d, želim tri", len(rs))
	}
	pitaj("drugo otvaranje", 1)

	k := &models.KvarUredjaja{Letva: "srednja", Od: dan.Add(9 * time.Hour), Oznacio: "Ivo Proba"}
	if err := oznake.Oznaci(ctx, k, izdano); err != nil {
		t.Fatal(err)
	}
	if rs := pitaj("nova oznaka", 2); len(rs) != 0 {
		t.Errorf("pod oznakom je prošlo %d mjerenja", len(rs))
	}
	pitaj("oznaka bez promjene", 2)
	if _, err := oznake.Zatvori(ctx, k.ID, "Ivo Proba", "", dan.Add(10*time.Hour)); err != nil {
		t.Fatal(err)
	}
	pitaj("zatvorena oznaka", 3)
	if _, err := oznake.Obrisi(ctx, k.ID); err != nil {
		t.Fatal(err)
	}
	if rs := pitaj("obrisana oznaka", 4); len(rs) != 3 {
		t.Errorf("mjerenja nakon brisanja oznake %d, želim tri", len(rs))
	}

	// oznaka s drugog računala stiže razmjenom, mimo repozitorija ovdje
	tudja := models.KvarUredjaja{ID: uuid.NewString(), Letva: "srednja", Od: dan.Add(9 * time.Hour),
		Oznacio: "Ana Anić", CreatedAt: izdano, UpdatedAt: izdano}
	sadrzaj, err := json.Marshal(tudja)
	if err != nil {
		t.Fatal(err)
	}
	vid, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	v := ledger.Version{VersionID: vid.String(), Entity: repository.EntityKvaroviUredjaja, EntityID: tudja.ID,
		NodeID: "drugo", Payload: sadrzaj, CreatedAt: izdano, SchemaVersion: 1}
	if _, err := rec.Apply(ctx, []ledger.Version{v}); err != nil {
		t.Fatal(err)
	}
	if err := repository.ApplyVersions(ctx, r.baza, rec, []ledger.Version{v}); err != nil {
		t.Fatal(err)
	}
	if rs := pitaj("oznaka stigla razmjenom", 5); len(rs) != 0 {
		t.Errorf("pod oznakom s drugog računala prošlo je %d mjerenja", len(rs))
	}
}

// Čekanje ručnog očitanja koje počne ili završi (ručno očitanje stiglo)
// traži novi odgovor sita. Kad se oznake i čekanje ne daju pročitati, sito
// se pita svaki put, a taj odgovor se ne pamti: ne prepisuje zapamćeni, pa
// kad je stanje opet čitljivo i isto, vrijedi zapamćeni.
func TestSitoNeVrijediNakonPromjeneCekanja(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(11 * time.Hour)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", dan.Add(-70*time.Hour), izdano, mirno(120))
	b := &brojiloSita{SitoOcitanja: r.sito}
	r.h.SetSito(func() SitoOcitanja { return b })
	var cekanje models.CekanjeRucnog
	var greska error
	r.h.SetStanjeSita(stanjeOznaka(func() *repository.KvarUredjajaRepository { return nil },
		func(context.Context, string, time.Time) (models.CekanjeRucnog, error) { return cekanje, greska }))
	ctx := context.Background()
	pitaj := func(korak string, zelim int) {
		t.Helper()
		if _, err := r.h.mjerenja(ctx, r.postaje["srednja"], dan.Add(9*time.Hour), izdano); err != nil {
			t.Fatalf("%s: %v", korak, err)
		}
		if b.pitano != zelim {
			t.Errorf("%s: sito pitano %d puta, želim %d", korak, b.pitano, zelim)
		}
	}
	pitaj("bez čekanja", 1)
	pitaj("bez čekanja opet", 1)
	cekanje = models.CekanjeRucnog{Od: dan.Add(8 * time.Hour), Stanje: models.NakonIspada}
	pitaj("čekanje počelo", 2)
	pitaj("čekanje traje", 2)
	cekanje = models.CekanjeRucnog{}
	pitaj("ručno očitanje stiglo", 3)

	greska = errors.New("baza zauzeta")
	pitaj("stanje se ne da pročitati", 4)
	pitaj("stanje se opet ne da pročitati", 5)
	greska = nil
	pitaj("stanje opet čitljivo i isto", 5)
	cekanje = models.CekanjeRucnog{Od: dan.Add(10 * time.Hour), Stanje: models.NakonIspada}
	pitaj("novo čekanje", 6)
	pitaj("novo čekanje zapamćeno", 6)
}

// obaSitaSGreskom ne zna prosijati, ni za stranicu ni za izvoz.
type obaSitaSGreskom struct{}

func (obaSitaSGreskom) Prosij(context.Context, string, time.Time, time.Time) (prognoza.Prosijano, error) {
	return prognoza.Prosijano{}, errors.New("sito se ne da pročitati")
}

func (obaSitaSGreskom) ProsijOcitanja(context.Context, string, []models.Reading) (prognoza.Prosijano, error) {
	return prognoza.Prosijano{}, errors.New("sito se ne da pročitati")
}

// Sat koji sito izbaci (skok od 1400 cm) nije mjerenje ni na grafu u
// Excelu ni u „Zadnjem mjerenju” odvojene letve: graf ondje ima rupu.
// Kad se sito ne da pročitati, vrijednosti nema. Graf gleda sito izvoza, a
// zadnje mjerenje sito stranice.
func TestIzvozBezIzbacenogSata(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(12 * time.Hour)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", dan.Add(-70*time.Hour), dan.Add(11*time.Hour), mirno(120))
	r.satno("gornja", dan.Add(-70*time.Hour), dan.Add(13*time.Hour), mirno(60))
	r.upisi("srednja", izdano, 1400, models.ReadingSourceImport)
	ctx := context.Background()
	st := r.postaje["srednja"]
	m, izbaceno, _, err := r.h.mjerenoSatno(ctx, st, izdano, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, ima := m[0]; ima || m[-1] != 120 || m[-3] != 120 || !izbaceno[0] || len(izbaceno) != 1 {
		t.Errorf("graf: %v, izbačeno %v, želim 120 cm do 11 h i rupu u satu izdanja", m, izbaceno)
	}
	if z := r.h.zadnjeMjerenje(ctx, st, izdano); !strings.HasPrefix(z, "Zadnje mjerenje: 120 cm") {
		t.Errorf("zadnje mjerenje: %q", z)
	}

	r.h.SetSitoIzvoza(func() SitoIzvoza { return obaSitaSGreskom{} })
	if m, _, _, err := r.h.mjerenoSatno(ctx, st, izdano, 3); err == nil || len(m) != 0 {
		t.Errorf("graf uz pokvareno sito izvoza: %v %v", m, err)
	}
	if z := r.h.zadnjeMjerenje(ctx, st, izdano); !strings.HasPrefix(z, "Zadnje mjerenje: 120 cm") {
		t.Errorf("zadnje mjerenje gleda sito izvoza: %q", z)
	}
	r.h.SetSito(func() SitoOcitanja { return obaSitaSGreskom{} })
	if z := r.h.zadnjeMjerenje(ctx, st, izdano); z != "Zadnje mjerenje sad se ne da provjeriti." {
		t.Errorf("zadnje mjerenje uz pokvareno sito: %q", z)
	}
}

// Poslužitelj stranici daje opis oznaka i čekanja, pa zapamćeni odgovor
// sita na pravoj stranici prestaje vrijediti s promjenom oznake.
func TestPosluziteljDajeStanjeSita(t *testing.T) {
	p, baza := cvorIBazaZaWeb(t, "ured-test")
	rec := ledger.New(baza, "ured-test")
	korisnici := repository.NewUserRepository(baza, rec)
	auth := service.NewAuthService(korisnici, repository.NewSessionRepository(baza))
	moduli := service.NewModuleService(repository.NewModuleRepository(baza, rec))
	s, err := NewServer("", auth, service.NewUserService(korisnici, auth, service.NewSSEBroker()), nil, nil, nil, nil, nil, nil, nil,
		moduli, nil, nil, nil, SupportContact{}, nil, nil, p, rec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.prognozeH == nil || s.prognozeH.stanjeSita == nil {
		t.Fatal("stranica Prognoze nema opis oznaka i čekanja")
	}
	if _, err := s.prognozeH.stanjeSita(context.Background(), "x-letva"); err != nil {
		t.Errorf("opis oznaka i čekanja: %v", err)
	}
}

// Graf ne premošćuje sate koje je sito izbacilo: ravna crta „izmjereno”
// preko kvara izgledala bi kao mjerenje. Sate koje uređaj nije javio
// premošćuje kao i prije.
func TestGrafNePremoscujeIzbaceneSate(t *testing.T) {
	nan := math.NaN()
	v := []float64{100, nan, nan, 130, nan, 150}
	premosti(v, 3, map[int]bool{2: true}, nil)
	if !math.IsNaN(v[1]) || !math.IsNaN(v[2]) || v[4] != 140 {
		t.Errorf("premošćeno %v, želim rupu u 1–2 i 140 u 4", v)
	}
}

// Izdanje je od prije sto dana, pa su očitanja Srednje oko njega samo u
// arhivi (120 cm). U bazi je ostao lažni skok na 900 cm dva sata prije
// izdanja. Sito izvoza ga prepoznaje uz očitanja iz arhive, pa ga graf u
// Excelu ne crta, nego ondje ima rupu.
func TestGrafRanijegIzdanjaBezSkoka(t *testing.T) {
	r := novaRijekaSKvarom(t)
	ctx := context.Background()
	izdano := time.Now().UTC().Truncate(time.Hour).Add(-100 * 24 * time.Hour)
	sat := func(h int) time.Time { return izdano.Add(time.Duration(h) * time.Hour) }
	srednja := r.postaje["srednja"].ID.String()
	cm := 900
	if err := r.ocitanja.Create(ctx, &models.Reading{StationID: srednja, MeasuredAt: sat(-2), LevelCm: &cm,
		Source: models.ReadingSourceImport, Origin: "hv-javno"}); err != nil {
		t.Fatal(err)
	}
	var vrijednosti []string
	for h := -48; h <= 10; h++ {
		if h != -2 {
			vrijednosti = append(vrijednosti, fmt.Sprintf("(1, %d, 120)", sat(h).Unix()))
		}
	}
	arh := arhivaBrojki(t, []nizBrojki{{letva: "srednja", izvor: "hv-uzivo", velicina: "vodostaj", vrsta: "satni"}},
		`INSERT INTO ocitanja (niz, vrijeme, vrijednost) VALUES `+strings.Join(vrijednosti, ", "))
	r.ocitanja.PostaviJavnaIzArhive(func() *repository.ArhivaRepository { return arh }, map[string]string{"hv-javno": "hv-uzivo"})
	r.h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	t.Cleanup(func() {
		// razdoblja zaborava pamte se u paketu; drugi testovi kreću bez njih
		if _, err := r.baza.Exec(`DELETE FROM zaboravljena_javna`); err != nil {
			t.Error(err)
		}
		if err := repository.UcitajZaboravljeno(context.Background(), r.baza); err != nil {
			t.Error(err)
		}
	})
	if err := r.ocitanja.ZapamtiZaboravljeno(ctx, repository.ZaboravljenoRazdoblje{StationID: srednja, Origin: "hv-javno",
		Od: sat(-72), Do: sat(11)}); err != nil {
		t.Fatal(err)
	}
	m, izbaceno, _, err := r.h.mjerenoSatno(ctx, r.postaje["srednja"], izdano, 6)
	if err != nil {
		t.Fatal(err)
	}
	if _, ima := m[-2]; ima || !izbaceno[-2] || m[-3] != 120 || m[-1] != 120 {
		t.Errorf("graf ranijeg izdanja: %v, izbačeno %v", m, izbaceno)
	}
}

// Vodočuvar je očitao Srednju u 11:00 (125 cm), a mjerni uređaj u 11:10
// javlja 900 cm. Sito za sat uzima očitanje najbliže punom satu, ručno, pa
// taj sat ne gleda kao automatski i uređaj ne izbaci. U istom satu ručno
// ima prednost: „Zadnje mjerenje” i graf daju 125 cm, uz ručnu oznaku kvara
// i kad uređaj čeka ručno očitanje, a uz oznaku i kad je uređaj u 11:00,
// ručno u 11:10. Uz zdrav uređaj vrijedi što i u lancu:
// prednost ima očitanje bliže punom satu, ručno u 11:55 pred uređajem u
// 11:45, a uređaj u 11:05 pred kasnijim ručnim u 11:20.
func TestRucnoIUredjajUIstomSatu(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(12 * time.Hour)
	for _, slucaj := range []string{"oznaka", "oznaka, uređaj bliže", "čekanje", "zdrav, ručno bliže", "zdrav, uređaj bliže"} {
		r := novaRijekaSKvarom(t)
		ctx := context.Background()
		rucno := func(kad time.Time, cm int) {
			t.Helper()
			if err := r.ocitanja.Create(ctx, &models.Reading{StationID: r.postaje["srednja"].ID.String(), MeasuredAt: kad,
				LevelCm: &cm, Source: models.ReadingSourceManual, Quality: models.PouzdaneKvalitete[0],
				VrstaBiljeske: models.PouzdaneVrsteRucnog[0]}); err != nil {
				t.Fatal(err)
			}
		}
		r.satno("gornja", dan.Add(-70*time.Hour), izdano, mirno(60))
		sat, zelim := -1, 125
		switch slucaj {
		case "oznaka", "oznaka, uređaj bliže":
			r.satno("srednja", dan.Add(-70*time.Hour), izdano.Add(-2*time.Hour), mirno(120))
			if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
				VALUES ('o1', 'srednja', ?, NULL, 'plovak zapeo', 'Ana Anić', ?, ?)`, izdano.Add(-2*time.Hour), izdano, izdano); err != nil {
				t.Fatal(err)
			}
		case "čekanje":
			r.satno("srednja", dan.Add(-70*time.Hour), izdano.Add(-2*time.Hour), mirno(400))
			rucno(izdano.Add(-30*time.Hour), 120)
		case "zdrav, ručno bliže":
			r.satno("srednja", dan.Add(-70*time.Hour), izdano.Add(-time.Hour), mirno(120))
			r.upisi("srednja", izdano.Add(-15*time.Minute), 120, models.ReadingSourceImport)
			rucno(izdano.Add(-5*time.Minute), 125)
			sat = 0
		case "zdrav, uređaj bliže":
			r.satno("srednja", dan.Add(-70*time.Hour), izdano.Add(-2*time.Hour), mirno(120))
			r.upisi("srednja", izdano.Add(-55*time.Minute), 120, models.ReadingSourceImport)
			rucno(izdano.Add(-40*time.Minute), 125)
			zelim = 120
		}
		switch {
		case slucaj == "zdrav, uređaj bliže":
		case slucaj == "oznaka, uređaj bliže":
			r.upisi("srednja", izdano.Add(-time.Hour), 900, models.ReadingSourceImport)
			rucno(izdano.Add(-50*time.Minute), 125)
		case sat == -1:
			r.upisi("srednja", izdano.Add(-50*time.Minute), 900, models.ReadingSourceImport)
			rucno(izdano.Add(-time.Hour), 125)
		}
		st := r.postaje["srednja"]
		if m, _, _, err := r.h.mjerenoSatno(ctx, st, izdano, 3); err != nil || m[sat] != float64(zelim) {
			t.Errorf("%s: graf u satu %d %v (%v), želim %d", slucaj, sat, m[sat], err, zelim)
		}
		if z := r.h.zadnjeMjerenje(ctx, st, izdano); !strings.HasPrefix(z, fmt.Sprintf("Zadnje mjerenje: %d cm", zelim)) {
			t.Errorf("%s: %q", slucaj, z)
		}
	}
}

// brojiStanje broji koliko je puta opis oznaka i čekanja pročitan.
type brojiStanje struct {
	mu    sync.Mutex
	letve map[string]int
}

func (b *brojiStanje) stanje(_ context.Context, letva string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.letve[letva]++
	return "bez oznaka", nil
}

// Stranica za svaku letvu više puta pita sito (sada, srednjak, graf,
// zadnje mjerenje). Opis oznaka i čekanja čita se jednom po letvi za cijeli
// zahtjev, a sljedeći zahtjev ga čita iznova, pa nova oznaka vrijedi pri
// idućem otvaranju. Kontekst prijave i vrata pomoćnika imaju mjesto za opis,
// a zahtjev koji ga već ima zadržava ga.
func TestOpisOznakaJednomPoZahtjevu(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(11 * time.Hour)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", dan.Add(-70*time.Hour), izdano, mirno(120))
	r.satno("gornja", dan.Add(-70*time.Hour), izdano, mirno(60))
	b := &brojiStanje{letve: map[string]int{}}
	r.h.SetStanjeSita(b.stanje)
	otvori := func(ctx context.Context) {
		t.Helper()
		for _, kod := range []string{"srednja", "gornja"} {
			st := r.postaje[kod]
			if _, err := r.h.mjerenja(ctx, st, izdano.Add(-24*time.Hour), izdano); err != nil {
				t.Fatal(err)
			}
			if _, err := r.h.mjerenjaBezKvara(ctx, st, izdano.Add(-48*time.Hour), izdano); err != nil {
				t.Fatal(err)
			}
			r.h.zadnjeMjerenje(ctx, st, izdano)
		}
	}
	otvori(uzStanjeSita(context.Background()))
	if b.letve["srednja"] != 1 || b.letve["gornja"] != 1 {
		t.Errorf("u jednom zahtjevu opis pročitan %v puta, želim jednom po letvi", b.letve)
	}
	otvori(uzStanjeSita(context.Background()))
	if b.letve["srednja"] != 2 {
		t.Errorf("idući zahtjev ne čita opis iznova: %v", b.letve)
	}
	jedan := uzStanjeSita(context.Background())
	otvori(jedan)
	otvori(uzStanjeSita(jedan)) // vrata pomoćnika unutar prijavljenog zahtjeva
	if b.letve["srednja"] != 3 {
		t.Errorf("drugo mjesto u istom zahtjevu čita opis iznova: %v", b.letve)
	}
	otvori(context.Background())
	if b.letve["srednja"] != 6 {
		t.Errorf("bez mjesta u zahtjevu opis se čita pri svakom pitanju: %v", b.letve)
	}
	for ime, ctx := range map[string]context.Context{
		"prijava":  kontekstPrijave(context.Background(), &service.SessionView{}, models.Visibility{}, false, uuid.Nil),
		"pomoćnik": kontekstMCP(context.Background(), pomocnik.Korisnik{}),
	} {
		if _, ima := ctx.Value(kljucStanjaSita{}).(*stanjaZahtjeva); !ima {
			t.Errorf("%s: zahtjev nema mjesta za opis oznaka", ime)
		}
	}
}

// Na grafu Srednje u Excelu sat sa skokom od 1400 cm dva sata prije
// izdanja ostaje rupa: nije premošćen crtom od 120 do 120 cm.
func TestGrafIzvozaImaRupuNaSkoku(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(12 * time.Hour)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", dan.Add(-70*time.Hour), izdano, func(kad time.Time) int {
		if kad.Equal(izdano.Add(-2 * time.Hour)) {
			return 1400
		}
		return 120
	})
	r.satno("gornja", dan.Add(-70*time.Hour), izdano, mirno(60))
	izdanoH := izdano.Unix() / 3600
	data := PrognozePageData{IzdanoSat: izdanoH,
		Tablice:  []TablicaPrognoza{{Letve: []LetvaPrognoze{{Kod: "srednja", Naziv: "Letva srednja", Racuna: "vodostaj"}}}},
		postajeM: r.postaje,
		prikaz:   map[string]nizPrikaza{"srednja": prikazLetve(0, PregledLetve{Letva: "srednja"}, nil, nil, izdanoH)},
	}
	g := r.h.nizoviGrafova(context.Background(), data)
	if len(g) != 1 {
		t.Fatalf("grafova %d", len(g))
	}
	i := GrafUnatragSati
	if v := g[0].izmjereno; !math.IsNaN(v[i-2]) || v[i-1] != 120 || v[i-3] != 120 {
		t.Errorf("izmjereno oko skoka %v %v %v, želim 120, rupu, 120", v[i-3], v[i-2], v[i-1])
	}
}

// Srednjoj mjerni uređaj zadnjih 14 sati javlja 1400 cm, a Gornja ne javlja
// ništa, pa kvar ne potvrđuje nijedna susjedna letva i lanac ga uzima.
// „Zadnje mjerenje” ga ne pokazuje, kao ni „sada”: zadnje je 120 cm.
func TestZadnjeMjerenjeBezKvaraKojiLanacUzima(t *testing.T) {
	izmisljeniSusjedi(t)
	izdano := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	r := novaRijekaSKvarom(t)
	r.satno("srednja", izdano.Add(-71*time.Hour), izdano, uKvaru(izdano.Add(-13*time.Hour), izdano))
	if z := r.h.zadnjeMjerenje(context.Background(), r.postaje["srednja"], izdano); !strings.HasPrefix(z, "Zadnje mjerenje: 120 cm") {
		t.Errorf("zadnje mjerenje uz kvar koji lanac uzima: %q", z)
	}
}

// U satu s ručnim prednost ima očitanje bliže punom satu, od jednako
// dalekih ranije, a u istom trenutku automatsko, jer ga i lanac tada uzima.
func TestImaPrednostUSatu(t *testing.T) {
	sat := time.Date(2026, 10, 12, 11, 0, 0, 0, models.Zagreb)
	h := satOcitanjaWeb(sat)
	o := func(min int, izvor string) models.Reading {
		return models.Reading{MeasuredAt: sat.Add(time.Duration(min) * time.Minute), Source: izvor}
	}
	ru, au := models.ReadingSourceManual, models.ReadingSourceImport
	for _, s := range []struct {
		ime  string
		a, b models.Reading
		ima  bool
	}{
		{"bliže", o(-5, ru), o(10, au), true},
		{"dalje", o(-20, au), o(5, ru), false},
		{"jednako daleko, ranije", o(-10, au), o(10, ru), true},
		{"jednako daleko, kasnije", o(10, ru), o(-10, au), false},
		{"isti trenutak, automatsko", o(5, au), o(5, ru), true},
		{"isti trenutak, ručno", o(5, ru), o(5, au), false},
	} {
		if got := imaPrednost(s.a, s.b, h); got != s.ima {
			t.Errorf("%s: %v, želim %v", s.ime, got, s.ima)
		}
	}
}

// Očitanje uređaja bez vodostaja (samo protok) ne istiskuje ručno u istom
// satu, ni kad je bliže punom satu.
func TestPrednostUSatuBezVodostaja(t *testing.T) {
	sat := time.Date(2026, 10, 12, 11, 0, 0, 0, models.Zagreb)
	cm, q := 125, 60.0
	rs := []models.Reading{
		{MeasuredAt: sat, FlowM3s: &q, Source: models.ReadingSourceImport},
		{MeasuredAt: sat.Add(10 * time.Minute), LevelCm: &cm, Source: models.ReadingSourceManual},
	}
	if out := prednostUSatuSRucnim(rs, nil); len(out) != 1 || out[0].Source != models.ReadingSourceManual {
		t.Errorf("u satu ostaje %+v, želim ručno", out)
	}
}

// Uređaj je pod oznakom kvara, a vodočuvar je letvu očitao jednom, šest
// sati prije izdanja. To ručno nema susjedne vrijednosti, pa na grafu u
// Excelu nema crte: dobiva oznaku točke. Brojevi su izmišljeni.
func TestGrafIzvozaOznacavaUsamljenoRucno(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(12 * time.Hour)
	r := novaRijekaSKvarom(t)
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', 'srednja', ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, izdano.Add(-10*time.Hour), dan, dan); err != nil {
		t.Fatal(err)
	}
	r.satno("srednja", dan.Add(-70*time.Hour), izdano, func(kad time.Time) int {
		if !kad.Before(izdano.Add(-10 * time.Hour)) {
			return 900
		}
		return 120
	})
	r.rucnoNaSrednju(izdano.Add(-6*time.Hour), 125)
	r.satno("gornja", dan.Add(-70*time.Hour), izdano, mirno(60))
	izdanoH := izdano.Unix() / 3600
	data := PrognozePageData{IzdanoSat: izdanoH,
		Tablice:  []TablicaPrognoza{{Letve: []LetvaPrognoze{{Kod: "srednja", Naziv: "Letva srednja", Racuna: "vodostaj"}}}},
		postajeM: r.postaje,
		prikaz:   map[string]nizPrikaza{"srednja": prikazLetve(0, PregledLetve{Letva: "srednja"}, nil, nil, izdanoH)},
	}
	g := r.h.nizoviGrafova(context.Background(), data)
	if len(g) != 1 {
		t.Fatalf("grafova %d", len(g))
	}
	i := GrafUnatragSati - 6
	if v := g[0].izmjereno; v[i] != 125 || !math.IsNaN(v[i-1]) || !math.IsNaN(v[i+1]) {
		t.Fatalf("izmjereno oko ručnog %v %v %v, želim rupu, 125, rupu", v[i-1], v[i], v[i+1])
	}
	x := make([]float64, len(g[0].izmjereno))
	for _, n := range grafLetve(g[0], x, 2, 20).Nizovi {
		if n.Naziv == "izmjereno" && !slices.Contains(n.Tocke, i) {
			t.Errorf("ručno u %d nema oznake točke: %v", i, n.Tocke)
		}
	}
}
