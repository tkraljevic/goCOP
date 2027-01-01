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
	// onakav kakav je na površini: list vodočuvara te dnevnik, njegov
	// list i upis složeni iz povijesti, račun i dužnost bez promjene koja čeka potvrdu.
	Vidljiva ledger.Version
}

// bezPopisaIspravaka su zapisi koje ne uređuje čovjek ili vrijede sami za
// sebe, pa ih nema tko ponovno ispraviti
var bezPopisaIspravaka = map[string]bool{
	"prognoza_izdanje": true, "prognoza_model": true, "arhiva_paket": true,
	"memberships": true, "ovlasti": true, entitetOpozivi: true, "zahtjevi_obnove": true,
	"dogadjaji_kljuca": true, "obavijesti_roka": true,
	EntityPotpisniIzdavatelji: true, EntityPotvrdePrava: true,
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
		if bezPopisaIspravaka[v.Entity] || !ideNaPovrsinu(v) || ponovljenoBrisanje(v) {
			continue
		}
		vidljiva, vrijedi, err := vidljivaUz(ctx, db, rec, v)
		if err != nil {
			return nil, err
		}
		if vrijedi || istiZapis(v, vidljiva) {
			continue
		}
		out = append(out, NestaoIspravak{Ispravak: v, Vidljiva: vidljiva})
	}
	return out, nil
}

// pregledaoProgram stoji uz oznaku pregledanog ispravka kad ju je upisao
// program, a ne čovjek
const pregledaoProgram = "program"

// OznaciPrazneIspravke označi pregledanima nestale ispravke koji ne mijenjaju
// ništa (prazanIspravak). Na popisu ih nema, pa ih čovjek ne može označiti, a
// brisanje bi ih svejedno čekalo. Vraća koliko ih je označeno; ispravak koji
// se ne da usporediti ostaje neoznačen, a razlog je u grešci.
func OznaciPrazneIspravke(ctx context.Context, db *sql.DB, rec *ledger.Recorder) (int, error) {
	svi, err := rec.NepregledaniIspravci(ctx)
	greske := []error{err}
	n := 0
	for _, v := range svi {
		prazan, err := prazanIspravak(ctx, db, rec, v)
		if prazan {
			err = rec.OznaciPregledanim(ctx, v.VersionID, pregledaoProgram)
		}
		if prazan && err == nil {
			n++
		}
		greske = append(greske, err)
	}
	return n, errors.Join(greske...)
}

// prazanIspravak javlja da nestao ispravak nosi isto što i zadnja verzija
// zapisa, a popis ga zato ne pokazuje. Nije prazan zapis koji popis ne vodi
// (bezPopisaIspravaka), ispravak koji se ne da pročitati ni ispravak verzije
// predaleko ispred sata: nju čišćenje knjige smije obrisati, a tada vrijedi
// ispravak.
func prazanIspravak(ctx context.Context, db *sql.DB, rec *ledger.Recorder, v ledger.Version) (bool, error) {
	if bezPopisaIspravaka[v.Entity] || !ledger.StaneIza(v.Supersedes) || !v.Archived && poljaZapisa(v) == nil {
		return false, nil
	}
	zadnja, err := vazecaVerzija(ctx, rec, v.Entity, v.EntityID)
	if err != nil || !istiZapis(v, *zadnja) {
		return false, err
	}
	// račun i dužnost smiju čekati potvrdu, pa program ne pokazuje zadnju
	vidljiva, vrijedi, err := vidljivaUz(ctx, db, rec, v)
	return err == nil && (vrijedi || istiZapis(v, vidljiva)), err
}

// ponovljenoBrisanje je spomenik koji je program pri brisanju kanala upisao
// odmah iza zadnje verzije koja ostaje (ledger.ArchiveNakon): oznaka mu je
// zato starija od vremena nastanka, a sat nije kriv
func ponovljenoBrisanje(v ledger.Version) bool {
	oznaka, _ := ledger.VrijemeOznake(v.VersionID) // u popisu su samo ispravne oznake
	return v.Archived && v.CreatedAt.Sub(oznaka) > time.Minute
}

// vidljivaUz je verzija koju program pokazuje umjesto nestalog ispravka v;
// vrijedi kad je ono što v donosi već na površini
func vidljivaUz(ctx context.Context, db *sql.DB, rec *ledger.Recorder, v ledger.Version) (vidljiva ledger.Version, vrijedi bool, err error) {
	top, err := vazecaVerzija(ctx, rec, v.Entity, v.EntityID)
	if err != nil {
		return v, false, err
	}
	switch v.Entity {
	case EntityVodocuvarski:
		return listUz(ctx, db, *top, v)
	case EntityJournalSheets:
		return listDnevnikaUz(ctx, rec, *top, v)
	case EntityJournals, EntityJournalEntries:
		return slozenoDnevnikaUz(ctx, rec, *top, v)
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

// listDnevnikaUz slaže list dnevnika kakav program pokazuje (sloziListDnevnika):
// potvrda iz ispravka v vrijedi i kad je zadnja verzija nema
func listDnevnikaUz(ctx context.Context, rec *ledger.Recorder, top, v ledger.Version) (ledger.Version, bool, error) {
	vidljiva, _, err := verzijaZaPovrsinu(ctx, rec, top)
	if err != nil || vidljiva.Archived {
		return vidljiva, vidljiva.VersionID == v.VersionID, err
	}
	povijest, err := rec.History(ctx, v.Entity, v.EntityID)
	if verzije := listoviVerzija(sIstomOznakom(povijest)); err == nil && len(verzije) > 0 {
		return sPovrsine(vidljiva, sloziListDnevnika(verzije), nil)
	}
	return vidljiva, false, err
}

// slozenoDnevnikaUz slaže neovjereni dnevnik ili njegov upis kakav program
// pokazuje (dnevnikIzPovijesti, sloziDijelove): skupina polja iz ispravka v
// vrijedi i kad zadnja verzija nju nije mijenjala
func slozenoDnevnikaUz(ctx context.Context, rec *ledger.Recorder, top, v ledger.Version) (ledger.Version, bool, error) {
	vidljiva, _, err := verzijaZaPovrsinu(ctx, rec, top)
	if err != nil || vidljiva.Archived || vidljiva.VersionID == v.VersionID {
		return vidljiva, vidljiva.VersionID == v.VersionID, err
	}
	sve, err := rec.History(ctx, v.Entity, v.EntityID)
	povijest := sIstomOznakom(sve)
	if v.Entity == EntityJournals {
		if verzijaOvjerenogDnevnika(vidljiva) {
			return vidljiva, false, err
		}
		j, _ := dnevnikIzPovijesti(povijest, "", models.Journal{})
		return sPovrsine(vidljiva, j, err)
	}
	if zive := ziveVerzijeDijelova(povijest, nil, vrijemeUpisa); err == nil && len(zive) > 0 {
		e, _ := sloziDijelove(zive, dijeloviUpisa)
		return sPovrsine(vidljiva, e, nil)
	}
	return vidljiva, false, err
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
func sPovrsine[T models.VodocuvarskiList | models.Journal | models.JournalSheet | models.JournalEntry | userVersion | models.Duty](top ledger.Version, zapis T, err error) (ledger.Version, bool, error) {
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
