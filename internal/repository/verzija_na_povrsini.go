package repository

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

type prikazanaVerzijaError struct{}

func (prikazanaVerzijaError) Error() string {
	return "ova verzija se sada prikazuje u programu, pa se ne može obrisati"
}

func (prikazanaVerzijaError) Unwrap() error { return ledger.ErrVazecaVerzija }

// ErrVerzijaNaPovrsini javlja da se verzija trenutačno prikazuje u programu
// (npr. ovjerena verzija dnevnika ili akta, živi upis, list ili dežurstvo
// ovjerenog dnevnika, važeći opoziv ili dio složenog dnevnog lista
// vodočuvara), pa se ne smije obrisati iz povijesti ni kad u knjizi postoji
// novija verzija.
var ErrVerzijaNaPovrsini error = prikazanaVerzijaError{}

// ProvjeriBrisanjeVerzije odbija brisanje verzije koja se upravo prikazuje na
// površini (ErrVerzijaNaPovrsini), istim pravilom po kojem je program bira za
// prikaz. Poziva se u transakciji brisanja (ledger.Recorder.DeleteVersionUz).
func ProvjeriBrisanjeVerzije(ctx context.Context, tx *sql.Tx, v ledger.Version) error {
	prikazana, err := VerzijaNaPovrsiniTx(ctx, tx, v)
	if err != nil {
		return err
	}
	if prikazana {
		return ErrVerzijaNaPovrsini
	}
	return nil
}

// VerzijaNaPovrsiniTx javlja prikazuje li se verzija v trenutačno u programu
// (ili ulazi u složeni prikaz), po istim pravilima kojima razmjena i obnova
// slažu površinu (verzijaZaPovrsinu, apply_vodocuvarski.go,
// apply_dnevnik_list.go, apply_prijave.go, akti_sazimanje.go).
func VerzijaNaPovrsiniTx(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	switch v.Entity {
	case EntityAkti:
		return aktVerzijaNaPovrsini(ctx, tx, v)
	case EntityJournals:
		return dnevnikVerzijaNaPovrsini(ctx, tx, v)
	case EntityJournalSheets:
		return listVerzijaNaPovrsini(ctx, tx, v)
	case EntityJournalEntries, EntityDezurstva:
		return dijeteDnevnikaIliUpis(ctx, tx, v)
	case EntityPrijave:
		return prijavaVerzijaNaPovrsini(ctx, tx, v)
	case entitetOpozivi:
		return opozivVerzijaNaPovrsini(ctx, tx, v)
	case EntityVodocuvarski:
		return vodocuvarskiVerzijaNaPovrsini(ctx, tx, v)
	}
	return ostalaVerzijaNaPovrsini(ctx, tx, v)
}

// ostalaVerzijaNaPovrsini provjerava prikazuju li se verzije izvornika prijave
// po važećoj urudžbi, verzija očitanja prema povijesti, odnosno zadnja živa
// verzija za ostale entitete.
func ostalaVerzijaNaPovrsini(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	switch v.Entity {
	case EntityPrijaveIzvornici:
		return izvornikPrijaveVerzijaNaPovrsini(ctx, tx, v)
	case EntityReadings:
		return ocitanjeVerzijaNaPovrsini(ctx, tx, v)
	}
	return zadnjaVerzijaNaPovrsini(ctx, tx, v)
}

// izvornikPrijaveVerzijaNaPovrsini javlja prikazuje li se verzija izvornika
// prijave na površini po istom pravilu kao izvornikPrijaveNaPovrsini.
func izvornikPrijaveVerzijaNaPovrsini(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	izvornici, prijave, err := povijestIzvornikaPrijaveTx(ctx, tx, v.EntityID)
	if err != nil || len(izvornici) == 0 {
		return false, err
	}
	iz := izvornikPrijaveNaPovrsini(izvornici, prijave)
	return !iz.Archived && iz.VersionID == v.VersionID, nil
}

func aktVerzijaNaPovrsini(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	povijest, err := povijestTx(ctx, tx, v.Entity, v.EntityID)
	if err != nil || !sadrziVerziju(povijest, v.VersionID) {
		return false, err
	}
	prije := aktNaPovrsini(povijest)
	if prije.VersionID == v.VersionID || zadnjaDrugeOvjere(povijest, v) {
		return true, nil
	}
	bez := bezVerzije(povijest, v.VersionID)
	return !bytes.Equal(prije.Payload, aktNaPovrsini(bez).Payload), nil
}

