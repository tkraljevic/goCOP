package service

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// DodajZapisCOPJednom upisuje zapis u dnevnik COP-a iz obrasca s tom oznakom.
// Kad je isti zapis iz tog obrasca već upisan (i nije poništen), vraća ga u e
// i vec=true, bez drugog zapisa i bez drugog rednog broja.
func (s *JournalService) DodajZapisCOPJednom(ctx context.Context, u *models.User, perms *models.UserPermissions, o models.Opseg, j *models.Journal, e *models.JournalEntry, oznaka string) (bool, error) {
	if u == nil || oznaka == "" {
		return false, s.DodajZapisCOP(ctx, u, perms, o, j, e)
	}
	if err := s.pripremiZapisCOP(u, perms, o, j, e); err != nil {
		return false, err
	}
	e.ID = models.ZapisIzObrasca("cop-zapis", u.ID.String(), j.ID+"|"+oznaka).String()
	if err := s.repo.SaveEntryJednom(ctx, e); !errors.Is(err, repository.ErrObrazacUpisan) {
		return false, err
	}
	return s.vecUpisanZapisCOP(ctx, e)
}

func (s *JournalService) vecUpisanZapisCOP(ctx context.Context, e *models.JournalEntry) (bool, error) {
	upisan, err := s.repo.GetEntry(ctx, e.ID)
	if err != nil {
		return false, err
	}
	if upisan == nil {
		return false, porukaError{"Zapis iz ovog obrasca u međuvremenu je uklonjen, pa nije ponovno upisan. Ako želiš novi zapis, ponovno pritisni „Upiši”.", ErrObrazacVecUpisan}
	}
	if upisan.Voided {
		return false, porukaError{porukaPonistenogZapisaCOP(*upisan), ErrObrazacVecUpisan}
	}
	if !istiZapisCOP(*upisan, *e) {
		return false, porukaError{fmt.Sprintf("Ovaj obrazac je već upisan: zapis br. %d. Sad je u njemu nešto drugo, pa to nije upisano. Ako je to novi zapis, ponovno pritisni „Upiši”.", upisan.Number), ErrObrazacVecUpisan}
	}
	*e = *upisan
	return true, nil
}

func porukaPonistenogZapisaCOP(e models.JournalEntry) string {
	razlog := ""
	if e.VoidReason != "" {
		razlog = " (" + e.VoidReason + ")"
	}
	return fmt.Sprintf("Zapis br. %d iz ovog obrasca u međuvremenu je poništen%s, pa nije ponovno upisan. Ako želiš novi zapis, ponovno pritisni „Upiši”.", e.Number, razlog)
}

func istiZapisCOP(a, b models.JournalEntry) bool {
	return reflect.DeepEqual(upisaniZapisCOP(a), upisaniZapisCOP(b))
}

type kljucZapisaCOP struct {
	JournalID, Kind, Text, ReportedBy, Dan, Sat string
	Podrucje                                    int
}

func upisaniZapisCOP(e models.JournalEntry) kljucZapisaCOP {
	sat := ""
	if e.HappenedAt != nil {
		sat = e.HappenedAt.UTC().Truncate(time.Minute).Format(time.RFC3339)
	}
	return kljucZapisaCOP{
		JournalID: e.JournalID, Kind: e.Kind, Text: e.Text, ReportedBy: e.ReportedBy,
		Dan: kljucDana(e.Date), Sat: sat, Podrucje: e.PodrucjeID(),
	}
}

// SaveJournalJednom otvara novi dnevnik usluge iz obrasca s tom oznakom. Kad
// je isti dnevnik iz tog obrasca već otvoren, vraća ga u j i vec=true. Dnevnik
// obrisan u međuvremenu ne vraća se ni ne prešućuje.
func (s *JournalService) SaveJournalJednom(ctx context.Context, u *models.User, perms *models.UserPermissions, area models.Area, j *models.Journal, oznaka string) (bool, error) {
	if u == nil || j.ID != "" || oznaka == "" {
		return false, s.SaveJournal(ctx, u, perms, area, j)
	}
	if err := s.pripremiDnevnik(u, perms, area, j); err != nil {
		return false, err
	}
	j.ID = models.ZapisIzObrasca("dnevnik", u.ID.String(), oznaka).String()
	j.CreatedBy = u.ID.String()
	if err := s.repo.SaveJournalJednom(ctx, j); !errors.Is(err, repository.ErrObrazacUpisan) {
		return false, err
	}
	return s.vecOtvorenDnevnik(ctx, j)
}

