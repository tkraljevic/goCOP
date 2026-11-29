package service

import (
	"context"
	"fmt"

	"gocop/internal/models"
)

// Sektori i branjena područja koji objekt prate uz matično područje
// (Odluke (29. 11. 2026.), 3). Upisuju se u obrascu objekta, s istim pravom
// kao i ostali podaci objekta, i provjeravaju kao kod letve: nov sektor ili
// područje mora biti u registru, a ono što je objekt već imao ne provjerava
// se ponovo.

// provjeriPracenje sređuje sektore i područja koji objekt prate i traži da
// su novi među njima u registru; staro je objekt prije izmjene (nil za
// novi)
func (s *StructureService) provjeriPracenje(ctx context.Context, st, staro *models.Structure) error {
	st.UrediPracenje()
	sektori, podrucja := st.NovoPracenje(staro)
	return pracenjeURegistru(ctx, s.repo.NepoznatoPracenje, sektori, podrucja, "objekt")
}

// pracenjeURegistru traži da su sektori i područja praćenja u registru
// (nepoznato javlja prvi kojeg nema); sto je ono što prate, za poruku
func pracenjeURegistru(ctx context.Context, nepoznato func(context.Context, []string, []int) (string, error),
	sektori []string, podrucja []int, sto string) error {
	opis, err := nepoznato(ctx, sektori, podrucja)
	if err != nil {
		return err
	}
	if opis != "" {
		return fmt.Errorf("%s nije u registru, pa ne može pratiti %s", opis, sto)
	}
	return nil
}
