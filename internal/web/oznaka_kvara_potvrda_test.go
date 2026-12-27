package web

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/repository"
)

// Potvrda brisanja otvorene oznake kvara mora upozoriti da druga oznaka
// pokriva dio istog vremena, i u popisu oznaka i u okviru otvorene oznake.
// Test pokriva sva tri stanja: preklapanje postoji, preklapanja nema i baza
// oznaka je nečitljiva (zatvorena).
func TestPotvrdaBrisanjaOtvoreneOznakeKojuPokrivaDruga(t *testing.T) {
	const pokrivaJednu = "Uređaj nije bio u kvaru? Oznaka se briše. Dio istog vremena pokriva druga oznaka kvara, pa prognoza ta očitanja i dalje ne uzima."
	const pokrivaVise = "Uređaj nije bio u kvaru? Brišu se sve otvorene oznake (2). Dio istog vremena pokriva druga oznaka kvara, pa prognoza ta očitanja i dalje ne uzima."
	const samaJedna = "Uređaj nije bio u kvaru? Oznaka se briše, a prognoza opet uzima sva njegova očitanja, i ona iz vremena oznake."

	// 1. Jedinična provjera popisOznaka: otvorena koja se preklapa sa zatvorenom dobiva PokrivaDruga=true
	sada := time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC)
	kraj := sada.Add(-2 * time.Hour)
	zatvorena := models.KvarUredjaja{ID: "z", Od: sada.Add(-6 * time.Hour), Do: &kraj}
	otvPreklapa := models.KvarUredjaja{ID: "o1", Od: kraj.Truncate(time.Hour)}
	otvKasnije := models.KvarUredjaja{ID: "o2", Od: kraj.Add(time.Hour)}

	rPreklapa := popisOznaka([]models.KvarUredjaja{otvPreklapa, zatvorena}, sada)
	if !rPreklapa[0].PokrivaDruga || !rPreklapa[1].PokrivaDruga {
		t.Errorf("otvorena koja se preklapa sa zatvorenom mora imati PokrivaDruga=true: %+v", rPreklapa)
	}
	rOdvojeno := popisOznaka([]models.KvarUredjaja{otvKasnije, zatvorena}, sada)
	if rOdvojeno[0].PokrivaDruga || rOdvojeno[1].PokrivaDruga {
		t.Errorf("otvorena sat poslije zatvorene ne smije imati PokrivaDruga=true: %+v", rOdvojeno)
	}

	// 2. Stranica letve s okvirom otvorene oznake i popisom:
	//    (a) otvorena bez preklapanja -> dosadašnje pitanje
	//    (b) otvorena s preklapanjem sa zatvorenom -> i okvir i popis javljaju da druga oznaka pokriva dio vremena
	//    (c) dvije otvorene uz zatvorenu -> okvir javlja za sve otvorene + druga pokriva, popis čuva DrugaOtvorena
	k := &kvaroviSPamcenjem{kvaroviZadani: kvaroviZadani{stanje: map[string]*plato.Kvar{}}}
	p, uPrognozi, repo := postavaOznake(t, k)
	ctx := context.Background()
	stranica := func() string {
		return kaoKorisnik(p.mux, http.MethodGet, "/readings/station/"+uPrognozi.ID.String(), nil, true).Body.String()
	}

	od := time.Now().Add(-5 * time.Hour).Truncate(time.Hour)
	prva := models.KvarUredjaja{Letva: uPrognozi.Code, Od: od, Oznacio: "Ana Anić"}
	if err := repo.Oznaci(ctx, &prva, time.Now()); err != nil {
		t.Fatal(err)
	}
	k.stanje[uPrognozi.Code] = &plato.Kvar{Vrsta: plato.Zaglavljen, Od: prva.Od, Traje: true,
		Oznaka: &plato.Oznaka{ID: prva.ID, Od: prva.Od, Oznacio: prva.Oznacio}}

	if s := stranica(); strings.Contains(s, pokrivaJednu) || strings.Count(s, samaJedna) != 2 {
		t.Errorf("otvorena bez preklapanja: očekivana dosadašnja potvrda u okviru i popisu")
	}

	// Zatvori prvu pa otvori novu u njezinu satu zatvaranja (preklapanje!)
	if _, err := repo.Zatvori(ctx, prva.ID, "Ana Anić", "aanic", time.Now()); err != nil {
		t.Fatal(err)
	}
	zat, err := repo.Kvar(ctx, prva.ID)
	if err != nil || zat == nil || zat.Do == nil {
		t.Fatalf("zatvorena prva: %+v %v", zat, err)
	}
	druga := models.KvarUredjaja{Letva: uPrognozi.Code, Od: zat.Do.Truncate(time.Hour), Oznacio: "Pero Perić"}
	if err := repo.Oznaci(ctx, &druga, time.Now()); err != nil {
		t.Fatal(err)
	}
	k.stanje[uPrognozi.Code] = &plato.Kvar{Vrsta: plato.Zaglavljen, Od: druga.Od, Traje: true,
		Oznaka: &plato.Oznaka{ID: druga.ID, Od: druga.Od, Oznacio: druga.Oznacio}}

	if s := stranica(); strings.Count(s, pokrivaJednu) != 3 || strings.Contains(s, samaJedna) {
		t.Errorf("otvorena s preklapanjem (okvir + 2 u popisu): očekivano 3x pokrivaJednu, dobiveno %d (sama=%d)",
			strings.Count(s, pokrivaJednu), strings.Count(s, samaJedna))
	}

	// Dodaj drugu otvorenu (kao iz razmjene) -> okvir ima pokrivaVise, popis za obje otvorene ima DrugaOtvorena
	if _, err := p.baza.Exec(`INSERT INTO kvarovi_uredjaja (id, letva, od, razlog, oznacio, oznacio_id, zatvorio, zatvorio_id, created_at, updated_at)
		VALUES (?, ?, ?, '', 'Ivo Ivić', 'iivic', '', '', ?, ?)`,
		uuid.NewString(), uPrognozi.Code, druga.Od.UTC(), time.Now().UTC(), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	sVise := stranica()
	if !strings.Contains(sVise, pokrivaVise) {
		t.Error("okvir s 2 otvorene koje se preklapaju sa zatvorenom ne daje poruku za više otvorenih")
	}
	if strings.Count(sVise, "Briše se samo ova oznaka. Uređaj ostaje označen") != 2 {
		t.Error("popis s 2 otvorene mora zadržati poruku DrugaOtvorena")
	}

	// 3. Zatvorena baza oznaka kvara -> procitaneOznake javlja (nil, false), stranica se ne ruši
	zatBaza, err := db.BazaIzPredloska(filepath.Join(t.TempDir(), "zatvorena-kvar.db"))
	if err != nil {
		t.Fatal(err)
	}
	repoZat := repository.NewKvarUredjajaRepository(zatBaza, nil)
	_ = zatBaza.Close()
	hZat := &ReadingsHandler{}
	hZat.SetOznakeKvara(func() *repository.KvarUredjajaRepository { return repoZat }, nil)
	if oz, ok := hZat.procitaneOznake(ctx, uPrognozi); ok || oz != nil {
		t.Errorf("zatvorena baza oznaka: oz=%v ok=%v", oz, ok)
	}
}
