package prognoza

// Prorjeđivanje starih izdanja (plan optimizacije diska, korak 3c; Odluke
// (17. 10. 2026.) i (2. 12. 2026.)). Izdanja mlađa od DrziSvaIzdanjaDana
// ostaju sva. Od starijih ostaju sva u danima događaja i pojasu oko njih
// (CuvaniDani), u danima niske vode jedno svakih 6 sati, a u ostalim danima
// jedno. Sat koji ostaje pomiče se iz dana u dan, da ostanu izdanja iz
// svih doba dana (elektrane na Dravi imaju dnevni ritam). Uz njega svaki dan
// ostaje i jutarnje izdanje (JutarnjiSat), da se za svaki dan može
// usporediti s jutarnjim mađarskim i srpskim prognozama (Odluke
// (10. 12. 2026.)). Tuđe prognoze (tablica tude) se ne prorjeđuju: ostaju
// sve.
//
// Brisanje je nepovratno: ne radi dok traje obrana, a pozivatelj ga zove
// tek kad je toga dana prepoznavanje dana događaja prošlo s arhivom. Stara
// izdanja ne mogu doći natrag razmjenom, jer ih knjiga drži samo tjedan.

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
)

// DrziSvaIzdanjaDana: mlađa izdanja ostaju sva
const DrziSvaIzdanjaDana = 90

// posaoProrjedjivanja: pod ovim imenom dani_dogadaja_do pamti zadnji sat
// do kojeg su izdanja prorijeđena
const posaoProrjedjivanja = "prorjedjivanje"

// danIzdanja su izdanja (sati, UTC) jednog dana (našeg) koja se brišu
type danIzdanja struct {
	dan   string
	brisi []int64
	do    int64 // zadnji sat dana s izdanjem, granica obrađenog
}

// satUTC je sat izdanja kao trenutak
func satUTC(h int64) time.Time { return time.Unix(h*3600, 0) }

// JutarnjiSat je sat (naš) jutarnjeg izdanja koje ostaje svaki dan
const JutarnjiSat = 7

// zadrzaniSati su sati dana (naši, 0–23, poredani) čija izdanja ostaju:
// jedan sat, a uz nisku vodu svaki šesti; sat se pomiče za jedan svaki dan.
// Jutarnji sat ostaje uvijek.
func zadrzaniSati(dan string, niska bool) []int {
	d, _ := time.Parse(time.DateOnly, dan) // dan je iz danPo
	n := int(d.Unix() / 86400)
	sati := []int{n % 24}
	if niska {
		p := n % 6
		sati = []int{p, p + 6, p + 12, p + 18}
	}
	if !slices.Contains(sati, JutarnjiSat) {
		sati = append(sati, JutarnjiSat)
		slices.Sort(sati)
	}
	return sati
}

// zadrzanaIzdanja: za svaki zadržani sat najbliže izdanje toga dana
func zadrzanaIzdanja(sati []int64, ciljni []int) map[int64]bool {
	out := map[int64]bool{}
	for _, c := range ciljni {
		naj, razlika := int64(0), math.MaxInt
		for _, h := range sati {
			if r := max(satUTC(h).In(models.Zagreb).Hour()-c, c-satUTC(h).In(models.Zagreb).Hour()); r < razlika {
				naj, razlika = h, r
			}
		}
		out[naj] = true
	}
	return out
}

// skokom čita različite vrijednosti stupca po ključu, jednu po jednu, bez
// čitanja cijele tablice; upit uzima zadnju pročitanu vrijednost kao
// zadnji parametar
func skokom(db *sql.DB, upit string, prije ...any) ([]string, error) {
	var out []string
	zadnji := ""
	for {
		err := db.QueryRow(upit, append(slices.Clone(prije), zadnji)...).Scan(&zadnji)
		if errors.Is(err, sql.ErrNoRows) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("prorjeđivanje: %w", err)
		}
		out = append(out, zadnji)
	}
}

// kljucLetve je letva i veličina (vodostaj, protok); dnevne nemaju veličinu
type kljucLetve struct{ letva, velicina string }

// kljuceviTablice su letve (i veličine, kad ih tablica ima u ključu)
func kljuceviTablice(db *sql.DB, tablica string, sVelicinom bool) ([]kljucLetve, error) {
	letve, err := skokom(db, `SELECT letva FROM `+tablica+` WHERE letva > ? ORDER BY letva LIMIT 1`)
	if err != nil || !sVelicinom {
		return pretvoriLetve(letve), err
	}
	var out []kljucLetve
	for _, l := range letve {
		velicine, err := skokom(db, `SELECT velicina FROM `+tablica+` WHERE letva = ? AND velicina > ? ORDER BY velicina LIMIT 1`, l)
		if err != nil {
			return nil, err
		}
		for _, v := range velicine {
			out = append(out, kljucLetve{l, v})
		}
	}
	return out, nil
}

