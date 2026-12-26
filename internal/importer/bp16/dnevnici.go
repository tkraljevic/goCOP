package bp16

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gocop/internal/db"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// postojeciDnevnik je ono što goCOP već ima u jednom dnevniku. Uvoz to ne
// mijenja: upis ispravljen ili storniran u goCOP-u ostaje kakav jest.
type postojeciDnevnik struct {
	dnevnik   *models.Journal // nil kad ga još nema
	listovi   map[string]bool
	potvrdeni map[string]int // broj lista koji su potvrdili i izvođač i nadzor
	upisi     map[string]models.JournalEntry
	brojLista int // najveći zauzeti broj lista
	brojUpisa int // najveći zauzeti broj upisa
}

// citajDnevnik čita dnevnik s brojevima i oznakama listova i upisa, i
// zadane upise koji su preneseni u drugi dnevnik: kad se u BP16 ispravi
// godina zapisa, on ostaje ondje gdje je upisan
func citajDnevnik(ctx context.Context, repo *repository.JournalRepository, id string, zapisi []string) (postojeciDnevnik, error) {
	p := postojeciDnevnik{listovi: map[string]bool{}, potvrdeni: map[string]int{}, upisi: map[string]models.JournalEntry{}}
	var err error
	if p.dnevnik, err = repo.GetJournal(ctx, id); err != nil {
		return p, fmt.Errorf("čitanje dnevnika: %w", err)
	}
	listovi, err := repo.ListSheets(ctx, id)
	if err != nil {
		return p, fmt.Errorf("čitanje listova dnevnika: %w", err)
	}
	for _, l := range listovi {
		p.listovi[l.ID], p.brojLista = true, max(p.brojLista, l.Number)
		if l.IsConfirmed() {
			p.potvrdeni[l.ID] = l.Number
		}
	}
	upisi, err := repo.EntriesForJournal(ctx, id)
	if err != nil {
		return p, fmt.Errorf("čitanje upisa dnevnika: %w", err)
	}
	for _, u := range upisi {
		p.upisi[u.ID], p.brojUpisa = u, max(p.brojUpisa, u.Number)
	}
	return p, p.dodajIzDrugih(ctx, repo, zapisi)
}

// dodajIzDrugih dodaje upise koji su preneseni u drugi dnevnik
func (p postojeciDnevnik) dodajIzDrugih(ctx context.Context, repo *repository.JournalRepository, zapisi []string) error {
	for _, id := range zapisi {
		if _, ovdje := p.upisi[id]; ovdje {
			continue
		}
		e, err := repo.GetEntry(ctx, id)
		if err != nil {
			return fmt.Errorf("čitanje upisa dnevnika: %w", err)
		}
		if e != nil {
			p.upisi[id] = *e
		}
	}
	return nil
}

// uvozDnevnika dopisuje u jedan dnevnik (program i godina) listove i upise
// kojih u njemu nema. Novi list i upis dobivaju broj iza zadnjeg zauzetog,
// pa se brojevi ne ponavljaju ni kad datoteka nosi samo dio godine.
type uvozDnevnika struct {
	ctx      context.Context
	deps     JournalDeps
	rep      *JournalReport
	lokacije *lokacijeRadova
	dnevnik  models.Journal
	postoji  postojeciDnevnik
	list     *models.JournalSheet // list na koji ide sljedeći upis
	obrisan  bool                 // dnevnik je u goCOP-u obrisan
}

// noviUvozDnevnika čita što dnevnik j već ima. Dnevnik obrisan u goCOP-u
// izvješće navodi, a uvoz ga ne vraća.
func noviUvozDnevnika(l *lokacijeRadova, j models.Journal, zbirka string, zapisi []evRow) (*uvozDnevnika, error) {
	ctx, deps, rep := l.ctx, l.deps, l.rep
	u := &uvozDnevnika{ctx: ctx, deps: deps, rep: rep, lokacije: l, dnevnik: j}
	oznake := make([]string, 0, len(zapisi))
	for _, r := range zapisi {
		oznake = append(oznake, oznakaUpisa(zbirka, r.ID))
	}
	var err error
	if u.obrisan, err = obrisanoUKnjizi(ctx, deps.Knjiga, repository.EntityJournals, j.ID); err != nil {
		return u, err
	}
	if u.obrisan {
		rep.Obrisano = append(rep.Obrisano, "dnevnik "+j.Title)
		return u, nil
	}
	u.postoji, err = citajDnevnik(ctx, deps.Journals, j.ID, oznake)
	return u, err
}

