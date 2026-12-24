package repository

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"gocop/internal/models"
)

// citajDio čita složeni dio zapisa (JSON u stupcu) u v. Prazan stupac ostavlja
// v kakav jest, a dio koji se ne da pročitati upiše u n pod svojim nazivom.
func citajDio(n *models.Necitljivo, zapis, naziv string, v any) {
	if zapis == "" {
		return
	}
	if err := json.Unmarshal([]byte(zapis), v); err != nil {
		*n = append(*n, naziv)
	}
}

// smijeSePrepisati javlja grešku kad zapis koji je u bazi ima nečitljiv dio, pa
// bi ga upis izbrisao. n i err su ishod čitanja tog zapisa; zapis kojeg još
// nema smije se upisati. Čita se prije transakcije upisa: transakcija koja
// počne čitanjem ne može uvijek prijeći na pisanje.
func smijeSePrepisati(n models.Necitljivo, err error, cega string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("čitanje %s prije upisa: %w", cega, err)
	}
	if len(n) > 0 {
		return n.Greska(cega)
	}
	return nil
}
