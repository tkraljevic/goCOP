package web

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/arhiva"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Presjek korita ispod grafa letve crta vodu iz zadnjeg dobrog očitanja,
// istim pravilom kojim vrh stranice bira vrijednost izvan kvara
// (KvarLetve.Dobro). Letva, oznake i brojke su izmišljene.

// arhivaKoritaLetve je arhiva s jednim snimljenim presjekom za letvu:
// kota nule 100 m, dno 98,2 m (−180 cm), obale 102,5 i 102,8 m.
func arhivaKoritaLetve(t *testing.T, letva string) *repository.ArhivaRepository {
	t.Helper()
	put := filepath.Join(t.TempDir(), "arhiva.db")
	a, err := sql.Open("sqlite", put)
	if err != nil {
		t.Fatal(err)
	}
	if err := arhiva.PripremiPraznu(a); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO profili (id, letva, datum, vodostaj, kota_nule) VALUES (1, '` + letva + `', '2020-03-01', 120, 100.0)`,
		`INSERT INTO profil_tocke (profil, stacionaza, visina) VALUES (1, 0, 102.5), (1, 5, 99.0), (1, 10, 98.2), (1, 15, 99.1), (1, 20, 102.8)`,
	} {
		if _, err := a.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	a.Close()
	arh, err := repository.OpenArhiva(put)
	if err != nil || arh == nil {
		t.Fatalf("arhiva: %v", err)
	}
	t.Cleanup(func() { arh.Close() })
	return arh
}

var presjekKoritaRe = regexp.MustCompile(`(?s)<h2>Gdje je voda u koritu</h2>.*?</section>`)

// presjekLuke je dio stranice Primjerske Luke s presjekom korita; prazno
// kad presjeka nema.
func (p *postavaStadija) presjekLuke(t *testing.T) string {
	t.Helper()
	p.h.SetArhiva(func() *repository.ArhivaRepository { return arhivaKoritaLetve(t, p.luka.Code) })
	return presjekKoritaRe.FindString(zoviKao(t, p.mux, "/readings/station/"+p.luka.ID.String()))
}

// vodaPo provjerava da je voda ucrtana po vodostaju cm i da ispod presjeka
// to i piše.
func vodaPo(t *testing.T, presjek string, cm string) {
	t.Helper()
	if !strings.Contains(presjek, "voda ucrtana po "+cm+" cm, ") || !strings.Contains(presjek, `class="korito-voda"`) {
		t.Errorf("želim vodu po %s cm; presjek:\n%s", cm, presjek)
	}
	if strings.Contains(presjek, "voda nije ucrtana") {
		t.Errorf("uz ucrtanu vodu piše da nije ucrtana:\n%s", presjek)
	}
}

func TestKoritoVodaIzDobrogOcitanja(t *testing.T) {
	t.Run("bez kvara: zadnje očitanje", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		pr := p.presjekLuke(t)
		vodaPo(t, pr, "412")
		if strings.Contains(pr, "nije provjeren") {
			t.Errorf("bez kvara presjek ne govori o provjeri:\n%s", pr)
		}
	})
	t.Run("označen kvar: zadnje dobro prije oznake", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		p.oznaci(t)
		vodaPo(t, p.presjekLuke(t), "398")
	})
	t.Run("zatvorena oznaka prije zadnjeg: zadnje očitanje", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		do := p.sat.Add(-2 * time.Hour)
		k := &models.KvarUredjaja{Letva: p.luka.Code, Od: p.sat.Add(-3 * time.Hour), Do: &do, Oznacio: "Ana Anić", Razlog: "uređaj stoji"}
		if err := p.oznake.Oznaci(context.Background(), k, p.sad); err != nil {
			t.Fatal(err)
		}
		vodaPo(t, p.presjekLuke(t), "412")
	})
	t.Run("zatvorena oznaka preko zadnjeg: zadnje dobro", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		do := p.sat.Add(-30 * time.Minute)
		k := &models.KvarUredjaja{Letva: p.luka.Code, Od: p.sat.Add(-3 * time.Hour), Do: &do, Oznacio: "Ana Anić", Razlog: "uređaj stoji"}
		if err := p.oznake.Oznaci(context.Background(), k, p.sad); err != nil {
			t.Fatal(err)
		}
		vodaPo(t, p.presjekLuke(t), "398")
	})
	t.Run("ručno iza početka kvara vrijedi", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		p.oznaci(t)
		p.rucno(t)
		vodaPo(t, p.presjekLuke(t), "405")
	})
	t.Run("nijedno dobro: presjek bez vode i zašto", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		p.oznaciOd(t, p.sat.Add(-6*time.Hour))
		pr := p.presjekLuke(t)
		if pr == "" {
			t.Fatal("presjek korita je nestao; korito se vidi i bez vode")
		}
		if strings.Contains(pr, `class="korito-voda"`) || strings.Contains(pr, "voda ucrtana po") || strings.Contains(pr, "dubina nad dnom") {
			t.Errorf("voda uređaja u kvaru je ucrtana:\n%s", pr)
		}
		if !strings.Contains(pr, "voda nije ucrtana: mjerni uređaj je u kvaru, a dobrog očitanja u prikazanom razdoblju nema") {
			t.Errorf("ispod presjeka ne piše zašto nema vode:\n%s", pr)
		}
	})
	t.Run("nijedno dobro, kvar se ne da provjeriti", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		kv.greska = errors.New("baza je zaključana")
		p.oznaciOd(t, p.sat.Add(-6*time.Hour))
		pr := p.presjekLuke(t)
		if strings.Contains(pr, `class="korito-voda"`) ||
			!strings.Contains(pr, "voda nije ucrtana: mjerni uređaj je u kvaru, a dobrog očitanja u prikazanom razdoblju nema · kvar mjernog uređaja nije provjeren") {
			t.Errorf("presjek:\n%s", pr)
		}
	})
	t.Run("kvar se ne da provjeriti: voda ucrtana, uz nju to piše", func(t *testing.T) {
		kv := &kvaroviZadani{}
		p := novaPostavaStadija(t, kv)
		kv.greska = errors.New("baza je zaključana")
		pr := p.presjekLuke(t)
		vodaPo(t, pr, "412")
		if !strings.Contains(pr, " · kvar mjernog uređaja nije provjeren") {
			t.Errorf("ne piše da kvar nije provjeren:\n%s", pr)
		}
	})
	t.Run("letva bez ijednog očitanja", func(t *testing.T) {
		p := novaPostavaStadija(t, &kvaroviZadani{})
		if _, err := p.baza.Exec(`DELETE FROM readings WHERE station_id = ?`, p.luka.ID.String()); err != nil {
			t.Fatal(err)
		}
		if pr := p.presjekLuke(t); pr != "" {
			t.Errorf("letva bez očitanja ima presjek:\n%s", pr)
		}
	})
}

// Presjek bez postavljenih kvarova (poziv izravno, kao dosad) crta vodu
// po zadnjem očitanju, kao prije.
func TestKoritoBezProvjereKvaraKaoPrije(t *testing.T) {
	p := novaPostavaStadija(t, &kvaroviZadani{})
	p.h.SetArhiva(func() *repository.ArhivaRepository { return arhivaKoritaLetve(t, p.luka.Code) })
	sad := time.Now()
	prikazano := []models.Reading{
		{ID: uuid.New(), LevelCm: cmPtr(140), MeasuredAt: sad, Source: models.ReadingSourceImport},
		{ID: uuid.New(), LevelCm: cmPtr(130), MeasuredAt: sad.Add(-time.Hour), Source: models.ReadingSourceImport},
	}
	d := ReadingHistoryData{Station: p.luka}
	p.h.koritoUzGraf(context.Background(), &d, p.luka, prikazano)
	if d.Korito == nil || !d.Korito.ImaVode || !strings.HasPrefix(d.KoritoOpis, "140 cm, ") || d.KoritoBezVode != "" {
		t.Errorf("korito %+v, opis %q, bez vode %q", d.Korito != nil, d.KoritoOpis, d.KoritoBezVode)
	}
}
