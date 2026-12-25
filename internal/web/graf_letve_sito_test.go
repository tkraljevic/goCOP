package web

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
)

// letvaSKvarom je stranica letve nad probnom bazom, sa sitom kao na čvoru:
// voda stoji na 300 cm, a uređaj zadnjih šest sati javlja 690 cm.
type letvaSKvarom struct {
	t     *testing.T
	p     *postavaKvara
	st    *models.Station
	repo  *repository.KvarUredjajaRepository
	sad   time.Time
	ocit  *repository.ReadingRepository
	satOd time.Time // od kada uređaj krivo javlja
}

func novaLetvaSKvarom(t *testing.T) *letvaSKvarom {
	t.Helper()
	p, st, repo := postavaOznake(t, &kvaroviSPamcenjem{})
	p.mux.HandleFunc("GET /readings/station/{id}/graf", p.h.ShowGraf)
	sito := prognoza.NovoSito(p.baza, nil, plato.Novi(p.baza, nil, nil, nil))
	p.h.SetSitoGrafa(func() SitoOcitanja { return sito })
	sad := time.Now().UTC().Truncate(time.Hour)
	prog := nizPrognoze(sad.Add(-6*time.Hour), 144)
	for i := range prog.Tocke {
		prog.Tocke[i].Vrijednost, prog.Tocke[i].Dolje, prog.Tocke[i].Gore = 300, 295, 305
	}
	p.h.SetPrikazPrognoze(func(context.Context, string, string) *PrognozaNiza { return prog })
	l := &letvaSKvarom{t: t, p: p, st: st, repo: repo, sad: sad, satOd: sad.Add(-5 * time.Hour),
		ocit: repository.NewReadingRepository(p.baza, p.rec)}
	for kad := sad.Add(-100 * time.Hour); !kad.After(sad); kad = kad.Add(time.Hour) {
		cm := 300
		if !kad.Before(l.satOd) {
			cm = 690
		}
		l.upisi(kad, cm, models.ReadingSourceImport)
	}
	return l
}

func (l *letvaSKvarom) upisi(kad time.Time, cm int, izvor string) {
	l.t.Helper()
	if err := l.ocit.Create(context.Background(), &models.Reading{ID: uuid.New(), StationID: l.st.ID.String(),
		MeasuredAt: kad, LevelCm: &cm, Source: izvor}); err != nil {
		l.t.Fatal(err)
	}
}

func (l *letvaSKvarom) oznaci() {
	l.t.Helper()
	k := models.KvarUredjaja{Letva: l.st.Code, Od: l.satOd, Oznacio: "Ana Anić", Razlog: "krivo javlja"}
	if err := l.repo.Oznaci(context.Background(), &k, time.Now()); err != nil {
		l.t.Fatal(err)
	}
}

// grafovi su stranica letve i izvadak za Prognoze.
func (l *letvaSKvarom) grafovi() map[string]string {
	l.t.Helper()
	out := map[string]string{}
	for _, put := range []string{"", "/graf"} {
		w := kaoKorisnik(l.p.mux, http.MethodGet, "/readings/station/"+l.st.ID.String()+put, nil, true)
		if w.Code != http.StatusOK {
			l.t.Fatalf("%q: odgovor %d", put, w.Code)
		}
		_, graf, _ := strings.Cut(w.Body.String(), `aria-label="Razdoblje grafa"`)
		graf, _, _ = strings.Cut(graf, "</section>")
		out[put] = graf
	}
	return out
}

// Uređaj označen kvarom javlja 690 cm: na grafu toga nema ni na crti, ni u
// „sada”, ni na osi, a ispod grafa piše koliko je očitanja izostavljeno.
func TestKvarUredjajaNijeNaGrafu(t *testing.T) {
	l := novaLetvaSKvarom(t)
	l.oznaci()
	for put, graf := range l.grafovi() {
		if n := natpisiZadnjeg(graf); len(n) != 4 || n[1] != "300" || n[3] != "300" || n[0] == "sada" {
			t.Errorf("%q: uz zadnje mjerenje piše %q, treba 300 od prije šest sati", put, n)
		}
		if strings.Contains(graf, "690 cm") || strings.Contains(graf, `dominant-baseline="middle">400<`) {
			t.Errorf("%q: vrijednost iz kvara je na crti ili je razvukla os", put)
		}
		if !strings.Contains(graf, `data-izvan-grafa>6 očitanja mjernog uređaja u kvaru nije na grafu.<`) {
			t.Errorf("%q: ispod grafa ne piše koliko je očitanja izostavljeno", put)
		}
	}
}

