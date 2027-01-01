package web

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/pomocnik"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// okolinaDugiKvar slaže izmišljenu letvu Sopot s bazom očitanja i opcijskom
// arhivom za provjeru povijesti letve kad kvar mjernog uređaja traje dulje
// od prozora prvog čitanja.
type okolinaDugiKvar struct {
	s  *Server
	h  *StationsHandler
	rr *repository.ReadingRepository
	st models.Station
}

func novaOkolinaDugiKvar(t *testing.T, arh *repository.ArhivaRepository) okolinaDugiKvar {
	t.Helper()
	ctx := context.Background()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "sopot.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, "cvor-sopot")
	postaje := repository.NewStationRepository(baza, rec)
	rr := repository.NewReadingRepository(baza, rec)
	st := models.Station{ID: uuid.New(), Code: "p-sopot", Name: "Sopot", Watercourse: "Bistra"}
	if err := postaje.CreateStation(ctx, &st); err != nil {
		t.Fatal(err)
	}
	h := NewStationsHandler(service.NewStationService(postaje, nil, nil), nil)
	h.SetReadingService(service.NewReadingService(rr, postaje, nil, nil, nil))
	if arh != nil {
		h.SetArhiva(func() *repository.ArhivaRepository { return arh })
	}
	return okolinaDugiKvar{s: &Server{stationsH: h}, h: h, rr: rr, st: st}
}

func (o okolinaDugiKvar) upisiUredjaj(t *testing.T, kad time.Time, cm int) {
	t.Helper()
	v := cm
	if _, err := o.rr.ImportBatch(context.Background(), []models.Reading{{
		ID: uuid.New(), StationID: o.st.ID.String(), MeasuredAt: kad.UTC(), LevelCm: &v,
		Source: models.ReadingSourceImport, Origin: "proba",
	}}); err != nil {
		t.Fatal(err)
	}
}

// arhivaRedak opisuje jedan redak tablice spoj za izmišljenu arhivu testa.
type arhivaRedak struct {
	korak string
	kad   time.Time
	cm    float64
	izvor string
}

