package web

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
)

// Naslovna ovlaštenika za praćenje ugovora A.02 i A.03 (i zamjenika) te
// voditelja usluga izvođača (Odluke (31. 10. 2026.)). Obje gledaju isti
// dnevnik radova područja: ovlaštenik ugovor, listove za potvrdu nadzora i
// naloge koje daje, voditelj usluga današnji list, naloge ovlaštenika i
// ljude na terenu. Zapisa ugovora i obračuna po ugovoru u programu još
// nema: ugovor je tekst na naslovnici dnevnika.

// Kartice ovlaštenika i voditelja usluga
const (
	kUgovor        = "ugovor"
	kNalozi        = "nalozi"
	kDnevnikRadova = "dnevnik-radova"
	kNaloziOvl     = "nalozi-ovlastenika"
	kLjudiNaTerenu = "ljudi-na-terenu"
)

// duznostiUgovora su sve valjane dužnosti ovlaštenika ili zamjenika za
// program usluga na području, bez ponavljanja istog (područje, program)
func duznostiUgovora(u *models.User, sad time.Time) []models.Duty {
	type kljuc struct {
		area int
		prog string
	}
	vidjeno := map[kljuc]bool{}
	var out []models.Duty
	for _, d := range models.VazecaZaduzenja(u.Duties, sad) {
		prog := d.Role.ProgramUgovora()
		if prog == "" || d.AreaID == nil || d.SectorID == nil {
			continue
		}
		k := kljuc{*d.AreaID, prog}
		if !vidjeno[k] {
			vidjeno[k] = true
			out = append(out, d)
		}
	}
	return out
}

// duznostUgovora je prva valjana dužnost ovlaštenika ili zamjenika za
// program usluga na području; nil kad je nema
func duznostUgovora(u *models.User, sad time.Time) *models.Duty {
	if svi := duznostiUgovora(u, sad); len(svi) > 0 {
		return &svi[0]
	}
	return nil
}

// duznostUsluga je valjana dužnost izvođača na području (voditelj usluga,
// rukovoditelj obrane izvođača ili zamjenik); nil kad je nema
func duznostUsluga(u *models.User, sad time.Time) *models.Duty {
	return duznostIzvodjaca(u, sad, models.Role.Izvodjac)
}

// duznostObraneIzvodjaca je valjana dužnost rukovoditelja obrane izvođača
// ili zamjenika na području; nil kad je nema
func duznostObraneIzvodjaca(u *models.User, sad time.Time) *models.Duty {
	return duznostIzvodjaca(u, sad, models.Role.ObranaIzvodjaca)
}

// duznostIzvodjaca je prva valjana dužnost s ulogom koju uvjet prihvaća, s
// upisanim područjem i sektorom; nil kad je nema
func duznostIzvodjaca(u *models.User, sad time.Time, uvjet func(models.Role) bool) *models.Duty {
	for _, d := range models.VazecaZaduzenja(u.Duties, sad) {
		if uvjet(d.Role) && d.AreaID != nil && d.SectorID != nil {
			return &d
		}
	}
	return nil
}

// uslugeKartica su dužnosti izvođača po kojima se slažu njegove kartice,
// redom kojim su upisane, a isto područje iz dviju dužnosti jednom
func uslugeKartica(u *models.User, sad time.Time) []models.Duty {
	vidjeno := map[int]bool{}
	var out []models.Duty
	for _, d := range models.VazecaZaduzenja(u.Duties, sad) {
		if d.Role.Izvodjac() && d.AreaID != nil && d.SectorID != nil && !vidjeno[*d.AreaID] {
			vidjeno[*d.AreaID] = true
			out = append(out, d)
		}
	}
	return out
}

// brojUgovoraKartica je koliko kartica Ugovor i Nalozi osoba ima
func brojUgovoraKartica(u *models.User, sad time.Time) int { return len(duznostiUgovora(u, sad)) }

