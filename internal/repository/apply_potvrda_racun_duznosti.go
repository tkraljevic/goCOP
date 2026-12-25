package repository

// Račun uz promjenu dužnosti uprave. Treba li promjena lozinke, uključenosti
// ili brisanje računa potvrdu, ovisi i o tome ima li osoba dužnost uprave
// organizacije. Gleda se uprava koju je potvrdilo računalo s ključem mreže, iz
// knjige (upravaIzKnjige), a ne dužnosti na površini: svako računalo tako
// odluči isto, i dok dio zapisa još stiže, a dužnost koja čeka potvrdu na račun
// ne djeluje. Čim se potvrđena dužnost promijeni, račun se u istoj transakciji
// ponovno izračuna.
//
// Zbog nove uprave ne smije se vratiti ono što je na računu bilo prije nje. Kad
// je dodijeli ili potvrdi računalo s ključem mreže, ono zato potpiše i račun
// kakav je u tom trenutku (potpisiUzUpravu).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/razmjena"
)

// racuniDuznostiUprave su računi kojima je dužnost id u nekoj svojoj verziji
// pripadala, kad je ijedna davala upravu organizacije; inače ih nema
func racuniDuznostiUprave(ctx context.Context, tx *sql.Tx, id string) ([]string, error) {
	verzije, err := verzijeZapisaTx(ctx, tx, EntityDuties, id)
	uprava := false
	var racuni []string
	for _, v := range verzije {
		prava, _ := pravaVerzijeDuznosti(v)
		d := duznostIzPrava(prava)
		if d == nil {
			continue // spomenik ili sadržaj koji se ne da pročitati
		}
		uprava = uprava || d.Role.RazinaUprave() == 1
		if racun := d.UserID.String(); !slices.Contains(racuni, racun) {
			racuni = append(racuni, racun)
		}
	}
	if !uprava {
		return nil, err
	}
	return racuni, err
}

// obnoviRacuneDuznosti ponovno računa račune kojima je neka od dužnosti davala ili
// daje upravu organizacije
func obnoviRacuneDuznosti(ctx context.Context, tx *sql.Tx, duznosti ...string) error {
	var greske error
	for _, id := range duznosti {
		racuni, err := racuniDuznostiUprave(ctx, tx, id)
		for _, racun := range racuni {
			err = errors.Join(err, obnoviRacunDuznosti(ctx, tx, racun, id))
		}
		greske = errors.Join(greske, err)
	}
	return greske
}

// obnoviRacunDuznosti ponovno računa račun, a kad se on time vrati na površinu, i
// dužnost: prije svog računa nije mogla na nju. Račun koji ne prođe (npr. isto
// korisničko ime ima drugi račun) ide među nedovršene, a dužnost se svejedno
// mijenja: oduzimanje uprave ne smije zapeti zbog računa.
func obnoviRacunDuznosti(ctx context.Context, tx *sql.Tx, racun, duznost string) error {
	prije, err := naPovrsini(ctx, tx, EntityUsers, racun)
	if err == nil {
		err = obnoviUSavepointu(ctx, tx, EntityUsers, racun)
	}
	poslije := false
	if err == nil && !prije {
		poslije, err = naPovrsini(ctx, tx, EntityUsers, racun)
	}
	if err == nil && poslije {
		err = obnoviUSavepointu(ctx, tx, EntityDuties, duznost)
	}
	return err
}

// obnoviRacunePaketa ponovno računa račune dužnosti uprave iz primljenog paketa,
// kad je sve iz njega već primijenjeno. Dužnost ne mora biti na površini, a
// mijenja je i odluka o njoj, pa se gleda paket, a ne ono što je prošlo.
func obnoviRacunePaketa(ctx context.Context, tx *sql.Tx, paket []ledger.Version) error {
	var duznosti []string
	for _, v := range paket {
		if p, ok := potvrdaZapisa(v); ok && p.Entitet == EntityDuties {
			duznosti = append(duznosti, p.Zapis)
		}
		if v.Entity == EntityDuties {
			duznosti = append(duznosti, v.EntityID)
		}
	}
	slices.Sort(duznosti)
	return obnoviRacuneDuznosti(ctx, tx, slices.Compact(duznosti)...)
}

