package repository

// Brisanje javnih očitanja starijih od roka (plan optimizacije diska, korak
// 4, Odluke (3. 12. 2026.)). Javno očitanje živog izvora briše se iz baze i
// iz knjige samo kad ga arhiva ovog računala drži tako da ga popis očitanja
// poslije pokaže isto (javna_iz_arhive.go):
//   - očitanje na punom satu: arhiva ima taj trenutak, s istim vodostajem
//     (izvornim ili ispravljenim po ručnom očitanju);
//   - desetminutno očitanje: arhiva ima puni sat kojem pripada, s vodostajem
//     kad ga očitanje ima; samo se desetminutne vrijednosti ne čuvaju;
//   - ostaje očitanje s bilješkom ili tvrdnjom, i ono koje nije izmjereno
//     (sumnjivo, procijenjeno...), jer na njemu je trag čovjeka;
//   - ostaje očitanje kojem je čovjek promijenio vodostaj, i bez bilješke:
//     arhiva ne zna da je broj njegov, a stari se vodostaj bez očitanja i
//     njegovih verzija više ne može vratiti;
//   - ostaje sat koji je arhiva izdvojila u niz kvarova ili ga uopće nema.
//
// Obrisano se upisuje u zaboravljena_javna, razdobljima koja se režu oko
// svakog očitanja koje ostaje, pa ograda zaborava ne dira ništa živo.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// IshodZaborava je što je jedno brisanje napravilo.
type IshodZaborava struct {
	Obrisano  int   // javnih očitanja obrisanih iz baze
	Verzija   int64 // njihovih verzija obrisanih iz knjige
	Biljeska  int   // ostala jer nose bilješku, tvrdnju ili vodostaj koji je upisao čovjek, ili nisu izmjerena
	Kvar      int   // ostala jer je arhiva taj sat izdvojila u niz kvarova
	BezArhive int   // ostala jer ih arhiva nema ili pokazuje drugi vodostaj
	Ispravak  int   // ostala jer imaju ispravak koji se ne vidi, a nitko ga nije pregledao
	Greske    int   // letvi (s podrijetlom) preskočenih zbog greške

	PoPodrijetlu map[string]int // obrisanih po živom podrijetlu
}

// kandidatZaborava je jedno javno očitanje starije od granice.
type kandidatZaborava struct {
	id     string
	kad    time.Time
	razina *int
	trag   bool // bilješka, tvrdnja, kakvoća različita od izmjerenog ili vodostaj koji je upisao čovjek
	brisi  bool

	ispravak bool // ima ispravak koji se ne vidi, a nitko ga nije pregledao
}

// ZaboraviJavna briše javna očitanja živih izvora izmjerena prije granice
// koja arhiva drži. Bez arhive ne briše ništa. Letva s greškom se preskoči,
// a ostale se obrade; vraća se greška s letvama koje nisu obrađene.
func (r *ReadingRepository) ZaboraviJavna(ctx context.Context, granica time.Time) (IshodZaborava, error) {
	var iz IshodZaborava
	if r.javna == nil || r.javna.arhiva() == nil {
		return iz, nil
	}
	kljucevi, err := r.kljuceviZaborava(ctx, granica)
	if err != nil {
		return iz, err
	}
	err = r.zaboraviLetve(ctx, kljucevi, granica, &iz)
	return iz, err
}

// zaboraviLetve obradi letve redom; letva s greškom se preskoči. Otkazano
// brisanje staje prije sljedeće letve.
func (r *ReadingRepository) zaboraviLetve(ctx context.Context, kljucevi []letvaZaborava, granica time.Time, iz *IshodZaborava) error {
	var greske []error
	for _, k := range kljucevi {
		if err := ctx.Err(); err != nil {
			return sazetakGresaka(append(greske, err))
		}
		if err := r.zaboraviLetvu(ctx, k, granica, iz); err != nil {
			iz.Greske++
			greske = append(greske, fmt.Errorf("%s (%s): %w", k.letva, k.origin, err))
		}
	}
	return sazetakGresaka(greske)
}

