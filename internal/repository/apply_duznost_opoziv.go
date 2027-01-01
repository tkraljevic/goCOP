package repository

// Opoziv dužnosti je konačan (Odluke (1. 1. 2027.), 3): tko dužnost treba
// ponovno, dobije novu. Računala dužnost mijenjaju i dok nisu povezana, a svaka
// verzija nosi cijelu dužnost kakva je na računalu koje je piše. Verzija računala
// koje za opoziv nije znalo zato kaže da dužnost vrijedi, i kad je novija od
// opoziva. Opoziv se stoga vodi zasebno (uzOpozive), a ostala se polja računaju kao
// da ga verzija ne nosi (ziva):
//
//   - obična dužnost je opozvana čim je u knjizi ijedan opoziv, kojim god redom
//     verzije stigle;
//   - dužnost kojoj je potpisana odluka dala upravu organizacije opozvana je tek
//     kad opoziv potpiše računalo s ključem mreže, i kad je opoziv napisan prije
//     te odluke. Dotad čeka kao zasebna promjena, pa ne nestaje s drugom promjenom
//     iste dužnosti. Na računalu na kojem je napravljen vrijedi odmah;
//   - kad je dužnosti uprava potpisom oduzeta, a ostala joj je obična uloga,
//     kasniji opoziv ne treba potpis, kao ni za drugu običnu dužnost;
//   - odbijen opoziv pokriva opozive napisane do te odluke, a kasniji opet čeka.
//     O ostalim poljima njime nije odlučeno;
//   - svaki potpisan opoziv je konačan, i kad iza njega stoje druge potvrde.
//
// Istek koji računalo samo računa (preracunavaSe) nije dio usporedbe: o njemu nema
// tko odlučiti, a u verziji i u odluci ostaje samo zbog ranijih programa.

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/razmjena"
)

// opisOpozvanaDuznost je opis opoziva dužnosti koja sad ne daje upravu
const opisOpozvanaDuznost = "opoziva dužnost: "

// ---- polja prava bez opoziva i bez izračunatog isteka ----

// prilagodi mijenja zapis prava dužnosti koja postoji; ostalo vraća kakvo jest
func prilagodi(prava string, f func(*pravaDuznostiZapis)) string {
	if !zivaPrava(prava) {
		return prava
	}
	p := citajPrava[pravaDuznostiZapis](prava)
	if p.Privremena && (p.SObranom || p.OvisiO != nil) {
		p.Istek = nil
	}
	f(&p)
	return uJSON(p)
}

// bezIzracunatog su prava dužnosti bez isteka koji svako računalo računa samo
func bezIzracunatog(prava string) string { return prilagodi(prava, func(*pravaDuznostiZapis) {}) }

// istaPrava: prava zapisa su ista. Izračunat istek dužnosti se ne gleda: na površini
// je ovog računala, a u verziji onoga koje ju je napisalo.
func istaPrava(entitet, a, b string) bool {
	if entitet == EntityDuties {
		a, b = bezIzracunatog(a), bezIzracunatog(b)
	}
	return a == b
}

// zivaDuznost su prava dužnosti kao da nije opozvana, a opozvanaDuznost kao da
// jest; oba su bez izračunatog isteka
func zivaDuznost(prava string) string {
	return prilagodi(prava, func(p *pravaDuznostiZapis) { p.Aktivna = true })
}

func opozvanaDuznost(prava string) string {
	return prilagodi(prava, func(p *pravaDuznostiZapis) { p.Aktivna = false })
}

// jeOpozvana: dužnost s pravima prava postoji, a opozvana je
func jeOpozvana(prava string) bool {
	d := duznostIzPrava(prava)
	return d != nil && !d.IsActive
}

// uvjetOpoziva je uvjet retka knjige: verzija kaže da je dužnost opozvana, kao
// opozivVerzija. Uz njega u upitu stoji zapis ili oznaka verzije, da se ne čitaju sve
// dužnosti iz knjige.
const uvjetOpoziva = `entity = '` + EntityDuties + `' AND archived = 0
	AND CASE WHEN json_valid(payload) THEN payload ->> '$.is_active' = 0 END`