func pretvoriLetve(letve []string) []kljucLetve {
	out := make([]kljucLetve, len(letve))
	for i, l := range letve {
		out[i] = kljucLetve{letva: l}
	}
	return out
}

// tablicaIzdanja je tablica s izdanjima; s letvom (i veličinom) ispred
// sata izdanja u ključu briše se po letvi, da se ne čita cijela tablica
type tablicaIzdanja struct {
	ime        string
	poLetvi    bool
	sVelicinom bool
	kljucevi   []kljucLetve
}

// tabliceIzdanja su sve tablice u kojima izdanje ima zapis
func tabliceIzdanja(db *sql.DB) ([]tablicaIzdanja, error) {
	t := []tablicaIzdanja{{ime: "izdanja"}, {ime: "izbor"}, {ime: "kisa_izdanja"},
		{ime: "izdane", poLetvi: true, sVelicinom: true}, {ime: "dnevne", poLetvi: true}}
	for i := range t {
		if !t[i].poLetvi {
			continue
		}
		k, err := kljuceviTablice(db, t[i].ime, t[i].sVelicinom)
		if err != nil {
			return nil, err
		}
		t[i].kljucevi = k
	}
	return t, nil
}

// uvjetKljuca je uvjet na letvu (i veličinu) i njegovi parametri
func (t tablicaIzdanja) uvjetKljuca(k kljucLetve) (string, []any) {
	if t.sVelicinom {
		return `letva = ? AND velicina = ? AND `, []any{k.letva, k.velicina}
	}
	return `letva = ? AND `, []any{k.letva}
}

// satiIzdanja su svi sati izdanja iza od i prije do u tablici
func (t tablicaIzdanja) satiIzdanja(db *sql.DB, od, do int64, sati map[int64]bool) error {
	kljucevi := t.kljucevi
	if !t.poLetvi {
		kljucevi = []kljucLetve{{}}
	}
	for _, k := range kljucevi {
		uvjet, args := "", []any{}
		if t.poLetvi {
			uvjet, args = t.uvjetKljuca(k)
		}
		rows, err := db.Query(`SELECT DISTINCT izdano FROM `+t.ime+` WHERE `+uvjet+`izdano > ? AND izdano < ?`, append(args, od, do)...)
		if err != nil {
			return fmt.Errorf("prorjeđivanje, %s: %w", t.ime, err)
		}
		err = citajSate(rows, sati)
		if err != nil {
			return err
		}
	}
	return nil
}

func citajSate(rows *sql.Rows, sati map[int64]bool) error {
	defer rows.Close()
	for rows.Next() {
		var h int64
		if err := rows.Scan(&h); err != nil {
			return err
		}
		sati[h] = true
	}
	return rows.Err()
}

// obrisi briše zadana izdanja iz tablice
func (t tablicaIzdanja) obrisi(tx *sql.Tx, sati []int64) error {
	upitnici := strings.TrimSuffix(strings.Repeat("?,", len(sati)), ",")
	kljucevi := t.kljucevi
	if !t.poLetvi {
		kljucevi = []kljucLetve{{}}
	}
	for _, k := range kljucevi {
		uvjet, args := "", []any{}
		if t.poLetvi {
			uvjet, args = t.uvjetKljuca(k)
		}
		for _, h := range sati {
			args = append(args, h)
		}
		if _, err := tx.Exec(`DELETE FROM `+t.ime+` WHERE `+uvjet+`izdano IN (`+upitnici+`)`, args...); err != nil {
			return fmt.Errorf("prorjeđivanje, %s: %w", t.ime, err)
		}
	}
	return nil
}

