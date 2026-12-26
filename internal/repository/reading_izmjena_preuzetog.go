package repository

import (
	"context"
	"database/sql"

	"gocop/internal/models"
)

// Izmjena preuzetog očitanja u obrascu ili tablicom CSV (Odluke (23. 12.
// 2026.)). Vodostaj koji je čovjek promijenio vrijedi, a program ga više ne
// ispravlja po ručnom očitanju. Zato izmjena ostavlja isti trag kao ispravak
// preuzetih očitanja (IspraviPreuzeta): stari vodostaj i vrijednost mjernog
// uređaja su u tragu, a na očitanju vrijednosti uređaja više nema. Izmjena
// koja vodostaj ne dira trag ne ostavlja.

// izmijeniNaLetvi mijenja očitanje koje nije s objekta.
func (r *ReadingRepository) izmijeniNaLetvi(ctx context.Context, tx *sql.Tx, rd, staro *models.Reading) error {
	novo := *rd
	novo.SirovoCm = staro.SirovoCm
	if promijenioVodostaj(*staro, *rd) {
		novo.SirovoCm = nil
		if istiProtok(*staro, *rd) {
			novo = novo.BezRacunatogProtoka()
		}
		if err := zabiljeziTrag(ctx, tx, r.rec, models.TragIzmjene(*staro, rd.LevelCm), &novo, rd.UpdatedAt); err != nil {
			return err
		}
	}
	_, err := r.prepisi(ctx, tx, &novo)
	return err
}

// promijenioVodostaj javlja da izmjena preuzetom očitanju upisuje drugi
// vodostaj, a ono i dalje stoji kao preuzeto. Očitanje kojem izmjena promijeni
// i način, na primjer u ručno, dalje se računa kao takvo.
func promijenioVodostaj(staro, novo models.Reading) bool {
	return staro.JePreuzeto() && novo.Source == staro.Source && !istiBroj(staro.LevelCm, novo.LevelCm)
}

// istiProtok javlja da izmjena protok nije dirala.
func istiProtok(staro, novo models.Reading) bool {
	return novo.FlowMethod == staro.FlowMethod && istiBroj(staro.FlowM3s, novo.FlowM3s)
}

// istiBroj uspoređuje dvije vrijednosti koje mogu i nedostajati.
func istiBroj[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
