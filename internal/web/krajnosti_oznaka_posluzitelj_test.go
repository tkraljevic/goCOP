package web

import (
	stdhtml "html"
	"net/http"
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// pragoviStranice je odjeljak s pragovima, MAX i MIN na stranici očitanja.
func pragoviStranice(t *testing.T, p *posluziteljOcitanja) string {
	t.Helper()
	w := p.posalji("dežurni", http.MethodGet, "/readings/station/"+p.letva.ID.String(), nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("stranica očitanja: %d", w.Code)
	}
	tijelo := stdhtml.UnescapeString(w.Body.String())
	i := strings.Index(tijelo, "letva-pragovi")
	if i < 0 {
		t.Fatal("stranica očitanja nema pragove")
	}
	kraj := strings.Index(tijelo[i:], "</div>")
	return tijelo[i : i+kraj]
}

// Poslužitelj daje krajnostima ručne oznake kvara: na stranici očitanja
// vrijednost pod oznakom nije MAX. Kad se oznake ne daju pročitati, umjesto
// MAX i MIN stoji rečenica. Brojevi i osobe su izmišljeni.
func TestStranicaOcitanjaBezOznacenogKvara(t *testing.T) {
	p := noviPosluziteljOcitanja(t)
	pocetak := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	od, do := pocetak.Add(20*time.Hour), pocetak.Add(22*time.Hour)
	for kad := pocetak; kad.Before(pocetak.Add(36 * time.Hour)); kad = kad.Add(time.Hour) {
		cm := 120
		if !kad.Before(od) && !kad.After(do) {
			cm = 900
		}
		p.upisi(t, "dežurni", kad, cm, func(rd *models.Reading) { rd.Source = models.ReadingSourceImport })
	}
	if _, err := p.s.db.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, do_, razlog, oznacio, created_at, updated_at)
		VALUES ('o1', ?, ?, ?, 'plovak zapeo', 'Ana Anić', ?, ?)`, p.letva.Code, od, do, od, od); err != nil {
		t.Fatal(err)
	}
	if s := pragoviStranice(t, p); strings.Contains(s, "900") || !strings.Contains(s, "MAX +120 cm") {
		t.Errorf("uz oznaku: %s", s)
	}
	if _, err := p.s.db.Exec(`DROP TABLE kvarovi_uredjaja`); err != nil {
		t.Fatal(err)
	}
	if s := pragoviStranice(t, p); strings.Contains(s, "MAX") || !strings.Contains(s, KrajnostiNeCitaju) {
		t.Errorf("bez oznaka: %s", s)
	}
}

// Kartica Prognoze pokazuje rečenicu kad se krajnosti ne daju pročitati.
func TestKarticaPrognozeKazeDaSeKrajnostiNeCitaju(t *testing.T) {
	letva := LetvaPrognoze{Kod: "gornji-brod", Naziv: "Gornji Brod", KrajnostiNeCitaju: KrajnostiNeCitaju}
	html := stdhtml.UnescapeString(iscrtaj(t, "prognoze.html", PrognozePageData{
		CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		ActiveNav: "prognoze", Udio: 70, Izdano: "1.11.2026. u 08:00",
		Tablice: []TablicaPrognoza{{Naslov: "Rijeka", Letve: []LetvaPrognoze{letva}}}}))
	if !strings.Contains(html, KrajnostiNeCitaju) {
		t.Error("kartica nema rečenicu o krajnostima")
	}
}
