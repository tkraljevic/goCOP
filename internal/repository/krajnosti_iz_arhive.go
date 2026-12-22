package repository

// Krajnosti letve i prvo očitanje gledaju i javna očitanja koja su iz ove
// baze obrisana jer ih drži arhiva (javna_iz_arhive.go). Bez toga bi
// najviši i najniži vodostaj javne letve pokrivali samo ono što baza još
// drži (Odluke (22. 12. 2026.)).

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"sync"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// TrenutakVodostaja je vodostaj u cijelim centimetrima u jednom trenutku
type TrenutakVodostaja struct {
	Kad time.Time
	Cm  int
}

// RazdobljeArhive je razdoblje [Od, Do) u arhivi
type RazdobljeArhive struct{ Od, Do time.Time }

// KrajnostiJavnih su krajnosti vodostaja jednog izvora letve u razdobljima
// arhive: do n najviših i najnižih u rasponu, od krajnjeg prema sredini,
// koliko ih leži izvan raspona i prvi trenutak s vodostajem (nula kad
// vodostaja nema)
type KrajnostiJavnih struct {
	Najvisa, Najniza []TrenutakVodostaja
	IzvanRaspona     int
	Prvi             time.Time
}

// RazdobljaPoUpitu je koliko razdoblja ide u jedan upit krajnosti
const RazdobljaPoUpitu = 300

// KrajnostiJavnih čita krajnosti vodostaja izvora letve u razdobljima, u
// cijelim centimetrima i s ispravljenim vodostajem gdje ga ima, kao u
// JavneVrijednosti. Jedan upit (jedan prolaz po očitanjima) pokriva do
// RazdobljaPoUpitu razdoblja.
func (r *ArhivaRepository) KrajnostiJavnih(ctx context.Context, letva, izvor string, razdoblja []RazdobljeArhive,
	najmanje, najvise, n int) (KrajnostiJavnih, error) {
	var out KrajnostiJavnih
	if r == nil {
		return out, nil
	}
	for dio := range slices.Chunk(razdoblja, RazdobljaPoUpitu) {
		k, err := r.krajnostiDijela(ctx, letva, izvor, dio, najmanje, najvise, n)
		if err != nil {
			return KrajnostiJavnih{}, fmt.Errorf("krajnosti iz arhive: %w", err)
		}
		out = spojiJavne(out, k, n)
	}
	return out, nil
}

// krajnostiDijela je jedan upit krajnosti za skupinu razdoblja
func (r *ArhivaRepository) krajnostiDijela(ctx context.Context, letva, izvor string, razdoblja []RazdobljeArhive,
	najmanje, najvise, n int) (KrajnostiJavnih, error) {
	args := make([]any, 0, 2*len(razdoblja)+12)
	for _, z := range razdoblja {
		args = append(args, z.Od.Unix(), z.Do.Unix())
	}
	args = append(args, letva, izvor, arhiva.Ispravljeni(izvor),
		najmanje, najvise, n, najmanje, najvise, n, najmanje, najvise)
	rows, err := r.db.QueryContext(ctx, `WITH r(od, do_) AS (VALUES (?, ?)`+strings.Repeat(", (?, ?)", len(razdoblja)-1)+`),
		v AS MATERIALIZED (SELECT DISTINCT o.vrijeme AS vrijeme,
				CAST(ROUND(COALESCE(i.vrijednost, o.vrijednost)) AS INTEGER) AS cm
			FROM r JOIN nizovi n ON n.letva = ? AND n.izvor = ? AND n.velicina = 'vodostaj'
			JOIN ocitanja o ON o.niz = n.id AND o.vrijeme >= r.od AND o.vrijeme < r.do_
			LEFT JOIN nizovi ni ON ni.letva = n.letva AND ni.izvor = ? AND ni.velicina = 'vodostaj'
			LEFT JOIN ocitanja i ON i.niz = ni.id AND i.vrijeme = o.vrijeme
			WHERE o.vrijednost IS NOT NULL)
		SELECT 0, vrijeme, cm FROM (SELECT vrijeme, cm FROM v WHERE cm BETWEEN ? AND ? ORDER BY cm DESC, vrijeme LIMIT ?)
		UNION ALL SELECT 1, vrijeme, cm FROM (SELECT vrijeme, cm FROM v WHERE cm BETWEEN ? AND ? ORDER BY cm, vrijeme LIMIT ?)
		UNION ALL SELECT 2, COUNT(*), 0 FROM v WHERE cm < ? OR cm > ?
		UNION ALL SELECT 3, MIN(vrijeme), 0 FROM v`, args...)
	if err != nil {
		return KrajnostiJavnih{}, err
	}
	defer rows.Close()
	var out KrajnostiJavnih
	for rows.Next() {
		var vrsta, cm int
		var kad sql.NullInt64
		if err := rows.Scan(&vrsta, &kad, &cm); err != nil {
			return KrajnostiJavnih{}, err
		}
		out.dodaj(vrsta, kad, cm)
	}
	return out, rows.Err()
}

