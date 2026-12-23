package javnivodostaji

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Odakle plan kreće, bez baze: od prvog ručnog iza zadnjeg ručnog prije
// raspona, a kad je poništeno, od rupe pred njim. Vodostaji su izmišljeni.
func TestOdKadaIznova(t *testing.T) {
	ponisteno := func(dan int) models.UpisanoOcitanje {
		return models.UpisanoOcitanje{Kad: uSat(dan, 0), Rucno: true, Ponisteno: true}
	}
	ranije, uRasponu := rucno(2, 312), rucno(5, 313)
	upisana := []models.UpisanoOcitanje{ponisteno(1), ranije, preuzeto(3, 0, 355, 355), uRasponu, ponisteno(4)}
	rupa := []time.Time{uSat(3, 0), uSat(3, 1), uSat(3, 15), uSat(3, 16)}
	for _, s := range []struct {
		ime       string
		upisana   []models.UpisanoOcitanje
		ranija    []models.UpisanoOcitanje
		uredjaj   []time.Time
		od        time.Time
		ponisteno bool
	}{
		{"uz ranije ručno", upisana, []models.UpisanoOcitanje{ranije}, nil, uSat(4, 0), true},
		{"bez ranijeg", upisana, nil, nil, uSat(1, 0), true},
		{"bez ručnih", upisana[2:3], nil, rupa, time.Time{}, false},
		{"poništeno poslije rupe", upisana, []models.UpisanoOcitanje{ranije}, rupa, uSat(3, 1).Add(1), true},
		{"valjano poslije rupe", upisana[:4], []models.UpisanoOcitanje{ranije}, rupa, uSat(5, 0), false},
		{"poništeno i valjano u istom satu", append(upisana[:4:4], ponisteno(5)), []models.UpisanoOcitanje{ranije}, rupa, uSat(5, 0), false},
	} {
		if od, p := odKadaIznova(s.upisana, s.ranija, s.uredjaj); !od.Equal(s.od) || p != s.ponisteno {
			t.Errorf("%s: od %v (poništeno %v), želim %v", s.ime, od, p, s.od)
		}
	}
}