// sloziArhivuSpoja stvara malu arhivu sa zadanim redcima u tablici spoj za p-sopot.
func sloziArhivuSpoja(t *testing.T, redci []arhivaRedak) *repository.ArhivaRepository {
	t.Helper()
	put := filepath.Join(t.TempDir(), "sopot-arhiva.db")
	a, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.Exec(`
		CREATE TABLE nizovi (id INTEGER PRIMARY KEY, sliv TEXT NOT NULL DEFAULT 'bistra',
			letva TEXT NOT NULL, izvor TEXT NOT NULL, velicina TEXT NOT NULL, vrsta TEXT NOT NULL,
			od TEXT NOT NULL DEFAULT '', do TEXT NOT NULL DEFAULT '', zapisa INTEGER NOT NULL DEFAULT 0);
		CREATE TABLE spoj (letva TEXT NOT NULL, velicina TEXT NOT NULL, korak TEXT NOT NULL,
			vrijeme INTEGER NOT NULL, vrijednost REAL NOT NULL, izvor TEXT NOT NULL,
			vrsta TEXT NOT NULL DEFAULT 'trenutna', tocnost REAL NOT NULL DEFAULT 0,
			PRIMARY KEY (letva, velicina, korak, vrijeme)) WITHOUT ROWID;`); err != nil {
		t.Fatal(err)
	}
	tx, err := a.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range redci {
		izvor := r.izvor
		if izvor == "" {
			izvor = "hdv-satni"
		}
		if _, err := tx.Exec(`INSERT INTO spoj (letva, velicina, korak, vrijeme, vrijednost, izvor)
			VALUES ('p-sopot', 'vodostaj', ?, ?, ?, ?)`, r.korak, r.kad.UTC().Unix(), r.cm, izvor); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	arh, err := repository.OpenArhiva(put)
	if err != nil || arh == nil {
		t.Fatalf("otvaranje arhive: %v", err)
	}
	t.Cleanup(func() { arh.Close() })
	return arh
}

// Kad kvar uređaja traje dulje od dana (više od 20 satnih očitanja), a i
// spojeni niz arhive sadrži te sate pod naknadnom ručnom oznakom kvara,
// povijest letve ne smije vratiti vrijednost iz kvara nego zadnju ispravnu
// vrijednost prije kvara.
func TestPovijestDugiKvarNeUzimaKvarIzArhive(t *testing.T) {
	pocKvara := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	var redci []arhivaRedak
	// 12 ispravnih sati prije kvara (240 cm)
	for h := -12; h < 0; h++ {
		redci = append(redci, arhivaRedak{korak: "satni", kad: pocKvara.Add(time.Duration(h) * time.Hour), cm: 240})
	}
	// 36 sati u kvaru (950 cm) i dnevni retci za oba dana kvara
	for h := 0; h < 36; h++ {
		redci = append(redci, arhivaRedak{korak: "satni", kad: pocKvara.Add(time.Duration(h) * time.Hour), cm: 950})
	}
	redci = append(redci,
		arhivaRedak{korak: "dnevni", kad: time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC), cm: 240},
		arhivaRedak{korak: "dnevni", kad: time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC), cm: 950},
		arhivaRedak{korak: "dnevni", kad: time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC), cm: 950},
	)
	o := novaOkolinaDugiKvar(t, sloziArhivuSpoja(t, redci))
	// 30 satnih očitanja u operativnoj bazi — sva u kvaru (dulje od 20 očitanja i od dana)
	for h := 6; h < 36; h++ {
		o.upisiUredjaj(t, pocKvara.Add(time.Duration(h)*time.Hour), 950)
	}
	oznake := func(_ context.Context, _ string) ([]models.KvarUredjaja, error) {
		return []models.KvarUredjaja{{Letva: o.st.Code, Od: pocKvara}}, nil
	}
	o.h.SetProvjeraKvara(func() *service.ProvjeraKvara {
		return service.NovaProvjeraKvara(nil, oznake, nil)
	})

	p, err := o.s.PovijestPomocnika().Povijest(context.Background(), o.st, pomocnik.UpitPovijesti{})
	if err != nil {
		t.Fatal(err)
	}
	if p.Sada == nil {
		t.Fatalf("očekivan je zadnji ispravan vodostaj prije kvara (240 cm), dobiven nil (napomena %q)", p.SadaNapomena)
	}
	if p.Sada.Cm != 240 || !p.Sada.Kad.Equal(pocKvara.Add(-time.Hour)) {
		t.Errorf("povijest u dugom kvaru vratila %+v; očekivano 240 cm iz %v (ne smije biti 950 iz kvara)", p.Sada, pocKvara.Add(-time.Hour))
	}
}

