package pomocnik

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"gocop/internal/models"
)

// Natpisi znakova uz letvu, isti kao na stranici Očitanja; natpis kvara
// daje models.NatpisKvara
const (
	znakTerena           = "Mjerni uređaj treba ispraviti na terenu."
	znakCekanja          = "Mjerni uređaj čeka ručno očitanje."
	znakSkokova          = "Česti lažni skokovi mjernog uređaja."
	znakSkokovaNepoznato = "Česti lažni skokovi mjernog uređaja nisu provjereni."
)

// znakoviUredjaja daje rečenice o mjernom uređaju letve, kao znakovi uz
// letvu na stranici Očitanja: kvar koji traje (ne uz vodomjer ustave ni
// crpne stanice), česti lažni skokovi, uređaj koji treba ispraviti na
// terenu i vrijednosti uređaja koje čekaju ručno očitanje. Ispravke,
// čekanja i skokove čita jednom za cijeli popis; prazno kad o uređaju nema
// što reći.
func (iz IzvoriOcitanja) znakoviUredjaja(ctx context.Context, sad time.Time) func(context.Context, letvaUzSazetak) string {
	ispravci := iz.Ocitanja.IspravciTelemetrije(ctx)
	cekanja := iz.Ocitanja.CekanjaRucnog(ctx, sad)
	skokovi, errSkokovi := iz.Ocitanja.BrojNedavnihSkokova(ctx, sad.AddDate(0, 0, -models.CestiSkokoviDana))
	if errSkokovi != nil {
		log.Printf("pomoćnik: skokovi letava se ne daju pročitati: %v", errSkokovi)
	}
	return func(ctx context.Context, l letvaUzSazetak) string {
		var r []string
		if nijeObjektVodomjera(l.g.Kind) {
			if k := iz.kvarLetve(ctx, l.st.Code); k.Active {
				r = append(r, natpisKvara(k)...)
			}
			r = append(r, iz.natpisSkokova(ctx, l, skokovi, errSkokovi != nil)...)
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

// nijeObjektVodomjera javlja da letva nije vodomjer ustave ni crpne stanice.
func nijeObjektVodomjera(vrsta string) bool {
	return vrsta != models.StructureKindSluice && vrsta != models.StructureKindPumpingStation
}

// natpisSkokova daje rečenicu o čestim lažnim skokovima letve, istim
// riječima kao na stranici Očitanja; izuzete letve nemaju znaka, a greška
// čitanja kaže da skokovi nisu provjereni.
func (iz IzvoriOcitanja) natpisSkokova(ctx context.Context, l letvaUzSazetak, skokovi map[string]int, greska bool) []string {
	if iz.Kvarovi != nil && iz.Kvarovi.Izuzeta(ctx, l.st.Code) {
		return nil
	}
	if greska {
		return []string{znakSkokovaNepoznato}
	}
	if n := skokovi[kljucSkokova(l)]; n >= models.CestiSkokovi {
		return []string{znakSkokova, fmt.Sprintf("Broj lažnih skokova u zadnjih %d dana: %d.", models.CestiSkokoviDana, n)}
	}
	return nil
}

// kljucSkokova je ključ letve u tablici odbačenih skokova (GaugeSummary.Key).
func kljucSkokova(l letvaUzSazetak) string {
	if l.g.Key != "" {
		return l.g.Key
	}
	return "station:" + l.st.ID.String()
}

// natpisKvara je znak kvara kao na stranici (models.NatpisKvara), uz
// rečenicu kvara. Rečenica kvara koji je označio operater i vode ispod
// dosega već kaže isto što natpis, pa tada stoji sama.
func natpisKvara(k KvarJa) []string {
	if k.oznacen || k.ProbablyBottom {
		return []string{k.Text}
	}
	return []string{models.NatpisKvara(false, false), k.Text}
}
