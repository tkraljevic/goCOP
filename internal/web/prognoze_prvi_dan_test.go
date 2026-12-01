package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"gocop/internal/prognoza"
)

// Letva samo s dnevnim modelom (izmišljena, izmišljeni brojevi): niz kreće
// od izmjerenog u satu izdanja, pa i stupac prvog jutra u tablici mora biti
// broj s grafa, a ne dnevni model bez pomaka. Dalji dani su čisti dnevni
// model, na grafu i u tablici isti.
func TestPrviDanTabliceKaoGrafBezSatnog(t *testing.T) {
	izdano := time.Date(2026, 3, 10, 17, 0, 0, 0, time.UTC) // 18 h našeg vremena
	sat := izdano.Unix() / 3600
	put := filepath.Join(t.TempDir(), "prognoze.db")
	db, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	if err := prognoza.SpremiIzdane(db, []prognoza.Izdana{{Letva: "p-mala", Velicina: "vodostaj", Izdano: sat, Ciljni: sat,
		Vrijednost: 54, Dolje: 54, Gore: 54, Model: prognoza.ModelLanac}}); err != nil {
		t.Fatal(err)
	}
	var dnevne []prognoza.DnevnaIzdana
	for d := 0; d <= 6; d++ {
		dnevne = append(dnevne, prognoza.DnevnaIzdana{Letva: "p-mala", Izdano: sat, Dan: d, Ciljni: sat + int64(24*d),
			Vrijednost: 12 + float64(d), Dolje: 10, Gore: 20})
	}
	if err := prognoza.SpremiDnevne(db, dnevne); err != nil {
		t.Fatal(err)
	}
	db.Close()
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h := NewPrognozeHandler(nil, func() *CitacPrognoza { return c }, nil)
	data := h.podaci(httptest.NewRequest(http.MethodGet, "/prognoze", nil), "")
	graf := h.PrikazZaLetvu(context.Background(), "p-mala", "vodostaj")
	if len(data.Letve) != 1 || graf == nil {
		t.Fatalf("letve %d, graf %v", len(data.Letve), graf)
	}
	_, ciljevi := daniPregleda(izdano)
	naGrafu := map[int64]float64{}
	for _, x := range graf.Tocke {
		naGrafu[x.Kad.Unix()/3600] = x.Vrijednost
	}
	for k, cilj := range ciljevi {
		d := data.Letve[0].Dani[k]
		g, ima := naGrafu[cilj]
		if d.CmV == nil || !ima || *d.CmV != g || !d.Dnevna {
			t.Errorf("dan %d: tablica %v, graf %v (%v)", k+1, d.CmV, g, ima)
		}
	}
	bezPomaka, _ := dnevniU(dnevne, ciljevi[0])
	if *data.Letve[0].Dani[0].CmV == bezPomaka.Vrijednost {
		t.Error("prvi dan je dnevni model bez pomaka od izmjerenog")
	}
}