// Ručno očitanje iz razdoblja kvara ostaje na grafu i ono je „sada”.
func TestRucnoOcitanjeIzKvaraOstajeNaGrafu(t *testing.T) {
	l := novaLetvaSKvarom(t)
	l.oznaci()
	l.upisi(l.sad.Add(-time.Hour), 305, models.ReadingSourceManual)
	for put, graf := range l.grafovi() {
		if n := natpisiZadnjeg(graf); !slices.Equal(n, []string{"sada", "305", "sada", "305"}) {
			t.Errorf("%q: uz zadnje mjerenje piše %q, treba „sada” i 305", put, n)
		}
		if strings.Contains(graf, "690 cm") {
			t.Errorf("%q: vrijednost iz kvara je na grafu", put)
		}
	}
}

// Bez kvara nema ni napomene, a dok je sva voda iz kvara, umjesto grafa piše
// zašto ga nema.
func TestNapomenaIspodGrafaSamoUzKvar(t *testing.T) {
	l := novaLetvaSKvarom(t)
	if _, err := l.p.baza.Exec(`DELETE FROM readings WHERE level_cm = 690`); err != nil {
		t.Fatal(err)
	}
	for put, graf := range l.grafovi() {
		if strings.Contains(graf, "data-izvan-grafa") || !strings.Contains(graf, "graf-siroki") {
			t.Errorf("%q: napomena bez kvara ili nema grafa", put)
		}
	}
	l = novaLetvaSKvarom(t)
	l.satOd = l.sad.Add(-101 * time.Hour)
	l.oznaci()
	for put, graf := range l.grafovi() {
		if strings.Contains(graf, "graf-siroki") || !strings.Contains(graf, "U ovom razdoblju nema ispravnih očitanja.") ||
			!strings.Contains(graf, "101 očitanje mjernog uređaja u kvaru nije na grafu.") {
			t.Errorf("%q: sva su očitanja iz kvara, a piše:\n%s", put, graf)
		}
	}
}

// sitoGrafaSGreskom ne zna reći koja su očitanja iz kvara.
type sitoGrafaSGreskom struct{ SitoOcitanja }

func (sitoGrafaSGreskom) ProsijOcitanja(context.Context, string, []models.Reading) (prognoza.Prosijano, error) {
	return prognoza.Prosijano{}, errors.New("baza je zauzeta")
}

// Kad se ne zna je li uređaj u kvaru, graf se ne crta, jer bi kvar izgledao kao
// voda; bez sita crta sva očitanja.
func TestGrafKadSeKvarNeZna(t *testing.T) {
	l := novaLetvaSKvarom(t)
	l.p.h.SetSitoGrafa(func() SitoOcitanja { return sitoGrafaSGreskom{} })
	for put, graf := range l.grafovi() {
		if strings.Contains(graf, "graf-siroki") || !strings.Contains(graf, "Graf se sada ne može prikazati") {
			t.Errorf("%q: graf se crta iako se kvar ne zna", put)
		}
	}
	l.p.h.SetSitoGrafa(func() SitoOcitanja { return nil })
	for put, graf := range l.grafovi() {
		if n := natpisiZadnjeg(graf); len(n) != 4 || n[1] != "690" {
			t.Errorf("%q: bez sita uz zadnje mjerenje piše %q", put, n)
		}
	}
}

