package repository

import (
	"context"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/models"
)

// JavnaVrijednost je jedan trenutak javnog izvora u arhivi: vodostaj, protok
// i temperatura stoje u zasebnim nizovima, a ovdje su zajedno, kao u
// očitanju. Ispravljeno je vodostaj ispravljen po ručnom očitanju, samo u
// satima u kojima je ispravak vrijedio (arhiva.NastavakIspravljeno).
type JavnaVrijednost struct {
	Kad                           time.Time
	Vodostaj, Protok, Temperatura *float64
	Ispravljeno                   *float64
}

// JavneVrijednosti vraća vrijednosti jednog izvora letve u [od, do), po
// vremenu. Čita izvorne nizove (ocitanja), ne spoj: spoj bira između izvora,
// a ovdje treba baš ono što je taj izvor rekao, uz ispravljeni vodostaj.
// Ispravljeni vodostaj vrijedi samo uz vodostaj izvora iz istog trenutka, kao u
// spojenom nizu (paket arhiva) i u KrajnostiJavnih: kad je vodostaj
// izvora odvojen u niz kvarova ili izbačen, krivo je i ono što je iz njega
// izračunato.
func (r *ArhivaRepository) JavneVrijednosti(ctx context.Context, letva, izvor string, od, do time.Time) ([]JavnaVrijednost, error) {
	if r == nil {
		return nil, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT o.vrijeme, n.velicina, n.izvor <> ?, o.vrijednost
		FROM nizovi n JOIN ocitanja o ON o.niz = n.id
		WHERE n.letva = ? AND n.izvor IN (?, ?) AND n.velicina IN ('vodostaj', 'protok', 'temperatura')
			AND o.vrijeme >= ? AND o.vrijeme < ?`,
		izvor, letva, izvor, arhiva.Ispravljeni(izvor), od.Unix(), do.Unix())
	if err != nil {
		return nil, fmt.Errorf("javne vrijednosti iz arhive: %w", err)
	}
	defer rows.Close()
	poTrenutku := map[int64]*JavnaVrijednost{}
	for rows.Next() {
		var kad int64
		var velicina string
		var ispravljeno bool
		var v float64
		if err := rows.Scan(&kad, &velicina, &ispravljeno, &v); err != nil {
			return nil, err
		}
		if ispravljeno {
			velicina = "ispravljeno"
		}
		upisiJavnu(poTrenutku, kad, velicina, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return poredaneJavne(poTrenutku), nil
}

// upisiJavnu stavlja vrijednost jedne veličine uz trenutak kojem pripada.
func upisiJavnu(poTrenutku map[int64]*JavnaVrijednost, kad int64, velicina string, v float64) {
	jv := poTrenutku[kad]
	if jv == nil {
		jv = &JavnaVrijednost{Kad: time.Unix(kad, 0).UTC()}
		poTrenutku[kad] = jv
	}
	switch velicina {
	case "vodostaj":
		jv.Vodostaj = &v
	case "protok":
		jv.Protok = &v
	case "ispravljeno":
		jv.Ispravljeno = &v
	default:
		jv.Temperatura = &v
	}
}

// poredaneJavne su vrijednosti po vremenu, od najstarije, bez ispravljenog
// vodostaja kojem fali vodostaj izvora.
func poredaneJavne(poTrenutku map[int64]*JavnaVrijednost) []JavnaVrijednost {
	out := make([]JavnaVrijednost, 0, len(poTrenutku))
	for _, jv := range poTrenutku {
		out = jv.dodajNa(out)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kad.Before(out[j].Kad) })
	return out
}

// dodajNa dodaje vrijednost trenutka na popis. Ispravljeno bez vodostaja ne
// ide, a trenutak u kojem osim njega nema ničega ispada.
func (jv *JavnaVrijednost) dodajNa(out []JavnaVrijednost) []JavnaVrijednost {
	if jv.Vodostaj == nil {
		jv.Ispravljeno = nil
	}
	if jv.Vodostaj == nil && jv.Protok == nil && jv.Temperatura == nil {
		return out
	}
	return append(out, *jv)
}

// SatiKvara su trenuci u [od, do) u kojima je vodostaj ili protok izvora
// letve odvojen u niz kvarova (arhiva.Kvarni): takvu vrijednost arhiva drži,
// ali je popis očitanja iz arhive ne pokazuje.
func (r *ArhivaRepository) SatiKvara(ctx context.Context, letva, izvor string, od, do time.Time) (map[int64]bool, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT o.vrijeme FROM nizovi n JOIN ocitanja o ON o.niz = n.id
		WHERE n.letva = ? AND n.izvor = ? AND n.velicina IN ('vodostaj', 'protok') AND o.vrijeme >= ? AND o.vrijeme < ?`,
		letva, arhiva.Kvarni(izvor), od.Unix(), do.Unix())
	out := map[int64]bool{}
	err = zaRedove(rows, err, func() error {
		var kad int64
		err := rows.Scan(&kad)
		out[kad] = true
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("sati kvara iz arhive: %w", err)
	}
	return out, nil
}

// IzdvojenoOcitanje je satni vodostaj letve odvojen u niz kvarova: izvor
// iz kojeg je odvojen, stvarno vrijeme očitanja i vrijednost.
type IzdvojenoOcitanje struct {
	Izvor      string
	Vrijeme    time.Time
	Vrijednost float64
}

// IzdvojenaOcitanja su satni vodostaji letve iz [od, do) odvojeni u niz
// kvarova (arhiva.Kvarni), od najstarijeg. Natpis na stranici letve po
// njima kaže koliko je sati izdvojeno iz arhive i zašto; razlog gleda po
// stvarnom vremenu očitanja, a sat zaokruži tek za prikaz.
func (r *ArhivaRepository) IzdvojenaOcitanja(ctx context.Context, letva string, od, do time.Time) ([]IzdvojenoOcitanje, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT n.izvor, o.vrijeme, o.vrijednost
		FROM nizovi n JOIN ocitanja o ON o.niz = n.id
		WHERE n.letva = ? AND n.izvor LIKE ? AND n.velicina = 'vodostaj' AND n.vrsta = 'satni'
			AND o.vrijeme >= ? AND o.vrijeme < ? ORDER BY o.vrijeme, n.izvor`,
		letva, "%"+arhiva.Kvarni(""), od.Unix(), do.Unix())
	var out []IzdvojenoOcitanje
	err = zaRedove(rows, err, func() error {
		var o IzdvojenoOcitanje
		var kad int64
		err := rows.Scan(&o.Izvor, &kad, &o.Vrijednost)
		o.Izvor, o.Vrijeme = strings.TrimSuffix(o.Izvor, arhiva.Kvarni("")), time.Unix(kad, 0).UTC()
		out = append(out, o)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("izdvojena očitanja iz arhive: %w", err)
	}
	return out, nil
}

// IzdvojenSat je puni sat u kojem je satni niz izvora odvojen u niz
// kvarova (arhiva.Kvarni); izvor je bez nastavka kvara.
type IzdvojenSat struct {
	Sat   time.Time
	Izvor string
}

// SatiIzdvojeniVelicine su puni sati u kojima je bar jedan satni niz zadane
// veličine (vodostaj, protok) letve iz [od, do) odvojen u niz kvarova
// (arhiva.Kvarni), s izvorom, od najstarijeg; sat i izvor svaki jednom.
// Očitanje se zaokruži na najbliži puni sat. Po njima izvoz za R izostavlja
// izdvojene sate, a kad je izdvojeno samo ručno očitanje, samo njega.
func (r *ArhivaRepository) SatiIzdvojeniVelicine(ctx context.Context, letva, velicina string, od, do time.Time) ([]IzdvojenSat, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT (o.vrijeme + 1800) - (o.vrijeme + 1800) % 3600 AS sat, n.izvor
		FROM nizovi n JOIN ocitanja o ON o.niz = n.id
		WHERE n.letva = ? AND n.izvor LIKE ? AND n.velicina = ? AND n.vrsta = 'satni'
			AND o.vrijeme >= ? AND o.vrijeme < ? ORDER BY sat, n.izvor`,
		letva, "%"+arhiva.Kvarni(""), velicina, od.Unix(), do.Unix())
	var out []IzdvojenSat
	err = zaRedove(rows, err, func() error {
		var s IzdvojenSat
		var sat int64
		err := rows.Scan(&sat, &s.Izvor)
		s.Sat, s.Izvor = time.Unix(sat, 0).UTC(), strings.TrimSuffix(s.Izvor, arhiva.Kvarni(""))
		out = append(out, s)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("izdvojeni sati iz arhive: %w", err)
	}
	return out, nil
}

// izvorTablicaCOP je izvor pod kojim arhiva drži jutarnje vodostaje iz tablica
// koje je COP sam vodio.
const izvorTablicaCOP = "cop"

// JeJutarnjiCOP javlja je li dnevna vrijednost spojenog niza jutarnji vodostaj
// iz tablica COP-a.
func JeJutarnjiCOP(v models.SpojenaVrijednost) bool {
	return v.Izvor == izvorTablicaCOP && v.Vrsta == "jutarnji"
}

// JutarnjiCOP su jutarnji vodostaji letve iz tablica COP-a za dane od od do do,
// po danu (ponoć po UTC-u). Čitaju se iz samog niza, jer u spojenom nizu dan
// koji ima srednjak drži njega. Dan izdvojen u niz kvarova ne vraća.
func (r *ArhivaRepository) JutarnjiCOP(ctx context.Context, letva, velicina string, od, do time.Time) (map[int64]float64, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT n.izvor, o.vrijeme, o.vrijednost FROM nizovi n JOIN ocitanja o ON o.niz = n.id
		WHERE n.letva = ? AND n.izvor IN (?, ?) AND n.velicina = ? AND n.vrsta = 'jutarnji' AND o.vrijeme >= ? AND o.vrijeme < ?`,
		letva, izvorTablicaCOP, arhiva.Kvarni(izvorTablicaCOP), velicina, arhiva.PocetakDana(od.Unix()), arhiva.PocetakDana(do.Unix())+24*3600)
	out, kvar := map[int64]float64{}, map[int64]bool{}
	err = zaRedove(rows, err, func() error {
		var izvor string
		var kad int64
		var cm float64
		err := rows.Scan(&izvor, &kad, &cm)
		if dan := arhiva.PocetakDana(kad); izvor == izvorTablicaCOP {
			out[dan] = cm
		} else {
			kvar[dan] = true
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("jutarnji vodostaji COP-a iz arhive: %w", err)
	}
	maps.DeleteFunc(out, func(dan int64, _ float64) bool { return kvar[dan] })
	return out, nil
}
