package novilanac

import (
	"math"
	"sort"
	"time"

	"gocop/internal/models"
	"gocop/internal/prognoza"
)

// prekoRubaCm je koliko se krivulja smije čitati izvan svojeg raspona.
const prekoRubaCm = models.ProsirenjeKrivuljeCm

// Krivulje se čitaju kao pri učenju modela: na djeliće centimetra, s vrijednošću
// na rubu najviše 20 cm preko njega. Zato ne idu kroz models.HQKrivulja, koja
// čita cijele centimetre.

// krivuljeLetve su sve krivulje jedne letve, najnovija prva, i njihovi obrati.
type krivuljeLetve struct {
	sve    []models.HQKrivulja
	obrati map[string]obrat // po danu od kojeg krivulja vrijedi
}

// obrat je krivulja čitana od protoka prema vodostaju, u koracima od 1 cm.
type obrat struct{ protok, razina []float64 }

// krivuljePo su krivulje svih letava, za račun u odzivu.
type krivuljePo map[string]*krivuljeLetve

// Protok je protok pri vodostaju u cm; NaN kad krivulje nema ili ondje ne vrijedi.
func (k krivuljePo) Protok(letva string, sat int, razina float64) float64 {
	_, x := k.nadji(letva, sat)
	return protokKrivulje(x, razina)
}

// Vodostaj je razina u cm pri kojoj je protok toliki; NaN kad se ne zna.
func (k krivuljePo) Vodostaj(letva string, sat int, protok float64) float64 {
	l, x := k.nadji(letva, sat)
	if x == nil || math.IsNaN(protok) {
		return math.NaN()
	}
	o, ima := l.obrati[x.VrijediOd]
	if !ima {
		o = obrni(x)
		if l.obrati == nil {
			l.obrati = map[string]obrat{}
		}
		l.obrati[x.VrijediOd] = o
	}
	return o.vodostaj(protok)
}

func (k krivuljePo) nadji(letva string, sat int) (*krivuljeLetve, *models.HQKrivulja) {
	l := k[letva]
	if l == nil {
		return nil, nil
	}
	x := prognoza.KrivuljaZa(l.sve, time.Unix(int64(sat)*3600, 0))
	if x == nil || len(x.Odsjecci) == 0 {
		return l, nil
	}
	return l, x
}

func protokKrivulje(k *models.HQKrivulja, razina float64) float64 {
	if k == nil || math.IsNaN(razina) {
		return math.NaN()
	}
	o := odsjecak(k, razina)
	if o == nil {
		return math.NaN()
	}
	h := razina / 100
	if o.Oblik == models.OblikPotencija {
		return o.P1*math.Pow(max(h+o.P3, 0), o.P2) + o.P4
	}
	return o.P1*h*h + o.P2*h + o.P3
}

// odsjecak je prvi dio krivulje koji sadrži razinu, a malo preko ruba rubni dio.
func odsjecak(k *models.HQKrivulja, razina float64) *models.HQOdsjecak {
	for i, o := range k.Odsjecci {
		if razina >= float64(o.OdCm) && razina <= float64(o.DoCm) {
			return &k.Odsjecci[i]
		}
	}
	dolje, gore, _ := k.Raspon()
	switch {
	case razina < float64(dolje) && razina >= float64(dolje-prekoRubaCm):
		return &k.Odsjecci[0]
	case razina > float64(gore) && razina <= float64(gore+prekoRubaCm):
		return &k.Odsjecci[len(k.Odsjecci)-1]
	}
	return nil
}

// obrni ispiše krivulju od najniže do najviše razine. Gdje protok uz vodu ne
// raste, ostaje zadnji najveći, a uz isti protok stoji srednja razina.
func obrni(k *models.HQKrivulja) obrat {
	var o obrat
	dolje, gore, _ := k.Raspon()
	naj, istih := math.Inf(-1), 0.0
	for cm := dolje - prekoRubaCm; cm <= gore+prekoRubaCm; cm++ {
		q := protokKrivulje(k, float64(cm))
		if math.IsNaN(q) {
			continue
		}
		if z := len(o.protok) - 1; z >= 0 && q <= naj {
			o.razina[z] = (o.razina[z]*istih + float64(cm)) / (istih + 1)
			istih++
			continue
		}
		naj, istih = q, 1
		o.protok, o.razina = append(o.protok, q), append(o.razina, float64(cm))
	}
	return o
}

func (o obrat) vodostaj(protok float64) float64 {
	i := sort.SearchFloat64s(o.protok, protok)
	switch {
	case i == len(o.protok):
		return math.NaN()
	case o.protok[i] == protok:
		return o.razina[i]
	case i == 0:
		return math.NaN()
	}
	udio := (protok - o.protok[i-1]) / (o.protok[i] - o.protok[i-1])
	return o.razina[i-1] + udio*(o.razina[i]-o.razina[i-1])
}
