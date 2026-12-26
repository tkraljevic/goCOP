package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// okolinaIspravka je okolina registara s izmišljenim prijepisom dnevnika
// COP-a sektora P i servisom dnevnika
type okolinaIspravka struct {
	*okolinaRegistara
	dnevnici *service.JournalService
	repo     *repository.JournalRepository
	prijepis *models.Journal
	zapisi   []*models.JournalEntry
}

func novaOkolinaIspravka(t *testing.T) *okolinaIspravka {
	t.Helper()
	o := &okolinaIspravka{okolinaRegistara: novaOkolinaRegistara(t)}
	o.repo = repository.NewJournalRepository(o.baza, o.knjiga)
	o.dnevnici = service.NewJournalService(o.repo, repository.NewStationRepository(o.baza, o.knjiga),
		repository.NewReadingRepository(o.baza, o.knjiga))
	o.prijepis = o.dnevnik(t, "Dnevnik COP-a P, prijepis 2011.", true, false)
	dan := time.Date(2011, 1, 15, 0, 0, 0, 0, models.Zagreb)
	kad := dan.Add(7*time.Hour + 15*time.Minute)
	for _, e := range []models.JournalEntry{
		{Kind: models.EntryKindNote, Text: "vodostaj Ravnica 55l, sutra opet Ravnica 55l"},
		{Kind: models.EntryKindNote, Text: "vodostaj Brdo 3l2", HappenedAt: &kad, ReportedBy: "Sa porte"},
		{Kind: models.EntryKindNote, Text: "obišao nasip obišao nasip"},
		{Kind: models.EntryKindNote, Text: "x"},
	} {
		e.JournalID, e.Date = o.prijepis.ID, dan
		if err := o.repo.SaveEntry(context.Background(), &e); err != nil {
			t.Fatal(err)
		}
		o.zapisi = append(o.zapisi, &e)
	}
	return o
}

