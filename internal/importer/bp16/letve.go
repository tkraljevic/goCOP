package bp16

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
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
	obrisano  map[trenutakLetve][]models.Reading // uvezeni vodostaji koje je netko u goCOP-u obrisao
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

// vrijeme je trenutak očitanja. Zapis kojem se datum ili vrijeme ne da
// pročitati preskače se i nabroji, a bez vremena se uzima jutarnje
// očitavanje u sedam sati, što izvješće prebroji.
func (u *uvozOcitanja) vrijeme(zbirka string, id int, datum, vrijeme string) (time.Time, bool) {
	kad, err := measured(datum, vrijeme)
	switch {
	case err != nil:
		u.rep.Necitljivi = append(u.rep.Necitljivi, fmt.Sprintf("%s, zapis %d: datum „%s”, vrijeme „%s”", zbirka, id, datum, vrijeme))
	case vrijeme == "":
		u.rep.USedam++
	}
	return kad, err == nil
}

// nepoznato broji stanje ili zapornicu kojih goCOP nema na popisu
func (u *uvozOcitanja) nepoznato(sto string) {
	if sto != "" {
		u.rep.Nepoznata[sto]++
	}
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

// brojBezLetve je koliko vodostaja nema letvu
func (r Report) brojBezLetve() int {
	n := 0
	for _, broj := range r.BezLetve {
		n += broj
	}
	return n
}

// opisBezLetve je dio sažetka o vodostajima bez letve; prazan kad ih nema
func (r Report) opisBezLetve() string {
	n := r.brojBezLetve()
	if n == 0 {
		return ""
	}
	return fmt.Sprintf(", vodostaja bez letve u goCOP-u %d (zapisa bez ičega drugog %d)", n, r.Prazno)
}

// ispisBezLetve nabraja strane objekata bez letve, a u pregledu kaže i da
// upis zbog njih staje
func (r Report) ispisBezLetve(b *strings.Builder) {
	popis(b, "Vodostaji bez letve", brojevi(r.BezLetve))
	if r.DryRun && !r.smijeBezLetve && len(r.BezLetve) > 0 {
		popis(b, "Upozorenje", []string{"dok ima vodostaja bez letve, upis neće krenuti. " + uputaBezLetve})
	}
}

const uputaBezLetve = "Poveži objekt s letvom u goCOP-u (objekt kojeg ondje još nema prvo upiši), pa ponovi naredbu; " +
	"poslije upisa ti se vodostaji više ne dopunjavaju. Ako letve nema, dodaj zastavicu -bp16-bez-letve"

// zaprekaLetve zaustavlja upis dok ima vodostaja bez letve
func (r Report) zaprekaLetve() error {
	if len(r.BezLetve) == 0 {
		return nil
	}
	return fmt.Errorf("vodostaja bez letve u goCOP-u: %d (%s). %s", r.brojBezLetve(), strings.Join(brojevi(r.BezLetve), ", "), uputaBezLetve)
}

// zapamcenIzvor čita svaku zbirku iz izvora jednom
type zapamcenIzvor struct {
	Source
	zbirke map[string][]json.RawMessage
}

func (z zapamcenIzvor) Items(ctx context.Context, ime string) ([]json.RawMessage, error) {
	if zapisi, ima := z.zbirke[ime]; ima {
		return zapisi, nil
	}
	zapisi, err := z.Source.Items(ctx, ime)
	if err == nil {
		z.zbirke[ime] = zapisi
	}
	return zapisi, err
}

// procitajOcitanja čita i provjerava zbirke očitanja. Prije upisa napravi i
// pregled nad istim zapisima, pa upis stane prije prve promjene kad neki
// vodostaj nema letvu: očitanje se uvozi jednom i poslije se ne dopunjava.
func procitajOcitanja(ctx context.Context, src Source, deps Deps) (procitano, []string, error) {
	izvor := zapamcenIzvor{src, map[string][]json.RawMessage{}}
	p, upozorenja, err := procitaj(ctx, izvor, zbirkeOcitanja, false)
	if err != nil || deps.DryRun || deps.BezLetve {
		return p, upozorenja, err
	}
	deps.DryRun, deps.Log = true, nil
	pregled, err := Run(ctx, izvor, deps)
	if err != nil {
		return nil, upozorenja, err
	}
	return p, upozorenja, pregled.zaprekaLetve()
}
