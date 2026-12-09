package pomocnik

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// laznePrijave drže izmišljene prijave; Popis ih nema s odgovorima, kao
// pravi popis Administracije
type laznePrijave struct {
	sve                     []models.PrijavaGreske
	popis, cita, moje, broj error
}

func (l laznePrijave) Popis(_ context.Context, stanje, vrsta string) ([]models.PrijavaGreske, error) {
	var out []models.PrijavaGreske
	for _, p := range l.sve {
		if (stanje == "" || p.Stanje == stanje) && (vrsta == "" || p.Vrsta == vrsta) {
			p.Odgovori = nil
			out = append(out, p)
		}
	}
	return out, l.popis
}

func (l laznePrijave) Get(_ context.Context, id string) (*models.PrijavaGreske, error) {
	for _, p := range l.sve {
		if p.ID == id {
			return &p, l.cita
		}
	}
	return nil, l.cita
}

func (l laznePrijave) MojePrijave(_ context.Context, userID string) ([]models.PrijavaGreske, error) {
	return slices.DeleteFunc(slices.Clone(l.sve), func(p models.PrijavaGreske) bool { return p.UserID != userID }), l.moje
}

func (l laznePrijave) RedniBroj(_ context.Context, id string) (int, error) {
	return slices.IndexFunc(l.sve, func(p models.PrijavaGreske) bool { return p.ID == id }) + 1, l.broj
}

// prijaveProbe: tri izmišljene prijave dviju izmišljenih osoba, najnovija
// prva, kao što ih daje baza
func prijaveProbe(ana, ivo string) []models.PrijavaGreske {
	dan := func(d int) time.Time { return time.Date(2026, 12, d, 9, 30, 0, 0, models.Zagreb) }
	return []models.PrijavaGreske{
		{ID: "p3", UserID: ivo, Ime: "Ivo Ivić", Uloga: "vodočuvar", Vrsta: models.VrstaPrijavePitanje, Stanje: models.StanjePrijaveNova,
			Opis: "Gdje upisujem led?", Stranica: "/ocitanja", NazivStranice: "Očitanja", CreatedAt: dan(4)},
		{ID: "p2", UserID: ana, Ime: "Ana Anić", Uloga: "dežurni", Vrsta: models.VrstaPrijaveGreska, Stanje: models.StanjePrijaveRijeseno,
			Opis: "Gumb Spremi ne radi.", Stranica: "/dnevnik", NazivStranice: "Dnevnik", Izdanje: "0.0.1", Cvor: "probno računalo",
			CreatedAt: dan(2), Odgovori: []models.OdgovorNaPrijavu{{Tekst: "Popravljeno.", Odgovorio: "Pero Perić", CreatedAt: dan(3)}}},
		{ID: "p1", UserID: ana, Ime: "Ana Anić", Vrsta: models.VrstaPrijavePrijedlog, Stanje: models.StanjePrijaveURadu,
			Opis: "Veći natpis na karti.", CreatedAt: dan(1)},
	}
}

