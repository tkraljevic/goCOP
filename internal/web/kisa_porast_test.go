package web

import (
	"cmp"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// nizSata je niz vodostaja od sata izdanja; sat 0 je prazan, kao na stranici
func nizSata(cm ...float64) []tockaPrikaza {
	out := []tockaPrikaza{{}}
	for _, v := range cm {
		out = append(out, tockaPrikaza{PregledVrijednost: PregledVrijednost{Vrijednost: v}, Ima: true})
	}
	return out
}

// Porast letve ide do vrha koji pokazuje stranica Prognoze. Sama dnevna
// prognoza na početku vala kasni (ovdje 90 cm), a niz sa stranice ima vrh od
// 210 cm. Brojke i letve su izmišljene.
func TestPorastDoVrhaSaStranicePrognoze(t *testing.T) {
	izdano := time.Date(2026, 3, 10, 6, 0, 0, 0, time.UTC)
	sat := izdano.Unix() / 3600
	dnevna := []prognoza.DnevnaIzdana{{Dan: 0, Vrijednost: 20, Izdano: sat, Ciljni: sat},
		{Dan: 2, Vrijednost: 90, Izdano: sat, Ciljni: sat + 48}}
	i := izvorPorasta{izdano: izdano,
		nizovi: map[string]nizPrikaza{
			"val":        {Cm: nizSata(70, 130, 210.4, 200)},
			"pada":       {Cm: nizSata(58, 50)},
			"pola":       {Cm: nizSata(70, 210.4)},
			"bez-dnevne": {Cm: nizSata(400, 408)},
			"prazan":     {Cm: make([]tockaPrikaza, 4)},
		},
		dnevne:    map[string][]prognoza.DnevnaIzdana{"val": dnevna, "prazan": dnevna, "samo-dnevna": dnevna, "bez-polazista": dnevna},
		polazista: map[string]float64{"val": 60, "pada": 60, "pola": 59.5, "prazan": 60, "samo-dnevna": 60}}
	for _, s := range []struct {
		letva string
		zeli  PorastLetve
	}{
		{"val", PorastLetve{Cm: 150, Dan: 1, Ima: true, Od: 60, Kad: izdano.Add(3 * time.Hour)}},
		{"pada", PorastLetve{Ima: true, Od: 60}},
		// 59,5 i 210,4 na stranici pišu 60 i 210, pa toliko piše i kartica
		{"pola", PorastLetve{Cm: 150, Dan: 1, Ima: true, Od: 60, Kad: izdano.Add(2 * time.Hour)}},
		{"bez-dnevne", PorastLetve{Cm: 8, Dan: 1, Ima: true, Od: 400, Kad: izdano.Add(2 * time.Hour)}},
		// niza na stranici nema: ostaje dnevna prognoza
		{"prazan", PorastLetve{Cm: 30, Dan: 2, Ima: true, Od: 60, Kad: izdano.Add(48 * time.Hour)}},
		{"samo-dnevna", PorastLetve{Cm: 30, Dan: 2, Ima: true, Od: 60, Kad: izdano.Add(48 * time.Hour)}},
		{"bez-polazista", PorastLetve{Cm: 70, Dan: 2, Ima: true, Od: 20, Kad: izdano.Add(48 * time.Hour)}},
		{"nepoznata", PorastLetve{}},
	} {
		got := i.letva(s.letva, "Letva")
		s.zeli.Letva, s.zeli.Naziv = s.letva, "Letva"
		if !got.Kad.Equal(s.zeli.Kad) {
			t.Errorf("%s: vrh %v, želim %v", s.letva, got.Kad, s.zeli.Kad)
		}
		got.Kad, s.zeli.Kad = time.Time{}, time.Time{}
		if got != s.zeli {
			t.Errorf("%s: %+v, želim %+v", s.letva, got, s.zeli)
		}
	}
	if o := opisPorasta(i.letva("val", "Val")); o != "u prognozi Val raste s 60 na 210 cm do uto. 10. 3." {
		t.Errorf("redak kartice: %q", o)
	}
}

// Nizovi sa stranice Prognoze iz baze izdanja; bez stranice, čitača, izdanja
// ili uz nečitljivu bazu ih nema, pa porast ostaje iz dnevne prognoze.
func TestNizoviZaslona(t *testing.T) {
	ctx := context.Background()
	var nema *PrognozeHandler
	if nema.nizoviZaslona(ctx, izdanoPomocnika) != nil {
		t.Error("nizovi bez stranice Prognoze")
	}
	if (&PrognozeHandler{}).nizoviZaslona(ctx, izdanoPomocnika) != nil {
		t.Error("nizovi bez čitača")
	}
	c, err := OtvoriPrognoze(bazaPomocnika(t))
	if err != nil {
		t.Fatal(err)
	}
	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
	if h.nizoviZaslona(ctx, time.Time{}) != nil {
		t.Error("nizovi bez izdanja")
	}
	if vrh, sat, ima := vrhNiza(h.nizoviZaslona(ctx, izdanoPomocnika)["p-donja"].Cm, 200); vrh != 296 || sat != 96 || !ima {
		t.Errorf("vrh p-donje: %v cm nakon %d h, %v", vrh, sat, ima)
	}
	c.Close()
	if n := h.nizoviZaslona(ctx, izdanoPomocnika); n != nil {
		t.Errorf("nizovi iz zatvorene baze: %v", n)
	}
}

// posluziteljSVisokomVodom ima letvu na Dravi izmjerenu dva sata prije izdanja,
// ispod praga visoke vode, dok je satna prognoza za sat izdanja iznad njega.
// Bez dnevnih izdanje ima samo satnu prognozu. Brojke su izmišljene.
func posluziteljSVisokomVodom(t *testing.T, sDnevnom bool) (*Server, time.Time) {
	t.Helper()
	ctx := context.Background()
	r := novaRijekaSKvarom(t)
	kota := 80.0
	repo := repository.NewStationRepository(r.baza, ledger.New(r.baza, "test"))
	st := models.Station{ID: uuid.New(), Code: "osijek", Name: "Proba", Watercourse: "Primjerica", WatercourseCode: "primjerica",
		Stationing: "rkm 20,0", ZeroDatum: &kota}
	if err := repo.CreateStation(ctx, &st); err != nil {
		t.Fatal(err)
	}
	r.postaje["osijek"] = st
	izdano := time.Now().UTC().Truncate(time.Hour)
	r.satno("osijek", izdano.Add(-30*time.Hour), izdano.Add(-2*time.Hour), func(time.Time) int { return 60 })

	put, sat := filepath.Join(t.TempDir(), "p.db"), izdano.Unix()/3600
	b, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var satne []prognoza.Izdana
	for h := int64(0); h <= 96; h++ {
		v := 75 + float64(h)/8
		satne = append(satne, prognoza.Izdana{Letva: "osijek", Velicina: "vodostaj", Izdano: sat, Ciljni: sat + h,
			Vrijednost: v, Dolje: v, Gore: v, Model: prognoza.ModelLanac})
	}
	if err := prognoza.SpremiIzdane(b, satne); err != nil {
		t.Fatal(err)
	}
	if sDnevnom {
		var dnevne []prognoza.DnevnaIzdana
		for d, v := range []float64{75, 135, 265, 225, 135, 95, 85} {
			dnevne = append(dnevne, prognoza.DnevnaIzdana{Letva: "osijek", Izdano: sat, Dan: d, Ciljni: sat + int64(24*d),
				Vrijednost: v, Dolje: v, Gore: v})
		}
		if err := prognoza.SpremiDnevne(b, dnevne); err != nil {
			t.Fatal(err)
		}
	}
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	r.h.citac = func() *CitacPrognoza { return c }
	r.h.stations = service.NewStationService(repo, nil, nil)
	return &Server{prognoze: c, prognozeH: r.h,
		kisaSlivova: func(context.Context) ([]prognoza.StanjeSliva, map[string][]prognoza.DnevnaIzdana, error) {
			dnevne, err := c.DnevnoZa(izdano)
			return []prognoza.StanjeSliva{{Sliv: "G", Ima: true, Razina: 1, Letve: []string{"osijek"}}}, dnevne, err
		}}, izdano
}

// Kartica, graf letve i stranica Prognoze imaju isti vrh i kad letva u satu izdanja još
// nije javila mjerenje: o zadnjem mjerenju ovisi od kojeg dana vrijedi dnevna
// prognoza, pa ga i kartica mora uzeti. Isto vrijedi za izdanje bez dnevne.
func TestKarticaIStranicaPrognozeIstiVrh(t *testing.T) {
	for _, sDnevnom := range []bool{true, false} {
		s, izdano := posluziteljSVisokomVodom(t, sDnevnom)
		stranica := s.prognozeH.podaci(httptest.NewRequest(http.MethodGet, "/prognoze", nil), "")
		vrh, _, ima := vrhNiza(stranica.prikaz["osijek"].Cm, 0)
		if !ima {
			t.Fatal("stranica nema niza")
		}
		p := s.podaciKiseSlivova(context.Background())
		l := p.Slivovi[0].Letve[0]
		if !p.Izdano.Equal(izdano) || !l.Ima || l.Od+l.Cm != cijeliCm(vrh) {
			t.Errorf("s dnevnom %v: kartica %+v (izdano %v), vrh stranice %v", sDnevnom, l, p.Izdano, vrh)
		}
		graf := s.prognozeH.PrikazZaLetvu(context.Background(), "osijek", "vodostaj")
		if graf == nil || graf.Tocke[0].Vrijednost != 75 {
			t.Fatalf("s dnevnom %v: graf %+v", sDnevnom, graf)
		}
		vrhGrafa := slices.MaxFunc(graf.Tocke, func(a, b TockaPrognoze) int { return cmp.Compare(a.Vrijednost, b.Vrijednost) })
		if vrhGrafa.Vrijednost != vrh {
			t.Errorf("s dnevnom %v: vrh grafa %v, vrh stranice %v", sDnevnom, vrhGrafa.Vrijednost, vrh)
		}
	}
}

// Uz izvoz ranijeg izdanja bez dnevne prognoze porast je iz tog izdanja, a bez
// ijednog izdanja sata nema.
func TestIzdanjePorasta(t *testing.T) {
	s, izdano := posluziteljSVisokomVodom(t, false)
	ranije := izdano.Add(-5 * time.Hour)
	ctx := context.WithValue(context.Background(), kljucRanijeg{}, RanijeIzdanje{Izdano: ranije})
	if got := s.izdanjePorasta(ctx, nil); !got.Equal(ranije) {
		t.Errorf("ranije izdanje: %v, želim %v", got, ranije)
	}
	if got := (&Server{}).izdanjePorasta(context.Background(), nil); !got.IsZero() {
		t.Errorf("bez izdanja: %v", got)
	}
}