// brojUslugaKartica je koliko kartica svake vrste izvođača osoba ima
func brojUslugaKartica(u *models.User, sad time.Time) int { return len(uslugeKartica(u, sad)) }

// duznostKarticeUsluge je dužnost po kojoj se slaže kartica id i naslov s
// ugovorom ili područjem kad ih osoba ima više; nil kad je istekla
func duznostKarticeUsluge(perms *models.UserPermissions, id string, sad time.Time) (*models.Duty, func(KarticaNaslovne) KarticaNaslovne) {
	svi := duznostiUgovora(&perms.User, sad)
	oznaka := func(d models.Duty) string { return fmt.Sprintf("%s · BP %d", d.Role.ProgramUgovora(), *d.AreaID) }
	if u := ulogaKartice(perms, osnovaKartice(id), sad); u == uUsluga || u == uIzvObrana {
		svi = uslugeKartica(&perms.User, sad)
		oznaka = func(d models.Duty) string { return fmt.Sprintf("BP %d", *d.AreaID) }
	}
	d := duznostKartice(svi, id)
	if d == nil {
		return nil, naslovDuznosti(0, "")
	}
	return d, naslovDuznosti(len(svi), oznaka(*d))
}

// karticaUsluga slaže spore kartice ovlaštenika i voditelja usluga, svaku
// po svojoj dužnosti
func (h *DashboardHandler) karticaUsluga(r *http.Request, perms *models.UserPermissions, id string, sad time.Time) KarticaNaslovne {
	if id == kZaRijesiti {
		return h.zaRijesitiUgovora(r.Context(), perms, sad)
	}
	d, uz := duznostKarticeUsluge(perms, id, sad)
	id = osnovaKartice(id)
	if d == nil || h.izvori.DnevniciUsluga == nil {
		return uz(nedostupna(id, "Dnevnik radova trenutačno nije dostupan."))
	}
	d2, err := h.pripremiDnevnikUsluga(r.Context(), perms, *d, id, sad)
	if err != nil {
		return uz(nedostupna(id, "Dnevnik radova trenutačno nije dostupan."))
	}
	switch id {
	case kUgovor:
		return uz(karticaUgovora(d2, sad))
	case kNalozi, kNaloziOvl:
		return uz(karticaNaloga(d2, id, sad))
	case kDnevnikRadova:
		return uz(karticaDnevnikaRadova(d2, sad))
	}
	return uz(karticaLjudiNaTerenu(d2, sad))
}

// zaRijesitiUgovora skuplja posao svih važećih dužnosti ovlaštenika za
// ugovore osobe; po području čita dnevnike samo jednom
func (h *DashboardHandler) zaRijesitiUgovora(ctx context.Context, perms *models.UserPermissions, sad time.Time) KarticaNaslovne {
	duznosti := duznostiUgovora(&perms.User, sad)
	if len(duznosti) == 0 || h.izvori.DnevniciUsluga == nil {
		return nedostupna(kZaRijesiti, "Dnevnik radova trenutačno nije dostupan.")
	}
	if len(duznosti) == 1 {
		d2, err := h.pripremiDnevnikUsluga(ctx, perms, duznosti[0], kZaRijesiti, sad)
		if err != nil {
			return nedostupna(kZaRijesiti, "Dnevnik radova trenutačno nije dostupan.")
		}
		return karticaZaRijesitiUgovora(d2, sad)
	}
	poPodrucju, greske := h.dnevniciUslugaPoPodrucju(ctx, duznosti)
	return h.sloziZaRijesitiUgovora(ctx, perms, duznosti, poPodrucju, greske, sad)
}

func (h *DashboardHandler) dnevniciUslugaPoPodrucju(ctx context.Context, duznosti []models.Duty) (map[int][]models.Journal, map[int]error) {
	poPodrucju := map[int][]models.Journal{}
	greske := map[int]error{}
	for _, d := range duznosti {
		area := *d.AreaID
		if _, vec := poPodrucju[area]; vec || greske[area] != nil {
			continue
		}
		svi, err := h.izvori.DnevniciUsluga(ctx, area)
		if err != nil {
			greske[area] = err
			continue
		}
		poPodrucju[area] = svi
	}
	return poPodrucju, greske
}

