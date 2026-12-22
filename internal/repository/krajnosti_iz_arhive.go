package repository

// Krajnosti letve i prvo očitanje gledaju i javna očitanja koja su iz ove
// baze obrisana jer ih drži arhiva (javna_iz_arhive.go). Bez toga bi
// najviši i najniži vodostaj javne letve pokrivali samo ono što baza još
// drži (Odluke (22. 12. 2026.)).

import (
	"context"
	"fmt"
	"slices"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// TrenutakVodostaja je vodostaj u cijelim centimetrima u jednom trenutku
type TrenutakVodostaja struct {
	Kad time.Time
	Cm  int
}

// vodostajiJavnih je upit vodostaja jednog izvora letve u [od, do), u
// cijelim centimetrima, s ispravljenim vodostajem gdje ga ima, kao u
// JavneVrijednosti. Argumenti: ispravljeni izvor, letva, izvor, od, do.
const vodostajiJavnih = `SELECT o.vrijeme AS vrijeme,
		CAST(ROUND(COALESCE(i.vrijednost, o.vrijednost)) AS INTEGER) AS cm
	FROM nizovi n JOIN ocitanja o ON o.niz = n.id
	LEFT JOIN nizovi ni ON ni.letva = n.letva AND ni.izvor = ? AND ni.velicina = 'vodostaj'
	LEFT JOIN ocitanja i ON i.niz = ni.id AND i.vrijeme = o.vrijeme
	WHERE n.letva = ? AND n.izvor = ? AND n.velicina = 'vodostaj' AND o.vrijednost IS NOT NULL
		AND o.vrijeme >= ? AND o.vrijeme < ?`

// KrajnjiJavni su do n najviših (silazno) ili najnižih vodostaja izvora
// letve u [od, do) unutar raspona najmanje–najvise, od krajnjeg prema
// sredini; uz jednake vrijednosti prvo raniji.
func (r *ArhivaRepository) KrajnjiJavni(ctx context.Context, letva, izvor string, od, do time.Time,
	najmanje, najvise, n int, silazno bool) ([]TrenutakVodostaja, error) {
	if r == nil || n < 1 {
		return nil, nil
	}
	smjer := "ASC"
	if silazno {
		smjer = "DESC"
	}
	rows, err := r.db.QueryContext(ctx, `SELECT vrijeme, cm FROM (`+vodostajiJavnih+`)
		WHERE cm BETWEEN ? AND ? ORDER BY cm `+smjer+`, vrijeme ASC LIMIT ?`,
		arhiva.Ispravljeni(izvor), letva, izvor, od.Unix(), do.Unix(), najmanje, najvise, n)
	if err != nil {
		return nil, fmt.Errorf("krajnosti iz arhive: %w", err)
	}
	defer rows.Close()
	var out []TrenutakVodostaja
	for rows.Next() {
		var kad int64
		var t TrenutakVodostaja
		if err := rows.Scan(&kad, &t.Cm); err != nil {
			return nil, err
		}
		t.Kad = time.Unix(kad, 0).UTC()
		out = append(out, t)
	}
	return out, rows.Err()
}

// JavnihIzvanRaspona je koliko vodostaja izvora letve u [od, do) leži
// izvan raspona najmanje–najvise
func (r *ArhivaRepository) JavnihIzvanRaspona(ctx context.Context, letva, izvor string, od, do time.Time,
	najmanje, najvise int) (int, error) {
	if r == nil {
		return 0, nil
	}
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (`+vodostajiJavnih+`) WHERE cm < ? OR cm > ?`,
		arhiva.Ispravljeni(izvor), letva, izvor, od.Unix(), do.Unix(), najmanje, najvise).Scan(&n)
	return n, err
}

// krajnostiIzArhive dodaje kandidatima krajnosti letve javna očitanja iz
// arhive za razdoblja koja je baza zaboravila. Kad razdoblja postoje, a
// arhiva nije otvorena, vraća ErrArhivaZaboravljenih: krajnost samo iz
// baze bila bi krajnost samo zadnjih dana.
func (r *ReadingRepository) krajnostiIzArhive(ctx context.Context, stationID string, out *KandidatiKrajnosti,
	od, do, n int) error {
	razdoblja, err := r.Zaboravljeno(ctx, []string{stationID}, time.Time{}, time.Time{})
	if err != nil || len(razdoblja) == 0 {
		return err
	}
	if r.javna == nil || r.javna.arhiva() == nil {
		return ErrArhivaZaboravljenih
	}
	arh := r.javna.arhiva()
	for _, z := range razdoblja {
		if izvor := r.javna.izvori[z.Origin]; izvor != "" {
			if err := arh.dodajKrajnosti(ctx, out, z, izvor, od, do, n); err != nil {
				return err
			}
		}
	}
	return nil
}

// dodajKrajnosti dodaje kandidatima krajnosti vodostaje jednog
// zaboravljenog razdoblja iz arhive
func (arh *ArhivaRepository) dodajKrajnosti(ctx context.Context, out *KandidatiKrajnosti, z ZaboravljenoRazdoblje,
	izvor string, od, do, n int) error {
	// razdoblje počinje na obrisanom očitanju, a arhiva drži puni sat
	pocetak := z.Od.Truncate(time.Hour)
	visa, err := arh.KrajnjiJavni(ctx, out.Letva, izvor, pocetak, z.Do, od, do, n, true)
	if err != nil {
		return err
	}
	niza, err := arh.KrajnjiJavni(ctx, out.Letva, izvor, pocetak, z.Do, od, do, n, false)
	if err != nil {
		return err
	}
	izvan, err := arh.JavnihIzvanRaspona(ctx, out.Letva, izvor, pocetak, z.Do, od, do)
	if err != nil {
		return err
	}
	out.IzvanRaspona += izvan
	out.Najvisa = spojiKandidate(out.Najvisa, kandidatiArhive(visa, models.ExtremeMax, z.Origin), n, true)
	out.Najniza = spojiKandidate(out.Najniza, kandidatiArhive(niza, models.ExtremeMin, z.Origin), n, false)
	return nil
}

// kandidatiArhive su vodostaji iz arhive kao kandidati krajnosti
func kandidatiArhive(t []TrenutakVodostaja, kind, origin string) []KandidatKrajnosti {
	out := make([]KandidatKrajnosti, 0, len(t))
	for _, x := range t {
		out = append(out, KandidatKrajnosti{Kad: x.Kad, KrajnostIzNiza: models.KrajnostIzNiza{Kind: kind,
			LevelCm: x.Cm, OnDate: x.Kad.In(models.Zagreb).Format("2006-01-02"), Izvor: origin, Odakle: "očitanja"}})
	}
	return out
}

// spojiKandidate spaja kandidate iz baze i iz arhive u do n krajnjih, od
// krajnjeg prema sredini, uz jednake vrijednosti prvo raniji. Trenutak koji
// je i u bazi i u arhivi uzima se jednom, iz baze.
func spojiKandidate(baza, arh []KandidatKrajnosti, n int, silazno bool) []KandidatKrajnosti {
	out := slices.Clone(baza)
	for _, k := range arh {
		if !slices.ContainsFunc(out, func(b KandidatKrajnosti) bool { return b.Kad.Equal(k.Kad) }) {
			out = append(out, k)
		}
	}
	slices.SortStableFunc(out, func(a, b KandidatKrajnosti) int {
		d := a.LevelCm - b.LevelCm
		if silazno {
			d = -d
		}
		if d != 0 {
			return d
		}
		return a.Kad.Compare(b.Kad)
	})
	return out[:min(n, len(out))]
}

// prvoZaboravljeno je najraniji trenutak koji je baza zaboravila jer ga drži
// arhiva; nula kad takvog nema
func (r *ReadingRepository) prvoZaboravljeno(ctx context.Context, stationID string) time.Time {
	razdoblja, err := r.Zaboravljeno(ctx, []string{stationID}, time.Time{}, time.Time{})
	if err != nil {
		return time.Time{}
	}
	var prvo time.Time
	for _, z := range razdoblja {
		if prvo.IsZero() || z.Od.Before(prvo) {
			prvo = z.Od
		}
	}
	return prvo
}
