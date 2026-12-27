package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gocop/internal/models"
)

// Alat correct_journal_entries (Odluke (9. 12. 2026.)): ispravak krivo
// pročitanih zapisa u prijepisu dnevnika COP-a iz uveza, kroz isti servis
// kao gumb „Ispravi” na stranici dnevnika. Samo prijepis: u živom dnevniku
// zapis je dokument i ne prepravlja se. Dan zapisa se ne mijenja, a zapis
// koji u prijepisu nedostaje nije za ovaj alat. Ispravak se upisuje samo kad
// se staro točno slaže sa sadašnjim, pa se ne gazi tuđa izmjena, a ponovni
// poziv ništa ne udvostruči. Prijašnje čitanje ostaje u knjizi verzija.

// IspravakDnevnika je ispravak prijepisa kao u obrascu
// (service.JournalService)
type IspravakDnevnika interface {
	GetJournal(ctx context.Context, id string) (*models.Journal, error)
	EntriesForJournal(ctx context.Context, journalID string) ([]models.JournalEntry, error)
	PiseUDnevnik(perms *models.UserPermissions, o models.Opseg, j *models.Journal) bool
	AllowedKinds(u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal) []string
	IspraviPrijepis(ctx context.Context, u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal,
		id string, ispravak models.JournalEntry) error
}

// NajviseIspravaka je granica ispravaka u jednom pozivu
const NajviseIspravaka = 50

// Polja zapisa koja ispravlja obrazac „Ispravi”
const (
	poljeSat   = "time"
	poljeVrsta = "kind"
	poljeBP    = "area"
	poljeJavio = "reported_by"
	poljeTekst = "text"
)

// ispravakZapisa je jedan ispravak iz ulaza
type ispravakZapisa struct {
	Entry string  `json:"entry"`
	Field string  `json:"field"`
	Old   *string `json:"old"`
	New   *string `json:"new"`
}

// ulazIspravka je ulaz alata correct_journal_entries
type ulazIspravka struct {
	Journal     string           `json:"journal"`
	Corrections []ispravakZapisa `json:"corrections"`
	PotvrdaUpisa
}