// Kvar koji program sam prepozna vrijedi jednako kao ručna oznaka: uređaj
// Srednje dvanaest sati javlja 1400 cm umjesto 120, a Gornja miruje. Sito vidi
// i kvar koji je počeo prije prikazanog razdoblja.
func TestPrepoznatKvarNijeNaGrafu(t *testing.T) {
	r := novaRijekaSKvarom(t)
	sad := time.Now().UTC().Truncate(time.Hour)
	r.satno("srednja", sad.Add(-60*time.Hour), sad, uKvaru(sad.Add(-20*time.Hour), sad.Add(-9*time.Hour)))
	r.satno("gornja", sad.Add(-60*time.Hour), sad, mirno(60))
	h := &ReadingsHandler{}
	h.SetSitoGrafa(func() SitoOcitanja { return r.sito })
	st := r.postaje["srednja"]
	sva, err := r.ocitanja.List(context.Background(), repository.ReadingFilter{StationID: st.ID.String()})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []struct{ sati, izvan int }{{48, 12}, {12, 4}} {
		var data ReadingHistoryData
		h.postaviGraf(context.Background(), &data, sva, ocitanjaPoslije(sva, sad.Add(-time.Duration(k.sati)*time.Hour-time.Minute)), &st, &st, false)
		if data.Chart == nil || data.Chart.Max > 500 {
			t.Fatalf("%d h: graf %+v, želim ga bez 1400 cm", k.sati, data.Chart)
		}
		if n := kvarIzvanGrafa(k.izvan); data.GrafNapomena != n {
			t.Errorf("%d h: napomena %q, želim %q", k.sati, data.GrafNapomena, n)
		}
	}
	if len(sva) != 61 {
		t.Errorf("popis očitanja se promijenio: %d", len(sva))
	}
}

func TestNapomenaOKvaru(t *testing.T) {
	for n, zeli := range map[int]string{
		0:    "",
		1:    "1 očitanje mjernog uređaja u kvaru nije na grafu.",
		3:    "3 očitanja mjernog uređaja u kvaru nisu na grafu.",
		1212: "1.212 očitanja mjernog uređaja u kvaru nije na grafu.",
	} {
		if s := kvarIzvanGrafa(n); s != zeli {
			t.Errorf("%d: %q, želim %q", n, s, zeli)
		}
	}
}

// Skok koji još čeka potvrdu nije kvar i može biti prava voda: ostaje na grafu,
// iako ga prognoza dotad ne uzima.
func TestNepotvrdjenSkokOstajeNaGrafu(t *testing.T) {
	r := novaRijekaSKvarom(t)
	sad := time.Now().UTC().Truncate(time.Hour)
	r.satno("srednja", sad.Add(-60*time.Hour), sad, uKvaru(sad, sad))
	r.satno("gornja", sad.Add(-60*time.Hour), sad, mirno(60))
	st := r.postaje["srednja"]
	sva, err := r.ocitanja.List(context.Background(), repository.ReadingFilter{StationID: st.ID.String()})
	if err != nil {
		t.Fatal(err)
	}
	if p, err := r.sito.ProsijOcitanja(context.Background(), st.Code, sva); err != nil || !p.Izbaceno(sad) {
		t.Fatalf("proba ne vrijedi: prognoza uzima skok (%v)", err)
	}
	h := &ReadingsHandler{}
	h.SetSitoGrafa(func() SitoOcitanja { return r.sito })
	var data ReadingHistoryData
	h.postaviGraf(context.Background(), &data, sva, sva, &st, &st, false)
	if data.Chart == nil || data.Chart.Max < 1400 || data.GrafNapomena != "" {
		t.Errorf("skok nije na grafu: %+v, napomena %q", data.Chart, data.GrafNapomena)
	}
}

// Poslužitelj grafu daje isto sito koje ima stranica Prognoze.
func TestPosluziteljDajeGrafuSito(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	st := models.Station{ID: uuid.New(), Code: "izmisljena-letva", Name: "Izmišljena"}
	if err := repository.NewStationRepository(p.baza, ledger.New(p.baza, "test")).CreateStation(context.Background(), &st); err != nil {
		t.Fatal(err)
	}
	cm := 120
	if err := p.ocitanja.Create(context.Background(), &models.Reading{ID: uuid.New(), StationID: st.ID.String(),
		MeasuredAt: time.Now().Add(-time.Hour), LevelCm: &cm, Source: models.ReadingSourceImport}); err != nil {
		t.Fatal(err)
	}
	p.s.SetSitoPrognoze(sitoGrafaSGreskom{})
	w := p.posalji("uprava", http.MethodGet, "/readings/station/"+st.ID.String()+"/graf", nil, "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Graf se sada ne može prikazati") {
		t.Errorf("graf ne pita sito poslužitelja: %d %s", w.Code, w.Body.String())
	}
}
