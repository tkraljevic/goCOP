package service

import (
	"testing"

	"gocop/internal/models"
)

func pragCm(cm int) models.Threshold { return models.Threshold{Cm: &cm} }

// Oznaka „traži pregled" postavljala se pri otvaranju prazne kartice i ostajala
// zauvijek. Vukovar je s upisanih 530/580/630/680 i dalje javljao da nijedan
// prag nije zapisan u centimetrima.
func TestOznakaPregledaSeSkidaKadPragoviDodu(t *testing.T) {
	st := &models.Station{
		Name: "Vukovar", Code: "vukovar",
		NeedsReview: true, ReviewNote: BezPragovaNapomena,
		Prep: pragCm(530), Regular: pragCm(580), Emergency: pragCm(630), State: pragCm(680),
	}
	preispitajPregled(st)
	if st.NeedsReview {
		t.Error("pragovi su upisani, a oznaka je ostala")
	}
	if st.ReviewNote != "" {
		t.Errorf("zaostala napomena: %q", st.ReviewNote)
	}
}

// Postaja bez pragova mora oznaku dobiti, i to s objašnjenjem.
func TestOznakaPregledaSePostavljaBezPragova(t *testing.T) {
	st := &models.Station{Name: "Nova", Code: "nova"}
	preispitajPregled(st)
	if !st.NeedsReview || st.ReviewNote != BezPragovaNapomena {
		t.Errorf("oznaka=%v napomena=%q", st.NeedsReview, st.ReviewNote)
	}
}

// Ono što je napisao čovjek se ne dira — on je mogao označiti nešto sasvim
// drugo, a program o tome ne zna ništa.
func TestOznakaPregledaOdCovjekaOstaje(t *testing.T) {
	st := &models.Station{
		Name: "Vukovar", Code: "vukovar",
		NeedsReview: true, ReviewNote: "provjeriti kotu nule nakon geodetske izmjere",
		Prep: pragCm(530), Regular: pragCm(580), Emergency: pragCm(630), State: pragCm(680),
	}
	preispitajPregled(st)
	if !st.NeedsReview {
		t.Error("skinuta je oznaka koju je postavio čovjek")
	}
	if st.ReviewNote != "provjeriti kotu nule nakon geodetske izmjere" {
		t.Errorf("napomena promijenjena: %q", st.ReviewNote)
	}
}

// Napomenu programa pomoćnik smije ugasiti s pregledom, napomenu čovjeka ne
func TestNapomenaCovjeka(t *testing.T) {
	for _, s := range []struct {
		napomena string
		covjek   bool
	}{{"", false}, {"  ", false}, {BezPragovaNapomena, false}, {"kota sumnjiva", true}} {
		if NapomenaCovjeka(&models.Station{ReviewNote: s.napomena}) != s.covjek {
			t.Errorf("%q: treba %v", s.napomena, s.covjek)
		}
	}
}

// Izmjena letve s pragom: pregled bez napomene se skida, uz napomenu čovjeka
// ostaje; letva bez praga traži pregled
func TestPregledPriIzmjeni(t *testing.T) {
	s := &models.Station{Regular: pragCm(300), NeedsReview: true}
	PregledPriIzmjeni(s)
	if s.NeedsReview || s.ReviewNote != "" {
		t.Errorf("bez napomene %+v", s)
	}
	s = &models.Station{Regular: pragCm(300), NeedsReview: true, ReviewNote: "kota sumnjiva"}
	PregledPriIzmjeni(s)
	if !s.NeedsReview || s.ReviewNote != "kota sumnjiva" {
		t.Errorf("s napomenom %+v", s)
	}
	s = &models.Station{}
	PregledPriIzmjeni(s)
	if !s.NeedsReview || s.ReviewNote != BezPragovaNapomena {
		t.Errorf("bez praga %+v", s)
	}
}
