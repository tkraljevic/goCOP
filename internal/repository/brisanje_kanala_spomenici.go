package repository

import (
	"context"
	"database/sql"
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
// ostaje. Tako je i kad se tuđe brisanje ne da pročitati: jedna tuđa verzija
// ne smije spriječiti brisanje cijelog kanala.

// SpomenikLista: brisanje vrijedi za dnevni list po istim pravilima kao pri
// slaganju lista iz povijesti (pokriva, brisanjeZnaTekst). Kad je vidjelo
// vodočuvarov tekst, a ne i sve bilješke, prijave i parafe, one za koje nije
// znalo ne ulaze u spomenik, pa ostaju na listu.
func SpomenikLista(_ context.Context, _ *sql.Tx, tudje, nasa ledger.Version) (json.RawMessage, error) {
	w, v := verzijaLista{arhivirana: true}, verzijaLista{}
	if procitano, err := procitajObje(tudje, nasa, &w.list, &v.list); err != nil || !procitano {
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
	upisi, errU := json.Marshal(samoPoznatiUpisi(v.Upisi, w.Upisi))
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

// samoPoznatiUpisi su upisi popisa koji su i među poznatima, istim pravilom
// po kojem se upisi spajaju (kljuceviUpisa)
func samoPoznatiUpisi(popis, poznati []models.UpisRukovoditelja) []models.UpisRukovoditelja {
	ima := skupUpisa{}
	for _, u := range poznati {
		ima.dodaj(u)
	}
	return slices.DeleteFunc(slices.Clone(popis), func(u models.UpisRukovoditelja) bool { return !ima.sadrzi(u) })
}

// SpomenikIzvornikaLista: izvornik pripada potpisu lista, pa brisanje
// vrijedi samo za izvornik istog potpisa, ili kad ga nema nijedan
func SpomenikIzvornikaLista(_ context.Context, _ *sql.Tx, tudje, nasa ledger.Version) (json.RawMessage, error) {
	var w, v models.IzvornikLista
	if procitano, err := procitajObje(tudje, nasa, &w, &v); err != nil || !procitano || !istoVrijeme(w.PredanoAt, v.PredanoAt) {
		return nil, err
	}
	return nasa.Payload, nil
}

// SpomenikDnevnika: brisanje koje ne zna za ovjeru ne vrijedi za ovjeren
// dnevnik (dnevnikNaPovrsini), a spomenik s našom ovjerom vrijedio bi
func SpomenikDnevnika(_ context.Context, _ *sql.Tx, tudje, nasa ledger.Version) (json.RawMessage, error) {
	if verzijaOvjerenogDnevnika(nasa) && !verzijaOvjerenogDnevnika(tudje) {
		return nil, nil
	}
	return nasa.Payload, nil
}

// SpomenikDezurstva: naš sadržaj samo kad tuđe brisanje vrijedi i kad bi
// vrijedio i naš spomenik, oboje po pravilu za površinu
// (zivoDijeteOvjerenog). Dežurstvo ovjerenog dnevnika maknuto bez razloga
// zato ostaje u planu, a maknuto iz neovjerenog dnevnika ostaje maknuto.
//
// Naš spomenik ne vrijedi kad je dežurstvo ovdje već ispravljeno nakon
// ovjere, a drugo ga je računalo poslije maknulo uz svoj razlog: tuđi razlog
// ne smijemo potpisati kao svoj, a bez njega brisanje ne bi vrijedilo.
// Dežurstvo se tada na ovom računalu opet pojavi, dok se kanal ponovno ne
// zaprati.
//
// Upisu i listu ovo pravilo ne treba: dok je dnevnik ovjeren, za njih ne
// vrijedi nijedno brisanje, pa ni naš spomenik.
func SpomenikDezurstva(ctx context.Context, tx *sql.Tx, tudje, nasa ledger.Version) (json.RawMessage, error) {
	povijest, err := povijestTx(ctx, tx, EntityDezurstva, nasa.EntityID)
	i := slices.IndexFunc(povijest, func(v ledger.Version) bool { return v.VersionID == tudje.VersionID })
	if err != nil || i < 0 { // brisanja nema u knjizi, pa o njemu ne odlučujemo
		return nil, err
	}
	spomenik := nasa // stajat će odmah iza naše verzije
	spomenik.Archived = true
	for _, brisanje := range [][]ledger.Version{povijest[i:], {spomenik, nasa}} {
		if vrijedi, err := brisanjeDezurstvaVrijedi(ctx, tx, brisanje, nasa.NodeID); err != nil || !vrijedi {
			return nil, err
		}
	}
	return nasa.Payload, nil
}

// brisanjeDezurstvaVrijedi javlja miče li brisanje (dijete[0]) dežurstvo iz
// dnevnika kakav je u knjizi. Vlastiti spomenici dnevnika s čvora cvor ne
// gledaju se: brisanje kanala možda ih je upravo upisalo, a pregled mora
// reći isto što i brisanje.
func brisanjeDezurstvaVrijedi(ctx context.Context, tx *sql.Tx, dijete []ledger.Version, cvor string) (bool, error) {
	dnevnik, err := povijestTx(ctx, tx, EntityJournals, dnevnikDjeteta(dijete[0]))
	dnevnik = slices.DeleteFunc(dnevnik, func(v ledger.Version) bool { return v.Archived && v.NodeID == cvor })
	_, ostaje := zivoDijeteOvjerenog(dijete, dnevnik)
	return !ostaje, err
}

// procitajObje pročita sadržaj obje verzije. Nečitljivo tuđe brisanje nije
// greška, nego procitano = false; nečitljiva verzija napisana ovdje jest.
func procitajObje(tudje, nasa ledger.Version, w, v any) (procitano bool, err error) {
	if json.Unmarshal(tudje.Payload, w) != nil {
		return false, nil
	}
	err = json.Unmarshal(nasa.Payload, v)
	return err == nil, err
}
