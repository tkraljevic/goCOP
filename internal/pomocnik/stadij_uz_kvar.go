package pomocnik

import (
	"context"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Stadij letve uz kvar mjernog uređaja u alatima (Odluke (23. 12. 2026.),
// „Stadij obrane kad je mjerni uređaj u kvaru”). Uz prag koji je dosegnula
// vrijednost uređaja stoje threshold_status i threshold_note, isti u svim
// alatima. Slučaj se gleda istom funkcijom kao na zaslonima
// (service.KvarLetve.Za). Za razliku od zaslona, alati „nije provjereno”
// pišu i uz izuzetu letvu i na računalu koje kvar ne provjerava, jer model
// inače ne zna da provjere nije bilo.

// StadijKvara je provjera kvara mjernog uređaja za alate
// (service.ProvjeraKvara).
type StadijKvara interface {
	// Trenutno je stanje kvara letve kakvo vidi stranica letve: ručne
	// oznake, kvar koji traje i čekanje ručnog očitanja
	Trenutno(ctx context.Context, st *models.Station) service.KvarLetve
	// BezProvjere je razlog zašto se kvar letve ne provjerava; prazno kad
	// se provjerava
	BezProvjere(ctx context.Context, sifra string) string
	// ZadnjeDobro je zadnje očitanje letve koje diže stadij, a nije pod
	// ručnom oznakom kvara, u zadnjih 14 dana; nil kad ga nema
	ZadnjeDobro(ctx context.Context, stationID string, k service.KvarLetve) *models.Reading
}

// Vrijednosti threshold_status
const (
	// PragIzDobrog: kvar je označio operater, pa je prag iz zadnjeg dobrog
	// očitanja (threshold_from)
	PragIzDobrog = "from_last_good"
	// PragNepotvrden: program je prepoznao kvar ili vrijednosti uređaja
	// čekaju ručno očitanje
	PragNepotvrden = "not_confirmed"
	// PragNeprovjeren: kvar se ne da provjeriti, ne provjerava se na tom
	// računalu ili je letva izuzeta iz provjere
	PragNeprovjeren = "not_checked"
	// PragNepoznat: kvar je označio operater, a dobrog očitanja u zadnjih
	// 14 dana nema, pa se prag ne zna
	PragNepoznat = "not_known"
)

// napomenaBezDobrog je threshold_note uz PragNepoznat.
const napomenaBezDobrog = "mjerni uređaj je u kvaru, a dobrog očitanja u zadnjih 14 dana nema"

// StadijUzKvarJa je stanje praga uz kvar mjernog uređaja. Bez kvara ga
// nema: provjera tada ništa nije potvrdila, samo kvar nije našla.
type StadijUzKvarJa struct {
	ThresholdStatus string     `json:"threshold_status,omitempty"`
	ThresholdNote   string     `json:"threshold_note,omitempty"`
	ThresholdFrom   *time.Time `json:"threshold_from,omitempty"`
}

// kvarLetveZa je stanje kvara letve i razlog zašto se ne provjerava; bez
// provjere kvara (Stadij prazan) sve je bez kvara, a razlog je da ovo
// računalo kvar ne provjerava.
func (iz IzvoriOcitanja) kvarLetveZa(ctx context.Context, st *models.Station) (service.KvarLetve, string) {
	if iz.Stadij == nil {
		return service.KvarLetve{}, service.RazlogRacunaloBezProvjere
	}
	return iz.Stadij.Trenutno(ctx, st), iz.Stadij.BezProvjere(ctx, st.Code)
}

// bezProvjereZa je razlog zašto se kvar letve ne provjerava, za popis
// letava.
func (iz IzvoriOcitanja) bezProvjereZa(ctx context.Context, sifra string) string {
	if iz.Stadij == nil {
		return service.RazlogRacunaloBezProvjere
	}
	return iz.Stadij.BezProvjere(ctx, sifra)
}

// stadijUzKvar je stanje praga u B i C, i „nije provjereno” uz vrijednost
// uređaja na letvi koja se ne provjerava (bez). Ništa kad prag nije
// dosegnut (doseze) ili je očitanje ručno.
func stadijUzKvar(s service.StanjeOcitanja, rd models.Reading, bez string, doseze bool) StadijUzKvarJa {
	if !doseze {
		return StadijUzKvarJa{}
	}
	switch s.Slucaj {
	case service.KvarNepotvrden:
		return StadijUzKvarJa{ThresholdStatus: PragNepotvrden, ThresholdNote: s.Razlog}
	case service.KvarNeprovjeren:
		return StadijUzKvarJa{ThresholdStatus: PragNeprovjeren, ThresholdNote: s.Razlog}
	case service.BezKvara:
		if bez != "" && rd.Source != models.ReadingSourceManual {
			return StadijUzKvarJa{ThresholdStatus: PragNeprovjeren, ThresholdNote: bez}
		}
	}
	return StadijUzKvarJa{}
}

// izDobrog je stanje praga u A: prag je iz zadnjeg dobrog očitanja d, uz
// njegovo vrijeme. Bez d prag se ne zna (PragNepoznat).
func izDobrog(razlog string, d *models.Reading) StadijUzKvarJa {
	if d == nil {
		return StadijUzKvarJa{ThresholdStatus: PragNepoznat, ThresholdNote: napomenaBezDobrog}
	}
	t := d.LocalTime()
	return StadijUzKvarJa{ThresholdStatus: PragIzDobrog, ThresholdNote: razlog, ThresholdFrom: &t}
}

// stadijPopisa je stanje praga zadnjeg očitanja letve na popisu, iz
// stadija uz kvar koji je popisu dao UzKvar (g.Kvar); bez njega
// „nije provjereno” uz vrijednost uređaja na letvi koja se ne provjerava.
func (iz IzvoriOcitanja) stadijPopisa(ctx context.Context, l letvaUzSazetak) StadijUzKvarJa {
	k := l.g.Kvar
	switch {
	case k == nil:
		return stadijUzKvar(service.StanjeOcitanja{}, *l.g.Latest, iz.bezProvjereZa(ctx, l.st.Code), l.g.Phase.InForce())
	case k.Oznacen:
		return izDobrog(k.Razlog, k.Dobro)
	case k.Neprovjereno:
		return StadijUzKvarJa{ThresholdStatus: PragNeprovjeren, ThresholdNote: k.Razlog}
	}
	return StadijUzKvarJa{ThresholdStatus: PragNepotvrden, ThresholdNote: k.Razlog}
}

// neprovjerenoStaro: „provjera ne radi” govori o današnjem stanju, a ne o
// očitanjima starijim od 14 dana, kao na stranici letve.
func neprovjerenoStaro(s service.StanjeOcitanja, rd models.Reading, sad time.Time) bool {
	return s.Slucaj == service.KvarNeprovjeren && sad.Sub(rd.MeasuredAt) > service.ProzorDobrog
}