// razdobljeNovih je prvi i zadnji dan zapisa kojih u dnevniku još nema;
// zapisi idu po danu
func (u *uvozDnevnika) razdobljeNovih(zbirka string, zapisi []evRow) (od, do time.Time, ima bool) {
	for _, r := range zapisi {
		if _, postoji := u.postoji.upisi[oznakaUpisa(zbirka, r.ID)]; postoji {
			continue
		}
		do = danEvidencije(r.Datum)
		if !ima {
			od, ima = do, true
		}
	}
	return od, do, ima
}

// spremiZaglavlje upisuje nov dnevnik, ako u njega ima što doći. Postojećem
// samo produlji razdoblje kad novi upisi izlaze iz njega, a ostalo na
// naslovnici ne dira.
func (u *uvozDnevnika) spremiZaglavlje(od, do time.Time, imaNovih bool) error {
	j := u.postoji.dnevnik
	if j == nil && !imaNovih {
		return nil
	}
	if j == nil {
		u.rep.Journals++
		u.dnevnik.StartedAt, u.dnevnik.EndedAt = &od, &do
		return u.spremi(func() error { return u.deps.Journals.SaveJournal(u.ctx, &u.dnevnik) })
	}
	u.rep.PostojiDnevnika++
	if !imaNovih || !produljiRazdoblje(j, od, do) {
		return nil
	}
	return u.spremi(func() error { return u.deps.Journals.SaveJournal(u.ctx, j) })
}

// produljiRazdoblje proširi razdoblje dnevnika da obuhvati dane od i do i
// javlja je li ga promijenilo
func produljiRazdoblje(j *models.Journal, od, do time.Time) bool {
	ranije := j.StartedAt == nil || od.Before(*j.StartedAt)
	if ranije {
		j.StartedAt = &od
	}
	kasnije := j.EndedAt == nil || do.After(*j.EndedAt)
	if kasnije {
		j.EndedAt = &do
	}
	return ranije || kasnije
}

// spremi izvodi upis, a u pregledu ne radi ništa
func (u *uvozDnevnika) spremi(upis func() error) error {
	if u.deps.DryRun {
		return nil
	}
	return upis()
}

// otvoriList bira list za sljedeće upise. Novi se upisuje tek s prvim novim
// upisom (osigurajList).
func (u *uvozDnevnika) otvoriList(sh *models.JournalSheet) {
	u.list = sh
	if u.postoji.listovi[sh.ID] {
		u.rep.PostojiListova++
	}
}

// osigurajList upisuje otvoreni list i na njemu napomenu o rekonstrukciji,
// kad ih u dnevniku nema
func (u *uvozDnevnika) osigurajList() error {
	sh := u.list
	if !u.postoji.listovi[sh.ID] {
		u.postoji.listovi[sh.ID] = true
		u.postoji.brojLista++
		sh.Number = u.postoji.brojLista
		u.rep.Sheets++
		if err := u.spremi(func() error { return u.deps.Journals.SaveSheet(u.ctx, sh) }); err != nil {
			return err
		}
	}
	napomena := models.JournalEntry{
		ID: db.StableID("bp16-note", sh.ID).String(), Kind: models.EntryKindNote, Side: models.EntrySideSupervisor,
		Text: ReconstructionNote, UserName: "goCOP — uvoz iz evidencije", CreatedAt: sh.Date.Add(6 * time.Hour).UTC(),
	}
	if _, postoji := u.postoji.upisi[napomena.ID]; postoji {
		return nil
	}
	u.rep.Notes++
	return u.spremiUpis(&napomena)
}

// preskoci javlja da zapis evidencije ne treba upisati: već je u dnevniku ili
// bi išao na potvrđen list
func (u *uvozDnevnika) preskoci(id string, r evRow, upisivac string) (bool, error) {
	postoji, err := u.vecPostoji(id, r, upisivac)
	return postoji || err != nil || u.naPotvrdenList(r), err
}

