package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Dok preuzimanje ne može provjeriti je li uređaj bio u kvaru, stranica te
// letve kaže da novi ispravak zato nije uveden i da program poslije pokretanja
// možda još uči svojstva letve. Druge letve to ne pokazuju, a ni ona sama kad
// se kvar opet da provjeriti (izmišljeni brojevi).
func TestStranicaKazeDaKvarNijeProvjeren(t *testing.T) {
	ctx := context.Background()
	p := novaPostavaKvara(t, kvaroviZadani{})
	sat := time.Now().Truncate(time.Hour)
	rucno := 312
	if _, err := p.ocitanja.ImportBatch(ctx, []models.Reading{{ID: uuid.New(), StationID: p.donji.ID.String(),
		MeasuredAt: sat.Add(-20 * time.Hour), LevelCm: &rucno, Source: models.ReadingSourceManual}}); err != nil {
		t.Fatal(err)
	}
	u := javnivodostaji.NoviUvoznik(repository.NewJavniSpremiste(p.baza, p.ocitanja), nil)
	kad := sat.Add(-time.Hour).In(models.Zagreb)
	u.Client.HTTP = &http.Client{Transport: javniPrijenos{fmt.Sprintf(`<table><tr><th>DATUM</th><th>VRIJEME</th><th>VODOSTAJ</th><th>TREND</th></tr>
<tr> <td>%s</td> <td>%s h</td> <td>355 cm</td> <td>0</td> </tr></table>`, kad.Format("02.01.2006."), kad.Format("15:04"))}}
	p.h.SetJavniUvoz(func() *javnivodostaji.Uvoznik { return u })
	letva := *p.donji
	letva.JavniURL = "https://mvodostaji.voda.hr/Home/PregledVodostajaPostaje?sektorID=1&bpID=1&postajaID=1"

	u.Kvarovi = func(context.Context, string, time.Time, time.Time) (models.RazdobljaKvara, error) {
		return nil, errors.New("arhiva se ne da pročitati")
	}
	provjeri := func(korak string, st *models.Station, zelim bool) {
		t.Helper()
		html := zoviKao(t, p.mux, "/readings/station/"+st.ID.String())
		if ima := strings.Contains(html, "data-kvar-neprovjeren") && strings.Contains(html, "Zato novi ispravak nije uveden") &&
			strings.Contains(html, "možda još uči iz arhive"); ima != zelim {
			t.Errorf("%s: poruka na stranici %v, želim %v", korak, ima, zelim)
		}
	}
	provjeri("prije preuzimanja", p.donji, false)
	if s := u.Preuzmi(ctx, &letva); s.Greska != "" || s.Preuzeto != 1 {
		t.Fatalf("preuzimanje: %+v", s)
	}
	provjeri("kvar se ne da provjeriti", p.donji, true)
	provjeri("druga letva", p.srednji, false)
	u.Kvarovi = nil
	if s := u.Preuzmi(ctx, &letva); s.Greska != "" {
		t.Fatalf("drugo preuzimanje: %+v", s)
	}
	provjeri("kvar se opet da provjeriti", p.donji, false)
}
