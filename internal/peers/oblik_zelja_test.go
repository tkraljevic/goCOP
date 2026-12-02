package peers

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"gocop/internal/razmjena"
)

// Zaključava bajtove granice s pretplatama (wants) kakvi idu žicom: prati
// sve, ne prati ništa (prazna tablica pretplata, pa bez "rules") i pravila
// po sektoru, po području s razinom pregled i rokom 90 dana, za arhivu i s
// godinama. Pretplate se upišu kao na stranici Pretplate (AddSubscription),
// pročitaju kao za razgovor (CurrentWants) i omotaju kao u razgovoru
// (razmjena.NewEnvelope). Uz to dekodiranje tuđe granice: "rules":null je
// bez pravila, a nepoznato polje se zanemari. Nizovi su prepisani iz ispisa
// koda prije N05. U N05 pravila u peers postaju neproziran JSON aplikacije,
// a bajtovi na žici moraju ostati isti.
func TestOblikZeljaUGranici(t *testing.T) {
	s := rubniCvor(t, "laptop-zelje")
	granica := func() string {
		t.Helper()
		w, err := s.CurrentWants(ctxRub)
		if err != nil {
			t.Fatal(err)
		}
		e, err := razmjena.NewEnvelope(kindFrontier, frontierMsg{
			Frontier: map[string]string{"ured-osijek": "0190a000-0000-7000-8000-000000000301"},
			Wants:    &w, Program: "0.0.75-alfa", Gradnja: "0.0.75-alfa (fa8d5139)",
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(e.Payload)
	}
	const pocetak = `{"frontier":{"ured-osijek":"0190a000-0000-7000-8000-000000000301"},"wants":`
	const kraj = `,"program":"0.0.75-alfa","gradnja":"0.0.75-alfa (fa8d5139)"}`

	s.SetWantsAll(true)
	if g := granica(); g != pocetak+`{"all":true}`+kraj {
		t.Errorf("prati sve:\n%s", g)
	}
	s.SetWantsAll(false)
	if g := granica(); g != pocetak+`{"all":false}`+kraj {
		t.Errorf("bez pretplata:\n%s", g)
	}
	for _, p := range []Subscription{
		{Kind: "ocitanja", SectorID: " p "},
		{Kind: "dnevnici", AreaID: 16, Razina: RazinaPregled, DrziDana: 90},
		{Kind: "arhiva", AreaID: 16},
		{Kind: "", AreaID: 3, YearFrom: 2025, YearTo: 2026},
	} {
		if _, err := s.AddSubscription(ctxRub, p); err != nil {
			t.Fatal(err)
		}
	}
	if g := granica(); g != pocetak+`{"all":false,"rules":[`+
		`{"id":1,"kind":"ocitanja","sector_id":"P","area_id":0,"year_from":0,"year_to":0,"razina":"sve"},`+
		`{"id":2,"kind":"dnevnici","sector_id":"","area_id":16,"year_from":0,"year_to":0,"razina":"pregled","drzi_dana":90},`+
		`{"id":3,"kind":"arhiva","sector_id":"","area_id":16,"year_from":0,"year_to":0,"razina":"sve"},`+
		`{"id":4,"kind":"","sector_id":"","area_id":3,"year_from":2025,"year_to":2026,"razina":"sve"}]}`+kraj {
		t.Errorf("s pravilima:\n%s", g)
	}

	// tuđa granica
	for _, d := range []struct {
		ime, payload string
		wants        *Wants
	}{
		{"bez wants", `{"frontier":{}}`, nil},
		{"rules null", `{"frontier":{},"wants":{"all":false,"rules":null}}`, &Wants{}},
		{"nepoznato polje", `{"frontier":{},"wants":{"all":false,"novo":1,"rules":[{"id":7,"kind":"prijave","area_id":5,"novo":"x"}]}}`,
			&Wants{Rules: []Subscription{{ID: 7, Kind: "prijave", AreaID: 5}}}},
	} {
		var f frontierMsg
		if err := (razmjena.Envelope{Kind: kindFrontier, Payload: json.RawMessage(d.payload)}).Decode(&f); err != nil {
			t.Errorf("%s: %v", d.ime, err)
			continue
		}
		switch {
		case (f.Wants == nil) != (d.wants == nil):
			t.Errorf("%s: wants %+v, treba %+v", d.ime, f.Wants, d.wants)
		case f.Wants != nil && (f.Wants.All != d.wants.All || !slices.Equal(f.Wants.Rules, d.wants.Rules)):
			t.Errorf("%s: wants %+v, treba %+v", d.ime, *f.Wants, *d.wants)
		case f.Wants != nil && d.wants.Rules == nil && f.Wants.Rules != nil:
			t.Errorf("%s: rules %#v, treba nil", d.ime, f.Wants.Rules)
		}
	}
}

// Zaključava da tuđa granica s neispravnim pravilima ("rules":"x") sruši
// razgovor odmah, za obje uloge: čvor nakon nje ne pošalje ništa (ni svoju
// granicu kad je pozvani), ništa ne upiše, a razgovor vrati grešku. Tekst
// greške i djelomično dekodirana granica nisu zaključani, jer se u N05
// smiju promijeniti; ostatak razgovora mora ostati isti.
func TestNeispravnaPravilaOdbijajuGranicu(t *testing.T) {
	a, b := cistiPar(t)
	losa := razmjena.Envelope{Kind: kindFrontier,
		Payload: json.RawMessage(`{"frontier":{},"wants":{"all":false,"rules":"x"},"program":"0.0.38-alfa"}`)}
	for _, pozivatelj := range []bool{true, false} {
		samoV1(t, b)
		b.SetSpremiste(nil)
		potezi := []potez{saljeSirovo("granica s rules x", losa), cita(krajVeze)}
		if pozivatelj {
			potezi = append([]potez{cita(granicaV1)}, potezi...)
		}
		dobiveno := snimiTijek(t, b, a, razgovor{pozivatelj: pozivatelj, potezi: potezi})
		var ocekivano []string
		for _, p := range potezi {
			ocekivano = append(ocekivano, p.ocekuje)
		}
		ocekivano = append(ocekivano, "ishod applied=0 sent=0 err=(greška)", "(granica)", obicno, "knjiga v1")
		if len(dobiveno) == len(ocekivano) {
			const ishod = "ishod applied=0 sent=0 err="
			i := len(potezi)
			if strings.HasPrefix(dobiveno[i], ishod) && dobiveno[i] != ishod+"nil" && !strings.HasPrefix(dobiveno[i], ishod+"kraj veze") {
				dobiveno[i] = ocekivano[i]
			}
			if strings.HasPrefix(dobiveno[i+1], "granica ") {
				dobiveno[i+1] = ocekivano[i+1]
			}
		}
		if !slices.Equal(dobiveno, ocekivano) {
			t.Errorf("%s: zapis razgovora se razlikuje (- očekivano, + dobiveno)\n%s", uloga(pozivatelj), razlikaZapisa(ocekivano, dobiveno))
		}
	}
}
