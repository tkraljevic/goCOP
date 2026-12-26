package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// pitanjeNeprovjerenogKvara stoji uz nacrt kad se očitanja letve ili oznake
// kvara ne daju pročitati: ne zna se je li vodostaj u aktu dobar.
const pitanjeNeprovjerenogKvara = "Ne može se provjeriti je li mjerni uređaj koji je dao vodostaj u aktu označen kao pokvaren."

// PitanjeKvaraZaOvjeru je pitanje koje ovjera nacrta postavlja kad je
// vodostaj u njemu s mjernog uređaja koji je operater, najčešće poslije
// sastavljanja nacrta, za to vrijeme označio kao pokvaren. Isto pita i kad se
// to ne da provjeriti. Prazno kad potvrda ne treba: akt je već ovjeren, ne
// poziva se na vodostaj (obrana od leda, prognoza) ili je vodostaj upisala
// osoba.
func (s *AktService) PitanjeKvaraZaOvjeru(ctx context.Context, a *models.Akt) string {
	if s.kvar == nil || a.Ovjeren() || !vodostajUTekstu(a) {
		return ""
	}
	oznacen, err := s.vodostajPodOznakom(ctx, a)
	switch {
	case err != nil:
		log.Printf("akt %s: vodostaj letve %s se ne da provjeriti: %v", a.ID, a.StationName, err)
		return pitanjeNeprovjerenogKvara
	case !oznacen:
		return ""
	}
	return fmt.Sprintf("Vodostaj %d cm u aktu dao je mjerni uređaj letve %s, a on je za to vrijeme označen kao pokvaren.", *a.VodostajCm, a.StationName)
}

// vodostajUTekstu javlja poziva li se akt na vodostaj iz poznatog trenutka.
func vodostajUTekstu(a *models.Akt) bool {
	return !a.Led && a.VodostajCm != nil && !a.VodostajKad.IsZero()
}

// vodostajPodOznakom javlja je li vodostaj nacrta vrijednost mjernog uređaja
// pod ručnom oznakom kvara. Akt ne pamti otkud mu je vodostaj, pa se to vidi
// iz očitanja letve u istom trenutku.
func (s *AktService) vodostajPodOznakom(ctx context.Context, a *models.Akt) (bool, error) {
	st, err := s.letvaNacrta(ctx, a)
	if err != nil {
		return false, err
	}
	rds, err := s.readings.List(ctx, repository.ReadingFilter{StationID: st.ID.String(), From: a.VodostajKad, To: a.VodostajKad})
	if err != nil {
		return false, err
	}
	uredjaj := vodostajUredjaja(rds, *a.VodostajCm)
	if uredjaj == nil {
		return false, nil
	}
	k := s.kvar.samoOznake(ctx, st.Code)
	if k.Neprovjeren() {
		return false, errors.New("oznake kvara se ne daju pročitati")
	}
	return k.PodOznakom(*uredjaj), nil
}

// vodostajUredjaja je očitanje uređaja, među očitanjima iz istog trenutka, na
// koje se poziva akt s vodostajem cm; nil kad ga uređaj nije dao ili kad je
// isti vodostaj u tom trenutku upisala i osoba.
func vodostajUredjaja(rds []models.Reading, cm int) *models.Reading {
	var uredjaj *models.Reading
	for i := range rds {
		switch {
		case !daoVodostaj(rds[i], cm):
		case rds[i].Source == models.ReadingSourceManual:
			return nil
		default:
			uredjaj = &rds[i]
		}
	}
	return uredjaj
}

// daoVodostaj javlja je li cm vodostaj očitanja, onaj na letvi ili onaj kako
// ga je poslao uređaj: ispravak je mogao stići poslije sastavljanja nacrta.
func daoVodostaj(o models.Reading, cm int) bool {
	return o.LevelCm != nil && *o.LevelCm == cm || o.SirovoCm != nil && *o.SirovoCm == cm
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
		return &TrebaPotvrduError{Pitanje: "Akt nije ovjeren. " + pitanje + " Na stranici akta zamijeni vodostaj ili potvrdi da ga ovjeravaš s njim."}
	}
	a.Potvrde = append(a.Potvrde, models.PotvrdaAkta{Vrsta: models.PotvrdaKvar, Tekst: pitanje + " Svejedno ovjereno.",
		TkoID: u.ID.String(), Tko: u.FullName, Kad: sad.UTC().Truncate(time.Second)})
	return nil
}

// SmijeZamijenitiVodostaj javlja smije li osoba u nacrtu zamijeniti vodostaj
// uređaja koji je u kvaru (ZamijeniVodostaj): autor nacrta, kao i ostali
// ispravak (SmijeUreditiNacrt), i onaj tko akt smije ovjeriti, da usred
// obrane ne čeka da centar sastavi novi nacrt.
func (s *AktService) SmijeZamijenitiVodostaj(perms *models.UserPermissions, u *models.User, a *models.Akt) bool {
	return u != nil && a != nil && !a.Ovjeren() && (SmijeUreditiNacrt(perms, u, a) || s.SmijeOvjeriti(perms, a))
}

// ZamijeniVodostaj stavlja u nacrt drugo očitanje ili rukom upisan vodostaj
// (OcitanjeID, RucniCm i RucnoKad iz z) kad je onaj u nacrtu s mjernog
// uređaja označenog kao pokvarenog. Drugo se u nacrtu ovako ne mijenja, ni
// stadij. rucniUvod javlja da je uvod bio ručno ispravljen tako da se stari
// vodostaj u njemu ne prepoznaje, pa je složen iznova.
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
	stara := a.Osnova()
	a.VodostajNapomena = ""
	if err := s.vodostajAkta(ctx, a, st, z); err != nil {
		return nil, false, err
	}
	if rucniUvod, err = s.zamijeniOsnovu(ctx, a, stara); err != nil {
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
	case !s.SmijeZamijenitiVodostaj(perms, u, a):
		return nil, ErrUnauthorized
	case s.PitanjeKvaraZaOvjeru(ctx, a) == "":
		return nil, errors.New("vodostaj u nacrtu nije s uređaja koji je označen kao pokvaren, pa se ovdje ne mijenja")
	}
	return a, nil
}

// zamijeniOsnovu upisuje u uvod nacrta novu rečenicu o vodostaju na mjesto
// stare. Kad stare u uvodu nema, jer ga je netko ispravio rukom, uvod se
// slaže iznova iz teksta akata sektora i vraća true.
func (s *AktService) zamijeniOsnovu(ctx context.Context, a *models.Akt, stara string) (bool, error) {
	if strings.Contains(a.Uvod, stara) {
		a.Uvod = strings.Replace(a.Uvod, stara, a.Osnova(), 1)
		return false, nil
	}
	zavrsno, poveznice := a.Zavrsno, a.Poveznice
	_, err := s.upisiTekstIzSprance(ctx, a)
	a.Zavrsno, a.Poveznice = zavrsno, poveznice
	return true, err
}