// promjenaJeOpoziv je uvjet retka popisa promjena: čeka verzija koja dužnost opoziva
const promjenaJeOpoziv = `EXISTS (SELECT 1 FROM record_versions o WHERE o.version_id = p.version_id AND o.` + uvjetOpoziva + `)`

// opozivVerzija: verzija v kaže da je dužnost opozvana
func opozivVerzija(v ledger.Version) bool {
	prava, _ := pravaVerzijeDuznosti(v)
	return jeOpozvana(prava)
}

// pravaZiveDuznosti je pravaVerzijeDuznosti bez opoziva
func pravaZiveDuznosti(v ledger.Version) (string, bool) {
	prava, citljivo := pravaVerzijeDuznosti(v)
	return zivaDuznost(prava), citljivo
}

// promjenaZiveDuznosti je promjenaDuznostiOd bez opoziva
func promjenaZiveDuznosti(ctx context.Context, tx *sql.Tx, _ string, prava string, v ledger.Version, _ func() (bool, error)) (promjenaPrava, error) {
	nova, citljivo := pravaZiveDuznosti(v)
	if !citljivo {
		return promjenaPrava{}, nil // kao promjenaDuznostiOd
	}
	return promjenaDuznosti(ctx, tx, prava, nova, v.Archived)
}

// ziva je izračun dužnosti bez opoziva. Odbijenom opozivu ostaju njegova prava:
// odbijena je ta verzija, a ne ostala polja u njoj, pa se na verzije s istim
// poljima ne prenosi.
func (z izracun) ziva() izracun {
	z.o.prava, z.o.promjenaOd = pravaZiveDuznosti, promjenaZiveDuznosti
	o := z.odluke
	z.odluke.potvrde = map[string]razmjena.PotvrdaPrava{}
	z.odluke.odbijanja = map[string]razmjena.PotvrdaPrava{}
	for id, p := range o.potvrde {
		p.Prava = zivaDuznost(p.Prava)
		z.odluke.potvrde[id] = p
	}
	for id, p := range o.odbijanja {
		if !jeOpozvana(p.Prava) {
			p.Prava = zivaDuznost(p.Prava)
		}
		z.odluke.odbijanja[id] = p
	}
	if z.kljucem != nil {
		z.kljucem = &vlastitaPrava{v: z.kljucem.v, prava: zivaDuznost(z.kljucem.prava)}
	}
	return z
}

// ---- odluke o opozivu ----

// odlukeOpoziva je što potpisane odluke kažu o upravi i o opozivu dužnosti
type odlukeOpoziva struct {
	uprava   string                 // mjesto zadnje potvrde koja je dužnosti dala upravu; prazno kad takve nema
	spustena string                 // mjesto prve potvrde poslije nje, koja joj je upravu oduzela, a ulogu ostavila
	potpisan string                 // oznaka najranijeg potpisanog opoziva; prazno kad ga nema
	odbijen  *razmjena.PotvrdaPrava // zadnje odbijanje opoziva
}

// oOpozivu slaže odlukeOpoziva. Odbijena verzija ništa ne potvrđuje, i kad o njoj
// postoji i potvrda.
func (o odlukeZapisa) oOpozivu() odlukeOpoziva {
	var out odlukeOpoziva
	var potvrde []razmjena.PotvrdaPrava
	for id, p := range o.potvrde {
		if !o.odbijena(id) {
			potvrde = append(potvrde, p)
		}
	}
	slices.SortFunc(potvrde, func(a, b razmjena.PotvrdaPrava) int {
		return strings.Compare(mjestoOdluke(a)+a.VersionID, mjestoOdluke(b)+b.VersionID)
	})
	for _, p := range potvrde {
		out.dodajPotvrdu(p)
	}
	out.odbijen = o.odbijenOpoziv()
	return out
}

