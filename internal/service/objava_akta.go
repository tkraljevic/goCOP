package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// ErrPreventivnaObrana: u sektoru nema otvorenog dnevnika COP-a, pa je obrana
// preventivna; stupnjevi se proglašavaju i prekidaju samo u aktivnoj obrani
type ErrPreventivnaObrana struct{ Sektor string }

func (e ErrPreventivnaObrana) Error() string {
	return fmt.Sprintf("sektor %s je u preventivnoj obrani: nema otvorenog dnevnika COP-a. Stadiji obrane proglašavaju se samo u aktivnoj obrani; prvo treba otvoriti dnevnik COP-a (Dokumenti › Dnevnici COP-a), a otvara ga voditelj COP-a ili zamjenik, ili rukovoditelj branjenog područja ili zamjenik", e.Sektor)
}

// AktivnaObrana vraća otvoren dnevnik COP-a sektora: postoji li, obrana je
// aktivna (proglašenja, dežurstva, obračun sati); nema li ga (nil, nil),
// preventivna. Kad se dnevnici ne daju pročitati iz baze, vraća grešku da
// program ne bi tražio otvaranje drugog dnevnika za istu obranu. Prijepisi i
// zaključeni dnevnici se ne broje.
func (s *JournalService) AktivnaObrana(ctx context.Context, sektor string) (*models.Journal, error) {
	if s == nil || sektor == "" {
		return nil, nil
	}
	dnevnici, err := s.repo.ListCOPJournals(ctx, sektor)
	if err != nil {
		return nil, err
	}
	for i := range dnevnici {
		if otvorenDnevnikObrane(dnevnici[i]) {
			return &dnevnici[i], nil
		}
	}
	return nil, nil
}

// otvorenDnevnikObrane javlja nosi li dnevnik COP-a aktivnu obranu
// (models.Journal.NosiAktivnuObranu)
func otvorenDnevnikObrane(j models.Journal) bool { return j.NosiAktivnuObranu() }

// PocetakAktivneObrane vraća dnevnik od kojeg bez prekida traje aktivna
// obrana sektora: kreće od najranije otvorenog dnevnika COP-a i unatrag
// nadovezuje zaključene žive dnevnike koji traju do dana prije početka
// sljedećeg ili dulje (prijelaz kalendarske godine). Njegovo je
// otvaranje donja granica „Vrijedi od” u aktu (Odluke (8. 10. 2026.),
// pitanje 17). (nil, nil) kad u sektoru nema otvorenog dnevnika; greška kad
// se dnevnici ne daju pročitati.
func (s *JournalService) PocetakAktivneObrane(ctx context.Context, sektor string) (*models.Journal, error) {
	if s == nil || sektor == "" {
		return nil, nil
	}
	dnevnici, err := s.repo.ListCOPJournals(ctx, sektor)
	if err != nil {
		return nil, err
	}
	return pocetakNeprekinuteObrane(dnevnici), nil
}

// pocetakNeprekinuteObrane kreće od najranijeg otvorenog dnevnika i unatrag
// spaja zaključene žive dnevnike koji traju bar do dana prije njegova početka,
// po našem vremenu; dan bez dnevnika između njih prekida lanac.
func pocetakNeprekinuteObrane(dnevnici []models.Journal) *models.Journal {
	out := najranijiOtvoren(dnevnici)
	if out == nil {
		return nil
	}
	for {
		prethodni := prethodniZakljuceniDnevnik(dnevnici, out)
		if prethodni == nil {
			return out
		}
		out = prethodni
	}
}

// prethodniZakljuceniDnevnik traži najranije otvoren zaključeni živi dnevnik
// koji se danom završetka nadovezuje na dnevnik poslije i ima raniji početak.
func prethodniZakljuceniDnevnik(dnevnici []models.Journal, poslije *models.Journal) *models.Journal {
	var out *models.Journal
	for i := range dnevnici {
		j := &dnevnici[i]
		if nadovezujeSeNa(*j, *poslije) && (out == nil || j.StartedAt.Before(*out.StartedAt)) {
			out = j
		}
	}
	return out
}

