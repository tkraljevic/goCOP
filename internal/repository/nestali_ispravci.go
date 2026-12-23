package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// NestaoIspravak je ispravak ili brisanje koje stoji u knjizi, a u programu
// se ne vidi, jer je verzija koju je zamijenio napisana uz sat koji je bio
// naprijed
type NestaoIspravak struct {
	Ispravak ledger.Version
	// Vidljiva je verzija koju program sada pokazuje. Sadržaj joj je
	// onakav kakav je na površini: list vodočuvara složen iz povijesti,
	// račun i dužnost bez promjene koja čeka potvrdu.
	Vidljiva ledger.Version
	// IzPovijesti: zapis se slaže iz cijele povijesti, pa pregledana oznaka
	// samo miče ispravak s popisa, a sažimanje i dalje ima svoja pravila
	IzPovijesti bool
}

// bezPopisaIspravaka su zapisi koje ne uređuje čovjek ili vrijede sami za
// sebe, pa ih nema tko ponovno ispraviti
var bezPopisaIspravaka = map[string]bool{
	"prognoza_izdanje": true, "prognoza_model": true, "arhiva_paket": true,
	"memberships": true, "ovlasti": true, entitetOpozivi: true, "zahtjevi_obnove": true,
	"dogadjaji_kljuca": true, "obavijesti_roka": true,
	EntityPotpisniIzdavatelji: true, EntityPotvrdePrava: true,
}

// slozeniIzPovijesti su zapisi kojima površina ne ovisi samo o zadnjoj
// verziji. Dnevnog lista vodočuvara ovdje nema: kad je ispravak pregledan,
// sažimanje list upiše kakav vrijedi i ispravak smije obrisati.
var slozeniIzPovijesti = map[string]bool{
	EntityAkti: true, EntityJournals: true, EntityJournalSheets: true, EntityJournalEntries: true, EntityDezurstva: true,
	EntityVodocuvarskiIzvornici: true,
}

// NestaliIspravci su nepregledani nestali ispravci koje administrator može
// ponovno upisati, od najnovijeg. Ispravka nema kad ono što donosi program
// već pokazuje.
func NestaliIspravci(ctx context.Context, db *sql.DB, rec *ledger.Recorder) ([]NestaoIspravak, error) {
	svi, err := rec.NepregledaniIspravci(ctx)
	if err != nil {
		return nil, err
	}
	var out []NestaoIspravak
	for _, v := range svi {
		if bezPopisaIspravaka[v.Entity] || !istaOznaka(v) || ponovljenoBrisanje(v) {
			continue
		}
		vidljiva, vrijedi, err := vidljivaUz(ctx, db, rec, v)
		if err != nil {
			return nil, err
		}
		if vrijedi || istiZapis(v, vidljiva) {
			continue
		}
		out = append(out, NestaoIspravak{Ispravak: v, Vidljiva: vidljiva, IzPovijesti: slozeniIzPovijesti[v.Entity]})
	}
	return out, nil
}

// ponovljenoBrisanje je spomenik koji je program upisao u poretku iza tuđeg
// brisanja (ledger.ArchiveNakon): oznaka mu je zato starija od vremena
// nastanka, a sat nije kriv
func ponovljenoBrisanje(v ledger.Version) bool {
	oznaka, _ := ledger.VrijemeOznake(v.VersionID) // u popisu su samo ispravne oznake
	return v.Archived && v.CreatedAt.Sub(oznaka) > time.Minute
}

