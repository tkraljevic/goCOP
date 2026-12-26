package repository

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Letva i svi brojevi u ovim provjerama su izmišljeni.

// noviSatProbe je preuzeto očitanje letve s vodostajem 312, ispravljenim po
// ručnom, i 355 s uređaja, uz protok koji je program izračunao krivuljom.
func noviSatProbe(t *testing.T, c *cvorZaRazmjenu, letva string) satProbe {
	t.Helper()
	s := satProbe{c, NewReadingRepository(c.db, c.rec), letvaUPodrucju(t, c, letva), uuid.New()}
	q := 120.5
	if err := s.repo.Create(context.Background(), &models.Reading{ID: s.id, StationID: s.letva.ID.String(),
		MeasuredAt: time.Date(2026, 3, 2, 9, 0, 0, 0, models.Zagreb), LevelCm: cmProbe(312), SirovoCm: cmProbe(355),
		FlowM3s: &q, FlowMethod: models.FlowMethodKrivulja, Source: models.ReadingSourceImport, Origin: "hdv.voda.hr"}); err != nil {
		t.Fatal(err)
	}
	return s
}

// naLetvi izravno promijeni zapis, kao drugo računalo ili stariji program.
func (s satProbe) naLetvi(t *testing.T, upit string, args ...any) {
	t.Helper()
	if _, err := s.c.db.Exec(upit, args...); err != nil {
		t.Fatal(err)
	}
}

// vrijednosti su vodostaj, vrijednost uređaja i protok na očitanju.
func (s satProbe) vrijednosti(t *testing.T) string {
	t.Helper()
	var cm, sirovo, protok string
	if err := s.c.db.QueryRow(`SELECT COALESCE(level_cm, '-'), COALESCE(sirovo_cm, '-'), COALESCE(flow_m3s, '-') FROM readings WHERE id = ?`,
		s.id.String()).Scan(&cm, &sirovo, &protok); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%s/%s/%s", cm, sirovo, protok)
}

// Vodostaj koji je čovjek upisao vraća se kad ga program prepiše, zajedno s
// praznim, i bez protoka izračunatog iz prepisanog. Broj bez vrijednosti
// uređaja upisao je čovjek starijim programom, pa ostaje. Druge letve se ne
// diraju, a drugi put nema se što vratiti.
func TestPreuzimanjeVratiUpisano(t *testing.T) {
	ctx := context.Background()
	const prepisi = `UPDATE readings SET level_cm = ?, sirovo_cm = ?, flow_m3s = 99, flow_method = 'KRIVULJA' WHERE id = ?`
	for _, x := range []struct {
		ime        string
		upisano    *int
		cm, sirovo any // što je na očitanju poslije prepisa
		vraceno    int
		zelim      string
	}{
		{"ispravljen po ručnom", cmProbe(331), 312, 355, 1, "331/-/-"},
		{"vrijednost uređaja", cmProbe(331), 355, nil, 1, "331/-/-"},
		{"isti broj uz vrijednost uređaja", cmProbe(331), 331, 355, 1, "331/-/-"},
		{"čovjek je vodostaj maknuo", nil, 312, 355, 1, "-/-/-"},
		{"čovjek starijim programom", cmProbe(331), 333, nil, 0, "333/-/99"},
		{"nije prepisano", cmProbe(331), 331, nil, 0, "331/-/99"},
	} {
		c := noviCvorZaRazmjenu(t, "a")
		s, druga := noviSatProbe(t, c, "letva-upisano"), noviSatProbe(t, c, "letva-druga")
		for _, p := range []satProbe{s, druga} {
			rd := ocitanjeProbe(t, p.repo, p.id)
			rd.LevelCm, rd.SirovoCm = x.upisano, nil
			if err := p.repo.Update(ctx, rd); err != nil {
				t.Fatal(err)
			}
			p.naLetvi(t, prepisi, x.cm, x.sirovo, p.id.String())
		}
		prijeDruga := druga.vrijednosti(t)
		spremiste := NewJavniSpremiste(c.db, s.repo)
		for krug, zelim := range []int{x.vraceno, 0} {
			if n, err := spremiste.VratiUpisano(ctx, s.letva.ID.String()); err != nil || n != zelim {
				t.Errorf("%s, %d. put: vraćeno %d (%v), želim %d", x.ime, krug+1, n, err, zelim)
			}
			if got := s.vrijednosti(t); got != x.zelim {
				t.Errorf("%s, %d. put: vodostaj/uređaj/protok %s, želim %s", x.ime, krug+1, got, x.zelim)
			}
		}
		if got := druga.vrijednosti(t); got != prijeDruga {
			t.Errorf("%s: druga letva promijenjena s %s na %s", x.ime, prijeDruga, got)
		}
	}
}