func (h *DashboardHandler) sloziZaRijesitiUgovora(ctx context.Context, perms *models.UserPermissions, duznosti []models.Duty, poPodrucju map[int][]models.Journal, greske map[int]error, sad time.Time) KarticaNaslovne {
	k := glavaKartice(kZaRijesiti)
	var nepr neprocitanoNaslovne
	var nisuOtvoreni []string
	for _, d := range duznosti {
		area := *d.AreaID
		if err := greske[area]; err != nil {
			nepr.dodaj("dnevnik radova", err)
			continue
		}
		d2 := h.dnevniciDuznosti(ctx, perms, d, poPodrucju[area], sad)
		izvori := d2.izvori()
		redovi := redoviUgovoraZaRijesiti(izvori, sad)
		n := spojiNeprocitanoDnevnika(d2, izvori)
		if nemaOtvorenogNiStavki(d2, len(redovi), n) {
			nisuOtvoreni = append(nisuOtvoreni, d2.nijeOtvoren(k).Prazno.Tekst)
		}
		nepr.spoji(n)
		prefiksSporedno(redovi, fmt.Sprintf("%s · BP %d", d.Role.ProgramUgovora(), area))
		k.Redovi = append(k.Redovi, redovi...)
	}
	dovrsiZaRijesiti(&k, nepr)
	if k.Broj == 0 && nepr.poruka() == "" && len(nisuOtvoreni) > 0 {
		k.Prazno = &PraznaKartica{Vrsta: PraznoCeka, Tekst: strings.Join(nisuOtvoreni, " ")}
	}
	if k.Broj > 0 && nepr.poruka() != "" {
		k.Napomena = "Popis nije cijeli. " + k.Napomena
	}
	return k
}

// dnevniciDuznosti su dnevnici jedne dužnosti, tekuće i prethodne godine,
// izabrani iz već pročitanih dnevnika njezina područja
func (h *DashboardHandler) dnevniciDuznosti(ctx context.Context, perms *models.UserPermissions, d models.Duty, svi []models.Journal, sad time.Time) dnevnikRadova {
	var moji []models.Journal
	for _, j := range svi {
		if dnevnikPripadaUsluzi(j, perms, d) {
			moji = append(moji, j)
		}
	}
	d2 := dnevnikRadova{Dnevnik: dnevnikDanas(moji), Program: d.Role.ProgramUgovora(), Podrucje: *d.AreaID}
	h.ucitajDnevnikeDvijeGodine(ctx, &d2, moji, sad)
	return d2
}

func karticaSkupljaViseDnevnika(id string) bool {
	return id == kZaRijesiti || id == kNalozi || id == kNaloziOvl
}

func (h *DashboardHandler) pripremiDnevnikUsluga(ctx context.Context, perms *models.UserPermissions, d models.Duty, id string, sad time.Time) (dnevnikRadova, error) {
	svi, err := h.dnevniciUsluge(ctx, perms, d)
	if err != nil {
		return dnevnikRadova{}, err
	}
	danasnji := dnevnikDanas(svi)
	d2 := dnevnikRadova{Dnevnik: danasnji, Program: d.Role.ProgramUgovora(), Podrucje: *d.AreaID}
	if danasnji != nil {
		d2.Program = danasnji.Program()
	}
	if karticaSkupljaViseDnevnika(id) {
		h.ucitajDnevnikeDvijeGodine(ctx, &d2, svi, sad)
		return d2, nil
	}
	if danasnji != nil {
		d2.Listovi, d2.Upisi, d2.Neprocitano = h.sadrzajDnevnika(ctx, danasnji.ID)
	}
	return d2, nil
}

