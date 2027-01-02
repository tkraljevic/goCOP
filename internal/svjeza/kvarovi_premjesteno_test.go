package svjeza

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"

	"github.com/google/uuid"
)

// Svi brojevi u ovim provjerama su izmišljeni.

// dodajDruguLetvu dodaje letvu „druga” u bazu i stablo, na istom kanalu kao
// „proba”.
func dodajDruguLetvu(t *testing.T, u *Ulagac, koren string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(koren, "dunav", "druga"), 0o755); err != nil {
		t.Fatal(err)
	}
	izmijeni(t, u, `INSERT INTO stations (id, code, name, created_at, updated_at)
		VALUES ('st-druga', 'druga', 'Letva druga', datetime('now'), datetime('now'))`)
}

// Premješteno očitanje uređaja izlazi iz arhive stare letve (vodostaj, protok
// i ispravljeni vodostaj) i ulazi u arhivu nove letve. Stara letva dobije
// veliku promjenu i ostaje bez premještenih sati i nakon sažimanja knjige.
func TestPremjestenoOcitanjeIzlaziIzStareLetve(t *testing.T) {
	ctx := context.Background()
	u, koren, repo := letvaIzPreuzimanja(t)
	dodajDruguLetvu(t, u, koren)
	// sati 6 i 7 h imaju i ispravljeni vodostaj
	for _, h := range []int{6, 7} {
		izmijeni(t, u, `UPDATE readings SET level_cm = 320, sirovo_cm = 300 WHERE id = ?`, preuzeto(h, 300).ID.String())
	}
	ulozi(t, u, 25)
	if r := redci(t, koren, "dunav", "proba", "hv-uzivo-ispravljeno", "vodostaj"); len(r) != 2 || r[0].Vrijednost != 320 {
		t.Fatalf("ispravljeni prije premještanja: %+v", r)
	}

	if err := Izdano(u.Baza, []string{"proba"}, 1, zg(2026, 11, 25, 5)); err != nil {
		t.Fatal(err)
	}
	if n, err := repo.PremjestiNaLetvu(ctx, "st-proba", "st-druga"); err != nil || n != 24 {
		t.Fatalf("premještanje: %d, %v", n, err)
	}

	iz := ulozi(t, u, 28)
	if !slices.Contains(iz.Kvarovi, "proba") {
		t.Errorf("stara letva nije u kvarovima: %v", iz.Kvarovi)
	}
	if !velika(t, u, "proba") {
		t.Error("stara letva nije dobila veliku promjenu")
	}
	vStara := vrijednostiArhive(t, koren, "proba")
	if len(vStara["spoj"]) != 0 {
		t.Errorf("stara letva još ima vrijednosti u spoju: %v", vStara["spoj"])
	}
	if r := redci(t, koren, "dunav", "proba", "hv-uzivo-ispravljeno", "vodostaj"); len(r) != 0 {
		t.Errorf("stara letva još ima ispravljeni vodostaj: %+v", r)
	}
	vNova := vrijednostiArhive(t, koren, "druga")
	if len(vNova["spoj"]) != 24 {
		t.Errorf("nova letva nema sva premještena očitanja: %d (%v)", len(vNova["spoj"]), vNova["spoj"])
	}

	// nakon sažimanja knjige premješteni sati ostaju izvan arhive stare letve
	rec := ledger.New(u.Baza, "proba")
	if _, err := rec.Compact(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.PurgeArchived(ctx); err != nil {
		t.Fatal(err)
	}
	ulozi(t, u, 29)
	if v := vrijednostiArhive(t, koren, "proba"); len(v["spoj"]) != 0 {
		t.Errorf("poslije sažimanja knjige stara letva opet ima spoj: %v", v["spoj"])
	}
}

// Kad je premješteno očitanje na novoj letvi potom obrisano prije noćnog
// ulaganja, stara letva svejedno ostaje bez njega.
func TestPremjestenoPaObrisanoIzlaziIzStareLetve(t *testing.T) {
	ctx := context.Background()
	u, koren, repo := letvaIzPreuzimanja(t)
	dodajDruguLetvu(t, u, koren)
	ulozi(t, u, 25)

	if _, err := repo.PremjestiNaLetvu(ctx, "st-proba", "st-druga"); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, preuzeto(4, 300).ID); err != nil {
		t.Fatal(err)
	}
	ulozi(t, u, 28)
	if v := vrijednostiArhive(t, koren, "proba"); len(v["spoj"]) != 0 {
		t.Errorf("stara letva ima spoj: %v", v["spoj"])
	}
}

