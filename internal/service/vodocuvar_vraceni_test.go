package service

import (
	"testing"
	"time"

	"gocop/internal/models"
)

// Obrazac koji se vraća nosi i odgovor na zadatak kojeg na listu više nema,
// ali ne i tuđi zadatak; radi i kad osoba više nema zaduženje vodočuvara.
// Osobe su izmišljene.
func TestListSUpisanimZadrzavaOdgovoreNaZadatke(t *testing.T) {
	dan := vdDan(time.March, 10)
	bezDuznosti := vdPperic()
	for ime, u := range map[string]*models.User{"vodočuvar": vdVodocuvar(), "bez zaduženja": bezDuznosti} {
		o := novaOkolinaVodocuvara(t)
		o.vs.sad = func() time.Time { return dan.Add(12 * time.Hour) }
		zadano := dan.Add(-24 * time.Hour)
		for _, z := range []*models.Zadatak{
			{ID: "zakljucen", UserID: u.ID.String(), Tekst: "Pokosi krunu nasipa", Zadao: "Ana Anić", Status: models.ZadatakObavljen},
			{ID: "tudji", UserID: "netko-drugi", Tekst: "Tuđi zadatak", Zadao: "Ana Anić", Status: models.ZadatakObavljen},
		} {
			z.Sektor, z.AreaID, z.ZadanoAt = "P", 1, zadano
			if err := o.vs.repo.SaveZadatak(t.Context(), z); err != nil {
				t.Fatal(err)
			}
		}
		unos := vdUnos("obilazak nasipa")
		unos.Od = "sedam"
		unos.Zadaci = map[string]UnosZadatka{"zakljucen": {Status: models.ZadatakOdbacen, Obavljeno: "kosilica u kvaru"}, "tudji": {Status: models.ZadatakObavljen, Obavljeno: "x"}, "nema ga": {}}
		l := o.vs.ListSUpisanim(t.Context(), u, dan, unos)
		if l.ID != "" || l.UserID != u.ID.String() || l.Ime != u.FullName || !istiDan(l.Datum, dan) || l.Od != "sedam" || l.Opis != "obilazak nasipa" {
			t.Errorf("%s: %+v", ime, l)
		}
		if len(l.Zadaci) != 1 || l.Zadaci[0].Tekst != "Pokosi krunu nasipa" || l.Zadaci[0].Status != models.ZadatakOdbacen || l.Zadaci[0].Obavljeno != "kosilica u kvaru" {
			t.Errorf("%s, zadaci: %+v", ime, l.Zadaci)
		}
		if uBazi, err := o.vs.repo.ZaDan(t.Context(), u.ID.String(), dan); err != nil || uBazi != nil {
			t.Errorf("%s: vraćanje obrasca spremilo je list: %+v %v", ime, uBazi, err)
		}
	}
}
