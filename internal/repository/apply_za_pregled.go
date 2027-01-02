package repository

// Primljene izmjene računa koje računalo s ključem mreže još nije usporedilo s odlukama
// (OdbijZastarjele). Među njima može biti zastarjela, koja bi na površini bez ičije
// odluke vratila zamijenjenu lozinku ili uključila isključen račun. Usporedba zna
// zapeti, npr. kad je baza zauzeta, a program može i stati prije nje.
//
// Zato se takva izmjena u istoj transakciji upiše u knjigu i u tablicu
// racuni_za_pregled (ZabiljeziZaPregled). Dok je ondje, račun na površini i na popisu
// promjena ostaje kakav je bio (preskociRacun), a ostali zapisi iz paketa idu dalje.
// Usporedba se ponavlja pri pokretanju, prije svake primjene, u redovnom krugu i prije
// obnove s Održavanja baze (uskladiIstekle). Kad uspije, izmjene iz tablice nestanu u
// istoj transakciji, a račun se obnovi.
//
// Dok izmjena čeka, o računu se ne smije ni potpisati nova odluka: gleda se samo ono
// što je stiglo poslije zadnje, pa zastarjela više ne bi bila prepoznata. Lokalna
// izmjena i odluka zato najprije dovrše usporedbu (pregledajPrijeIzmjene).
//
// Računalo bez ključa mreže ništa ne uspoređuje, ali zapamti da nije (racuni_bez_usporedbe).
// Kad ključ dobije, prije ijednog potpisa u tablicu upiše izmjene svih računa o kojima
// postoji odluka (nadoknadiPregled): zastarjelu je moglo primiti dok ključa nije imalo, a
// računalo koje ga je tada držalo ne mora za nju ni znati.
//
// I odluka može stići tek poslije izmjene: računalo vraćeno iz starije kopije svoje
// odluke opet dobije od drugih, a laptop mu se može javiti prije njih. Uz odluku s drugog
// računala zato se opet pregledaju sve izmjene tog računa (zabiljeziUzOdluke).
//
// Izmjena koju je računalo s ključem primilo prije nego što je ova tablica postojala u
// njoj nije, pa se ne gleda dok o računu ne stigne nova odluka.

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"slices"

	"gocop/internal/ledger"
)

// ErrRacunNijePregledan: račun se ne mijenja, jer njegove izmjene s drugih računala još
// nisu uspoređene s odlukama. Razlog je u dnevniku programa.
var ErrRacunNijePregledan = errors.New("izmjene ovog računa koje su stigle s drugih računala još nisu provjerene, " +
	"pa se račun zasad ne može mijenjati. Pokušaj ponovno za nekoliko minuta. Ako se ponovi, razlog je u dnevniku programa")

// nijePregledan je ErrRacunNijePregledan s razlogom, koji je za dnevnik, a ne za
// korisnika
type nijePregledan struct{ razlog error }

func (nijePregledan) Error() string     { return ErrRacunNijePregledan.Error() }
func (n nijePregledan) Unwrap() []error { return []error{ErrRacunNijePregledan, n.razlog} }

// errCekaUskladjivanje: računu je uprava istekla, pa ga najprije treba uskladiti
// (uskladiIstekle): promjenu koja na njemu čeka izmjena bi inače pustila
var errCekaUskladjivanje = errors.New("račun kojem je istekla uprava još nije usklađen")

// errUsporedbaMijenja: usporedba mijenja lozinku ili uključenost računa kakav je dosad bio
// na površini, pa bi izmjena složena prema njemu vratila staro
var errUsporedbaMijenja = errors.New("usporedba s odlukama mijenja račun, pa se najprije mora dovršiti sama")

// ZabiljeziZaPregled vraća upis za ledger.Recorder.UzPrimljeno: na računalu s ključem
// mreže primljene izmjene računa, i sve izmjene računa o kojem je stigla odluka, čekaju
// usporedbu s odlukama
func ZabiljeziZaPregled(potpis PotpisMreze) func(ctx context.Context, tx *sql.Tx, nove []ledger.Version) error {
	return func(ctx context.Context, tx *sql.Tx, nove []ledger.Version) error {
		if !drziKljuc(potpis) {
			return nil
		}
		if err := zabiljeziIzmjene(ctx, tx, nove); err != nil {
			return err
		}
		return zabiljeziUzOdluke(ctx, tx, racuniOdluka(nove))
	}
}

