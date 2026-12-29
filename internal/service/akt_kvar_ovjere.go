package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// pitanjeNeprovjerenogKvara stoji uz nacrt kad se očitanja letve ili oznake
// kvara ne daju pročitati: ne zna se je li vodostaj u aktu dobar.
const pitanjeNeprovjerenogKvara = "Ne može se provjeriti je li mjerni uređaj bio u kvaru kad je izmjeren vodostaj u aktu."

// PitanjeKvaraZaOvjeru je pitanje koje ovjera nacrta postavlja kad je
// vodostaj u njemu s mjernog uređaja koji je operater, najčešće poslije
// sastavljanja nacrta, za to vrijeme označio kao pokvaren. Pita i kad takvog
// vodostaja među očitanjima više nema, npr. jer je krivo obrisano, i kad se
// to ne da provjeriti. Prazno kad potvrda ne treba: akt je već ovjeren, ne
// poziva se na vodostaj (obrana od leda, prognoza) ili isti vodostaj stoji
// kao ručno očitanje.
func (s *AktService) PitanjeKvaraZaOvjeru(ctx context.Context, a *models.Akt) string {
	if s.kvar == nil || a.Ovjeren() || !vodostajUTekstu(a) {
		return ""
	}
	pitanje, err := s.pitanjeUzOznaku(ctx, a)
	if err != nil {
		log.Printf("akt %s: vodostaj letve %s se ne da provjeriti: %v", a.ID, a.StationName, err)
		return pitanjeNeprovjerenogKvara
	}
	return pitanje
}

// vodostajUTekstu javlja poziva li se akt na vodostaj iz poznatog trenutka.
func vodostajUTekstu(a *models.Akt) bool {
	return !a.Led && a.VodostajCm != nil && !a.VodostajKad.IsZero()
}

// pitanjeUzOznaku je pitanje uz vodostaj nacrta iz vremena koje je pod ručnom
// oznakom kvara; prazno kad nije pod oznakom ili ga je upisala osoba. Akt ne
// pamti otkud mu je vodostaj, pa se to vidi iz očitanja letve u istom
// trenutku. Kad ga ondje nema, piše samo to: možda ga je dao uređaj pa je
// obrisan, a možda ručni upis nije stigao u Očitanja.
func (s *AktService) pitanjeUzOznaku(ctx context.Context, a *models.Akt) (string, error) {
	st, err := s.letvaNacrta(ctx, a)
	if err != nil {
		return "", err
	}
	rds, err := s.readings.List(ctx, repository.ReadingFilter{StationID: st.ID.String(), From: a.VodostajKad, To: a.VodostajKad})
	if err != nil {
		return "", err
	}
	uredjaj, rucno := tkoJeDaoVodostaj(rds, *a.VodostajCm)
	if rucno {
		return "", nil
	}
	k := s.kvar.samoOznake(ctx, st.Code)
	switch {
	case k.Neprovjeren():
		return "", errors.New("oznake kvara se ne daju pročitati")
	case !k.podOznakom(a.VodostajKad):
		return "", nil
	case uredjaj:
		return fmt.Sprintf("Vodostaj %s u aktu dao je mjerni uređaj letve %s, a on je za to vrijeme označen kao pokvaren.", a.VodostajTekst(), a.StationName), nil
	}
	return fmt.Sprintf("Vodostaja %s iz akta nema među očitanjima letve %s, a njezin je mjerni uređaj za to vrijeme označen kao pokvaren.", a.VodostajTekst(), a.StationName), nil
}

// tkoJeDaoVodostaj javlja je li među očitanjima iz istog trenutka vodostaj cm
// dao uređaj i je li ga upisala osoba.
func tkoJeDaoVodostaj(rds []models.Reading, cm int) (uredjaj, rucno bool) {
	for _, o := range rds {
		if !daoVodostaj(o, cm) {
			continue
		}
		if o.Source == models.ReadingSourceManual {
			rucno = true
		} else {
			uredjaj = true
		}
	}
	return uredjaj, rucno
}

// daoVodostaj javlja je li cm vodostaj očitanja, onaj na letvi ili onaj kako
// ga je poslao uređaj: ispravak je mogao stići poslije sastavljanja nacrta. Akt
// s kotom vrijedi i kad je letva poslije dobila kotu nule.
func daoVodostaj(o models.Reading, cm int) bool {
	return slices.ContainsFunc([]*int{o.LevelCm, o.SirovoCm, o.KotaCm}, func(v *int) bool { return v != nil && *v == cm })
}

// letvaNacrta je letva akta iz registra; greška kad je nema ili se ne da
// pročitati.
func (s *AktService) letvaNacrta(ctx context.Context, a *models.Akt) (*models.Station, error) {
	id, err := uuid.Parse(a.StationID)
	if err != nil {
		return nil, fmt.Errorf("letva akta nije ispravno upisana: %w", err)
	}
	st, err := s.stations.GetStationByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, fmt.Errorf("letve %s nema u registru", a.StationName)
	}
	return st, nil
}

