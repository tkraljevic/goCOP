package arhiva

// Evidencija primljenih izdanja i pravilo protiv vraćanja na starije.
//
// Paket je cjelovita izjava o letvi, pa čvor uzima samo zadnje izdanje — nikad
// niz starijih. Iz toga slijedi jednostavno pravilo: prima se ono što je novije
// od onoga što već imamo.
//
// Bez te evidencije staro ali ispravno potpisano izdanje prolazi kao i svako
// drugo. To je klasičan povratak unatrag: netko podmetne lanjski paket i letva
// tiho izgubi godinu dana, a ništa u njemu nije krivotvoreno — samo je staro.

import (
	"database/sql"
	"fmt"
	"time"
)

const shemaPrimljenih = `
CREATE TABLE IF NOT EXISTS primljena_izdanja (
  letva        TEXT PRIMARY KEY,
  izdanje      INTEGER NOT NULL,
  otisak       TEXT NOT NULL,
  izdao        TEXT NOT NULL DEFAULT '',
  potpis_valjan INTEGER NOT NULL DEFAULT 0,
  primljeno    TEXT NOT NULL,
  napomena     TEXT NOT NULL DEFAULT '',
  nastalo      TEXT NOT NULL DEFAULT '',
  nastalo_otisak TEXT NOT NULL DEFAULT ''
);`

// PrimljenoIzdanje je ono što čvor ima o jednoj letvi.
type PrimljenoIzdanje struct {
	Letva        string
	Izdanje      int
	Otisak       string
	Izdao        string
	PotpisValjan bool
	Primljeno    time.Time
	Napomena     string
}

// Primljeno vraća zadnje primljeno izdanje letve; nil kad ga nema.
func Primljeno(db Izvrsitelj, letva string) (*PrimljenoIzdanje, error) {
	var p PrimljenoIzdanje
	var kad string
	var valjan int
	err := db.QueryRow(`SELECT letva, izdanje, otisak, izdao, potpis_valjan, primljeno, napomena
		FROM primljena_izdanja WHERE letva = ?`, letva).
		Scan(&p.Letva, &p.Izdanje, &p.Otisak, &p.Izdao, &valjan, &kad, &p.Napomena)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.PotpisValjan = valjan == 1
	p.Primljeno, _ = time.Parse(time.RFC3339, kad)
	return &p, nil
}

// SagradenoNakonPrimanja javlja je li ijedan niz letve sagrađen iz stabla ovog
// računala nakon zadnjeg primljenog paketa. Tada letva više nije samo izdanje
// iz kojeg je primljena: ured je primao pakete kućnog servera, a poslije je
// letve sagradio iz svog stabla.
//
// Ugrađeni niz nosi vrijeme nastanka paketa (Ugradi), a to je sat
// izdavatelja. Zato se uspoređuje s nastankom primljenog paketa, ne s
// trenutkom primanja: uz sat primatelja koji kasni za izdavateljevim i
// netaknuti niz izgledao bi kao sagrađen ovdje, pa bi paket istog
// izdavatelja zapeo. Nastanak vrijedi samo uz paket kojem pripada
// (nastalo_otisak): program prije ovog stupca ne zna za nj, pa nakon povratka
// na stariji program redak nosi nastanak nekog prijašnjeg paketa. Bez
// valjanog nastanka gleda se trenutak primanja s razmakom za razliku satova.
// Izvedeni nizovi (spoj, ispravljeni) se ne gledaju.
//
// Ugradnja čuva skupine koje paket ne nosi, pa letva može imati i skupine
// koje je ovo računalo samo sagradilo, a nikad primilo. One ne čine letvu
// sagrađenom ovdje: gleda se samo skupina u kojoj je bar jedan niz stigao
// paketom. Svaki niz zna kad je stigao (stupac primljen), pa se gleda je li
// ga gradnja otad dirala. Letva koju je zadnji ugradio stariji program nema
// nijedan takav niz i ide po evidenciji primljenih izdanja.
func SagradenoNakonPrimanja(db Izvrsitelj, letva string) (bool, error) {
	nizovi, err := primljeniNizovi(db, letva)
	if err != nil {
		return false, err
	}
	if primljena, ovdje := uPrimljenimSkupinama(nizovi); primljena {
		return ovdje, nil
	}
	return sagradenoPoEvidenciji(db, letva)
}

// sagradenoPoEvidenciji gleda gradnju nakon primanja po evidenciji
// primljenih izdanja, za letvu bez ijednog niza s trenutkom primanja.
func sagradenoPoEvidenciji(db Izvrsitelj, letva string) (bool, error) {
	nastanak, err := imaNastanak(db)
	if err != nil {
		return false, err
	}
	gradnja := `n.osvjezeno > strftime('%Y-%m-%dT%H:%M:%SZ', p.primljeno, ?)`
	if nastanak {
		gradnja = `CASE WHEN p.nastalo <> '' AND p.nastalo_otisak = p.otisak THEN n.osvjezeno <> p.nastalo
			ELSE ` + gradnja + ` END`
	}
	var ima bool
	err = db.QueryRow(`SELECT EXISTS (SELECT 1 FROM nizovi n JOIN primljena_izdanja p ON p.letva = n.letva
		WHERE n.letva = ? AND n.izvor <> 'spoj' AND n.izvor NOT LIKE '%`+NastavakIspravljeno+`'
		AND `+gradnja+`)`, letva, razmakSatova).Scan(&ima)
	return ima, err
}