// zaboraviLetvu obradi jednu letvu s vezom na arhivu uzetom baš za nju:
// gradnja svježe arhive nakon svake izgrađene letve otvori novu vezu na
// arhivu i zatvori staru. Bez arhive letva se ne dira.
func (r *ReadingRepository) zaboraviLetvu(ctx context.Context, k letvaZaborava, granica time.Time, iz *IshodZaborava) error {
	arh := r.javna.arhiva()
	if arh == nil {
		return nil
	}
	return r.zaboraviKljuc(ctx, arh, k, granica, iz)
}

// najviseGresaka je koliko grešaka letvi ide u poruku; ostale se samo broje
const najviseGresaka = 3

// sazetakGresaka spoji prve greške letvi i kaže koliko ih je još.
func sazetakGresaka(greske []error) error {
	if len(greske) <= najviseGresaka {
		return errors.Join(greske...)
	}
	return errors.Join(append(greske[:najviseGresaka:najviseGresaka],
		fmt.Errorf("i još %d letvi s greškom", len(greske)-najviseGresaka))...)
}

// letvaZaborava je letva i živo podrijetlo s javnim očitanjima prije granice.
type letvaZaborava struct{ stationID, letva, origin, izvor string }

// kljuceviZaborava su letve i podrijetla koja imaju što brisati.
func (r *ReadingRepository) kljuceviZaborava(ctx context.Context, granica time.Time) ([]letvaZaborava, error) {
	podrijetla := make([]string, 0, len(r.javna.izvori))
	for p := range r.javna.izvori {
		podrijetla = append(podrijetla, p)
	}
	sort.Strings(podrijetla)
	args := []any{models.ReadingSourceImport, granica.UTC()}
	for _, p := range podrijetla {
		args = append(args, p)
	}
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT r.station_id, s.code, r.origin
		FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE r.source = ? AND r.measured_at < ? AND r.origin IN (?`+strings.Repeat(", ?", len(podrijetla)-1)+`)
		ORDER BY s.code, r.origin`, args...)
	var out []letvaZaborava
	err = zaRedove(rows, err, func() error {
		var k letvaZaborava
		err := rows.Scan(&k.stationID, &k.letva, &k.origin)
		k.izvor = r.javna.izvori[k.origin]
		out = append(out, k)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("letve za brisanje javnih očitanja: %w", err)
	}
	return out, nil
}

// zaRedove pozove redak za svaki redak upita i zatvori redove; vraća prvu
// grešku upita, čitanja ili redova.
func zaRedove(rows *sql.Rows, err error, redak func() error) error {
	if err != nil {
		return err
	}
	defer rows.Close()
	for err == nil && rows.Next() {
		err = redak()
	}
	if err == nil {
		err = rows.Err()
	}
	return err
}

// zaboraviKljuc odluči za svako očitanje letve i podrijetla briše li se, pa
// upiše razdoblja zaborava i obriše.
func (r *ReadingRepository) zaboraviKljuc(ctx context.Context, arh *ArhivaRepository, k letvaZaborava,
	granica time.Time, iz *IshodZaborava) error {
	kandidati, err := r.kandidatiZaborava(ctx, k, granica)
	if err != nil || len(kandidati) == 0 {
		return err
	}
	od := kandidati[0].kad.Truncate(time.Hour)
	vrijednosti, errV := arh.JavneVrijednosti(ctx, k.letva, k.izvor, od, granica)
	kvar, errK := arh.SatiKvara(ctx, k.letva, k.izvor, od, granica)
	if err := errors.Join(errV, errK); err != nil {
		return err
	}
	ids := odluci(kandidati, poTrenutku(vrijednosti), kvar, iz)
	if len(ids) == 0 {
		return nil
	}
	if err := r.upisiRazdoblja(ctx, k, kandidati, granica); err != nil {
		return err
	}
	prije := iz.Obrisano
	err = r.obrisiJavna(ctx, ids, iz)
	if iz.PoPodrijetlu == nil {
		iz.PoPodrijetlu = map[string]int{}
	}
	iz.PoPodrijetlu[k.origin] += iz.Obrisano - prije
	return err
}

// kandidatiZaborava su javna očitanja letve i podrijetla prije granice, po
// vremenu.
func (r *ReadingRepository) kandidatiZaborava(ctx context.Context, k letvaZaborava, granica time.Time) ([]kandidatZaborava, error) {
	nepregledana, err := ledger.NepregledaniZapisi(ctx, r.db, EntityReadings)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id, measured_at, level_cm,
			`+tragCovjekaSQL+` OR `+models.UvjetZamijenjenog("readings")+`
		FROM readings WHERE station_id = ? AND source = ? AND origin = ? AND measured_at < ?
		ORDER BY measured_at`, k.stationID, models.ReadingSourceImport, k.origin, granica.UTC())
	var out []kandidatZaborava
	err = zaRedove(rows, err, func() error {
		var c kandidatZaborava
		var razina sql.NullInt64
		err := rows.Scan(&c.id, &c.kad, &razina, &c.trag)
		if razina.Valid {
			cm := int(razina.Int64)
			c.razina = &cm
		}
		c.ispravak = nepregledana[c.id]
		out = append(out, c)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("javna očitanja za brisanje: %w", err)
	}
	return out, nil
}