// racunPrije je račun na računalu s ključem mreže prije promjene dužnosti.
// Grešku čitanja (err) vraća usklađivanje poslije promjene, pa se ona ne spremi.
type racunPrije struct {
	id, prava string
	uprava    bool // račun je globalni administrator, zastavicom ili dužnošću
	ceka      bool // za njega već čeka potvrda promjene prava
	err       error
}

// procitajPrije čita račun prije promjene dužnosti, na računalu s ključem
// mreže; prazno drugdje, i kad o računu ne odlučuju potpisane odluke
func procitajPrije(ctx context.Context, tx *sql.Tx, potpis PotpisMreze, racun string) racunPrije {
	if !drziKljuc(potpis) {
		return racunPrije{}
	}
	s, mjerodavno, err := stanjeIzKnjige(ctx, tx, ogradePrava[EntityUsers], EntityUsers, racun)
	if err != nil || !mjerodavno {
		return racunPrije{err: err}
	}
	p := racunPrije{id: racun, prava: s.prava, ceka: s.imaKojaCeka()}
	var r pravaRacuna
	if zivaPrava(s.prava) {
		p.err = json.Unmarshal([]byte(s.prava), &r)
	}
	if p.uprava = r.Zastavica; p.err == nil && !p.uprava {
		p.uprava, p.err = upravaIzKnjige(ctx, tx, racun)
	}
	return p
}

// racunVerzije je račun kojem verzija v daje dužnost; prazno za spomenik
func racunVerzije(v ledger.Version) string {
	prava, _ := pravaVerzijeDuznosti(v)
	if d := duznostIzPrava(prava); d != nil {
		return d.UserID.String()
	}
	return ""
}

// racunPrijeOdluke je procitajPrije uz odluku o verziji v: račun kojem ona daje
// dužnost; prazno kad je v račun ili spomenik
func racunPrijeOdluke(ctx context.Context, tx *sql.Tx, potpis PotpisMreze, v ledger.Version) racunPrije {
	if racun := racunVerzije(v); v.Entity == EntityDuties && racun != "" {
		return procitajPrije(ctx, tx, potpis, racun)
	}
	return racunPrije{}
}

// procitajPrijeDuznosti je procitajPrije za račun dužnosti id s površine
func procitajPrijeDuznosti(ctx context.Context, tx *sql.Tx, potpis PotpisMreze, id string) racunPrije {
	d, err := getDutyTx(ctx, tx, id)
	if err != nil {
		return racunPrije{err: bezRetka(err)}
	}
	return procitajPrije(ctx, tx, potpis, d.UserID.String())
}

// uskladiRacuneDuznosti je obnoviRacuneDuznosti poslije izmjene ili odluke na
// ovom računalu; prije je račun dužnosti prije nje
func uskladiRacuneDuznosti(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, id string, prije racunPrije) error {
	if prije.err != nil {
		return prije.err
	}
	err := obnoviRacuneDuznosti(ctx, tx, id)
	if err != nil || prije.id == "" || prije.uprava {
		return err
	}
	return potpisiUzUpravu(ctx, tx, rec, potpis, prije)
}

// potpisiUzUpravu: račun koji je upravo dobio upravu ostaje kakav je bio prije
// nje (prije), i obrisan, s potpisom kad bi se inače promijenio ili bi njegova
// ranija izmjena čekala. Dok za račun već čeka promjena, uprava se ne
// dodjeljuje: potpis bi tu promjenu maknuo s popisa bez odluke.
func potpisiUzUpravu(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, prije racunPrije) error {
	ima, err := upravaIzKnjige(ctx, tx, prije.id)
	if err != nil || !ima {
		return err
	}
	if prije.ceka {
		return ErrRacunCekaPotvrdu
	}
	v, err := zaPotpisUzUpravu(ctx, tx, prije)
	if err != nil || v == nil {
		return err
	}
	if err := potpisiSPravima(ctx, tx, rec, potpis, *v, prije.prava, razmjena.OdlukaPotvrdeno, razmjena.NacinIzmjena, ""); err != nil {
		return err
	}
	return obnoviUSavepointu(ctx, tx, EntityUsers, prije.id)
}

