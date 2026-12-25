package bp16

import (
	"errors"
	"slices"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// Vodostaj uređaja koji je u goCOP-u označen kao kriv ili rukom uklonjen ne
// vraća se: stara evidencija ima svoj prijepis istog očitanja
// („Telemetrija”), a kvar bi se njime vratio u prognozu, arhivu i učenje.

// krivaPolja su razlozi zapisa o odbačenim očitanjima koji govore o
// vodostaju. Očitanje odbačeno jer je stiglo unaprijed nije krivo, a
// temperatura, protok i kiša ne govore ništa o vodostaju.
var krivaPolja = []string{models.PoljeKvar, models.PoljeSkok, models.PoljeVodostaj, models.PoljeKota,
	models.PoljeIznadNajviseg, models.PoljeIspravakVodostaja}

// krivoNaLetvi javlja da je vodostaj uređaja za trenutak očitanja rd u
// goCOP-u označen kao kriv: odbačen je i o tome postoji zapis, ili ga je
// netko ispraznio ili obrisao, što se vidi iz knjige. Samo očitanje bez
// vodostaja nije dokaz, jer uređaj zna javiti samo temperaturu, kišu, led
// ili protok. Ručno očitanje nije vrijednost uređaja, pa za njega to ne
// vrijedi.
func (u *uvozOcitanja) krivoNaLetvi(letva string, rd *models.Reading) (bool, error) {
	if !sUredjaja(rd.Source) || !rd.HasLevel() {
		return false, nil
	}
	odbaceno, err := u.odbacenoNaLetvi(letva)
	return odbaceno[rd.MeasuredAt.Unix()], err
}

// krivVodostaj javlja da zapis o odbačenom znači kriv vodostaj uređaja.
// Nemoguća vrijednost iz same evidencije BP16 to ne znači: kad se ondje
// ispravi, treba se upisati.
func krivVodostaj(z models.OdbacenaVrijednost) bool {
	izEvidencije := z.Izvor == models.ReadingOriginBP16 && (z.Polje == models.PoljeVodostaj || z.Polje == models.PoljeKota)
	return slices.Contains(krivaPolja, z.Polje) && !izEvidencije
}

// odbacenoNaLetvi su trenuci za koje je vodostaj uređaja na letvi odbačen
// kao kriv ili rukom uklonjen. Čitaju se jednom po letvi.
func (u *uvozOcitanja) odbacenoNaLetvi(letva string) (map[int64]bool, error) {
	if trenuci, ima := u.odbaceno[letva]; ima {
		return trenuci, nil
	}
	zapisi, err := u.deps.Readings.OdbaceneOd(u.ctx, models.Reading{StationID: letva}.GaugeKey(), time.Time{})
	uklonjeni, greska := u.deps.Readings.UklonjeniVodostaji(u.ctx, letva)
	if err = errors.Join(err, greska); err != nil {
		return nil, err
	}
	trenuci := map[int64]bool{}
	for _, rd := range uklonjeni {
		trenuci[rd.MeasuredAt.Unix()] = true
	}
	for _, z := range zapisi {
		if krivVodostaj(z) {
			trenuci[z.Kad.Unix()] = true
		}
	}
	u.odbaceno[letva] = trenuci
	return trenuci, nil
}

// mjesto je što letva već ima za trenutak očitanja: drugo očitanje
// (zauzeto, s vodostajem cm), uvezeno očitanje koje je u goCOP-u obrisano
// ili je vodostaj uređaja kriv (krivoNaLetvi)
type mjesto struct {
	zauzeto, obrisano, krivo bool
	cm                       *int
}

func (m mjesto) slobodno() bool { return !m.zauzeto && !m.obrisano && !m.krivo }

// imaDrugo javlja da je na mjestu nešto što nije došlo iz BP16
func (m mjesto) imaDrugo() bool { return m.zauzeto || m.krivo }

// neUpisuje broji vodostaj koji se ne upisuje, po razlogu
func (u *uvozOcitanja) neUpisuje(d udio, kad time.Time, bp16 *int, m mjesto) {
	switch {
	case m.krivo:
		u.rep.Krivo++
		d.redak.Krivo++
	case m.obrisano:
		u.rep.Obrisano++
		d.redak.Obrisano++
		u.rep.ObrisaniTrenuci = append(u.rep.ObrisaniTrenuci, d.redak.Naziv+", "+tekstTrenutka(kad)+": BP16 "+iliCrtica(tekstBroja(bp16)))
	default:
		u.istiTrenutak(d, kad, bp16, m.cm)
	}
}

// uArhivi javlja da goCOP očitanje uređaja za taj trenutak čuva samo u
// arhivi; njegova vrijednost se ne čita
func uArhivi(letva string, rd *models.Reading) bool {
	return sUredjaja(rd.Source) && repository.ImaZaboravljenih(letva, rd.MeasuredAt, rd.MeasuredAt)
}