// Očitanja uvezena iz službene arhive i ona koja dolaze iz datoteke u stablu
// stare letve (u istom nizu s drugom vrijednošću ili u datoteci drugog izvora
// s istom vrijednošću) ne nestaju zato što postoji premješteno očitanje za
// isti sat.
func TestPremjestenoNeMiceSluzbenoNiDatotekuStareLetve(t *testing.T) {
	ctx := context.Background()

	t.Run("službeni niz", func(t *testing.T) {
		u, koren, repo := sluzbenaLetva(t)
		dodajDruguLetvu(t, u, koren)
		uvezi(t, koren, 10, 12) // 305 cm i 1200 m³/s za 10. i 11. 11.
		if _, err := repo.PremjestiNaLetvu(ctx, "st-proba", "st-druga"); err != nil {
			t.Fatal(err)
		}
		ulozi(t, u, 27)
		kad := zg(2026, 11, 10, 5)
		if uPopisu(t, koren, "vituki", "vodostaj", kad, 305) || uPopisu(t, koren, "vituki", "protok", kad, 1200) {
			t.Errorf("službena vrijednost je izdvojena: %+v", popisPrograma(t, koren))
		}
		// sat bez uvezene vrijednosti (300 cm) jest izdvojen
		if !uPopisu(t, koren, "vituki", "vodostaj", zg(2026, 11, 5, 5), 300) {
			t.Errorf("premješteno živo očitanje nije izdvojeno: %+v", popisPrograma(t, koren))
		}
	})

	t.Run("datoteka u stablu stare letve", func(t *testing.T) {
		u, koren, repo := letvaIzPreuzimanja(t)
		dodajDruguLetvu(t, u, koren)
		ulozi(t, u, 25)
		kadIsti := zg(2026, 11, 24, 5)
		kadDrugi := zg(2026, 11, 24, 6)
		// datoteka drugog izvora (letva-hv) u stablu stare letve s istom vrijednošću 300 cm
		if _, err := arhiva.Dopuni(koren, "dunav", "proba", "letva-hv", "vodostaj", "satni",
			[]arhiva.Redak{{Vrijeme: kadIsti.UTC(), Vrijednost: 300}}); err != nil {
			t.Fatal(err)
		}
		// vrijednost u istom nizu hv-uzivo koja dolazi iz datoteke (450 cm), a ne iz premještenog očitanja (300 cm)
		if _, err := arhiva.Dopuni(koren, "dunav", "proba", "hv-uzivo", "vodostaj", "satni",
			[]arhiva.Redak{{Vrijeme: kadDrugi.UTC(), Vrijednost: 450}}); err != nil {
			t.Fatal(err)
		}
		// ispravljeni vodostaj iz datoteke (460 cm), a ne iz premještenog očitanja
		if _, err := arhiva.Dopuni(koren, "dunav", "proba", "hv-uzivo-ispravljeno", "vodostaj", "satni",
			[]arhiva.Redak{{Vrijeme: kadDrugi.UTC(), Vrijednost: 460}}); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.PremjestiNaLetvu(ctx, "st-proba", "st-druga"); err != nil {
			t.Fatal(err)
		}
		ulozi(t, u, 28)
		v := vrijednostiArhive(t, koren, "proba")
		if !slices.Contains(v["spoj"], "04=300") {
			t.Errorf("vrijednost iz datoteke letva-hv je nestala: %v", v)
		}
		if !slices.Contains(v["spoj"], "05=460") {
			t.Errorf("vrijednost iz datoteke hv-uzivo/ispravljeno je nestala: %v", v)
		}
		if uPopisu(t, koren, "letva-hv", "vodostaj", kadIsti, 300) {
			t.Errorf("premješteno je preneseno na letva-hv: %+v", popisPrograma(t, koren))
		}
	})
}

