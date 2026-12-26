package service

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"gocop/internal/models"
)

// Bez kvara izvješće u 07:00 i list dnevnika biraju isto očitanje kao
// program prije provjere kvara (999fa763), znak po znak, i kad je provjera
// spojena a kvara nema. Jedina je razlika kad su dva očitanja jednako dobra
// po vremenu: prije je odlučivao red iz baze, a sad ručno ide prvo
// (rucnoPrvo). Nizovi su slučajni, sa stalnim sjemenom; vremena, izvori i
// brojevi su izmišljeni.
func TestBezKvaraIsteVrijednostiKaoPrije(t *testing.T) {
	g := rand.New(rand.NewPCG(23, 12))
	sedam := uSat(7, 0)
	pocetak, kraj := danKvara, danKvara.AddDate(0, 0, 1)
	izvori := []string{models.ReadingSourceAutomatic, models.ReadingSourceManual, models.ReadingSourceAutomatic}
	niz := func(od time.Time, raspon time.Duration) []models.Reading {
		rds := make([]models.Reading, g.IntN(12))
		for i := range rds {
			kad := od.Add(time.Duration(g.Int64N(int64(raspon/time.Minute))) * time.Minute)
			if i > 0 && g.IntN(5) == 0 {
				kad = rds[g.IntN(i)].MeasuredAt // isto vrijeme kao neko prije
			}
			rds[i] = ocitanjeKvara(g.IntN(900)-100, kad, izvori[g.IntN(len(izvori))])
			if g.IntN(8) == 0 {
				rds[i].LevelCm = nil
			}
			if g.IntN(10) == 0 {
				rds[i].VrstaBiljeske = models.BiljeskaNepouzdano
			}
		}
		return rds
	}
	bez := []KvarLetve{{}, {provjereno: true}}
	for n := range 3000 {
		rds := niz(uSat(5, 0), 4*time.Hour+time.Minute)
		staro := models.VodostajUIzvjescu{Sat: "07:00", Jedinica: "cm"}
		staroU7(&staro, rucnoPrvo(rds), sedam)
		for _, k := range bez {
			v := models.VodostajUIzvjescu{Sat: "07:00", Jedinica: "cm"}
			vodostajU7(&v, rds, sedam, k)
			if v != staro {
				t.Fatalf("niz %d, izvješće (provjera %v): %+v, prije %+v\n%s", n, k.provjereno, v, staro, opisNiza(rds))
			}
		}
		rds = niz(danKvara.Add(-50*time.Hour), 80*time.Hour)
		prije := staraLetva(ravnica, rucnoPrvo(rds), pocetak, kraj)
		for _, k := range bez {
			if r := vodostajLetve(ravnica, rds, pocetak, kraj, k); fmt.Sprint(r) != fmt.Sprint(prije) {
				t.Fatalf("niz %d, list (provjera %v): %q, prije %q\n%s", n, k.provjereno, r, prije, opisNiza(rds))
			}
		}
	}
}

// rucnoPrvo slaže očitanja tako da stari izbor, koji od jednako dobrih uzme
// prvo, nađe ručno prije uređaja, a nepouzdano ručno zadnje.
func rucnoPrvo(rds []models.Reading) []models.Reading {
	var rucna, uredjaji, nepouzdana []models.Reading
	for _, r := range rds {
		switch {
		case r.Source != models.ReadingSourceManual:
			uredjaji = append(uredjaji, r)
		case r.VrstaBiljeske == models.BiljeskaNepouzdano:
			nepouzdana = append(nepouzdana, r)
		default:
			rucna = append(rucna, r)
		}
	}
	return slices.Concat(rucna, uredjaji, nepouzdana)
}

func opisNiza(rds []models.Reading) string {
	s := ""
	for _, r := range rds {
		cm := "—"
		if r.LevelCm != nil {
			cm = fmt.Sprint(*r.LevelCm)
		}
		s += fmt.Sprintf("%s %s %s\n", r.MeasuredAt.In(models.Zagreb).Format("02.01. 15:04"), cm, r.Source)
	}
	return s
}

// staroU7 je izbor očitanja za izvješće iz 999fa763 (vodostajiU7).
func staroU7(v *models.VodostajUIzvjescu, rds []models.Reading, sedam time.Time) {
	var best *models.Reading
	for i := range rds {
		r := &rds[i]
		if r.LevelCm == nil {
			continue
		}
		if best == nil || razmak(r.MeasuredAt, sedam) < razmak(best.MeasuredAt, sedam) {
			best = r
		}
	}
	if best != nil {
		v.Vrijednost = fmt.Sprintf("%+d", *best.LevelCm)
		v.Sat = best.MeasuredAt.In(models.Zagreb).Format("15:04")
		v.Izvor = "očitanja"
	}
}

// staraLetva je vodostajLetve iz 999fa763.
func staraLetva(st *models.Station, rds []models.Reading, dayStart, to time.Time) []string {
	var best *models.Reading
	for i := range rds {
		r := &rds[i]
		if r.LevelCm == nil || r.MeasuredAt.After(to.UTC()) {
			continue
		}
		if best == nil || r.MeasuredAt.After(best.MeasuredAt) {
			best = r
		}
	}
	if best == nil {
		return nil
	}
	name := st.Name
	if st.Watercourse != "" {
		name = st.Watercourse + " - " + st.Name
	}
	when := ""
	if best.MeasuredAt.Before(dayStart.UTC()) {
		when = " (" + best.MeasuredAt.In(models.Zagreb).Format("02.01.") + ")"
	}
	return []string{fmt.Sprintf("%s: %d cm%s", name, *best.LevelCm, when)}
}