func (h *DashboardHandler) ucitajDnevnikeDvijeGodine(ctx context.Context, d2 *dnevnikRadova, svi []models.Journal, sad time.Time) {
	najmanja := sad.In(models.Zagreb).Year() - 1
	for i := range svi {
		j := svi[i]
		if j.Year > 0 && j.Year < najmanja {
			continue
		}
		l, u, n := h.sadrzajDnevnika(ctx, j.ID)
		if d2.Program == "" {
			d2.Program = j.Program()
		}
		d2.Svi = append(d2.Svi, dnevnikRadova{Dnevnik: &j, Program: j.Program(), Podrucje: d2.Podrucje, Listovi: l, Upisi: u, Neprocitano: n})
		d2.Neprocitano.spoji(n)
		if d2.Dnevnik != nil && d2.Dnevnik.ID == j.ID {
			d2.Listovi, d2.Upisi = l, u
		}
	}
}

// dnevnikRadova je dnevnik radova osobe s listovima i upisima; Svi nosi
// dnevnike tekuće i prethodne godine za kartice koje skupljaju neriješeno.
type dnevnikRadova struct {
	Dnevnik     *models.Journal // nil dok današnji dnevnik nije otvoren
	Program     string          // A.02 ili A.03
	Podrucje    int
	Listovi     []models.JournalSheet
	Upisi       []models.JournalEntry
	Neprocitano neprocitanoNaslovne
	Svi         []dnevnikRadova
}

func (d dnevnikRadova) izvori() []dnevnikRadova {
	if len(d.Svi) > 0 {
		return d.Svi
	}
	if d.Dnevnik != nil {
		return []dnevnikRadova{d}
	}
	return nil
}

// dnevniciUsluge su svi živi dnevnici radova područja koji pripadaju osobi:
// ovlašteniku dnevnici njegova programa, izvođaču dnevnici njegove firme
func (h *DashboardHandler) dnevniciUsluge(ctx context.Context, perms *models.UserPermissions, d models.Duty) ([]models.Journal, error) {
	dnevnici, err := h.izvori.DnevniciUsluga(ctx, *d.AreaID)
	if err != nil {
		return nil, err
	}
	var out []models.Journal
	for _, j := range dnevnici {
		if dnevnikPripadaUsluzi(j, perms, d) {
			out = append(out, j)
		}
	}
	return out, nil
}

func dnevnikPripadaUsluzi(j models.Journal, perms *models.UserPermissions, d models.Duty) bool {
	return (d.Role.Izvodjac() && j.VodiFirma(&perms.User)) || (d.Role.ProgramUgovora() != "" && j.Program() == d.Role.ProgramUgovora())
}

func dnevnikDanas(svi []models.Journal) *models.Journal {
	for i := range svi {
		if svi[i].EndedAt == nil {
			j := svi[i]
			return &j
		}
	}
	return nil
}

// sadrzajDnevnika su listovi i upisi dnevnika; bez izvora prazno
func (h *DashboardHandler) sadrzajDnevnika(ctx context.Context, id string) ([]models.JournalSheet, []models.JournalEntry, neprocitanoNaslovne) {
	var listovi []models.JournalSheet
	var upisi []models.JournalEntry
	var n neprocitanoNaslovne
	if h.izvori.ListoviDnevnika != nil {
		var err error
		listovi, err = h.izvori.ListoviDnevnika(ctx, id)
		n.dodaj("listovi dnevnika", err)
	}
	if h.izvori.Zapisi != nil {
		var err error
		upisi, err = h.izvori.Zapisi(ctx, id)
		n.dodaj("upisi dnevnika", err)
	}
	return listovi, upisi, n
}

// nijeOtvoren je prazna kartica dok dnevnik radova nije otvoren
func (d dnevnikRadova) nijeOtvoren(k KarticaNaslovne) KarticaNaslovne {
	k.Prazno = &PraznaKartica{Vrsta: PraznoCeka, Tekst: fmt.Sprintf("Dnevnik radova %s za BP %d još nije otvoren.", d.Program, d.Podrucje)}
	return k
}