// odbijenOpoziv je zadnje odbijanje opoziva; nil kad nijedan nije odbijen
func (o odlukeZapisa) odbijenOpoziv() *razmjena.PotvrdaPrava {
	var zadnje *razmjena.PotvrdaPrava
	for _, p := range o.odbijanja {
		if jeOpozvana(p.Prava) && (zadnje == nil || zadnje.Kad.Before(p.Kad)) {
			zadnje = &p
		}
	}
	return zadnje
}

func (o *odlukeOpoziva) dodajPotvrdu(p razmjena.PotvrdaPrava) {
	d := duznostIzPrava(p.Prava)
	switch {
	case d == nil:
	case !d.IsActive:
		o.potpisan = ranijaOznaka(o.potpisan, p.VersionID)
	case d.Role.RazinaUprave() == 1:
		o.uprava, o.spustena = mjestoOdluke(p), ""
	case o.uprava != "" && o.spustena == "":
		o.spustena = mjestoOdluke(p)
	}
}

// ranijaOznaka je manja od dviju oznaka verzije; prazna a znači da je još nema
func ranijaOznaka(a, b string) string {
	if a == "" {
		return b
	}
	return min(a, b)
}

// Ishodi opoziva napisanog u verziji
const (
	opozivKonacan  = "konačan"
	opozivCeka     = "čeka"
	opozivPokriven = "pokriven" // napisan je prije nego što je opoziv iste dužnosti odbijen
	opozivOdlucen  = "odlučen"  // o samoj verziji postoji potpisana odluka
)

// ishodOpoziva kaže vrijedi li opoziv napisan u verziji v. Vrijeme odbijanja
// gleda se na sekundu, jer je samo tako u potpisu.
func (z izracun) ishodOpoziva(o odlukeOpoziva, v ledger.Version) string {
	if o.uprava == "" {
		return opozivKonacan
	}
	if _, tocna := z.odluke.tocna(v); tocna {
		return opozivOdlucen
	}
	if o.odbijen != nil {
		if t, _ := ledger.VrijemeOznake(v.VersionID); !t.After(o.odbijen.Kad.Truncate(time.Second)) {
			return opozivPokriven
		}
	}
	if o.spustena != "" && z.mjesto(v) > o.spustena {
		return opozivKonacan
	}
	return opozivCeka
}

// ---- stanje dužnosti ----

// stanjeDuznosti je izracunajStanje za dužnost
func (z izracun) stanjeDuznosti(ctx context.Context, tx *sql.Tx, verzije []ledger.Version) (stanjePrava, error) {
	ishodi, konacan := z.ishodiOpoziva(verzije)
	z.vlastite = bezPokrivenih(z.vlastite, ishodi)
	s, err := z.ziva().redom(ctx, tx, verzije)
	svima := s
	if err == nil && (len(z.vlastite) > 0 || z.kljucem != nil) {
		drugdje := z
		drugdje.vlastite, drugdje.kljucem = nil, nil
		svima, err = drugdje.ziva().redom(ctx, tx, verzije)
	}
	if err != nil {
		return s, err
	}
	if konacan != "" {
		s = svima.opozvana(verzije) // i bez vlastite promjene koju drugi još nemaju
		s.opoziv = konacan
	} else {
		z.upisiOpozive(&s, ishodi)
	}
	s.odluke = z.odluke
	return s, opisiOpozive(ctx, tx, &s, ishodi, svima.prava)
}

// bezPokrivenih su vlastite verzije bez opoziva koji je pokriven odbijanjem: takav ne
// vrijedi ni drugdje, pa ni ovdje ne postavlja ostala polja, kakva je ovo računalo
// znalo kad ga je napisalo
func bezPokrivenih(vlastite map[string]bool, ishodi map[string]string) map[string]bool {
	out := maps.Clone(vlastite)
	maps.DeleteFunc(out, func(id string, _ bool) bool { return ishodi[id] == opozivPokriven })
	return out
}

