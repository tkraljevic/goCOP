package web

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// Nacrt dnevnog modela s kvačicom porasta uzvodnih letvi i probom na velikim
// valovima: kvačica stoji označena, a ispod probe po danu stoji usporedba na
// valovima, s izmjenom pa sada.
func TestProbaNaValovimaNaStranici(t *testing.T) {
	h, _ := rukovateljRacuna(t)
	put := filepath.Join(t.TempDir(), "prognoze-dnevni.db")
	pb, err := prognoza.Otvori(put)
	if err != nil {
		t.Fatal(err)
	}
	dani := []prognoza.MjeraDana{{Dan: 1, Promasaj: 4, BezModela: 6, Slucaja: 700}}
	nacrt := prognoza.NacrtDnevnog{Letva: "donji-miholjac", Tko: "Iva Proba", Kad: "11. 12. 2026. 18:00",
		Blok: prognoza.DnevniLetve{Ulazi: []string{"terezino-polje"}, Slivovi: []string{"A"}, PorastUlaza: true},
		Proba: &prognoza.ProbaDnevnogBloka{Kad: "11. 12. 2026. 18:05", Dani: dani, Prije: dani, Razdoblje: []string{"2024-12-11", "2026-12-10"},
			Valovi: &prognoza.ProbaValova{Od: "2011-12-15", Valova: 12, Prag: 30, Vrh: [2]float64{31.5, 17.3}, Svi: [2]float64{14.5, 13.75}, Lazni: [2]int{90, 71}}}}
	sadrzaj, err := json.Marshal(nacrt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pb.Exec(`INSERT INTO model_nacrt (letva, sadrzaj) VALUES (?, ?)`, "dnevni:donji-miholjac", string(sadrzaj)); err != nil {
		t.Fatal(err)
	}
	if err := pb.Close(); err != nil {
		t.Fatal(err)
	}
	c, err := OtvoriPrognoze(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	h.citac = func() *CitacPrognoza { return c }
	html := stranicaRacuna(t, h, "?sektor=B&vodotok="+oznakaImena("Brodska rijeka")+"&letva=donji-miholjac", &models.UserPermissions{IsGlobalAdmin: true})
	redom(t, html, `name="d_porast_ulaza" value="1" checked> Uči i iz duljeg porasta uzvodnih letvi`,
		"Proba dnevnog modela", "Veliki valovi od 15. 12. 2011.",
		"Greška vrha vala (cm)", `data-naslov="S izmjenom">17,3<`, `data-naslov="Sada">31,5<`,
		"Greška svih dana (cm)", `data-naslov="S izmjenom">13,8<`, `data-naslov="Sada">14,5<`,
		"Lažni porasti", `data-naslov="S izmjenom">71<`, `data-naslov="Sada">90<`,
		"izmjeren na 12 najvećih valova", "porast od barem 30 cm")
	if valoviProbe(nil) != nil {
		t.Error("proba bez valova nema ni tablicu valova")
	}
}