// dodaj upisuje redak upita krajnosti: 0 najviši, 1 najniži, 2 broj izvan
// raspona, 3 prvi trenutak
func (k *KrajnostiJavnih) dodaj(vrsta int, kad sql.NullInt64, cm int) {
	t := TrenutakVodostaja{Kad: time.Unix(kad.Int64, 0).UTC(), Cm: cm}
	switch {
	case vrsta == 0:
		k.Najvisa = append(k.Najvisa, t)
	case vrsta == 1:
		k.Najniza = append(k.Najniza, t)
	case vrsta == 2:
		k.IzvanRaspona = int(kad.Int64)
	case kad.Valid:
		k.Prvi = t.Kad
	}
}

// spojiJavne spaja krajnosti dviju skupina razdoblja
func spojiJavne(a, b KrajnostiJavnih, n int) KrajnostiJavnih {
	return KrajnostiJavnih{IzvanRaspona: a.IzvanRaspona + b.IzvanRaspona, Prvi: ranije(a.Prvi, b.Prvi),
		Najvisa: krajnjih(append(slices.Clone(a.Najvisa), b.Najvisa...), n, true),
		Najniza: krajnjih(append(slices.Clone(a.Najniza), b.Najniza...), n, false)}
}

// ranije je raniji od dva trenutka; nula znači da trenutka nema
func ranije(a, b time.Time) time.Time {
	if a.IsZero() || (!b.IsZero() && b.Before(a)) {
		return b
	}
	return a
}

// krajnjih je do n krajnjih vodostaja, od krajnjeg prema sredini, uz jednake
// vrijednosti prvo raniji
func krajnjih(t []TrenutakVodostaja, n int, silazno bool) []TrenutakVodostaja {
	slices.SortStableFunc(t, func(a, b TrenutakVodostaja) int {
		if d := poredakCm(a.Cm, b.Cm, silazno); d != 0 {
			return d
		}
		return a.Kad.Compare(b.Kad)
	})
	return t[:min(n, len(t))]
}

// poredakCm je poredak dvaju vodostaja, silazno ili uzlazno
func poredakCm(a, b int, silazno bool) int {
	if silazno {
		return cmp.Compare(b, a)
	}
	return cmp.Compare(a, b)
}

// VrijediKrajnostiArhive je koliko se krajnosti iz arhive pamte. Zaborav i
// novi paket mijenjaju ključ, a noćna gradnja može ispraviti vodostaj u već
// zaboravljenom razdoblju, pa se ni bez toga ne pamte dulje.
const VrijediKrajnostiArhive = time.Hour

// DubinaKrajnostiArhive je koliko se najviših i najnižih vodostaja iz
// arhive čita i pamti, koliko god ih tko traži: zapamćeno tada vrijedi i
// za krajnosti bez sita (jedan kandidat) i za prvo očitanje, a sito
// (service.KandidataKrajnosti) nikad ne dobije manje kandidata nego iz baze.
const DubinaKrajnostiArhive = 50

// krajnostiArhive su krajnosti letve iz zaboravljenih razdoblja arhive:
// sirovi rezultat upita, bez presude sita, jer ručna oznaka kvara mora
// djelovati odmah
type krajnostiArhive struct {
	najvisa, najniza []KandidatKrajnosti
	izvan            int
	prvi             time.Time
}

// zapamceneKrajnosti su krajnosti iz arhive po letvi, s ključem iz kojeg su
// računate
type zapamceneKrajnosti struct {
	mu    sync.Mutex
	letve map[string]zapamcena
}

type zapamcena struct {
	kljuc string
	kad   time.Time
	k     krajnostiArhive
}

func (z *zapamceneKrajnosti) uzmi(letva, kljuc string) (krajnostiArhive, bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	x, ima := z.letve[letva]
	if !ima || x.kljuc != kljuc || time.Since(x.kad) > VrijediKrajnostiArhive {
		return krajnostiArhive{}, false
	}
	return x.k, true
}

func (z *zapamceneKrajnosti) spremi(letva, kljuc string, k krajnostiArhive) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.letve == nil {
		z.letve = map[string]zapamcena{}
	}
	z.letve[letva] = zapamcena{kljuc: kljuc, kad: time.Now(), k: k}
}

