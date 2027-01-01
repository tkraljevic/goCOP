package repository

// Vlastite verzije računala s ključem mreže koje su nastale bez potpisa, jer
// tada nisu mijenjale ništa što se štiti (npr. prijava ili lozinka običnog
// računa). Poslije njih takva verzija ipak može ispasti promjena prava: kad
// administrator potvrdi raniju promjenu s drugog računala, ili kad račun
// dobije upravu. Od nje tada vrijedi samo ono što je sama promijenila, a
// ostalo je kako je potvrđeno (pravaVlastite). Računalo s ključem to računa
// odmah (stanjeIzKnjige), a ostala kad stigne potpis (potpisiVlastitu).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"gocop/internal/ledger"
	"gocop/internal/razmjena"
)

// vlastitaPrava je vlastita verzija kojoj treba potpis i prava koja vrijede
// nakon nje
type vlastitaPrava struct {
	v     *ledger.Version // nil kad takve nema
	prava string
	// ceka: ispred nje još čeka promjena s drugog računala; potpis bi je
	// maknuo s popisa bez odluke
	ceka bool
}

// potpisiVlastitu: zadnja vlastita verzija zapisa poslije zadnje potvrde,
// koja bi drugdje čekala ili bila odbijena, dobiva potvrdu (NacinIzmjena).
// Dok ispred nje čeka promjena s drugog računala, ne potpisuje se.
func potpisiVlastitu(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, entitet, id string) (bool, error) {
	z, err := vlastitaBezPotpisa(ctx, tx, entitet, id)
	if err != nil || z.v == nil {
		return false, err
	}
	err = z.potpisi(ctx, tx, rec, potpis)
	return err == nil, err
}

// potpisiVlastituUzUpravu je potpisiVlastitu na računalu koje je ključ mreže dobilo
// tek poslije te izmjene. Izmjena koja bi svima oduzela zadnja stalna prava globalnog
// administratora ne potpisuje se, nego čeka odluku na popisu (ErrZadnjiAdministrator).
func potpisiVlastituUzUpravu(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, entitet, id string) (bool, error) {
	z, err := vlastitaBezPotpisa(ctx, tx, entitet, id)
	if err == nil && z.v != nil {
		err = cekaZbogUprave(ctx, tx, entitet, id)
	}
	if err != nil || z.v == nil {
		return false, err
	}
	err = z.potpisi(ctx, tx, rec, potpis)
	return err == nil, err
}

// cekaZbogUprave: kad stalna prava globalnog administratora nema nitko, a bez izmjena
// zapisa s ovog računala imao bi ih netko, te izmjene više ne vrijede kao vlastite:
// čekaju na popisu kao da su stigle s drugog računala, a zapis je opet kakav je i
// drugdje. Inače ne mijenja ništa.
func cekaZbogUprave(ctx context.Context, tx *sql.Tx, entitet, id string) error {
	ima, err := imaAdministratora(ctx, tx)
	if err != nil || ima {
		return err
	}
	var bezNjih error
	err = uSavepointu(ctx, tx, func() error { return bezVlastitih(ctx, tx, entitet, id) }, func(e error) { bezNjih = e })
	switch {
	case err != nil || errors.Is(bezNjih, ErrZadnjiAdministrator): // ni bez njih nitko
		return err
	case bezNjih != nil:
		return bezNjih
	}
	return fmt.Errorf("promjena s ovog računala nije potpisana i čeka odluku na stranici Stanje razmjene: %w", ErrZadnjiAdministrator)
}