// poTrenutku su vrijednosti arhive po trenutku (Unix).
func poTrenutku(vrijednosti []JavnaVrijednost) map[int64]JavnaVrijednost {
	out := make(map[int64]JavnaVrijednost, len(vrijednosti))
	for _, v := range vrijednosti {
		out[v.Kad.Unix()] = v
	}
	return out
}

// odluci označi kandidate koji se brišu, prebroji one koji ostaju i vrati
// identitete za brisanje. Sat kvara ostaje i kad arhiva za njega drži drugu
// veličinu: po očitanju u bazi noćno ulaganje zna da je vrijednost maknuta, a
// bez njega bi se vratila u spojeni niz. Kvar se traži na punom satu i na samom trenutku očitanja,
// jer neke izvore arhiva drži i izvan punog sata.
func odluci(kandidati []kandidatZaborava, arhiva map[int64]JavnaVrijednost, kvar map[int64]bool,
	iz *IshodZaborava) []string {
	var ids []string
	for i := range kandidati {
		c := &kandidati[i]
		switch {
		case c.ispravak:
			iz.Ispravak++
		case c.trag:
			iz.Biljeska++
		case kvar[c.kad.Truncate(time.Hour).Unix()] || kvar[c.kad.Unix()]:
			iz.Kvar++
		case c.pokriven(arhiva):
			c.brisi = true
			ids = append(ids, c.id)
		default:
			iz.BezArhive++
		}
	}
	return ids
}

// pokriven javlja pokazuje li popis očitanja iz arhive ovo očitanje: puni
// sat s istim vodostajem, a desetminutno svojim punim satom. Desetminutno s
// vodostajem pokriva samo puni sat koji ima vodostaj, izvorni ili ispravljeni;
// sat sa samo protokom ili temperaturom ne pokazuje nijedan vodostaj.
func (c kandidatZaborava) pokriven(arhiva map[int64]JavnaVrijednost) bool {
	if v, ok := arhiva[c.kad.Unix()]; ok {
		return c.razina == nil || istiVodostaj(*c.razina, v)
	}
	if punSat(c.kad) {
		return false
	}
	v, ok := arhiva[c.kad.Truncate(time.Hour).Unix()]
	return ok && (c.razina == nil || v.Vodostaj != nil || v.Ispravljeno != nil)
}

// istiVodostaj javlja pokazuje li arhiva isti vodostaj kao baza: ispravljeni
// kad ga ima, inače izvorni.
func istiVodostaj(cm int, v JavnaVrijednost) bool {
	pokazan := v.Vodostaj
	if v.Ispravljeno != nil {
		pokazan = v.Ispravljeno
	}
	return pokazan != nil && int(math.Round(*pokazan)) == cm
}

func punSat(t time.Time) bool { return t.Minute() == 0 && t.Second() == 0 && t.Nanosecond() == 0 }