func nadovezujeSeNa(j, poslije models.Journal) bool {
	if j.Reconstruction || j.EndedAt == nil || j.StartedAt == nil {
		return false
	}
	if !j.StartedAt.Before(*poslije.StartedAt) {
		return false
	}
	danPrije := pocetakDana(poslije.StartedAt.In(models.Zagreb)).AddDate(0, 0, -1)
	return !pocetakDana(j.EndedAt.In(models.Zagreb)).Before(danPrije)
}

// najranijiOtvoren je otvoren dnevnik obrane (otvorenDnevnikObrane) s
// najranijim poznatim otvaranjem, ili nil
func najranijiOtvoren(dnevnici []models.Journal) *models.Journal {
	var out *models.Journal
	for i := range dnevnici {
		j := &dnevnici[i]
		if otvorenDnevnikObrane(*j) && j.StartedAt != nil && (out == nil || j.StartedAt.Before(*out.StartedAt)) {
			out = j
		}
	}
	return out
}

// ObjavaAkta upisuje ovjeren akt u dnevnike: obavijest u dnevnik COP-a,
// bilješku u dnevni list svakog vodočuvara branjenog područja i napomenu
// nadzora u otvorene dnevnike održavanja tog područja. Tako svi koji vode
// dnevnik doznaju za promjenu stupnja iz svog dnevnika.
type ObjavaAkta struct {
	journals  *JournalService
	vodocuvar *VodocuvarService
}

// NewObjavaAkta sastavlja objavu; dnevnik vodočuvara smije biti nil
func NewObjavaAkta(journals *JournalService, vodocuvar *VodocuvarService) *ObjavaAkta {
	return &ObjavaAkta{journals: journals, vodocuvar: vodocuvar}
}

// TekstObjave je rečenica kako se akt upisuje u dnevnike
func TekstObjave(a *models.Akt) string {
	t := opisAkta(a) + ", vrijedi od " + a.Vrijedi.In(models.Zagreb).Format("02.01.2006. u 15:04")
	if a.VodostajCm != nil {
		t += fmt.Sprintf("; vodomjer %s %d cm", a.StationName, *a.VodostajCm)
		if a.Tendencija != "" {
			t += " " + strings.ToLower(models.TendencijaLabel(a.Tendencija))
		}
	} else if a.Prognoza != "" {
		t += "; po prognozi"
	}
	if a.Ovjerio != "" {
		t += ". Ovjerio " + a.Ovjerio
	}
	return t + "."
}

// opisAkta je naslov i oznaka akta, branjeno područje i dionice
func opisAkta(a *models.Akt) string {
	var dionice []string
	for _, d := range a.Dionice {
		dionice = append(dionice, d.Code)
	}
	t := fmt.Sprintf("%s (%s), branjeno područje %d", a.Naslov(), a.Oznaka(), a.AreaID)
	if len(dionice) > 0 {
		t += ", dionice " + strings.Join(dionice, ", ")
	}
	return t
}

// TekstPonistenja je rečenica kako se poništenje akta upisuje u dnevnike
func TekstPonistenja(a *models.Akt) string {
	return "Poništen je akt " + opisAkta(a) + ". Razlog: " + strings.TrimSuffix(a.Storno.Razlog, ".") +
		". Akt ne vrijedi i ne ulazi u stanje obrane. Poništio " + a.Storno.Ponistio + "."
}

// izvorAkta je početak polja „Javio” u obavijesti o ovjerenom aktu
const izvorAkta = "goCOP, akt "

// zapisOAktu javlja je li zapis dnevnika obavijest koju je program upisao uz
// ovjeru akta
func zapisOAktu(e models.JournalEntry) bool {
	return e.Kind == models.EntryKindNotice && strings.HasPrefix(e.ReportedBy, izvorAkta)
}

