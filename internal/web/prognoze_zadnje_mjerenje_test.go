package web

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Uz zadnje mjerenje piše da kasnije vrijednosti mjernog uređaja nisu uzete
// samo kad poslije njega postoji očitanje koje je sito izbacilo, a ne kad
// izdanje ima napomenu o skoku ni kad je izbačeno samo ranije očitanje (skok
// u 5 h). Kad mjerenja nema, nego samo takva
// očitanja, piše da je uređaj u kvaru. Brojevi su izmišljeni.
func TestZadnjeMjerenjeUzIzbacenoOcitanje(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(12 * time.Hour)
	rijeka := func() *rijekaSKvarom {
		r := novaRijekaSKvarom(t)
		r.satno("srednja", dan.Add(-70*time.Hour), dan.Add(11*time.Hour), func(kad time.Time) int {
			if kad.Equal(dan.Add(5 * time.Hour)) {
				return 1400
			}
			return 120
		})
		r.satno("gornja", dan.Add(-70*time.Hour), dan.Add(13*time.Hour), mirno(60))
		r.upisi("srednja", izdano, 1400, models.ReadingSourceImport)
		return r
	}
	skok := prognoza.Upozorenje{Vrsta: prognoza.VrstaSkok, Letva: "srednja"}
	tudji := prognoza.Upozorenje{Vrsta: prognoza.VrstaSkok, Letva: "gornja"}
	r := rijeka()
	zadnje := func(izdano time.Time, u prognoza.Upozorenje) string {
		opisane := []LetvaPrognoze{{Kod: "srednja"}}
		r.h.zadnjaMjerenjaOdvojenih(context.Background(), opisane, []PregledLetve{{Letva: "srednja", Odvojena: true}},
			r.postaje, izdano, []prognoza.Upozorenje{u})
		return opisane[0].ZadnjeMjerenje
	}
	for _, s := range []struct {
		opis   string
		izdano time.Time
		u      prognoza.Upozorenje
		zelim  string
	}{
		{"skok poslije mjerenja, uz napomenu", izdano, skok, ". Kasnije vrijednosti mjernog uređaja nisu uzete, vidi napomene."},
		{"skok poslije mjerenja, bez napomene", izdano, tudji, ". Kasnije vrijednosti mjernog uređaja nisu uzete."},
		{"napomena, a poslije mjerenja nema ničega", izdano.Add(-time.Hour), skok, " u 11 h"},
	} {
		if z := zadnje(s.izdano, s.u); !strings.HasPrefix(z, "Zadnje mjerenje: 120 cm") || !strings.HasSuffix(z, s.zelim) {
			t.Errorf("%s: %q, želim kraj %q", s.opis, z, s.zelim)
		}
	}

	r = rijeka()
	if _, err := r.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', 'srednja', ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, dan.Add(-80*time.Hour), dan, dan); err != nil {
		t.Fatal(err)
	}
	if z := zadnje(izdano, tudji); z != "Mjerni uređaj je u kvaru, mjerenja nema." {
		t.Errorf("sve pod oznakom kvara: %q", z)
	}
}

