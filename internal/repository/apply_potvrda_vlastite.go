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
	vlastite, err := vlastiteVerzije(ctx, tx, entitet, id)
	if err != nil || len(vlastite) == 0 {
		return false, err
	}
	odluke, _, err := odlukeZaStanje(ctx, tx, entitet, id)
	var z vlastitaPrava
	if err == nil {
		z, err = zaPotpis(ctx, tx, entitet, id, odluke, vlastite)
	}
	if err != nil || z.v == nil || z.ceka {
		return false, err
	}
	err = z.potpisi(ctx, tx, rec, potpis)
	return err == nil, err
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

// zaPotpis je vlastita verzija kojoj treba potpis, s pravima
func zaPotpis(ctx context.Context, tx *sql.Tx, entitet, id string, odluke odlukeZapisa, vlastite map[string]bool) (vlastitaPrava, error) {
	o := ogradePrava[entitet]
	drugdje, err := izracunajStanje(ctx, tx, o, entitet, id, odluke, nil, nil)
	z := vlastitaPrava{v: drugdje.vlastitaZaPotpis(vlastite)}
	if err != nil || z.v == nil {
		return vlastitaPrava{}, err
	}
	tada, err := izracunajStanje(ctx, tx, o, entitet, id, odluke.prije(z.v.VersionID), nil, nil)
	z.prava, _ = o.prava(*z.v) // verzija koja čeka da se pročitati
	if c := tada.prvaTudjaCeka(z.v.VersionID, vlastite, ""); c != nil {
		z.prava = o.pravaVlastite(c.prije, drugdje.prava, z.prava)
	}
	z.ceka = drugdje.prvaTudjaCeka(z.v.VersionID, vlastite, z.prava) != nil
	return z, err
}

// vlastitaZaPotpis je zadnja vlastita verzija poslije zadnje točke, kad bi
// bez potpisa čekala ili bila odbijena; nil kad je nema ili ne treba potpis
func (s stanjePrava) vlastitaZaPotpis(vlastite map[string]bool) *ledger.Version {
	for j := len(s.verzije) - 1; j >= 0 && s.verzije[j].v.VersionID > s.tocka; j-- {
		if vlastite[s.verzije[j].v.VersionID] {
			return s.verzije[j].bezOdluke()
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
	return odlukeZapisa{potvrde: uzmi(o.potvrde), odbijanja: uzmi(o.odbijanja), upisane: o.upisane}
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
