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
	ukupno    float64 // sva roba na mjestu, i s minusima starijih upisa bez obrane
	uzObranu  map[string]float64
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
		k := kljucRetkaTerena(st.Teren(), st.VrstaID, st.Oblik)
		r := out[k]
		if r == nil {
			r = &robaPoObranama{uzObranu: map[string]float64{}}
			out[k] = r
		}
		r.ukupno += st.Kolicina
		r.uzObranu[st.JournalID] += st.Kolicina
		if st.Kolicina <= 1e-9 {
			continue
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

// terenZahvata dopunjuje mjesto na terenu, a zahvatu koji ondje skida robu ili
// joj mijenja oblik, kad obrana nije odabrana, i obranu robe koja ondje stoji
func (s *MtsService) terenZahvata(ctx context.Context, z *Zahvat, sektor string) (models.MjestoTerena, error) {
	teren, err := s.mjestoTerena(ctx, *z)
	if err != nil {
		return teren, err
	}
	z.JournalID, err = s.obranaSkidanja(ctx, teren, sektor, *z)
	return teren, err
}

// oblikSkidanja je oblik iz kojeg zahvat skida robu na terenu; ima je false
// kad zahvat s terena ništa ne skida
func oblikSkidanja(z Zahvat) (oblik string, ima bool) {
	switch z.Vrsta {
	case models.PrometPovrat, models.PrometUtrosak:
		return z.Oblik, true
	case models.PrometPraznjenje:
		return models.OblikPunjeno, true
	case models.PrometPunjenje:
		if z.Oblik == "" {
			return models.OblikPrazno, true
		}
		return z.Oblik, true
	}
	return "", false
}

// obranaSkidanja bira obranu povratu, utrošku, punjenju ili pražnjenju na
// terenu bez odabrane obrane. Roba izdana bez obrane skida se bez obrane kad
// je ima dovoljno; inače se preuzima obrana robe na mjestu, kad je samo jedna.
// Kad ih je više, zahvat se ne upisuje: bez obrane bi se zaliha brojala preko
// svih obrana, a roba bi obrani i dalje stajala na terenu, pa bi se mogla
// vratiti još jednom. Kad na mjestu ni ukupno nema dovoljno, obrana se ne
// preuzima, pa zahvat odbije provjera zalihe: starije punjenje bez obrane
// ostavilo je obrani robu koje više nema. Zato se ukupno gleda i kad je obrana
// odabrana (imaNaMjestu).
func (s *MtsService) obranaSkidanja(ctx context.Context, teren models.MjestoTerena, sektor string, z Zahvat) (string, error) {
	oblik, skida := oblikSkidanja(z)
	if !skida {
		return z.JournalID, nil
	}
	obrane, err := s.obraneNaTerenu(ctx, sektor)
	if err != nil {
		return "", err
	}
	r := obrane[kljucRetkaTerena(teren, z.VrstaID, oblik)]
	if z.JournalID != "" {
		return z.JournalID, r.imaNaMjestu(z)
	}
	if r == nil || r.bezObrane+1e-9 >= z.Kolicina || r.ukupno+1e-9 < z.Kolicina {
		return "", nil
	}
	if r.obrana > 1 {
		return "", fmt.Errorf("%s: ništa nije upisano, jer roba na tom mjestu nije sva uz istu obranu. Odaberi obranu kojoj roba pripada i upiši ponovno. Ako uz nju nema dovoljno, upiši svaki dio posebno.",
			models.PrometNaziv(z.Vrsta))
	}
	return r.jedina, nil
}

// imaNaMjestu odbija skinuti uz obranu više nego što na mjestu ukupno stoji:
// stariji upis bez obrane skinuo je robu, a obrani i dalje piše da je ondje.
// Kad ni uz samu obranu nema toliko, zahvat odbija provjera zalihe.
func (r *robaPoObranama) imaNaMjestu(z Zahvat) error {
	if r == nil || r.ukupno+1e-9 >= z.Kolicina || r.uzObranu[z.JournalID]+1e-9 < z.Kolicina {
		return nil
	}
	if r.ukupno <= 1e-9 {
		return fmt.Errorf("%s: ništa nije upisano. Na tom mjestu više nema te robe. Uz obranu još piše jer je roba ranije skinuta bez odabrane obrane.", models.PrometNaziv(z.Vrsta))
	}
	ima := kolicinaTekst(r.ukupno)
	return fmt.Errorf("%s: ništa nije upisano. Na tom mjestu ukupno stoji %s, a upisano je %s. Uz obranu piše više jer je dio ranije skinut bez odabrane obrane. Upiši najviše %s.",
		models.PrometNaziv(z.Vrsta), ima, kolicinaTekst(z.Kolicina), ima)
}

// ObraneSRobom su obrane uz koje u sektoru na terenu još stoji roba. Roba
// ostane i kad obrana završi, pa se mora moći odabrati.
func (s *MtsService) ObraneSRobom(ctx context.Context, sektor string) map[string]bool {
	stanja, _ := s.repo.StanjeNaTerenuPoObranama(ctx, sektor) // nečitljivo: izbornik nudi obrane koje traju
	out := map[string]bool{}
	for _, st := range stanja {
		if st.JournalID != "" && st.Kolicina > 1e-9 {
			out[st.JournalID] = true
		}
	}
	return out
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
