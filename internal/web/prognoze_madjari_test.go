package web

import (
	"testing"
)

func fp(v float64) *float64 { return &v }

// Rečenica o mađarskoj prognozi u Sažetku javlja kad mađarske prognoze uopće
// nema, a kad je nema samo za dio letava, navodi koje su to. Vukovar i Ilok
// Mađari ne prognoziraju, pa se ne navode. Granica od 10 cm ostaje ista.
func TestRecenicaMadjara(t *testing.T) {
	// Nijedna vrijednost nije uspoređena (prazno ili bez HU vrijednosti).
	if got := recenicaMadjara(map[string][]postajaSazetka{}); got != "Mađarske prognoze za ovo izdanje nema." {
		t.Errorf("prazno: %q", got)
	}
	bezHU := map[string][]postajaSazetka{
		"Dunav": {
			{Kod: "batina", Ime: "Gornja letva", Dani: []*float64{fp(210)}, HU: []*float64{nil}, Naslovi: []string{"pet 15. 5."}},
			{Kod: "ilok", Ime: "Donja letva", Dani: []*float64{fp(180)}, Naslovi: []string{"pet 15. 5."}},
		},
	}
	if got := recenicaMadjara(bezHU); got != "Mađarske prognoze za ovo izdanje nema." {
		t.Errorf("bez HU: %q", got)
	}

	// Sve letve uspoređene i razlike < 10 cm (uključivo 9,9 cm).
	sveSlazu := map[string][]postajaSazetka{
		"Dunav": {
			{Kod: "batina", Ime: "Gornja letva", Dani: []*float64{fp(210), fp(219.9)}, HU: []*float64{fp(210), fp(210)}, Naslovi: []string{"pet 15. 5.", "sub 16. 5."}},
		},
	}
	if got := recenicaMadjara(sveSlazu); got != "Mađarska prognoza slaže se s našom (razlike manje od 10 cm)." {
		t.Errorf("sve se slažu: %q", got)
	}

	// Uspoređen samo dio letava, razlike < 10 cm -> rečenica vrijedi za njih, ostale navedene.
	dioSlazu := map[string][]postajaSazetka{
		"Dunav": {
			{Kod: "batina", Ime: "Gornja letva", Dani: []*float64{fp(210)}, HU: []*float64{fp(215)}, Naslovi: []string{"pet 15. 5."}},
			{Kod: "vukovar", Ime: "Srednja letva", Dani: []*float64{fp(190)}, HU: []*float64{nil}, Naslovi: []string{"pet 15. 5."}},
			{Kod: "aljmas", Ime: "Letva na ušću", Dani: []*float64{fp(190)}, HU: []*float64{nil}, Naslovi: []string{"pet 15. 5."}},
		},
		"Drava": {
			{Kod: "osijek", Ime: "Letva na pritoku", Dani: []*float64{fp(100)}, Naslovi: []string{"pet 15. 5."}},
		},
	}
	wantDio := "Mađarska prognoza slaže se s našom (razlike manje od 10 cm). Bez usporedbe: Letva na ušću, Letva na pritoku."
	if got := recenicaMadjara(dioSlazu); got != wantDio {
		t.Errorf("dio se slaže:\n got: %q\nwant: %q", got, wantDio)
	}

	// Razlika točno 10 cm na jednoj letvi, druga bez HU.
	dioRazlika := map[string][]postajaSazetka{
		"Dunav": {
			{Kod: "batina", Ime: "Gornja letva", Dani: []*float64{fp(220)}, HU: []*float64{fp(210)}, Naslovi: []string{"pet 15. 5."}},
			{Kod: "ilok", Ime: "Donja letva", Dani: []*float64{fp(180)}, Naslovi: []string{"pet 15. 5."}},
			{Kod: "aljmas", Ime: "Letva na ušću", Dani: []*float64{fp(180)}, Naslovi: []string{"pet 15. 5."}},
		},
	}
	wantRazlika := "Mađarska prognoza razlikuje se od naše 10 cm ili više: Gornja letva (15. 5.: naša 220, mađarska 210 cm). Bez usporedbe: Letva na ušću."
	if got := recenicaMadjara(dioRazlika); got != wantRazlika {
		t.Errorf("dio s razlikom:\n got: %q\nwant: %q", got, wantRazlika)
	}

	// Sve letve uspoređene i postoji razlika >= 10 cm -> bez dodatka „Bez usporedbe”.
	sveRazlika := map[string][]postajaSazetka{
		"Dunav": {
			{Kod: "batina", Ime: "Gornja letva", Dani: []*float64{fp(225)}, HU: []*float64{fp(210)}, Naslovi: []string{"pet 15. 5."}},
		},
	}
	wantSveRazlika := "Mađarska prognoza razlikuje se od naše 10 cm ili više: Gornja letva (15. 5.: naša 225, mađarska 210 cm)."
	if got := recenicaMadjara(sveRazlika); got != wantSveRazlika {
		t.Errorf("sve s razlikom:\n got: %q\nwant: %q", got, wantSveRazlika)
	}
}
