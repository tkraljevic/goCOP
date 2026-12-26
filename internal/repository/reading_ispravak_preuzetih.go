package repository

// Ispravak preuzetih očitanja kroz pomoćnika (Odluke (10. 12. 2026.)).
// Globalni administrator za odabrane letve i razdoblje uklanja, zamjenjuje
// ili briše vodostaj ili protok preuzetih očitanja, kao naredbe
// -ukloni-kvarove i -ispravi-protoke, ali iz programa koji radi. Ručna,
// rekonstruirana i očitanja objekata ne diraju se. Svaka stara vrijednost
// ide u odbačene kao trag (models.TragIspravka) s brojem, oznakom potvrde i
// očitanjem, pa se ispravak može vratiti (PlanVracanja, Vrati). Sve se
// upisuje verzijom u kanalu očitanja, pa ispravak razmjenom stiže na sva
// računala.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"gocop/internal/models"
)

// Radnje i uvjeti ispravka; imena su ona iz ulaza alata.
const (
	RadnjaUkloni   = "remove"
	RadnjaZamijeni = "replace"
	RadnjaIsprazni = "clear"

	UvjetIzvan   = "out_of_range"
	UvjetSve     = "all"
	UvjetRazlika = "differs_from"
)

// GranicaPravogProtoka: protok drugog izvora ispod ovoga ne potvrđuje da je
// preuzeti protok pročitan krivo (m³/s), kao u naredbi -ispravi-protoke.
const GranicaPravogProtoka = 1000.0

// ErrIspravakZastario: od prijedloga se očitanje promijenilo, pa se ništa
// ne upisuje.
var ErrIspravakZastario = errors.New("očitanje se promijenilo od prijedloga")

// LetvaIspravka je letva iz registra: identifikator i šifra za prikaz.
type LetvaIspravka struct {
	ID, Sifra string
}

// IspravakOcitanja je ono što se traži: koje letve, razdoblje, veličina,
// radnja i uvjet. Izvor su vrijednosti drugog izvora po satu (unix, UTC).
// SamoKrivi je zaštita kod zamjene protoka s DanubeHIS-a: mijenja se samo
// protok pročitan krivo (cijeli broj ispod NajveciKrivProtok), i to samo kad
// drugi izvor kaže barem GranicaPravogProtoka.
type IspravakOcitanja struct {
	Letve             []LetvaIspravka
	Od, Do            time.Time // uključivo
	Protok            bool      // veličina je protok; inače vodostaj
	Radnja, Uvjet     string
	Najmanje, Najvise *float64
	Razlika           float64
	Izvor             map[int64]float64
	SamoKrivi         bool
}

// StavkaIspravka je jedna promjena: očitanje, stara vrijednost i nova; Nova
// nil znači da vrijednost odlazi.
type StavkaIspravka struct {
	ID    string
	Letva string // šifra letve
	Kad   time.Time
	Stara float64
	Nova  *float64
}

// BrojIspravka je ono što se o jednoj letvi kaže u prijedlogu.
type BrojIspravka struct {
	Letva     string
	Zamjena   int // vrijednost se zamjenjuje
	Uklanja   int // vrijednost (ili očitanje) odlazi
	BezIzvora int // ispunjava uvjet, a drugi izvor za taj sat nema vrijednost
	Ostaje    int // očitanja u razdoblju koja se ne diraju
}

// PlanIspravka nalazi što bi ispravak promijenio; ništa ne upisuje.
func (r *ReadingRepository) PlanIspravka(ctx context.Context, isp IspravakOcitanja, podrijetla []string) ([]StavkaIspravka, []BrojIspravka, error) {
	var stavke []StavkaIspravka
	brojevi := make([]BrojIspravka, 0, len(isp.Letve))
	for _, l := range isp.Letve {
		ocitanja, err := r.preuzetaULetvi(ctx, l.ID, isp, podrijetla)
		if err != nil {
			return nil, nil, err
		}
		b := BrojIspravka{Letva: l.Sifra}
		for _, rd := range ocitanja {
			if s, ok := isp.stavka(rd, l.Sifra, &b); ok {
				stavke = append(stavke, s)
			}
		}
		brojevi = append(brojevi, b)
	}
	return stavke, brojevi, nil
}