// zaPotpisUzUpravu je verzija računa koju treba potpisati da ostane kakav je
// bio prije; nil kad ostaje i bez potpisa
func zaPotpisUzUpravu(ctx context.Context, tx *sql.Tx, prije racunPrije) (*ledger.Version, error) {
	s, err := stanjeDrugdje(ctx, tx, ogradePrava[EntityUsers], EntityUsers, prije.id)
	if err != nil || s.prava == prije.prava && !s.imaKojaCeka() {
		return nil, err
	}
	v := s.zadnjaSPravima(prije.prava)
	if v == nil {
		return nil, errNemaPrava // bez potpisa bi se račun promijenio
	}
	return v, nil
}

// zadnjaSPravima je zadnja verzija s pravima prava o kojoj nije odlučeno; nil
// kad takve nema
func (s stanjePrava) zadnjaSPravima(prava string) *ledger.Version {
	for j := len(s.verzije) - 1; j >= 0; j-- {
		if i := &s.verzije[j]; i.prava == prava && i.odluka == nil {
			return &i.v
		}
	}
	return nil
}

// imaKojaCeka: neka verzija po ovom stanju čeka potvrdu
func (s stanjePrava) imaKojaCeka() bool {
	return slices.ContainsFunc(s.verzije, func(i ishodVerzije) bool { return i.stanje == PravaCeka })
}

// upravaRacuna je upravaIzKnjige koja knjigu čita najviše jednom, tek kad
// zatreba: jedan izračun stanja pita za svaku verziju računa
func upravaRacuna(ctx context.Context, tx *sql.Tx, racun string) func() (bool, error) {
	return sync.OnceValues(func() (bool, error) { return upravaIzKnjige(ctx, tx, racun) })
}

// upravaIzKnjige javlja daje li računu upravu organizacije neka dužnost koju je
// potvrdilo računalo s ključem mreže. Dužnost ne mora biti na površini: ondje je
// nema dok nema računa, područja ili sektora. Dužnost o kojoj ne odlučuju
// potpisane odluke (izvan mreže i prije prijelaza) gleda se na površini.
func upravaIzKnjige(ctx context.Context, tx *sql.Tx, racun string) (bool, error) {
	ids, err := idsOf(ctx, tx, `SELECT entity_id FROM record_versions
		WHERE entity = ? AND CASE WHEN json_valid(payload) THEN payload ->> '$.user_id' = ? END
		UNION SELECT id FROM duties WHERE user_id = ?`, EntityDuties, racun, racun)
	daje := false
	for _, id := range ids {
		if err == nil && !daje {
			daje, err = dajeUpravu(ctx, tx, id, racun)
		}
	}
	return daje, err
}

// dajeUpravu: potvrđena dužnost id daje računu upravu organizacije
func dajeUpravu(ctx context.Context, tx *sql.Tx, id, racun string) (bool, error) {
	_, mjerodavno, err := odlukeZaStanje(ctx, tx, EntityDuties, id)
	var prava string
	if err == nil && mjerodavno {
		var s stanjePrava
		s, err = stanjeDrugdje(ctx, tx, ogradePrava[EntityDuties], EntityDuties, id)
		prava = s.prava
	} else if err == nil {
		prava, _, err = pravaDuznostiSPovrsine(ctx, tx, id)
	}
	d := duznostIzPrava(prava)
	return d != nil && d.UserID.String() == racun && uprava(*d, time.Now()), err
}

// racunJeCekao: računa na površini nema, a za njega je zapisana promjena prava.
// Dužnosti koje su stigle dok je čekao preskočene su (racunDuznostiCeka), pa se
// vraćaju s njim.
func racunJeCekao(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	var ceka bool
	err := tx.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM users WHERE id = ?)
		AND EXISTS (SELECT 1 FROM prava_na_potvrdi WHERE entity = ? AND entity_id = ?)`, id, EntityUsers, id).Scan(&ceka)
	return ceka, err
}