// potvrdiKvarPriOvjeri: dok ovjera postavlja pitanje uz vodostaj uređaja u
// kvaru (PitanjeKvaraZaOvjeru), prolazi samo uz izričitu potvrdu, koja se
// bilježi uz akt na onoga tko ovjeru izvodi.
func potvrdiKvarPriOvjeri(a *models.Akt, u *models.User, pitanje string, potvrdeno bool, sad time.Time) error {
	switch {
	case pitanje == "":
		return nil
	case !potvrdeno:
		return &TrebaPotvrduError{Pitanje: "Akt nije ovjeren. " + pitanje + " " + TkoMijenjaVodostaj(a) + " Ako akt svejedno ovjeravaš, potvrdi to na njegovoj stranici."}
	}
	a.Potvrde = append(a.Potvrde, models.PotvrdaAkta{Vrsta: models.PotvrdaKvar, Tekst: pitanje + " Svejedno ovjereno.",
		TkoID: u.ID.String(), Tko: u.FullName, Kad: sad.UTC().Truncate(time.Second)})
	return nil
}

// TkoMijenjaVodostaj kaže od koga se traži ispravak vodostaja u nacrtu. Kao i
// ostali tekst nacrta, mijenja ga samo osoba koja je nacrt sastavila
// (SmijeUreditiNacrt); onaj tko ovjerava, ovjerava ga kakav jest ili ne.
func TkoMijenjaVodostaj(a *models.Akt) string {
	autor := ""
	if a.Izradio != "" {
		autor = ": " + a.Izradio
	}
	return "Vodostaj može zamijeniti samo osoba koja je sastavila nacrt" + autor + "."
}

// ZamijeniVodostaj stavlja u nacrt drugo očitanje ili rukom upisan vodostaj
// (OcitanjeID, RucniCm i RucnoKad iz z) kad je onaj u nacrtu s mjernog
// uređaja označenog kao pokvarenog. Smije samo osoba koja je nacrt sastavila
// (SmijeUreditiNacrt). Drugo se u nacrtu ovako ne mijenja, ni stadij.
// rucniUvod javlja da je uvod bio ručno ispravljen tako da se stari vodostaj u
// njemu ne prepoznaje, pa je složen iznova.
func (s *AktService) ZamijeniVodostaj(ctx context.Context, perms *models.UserPermissions, u *models.User, id string, z ZahtjevAkta) (a *models.Akt, rucniUvod bool, err error) {
	if a, err = s.nacrtZaZamjenu(ctx, perms, u, id); err != nil {
		return nil, false, err
	}
	if z.OcitanjeID == "" && z.RucniCm == nil {
		return nil, false, errors.New("odaberi očitanje ili upiši vodostaj")
	}
	st, err := s.letvaNacrta(ctx, a)
	if err != nil {
		return nil, false, err
	}
	stare := []string{a.Osnova(), a.OsnovaBezDatuma()}
	a.VodostajNapomena = ""
	if err := s.vodostajAkta(ctx, a, st, z); err != nil {
		return nil, false, err
	}
	if rucniUvod, err = s.zamijeniOsnovu(ctx, a, stare); err != nil {
		return nil, false, err
	}
	// nacrt ovjeren u međuvremenu ostaje ovjeren (Odluke (8. 10. 2026.), pitanje 4)
	if err := s.repo.SaveNacrt(ctx, a); err != nil {
		return nil, false, err
	}
	return a, rucniUvod, nil
}

// IzborZaZamjenu su očitanja letve koja se mogu staviti u nacrt na mjesto
// vodostaja uređaja u kvaru, od najnovijeg (IzborOcitanja).
func (s *AktService) IzborZaZamjenu(ctx context.Context, a *models.Akt) ([]OcitanjeZaAkt, error) {
	st, err := s.letvaNacrta(ctx, a)
	if err != nil {
		return nil, err
	}
	izbor, err := s.IzborOcitanja(ctx, st, 0)
	return izbor.Ocitanja, err
}

// nacrtZaZamjenu je nacrt id u kojem osoba smije zamijeniti vodostaj i u
// kojem ga treba zamijeniti.
func (s *AktService) nacrtZaZamjenu(ctx context.Context, perms *models.UserPermissions, u *models.User, id string) (*models.Akt, error) {
	a, err := s.repo.GetAkt(ctx, id)
	switch {
	case err != nil:
		return nil, err
	case a == nil:
		return nil, errors.New("akt ne postoji")
	case a.Ovjeren():
		return nil, fmt.Errorf("akt %s je ovjeren i ne mijenja se; ispravak je novi akt", a.Oznaka())
	case !SmijeUreditiNacrt(perms, u, a):
		return nil, ErrUnauthorized
	case s.PitanjeKvaraZaOvjeru(ctx, a) == "":
		return nil, errors.New("vodostaj u nacrtu nije s uređaja koji je označen kao pokvaren, pa se ovdje ne mijenja")
	}
	return a, nil
}

// zamijeniOsnovu upisuje u uvod nacrta novu rečenicu o vodostaju na mjesto
// stare. Stara može biti i bez datuma, kakvu je pisala ranija inačica
// programa. Kad stare u uvodu nema, jer ga je netko ispravio rukom, uvod se
// slaže iznova iz teksta akata sektora i vraća true.
func (s *AktService) zamijeniOsnovu(ctx context.Context, a *models.Akt, stare []string) (bool, error) {
	for _, stara := range stare {
		if strings.Contains(a.Uvod, stara) {
			a.Uvod = strings.Replace(a.Uvod, stara, a.Osnova(), 1)
			return false, nil
		}
	}
	zavrsno, poveznice := a.Zavrsno, a.Poveznice
	_, err := s.upisiTekstIzSprance(ctx, a)
	a.Zavrsno, a.Poveznice = zavrsno, poveznice
	return true, err
}
