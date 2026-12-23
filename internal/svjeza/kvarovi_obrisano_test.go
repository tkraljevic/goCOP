package svjeza

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"

	"github.com/google/uuid"
)

// Svi brojevi u ovim provjerama su izmišljeni.

// letvaIzPreuzimanja: letva „proba” 24. 11. ima satna očitanja s HV-a od 0 do
// 23 h, 300 cm i protok, upisana kao pri preuzimanju, s verzijom u knjizi.
func letvaIzPreuzimanja(t *testing.T) (*Ulagac, string, *repository.ReadingRepository) {
	t.Helper()
	u, koren := cvor(t)
	repo := repository.NewReadingRepository(u.Baza, ledger.New(u.Baza, "proba"))
	var sva []models.Reading
	for h := range 24 {
		sva = append(sva, preuzeto(h, 300))
	}
	preuzmi(t, repo, sva...)
	return u, koren, repo
}

// preuzeto je očitanje letve „proba” 24. 11. u h sati kakvo složi
// preuzimanje: isti sat ima uvijek isti identitet.
func preuzeto(h, cm int) models.Reading {
	protok := 1000.0
	rd := javnivodostaji.Ocitanje(&models.Station{}, javnivodostaji.Redak{Kad: zg(2026, 11, 24, h), LevelCm: &cm, FlowM3s: &protok},
		javnivodostaji.Podrijetlo)
	rd.StationID, rd.CreatedAt, rd.UpdatedAt = "st-proba", zg(2026, 11, 24, h), zg(2026, 11, 24, h)
	return rd
}

func preuzmi(t *testing.T, repo *repository.ReadingRepository, ocitanja ...models.Reading) {
	t.Helper()
	if n, err := repo.ImportBatch(context.Background(), ocitanja); err != nil || n != len(ocitanja) {
		t.Fatalf("preuzeto %d od %d: %v", n, len(ocitanja), err)
	}
}

// ulozi uloži sve do ponoći dana d u studenom i vrati ishod.
func ulozi(t *testing.T, u *Ulagac, d int) Ishod {
	t.Helper()
	iz, err := u.Ulozi(zg(2026, 11, d, 1), true, false)
	if err != nil || len(iz.Preskocene) > 0 {
		t.Fatalf("ulaganje %d. 11.: %v %v", d, err, iz.Preskocene)
	}
	return iz
}

// bezSati su zapisi 300 cm od 0 do 23 h 24. 11. (23 do 22 h UTC) bez
// navedenih sati, i ti sati posebno.
func bezSati(sati ...int) (ostaju, izdvojeni []string) {
	for h := range 24 {
		z := zapisiSati((h+23)%24, (h+23)%24, 300)
		if slices.Contains(sati, h) {
			izdvojeni = append(izdvojeni, z...)
		} else {
			ostaju = append(ostaju, z...)
		}
	}
	return ostaju, izdvojeni
}

