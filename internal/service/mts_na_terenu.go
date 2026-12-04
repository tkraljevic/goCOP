package service

import (
	"context"
	"fmt"
	"time"

	"gocop/internal/models"
)

// dodajPodrijetlo upisuje stanjima na terenu skladište koje je zadnje izdalo
// tu vrstu na to mjesto i prvi dan dolaska toga oblika (crtež 19a, 6 · Na
// terenu). Vrsta bez izdavanja, npr. vreće ispražnjene na terenu, uzima
// skladište po vrsti, bez obzira na oblik.
func (s *MtsService) dodajPodrijetlo(ctx context.Context, stanja []models.Stanje, journalID, sektor string) error {
	dolasci, err := s.repo.DolasciNaTeren(ctx, journalID, sektor)
	if err != nil {
		return err
	}
	od := map[string]string{}
	izdalo := map[string]string{}
	for _, d := range dolasci {
		vrsta := d.Mjesto.Kljuc() + "|" + d.VrstaID
		if _, ima := od[vrsta+"|"+d.Oblik]; !ima {
			od[vrsta+"|"+d.Oblik] = d.Datum
		}
		if d.SkladisteID != "" {
			izdalo[vrsta] = d.SkladisteID
		}
	}
	nazivi := map[string]string{"": ""}
	for i := range stanja {
		st := &stanja[i]
		vrsta := st.Teren().Kljuc() + "|" + st.VrstaID
		st.Od = danIz(od[vrsta+"|"+st.Oblik])
		st.IzdaloID = izdalo[vrsta]
		st.IzdaloNaziv = s.nazivSkladista(ctx, nazivi, st.IzdaloID)
	}
	return nil
}

// robaPoObranama je roba jednog retka na terenu (mjesto, vrsta, oblik)
// razdijeljena po obranama; broje se samo obrane kojima ondje nešto stoji
type robaPoObranama struct {
	obrana    int     // broj obrana s robom na mjestu
	jedina    string  // obrana robe, kad je obrana samo jedna
	bezObrane float64 // roba izdana bez obrane
}

// kljucRetkaTerena je ključ retka na terenu: mjesto, vrsta i oblik
func kljucRetkaTerena(m models.MjestoTerena, vrstaID, oblik string) string {
	return m.Kljuc() + "|" + vrstaID + "|" + oblik
}

// obraneNaTerenu zbraja robu na terenu po retku i obrani
func (s *MtsService) obraneNaTerenu(ctx context.Context, sektor string) (map[string]*robaPoObranama, error) {
	stanja, err := s.repo.StanjeNaTerenuPoObranama(ctx, sektor)
	if err != nil {
		return nil, err
	}
	out := map[string]*robaPoObranama{}
	for _, st := range stanja {
		if st.Kolicina <= 1e-9 {
			continue
		}
		k := kljucRetkaTerena(st.Teren(), st.VrstaID, st.Oblik)
		r := out[k]
		if r == nil {
			r = &robaPoObranama{}
			out[k] = r
		}
		r.obrana++
		r.jedina = st.JournalID
		if st.JournalID == "" {
			r.bezObrane = st.Kolicina
		}
	}
	return out, nil
}

// dodajObranu upisuje retku obranu kad sva njegova roba stoji uz jednu
// obranu, da povrat i utrošak iz pregleda svih obrana nose obranu retka
func (s *MtsService) dodajObranu(ctx context.Context, stanja []models.Stanje, sektor string) {
	obrane, _ := s.obraneNaTerenu(ctx, sektor) // nečitljivo: redci ostaju bez obrane, a povrat je bira sam (obranaSkidanja)
	for i := range stanja {
		st := &stanja[i]
		if r := obrane[kljucRetkaTerena(st.Teren(), st.VrstaID, st.Oblik)]; r != nil && r.obrana == 1 {
			st.JournalID = r.jedina
		}
	}
}

// terenZahvata dopunjuje mjesto na terenu, a povratu i utrošku bez obrane i
// obranu robe koja ondje stoji
func (s *MtsService) terenZahvata(ctx context.Context, z *Zahvat, sektor string) (models.MjestoTerena, error) {
	teren, err := s.mjestoTerena(ctx, *z)
	if err != nil {
		return teren, err
	}
	z.JournalID, err = s.obranaSkidanja(ctx, teren, sektor, *z)
	return teren, err
}

// obranaSkidanja bira obranu povratu ili utrošku bez odabrane obrane. Roba
// izdana bez obrane skida se bez obrane kad je ima dovoljno; inače se
// preuzima obrana robe na mjestu, kad je samo jedna. Kad ih je više, zahvat
// se ne upisuje: bez obrane bi se zaliha brojala preko svih obrana, a roba
// bi obrani i dalje stajala na terenu, pa bi se mogla vratiti još jednom.
func (s *MtsService) obranaSkidanja(ctx context.Context, teren models.MjestoTerena, sektor string, z Zahvat) (string, error) {
	if z.JournalID != "" || (z.Vrsta != models.PrometPovrat && z.Vrsta != models.PrometUtrosak) {
		return z.JournalID, nil
	}
	obrane, err := s.obraneNaTerenu(ctx, sektor)
	if err != nil {
		return "", err
	}
	r := obrane[kljucRetkaTerena(teren, z.VrstaID, z.Oblik)]
	switch {
	case r == nil || r.bezObrane+1e-9 >= z.Kolicina:
		return "", nil
	case r.obrana == 1:
		return r.jedina, nil
	}
	return "", fmt.Errorf("%s nije upisan: na tom mjestu stoji roba više obrana, pa se ne zna s koje se skida. Odaberi obranu i spremi ponovno.",
		models.PrometNaziv(z.Vrsta))
}

// nazivSkladista je naziv skladišta, pročitan jednom po pozivu stranice;
// skladište koje se ne da pročitati ostaje bez naziva, a poveznica radi
func (s *MtsService) nazivSkladista(ctx context.Context, nazivi map[string]string, id string) string {
	if n, ima := nazivi[id]; ima {
		return n
	}
	if sk, err := s.repo.GetSkladiste(ctx, id); err == nil && sk != nil {
		nazivi[id] = sk.Naziv
	} else {
		nazivi[id] = ""
	}
	return nazivi[id]
}

// danIz čita dan „2006-01-02” kao početak dana po zagrebačkom vremenu;
// nečitljiv je nulto vrijeme
func danIz(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02", s, models.Zagreb)
	if err != nil {
		return time.Time{}
	}
	return t
}