// zabiljeziIzmjene upisuje u tablicu izmjene računa među primljenim verzijama
func zabiljeziIzmjene(ctx context.Context, tx *sql.Tx, nove []ledger.Version) error {
	var err error
	for _, v := range nove {
		if err == nil && v.Entity == EntityUsers {
			_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO racuni_za_pregled (version_id, racun) VALUES (?, ?)`, v.VersionID, v.EntityID)
		}
	}
	return err
}

// racuniOdluka su računi o kojima su odluke među verzijama, svaki jednom
func racuniOdluka(verzije []ledger.Version) (racuni []string) {
	for _, v := range verzije {
		if p, ok := potvrdaZapisa(v); ok && p.Entitet == EntityUsers && !slices.Contains(racuni, p.Zapis) {
			racuni = append(racuni, p.Zapis)
		}
	}
	return racuni
}

// zabiljeziUzOdluke upisuje u tablicu sve verzije računa, i one koje su već pregledane:
// prema odluci koja je sad stigla neka od njih može biti zastarjela
func zabiljeziUzOdluke(ctx context.Context, tx *sql.Tx, racuni []string) error {
	var err error
	for _, id := range racuni {
		if err == nil {
			_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO racuni_za_pregled (version_id, racun)
				SELECT version_id, entity_id FROM record_versions WHERE entity = ? AND entity_id = ?`, EntityUsers, id)
		}
	}
	if err == nil && len(racuni) > 0 {
		err = vlastiteKaoDrugdje(ctx, tx)
	}
	return err
}

// vlastiteKaoDrugdje: vlastite verzije iz tablice, napisane prije nego što je računalo
// dobilo ključ, dok se ne pregledaju vrijede samo koliko i na drugim računalima
// (prava_vlastite.kljucem = 1), a ne kao potvrđene
func vlastiteKaoDrugdje(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `UPDATE prava_vlastite SET kljucem = 1
		WHERE kljucem = 0 AND version_id IN (SELECT version_id FROM racuni_za_pregled)`)
	return err
}

// zaboraviZaPregled na računalu bez ključa mreže prazni tablicu: ono o računima ne
// odlučuje, pa bi račun zauvijek čekao. Uz to zapamti da primljeno nije uspoređivalo
// (nadoknadiPregled). Kad je oboje već tako, samo čita.
func zaboraviZaPregled(ctx context.Context, baza *sql.DB) error {
	var gotovo bool
	err := baza.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM racuni_bez_usporedbe)
		AND NOT EXISTS (SELECT 1 FROM racuni_za_pregled)`).Scan(&gotovo)
	if err != nil || gotovo {
		return err
	}
	return uJednojTransakciji(ctx, baza, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO racuni_bez_usporedbe (id) VALUES (1)`)
		if err == nil {
			_, err = tx.ExecContext(ctx, `DELETE FROM racuni_za_pregled`)
		}
		return err
	})
}