func (s *JournalService) vecOtvorenDnevnik(ctx context.Context, j *models.Journal) (bool, error) {
	upisan, err := s.repo.GetJournal(ctx, j.ID)
	if err != nil {
		return false, err
	}
	if upisan == nil {
		return false, porukaError{"Dnevnik iz ovog obrasca u međuvremenu je obrisan, pa nije ponovno otvoren. Ako želiš novi dnevnik, ponovno pritisni „Spremi naslovnicu”.", ErrObrazacVecUpisan}
	}
	if !istiDnevnik(*upisan, *j) {
		return false, porukaError{"Ovaj obrazac je već upisan: dnevnik „" + upisan.DisplayTitle() + "”. Sad je u njemu nešto drugo, pa novi dnevnik nije otvoren. Ako otvaraš novi dnevnik, ponovno pritisni „Spremi naslovnicu”.", ErrObrazacVecUpisan}
	}
	*j = *upisan
	return true, nil
}

func istiDnevnik(a, b models.Journal) bool {
	return reflect.DeepEqual(upisaniDnevnik(a), upisaniDnevnik(b))
}

type kljucDnevnika struct {
	AreaID, Year                                                         int
	Kind, Title, Contract, Contractor, ContractorLead, ContractorLeadAct string
	Supervisor, SupervisorAct, SupervisorDeputy, ChiefSupervisor, Gauges string
	Investor, Notes, Pocetak, Kraj                                       string
	ImaLat, ImaLon                                                       bool
	Lat, Lon                                                             float64
}

func upisaniDnevnik(j models.Journal) kljucDnevnika {
	k := kljucDnevnika{
		AreaID: j.AreaID, Year: j.Year, Kind: j.Kind, Title: j.Title, Contract: j.Contract,
		Contractor: j.Contractor, ContractorLead: j.ContractorLead, ContractorLeadAct: j.ContractorLeadAct,
		Supervisor: j.Supervisor, SupervisorAct: j.SupervisorAct, SupervisorDeputy: j.SupervisorDeputy,
		ChiefSupervisor: j.ChiefSupervisor, Investor: j.Investor, Gauges: j.Gauges, Notes: j.Notes,
		Pocetak: kljucDanaP(j.StartedAt), Kraj: kljucDanaP(j.EndedAt),
	}
	if j.Latitude != nil {
		k.ImaLat, k.Lat = true, *j.Latitude
	}
	if j.Longitude != nil {
		k.ImaLon, k.Lon = true, *j.Longitude
	}
	return k
}

func kljucDanaP(t *time.Time) string {
	if t == nil {
		return ""
	}
	return kljucDana(*t)
}

// SastaviNacrtJednom sastavlja i sprema novi nacrt akta iz obrasca s tom
// oznakom. Kad je isti nacrt (ili iz njega ovjeren akt) već upisan, vraća ga
// i vec=true. Obrisan nacrt ili poništen akt ne vraća se ni ne prešućuje.
func (s *AktService) SastaviNacrtJednom(ctx context.Context, perms *models.UserPermissions, u *models.User, z ZahtjevAkta, oznaka string) (*models.Akt, bool, error) {
	if u == nil || oznaka == "" {
		return s.sastaviBezOznake(ctx, perms, u, z)
	}
	id := models.ZapisIzObrasca("akt", u.ID.String(), oznaka).String()
	a, err := s.Pripremi(ctx, perms, u, z)
	if err != nil {
		return s.vecOvjerenKodGreske(ctx, perms, id, z, err)
	}
	a.ID, a.Godina = id, a.Vrijedi.In(models.Zagreb).Year()
	if err := s.provjeriNoviNacrt(ctx, a, time.Now()); err != nil {
		return s.vecOvjerenKodGreske(ctx, perms, id, z, err)
	}
	if err := s.repo.SaveNacrtJednom(ctx, a); !errors.Is(err, repository.ErrObrazacUpisan) {
		return a, false, err
	}
	return s.vecSastavljenAkt(ctx, id, a, z)
}

func (s *AktService) sastaviBezOznake(ctx context.Context, perms *models.UserPermissions, u *models.User, z ZahtjevAkta) (*models.Akt, bool, error) {
	a, err := s.Pripremi(ctx, perms, u, z)
	if err != nil {
		return nil, false, err
	}
	return a, false, s.Spremi(ctx, perms, a)
}

func (s *AktService) vecOvjerenKodGreske(ctx context.Context, perms *models.UserPermissions, id string, z ZahtjevAkta, izvorna error) (*models.Akt, bool, error) {
	if perms == nil {
		return nil, false, izvorna
	}
	upisan, err := s.repo.GetAkt(ctx, id)
	if err != nil || upisan == nil || !upisan.Ovjeren() || !VidiAkt(perms, upisan) {
		return nil, false, izvorna
	}
	return provjeriPostojeciAkt(upisan, nil, z)
}

