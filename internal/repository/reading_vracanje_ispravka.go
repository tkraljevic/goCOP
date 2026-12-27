package repository

// Vraćanje ispravka preuzetih očitanja (Odluke (10. 12. 2026.)): stara
// vrijednost iz traga ispravka (models.TragIspravka) vraća se na očitanje,
// zajedno s podrijetlom protoka i protokom izračunatim krivuljom iz povijesti
// izmjena, dok ostala polja očitanja (i naknadno upisani protok druge osobe)
// ostaju netaknuta. Očitanje koje je ispravak obrisao upisuje se ponovno iz
// zadnje verzije u knjizi, s vraćenom vrijednošću. Uz vodostaj se vraća i
// vrijednost mjernog uređaja, pa očitanje opet vrijedi kao preuzeto. Trag
// ostaje, s oznakom da je vodostaj vraćen. Trag bez broja (stariji zapis) ne
// vraća se: opis je samo tekst i ne čita se kao broj. Trag bez vrijednosti
// uređaja vrati samo stari vodostaj i ostaje bez oznake: ne zna se je li on
// već bio ispravljen, pa ga ispravak po ručnom očitanju i dalje ne dira.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"math"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// StavkaVracanja je stara vrijednost koja se vraća na očitanje. Obrisano je
// zadnja verzija očitanja koje više nema, za ponovni upis.
type StavkaVracanja struct {
	Trag       string // identitet traga ispravka
	Ocitanje   string
	Letva      string // šifra letve
	Kad        time.Time
	Protok     bool
	Vrijednost float64
	SirovoCm   *int // vrijednost mjernog uređaja, kad je trag ima
	Obrisano   *models.Reading
}

// BrojVracanja je ono što se o jednoj letvi kaže u prijedlogu vraćanja.
type BrojVracanja struct {
	Letva          string
	Vraca          int // vrijednost se vraća na očitanje
	Ponovno        int // od toga očitanja koja se upisuju ponovno
	VecVraceno     int // očitanje već ima staru vrijednost
	BezVrijednosti int // trag bez broja ili bez očitanja: ne može se vratiti
}

// tragVracanja je redak traga ispravka.
type tragVracanja struct {
	id         string
	kad        time.Time
	polje      string
	vrijednost sql.NullFloat64
	ocitanje   string
	sirovo     sql.NullInt64
	vraceno    bool
}

// PlanVracanja nalazi tragove ispravka odabrane veličine (protok ili
// vodostaj) letava u razdoblju, uz oznaku samo tog ispravka, i što bi se
// vratilo; ništa ne upisuje.
func (r *ReadingRepository) PlanVracanja(ctx context.Context, letve []LetvaIspravka, od, do time.Time, protok bool, oznaka string) ([]StavkaVracanja, []BrojVracanja, error) {
	polje := poljeTraga(protok)
	var stavke []StavkaVracanja
	brojevi := make([]BrojVracanja, 0, len(letve))
	for _, l := range letve {
		tragovi, err := r.tragoviIspravka(ctx, l.ID, polje, od, do, oznaka)
		if err != nil {
			return nil, nil, err
		}
		b := BrojVracanja{Letva: l.Sifra}
		for _, t := range tragovi {
			s, ok, err := r.stavkaVracanja(ctx, t, l.Sifra, &b)
			if err != nil {
				return nil, nil, err
			}
			if ok {
				stavke = append(stavke, s)
			}
		}
		brojevi = append(brojevi, b)
	}
	return stavke, brojevi, nil
}

// poljeTraga je polje traga ispravka odabrane veličine
func poljeTraga(protok bool) string {
	if protok {
		return models.PoljeIspravakProtoka
	}
	return models.PoljeIspravakVodostaja
}