// Starije ručno očitanje (>12 dana) koje je svježa upisala u stablo miče se iz
// stare letve kad se premjesti na drugu, a stara letva dobije veliku promjenu.
// Ručno očitanje iz datoteke u stablu (nije u popisu upisanih) ne nestaje.
func TestPremjestenoStarijeRucnoIzlaziIzStareLetve(t *testing.T) {
	ctx := context.Background()
	u, koren := cvor(t)
	dodajDruguLetvu(t, u, koren)
	repo := repository.NewReadingRepository(u.Baza, ledger.New(u.Baza, "proba"))

	stariDan := zg(2026, 11, 1, 7)
	datotekaDan := zg(2026, 11, 2, 7)
	// ručno očitanje iz datoteke u stablu stare letve (nije ga upisala svježa)
	if _, err := arhiva.Dopuni(koren, "dunav", "proba", IzvorRucnog, "vodostaj", "satni",
		[]arhiva.Redak{{Vrijeme: datotekaDan.UTC(), Vrijednost: 280}}); err != nil {
		t.Fatal(err)
	}
	cm1, cm2 := 215, 290
	r1 := &models.Reading{ID: uuid.New(), StationID: "st-proba", MeasuredAt: stariDan.UTC(),
		LevelCm: &cm1, Source: models.ReadingSourceManual, Origin: models.ReadingOriginGoCOP, Observer: "Ana Anić"}
	r2 := &models.Reading{ID: uuid.New(), StationID: "st-proba", MeasuredAt: datotekaDan.UTC(),
		LevelCm: &cm2, Source: models.ReadingSourceManual, Origin: models.ReadingOriginGoCOP, Observer: "Ana Anić"}
	if err := repo.Create(ctx, r1); err != nil {
		t.Fatal(err)
	}
	// r1 uloži svježa 2. 11., a r2 nikad nije upisala u stablo stare letve
	ulozi(t, u, 2)
	if err := repo.Create(ctx, r2); err != nil {
		t.Fatal(err)
	}
	// pomakni vrijeme stvaranja u prošlost da ne bude jednako updated_at poslije premještanja
	izmijeni(t, u, `UPDATE readings SET created_at = ?, updated_at = ?`, stariDan.UTC(), stariDan.UTC())
	velika(t, u, "proba") // očisti zastavicu velike promjene

	if _, err := repo.PremjestiNaLetvu(ctx, "st-proba", "st-druga"); err != nil {
		t.Fatal(err)
	}
	// ulaganje 25. 11.: stariDan je stariji od 12 dana (prepisRucnih)
	iz := ulozi(t, u, 25)
	if !slices.Contains(iz.Velike, "proba") || !velika(t, u, "proba") {
		t.Errorf("stara letva nije dobila veliku promjenu: %v", iz.Velike)
	}
	rStara := redci(t, koren, "dunav", "proba", IzvorRucnog, "vodostaj")
	if len(rStara) != 1 || !rStara[0].Vrijeme.Equal(datotekaDan.UTC()) || rStara[0].Vrijednost != 280 {
		t.Errorf("stara letva ručna: %+v; želim samo datoteku 280", rStara)
	}
	rNova := redci(t, koren, "dunav", "druga", IzvorRucnog, "vodostaj")
	if len(rNova) != 2 {
		t.Errorf("nova letva nema premještena ručna: %+v", rNova)
	}
}