// krajnostiIzArhive su krajnosti letve iz razdoblja koja je baza zaboravila.
// Kad razdoblja postoje, a arhiva nije otvorena, vraća
// ErrArhivaZaboravljenih: krajnost samo iz baze bila bi krajnost samo
// zadnjih dana.
func (r *ReadingRepository) krajnostiIzArhive(ctx context.Context, stationID, letva string, od, do, n int) (krajnostiArhive, error) {
	razdoblja, err := r.Zaboravljeno(ctx, []string{stationID}, time.Time{}, time.Time{})
	if err != nil || len(razdoblja) == 0 {
		return krajnostiArhive{}, err
	}
	if r.javna == nil || r.javna.arhiva() == nil {
		return krajnostiArhive{}, ErrArhivaZaboravljenih
	}
	arh := r.javna.arhiva()
	d := max(n, DubinaKrajnostiArhive)
	kljuc := kljucKrajnosti(arh, razdoblja, letva, od, do, d)
	if k, ima := r.javna.krajnosti.uzmi(stationID, kljuc); ima {
		return k.prvih(n), nil
	}
	var out krajnostiArhive
	for origin, rz := range razdobljaPoIzvoru(razdoblja) {
		izvor := r.javna.izvori[origin]
		if izvor == "" {
			continue
		}
		k, err := arh.KrajnostiJavnih(ctx, letva, izvor, rz, od, do, d)
		if err != nil {
			return krajnostiArhive{}, err
		}
		out.dodaj(k, origin, d)
	}
	r.javna.krajnosti.spremi(stationID, kljuc, out)
	return out.prvih(n), nil
}

// prvih su krajnosti s do n kandidata svake strane
func (k krajnostiArhive) prvih(n int) krajnostiArhive {
	k.najvisa = slices.Clone(k.najvisa[:min(n, len(k.najvisa))])
	k.najniza = slices.Clone(k.najniza[:min(n, len(k.najniza))])
	return k
}

// dodaj dodaje krajnosti jednog izvora
func (k *krajnostiArhive) dodaj(j KrajnostiJavnih, origin string, n int) {
	k.izvan += j.IzvanRaspona
	k.prvi = ranije(k.prvi, j.Prvi)
	k.najvisa = spojiKandidate(k.najvisa, kandidatiArhive(j.Najvisa, models.ExtremeMax, origin), n, true)
	k.najniza = spojiKandidate(k.najniza, kandidatiArhive(j.Najniza, models.ExtremeMin, origin), n, false)
}

// razdobljaPoIzvoru su zaboravljena razdoblja po podrijetlu, kako ih drži
// arhiva: od punog sata, jer razdoblje počinje na obrisanom očitanju, a
// arhiva drži puni sat. Trenutak u dva razdoblja upit uzima jednom.
func razdobljaPoIzvoru(razdoblja []ZaboravljenoRazdoblje) map[string][]RazdobljeArhive {
	out := map[string][]RazdobljeArhive{}
	for _, z := range razdoblja {
		out[z.Origin] = append(out[z.Origin], RazdobljeArhive{Od: z.Od.Truncate(time.Hour), Do: z.Do})
	}
	return out
}

// kljucKrajnosti je ključ zapamćenih krajnosti: čitač arhive (paket ga
// zamijeni), zaboravljena razdoblja (noćni zaborav ih mijenja), letva,
// raspon i broj kandidata
func kljucKrajnosti(arh *ArhivaRepository, razdoblja []ZaboravljenoRazdoblje, letva string, od, do, n int) string {
	h := fnv.New64a()
	for _, z := range razdoblja {
		_, _ = fmt.Fprintf(h, "%s|%d|%d;", z.Origin, z.Od.UnixNano(), z.Do.UnixNano()) // pisanje u hash ne vraća grešku
	}
	return fmt.Sprintf("%p|%s|%d|%d|%d|%d|%x", arh, letva, od, do, n, len(razdoblja), h.Sum64())
}

// kandidatiArhive su vodostaji iz arhive kao kandidati krajnosti
func kandidatiArhive(t []TrenutakVodostaja, kind, origin string) []KandidatKrajnosti {
	out := make([]KandidatKrajnosti, 0, len(t))
	for _, x := range t {
		out = append(out, KandidatKrajnosti{Kad: x.Kad, IzArhive: true, KrajnostIzNiza: models.KrajnostIzNiza{Kind: kind,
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
		if d := poredakCm(a.LevelCm, b.LevelCm, silazno); d != 0 {
			return d
		}
		return a.Kad.Compare(b.Kad)
	})
	return out[:min(n, len(out))]
}

// prvoIzArhive je prvi trenutak s vodostajem koji je baza zaboravila jer ga
// drži arhiva; nula kad takvog nema ili se arhiva ne da pročitati
func (r *ReadingRepository) prvoIzArhive(ctx context.Context, stationID string) time.Time {
	letva := r.sifraPostaje(ctx, stationID)
	od, do := models.RasponVodostaja(models.JeLetvaAkumulacijeHEP(letva))
	k, err := r.krajnostiIzArhive(ctx, stationID, letva, od, do, 1)
	if err != nil {
		return time.Time{}
	}
	return k.prvi
}
