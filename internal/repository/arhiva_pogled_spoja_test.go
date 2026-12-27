package repository

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
	"time"

	"gocop/internal/arhiva"
)

// punaArhivaUSiframa je ista puna arhiva, presložena u oblik šifara kao što
// će je presložiti program: spoj u šiframa, a pod imenom spoj pogled.
func punaArhivaUSiframa(t *testing.T) *ArhivaRepository {
	t.Helper()
	return slozArhivu(t, func(db *sql.DB) error {
		if err := arhiva.PripremiPraznu(db); err != nil {
			return err
		}
		if err := izvrsiNaredbe(db, append(naredbePuneArhive(), `ALTER TABLE spoj RENAME TO spoj_staro`)); err != nil {
			return err
		}
		if err := arhiva.PostaviOblikSifara(db); err != nil {
			return err
		}
		return izvrsiNaredbe(db, []string{
			`INSERT INTO spoj_nizovi (letva, velicina, korak) SELECT DISTINCT letva, velicina, korak FROM spoj_staro`,
			`INSERT INTO spoj_izvori (izvor, vrsta) SELECT DISTINCT izvor, vrsta FROM spoj_staro`,
			`INSERT INTO spoj_s SELECT n.id, s.vrijeme, s.vrijednost, i.id, s.tocnost FROM spoj_staro s
				JOIN spoj_nizovi n ON n.letva = s.letva AND n.velicina = s.velicina AND n.korak = s.korak
				JOIN spoj_izvori i ON i.izvor = s.izvor AND i.vrsta = s.vrsta`,
			`DROP TABLE spoj_staro`,
		})
	})
}

func izvrsiNaredbe(db *sql.DB, naredbe []string) error {
	for _, q := range naredbe {
		if _, err := db.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// Svaki čitač spojenog niza daje isto iz arhive u starom obliku i iz arhive
// u šiframa, gdje je spoj pogled.
func TestCitaciSpojaIstoUObaOblika(t *testing.T) {
	ctx := context.Background()
	stara, nova := punaArhiva(t), punaArhivaUSiframa(t)
	if o, err := arhiva.OblikSpoja(nova.db); err != nil || o != arhiva.OblikSifre {
		t.Fatalf("presložena arhiva nije u šiframa: %d, %v", o, err)
	}
	od, do := time.Unix(satArhive(1950, 1, 1, 0), 0), time.Unix(satArhive(2023, 1, 1, 0), 0)
	citaci := map[string]func(r *ArhivaRepository) any{
		"SpojDosezi": func(r *ArhivaRepository) any { v, err := r.SpojDosezi(ctx, "batina"); return []any{v, err} },
		"SpojZadnje dnevni": func(r *ArhivaRepository) any {
			v, err := r.SpojZadnje(ctx, "batina", "vodostaj", "dnevni")
			return []any{v, err}
		},
		"SpojZadnje satni": func(r *ArhivaRepository) any {
			v, err := r.SpojZadnje(ctx, "batina", "vodostaj", "satni")
			return []any{v, err}
		},
		"SpojRaspon": func(r *ArhivaRepository) any {
			v, err := r.SpojRaspon(ctx, "batina", "vodostaj", "satni", od, do, 100, 0, "")
			return []any{v, err}
		},
		"SpojGodine": func(r *ArhivaRepository) any {
			v, err := r.SpojGodine(ctx, "batina", "vodostaj", "dnevni")
			return []any{v, err}
		},
		"Sazetak": func(r *ArhivaRepository) any { v, err := r.Sazetak(ctx, "batina"); return []any{v, err} },
		"SpojBroj": func(r *ArhivaRepository) any {
			v, err := r.SpojBroj(ctx, "batina", "vodostaj", "dnevni", od, do)
			return []any{v, err}
		},
		"SpojSredina": func(r *ArhivaRepository) any {
			m, s, n, err := r.SpojSredina(ctx, "batina", "vodostaj", od, do)
			return []any{m, s, n, err}
		},
		"SpojNajbolji": func(r *ArhivaRepository) any {
			v, err := r.SpojNajbolji(ctx, "batina", "vodostaj")
			return []any{v, err}
		},
		"SpojOtisak":    func(r *ArhivaRepository) any { n, kad := r.SpojOtisak(ctx, "batina", "vodostaj"); return []any{n, kad} },
		"SatniVodostaj": func(r *ArhivaRepository) any { n, kad := r.SatniVodostaj(ctx, "batina"); return []any{n, kad} },
		"NajviseIzmjereno": func(r *ArhivaRepository) any {
			v, kad, ok := r.NajviseIzmjereno(ctx, "batina")
			return []any{v, kad, ok}
		},
		"GodisnjiVodostaji": func(r *ArhivaRepository) any { v, err := r.GodisnjiVodostaji(ctx, "batina"); return []any{v, err} },
		"GodisnjeVrijednosti": func(r *ArhivaRepository) any {
			v, err := r.GodisnjeVrijednosti(ctx, "batina", "protok")
			return []any{v, err}
		},
		"StanjeLetve": func(r *ArhivaRepository) any { s, err := r.StanjeLetve(ctx, "batina"); return []any{s, err} },
	}
	for ime, citaj := range citaci {
		a, b := citaj(stara), citaj(nova)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%s: stari oblik %+v, šifre %+v", ime, a, b)
		}
	}
	if v, err := stara.SpojDosezi(ctx, "batina"); err != nil || len(v) == 0 {
		t.Fatalf("puna arhiva nema spoja za usporedbu: %v, %v", v, err)
	}
}