// dnevnik upisuje izmišljeni dnevnik COP-a sektora P
func (o *okolinaIspravka) dnevnik(t *testing.T, naslov string, prijepis, ovjeren bool) *models.Journal {
	t.Helper()
	pocetak := time.Date(2011, 1, 1, 0, 0, 0, 0, models.Zagreb)
	j := &models.Journal{Kind: models.JournalKindDefense, CentarSektor: "P", Title: naslov, Year: 2011,
		Reconstruction: prijepis, StartedAt: &pocetak}
	if ovjeren {
		j.ZakljucenoAt = &pocetak
	}
	if err := o.repo.SaveJournal(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	return j
}

// servis je servis s alatima za upis nad dnevnicima okoline; ispravak može
// biti podmetnut
func (o *okolinaIspravka) servis(t *testing.T, dnevnici IspravakDnevnika) *Servis {
	t.Helper()
	if dnevnici == nil {
		dnevnici = o.dnevnici
	}
	s, err := Novi(Postavke{Moduli: o.moduli, Zapis: NoviZapisPoziva(o.baza), Alati: AlatiUpisa(IzvoriUpisa{Letve: o.letve,
		Vode: o.vode, Uredjivanje: o.letve, VodaLetve: o.vode, Dnevnici: dnevnici, Ustroj: o.ustroj})})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// zapisIzBaze je zapis kako je sad u bazi
func (o *okolinaIspravka) zapisIzBaze(t *testing.T, i int) *models.JournalEntry {
	t.Helper()
	e, err := o.repo.GetEntry(context.Background(), o.zapisi[i].ID)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// pozoviIspravak zove correct_journal_entries kao /mcp
func pozoviIspravak[T any](t *testing.T, s *Servis, k Korisnik, ulaz string) (T, error) {
	t.Helper()
	var out T
	rez, err := s.Pozovi(context.Background(), k, "correct_journal_entries", json.RawMessage(ulaz), IzvorMCP)
	if err != nil {
		return out, err
	}
	b, err := json.Marshal(rez)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out, nil
}

// ispravci slaže ulaz s dnevnikom i ispravcima {entry, field, old, new}
func ispravci(dnevnik string, redovi ...[4]string) string {
	dijelovi := make([]string, 0, len(redovi))
	for _, r := range redovi {
		dijelovi = append(dijelovi, fmt.Sprintf(`{"entry":%q,"field":%q,"old":%q,"new":%q}`, r[0], r[1], r[2], r[3]))
	}
	return fmt.Sprintf(`{"journal":%q,"corrections":[%s]}`, dnevnik, strings.Join(dijelovi, ","))
}

func TestCorrectJournalEntries(t *testing.T) {
	o := novaOkolinaIspravka(t)
	s := o.servis(t, nil)
	k := upisniKorisnik(korisnik("admin", true))
	ulaz := ispravci(o.prijepis.ID,
		[4]string{"2", "text", "3l2", "312"},
		[4]string{"br. 2", "reported_by", "Sa porte", "S porte"},
		[4]string{"2", "time", "07:15", "07:00"},
		[4]string{"2", "kind", models.EntryKindNote, models.EntryKindReport},
		[4]string{o.zapisi[1].ID, "area", "", "92"},
		[4]string{"3", "text", "obišao nasip ", ""},
		[4]string{"1", "text", "55l", "551"},
		[4]string{"1", "reported_by", "netko", "drugi"},
		[4]string{"4", "text", "x", ""},
		[4]string{"99", "text", "a", "b"},
		[4]string{"4", "area", "", "7"},
	)
	p, err := pozoviIspravak[PrijedlogIspravkaJa](t, s, k, ulaz)
	if err != nil {
		t.Fatal(err)
	}
	if p.Proposal == "" || len(p.WillApply) != 6 || len(p.Skipped) != 5 || p.Journal != "Dnevnik COP-a P, prijepis 2011." {
		t.Fatalf("prijedlog %+v", p)
	}
	razlozi := map[string]bool{}
	for _, r := range p.Skipped {
		razlozi[r.Reason] = true
	}
	for _, r := range []string{"ulomak se u tekstu pojavljuje 2 puta; pošalji dulji ulomak", "staro se ne slaže sa sadašnjim",
		"tekst zapisa ostao bi prazan", "zapisa nema u ovom dnevniku", "branjeno područje 7 nije u sektoru ovog centra"} {
		if !razlozi[r] {
			t.Errorf("nema razloga %q: %v", r, razlozi)
		}
	}
	if w := p.WillApply[0]; w.Entry != 2 || w.Date != "2011-01-15" || w.Old != "3l2" || w.New != "312" {
		t.Errorf("prvi ispravak %+v", w)
	}
	if !strings.Contains(p.Note, "Ispravilo bi se 6 polja u 2 zapisa, a 5 se preskače") {
		t.Errorf("napomena %q", p.Note)
	}
	if e := o.zapisIzBaze(t, 1); e.Text != "vodostaj Brdo 3l2" {
		t.Fatalf("prijedlog je upisao: %q", e.Text)
	}

	u, err := pozoviIspravak[UpisIspravkaJa](t, s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(u.Applied) != 6 || len(u.Skipped) != 5 || !strings.Contains(u.Note, "povijesti izmjena") {
		t.Errorf("upis %+v", u)
	}
	e := o.zapisIzBaze(t, 1)
	if e.Text != "vodostaj Brdo 312" || e.ReportedBy != "S porte" || e.Kind != models.EntryKindReport ||
		e.HappenedAt.In(models.Zagreb).Format("2006-01-02 15:04") != "2011-01-15 07:00" || e.Podrucje == nil || *e.Podrucje != 92 {
		t.Errorf("ispravljen zapis %+v", e)
	}
	if e := o.zapisIzBaze(t, 2); e.Text != "obišao nasip" {
		t.Errorf("obrisan ulomak: %q", e.Text)
	}
	var trag string
	if err := o.baza.QueryRow(`SELECT ulaz FROM pomocnik_pozivi ORDER BY id DESC LIMIT 1`).Scan(&trag); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(trag, `correct_journal_entries Dnevnik COP-a P, prijepis 2011.: br. 2 text "3l2" → "312";`) ||
		!strings.HasSuffix(trag, "preskočeno 5") {
		t.Errorf("trag %q", trag)
	}

	// isti poziv ponovno: staro se više ne slaže, ništa se ne upisuje
	isto, err := pozoviIspravak[PrijedlogIspravkaJa](t, s, k, ulaz)
	if err != nil || isto.Proposal != "" || len(isto.WillApply) != 0 || !strings.Contains(isto.Note, "Ništa nije upisano") {
		t.Errorf("ponovni poziv %+v, %v", isto, err)
	}
}

func TestCorrectJournalEntriesOdbijenice(t *testing.T) {
	o := novaOkolinaIspravka(t)
	s := o.servis(t, nil)
	admin := upisniKorisnik(korisnik("admin", true))
	zivi := o.dnevnik(t, "Dnevnik COP-a P, 2026.", false, false)
	ovjeren := o.dnevnik(t, "Dnevnik COP-a P, prijepis 2010.", true, true)
	usluge := &models.Journal{Kind: models.JournalKindDefense, AreaID: 92, Title: "Dnevnik usluge", Reconstruction: true}
	if err := o.repo.SaveJournal(context.Background(), usluge); err != nil {
		t.Fatal(err)
	}
	jedan := [4]string{"1", "text", "55l", "551"}
	mnogo := make([][4]string, NajviseIspravaka+1)
	for i := range mnogo {
		mnogo[i] = jedan
	}
	for _, slucaj := range []struct {
		k            Korisnik
		ulaz, poruka string
	}{
		{admin, ispravci(zivi.ID, jedan), "nije prijepis iz uveza"},
		{admin, ispravci(ovjeren.ID, jedan), "ovjeren"},
		{admin, ispravci(usluge.ID, jedan), "Dnevnika COP-a"},
		{admin, ispravci("nema-ga", jedan), "Dnevnika COP-a"},
		{upisniKorisnik(korisnik("preglednik", false, preglednikSektora())), ispravci(o.prijepis.ID, jedan), "modul Dokumenti"},
		{upisniKorisnik(korisnik("dezurni", false, models.Duty{ID: uuid.New(), Title: "Dežurni", Role: models.RoleOperator,
			ScopeType: models.ScopeSector, SectorID: tekstPtr("Q"), IsActive: true, IsPrimary: true})),
			ispravci(o.prijepis.ID, jedan), "nema pravo ispravljati"},
		{admin, ispravci(o.prijepis.ID), "od 1 do 50"},
		{admin, ispravci(o.prijepis.ID, mnogo...), "poslano je 51"},
		{admin, ispravci(o.prijepis.ID, [4]string{"1", "date", "2011-01-15", "2011-01-16"}), "Dan zapisa se ne mijenja"},
		{admin, ispravci(o.prijepis.ID, [4]string{"1", "text", "", "a"}), "ulomak teksta"},
		{admin, ispravci(o.prijepis.ID, [4]string{"1", "text", strings.Repeat("a", 4001), "a"}), "najviše 4000"},
		{admin, `{"journal":"` + o.prijepis.ID + `","corrections":[{"entry":"1","field":"text","old":"55l"}]}`, "nema entry, old i new"},
		{admin, `{"journal":"x","corrections":"1"}`, "nije ispravan"},
		{admin, `{"proposal":"p-nepoznat","confirm":true}`, "ne vrijedi"},
	} {
		if _, err := pozoviIspravak[PrijedlogIspravkaJa](t, s, slucaj.k, slucaj.ulaz); err == nil || !strings.Contains(err.Error(), slucaj.poruka) {
			t.Errorf("%.70s: %v", slucaj.ulaz, err)
		}
	}
	// pogrešna vrsta i sat nisu greška poziva, nego preskočen ispravak
	p, err := pozoviIspravak[PrijedlogIspravkaJa](t, s, admin, ispravci(o.prijepis.ID,
		[4]string{"2", "kind", models.EntryKindNote, "RAD"}, [4]string{"2", "time", "07:15", "7 sati"},
		[4]string{"2", "time", "07:15", "07:15"}, [4]string{"2", "text", "Brdo", "Brdo"}))
	if err != nil || len(p.Skipped) != 4 || !strings.Contains(p.Skipped[0].Reason, "nije dopuštena") ||
		p.Skipped[1].Reason != "sat nije u obliku HH:MM" || p.Skipped[1].Current != "07:15" || p.Skipped[3].Reason != "novo je isto kao sadašnje" {
		t.Errorf("preskočeni %+v, %v", p, err)
	}
}

// pukniNaZapisu: ispravak drugog zapisa pukne, a čitanje dnevnika može
type pukniNaZapisu struct {
	IspravakDnevnika
	ispravljeno int
	citanjePuc  bool
}

func (p *pukniNaZapisu) IspraviPrijepis(ctx context.Context, u *models.User, perms *models.UserPermissions, o models.Opseg,
	j *models.Journal, id string, e models.JournalEntry) error {
	if p.ispravljeno == 1 {
		return errors.New("baza je zaključana")
	}
	p.ispravljeno++
	return p.IspravakDnevnika.IspraviPrijepis(ctx, u, perms, o, j, id, e)
}

func (p *pukniNaZapisu) EntriesForJournal(ctx context.Context, id string) ([]models.JournalEntry, error) {
	if p.citanjePuc {
		return nil, errors.New("baza je zaključana")
	}
	return p.IspravakDnevnika.EntriesForJournal(ctx, id)
}

func TestCorrectJournalEntriesNapola(t *testing.T) {
	o := novaOkolinaIspravka(t)
	puc := &pukniNaZapisu{IspravakDnevnika: o.dnevnici}
	s := o.servis(t, puc)
	k := upisniKorisnik(korisnik("admin", true))
	ulaz := ispravci(o.prijepis.ID, [4]string{"2", "text", "3l2", "312"}, [4]string{"3", "text", "obišao nasip ", ""})
	p, err := pozoviIspravak[PrijedlogIspravkaJa](t, s, k, ulaz)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pozoviIspravak[UpisIspravkaJa](t, s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`); err == nil ||
		!strings.Contains(err.Error(), "Zapis br. 3 nije ispravljen") || !strings.Contains(err.Error(), "ispravljeno je 1") {
		t.Errorf("napola: %v", err)
	}
	var trag string
	if err := o.baza.QueryRow(`SELECT ulaz FROM pomocnik_pozivi ORDER BY id DESC LIMIT 1`).Scan(&trag); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(trag, `br. 2 text "3l2" → "312"`) || strings.Contains(trag, "br. 3") {
		t.Errorf("trag napola upisanog %q", trag)
	}

	// čitanje zapisa pukne: ni prijedloga ni upisa
	p, err = pozoviIspravak[PrijedlogIspravkaJa](t, s, k, ispravci(o.prijepis.ID, [4]string{"3", "text", "obišao nasip ", ""}))
	if err != nil {
		t.Fatal(err)
	}
	puc.citanjePuc = true
	if _, err := pozoviIspravak[UpisIspravkaJa](t, s, k, `{"proposal":"`+p.Proposal+`","confirm":true}`); err == nil {
		t.Error("upis bez čitanja zapisa")
	}
	if _, err := pozoviIspravak[PrijedlogIspravkaJa](t, s, k, ispravci(o.prijepis.ID, [4]string{"3", "text", "a", "b"})); err == nil {
		t.Error("prijedlog bez čitanja zapisa")
	}
	var nista *UpisIspravkaJa
	if nista.Trag() != "" {
		t.Error("prazan upis ima trag")
	}
}

// Prazno novo briše sat i područje, kao prazno polje u obrascu
func TestIspravakBriseSatIPodrucje(t *testing.T) {
	kad := time.Date(2011, 1, 15, 7, 15, 0, 0, models.Zagreb)
	bp := 92
	e := &models.JournalEntry{Date: kad, HappenedAt: &kad, Podrucje: &bp}
	if err := postaviSat(e, ""); err != nil || e.HappenedAt != nil {
		t.Errorf("sat: %v %v", e.HappenedAt, err)
	}
	p := &prijepis{o: models.Opseg{Podrucja: []int{92}}}
	if err := p.postaviPodrucje(e, ""); err != nil || e.Podrucje != nil {
		t.Errorf("područje: %v %v", e.Podrucje, err)
	}
	if err := p.postaviPodrucje(e, "devedeset"); err == nil {
		t.Error("područje riječima")
	}
}

// Bilješka potvrde: kad nije ispravljeno ništa, kaže to izravno
func TestBiljeskaIspravka(t *testing.T) {
	for _, s := range []struct {
		ispravljeno, preskoceno int
		treba                   string
	}{
		{0, 3, "Ništa nije ispravljeno u dnevniku D: nijedan ispravak nije prošao provjeru, razlozi su u skipped."},
		{2, 0, "Ispravljeno je 2 polja u dnevniku D; prijašnje čitanje ostaje u povijesti izmjena."},
		{1, 1, "Ispravljeno je 1 polje u dnevniku D; prijašnje čitanje ostaje u povijesti izmjena. 1 se preskače; razlozi su u skipped."},
	} {
		if got := biljeskaIspravka("D", s.ispravljeno, s.preskoceno); got != s.treba {
			t.Errorf("%d/%d: %q", s.ispravljeno, s.preskoceno, got)
		}
	}
}
