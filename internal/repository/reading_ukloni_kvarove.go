package repository

// Uklanjanje starih kvarova mjernog uređaja (Odluke (5. 12. 2026.)). Provjera
// raspona (8. 10.) i provjera skoka (25. 10.) čiste samo ono što tek stiže;
// što je u bazi već bilo, ostalo je. Uz to raspon i skok ne hvataju kvar koji
// traje satima: šum, dno uređaja, skokovi koji se drže. Jednokratna naredba
// (gocop -ukloni-kvarove) zato uklanja:
//   - preuzeta očitanja s vodostajem izvan općeg raspona, istim zapisom kao
//     novo odbačena (polje vodostaj ili kota);
//   - preuzeta očitanja s vodostajem u zadanim razdobljima kvara, uz granice
//     vrijednosti, zapisom s poljem kvar i vrijednošću u opisu.
// Očitanje se briše verzijom u knjizi, pa nestaje i na računalima koja ga
// imaju; ručna, rekonstruirana i očitanja drugih putova upisa ne diraju se.
// Razdoblja nisu u kodu: zadaje ih datoteka izvan repozitorija.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
)

// KvarNajmanjeDana: razdoblje kvara mora završiti barem toliko dana prije
// pokretanja. Satno preuzimanje čita zadnjih 48 sati i upisuje ono čega nema,
// pa bi očitanje obrisano unutar tog prozora sljedeći krug vratio (Dalj
// 2. 12. 2026.).
const KvarNajmanjeDana = 3

// PraviloKvara je razdoblje letve u kojem je mjerni uređaj bio u kvaru.
type PraviloKvara struct {
	Letva  string    // šifra letve iz registra
	Od, Do time.Time // uključivo
	// Najmanje i Najvise su uključive granice vodostaja u cm; nil je bez
	// granice. Uz njih se uklanja samo dio razdoblja (npr. samo dno uređaja).
	Najmanje, Najvise *int
	Napomena          string
}

// Provjeri odbija pravilo koje bi uklonilo više nego što je mišljeno:
// prazna letva ili razdoblje ne znače „sve”, a razdoblje unutar prozora
// satnog preuzimanja vratilo bi se.
func (p PraviloKvara) Provjeri(sada time.Time) error {
	if strings.TrimSpace(p.Letva) == "" {
		return fmt.Errorf("nema šifre letve")
	}
	if err := p.provjeriRazdoblje(sada); err != nil {
		return err
	}
	if p.Najmanje != nil && p.Najvise != nil && *p.Najvise < *p.Najmanje {
		return fmt.Errorf("najviše je manje od najmanje")
	}
	return nil
}

func (p PraviloKvara) provjeriRazdoblje(sada time.Time) error {
	switch {
	case p.Od.IsZero() || p.Do.IsZero():
		return fmt.Errorf("razdoblje treba i početak i kraj")
	case p.Do.Before(p.Od):
		return fmt.Errorf("kraj je prije početka")
	case p.Do.After(sada.AddDate(0, 0, -KvarNajmanjeDana)):
		return fmt.Errorf("razdoblje mora završiti barem %d dana prije današnjeg, inače bi ga satno preuzimanje vratilo", KvarNajmanjeDana)
	}
	return nil
}

// SkupinaKvara je ono što se uklanja po jednom pravilu ili, kad pravila
// nema, kao očitanja letve izvan općeg raspona.
type SkupinaKvara struct {
	Letva    string        // šifra letve
	Pravilo  *PraviloKvara // nil: izvan općeg raspona
	Broj     int
	Od, Do   time.Time // prvo i zadnje uklonjeno očitanje
	Najmanji int       // najmanja i najveća vrijednost koja odlazi, cm
	Najveci  int
	Tragova  int // novih zapisa u odbacena_ocitanja; samo uz upis
}

func (s *SkupinaKvara) dodaj(rd *models.Reading) {
	v := *rd.LevelCm
	if s.Broj == 0 {
		s.Od, s.Do, s.Najmanji, s.Najveci = rd.MeasuredAt, rd.MeasuredAt, v, v
	}
	if rd.MeasuredAt.Before(s.Od) {
		s.Od = rd.MeasuredAt
	}
	if rd.MeasuredAt.After(s.Do) {
		s.Do = rd.MeasuredAt
	}
	s.Najmanji, s.Najveci = min(s.Najmanji, v), max(s.Najveci, v)
	s.Broj++
}