// imaNastanak javlja ima li evidencija primljenih stupce nastanka paketa.
// Arhiva s programa prije njih dobije ih tek pri prvoj ugradnji ili gradnji,
// a primanje je prije ugradnje čita vezom samo za čitanje.
func imaNastanak(db Izvrsitelj) (bool, error) {
	var n int
	err := db.QueryRow(`SELECT count(*) FROM pragma_table_info('primljena_izdanja')
		WHERE name IN ('nastalo', 'nastalo_otisak')`).Scan(&n)
	return n == 2, err
}

// razmakSata je koliko sat izdavatelja smije biti ispred sata primatelja
// kad evidencija nema nastanak paketa; gradnja dolazi satima ili danima
// nakon primanja, pa razmak ne skriva pravu gradnju. Isti razmak vrijedi
// između micanja niza i nastanka paketa (primljenPrije).
const razmakSata = 10 * time.Minute

// razmakSatova je razmakSata u obliku za SQLite
var razmakSatova = fmt.Sprintf("+%d minutes", int(razmakSata/time.Minute))

// Unatrag je odbijanje paketa koji nije noviji od onoga što čvor već ima.
type Unatrag struct {
	Letva    string
	Imamo    *PrimljenoIzdanje
	Stize    Manifest
	IstiBroj bool // isti broj izdanja, a drukčiji sadržaj
}

func (u *Unatrag) Error() string {
	if u.IstiBroj {
		return fmt.Sprintf("letva %s: izdanje %d već je primljeno s drugim sadržajem (%s naspram %s) — "+
			"dva različita paketa pod istim brojem",
			u.Letva, u.Stize.Izdanje, kratki(u.Imamo.Otisak), kratki(u.Stize.Otisak))
	}
	return fmt.Sprintf("letva %s: stiže izdanje %d, a ovo računalo ima %d — starije se ne ugrađuje samo od sebe",
		u.Letva, u.Stize.Izdanje, u.Imamo.Izdanje)
}

// SmijeUgraditi javlja smije li paket zamijeniti ono što čvor ima.
//
// Isti broj i isti otisak nije greška: to je isti paket, primljen dvaput.
// Ugradnja tad ne mijenja ništa, ali se ne odbija — prijenos USB-om zna se
// ponoviti, a odbijanje bi izgledalo kao kvar.
func SmijeUgraditi(db Izvrsitelj, m Manifest) error {
	imamo, err := Primljeno(db, m.Letva)
	if err != nil {
		return err
	}
	if imamo == nil {
		return nil
	}
	if m.Izdanje > imamo.Izdanje {
		return nil
	}
	if m.Izdanje == imamo.Izdanje && m.Otisak == imamo.Otisak {
		return nil
	}
	return &Unatrag{Letva: m.Letva, Imamo: imamo, Stize: m,
		IstiBroj: m.Izdanje == imamo.Izdanje}
}

// zapisiPrimljeno pamti što je ugrađeno. Zove se unutar transakcije ugradnje,
// da se evidencija ne razmine sa sadržajem.
func zapisiPrimljeno(db Izvrsitelj, m Manifest, potpisValjan bool, napomena string) error {
	valjan := 0
	if potpisValjan {
		valjan = 1
	}
	_, err := db.Exec(`INSERT INTO primljena_izdanja
		(letva, izdanje, otisak, izdao, potpis_valjan, primljeno, napomena, nastalo, nastalo_otisak)
		VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT(letva) DO UPDATE SET izdanje=excluded.izdanje, otisak=excluded.otisak,
			izdao=excluded.izdao, potpis_valjan=excluded.potpis_valjan,
			primljeno=excluded.primljeno, napomena=excluded.napomena, nastalo=excluded.nastalo,
			nastalo_otisak=excluded.nastalo_otisak`,
		m.Letva, m.Izdanje, m.Otisak, m.Izdao, valjan,
		time.Now().UTC().Format(time.RFC3339), napomena, m.Nastalo.UTC().Format(time.RFC3339), m.Otisak)
	return err
}

// ZadnjePrimljeno je trenutak zadnjeg ugrađenog paketa i koliko je letvi
// stiglo toga dana (po zoni z); nula kad paketa nije bilo ili evidencije
// nema.
func ZadnjePrimljeno(db Izvrsitelj, z *time.Location) (time.Time, int) {
	var s sql.NullString
	if err := db.QueryRow(`SELECT max(primljeno) FROM primljena_izdanja`).Scan(&s); err != nil || !s.Valid {
		return time.Time{}, 0
	}
	zadnje, err := time.Parse(time.RFC3339, s.String)
	if err != nil {
		return time.Time{}, 0
	}
	l := zadnje.In(z)
	od := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, z)
	n := 0
	// zapisano je u UTC (zapisiPrimljeno), pa se po tekstu da usporediti
	_ = db.QueryRow(`SELECT count(*) FROM primljena_izdanja WHERE primljeno >= ? AND primljeno < ?`, // isti upit je upravo prošao, pa greške nema; bez nje je broj 0
		od.UTC().Format(time.RFC3339), od.AddDate(0, 0, 1).UTC().Format(time.RFC3339)).Scan(&n)
	return zadnje, n
}
