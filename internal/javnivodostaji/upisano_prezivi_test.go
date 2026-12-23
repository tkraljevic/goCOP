package javnivodostaji

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Vodostaj koji je čovjek upisao na jednom računalu, a drugo ga je prepisalo
// prije nego što je izmjenu primilo (Odluke (23. 12. 2026.): rukom upisan
// vodostaj program nikad ne mijenja). Letve i vodostaji su izmišljeni: uređaj
// stalno pokazuje 355, a ručna očitanja daju ispravak −42.

// isprazni briše vodostaj preuzetom očitanju, a ostavi temperaturu.
func isprazni(t *testing.T, p *preuzimanjeUBazu, h int) {
	t.Helper()
	temp, rd := 11.5, p.preuzetoU(t, h)
	rd.LevelCm, rd.SirovoCm, rd.TempC = nil, nil, &temp
	if err := p.ocitanja.Update(context.Background(), rd); err != nil {
		t.Fatal(err)
	}
}

// vratiAlatom vraća preuzeti vodostaj sata h.
func vratiAlatom(t *testing.T, p *preuzimanjeUBazu, h int) {
	t.Helper()
	ctx := context.Background()
	stavke, _, err := p.ocitanja.PlanVracanja(ctx, []repository.LetvaIspravka{{ID: p.st.ID.String(), Sifra: p.st.Code}}, uSat(0, h), uSat(0, h), false, "")
	if err != nil || len(stavke) != 1 {
		t.Fatalf("vraćanje: %+v %v", stavke, err)
	}
	if err := p.ocitanja.Vrati(ctx, stavke, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestUpisanoPreziviPrepisivanje(t *testing.T) {
	const krug, sat = 60, 50
	uredjaj := 355
	for _, s := range []struct {
		ime     string
		pomak   int         // ispravak s kojim su očitanja upisana
		rucna   map[int]int // na drugom računalu; bez njih dva koja daju −42
		covjek  func(*testing.T, *preuzimanjeUBazu)
		poslije func(*testing.T, *preuzimanjeUBazu) // što čovjek napravi na drugom računalu poslije kruga
		cm      *int                                // na satu na kraju; nil bez vodostaja
		sirovo  *int
	}{
		{ime: "obrascem", covjek: func(t *testing.T, p *preuzimanjeUBazu) { obrascem(t, p, sat, 320) }, cm: intPtr(320)},
		{ime: "alatom", covjek: func(t *testing.T, p *preuzimanjeUBazu) { alatom(t, p, sat, 320) }, cm: intPtr(320)},
		{ime: "drugi put na istom satu", covjek: func(t *testing.T, p *preuzimanjeUBazu) { obrascem(t, p, sat, 331); obrascem(t, p, sat, 320) }, cm: intPtr(320)},
		{ime: "vodostaj maknut", covjek: func(t *testing.T, p *preuzimanjeUBazu) { isprazni(t, p, sat) }},
		{ime: "upisana vrijednost uređaja", pomak: -20, covjek: func(t *testing.T, p *preuzimanjeUBazu) { obrascem(t, p, sat, uredjaj) }, cm: &uredjaj},
		{ime: "program skida ispravak", pomak: -20, rucna: map[int]int{36: 355}, covjek: func(t *testing.T, p *preuzimanjeUBazu) { obrascem(t, p, sat, 320) }, cm: intPtr(320)},
		{ime: "vraćeno", covjek: func(t *testing.T, p *preuzimanjeUBazu) { obrascem(t, p, sat, 320); vratiAlatom(t, p, sat) }, cm: intPtr(313), sirovo: &uredjaj},
		{ime: "drugi čovjek poslije upisao svoj broj", covjek: func(t *testing.T, p *preuzimanjeUBazu) { obrascem(t, p, sat, 320) },
			poslije: func(t *testing.T, p *preuzimanjeUBazu) { obrascem(t, p, sat, 317) }, cm: intPtr(317)},
	} {
		for _, prviSalje := range []bool{true, false} {
			t.Run(s.ime, func(t *testing.T) {
				a := racunalo{novoPreuzimanjeUBazu(t), nil}
				a.knjiga = ledger.New(a.baza, "cvor-p")
				a.upisiUredjaj(t, 0, krug, stalno(uredjaj), stalno(s.pomak))
				b := drugoRacunalo(t, a.st)
				a.posalji(t, b)

				s.covjek(t, a.preuzimanjeUBazu)
				if s.rucna == nil {
					s.rucna = map[int]int{12: 312, 36: 313}
				}
				for h, cm := range s.rucna {
					b.upisiRucno(t, h, cm)
				}
				b.ispravakNovih(t, krug, uredjaj)
				if s.poslije != nil {
					s.poslije(t, b.preuzimanjeUBazu)
				}
				prvi, drugi := a, b
				if !prviSalje {
					prvi, drugi = b, a
				}
				prvi.posalji(t, drugi)
				drugi.posalji(t, prvi)
				// oba računala preuzimaju; poslije prvog kruga miruje
				for range 2 {
					a.ispravakNovih(t, krug, uredjaj)
					b.ispravakNovih(t, krug, uredjaj)
					a.posalji(t, b)
					b.posalji(t, a)
				}
				a.ispravakNovih(t, krug, uredjaj)
				b.ispravakNovih(t, krug, uredjaj)
				if n := a.posalji(t, b) + b.posalji(t, a); n != 0 {
					t.Errorf("mirni krug napravio je %d verzija", n)
				}
				for ime, r := range map[string]racunalo{"a": a, "b": b} {
					rd := r.preuzetoU(t, sat)
					if !istiBrojProbe(rd.LevelCm, s.cm) || !istiBrojProbe(rd.SirovoCm, s.sirovo) {
						t.Errorf("računalo %s: vodostaj %s uz uređaj %s, želim %s uz %s", ime, broj(rd.LevelCm), broj(rd.SirovoCm), broj(s.cm), broj(s.sirovo))
					}
				}
			})
		}
	}
}

func istiBrojProbe(a, b *int) bool { return broj(a) == broj(b) }

func broj(v *int) string {
	if v == nil {
		return "nema"
	}
	return strconv.Itoa(*v)
}

// Stariji program trag ne gleda, pa čovjekov broj ispravi, a na zapisu o tragu
// polja koja ne zna ne smije obrisati. Računalo s novim programom vrati broj;
// onaj koji je čovjek poslije upisao u starijem programu ostaje.
func TestUpisanoPoslijeStarijegPrograma(t *testing.T) {
	const krug, sat = 60, 50
	ctx := context.Background()
	type stariTrag struct {
		ID          string    `json:"id"`
		Letva       string    `json:"letva"`
		Kad         time.Time `json:"kad"`
		Polje       string    `json:"polje"`
		Opis        string    `json:"opis"`
		Izvor       string    `json:"izvor"`
		Zabiljezeno time.Time `json:"zabiljezeno"`
	}
	for _, s := range []struct {
		ime                   string
		stariCm, stariUredjaj int // što stariji program ostavi; uređaj 0 kad ga nema
		zelim                 int
	}{
		{"ispravio čovjekov broj", 278, 320, 320},
		{"skinuo ispravak", 355, 0, 320},
		{"čovjek upisao drugi broj", 317, 0, 317},
	} {
		t.Run(s.ime, func(t *testing.T) {
			p := novoPreuzimanjeUBazu(t)
			p.upisiUredjaj(t, 0, krug, stalno(355), stalno(-42))
			p.upisiRucno(t, 36, 313)
			obrascem(t, p, sat, 320)
			knjiga := ledger.New(p.baza, "cvor-stari")
			var trag stariTrag
			var sadrzaj string
			if err := p.baza.QueryRow(`SELECT payload FROM record_versions WHERE entity = ?`, repository.EntityOdbacena).Scan(&sadrzaj); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(sadrzaj), &trag); err != nil {
				t.Fatal(err)
			}
			if _, err := knjiga.RecordIn(ctx, p.baza, "", repository.EntityOdbacena, trag.ID, trag); err != nil {
				t.Fatal(err)
			}
			if _, err := p.baza.Exec(`UPDATE readings SET level_cm = ?, sirovo_cm = NULLIF(?, 0) WHERE id = ?`,
				s.stariCm, s.stariUredjaj, p.preuzetoU(t, sat).ID.String()); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if got := p.ispravakNovih(t, krug, 355); got != -42 {
					t.Errorf("ispravak %d, želim -42", got)
				}
			}
			if rd := p.preuzetoU(t, sat); *rd.LevelCm != s.zelim || rd.SirovoCm != nil {
				t.Errorf("vodostaj %d (uređaj %s), želim %d", *rd.LevelCm, broj(rd.SirovoCm), s.zelim)
			}
			if got := p.ispravciOsim(t, 37, krug, sat); !slices.Equal(got, []int{-42}) {
				t.Errorf("susjedni sati: %v", got)
			}
		})
	}
}

// Kad se čovjekovi brojevi ne daju provjeriti, preuzimanje stane prije
// računa, a u dnevnik ide samo ono što je vraćeno.
func TestVracanjeUpisanogSGreskom(t *testing.T) {
	st := models.Station{ID: uuid.New(), Name: "Jezero", Code: "jezero"}
	sp := &probnoSpremiste{greskaVrati: errors.New("baza se ne da čitati")}
	var dnevnik []string
	u := NoviUvoznik(sp, func(f string, _ ...any) { dnevnik = append(dnevnik, f) })
	if err := u.ispraviPoRucnom(context.Background(), &st, probnoPodrijetlo, satniRedci(1, 6, 355)); !errors.Is(err, sp.greskaVrati) {
		t.Errorf("greška %v", err)
	}
	if len(dnevnik) != 0 {
		t.Errorf("dnevnik: %v", dnevnik)
	}
}