// Kad kvar u operativnim očitanjima traje dulje od 20 očitanja (i za satna i
// za desetminutna očitanja), a prije njega postoji ispravno očitanje, povijest
// pronalazi to ranije ispravno očitanje.
func TestPovijestDugiKvarNalaziRanijeDobroOcitanje(t *testing.T) {
	for _, slucaj := range []struct {
		ime     string
		korak   time.Duration
		prije   time.Duration
		broj    int
		dodaj05 bool
	}{
		{"satna dulje od dana", time.Hour, time.Hour, 28, false},
		// 05:50 pripada satu 06:00 (u kvaru), pa je prvo dobro 05:20 (pripada satu 05:00)
		{"desetminutna dulje od 20 očitanja", 10 * time.Minute, 40 * time.Minute, 30, true},
	} {
		t.Run(slucaj.ime, func(t *testing.T) {
			o := novaOkolinaDugiKvar(t, nil)
			pocKvara := time.Date(2026, 3, 4, 6, 0, 0, 0, time.UTC)
			dobroKad := pocKvara.Add(-slucaj.prije)
			o.upisiUredjaj(t, dobroKad, 265)
			if slucaj.dodaj05 {
				o.upisiUredjaj(t, pocKvara.Add(-10*time.Minute), 950)
			}
			for i := 0; i < slucaj.broj; i++ {
				o.upisiUredjaj(t, pocKvara.Add(time.Duration(i)*slucaj.korak), 950)
			}
			oznake := func(_ context.Context, _ string) ([]models.KvarUredjaja, error) {
				return []models.KvarUredjaja{{Letva: o.st.Code, Od: pocKvara}}, nil
			}
			o.h.SetProvjeraKvara(func() *service.ProvjeraKvara {
				return service.NovaProvjeraKvara(nil, oznake, nil)
			})

			p, err := o.s.PovijestPomocnika().Povijest(context.Background(), o.st, pomocnik.UpitPovijesti{})
			if err != nil {
				t.Fatal(err)
			}
			if p.Sada == nil || p.Sada.Cm != 265 || !p.Sada.Kad.Equal(dobroKad) || p.Sada.Izvor != "očitanja" || p.SadaNapomena != "" {
				t.Errorf("očekivano ispravno očitanje 265 cm iz %v; dobiveno sada=%+v, napomena=%q", dobroKad, p.Sada, p.SadaNapomena)
			}
		})
	}
}

// Kad su sva dostupna očitanja i sve vrijednosti u arhivi u kvaru (ili iz
// niza -kvar), zadnje vrijednosti nema, a odgovor kroz SadaNapomena kaže da
// ispravnog vodostaja nema.
func TestPovijestSvaOcitanjaUKvaruKazeDaNemaIspravnog(t *testing.T) {
	pocKvara := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	var redci []arhivaRedak
	for h := 0; h < 30; h++ {
		redci = append(redci, arhivaRedak{korak: "satni", kad: pocKvara.Add(time.Duration(h) * time.Hour), cm: 950})
	}
	redci = append(redci,
		arhivaRedak{korak: "dnevni", kad: time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC), cm: 950},
		arhivaRedak{korak: "dnevni", kad: time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC), cm: 950},
	)
	o := novaOkolinaDugiKvar(t, sloziArhivuSpoja(t, redci))
	for h := 0; h < 26; h++ {
		o.upisiUredjaj(t, pocKvara.Add(time.Duration(h)*time.Hour), 950)
	}
	oznake := func(_ context.Context, _ string) ([]models.KvarUredjaja, error) {
		return []models.KvarUredjaja{{Letva: o.st.Code, Od: pocKvara}}, nil
	}
	o.h.SetProvjeraKvara(func() *service.ProvjeraKvara {
		return service.NovaProvjeraKvara(nil, oznake, nil)
	})

	p, err := o.s.PovijestPomocnika().Povijest(context.Background(), o.st, pomocnik.UpitPovijesti{})
	if err != nil {
		t.Fatal(err)
	}
	if p.Sada != nil || p.Razina != nil {
		t.Fatalf("sve vrijednosti su u kvaru pa sada mora biti nil; dobiveno sada=%+v, razina=%v", p.Sada, p.Razina)
	}
	if p.SadaNapomena == "" {
		t.Error("kad ispravnog vodostaja nema zbog kvara, odgovor mora imati napomenu (SadaNapomena)")
	}
}

