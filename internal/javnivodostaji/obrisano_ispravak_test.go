package javnivodostaji

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Obrisano ili ispražnjeno preuzeto očitanje ne smije vratiti automatski
// ispravak telemetrije s drugog računala, ni u jednom redoslijedu razmjene
// ni na trećem računalu koje je ispravak već primilo. Novo ručno očitanje za
// isti sat i kasnija izmjena osobe uvijek vrijede. Letve, osobe i brojevi su
// izmišljeni.

// racunaloSImenom stvara čvor s vlastitom bazom i zadanom oznakom čvora.
func racunaloSImenom(t *testing.T, st *models.Station, cvor string) racunalo {
	t.Helper()
	baza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), cvor+".db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	rec := ledger.New(baza, cvor)
	ocitanja := repository.NewReadingRepository(baza, rec)
	return racunalo{
		&preuzimanjeUBazu{
			baza:     baza,
			ocitanja: ocitanja,
			u:        NoviUvoznik(repository.NewJavniSpremiste(baza, ocitanja), nil),
			st:       st,
		},
		rec,
	}
}

// imaPreuzetoU javlja postoji li u bazi preuzeto očitanje u satu h i njegov
// vodostaj (nil kad očitanja ili vodostaja nema).
func (p *preuzimanjeUBazu) preuzetoIliNil(t *testing.T, h int) *models.Reading {
	t.Helper()
	var id string
	err := p.baza.QueryRow(`SELECT id FROM readings WHERE station_id = ? AND source = ? AND measured_at = ?`,
		p.st.ID.String(), models.ReadingSourceImport, uSat(0, h)).Scan(&id)
	if err != nil {
		return nil
	}
	rd, err := p.ocitanja.Get(context.Background(), uuid.MustParse(id))
	if err != nil {
		t.Fatal(err)
	}
	return rd
}

// dodajKisu dodaje kišu preuzetom očitanju u satu h izravno prije razmjene,
// da ga uklanjanje kvara ili ispravak isprazni umjesto da obriše cijeli redak.
func dodajKisu(t *testing.T, a racunalo, h int, mm float64) {
	t.Helper()
	rd := a.preuzetoU(t, h)
	rd.RainMm = &mm
	if err := a.ocitanja.Update(context.Background(), rd); err != nil {
		t.Fatal(err)
	}
}

// provjeriOznakeVremena provjerava da nijedna verzija koju je čvor upisao
// poslije pocetak nema oznaku vremena raniju od stvarnog vremena upisa.
func provjeriOznakeVremena(t *testing.T, r racunalo, od time.Time) {
	t.Helper()
	granica := od.Add(-time.Second)
	rows, err := r.baza.Query(`SELECT version_id, entity FROM record_versions WHERE node_id = ?`, r.knjiga.Cvor())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var vid, ent string
		if err := rows.Scan(&vid, &ent); err != nil {
			t.Fatal(err)
		}
		kad, ok := ledger.VrijemeOznake(vid)
		if !ok {
			t.Fatalf("nevaljana oznaka %q (%s)", vid, ent)
		}
		if kad.Before(granica) {
			t.Errorf("čvor %s: verzija %s (%s) ima raniju oznaku vremena %v od stvarne %v", r.knjiga.Cvor(), vid, ent, kad, od)
		}
	}
}

