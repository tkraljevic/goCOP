package repository

import (
	"reflect"
	"time"

	"gocop/internal/ledger"
)

// Vremena u sadržaju verzije. Redak s vremenom izvan godina od 1. do 9999.
// (u UTC-u) upiše se u bazu, ali se iz nje više ne da pročitati, pa zbog
// njega padne i popis u kojem je. Zato takva verzija ne ide na površinu
// (istaOznaka).

var tipTrenutka = reflect.TypeFor[time.Time]()

// vremenaIspravna javlja jesu li sva vremena u zapisu x, i u ugniježđenim
// zapisima, takva da se iz baze daju pročitati (ledger.IspravnoVrijeme)
func vremenaIspravna(x any) bool { return ispravnaVremena(reflect.ValueOf(x)) }

func ispravnaVremena(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		return v.IsNil() || ispravnaVremena(v.Elem())
	case reflect.Struct:
		return ispravnaVremenaZapisa(v)
	case reflect.Slice, reflect.Array:
		bajtovi := v.Type().Elem().Kind() == reflect.Uint8 // sadržaj, sažetak, oznaka
		return bajtovi || ispravnaSva(v.Len(), v.Index)
	case reflect.Map:
		kljucevi := v.MapKeys()
		return ispravnaSva(len(kljucevi), func(i int) reflect.Value { return v.MapIndex(kljucevi[i]) })
	}
	return true
}

// ispravnaVremenaZapisa je ispravnaVremena za strukturu: samo vrijeme, ili
// zapis s poljima
func ispravnaVremenaZapisa(v reflect.Value) bool {
	if v.Type() == tipTrenutka {
		return !v.CanInterface() || ledger.IspravnoVrijeme(v.Interface().(time.Time))
	}
	return ispravnaSva(v.NumField(), v.Field)
}

// ispravnaSva javlja vrijedi li ispravnaVremena za svih n članova
func ispravnaSva(n int, clan func(int) reflect.Value) bool {
	for i := range n {
		if !ispravnaVremena(clan(i)) {
			return false
		}
	}
	return true
}