// upisAkta je ono što se o aktu upisuje u dnevnike: uz ovjeru tekst akta,
// dan od kojeg vrijedi i ovjeritelj; uz poništenje tekst poništenja, vrijeme
// poništenja i osoba koja ga je poništila. Vraća kopiju akta s tim
// vremenom (Vrijedi) i osobom (Ovjerio), jer se po njima upisuje.
func upisAkta(a *models.Akt) (*models.Akt, string, string) {
	if !a.Storniran() {
		return a, TekstObjave(a), izvorAkta + a.Oznaka()
	}
	p := *a
	p.Vrijedi, p.OvjerioID, p.Ovjerio = a.Storno.PonistenoAt, a.Storno.PonistioID, a.Storno.Ponistio
	return &p, TekstPonistenja(a), "goCOP, poništenje akta " + a.Oznaka()
}

// Objavi upisuje ovjeren ili poništen akt u dnevnike; što ne uspije vraća
// kao upozorenja, jer je akt već ovjeren ili poništen i odluka stoji bez
// obzira na upise
func (o *ObjavaAkta) Objavi(ctx context.Context, u *models.User, a *models.Akt, j *models.Journal) []string {
	if o == nil || a == nil {
		return nil
	}
	a, tekst, izvor := upisAkta(a)
	dan := pocetakDana(a.Vrijedi.In(models.Zagreb))
	var upozorenja []string
	if o.journals != nil {
		upozorenja = append(upozorenja, o.upisiUDnevnikCOPa(ctx, j, a, dan, tekst, izvor)...)
		// dnevnici održavanja područja ne ovise o dnevniku COP-a: poništenje
		// ide u njih i kad je dnevnik COP-a u međuvremenu zaključen
		upozorenja = append(upozorenja, o.upisiUDnevnikeOdrzavanja(ctx, a, dan, tekst)...)
	}
	if o.vodocuvar != nil {
		upozorenja = append(upozorenja, o.vodocuvar.UpisiIzAkta(ctx, a, dan, tekst)...)
	}
	return upozorenja
}

// upisiUDnevnikCOPa upisuje obavijest o aktu u otvoreni dnevnik COP-a
// sektora (j). Ovjera bez otvorenog dnevnika ne prolazi, a poništenje može
// doći i kad je dnevnik zaključen: tada javlja da poništenje nije upisano.
func (o *ObjavaAkta) upisiUDnevnikCOPa(ctx context.Context, j *models.Journal, a *models.Akt, dan time.Time, tekst, izvor string) []string {
	if j == nil {
		if a.Storniran() {
			return []string{"dnevnik COP-a: u sektoru sada nema otvorenog dnevnika COP-a, pa poništenje u njega nije upisano"}
		}
		return nil
	}
	kad := a.Vrijedi
	e := &models.JournalEntry{Date: dan, HappenedAt: &kad, Kind: models.EntryKindNotice, Podrucje: &a.AreaID,
		ReportedBy: izvor, UserID: a.OvjerioID, UserName: a.Ovjerio, Text: tekst}
	if err := o.journals.ZapisIzAkta(ctx, j, e); err != nil {
		return []string{"dnevnik COP-a: " + err.Error()}
	}
	return nil
}

// upisiUDnevnikeOdrzavanja upisuje napomenu nadzora o aktu u dnevnike
// održavanja područja (A.02 i A.03) čije razdoblje obuhvaća dan akta;
// grešku čitanja ili upisa, ili izostanak dnevnika za taj dan, vraća kao
// upozorenje.
func (o *ObjavaAkta) upisiUDnevnikeOdrzavanja(ctx context.Context, a *models.Akt, dan time.Time, tekst string) []string {
	dnevnici, err := o.journals.DnevniciOdrzavanjaPodrucja(ctx, a.AreaID)
	if err != nil {
		return []string{"dnevnici održavanja: " + err.Error()}
	}
	var upozorenja []string
	for _, vrsta := range models.JournalKindsUsluga {
		upozorenja = append(upozorenja, o.upisiUVrstuOdrzavanja(ctx, dnevnici, vrsta, a, dan, tekst)...)
	}
	return upozorenja
}

