package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Dnevni list vodočuvara slaže se iz cijele povijesti, pa ispravak koji je u
// poretku ispred verzije koju mijenja (ledger.NepregledaniIspravci) nije
// uvijek izgubljen: bilješka, prijava, ovjera i predaja ulaze u list i
// odande. Izgubi se brisanje lista i ono što vodočuvar sam upisuje u obrazac.

// nestaloSLista javlja da ispravak v lista nije ušao u list kakav vrijedi;
// slozen je nil kad je list obrisan. Kad vrijedi zaključen list, a v je
// nacrt ili njegovo brisanje, v ne bi vrijedio ni s točnim satom.
func nestaloSLista(v ledger.Version, slozen *models.VodocuvarskiList) (bool, error) {
	if slozen == nil {
		return !v.Archived, nil
	}
	var l models.VodocuvarskiList
	if err := json.Unmarshal(v.Payload, &l); err != nil {
		return false, fmt.Errorf("verzija lista %s: %w", v.EntityID, err)
	}
	if l.Predan() || prednostVerzije(l) < prednostVerzije(*slozen) {
		return false, nil
	}
	return v.Archived || !reflect.DeepEqual(obrazacLista(l), obrazacLista(*slozen)), nil
}

// obrazacLista je ono što vodočuvar sam upisuje u list; od tog dijela
// vrijedi samo jedna verzija, a ostalo se slaže iz svih
func obrazacLista(l models.VodocuvarskiList) models.VodocuvarskiList {
	o := models.VodocuvarskiList{Od: l.Od, Do: l.Do, Prilike: l.Prilike, Naredbe: l.Naredbe, Opis: l.Opis, Zapazanja: l.Zapazanja}
	o.Zadaci = append(o.Zadaci, l.Zadaci...)
	o.Prilozi = append(o.Prilozi, l.Prilozi...)
	return o
}

// nepregledaniListova su ispravci listova koji su u poretku ispred verzije
// koju mijenjaju, a nitko ih nije pregledao, po oznaci lista
func nepregledaniListova(ctx context.Context, q ledger.Execer, rec *ledger.Recorder) (map[string][]ledger.Version, error) {
	svi, err := rec.NepregledaniIspravciIn(ctx, q)
	out := map[string][]ledger.Version{}
	for _, v := range svi {
		if v.Entity == EntityVodocuvarski {
			out[v.EntityID] = append(out[v.EntityID], v)
		}
	}
	return out, err
}

// jeLiNestaloSLista javlja ima li među ispravcima lista ijedan koji nije
// ušao u list kakav vrijedi
func jeLiNestaloSLista(ispravci []ledger.Version, slozen *models.VodocuvarskiList) (bool, error) {
	for _, v := range ispravci {
		if nestalo, err := nestaloSLista(v, slozen); nestalo || err != nil {
			return nestalo, err
		}
	}
	return false, nil
}