// tragoviIspravka čita tragove ispravka letve u razdoblju, redom vremena.
func (r *ReadingRepository) tragoviIspravka(ctx context.Context, letva, polje string, od, do time.Time, oznaka string) ([]tragVracanja, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, kad, polje, vrijednost, ocitanje, sirovo_cm, vraceno FROM odbacena_ocitanja
		WHERE letva = ? AND polje = ? AND kad BETWEEN ? AND ? AND (? = '' OR ispravak = ?)
		ORDER BY kad`, models.Reading{StationID: letva}.GaugeKey(), polje, od.UTC(), do.UTC(), oznaka, oznaka)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []tragVracanja
	for err == nil && rows.Next() {
		var t tragVracanja
		err = rows.Scan(&t.id, &t.kad, &t.polje, &t.vrijednost, &t.ocitanje, &t.sirovo, &t.vraceno)
		out = append(out, t)
	}
	return procitano(out, rows, err)
}

// stavkaVracanja odlučuje o jednom tragu i broji ga u b.
func (r *ReadingRepository) stavkaVracanja(ctx context.Context, t tragVracanja, sifra string, b *BrojVracanja) (StavkaVracanja, bool, error) {
	if !t.vrijednost.Valid || t.ocitanje == "" {
		b.BezVrijednosti++
		return StavkaVracanja{}, false, nil
	}
	if t.vraceno {
		b.VecVraceno++
		return StavkaVracanja{}, false, nil
	}
	s := StavkaVracanja{Trag: t.id, Ocitanje: t.ocitanje, Letva: sifra, Kad: t.kad.UTC(), Protok: t.polje == models.PoljeIspravakProtoka,
		Vrijednost: t.vrijednost.Float64, SirovoCm: nullInt(t.sirovo)}
	rd, err := getReadingTx(ctx, r.db, t.ocitanje)
	if err != nil {
		return s, false, err
	}
	if rd == nil {
		return r.ponovniUpis(ctx, s, b)
	}
	if s.ima(*rd) {
		b.VecVraceno++
		return s, false, nil
	}
	b.Vraca++
	return s, true, nil
}

// ponovniUpis: očitanja koje je ispravak obrisao više nema, pa se vraća
// iz zadnje verzije u knjizi; bez nje se ne može vratiti
func (r *ReadingRepository) ponovniUpis(ctx context.Context, s StavkaVracanja, b *BrojVracanja) (StavkaVracanja, bool, error) {
	obrisano, err := r.zadnjaVerzijaOcitanja(ctx, s.Ocitanje)
	if err != nil {
		return s, false, err
	}
	if obrisano == nil {
		b.BezVrijednosti++
		return s, false, nil
	}
	s.Obrisano = obrisano
	b.Vraca++
	b.Ponovno++
	return s, true, nil
}

// ima: očitanje već nosi vrijednost koja se vraća. Vodostaj uz trag s
// vrijednošću uređaja vraća se i tada: isti broj može doći i s računala koje
// izmjenu nije primilo, a dok trag nije vraćen, očitanje ostaje čovjekovo.
func (s StavkaVracanja) ima(rd models.Reading) bool {
	if s.Protok {
		return rd.FlowM3s != nil && *rd.FlowM3s == s.Vrijednost
	}
	return s.SirovoCm == nil && rd.LevelCm != nil && float64(*rd.LevelCm) == s.Vrijednost
}

// zadnjaVerzijaOcitanja je očitanje iz zadnje verzije u knjizi; nil kad ga
// u knjizi nema.
func (r *ReadingRepository) zadnjaVerzijaOcitanja(ctx context.Context, id string) (*models.Reading, error) {
	v, err := r.rec.Latest(ctx, EntityReadings, id)
	if errors.Is(err, ledger.ErrNoVersion) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rd models.Reading
	if err := json.Unmarshal(v.Payload, &rd); err != nil {
		return nil, err
	}
	return &rd, nil
}

// Vrati upisuje stare vrijednosti u jednoj transakciji. Očitanje koje u
// međuvremenu ima drugu vrijednost dobiva staru; obrisano se upisuje
// ponovno, osim ako ga je nešto već vratilo.
func (r *ReadingRepository) Vrati(ctx context.Context, stavke []StavkaVracanja, sada time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, s := range stavke {
		if err := r.vratiJedno(ctx, tx, s, sada); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// vratiJedno vraća jednu vrijednost i to zabilježi u tragu.
func (r *ReadingRepository) vratiJedno(ctx context.Context, tx *sql.Tx, s StavkaVracanja, sada time.Time) error {
	if err := r.vratiNaOcitanje(ctx, tx, s, sada); err != nil || s.SirovoCm == nil {
		return err
	}
	trag, err := procitajTrag(ctx, tx, s.Trag)
	if err != nil {
		return err
	}
	return r.oznaciVraceno(ctx, tx, *trag)
}

// oznaciVraceno upisuje u trag ispravka da je vodostaj vraćen, s novom
// verzijom u knjizi, pa to znaju i druga računala.
func (r *ReadingRepository) oznaciVraceno(ctx context.Context, tx *sql.Tx, o models.OdbacenaVrijednost) error {
	o.Vraceno, o.Upisano = true, nil
	return zapisiTrag(ctx, tx, r.rec, o)
}

// vratiNaOcitanje upisuje staru vrijednost na očitanje; obrisano upisuje
// ponovno.
func (r *ReadingRepository) vratiNaOcitanje(ctx context.Context, tx *sql.Tx, s StavkaVracanja, sada time.Time) error {
	rd, err := getReadingTx(ctx, tx, s.Ocitanje)
	if err != nil {
		return err
	}
	if rd == nil && s.Obrisano == nil {
		return nil
	}
	prije, err := r.prijeIspravka(ctx, s)
	if err != nil {
		return err
	}
	if rd != nil {
		return r.isprazniUTx(ctx, tx, s.naOcitanju(*rd, prije), sada)
	}
	novo := s.naOcitanju(*s.Obrisano, prije)
	novo.UpdatedAt = sada.UTC()
	return r.umetni(ctx, tx, &novo)
}

// prijeIspravka nalazi u povijesti izmjena zadnju verziju očitanja sa starom
// vrijednošću prije ispravka; nil kad je u knjizi nema. Nečitljiva verzija se
// preskače: stara vrijednost stoji u tragu, pa zbog nje ne staje vraćanje
// cijelog niza.
func (r *ReadingRepository) prijeIspravka(ctx context.Context, s StavkaVracanja) (*models.Reading, error) {
	verzije, err := r.rec.History(ctx, EntityReadings, s.Ocitanje)
	if err != nil {
		return nil, err
	}
	for _, v := range verzije {
		var rd models.Reading
		if err := json.Unmarshal(v.Payload, &rd); err != nil {
			log.Printf("vraćanje ispravka: verzija očitanja %s se ne da pročitati: %v", s.Ocitanje, err)
			continue
		}
		if s.odgovaraPrije(rd) {
			return &rd, nil
		}
	}
	return nil, nil
}

// odgovaraPrije javlja nosi li verzija očitanja vrijednost od prije ispravka.
func (s StavkaVracanja) odgovaraPrije(rd models.Reading) bool {
	if s.Protok {
		return rd.FlowM3s != nil && *rd.FlowM3s == s.Vrijednost
	}
	return rd.LevelCm != nil && float64(*rd.LevelCm) == s.Vrijednost
}

// naOcitanju je očitanje s vraćenom vrijednošću i poljima koja je ispravak
// promijenio iz stanja prije ispravka; ostala polja očitanja ostaju kakva jesu.
func (s StavkaVracanja) naOcitanju(rd models.Reading, prije *models.Reading) models.Reading {
	v := s.Vrijednost
	if s.Protok {
		rd.FlowM3s = &v
		if prije != nil {
			rd.FlowMethod, rd.FlowNote = prije.FlowMethod, prije.FlowNote
		}
		return rd
	}
	cm := int(math.Round(v))
	rd.LevelCm, rd.SirovoCm = &cm, nil
	if s.SirovoCm != nil {
		rd = rd.SVrijednoscuUredjaja(*s.SirovoCm)
	}
	return vratiKrivulju(rd, prije)
}

// vratiKrivulju vraća protok izračunat krivuljom iz vodostaja kad ga je
// ispravak vodostaja uklonio, a na očitanju poslije nije upisan drugi protok.
func vratiKrivulju(rd models.Reading, prije *models.Reading) models.Reading {
	if rd.FlowM3s == nil && prije != nil && prije.FlowMethod == models.FlowMethodKrivulja && prije.FlowM3s != nil {
		q := *prije.FlowM3s
		rd.FlowM3s, rd.FlowMethod, rd.FlowNote = &q, prije.FlowMethod, prije.FlowNote
	}
	return rd
}
