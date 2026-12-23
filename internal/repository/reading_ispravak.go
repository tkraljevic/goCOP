package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"gocop/internal/models"
)

// Stanje ispravka telemetrije po ručnom očitanju, za stranicu letve i popis.
// Računa se na svakom čvoru iz očitanja koja ima: ispravak je onaj kojim je
// ispravljeno zadnje preuzeto očitanje (level_cm − sirovo_cm). Preuzeto
// očitanje kojem je vodostaj upisao čovjek (models.UvjetZamijenjenog) kaže
// samo da je uređaj tada javljao: ni ispravka ni vrijednosti uređaja nema.

// IspravciTelemetrije vraća, po postaji, ispravak zadnjeg preuzetog očitanja
// za letve s uključenim preuzimanjem; letve bez ispravka nisu u mapi.
func (r *ReadingRepository) IspravciTelemetrije(ctx context.Context) (map[string]int, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT s.id, (SELECT z.level_cm - COALESCE(z.sirovo_cm, z.level_cm) FROM readings z
			WHERE z.station_id = s.id AND z.source = ? AND z.level_cm IS NOT NULL AND NOT `+models.UvjetZamijenjenog("z")+`
			ORDER BY z.measured_at DESC LIMIT 1)
		FROM stations s WHERE `+uvjetPreuzimanja, models.ReadingSourceImport)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var pomak sql.NullInt64
		if err := rows.Scan(&id, &pomak); err != nil {
			return nil, err
		}
		if pomak.Int64 != 0 {
			out[id] = int(pomak.Int64)
		}
	}
	return out, rows.Err()
}

// StanjeIspravka vraća stanje ispravka jedne letve: ispravak zadnjeg
// preuzetog očitanja, zadnje pouzdano ručno očitanje iza kojeg je preuzeto
// barem jedno očitanje uređaja, uz vrijednost uređaja najbližu njemu (unutar
// sat i pol), i ispade uređaja poslije tog ručnog. Ručno iz vremena kvara
// uređaja se preskače, kao i u računu ispravka (javnivodostaji): ne završava
// čekanje koje je počelo prije kvara. Kvar koji je prepoznao samo program
// čekanje smije samo produljiti (prepoznatiZaStanje). Je li ručno starije od
// models.RokCekanjaRucnogDana dana gleda se u trenutku sada: tada vrijednosti
// uređaja više ne čekaju novo ručno (Odluke (22. 12. 2026.)).
func (r *ReadingRepository) StanjeIspravka(ctx context.Context, stationID string, sada time.Time) (models.StanjeIspravka, error) {
	pomak, err := r.zadnjiPomak(ctx, stationID)
	if err != nil {
		return models.StanjeIspravka{}, err
	}
	oznaceni, err := razdobljaKvara(ctx, r.db, stationID)
	if err != nil {
		return models.StanjeIspravka{}, err
	}
	l := letvaStanja{id: stationID, sada: sada, pomak: pomak, kvar: oznaceni}
	s, err := r.stanjeUz(ctx, l)
	if err != nil {
		return s, err
	}
	return r.uzPrepoznate(ctx, l, s)
}

// zadnjiPomak je ispravak zadnjeg preuzetog očitanja letve; nula bez njega.
func (r *ReadingRepository) zadnjiPomak(ctx context.Context, stationID string) (int, error) {
	var pomak int
	err := r.db.QueryRowContext(ctx, `SELECT level_cm - COALESCE(sirovo_cm, level_cm) FROM readings
		WHERE station_id = ? AND source = ? AND level_cm IS NOT NULL AND NOT `+models.UvjetZamijenjenog("readings")+`
		ORDER BY measured_at DESC LIMIT 1`, stationID, models.ReadingSourceImport).Scan(&pomak)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return pomak, err
}

// letvaStanja je letva kojoj se računa stanje ispravka u trenutku sada, s
// ispravkom zadnjeg preuzetog očitanja i kvarovima uređaja iz kojih se ručna
// očitanja ne gledaju.
type letvaStanja struct {
	id    string
	sada  time.Time
	pomak int
	kvar  models.RazdobljaKvara
}

// stanjeUz je stanje ispravka letve uz zadane kvarove.
func (r *ReadingRepository) stanjeUz(ctx context.Context, l letvaStanja) (models.StanjeIspravka, error) {
	s := models.StanjeIspravka{PomakCm: l.pomak}
	pocetak, err := r.zadnjeRucno(ctx, l, &s)
	s.RucnoStaro = !l.sada.Before(s.RucnoKad.Add(models.RokCekanjaRucnogDana * 24 * time.Hour))
	if err == nil && s.PomakCm != 0 {
		err = r.ispadiPoslije(ctx, l.id, pocetak, &s)
	}
	return s, err
}

// najviseRucnihUNizu je koliko se ručnih očitanja najviše čita unatrag za
// niz s prevelikom razlikom (RazlikaOd).
const najviseRucnihUNizu = 20

// rucnoZaStanje je ručno očitanje letve s vremenom.
type rucnoZaStanje struct {
	kad time.Time
	cm  int
}

// zadnjeRucno upisuje u stanje zadnje pouzdano ručno očitanje izvan kvara
// iza kojeg je preuzeto barem jedno očitanje uređaja, vrijednost uređaja uz
// njega i početak niza ručnih s prevelikom razlikom. Vraća od kada se traži
// ispad: od tog ručnog ili od vrijednosti uređaja uz njega, kad je kasnija, a
// bez ručnog od početka deset dana.
func (r *ReadingRepository) zadnjeRucno(ctx context.Context, l letvaStanja, s *models.StanjeIspravka) (time.Time, error) {
	rucna, err := r.rucnaZaStanje(ctx, l, s)
	for i, o := range rucna {
		sirovo, uredjajKad, ima, err := r.uredjajUz(ctx, l.id, o.kad)
		if err != nil {
			return o.kad, err
		}
		if uKvaru(l.kvar, uredjajKad) {
			s.PreskociRucno(o.kad)
			continue
		}
		s.RucnoKad, s.RucnoCm, s.SirovoCm, s.ImaRucno = o.kad, o.cm, sirovo, ima
		s.RazlikaOd, err = r.razlikaOd(ctx, l, rucna[i:], s.PrevelikaRazlika())
		// ispad se traži iza vrijednosti uređaja s kojom se ručno uspoređuje:
		// kad se uređaj javio tek iza ručnog, ručno je već postavilo ispravak
		if uredjajKad.After(o.kad) {
			return uredjajKad, err
		}
		return o.kad, err
	}
	return l.sada.AddDate(0, 0, -10), err
}

// uKvaru javlja je li trenutak u nekom od kvarova; nulto vrijeme nije.
func uKvaru(kvar models.RazdobljaKvara, t time.Time) bool {
	_, u := kvar.Pocetak(t)
	return u && !t.IsZero()
}

// rucnaZaStanje su pouzdana ručna očitanja letve (models.UvjetRucnogZaRacun)
// iza kojih je preuzeto barem jedno očitanje uređaja, najnovije prvo,
// najviše najviseRucnihUNizu. Procjena ili preračunato ne postavlja
// ispravak, ne završava čekanje i ne prekida niz velikih razlika. Ručna iz
// kvara se preskaču i ne broje, da ih dug kvar s ručnim svaki dan ne bi
// potrošio; zadnje takvo ostaje zapisano u stanju.
func (r *ReadingRepository) rucnaZaStanje(ctx context.Context, l letvaStanja, s *models.StanjeIspravka) ([]rucnoZaStanje, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT measured_at, level_cm FROM readings
		WHERE station_id = ? AND source = ? AND level_cm IS NOT NULL AND `+models.UvjetRucnogZaRacun("")+`
			AND measured_at < (SELECT MAX(measured_at) FROM readings WHERE station_id = ? AND source = ? AND level_cm IS NOT NULL)
		ORDER BY measured_at DESC`, l.id, models.ReadingSourceManual, l.id, models.ReadingSourceImport)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rucnoZaStanje
	for err == nil && len(out) < najviseRucnihUNizu && rows.Next() {
		var o rucnoZaStanje
		if err = rows.Scan(&o.kad, &o.cm); uKvaru(l.kvar, o.kad) {
			s.PreskociRucno(o.kad)
		} else {
			out = append(out, o)
		}
	}
	return procitano(out, rows, err)
}

