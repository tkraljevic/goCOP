package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"gocop/internal/ledger"
)

// Prva prijava u danu piše cijeli račun kakav je na tom računalu, pa i kad
// ondje novija izmjena još nije stigla. Zato o računu ne odlučuje zadnja
// verzija po oznaci, nego zadnja prava izmjena: updated_at mijenja svaka
// izmjena računa, a prijava nikad. Živa verzija starijeg vremena izmjene od
// neke prije nje je zastarjela: od nje vrijedi samo zadnja prijava. Brisanje
// se ne preskače i ne mijenja to vrijeme.
//
// O računu tako odlučuje kasnija po oznaci od dviju verzija: živa s
// najkasnijim vremenom izmjene (od više istih zadnja) i zadnji spomenik. Ishod
// zato ovisi samo o skupu verzija, a računi se ne sažimaju (pravilaSazimanja),
// pa se zastarjela prijava prepozna kad god stigne. Pravilo vrijedi i za sve
// stare verzije: prvo pokretanje vrati izmjene koje je prijava pregazila
// (ObnoviRacunePrviPut).

// vrijemeIzmjene je vrijeme zadnje prave izmjene računa u verziji, najviše
// vrijeme iz njezine oznake: verzija s vremenom iz budućnosti inače bi
// zaustavila sve kasnije izmjene. Kad se vrijeme izmjene ne da pročitati ili
// je prije početka računanja vremena (godina 1), vrijedi vrijeme oznake.
func vrijemeIzmjene(v ledger.Version) time.Time {
	oznaka, _ := ledger.VrijemeOznake(v.VersionID)
	izmjena := upisanoVrijemeIzmjene(v)
	if !izmjena.After(time.Time{}) || izmjena.After(oznaka) {
		return oznaka
	}
	return izmjena
}

// upisanoVrijemeIzmjene je updated_at iz sadržaja verzije računa, u
// milisekundama kao u oznaci; nulto kad se ne da pročitati
func upisanoVrijemeIzmjene(v ledger.Version) time.Time {
	var p struct {
		UpdatedAt time.Time `json:"updated_at"`
	}
	if json.Unmarshal(v.Payload, &p) != nil {
		return time.Time{}
	}
	return p.UpdatedAt.Truncate(time.Millisecond)
}

// poIzmjeni dijeli verzije računa (redom oznaka) na one koje vrijede i
// zastarjele. Prva živa i svaki spomenik vrijede uvijek, pa od barem jedne
// verzije barem jedna i vrijedi. Verzije drugih zapisa vrijede sve.
func poIzmjeni(entitet string, verzije []ledger.Version) (vrijede []ledger.Version, stare []ledger.Version) {
	if entitet != EntityUsers {
		return verzije, nil
	}
	var zadnja time.Time
	ziva := false
	for _, v := range verzije {
		t := vrijemeIzmjene(v)
		switch {
		case v.Archived:
		case ziva && t.Before(zadnja):
			stare = append(stare, v)
			continue
		default:
			zadnja, ziva = t, true
		}
		vrijede = append(vrijede, v)
	}
	return vrijede, stare
}

// vazeciRacun je verzija računa koja odlučuje, iz povijesti od najnovije
// prema najstarijoj; prazna kad je povijest prazna
func vazeciRacun(povijest []ledger.Version) ledger.Version {
	redom := slices.Clone(povijest)
	slices.Reverse(redom)
	vrijede, _ := poIzmjeni(EntityUsers, redom)
	if len(vrijede) == 0 {
		return ledger.Version{}
	}
	return vrijede[len(vrijede)-1]
}

// Nova verzija računa nastavlja se na onu koja odlučuje, a ne na zastarjelu
// prijavu iza nje: Događanja uspoređuju te dvije, a iz prethodne se prenose i
// polja novijeg programa.
func init() {
	ledger.PostaviPrethodnu(EntityUsers, func(povijest []ledger.Version) ledger.Version {
		return vazeciRacun(sIstomOznakom(povijest))
	})
	ledger.PostaviNestao(EntityUsers, nestaoIspravakRacuna)
}