// preuzetaULetvi čita preuzeta očitanja letve u razdoblju koja imaju
// odabranu veličinu, redom vremena.
func (r *ReadingRepository) preuzetaULetvi(ctx context.Context, letva string, isp IspravakOcitanja, podrijetla []string) ([]models.Reading, error) {
	if len(podrijetla) == 0 {
		return nil, fmt.Errorf("nema podrijetla preuzetih očitanja")
	}
	stupac := "level_cm"
	if isp.Protok {
		stupac = "flow_m3s"
	}
	args := []any{letva, models.ReadingSourceImport, models.QualityReconstructed, isp.Od.UTC(), isp.Do.UTC()}
	for _, p := range podrijetla {
		args = append(args, p)
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+readingColumns+` FROM readings
		WHERE station_id = ? AND source = ? AND quality <> ? AND structure_id = '' AND measured_at BETWEEN ? AND ?
			AND `+stupac+` IS NOT NULL AND origin IN (`+strings.TrimSuffix(strings.Repeat("?, ", len(podrijetla)), ", ")+`)
		ORDER BY measured_at`, args...)
	if err != nil {
		return nil, err
	}
	return procitajOcitanja(rows)
}

// vrijednost je odabrana veličina očitanja.
func (isp IspravakOcitanja) vrijednost(rd models.Reading) float64 {
	if isp.Protok {
		return *rd.FlowM3s
	}
	return float64(*rd.LevelCm)
}

// stavka odlučuje o jednom očitanju i broji ga u b.
func (isp IspravakOcitanja) stavka(rd models.Reading, sifra string, b *BrojIspravka) (StavkaIspravka, bool) {
	stara := isp.vrijednost(rd)
	drugi, imaDrugi := isp.Izvor[rd.MeasuredAt.UTC().Unix()]
	if !isp.ispunjava(stara, drugi, imaDrugi) {
		b.Ostaje++
		return StavkaIspravka{}, false
	}
	s := StavkaIspravka{ID: rd.ID.String(), Letva: sifra, Kad: rd.MeasuredAt.UTC(), Stara: stara}
	if isp.Radnja != RadnjaZamijeni {
		b.Uklanja++
		return s, true
	}
	switch {
	case !imaDrugi:
		b.BezIzvora++
		return s, false
	case drugi == stara:
		b.Ostaje++
		return s, false
	}
	s.Nova = &drugi
	b.Zamjena++
	return s, true
}

// ispunjava kaže zadovoljava li stara vrijednost uvjet ispravka.
func (isp IspravakOcitanja) ispunjava(stara, drugi float64, imaDrugi bool) bool {
	if isp.SamoKrivi && !krivProtok(stara, drugi, imaDrugi) {
		return false
	}
	switch isp.Uvjet {
	case UvjetSve:
		return true
	case UvjetIzvan:
		return isp.izvanRaspona(stara)
	case UvjetRazlika:
		return imaDrugi && math.Abs(stara-drugi) > isp.Razlika
	}
	return false
}

// izvanRaspona: vrijednost je ispod najmanje ili iznad najveće granice
func (isp IspravakOcitanja) izvanRaspona(v float64) bool {
	return (isp.Najmanje != nil && v < *isp.Najmanje) || (isp.Najvise != nil && v > *isp.Najvise)
}

// krivProtok: preuzeti protok je cijeli broj ispod NajveciKrivProtok, a
// drugi izvor za isti sat kaže barem GranicaPravogProtoka.
func krivProtok(stara, drugi float64, imaDrugi bool) bool {
	return stara == math.Trunc(stara) && stara < NajveciKrivProtok && imaDrugi && drugi >= GranicaPravogProtoka
}