func (o *ObjavaAkta) upisiUVrstuOdrzavanja(ctx context.Context, dnevnici []models.Journal, vrsta string, a *models.Akt, dan time.Time, tekst string) []string {
	imaVrste, odabrani := dnevniciVrsteZaDan(dnevnici, vrsta, dan)
	if !imaVrste {
		return nil
	}
	if len(odabrani) == 0 {
		return []string{fmt.Sprintf("%s: za %s nema otvorenog dnevnika, pa napomena nije upisana",
			nazivDnevnikaOdrzavanja(vrsta), dan.In(models.Zagreb).Format("2. 1. 2006."))}
	}
	var upozorenja []string
	for _, d := range odabrani {
		d := d
		if err := o.journals.NapomenaNadzoraIzAkta(ctx, &d, dan, a, tekst); err != nil {
			upozorenja = append(upozorenja, d.DisplayTitle()+": "+err.Error())
		}
	}
	return upozorenja
}

func dnevniciVrsteZaDan(dnevnici []models.Journal, vrsta string, dan time.Time) (bool, []models.Journal) {
	var imaVrste bool
	var odabrani []models.Journal
	for _, d := range dnevnici {
		if d.Kind != vrsta {
			continue
		}
		imaVrste = true
		if dnevnikOdrzavanjaPrimaDan(d, dan) {
			odabrani = append(odabrani, d)
		}
	}
	return imaVrste, odabrani
}

func dnevnikOdrzavanjaPrimaDan(j models.Journal, dan time.Time) bool {
	d := pocetakDana(dan.In(models.Zagreb))
	return !prijePocetkaDnevnika(j, d) && !poslijeKrajaDnevnika(j, d)
}

func prijePocetkaDnevnika(j models.Journal, d time.Time) bool {
	if j.StartedAt != nil {
		return d.Before(pocetakDana(j.StartedAt.In(models.Zagreb)))
	}
	return j.Year > 0 && d.Year() < j.Year
}

func poslijeKrajaDnevnika(j models.Journal, d time.Time) bool {
	if j.EndedAt != nil {
		return d.After(pocetakDana(j.EndedAt.In(models.Zagreb)))
	}
	return j.Year > 0 && d.Year() > j.Year
}

func nazivDnevnikaOdrzavanja(vrsta string) string {
	if vrsta == models.JournalKindMaintenanceA03 {
		return "dnevnik radova A.03"
	}
	return "dnevnik radova A.02"
}

// DnevniciOdrzavanjaPodrucja vraća žive dnevnike usluga A.02 i A.03 područja,
// uključujući one s upisanim završetkom (bez prijepisa i dnevnika COP-a).
func (s *JournalService) DnevniciOdrzavanjaPodrucja(ctx context.Context, areaID int) ([]models.Journal, error) {
	if s == nil || areaID == 0 {
		return nil, nil
	}
	svi, err := s.repo.ListJournals(ctx, areaID)
	if err != nil {
		return nil, err
	}
	var out []models.Journal
	for _, j := range svi {
		if jeZiviDnevnikOdrzavanja(j) {
			out = append(out, j)
		}
	}
	return out, nil
}

func jeZiviDnevnikOdrzavanja(j models.Journal) bool {
	return (j.Kind == models.JournalKindMaintenanceA02 || j.Kind == models.JournalKindMaintenanceA03) && !j.Reconstruction && j.CentarSektor == ""
}

// ZapisIzAkta upisuje obavijest o aktu u dnevnik COP-a; akt je ovjeren pa
// upis ne traži ovlast, ali dan mora biti unutar trajanja dnevnika, a
// ovjeren dnevnik ne prima ni ovaj zapis
func (s *JournalService) ZapisIzAkta(ctx context.Context, j *models.Journal, e *models.JournalEntry) error {
	if j == nil || j.CentarSektor == "" {
		return fmt.Errorf("ovo nije dnevnik COP-a")
	}
	if err := neOvjeren(j); err != nil {
		return err
	}
	if j.StartedAt != nil && e.Date.Before(pocetakDana(j.StartedAt.In(models.Zagreb))) {
		// akt vrijedi od prije otvaranja dnevnika: upis ide na dan otvaranja
		e.Date = pocetakDana(j.StartedAt.In(models.Zagreb))
	}
	if j.EndedAt != nil && e.Date.After(*j.EndedAt) {
		return fmt.Errorf("dnevnik je zaključen %s", j.EndedAt.In(models.Zagreb).Format("2.1.2006."))
	}
	e.ID, e.Number, e.SheetID, e.Side = "", 0, "", ""
	e.JournalID = j.ID
	e.DueDate, e.Status, e.WorkItemID = nil, "", ""
	return s.repo.SaveEntry(ctx, e)
}