// satno preuzima letvu sat po sat, kao program: izvor drži zadnja dva dana,
// ispravak se računa, a upisuje se samo ono čega nema. uredjaj kaže što
// uređaj pokazuje u satu h i javlja li se. Uz dokaz se bilježi i preuzimanje,
// pa računalo zna koja je rupa bila ispad.
func (p *preuzimanjeUBazu) satno(t *testing.T, od, do int, dokaz bool, uredjaj func(h int) (int, bool)) {
	t.Helper()
	ctx, id := context.Background(), p.st.ID.String()
	for h := od; h <= do; h++ {
		var redci []Redak
		for i := max(0, h-48); i <= h; i++ {
			if cm, javlja := uredjaj(i); javlja {
				redci = append(redci, Redak{Kad: uSat(0, i), LevelCm: intPtr(cm)})
			}
		}
		if err := p.u.ispraviPoRucnom(ctx, p.st, probnoPodrijetlo, redci); err != nil {
			t.Fatal(err)
		}
		zadnje := redci[len(redci)-1]
		if dokaz {
			if err := p.u.Spremiste.ZabiljeziPreuzimanje(ctx, id, models.Preuzimanje{Kad: uSat(0, h).Add(4 * time.Minute), Zadnje: zadnje.Kad}); err != nil {
				t.Fatal(err)
			}
		}
		if zadnje.Kad.Equal(uSat(0, h)) {
			if _, err := p.u.Spremiste.Upisi(ctx, []models.Reading{Ocitanje(p.st, zadnje, probnoPodrijetlo)}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func (p *preuzimanjeUBazu) obrisiRucno(t *testing.T, h int) {
	t.Helper()
	var id string
	if err := p.baza.QueryRow(`SELECT id FROM readings WHERE source = ? AND measured_at = ?`, models.ReadingSourceManual, uSat(0, h)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := p.ocitanja.Delete(context.Background(), uuid.MustParse(id)); err != nil {
		t.Fatal(err)
	}
}

// Voda je cijelo vrijeme na 300, a uređaj pokazuje 60 previše i ispravak −60
// već vrijedi. Uređaj šuti od sata 20 do 32. Što god se poslije dogodi s
// ručnim očitanjima, novi i već upisani sati moraju biti 300, i to svaki sat
// sljedećih 13 dana, dok ispad i ručna redom izlaze iz raspona.
func TestIspravakPrijePonistenogRucnog(t *testing.T) {
	const voda, kraj = 300, 32 + 13*24
	for _, s := range []struct {
		ime      string
		poslije  int  // koliko uređaj pokazuje previše poslije ispada
		bezZnan  bool // računalo je za ispada bilo ugašeno
		zbivanja map[int]func(*testing.T, *preuzimanjeUBazu)
		od       int // od kojeg sata poslije ispada mora biti 300
	}{
		{ime: "krivo ručno pa obrisano", poslije: 60, zbivanja: map[int]func(*testing.T, *preuzimanjeUBazu){
			40: func(t *testing.T, p *preuzimanjeUBazu) { p.upisiRucno(t, 40, 220) },
			44: func(t *testing.T, p *preuzimanjeUBazu) { p.obrisiRucno(t, 40) },
		}, od: 32},
		{ime: "isto bez dokaza ispada", poslije: 60, bezZnan: true, zbivanja: map[int]func(*testing.T, *preuzimanjeUBazu){
			40: func(t *testing.T, p *preuzimanjeUBazu) {
				p.upisiRucno(t, 40, 220)
				// računalo koje za ispad zna ispravilo je i sate od ispada
				if _, err := p.baza.Exec(`UPDATE readings SET level_cm = 220 WHERE source = ? AND measured_at > ?`, models.ReadingSourceImport, uSat(0, 20)); err != nil {
					t.Fatal(err)
				}
			},
			44: func(t *testing.T, p *preuzimanjeUBazu) { p.obrisiRucno(t, 40) },
		}, od: 32},
		{ime: "ručno neposredno prije ispada", poslije: 60, zbivanja: map[int]func(*testing.T, *preuzimanjeUBazu){
			21: func(t *testing.T, p *preuzimanjeUBazu) { p.upisiRucno(t, 20, voda) },
			40: func(t *testing.T, p *preuzimanjeUBazu) { p.upisiRucno(t, 40, 220) },
			44: func(t *testing.T, p *preuzimanjeUBazu) { p.obrisiRucno(t, 40) },
		}, od: 32},
		{ime: "obrisano, a valjano ručno 11 dana poslije", poslije: 15, zbivanja: map[int]func(*testing.T, *preuzimanjeUBazu){
			40:  func(t *testing.T, p *preuzimanjeUBazu) { p.upisiRucno(t, 40, 90) },
			41:  func(t *testing.T, p *preuzimanjeUBazu) { p.obrisiRucno(t, 40) },
			300: func(t *testing.T, p *preuzimanjeUBazu) { p.upisiRucno(t, 300, voda) },
		}, od: 61}, // novi ispravak vrijedi najviše deset dana unatrag
	} {
		t.Run(s.ime, func(t *testing.T) {
			p := novoPreuzimanjeUBazu(t)
			p.upisiUredjaj(t, 0, 10, stalno(voda+60), stalno(-60))
			uredjaj := func(h int) (int, bool) {
				if h <= 20 {
					return voda + 60, true
				}
				return voda + s.poslije, h >= 32
			}
			sat := 10
			for h := range kraj {
				if zbivanje := s.zbivanja[h]; zbivanje != nil {
					p.satno(t, sat, h, !s.bezZnan, uredjaj)
					sat = h + 1
					zbivanje(t, p)
				}
			}
			for ; sat <= kraj; sat++ {
				p.satno(t, sat, sat, !s.bezZnan, uredjaj)
				if n := p.broj(t, `SELECT count(*) FROM readings WHERE source = ? AND level_cm <> ? AND measured_at >= ?`,
					models.ReadingSourceImport, voda, uSat(0, s.od)); n > 0 {
					t.Fatalf("u satu %d krivo je %d očitanja", sat, n)
				}
			}
		})
	}
}

// Ispravak potvrdi ručno koje je upisano tek kad je kvar već označen, pa
// očitanja iz kvara ostanu bez ispravka. Očitanja poslije kvara ne smiju ga
// izgubiti kad to ručno izađe iz raspona.
func TestIspravakPotvrdjenPredKvarom(t *testing.T) {
	const voda = 300
	p := novoPreuzimanjeUBazu(t)
	uredjaj := func(int) (int, bool) { return voda + 60, true }
	p.upisiUredjaj(t, 0, 160, stalno(voda+60), stalno(0))
	p.upisiRucno(t, 6, voda)
	do := uSat(0, 155)
	if err := repository.NewKvarUredjajaRepository(p.baza, ledger.New(p.baza, "cvor-p")).Oznaci(context.Background(),
		&models.KvarUredjaja{Letva: p.st.Code, Od: uSat(0, 31), Do: &do, Oznacio: "Probni Dežurni"}, do); err != nil {
		t.Fatal(err)
	}
	p.upisiRucno(t, 75, 170) // u kvaru
	p.upisiRucno(t, 30, voda)
	for h := 160; h < 30+14*24; h++ {
		p.satno(t, h, h, true, uredjaj)
		if n := p.broj(t, `SELECT count(*) FROM readings WHERE source = ? AND level_cm <> ? AND measured_at > ?`, models.ReadingSourceImport, voda, do); n > 0 {
			t.Fatalf("u satu %d poslije kvara krivo je %d očitanja", h, n)
		}
	}
}