// Kad je u arhivi satni niz sav u kvaru (uključujući izvor -kvar), uzima se
// ispravan dnevni redak; kad su i dnevni u kvaru bez operativnih očitanja,
// odgovor kaže da ispravne vrijednosti nema.
func TestPovijestArhivaKvarPadaNaIspravanDnevniIliNapomenu(t *testing.T) {
	pocKvara := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	arhS := sloziArhivuSpoja(t, []arhivaRedak{
		{korak: "satni", kad: pocKvara.Add(time.Hour), cm: 990, izvor: "hdv-kvar"},
		{korak: "dnevni", kad: time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC), cm: 215, izvor: "hdv"},
		{korak: "dnevni", kad: time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC), cm: 990, izvor: "hdv"},
	})
	o := novaOkolinaDugiKvar(t, arhS)
	oznake := func(_ context.Context, _ string) ([]models.KvarUredjaja, error) {
		return []models.KvarUredjaja{{Letva: o.st.Code, Od: pocKvara}}, nil
	}
	o.h.SetProvjeraKvara(func() *service.ProvjeraKvara {
		return service.NovaProvjeraKvara(nil, oznake, nil)
	})
	p, err := o.s.PovijestPomocnika().Povijest(context.Background(), o.st, pomocnik.UpitPovijesti{})
	if err != nil || p.Sada == nil || p.Sada.Cm != 215 || p.SadaNapomena != "" {
		t.Fatalf("pad na ispravan dnevni: sada=%+v, napomena=%q, err=%v", p.Sada, p.SadaNapomena, err)
	}

	// Bez ispravnog dnevnog i bez očitanja: nema zadnje vrijednosti i stoji napomena.
	arhSveKvar := sloziArhivuSpoja(t, []arhivaRedak{
		{korak: "satni", kad: pocKvara.Add(time.Hour), cm: 990, izvor: "hdv-kvar"},
	})
	o2 := novaOkolinaDugiKvar(t, arhSveKvar)
	p2, err := o2.s.PovijestPomocnika().Povijest(context.Background(), o2.st, pomocnik.UpitPovijesti{})
	if err != nil || p2.Sada != nil || p2.SadaNapomena == "" {
		t.Fatalf("samo -kvar u arhivi: sada=%+v, napomena=%q, err=%v", p2.Sada, p2.SadaNapomena, err)
	}
}

// Kad je u bazi točno 20 očitanja i sva su u kvaru (rub prve stranice), te kad
// provjera kvara uređaja zakaže bez zamjenske arhive, odgovor ne daje vrijednost
// i u napomeni kaže zašto je nema.
func TestPovijestRubStraniceINeprovjerenBezArhive(t *testing.T) {
	pocKvara := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	o := novaOkolinaDugiKvar(t, nil)
	for h := 0; h < 20; h++ {
		o.upisiUredjaj(t, pocKvara.Add(time.Duration(h)*time.Hour), 950)
	}
	kv := mjerilaPoLetviRazdoblje{
		razdoblje: map[string][]plato.Kvar{
			o.st.Code: {{Vrsta: plato.Zaglavljen, Od: pocKvara, Do: pocKvara.Add(24 * time.Hour), Cm: 950, Traje: true}},
		},
	}
	o.h.SetProvjeraKvara(func() *service.ProvjeraKvara {
		return service.NovaProvjeraKvara(kv, nil, nil)
	})
	p, err := o.s.PovijestPomocnika().Povijest(context.Background(), o.st, pomocnik.UpitPovijesti{})
	if err != nil || p.Sada != nil || p.SadaNapomena != napomenaKvaraZadnjeg {
		t.Fatalf("točno 20 u kvaru bez arhive: sada=%+v, napomena=%q, err=%v", p.Sada, p.SadaNapomena, err)
	}

	kvErr := mjerilaPoLetviRazdoblje{err: map[string]error{o.st.Code: errors.New("arhiva nedostupna")}}
	o.h.SetProvjeraKvara(func() *service.ProvjeraKvara {
		return service.NovaProvjeraKvara(kvErr, nil, nil)
	})
	p2, err := o.s.PovijestPomocnika().Povijest(context.Background(), o.st, pomocnik.UpitPovijesti{})
	if err != nil || p2.Sada != nil || p2.SadaNapomena != napomenaNeprovjerenogKvara {
		t.Fatalf("greška provjere bez arhive: sada=%+v, napomena=%q, err=%v", p2.Sada, p2.SadaNapomena, err)
	}
}