func servisPrijava(t *testing.T, l laznePrijave) *Servis {
	t.Helper()
	s, err := Novi(Postavke{Moduli: lazneVidljivosti{}, Zapis: &lazniZapis{}, Alati: AlatiPrijava(IzvoriPrijava{Prijave: l})})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestListBugReports(t *testing.T) {
	admin, ana := korisnik("admin", true), korisnik("aanic", false)
	l := laznePrijave{sve: prijaveProbe(ana.User.ID.String(), "ivo")}
	s := servisPrijava(t, l)

	sve := pozovi[OdgovorPrijava](t, s, admin, "list_bug_reports", `{}`)
	if sve.Scope != opsegSvePrijave || sve.Total != 3 || len(sve.Reports) != 3 || sve.Truncated || sve.Note != "" {
		t.Fatalf("administrator: %+v", sve)
	}
	if r := sve.Reports[1]; r.Number != 2 || r.Kind != "Greška" || r.State != "Riješeno" || !r.Resolved || r.From != "Ana Anić" ||
		r.Role != "dežurni" || r.Page != "Dnevnik" || r.Path != "/dnevnik" || r.Version != "0.0.1" || r.Computer != "probno računalo" ||
		len(r.Answers) != 1 || r.Answers[0].By != "Pero Perić" || r.Answers[0].Text != "Popravljeno." {
		t.Errorf("riješena prijava s odgovorom: %+v", r)
	}
	if r := sve.Reports[0]; r.Resolved || r.Answers == nil || len(r.Answers) != 0 {
		t.Errorf("nova prijava bez odgovora: %+v", r)
	}

	// ostali vide samo svoje, i kad ne traže mine; isto sito stanja i vrste
	svoje := pozovi[OdgovorPrijava](t, s, ana, "list_bug_reports", `{}`)
	if svoje.Scope != opsegSvojePrij || svoje.Total != 2 || svoje.Reports[0].Text != "Gumb Spremi ne radi." {
		t.Errorf("svoje: %+v", svoje)
	}
	// ostali ne vide ime administratora ni broj prijave (koliko ih je ukupno)
	if r := svoje.Reports[0]; r.Number != 0 || len(r.Answers) != 1 || r.Answers[0].By != "" || r.Answers[0].Text != "Popravljeno." {
		t.Errorf("svoja riješena: %+v", r)
	}
	if u := pozovi[OdgovorPrijava](t, s, ana, "list_bug_reports", `{"state":"u_radu","kind":"prijedlog"}`); u.Total != 1 ||
		u.Reports[0].Text != "Veći natpis na karti." {
		t.Errorf("svoje u radu: %+v", u)
	}
	if m := pozovi[OdgovorPrijava](t, s, admin, "list_bug_reports", `{"mine":true}`); m.Scope != opsegSvojePrij || m.Total != 0 ||
		m.Note == "" {
		t.Errorf("administrator, samo svoje: %+v", m)
	}

	// od dana i granica broja
	if od := pozovi[OdgovorPrijava](t, s, admin, "list_bug_reports", `{"since":"2026-12-02"}`); od.Total != 2 {
		t.Errorf("od 2. 12.: %+v", od)
	}
	if g := pozovi[OdgovorPrijava](t, s, admin, "list_bug_reports", `{"limit":1}`); !g.Truncated || len(g.Reports) != 1 ||
		g.Total != 3 || g.Note == "" {
		t.Errorf("jedna od tri: %+v", g)
	}
	for _, ulaz := range []string{`{"since":"2. 12."}`, `{"state":"zatvoreno"}`, `{"kind":"pohvala"}`, `{"limit":"x"}`} {
		greskaAlata(t, s, admin, "list_bug_reports", ulaz, nil)
	}
}

// dan riječima stoji uz vrijeme prijave i odgovora, kao u ostalim alatima
func TestListBugReportsDan(t *testing.T) {
	admin := korisnik("admin", true)
	l := laznePrijave{sve: prijaveProbe("ana", "ivo")}
	s, err := Novi(Postavke{Moduli: lazneVidljivosti{}, Zapis: &lazniZapis{}, Alati: AlatiPrijava(IzvoriPrijava{Prijave: l}),
		Sat: func() time.Time { return time.Date(2026, 12, 5, 12, 0, 0, 0, models.Zagreb) }})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.JSONRezultata(pozovi[OdgovorPrijava](t, s, admin, "list_bug_reports", `{"limit":2}`))
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	for _, dio := range []string{`"day":"jučer"`, `"day":"četvrtak, prije 2 dana"`} {
		if !strings.Contains(out, dio) {
			t.Errorf("nema %s u %s", dio, out)
		}
	}
}

// greške servisa prijava vraćaju se kao greška alata
func TestListBugReportsGreske(t *testing.T) {
	admin, ana := korisnik("admin", true), korisnik("aanic", false)
	errProbe := errors.New("izmišljena greška")
	for ime, sl := range map[string]struct {
		l laznePrijave
		k Korisnik
	}{
		"popis":      {laznePrijave{popis: errProbe}, admin},
		"cijela":     {laznePrijave{sve: prijaveProbe("ana", "ivo"), cita: errProbe}, admin},
		"svoje":      {laznePrijave{moje: errProbe}, ana},
		"redni broj": {laznePrijave{sve: prijaveProbe("ana", "ivo"), broj: errProbe}, admin},
	} {
		if _, err := AlatiPrijava(IzvoriPrijava{Prijave: sl.l})[0].Izvedi(context.Background(), sl.k, nil); !errors.Is(err, errProbe) {
			t.Errorf("%s: %v", ime, err)
		}
	}
}

// Prijave s dugim tekstom: već zadanih 20 prelazi granicu odgovora, pa
// alat vrati koliko stane, s truncated i napomenom, a ne praznu grešku
// na /mcp
func TestListBugReportsVelicina(t *testing.T) {
	admin := korisnik("admin", true)
	dan := time.Date(2026, 12, 1, 9, 0, 0, 0, models.Zagreb)
	var sve []models.PrijavaGreske
	for i := range 30 {
		sve = append(sve, models.PrijavaGreske{ID: "p" + strings.Repeat("x", i), UserID: "ana", Ime: "Ana Anić",
			Vrsta: models.VrstaPrijaveGreska, Stanje: models.StanjePrijaveNova, Opis: strings.Repeat("Dugačak opis greške. ", 200),
			CreatedAt: dan.Add(-time.Duration(i) * time.Hour)})
	}
	s := servisPrijava(t, laznePrijave{sve: sve})
	out := pozovi[OdgovorPrijava](t, s, admin, "list_bug_reports", `{}`)
	b, err := s.JSONRezultata(out)
	if err != nil || len(b) > najviseBajtovaPrijava || !out.Truncated || out.Total != 30 || len(out.Reports) == 0 ||
		len(out.Reports) >= zadanoPrijava || !strings.Contains(out.Note, "Vraćeno je samo "+strconv.Itoa(len(out.Reports))) {
		t.Errorf("%d prijava, %d bajtova, %v, %q", len(out.Reports), len(b), out.Truncated, out.Note)
	}
	if savjetSuzenja("list_bug_reports") == savjetSuzenja("") {
		t.Error("list_bug_reports nema svoj savjet suženja")
	}
}