// Vrijednost koja je već u arhivi izlazi iz nje kad se očitanje u bazi
// obriše (4 i 5 h), kad mu se makne vodostaj (8 h) i kad dobije lošu kakvoću
// (11 h); s njom izlazi i protok koji u bazi više ne stoji. Vrijednost
// ostaje spremljena u nizu kvara. Obrisano očitanje koje izvor ponovno da s
// ispravnom vrijednošću vrati se u arhivu.
func TestObrisanoOcitanjeIzlaziIzArhive(t *testing.T) {
	u, koren, repo := letvaIzPreuzimanja(t)
	ctx := context.Background()
	ulozi(t, u, 25)
	sve, _ := bezSati()
	if v := vrijednostiArhive(t, koren, "proba"); !slices.Equal(v["spoj"], sve) {
		t.Fatalf("prije brisanja: %v", v)
	}
	for _, h := range []int{4, 5} {
		if err := repo.Delete(ctx, preuzeto(h, 300).ID); err != nil {
			t.Fatal(err)
		}
	}
	kasnije := zg(2026, 11, 25, 10)
	izmijeni(t, u, `UPDATE readings SET level_cm = NULL, updated_at = ? WHERE id = ?`, kasnije, preuzeto(8, 300).ID.String())
	izmijeni(t, u, `UPDATE readings SET quality = ?, updated_at = ? WHERE id = ?`, models.QualityUncertain, kasnije, preuzeto(11, 300).ID.String())

	izdana(t, u)
	if iz := ulozi(t, u, 28); !slices.Equal(iz.Kvarovi, []string{"proba"}) {
		t.Errorf("letva se ne gradi iste noći: %v", iz.Kvarovi)
	}
	ostaju, izdvojeni := bezSati(4, 5, 8, 11)
	v := vrijednostiArhive(t, koren, "proba")
	if !slices.Equal(v["spoj"], ostaju) || !slices.Equal(v["hv-uzivo-kvar"], izdvojeni) {
		t.Errorf("poslije brisanja: %v\nželim spoj %v, a izdvojeno %v", v, ostaju, izdvojeni)
	}
	want := []string{"protok 04:00–05:00", "protok 11:00–11:00", "vodostaj 04:00–05:00", "vodostaj 08:00–08:00", "vodostaj 11:00–11:00"}
	if p := razdobljaPopisa(t, koren); !slices.Equal(p, want) {
		t.Errorf("popis %v\nželim %v", p, want)
	}
	if iz := ulozi(t, u, 28); len(iz.Kvarovi) > 0 {
		t.Errorf("popis se mijenja i bez promjene u bazi: %v", iz.Kvarovi)
	}

	// izvor ponovno da obrisane sate, jedan s ispravnom vrijednošću
	ispravno, isto := preuzeto(4, 310), preuzeto(5, 300)
	ispravno.UpdatedAt, isto.UpdatedAt = zg(2026, 11, 28, 10), zg(2026, 11, 28, 10)
	preuzmi(t, repo, ispravno, isto)
	izmijeni(t, u, `UPDATE readings SET quality = '' WHERE quality <> ''`)
	if iz := ulozi(t, u, 29); !slices.Equal(iz.Kvarovi, []string{"proba"}) {
		t.Errorf("vraćeni sati se ne grade: %v", iz.Kvarovi)
	}
	want = []string{"vodostaj 08:00–08:00"}
	if p := razdobljaPopisa(t, koren); !slices.Equal(p, want) {
		t.Errorf("popis poslije ponovnog preuzimanja %v\nželim %v", p, want)
	}
	ostaju, _ = bezSati(8)
	ostaju[4] = "03=310"
	if v := vrijednostiArhive(t, koren, "proba"); !slices.Equal(v["spoj"], ostaju) {
		t.Errorf("poslije ponovnog preuzimanja: %v\nželim %v", v["spoj"], ostaju)
	}
}

// Očitanje koje je baza zaboravila jer ga arhiva drži nema trag brisanja,
// a ono koje vodostaj nikad nije imalo nije ispražnjeno: ostaju u arhivi.
// Ručno očitanje i očitanje koje stablo ne drži ne daju redak.
func TestZaboravljenoOcitanjeOstajeUArhivi(t *testing.T) {
	u, koren, repo := letvaIzPreuzimanja(t)
	ulozi(t, u, 25)
	id := preuzeto(4, 300).ID.String()
	izmijeni(t, u, `DELETE FROM readings WHERE id = ?`, id)
	izmijeni(t, u, `DELETE FROM record_versions WHERE entity_id = ?`, id)
	bez := preuzeto(8, 300).ID.String()
	izmijeni(t, u, `UPDATE readings SET level_cm = NULL, flow_m3s = NULL WHERE id = ?`, bez) // kao da ih izvor nije dao
	rucno := preuzeto(6, 290)
	rucno.ID, rucno.Source = uuid.New(), models.ReadingSourceManual
	polaSata := preuzeto(7, 300)
	polaSata.ID, polaSata.MeasuredAt = uuid.New(), polaSata.MeasuredAt.Add(30*time.Minute)
	preuzmi(t, repo, rucno, polaSata)
	for _, rd := range []models.Reading{rucno, polaSata} {
		if err := repo.Delete(context.Background(), rd.ID); err != nil {
			t.Fatal(err)
		}
	}
	ulozi(t, u, 28)
	if p := razdobljaPopisa(t, koren); len(p) > 0 {
		t.Errorf("popis %v", p)
	}
}