// razlikaOd je prvo od uzastopnih ručnih očitanja s razlikom prema uređaju
// većom od models.NajveciIspravak koja završavaju neposredno prije zadnjeg
// ručnog (rucna[0]) ili na njemu, kad je i ono takvo (zadnjeVelika). Nula
// kad ispred njega takvih nema. Ručno bez vrijednosti uređaja uz sebe
// prekida niz, a ono uz koje je vrijednost iz kvara se preskače.
func (r *ReadingRepository) razlikaOd(ctx context.Context, l letvaStanja, rucna []rucnoZaStanje, zadnjeVelika bool) (time.Time, error) {
	var od time.Time
	if zadnjeVelika {
		od = rucna[0].kad
	}
	for _, o := range rucna[1:] {
		sirovo, uredjajKad, ima, err := r.uredjajUz(ctx, l.id, o.kad)
		if err != nil {
			return od, err
		}
		if uKvaru(l.kvar, uredjajKad) {
			continue
		}
		if !(models.StanjeIspravka{ImaRucno: ima, RucnoCm: o.cm, SirovoCm: sirovo}).PrevelikaRazlika() {
			return od, nil
		}
		od = o.kad
	}
	return od, nil
}

// ispadiPoslije upisuje u stanje ispade mjernog uređaja kojima je kraj
// poslije trenutka od: razmake između dva preuzeta očitanja dulje od
// models.IspadUredjajaSati sati. Zadnji dokazani ispad ide u IspadOd i
// IspadDo, a kraj prve duge rupe u CekaOd, kad je ijedna dokazana. Broji se
// i ispad koji je počeo prije trenutka od.
func (r *ReadingRepository) ispadiPoslije(ctx context.Context, stationID string, od time.Time, s *models.StanjeIspravka) error {
	rows, err := r.db.QueryContext(ctx, `SELECT measured_at FROM readings
		WHERE station_id = ? AND source = ? AND level_cm IS NOT NULL AND measured_at >= COALESCE((SELECT MAX(measured_at) FROM readings
			WHERE station_id = ? AND source = ? AND level_cm IS NOT NULL AND measured_at <= ?), ?)
		ORDER BY measured_at`, stationID, models.ReadingSourceImport, stationID, models.ReadingSourceImport, od.UTC(), od.UTC())
	if err != nil {
		return err
	}
	defer rows.Close()
	var vremena []time.Time
	for err == nil && rows.Next() {
		var t time.Time
		err = rows.Scan(&t)
		vremena = append(vremena, t)
	}
	vremena, err = procitano(vremena, rows, err)
	// preuzimanja se čuvaju koliko i javna očitanja, pa se čitaju sva
	preuzimanja, errP := preuzimanjaLetve(ctx, r.db, stationID, time.Time{})
	s.IspadOd, s.IspadDo, s.CekaOd = ispadi(vremena, od, preuzimanja)
	return errors.Join(err, errP)
}