// IspravakZapisaJa je jedan ispravak u odgovoru
type IspravakZapisaJa struct {
	Entry   int    `json:"entry"`
	Date    string `json:"date"`
	Field   string `json:"field"`
	Old     string `json:"old"`
	New     string `json:"new"`
	Current string `json:"current,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// PrijedlogIspravkaJa je prijedlog ispravaka; ništa još nije upisano
type PrijedlogIspravkaJa struct {
	Proposal  string             `json:"proposal,omitempty"`
	ExpiresAt *time.Time         `json:"expires_at,omitempty"`
	Journal   string             `json:"journal"`
	WillApply []IspravakZapisaJa `json:"will_apply"`
	Skipped   []IspravakZapisaJa `json:"skipped,omitempty"`
	Note      string             `json:"note"`
}

// UpisIspravkaJa je izvršen ispravak
type UpisIspravkaJa struct {
	Journal string             `json:"journal"`
	Applied []IspravakZapisaJa `json:"applied"`
	Skipped []IspravakZapisaJa `json:"skipped,omitempty"`
	Note    string             `json:"note"`
}

// Trag je ono što ide u zapis poziva: svaki upisani ispravak „staro →
// novo”; prazno kad ništa nije upisano
func (u *UpisIspravkaJa) Trag() string {
	if u == nil || len(u.Applied) == 0 {
		return ""
	}
	dijelovi := make([]string, 0, len(u.Applied))
	for _, p := range u.Applied {
		dijelovi = append(dijelovi, fmt.Sprintf("br. %d %s %q → %q", p.Entry, p.Field, p.Old, p.New))
	}
	return fmt.Sprintf("correct_journal_entries %s: %s; preskočeno %d", u.Journal, strings.Join(dijelovi, "; "), len(u.Skipped))
}

// ispravciZaUpis je ono što prijedlog pamti do potvrde
type ispravciZaUpis struct {
	JournalID string
	Ispravci  []ispravakZapisa
}

func alatCorrectJournalEntries(iz IzvoriUpisa) Alat {
	return Alat{
		Ime: "correct_journal_entries",
		Opis: "Ispravlja krivo pročitane zapise u prijepisu dnevnika COP-a iz uveza, kao gumb Ispravi: sat, vrstu, " +
			"branjeno područje, tko je javio i tekst, najviše 50 ispravaka u pozivu. Samo prijepis, nikad živi dnevnik; dan " +
			"zapisa se ne mijenja. Staro mora točno odgovarati onome što sada piše, za tekst ulomak koji se pojavljuje " +
			"točno jednom. Prvi poziv ništa ne upisuje, nego vraća prijedlog staro → novo; tek kad korisnik potvrdi, " +
			"pozovi alat s proposal i confirm=true.",
		Modul:          models.ModuleJournals,
		Upis:           true,
		Ucinak:         UpisMijenja,
		Neidempotentan: true,
		Ulaz: json.RawMessage(`{"type":"object","properties":{` +
			`"journal":{"type":"string","description":"Identifikator dnevnika (prijepisa)."},` +
			`"corrections":{"type":"array","maxItems":50,"description":"Ispravci: zapis (redni broj ili identifikator), polje, staro i novo.",` +
			`"items":{"type":"object","properties":{"entry":{"type":"string"},` +
			`"field":{"type":"string","enum":["time","kind","area","reported_by","text"]},` +
			`"old":{"type":"string","description":"Kako sada piše; za text ulomak teksta, za time HH:MM, prazno kad polje nema vrijednost."},` +
			`"new":{"type":"string","description":"Kako treba pisati; za text zamjena ulomka, prazno briše ulomak."}},` +
			`"required":["entry","field","old","new"]}},` +
			SvojstvaPotvrde + `},"additionalProperties":false}`),
		Izvedi: func(ctx context.Context, k Korisnik, ulaz json.RawMessage) (any, error) {
			var u ulazIspravka
			if err := json.Unmarshal(ulaz, &u); err != nil {
				return nil, upitaZbog(err, "Ulaz alata correct_journal_entries nije ispravan: %v.", err)
			}
			potvrda, err := u.Potvrda()
			if err != nil {
				return nil, err
			}
			if potvrda {
				return iz.upisiIspravke(ctx, k, u.Proposal)
			}
			return iz.predloziIspravke(ctx, k, u)
		},
	}
}

// prijepis je dnevnik s dosegom, kad ga korisnik smije ispravljati
type prijepis struct {
	j      *models.Journal
	o      models.Opseg
	vrste  []string
	zapisi []models.JournalEntry
}

// prijepisZaIspravak: dnevnik postoji, prijepis je iz uveza i nije ovjeren
func prijepisZaIspravak(j *models.Journal, id string) error {
	if j == nil || j.CentarSektor == "" {
		return upita("Dnevnika COP-a %q nema. Ništa nije upisano.", id)
	}
	if !j.SmijePrepravakZapisa() {
		return upita("Dnevnik %s nije prijepis iz uveza. U živom dnevniku zapis se ne prepravlja: ispravak je novi "+
			"zapis uz stari, u programu. Ništa nije upisano.", j.DisplayTitle())
	}
	if j.Ovjeren() {
		return upita("Dnevnik %s je ovjeren i više se ne mijenja. Ništa nije upisano.", j.DisplayTitle())
	}
	return nil
}

// ucitajPrijepis čita dnevnik i provjerava ono što provjerava i obrazac:
// prijepis, nije ovjeren, korisnik u njega piše
func (iz IzvoriUpisa) ucitajPrijepis(ctx context.Context, k Korisnik, id string) (*prijepis, error) {
	j, err := iz.Dnevnici.GetJournal(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if err := prijepisZaIspravak(j, id); err != nil {
		return nil, err
	}
	sva, err := iz.Ustroj.ListAreas(ctx, "")
	if err != nil {
		return nil, err
	}
	p := &prijepis{j: j, o: models.OpsegDnevnika(*j, nil, sva)}
	if k.User == nil || !iz.Dnevnici.PiseUDnevnik(k.Perms, p.o, j) {
		return nil, upitaZbog(ErrAlatNedostupan, "Korisnik nema pravo ispravljati dnevnik %s, pa ništa nije upisano. "+
			"Reci mu to; ispravlja tko u taj dnevnik piše.", j.DisplayTitle())
	}
	p.vrste = iz.Dnevnici.AllowedKinds(k.User, k.Perms, p.o, j)
	if p.zapisi, err = iz.Dnevnici.EntriesForJournal(ctx, j.ID); err != nil {
		return nil, err
	}
	return p, nil
}

// zapis je zapis po rednom broju ili identifikatoru
func (p *prijepis) zapis(oznaka string) *models.JournalEntry {
	oznaka = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(oznaka), "br."))
	n, err := strconv.Atoi(oznaka)
	poBroju := err == nil && n > 0
	for i := range p.zapisi {
		if p.zapisi[i].ID == oznaka || (poBroju && p.zapisi[i].Number == n) {
			return &p.zapisi[i]
		}
	}
	return nil
}

// provjeriIspravke provjerava oblik ulaza prije čitanja dnevnika
func provjeriIspravke(ispravci []ispravakZapisa) error {
	if n := len(ispravci); n == 0 || n > NajviseIspravaka {
		return upita("Pošalji od 1 do %d ispravaka u jednom pozivu; poslano je %d. Ništa nije upisano. Više ispravaka "+
			"podijeli u nekoliko poziva.", NajviseIspravaka, n)
	}
	for i, isp := range ispravci {
		if err := provjeriIspravak(i+1, isp); err != nil {
			return err
		}
	}
	return nil
}

// provjeriIspravak provjerava oblik jednog ispravka
func provjeriIspravak(i int, isp ispravakZapisa) error {
	if isp.Old == nil || isp.New == nil || strings.TrimSpace(isp.Entry) == "" {
		return upita("Ispravak %d nema entry, old i new. Ništa nije upisano.", i)
	}
	if !slices.Contains([]string{poljeSat, poljeVrsta, poljeBP, poljeJavio, poljeTekst}, isp.Field) {
		return upita("Ispravak %d: polje %q ne postoji; polja su time, kind, area, reported_by i text. Dan zapisa "+
			"se ne mijenja. Ništa nije upisano.", i, isp.Field)
	}
	if isp.Field == poljeTekst && *isp.Old == "" {
		return upita("Ispravak %d: za text staro je ulomak teksta i ne smije biti prazno. Ništa nije upisano.", i)
	}
	if utf8.RuneCountInString(*isp.Old) > najviseZnakovaTeksta || utf8.RuneCountInString(*isp.New) > najviseZnakovaTeksta {
		return upita("Ispravak %d: staro i novo imaju najviše %d znakova.", i, najviseZnakovaTeksta)
	}
	return nil
}

// najviseZnakovaTeksta je granica starog i novog u jednom ispravku
const najviseZnakovaTeksta = 4000

// razvrstajIspravke primjenjuje ispravke redom na kopije zapisa: vraća
// zapise koji se mijenjaju, ispravke koji se upisuju i one preskočene
func (p *prijepis) razvrstajIspravke(ispravci []ispravakZapisa) (izmjene map[string]*models.JournalEntry, upis, preskok []IspravakZapisaJa) {
	izmjene = map[string]*models.JournalEntry{}
	for _, isp := range ispravci {
		red := IspravakZapisaJa{Field: isp.Field, Old: *isp.Old, New: *isp.New}
		izvorni := p.zapis(isp.Entry)
		if izvorni == nil {
			red.Reason = "zapisa nema u ovom dnevniku"
			preskok = append(preskok, red)
			continue
		}
		red.Entry, red.Date = izvorni.Number, izvorni.Date.In(models.Zagreb).Format(time.DateOnly)
		e := izmjene[izvorni.ID]
		if e == nil {
			kopija := *izvorni
			e = &kopija
		}
		if razlog, sada := p.primijeni(e, isp); razlog != "" {
			red.Reason, red.Current = razlog, sada
			preskok = append(preskok, red)
			continue
		}
		izmjene[izvorni.ID] = e
		upis = append(upis, red)
	}
	return izmjene, upis, preskok
}

// primijeni ispravlja polje zapisa e; uz razlog vraća što sada piše kad se
// ispravak preskače
func (p *prijepis) primijeni(e *models.JournalEntry, isp ispravakZapisa) (razlog, sada string) {
	staro, novo := *isp.Old, *isp.New
	if isp.Field == poljeTekst {
		return primijeniTekst(e, staro, novo)
	}
	sada = vrijednostPolja(e, isp.Field)
	if strings.TrimSpace(staro) != sada {
		return "staro se ne slaže sa sadašnjim", sada
	}
	if strings.TrimSpace(novo) == sada {
		return "novo je isto kao sadašnje", sada
	}
	if err := p.postaviPolje(e, isp.Field, strings.TrimSpace(novo)); err != nil {
		return err.Error(), sada
	}
	return "", ""
}

// primijeniTekst zamjenjuje ulomak koji se pojavljuje točno jednom
func primijeniTekst(e *models.JournalEntry, staro, novo string) (razlog, sada string) {
	switch n := strings.Count(e.Text, staro); {
	case n == 0:
		return "ulomka nema u sadašnjem tekstu", ""
	case n > 1:
		return fmt.Sprintf("ulomak se u tekstu pojavljuje %d puta; pošalji dulji ulomak", n), ""
	case staro == novo:
		return "novo je isto kao sadašnje", ""
	}
	tekst := strings.Replace(e.Text, staro, novo, 1)
	if strings.TrimSpace(tekst) == "" {
		return "tekst zapisa ostao bi prazan", ""
	}
	e.Text = tekst
	return "", ""
}

// vrijednostPolja je polje zapisa kako se piše u ispravku
func vrijednostPolja(e *models.JournalEntry, polje string) string {
	switch polje {
	case poljeSat:
		if e.HappenedAt == nil {
			return ""
		}
		return e.HappenedAt.In(models.Zagreb).Format("15:04")
	case poljeVrsta:
		return e.Kind
	case poljeBP:
		if e.Podrucje == nil || *e.Podrucje <= 0 {
			return ""
		}
		return strconv.Itoa(*e.Podrucje)
	}
	return strings.TrimSpace(e.ReportedBy)
}

// postaviPolje upisuje novu vrijednost istim pravilima kao obrazac
func (p *prijepis) postaviPolje(e *models.JournalEntry, polje, novo string) error {
	switch polje {
	case poljeSat:
		return postaviSat(e, novo)
	case poljeVrsta:
		if !slices.Contains(p.vrste, novo) {
			return fmt.Errorf("vrsta %q nije dopuštena; dopuštene su %s", novo, strings.Join(p.vrste, ", "))
		}
		e.Kind = novo
	case poljeBP:
		return p.postaviPodrucje(e, novo)
	default:
		e.ReportedBy = novo
	}
	return nil
}

// postaviSat mijenja sat u danu zapisa; prazno briše sat, kao u obrascu
func postaviSat(e *models.JournalEntry, novo string) error {
	if novo == "" {
		e.HappenedAt = nil
		return nil
	}
	kad, err := time.ParseInLocation("2006-01-02 15:04", e.Date.In(models.Zagreb).Format(time.DateOnly)+" "+novo, models.Zagreb)
	if err != nil {
		return errors.New("sat nije u obliku HH:MM")
	}
	e.HappenedAt = &kad
	return nil
}

// postaviPodrucje: broj branjenog područja iz sektora centra; prazno je
// cijeli sektor
func (p *prijepis) postaviPodrucje(e *models.JournalEntry, novo string) error {
	if novo == "" {
		e.Podrucje = nil
		return nil
	}
	n, err := strconv.Atoi(novo)
	if err != nil || !slices.Contains(p.o.Podrucja, n) {
		return fmt.Errorf("branjeno područje %s nije u sektoru ovog centra", novo)
	}
	e.Podrucje = &n
	return nil
}

// predloziIspravke slaže prijedlog i pamti ga do potvrde
func (iz IzvoriUpisa) predloziIspravke(ctx context.Context, k Korisnik, u ulazIspravka) (*PrijedlogIspravkaJa, error) {
	if err := provjeriIspravke(u.Corrections); err != nil {
		return nil, err
	}
	p, err := iz.ucitajPrijepis(ctx, k, u.Journal)
	if err != nil {
		return nil, err
	}
	izmjene, upis, preskok := p.razvrstajIspravke(u.Corrections)
	out := &PrijedlogIspravkaJa{Journal: p.j.DisplayTitle(), WillApply: upis, Skipped: preskok}
	if len(upis) == 0 {
		out.WillApply = []IspravakZapisaJa{}
		out.Note = "Nijedan ispravak se ne bi upisao; razlozi su u skipped. Ništa nije upisano."
		return out, nil
	}
	oznaka, istjece := iz.Prijedlozi.Spremi(k, "correct_journal_entries", ispravciZaUpis{JournalID: p.j.ID, Ispravci: u.Corrections})
	out.Proposal, out.ExpiresAt = oznaka, &istjece
	out.Note = fmt.Sprintf("Ništa još nije upisano. Ispravilo bi se %d %s u %d %s", len(upis),
		models.UzBrojHR(len(upis), "polje", "polja", "polja"), len(izmjene), models.UzBrojHR(len(izmjene), "zapisu", "zapisa", "zapisa"))
	if len(preskok) > 0 {
		out.Note += fmt.Sprintf(", a %d se preskače", len(preskok))
	}
	out.Note += fmt.Sprintf(". Pokaži korisniku staro → novo i pitaj ga; tek kad potvrdi, pozovi correct_journal_entries s "+
		"proposal %q i confirm=true. Prijedlog vrijedi %d minuta.", oznaka, int(TrajanjePrijedloga.Minutes()))
	return out, nil
}

// upisiIspravke upisuje potvrđen prijedlog zapis po zapis kroz servis
// dnevnika. Dnevnik se čita iznova, pa se ono što se u međuvremenu
// promijenilo preskače.
func (iz IzvoriUpisa) upisiIspravke(ctx context.Context, k Korisnik, oznaka string) (*UpisIspravkaJa, error) {
	podaci, err := iz.Prijedlozi.Uzmi(k, "correct_journal_entries", strings.TrimSpace(oznaka))
	if err != nil {
		return nil, err
	}
	z := podaci.(ispravciZaUpis)
	p, err := iz.ucitajPrijepis(ctx, k, z.JournalID)
	if err != nil {
		return nil, err
	}
	izmjene, upis, preskok := p.razvrstajIspravke(z.Ispravci)
	out := &UpisIspravkaJa{Journal: p.j.DisplayTitle(), Applied: []IspravakZapisaJa{}, Skipped: preskok}
	upisano := map[int]bool{}
	for _, e := range p.zapisi {
		izm, ima := izmjene[e.ID]
		if !ima {
			continue
		}
		if err := iz.Dnevnici.IspraviPrijepis(ctx, k.User, k.Perms, p.o, p.j, e.ID, *izm); err != nil {
			out.Applied = ispravciZapisa(upis, upisano)
			return out, upitaZbog(err, "Zapis br. %d nije ispravljen: %v. Prije njega ispravljeno je %d polja. Reci korisniku "+
				"što je upisano, a ostalo neka provjeri.", e.Number, err, len(out.Applied))
		}
		upisano[e.Number] = true
	}
	out.Applied = ispravciZapisa(upis, upisano)
	out.Note = biljeskaIspravka(p.j.DisplayTitle(), len(out.Applied), len(preskok))
	return out, nil
}

// biljeskaIspravka kaže koliko je polja ispravljeno i koliko preskočeno;
// kad nije ispravljeno ništa, kaže to izravno
func biljeskaIspravka(dnevnik string, ispravljeno, preskoceno int) string {
	if ispravljeno == 0 {
		return fmt.Sprintf("Ništa nije ispravljeno u dnevniku %s: nijedan ispravak nije prošao provjeru, razlozi su u skipped.", dnevnik)
	}
	out := fmt.Sprintf("Ispravljeno je %d %s u dnevniku %s; prijašnje čitanje ostaje u povijesti izmjena.", ispravljeno,
		models.UzBrojHR(ispravljeno, "polje", "polja", "polja"), dnevnik)
	if preskoceno > 0 {
		out += fmt.Sprintf(" %d se preskače; razlozi su u skipped.", preskoceno)
	}
	return out
}

// ispravciZapisa su ispravci zapisa koji su upisani
func ispravciZapisa(ispravci []IspravakZapisaJa, upisano map[int]bool) []IspravakZapisaJa {
	out := []IspravakZapisaJa{}
	for _, isp := range ispravci {
		if upisano[isp.Entry] {
			out = append(out, isp)
		}
	}
	return out
}