// Kad se stablo letve ili baza ne daju pročitati, upisani retci obrisanih
// očitanja ostaju, a greška se javi.
func TestObrisanoOstajeUzGresku(t *testing.T) {
	u, koren, repo := letvaIzPreuzimanja(t)
	ulozi(t, u, 25)
	if err := repo.Delete(context.Background(), preuzeto(4, 300).ID); err != nil {
		t.Fatal(err)
	}
	ulozi(t, u, 25)
	upisani := popisPrograma(t, koren)
	do := zg(2026, 11, 20, 4)
	drugi := arhiva.KvarPrograma{Letva: "druga", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: do, Do: &do, Razlog: arhiva.RazlogObrisano}
	stari := append(slices.Clone(upisani), drugi,
		arhiva.KvarPrograma{Letva: "proba", Izvor: "hv-uzivo", Velicina: "vodostaj", Od: do, Do: &do, Razlog: arhiva.RazlogSkok},
		arhiva.KvarPrograma{Letva: "proba", Izvor: "letva-hv", Velicina: "vodostaj", Od: do, Do: &do, Razlog: arhiva.RazlogObrisano})
	provjeri := func(kada, greska string, want ...arhiva.KvarPrograma) {
		t.Helper()
		out, err := u.retciObrisanih(stari)
		if err == nil || !strings.Contains(err.Error(), greska) || !slices.EqualFunc(out, want, arhiva.KvarPrograma.IstiUPopisu) {
			t.Errorf("%s: %+v (%v)\nželim %+v", kada, out, err, want)
		}
	}
	put, err := filepath.Glob(filepath.Join(koren, "dunav", "proba", "proba_hv-uzivo_vodostaj_satni_*.csv"))
	if err != nil || len(put) != 1 {
		t.Fatalf("datoteke niza: %v %v", put, err)
	}
	if err := os.WriteFile(put[0], []byte("vrijeme;vodostaj\nnije vrijeme;300\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	provjeri("nečitljivo stablo", "obrisana očitanja letve proba", upisani...)

	izmijeni(t, u, `UPDATE record_versions SET payload = json_set(payload, '$.measured_at', 'sutra') WHERE archived = 1`)
	provjeri("krivo vrijeme u tragu", "sutra", append(slices.Clone(upisani), drugi)...)
	izmijeni(t, u, `UPDATE record_versions SET payload = json_remove(payload, '$.measured_at') WHERE archived = 1`)
	provjeri("trag bez vremena", "converting NULL", append(slices.Clone(upisani), drugi)...)
	izmijeni(t, u, `DELETE FROM record_versions WHERE archived = 1`)
	izmijeni(t, u, `UPDATE readings SET measured_at = 'sutra', quality = ? WHERE id = ?`, models.QualityUncertain, preuzeto(5, 300).ID.String())
	provjeri("krivo vrijeme očitanja", "unsupported Scan", append(slices.Clone(upisani), drugi)...)
	_ = u.Baza.Close() // namjerno zatvorena: čitanje baze mora javiti grešku
	provjeri("zatvorena baza", "closed", append(slices.Clone(upisani), drugi)...)
}

func izmijeni(t *testing.T, u *Ulagac, upit string, args ...any) {
	t.Helper()
	if _, err := u.Baza.Exec(upit, args...); err != nil {
		t.Fatal(err)
	}
}

// razdobljaPopisa su retci popisa kvarova programa letve „proba”, veličina i
// vrijeme od–do, svi s razlogom obrisanog očitanja.
func razdobljaPopisa(t *testing.T, koren string) []string {
	t.Helper()
	var out []string
	for _, k := range popisPrograma(t, koren) {
		if k.Razlog != arhiva.RazlogObrisano || k.Izvor != "hv-uzivo" || k.Letva != "proba" || k.Napomena != napomenaObrisanog || k.Do == nil {
			t.Errorf("redak %+v", k)
			continue
		}
		out = append(out, k.Velicina+" "+k.Od.In(models.Zagreb).Format("15:04")+"–"+k.Do.In(models.Zagreb).Format("15:04"))
	}
	return out
}
