package prognoza

// Dani događaja su dani koji pri prorjeđivanju starih izdanja ostaju sa
// svim izdanjima (Odluke (17. 10. 2026.) i (2. 12. 2026.)): obrana od
// poplava, ovjeren akt, voda na pragu obrane i izdanje koje je prijelaz
// praga prognoziralo, i kad se nije dogodio, da ostanu i lažne uzbune.
// Ovdje se dani samo prepoznaju i bilježe; ništa se ne briše.
//
// Svako računalo dane prepoznaje samo, iz svojih akata, arhive i izdanja,
// pa tablica ne putuje razmjenom. Zapisan dan se ne briše: dan koji je
// ostao kao događaj, a nije trebao, samo zauzme nešto više mjesta.

import (
	"database/sql"
	"fmt"
	"time"

	"gocop/internal/models"
)

// Vrste dana događaja
const (
	DogadajObrana        = "obrana"         // stupanj obrane na dionici, iz ovjerenih akata
	DogadajAkt           = "akt"            // dan kad vrijedi ovjeren akt
	DogadajPrag          = "prag"           // izmjerena voda na najnižem pragu obrane ili iznad
	DogadajPrognozaPraga = "prognoza-praga" // izdanje je prognoziralo vodu na pragu obrane
	DogadajPorast        = "porast"         // nagli porast vodostaja (DaniPorastaINiskeVode)
	DogadajRucno         = "rucno"          // dan označen rukom (models.CuvaniDan), bez pojasa
	// DogadajNiskaVoda nije dan događaja: dan niske vode zadrži rjeđa
	// izdanja, ne sva, pa ga CuvaniDani preskače
	DogadajNiskaVoda = "niska-voda"
)

// PojasDogadaja je koliko dana prije i poslije dana događaja ostaje sa svim
// izdanjima: oko obrane od poplava tjedan, oko ostalog tri dana. Dan
// označen rukom čuva samo sebe.
func PojasDogadaja(vrsta string) int {
	switch vrsta {
	case DogadajObrana:
		return 7
	case DogadajRucno:
		return 0
	}
	return 3
}

// DanDogadaja je jedan dan događaja: dan po našem vremenu (2006-01-02),
// vrsta i izvor (dionica, oznaka akta ili letva)
type DanDogadaja struct {
	Dan, Vrsta, Izvor string
}

// danPo je dan trenutka po našem vremenu
func danPo(t time.Time) string { return t.In(models.Zagreb).Format(time.DateOnly) }

// daniOdDo su svi dani od od do do, oba uključena, po našem vremenu
func daniOdDo(od, do time.Time) []string {
	ponoc := func(t time.Time) time.Time {
		t = t.In(models.Zagreb)
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, models.Zagreb)
	}
	var out []string
	for d, kraj := ponoc(od), ponoc(do); !d.After(kraj); d = d.AddDate(0, 0, 1) {
		out = append(out, d.Format(time.DateOnly))
	}
	return out
}

// DaniObrane su svi dani u kojima je na nekoj dionici trajao stupanj obrane,
// iz ovjerenih, neponištenih akata; razdoblje koje još traje ide do sad.
func DaniObrane(akti []models.Akt, sad time.Time) []DanDogadaja {
	dionice := map[string]bool{}
	for _, a := range akti {
		for _, d := range a.Sifre() {
			dionice[d] = true
		}
	}
	var out []DanDogadaja
	for d := range dionice {
		for _, r := range models.RazdobljaObrane(akti, d, sad) {
			kraj := sad
			if r.Do != nil {
				kraj = *r.Do
			}
			for _, dan := range daniOdDo(r.Od, kraj) {
				out = append(out, DanDogadaja{Dan: dan, Vrsta: DogadajObrana, Izvor: d})
			}
		}
	}
	return out
}

// DaniAkata su dani kad vrijede ovjereni akti. Akt ne upućuje na izdanje
// prognoze, pa se čuvaju izdanja oko njega. I poništen akt ostaje u ispisu,
// pa i njegov dan.
func DaniAkata(akti []models.Akt) []DanDogadaja {
	var out []DanDogadaja
	for _, a := range akti {
		if a.Status != models.AktOvjeren || a.Vrijedi.IsZero() {
			continue
		}
		out = append(out, DanDogadaja{Dan: danPo(a.Vrijedi), Vrsta: DogadajAkt, Izvor: a.ID})
	}
	return out
}

// DaniPraga su dani od od nadalje u kojima je izmjerena voda na letvi bila
// na pragu ili iznad njega
func DaniPraga(letva string, niz []models.HidroTocka, prag float64, od time.Time) []DanDogadaja {
	var out []DanDogadaja
	zadnji := ""
	for _, t := range niz {
		if t.Kad.Before(od) || t.Vrijednost < prag {
			continue
		}
		if dan := danPo(t.Kad); dan != zadnji {
			out = append(out, DanDogadaja{Dan: dan, Vrsta: DogadajPrag, Izvor: letva})
			zadnji = dan
		}
	}
	return out
}

// preklopPrognozePraga: izdanja zadnja dva dana pregledaju se iznova, jer se
// isti sat zna izdati ponovno
const preklopPrognozePraga = 48