// skupDana su dani zadane vrste događaja
func skupDana(db *sql.DB, vrsta string) (map[string]bool, error) {
	rows, err := db.Query(`SELECT DISTINCT dan FROM dani_dogadaja WHERE vrsta = ?`, vrsta)
	if err != nil {
		return nil, fmt.Errorf("prorjeđivanje: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var dan string
		if err := rows.Scan(&dan); err != nil {
			return nil, err
		}
		out[dan] = true
	}
	return out, rows.Err()
}

// planDana slaže izdanja po danima i za svaki dan bira koja se brišu
func planDana(sati map[int64]bool, cuva, niska map[string]bool) []danIzdanja {
	poDanu := map[string][]int64{}
	for h := range sati {
		d := danPo(satUTC(h))
		poDanu[d] = append(poDanu[d], h)
	}
	var out []danIzdanja
	for d, hs := range poDanu {
		slices.Sort(hs)
		dan := danIzdanja{dan: d, do: hs[len(hs)-1]}
		if !cuva[d] {
			zadrzi := zadrzanaIzdanja(hs, zadrzaniSati(d, niska[d]))
			for _, h := range hs {
				if !zadrzi[h] {
					dan.brisi = append(dan.brisi, h)
				}
			}
		}
		out = append(out, dan)
	}
	slices.SortFunc(out, func(a, b danIzdanja) int { return strings.Compare(a.dan, b.dan) })
	return out
}

// granicaProrjedjivanja je prvi sat (UTC) dana čija izdanja još ostaju sva
func granicaProrjedjivanja(sad time.Time) int64 {
	d := sad.In(models.Zagreb).AddDate(0, 0, -DrziSvaIzdanjaDana)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, models.Zagreb).Unix() / 3600
}

// planProrjedjivanja su dani starijih izdanja koji još nisu prorijeđeni
func planProrjedjivanja(db *sql.DB, tablice []tablicaIzdanja, sad time.Time) ([]danIzdanja, error) {
	dokle, err := doklePosla(db, posaoProrjedjivanja)
	if err != nil {
		return nil, err
	}
	sati := map[int64]bool{}
	for _, t := range tablice {
		if err := t.satiIzdanja(db, dokle, granicaProrjedjivanja(sad), sati); err != nil {
			return nil, err
		}
	}
	cuva, err := CuvaniDani(db)
	if err != nil {
		return nil, err
	}
	niska, err := skupDana(db, DogadajNiskaVoda)
	if err != nil {
		return nil, err
	}
	return planDana(sati, cuva, niska), nil
}

// prorijediDan briše izdanja jednog dana i pamti da je dan obrađen
func prorijediDan(db *sql.DB, tablice []tablicaIzdanja, dan danIzdanja) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // nakon Commit ne radi ništa
	for _, t := range tablice {
		if len(dan.brisi) == 0 {
			break
		}
		if err := t.obrisi(tx, dan.brisi); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO dani_dogadaja_do (vrsta, dokle) VALUES (?, ?)
		ON CONFLICT (vrsta) DO UPDATE SET dokle = excluded.dokle`, posaoProrjedjivanja, dan.do); err != nil {
		return fmt.Errorf("prorjeđivanje: %w", err)
	}
	return tx.Commit()
}

// obrisiRanije briše sve starije verzije izdanja (isti sat izdan ponovno)
// starije od granice: vrijede samo zadnje
func obrisiRanije(db *sql.DB, granica int64) error {
	for _, t := range []tablicaIzdanja{{ime: "izdane_ranije", sVelicinom: true}, {ime: "dnevne_ranije"}} {
		kljucevi, err := kljuceviTablice(db, t.ime, t.sVelicinom)
		if err != nil {
			return err
		}
		for _, k := range kljucevi {
			uvjet, args := t.uvjetKljuca(k)
			if _, err := db.Exec(`DELETE FROM `+t.ime+` WHERE `+uvjet+`izdano < ?`, append(args, granica)...); err != nil {
				return fmt.Errorf("prorjeđivanje, %s: %w", t.ime, err)
			}
		}
	}
	return nil
}

// TrajeObrana: danas je zapisan dan obrane (prepoznavanje ga piše do
// danas dok razdoblje traje)
func TrajeObrana(db *sql.DB, sad time.Time) (bool, error) {
	var n int
	err := db.QueryRow(`SELECT count(*) FROM dani_dogadaja WHERE vrsta = ? AND dan = ?`, DogadajObrana, danPo(sad)).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("prorjeđivanje: %w", err)
	}
	return n > 0, nil
}

// ProrijediIzdanja briše izdanja starija od DrziSvaIzdanjaDana koja ne
// ostaju, dan po dan, i sve starije verzije izdanja. Pozivatelj provjeri
// TrajeObrana. Vraća broj obrisanih izdanja (sati).
func ProrijediIzdanja(db *sql.DB, sad time.Time) (int, error) {
	tablice, err := tabliceIzdanja(db)
	if err != nil {
		return 0, err
	}
	dani, err := planProrjedjivanja(db, tablice, sad)
	if err != nil {
		return 0, err
	}
	obrisano := 0
	for _, d := range dani {
		if err := prorijediDan(db, tablice, d); err != nil {
			return obrisano, err
		}
		obrisano += len(d.brisi)
	}
	return obrisano, obrisiRanije(db, granicaProrjedjivanja(sad))
}