func (s *AktService) vecSastavljenAkt(ctx context.Context, id string, a *models.Akt, z ZahtjevAkta) (*models.Akt, bool, error) {
	upisan, err := s.repo.GetAkt(ctx, id)
	if err != nil {
		return nil, false, err
	}
	if upisan == nil {
		return nil, false, porukaError{"Nacrt akta iz ovog obrasca u međuvremenu je obrisan, pa nije ponovno sastavljen. Ako želiš novi nacrt, ponovno pritisni „Sastavi nacrt”.", ErrObrazacVecUpisan}
	}
	return provjeriPostojeciAkt(upisan, a, z)
}

func provjeriPostojeciAkt(upisan, novi *models.Akt, z ZahtjevAkta) (*models.Akt, bool, error) {
	if upisan.Storniran() {
		return nil, false, porukaError{"Akt " + upisan.Oznaka() + " iz ovog obrasca u međuvremenu je ovjeren i poništen, pa novi nacrt nije sastavljen. Ako sastavljaš novi akt, ponovno pritisni „Sastavi nacrt”.", ErrObrazacVecUpisan}
	}
	if !istiAktZahtjev(*upisan, novi, z) {
		return nil, false, porukaError{"Ovaj obrazac je već upisan: " + opisPostojecegAkta(upisan) + ". Sad je u njemu nešto drugo, pa nacrt nije sastavljen. Ako sastavljaš novi akt, ponovno pritisni „Sastavi nacrt”.", ErrObrazacVecUpisan}
	}
	return upisan, true, nil
}

func opisPostojecegAkta(a *models.Akt) string {
	if a.Ovjeren() {
		return "akt " + a.Oznaka() + " je u međuvremenu i ovjeren"
	}
	return "nacrt akta za " + a.StationName + " (" + a.Stupanj.Label() + ")"
}

func istiAktZahtjev(upisan models.Akt, novi *models.Akt, z ZahtjevAkta) bool {
	if novi == nil || upisan.Ovjeren() && upisan.Radnja == models.AktPrekid {
		return istiZahtjevAkta(upisan, z)
	}
	return reflect.DeepEqual(upisaniAkt(upisan), upisaniAkt(*novi))
}

func upisaniAkt(a models.Akt) models.Akt {
	return models.Akt{
		StationID: a.StationID, Radnja: a.Radnja, Stupanj: a.Stupanj, AreaID: a.AreaID,
		Vrijedi: a.Vrijedi.UTC().Truncate(time.Minute), Prognoza: a.Prognoza, Napomena: a.Napomena,
		Led: a.Led, PrekidaAktID: a.PrekidaAktID, Dionice: a.Dionice,
		VodostajCm: a.VodostajCm, VodostajKad: a.VodostajKad.UTC().Truncate(time.Second), Tendencija: a.Tendencija,
	}
}

func istiZahtjevAkta(a models.Akt, z ZahtjevAkta) bool {
	if a.StationID != z.StationID || a.Radnja != z.Radnja || a.Stupanj != z.Stupanj {
		return false
	}
	if z.Podrucje != 0 && a.AreaID != z.Podrucje {
		return false
	}
	return istoVrijemeZahtjevaAkta(a, z) && istiDetaljiZahtjevaAkta(a, z)
}

func istoVrijemeZahtjevaAkta(a models.Akt, z ZahtjevAkta) bool {
	return z.Vrijedi.IsZero() || a.Vrijedi.UTC().Truncate(time.Minute).Equal(z.Vrijedi.UTC().Truncate(time.Minute))
}

func istiDetaljiZahtjevaAkta(a models.Akt, z ZahtjevAkta) bool {
	if a.Prognoza != strings.TrimSpace(z.Prognoza) || a.Napomena != strings.TrimSpace(z.Napomena) {
		return false
	}
	if z.PrekidaAktID != "" && a.PrekidaAktID != z.PrekidaAktID {
		return false
	}
	return istiLedZahtjeva(a, z) && isteDioniceZahtjeva(a, z.Dionice) && istiVodostajZahtjeva(a, z)
}

func istiLedZahtjeva(a models.Akt, z ZahtjevAkta) bool {
	return z.Radnja == models.AktPrekid || a.Led == z.Led
}

func isteDioniceZahtjeva(a models.Akt, dionice []string) bool {
	if len(dionice) == 0 {
		return true
	}
	s1, s2 := slices.Clone(a.Sifre()), slices.Clone(dionice)
	slices.Sort(s1)
	slices.Sort(s2)
	return slices.Equal(s1, s2)
}

func istiVodostajZahtjeva(a models.Akt, z ZahtjevAkta) bool {
	if z.RucniCm != nil && !istiRucniVodostaj(a, *z.RucniCm, z.RucnoKad) {
		return false
	}
	return z.Tendencija == "" || a.Tendencija == z.Tendencija
}

func istiRucniVodostaj(a models.Akt, cm int, kad time.Time) bool {
	return a.VodostajCm != nil && *a.VodostajCm == cm && a.VodostajKad.UTC().Truncate(time.Minute).Equal(kad.UTC().Truncate(time.Minute))
}
