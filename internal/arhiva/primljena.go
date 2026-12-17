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

// skupineZaUsporedbu su skupine letve koje paket izdavatelja izdao ne smije
// skratiti: one u kojima ijedan niz nije stigao paketom tog izdavatelja ili
// ga je ovo računalo otad gradilo. Skupinu koju je izdavatelj sam donio
// smije mijenjati (zamjena niza, uvoz stranog izvora, ukinut ispravak po
// ručnom), i kad je letvu u međuvremenu izdalo drugo računalo, pa je
// ugradnja njegovu skupinu zadržala. Izvedeni nizovi (spoj, ispravljeni) se
// ne gledaju.
//
// Niz koji je stigao paketom nosi nastanak paketa (primljen) i izdavatelja
// (primljen_od). Niz bez tih stupaca ugradio je stariji program, i to iz
// zadnjeg paketa letve, jer je ugradnja tada brisala cijelu letvu. Za njega
// se gleda evidencija primljenih: izdavatelj zadnjeg paketa i nastanak tog
// paketa. Nastanak vrijedi samo uz paket kojem pripada (nastalo_otisak):
// program prije ovog stupca ne zna za nj, pa nakon povratka na stariji
// program redak nosi nastanak nekog prijašnjeg paketa. Bez valjanog
// nastanka gleda se trenutak primanja s razmakom za razliku satova: niz
// nosi sat izdavatelja, a primanje sat primatelja, pa bi bez razmaka
// netaknuti niz uz sat izdavatelja koji je ispred izgledao kao sagrađen
// ovdje, a paket bi zapeo.
func skupineZaUsporedbu(db Izvrsitelj, letva, izdao string) (map[skupinaNiza]bool, error) {
	donio, args, err := uvjetDonio(db, izdao)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT DISTINCT n.izvor, n.velicina, n.vrsta FROM nizovi n
		WHERE n.letva = ? AND n.izvor <> 'spoj' AND n.izvor NOT LIKE '%`+NastavakIspravljeno+`'
		AND NOT (`+donio+`)`, append([]any{letva}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	k := map[skupinaNiza]bool{}
	for rows.Next() {
		var izvor, velicina, vrsta string
		if err := rows.Scan(&izvor, &velicina, &vrsta); err != nil {
			return nil, err
		}
		k[skupinaZa(izvor, velicina, vrsta)] = true
	}
	return k, rows.Err()
}

// uvjetDonio je uvjet nad nizom n da ga je donio paket izdavatelja izdao i
// da ga otad nitko nije gradio, s argumentima upita. Kako se gleda niz sa
// stupcima primanja i bez njih opisano je uz skupineZaUsporedbu.
func uvjetDonio(db Izvrsitelj, izdao string) (string, []any, error) {
	nastanak, err := imaNastanak(db)
	if err != nil {
		return "", nil, err
	}
	primljen, err := imaStupac(db, "nizovi", "primljen_od")
	if err != nil {
		return "", nil, err
	}
	netaknut := `n.osvjezeno <= strftime('%Y-%m-%dT%H:%M:%SZ', p.primljeno, ?)`
	if nastanak {
		netaknut = `CASE WHEN p.nastalo <> '' AND p.nastalo_otisak = p.otisak THEN n.osvjezeno = p.nastalo
			ELSE ` + netaknut + ` END`
	}
	donio := `EXISTS (SELECT 1 FROM primljena_izdanja p WHERE p.letva = n.letva AND p.izdao = ? AND ` + netaknut + `)`
	if !primljen {
		return donio, []any{izdao, razmakSatova}, nil
	}
	return `CASE WHEN n.primljen <> '' THEN n.primljen = n.osvjezeno AND n.primljen_od = ? ELSE ` + donio + ` END`,
		[]any{izdao, izdao, razmakSatova}, nil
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