// Letva izvan prognoze mora razlikovati čekanje ručnog očitanja, prepoznat
// kvar, ručnu oznaku i neprovjeren kvar, istim riječima kao kartica letve s
// prognozom. Brojevi su izmišljeni.
func TestZadnjeMjerenjeRazlikujeCekanjeIKvarove(t *testing.T) {
	izmisljeniSusjedi(t)
	dan := time.Date(2026, 10, 12, 0, 0, 0, 0, models.Zagreb)
	izdano := dan.Add(12 * time.Hour)
	zadnje := func(r *rijekaSKvarom) string {
		opisane := []LetvaPrognoze{{Kod: "srednja"}}
		r.h.zadnjaMjerenjaOdvojenih(context.Background(), opisane, []PregledLetve{{Letva: "srednja", Odvojena: true}},
			r.postaje, izdano, nil)
		return opisane[0].ZadnjeMjerenje
	}

	// 1. Čekanje ručnog očitanja poslije prihvaćenog ručnog očitanja u prozoru
	// (uređaj daje 120 cm, ručno očitanje je 400 cm -> kasniji sati uređaja
	// čekaju novo ručno očitanje, ne smije pisati da je uređaj u kvaru).
	cm := 400
	rCekaPoslije := novaRijekaSKvarom(t)
	rCekaPoslije.satno("srednja", izdano.Add(-48*time.Hour), izdano, mirno(120))
	if err := rCekaPoslije.ocitanja.Create(context.Background(), &models.Reading{
		StationID: rCekaPoslije.postaje["srednja"].ID.String(), MeasuredAt: izdano.Add(-30 * time.Hour),
		LevelCm: &cm, Source: models.ReadingSourceManual,
		Quality: models.PouzdaneKvalitete[0], VrstaBiljeske: models.PouzdaneVrsteRucnog[0],
	}); err != nil {
		t.Fatal(err)
	}
	rCekaPoslije.sito.SCekanjemRucnog(func(ctx context.Context, letva string) (models.CekanjeRucnog, error) {
		return rCekaPoslije.ocitanja.CekanjeRucnog(ctx, letva, izdano)
	})
	if z := zadnje(rCekaPoslije); !strings.HasPrefix(z, "Zadnje mjerenje: 400 cm") || !strings.HasSuffix(z, ". Kasnije vrijednosti mjernog uređaja čekaju ručno očitanje.") {
		t.Errorf("čekanje poslije mjerenja: %q", z)
	}
	if z := opisUzKvar("", BezMjerenjaCekaRucno, false); z != "Vrijednosti mjernog uređaja čekaju ručno očitanje, mjerenja nema." {
		t.Errorf("opisUzKvar bez opisa za čekanje ručnog: %q", z)
	}

	// 2. Prepoznat kvar: iznad gornje granice (izbačeno bez mjerenja) i
	// nepotvrđen plato bez susjeda (p.UKvaru, ali nije p.Izbaceno).
	rKvar := novaRijekaSKvarom(t)
	rKvar.sito.SGranicom(func(context.Context, string) (models.GranicaLetve, bool) {
		return models.GranicaLetve{Cm: 500}, true
	})
	rKvar.satno("srednja", izdano.Add(-12*time.Hour), izdano, mirno(900))
	if z := zadnje(rKvar); z != "Mjerni uređaj je u kvaru, mjerenja nema." {
		t.Errorf("prepoznat kvar iznad granice: %q", z)
	}
	_, pKvar, err := rKvar.h.ocitanjaISito(context.Background(), rKvar.postaje["srednja"], izdano.Add(-prognoza.Unatrag), izdano)
	if err != nil || pKvar == nil || !pKvar.Izbaceno(izdano) {
		t.Fatalf("očekujem izbačen sat u pKvar: err=%v p=%v", err, pKvar)
	}

	rPlato := novaRijekaSKvarom(t)
	rPlato.satno("srednja", izdano.Add(-71*time.Hour), izdano, uKvaru(izdano.Add(-13*time.Hour), izdano))
	if z := zadnje(rPlato); !strings.HasPrefix(z, "Zadnje mjerenje: 120 cm") || !strings.HasSuffix(z, ". Kasnije vrijednosti mjernog uređaja nisu uzete.") {
		t.Errorf("nepotvrđen prepoznat kvar (plato): %q", z)
	}

	// 3. Neprovjeren kvar (sito se ne da pročitati, te greška provjere čekanja ručnog).
	rNeprov := novaRijekaSKvarom(t)
	rNeprov.satno("srednja", izdano.Add(-12*time.Hour), izdano, mirno(120))
	rNeprov.h.SetSito(func() SitoOcitanja { return pokvarenoSito{} })
	if z := zadnje(rNeprov); z != ZadnjeNeProvjereno {
		t.Errorf("neprovjeren kvar: %q", z)
	}
	if z := opisUzKvar("", BezMjerenjaNeProvjereno, false); z != "Mjerenja se sad ne daju provjeriti." {
		t.Errorf("opisUzKvar bez opisa za neprovjeren kvar: %q", z)
	}
	if z := opisUzKvar("Zadnje mjerenje: 100 cm, 12. 10. u 8 h", BezMjerenjaNeProvjereno, false); !strings.HasSuffix(z, "sad se ne daju provjeriti.") {
		t.Errorf("opisUzKvar s opisom za neprovjeren kvar: %q", z)
	}
	if zadnjeIzbacenoPoslije(nil, nil, nil) != nil {
		t.Error("zadnjeIzbacenoPoslije s nil sitom mora vratiti nil")
	}
	// Greška čitanja čekanja ručnog u razlogIzbacenog vraća BezMjerenjaNeProvjereno i zapisuje u dnevnik.
	rZat := novaRijekaSKvarom(t)
	st := rZat.postaje["srednja"]
	rZat.baza.Close()
	dnevnik := hvatajDnevnik(t)
	if got := rZat.h.razlogIzbacenog(context.Background(), st, models.Reading{MeasuredAt: izdano}, *pKvar, izdano); got != BezMjerenjaNeProvjereno {
		t.Errorf("razlogIzbacenog na zatvorenoj bazi: %q", got)
	}
	if !strings.Contains(dnevnik.String(), "čekanje ručnog se ne da pročitati") {
		t.Errorf("greška čekanja nije u dnevniku: %q", dnevnik.String())
	}
}

// Natpis uz zadnje mjerenje (npr. „… vidi napomene.”) u predlošku ima svoju
// klasu, a u style.css ta klasa dopušta prijelom i ograničava širinu (i na
// mobitelu), da na uskom zaslonu ne stisne ime letve.
func TestZadnjeMjerenjePrijelomUStilu(t *testing.T) {
	predlozak, err := os.ReadFile("../../web/templates/prognoze.html")
	if err != nil {
		t.Fatal(err)
	}
	const ocekivano = `{{if .ZadnjeMjerenje}}<div class="prog-druga prog-zadnje">{{.ZadnjeMjerenje}}</div>{{end}}`
	if !strings.Contains(string(predlozak), ocekivano) {
		t.Errorf("predložak nema očekivani redak s vlastitom klasom za ZadnjeMjerenje: %s", ocekivano)
	}

	stilBytes, err := os.ReadFile("../../web/static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	stil := string(stilBytes)
	pravilo := regexp.MustCompile(`\.prog-sad\s*>\s*\.prog-zadnje[^{]*\{[^}]*\}`)
	podudaranja := pravilo.FindAllString(stil, -1)
	if len(podudaranja) < 2 {
		t.Fatalf("style.css treba osnovno i mobilno pravilo za .prog-sad > .prog-zadnje, nađeno %d: %v", len(podudaranja), podudaranja)
	}
	imaPrijelom, imaSirinu, imaMobSirinu := false, false, false
	for _, p := range podudaranja {
		if strings.Contains(p, "white-space: normal") {
			imaPrijelom = true
		}
		if strings.Contains(p, "max-width: 14rem") {
			imaSirinu = true
		}
		if strings.Contains(p, "max-width: 9.5rem") {
			imaMobSirinu = true
		}
	}
	if !imaPrijelom || !imaSirinu || !imaMobSirinu {
		t.Errorf("pravila za .prog-sad > .prog-zadnje nepotpuna (prijelom=%v, širina=%v, mobitel=%v): %v",
			imaPrijelom, imaSirinu, imaMobSirinu, podudaranja)
	}
}