// danasnjiList je list dnevnika za današnji dan; nil kad ga nema
func (d dnevnikRadova) danasnjiList(sad time.Time) *models.JournalSheet {
	danas := sad.In(models.Zagreb).Format("2006-01-02")
	for i := range d.Listovi {
		if d.Listovi[i].Date.In(models.Zagreb).Format("2006-01-02") == danas {
			return &d.Listovi[i]
		}
	}
	return nil
}

// adresaLista je adresa lista u dnevniku
func (d dnevnikRadova) adresaLista(list string) string {
	return "/dnevnici/" + d.Dnevnik.ID + "/listovi/" + list
}

// karticaUgovora: izvođač i voditelj usluga, ugovor i ljudi na terenu danas
func karticaUgovora(d dnevnikRadova, sad time.Time) KarticaNaslovne {
	k := KarticaNaslovne{ID: kUgovor, Naslov: fmt.Sprintf("Ugovor %s · BP %d", d.Program, d.Podrucje)}
	if d.Dnevnik == nil {
		return d.nijeOtvoren(k)
	}
	j := d.Dnevnik
	k.Poveznica, k.URL = "Dnevnik", "/dnevnici/"+j.ID
	if j.Contractor != "" {
		r := RedakKartice{Ikona: "building", Glavno: "Izvođač: " + j.Contractor}
		if j.ContractorLead != "" {
			r.Sporedno = "voditelj usluga " + j.ContractorLead
		}
		k.Redovi = append(k.Redovi, r)
	}
	if strings.TrimSpace(j.Contract) != "" {
		k.Redovi = append(k.Redovi, RedakKartice{Ikona: "file-text", Glavno: "Ugovor", Sporedno: skrati(j.Contract, 80)})
	}
	k.Redovi = append(k.Redovi, redakNaTerenu(d, sad))
	return k
}

// redakNaTerenu: ljudi i strojevi s današnjeg lista
func redakNaTerenu(d dnevnikRadova, sad time.Time) RedakKartice {
	r := RedakKartice{Ikona: "users", Glavno: "Na terenu danas", Sporedno: "Današnji list još nije otvoren."}
	if l := d.danasnjiList(sad); l != nil {
		r.Sporedno, r.URL = strings.Trim(models.CountsText(l.Staff)+" · "+models.CountsText(l.Machines), " ·"), d.adresaLista(l.ID)
		if r.Sporedno == "" {
			r.Sporedno = "Na listu još nisu upisani ljudi ni strojevi."
		}
	}
	return r
}

type listSDnevnikom struct {
	dnevnik *models.Journal
	list    models.JournalSheet
}

type upisSDnevnikom struct {
	dnevnik *models.Journal
	upis    models.JournalEntry
}

func adresaListaDnevnika(j *models.Journal, list string) string {
	return "/dnevnici/" + j.ID + "/listovi/" + list
}

func danStavkeUsluge(t, sad time.Time) string {
	lt := t.In(models.Zagreb)
	if lt.Year() != sad.In(models.Zagreb).Year() {
		return lt.Format("2. 1. 2006.")
	}
	return danNaslovne(t, sad)
}

func danNajstarijegLista(t, sad time.Time) string {
	lt := t.In(models.Zagreb)
	if lt.Year() != sad.In(models.Zagreb).Year() {
		return lt.Format("2. 1. 2006.")
	}
	return fmt.Sprintf("%d. %d.", lt.Day(), int(lt.Month()))
}

func spojiNeprocitanoDnevnika(d dnevnikRadova, izvori []dnevnikRadova) neprocitanoNaslovne {
	n := d.Neprocitano
	for _, src := range izvori {
		n.spoji(src.Neprocitano)
	}
	return n
}

func listoviZaPotvrduNadzora(izvori []dnevnikRadova) []listSDnevnikom {
	var cekaju []listSDnevnikom
	for _, src := range izvori {
		for _, l := range src.Listovi {
			if l.ContractorConfirmedAt != nil && l.SupervisorConfirmedAt == nil {
				cekaju = append(cekaju, listSDnevnikom{dnevnik: src.Dnevnik, list: l})
			}
		}
	}
	slices.SortFunc(cekaju, func(a, b listSDnevnikom) int { return a.list.Date.Compare(b.list.Date) })
	return cekaju
}