func zadnjaDrugeOvjere(povijest []ledger.Version, v ledger.Version) bool {
	x, ok := ovjeraVerzije(v)
	if !ok || x.OvjeraKod == "" {
		return false
	}
	for _, p := range povijest {
		if _, ista := istaOvjera(p, x.OvjeraKod); ista {
			return p.VersionID == v.VersionID
		}
	}
	return false
}

func ovjeraVerzije(v ledger.Version) (x ovjeraAkta, ok bool) {
	ok = json.Unmarshal(v.Payload, &x) == nil && x.Status == models.AktOvjeren
	return x, ok
}

func sadrziVerziju(povijest []ledger.Version, id string) bool {
	return slices.ContainsFunc(povijest, func(x ledger.Version) bool { return x.VersionID == id })
}

func bezVerzije(povijest []ledger.Version, id string) []ledger.Version {
	out := make([]ledger.Version, 0, len(povijest)-1)
	for _, x := range povijest {
		if x.VersionID != id {
			out = append(out, x)
		}
	}
	return out
}

func dnevnikVerzijaNaPovrsini(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	povijest, err := povijestTx(ctx, tx, v.Entity, v.EntityID)
	if err != nil || !sadrziVerziju(povijest, v.VersionID) {
		return false, err
	}
	return dnevnikVerzijaVrijedi(povijest, v), nil
}

// dnevnikVerzijaVrijedi javlja stoji li verzija v dnevnika na površini ili
// ulazi u sastav neovjerenog dnevnika složenog iz svih živih verzija
func dnevnikVerzijaVrijedi(povijest []ledger.Version, v ledger.Version) bool {
	izabrana := dnevnikNaPovrsini(povijest)
	if izabrana.VersionID == v.VersionID {
		return true
	}
	if verzijaOvjerenogDnevnika(izabrana) || izabrana.Archived || v.Archived {
		return false
	}
	return mijenjaSlozeno(povijest, v.VersionID, nil, vrijemeDnevnika, dijeloviDnevnika)
}

func dijeteDnevnikaNaPovrsini(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	dijete, dnevnik, err := povijestDjetetaIDnevnika(ctx, tx, v)
	if err != nil || len(dijete) == 0 {
		return false, err
	}
	if !dijete[0].Archived {
		return dijete[0].VersionID == v.VersionID, nil
	}
	ziva, ostaje := zivoDijeteOvjerenog(dijete, dnevnik)
	return ostaje && ziva.VersionID == v.VersionID, nil
}

func povijestDjetetaIDnevnika(ctx context.Context, tx *sql.Tx, v ledger.Version) (dijete, dnevnik []ledger.Version, err error) {
	dijete, err = povijestTx(ctx, tx, v.Entity, v.EntityID)
	if err == nil && len(dijete) > 0 && dijete[0].Archived {
		dnevnik, err = povijestTx(ctx, tx, EntityJournals, dnevnikDjeteta(dijete[0]))
	}
	return dijete, dnevnik, err
}

// listVerzijaNaPovrsini: list dnevnika slaže se iz svih svojih verzija
// (sloziListDnevnika), pa uz onu koja mu daje sadržaj ostaje i svaka bez koje
// bi izgledao drukčije, npr. ona s ranijom potvrdom ili ručnim vodostajem.
func listVerzijaNaPovrsini(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	prikazana, err := dijeteDnevnikaNaPovrsini(ctx, tx, v)
	if err != nil || prikazana || v.Archived {
		return prikazana, err
	}
	povijest, err := povijestTx(ctx, tx, v.Entity, v.EntityID)
	if err != nil || !sadrziVerziju(povijest, v.VersionID) {
		return false, err
	}
	sve, bez := listoviVerzija(povijest), listoviVerzija(bezVerzije(povijest, v.VersionID))
	return len(sve) > 0 && (len(bez) == 0 || !reflect.DeepEqual(sloziListDnevnika(sve), sloziListDnevnika(bez))), nil
}

// dijeteDnevnikaIliUpis provjerava prikazuje li se verzija upisa dnevnika
// (složenog iz živih verzija) ili verzija dežurstva
func dijeteDnevnikaIliUpis(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	if v.Entity == EntityJournalEntries {
		return upisVerzijaNaPovrsini(ctx, tx, v)
	}
	return dijeteDnevnikaNaPovrsini(ctx, tx, v)
}