// OtvoreniDnevniciOdrzavanja vraća dnevnike usluga A.02 i A.03 područja koji
// još traju: u njih ide napomena nadzora o promjeni stupnja obrane
func (s *JournalService) OtvoreniDnevniciOdrzavanja(ctx context.Context, areaID int) ([]models.Journal, error) {
	if s == nil || areaID == 0 {
		return nil, nil
	}
	svi, err := s.repo.ListJournals(ctx, areaID)
	if err != nil {
		return nil, err
	}
	var out []models.Journal
	for _, j := range svi {
		if (j.Kind == models.JournalKindMaintenanceA02 || j.Kind == models.JournalKindMaintenanceA03) && j.EndedAt == nil && !j.Reconstruction && j.CentarSektor == "" {
			out = append(out, j)
		}
	}
	return out, nil
}

// NapomenaNadzoraIzAkta upisuje napomenu nadzora o aktu na list dana u
// dnevniku održavanja; list za taj dan nastaje ako ga nema, u istoj
// transakciji s napomenom (SaveSheetWithEntry), bez osoblja i strojeva:
// program ne zna tko je tog dana radio, to upisuje izvođač, a neuspjela
// napomena ne ostavlja prazan list. Potvrda zatečenog lista provjerava se u
// istoj transakciji u kojoj se napomena sprema: kad su ga obje strane
// potvrdile trenutak prije, napomena i novi list tog dana upisuju se zajedno.
func (s *JournalService) NapomenaNadzoraIzAkta(ctx context.Context, j *models.Journal, dan time.Time, a *models.Akt, tekst string) error {
	listovi, err := s.repo.ListSheets(ctx, j.ID)
	if err != nil {
		return err
	}
	napomena := func(sheetID string, datum time.Time) *models.JournalEntry {
		return &models.JournalEntry{JournalID: j.ID, SheetID: sheetID, Date: datum, Kind: models.EntryKindNote, Side: models.EntrySideSupervisor,
			SectionCode: prvaDionica(a), Text: "Obrana od poplava: " + tekst, UserID: a.OvjerioID, UserName: a.Ovjerio}
	}
	sh := otvoreniListDana(listovi, dan)
	if sh == nil {
		return s.repo.SaveSheetWithEntry(ctx, &models.JournalSheet{JournalID: j.ID, Date: dan}, napomena("", dan))
	}
	err = s.repo.SaveEntryNaListu(ctx, napomena(sh.ID, sh.Date), nijePotvrden)
	if errors.Is(err, errUpisNaPotvrden) {
		return s.repo.SaveSheetWithEntry(ctx, &models.JournalSheet{JournalID: j.ID, Date: dan}, napomena("", dan))
	}
	return err
}

func otvoreniListDana(listovi []models.JournalSheet, dan time.Time) *models.JournalSheet {
	for i := range listovi {
		if pocetakDana(listovi[i].Date.In(models.Zagreb)).Equal(dan) && !listovi[i].IsConfirmed() {
			return &listovi[i]
		}
	}
	return nil
}

func prvaDionica(a *models.Akt) string {
	if len(a.Dionice) > 0 {
		return a.Dionice[0].Code
	}
	return ""
}