// ispadi su zadnji razmak dulji od models.IspadUredjajaSati sati među
// vremenima (redom) koji završava poslije trenutka od, a za koji ovo
// računalo ima dokaz da je uređaj šutio (models.DokazanIspad), i kraj prve
// takve rupe, s dokazom ili bez njega, kad je ijedna dokazana. Prva rupa
// je ista na svakom računalu, pa i čekanje počinje u istom satu.
func ispadi(vremena []time.Time, od time.Time, preuzimanja []models.Preuzimanje) (pocetak, kraj, prviKraj time.Time) {
	var prva time.Time
	for i := 1; i < len(vremena); i++ {
		if !vremena[i].After(od) || vremena[i].Sub(vremena[i-1]) <= models.IspadUredjajaSati*time.Hour {
			continue
		}
		if prva.IsZero() {
			prva = vremena[i]
		}
		if models.DokazanIspad(vremena[i-1], vremena[i], preuzimanja) {
			pocetak, kraj = vremena[i-1], vremena[i]
		}
	}
	if kraj.IsZero() {
		return pocetak, kraj, time.Time{}
	}
	return pocetak, kraj, prva
}

// uredjajUz je vrijednost mjernog uređaja najbliža zadanom trenutku, unutar
// sat i pol, i kad ju je uređaj javio; ok je netočno kad takve nema.
func (r *ReadingRepository) uredjajUz(ctx context.Context, stationID string, kad time.Time) (int, time.Time, bool, error) {
	const blizu = 90 * time.Minute
	rows, err := r.db.QueryContext(ctx, `SELECT measured_at, COALESCE(sirovo_cm, level_cm) FROM readings
		WHERE station_id = ? AND source = ? AND level_cm IS NOT NULL AND measured_at BETWEEN ? AND ?
			AND NOT `+models.UvjetZamijenjenog("readings"),
		stationID, models.ReadingSourceImport, kad.Add(-blizu).UTC(), kad.Add(blizu).UTC())
	if err != nil {
		return 0, time.Time{}, false, err
	}
	defer rows.Close()
	najblize, vrijednost, ima := blizu+1, 0, false
	var kada time.Time
	for rows.Next() {
		var t time.Time
		var cm int
		if err := rows.Scan(&t, &cm); err != nil {
			return 0, time.Time{}, false, err
		}
		if d := t.Sub(kad).Abs(); d < najblize {
			najblize, vrijednost, kada, ima = d, cm, t.UTC(), true
		}
	}
	return vrijednost, kada, ima, rows.Err()
}
