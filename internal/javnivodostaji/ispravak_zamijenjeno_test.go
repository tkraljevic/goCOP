package javnivodostaji

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Preuzeto očitanje kojem je vodostaj promijenio čovjek (Odluke (23. 12.
// 2026.)): program ga ne prepisuje, ne uzima ga kao vrijednost mjernog
// uređaja i po njemu ne zna koliki je ispravak. Letve i vodostaji u ovim
// testovima su izmišljeni: uređaj stalno pokazuje 355.

// preuzetoU je upisano očitanje uređaja u satu h.
func (p *preuzimanjeUBazu) preuzetoU(t *testing.T, h int) *models.Reading {
	t.Helper()
	var id string
	if err := p.baza.QueryRow(`SELECT id FROM readings WHERE station_id = ? AND source = ? AND measured_at = ?`,
		p.st.ID.String(), models.ReadingSourceImport, uSat(0, h)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	rd, err := p.ocitanja.Get(context.Background(), uuid.MustParse(id))
	if err != nil || rd == nil {
		t.Fatalf("očitanje uređaja u satu %d: %v", h, err)
	}
	return rd
}

// alatom i obrascem su dva načina na koja čovjek mijenja vodostaj preuzetog
// očitanja: ispravak preuzetih očitanja i izmjena očitanja.
func alatom(t *testing.T, p *preuzimanjeUBazu, h, cm int) {
	t.Helper()
	rd, nova := p.preuzetoU(t, h), float64(cm)
	if err := p.ocitanja.IspraviPreuzeta(context.Background(), repository.IspravakOcitanja{Radnja: repository.RadnjaZamijeni},
		[]repository.StavkaIspravka{{ID: rd.ID.String(), Letva: p.st.Code, Kad: rd.MeasuredAt, Stara: float64(*rd.LevelCm), Nova: &nova}},
		"proba", uSat(0, h+1)); err != nil {
		t.Fatal(err)
	}
}

func obrascem(t *testing.T, p *preuzimanjeUBazu, h, cm int) {
	t.Helper()
	rd := p.preuzetoU(t, h)
	rd.LevelCm, rd.SirovoCm = &cm, nil // obrazac vrijednost uređaja ne šalje
	if err := p.ocitanja.Update(context.Background(), rd); err != nil {
		t.Fatal(err)
	}
}

var nacinaZamjene = []struct {
	ime      string
	zamijeni func(*testing.T, *preuzimanjeUBazu, int, int)
}{{"alatom", alatom}, {"obrascem", obrascem}}

func TestZamijenjenoOcitanje(t *testing.T) {
	const krug, covjekov = 300, 320
	oznaciKvar := func(t *testing.T, p *preuzimanjeUBazu, od, do int) {
		kraj := uSat(0, do)
		if err := repository.NewKvarUredjajaRepository(p.baza, ledger.New(p.baza, "cvor-p")).Oznaci(context.Background(),
			&models.KvarUredjaja{Letva: p.st.Code, Od: uSat(0, od), Do: &kraj, Oznacio: "Probni Dežurni"}, uSat(0, krug)); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []struct {
		ime       string
		pomak     int // ispravak s kojim su očitanja upisana
		sat       int // kojem čovjek promijeni vodostaj
		prije     func(*testing.T, *preuzimanjeUBazu)
		rucna     map[int]int
		pomakNovi int
		okolo     []int // ispravci drugih očitanja od sata 280
	}{
		{ime: "ispravak nastaje poslije zamjene", sat: 290, rucna: map[int]int{260: 312, 280: 313}, pomakNovi: -42, okolo: []int{0, -42}},
		{ime: "ispravak se ukida", pomak: -43, sat: 290, rucna: map[int]int{280: 354}, pomakNovi: 0, okolo: []int{-43, 0}},
		{ime: "zamijenjeno prije raspona, a čita se od početka kvara", pomak: -43, sat: 55, rucna: map[int]int{45: 200},
			prije: func(t *testing.T, p *preuzimanjeUBazu) { oznaciKvar(t, p, 40, 50) }, pomakNovi: -43, okolo: []int{-43}},
		{ime: "zadnje preuzeto", pomak: -43, sat: krug - 1, pomakNovi: -43, okolo: []int{-43}},
		{ime: "ručno u istom satu", pomak: -43, sat: krug - 3, rucna: map[int]int{krug - 3: covjekov - 1}, pomakNovi: -36, okolo: []int{-43, -36}},
	} {
		for _, n := range nacinaZamjene {
			t.Run(s.ime+" "+n.ime, func(t *testing.T) {
				p := novoPreuzimanjeUBazu(t)
				p.upisiUredjaj(t, 0, krug, stalno(355), stalno(s.pomak))
				if s.prije != nil {
					s.prije(t, p)
				}
				n.zamijeni(t, p, s.sat, covjekov)
				for h, cm := range s.rucna {
					p.upisiRucno(t, h, cm)
				}
				for range 2 {
					if got := p.ispravakNovih(t, krug, 355); got != s.pomakNovi {
						t.Errorf("ispravak novih %d, želim %d", got, s.pomakNovi)
					}
				}
				if rd := p.preuzetoU(t, s.sat); *rd.LevelCm != covjekov || rd.SirovoCm != nil {
					t.Errorf("čovjekov vodostaj je sada %d (uređaj %v), želim %d", *rd.LevelCm, rd.SirovoCm, covjekov)
				}
				if got := p.ispravciOsim(t, 280, krug, s.sat); !slices.Equal(got, s.okolo) {
					t.Errorf("ispravci ostalih %v, želim %v", got, s.okolo)
				}
			})
		}
	}
}

// Kad je zamijenjeno jedino preuzeto očitanje neposredno prije raspona, koliki
// je ispravak zna se iz ranijega, i kad uređaj poslije njega dugo šuti.
func TestZamijenjenoPrijeRaspona(t *testing.T) {
	for _, n := range nacinaZamjene {
		p := novoPreuzimanjeUBazu(t)
		p.upisiUredjaj(t, 0, 100, stalno(355), stalno(-43))
		n.zamijeni(t, p, 99, 320)
		if got := p.ispravakNovih(t, 400, 355); got != -43 {
			t.Errorf("%s: ispravak %d, želim -43", n.ime, got)
		}
	}
}

// Stranica letve ispravak i vrijednost uređaja čita iz zadnjeg očitanja
// kojem vodostaj nije upisao čovjek.
func TestStanjeUzZamijenjeno(t *testing.T) {
	const krug = 60
	ctx := context.Background()
	for _, n := range nacinaZamjene {
		p := novoPreuzimanjeUBazu(t)
		p.upisiUredjaj(t, 0, krug, stalno(355), stalno(-43))
		n.zamijeni(t, p, 57, 300)
		n.zamijeni(t, p, krug-1, 300)
		p.upisiRucno(t, 57, 312)
		s, err := p.ocitanja.StanjeIspravka(ctx, p.st.ID.String(), uSat(0, krug))
		if err != nil || s.PomakCm != -43 || !s.ImaRucno || s.SirovoCm != 355 {
			t.Errorf("%s: ispravak %d, uz ručno %v uređaj %d (%v), želim -43 i 355", n.ime, s.PomakCm, s.ImaRucno, s.SirovoCm, err)
		}
		if svi, err := p.ocitanja.IspravciTelemetrije(ctx); err != nil || svi[p.st.ID.String()] != -43 {
			t.Errorf("%s: popis ispravaka %v %v", n.ime, svi, err)
		}
	}
}

// Sat kojem je vodostaj vraćen alatom opet je preuzet: dobije ispravak koji
// dobiju i susjedni, i to jednom, a ispravljen se vraća ispravljen.
func TestVracenoOpetDobivaIspravak(t *testing.T) {
	const krug, sat = 60, 50
	ctx := context.Background()
	for _, n := range nacinaZamjene {
		for _, pomak := range []int{0, -43} {
			p := novoPreuzimanjeUBazu(t)
			p.upisiUredjaj(t, 0, krug, stalno(355), stalno(pomak))
			n.zamijeni(t, p, sat, 320)
			letve := []repository.LetvaIspravka{{ID: p.st.ID.String(), Sifra: p.st.Code}}
			stavke, _, err := p.ocitanja.PlanVracanja(ctx, letve, uSat(0, sat), uSat(0, sat), false, "")
			if err != nil || len(stavke) != 1 {
				t.Fatalf("%s: vraćanje %+v %v", n.ime, stavke, err)
			}
			if err := p.ocitanja.Vrati(ctx, stavke, uSat(0, krug)); err != nil {
				t.Fatal(err)
			}
			if rd := p.preuzetoU(t, sat); *rd.LevelCm != 355+pomak || rd.IspravakPoRucnom(models.Umjerenje{}) != pomak {
				t.Errorf("%s: vraćeno %d s ispravkom %d, želim %d", n.ime, *rd.LevelCm, rd.IspravakPoRucnom(models.Umjerenje{}), pomak)
			}
			p.upisiRucno(t, 12, 312)
			p.upisiRucno(t, 36, 313)
			if got := p.ispravakNovih(t, krug, 355); got != -42 {
				t.Fatalf("%s: ispravak %d, želim -42", n.ime, got)
			}
			if got := p.ispravciPo(t, 37, krug); !slices.Equal(got, []int{-42}) {
				t.Errorf("%s: ispravci poslije vraćanja %v, želim samo -42", n.ime, got)
			}
			if stavke, b, err := p.ocitanja.PlanVracanja(ctx, letve, uSat(0, sat), uSat(0, sat), false, ""); err != nil || len(stavke) != 0 || b[0].VecVraceno != 1 {
				t.Errorf("%s: drugo vraćanje %+v %+v %v", n.ime, stavke, b, err)
			}
		}
	}
}