// UpisiIzAkta upisuje bilješku o aktu u dnevni list svakog vodočuvara
// branjenog područja (cuvaPodrucje) na dan od kojeg akt vrijedi; list
// nastaje ako ga nema. Vraća kome bilješka nije upisana i zašto.
// List za budući dan smije postojati najviše 30 dana unaprijed (Odluke
// (8. 10. 2026.), pitanje 5): za dan dalje od toga akt se ne upisuje u
// dnevnike vodočuvara, nego se vraća upozorenje. List za dan koji je prošao
// ni program ne otvara (pitanje 6): vodočuvar koji za taj dan nema lista, ili
// mu je list tog dana prenesen iz ranije evidencije, dobiva akt na današnji
// list, uz napomenu od kada akt vrijedi. U zaključenu knjigu (RokKnjige) akt
// se ne upisuje, nego se vraća upozorenje.
func (s *VodocuvarService) UpisiIzAkta(ctx context.Context, a *models.Akt, dan time.Time, tekst string) []string {
	if s == nil || a == nil {
		return nil
	}
	if err := provjeriDanLista(dan, s.sada()); err != nil {
		return []string{"dnevnici vodočuvara: " + err.Error()}
	}
	svi, err := s.users.ListUsers("", 0, "", "", string(repository.StanjeUkljucen))
	if err != nil {
		return []string{"dnevnici vodočuvara: " + err.Error()}
	}
	var upozorenja []string
	for i := range svi {
		v := &svi[i]
		if !cuvaPodrucje(v, a.AreaID, s.sada()) {
			continue
		}
		if err := s.upisiAktVodocuvaru(ctx, v, a, dan, tekst); err != nil {
			upozorenja = append(upozorenja, v.FullName+": "+err.Error())
		}
	}
	return upozorenja
}

// cuvaPodrucje javlja ima li osoba u trenutku sad ijedno važeće zaduženje
// vodočuvara na branjenom području, i kad joj je glavno na drugom
func cuvaPodrucje(v *models.User, areaID int, sad time.Time) bool {
	return slices.ContainsFunc(models.VazecaZaduzenja(v.Duties, sad), func(d models.Duty) bool {
		return d.Role == models.RoleWaterGuard && d.AreaID != nil && *d.AreaID == areaID
	})
}

// upisiAktVodocuvaru upisuje bilješku o aktu na list vodočuvara: list dana
// od kojeg akt vrijedi, ili današnji kad za taj dan, koji je prošao, nema
// lista ili je list tog dana prenesen iz ranije evidencije
// (listZaUpisPrograma). List u zaključenoj knjizi ne dira, nego vraća grešku.
func (s *VodocuvarService) upisiAktVodocuvaru(ctx context.Context, v *models.User, a *models.Akt, dan time.Time, tekst string) error {
	l, prenesen, err := s.listZaUpisPrograma(ctx, v, dan)
	if err != nil {
		return err
	}
	if err := s.provjeriKnjigu(l.Datum, "akt nije upisan na dnevni list"); err != nil {
		return err
	}
	// list za dan koji još nije počeo ostaje nacrt bez broja
	if err := s.dodijeliBroj(ctx, l); err != nil {
		return err
	}
	l.Upisi = append(l.Upisi, models.UpisRukovoditelja{UserID: a.OvjerioID, Ime: a.Ovjerio, Funkcija: "akt " + a.Oznaka(), Kad: time.Now(), Tekst: tekstAktaNaListu(a, l, prenesen, tekst)})
	return s.repo.Save(ctx, l)
}

// tekstAktaNaListu je bilješka o aktu na listu vodočuvara. Kad list nije
// list dana od kojeg akt vrijedi (za taj dan, koji je prošao, nema lista,
// ili je list tog dana prenesen iz ranije evidencije, pa je akt upisan na
// današnji), napomena kaže od kada akt vrijedi i zašto je na današnjem
// listu (Odluke (8. 10. 2026.), pitanje 6).
func tekstAktaNaListu(a *models.Akt, l *models.VodocuvarskiList, prenesen bool, tekst string) string {
	t := "Obrana od poplava: " + tekst
	if istiDan(l.Datum, a.Vrijedi) {
		return t
	}
	t += " Akt vrijedi od " + a.Vrijedi.In(models.Zagreb).Format("02.01.2006. u 15:04")
	if prenesen {
		return t + "; list tog dana prenesen je iz ranije evidencije, pa je akt upisan na današnji."
	}
	return t + "; za taj dan nema dnevnog lista, pa je upisan na današnji."
}
