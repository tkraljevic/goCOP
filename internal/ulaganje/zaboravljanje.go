package ulaganje

// Zaboravljanje je jedino mjesto u programu koje briše izmjerene vrijednosti.
//
// Zato je odvojeno od ulaganja i zato provjerava iznova. Ulaganje je već jednom
// provjerilo da je sve u arhivi, ali između ta dva koraka arhiva se mogla
// izgraditi iznova, datoteka se mogla maknuti iz stabla ili je netko mogao
// vratiti stariju arhivu iz paketa. Mjerenje se ne da ponoviti, pa se provjera
// ponavlja neposredno prije brisanja.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// ZaUpospremanje je jedna letva s očitanjima koja su uložena a još stoje u
// operativnoj bazi.
type ZaPospremanje struct {
	StationID string
	Letva     string
	Naziv     string
	Broj      int
	Od, Do    time.Time
	Oznake    string // izdanja pod kojima su uložena
}

// NeZaboravljajRucnoDana je koliko kalendarskih dana ručno očitanje ostaje
// u bazi i kad je uloženo, računato od zagrebačke ponoći. Svježa arhiva iz
// stabla miče ručno očitanje koje je sama upisala, a u bazi ga više nema,
// za zadnjih dvanaest dana, pa bi bez toga maknula i ono što je
// pospremanje obrisalo. Odluke (19. 12. 2026.).
const NeZaboravljajRucnoDana = 13

// sat je trenutak po kojem se računa starost ručnog očitanja; testovi ga
// pomiču.
var sat = time.Now

// zaZaboravljanje je uvjet upita za uložena očitanja koja se smiju
// zaboraviti, uz izvor RUČNO i granicu starosti ručnog kao argumente.
const zaZaboravljanje = `r.izdanje IS NOT NULL AND r.izdanje <> '' AND NOT (r.source = ? AND r.measured_at >= ?)`

// mladoRucno su argumenti uvjeta zaZaboravljanje: ručno očitanje od
// zagrebačke ponoći prije NeZaboravljajRucnoDana dana ostaje.
func mladoRucno() []any {
	d := sat().In(models.Zagreb)
	granica := time.Date(d.Year(), d.Month(), d.Day()-NeZaboravljajRucnoDana, 0, 0, 0, 0, models.Zagreb)
	return []any{models.ReadingSourceManual, granica.UTC()}
}

// Pospremivo popisuje što čeka zaboravljanje, po letvi. Uložena očitanja
// koja pospremanje ne briše (ostajuUBazi) ne broje se.
func Pospremivo(ctx context.Context, baza *sql.DB) ([]ZaPospremanje, error) {
	out, err := ulozenoPoLetvi(ctx, baza)
	if err != nil {
		return nil, err
	}
	ostaju, err := ostajuUBazi(ctx, baza)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Broj -= ostaju[out[i].StationID]
	}
	return slices.DeleteFunc(out, func(z ZaPospremanje) bool { return z.Broj <= 0 }), nil
}