// upisVerzijaNaPovrsini: upis dnevnika slaže se iz svih svojih živih verzija
// (apply_dnevnik_upis.go), pa uz zadnju ostaje i svaka bez koje bi izgledao
// drukčije, npr. ona s poništenjem, stanjem naloga ili odgovorom davatelja.
func upisVerzijaNaPovrsini(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	dijete, dnevnik, err := povijestDjetetaIDnevnika(ctx, tx, v)
	if err != nil || len(dijete) == 0 || !sadrziVerziju(dijete, v.VersionID) {
		return false, err
	}
	ziva, prikazana := aktivnoDijeteDnevnika(dijete, dnevnik)
	if !prikazana || v.Archived {
		return false, nil
	}
	if ziva.VersionID == v.VersionID {
		return true, nil
	}
	return mijenjaSlozeno(dijete, v.VersionID, nil, vrijemeUpisa, dijeloviUpisa), nil
}

// aktivnoDijeteDnevnika vraća važeću živu verziju djeteta dnevnika kad ono
// stoji na površini (nije obrisano, ili brisanje ne pogađa ovjeren dnevnik)
func aktivnoDijeteDnevnika(dijete, dnevnik []ledger.Version) (ledger.Version, bool) {
	if !dijete[0].Archived {
		return dijete[0], true
	}
	return zivoDijeteOvjerenog(dijete, dnevnik)
}

// prijavaVerzijaNaPovrsini: objavljena prijava slaže se iz svih objavljenih
// verzija (prijavaNaPovrsini), pa uz zadnju ostaje i svaka bez koje bi
// izgledala drukčije, npr. ona s klasom upisanom na drugom računalu.
func prijavaVerzijaNaPovrsini(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	povijest, err := povijestTx(ctx, tx, v.Entity, v.EntityID)
	if err != nil || !sadrziVerziju(povijest, v.VersionID) || povijest[0].Archived {
		return false, err
	}
	if povijest[0].VersionID == v.VersionID {
		return true, nil
	}
	return !istaPrijava(prijavaNaPovrsini(povijest), prijavaNaPovrsini(bezVerzije(povijest, v.VersionID))), nil
}

// istaPrijava uspoređuje sadržaj, a ne zapis: spojena prijava zapisana je
// iznova, pa joj se zapis razlikuje i kad je sve isto
func istaPrijava(a, b ledger.Version) bool {
	if bytes.Equal(a.Payload, b.Payload) {
		return true
	}
	var x, y models.PrijavaSTerena
	greska := errors.Join(json.Unmarshal(a.Payload, &x), json.Unmarshal(b.Payload, &y))
	return greska == nil && reflect.DeepEqual(x, y)
}

func opozivVerzijaNaPovrsini(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	povijest, err := povijestTx(ctx, tx, v.Entity, v.EntityID)
	if err != nil {
		return false, err
	}
	for _, x := range povijest {
		if !x.Archived && opozivVrijedi(x) {
			return x.VersionID == v.VersionID, nil
		}
	}
	return false, nil
}

func vodocuvarskiVerzijaNaPovrsini(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	sve, err := verzijeListaTx(ctx, tx, v.EntityID)
	if err != nil || !sadrziVerzijuLista(sve, v.VersionID) {
		return false, err
	}
	prije := slozi(v.EntityID, sve)
	poslije := slozi(v.EntityID, bezVerzijeLista(sve, v.VersionID))
	return !istiSlozeniListovi(prije, poslije), nil
}

func sadrziVerzijuLista(sve []verzijaLista, id string) bool {
	return slices.ContainsFunc(sve, func(x verzijaLista) bool { return x.verzija == id })
}

func bezVerzijeLista(sve []verzijaLista, id string) []verzijaLista {
	out := make([]verzijaLista, 0, len(sve)-1)
	for _, x := range sve {
		if x.verzija != id {
			out = append(out, x)
		}
	}
	return out
}

func istiSlozeniListovi(a, b slozeniListovi) bool {
	return reflect.DeepEqual(a.glavni, b.glavni) && reflect.DeepEqual(a.dvojnici, b.dvojnici) && slices.EqualFunc(a.potpisi, b.potpisi, time.Time.Equal)
}

func zadnjaVerzijaNaPovrsini(ctx context.Context, tx *sql.Tx, v ledger.Version) (bool, error) {
	povijest, err := povijestTx(ctx, tx, v.Entity, v.EntityID)
	if err != nil || len(povijest) == 0 {
		return false, err
	}
	return !povijest[0].Archived && povijest[0].VersionID == v.VersionID, nil
}