// Greške pri čitanju premještenih očitanja (pokvaren zapis, nečitljiva baza)
// javljaju se umjesto da se tiho preskoče, a poklapanje brisanja i
// premještanja u istom trenutku ostaje obrisano.
func TestPremjestenoGreskeIPreklop(t *testing.T) {
	ctx := context.Background()
	t.Run("nečitljiv trag premještenog", func(t *testing.T) {
		u, koren, repo := letvaIzPreuzimanja(t)
		dodajDruguLetvu(t, u, koren)
		ulozi(t, u, 25)
		if _, err := repo.PremjestiNaLetvu(ctx, "st-proba", "st-druga"); err != nil {
			t.Fatal(err)
		}
		izmijeni(t, u, `UPDATE readings SET measured_at = 'sutra' WHERE id = ?`, preuzeto(4, 300).ID.String())
		if _, err := u.retciObrisanih(nil); err == nil {
			t.Error("nečitljivo vrijeme premještenog prošlo je bez greške")
		}
	})

	t.Run("greška baze za ispravljeni vodostaj premještenog", func(t *testing.T) {
		u, koren, repo := letvaIzPreuzimanja(t)
		dodajDruguLetvu(t, u, koren)
		izmijeni(t, u, `UPDATE readings SET level_cm = 320, sirovo_cm = 300 WHERE id = ?`, preuzeto(6, 300).ID.String())
		ulozi(t, u, 25)
		if _, err := repo.PremjestiNaLetvu(ctx, "st-proba", "st-druga"); err != nil {
			t.Fatal(err)
		}
		m, err := u.maknuta(nil)
		if err != nil {
			t.Fatal(err)
		}
		izmijeni(t, u, `UPDATE record_versions SET payload = 'nije json' WHERE entity_id = ?`, preuzeto(6, 300).ID.String())
		if err := u.makniIspravljeneObrisanih(m); err == nil {
			t.Error("nečitljiva knjiga u makniIspravljeneObrisanih prošla je bez greške")
		}
	})

	t.Run("greška baze za premješteno ručno", func(t *testing.T) {
		u, koren := cvor(t)
		dodajDruguLetvu(t, u, koren)
		repo := repository.NewReadingRepository(u.Baza, ledger.New(u.Baza, "proba"))
		stariDan := zg(2026, 11, 1, 7)
		cm := 215
		r1 := &models.Reading{ID: uuid.New(), StationID: "st-proba", MeasuredAt: stariDan.UTC(),
			LevelCm: &cm, Source: models.ReadingSourceManual, Origin: models.ReadingOriginGoCOP, Observer: "Ana Anić"}
		if err := repo.Create(ctx, r1); err != nil {
			t.Fatal(err)
		}
		ulozi(t, u, 2)
		izmijeni(t, u, `UPDATE readings SET created_at = ?, updated_at = ?`, stariDan.UTC(), stariDan.UTC())
		if _, err := repo.PremjestiNaLetvu(ctx, "st-proba", "st-druga"); err != nil {
			t.Fatal(err)
		}
		izmijeni(t, u, `UPDATE readings SET measured_at = '1000-los' WHERE id = ?`, r1.ID.String())
		if _, err := u.premjestenaRucna("proba", map[int64]float64{stariDan.Unix(): 215}, zg(2026, 11, 25, 0)); err == nil {
			t.Error("nečitljivo vrijeme ručnog prošlo je bez greške")
		}
		if _, _, err := u.uloziRucna("dunav", "proba", zg(2026, 11, 25, 0), &Ishod{}, new(error)); err == nil {
			t.Error("uloziRucna nije javio grešku premjestenaRucna")
		}
	})

	t.Run("preklop obrisanog i premještenog u popisu", func(t *testing.T) {
		kad := zg(2026, 11, 24, 5)
		tSec := kad.Unix()
		m := &maknutiNiz{
			prazna:      map[int64][]string{},
			obrisana:    map[int64][]string{},
			premjestena: map[int64][]string{},
			popis: []arhiva.KvarPrograma{
				{Od: kad, Do: &kad, Napomena: napomenaPremjestenog},
				{Od: kad, Do: &kad, Napomena: napomenaObrisanog},
			},
		}
		if m.samoPremjesteno(tSec) {
			t.Error("preklop s napomenom obrisanog ne smije biti samoPremjesteno")
		}
		m.popis = m.popis[:1]
		if !m.samoPremjesteno(tSec) || !m.imaPremjestenih() {
			t.Error("redak s napomenom premještenog treba biti samoPremjesteno")
		}
		m.obrisana[tSec] = []string{"id-1"}
		if m.samoPremjesteno(tSec) {
			t.Error("uz trag obrisanog ne smije biti samoPremjesteno")
		}
	})
}
