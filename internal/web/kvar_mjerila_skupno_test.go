package web

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/skok"
)

// brojacVeza omata postojeći SQLite pokretač i broji svaki upit prema bazi
// kako bi test izmjerio točan broj čitanja baze.
type brojacVeza struct {
	osnova driver.Driver
	dsn    string
	upita  *atomic.Int64
}

func (b brojacVeza) Connect(context.Context) (driver.Conn, error) {
	c, err := b.osnova.Open(b.dsn)
	if err != nil {
		return nil, err
	}
	return brojacConn{Conn: c, upita: b.upita}, nil
}

func (b brojacVeza) Driver() driver.Driver { return b.osnova }

type brojacConn struct {
	driver.Conn
	upita *atomic.Int64
}

func (c brojacConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.upita.Add(1)
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func (c brojacConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	c.upita.Add(1)
	return c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, query)
}

// sporiKvarovi simuliraju sporo čitanje stanja mjerila po letvi, poštujući
// istek konteksta.
type sporiKvarovi struct {
	kvaroviZadani
	kasni time.Duration
}

func (s sporiKvarovi) Stanje(ctx context.Context, sifra string) (*plato.Kvar, error) {
	t := time.NewTimer(s.kasni)
	defer t.Stop()
	select {
	case <-t.C:
		return s.kvaroviZadani.Stanje(ctx, sifra)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s sporiKvarovi) Stanja(ctx context.Context, sifre []string, javi func(string, *plato.Kvar)) error {
	return stanjaPoRedu(ctx, s.Stanje, sifre, javi)
}

// Popis Očitanja čita stanje uređaja svih letava popisa skupno, umjesto
// upit po upit za svaku letvu, i daje iste znakove kao pojedinačna provjera.
// Kad istekne zajednički rok stranice, letve čije stanje nije stiglo nose
// znak da kvar nije provjeren, umjesto da izgledaju kao ispravne.
func TestZnakoviMjerilaSkupnoIRok(t *testing.T) {
	t.Run("skupno čitanje smanjuje broj upita i čuva iste znakove", func(t *testing.T) {
		put := filepath.Join(t.TempDir(), "skupno.db")
		baza, err := db.BazaIzPredloska(put)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { baza.Close() })

		var upita atomic.Int64
		brojana := sql.OpenDB(brojacVeza{osnova: baza.Driver(), dsn: put, upita: &upita})
		t.Cleanup(func() { brojana.Close() })

		p := novaPostavaKvara(t, nil)
		// Zamijeni bazu na postavi nije potrebno: testiramo znakoviMjerila s
		// pravim plato.Procjenitelj nad brojanom bazom i 10 izmišljenih letava.
		ctx := context.Background()
		sada := time.Now().UTC().Truncate(time.Hour)
		stationRepo := repository.NewStationRepository(baza, p.rec)
		readingRepo := repository.NewReadingRepository(baza, p.rec)
		kvarRepo := repository.NewKvarUredjajaRepository(baza, p.rec)

		var letve []models.GaugeSummary
		var sifre []string
		var ocitanja []models.Reading
		for i := 1; i <= 10; i++ {
			sifra := fmt.Sprintf("probna-%02d", i)
			ime := fmt.Sprintf("Probna %02d", i)
			if i == 9 || i == 10 {
				ime = fmt.Sprintf("HE Probna %02d", i) // izuzeta letva (elektrana)
			}
			st := &models.Station{
				ID: uuid.New(), Code: sifra, Name: ime,
				WatercourseCode: "VODA-P", Stationing: fmt.Sprintf("rkm %d", i*5),
			}
			if err := stationRepo.CreateStation(ctx, st); err != nil {
				t.Fatal(err)
			}
			sifre = append(sifre, sifra)
			letve = append(letve, models.GaugeSummary{
				Key: "station:" + st.ID.String(), Name: ime, StationID: st.ID.String(), Sifra: sifra, Kind: "POSTAJA",
			})
			for h := 48; h >= 0; h-- {
				cm := 150 + (h%7)*8 + i
				if i == 1 {
					cm = 412 // zaglavljena letva
				}
				ocitanja = append(ocitanja, models.Reading{
					ID: uuid.New(), StationID: st.ID.String(),
					MeasuredAt: sada.Add(-time.Duration(h) * time.Hour),
					LevelCm:    &cm, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr",
				})
			}
		}
		if _, err := readingRepo.ImportBatch(ctx, ocitanja); err != nil {
			t.Fatal(err)
		}
		// Ručne oznake kvara na jednoj običnoj i jednoj izuzetoj letvi
		for _, sifra := range []string{"probna-03", "probna-10"} {
			oz := &models.KvarUredjaja{Letva: sifra, Od: sada.Add(-5 * time.Hour), Oznacio: "Ana Anić", Razlog: "uređaj stoji"}
			if err := kvarRepo.Oznaci(ctx, oz, sada); err != nil {
				t.Fatal(err)
			}
		}

		// Referentni procjenitelj (pojedinačno Stanje) i ispitivani nad brojanom bazom
		ref := plato.Novi(baza, nil, skok.NoviPragovi(nil), nil)
		ispitani := plato.Novi(brojana, nil, skok.NoviPragovi(nil), nil)
		for _, s := range sifre {
			if _, err := ref.Svojstva(ctx, s); err != nil {
				t.Fatal(err)
			}
			if _, err := ispitani.Svojstva(ctx, s); err != nil {
				t.Fatal(err)
			}
		}

		p.h.SetKvaroviMjerila(func() KvaroviMjerila { return ispitani })

		// Hladno čitanje (stanja još nisu u predmemoriji)
		upita.Store(0)
		znakovi := p.h.znakoviMjerila(ctx, letve, sada)
		hladno := upita.Load()
		t.Logf("upita prema bazi za 10 letava (hladno): %d", hladno)
		if hladno > 4 {
			t.Errorf("hladno čitanje za 10 letava napravilo je %d upita u bazu, očekivano najviše 4", hladno)
		}

		// Toplo čitanje (stanja u predmemoriji)
		upita.Store(0)
		znakoviToplo := p.h.znakoviMjerila(ctx, letve, sada)
		toplo := upita.Load()
		t.Logf("upita prema bazi za 10 letava (toplo): %d", toplo)
		if toplo > 1 {
			t.Errorf("toplo čitanje za 10 letava napravilo je %d upita u bazu, očekivano najviše 1", toplo)
		}

		// Provjera da su svi znakovi isti kao pojedinačno Stanje
		for _, g := range letve {
			k, err := ref.Stanje(ctx, g.Sifra)
			if err != nil {
				t.Fatalf("ref Stanje %s: %v", g.Sifra, err)
			}
			var ocekivano ZnakLetve
			if k != nil {
				okv := okvirKvara(ctx, ref, g.Sifra, k)
				if ref.Izuzeta(ctx, g.Sifra) {
					if okv.Oznacen {
						ocekivano = ZnakLetve{Kvar: okv.Tekst, Oznacen: true}
					}
				} else {
					ocekivano = ZnakLetve{Kvar: okv.Tekst, NaDnu: okv.NaDnu, Oznacen: okv.Oznacen}
				}
			}
			if znakovi[g.Key] != ocekivano {
				t.Errorf("hladno %s: dobiveno %+v, očekivano %+v", g.Sifra, znakovi[g.Key], ocekivano)
			}
			if znakoviToplo[g.Key] != ocekivano {
				t.Errorf("toplo %s: dobiveno %+v, očekivano %+v", g.Sifra, znakoviToplo[g.Key], ocekivano)
			}
		}
		if znakovi[letve[2].Key].Kvar == "" || !znakovi[letve[2].Key].Oznacen {
			t.Errorf("ručno označena letva probna-03 mora imati znak kvara: %+v", znakovi[letve[2].Key])
		}
		if znakovi[letve[9].Key].Kvar == "" || !znakovi[letve[9].Key].Oznacen {
			t.Errorf("izuzeta letva s ručnom oznakom probna-10 mora imati znak kvara: %+v", znakovi[letve[9].Key])
		}
	})

	t.Run("istek roka ne prikazuje uređaj kao ispravan", func(t *testing.T) {
		spori := sporiKvarovi{
			kvaroviZadani: kvaroviZadani{sifre: map[string]string{}},
			kasni:         160 * time.Millisecond,
		}
		p := novaPostavaKvara(t, spori)
		ctx := context.Background()
		spori.sifre[p.donji.ID.String()] = p.donji.Code
		spori.sifre[p.srednji.ID.String()] = p.srednji.Code
		for i := 1; i <= 3; i++ {
			st := &models.Station{ID: uuid.New(), Code: fmt.Sprintf("spora-%02d", i), Name: fmt.Sprintf("Spora %02d", i)}
			if err := p.stanice.CreateStation(ctx, st); err != nil {
				t.Fatal(err)
			}
			cm := 210
			if _, err := p.ocitanja.ImportBatch(ctx, []models.Reading{{
				ID: uuid.New(), StationID: st.ID.String(), MeasuredAt: time.Now().Add(-time.Hour).Truncate(time.Hour),
				LevelCm: &cm, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr",
			}}); err != nil {
				t.Fatal(err)
			}
			spori.sifre[st.ID.String()] = st.Code
		}
		p.h.SetKvaroviMjerila(func() KvaroviMjerila { return spori })

		stariRok := service.RokUredjaja
		service.RokUredjaja = 100 * time.Millisecond
		t.Cleanup(func() { service.RokUredjaja = stariRok })

		pocetak := time.Now()
		popis := zoviKao(t, p.mux, "/readings")
		trajanje := time.Since(pocetak)
		if trajanje > 400*time.Millisecond {
			t.Errorf("popis je čekao %v za 5 sporih letava, a rok za cijelu stranicu je %v", trajanje, service.RokUredjaja)
		}
		if !strings.Contains(popis, "data-znak-provjere") || !strings.Contains(popis, "Kvar mjernog uređaja nije provjeren.") {
			t.Error("nakon isteka roka letva bez stanja izgleda kao ispravna umjesto neprovjerene")
		}
	})

	t.Run("greška čitanja daje neprovjereno", func(t *testing.T) {
		p := novaPostavaKvara(t, nil)
		idA, idB := p.donji.ID.String(), p.srednji.ID.String()
		letve := []models.GaugeSummary{
			{Key: "station:" + idA, StationID: idA, Sifra: p.donji.Code, Kind: "POSTAJA"},
			{Key: "station:" + idB, StationID: idB, Sifra: p.srednji.Code, Kind: "POSTAJA"},
			{Key: "structure:u1", Kind: models.StructureKindSluice},
			{Key: "structure:b1", Kind: "BRANA"},
		}
		// i obična i izuzeta letva dobiju Neprovjereno, a ustava nema znaka
		kv := kvaroviZadani{
			sifre:   map[string]string{idA: p.donji.Code, idB: p.srednji.Code},
			izuzete: map[string]bool{p.srednji.Code: true},
			greska:  errors.New("baza zaključana"),
		}
		p.h.SetKvaroviMjerila(func() KvaroviMjerila { return kv })
		z := p.h.znakoviMjerila(context.Background(), letve, time.Now())
		if !z[letve[0].Key].Neprovjereno || !z[letve[1].Key].Neprovjereno {
			t.Errorf("greška čitanja mora dati Neprovjereno za obje letve: %+v", z)
		}
		if _, ima := z[letve[2].Key]; ima {
			t.Errorf("ustava ne smije imati znak: %+v", z[letve[2].Key])
		}
	})

	t.Run("letva koja ne stigne ne sakrije gotove, a dovrši se u pozadini", func(t *testing.T) {
		p := novaPostavaKvara(t, nil)
		idA, idB := p.donji.ID.String(), p.srednji.ID.String()
		letve := []models.GaugeSummary{
			{Key: "station:" + idA, StationID: idA, Sifra: p.donji.Code, Kind: "POSTAJA"},
			{Key: "station:" + idB, StationID: idB, Sifra: p.srednji.Code, Kind: "POSTAJA"},
		}
		stariRok := service.RokUredjaja
		service.RokUredjaja = 100 * time.Millisecond
		t.Cleanup(func() { service.RokUredjaja = stariRok })
		pusti, gotova := make(chan struct{}), make(chan error, 1)
		kv := zapelaLetva{
			kvaroviZadani: kvaroviZadani{
				sifre:  map[string]string{idA: p.donji.Code, idB: p.srednji.Code},
				stanje: map[string]*plato.Kvar{p.donji.Code: {Vrsta: plato.Zaglavljen, Cm: 412, Od: time.Now().Add(-30 * time.Hour), Do: time.Now()}},
			},
			zapela: p.srednji.Code, pusti: pusti, gotova: gotova,
		}
		p.h.SetKvaroviMjerila(func() KvaroviMjerila { return kv })
		z := p.h.znakoviMjerila(context.Background(), letve, time.Now())
		if x := z[letve[0].Key]; x.Kvar == "" || x.Neprovjereno {
			t.Errorf("letva kojoj je stanje stiglo nema svoj znak: %+v", x)
		}
		if x := z[letve[1].Key]; !x.Neprovjereno {
			t.Errorf("letva kojoj stanje nije stiglo izgleda ispravno: %+v", x)
		}
		close(pusti)
		select {
		case err := <-gotova:
			if err != nil {
				t.Errorf("čitanje je prekinuto kad je rok istekao: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("čitanje se nije nastavilo u pozadini")
		}
	})
}

// zapelaLetva su mjerila kojima čitanje jedne letve zapne dok ga test ne
// pusti; gotova dobije stanje konteksta tog čitanja na kraju.
type zapelaLetva struct {
	kvaroviZadani
	zapela string
	pusti  <-chan struct{}
	gotova chan<- error
}

func (z zapelaLetva) Stanja(ctx context.Context, sifre []string, javi func(string, *plato.Kvar)) error {
	return stanjaPoRedu(ctx, func(ctx context.Context, sifra string) (*plato.Kvar, error) {
		if sifra == z.zapela {
			<-z.pusti
			z.gotova <- ctx.Err()
		}
		return z.Stanje(ctx, sifra)
	}, sifre, javi)
}