func naloziPrekoRoka(izvori []dnevnikRadova, sad time.Time) []upisSDnevnikom {
	var out []upisSDnevnikom
	for _, src := range izvori {
		for _, e := range src.Upisi {
			if e.IsOverdue(sad) && !e.Voided {
				out = append(out, upisSDnevnikom{dnevnik: src.Dnevnik, upis: e})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b upisSDnevnikom) int {
		return cmp.Or(a.upis.Date.Compare(b.upis.Date), a.upis.Number-b.upis.Number)
	})
	return out
}

func redoviUgovoraZaRijesiti(izvori []dnevnikRadova, sad time.Time) []RedakKartice {
	var redovi []RedakKartice
	cekaju := listoviZaPotvrduNadzora(izvori)
	if n := len(cekaju); n > 0 {
		prvi := cekaju[0]
		redovi = append(redovi, RedakKartice{Ikona: "notebook-pen", Hitno: true, URL: adresaListaDnevnika(prvi.dnevnik, prvi.list.ID),
			Glavno:   fmt.Sprintf("%d %s", n, models.UzBrojHR(n, "dnevni list čeka potvrdu nadzora", "dnevna lista čekaju potvrdu nadzora", "dnevnih listova čeka potvrdu nadzora")),
			Sporedno: fmt.Sprintf("%s · najstariji od %s", prvi.dnevnik.Contractor, danNajstarijegLista(prvi.list.Date, sad))})
	}
	for _, st := range naloziPrekoRoka(izvori, sad) {
		e := st.upis
		redovi = append(redovi, RedakKartice{Ikona: "triangle-alert", Glavno: "Nalog preko roka: " + skrati(e.Text, 80), Hitno: true,
			Sporedno: "rok " + danStavkeUsluge(*e.DueDate, sad), URL: adresaListaDnevnika(st.dnevnik, e.SheetID)})
	}
	return redovi
}

// karticaZaRijesitiUgovora: listovi koje je izvođač potvrdio, a nadzor još
// nije, i nalozi kojima je prošao rok
func karticaZaRijesitiUgovora(d dnevnikRadova, sad time.Time) KarticaNaslovne {
	k := glavaKartice(kZaRijesiti)
	izvori := d.izvori()
	if len(izvori) == 0 {
		return d.nijeOtvoren(k)
	}
	redovi := redoviUgovoraZaRijesiti(izvori, sad)
	nepr := spojiNeprocitanoDnevnika(d, izvori)
	if nemaOtvorenogNiStavki(d, len(redovi), nepr) {
		return d.nijeOtvoren(k)
	}
	k.Redovi = redovi
	dovrsiZaRijesiti(&k, nepr)
	if k.Broj > 0 && nepr.poruka() != "" {
		k.Napomena = "Popis nije cijeli. " + k.Napomena
	}
	return k
}

func nemaOtvorenogNiStavki(d dnevnikRadova, broj int, nepr neprocitanoNaslovne) bool {
	return d.Dnevnik == nil && broj == 0 && nepr.poruka() == ""
}

func glavniIDDnevnika(d dnevnikRadova, izvori []dnevnikRadova) string {
	if d.Dnevnik != nil {
		return d.Dnevnik.ID
	}
	return izvori[0].Dnevnik.ID
}

// karticaNaloga: ovlašteniku nalozi izvedeni u zadnja 24 sata pa otvoreni,
// uz gumb „Novi nalog”; izvođaču samo otvoreni nalozi (ovlaštenika, u obrani
// i rukovoditelja, te primljeni). Obje kartice se zovu „Nalozi”.
func karticaNaloga(d dnevnikRadova, id string, sad time.Time) KarticaNaslovne {
	k := KarticaNaslovne{ID: id, Naslov: "Nalozi", HitnoNaziv: "preko roka"}
	izvori := d.izvori()
	if len(izvori) == 0 {
		return d.nijeOtvoren(k)
	}
	izvedeni, otvoreni := naloziSvihDnevnika(izvori, id == kNalozi, sad)
	nepr := spojiNeprocitanoDnevnika(d, izvori)
	if nemaOtvorenogNiStavki(d, len(izvedeni)+len(otvoreni), nepr) {
		return d.nijeOtvoren(k)
	}
	k.Poveznica, k.URL = "Dnevnik", "/dnevnici/"+glavniIDDnevnika(d, izvori)
	for _, st := range izvedeni {
		e := st.upis
		k.Redovi = append(k.Redovi, RedakKartice{Ikona: "check", Glavno: skrati(e.Text, 100), Sporedno: "izveden " + kadNaslovne(e.UpdatedAt, sad), URL: adresaListaDnevnika(st.dnevnik, e.SheetID)})
	}
	for _, st := range otvoreni {
		k.Redovi = append(k.Redovi, redakOtvorenogNaloga(st.upis, dnevnikRadova{Dnevnik: st.dnevnik}, sad))
	}
	if id == kNalozi && d.Dnevnik != nil {
		k.Gumbi = []GumbNaslovne{{Tekst: "Novi nalog", URL: adresaNovogUpisa(d, sad), Glavni: true}}
	}
	k.Broj = len(otvoreni)
	dovrsiKarticuNaloga(&k, nepr)
	return k
}

func dovrsiKarticuNaloga(k *KarticaNaslovne, nepr neprocitanoNaslovne) {
	poruka := nepr.poruka()
	if poruka != "" {
		tekst := "Popis nije cijeli. " + poruka
		if len(k.Redovi) > 0 {
			k.Napomena = spojiNapomenu(k.Napomena, tekst)
			return
		}
		k.Prazno = &PraznaKartica{Vrsta: PraznoNedostupno, Tekst: tekst}
		return
	}
	if len(k.Redovi) == 0 {
		k.Prazno = &PraznaKartica{Vrsta: PraznoGotovo, Tekst: "Nema otvorenih naloga."}
	}
}

func naloziSvihDnevnika(izvori []dnevnikRadova, sIzvedenima bool, sad time.Time) (izvedeni, otvoreni []upisSDnevnikom) {
	for _, src := range izvori {
		izv, otv := naloziDnevnika(src.Upisi, sIzvedenima, sad)
		for _, e := range izv {
			izvedeni = append(izvedeni, upisSDnevnikom{dnevnik: src.Dnevnik, upis: e})
		}
		for _, e := range otv {
			otvoreni = append(otvoreni, upisSDnevnikom{dnevnik: src.Dnevnik, upis: e})
		}
	}
	slices.SortStableFunc(izvedeni, func(a, b upisSDnevnikom) int { return b.upis.UpdatedAt.Compare(a.upis.UpdatedAt) })
	slices.SortStableFunc(otvoreni, func(a, b upisSDnevnikom) int {
		return cmp.Or(a.upis.Date.Compare(b.upis.Date), a.upis.Number-b.upis.Number)
	})
	return izvedeni, otvoreni
}

// naloziDnevnika su nalozi izvedeni u zadnja 24 sata, najnoviji prvi, kad
// se traže, i otvoreni nalozi, najstariji prvi; stornirani ne ulaze
func naloziDnevnika(upisi []models.JournalEntry, sIzvedenima bool, sad time.Time) (izvedeni, otvoreni []models.JournalEntry) {
	for _, e := range upisi {
		switch {
		case !e.IsTask() || e.Voided:
		case e.Status == models.TaskOpen:
			otvoreni = append(otvoreni, e)
		case e.Status == models.TaskDone && sIzvedenima && sad.Sub(e.UpdatedAt) <= ZakljuceniNaKartici:
			izvedeni = append(izvedeni, e)
		}
	}
	slices.SortStableFunc(izvedeni, func(a, b models.JournalEntry) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	slices.SortStableFunc(otvoreni, func(a, b models.JournalEntry) int { return cmp.Or(a.Date.Compare(b.Date), a.Number-b.Number) })
	return izvedeni, otvoreni
}

// redakOtvorenogNaloga: nalog, tko ga je dao (s ulogom, jer u obrani nalog
// daju i rukovoditelji dionica i uprava) i rok; preko roka je hitan
func redakOtvorenogNaloga(e models.JournalEntry, d dnevnikRadova, sad time.Time) RedakKartice {
	dio := []string{e.DaoNalog(), "zadan " + danStavkeUsluge(e.Date, sad)}
	if e.DueDate != nil {
		dio = append(dio, "rok "+danStavkeUsluge(*e.DueDate, sad))
	}
	return RedakKartice{Ikona: "clipboard-list", Glavno: skrati(e.Text, 100), Sporedno: strings.TrimPrefix(strings.Join(dio, " · "), " · "),
		URL: d.adresaLista(e.SheetID), Hitno: e.IsOverdue(sad)}
}

// adresaNovogUpisa: današnji list, a dok ga nema, dnevnik u kojem se otvara
func adresaNovogUpisa(d dnevnikRadova, sad time.Time) string {
	if l := d.danasnjiList(sad); l != nil {
		return d.adresaLista(l.ID) + "#upisi"
	}
	return "/dnevnici/" + d.Dnevnik.ID
}

// karticaDnevnikaRadova: današnji list izvođača i gumbi „Otvori dnevnik” i
// „Ispiši”
func karticaDnevnikaRadova(d dnevnikRadova, sad time.Time) KarticaNaslovne {
	k := KarticaNaslovne{ID: kDnevnikRadova, Naslov: "Dnevnik radova · " + danUTjednu(sad)}
	if d.Dnevnik == nil {
		k.Prazno = &PraznaKartica{Vrsta: PraznoCeka, Tekst: fmt.Sprintf("Dnevnik radova tvoje firme za BP %d još nije otvoren.", d.Podrucje)}
		return k
	}
	k.Tekst = "Ugovor " + d.Program + " · današnji list još nije otvoren"
	if l := d.danasnjiList(sad); l != nil {
		k.Tekst = "Ugovor " + d.Program + " · list još nije potvrđen"
		if l.ContractorConfirmedAt != nil {
			k.Tekst = "Ugovor " + d.Program + " · list je potvrđen"
		}
	}
	k.Gumbi = []GumbNaslovne{{Tekst: "Otvori dnevnik", URL: adresaNovogUpisa(d, sad), Glavni: true}, {Tekst: "Ispiši", URL: "/dnevnici/" + d.Dnevnik.ID + "/ispis", SamoSiroko: true}}
	return k
}

// karticaLjudiNaTerenu: ljudi i strojevi s današnjeg lista
func karticaLjudiNaTerenu(d dnevnikRadova, sad time.Time) KarticaNaslovne {
	k := KarticaNaslovne{ID: kLjudiNaTerenu, Naslov: "Na terenu danas"}
	l := d.danasnjiList(sad)
	if d.Dnevnik == nil || l == nil {
		k.Prazno = &PraznaKartica{Vrsta: PraznoCeka, Tekst: "Današnji list još nije otvoren."}
		return k
	}
	for _, s := range []struct{ ikona, naziv, broj string }{{"users", "Ljudi", l.Staff}, {"wrench", "Strojevi", l.Machines}} {
		if t := models.CountsText(s.broj); t != "" {
			k.Redovi = append(k.Redovi, RedakKartice{Ikona: s.ikona, Glavno: s.naziv, Sporedno: t, URL: d.adresaLista(l.ID)})
		}
	}
	if len(k.Redovi) == 0 {
		k.Prazno = &PraznaKartica{Vrsta: PraznoCeka, Tekst: "Na današnjem listu još nisu upisani ljudi ni strojevi."}
	}
	return k
}