// ishodiOpoziva su ishodi svih verzija koje dužnost opozivaju, po oznaci, i oznaka
// najranijeg konačnog opoziva; prazna kad takvog nema
func (z izracun) ishodiOpoziva(verzije []ledger.Version) (ishodi map[string]string, konacan string) {
	o := z.odluke.oOpozivu()
	konacan, ishodi = o.potpisan, map[string]string{}
	for _, v := range verzije {
		if !opozivVerzija(v) {
			continue
		}
		ishodi[v.VersionID] = z.ishodOpoziva(o, v)
		if ishodi[v.VersionID] == opozivKonacan {
			konacan = ranijaOznaka(konacan, v.VersionID)
		}
	}
	return ishodi, konacan
}

// opozvana je stanje konačno opozvane dužnosti: polja su ona koja vide sva
// računala, a ništa više ne čeka. Dužnost koja nikad nije vrijedila ostaje
// zapisana kao opozvana, s poljima iz zadnjeg opoziva. Brisanje joj ne treba
// potvrdu.
func (s stanjePrava) opozvana(verzije []ledger.Version) stanjePrava {
	s.verzije = slices.Clone(s.verzije)
	if j := len(s.verzije) - 1; j >= 0 && s.verzije[j].v.Archived && s.verzije[j].stanje == PravaCeka {
		s.prava = pravaObrisanog
	}
	if s.prava == "" {
		s.prava = pravaZadnjegOpoziva(verzije)
	}
	s.prava = opozvanaDuznost(s.prava)
	for j := range s.verzije {
		if s.verzije[j].stanje == PravaCeka {
			s.verzije[j].stanje = ""
		}
	}
	return s
}

// pravaZadnjegOpoziva su prava iz zadnje verzije koja dužnost opoziva
func pravaZadnjegOpoziva(verzije []ledger.Version) string {
	prava := ""
	for _, v := range verzije {
		if opozivVerzija(v) {
			prava, _ = pravaVerzijeDuznosti(v)
		}
	}
	return prava
}

// upisiOpozive upisuje ishode opoziva koji nije konačan. Opoziv s ovog računala
// ovdje vrijedi i dok čeka.
func (z izracun) upisiOpozive(s *stanjePrava, ishodi map[string]string) {
	pokrio := z.odluke.oOpozivu().odbijen
	for j := range s.verzije {
		i := &s.verzije[j]
		switch ishodi[i.v.VersionID] {
		case opozivPokriven:
			i.stanje, i.odluka, i.preneseno = PravaOdbijeno, pokrio, true
		case opozivCeka:
			i.stanje = PravaCeka
			if z.vlastita(i.v.VersionID) {
				s.prava, s.opoziv, i.stanje = opozvanaDuznost(s.prava), i.v.VersionID, ""
			}
		}
	}
}

// vlastita: verzija s ovog računala, pa ovdje vrijedi i bez potpisa
func (z izracun) vlastita(versionID string) bool {
	return z.vlastite[versionID] || z.kljucem != nil && z.kljucem.v.VersionID == versionID
}

// opisiOpozive upisuje prava i opis verzijama koje dužnost opozivaju, za popis
// promjena: izračun bez opoziva o njemu ne kaže ništa. Opis ne ovisi o isteku, jer se
// dužnost koja je istekla može produžiti. prije su prava koja bez opoziva vrijede.
func opisiOpozive(ctx context.Context, tx *sql.Tx, s *stanjePrava, ishodi map[string]string, prije string) error {
	var err error
	for j := range s.verzije {
		i := &s.verzije[j]
		if _, opoziv := ishodi[i.v.VersionID]; !opoziv {
			continue
		}
		i.prava = opozvanaDuznost(i.prava)
		if err == nil && i.stanje != "" {
			i.promjena, err = promjenaOpoziva(ctx, tx, prije, i.prava)
		}
	}
	return err
}