// vidljivaUz je verzija koju program pokazuje umjesto nestalog ispravka v;
// vrijedi kad je ono što v donosi već na površini
func vidljivaUz(ctx context.Context, db *sql.DB, rec *ledger.Recorder, v ledger.Version) (vidljiva ledger.Version, vrijedi bool, err error) {
	top, err := rec.Latest(ctx, v.Entity, v.EntityID)
	if err != nil {
		return v, false, err
	}
	switch v.Entity {
	case EntityVodocuvarski:
		return listUz(ctx, db, *top, v)
	case EntityUsers:
		u, err := getUserTx(ctx, db, v.EntityID)
		return sPovrsine(*top, versionOfUser(u), err)
	case EntityDuties:
		d, err := getDutyTx(ctx, db, v.EntityID)
		return sPovrsine(*top, d, err)
	}
	vidljiva, _, err = verzijaZaPovrsinu(ctx, rec, *top)
	return vidljiva, vidljiva.VersionID == v.VersionID, err
}

// listUz slaže list vodočuvara kakav vrijedi; vrijedi je true kad ispravak
// v nije izgubljen (nestaloSLista)
func listUz(ctx context.Context, db *sql.DB, top, v ledger.Version) (ledger.Version, bool, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return top, false, err
	}
	defer tx.Rollback()
	verzije, err := verzijeListaTx(ctx, tx, v.EntityID)
	if err != nil {
		return top, false, err
	}
	l := slozi(v.EntityID, verzije).glavni
	nestalo, err := nestaloSLista(v, l)
	if err != nil || !nestalo || l == nil {
		return top, !nestalo, err // bez lista je i zadnja verzija brisanje
	}
	return sPovrsine(top, *l, nil)
}

// sPovrsine je verzija top sa sadržajem zapisa kakav je na površini; bez
// retka na površini zapis je obrisan
func sPovrsine[T models.VodocuvarskiList | userVersion | models.Duty](top ledger.Version, zapis T, err error) (ledger.Version, bool, error) {
	top.Archived = errors.Is(err, sql.ErrNoRows)
	if err != nil {
		if top.Archived {
			err = nil
		}
		return top, false, err
	}
	top.Payload, err = json.Marshal(zapis)
	return top, false, err
}

// uzgrednaPolja se mijenjaju i kad čovjek ne promijeni ništa: vrijeme
// izmjene i tko ju je upisao, i zadnja prijava računa
var uzgrednaPolja = []string{"updated_at", "last_login_at", "izmjena"}

// istiZapis javlja nose li dvije verzije isto: obje su brisanje ili im je
// sadržaj jednak bez uzgrednih polja
func istiZapis(a, b ledger.Version) bool {
	if a.Archived || b.Archived {
		return a.Archived == b.Archived
	}
	return len(RazlikaZapisa(a, b)) == 0
}

// RazlikaZapisa su polja sadržaja po kojima se dvije verzije razlikuju, bez
// uzgrednih. Polje kojeg u jednoj nema jednako je praznom. Sadržaj koji nije
// objekt nema polja.
func RazlikaZapisa(a, b ledger.Version) map[string]bool {
	x, y := poljaZapisa(a), poljaZapisa(b)
	razlika := map[string]bool{}
	for _, m := range []map[string]any{x, y} {
		for k := range m {
			if !istaVrijednost(x[k], y[k]) {
				razlika[k] = true
			}
		}
	}
	return razlika
}

func poljaZapisa(v ledger.Version) map[string]any {
	var m map[string]any
	_ = json.Unmarshal(v.Payload, &m) // nečitljiv sadržaj nema polja
	for _, k := range uzgrednaPolja {
		delete(m, k)
	}
	return m
}

// istaVrijednost: prazna vrijednost jednaka je polju kojeg nema, a isto
// vrijeme smije biti zapisano u drugoj zoni
func istaVrijednost(a, b any) bool {
	if praznaVrijednost(a) && praznaVrijednost(b) || reflect.DeepEqual(a, b) {
		return true
	}
	s, okS := a.(string)
	z, okZ := b.(string)
	t, errT := time.Parse(time.RFC3339, s)
	u, errU := time.Parse(time.RFC3339, z)
	return okS && okZ && errT == nil && errU == nil && t.Equal(u)
}

func praznaVrijednost(a any) bool {
	switch x := a.(type) {
	case nil:
		return true
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return reflect.ValueOf(a).IsZero()
}