// Između pregleda i vraćanja čovjek je upisao drugi broj: u transakciji se
// popis čita ponovno, pa njegov broj ostaje. Kad se popis tada ne da
// pročitati ili transakcija ne počne, javi se greška i ništa se ne mijenja.
func TestVracanjeUpisanogCitaPopisPonovno(t *testing.T) {
	ctx := context.Background()
	s := noviSatProbe(t, noviCvorZaRazmjenu(t, "a"), "letva-izmedju")
	letva := s.letva.ID.String()
	s.upisi(t, 331)
	s.naLetvi(t, `UPDATE readings SET level_cm = 312, sirovo_cm = 355`)
	s.upisi(t, 328)
	if n, err := s.repo.vratiPrepisana(ctx, letva); err != nil || n != 0 || s.stanje(t).cm != 328 {
		t.Errorf("poslije novog upisa: vraćeno %d (%v), vodostaj %d", n, err, s.stanje(t).cm)
	}
	s.naLetvi(t, `UPDATE readings SET level_cm = 312, sirovo_cm = 355`)
	s.naLetvi(t, `ALTER TABLE odbacena_ocitanja RENAME TO bez_tragova`)
	if n, err := s.repo.vratiPrepisana(ctx, letva); err == nil || n != 0 {
		t.Errorf("popis se ne da pročitati: vraćeno %d, greška %v", n, err)
	}
	s.naLetvi(t, `ALTER TABLE bez_tragova RENAME TO odbacena_ocitanja`)
	prekinut, prekini := context.WithCancel(ctx)
	prekini()
	if n, err := s.repo.vratiPrepisana(prekinut, letva); err == nil || n != 0 {
		t.Errorf("transakcija nije počela: vraćeno %d, greška %v", n, err)
	}
	if got := s.stanje(t); got.cm != 312 || got.sirovo != 355 {
		t.Errorf("poslije grešaka: %+v, želim nepromijenjeno", got)
	}
}

// Trag starijeg programa ne zna što je dao uređaj. Tada se vrati samo stari
// vodostaj, bez vrijednosti uređaja od poslije, a trag ostaje nevraćen, pa
// je očitanje i dalje čovjekovo. Drugi put se kaže da je već vraćeno. Kad trag
// zna vrijednost uređaja, isti vodostaj se ipak vraća, jer bi očitanje inače
// ostalo čovjekovo.
func TestVracanjeBezVrijednostiUredjaja(t *testing.T) {
	ctx := context.Background()
	kad := time.Date(2026, 3, 2, 9, 0, 0, 0, models.Zagreb)
	for _, x := range []struct {
		ime        string
		znaUredjaj bool
		zelim      stanjeSata
		opet       BrojVracanja
	}{
		{"trag bez vrijednosti uređaja", false, stanjeSata{312, -1, true, tragProbe{vrijednost: 312, sirovo: -1, ispravak: models.RucnaIzmjena}},
			BrojVracanja{Letva: "letva-stari-trag", VecVraceno: 1}},
		{"trag s vrijednošću uređaja", true, stanjeSata{312, 355, false, tragProbe{vrijednost: 312, sirovo: 355, ispravak: models.RucnaIzmjena, vraceno: true}},
			BrojVracanja{Letva: "letva-stari-trag", Vraca: 1}},
	} {
		s := noviSatProbe(t, noviCvorZaRazmjenu(t, "a"), "letva-stari-trag")
		s.upisi(t, 331)
		s.naLetvi(t, `UPDATE readings SET sirovo_cm = 340`)
		if !x.znaUredjaj {
			s.naLetvi(t, `UPDATE odbacena_ocitanja SET sirovo_cm = NULL`)
		}
		s.vrati(t)
		if got := s.stanje(t); got != x.zelim {
			t.Errorf("%s: %+v, želim %+v", x.ime, got, x.zelim)
		}
		s.naLetvi(t, `UPDATE odbacena_ocitanja SET vraceno = 0`)
		stavke, b, err := s.repo.PlanVracanja(ctx, []LetvaIspravka{{ID: s.letva.ID.String(), Sifra: s.letva.Code}}, kad, kad, false, "")
		if err != nil || len(b) != 1 || b[0] != x.opet || len(stavke) != x.opet.Vraca {
			t.Errorf("%s, isti vodostaj opet: stavki %d, %+v (%v), želim %+v", x.ime, len(stavke), b, err, x.opet)
		}
	}
}

// Kad se trag ne da pročitati, ne vrati se ni vodostaj: inače bi na očitanju
// bila stara vrijednost, a trag bi i dalje govorio da je izmijenjeno.
func TestVracanjeUzNecitljivTrag(t *testing.T) {
	ctx := context.Background()
	kad := time.Date(2026, 3, 2, 9, 0, 0, 0, models.Zagreb)
	s := noviSatProbe(t, noviCvorZaRazmjenu(t, "a"), "letva-necitljiva")
	s.upisi(t, 331)
	stavke, _, err := s.repo.PlanVracanja(ctx, []LetvaIspravka{{ID: s.letva.ID.String(), Sifra: s.letva.Code}}, kad, kad, false, "")
	if err != nil || len(stavke) != 1 {
		t.Fatalf("plan vraćanja: %+v %v", stavke, err)
	}
	s.naLetvi(t, `UPDATE record_versions SET payload = '[]' WHERE entity = ?`, EntityOdbacena)
	if err := s.repo.Vrati(ctx, stavke, time.Now()); err == nil {
		t.Error("greška nije javljena")
	}
	if got := s.stanje(t); got.cm != 331 || !got.covjekovo || got.trag.vraceno {
		t.Errorf("poslije greške: %+v, želim nepromijenjeno", got)
	}
}