// promjenaOpoziva je opoziv dužnosti za popis promjena; dužnost koja nikad nije
// vrijedila opisuje se po samom opozivu
func promjenaOpoziva(ctx context.Context, tx *sql.Tx, prije, opozvana string) (promjenaPrava, error) {
	d := duznostIzPrava(prije)
	if d == nil {
		d = duznostIzPrava(opozvana)
	}
	opis := opisOpozvanaDuznost
	if d.Role.RazinaUprave() == 1 {
		opis = opisOduzetaDuznost
	}
	racun, err := imeVlasnika(ctx, tx, d.UserID.String())
	return promjenaPrava{racun: racun, promjene: []string{opis + d.Role.Label()}, otisak: otisakPrava(opozvana)}, err
}

// opozivCekaPotpis je opoziv s ovog računala koji drugdje još čeka; nil kad takvog
// nema. Potpisuje se i kad je poslije njega potvrđeno nešto drugo: opoziv time nije
// nestao.
func (s stanjePrava) opozivCekaPotpis(vlastite map[string]bool) *ledger.Version {
	for j := range s.verzije {
		if i := &s.verzije[j]; i.stanje == PravaCeka && vlastite[i.v.VersionID] && i.v.Entity == EntityDuties && jeOpozvana(i.prava) {
			return &i.v
		}
	}
	return nil
}

// ---- bez potpisanih odluka ----

// upitPrviOpoziv je upit za prviOpoziv. Računa se za svaku dužnost, pa čita samo verzije
// i promjene te dužnosti; inače bi se pokretanje na velikoj knjizi produljilo višestruko.
var upitPrviOpoziv = `SELECT COALESCE(MIN(version_id), '') FROM record_versions WHERE entity = ? AND entity_id = ?
	AND ` + uvjetOpoziva + ` AND version_id NOT IN (SELECT version_id FROM prava_na_potvrdi WHERE entity = ? AND entity_id = ? AND stanje = ?)
	AND ` + ledger.UvjetVremena("created_at")

// prviOpoziv je oznaka prve verzije koja kaže da je dužnost id opozvana, a da to na
// ovom računalu nije odbijeno; prazna kad je nema. Tako se gleda dužnost o kojoj ne
// odlučuju potpisane odluke: izvan mreže i prije prijelaza.
func prviOpoziv(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	var opoziv string
	err := tx.QueryRowContext(ctx, upitPrviOpoziv, EntityDuties, id, EntityDuties, id, PravaOdbijeno).Scan(&opoziv)
	return opoziv, err
}

// opozivBezOdluka je prviOpoziv za dužnost kakva je na površini. Ona koja ondje daje
// upravu organizacije ostaje dok se opoziv ne potvrdi na popisu.
func opozivBezOdluka(ctx context.Context, tx *sql.Tx, id string) (string, error) {
	cur, err := duznostSPovrsine(ctx, tx, id)
	if err != nil || upravaNaPovrsini(cur, time.Now()) {
		return "", err
	}
	return prviOpoziv(ctx, tx, id)
}

// zadnjaUzOpoziv je zadnjaPrava kad o zapisu ne odlučuju potpisane odluke: dužnost je
// opozvana čim je u knjizi ijedan opoziv, i kad ga zadnja verzija ne nosi
func zadnjaUzOpoziv(ctx context.Context, tx *sql.Tx, entitet, id string) (ledger.Version, bool, error) {
	v, ima, err := zadnjaPrava(ctx, tx, entitet, id)
	if err != nil || !ima {
		return v, ima, err
	}
	v, err = uzRanijiOpoziv(ctx, tx, v)
	return v, true, err
}

// uzRanijiOpoziv je verzija v, a dužnost koja je opozvana ranijom i u njoj je opozvana
func uzRanijiOpoziv(ctx context.Context, tx *sql.Tx, v ledger.Version) (ledger.Version, error) {
	if v.Entity != EntityDuties || v.Archived {
		return v, nil
	}
	opoziv, err := opozivBezOdluka(ctx, tx, v.EntityID)
	var d models.Duty
	if err != nil || opoziv == "" || json.Unmarshal(v.Payload, &d) != nil {
		return v, err
	}
	d.IsActive = false
	v, _, err = sDrugimSadrzajem(v, d)
	return v, err
}