// IspraviPreuzeta upisuje stavke u jednoj transakciji, s oznakom potvrde u
// tragu. Svako očitanje čita se iznova: kad ga više nema ili mu vrijednost
// nije ona iz prijedloga, ne upisuje se ništa (ErrIspravakZastario).
func (r *ReadingRepository) IspraviPreuzeta(ctx context.Context, isp IspravakOcitanja, stavke []StavkaIspravka, oznaka string, sada time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, s := range stavke {
		if err := r.ispraviJedno(ctx, tx, isp, s, oznaka, sada); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ispraviJedno provjerava očitanje, upisuje trag i mijenja (ili uklanja)
// vrijednost.
func (r *ReadingRepository) ispraviJedno(ctx context.Context, tx *sql.Tx, isp IspravakOcitanja, s StavkaIspravka, oznaka string, sada time.Time) error {
	rd, err := getReadingTx(ctx, tx, s.ID)
	if err != nil {
		return err
	}
	if err := isp.istoKaoUPrijedlogu(rd, s); err != nil {
		return err
	}
	novo := isp.promijenjeno(*rd, s.Nova)
	brise := isp.Radnja == RadnjaUkloni && !ostajeNesto(novo)
	trag := models.TragIspravka(*rd, isp.Protok, s.Stara, oznaka)
	if !brise {
		trag.Upisano = &models.UpisaniVodostaj{Cm: novo.LevelCm}
	}
	if err := r.tragIspravka(ctx, tx, isp, trag, &novo, sada); err != nil {
		return err
	}
	if brise {
		return r.obrisiUTx(ctx, tx, rd)
	}
	return r.isprazniUTx(ctx, tx, novo, sada)
}

// tragIspravka upisuje trag ispravka. Uz protok vrijedi prvi trag i ne
// vraća se, pa se drugi ne upisuje.
func (r *ReadingRepository) tragIspravka(ctx context.Context, tx *sql.Tx, isp IspravakOcitanja, o models.OdbacenaVrijednost, novo *models.Reading, sada time.Time) error {
	if isp.Protok {
		o.Upisano = nil // samo uz vodostaj
		_, err := zabiljeziOdbacenu(ctx, tx, r.rec, o, sada)
		return err
	}
	return zabiljeziTrag(ctx, tx, r.rec, o, novo, sada)
}

// istoKaoUPrijedlogu: očitanje još postoji i ima vrijednost iz prijedloga
func (isp IspravakOcitanja) istoKaoUPrijedlogu(rd *models.Reading, s StavkaIspravka) error {
	if rd == nil || !isp.ima(*rd) || isp.vrijednost(*rd) != s.Stara {
		return fmt.Errorf("%s, %s: %w", s.Letva, s.Kad.In(models.Zagreb).Format("2. 1. 2006. 15:04"), ErrIspravakZastario)
	}
	return nil
}

// ima: očitanje ima odabranu veličinu.
func (isp IspravakOcitanja) ima(rd models.Reading) bool {
	if isp.Protok {
		return rd.FlowM3s != nil
	}
	return rd.LevelCm != nil
}

// promijenjeno je očitanje s novom vrijednošću odabrane veličine (nil:
// bez nje). Uz vodostaj odlaze vrijednost uređaja prije ispravka i protok
// izračunat krivuljom iz starog vodostaja.
func (isp IspravakOcitanja) promijenjeno(rd models.Reading, nova *float64) models.Reading {
	if isp.Protok {
		rd.FlowM3s, rd.FlowNote = nova, "ispravak preuzetog protoka"
		if nova == nil {
			rd.FlowMethod, rd.FlowNote = "", ""
		}
		return rd
	}
	rd.LevelCm, rd.SirovoCm = nil, nil
	if nova != nil {
		v := int(math.Round(*nova))
		rd.LevelCm = &v
	}
	return rd.BezRacunatogProtoka()
}

// ostajeNesto: očitanje i bez uklonjene vrijednosti nosi vodostaj ili neko
// mjerenje, pa ostaje u bazi.
func ostajeNesto(rd models.Reading) bool {
	return rd.LevelCm != nil || rd.Level2Cm != nil || rd.FlowM3s != nil || imaDrugihMjerenja(&rd)
}