// nestaoIspravakRacuna javlja da ispravak računa ne vrijedi jer ga je
// nadglasala verzija koju je zamijenio, a o računu još odlučuje ista izmjena:
// ta verzija ili kasnija prijava na nju. Tako ispravak ostaje na popisu i
// kad se osoba samo prijavi, a nije na njemu kad je ispred sata bila samo
// prijava. Brisanje ispred drugog brisanja nije nestalo.
func nestaoIspravakRacuna(ispravak ledger.Version, povijest []ledger.Version) bool {
	povijest = sIstomOznakom(povijest)
	i := slices.IndexFunc(povijest, func(v ledger.Version) bool { return v.VersionID == ispravak.Supersedes })
	if i < 0 {
		return false
	}
	zamijenjena := povijest[i]
	if ispravak.Archived && zamijenjena.Archived || vazeciRacun([]ledger.Version{zamijenjena, ispravak}).VersionID != zamijenjena.VersionID {
		return false
	}
	return istaIzmjenaRacuna(zamijenjena, vazeciRacun(povijest))
}

// istaIzmjenaRacuna: verzije su ista ili žive s istim vremenom izmjene u
// sadržaju, pa se razlikuju samo po prijavi
func istaIzmjenaRacuna(a, b ledger.Version) bool {
	t := upisanoVrijemeIzmjene(a)
	return a.VersionID == b.VersionID || !a.Archived && !b.Archived && !t.IsZero() && t.Equal(upisanoVrijemeIzmjene(b))
}

// vazecaVerzija je verzija koja odlučuje o zapisu: za račun zadnja prava
// izmjena, a inače zadnja verzija u knjizi
func vazecaVerzija(ctx context.Context, rec *ledger.Recorder, entitet, id string) (*ledger.Version, error) {
	v, err := rec.Latest(ctx, entitet, id)
	if err != nil || entitet != EntityUsers {
		return v, err
	}
	odlucuje, _, err := izPovijesti(ctx, rec, *v, vazeciRacun)
	return &odlucuje, err
}

// zadnjaPrijava je vrijeme prijave iz verzije računa, najviše vrijeme iz njezine
// oznake: prijava s računala kojem sat žuri inače bi zauvijek ostala zadnja.
// Nulto je kad prijave nema.
func zadnjaPrijava(v ledger.Version) time.Time {
	var p struct {
		Prijava time.Time `json:"last_login_at"`
	}
	_ = json.Unmarshal(v.Payload, &p) // verzija koja se ne da pročitati nema prijavu
	if oznaka, _ := ledger.VrijemeOznake(v.VersionID); p.Prijava.Truncate(time.Millisecond).After(oznaka) {
		return oznaka
	}
	return p.Prijava
}

// najkasnijaPrijava je verzija s najkasnijom prijavom (od više istih
// zadnja); false kad prijave nema
func najkasnijaPrijava(verzije []ledger.Version) (ledger.Version, bool) {
	var out ledger.Version
	var kad time.Time
	for _, v := range verzije {
		if t := zadnjaPrijava(v); !t.IsZero() && !t.Before(kad) {
			out, kad = v, t
		}
	}
	return out, !kad.IsZero()
}

// vrijemeNoveIzmjene je updated_at nove izmjene računa: sada, ali uvijek
// poslije dosadašnjeg na površini. To vrijeme može biti ispred sata, npr. kad
// sat ovog računala kasni za primljenom izmjenom. Oznaka nove verzije staje iza
// primljene dok je ta najviše ledger.NajviseIzaPrethodne ispred sata, pa izmjena
// vrijedi. Iza dalje verzije ne može stati, a odlučuje najviše vrijeme oznake
// (vrijemeIzmjene): takva izmjena na površini stoji samo do sljedeće obnove, a
// poslije nje opet vrijedi primljena.
func vrijemeNoveIzmjene(ctx context.Context, tx *sql.Tx, id string) (time.Time, error) {
	var dosad time.Time
	err := tx.QueryRowContext(ctx, `SELECT updated_at FROM users WHERE id = ?`, id).Scan(&dosad)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil // da računa nema, javi izmjena
	}
	return sadaIliPoslije(dosad), err
}

// satIzmjene je sat po kojem se piše vrijeme izmjene računa (var samo zbog testa)
var satIzmjene = time.Now

// sadaIliPoslije je sada, ali uvijek poslije vremena dosad
func sadaIliPoslije(dosad time.Time) time.Time {
	sad := satIzmjene().UTC()
	if prva := dosad.Add(time.Millisecond).UTC(); sad.Before(prva) {
		sad = prva
	}
	return sad
}
