package repository

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// JavniSpremiste je ono što uvoznik javnih vodostaja treba od baze: letve
// označene za preuzimanje, što na njima već ima i upis novoga kroz istu
// stazu kao zalijepljeni uvoz, s verzijom u knjizi.
type JavniSpremiste struct {
	db       *sql.DB
	readings *ReadingRepository
}

func NewJavniSpremiste(db *sql.DB, readings *ReadingRepository) *JavniSpremiste {
	return &JavniSpremiste{db: db, readings: readings}
}

// uvjetPreuzimanja izdvaja postaje (alias s) s uključenim preuzimanjem.
const uvjetPreuzimanja = `(s.javni_uvoz = 1 AND s.javni_url <> '')
		   OR (s.telemetrija_uvoz = 1 AND s.telemetrija_site <> '')`

// LetveZaPreuzimanje su postaje s uključenim preuzimanjem: one koje imaju
// javnu stranicu i one prebačene na telemetriju.
func (s *JavniSpremiste) LetveZaPreuzimanje(ctx context.Context) ([]models.Station, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+stationColumns+` FROM stations s
		WHERE `+uvjetPreuzimanja+`
		ORDER BY s.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Station
	for rows.Next() {
		st, err := scanStation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// upitObrisanihPreuzetih su vremena obrisanih preuzetih očitanja letve čiji
// spomenik brisanja stoji u knjizi, uz oznaku postoji li novija živa verzija.
// Ide po djelomičnom indeksu idx_versions_arhivirane, a starija brisanja
// preskoči već po oznaci verzije, bez čitanja zapisa: pita se svaki sat za
// svaku letvu.
var upitObrisanihPreuzetih = `SELECT v.entity_id, json_extract(v.payload, '$.measured_at'),
		EXISTS (SELECT 1 FROM record_versions n
			WHERE n.entity = 'readings' AND n.entity_id = v.entity_id AND n.version_id > v.version_id AND n.archived = 0
				AND ` + ledger.UvjetVremena("n.created_at") + `)
	FROM record_versions v INDEXED BY idx_versions_arhivirane
	WHERE v.entity = 'readings' AND v.archived = 1 AND v.version_id >= ?
		AND json_extract(v.payload, '$.station_id') = ?
		AND json_extract(v.payload, '$.source') = ? AND ` + ledger.UvjetVremena("v.created_at") + `
		AND NOT EXISTS (SELECT 1 FROM readings r WHERE r.id = v.entity_id)`

// Postojeca vraća trenutke na koje letva već ima očitanje iz bilo kojeg
// izvora, kao i trenutke obrisanih preuzetih očitanja iz zadanog razdoblja,
// da ih satno preuzimanje ne upiše ponovno dok ih izvor drži.
func (s *JavniSpremiste) Postojeca(ctx context.Context, stationID string, od, do time.Time) (map[int64]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT measured_at FROM readings
		WHERE station_id = ? AND measured_at BETWEEN ? AND ?`, stationID, od.UTC(), do.UTC())
	out := map[int64]bool{}
	err = zaRedove(rows, err, func() error {
		var t time.Time
		if err := rows.Scan(&t); err != nil {
			return err
		}
		out[t.UTC().Unix()] = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, s.dodajObrisanaPreuzeta(ctx, stationID, od, do, out)
}

// spornoBrisanje je obrisano preuzeto očitanje koje u knjizi ima i noviju živu
// verziju, pa se za njega provjerava ostaje li na površini obrisano.
type spornoBrisanje struct {
	id  string
	kad time.Time
}

// dodajObrisanaPreuzeta dopunjuje out trenucima od–do za koje je preuzeto
// očitanje letve obrisano (ovdje ili na drugom računalu). Očitanje se ne može
// obrisati prije nego što je izmjereno, pa brisanja starija od početka
// razdoblja ne trebaju; dan razlike je za računalo kojem sat kasni. Spomenik
// bez čitljivog vremena ne pokriva nijedan sat i ne zaustavlja preuzimanje.
func (s *JavniSpremiste) dodajObrisanaPreuzeta(ctx context.Context, stationID string, od, do time.Time, out map[int64]bool) error {
	rows, err := s.db.QueryContext(ctx, upitObrisanihPreuzetih,
		ledger.NajmanjaOznaka(od.AddDate(0, 0, -1)), stationID, models.ReadingSourceImport)
	var sporni []spornoBrisanje
	err = zaRedove(rows, err, func() error {
		return prihvatiObrisanoPreuzeto(rows, od, do, out, &sporni)
	})
	if err != nil {
		return err
	}
	return s.dodajSpornaBrisanja(ctx, sporni, out)
}

// prihvatiObrisanoPreuzeto čita jedan redak iz upitObrisanihPreuzetih i dodaje
// ga u out ili u sporni kad uz spomenik stoji novija živa verzija.
func prihvatiObrisanoPreuzeto(rows *sql.Rows, od, do time.Time, out map[int64]bool, sporni *[]spornoBrisanje) error {
	var id string
	var tekst sql.NullString
	var novija bool
	if err := rows.Scan(&id, &tekst, &novija); err != nil {
		return err
	}
	kad, err := time.Parse(time.RFC3339Nano, tekst.String)
	if err != nil || kad.Before(od) || kad.After(do) {
		return nil
	}
	if novija {
		*sporni = append(*sporni, spornoBrisanje{id: id, kad: kad})
		return nil
	}
	out[kad.UTC().Unix()] = true
	return nil
}

// dodajSpornaBrisanja dopunjuje out satima spornih brisanja koja prema
// ocitanjeNaPovrsini i dalje vrijede kao obrisana.
func (s *JavniSpremiste) dodajSpornaBrisanja(ctx context.Context, sporni []spornoBrisanje, out map[int64]bool) error {
	for _, p := range sporni {
		obrisano, err := s.obrisanoNaPovrsini(ctx, p.id)
		if err != nil {
			return err
		}
		if obrisano {
			out[p.kad.UTC().Unix()] = true
		}
	}
	return nil
}

// obrisanoNaPovrsini javlja ostaje li očitanje obrisano na površini kad u
// knjizi uz spomenik brisanja ima i noviju živu verziju.
func (s *JavniSpremiste) obrisanoNaPovrsini(ctx context.Context, id string) (bool, error) {
	sve, err := s.readings.rec.History(ctx, EntityReadings, id)
	if err != nil {
		return false, err
	}
	povijest := sIstomOznakom(sve)
	return len(povijest) > 0 && ocitanjeNaPovrsini(povijest, imaTragCovjekaRec(ctx, s.readings.rec)).Archived, nil
}

// Razine vraća vodostaje (cm) koje letva već ima u razdoblju i zadnji prije
// njega, kako god davno bio, po trenutku (UTC, unix), iz bilo kojeg izvora:
// od njih preuzimanje mjeri skok nove vrijednosti (paket skok). Zadnji
// prije razdoblja kaže da je ispred novih rupa, a ne nova letva: prvo
// očitanje nakon ispada mjeri se prema idućima (skok.PoRupi). Ručno čiji
// vodostaj ne smije u račun (models.UvjetRucnogZaRacun) nije razina: uz
// procjenu ili vodu preko letve ispravno mjerenje izgledalo bi kao skok. Od
// dva očitanja iz istog trenutka razina je ručno (models.NajnovijePrvo).
func (s *JavniSpremiste) Razine(ctx context.Context, stationID string, od, do time.Time) (map[int64]int, error) {
	uvjet := `station_id = ? AND level_cm IS NOT NULL AND ` + models.UvjetRucnogZaRacun("")
	rows, err := s.db.QueryContext(ctx, `SELECT measured_at, level_cm FROM readings
		WHERE `+uvjet+` AND measured_at <= ? AND measured_at >= COALESCE(
			(SELECT measured_at FROM readings WHERE `+uvjet+` AND measured_at < ? ORDER BY measured_at DESC LIMIT 1), ?)
		ORDER BY `+models.NajnovijePrvo(),
		stationID, do.UTC(), stationID, od.UTC(), od.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var t time.Time
		var cm int
		if err := rows.Scan(&t, &cm); err != nil {
			return nil, err
		}
		if _, ima := out[t.UTC().Unix()]; !ima {
			out[t.UTC().Unix()] = cm
		}
	}
	return out, rows.Err()
}

// Vodostaji vraća vodostaje koje letva ima u razdoblju, redom mjerenja, i
// ono što ispravak telemetrije (javnivodostaji) treba znati o vremenu prije
// njega: zadnji preuzeti kojem vodostaj nije upisao čovjek, po kojem se zna
// koliki je ispravak vrijedio na početku razdoblja, i zadnje pouzdano ručno iz deset dana prije razdoblja
// sa svim preuzetima od njega do razdoblja, po kojima se zna je li prvo ručno
// u razdoblju potvrdilo ispravak i je li uređaj u međuvremenu bio u ispadu.
// Ručno čiji vodostaj ne smije u račun (models.UvjetRucnogZaRacun), ono koje
// je u razdoblju obrisano i staro vrijeme onog kojem je vrijeme ispravljeno
// ne daju ispravak, pa se od njih, kad je letva uopće ispravljana, vraća samo
// kad su bila (Ponisteno), iza ostalih.
func (s *JavniSpremiste) Vodostaji(ctx context.Context, stationID string, od, do time.Time) ([]models.UpisanoOcitanje, error) {
	zamijenjeno := models.UvjetZamijenjenog("readings")
	vodostaji := `SELECT id, measured_at, level_cm, sirovo_cm, source, origin, ` + zamijenjeno + ` FROM readings
		WHERE station_id = ? AND level_cm IS NOT NULL AND `
	rows, err := s.db.QueryContext(ctx, `WITH rucno AS (`+vodostaji+`source = ? AND measured_at >= ? AND measured_at < ?
			AND `+models.UvjetRucnogZaRacun("")+` ORDER BY measured_at DESC LIMIT 1)
		SELECT * FROM (`+vodostaji+`source = ? AND measured_at < ? AND NOT `+zamijenjeno+` ORDER BY measured_at DESC LIMIT 1)
		UNION SELECT * FROM rucno
		UNION `+vodostaji+`source = ? AND measured_at < ? AND measured_at >= COALESCE((SELECT MAX(measured_at) FROM readings
			WHERE station_id = ? AND source = ? AND level_cm IS NOT NULL AND measured_at <= (SELECT measured_at FROM rucno)),
			(SELECT measured_at FROM rucno))
		UNION `+vodostaji+`measured_at BETWEEN ? AND ? AND `+models.UvjetRucnogZaRacun("")+`
		ORDER BY measured_at`,
		stationID, models.ReadingSourceManual, od.Add(-10*24*time.Hour).UTC(), od.UTC(), // isto kao rasponIspravka
		stationID, models.ReadingSourceImport, od.UTC(),
		stationID, models.ReadingSourceImport, od.UTC(), stationID, models.ReadingSourceImport,
		stationID, od.UTC(), do.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.UpisanoOcitanje
	for rows.Next() {
		var u models.UpisanoOcitanje
		var id, izvor string
		var sirovo sql.NullInt64
		if err := rows.Scan(&id, &u.Kad, &u.Cm, &sirovo, &izvor, &u.Podrijetlo, &u.Zamijenjeno); err != nil {
			return nil, err
		}
		u.ID, _ = uuid.Parse(id) // oznaka koju je upisao program uvijek je valjana
		u.Kad, u.SirovoCm, u.Rucno = u.Kad.UTC(), nullInt(sirovo), izvor == models.ReadingSourceManual
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(out, func(u models.UpisanoOcitanje) bool { return u.SirovoCm != nil }) {
		return out, nil
	}
	ponistena, err := s.ponistenaRucna(ctx, stationID, od, do)
	return append(out, ponistena...), err
}

// upitNepouzdanih su ručna očitanja letve u razdoblju čiji vodostaj ne smije
// u račun, i ona koja su poslije upisa ostala bez vodostaja.
var upitNepouzdanih = `SELECT measured_at FROM readings
	WHERE station_id = ? AND source = ? AND measured_at BETWEEN ? AND ?
		AND (NOT ` + models.UvjetRucnogZaRacun("") + ` OR (level_cm IS NULL AND updated_at <> created_at))`

// upitNapustenihRucnih su vremena iz svih verzija ručnih očitanja letve koja
// su obrisana ili su mijenjana od zadanog trenutka, uz vrijeme koje očitanje
// ima sada (prazno za obrisano). Mijenjanih i obrisanih je malo, pa se čitaju
// samo njihove verzije: obrisana imaju svoj indeks, bez kojeg upit prolazi
// sve verzije očitanja, a CROSS JOIN drži taj redoslijed.
var upitNapustenihRucnih = `WITH dirana AS (
		SELECT id FROM readings WHERE station_id = ?1 AND source = ?2 AND updated_at >= ?3 AND updated_at <> created_at
		UNION SELECT entity_id FROM record_versions INDEXED BY idx_versions_arhivirane
			WHERE entity = 'readings' AND archived = 1 AND json_extract(payload, '$.station_id') = ?1
				AND json_extract(payload, '$.source') = ?2 AND ` + ledger.UvjetVremena("created_at") + `)
	SELECT DISTINCT json_extract(v.payload, '$.measured_at'), r.measured_at
	FROM dirana CROSS JOIN record_versions v ON v.entity = 'readings' AND v.entity_id = dirana.id
	LEFT JOIN readings r ON r.id = dirana.id
	WHERE json_extract(v.payload, '$.station_id') = ?1 AND json_extract(v.payload, '$.source') = ?2 AND ` + ledger.UvjetVremena("v.created_at")

// ponistenaRucna su ručna očitanja letve iz razdoblja koja za ispravak više
// ne vrijede: nepouzdana, ostala bez vodostaja, obrisana i ona kojima je
// ispravljeno vrijeme, u starom vremenu.
func (s *JavniSpremiste) ponistenaRucna(ctx context.Context, stationID string, od, do time.Time) ([]models.UpisanoOcitanje, error) {
	nepouzdana, err := s.nepouzdanaRucna(ctx, stationID, od, do)
	if err != nil {
		return nil, err
	}
	napustena, err := s.napustenaRucna(ctx, stationID, od)
	if err != nil {
		return nil, err
	}
	var out []models.UpisanoOcitanje
	for _, kad := range append(nepouzdana, napustena...) {
		if !kad.Before(od) && !kad.After(do) {
			out = append(out, models.UpisanoOcitanje{Kad: kad, Rucno: true, Ponisteno: true})
		}
	}
	return out, nil
}

// nepouzdanaRucna su vremena iz upitNepouzdanih.
func (s *JavniSpremiste) nepouzdanaRucna(ctx context.Context, stationID string, od, do time.Time) ([]time.Time, error) {
	rows, err := s.db.QueryContext(ctx, upitNepouzdanih, stationID, models.ReadingSourceManual, od.UTC(), do.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []time.Time
	for err == nil && rows.Next() {
		var t time.Time
		err = rows.Scan(&t)
		out = append(out, t.UTC())
	}
	return procitano(out, rows, err)
}

// napustenaRucna su vremena u kojima ručnog očitanja letve više nema, jer je
// obrisano ili mu je od trenutka od ispravljeno vrijeme. Čitaju se iz ranijih
// verzija, koje imaju sva računala. Kad knjigu netko sažme, staro vrijeme se
// više ne zna.
func (s *JavniSpremiste) napustenaRucna(ctx context.Context, stationID string, od time.Time) ([]time.Time, error) {
	rows, err := s.db.QueryContext(ctx, upitNapustenihRucnih, stationID, models.ReadingSourceManual, od.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []time.Time
	for rows.Next() {
		var tekst string
		var sada sql.NullTime
		if err := rows.Scan(&tekst, &sada); err != nil {
			return nil, err
		}
		kad, err := time.Parse(time.RFC3339Nano, tekst)
		if err != nil {
			return nil, err
		}
		if !sada.Valid || !sada.Time.Equal(kad) {
			out = append(out, kad.UTC())
		}
	}
	return out, rows.Err()
}

// OdbaceniSati vraća trenutke (UTC, unix) u razdoblju za koje je letvi
// odbačen vodostaj: izvan raspona, lažni skok, iznad gornje granice letve,
// uklonjen kao kvar mjernog uređaja ili zamijenjen ispravnim, a nije vraćen.
// Odbačena temperatura, protok ili oborina ne broje se, jer vodostaj istog
// očitanja tada vrijedi.
func (s *JavniSpremiste) OdbaceniSati(ctx context.Context, stationID string, od, do time.Time) (map[int64]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT kad FROM odbacena_ocitanja
		WHERE letva = ? AND kad BETWEEN ? AND ? AND vraceno = 0 AND polje IN ('`+strings.Join(models.PoljaOdbacenogVodostaja, "', '")+`')`,
		models.Reading{StationID: stationID}.GaugeKey(), od.UTC(), do.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var t time.Time
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out[t.UTC().Unix()] = true
	}
	return out, rows.Err()
}

// ZabiljeziPreuzimanje bilježi uspješno preuzimanje letve na ovom računalu
// i briše ona starija od models.DrziPreuzimanjaDana dana. Lokalno: ne ide u
// knjigu.
func (s *JavniSpremiste) ZabiljeziPreuzimanje(ctx context.Context, stationID string, p models.Preuzimanje) error {
	var zadnje any
	if !p.Zadnje.IsZero() {
		zadnje = p.Zadnje.UTC()
	}
	if _, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO preuzimanja_letve (letva, kad, zadnje) VALUES (?, ?, ?)`,
		stationID, p.Kad.UTC(), zadnje); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM preuzimanja_letve WHERE letva = ? AND kad < ?`, stationID, p.Kad.AddDate(0, 0, -models.DrziPreuzimanjaDana).UTC())
	return err
}

// Preuzimanja su uspješna preuzimanja letve na ovom računalu od trenutka od.
func (s *JavniSpremiste) Preuzimanja(ctx context.Context, stationID string, od time.Time) ([]models.Preuzimanje, error) {
	return preuzimanjaLetve(ctx, s.db, stationID, od)
}

// preuzimanjaLetve čita uspješna preuzimanja letve od trenutka od, redom.
func preuzimanjaLetve(ctx context.Context, q interface {
	QueryContext(ctx context.Context, upit string, args ...any) (*sql.Rows, error)
}, stationID string, od time.Time) ([]models.Preuzimanje, error) {
	rows, err := q.QueryContext(ctx, `SELECT kad, zadnje FROM preuzimanja_letve WHERE letva = ? AND kad >= ? ORDER BY kad`, stationID, od.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Preuzimanje
	for err == nil && rows.Next() {
		var p models.Preuzimanje
		var zadnje sql.NullTime
		err = rows.Scan(&p.Kad, &zadnje)
		p.Zadnje = zadnje.Time
		out = append(out, p)
	}
	return procitano(out, rows, err)
}

// Ispravi mijenja vodostaj već upisanih preuzetih očitanja, i protok uz njega
// po krivuljama letve, s verzijom u knjizi
func (s *JavniSpremiste) Ispravi(ctx context.Context, ispravci []models.IspravljenoOcitanje, krivulje []models.HQKrivulja) error {
	return s.readings.IspraviTelemetriju(ctx, ispravci, krivulje)
}

// VratiUpisano vraća preuzetim očitanjima letve vodostaj koji je upisao
// čovjek, a program ga je prepisao (ReadingRepository.VratiUpisano)
func (s *JavniSpremiste) VratiUpisano(ctx context.Context, stationID string) (int, error) {
	return s.readings.VratiUpisano(ctx, stationID)
}

// ZabiljeziOdbacene bilježi vrijednosti koje preuzimanje nije upisalo jer
// su lažni skok, s verzijom u knjizi, za stranicu letve
func (s *JavniSpremiste) ZabiljeziOdbacene(ctx context.Context, odbacene []models.OdbacenaVrijednost) error {
	return s.readings.ZabiljeziOdbacene(ctx, odbacene)
}

// Upisi upisuje nova očitanja s verzijom u knjizi
func (s *JavniSpremiste) Upisi(ctx context.Context, ocitanja []models.Reading) (int, error) {
	return s.readings.ImportBatch(ctx, ocitanja)
}