// kandidatKvara je očitanje koje odlazi i zapisi koji uz njega ostaju.
type kandidatKvara struct {
	rd      *models.Reading
	tragovi []models.OdbacenaVrijednost
	skupina int
}

// UkloniKvarove nalazi preuzeta očitanja izvan općeg raspona i očitanja u
// razdobljima kvara (samo podrijetla iz popisa, tj. preuzeta s javnih
// stranica i telemetrije) i, uz upis, briše ih i ostavlja trag. Bez upisa
// samo javlja što bi uklonio. Ponovno pokretanje nalazi samo ono što je u
// međuvremenu stiglo, pa s istim pravilima ne radi ništa.
func (r *ReadingRepository) UkloniKvarove(ctx context.Context, pravila []PraviloKvara, podrijetla []string, sada time.Time, upisi bool) ([]SkupinaKvara, error) {
	if err := provjeriPravila(pravila, podrijetla, sada); err != nil {
		return nil, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	kandidati, skupine, err := nadjiKvarove(ctx, tx, pravila, podrijetla, sada)
	if err != nil || !upisi {
		return skupine, err
	}
	return skupine, r.ukloniKandidate(ctx, tx, kandidati, skupine, sada)
}

// provjeriPravila odbija prazan popis podrijetla i svako pravilo koje ne
// prolazi Provjeri.
func provjeriPravila(pravila []PraviloKvara, podrijetla []string, sada time.Time) error {
	if len(podrijetla) == 0 {
		return fmt.Errorf("nema podrijetla preuzetih očitanja")
	}
	for i, p := range pravila {
		if err := p.Provjeri(sada); err != nil {
			return fmt.Errorf("pravilo %d (%s): %w", i+1, p.Letva, err)
		}
	}
	return nil
}

// nadjiKvarove skuplja očitanja izvan općeg raspona, pa ona u razdobljima
// kvara; očitanje uzeto jednom ne uzima se opet.
func nadjiKvarove(ctx context.Context, tx *sql.Tx, pravila []PraviloKvara, podrijetla []string, sada time.Time) ([]kandidatKvara, []SkupinaKvara, error) {
	var skupine []SkupinaKvara
	kandidati, err := izvanOpcegRaspona(ctx, tx, podrijetla, sada.AddDate(0, 0, -KvarNajmanjeDana), &skupine)
	uzeti := map[string]bool{}
	for _, k := range kandidati {
		uzeti[k.rd.ID.String()] = true
	}
	for i := 0; err == nil && i < len(pravila); i++ {
		var kk []kandidatKvara
		kk, err = uRazdobljuKvara(ctx, tx, &pravila[i], podrijetla, uzeti, &skupine)
		kandidati = append(kandidati, kk...)
	}
	if err != nil {
		return nil, nil, err
	}
	return kandidati, skupine, nil
}

// ukloniKandidate briše očitanja verzijom u knjizi, za svako upisuje trag i
// potvrđuje transakciju. Uz grešku ništa nije potvrđeno, a brojevi tragova u
// skupinama ne vrijede.
func (r *ReadingRepository) ukloniKandidate(ctx context.Context, tx *sql.Tx, kandidati []kandidatKvara, skupine []SkupinaKvara, sada time.Time) error {
	var err error
	for i := 0; err == nil && i < len(kandidati); i++ {
		k := kandidati[i]
		err = r.obrisiUTx(ctx, tx, k.rd)
		n := 0
		if err == nil {
			n, err = zabiljeziOdbacene(ctx, tx, r.rec, k.tragovi, sada)
		}
		skupine[k.skupina].Tragova += n
	}
	if err == nil {
		err = tx.Commit()
	}
	return err
}

// uvjetPreuzetih ograničava upit na preuzeta očitanja letve s vodostajem:
// ručna i rekonstruirana se ne diraju.
func uvjetPreuzetih(podrijetla []string) (string, []any) {
	args := []any{models.ReadingSourceImport, models.QualityReconstructed}
	for _, p := range podrijetla {
		args = append(args, p)
	}
	return `r.source = ? AND r.quality <> ? AND r.structure_id = '' AND r.level_cm IS NOT NULL
		AND r.origin IN (` + strings.TrimSuffix(strings.Repeat("?, ", len(podrijetla)), ", ") + `)`, args
}

// redIzvanRaspona je preuzeto očitanje izvan općeg raspona i letva uz koju je.
type redIzvanRaspona struct {
	id, sifra string
	kota      int
}

// izvanOpcegRaspona nalazi preuzeta očitanja s vodostajem (ili kotom)
// izvan općeg raspona, starija od granice. Trag je isti kao kad provjera
// raspona odbaci novo očitanje.
func izvanOpcegRaspona(ctx context.Context, tx *sql.Tx, podrijetla []string, granica time.Time, skupine *[]SkupinaKvara) ([]kandidatKvara, error) {
	redovi, err := redoviIzvanRaspona(ctx, tx, podrijetla, granica)
	ids := make([]string, len(redovi))
	for i, x := range redovi {
		ids[i] = x.id
	}
	ocitanja, errCitanja := citajOcitanjaTx(ctx, tx, ids)
	if err := errors.Join(err, errCitanja); err != nil {
		return nil, err
	}
	var out []kandidatKvara
	poLetvi := map[string]int{}
	for _, x := range redovi {
		rd := ocitanja[x.id]
		izvan := izvanRasponaVodostaja(rd, x)
		if len(izvan) == 0 {
			continue // kota letve akumulacije u svom rasponu
		}
		i := skupinaLetve(poLetvi, skupine, x.sifra)
		(*skupine)[i].dodaj(rd)
		out = append(out, kandidatKvara{rd: rd, tragovi: models.OdbaceneVrijednosti(*rd, izvan), skupina: i})
	}
	return out, nil
}

// redoviIzvanRaspona čita preuzeta očitanja s vodostajem izvan općeg
// raspona, starija od granice, redom letve i vremena.
func redoviIzvanRaspona(ctx context.Context, tx *sql.Tx, podrijetla []string, granica time.Time) ([]redIzvanRaspona, error) {
	uvjet, args := uvjetPreuzetih(podrijetla)
	najmanje, najvise := models.RasponVodostaja(false)
	args = append(args, granica.UTC(), najmanje, najvise, najmanje, najvise)
	rows, err := tx.QueryContext(ctx, `SELECT r.id, s.code, s.kota_nm FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE `+uvjet+` AND r.measured_at < ?
			AND (r.level_cm < ? OR r.level_cm > ? OR r.level2_cm < ? OR r.level2_cm > ?)
		ORDER BY s.code, r.measured_at`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []redIzvanRaspona
	for err == nil && rows.Next() {
		var x redIzvanRaspona
		err = rows.Scan(&x.id, &x.sifra, &x.kota)
		out = append(out, x)
	}
	return procitano(out, rows, err)
}

// izvanRasponaVodostaja su vrijednosti očitanja izvan raspona među
// vodostajem, kotom i nizvodnim vodostajem; nil za očitanje kojeg nema.
func izvanRasponaVodostaja(rd *models.Reading, x redIzvanRaspona) []models.IzvanRaspona {
	if rd == nil {
		return nil
	}
	return slices.DeleteFunc(models.VrijednostiIzvanRaspona(*rd, vodiKotu(x.kota, x.sifra)), func(o models.IzvanRaspona) bool {
		return o.Polje != models.PoljeVodostaj && o.Polje != models.PoljeKota && o.Polje != models.PoljeNizvodni
	})
}

// skupinaLetve je redni broj skupine letve izvan općeg raspona; prvi put je
// dodaje.
func skupinaLetve(poLetvi map[string]int, skupine *[]SkupinaKvara, sifra string) int {
	i, ima := poLetvi[sifra]
	if !ima {
		i = len(*skupine)
		poLetvi[sifra] = i
		*skupine = append(*skupine, SkupinaKvara{Letva: sifra})
	}
	return i
}

// citajOcitanjaTx čita očitanja po ID-u; očitanja kojeg više nema nema ni u
// rezultatu.
func citajOcitanjaTx(ctx context.Context, tx *sql.Tx, ids []string) (map[string]*models.Reading, error) {
	out := make(map[string]*models.Reading, len(ids))
	for _, id := range ids {
		rd, err := getReadingTx(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if rd != nil {
			out[id] = rd
		}
	}
	return out, nil
}

// uRazdobljuKvara nalazi preuzeta očitanja letve u razdoblju kvara, unutar
// granica vrijednosti, osim onih koja su već uzeta kao izvan raspona.
func uRazdobljuKvara(ctx context.Context, tx *sql.Tx, p *PraviloKvara, podrijetla []string, uzeti map[string]bool, skupine *[]SkupinaKvara) ([]kandidatKvara, error) {
	errLetve := letvaURegistru(ctx, tx, p.Letva)
	ids, err := idoviURazdoblju(ctx, tx, p, podrijetla)
	ocitanja, errCitanja := citajOcitanjaTx(ctx, tx, ids)
	if err := errors.Join(errLetve, err, errCitanja); err != nil {
		return nil, err
	}
	i := len(*skupine)
	*skupine = append(*skupine, SkupinaKvara{Letva: p.Letva, Pravilo: p})
	out := make([]kandidatKvara, 0, len(ids))
	for _, id := range ids {
		rd := ocitanja[id]
		if rd == nil || uzeti[id] {
			continue
		}
		uzeti[id] = true
		(*skupine)[i].dodaj(rd)
		out = append(out, kandidatKvara{rd: rd, tragovi: []models.OdbacenaVrijednost{models.OdbacenKvar(*rd)}, skupina: i})
	}
	return out, nil
}

// letvaURegistru javlja grešku kad letve nema u registru: pravilo s krivom
// šifrom ne smije tiho ne ukloniti ništa.
func letvaURegistru(ctx context.Context, tx *sql.Tx, sifra string) error {
	var ima int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM stations WHERE code = ?`, sifra).Scan(&ima); err != nil {
		return err
	}
	if ima == 0 {
		return fmt.Errorf("letve %q nema u registru", sifra)
	}
	return nil
}

// idoviURazdoblju čita ID-ove preuzetih očitanja letve u razdoblju i
// granicama pravila, redom vremena.
func idoviURazdoblju(ctx context.Context, tx *sql.Tx, p *PraviloKvara, podrijetla []string) ([]string, error) {
	upit, args := upitRazdoblja(p, podrijetla)
	rows, err := tx.QueryContext(ctx, upit, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for err == nil && rows.Next() {
		var id string
		err = rows.Scan(&id)
		ids = append(ids, id)
	}
	return procitano(ids, rows, err)
}

// upitRazdoblja je upit za očitanja pravila, uz granice vrijednosti kad ih ima.
func upitRazdoblja(p *PraviloKvara, podrijetla []string) (string, []any) {
	uvjet, args := uvjetPreuzetih(podrijetla)
	upit := `SELECT r.id FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE s.code = ? AND ` + uvjet + ` AND r.measured_at >= ? AND r.measured_at <= ?`
	args = append([]any{p.Letva}, append(args, p.Od.UTC(), p.Do.UTC())...)
	if p.Najmanje != nil {
		upit += ` AND r.level_cm >= ?`
		args = append(args, *p.Najmanje)
	}
	if p.Najvise != nil {
		upit += ` AND r.level_cm <= ?`
		args = append(args, *p.Najvise)
	}
	return upit + ` ORDER BY r.measured_at`, args
}

// SazetakKvarova vraća koliko je očitanja letve (GaugeKey) uklonjeno kao
// kvar mjernog uređaja i od kada do kada; nil kad nijedno nije.
func (r *ReadingRepository) SazetakKvarova(ctx context.Context, letva string) (*models.SazetakKvarova, error) {
	var s models.SazetakKvarova
	var od, do sql.NullString
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*), MIN(kad), MAX(kad) FROM odbacena_ocitanja WHERE letva = ? AND polje = ?`,
		letva, models.PoljeKvar).Scan(&s.Broj, &od, &do); err != nil {
		return nil, err
	}
	if s.Broj == 0 {
		return nil, nil
	}
	s.Od, _ = parseDBTime(od.String)
	s.Do, _ = parseDBTime(do.String)
	return &s, nil
}
