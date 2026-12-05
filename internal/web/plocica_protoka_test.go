package web

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Pločica „Protok” na stranici letve i redak zadnjeg očitanja bez letve
// kažu odakle je protok isto kao tablica očitanja: izmjeren protok je
// „izmjereno”, a protok koji je goCOP izračunao iz krivulje nije. Brojevi
// su izmišljeni.
func TestPlocicaProtokaKazeOdakleJe(t *testing.T) {
	st := &models.Station{ID: uuid.New(), Name: "Letva probna", Code: "letva-probna"}
	slucajevi := []struct {
		ime, metoda, biljeska, zelim string
	}{
		{"izmjeren", "", "", "izmjereno"},
		{"iz naše krivulje", models.FlowMethodKrivulja, models.BiljeskaNaseKrivulje, "iz krivulje goCOP-a, izvor nije dao protok"},
		{"iz ispravljenog vodostaja", models.FlowMethodKrivulja,
			models.BiljeskaIspravljenogVodostaja + "12,5 m³/s uz neispravljenu vrijednost uređaja", "iz krivulje goCOP-a, iz ispravljenog vodostaja"},
	}
	for _, c := range slucajevi {
		vodostaj, protok := 123, 45.6
		zadnje := &models.Reading{StationID: st.ID.String(), MeasuredAt: time.Now(), LevelCm: &vodostaj,
			FlowM3s: &protok, FlowMethod: c.metoda, FlowNote: c.biljeska}
		zaLetvu := iscrtaj(t, "reading_history.html", ReadingHistoryData{
			CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{},
			Station: st, GaugeName: st.Name, Latest: zadnje})
		plocica := "<span>Protok</span><strong>45,6 m³/s</strong> <small>" + c.zelim + "</small>"
		if !strings.Contains(zaLetvu, plocica) {
			t.Errorf("%s: pločica nema %q", c.ime, plocica)
		}
		bezLetve := iscrtaj(t, "reading_history.html", ReadingHistoryData{
			CurrentUser: &models.User{FullName: "P"}, Permissions: &models.UserPermissions{},
			GaugeName: st.Name, Latest: zadnje})
		redak := "protok <strong>45,6 m³/s</strong> " + c.zelim
		if !strings.Contains(bezLetve, redak) {
			t.Errorf("%s: redak bez letve nema %q", c.ime, redak)
		}
		if c.metoda != "" && (strings.Contains(zaLetvu, "<small>izmjereno") || strings.Contains(bezLetve, "</strong> izmjereno")) {
			t.Errorf("%s: protok iz krivulje piše „izmjereno”", c.ime)
		}
	}
}
