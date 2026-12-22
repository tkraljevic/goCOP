package pomocnik

import (
	"context"
	"strings"
	"time"

	"gocop/internal/models"
)

// Natpisi znakova uz letvu, isti kao na stranici Očitanja (kvarUPopisu)
const (
	znakKvara   = "Mjerni uređaj je vjerojatno u kvaru."
	znakDna     = "Voda je vjerojatno ispod dosega mjernog uređaja."
	znakTerena  = "Mjerni uređaj treba ispraviti na terenu."
	znakCekanja = "Mjerni uređaj čeka ručno očitanje."
)

// znakoviUredjaja daje rečenice o mjernom uređaju letve, kao znakovi uz
// letvu na stranici Očitanja: kvar koji traje (ne uz vodomjer ustave ni
// crpne stanice), uređaj koji treba ispraviti na terenu i vrijednosti
// uređaja koje čekaju ručno očitanje. Ispravke i čekanja čita jednom za
// cijeli popis; prazno kad o uređaju nema što reći.
func (iz IzvoriOcitanja) znakoviUredjaja(ctx context.Context, sad time.Time) func(context.Context, letvaUzSazetak) string {
	ispravci := iz.Ocitanja.IspravciTelemetrije(ctx)
	cekanja := iz.Ocitanja.CekanjaRucnog(ctx, sad)
	return func(ctx context.Context, l letvaUzSazetak) string {
		var r []string
		if l.g.Kind != models.StructureKindSluice && l.g.Kind != models.StructureKindPumpingStation {
			if k := iz.kvarLetve(ctx, l.st.Code); k.Active {
				r = append(r, natpisKvara(k)...)
			}
		}
		id := l.st.ID.String()
		if p := ispravci[id]; (models.StanjeIspravka{PomakCm: p}).TrebaTeren() {
			r = append(r, znakTerena, models.OdstupanjeUredjaja(p))
		}
		if c := cekanja[id].Recenica(); c != "" {
			r = append(r, znakCekanja, c)
		}
		return strings.Join(strings.Fields(strings.Join(r, " ")), " ")
	}
}

// natpisKvara je znak kvara kao na stranici: kvar koji je označio operater
// nije „vjerojatno”, a njegova rečenica već kaže da je uređaj u kvaru;
// zaglavljena vrijednost na dnu mjerila je voda ispod dosega
func natpisKvara(k KvarJa) []string {
	switch {
	case k.oznacen:
		return []string{k.Text}
	case k.ProbablyBottom:
		return []string{znakDna, k.Text}
	}
	return []string{znakKvara, k.Text}
}