// upisiRazdoblja upiše razdoblja zaborava letve i podrijetla i ponovno
// učita ogradu. Razdoblje se nastavlja na zadnje zapisano i reže kod svakog
// očitanja koje ostaje; očitanje obrisano naknadno, unutar već zapisanog
// vremena, dobije svoje razdoblje od jedne sekunde.
func (r *ReadingRepository) upisiRazdoblja(ctx context.Context, k letvaZaborava, kandidati []kandidatZaborava,
	granica time.Time) error {
	zadnje, err := r.krajZaborava(ctx, k)
	if err != nil {
		return err
	}
	for _, z := range razdobljaZaborava(k, kandidati, zadnje, granica) {
		if err := r.upisiZaborav(ctx, z); err != nil {
			return err
		}
	}
	return UcitajZaboravljeno(ctx, r.db)
}

// krajZaborava je kraj zadnjeg zapisanog razdoblja letve i podrijetla;
// nula kad ga nema.
func (r *ReadingRepository) krajZaborava(ctx context.Context, k letvaZaborava) (time.Time, error) {
	// max(do_) bi izgubio vrstu stupca i vratio tekst; vrijeme je uvijek
	// UTC, pa je poredak teksta poredak vremena
	var kraj time.Time
	err := r.db.QueryRowContext(ctx, `SELECT do_ FROM zaboravljena_javna WHERE station_id = ? AND origin = ?
		ORDER BY do_ DESC LIMIT 1`, k.stationID, k.origin).Scan(&kraj)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return kraj, err
}

// razdobljaZaborava složi razdoblja iz odluka o kandidatima (po vremenu).
func razdobljaZaborava(k letvaZaborava, kandidati []kandidatZaborava, zadnje, granica time.Time) []ZaboravljenoRazdoblje {
	s := slaganjeZaborava{k: k, zadnje: zadnje, otvoreno: !zadnje.IsZero(), pocetak: zadnje}
	for _, c := range kandidati {
		if c.brisi {
			s.obrisano(c.kad)
		} else {
			s.ostaje(c.kad)
		}
	}
	if s.otvoreno {
		s.dodaj(s.pocetak, granica)
	}
	return s.out
}

// slaganjeZaborava je stanje slaganja razdoblja jedne letve i podrijetla.
type slaganjeZaborava struct {
	k               letvaZaborava
	zadnje, pocetak time.Time
	otvoreno        bool
	out             []ZaboravljenoRazdoblje
}

func (s *slaganjeZaborava) dodaj(od, do time.Time) {
	if od.Before(do) {
		s.out = append(s.out, ZaboravljenoRazdoblje{StationID: s.k.stationID, Origin: s.k.origin, Od: od, Do: do})
	}
}

// obrisano: očitanje unutar već zapisanog vremena dobije svoju sekundu,
// inače otvori razdoblje ako nije otvoreno.
func (s *slaganjeZaborava) obrisano(kad time.Time) {
	switch {
	case kad.Before(s.zadnje):
		s.dodaj(kad, kad.Add(time.Second))
	case !s.otvoreno:
		s.otvoreno, s.pocetak = true, kad
	}
}

// ostaje zatvori otvoreno razdoblje kod očitanja koje ostaje.
func (s *slaganjeZaborava) ostaje(kad time.Time) {
	if s.otvoreno && !kad.Before(s.pocetak) {
		s.dodaj(s.pocetak, kad)
		s.otvoreno = false
	}
}

// obrisiJavna briše očitanja iz baze i njihove verzije iz knjige, svaki dio
// u jednoj transakciji (ledger.ObrisiSVerzijama). Kad brisanje iz knjige
// padne, očitanja ostaju, pa ih sljedeće brisanje obriše zajedno s
// verzijama.
func (r *ReadingRepository) obrisiJavna(ctx context.Context, ids []string, iz *IshodZaborava) error {
	o, err := r.rec.ObrisiSVerzijama(ctx, EntityReadings, ids, obrisiOcitanja)
	iz.Obrisano += int(o.Zapisa)
	iz.Verzija += o.Verzija
	return err
}

// obrisiOcitanja briše jedan dio očitanja u transakciji brisanja s verzijama.
func obrisiOcitanja(ctx context.Context, tx *sql.Tx, ids []string) (int64, error) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM readings WHERE id IN (?`+strings.Repeat(", ?", len(ids)-1)+`)`, args...)
	if err != nil {
		return 0, fmt.Errorf("brisanje javnih očitanja: %w", err)
	}
	return res.RowsAffected()
}