// nadoknadiPregled na računalu koje je radilo bez ključa mreže, a sad ga drži, upisuje u
// tablicu verzije svih računa o kojima postoji odluka. Koje su novije od zadnje odluke,
// gleda se pri usporedbi (zastarjela). Vlastite su među njima: i ovo je računalo račun
// moglo izmijeniti prije nego što mu je odluka stigla ili poslije zastarjele izmjene
// (vlastiteKaoDrugdje). Zove se prije svega što gleda tablicu ili potpisuje odluke, pa se
// ništa ne izgubi ni kad program stane čim je dobio ključ.
func nadoknadiPregled(ctx context.Context, tx *sql.Tx) error {
	var treba bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM racuni_bez_usporedbe)`).Scan(&treba)
	if err != nil || !treba {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO racuni_za_pregled (version_id, racun)
		SELECT version_id, entity_id FROM record_versions v WHERE entity = ?1 AND EXISTS (SELECT 1 FROM record_versions
			WHERE entity = ?2 AND entity_id >= ?1 || ':' || v.entity_id || ':' AND entity_id < ?1 || ':' || v.entity_id || ';')`,
		EntityUsers, EntityPotvrdePrava) // oznaka potvrde: razmjena.PrefiksPotvrda
	if err == nil {
		err = vlastiteKaoDrugdje(ctx, tx)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM racuni_bez_usporedbe`)
	}
	return err
}

// zaPregled su oznake primljenih verzija računa id koje čekaju usporedbu
func zaPregled(ctx context.Context, tx *sql.Tx, id string) ([]string, error) {
	return idsOf(ctx, tx, `SELECT version_id FROM racuni_za_pregled WHERE racun = ?`, id)
}

// cekajuPregled je zaPregled na računalu s ključem mreže, poslije nadoknadiPregled
func cekajuPregled(ctx context.Context, tx *sql.Tx, id string) ([]string, error) {
	if err := nadoknadiPregled(ctx, tx); err != nil {
		return nil, err
	}
	return zaPregled(ctx, tx, id)
}

// preskociRacun: račun ostaje na površini i na popisu kakav jest, jer se uz ovaj
// kontekst preskače (BezNeuskladjenih) ili mu izmjene čekaju usporedbu. Ide među
// nedovršene, za prvu primjenu poslije toga.
func preskociRacun(ctx context.Context, tx *sql.Tx, entitet, id string) (bool, error) {
	preskoci := preskoceno(ctx, entitet, id)
	if !preskoci && entitet == EntityUsers {
		cekaju, err := zaPregled(ctx, tx, id)
		if err != nil {
			return false, err
		}
		preskoci = len(cekaju) > 0
	}
	if preskoci {
		cekaOslonac(ledger.Version{Entity: entitet, EntityID: id})
	}
	return preskoci, nil
}

// pregledaj odbija zastarjele verzije računa id među onima koje odabere gledaj i miče
// račun iz tablice; javlja je li ijedna odbijena
func pregledaj(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, id string, gledaj func(versionID string) bool) (bool, error) {
	odbijene, err := odbijVracene(ctx, tx, rec, potpis, id, gledaj)
	if err == nil {
		_, err = tx.ExecContext(ctx, `DELETE FROM racuni_za_pregled WHERE racun = ?`, id)
	}
	return odbijene, err
}

// pregledajZaostale je pregledaj za verzije računa id iz tablice, poslije kojeg račun
// ide na površinu; kad ih nema, ne radi ništa
func pregledajZaostale(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, id string) error {
	cekaju, err := zaPregled(ctx, tx, id)
	if err != nil || len(cekaju) == 0 {
		return err
	}
	_, err = pregledaj(ctx, tx, rec, potpis, id, uSkupu(cekaju))
	if err == nil {
		err = obnoviUSavepointu(ctx, tx, EntityUsers, id)
	}
	return err
}

// uSkupu javlja je li oznaka među oznakama
func uSkupu(oznake []string) func(string) bool {
	skup := map[string]bool{}
	for _, o := range oznake {
		skup[o] = true
	}
	return func(o string) bool { return skup[o] }
}

// pregledajPrijeIzmjene na računalu s ključem mreže prije lokalne izmjene ili odluke
// dovrši usporedbu računa id, u istoj transakciji. Kad ne uspije, razlog ide u dnevnik, a
// pozivatelj dobije ErrRacunNijePregledan i ne smije spremiti ništa.
func pregledajPrijeIzmjene(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, id string) error {
	if !drziKljuc(potpis) {
		return nil
	}
	cekaju, err := cekajuPregled(ctx, tx, id)
	if err == nil && len(cekaju) > 0 {
		err = pregledajUskladjen(ctx, tx, rec, potpis, id)
	}
	if err != nil {
		log.Printf("Prava: račun %.80q nije izmijenjen, jer primljene izmjene nisu uspoređene s odlukama: %v", id, err)
		return nijePregledan{err}
	}
	return nil
}

// pregledajUskladjen je pregledajZaostale za račun koji ne čeka usklađivanje, i kojem se
// zbog usporedbe na površini ne mijenjaju prava (errUsporedbaMijenja)
func pregledajUskladjen(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, id string) error {
	p, err := procitajRacunPrije(ctx, tx, id)
	if err == nil && p.istekla {
		err = errCekaUskladjivanje
	}
	prije, err := pravaNaPovrsini(ctx, tx, id, err)
	if err == nil {
		err = pregledajZaostale(ctx, tx, rec, potpis, id)
	}
	poslije, err := pravaNaPovrsini(ctx, tx, id, err)
	if err == nil && poslije != prije {
		err = errUsporedbaMijenja
	}
	return err
}

// pravaNaPovrsini su prava računa id na površini, osim kad je ranije već bila greška (err)
func pravaNaPovrsini(ctx context.Context, tx *sql.Tx, id string, err error) (string, error) {
	if err != nil {
		return "", err
	}
	prava, _, err := pravaRacunaSPovrsine(ctx, tx, id)
	return prava, err
}