// DaniPrognozePraga su dani izdanja u kojima je neka letva prognozirana na
// pragu iz pragova ili iznad njega (vodostaj, cm). Čitaju se samo izdanja
// koja prošli put nisu pregledana; gdje je stao, pamti se u bazi tek kad su
// dani zapisani (ZapisiDaneDogadaja), pa se prekinut pregled ponovi.
func DaniPrognozePraga(db *sql.DB, pragovi map[string]float64) (dani []DanDogadaja, dokle int64, err error) {
	if dokle, err = doklePosla(db, DogadajPrognozaPraga); err != nil {
		return nil, 0, err
	}
	rows, err := db.Query(`SELECT letva, izdano, max(vrijednost) FROM izdane
		WHERE velicina = 'vodostaj' AND izdano > ? GROUP BY letva, izdano`, dokle-preklopPrognozePraga)
	if err != nil {
		return nil, 0, fmt.Errorf("dani događaja, izdanja: %w", err)
	}
	defer rows.Close()
	vidjeno := map[DanDogadaja]bool{}
	for rows.Next() {
		var letva string
		var izdano int64
		var vrh float64
		if err := rows.Scan(&letva, &izdano, &vrh); err != nil {
			return nil, 0, err
		}
		dokle = max(dokle, izdano)
		d := DanDogadaja{Dan: danPo(time.Unix(izdano*3600, 0)), Vrsta: DogadajPrognozaPraga, Izvor: letva}
		if naPragu(pragovi, letva, vrh) && !vidjeno[d] {
			vidjeno[d] = true
			dani = append(dani, d)
		}
	}
	return dani, dokle, rows.Err()
}

// naPragu: letva ima prag i vodostaj je na njemu ili iznad
func naPragu(pragovi map[string]float64, letva string, cm float64) bool {
	prag, ima := pragovi[letva]
	return ima && cm >= prag
}

// doklePosla je sat zadnjeg izdanja koje je posao (pregled prognoze praga
// ili prorjeđivanje) obradio, ili nula
func doklePosla(db *sql.DB, posao string) (dokle int64, err error) {
	if err := db.QueryRow(`SELECT coalesce(max(dokle), 0) FROM dani_dogadaja_do WHERE vrsta = ?`, posao).Scan(&dokle); err != nil {
		return 0, fmt.Errorf("dani događaja: %w", err)
	}
	return dokle, nil
}

// ZapisiDaneDogadaja upisuje dane koji još nisu zapisani i, kad je dokle
// veći od nule, pamti dokle je pregled izdanja došao. Vraća broj novih dana.
func ZapisiDaneDogadaja(db *sql.DB, dani []DanDogadaja, dokle int64) (int, error) {
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() // nakon Commit ne radi ništa
	novih := 0
	for _, d := range dani {
		r, err := tx.Exec(`INSERT OR IGNORE INTO dani_dogadaja (dan, vrsta, izvor) VALUES (?, ?, ?)`, d.Dan, d.Vrsta, d.Izvor)
		if err != nil {
			return 0, fmt.Errorf("dani događaja: %w", err)
		}
		n, _ := r.RowsAffected() // SQLite broj promijenjenih redaka uvijek zna
		novih += int(n)
	}
	if dokle > 0 {
		if _, err := tx.Exec(`INSERT INTO dani_dogadaja_do (vrsta, dokle) VALUES (?, ?)
			ON CONFLICT (vrsta) DO UPDATE SET dokle = excluded.dokle`, DogadajPrognozaPraga, dokle); err != nil {
			return 0, fmt.Errorf("dani događaja: %w", err)
		}
	}
	return novih, tx.Commit()
}

// PostaviRucneDane zamijeni dane označene rukom zadanima: oznaka koja je
// u međuvremenu maknuta više ne čuva dan
func PostaviRucneDane(db *sql.DB, dani []string) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("dani označeni rukom: %w", err)
	}
	defer tx.Rollback() // nakon Commit ne radi ništa
	if _, err := tx.Exec(`DELETE FROM dani_dogadaja WHERE vrsta = ?`, DogadajRucno); err != nil {
		return fmt.Errorf("dani označeni rukom: %w", err)
	}
	for _, d := range dani {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO dani_dogadaja (dan, vrsta, izvor) VALUES (?, ?, '')`, d, DogadajRucno); err != nil {
			return fmt.Errorf("dani označeni rukom: %w", err)
		}
	}
	return tx.Commit()
}

// CuvaniDani su svi dani koji pri prorjeđivanju ostaju sa svim izdanjima:
// dani događaja i pojas oko svakoga (PojasDogadaja); dani niske vode nisu
// među njima
func CuvaniDani(db *sql.DB) (map[string]bool, error) {
	rows, err := db.Query(`SELECT DISTINCT dan, vrsta FROM dani_dogadaja WHERE vrsta <> ?`, DogadajNiskaVoda)
	if err != nil {
		return nil, fmt.Errorf("dani događaja: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var dan, vrsta string
		if err := rows.Scan(&dan, &vrsta); err != nil {
			return nil, err
		}
		d, err := time.ParseInLocation(time.DateOnly, dan, models.Zagreb)
		if err != nil {
			continue // dan koji nije datum ne čuva ništa; ne zapisuje ga ovaj program
		}
		p := PojasDogadaja(vrsta)
		for i := -p; i <= p; i++ {
			out[d.AddDate(0, 0, i).Format(time.DateOnly)] = true
		}
	}
	return out, rows.Err()
}