// bezVlastitih: izmjene zapisa s ovog računala više se ne vode kao vlastite, a na
// površini je zapis kakav je i drugdje. ErrZadnjiAdministrator kad ni tada stalna prava
// globalnog administratora nema nitko.
func bezVlastitih(ctx context.Context, tx *sql.Tx, entitet, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM prava_vlastite WHERE version_id IN
		(SELECT version_id FROM record_versions WHERE entity = ? AND entity_id = ?)`, entitet, id)
	if err == nil {
		err = obnoviUzRacun(ctx, tx, entitet, id)
	}
	if err == nil {
		err = ostajeAdministrator(ctx, tx)
	}
	return err
}

// vlastitaBezPotpisa je vlastita verzija koju treba potpisati, i ispred koje
// više ništa ne čeka; bez verzije kad takve nema
func vlastitaBezPotpisa(ctx context.Context, tx *sql.Tx, entitet, id string) (vlastitaPrava, error) {
	vlastite, err := vlastiteVerzije(ctx, tx, entitet, id)
	if err != nil || len(vlastite) == 0 {
		return vlastitaPrava{}, err
	}
	odluke, _, err := odlukeZaStanje(ctx, tx, entitet, id)
	var z vlastitaPrava
	if err == nil {
		z, err = zaPotpis(ctx, tx, entitet, id, odluke, vlastite)
	}
	if err != nil || z.ceka {
		return vlastitaPrava{}, err
	}
	return z, nil
}

// potpisi potpisuje vlastitu verziju. Kad je njome računu oduzeta uprava (npr.
// opoziv na računalu koje je ključ dobilo tek poslije), račun se uskladi kao uz
// svaki opoziv (odbijBezUprave).
func (z vlastitaPrava) potpisi(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze) error {
	prije := racuniPrijeOdluke(ctx, tx, potpis, *z.v)
	err := potpisiSPravima(ctx, tx, rec, potpis, *z.v, z.prava, razmjena.OdlukaPotvrdeno, razmjena.NacinIzmjena, "")
	if err == nil {
		err = odbijBezUprave(ctx, tx, rec, potpis, prije)
	}
	if err == nil {
		err = obnoviRacuneDuznosti(ctx, tx, z.v.EntityID)
	}
	return err
}

// potpisiBezSata potpisuje vlastitu verziju računa uz opoziv uprave. Sat se ne
// provjerava, kao ni za potpisiOdbijanje: opoziv ne smije zapeti.
func (z vlastitaPrava) potpisiBezSata(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze) error {
	return zapisiPotpis(ctx, tx, rec, potpis, *z.v, razmjena.PotvrdaPrava{Prava: z.prava, Odluka: razmjena.OdlukaPotvrdeno,
		Nacin: razmjena.NacinIzmjena, Kad: satOdluke()})
}

// zaPotpis je vlastita verzija kojoj treba potpis, s pravima
func zaPotpis(ctx context.Context, tx *sql.Tx, entitet, id string, odluke odlukeZapisa, vlastite map[string]bool) (vlastitaPrava, error) {
	o := ogradePrava[entitet]
	drugdje, err := izracunajStanje(ctx, tx, o, entitet, id, odluke, nil, nil)
	z := vlastitaPrava{v: drugdje.vlastitaZaPotpis(vlastite)}
	if err != nil || z.v == nil {
		return vlastitaPrava{}, err
	}
	z.prava, err = pravaUzPotpis(ctx, tx, *z.v, odluke, vlastite, drugdje.prava)
	z.ceka = drugdje.prvaTudjaCeka(z.v.VersionID, vlastite, z.prava) != nil
	return z, err
}

// pravaUzPotpis su prava nakon vlastite verzije v: što je sama promijenila
// prema onome što je ovo računalo tada znalo, a ostalo kako je potvrđeno
func pravaUzPotpis(ctx context.Context, tx *sql.Tx, v ledger.Version, odluke odlukeZapisa, vlastite map[string]bool, potvrdjeno string) (string, error) {
	o := ogradePrava[v.Entity]
	tada, err := izracunajStanje(ctx, tx, o, v.Entity, v.EntityID, odluke.prije(v.VersionID), nil, nil)
	prava, _ := o.prava(v) // verzija ovog računala da se pročitati
	if c := tada.prvaTudjaCeka(v.VersionID, vlastite, ""); c != nil {
		prava = o.pravaVlastite(c.prije, potvrdjeno, prava)
	}
	return prava, err
}

// vlastitaBezUprave je zadnja vlastita verzija računa poslije zadnje potvrde i
// prava koja nakon nje trebaju vrijediti kad račun ostane bez uprave: kao uz
// potpis (pravaUzPotpis), a bez onoga što oduzimaju promjene koje ispred nje
// čekaju, jer se one tada provode. Računa se dok uprava još vrijedi: poslije se
// više ne vidi što je čekalo. Kad je već istekla (istekla), računa se kao da vrijedi.
func vlastitaBezUprave(ctx context.Context, tx *sql.Tx, id string, istekla bool) (vlastitaPrava, error) {
	vlastite, err := vlastiteVerzije(ctx, tx, EntityUsers, id)
	var odluke odlukeZapisa
	if err == nil {
		odluke, _, err = odlukeZaStanje(ctx, tx, EntityUsers, id)
	}
	odluke.uzUpravu = istekla
	var drugdje stanjePrava
	if err == nil {
		drugdje, err = izracunajStanje(ctx, tx, ogradePrava[EntityUsers], EntityUsers, id, odluke, nil, nil)
	}
	i := drugdje.zadnjaVlastita(vlastite)
	if err != nil || i == nil {
		return vlastitaPrava{}, err
	}
	prava, err := pravaUzPotpis(ctx, tx, i.v, odluke, vlastite, drugdje.prava)
	return vlastitaPrava{v: &i.v, prava: drugdje.uzOduzimanja(i.v.VersionID, vlastite, prava)}, err
}

// uzOduzimanja su prava računa bez onoga što oduzimaju promjene s drugih
// računala koje čekaju ispred verzije versionID; one koje daju pristup ne broje se
func (s stanjePrava) uzOduzimanja(versionID string, vlastite map[string]bool, prava string) string {
	for _, i := range s.verzije {
		if i.stanje == PravaCeka && i.v.VersionID < versionID && !vlastite[i.v.VersionID] && !dajePristup(i.prije, i.prava) {
			prava = ogradePrava[EntityUsers].pravaVlastite(i.prije, prava, i.prava)
		}
	}
	return prava
}

// vlastitaZaPotpis je opoziv dužnosti koji drugdje čeka, a inače zadnja vlastita
// verzija poslije zadnje točke, kad bi bez potpisa čekala ili bila odbijena; nil
// kad je nema ili ne treba potpis
func (s stanjePrava) vlastitaZaPotpis(vlastite map[string]bool) *ledger.Version {
	if v := s.opozivCekaPotpis(vlastite); v != nil {
		return v
	}
	if i := s.zadnjaVlastita(vlastite); i != nil {
		return i.bezOdluke()
	}
	return nil
}

// zadnjaVlastita je zadnja vlastita verzija poslije zadnje točke; nil kad je nema
func (s stanjePrava) zadnjaVlastita(vlastite map[string]bool) *ishodVerzije {
	for j := len(s.verzije) - 1; j >= 0 && s.verzije[j].v.VersionID > s.tocka; j-- {
		if vlastite[s.verzije[j].v.VersionID] {
			return &s.verzije[j]
		}
	}
	return nil
}

// bezOdluke je verzija koja čeka ili je odbijena bez potpisane odluke o
// njoj; nil inače
func (i ishodVerzije) bezOdluke() *ledger.Version {
	if i.odluka != nil || i.stanje == "" {
		return nil
	}
	return &i.v
}

// prvaTudjaCeka je prva promjena s drugog računala ispred verzije versionID
// koja čeka, a prava joj nisu osim; nil kad je nema
func (s stanjePrava) prvaTudjaCeka(versionID string, vlastite map[string]bool, osim string) *ishodVerzije {
	for j := range s.verzije {
		i := &s.verzije[j]
		if i.stanje == PravaCeka && i.v.VersionID < versionID && !vlastite[i.v.VersionID] && i.prava != osim {
			return i
		}
	}
	return nil
}

// prije su odluke upisane u knjigu prije verzije versionID: one za koje je
// računalo s ključem znalo kad je tu verziju napisalo
func (o odlukeZapisa) prije(versionID string) odlukeZapisa {
	uzmi := func(sve map[string]razmjena.PotvrdaPrava) map[string]razmjena.PotvrdaPrava {
		out := map[string]razmjena.PotvrdaPrava{}
		for id, p := range sve {
			if o.upisane[p.Potpis] < versionID {
				out[id] = p
			}
		}
		return out
	}
	return odlukeZapisa{potvrde: uzmi(o.potvrde), odbijanja: uzmi(o.odbijanja), upisane: o.upisane, uzUpravu: o.uzUpravu}
}

// ---- prava nakon vlastite verzije ----

// spojenaPrava slaže prava nakon kasnije vlastite verzije: brisanje vrijedi s
// koje god strane došlo, a za živ zapis odlučuje spoji
func spojenaPrava(spoji func(prije, potvrdjeno, kasnije string) string) func(prije, potvrdjeno, kasnije string) string {
	return func(prije, potvrdjeno, kasnije string) string {
		switch {
		case !zivaPrava(kasnije):
			return kasnije
		case !zivaPrava(potvrdjeno) || !zivaPrava(prije):
			return potvrdjeno
		}
		return spoji(prije, potvrdjeno, kasnije)
	}
}

// izmijenjeno je kasnija vrijednost kad se razlikuje od one prije, a inače
// potvrđena
func izmijenjeno[T any](prije, potvrdjeno, kasnije T) T {
	if uJSON(prije) == uJSON(kasnije) {
		return potvrdjeno
	}
	return kasnije
}

// citajPrava čita zapis prava živog zapisa; piše ga ovaj program, pa se
// uvijek da pročitati
func citajPrava[T any](prava string) T {
	var p T
	_ = json.Unmarshal([]byte(prava), &p) // oblik iz uJSON
	return p
}

// pravaRacunaVlastite: polja koja je kasnija vlastita verzija promijenila
// prema pravima prije (prije) vrijede iz nje, a ostala iz potvrde. Obavezna
// promjena ide uz lozinku.
func pravaRacunaVlastite(prije, potvrdjeno, kasnije string) string {
	a, b, c := citajPrava[pravaRacuna](prije), citajPrava[pravaRacuna](potvrdjeno), citajPrava[pravaRacuna](kasnije)
	b.Zastavica = izmijenjeno(a.Zastavica, b.Zastavica, c.Zastavica)
	b.Aktivan = izmijenjeno(a.Aktivan, b.Aktivan, c.Aktivan)
	if a.Lozinka != c.Lozinka {
		b.Lozinka, b.ObaveznaPromjena = c.Lozinka, c.ObaveznaPromjena
	}
	return uJSON(b)
}

// pravaDuznostiVlastite je isto za dužnost. Račun i uloga ne miješaju se:
// kad je kasnija verzija promijenila jedno od toga, vrijedi cijela.
func pravaDuznostiVlastite(prije, potvrdjeno, kasnije string) string {
	a, b, c := citajPrava[pravaDuznostiZapis](prije), citajPrava[pravaDuznostiZapis](potvrdjeno), citajPrava[pravaDuznostiZapis](kasnije)
	if a.Racun != c.Racun || a.Uloga != c.Uloga {
		return kasnije
	}
	b.Aktivna = izmijenjeno(a.Aktivna, b.Aktivna, c.Aktivna)
	b.Istek = izmijenjeno(a.Istek, b.Istek, c.Istek)
	b.Privremena = izmijenjeno(a.Privremena, b.Privremena, c.Privremena)
	b.Rok = izmijenjeno(a.Rok, b.Rok, c.Rok)
	b.SObranom = izmijenjeno(a.SObranom, b.SObranom, c.SObranom)
	b.OvisiO = izmijenjeno(a.OvisiO, b.OvisiO, c.OvisiO)
	return uJSON(b)
}