// Stranica bez vodostaja (samo temperatura) između kvara i dobrog očitanja ne
// prekida traženje, a greška baze pri listanju vraća grešku.
func TestPovijestStranicaTemperaturaIGreskaListanja(t *testing.T) {
	pocKvara := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	o := novaOkolinaDugiKvar(t, nil)
	o.upisiUredjaj(t, pocKvara.Add(-250*time.Hour), 230)
	var temp []models.Reading
	for h := 1; h <= 205; h++ {
		temp = append(temp, models.Reading{ID: uuid.New(), StationID: o.st.ID.String(),
			MeasuredAt: pocKvara.Add(-time.Duration(h) * time.Hour), TempC: new(7.0),
			Source: models.ReadingSourceImport, Origin: "proba"})
	}
	if _, err := o.rr.ImportBatch(context.Background(), temp); err != nil {
		t.Fatal(err)
	}
	for h := 0; h < 20; h++ {
		o.upisiUredjaj(t, pocKvara.Add(time.Duration(h)*time.Hour), 950)
	}
	oznake := func(_ context.Context, _ string) ([]models.KvarUredjaja, error) {
		return []models.KvarUredjaja{{Letva: o.st.Code, Od: pocKvara}}, nil
	}
	o.h.SetProvjeraKvara(func() *service.ProvjeraKvara {
		return service.NovaProvjeraKvara(nil, oznake, nil)
	})
	if v, nap, err := zadnjeOcitanje(context.Background(), o.h, o.st); err != nil || v == nil || v.Cm != 230 || nap != "" {
		t.Fatalf("stranica temperatura između kvara i dobrog: v=%+v, nap=%q, err=%v", v, nap, err)
	}
}

// Greška čitanja baze tijekom listanja očitanja unatrag vraća grešku.
func TestPovijestGreskaListanjaZadnjeg(t *testing.T) {
	pocKvara := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	o := novaOkolinaDugiKvar(t, nil)
	zatvorena, err := db.OpenDB(filepath.Join(t.TempDir(), "zatvorena.db"))
	if err != nil {
		t.Fatal(err)
	}
	zatvorena.Close()
	o.h.readingService = service.NewReadingService(repository.NewReadingRepository(zatvorena, nil), nil, nil, nil, nil)
	if v, _, err := traziDobroOcitanje(context.Background(), o.h, o.st, pocKvara); v != nil || err == nil {
		t.Fatalf("greška u traziDobroOcitanje: v=%+v, err=%v", v, err)
	}
}

// Točno jedna puna stranica arhive u kvaru: sljedeća stranica vraća prazan
// popis i odgovor kaže da ispravne vrijednosti nema.
func TestPovijestRubStraniceArhive(t *testing.T) {
	pocKvara := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	var punih400 []arhivaRedak
	for h := 0; h < stranicaArhiveZadnjeg; h++ {
		punih400 = append(punih400, arhivaRedak{korak: "satni", kad: pocKvara.Add(time.Duration(h) * time.Hour), cm: 950})
	}
	o := novaOkolinaDugiKvar(t, sloziArhivuSpoja(t, punih400))
	oznake := func(_ context.Context, _ string) ([]models.KvarUredjaja, error) {
		return []models.KvarUredjaja{{Letva: o.st.Code, Od: pocKvara}}, nil
	}
	o.h.SetProvjeraKvara(func() *service.ProvjeraKvara {
		return service.NovaProvjeraKvara(nil, oznake, nil)
	})
	p, err := o.s.PovijestPomocnika().Povijest(context.Background(), o.st, pomocnik.UpitPovijesti{})
	if err != nil || p.Sada != nil || p.SadaNapomena != napomenaKvaraZadnjeg {
		t.Fatalf("400 sati arhive u kvaru: sada=%+v, napomena=%q, err=%v", p.Sada, p.SadaNapomena, err)
	}
}
