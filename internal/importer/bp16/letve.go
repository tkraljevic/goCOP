package bp16

import (
	"context"
	"fmt"
	"time"

	"gocop/internal/models"
)

// uvozOcitanja vodi očitanja jednog uvoza od retka evidencije do upisa u
// serijama po 1000
type uvozOcitanja struct {
	ctx       context.Context
	deps      Deps
	rep       *Report
	kote      map[string]bool                    // letve koje vode kotu u cm n. m.
	objekti   map[string]models.Structure        // objekti iz evidencije, s letvama
	postojeca map[string]bool                    // već uvezena očitanja
	letve     map[string]string                  // naziv i šifra letve po oznaci, za tablicu
	nazivi    map[string]string                  // naziv vodomjera u BP16 po oznaci letve
	zauzeto   map[trenutakLetve][]models.Reading // vodostaji koje je ovaj uvoz već uzeo za upis
	odbaceno  map[string]map[int64]bool          // trenuci odbačenih vodostaja po letvi (odbacenoNaLetvi)
	serija    []models.Reading
	udjeliIz  [][]udio // retci tablice za očitanja serije, istim redom
}

// dodaj pripremi očitanje za upis, a punu seriju odmah upiše
func (u *uvozOcitanja) dodaj(rd models.Reading) error {
	u.rep.Fetched++
	udjeli := u.udjeli(&rd)
	for _, d := range udjeli {
		d.redak.Procitano++
	}
	if novo, err := u.novo(&rd, udjeli); err != nil || !novo {
		return err
	}
	if !u.samoNaLetve(&rd) {
		return nil
	}
	u.zauzmi(rd)
	u.serija, u.udjeliIz = append(u.serija, rd), append(u.udjeliIz, udjeli)
	if len(u.serija) >= 1000 {
		return u.upisi()
	}
	return nil
}

// upisi upisuje pripremljenu seriju i pribraja upisana izvješću. Serija je
// jedna transakcija: pala je poništena cijela, pa se broji tek nakon
// uspjelog upisa. Pregled ne upisuje ništa, ali broji kao da upisuje: bez
// zapisa koje bi provjera raspona odbacila.
func (u *uvozOcitanja) upisi() error {
	serija, udjeli := u.serija, u.udjeliIz
	u.serija, u.udjeliIz = nil, nil
	if len(serija) == 0 {
		return nil
	}
	upisano := 0
	if !u.deps.DryRun {
		var err error
		if upisano, err = u.deps.Readings.UveziPrekoObjekta(u.ctx, serija); err != nil {
			return err
		}
	}
	prolazi := u.prebroji(serija, udjeli, time.Now())
	if u.deps.DryRun {
		upisano = prolazi
	}
	u.rep.Inserted += upisano
	return nil
}

// prebroji pribraja izvješću vrijednosti izvan raspona, zapise koji zato
// nisu upisani i, u tablicu, ono što je upisano. Raspon ocjenjuje istim
// pravilom kao upis (OcistiOcitanje), pa pregled daje iste brojeve kao uvoz.
// Vraća koliko očitanja prolazi.
func (u *uvozOcitanja) prebroji(serija []models.Reading, udjeli [][]udio, sada time.Time) (prolazi int) {
	for i, rd := range serija {
		odbacene, upisati := models.OcistiOcitanje(&rd, u.kote[rd.StationID], sada)
		u.rep.IzvanRaspona += len(odbacene)
		if !upisati {
			u.rep.Odbaceno++
			continue
		}
		prolazi++
		upisan(&rd, udjeli[i])
	}
	return prolazi
}

// samoNaLetve makne s očitanja objekta vodostaj strane koja u goCOP-u nema
// letvu: vodostaj stoji samo na letvi (Odluke (29. 11. 2026.), 1), a na koju
// bi letvu išao, uvoz ne nagađa. Javlja ima li očitanje poslije toga još
// nešto za upis.
func (u *uvozOcitanja) samoNaLetve(rd *models.Reading) bool {
	st, objekt := u.objekti[rd.StructureID]
	if !objekt {
		return true
	}
	gore := u.makniBezLetve(&rd.LevelCm, st.StationID, nazivStrane(st, false))
	dolje := u.makniBezLetve(&rd.Level2Cm, st.StationDownID, nazivStrane(st, true))
	if !gore && !dolje || nosiPodatke(*rd) {
		return true
	}
	u.rep.Prazno++
	return false
}

// makniBezLetve makne vodostaj kad strana nema letvu i broji ga pod nazivom
// strane
func (u *uvozOcitanja) makniBezLetve(cm **int, letva, strana string) bool {
	if *cm == nil || letva != "" {
		return false
	}
	*cm = nil
	u.rep.BezLetve[strana]++
	return true
}

// nazivStrane je objekt sa stranom na kojoj je letva: ustava ima uzvodnu i
// nizvodnu, a crpna stanica unutarnju i vanjsku
func nazivStrane(st models.Structure, druga bool) string {
	strane := [2]string{"uzvodno", "nizvodno"}
	if st.IsPumpingStation() {
		strane = [2]string{"unutarnja strana", "vanjska strana"}
	}
	if druga {
		return st.Name + " (" + strane[1] + ")"
	}
	return st.Name + " (" + strane[0] + ")"
}

// opisBezLetve je dio sažetka o vodostajima bez letve; prazan kad ih nema
func (r Report) opisBezLetve() string {
	n := 0
	for _, broj := range r.BezLetve {
		n += broj
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(", vodostaja bez letve u goCOP-u %d (zapisa bez ičega drugog %d)", n, r.Prazno)
}