// ulozenoPoLetvi broji uložena očitanja po letvi.
func ulozenoPoLetvi(ctx context.Context, baza *sql.DB) ([]ZaPospremanje, error) {
	rows, err := baza.QueryContext(ctx, `
		SELECT s.id, s.code, s.name, count(*), min(r.measured_at), max(r.measured_at),
		       group_concat(DISTINCT r.izdanje)
		FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE `+zaZaboravljanje+`
		GROUP BY s.id ORDER BY s.name`, mladoRucno()...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ZaPospremanje
	for rows.Next() {
		var z ZaPospremanje
		// min() i max() gube tip stupca, pa ih upravljač vraća kao tekst i
		// izravno skeniranje u time.Time padne. Prva izvedba je tu grešku
		// progutala i odjeljak se jednostavno nije pojavio.
		var od, do string
		if err := rows.Scan(&z.StationID, &z.Letva, &z.Naziv, &z.Broj, &od, &do, &z.Oznake); err != nil {
			return nil, err
		}
		z.Od, z.Do = procitajVrijeme(od), procitajVrijeme(do)
		out = append(out, z)
	}
	return out, rows.Err()
}

// ostajuUBazi broji po letvi uložena očitanja koja pospremanje ne briše
// (izvanArhive ili s nepregledanim ispravkom), da se letva s njima ne nudi
// za pospremanje zauvijek. Izvan arhive su samo sumnjiva, ručna i ona s
// kotom vode, pa se uz ona s ispravkom čitaju samo ona.
func ostajuUBazi(ctx context.Context, baza *sql.DB) (map[string]int, error) {
	nepregledana, err := ledger.NepregledaniZapisi(ctx, baza, repository.EntityReadings)
	if err != nil {
		return nil, err
	}
	oznake, err := json.Marshal(slices.Collect(maps.Keys(nepregledana)))
	if err != nil {
		return nil, err
	}
	rows, err := baza.QueryContext(ctx, `
		SELECT r.id, r.station_id, r.level_cm, r.kota_cm, r.temp_c, r.flow_m3s, r.quality, r.source, r.vrsta_biljeske
		FROM readings r
		WHERE `+zaZaboravljanje+` AND (r.quality = ? OR r.source = ? OR r.kota_cm IS NOT NULL OR r.id IN (SELECT value FROM json_each(?)))`,
		append(mladoRucno(), models.QualityUncertain, models.ReadingSourceManual, string(oznake))...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id, letva string
		var r models.Reading
		var level, kota sql.NullInt64
		var temp, flow sql.NullFloat64
		if err := rows.Scan(&id, &letva, &level, &kota, &temp, &flow, &r.Quality, &r.Source, &r.VrstaBiljeske); err != nil {
			return nil, err
		}
		r.KotaCm = brojIliNil(kota)
		r.LevelCm, r.TempC, r.FlowM3s = brojIliNil(level), decimalniIliNil(temp), decimalniIliNil(flow)
		if izvanArhive(r) || nepregledana[id] {
			out[letva]++
		}
	}
	return out, rows.Err()
}

func brojIliNil(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}

func decimalniIliNil(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	return &n.Float64
}

// procitajVrijeme čita ono što upravljač vrati iz agregata. Neupotrebljiv zapis
// nije razlog da se letva ne pokaže: razdoblje je opis, a brisanje se ravna po
// provjeri u arhivi.
func procitajVrijeme(s string) time.Time {
	for _, oblik := range []string{
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05 -0700 MST",
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(oblik, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// IshodPospremanja je što je zaboravljanje napravilo.
type IshodPospremanja struct {
	Letva      string
	Provjereno int
	Obrisano   int
	Verzija    int
}

// Zaboravi briše uložena očitanja jedne letve i njihove verzije — ali tek
// nakon što je svaka vrijednost ponovno nađena u arhivi. Ako i jedna nedostaje,
// ne briše se ništa: bolje da baza ostane velika nego da mjerenje nestane.
// Ručno očitanje mlađe od NeZaboravljajRucnoDana ostaje, a ostaje i
// očitanje koje ne ide u arhivu (izvanArhive) i ono s ispravkom koji se ne
// vidi, a nitko ga nije pregledao (ledger.NepregledaniZapisi).
func Zaboravi(ctx context.Context, baza *sql.DB, arhivaPut, stationID string,
	zapisi io.Writer) (*IshodPospremanja, error) {
	if zapisi == nil {
		zapisi = io.Discard
	}
	nepregledana, err := ledger.NepregledaniZapisi(ctx, baza, repository.EntityReadings)
	if err != nil {
		return nil, err
	}
	// Čita se i podrijetlo, jer se po njemu zna u kojem nizu vrijednost mora
	// biti. Brisanje se ne smije osloniti na to da je negdje u arhivi nešto s
	// istim vremenom — mora biti baš ta vrijednost u baš tom nizu.
	rows, err := baza.QueryContext(ctx, `
		SELECT r.id, r.measured_at, r.level_cm, r.sirovo_cm, r.kota_cm, r.temp_c, r.flow_m3s, r.flow_method, r.flow_note,
		       r.quality, r.source, r.vrsta_biljeske, s.code, s.umjerenje_odsjecak, s.umjerenje_nagib
		FROM readings r JOIN stations s ON s.id = r.station_id
		WHERE r.station_id = ? AND `+zaZaboravljanje+`
		ORDER BY r.measured_at`, append([]any{stationID}, mladoRucno()...)...)
	if err != nil {
		return nil, err
	}
	var ids []string
	var ocitanja []models.Reading
	var postaja models.Station
	for rows.Next() {
		var r models.Reading
		var id string
		var level, sirovo, kota sql.NullInt64
		var temp, flow, odsjecak, nagib sql.NullFloat64
		if err := rows.Scan(&id, &r.MeasuredAt, &level, &sirovo, &kota, &temp, &flow, &r.FlowMethod, &r.FlowNote,
			&r.Quality, &r.Source, &r.VrstaBiljeske, &postaja.Code, &odsjecak, &nagib); err != nil {
			rows.Close()
			return nil, err
		}
		postaja.UmjerenjeOdsjecak, postaja.UmjerenjeNagib = decimalniIliNil(odsjecak), decimalniIliNil(nagib)
		r.SirovoCm, r.KotaCm = brojIliNil(sirovo), brojIliNil(kota)
		r.LevelCm, r.TempC, r.FlowM3s = brojIliNil(level), decimalniIliNil(temp), decimalniIliNil(flow)
		if izvanArhive(r) || nepregledana[id] {
			continue // nije u arhivi ili čeka pregled, pa ostaje u bazi
		}
		ids = append(ids, id)
		ocitanja = append(ocitanja, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("ta letva nema uloženih očitanja koja bi se pospremila")
	}
	letva := postaja.Code

	razvrstano, _ := razvrstaj(ocitanja, postaja.Umjerenje())
	nizovi, err := nizoviZaPospremanje(arhivaPut, letva, razvrstano)
	if err != nil {
		return nil, err
	}
	ukupno := 0
	for _, n := range nizovi {
		ukupno += len(n.Redci)
	}

	javi(zapisi, "provjeravam je li sve u arhivi", 0, 0)
	nedostaje, err := ProvjeriUArhivi(arhivaPut, letva, nizovi)
	if err != nil {
		return nil, err
	}
	if nedostaje > 0 {
		return nil, fmt.Errorf("provjera pala: %d od %d vrijednosti nije u arhivi — ništa se ne briše",
			nedostaje, ukupno)
	}
	fmt.Fprintf(zapisi, "provjera: svih %d vrijednosti je u arhivi\n", ukupno)

	javi(zapisi, "brišem uložena očitanja", 0, 0)
	obrisano, verzija, err := zaboraviUlozena(ctx, baza, ids)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(zapisi, "obrisano: %d očitanja i %d verzija\n", obrisano, verzija)
	fmt.Fprintln(zapisi, "prostor se vraća tek nakon VACUUM (Administracija → Održavanje baze)")
	return &IshodPospremanja{Letva: letva, Provjereno: ukupno,
		Obrisano: obrisano, Verzija: verzija}, nil
}

// nizoviZaPospremanje slaže popis nizova koje Zaboravi provjerava u arhivi, sa
// zatečenom vrstom svakog izvora. Greška čitanja arhive zaustavlja pospremanje.
func nizoviZaPospremanje(arhivaPut, letva string, r razvrstano) ([]UNizu, error) {
	nizovi := []UNizu{
		{Izvor: IzvorDojave, Velicina: "vodostaj", Redci: r.mjereno},
		{Izvor: arhiva.Ispravljeni(IzvorDojave), Velicina: "vodostaj", Redci: r.ispravljeno},
		{Izvor: IzvorRucnog, Velicina: "vodostaj", Redci: r.rucno},
		{Izvor: "preracun-" + IzvorDojave, Velicina: "vodostaj", Redci: r.preracunato},
	}
	// temperatura i protok stoje pod istim izvorom i vrstom kao vodostaj
	// tog očitanja
	for _, d := range r.dodatne {
		izvor := IzvorDojave
		if d.Rucno {
			izvor = IzvorRucnog
		}
		nizovi = append(nizovi, UNizu{Izvor: izvor, Velicina: d.Velicina, Redci: d.Redci})
	}
	for i := range nizovi {
		v, err := zatecenaVrsta(arhivaPut, letva, nizovi[i].Izvor)
		if err != nil {
			return nil, err
		}
		nizovi[i].Vrsta = v
	}
	return nizovi, nil
}

// zaboraviUlozena briše očitanja i njihove verzije. Radi se tek nakon što je
// provjereno da su u arhivi, i samo nad onima koji su označeni izdanjem.
func zaboraviUlozena(ctx context.Context, baza *sql.DB, ids []string) (int, int, error) {
	tx, err := baza.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	var ocitanja, verzija int
	for _, id := range ids {
		res, err := tx.ExecContext(ctx, `DELETE FROM readings WHERE id=? AND izdanje<>''`, id)
		if err != nil {
			return ocitanja, verzija, err
		}
		k, _ := res.RowsAffected()
		if k == 0 {
			continue // nije označeno kao uloženo; ne dira se
		}
		ocitanja += int(k)
		res, err = tx.ExecContext(ctx,
			`DELETE FROM record_versions WHERE entity='readings' AND entity_id=?`, id)
		if err != nil {
			return ocitanja, verzija, err
		}
		k, _ = res.RowsAffected()
		verzija += int(k)
	}
	return ocitanja, verzija, tx.Commit()
}