// Dva računala: na prvom osoba obriše ili isprazni preuzeto očitanje (kroz
// brisanje, ispravak preuzetih, uklanjanje kvarova ili obrazac), a drugo ga
// prije razmjene automatski ispravi po ručnom očitanju (i kad postavlja i kad
// skida ispravak). Poslije razmjene, u oba redoslijeda i bez naknadnog
// preuzimanja, očitanje ostaje obrisano ili ispražnjeno na oba računala, a ni
// sljedeći krug preuzimanja ga ne vraća.
func TestObrisanoNeVracaAutomatskiIspravakDvaRacunala(t *testing.T) {
	const krug, sat = 60, 50
	const uredjaj = 355
	ctx := context.Background()

	for _, s := range []struct {
		ime     string
		pomak   int
		rucna   map[int]int
		sKisom  bool
		radnja  func(*testing.T, racunalo)
		obrisan bool // true: redak nestaje; false: redak ostaje s level_cm == nil i kišom
	}{
		{
			ime:     "brisanje, program dodaje ispravak",
			obrisan: true,
			radnja: func(t *testing.T, a racunalo) {
				if err := a.ocitanja.ObrisiKao(ctx, a.preuzetoU(t, sat).ID, "operater-1"); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			ime:     "brisanje, program skida ispravak",
			pomak:   -20,
			rucna:   map[int]int{36: uredjaj},
			obrisan: true,
			radnja: func(t *testing.T, a racunalo) {
				if err := a.ocitanja.Delete(ctx, a.preuzetoU(t, sat).ID); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			ime:     "ispravak preuzetih briše redak",
			obrisan: true,
			radnja: func(t *testing.T, a racunalo) {
				rd := a.preuzetoU(t, sat)
				isp := repository.IspravakOcitanja{Radnja: repository.RadnjaUkloni, Uvjet: repository.UvjetSve}
				stavke := []repository.StavkaIspravka{{ID: rd.ID.String(), Letva: a.st.Code, Kad: rd.MeasuredAt, Stara: float64(*rd.LevelCm)}}
				if err := a.ocitanja.IspraviPreuzeta(ctx, isp, stavke, "p-ukloni", time.Now()); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			ime:    "ispravak preuzetih prazni vodostaj uz kišu",
			sKisom: true,
			radnja: func(t *testing.T, a racunalo) {
				rd := a.preuzetoU(t, sat)
				isp := repository.IspravakOcitanja{Radnja: repository.RadnjaUkloni, Uvjet: repository.UvjetSve}
				stavke := []repository.StavkaIspravka{{ID: rd.ID.String(), Letva: a.st.Code, Kad: rd.MeasuredAt, Stara: float64(*rd.LevelCm)}}
				if err := a.ocitanja.IspraviPreuzeta(ctx, isp, stavke, "p-prazni", time.Now()); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			ime:     "uklanjanje kvarova briše redak",
			obrisan: true,
			radnja: func(t *testing.T, a racunalo) {
				kad := uSat(0, sat)
				pravila := []repository.PraviloKvara{{Letva: a.st.Code, Od: kad, Do: kad}}
				if _, err := a.ocitanja.UkloniKvarove(ctx, pravila, []string{probnoPodrijetlo}, kad.AddDate(0, 0, 5), true); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			ime:    "uklanjanje kvarova prazni vodostaj uz kišu",
			sKisom: true,
			radnja: func(t *testing.T, a racunalo) {
				kad := uSat(0, sat)
				pravila := []repository.PraviloKvara{{Letva: a.st.Code, Od: kad, Do: kad}}
				if _, err := a.ocitanja.UkloniKvarove(ctx, pravila, []string{probnoPodrijetlo}, kad.AddDate(0, 0, 5), true); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			ime:    "uklanjanje kvarova prazni vodostaj, program skida ispravak",
			pomak:  -20,
			rucna:  map[int]int{36: uredjaj},
			sKisom: true,
			radnja: func(t *testing.T, a racunalo) {
				kad := uSat(0, sat)
				pravila := []repository.PraviloKvara{{Letva: a.st.Code, Od: kad, Do: kad}}
				if _, err := a.ocitanja.UkloniKvarove(ctx, pravila, []string{probnoPodrijetlo}, kad.AddDate(0, 0, 5), true); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			ime:    "obrazac prazni vodostaj",
			sKisom: true,
			radnja: func(t *testing.T, a racunalo) {
				isprazni(t, a.preuzimanjeUBazu, sat)
			},
		},
	} {
		for _, prviSalje := range []bool{true, false} {
			red := "a->b"
			if !prviSalje {
				red = "b->a"
			}
			t.Run(s.ime+" "+red, func(t *testing.T) {
				pocetak := time.Now()
				a := racunalo{novoPreuzimanjeUBazu(t), nil}
				a.knjiga = ledger.New(a.baza, "cvor-p")
				a.upisiUredjaj(t, 0, krug, stalno(uredjaj), stalno(s.pomak))
				if s.sKisom {
					dodajKisu(t, a, sat, 4.5)
				}
				b := racunaloSImenom(t, a.st, "cvor-b")
				a.posalji(t, b)

				// A briše ili prazni; B za to još ne zna i pokreće automatski ispravak.
				s.radnja(t, a)
				time.Sleep(2 * time.Millisecond)
				rucna := s.rucna
				if rucna == nil {
					rucna = map[int]int{12: 312, 36: 313}
				}
				for h, cm := range rucna {
					b.upisiRucno(t, h, cm)
				}
				b.ispravakNovih(t, krug, uredjaj)

				prvi, drugi := a, b
				if !prviSalje {
					prvi, drugi = b, a
				}
				prvi.posalji(t, drugi)
				drugi.posalji(t, prvi)

				provjeri := func(trenutak string) {
					t.Helper()
					for ime, r := range map[string]racunalo{"a": a, "b": b} {
						rd := r.preuzetoIliNil(t, sat)
						if s.obrisan {
							if rd != nil {
								t.Errorf("%s, računalo %s: obrisano očitanje se vratilo (%s cm)", trenutak, ime, broj(rd.LevelCm))
							}
							continue
						}
						if rd == nil {
							t.Fatalf("%s, računalo %s: ispražnjeno očitanje je nestalo", trenutak, ime)
						}
						if rd.LevelCm != nil || rd.SirovoCm != nil {
							t.Errorf("%s, računalo %s: ispražnjeni vodostaj se vratio (%s / %s)", trenutak, ime, broj(rd.LevelCm), broj(rd.SirovoCm))
						}
						if rd.RainMm == nil || *rd.RainMm != 4.5 {
							t.Errorf("%s, računalo %s: kiša je izgubljena (%v)", trenutak, ime, rd.RainMm)
						}
					}
				}

				provjeri("odmah nakon razmjene")

				// Idući krug preuzimanja (s izvorom koji još nudi obrisani sat) ne smije ga vratiti.
				izvor := izvorRedaka{
					naziv: probnoPodrijetlo,
					redci: []Redak{
						{Kad: uSat(0, sat), LevelCm: intPtr(uredjaj)},
						{Kad: uSat(0, krug), LevelCm: intPtr(uredjaj)},
					},
				}
				for _, r := range []racunalo{a, b} {
					r.u.Izvori = []Izvor{izvor}
					if st := r.u.Preuzmi(ctx, r.st); st.Greska != "" {
						t.Fatalf("preuzimanje: %+v", st)
					}
				}
				a.posalji(t, b)
				b.posalji(t, a)
				provjeri("nakon ponovnog preuzimanja")

				// Mirni krug ne proizvodi nove verzije.
				a.ispravakNovih(t, krug+1, uredjaj)
				b.ispravakNovih(t, krug+1, uredjaj)
				if n := a.posalji(t, b) + b.posalji(t, a); n != 0 {
					t.Errorf("mirni krug napravio je %d novih verzija", n)
				}
				provjeriOznakeVremena(t, a, pocetak)
				provjeriOznakeVremena(t, b, pocetak)
			})
		}
	}
}

// Tri računala: B ispravi očitanje prije nego što dozna za brisanje na A, pa
// to odmah pošalje na C (tako je C već primio ispravak od B i pomaknuo svoju
// granicu). Kad zatim A razmijeni s B, a B s C (i obratnim redoslijedima),
// brisanje i pražnjenje stižu na sva tri računala. Poslije brisanja novo ručno
// očitanje za isti sat i nova vrijednost koju osoba upiše ili vrati vrijede na
// sva tri računala.
func TestObrisanoNeVracaAutomatskiIspravakTriRacunala(t *testing.T) {
	const krug, satBrisan, satPraznjen, satVracen = 60, 50, 51, 52
	const uredjaj = 355
	ctx := context.Background()

	for _, red := range []string{"b->c, a<->b, b->c", "b->c, a->c, c->b, b->a"} {
		t.Run(red, func(t *testing.T) {
			pocetak := time.Now()
			a := racunalo{novoPreuzimanjeUBazu(t), nil}
			a.knjiga = ledger.New(a.baza, "cvor-a")
			a.upisiUredjaj(t, 0, krug, stalno(uredjaj), stalno(0))
			dodajKisu(t, a, satPraznjen, 6.2)

			b := racunaloSImenom(t, a.st, "cvor-b")
			c := racunaloSImenom(t, a.st, "cvor-c")
			a.posalji(t, b)
			b.posalji(t, c)

			// Na A: satBrisan obrisan, satPraznjen ispražnjen uklanjanjem kvarova, satVracen uklonjen ispravkom preuzetih.
			if err := a.ocitanja.ObrisiKao(ctx, a.preuzetoU(t, satBrisan).ID, "operater-a"); err != nil {
				t.Fatal(err)
			}
			kadPraz := uSat(0, satPraznjen)
			if _, err := a.ocitanja.UkloniKvarove(ctx, []repository.PraviloKvara{{Letva: a.st.Code, Od: kadPraz, Do: kadPraz}},
				[]string{probnoPodrijetlo}, kadPraz.AddDate(0, 0, 5), true); err != nil {
				t.Fatal(err)
			}
			rdVr := a.preuzetoU(t, satVracen)
			if err := a.ocitanja.IspraviPreuzeta(ctx,
				repository.IspravakOcitanja{Radnja: repository.RadnjaUkloni, Uvjet: repository.UvjetSve},
				[]repository.StavkaIspravka{{ID: rdVr.ID.String(), Letva: a.st.Code, Kad: rdVr.MeasuredAt, Stara: float64(*rdVr.LevelCm)}},
				"p-tri", time.Now()); err != nil {
				t.Fatal(err)
			}

			// B ne zna za A i automatski ispravlja sva tri sata, pa odmah šalje na C.
			time.Sleep(2 * time.Millisecond)
			b.upisiRucno(t, 12, 312)
			b.upisiRucno(t, 36, 313)
			b.ispravakNovih(t, krug, uredjaj)
			b.posalji(t, c)

			// C već ima ispravak od B; sada se uključuje A.
			if red == "b->c, a<->b, b->c" {
				a.posalji(t, b)
				b.posalji(t, a)
				b.posalji(t, c)
				c.posalji(t, b)
			} else {
				a.posalji(t, c)
				c.posalji(t, b)
				b.posalji(t, a)
				c.posalji(t, a)
			}

			svi := map[string]racunalo{"a": a, "b": b, "c": c}
			for ime, r := range svi {
				if rd := r.preuzetoIliNil(t, satBrisan); rd != nil {
					t.Errorf("računalo %s: obrisano očitanje se vratilo (%s cm)", ime, broj(rd.LevelCm))
				}
				if rd := r.preuzetoIliNil(t, satVracen); rd != nil {
					t.Errorf("računalo %s: uklonjeno očitanje se vratilo (%s cm)", ime, broj(rd.LevelCm))
				}
				rdP := r.preuzetoIliNil(t, satPraznjen)
				if rdP == nil || rdP.LevelCm != nil || rdP.SirovoCm != nil || rdP.RainMm == nil || *rdP.RainMm != 6.2 {
					t.Errorf("računalo %s: ispražnjeno očitanje: %+v", ime, rdP)
				}
			}

			// Novo ručno očitanje za obrisani sat na C uvijek vrijedi na sva tri računala.
			rucno := &models.Reading{
				StationID: a.st.ID.String(), MeasuredAt: uSat(0, satBrisan), LevelCm: intPtr(309),
				Source: models.ReadingSourceManual, Origin: models.ReadingOriginGoCOP, Observer: "Ana Anić",
			}
			if err := c.ocitanja.Create(ctx, rucno); err != nil {
				t.Fatalf("ručni upis za obrisani sat: %v", err)
			}

			// Nova vrijednost koju osoba upiše na ispražnjeno očitanje (i kad je jednaka vrijednosti uređaja!) vrijedi.
			rdP := c.preuzetoU(t, satPraznjen)
			rdP.LevelCm, rdP.SirovoCm = intPtr(uredjaj), nil
			if err := c.ocitanja.Update(ctx, rdP); err != nil {
				t.Fatalf("novi upis na ispražnjeno očitanje: %v", err)
			}

			// Vraćanje ispravka preuzetih na A vraća uklonjeno očitanje na sva tri računala.
			vratiAlatom(t, a.preuzimanjeUBazu, satVracen)

			razmijeniSve := func() int {
				return a.posalji(t, b) + b.posalji(t, c) + c.posalji(t, a) + a.posalji(t, c) + c.posalji(t, b) + b.posalji(t, a)
			}
			razmijeniSve()

			for ime, r := range svi {
				gotRucno, err := r.ocitanja.Get(ctx, rucno.ID)
				if err != nil || gotRucno == nil || gotRucno.LevelCm == nil || *gotRucno.LevelCm != 309 {
					t.Errorf("računalo %s: ručno očitanje za obrisani sat: %+v (%v)", ime, gotRucno, err)
				}
				if rd := r.preuzetoIliNil(t, satBrisan); rd != nil {
					t.Errorf("računalo %s: obrisano preuzeto očitanje se vratilo uz ručno", ime)
				}
				if rd := r.preuzetoIliNil(t, satPraznjen); rd == nil || rd.LevelCm == nil || *rd.LevelCm != uredjaj {
					t.Errorf("računalo %s: novo upisana vrijednost na ispražnjenom: %+v", ime, rd)
				}
				if rd := r.preuzetoIliNil(t, satVracen); rd == nil || rd.LevelCm == nil || *rd.LevelCm != uredjaj {
					t.Errorf("računalo %s: vraćeno očitanje: %+v", ime, rd)
				}
				provjeriOznakeVremena(t, r, pocetak)
			}
		})
	}
}
