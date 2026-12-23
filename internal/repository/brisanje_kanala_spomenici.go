package repository

import (
	"encoding/json"
	"errors"
	"slices"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// Što piše u vlastitom spomeniku zapisa koji je obrisalo drugo računalo, za
// entitete kod kojih brisanje ne vrijedi uvijek (peers.SpomenikZapisa,
// brisanjekanala.Prijava). Brisanje kanala na ovom računalu ne smije
// obrisati više nego što je obrisalo ono: spomenik nosi samo sadržaj
// napisan ovdje (nasa), i to samo onaj za koji je tuđe brisanje (tudje)
// znalo. Prazno znači da se spomenik ne piše, pa zapis na ovom računalu
// ostaje.

// SpomenikLista: brisanje vrijedi za dnevni list po istim pravilima kao pri
// slaganju lista iz povijesti (pokriva, brisanjeZnaTekst). Kad je vidjelo
// vodočuvarov tekst, a ne i sve bilješke, prijave i parafe, one za koje nije
// znalo ne ulaze u spomenik, pa ostaju na listu.
func SpomenikLista(tudje, nasa ledger.Version) (json.RawMessage, error) {
	w, v := verzijaLista{arhivirana: true}, verzijaLista{}
	if err := procitajObje(tudje, nasa, &w.list, &v.list); err != nil {
		return nil, err
	}
	switch {
	case pokriva(w, v):
		return nasa.Payload, nil
	case brisanjeZnaTekst(w, v):
		return listZaKojiSeZnalo(nasa.Payload, w.list, v.list)
	}
	return nil, nil
}

// listZaKojiSeZnalo je sadržaj lista v bez bilješki, prijava i parafa kojih
// nema brisanje w. Ostala polja ostaju kakva jesu, i ona koja ovaj program
// ne zna.
func listZaKojiSeZnalo(sadrzaj json.RawMessage, w, v models.VodocuvarskiList) (json.RawMessage, error) {
	var polja map[string]json.RawMessage
	err := json.Unmarshal(sadrzaj, &polja)
	upisi, errU := json.Marshal(samoPoznati(v.Upisi, w.Upisi, kljucUpisa))
	prijave, errP := json.Marshal(samoPoznati(v.Prijave, w.Prijave, oznakaPrijave))
	parafe, errF := json.Marshal(samoPoznati(v.Parafe, w.Parafe, oznakaParafe))
	if err := errors.Join(err, errU, errP, errF); err != nil {
		return nil, err
	}
	polja["upisi"], polja["prijave"], polja["parafe"] = upisi, prijave, parafe
	return json.Marshal(polja)
}

// samoPoznati su stavke popisa čije su oznake među poznatima, redom
func samoPoznati[T any](popis, poznati []T, oznaka func(T) string) []T {
	ima := oznake(poznati, oznaka)
	return slices.DeleteFunc(slices.Clone(popis), func(x T) bool { return !ima[oznaka(x)] })
}

// SpomenikIzvornikaLista: izvornik pripada potpisu lista, pa brisanje
// vrijedi samo za izvornik istog potpisa, ili kad ga nema nijedan
func SpomenikIzvornikaLista(tudje, nasa ledger.Version) (json.RawMessage, error) {
	var w, v models.IzvornikLista
	if err := procitajObje(tudje, nasa, &w, &v); err != nil || !istoVrijeme(w.PredanoAt, v.PredanoAt) {
		return nil, err
	}
	return nasa.Payload, nil
}

// SpomenikDnevnika: brisanje koje ne zna za ovjeru ne vrijedi za ovjeren
// dnevnik (dnevnikNaPovrsini), a spomenik s našom ovjerom vrijedio bi
func SpomenikDnevnika(tudje, nasa ledger.Version) (json.RawMessage, error) {
	if verzijaOvjerenogDnevnika(nasa) && !verzijaOvjerenogDnevnika(tudje) {
		return nil, nil
	}
	return nasa.Payload, nil
}

// procitajObje pročita sadržaj obje verzije
func procitajObje(tudje, nasa ledger.Version, w, v any) error {
	return errors.Join(json.Unmarshal(tudje.Payload, w), json.Unmarshal(nasa.Payload, v))
}