// vecPostoji javlja je li upis evidencije već u dnevniku, broji ga i zapiše
// po čemu se razlikuje od evidencije
func (u *uvozDnevnika) vecPostoji(id string, r evRow, upisivac string) (bool, error) {
	e, postoji := u.postoji.upisi[id]
	if !postoji {
		return false, nil
	}
	u.rep.PostojiUpisa++
	razlika, err := u.razlikeUpisa(r, upisivac, e)
	if razlika != "" {
		u.rep.Razlike = append(u.rep.Razlike, fmt.Sprintf("%s, upis %d (u BP16 zapis %d od %s): %s", u.dnevnik.Title, e.Number, r.ID, r.Datum, razlika))
	}
	return true, err
}

// potvrdenList je list s potvrdom izvođača i nadzora i zapisi evidencije koji
// zato na njega nisu dodani
type potvrdenList struct {
	list, opis string
	zapisi     []string
}

// naPotvrdenList javlja da bi zapis išao na list koji su potvrdile obje
// strane. Takav se list više ne mijenja, pa se zapis ne upisuje, nego
// nabroji.
func (u *uvozDnevnika) naPotvrdenList(r evRow) bool {
	broj, potvrden := u.postoji.potvrdeni[u.list.ID]
	if !potvrden {
		return false
	}
	p := u.rep.potvrdeni
	if len(p) == 0 || p[len(p)-1].list != u.list.ID { // zapisi istog lista idu jedan za drugim
		p = append(p, potvrdenList{list: u.list.ID, opis: fmt.Sprintf("%s, %s, list %d", u.dnevnik.Title, u.list.Date.In(models.Zagreb).Format("2. 1. 2006."), broj)})
	}
	zadnji := &p[len(p)-1]
	zadnji.zapisi = append(zadnji.zapisi, strconv.Itoa(r.ID))
	u.rep.potvrdeni = p
	return true
}

// naPotvrdenima je koliko zapisa nije dodano jer im je list potvrđen
func (r JournalReport) naPotvrdenima() int {
	n := 0
	for _, p := range r.potvrdeni {
		n += len(p.zapisi)
	}
	return n
}

// PotvrdeniListovi nabraja potvrđene listove s brojem upisa koji na njih nisu
// dodani i oznakama tih zapisa u BP16
func (r JournalReport) PotvrdeniListovi() []string {
	out := make([]string, 0, len(r.potvrdeni))
	for _, p := range r.potvrdeni {
		out = append(out, fmt.Sprintf("%s: %d (u BP16 zapis %s)", p.opis, len(p.zapisi), strings.Join(p.zapisi, ", ")))
	}
	return out
}

// dodaj upisuje nov upis na otvoreni list
func (u *uvozDnevnika) dodaj(e *models.JournalEntry) error {
	if err := u.osigurajList(); err != nil {
		return err
	}
	u.rep.Entries++
	return u.spremiUpis(e)
}

// spremiUpis daje upisu list i sljedeći broj u dnevniku, pa ga upisuje
func (u *uvozDnevnika) spremiUpis(e *models.JournalEntry) error {
	u.postoji.upisi[e.ID] = *e
	u.postoji.brojUpisa++
	e.JournalID, e.SheetID, e.Number, e.Date = u.dnevnik.ID, u.list.ID, u.postoji.brojUpisa, u.list.Date
	return u.spremi(func() error { return u.deps.Journals.SaveEntry(u.ctx, e) })
}

// opisPostojeceg je dio sažetka o onome što je goCOP već imao ili što je u
// njemu obrisano; prazan kad nije imao ništa
func (r JournalReport) opisPostojeceg() string {
	s := akoIma(tekstObrisano, len(r.Obrisano))
	if r.PostojiDnevnika > 0 {
		s += fmt.Sprintf("; već postoji i ostaje kakvo jest: %d dnevnika, %d listova, %d upisa",
			r.PostojiDnevnika, r.PostojiListova, r.PostojiUpisa)
	}
	return s + akoIma(tekstRazlika, len(r.Razlike)) + akoIma(", upisa koji nisu dodani jer je list potvrđen %d", r.naPotvrdenima())
}
